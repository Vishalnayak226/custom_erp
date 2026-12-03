// 419.4-419.7: Settings › Migration. Another system's export (Tally, Busy,
// Marg, Zoho, Vyapar, Shopify, or plain Excel and CSV) is sent whole - files,
// a zip of them, or a Tally XML - and recognised: each sheet or table gets a
// record type and its columns their fields (engines/import_migration.go).
// The owner changes what was read wrongly, fills a value for every row where
// no column gives one, and Loads: the masters the files name but nobody holds
// are made first, then each table goes through a staged import batch in load
// order, parents before children. The page steps the run while it is open;
// a run left mid-way continues from where it stopped.

const SCREEN = 'migration';
const API = '/api/v1/admin/migration/runs';
const esc = (s) => escapeHTMLText(String(s ?? ''));
const num = (n) => esc(formatNumber(n || 0));
const when = (v) => { const d = v ? new Date(v) : null; return d && !Number.isNaN(d.getTime()) ? formatDateTime(d) : ''; };
let openRunID = '';
let stepping = ''; // the run this page is stepping

adoptCss('migration-css', `
.mig-head { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 16px; padding: 12px 16px; }
.mig-notes { margin: 0; padding: 0 16px 12px 32px; }
.mig-part td { vertical-align: top; }
.mig-part .form-select { min-width: 9em; max-width: 220px; }
.mig-cols { padding: 0 16px 12px; }
.mig-cols table .form-select { max-width: 200px; }
.mig-fill { display: flex; flex-wrap: wrap; gap: 8px 12px; padding: 0 16px 12px; }
.mig-fill .form-group { margin: 0; flex: 1 1 10em; max-width: 220px; }
.mig-bar { width: 100%; min-width: 6em; max-width: 220px; height: 8px; }
.mig-new { padding: 24px; display: flex; flex-wrap: wrap; align-items: flex-end; gap: 12px; }
.mig-new .form-group { margin: 0; }
`);

function openRun(id) {
  openRunID = id || '';
  if (typeof setActiveMenu === 'function') setActiveMenu('menu-migration');
  renderView(SCREEN);
}

export async function renderMigrationView(container) {
  const id = openRunID;
  openRunID = '';
  if (id) { await renderRun(container, id); return; }
  const res = await apiFetch(API);
  if (!res) return;
  if (!res.ok) { await showApiError(res, 'Migrations not loaded.'); return; }
  const runs = await res.json();
  const { txnPagedSection, txnRestorePane } = await import('./txn-screen.js' + new URL(import.meta.url).search);

  const form = document.createElement('div');
  form.className = 'table-panel mig-new';
  form.innerHTML = `
    <div class="form-group"><label class="form-label" for="mig-files">Files</label>
      <input id="mig-files" type="file" class="form-input" multiple accept=".xlsx,.csv,.txt,.xml,.zip"></div>
    <button type="button" class="btn btn-primary" id="mig-read">Read files</button>`;
  form.querySelector('#mig-read').addEventListener('click', (event) => {
    const files = [...form.querySelector('#mig-files').files];
    if (!files.length) { showToast('Choose the files.'); return; }
    guardAgainstDoubleSubmit(event.currentTarget, 'Reading…', async () => {
      const fd = new FormData();
      files.forEach(f => fd.append('file', f, f.name));
      const r = await apiUpload(API, fd, 120000).catch(() => null);
      if (!r) { showToast('Files not sent.'); return; }
      if (!r.ok) { await showApiError(r, 'Files not read.'); return; }
      const run = await r.json();
      openRun(run.id);
    });
  });

  const list = document.createElement('div');
  list.className = 'table-panel';
  list.innerHTML = `<div class="table-wrapper"><table>
    <thead><tr><th>Started</th><th>File</th><th>Found</th><th>Status</th><th>Rows</th><th></th></tr></thead>
    <tbody>${runs.length === 0 ? '<tr><td colspan="6" class="text-muted">No migrations yet</td></tr>' : runs.map(r => `<tr>
      <td>${esc(when(r.created_at || r.started_at))}</td><td>${esc(r.file_name)}</td><td>${esc(r.message)}</td><td>${esc(r.status)}</td>
      <td>${num(r.success_rows)} / ${num(r.total_rows)}${r.failed_rows ? ` · ${num(r.failed_rows)} not loaded` : ''}</td>
      <td><button type="button" class="action-btn" data-mig-open="${esc(r.id)}">Open</button></td></tr>`).join('')}</tbody></table></div>`;
  list.addEventListener('click', (e) => {
    const b = e.target.closest('[data-mig-open]');
    if (b) openRun(b.dataset.migOpen);
  });

  container.appendChild(txnPagedSection({ id: SCREEN, title: 'Migration', page: 'New migration', count: runs.length,
    newLabel: 'New migration', form, list }));
  txnRestorePane(SCREEN);
}

// ---- one run ----------------------------------------------------------------

async function loadRun(id) {
  const r = await apiFetch(API + '/' + encodeURIComponent(id));
  if (!r) return null;
  if (!r.ok) { await showApiError(r, 'Migration not loaded.'); return null; }
  return r.json();
}

async function renderRun(container, id) {
  let run = await loadRun(id);
  if (!run) return;
  const panel = document.createElement('div');
  container.appendChild(panel);
  // choices: what the owner changed, by part key - kept with the run, so a
  // second visit starts from them.
  const choices = JSON.parse(JSON.stringify(run.choices || {}));
  let dirty = false;
  const choice = (key) => (choices[key] = choices[key] || {});

  const draw = () => {
    const rep = run.report || { parts: [], types: [] };
    const open = run.status === 'Detected';
    const loading = run.status === 'Loading' || run.status === 'Waiting approval';
    const typeOpts = (sel) => `<option value="-"${sel ? '' : ' selected'}>Leave out</option>` +
      (rep.types || []).map(t => `<option value="${esc(t.doctype)}"${t.doctype === sel ? ' selected' : ''}>${esc(t.label)}</option>`).join('');
    const parts = rep.parts || [];
    const counts = (p) => {
      const c = p.counts || {};
      const bad = (c.invalid || 0) + (c.duplicate || 0) + (c.failed || 0);
      return `${num(c.committed)} loaded${bad ? ` · ${num(bad)} not loaded` : ''}`;
    };
    const pct = (p) => (p.state === 'Done' ? 100 : p.levels > 1 ? Math.floor(p.level * 100 / p.levels) : p.batch_id ? 50 : 0);
    panel.innerHTML = `<div class="page-section-bar"><h1 class="page-title">Migration · ${esc(run.file_name)}</h1>
        <span class="page-section-actions"><button type="button" class="btn btn-secondary" data-mig-back>Back</button>
        ${open ? `<button type="button" class="btn ${dirty ? 'btn-primary' : 'btn-secondary'}" data-mig-check>Check again</button>
          <button type="button" class="btn btn-primary" data-mig-load>Load</button>` : ''}
        ${loading && !stepping ? '<button type="button" class="btn btn-primary" data-mig-go>Continue</button>' : ''}</span></div>
      <div class="table-panel"><div class="mig-head"><strong>${esc(rep.source_label)}</strong>${rep.source !== 'plain' && !rep.source_verified ? '<span class="text-muted">layout unverified</span>' : ''}${rep.source_reason ? `<span class="text-muted">${esc(rep.source_reason)}</span>` : ''}
        <span>${esc(run.status)}</span><span class="text-muted">${esc(run.message)}</span></div>
        ${(rep.notes || []).length ? `<ul class="mig-notes text-muted">${rep.notes.map(n => `<li>${esc(n)}</li>`).join('')}</ul>` : ''}</div>
      <div class="table-panel"><div class="table-wrapper"><table>
        <thead><tr><th>Table</th><th>Rows</th><th>Load as</th><th>${open ? 'Why' : 'Progress'}</th></tr></thead>
        <tbody>${parts.map((p, i) => `<tr class="mig-part">
          <td>${esc(p.name)}${p.sheet ? `<div class="text-muted">${esc(p.file)} › ${esc(p.sheet)}</div>` : p.file !== p.name ? `<div class="text-muted">${esc(p.file)}</div>` : ''}</td>
          <td>${num(p.rows)}${p.header_row > 1 ? `<div class="text-muted">header row ${num(p.header_row)}</div>` : ''}</td>
          <td>${open ? `<select class="form-select" data-mig-type="${i}" aria-label="Load ${esc(p.name)} as">${typeOpts(p.doctype)}</select>`
            : esc(((rep.types || []).find(t => t.doctype === p.doctype) || {}).label || (p.doctype ? p.doctype : 'Left out'))}</td>
          <td>${open ? esc(p.why || p.note || '') + (p.runner_up ? `<div class="text-muted">or ${esc(p.runner_up)}</div>` : '')
            : p.doctype ? `<progress class="mig-bar" max="100" value="${pct(p)}" aria-label="${esc(p.name)}"></progress>
              <div class="text-muted">${esc(p.state || 'Waiting')}${p.levels > 1 ? ` · level ${num(p.level + 1)} of ${num(p.levels)}` : ''} · ${counts(p)}${p.result ? ' · ' + esc(p.result) : ''}${p.batch_id ? ' · ' + esc(p.batch_id) : ''}</div>` : ''}</td></tr>`).join('')}</tbody></table></div></div>
      ${open ? parts.map((p, i) => p.doctype && p.columns ? columnsHTML(p, i) : '').join('') : ''}
      ${(rep.missing || []).length ? `<div class="table-panel"><div class="mig-head"><strong>Not in the ERP yet</strong></div><div class="table-wrapper"><table>
        <thead><tr><th>Type</th><th>Value</th><th>Rows</th><th></th></tr></thead>
        <tbody>${rep.missing.map(m => `<tr><td>${esc(m.doctype)}</td><td>${esc(m.value)}</td><td>${num(m.rows)}</td>
          <td>${m.created ? 'Made · ' + esc(m.created) : m.can_create ? 'Made on Load' : esc(m.why || 'Not made')}</td></tr>`).join('')}</tbody></table></div></div>` : ''}`;
  };

  // columnsHTML: a part's columns and its values for every row.
  const columnsHTML = (p, i) => {
    const rep = p.columns;
    const fieldOf = (f) => (rep.fields || []).find(x => x.field === f) || {};
    const readersFor = (type) => Object.keys(rep.reader_for || {}).filter(k => rep.reader_for[k] === type);
    const rows = (rep.columns || []).map((c, j) => {
      const sel = c.needs_pick ? '?' : c.field;
      const opt = (v, label) => `<option value="${esc(v)}"${v === sel ? ' selected' : ''}>${esc(label)}</option>`;
      const likely = (c.candidates || []).map(x => x.field).filter(Boolean);
      const rs = c.field ? readersFor(fieldOf(c.field).type) : [];
      return `<tr><td>${esc(c.header)}${(c.examples || []).length ? `<div class="text-muted">${esc(c.examples.slice(0, 3).join(' · '))}</div>` : ''}</td>
        <td><select class="form-select" data-mig-col="${i}" data-key="${esc(c.key)}" aria-label="Field for ${esc(c.header)}">
          ${sel === '?' ? opt('?', 'Choose… (left out)') : ''}${opt('', 'Leave out')}
          ${likely.length ? `<optgroup label="Likely">${likely.map(f => opt(f, fieldOf(f).label || f)).join('')}</optgroup>` : ''}
          <optgroup label="All fields">${(rep.fields || []).filter(f => !likely.includes(f.field)).map(f => opt(f.field, f.label || f.field)).join('')}</optgroup></select></td>
        <td>${rs.length ? `<select class="form-select" data-mig-reader="${i}" data-key="${esc(c.key)}" aria-label="Read ${esc(c.header)} as">
          <option value="">As written</option>${rs.map(r => `<option value="${esc(r)}"${r === c.reader ? ' selected' : ''}>${esc(rep.readers[r] || r)}</option>`).join('')}</select>` : ''}</td>
        <td class="text-muted">${esc(c.note || c.reason || '')}</td></tr>`;
    });
    // Fill: every mandatory field no column gives, and what is filled already.
    const fill = p.fill || {};
    const fillFields = [...new Set([...(rep.missing || []), ...Object.keys(fill)])];
    const issues = [];
    if (rep.needs_pick) issues.push(`${rep.needs_pick} to choose`);
    if ((rep.missing || []).length) issues.push('Missing: ' + rep.missing.map(f => fieldOf(f).label || f).join(', '));
    return `<div class="table-panel"><details class="mig-cols-box"${issues.length ? ' open' : ''}>
      <summary class="mig-head"><strong>${esc(p.name)}</strong><span class="text-muted">Columns · ${num((rep.columns || []).length)}${issues.length ? ' · ' + esc(issues.join(' · ')) : ' · ready'}${p.numbered ? ' · codes numbered' : ''}</span></summary>
      <div class="mig-cols table-wrapper"><table><thead><tr><th>Column</th><th>Field</th><th>Read as</th><th></th></tr></thead><tbody>${rows.join('')}</tbody></table></div>
      ${fillFields.length ? `<div class="mig-fill">${fillFields.map(f => `<div class="form-group"><label class="form-label" for="mig-fill-${i}-${esc(f)}">${esc(fieldOf(f).label || f)} · every row</label>
        <input id="mig-fill-${i}-${esc(f)}" class="form-input" data-mig-fill="${i}" data-field="${esc(f)}" value="${esc(fill[f] || '')}"></div>`).join('')}</div>` : ''}
      </details></div>`;
  };

  const partOf = (el, attr) => (run.report.parts || [])[Number(el.dataset[attr])];
  const setColumn = (p, key, patch) => {
    const ch = choice(p.key);
    ch.columns = ch.columns || [];
    let pk = ch.columns.find(x => x.header === key);
    if (!pk) {
      const g = (p.columns.columns || []).find(c => c.key === key) || {};
      pk = { header: key, field: g.needs_pick ? '' : g.field || '', reader: g.reader || '' };
      ch.columns.push(pk);
    }
    Object.assign(pk, patch);
  };
  const changed = () => {
    dirty = true;
    const b = panel.querySelector('[data-mig-check]');
    if (b) { b.classList.add('btn-primary'); b.classList.remove('btn-secondary'); }
  };

  panel.addEventListener('change', (e) => {
    const t = e.target;
    if (t.dataset.migType !== undefined) {
      const p = partOf(t, 'migType');
      choices[p.key] = { doctype: t.value }; // another record type: its columns start over
      check();
      return;
    }
    if (t.dataset.migCol !== undefined) { setColumn(partOf(t, 'migCol'), t.dataset.key, { field: t.value === '?' ? '' : t.value, reader: '' }); changed(); return; }
    if (t.dataset.migReader !== undefined) { setColumn(partOf(t, 'migReader'), t.dataset.key, { reader: t.value }); changed(); return; }
    if (t.dataset.migFill !== undefined) {
      const ch = choice(partOf(t, 'migFill').key);
      ch.fill = ch.fill || {};
      ch.fill[t.dataset.field] = t.value.trim();
      changed();
    }
  });

  // check sends the choices and reads the files again with them.
  const check = async () => {
    const r = await apiFetch(API + '/' + encodeURIComponent(id) + '/detect', { method: 'POST', body: JSON.stringify({ choices }) });
    if (!r) return false;
    if (!r.ok) { await showApiError(r, 'Not checked.'); return false; }
    run = await r.json();
    dirty = false;
    draw();
    return true;
  };

  // step calls the server until the run is done, waits for approval, or
  // stops; it stops too when the page shows something else.
  const step = async (path) => {
    stepping = id;
    draw();
    try {
      let first = true;
      while (stepping === id && panel.isConnected) {
        const r = await apiFetch(API + '/' + encodeURIComponent(id) + '/' + (first ? path : 'continue'), { method: 'POST', body: '{}' });
        first = false;
        if (!r) break;
        if (!r.ok) { await showApiError(r, 'Loading stopped.'); run = await loadRun(id) || run; break; }
        const before = run.message;
        run = await r.json();
        if (panel.isConnected) draw();
        if (run.status !== 'Loading') break;
        if (run.message === before) await new Promise(res => setTimeout(res, 1500)); // another tab is stepping it
      }
    } finally {
      if (stepping === id) stepping = '';
      if (panel.isConnected) draw();
    }
    if (run.status === 'Done') showToast(run.message);
  };

  panel.addEventListener('click', async (e) => {
    if (e.target.closest('[data-mig-back]')) { stepping = ''; openRun(''); return; }
    const b = e.target.closest('[data-mig-check],[data-mig-load],[data-mig-go]');
    if (!b) return;
    b.disabled = true;
    if (b.matches('[data-mig-check]')) { if (!await check()) b.disabled = false; return; }
    if (b.matches('[data-mig-go]')) { await step('continue'); return; }
    if (dirty && !await check()) { b.disabled = false; return; }
    const loads = (run.report.parts || []).filter(p => p.doctype);
    // A table still missing a mandatory field is named here, before the
    // confirm, with the fields as the page shows them (the server refuses too).
    const short = loads.filter(p => ((p.columns || {}).missing || []).length).map(p => {
      const label = (f) => ((p.columns.fields || []).find(x => x.field === f) || {}).label || f;
      return `${p.name}: ${p.columns.missing.map(label).join(', ')}`;
    });
    if (short.length) {
      await showCustomAlert(`Fill for every row, or leave the table out. ${short.join(' · ')}`, 'Missing fields');
      draw();
      return;
    }
    const rows = loads.reduce((n, p) => n + (p.rows || 0), 0);
    const make = (run.report.missing || []).filter(m => m.can_create).length;
    if (!await showCustomConfirm(`Load ${formatNumber(rows)} rows from ${formatNumber(loads.length)} tables${make ? ` and make ${formatNumber(make)} missing masters` : ''}?`, 'Load')) { draw(); return; }
    await step('confirm');
  });

  draw();
  if (run.status === 'Loading' && stepping !== id) step('continue');
}
