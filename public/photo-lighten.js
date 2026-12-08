// photo-lighten.js - ask 479 (479.1): a photo is made as light as it can be
// before it is uploaded, and still looks the same zoomed in. The owner's
// staff pick 19-50 MB camera photos; thousands go to the image drive (R2).
// The work is done here, on the staff member's own PC or phone, because the
// server has one vCPU and 454 MB; engines/pim_photo_lighten.go does the same
// for a photo that reaches the server as it was taken.
//
//   - Same pixel size, turned the right way up, a JPEG at quality 0.9 without
//     the camera's hidden extras (location, previews, second pictures).
//   - A PNG with no see-through part becomes a JPEG when that is 40% of its
//     size or less: it is a photo. A drawing, a logo or a cut-out goes as
//     picked, and the server re-makes it losslessly.
//   - Nothing is refused for its size. Above 50 MP a photo is brought to
//     50 MP (more than any sales channel takes); a copy still over the 10 MB
//     upload steps quality down to 0.85 and 0.8, then pixels.
//   - The copy is used only when it is smaller, or when it had to be made to
//     fit. GIF, WebP, a moving PNG and anything the browser cannot read go as
//     picked.

export const PHOTO_QUALITY = 0.9; // engines/pim_photo_lighten.go photoJPEGQuality
export const PHOTO_MAX_PIXELS = 50_000_000; // engines/upload_policy.go uploadImageMaxPixels
export const PHOTO_MAX_BYTES = (10 << 20) - (64 << 10); // the 10 MB upload, less its form
export const PNG_TO_JPEG_SHARE = 0.4; // engines/pim_photo_lighten.go photoPNGToJPEGShare
const STEP_QUALITIES = [0.85, 0.8];
const PIXEL_STEPS = 4;

// photoKind is 'jpeg', 'png' or '' (anything else goes as picked).
export function photoKind(file) {
  const t = String(file.type || '').toLowerCase();
  const n = String(file.name || '').toLowerCase();
  if (t === 'image/jpeg' || (!t && /\.jpe?g$/.test(n))) return 'jpeg';
  if (t === 'image/png' || (!t && /\.png$/.test(n))) return 'png';
  return '';
}

// fitPixels is the size a w x h photo is kept at: as it is, or brought to
// maxPixels with the same shape.
export function fitPixels(w, h, maxPixels = PHOTO_MAX_PIXELS) {
  if (w * h <= maxPixels) return { w, h };
  const s = Math.sqrt(maxPixels / (w * h));
  return { w: Math.max(1, Math.floor(w * s)), h: Math.max(1, Math.floor(h * s)) };
}

// jpegName is a photo's name ending in .jpg, for a PNG that became a JPEG.
export function jpegName(name) {
  const n = String(name || 'photo');
  return /\.[^./\\]+$/.test(n) ? n.replace(/\.[^./\\]+$/, '.jpg') : n + '.jpg';
}

// pngInfo reads a PNG's first bytes: whether it can hold see-through pixels
// and whether it moves (APNG, whose frames a JPEG would lose).
export function pngInfo(b) {
  const sig = [137, 80, 78, 71, 13, 10, 26, 10];
  if (!b || b.length < 33 || sig.some((v, i) => b[i] !== v)) return { alpha: true, animated: true };
  let alpha = b[25] === 4 || b[25] === 6; // grey or colour with an alpha channel
  let animated = false;
  for (let i = 8; i + 8 <= b.length;) {
    const n = ((b[i] << 24) | (b[i + 1] << 16) | (b[i + 2] << 8) | b[i + 3]) >>> 0;
    const t = String.fromCharCode(b[i + 4], b[i + 5], b[i + 6], b[i + 7]);
    if (t === 'tRNS') alpha = true;
    if (t === 'acTL') animated = true;
    if (t === 'IDAT' || t === 'IEND') break;
    i += 12 + n;
  }
  return { alpha, animated };
}

// useCopy decides between the photo as picked and the browser's JPEG copy.
export function useCopy(kind, size, copySize, forced) {
  if (!copySize) return false;
  if (forced) return true;
  if (kind === 'png') return copySize <= PNG_TO_JPEG_SHARE * size;
  return copySize < size;
}

// lightenPhoto returns the photo to upload: the light copy, or file itself.
export async function lightenPhoto(file) {
  try {
    return (await lighten(file)) || file;
  } catch {
    return file;
  }
}

function toBlob(canvas, type, quality) {
  return new Promise(resolve => canvas.toBlob(b => resolve(b && b.type === type ? b : null), type, quality));
}

// draw puts bmp on a w x h canvas. A canvas past what the browser can hold
// (an iPhone stops near 16 MP) draws nothing, so an opaque one is checked at
// its far corner; null then.
function draw(bmp, w, h, alpha) {
  const canvas = document.createElement('canvas');
  canvas.width = w;
  canvas.height = h;
  const ctx = canvas.getContext('2d', { alpha });
  if (!ctx) return null;
  if (!alpha) {
    ctx.fillStyle = '#fff';
    ctx.fillRect(0, 0, w, h);
  }
  ctx.imageSmoothingQuality = 'high';
  ctx.drawImage(bmp, 0, 0, w, h);
  try {
    if (!alpha && ctx.getImageData(w - 1, h - 1, 1, 1).data[3] !== 255) return null;
  } catch {
    return null;
  }
  return canvas;
}

function release(canvas) {
  if (canvas) canvas.width = canvas.height = 0;
}

// seeThrough reports whether any pixel is not fully solid, read a band of
// about 4 MB at a time.
function seeThrough(canvas) {
  const ctx = canvas.getContext('2d');
  const w = canvas.width, h = canvas.height;
  const rows = Math.max(1, Math.floor((4 << 20) / (w * 4)));
  for (let y = 0; y < h; y += rows) {
    const d = ctx.getImageData(0, y, w, Math.min(rows, h - y)).data;
    for (let i = 3; i < d.length; i += 4) if (d[i] !== 255) return true;
  }
  return false;
}

async function lighten(file) {
  const kind = photoKind(file);
  if (!kind || typeof createImageBitmap !== 'function' || typeof document === 'undefined') return null;
  let mayAlpha = false;
  if (kind === 'png') {
    const info = pngInfo(new Uint8Array(await file.slice(0, 1 << 16).arrayBuffer()));
    if (info.animated) return null;
    mayAlpha = info.alpha;
  }
  const bmp = await createImageBitmap(file, { imageOrientation: 'from-image' });
  let canvas = null;
  try {
    let { w, h } = fitPixels(bmp.width, bmp.height);
    let forced = w !== bmp.width || h !== bmp.height || file.size > PHOTO_MAX_BYTES;
    canvas = draw(bmp, w, h, mayAlpha);
    for (let i = 0; !canvas && i < PIXEL_STEPS; i++) {
      if (!forced) return null; // fits as picked; the server makes it light
      ({ w, h } = fitPixels(w, h, (w * h) / 2));
      canvas = draw(bmp, w, h, mayAlpha);
    }
    if (!canvas) return null;

    if (mayAlpha && seeThrough(canvas)) {
      if (!forced) return null; // a cut-out goes as picked; the server re-makes it losslessly
      let copy = await toBlob(canvas, 'image/png');
      for (let i = 0; copy && copy.size > PHOTO_MAX_BYTES && i < PIXEL_STEPS; i++) {
        ({ w, h } = fitPixels(w, h, w * h * (PHOTO_MAX_BYTES / copy.size) * 0.9));
        release(canvas);
        canvas = draw(bmp, w, h, true);
        copy = canvas ? await toBlob(canvas, 'image/png') : null;
      }
      return copy ? new File([copy], file.name, { type: 'image/png', lastModified: file.lastModified }) : null;
    }

    let quality = PHOTO_QUALITY;
    let copy = await toBlob(canvas, 'image/jpeg', quality);
    for (const q of STEP_QUALITIES) {
      if (!copy || copy.size <= PHOTO_MAX_BYTES) break;
      quality = q;
      copy = await toBlob(canvas, 'image/jpeg', quality);
      forced = true;
    }
    for (let i = 0; copy && copy.size > PHOTO_MAX_BYTES && i < PIXEL_STEPS; i++) {
      ({ w, h } = fitPixels(w, h, w * h * (PHOTO_MAX_BYTES / copy.size) * 0.9));
      release(canvas);
      canvas = draw(bmp, w, h, false);
      copy = canvas ? await toBlob(canvas, 'image/jpeg', quality) : null;
    }
    if (!copy || !useCopy(kind, file.size, copy.size, forced)) return null;
    const name = kind === 'png' ? jpegName(file.name) : file.name;
    return new File([copy], name, { type: 'image/jpeg', lastModified: file.lastModified });
  } finally {
    release(canvas);
    bmp.close();
  }
}
