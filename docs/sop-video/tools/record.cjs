'use strict';
const fs = require('node:fs');
const path = require('node:path');
const { validate } = require('./validate.cjs');
const scenes = require('./scenes.cjs');
const root = path.resolve(__dirname, '..');
const project = JSON.parse(fs.readFileSync(path.join(root, 'project.json'), 'utf8'));
const sceneId = process.argv[2];
const segment = project.segments.find(s => s.id === sceneId);
if (!segment || !scenes[sceneId]) throw new Error('Choose a known scene id from project.json.');
const base = new URL(process.env.SOP_BASE_URL || 'http://127.0.0.1:8111');
if (base.protocol !== 'http:' || !['127.0.0.1', 'localhost'].includes(base.hostname)) throw new Error('Recorder refuses non-loopback ERP URLs.');
const authPath = process.env.SOP_STORAGE_STATE;
if (!authPath || !fs.existsSync(authPath)) throw new Error('Set SOP_STORAGE_STATE to a private local Playwright storage-state file.');

// 468.6: a recording is a heavy job (a browser driving the server), so it takes its turn with
// the ready check, the release, the map redraw and Guide (468.5). Unless a turn holder started
// it (ERP_HEAVY_HOLDER), it waits for the turn (release/board), reruns itself inside it and
// frees the lock after - the same steps as Invoke-InHeavyTurn in BoardCommon.ps1.
function heavyTurnNeeded() {
  if (process.env.CI || process.env.GITHUB_ACTIONS) return false;
  const holder = Number(process.env.ERP_HEAVY_HOLDER || 0);
  if (holder) { try { process.kill(holder, 0); return false; } catch { /* holder gone: wait like anyone else */ } }
  return true;
}
const boardCommon = path.resolve(root, '..', '..', 'release', 'scripts', 'BoardCommon.ps1');
if (heavyTurnNeeded() && fs.existsSync(boardCommon)) {
  const turn = `. '${boardCommon.replace(/'/g, "''")}'
$why = $null
Wait-BoardHeavyTurn -By 'sop-video' -Deadline (Get-Date).AddMinutes(90) -GaveUp ([ref]$why) -HoldMinutes 120 | Out-Host
if ($why) { Write-Host "sop-video did not start: no heavy-job turn within 90 min ($why). Run it again; it keeps its place in line for 60 min."; exit 3 }
$lock = Join-Path $script:BoardDir 'heavy.lock'
try { $a = @($env:ERP_SOP_ARGV | ConvertFrom-Json); & node $a; exit $LASTEXITCODE }
finally {
  $owner = $null; try { $owner = Get-Content -LiteralPath $lock -Raw -ErrorAction Stop | ConvertFrom-Json } catch { }
  if ($owner -and "$($owner.pid)" -eq "$PID") { Remove-Item -LiteralPath $lock -Force -ErrorAction SilentlyContinue }
}`;
  const run = require('node:child_process').spawnSync('pwsh', ['-NoProfile', '-EncodedCommand', Buffer.from(turn, 'utf16le').toString('base64')],
    { stdio: 'inherit', env: { ...process.env, ERP_SOP_ARGV: JSON.stringify(process.argv.slice(1)) } });
  if (!run.error) process.exit(run.status ?? 1);
  console.warn(`No heavy-job turn (pwsh: ${run.error.message}); recording without one.`);
}
const outputDir = path.resolve(process.env.SOP_OUTPUT_DIR || path.join(process.env.TEMP || '.', 'erp-sop-video'));
const fixtureDir = path.resolve(process.env.SOP_FIXTURE_DIR || outputDir);
if (outputDir.startsWith(root + path.sep) || fixtureDir.startsWith(root + path.sep)) throw new Error('Generate recordings and fixture state outside the project, then review/copy in.');
fs.mkdirSync(outputDir, { recursive: true }); fs.mkdirSync(fixtureDir, { recursive: true });
const stateFile = path.join(fixtureDir, 'run-state.local.json');
const state = fs.existsSync(stateFile) ? JSON.parse(fs.readFileSync(stateFile, 'utf8')) : { tag: process.env.SOP_RUN_TAG || 'Oct 2026 A' };
const playwright = require(require.resolve('playwright', { paths: [process.cwd(), process.env.USERPROFILE || process.env.HOME || ''] }));

// Every lesson starts as a fresh sign-in. The server keeps the account's
// working store, so a till lesson's shop choice would carry into the next
// lesson and filter its lists: put it back on All stores first. Till lessons
// choose their shop on screen.
async function resetWorkingStore(context) {
  const auth = JSON.parse(fs.readFileSync(authPath, 'utf8'));
  const token = (auth.origins || []).flatMap(o => o.localStorage || []).find(e => e.name === 'erp_token')?.value;
  if (!token) return;
  const res = await context.request.post(new URL('/api/v1/me/working-store', base).href, { headers: { Authorization: `Bearer ${token}` }, data: { store: '*' } });
  if (!res.ok()) console.warn(`Working store not reset (${res.status()}); lists may follow the last lesson's shop.`);
}

async function main() {
  const browser = await playwright.chromium.launch({ headless: true });
  const context = await browser.newContext({ storageState: authPath, viewport: { width: 1280, height: 720 }, recordVideo: { dir: outputDir, size: { width: 1280, height: 720 } }, reducedMotion: 'reduce' });
  await resetWorkingStore(context);
  // A recording never prints (472.3): PrintBridge on the recording computer is kept out
  // (its ports, public/print-agent.js), so a print takes the path of a computer without it.
  await context.routeWebSocket(/:(8181|8182|8282|8283|8383|8384|8484|8485)(\/|$)/, ws => ws.close());
  const page = await context.newPage(); page.setDefaultTimeout(18000);
  const apiErrors = [];
  page.on('response', r => { if (new URL(r.url()).pathname.startsWith('/api/') && r.status() >= 400) apiErrors.push({ path: new URL(r.url()).pathname, status: r.status() }); });
  const h = {
    async overlay(kind, message) {
      await page.evaluate(({ kind, message }) => {
        let el = document.getElementById('sop-film-overlay');
        if (!el) { el = document.createElement('div'); el.id = 'sop-film-overlay'; document.body.appendChild(el); }
        el.textContent = message; el.dataset.kind = kind;
        Object.assign(el.style, kind === 'card' ? {
          position: 'fixed', inset: '0', zIndex: '2147483647', display: 'grid', placeItems: 'center',
          background: '#17243a', color: '#fff', font: '700 38px/1.3 system-ui,sans-serif',
          textAlign: 'center', padding: '90px', whiteSpace: 'pre-wrap', pointerEvents: 'none'
        } : {
          position: 'fixed', inset: 'auto 24px 18px 24px', zIndex: '2147483647', display: 'block',
          background: '#17243aef', color: '#fff', font: '600 21px/1.3 system-ui,sans-serif',
          borderRadius: '12px', padding: '15px 20px', textAlign: 'left', whiteSpace: 'normal', pointerEvents: 'none'
        });
      }, { kind, message });
    },
    async open(route, message) {
      await page.goto(base.origin + route, { waitUntil: 'domcontentloaded' });
      await page.locator('#app-root:not(.hidden)').waitFor();
      await page.locator('#view-root').waitFor();
      await this.note(message);
    },
    async note(message) { await this.overlay('caption', message); await page.waitForTimeout(1800); },
    async step(message, action, highlight) {
      await this.overlay('caption', message);
      if (highlight) {
        const target = page.locator(highlight).first();
        // Centred, not merely "in view": the caption bar covers the bottom of
        // the frame, and a target just above the fold sat underneath it.
        await target.evaluate(e => e.scrollIntoView({ block: 'center', inline: 'nearest' })).catch(() => {});
        await target.evaluate(e => { e.style.outline = '3px solid #f6c85f'; e.style.outlineOffset = '3px'; }).catch(() => {});
      }
      await page.waitForTimeout(600);
      const result = await action();
      await page.waitForTimeout(1350);
      return result;
    },
    async type(selector, value) {
      const element = page.locator(selector).first();
      await element.fill(''); await element.pressSequentially(value, { delay: 55 });
    },
    async post(pathname, action) {
      const pending = page.waitForResponse(r => r.request().method() === 'POST' && new URL(r.url()).pathname === pathname, { timeout: 16000 });
      await action(); const response = await pending; const body = await response.json().catch(() => ({}));
      if (!response.ok()) throw new Error(`${pathname} returned ${response.status()}: ${JSON.stringify(body).slice(0, 300)}`);
      return body;
    },
    async saveDoc(doctype) {
      const body = await this.post(`/api/v1/doc/${doctype}`, () => page.locator('#dynamic-modal-form button[type="submit"]').click());
      await page.waitForFunction(() => !document.querySelector('#dynamic-modal')?.classList.contains('open'));
      return body;
    }
  };
  let result, videoPath;
  try {
    await page.goto(base.origin + '/#/view/home', { waitUntil: 'domcontentloaded' });
    await page.locator('#app-root:not(.hidden)').waitFor({ timeout: 12000 });
    if (await page.locator('#login-container:not(.hidden)').count()) throw new Error('Login state expired; refresh the private storage state.');
    await h.overlay('card', `START  •  ${segment.title}\n${segment.actor}`);
    await page.waitForTimeout(2700);
    // A failed step leaves a picture of the screen it stopped on (ask 472),
    // so the cause is seen, not guessed from a timeout.
    result = await scenes[sceneId](page, h, state).catch(async error => {
      await page.screenshot({ path: path.join(outputDir, `${sceneId}-failed.png`) }).catch(() => {});
      throw error;
    });
    await h.overlay('card', `END  •  ${segment.title}\n${result}`);
    await page.waitForTimeout(2800);
    videoPath = await page.video().path();
    fs.writeFileSync(stateFile, JSON.stringify(state, null, 2));
  } finally {
    await context.close(); await browser.close();
  }
  const target = path.join(outputDir, `${sceneId.replaceAll('_', '-')}.webm`);
  fs.copyFileSync(videoPath, target);
  const meta = { scene: sceneId, file: target, bytes: fs.statSync(target).size, recorded_at: new Date().toISOString(), result, api_errors: apiErrors };
  fs.writeFileSync(path.join(outputDir, `${sceneId}.json`), JSON.stringify(meta, null, 2));
  console.log(JSON.stringify(meta));
}
if (validate(project).length) throw new Error('project.json is invalid; run validate.cjs first.');
main().catch(error => { console.error(error.stack || error); process.exitCode = 1; });
