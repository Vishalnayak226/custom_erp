// Ask 413: AI product photos (PIM), on the client's own AI portal account.
//  - renderAIPhotosSetup: PIM › AI Photos (admin) - keys, model, size, the
//    standard instructions with their bucket folders, the balance with
//    Recharge, and this month's usage.
//  - renderAIDrafts: PIM › AI Drafts - photos made before 499.2 waiting for
//    approval, and Make photos for many designs or items at once.
//  - attachAIPhotos: the Design / Item form's Images section - each kind's
//    own slot (499.1): Make, Make again, Remove; old drafts to approve.
//  - aiHomeTiles: PIM Home - photos waiting and the balance.
// Server side: engines/pim_ai_photos.go, internal/server/handlers_pim_ai_photos.go.

const QUERY = new URL(import.meta.url).search;
for (const [id, href] of [['view-images-css', '/view-images.css'], ['view-pim-ai-photos-css', '/view-pim-ai-photos.css']]) {
  if (document.getElementById(id)) continue;
  const link = document.createElement('link');
  link.id = id;
  link.rel = 'stylesheet';
  link.href = href + QUERY;
  document.head.appendChild(link);
}

const esc = v => escapeHTMLText(v == null ? '' : String(v));
const usd = n => '$' + (Number(n) || 0).toFixed(2);
const API = '/api/v1/pim/ai-photos';
const MAIN = 'Main Image';

async function getJSON(url) {
  const res = await apiFetch(url);
  if (!res || !res.ok) return null;
  return res.json().catch(() => null);
}

async function postJSON(url, body, failText, opts = {}) {
  const res = await apiFetch(url, { method: 'POST', body: JSON.stringify(body || {}), ...opts });
  if (!res) return null;
  if (!res.ok) { await showApiError(res, failText, 'AI photos'); return null; }
  return res.json().catch(() => ({}));
}

function goPIM(tab) {
  setActiveMenu('menu-pim-' + tab);
  renderView('pim:' + tab);
}

// --- draft tiles ------------------------------------------------------------------

const thumbURLs = new Map();

async function loadDraftThumbs(root) {
  const imgs = [...root.querySelectorAll('img[data-ai-thumb]')];
  const worker = async () => {
    for (let img = imgs.shift(); img; img = imgs.shift()) {
      if (!img.isConnected) continue;
      const id = img.dataset.aiThumb;
      let url = thumbURLs.get(id);
      if (!url) {
        const res = await apiFetch(`${API}/drafts/${encodeURIComponent(id)}/thumbnail`);
        if (!res || !res.ok) { img.alt = 'Not loaded'; continue; }
        url = URL.createObjectURL(await res.blob());
        thumbURLs.set(id, url);
      }
      img.src = url;
    }
  };
  await Promise.all([worker(), worker(), worker(), worker()]);
}

async function openDraft(id, label) {
  const res = await apiFetch(`${API}/drafts/${encodeURIComponent(id)}/file`);
  if (!res) return;
  if (!res.ok) { await showApiError(res, 'This photo could not be opened.', 'AI photos'); return; }
  const url = URL.createObjectURL(await res.blob());
  // 458.1: the shared viewer, which zooms.
  const { openImageViewer } = await import('./image-viewer.js' + new URL(import.meta.url).search);
  openImageViewer(url, { label: label || 'Photo', onClose: () => URL.revokeObjectURL(url) });
}

function draftTile(d, pickable) {
  const kind = d.instruction_name || d.instruction;
  const label = `${d.item} · ${kind}`;
  return `<figure class="img-tile${d.media_role === MAIN ? ' is-main' : ''}">
      <button type="button" class="img-tile-view" data-ai-view="${esc(d.id)}" data-ai-label="${esc(label)}" aria-label="Open ${esc(label)}"><img data-ai-thumb="${esc(d.id)}" alt="${esc(label)}"></button>
      <span class="img-tile-badge">AI</span>
      <figcaption class="ai-cap">${pickable ? `<label><input type="checkbox" data-ai-pick="${esc(d.id)}"> ${esc(d.item)}</label>` : ''}<span>${esc(kind)}</span></figcaption>
      <div class="img-tile-actions"><button type="button" class="btn btn-outline btn-sm" data-ai-approve="${esc(d.id)}">Approve</button><button type="button" class="btn btn-outline btn-sm" data-ai-reject="${esc(d.id)}">Reject</button></div>
    </figure>`;
}

async function decide(kind, id) {
  return !!(await postJSON(`${API}/drafts/${encodeURIComponent(id)}/${kind}`, {},
    kind === 'approve' ? 'The photo could not be approved.' : 'The photo could not be rejected.'));
}

// instructionChecks: one tick per instruction that is on; the auto ones start ticked.
function instructionChecks(list) {
  return (list || []).filter(x => x.on).map(x =>
    `<label class="img-drive-check"><input type="checkbox" data-ai-ins="${esc(x.key)}" ${x.auto ? 'checked' : ''}> ${esc(x.name)}</label>`).join('');
}

function pickedInstructions(root) {
  return [...root.querySelectorAll('[data-ai-ins]:checked')].map(el => el.dataset.aiIns);
}

async function startRun(owners, instructions, unknown) {
  // 481.1c: a photo whose call was cut off may already be paid; making it again may pay again.
  const again = (unknown || []).filter(u => owners.some(o => o.code === u.code) && instructions.includes(u.instruction));
  if (again.length && !await showCustomConfirm(`${again.map(u => `${u.code} · ${u.instruction}`).join(', ')}: outcome unknown, it may already be paid. Make again? It may pay again.`, 'Make again')) return '';
  again.forEach(u => unknown.splice(unknown.indexOf(u), 1)); // asked once
  const out = await postJSON(`${API}/runs`, { owners, instructions }, 'The photos could not be started.', { commandKey: 'pim.ai_photos.run' });
  if (!out) return '';
  if (out.job_id) trackTask(`job:${out.job_id}`, 'AI photos'); // 297.3: the Tasks bar
  showToast('Making photos.', { variant: 'success' });
  return out.job_id || '';
}

// whenRunEnds calls done once the run stops, while root is still on screen.
function whenRunEnds(jobID, root, done) {
  if (!jobID) return;
  const tick = async () => {
    if (!root.isConnected) return;
    const r = await getJSON(`${API}/runs/${encodeURIComponent(jobID)}`);
    if (!root.isConnected) return;
    if (r && !r.running) { done(r); return; }
    setTimeout(tick, 4000);
  };
  setTimeout(tick, 4000);
}

// --- PIM › AI Photos (setup, admin) ------------------------------------------------

function balanceHtml(b, rechargeURL) {
  const recharge = rechargeURL ? `<a class="btn btn-secondary btn-sm" href="${esc(rechargeURL)}" target="_blank" rel="noopener noreferrer">Recharge</a>` : '';
  const line = !b ? 'Balance not read'
    : b.known ? `<b>${usd(b.balance_usd)}</b> left${b.images_left ? ` · about ${esc(b.images_left)} photos` : ''} · ${usd(b.used_usd)} used`
    : esc(b.error || 'Balance not known');
  return `<div class="ai-row"><span class="ai-balance">${line}</span><button type="button" class="btn btn-outline btn-sm" data-ai-refresh>Refresh</button>${recharge}</div>`;
}

function usageHtml(u) {
  if (!u) return '';
  const cells = [['Photos', u.images], ['Approved', u.approved], ['Rejected', u.rejected], ['Waiting', u.drafts],
    ['Tokens', Number(u.tokens || 0).toLocaleString()], ['Cost', usd(u.cost_usd)]];
  if (u.unsaved) cells.splice(4, 0, ['Not saved', u.unsaved]); // 481.1c: paid, waits for the next Make
  if (u.unknown) cells.splice(4, 0, ['Unknown', u.unknown]);
  return `<div class="ai-usage">${cells.map(([k, n]) => `<div><span class="text-muted">${k}</span><b>${esc(n)}</b></div>`).join('')}</div>`;
}

function stateHtml(v) {
  const drive = v.drive_on ? '' : '<div class="img-drive-state">Image drive is off (Configuration › Integrations).</div>';
  const on = v.enabled ? '<div class="img-drive-state is-on">On</div>'
    : `<div class="img-drive-state">${v.configured ? 'Off' : 'Not set up'}</div>`;
  return on + drive;
}

function field(id, label, input, wide) {
  return `<div class="form-group${wide ? ' is-wide' : ''}"><label class="form-label" for="ai-${id}">${esc(label)}</label>${input}</div>`;
}

function setupFormHtml(v, models) {
  const stored = set => set ? 'Stored - leave blank to keep it' : '';
  const options = (list, cur) => list.map(x => `<option${x === cur ? ' selected' : ''}>${esc(x)}</option>`).join('');
  // 431.3: the portal's models as a drop-down; a saved model the list no longer has stays on it.
  const modelOptions = (first, cur) => [`<option value="">${esc(first)}</option>`]
    .concat(cur && !models.some(m => m.id === cur) ? [`<option value="${esc(cur)}" selected>${esc(cur)}</option>`] : [])
    .concat(models.map(m => `<option value="${esc(m.id)}"${m.id === cur ? ' selected' : ''}>${esc(m.name && m.name !== m.id ? `${m.name} · ${m.id}` : m.id)}</option>`)).join('');
  // With no list (outside calls off, the portal not answering) the model is typed, so setup never dead-ends.
  const modelField = (attrs, first, cur, hint) => (models.length
    ? `<select class="form-input" ${attrs}>${modelOptions(first, cur)}</select>`
    : `<input class="form-input" ${attrs} value="${esc(cur)}" placeholder="${esc(hint)}">`);
  // 427.1: "cutout" is Cloudflare's background removal, which takes no model or prompt.
  const rows = (v.instructions || []).map(x => {
    const cut = x.maker === 'cutout';
    return `<tr data-key="${esc(x.key)}">
      <td><input type="checkbox" data-ins="on" aria-label="${esc(x.name)} on" ${x.on ? 'checked' : ''}></td>
      <td><input class="form-input" data-ins="name" value="${esc(x.name)}" aria-label="Name"></td>
      <td><select class="form-input" data-ins="maker" aria-label="Made by"><option value="">OpenRouter</option><option value="cutout"${cut ? ' selected' : ''}>Cloudflare cut-out</option></select></td>
      <td><input type="checkbox" data-ins="auto" aria-label="${esc(x.name)} on first upload" ${x.auto ? 'checked' : ''}></td>
      <td><select class="form-input" data-ins="role" aria-label="Role">${options(v.roles || [], x.role)}</select></td>
      <td><input class="form-input" data-ins="folder" value="${esc(x.folder)}" aria-label="Folder"></td>
      <td>${modelField(`data-ins="model" aria-label="Model"${cut ? ' disabled' : ''}`, 'Default', x.model || '', 'Default')}</td>
      <td><textarea class="form-input" data-ins="prompt" rows="3" aria-label="Prompt"${cut ? ' disabled' : ''}>${esc(x.prompt)}</textarea></td>
    </tr>`;
  }).join('');
  // 492.2, 494.2: text boxes shown as dots (.secret-input), not type=password - Edge and
  // Chrome fill the saved ERP login into a password box, which Save would store as the key.
  return `
    <label class="img-drive-check"><input type="checkbox" id="ai-enabled" ${v.enabled ? 'checked' : ''}> AI photos on</label>
    <div class="img-drive-grid">
      ${field('api_key', 'API key', `<input type="text" class="form-input secret-input" id="ai-api_key" autocomplete="off" spellcheck="false" placeholder="${esc(stored(v.api_key_set))}">`)}
      ${field('management_key', 'Management key', `<input type="text" class="form-input secret-input" id="ai-management_key" autocomplete="off" spellcheck="false" placeholder="${esc(stored(v.management_key_set))}">`)}
      ${field('model', 'Model', modelField('id="ai-model"', 'Choose…', v.model || '', 'google/gemini-2.5-flash-image'))}
      ${field('resolution', 'Size', `<select class="form-input" id="ai-resolution">${options(v.resolutions || [], v.resolution)}</select>`)}
      ${field('bucket', 'Bucket', `<input class="form-input" id="ai-bucket" value="${esc(v.bucket)}" placeholder="${esc(v.drive_bucket || '')}">`)}
      ${field('rule', 'Rule for every photo', `<textarea class="form-input" id="ai-rule" rows="2">${esc(v.rule)}</textarea>`, true)}
      ${field('cutout_account_id', 'Cloudflare account ID', `<input class="form-input" id="ai-cutout_account_id" autocomplete="off" value="${esc(v.cutout_account_id || '')}">`)}
      ${field('cutout_token', 'Cloudflare token', `<input type="text" class="form-input secret-input" id="ai-cutout_token" autocomplete="off" spellcheck="false" placeholder="${esc(stored(v.cutout_token_set))}">`)}
    </div>
    ${v.management_key_set ? '<label class="img-drive-check"><input type="checkbox" id="ai-clear-mk"> Remove management key</label>' : ''}
    ${v.cutout_token_set ? '<label class="img-drive-check"><input type="checkbox" id="ai-clear-cf"> Remove Cloudflare token</label>' : ''}
    ${v.api_key_set || v.cutout_token_set ? '<label class="img-drive-check"><input type="checkbox" id="ai-clear-keys"> Remove keys</label>' : ''}
    <label class="img-drive-check"><input type="checkbox" id="ai-auto" ${v.auto_on_upload ? 'checked' : ''}> Make on first upload</label>
    <div class="ai-table-wrap"><table class="ai-ins">
      <thead><tr><th>On</th><th>Name</th><th>Made by</th><th>First upload</th><th>Role</th><th>Folder</th><th>Model</th><th>Prompt</th></tr></thead>
      <tbody>${rows}</tbody>
    </table></div>
    <div class="img-drive-actions">
      <button type="button" class="btn btn-secondary" id="ai-test">Test keys</button>
      <button type="button" class="btn btn-primary" id="ai-save">Save</button>
      <span class="img-none" id="ai-result" aria-live="polite"></span>
    </div>`;
}

function readSetup(panel) {
  const q = sel => panel.querySelector(sel);
  const val = sel => (q(sel) ? q(sel).value.trim() : '');
  return {
    enabled: q('#ai-enabled').checked,
    api_key: val('#ai-api_key'),
    management_key: val('#ai-management_key'),
    clear_management_key: !!(q('#ai-clear-mk') && q('#ai-clear-mk').checked),
    clear_keys: !!(q('#ai-clear-keys') && q('#ai-clear-keys').checked),
    cutout_account_id: val('#ai-cutout_account_id'),
    cutout_token: val('#ai-cutout_token'),
    clear_cutout_token: !!(q('#ai-clear-cf') && q('#ai-clear-cf').checked),
    bucket: val('#ai-bucket'),
    model: val('#ai-model'),
    resolution: val('#ai-resolution'),
    auto_on_upload: q('#ai-auto').checked,
    rule: val('#ai-rule'),
    instructions: [...panel.querySelectorAll('tr[data-key]')].map(tr => {
      const get = name => tr.querySelector(`[data-ins="${name}"]`);
      return {
        key: tr.dataset.key,
        name: get('name').value.trim(),
        prompt: get('prompt').value.trim(),
        role: get('role').value,
        folder: get('folder').value.trim(),
        model: get('model').value.trim(),
        maker: get('maker').value,
        on: get('on').checked,
        auto: get('auto').checked
      };
    })
  };
}

export async function renderAIPhotosSetup(container) {
  const panel = document.createElement('section');
  panel.className = 'table-panel ai-page';
  panel.innerHTML = '<h2 class="ai-h">AI Photos</h2><span class="img-none">Loading…</span>';
  container.appendChild(panel);
  const res = await apiFetch('/api/v1/admin/ai-photos');
  if (!res || !res.ok) {
    panel.innerHTML = '<h2 class="ai-h">AI Photos</h2><div class="img-drive-state">Only an administrator can set AI photos.</div>';
    return;
  }
  const v = await res.json();
  const [modelList, status] = await Promise.all([
    getJSON('/api/v1/admin/ai-photos/models'),
    getJSON(`${API}/status?balance=1`)
  ]);
  const models = Array.isArray(modelList) ? modelList : [];
  let recharge = (status && status.recharge_url) || v.recharge_url;
  // The balance and this month's usage: their own box, filled from the status answer.
  const statusHtml = st => (st && st.enabled
    ? `${balanceHtml(st.balance, recharge)}<h3 class="ai-h3">This month</h3>${usageHtml(st.usage)}` : '');
  const paint = (view, st) => {
    panel.innerHTML = `
    <h2 class="ai-h">AI Photos</h2>
    ${stateHtml(view)}
    <div class="ai-block" data-ai-status>${statusHtml(st)}</div>
    <h3 class="ai-h3">Setup</h3>
    ${setupFormHtml(view, models)}`;
  };
  let statusSeq = 0;
  const loadStatus = async (query, btn) => {
    const seq = ++statusSeq;
    const fresh = await getJSON(`${API}/status?${query}`);
    if (seq !== statusSeq || !panel.isConnected) return;
    if (!fresh) { if (btn) btn.disabled = false; return; }
    recharge = fresh.recharge_url || recharge;
    const box = panel.querySelector('[data-ai-status]');
    if (box) box.innerHTML = statusHtml(fresh);
  };
  paint(v, status);

  // 492.3: one set of listeners on the panel, so a repaint after Save keeps them.
  panel.addEventListener('change', e => {
    const maker = e.target.closest('[data-ins="maker"]');
    if (!maker) return;
    const tr = maker.closest('tr');
    for (const name of ['model', 'prompt']) tr.querySelector(`[data-ins="${name}"]`).disabled = maker.value === 'cutout';
  });

  const send = async (btn, url, busy) => {
    const result = panel.querySelector('#ai-result');
    btn.disabled = true;
    result.textContent = busy;
    const out = await postJSON(url, readSetup(panel), 'AI photos did not accept the setup.');
    btn.disabled = false;
    result.textContent = '';
    return out;
  };
  panel.addEventListener('click', async e => {
    const btn = e.target.closest('[data-ai-refresh], #ai-test, #ai-save');
    if (!btn || btn.disabled) return;
    if (btn.matches('[data-ai-refresh]')) {
      btn.disabled = true;
      await loadStatus('refresh=1', btn);
    } else if (btn.id === 'ai-test') {
      const b = await send(btn, '/api/v1/admin/ai-photos/test', 'Testing…');
      if (b) showToast(b.known ? `Keys work · ${usd(b.balance_usd)} left` : 'Keys work', { variant: 'success' });
    } else {
      // 492.3: the save's answer is the stored setup, so the page repaints from it
      // at once; it no longer reloads itself and waits on the portal's model list.
      const saved = await send(btn, '/api/v1/admin/ai-photos', 'Saving…');
      if (!saved || !panel.isConnected) return;
      showToast('AI photos saved.', { variant: 'success' });
      statusSeq++; // an older balance answer must not paint over this
      paint(saved, null);
      if (saved.enabled) loadStatus('balance=1');
    }
  });
}

// --- PIM › AI Drafts -----------------------------------------------------------------

function lastRunHtml(r) {
  if (!r) return '';
  if (r.running) return `<div class="img-drive-state is-on">Making… ${esc(r.percent)}%</div>`;
  const parts = [`made ${r.made}`, r.skipped ? `skipped ${r.skipped}` : '', r.failed ? `failed ${r.failed}` : ''].filter(Boolean).join(' · ');
  const fails = (r.failures || []).map(f => `<li>${esc(f.code)} · ${esc(f.instruction)}: ${esc(f.reason)}</li>`).join('');
  return `<div class="img-drive-state">Last run: ${esc(parts)}${r.stopped ? ' · ' + esc(r.stopped) : ''}</div>
    ${fails ? `<details class="img-copy-fails"><summary>Not made</summary><ul>${fails}</ul></details>` : ''}`;
}

function makeFormHtml(instructions) {
  return `<div class="img-drive-grid">
      ${field('make-kind', 'Kind', '<select class="form-input" id="ai-make-kind"><option value="ProductFamily">Design</option><option value="Item">Item</option></select>')}
      ${field('make-codes', 'Codes', '<textarea class="form-input" id="ai-make-codes" rows="4" placeholder="One per line"></textarea>', true)}
    </div>
    <div class="ai-row">${instructionChecks(instructions)}</div>
    <div class="img-drive-actions"><button type="button" class="btn btn-primary" data-ai-make-go>Start</button></div>`;
}

export async function renderAIDrafts(container) {
  const panel = document.createElement('section');
  panel.className = 'table-panel ai-page';
  panel.innerHTML = '<h2 class="ai-h">AI Drafts</h2><span class="img-none">Loading…</span>';
  container.appendChild(panel);
  const status = await getJSON(`${API}/status`);
  if (!status) { panel.remove(); renderErrorPanel(container, 'Unable to load AI drafts.', () => renderView('pim:ai-drafts')); return; }
  // Off, drafts already made can still be approved or rejected; only Make is gone.
  panel.innerHTML = `
    <h2 class="ai-h">AI Drafts</h2>
    ${status.enabled ? '' : '<div class="img-drive-state">AI photos are off.</div>'}
    <div class="ai-row">
      ${status.enabled ? '<button type="button" class="btn btn-primary" data-ai-make-open>Make photos</button>' : ''}
      <label class="img-drive-check"><input type="checkbox" data-ai-all> All</label>
      <button type="button" class="btn btn-secondary" data-ai-bulk="approve" disabled>Approve</button>
      <button type="button" class="btn btn-secondary" data-ai-bulk="reject" disabled>Reject</button>
    </div>
    ${status.enabled ? `<div class="ai-make" hidden>${makeFormHtml(status.instructions)}</div>` : ''}
    <div class="ai-last">${lastRunHtml(status.last_run)}</div>
    <div class="img-strip ai-list"><span class="img-none">Loading…</span></div>`;
  const list = panel.querySelector('.ai-list');
  const bulkButtons = [...panel.querySelectorAll('[data-ai-bulk]')];
  const picked = () => [...list.querySelectorAll('[data-ai-pick]:checked')].map(el => el.dataset.aiPick);
  const syncBulk = () => { const n = picked().length; bulkButtons.forEach(b => { b.disabled = !n; }); };

  const load = async () => {
    const drafts = await getJSON(`${API}/drafts?limit=200`);
    if (!list.isConnected) return;
    if (!drafts) { list.innerHTML = '<span class="img-none">Drafts could not be loaded.</span>'; return; }
    list.innerHTML = drafts.length ? drafts.map(d => draftTile(d, true)).join('') : '<span class="img-none">No photos waiting.</span>';
    panel.querySelector('[data-ai-all]').checked = false;
    syncBulk();
    loadDraftThumbs(list);
  };
  const follow = jobID => {
    panel.querySelector('.ai-last').innerHTML = lastRunHtml({ running: true, percent: 0 });
    whenRunEnds(jobID, panel, r => { panel.querySelector('.ai-last').innerHTML = lastRunHtml(r); load(); });
  };
  if (status.last_run && status.last_run.running) follow(status.last_run.job_id);

  panel.addEventListener('change', e => {
    if (e.target.matches('[data-ai-all]')) list.querySelectorAll('[data-ai-pick]').forEach(el => { el.checked = e.target.checked; });
    if (e.target.matches('[data-ai-all],[data-ai-pick]')) syncBulk();
  });
  panel.addEventListener('click', async e => {
    const el = e.target.closest('[data-ai-make-open],[data-ai-make-go],[data-ai-bulk],[data-ai-view],[data-ai-approve],[data-ai-reject]');
    if (!el) return;
    if (el.dataset.aiMakeOpen !== undefined) {
      const form = panel.querySelector('.ai-make');
      form.hidden = !form.hidden;
      if (!form.hidden) panel.querySelector('#ai-make-codes').focus();
    } else if (el.dataset.aiMakeGo !== undefined) {
      const codes = [...new Set(panel.querySelector('#ai-make-codes').value.split(/[\s,;]+/).map(s => s.trim()).filter(Boolean))];
      const kinds = pickedInstructions(panel.querySelector('.ai-make'));
      if (!codes.length || !kinds.length) { showToast(codes.length ? 'Tick a kind of photo.' : 'Enter a code.', { variant: 'warning' }); return; }
      const doctype = panel.querySelector('#ai-make-kind').value;
      el.disabled = true;
      const jobID = await startRun(codes.map(code => ({ doctype, code })), kinds, status.unknown);
      el.disabled = false;
      if (jobID) { panel.querySelector('.ai-make').hidden = true; panel.querySelector('#ai-make-codes').value = ''; follow(jobID); }
    } else if (el.dataset.aiBulk) {
      const kind = el.dataset.aiBulk;
      const ids = picked();
      if (!ids.length) return;
      if (kind === 'reject' && !await showCustomConfirm(`Reject ${ids.length} photo${ids.length === 1 ? '' : 's'}? Their files are deleted.`, 'Reject photos')) return;
      bulkButtons.forEach(b => { b.disabled = true; });
      let done = 0;
      for (const id of ids) { if (!await decide(kind, id)) break; done++; }
      if (done) showToast(`${done} ${kind === 'approve' ? 'approved' : 'rejected'}.`, { variant: 'success' });
      await load();
    } else if (el.dataset.aiView) {
      openDraft(el.dataset.aiView, el.dataset.aiLabel);
    } else if (el.dataset.aiApprove) {
      el.disabled = true;
      if (await decide('approve', el.dataset.aiApprove)) showToast('Approved.', { variant: 'success' });
      await load();
    } else if (el.dataset.aiReject) {
      if (!await showCustomConfirm('Reject this photo? Its file is deleted.', 'Reject photo')) return;
      el.disabled = true;
      await decide('reject', el.dataset.aiReject);
      await load();
    }
  });
  await load();
}

// --- the Design / Item form ------------------------------------------------------------

// slotTile (499.1): one kind's slot - its photo with Make again and Remove, or
// an empty slot with Make. A made photo is an ordinary image, so its thumbnail,
// viewer and Remove are the Images section's own (data-img-*).
function slotTile(kind, photo, code, making) {
  const label = `${code} · ${kind.name}`;
  const make = making
    ? '<span class="img-none">Making…</span>'
    : `<button type="button" class="btn btn-outline btn-sm" data-ai-slot="${esc(kind.key)}"${kind.off ? ' disabled' : ''}>${photo ? 'Make again' : 'Make'}</button>`;
  const remove = photo ? `<button type="button" class="btn btn-outline btn-sm" data-img-remove="${esc(photo.id)}" data-img-ai="1">Remove</button>` : '';
  const view = photo
    ? `<button type="button" class="img-tile-view" data-img-view="${esc(photo.id)}" data-img-label="${esc(label)}" aria-label="Open ${esc(label)}"><img data-img-id="${esc(photo.id)}" alt="${esc(label)}"></button><span class="img-tile-badge">AI</span>`
    : `<div class="ai-slot-empty">Empty</div>`;
  return `<figure class="img-tile ai-slot${photo ? '' : ' is-empty'}">
      ${view}
      <figcaption class="ai-cap"><span>${esc(kind.name)}</span></figcaption>
      <div class="img-tile-actions">${make}${remove}</div>
    </figure>`;
}

// attachAIPhotos: the Design / Item form's AI photo slots (499.1, 499.2). Each
// switched-on kind has its own slot; a made photo goes straight in, making it
// again replaces it, Remove deletes it. Drafts made before 499.2 still show
// here to approve or reject. Returns { paint(images) } for the Images section
// to call after each load, or null while AI photos are off.
export async function attachAIPhotos(section, doctype, code, reload, fillThumbs) {
  const status = await getJSON(`${API}/status`);
  if (!section || !section.isConnected || !status || !status.enabled) return null;
  const box = document.createElement('div');
  box.className = 'ai-record';
  section.appendChild(box);
  let images = [];
  const making = new Set();
  const kinds = () => {
    const list = (status.instructions || []).map(k => ({ key: k.key, name: k.name }));
    for (const m of images) { // a kind switched off since keeps its photo until removed
      if (m.ai_kind && !list.some(k => k.key === m.ai_kind)) list.push({ key: m.ai_kind, name: m.ai_kind, off: true });
    }
    return list;
  };
  const paint = async () => {
    const drafts = (await getJSON(`${API}/drafts?code=${encodeURIComponent(code)}&limit=50`)) || [];
    if (!box.isConnected) return;
    const list = kinds();
    const empty = list.filter(k => !k.off && !making.has(k.key) && !images.some(m => m.ai_kind === k.key));
    box.innerHTML = `<div class="ai-row"><span class="img-kind">AI photos</span>
        ${empty.length > 1 ? '<button type="button" class="btn btn-outline btn-sm" data-ai-fill>Make all empty</button>' : ''}</div>
      <div class="img-strip">${list.map(k => slotTile(k, images.find(m => m.ai_kind === k.key), code, making.has(k.key))).join('')}</div>
      ${drafts.length ? `<div class="ai-row"><span class="img-kind">Waiting from before</span></div><div class="img-strip">${drafts.map(d => draftTile(d, false)).join('')}</div>` : ''}`;
    if (fillThumbs) fillThumbs(box);
    loadDraftThumbs(box);
  };
  const make = async keys => {
    keys.forEach(k => making.add(k));
    await paint();
    const jobID = await startRun([{ doctype, code }], keys, status.unknown);
    if (!jobID) { keys.forEach(k => making.delete(k)); await paint(); return; }
    whenRunEnds(jobID, box, async () => { keys.forEach(k => making.delete(k)); await reload(); });
  };
  box.addEventListener('click', async e => {
    const el = e.target.closest('[data-ai-slot],[data-ai-fill],[data-ai-view],[data-ai-approve],[data-ai-reject]');
    if (!el) return;
    if (el.dataset.aiSlot) {
      const key = el.dataset.aiSlot;
      const kind = kinds().find(k => k.key === key);
      if (images.some(m => m.ai_kind === key) && !await showCustomConfirm(`Make ${kind ? kind.name : key} again? The photo in its slot is replaced.`, 'Make again')) return;
      await make([key]);
    } else if (el.dataset.aiFill !== undefined) {
      await make(kinds().filter(k => !k.off && !making.has(k.key) && !images.some(m => m.ai_kind === k.key)).map(k => k.key));
    } else if (el.dataset.aiView) {
      openDraft(el.dataset.aiView, el.dataset.aiLabel);
    } else if (el.dataset.aiApprove) {
      el.disabled = true;
      if (await decide('approve', el.dataset.aiApprove)) await reload();
      else await paint();
    } else if (el.dataset.aiReject) {
      if (!await showCustomConfirm('Reject this photo? Its file is deleted.', 'Reject photo')) return;
      el.disabled = true;
      await decide('reject', el.dataset.aiReject);
      await paint();
    }
  });
  return { paint: list => { images = (list || []).filter(m => m.ai_kind); return paint(); } };
}

// --- PIM Home ------------------------------------------------------------------------

export async function aiHomeTiles(grid) {
  const st = await getJSON(`${API}/status?balance=1`);
  if (!grid || !grid.isConnected || !st || !st.enabled) return;
  const isAdmin = !!(state.permissions && state.permissions.isAdmin);
  const tiles = [['ai-drafts', 'AI photos waiting', esc(st.waiting || 0)]];
  if (st.balance && st.balance.known) tiles.push([isAdmin ? 'ai-photos' : 'ai-drafts', 'AI balance', usd(st.balance.balance_usd)]);
  grid.insertAdjacentHTML('beforeend', tiles.map(([tab, label, value]) =>
    `<button class="table-panel pim-dashboard-card s-d5a21b" data-ai-tile="${tab}"><div class="text-muted s-6cb285">${label}</div><div class="s-de7088">${value}</div></button>`).join(''));
  grid.querySelectorAll('[data-ai-tile]').forEach(tile => tile.addEventListener('click', () => goPIM(tile.dataset.aiTile)));
}
