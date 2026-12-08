// 454.1: the Upload lines file (view-pickers.js parseLineCSV), as a sheet
// saves it. Excel quotes a cell holding a comma, so "₹1,299.00" is one price
// and "1,000" one quantity; before, the comma split them and the row was
// refused as "Price or MRP not a number", or a quantity read short.
// Run: node --test public/line-upload.test.mjs
import test from 'node:test';
import assert from 'node:assert/strict';

globalThis.window = globalThis;
globalThis.adoptCss = () => {};
globalThis.document = { addEventListener() {}, querySelector() { return null; }, getElementById() { return null; } };
const { parseLineCSV } = await import('./view-pickers.js');

test('a plain file still reads', () => {
  assert.deepEqual(parseLineCSV('Barcode,Qty\r\n8901,2\r\n8902,1\r\n'), [
    { code: '8901', qty: 2 }, { code: '8902', qty: 1 },
  ]);
});

test('quoted prices with thousands commas stay one cell', () => {
  const csv = 'Design Number,Combination,Qty,Purchase Price,MRP\r\n'
    + 'D00011,I00011,"1,000","₹1,299.00","₹2,49,999.50"\r\n'
    + 'D00012,I00012,3,,"4,500"\r\n';
  assert.deepEqual(parseLineCSV(csv, true, true), [
    { design: 'D00011', code: 'I00011', qty: 1000, rate: '1299.00', mrp: '249999.50' },
    { design: 'D00012', code: 'I00012', qty: 3, rate: '', mrp: '4500' },
  ]);
});

test('a quote inside a quoted cell, semicolons and tabs', () => {
  assert.deepEqual(parseLineCSV('"A ""B"" 1";2\nC\t5'), [
    { code: 'A "B" 1', qty: 2 }, { code: 'C', qty: 5 },
  ]);
});

test('a header with a quoted quantity heading is still dropped', () => {
  assert.deepEqual(parseLineCSV('"Barcode","Qty"\n"8901","1,200"'), [{ code: '8901', qty: 1200 }]);
});
