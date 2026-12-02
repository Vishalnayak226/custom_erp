// Item 340.15 (ask 340): what an approver decides, before they decide it.
// Opened from a waiting document's reference on Home and on Approvals: its
// fields (GET /doc/{doctype}/meta for the labels), its files (the attachments
// panel), the ledger lines it will post (GET /finance/dry-run, 340.16) and
// its approval history (GET /approval/log). Approve, Send back and Reject
// use the one decision path Home and Approvals share (view-home-approvals.js).
// Send back shows only where the server says a person sent it
// (_approval.send_back_ok, engines/approval_send_back.go).

const VERSION = new URL(import.meta.url).search;
const SKIP = new Set(['id', 'doctype', 'status', 'name', 'code', 'escalated_to_role', 'approval_reminded_at', 'approval_escalated_at']);
const esc = (s) => escapeHTMLText(s == null ? '' : String(s));
const when = (s) => String(s || '').replace('T', ' ').slice(0, 16);

async function getJSON(url) {
  const res = await apiFetch(url);
  if (!res || !res.ok) return null;
  try { return await res.json(); } catch (_) { return null; }
}

// The document's own values, in its form's order, labelled as on its form.
function fieldsHTML(item, meta) {
  const shown = (v) => v !== null && v !== undefined && v !== '' && typeof v !== 'object' && !/^\s*[[{]/.test(String(v));
  const fields = Array.isArray(meta) && meta.length
    ? meta.filter(f => f.fieldtype !== 'Table' && !SKIP.has(f.fieldname)).map(f => [getTranslatedLabel(f.label || f.fieldname), item[f.fieldname]])
    : Object.keys(item).filter(k => !k.startsWith('_') && !SKIP.has(k)).map(k => [humanizeIdentifier(k.replace(/_(.)/g, (_, c) => c.toUpperCase()).replace(/^./, c => c.toUpperCase())), item[k]]);
  const rows = fields.filter(([, v]) => shown(v));
  // 403.4 / 403.2: what changed, or the worst case, set by the engine for the approver.
  if (shown(item.approval_note) && !fields.some(([, v]) => v === item.approval_note)) rows.unshift(['Note', item.approval_note]);
  if (!rows.length) return '';
  return `<dl class="approval-drawer-fields">${rows.map(([label, v]) =>
    `<dt>${esc(label)}</dt><dd>${typeof v === 'number' ? formatNumber(v) : esc(v)}</dd>`).join('')}</dl>`;
}

function ledgerHTML(dry) {
  if (!dry || dry.source === 'none') return '';
  if (dry.refused) return `<h4>Ledger</h4><div class="text-muted">${esc(dry.refused)}</div>`;
  const lines = dry.lines || [];
  if (!lines.length) return '';
  const total = (k) => lines.reduce((s, l) => s + (Number(l[k]) || 0), 0);
  return `<h4>Ledger</h4><div class="table-wrapper"><table>
    <thead><tr><th>Account</th><th class="num">Dr</th><th class="num">Cr</th></tr></thead>
    <tbody>${lines.map(l => `<tr><td>${esc(l.account)}${l.name ? ` · ${esc(l.name)}` : ''}</td>
      <td class="num">${l.debit ? formatNumber(l.debit) : ''}</td><td class="num">${l.credit ? formatNumber(l.credit) : ''}</td></tr>`).join('')}
      <tr class="approval-drawer-total"><td>Total</td><td class="num">${formatNumber(total('debit'))}</td><td class="num">${formatNumber(total('credit'))}</td></tr>
    </tbody></table></div>`;
}

function historyHTML(log) {
  if (!Array.isArray(log) || !log.length) return '';
  return `<h4>History</h4><div class="table-wrapper"><table>
    <tbody>${log.map(e => `<tr><td>${esc(when(e.created_at))}</td><td>${esc(e.action)}</td><td>${esc(e.actor_user_id)}</td><td>${esc(e.comment)}</td></tr>`).join('')}</tbody>
  </table></div>`;
}

// item is a row of /approval/pending. onDone runs after a decision is recorded.
export async function openApprovalDrawer(item, onDone) {
  document.getElementById('approval-drawer')?.remove();
  const returnFocus = document.activeElement;
  const reference = item.code || item.name || item.id;
  const sendBack = !!(item._approval && item._approval.send_back_ok);
  const drawer = document.createElement('div');
  drawer.id = 'approval-drawer';
  drawer.className = 'modal-overlay open';
  drawer.setAttribute('role', 'dialog');
  drawer.setAttribute('aria-modal', 'true');
  drawer.setAttribute('aria-labelledby', 'approval-drawer-title');
  drawer.innerHTML = `
    <div class="modal-container approval-drawer-container">
      <div class="modal-header">
        <h3 class="modal-title" id="approval-drawer-title">${esc(getDoctypeLabel(item.doctype))} ${esc(reference)}</h3>
        <button type="button" class="modal-close" aria-label="Close">&times;</button>
      </div>
      <div class="modal-body" data-ad-body><p class="text-muted">Loading&hellip;</p></div>
      <div class="modal-footer">
        <button type="button" class="btn btn-primary" data-ad-decide="Approved">Approve</button>
        ${sendBack ? '<button type="button" class="btn btn-outline" data-ad-decide="Sent back">Send back</button>' : ''}
        <button type="button" class="btn btn-danger" data-ad-decide="Rejected">Reject</button>
        <button type="button" class="btn btn-secondary" data-ad-close>Close</button>
      </div>
    </div>`;
  document.body.appendChild(drawer);
  const close = () => {
    drawer.remove();
    if (returnFocus && returnFocus.focus) returnFocus.focus();
  };
  drawer.querySelector('.modal-close').addEventListener('click', close);
  drawer.querySelector('[data-ad-close]').addEventListener('click', close);
  drawer.addEventListener('click', (e) => { if (e.target === drawer) close(); });
  drawer.addEventListener('keydown', (e) => { if (e.key === 'Escape') { e.stopPropagation(); close(); } });
  drawer.querySelector('.modal-close').focus();
  drawer.querySelectorAll('[data-ad-decide]').forEach(btn => btn.addEventListener('click', () => {
    const decision = btn.dataset.adDecide;
    const busy = decision === 'Approved' ? 'Approving...' : decision === 'Rejected' ? 'Rejecting...' : 'Sending back...';
    guardAgainstDoubleSubmit(btn, busy, async () => {
      const { decideOneApproval } = await import('./view-home-approvals.js' + VERSION);
      if (await decideOneApproval(item.doctype, item.id, decision)) {
        close();
        if (onDone) onDone();
      }
    });
  }));

  const q = `doctype=${encodeURIComponent(item.doctype)}&document_id=${encodeURIComponent(item.id)}`;
  const [meta, dry, log, files] = await Promise.all([
    getJSON(`/api/v1/doc/${encodeURIComponent(item.doctype)}/meta`),
    getJSON(`/api/v1/finance/dry-run?${q}`),
    getJSON(`/api/v1/approval/log?${q}`),
    getJSON(`/api/v1/attachments/${encodeURIComponent(item.doctype)}/${encodeURIComponent(item.id)}`)
  ]);
  if (!drawer.isConnected) return;
  const hasFiles = !!(files && (files.attachments || []).length);
  const body = drawer.querySelector('[data-ad-body]');
  body.innerHTML = [fieldsHTML(item, meta), hasFiles ? '<div data-ad-files></div>' : '', ledgerHTML(dry), historyHTML(log)].join('')
    || '<p class="text-muted">Nothing more to show.</p>';
  if (hasFiles) {
    const { renderAttachmentsPanel } = await import('./attachments-panel.js' + VERSION);
    renderAttachmentsPanel(body.querySelector('[data-ad-files]'), item.doctype, item.id, { title: 'Files' });
  }
}
