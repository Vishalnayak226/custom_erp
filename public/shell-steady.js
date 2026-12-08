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
