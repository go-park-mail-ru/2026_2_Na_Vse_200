import http from 'k6/http';
import exec from 'k6/execution';
import { check } from 'k6';
import { SharedArray } from 'k6/data';
import { base, owners, total, titleFor, parameters, recordResult, summary, trendStats } from './common.js';

const pending = __ENV.PERF_RECONCILE === '1' ? new SharedArray('missing indexes', () => JSON.parse(open('/work/.local/pending.json'))) : null;
const iterations = pending ? pending.length : total;
if (iterations < 1) throw new Error('No playlist creation work to execute');

export const options = {
    scenarios: { create: {
        executor: 'shared-iterations', vus: Number(__ENV.PERF_VUS || '4'), iterations,
        maxDuration: __ENV.PERF_MAX_DURATION || '45m', gracefulStop: '15s',
    } },
    summaryTrendStats: trendStats,
    thresholds: { checks: ['rate==1'], iterations: [`count==${iterations}`] },
};

export default function () {
    const ordinal = exec.scenario.iterationInTest;
    const index = pending ? pending[ordinal] : ordinal;
    const name = titleFor(index);
    const response = http.post(`${base}/playlists`, JSON.stringify({ name, description: 'Performance benchmark playlist' }), parameters(owners[index % owners.length]));
    let valid = false;
    try { valid = response.status === 201 && Boolean(response.json('id')) && response.json('name') === name; } catch { /* counted below */ }
    check(response, { 'created requested playlist': () => valid });
    recordResult(response, valid, 201);
}

export const handleSummary = summary;
