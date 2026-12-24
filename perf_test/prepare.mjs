import { randomBytes } from 'node:crypto';
import { existsSync, readFileSync, writeFileSync, renameSync } from 'node:fs';
import { join } from 'node:path';

const [directory, portText, ownerText, perOwnerText] = process.argv.slice(2);
const port = Number(portText);
const ownerCount = Number(ownerText);
const perOwner = Number(perOwnerText);
if (!directory || !Number.isInteger(port) || port < 1024 || port > 65535 ||
    !Number.isInteger(ownerCount) || ownerCount < 1 ||
    !Number.isInteger(perOwner) || perOwner < 1 || ownerCount * perOwner > 100000) {
    throw new Error('Usage: node prepare.mjs <local-directory> <port> <owners> <playlists-per-owner>');
}

const base = `http://127.0.0.1:${port}/api/v1`;
const manifestPath = join(directory, 'manifest.json');
const credentialsPath = join(directory, 'credentials.json');
const sessionsPath = join(directory, 'sessions.json');
let manifest;
let password;

if (existsSync(manifestPath)) {
    manifest = JSON.parse(readFileSync(manifestPath, 'utf8'));
    password = JSON.parse(readFileSync(credentialsPath, 'utf8')).password;
    if (manifest.port !== port || manifest.ownerCount !== ownerCount || manifest.perOwner !== perOwner ||
        !/^[a-f0-9]{12}$/.test(manifest.runId)) {
        throw new Error('Existing dataset has different parameters. Reset the isolated stand explicitly first.');
    }
} else {
    manifest = { runId: randomBytes(6).toString('hex'), port, ownerCount, perOwner };
    password = `PerfA1${randomBytes(12).toString('hex')}`;
    writeFileSync(credentialsPath, JSON.stringify({ password }), { mode: 0o600 });
    writeFileSync(manifestPath, JSON.stringify(manifest), { mode: 0o600 });
}

function readCookies(response, jar) {
    for (const header of response.headers.getSetCookie()) {
        const [pair] = header.split(';', 1);
        const separator = pair.indexOf('=');
        if (separator > 0) jar[pair.slice(0, separator)] = pair.slice(separator + 1);
    }
}

async function request(path, jar, method = 'GET', body = undefined) {
    const headers = { Cookie: Object.entries(jar).map(([key, value]) => `${key}=${value}`).join('; ') };
    if (method !== 'GET') {
        headers['X-CSRF-Token'] = jar.csrf_token;
        headers['Content-Type'] = 'application/json';
    }
    const response = await fetch(base + path, {
        method, headers, body: body === undefined ? undefined : JSON.stringify(body),
        signal: AbortSignal.timeout(30000), redirect: 'error',
    });
    readCookies(response, jar);
    const text = await response.text();
    let data;
    try { data = JSON.parse(text); } catch { data = null; }
    return { status: response.status, data };
}

async function prepareOwner(index) {
    const jar = {};
    const email = `perf-${manifest.runId}-${String(index).padStart(4, '0')}@example.invalid`;
    const csrf = await request('/auth/csrf', jar);
    if (csrf.status !== 200 || !jar.csrf_token) throw new Error(`CSRF preparation failed for owner ${index}: ${csrf.status}`);

    let result = await request('/auth/signup', jar, 'POST', {
        email, password, display_name: `Perf ${index}`,
    });
    if (result.status === 409) {
        result = await request('/auth/login', jar, 'POST', { email, password });
    }
    if (![200, 201].includes(result.status) || !result.data?.id || !jar.session_id || !jar.csrf_token) {
        const code = result.data?.error?.code ?? 'unknown';
        throw new Error(`Owner ${index}: unexpected authorization result ${result.status} (${code})`);
    }
    return { id: result.data.id, email, session: jar.session_id, csrf: jar.csrf_token };
}

const owners = new Array(ownerCount);
let completed = 0;
const parallel = 4;
for (let offset = 0; offset < ownerCount; offset += parallel) {
    const indexes = Array.from({ length: Math.min(parallel, ownerCount - offset) }, (_, i) => offset + i);
    const batch = await Promise.all(indexes.map(prepareOwner));
    batch.forEach((value, i) => { owners[indexes[i]] = value; });
    completed += batch.length;
    if (completed % 100 === 0 || completed === ownerCount) console.log(`Authorized owners: ${completed}/${ownerCount}`);
}

const temporary = sessionsPath + '.tmp';
writeFileSync(temporary, JSON.stringify(owners), { mode: 0o600 });
renameSync(temporary, sessionsPath);
console.log(`Prepared dataset ${manifest.runId}: ${ownerCount} owners x ${perOwner} playlists`);
