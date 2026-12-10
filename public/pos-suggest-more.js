// 496.10 (ask 496, smarter ERP phase 4): items often bought with the one just
// scanned, as up to three chips under the scan box. view-pos.js asks only
// after the line is on the bill and only while the till's suggestions are on;
// nothing here waits on the scanner or stands in its way. A tap adds the item
// the way a pick does. Items already on the bill are not offered.

const WAIT_MS = 2500;
let asked = 0; // a newer scan replaces an older answer still on its way

export async function showBoughtTogether(sku, store, inCart, add) {
  const errorEl = document.getElementById('pos-scan-error');
  if (!errorEl || !store || !sku) return;
  let box = document.getElementById('pos-together');
  if (!box) {
    box = document.createElement('div');
    box.id = 'pos-together';
    box.className = 'pos-asked-row hidden';
    errorEl.parentNode.insertBefore(box, errorEl);
  }
  const mine = ++asked;
  let items = [];
  try {
    const res = await apiFetchOnce(`/api/v1/pos/bought-together?store=${encodeURIComponent(store)}&sku=${encodeURIComponent(sku)}`, { timeoutMs: WAIT_MS });
    if (res && res.ok) items = ((await res.json()) || {}).items || [];
  } catch { items = []; }
  if (mine !== asked) return;
  const have = new Set(inCart());
  items = items.filter(i => i && i.sku && !have.has(i.sku));
  if (!items.length) { box.classList.add('hidden'); box.innerHTML = ''; return; }
  box.innerHTML = '<span>Often bought with it</span>' + items.map(i =>
    `<button type="button" class="btn btn-sm btn-outline" data-together="${escapeHTMLText(i.sku)}" title="${escapeHTMLText(i.sku)}">${escapeHTMLText(i.name || i.sku)}</button>`).join('');
  box.classList.remove('hidden');
  box.querySelectorAll('[data-together]').forEach(b => b.addEventListener('click', () => {
    const it = items.find(i => i.sku === b.dataset.together);
    box.classList.add('hidden');
    if (it) add(it.sku, it.name || it.sku, '', '');
  }));
}

// hideBoughtTogether clears the chips (a new sale, a cleared bill).
export function hideBoughtTogether() {
  asked++;
  const box = document.getElementById('pos-together');
  if (box) { box.classList.add('hidden'); box.innerHTML = ''; }
}
