// 496.6 (ask 496, smarter ERP phase 1): just before a save, ask whether a
// value is far from its own history (engines/doc_unusual_values.go) and show
// the reasons as "Save anyway?". A warning, never a refusal: when the check
// fails, is switched off or takes more than a few seconds, the save goes on.
//
// A save site calls it once, right before its own request:
//   const { confirmUnusual } = await import('./unusual-check.js' + new URL(import.meta.url).search);
//   if (!await confirmUnusual('PurchaseOrder', payload, id)) return;

const CHECK_URL = '/api/v1/unusual-values/check';
const WAIT_MS = 2500;

export async function unusualWarnings(doctype, doc, id = '') {
  try {
    // apiFetchOnce (app.js): the session's token, a time limit, and a 429
    // waited out quietly; unlike apiFetch it does not count as a write.
    const res = await apiFetchOnce(CHECK_URL, {
      method: 'POST',
      body: JSON.stringify({ doctype, id: id || '', doc: doc || {} }),
      timeoutMs: WAIT_MS
    });
    if (!res || !res.ok) return [];
    const out = await res.json();
    return Array.isArray(out && out.warnings) ? out.warnings : [];
  } catch {
    return [];
  }
}

export async function confirmUnusual(doctype, doc, id = '') {
  const warnings = await unusualWarnings(doctype, doc, id);
  if (!warnings.length) return true;
  const text = warnings.map(w => String(w.message || '')).filter(Boolean).join('\n');
  return showCustomConfirm(text, 'Save anyway?');
}
