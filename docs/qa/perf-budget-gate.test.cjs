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
