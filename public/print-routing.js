// Stage 98.4 (user, 2026-10-19): "It will call diff printer for barcode and
// other a4 or a5 or pos bill style ... automatically if all connected. ERP
// will be installed in 100 stores. All printer will be different ... It should
// ask one time which printer for what txn once then nver ask. But user can
// change it. & I am ok if it happen automatically with out asking user."
//
// Each computer keeps its own printer for each kind of print, on the server
// (decision D3; engines/printer_choice.go). The computer is known by the name
// PrintBridge reports, so a browser reset does not lose its choices. The first
// print of a kind with no printer picks one by itself when the choice is
// clear - A4 / A5 documents the computer's default printer, bills the one
// receipt printer, stickers and labels the one label printer - and asks once
// only when two could fit (decision D4). Change is always one click away.
//
// Loaded on demand by agentTryPrint (app.js) and the print dialog; kept out of
// the cold core.

const COMPUTER_KEY = 'erp_print_computer';

// Print transaction -> kind of print (engines.PrintKinds).
const KIND_OF = {
  PurchaseOrder: 'Purchase Order', VendorPO: 'Purchase Order',
  GRN: 'Goods Receipt', GRNVendorCopy: 'Goods Receipt',
  TransferOut: 'Transfer', TransferIn: 'Transfer',
  SalesInvoice: 'Sales Invoice', POSTaxInvoice: 'Sales Invoice', OMSBill: 'Sales Invoice', // Stage 88.3.2
  PickList: 'Pick List', // Stage 88.2.3
  DebitNote: 'Returns and Notes', VendorCreditNote: 'Returns and Notes', PurchaseReturn: 'Returns and Notes',
  CreditNote: 'Returns and Notes', SalesReturn: 'Returns and Notes',
  // print agent job types
  Receipt: 'Receipt', Sticker: 'Sticker', 'Shipping Label': 'Shipping Label', Invoice: 'Sales Invoice',
  'Purchase Order': 'Purchase Order', Document: 'Shipping Label'
};
// Stage 127.3: a transaction printed through the generic format is an Other
// Document; a value that already is a kind stays as it is.
const KINDS = new Set([...Object.values(KIND_OF), 'Other Documents']);
export const printKindFor = (txnOrJob) => KIND_OF[txnOrJob] || (KINDS.has(txnOrJob) ? txnOrJob : 'Other Documents');

const RECEIPT_RE = /(pos|thermal|receipt|\btm-?[a-z]?\d|\brp-?\d|xp-?\d|80\s?mm|58\s?mm|retsol|xprinter)/i;
const LABEL_RE = /(zebra|\bzd\d|\bgk4|\bgx4|\btsc|\btte|\btlp|godex|argox|label|barcode|datamax|honeywell|snbc)/i;
const VIRTUAL_RE = /(pdf|xps|onenote|fax|send to|microsoft print)/i;
// 132.24: thermal brands LABEL_RE leaves out - some also make receipt
// printers, so they are not label printers for stickers - are never picked
// by themselves for a document (an A4 GRN went to a TSPL label printer).
const THERMAL_RE = /(tvs|gprinter|\bgp-|tspl|zpl|\by\d{3})/i;

let computerName = null;
// printComputer is this computer's name: PrintBridge's, else one remembered in
// this browser (an old tray that cannot tell its name).
export async function printComputer() {
  if (computerName) return computerName;
  let name = '';
  // 203.5: a name this browser already uses wins, so the printers chosen
  // under it stay chosen when PrintBridge (0.3.0 on) starts telling its own.
  try { name = localStorage.getItem(COMPUTER_KEY) || ''; } catch (_) { /* storage blocked */ }
  // Stage 127.2: only a connected tray is asked, so a computer whose tray is
  // down still knows its name (and its printers) without waiting on it.
  if (!name && window.PrintAgent?.isConnected?.()) {
    try { name = String(await window.PrintAgent.hostname() || '').trim(); } catch (_) { /* old tray */ }
  }
  if (!name) name = 'PC-' + Math.random().toString(36).slice(2, 8).toUpperCase();
  try { localStorage.setItem(COMPUTER_KEY, name); } catch (_) { /* storage blocked */ }
  computerName = name;
  return name;
}

const storeCode = (location) => location || (window.erpWorkingStore || {}).code || '';

// chosenPrinter is where a kind would print now on this computer (its own
// choice, else the store's default), or null. 310.2: null too when that
// printer is not installed on this computer, so the caller chooses this
// computer's own (minn's store default named the owner's "LD0801 Label
// Printer"; the store PC has "DP27 Label Printer (Copy 1)").
export async function chosenPrinter(kind, location) {
  const qs = new URLSearchParams({ computer: await printComputer(), kind, location: storeCode(location) });
  const res = await window.apiFetch(`/api/v1/print/agent/assignments?${qs}`);
  if (!res || !res.ok) return null;
  const printer = (await res.json()).printer || null;
  return printer && await installedHere(printer) ? printer : null;
}

// 453.2: Windows names a USB printer "X" and, plugged into another port,
// "X (Copy 1)", "X (Copy 2)": one printer, several queues, and the one that
// answers moves with the cable. minn's DP27 printed on "(Copy 1)" until
// 2026-12-04; then that queue went, the page took the printer for missing,
// pinned "DP27 Label Printer" and 122 of 148 jobs failed there. Any queue of
// the family is that printer on this computer.
const COPY_RE = /\s*\(copy \d+\)\s*$/i;
export const queueFamily = (name) => String(name || '').trim().replace(COPY_RE, '').toLowerCase();
const QUEUE_KEY = 'erp_print_queue:'; // + family: the queue that last printed here

// reuse: a run of labels reads the tray's list once, not once per label.
let trayList = [], trayAt = 0;
async function trayPrinters(reuse = false) {
  if (!window.PrintAgent?.isConnected?.()) return null;
  if (reuse && Date.now() - trayAt < 5000) return trayList;
  try { trayList = ((await window.PrintAgent.listOSPrinters()) || []).map(n => String(n).trim()); } catch (_) { return null; }
  trayAt = Date.now();
  return trayList;
}

// installedHere (310.2) is false only when PrintBridge lists this computer's
// printers and none of them is the record's Windows printer or another queue
// of it (453.2; Windows matches names without case). No tray, no list or no
// name: true, and the print itself says what is wrong.
export async function installedHere(printer) {
  const name = String((printer && printer.os_printer_name) || '').trim();
  if (!name) return true;
  const list = await trayPrinters();
  return !list || !list.length || list.some(n => queueFamily(n) === queueFamily(name));
}

// queuesFor (453.2) is the order a printer's queues are tried on this
// computer: the one that last printed here, the record's own, then the rest.
// Just the record's name when the tray cannot list its printers.
export async function queuesFor(printer, reuse = false) {
  const name = String((printer && printer.os_printer_name) || '').trim();
  const list = name ? await trayPrinters(reuse) : null;
  const family = (list || []).filter(n => queueFamily(n) === queueFamily(name));
  if (!family.length) return name ? [name] : [];
  let last = '';
  try { last = localStorage.getItem(QUEUE_KEY + queueFamily(name)) || ''; } catch (_) { /* storage blocked */ }
  const rank = (n) => (n === last ? 0 : n.toLowerCase() === name.toLowerCase() ? 1 : 2);
  return family.sort((a, b) => rank(a) - rank(b));
}

// The queue failed, not the job: gone, off, or its driver refused a page.
// "StretchDIBits failed" carries a stale Windows error text after it, so the
// call's name is matched, never that text (453.3).
const GONE_RE = /(off or unplugged|cannot find printer|no printer named|invalid printer name|openprinter)/i;
const DRAW_RE = /(stretchdibits failed|startdoc failed|startpage failed|endpage failed|enddoc failed|did not take the page)/i;
export const queueFailed = (msg) => GONE_RE.test(msg) || DRAW_RE.test(msg);

// printOn (453.2, 453.3) sends items to a Printer record's printer through
// whichever of its queues takes them, for every PrintBridge print: a refused
// page is tried once more on the same queue after a moment, a queue that is
// gone or keeps refusing passes the job to the next. The queue that printed is
// remembered on this computer, and saved as its printer for the kind when it is
// not the record's own. log(queue, detail) is told each failed try, with this
// computer's queues, so the next failure can be read on the server. Returns the
// queue; throws the printer's own error when the job itself was refused, or
// one that says what to check when every queue failed.
export async function printOn(printer, items, copies, { kind = '', location = '', log = null, reuse = false } = {}) {
  const own = String((printer && printer.os_printer_name) || '').trim();
  const queues = await queuesFor(printer, reuse);
  // 484.1: the agent's own release too, so the server shows which PrintBridge refused.
  const agent = () => { const v = window.PrintAgent?.updateStatus?.()?.current; return v ? ` · PrintBridge ${v}` : ''; };
  const where = async () => ` · computer ${await printComputer()} · queues here: ${trayList.join(' | ') || 'not listed'}${agent()}`;
  let lastMsg = '';
  for (const q of queues) {
    for (let again = 0; again < 2; again++) {
      try {
        await window.PrintAgent.printItems(q, items, copies);
        try { localStorage.setItem(QUEUE_KEY + queueFamily(own), q); } catch (_) { /* storage blocked */ }
        if (kind && q.toLowerCase() !== own.toLowerCase()) rememberQueue(kind, location, own, q, printer.printer_language).catch(() => {});
        return q;
      } catch (err) {
        lastMsg = (err && err.message) || String(err);
        if (log) await log(q, lastMsg + await where());
        if (!queueFailed(lastMsg)) throw err;
        if (again || !DRAW_RE.test(lastMsg)) break;
        await new Promise(r => setTimeout(r, 1500));
      }
    }
  }
  const e = new Error(`${own.replace(COPY_RE, '') || 'The printer'} did not take the job. Check it is switched on, has labels or paper, and its cable is in, then Retry.`);
  e.plain = true;
  e.detail = lastMsg;
  throw e;
}

// rememberQueue saves the queue that printed as this computer's printer for
// the kind, only when the kind already goes to that printer here (a printer
// picked for one print does not become the kind's).
async function rememberQueue(kind, location, own, queue, language) {
  const computer = await printComputer();
  const qs = new URLSearchParams({ computer, kind, location: storeCode(location) });
  const res = await window.apiFetch(`/api/v1/print/agent/assignments?${qs}`);
  const now = res && res.ok ? (await res.json()).printer : null;
  if (!now || queueFamily(now.os_printer_name) !== queueFamily(own)) return;
  await window.apiFetch('/api/v1/print/agent/assignments', {
    method: 'POST',
    body: JSON.stringify({ computer, location: storeCode(location), print_kind: kind, os_printer_name: queue, printer_language: language || languageFor(kind, queue) })
  });
}

// computerPrinters (213.1) is every printer this computer has chosen for any
// kind, once each - the print dialog's list for one print.
export async function computerPrinters() {
  const res = await window.apiFetch(`/api/v1/print/agent/assignments?${new URLSearchParams({ computer: await printComputer() })}`);
  if (!res || !res.ok) return [];
  const seen = new Set();
  return ((await res.json()).choices || []).map(c => c.printer).filter(p => p && p.code && !seen.has(p.code) && seen.add(p.code));
}

function autoPick(kind, printers, def) {
  const plain = (n) => !RECEIPT_RE.test(n) && !LABEL_RE.test(n) && !VIRTUAL_RE.test(n) && !THERMAL_RE.test(n);
  // 453.2: the queues of one printer are one choice; printOn finds the one that answers.
  const only = (list) => (list.length && list.every(n => queueFamily(n) === queueFamily(list[0])) ? list[0] : '');
  if (kind === 'Receipt') return only(printers.filter(n => RECEIPT_RE.test(n)));
  if (kind === 'Sticker' || kind === 'Shipping Label') return only(printers.filter(n => LABEL_RE.test(n)));
  if (def && plain(def)) return def;
  return only(printers.filter(plain));
}

// Stage 133.4: ZPL only for a printer named as a Zebra; a TSPL printer sent
// ZPL feeds blank tags. 184.1: TSPL only for the brands known to take it
// (TSC, TVS, Xprinter, Gprinter, the 4-inch Y468BT kind). Any other label
// printer gets PDF - its own Windows driver - which prints on anything with a
// driver installed (the LD0801 takes neither ZPL nor TSPL). The Printer record
// shows the pick and is one edit away.
const ZEBRA_RE = /(zebra|zdesigner|\bz[dt]\d|\bg[kxt]\d|\btlp ?\d|\blp ?28)/i;
const TSPL_RE = /(\btsc\b|\bttp[- ]?\d|\bte\d{3}|\bda\d{3}|\btvs\b|xprinter|\bxp[- ]?\d|gprinter|\bgp[- ]?\d|y468)/i;
function languageFor(kind, name) {
  if (kind === 'Receipt') return 'ESC-POS';
  if (kind === 'Sticker') return ZEBRA_RE.test(name) ? 'ZPL' : TSPL_RE.test(name) ? 'TSPL' : 'PDF';
  return 'PDF';
}

// notMapped (Stage 133.5) is what to do about a Printer record with no OS
// printer name - for agentTryPrint's alert and its silent-print failure alike.
export const notMapped = (name) => `Printer "${name}" has no OS Printer Name. Open Setup → Printing → Printer, ` +
  `open "${name}" and enter the exact Windows printer name (Detect Printers, under Printer setup on the Sticker Printing page, lists them).`;

// askPrinter is the one question, in the app's own dialog.
function askPrinter(kind, printers, preselect, computer) {
  return new Promise((resolve) => {
    const backdrop = document.getElementById('custom-dialog-container');
    if (!backdrop) { resolve(''); return; }
    const extra = document.getElementById('custom-dialog-extra');
    document.getElementById('custom-dialog-title').textContent = `Printer for ${kind}`;
    document.getElementById('custom-dialog-message').textContent =
      `Which printer prints ${kind} on this computer (${computer})?`;
    extra.innerHTML = `<select id="custom-dialog-printer" class="form-input s-6dae10">${printers.map(n =>
      `<option${n === preselect ? ' selected' : ''}>${window.escapeHTMLText(n)}</option>`).join('')}</select>`;
    extra.classList.remove('hidden');
    const cancel = document.getElementById('custom-dialog-cancel-btn');
    cancel.style.display = '';
    backdrop.classList.remove('hidden');
    document.getElementById('custom-dialog-printer').focus();
    const done = (value) => {
      backdrop.classList.add('hidden');
      extra.innerHTML = '';
      extra.classList.add('hidden');
      ['custom-dialog-ok-btn', 'custom-dialog-cancel-btn', 'custom-dialog-close-btn'].forEach(id => {
        const b = document.getElementById(id);
        b.replaceWith(b.cloneNode(true));
      });
      resolve(value);
    };
    document.getElementById('custom-dialog-ok-btn').addEventListener('click', () => done(document.getElementById('custom-dialog-printer').value));
    cancel.addEventListener('click', () => done(''));
    document.getElementById('custom-dialog-close-btn').addEventListener('click', () => done(''));
  });
}

// choosePrinter picks (or, with ask, asks for) this computer's printer for a
// kind and saves it. Returns the Printer record, or null when the tray lists
// no printer or the question was cancelled.
export async function choosePrinter(kind, location, { ask = false } = {}) {
  const computer = await printComputer();
  let printers = [], def = '';
  try { printers = (await window.PrintAgent.listOSPrinters()) || []; } catch (_) { return null; }
  try { def = (await window.PrintAgent.getDefaultPrinter()) || ''; } catch (_) { /* no default */ }
  if (!printers.length) return null;
  let pick = ask ? '' : autoPick(kind, printers, def);
  const automatic = !!pick;
  if (!pick) pick = await askPrinter(kind, printers, autoPick(kind, printers, '') || def, computer);
  if (!pick) return null;
  const res = await window.apiFetch('/api/v1/print/agent/assignments', {
    method: 'POST',
    body: JSON.stringify({ computer, location: storeCode(location), print_kind: kind, os_printer_name: pick, printer_language: languageFor(kind, pick) })
  });
  if (!res) return null;
  if (!res.ok) { await window.showApiError(res, 'Could not remember the printer.'); return null; }
  if (automatic) window.showToast?.(`${kind} will print on ${pick} on this computer. Change it from the print dialog.`, { variant: 'info' });
  return (await res.json()).printer || null;
}

// needsChoice says whether a refused print-agent payload means "no printer chosen yet".
export async function needsChoice(res) {
  try { return (await res.clone().json()).code === 'DEVICE-0298'; } catch (_) { return false; }
}

// chooseAndPrint is agentTryPrint's second try: choose this computer's printer
// for the job's kind, then print on it.
export async function chooseAndPrint(jobType, opts) {
  const printer = await choosePrinter(printKindFor(opts.printKind || jobType), opts.location);
  if (!printer) {
    if (opts.why) Object.assign(opts.why, { setup: true,
      reason: 'No printer is chosen for this print on this computer. Retry to choose one; if the list is empty, install the printer in Windows first.' });
    return false;
  }
  return window.agentTryPrint(jobType, { ...opts, printerCode: printer.code, chosen: true });
}

// --- Stage 127.2: no browser print dialog once PrintBridge is set up ---------
//
// User, 2026-10-21: "if the app installed and we configured the qz silence for
// print it should not ask any where the computer print page for any print".
// Set up = this computer has a printer chosen for that kind of print. Then a
// print of that kind goes to it, or says why it could not and offers Retry or
// the browser - it never opens the browser's print dialog by itself. A
// computer with nothing chosen prints through the browser exactly as before.

// silentSetUp says whether this computer prints this kind through PrintBridge.
export async function silentSetUp(kind, location) {
  try { return !!(await chosenPrinter(printKindFor(kind), location)); } catch (_) { return false; }
}

// explainFailure is the one question after a silent print failed:
// 'retry' | 'browser' | 'cancel'. Stage 133.5: a setup reason (no printer
// chosen, no OS printer name, the server refused the print) says itself what
// to fix; the PrintBridge advice is only for the agent and the printer.
export function explainFailure(kind, reason, setup = false, canInstall = false) {
  return new Promise((resolve) => {
    const backdrop = document.getElementById('custom-dialog-container');
    if (!backdrop) { resolve('cancel'); return; }
    const extra = document.getElementById('custom-dialog-extra');
    const ok = document.getElementById('custom-dialog-ok-btn');
    const okText = ok.textContent;
    document.getElementById('custom-dialog-title').textContent = `${kind} did not print`;
    document.getElementById('custom-dialog-message').textContent = setup && reason ? reason :
      `${reason || 'PrintBridge did not answer.'} Check that PrintBridge is running on this computer and the printer is on and loaded, then Retry.`;
    // 441.2: PrintBridge not answering after its wake - removed, or broken -
    // is one click from being installed again.
    const install = canInstall && !setup && onWindows() && window.PrintAgent && !window.PrintAgent.isConnected?.();
    extra.innerHTML = (install ? '<button type="button" class="btn btn-outline btn-sm s-56f435" id="custom-dialog-install">Install PrintBridge</button> ' : '') +
      '<button type="button" class="btn btn-outline btn-sm s-56f435" id="custom-dialog-browser">Print with the browser instead</button>';
    extra.classList.remove('hidden');
    ok.textContent = 'Retry';
    const cancel = document.getElementById('custom-dialog-cancel-btn');
    cancel.style.display = '';
    backdrop.classList.remove('hidden');
    ok.focus();
    const done = (value) => {
      backdrop.classList.add('hidden');
      extra.innerHTML = '';
      extra.classList.add('hidden');
      ok.textContent = okText;
      ['custom-dialog-ok-btn', 'custom-dialog-cancel-btn', 'custom-dialog-close-btn'].forEach(id => {
        const b = document.getElementById(id);
        b.replaceWith(b.cloneNode(true));
      });
      resolve(value);
    };
    ok.addEventListener('click', () => done('retry'));
    cancel.addEventListener('click', () => done('cancel'));
    document.getElementById('custom-dialog-close-btn').addEventListener('click', () => done('cancel'));
    document.getElementById('custom-dialog-browser').addEventListener('click', () => done('browser'));
    if (install) document.getElementById('custom-dialog-install').addEventListener('click', () => done('install'));
  });
}

// 203.1 (user, 2026-11-15): "Once I go print, one time it should ask to
// install. & Thats all for lifetime." The first print on a Windows computer
// that has never reached PrintBridge offers it, once per browser: Install
// downloads it and the print waits until it answers, then goes out silently.
// Not now prints through the browser; Print Setup keeps the download.
const OFFERED_KEY = 'erp_printbridge_offered';
const SETUP_URL = '/downloads/printbridge-setup.exe';
let offeredNow = false;

// neverReached: this browser has never had PrintBridge answer (print-agent.js
// sets erp_printbridge_seen on every connect) and it does not answer now.
function neverReached() {
  if (!window.PrintAgent || window.PrintAgent.isConnected?.()) return false;
  try { return !localStorage.getItem('erp_printbridge_seen'); } catch (_) { return false; }
}

const onWindows = () => /\bwin/i.test(navigator.userAgentData?.platform || navigator.platform || navigator.userAgent || '');

// 441.2 (user, 2026-12-03: "Never fail print bridge required"): stickers go
// through PrintBridge, so every sticker Print offers it until it answers;
// other prints are offered it once per browser, as before.
function shouldOffer(kind) {
  if (!onWindows()) return false;
  if (printKindFor(kind) === 'Sticker') return true;
  if (offeredNow) return false;
  try { return !localStorage.getItem(OFFERED_KEY); } catch (_) { return false; }
}

// offerInstall resolves true once PrintBridge answers, false when the user
// prints through the browser instead. now (441.2) starts the download at
// once, for a box whose own button already said Install.
function offerInstall(now = false) {
  offeredNow = true;
  try { localStorage.setItem(OFFERED_KEY, String(Date.now())); } catch (_) { /* storage blocked */ }
  return new Promise((resolve) => {
    const backdrop = document.getElementById('custom-dialog-container');
    if (!backdrop) { resolve(false); return; }
    const title = document.getElementById('custom-dialog-title');
    const message = document.getElementById('custom-dialog-message');
    const ok = document.getElementById('custom-dialog-ok-btn');
    const cancel = document.getElementById('custom-dialog-cancel-btn');
    const okText = ok.textContent, cancelText = cancel.textContent;
    let polling = 0, finished = false;
    title.textContent = 'Install PrintBridge';
    message.textContent = 'One-time install. Prints then go straight to the printer.';
    ok.textContent = 'Install';
    cancel.textContent = 'Not now';
    cancel.style.display = '';
    backdrop.classList.remove('hidden');
    ok.focus();
    const done = (value) => {
      if (finished) return;
      finished = true;
      clearTimeout(polling);
      backdrop.classList.add('hidden');
      ok.style.display = '';
      ok.textContent = okText;
      cancel.textContent = cancelText;
      ['custom-dialog-ok-btn', 'custom-dialog-cancel-btn', 'custom-dialog-close-btn'].forEach(id => {
        const b = document.getElementById(id);
        b.replaceWith(b.cloneNode(true));
      });
      resolve(value);
    };
    const started = Date.now();
    let rounds = 0;
    const poll = async () => {
      if (finished) return;
      let up = false;
      // One socket a round (PrintAgent.listening) - every fifth the secure one,
      // for a browser that refuses the plain one - and a full connect only
      // once it answers.
      const agent = window.PrintAgent;
      try {
        if (!agent.listening || await agent.listening(++rounds % 5 === 0)) up = await agent.connect();
      } catch (_) { /* not yet */ }
      if (up) { done(true); return; }
      if (Date.now() - started > 10 * 60 * 1000) { done(false); return; }
      polling = setTimeout(poll, 2000);
    };
    ok.addEventListener('click', () => {
      const a = document.createElement('a');
      a.href = SETUP_URL;
      a.download = '';
      document.body.appendChild(a);
      a.click();
      a.remove();
      message.textContent = 'Open the downloaded file. Printing starts by itself.';
      ok.style.display = 'none';
      cancel.textContent = 'Print with the browser';
      poll();
    });
    cancel.addEventListener('click', () => done(false));
    document.getElementById('custom-dialog-close-btn').addEventListener('click', () => done(false));
    if (now) ok.click();
  });
}

// printNoDialog is every print's way out (Stage 127.2). trySilent(why) prints
// through PrintBridge and returns true, or false with why.reason set;
// browserPrint opens the browser's print. Returns false only when the user
// gave up on a failed silent print.
export async function printNoDialog(kind, location, trySilent, browserPrint) {
  lastPrint.channel = '';
  for (;;) {
    const why = {};
    let printed = false;
    try { printed = await trySilent(why); } catch (e) { why.reason = why.reason || (e && e.message) || String(e); }
    if (printed) { lastPrint.channel = 'agent'; return true; }
    // 203.1: a computer that never reached PrintBridge is offered it once and
    // otherwise prints through the browser. A store default printer
    // (resolveAgentPrinter falls back to one) does not mean this computer can
    // print to it; "did not print" is for a computer that has had PrintBridge.
    if (neverReached()) {
      if (shouldOffer(kind) && await offerInstall()) continue; // installed - print silently now
      lastPrint.channel = 'browser'; await browserPrint(); return true;
    }
    if (!await silentSetUp(kind, location)) {
      lastPrint.channel = 'browser'; await browserPrint(); return true;
    }
    const choice = await explainFailure(printKindFor(kind), why.reason || '', why.setup, true);
    if (choice === 'retry') continue;
    if (choice === 'install') {
      if (await offerInstall(true)) continue; // reinstalled - print silently now
      lastPrint.channel = 'browser'; await browserPrint(); return true;
    }
    if (choice === 'browser') { lastPrint.channel = 'browser'; await browserPrint(); return true; }
    return false;
  }
}

// lastPrint (Stage 130.16, 74.1.4) is how the last print went out - 'agent'
// (submitted to PrintBridge) or 'browser' (handed to the browser) - for the
// print log; neither is proof of paper.
export const lastPrint = { channel: '' };
