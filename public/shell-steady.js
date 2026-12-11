// Stage 152.3 / 152.4: a steady shell.
// - On leaving the page (F5, Refresh of the browser, closing the tab) the
//   menu's shape and the screen are kept in this tab's sessionStorage, and
//   theme-boot.js paints them back, with their stylesheets, before the first
//   frame (488.1; app.js paintLastShell takes over), so a reload does not
//   look like one.
// - A screen redrawn in place (the Refresh button, a kept re-render) keeps its
//   inner scroll positions and focus, and only the parts whose text changed
//   flash (renderView calls steadyMemo before the swap, steadyApply after).
// - A list wider than its box keeps a sideways scrollbar on screen (439.11).
// - A refresh keeps the screen itself: its boxes, ticks, the search last run,
//   an open dialog, its scroll (513.1-513.3, keepApply at the end).
// Loaded once signed in (app.js); exports land on window.

const V = new URL(import.meta.url).search;
const KEY = 'erp_shell';
const MAX_VIEW = 800000; // characters; a bigger screen is redrawn, not kept

if (!document.querySelector('link[href*="shell-steady.css"]')) {
  const link = document.createElement('link');
  link.rel = 'stylesheet';
  link.href = `/shell-steady.css${V}`;
  document.head.appendChild(link);
}

// The saved copy has been painted by now (paintLastShell runs before init):
// its inner lists go back where they were scrolled, then it is dropped - it
// must not sit in the tab's storage quota for the whole session.
try {
  const s = JSON.parse(sessionStorage.getItem(KEY) || 'null'), root = document.getElementById('view-root');
  if (s?.sc && root?.getAttribute('aria-busy')) placeScrolls(s.sc, root);
  // The top bar's store, as it was, until mountStoreSwitch has asked the
  // server (about a second): it needs store.css for its width.
  const host = document.getElementById('store-switch');
  if (s?.store && host && s.who === localStorage.getItem('erp_username')) {
    window.loadViewStyles?.('store.css').then(() => {
      if (host.classList.contains('hidden')) { host.innerHTML = s.store; host.classList.remove('hidden'); }
    });
  }
  const ver = document.getElementById('app-version-line');
  if (s?.ver && ver?.classList.contains('hidden')) { ver.textContent = s.ver; ver.classList.remove('hidden'); }
  sessionStorage.removeItem(KEY);
} catch (e) { /* storage off */ }

// 446: the copy shows what is typed, not only what each box was drawn with -
// innerHTML keeps a box's value attribute, so a reload flashed the old figures
// of a half-typed PO or goods receipt before the kept work came back. Taken
// from a clone, so the live page (and its unsaved-work checks) is untouched.
// A password box is never copied.
// 455.1: the copy is made in a <template>'s document, which has no window, so
// nothing in it loads. A clone in this document fetched every picture on the
// screen again as the page closed (and a blob: picture broke the CSP).
function snapshotWithValues(root) {
  try {
    const copy = document.createElement('template').content.ownerDocument.importNode(root, true);
    const live = root.querySelectorAll('input, textarea, select');
    const dup = copy.querySelectorAll('input, textarea, select');
    const shown = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').get; // a name box's name, not its code
    live.forEach((f, i) => {
      const c = dup[i];
      if (!c || c.tagName !== f.tagName) return;
      if (f.tagName === 'TEXTAREA') c.textContent = f.value;
      else if (f.tagName === 'SELECT') [...c.options].forEach((o, k) => o.toggleAttribute('selected', !!(f.options[k] && f.options[k].selected)));
      else if (/^(checkbox|radio)$/.test(f.type)) c.toggleAttribute('checked', f.checked);
      else if (!/^(password|file|hidden)$/.test(f.type)) c.setAttribute('value', shown.call(f));
    });
    return copy.innerHTML;
  } catch (e) {
    return root.innerHTML;
  }
}

addEventListener('pagehide', () => {
  try {
    const app = document.getElementById('app-root'), root = document.getElementById('view-root');
    if (!app || app.classList.contains('hidden') || !root) { sessionStorage.removeItem(KEY); return; }
    let view = root.getAttribute('aria-busy') ? '' : snapshotWithValues(root);
    if (view.length > MAX_VIEW) view = '';
    // Object URLs die with the page; the redraw brings the pictures back.
    view = view.replace(/\ssrc="blob:[^"]*"/g, '');
    // 200.2: the page's CSP drops a style="" read back from HTML, so a screen
    // that set its own padding painted without it and jumped when the real one
    // came; paintLastShell puts these back through the style object.
    view = view.replace(/(<[a-z][^<>]*?\s)style="/gi, '$1data-snap-style="');
    const shell = {
      who: localStorage.getItem('erp_username'),
      hash: location.hash,
      li: [...document.querySelectorAll('.sidebar-menu > li')].map(li => li.className),
      act: document.querySelector('.sidebar-menu > li > a.active')?.id || '',
      view,
      sc: view ? scrollsOf(root) : [],
      store: document.querySelector('#store-switch:not(.hidden)')?.innerHTML || '',
      ver: document.querySelector('#app-version-line:not(.hidden)')?.textContent || '',
      // 488.1: what theme-boot.js needs to paint all of it before the first
      // frame - the screen's stylesheets in their order (styles.css is in the
      // page already; a print-only sheet is not for the screen), the sheets
      // built at run time, the tab title, the search box's hint, the user line,
      // and the build, so a release in between drops the copy. A sheet keeps
      // its id: the script that adds it finds it by that and adds no second.
      css: [...document.querySelectorAll('head link[rel="stylesheet"]')]
        .filter(l => !l.disabled && (!l.media || /^(all|screen)$/.test(l.media)))
        .map(l => ({ href: l.getAttribute('href') || '', id: l.id }))
        .filter((c, i, all) => c.href.startsWith('/') && !c.href.startsWith('//') && !c.href.startsWith('/styles.css') && all.findIndex(o => o.href === c.href) === i),
      sheets: document.adoptedStyleSheets.filter(s => s.erpId && s.erpId !== 'brand-accent-css')
        .map(s => ({ id: s.erpId, css: [...s.cssRules].map(r => r.cssText).join('\n') })),
      title: document.title,
      ph: document.getElementById('global-search')?.placeholder || '',
      user: ['sidebar-avatar', 'sidebar-username', 'sidebar-role'].map(id => document.getElementById(id)?.innerHTML ?? null),
      // parts added beside the page a moment after load: a waiting heal's
      // strip, the client's name in the top bar
      extras: ['heal-strip', 'header-company'].map(id => {
        const el = document.getElementById(id) || document.querySelector(`[data-boot-copy="${id}"]`);
        return el ? { id, html: el.outerHTML } : null;
      }).filter(Boolean),
      build: document.querySelector('script[src*="/app.js"]')?.getAttribute('src') || ''
    };
    try {
      sessionStorage.setItem(KEY, JSON.stringify(shell));
    } catch (e) {
      shell.view = ''; // over the quota: keep the menu at least
      sessionStorage.setItem(KEY, JSON.stringify(shell));
    }
  } catch (e) { /* storage off - the reload just draws as before */ }
});

// The child-index path from root to el.
function pathOf(el, root) {
  const p = [];
  for (let n = el; n && n !== root; n = n.parentElement) {
    if (!n.parentElement) return null;
    p.unshift(Array.prototype.indexOf.call(n.parentElement.children, n));
  }
  return p;
}

function atPath(root, p, tag) {
  let n = root;
  for (const i of p) { n = n?.children[i]; if (!n) return null; }
  return n.tagName === tag ? n : null;
}

function scrollsOf(root) {
  const out = [];
  for (const el of root.querySelectorAll('*')) {
    if (el.scrollTop || el.scrollLeft) {
      const p = pathOf(el, root);
      if (p) out.push({ p, tag: el.tagName, top: el.scrollTop, left: el.scrollLeft });
    }
  }
  return out;
}

function placeScrolls(list, root) {
  for (const s of list) {
    const el = atPath(root, s.p, s.tag);
    if (el) { el.scrollTop = s.top; el.scrollLeft = s.left; }
  }
}

// 370.6: browser Back brings a screen back as it was left - the page and its
// lists scrolled where they were, and the row last clicked marked. Filters
// come back on their own (the address carries a list's search and page; the
// other screens keep theirs while the tab is open). Per tab, the newest 30
// screens, keyed by address.
const BACK_KEY = 'erp_back_memo';
let picked = null;
addEventListener('pointerdown', (e) => {
  const tr = e.target.closest?.('#view-root tbody tr');
  if (tr) picked = tr;
}, { capture: true, passive: true });
const rowText = tr => tr.textContent.replace(/\s+/g, ' ').trim().slice(0, 80);
function readBack() {
  try { return JSON.parse(sessionStorage.getItem(BACK_KEY) || '{}') || {}; } catch (e) { return {}; }
}

// Called by renderView while the screen being left is still attached.
export function backMemoSave(hash, root) {
  if (!hash || !root) return;
  const all = readBack();
  const pick = picked && root.contains(picked) ? { p: pathOf(picked, root), text: rowText(picked) } : null;
  all[hash] = { top: root.scrollTop, sc: scrollsOf(root), pick, at: Date.now() };
  for (const k of Object.keys(all).sort((a, b) => all[b].at - all[a].at).slice(30)) delete all[k];
  try { sessionStorage.setItem(BACK_KEY, JSON.stringify(all)); } catch (e) { /* storage off: Back starts at the top */ }
}

// Called after a Back render. Rows can arrive after the screen does, so it
// tries each frame for a few seconds, and stops the moment the user acts.
export function backMemoApply(hash, root) {
  const m = readBack()[hash];
  if (!m || !root) return;
  let stop = false;
  const quit = () => { stop = true; };
  for (const t of ['pointerdown', 'keydown', 'wheel', 'touchstart']) addEventListener(t, quit, { once: true, capture: true, passive: true });
  const until = Date.now() + 2500;
  const step = () => {
    if (stop || location.hash !== hash) return;
    let done = true;
    if (m.pick && !root.querySelector('tr.back-picked')) {
      const tr = atPath(root, m.pick.p || [], 'TR');
      if (tr && rowText(tr) === m.pick.text) tr.classList.add('back-picked');
      else done = false;
    }
    for (const s of m.sc || []) {
      const el = atPath(root, s.p, s.tag);
      if (el) { el.scrollTop = s.top; el.scrollLeft = s.left; }
      if (!el || el.scrollTop < s.top - 2) done = false;
    }
    if (m.top) root.scrollTop = m.top;
    if (root.scrollTop < m.top - 2) done = false;
    if (!done && Date.now() < until) requestAnimationFrame(step);
  };
  step();
}

// Read while the old screen is still attached: a detached element reports a
// scroll of 0.
export function steadyMemo(root) {
  const scrolls = scrollsOf(root);
  let focus = null;
  const a = document.activeElement;
  if (a && a !== root && root.contains(a)) {
    focus = { p: pathOf(a, root), tag: a.tagName };
    try { focus.s = a.selectionStart; focus.e = a.selectionEnd; } catch (e) { /* not a text box */ }
  }
  return { scrolls, focus, old: [...root.children] };
}

const SKIP = new Set(['INPUT', 'SELECT', 'TEXTAREA', 'OPTION', 'SCRIPT', 'STYLE']);
const FLASH_LIMIT = 60; // more than this many changes is a new screen, not an update

// Walks the old and new trees side by side; a leaf whose text differs, or a
// child that was not there before, is a change.
function diff(a, b, out, count) {
  if (SKIP.has(b.tagName)) return;
  // The title's ☆ row (shortcuts.js) is added just after this runs.
  if (a.classList.contains('sc-title-row')) a = a.firstElementChild || a;
  if (a.tagName !== b.tagName) { out.push(b); return; }
  const ac = a.children, bc = b.children;
  if (!bc.length) {
    count.leaves++;
    const t = b.textContent.trim();
    // A code still waiting for its name (the name's tooltip is the code).
    if (ac.length || (a.textContent.trim() !== t && a.title !== t)) out.push(b);
    return;
  }
  for (let i = 0; i < bc.length; i++) {
    if (out.length > FLASH_LIMIT) return;
    if (i < ac.length) diff(ac[i], bc[i], out, count);
    else out.push(bc[i]);
  }
}

export function steadyApply(memo, root) {
  if (!memo) return;
  placeScrolls(memo.scrolls, root);
  if (memo.focus?.p) {
    const el = atPath(root, memo.focus.p, memo.focus.tag);
    if (el && document.activeElement !== el) {
      el.focus({ preventScroll: true });
      try { if (memo.focus.s != null) el.setSelectionRange(memo.focus.s, memo.focus.e); } catch (e) { /* not a text box */ }
    }
  }
  const out = [], count = { leaves: 0 }, now = root.children;
  for (let i = 0; i < now.length && out.length <= FLASH_LIMIT; i++) {
    if (i < memo.old.length) diff(memo.old[i], now[i], out, count);
  }
  // Nothing changed: nothing moves. Most of it changed: it is a different
  // screen, and a flash everywhere would be the blink this is here to stop.
  if (!out.length || out.length > FLASH_LIMIT || out.length > count.leaves / 4) return;
  for (const el of out) {
    el.classList.add('ui-changed');
    el.addEventListener('animationend', () => el.classList.remove('ui-changed'), { once: true });
  }
}

// 439.11: a long list wider than its box had its sideways scrollbar at the
// box's foot, 400-4,000 px down the page, so its last columns could not be
// reached. A thin copy of that bar sits at the foot of the window while the
// box's own bar is out of view, and the two scroll together. One piece for
// every list; a touch screen swipes the list itself and gets no copy.
const dock = document.createElement('div');
dock.className = 'hscroll-dock';
dock.hidden = true;
dock.setAttribute('aria-hidden', 'true'); // the list scrolls by keys and wheel itself
const dockFill = dock.appendChild(document.createElement('div'));
document.body.appendChild(dock);
const finePointer = matchMedia('(any-pointer: fine)');
let dockFor = null, dockQueued = false;

// The box each table scrolls sideways in, found again only after the screen
// or the window changed, not on every scroll.
let dockBoxes = [], dockStale = true;
function dockScrollBoxes(root) {
  const out = new Set();
  for (const t of root.querySelectorAll('table')) {
    for (let el = t.parentElement; el && el !== root; el = el.parentElement) {
      if (/auto|scroll/.test(getComputedStyle(el).overflowX)) { out.add(el); break; }
    }
  }
  return [...out];
}

function dockPick() {
  const root = document.getElementById('view-root');
  if (!root || !finePointer.matches || root.closest('.hidden')) return null;
  if (dockStale) { dockBoxes = dockScrollBoxes(root); dockStale = false; }
  const pc = root.closest('.page-container');
  const foot = Math.min(innerHeight, pc ? pc.getBoundingClientRect().bottom : innerHeight);
  let pick = null;
  for (const el of dockBoxes) {
    if (!el.isConnected) continue;
    const r = el.getBoundingClientRect();
    // its own bar is in view, or too little of the box is on screen to matter
    if (!r.width || r.bottom <= foot || r.top > foot - 60) continue;
    if (el.scrollWidth <= el.clientWidth + 1) continue;
    pick = el; // document order: an inner box comes after the one holding it
  }
  return pick;
}

function dockPlace() {
  dockQueued = false;
  const el = dockPick();
  dockFor = el;
  dock._target = el; // Guide's columns suite reads which list the bar serves
  if (!el) { dock.hidden = true; return; }
  const r = el.getBoundingClientRect();
  const left = Math.max(0, r.left + el.clientLeft);
  dock.style.left = `${left}px`;
  dock.style.width = `${Math.max(0, Math.min(el.clientWidth, innerWidth - left))}px`;
  dockFill.style.width = `${el.scrollWidth}px`;
  dock.hidden = false;
  if (Math.abs(dock.scrollLeft - el.scrollLeft) > 1) dock.scrollLeft = el.scrollLeft;
}

function dockQueue() {
  if (dockQueued) return;
  dockQueued = true;
  requestAnimationFrame(dockPlace);
}

dock.addEventListener('scroll', () => {
  if (dockFor && Math.abs(dockFor.scrollLeft - dock.scrollLeft) > 1) dockFor.scrollLeft = dock.scrollLeft;
});
// Scroll events do not bubble; the capture phase sees the page's and each box's.
document.addEventListener('scroll', e => {
  if (e.target === dock) return;
  if (e.target === dockFor && Math.abs(dock.scrollLeft - dockFor.scrollLeft) > 1) dock.scrollLeft = dockFor.scrollLeft;
  dockQueue();
}, { capture: true, passive: true });
addEventListener('resize', () => { dockStale = true; dockQueue(); }, { passive: true });
finePointer.addEventListener?.('change', dockQueue);
const dockRoot = document.getElementById('view-root');
if (dockRoot) new MutationObserver(() => { dockStale = true; dockQueue(); }).observe(dockRoot, { childList: true, subtree: true });
dockQueue();

// ---------------------------------------------------------------------------
// 513.1-513.3: a refresh keeps the screen. As the page closes, what the screen
// on view holds is kept in this tab: the boxes typed and choices picked, the
// rows ticked, the search or report last run, a dialog opened from it, how far
// it is scrolled. The first draw of that same screen after the reload puts it
// back before it shows (app.js renderView waits on keepApply) and runs that
// search again, so the figures are fresh. Used once, and only by that screen:
// another screen, a closed dialog, a saved or finished document (its page goes
// back to the list), sign-out, a closed tab or Reset (screenKeepClear) leaves
// nothing for the next one. A table's lines are the screen's data and never
// go back, only the ticks beside them. A part that keeps its own work
// (data-keeps-work: the PO and the goods receipt, 446) or opts out
// (data-no-keep), a switch that saves itself, and the till are left alone.
const KEEP_SCREEN = 'erp_screen_keep';
const KEEP_CTL = 'input, select, textarea';
const KEEP_SKIP = /^(hidden|password|file|button|submit|reset|image)$/;
// A button that only shows something: pressed again after the reload.
const KEEP_RUN = /^(search|run|run report|apply|apply filters?|go|show|filter|load|find|fetch)$/i;
const KEEP_CLICK = 'button, a, [role="button"], [role="menuitem"], input[type="button"], input[type="submit"]';
const keepWho = () => `${localStorage.getItem('erp_tenant_id') || 'default'}:${localStorage.getItem('erp_username') || ''}`;
// app.js's globals (a classic script): the screen drawn, its count of writes
// (each one bumps it as it starts and ends), the reads still on their way.
// The screen as shortcuts.js's screenKey names it: a record list by its type,
// any other screen by its tab (currentDoctype outlives a record list).
const keepScreen = () => { try { return `${currentView}:${currentView === 'doctype-table' ? currentDoctype : (currentViewTab || '')}`; } catch (e) { return ''; } };
const keepWrites = () => { try { return apiWriteSeq; } catch (e) { return 0; } };
const keepReads = () => { try { return inflightGets.size; } catch (e) { return 0; } };
const keepHere = () => {
  const path = location.hash.split('?')[0];
  try { return `${decodeURIComponent(path)}|${keepScreen()}`; } catch (e) { return `${path}|${keepScreen()}`; }
};
// A screen that keeps its own work (446) keeps its New page; its list (the
// landing pane) is this one's, like any other list.
function keepOff(el) {
  if (el.closest('[data-no-keep], .sc-draft, #custom-dialog-extra, .switch, [role="switch"], [data-pane].hidden')) return true;
  const own = el.closest('[data-keeps-work]');
  if (!own) return false;
  const pane = el.closest('[data-pane]');
  return !own.dataset.landing || (pane && own.contains(pane) ? pane.dataset.pane !== own.dataset.landing : !own.classList.contains('txn-on-landing'));
}
const keepLabel = el => (el.getAttribute('aria-label') || el.title || el.textContent || el.value || '').replace(/\s+/g, ' ').trim().slice(0, 60);
const keepWait = ms => new Promise(r => setTimeout(r, ms));

let keepShown = '';     // the screen last drawn; a run or an opener belongs to it
let keepRun = null;     // the search or report last run on it
let keepOpener = null;  // the click that opened the dialog now open
let keepClicks = 0;
let keepPending = null; // a kept copy being put back: a second F5 meanwhile keeps it

function keepDialog() {
  const c = document.getElementById('custom-dialog-container');
  if (c && !c.classList.contains('hidden')) return c;
  const all = document.querySelectorAll('.modal-overlay.open, .modal-overlay.active, dialog[open]');
  return all.length ? all[all.length - 1] : null;
}
const keepDialogId = d => `${d.id || d.className}|${(d.querySelector('h1, h2, h3, .modal-title')?.textContent || '').replace(/\s+/g, ' ').trim().slice(0, 60)}`;

// A row is found again by its tick's label ("Select CC00001"), its own id, or
// the text of its first cells.
function keepRowKey(tr) {
  const box = tr.querySelector('td:first-child input[type="checkbox"][aria-label]');
  if (box) return `a=${box.getAttribute('aria-label')}`;
  for (const k of ['id', 'key', 'name', 'docId']) if (tr.dataset[k]) return `${k}=${tr.dataset[k]}`;
  return `t=${[...tr.cells].map(c => c.textContent.replace(/\s+/g, ' ').trim()).filter(Boolean).slice(0, 3).join('|').slice(0, 160)}`;
}

// Every box a person can set outside a table's lines, keyed so the same box
// is found in a fresh draw: its name, id, label or hint, and which of those.
function keepBoxes(host) {
  const out = new Map(), seen = new Map();
  if (!host) return out;
  for (const f of host.querySelectorAll(KEEP_CTL)) {
    if (KEEP_SKIP.test(f.type) || f.id === 'global-search' || f.closest('tbody, tfoot') || keepOff(f)) continue;
    const label = f.getAttribute('aria-label');
    const base = f.name ? `n:${f.name}${f.type === 'radio' ? `=${f.value}` : ''}` : f.id ? `i:${f.id}` : label ? `a:${label}` : f.placeholder ? `h:${f.placeholder}` : `p:${f.tagName}:${f.type}`;
    const n = (seen.get(base) || 0) + 1;
    seen.set(base, n);
    out.set(`${base}#${n}`, f);
  }
  return out;
}

function keepFields(host) {
  const out = [];
  for (const [k, f] of keepBoxes(host)) {
    if (f.disabled || f.readOnly) continue;
    if (f.type === 'checkbox' || f.type === 'radio') out.push({ k, c: f.checked });
    else if (f.multiple) out.push({ k, m: [...f.selectedOptions].map(o => o.value) });
    else out.push({ k, v: f.value });
    if (out.length >= 600) break;
  }
  return out;
}

function keepTicks(host) {
  return [...host.querySelectorAll('tbody tr > td:first-child input[type="checkbox"]:checked')]
    .filter(b => !keepOff(b)).slice(0, 500).map(b => keepRowKey(b.closest('tr')));
}

const keepFire = f => {
  f.dispatchEvent(new Event('input', { bubbles: true }));
  f.dispatchEvent(new Event('change', { bubbles: true }));
};

// Puts one box back the way a person would; false while it cannot be yet
// (disabled, or its choices still on their way).
function keepPut(f, s) {
  if (f.disabled) return false;
  if ('c' in s) {
    if (f.checked !== s.c && (s.c || f.type !== 'radio')) f.click();
    return true;
  }
  if ('m' in s) {
    const want = new Set(s.m);
    if ([...f.options].some(o => o.selected !== want.has(o.value))) {
      [...f.options].forEach(o => { o.selected = want.has(o.value); });
      keepFire(f);
    }
    return true;
  }
  if (f.value === s.v) return true;
  if (f.tagName === 'SELECT' && ![...f.options].some(o => o.value === s.v)) return false;
  f.value = s.v;
  keepFire(f);
  return true;
}

// Settles once the screen has stopped changing and its reads are in, or at
// the cap; true when it changed meanwhile.
function keepSettle(host, idle, cap) {
  return new Promise(resolve => {
    let changed = false, last = Date.now();
    const end = last + Math.max(0, cap);
    const mo = new MutationObserver(() => { changed = true; last = Date.now(); });
    if (host) mo.observe(host, { childList: true, subtree: true, characterData: true });
    const tick = () => {
      const now = Date.now();
      if (now >= end || (now - last >= idle && !keepReads())) { mo.disconnect(); resolve(changed); } else setTimeout(tick, 40);
    };
    setTimeout(tick, 40);
  });
}

// Box by box, again after each change settles (a choice can draw the next
// box); stops when a settled screen has no more of them.
async function keepFill(hostOf, list, live, cap) {
  const end = Date.now() + cap;
  let left = list;
  while (left.length && live()) {
    const boxes = keepBoxes(hostOf()), before = left.length;
    left = left.filter(s => { const f = boxes.get(s.k); return !(f && keepPut(f, s)); });
    if (!left.length || Date.now() >= end) break;
    const changed = await keepSettle(hostOf(), 200, end - Date.now());
    if (!changed && left.length === before) break;
  }
}

function keepDescribe(el, host) {
  const tr = el.closest('tbody tr');
  const scope = tr && host.contains(tr) ? tr : host;
  const label = keepLabel(el);
  const same = [...scope.querySelectorAll(KEEP_CLICK)].filter(b => keepLabel(b) === label);
  return { row: scope === tr ? keepRowKey(tr) : '', label, i: Math.max(0, same.indexOf(el)) };
}

function keepFind(host, d) {
  if (!host || !d) return null;
  let scope = host;
  if (d.row) {
    scope = [...host.querySelectorAll('tbody tr')].find(tr => keepRowKey(tr) === d.row);
    if (!scope) return null;
  }
  return [...scope.querySelectorAll(KEEP_CLICK)].filter(b => keepLabel(b) === d.label && !keepOff(b))[d.i] || null;
}

function keepPress(host, run) {
  if (run.btn) {
    const b = keepFind(host, run.btn);
    if (!b || b.disabled) return false;
    b.click();
    return true;
  }
  const f = keepBoxes(host).get(run.enter);
  if (!f || f.disabled || f.value !== run.value) return false;
  const key = type => new KeyboardEvent(type, { key: 'Enter', code: 'Enter', keyCode: 13, which: 13, bubbles: true, cancelable: true });
  f.dispatchEvent(key('keydown'));
  f.dispatchEvent(key('keyup'));
  return true;
}

// A Search or Run pressed, or Enter in a box that keeps its text: run again
// after a refresh. Never one that wrote anything.
function keepNoteRun(run) {
  const seq = keepWrites();
  keepRun = run;
  setTimeout(() => { if (keepRun === run && keepWrites() !== seq) keepRun = null; }, 2000);
}

document.addEventListener('click', e => {
  if (!e.isTrusted || keepDialog()) return;
  const root = document.getElementById('view-root');
  const el = e.target.closest?.(KEEP_CLICK);
  if (!root || !el || !root.contains(el) || root.getAttribute('aria-busy') || keepOff(el)) return;
  keepOpener = null; // a click on the screen itself: any dialog before it has closed
  const at = keepHere(), seq = keepWrites(), desc = keepDescribe(el, root);
  if (KEEP_RUN.test(keepLabel(el))) keepNoteRun({ at, btn: desc, fields: keepFields(root) });
  // A dialog that opens from this click, with nothing written on the way, is
  // opened again by it after a refresh.
  const mine = ++keepClicks;
  const look = () => {
    if (mine !== keepClicks || keepOpener || keepHere() !== at) return;
    const d = keepDialog();
    if (d && keepWrites() === seq) keepOpener = { at, click: desc, dialog: keepDialogId(d) };
  };
  for (const ms of [150, 600, 1500, 3000]) setTimeout(look, ms);
}, true);

document.addEventListener('keydown', e => {
  if (!e.isTrusted || e.key !== 'Enter' || e.isComposing || keepDialog()) return;
  const f = e.target, root = document.getElementById('view-root');
  if (!root || f.tagName !== 'INPUT' || !root.contains(f) || /^(checkbox|radio)$/.test(f.type) || !f.value) return;
  const key = [...keepBoxes(root)].find(([, b]) => b === f)?.[0];
  if (key) keepNoteRun({ at: keepHere(), enter: key, value: f.value, fields: keepFields(root) });
}, true);

addEventListener('pagehide', () => {
  try {
    if (keepPending) { sessionStorage.setItem(KEEP_SCREEN, JSON.stringify(keepPending)); return; }
    const app = document.getElementById('app-root'), root = document.getElementById('view-root');
    if (!localStorage.getItem('erp_token')) { sessionStorage.removeItem(KEEP_SCREEN); return; } // signed out
    // still starting (a second F5), or not drawn yet: a copy not yet put back stays for the next load
    if (!app || app.classList.contains('hidden') || !root || root.getAttribute('aria-busy') || root.querySelector(':scope > .view-loading')) return;
    const screen = keepScreen(), here = keepHere();
    if (/^pos:/.test(screen)) { sessionStorage.removeItem(KEEP_SCREEN); return; } // the till keeps its own
    const s = { who: keepWho(), hash: location.hash, screen, fields: keepFields(root), ticks: keepTicks(root), top: root.scrollTop, sc: scrollsOf(root) };
    const run = keepRun && keepRun.at === here ? keepRun : null;
    if (run && (run.btn || keepBoxes(root).get(run.enter)?.value === run.value)) s.run = { btn: run.btn, enter: run.enter, value: run.value, fields: run.fields };
    const d = keepDialog();
    if (d && keepOpener && keepOpener.at === here && keepOpener.dialog === keepDialogId(d)) {
      s.dialog = { click: keepOpener.click, id: keepOpener.dialog, fields: d.id === 'custom-dialog-container' ? [] : keepFields(d) };
    }
    sessionStorage.setItem(KEEP_SCREEN, JSON.stringify(s));
  } catch (e) { /* storage off or full: the refresh draws the screen fresh */ }
});
// Back to a page kept whole by the browser: nothing was redrawn, nothing to put back.
addEventListener('pageshow', e => { if (e.persisted) try { sessionStorage.removeItem(KEEP_SCREEN); } catch (_) { /* storage off */ } });

async function keepReopen(hostOf, d, live) {
  const end = Date.now() + 4000;
  let el = null;
  while (live() && !(el = keepFind(hostOf(), d.click)) && Date.now() < end) await keepSettle(hostOf(), 150, 500);
  if (!el || !live() || keepDialog()) return;
  el.click();
  let box = null;
  for (const by = Date.now() + 3000; live() && !(box = keepDialog()) && Date.now() < by;) await keepWait(60);
  if (!box) return;
  keepOpener = { at: keepHere(), click: d.click, dialog: keepDialogId(box) };
  if (keepDialogId(box) !== d.id || !d.fields?.length) return;
  await keepSettle(box, 150, 2000);
  await keepFill(() => box, d.fields, () => live() && keepDialog() === box, 2000);
  box.querySelectorAll('.sc-draft').forEach(n => n.remove()); // what it held is back: no draft to offer
}

// As backMemoApply: each frame for a few seconds, until the person scrolls or acts.
function keepScroll(hostOf, s, live) {
  const until = Date.now() + 2500;
  let theirs = false;
  for (const t of ['pointerdown', 'keydown', 'wheel', 'touchstart']) addEventListener(t, e => { if (e.isTrusted) theirs = true; }, { once: true, capture: true, passive: true });
  const step = () => {
    const root = hostOf();
    if (theirs || !live()) return;
    if (!root || !root.isConnected || root.id !== 'view-root') { if (Date.now() < until) requestAnimationFrame(step); return; }
    let done = true;
    for (const x of s.sc || []) {
      const el = atPath(root, x.p, x.tag);
      if (el) { el.scrollTop = x.top; el.scrollLeft = x.left; }
      if (!el || el.scrollTop < x.top - 2 || el.scrollLeft < x.left - 2) done = false;
    }
    if (s.top) { root.scrollTop = s.top; if (root.scrollTop < s.top - 2) done = false; }
    if (!done && Date.now() < until) requestAnimationFrame(step);
  };
  step();
}

// Called by app.js renderView after every draw, before the draw is shown.
// hostOf() is where the screen is now (drawn off screen, then #view-root);
// alive() is false once another draw has started. Returns null, or a promise
// that settles when the screen may show: its boxes back and its search run
// again. The ticks, the dialog and the scroll follow on screen; anything the
// person does meanwhile stops it.
export function keepApply(hash, hostOf, alive) {
  const here = keepHere();
  if (here !== keepShown) { keepShown = here; keepRun = null; keepOpener = null; }
  let s = null;
  try { s = JSON.parse(sessionStorage.getItem(KEEP_SCREEN) || 'null'); sessionStorage.removeItem(KEEP_SCREEN); } catch (e) { /* storage off */ }
  if (!s || s.who !== keepWho() || s.hash !== hash || s.screen !== keepScreen()) return null; // another screen: closed is closed
  keepPending = s;
  // A click or a key of the person's own ends it (a scroll ends only the
  // scroll, keepScroll); so does another draw, or another screen.
  let quit = false, ready;
  const stop = e => { if (e.isTrusted) quit = true; };
  const evs = ['pointerdown', 'keydown'];
  evs.forEach(t => addEventListener(t, stop, { capture: true, passive: true }));
  const screen = keepScreen();
  const live = () => !quit && alive() && keepScreen() === screen;
  const shown = new Promise(r => { ready = r; });
  (async () => {
    try {
      await keepSettle(hostOf(), 120, 4000); // the screen's own first reads
      if (s.run) {
        await keepFill(hostOf, s.run.fields || [], live, 2000);
        if (live() && keepPress(hostOf(), s.run)) {
          keepRun = { ...s.run, at: here };
          await keepSettle(hostOf(), 200, 8000);
        }
      }
      await keepFill(hostOf, s.fields || [], live, 2000);
      ready();
      let ticks = s.ticks || [];
      for (const end = Date.now() + 4000; ticks.length && live();) {
        const host = hostOf(), want = new Set(ticks);
        for (const tr of host.querySelectorAll('tbody tr')) {
          const k = keepRowKey(tr), b = want.has(k) && tr.querySelector('td:first-child input[type="checkbox"]');
          if (b && !b.disabled) { if (!b.checked) b.click(); want.delete(k); }
        }
        ticks = [...want];
        if (!ticks.length || Date.now() > end) break;
        await keepSettle(host, 150, 600);
      }
      if (s.dialog && live()) await keepReopen(hostOf, s.dialog, live);
      keepScroll(hostOf, s, live);
    } catch (e) {
      // a screen that changed shape since: what could go back has
    } finally {
      ready();
      keepPending = null;
      evs.forEach(t => removeEventListener(t, stop, { capture: true }));
    }
  })();
  return shown;
}

// Reset (app.js resetClientState) wipes it all.
export function screenKeepClear() {
  keepRun = null;
  keepOpener = null;
  keepPending = null;
  keepShown = '';
  try { sessionStorage.removeItem(KEEP_SCREEN); } catch (e) { /* storage off */ }
}
