// BLD-041: native ES module, loaded on first authorized view visit.
// Shared app services resolve from the classic shell; these named exports
// are published by the loader for legacy cross-view calls.
// 297.1: imported with this module's own ?v= (a static import carries none, so a release would not reach it).
// 297.6: this module's helpers all start downloading now, side by side - awaited
// one after another they cost a round trip each on a slow line. An import below
// of the same address joins the download already under way.
const siblingsReady = ['./view-document-links.js', './row-actions.js', './list-columns.js'].map(f => import(f + new URL(import.meta.url).search));
const { documentSearchLink } = await siblingsReady[0];
// 276.5: a row's History, Copy and Delete sit in a "⋯" menu.
const { rowMenu } = await import('./row-actions.js' + new URL(import.meta.url).search);
// 276.2: each user chooses a list's columns; an admin sets the default.
const listCols = await import('./list-columns.js' + new URL(import.meta.url).search);
// 276.10: a list is titled as the menu names it ("Vendors"); a record keeps
// its singular name ("New Vendor").
function listTitle() {
  return document.querySelector(`.menu-item[data-doctype="${CSS.escape(currentDoctype)}"]`)?.textContent.trim() || getDoctypeLabel(currentDoctype);
}
async function renderDocTableView(container) {
  // A print template is drawn in the studio, not typed into a list: the
  // generic table showed its layout as a raw text column, beside the very
  // same records Sticker Printing's Document templates tab designs. Setup's
  // entry opens that gallery, so there is one place and one way to make one.
  // Stage 88.4: sticker templates too - every template on one page, by module.
  if (currentDoctype === 'PrintTemplate' || currentDoctype === 'StickerTemplate') {
    const { renderTemplatesPage } = await import('./templates-page.js' + new URL(import.meta.url).search);
    return renderTemplatesPage(container);
  }
  const doctypeAtRequestTime = currentDoctype;
  const pageAtRequestTime = currentTablePage;
  const searchAtRequestTime = currentSearchQuery;
  const mySeq = ++docTableRequestSeq;
  const columnChoice = listCols.loadColumnChoice(doctypeAtRequestTime); // 276.2, beside the rows' fetch
  // 74.1.1: a list opens on All. 493.3: a reload keeps its category tab ('*' is All), set
  // before the rows are read so they match it; each category is cached apart.
  const catField = DOC_CATEGORY_TABS[doctypeAtRequestTime];
  const keptCat = catField ? window.screenTab(`doc-cat:${doctypeAtRequestTime}`, '*') : '*';
  window.docTableFilter = keptCat !== '*' ? { doctype: doctypeAtRequestTime, field: catField, value: keptCat } : null;
  const cacheKey = `doctable:${doctypeAtRequestTime}:${pageAtRequestTime}:${searchAtRequestTime}${window.docTableFilter ? `:${keptCat}` : ''}`;
  const cached = swrFetch(cacheKey, () => fetchDocTableData(doctypeAtRequestTime, pageAtRequestTime, searchAtRequestTime), (fresh) => {
    // Only apply if the user hasn't navigated to a different doctype/view,
    // or changed page/search, by the time this background revalidation
    // resolves (docTableRequestSeq is bumped by every one of those, not
    // just by re-entering this view).
    if (docTableRequestSeq !== mySeq || currentView !== 'doctype-table') return;
    state.activeDocFields = fresh.fields;
    state.docData = fresh.records;
    state.docTotal = fresh.total;
    state.docTotalEstimated = !!fresh.estimated;
    state.docSearchByNumber = !!fresh.byNumber;
    renderDocTable();
  });

  if (cached) {
    state.activeDocFields = cached.fields;
    state.docData = cached.records;
    state.docTotal = cached.total;
    state.docTotalEstimated = !!cached.estimated;
    state.docSearchByNumber = !!cached.byNumber;
  } else {
    const metaRes = await apiFetch(`/api/v1/doc/${currentDoctype}/meta`);
    if (!metaRes) return;
    if (!metaRes.ok) {
      const msg = await getErrorMessage(metaRes, `Failed to load schema for ${getDoctypeLabel(currentDoctype)}.`);
      renderErrorPanel(container, msg, () => renderView('doctype-table'));
      return;
    }
    state.activeDocFields = await metaRes.json();

    const params = docTableListParams(pageAtRequestTime, searchAtRequestTime);
    const dataRes = await apiFetch(`/api/v1/doc/${currentDoctype}?${params.toString()}`);
    if (!dataRes) return;
    if (!dataRes.ok) {
      const msg = await getErrorMessage(dataRes, `Failed to load records for ${getDoctypeLabel(currentDoctype)}.`);
      renderErrorPanel(container, msg, () => renderView('doctype-table'));
      return;
    }
    state.docData = await dataRes.json();
    const totalHeader = dataRes.headers.get('X-Total-Count');
    const offset = (pageAtRequestTime - 1) * itemsPerPage;
    state.docTotal = totalHeader !== null ? (parseInt(totalHeader, 10) || 0) : offset + state.docData.length;
    state.docTotalEstimated = dataRes.headers.get('X-Total-Count-Estimated') === 'true';
    state.docSearchByNumber = dataRes.headers.get('X-Search-Scope') === 'number';
  }
  bulkSelectedDocIDs = new Set();

  // Stay inside the PIM shell (title + sub-tab bar) for doctypes reached via
  // a PIM tab, instead of this view's own header replacing it outright -
  // otherwise clicking e.g. "Product Families" feels like it left PIM
  // entirely for an unrelated full-page master list.
  // 386.3: Channel reached through OMS or CRM (no PIM held) keeps this view's own header.
  const reachedVia = (state.activeDoctypes.find(d => d.name === currentDoctype) || {}).module_key;
  if (PIM_DOCTYPES.has(currentDoctype) && (!reachedVia || reachedVia === 'pim')) {
    // Setup's direct Product Family/Attribute links can be the first PIM
    // route a user opens. Since BLD-041 split PIM into its own native module,
    // its shell header is not a global until that module has been imported.
    // Load only the shared header here rather than making every Setup record
    // screen eagerly fetch the PIM module.
    try {
      const pimModule = await loadViewModule('/view-pim.js?v=1');
      pimModule.renderPIMShellHeader(container);
    } catch (error) {
      console.error('[BLD-041] PIM shell failed to load for a Setup record', error);
      renderErrorPanel(container, 'The Product screen could not be started. Check your connection and try again.', () => renderView('doctype-table'));
      return;
    }
  }

  // Stage 2026-09-22: shown only when this list was reached via a
  // "create the missing master" shortcut from inside another screen (e.g.
  // GRN's Item picker) - see quickCreateReturn's declaration.
  const showQuickCreateBack = quickCreateReturn && quickCreateReturn.forDoctype === currentDoctype;

  // Screens carry a title only - no descriptive subtitle under it (user
  // decision 2026-10-17: the help docs explain each screen).
  const header = document.createElement('div');
  header.className = 'page-header';
  header.innerHTML = `
    <div class="page-title-section">
      ${showQuickCreateBack ? `<a href="#" id="quick-create-back" class="empty-state-link s-dcc58a">&larr; Back to ${escapeHTMLText(quickCreateReturn.label || getTranslatedLabel(quickCreateReturn.view))}</a>` : ''}
      <h1 class="page-title">${escapeHTMLText(listTitle())}</h1>
    </div>
    <div class="s-55b451">
      ${currentDoctype === 'CustomOrderQuote' ? (state.permissions.isAdmin || state.permissions.create.has('SalesOrder') ? '<button class="btn btn-primary" id="doc-custom-order">New order</button>' : '') : currentDoctype === 'PasswordResetRequest' ? (isMenuRuleVisible(MENU_PERMISSION_MAP['menu-users'])
        ? '<button class="btn btn-primary" id="doc-reset-users-button">Open Users for password reset</button>'
        : '<span class="page-header-note">Contact an administrator to request a password reset.</span>') : canCreateDoctype(currentDoctype) ? `
      <button class="btn btn-outline" id="doc-import-button">
        <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" class="s-7cc88f"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="17 8 12 3 7 8"/><line x1="12" y1="3" x2="12" y2="15"/></svg>
        <span>Bulk Import</span>
      </button>
      <button class="btn btn-primary" id="doc-create-button">
        <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5"><line x1="12" y1="5" x2="12" y2="19"></line><line x1="5" y1="12" x2="19" y2="12"></line></svg>
        <span>New ${escapeHTMLText(getDoctypeLabel(currentDoctype))}</span>
      </button>` : currentDoctype === 'TradeChargeEntry' ? '' : (currentDoctype === 'VendorAdvance' || currentDoctype === 'VendorRebateClaim') && isMenuRuleVisible({ capability: 'finance.post' }) ? `<button class="btn btn-primary" id="doc-vendor-tool">${currentDoctype === 'VendorAdvance' ? 'Give advance' : 'Calculate'}</button>` : `
      <span class="page-header-note" title="Your role has read access to this record type but not create access. Ask an administrator to grant it under Admin &raquo; Roles.">Read-only for your role</span>`}
    </div>
  `;
  container.appendChild(header);
  // Stage 148.23: pairs are suggested, never made silently.
  if (currentDoctype === 'PartyPair' && isMenuRuleVisible({ capability: 'finance.post' })) {
    const sug = document.createElement('button');
    sug.className = 'btn btn-outline';
    sug.textContent = 'Suggested pairs';
    sug.addEventListener('click', async () => { await loadViewModule('/view-set-off.js?v=1'); window.openSetOffSuggestions?.(); });
    header.appendChild(sug);
  }
  if (currentDoctype === 'SerialNumber') loadViewModule('/view-piece-hold.js?v=1').then(() => window.pieceHoldHeaderButton?.(header.lastElementChild)).catch(() => {});
  header.querySelector('#doc-custom-order')?.addEventListener('click', async () => {
    await loadViewModule('/view-custom-orders.js?v=1');
    window.openCustomOrder?.();
  });
  header.querySelector('#doc-vendor-tool')?.addEventListener('click', async () => {
    await loadViewModule('/view-vendor-advance.js?v=1');
    if (currentDoctype === 'VendorAdvance') window.openVendorAdvanceGive?.(); else window.openVendorRebateCalculate?.();
  });
  if (currentDoctype === 'PriceListVersion') { // Stage 148.26: endings preview, open lines
    const tool = document.createElement('button');
    tool.className = 'btn btn-outline'; tool.id = 'doc-price-tool'; tool.textContent = 'Price tools';
    const anchor = header.querySelector('#doc-create-button');
    if (anchor) anchor.before(tool); else header.lastElementChild?.appendChild(tool);
    tool.addEventListener('click', async () => {
      await loadViewModule('/view-b2b-pricing.js?v=1');
      window.openPriceTools?.();
    });
  }
  if (currentDoctype === 'Bin') { // Stage 146.3.4b: ticked bins (else this page) through a sticker template
    const tool = document.createElement('button');
    tool.className = 'btn btn-outline'; tool.id = 'doc-bin-labels'; tool.textContent = 'Print labels';
    const anchor = header.querySelector('#doc-create-button');
    if (anchor) anchor.before(tool); else header.lastElementChild?.appendChild(tool);
    tool.addEventListener('click', async () => {
      const shown = state.docData || [];
      let bins = shown;
      if (bulkSelectedDocIDs.size) {
        const have = new Map(shown.map(b => [b.id, b]));
        bins = await Promise.all([...bulkSelectedDocIDs].map(async id => have.get(id) ||
          apiFetch(`/api/v1/doc/Bin/${encodeURIComponent(id)}`).then(r => (r && r.ok ? r.json() : null))));
      }
      await loadViewModule('/view-bin-tools.js?v=1');
      window.printBinLabels?.(bins.filter(Boolean));
    });
  }
  // Stage 55.18: contracts and projects open with their working view
  // (coverage, ledger) above the record list. 288.2: the ticket queue is its
  // own page now (view:service-desk).
  if (['ServiceContract', 'Project'].includes(currentDoctype)) {
    const deskHost = document.createElement('div');
    container.appendChild(deskHost);
    // 245.13: the desk is in before the screen shows, so the list below it
    // never jumps down when it fills (200.2).
    await loadViewModule('/view-service-desk.js' + new URL(import.meta.url).search)
      .then(m => m.renderServiceDeskPanel(deskHost, currentDoctype))
      .catch(error => console.error('[55.18] service desk panel failed to load', error));
  }
  // Stage 93.11: a master still holding old long codes offers to clean them,
  // once. 76.6: every master the server numbers (not Currency / UOM / HSN,
  // whose code is typed) - the panel shows nothing when there is none.
  const recodeMeta = state.activeDoctypes.find(d => d.name === currentDoctype);
  const recodeMaster = (recodeMeta?.document_type === 'Master' || ['ProductFamily', 'Category', 'ProductType', 'ItemName'].includes(currentDoctype))
    && !['Currency', 'UOM', 'HSNCode'].includes(currentDoctype);
  if (recodeMaster && isAdminRoleName(localStorage.getItem('erp_role'))) {
    const recodeHost = document.createElement('div');
    container.appendChild(recodeHost);
    loadViewModule('/view-master-recode.js' + new URL(import.meta.url).search)
      .then(m => m.renderMasterRecodePanel(recodeHost, currentDoctype, getDoctypeLabel(currentDoctype)))
      .catch(error => console.error('[93.11] code clean-up panel failed to load', error));
  }
  // Stage 146.5.4: the Item list offers the wide product sheet.
  if (currentDoctype === 'Item' && canCreateDoctype('Item')) {
    const sheetHost = document.createElement('div');
    container.appendChild(sheetHost);
    loadViewModule('/view-product-sheet.js' + new URL(import.meta.url).search)
      .then(m => m.renderProductSheetButton(sheetHost))
      .catch(error => console.error('[146.5.4] product sheet failed to load', error));
  }
  // Stage 55.11: the Import Job list opens with "Fix and resume an import".
  if (currentDoctype === 'ImportJob') {
    const resumeHost = document.createElement('div');
    container.appendChild(resumeHost);
    loadViewModule('/view-import-jobs.js' + new URL(import.meta.url).search)
      .then(m => m.renderImportJobPanel(resumeHost))
      .catch(error => console.error('[55.11] import resume panel failed to load', error));
  }
  // Stage 47.13.1: the Import Batch list is the staged-import screen.
  if (currentDoctype === 'ImportBatch') {
    const stagedHost = document.createElement('div');
    container.appendChild(stagedHost);
    loadViewModule('/view-import-staging.js' + new URL(import.meta.url).search)
      .then(m => m.renderImportBatchPanel(stagedHost))
      .catch(error => console.error('[47.13.1] staged import panel failed to load', error));
  }
  header.querySelector('#quick-create-back')?.addEventListener('click', event => {
    event.preventDefault();
    returnFromQuickCreate();
  });
  header.querySelector('#doc-import-button')?.addEventListener('click', openImportModal);
  header.querySelector('#doc-create-button')?.addEventListener('click', () => openDynamicModal());
  header.querySelector('#doc-reset-users-button')?.addEventListener('click', () => renderView('users'));

  const panel = document.createElement('div');
  panel.className = 'table-panel';
  if (DOC_CATEGORY_TABS[currentDoctype]) await loadViewStyles('txn-screen.css');
  panel.innerHTML = `
    ${docCategoryTabsHTML()}
    <div class="table-controls">
      <div class="search-box">
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="var(--text-muted)" stroke-width="2">
          <circle cx="11" cy="11" r="8"></circle>
          <line x1="21" y1="21" x2="16.65" y2="16.65"></line>
        </svg>
        <input type="text" id="doc-table-search" aria-label="Search this list" placeholder="Search table..." value="${escapeHTMLText(currentSearchQuery)}">
      </div>
      ${listCols.columnsButtonHTML('doc-columns-btn')}
      ${currentDoctype === 'Item' ? `<button class="btn btn-outline" id="pim-group-actions-btn" title="Act on a saved Product Group instead of hand-picking rows">Group Actions</button>` : ''}
      ${currentDoctype === 'Project' ? `<button class="btn btn-outline" id="project-revenue-run-btn">Run revenue</button>` : ''}
      ${isPIMBulkEditDoctype() ? `<div class="bulk-edit-bar hidden" id="pim-bulk-edit-bar"><span id="pim-bulk-selection-count">0 selected</span><button class="btn btn-outline" id="pim-bulk-edit-button" disabled>Edit Selected</button>${currentDoctype === 'ProductContent' ? `<button class="btn btn-primary" id="pim-bulk-approve-button" disabled>Approve Selected</button><button class="btn btn-outline" id="pim-bulk-reject-button" disabled>Reject Selected</button>` : ''}</div>` : ''}
    </div>
    ${!isPIMBulkEditDoctype() && currentDoctype !== 'PasswordResetRequest' ? `<div class="bulk-edit-bar hidden s-c2034d" id="doc-bulk-bar">
      <span id="doc-bulk-count">0 ticked</span>
      <button class="btn btn-outline btn-sm" data-doc-bulk="export">Export</button>
      ${GENERIC_SUBMIT_DOCTYPES.has(currentDoctype) && canUpdateDoctype(currentDoctype) ? '<button class="btn btn-outline btn-sm" data-doc-bulk="submit">Submit for approval</button>' : ''}
      ${!['TradeChargeEntry', 'VendorAdvance', 'VendorRebateClaim'].includes(currentDoctype) && canDeleteDoctype(currentDoctype) ? '<button class="btn btn-outline btn-sm" data-doc-bulk="delete">Delete</button>' : ''}
    </div>` : ''}
    <div class="table-wrapper" id="doc-table-wrapper"></div>
    <div class="pagination" id="doc-table-pagination"></div>
  `;
  container.appendChild(panel);
  panel.querySelectorAll('[data-doc-bulk]').forEach(b => b.addEventListener('click', () => runDocBulk(b.dataset.docBulk, b)));
  panel.querySelector('#doc-table-search')?.addEventListener('input', handleTableSearch);
  panel.querySelectorAll('[data-doc-cat]').forEach(b => b.addEventListener('click', () => pickDocCategory(panel, b)));
  panel.querySelector('#pim-group-actions-btn')?.addEventListener('click', openPIMProductGroupActionsModal);
  panel.querySelector('#project-revenue-run-btn')?.addEventListener('click', e => runProjectRevenue(e.currentTarget));
  panel.querySelector('#pim-bulk-edit-button')?.addEventListener('click', openPIMBulkEditModal);
  panel.querySelector('#pim-bulk-approve-button')?.addEventListener('click', () => bulkDecideProductContent('Approved'));
  panel.querySelector('#pim-bulk-reject-button')?.addEventListener('click', () => bulkDecideProductContent('Rejected'));
  panel.querySelector('#doc-columns-btn')?.addEventListener('click', e => openDocColumns(e.currentTarget));

  docColumnChoice = { doctype: doctypeAtRequestTime, choice: await columnChoice };
  renderDocTable();
}

// 276.2: the Columns chooser on the shared list. A change shows at once.
function openDocColumns(button) {
  const doctype = currentDoctype;
  listCols.openColumnChooser(button, {
    listId: doctype,
    columns: listChoosable().map(f => ({ key: f.fieldname, label: listHeader(f) })),
    shown: listColumns().map(f => f.fieldname),
    defaultKeys: defaultListColumns().map(f => f.fieldname),
    onChange: keys => {
      if (currentDoctype !== doctype) return;
      docColumnChoice = { doctype, choice: { mine: { columns: keys.map(key => ({ key, visible: true })) } } };
      renderDocTable();
    },
  });
}

// 74.1.1: a long Setup list narrows by one field's options (a server filter, so
// paging and the count follow it); the tabs show only when the field has options.
const DOC_CATEGORY_TABS = { ReasonCode: 'category' };
function docCategoryTabsHTML() {
  const field = DOC_CATEGORY_TABS[currentDoctype];
  const f = field && (state.activeDocFields || []).find(x => x.fieldname === field);
  const cats = f && f.options ? f.options.split(',').map(s => s.trim()).filter(Boolean) : [];
  if (cats.length < 2) return '';
  // 493.3: the tab the rows were read for (renderDocTableView).
  const tf = window.docTableFilter;
  const active = tf && tf.doctype === currentDoctype ? tf.value : '';
  return `<div class="txn-tabs doc-cat-tabs" role="tablist" aria-label="Category">${['', ...cats].map(c => `<button type="button" role="tab" class="txn-tab${c === active ? ' active' : ''}" aria-selected="${c === active}" data-doc-cat="${escapeHTMLText(c)}">${c ? escapeHTMLText(c) : 'All'}</button>`).join('')}</div>`;
}
function pickDocCategory(panel, btn) {
  const value = btn.dataset.docCat;
  window.keepScreenTab(`doc-cat:${currentDoctype}`, value || '*'); // 493.3
  window.docTableFilter = value ? { doctype: currentDoctype, field: DOC_CATEGORY_TABS[currentDoctype], value } : null;
  panel.querySelectorAll('[data-doc-cat]').forEach(b => { const on = b === btn; b.classList.toggle('active', on); b.setAttribute('aria-selected', String(on)); });
  currentTablePage = 1;
  bulkSelectedDocIDs = new Set();
  updatePIMBulkEditBar();
  refreshDocTablePage();
}

window.handleTableSearch = function(e) {
  currentSearchQuery = e.target.value.toLowerCase();
  currentTablePage = 1;
  // BLD-034: changing the filter clears the selection rather than silently
  // carrying it forward - at real table scale, a selection made against one
  // search can otherwise include rows the user can no longer see at all
  // (outside the new filtered view) and would still be acted on by a bulk
  // action, an invisible-scope surprise that only gets more likely the
  // bigger the table. Paging within the SAME search still preserves
  // selection across pages, unchanged.
  bulkSelectedDocIDs = new Set();
  updatePIMBulkEditBar();
  // Search is now a real server round trip (SQL, across every field - see
  // docTableListParams/handlers_core_doc_engine.go) instead of a client-side
  // .filter() over an already-fetched array, so firing one per keystroke
  // would flood the server; debounced, with docTableRequestSeq (bumped
  // inside refreshDocTablePage) guarding the rare case a slow earlier
  // request outlives a faster later one.
  clearTimeout(docTableSearchDebounce);
  docTableSearchDebounce = setTimeout(() => {
    refreshDocTablePage();
    saveNavState();
  }, 300);
};

// BLD-034: re-fetches just the current page's rows (not schema - fields
// don't change page to page) for a page or search change on an
// already-open doctype-table view. No SWR/sessionStorage caching here
// deliberately: paging deep into a large table would otherwise leave one
// cache entry per page ever visited in the session for little benefit (a
// user paging forward rarely returns to the same page) - unlike the single
// first-entry fetch in renderDocTableView, which SWR still covers.
async function refreshDocTablePage() {
  const doctype = currentDoctype;
  const page = currentTablePage;
  const search = currentSearchQuery;
  const mySeq = ++docTableRequestSeq;
  const focusedId = document.activeElement && document.activeElement.id;

  docTableLoading = true;
  // BLD-045: the rows on screen stay until the new page arrives; only the
  // pager and the selection boxes (a search clears the selection) change.
  const wrapper = document.getElementById('doc-table-wrapper');
  if (wrapper && wrapper.querySelector('tbody')) {
    const boxes = [...wrapper.querySelectorAll('[data-pim-doc-id]')];
    boxes.forEach(b => { b.checked = bulkSelectedDocIDs.has(b.dataset.pimDocId); });
    const all = wrapper.querySelector('[data-pim-select-page]');
    if (all) all.checked = boxes.length > 0 && boxes.every(b => b.checked);
    renderDocTablePager();
  } else {
    renderDocTable();
  }

  const params = docTableListParams(page, search);
  const dataRes = await apiFetch(`/api/v1/doc/${doctype}?${params.toString()}`);
  // Stale if the user changed doctype/page/search/view again while this was
  // in flight - docTableRequestSeq's job, same guard shape as the SWR
  // revalidation callbacks above.
  if (docTableRequestSeq !== mySeq || currentView !== 'doctype-table' || currentDoctype !== doctype) return;
  docTableLoading = false;
  if (!dataRes) { renderDocTable(); return; }
  if (!dataRes.ok) {
    await showApiError(dataRes, `Failed to load records for ${getDoctypeLabel(doctype)}.`);
    renderDocTable();
    return;
  }
  state.docData = await dataRes.json();
  const totalHeader = dataRes.headers.get('X-Total-Count');
  const offset = (page - 1) * itemsPerPage;
  state.docTotal = totalHeader !== null ? (parseInt(totalHeader, 10) || 0) : offset + state.docData.length;
  state.docTotalEstimated = dataRes.headers.get('X-Total-Count-Estimated') === 'true';
  state.docSearchByNumber = dataRes.headers.get('X-Search-Scope') === 'number';
  renderDocTable();

  // Keyboard focus (BLD-034/MC-083 "keyboard scroll/focus is usable"): a
  // Tab-focused Previous/Next click used to lose focus to <body> every page
  // change, since the whole pagination footer is rebuilt from scratch -
  // same class of gap BLD-010/011 already fixed for dialogs. Restore it to
  // the equivalent button, or the other one if this page is now an edge.
  if (focusedId === 'doc-table-prev-btn' || focusedId === 'doc-table-next-btn') {
    const el = document.getElementById(focusedId);
    const target = el && !el.disabled ? el : (document.getElementById('doc-table-prev-btn') || document.getElementById('doc-table-next-btn'));
    if (target) target.focus();
  }
}

// 50.20 (c), user 2026-10-27: a list shows a record's key columns, not every
// field - the Item list drew all 44 (2,200 cells a page, about 1.3 s a render
// under BLD-045's throttled profile). Identifier, names and status first,
// then mandatory fields, then the rest in form order, up to LIST_MAX_COLUMNS;
// line tables, JSON and long text never. Shown in form order; the record
// itself still opens with every field, and search still covers them all.
const LIST_MAX_COLUMNS = 8;
const LIST_SKIP_TYPES = new Set(['JSONTable', 'JSONMap', 'JSON', 'Text']);

// 49.6.8: an admin opens a customer's, employee's or vendor's privacy requests.
function privacyRowButton(row) {
  return isMenuRuleVisible({ adminOnly: true })
    ? `<button class="btn btn-outline btn-sm s-c6b76b" data-doc-action="privacy-requests" data-doc-id="${escapeHTMLText(row.id)}">Privacy</button>`
    : '';
}

// 276.2: what the list shows - this user's own choice, else the default for
// everyone, else the key columns below. Raw JSON fields are never offered.
const LIST_CHOOSER_SKIP = new Set(['JSON', 'JSONMap']);
// The column walk found these blank on every row; off unless chosen.
const LIST_DEFAULT_OFF = { Vendor: new Set(['gstin', 'bank_account_number', 'bank_ifsc', 'onboarding_status']) };
let docColumnChoice = null; // {doctype, choice} from list-columns.js

function listChoosable() {
  return (state.activeDocFields || []).filter(f => !LIST_CHOOSER_SKIP.has(f.fieldtype));
}

function listColumns() {
  const defaults = defaultListColumns();
  const choice = docColumnChoice?.doctype === currentDoctype ? docColumnChoice.choice : null;
  if (!choice || (!choice.mine && !choice.everyone)) return defaults;
  const byName = new Map((state.activeDocFields || []).map(f => [f.fieldname, f]));
  const keys = listCols.chosenKeys(choice, listChoosable().map(f => f.fieldname), defaults.map(f => f.fieldname));
  const picked = keys.map(k => byName.get(k)).filter(Boolean);
  return picked.length ? picked : defaults;
}

function defaultListColumns() {
  const off = LIST_DEFAULT_OFF[currentDoctype];
  const fields = (state.activeDocFields || []).filter(f => !off?.has(f.fieldname));
  if (fields.length <= LIST_MAX_COLUMNS) return fields;
  const rank = f => {
    const n = String(f.fieldname || '').toLowerCase();
    if (n === 'code' || n === 'id') return 0;
    if (/(^|_)(name|title)$/.test(n)) return 1;
    if (n === 'status' || n === 'onboarding_status') return 2;
    return f.mandatory ? 3 : 4;
  };
  const picked = fields.map((f, i) => ({ f, i }))
    .filter(x => !LIST_SKIP_TYPES.has(x.f.fieldtype))
    .sort((a, b) => rank(a.f) - rank(b.f) || a.i - b.i)
    .slice(0, LIST_MAX_COLUMNS)
    .sort((a, b) => a.i - b.i)
    .map(x => x.f);
  return picked.length ? picked : fields.slice(0, LIST_MAX_COLUMNS);
}

// 276.8: a column's title is its form label without the form's hint -
// "Service window start (HH:MM, optional)" heads its column as "Service window start".
function listHeader(f) {
  const label = getTranslatedLabel(f.label);
  return label.replace(/\s*\([^()]*\)\s*$/, '') || label;
}

// 439.10: the lines of a value that is a JSON list (an array, or text holding one), else null.
function listJSONLines(v) {
  if (Array.isArray(v)) return v;
  if (typeof v !== 'string' || !/^\s*\[/.test(v)) return null;
  try { const a = JSON.parse(v); return Array.isArray(a) ? a : null; } catch (_) { return null; }
}

// 276.8: a short value stays on one line; long text wraps.
const SHORT_CELL = 24;
const cellClass = v => (String(v).length <= SHORT_CELL ? ' class="nowrap"' : '');

function renderDocTable() {
  const wrapper = document.getElementById('doc-table-wrapper');
  if (!wrapper) return;

  // BLD-034: state.docData is already exactly one page of server-filtered/
  // paginated rows (see refreshDocTablePage/renderDocTableView) - no more
  // client-side filtering or slicing over a locally-fetched batch here.
  const items = state.docData;
  // Stage 139.6e: every list ticks rows (PIM's bulk edit, or the bulk bar).
  const bulkEditingEnabled = currentDoctype !== 'PasswordResetRequest';
  const cols = listColumns();

  let tableHTML = `
    <table>
      <thead>
        <tr>
          ${bulkEditingEnabled ? `<th class="s-6feda3"><input type="checkbox" aria-label="Select all visible records" data-pim-select-page ${items.length > 0 && items.every(item => bulkSelectedDocIDs.has(item.id)) ? 'checked' : ''}></th>` : ''}
          ${cols.map(f => `<th>${escapeHTMLText(listHeader(f))}</th>`).join('')}
          ${currentDoctype === 'PurchaseRequisition' ? '<th>Next document</th>' : ''}
          <th class="row-actions-cell s-30489c">Actions</th>
        </tr>
      </thead>
      <tbody>
  `;

  let drawRest = null;
  if (items.length === 0) {
    // Stage 30.5.2: this one placeholder serves every one of the 50+ generic
    // record lists, so it is the highest-leverage empty state in the app -
    // and "No records found." was equally uninformative whether the list was
    // genuinely empty or the user had simply typed a search that matched
    // nothing. Those are different problems with different next steps.
    // 276.9: a few words, no how-to (Article 7).
    const label = escapeHTMLText(listTitle());
    // 297.4: over 1 lakh records a search finds the record by its number.
    const emptyMsg = currentSearchQuery
      ? `No ${label} ${state.docSearchByNumber ? 'numbered' : 'match'} &ldquo;${escapeHTMLText(currentSearchQuery)}&rdquo;`
      : `No ${label} yet`;
    tableHTML += `<tr><td colspan="${cols.length + 1 + (bulkEditingEnabled ? 1 : 0) + (currentDoctype === 'PurchaseRequisition' ? 1 : 0)}" class="text-center py-8 text-muted">${emptyMsg}</td></tr>`;
  } else {
    // 234.4: the first LIST_FIRST_ROWS rows draw with the screen, the rest on scroll (app.js drawRestOfRows).
    const rowHTML = row => {
      let tableHTML = '';
      tableHTML += `<tr>`;
      if (bulkEditingEnabled) {
        tableHTML += `<td><input type="checkbox" aria-label="Select ${escapeHTMLText(row.id)}" data-pim-doc-id="${escapeHTMLText(row.id)}" ${bulkSelectedDocIDs.has(row.id) ? 'checked' : ''}></td>`;
      }
      cols.forEach(f => {
        const val = row[f.fieldname] || '';
        if (f.fieldname === 'status') {
          const cls = val === 'Active' ? 'badge-success' : 'badge-secondary';
          tableHTML += `<td class="nowrap"><span class="badge ${cls}">${escapeHTMLText(val)}</span></td>`;
        } else if (val && ((f.fieldtype === 'Link' && f.options) || f.pick_from)) {
          // Stage 57.1: marked as a reference, so the shell's name sweep shows
          // the record's name here (the copy chip still copies the code).
          // Stage 93.9: a picked plain field (an employee's department) too.
          tableHTML += `<td${cellClass(val)} data-link-doctype="${escapeHTMLText(f.options && f.fieldtype === 'Link' ? f.options : f.pick_from)}" data-link-ref="${escapeHTMLText(val)}">${copyableCell(val, val)}</td>`;
        } else if (f.fieldtype === 'JSONTable' && val) {
          // Stage 55.0F: a line table reads as its lines ("SKU1 × 2, SKU2 × 1"),
          // not as the raw JSON it is stored as.
          let lines = val, key = '';
          try { if (typeof lines === 'string') lines = JSON.parse(lines); key = (JSON.parse(f.options || '[]')[0] || {}).key || ''; } catch (_) { /* shown as stored below */ }
          const text = Array.isArray(lines)
            ? lines.map(l => (l && typeof l === 'object') ? [l[key] ?? Object.values(l)[0], l.quantity ?? l.qty].filter(v => v !== undefined && v !== '').join(' × ') : String(l)).join(', ')
            : String(val);
          tableHTML += `<td title="${escapeHTMLText(text)}">${escapeHTMLText(Array.isArray(lines) && text.length > 60 ? `${lines.length} lines` : text)}</td>`;
        } else if (listJSONLines(val)) {
          // 439.10: a JSON list in a plain field (GRN's Received Items is typed Data)
          // reads as its count, not hundreds of characters of raw JSON.
          const n = listJSONLines(val).length;
          const raw = typeof val === 'string' ? val : JSON.stringify(val);
          tableHTML += `<td class="nowrap" title="${escapeHTMLText(raw.slice(0, 2000))}">${n} ${n === 1 ? 'line' : 'lines'}</td>`;
        } else if (f.fieldtype === 'Date' && val) {
          // Stage 47.14.2: "03 Feb 2026", never a 03/02 that reads both ways.
          tableHTML += `<td class="nowrap">${copyableCell(formatDay(val), val)}</td>`;
        } else {
          tableHTML += `<td${cellClass(val)}>${copyableCell(val, val)}</td>`;
        }
      });
      if (currentDoctype === 'PurchaseRequisition') {
        const nextType = row.converted_to_doctype;
        const nextID = row.converted_to_id;
        tableHTML += `<td>${nextType && nextID
          ? documentSearchLink(nextType, nextID, `${nextType === 'RFQ' ? 'RFQ' : 'PO'} ${nextID}`)
          : row.status === 'Approved' ? 'Choose RFQ or PO →' : 'Awaiting approval'}</td>`;
      }
      const showHistory = TAXONOMY_HISTORY_DOCTYPES.has(currentDoctype);
      // Stage 26.3.2: Purchase Requisition has no bespoke workbench (unlike
      // GRN) - its schema is flat enough that the generic doctype-table
      // form already covers create/edit. The two gaps a plain form/table
      // can't cover on its own are submitting into the (already-existing,
      // Stage 17.7) approval flow, and the post-approval conversion action -
      // both added here as row actions, same extension point as
      // showHistory above.
      const prActions = currentDoctype === 'PurchaseRequisition'
        ? (row.status === 'Draft'
            ? `<button class="action-btn s-c6b76b" title="Submit for Approval" aria-label="Submit ${escapeHTMLText(row.id)} for approval" data-doc-action="submit-requisition" data-doc-id="${escapeHTMLText(row.id)}">
                 <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M5 12h14"/><path d="M12 5l7 7-7 7"/></svg>
               </button>`
            : row.status === 'Approved' && prHasLines(row)
              ? `<button class="action-btn s-c6b76b" title="Combine open requests for this vendor" data-doc-action="combine-requisition" data-doc-id="${escapeHTMLText(row.id)}" data-vendor="${escapeHTMLText((prLines(row).find(l => l.vendor_id) || {}).vendor_id || '')}">Combine</button>`
            : row.status === 'Approved'
              ? `<button class="action-btn s-c6b76b" title="Convert to RFQ" data-doc-action="convert-requisition" data-doc-id="${escapeHTMLText(row.id)}" data-target="RFQ">RFQ</button>
                 <button class="action-btn s-c6b76b" title="Convert to Purchase Order" data-doc-action="convert-requisition" data-doc-id="${escapeHTMLText(row.id)}" data-target="PurchaseOrder">PO</button>`
              : '')
        // Stage 26.9.7: QC gate - a QualityInspection is a plain flat-schema
        // Transaction doctype (same "no bespoke workbench needed" shape as
        // PurchaseRequisition above); the only gap the generic form/table
        // can't cover is submitting into the already-existing approval flow.
        // Approve/Reject itself happens on the existing Approvals inbox
        // screen, not here.
        : currentDoctype === 'QualityInspection' && row.status === 'Draft'
        ? `<button class="action-btn s-c6b76b" title="Submit for Approval" aria-label="Submit ${escapeHTMLText(row.id)} for approval" data-doc-action="submit-quality-inspection" data-doc-id="${escapeHTMLText(row.id)}">
             <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M5 12h14"/><path d="M12 5l7 7-7 7"/></svg>
           </button>`
        // Stage 26.9.11: SubcontractOrder is the same "flat doctype, only
        // its state-changing actions need a row button" shape - Send moves
        // raw material out (Draft->Sent), Receive moves the processed/
        // finished good back in (Sent->Received).
        : currentDoctype === 'SubcontractOrder' && row.status === 'Draft'
        ? `<button class="action-btn s-c6b76b" title="Send to Subcontractor" aria-label="Send ${escapeHTMLText(row.id)} to subcontractor" data-doc-action="send-subcontract-order" data-doc-id="${escapeHTMLText(row.id)}">
             <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M5 12h14"/><path d="M12 5l7 7-7 7"/></svg>
           </button>`
        : currentDoctype === 'SubcontractOrder' && row.status === 'Sent'
        ? `<button class="action-btn s-c6b76b" title="Receive from Subcontractor" aria-label="Receive ${escapeHTMLText(row.id)} from subcontractor" data-doc-action="receive-subcontract-order" data-doc-id="${escapeHTMLText(row.id)}" data-expected-qty="${escapeHTMLText(row.expected_received_qty || '')}">
             <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="17 8 12 3 7 8"/><line x1="12" y1="3" x2="12" y2="15"/></svg>
           </button>`
        // Stage 148.15 / 148.17: advance and rebate-claim steps.
        : currentDoctype === 'VendorAdvance' && (row.status === 'Open' || row.status === 'Part Applied') && isMenuRuleVisible({ capability: 'finance.post' })
        ? ['apply', 'refund', ...(row.status === 'Open' && !Number(row.refunded_amount) ? ['cancel'] : [])].map(op => `<button class="btn btn-outline btn-sm s-c6b76b" data-doc-action="vendor-op" data-op="${op}" data-doc-id="${escapeHTMLText(row.id)}" data-vendor="${escapeHTMLText(row.vendor_id || '')}" data-po="${escapeHTMLText(row.po_id || '')}" data-open="${escapeHTMLText(String(row.open_amount ?? ''))}">${op[0].toUpperCase() + op.slice(1)}</button>`).join('')
        : currentDoctype === 'VendorRebateClaim' && ['Calculated', 'Rejected', 'Approved'].includes(row.status) && isMenuRuleVisible({ capability: 'finance.post' })
        ? `<button class="btn btn-outline btn-sm s-c6b76b" data-doc-action="vendor-op" data-op="${row.status === 'Approved' ? 'settle' : 'submit'}" data-doc-id="${escapeHTMLText(row.id)}">${row.status === 'Approved' ? 'Settle' : 'Send'}</button>`
        : currentDoctype === 'Vendor' && (row.onboarding_status || isMenuRuleVisible({ adminOnly: true }))
        ? `${row.onboarding_status ? `<button class="btn btn-outline btn-sm s-c6b76b" data-doc-action="vendor-onboarding" data-doc-id="${escapeHTMLText(row.id)}" data-status="${escapeHTMLText(row.onboarding_status)}">Onboarding</button>` : ''}${privacyRowButton(row)}`
        : currentDoctype === 'PartyPair' && row.status === 'Active' && isMenuRuleVisible({ capability: 'finance.post' })
        ? `<button class="btn btn-outline btn-sm s-c6b76b" data-doc-action="set-off" data-op="balances" data-doc-id="${escapeHTMLText(row.id)}">Balances</button>`
        // Stage 148.23: a posted set-off prints its statement; it reverses once.
        : currentDoctype === 'SetOffVoucher' && ['Approved', 'Reversed'].includes(row.status) && isMenuRuleVisible({ capability: 'finance.post' })
        ? `<button class="btn btn-outline btn-sm s-c6b76b" data-doc-action="set-off" data-op="statement" data-doc-id="${escapeHTMLText(row.id)}">Statement</button>${row.status === 'Approved' ? `<button class="btn btn-outline btn-sm s-c6b76b" data-doc-action="set-off" data-op="reverse" data-doc-id="${escapeHTMLText(row.id)}">Reverse</button>` : ''}`
        // Stage 148.8: a carrier's bill against the estimate; each line's share.
        : currentDoctype === 'TradeChargeEntry'
        ? `${row.status === 'Estimated' ? `<button class="btn btn-outline btn-sm s-c6b76b" data-doc-action="charge-bill" data-doc-id="${escapeHTMLText(row.id)}" data-doc-name="${escapeHTMLText(row.vendor_id || '')}">Book bill</button>` : ''}${row.source_doctype === 'GRN' || row.grn_id ? `<button class="btn btn-outline btn-sm s-c6b76b" data-doc-action="charge-lines" data-doc-id="${escapeHTMLText(row.id)}" data-doc-name="${escapeHTMLText(row.grn_id || row.source_id || '')}">Lines</button>` : ''}`
        // Stage 26.7.9: customer householding/merge - this row (the
        // duplicate) merges INTO another customer id the user provides.
        : currentDoctype === 'Customer' && (row.status !== 'Merged' || isMenuRuleVisible({ adminOnly: true }))
        ? `${row.status !== 'Merged' ? `<button class="action-btn s-c6b76b" title="Merge Into Another Customer" aria-label="Merge ${escapeHTMLText(row.id)} into another customer" data-doc-action="merge-customer" data-doc-id="${escapeHTMLText(row.id)}">
             <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M16 3h5v5"/><path d="M8 3H3v5"/><path d="M3 16v5h5"/><path d="M16 21h5v-5"/><line x1="3" y1="3" x2="21" y2="21"/></svg>
           </button>` : ''}${privacyRowButton(row)}`
        : currentDoctype === 'Employee' && isMenuRuleVisible({ adminOnly: true })
        ? privacyRowButton(row)
        // Stage 26.8.8/26.8.10: Appraisal/Grievance are the same "flat
        // doctype, only the submit-for-approval action is bespoke" shape
        // QualityInspection already uses above.
        // 135.12: PriceListVersion too - this list is its only screen.
        // 55.11 (ask 179): MediaRuleException (Setup › PIM) too; 47.13.6
        // (ask 185) DeclarationPack beside it.
        : (currentDoctype === 'Appraisal' || currentDoctype === 'Grievance' || currentDoctype === 'HoldReleaseRequest' || currentDoctype === 'SupplierSubmission' || currentDoctype === 'PriceListVersion' || currentDoctype === 'MediaRuleException' || currentDoctype === 'DeclarationPack') && row.status === 'Draft'
        ? `<button class="action-btn s-c6b76b" title="Submit for Approval" aria-label="Submit ${escapeHTMLText(row.id)} for approval" data-doc-action="submit-document" data-doc-id="${escapeHTMLText(row.id)}" data-doctype="${escapeHTMLText(currentDoctype)}">
             <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M5 12h14"/><path d="M12 5l7 7-7 7"/></svg>
           </button>`
        // Stage 36.4.1/36.4.3: run this export template right now and
        // download the CSV - same authenticated-blob pattern as the Product
        // Group Actions modal's Export CSV button, since a plain <a href>
        // can't carry the Bearer token this endpoint requires.
        : currentDoctype === 'PIMImportTemplate' && row.status === 'Active'
        ? `<button class="action-btn s-c6b76b" title="Preview and import CSV" aria-label="Preview and import with template ${escapeHTMLText(row.id)}" data-doc-action="run-pim-import" data-doc-id="${escapeHTMLText(row.id)}">
             <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M12 16V4"/><path d="m7 9 5-5 5 5"/><path d="M4 20h16"/></svg>
           </button>`
        : currentDoctype === 'PIMExportTemplate' && row.status === 'Active'
        ? `<button class="action-btn s-c6b76b" title="Run" aria-label="Run export template ${escapeHTMLText(row.id)}" data-doc-action="run-pim-export" data-doc-id="${escapeHTMLText(row.id)}">
             <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><polygon points="5 3 19 12 5 21 5 3"/></svg>
           </button>`
        // Stage 36.4.4: mint/rotate this catalog's share link and show it
        // once - the same one-time-reveal posture Stage 36.3.4's import
        // hook token and Stage 38.2a's API keys both already take.
        // Stage 99.2.1: a Shopify channel's own setup page.
        : currentDoctype === 'Channel' && String(row.platform || '').toLowerCase() === 'shopify'
        ? `<button class="btn btn-outline btn-sm s-c6b76b" data-doc-action="shopify-setup" data-doc-id="${escapeHTMLText(row.id)}">Shopify</button>`
        : currentDoctype === 'PIMCatalog'
        ? `<button class="action-btn s-c6b76b" title="Share Link" aria-label="Get share link for catalog ${escapeHTMLText(row.id)}" data-doc-action="share-pim-catalog" data-doc-id="${escapeHTMLText(row.id)}" data-doc-name="${escapeHTMLText(row.name || row.id)}">
             <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="18" cy="5" r="3"/><circle cx="6" cy="12" r="3"/><circle cx="18" cy="19" r="3"/><line x1="8.59" y1="13.51" x2="15.42" y2="17.49"/><line x1="15.41" y1="6.51" x2="8.59" y2="10.49"/></svg>
           </button>`
        // 2026-10-10: Service Ticket (Stage 37.8) had its lifecycle routes
        // but no button calling them, so every ticket stopped at Draft. One
        // row action per status, through the dedicated endpoints.
        : currentDoctype === 'ServiceTicket' && SERVICE_TICKET_NEXT[row.status]
        ? serviceTicketActions(row)
        // 170.30 / 170.32: pay a Draft staff advance; complete a Planned milestone.
        : currentDoctype === 'StaffAdvance' && (row.status || 'Draft') === 'Draft'
        ? `<button class="action-btn s-c6b76b" title="Pay advance" aria-label="Pay advance ${escapeHTMLText(row.id)}" data-doc-action="staff-advance-pay" data-doc-id="${escapeHTMLText(row.id)}">Pay advance</button>`
        : currentDoctype === 'ProjectMilestone' && (row.status || 'Planned') === 'Planned'
        ? `<button class="action-btn s-c6b76b" title="Complete milestone" aria-label="Complete milestone ${escapeHTMLText(row.id)}" data-doc-action="milestone-complete" data-doc-id="${escapeHTMLText(row.id)}">Complete milestone</button>`
        // Stage 148.40: correct a batch's or serial's purity, karat and weights.
        : (currentDoctype === 'Batch' || currentDoctype === 'SerialNumber') && (state.permissions.isAdmin || state.permissions.create.has('InventoryAdjustment'))
        ? `<button class="btn btn-outline btn-sm s-c6b76b" data-doc-action="correct-piece" data-doc-id="${escapeHTMLText(row.id)}">Correct</button>` + (currentDoctype === 'SerialNumber' && row.hold_customer ? `<button class="btn btn-outline btn-sm s-c6b76b" data-doc-action="release-piece-hold" data-doc-id="${escapeHTMLText(row.id)}">Release</button>` : '')
        : '';
      tableHTML += `
        <td class="row-actions-cell s-30489c">
          ${prActions}
          ${currentDoctype !== 'PasswordResetRequest' && !['TradeChargeEntry', 'VendorAdvance', 'VendorRebateClaim'].includes(currentDoctype) && canUpdateDoctype(currentDoctype) ? `
          <button class="action-btn s-c6b76b" title="Edit" aria-label="Edit ${escapeHTMLText(row.id)}" data-doc-action="edit" data-doc-id="${escapeHTMLText(row.id)}">
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M11 4H4a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"/><path d="M18.5 2.5a2.121 2.121 0 0 1 3 3L12 15l-4 1 1-4 9.5-9.5z"/></svg>
          </button>` : ''}
          ${rowMenu([
            showHistory && { label: 'History', attrs: `data-doc-action="taxonomy-history" data-doc-id="${escapeHTMLText(row.id)}"` },
            currentDoctype !== 'PasswordResetRequest' && canCreateDoctype(currentDoctype) && { label: 'Copy', title: 'A new record with these details', attrs: `data-doc-action="copy" data-doc-id="${escapeHTMLText(row.id)}"` },
            currentDoctype !== 'PasswordResetRequest' && !['TradeChargeEntry', 'VendorAdvance', 'VendorRebateClaim'].includes(currentDoctype) && canDeleteDoctype(currentDoctype) && { label: 'Delete', danger: true, effect: 'Hidden from every list', attrs: `data-doc-action="delete" data-doc-id="${escapeHTMLText(row.id)}"` },
          ])}
        </td>
      </tr>`;
      return tableHTML;
    };
    // A redraw of the list the user has already scrolled (a tick, Select all) keeps
    // every row, so the page does not shrink under them and jump.
    const listKey = `${currentDoctype}|${currentTablePage}|${currentSearchQuery}`;
    const first = wrapper.dataset.listKey === listKey && wrapper.querySelectorAll('tbody tr').length > LIST_FIRST_ROWS ? items.length : LIST_FIRST_ROWS;
    wrapper.dataset.listKey = listKey;
    tableHTML += items.slice(0, first).map(rowHTML).join('');
    drawRest = () => drawRestOfRows(wrapper.querySelector('tbody'), items.slice(first), rowHTML);
  }

  tableHTML += `</tbody></table>`;
  wrapper.innerHTML = tableHTML;
  drawRest?.();
  const DOC_ACTIONS_IN_PROCUREMENT = new Set(['submit-quality-inspection', 'send-subcontract-order', 'receive-subcontract-order', 'merge-customer', 'submit-document', 'charge-bill', 'charge-lines', 'vendor-op']);
  if (!wrapper.dataset.actionListenersBound) {
    wrapper.dataset.actionListenersBound = 'true';
    wrapper.addEventListener('click', async event => {
      const button = event.target.closest('[data-doc-action]');
      if (!button) return;
      const id = button.dataset.docId;
      // 2026-10-09: these handlers live in view-procurement.js, which is only
      // loaded once someone opens a Procurement screen. Reached first from
      // Manufacturing (Quality Inspections, Subcontracting) or Setup
      // (Customers), the button called an undefined function through ?.()
      // and silently did nothing. Load the module first.
      if (DOC_ACTIONS_IN_PROCUREMENT.has(button.dataset.docAction)) {
        try { await loadViewModule('/view-procurement.js?v=1'); }
        catch (error) { console.error('Could not load the procurement actions', error); }
      }
      switch (button.dataset.docAction) {
        case 'submit-requisition': window.submitRequisitionForApproval?.(id); break;
        case 'combine-requisition': window.combineRequisitions?.(id, button.dataset.vendor); break;
        case 'convert-requisition': window.convertRequisition?.(id, button.dataset.target); break;
        case 'submit-quality-inspection': window.submitQualityInspectionForApproval?.(id); break;
        case 'send-subcontract-order': window.sendSubcontractOrder?.(id); break;
        case 'receive-subcontract-order': window.receiveSubcontractOrder?.(id, button.dataset.expectedQty); break;
        case 'merge-customer': window.mergeCustomerRow?.(id); break;
        case 'charge-bill': window.billChargeEntryRow?.(id, button.dataset.docName); break;
        case 'vendor-op': {
          await loadViewModule('/view-vendor-advance.js?v=1');
          const op = button.dataset.op;
          if (op === 'submit' || op === 'settle') window.vendorRebateOp?.(op, id); else window.vendorAdvanceOp?.(op, id, button.dataset.open, button.dataset.vendor, button.dataset.po);
          break;
        }
        case 'vendor-onboarding': await loadViewModule('/view-vendor-onboarding.js?v=1'); window.openVendorOnboarding?.(id, button.dataset.status); break;
        case 'privacy-requests': await loadViewModule('/view-privacy-requests.js?v=1'); window.openPrivacyRequests?.(id, currentDoctype); break;
        case 'set-off': {
          await loadViewModule('/view-set-off.js?v=1');
          if (button.dataset.op === 'reverse') window.reverseSetOff?.(id); else if (button.dataset.op === 'balances') window.openSetOffBalances?.(id); else window.openSetOffStatement?.(id);
          break;
        }
        case 'charge-lines': window.showChargeLinesRow?.(button.dataset.docName); break;
        case 'service-ticket': runServiceTicketStep(id, button.dataset.step, button); break;
        case 'staff-advance-pay': runProjectOrAdvanceAction('/api/v1/expenses/advance/pay', { advance_id: id }, 'Pay this advance? It posts to the ledger once.', 'Pay advance', button); break;
        case 'milestone-complete': runProjectOrAdvanceAction('/api/v1/projects/milestone/complete', { milestone_id: id }, 'Complete this milestone? A billable one raises a draft sales invoice.', 'Complete milestone', button); break;
        case 'submit-document': submitGenericDocForApproval(button.dataset.doctype, id, button); break;
        case 'run-pim-import': loadViewModule('/view-pim.js?v=1').then(() => window.openPIMImportTemplateRun?.(id)).catch(() => showToast('Import tools could not load. Refresh and try again.', { variant: 'error' })); break;
        case 'run-pim-export': window.runPIMExportTemplateRow?.(id); break;
        case 'share-pim-catalog': window.openPIMCatalogShareModal?.(id, button.dataset.docName); break;
        case 'shopify-setup': loadViewModule('./view-shopify.js').then(m => m.renderShopifyPage(document.getElementById('view-root'), id)).catch(() => showToast('The Shopify page could not load. Refresh and try again.', { variant: 'error' })); break;
        case 'release-piece-hold': loadViewModule('/view-piece-hold.js?v=1').then(() => window.releasePieceHold?.(visibleDocTableItems().find(r => r.id === id) || {})).catch(() => {}); break;
        case 'correct-piece': loadViewModule('./view-piece-correction.js').then(m => m.openPieceCorrection(currentDoctype, id)).catch(() => showToast('Could not load. Refresh and try again.', { variant: 'error' })); break;
        case 'taxonomy-history': window.viewTaxonomyHistory?.(id); break;
        case 'copy': window.copyRecord?.(currentDoctype, id); break;
        case 'edit': window.editDocRecord?.(id); break;
        case 'delete': window.deleteDocRecord?.(id); break;
      }
    });
    wrapper.addEventListener('change', event => {
      const input = event.target;
      if (input.matches('[data-pim-select-page]')) window.togglePIMBulkPageSelection?.(input.checked);
      else if (input.matches('[data-pim-doc-id]')) window.togglePIMBulkDocSelection?.(input.dataset.pimDocId, input.checked);
    });
  }
  updatePIMBulkEditBar();
  renderDocTablePager();
}

// BLD-045: the pager on its own, so a search or page change can show
// "loading" without rebuilding all 50 rows first (that doubled the render
// cost of every search keystroke burst and every page click).
function renderDocTablePager() {
  const paginator = document.getElementById('doc-table-pagination');
  if (!paginator) return;
  const total = state.docTotal;
  const pages = Math.max(1, Math.ceil(total / itemsPerPage));
  const start = (currentTablePage - 1) * itemsPerPage;
  // Stage 47.10: over 10k matches the server sends an estimate. The pager
  // then says "about 250,000" and Next follows whether this page was full,
  // since the estimate cannot say where the last page is.
  const estimated = state.docTotalEstimated;
  const end = estimated ? start + state.docData.length : Math.min(start + state.docData.length, total);
  const totalText = estimated ? `about ${Number(total.toPrecision(2)).toLocaleString()}` : total;
  const lastPage = estimated ? state.docData.length < itemsPerPage : currentTablePage === pages;
  // 276.9: nothing to page through, no pager.
  paginator.classList.toggle('hidden', total === 0 && currentTablePage === 1 && !docTableLoading);
  paginator.innerHTML = `
    <span>Showing ${total === 0 ? 0 : start + 1}-${end} of ${totalText}${docTableLoading ? ' — loading…' : ''}</span>
    <div class="pagination-buttons">
      <button class="pagination-btn" id="doc-table-prev-btn" data-page="${currentTablePage - 1}" ${currentTablePage === 1 || docTableLoading ? 'disabled' : ''}>Previous</button>
      <button class="pagination-btn" id="doc-table-next-btn" data-page="${currentTablePage + 1}" ${lastPage || docTableLoading ? 'disabled' : ''}>Next</button>
    </div>
  `;
  if (!paginator.dataset.actionListenersBound) {
    paginator.dataset.actionListenersBound = 'true';
    paginator.addEventListener('click', event => {
      const button = event.target.closest('[data-page]');
      if (button && !button.disabled) window.changeDocPage?.(Number(button.dataset.page));
    });
  }
}

function isPIMBulkEditDoctype() {
  if (currentDoctype === 'Item') return true;
  const active = state.activeDoctypes.find(doc => doc.name === currentDoctype);
  return active && String(active.module || '').toLowerCase() === 'pim';
}

function visibleDocTableItems() {
  // BLD-034: state.docData is already exactly this page's rows (server-side
  // limit/offset/search) - nothing left to re-filter or re-slice locally.
  return state.docData;
}

function updatePIMBulkEditBar() {
  const generic = document.getElementById('doc-bulk-bar');
  if (generic) {
    generic.classList.toggle('hidden', bulkSelectedDocIDs.size === 0);
    document.getElementById('doc-bulk-count').textContent = `${bulkSelectedDocIDs.size} ticked`;
  }
  const bar = document.getElementById('pim-bulk-edit-bar');
  const count = document.getElementById('pim-bulk-selection-count');
  const button = document.getElementById('pim-bulk-edit-button');
  if (!bar || !count || !button) return;
  const selected = bulkSelectedDocIDs.size;
  count.textContent = `${selected} selected`;
  button.disabled = selected === 0;
  bar.classList.toggle('hidden', selected === 0);
  const approveBtn = document.getElementById('pim-bulk-approve-button');
  const rejectBtn = document.getElementById('pim-bulk-reject-button');
  if (approveBtn) approveBtn.disabled = selected === 0;
  if (rejectBtn) rejectBtn.disabled = selected === 0;
}

// bulkDecideProductContent (Stage 26.4.6) approves/rejects every currently
// selected ProductContent row in one call - see engines.BulkDecideApproval.
// A rejection needs a comment (APPROV-0159 already enforces this per-
// document server-side); collected once up front rather than per row.
window.bulkDecideProductContent = async function(decision) {
  const ids = [...bulkSelectedDocIDs];
  if (ids.length === 0) return;
  let comment = '';
  if (decision === 'Rejected') {
    comment = (await showCustomPrompt('Reason for rejecting these documents:', '', 'Bulk Reject')) || '';
    if (!comment.trim()) {
      await showCustomAlert('A comment is required to reject.', 'Bulk Reject');
      return;
    }
  }
  if (!await showCustomConfirm(`${decision} ${ids.length} selected content record${ids.length === 1 ? '' : 's'}?`, `Confirm Bulk ${decision}`)) return;
  const res = await apiFetch('/api/v1/approval/bulk-decide', {
    method: 'POST',
    body: JSON.stringify({ doctype: 'ProductContent', document_ids: ids, decision, comment })
  });
  if (!res) return;
  if (!res.ok) {
    await showApiError(res, `Bulk ${decision.toLowerCase()} failed.`);
    return;
  }
  const data = await res.json();
  const failedCount = Object.keys(data.failed || {}).length;
  bulkSelectedDocIDs = new Set();
  await showCustomAlert(`${(data.succeeded || []).length} succeeded, ${failedCount} failed.`, `Bulk ${decision} Complete`);
  renderView('doctype-table');
};

window.togglePIMBulkDocSelection = function(id, selected) {
  if (selected) bulkSelectedDocIDs.add(id);
  else bulkSelectedDocIDs.delete(id);
  const row = visibleDocTableItems().find(r => r.id === id);
  if (row) bulkSelectedRows.set(id, row);
  updatePIMBulkEditBar();
};

window.togglePIMBulkPageSelection = function(selected) {
  visibleDocTableItems().forEach(row => {
    if (selected) { bulkSelectedDocIDs.add(row.id); bulkSelectedRows.set(row.id, row); }
    else bulkSelectedDocIDs.delete(row.id);
  });
  renderDocTable();
};

// Stage 139.6e: what can be done to every ticked row of a record list. Export
// is the ticked rows as a CSV (rows ticked on other pages included); Submit
// and Delete go through the same endpoint as the row's own button, one row
// after another - up to 40 a run, as the session's request budget is 60 a
// minute.
const GENERIC_SUBMIT_DOCTYPES = new Set(['Appraisal', 'Grievance', 'HoldReleaseRequest', 'SupplierSubmission', 'QualityInspection', 'PurchaseRequisition', 'MediaRuleException', 'DeclarationPack']);
const bulkSelectedRows = new Map();
const BULK_RUN_LIMIT = 40;
async function runDocBulk(kind, button) {
  const ids = [...bulkSelectedDocIDs];
  if (!ids.length) return;
  const label = getDoctypeLabel(currentDoctype);
  if (kind === 'export') {
    // 403.6: a coupon export is logged with who made it, and the export freeze stops it.
    if (currentDoctype === 'Voucher') {
      const res = await apiFetch('/api/v1/loyalty/coupons/export', { method: 'POST', body: JSON.stringify({ count: ids.length }) });
      if (!res || !res.ok) { await showApiError(res, 'The coupons were not exported.'); return; }
    }
    const fields = state.activeDocFields;
    const cell = v => {
      let s = v == null ? '' : typeof v === 'object' ? JSON.stringify(v) : String(v);
      if (/^[=+\-@\t\r]/.test(s) && isNaN(Number(s))) s = `'${s}`; // 49.4.3: a spreadsheet must not run a cell
      return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
    };
    const lines = [['ID', ...fields.map(f => getTranslatedLabel(f.label))],
      ...ids.map(id => bulkSelectedRows.get(id) || { id }).map(r => [r.id, ...fields.map(f => r[f.fieldname])])];
    const a = document.createElement('a');
    a.href = URL.createObjectURL(new Blob(['﻿' + lines.map(l => l.map(cell).join(',')).join('\r\n')], { type: 'text/csv' }));
    a.download = `${label.replace(/[^A-Za-z0-9]+/g, '-')}-${new Date().toISOString().slice(0, 10)}.csv`;
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
    return;
  }
  const todo = ids.slice(0, BULK_RUN_LIMIT);
  const verb = kind === 'delete' ? 'Delete' : 'Submit for approval';
  const rest = ids.length - todo.length;
  if (!await showCustomConfirm(`${verb}: ${todo.length} ticked ${label} record${todo.length === 1 ? '' : 's'}?${rest ? ` The other ${rest} can be done in a second run.` : ''}`, verb)) return;
  button.disabled = true;
  let done = 0;
  const failed = [];
  try {
    for (const id of todo) {
      const res = kind === 'delete'
        ? await apiFetch(`/api/v1/doc/${encodeURIComponent(currentDoctype)}/${encodeURIComponent(id)}`, { method: 'DELETE' })
        : await apiFetch('/api/v1/approval/submit', { method: 'POST', body: JSON.stringify({ doctype: currentDoctype, document_id: id }) });
      if (res && res.ok) done++;
      else failed.push(id);
    }
  } finally {
    button.disabled = false;
  }
  const did = kind === 'delete' ? 'deleted' : 'submitted for approval';
  showToast(failed.length
    ? `${done} ${did}. Not done: ${failed.slice(0, 5).join(', ')}${failed.length > 5 ? '…' : ''} - open one to see why.`
    : `${done} ${did}.`, { variant: failed.length ? 'warning' : 'success', ms: 8000 });
  renderView('doctype-table');
}

// submitRequisitionForApproval (Stage 26.3.2) posts through the same
// generic /api/v1/approval/submit endpoint submitPOForApproval/
// submitExpenseForApproval already use for their own doctypes - Stage 17.7's
// approval_rules for PurchaseRequisition were already configured, this was
// only ever missing a caller.
window.submitRequisitionForApproval = async function(documentId) {
  const res = await apiFetch('/api/v1/approval/submit', {
    method: 'POST',
    body: JSON.stringify({ doctype: 'PurchaseRequisition', document_id: documentId })
  });
  if (!res) return;
  if (!res.ok) {
    await showApiError(res, 'Failed to submit for approval.');
    return;
  }
  renderView('doctype-table');
};

// The generic table is lazy-loaded independently of procurement. Keep its
// approval action here so a hold-release maker can submit without first
// visiting a procurement screen (which exports a similarly named helper).
async function submitGenericDocForApproval(doctype, documentId, button) {
  if (button.disabled) return;
  button.disabled = true;
  try {
    const res = await apiFetch('/api/v1/approval/submit', {
      method: 'POST',
      body: JSON.stringify({ doctype, document_id: documentId })
    });
    if (!res) return;
    if (!res.ok) {
      await showApiError(res, 'Failed to submit for approval.');
      return;
    }
    showToast(`${getDoctypeLabel(doctype)} submitted for approval.`, { variant: 'info' });
    renderView('doctype-table');
  } finally {
    button.disabled = false;
  }
}

// Service Ticket lifecycle: Draft -> Assigned -> InProgress -> Resolved ->
// Closed, each step through its own endpoint so the checks there run (a
// resolution note is required; closing uses a visit from the service
// contract). Cancel is offered until the work is resolved.
const SERVICE_TICKET_NEXT = {
  Draft: ['assign', 'Assign'],
  Assigned: ['start', 'Start'],
  InProgress: ['resolve', 'Resolve'],
  Resolved: ['close', 'Close'],
};

function serviceTicketActions(row) {
  const [step, label] = SERVICE_TICKET_NEXT[row.status];
  const button = (s, l) => `<button class="action-btn s-c6b76b" title="${l}" aria-label="${l} service ticket ${escapeHTMLText(row.code || row.id)}" data-doc-action="service-ticket" data-step="${s}" data-doc-id="${escapeHTMLText(row.id)}">${l}</button>`;
  return button(step, label) +
    (row.status === 'Assigned' ? button('assign', 'Reassign') : '') +
    (row.status !== 'Resolved' ? button('cancel', 'Cancel') : '');
}

// 170.30 / 170.32: one confirmed POST for a staff advance or milestone row.
async function runProjectOrAdvanceAction(url, body, question, title, button) {
  if (!await showCustomConfirm(question, title)) return;
  if (button.disabled) return;
  button.disabled = true;
  try {
    const res = await apiFetch(url, { method: 'POST', body: JSON.stringify(body) });
    if (!res) return;
    if (!res.ok) {
      await showApiError(res, `${title} failed.`);
      return;
    }
    const out = await res.json().catch(() => ({}));
    showToast(out.invoice_id ? `Done. Draft invoice ${out.invoice_id}.` : 'Done.', { variant: 'success' });
    renderView('doctype-table');
  } finally {
    button.disabled = false;
  }
}

// 170.33: book project revenue for one month (YYYY-MM); safe to run again.
async function runProjectRevenue(button) {
  const d = new Date();
  d.setMonth(d.getMonth() - 1);
  const last = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`;
  const period = (await showCustomPrompt('Month (YYYY-MM):', last, 'Run revenue') || '').trim();
  if (!period) return;
  if (button.disabled) return;
  button.disabled = true;
  try {
    const res = await apiFetch('/api/v1/projects/revenue/run', { method: 'POST', body: JSON.stringify({ period }) });
    if (!res) return;
    if (!res.ok) {
      await showApiError(res, 'Revenue could not be run.');
      return;
    }
    const out = await res.json().catch(() => ({}));
    showToast(`Revenue run for ${period}: ${(out.projects || []).length} project(s).`, { variant: 'success' });
  } finally {
    button.disabled = false;
  }
}

// 288.2: after (optional) redraws the caller's page instead of the list.
async function runServiceTicketStep(id, step, button, after) {
  let body = {};
  if (step === 'assign') {
    const who = (await showCustomPrompt('Username of the technician who will do the work:', '', 'Assign Service Ticket') || '').trim();
    if (!who) return;
    body = { assigned_to: who };
  } else if (step === 'resolve') {
    const notes = (await showCustomPrompt('What was done to fix it?', '', 'Resolve Service Ticket') || '').trim();
    if (!notes) return;
    body = { resolution_notes: notes };
  } else if (step === 'cancel') {
    const reason = (await showCustomPrompt('Why is this ticket being cancelled?', '', 'Cancel Service Ticket') || '').trim();
    if (!reason) return;
    body = { cancellation_reason: reason };
  } else if (step === 'close') {
    if (!await showCustomConfirm('Close this ticket? If it is under a service contract, one visit is used.', 'Close Service Ticket')) return;
  }
  if (button.disabled) return;
  button.disabled = true;
  try {
    const res = await apiFetch(`/api/v1/service/ticket/${encodeURIComponent(id)}/${step}`, { method: 'POST', body: JSON.stringify(body) });
    if (!res) return;
    if (!res.ok) {
      await showApiError(res, 'The service ticket could not be updated.');
      return;
    }
    if (after) after(); else renderView('doctype-table');
  } finally {
    button.disabled = false;
  }
}

// convertRequisition (Stage 26.3.2) is the frontend for
// engines.ConvertRequisitionToOrder (Stage 17.7), which already existed and
// was already routed (POST /api/v1/procurement/convert-requisition) but had
// no UI action calling it. store_code/financial_year aren't stored on the
// requisition itself, so they're asked for here, same as GRN's own workbench
// asks for what its source document doesn't carry.
// Stage 148.14: a request made of item lines goes to POs through Combine.
function prLines(row) {
  try { const v = typeof row.items === 'string' ? JSON.parse(row.items || '[]') : row.items; return Array.isArray(v) ? v : []; } catch { return []; }
}
function prHasLines(row) { return prLines(row).length > 0; }
window.combineRequisitions = async function(requisitionId, defaultVendor) {
  await loadViewModule('/view-vendor-advance.js?v=1');
  window.openCombineRequisitions?.(defaultVendor);
};

window.convertRequisition = async function(requisitionId, target) {
  const storeCode = await showCustomPrompt('Store code for the new document:', 'HO', `Convert to ${target === 'RFQ' ? 'RFQ' : 'Purchase Order'}`);
  if (!storeCode) return;
  const financialYear = await showCustomPrompt('Financial year (e.g. 26-27):', '', `Convert to ${target === 'RFQ' ? 'RFQ' : 'Purchase Order'}`);
  if (!financialYear) return;
  const res = await apiFetch('/api/v1/procurement/convert-requisition', {
    method: 'POST',
    body: JSON.stringify({ requisition_id: requisitionId, target, store_code: storeCode, financial_year: financialYear })
  });
  if (!res) return;
  if (!res.ok) {
    await showApiError(res, 'Failed to convert requisition.');
    return;
  }
  const data = await res.json();
  await showCustomAlert(`Converted to ${target === 'RFQ' ? 'RFQ' : 'Purchase Order'} ${data.new_document_id}.`, 'Requisition Converted');
  renderView('doctype-table');
};

// viewTaxonomyHistory (Stage 26.4.3) shows one taxonomy document's existing
// audit_logs trail in a lightweight read-only modal, reusing the same
// .modal-overlay/.modal-container primitives the bulk-edit modal below
// uses instead of introducing a second modal component.
window.viewTaxonomyHistory = async function(id) {
  const res = await apiFetch(`/api/v1/pim/taxonomy-history/${encodeURIComponent(currentDoctype)}/${encodeURIComponent(id)}`);
  if (!res) return;
  if (!res.ok) {
    await showApiError(res, 'Failed to load history for this record.');
    return;
  }
  const entries = await res.json();

  document.getElementById('pim-history-modal')?.remove();
  const overlay = document.createElement('div');
  overlay.className = 'modal-overlay open';
  overlay.id = 'pim-history-modal';
  const rows = entries.length === 0
    ? `<tr><td colspan="3" class="text-center text-muted">No history recorded yet. Entries appear here the first time this record is edited.</td></tr>`
    : entries.map(e => `<tr><td>${e.created_at || ''}</td><td>${escapeHTMLText(e.user_id || '')}</td><td>${escapeHTMLText(e.details || '')}</td></tr>`).join('');
  overlay.innerHTML = `
    <div class="modal-container">
      <div class="modal-header"><h3 class="modal-title">History: ${escapeHTMLText(getDoctypeLabel(currentDoctype))} ${escapeHTMLText(id)}</h3><button type="button" class="modal-close" aria-label="Close">×</button></div>
      <div class="modal-body"><div class="table-wrapper"><table><thead><tr><th>When</th><th>User</th><th>Change</th></tr></thead><tbody>${rows}</tbody></table></div></div>
      <div class="modal-footer"><button type="button" class="btn btn-secondary">Close</button></div>
    </div>`;
  document.body.appendChild(overlay);
  const close = () => overlay.remove();
  overlay.querySelector('.modal-close').addEventListener('click', close);
  overlay.querySelector('.btn-secondary').addEventListener('click', close);
};

// openPIMProductGroupActionsModal (Stage 36.1.3) is the Product Group's
// production consumer surface: pick a saved static or dynamic group, see how
// many products it resolves to right now, then either export it or bulk edit
// it. It reuses the same .modal-overlay primitives and the same
// /api/v1/pim/bulk-edit endpoint as the selection-based path above - the only
// difference is that the server resolves the target list from the group.
window.openPIMProductGroupActionsModal = async function() {
  const groupsRes = await apiFetch('/api/v1/doc/PIMProductGroup');
  if (!groupsRes) return;
  if (!groupsRes.ok) {
    await showApiError(groupsRes, 'Could not load product groups.');
    return;
  }
  const groups = (await groupsRes.json()).filter(g => (g.status || 'Active') === 'Active');
  if (groups.length === 0) {
    showCustomAlert('No active product groups exist yet. Create one under PIM » Product Group first.', 'Group Actions');
    return;
  }
  const fields = (state.activeDocFields || []).filter(field => field.fieldname !== 'id' && field.fieldname !== 'code');

  document.getElementById('pim-group-actions-modal')?.remove();
  const overlay = document.createElement('div');
  overlay.className = 'modal-overlay open';
  overlay.id = 'pim-group-actions-modal';
  overlay.innerHTML = `
    <div class="modal-container">
      <div class="modal-header"><h3 class="modal-title">Product Group Actions</h3><button type="button" class="modal-close" aria-label="Close">&times;</button></div>
      <div class="modal-body">
        <div class="form-group">
          <label class="form-label" for="pim-group-select">Product group</label>
          <select class="form-select" id="pim-group-select">${groups.map(g => `<option value="${escapeHTMLText(g.id)}">${escapeHTMLText(g.name || g.id)} (${escapeHTMLText(g.group_type || '')})</option>`).join('')}</select>
        </div>
        <p class="text-muted s-5e0faa" id="pim-group-count">Resolving membership&hellip;</p>
        <div class="form-group"><label class="form-label" for="pim-group-field">Field to edit</label><select class="form-select" id="pim-group-field">${fields.map(f => `<option value="${escapeHTMLText(f.fieldname)}">${escapeHTMLText(getTranslatedLabel(f.label))}</option>`).join('')}</select></div>
        <div class="form-group"><label class="form-label" id="pim-group-value-label">New value</label><div id="pim-group-value"></div></div>
        <p class="text-muted s-06ed28">Applies to the group's members at confirm time.</p>

        <div class="s-c4ca9e">
          <label class="form-label s-fdf33f" title="Seeds a Draft in the target language, copied from each product's Approved content in the source language - not a machine translation. A human still has to translate the text and submit it for approval like any other content.">Bulk Catalog Translation (Stage 36.7.5)</label>
          <div class="s-97380c">
            <div class="form-group s-ef0b7a">
              <label class="form-label" for="pim-group-xlt-source">Source language</label>
              <input type="text" id="pim-group-xlt-source" class="form-input s-db4cf1" value="en">
            </div>
            <div class="form-group s-ef0b7a">
              <label class="form-label" for="pim-group-xlt-target">Target language</label>
              <input type="text" id="pim-group-xlt-target" class="form-input s-db4cf1" placeholder="e.g. hi">
            </div>
            <button type="button" class="btn btn-outline" id="pim-group-xlt-run">Seed Translations</button>
          </div>
          <div id="pim-group-xlt-result" class="s-56f435"></div>
        </div>
      </div>
      <div class="modal-footer">
        <button type="button" class="btn btn-secondary" id="pim-group-cancel">Cancel</button>
        <button type="button" class="btn btn-outline" id="pim-group-export">Export CSV</button>
        <button type="button" class="btn btn-primary" id="pim-group-edit">Bulk edit group</button>
      </div>
    </div>`;
  document.body.appendChild(overlay);

  const close = () => overlay.remove();
  overlay.querySelector('.modal-close').addEventListener('click', close);
  overlay.querySelector('#pim-group-cancel').addEventListener('click', close);

  const groupSelect = overlay.querySelector('#pim-group-select');
  const countEl = overlay.querySelector('#pim-group-count');
  const refreshCount = async () => {
    countEl.textContent = 'Resolving membership…';
    const res = await apiFetch(`/api/v1/pim/product-groups/${encodeURIComponent(groupSelect.value)}/members`);
    if (!res || !res.ok) { countEl.textContent = 'Could not resolve this group right now.'; return; }
    const resolved = await res.json();
    countEl.textContent = `${resolved.member_count} product${resolved.member_count === 1 ? '' : 's'} currently in this group.`;
  };
  groupSelect.addEventListener('change', refreshCount);

  const fieldSelect = overlay.querySelector('#pim-group-field');
  const renderValueInput = () => {
    const field = fields.find(candidate => candidate.fieldname === fieldSelect.value);
    const holder = overlay.querySelector('#pim-group-value');
    holder.replaceChildren();
    if (!field) return;
    let input;
    if (field.fieldtype === 'Select') {
      input = document.createElement('select');
      input.className = 'form-select';
      (field.options || '').split(',').filter(Boolean).forEach(value => {
        const option = document.createElement('option');
        option.value = value.trim();
        option.textContent = value.trim();
        input.appendChild(option);
      });
    } else {
      input = document.createElement('input');
      input.className = 'form-input';
      input.type = field.fieldtype === 'Number' ? 'number' : 'text';
    }
    input.id = 'pim-group-value-input';
    holder.appendChild(input);
    overlay.querySelector('#pim-group-value-label').textContent = `New ${getTranslatedLabel(field.label)}`;
  };
  fieldSelect.addEventListener('change', renderValueInput);
  renderValueInput();

  overlay.querySelector('#pim-group-export').addEventListener('click', async () => {
    const res = await apiFetch(`/api/v1/pim/product-groups/${encodeURIComponent(groupSelect.value)}/export.csv`);
    if (!res) return;
    if (!res.ok) { await showApiError(res, 'Failed to export this product group.'); return; }
    const blob = await res.blob();
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `product_group_${groupSelect.value.replace(/[^A-Za-z0-9_-]/g, '_')}.csv`;
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
  });

  overlay.querySelector('#pim-group-edit').addEventListener('click', async () => {
    const field = fields.find(candidate => candidate.fieldname === fieldSelect.value);
    const input = overlay.querySelector('#pim-group-value-input');
    if (!field || !input) return;
    if (field.mandatory && String(input.value).trim() === '') return;
    const value = field.fieldtype === 'Number' ? Number(input.value) : input.value;
    const groupName = groupSelect.options[groupSelect.selectedIndex].textContent;
    if (!await showCustomConfirm(`Update every product currently in ${groupName}?`, 'Confirm Group Bulk Edit')) return;
    const res = await apiFetch('/api/v1/pim/bulk-edit', {
      method: 'POST',
      body: JSON.stringify({ doctype: currentDoctype, group_id: groupSelect.value, field: field.fieldname, value })
    });
    if (!res) return;
    if (!res.ok) { await showApiError(res, 'Group bulk edit failed. No records were changed.'); return; }
    const result = await res.json();
    close();
    await showCustomAlert(`${result.updated_count} record${result.updated_count === 1 ? '' : 's'} updated.`, 'Bulk Edit Complete');
    renderView('doctype-table');
  });

  overlay.querySelector('#pim-group-xlt-run').addEventListener('click', async () => {
    const source = overlay.querySelector('#pim-group-xlt-source').value.trim();
    const target = overlay.querySelector('#pim-group-xlt-target').value.trim();
    const resultEl = overlay.querySelector('#pim-group-xlt-result');
    if (!source || !target) {
      resultEl.innerHTML = `<div class="login-error">Source and target language are both required.</div>`;
      return;
    }
    const groupName = groupSelect.options[groupSelect.selectedIndex].textContent;
    if (!await showCustomConfirm(`Seed ${target} Draft content (from ${source}) for every product currently in ${groupName}? Existing content in ${target} is left untouched.`, 'Seed Translations')) return;
    resultEl.innerHTML = `<div class="text-muted">Seeding&hellip;</div>`;
    const res = await apiFetch('/api/v1/pim/translations/seed', {
      method: 'POST',
      body: JSON.stringify({ group_id: groupSelect.value, source_language: source, target_language: target })
    });
    if (!res) return;
    if (!res.ok) { await showApiError(res, 'Bulk translation seeding failed.'); resultEl.innerHTML = ''; return; }
    const outcomes = await res.json();
    const ok = outcomes.filter(o => !o.error).length;
    resultEl.innerHTML = `<div class="table-wrapper"><p>${ok} of ${outcomes.length} item(s) seeded.</p><table><thead><tr><th>Item</th><th>Result</th></tr></thead><tbody>${
      outcomes.map(o => `<tr><td class="s-72126d">${escapeHTMLText(o.item_code)}</td><td>${o.error ? `<span class="badge badge-secondary">${escapeHTMLText(o.error)}</span>` : `<span class="badge badge-success">Seeded as Draft</span>`}</td></tr>`).join('')
    }</tbody></table></div>`;
  });

  await refreshCount();
};

// runPIMExportTemplateRow (Stage 36.4.1/36.4.3) runs one export template and
// downloads its CSV - same authenticated-blob pattern as
// downloadReportExportCSV/the search-feed export above.
window.runPIMExportTemplateRow = async function(id) {
  const res = await apiFetch(`/api/v1/pim/export-templates/${encodeURIComponent(id)}/run`, { method: 'POST' });
  if (!res) return;
  if (!res.ok) { await showApiError(res, 'Failed to run this export template.'); return; }
  const blob = await res.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = `pim_export_${id.replace(/[^A-Za-z0-9_-]/g, '_')}.csv`;
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(url);
};

// openPIMCatalogShareModal (Stage 36.4.4) mints/rotates a catalog's share
// link and shows the full, ready-to-copy URL exactly once - the raw token
// is never retrievable again after this, the same one-time-reveal posture
// Stage 36.3.4's import hook token and Stage 38.2a's API keys both already
// take. tenant_id travels in the URL itself (not a header) because the link
// has to work from a plain browser click with no session.
window.openPIMCatalogShareModal = async function(id, name) {
  if (!await showCustomConfirm(`Mint a new share link for "${name}"? Any link shared before this will stop working immediately.`, 'Catalog Share Link')) return;
  const res = await apiFetch(`/api/v1/pim/catalogs/${encodeURIComponent(id)}/rotate-share-token`, { method: 'POST' });
  if (!res) return;
  if (!res.ok) { await showApiError(res, 'Failed to mint a share link for this catalog.'); return; }
  const result = await res.json();
  const shareURL = `${location.origin}/pim-catalog-share.html?tenant_id=${encodeURIComponent(result.tenant_id)}&token=${encodeURIComponent(result.share_token)}`;

  document.getElementById('pim-catalog-share-modal')?.remove();
  const overlay = document.createElement('div');
  overlay.className = 'modal-overlay open';
  overlay.id = 'pim-catalog-share-modal';
  overlay.innerHTML = `
    <div class="modal-container">
      <div class="modal-header"><h3 class="modal-title">Share Link: ${escapeHTMLText(name)}</h3><button type="button" class="modal-close" aria-label="Close">&times;</button></div>
      <div class="modal-body">
        <p class="text-muted s-5e0faa">Anyone with this link can view it. Shown once.</p>
        <div class="form-group"><input class="form-input" id="pim-catalog-share-url" readonly value="${escapeHTMLText(shareURL)}" ${actionAttrs('selectFieldText', [ACTION_ARG_ELEMENT])}></div>
      </div>
      <div class="modal-footer">
        <button type="button" class="btn btn-secondary" id="pim-catalog-share-close">Close</button>
        <button type="button" class="btn btn-primary" id="pim-catalog-share-copy">Copy Link</button>
      </div>
    </div>`;
  document.body.appendChild(overlay);
  const close = () => overlay.remove();
  overlay.querySelector('.modal-close').addEventListener('click', close);
  overlay.querySelector('#pim-catalog-share-close').addEventListener('click', close);
  overlay.querySelector('#pim-catalog-share-copy').addEventListener('click', async () => {
    try {
      await navigator.clipboard.writeText(shareURL);
      showCustomAlert('Share link copied to clipboard.', 'Copied');
    } catch {
      overlay.querySelector('#pim-catalog-share-url').select();
    }
  });
};

window.openPIMBulkEditModal = function() {
  if (bulkSelectedDocIDs.size === 0) return;
  const fields = state.activeDocFields.filter(field => field.fieldname !== 'id' && field.fieldname !== 'code');
  if (fields.length === 0) {
    showCustomAlert('This document type has no editable fields.', 'Bulk Edit');
    return;
  }

  document.getElementById('pim-bulk-edit-modal')?.remove();
  const overlay = document.createElement('div');
  overlay.className = 'modal-overlay open';
  overlay.id = 'pim-bulk-edit-modal';
  overlay.innerHTML = `
    <div class="modal-container">
      <div class="modal-header"><h3 class="modal-title">Edit ${bulkSelectedDocIDs.size} selected ${escapeHTMLText(getDoctypeLabel(currentDoctype))} record${bulkSelectedDocIDs.size === 1 ? '' : 's'}</h3><button type="button" class="modal-close" aria-label="Close">×</button></div>
      <form><div class="modal-body"><div class="form-group"><label class="form-label">Field</label><select class="form-select" id="pim-bulk-field"></select></div><div class="form-group"><label class="form-label" id="pim-bulk-value-label">New value</label><div id="pim-bulk-value"></div></div><p class="text-muted s-06ed28">Preview: this change will update all ${bulkSelectedDocIDs.size} selected records. Approved records are returned to Pending Approval when their doctype is approval-gated.</p></div><div class="modal-footer"><button type="button" class="btn btn-secondary">Cancel</button><button type="submit" class="btn btn-primary">Confirm bulk edit</button></div></form>
    </div>`;
  document.body.appendChild(overlay);

  const close = () => overlay.remove();
  overlay.querySelector('.modal-close').addEventListener('click', close);
  overlay.querySelector('.btn-secondary').addEventListener('click', close);
  const fieldSelect = overlay.querySelector('#pim-bulk-field');
  fields.forEach(field => {
    const option = document.createElement('option');
    option.value = field.fieldname;
    option.textContent = getTranslatedLabel(field.label);
    fieldSelect.appendChild(option);
  });
  const renderValueInput = () => {
    const field = fields.find(candidate => candidate.fieldname === fieldSelect.value);
    const holder = overlay.querySelector('#pim-bulk-value');
    holder.replaceChildren();
    let input;
    if (field.fieldtype === 'Select') {
      input = document.createElement('select');
      input.className = 'form-select';
      field.options.split(',').filter(Boolean).forEach(value => {
        const option = document.createElement('option');
        option.value = value.trim();
        option.textContent = value.trim();
        input.appendChild(option);
      });
    } else {
      input = document.createElement('input');
      input.className = 'form-input';
      input.type = field.fieldtype === 'Number' ? 'number' : 'text';
    }
    input.id = 'pim-bulk-value-input';
    input.required = field.mandatory;
    holder.appendChild(input);
    overlay.querySelector('#pim-bulk-value-label').textContent = `New ${getTranslatedLabel(field.label)}`;
  };
  fieldSelect.addEventListener('change', renderValueInput);
  renderValueInput();
  overlay.querySelector('form').addEventListener('submit', async event => {
    event.preventDefault();
    const field = fields.find(candidate => candidate.fieldname === fieldSelect.value);
    const input = overlay.querySelector('#pim-bulk-value-input');
    const value = field.fieldtype === 'Number' ? Number(input.value) : input.value;
    if (field.mandatory && String(input.value).trim() === '') return;
    const count = bulkSelectedDocIDs.size;
    if (!await showCustomConfirm(`Update ${count} selected ${getDoctypeLabel(currentDoctype)} record${count === 1 ? '' : 's'}?`, 'Confirm Bulk Edit')) return;
    const res = await apiFetch('/api/v1/pim/bulk-edit', { method: 'POST', body: JSON.stringify({ doctype: currentDoctype, ids: [...bulkSelectedDocIDs], field: field.fieldname, value }) });
    if (!res) return;
    if (!res.ok) {
      await showApiError(res, 'Bulk edit failed. No records were changed.');
      return;
    }
    close();
    bulkSelectedDocIDs = new Set();
    await showCustomAlert(`${count} record${count === 1 ? '' : 's'} updated.`, 'Bulk Edit Complete');
    renderView('doctype-table');
  });
};

window.changeDocPage = function(page) {
  currentTablePage = page;
  refreshDocTablePage();
  saveNavState();
};

window.deleteDocRecord = async function(id) {
  if (await showCustomConfirm('Delete this record?')) {
    // BLD-035: unencoded, this 404s for the great majority of real records -
    // Stage 51.1 made every Master/Transaction's id equal its human-readable
    // code (e.g. "Vendor/HQ/2026/000002"), and an un-encoded "/" splits the
    // URL into extra path segments the {id} route pattern doesn't match.
    // savePurchaseOrder's own PO composer already encodes its equivalent URL
    // - this generic path just never got the same fix.
    const res = await apiFetch(`/api/v1/doc/${currentDoctype}/${encodeURIComponent(id)}`, { method: 'DELETE' });
    if (!res) return;
    if (res.ok) {
      renderView('doctype-table');
    } else {
      await showApiError(res, 'Failed to delete record.');
    }
  }
};

// Stage 50/AUD-09: after a successful save (or Cancel, or the X button),
// document.activeElement was left on the dialog's own Save/Cancel/close
// button, now hidden by modal.classList.remove('open') - a keyboard or
// screen-reader user's next Tab/interaction went nowhere visible, since
// focus was sitting inside a display:none subtree. These two helpers are a
// shared choke point rather than a per-modal fix: capture whatever had
// focus right before a modal opened (almost always the button that
// triggered it - "+ New Vendor", a row's "Edit" action, etc.), and restore
// focus there when it closes. If that element is gone - the common case
// BLD-011 calls out explicitly: the record's own row/trigger was removed
// (deleted, or the list re-rendered) - fall back to #view-root, given
// `tabindex="-1"` in index.html for exactly this, rather than leaving focus
// on a now-invisible element or letting it silently fall back to <body>.
let modalReturnFocusEl = null;
function captureFocusForModalReturn() {
  modalReturnFocusEl = document.activeElement;
}
function restoreFocusAfterModalClose() {
  const target = modalReturnFocusEl;
  modalReturnFocusEl = null;
  if (target && document.body.contains(target) && typeof target.focus === 'function') {
    target.focus();
    return;
  }
  document.getElementById('view-root')?.focus();
}

// Stage 50/BLD-011 follow-up: live-verifying AUD-09's Done bar ("cover ...
// save/cancel/Escape") found Escape did nothing at all here - Save and
// Cancel both already ran through closeDynamicModal() (the modal's own
// buttons), but there was no keyboard equivalent, unlike this app's other
// Escape-closable surfaces (nav drawer, account menu, submenus). One
// document-level handler covers it without touching the modal's own markup.
document.addEventListener('keydown', (e) => {
  const modal = document.getElementById('dynamic-modal');
  if (!modal?.classList.contains('open')) return;
  // A confirmation/error dialog above this form owns its own keyboard input.
  if (!document.getElementById('custom-dialog-container')?.classList.contains('hidden')) return;
  if (e.key === 'Escape') {
    e.preventDefault();
    closeDynamicModal();
  } else if (e.key === 'Tab') {
    const controls = [...modal.querySelectorAll('button, input:not([type="hidden"]), select, textarea, a[href], [tabindex]')]
      .filter(el => !el.disabled && el.tabIndex >= 0 && el.getClientRects().length && !el.closest('[inert]'));
    const first = controls[0], last = controls[controls.length - 1];
    const focus = document.activeElement;
    if (first && (!modal.contains(focus) || (e.shiftKey ? focus === first : focus === last))) {
      e.preventDefault();
      (e.shiftKey ? last : first).focus();
    }
  }
});

// Open Dynamic Creation Modal. Pass an existing record (as returned by
// GET /api/v1/doc/{doctype}/{id}) to switch into edit mode instead of
// create - see editDocRecord below, the only caller that does this.
window.openDynamicModal = async function(existingRecord, createDefaults = {}) {
  // These are audit records emitted by the dedicated reset workflow. Users
  // are identities, not documents: generic Link(User)/CRUD cannot create a
  // valid reset and must not replace the audited dual-control endpoint.
  if (currentDoctype === 'PasswordResetRequest') {
    await renderView('users');
    return;
  }
  captureFocusForModalReturn();
  const modal = document.getElementById('dynamic-modal');
  const title = document.getElementById('dynamic-modal-title');
  const body = document.getElementById('dynamic-modal-body');
  if (!modal) return;

  // Only a fetched record selects edit mode, never a DOM click event.
  const isEdit = !!existingRecord && typeof existingRecord.id === 'string' && existingRecord.id.length > 0;
  editingDocID = isEdit ? existingRecord.id : null;
  editingDocVersion = isEdit && typeof existingRecord.version === 'number' ? existingRecord.version : null;
  title.textContent = `${isEdit ? 'Edit' : 'New'} ${getDoctypeLabel(currentDoctype)}`;
  body.innerHTML = '';
  if (currentDoctype === 'CycleCountLine' && !isEdit) {
    const note = document.createElement('p');
    note.className = 'form-group-wide';
    note.textContent = 'Blind count: enter what you see.';
    body.appendChild(note);
  }

  const activeDoc = state.activeDoctypes.find(d => d.name === currentDoctype);
  const isMaster = activeDoc && activeDoc.document_type === 'Master';
  // Stage 127.3: every saved transaction prints - its own format, or the
  // generic one (header + lines) when it has none.
  if (isEdit && !isMaster) {
    const printBtn = document.createElement('button');
    printBtn.type = 'button';
    printBtn.className = 'btn btn-outline btn-sm';
    printBtn.style.marginLeft = '12px';
    printBtn.textContent = 'Print';
    const doctype = currentDoctype, id = existingRecord.id;
    printBtn.addEventListener('click', async () => {
      (await import('./trade-docs.js' + new URL(import.meta.url).search)).printTransactionDocument(doctype, id);
    });
    title.appendChild(printBtn);
  }
  const isPurchaseRequisition = currentDoctype === 'PurchaseRequisition';
  // Stage 76: the state dropdown, the GSTIN rule and the master code format
  // live with the other shared form widgets (view-pickers.js).
  await loadPickers();
  const masterSeries = !isEdit && isMaster ? await loadMasterCodeSeries(currentDoctype) : null;

  for (const f of state.activeDocFields) {
    if (f.fieldname === 'id') continue;
    if (currentDoctype === 'CycleCountLine' && !isEdit) {
      if (['system_qty', 'variance', 'variance_reason_code', 'recount_of', 'physical_inventory', 'cycle_class'].includes(f.fieldname)) continue;
      if (f.fieldname === 'status') {
        const status = document.createElement('input');
        status.type = 'hidden';
        status.name = 'status';
        status.value = 'Draft';
        body.appendChild(status);
        continue;
      }
    }
    // Stage 30.5.6: f.mirrored marks the derived half of a duplicate
    // mandatory pair (PurchaseOrder's vendor_id against vendor). The server
    // copies it across at the same choke point that numbers the document, so
    // asking for it here would be asking the user to type the same value into
    // a second identically-named required box. The flag is computed from the
    // registry that does the copying, not from a doctype list kept here.
    // f.server_set (49.5.6e): the server sets it on every save and ignores
    // what is sent - the PO's supply-type ticks.
    if (f.mirrored || f.server_set) continue;

    // f.auto_generated (Stage 30.6) is stamped on by the server for the
    // document-number fields it issues itself, so this form stops asking for
    // a value it would discard. It comes from the same registry that assigns
    // the number (engines/document_numbering.go), rather than a copy of the
    // doctype list kept here.
    const isCodeField = f.auto_generated || ((isMaster || isPurchaseRequisition) && f.fieldname.toLowerCase() === 'code' && !(masterSeries && masterSeries.typed));
    const existingVal = isEdit ? existingRecord[f.fieldname] : createDefaults[f.fieldname];

    const fg = document.createElement('div');
    fg.className = 'form-group';
    // Stage 50/AUD-08: every field this builder renders shared one sibling
    // <label> with no `for` and no matching control `id` - a screen reader
    // announced ten fields on the Vendor dialog alone as unnamed controls,
    // reachable only by guessing from surrounding visual layout. doctype+
    // fieldname is already the unique key this form's own submit handler
    // reads fields back by ([name="<fieldname>"]), so it is also a safe,
    // stable id here - one association point for every field type below,
    // rather than a per-branch fix that a new fieldtype could miss.
    const fieldId = `dyn-field-${currentDoctype}-${f.fieldname}`;
    fg.innerHTML = `<label class="form-label" for="${escapeHTMLText(fieldId)}"${f.help ? ` title="${escapeHTMLText(f.help)}"` : ''}>${escapeHTMLText(taxIdLabel(f.fieldname, getTranslatedLabel(f.label)))}${f.mandatory && !isCodeField ? '<span class="required">*</span>' : ''}</label>`;

    if (f.fieldtype === 'Data' && isStateFieldName(f.fieldname) && (window.FIELD_META?.regions || []).length) {
      // Stage 76.2: every state is chosen from the home country's list.
      fg.appendChild(buildStateSelect({ id: fieldId, name: f.fieldname, value: existingVal, required: f.mandatory }));
    } else if (f.fieldtype === 'Select') {
      const select = document.createElement('select');
      select.className = 'form-select';
      select.id = fieldId;
      select.name = f.fieldname;
      select.required = f.mandatory;
      select.innerHTML = '<option value="" disabled selected>— Select Option —</option>';
      // Approved/Rejected on an approval-gated doctype come only from the
      // approval flow (meta's approval_only) - offered only if already set.
      const opts = f.options.split(',').filter(o => !(f.approval_only || []).includes(o.trim()) || o.trim() === String(existingVal ?? ''));
      opts.forEach(o => {
        select.innerHTML += `<option value="${escapeHTMLText(o.trim())}">${escapeHTMLText(o.trim())}</option>`;
      });
      if (existingVal !== undefined && existingVal !== null) select.value = existingVal;
      // Masters with an Active status start Active; transaction forms with a
      // Draft option start Draft. Otherwise a required Status is left blank
      // and the browser silently blocks Save before the server sees it.
      else if (!isEdit) {
        const choices = opts.map(o => o.trim());
        const preset = defaultSelectValue(f, choices) ||
          (activeDoc?.document_type === 'Transaction' && f.fieldname.toLowerCase() === 'status' && choices.includes('Draft') ? 'Draft' : '');
        if (preset) select.value = preset;
      }
      fg.appendChild(select);
    } else if (f.fieldtype === 'Link') {
      const select = document.createElement('select');
      select.className = 'form-select';
      select.id = fieldId;
      select.name = f.fieldname;
      select.required = f.mandatory;
      select.dataset.linkDoctype = f.options;
      select.innerHTML = '<option value="" disabled selected>— Loading Lookups —</option>';
      fg.appendChild(select);

      // Stage 57.2: the last option creates a new record inline, fills this
      // select with it and leaves the form open - instead of the user having
      // to abandon the form to go and set the master up.
      const CREATE_OPTION = '__quick_create__';
      const appendCreateOption = () => {
        if (!canCreateDoctype(f.options) || select.querySelector(`option[value="${CREATE_OPTION}"]`)) return;
        const opt = document.createElement('option');
        opt.value = CREATE_OPTION;
        opt.textContent = `+ Create new ${getDoctypeLabel(f.options)}…`;
        select.appendChild(opt);
      };
      // A source-linked create or edit may name a valid record outside the
      // generic list endpoint's first page. Keep that reference selected;
      // the server still validates it when the document is saved.
      const selectKnownValue = () => {
        if (existingVal === undefined || existingVal === null || existingVal === '') return false;
        const value = String(existingVal);
        if (![...select.options].some(option => option.value === value)) {
          const option = document.createElement('option');
          option.value = value;
          option.textContent = value;
          select.appendChild(option);
        }
        select.value = value;
        return true;
      };
      let lastLinkValue = '';
      select.addEventListener('focus', () => { lastLinkValue = select.value === CREATE_OPTION ? '' : select.value; });
      select.addEventListener('change', async () => {
        if (select.value !== CREATE_OPTION) { lastLinkValue = select.value; return; }
        select.value = lastLinkValue;
        const doc = await openQuickCreate(f.options, '');
        if (!doc) return;
        const id = doc.id == null ? '' : String(doc.id);
        if (![...select.options].some(o => o.value === id)) {
          const opt = document.createElement('option');
          opt.value = id;
          opt.textContent = doc.name || doc.code || id;
          select.insertBefore(opt, select.querySelector(`option[value="${CREATE_OPTION}"]`));
        }
        select.value = id;
        lastLinkValue = id;
        fg.querySelector('.empty-state-hint')?.remove();
        select.dispatchEvent(new Event('change', { bubbles: true }));
      });

      // Stage 132.13 (q): a list longer than one page (the server's default 500) gets a
      // search over the whole list above it - the 501st customer / item / vendor could not
      // be picked. The select, its values and the create option stay as they are.
      const addLinkSearch = (total, shown) => {
        const label = getDoctypeLabel(f.options);
        const search = document.createElement('input');
        search.type = 'search';
        search.className = 'form-input';
        search.style.marginBottom = '6px';
        search.placeholder = `Search all ${total} ${label} (the list shows the first ${shown})`;
        search.setAttribute('aria-label', `Search ${label}`);
        fg.insertBefore(search, select);
        let timer = null, seq = 0;
        search.addEventListener('input', () => {
          clearTimeout(timer);
          timer = setTimeout(async () => {
            const mine = ++seq;
            const res = await apiFetch(`/api/v1/doc/${f.options}?q=${encodeURIComponent(search.value.trim())}&limit=50`);
            if (!res || !res.ok || mine !== seq) return;
            const rows = await res.json().catch(() => []);
            const keep = select.value;
            [...select.options].forEach(o => { if (o.value && o.value !== CREATE_OPTION && o.value !== keep) o.remove(); });
            const before = select.querySelector(`option[value="${CREATE_OPTION}"]`);
            (rows || []).forEach(item => {
              const id = item.id == null ? '' : String(item.id);
              if (!id || [...select.options].some(o => o.value === id)) return;
              const opt = document.createElement('option');
              opt.value = id;
              opt.textContent = item.name || item.label || item.title || item.code || id;
              select.insertBefore(opt, before);
            });
          }, 250);
        });
      };

      // 276.19: a record type whose module this client does not have is not
      // asked for - the server refuses it (SAAS-0191). A saved value still shows.
      if (state.activeDoctypes?.length && !state.activeDoctypes.some(d => d.name === f.options)) {
        select.innerHTML = `<option value="" selected>— ${escapeHTMLText(getDoctypeLabel(f.options))} not in use —</option>`;
        selectKnownValue();
      } else
      // Fetch target link options asynchronously
      apiFetch(`/api/v1/doc/${f.options}?count=true`).then(res => {
        if (!res || !res.ok) {
          select.innerHTML = '<option value="" disabled selected>— Failed to load options —</option>';
          return;
        }
        return res.json().then(data => {
          // Stage 136.3: the Link check refuses a Cancelled record, so it is
          // never offered (a saved value still shows via selectKnownValue).
          data = (data || []).filter(item => item.status !== 'Cancelled');
          // Stage 30.5.1: an empty target list used to render as a dropdown
          // containing only "— Select Reference —" with no indication that
          // anything was wrong, let alone what to do about it. This is the
          // single choke point for every Link field on every generic form,
          // so attaching the affordance here covers all of them at once
          // (10 of the 18 core master lists were empty at audit time).
          if (!data || data.length === 0) {
            select.innerHTML = `<option value="" disabled selected>— No ${escapeHTMLText(getDoctypeLabel(f.options))} records yet —</option>`;
            selectKnownValue();
            appendCreateOption();
            // With inline create on offer the select itself is the way out;
            // the navigate-away hint stays only for a user who cannot create.
            if (!canCreateDoctype(f.options)) fg.insertAdjacentHTML('beforeend', emptyPickerHint(f.options));
            return;
          }
          select.innerHTML = '<option value="" disabled selected>— Select Reference —</option>';
          data.forEach(item => {
            // Value must be item.id - that's what the backend's Link
            // existence check (engines.ValidateDocument) actually verifies
            // against. Using item.name here (pre-18.2 fix) stored the wrong
            // value for any target doctype whose `name` differs from its
            // `id`/`code` (Vendor, Customer, Location, Item all qualify),
            // silently breaking the Link constraint it was meant to enforce.
            const option = document.createElement('option');
            option.value = item.id == null ? '' : String(item.id);
            option.textContent = item.name || item.label || item.title || item.code || item.id || '';
            select.appendChild(option);
          });
          if (existingVal !== undefined && existingVal !== null) selectKnownValue();
          // Stage 57.2: a value carried across a setup detour, applied now the
          // options it names exist (restoreFormValues).
          else if (select.dataset.pendingValue && [...select.options].some(o => o.value === select.dataset.pendingValue)) select.value = select.dataset.pendingValue;
          appendCreateOption();
          const total = parseInt(res.headers.get('X-Total-Count') || '', 10);
          if (total > data.length) addLinkSearch(total, data.length);
        });
      });
    } else if (f.fieldtype === 'JSONTable' || f.fieldtype === 'JSONMap') {
      // Stage 30.5.3. The editor writes its serialised value into a hidden
      // input carrying the field's own name, so handleDynamicFormSubmit -
      // which reads `[name="<fieldname>"]`.value - needed no change at all,
      // and the stored representation is byte-identical to what a user used
      // to hand-type. Every Go consumer keeps reading exactly what it read.
      // Stage 33: the form is a multi-column grid now, and this editor is a
      // table - it takes the whole row rather than a 240px column.
      fg.classList.add('form-group-wide');
      renderJSONLineEditor(fg, f, existingVal);
    } else if (f.fieldtype === 'Check') {
      // A yes/no field is a tick box (it fell into the text branch below).
      const input = document.createElement('input');
      input.id = fieldId;
      input.type = 'checkbox';
      input.name = f.fieldname;
      input.checked = existingVal === true || existingVal === 'true' || existingVal === 1 || existingVal === '1';
      input.style.cssText = 'align-self: flex-start; width: 18px; height: 18px; margin: 10px 0 0;';
      fg.appendChild(input);
    } else if (f.fieldtype === 'Number') {
      const input = document.createElement('input');
      input.className = 'form-input';
      input.id = fieldId;
      input.type = 'number';
      input.name = f.fieldname;
      input.required = f.mandatory;
      if (currentDoctype === 'CycleCountLine' && f.fieldname === 'counted_qty') {
        input.min = '0';
        input.step = '1';
      }
      if (existingVal !== undefined && existingVal !== null) input.value = existingVal;
      fg.appendChild(input);
    } else if (f.fieldtype === 'Currency') {
      // BLD-035: 'Currency' fell into the plain-text else-branch below with no
      // numeric constraint at all - a mandatory money field accepted arbitrary
      // text. step=0.01 matches this codebase's money precision everywhere
      // else (paise-rounded via formatMoney's en-IN 2-decimal grouping);
      // handleDynamicFormSubmit parses this the same way as 'Number'.
      const input = document.createElement('input');
      input.className = 'form-input';
      input.id = fieldId;
      input.type = 'number';
      input.step = '0.01';
      input.name = f.fieldname;
      input.required = f.mandatory;
      if (existingVal !== undefined && existingVal !== null) input.value = existingVal;
      fg.appendChild(input);
    } else if (f.fieldtype === 'Date') {
      // BLD-035: 'Date' also fell into the plain-text else-branch - every one
      // of this doctype's Date fields (Attendance, Leave, Asset, ExpenseClaim,
      // RFQ target_date, ...) rendered as a bare text box with no date picker
      // at all, despite ~15 other hand-built screens elsewhere in this app
      // already using a native date input for the same kind of field. Matches
      // that existing convention rather than inventing a new one.
      const input = document.createElement('input');
      input.className = 'form-input';
      input.id = fieldId;
      input.type = 'date';
      input.name = f.fieldname;
      input.required = f.mandatory;
      if (existingVal !== undefined && existingVal !== null) input.value = existingVal;
      fg.appendChild(input);
    } else {
      const input = document.createElement('input');
      input.className = 'form-input';
      input.id = fieldId;
      input.type = 'text';
      input.name = f.fieldname;
      if (isCodeField) {
        // On edit the code already exists and must not be regenerated -
        // show it read-only same as the create-mode placeholder behavior,
        // just with the real value instead of "auto-generated" text.
        input.readOnly = true;
        input.required = false;
        if (isEdit) {
          input.value = existingVal ?? '';
        } else if (f.auto_generated || isPurchaseRequisition) {
          input.placeholder = 'Auto-generated from Prefix Configs on save';
          // Stage 55.3: whoever may set numbering reaches this type's series
          // from here - its preview shows the next number before any is used.
          // Stage 126.4: by the series' own key (LV for Leave); a derived code
          // (HSN) has no series, so no link.
          const seriesKey = f.number_series || (isPurchaseRequisition ? 'PR' : '');
          if (seriesKey && typeof MENU_PERMISSION_MAP !== 'undefined' && isMenuRuleVisible(MENU_PERMISSION_MAP['menu-prefix-configs'])) {
            const link = document.createElement('a');
            link.href = '#';
            link.className = 'empty-state-link';
            link.style.cssText = 'display:inline-block;font-size:12px;margin-top:4px;';
            link.textContent = 'Numbering for this record type';
            link.addEventListener('click', event => {
              event.preventDefault();
              try { sessionStorage.setItem('erp_prefix_for', seriesKey); } catch (_) { /* storage off: the screen still opens */ }
              closeDynamicModal();
              setActiveMenu('menu-prefix-configs');
              renderView('prefix-configs');
            });
            queueMicrotask(() => fg.appendChild(link));
          }
        } else if (masterSeries && masterSeries.configured && masterSeries.next) {
          input.placeholder = `${masterSeries.next} (given on save)`;
        } else {
          input.placeholder = 'Auto-generated upon save';
        }
      } else if (isDerivedCompanionField(f.fieldname) || isStateCodeFieldName(f.fieldname)) {
        // Stage 41: a derived companion ("phone_country") is written by the
        // server from another field's value - the phone engine resolves it
        // from the number itself. Showing it as an empty box invites a user to
        // type something that will be overwritten on the very next save, so it
        // is presented the same way an auto-generated code is: visible,
        // read-only, and labelled with where its value comes from.
        input.readOnly = true;
        input.required = false;
        input.value = existingVal ?? '';
        if (!input.value) input.placeholder = 'Set automatically on save';
      } else {
        input.required = f.mandatory;
        if (existingVal !== undefined && existingVal !== null) input.value = existingVal;
        // A Data field that names a master (meta's pick_from - a PO's
        // location, 350.1: any item, vendor, bin... box) is picked, not typed.
        if (f.pick_from) {
          input.autocomplete = 'off';
          attachLinkTypeahead(input, f.pick_from);
        } else if (f.suggest_from) {
          attachFieldSuggestList(input, f.suggest_from); // 350.2: a report, user or account (view-pickers.js)
        }
      }
      // Stage 36.7.4: a "Generate" button beside Item.barcode - the one
      // field this ERP mints a check-digit-correct EAN-13 for on request.
      // Scoped to this exact field rather than every text input, since no
      // other field has a generator behind it.
      if (currentDoctype === 'Item' && f.fieldname === 'barcode' && !isCodeField) {
        // Stage 57.7: optional - issued by the barcode policy when left blank.
        if (!input.value) input.placeholder = 'Optional - leave blank to have one issued';
        const row = document.createElement('div');
        row.style.display = 'flex';
        row.style.gap = '8px';
        input.style.flex = '1';
        const genBtn = document.createElement('button');
        genBtn.type = 'button';
        genBtn.className = 'btn btn-outline';
        genBtn.textContent = 'Generate';
        genBtn.title = "Generate a barcode at the category's or product type's length";
        genBtn.addEventListener('click', async () => {
          genBtn.disabled = true;
          // 368.1/368.2: the category's barcode length, else the product type's, else the client's.
          const form = input.closest('form, #dynamic-modal-body');
          const category = form?.querySelector('[name="category"]')?.value || '';
          const product_type = form?.querySelector('[name="product_type"]')?.value || '';
          const res = await apiFetch('/api/v1/pim/barcode/generate', { method: 'POST', body: JSON.stringify({ category, product_type }) });
          genBtn.disabled = false;
          if (!res) return;
          if (!res.ok) { await showApiError(res, 'Failed to generate a barcode.'); return; }
          const result = await res.json();
          input.value = result.barcode;
        });
        row.appendChild(input);
        row.appendChild(genBtn);
        fg.appendChild(row);
      } else {
        fg.appendChild(input);
      }
    }
    body.appendChild(fg);
  }

  // Stage 76.5: the first record of a master type asks how its codes look.
  if (masterSeries && !masterSeries.typed && !masterSeries.configured) {
    body.insertBefore(masterCodeSetupRow(masterSeries, getDoctypeLabel(currentDoctype), body.querySelector('[name="code"]')), body.firstChild);
  }

  // The requirement catalogue is deliberately a soft suggestion rather than
  // a restrictive Link field: new wording is valid, and the server learns it
  // into PurchaseRequisitionDescription on save. Department is an existing
  // Core master and uses the same picker, returning its code for the stored
  // requisition value.
  if (isPurchaseRequisition) {
    const descriptionInput = body.querySelector('[name="description"]');
    const departmentInput = body.querySelector('[name="department"]');
    if (descriptionInput) {
      attachLinkTypeahead(descriptionInput, 'PurchaseRequisitionDescription', {
        valueFields: ['description'],
        labelFn: doc => doc.description || doc.code || doc.id,
        // Not something a user "sets up": the server learns each new wording
        // into this catalogue on save, so a hint telling them to go create one
        // would be advising them to do by hand what already happens by itself.
        noSetupHint: true
      });
    }
    if (departmentInput && !departmentInput.dataset.linkDoctype) attachLinkTypeahead(departmentInput, 'Department'); // 350.1 may have picked it
  }

  // Stage 57.3: "HSN Code* - ask to create the master in New Item". The HSN
  // box becomes a picker over the HSN catalogue with inline create, and a
  // chosen code's default GST rate fills an empty rate field.
  // Stage 66: smart suggestions on every record that carries an HSN box
  // (Item, Item Name, a design), not only Item.
  const hsnBox = body.querySelector('input[name="hsn_code"]');
  if (hsnBox) attachHSNPicker(hsnBox, body.querySelector('[name="gst_rate"]'));

  // Stage 55.7: a Bin's zone must be an existing Zone's code, which is
  // auto-numbered - so it is picked (showing the zone's name), and a zone
  // that does not exist yet is created right here from the picker.
  if (currentDoctype === 'Bin') {
    const zoneInput = body.querySelector('[name="zone"]');
    if (zoneInput && zoneInput.tagName === 'INPUT') attachLinkTypeahead(zoneInput, 'Zone', { showAllOnFocus: true });
  }

  // 57.26(g): department and location are already picked (pick_from, 93.9).
  // Reports-to is picked from the employees (name shown, id stored) and the
  // designation from the positions' titles. Both stay text, so an employee
  // saved earlier with a typed value still saves unchanged.
  if (currentDoctype === 'Employee') {
    const managerInput = body.querySelector('input[name="reporting_manager"]');
    if (managerInput) { managerInput.autocomplete = 'off'; attachLinkTypeahead(managerInput, 'Employee'); }
    const designationInput = body.querySelector('input[name="designation"]');
    if (designationInput) {
      designationInput.autocomplete = 'off';
      attachLinkTypeahead(designationInput, 'Position', {
        valueFields: ['title'], labelFn: doc => doc.title || doc.code || '',
        filters: { q_fields: 'title,code' }, showAllOnFocus: true, noSetupHint: true,
      });
    }
  }

  // Stage 57.10: an Offer's Scope Value follows its Scope.
  if (currentDoctype === 'Offer') { wireOfferScopeValue(body); wireOfferTypeFields(body); }
  // 389.3: a list of stores is chosen in the shared store picker (all, by
  // region, by state, or ticked); the box still saves the codes.
  if (STORE_LIST_DOCTYPES.has(currentDoctype)) {
    const storesEl = body.querySelector('input[name="stores"]');
    if (storesEl) loadViewModule('/view-store.js?v=1').then(m => m.attachStorePicker(storesEl)).catch(() => {});
  }
  // Stage 93.6: a location's cost center is suggested ("New: <name>"), never blank.
  if (currentDoctype === 'Location') { wireLocationCostCenter(body); wireLocationRegion(body); }
  // Stage 108: a new location's boxes filled in (Short Code, Facility Code, Type-led Level / Sellable, HO parent).
  if (currentDoctype === 'Location' && !isEdit) wireNewLocationDefaults(body);
  // Stage 123.3: an admin types the store's own code here.
  if (currentDoctype === 'Location' && isEdit) wireLocationCodeEdit(body, existingRecord);
  // Stage 130.9 (72.D e): a change may say why - kept in the audit trail.
  if (isEdit && !body.querySelector('#doc-edit-reason')) {
    const reasonBox = document.createElement('div');
    reasonBox.className = 'form-group';
    reasonBox.innerHTML = '<label class="form-label" for="doc-edit-reason">Reason for the change (optional)</label><input type="text" class="form-input" id="doc-edit-reason" maxlength="300" autocomplete="off" placeholder="Kept in the audit trail with your name">';
    body.appendChild(reasonBox);
  }

  // Stage 80: variant options as option + value rows, then the fields in
  // named sections (both no-ops on a form without them).
  await attachVariantOptionsEditor(body.querySelector('input[name="variant_option_values"]'));
  const parentCode = body.querySelector('input[name="parent_product_code"]');
  if (parentCode && !isEdit) parentCode.placeholder = 'Same as the design if left blank';
  groupFormSections(body, currentDoctype, isEdit ? existingRecord : createDefaults);
  if (currentDoctype === 'ProductAttributeDef' || currentDoctype === 'ItemAttribute') wireAttributeDefForm(body); // Stage 81 / 86.3
  // Stage 89: the Item form asked the org's way (kind of item, item name,
  // defaults, attribute dropdowns); attributes per Product Type / Category.
  if (['Item', 'ProductType', 'Category', 'ItemType', 'ItemName'].includes(currentDoctype)) {
    const itemForm = await loadViewModule('/view-item-form.js');
    if (currentDoctype === 'Item') await itemForm.wireItemForm(body, { isEdit, record: isEdit ? existingRecord : createDefaults });
    else if (currentDoctype === 'ItemName') await itemForm.wireItemNameForm(body); // 201.2
    else if (currentDoctype === 'ItemType') await itemForm.wireItemTypeForm(body, isEdit ? existingRecord : null);
    else await itemForm.wireAttributeMapForm(body, currentDoctype, isEdit ? existingRecord : null);
  }
  // Stage 95: a design's and a combination's images, on its edit form.
  if (isEdit && (currentDoctype === 'Item' || currentDoctype === 'ProductFamily')) {
    loadViewModule('/view-images.js').then(m => m.attachRecordImages(body, currentDoctype, existingRecord)).catch(() => {});
  }

  if (currentDoctype === 'Vendor') markVendorURPInput(body.querySelector('input[name="gstin"]'), isEdit ? existingRecord : null); // 410.5

  // Stage 148.12 / 148.13: an item's rate history and a vendor's scorecard.
  const isItemDoc = currentDoctype === 'Item';
  if (isEdit && (currentDoctype === 'Item' || currentDoctype === 'Vendor')) {
    loadViewModule('/view-purchase-trust.js').then(m => (isItemDoc ? m.attachRateHistory : m.attachScorecard)(body, existingRecord)).catch(() => {});
  }

  // Stage 33: only the long forms get the wide, multi-column dialog. Item
  // renders ~20 fields and was taller than any screen in one column; a
  // 3-field master in the same 920px box would just be empty space. The
  // column count itself is the stylesheet's job (an intrinsic grid), so
  // this is the one thing that genuinely needs the field count.
  const container = modal.querySelector('.modal-container');
  if (container) {
    container.classList.toggle('modal-container-wide', body.querySelectorAll('.form-group').length > 4);
  }

  // Stage 41: this form is built into the modal, not into #view-root, so
  // renderView's sweep never sees it. One call here covers every generic
  // record form in the product - which is where most phone fields actually
  // live (Customer, Vendor, Employee, Location).
  applyPhoneRulesIn(body);

  modal.inert = false;
  modal.classList.add('open');
  const firstInput = body.querySelector('input:not([type="hidden"]):not([readonly]):not([disabled]), select:not([disabled]), textarea:not([disabled])');
  (firstInput || modal.querySelector('.modal-close'))?.focus();
};

// Stage 57.10 (user decision 2026-10-07): offers target a single Item, a
// Category, a PIM Product Group or a list of SKUs. scope_value used to be one
// bare text box whatever the scope, so the user had to know and type exact
// codes ("its preety bad"). The box is rebuilt for the chosen scope - a fresh
// element each time, so no picker's listeners outlive the scope they were for
// - and keeps its name/id, so the form's own save reads it unchanged.
let offerCategoryList = null;

// 389.3: the forms whose Stores box is a comma list of store codes, blank for
// every store.
const STORE_LIST_DOCTYPES = new Set(['Offer', 'LoyaltyScheme', 'MarkdownPlan', 'POSTender']);

// 388.1 (user, 2026-12-01: "I need all product, group of desgin or
// combination"): the Applies To menu names what each choice means. The saved
// values stay the same, so stored offers, the Item lists import and the engine
// read them unchanged.
const OFFER_SCOPE_LABELS = {
  'Bill': 'All products (whole bill)',
  'Item': 'One item',
  'Category': 'Category',
  'Product Group': 'Product group',
  'SKU List': 'Combination list',
  'Design List': 'Design list',
};

// attachOfferListSearch (388.2): a search under an offer's code-list box. It
// finds items the way the till does (name, Design No, Combination ID or
// barcode) and a pick adds a code to the list, so nobody has to know codes by
// heart. mode 'design' adds the item's design; 'combo' adds the Combination ID
// to the last line (one combo list per line); anything else adds the
// Combination ID on a line of its own. Returns the search box.
function attachOfferListSearch(listEl, mode) {
  const search = document.createElement('input');
  search.type = 'text';
  search.className = 'form-input';
  search.autocomplete = 'off';
  search.placeholder = mode === 'design' ? 'Search a design to add' : 'Search an item to add';
  search.setAttribute('aria-label', search.placeholder);
  search.style.marginTop = '4px';
  listEl.insertAdjacentElement('afterend', search);
  attachLinkTypeahead(search, 'Item', {
    noSetupHint: true,
    onPick: doc => {
      const code = String((mode === 'design' ? (doc.parent_product_code || doc.family) : (doc.code || doc.id)) || '').trim();
      search.value = '';
      if (!code) return;
      const lines = listEl.value.split(/\r?\n/);
      const scopeText = mode === 'combo' ? lines[lines.length - 1] : listEl.value;
      const have = scopeText.split(/[\n,|]+/).map(s => s.trim().toLowerCase()).filter(Boolean);
      if (have.includes(code.toLowerCase())) return;
      if (mode === 'combo') {
        const last = lines[lines.length - 1].replace(/[\s,]+$/, '');
        lines[lines.length - 1] = last ? `${last}, ${code}` : code;
        listEl.value = lines.join('\n');
      } else {
        const kept = listEl.value.replace(/[\s,]+$/, '');
        listEl.value = kept ? `${kept}\n${code}` : code;
      }
      listEl.dispatchEvent(new Event('input', { bubbles: true }));
      listEl.dispatchEvent(new Event('change', { bubbles: true }));
    },
  });
  return search;
}

function wireOfferScopeValue(body) {
  const scopeEl = body.querySelector('[name="scope"]');
  let valueEl = body.querySelector('[name="scope_value"]');
  if (!scopeEl || !valueEl) return;
  for (const o of scopeEl.options || []) {
    if (OFFER_SCOPE_LABELS[o.value]) o.textContent = OFFER_SCOPE_LABELS[o.value];
  }
  const hint = document.createElement('div');
  hint.style.cssText = 'font-size: 12px; color: var(--text-muted); margin-top: 4px;';
  valueEl.insertAdjacentElement('afterend', hint);
  let adder = null;

  const rebuild = async (keepValue) => {
    const scope = scopeEl.value;
    if (adder) { adder.remove(); adder = null; }
    const isList = scope === 'SKU List' || scope === 'Design List';
    const fresh = document.createElement(isList ? 'textarea' : 'input');
    if (!isList) fresh.type = 'text';
    fresh.className = 'form-input';
    fresh.id = valueEl.id;
    fresh.name = valueEl.name;
    fresh.autocomplete = 'off';
    if (isList) fresh.rows = 3;
    fresh.value = keepValue ? valueEl.value : '';
    valueEl.replaceWith(fresh);
    valueEl = fresh;
    hint.textContent = '';

    if (scope === 'Item') {
      fresh.placeholder = 'Search the item';
      attachLinkTypeahead(fresh, 'Item');
    } else if (scope === 'Product Group') {
      fresh.placeholder = 'Choose a PIM product group';
      // 296.1 (ask 296): a group's products are set on its own form, which the
      // inline quick-create cannot show (it made a group with no products), so
      // the box gets no "Add" hint. The line below links that form in a new
      // tab instead - always visible, and the half-filled offer stays. The box
      // fetches on every click, so the new group is there on return.
      attachLinkTypeahead(fresh, 'PIMProductGroup', { showAllOnFocus: true, noSetupHint: true });
      hint.textContent = 'Every product in the group gets the offer - a dynamic group follows its rules as products change.';
      if (canCreateDoctype('PIMProductGroup')) {
        hint.insertAdjacentHTML('beforeend', ` <a href="${deepLinkForDoctype('PIMProductGroup')}" target="_blank" rel="noopener" class="empty-state-link" title="Opens in a new tab">New product group` +
          `<svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" aria-hidden="true">` +
          `<path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"></path><polyline points="15 3 21 3 21 9"></polyline><line x1="10" y1="14" x2="21" y2="3"></line></svg></a>`);
        // Set here, not as a style="" in the markup: the CSP (style-src 'self') blocks those.
        Object.assign(hint.querySelector('a svg').style, { marginLeft: '3px', verticalAlign: '-1px' });
      }
    } else if (scope === 'SKU List') {
      fresh.placeholder = 'Combination IDs, commas or one per line';
      hint.textContent = 'Only these combinations get the offer. Many at once: Bulk Import › Item lists.';
      adder = attachOfferListSearch(fresh, 'code');
    } else if (scope === 'Design List') {
      fresh.placeholder = 'Design IDs or numbers, commas or one per line';
      hint.textContent = 'Every combination of these designs. Many at once: Bulk Import › Item lists.';
      adder = attachOfferListSearch(fresh, 'design');
    } else if (scope === 'Category') {
      fresh.placeholder = 'Category, as set on the items';
      // The categories already in use, offered as suggestions. Item.category
      // is free text, so there is no master to pick from; reading the items
      // once per session is enough to stop typos.
      if (!offerCategoryList) {
        offerCategoryList = [];
        const res = await apiFetch('/api/v1/doc/Item?limit=1000');
        if (res && res.ok) {
          const seen = new Set();
          for (const it of await res.json()) {
            const c = String(it.category || '').trim();
            if (c && !seen.has(c.toLowerCase())) { seen.add(c.toLowerCase()); offerCategoryList.push(c); }
          }
          offerCategoryList.sort((a, b) => a.localeCompare(b));
        }
      }
      if (valueEl === fresh) attachSuggestList(fresh, offerCategoryList); // 294.1
    } else {
      fresh.readOnly = true;
      fresh.placeholder = 'Not used - the offer applies to the whole bill';
    }
  };
  rebuild(true);
  scopeEl.addEventListener('change', () => rebuild(false));
}

// 215.9 (user, 2026-11-15: "All std offer should be build and admin can
// choose the type of offer"): the Offer form shows only the boxes the chosen
// type reads. A hidden box keeps its value - the engine reads only its own
// type's fields, and the check (POSOFF-0882) judges only those - so switching
// type and back loses nothing.
const OFFER_TYPE_FIELDS = {
  'Percentage Off': ['discount_pct'],
  'Flat Off': ['discount_amount'],
  'Buy X Get Y': ['buy_qty', 'get_qty', 'get_discount_pct'],
  'Buy A Get B': ['buy_qty', 'get_qty', 'get_list', 'get_discount_pct'],
  'Bundle Price': ['bundle_qty', 'bundle_price'],
  'Spend Slabs': ['slabs'],
  'Quantity Slabs': ['slabs'],
  'Fixed Price': ['offer_price'],
  'Combo': ['combo_lists', 'offer_price'],
  'Gift With Purchase': ['gift_item', 'gift_qty', 'buy_qty'],
  'Bonus Points': ['bonus_basis', 'bonus_points', 'bonus_spend_step'],
};
const OFFER_NO_CAP = new Set(['Gift With Purchase', 'Bonus Points']);

function wireOfferTypeFields(body) {
  const typeEl = body.querySelector('[name="offer_type"]');
  if (!typeEl) return;
  const groupOf = name => body.querySelector(`[name="${name}"]`)?.closest('.form-group');
  const asTextarea = (name, placeholder) => {
    const el = body.querySelector(`input[name="${name}"]`);
    if (!el) return body.querySelector(`[name="${name}"]`);
    const ta = document.createElement('textarea');
    ta.className = 'form-input';
    ta.id = el.id;
    ta.name = el.name;
    ta.rows = 3;
    ta.value = el.value;
    ta.placeholder = placeholder;
    el.replaceWith(ta);
    return ta;
  };
  // 388.2: each list box gets a search under it; a pick adds the code.
  const getList = asTextarea('get_list', 'Combination IDs or design numbers');
  const excludeList = asTextarea('exclude_list', 'Combination IDs or design numbers');
  const comboLists = asTextarea('combo_lists', 'One list per line');
  if (getList) attachOfferListSearch(getList, 'code');
  if (excludeList) attachOfferListSearch(excludeList, 'code');
  if (comboLists) attachOfferListSearch(comboLists, 'combo');
  const slabs = asTextarea('slabs', '2000=200; 5000=10%');
  const days = body.querySelector('[name="days"]');
  if (days) days.placeholder = 'Mon-Fri, Weekend';
  // A time box, when the stored value reads as one ("9" -> 09:00). 24:00
  // clears: no end time means the same thing. Anything else stays as typed.
  for (const name of ['hour_from', 'hour_to']) {
    const el = body.querySelector(`input[name="${name}"]`);
    if (!el) continue;
    const m = el.value.trim().match(/^(\d{1,2})(?::(\d{2}))?$/);
    if (el.value.trim() && !m) continue;
    const hh = m ? Number(m[1]) : 0;
    const value = m && hh < 24 && Number(m[2] || 0) < 60 ? `${String(hh).padStart(2, '0')}:${m[2] || '00'}` : '';
    el.type = 'time';
    el.value = value;
  }

  const all = [...new Set(Object.values(OFFER_TYPE_FIELDS).flat())];
  const paint = () => {
    const type = typeEl.value;
    const shown = new Set(OFFER_TYPE_FIELDS[type] || []);
    for (const name of all) {
      const g = groupOf(name);
      if (g) g.hidden = !shown.has(name);
    }
    const cap = groupOf('max_discount_amount');
    if (cap) cap.hidden = OFFER_NO_CAP.has(type);
    // A combo is priced on its own lists; Applies To is not read.
    const scope = body.querySelector('[name="scope"]');
    if (scope) {
      if (type === 'Combo' && !scope.value) scope.value = 'Bill';
      const g = scope.closest('.form-group');
      if (g) g.hidden = type === 'Combo';
      const sv = groupOf('scope_value');
      if (sv && sv !== g) sv.hidden = type === 'Combo';
    }
    if (slabs) slabs.placeholder = type === 'Quantity Slabs' ? '3=5%; 5=15%' : '2000=200; 5000=10%';
  };
  paint();
  typeEl.addEventListener('change', paint);
}

// 21.9 QA-follow-up: the generic record-list screens (Vendors,
// Bin Master, everything under Master Definition, etc.) had a Delete
// action but no way to correct a mistake short of delete-and-recreate -
// a real gap user-guide.md's own §8 claimed didn't exist. Reuses the
// exact same modal/fields/submit path as create, just pre-filled and
// posted to the /{id} update route the generic doc engine already serves.
window.editDocRecord = async function(id) {
  // BLD-035: see deleteDocRecord's own note just above - same unencoded-slash
  // 404, this time on loading the record to edit rather than deleting it.
  const res = await apiFetch(`/api/v1/doc/${currentDoctype}/${encodeURIComponent(id)}`);
  if (!res) return;
  if (!res.ok) {
    await showApiError(res, 'Failed to load record for editing.');
    return;
  }
  const record = await res.json();
  editingDocID = id;
  editingDocVersion = typeof record.version === 'number' ? record.version : null;
  await openDynamicModal(record);
};

window.closeDynamicModal = function() {
  const modal = document.getElementById('dynamic-modal');
  if (modal) {
    modal.classList.remove('open');
    modal.inert = true;
    document.getElementById('dynamic-modal-form').reset();
  }
  editingDocID = null;
  editingDocVersion = null;
  restoreFocusAfterModalClose();
};

window.handleDynamicFormSubmit = async function(e) {
  e.preventDefault();
  const form = document.getElementById('dynamic-modal-form');
  // BLD-036: guards the whole save (including the server round trip below)
  // against a double-click/repeat-Enter creating two documents - see
  // guardAgainstDoubleSubmit's own comment.
  const submitBtn = form.querySelector('.modal-footer button[type="submit"]');
  await guardAgainstDoubleSubmit(submitBtn, 'Saving...', () => handleDynamicFormSubmitInner(form));
};

async function handleDynamicFormSubmitInner(form) {
  // Ask 207: a record type a waiting heal covers saves only once it has run.
  const heal = window.dataHealer ? await window.dataHealer.allowSave(currentDoctype) : true;
  if (!heal) return;
  if (heal === 'ran' && editingDocID) {
    // The heal may have just written this record; save on top of that.
    const fresh = await apiFetch(`/api/v1/doc/${currentDoctype}/${encodeURIComponent(editingDocID)}`);
    if (fresh && fresh.ok) {
      const rec = await fresh.json();
      if (typeof rec.version === 'number') editingDocVersion = rec.version;
    }
  }
  const payload = {};

  const activeDoc = state.activeDoctypes.find(d => d.name === currentDoctype);
  const isMaster = activeDoc && activeDoc.document_type === 'Master';
  const isPurchaseRequisition = currentDoctype === 'PurchaseRequisition';
  // Stage 51.5: an Item linked to a parent design (family) gets its
  // Combination ID/SKU generated server-side from that design plus its
  // variant attributes (engines.PrepareItemVariantCode) - the client must
  // not pre-fill code via the admin-only /api/v1/sequence endpoint below in
  // that case, or the server would never see an empty code to generate one
  // for. A standalone Item (no family selected) is unaffected and keeps its
  // ordinary sequence-numbered code.
  const itemFamilyValue = currentDoctype === 'Item' ? (form.querySelector('[name="family"]')?.value || '').trim() : '';
  let codeFieldname = null;

  state.activeDocFields.forEach(f => {
    if (f.fieldname === 'id') return;
    // Mirrored fields (30.5.6) have no input on the form - the server fills
    // them from their primary. Sending an empty string would overwrite the
    // copy it just made. Nor server-set ones (49.5.6e).
    if (f.mirrored || f.server_set) return;
    // Stage 30.6: f.auto_generated joins PurchaseRequisition as a field the
    // server numbers during the save itself, so it must not be routed to the
    // admin-only /api/v1/sequence endpoint below (a Store Manager creating a
    // PO would get a 403 from it) and must not be sent at all - a supplied id
    // is treated as an upsert, which would turn a create into an overwrite.
    const isServerNumbered = f.auto_generated || (isPurchaseRequisition && f.fieldname.toLowerCase() === 'code') ||
      (currentDoctype === 'Item' && f.fieldname.toLowerCase() === 'code' && itemFamilyValue !== '');
    const isCodeField = isServerNumbered || (isMaster && f.fieldname.toLowerCase() === 'code');
    const input = form.querySelector(`[name="${f.fieldname}"]`);
    if (input) {
      if (isCodeField && !input.value) {
        // Master records retain the existing admin sequence endpoint behavior.
        if (!isServerNumbered) codeFieldname = f.fieldname;
      } else {
        if (f.fieldtype === 'Number' || f.fieldtype === 'Currency') {
          payload[f.fieldname] = parseFloat(input.value);
        } else if (f.fieldtype === 'Check') {
          payload[f.fieldname] = input.checked;
        } else {
          payload[f.fieldname] = input.value;
        }
      }
    }
  });

  // Stage 76.5: a master's code is numbered on the server (V00001) - the form
  // no longer asks the admin-only /api/v1/sequence for it, which refused a
  // Store Manager. The first record of its type carries the chosen format.
  if (codeFieldname && window.readMasterCodeFormat) {
    const codeFormat = readMasterCodeFormat(form);
    if (codeFormat) payload._code_format = codeFormat;
  }

  const isEdit = !!editingDocID;
  // Stage 123.3: a typed store code renames the store first; the save follows under it.
  if (isEdit && currentDoctype === 'Location' && typeof changeLocationCodeBeforeSave === 'function') {
    const id = await changeLocationCodeBeforeSave(form, editingDocID);
    if (id === null) return;
    editingDocID = id;
  }
  if (isEdit && editingDocVersion !== null) {
    payload.expected_version = editingDocVersion;
  }
  const editReasonEl = document.getElementById('doc-edit-reason');
  if (isEdit && editReasonEl && editReasonEl.value.trim()) payload.edit_reason = editReasonEl.value.trim();
  // BLD-035: see deleteDocRecord's own note above - same unencoded-slash
  // 404, this time on the save itself. This is the one of the three that
  // was actually live and reachable (edit-load/delete's own copies of this
  // bug were found alongside it, same root cause).
  const endpoint = isEdit ? `/api/v1/doc/${currentDoctype}/${encodeURIComponent(editingDocID)}` : `/api/v1/doc/${currentDoctype}`;
  // 496.6: a value far from its own history asks first (the documents that have a check).
  if (['PurchaseOrder', 'GRN', 'TransferOrder', 'SalesInvoice', 'VendorInvoice', 'ExpenseClaim', 'JournalVoucher'].includes(currentDoctype)) {
    const { confirmUnusual } = await import('./unusual-check.js' + new URL(import.meta.url).search);
    if (!await confirmUnusual(currentDoctype, payload, isEdit ? editingDocID : '')) return;
  }
  let res = await apiFetch(endpoint, {
    method: 'POST',
    body: JSON.stringify(payload)
  });
  // Stage 73.2.8: a change to an issued sale needs a reason, which is kept in
  // its edit history - ask for it and save again rather than dead-ending.
  if (res && !res.ok && isEdit) {
    const err = await res.clone().json().catch(() => ({}));
    if (err.code === 'SALESP-0616') {
      const reason = await showCustomPrompt(err.error || 'Why is this being changed?', '', 'Reason for the change');
      if (!reason || !reason.trim()) return;
      payload.edit_reason = reason.trim();
      res = await apiFetch(endpoint, { method: 'POST', body: JSON.stringify(payload) });
    }
  }

  if (res && res.ok) {
    // BLD-035: the generic doc engine now reports the document's real
    // resulting status here (previously always the literal "saved") - surface
    // it instead of closing silently, so an edit that reset an Approved
    // record back to Pending Approval isn't invisible to the person who just
    // made it. 'warning' for a not-yet-final outcome, 'success' otherwise.
    const savedData = await res.json().catch(() => null);
    const resultStatus = savedData && savedData.status;
    showToast(describeDocumentStatusOutcome(getDoctypeLabel(currentDoctype), resultStatus), {
      variant: resultStatus === 'Pending Approval' ? 'warning' : 'success'
    });
    // Stage 148.10: a listed vendor field waits for approval; the old value stays.
    if (savedData && savedData.held_fields) {
      showToast(`Waiting for approval: ${savedData.held_fields.replace(/_/g, ' ')}`, { variant: 'warning' });
    }
    closeDynamicModal();
    // Stage 41: the record that was just created may be the first of its
    // record type, which means every "No Vendors have been set up yet" hint
    // in the app is now wrong. Refreshed before the re-render so the screen
    // the user lands on is already correct. Awaited rather than fired off,
    // because the render below reads the result.
    await refreshSetupStatus();
    // 2026-09-22: a create reached via the "create the missing master"
    // shortcut (openSetupDoctype, e.g. GRN's Item picker) returns straight
    // to the screen the shortcut was launched from, instead of always
    // landing on the new master's own list - see quickCreateReturn's
    // declaration. Scoped to create (not edit) - editing an unrelated
    // existing record from a shortcut-opened list is just browsing, not
    // the flow the shortcut exists for.
    // Stage 65.8: an edit the shortcut itself opened (the PO's Edit store,
    // quickCreateReturn.editId) is that flow, and returns the same way.
    const returnTo = ((!isEdit || quickCreateReturn?.editId) && quickCreateReturn && quickCreateReturn.forDoctype === currentDoctype) ? quickCreateReturn : null;
    // Stage 57.2: the shared return restores the origin list, reopens the
    // form that was open there with what had been typed, and fills in the
    // record just created - and unwinds the detour's history entry.
    if (returnTo) returnFromQuickCreate(savedData && savedData.id);
    else { quickCreateReturn = null; renderView('doctype-table'); }
    // Stage 50/AUD-09 follow-up: closeDynamicModal() just above correctly
    // restored focus to the "+ New"/row "Edit" button that opened this modal
    // (captureFocusForModalReturn/restoreFocusAfterModalClose) - but
    // renderView('doctype-table') then rebuilds the whole list, which
    // REMOVES that exact button from the document and replaces it with a
    // fresh one. Removing the currently-focused element resets focus to
    // <body> (browser default, not this app's choice), so a keyboard or
    // screen-reader user's next Tab/interaction silently landed at the very
    // top of the document instead of anywhere near the record they just
    // saved - found live-verifying AUD-09 with Playwright (activeElement was
    // BODY after every successful save, never the button or #view-root).
    // Land on the same #view-root fallback restoreFocusAfterModalClose()
    // already uses when its own target is gone, since the just-rebuilt
    // button is exactly that case one render tick later.
    document.getElementById('view-root')?.focus();
  } else if (res) {
    await showApiError(res, isEdit ? 'Failed to save changes - someone else may have edited this record, refresh and try again.' : 'Failed to save record.');
  }
}

// Render Database Schema Design UI (internal name still DocType Builder -
// see docs/micro_checklist.md Stage 2.1 for the historical build record)
async function renderDocTypeBuilderView(container) {
  const header = document.createElement('div');
  header.className = 'page-header';
  header.innerHTML = `
    <div class="page-title-section">
      <h1 class="page-title">Database Schema Design</h1>
    </div>
    <button class="btn btn-primary" ${actionAttrs('openNewDoctypeModal')}>
      <span>Register New Record Type</span>
    </button>
  `;
  container.appendChild(header);

  const panel = document.createElement('div');
  panel.className = 'table-panel';
  panel.style.display = 'grid';
  panel.style.gridTemplateColumns = '250px 1fr';
  panel.style.gap = '24px';
  panel.style.padding = '24px';

  // Module-only list, each module's own record types revealed in a hover
  // flyout - reuses the sidebar's own .has-flyout/.menu-flyout mechanism
  // (setupModuleFlyouts()/openFlyout()/closeSubmenus()) rather than a
  // second one, per explicit user request to feel identical to the sidebar
  // ("I will hover and select"). Every doctype already carries a `module`
  // (set via openNewDoctypeModal's "Module Group" prompt below).
  const doctypesByModule = {};
  state.activeDoctypes.forEach(d => {
    const mod = d.module || 'Other';
    (doctypesByModule[mod] = doctypesByModule[mod] || []).push(d);
  });

  let listHTML = `<ul class="doctype-module-list s-516614">`;
  Object.keys(doctypesByModule).sort().forEach(mod => {
    listHTML += `
      <li class="menu-item-container has-flyout">
        <a class="menu-item menu-item-group" href="#">
          <span>${escapeHTMLText(mod)}</span>
          <svg class="menu-item-arrow flyout-arrow" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <polyline points="9 6 15 12 9 18"></polyline>
          </svg>
        </a>
        <ul class="menu-flyout">
          ${doctypesByModule[mod].map(d => `<li><a class="menu-item" ${actionAttrs('loadDoctypeConfig', [d.name])}><span>${d.name} (${d.document_type})</span></a></li>`).join('')}
        </ul>
      </li>
    `;
  });
  listHTML += `</ul><div id="doctype-fields-config">Select a record type.</div>`;
  panel.innerHTML = listHTML;
  container.appendChild(panel);
  setupModuleFlyouts();
}

window.openNewDoctypeModal = async function() {
  const name = await showCustomPrompt('Enter Record Type Name:');
  if (!name) return;
  const module = await showCustomPrompt('Enter Module Group (e.g. Master Data, Procurement):');
  if (!module) return;
  const docType = await showCustomPrompt('Document Type (Master/Transaction):');
  if (!docType) return;

  const res = await apiFetch('/api/v1/meta/doctypes', {
    method: 'POST',
    body: JSON.stringify({ name, module, document_type: docType })
  });
  if (!res) return;
  if (res.ok) {
    await fetchRegisteredDoctypes();
    renderView('doctype-builder');
  } else {
    await showApiError(res, 'Failed to register record type.');
  }
};

window.loadDoctypeConfig = async function(doctypeName, liveContainer = null) {
  const container = liveContainer?.isConnected ? liveContainer : document.getElementById('doctype-fields-config');
  if (!container) return;

  const res = await apiFetch(`/api/v1/doc/${doctypeName}/meta`);
  if (!res) return;
  if (!res.ok) {
    const msg = await getErrorMessage(res, `Failed to load fields for ${doctypeName}.`);
    renderErrorPanel(container, msg, retryContainer => loadDoctypeConfig(doctypeName, retryContainer));
    return;
  }
  const fields = await res.json();

  let html = `
    <div class="s-908238">
      <h3 class="s-fb8e62">Fields for ${escapeHTMLText(doctypeName)}</h3>
      <button class="btn btn-outline btn-sm" ${actionAttrs('addNewFieldConfig', [doctypeName])}>Add Field</button>
    </div>
    <table>
      <thead>
        <tr>
          <th>Fieldname</th>
          <th>Label</th>
          <th>Fieldtype</th>
          <th>Mandatory</th>
          <th>Options</th>
          <th>Order</th>
          <th>Actions</th>
        </tr>
      </thead>
      <tbody>
  `;

  // Stage 41: the row's fields are stashed on the element rather than
  // re-fetched or serialised into the onclick attribute - `options` is free
  // text that can contain quotes, which an inline attribute would break on.
  const rowsHTML = fields.map((f, i) => `
      <tr>
        <td class="s-355794">${escapeHTMLText(f.fieldname)}</td>
        <td>${escapeHTMLText(f.label)}</td>
        <td>${escapeHTMLText(f.fieldtype)}</td>
        <td>${f.mandatory ? 'Yes' : 'No'}</td>
        <td>${escapeHTMLText(f.options || '—')}</td>
        <td>${f.display_order}</td>
        <td>
          <button class="action-btn" ${actionAttrs('editFieldConfig', [doctypeName, i])}>Edit</button>
          <button class="action-btn action-btn-danger" ${actionAttrs('deleteFieldConfig', [doctypeName, f.id])}>Delete</button>
        </td>
      </tr>
    `).join('');

  html += rowsHTML || `<tr><td colspan="7">No fields defined on this record type yet &mdash; use <b>Add Field</b> above.</td></tr>`;
  html += `</tbody></table>`;
  container.innerHTML = html;
  container.__fields = fields;
};

// --- Schema field add/edit (Stage 41) ---------------------------------
//
// Both verbs go through one modal (#add-field-modal in index.html, which had
// been sitting there unreferenced since it was written). Before this the
// screen had no edit at all and created fields through a chain of six
// prompt() dialogs - each one losing everything typed so far if cancelled,
// with fieldtype typed free-hand against a list the server would then reject.
//
// openFieldModal(doctype, existing) is the single entry point: `existing`
// null = create (POST), a field row = edit (PUT to that field's id).
function openFieldModal(doctypeName, existing) {
  const modal = document.getElementById('add-field-modal');
  if (!modal) return;
  document.getElementById('add-field-doctype').value = doctypeName;
  document.getElementById('add-field-id').value = existing ? existing.id : '';
  document.getElementById('add-field-name').value = existing ? existing.fieldname : '';
  document.getElementById('add-field-label').value = existing ? existing.label : '';
  document.getElementById('add-field-type').value = existing ? existing.fieldtype : 'Data';
  document.getElementById('add-field-mandatory').checked = existing ? !!existing.mandatory : false;
  document.getElementById('add-field-options').value = existing ? (existing.options || '') : '';
  // A new field lands after everything already defined rather than at a fixed
  // 10, which is what the old prompt flow hardcoded - so several added fields
  // no longer all collide on the same order.
  const fields = (document.getElementById('doctype-fields-config') || {}).__fields || [];
  const nextOrder = fields.reduce((m, f) => Math.max(m, Number(f.display_order) || 0), 0) + 1;
  document.getElementById('add-field-order').value = existing ? existing.display_order : nextOrder;

  document.getElementById('add-field-modal-title').textContent =
    existing ? `Edit Field on ${doctypeName}` : `Add Field to ${doctypeName}`;
  document.getElementById('add-field-submit').textContent = existing ? 'Save Changes' : 'Add Field';
  document.getElementById('add-field-rename-warning').classList.toggle('hidden', !existing);
  const err = document.getElementById('add-field-error');
  err.classList.add('hidden');
  err.textContent = '';
  modal.inert = false;
  modal.classList.add('open');
  document.getElementById('add-field-name').focus();
}

window.addNewFieldConfig = function(doctypeName) {
  openFieldModal(doctypeName, null);
};

window.editFieldConfig = function(doctypeName, index) {
  const fields = (document.getElementById('doctype-fields-config') || {}).__fields || [];
  const f = fields[index];
  if (!f) return;
  openFieldModal(doctypeName, f);
};

window.closeAddFieldModal = function() {
  const modal = document.getElementById('add-field-modal');
  if (!modal) return;
  modal.classList.remove('open');
  modal.inert = true;
  document.getElementById('add-field-form').reset();
  document.getElementById('add-field-id').value = '';
};

window.submitAddField = async function(event) {
  event.preventDefault();
  const doctypeName = document.getElementById('add-field-doctype').value;
  const fieldID = document.getElementById('add-field-id').value;
  const errEl = document.getElementById('add-field-error');

  const body = JSON.stringify({
    fieldname: document.getElementById('add-field-name').value.trim(),
    label: document.getElementById('add-field-label').value.trim(),
    fieldtype: document.getElementById('add-field-type').value,
    mandatory: document.getElementById('add-field-mandatory').checked,
    options: document.getElementById('add-field-options').value.trim(),
    display_order: Number(document.getElementById('add-field-order').value) || 0
  });

  const res = fieldID
    ? await apiFetch(`/api/v1/meta/${doctypeName}/fields/${fieldID}`, { method: 'PUT', body })
    : await apiFetch(`/api/v1/meta/${doctypeName}/fields`, { method: 'POST', body });
  if (!res) return;
  if (!res.ok) {
    // Shown inline in the modal, not as a separate dialog over it - the user
    // keeps everything they typed and can correct the one bad value.
    errEl.textContent = await getErrorMessage(res, fieldID ? 'Failed to update field.' : 'Failed to add field.');
    errEl.classList.remove('hidden');
    return;
  }
  closeAddFieldModal();
  // The schema just changed, so the cached doctype/field metadata the record
  // forms render from is now stale.
  await fetchRegisteredDoctypes();
  loadDoctypeConfig(doctypeName);
};

window.deleteFieldConfig = async function(doctypeName, fieldID) {
  if (await showCustomConfirm('Delete this field from record type metadata?')) {
    const res = await apiFetch(`/api/v1/meta/${doctypeName}/fields/${fieldID}`, {
      method: 'DELETE'
    });
    if (!res) return;
    if (res.ok) {
      loadDoctypeConfig(doctypeName);
    } else {
      await showApiError(res, 'Failed to delete field.');
    }
  }
};

// prefixConfigSample renders what the next number of a series will look like,
// mirroring engines/numbering.go's own assembly order:
//   <Prefix><Sep>[<Store><Sep>][<Period><Sep>]<Padded>
// Shown on the admin screen so the effect of a prefix/separator/padding/reset
// change is visible before it is applied to real documents.

export { renderDocTableView, refreshDocTablePage, renderDocTable, isPIMBulkEditDoctype, visibleDocTableItems, updatePIMBulkEditBar, captureFocusForModalReturn, restoreFocusAfterModalClose, handleDynamicFormSubmitInner, renderDocTypeBuilderView, openFieldModal };

// Stage 55.18: the service desk panel runs ticket steps through this one
// implementation (published on window by the view loader).
export { runServiceTicketStep };
