// One picture over the screen, to look at closely (458.1, user 2026-12-05:
// "I want the image to be open & zoom in"). It opens fitted to the window;
// the wheel, a pinch, + / - or a click zooms in, a drag moves the picture
// about, Fit (or 0) puts it back, Escape or the close button shuts it.
// The POS cart picture, Images and AI photos all open pictures here.

const V = new URL(import.meta.url).search;

// The picture is measured against the styled stage, so it loads after this.
const styled = document.querySelector('link[href*="image-viewer.css"]') ? Promise.resolve() : new Promise(done => {
  const link = document.createElement('link');
  link.rel = 'stylesheet';
  link.href = `/image-viewer.css${V}`;
  link.onload = link.onerror = () => done();
  document.head.appendChild(link);
});

const STEP = 1.5; // one press of + or -
const MOVE = 80; // px an arrow key moves the picture

// openImageViewer shows src and returns { setSrc, close }. setSrc swaps in a
// sharper copy (a thumbnail first, the full file once it arrives) and keeps
// the view where it is. onClose runs once, after the viewer has gone.
export function openImageViewer(src, { label = '', onClose } = {}) {
  const opener = document.activeElement;
  const box = document.createElement('div');
  box.className = 'imgv';
  box.setAttribute('role', 'dialog');
  box.setAttribute('aria-modal', 'true');
  box.setAttribute('aria-label', label || 'Picture');
  box.tabIndex = -1;
  box.innerHTML = `<div class="imgv-stage"><img class="imgv-img" alt="" draggable="false"></div>
    <div class="imgv-bar">
      <button type="button" class="imgv-btn" data-imgv="out" aria-label="Zoom out">−</button>
      <span class="imgv-pct" aria-live="polite"></span>
      <button type="button" class="imgv-btn" data-imgv="in" aria-label="Zoom in">+</button>
      <button type="button" class="imgv-btn" data-imgv="fit">Fit</button>
      <button type="button" class="imgv-btn" data-imgv="close" aria-label="Close">✕</button>
    </div>`;
  const stage = box.querySelector('.imgv-stage');
  const img = box.querySelector('.imgv-img');
  const pct = box.querySelector('.imgv-pct');
  img.alt = label;

  // The view: the picture's top-left corner at (x, y), drawn at scale s.
  let s = 1, x = 0, y = 0, fit = 1, natW = 0, natH = 0, open = true;
  const maxScale = () => Math.max(4, fit * 8);
  const draw = () => {
    img.style.transform = `translate(${x}px, ${y}px) scale(${s})`;
    pct.textContent = `${Math.round(s * 100)}%`;
    box.classList.toggle('imgv-zoomed', s > fit * 1.01);
  };
  // A picture smaller than the window sits in its middle; a bigger one
  // always covers it, so it can never be dragged out of sight.
  const clamp = () => {
    const w = stage.clientWidth, h = stage.clientHeight, pw = natW * s, ph = natH * s;
    x = pw <= w ? (w - pw) / 2 : Math.min(0, Math.max(w - pw, x));
    y = ph <= h ? (h - ph) / 2 : Math.min(0, Math.max(h - ph, y));
  };
  const toFit = () => {
    if (!natW || !natH) return;
    fit = Math.min(1, stage.clientWidth / natW, stage.clientHeight / natH);
    s = fit;
    clamp();
    draw();
  };
  // Zoom to scale next with the point (px, py) of the window staying put.
  const zoomAt = (next, px, py) => {
    if (!natW) return;
    next = Math.min(maxScale(), Math.max(fit, next));
    x = px - (px - x) * (next / s);
    y = py - (py - y) * (next / s);
    s = next;
    clamp();
    draw();
  };
  const middle = () => [stage.clientWidth / 2, stage.clientHeight / 2];
  const atPoint = e => { const r = stage.getBoundingClientRect(); return [e.clientX - r.left, e.clientY - r.top]; };

  img.addEventListener('load', () => {
    const wasFit = !natW || s <= fit * 1.01;
    const oldW = natW;
    natW = img.naturalWidth;
    natH = img.naturalHeight;
    if (wasFit) { toFit(); return; }
    // A sharper copy of the same picture: keep what was on screen.
    s *= oldW / natW;
    fit = Math.min(1, stage.clientWidth / natW, stage.clientHeight / natH);
    clamp();
    draw();
  });
  styled.then(() => { if (open && !img.getAttribute('src')) img.src = src; });

  // Pointers: one drags, two pinch; a press that hardly moved is a click.
  const pointers = new Map();
  let pinch = null, dragged = false, downAt = null;
  stage.addEventListener('pointerdown', e => {
    if (e.button !== 0 && e.pointerType === 'mouse') return;
    stage.setPointerCapture(e.pointerId);
    pointers.set(e.pointerId, [e.clientX, e.clientY]);
    if (pointers.size === 1) { dragged = false; downAt = [e.clientX, e.clientY]; }
    if (pointers.size === 2) {
      const [a, b] = [...pointers.values()];
      pinch = { d: Math.hypot(a[0] - b[0], a[1] - b[1]), s };
      dragged = true;
    }
  });
  stage.addEventListener('pointermove', e => {
    const last = pointers.get(e.pointerId);
    if (!last) return;
    pointers.set(e.pointerId, [e.clientX, e.clientY]);
    if (pinch && pointers.size === 2) {
      const [a, b] = [...pointers.values()];
      const r = stage.getBoundingClientRect();
      zoomAt(pinch.s * Math.hypot(a[0] - b[0], a[1] - b[1]) / (pinch.d || 1), (a[0] + b[0]) / 2 - r.left, (a[1] + b[1]) / 2 - r.top);
      return;
    }
    if (downAt && Math.hypot(e.clientX - downAt[0], e.clientY - downAt[1]) > 4) dragged = true;
    if (!dragged) return;
    x += e.clientX - last[0];
    y += e.clientY - last[1];
    clamp();
    draw();
  });
  const lift = e => {
    if (!pointers.delete(e.pointerId)) return;
    if (pointers.size < 2) pinch = null;
    if (pointers.size || dragged || e.type === 'pointercancel') return;
    // A click on the picture zooms in there, or back to Fit; a click on the
    // dark space around a fitted picture closes the viewer.
    // (The stage holds the pointer, so the picture is found by where it is.)
    const [px, py] = atPoint(e);
    const onPicture = px >= x && px <= x + natW * s && py >= y && py <= y + natH * s;
    const zoomed = s > fit * 1.01;
    if (!onPicture && !zoomed) { close(); return; }
    if (zoomed) toFit(); else zoomAt(Math.max(fit * 2.5, Math.min(1, maxScale())), px, py);
  };
  stage.addEventListener('pointerup', lift);
  stage.addEventListener('pointercancel', lift);
  stage.addEventListener('wheel', e => {
    e.preventDefault();
    const [px, py] = atPoint(e);
    zoomAt(s * Math.exp(-e.deltaY * (e.deltaMode === 1 ? 0.05 : 0.0015)), px, py);
  }, { passive: false });

  box.querySelector('.imgv-bar').addEventListener('click', e => {
    const act = e.target.closest('[data-imgv]')?.dataset.imgv;
    if (act === 'close') close();
    else if (act === 'fit') toFit();
    else if (act === 'in') zoomAt(s * STEP, ...middle());
    else if (act === 'out') zoomAt(s / STEP, ...middle());
  });

  const onKey = e => {
    // A modal: the screen's own shortcuts wait until it closes.
    e.stopPropagation();
    if (e.key === 'Escape') { e.preventDefault(); close(); return; }
    if (e.target.closest?.('.imgv-bar') && (e.key === 'Enter' || e.key === ' ')) return;
    const keys = {
      '+': () => zoomAt(s * STEP, ...middle()), '=': () => zoomAt(s * STEP, ...middle()),
      '-': () => zoomAt(s / STEP, ...middle()), '0': toFit,
      ArrowLeft: () => { x += MOVE; }, ArrowRight: () => { x -= MOVE; },
      ArrowUp: () => { y += MOVE; }, ArrowDown: () => { y -= MOVE; },
    };
    const run = keys[e.key];
    if (!run) {
      // Tab stays inside the viewer while it is open.
      if (e.key === 'Tab') {
        const btns = [...box.querySelectorAll('.imgv-btn')];
        const i = btns.indexOf(document.activeElement);
        e.preventDefault();
        btns[(i + (e.shiftKey ? -1 : 1) + btns.length) % btns.length].focus();
      }
      return;
    }
    e.preventDefault();
    run();
    clamp();
    draw();
  };
  const onResize = () => {
    if (!natW) return;
    const wasFit = s <= fit * 1.01;
    fit = Math.min(1, stage.clientWidth / natW, stage.clientHeight / natH);
    if (wasFit) toFit(); else { clamp(); draw(); }
  };

  function close() {
    if (!open) return;
    open = false;
    document.removeEventListener('keydown', onKey, true);
    window.removeEventListener('resize', onResize);
    box.remove();
    onClose?.(); // before focus goes back, so the opener knows the viewer has gone
    if (opener && opener.isConnected && typeof opener.focus === 'function') opener.focus();
  }

  document.addEventListener('keydown', onKey, true);
  window.addEventListener('resize', onResize);
  document.body.appendChild(box);
  box.focus();
  return { setSrc: url => { if (open && url && url !== img.src) styled.then(() => { if (open) img.src = url; }); }, close };
}
