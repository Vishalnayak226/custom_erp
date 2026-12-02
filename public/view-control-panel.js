// Stage 65.5 (the user, 2026-10-16: "a page where I can see all clients and
// what access I gave, release and all other control, where hosted and
// everything"): the platform operator's Control Panel. It gathers
// GET /api/v1/platform/control-panel; changes stay on the screens that own
// them (Tenant Entitlements for modules, the Data Console for records), which
// each row opens with that client already chosen. Stage 65.6 adds the two the
// page makes itself: Pause/Resume and the free trial (POST .../status, .../trial).
//
// 288.1 (ask 288): one page per job. Each is "control-panel:<page>" with its
// own Settings › Platform entry (the Stage 155 pattern); the bare view is the
// four tiles, and a tile opens its page.
//
// BLD-041: native ES module, loaded on first authorized view visit; shared app
// services (apiFetch, escapeHTMLText, renderView...) resolve from the shell.

const CP_PAGES = {
  home: ['menu-control-panel', 'Control Panel'],
  clients: ['menu-cp-clients', 'Clients'],
  releases: ['menu-cp-releases', 'Releases'],
  certificates: ['menu-cp-certificates', 'Certificates'],
  queries: ['menu-cp-queries', 'Slow queries'],
  load: ['menu-cp-load', 'Server load'],
  storage: ['menu-cp-storage', 'Storage'],
  plan: ['menu-cp-plan', 'Query plan'],
  maturity: ['menu-cp-maturity', 'Capability maturity'],
};
const go = (pg) => renderView(pg === 'home' ? 'control-panel' : `control-panel:${pg}`);
// A Slow queries row hands its statement to the Query plan page.
let planDraft = '';

const when = (v) => {
  if (!v) return '<span class="text-muted">&mdash;</span>';
  const d = new Date(v);
  return isNaN(d) ? escapeHTMLText(String(v)) : escapeHTMLText(formatDateTime(d));
};
const day = (v) => {
  if (!v) return '<span class="text-muted">&mdash;</span>';
  const d = new Date(v);
  return isNaN(d) ? escapeHTMLText(String(v)) : escapeHTMLText(formatDateTime(d, true));
};
const size = (b) => (b > 1048576 ? `${(b / 1048576).toFixed(1)} MB` : b > 1024 ? `${Math.round(b / 1024)} KB` : `${b || 0} B`);
// Stage 49.11.7: how old a client's newest backup is - red when stale or none.
const ago = (v) => {
  const h = (Date.now() - new Date(v).getTime()) / 3600000;
  return h < 1 ? 'under 1h ago' : h < 48 ? `${Math.round(h)}h ago` : `${Math.round(h / 24)}d ago`;
};
const backupCell = (c) => {
  if (!c.last_backup_at) return '<span class="s-bcacc0">none</span>';
  const text = escapeHTMLText(ago(c.last_backup_at));
  return c.backup_stale ? `<span class="s-bcacc0" title="${escapeHTMLText(formatDateTime(c.last_backup_at))}">${text}</span>` : `<span title="${escapeHTMLText(formatDateTime(c.last_backup_at))}">${text}</span>`;
};

function statusBadge(c) {
  const s = (c.status || 'active').toLowerCase();
  // A trial that ran out stops the client while its registry status stays
  // active (engines/tenant_trial.go) - say what the users actually get.
  if (s === 'active' && c.trial_ended) return '<span class="badge badge-warning">paused</span> <span class="badge badge-warning">trial ended</span>';
  const cls = s === 'active' ? 'badge-success' : s === 'suspended' ? 'badge-warning' : 'badge-danger';
  return `<span class="badge ${cls}">${escapeHTMLText(c.status || 'active')}</span>`
    + (c.is_sandbox ? ` <span class="badge badge-secondary" title="${c.sandbox_expires_at ? 'Expires ' + escapeHTMLText(c.sandbox_expires_at) : ''}">sandbox</span>` : '')
    + (c.legal_hold ? ' <span class="badge badge-danger">legal hold</span>' : '')
    + (c.trial_ended ? ' <span class="badge badge-warning">trial ended</span>' : c.trial_ends_at ? ' <span class="badge badge-secondary">trial</span>' : '');
}

// Stage 65.6: when the trial ends, or how long it has left.
function trialNote(c) {
  if (!c.trial_ends_at) return '';
  if (c.trial_ended) return `<div class="text-muted s-6cb285">paused by trial end, ${when(c.trial_ends_at)}</div>`;
  const left = Math.max(1, Math.ceil((new Date(c.trial_ends_at) - Date.now()) / 86400000));
  return `<div class="text-muted s-6cb285">trial ends ${day(c.trial_ends_at)} &middot; ${left} day${left === 1 ? '' : 's'} left</div>`;
}

// Pause/Resume and the trial buttons. None on the operator's own client: the
// server refuses those (it would lock the operator out of this page).
function lifecycleActions(c, i, own) {
  if (own) return '<div class="text-muted s-dde55e">your client</div>';
  const s = (c.status || 'active').toLowerCase();
  const open = s === 'active' || s === 'suspended';
  // A second line under Modules / Data, so five buttons do not push the
  // column off the page.
  return '<div class="s-96ad60">'
    + (s === 'active' && c.url ? `<button class="action-btn" type="button" data-cp-signin="${i}" title="Open this client as its Super Admin in a new tab">Open</button>` : '')
    + (s === 'active' ? `<button class="action-btn" type="button" data-cp-status="pause" data-cp-i="${i}">Pause</button>` : '')
    + (s === 'suspended' ? `<button class="action-btn" type="button" data-cp-status="resume" data-cp-i="${i}">Resume</button>` : '')
    + (open && !c.is_sandbox ? `<button class="action-btn" type="button" data-cp-trial="${i}">${c.trial_ends_at ? 'Extend trial' : 'Trial'}</button>` : '')
    + (open && c.trial_ends_at ? `<button class="action-btn" type="button" data-cp-paid="${i}">Mark paid</button>` : '')
    + '</div>';
}

const plainDay = (v) => formatDateTime(v, true);

async function renderControlPanelView(container) {
  const pg = CP_PAGES[currentViewTab] ? currentViewTab : 'home';
  currentViewTab = pg === 'home' ? '' : pg;
  setActiveMenu(CP_PAGES[pg][0]);
  const header = document.createElement('div');
  header.className = 'page-header';
  header.innerHTML = `
    <div class="page-title-section">
      <h1 class="page-title">${CP_PAGES[pg][1]}</h1>
    </div>
    <button class="btn btn-outline" id="cp-refresh" type="button">Refresh</button>
  `;
  container.appendChild(header);
  header.querySelector('#cp-refresh').addEventListener('click', () => go(pg));

  const res = await apiFetch('/api/v1/platform/control-panel');
  if (!res) return;
  if (res.status === 403) {
    const p = document.createElement('div');
    p.className = 'table-panel';
    p.innerHTML = `<p class="s-287f77">Only a <b>platform operator</b> can open the Control Panel. The server setting <code>ERP_PLATFORM_OPERATORS</code> lists who that is (Admin Guide &sect;C.7).</p>`;
    container.appendChild(p);
    return;
  }
  if (!res.ok) {
    renderErrorPanel(container, 'Failed to load the control panel.', () => go(pg));
    return;
  }
  const cp = await res.json();
  ({ home: drawHome, clients: drawClients, releases: drawReleases, certificates: drawCertificates, queries: drawQueries, load: drawLoad, storage: drawStorage, plan: drawPlan, maturity: drawMaturity })[pg](container, cp, () => go(pg));
}

// The bare view: four tiles; three of them open their page.
function drawHome(container, cp) {
  const clients = cp.clients || [];
  const live = clients.filter(c => !c.is_sandbox);
  const onTrial = live.filter(c => c.trial_ends_at && !c.trial_ended).length;
  const paused = live.filter(c => (c.status || '').toLowerCase() === 'suspended' || c.trial_ended).length;
  const b = cp.build || {};
  const bk = cp.last_backup;
  const backupOK = bk && /success/i.test(bk.outcome || '');
  // 370.15: what needs a person now, critical first.
  const findings = cp.needs_action || [];
  const critical = findings.filter(f => f.severity === 'critical').length;

  const stats = document.createElement('div');
  stats.className = 'dashboard-stats-row';
  stats.innerHTML = `
    <div class="stat-card" data-cp-tile="releases" title="Open Releases">
      <span class="stat-label">Running release</span>
      <span class="stat-val">${escapeHTMLText(b.version || '—')}</span>
      <div class="text-muted s-dde55e">${escapeHTMLText(b.git_commit || '')} &middot; ${b.release_date ? day(b.release_date) : 'dev build'} &middot; ${escapeHTMLText(cp.environment || '')}</div>
    </div>
    <div class="stat-card" data-cp-tile="clients" title="Open Clients">
      <span class="stat-label">Clients</span>
      <span class="stat-val">${live.length}</span>
      <div class="text-muted s-dde55e">${onTrial} on trial &middot; ${paused} paused &middot; ${clients.length - live.length} sandbox &middot; ${clients.filter(c => c.problem).length} with a problem</div>
    </div>
    <div class="stat-card" data-cp-tile="certificates" title="Open Certificates">
      <span class="stat-label">Hosted at</span>
      <span class="stat-val s-4ff818">${escapeHTMLText(cp.base_domain || 'one address')}</span>
      <div class="text-muted s-dde55e">${cp.base_domain ? 'one address per client' : 'TENANT_BASE_DOMAIN unset'}</div>
    </div>
    <div class="stat-card">
      <span class="stat-label">Last backup</span>
      <span class="stat-val u-fs18 ${bk ? (backupOK ? 'u-good' : 'u-bad') : 'u-muted'}">${bk ? escapeHTMLText(bk.outcome || '—') : 'none recorded'}</span>
      <div class="text-muted s-dde55e">${bk ? `${when(bk.finished_at)} &middot; ${size(bk.size_bytes)}` : ''}${!backupOK && cp.last_good_backup_at ? ` &middot; last good ${when(cp.last_good_backup_at)}` : ''}</div>
    </div>
    <div class="stat-card">
      <span class="stat-label">Needs action</span>
      <span class="stat-val ${critical ? 'u-bad' : findings.length ? '' : 'u-good'}">${findings.length}</span>
      <div class="text-muted s-dde55e">${critical} critical &middot; ${escapeHTMLText(cp.health_owner || '')}</div>
    </div>
  `;
  container.appendChild(stats);
  stats.querySelectorAll('[data-cp-tile]').forEach(card => makeClickable(card, () => go(card.dataset.cpTile)));

  const queue = document.createElement('div');
  queue.className = 'table-panel';
  queue.style.marginTop = '20px';
  queue.innerHTML = `
    <h3 class="s-280765">Needs action</h3>
    <div class="table-wrapper">
      <table>
        <thead><tr><th>Severity</th><th>What</th><th>Client</th><th>Owner</th><th>Next step</th><th>Runbook</th></tr></thead>
        <tbody>
          ${findings.length === 0 ? '<tr><td colspan="6" class="s-306094">Nothing needs action.</td></tr>' : findings.map(f => `
            <tr>
              <td><span class="badge ${f.severity === 'critical' ? 'badge-danger' : 'badge-warning'}">${escapeHTMLText(f.severity)}</span></td>
              <td><strong>${escapeHTMLText(f.title)}</strong>${f.detail ? `<div class="text-muted s-6cb285">${escapeHTMLText(f.detail)}</div>` : ''}<div class="text-muted s-6cb285">${escapeHTMLText(f.code)}</div></td>
              <td>${f.client ? escapeHTMLText(f.client) : '<span class="text-muted">platform</span>'}</td>
              <td>${escapeHTMLText(f.owner)}</td>
              <td>${escapeHTMLText(f.next)}</td>
              <td>${f.runbook ? `<code class="s-6cb285">${escapeHTMLText(f.runbook)}</code>` : ''}</td>
            </tr>`).join('')}
        </tbody>
      </table>
    </div>
  `;
  container.appendChild(queue);
}

function drawClients(container, cp, reload) {
  const clients = cp.clients || [];
  const panel = document.createElement('div');
  panel.className = 'table-panel';
  panel.innerHTML = `
    <div class="table-wrapper">
      <table>
        <thead><tr>
          <th>Client</th><th>Status</th><th>Address</th><th>Created</th><th>Version</th>
          <th>Modules</th><th class="num">Users</th><th class="num">Records</th><th>Last activity</th><th>Backup</th><th class="num">Errors (24h)</th><th>Actions</th>
        </tr></thead>
        <tbody>
          ${clients.length === 0 ? '<tr><td colspan="12" class="s-306094">No clients yet. Create one under Tenant Entitlements &rarr; Provision New Tenant.</td></tr>' : ''}
          ${clients.map((c, i) => `
            <tr>
              <td><strong>${escapeHTMLText(c.name || c.tenant_id)}</strong><div class="text-muted s-6cb285">${escapeHTMLText(c.tenant_id)} &middot; ${escapeHTMLText(c.schema)}</div>${c.problem ? `<div class="po-line-error">${escapeHTMLText(c.problem)}</div>` : ''}</td>
              <td>${statusBadge(c)}${trialNote(c)}${c.status_reason ?`<div class="text-muted s-6cb285">${escapeHTMLText(c.status_reason)}</div>` : ''}${c.admin_signed_in ? '' : '<div class="text-muted s-6cb285">admin not signed in yet</div>'}</td>
              <td>${c.url ? `<a href="${escapeHTMLText(c.url)}" target="_blank" rel="noopener" class="s-6f50fd">${escapeHTMLText(c.url.replace(/^https:\/\//, '').replace(/\/$/, ''))}</a>` : '<span class="text-muted">main address</span>'}</td>
              <td>${day(c.provisioned_at || c.created_at)}</td>
              <td>${c.pinned_version ? `pinned ${escapeHTMLText(c.pinned_version)}` : c.app_version ? escapeHTMLText(c.app_version) : '<span class="text-muted">follows release</span>'}</td>
              <td><button type="button" class="btn btn-ghost btn-sm" data-cp-modules="${i}" title="${escapeHTMLText((c.modules_enabled || []).join(', '))}">${(c.modules_enabled || []).length} on</button>${(c.modules_disabled || []).length ? ` <span class="text-muted">/ ${(c.modules_disabled || []).length} off</span>` : ''}</td>
              <td class="num">${c.active_users}</td>
              <td class="num">${formatNumber(c.records || 0)}</td>
              <td>${when(c.last_activity_at)}</td>
              <td>${backupCell(c)}</td>
              <td class="num">${c.errors_24h ? `<span class="s-bcacc0">${c.errors_24h}</span>` : '0'}${c.last_error_at ? `<div class="text-muted s-11a508">last ${when(c.last_error_at)}</div>` : ''}</td>
              <td class="po-row-actions">
                <button class="action-btn" type="button" data-cp-open="tenant-entitlements" data-cp-tenant="${escapeHTMLText(c.tenant_id)}">Modules</button>
                <button class="action-btn" type="button" data-cp-open="platform-console" data-cp-tenant="${escapeHTMLText(c.tenant_id)}">Data</button>
                <button class="action-btn" type="button" data-cp-attrs="${i}">Attributes</button>
                ${lifecycleActions(c, i, c.tenant_id === cp.operator_tenant)}
              </td>
            </tr>
            <tr class="cp-modules-row hidden" data-cp-modules-row="${i}"><td colspan="12" class="s-6cb285">
              <b>On:</b> ${escapeHTMLText((c.modules_enabled || []).join(', ') || 'none')}<br>
              <b>Off:</b> ${escapeHTMLText((c.modules_disabled || []).join(', ') || 'none')}
            </td></tr>`).join('')}
        </tbody>
      </table>
    </div>
  `;
  container.appendChild(panel);

  panel.querySelectorAll('[data-cp-modules]').forEach(btn => btn.addEventListener('click', () => {
    const row = panel.querySelector(`[data-cp-modules-row="${btn.getAttribute('data-cp-modules')}"]`);
    if (row) row.classList.toggle('hidden');
  }));
  // Open the owning screen with this client already chosen.
  panel.querySelectorAll('[data-cp-open]').forEach(btn => btn.addEventListener('click', async () => {
    const view = btn.getAttribute('data-cp-open');
    const tenant = btn.getAttribute('data-cp-tenant');
    await renderView(view);
    const selId = view === 'tenant-entitlements' ? 'tenant-entitlements-select' : 'pc-tenant';
    for (let n = 0; n < 40; n++) {
      const sel = document.getElementById(selId);
      if (sel && [...sel.options].some(o => o.value === tenant)) {
        if (sel.value !== tenant) { sel.value = tenant; sel.dispatchEvent(new Event('change', { bubbles: true })); }
        return;
      }
      await new Promise(r => setTimeout(r, 100));
    }
  }));

  // Stage 81: the client's product attributes from the industry library.
  panel.querySelectorAll('[data-cp-attrs]').forEach(btn => btn.addEventListener('click', async () => {
    const c = clients[Number(btn.getAttribute('data-cp-attrs'))];
    const { renderAttributeLibrary } = await import('./view-attribute-library.js' + new URL(import.meta.url).search);
    // renderView builds into a scratch element and moves it into #view-root,
    // so `container` is no longer on the page by the time anyone clicks.
    const root = document.getElementById('view-root');
    root.innerHTML = '';
    root.scrollTop = 0;
    await renderAttributeLibrary(root, c);
  }));

  // Stage 65.6: pause/resume and the free trial. Each change reloads the page
  // so the row shows what the server now holds.
  const change = async (c, path, body, failMsg) => {
    const r = await apiFetch(`/api/v1/platform/tenants/${encodeURIComponent(c.tenant_id)}/${path}`, { method: 'POST', body: JSON.stringify(body) });
    if (!r) return;
    if (!r.ok) { await showApiError(r, failMsg); return; }
    reload();
  };
  // Stage 125.2: Open signs the operator in to the client on its own address,
  // as the client's hidden support user - no password or authenticator there.
  // The tab is opened before the request, while the click still counts as the
  // user's own, so a pop-up blocker lets it through.
  panel.querySelectorAll('[data-cp-signin]').forEach(btn => btn.addEventListener('click', async () => {
    const c = clients[Number(btn.getAttribute('data-cp-signin'))];
    const tab = window.open('', '_blank');
    const r = await apiFetch(`/api/v1/platform/tenants/${encodeURIComponent(c.tenant_id)}/open`, { method: 'POST', body: '{}' });
    if (!r || !r.ok) {
      if (tab) tab.close();
      if (r) await showApiError(r, `Failed to open ${c.name || c.tenant_id}.`);
      return;
    }
    const { url } = await r.json();
    if (!tab) { await showCustomAlert('Your browser blocked the new tab. Allow pop-ups for this site, then click Open again.', 'Open client'); return; }
    tab.opener = null;
    tab.location.href = url;
  }));
  panel.querySelectorAll('[data-cp-status]').forEach(btn => btn.addEventListener('click', async () => {
    const c = clients[Number(btn.getAttribute('data-cp-i'))];
    const action = btn.getAttribute('data-cp-status');
    const name = c.name || c.tenant_id;
    const reason = await showCustomPrompt(action === 'pause'
      ? `Pause ${name}? Everyone at this client is signed out within a minute and cannot sign in until you resume it. Nothing is deleted. Reason (kept in the client's history):`
      : `Resume ${name}? Its users can sign in again straight away. Reason (kept in the client's history):`,
    '', action === 'pause' ? 'Pause client' : 'Resume client');
    if (reason === null) return;
    if (!reason.trim()) { await showCustomAlert('A reason is required.', action === 'pause' ? 'Pause client' : 'Resume client'); return; }
    if (action === 'pause' && !await showCustomConfirm(`Pause ${name}?`, 'Pause client', { typed: name })) return;
    await change(c, 'status', { action, reason: reason.trim() },`Failed to ${action} ${name}.`);
  }));
  panel.querySelectorAll('[data-cp-trial]').forEach(btn => btn.addEventListener('click', async () => {
    const c = clients[Number(btn.getAttribute('data-cp-trial'))];
    const name = c.name || c.tenant_id;
    const now = c.trial_ends_at ? (c.trial_ended ? `The trial ended on ${plainDay(c.trial_ends_at)}. ` : `The trial now ends on ${plainDay(c.trial_ends_at)}. `) : '';
    const v = await showCustomPrompt(`${now}Free trial for ${name}: how many days from today? When it runs out the client is paused automatically until you extend it or mark it paid.`,
      String(cp.default_trial_days || 30), 'Free trial', 'number');
    if (v === null) return;
    const days = Number.parseInt(v, 10);
    if (!(days >= 1 && days <= 365)) { await showCustomAlert('Enter a number of days from 1 to 365.', 'Free trial'); return; }
    await change(c, 'trial', { days }, `Failed to set the trial for ${name}.`);
  }));
  panel.querySelectorAll('[data-cp-paid]').forEach(btn => btn.addEventListener('click', async () => {
    const c = clients[Number(btn.getAttribute('data-cp-paid'))];
    const name = c.name || c.tenant_id;
    if (!await showCustomConfirm(`Mark ${name} as paid? The trial ends and the client keeps full access with no end date.`, 'Mark paid')) return;
    await change(c, 'trial', { days: 0 }, `Failed to end the trial for ${name}.`);
  }));
}

function drawReleases(container, cp) {
  const b = cp.build || {};
  const rel = document.createElement('div');
  rel.className = 'table-panel';
  const deps = cp.deployments || [];
  rel.innerHTML = `
    <div class="table-wrapper">
      <table>
        <thead><tr><th>When</th><th>Environment</th><th>Version</th><th>Commit</th><th>By</th><th>Status</th><th>What changed</th></tr></thead>
        <tbody>
          ${deps.length === 0 ? `<tr><td colspan="7" class="s-5872de">No release recorded in the ledger yet. Running now: <b>${escapeHTMLText(b.version || '')}</b> (${escapeHTMLText(b.git_commit || '')}).</td></tr>` : ''}
          ${deps.map(d => `<tr><td>${when(d.promoted_at)}</td><td>${escapeHTMLText(d.environment)}</td><td>${escapeHTMLText(d.app_version)}</td><td class="s-72126d">${escapeHTMLText(d.git_commit)}</td><td>${escapeHTMLText(d.promoted_by)}</td><td>${escapeHTMLText(d.status)}</td><td class="s-8cadba">${escapeHTMLText(d.notes || '')}</td></tr>`).join('')}
        </tbody>
      </table>
    </div>
  `;
  container.appendChild(rel);
}

// Stage 49.11.7: each public address's certificate, as the server last saw it.
function drawCertificates(container, cp) {
  const certs = cp.certificates || [];
  const cert = document.createElement('div');
  cert.className = 'table-panel';
  cert.innerHTML = `
    <div class="table-wrapper">
      <table>
        <thead><tr><th>Address</th><th>Expires</th><th class="num">Days left</th><th>Issuer</th><th>Checked</th></tr></thead>
        <tbody>
          ${certs.length === 0 ? `<tr><td colspan="5" class="s-5872de">${escapeHTMLText(cp.certificates_note || 'No address checked.')}</td></tr>` : ''}
          ${certs.map(c => {
            const bad = c.expiring || !c.not_after;
            return `<tr><td>${escapeHTMLText(c.host)}${c.problem ? `<div class="po-line-error">${escapeHTMLText(c.problem)}</div>` : ''}</td>
              <td>${day(c.not_after)}</td>
              <td class="num">${c.not_after ? `<span class="${bad ? 'u-bad u-fw6' : ''}">${c.days_left}</span>` : '<span class="text-muted">&mdash;</span>'}</td>
              <td>${escapeHTMLText(c.issuer || '')}</td><td>${when(c.checked_at)}</td></tr>`;
          }).join('')}
        </tbody>
      </table>
    </div>
  `;
  container.appendChild(cert);
}

// Stage 47.9.3: the heaviest statement shapes (no values), buffers and the change since the saved baseline.
function drawQueries(container, cp, reload) {
  const sq = cp.slow_queries || {};
  const sqRows = sq.by_total || [];
  const sqBuf = sq.buffers;
  const sqBase = sq.baseline;
  const sqEl = document.createElement('div');
  sqEl.className = 'table-panel';
  sqEl.innerHTML = `
    <div class="s-d9eeed">
      <span class="s-8cadba s-97445a">${escapeHTMLText(sq.source || '')}${sqBuf ? ` · buffer hit ${sqBuf.hit_ratio.toFixed(1)}%` : ''}${sqBase ? ` · baseline ${escapeHTMLText(formatDateTime(sqBase.saved_at))}` : ''}</span>
      <button class="btn btn-outline" id="cp-save-baseline" type="button">Save as baseline</button>
    </div>
    <div class="table-wrapper">
      <table>
        <thead><tr><th>Statement</th><th class="num">Calls</th><th class="num">Mean ms</th><th class="num">Max ms</th><th class="num">Total ms</th><th class="num">Buffers</th><th class="num">Change</th></tr></thead>
        <tbody>
          ${sqRows.length === 0 ? '<tr><td colspan="7" class="s-5872de">None.</td></tr>' : ''}
          ${sqRows.map(q => `<tr><td class="s-cf38ca" data-cp-plan-sql="${escapeHTMLText(q.query)}" title="Open in Query plan">${escapeHTMLText(q.query)}</td>
            <td class="num">${q.calls}</td><td class="num">${Math.round(q.mean_ms)}</td><td class="num">${Math.round(q.max_ms)}</td><td class="num">${Math.round(q.total_ms)}</td>
            <td class="num">${q.shared_blocks ? q.shared_blocks : '<span class="text-muted">&mdash;</span>'}</td>
            <td class="num">${q.change_pct == null ? '<span class="text-muted">&mdash;</span>' : `<span class="${q.change_pct > 20 ? 'u-bad u-fw6' : ''}">${q.change_pct > 0 ? '+' : ''}${q.change_pct.toFixed(0)}%</span>`}</td></tr>`).join('')}
        </tbody>
      </table>
    </div>
  `;
  container.appendChild(sqEl);
  sqEl.querySelector('#cp-save-baseline').addEventListener('click', async () => {
    const r = await apiFetch('/api/v1/platform/query-baseline', { method: 'POST', body: '{}' });
    if (!r) return;
    if (!r.ok) { await showApiError(r, 'Could not save the baseline'); return; }
    reload();
  });
  sqEl.querySelectorAll('[data-cp-plan-sql]').forEach(td => td.addEventListener('click', () => {
    planDraft = td.dataset.cpPlanSql;
    go('plan');
  }));
}

// Stage 47.9.3d: EXPLAIN (ANALYZE, BUFFERS) for one read-only SELECT; a Slow queries row fills the box.
function drawPlan(container, cp) {
  const clients = cp.clients || [];
  const el = document.createElement('div');
  el.className = 'table-panel';
  el.innerHTML = `
    <div class="s-d9eeed">
      <select class="form-input s-97445a" id="cp-plan-client" aria-label="Client">
        ${clients.map(c => `<option value="${escapeHTMLText(c.tenant_id)}"${c.tenant_id === cp.operator_tenant ? ' selected' : ''}>${escapeHTMLText(c.name || c.tenant_id)}</option>`).join('')}
      </select>
      <button class="btn btn-outline" id="cp-plan-run" type="button">Explain</button>
    </div>
    <div class="s-644e5e">
      <textarea class="form-input s-41f41e s-fc459a" id="cp-plan-sql" rows="8" maxlength="20000" placeholder="SELECT ..." aria-label="Statement" spellcheck="false" autocomplete="off" autocapitalize="off" autocorrect="off"></textarea>
      <pre id="cp-plan-out" hidden></pre>
    </div>
  `;
  container.appendChild(el);
  const planSql = el.querySelector('#cp-plan-sql');
  const planOut = el.querySelector('#cp-plan-out');
  planSql.value = planDraft;
  planDraft = '';
  const planRun = el.querySelector('#cp-plan-run');
  const planClient = el.querySelector('#cp-plan-client');
  // 349.1: the chosen client's tables and columns feed the suggestions.
  const assist = attachSqlAssist(planSql, () => planRun.click());
  const loadSchema = async () => {
    const id = planClient.value;
    assist.setTables([]);
    if (!id) return;
    const r = await apiFetch(`/api/v1/platform/tenants/${encodeURIComponent(id)}/query-schema`);
    if (!r || !r.ok || planClient.value !== id) return;
    const s = await r.json();
    if (planClient.value === id) assist.setTables(s.tables);
  };
  planClient.addEventListener('change', loadSchema);
  loadSchema();
  planRun.addEventListener('click', async () => {
    const client = planClient.value;
    if (!client || !planSql.value.trim()) { planSql.focus(); return; }
    planRun.disabled = true;
    try {
      const r = await apiFetch(`/api/v1/platform/tenants/${encodeURIComponent(client)}/query-plan`, { method: 'POST', body: JSON.stringify({ statement: planSql.value }) });
      if (!r) return;
      if (!r.ok) { await showApiError(r, 'Could not explain the statement'); return; }
      const p = await r.json();
      planOut.textContent = (p.plan || []).join('\n');
      planOut.hidden = false;
    } finally {
      planRun.disabled = false;
    }
  });
}

// 349.1 (ask 349, the user: "like sql/java auto suggestive table and query"):
// the statement box suggests as a SQL editor does - the client's tables after
// FROM/JOIN, a table's columns after "alias.", and elsewhere the columns of the
// tables in use, SQL words and functions. The list is the app's picker menu
// (.typeahead-menu) placed at the caret. Arrows move, Tab or Enter takes one,
// Ctrl+Space opens it, Esc closes it; Ctrl+Enter runs Explain.
const SQL_KEYWORDS = ['SELECT', 'FROM', 'WHERE', 'JOIN', 'LEFT JOIN', 'INNER JOIN', 'RIGHT JOIN', 'FULL JOIN', 'CROSS JOIN',
  'ON', 'USING', 'AND', 'OR', 'NOT', 'IN', 'EXISTS', 'BETWEEN', 'LIKE', 'ILIKE', 'IS NULL', 'IS NOT NULL', 'AS', 'DISTINCT',
  'GROUP BY', 'ORDER BY', 'HAVING', 'LIMIT', 'OFFSET', 'ASC', 'DESC', 'NULLS LAST', 'NULLS FIRST', 'UNION ALL', 'UNION',
  'WITH', 'CASE', 'WHEN', 'THEN', 'ELSE', 'END', 'TRUE', 'FALSE', 'NULL', 'INTERVAL', 'LATERAL', 'OVER', 'PARTITION BY'];
const SQL_FUNCTIONS = ['count', 'sum', 'avg', 'min', 'max', 'coalesce', 'nullif', 'greatest', 'least', 'lower', 'upper',
  'trim', 'length', 'substring', 'concat', 'string_agg', 'array_agg', 'jsonb_array_elements', 'jsonb_each_text',
  'jsonb_array_length', 'to_char', 'to_date', 'date_trunc', 'extract', 'age', 'now', 'round', 'abs', 'cast',
  'row_number', 'rank'];
// Words that cannot be a bare name or an alias: a column called "order" is
// inserted quoted, and "FROM a JOIN b" does not read JOIN as a's alias.
const SQL_RESERVED = new Set(('all analyse analyze and any array as asc asymmetric between both case cast check collate column '
  + 'constraint create cross current_date current_time current_timestamp current_user default deferrable desc distinct do '
  + 'else end except false fetch for foreign from full grant group having ilike in initially inner intersect into is join '
  + 'lateral leading left like limit localtime localtimestamp natural not null offset on only or order outer placing primary '
  + 'references returning right select session_user some symmetric table then to trailing true union unique user using '
  + 'variadic when where window with').split(' '));
const sqlName = (n) => (/^[a-z_][a-z0-9_$]*$/.test(n) && !SQL_RESERVED.has(n) ? n : `"${n.replace(/"/g, '""')}"`);
// A column type as Postgres's short name, so it fits beside the column name.
const SQL_SHORT_TYPES = [
  [/^character varying/, 'varchar'], [/^character\b/, 'char'], [/^double precision/, 'float8'],
  [/^timestamp(\(\d+\))? without time zone/, 'timestamp$1'], [/^timestamp(\(\d+\))? with time zone/, 'timestamptz$1'],
  [/^time(\(\d+\))? without time zone/, 'time$1'], [/^time(\(\d+\))? with time zone/, 'timetz$1'],
];
const sqlType = (t) => SQL_SHORT_TYPES.reduce((s, [re, short]) => s.replace(re, short), t || '');

// Where the caret is on screen: a hidden copy of the box's text up to it.
function caretBox(ta) {
  const cs = getComputedStyle(ta);
  const m = document.createElement('div');
  for (const p of ['fontFamily', 'fontSize', 'fontWeight', 'lineHeight', 'letterSpacing', 'tabSize', 'paddingTop', 'paddingLeft', 'paddingRight']) m.style[p] = cs[p];
  m.style.position = 'absolute';
  m.style.visibility = 'hidden';
  m.style.top = '0';
  m.style.left = '-9999px';
  m.style.whiteSpace = 'pre-wrap';
  m.style.overflowWrap = 'break-word';
  m.style.boxSizing = 'border-box';
  m.style.width = `${ta.clientWidth}px`;
  m.textContent = ta.value.slice(0, ta.selectionEnd);
  const mark = document.createElement('span');
  mark.textContent = '​';
  m.appendChild(mark);
  document.body.appendChild(m);
  const r = ta.getBoundingClientRect();
  const x = r.left + parseFloat(cs.borderLeftWidth) + mark.offsetLeft - ta.scrollLeft;
  const y = r.top + parseFloat(cs.borderTopWidth) + mark.offsetTop - ta.scrollTop;
  const h = mark.offsetHeight;
  m.remove();
  return { x, y: Math.min(Math.max(y, r.top), r.bottom - h), h };
}

function attachSqlAssist(ta, onRun) {
  let tables = [];
  let byName = new Map();
  let menu = null;
  let items = [];
  let active = 0;
  let inserting = false;

  // The tables the statement names: [{ t, ref }] (ref = its alias, else its
  // name) and a lookup by alias and by name.
  function tablesInUse(text) {
    const list = [];
    const lookup = new Map();
    const re = /(?:\b(?:from|join)\s+|,\s*)(?:"?[\w$]+"?\.)?"?([\w$]+)"?(?:\s+(?:as\s+)?([a-z_][\w$]*))?/gi;
    let m;
    while ((m = re.exec(text))) {
      let alias = m[2] ? m[2].toLowerCase() : '';
      if (alias && SQL_RESERVED.has(alias)) { re.lastIndex -= m[2].length; alias = ''; }
      const t = byName.get(m[1].toLowerCase());
      if (!t) continue;
      if (!list.some(u => u.t === t)) list.push({ t, ref: alias || t.name });
      lookup.set(t.name.toLowerCase(), t);
      if (alias) lookup.set(alias, t);
    }
    return { list, lookup };
  }

  // What the caret is in: { kind: tables|columns|any, partial, from }.
  function context() {
    const caret = ta.selectionStart;
    if (caret !== ta.selectionEnd) return null;
    const before = ta.value.slice(0, caret);
    if ((before.match(/'/g) || []).length % 2) return null; // inside a quoted value
    const w = before.slice(-200).match(/((?:"[^"]*"|[\w$]+)\.)?([\w$]*)$/);
    const partial = w[2];
    if (/^\d/.test(partial)) return null;
    const from = caret - partial.length;
    if (w[1]) {
      const qual = w[1].slice(0, -1).replace(/"/g, '').toLowerCase();
      if (qual === 'public' || qual.startsWith('tenant_')) return { kind: 'tables', partial, from };
      const t = tablesInUse(ta.value).lookup.get(qual) || byName.get(qual);
      return t ? { kind: 'columns', t, partial, from } : null;
    }
    const head = before.slice(0, from);
    let clause = '';
    for (const c of head.matchAll(/\b(select|from|join|where|on|using|group|order|having|limit|offset)\b/gi)) clause = c[1].toLowerCase();
    if (/\b(from|join)\s+$/i.test(head) || (clause === 'from' && /,\s*$/.test(head))) return { kind: 'tables', partial, from };
    return { kind: 'any', partial, from };
  }

  function suggest(ctx, explicit) {
    const p = ctx.partial.toLowerCase();
    if (ctx.kind === 'any' && !p && !explicit) return [];
    const out = [];
    // Rank: starts with the typed text, then a word inside it starts so
    // (customer_id for "id"), then contains it. prefixOnly: SQL words.
    const add = (label, insert, hint, kind, prefixOnly, extra) => {
      const n = label.toLowerCase();
      const r = !p || n.startsWith(p) ? 0 : prefixOnly ? -1 : n.includes(`_${p}`) ? 1 : n.includes(p) ? 2 : -1;
      if (r >= 0) out.push({ label, insert, hint, r, kind, i: out.length, ...extra });
    };
    // Tables: the client's before the shared ones and, once a word is typed,
    // the shortest first (documents before document_attachments).
    const addTable = (t, kind) => add(t.name, sqlName(t.name), t.shared ? 'public table' : 'table', kind, false, { len: (t.shared ? 1e4 : 0) + (p ? t.name.length : 0) });
    if (ctx.kind === 'columns') ctx.t.columns.forEach(c => add(c.name, sqlName(c.name), sqlType(c.type), 0));
    else if (ctx.kind === 'tables') tables.forEach(t => addTable(t, 0));
    else {
      const used = tablesInUse(ta.value).list;
      const count = {};
      used.forEach(u => u.t.columns.forEach(c => { count[c.name] = (count[c.name] || 0) + 1; }));
      used.forEach(u => u.t.columns.forEach(c => {
        // A name two tables share goes in with its table's alias.
        add(c.name, count[c.name] > 1 ? `${sqlName(u.ref)}.${sqlName(c.name)}` : sqlName(c.name), used.length > 1 ? `${sqlType(c.type)} · ${u.ref}` : sqlType(c.type), 0);
      }));
      SQL_KEYWORDS.forEach(k => add(k, `${k} `, 'keyword', 1, true, { reopen: true }));
      SQL_FUNCTIONS.forEach(f => add(f, `${f}()`, 'function', 2, true, { back: 1 }));
      if (p) tables.forEach(t => addTable(t, 3));
    }
    out.sort((a, b) => a.r - b.r || a.kind - b.kind || (a.len || 0) - (b.len || 0) || a.i - b.i);
    // Nothing to offer when the one match is what is already typed.
    if (!explicit && out.length && out.every(o => o.insert.trim().toLowerCase() === p)) return [];
    return out.slice(0, 60);
  }

  function close() {
    if (menu) { menu.remove(); menu = null; }
    items = [];
    window.removeEventListener('scroll', onScroll, true);
    window.removeEventListener('resize', place);
  }
  // The page or the box itself scrolled: follow the caret.
  function onScroll(e) { if (menu && !menu.contains(e.target)) place(); }

  function place() {
    if (!menu) return;
    const r = ta.getBoundingClientRect();
    if (!ta.isConnected || r.bottom < 0 || r.top > window.innerHeight) { close(); return; }
    const c = caretBox(ta);
    menu.style.maxHeight = '';
    const natural = Math.min(menu.scrollHeight, 220);
    const below = window.innerHeight - (c.y + c.h) - 8;
    const above = c.y - 8;
    const up = below < natural && above > below;
    const room = Math.max(80, Math.min(220, up ? above : below));
    menu.style.maxHeight = `${room}px`;
    menu.style.left = `${Math.max(4, Math.min(c.x, window.innerWidth - menu.offsetWidth - 4))}px`;
    menu.style.top = `${up ? Math.max(4, c.y - Math.min(natural, room) - 2) : c.y + c.h + 2}px`;
  }

  function highlight() {
    if (!menu) return;
    menu.querySelectorAll('.typeahead-item').forEach((row, i) => row.classList.toggle('active', i === active));
    menu.children[active]?.scrollIntoView({ block: 'nearest' });
  }

  function render() {
    if (!menu) {
      menu = document.createElement('div');
      menu.className = 'typeahead-menu sql-assist-menu';
      menu.addEventListener('mousedown', e => e.preventDefault()); // the box keeps focus
      document.body.appendChild(menu);
      window.addEventListener('scroll', onScroll, true);
      window.addEventListener('resize', place);
    }
    menu.textContent = '';
    items.forEach((it, i) => {
      const row = document.createElement('div');
      row.className = `typeahead-item sql-assist-item${i === active ? ' active' : ''}`;
      const name = document.createElement('span');
      name.textContent = it.label;
      const hint = document.createElement('span');
      hint.className = 'sql-assist-hint';
      hint.textContent = it.hint;
      row.append(name, hint);
      row.addEventListener('mousedown', (e) => { e.preventDefault(); pick(it); });
      menu.appendChild(row);
    });
    menu.scrollTop = 0;
    place();
  }

  function update(explicit) {
    const ctx = context();
    items = ctx ? suggest(ctx, explicit) : [];
    active = 0;
    if (!items.length) { close(); return; }
    render();
  }

  // Replaces the word at the caret; execCommand keeps Ctrl+Z working.
  function pick(it) {
    const ctx = context();
    if (!ctx) { close(); return; }
    const end = ta.selectionStart;
    ta.focus();
    ta.setSelectionRange(ctx.from, end);
    inserting = true;
    let done = false;
    try { done = document.execCommand('insertText', false, it.insert); } catch { done = false; }
    if (!done) ta.setRangeText(it.insert, ctx.from, end, 'end');
    inserting = false;
    if (it.back) { const c = ta.selectionStart - it.back; ta.setSelectionRange(c, c); }
    close();
    if (it.reopen) update(false); // FROM -> the table list
  }

  ta.addEventListener('input', (e) => {
    if (inserting) return;
    // Deleting narrows an open list; it does not open one.
    if (!menu && (e.inputType || '').startsWith('delete')) return;
    update(false);
  });
  ta.addEventListener('keydown', (e) => {
    if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') { e.preventDefault(); close(); onRun(); return; }
    if (e.ctrlKey && (e.code === 'Space' || e.key === ' ')) { e.preventDefault(); update(true); return; }
    if (!menu) return;
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      active = (active + (e.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length;
      highlight();
    } else if (e.key === 'Enter' || e.key === 'Tab') {
      const ctx = context();
      // Enter after a word typed in full is a new line, not a pick.
      if (e.key === 'Enter' && ctx && items[active].insert.trim().toLowerCase() === ctx.partial.toLowerCase()) { close(); return; }
      e.preventDefault();
      e.stopPropagation();
      pick(items[active]);
    } else if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      close();
    } else if (['ArrowLeft', 'ArrowRight', 'Home', 'End', 'PageUp', 'PageDown'].includes(e.key)) close();
  });
  ta.addEventListener('blur', close);
  ta.addEventListener('mousedown', close); // the caret is moving

  return {
    setTables(list) {
      tables = list || [];
      byName = new Map(tables.map(t => [t.name.toLowerCase(), t]));
    },
  };
}

// Stage 47.17.5: capability maturity, per configuration.
// 370.14: the load by kind, the cost, and each client's share.
function drawLoad(container, cp) {
  const l = cp.server_load || {};
  const dash = '<span class="text-muted">&mdash;</span>';
  const num = (v, d = 0) => Number(v || 0).toLocaleString(undefined, { maximumFractionDigits: d });
  const perCall = (ms) => (l.calls ? `${num(ms / l.calls, 2)} ms a call` : '');
  const money = (v) => (v ? `&#8377;${num(v, 2)}` : dash);
  const stmts = l.statement_source === 'pg_stat_statements';
  const since = l.counters_since ? ` since ${formatDateTime(l.counters_since, true)}` : '';
  const rows = [
    ['Planning', !stmts ? 'Not counted: pg_stat_statements is off' : l.planning_tracked ? `${num(l.plan_ms)} ms · ${perCall(l.plan_ms)}` : 'Not counted: track_planning is off'],
    ['Execution', stmts ? `${num(l.exec_ms)} ms · ${perCall(l.exec_ms)}` : 'Not counted: pg_stat_statements is off'],
    ['Lock waits', `${num(l.lock_waiting)} waiting now${l.lock_waiting ? ` · longest ${num(l.lock_longest_secs, 1)} s` : ''} · ${num(l.deadlocks)} deadlocks${since}`],
    ['Connections', `${num(l.pool_in_use)} in use of ${num(l.pool_max)} · ${num(l.pool_idle)} idle · ${num(l.pool_waits)} waits (${num(l.pool_wait_ms)} ms)`],
    ['Job backlog', `${num(l.jobs_due)} due · ${num(l.jobs_running)} running${l.jobs_due ? ` · oldest ${num(l.oldest_due_mins, 1)} min` : ''}`],
  ];
  const clients = l.clients || [];
  const el = document.createElement('div');
  el.innerHTML = `
    <div class="table-panel">
      <h3 class="s-280765">Load by kind</h3>
      <div class="table-wrapper"><table>
        <thead><tr><th>Kind</th><th>Reading</th></tr></thead>
        <tbody>${rows.map(([k, v]) => `<tr><td><strong>${k}</strong></td><td>${escapeHTMLText(v)}</td></tr>`).join('')}</tbody>
      </table></div>
    </div>
    <div class="table-panel" data-cp-cost>
      <h3 class="s-280765">Cost</h3>
      <div class="table-wrapper"><table>
        <thead><tr><th class="num">A month</th><th class="num">Active clients</th><th class="num">Per client</th><th class="num">Transactions, 7 days</th><th class="num">Per 1,000</th></tr></thead>
        <tbody><tr>
          <td class="num">${l.monthly_cost ? money(l.monthly_cost) : '<span class="text-muted">not set</span>'}</td>
          <td class="num">${num(l.active_clients)}</td>
          <td class="num">${money(l.cost_per_client)}</td>
          <td class="num">${num(l.transactions_7d)}</td>
          <td class="num">${money(l.cost_per_1000)}</td>
        </tr></tbody>
      </table></div>
    </div>
    <div class="table-panel">
      <h3 class="s-280765">Clients</h3>
      <div class="table-wrapper"><table>
        <thead><tr><th>Client</th><th class="num">Transactions, 7 days</th><th class="num">Jobs due</th><th class="num">Running</th><th class="num">Oldest due</th></tr></thead>
        <tbody>
          ${clients.length === 0 ? '<tr><td colspan="5" class="s-5872de">None.</td></tr>' : clients.map(c => `<tr>
            <td>${escapeHTMLText(c.client)}</td><td class="num">${num(c.transactions_7d)}</td><td class="num">${num(c.jobs_due)}</td>
            <td class="num">${num(c.jobs_running)}</td><td class="num">${c.jobs_due ? `${num(c.oldest_due_mins, 1)} min` : dash}</td></tr>`).join('')}
        </tbody>
      </table></div>
    </div>
  `;
  el.querySelectorAll('.table-panel + .table-panel').forEach(p => { p.style.marginTop = '20px'; });
  container.appendChild(el);
}

// 407.3: each big table's size and growth, from GET .../control-panel's
// "storage" (engines/platform_storage.go): the server's newest hourly reading,
// so opening the page measures nothing. Dead rows are space autovacuum has
// still to reuse; over a fifth of a table's rows waiting is shown in red.
function drawStorage(container, cp) {
  const s = cp.storage || {};
  const dash = '<span class="text-muted">&mdash;</span>';
  if (!s.error && !s.read_at) {
    const p = document.createElement('div');
    p.className = 'table-panel';
    p.innerHTML = '<p class="s-287f77">No reading yet &middot; taken hourly.</p>';
    container.appendChild(p);
    return;
  }
  const num = (v) => Number(v || 0).toLocaleString();
  const big = (b) => (b >= 1073741824 ? `${(b / 1073741824).toFixed(2)} GB` : size(b));
  const grow = (v) => (v === null || v === undefined ? dash : `${v < 0 ? '&minus;' : '+'}${big(Math.abs(v))}`);
  const dead = (t) => {
    const all = (t.rows || 0) + (t.dead_rows || 0);
    if (!t.dead_rows || !all) return dash;
    const pct = Math.round((t.dead_rows / all) * 100);
    return pct > 20 ? `<span class="s-bcacc0">${num(t.dead_rows)} (${pct}%)</span>` : `${num(t.dead_rows)} (${pct}%)`;
  };
  if (s.error) {
    renderErrorPanel(container, s.error, () => go('storage'));
    return;
  }
  const tables = s.tables || [];
  const el = document.createElement('div');
  el.innerHTML = `
    <div class="table-panel">
      <div class="table-wrapper"><table>
        <thead><tr><th>Database</th><th class="num">Size</th><th class="num">7 days</th><th class="num">30 days</th><th>Read</th><th>History from</th></tr></thead>
        <tbody><tr>
          <td><strong>Whole database</strong></td><td class="num">${big(s.database_bytes)}</td>
          <td class="num">${grow(s.growth_7d)}</td><td class="num">${grow(s.growth_30d)}</td>
          <td>${when(s.read_at)}</td><td>${day(s.history_since)}</td>
        </tr></tbody>
      </table></div>
    </div>
    <div class="table-panel">
      <h3 class="s-280765">Largest tables${s.table_count > tables.length ? ` &middot; ${tables.length} of ${num(s.table_count)}` : ''}</h3>
      <div class="table-wrapper"><table>
        <thead><tr><th>Table</th><th class="num">Size</th><th class="num">7 days</th><th class="num">30 days</th><th class="num">Rows</th><th class="num">Dead rows</th><th>Kept</th></tr></thead>
        <tbody>
          ${tables.length === 0 ? '<tr><td colspan="7" class="s-5872de">None.</td></tr>' : tables.map(t => `<tr>
            <td>${escapeHTMLText(t.table)}</td><td class="num">${big(t.bytes)}</td>
            <td class="num">${grow(t.growth_7d)}</td><td class="num">${grow(t.growth_30d)}</td>
            <td class="num">${num(t.rows)}</td><td class="num">${dead(t)}</td>
            <td>${t.kept ? escapeHTMLText(t.kept) : dash}</td></tr>`).join('')}
        </tbody>
      </table></div>
    </div>
  `;
  el.querySelectorAll('.table-panel + .table-panel').forEach(p => { p.style.marginTop = '20px'; });
  container.appendChild(el);
}

function drawMaturity(container, cp) {
  const mat = document.createElement('div');
  mat.className = 'table-panel';
  const caps = cp.capability_maturity || [];
  mat.innerHTML = `
    <div class="table-wrapper">
      <table>
        <thead><tr><th>Capability</th><th>Module</th><th>Level</th><th>Limits</th><th>Verified</th></tr></thead>
        <tbody>
          ${caps.length === 0 ? '<tr><td colspan="5" class="s-5872de">No entries.</td></tr>' : ''}
          ${caps.map(c => `<tr><td>${escapeHTMLText(c.title)}</td><td class="s-72126d">${escapeHTMLText(c.module)}</td><td>${escapeHTMLText(c.level)}${c.certified_until ? ' · until ' + escapeHTMLText(c.certified_until) : ''}</td><td class="s-8cadba">${escapeHTMLText(c.limits || '-')}</td><td>${escapeHTMLText(c.verified_on || '-')}</td></tr>`).join('')}
        </tbody>
      </table>
    </div>
  `;
  container.appendChild(mat);
}

export { renderControlPanelView };
