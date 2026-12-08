'use strict';
// Sets up a fresh training database for recording (ask 472): the records every
// lesson relies on but none of them films - the receiving warehouse, the
// training shop and one courier for every pincode. It goes through the app's
// own API, so every record passes the same checks as one typed on screen, and
// it is safe to run twice. It also starts the run state the scenes share.
//
//   SOP_BASE_URL=http://127.0.0.1:8111 SOP_STORAGE_STATE=<auth file>
//   SOP_FIXTURE_DIR=<scratch dir> node docs/sop-video/tools/seed.cjs
const fs = require('node:fs');
const path = require('node:path');

const root = path.resolve(__dirname, '..');
const base = new URL(process.env.SOP_BASE_URL || 'http://127.0.0.1:8111');
if (base.protocol !== 'http:' || !['127.0.0.1', 'localhost'].includes(base.hostname)) throw new Error('Seed refuses non-loopback ERP URLs.');
const authPath = process.env.SOP_STORAGE_STATE;
if (!authPath || !fs.existsSync(authPath)) throw new Error('Set SOP_STORAGE_STATE to a private local Playwright storage-state file.');
const fixtureDir = path.resolve(process.env.SOP_FIXTURE_DIR || path.join(process.env.TEMP || '.', 'erp-sop-video'));
if (fixtureDir.startsWith(root + path.sep)) throw new Error('Keep fixture state outside the project.');
const token = JSON.parse(fs.readFileSync(authPath, 'utf8')).origins.flatMap(o => o.localStorage || []).find(e => e.name === 'erp_token')?.value;
if (!token) throw new Error('No erp_token in the storage state.');

// The names the recorded clips show, and the run tag in their record names
// ("SOP Supply Nov 2026 A"): a step re-recorded later must fit the clips
// around it in its chapter, so it is filmed with the same names.
const WAREHOUSE = { name: 'Audit Distribution Center', type: 'Warehouse', state: 'Karnataka', sellable: 'No', status: 'Active' };
const SHOP = { name: 'Audit Retail Store', type: 'Store', state: 'Karnataka', sellable: 'Yes', status: 'Active' };
const TAG = process.env.SOP_RUN_TAG || 'Nov 2026 A';
const COURIER = { code: 'SOP-ALL-PIN', courier: 'Training Courier', pincode_prefix: '', priority: 1, status: 'Active' };
const CONTROLLER = 'controller1';

async function api(method, pathname, body) {
  const res = await fetch(new URL(pathname, base), {
    method, headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
    body: body ? JSON.stringify(body) : undefined
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(`${method} ${pathname} returned ${res.status}: ${JSON.stringify(data).slice(0, 300)}`);
  return data;
}

// Finds a record by one field, or creates it; returns { id, name }.
async function ensure(doctype, field, record) {
  const list = await api('GET', `/api/v1/doc/${doctype}?limit=500`);
  const rows = Array.isArray(list) ? list : (list.data || list.items || list.rows || []);
  const found = rows.find(r => (r.data || r)[field] === record[field]);
  if (found) return { id: found.id || (found.data || found).code, name: record.name || record[field], created: false };
  const saved = await api('POST', `/api/v1/doc/${doctype}`, record);
  return { id: saved.id || saved.code, name: record.name || record[field], created: true };
}

async function main() {
  const entity = await ensure('LegalEntity', 'name', { name: 'Training Retail Private Limited', gstin: '29AABCT1234F1ZM', status: 'Active' });
  const location = await ensure('Location', 'name', { ...WAREHOUSE, legal_entity: entity.id });
  const store = await ensure('Location', 'name', { ...SHOP, legal_entity: entity.id });
  const courier = await ensure('CourierServiceArea', 'code', COURIER);
  // The approver works at the warehouse (an approval goes to a manager at the
  // record's own location) and the cashier at the shop, as in the recordings.
  const users = await api('GET', '/api/v1/admin/users');
  const userRows = Array.isArray(users) ? users : (users.users || users.data || []);
  for (const [username, where] of [['manager1', location.id], ['cashier1', store.id]]) {
    const user = userRows.find(u => u.username === username);
    if (!user) throw new Error(`No ${username} user to place at ${where}.`);
    if (user.location_code !== where) await api('POST', '/api/v1/admin/users/location', { id: user.id, location_code: where });
  }
  // A journal voucher is approved by a second top-level account, never its
  // maker: in this (the operator's own) database that rule asks for Super
  // Admin. Like every new login it must set its own password at first sign-in
  // (178.1), so its random first password is printed once, here, and kept
  // nowhere: sign in with it once and set one before recording.
  if (!userRows.some(u => u.username === CONTROLLER)) {
    const accounts = await ensure('Department', 'name', { name: 'Accounts', status: 'Active' });
    const password = `Sop-${require('node:crypto').randomBytes(12).toString('base64url')}!9a`;
    await api('POST', '/api/v1/admin/users', { username: CONTROLLER, password, role: 'Super Admin', location_code: 'HO', department: accounts.id });
    console.error(`${CONTROLLER} first password (sign in once and set its own): ${password}`);
  }
  fs.mkdirSync(fixtureDir, { recursive: true });
  const stateFile = path.join(fixtureDir, 'run-state.local.json');
  const state = fs.existsSync(stateFile) ? JSON.parse(fs.readFileSync(stateFile, 'utf8')) : { tag: TAG };
  state.location = { name: location.name, id: location.id };
  state.store = { name: store.name, id: store.id };
  fs.writeFileSync(stateFile, JSON.stringify(state, null, 2));
  console.log(JSON.stringify({ location, store, courier, state: stateFile }));
}
main().catch(error => { console.error(error.stack || error); process.exitCode = 1; });
