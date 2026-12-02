// 258.5: PrintBridge and QZ Tray on one computer. A marketplace panel (Myntra
// Mdirect) prints through QZ Tray, which uses the same ports, so whichever
// starts second takes the next one. The ERP must find PrintBridge on a later
// port and never send QZ Tray its certificate, which raises QZ Tray's
// "connect" prompt. The two answer getVersion with details differently, as
// QZ Tray's PrintSocketClient.java and PrintBridge's handlers.go do.
// Run: node --test public/print-agent.test.mjs
import test from 'node:test';
import assert from 'node:assert/strict';

const PB = 'pb', QZ = 'qz';
let agents = {};   // url -> PB | QZ; any other url refuses the socket
let sockets = [];

class FakeSocket {
  constructor(url) {
    this.url = url;
    this.kind = agents[url];
    this.readyState = 0;
    this.sent = [];
    sockets.push(this);
    setTimeout(() => {
      if (!this.kind) { if (this.onerror) this.onerror(); return; }
      this.readyState = 1;
      if (this.onopen) this.onopen();
    }, 0);
  }
  send(text) {
    const m = JSON.parse(text);
    this.sent.push(m);
    setTimeout(() => this.answer(m), 0);
  }
  answer(m) {
    if (this.readyState !== 1) return;
    let out;
    if (m.certificate) {
      this.gotCertificate = true;
      out = { uid: m.uid, result: null };
    } else if (this.kind === QZ) {
      out = m.call === 'getVersion'
        ? { uid: m.uid, result: m.params && m.params.details ? { name: 'QZ Tray', version: '2.2.5', vendor: 'QZ Industries, LLC' } : '2.2.5' }
        : { uid: m.uid, error: 'Invalid function call: ' + m.call };
    } else if (m.call === 'getVersion') {
      out = { uid: m.uid, result: '2.3.0' };
    } else if (m.call === 'printers.find') {
      out = { uid: m.uid, result: ['LD0801 Label Printer'] };
    } else {
      out = { uid: m.uid, error: `call "${m.call}" is not supported by this agent` };
    }
    if (this.onmessage) this.onmessage({ data: JSON.stringify(out) });
  }
  close() {
    if (this.readyState === 3) return;
    this.readyState = 3;
    this.closed = true;
    setTimeout(() => { if (this.onclose) this.onclose(); }, 0);
  }
}

const store = new Map();
globalThis.localStorage = {
  getItem: (k) => (store.has(k) ? store.get(k) : null),
  setItem: (k, v) => store.set(k, String(v)),
  removeItem: (k) => store.delete(k),
};
globalThis.WebSocket = FakeSocket;
globalThis.apiFetch = async (path) => ({
  ok: true,
  json: async () => (path.endsWith('/certificate') ? { certificate: 'PEM' } : { signature: 'sig', algorithm: 'SHA512' }),
});
globalThis.window = globalThis;
globalThis.addEventListener = () => {};

await import('./print-agent.js');
const agent = globalThis.PrintAgent;

const WS = (p) => 'ws://127.0.0.1:' + p;
const WSS = (p) => 'wss://localhost.qz.io:' + p;
function setup(map) {
  agent.disconnect();
  store.clear();
  sockets = [];
  agents = map;
}
const qzSockets = () => sockets.filter((s) => s.kind === QZ);

test('QZ Tray started first: PrintBridge is found on the next port and QZ Tray gets no certificate', async () => {
  setup({ [WS(8182)]: QZ, [WSS(8181)]: QZ, [WS(8283)]: PB });
  await agent.connect();
  assert.equal(agent.version(), '2.3.0');
  assert.deepEqual(await agent.listOSPrinters(), ['LD0801 Label Printer']);
  assert.equal(store.get('erp_printbridge_url'), WS(8283));
  assert.ok(qzSockets().length >= 1, 'QZ Tray was asked');
  for (const s of qzSockets()) {
    assert.equal(s.gotCertificate, undefined, 'no certificate to QZ Tray');
    assert.equal(s.closed, true, 'its socket is closed');
    assert.deepEqual(s.sent.map((m) => m.call), ['getVersion']);
  }
  agent.disconnect();
});

test('PrintBridge started first: it keeps the first port', async () => {
  setup({ [WS(8182)]: PB, [WSS(8181)]: QZ, [WS(8283)]: QZ });
  await agent.connect();
  assert.equal(store.get('erp_printbridge_url'), WS(8182));
  assert.equal(qzSockets().length, 0, 'QZ Tray is never opened');
  agent.disconnect();
});

test('a remembered port that QZ Tray now holds is forgotten and PrintBridge is found', async () => {
  setup({ [WS(8182)]: QZ, [WS(8283)]: PB });
  store.set('erp_printbridge_url', WS(8182));
  await agent.connect();
  assert.equal(store.get('erp_printbridge_url'), WS(8283));
  agent.disconnect();
});

test('only QZ Tray running: PrintBridge is reported missing and QZ Tray gets no certificate', async () => {
  setup({ [WS(8182)]: QZ, [WSS(8181)]: QZ });
  await assert.rejects(agent.connect(), /PrintBridge is not running/);
  assert.equal(store.has('erp_printbridge_url'), false);
  for (const s of qzSockets()) assert.equal(s.gotCertificate, undefined);
});

test('the install check sees PrintBridge behind QZ Tray, and not QZ Tray alone', async () => {
  setup({ [WS(8182)]: QZ, [WS(8283)]: PB });
  assert.equal(await agent.listening(false), true);
  setup({ [WS(8182)]: QZ });
  assert.equal(await agent.listening(false), false);
  setup({});
  assert.equal(await agent.listening(false), false);
});
