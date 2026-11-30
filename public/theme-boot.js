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
})();
