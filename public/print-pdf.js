// Stage 98.2 (user, 2026-10-19: "I want a pdf download and print as well").
//
// A print's pages as a PDF file, made in the browser from the very pages the
// print preview draws (decision D1): each page is drawn to a canvas through an
// SVG foreignObject, kept as a JPEG, and the JPEGs are put one per page into a
// small PDF written here - no library. The PDF is a picture of the page, so it
// always looks exactly like the print; its text cannot be selected.
//
// Loaded on demand by trade-docs.js; kept out of the cold core.

const VERSION_QUERY = new URL(import.meta.url).search;
const DPI = 150;
const CSS_PX_PER_MM = 96 / 25.4;

let cssText = null;
async function tradeCSS() {
  if (cssText !== null) return cssText;
  try {
    const res = await fetch('/trade-docs.css' + VERSION_QUERY);
    cssText = res.ok ? await res.text() : '';
  } catch (_) {
    cssText = '';
  }
  return cssText;
}

// An SVG drawn as an image loads nothing from the network, so every picture
// that is not already a data: URL (a logo by address) is inlined first.
async function inlineImages(root) {
  await Promise.all([...root.querySelectorAll('img')].map(async img => {
    const src = img.getAttribute('src') || '';
    if (!src || src.startsWith('data:')) return;
    try {
      const res = await (window.apiFetch ? window.apiFetch(src) : fetch(src));
      if (!res || !res.ok) { img.remove(); return; }
      const blob = await res.blob();
      img.setAttribute('src', await new Promise((resolve, reject) => {
        const r = new FileReader();
        r.onload = () => resolve(r.result);
        r.onerror = reject;
        r.readAsDataURL(blob);
      }));
    } catch (_) {
      img.remove();
    }
  }));
}

async function pageToJPEG(page, widthMM, heightMM, css) {
  const { canvas, w, h } = await pageToCanvas(page, widthMM, heightMM, css, DPI);
  // toDataURL throws on a browser that treats the drawing as cross-origin
  // (older Safari); the caller says so and offers the print dialog instead.
  const b64 = canvas.toDataURL('image/jpeg', 0.88).split(',')[1];
  const bin = atob(b64);
  const bytes = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
  return { bytes, w, h };
}

// escposArea (505.2) is where a page's raster sits across an ESC-POS head:
// `printable` dots of the page from `left` (the paper less 4 mm a side, a
// whole number of bytes, taken from the middle), after `pad` blank dots.
// shiftMM is the printer's Shift right, at most 20 mm either way as on its
// preset. A raster prints from the head's left edge, so a 4-inch head with an
// 80 mm roll centred on it (minn's Y468BT) needs about 18 mm or the bill's
// left side falls off the paper. A negative shift drops dots from the left.
// 509.2: a 4-inch paper (a 4x6 label) prints edge to edge, and nothing goes
// past the widest head - maxDots, else 4.1 inches - so a shift right trims the
// page's right margin instead.
export function escposArea(pageDots, paperMM, dpi, shiftMM = 0, maxDots = 0) {
  const dotsPerMM = dpi / 25.4;
  const widest = maxDots || Math.floor(4.1 * dpi / 8) * 8;
  const head = paperMM >= 100 ? widest : Math.floor(Math.max(paperMM - 8, 20) * dotsPerMM / 8) * 8;
  let printable = Math.min(Math.floor(pageDots / 8) * 8, head);
  let left = Math.max(0, Math.floor((pageDots - printable) / 2));
  const mm = Math.max(-20, Math.min(20, Number(shiftMM) || 0));
  const shift = Math.round(mm * dotsPerMM / 8) * 8;
  if (shift < 0) {
    const cut = Math.min(-shift, printable - 8);
    left += cut;
    printable -= cut;
  }
  const pad = Math.max(0, Math.min(shift, widest - 8));
  return { left, printable: Math.min(printable, widest - pad), pad };
}

// tsplLabels (509.2) is a drawn page as TSPL for a label printer, the way a
// sticker goes (sticker-engine.js buildTSPL): cut into label-height pieces,
// each a BITMAP on its own label, so a bill on 4x6 labels starts on a new
// label and a long one runs onto the next. px is the page's RGBA at the
// printer's dots (w x h). The Printer's Shift right / Shift down move the
// picture; a trailing label with nothing on it is not printed. TSPL prints a
// 0 bit, so the bits go out inverted.
export function tsplLabels(px, w, h, { labelMM = 101.6, labelHeightMM = 152.4, gapMM = 3, dpi = 203, shiftMM = 0, downMM = 0, density = '', speed = '' } = {}) {
  const dotsPerMM = dpi / 25.4;
  const { left, printable, pad } = escposArea(w, labelMM, dpi, shiftMM, Math.floor(labelMM * dotsPerMM / 8) * 8);
  const down = Math.round(Math.max(0, Math.min(20, Number(downMM) || 0)) * dotsPerMM);
  const per = Math.max(8, Math.floor(labelHeightMM * dotsPerMM) - down);
  const rowBytes = printable / 8;
  const mmText = (v) => String(Math.round(v * 10) / 10);
  const enc = new TextEncoder();
  const parts = [];
  const text = (s) => parts.push(enc.encode(s));
  text(`SIZE ${mmText(labelMM)} mm,${mmText(labelHeightMM)} mm\r\nGAP ${mmText(gapMM)} mm,0 mm\r\nDIRECTION 1\r\nREFERENCE 0,0\r\n`);
  if (density !== '' && density != null && !isNaN(Number(density))) text(`DENSITY ${Math.max(0, Math.min(15, Math.round(Number(density))))}\r\n`);
  if (speed !== '' && speed != null && !isNaN(Number(speed))) text(`SPEED ${Number(speed)}\r\n`);
  for (let y0 = 0; y0 < h; y0 += per) {
    const rows = Math.min(per, h - y0);
    const bits = new Uint8Array(rowBytes * rows).fill(0xff);
    let inked = false;
    for (let y = 0; y < rows; y++) {
      for (let x = 0; x < printable; x++) {
        const i = ((y0 + y) * w + left + x) * 4;
        if (px[i] * 0.299 + px[i + 1] * 0.587 + px[i + 2] * 0.114 < 160) {
          bits[y * rowBytes + (x >> 3)] &= ~(0x80 >> (x & 7));
          inked = true;
        }
      }
    }
    if (!inked && y0 > 0) continue;
    text(`CLS\r\nBITMAP ${pad},${down},${rowBytes},${rows},0,`);
    parts.push(bits);
    text('\r\nPRINT 1,1\r\n');
  }
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let o = 0;
  for (const p of parts) { out.set(p, o); o += p.length; }
  return out;
}

// pageToTSPL (509.2) is a page as tsplLabels for the printer, base64.
export async function pageToTSPL(page, widthMM, heightMM, opts = {}) {
  const css = await tradeCSS();
  if (document.fonts?.ready) await document.fonts.ready;
  const dpi = opts.dpi || 203;
  const { canvas, w, h } = await pageToCanvas(page, widthMM, heightMM, css, dpi);
  const bytes = tsplLabels(canvas.getContext('2d').getImageData(0, 0, w, h).data, w, h, { ...opts, dpi });
  let bin = '';
  for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode.apply(null, bytes.subarray(i, i + 0x8000));
  return btoa(bin);
}

// pageToESCPOS (Stage 106.3) is a page as ESC-POS raster commands for a
// receipt printer: drawn at the printer's own dots, cut to its printable width
// (paper less 4 mm a side, a whole number of bytes), turned black-and-white,
// sent as GS v 0 bands, then fed and cut. Returned as base64. shiftMM is the
// printer's Shift right (505.2).
export async function pageToESCPOS(page, widthMM, heightMM, { paperMM = 80, dpi = 203, shiftMM = 0 } = {}) {
  const css = await tradeCSS();
  if (document.fonts?.ready) await document.fonts.ready;
  const { canvas, w, h } = await pageToCanvas(page, widthMM, heightMM, css, dpi);
  const { left, printable, pad } = escposArea(w, paperMM, dpi, shiftMM);
  const px = canvas.getContext('2d').getImageData(left, 0, printable, h).data;
  const padBytes = pad / 8;
  const rowBytes = padBytes + printable / 8;
  const out = [0x1b, 0x40];
  const BAND = 128;
  for (let y0 = 0; y0 < h; y0 += BAND) {
    const rows = Math.min(BAND, h - y0);
    out.push(0x1d, 0x76, 0x30, 0, rowBytes & 0xff, rowBytes >> 8, rows & 0xff, rows >> 8);
    for (let y = y0; y < y0 + rows; y++) {
      for (let bx = 0; bx < padBytes; bx++) out.push(0);
      for (let bx = 0; bx < rowBytes - padBytes; bx++) {
        let byte = 0;
        for (let bit = 0; bit < 8; bit++) {
          const i = (y * printable + bx * 8 + bit) * 4;
          if (px[i] * 0.299 + px[i + 1] * 0.587 + px[i + 2] * 0.114 < 160) byte |= 0x80 >> bit;
        }
        out.push(byte);
      }
    }
  }
  out.push(0x1b, 0x64, 4, 0x1d, 0x56, 0x42, 0);
  let bin = '';
  for (let i = 0; i < out.length; i += 0x8000) bin += String.fromCharCode.apply(null, out.slice(i, i + 0x8000));
  return btoa(bin);
}

// svgStyle puts stylesheet text into an SVG image as a <style> element. The SVG is XML,
// so `<` and `&` must be escaped: a "<style>" inside a CSS comment once made every
// image undecodable and every silent print failed (221.1). Every page drawn through
// an SVG image takes its CSS through here (release gate G8 checks for raw copies).
export function svgStyle(css) {
  return `<style>${String(css).replace(/&/g, '&amp;').replace(/</g, '&lt;')}</style>`;
}

// pageToCanvas draws a rendered page onto a white canvas at `dpi`.
async function pageToCanvas(page, widthMM, heightMM, css, dpi) {
  const clone = page.cloneNode(true);
  clone.style.transform = '';
  await inlineImages(clone);
  const scale = dpi / 96;
  const w = Math.round(widthMM * CSS_PX_PER_MM * scale);
  const h = Math.round(heightMM * CSS_PX_PER_MM * scale);
  const xhtml = new XMLSerializer().serializeToString(clone);
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}"><foreignObject x="0" y="0" width="${w}" height="${h}">` +
    `<div xmlns="http://www.w3.org/1999/xhtml" style="transform:scale(${scale});transform-origin:0 0;width:${widthMM}mm;height:${heightMM}mm;">` +
    `${svgStyle(css)}${xhtml}</div></foreignObject></svg>`;
  const img = new Image();
  img.src = 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg);
  await img.decode();
  const canvas = document.createElement('canvas');
  canvas.width = w;
  canvas.height = h;
  const g = canvas.getContext('2d');
  g.fillStyle = '#fff';
  g.fillRect(0, 0, w, h);
  g.drawImage(img, 0, 0, w, h);
  return { canvas, w, h };
}

// pageContent (506.1) draws a page's picture over the whole page, moved by
// the printer's Shift right / Shift down (mm, at most 20 either way, as on its
// preset). A PDF's y runs up, so down is a negative move; what moves off the
// page is cut, as on paper.
export function pageContent(widthMM, heightMM, { shiftMM = 0, downMM = 0 } = {}) {
  const pt = (mm) => (mm * 72 / 25.4).toFixed(2);
  const lim = (v) => Math.max(-20, Math.min(20, Number(v) || 0));
  return `q ${pt(widthMM)} 0 0 ${pt(heightMM)} ${pt(lim(shiftMM))} ${pt(-lim(downMM))} cm /Im Do Q`;
}

// buildPDF writes one JPEG per page at the page's size in points.
function buildPDF(images, widthMM, heightMM, place = {}) {
  const enc = new TextEncoder();
  const chunks = [];
  const offsets = [];
  let length = 0;
  const push = (part) => { const b = typeof part === 'string' ? enc.encode(part) : part; chunks.push(b); length += b.length; };
  const obj = (n, body) => { offsets[n] = length; push(`${n} 0 obj\n`); body(); push('\nendobj\n'); };
  const wPt = (widthMM * 72 / 25.4).toFixed(2);
  const hPt = (heightMM * 72 / 25.4).toFixed(2);
  const n = images.length;
  push('%PDF-1.4\n%\xE2\xE3\xCF\xD3\n');
  obj(1, () => push('<< /Type /Catalog /Pages 2 0 R >>'));
  const kids = images.map((_, i) => `${3 + i * 3} 0 R`).join(' ');
  obj(2, () => push(`<< /Type /Pages /Kids [${kids}] /Count ${n} >>`));
  images.forEach((im, i) => {
    const pageN = 3 + i * 3, imgN = pageN + 1, contentN = pageN + 2;
    obj(pageN, () => push(`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 ${wPt} ${hPt}] /Resources << /XObject << /Im${i} ${imgN} 0 R >> >> /Contents ${contentN} 0 R >>`));
    obj(imgN, () => {
      push(`<< /Type /XObject /Subtype /Image /Width ${im.w} /Height ${im.h} /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length ${im.bytes.length} >>\nstream\n`);
      push(im.bytes);
      push('\nendstream');
    });
    const content = pageContent(widthMM, heightMM, place).replace('/Im ', `/Im${i} `);
    obj(contentN, () => push(`<< /Length ${content.length} >>\nstream\n${content}\nendstream`));
  });
  const total = 3 + n * 3;
  const xref = length;
  push(`xref\n0 ${total}\n0000000000 65535 f \n`);
  for (let i = 1; i < total; i++) push(String(offsets[i]).padStart(10, '0') + ' 00000 n \n');
  push(`trailer\n<< /Size ${total} /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`);
  return new Blob(chunks, { type: 'application/pdf' });
}

// pagesToPDF turns rendered print pages (trade-docs.js renderPages) into a
// PDF Blob, page size in mm. place (506.1): { shiftMM, downMM }, the
// printer's alignment, for a silent print only - a downloaded PDF is not moved.
export async function pagesToPDF(pages, widthMM, heightMM, place = {}) {
  const css = await tradeCSS();
  if (document.fonts?.ready) await document.fonts.ready;
  const images = [];
  for (const p of pages) images.push(await pageToJPEG(p, widthMM, heightMM, css));
  return buildPDF(images, widthMM, heightMM, place);
}

// canvasesToPDF (Stage 127.2) is already-drawn pages - sticker labels at the
// printer's own dots - as a PDF Blob, one page per canvas, page size in mm.
// Quality 1: the bars of a barcode must not blur.
export function canvasesToPDF(canvases, widthMM, heightMM) {
  const images = canvases.map(canvas => {
    const bin = atob(canvas.toDataURL('image/jpeg', 1).split(',')[1]);
    const bytes = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
    return { bytes, w: canvas.width, h: canvas.height };
  });
  return buildPDF(images, widthMM, heightMM);
}

export function blobToBase64(blob) {
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(String(r.result).split(',')[1] || '');
    r.onerror = reject;
    r.readAsDataURL(blob);
  });
}

export function downloadBlob(blob, name) {
  const a = document.createElement('a');
  a.href = URL.createObjectURL(blob);
  a.download = name;
  document.body.appendChild(a);
  a.click();
  setTimeout(() => { URL.revokeObjectURL(a.href); a.remove(); }, 1000);
}
