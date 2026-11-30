// Items 340.1 / 340.2 (ask 340): the approvals waiting on you, decided from
// Home. The card counts Waiting · Due soon · Overdue; below it the waiting
// rows, overdue first, each with Approve / Reject, and Approve all. Due soon
// and overdue come from the server (_approval.due on each row of
// /approval/pending, the approvals.reminder_hours / escalation_hours settings).
// The two decision paths here are shared with Approvals (view-procurement.js):
//   decideOneApproval   - one document, POST /approval/decide;
//   decideApprovalBatch - the frozen list, one POST /approval/decide-batch:
//                         one batch id, each row answered (engines/approval_batch.go).
// 340.15: a row's reference opens what it will do (approval-drawer.js), where
// it can also be sent back to its maker with a note - one at a time, never in a batch.

const HOME_ROWS = 8;
const DUE_RANK = { overdue: 0, soon: 1, '': 2 };
const NOT_DONE = { stale: 'changed', ineligible: 'decide alone', already_actioned: 'already decided', failed: 'failed' };

const dueOf = item => (item._approval && item._approval.due) || '';
const waitedOf = item => (item._approval && item._approval.waited_hours) || 0;
const batchOk = item => !!(item._approval && item._approval.batch_ok);
const referenceOf = item => item.code || item.name || item.id;

async function askRejectReason(what) {
  const reason = await showCustomPrompt(`Reason for rejecting ${what}:`);
  if (reason === null) return null;
  if (!reason.trim()) {
    showToast('Give a reason to reject.', { variant: 'warning' });
    return null;
  }
  return reason.trim();
}

// 340.15: what the maker should correct (APPROV-0844 without it).
async function askSendBackNote() {
  const note = await showCustomPrompt('Why is it sent back', '', 'Send back');
  if (note === null) return null;
  if (!note.trim()) {
    showToast('Write what to correct.', { variant: 'warning' });
    return null;
  }
  return note.trim();
}

// One document: Approved, Rejected or Sent back. True once the decision is recorded.
async function decideOneApproval(doctype, documentId, decision) {
  let comment = '';
  if (decision === 'Rejected') {
    comment = await askRejectReason('this document');
    if (comment === null) return false;
  } else if (decision === 'Sent back') {
    comment = await askSendBackNote();
    if (comment === null) return false;
  }
  const res = await apiFetch('/api/v1/approval/decide', {
    method: 'POST',
    body: JSON.stringify({ doctype, document_id: documentId, decision, comment })
  });
  if (!res) return false;
  if (!res.ok) {
    await showApiError(res, 'Failed to record decision.');
    return false;
  }
  // 49.2.4: a decision hook's result the approver must see now and nowhere
  // else (a password reset's one-time password) comes back as `detail`.
  const data = await res.json();
  if (data && data.detail) {
    await showCustomAlert(data.detail, 'Decision Recorded');
  } else {
    // BLD-035: document_status is the real outcome (an approved vendor
    // invoice override is Paid, not just Approved).
    const label = getDoctypeLabel(doctype);
    const message = decision === 'Sent back' ? `${label} sent back.`
      : data && data.document_status
        ? describeDocumentStatusOutcome(label, data.document_status)
        : `${label} ${decision === 'Approved' ? 'approved' : 'rejected'}.`;
    showToast(message, { variant: decision === 'Approved' ? 'success' : 'warning' });
  }
  return true;
}

// The frozen list, as one batch: picked is [{doctype, id, version, ref}].
// True once the batch ran (some rows may still be not done - the toast says which).
async function decideApprovalBatch(decision, picked) {
  if (!picked.length) return false;
  const n = picked.length;
  const what = `${n} ${n === 1 ? 'document' : 'documents'}`;
  let comment = '';
  if (decision === 'Rejected') {
    comment = await askRejectReason(what);
    if (comment === null) return false;
  } else if (!(await showCustomConfirm(`Approve ${what}?`, 'Approve'))) {
    return false;
  }
  const res = await apiFetch('/api/v1/approval/decide-batch', {
    method: 'POST',
    commandKey: 'approval.decide.batch',
    body: JSON.stringify({ decision, comment, items: picked.map(p => ({ doctype: p.doctype, document_id: p.id, version: p.version || '' })) })
  });
  if (!res) return false;
  if (!res.ok) {
    await showApiError(res, 'Failed to record the decisions.');
    return false;
  }
  const batch = await res.json();
  const counts = batch.counts || {};
  const done = (counts.approved || 0) + (counts.rejected || 0);
  const notDone = (batch.results || []).filter(r => r.outcome !== 'approved' && r.outcome !== 'rejected');
  const refOf = r => (picked.find(p => p.doctype === r.doctype && p.id === r.document_id) || {}).ref || r.document_id;
  const verb = decision === 'Approved' ? 'approved' : 'rejected';
  const list = notDone.slice(0, 5).map(r => `${refOf(r)} (${NOT_DONE[r.outcome] || r.outcome})`).join(', ');
  showToast(notDone.length ? `${done} ${verb}. Not done: ${list}${notDone.length > 5 ? '…' : ''}.` : `${done} ${verb}.`,
    { variant: notDone.length ? 'warning' : 'success', ms: 8000 });
  return true;
}

// Home's card and waiting rows. Called again with fresh rows after a revisit
// drew the last ones, so it reuses what it drew.
function mountHomeApprovals(statsRow, items) {
  if (!statsRow.isConnected) return;
  items = items || [];
  const total = items.length;
  const soon = items.filter(i => dueOf(i) === 'soon').length;
  const overdue = items.filter(i => dueOf(i) === 'overdue').length;

  let card = statsRow.querySelector('[data-home-approvals]');
  if (!card) {
    card = document.createElement('div');
    card.className = 'stat-card home-approvals-card';
    card.dataset.homeApprovals = '';
    makeClickable(card, () => navigateHomeAction({ view: 'approvals', menuId: 'menu-approvals' }));
    statsRow.prepend(card);
  }
  card.innerHTML = `
    <div class="stat-info">
      <span class="stat-val">${total}</span>
      <span class="stat-label">Waiting · ${soon} due soon · ${overdue} overdue</span>
    </div>`;

  const next = statsRow.nextElementSibling;
  let panel = next && next.matches('[data-home-approvals-list]') ? next : null;
  if (!total) {
    if (panel) panel.remove();
    return;
  }
  if (!panel) {
    panel = document.createElement('div');
    panel.className = 'table-panel home-approvals';
    panel.dataset.homeApprovalsList = '';
    statsRow.after(panel);
  }
  const rows = [...items].sort((a, b) => (DUE_RANK[dueOf(a)] ?? 2) - (DUE_RANK[dueOf(b)] ?? 2) || waitedOf(b) - waitedOf(a));
  const shown = rows.slice(0, HOME_ROWS);
  const all = items.filter(batchOk);
  const badge = item => dueOf(item) === 'overdue' ? '<span class="badge badge-danger">Overdue</span>'
    : dueOf(item) === 'soon' ? '<span class="badge badge-warning">Due soon</span>' : '';
  panel.innerHTML = `
    <div class="home-approvals-head">
      <h2>Approvals</h2>
      ${all.length ? `<button type="button" class="btn btn-sm btn-primary" data-ha-all>Approve all (${all.length})</button>` : ''}
    </div>
    <div class="table-wrapper"><table>
      <tbody>
        ${shown.map((item, i) => {
          const amount = item.total_amount ?? item.amount ?? '';
          return `<tr>
            <td>${escapeHTMLText(getDoctypeLabel(item.doctype))}</td>
            <td><button type="button" class="link-btn approval-ref" data-ha-open="${i}">${escapeHTMLText(referenceOf(item))}</button> ${badge(item)}</td>
            <td class="num">${amount !== '' ? formatNumber(amount) : ''}</td>
            <td class="home-approvals-actions">
              <button type="button" class="action-btn" data-ha-row="${i}" data-ha-decision="Approved">Approve</button>
              <button type="button" class="action-btn action-btn-danger" data-ha-row="${i}" data-ha-decision="Rejected">Reject</button>
            </td>
          </tr>`;
        }).join('')}
      </tbody>
    </table></div>
    ${total > shown.length ? `<button type="button" class="link-btn approval-ref" data-ha-more>All ${total} waiting</button>` : ''}`;

  const refresh = () => renderView('home');
  panel.querySelectorAll('[data-ha-open]').forEach(btn => btn.addEventListener('click', async () => {
    const { openApprovalDrawer } = await import('./approval-drawer.js' + new URL(import.meta.url).search);
    openApprovalDrawer(shown[Number(btn.dataset.haOpen)], refresh);
  }));
  panel.querySelectorAll('[data-ha-row]').forEach(btn => btn.addEventListener('click', () => {
    const item = shown[Number(btn.dataset.haRow)];
    const decision = btn.dataset.haDecision;
    guardAgainstDoubleSubmit(btn, decision === 'Approved' ? 'Approving...' : 'Rejecting...', async () => {
      if (await decideOneApproval(item.doctype, item.id, decision)) refresh();
    });
  }));
  const allBtn = panel.querySelector('[data-ha-all]');
  if (allBtn) allBtn.addEventListener('click', () => guardAgainstDoubleSubmit(allBtn, 'Working...', async () => {
    const picked = all.map(item => ({ doctype: item.doctype, id: item.id, version: item._approval.version, ref: referenceOf(item) }));
    if (await decideApprovalBatch('Approved', picked)) refresh();
  }));
  const more = panel.querySelector('[data-ha-more]');
  if (more) more.addEventListener('click', () => navigateHomeAction({ view: 'approvals', menuId: 'menu-approvals' }));
}

export { mountHomeApprovals, decideOneApproval, decideApprovalBatch };
