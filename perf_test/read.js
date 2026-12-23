import http from 'k6/http';
import exec from 'k6/execution';
import { check } from 'k6';
import { base, config, owners, titleFor, parameters, recordResult, summary, trendStats } from './common.js';

export const options = {
    scenarios: { read: {
        executor: 'constant-vus', vus: Number(__ENV.PERF_VUS || '8'),
        duration: __ENV.PERF_DURATION || '30s', gracefulStop: '10s',
    } },
    summaryTrendStats: trendStats,
    thresholds: { checks: ['rate==1'] },
};

export default function () {
    const ownerIndex = exec.scenario.iterationInTest % owners.length;
    const response = http.get(`${base}/playlists`, parameters(owners[ownerIndex]));
    let valid = false;
    try {
        const playlists = response.json('playlists');
        if (response.status === 200 && Array.isArray(playlists) && playlists.length === config.perOwner) {
            const names = new Set(playlists.map(item => item.name));
            valid = names.size === config.perOwner && playlists.every(item => Boolean(item.id));
            for (let i = 0; valid && i < config.perOwner; i++) valid = names.has(titleFor(ownerIndex + i * owners.length));
        }
    } catch { /* counted below */ }
    check(response, { 'owner received all expected playlists': () => valid });
    recordResult(response, valid, 200);
}

export const handleSummary = summary;
