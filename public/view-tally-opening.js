// Item 340.10: opening balances from Tally - one file, a preview, then one
// opening entry approved on Home. engines/finance_opening_balances.go.
// Shared app services (apiFetch, showApiError, showToast, escapeHTMLText, state)
// come from the classic shell.

const tobEsc = v => escapeHTMLText(String(v ?? ''));
const tobMoney = p => (Number(p || 0) / 100).toLocaleString('en-IN', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
const tobCanPost = () => !!(state.permissions && (state.permissions.isAdmin || (state.permissions.capabilities && state.permissions.capabilities.has('finance.post'))));

function tobReadFile(input) {
  return new Promise(resolve => {
    const f = input.files && input.files[0];
    if (!f) { resolve(null); return; }
    const fr = new FileReader();
    fr.onload = () => resolve({ name: f.name, text: String(fr.result || '') });
    fr.readAsText(f);
  });
}

async function tobPost(url, body, failMsg) {
  const res = await apiFetch(url, { method: 'POST', body: JSON.stringify(body) });
  if (!res) return null;
  if (!res.ok) { await showApiError(res, failMsg); return null; }
  return res.json();
}

const tobTable = (head, rows) => rows.length === 0 ? '' : `<table><thead><tr>${head.map(h => `<th>${h}</th>`).join('')}</tr></thead><tbody>${
  rows.map(r => `<tr>${r.map(c => `<td>${tobEsc(c)}</td>`).join('')}</tr>`).join('')}</tbody></table>`;

async function renderTallyOpeningView(container) {
  const header = document.createElement('div');
  header.className = 'page-header';
  header.innerHTML = '<div class="page-title-section"><h1 class="page-title">Tally Opening</h1></div>';
  container.appendChild(header);
  const panel = document.createElement('div');
  panel.className = 'table-panel';
  container.appendChild(panel);

  const res = await apiFetch('/api/v1/finance/tally-opening');
  const st = res && res.ok ? await res.json() : { status: 'none' };
  const locked = st.status === 'Pending Approval' || st.status === 'Approved';
  const post = tobCanPost();
  let draft = null;

  const banner = locked ? `<p><b>${tobEsc(st.status === 'Approved' ? (st.applied ? 'Posted' : 'Approved') : 'Waiting in Approvals')}</b> &middot; as on ${tobEsc(st.as_on)} &middot; ${tobEsc(st.id)}${
    st.outcome ? ' &middot; ' + tobEsc(st.outcome) : ''}${st.error ? `<br><span class="text-danger">${tobEsc(st.error)}</span>` : ''}</p>` : '';
  panel.innerHTML = `${banner}${locked || !post ? '' : `
    <div class="filter-bar">
      <input type="file" data-tob-file accept=".csv,.txt" aria-label="Tally file">
      <input class="form-input" type="date" data-tob-date aria-label="Balances as on">
      <button type="button" class="btn btn-outline" data-tob-preview>Preview</button>
      <button type="button" class="btn btn-primary" data-tob-send hidden>Send for approval</button>
    </div>`}
    <div data-tob-out></div>`;
  if (locked || !post) return;

  const out = panel.querySelector('[data-tob-out]');
  const sendBtn = panel.querySelector('[data-tob-send]');
  const read = async () => {
    const f = await tobReadFile(panel.querySelector('[data-tob-file]'));
    const asOn = panel.querySelector('[data-tob-date]').value;
    if (!f) { showToast('Choose the Tally file.', { variant: 'error' }); return null; }
    if (!asOn) { showToast('Choose the date the balances are as on.', { variant: 'error' }); return null; }
    return { content: f.text, as_on: asOn, file_name: f.name };
  };

  panel.querySelector('[data-tob-preview]').addEventListener('click', async () => {
    sendBtn.hidden = true;
    draft = await read();
    if (!draft) return;
    const p = await tobPost('/api/v1/finance/tally-opening/preview', draft, 'The file could not be read.');
    if (!p) return;
    const mark = { ok: 'OK', warn: 'Check', problem: 'Fix' };
    out.innerHTML = `
      ${tobTable(['Check', 'Result', 'Detail'], (p.checks || []).map(c => [c.name, mark[c.status] || c.status, c.detail]))}
      ${tobTable(['Problem'], (p.problems || []).map(x => [x]))}
      <h3>Opening entry</h3>
      ${tobTable(['Account', 'Name', 'Debit', 'Credit'], (p.journal || []).map(l => [l.account, l.name, l.debit ? tobMoney(l.debit) : '', l.credit ? tobMoney(l.credit) : '']))}
      <h3>Debtor bills (${(p.ar || []).length})</h3>
      ${tobTable(['Party', 'Bill', 'Date', 'Due', 'Amount'], (p.ar || []).map(b => [b.party, b.ref, b.date, b.due, tobMoney(b.amount)]))}
      <h3>Creditor bills (${(p.ap || []).length})</h3>
      ${tobTable(['Party', 'Bill', 'Date', 'Due', 'Amount'], (p.ap || []).map(b => [b.party, b.ref, b.date, b.due, tobMoney(b.amount)]))}
      <h3>Uncleared bank items (${(p.bank_items || []).length})</h3>
      ${tobTable(['Bank', 'Reference', 'Date', 'Amount'], (p.bank_items || []).map(b => [b.party, b.ref, b.date, tobMoney(b.amount)]))}`;
    sendBtn.hidden = (p.problems || []).length > 0;
  });

  sendBtn.addEventListener('click', async () => {
    const body = await read();
    if (!body) return;
    sendBtn.disabled = true;
    const r = await tobPost('/api/v1/finance/tally-opening/send', body, 'The opening could not be sent.');
    sendBtn.disabled = false;
    if (!r) return;
    showToast('Sent to Approvals.', { variant: 'success' });
    container.innerHTML = '';
    renderTallyOpeningView(container);
  });
}

export { renderTallyOpeningView };
