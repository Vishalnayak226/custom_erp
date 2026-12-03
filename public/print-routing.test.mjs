// 310.2: a store-default printer this computer does not have is not used -
// chosenPrinter says "none chosen" and installedHere says no, so the print
// chooses this computer's own. minn's store default named the owner's
// "LD0801 Label Printer"; the store PC has "DP27 Label Printer (Copy 1)".
// Run: node --test public/print-routing.test.mjs
import test from 'node:test';
import assert from 'node:assert/strict';

const storeDefault = { code: 'PRI00001', name: 'Jewellery', os_printer_name: 'LD0801 Label Printer' };
const tray = { connected: true, printers: ['Microsoft Print to PDF', 'DP27 Label Printer (Copy 1)'], fails: false };

globalThis.localStorage = { getItem: () => 'DESKTOP-TEST', setItem: () => {} };
globalThis.window = {
  erpWorkingStore: { code: 'LOC-0001' },
  apiFetch: async () => ({ ok: true, json: async () => ({ printer: storeDefault }) }),
  PrintAgent: {
    isConnected: () => tray.connected,
    listOSPrinters: async () => { if (tray.fails) throw new Error('old tray'); return tray.printers; },
  },
};

const { chosenPrinter, installedHere, isLiveSite } = await import('./print-routing.js');

const reset = () => Object.assign(tray, { connected: true, printers: ['Microsoft Print to PDF', 'DP27 Label Printer (Copy 1)'], fails: false });

test('a store default this computer does not have is not chosen', async () => {
  reset();
  assert.equal(await installedHere(storeDefault), false);
  assert.equal(await chosenPrinter('Sticker'), null);
});

test('a printer this computer has is chosen, whatever the case of its name', async () => {
  reset();
  tray.printers = ['microsoft print to pdf', 'ld0801 label printer'];
  assert.equal(await installedHere(storeDefault), true);
  assert.deepEqual(await chosenPrinter('Sticker'), storeDefault);
});

test('no tray, no list or a failing list: the printer stands and the print says what is wrong', async () => {
  reset(); tray.connected = false;
  assert.equal(await installedHere(storeDefault), true);
  reset(); tray.printers = [];
  assert.equal(await installedHere(storeDefault), true);
  reset(); tray.fails = true;
  assert.equal(await installedHere(storeDefault), true);
});

test('a record with no Windows printer name is left to the Printer Not Mapped message', async () => {
  reset();
  assert.equal(await installedHere({ code: 'PRI00009', os_printer_name: '' }), true);
  assert.equal(await installedHere(null), true);
});

// 444.1 (user, 2026-12-03: "not to ask the test server installation"): the
// PrintBridge install is offered by itself only on a live client site.
test('the install is offered only on a live client site, never on a test copy', () => {
  const live = { env: 'production', external_side_effects: true, sandbox: false };
  assert.equal(isLiveSite('minn.wholeops.in', null), true, 'a client address');
  assert.equal(isLiveSite('app.wholeops.in', null), true);
  assert.equal(isLiveSite('erp.client-shop.com', live), true, 'a client on its own domain');
  assert.equal(isLiveSite('customerp-production-4b1e48da.up.railway.app',
    { env: 'production', external_side_effects: false, sandbox: false }), false, 'Railway: production with outside calls off');
  assert.equal(isLiveSite('localhost', { env: 'development', external_side_effects: false }), false, 'a local or Guide copy');
  assert.equal(isLiveSite('erp.client-shop.com', { env: 'SANDBOX', external_side_effects: false, sandbox: true }), false, 'a sandbox client');
  assert.equal(isLiveSite('127.0.0.1', null), false, 'no answer from the server');
  assert.equal(isLiveSite('wholeops.in.example.com', null), false, 'a lookalike address');
});
