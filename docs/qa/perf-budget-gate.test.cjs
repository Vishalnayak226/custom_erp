'use strict';
// 47.9.4 -> 47.17.3: how a browser budget run becomes the release gate's evidence.
//   node --test docs/qa/perf-budget-gate.test.cjs
const test = require('node:test');
const assert = require('node:assert');
const { gateEvidence } = require('./perf-budget.cjs');

const declared = ['desktop-cable', 'throttled-4x', 'phone-low'];
const run = (verdict, misses = [], known = []) => ({ verdict, misses, known, env: { browser: '130.0' } });

test('PASS on every declared profile is pass', () => {
  const e = gateEvidence(run('PASS'), declared, declared, true);
  assert.strictEqual(e.result, 'pass');
});
test('MISS and KNOWN are fail, never pass', () => {
  const m = { scope: 'desktop-cable', key: 'lcpP75Ms', value: 1800 };
  assert.strictEqual(gateEvidence(run('MISS', [m]), declared, declared, true).result, 'fail');
  const e = gateEvidence(run('KNOWN', [], [m]), declared, declared, true);
  assert.strictEqual(e.result, 'fail');
  assert.match(e.note, /first: desktop-cable\.lcpP75Ms=1800/);
});
test('a partial run does not stand for the candidate', () => {
  assert.ok(gateEvidence(run('PASS'), declared, ['desktop-cable'], true).skip);
  assert.ok(gateEvidence(run('PASS'), declared, declared, false).skip);
});

// 335.3: GitHub measures each profile in its own job; --merge joins the parts.
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { mergeParts } = require('./perf-budget.cjs');
const part = (dir, name, profiles, apiUrls) => {
  const f = path.join(dir, name);
  fs.writeFileSync(f, JSON.stringify({ env: { browser: '130.0' }, profiles, apiUrls }));
  return f;
};
test('merged parts keep every profile and probe the union of their URLs', () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'perf-merge-'));
  try {
    const a = part(dir, 'a.json', { 'desktop-cable': { summary: { runs: 3 } } }, ['/api/v1/a', '/api/v1/b']);
    const b = part(dir, 'b.json', { 'phone-low': { summary: { runs: 3 } } }, ['/api/v1/b', '/api/v1/c']);
    const { result, urls } = mergeParts([a, b]);
    assert.deepStrictEqual(Object.keys(result.profiles).sort(), ['desktop-cable', 'phone-low']);
    assert.deepStrictEqual(urls, ['/api/v1/a', '/api/v1/b', '/api/v1/c']);
    assert.strictEqual(result.env.parts, 2);
  } finally { fs.rmSync(dir, { recursive: true, force: true }); }
});
test('a profile in two parts, or a part with no URL list, is refused', () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'perf-merge-'));
  try {
    const a = part(dir, 'a.json', { 'desktop-cable': { summary: {} } }, []);
    const b = part(dir, 'b.json', { 'desktop-cable': { summary: {} } }, []);
    assert.throws(() => mergeParts([a, b]), /in two parts/);
    const c = part(dir, 'c.json', { 'phone-low': { summary: {} } }, undefined);
    assert.throws(() => mergeParts([c]), /no apiUrls/);
    assert.throws(() => mergeParts([]), /at least one/);
  } finally { fs.rmSync(dir, { recursive: true, force: true }); }
});

// 365.7: GitHub measures each profile's runs in separate jobs (--part i/n); --merge
// puts a profile's runs back together and scores them as one profile.
const { partRuns } = require('./perf-budget.cjs');
test('--part cuts the runs into even shares, in order', () => {
  assert.deepStrictEqual(partRuns(3), [0, 1, 2]);
  assert.deepStrictEqual([1, 2, 3].map(i => partRuns(3, `${i}/3`)), [[0], [1], [2]]);
  assert.deepStrictEqual([1, 2].map(i => partRuns(3, `${i}/2`)), [[0, 1], [2]]);
  for (const bad of ['0/3', '4/3', '1/4', 'x', '2']) assert.throws(() => partRuns(3, bad), /--part/);
});
const fakeRun = (n, lcp) => ({
  run: n,
  cold: { bytes: 100, requests: 10, fcp: 50, lcp, lcpProd: lcp, lcpProdEl: 'h1', cls: 0, longTasks: { n: 0, totalMs: 0, maxMs: 0 }, dom: 500 },
  cached: { bytes: 10, requests: 10, fromCache: 9, fcp: 40, lcp, lcpProd: lcp, cls: 0 },
  inp: { value: 40, interactions: 5 }, memory: { heapMB: 5, nodes: 3000 },
  switches: [{ hash: '#/a', ms: 20 }],
  sweep: [{ dom: 500, overflowPx: 0, unnamed: [], unlabelled: [], noAlt: [], dupIds: [], contrast: { low: [] } }],
  cls: 0, longTasks: { n: 0, totalMs: 0, maxMs: 0 }, errors: { http: [], console: [], page: [], failed: [] }, rateLimited: 0,
});
const share = (dir, i, runs) => part(dir, `p${i}.json`, { 'desktop-cable': { label: 'Desktop', part: `${i}/3`, of: 3, summary: { runs: runs.length }, runs } }, [`/api/v1/p${i}`]);
test('a profile measured in parts is scored over all its runs', () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'perf-merge-'));
  try {
    const files = [share(dir, 3, [fakeRun(3, 310)]), share(dir, 1, [fakeRun(1, 300)]), share(dir, 2, [fakeRun(2, 320)])];
    const { result, urls, incomplete } = mergeParts(files);
    const prof = result.profiles['desktop-cable'];
    assert.deepStrictEqual(prof.runs.map(r => r.run), [1, 2, 3]);
    assert.strictEqual(prof.summary.runs, 3);
    assert.strictEqual(prof.summary.lcpP75Ms, 320);
    assert.deepStrictEqual(incomplete, []);
    assert.strictEqual(urls.length, 3);
  } finally { fs.rmSync(dir, { recursive: true, force: true }); }
});
test('a missing part leaves the profile incomplete; the same run twice is refused', () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'perf-merge-'));
  try {
    const { result, incomplete } = mergeParts([share(dir, 1, [fakeRun(1, 300)]), share(dir, 2, [fakeRun(2, 320)])]);
    assert.strictEqual(result.profiles['desktop-cable'].summary.runs, 2);
    assert.deepStrictEqual(incomplete, ['desktop-cable']);
    const e = gateEvidence(run('PASS'), ['desktop-cable'], ['desktop-cable'], true, incomplete);
    assert.match(e.skip, /lack some of their runs/);
    assert.throws(() => mergeParts([share(dir, 1, [fakeRun(2, 300)]), share(dir, 2, [fakeRun(2, 320)])]), /run 2 in two parts/);
    const whole = part(dir, 'w.json', { 'desktop-cable': { summary: {} } }, []);
    assert.throws(() => mergeParts([whole, share(dir, 1, [fakeRun(1, 300)])]), /in two parts/);
  } finally { fs.rmSync(dir, { recursive: true, force: true }); }
});

// 370.13: bytes and time to the first useful screen per task journey.
const { summarize, score } = require('./perf-budget.cjs');
const withJourneys = (n, sellMs, recvBytes) => Object.assign(fakeRun(n, 300), { journeys: {
  cold: [{ id: 'sell', bytes: 9000, usefulMs: sellMs }, { id: 'receive', bytes: recvBytes, usefulMs: 400 }],
  warm: [{ id: 'sell', bytes: 1000, usefulMs: 90 }, { id: 'receive', bytes: 2000, usefulMs: null }],
} });
test('journeys are summarised per task, cold and warm, with the worst as flat keys', () => {
  const s = summarize([withJourneys(1, 200, 50000), withJourneys(2, 300, 60000), withJourneys(3, 250, 40000)]);
  assert.deepStrictEqual(s.journeys.sell, { coldBytes: 9000, coldUsefulP75Ms: 300, warmBytes: 1000, warmUsefulP75Ms: 90, notUseful: 0 });
  assert.strictEqual(s.journeys.receive.coldBytes, 50000);
  assert.strictEqual(s.journeys.receive.warmUsefulP75Ms, null);
  assert.strictEqual(s.journeys.receive.notUseful, 3);
  assert.strictEqual(s.journeyColdBytes, 50000);
  assert.strictEqual(s.journeyUsefulP75Ms, 400);
  assert.strictEqual(s.journeyNotUseful, 3);
});
test('runs without journeys summarise as before', () => {
  const s = summarize([fakeRun(1, 300)]);
  assert.deepStrictEqual(s.journeys, {});
  assert.strictEqual(s.journeyColdBytes, null);
  assert.strictEqual(s.journeyUsefulP75Ms, null);
  assert.strictEqual(s.lcpP75Ms, 300);
});
test('a journey figure is scored only once a budget names it', () => {
  const s = { 'desktop-cable': summarize([withJourneys(1, 900, 50000)]) };
  const cfg = { budgets: { default: {}, overrides: {} }, ratchet: {} };
  assert.strictEqual(score(s, null, cfg, false).misses.length, 0);
  cfg.budgets.default.journeyUsefulP75Ms = 500;
  const m = score(s, null, cfg, false).misses;
  assert.deepStrictEqual(m.map(x => [x.key, x.value]), [['journeyUsefulP75Ms', 900]]);
});

// 440.4: under 100 samples one slow sample (a GC pause, a cold first call) no longer
// fails the p99 budget on its own; two still do, and p95 is judged as before.
const { judgedP99 } = require('./perf-budget.cjs');
const fast = n => Array.from({ length: n }, (_, i) => 2 + (i % 5) / 10);
const serverCfg = { budgets: { default: { serverP95Ms: 150, serverP99Ms: 500 }, overrides: {} }, ratchet: {} };

test('one slow sample in 30 is set aside and named; two slow samples still miss', () => {
  const one = judgedP99([...fast(29), 701.7]);
  assert.strictEqual(one.setAside, 701.7);
  assert.ok(one.p99 < 3, `judged p99 ${one.p99}`);
  const two = judgedP99([...fast(28), 650, 701.7]);
  assert.strictEqual(two.setAside, 701.7);
  assert.strictEqual(two.p99, 650);
  const ep = (p99, p99Judged, setAsideMs) => ({ server: { endpoints: { '/api/v1/approval/pending': { n: 30, p50: 2.4, p95: 2.6, p99, p99Judged, setAsideMs, max: p99 } } } });
  assert.strictEqual(score({}, ep(701.7, 2.6, 701.7).server, serverCfg, false).misses.length, 0);
  const miss = score({}, ep(701.7, 650, 701.7).server, serverCfg, false).misses;
  assert.strictEqual(miss.length, 1);
  assert.strictEqual(miss[0].setAsideMs, 701.7);
});
test('100 samples or more, or a single sample, keep the plain p99', () => {
  const many = judgedP99([...fast(99), 701.7]);
  assert.strictEqual(many.setAside, undefined);
  assert.strictEqual(many.p99, 2.4);
  assert.deepStrictEqual(judgedP99([701.7]), { p99: 701.7 });
  // A result written before 440.4 (no p99Judged) is judged on its p99.
  const old = { endpoints: { '/api/v1/x': { n: 30, p50: 2, p95: 3, p99: 701.7, max: 701.7 } } };
  assert.strictEqual(score({}, old, serverCfg, false).misses.length, 1);
});
