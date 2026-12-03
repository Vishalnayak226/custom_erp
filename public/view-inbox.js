// Stage 73.3.3: one task inbox. Native ES module, loaded on first visit to
// the Approvals menu. A read-only aggregation (GET /api/v1/inbox) of the
// approvals routed to this role, the order desk's exception queues and the
// catalog tasks assigned here; every row opens the screen whose engine acts
// on it. The approvals table itself is the existing one, embedded below, so
// approve/reject behave exactly as before.
// The approvals table comes from the procurement module through the shell's
// own loader (same URL, exports published for its Approve/Reject buttons) -
// a static import here would load a second, unpublished copy.
const loadApprovals = () => loadViewModule('/view-procurement.js' + new URL(import.meta.url).search);

const INBOX_SOURCES = [
  { id: '', label: 'Everything' },
  { id: 'Approval', label: 'Approvals' },
  { id: 'Exceptions', label: 'Exceptions' },
  { id: 'Order desk', label: 'Order desk' },
  { id: 'Catalog', label: 'Catalog' },
  { id: 'CRM', label: 'CRM' },
  { id: 'Data quality', label: 'Data quality' },
  { id: 'Channels', label: 'Channels' }
];
let inboxSourceFilter = '';

// 370.9: the five shared transaction states (engines/txn_state.go).
const TXN_STATE_BADGE = {
  'Outcome unknown': 'badge-warning', Failed: 'badge-danger', Pending: 'badge-secondary',
  Saved: 'badge-secondary', Posted: 'badge-success'
};
const stateCell = s => s ? `<span class="badge ${TXN_STATE_BADGE[s] || 'badge-secondary'}">${escapeHTMLText(s)}</span>` : '';

function inboxWhen(value) {
  if (!value || String(value).startsWith('0001-')) return '—';
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? String(value) : formatDateTime(d);
}

// 370.6: how long a row has waited, short ("40 min", "5 h", "3 d").
function inboxAge(value) {
  const t = value && !String(value).startsWith('0001-') ? new Date(value).getTime() : NaN;
  if (Number.isNaN(t)) return '—';
  const m = Math.max(0, Math.round((Date.now() - t) / 60000));
  return m < 60 ? `${m} min` : m < 2880 ? `${Math.round(m / 60)} h` : `${Math.round(m / 1440)} d`;
}

async function renderTaskInboxView(container) {
  container.innerHTML = `
    <div class="page-header"><div class="page-title-section"><h1 class="page-title">My work</h1></div>
      <span class="page-section-actions"><button class="btn btn-outline" id="inbox-refresh">Refresh</button></span></div>
    <div class="table-panel s-bd6ccb">
      <div id="inbox-filters" role="group" aria-label="Show" class="s-bdf12d"></div>
      <div id="inbox-errors"></div>
      <div id="inbox-list" class="table-wrapper"><p class="text-muted">Loading your work…</p></div>
    </div>
    <div id="inbox-approvals"></div>`;
  document.getElementById('inbox-refresh').addEventListener('click', () => renderView('approvals'));

  const approvalsHost = document.getElementById('inbox-approvals');
  const [res] = await Promise.all([apiFetch('/api/v1/inbox'), loadApprovals().then(m => m.renderApprovalsView(approvalsHost))]);
  // The embedded screen keeps its own table and actions; only its heading
  // steps down a level so the page has one title.
  const embeddedTitle = approvalsHost.querySelector('h1.page-title');
  if (embeddedTitle) {
    const h2 = document.createElement('h2');
    h2.textContent = 'Approvals waiting for a decision';
    h2.style.cssText = 'font-size:18px;margin:0;';
    embeddedTitle.replaceWith(h2);
  }

  const list = document.getElementById('inbox-list');
  if (!res) { renderErrorPanel(list, 'Could not reach the server to load your work.', () => renderView('approvals')); return; }
  if (!res.ok) { list.innerHTML = ''; await showApiError(res, 'Failed to load your work.'); return; }
  const inbox = await res.json();
  const items = inbox.items || [];
  const counts = inbox.counts || {};

  const filters = document.getElementById('inbox-filters');
  const countFor = id => id === '' ? items.length : items.filter(i => i.source === id).length;
  // A source the viewer has nothing from and is not filtering on stays off
  // the row.
  filters.innerHTML = INBOX_SOURCES.filter(s => s.id === '' || s.id === inboxSourceFilter || countFor(s.id) > 0).map(s => `
    <button class="btn btn-sm ${s.id === inboxSourceFilter ? 'btn-primary' : 'btn-outline'}" data-inbox-source="${escapeHTMLText(s.id)}" aria-pressed="${s.id === inboxSourceFilter}">
      ${escapeHTMLText(s.label)} <span class="badge">${countFor(s.id)}</span></button>`).join('');
  filters.querySelectorAll('[data-inbox-source]').forEach(btn => btn.addEventListener('click', () => {
    inboxSourceFilter = btn.dataset.inboxSource;
    renderView('approvals');
  }));

  const errors = Object.entries(inbox.errors || {});
  document.getElementById('inbox-errors').innerHTML = errors.length
    ? `<p class="text-muted" role="status">Some work could not be loaded: ${errors.map(([k, v]) => `${escapeHTMLText(k)} (${escapeHTMLText(v)})`).join('; ')}. The rest is shown.</p>`
    : '';

  const shown = items.filter(i => !inboxSourceFilter || i.source === inboxSourceFilter);
  if (shown.length === 0) {
    list.innerHTML = `<p class="text-muted oms-detail-empty">${items.length === 0
      ? 'Nothing is waiting for you. Approvals routed to your role, stuck orders and catalog tasks assigned to you will appear here.'
      : 'Nothing of this kind is waiting for you.'}</p>`;
    return;
  }
  list.innerHTML = `<table>
    <thead><tr><th>Where</th><th>What</th><th>State</th><th>Why it is yours</th><th>Next step</th><th>Waiting since</th><th>Due</th><th></th></tr></thead>
    <tbody>${shown.map((item, idx) => `<tr>
      <td>${escapeHTMLText(item.source)}</td>
      <td>${escapeHTMLText(item.title)}${item.overdue ? ' <span class="badge badge-danger">Overdue</span>' : ''}</td>
      <td>${stateCell(item.state)}</td>
      <td>${escapeHTMLText(item.reason || '')}</td>
      <td>${escapeHTMLText(item.next_step || '')}</td>
      <td title="${escapeHTMLText(inboxAge(item.waiting_since))}">${escapeHTMLText(inboxWhen(item.waiting_since))}</td>
      <td>${escapeHTMLText(item.due_date || '—')}</td>
      <td><button class="action-btn" data-inbox-open="${idx}">Open</button></td>
    </tr>`).join('')}</tbody></table>`;
  list.querySelectorAll('[data-inbox-open]').forEach(btn => btn.addEventListener('click', () => openInboxItem(shown[Number(btn.dataset.inboxOpen)])));
  if (counts.approvals === 0 && approvalsHost.querySelector('table') === null) approvalsHost.hidden = true;
}

function openInboxItem(item) {
  if (item.view === 'approvals') {
    // Approvals are decided in the table below - bring the row into view.
    const row = Array.from(document.querySelectorAll('#inbox-approvals tr')).find(tr => tr.textContent.includes(item.doc_id));
    (row || document.getElementById('inbox-approvals')).scrollIntoView({ block: 'center' });
    row?.querySelector('button')?.focus();
    return;
  }
  if (item.view === 'oms') {
    // 284.1: the exception queues live on OMS home.
    try { sessionStorage.setItem('erp_oms_open_queue', item.queue || ''); } catch (_) { /* storage off: the queue buttons are on the page */ }
    setActiveMenu('menu-oms-home');
    renderView('oms:home');
    return;
  }
  if (item.view === 'dataquality') { renderView('dataquality'); return; }
  if (item.view === 'shopify') {
    // 404.1: a failed Shopify sync opens that channel's Shopify page.
    loadViewModule('/view-shopify.js' + new URL(import.meta.url).search)
      .then(m => m.renderShopifyPage(document.getElementById('view-root'), item.doc_id, 'oms'))
      .catch(() => showToast('The Shopify page could not load. Refresh and try again.', { variant: 'error' }));
    return;
  }
  if (item.view === 'import-job') {
    // Stage 55.11: an import with failed rows opens straight on its resume.
    loadViewModule('/view-import-jobs.js' + new URL(import.meta.url).search).then(m => m.openImportResume(item.doc_id));
    return;
  }
  if (item.view === 'pim' && item.doctype === 'PIMImportSchedule') {
    currentPIMTab = 'import-schedules';
    setActiveMenu('menu-pim');
    renderView(`pim:${currentPIMTab}`);
    return;
  }
  if (item.view === 'pim') {
    currentPIMTab = 'my-work';
    setActiveMenu('menu-pim');
    renderView(`pim:${currentPIMTab}`);
    return;
  }
  // 370.9: every other row opens its screen; a screen that can find one
  // record (Bill history) reads the reference handed to it here.
  if (item.view) {
    const screen = item.view.split(':')[0];
    if (item.doc_id) {
      try { sessionStorage.setItem('erp_inbox_ref:' + screen, item.doc_id); } catch (_) { /* storage off: the title names the reference */ }
    }
    renderView(item.view);
  }
}

// 370.6: Home's "My work" - the first five rows (overdue, then oldest) that
// are not approvals (Home lists those with Approve / Reject above this). A revisit
// within a minute draws the last rows and does not ask again.
const HOME_WORK_ROWS = 5;
let homeWorkLast = null;
async function mountHomeWork(host) {
  const tok = localStorage.getItem('erp_token');
  const draw = items => {
    if (!host.isConnected) return;
    const rows = (items || []).filter(i => i.source !== 'Approval');
    if (!rows.length) { host.replaceChildren(); return; }
    const shown = rows.slice(0, HOME_WORK_ROWS);
    host.className = 'table-panel home-approvals';
    host.innerHTML = `
      <div class="home-approvals-head">
        <h2>My work</h2>
        <button type="button" class="btn btn-sm btn-outline" data-hw-all>All (${rows.length})</button>
      </div>
      <div class="table-wrapper"><table>
        <thead><tr><th>What</th><th>Why</th><th>Waiting</th><th>Next step</th><th></th></tr></thead>
        <tbody>${shown.map((item, i) => `<tr>
          <td>${escapeHTMLText(item.title)}${item.overdue ? ' <span class="badge badge-danger">Overdue</span>' : ''} ${stateCell(item.state)}</td>
          <td>${escapeHTMLText(item.reason || '')}</td>
          <td class="nowrap" title="${escapeHTMLText(inboxWhen(item.waiting_since))}">${escapeHTMLText(inboxAge(item.waiting_since))}</td>
          <td>${escapeHTMLText(item.next_step || '')}</td>
          <td class="home-approvals-actions"><button type="button" class="action-btn" data-hw-open="${i}">Open</button></td>
        </tr>`).join('')}</tbody>
      </table></div>`;
    host.querySelector('[data-hw-all]').addEventListener('click', () => navigateHomeAction({ view: 'approvals', menuId: 'menu-approvals' }));
    host.querySelectorAll('[data-hw-open]').forEach(btn => btn.addEventListener('click', () => openInboxItem(shown[Number(btn.dataset.hwOpen)])));
  };
  const last = homeWorkLast && homeWorkLast.tok === tok ? homeWorkLast : null;
  if (last) draw(last.items);
  if (last && Date.now() - last.at < 60000) return;
  const res = await apiFetch('/api/v1/inbox');
  if (!res || !res.ok) return; // Home stays as it is; My work says why
  const items = (await res.json()).items || [];
  homeWorkLast = { items, tok, at: Date.now() };
  draw(items);
}

export { renderTaskInboxView, openInboxItem, mountHomeWork };
