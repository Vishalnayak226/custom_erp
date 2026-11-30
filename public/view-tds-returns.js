// Item 340.8: TDS - the month's TDS due by section, its deposit (approved on
// Home, then paid by challan) and the vendors' Form 131 certificates.
// engines/tds_vendor_returns.go. Shared app services (apiFetch, showApiError,
// showToast, escapeHTMLText, state) come from the classic shell.

const tdsCanPost = () => !!(state.permissions && (state.permissions.isAdmin || (state.permissions.capabilities && state.permissions.capabilities.has('finance.post'))));
const tdsMoney = n => Number(n || 0).toLocaleString('en-IN', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
const tdsEsc = v => escapeHTMLText(String(v ?? ''));

function tdsFinYear(date) {
  const y = Number(String(date).slice(0, 4));
  const m = Number(String(date).slice(5, 7));
  const start = m < 4 ? y - 1 : y;
  return `${start}-${String((start + 1) % 100).padStart(2, '0')}`;
}

function tdsQuarter(date) {
  const m = Number(String(date).slice(5, 7));
  return m >= 4 && m <= 6 ? 'Q1' : m >= 7 && m <= 9 ? 'Q2' : m >= 10 ? 'Q3' : 'Q4';
}

function tdsPage(container, title) {
  const header = document.createElement('div');
  header.className = 'page-header';
  header.innerHTML = `<div class="page-title-section"><h1 class="page-title">${tdsEsc(title)}</h1></div>`;
  container.appendChild(header);
  const panel = document.createElement('div');
  panel.className = 'table-panel';
  container.appendChild(panel);
  return panel;
}

async function tdsJSON(url, opts, failMsg) {
  const res = await apiFetch(url, opts);
  if (!res) return null;
  if (!res.ok) { await showApiError(res, failMsg); return null; }
  return res.json();
}

async function renderTDSView(container) {
  const panel = tdsPage(container, 'TDS');
  const banks = await tdsJSON('/api/v1/doc/BankAccount', undefined, 'The bank accounts could not be loaded.') || [];
  const bankOpts = banks.map(a => {
    const r = a.data || a;
    const no = String(r.account_number || '');
    return `<option value="${tdsEsc(a.id)}">${tdsEsc(`${r.bank_name || r.name || a.id}${no ? ' ••' + no.slice(-4) : ''}`)}</option>`;
  }).join('');
  let finYear = '';

  const draw = async () => {
    const out = await tdsJSON(`/api/v1/finance/tds/due?fin_year=${encodeURIComponent(finYear)}`, undefined, 'The TDS due list could not be loaded.');
    if (!out) return;
    if (!finYear) finYear = tdsFinYear(out.today);
    const rows = out.rows || [];
    const post = tdsCanPost();
    panel.innerHTML = `
      <div class="filter-bar">
        <input class="form-input" data-tds-fy value="${tdsEsc(finYear)}" aria-label="Financial year" maxlength="7">
        <button type="button" class="btn btn-outline" data-tds-load>Show</button>
        <a class="btn btn-outline" href="#/view/reports%3Atds-form-140">Form 140</a>
        <a class="btn btn-outline" href="#/view/tds-certificates">Certificates</a>
      </div>
      ${rows.length === 0 ? '<div class="empty-state">No TDS this year.</div>' : `<table><thead><tr>
        <th>Month</th><th>Section</th><th>Payment code</th><th>Deducted</th><th>Deposited</th><th>Waiting</th><th>Open</th><th>Due</th><th></th></tr></thead><tbody>
        ${rows.map(r => `<tr>
          <td>${tdsEsc(r.month)}</td><td>${tdsEsc(r.section)}</td><td>${tdsEsc(r.payment_code)}</td>
          <td>${tdsMoney(r.deducted)}</td><td>${tdsMoney(r.deposited)}</td><td>${tdsMoney(r.in_approval)}</td><td><b>${tdsMoney(r.open)}</b></td>
          <td>${tdsEsc(r.due_date)}${r.overdue ? ' <span class="badge badge-danger">Overdue</span>' : ''}</td>
          <td>${r.open > 0 && post && bankOpts ? `<select class="form-select" data-tds-bank aria-label="Pay from">${bankOpts}</select>
            <button type="button" class="action-btn" data-tds-pay="${tdsEsc(r.month)}|${tdsEsc(r.section)}">Pay</button>` : ''}
            ${(r.deposits || []).map(d => `<div>${tdsEsc(d.id)} · ${tdsEsc(d.status)} · ${tdsMoney(d.amount)}${d.challan_no ? ` · ${tdsEsc(d.challan_no)}` : ''}
              ${post && d.status === 'Draft' ? `<button type="button" class="action-btn" data-tds-submit="${tdsEsc(d.id)}">Send for approval</button>` : ''}
              ${post && d.status === 'Approved' ? `<button type="button" class="action-btn" data-tds-challan="${tdsEsc(d.id)}">Record challan</button>` : ''}</div>`).join('')}</td>
        </tr>`).join('')}</tbody></table>`}
      <div data-tds-form></div>`;
  };

  const submit = async id => {
    const ok = await tdsJSON('/api/v1/approval/submit', { method: 'POST', body: JSON.stringify({ doctype: 'TDSDeposit', document_id: id }) }, 'The deposit was not sent for approval.');
    if (ok) showToast('Sent for approval.', { variant: 'success' });
  };

  panel.addEventListener('click', async e => {
    const t = e.target;
    if (t.closest('[data-tds-load]')) {
      finYear = panel.querySelector('[data-tds-fy]').value.trim();
      await draw();
    } else if (t.closest('[data-tds-pay]')) {
      const [month, section] = t.closest('[data-tds-pay]').dataset.tdsPay.split('|');
      const bank = t.closest('td').querySelector('[data-tds-bank]').value;
      const made = await tdsJSON('/api/v1/finance/tds/deposit', { method: 'POST', body: JSON.stringify({ month, section, bank_account: bank }) }, 'The deposit could not be made.');
      if (made) await submit(made.id);
      await draw();
    } else if (t.closest('[data-tds-submit]')) {
      await submit(t.closest('[data-tds-submit]').dataset.tdsSubmit);
      await draw();
    } else if (t.closest('[data-tds-challan]')) {
      const id = t.closest('[data-tds-challan]').dataset.tdsChallan;
      const holder = panel.querySelector('[data-tds-form]');
      holder.innerHTML = `<h3>Challan · ${tdsEsc(id)}</h3><div class="filter-bar">
        <input class="form-input" data-ch-no placeholder="Challan no" aria-label="Challan no" maxlength="20">
        <input class="form-input" data-ch-bsr placeholder="BSR code" aria-label="BSR code" maxlength="7" inputmode="numeric">
        <input class="form-input" type="date" data-ch-date aria-label="Deposit date">
        <button type="button" class="btn btn-primary" data-ch-save="${tdsEsc(id)}">Save</button></div>`;
      holder.querySelector('[data-ch-no]').focus();
    } else if (t.closest('[data-ch-save]')) {
      const holder = panel.querySelector('[data-tds-form]');
      const id = t.closest('[data-ch-save]').dataset.chSave;
      const done = await tdsJSON(`/api/v1/finance/tds/deposit/${encodeURIComponent(id)}/challan`, { method: 'POST', body: JSON.stringify({
        challan_no: holder.querySelector('[data-ch-no]').value, bsr_code: holder.querySelector('[data-ch-bsr]').value, deposit_date: holder.querySelector('[data-ch-date]').value }) },
        'The challan could not be recorded.');
      if (done) { showToast('Deposited.', { variant: 'success' }); await draw(); }
    }
  });
  await draw();
}

async function renderTDSCertificatesView(container) {
  const panel = tdsPage(container, 'TDS Certificates');
  let finYear = '';
  let quarter = '';

  const draw = async () => {
    if (!finYear) {
      const due = await tdsJSON('/api/v1/finance/tds/due', undefined, 'The TDS year could not be loaded.');
      if (!due) return;
      finYear = tdsFinYear(due.today);
      quarter = tdsQuarter(due.today);
    }
    const out = await tdsJSON(`/api/v1/finance/tds/certificates?fin_year=${encodeURIComponent(finYear)}&quarter=${encodeURIComponent(quarter)}`, undefined, 'The certificates could not be loaded.');
    if (!out) return;
    const rows = out.rows || [];
    const post = tdsCanPost();
    panel.innerHTML = `
      <div class="filter-bar">
        <input class="form-input" data-c-fy value="${tdsEsc(finYear)}" aria-label="Financial year" maxlength="7">
        <select class="form-select" data-c-q aria-label="Quarter">${['Q1', 'Q2', 'Q3', 'Q4'].map(q => `<option${q === quarter ? ' selected' : ''}>${q}</option>`).join('')}</select>
        <button type="button" class="btn btn-outline" data-c-load>Show</button>
      </div>
      ${rows.length === 0 ? '<div class="empty-state">No vendor TDS this quarter.</div>' : `<table><thead><tr>
        <th>Vendor</th><th>PAN</th><th>TDS</th><th>Status</th><th></th></tr></thead><tbody>
        ${rows.map(r => `<tr><td>${tdsEsc(r.vendor_name)}</td><td>${tdsEsc(r.pan || 'Missing')}</td><td>${tdsMoney(r.tds)}</td><td>${tdsEsc(r.status)}</td>
          <td>${post ? `<button type="button" class="action-btn" data-c-open="${tdsEsc(r.vendor_id)}">${r.status === 'Received' ? 'View' : 'Add PDF'}</button>` : ''}</td></tr>`).join('')}
        </tbody></table>`}
      <div data-c-files></div>`;
  };

  const openCert = async vendor => {
    const made = await tdsJSON('/api/v1/finance/tds/certificates', { method: 'POST', body: JSON.stringify({ vendor, fin_year: finYear, quarter }) }, 'The certificate could not be opened.');
    if (!made) return;
    const holder = panel.querySelector('[data-c-files]');
    holder.innerHTML = `<div data-c-att></div><button type="button" class="btn btn-primary" data-c-received="${tdsEsc(made.id)}">Mark received</button>`;
    const m = await import('./attachments-panel.js' + new URL(import.meta.url).search);
    await m.renderAttachmentsPanel(holder.querySelector('[data-c-att]'), 'TDSCertificate', made.id, { title: `Form 131 · ${made.id}`, empty: 'No PDF attached.' });
  };

  panel.addEventListener('click', async e => {
    const t = e.target;
    if (t.closest('[data-c-load]')) {
      finYear = panel.querySelector('[data-c-fy]').value.trim();
      quarter = panel.querySelector('[data-c-q]').value;
      await draw();
    } else if (t.closest('[data-c-open]')) {
      await openCert(t.closest('[data-c-open]').dataset.cOpen);
    } else if (t.closest('[data-c-received]')) {
      const id = t.closest('[data-c-received]').dataset.cReceived;
      const done = await tdsJSON(`/api/v1/finance/tds/certificates/${encodeURIComponent(id)}/received`, { method: 'POST' }, 'The certificate could not be marked received.');
      if (done) { showToast('Received.', { variant: 'success' }); await draw(); }
    }
  });
  await draw();
}

export { renderTDSView, renderTDSCertificatesView };
