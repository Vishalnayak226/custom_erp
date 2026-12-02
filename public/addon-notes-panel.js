// 370.20: what an installed add-on says about a record - the packaging
// inspection's answer on a goods receipt. One block per add-on placed on the
// document type (its placement title), with the note it wrote back through
// PUT /api/public/v1/addon-notes/{type}/{id}. Nothing shows when no add-on is
// placed there. The server applies the record's own read rule.
//
//   renderAddonNotesPanel(holder, 'GRN', grnId)

const esc = (s) => escapeHTMLText(s == null ? '' : String(s));
const BADGE = { Passed: 'badge-success', Failed: 'badge-danger', Pending: 'badge-warning' };

function noteHTML(n) {
  const when = (n.updated_at || '').replace('T', ' ').slice(0, 16);
  const head = `<strong>${esc(n.title)}</strong>${n.addon_status === 'Paused' ? ' <span class="badge badge-secondary">Paused</span>' : ''}`;
  if (!n.status) return `<div class="att-panel">${head}<div class="text-muted">No note yet</div></div>`;
  const link = /^https:\/\//i.test(n.url || '') ? ` <a href="${esc(n.url)}" target="_blank" rel="noopener noreferrer">Open</a>` : '';
  return `<div class="att-panel">${head}
    <div><span class="badge ${BADGE[n.status] || 'badge-secondary'}">${esc(n.status)}</span> ${esc(n.summary)}${link}</div>
    <div class="text-muted">${esc(n.addon_name)} &middot; ${esc(when)}</div></div>`;
}

export async function renderAddonNotesPanel(holder, doctype, id) {
  if (!holder) return;
  const res = await apiFetch(`/api/v1/addon-notes/${encodeURIComponent(doctype)}/${encodeURIComponent(id)}`);
  if (!res) return;
  if (!res.ok) {
    holder.innerHTML = `<div class="text-muted">${esc(await getErrorMessage(res, 'Add-on notes could not be loaded.'))}</div>`;
    return;
  }
  const notes = (await res.json()).notes || [];
  holder.innerHTML = notes.map(noteHTML).join('');
}
