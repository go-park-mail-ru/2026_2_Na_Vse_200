import { SharedArray } from 'k6/data';
import { Counter } from 'k6/metrics';

export const config = JSON.parse(open('/work/.local/manifest.json'));
export const owners = new SharedArray('dataset owners', () => JSON.parse(open('/work/.local/sessions.json')));
export const base = __ENV.PERF_BASE;
if (base !== 'http://server:8080/api/v1' || owners.length !== config.ownerCount || !/^[a-f0-9]{12}$/.test(config.runId)) {
    throw new Error('Invalid isolated benchmark configuration');
}

export const total = config.ownerCount * config.perOwner;
export const trendStats = ['avg', 'min', 'med', 'max', 'p(95)', 'p(99)'];
export const successful = new Counter('perf_success');
export const invalid = new Counter('perf_invalid_response');
const clientErrors = new Counter('perf_4xx');
const serverErrors = new Counter('perf_5xx');
const networkErrors = new Counter('perf_network_errors');
const otherStatuses = new Counter('perf_other_status');

export function titleFor(index) {
    return `perf-${config.runId}-${String(index).padStart(6, '0')}`;
}

export function parameters(owner) {
    return {
        cookies: {
            session_id: { value: owner.session, replace: true },
            csrf_token: { value: owner.csrf, replace: true },
        },
        headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': owner.csrf },
        timeout: '10s', redirects: 0,
    };
}

export function recordResult(response, valid, expectedStatus) {
    const status = response.status;
    successful.add(valid ? 1 : 0);
    invalid.add(status === expectedStatus && !valid ? 1 : 0);
    clientErrors.add(status >= 400 && status < 500 ? 1 : 0);
    serverErrors.add(status >= 500 ? 1 : 0);
    networkErrors.add(status === 0 ? 1 : 0);
    otherStatuses.add(status !== expectedStatus && status > 0 && status < 400 ? 1 : 0);
}

export function summary(data) {
    const file = __ENV.PERF_SUMMARY;
    if (!file || !/^\/results\/[a-zA-Z0-9_/-]+\.json$/.test(file)) throw new Error('Invalid summary path');
    const count = data.metrics.http_reqs?.values ?? {};
    const duration = data.metrics.http_req_duration?.values ?? {};
    const success = data.metrics.perf_success?.values?.count ?? 0;
    const elapsed = data.state.testRunDurationMs / 1000;
    const line = `Requests: ${count.count}, valid: ${success}, RPS: ${count.rate?.toFixed(2)}, p95: ${duration['p(95)']?.toFixed(2)} ms, ${elapsed.toFixed(2)} s`;
    return { stdout: `${line}\n`, [file]: JSON.stringify(data, null, 2) };
}
