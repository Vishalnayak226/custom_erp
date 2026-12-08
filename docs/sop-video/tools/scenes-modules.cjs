'use strict';

// Module chapters beyond the first procurement edition. Same contract as
// scenes.cjs: each scene films one replaceable segment under one login,
// reads its fixtures from `state`, writes what later scenes need back into
// it, and returns the one-line result shown on the end card. Every scene ends
// on its saved record, read back in the app.

const { showRow, showRowById, outlineRow, openNew, pick, pickItem, newItem, confirmDialog, slug } = require('./scene-helpers.cjs');
const fs = require('node:fs');
const path = require('node:path');

// Files a scene hands the app (an imported statement) sit with the run state,
// outside the repository (record.cjs refuses a fixture folder inside it).
const fixtureDir = () => path.resolve(process.env.SOP_FIXTURE_DIR || process.env.SOP_OUTPUT_DIR || '.');

// A ZIP with its files stored, not compressed: enough for a handful of photos,
// with no packing library (Article 1).
function storedZip(entries) {
  const zlib = require('node:zlib');
  const parts = [], central = [];
  let offset = 0;
  for (const e of entries) {
    const name = Buffer.from(e.name);
    const crc = zlib.crc32(e.data) >>> 0;
    const size = e.data.length;
    const local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0); local.writeUInt16LE(20, 4); local.writeUInt16LE(0x21, 12);
    local.writeUInt32LE(crc, 14); local.writeUInt32LE(size, 18); local.writeUInt32LE(size, 22); local.writeUInt16LE(name.length, 26);
    parts.push(local, name, e.data);
    const c = Buffer.alloc(46);
    c.writeUInt32LE(0x02014b50, 0); c.writeUInt16LE(20, 4); c.writeUInt16LE(20, 6); c.writeUInt16LE(0x21, 14);
    c.writeUInt32LE(crc, 16); c.writeUInt32LE(size, 20); c.writeUInt32LE(size, 24); c.writeUInt16LE(name.length, 28); c.writeUInt32LE(offset, 42);
    central.push(c, name);
    offset += 30 + name.length + size;
  }
  const dir = Buffer.concat(central);
  const end = Buffer.alloc(22);
  end.writeUInt32LE(0x06054b50, 0); end.writeUInt16LE(entries.length, 8); end.writeUInt16LE(entries.length, 10);
  end.writeUInt32LE(dir.length, 12); end.writeUInt32LE(offset, 16);
  return Buffer.concat([...parts, dir, end]);
}

// Order Management re-renders its queue after every action and dialog, which
// resets the scroll position - so settle first, then centre and outline the
// order's row, then caption it.
async function showOrderRow(page, h, orderId, status, message) {
  await page.waitForTimeout(1200);
  const row = page.locator('tr', { has: page.locator(`[data-open-order="${orderId}"]`) }).first();
  await row.waitFor();
  if (status) await row.getByText(status).first().waitFor();
  await page.evaluate(() => { const root = document.getElementById('view-root'); if (root) root.style.paddingBottom = '320px'; });
  await row.evaluate(e => { e.scrollIntoView({ block: 'center' }); e.style.outline = '3px solid #f6c85f'; e.style.outlineOffset = '-3px'; });
  await page.waitForTimeout(400);
  await h.note(message);
}

// Every POS chapter starts at the right shop: the till works at the store
// chosen in the top bar. Skipped when the login already works there; a login
// tied to one store has no switch to press.
async function chooseShop(page, h, state) {
  const label = page.locator('#store-switch .store-switch-label');
  await label.waitFor({ state: 'attached' });
  if ((await label.innerText()).trim() === state.store.name) return;
  const btn = page.locator('#store-switch-btn');
  if (!(await btn.count())) throw new Error(`This login works only at ${(await label.innerText()).trim()}, not ${state.store.name}.`);
  await h.step(`Choose the shop in the top bar: ${state.store.name}.`, async () => {
    await btn.click();
    await h.post('/api/v1/me/working-store', () => page.locator('#store-switch-pop .store-switch-opt').filter({ hasText: state.store.name }).first().click());
  }, '#store-switch-btn');
  await page.locator('#store-switch .store-switch-label', { hasText: state.store.name }).waitFor({ state: 'attached' });
}

// A till chapter that may start after the shift chapter closed the till
// opens the session with the 2,000 float first.
async function openTill(page, h, state) {
  await page.locator('#pos-session-close-btn:not(.hidden), #pos-session-open-btn:not(.hidden)').first().waitFor();
  if (await page.locator('#pos-session-open-btn:not(.hidden)').count()) {
    await h.step('The till is closed: open the session with the 2,000 float first.', async () => {
      await page.locator('#pos-session-open-btn').click();
      await page.locator('#custom-dialog-prompt-input').fill('2000');
      await h.post('/api/v1/pos/session/open', () => confirmDialog(page));
    }, '#pos-session-open-btn');
    state.float = 2000;
    state.sales_cash = 0;
  }
  await page.locator('#pos-session-close-btn:not(.hidden)').waitFor();
}

// Finds a member by mobile at the till: Enter on a known number puts them on the bill.
async function findMember(page, h, m) {
  await h.step(`Type the customer's mobile, ${m.phone}, and press Enter: the system finds ${m.name} and puts them on the bill.`, async () => {
    await h.type('#pos-customer-phone', m.phone);
    await page.keyboard.press('Enter');
    await page.waitForFunction(name => (document.getElementById('pos-customer-display') || {}).value === name, m.name);
    await page.waitForTimeout(1500); // the price quote lands from the server
  }, '#pos-customer-phone');
}

// The bill number the till shows once a sale completes ("Bill ...").
async function completedBill(page) {
  const text = await page.locator('#pos-completed-sale').innerText().catch(() => '');
  return (text.match(/Bill\s+(\S+)/) || [])[1] || '';
}

// Complete Sale opens the Payment step (476.1, filmed by 476.3): the whole bill sits
// on Cash, the cashier types the cash handed over, the change shows, Save bill ends it.
async function payCash(page, h, total, complete = 'Complete the sale.') {
  const handed = Math.ceil(total / 100) * 100 || 100;
  await h.step(`${complete} The Payment step opens with the whole bill, ${total.toFixed(2)}, on Cash.`, async () => {
    await page.locator('#pos-checkout-btn').click();
    await page.locator('#pos-pay-received').waitFor();
  }, '#pos-checkout-btn');
  await h.step(`Type the cash handed over, ${handed}: the change shows.`, async () => {
    await h.type('#pos-pay-received', String(handed));
    await page.locator('#pos-pay-change', { hasText: 'Change' }).waitFor();
  }, '#pos-pay-received');
  return h.step('Save bill.', () => h.post('/api/v1/checkout', () => page.locator('#custom-dialog-ok-btn').click()), '#custom-dialog-ok-btn');
}

// The training item into the cart: search part of its name, pick it.
async function addSOPItem(page, h, state) {
  await h.step('Scan or search the item and press Enter.', async () => {
    await h.type('#pos-sku-input', 'SOP Raw');
    await page.keyboard.press('Enter');
    await page.locator('#pos-search-results .pos-result-row, #pos-cart-body tr').first().waitFor();
  }, '#pos-sku-input');
  const list = page.locator('#pos-search-results .pos-result-row').filter({ hasText: state.item.name });
  if (await list.count()) await h.step(`Pick ${state.item.name}.`, () => list.first().click(), '#pos-search-results');
  await page.locator('#pos-cart-body tr').first().waitFor();
}

module.exports = {
  // --- Administration: roles and users ------------------------------------
  role_setup: async (page, h, state) => {
    const role = `SOP Store Keeper ${state.tag}`;
    // Stage 79: list first; + New Role is its own page, and creating a role
    // opens its access page - every module, ticked and saved at once.
    await h.open('/#/view/roles', 'Roles decide what each person can see and do. Create the role first, then give it access.');
    const newRole = '#roles-screen .page-section-actions .btn-primary';
    await h.step('Start a new role.', () => page.locator(newRole).click(), newRole);
    await h.step(`Name the new role: ${role}.`, () => h.type('#new-role-name', role), '#new-role-name');
    await h.step('Create the role. It opens on its access page - a new role can see nothing until it is given access.',
      () => h.post('/api/v1/admin/roles', () => page.locator('#roles-new-form button[type="submit"]').click()), '#roles-new-form button[type="submit"]');
    const inventoryCreate = '#roles-matrix-body input[data-mod="Inventory"][data-col="c"]';
    await page.locator(inventoryCreate).waitFor();
    await h.step('Every module is listed. Tick Create on the Inventory module - Read is ticked with it, for every Inventory record type.',
      () => page.locator(inventoryCreate).check(), inventoryCreate);
    await h.step('Save the access.', () => h.post('/api/v1/admin/role-permissions', () => page.locator('#roles-save').click()), '#roles-save');
    await page.locator('#roles-screen .txn-crumb').click();
    await showRow(page, h, role, `${role} can now use the Inventory module, and nothing else.`);
    state.role = role;
    return `Role created with Inventory access: ${role}`;
  },

  user_setup: async (page, h, state) => {
    if (!state.role) throw new Error('Record role_setup first.');
    const username = `sop.keeper.${slug(state.tag)}`;
    await h.open('/#/view/users', 'Now create the person. Every user needs a role; the role must already exist.');
    const newUser = '[data-act-args*="users-screen:new"]';
    await h.step('Choose + New User.', () => page.locator(newUser).first().click(), newUser);
    await page.locator('#user-username').waitFor();
    await h.step(`Enter the username: ${username}.`, () => h.type('#user-username', username), '#user-username');
    await h.step('Enter a temporary password. Give it to the person yourself; they replace it at their first sign-in.',
      () => h.type('#user-password', 'Training-Temp-2026!'), '#user-password');
    await h.step(`Choose the role: ${state.role}.`, () => page.locator('#user-role').selectOption({ label: state.role }), '#user-role');
    await h.step(`Choose their department: ${state.department.name}.`, async () => {
      const sel = page.locator('#user-department');
      await sel.selectOption(await sel.locator('option').filter({ hasText: state.department.name }).first().getAttribute('value'));
    }, '#user-department');
    await h.step('Create the user.', () => h.post('/api/v1/admin/users', () => page.locator('#user-create-btn').click()), '#user-create-btn');
    await showRow(page, h, username, `${username} is Active. At first sign-in they must set their own password, and they see only the Inventory module.`);
    state.user = username;
    return `User created: ${username} (${state.role})`;
  },

  // --- Master data ----------------------------------------------------------
  bin_zone_setup: async (page, h, state) => {
    const bin = `SOP-A1-${slug(state.tag).toUpperCase()}`;
    const zone = `Cold Room ${state.tag}`;
    await h.open('/#/setup/Bin', 'A bin is a shelf position inside a warehouse. Its zone groups bins for putaway and picking.');
    await h.step('Choose New Bin.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    await h.step(`Enter the bin code: ${bin}.`, () => h.type('#dyn-field-Bin-bin_code', bin), '#dyn-field-Bin-bin_code');
    await h.step(`Choose the warehouse by name: ${state.location.name}.`,
      () => page.locator('#dyn-field-Bin-location').selectOption({ label: state.location.name }), '#dyn-field-Bin-location');
    await h.step(`Type the zone. "${zone}" does not exist yet, so create it right here.`, async () => {
      await h.type('#dyn-field-Bin-zone', zone);
      await page.waitForTimeout(900);
      await page.locator('.typeahead-menu a.empty-state-link').dispatchEvent('mousedown');
      await page.locator('.quick-create-overlay').waitFor();
    }, '#dyn-field-Bin-zone');
    await h.step('Only what a zone needs is asked. Its name is already filled in; create it.',
      () => h.post('/api/v1/doc/Zone', () => page.locator('.quick-create-overlay button[type="submit"]').click()),
      '.quick-create-overlay .modal-container');
    await page.locator('.quick-create-overlay').waitFor({ state: 'detached' });
    await h.note('The new zone is filled into the Bin form, which never closed.');
    await h.step('Save the bin.', () => h.saveDoc('Bin'), '#dynamic-modal-form button[type="submit"]');
    await showRow(page, h, bin, `Bin ${bin} is saved in ${zone} at ${state.location.name}.`);
    state.bin = bin; state.zone = zone;
    return `Bin ${bin} saved, with zone ${zone} created in place`;
  },

  // --- Stock: move stock between locations ----------------------------------
  transfer_stock: async (page, h, state) => {
    if (!state.store?.name || !state.item?.name) throw new Error('Needs the warehouse, shop and item fixtures.');
    await h.open('/#/view/transfers', 'Move stock from the warehouse to the shop: create the transfer and send it for approval. A second person approves it; then it is dispatched and received.');
    await h.step('Choose + New Transfer.', () => page.locator('[data-act-args*="transfer-screen:new"]').first().click(), '[data-act-args*="transfer-screen:new"]');
    await page.locator('#transfer-from').waitFor();
    await h.step(`From: ${state.location.name}.`, () => pick(page, h, '#transfer-from', state.location.name.split(' ')[0], state.location.name), '#transfer-from');
    await h.step(`To: ${state.store.name}.`, () => pick(page, h, '#transfer-to', state.store.name.split(' ')[0], state.store.name), '#transfer-to');
    await h.step(`Scan the item's barcode: the list shows ${state.item.name}. Quantity 20.`, async () => {
      await pickItem(page, h, '#transfer-line-sku', state.item);
      await h.type('#transfer-line-qty', '20');
      await page.locator('#transfer-add-line-btn').click();
    }, '#transfer-line-sku');
    const created = await h.step('Create the transfer. It starts as Draft.',
      () => h.post('/api/v1/doc/TransferOrder', () => page.locator('#transfer-create-btn').click()), '#transfer-create-btn');
    const id = created.id;
    // The list shows the transfer number; its buttons carry the id.
    const number = created.transfer_number || created.code || id;
    const showTransfer = async message => {
      const r = page.locator('#view-root tbody tr').filter({ has: page.locator(`[data-act-args*="${id}"]`) }).first();
      await r.waitFor({ timeout: 12000 });
      await r.evaluate(e => { e.scrollIntoView({ block: 'center' }); e.style.outline = '3px solid #f6c85f'; e.style.outlineOffset = '-3px'; });
      await h.note(message);
      return r;
    };
    const row = await showTransfer(`Transfer ${number} is saved as Draft.`);
    // Since 0.28 a transfer is approved by someone other than the person who
    // made it, unless the business sets a direct-approval limit (none here).
    await h.step('Send it for approval. A Store Manager other than you approves it.', async () => {
      await row.getByRole('button', { name: 'Send for approval' }).click();
      await h.post('/api/v1/transfer/submit', () => confirmDialog(page));
      await page.locator('#custom-dialog-container:not(.hidden)').filter({ hasText: 'Sent for approval' }).waitFor();
      await confirmDialog(page);
    });
    await showTransfer(`Transfer ${number} waits for approval. Nothing has left the warehouse yet.`);
    state.transfer = { id, number };
    return `Transfer ${number} created and sent for approval`;
  },

  // Recorded as the APPROVER: the Store Manager at the sending warehouse, who
  // did not make the transfer (maker-checker).
  transfer_approve: async (page, h, state) => {
    if (!state.transfer?.id) throw new Error('Record transfer_stock first.');
    const { id, number } = state.transfer;
    const row = () => page.locator('#view-root tbody tr').filter({ has: page.locator(`[data-act-args*="${id}"]`) }).first();
    await h.open('/#/view/transfers', 'The Store Manager at the sending warehouse signs in with their own account to approve the transfer.');
    await outlineRow(page, h, row(), `Transfer ${number} waits for approval: check where it goes, what, and how much.`);
    await h.step('Approve it.', () => h.post('/api/v1/approval/decide', () => row().getByRole('button', { name: 'Approve', exact: true }).click()));
    await outlineRow(page, h, row(), `Transfer ${number} is Approved. The warehouse can now dispatch it.`);
    return `Transfer ${number} approved by a second person`;
  },

  transfer_receive: async (page, h, state) => {
    if (!state.transfer?.id || !state.store?.name) throw new Error('Record transfer_stock and transfer_approve first.');
    const { id, number } = state.transfer;
    const showTransfer = async message => {
      const r = page.locator('#view-root tbody tr').filter({ has: page.locator(`[data-act-args*="${id}"]`) }).first();
      await r.waitFor({ timeout: 12000 });
      await r.evaluate(e => { e.scrollIntoView({ block: 'center' }); e.style.outline = '3px solid #f6c85f'; e.style.outlineOffset = '-3px'; });
      await h.note(message);
      return r;
    };
    await h.open('/#/view/transfers', 'The approved transfer is picked and dispatched at the warehouse, then received at the shop.');
    let row = await showTransfer(`Transfer ${number} is Approved. Pick and dispatch it from the warehouse.`);
    await h.step('Dispatch it. Stock leaves the warehouse and is in transit.', async () => {
      await row.getByRole('button', { name: 'Dispatch', exact: true }).click();
      await h.post('/api/v1/transfer/dispatch', () => confirmDialog(page));
    });
    row = await showTransfer('Dispatched. At the shop, receive what arrived.');
    await h.step('Receive it at the shop: 20 arrived in good condition.', async () => {
      await row.getByRole('button', { name: 'Receive' }).click();
      await page.locator('#transfer-dialog .trcv-good').first().waitFor();
      await page.waitForTimeout(1200);
      await h.post('/api/v1/transfer/receive', () => page.locator('#transfer-dialog-submit').click());
    });
    await showTransfer(`Transfer ${number} is Received.`);
    await h.open('/#/view/inventory', 'Check Inventory: 20 moved from the warehouse to the shop.');
    await showRow(page, h, state.store.name, `${state.store.name} now holds the 20 received units.`);
    return `Transfer ${number} dispatched and received`;
  },

  // --- POS: a cashier's shift (recorded as the CASHIER) ---------------------
  pos_open_till: async (page, h, state) => {
    if (!state.store?.name) throw new Error('Needs the shop fixture.');
    await h.open('/#/view/pos', 'Start of shift. The cashier opens the till at their shop before the first sale.');
    await chooseShop(page, h, state);
    await h.step('Open the session and count the opening cash float: 2,000.', async () => {
      await page.locator('#pos-session-open-btn').click();
      await page.locator('#custom-dialog-prompt-input').fill('2000');
      await h.post('/api/v1/pos/session/open', () => confirmDialog(page));
    }, '#pos-session-open-btn');
    await page.locator('#pos-session-close-btn:not(.hidden)').waitFor();
    await h.note('The session is open: the till can now sell, and every sale is counted into this session.');
    state.float = 2000;
    state.sales_cash = 0; // a new session starts its own cash count
    return `Till opened at ${state.store.name} with a 2,000 float`;
  },

  pos_sale: async (page, h, state) => {
    await h.open('/#/view/pos', 'Ring up a sale: find the item, check the price the system gives, take payment.');
    await chooseShop(page, h, state);
    await page.locator('#pos-session-close-btn:not(.hidden)').waitFor();
    await h.note('The till finds the session already open at this shop.');
    await h.step('Scan the barcode, or type part of the name and press Enter.', async () => {
      await h.type('#pos-sku-input', 'SOP Raw');
      await page.keyboard.press('Enter');
      // One match goes straight into the cart; several show a list to pick from.
      await page.locator('#pos-search-results .pos-result-row, #pos-cart-body tr').first().waitFor();
    }, '#pos-sku-input');
    const list = page.locator('#pos-search-results .pos-result-row').filter({ hasText: state.item.name });
    if (await list.count()) {
      await h.step(`Pick ${state.item.name}.`, () => list.first().click(), '#pos-search-results');
    } else {
      await h.note(`Only one product matches, so ${state.item.name} goes straight into the cart.`);
    }
    await page.locator('#pos-cart-body tr').first().waitFor();
    // Every bill has a customer: their mobile, or the store's walk-in customer.
    await h.step('The customer does not give a mobile number: choose Walk-in.',
      () => h.post('/api/v1/pos/walk-in-customer', () => page.locator('#pos-customer-walkin-btn').click()), '#pos-customer-walkin-btn');
    await page.waitForTimeout(1500); // the price quote lands from the server
    const total = Number((await page.locator('#pos-cart-total').innerText()).replace(/[^0-9.]/g, '')) || 0;
    await h.note(`The price, offers and tax come from the system, not the cashier. Total: ${total.toFixed(2)}.`);
    const sale = await payCash(page, h, total);
    await page.locator('#pos-completed-sale:not(.hidden)').waitFor().catch(() => {});
    await h.note('Sale complete: the till shows the change due and can print the receipt. Stock at the shop went down by one.');
    state.sales_cash = (state.sales_cash || 0) + total;
    state.sale = { id: sale.order_id || sale.id || sale.invoice_id || '', total, bill: await completedBill(page) };
    return `Sale completed for ${total.toFixed(2)} in cash`;
  },

  pos_close_till: async (page, h, state) => {
    const expected = (state.float || 0) + (state.sales_cash || 0);
    await h.open('/#/view/pos', 'End of shift. Count the cash in the drawer and close the session.');
    await chooseShop(page, h, state);
    await page.locator('#pos-session-close-btn:not(.hidden)').waitFor();
    await h.step(`Close the session. Count the drawer: ${expected.toFixed(2)} (float plus cash sales).`, async () => {
      await page.locator('#pos-session-close-btn').click();
      await page.locator('#custom-dialog-prompt-input').fill(expected.toFixed(2));
      await h.post('/api/v1/pos/session/close', () => confirmDialog(page));
    }, '#pos-session-close-btn');
    await h.step('Read the summary: expected cash, counted cash and the variance.', async () => {
      await page.locator('#custom-dialog-container:not(.hidden)').filter({ hasText: 'Variance' }).waitFor();
      await page.waitForTimeout(2500);
      await confirmDialog(page);
    }, '#custom-dialog-container');
    await page.locator('#pos-session-open-btn:not(.hidden)').waitFor();
    await h.note('The session is closed. Any difference between counted and expected cash is recorded for the manager.');
    return `Till closed; counted ${expected.toFixed(2)}`;
  },

  // --- Procurement: request for quotation -----------------------------------
  rfq_quotes: async (page, h, state) => {
    if (!state.vendor?.name || !state.item?.name) throw new Error('Record vendor_setup and item_setup first.');
    const where = state.location?.name;
    await h.open('/#/view/rfq', 'Ask suppliers for prices before ordering: list the items, invite the vendors, record their quotes, award one.');
    await h.step('Choose + New RFQ.', () => page.locator('[data-act-args*="rfq-screen:new"]').first().click(), '[data-act-args*="rfq-screen:new"]');
    await page.locator('#rfq-location').waitFor();
    await h.step(`Deliver to: ${where}.`, () => pick(page, h, '#rfq-location', where.split(' ')[0], where), '#rfq-location');
    await h.step(`Item, picked from the list: ${state.item.name}.`, () => pick(page, h, '#rfq-line-item', 'SOP Raw', state.item.name), '#rfq-line-item');
    await h.step('Quantity: 500. Add the line.', async () => {
      await h.type('#rfq-line-qty', '500');
      await page.locator('#rfq-line-add').click();
      await page.locator('#rfq-lines tbody tr').first().waitFor();
    }, '#rfq-line-qty');
    const saved = await h.step('Create the RFQ. It starts as Draft.', () => h.post('/api/v1/rfq/save', () => page.locator('#rfq-create-btn').click()), '#rfq-create-btn');
    const base = `/api/v1/rfq/${encodeURIComponent(saved.id)}`;
    const detail = page.locator('#rfq-detail');
    await page.locator('#rfq-invite-vendor').waitFor();
    await h.step(`Invite ${state.vendor.name}.`, async () => {
      await pick(page, h, '#rfq-invite-vendor', 'SOP Supply', state.vendor.name);
      await h.post(`${base}/invite`, () => page.locator('#rfq-invite-btn').click());
    }, '#rfq-invite-vendor');
    const vendorRow = detail.locator('tr').filter({ hasText: state.vendor.name }).filter({ has: page.getByRole('button', { name: 'Key reply' }) }).first();
    await vendorRow.waitFor();
    await h.step('Mark the RFQ as Sent once you have sent it to them.', () =>
      h.post(`/api/v1/doc/RFQ/${encodeURIComponent(saved.id)}`, () => detail.getByRole('button', { name: 'Mark as Sent' }).click()));
    await detail.locator('.badge', { hasText: 'Sent' }).first().waitFor();
    await h.step(`${state.vendor.name} replied by phone. Choose Key reply on their row.`, () => vendorRow.getByRole('button', { name: 'Key reply' }).click());
    await page.locator('#quote-vendor').waitFor({ state: 'visible' });
    await h.step('Their price: 18.50 per unit, 7 days, 30 days to pay, valid for a month.', async () => {
      await page.locator('#rfq-quotes tr[data-line] .ql-price').first().fill('18.50');
      await page.locator('#rfq-quotes tr[data-line] .ql-lead').first().fill('7');
      await page.locator('#quote-valid').fill(new Date(Date.now() + 30 * 864e5).toISOString().slice(0, 10));
      await h.type('#quote-lead', '7');
      await h.type('#quote-terms', '30 days');
    }, '#rfq-quotes tr[data-line]');
    await h.step('Record the quote.', () => h.post(`${base}/quote`, () => page.locator('#quote-submit-btn').click()), '#quote-submit-btn');
    const award = detail.getByRole('button', { name: 'Award', exact: true }).first();
    await award.waitFor();
    await h.note('The comparison shows every quote side by side: landed cost, lead time, terms and the vendor\'s track record.');
    await h.step('Award the best quote.', () => award.click());
    await page.locator('#rfq-award-dialog.open #award-submit').waitFor();
    const won = await h.step('Create the purchase order. Other quotes are rejected.', () => h.post(`${base}/award`, () => page.locator('#award-submit').click()), '#award-submit');
    await page.locator('#custom-dialog-container:not(.hidden)').waitFor();
    await h.note(`Purchase order ${won.po_id} is created as a Draft from the quote.`);
    await confirmDialog(page);
    const notice = detail.locator('.notice', { hasText: 'Awarded' }).first();
    await notice.waitFor();
    await notice.evaluate(e => { e.scrollIntoView({ block: 'center' }); e.style.outline = '3px solid #f6c85f'; });
    await h.note('The RFQ is Closed and points to its purchase order. The buyer reviews it and sends it for approval.');
    state.rfq = { id: saved.id, po_id: won.po_id };
    return `RFQ awarded; Draft purchase order ${won.po_id}`;
  },

  // --- Accounts payable: the supplier's bill (recorded as the AP clerk) -----
  // The supplier's bill is keyed on the goods receipt (Stage 94); posting the
  // receipt makes the bill and matches it, so AP finds it Matched and pays it.
  supplier_invoice: async (page, h, state) => {
    if (!state.grn?.invoice_no) throw new Error('Record grn_post first.');
    const invoiceNo = state.grn.invoice_no;
    await h.open('/#/view/vendor-invoices', "The supplier's bill was keyed on the goods receipt. Posting the receipt recorded it here and matched it against the order and the receipt.");
    const row = await showRow(page, h, invoiceNo, `Bill ${invoiceNo} is Matched: it agrees with what was ordered and accepted, both including tax.`);
    await h.step('Pay it. The whole outstanding amount is offered.', async () => {
      await row.locator('[data-vi-pay]').click();
      await page.locator('#custom-dialog-container:not(.hidden)').waitFor();
      await page.waitForTimeout(1500);
      await h.post('/api/v1/procurement/vendor-invoice/pay', () => confirmDialog(page));
    }, `[data-vi-pay]`);
    await page.locator('#custom-dialog-container:not(.hidden)').filter({ hasText: 'Paid' }).waitFor();
    await h.step('The payment is recorded.', async () => { await page.waitForTimeout(1500); await confirmDialog(page); }, '#custom-dialog-container');
    await showRow(page, h, invoiceNo, 'Paid. The GST in the bill went to GST Input Credit, to be claimed back; the rest cleared the goods received.');
    state.vendor_invoice = { number: invoiceNo, amount: state.grn.amount };
    return `Supplier bill ${invoiceNo} paid (${Number(state.grn.amount || 0).toFixed(2)})`;
  },

  // --- Online orders: order desk -> warehouse -> accounts ----------------------
  oms_manual_order: async (page, h, state) => {
    if (!state.item?.name) throw new Error('Needs the item fixture.');
    const customer = `SOP Online Customer ${state.tag}`;
    const ref = `WEB-${slug(state.tag).toUpperCase()}-${Date.now().toString().slice(-5)}`;
    await h.open('/#/view/oms', 'A customer orders by phone. The order desk enters it as a manual order - it goes through the same checks a marketplace order does.');
    await h.step('Choose + New Order.', () => page.locator('[data-act-args*="oms-screen:new"]').first().click(), '[data-act-args*="oms-screen:new"]');
    await page.locator('#mo-customer').waitFor();
    await h.step(`Customer name: ${customer}.`, () => h.type('#mo-customer', customer), '#mo-customer');
    await h.step('Customer phone.', () => h.type('#mo-phone', '9876543210'), '#mo-phone');
    await h.step(`Your own reference for this order: ${ref}. Sending the same reference twice gives back the same order, never a duplicate.`, () => h.type('#mo-ref', ref), '#mo-ref');
    await h.step('Payment: Confirmed (the customer has paid). Cash on delivery also goes straight through; Pending holds the order.', () => page.locator('#mo-payment').selectOption('Confirmed'), '#mo-payment');
    await h.step('Shipping address: street, city, state and PIN code.', async () => {
      await h.type('#mo-address', '12 MG Road');
      await h.type('#mo-city', 'Bengaluru');
      const st = page.locator('#mo-state');
      if (await st.evaluate(e => e.tagName === 'SELECT')) await st.selectOption({ label: 'Karnataka' });
      else await h.type('#mo-state', 'Karnataka');
      await h.type('#mo-pin', '560001');
    }, '#mo-address');
    await h.step(`Scan the item's barcode: the list shows ${state.item.name}.`, () => pickItem(page, h, '#mo-lines-body [data-mo-field="sku"]', state.item), '#mo-lines-body');
    await h.step('Quantity 2, at the agreed price 25.', async () => {
      await h.type('#mo-lines-body [data-mo-field="qty"]', '2');
      await h.type('#mo-lines-body [data-mo-field="unit_price"]', '25');
    }, '#mo-lines-body');
    const created = await h.step('Create the order. You keyed it in, so it is accepted at once: its stock is reserved and it goes to Pick.', () => h.post('/api/v1/orders', () => page.locator('#mo-create').click()), '#mo-create');
    await page.locator('#custom-dialog-container:not(.hidden)').waitFor();
    await page.waitForTimeout(1500);
    await confirmDialog(page);
    await showOrderRow(page, h, created.order_id, 'Released', 'The order is in the queue as Released: the warehouse has its pick work, and it shows its source and your reference.');
    state.oms_order = { id: created.order_id, customer, ref };
    return `Manual order ${ref} created and Released to Pick`;
  },

  // Stage 88.2 retired the Fulfillment screen: a released order is worked on
  // the Order Management steps Pick -> Pack -> Ship. The training business has
  // one courier set up for every pincode (CourierServiceArea SOP-ALL-PIN), so
  // Pack books it; Make manifest and Manifests do the rest.
  fulfillment_dispatch: async (page, h, state) => {
    if (!state.oms_order?.id) throw new Error('Record oms_manual_order first.');
    const o = state.oms_order;
    await h.open('/#/view/oms:pick', 'In the warehouse: a released order waits on Pick, at the location holding its stock.');
    const pickRow = page.locator('#view-root tbody tr').filter({ hasText: o.customer }).filter({ has: page.locator('[data-pick-act="scan"]') }).first();
    await outlineRow(page, h, pickRow, `The pick task for ${o.customer}: how many units to pick and how long it has waited.`);
    await h.step('Choose Pick. The scan panel lists what to pick.', () => pickRow.locator('[data-pick-act="scan"]').click());
    const scanPanel = page.locator('.oms-scan-panel');
    await scanPanel.locator('[data-scan-lines] tbody tr').first().waitFor();
    // The line shows the item's name; a scanner reads its barcode (147.2).
    const sku = state.item.barcode;
    // One scan is one unit: scan until the step offers its next move.
    const scanUntil = async (step, done) => {
      for (let i = 0; i < 8 && !(await page.locator(done).count()); i++) {
        await h.post(`/api/v1/wms/${step}-scan`, async () => {
          await h.type('.oms-scan-panel [data-scan-input]', sku);
          await page.keyboard.press('Enter');
        });
        await page.waitForTimeout(900);
      }
      await page.locator(done).first().waitFor();
    };
    await h.step(`Scan each unit as it comes off the shelf. Here its barcode, ${sku}, is typed into the scan box; the Picked count goes up with each scan.`,
      () => scanUntil('pick', '[data-to-pack]'), '.oms-scan-panel [data-scan-input]');
    await h.step('Every line is picked. Go to Pack.', () => page.locator('[data-to-pack]').click(), '[data-to-pack]');
    await page.locator('.oms-scan-panel', { hasText: 'Packing' }).waitFor();
    await h.step('At the packing bench, scan each unit into the box.', () => scanUntil('pack', '[data-pack-finish]'), '.oms-scan-panel [data-scan-input]');
    await h.step('Weigh the parcel, 0.8 kg, and tick that the bill and documents are in the box.', async () => {
      await h.type('[data-pack-weight]', '0.8');
      await page.locator('[data-pack-docs]').check();
    }, '.oms-pack-finish');
    await h.step('Pack, bill and label: the box is closed, its GST bill is made, and the courier for the delivery pincode is booked.', () =>
      h.post('/api/v1/marketplace/logistics/book', () => page.locator('[data-pack-finish]').click()), '[data-pack-finish]');
    await page.locator('[data-to-ship]').waitFor();
    const done = page.locator('.oms-pack-steps');
    await done.evaluate(e => { e.scrollIntoView({ block: 'center' }); e.style.outline = '3px solid #f6c85f'; e.style.outlineOffset = '3px'; });
    await h.note(`Done: ${(await done.innerText()).split('\n').map(s => s.trim()).filter(Boolean).join(' · ')}. The bill goes in the box.`);
    // A packed parcel joins a manifest only once its label is printed
    // (Stage 35.4.3); opening the label is what records the print.
    await h.step('Print label: the label opens with the courier and the AWB. Print it and stick it on the box.', async () => {
      await page.locator('[data-print-label]').click();
      await page.locator('#shipping-label-modal').waitFor();
      await page.waitForTimeout(1800);
    }, '[data-print-label]');
    await page.locator('#shipping-label-modal .modal-footer .btn-secondary').click();
    await page.locator('#shipping-label-modal').waitFor({ state: 'detached' });
    // Ask 300 split Ship into one page per job: Ship books a courier Pack could
    // not, Make manifest groups booked parcels, Manifests takes the gate pass
    // and the handover, On the way tracks them.
    await h.open('/#/view/oms:manifest', 'Pack already booked the courier, so the parcel waits on Make manifest (Order Management › Fulfilment).');
    const carrier = page.locator('[data-manifest-carrier]').first();
    await carrier.waitFor();
    const made = await h.step('The booked parcels are grouped by courier and location. Make the manifest: the list the courier signs for.', () =>
      h.post('/api/v1/marketplace/logistics/manifest', () => carrier.click()), '[data-manifest-carrier]');
    const mid = made.manifest_id;
    await h.open('/#/view/oms:manifests', `Manifest ${mid} is on Manifests, waiting for its vehicle.`);
    const gp = page.locator(`[data-gp-new="${mid}"]`);
    await gp.waitFor();
    await h.step('Raise the gate pass for the vehicle collecting it: vehicle number, then the driver.', async () => {
      await gp.click();
      await page.locator('#custom-dialog-prompt-input').fill('KA01AB1234');
      await page.waitForTimeout(700);
      await confirmDialog(page);
      await page.locator('#custom-dialog-container:not(.hidden)', { hasText: 'Driver' }).waitFor();
      await page.locator('#custom-dialog-prompt-input').fill('Ravi 9876543210');
      await page.waitForTimeout(700);
      await h.post('/api/v1/oms/gate-passes', () => confirmDialog(page));
    }, `[data-gp-new="${mid}"]`);
    const manifestRow = page.locator('#view-root tr', { has: page.locator(`[data-handover="${mid}"]`) }).first();
    await manifestRow.getByText('Issued').waitFor();
    await outlineRow(page, h, manifestRow, `Manifest ${mid}: its gate pass is Issued to vehicle KA01AB1234.`);
    await h.step('Hand over to the courier as the vehicle leaves. The parcels are dispatched: stock leaves the books and the order moves to Shipped.', async () => {
      await page.locator(`[data-handover="${mid}"]`).click();
      await page.locator('#custom-dialog-container:not(.hidden)').waitFor();
      await page.waitForTimeout(1200);
      await h.post('/api/v1/marketplace/logistics/manifest/handover', () => confirmDialog(page));
    }, `[data-handover="${mid}"]`);
    await h.open('/#/view/oms:tracking', 'Handed over parcels are tracked on On the way.');
    const onTheWay = page.locator('#view-root tr').filter({ hasText: o.customer }).filter({ has: page.locator('[data-track="In-Transit"]') }).first();
    await outlineRow(page, h, onTheWay, 'The parcel is On the way. Mark it In transit and Delivered as the courier reports it.');
    await h.open('/#/view/oms', 'Back in Order Management, the order itself has moved on.');
    // Pack made the order's GST invoice and posted it. SalesInvoice has no
    // sales_order_id filter, so find it in the list rows, which carry the order id.
    const invoices = await page.evaluate(async () => {
      const r = await fetch('/api/v1/doc/SalesInvoice?limit=50', { headers: { Authorization: `Bearer ${localStorage.getItem('erp_token')}` } });
      return r.ok ? r.json() : [];
    });
    const invoice = (Array.isArray(invoices) ? invoices : []).find(v => v.sales_order_id === o.id && v.status !== 'Cancelled');
    if (!invoice) throw new Error(`No sales invoice found for order ${o.id}.`);
    o.invoice_id = invoice.id;
    await showOrderRow(page, h, o.id, 'Shipped', 'Shipped. Its GST invoice was made and posted at Pack; accounts settles it when the customer pays.');
    return `Order ${o.ref} picked, packed, handed to the courier and Shipped`;
  },

  sales_invoice_post: async (page, h, state) => {
    if (!state.oms_order?.id) throw new Error('Record fulfillment_dispatch first.');
    if (!state.oms_order.invoice_id) throw new Error('Record fulfillment_dispatch again: it finds the order\'s invoice.');
    const invoiceId = state.oms_order.invoice_id;
    await h.open('/#/view/sales-invoices', 'Accounts: the shipped order\'s invoice was made and posted at Pack.');
    // The row shows the invoice number; its status cell carries the id.
    const row = () => page.locator('#view-root tbody tr', { has: page.locator(`[data-einv-id="${invoiceId}"]`) }).first();
    await outlineRow(page, h, row(), 'Approved: billed for what went in the box, with its GST, and ageing as a receivable.');
    await h.step('When the customer\'s payment arrives, Settle it. The whole amount owed is offered.', async () => {
      await row().locator(`[data-si-settle="${invoiceId}"]`).click();
      await page.locator('#custom-dialog-container:not(.hidden)').waitFor();
      await page.waitForTimeout(1200);
      await h.post(`/api/v1/finance/sales-invoice/${encodeURIComponent(invoiceId)}/settle`, () => confirmDialog(page));
    });
    // The receipt is confirmed in its own alert; the list reloads once it is closed.
    await h.step('The receipt is recorded: the invoice is fully settled.', async () => {
      await page.locator('#custom-dialog-container:not(.hidden) #custom-dialog-ok-btn').waitFor();
      await page.waitForTimeout(1500);
      await confirmDialog(page);
    });
    await row().getByText('Paid').waitFor();
    await outlineRow(page, h, row(), 'Paid. The order is complete from order desk to cash.');
    return `Invoice for order ${state.oms_order.ref} settled`;
  },

  // --- Finance: a manual journal (accountant raises, controller approves) --
  jv_create: async (page, h, state) => {
    const narration = `Accrue October salaries ${state.tag}`;
    await h.open('/#/view/journal-vouchers', 'Month end: salaries for October are owed but not paid until next month. Record the cost now with a journal voucher.');
    const newJv = '[data-act-args*="jv-screen:new"]';
    await h.step('Choose + New Journal Voucher.', () => page.locator(newJv).first().click(), newJv);
    await page.locator('#jv-lines-body tr').first().waitFor();
    await h.step(`Narration - say what the entry is for: ${narration}.`, () => h.type('#jv-narration', narration), '#jv-narration');
    const line = (i, field) => `#jv-lines-body [data-jv-line="${i}"][data-jv-field="${field}"]`;
    await h.step('Line 1: debit 5500 Salary Expense, 45,000.', async () => {
      await h.type(line(0, 'account'), '5500');
      await h.type(line(0, 'debit'), '45000');
    }, '#jv-lines-body');
    await h.step('Line 2: credit 2400 Salary Payable, 45,000. The account name appears under each code.', async () => {
      await h.type(line(1, 'account'), '2400');
      await h.type(line(1, 'credit'), '45000');
    }, '#jv-lines-body');
    await h.step('Debits equal credits - the voucher shows Balanced.', async () => { await page.locator('#jv-balance-note .badge-success').waitFor(); }, '#jv-balance-note');
    const created = await h.step('Save as Draft.', () => h.post('/api/v1/finance/journal-voucher', () => page.locator('#jv-save-btn').click()), '#jv-save-btn');
    await page.locator('#view-root tbody tr').filter({ hasText: narration }).first().waitFor();
    const row = () => page.locator('#view-root tbody tr').filter({ hasText: narration }).first();
    await showRow(page, h, narration, 'Draft: nothing is posted yet.');
    await h.step('Submit it for approval. A second person must approve before it reaches the ledger.', () =>
      h.post('/api/v1/approval/submit', () => row().getByRole('button', { name: 'Submit for Approval' }).click()));
    await showRow(page, h, narration, 'Pending Approval: the controller sees it on their Approvals screen.');
    state.jv = { id: created.id, narration };
    return `Journal voucher saved and submitted: ${narration}`;
  },

  jv_approve: async (page, h, state) => {
    if (!state.jv?.id) throw new Error('Record jv_create first.');
    await h.open('/#/view/approvals', 'The controller signs in with their own account. The voucher is waiting in their approval queue.');
    const row = page.locator('#inbox-approvals tbody tr').filter({ has: page.locator(`[data-act-args*="${state.jv.id}"]`) }).first();
    await row.waitFor();
    await h.step('Check the voucher in the queue: who raised it and the amount.', async () => {
      await row.evaluate(e => { e.scrollIntoView({ block: 'center' }); e.style.outline = '3px solid #f6c85f'; });
    });
    await h.step('Approve. The person who raised a voucher can never approve it.', async () => {
      const reply = await h.post('/api/v1/approval/decide', () => row.getByRole('button', { name: 'Approve' }).click());
      if (reply.decision !== 'Approved') throw new Error('JV approval did not complete.');
    });
    await h.open('/#/view/journal-vouchers', 'Approval posted the voucher to the ledger.');
    await showRow(page, h, state.jv.narration, 'Posted. If it was wrong, Reverse creates the mirror entry - nothing is ever edited after posting.');
    return `Journal voucher approved and posted: ${state.jv.narration}`;
  },

  // --- Period close (ask 472.3) --------------------------------------------
  // The accountant closes last month: five close tasks, each owned and signed
  // off with evidence, then Close. Postings dated in a closed month are refused.
  period_close: async (page, h, state) => {
    const now = new Date();
    const first = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth() - 1, 1));
    const last = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), 0));
    const iso = d => d.toISOString().slice(0, 10);
    const name = first.toLocaleString('en-GB', { month: 'short', year: 'numeric', timeZone: 'UTC' });
    const me = await page.evaluate(() => localStorage.getItem('erp_username'));
    await h.open('/#/view/finance:periods', 'Month end: the accountant closes last month (Financial Accounting, Accounting Periods).');
    await openNew(page, h, 'fin-periods', 'New Period');
    await h.step(`Name it ${name}, from ${iso(first)} to ${iso(last)}.`, async () => {
      await h.type('#period-name', name);
      await page.locator('#period-start').fill(iso(first));
      await page.locator('#period-end').fill(iso(last));
      await page.waitForTimeout(600);
    }, '#period-name');
    await h.step('Create Period.', () => h.post('/api/v1/finance/periods', () => page.locator('#period-create-btn').click()), '#period-create-btn');
    const row = page.locator('#view-root tbody tr').filter({ hasText: name }).first();
    await row.waitFor();
    await h.step('Choose Close tasks: the five checks every month-end needs.', () => row.locator('[data-close-board]').click(), '[data-close-board]');
    await page.locator('#close-board-back').waitFor();
    const tasks = page.locator('tr[data-task]');
    const count = await tasks.count();
    for (let i = 0; i < count; i++) {
      const task = page.locator('tr[data-task]').nth(i);
      const key = await task.getAttribute('data-task');
      const title = (await task.locator('b').first().innerText()).trim();
      const owner = page.locator(`tr[data-task="${key}"] [data-owner-input]`);
      const signOff = async () => {
        await owner.fill(me);
        await owner.press('Escape');
        await page.locator(`tr[data-task="${key}"] [data-assign]`).click();
        await page.locator(`tr[data-task="${key}"] [data-sign]`).waitFor();
        await page.locator(`tr[data-task="${key}"] [data-sign]`).click();
        const form = page.locator(`tr[data-sign-form="${key}"]`);
        await form.locator('[data-sign-evidence]').fill(`Checked for ${name}: ${title.toLowerCase()} is complete.`);
        await form.locator('[data-sign-submit]').click();
        await page.locator(`tr[data-task="${key}"]`).getByText('by ' + me).waitFor();
      };
      if (i === 0) {
        await h.step(`Each task has an owner. Assign "${title}" to yourself (${me}); its live check shows whether the system agrees.`, async () => {
          await h.type(`tr[data-task="${key}"] [data-owner-input]`, me);
          await owner.press('Escape');
          await page.locator(`tr[data-task="${key}"] [data-assign]`).click();
          await page.locator(`tr[data-task="${key}"] [data-sign]`).waitFor();
        }, `tr[data-task="${key}"]`);
        await h.step('Sign off: say what you checked and what it showed. The evidence stays with the period.', async () => {
          await page.locator(`tr[data-task="${key}"] [data-sign]`).click();
          const form = page.locator(`tr[data-sign-form="${key}"]`);
          await form.locator('[data-sign-evidence]').pressSequentially(`Checked for ${name}: ${title.toLowerCase()} is complete.`, { delay: 25 });
          await page.waitForTimeout(500);
          await form.locator('[data-sign-submit]').click();
          await page.locator(`tr[data-task="${key}"]`).getByText('by ' + me).waitFor();
        }, `tr[data-sign-form="${key}"]`);
      } else if (i === 1) {
        await h.step(`Sign off the other ${count - 1} tasks the same way, each by its own owner.`, signOff, '#close-board-actions');
      } else {
        await signOff();
      }
    }
    const close = page.locator('#close-board-actions .btn-primary', { hasText: 'Close period' });
    await page.waitForFunction(() => { const b = [...document.querySelectorAll('#close-board-actions .btn-primary')].find(x => /Close period/.test(x.textContent)); return b && !b.disabled; });
    await h.step(`Every task is signed. Close period: postings dated in ${name} are refused from now on.`, async () => {
      await close.click();
      await page.locator('#custom-dialog-container:not(.hidden)').waitFor();
      await page.waitForTimeout(1500);
      await confirmDialog(page);
      // A month whose live checks fail closes only with a typed reason (162.12).
      const reason = page.locator('#custom-dialog-container:not(.hidden) #custom-dialog-prompt-input');
      if (await reason.waitFor({ timeout: 6000 }).then(() => true, () => false)) {
        await reason.fill('Training month: the checks were reviewed by the accountant');
        await page.waitForTimeout(700);
        await confirmDialog(page);
      }
    }, '#close-board-actions');
    await page.locator('#view-root .badge', { hasText: 'Closed' }).first().waitFor();
    await page.waitForTimeout(1200);
    await h.note(`${name} is Closed, with who closed it and when. Reopening needs a reason and a second person's approval.`);
    return `Period ${name} closed after five signed close tasks`;
  },

  // --- Bank reconciliation (ask 472.3) --------------------------------------
  // The bank account points at the ledger account payments post to (1100,
  // Cash/Bank); its statement lines are matched against those postings.
  bank_account_setup: async (page, h, state) => {
    const name = `Training Bank ${state.tag}`;
    await h.open('/#/view/bank-reconciliation', 'Bank reconciliation starts from the bank account (Financial Accounting, Bank Reconciliation).');
    await h.step('Choose Manage Bank Accounts.', () => page.locator('#bank-recon-manage-accounts-btn').click(), '#bank-recon-manage-accounts-btn');
    await h.step('Choose New Bank Account.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    const fields = [['bank_name', name, 'Bank name'], ['account_number', '50100012345678', 'Account number'], ['ifsc_code', 'HDFC0001234', 'IFSC'], ['branch', 'Bengaluru Main', 'Branch']];
    for (const [field, value, label] of fields) await h.step(`${label}: ${value}.`, () => h.type(`#dyn-field-BankAccount-${field}`, value), `#dyn-field-BankAccount-${field}`);
    await h.step('GL Account Code: 1100, Cash/Bank, the ledger account its payments post to.', () => h.type('#dyn-field-BankAccount-gl_account_code', '1100'), '#dyn-field-BankAccount-gl_account_code');
    const status = page.locator('#dyn-field-BankAccount-status');
    if (await status.count()) await status.selectOption({ label: 'Active' });
    const reply = await h.step('Save.', () => h.saveDoc('BankAccount'), '#dynamic-modal-form button[type="submit"]');
    await showRow(page, h, name, `${name} is saved against ledger account 1100.`);
    state.bank = { id: reply.id, name };
    return `Bank account ${name} saved`;
  },

  bank_statement_import: async (page, h, state) => {
    if (!state.bank?.id) throw new Error('Record bank_account_setup first.');
    // The bank's statement, as a CSV in the import template's columns: the
    // supplier payment, a customer receipt and a bank charge nobody booked.
    const today = new Date().toISOString().slice(0, 10);
    const csv = path.join(fixtureDir(), 'bank-statement.csv');
    fs.writeFileSync(csv, ['bank_account,txn_date,description,reference_number,amount,dr_cr',
      `${state.bank.id},${today},NEFT to ${state.vendor?.name || 'supplier'},NEFT${today.replaceAll('-', '')}01,1000,Debit`,
      `${state.bank.id},${today},UPI from customer,UPI${today.replaceAll('-', '')}02,50,Credit`,
      `${state.bank.id},${today},Bank charges,CHG${today.replaceAll('-', '')}03,118,Debit`].join('\n') + '\n');
    await h.open('/#/view/bank-reconciliation', 'Bring in the bank statement: download it from the bank as CSV.');
    await h.step('Choose Statement Lines / Import CSV.', () => page.locator('#bank-recon-manage-lines-btn').click(), '#bank-recon-manage-lines-btn');
    await h.step('Choose Bulk Import. Download Template gives the columns; fill them from the statement.', () => page.locator('#doc-import-button').click(), '#doc-import-button');
    await page.locator('#import-file-input').waitFor({ state: 'attached' });
    await h.step('Choose the statement file.', () => page.locator('#import-file-input').setInputFiles(csv), '#import-file-input');
    await h.step('Preview first: it checks every row and writes nothing.', async () => {
      await page.locator('[data-act="handleBulkImportPreview"]').click();
      await page.locator('#import-result-summary:not(.hidden)').waitFor();
      await page.waitForTimeout(2200);
    }, '#import-result-summary');
    await h.step('Import the three lines.', async () => {
      await page.locator('#import-modal-form button[type="submit"]').click();
      await page.waitForTimeout(2500);
    }, '#import-modal-form button[type="submit"]');
    await page.locator('[data-act="closeImportModal"]').first().click().catch(() => {});
    await page.waitForTimeout(1000);
    await showRow(page, h, 'Bank charges', 'The three statement lines are in, each Unmatched.');
    return 'Three statement lines imported';
  },

  bank_reconcile: async (page, h, state) => {
    if (!state.bank?.id) throw new Error('Record bank_account_setup first.');
    await h.open('/#/view/bank-reconciliation', 'Now match the statement against the books.');
    await h.step(`Pick the bank account, ${state.bank.name}.`, async () => {
      await page.locator('#bank-recon-account').selectOption(state.bank.id);
      await page.waitForTimeout(1500);
    }, '#bank-recon-account');
    await h.step('Exact match: each line meets a posting of the same amount and direction within 3 days.', async () => {
      await h.post('/api/v1/finance/bank-reconcile', () => page.locator('#bank-recon-btn').click());
      await page.waitForTimeout(2000);
    }, '#bank-recon-btn');
    await page.locator('#bank-recon-workbench').evaluate(e => { e.scrollIntoView({ block: 'start' }); e.style.outline = '3px solid #f6c85f'; });
    await page.waitForTimeout(1200);
    await h.note('The supplier payment and the customer receipt are matched. The bank charge is still open: nobody booked it yet, so book it with a journal voucher, then match again.');
    return 'Bank statement matched: two lines matched, the bank charge left open';
  },

  // --- Stock: bins, putaway and moving stock between bins -----------------
  bin_second_setup: async (page, h, state) => {
    if (!state.zone || !state.location?.name) throw new Error('Record bin_zone_setup first.');
    const bin = `SOP-B1-${slug(state.tag).toUpperCase()}`;
    await h.open('/#/setup/Bin', 'Add a second bin in the same zone - the one the stock will move to.');
    await h.step('Choose New Bin.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    await h.step(`Bin code: ${bin}.`, () => h.type('#dyn-field-Bin-bin_code', bin), '#dyn-field-Bin-bin_code');
    await h.step(`Warehouse, by name: ${state.location.name}.`,
      () => page.locator('#dyn-field-Bin-location').selectOption({ label: state.location.name }), '#dyn-field-Bin-location');
    await h.step(`Zone: pick the existing ${state.zone}.`, () => pick(page, h, '#dyn-field-Bin-zone', state.zone.split(' ')[0], state.zone), '#dyn-field-Bin-zone');
    await h.step('Save the bin.', () => h.saveDoc('Bin'), '#dynamic-modal-form button[type="submit"]');
    await showRow(page, h, bin, `Bin ${bin} is ready.`);
    state.bin2 = bin;
    return `Second bin ${bin} saved`;
  },

  putaway_stock: async (page, h, state) => {
    if (!state.bin || !state.item?.name) throw new Error('Needs the bin and item fixtures.');
    await h.open('/#/view/putaway', 'Received stock sits at the warehouse until it is put away into a bin. Record where it went.');
    await h.step(`Bin: ${state.bin}.`, () => pick(page, h, '#putaway-bin', state.bin.slice(0, 6), state.bin), '#putaway-bin');
    await h.step(`Item: scan its barcode. The list shows ${state.item.name}.`, () => pickItem(page, h, '#putaway-sku', state.item), '#putaway-sku');
    await h.step('Quantity: 30.', () => h.type('#putaway-qty', '30'), '#putaway-qty');
    await h.step('Put Away.', () => h.post('/api/v1/wms/putaway', () => page.locator('#putaway-submit-btn').click()), '#putaway-submit-btn');
    // A success toast repeats what went where; the form clears for the next scan.
    await page.locator('#toast-container .toast-success').first().waitFor();
    await h.step('The confirmation repeats what went where, and the form clears for the next scan.', () => page.waitForTimeout(2200), '#toast-container');
    await h.note(`30 of ${state.item.name} are now recorded in bin ${state.bin}.`);
    return `30 units put away into ${state.bin}`;
  },

  location_movement: async (page, h, state) => {
    if (!state.bin || !state.bin2) throw new Error('Record bin_second_setup and putaway_stock first.');
    await h.open('/#/view/location-movement', 'Re-slot stock inside the warehouse: move part of a bin to another bin. The stock stays at the same location.');
    await openNew(page, h, 'locmove-screen', 'New Movement');
    await h.step(`Pick the warehouse by name: ${state.location.name}.`, () => pick(page, h, '#locmove-location', state.location.name.split(' ')[0], state.location.name), '#locmove-location');
    await page.locator('#locmove-result tbody tr').first().waitFor();
    const fromRow = page.locator('#locmove-result tbody tr').filter({ hasText: state.bin }).filter({ hasText: state.item.name }).first();
    await fromRow.waitFor();
    await h.step(`Every bin with stock is listed. Choose Move on ${state.bin}.`, () => fromRow.getByRole('button', { name: 'Move' }).click(), '#locmove-result');
    await page.locator('#locmove-form:not(.hidden)').waitFor();
    await h.step('Quantity to move: 12.', () => h.type('#locmove-qty', '12'), '#locmove-qty');
    await h.step(`To bin: ${state.bin2} - only bins at this warehouse are offered.`, async () => {
      await page.locator('#locmove-to-bin').click();
      await page.waitForTimeout(900);
      await page.locator('.typeahead-menu .typeahead-item').filter({ hasText: state.bin2 }).first().click();
    }, '#locmove-to-bin');
    await h.step('Reason, for the record.', () => h.type('#locmove-reason', 'Re-slot fast mover near packing'), '#locmove-reason');
    await h.step('Move Stock.', () => h.post('/api/v1/wms/bin-move', () => page.locator('#locmove-submit-btn').click()), '#locmove-submit-btn');
    // The screen returns to the movement history, the move on top.
    const moved = page.locator('#locmove-history tbody tr').filter({ hasText: state.bin }).filter({ hasText: state.bin2 }).first();
    await moved.waitFor();
    await outlineRow(page, h, moved, `The move is on top of the history: 12 units from ${state.bin} to ${state.bin2}, with the reason. Both bins are on the stock ledger record.`);
    return `12 units moved from ${state.bin} to ${state.bin2}`;
  },

  // --- Stock correction: a stock adjustment (ask 472.3) --------------------
  // Two units found damaged at the warehouse come off the books with a reason;
  // Preview shows before / after and the ledger entry before anything is saved.
  stock_adjustment: async (page, h, state) => {
    if (!state.item?.barcode) throw new Error('Record item_setup and grn_post first.');
    await h.open('/#/view/inventory:adjustments', 'Stock found damaged or missing comes off the books with a stock adjustment (Inventory, Stock Adjustment).');
    await openNew(page, h, 'adj-screen', 'New Stock Adjustment');
    const first = state.location.name.split(' ')[0];
    await h.step(`Store: the warehouse, ${state.location.name}.`, () => pick(page, h, '#adj-store', first, state.location.name), '#adj-store');
    await h.step('Loss class: Damage. It books through its own ledger account.', () => page.locator('#adj-loss').selectOption('Damage'), '#adj-loss');
    await h.step('Note what happened.', () => h.type('#adj-note', 'Two units crushed in the cold room'), '#adj-note');
    await h.step(`Add the item: scan or type its barcode, ${state.item.barcode}.`, () => pickItem(page, h, '[data-adj-add-input]', state.item), '[data-adj-add-input]');
    await page.locator('[data-adj-qty="0"]').waitFor();
    await h.step('Change: -2. A minus takes stock off; a plus adds it.', () => h.type('[data-adj-qty="0"]', '-2'), '[data-adj-qty="0"]');
    await h.step('Pick the reason.', async () => {
      const sel = page.locator('[data-adj-reason="0"]');
      const value = await sel.locator('option').evaluateAll(os => (os.find(o => /damage/i.test(o.textContent)) || os.find(o => o.value) || {}).value);
      await sel.selectOption(value);
    }, '[data-adj-reason="0"]');
    await h.step('Preview: stock before and after, its value, and the ledger entry it will book.', async () => {
      await h.post('/api/v1/inventory/adjustments/preview', () => page.locator('[data-adj-preview-btn]').click());
      await page.locator('[data-adj-preview] table').waitFor();
      await page.locator('[data-adj-preview]').evaluate(e => { e.scrollIntoView({ block: 'center' }); e.style.outline = '3px solid #f6c85f'; });
      await page.waitForTimeout(2500);
    }, '[data-adj-preview]');
    const saved = await h.step('Save adjustment.', () => h.post('/api/v1/inventory/adjustments', () => page.locator('[data-adj-save]').click()), '[data-adj-save]');
    const number = saved.number || saved.id;
    const row = page.locator('#view-root tbody tr').filter({ hasText: number }).first();
    await row.waitFor();
    await outlineRow(page, h, row, saved.status === 'Posted'
      ? `${number} is Posted: two units and their value are off the books. Reverse undoes it with a reason.`
      : `${number} waits for approval and posts once approved.`);
    state.adjustment = { number, status: saved.status };
    return `Stock adjustment ${number} ${saved.status || 'saved'}: -2 ${state.item.name}`;
  },

  // --- Stock hold: hold stock for a quality check, then release it (472.3) --
  hold_code_setup: async (page, h, state) => {
    const description = `Waiting for a quality check ${state.tag}`;
    await h.open('/#/setup/HoldCode', 'A hold code says why stock is held. Set each one up once (Setup, Hold Code).');
    await h.step('Choose New Hold Code. The system gives it its code.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    await h.step(`Description: ${description}.`, () => h.type('#dyn-field-HoldCode-description', description), '#dyn-field-HoldCode-description');
    await h.step('Category: Quality.', () => page.locator('#dyn-field-HoldCode-category').selectOption({ label: 'Quality' }), '#dyn-field-HoldCode-category');
    const status = page.locator('#dyn-field-HoldCode-status');
    if (await status.count()) await status.selectOption({ label: 'Active' });
    const reply = await h.step('Save.', () => h.saveDoc('HoldCode'), '#dynamic-modal-form button[type="submit"]');
    const code = reply.id || reply.code;
    if (!code) throw new Error('The hold code has no code.');
    await showRow(page, h, description, `Hold code ${code} is saved and Active.`);
    state.hold_code = code;
    return `Hold code ${code} saved`;
  },

  hold_place: async (page, h, state) => {
    if (!state.hold_code) throw new Error('Record hold_code_setup first.');
    await h.open('/#/view/place-hold', 'Stock waiting for a quality check is held, so nobody can sell, pick or move it (Inventory, Place Hold).');
    await h.step(`Hold code: ${state.hold_code}.`, () => pick(page, h, '#hold-code', state.hold_code.slice(0, 3), state.hold_code), '#hold-code');
    await h.step(`Item: scan or type its barcode, ${state.item.barcode}.`, () => pickItem(page, h, '#hold-sku', state.item), '#hold-sku');
    await h.step(`Location: ${state.location.name}.`, () => pick(page, h, '#hold-location', state.location.name.split(' ')[0], state.location.name), '#hold-location');
    await h.step('Quantity: 3, and the reason.', async () => {
      await h.type('#hold-qty', '3');
      await h.type('#hold-reason', 'Supplier flagged a bad batch');
      await page.waitForTimeout(1200); // what the hold does to availability shows under the form
    }, '#hold-qty');
    const saved = await h.step('Place Hold.', () => h.post('/api/v1/wms/hold/place', () => page.locator('#hold-submit-btn').click()), '#hold-submit-btn');
    await page.locator('#custom-dialog-container:not(.hidden)', { hasText: 'Placed hold' }).waitFor();
    await page.waitForTimeout(2000);
    await confirmDialog(page);
    await page.locator('#hold-result').evaluate(e => { e.scrollIntoView({ block: 'center' }); e.style.outline = '3px solid #f6c85f'; });
    await h.note('The hold is placed: those 3 units are no longer available to sell, pick or move until it is released.');
    state.hold = { id: saved.id };
    if (!state.hold.id) throw new Error('The hold has no id.');
    return `3 units of ${state.item.name} on hold`;
  },

  hold_release: async (page, h, state) => {
    if (!state.hold?.id) throw new Error('Record hold_place first.');
    await h.open('/#/setup/HoldReleaseRequest', 'The check passed. Ask for the hold to be released (Inventory, Hold Release Requests).');
    await h.step('Choose New Hold Release Request.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    await h.step('Hold Reference: pick the hold just placed.', () => page.locator('#dyn-field-HoldReleaseRequest-hold_id').selectOption({ value: state.hold.id }), '#dyn-field-HoldReleaseRequest-hold_id');
    await h.step('Release reason.', () => h.type('#dyn-field-HoldReleaseRequest-reason', 'Quality check passed'), '#dyn-field-HoldReleaseRequest-reason');
    const reply = await h.step('Save.', () => h.saveDoc('HoldReleaseRequest'), '#dynamic-modal-form button[type="submit"]');
    const submit = page.locator(`[data-doc-action="submit-document"][data-doc-id="${reply.id}"]`);
    await submit.waitFor();
    await h.step('Submit it for approval: a store manager releases a hold, not the person who asks.', () =>
      h.post('/api/v1/approval/submit', () => submit.click()), `[data-doc-id="${reply.id}"]`);
    await page.waitForTimeout(1200);
    // Once sent, the row has no buttons carrying its id; it shows the hold instead.
    await showRow(page, h, state.hold.id, 'Pending Approval: it waits on the store manager\'s Approvals.');
    state.hold.release = reply.id;
    return `Release of the hold on ${state.item.name} sent for approval`;
  },

  hold_release_approve: async (page, h, state) => {
    if (!state.hold?.release) throw new Error('Record hold_release first.');
    await h.open('/#/view/approvals', 'The store manager signs in with their own account. The release request is in their approval queue.');
    const row = page.locator('#inbox-approvals tbody tr').filter({ has: page.locator(`[data-act-args*="${state.hold.release}"]`) }).first();
    await row.waitFor();
    await outlineRow(page, h, row, 'The request: which hold and why.');
    await h.step('Approve. The hold is released and the units can be sold, picked and moved again.', async () => {
      const reply = await h.post('/api/v1/approval/decide', () => row.getByRole('button', { name: 'Approve' }).click());
      if (reply.decision && reply.decision !== 'Approved') throw new Error('Release approval did not complete.');
    });
    await page.waitForTimeout(1200);
    await h.open('/#/setup/Hold', 'Inventory, Holds: the hold now shows Released.');
    // The holds list shows the hold code, not the hold id; its row checkbox carries the id.
    await outlineRow(page, h, page.locator('#view-root tbody tr').filter({ has: page.locator(`[data-pim-doc-id="${state.hold.id}"]`) }).first(), 'Released: the stock is available again.');
    return `Hold on ${state.item.name} released by a second person`;
  },

  // --- Offers: a product group, an offer on it, and the till applying it ----
  product_group_setup: async (page, h, state) => {
    if (!state.item?.name) throw new Error('Needs the item fixture.');
    const group = `SOP Festive Range ${state.tag}`;
    await h.open('/#/setup/PIMProductGroup', 'A product group is a named set of products - the target for an offer, a bulk edit or an export.');
    await h.step('Choose New Product Group.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    const f = n => `#dyn-field-PIMProductGroup-${n}`;
    if (await page.locator(f('code')).count() && await page.locator(f('code')).isEditable()) {
      await h.step('Give it a short code.', () => h.type(f('code'), `FEST-${slug(state.tag).toUpperCase()}`), f('code'));
    }
    await h.step(`Name: ${group}.`, () => h.type(f('name'), group), f('name'));
    await h.step('Type: Static - you choose the products. (Dynamic follows rules instead.)', () => page.locator(f('group_type')).selectOption('Static'), f('group_type'));
    await h.step(`Add a product line and scan the item's barcode: ${state.item.name}.`, async () => {
      await page.locator('#dynamic-modal .json-line-add').first().click();
      await pickItem(page, h, '#dynamic-modal [data-line-key="item_code"]', state.item);
    }, '#dynamic-modal .json-line-editor');
    if (await page.locator(f('status')).count()) await page.locator(f('status')).selectOption('Active');
    const reply = await h.step('Save the group.', () => h.saveDoc('PIMProductGroup'), '#dynamic-modal-form button[type="submit"]');
    await showRow(page, h, group, `${group} holds the products chosen for the promotion.`);
    state.product_group = { name: group, id: reply.id };
    return `Product group saved: ${group}`;
  },

  offer_setup: async (page, h, state) => {
    if (!state.product_group?.name) throw new Error('Record product_group_setup first.');
    const offer = `Festive 10% ${state.tag}`;
    const coupon = `FEST${slug(state.tag).toUpperCase()}`;
    await h.open('/#/setup/Offer', 'Offers are records, not code: create one and every till applies it on the next sale.');
    await h.step('Choose New Offer.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    const f = n => `#dyn-field-Offer-${n}`;
    await h.step(`Name: ${offer}.`, () => h.type(f('name'), offer), f('name'));
    await h.step('Offer type: Percentage Off.', () => page.locator(f('offer_type')).selectOption('Percentage Off'), f('offer_type'));
    await h.step('Applies to: Product Group. The Scope Value box turns into a group picker.', () => page.locator(f('scope')).selectOption('Product Group'), f('scope'));
    await h.step(`Pick the group: ${state.product_group.name}.`, async () => {
      await page.locator(f('scope_value')).click();
      await page.waitForTimeout(900);
      await page.locator('.typeahead-menu .typeahead-item').filter({ hasText: state.product_group.name }).first().click();
    }, f('scope_value'));
    await h.step('Discount: 10 percent.', () => h.type(f('discount_pct'), '10'), f('discount_pct'));
    await h.step(`Coupon code: ${coupon} - the offer applies only when the cashier enters it.`, () => h.type(f('coupon_code'), coupon), f('coupon_code'));
    await h.step('Stackable: No. Status: Active.', async () => {
      await page.locator(f('stackable')).selectOption('No');
      await page.locator(f('status')).selectOption('Active');
    }, f('status'));
    await h.step('Save the offer.', () => h.saveDoc('Offer'), '#dynamic-modal-form button[type="submit"]');
    await showRow(page, h, offer, 'The offer is live at every till.');
    state.offer = { name: offer, coupon };
    return `Offer ${offer} live for ${state.product_group.name} with coupon ${coupon}`;
  },

  pos_sale_coupon: async (page, h, state) => {
    if (!state.offer?.coupon) throw new Error('Record offer_setup first.');
    await h.open('/#/view/pos', 'A customer brings the festive coupon. Ring up the sale and apply it.');
    await chooseShop(page, h, state);
    // The shift chapter ends with the till closed, so this sale opens a new session first.
    await page.locator('#pos-session-close-btn:not(.hidden), #pos-session-open-btn:not(.hidden)').first().waitFor();
    if (await page.locator('#pos-session-open-btn:not(.hidden)').count()) {
      await h.step('The till is closed: open the session with the 2,000 float first.', async () => {
        await page.locator('#pos-session-open-btn').click();
        await page.locator('#custom-dialog-prompt-input').fill('2000');
        await h.post('/api/v1/pos/session/open', () => confirmDialog(page));
      }, '#pos-session-open-btn');
      state.float = 2000;
      state.sales_cash = 0;
    }
    await page.locator('#pos-session-close-btn:not(.hidden)').waitFor();
    await h.step('Scan or search the item and press Enter.', async () => {
      await h.type('#pos-sku-input', 'SOP Raw');
      await page.keyboard.press('Enter');
      await page.locator('#pos-search-results .pos-result-row, #pos-cart-body tr').first().waitFor();
    }, '#pos-sku-input');
    const list = page.locator('#pos-search-results .pos-result-row').filter({ hasText: state.item.name });
    if (await list.count()) await h.step(`Pick ${state.item.name}.`, () => list.first().click(), '#pos-search-results');
    await page.locator('#pos-cart-body tr').first().waitFor();
    await h.step('No mobile number given: choose Walk-in.',
      () => h.post('/api/v1/pos/walk-in-customer', () => page.locator('#pos-customer-walkin-btn').click()), '#pos-customer-walkin-btn');
    await page.waitForTimeout(1500);
    const before = Number((await page.locator('#pos-cart-total').innerText()).replace(/[^0-9.]/g, '')) || 0;
    await h.step(`Type the coupon code: ${state.offer.coupon}.`, async () => {
      await h.type('#pos-coupon-code', state.offer.coupon);
      await page.locator('#pos-coupon-code').press('Tab');
      await page.locator('#pos-offers-row:not(.hidden)').filter({ hasText: state.offer.name }).waitFor();
      await page.waitForTimeout(1200);
    }, '#pos-coupon-code');
    const total = Number((await page.locator('#pos-cart-total').innerText()).replace(/[^0-9.]/g, '')) || 0;
    await h.step(`The offer appears in the Savings panel under the items, by name, with what it took off: ${before.toFixed(2)} becomes ${total.toFixed(2)}.`, async () => {}, '#pos-offers-row');
    await payCash(page, h, total, 'Complete the sale. The server works the discount out again, so the till cannot inflate it.');
    await page.locator('#pos-completed-sale:not(.hidden)').waitFor().catch(() => {});
    await h.note('Sale complete with the festive discount applied.');
    state.sales_cash = (state.sales_cash || 0) + total;
    return `Coupon ${state.offer.coupon} applied: ${before.toFixed(2)} -> ${total.toFixed(2)}`;
  },

  // --- Loyalty: earn and redeem points at the till (ask 472.2) -------------
  // The shipped rules (Settings, Loyalty): 1 point for every 100 spent, 1
  // point is 1 off, no one-time code, and a manager only from 500 off.
  // A cashier's shipped role reads customers but does not add them, so the
  // member is registered first, by the store manager or CRM.
  loyalty_member: async (page, h, state) => {
    const phone = '98450' + String(Date.now()).slice(-5);
    const name = `SOP Member ${state.tag}`;
    await h.open('/#/setup/Customer', 'A customer joins the loyalty programme: register them once, with their mobile number.');
    await h.step('Choose New Customer.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    await h.step(`Name: ${name}.`, () => h.type('#dyn-field-Customer-name', name), '#dyn-field-Customer-name');
    await h.step(`Mobile: ${phone}. The till finds the customer by it.`, () => h.type('#dyn-field-Customer-phone', phone), '#dyn-field-Customer-phone');
    const reply = await h.step('Save the customer.', () => h.saveDoc('Customer'), '#dynamic-modal-form button[type="submit"]');
    await showRow(page, h, name, `${name} is saved with their mobile, and starts with no points.`);
    state.member = { id: reply.id || reply.code || '', name, phone };
    if (!state.member.id) throw new Error('The new customer has no code.');
    return `Customer ${name} registered with mobile ${phone}`;
  },

  loyalty_earn: async (page, h, state) => {
    if (!state.member?.phone) throw new Error('Record loyalty_member first.');
    const m = state.member;
    await h.open('/#/view/pos', 'A member gives their mobile number at the till, so the bill earns loyalty points for them.');
    await chooseShop(page, h, state);
    await openTill(page, h, state);
    await addSOPItem(page, h, state);
    await h.step('They take 8: type 8 in the quantity box.', async () => {
      const qty = page.locator('#pos-cart-body tr input[type="number"]').first();
      await qty.fill('8');
      await qty.press('Tab');
      await page.waitForTimeout(1500);
    }, '#pos-cart-body');
    await findMember(page, h, m);
    const total = Number((await page.locator('#pos-cart-total').innerText()).replace(/[^0-9.]/g, '')) || 0;
    const points = Math.floor(total / 100);
    await payCash(page, h, total);
    await page.locator('#pos-completed-sale:not(.hidden)').waitFor().catch(() => {});
    await h.note(`Sale complete: ${total.toFixed(2)} earns ${points} point${points === 1 ? '' : 's'}, 1 for every 100 spent.`);
    state.sales_cash = (state.sales_cash || 0) + total;
    m.points = points;
    if (!points) throw new Error('The sale earned no points.');
    return `${m.name} earned ${points} points on a ${total.toFixed(2)} sale`;
  },

  loyalty_redeem: async (page, h, state) => {
    if (!state.member?.points) throw new Error('Record loyalty_earn first.');
    const m = state.member;
    await h.open('/#/view/pos', `${m.name} comes back and wants to use their points on the next bill.`);
    await chooseShop(page, h, state);
    await openTill(page, h, state);
    await addSOPItem(page, h, state);
    await findMember(page, h, m);
    const before = Number((await page.locator('#pos-cart-total').innerText()).replace(/[^0-9.]/g, '')) || 0;
    await h.step(`Choose Redeem Points. The till says how many they have and the most this bill can take; type ${m.points}.`, async () => {
      await page.locator('#pos-loyalty-redeem-btn').click();
      await page.locator('#custom-dialog-prompt-input').waitFor();
      await page.waitForTimeout(1500);
      await page.locator('#custom-dialog-prompt-input').fill(String(m.points));
      await page.waitForTimeout(700);
      await confirmDialog(page);
      await page.locator('#pos-loyalty-info', { hasText: 'will be applied' }).waitFor();
      await page.waitForTimeout(1200);
    }, '#pos-loyalty-redeem-btn');
    const total = Number((await page.locator('#pos-cart-total').innerText()).replace(/[^0-9.]/g, '')) || 0;
    await h.step(`The points come off the bill: ${before.toFixed(2)} becomes ${total.toFixed(2)}. They are spent only when the sale completes.`, async () => {}, '#pos-loyalty-info');
    await payCash(page, h, total);
    await page.locator('#pos-completed-sale:not(.hidden)').waitFor().catch(() => {});
    await h.note(`Sale complete: ${m.points} points paid ${(before - total).toFixed(2)} of the bill, and the receipt shows the loyalty discount.`);
    state.sales_cash = (state.sales_cash || 0) + total;
    m.redeemed = m.points;
    return `${m.points} points redeemed: ${before.toFixed(2)} -> ${total.toFixed(2)}`;
  },

  loyalty_readback: async (page, h, state) => {
    if (!state.member?.redeemed) throw new Error('Record loyalty_redeem first.');
    const m = state.member;
    await h.open('/#/view/loyalty', 'In the office: CRM, Loyalty, Customer Points shows any customer\'s points and where each came from.');
    await h.step(`Search the customer by name or mobile and pick ${m.name}.`, () => pick(page, h, '#loy-customer-display', m.phone, m.name), '#loy-customer-display');
    await page.locator('#loy-summary', { hasText: m.name }).waitFor();
    await page.locator('#loy-ledger tr').nth(1).waitFor();
    await page.waitForTimeout(800);
    await h.step('Every point is a line: earned on the first bill, redeemed on the second, with the store, the cashier and when earned points expire.', async () => {
      await page.locator('#loy-ledger').evaluate(e => { e.closest('table').scrollIntoView({ block: 'center' }); e.closest('table').style.outline = '3px solid #f6c85f'; });
      await page.waitForTimeout(1500);
    }, '#loy-ledger');
    await h.note('A wrong balance is fixed with Adjust points, which asks for a reason; a large one waits for a manager.');
    return `${m.name}: earned ${m.points}, redeemed ${m.redeemed}, read back on Customer Points`;
  },

  // --- Refund: a customer return at the till (ask 472.3) -------------------
  // The cashier raises it; no money moves until the goods are back and
  // inspected, so the store manager approves, receives, inspects and refunds.
  pos_return_raise: async (page, h, state) => {
    if (!state.sale?.bill) throw new Error('Record pos_sale first: the return needs its bill number.');
    const bill = state.sale.bill;
    await h.open('/#/view/pos', `A customer brings back what they bought on bill ${bill}.`);
    await chooseShop(page, h, state);
    await h.step('Open the Return tab.', () => page.getByRole('tab', { name: 'Return' }).click(), '.txn-tabs');
    await h.step(`Scan the bill or type its number, ${bill}, and pick it from the list.`, async () => {
      await h.type('#pos-return-order-id', bill);
      await page.waitForTimeout(900);
      await page.locator('.typeahead-menu .typeahead-item').first().click();
      await page.locator('#pos-return-body tr input[type="number"]').first().waitFor();
      await page.waitForTimeout(900);
    }, '#pos-return-order-id');
    await h.step('The bill\'s lines show what can still come back. Return all puts every unit on the return; type a smaller number to return part.', async () => {
      await page.locator('#pos-return-all-btn').click();
      await page.waitForTimeout(1200);
    }, '#pos-return-all-btn');
    const raised = await h.step('Raise Return.', () => h.post('/api/v1/returns', () => page.locator('#pos-return-submit-btn').click()), '#pos-return-submit-btn');
    const dialog = page.locator('#custom-dialog-container:not(.hidden)', { hasText: 'raised' });
    await dialog.waitFor();
    await h.step('The return is raised. No money is paid yet: the store manager approves it, takes the goods in and inspects them first. Choose Cancel to stay on the till.', async () => {
      await page.waitForTimeout(2500);
      await page.locator('#custom-dialog-cancel-btn').click();
    }, '#custom-dialog-container');
    state.return = { id: raised.return_request_id || raised.id, bill };
    if (!state.return.id) throw new Error('The return has no id.');
    return `Return raised against bill ${bill}`;
  },

  return_refund: async (page, h, state) => {
    if (!state.return?.id) throw new Error('Record pos_return_raise first.');
    const id = state.return.id, enc = encodeURIComponent(id);
    await h.open('/#/view/returns', 'The store manager works the return on Returns (Sales, Returns).');
    const row = () => page.locator('#returns-body tr', { has: page.locator(`[data-act-args*="${id}"]`) }).first();
    const act = (label) => row().getByRole('button', { name: label, exact: true });
    await row().waitFor();
    await outlineRow(page, h, row(), 'The new return: its bill, the units and the refund expected.');
    await h.step('Approve: the return is accepted in principle.', () => h.post(`/api/v1/returns/${enc}/approve`, () => act('Approve').click()));
    await act('Receive Goods').waitFor();
    await h.step('Receive Goods once the item is in hand.', () => h.post(`/api/v1/returns/${enc}/receive`, () => act('Receive Goods').click()));
    await act('Inspect').waitFor();
    await h.step('Inspect: say what condition each unit is in. Sellable goes back into stock; Damaged does not.', async () => {
      await act('Inspect').click();
      await page.locator('#custom-dialog-container:not(.hidden) [data-qc-line]').first().waitFor();
      await page.waitForTimeout(1800);
      await h.post(`/api/v1/returns/${enc}/qc`, () => page.locator('#custom-dialog-ok-btn').click());
      // The app says what the inspection decided: the refund now waiting.
      await page.locator('#custom-dialog-container:not(.hidden)', { hasText: 'Inspection' }).waitFor();
      await page.waitForTimeout(2500);
      await confirmDialog(page);
    });
    await act('Refund').waitFor();
    await h.step('Refund. The money goes back the way the bill was paid; here, cash from the drawer.', async () => {
      await act('Refund').click();
      for (let i = 0; i < 3; i++) {
        const box = page.locator('#custom-dialog-container:not(.hidden)');
        await box.waitFor();
        if (await box.locator('#custom-dialog-title', { hasText: 'Refund Processed' }).count()) break;
        await page.waitForTimeout(1500);
        if (await page.locator('#custom-dialog-prompt-input:visible').count()) await page.locator('#custom-dialog-prompt-input').fill('Cash');
        await confirmDialog(page);
        await page.waitForTimeout(900);
      }
      await page.locator('#custom-dialog-container:not(.hidden) #custom-dialog-title', { hasText: 'Refund Processed' }).waitFor();
      await page.waitForTimeout(2500);
      await confirmDialog(page);
    });
    await page.waitForTimeout(1200);
    // A closed return leaves Open returns; All returns shows it.
    await h.step('Show: All returns.', async () => {
      await page.locator('#returns-filter').selectOption('all');
      await row().waitFor();
    }, '#returns-filter');
    await outlineRow(page, h, row(), 'The return is closed: the refund is paid and the tax on the returned goods is reversed.');
    return `Return on bill ${state.return.bill} approved, received, inspected and refunded`;
  },

  // --- HR: employee, salary, leave, attendance, payroll -------------------
  employee_setup: async (page, h, state) => {
    if (!state.department?.name) throw new Error('Record department_setup first.');
    const name = `SOP Store Associate ${state.tag}`;
    await h.open('/#/setup/Employee', 'Every HR and payroll action starts from the employee record.');
    await h.step('Choose New Employee.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    const f = n => `#dyn-field-Employee-${n}`;
    await h.step(`Name: ${name}.`, () => h.type(f('name'), name), f('name'));
    await h.step(`Department, picked from the list: ${state.department.name}. Then the designation.`, async () => {
      await pick(page, h, f('department'), 'SOP Buying', state.department.name);
      await h.type(f('designation'), 'Store Associate');
    }, f('department'));
    await h.step('Date of joining.', () => page.locator(f('date_of_joining')).fill('2026-10-01'), f('date_of_joining'));
    await h.step('Bank account and IFSC - payroll cannot post without them.', async () => {
      await h.type(f('bank_account_no'), '50100012345678');
      await h.type(f('bank_ifsc'), 'HDFC0001234');
    }, f('bank_account_no'));
    const reply = await h.step('Save. Status starts as Active.', () => h.saveDoc('Employee'), '#dynamic-modal-form button[type="submit"]');
    await showRow(page, h, name, `${name} is on the employee list; the system gave them a code.`);
    state.employee = { name, id: reply.id };
    return `Employee saved: ${name}`;
  },

  salary_structure_setup: async (page, h, state) => {
    if (!state.employee?.name) throw new Error('Record employee_setup first.');
    await h.open('/#/setup/SalaryStructure', 'A salary structure says what the employee earns and what is deducted. Payroll reads it every month.');
    await h.step('Choose New Salary Structure.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    const f = n => `#dyn-field-SalaryStructure-${n}`;
    await h.step(`Employee, by name: ${state.employee.name}.`, () => page.locator(f('employee_id')).selectOption({ label: state.employee.name }), f('employee_id'));
    await h.step('Basic 20,000 and HRA 8,000 a month.', async () => {
      await h.type(f('basic'), '20000');
      await h.type(f('hra'), '8000');
    }, f('basic'));
    await h.step('Provident fund 12 percent, professional tax 200.', async () => {
      await h.type(f('pf_percent'), '12');
      await h.type(f('pt_amount'), '200');
    }, f('pf_percent'));
    await h.step('Effective from 1 October.', () => page.locator(f('effective_from')).fill('2026-10-01'), f('effective_from'));
    await h.step('Save.', () => h.saveDoc('SalaryStructure'), '#dynamic-modal-form button[type="submit"]');
    await page.waitForTimeout(800);
    await h.note(`${state.employee.name} now has a salary structure; payroll can run.`);
    return `Salary structure saved for ${state.employee.name}`;
  },

  leave_request: async (page, h, state) => {
    if (!state.employee?.name) throw new Error('Record employee_setup first.');
    await h.open('/#/view/hr:leave', 'HR, Leave: an employee needs two days of casual leave.');
    await openNew(page, h, 'hr-leave', 'Apply Leave');
    await page.locator('#leave-type').waitFor();
    await h.step(`Employee, by name: ${state.employee.name}.`, () => pick(page, h, '#leave-employee', 'SOP Store', state.employee.name), '#leave-employee');
    await h.step('Casual leave, 12 to 13 October, 2 days.', async () => {
      await page.locator('#leave-type').selectOption('Casual');
      await page.locator('#leave-from').fill('2026-10-12');
      await page.locator('#leave-to').fill('2026-10-13');
      await h.type('#leave-days', '2');
    }, '#leave-type');
    const saved = await h.step('Apply.', () => h.post('/api/v1/doc/Leave', () => page.locator('#leave-save-btn').click()), '#leave-save-btn');
    // The new request is found by its own leave number, not by its dates.
    const code = saved.code || saved.id || saved.data?.code || saved.data?.id;
    if (!code) throw new Error('The leave was saved without a number.');
    const row = () => page.locator('#view-root tbody tr').filter({ hasText: code }).first();
    await showRow(page, h, code, `Leave ${code} is pending a decision.`);
    await h.step('The manager approves it.', async () => {
      await row().getByRole('button', { name: 'Approve' }).click();
      await row().filter({ hasText: 'Approved' }).waitFor();
    });
    await showRow(page, h, code, 'Approved. Approved leave is what payroll and the attendance view count.');
    return `Leave applied and approved for ${state.employee.name}`;
  },

  attendance_mark: async (page, h, state) => {
    if (!state.employee?.name) throw new Error('Record employee_setup first.');
    await h.open('/#/view/hr:attendance', 'HR, Attendance: mark the day\'s attendance.');
    await openNew(page, h, 'hr-att', 'Mark Attendance');
    await page.locator('#att-status').waitFor();
    await h.step(`Employee: ${state.employee.name}.`, () => pick(page, h, '#att-employee', 'SOP Store', state.employee.name), '#att-employee');
    await h.step('Date: 9 October. Status: Present.', async () => {
      await page.locator('#att-date').fill('2026-10-09');
      await page.locator('#att-status').selectOption('Present');
    }, '#att-date');
    if (state.store?.name) await h.step(`Location: ${state.store.name}.`, () => pick(page, h, '#att-location', state.store.name.split(' ')[0], state.store.name), '#att-location');
    await h.step('Save.', () => h.post('/api/v1/doc/Attendance', () => page.locator('#att-save-btn').click()), '#att-save-btn');
    await showRow(page, h, '2026-10-09', `${state.employee.name} is marked Present.`);
    return `Attendance marked for ${state.employee.name}`;
  },

  payroll_run: async (page, h, state) => {
    if (!state.employee?.name) throw new Error('Record salary_structure_setup first.');
    await h.open('/#/view/hr:payroll', 'HR, Payroll: at month end, run payroll for the employee and post it to the accounts.');
    await openNew(page, h, 'hr-payroll', 'Run Payroll');
    await page.locator('#payroll-run-btn').waitFor();
    await h.step(`Employee: ${state.employee.name}.`, () => pick(page, h, '#payroll-run-employee', 'SOP Store', state.employee.name), '#payroll-run-employee');
    await h.step('Period: 1 to 31 October.', async () => {
      await page.locator('#payroll-run-from').fill('2026-10-01');
      await page.locator('#payroll-run-to').fill('2026-10-31');
    }, '#payroll-run-from');
    await h.step('Run Payroll. The payslip is worked out from the salary structure - earnings, PF, tax, any loan.', () =>
      h.post('/api/v1/hr/run-payroll', () => page.locator('#payroll-run-btn').click()), '#payroll-run-btn');
    const row = () => page.locator('#view-root tbody tr').filter({ hasText: 'Draft' }).filter({ has: page.getByRole('button', { name: 'Post to GL' }) }).last();
    await row().waitFor();
    await row().evaluate(e => { e.scrollIntoView({ block: 'center' }); e.style.outline = '3px solid #f6c85f'; });
    await h.note('A Draft payslip - check it before it reaches the accounts.');
    await h.step('Post to GL. Salary expense and the amounts owed (salary, PF, tax) are booked.', async () => {
      await row().getByRole('button', { name: 'Post to GL' }).click();
      await page.locator('#custom-dialog-container:not(.hidden)').waitFor();
      await h.post('/api/v1/hr/post-payslip', () => confirmDialog(page));
    });
    await page.waitForTimeout(1200);
    await h.note('Posted. The payslip and its accounting are done.');
    return `Payroll run and posted for ${state.employee.name}`;
  },

  // --- Manufacturing: finished good, bill of materials, production order ---
  fg_item_setup: async (page, h, state) => {
    if (!state.category?.name || !state.product_type?.name) throw new Error('Record item_name_setup first.');
    const name = `SOP Gift Box ${state.tag}`;
    const sku = `SOP-FG-${slug(state.tag).toUpperCase()}`;
    await h.open('/#/setup/ItemName', 'The finished product needs its own item name, then its own item record, before it can be made.');
    await h.step('Choose New Item Name.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    const n = f => `#dyn-field-ItemName-${f}`;
    await h.step(`Category ${state.category.name}, product type ${state.product_type.name}.`, async () => {
      await page.locator(n('category')).selectOption({ label: state.category.name });
      await page.locator(n('product_type')).selectOption({ label: state.product_type.name });
    }, n('category'));
    await h.step(`Name: ${name}. HSN 9999, GST 18 percent.`, async () => {
      await h.type(n('name'), name);
      await h.type(n('hsn_code'), '9999');
      await h.type(n('gst_rate'), '18');
    }, n('name'));
    await h.step('Save the item name.', () => h.saveDoc('ItemName'), '#dynamic-modal-form button[type="submit"]');
    await h.open('/#/setup/Item', 'Now the item record for the finished product.');
    state.fg_item = await newItem(page, h, { itemName: name, name, barcode: sku, cost: 60 });
    return `Finished-good item saved: ${name}`;
  },

  bom_create: async (page, h, state) => {
    if (!state.fg_item?.name || !state.item?.id) throw new Error('Needs the finished-good and raw-material items.');
    const bom = `BOM-${slug(state.tag).toUpperCase()}`;
    await h.open('/#/view/manufacturing', 'A bill of materials says what goes into one finished product.');
    const newBom = '[data-act-args*="mfg-orders:bom"]';
    await h.step('Choose + New BOM.', () => page.locator(newBom).first().click(), newBom);
    await page.locator('#bom-code').waitFor();
    await h.step(`BOM code: ${bom}.`, () => h.type('#bom-code', bom), '#bom-code');
    await h.step(`Finished product: scan its barcode. The list shows ${state.fg_item.name}.`, () => pickItem(page, h, '#bom-parent-item', state.fg_item), '#bom-parent-item');
    await h.step(`Component: 2 of ${state.item.name} per box.`, async () => {
      await pickItem(page, h, '#bom-lines tr:first-child .bom-line-sku', state.item);
      await h.type('#bom-lines tr:first-child .bom-line-qty', '2');
    }, '#bom-lines');
    await h.step('Create BOM.', () => h.post('/api/v1/doc/BOM', () => page.locator('#bom-create-btn').click()), '#bom-create-btn');
    // Read it back where it is used: the BOM list of a new production order.
    const newOrder = '[data-act-args*="mfg-orders:new"]';
    await page.locator(newOrder).first().waitFor();
    await h.step('Open + New Production Order: the BOM is offered there.', async () => {
      await page.locator(newOrder).first().click();
      const sel = page.locator('#po-mfg-bom');
      await sel.waitFor();
      await sel.selectOption(await sel.locator('option').filter({ hasText: bom }).first().getAttribute('value'));
      await sel.evaluate(e => { e.scrollIntoView({ block: 'center' }); e.style.outline = '3px solid #f6c85f'; });
    }, '#po-mfg-bom');
    await h.note(`${bom} is saved: one ${state.fg_item.name} uses 2 of ${state.item.name}. It is now offered when creating a production order.`);
    state.bom = bom;
    return `BOM ${bom} created`;
  },

  production_order: async (page, h, state) => {
    if (!state.bom) throw new Error('Record bom_create first.');
    await h.open('/#/view/manufacturing', 'Make 10 gift boxes at the warehouse.');
    const newOrder = '[data-act-args*="mfg-orders:new"]';
    await h.step('Choose + New Production Order.', () => page.locator(newOrder).first().click(), newOrder);
    await page.locator('#po-mfg-bom').waitFor();
    await h.step(`Choose the BOM: ${state.bom}.`, async () => {
      const sel = page.locator('#po-mfg-bom');
      const value = await sel.locator('option').filter({ hasText: state.bom }).first().getAttribute('value');
      await sel.selectOption(value);
    }, '#po-mfg-bom');
    await h.step('Quantity: 10.', () => h.type('#po-mfg-qty', '10'), '#po-mfg-qty');
    await h.step(`Location, by name: ${state.location.name}.`, () => pick(page, h, '#po-mfg-location', state.location.name.split(' ')[0], state.location.name), '#po-mfg-location');
    const reply = await h.step('Create Order. It starts as a Draft.', () => h.post('/api/v1/doc/ProductionOrder', () => page.locator('#po-mfg-create-btn').click()), '#po-mfg-create-btn');
    const id = reply.id;
    const number = reply.code || id;
    // The list shows the order number; its buttons carry the id.
    const row = () => page.locator('#view-root tbody tr').filter({ has: page.locator(`[data-act-args*="${id}"]`) }).first();
    await showRowById(page, h, id, `${number} is a Draft.`);
    await h.step('Issue Material: the 20 units of raw material leave stock into production.', () =>
      h.post('/api/v1/manufacturing/issue-material', () => row().getByRole('button', { name: 'Issue Material' }).click()));
    await showRowById(page, h, id, 'Material Issued - the work is in progress.');
    await h.step('Complete (Receive FG) when the boxes are made: the 10 finished boxes come into stock.', async () => {
      await row().getByRole('button', { name: 'Complete (Receive FG)' }).click();
      await page.locator('#custom-dialog-container:not(.hidden)').waitFor();
      await h.post('/api/v1/manufacturing/complete', () => confirmDialog(page));
    });
    await showRow(page, h, number, 'Completed. Raw material went out, finished goods came in, each at its cost.');
    state.production_order = { id };
    return `Production order ${id}: 10 made, materials issued and finished goods received`;
  },

  // --- PIM: family, attribute, link, item in family, enrich -------------
  pim_family_setup: async (page, h, state) => {
    const family = `SOP Gift Hampers ${state.tag}`;
    await h.open('/#/setup/ProductFamily', 'PIM enriches products for selling. Step one: a product family - one per kind of product. Families are under Setup.');
    await h.step('Choose New.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    const f = n => `#dyn-field-ProductFamily-${n}`;
    if (await page.locator(f('code')).isEditable().catch(() => false)) await h.step('A short code.', () => h.type(f('code'), `HAMPER-${slug(state.tag).toUpperCase()}`), f('code'));
    await h.step(`Family name: ${family}.`, () => h.type(f('name'), family), f('name'));
    await h.step('Save.', () => h.saveDoc('ProductFamily'), '#dynamic-modal-form button[type="submit"]');
    await showRow(page, h, family, `${family} is the family every hamper is scored against.`);
    state.pim_family = { name: family };
    return `Product family saved: ${family}`;
  },

  pim_attribute_setup: async (page, h, state) => {
    await h.open('/#/setup/ProductAttributeDef', 'Step two: the attributes that describe the products - reusable across families. Attribute Definitions are under Setup.');
    await h.step('Choose New.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    const f = n => `#dyn-field-ProductAttributeDef-${n}`;
    const label = `Pack Size ${state.tag}`;
    if (await page.locator(f('code')).isEditable().catch(() => false)) await h.step('A short code.', () => h.type(f('code'), `PACK-${slug(state.tag).toUpperCase()}`), f('code'));
    await h.step(`Label: ${label}. Value type: Data (free text).`, async () => {
      await h.type(f('label'), label);
      await page.locator(f('value_type')).selectOption('Data');
    }, f('label'));
    await h.step('Save.', () => h.saveDoc('ProductAttributeDef'), '#dynamic-modal-form button[type="submit"]');
    await showRow(page, h, label, `${label} can now be used by any family.`);
    state.pim_attribute = { label };
    return `Attribute saved: ${label}`;
  },

  pim_family_attribute: async (page, h, state) => {
    if (!state.pim_family || !state.pim_attribute) throw new Error('Record the family and attribute first.');
    await h.open('/#/setup/ProductFamilyAttribute', 'Step three: say which attributes a family needs - this list, Family Attributes, is exactly what completeness checks.');
    await h.step('Choose New.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    const f = n => `#dyn-field-ProductFamilyAttribute-${n}`;
    if (await page.locator(f('code')).isEditable().catch(() => false)) await h.step('A short code.', () => h.type(f('code'), `HAMPER-PACK-${slug(state.tag).toUpperCase()}`), f('code'));
    await h.step(`Family: ${state.pim_family.name}. Attribute: ${state.pim_attribute.label} - both by name.`, async () => {
      await page.locator(f('family')).selectOption({ label: state.pim_family.name });
      await page.locator(f('attribute')).selectOption({ label: state.pim_attribute.label });
    }, f('family'));
    await h.step('Mandatory for completeness: Yes.', () => page.locator(f('mandatory')).selectOption('Yes'), f('mandatory'));
    await h.step('Save.', () => h.saveDoc('ProductFamilyAttribute'), '#dynamic-modal-form button[type="submit"]');
    await page.waitForTimeout(1000);
    await h.note('Every hamper must now have a pack size before it counts as complete.');
    return `${state.pim_attribute.label} is mandatory for ${state.pim_family.name}`;
  },

  pim_item_family: async (page, h, state) => {
    if (!state.fg_item?.name || !state.pim_family) throw new Error('Needs the finished-good item and family.');
    await h.open('/#/setup/Item', 'Step four: put the product in its family.');
    const row = page.locator('#view-root tbody tr').filter({ hasText: state.fg_item.name }).first();
    await row.waitFor();
    await h.step(`Find ${state.fg_item.name} and choose Edit.`, () => row.getByRole('button', { name: /edit/i }).click());
    await page.locator('#dynamic-modal.open').waitFor();
    await h.step(`Product family: ${state.pim_family.name}.`, () => page.locator('#dyn-field-Item-family').selectOption({ label: state.pim_family.name }), '#dyn-field-Item-family');
    await h.step('Save.', async () => {
      // An edit posts to /api/v1/doc/Item/<id>, not the create path saveDoc waits on.
      const saved = page.waitForResponse(r => r.request().method() === 'POST' && new URL(r.url()).pathname.startsWith('/api/v1/doc/Item/'));
      await page.locator('#dynamic-modal-form button[type="submit"]').click();
      const res = await saved;
      if (!res.ok()) throw new Error(`Item update returned ${res.status()}`);
      await page.waitForFunction(() => !document.querySelector('#dynamic-modal')?.classList.contains('open'));
    }, '#dynamic-modal-form button[type="submit"]');
    await h.note(`${state.fg_item.name} is now scored against ${state.pim_family.name}.`);
    return `${state.fg_item.name} placed in ${state.pim_family.name}`;
  },

  pim_workbench: async (page, h, state) => {
    if (!state.fg_item?.id || !state.pim_attribute) throw new Error('Needs the item in its family.');
    await h.open('/#/view/pim:workbench', 'Step five: the PIM Workbench - fill in the product until it is complete.');
    const row = page.locator(`.pim-workbench-row[data-item="${state.fg_item.id}"]`).first();
    await row.waitFor();
    await row.evaluate(e => { e.scrollIntoView({ block: 'center' }); e.style.outline = '3px solid #f6c85f'; });
    await h.note('The list shows each product\'s completeness and how many required values are missing.');
    await h.step(`Open ${state.fg_item.name}.`, () => row.click());
    await page.locator('#pim-attr-select').waitFor();
    await h.step(`Attribute ${state.pim_attribute.label}: "1 box of 6".`, async () => {
      await page.locator('#pim-attr-select').selectOption({ label: state.pim_attribute.label });
      await h.type('#pim-attr-value', '1 box of 6');
    }, '#pim-attr-select');
    await h.step('Save the value.', () => h.post('/api/v1/doc/ProductAttributeValue', () => page.locator('#pim-attr-save-btn').click()), '#pim-attr-save-btn');
    await page.locator('#pim-content-title').waitFor();
    await h.step('The selling content: title, short and long description.', async () => {
      await h.type('#pim-content-title', state.fg_item.name);
      await h.type('#pim-content-short', 'Six hand-packed treats in a reusable gift box');
      await h.type('#pim-content-long', 'A festive gift box with six assorted treats, packed by hand in a reusable box.');
    }, '#pim-content-title');
    await h.step('Submit for Approval - only approved content counts as complete.', () =>
      h.post('/api/v1/approval/submit', () => page.locator('#pim-content-submit-btn').click()), '#pim-content-submit-btn');
    await page.waitForTimeout(1500);
    await h.note('Once a reviewer approves the content, the product shows as complete on the Dashboard and in Reports.');
    return `${state.fg_item.name} enriched and its content submitted for approval`;
  },

  // --- Quality: inspect a production batch, approve the result -----------
  quality_inspection: async (page, h, state) => {
    if (!state.production_order?.id) throw new Error('Record production_order first.');
    const poId = state.production_order.id;
    await h.open('/#/view/manufacturing:quality', 'Before the boxes are sold, quality inspects the batch and records the result.');
    await openNew(page, h, 'qi-screen', 'New Inspection');
    await page.locator('#qi-type').waitFor();
    await h.step('Inspecting: production output.', () => page.locator('#qi-type').selectOption('Production'), '#qi-type');
    await h.step(`The production order: ${poId}. Its finished item and location come from the order.`, async () => {
      await h.type('#qi-source', poId);
      await page.waitForTimeout(900);
      const opt = page.locator('.typeahead-menu .typeahead-item').filter({ hasText: poId }).first();
      if (await opt.count()) await opt.click(); else await page.locator('#qi-qty').focus();
    }, '#qi-source');
    await h.step('Quantity inspected: 2.', () => h.type('#qi-qty', '2'), '#qi-qty');
    await h.step('One reading: seal, print and weight. OK, Pass.', async () => {
      const r = page.locator('#qi-readings tr').first();
      await r.locator('.rd-param').pressSequentially('Seal, print and weight', { delay: 40 });
      await r.locator('.rd-spec').pressSequentially('Intact, legible, 250 g', { delay: 40 });
      await r.locator('.rd-reading').pressSequentially('OK', { delay: 55 });
      await r.locator('.rd-result').selectOption('Pass');
    }, '#qi-readings');
    await h.step('Remarks: what was checked.', () => h.type('#qi-remarks', 'Sample of 2 checked'), '#qi-remarks');
    const saved = await h.step('Record the inspection. It is saved as Draft with its result.', () =>
      h.post('/api/v1/quality/inspection', () => page.locator('#qi-save').click()), '#qi-save');
    const qiId = saved.id;
    const submitSel = `[data-qi-act="submit"][data-id="${qiId}"]`;
    await page.locator(submitSel).waitFor({ timeout: 15000 });
    await outlineRow(page, h, page.locator('#view-root tbody tr').filter({ has: page.locator(submitSel) }).first(),
      `${qiId}: Pass, Draft. A second person signs off a production inspection.`);
    await h.step('Submit it for approval.', () => h.post('/api/v1/approval/submit', () => page.locator(submitSel).click()), submitSel);
    await page.waitForTimeout(1000);
    await h.note('Pending approval by the store manager.');
    state.qi = { id: qiId };
    return `Quality inspection recorded (Pass) for ${state.production_order.id}`;
  },

  quality_approve: async (page, h, state) => {
    if (!state.production_order?.id) throw new Error('Record quality_inspection first.');
    await h.open('/#/view/approvals', 'The store manager signs off the inspection.');
    const row = page.locator('#inbox-approvals tbody tr').filter({ hasText: 'Quality Inspection' }).first();
    await row.waitFor();
    await h.step('Check the inspection in the queue.', async () => {
      await row.evaluate(e => { e.scrollIntoView({ block: 'center' }); e.style.outline = '3px solid #f6c85f'; });
    });
    await h.step('Approve.', async () => {
      const reply = await h.post('/api/v1/approval/decide', () => row.getByRole('button', { name: 'Approve' }).click());
      if (reply.decision !== 'Approved') throw new Error('QI approval did not complete.');
    });
    await h.note('Approved - the batch is cleared for sale.');
    return 'Quality inspection approved';
  },

  // --- Fixed assets: register, capitalise, transfer ----------------------
  asset_register: async (page, h, state) => {
    if (!state.employee?.name || !state.location?.name) throw new Error('Needs the employee and location fixtures.');
    const assetNo = `AST-${slug(state.tag).toUpperCase()}-01`;
    await h.open('/#/view/assets', 'A new billing counter was bought for the warehouse. Record it as a fixed asset so it is depreciated and someone is responsible for it.');
    await openNew(page, h, 'asset-screen', 'New Asset');
    await page.locator('#asset-category').waitFor();
    if (await page.locator('#asset-code').isEditable()) await h.step(`Asset number: ${assetNo}.`, () => h.type('#asset-code', assetNo), '#asset-code');
    await h.step('Category and cost: Furniture, 60,000.', async () => {
      await h.type('#asset-category', 'Furniture');
      await h.type('#asset-cost', '60000');
    }, '#asset-category');
    await h.step('Useful life: 5 years - depreciation is spread over it.', () => h.type('#asset-useful-life', '5'), '#asset-useful-life');
    await h.step(`Location, by name: ${state.location.name}.`, () => pick(page, h, '#asset-location', state.location.name.split(' ')[0], state.location.name), '#asset-location');
    await h.step(`Custodian - who looks after it: ${state.employee.name}.`, () => pick(page, h, '#asset-custodian', 'SOP Store', state.employee.name), '#asset-custodian');
    await h.step('Acquisition date.', () => page.locator('#asset-acquisition-date').fill('2026-10-01'), '#asset-acquisition-date');
    const reply = await h.step('Create. It starts as a Draft.', () => h.post('/api/v1/doc/Asset', () => page.locator('#asset-create-btn').click()), '#asset-create-btn');
    const id = reply.id;
    const row = () => page.locator('#view-root tbody tr').filter({ hasText: id }).first();
    await showRow(page, h, id, 'Draft: recorded, not yet on the books.');
    await h.step('Capitalise it.', () => row().getByRole('button', { name: 'Capitalise' }).click());
    // The confirmation shows the entry and the monthly depreciation before anything posts.
    await page.locator('#custom-dialog-container:not(.hidden)').filter({ hasText: 'Fixed Assets' }).waitFor();
    await h.step('The confirmation shows what posts: Fixed Assets against GRN Suspense, and the monthly depreciation. Confirm.', async () => {
      await page.waitForTimeout(2500);
      await h.post('/api/v1/assets/capitalize', () => confirmDialog(page));
    }, '#custom-dialog-container');
    await showRow(page, h, id, 'Capitalised - cost, accumulated depreciation and net book value are shown on the register.');
    state.asset = { id };
    return `Asset ${id} registered and capitalised`;
  },

  asset_transfer: async (page, h, state) => {
    if (!state.asset?.id || !state.store?.name) throw new Error('Record asset_register first.');
    await h.open('/#/view/assets', 'The counter is moving to the shop. Transfer it so the register shows where it is and who has it.');
    const row = () => page.locator('#view-root tbody tr').filter({ hasText: state.asset.id }).first();
    await showRow(page, h, state.asset.id, `The asset is at ${state.location.name}.`);
    await h.step('Choose Transfer.', () => row().getByRole('button', { name: 'Transfer' }).click());
    await page.locator('#asset-action-panel').waitFor();
    await h.step(`New location, by name: ${state.store.name}.`, () => pick(page, h, '#asset-transfer-location', state.store.name.split(' ')[0], state.store.name), '#asset-transfer-location');
    await h.step(`Custodian stays ${state.employee.name}.`, () => pick(page, h, '#asset-transfer-custodian', 'SOP Store', state.employee.name), '#asset-transfer-custodian');
    await h.step('Confirm.', () => h.post('/api/v1/assets/transfer', () => page.locator('#asset-action-confirm').click()), '#asset-action-confirm');
    await showRow(page, h, state.asset.id, `Now at ${state.store.name}. Disposal works the same way - a panel, a choice, a confirmation.`);
    return `Asset ${state.asset.id} transferred to ${state.store.name}`;
  },

  // --- Expenses: claim, approve, verify, pay ------------------------------
  expense_claim: async (page, h, state) => {
    if (!state.employee?.name) throw new Error('Record employee_setup first.');
    await h.open('/#/view/expenses', 'An employee paid for a client visit taxi from their own pocket. Claim it back.');
    await openNew(page, h, 'exp-screen', 'New Expense Claim');
    await h.step(`Employee, by name: ${state.employee.name}.`, () => pick(page, h, '#exp-employee', 'SOP Store', state.employee.name), '#exp-employee');
    await h.step(`Location: ${state.location.name} - the claim goes to that location's manager for approval.`, () => pick(page, h, '#exp-location', state.location.name.split(' ')[0], state.location.name), '#exp-location');
    await h.step('Date and category: 7 October, Conveyance.', async () => {
      await page.locator('#exp-date').fill('2026-10-07');
      await page.locator('#exp-category').selectOption('Conveyance');
    }, '#exp-category');
    await h.step('Amount 850; the GST on the bill, 0 for a taxi.', async () => {
      await h.type('#exp-amount', '850');
      await h.type('#exp-gst', '0');
    }, '#exp-amount');
    await h.step('Purpose, in a sentence.', () => h.type('#exp-purpose', 'Taxi to client site and back'), '#exp-purpose');
    const reply = await h.step('Create Draft.', () => h.post('/api/v1/doc/ExpenseClaim', () => page.locator('#exp-create-btn').click()), '#exp-create-btn');
    const row = () => page.locator('#view-root tbody tr').filter({ hasText: reply.id }).first();
    await showRow(page, h, reply.id, 'Draft.');
    await h.step('Submit for Approval. Under 5,000 a store manager decides; above it, an administrator.', () =>
      h.post('/api/v1/approval/submit', () => row().getByRole('button', { name: 'Submit for Approval' }).click()));
    await showRow(page, h, reply.id, 'Pending approval.');
    state.expense = { id: reply.id };
    return `Expense claim ${reply.id} submitted for approval`;
  },

  expense_approve: async (page, h, state) => {
    if (!state.expense?.id) throw new Error('Record expense_claim first.');
    await h.open('/#/view/approvals', 'The store manager reviews the claim in their approval queue.');
    const row = page.locator('#inbox-approvals tbody tr').filter({ has: page.locator(`[data-act-args*="${state.expense.id}"]`) }).first();
    await row.waitFor();
    await h.step('Check who claimed, for what and how much.', async () => {
      await row.evaluate(e => { e.scrollIntoView({ block: 'center' }); e.style.outline = '3px solid #f6c85f'; });
    });
    await h.step('Approve.', async () => {
      const reply = await h.post('/api/v1/approval/decide', () => row.getByRole('button', { name: 'Approve' }).click());
      if (reply.decision !== 'Approved') throw new Error('Expense approval did not complete.');
    });
    await h.note('Approved by the manager - it now goes to finance.');
    return `Expense claim ${state.expense.id} approved`;
  },

  expense_pay: async (page, h, state) => {
    if (!state.expense?.id) throw new Error('Record expense_approve first.');
    await h.open('/#/view/expenses', 'Finance checks the claim against the receipt, then pays it.');
    const row = () => page.locator('#view-root tbody tr').filter({ hasText: state.expense.id }).first();
    await showRow(page, h, state.expense.id, 'Approved - waiting for finance.');
    await h.step('Finance Verify, once the receipt has been checked.', () =>
      h.post('/api/v1/expenses/verify', () => row().getByRole('button', { name: 'Finance Verify' }).click()));
    await showRow(page, h, state.expense.id, 'Verified.');
    await h.step('Mark Paid when the money is sent. The expense and any GST credit are posted to the accounts.', async () => {
      await row().getByRole('button', { name: 'Mark Paid' }).click();
      await page.locator('#custom-dialog-container:not(.hidden)').waitFor();
      await h.post('/api/v1/expenses/pay', () => confirmDialog(page));
    });
    await showRow(page, h, state.expense.id, 'Paid.');
    return `Expense claim ${state.expense.id} verified and paid`;
  },

  // --- Procurement: sending goods back to the supplier --------------------
  purchase_return: async (page, h, state) => {
    if (!state.grn?.id) throw new Error('Record grn_post first.');
    const reason = `Not as ordered ${state.tag}`;
    await h.open('/#/view/purchase-returns', 'Some received goods are not as ordered. Send them back against the receipt they arrived on; the supplier owes us for them.');
    await openNew(page, h, 'prt-screen', 'New Purchase Return');
    await h.step(`Choose the goods receipt: ${state.grn.code || state.grn.id}.`, async () => {
      const sel = page.locator('#prt-grn');
      const values = await sel.locator('option').evaluateAll(os => os.map(o => o.value));
      const v = values.find(x => x === state.grn.id) || values.find(x => state.grn.code && x.startsWith(state.grn.code));
      if (!v) throw new Error(`GRN ${state.grn.id} is not in the return list.`);
      await sel.selectOption(v);
    }, '#prt-grn');
    await page.locator('#prt-lines .prt-qty').first().waitFor();
    await h.note('The lines show what was received and what can still be returned - you can never return more than arrived.');
    await h.step('Return 5 of the item.', () => h.type('#prt-lines .prt-qty', '5'), '#prt-lines');
    await h.step('Reason: Quality not as ordered, with a short note.', async () => {
      await page.locator('#prt-reason-code').selectOption('PR-QUALITY');
      await h.type('#prt-reason', reason);
    }, '#prt-reason-code');
    await h.step('Save the return. Nothing moves until it is posted.', () => h.post('/api/v1/doc/PurchaseReturn', () => page.locator('#prt-save-btn').click()), '#prt-save-btn');
    const row = () => page.locator('#view-root tbody tr').filter({ hasText: reason }).first();
    await showRow(page, h, reason, 'Saved as Draft.');
    await h.step('Post it. The 5 units leave stock, and a debit note for their value is raised against the supplier automatically.', async () => {
      await row().getByRole('button', { name: 'Post' }).click();
      const dlg = page.locator('#custom-dialog-container:not(.hidden)');
      if (await dlg.count() || await dlg.waitFor({ timeout: 2500 }).then(() => true).catch(() => false)) await confirmDialog(page);
    });
    await showRow(page, h, reason, 'Posted - with the debit note it raised shown on the row.');
    await h.open('/#/view/finance-notes', 'The debit note is in Debit / Credit Notes, already posted - accounts do not re-enter it.');
    await page.waitForTimeout(1000);
    await h.note('Stock, the supplier balance and the GST all move together from one action.');
    return `Purchase return of 5 posted against ${state.grn.id}, debit note raised`;
  },

  // --- Masters: a customer (same shape as the vendor/item setup segments) ---
  customer_setup: async (page, h, state) => {
    const name = `SOP Account Customer ${state.tag}`;
    await h.open('/#/setup/Customer', 'Open Customer under Setup. Confirm the customer exists before billing or refunding them.');
    await h.step('Choose New Customer.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    await h.step(`Enter the customer's name: ${name}.`, () => h.type('#dyn-field-Customer-name', name), '#dyn-field-Customer-name');
    await h.note('The code is generated by the system and Status starts as Active - the name is what people search for.');
    const reply = await h.step('Save the customer, then check it appears in the list.', () => h.saveDoc('Customer'), '#dynamic-modal-form button[type="submit"]');
    await showRow(page, h, name, `Saved ${name}.`);
    state.customer = { name, id: reply.id };
    return `Customer saved and read back: ${name}`;
  },

  // --- Finance: debit and credit notes -------------------------------------
  debit_note: async (page, h, state) => {
    if (!state.vendor?.name || !state.po?.id) throw new Error('Needs the vendor and PO fixtures.');
    let noteNo;
    await h.open('/#/view/finance-notes', 'The supplier agreed to a 100 rebate for late delivery. Record it as a debit note - money they owe us back.');
    await h.step('Choose + New Debit Note.', async () => {
      await page.locator('#dn-new-btn').click();
      await page.locator('#doc-create-button').click();
    }, '#dn-new-btn');
    await page.locator('#dynamic-modal.open').waitFor();
    const f = n => `#dyn-field-DebitNote-${n}`;
    await h.step(`Vendor: ${state.vendor.name}.`, () => page.locator(f('vendor_id')).selectOption({ label: state.vendor.name }), f('vendor_id'));
    await h.step(`The purchase order it relates to: ${state.po.id}.`, () => page.locator(f('reference_po')).selectOption(state.po.id), f('reference_po'));
    await h.step('Amount: 100.', () => h.type(f('amount'), '100'), f('amount'));
    await h.step('Reason, in plain words.', () => h.type(f('reason'), 'Rebate agreed for late delivery'), f('reason'));
    await h.step('Status starts as Draft.', () => page.locator(f('status')).selectOption('Draft'), f('status'));
    // The note number comes from the prefix setup when it is saved.
    await h.step('Save. The system gives the note its number.', async () => {
      const saved = await h.saveDoc('DebitNote');
      noteNo = saved.note_number || saved.id;
    }, '#dynamic-modal-form button[type="submit"]');
    await h.open('/#/view/finance-notes', 'Back on Debit / Credit Notes, the note is a Draft until it is posted.');
    const row = () => page.locator('#view-root tbody tr').filter({ hasText: noteNo }).first();
    await showRow(page, h, noteNo, 'Draft: nothing has reached the accounts yet.');
    await h.step('Post it. This reduces what we owe the supplier.', async () => {
      await row().getByRole('button', { name: 'Post' }).click();
      await page.locator('#custom-dialog-container:not(.hidden)').waitFor();
      await confirmDialog(page);
    });
    await showRow(page, h, noteNo, 'Posted. Once posted a note cannot be edited - a mistake is corrected with a new note.');
    return `Debit note ${noteNo} posted against ${state.vendor.name}`;
  },

  credit_note: async (page, h, state) => {
    if (!state.customer?.name) throw new Error('Needs the customer fixture.');
    let noteNo;
    await h.open('/#/view/finance-notes:customer-credit', 'A customer was overcharged by 50. Refund it with a credit note, under Customer Credit Notes.');
    await h.step('Choose + New Credit Note.', async () => {
      await page.locator('#cn-new-btn').click();
      await page.locator('#doc-create-button').click();
    }, '#cn-new-btn');
    await page.locator('#dynamic-modal.open').waitFor();
    const f = n => `#dyn-field-CreditNote-${n}`;
    await h.step(`Customer, by name: ${state.customer.name}.`, () => page.locator(f('customer_id')).selectOption({ label: state.customer.name }), f('customer_id'));
    await h.step('Amount: 50.', () => h.type(f('amount'), '50'), f('amount'));
    await h.step('Reason.', () => h.type(f('reason'), 'Overcharged on delivery fee'), f('reason'));
    await h.step('Status starts as Draft.', () => page.locator(f('status')).selectOption('Draft'), f('status'));
    // The note number comes from the prefix setup when it is saved.
    await h.step('Save. The system gives the note its number.', async () => {
      const saved = await h.saveDoc('CreditNote');
      noteNo = saved.note_number || saved.id;
    }, '#dynamic-modal-form button[type="submit"]');
    await h.open('/#/view/finance-notes:customer-credit', 'The credit note waits as a Draft.');
    const row = () => page.locator('#view-root tbody tr').filter({ hasText: noteNo }).first();
    await showRow(page, h, noteNo, 'Draft.');
    await h.step('Post it. The refund is booked against Sales Returns & Allowances and paid out.', async () => {
      await row().getByRole('button', { name: 'Post' }).click();
      await page.locator('#custom-dialog-container:not(.hidden)').waitFor();
      await confirmDialog(page);
    });
    await showRow(page, h, noteNo, 'Posted.');
    return `Credit note ${noteNo} posted for ${state.customer.name}`;
  },

  // --- Service: maintenance contract, then a ticket worked to closure -------
  service_contract_setup: async (page, h, state) => {
    if (!state.customer?.name || !state.asset?.id) throw new Error('Needs the customer and asset fixtures.');
    await h.open('/#/setup/ServiceContract', 'The customer bought an annual maintenance contract for their billing counter: four service visits in the year. Record it so each visit is counted.');
    await h.step('Choose New Service Contract.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    const f = n => `#dyn-field-ServiceContract-${n}`;
    await h.note('The contract number is generated on save.');
    await h.step(`Customer, by name: ${state.customer.name}.`, () => h.type(f('customer'), state.customer.name), f('customer'));
    await h.step(`The asset it covers: ${state.asset.id}.`, () => page.locator(f('asset')).selectOption(state.asset.id), f('asset'));
    await h.step('Cover from 1 October 2026 to 30 September 2027.', async () => {
      await page.locator(f('start_date')).fill('2026-10-01');
      await page.locator(f('end_date')).fill('2027-09-30');
    }, f('start_date'));
    await h.step('Visits included: 4. Visits Used is counted by the system as tickets close.', () => h.type(f('visits_included'), '4'), f('visits_included'));
    await h.step('Status: Active.', () => page.locator(f('status')).selectOption('Active'), f('status'));
    const reply = await h.step('Save.', () => h.saveDoc('ServiceContract'), '#dynamic-modal-form button[type="submit"]');
    await showRow(page, h, reply.id, 'The contract is active: 4 visits, none used.');
    state.service_contract = { id: reply.id };
    return `Service contract ${reply.id} active for ${state.customer.name}`;
  },

  service_ticket_raise: async (page, h, state) => {
    if (!state.service_contract?.id || !state.user) throw new Error('Record service_contract_setup first.');
    await h.open('/#/setup/ServiceTicket', 'The customer calls: the counter drawer is jammed. Log a service ticket, then hand it to a technician.');
    await h.step('Choose New Service Ticket.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    const f = n => `#dyn-field-ServiceTicket-${n}`;
    await h.step(`Customer: ${state.customer.name}.`, () => h.type(f('customer'), state.customer.name), f('customer'));
    await h.step(`Asset: ${state.asset.id}.`, () => page.locator(f('asset')).selectOption(state.asset.id), f('asset'));
    await h.step('What is wrong, in the customer\'s words.', () => h.type(f('description'), 'Cash drawer jammed, will not open'), f('description'));
    await h.step('Priority: High - the shop cannot take cash.', () => page.locator(f('priority')).selectOption('High'), f('priority'));
    await h.step('Respond by tomorrow, resolve within four days. Missed dates show on the SLA Breaches report.', async () => {
      await page.locator(f('respond_by_date')).fill('2026-10-11');
      await page.locator(f('resolve_by_date')).fill('2026-10-14');
    }, f('respond_by_date'));
    await h.step(`Service contract: ${state.service_contract.id} - this visit is counted against it.`, () => page.locator(f('service_contract_id')).selectOption(state.service_contract.id), f('service_contract_id'));
    await h.step('Status starts as Draft. Leave technician and notes empty - the buttons on the row fill them in.', () => page.locator(f('status')).selectOption('Draft'), f('status'));
    // The ticket number comes from the prefix setup when it is saved.
    const reply = await h.step('Save. The system gives the ticket its number.', () => h.saveDoc('ServiceTicket'), '#dynamic-modal-form button[type="submit"]');
    // The save reply carries the internal id; the ticket number is read back from the record.
    const saved = await page.evaluate(async id => {
      const r = await fetch(`/api/v1/doc/ServiceTicket/${encodeURIComponent(id)}`, { headers: { Authorization: `Bearer ${localStorage.getItem('erp_token')}` } });
      return r.ok ? r.json() : {};
    }, reply.id);
    const ticketNo = saved.code;
    if (!ticketNo) throw new Error(`Service ticket ${reply.id} has no number.`);
    const row = () => page.locator('#view-root tbody tr').filter({ hasText: ticketNo }).first();
    await showRow(page, h, ticketNo, 'Draft - logged, nobody on it yet.');
    await h.step(`Assign it to the technician by username: ${state.user}.`, async () => {
      await row().locator('[data-step="assign"]').click();
      await page.locator('#custom-dialog-prompt-input').waitFor();
      await h.type('#custom-dialog-prompt-input', state.user);
      await h.post(`/api/v1/service/ticket/${encodeURIComponent(reply.id)}/assign`, () => page.locator('#custom-dialog-ok-btn').click());
    });
    await showRow(page, h, ticketNo, `Assigned to ${state.user}.`);
    state.service_ticket = { id: reply.id, number: ticketNo };
    return `Service ticket ${ticketNo} logged and assigned to ${state.user}`;
  },

  service_ticket_resolve: async (page, h, state) => {
    if (!state.service_ticket?.id) throw new Error('Record service_ticket_raise first.');
    const { id, number } = state.service_ticket;
    await h.open('/#/setup/ServiceTicket', 'The technician reaches the shop. Each step is one button on the ticket\'s row.');
    const row = () => page.locator('#view-root tbody tr').filter({ hasText: number }).first();
    await showRow(page, h, number, 'Assigned.');
    await h.step('Start - work has begun.', () =>
      h.post(`/api/v1/service/ticket/${encodeURIComponent(id)}/start`, () => row().locator('[data-step="start"]').click()));
    await showRow(page, h, number, 'In progress.');
    await h.step('Resolve, saying what was done. A ticket cannot be resolved without a note.', async () => {
      await row().locator('[data-step="resolve"]').click();
      await page.locator('#custom-dialog-prompt-input').waitFor();
      await h.type('#custom-dialog-prompt-input', 'Replaced the drawer latch spring; tested 20 open-close cycles');
      await h.post(`/api/v1/service/ticket/${encodeURIComponent(id)}/resolve`, () => page.locator('#custom-dialog-ok-btn').click());
    });
    await showRow(page, h, number, 'Resolved - the fix is recorded on the ticket.');
    await h.step('Close it once the customer confirms. One visit is used from the contract.', async () => {
      await row().locator('[data-step="close"]').click();
      await page.locator('#custom-dialog-container:not(.hidden)').waitFor();
      await h.post(`/api/v1/service/ticket/${encodeURIComponent(id)}/close`, () => confirmDialog(page));
    });
    await showRow(page, h, number, 'Closed.');
    await h.open('/#/setup/ServiceContract', 'On the contract, Visits Used has gone from 0 to 1.');
    await showRow(page, h, state.service_contract.id, '1 of 4 visits used.');
    return `Service ticket ${number} resolved and closed; 1 contract visit used`;
  },

  // --- CRM: a birthday campaign and what it brought in ----------------------
  crm_customer_birthday: async (page, h, state) => {
    if (!state.customer?.name) throw new Error('Needs the customer fixture.');
    await h.open('/#/setup/Customer', 'A birthday campaign can only greet customers whose date of birth is on file. Add it to the customer.');
    const row = page.locator('#view-root tbody tr').filter({ hasText: state.customer.name }).first();
    await row.waitFor();
    await h.step(`Find ${state.customer.name} and choose Edit.`, () => row.getByRole('button', { name: /edit/i }).click());
    await page.locator('#dynamic-modal.open').waitFor();
    await h.step('Date of Birth: 10 October.', () => page.locator('#dyn-field-Customer-date_of_birth').fill('1990-10-10'), '#dyn-field-Customer-date_of_birth');
    await h.step('Save.', async () => {
      // An edit posts to /api/v1/doc/Customer/<id>, not the create path saveDoc waits on.
      const saved = page.waitForResponse(r => r.request().method() === 'POST' && new URL(r.url()).pathname.startsWith('/api/v1/doc/Customer/'));
      await page.locator('#dynamic-modal-form button[type="submit"]').click();
      const res = await saved;
      if (!res.ok()) throw new Error(`Customer update returned ${res.status()}`);
      await page.waitForFunction(() => !document.querySelector('#dynamic-modal')?.classList.contains('open'));
    }, '#dynamic-modal-form button[type="submit"]');
    await showRow(page, h, state.customer.name, 'Saved. Only the day and month are used - the greeting goes out every year.');
    return `${state.customer.name}'s date of birth recorded`;
  },

  campaign_setup: async (page, h, state) => {
    const name = `Birthday Treat ${state.tag}`;
    await h.open('/#/setup/Campaign', 'Set up a campaign once; the system sends it by itself. A birthday campaign greets each customer on their day.');
    await h.step('Choose New Campaign.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    const f = n => `#dyn-field-Campaign-${n}`;
    await h.step(`Campaign name: ${name}.`, () => h.type(f('name'), name), f('name'));
    await h.step('Trigger: Birthday. The other trigger, Lapsed Customer, reaches anyone who has not bought for a number of days you set.', () => page.locator(f('trigger_type')).selectOption('Birthday'), f('trigger_type'));
    await h.step('Channel: WhatsApp. SMS and Email work the same way.', () => page.locator(f('channel')).selectOption('WhatsApp'), f('channel'));
    await h.step('The message. {{customer_name}} is replaced with each customer\'s name.', () =>
      h.type(f('message_template'), 'Happy birthday {{customer_name}}! Enjoy 10% off in store this week.'), f('message_template'));
    await h.step('What the campaign costs, so the report can show its return: 500.', () => h.type(f('cost'), '500'), f('cost'));
    await h.step('Status: Active. Make it Inactive to pause it.', () => page.locator(f('status')).selectOption('Active'), f('status'));
    await h.step('Save.', () => h.saveDoc('Campaign'), '#dynamic-modal-form button[type="submit"]');
    await showRow(page, h, name, 'Active. Every hour the system finds customers whose birthday is today and sends the message once.');
    state.campaign = { name };
    return `Campaign ${name} active`;
  },

  // A lapsed-customer campaign (ask 472.3): the same Campaign record with the
  // other trigger, reaching anyone who has not bought for the days set.
  lapsed_campaign_setup: async (page, h, state) => {
    const name = `We Miss You ${state.tag}`;
    await h.open('/#/setup/Campaign', 'Win back customers who stopped coming: a lapsed-customer campaign (CRM, Campaigns).');
    await h.step('Choose New Campaign.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    const f = n => `#dyn-field-Campaign-${n}`;
    await h.step(`Campaign name: ${name}.`, () => h.type(f('name'), name), f('name'));
    await h.step('Trigger: Lapsed Customer.', () => page.locator(f('trigger_type')).selectOption('Lapsed Customer'), f('trigger_type'));
    await h.step('Lapsed after 90 days: anyone whose last purchase is older than that is reached once.', () => h.type(f('lapsed_days'), '90'), f('lapsed_days'));
    await h.step('Sent by: SMS.', () => page.locator(f('channel')).selectOption('SMS'), f('channel'));
    await h.step("The message. {{customer_name}} is replaced with each customer's name.", () =>
      h.type(f('message_template'), 'We miss you {{customer_name}}! Here is 15% off your next visit.'), f('message_template'));
    await h.step('What it costs, for its return report: 1000.', () => h.type(f('cost'), '1000'), f('cost'));
    await h.step('Status: Active.', () => page.locator(f('status')).selectOption('Active'), f('status'));
    await h.step('Save.', () => h.saveDoc('Campaign'), '#dynamic-modal-form button[type="submit"]');
    await showRow(page, h, name, 'Active. The system checks every hour and messages each lapsed customer once; Campaign ROI shows who came back and what they spent.');
    return `Lapsed-customer campaign ${name} active`;
  },

  campaign_roi: async (page, h, state) => {
    if (!state.campaign?.name) throw new Error('Record campaign_setup first.');
    await h.open('/#/view/reports:report-catalog', 'A day later, see who the campaign reached and what they spent. Open Reports, Report Catalog.');
    await page.locator('#rc-report-select').waitFor();
    await h.step('Report: Campaign ROI, under CRM.', () => page.locator('#rc-report-select').selectOption('campaign-roi'), '#rc-report-select');
    await h.step('Run.', () => page.locator('#rc-run-btn').click(), '#rc-run-btn');
    await showRow(page, h, state.campaign.name, 'Customers reached, the sales they made since, the cost, and the return on it.');
    return `Campaign ROI read for ${state.campaign.name}`;
  },

  // --- Reports: the GST position, and any report as a spreadsheet -----------
  report_gst_summary: async (page, h, state) => {
    await h.open('/#/view/reports:gst-return-summary', 'Before filing GST, check the month\'s position. Open Reports, GST Return Summary, under Finance.');
    await page.locator('#gst-start-date').waitFor();
    await h.step('The period: this month to date. Change the dates for any other period.', async () => {
      await page.locator('#gst-start-date').fill('2026-10-01');
      await page.locator('#gst-end-date').fill('2026-10-31');
    }, '#gst-start-date');
    await h.step('Run.', () => page.locator('#gst-summary-btn').click(), '#gst-summary-btn');
    const result = page.locator('#gst-summary-result');
    await result.locator('table, .stat-card, div').first().waitFor();
    await page.waitForTimeout(800);
    await result.evaluate(e => { e.scrollIntoView({ block: 'center' }); e.style.outline = '3px solid #f6c85f'; });
    await h.note('GST collected on sales, GST paid on purchases that can be claimed back, and the net to pay.');
    return 'GST position for October read';
  },

  report_catalog_export: async (page, h, state) => {
    if (!state.item?.id) throw new Error('Needs the item fixture.');
    await h.open('/#/view/reports:report-catalog', 'Every other report is in the Report Catalog, and any of them can be taken out as a spreadsheet.');
    await page.locator('#rc-report-select').waitFor();
    await h.step('Report: Stock Ledger - every stock movement, in and out.', () => page.locator('#rc-report-select').selectOption('stock-ledger'), '#rc-report-select');
    await h.step('Run.', () => page.locator('#rc-run-btn').click(), '#rc-run-btn');
    await showRow(page, h, state.item.id, 'Each row is one movement - receipts, transfers, sales - with the balance after it.');
    await h.step('Export in Background. A large report keeps running while you work on.', () => page.locator('#rc-export-btn').click(), '#rc-export-btn');
    await page.locator('#rc-download-btn').waitFor({ timeout: 30000 });
    await h.step('When it is ready, Download CSV. It opens in any spreadsheet.', async () => {
      const download = page.waitForEvent('download', { timeout: 15000 });
      await page.locator('#rc-download-btn').click();
      await download;
    }, '#rc-download-btn');
    return 'Stock Ledger run and exported to CSV';
  },

  // --- Stickers: a label printer, then labels for what arrived ---------------
  printer_setup: async (page, h, state) => {
    const name = `Receiving Label Printer ${state.tag}`;
    await h.open('/#/setup/Printer', 'Before the first label run, record the label printer once. Open Printer under Setup.');
    await h.step('Choose New Printer.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    const f = n => `#dyn-field-Printer-${n}`;
    await h.step(`A name people will recognise: ${name}.`, () => h.type(f('name'), name), f('name'));
    await h.step(`Where it sits, in words: the receiving bay at ${state.location.name}.`, () => h.type(f('location'), `Receiving bay, ${state.location.name}`), f('location'));
    await h.step('Status Active; used for Stickers.', async () => {
      await page.locator(f('status')).selectOption('Active');
      await page.locator(f('print_role')).selectOption('Sticker');
    }, f('print_role'));
    await h.step('A thermal label printer: language TSPL, 203 DPI, 50 by 25 mm labels.', async () => {
      await page.locator(f('printer_language')).selectOption('TSPL');
      await h.type(f('dpi'), '203');
      await h.type(f('label_width_mm'), '50');
      await h.type(f('label_height_mm'), '25');
    }, f('printer_language'));
    await h.note('The OS Printer Name is only needed for silent printing straight to the printer - until then labels open in the normal print dialog.');
    const reply = await h.step('Save.', () => h.saveDoc('Printer'), '#dynamic-modal-form button[type="submit"]');
    await showRow(page, h, name, 'Saved. It now appears in the Printer list on Sticker Printing.');
    state.printer = { name, id: reply.id };
    return `Printer ${name} recorded`;
  },

  sticker_print_grn: async (page, h, state) => {
    if (!state.grn?.id || !state.printer?.name) throw new Error('Needs the GRN and printer fixtures.');
    await h.open('/#/view/stickers', 'Goods have been received. Print their barcode labels from the receipt itself - nothing is typed by hand.');
    await openNew(page, h, 'sticker-print', 'Print Stickers');
    await h.step('Module: Goods Receipt (GRN).', () => page.locator('#sticker-source-doctype').selectOption('GRN'), '#sticker-source-doctype');
    await h.step(`Printer: ${state.printer.name}. This computer remembers it.`, () => page.locator('#sticker-printer').selectOption({ label: state.printer.name }), '#sticker-printer');
    const grnRef = state.grn.code || state.grn.id;
    await h.step(`Document: start typing the receipt number and pick ${grnRef}. Its labels open in a preview at once.`, () =>
      // The receipt itself, not one of its children (<number>/<key>).
      pick(page, h, '#sticker-source-doc', grnRef, new RegExp(grnRef.replace(/[.*+?^${}()|[\]\\/]/g, '\\$&') + '(?!/)')), '#sticker-source-doc');
    const print = page.locator('[data-stk-preview="print"]');
    await print.waitFor({ timeout: 15000 });
    await h.note('One label per accepted unit - rejected or damaged units get none. The preview shows exactly what prints.');
    await h.step('Print. The run is logged against the receipt, so a re-print later asks for a reason.', () =>
      h.post('/api/v1/stickers/print', () => print.click()), '[data-stk-preview="print"]');
    await page.waitForTimeout(1500);
    const lines = page.locator('#sticker-source-lines');
    await lines.evaluate(e => { e.scrollIntoView({ block: 'center' }); e.style.outline = '3px solid #f6c85f'; });
    await h.note('The labels go to the printer - straight to it once silent printing is set up, otherwise through the print dialog. The lines stay here to re-print a few.');
    return `Labels printed for ${state.grn.code || state.grn.id} on ${state.printer.name}`;
  },

  // 472.3: an advance shipment notice, a short receipt against it, and the
  // buyer closing the PO's open balance (the receipt discrepancy).
  asn_create: async (page, h, state) => {
    if (!state.po?.id) throw new Error('Record an approved PO first.');
    await h.open('/#/view/asn', 'Before the truck arrives, the vendor says what is on it: an advance shipment notice, ASN (Procurement, ASN).');
    await openNew(page, h, 'asn-screen', 'New ASN');
    await h.step(`PO Reference: ${state.po.number}.`, () => pick(page, h, '#asn-po', state.po.number, state.po.number), '#asn-po');
    await h.step(`Location: ${state.location.name}, where the goods arrive.`, () => pick(page, h, '#asn-location', state.location.name.split(' ')[0], state.location.name), '#asn-location');
    const vendor = page.locator('#asn-vendor');
    if (!(await vendor.inputValue())) await h.step(`Vendor: ${state.vendor.name}.`, () => pick(page, h, '#asn-vendor', state.vendor.name.split(' ')[0], state.vendor.name), '#asn-vendor');
    const tracking = `BD${Date.now().toString().slice(-8)}`;
    await h.step(`Carrier and tracking number from the vendor's note: Blue Dart, ${tracking}.`, async () => {
      await h.type('#asn-carrier', 'Blue Dart');
      await h.type('#asn-tracking', tracking);
    }, '#asn-carrier');
    const tomorrow = new Date(Date.now() + 86400000).toISOString().slice(0, 10);
    await h.step('Expected date: tomorrow.', () => page.locator('#asn-expected-date').fill(tomorrow), '#asn-expected-date');
    await h.step(`The line: ${state.item.name}, 90 units. The vendor ships 90 of the 100 ordered.`, async () => {
      await pickItem(page, h, '#asn-line-sku', state.item);
      await h.type('#asn-line-qty', '90');
      await page.locator('#asn-add-line-btn').click();
      await page.locator('#asn-lines-list tr, #asn-lines-list li, #asn-lines-list .txn-line').first().waitFor();
    }, '#asn-line-qty');
    const reply = await h.step('Save ASN.', () => h.post('/api/v1/doc/ASN', () => page.locator('#asn-create-btn').click()), '#asn-create-btn');
    const number = reply.asn_number || reply.code || reply.id;
    await showRow(page, h, number, `ASN ${number} is Expected: receiving knows 90 units are coming.`);
    state.asn = { id: reply.id, number, qty: 90 };
    return `ASN ${number} saved for 90 units`;
  },

  grn_from_asn: async (page, h, state) => {
    if (!state.asn?.id || !state.po?.id) throw new Error('Record asn_create first.');
    const number = state.po.number || state.po.id;
    await h.open('/#/view/purchase-orders', 'The truck has come. Start the receipt from the purchase order, as always.');
    const poRow = await showRowById(page, h, state.po.id, `PO ${number} is Approved for 100 units.`);
    const totalCol = await page.locator('#view-root thead th').evaluateAll(ths => ths.findIndex(th => /grand total/i.test(th.innerText)));
    const poTotal = Number(((await poRow.locator('td').nth(totalCol).innerText()).match(/[\d,]+(\.\d+)?/) || ['0'])[0].replace(/,/g, ''));
    if (!(poTotal > 0)) throw new Error('No grand total on the PO row.');
    await h.step('Choose Receive goods on its row.', () => poRow.getByRole('button', { name: 'Receive goods' }).click());
    await page.locator('#grn-lines-list tbody tr').first().waitFor({ timeout: 15000 });
    await h.step(`ASN Reference: ${state.asn.number}, then Load Items from ASN. The lines become what the vendor shipped: 90.`, async () => {
      await h.type('#grn-asn', state.asn.id);
      await page.keyboard.press('Escape');
      await page.locator('#grn-load-asn-btn').click();
      await page.locator('#grn-lines-list tbody tr').first().waitFor({ timeout: 15000 });
      await page.waitForTimeout(800);
    }, '#grn-asn');
    await h.note('Count what is really on the truck. Here it matches the ASN: 90 units, 10 short of the PO.');
    const total = Math.round(poTotal * 90) / 100;
    const invoiceNo = `INV-${slug(state.tag).toUpperCase()}-ASN-${String(number).split('/').pop()}`;
    await h.step(`Key the vendor's invoice for the 90 units: ${invoiceNo}, ${total.toFixed(2)} incl. GST.`, async () => {
      await h.type('#grn-inv-no', invoiceNo);
      await page.locator('#grn-inv-date').fill(new Date().toISOString().slice(0, 10));
      await h.type('#grn-inv-amount', total.toFixed(2));
    }, '#grn-inv-no');
    const saved = await h.step('Save the receipt.', () => h.post('/api/v1/doc/GRN', () => page.locator('#grn-create-btn').click()), '#grn-create-btn');
    const base = `/api/v1/grn-steps/${encodeURIComponent(saved.id)}`;
    const code = saved.code || saved.grn_number || saved.id;
    const verify = page.locator('[data-gs="verify"]');
    await verify.waitFor({ timeout: 15000 });
    await h.step('Verify the quantity and price in hand.', () => h.post(`${base}/verify`, () => verify.click()), '[data-gs="verify"]');
    const price = page.locator('[data-gs="price"]');
    await price.waitFor();
    await h.step('Check prices.', () => h.post(`${base}/price`, () => price.click()), '[data-gs="price"]');
    const postBtn = page.locator('[data-gs="post-child"]').first();
    await postBtn.waitFor();
    await h.step('Enter the MRP: 25.', async () => {
      const boxes = page.locator('.gs-child input[data-field="mrp"]');
      for (let i = 0, n = await boxes.count(); i < n; i++) {
        await boxes.nth(i).fill(''); await boxes.nth(i).pressSequentially('25', { delay: 55 });
        await boxes.nth(i).press('Tab');
        await page.waitForTimeout(300);
      }
    }, '.gs-child');
    const key = await postBtn.getAttribute('data-child');
    await h.step(`Save and post ${code}/${key}. 90 units go into stock.`, () =>
      h.post(`${base}/post/${encodeURIComponent(key)}`, () => postBtn.click()), '[data-gs="post-child"]');
    const leave = page.locator('[data-gs="leave"]');
    await leave.waitFor({ timeout: 15000 });
    await h.step('Leave the invoice in Payables.', () => leave.click(), '[data-gs="leave"]');
    state.grn_asn = { id: saved.id, code, child: key };
    await h.note(`${code}/${key} is posted: 90 units in stock. PO ${number} keeps the other 10 open.`);
    return `GRN ${code}/${key} posted for 90 of 100`;
  },

  po_short_close: async (page, h, state) => {
    if (!state.po?.id) throw new Error('Record an approved PO first.');
    const number = state.po.number || state.po.id;
    await h.open('/#/view/purchase-orders', 'The vendor cannot send the last 10. The buyer closes the open balance so the PO stops waiting for them.');
    const poRow = await showRowById(page, h, state.po.id, `PO ${number}: 10 units still open.`);
    await h.step('Open the ⋯ menu on its row and choose Balance.', async () => {
      await poRow.locator('.row-menu-btn').click();
      await page.getByRole('menuitem', { name: 'Balance' }).click();
    }, '.row-menu-btn');
    await page.locator('#po-sc-btn').waitFor();
    await h.note('Each line: ordered, received, accepted, rejected, damaged, returned, short-closed and open. This is where a receipt that does not match the PO shows.');
    await h.step('Reason: the vendor has no stock (CAN-NO-STOCK), and a note.', async () => {
      const reason = page.locator('#po-sc-reason');
      const value = await reason.locator('option', { hasText: 'CAN-NO-STOCK' }).first().getAttribute('value');
      await reason.selectOption(value);
      await h.type('#po-sc-note', 'Vendor short-shipped; balance not coming');
    }, '#po-sc-reason');
    await h.step('Short-close, and confirm.', async () => {
      await h.post(`/api/v1/procurement/purchase-order/${encodeURIComponent(state.po.id)}/short-close`, async () => {
        await page.locator('#po-sc-btn').click();
        await confirmDialog(page);
      });
    }, '#po-sc-btn');
    await page.locator('#custom-dialog-container:not(.hidden)', { hasText: 'closed' }).waitFor();
    await page.waitForTimeout(2000);
    await confirmDialog(page);
    await page.waitForTimeout(1200);
    await showRowById(page, h, state.po.id, `PO ${number} is Closed: it takes no more receipts.`);
    return `PO ${number} short-closed: 10 units`;
  },

  // 472.3: a cycle count with a difference - the reason, the count, the
  // reconcile, the store manager's approval - and what the stock is worth.
  count_reason_setup: async (page, h, state) => {
    const description = `Miscount or misplaced stock ${state.tag}`;
    await h.open('/#/setup/ReasonCode', 'A count that differs from the books needs a reason. Set up a Cycle Count Variance reason once (Setup, Reason Code).');
    await h.step('Choose New Reason Code. The system gives it its code.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    await h.step(`Description: ${description}.`, () => h.type('#dyn-field-ReasonCode-description', description), '#dyn-field-ReasonCode-description');
    await h.step('Category: Cycle Count Variance.', () => page.locator('#dyn-field-ReasonCode-category').selectOption({ label: 'Cycle Count Variance' }), '#dyn-field-ReasonCode-category');
    await h.step('Status: Active. Kind of loss or gain: Shrinkage.', async () => {
      await page.locator('#dyn-field-ReasonCode-status').selectOption({ label: 'Active' });
      await page.locator('#dyn-field-ReasonCode-loss_class').selectOption({ label: 'Shrinkage' });
    }, '#dyn-field-ReasonCode-status');
    const reply = await h.step('Save.', () => h.saveDoc('ReasonCode'), '#dynamic-modal-form button[type="submit"]');
    const code = reply.code || reply.id;
    if (!code) throw new Error('The reason has no code.');
    // The shipped reasons fill the first pages; find the new one by its code.
    await h.type('#doc-table-search', code);
    await page.waitForTimeout(1200);
    await showRow(page, h, description, `Reason ${code} is saved for count differences.`);
    state.count_reason = { id: reply.id, code };
    return `Count reason ${code} saved`;
  },

  cycle_count_enter: async (page, h, state) => {
    if (!state.item?.id || !state.location?.name) throw new Error('Needs the item and location fixtures.');
    await h.open('/#/view/inventory', 'Count one item on the shelf. Start from Stock on Hand.');
    await h.step(`Search its barcode, ${state.item.barcode}.`, () => h.type('#inventory-search-input', state.item.barcode), '#inventory-search-input');
    const row = page.locator('#view-root tbody tr').filter({ hasText: state.location.name }).filter({ hasText: state.item.id }).first();
    await row.waitFor({ timeout: 15000 });
    const cols = await page.locator('#view-root thead th').allInnerTexts();
    const onHand = Number((await row.locator('td').nth(cols.findIndex(c => /on hand/i.test(c))).innerText()).replace(/[^\d.-]/g, ''));
    if (!(onHand > 2)) throw new Error(`Too little stock to count: ${onHand}.`);
    await outlineRow(page, h, row, `The item's row at ${state.location.name}.`);
    await h.step('Choose Count on its row.', () => row.locator('a[data-stock-task="count"]').click());
    const form = page.locator('#dynamic-modal.open #dyn-field-CycleCountLine-counted_qty');
    // Up to 0.39.0 Count lands on Cycle Count with a start button; 460.2 opens the count itself.
    const start = page.locator('#cyclecount-start-source-btn');
    await form.or(start).first().waitFor({ timeout: 15000 });
    if (!(await form.isVisible())) await h.step('Start blind count for this item. The count opens with the item and the store filled in.', () => start.click(), '#cyclecount-start-source-btn');
    await form.waitFor({ timeout: 15000 });
    const counted = onHand - 2;
    await h.step(`Counted Qty: what is really on the shelf, ${counted}. Count first; do not copy the books.`, () => h.type('#dyn-field-CycleCountLine-counted_qty', String(counted)), '#dyn-field-CycleCountLine-counted_qty');
    const session = await page.locator('#dyn-field-CycleCountLine-count_session').inputValue();
    const reply = await h.step('Save. The count session number is given for you.', () => h.saveDoc('CycleCountLine'), '#dynamic-modal-form button[type="submit"]');
    await showRow(page, h, session, `Counted ${counted}, saved in session ${session}.`);
    state.count = { id: reply.id, session, counted, book: onHand };
    return `Counted ${counted} of ${state.item.name}`;
  },

  cycle_count_reconcile: async (page, h, state) => {
    if (!state.count?.session || !state.count_reason?.id) throw new Error('Record count_reason_setup and cycle_count_enter first.');
    await h.open('/#/view/cycle-count', 'The stock controller compares the count with the books (Inventory, Cycle Count).');
    await h.step(`Count Session: ${state.count.session}.`, () => h.type('#cyclecount-session', state.count.session), '#cyclecount-session');
    await h.step('Reconcile Session. A count that matches posts at once; a difference goes to the store manager.', () =>
      h.post('/api/v1/wms/cycle-count/reconcile', () => page.locator('#cyclecount-reconcile-btn').click()), '#cyclecount-reconcile-btn');
    const line = page.locator('#cyclecount-lines tbody tr').first();
    await line.waitFor({ timeout: 15000 });
    await outlineRow(page, h, line, `Books ${state.count.book}, counted ${state.count.counted}: 2 short. It waits for approval.`);
    await h.step(`Reason: ${state.count_reason.code}, miscount or misplaced stock.`, () =>
      h.post('/api/v1/wms/cycle-count/variance-reason', () => page.locator('.cc-reason').first().selectOption(state.count_reason.id)), '.cc-reason');
    await page.waitForTimeout(1200);
    await h.note('Nothing changes in stock until the store manager approves the difference.');
    return `Count reconciled: 2 short, sent for approval`;
  },

  cycle_count_approve: async (page, h, state) => {
    if (!state.count?.id) throw new Error('Record cycle_count_reconcile first.');
    await h.open('/#/view/approvals', 'The store manager signs in with their own account. The count difference is in their approvals.');
    const row = page.locator('#inbox-approvals tbody tr').filter({ has: page.locator(`[data-act-args*="${state.count.id}"]`) }).first();
    await row.waitFor();
    await outlineRow(page, h, row, 'The count: the item, the store and the difference.');
    await h.step('Approve. The difference posts: stock now matches the shelf.', async () => {
      const reply = await h.post('/api/v1/approval/decide', () => row.getByRole('button', { name: 'Approve' }).click());
      if (reply.decision && reply.decision !== 'Approved') throw new Error('Count approval did not complete.');
    });
    await page.waitForTimeout(1200);
    await h.open('/#/view/inventory', 'Back in Stock on Hand, the item shows what was counted.');
    await h.type('#inventory-search-input', state.item.barcode);
    // A manager of one store sees no Store column: the row is the item's.
    const stock = page.locator('#view-root tbody tr').filter({ hasText: state.item.id }).first();
    await outlineRow(page, h, stock, `On hand at ${state.location.name} is now ${state.count.counted}.`);
    return `Count difference approved and posted`;
  },

  stock_valuation: async (page, h, state) => {
    if (!state.item?.id) throw new Error('Needs the item fixture.');
    await h.open('/#/view/reports:report-catalog', 'What is the stock worth? The Inventory Valuation report answers it (Reports, Report Catalog).');
    await page.locator('#rc-report-select').waitFor();
    await h.step('Report: Inventory Valuation.', () => page.locator('#rc-report-select').selectOption('inventory-valuation'), '#rc-report-select');
    await h.step('Run.', () => page.locator('#rc-run-btn').click(), '#rc-run-btn');
    await showRow(page, h, state.item.id, 'Each row: the quantity on hand, its cost and its value. The total is the stock value on the books.');
    return 'Inventory Valuation run';
  },

  // 472.3: the company's own masters - its legal entity, a number series and
  // a GST rate (HSN code).
  legal_entity_setup: async (page, h, state) => {
    await h.open('/#/setup/LegalEntity', 'The company itself: its legal entity holds the GSTIN, address and bank details printed on every invoice (Setup, Legal Entity).');
    const row = page.locator('#view-root tbody tr').filter({ has: page.locator('[data-doc-action="edit"]') }).first();
    await row.waitFor();
    const id = await row.locator('[data-doc-action="edit"]').first().getAttribute('data-doc-id');
    await outlineRow(page, h, row, 'The company was created at sign-up with its name and GSTIN. Fill in the rest once.');
    await h.step('Open it.', () => row.locator('[data-doc-action="edit"]').first().click());
    await page.locator('#dynamic-modal.open').waitFor();
    await h.step('Address, city, state and PIN code, as registered for GST.', async () => {
      await h.type('#dyn-field-LegalEntity-address', '12 MG Road');
      await h.type('#dyn-field-LegalEntity-city', 'Bengaluru');
      await page.locator('#dyn-field-LegalEntity-state').selectOption({ label: 'Karnataka' });
      await h.type('#dyn-field-LegalEntity-pincode', '560001');
    }, '#dyn-field-LegalEntity-address');
    await h.step('Phone and email to print on invoices.', async () => {
      await h.type('#dyn-field-LegalEntity-contact_phone', '9876543210');
      await h.type('#dyn-field-LegalEntity-email', 'accounts@training.example');
    }, '#dyn-field-LegalEntity-contact_phone');
    await h.step('Bank name, account number and IFSC, printed for payment.', async () => {
      await h.type('#dyn-field-LegalEntity-bank_name', 'Training Bank');
      await h.type('#dyn-field-LegalEntity-bank_account', '50100012345678');
      await h.type('#dyn-field-LegalEntity-bank_ifsc', 'HDFC0001234');
    }, '#dyn-field-LegalEntity-bank_name');
    await h.step('Terms printed on invoices.', () => h.type('#dyn-field-LegalEntity-print_terms', 'Exchange within 7 days with the bill.'), '#dyn-field-LegalEntity-print_terms');
    await h.step('Save.', async () => {
      await h.post(`/api/v1/doc/LegalEntity/${encodeURIComponent(id)}`, () => page.locator('#dynamic-modal-form button[type="submit"]').click());
      await page.waitForFunction(() => !document.querySelector('#dynamic-modal')?.classList.contains('open'));
    }, '#dynamic-modal-form button[type="submit"]');
    await showRow(page, h, id, `Legal entity ${id} is complete: its details print on every invoice.`);
    state.entity = { id };
    return `Legal entity ${id} completed`;
  },

  number_series_setup: async (page, h, state) => {
    await h.open('/#/view/prefix-configs', 'Every document number comes from a series (Setup, Prefix Configurations). A GST invoice number may be at most 16 characters.');
    await h.step('Group: Sales.', () => page.locator('#prefix-group-filter').selectOption({ label: 'Sales' }), '#prefix-group-filter');
    const edit = page.locator(`[data-act="editPrefixConfig"][data-act-args='["SI"]']`);
    const row = page.locator('#view-root tbody tr').filter({ has: edit }).first();
    await row.waitFor();
    await outlineRow(page, h, row, 'Sales invoice: the next number has 17 characters, and the screen warns that GST allows 16.');
    await h.step('Choose Edit.', () => edit.click());
    await page.locator('#edit-prefix-padding').waitFor();
    await h.note('Prefix, separator, number length, the year and the store code make the number. The preview shows the next one.');
    await h.step('Number length: 4 digits. The next number becomes 16 characters.', async () => {
      await h.type('#edit-prefix-padding', '4');
      await page.waitForTimeout(1500);
    }, '#edit-prefix-padding');
    await h.step('Save Series.', () => h.post('/api/v1/prefix', () => page.getByRole('button', { name: 'Save Series' }).click()), 'button[type="submit"]');
    await page.waitForTimeout(1500);
    const after = page.locator('#view-root tbody tr').filter({ has: page.locator(`[data-act="editPrefixConfig"][data-act-args='["SI"]']`) }).first();
    await outlineRow(page, h, after, 'Sales invoice numbers now fit the GST limit. Numbers already issued do not change.');
    return 'Sales invoice series set to 4 digits';
  },

  hsn_setup: async (page, h, state) => {
    await h.open('/#/setup/HSNCode', 'An item\'s GST rate comes from its HSN or SAC code (Setup, HSN Code). Add each code the business sells.');
    await h.step('Choose New HSN Code.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    await h.step('HSN / SAC Code: 6109, knitted T-shirts.', async () => {
      await h.type('#dyn-field-HSNCode-hsn', '6109');
      await h.type('#dyn-field-HSNCode-description', 'T-shirts and vests, knitted');
    }, '#dyn-field-HSNCode-hsn');
    await h.step('Default GST Rate: 5%.', () => h.type('#dyn-field-HSNCode-gst_rate', '5'), '#dyn-field-HSNCode-gst_rate');
    const status = page.locator('#dyn-field-HSNCode-status');
    if (await status.count()) await status.selectOption({ label: 'Active' });
    const reply = await h.step('Save.', () => h.saveDoc('HSNCode'), '#dynamic-modal-form button[type="submit"]');
    await showRow(page, h, '6109', 'HSN 6109 at 5% GST: an item given this code is taxed at 5%.');
    state.hsn = { id: reply.id, hsn: '6109' };
    return 'HSN 6109 saved at 5% GST';
  },

  // 472.3: goods received fail their inspection; the decision holds them and
  // raises a non-conformance report.
  inspection_fail_dispose: async (page, h, state) => {
    const grn = state.grn_asn || state.grn;
    if (!grn?.id || !state.hold_code) throw new Error('Needs a posted GRN and a Quality hold code.');
    await h.open('/#/view/manufacturing:quality', 'Goods received fail their quality check. Record the inspection, then decide what happens to the stock.');
    await openNew(page, h, 'qi-screen', 'New Inspection');
    await page.locator('#qi-type').waitFor();
    await h.step('Inspecting: goods received (GRN).', () => page.locator('#qi-type').selectOption({ label: 'Goods received (GRN)' }), '#qi-type');
    const grnRef = grn.code || grn.id;
    await h.step(`GRN: ${grnRef}.`, async () => {
      await h.type('#qi-source', grnRef);
      await page.waitForTimeout(900);
      const opt = page.locator('.typeahead-menu .typeahead-item').filter({ hasText: grnRef }).first();
      if (await opt.count()) await opt.click(); else await page.keyboard.press('Escape');
    }, '#qi-source');
    await page.waitForTimeout(800);
    if (!(await page.locator('#qi-item').inputValue())) await h.step(`Item: ${state.item.name}.`, () => pickItem(page, h, '#qi-item', state.item), '#qi-item');
    if (!(await page.locator('#qi-loc').inputValue())) await h.step(`Location: ${state.location.name}.`, () => pick(page, h, '#qi-loc', state.location.name.split(' ')[0], state.location.name), '#qi-loc');
    await h.step('Quantity inspected: 5. Defects found: 2.', async () => {
      await h.type('#qi-qty', '5');
      await h.type('#qi-defects', '2');
    }, '#qi-qty');
    await h.step('One reading: packing. Torn, Fail.', async () => {
      const r = page.locator('#qi-readings tr').first();
      await r.locator('.rd-param').pressSequentially('Packing', { delay: 40 });
      await r.locator('.rd-spec').pressSequentially('Sealed, undamaged', { delay: 40 });
      await r.locator('.rd-reading').pressSequentially('Torn', { delay: 55 });
      await r.locator('.rd-result').selectOption('Fail');
    }, '#qi-readings');
    await h.step('Remarks: what was found.', () => h.type('#qi-remarks', '2 of 5 cartons torn'), '#qi-remarks');
    const saved = await h.step('Record inspection. The result is Fail.', () =>
      h.post('/api/v1/quality/inspection', () => page.locator('#qi-save').click()), '#qi-save');
    const decideSel = `[data-qi-act="decide"][data-id="${saved.id}"]`;
    await page.locator(decideSel).waitFor({ timeout: 15000 });
    await outlineRow(page, h, page.locator('#view-root tbody tr').filter({ has: page.locator(decideSel) }).first(),
      `${saved.code || saved.id}: Fail. A failed incoming inspection is decided here, on its row.`);
    await h.step('Choose Decide.', () => page.locator(decideSel).click(), decideSel);
    await page.locator('select#qd-disp').waitFor();
    await h.note('Hold stock, Rework, or Use as-is by concession. A fail always raises a non-conformance report.');
    await h.step(`Decision: Hold stock, hold code ${state.hold_code}, and a note.`, async () => {
      await page.locator('select#qd-disp').selectOption('Hold stock');
      await page.locator('#qd-code').selectOption(state.hold_code);
      await h.type('#qd-note', 'Held until the vendor replaces the torn cartons');
    }, 'select#qd-disp');
    const out = await h.step('Record decision.', () =>
      h.post(`/api/v1/quality/inspection/${encodeURIComponent(saved.id)}/dispose`, () => page.getByRole('button', { name: 'Record decision' }).click()));
    await page.waitForTimeout(1500);
    await showRow(page, h, saved.code || saved.id, `Held: the stock cannot be sold or issued until a hold release is approved.${out.ncr_id ? ' A non-conformance report is raised too.' : ''}`);
    state.qi_fail = { id: saved.id, hold: out.hold_id, ncr: out.ncr_id };
    return `Failed inspection: ${state.item.name} stock held`;
  },

  // 472.3: an asset leaves the books; an appraisal from cycle to review.
  asset_dispose: async (page, h, state) => {
    if (!state.asset?.id) throw new Error('Record asset_register first.');
    await h.open('/#/view/assets', 'An asset is sold or scrapped. Dispose of it, so the books stop carrying it.');
    const row = () => page.locator('#view-root tbody tr').filter({ hasText: state.asset.id }).first();
    await showRow(page, h, state.asset.id, `Asset ${state.asset.id} is Capitalised: it is on the books.`);
    await h.step('Choose Dispose.', () => row().locator('[data-asset-action="dispose"]').click());
    await page.locator('#asset-dispose-type').waitFor();
    await h.step('How is it leaving: Sold.', () => page.locator('#asset-dispose-type').selectOption('Sale'), '#asset-dispose-type');
    await h.step('Proceeds: 500, received into 1100 Cash/Bank Account.', async () => {
      await h.type('#asset-dispose-proceeds', '500');
      await page.waitForTimeout(1200);
    }, '#asset-dispose-proceeds');
    await h.note('The panel shows the book value - cost less depreciation - and the gain or loss on the sale.');
    await h.step('Confirm. The entry it will post is shown before anything posts.', async () => {
      await page.locator('#asset-action-confirm').click();
      await page.locator('#custom-dialog-container:not(.hidden)').waitFor();
      await page.waitForTimeout(3500); // time to read the entry
    }, '#asset-action-confirm');
    await h.step('Dispose asset.', () => h.post('/api/v1/assets/dispose', () => confirmDialog(page)));
    await page.waitForTimeout(1200);
    await showRow(page, h, state.asset.id, 'Disposed: the asset is off the books, and the gain or loss is posted.');
    return `Asset ${state.asset.id} disposed`;
  },

  appraisal_cycle_setup: async (page, h, state) => {
    await h.open('/#/view/hr:appraisals', 'An appraisal runs in a cycle: its period and the KRAs everyone is rated on (HR, Appraisals).');
    await h.step('Choose Manage cycles, then New Appraisal Cycle.', async () => {
      await page.locator('#hr-apr-cycles').click();
      await page.locator('#doc-create-button').click();
    }, '#hr-apr-cycles');
    await page.locator('#dynamic-modal.open').waitFor();
    const name = page.locator('#dyn-field-AppraisalCycle-code');
    const cycleName = `H2 2026-27 ${state.tag}`;
    if ((await name.getAttribute('readonly')) === null && !(await name.isDisabled())) await h.step(`Cycle Name: ${cycleName}.`, () => h.type('#dyn-field-AppraisalCycle-code', cycleName), '#dyn-field-AppraisalCycle-code');
    await h.step('Period: 1 October 2026 to 31 March 2027.', async () => {
      // Escape here closed the whole form, not just the date picker; Tab moves on.
      await page.locator('#dyn-field-AppraisalCycle-period_start').fill('2026-10-01');
      await page.keyboard.press('Tab');
      await page.locator('#dyn-field-AppraisalCycle-period_end').fill('2027-03-31');
      await page.keyboard.press('Tab');
    }, '#dyn-field-AppraisalCycle-period_start');
    await h.step('KRAs and their weights: Sales target 60, Customer service 40.', async () => {
      const add = page.locator('#dynamic-modal button', { hasText: 'Add Line' });
      for (const [kra, w] of [['Sales target', '60'], ['Customer service', '40']]) {
        await add.click();
        const line = page.locator('#dynamic-modal [data-line-key="kra"]').last();
        await line.pressSequentially(kra, { delay: 40 });
        await page.locator('#dynamic-modal [data-line-key="weight"]').last().pressSequentially(w, { delay: 60 });
      }
    }, '#dynamic-modal [data-line-key="kra"]');
    await h.step('Status: Active.', () => page.locator('#dyn-field-AppraisalCycle-status').selectOption({ label: 'Active' }), '#dyn-field-AppraisalCycle-status');
    const reply = await h.step('Save.', () => h.saveDoc('AppraisalCycle'), '#dynamic-modal-form button[type="submit"]');
    const code = reply.code || reply.id;
    // Saving returns to Appraisals with the new cycle chosen, every employee Not started.
    const cycle = page.locator('#hr-apr-cycle');
    await cycle.waitFor({ timeout: 15000 });
    await page.waitForTimeout(800);
    if ((await cycle.inputValue()) !== reply.id) await cycle.selectOption(reply.id); // an older cycle may be chosen first
    await page.waitForTimeout(800);
    await cycle.evaluate(e => { e.scrollIntoView({ block: 'center' }); e.style.outline = '3px solid #f6c85f'; });
    await h.note(`Cycle ${code} is Active, with its KRAs. Every employee shows Not started: appraisals can begin.`);
    state.appraisal_cycle = { id: reply.id, code };
    return `Appraisal cycle ${code} active`;
  },

  appraisal_draft: async (page, h, state) => {
    if (!state.appraisal_cycle?.id || !state.employee?.name) throw new Error('Record appraisal_cycle_setup and employee_setup first.');
    await h.open('/#/view/hr:appraisals', 'The appraiser rates the employee against the cycle\'s KRAs (HR, Appraisals).');
    await h.step(`Appraisal cycle: ${state.appraisal_cycle.code}.`, () => page.locator('#hr-apr-cycle').selectOption(state.appraisal_cycle.id), '#hr-apr-cycle');
    const row = page.locator('#view-root tbody tr').filter({ hasText: state.employee.name }).first();
    await row.waitFor({ timeout: 15000 });
    await outlineRow(page, h, row, `${state.employee.name}: Not started.`);
    await h.step('Choose Start.', () => row.locator('[data-hr-apr-start]').click());
    await page.locator('[data-hr-apr-self="0"]').waitFor();
    await h.step('Self ratings, out of 5, as the employee gave them: 4 and 4.', async () => {
      await h.type('[data-hr-apr-self="0"]', '4');
      await h.type('[data-hr-apr-self="1"]', '4');
    }, '[data-hr-apr-self="0"]');
    await h.step('Manager ratings: 4 for sales, 5 for service. The weighted overall is worked out.', async () => {
      await h.type('[data-hr-apr-mgr="0"]', '4');
      await h.type('[data-hr-apr-mgr="1"]', '5');
      await page.waitForTimeout(1000);
    }, '[data-hr-apr-mgr="0"]');
    await h.step('Manager comments.', () => h.type('#hr-apr-comments', 'Met the sales target; customers ask for her by name.'), '#hr-apr-comments');
    await h.step('Submit for review. A reviewer, not the appraiser, approves it.', () =>
      h.post('/api/v1/approval/submit', () => page.locator('[data-hr-apr-act="submit"]').click()), '[data-hr-apr-act="submit"]');
    await page.waitForTimeout(1500);
    const after = page.locator('#view-root tbody tr').filter({ hasText: state.employee.name }).first();
    const open = after.locator('[data-hr-apr-open]');
    await open.waitFor({ timeout: 15000 });
    state.appraisal = { id: await open.getAttribute('data-hr-apr-open') };
    await outlineRow(page, h, after, 'Submitted for review: it waits on the reviewer.');
    return `Appraisal for ${state.employee.name} submitted for review`;
  },

  appraisal_review: async (page, h, state) => {
    if (!state.appraisal?.id) throw new Error('Record appraisal_draft first.');
    await h.open('/#/view/hr:appraisals', 'The reviewer signs in with their own account and opens the appraisal.');
    await page.locator('#hr-apr-cycle').selectOption(state.appraisal_cycle.id).catch(() => {});
    const open = page.locator(`[data-hr-apr-open="${state.appraisal.id}"]`);
    await open.waitFor({ timeout: 15000 });
    await outlineRow(page, h, page.locator('#view-root tbody tr').filter({ has: open }).first(), `${state.employee.name}: Submitted for review.`);
    await h.step('Choose Open. The ratings and comments show; the reviewer may change the manager ratings.', () => open.click());
    const approve = page.locator('[data-hr-apr-act="approve"]');
    await approve.waitFor();
    await h.step('Approve review.', () => h.post('/api/v1/approval/decide', () => approve.click()), '[data-hr-apr-act="approve"]');
    await page.waitForTimeout(1500);
    await showRow(page, h, state.employee.name, 'Reviewed: the appraisal is final.');
    return `Appraisal for ${state.employee.name} approved`;
  },

  // 472.3: a dock door, and a booked inbound appointment for the ASN's truck.
  dock_door_setup: async (page, h, state) => {
    await h.open('/#/setup/DockDoor', 'Trucks are booked onto dock doors. Set up each door once (Setup, Dock Door).');
    await h.step('Choose New Dock Door. The system gives it its code.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    await h.step(`Location: ${state.location.name}. Door type: Both, inbound and outbound.`, async () => {
      await page.locator('#dyn-field-DockDoor-location').selectOption({ label: state.location.name });
      await page.locator('#dyn-field-DockDoor-door_type').selectOption({ label: 'Both' });
    }, '#dyn-field-DockDoor-location');
    await h.step('Service window 09:00 to 18:00; one truck at a time.', async () => {
      await h.type('#dyn-field-DockDoor-service_window_start', '09:00');
      await h.type('#dyn-field-DockDoor-service_window_end', '18:00');
      await h.type('#dyn-field-DockDoor-max_concurrent_appointments', '1');
    }, '#dyn-field-DockDoor-service_window_start');
    await page.locator('#dyn-field-DockDoor-status').selectOption({ label: 'Active' });
    const reply = await h.step('Save.', () => h.saveDoc('DockDoor'), '#dynamic-modal-form button[type="submit"]');
    const code = reply.code || reply.id;
    await showRow(page, h, code, `Dock door ${code} is Active at ${state.location.name}.`);
    state.dock_door = { id: reply.id, code };
    return `Dock door ${code} saved`;
  },

  inbound_appointment: async (page, h, state) => {
    if (!state.dock_door?.code || !state.asn?.number) throw new Error('Record dock_door_setup and asn_create first.');
    await h.open('/#/view/appointment-calendar', 'The vendor\'s truck is booked onto a door and a time, so receiving is ready for it (Warehouse, Appointment Calendar).');
    await h.step('Choose + New Appointment.', () => page.locator('#cal-new-btn').click(), '#cal-new-btn');
    await page.locator('#cal-door').waitFor();
    await h.step(`Dock Door: ${state.dock_door.code}. Type: Inbound.`, async () => {
      await pick(page, h, '#cal-door', state.dock_door.code, state.dock_door.code);
      await page.locator('#cal-type').selectOption('Inbound');
    }, '#cal-door');
    const trailer = 'KA01AB1234';
    await h.step(`Carrier Blue Dart, trailer ${trailer}.`, async () => {
      await h.type('#cal-carrier', 'Blue Dart');
      await h.type('#cal-trailer', trailer);
    }, '#cal-carrier');
    await h.step(`The ASN it brings: ${state.asn.number}. Receiving follows it.`, () => pick(page, h, '#cal-asn', state.asn.number, state.asn.number), '#cal-asn');
    const tomorrow = new Date(Date.now() + 86400000);
    const day = `${tomorrow.getFullYear()}-${String(tomorrow.getMonth() + 1).padStart(2, '0')}-${String(tomorrow.getDate()).padStart(2, '0')}`;
    await h.step('Tomorrow, 10:00 to 11:00.', async () => {
      await page.locator('#cal-appt-date').fill(day);
      await page.locator('#cal-start').fill('10:00'); // a time box takes its 24-hour value; typing left AM/PM empty
      await page.locator('#cal-end').fill('11:00');
    }, '#cal-appt-date');
    await h.step('Save.', () => h.post('/api/v1/doc/Appointment', () => page.locator('#cal-save-btn').click()), '#cal-save-btn');
    await h.step('Go to tomorrow on the calendar.', async () => {
      await page.locator('#cal-date').fill(day);
      await page.locator('#cal-date').dispatchEvent('change');
      await page.waitForTimeout(1500);
    }, '#cal-date');
    const chip = page.locator('#view-root div', { hasText: trailer }).last();
    await chip.waitFor({ timeout: 15000 });
    await chip.evaluate(e => { e.scrollIntoView({ block: 'center' }); e.style.outline = '3px solid #f6c85f'; e.style.outlineOffset = '2px'; });
    await h.note(`Booked: ${state.dock_door.code}, tomorrow 10:00, trailer ${trailer}, bringing ${state.asn.number}.`);
    return `Inbound appointment booked on ${state.dock_door.code}`;
  },

  // 472.3: an order arriving from a sales channel waits for Accept; a customer
  // sends back part of a shipped online order.
  channel_order_accept: async (page, h, state) => {
    if (!state.item?.id) throw new Error('Needs the item fixture.');
    const ref = `WEB-${slug(state.tag).toUpperCase()}-${Date.now().toString().slice(-5)}`;
    const customer = `SOP Web Customer ${state.tag}`;
    // The order arrives from the website, as a connector delivers it: no one keys it in.
    await h.open('/#/view/oms', 'Orders from a sales channel - the website, a marketplace - arrive by themselves and wait for Accept.');
    const arrived = await page.evaluate(async body => {
      const r = await apiFetch('/api/v1/orders', { method: 'POST', body: JSON.stringify(body) });
      return { ok: r.ok, status: r.status, data: await r.json().catch(() => ({})) };
    }, { channel: 'Website', channel_order_id: ref, customer_name: customer, customer_phone: '9876543211', shipping_address: '45 Brigade Road',
      shipping_city: 'Bengaluru', shipping_state: 'Karnataka', shipping_pincode: '560025', payment_status: 'Confirmed',
      lines: [{ sku: state.item.id, qty: 1, unit_price: 25 }] });
    if (!arrived.ok) throw new Error(`The website order was refused (${arrived.status}): ${JSON.stringify(arrived.data).slice(0, 200)}`);
    const orderId = arrived.data.order_id;
    await h.open('/#/view/oms:pending', 'Order Management, Pending Orders: what has arrived and is not accepted yet.');
    const accept = page.locator(`[data-pending-act="accept"][data-id="${orderId}"]`);
    await accept.waitFor({ timeout: 15000 });
    await outlineRow(page, h, page.locator('#view-root tbody tr').filter({ has: accept }).first(),
      `Website order ${ref}: its source, customer, lines and value. Its stock is already reserved.`);
    await h.note('Check it can be fulfilled. Reject sends it back with a reason; Accept sends it to the warehouse.');
    await h.step('Accept. The order goes to Pick.', () => h.post('/api/v1/oms/orders/bulk', () => accept.click()), `[data-pending-act="accept"][data-id="${orderId}"]`);
    await page.waitForTimeout(1500);
    await h.open('/#/view/oms', 'Back in the order queue:');
    await showOrderRow(page, h, orderId, 'Released', `Released: the warehouse picks it like any other order. Its source shows Website, with the site's own reference ${ref}.`);
    state.channel_order = { id: orderId, ref, customer };
    return `Website order ${ref} accepted and Released`;
  },

  oms_customer_return: async (page, h, state) => {
    if (!state.oms_order?.id) throw new Error('Record oms_manual_order and fulfillment_dispatch first.');
    const o = state.oms_order;
    await h.open('/#/view/oms', 'A customer sends back part of an online order that was shipped. Raise the return from the order.');
    await showOrderRow(page, h, o.id, null, `${o.customer}'s order: shipped.`);
    await h.step('Open the order.', () => page.locator(`[data-open-order="${o.id}"]`).first().click());
    const ret = page.locator('[data-action="return"]');
    await ret.waitFor({ timeout: 15000 });
    await h.step('Choose Return / RTO.', () => ret.click(), '[data-action="return"]');
    await page.locator('#oms-return-modal').waitFor();
    await h.step('Type: Customer return. Return 1 of the 2 shipped.', async () => {
      await page.locator('#oms-ret-type').selectOption('Customer Return');
      await page.locator('#oms-return-modal .oms-ret-qty').first().fill('1');
    }, '#oms-return-modal .oms-ret-qty');
    await h.step(`Back to store: ${state.location.name}.`, () => pick(page, h, '#oms-ret-loc', state.location.name.split(' ')[0], state.location.name), '#oms-ret-loc');
    const raised = await h.step('Raise return, with its reason.', () => h.post('/api/v1/returns', async () => {
      await page.locator('#oms-return-modal [data-ret-save]').click();
      const rp = page.locator('#rp-code');
      if (await rp.waitFor({ timeout: 3000 }).then(() => true).catch(() => false)) {
        const value = await rp.locator('option', { hasText: 'SR-DEFECT' }).first().getAttribute('value');
        await rp.selectOption(value);
        await page.locator('#rp-text').pressSequentially('Seam came apart', { delay: 40 });
        await rp.locator('xpath=ancestor::form').locator('button[type="submit"]').click();
      }
    }), '#oms-return-modal [data-ret-save]');
    await page.waitForTimeout(1500);
    await h.open('/#/view/returns', 'It waits under Returns, like a return made at the till: approve, receive, inspect, refund.');
    await page.locator('#returns-filter').selectOption('all').catch(() => {});
    await page.waitForTimeout(1200);
    const rid = raised.return_request_id || raised.id;
    await showRowById(page, h, rid, `The return for ${o.customer}: Requested.`);
    state.oms_return = { id: rid };
    return `Customer return raised on order ${o.ref || o.id}`;
  },

  // 472.3: the periodic access review, and a customer notification template.
  access_review: async (page, h, state) => {
    await h.open('/#/view/audit-logs:security-access', 'Every few months, someone confirms who still needs access (Logs, Access Review).');
    await h.note('Privileged sessions: who signed in with high rights, when and from where.');
    const review = page.locator('#view-root tbody tr').filter({ has: page.locator('[data-rv-ok]') });
    await review.first().waitFor();
    await outlineRow(page, h, review.filter({ has: page.locator('[data-rv-ok="manager1"]') }).first(),
      'Each user: role, stores, and when access was last reviewed. Overdue ones are marked.');
    for (const user of ['manager1', 'cashier1']) {
      await h.step(`${user} still needs this access: Confirm.`, () =>
        h.post('/api/v1/admin/security/access-reviews', () => page.locator(`[data-rv-ok="${user}"]`).click()), `[data-rv-ok="${user}"]`);
      await page.waitForTimeout(1200);
    }
    await h.note('Revoke asks for a reason and switches the user\'s access off at once.');
    await outlineRow(page, h, page.locator('#view-root tbody tr').filter({ has: page.locator('[data-rv-ok="cashier1"]') }).first(),
      'Confirmed, with who reviewed it and when. The next review falls due from today.');
    return 'Access review: manager1 and cashier1 confirmed';
  },

  notification_template: async (page, h, state) => {
    await h.open('/#/setup/NotificationTemplate', 'What the customer is told, and when, is a notification template (Setup, Notification Template).');
    await h.step('Choose New Notification Template.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    await h.step('Event: Refund Processed. Channel: SMS.', async () => {
      await page.locator('#dyn-field-NotificationTemplate-event').selectOption({ label: 'Refund Processed' });
      await page.locator('#dyn-field-NotificationTemplate-channel').selectOption({ label: 'SMS' });
    }, '#dyn-field-NotificationTemplate-event');
    const body = 'Your refund of Rs {{amount}} for order {{order_id}} (return {{return_request_id}}) is done. - Training Retail';
    await h.step('The message, with the order\'s details filled in where the braces are.', () => h.type('#dyn-field-NotificationTemplate-body_template', body), '#dyn-field-NotificationTemplate-body_template');
    await page.locator('#dyn-field-NotificationTemplate-status').selectOption({ label: 'Active' });
    const reply = await h.step('Status Active, and Save.', () => h.saveDoc('NotificationTemplate'), '#dynamic-modal-form button[type="submit"]');
    const code = reply.code || reply.id;
    await showRow(page, h, code, `Template ${code}: when a refund is processed, the customer gets this SMS, once an SMS provider is connected.`);
    return `Notification template ${code} saved`;
  },

  // 472.3: product photos in bulk - a ZIP of files named by item code and role.
  media_bulk_upload: async (page, h, state) => {
    if (!state.item?.id) throw new Error('Needs the item fixture.');
    // Two product photos, drawn here so the clip needs no outside files.
    const shot = await page.context().newPage();
    await shot.setViewportSize({ width: 800, height: 800 });
    const photo = async (bg, text) => {
      await shot.setContent(`<body style="margin:0;height:800px;display:flex;align-items:center;justify-content:center;background:${bg};font:bold 54px sans-serif;color:#fff;text-align:center">${text}</body>`);
      return shot.screenshot({ type: 'jpeg', quality: 85 });
    };
    const front = await photo('#1f6f8b', `${state.item.name}<br>front`);
    const side = await photo('#8b5a1f', `${state.item.name}<br>side`);
    await shot.close();
    const zipName = `product-photos-${slug(state.tag)}.zip`;
    const zipPath = path.join(fixtureDir(), zipName);
    fs.writeFileSync(zipPath, storedZip([
      { name: `${state.item.id}__main-image.jpg`, data: front },
      { name: `${state.item.id}__gallery.jpg`, data: side }]));
    await h.open('/#/view/pim:media-library', 'Product photos go in by the hundred as one ZIP file (PIM, Media Library).');
    await h.note(`Name each file by item code, two underscores and its role: ${state.item.id}__main-image.jpg, ${state.item.id}__gallery.jpg.`);
    await h.step(`Bulk upload: choose the ZIP, ${zipName}.`, () => page.locator('#pim-medlib-bulk-zip').setInputFiles(zipPath), '#pim-medlib-bulk-zip');
    const outcomes = await h.step('Upload ZIP. Each photo goes to its item, in its role.', () =>
      h.post('/api/v1/pim/media/bulk-upload', () => page.locator('#pim-medlib-bulk-upload-btn').click()), '#pim-medlib-bulk-upload-btn');
    const failed = (outcomes || []).filter(o => o.error);
    if (failed.length) throw new Error(`Upload refused: ${JSON.stringify(failed).slice(0, 300)}`);
    const result = page.locator('#pim-medlib-bulk-result table');
    await result.waitFor();
    await result.evaluate(e => { e.scrollIntoView({ block: 'center' }); e.style.outline = '3px solid #f6c85f'; });
    await h.note('2 of 2 uploaded: each file, its item and its role. A file that breaks a rule is listed with why; the rest still go in.');
    await h.step(`Find the item's photos: item code ${state.item.id}, Search.`, async () => {
      await pickItem(page, h, '#pim-medlib-item', state.item);
      await page.locator('#pim-medlib-search').click();
    }, '#pim-medlib-item');
    const card = page.locator('[data-medlib-card]').first();
    await card.waitFor({ timeout: 15000 });
    await page.waitForTimeout(1200);
    await card.evaluate(e => { e.scrollIntoView({ block: 'center' }); e.style.outline = '3px solid #f6c85f'; });
    await h.note('The main image leads on every screen and channel; gallery photos follow. A new main image replaces the old one.');
    return `2 photos uploaded for ${state.item.id}`;
  },

  // 472.3: planning - a min-max policy for the shop, a run, and the proposal
  // approved into a stock request.
  planning_policy_setup: async (page, h, state) => {
    if (!state.store?.id) throw new Error('Needs the shop fixture.');
    await h.open('/#/setup/PlanningPolicy', 'Planning keeps each store stocked between a minimum and a maximum. Set the rule once (Planning, Planning Policies).');
    await h.step('Choose New Planning Policy.', () => page.locator('#doc-create-button').click(), '#doc-create-button');
    await page.locator('#dynamic-modal.open').waitFor();
    await h.step(`Applies to: Location, ${state.store.name} (${state.store.id}).`, async () => {
      await page.locator('#dyn-field-PlanningPolicy-scope_type').selectOption({ label: 'Location' });
      await h.type('#dyn-field-PlanningPolicy-scope_value', state.store.id);
    }, '#dyn-field-PlanningPolicy-scope_type');
    await h.step('Policy type: Min-max. Minimum 20, maximum 50.', async () => {
      await page.locator('#dyn-field-PlanningPolicy-policy_type').selectOption({ label: 'Min-max' });
      await h.type('#dyn-field-PlanningPolicy-min_qty', '20');
      await h.type('#dyn-field-PlanningPolicy-max_qty', '50');
    }, '#dyn-field-PlanningPolicy-policy_type');
    await page.locator('#dyn-field-PlanningPolicy-status').selectOption({ label: 'Active' });
    const reply = await h.step('Status Active, and Save.', () => h.saveDoc('PlanningPolicy'), '#dynamic-modal-form button[type="submit"]');
    const code = reply.code || reply.id;
    await showRow(page, h, code, `Policy ${code}: below 20 at ${state.store.name}, planning proposes enough to reach 50.`);
    state.plan_policy = { id: reply.id, code };
    return `Planning policy ${code} saved`;
  },

  planning_run: async (page, h, state) => {
    if (!state.plan_policy?.id) throw new Error('Record planning_policy_setup first.');
    await h.open('/#/view/inventory-planning', 'Planning runs by itself every night. Run it now to see what it proposes (Planning).');
    await h.step('Run now, and confirm.', async () => {
      await h.post('/api/v1/planning/runs', async () => {
        await page.locator('#plan-run-now').click();
        await confirmDialog(page);
      });
    }, '#plan-run-now');
    await page.waitForTimeout(1500);
    await h.open('/#/view/inventory-planning:proposals', 'Proposals: what each location should get, from where, and how many.');
    // The For column shows the location code.
    const row = page.locator('#plan-lines-body tr').filter({ hasText: state.item.name }).filter({ hasText: state.store.id }).first();
    await row.waitFor({ timeout: 15000 });
    await outlineRow(page, h, row, `${state.item.name} for ${state.store.name}: below its minimum, so planning proposes a transfer from the warehouse up to 50.`);
    await h.step('Tick it, then Approve, and confirm.', async () => {
      await row.locator('[data-plan-pick]').check();
      await h.post('/api/v1/planning/lines/approve', async () => {
        await page.locator('#plan-approve').click();
        await confirmDialog(page);
      });
    }, '#plan-approve');
    await page.locator('#custom-dialog-container:not(.hidden)').waitFor();
    await page.waitForTimeout(2500); // what was made
    await confirmDialog(page);
    await page.waitForTimeout(1200);
    await h.note('Approved: the stock request goes to the warehouse, which accepts, packs and dispatches it as a transfer.');
    return `Planning proposal for ${state.store.name} approved`;
  },

  // 472.3: a torn label re-printed from the print history, with its reason.
  label_reprint: async (page, h, state) => {
    if (!state.grn?.id || !state.printer?.name) throw new Error('Record sticker_print_grn first.');
    await h.open('/#/view/stickers', 'A label was torn. Re-print it from the print history: a re-print always records why.');
    const row = page.locator('#view-root tbody tr').filter({ hasText: state.item.barcode }).filter({ has: page.locator('[data-sticker-reprint]') }).first();
    await row.waitFor({ timeout: 15000 });
    await outlineRow(page, h, row, 'The earlier print: item, printer, who printed it, how many, from which receipt, and when.');
    await h.step('Choose Reprint on its row. The same receipt, item, printer and copies load, and the preview opens.', () => row.locator('[data-sticker-reprint]').click());
    await page.locator('[data-stk-preview="print"]').waitFor({ timeout: 15000 });
    await page.waitForTimeout(1200);
    // A torn label is one label: the reprint loads the 100 printed before.
    await h.step('Only one label was torn. Close the preview.', () => page.locator('.modal-footer [data-stk-preview="close"], [data-stk-preview="close"]').last().click());
    await page.locator('[data-stk-preview="print"]').waitFor({ state: 'detached', timeout: 10000 }).catch(() => {});
    const line = page.locator('tr').filter({ has: page.locator('[data-source-copies]') }).filter({ hasText: state.item.id }).first();
    await h.step('Copies on the line: 1.', async () => {
      const copies = line.locator('[data-source-copies]');
      await copies.fill('');
      await copies.pressSequentially('1', { delay: 80 });
      await copies.press('Tab');
    }, '[data-source-copies]');
    await h.step('Reprint reason: Print damaged, and a note. It is kept in the print history.', async () => {
      const code = page.locator('#sticker-reprint-code');
      if (await code.evaluate(e => e.tagName === 'SELECT' && !e.classList.contains('hidden'))) {
        // The options show each reason's description; RPT-DAMAGED is "Print damaged".
        const has = await code.locator('option[value="RPT-DAMAGED"]').count();
        await code.selectOption(has ? { value: 'RPT-DAMAGED' } : { label: 'Print damaged' });
      }
      await page.locator('#sticker-reprint-reason').fill('Label torn in handling');
    }, '#sticker-reprint-reason');
    await h.step('Print on the line.', () => line.locator('[data-source-print-one]').click(), '[data-source-print-one]');
    const print = page.locator('[data-stk-preview="print"]');
    await print.waitFor({ timeout: 15000 });
    await page.waitForTimeout(1200);
    await h.step('The preview shows one label. Print.', () => h.post('/api/v1/stickers/print', () => print.click()), '[data-stk-preview="print"]');
    await page.waitForTimeout(2500);
    // Same address as the history: switch panes in the page (a goto to the same hash does not reload).
    await h.step('Back to Print history.', () => page.locator('[data-act="txnShowPane"][data-act-args*="sticker-print:list"]').first().click());
    await showRow(page, h, 'Label torn in handling', 'Re-printed: one label, by whom, when and why.');
    return `1 label re-printed for ${state.item.name}, reason kept`;
  },
};
