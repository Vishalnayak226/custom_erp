// 310.2: a store-default printer this computer does not have is not used -
// chosenPrinter says "none chosen" and installedHere says no, so the print
// chooses this computer's own. minn's store default named the owner's
// "LD0801 Label Printer"; the store PC has "DP27 Label Printer (Copy 1)".
// Run: node --test public/print-routing.test.mjs
import test from 'node:test';
import assert from 'node:assert/strict';

const storeDefault = { code: 'PRI00001', name: 'Jewellery', os_printer_name: 'LD0801 Label Printer' };
const tray = { connected: true, printers: ['Microsoft Print to PDF', 'DP27 Label Printer (Copy 1)'], fails: false, refuse: {}, sent: [] };
const api = { printer: storeDefault, calls: [] };

const stored = { 'erp-print-computer': 'DESKTOP-TEST' };
globalThis.localStorage = { getItem: (k) => (k.startsWith('erp_print_queue:') ? stored[k] || null : 'DESKTOP-TEST'), setItem: (k, v) => { stored[k] = v; } };
globalThis.window = {
  erpWorkingStore: { code: 'LOC-0001' },
  apiFetch: async (url, init) => { api.calls.push({ url, init }); return { ok: true, json: async () => ({ printer: api.printer }) }; },
  showToast: () => {},
  PrintAgent: {
    isConnected: () => tray.connected,
    listOSPrinters: async () => { if (tray.fails) throw new Error('old tray'); return tray.printers; },
    getDefaultPrinter: async () => 'DP27 Label Printer',
    // refuse[queue] = [errors, one per try]; a queue with none left prints.
    printItems: async (queue) => { tray.sent.push(queue); const e = (tray.refuse[queue] || []).shift(); if (e) throw new Error(e); },
  },
};

const { chosenPrinter, installedHere, queuesFor, printOn, choosePrinter } = await import('./print-routing.js');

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

// 453.2: Windows names one USB printer "X" and "X (Copy 1)" (another port).
// minn's DP27 lost "(Copy 1)" on 2026-12-04 and every print was pinned on the
// other queue; any queue of the printer is that printer.
const dp27 = { code: 'PRI00001', os_printer_name: 'DP27 Label Printer (Copy 1)', printer_language: 'PDF' };
const both = () => Object.assign(tray, { connected: true, fails: false, refuse: {}, sent: [], printers: ['DP27 Label Printer', 'Microsoft Print to PDF', 'DP27 Label Printer (Copy 1)'] });
const forget = () => Object.keys(stored).filter(k => k.startsWith('erp_print_queue:')).forEach(k => delete stored[k]);

test('another queue of the same printer counts as installed', async () => {
  reset(); tray.printers = ['Microsoft Print to PDF', 'DP27 Label Printer'];
  assert.equal(await installedHere(dp27), true);
  tray.printers = ['Microsoft Print to PDF', 'DP27 Label Printer (Copy 2)'];
  assert.equal(await installedHere({ os_printer_name: 'DP27 Label Printer' }), true);
  tray.printers = ['Microsoft Print to PDF', 'DP270 Label Printer'];
  assert.equal(await installedHere(dp27), false);
});

test("a printer's queues: the record's own first, then the one that last printed here", async () => {
  both(); forget();
  assert.deepEqual(await queuesFor(dp27), ['DP27 Label Printer (Copy 1)', 'DP27 Label Printer']);
  stored['erp_print_queue:dp27 label printer'] = 'DP27 Label Printer';
  assert.deepEqual(await queuesFor(dp27), ['DP27 Label Printer', 'DP27 Label Printer (Copy 1)']);
  forget(); tray.printers = ['Microsoft Print to PDF'];
  assert.deepEqual(await queuesFor(dp27), ['DP27 Label Printer (Copy 1)'], 'none listed: the record name, and the print says what is wrong');
});

test('a refused page is tried again, then the next queue prints and is remembered', async () => {
  both(); forget(); api.calls = []; api.printer = dp27;
  tray.refuse['DP27 Label Printer (Copy 1)'] = ['print: item 0: print: page 2: print: StretchDIBits failed: The segment is already unlocked.',
    'print: item 0: print: page 1: print: StretchDIBits failed: The segment is already unlocked.'];
  const logged = [];
  const q = await printOn(dp27, [{}], 1, { kind: 'Sticker', location: 'S00002', log: (queue, detail) => logged.push({ queue, detail }) });
  assert.equal(q, 'DP27 Label Printer');
  assert.deepEqual(tray.sent, ['DP27 Label Printer (Copy 1)', 'DP27 Label Printer (Copy 1)', 'DP27 Label Printer']);
  assert.equal(logged.length, 2);
  assert.match(logged[0].detail, /computer DESKTOP-TEST · queues here: DP27 Label Printer \| Microsoft Print to PDF \| DP27 Label Printer \(Copy 1\)/);
  assert.equal(stored['erp_print_queue:dp27 label printer'], 'DP27 Label Printer');
  await new Promise(r => setTimeout(r, 0));
  const post = api.calls.find(c => c.init && c.init.method === 'POST');
  assert.ok(post, 'saved as this computer\'s Sticker printer');
  assert.deepEqual(JSON.parse(post.init.body), { computer: 'DESKTOP-TEST', location: 'S00002', print_kind: 'Sticker', os_printer_name: 'DP27 Label Printer', printer_language: 'PDF' });
  api.printer = storeDefault;
});

test('a queue that is gone or off passes the job on at once; a printer picked for one print is not saved for the kind', async () => {
  both(); forget(); api.calls = []; api.printer = storeDefault;
  tray.refuse['DP27 Label Printer (Copy 1)'] = ['The printer "DP27 Label Printer (Copy 1)" is off or unplugged.'];
  assert.equal(await printOn(dp27, [{}], 1, { kind: 'Sticker' }), 'DP27 Label Printer');
  assert.deepEqual(tray.sent, ['DP27 Label Printer (Copy 1)', 'DP27 Label Printer']);
  await new Promise(r => setTimeout(r, 0));
  assert.equal(api.calls.some(c => c.init && c.init.method === 'POST'), false);
});

test('a job the printer refused is not tried on another queue', async () => {
  both(); forget();
  tray.refuse['DP27 Label Printer (Copy 1)'] = ['Unsupported print format: XPS'];
  await assert.rejects(printOn(dp27, [{}], 1), /Unsupported print format/);
  assert.deepEqual(tray.sent, ['DP27 Label Printer (Copy 1)']);
});

test('every queue failing says what to check, and keeps the printer\'s words', async () => {
  both(); forget();
  tray.refuse['DP27 Label Printer (Copy 1)'] = ['The printer "DP27 Label Printer (Copy 1)" is off or unplugged.'];
  tray.refuse['DP27 Label Printer'] = ['Cannot find printer with name "DP27 Label Printer"'];
  const err = await printOn(dp27, [{}], 1).catch(e => e);
  assert.equal(err.plain, true);
  assert.match(err.message, /^DP27 Label Printer did not take the job\. Check it is switched on/);
  assert.match(err.detail, /Cannot find printer/);
});

test('two queues of one label printer are one choice: picked without asking', async () => {
  both(); forget(); api.calls = []; api.printer = dp27;
  const p = await choosePrinter('Sticker', 'S00002');
  assert.deepEqual(p, dp27);
  const post = JSON.parse(api.calls.find(c => c.init && c.init.method === 'POST').init.body);
  assert.equal(post.os_printer_name, 'DP27 Label Printer');
  api.printer = storeDefault;
});
