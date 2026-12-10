// Items 486.1 / 486.2 (ask 486): CRM > Meta Ads - the client's Meta ad
// accounts, their token, Test, and the nightly pull of ad results. The
// results are read in the Meta Ads Performance report. Loaded by view-crm.js;
// its helpers (crmApi, crmFrame, crmTable ...) are globals published by the
// shell's loader. Administrator-only: an account holds the client's token.

export async function crmRenderTab(tab, host, st) {
  if (st.page === 'account') return metaAccountEdit(host, st.params.id);
  return metaAccounts(host);
}

const metaReport = () => renderView('reports:meta-ads-performance');

function metaPullCell(a) {
  if (a.pulling) return crmChip('Pulling now');
  if (!a.last_pull_at && !a.last_pull_detail) return crmChip('Not yet', 'muted');
  const when = a.last_pull_at ? crmDate(a.last_pull_at, true) : '';
  const chip = a.last_pull_ok ? crmChip('OK', 'ok') : (a.next_pull_at ? crmChip('Waiting', 'muted') : crmChip('Failed', 'warn'));
  return `${chip} ${crmEsc(when)}<small class="crm-reason">${crmEsc(a.last_pull_detail || '')}</small>`;
}

function metaTokenCell(a) {
  if (!a.token_set) return crmChip('None', 'warn');
  if (!a.token_expires_at) return a.last_test_at ? crmChip('No expiry', 'ok') : crmChip('Not tested', 'muted');
  const days = Math.floor((new Date(a.token_expires_at) - Date.now()) / 86400000);
  return `${days > 7 ? crmChip('OK', 'ok') : crmChip(days < 0 ? 'Expired' : 'Expires soon', 'warn')} ${crmDate(a.token_expires_at)}`;
}

async function metaAccounts(host) {
  const admin = typeof isAdminRoleName === 'function' && isAdminRoleName(localStorage.getItem('erp_role'));
  const actions = (admin ? '<button class="btn btn-primary" type="button" id="ma-new">+ Connect</button> ' : '') +
    '<button class="btn btn-outline" type="button" id="ma-report">Report</button>';
  const body = crmFrame(host, { title: 'Meta Ads', actions });
  host.querySelector('#ma-new')?.addEventListener('click', () => crmGo('meta', 'account', {}));
  host.querySelector('#ma-report').addEventListener('click', metaReport);
  if (!admin) { body.innerHTML = '<p class="text-muted">Only an administrator can connect Meta.</p>'; return; }
  const r = await crmApi('meta-ads/accounts');
  if (!r) { renderErrorPanel(body, 'The Meta ad accounts could not be loaded.', () => metaAccounts(host)); return; }
  body.innerHTML = crmTable([
    { label: 'Ad account', html: a => `<a href="#" data-ma="${crmEsc(a.id)}">${crmEsc(a.name || 'act_' + a.ad_account_id)}</a>` },
    { label: 'ID', html: a => 'act_' + crmEsc(a.ad_account_id) },
    { label: 'Status', html: a => a.status === 'Active' ? crmChip('Active', 'ok') : crmChip('Off', 'muted') },
    { label: 'Token', html: metaTokenCell },
    { label: 'Last pull', html: metaPullCell },
    { label: 'Days held', key: 'days', num: true },
    { label: 'Spend, 30 days', html: a => crmMoney(a.spend_30d), num: true },
    { label: 'Leads, 30 days', html: a => a.lead_forms ? String(a.leads_30d || 0) : '—', num: true }],
    r.accounts, { empty: 'No ad account connected.' });
  body.querySelectorAll('[data-ma]').forEach(a => a.addEventListener('click', (e) => { e.preventDefault(); crmGo('meta', 'account', { id: a.dataset.ma }); }));
  if ((r.accounts || []).some(a => a.pulling)) setTimeout(() => { if (document.body.contains(body)) metaAccounts(host); }, 8000);
}

function metaChecksHTML(checks) {
  return `<ul class="crm-checks">${(checks || []).map(c => `<li>${c.ok ? '✓' : '✗'} <b>${crmEsc(c.name)}</b>: ${crmEsc(c.detail)}</li>`).join('')}</ul>`;
}

async function metaAccountEdit(host, id) {
  let a = { status: 'Active', ad_account_id: '', page_id: '', graph_version: '' };
  let version = '';
  if (id) {
    const list = await crmApi('meta-ads/accounts');
    a = ((list || {}).accounts || []).find(x => x.id === id) || a;
    version = (list || {}).graph_version || '';
  }
  const body = crmFrame(host, { title: id ? (a.name || 'act_' + a.ad_account_id) : 'Connect Meta', back: () => crmGo('meta'), backLabel: 'Meta Ads' });
  const paint = (checks) => {
    body.innerHTML = `<form class="crm-form" id="ma-form"><div class="crm-form-row">
      ${crmField('ma-acct', 'Ad account ID', crmInput('ma-acct', a.ad_account_id ? 'act_' + a.ad_account_id : '', 'inputmode="numeric" autocomplete="off"'))}
      ${crmField('ma-page', 'Page ID', crmInput('ma-page', a.page_id || '', 'inputmode="numeric" autocomplete="off"'))}
      ${crmField('ma-ver', 'API version', crmInput('ma-ver', a.graph_version || '', `placeholder="${crmEsc(version || 'current')}" autocomplete="off"`))}
      ${crmField('ma-st', 'Status', crmSelect('ma-st', [['Active', 'Active'], ['Off', 'Off']], a.status))}
      ${crmField('ma-leads', 'Lead forms', crmSelect('ma-leads', [['Off', 'Off'], ['On', 'On']], a.lead_forms ? 'On' : 'Off'))}</div>
      <div class="crm-form-grid">
      ${crmField('ma-tok', 'System user access token' + (a.token_set ? ' (set - blank keeps it)' : ''), '<input class="form-input secret-input" type="text" id="ma-tok" autocomplete="off" spellcheck="false">')}
      ${crmField('ma-sec', 'App secret' + (a.lead_forms ? '' : ' (optional)') + (a.app_secret_set ? ' (set - blank keeps it)' : ''), '<input class="form-input secret-input" type="text" id="ma-sec" autocomplete="off" spellcheck="false">')}</div>
      ${id && a.lead_forms && a.hook_key ? `<div class="crm-form-grid">
      ${crmField('ma-hook', 'Callback URL', crmInput('ma-hook', location.origin + '/api/v1/crm/hooks/meta-leads?k=' + a.hook_key, 'readonly'))}
      ${crmField('ma-verify', 'Verify token', crmInput('ma-verify', a.hook_key, 'readonly'))}
      ${crmField('ma-look', 'Last look', `<div>${a.leads_polled_at ? `${crmChip(a.leads_ok ? 'OK' : 'Failed', a.leads_ok ? 'ok' : 'warn')} ${crmEsc(crmDate(a.leads_polled_at, true))}<small class="crm-reason">${crmEsc(a.leads_detail || '')}</small>` : crmChip('Not yet', 'muted')}</div>`)}</div>` : ''}
      ${a.last_test_detail && !checks ? `<div class="crm-note crm-note-warn">${crmEsc(a.last_test_detail)}</div>` : ''}
      ${checks ? metaChecksHTML(checks) : ''}
      <div class="crm-form-actions"><button class="btn btn-primary" type="submit">Save</button>
      ${id ? '<button class="btn btn-outline" type="button" id="ma-test">Test</button> <button class="btn btn-outline" type="button" id="ma-pull">Pull now</button>' : ''}
      ${id && a.token_set ? '<button class="btn btn-outline" type="button" id="ma-forget">Remove the token</button>' : ''}</div></form>`;
    body.querySelector('#ma-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      const r = await crmApi(id ? 'meta-ads/accounts/' + encodeURIComponent(id) : 'meta-ads/accounts', { method: id ? 'PUT' : 'POST',
        body: { ad_account_id: crmVal(body, 'ma-acct'), page_id: crmVal(body, 'ma-page'), graph_version: crmVal(body, 'ma-ver'), status: crmVal(body, 'ma-st'),
          access_token: body.querySelector('#ma-tok').value, app_secret: body.querySelector('#ma-sec').value, lead_forms: crmVal(body, 'ma-leads') === 'On' } });
      if (r) { showToast('Saved.', { variant: 'success' }); crmGo('meta', 'account', { id: r.id }); }
    });
    body.querySelector('#ma-test')?.addEventListener('click', async (e) => {
      e.target.disabled = true;
      const r = await crmApi('meta-ads/accounts/' + encodeURIComponent(id) + '/test', { method: 'POST', body: {} });
      e.target.disabled = false;
      if (r) { a = r.account || a; showToast(r.ok ? 'Works.' : 'Not working yet - see the list.', { variant: r.ok ? 'success' : 'warning' }); paint(r.checks); }
    });
    body.querySelector('#ma-pull')?.addEventListener('click', async () => {
      const r = await crmApi('meta-ads/accounts/' + encodeURIComponent(id) + '/pull', { method: 'POST', body: {} });
      if (r) { showToast('Pulling. The list shows when it is done.'); crmGo('meta'); }
    });
    body.querySelector('#ma-forget')?.addEventListener('click', async () => {
      if (!(await showCustomConfirm('Remove the token? Pulls stop; the results already pulled stay.', 'Remove the token'))) return;
      const r = await crmApi('meta-ads/accounts/' + encodeURIComponent(id), { method: 'PUT', body: { ad_account_id: a.ad_account_id, page_id: a.page_id, graph_version: a.graph_version, forget: true } });
      if (r) { showToast('Token removed.', { variant: 'success' }); crmGo('meta'); }
    });
  };
  paint(null);
}
