// 496.9 (ask 496, smarter ERP phase 3b): "Like last time" on a New PO, a
// B2B invoice and a bill with no PO. It finds the party's latest issued
// document of that kind (not a draft, cancelled or rejected), newest first
// through the list API, and hands it back for the screen to copy its lines,
// store and terms. Each screen decides what it copies; this only finds it.
const NOT_ISSUED = new Set(['Draft', 'Cancelled', 'Rejected']);

// lastIssued returns the latest issued doctype whose field is party, or null.
// keep narrows it further (a bill with no PO among vendor bills).
export async function lastIssued(doctype, field, party, keep = () => true) {
  const params = new URLSearchParams({ sort: 'recent', limit: '10' });
  params.set(field, party);
  const res = await apiFetch(`/api/v1/doc/${encodeURIComponent(doctype)}?${params}`);
  if (!res) return null;
  if (!res.ok) { await showApiError(res, 'The last one could not be found.'); return null; }
  const docs = await res.json();
  return (Array.isArray(docs) ? docs : []).find(d => !NOT_ISSUED.has(d.status) && keep(d)) || null;
}

// likeLastTime asks for the party first, asks before replacing lines already
// typed, and says so when there is no earlier one.
export async function likeLastTime({ doctype, field, party, partyLabel, hasLines = false, keep }) {
  party = String(party || '').trim();
  if (!party) { await showCustomAlert(`Choose the ${partyLabel} first.`, 'Like last time'); return null; }
  if (hasLines && !await showCustomConfirm('Replace the lines with last time\'s?', 'Like last time')) return null;
  const last = await lastIssued(doctype, field, party, keep);
  if (!last) { await showCustomAlert(`Nothing earlier for ${party}.`, 'Like last time'); return null; }
  return last;
}

// linesOf reads a line list stored as an array or as a JSON string.
export function linesOf(v) {
  if (typeof v === 'string') { try { v = JSON.parse(v || '[]'); } catch (_) { v = []; } }
  return Array.isArray(v) ? v : [];
}
