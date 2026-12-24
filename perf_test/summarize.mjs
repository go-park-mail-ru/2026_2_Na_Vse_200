import { readdirSync, readFileSync, writeFileSync, existsSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('./results/', import.meta.url));
const groups = process.argv.slice(2);
if (groups.length === 0) groups.push('baseline', 'optimized-01');
if (groups.some(group => !/^[a-zA-Z0-9_-]+$/.test(group))) throw new Error('Invalid result group');
const rows = [];

function readJSON(file) {
    return JSON.parse(readFileSync(file, 'utf8').replace(/^\uFEFF/, ''));
}

function sqlMean(directory, name) {
    const file = join(directory, `${name}-statements.txt`);
    if (!existsSync(file)) return null;
    const line = readFileSync(file, 'utf8').split(/\r?\n/).find(value => /^\s*-?\d+\s*\|/.test(value));
    if (!line) return null;
    const fields = line.split('|');
    return { calls: Number(fields[1]), meanMs: Number(fields[4]), hits: Number(fields[5]), reads: Number(fields[6]) };
}

for (const group of groups) {
    const directory = join(root, group);
    if (!existsSync(directory)) continue;
    for (const file of readdirSync(directory).filter(name => /^(create|reconcile|read-\d+)\.json$/.test(name)).sort()) {
        const name = file.slice(0, -5);
        const data = readJSON(join(directory, file));
        const m = data.metrics;
        const duration = m.http_req_duration.values;
        const requests = m.http_reqs.values.count;
        const successful = m.perf_success.values.count;
        const seconds = data.state.testRunDurationMs / 1000;
        const sql = sqlMean(directory, name);
        rows.push({ group, name, requests, successful, errors: requests - successful, seconds,
            rps: requests / seconds, successfulRps: successful / seconds,
            avg: duration.avg, p50: duration.med, p95: duration['p(95)'], p99: duration['p(99)'],
            max: duration.max, sqlMeanMs: sql?.meanMs ?? null, sqlCalls: sql?.calls ?? null,
            sqlHits: sql?.hits ?? null, sqlReads: sql?.reads ?? null });
    }
}

if (!rows.length) throw new Error('No recorded k6 summaries found');
const numeric = value => value === null ? '' : typeof value === 'number' ? value.toFixed(3) : value;
const columns = Object.keys(rows[0]);
const outputName = groups.join(',') === 'baseline,optimized-01' ? 'comparison.csv' : `comparison-${groups.join('-')}.csv`;
writeFileSync(join(root, outputName), [columns.join(','), ...rows.map(row => columns.map(key => numeric(row[key])).join(','))].join('\n') + '\n');
console.table(rows.map(row => ({ group: row.group, name: row.name, requests: row.requests, errors: row.errors,
    seconds: numeric(row.seconds), rps: numeric(row.rps), p95: numeric(row.p95), p99: numeric(row.p99), sqlMeanMs: numeric(row.sqlMeanMs) })));
