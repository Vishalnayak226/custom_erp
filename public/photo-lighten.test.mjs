// 479.1: the rules photo-lighten.js uses to make a photo light before upload.
// The canvas work itself needs a browser; these are the decisions around it.
// Run: node --test public/photo-lighten.test.mjs
import test from 'node:test';
import assert from 'node:assert/strict';
import { photoKind, fitPixels, jpegName, pngInfo, useCopy, lightenPhoto, PHOTO_MAX_PIXELS, PNG_TO_JPEG_SHARE } from './photo-lighten.js';

test('only JPEG and PNG photos are worked on', () => {
  assert.equal(photoKind({ type: 'image/jpeg', name: 'a.JPG' }), 'jpeg');
  assert.equal(photoKind({ type: '', name: 'D00011-1.jpeg' }), 'jpeg');
  assert.equal(photoKind({ type: 'image/png', name: 'cut.png' }), 'png');
  assert.equal(photoKind({ type: 'image/webp', name: 'a.webp' }), '');
  assert.equal(photoKind({ type: 'image/gif', name: 'a.gif' }), '');
  assert.equal(photoKind({ type: 'application/pdf', name: 'spec.pdf' }), '');
});

test('the pixel size is kept up to 50 MP, then brought to 50 MP in shape', () => {
  assert.deepEqual(fitPixels(6000, 4000), { w: 6000, h: 4000 });
  const big = fitPixels(16320, 12240); // a 200 MP phone photo
  assert.ok(big.w * big.h <= PHOTO_MAX_PIXELS && big.w * big.h > PHOTO_MAX_PIXELS * 0.999);
  assert.ok(Math.abs(big.w / big.h - 16320 / 12240) < 0.001);
});

test('a PNG that became a JPEG is named .jpg; the ID before it stays', () => {
  assert.equal(jpegName('D00011_a.png'), 'D00011_a.jpg');
  assert.equal(jpegName('I00005'), 'I00005.jpg');
});

test('a PNG header says whether it can be see-through or moves', () => {
  const chunk = (type, data = []) => {
    const n = data.length;
    return [(n >>> 24) & 255, (n >>> 16) & 255, (n >>> 8) & 255, n & 255, ...[...type].map(c => c.charCodeAt(0)), ...data, 0, 0, 0, 0];
  };
  const png = (colourType, ...chunks) => new Uint8Array([137, 80, 78, 71, 13, 10, 26, 10,
    ...chunk('IHDR', [0, 0, 1, 0, 0, 0, 1, 0, 8, colourType, 0, 0, 0]), ...chunks.flat(), ...chunk('IDAT', [1, 2])]);
  assert.deepEqual(pngInfo(png(2)), { alpha: false, animated: false });
  assert.deepEqual(pngInfo(png(6)), { alpha: true, animated: false });
  assert.deepEqual(pngInfo(png(3, chunk('tRNS', [0]))), { alpha: true, animated: false });
  assert.deepEqual(pngInfo(png(6, chunk('acTL', [0, 0, 0, 2, 0, 0, 0, 0]))), { alpha: true, animated: true });
  assert.deepEqual(pngInfo(new Uint8Array([1, 2, 3])), { alpha: true, animated: true }); // unreadable: left as picked
});

test('the copy is used only when it is lighter, or had to be made to fit', () => {
  assert.equal(useCopy('jpeg', 50e6, 6e6, false), true);
  assert.equal(useCopy('jpeg', 3e6, 3.2e6, false), false); // already light: as picked
  assert.equal(useCopy('png', 10e6, 10e6 * PNG_TO_JPEG_SHARE, false), true); // a photo saved as PNG
  assert.equal(useCopy('png', 1e6, 0.6e6, false), false); // a drawing: stays PNG
  assert.equal(useCopy('png', 30e6, 20e6, true), true); // over the upload: must fit
  assert.equal(useCopy('jpeg', 5e6, 0, false), false);
});

test('without a browser the photo goes as picked', async () => {
  const file = { type: 'image/jpeg', name: 'a.jpg', size: 10 };
  assert.equal(await lightenPhoto(file), file);
});
