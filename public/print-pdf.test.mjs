// 505.2: an ESC-POS receipt raster prints from the head's left edge, so a
// printer whose head is wider than its roll (minn's Y468BT: 4-inch head,
// 80 mm roll centred) cut the bill's left side. The printer's Shift right
// moves the raster right with blank dots; a negative one drops dots from the
// left. The 80 mm bill at 203 dpi is 639 dots; its printable 72 mm is 568.
// Run: node --test public/print-pdf.test.mjs
import test from 'node:test';
import assert from 'node:assert/strict';
import { escposArea, tsplLabels } from './print-pdf.js';

test('no shift keeps the middle of the page from the head edge', () => {
  assert.deepEqual(escposArea(639, 80, 203), { left: 35, printable: 568, pad: 0 });
  assert.deepEqual(escposArea(639, 80, 203, ''), { left: 35, printable: 568, pad: 0 });
});

test('Shift right pads whole bytes of blank dots before the page', () => {
  const a = escposArea(639, 80, 203, 18);
  assert.equal(a.pad, 144); // 18 mm = 143.9 dots, a whole byte
  assert.equal(a.pad % 8, 0);
  assert.deepEqual([a.left, a.printable], [35, 568]);
  // what minn's Y468BT gets: 144 + 568 = 712 dots, inside its 4-inch head
  assert.ok(a.pad + a.printable <= 864);
});

test('a negative shift drops dots from the left, never past the page', () => {
  const a = escposArea(639, 80, 203, -3);
  assert.equal(a.pad, 0);
  assert.equal(a.left, 35 + 24);
  assert.equal(a.printable, 568 - 24);
  assert.ok(a.left + a.printable <= 639);
});

test('a shift is held to 20 mm either way, as on the printer preset', () => {
  assert.equal(escposArea(639, 80, 203, 45).pad, escposArea(639, 80, 203, 20).pad);
  assert.equal(escposArea(639, 80, 203, -45).printable, escposArea(639, 80, 203, -20).printable);
});

test('a 58 mm roll keeps its own width under a shift', () => {
  const a = escposArea(463, 58, 203, 5);
  assert.equal(a.printable, 392);
  assert.equal(a.pad, 40);
});

// 509.2: the bill on a 4x6 label. The 4-inch roll page at 203 dpi is 812
// dots; a 4-inch paper prints edge to edge, and nothing passes the label.
test('a 4-inch paper prints its whole width, in whole bytes', () => {
  const a = escposArea(812, 101.6, 203);
  assert.deepEqual(a, { left: 2, printable: 808, pad: 0 });
  assert.equal(a.printable % 8, 0);
});

test('a shift right on a 4-inch paper trims the right margin, not past the head', () => {
  const a = escposArea(812, 101.6, 203, 6);
  assert.equal(a.pad, 48);
  assert.equal(a.left, 2);
  assert.ok(a.pad + a.printable <= 832);
  // a label printer: nothing past the label's own dots
  const b = escposArea(812, 101.6, 203, 6, 808);
  assert.ok(b.pad + b.printable <= 808);
});

// page is RGBA, white, with black rows where ink() says.
const page = (w, h, ink) => {
  const px = new Uint8ClampedArray(w * h * 4).fill(255);
  for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) if (ink(x, y)) px.set([0, 0, 0, 255], (y * w + x) * 4);
  return px;
};
const ascii = (bytes) => Array.from(bytes, c => (c >= 32 && c < 127) || c === 10 || c === 13 ? String.fromCharCode(c) : '.').join('');

test('a TSPL bill goes as labels: SIZE, GAP, one BITMAP and PRINT per label', () => {
  // 25.4 dpi: 1 dot a mm. A 16 x 25 mm page on 16 x 10 mm labels, 2 bytes a row.
  const w = 16, h = 25;
  const out = tsplLabels(page(w, h, (x, y) => y === 0 || y === 12 || y === 24), w, h, { labelMM: 16, labelHeightMM: 10, gapMM: 3, dpi: 25.4 });
  const t = ascii(out);
  assert.match(t, /^SIZE 16 mm,10 mm\r\nGAP 3 mm,0 mm\r\nDIRECTION 1\r\n/);
  assert.equal((t.match(/PRINT 1,1/g) || []).length, 3);
  assert.equal((t.match(/BITMAP 0,0,2,10,0,/g) || []).length, 2);
  assert.match(t, /BITMAP 0,0,2,5,0,/);
});

test('TSPL bits go out inverted (a 0 bit prints) and a blank last label is skipped', () => {
  const w = 16, h = 20;
  const out = tsplLabels(page(w, h, (x, y) => y === 0 && x < 8), w, h, { labelMM: 16, labelHeightMM: 10, dpi: 25.4 });
  const t = ascii(out);
  assert.equal((t.match(/PRINT 1,1/g) || []).length, 1);
  const head = 'BITMAP 0,0,2,10,0,';
  const data = out.subarray(t.indexOf(head) + head.length);
  assert.deepEqual([data[0], data[1]], [0x00, 0xff]); // row 0: eight black dots, eight white
  assert.deepEqual([data[2], data[3]], [0xff, 0xff]); // row 1: white
});

test('Shift right / down place the TSPL bitmap on the label', () => {
  const w = 16, h = 10;
  const t = ascii(tsplLabels(page(w, h, () => true), w, h, { labelMM: 24, labelHeightMM: 20, dpi: 25.4, shiftMM: 8, downMM: 3 }));
  assert.match(t, /BITMAP 8,3,2,10,0,/);
});
