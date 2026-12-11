// Stage 28.2/47.8: apply the saved theme before first paint to avoid a
// light-mode flash. 'system' (or unset) lets the CSS media query follow the
// OS; 'light'/'dark' force a choice. app.js reconciles this with the
// server-stored per-user preference once /api/v1/me loads.
(function () {
  // 353.1: iPhone/iPad Safari zooms in when a box under 16px text takes focus,
  // and boxes here are 12-14px. maximum-scale=1 stops that zoom; Safari still
  // lets the user pinch-zoom. Not on Android: it would block pinch-zoom there,
  // and Chrome does not zoom on focus.
  try {
    var ua = navigator.userAgent || '';
    if (/iP(hone|ad|od)/.test(ua) || (/Macintosh/.test(ua) && navigator.maxTouchPoints > 1)) {
      var vp = document.querySelector('meta[name="viewport"]');
      if (vp && !/maximum-scale/.test(vp.content)) vp.content += ', maximum-scale=1';
    }
  } catch (e) {}
  try {
    var root = document.documentElement;
    root.setAttribute('data-theme', localStorage.getItem('erp-theme') || 'system');
    // 234.2: a stored sign-in paints the app's frame (header bar, menu column,
    // logo) while app.js downloads, not a blank page. styles.css shows it only
    // until app.js shows the app or the sign-in page; a sign-in that has since
    // expired shows it briefly, then the sign-in page.
    if (localStorage.getItem('erp_token')) {
      root.setAttribute('data-boot', localStorage.getItem('erp_nav_hidden') === '1' ? 'app nav-hidden' : 'app');
    }
    // Stage 141.3: the last brand this browser saw (shell-identity.js keeps
    // it): no Wholeops logo in a client's logo slot, room for the sign-in
    // page's Wholeops strip, and its accent colour, from the first paint.
    var b = JSON.parse(localStorage.getItem('erp_brand') || 'null');
    if (b && b.enabled && b.logo_version) root.setAttribute('data-brand', 'client');
    var css = localStorage.getItem('erp_brand_css');
    if (css) {
      // 49.4.3: a constructed sheet, not a <style> element, so a strict
      // style-src allows it; app.js adoptCss finds it again by erpId.
      var s = new CSSStyleSheet();
      s.erpId = 'brand-accent-css';
      s.replaceSync(css);
      document.adoptedStyleSheets = Array.from(document.adoptedStyleSheets).concat(s);
    }
  } catch (e) {}
  // 488.1: F5 shows the screen as it was from the first frame. As the page
  // closed, shell-steady.js kept a copy (152.3) with the stylesheets it was
  // drawn with. Those load here, before anything paints (render-blocking where
  // the browser can), and the copy, the menu's shape and the top bar go back
  // the moment the page's markup is read, not once app.js has run - so the
  // page area never shows blank or half-styled. app.js (paintLastShell) takes
  // it from there and drops it all if a release came in between.
  try {
    var snap = JSON.parse(sessionStorage.getItem('erp_shell') || 'null');
    if (!snap || !snap.who || snap.who !== localStorage.getItem('erp_username') || !localStorage.getItem('erp_token') || snap.hash !== location.hash) return;
    if (snap.title) document.title = snap.title;
    var blocks = 'blocking' in HTMLLinkElement.prototype, waits = [];
    (snap.css || []).forEach(function (c) {
      var href = c && c.href;
      if (!/^\/[\w\/.-]+\.css(\?[\w=&.%-]*)?$/.test(href || '') || document.querySelector('link[href="' + href + '"]')) return;
      var l = document.createElement('link');
      l.rel = 'stylesheet';
      l.href = href;
      if (c.id && /^[\w-]+$/.test(c.id) && !document.getElementById(c.id)) l.id = c.id; // its script finds it by this
      l.setAttribute('data-boot-css', '');
      if (blocks) l.setAttribute('blocking', 'render');
      waits.push(new Promise(function (done) {
        var end = function () { l.setAttribute('data-boot-css', '1'); done(); }; // 1: loadViewStyles need not wait
        l.addEventListener('load', end);
        l.addEventListener('error', end);
      }));
      document.head.appendChild(l);
    });
    (snap.sheets || []).forEach(function (x) {
      var s = new CSSStyleSheet();
      s.erpId = x.id; // adoptCss finds it by this and replaces it
      s.erpBoot = true;
      s.replaceSync(x.css);
      document.adoptedStyleSheets = Array.from(document.adoptedStyleSheets).concat(s);
    });
    var at = function (root, p, tag) {
      var n = root;
      for (var i = 0; i < p.length && n; i++) n = n.children[p[i]];
      return n && n.tagName === tag ? n : null;
    };
    var paint = function () {
      var root = document.getElementById('view-root');
      if (!root) return false;
      var lis = document.querySelectorAll('.sidebar-menu > li');
      if (snap.li && lis.length === snap.li.length) for (var i = 0; i < lis.length; i++) lis[i].className = snap.li[i];
      var act = snap.act && document.getElementById(snap.act);
      if (act) act.classList.add('active');
      var store = document.getElementById('store-switch');
      if (snap.store && store) { store.innerHTML = snap.store; store.classList.remove('hidden'); }
      var ver = document.getElementById('app-version-line');
      if (snap.ver && ver) { ver.textContent = snap.ver; ver.classList.remove('hidden'); }
      var search = document.getElementById('global-search');
      if (snap.ph && search) search.placeholder = snap.ph;
      ['sidebar-avatar', 'sidebar-username', 'sidebar-role'].forEach(function (id, k) {
        var el = document.getElementById(id);
        if (el && snap.user && snap.user[k] != null) el.innerHTML = snap.user[k];
      });
      if (snap.view) {
        root.classList.add('view-steady');
        root.innerHTML = snap.view;
        root.setAttribute('data-boot-snap', '');
        [].forEach.call(root.querySelectorAll('[data-snap-style]'), function (el) {
          el.style.cssText = el.getAttribute('data-snap-style');
          el.removeAttribute('data-snap-style');
        });
        // A browser that cannot hold the first frame for the stylesheets
        // keeps the copy out of sight until they are in.
        if (!blocks && waits.length) root.style.visibility = 'hidden';
        Promise.all(waits).then(function () {
          root.style.visibility = '';
          (snap.sc || []).forEach(function (s) {
            var el = at(root, s.p, s.tag);
            if (el) { el.scrollTop = s.top; el.scrollLeft = s.left; }
          });
        });
      }
      // A waiting heal's strip and the client's name in the top bar arrive a
      // moment after load: inert copies stand in until the real ones are
      // added (or 6 s), so nothing below or beside them moves.
      var brand = document.querySelector('.app-header .header-brand'), hosts = [];
      (snap.extras || []).forEach(function (x) {
        var t = document.createElement('template');
        t.innerHTML = x.html;
        var el = t.content.firstElementChild, before = x.id === 'heal-strip' ? root.nextSibling : x.id === 'header-company' && brand ? brand.nextSibling : undefined; // 497.2: the strip sits below the page
        if (!el || before === undefined || document.getElementById(x.id)) return;
        el.removeAttribute('id');
        el.setAttribute('data-boot-copy', x.id);
        el.inert = true;
        (x.id === 'heal-strip' ? root : brand).parentNode.insertBefore(el, before);
        hosts.push(el.parentNode);
      });
      if (hosts.length) {
        var drop = function (all) {
          var left = 0;
          [].forEach.call(document.querySelectorAll('[data-boot-copy]'), function (c) {
            if (all || document.getElementById(c.getAttribute('data-boot-copy'))) c.remove(); else left++;
          });
          if (!left) swap.disconnect();
        };
        var swap = new MutationObserver(function () { drop(false); });
        hosts.forEach(function (h) { swap.observe(h, { childList: true }); });
        setTimeout(function () { drop(true); }, 6000);
      }
      // styles.css shows the whole frame, not only the logo (234.2).
      document.documentElement.setAttribute('data-boot', (document.documentElement.getAttribute('data-boot') || '') + ' snap');
      return true;
    };
    // The parser has read #view-root (the top bar and the menu come before
    // it): mutation callbacks run at the end of that task, before any paint.
    if (!paint()) {
      var watch = new MutationObserver(function () { if (paint()) watch.disconnect(); });
      watch.observe(document.documentElement, { childList: true, subtree: true });
      document.addEventListener('DOMContentLoaded', function () { watch.disconnect(); });
    }
  } catch (e) {}
})();
