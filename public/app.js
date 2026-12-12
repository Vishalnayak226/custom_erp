// Custom Dialog Helper Utilities
function showCustomAlert(message, title = 'Notification') {
  return new Promise((resolve) => {
    const backdrop = document.getElementById('custom-dialog-container');
    const titleEl = document.getElementById('custom-dialog-title');
    const msgEl = document.getElementById('custom-dialog-message');
    const okBtn = document.getElementById('custom-dialog-ok-btn');
    const cancelBtn = document.getElementById('custom-dialog-cancel-btn');
    const closeBtn = document.getElementById('custom-dialog-close-btn');

    titleEl.textContent = title;
    // Stage 30.2.4: accepts a DOM node as well as a string, so an error can be
    // shown as headline + specific reason + what-to-do-next on separate lines
    // (see composeErrorLines). Deliberately appendChild and textContent, never
    // innerHTML - nothing here is ever parsed as markup.
    msgEl.textContent = '';
    if (message instanceof Node) {
      msgEl.appendChild(message);
    } else {
      msgEl.textContent = message;
    }

    cancelBtn.style.display = 'none';
    backdrop.classList.remove('hidden');

    const cleanUp = () => {
      backdrop.classList.add('hidden');
      cancelBtn.style.display = '';
      okBtn.replaceWith(okBtn.cloneNode(true));
      closeBtn.replaceWith(closeBtn.cloneNode(true));
    };

    document.getElementById('custom-dialog-ok-btn').addEventListener('click', () => {
      cleanUp();
      resolve(true);
    });

    document.getElementById('custom-dialog-close-btn').addEventListener('click', () => {
      cleanUp();
      resolve(true);
    });
  });
}

// 49.14.2: opts.typed is the human name the person must type before OK turns
// on (the business, a role name, a record code - never a UUID). A browser
// guard on top of, never instead of, the server's own checks.
function showCustomConfirm(message, title = 'Confirm Action', opts = {}) {
  return new Promise((resolve) => {
    const backdrop = document.getElementById('custom-dialog-container');
    const titleEl = document.getElementById('custom-dialog-title');
    const msgEl = document.getElementById('custom-dialog-message');
    const extraEl = document.getElementById('custom-dialog-extra');
    const okBtn = document.getElementById('custom-dialog-ok-btn');
    const cancelBtn = document.getElementById('custom-dialog-cancel-btn');
    const closeBtn = document.getElementById('custom-dialog-close-btn');

    titleEl.textContent = title;
    msgEl.textContent = message;

    cancelBtn.style.display = '';
    const phrase = String((opts && opts.typed) || '').trim();
    if (phrase) {
      extraEl.innerHTML = '<input type="text" id="custom-dialog-typed-input" class="form-input s-d25a61" autocomplete="off" spellcheck="false">';
      extraEl.classList.remove('hidden');
      const typedEl = document.getElementById('custom-dialog-typed-input');
      typedEl.placeholder = phrase;
      typedEl.setAttribute('aria-label', 'Type ' + phrase + ' to confirm');
      okBtn.disabled = true;
      typedEl.addEventListener('input', () => { okBtn.disabled = typedEl.value.trim().toLowerCase() !== phrase.toLowerCase(); });
      setTimeout(() => typedEl.focus(), 0);
    }
    backdrop.classList.remove('hidden');

    const cleanUp = () => {
      backdrop.classList.add('hidden');
      if (phrase) { extraEl.innerHTML = ''; extraEl.classList.add('hidden'); okBtn.disabled = false; }
      okBtn.replaceWith(okBtn.cloneNode(true));
      cancelBtn.replaceWith(cancelBtn.cloneNode(true));
      closeBtn.replaceWith(closeBtn.cloneNode(true));
    };

    document.getElementById('custom-dialog-ok-btn').addEventListener('click', () => {
      cleanUp();
      resolve(true);
    });

    document.getElementById('custom-dialog-cancel-btn').addEventListener('click', () => {
      cleanUp();
      resolve(false);
    });

    document.getElementById('custom-dialog-close-btn').addEventListener('click', () => {
      cleanUp();
      resolve(false);
    });
  });
}

// 49.14.2: the name an admin types to confirm a whole-business action: the
// company name, or the client id when none is set. Same fallback as the header.
function businessName() {
  const c = state && state.profile && String(state.profile.company_name || '').trim();
  return c || localStorage.getItem('erp_tenant_id') || 'default';
}

// inputType (32.5) lets a caller ask for a password without a second dialog
// system - the MFA recovery screens need to re-authenticate, and typing a
// password into a plain text input in front of a colleague is not acceptable.
// Defaults to 'text', so every existing caller is unaffected.
function showCustomPrompt(message, defaultValue = '', title = 'Input Required', inputType = 'text') {
  return new Promise((resolve) => {
    const backdrop = document.getElementById('custom-dialog-container');
    const titleEl = document.getElementById('custom-dialog-title');
    const msgEl = document.getElementById('custom-dialog-message');
    const extraEl = document.getElementById('custom-dialog-extra');
    const okBtn = document.getElementById('custom-dialog-ok-btn');
    const cancelBtn = document.getElementById('custom-dialog-cancel-btn');
    const closeBtn = document.getElementById('custom-dialog-close-btn');

    titleEl.textContent = title;
    msgEl.textContent = message;
    
    // Create an input field dynamically
    extraEl.innerHTML = `<input type="${escapeHTMLText(inputType)}" id="custom-dialog-prompt-input" class="form-input s-d25a61" value="${escapeHTMLText(defaultValue)}">`;
    extraEl.classList.remove('hidden');
    cancelBtn.style.display = '';

    backdrop.classList.remove('hidden');
    
    const inputEl = document.getElementById('custom-dialog-prompt-input');
    if (inputEl) {
      inputEl.focus();
      inputEl.select();
    }

    const cleanUp = () => {
      backdrop.classList.add('hidden');
      extraEl.innerHTML = '';
      extraEl.classList.add('hidden');
      okBtn.replaceWith(okBtn.cloneNode(true));
      cancelBtn.replaceWith(cancelBtn.cloneNode(true));
      closeBtn.replaceWith(closeBtn.cloneNode(true));
    };

    document.getElementById('custom-dialog-ok-btn').addEventListener('click', () => {
      const input = document.getElementById('custom-dialog-prompt-input');
      const val = input.value;
      // Stage 127.1: a number prompt takes a number or nothing - never
      // "12abc", which parseFloat would quietly read as 12.
      if (inputType === 'number' && ((input.validity && input.validity.badInput) || (val.trim() !== '' && !Number.isFinite(Number(val))))) {
        let err = document.getElementById('custom-dialog-prompt-error');
        if (!err) {
          err = document.createElement('div');
          err.id = 'custom-dialog-prompt-error';
          err.style.cssText = 'color: var(--danger-color, #b3261e); font-size: 12px; margin-top: 6px;';
          err.setAttribute('role', 'alert');
          input.after(err);
        }
        err.textContent = 'Enter a number.';
        input.focus();
        return;
      }
      cleanUp();
      resolve(val);
    });

    document.getElementById('custom-dialog-cancel-btn').addEventListener('click', () => {
      cleanUp();
      resolve(null);
    });

    document.getElementById('custom-dialog-close-btn').addEventListener('click', () => {
      cleanUp();
      resolve(null);
    });
  });
}


// Error helpers: every failure reaches the user in the shared dialog, never silently or natively.
// Bodies are {error, code, correlation_id, retryable} (apierror.go, Stage 23), plus optional
// detail and user_action (30.2.4).
async function getErrorDetails(res, fallback) {
  try {
    const data = await res.clone().json();
    if (data && data.error) {
      return {
        message: data.error,
        detail: data.detail || '',
        userAction: data.user_action || '',
        code: data.code || '',
        displayStyle: data.display_style || '',
        // BLD-037: apierror.go's own comment already promises this is "the
        // correlation_id shown to the user" (server-side logs are keyed by
        // it too), but nothing here ever read it off the envelope - so no
        // error surface could ever actually show it. Optional: most
        // responses carry one, a pre-envelope call site never will.
        correlationId: data.correlation_id || '',
        // 47.14.4: "Nothing was saved." and the in-app help entry for the code.
        savedNote: data.saved_note || '',
        help: data.help || '',
      };
    }
  } catch (e) {
    // Body wasn't JSON (a call site not yet migrated to the standardized
    // envelope) - fall through to the fallback message.
  }
  return { message: fallback, detail: '', userAction: '', code: '', displayStyle: '', correlationId: '', savedNote: '', help: '' };
}

// Joins the headline with whichever of detail/user_action came back, for the
// inline error strips and single-line toasts that can only show one string.
// The full three-part layout is showApiError's modal.
function composeErrorText({ message, detail, userAction }) {
  return [message, detail, userAction].filter(Boolean).join(' ');
}

async function getErrorMessage(res, fallback) {
  return composeErrorText(await getErrorDetails(res, fallback));
}

// Stage 23.8: dispatches by the catalog's own display_style instead of
// always showing the blocking modal. Only "Toast" and "Page banner" are
// generic enough to render without knowing which field/form the error
// belongs to (Inline field message, Modal popup, etc. all keep the modal
// fallback here - see apierror.go's apiErrorBody comment). title is only
// used by the modal fallback, so existing callers passing just (res,
// fallback) are unaffected.
// opts.modal (264.4): always the modal, for a caller that re-opens a dialog.
async function showApiError(res, fallback, title = 'Error', opts = {}) {
  const details = await getErrorDetails(res, fallback);
  const { message, detail, userAction, code, correlationId, savedNote, help } = details;
  const displayStyle = opts.modal ? 'Modal' : details.displayStyle;
  if (code) console.debug(`[API error] ${code}`);
  if (displayStyle === 'Toast') {
    // Toast is transient (a few seconds) - too short-lived for a reference
    // worth writing down, unlike the two persistent surfaces below.
    showToast(composeErrorText(details), { variant: 'warning' });
    return;
  }
  if (displayStyle === 'Page banner') {
    const container = document.getElementById('view-root');
    if (container) {
      renderPageBanner(container, composeErrorText(details), { correlationId });
      return;
    }
  }
  // Stage 30.2.4: the modal shows all three parts as their own lines - the
  // catalog headline, then the specific reason, then what to do about it.
  // Before this, a missing HSN code read only "Tax configuration is missing
  // for this transaction. Please contact administrator." with no indication
  // of which item or which field, to an administrator.
  await showCustomAlert(composeErrorLines(message, detail, userAction, correlationId, savedNote, help), title);
}

// Builds the modal body for showApiError. Returns a DOM node when there is
// more than the headline to show, and a plain string otherwise, so the
// single-line case renders byte-for-byte as it always has.
function composeErrorLines(message, detail, userAction, correlationId, savedNote = '', help = '') {
  if (!detail && !userAction && !correlationId && !savedNote && !help) return message;
  const wrap = document.createElement('div');
  wrap.style.display = 'flex';
  wrap.style.flexDirection = 'column';
  wrap.style.gap = '10px';
  wrap.style.textAlign = 'left';

  const head = document.createElement('div');
  head.textContent = message;
  wrap.appendChild(head);

  if (detail) {
    const d = document.createElement('div');
    d.textContent = detail;
    d.style.fontSize = '13px';
    d.style.color = 'var(--text-muted)';
    wrap.appendChild(d);
  }
  if (savedNote) {
    // 47.14.4: what was saved - one short line under the reason.
    const s = document.createElement('div');
    s.textContent = savedNote;
    s.style.fontSize = '13px';
    wrap.appendChild(s);
  }
  if (userAction) {
    const a = document.createElement('div');
    a.textContent = userAction;
    a.style.fontSize = '13px';
    a.style.fontWeight = '600';
    wrap.appendChild(a);
  }
  if (correlationId) {
    // BLD-037: the one thing worth quoting to support on an error a user
    // can't self-resolve - server logs and the audit trail are both keyed
    // by this same id (apierror.go).
    const ref = document.createElement('div');
    ref.textContent = `Reference: ${correlationId}`;
    ref.style.fontSize = '11px';
    ref.style.color = 'var(--text-muted)';
    wrap.appendChild(ref);
  }
  if (help) {
    const link = document.createElement('a');
    link.textContent = 'Help';
    link.href = '/help/' + help;
    link.style.fontSize = '12px';
    link.addEventListener('click', (event) => {
      event.preventDefault();
      openHelpAnchor(help);
    });
    wrap.appendChild(link);
  }
  return wrap;
}

// Inline centered retry panel for full-page load failures, so a failed GET
// doesn't leave a blank view. Same card layout as renderMockModuleView.
function renderErrorPanel(container, message, retryFn, status) {
  // 47.10.6: a load changes nothing; only a failure that may pass offers a retry.
  if (status === undefined && lastLoadFailure && Date.now() - lastLoadFailure.at < 5000) status = lastLoadFailure.status;
  const kind = status === 403 ? 0 : status === 404 ? 1 : 2;
  container.innerHTML = '';
  const errPanel = document.createElement('div');
  errPanel.className = 'table-panel state-' + ['denied', 'missing', 'error'][kind]; // 47.14.6
  errPanel.style.padding = '48px';
  errPanel.style.textAlign = 'center';
  errPanel.innerHTML = `
    <div class="s-97ed11">
      <svg width="64" height="64" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5">
        <circle cx="12" cy="12" r="10"></circle>
        <line x1="12" y1="8" x2="12" y2="12"></line>
        <line x1="12" y1="16" x2="12.01" y2="16"></line>
      </svg>
      <h2 class="s-0e284a">${['No access', 'Not found', 'Something Went Wrong'][kind]}</h2>
      <p class="text-muted s-ecdd89">${escapeHTMLText(message)} ${['Ask your administrator for access.', 'It may have been deleted, or the link is old.', 'Nothing was changed. Trying again is safe.'][kind]}</p>
      ${kind === 2 ? '<button class="btn btn-primary" id="error-panel-retry-btn">Try Again</button>' : ''}
    </div>
  `;
  container.appendChild(errPanel);
  const btn = errPanel.querySelector('#error-panel-retry-btn');
  if (btn && retryFn) btn.addEventListener('click', () => {
    // Views are first rendered into an off-screen scratch node, then their
    // children are moved into #view-root. Resolve the panel's parent now,
    // not from the original container captured before that move.
    const liveParent = errPanel.parentElement;
    if (!liveParent?.isConnected) return;
    retryFn(liveParent);
  });
}

// 50.13 (BLD-036 gap 3): a section that reloads in place keeps what it shows,
// dimmed and aria-busy, until the new content replaces it - no blank-then-fill
// flash. Only an empty section (or one showing an error) gets the placeholder.
// Returns the function that ends the busy state; call it however the load ends.
function holdSectionWhileLoading(el, placeholderHTML) {
  if (el.childElementCount && !el.querySelector('.state-error')) el.setAttribute('aria-busy', 'true');
  else el.innerHTML = placeholderHTML;
  return () => el.removeAttribute('aria-busy');
}

// 49.4.3: a style built at run time goes through the CSSOM (el.style, a
// constructed stylesheet), which a strict style-src without 'unsafe-inline'
// allows, never through markup (an inline style attribute or a <style>
// element), which it refuses. Markup carries data-css="..." instead; one
// observer applies it as the nodes arrive. Code that measures or prints in
// the same task calls applyDataCss(root) itself, because the observer runs
// after the task. Run-time stylesheets go through adoptCss(id, css).
function applyDataCss(root) {
  if (!root || root.nodeType !== 1) return root;
  const apply = el => { el.style.cssText += ';' + el.getAttribute('data-css'); el.removeAttribute('data-css'); };
  if (root.hasAttribute('data-css')) apply(root);
  root.querySelectorAll('[data-css]').forEach(apply);
  return root;
}
new MutationObserver(records => {
  for (const r of records) for (const n of r.addedNodes) if (n.nodeType === 1) applyDataCss(n);
}).observe(document.documentElement, { childList: true, subtree: true });
// One constructed sheet per id, replaced on every call; '' or null removes it.
// doc lets a print window adopt its own sheet. theme-boot.js tags its brand
// sheet the same way (erpId), so this finds and replaces it.
function adoptCss(id, css, doc = document) {
  const sheets = [...doc.adoptedStyleSheets];
  let sheet = sheets.find(s => s.erpId === id);
  if (!css) {
    if (sheet) doc.adoptedStyleSheets = sheets.filter(s => s !== sheet);
    return null;
  }
  if (!sheet) {
    sheet = new doc.defaultView.CSSStyleSheet();
    sheet.erpId = id;
    doc.adoptedStyleSheets = [...sheets, sheet];
  }
  sheet.replaceSync(css);
  return sheet;
}

// BLD-041: screen code is native ES modules fetched only when a permitted
// route is opened. Keep the shell classic so legacy screens and extensions
// retain their existing global bindings; each module explicitly exports its
// old top-level functions, which are published here after a successful load.
// Cache the in-flight Promise as well as the module so rapid/double navigation
// cannot issue duplicate requests. A rejected import is evicted and gets a
// unique retry URL on the next attempt, preserving the existing retry panel.
const loadedViewModules = new Map();
const viewModuleLoadAttempts = new Map();
// 53.17: VIEW_MODULE_VERSION busts lazy view modules' cache after a deploy (the release bumps it
// with index.html's app.js?v=); viewModuleCacheBust is set by Reset so it re-fetches them too.
const VIEW_MODULE_VERSION = '119';
let viewModuleCacheBust = '';
function loadViewModule(src) {
  if (loadedViewModules.has(src)) return loadedViewModules.get(src);
  const attempt = (viewModuleLoadAttempts.get(src) || 0) + 1;
  viewModuleLoadAttempts.set(src, attempt);
  const params = [`v=${VIEW_MODULE_VERSION}`];
  if (viewModuleCacheBust) params.push(`reset=${viewModuleCacheBust}`);
  if (attempt > 1) params.push(`retry=${attempt}`);
  const requestURL = `${src}${src.includes('?') ? '&' : '?'}${params.join('&')}`;
  // 49.4.3: classes that replaced inline style attributes in view code.
  const pending = Promise.all([import(requestURL), loadViewStyles('view-inline.css')]).then(([module]) => {
    Object.assign(window, module);
    return module;
  }).catch(error => {
    loadedViewModules.delete(src);
    throw error;
  });
  loadedViewModules.set(src, pending);
  return pending;
}

const LAZY_VIEW_MODULES = {
  'supplier-portal': ['view-supplier-portal.js', 'renderSupplierPortalView', 'Supplier portal'],
  pos: ['view-pos.js', 'renderPOSView', 'POS', 'txn-screen.css'],
  'rf-traceability': ['view-rf-traceability.js', 'renderRFTraceabilityView', 'RF Traceability', 'rf.css'],
  returns: ['view-returns.js', 'renderReturnsView', 'Returns', 'txn-screen.css'],
  loyalty: ['view-loyalty.js', 'renderLoyaltyView', 'Loyalty'],
  'service-desk': ['view-service-desk.js', 'renderServiceDeskView', 'Service desk'], // 288.2
  crm: ['view-crm.js', 'renderCRMView', 'CRM', 'crm.css'],
  finance: ['view-finance.js', 'renderFinanceView', 'Finance'],
  'vendor-invoices': ['view-finance.js', 'renderVendorInvoicesView', 'Vendor Invoices', 'txn-screen.css'],
  'payment-proposals': ['view-finance.js', 'renderPaymentProposalsView', 'Payment Proposals'],
  'bank-reconciliation': ['view-finance.js', 'renderBankReconciliationView', 'Bank Reconciliation'],
  'bank-files': ['view-bank-files.js', 'renderBankFilesView', 'Bank Files'],
  tds: ['view-tds-returns.js', 'renderTDSView', 'TDS'], // 340.8
  'tds-certificates': ['view-tds-returns.js', 'renderTDSCertificatesView', 'TDS Certificates'],
  'tally-opening': ['view-tally-opening.js', 'renderTallyOpeningView', 'Tally Opening'], // 340.10
  'finance-notes': ['view-finance.js', 'renderFinanceNotesView', 'Finance Notes', 'txn-screen.css'],
  'sales-invoices': ['view-finance.js', 'renderSalesInvoicesView', 'Sales Invoices', 'txn-screen.css'],
  einvoice: ['view-einvoice.js', 'renderEInvoiceView', 'E-Invoice (IRN)', 'txn-screen.css'],
  'journal-vouchers': ['view-journal.js', 'renderJournalVouchersView', 'Journal Vouchers', 'txn-screen.css'],
  roles: ['view-roles.js', 'renderRolesView', 'Roles', 'txn-screen.css'],
  users: ['view-users.js', 'renderUsersView', 'Users', 'txn-screen.css'],
  'stock-locations': ['view-stock-locations.js', 'renderStockLocationsView', 'Stock Locations', 'txn-screen.css'],
  'stock-moves': ['view-stock-locations.js', 'renderStockMovesView', 'Move Stock', 'txn-screen.css'],
  putaway: ['view-warehouse.js', 'renderPutawayView', 'Putaway'],
  'warehouse-cockpit': ['view-warehouse.js', 'renderWarehouseCockpitView', 'WMS home'],
  'appointment-calendar': ['view-warehouse.js', 'renderAppointmentCalendarView', 'Appointment Calendar'],
  'yard-board': ['view-warehouse.js', 'renderYardBoardView', 'Yard Board'],
  'place-hold': ['view-warehouse.js', 'renderPlaceHoldView', 'Place Hold'],
  'rf-receiving': ['view-warehouse.js', 'renderRFReceivingView', 'RF Receiving'],
  sortation: ['view-warehouse.js', 'renderSortationView', 'Sortation'],
  'loading-dock': ['view-warehouse.js', 'renderLoadingDockView', 'Loading Dock'],
  'bin-conditions': ['view-warehouse.js', 'renderBinConditionsView', 'Bin Conditions'],
  'bin-tools': ['view-bin-tools.js', 'renderBinToolsView', 'Bin Generator'],
  'cycle-count': ['view-warehouse.js', 'renderCycleCountView', 'Cycle Count'],
  asn: ['view-procurement.js', 'renderASNView', 'Advance Shipment Notices'],
  lpn: ['view-warehouse.js', 'renderLPNView', 'License Plates'],
  'bin-replenishment': ['view-warehouse.js', 'renderBinReplenishmentView', 'Bin Replenishment'],
  'location-movement': ['view-warehouse.js', 'renderLocationMovementView', 'Location Movement'],
  'wave-picking': ['view-warehouse.js', 'renderWavePickingView', 'Wave Picking'],
  'mobile-picking': ['view-warehouse.js', 'renderMobilePickingView', 'Mobile Picking'],
  oms: ['view-oms.js', 'renderOMSWorkbenchView', 'OMS', 'oms.css'],
  approvals: ['view-inbox.js', 'renderTaskInboxView', 'Approvals'],
  dataquality: ['view-data-quality.js', 'renderDataQualityView', 'Data quality'],
  datahealer: ['view-data-healer.js', 'renderDataHealerView', 'Data Healer', 'txn-screen.css'],
  migration: ['view-migration.js', 'renderMigrationView', 'Migration', 'txn-screen.css'],
  'migration-history': ['view-migration-history.js', 'renderMigrationHistoryView', 'Migration history', 'txn-screen.css'],
  stores: ['view-stores.js', 'renderStoresView', 'Stores', 'txn-screen.css'],
  'purchase-orders': ['view-procurement.js', 'renderPurchaseOrdersView', 'Purchase Orders', 'txn-screen.css'],
  grn: ['view-procurement.js', 'renderGRNWorkbenchView', 'Goods Receipt', 'txn-screen.css'],
  'gate-entry': ['view-gate-entry.js', 'renderGateEntryView', 'Gate entries', 'txn-screen.css'],
  'purchase-contracts': ['view-purchase-contracts.js', 'renderPurchaseContractsView', 'Contracts', 'txn-screen.css'],
  'purchase-jobs': ['view-purchase-jobs.js', 'renderPurchaseJobsView', 'Purchase to Store', 'txn-screen.css'], // 474.8
  'service-entry': ['view-service-entry.js', 'renderServiceEntryView', 'Service entries', 'txn-screen.css'],
  'product-photos': ['view-images.js', 'renderProductPhotosView', 'Product Photos'], // 401.1
  'purchase-returns': ['view-procurement.js', 'renderPurchaseReturnsView', 'Purchase Return', 'txn-screen.css'],
  reports: ['view-reports.js', 'renderReportsView', 'Reports'],
  inventory: ['view-reports.js', 'renderInventoryView', 'Inventory'],
  rfq: ['view-rfq.js', 'renderRFQView', 'Request for Quotation'],
  stickers: ['view-printing.js', 'renderStickersView', 'Sticker Printing'],
  // Stage 127.6: every document printed, by the client's modules; print it again.
  reprint: ['view-reprint.js', 'renderReprintView', 'Reprint'],
  'offline-sales': ['view-offline-sales.js', 'renderOfflineSalesView', 'Offline Sales', 'txn-screen.css'], // 49.5.6a
  'sales-history': ['view-sales-history.js', 'renderSalesHistoryView', 'Sales History', 'txn-screen.css'], // ask 215 (215.12)
  hr: ['view-hr.js', 'renderHRView', 'HR'],
  assets: ['view-assets.js', 'renderAssetsView', 'Fixed Assets'],
  transfers: ['view-transfers.js', 'renderTransfersView', 'Stock Movement', 'txn-screen.css'],
  'stock-requests': ['view-stock-requests.js', 'renderStockRequestsView', 'Stock Requests', 'txn-screen.css'], // 324.3
  'inventory-planning': ['view-inventory-planning.js', 'renderPlanningView', 'Planning', 'txn-screen.css'], // 323.13
  expenses: ['view-expenses.js', 'renderExpensesView', 'Expenses'],
  manufacturing: ['view-manufacturing.js', 'renderManufacturingView', 'Manufacturing'],
  pim: ['view-pim.js', 'renderPIMView', 'PIM'],
  'doctype-table': ['view-documents.js', 'renderDocTableView', 'Records'],
  'doctype-builder': ['view-documents.js', 'renderDocTypeBuilderView', 'Doctype Builder'],
  'prefix-configs': ['view-admin.js', 'renderPrefixConfigsView', 'Prefix Configurations'],
  'approval-rules': ['view-admin.js', 'renderApprovalRulesView', 'Approval Rules'],
  'dynamic-labels': ['view-admin.js', 'renderDynamicLabelsView', 'Dynamic Labels'],
  'extension-hooks': ['view-admin.js', 'renderExtensionHooksView', 'Extension Hooks'],
  'api-access': ['view-admin.js', 'renderAPIAccessView', 'API access'], // 55.21 (ask 191)
  addons: ['view-addons.js', 'renderAddonsView', 'Add-ons', 'txn-screen.css'], // 370.18
  subscription: ['view-subscription.js', 'renderSubscriptionView', 'Subscription'], // 50.12 (ask 193)
  'extension-hook-log': ['view-admin.js', 'renderExtensionHookLogView', 'Extension Hook Log'],
  'audit-logs': ['view-admin.js', 'renderLogHubView', 'Integration Logs'],
  'privacy-approvals': ['view-security-notify.js', 'renderPrivacyApprovalsView', 'Privacy approvals'], // 49.12.5
  configuration: ['view-admin.js', 'renderConfigurationView', 'Configuration', 'config.css'],
  'system-status': ['view-admin.js', 'renderSystemStatusView', 'System Status'],
  'tenant-entitlements': ['view-admin.js', 'renderTenantEntitlementsView', 'Tenant Entitlements'],
  'tenant-usage': ['view-admin.js', 'renderTenantUsageView', 'Tenant Usage'],
  'platform-console': ['view-admin.js', 'renderPlatformConsoleView', 'Data Console'],
  'control-panel': ['view-control-panel.js', 'renderControlPanelView', 'Control Panel'],
  profile: ['view-profile.js', 'renderProfileView', 'Profile'],
  help: ['view-help.js', 'renderHelpView', 'Help', 'kb.css'],
};

// Stage 68: a view's own stylesheet (the registry's 4th entry), fetched with
// its module and awaited so the screen never paints unstyled.
const viewStyles = {};
function loadViewStyles(file) {
  return viewStyles[file] || (viewStyles[file] = new Promise(done => {
    const href = `/${file}?v=${VIEW_MODULE_VERSION}`;
    // 488.1: an F5's copy had it; theme-boot.js loaded it before the first frame.
    const kept = document.querySelector(`link[data-boot-css][href="${href}"]`);
    if (kept) {
      if (kept.getAttribute('data-boot-css')) done();
      else { kept.addEventListener('load', done); kept.addEventListener('error', done); }
      return;
    }
    const link = document.createElement('link');
    link.rel = 'stylesheet';
    link.href = href;
    link.onload = link.onerror = done;
    document.head.appendChild(link);
  }));
}

async function renderLazyView(view, root, [moduleFile, entrypoint, label, styles]) {
  const stylesReady = styles && loadViewStyles(styles);
  let module;
  try {
    module = await loadViewModule(`/${moduleFile}?v=1`);
    await stylesReady;
  } catch (error) {
    console.error(`[BLD-041] ${label} module failed to load`, error);
    renderErrorPanel(root, `Failed to load the ${label} screen. Check your connection and try again.`, () => renderView(view));
    return;
  }
  const renderer = module[entrypoint];
  if (typeof renderer !== 'function') {
    console.error(`[BLD-041] ${moduleFile} does not export ${entrypoint}`);
    renderErrorPanel(root, `The ${label} screen could not be started. Please try again.`, () => renderView(view));
    return;
  }
  await renderer(root);
}

// OMS dashboard tiles drill into the report catalog. Keep that cross-domain
// path lazy too: load the report domain only after a user opens a tile.
async function execDashboardOpenReport(reportId) {
  let reports;
  try {
    reports = await loadViewModule('/view-reports.js?v=1');
  } catch (error) {
    console.error('[BLD-041] Reports module failed to load from an OMS tile', error);
    await showCustomAlert('That report could not be opened. Check your connection and try again.', 'Reports');
    return;
  }
  return reports.execDashboardOpenReport(reportId);
}

async function openPIMAssignTaskModalLazy(...args) {
  try {
    await loadViewModule('/view-pim.js?v=1');
  } catch (error) {
    console.error('[BLD-041] PIM module failed to load from a report action', error);
    await showCustomAlert('The Product task action could not be opened. Check your connection and try again.', 'PIM');
    return;
  }
  const action = window.openPIMAssignTaskModal;
  if (typeof action === 'function' && action !== openPIMAssignTaskModalLazy) return action(...args);
}
window.openPIMAssignTaskModal = openPIMAssignTaskModalLazy;

// BLD-036: disables `button` and swaps its label for the duration of `fn`,
// restoring both afterward regardless of success/failure. A slow save (or an
// impatient repeat click/Enter before the first response returns) used to be
// able to send the same create/save request twice - e.g. the generic record
// form's create path, which has no server-side dedupe for two different
// documents created a fraction of a second apart. A second call arriving
// while `button` is still disabled is dropped rather than queued - the
// original call already covers the intent.
async function guardAgainstDoubleSubmit(button, busyLabel, fn) {
  if (!button) return fn();
  if (button.disabled) return;
  const originalLabel = button.textContent;
  button.disabled = true;
  button.textContent = busyLabel;
  try {
    return await fn();
  } finally {
    button.disabled = false;
    button.textContent = originalLabel;
  }
}

// Toast (Stage 23) - non-blocking, auto-dismissing notice for messages the
// standardized message catalog (docs/specs/message_catalog.md) marks
// Display Style "Toast" (rate-limit, async retry notices, etc.). Distinct
// from showCustomAlert's blocking modal, which stays the right choice for
// anything the user must acknowledge before continuing.
function showToast(message, opts = {}) {
  const variant = opts.variant || 'info'; // 'info' | 'warning' | 'danger' | 'success'
  let container = document.getElementById('toast-container');
  if (!container) {
    container = document.createElement('div');
    container.id = 'toast-container';
    document.body.appendChild(container);
  }

  const toast = document.createElement('div');
  toast.className = `toast toast-${variant}`;
  // BLD-038: this is the one place every toast in the app renders through, so
  // an assistive-tech announcement belongs here rather than at any call site.
  // "assertive" only for danger/warning - an "info"/"success" toast is not
  // worth interrupting whatever the user is doing to announce.
  toast.setAttribute('role', variant === 'danger' || variant === 'warning' ? 'alert' : 'status');
  toast.setAttribute('aria-live', variant === 'danger' || variant === 'warning' ? 'assertive' : 'polite');
  if (opts.title) {
    const titleEl = document.createElement('div');
    titleEl.className = 'toast-title';
    titleEl.textContent = opts.title;
    toast.appendChild(titleEl);
  }
  const msgEl = document.createElement('div');
  msgEl.className = 'toast-message';
  msgEl.textContent = message;
  toast.appendChild(msgEl);
  // 506.4: opts.action { label, onClick } - a small button on the toast (a
  // print's "Sent to ..." carries Fix); such a toast stays a little longer.
  if (opts.action && opts.action.label) {
    const act = document.createElement('button');
    act.type = 'button';
    act.className = 'toast-action';
    act.textContent = opts.action.label;
    act.addEventListener('click', (e) => { e.stopPropagation(); dismiss(); opts.action.onClick(); });
    msgEl.appendChild(act);
  }

  container.appendChild(toast);
  requestAnimationFrame(() => toast.classList.add('toast-visible'));

  function dismiss() {
    toast.classList.remove('toast-visible');
    setTimeout(() => toast.remove(), 300);
  }
  // 297.3: opts.onClick - a finished task's toast opens the Tasks panel.
  toast.addEventListener('click', () => { if (opts.onClick) opts.onClick(); dismiss(); });
  setTimeout(dismiss, opts.ms || (opts.action ? 10000 : 5000));
}

// Copy-to-clipboard affordance (Stage 26 P2 UI pass, 2026-07-26) - wraps a
// rendered cell value with a small icon button so a user can copy an
// identifier (SKU, PO number, etc.) here and paste it into a search box
// elsewhere, without adding a new UI framework/library. Kept as one shared
// helper so every table that renders through it behaves identically.
// 234.1: the icon (copy, then a tick once copied) is drawn by .copy-chip::before
// in styles.css, not an inline SVG per chip: a list carries ~200 chips, and
// their svg/rect/path were a third of the screen's elements to style, lay out
// and paint on every switch.

function copyableCell(displayValue, rawValue) {
  const raw = rawValue === undefined || rawValue === null ? '' : String(rawValue);
  // Stage 50/AUD-01: this is the one place every record-list cell in the app
  // renders through (roughly 30 call sites), so it is also the one place a
  // stored value can turn into executable markup if it is trusted instead of
  // escaped - a Vendor-only clerk's saved name reached a Super Admin's
  // browser this way. displayValue is always plain cell text here, never
  // caller-built HTML (checked every call site before making this the
  // choke point), so escaping it unconditionally is safe. Callers that used
  // to pre-escape their own displayValue before calling this now pass the
  // raw value instead - escaping twice would double-encode "&" into
  // "&amp;amp;" and show up wrong on screen.
  if (raw === '') return displayValue === undefined || displayValue === null ? '' : escapeHTMLText(displayValue);
  // 30.5.8: this one helper renders every copy chip in the app - roughly 30
  // per record list - so the accessible name is attached here rather than at
  // any call site. It names the value, not the action: a screen reader
  // announcing "Copy, button" thirty times down a column says nothing about
  // which row it is on. `title` alone is only a last-resort accessible name
  // and several screen readers skip it, so aria-label is what makes these
  // reachable rather than merely hoverable.
  return `<span class="copyable-cell"><span>${escapeHTMLText(displayValue)}</span><button type="button" class="copy-chip" title="Copy" aria-label="Copy ${escapeHTMLText(raw)}" data-copy-value="${encodeURIComponent(raw)}" ${actionAttrs('copyValueToClipboard', [ACTION_ARG_ELEMENT], { stop: true })}></button></span>`;
}

// 234.4: a record list draws its first LIST_FIRST_ROWS rows with the screen
// and the rest the moment they could be wanted: the list scrolls, focus
// reaches the last drawn row, Ctrl+F / Ctrl+P / End / PageDown is pressed,
// the page prints, or the last drawn row comes within 200 px of the window
// (a tall window draws them all at once). Drawing 44-50 rows was nearly all
// of a list's switch time (style, layout and paint, not script). rowHTML
// runs when the rows are drawn, so a tick made meanwhile shows on them.
// Event handlers are delegated by each list, so later rows need no wiring.
const LIST_FIRST_ROWS = 20;
function drawRestOfRows(tbody, rest, rowHTML) {
  if (!tbody || !rest.length) return;
  const ctl = new AbortController();
  let io = null;
  const draw = () => {
    ctl.abort(); io?.disconnect();
    if (tbody.isConnected) tbody.insertAdjacentHTML('beforeend', rest.map(rowHTML).join(''));
  };
  const opt = { capture: true, passive: true, signal: ctl.signal };
  document.addEventListener('scroll', e => { if (!tbody.isConnected) ctl.abort(); else if (e.target === document || e.target.contains?.(tbody)) draw(); }, opt);
  document.addEventListener('keydown', e => {
    if (!tbody.isConnected) ctl.abort();
    else if ((e.ctrlKey || e.metaKey) && /^[fp]$/i.test(e.key) || e.key === 'End' || e.key === 'PageDown') draw();
  }, opt);
  tbody.addEventListener('focusin', e => { if (tbody.lastElementChild?.contains(e.target)) draw(); }, { signal: ctl.signal });
  window.addEventListener('beforeprint', draw, { signal: ctl.signal });
  if ('IntersectionObserver' in window && tbody.lastElementChild) {
    io = new IntersectionObserver(es => { if (es.some(x => x.isIntersecting)) draw(); }, { rootMargin: '0px 0px 200px 0px' });
    io.observe(tbody.lastElementChild);
  } else draw();
}

window.copyValueToClipboard = async function(btn) {
  const value = decodeURIComponent(btn.dataset.copyValue || '');
  if (!value) return;
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(value);
    } else {
      throw new Error('clipboard API unavailable');
    }
  } catch (e) {
    const ta = document.createElement('textarea');
    ta.value = value;
    ta.style.position = 'fixed';
    ta.style.left = '-9999px';
    document.body.appendChild(ta);
    ta.select();
    try { document.execCommand('copy'); } catch (e2) { /* best-effort fallback only */ }
    document.body.removeChild(ta);
  }
  btn.classList.add('copy-chip-done');
  clearTimeout(btn._copyResetTimer);
  btn._copyResetTimer = setTimeout(() => btn.classList.remove('copy-chip-done'), 900);
};

// Page banner (Stage 23) - dismissible bar at the top of a screen container,
// for messages the catalog marks Display Style "Page banner" (its largest
// single category - module/tenant-level blocks like "Financial period
// locked"). Unlike renderErrorPanel above, this doesn't replace the
// container's content - it sits above a screen that otherwise still renders.
function renderPageBanner(container, message, opts = {}) {
  const variant = opts.variant || 'danger';
  const existing = container.querySelector(':scope > .page-banner');
  if (existing) existing.remove();

  const banner = document.createElement('div');
  banner.className = `page-banner page-banner-${variant}`;
  // BLD-038: same reasoning as showToast's role/aria-live above - the one
  // choke point every page-banner-styled API error renders through.
  banner.setAttribute('role', 'alert');
  banner.setAttribute('aria-live', 'assertive');

  const body = document.createElement('span');
  body.className = 'page-banner-body';
  const msgEl = document.createElement('span');
  msgEl.textContent = message;
  body.appendChild(msgEl);
  if (opts.correlationId) {
    // BLD-037: Page banner is this app's single most common error surface
    // (152 of 302 catalog rows) and, unlike a toast, stays on screen until
    // dismissed - the right place for the same support-reference line the
    // modal path (composeErrorLines) shows.
    const ref = document.createElement('span');
    ref.className = 'page-banner-ref';
    ref.textContent = `Ref: ${opts.correlationId}`;
    body.appendChild(ref);
  }
  banner.appendChild(body);

  const closeBtn = document.createElement('button');
  closeBtn.type = 'button';
  closeBtn.className = 'page-banner-close';
  closeBtn.setAttribute('aria-label', 'Dismiss');
  closeBtn.textContent = '×';
  closeBtn.addEventListener('click', () => banner.remove());
  banner.appendChild(closeBtn);

  container.insertBefore(banner, container.firstChild);
}

let state = {
  activeDoctypes: [],
  activeDocFields: [],
  docData: [],
  // BLD-034: the generic doctype-table's real total row count for the
  // current doctype/search (from the list endpoint's X-Total-Count header),
  // separate from docData.length now that docData only ever holds the one
  // page of rows actually fetched. Bespoke workbenches that also stash their
  // own list into docData (GRN, Transfer Order) never set this - harmless,
  // since only renderDocTable's own pagination footer reads it.
  docTotal: 0,
  // Stage 47.10: true when docTotal is the server's estimate (over 10k
  // matches, X-Total-Count-Estimated) - the pager then says "about".
  docTotalEstimated: false,
  prefixConfigs: [],
  approvalRules: [],
  labels: {},
  auditLogs: [],
  systemLogs: [],
  profile: null,
  // 22.6: defaults to "show everything" until the real grant set loads
  // (fetchAndApplyPermissions) - a brief full-menu flash is a better
  // failure mode than a brief empty-sidebar flash, and the server's own
  // checkPermission() is the actual enforcement point regardless of what
  // the sidebar shows.
  // create/update/delete (30.5.7) mirror `doctypes`, which holds read grants.
  // Same "show everything until loaded" default as the rest of this block.
  permissions: { isAdmin: true, doctypes: new Set(), create: new Set(), update: new Set(), delete: new Set(), capabilities: new Set(), loaded: false },
  // Unknown entitlements hide module navigation until the server confirms
  // them. Direct views and the server's moduleGate also fail closed.
  modules: { enabled: null, solePackage: null, loaded: false },
  // Stage 41. setupStatus is "how many records exist per Master record
  // type", loaded once per session from GET /api/v1/setup/status and refreshed
  // whenever a master is created, so any screen can answer "is X set up?"
  // without its own query. byDoctype is empty until loaded; every reader
  // treats "unknown" as "assume it is set up", so a failed/slow load produces
  // no hint rather than a wrong one telling the user to go create records
  // that already exist.
  setupStatus: { byDoctype: {}, loaded: false },
  // The tenant's home country and its phone rule (GET /api/v1/localization).
  // Null until loaded - phone inputs simply stay unrestricted until it lands,
  // which is the safe direction since the server validates regardless.
  localization: null
};

// The screen the app opens on when there is nothing saved to restore. It was
// the Dashboard until the user retired that screen (2026-08-01) - everything
// it showed was derived counts and shortcut tiles into Settings screens -
// then Reports (same reasoning: reachable by every role/tenant, no
// MENU_MODULE_MAP gate) until BLD-033 (2026-09-24). Home is now the
// landing view: like Reports it is reachable by every role and tenant
// (MENU_PERMISSION_MAP marks it `open`, MENU_MODULE_MAP gates it on the
// always-on 'core' module), but unlike the retired Dashboard it links only
// to actual task screens this session can reach, never a Settings/admin
// screen - see renderHomeView's own comment for the full reasoning.
const DEFAULT_VIEW = 'home';

let currentView = DEFAULT_VIEW;
let currentDoctype = '';
// quickCreateReturn (2026-09-22 fix): { forDoctype, view, label } set by
// openSetupDoctype() whenever a "create the missing master" shortcut is
// launched from inside another screen (a typeahead's empty-state "create
// one" link, a setup hint) - renderView never pushes browser history (see
// saveNavState's own comment on that decision), so without this the
// shortcut was a one-way trip: e.g. GRN's Item picker -> create Item -> no
// way back to the GRN workbench. Consumed once, by renderDocTableView's
// "Back to X" button or by a successful save in handleDynamicFormSubmit -
// and invalidated by renderViewContent the moment navigation strays
// anywhere else, so a later, unrelated save can never see a stale target.
let quickCreateReturn = null;
let posCart = []; // { sku, available, qty, salePrice, referencePrice, priceSource, overrideId, unpriced } - Stage 47.2: prices are the server's, not the till's
let posLocation = '';
let posOpenSessionId = ''; // Stage 20.7: '' means no open cashier session at posLocation
const OFFLINE_QUEUE_KEY = 'erp_pos_offline_queue'; // 20.13, see checkoutOnlineOrQueue below
let offlineSyncInFlight = false;

// 21.14: stale-while-revalidate cache, sessionStorage-backed (per-tab,
// cleared on tab close - deliberately not localStorage, which would leak a
// stale list across a login/tenant switch in the same browser profile).
// Read-only GET data only (a doctype's record list, its field metadata) -
// never used for anything that mutates, and every write path already goes
// through apiFetch untouched, so a stale cache is a display lag at worst,
// never a stale write.
const SWR_PREFIX = 'erp_swr_';

function swrCacheGet(key) {
  try {
    const raw = sessionStorage.getItem(SWR_PREFIX + key);
    return raw ? JSON.parse(raw) : null;
  } catch (e) {
    return null;
  }
}

function swrCacheSet(key, data) {
  try {
    sessionStorage.setItem(SWR_PREFIX + key, JSON.stringify(data));
  } catch (e) {
    // sessionStorage full/unavailable (private browsing, quota) - SWR just
    // degrades to "always fetch fresh," no functional loss.
  }
}

// swrFetch(key, fetchFn, onFresh): returns cached data synchronously (or
// null if none cached yet) so the caller can render *something* instantly
// with zero network wait - the "eliminate loading spinners" half of 21.14.
// Always fires fetchFn() in the background regardless of whether cache
// existed; when it resolves, onFresh(data) is called only if the result is
// new/different, so a caller doesn't re-render pointlessly when nothing
// changed. fetchFn returning undefined (a failed/non-ok response) is
// treated as "couldn't revalidate this time" - the stale cache is left in
// place rather than wiped, since showing slightly-stale data beats showing
// nothing on a transient network blip.
function swrFetch(key, fetchFn, onFresh) {
  const cached = swrCacheGet(key);
  (async () => {
    const fresh = await fetchFn();
    if (fresh === undefined) return;
    const freshStr = JSON.stringify(fresh);
    if (!cached || JSON.stringify(cached) !== freshStr) {
      swrCacheSet(key, fresh);
      onFresh(fresh);
    }
  })();
  return cached;
}
let currentSearchQuery = '';
let currentTablePage = 1;
let currentExtensionHookLogId = ''; // which hook's log renderExtensionHookLogView shows
// BLD-034: raised from 10 now that each page is its own server round-trip
// (previously this just sliced an already-fully-fetched <=500-row array in
// the browser, so a small page size cost nothing extra). 50 keeps a dense
// table snappy to render while cutting round-trips ~5x over a 100k+ row
// doctype versus keeping the old page size.
const itemsPerPage = 50;
let bulkSelectedDocIDs = new Set();
// BLD-034: bumped on every doctype-table page/search change and captured by
// each in-flight fetch at request time; a response is only applied if it's
// still the most recent request when it resolves. Guards against a slower
// earlier page-click or keystroke's response landing after a faster later
// one and clobbering it with stale rows - fast Tab+Enter paging or fast
// typing in the search box can otherwise resolve out of order.
let docTableRequestSeq = 0;
let docTableSearchDebounce = null;
let docTableLoading = false;
// 21.9 QA-follow-up: set while the dynamic modal is editing an existing
// record rather than creating a new one - null means "create mode".
let editingDocID = null;
let editingDocVersion = null;

// Selection persistence - so refreshing the browser lands the user back on
// the same view/doctype/search/page instead of always bouncing to DEFAULT_VIEW.
const NAV_STATE_KEY = 'erp_nav_state';

// The link of the screen showing now.
// BLD-034: carries page/search along on a doctype-table screen, so a
// refresh restores where the user actually was, not just which doctype -
// found live while verifying BLD-034's "persistent context" against a
// 250k-row seeded table (a same-tab F5 always looked exactly like a
// fresh deep link before this, since deepLinkForDoctype's own hint/
// "open in new tab" callers never pass page/search and so are
// unaffected - see deepLinkForDoctype's own comment).
function currentScreenLink() {
  if (currentView === 'doctype-table' && currentDoctype) return deepLinkForDoctype(currentDoctype, { page: currentTablePage, search: currentSearchQuery });
  const route = currentViewTab ? `${currentView}:${currentViewTab}` : currentView;
  return deepLinkForView(route, viewQuery.route === route ? viewQuery.query : '');
}

// 431.2: what a screen has open inside it, in its address (#/view/<route>?<query>) - the PIM
// Workbench's item - so a reload keeps it and Back closes it. A screen sets it with
// setViewQuery before renderView (push: opening it is a new history entry); a link (reload,
// Back, a pasted address) sets it before the screen draws, and the screen reads it with
// viewQueryParam. It belongs to one route and is dropped when another one shows.
let viewQuery = { route: '', query: '', push: false };
window.setViewQuery = (route, query, push) => { viewQuery = { route, query: query || '', push: !!push }; };
window.viewQueryParam = (route, name) => (viewQuery.route === route ? new URLSearchParams(viewQuery.query).get(name) || '' : '');

// 493.3: the tab a screen shows inside its page (POS Sale / Return / Advance, E-way bills'
// Required / Pending...) rides in its history entry, under erpTabs, so a reload - F5, or the
// app's own for a new build - opens on the same tab. No entry is added and the address stays.
// screenTab(key, current, allowed) is the tab to draw: this entry's when allowed lists it, else
// current; it records the answer. keepScreenTab(key, tab) records a switch - call it before a
// redraw, or the redraw's screenTab reads the old tab back.
window.keepScreenTab = (key, tab) => {
  try {
    const s = history.state && typeof history.state === 'object' ? history.state : {};
    if (!tab || (s.erpTabs && s.erpTabs[key] === tab)) return;
    history.replaceState({ ...s, erpTabs: { ...(s.erpTabs || {}), [key]: tab } }, '', location.href);
  } catch (_) { /* a sandboxed frame - the tab still switches */ }
};
window.screenTab = (key, current, allowed) => {
  const t = history.state && history.state.erpTabs;
  const kept = t && typeof t[key] === 'string' ? t[key] : '';
  const tab = kept && (!allowed || allowed.includes(kept)) ? kept : current;
  window.keepScreenTab(key, tab);
  return tab;
};

function saveNavState() {
  // Stage 41 / 64.6: mirror the current screen into the address bar (pushState/replaceState, so
  // hashchange does not re-render). A new screen pushes one entry, so browser Back walks screens;
  // paging/search, the first screen after sign-in and a setup detour replace.
  try {
    let target = currentScreenLink();
    // An article's /help/<slug> path outlives the article: leaving Help
    // changed only the hash, so a refresh reopened Help (user, 2026-10-18).
    const leavingHelpPath = currentView !== 'help' && /^\/help(\/|$)/.test(location.pathname);
    if (leavingHelpPath) target = ((state.modules.solePackage && state.modules.solePackage.url_prefix) || '/') + target;
    if (window.location.hash !== target || leavingHelpPath) {
      const screenOf = h => String(h || '').split('?')[0];
      const freshDetour = history.state && history.state.erpSetupDetour &&
        quickCreateReturn && window.location.hash === quickCreateReturn.hash;
      const opened = viewQuery.push && viewQuery.query; // 431.2: a screen opened something inside it
      if ((parseDeepLink() || leavingHelpPath) && !freshDetour && (opened || screenOf(window.location.hash) !== screenOf(target.slice(target.indexOf('#'))))) {
        history.pushState(null, '', target);
      } else {
        history.replaceState(history.state, '', target); // keeps a setup detour's marker (Stage 57.2)
      }
    }
    viewQuery.push = false;
  } catch (e) {
    // file:// or a sandboxed frame - navigation still works, it just isn't
    // addressable. Not worth failing the render over.
  }
  try {
    localStorage.setItem(NAV_STATE_KEY, JSON.stringify({
      view: currentView,
      doctype: currentDoctype,
      searchQuery: currentSearchQuery,
      page: currentTablePage
    }));
  } catch (e) {
    // localStorage unavailable (private browsing quota, etc.) - not fatal,
    // the app just won't restore the last view on next load.
  }
}

function loadNavState() {
  try {
    const raw = localStorage.getItem(NAV_STATE_KEY);
    return raw ? JSON.parse(raw) : null;
  } catch (e) {
    return null;
  }
}

// A refresh keeps the menu and the page scrolled where they were (user,
// 2026-10-18: "It should same height in menu and stay in same page"). Per
// tab (sessionStorage), written as the page unloads; the page's own scroll
// only comes back when the same screen does.
const NAV_SCROLL_KEY = 'erp_nav_scroll';
window.addEventListener('pagehide', () => {
  const menu = document.querySelector('.sidebar-menu');
  const page = document.getElementById('view-root');
  try {
    sessionStorage.setItem(NAV_SCROLL_KEY, JSON.stringify({
      menu: menu ? menu.scrollTop : 0, page: page ? page.scrollTop : 0, hash: location.hash
    }));
  } catch (e) { /* storage off - the refresh just starts at the top */ }
});
function loadNavScroll() {
  try { return JSON.parse(sessionStorage.getItem(NAV_SCROLL_KEY) || 'null'); } catch (e) { return null; }
}
function restoreNavScroll(saved) {
  if (!saved) return;
  const menu = document.querySelector('.sidebar-menu');
  if (menu) menu.scrollTop = saved.menu || 0;
  const page = document.getElementById('view-root');
  if (page && saved.hash === location.hash) page.scrollTop = saved.page || 0;
}
// 152.3: F5 paints back what shell-steady.js saved; the first render keeps it.
let bootSnap = false;
// 391.1: the menu's three boot reads (list types, permissions, modules) land
// one by one, and a pass after each drew a half-known menu: Setup or OMS gone
// for 50-300 ms, then back - the left menu blinked on every F5. While they
// load, the menu keeps the shape F5 painted back (or stays hidden in a new
// tab) and init draws it once, when all three are in.
let menuBootHold = false;
let menuShapeKept = false;
function holdMenuForBoot() {
  menuBootHold = true;
  if (!menuShapeKept) document.querySelector('.sidebar-menu').style.visibility = 'hidden';
}
function paintLastShell() {
  try {
    const s = JSON.parse(sessionStorage.getItem('erp_shell')), root = document.getElementById('view-root');
    if (s.who !== localStorage.getItem('erp_username')) return;
    // 488.1: theme-boot.js painted the copy before the first frame. A release
    // came in between: its stylesheets and copy are the old build's - drop them.
    if (s.build && s.build !== (document.querySelector('script[src*="/app.js"]')?.getAttribute('src') || '')) {
      document.querySelectorAll('link[data-boot-css], [data-boot-copy]').forEach(l => l.remove());
      document.adoptedStyleSheets = document.adoptedStyleSheets.filter(x => !x.erpBoot);
      if (root.hasAttribute('data-boot-snap')) { root.replaceChildren(); root.removeAttribute('data-boot-snap'); root.classList.remove('view-steady'); }
      return;
    }
    const lis = document.querySelectorAll('.sidebar-menu > li');
    if (lis.length === s.li.length) { lis.forEach((li, i) => { li.className = s.li[i]; }); menuShapeKept = true; }
    document.getElementById(s.act)?.classList.add('active');
    if (root.hasAttribute('data-boot-snap')) { root.setAttribute('aria-busy', 'true'); bootSnap = true; }
    else if (s.view && s.hash === location.hash) {
      root.classList.add('view-steady'); root.innerHTML = s.view; root.setAttribute('aria-busy', 'true'); bootSnap = true;
      root.querySelectorAll('[data-snap-style]').forEach(el => { el.style.cssText = el.dataset.snapStyle; el.removeAttribute('data-snap-style'); });
      // shown once its stylesheet is in
      const link = parseDeepLink(), css = link?.kind === 'view' && LAZY_VIEW_MODULES[link.view.split(':')[0]]?.[3];
      if (css) { root.style.visibility = 'hidden'; loadViewStyles(css).then(() => { root.style.visibility = ''; }); }
    }
    restoreNavScroll(loadNavScroll());
  } catch (e) { /* none saved */ }
}

// 158.3: an uncaught error in the app's own scripts goes to the System Log
// (severity BROWSER) instead of waiting for the user to report it. Signed in
// only, five a page, each once; silent and never retried (not apiFetch, whose
// failures show dialogs).
const reportedErrors = new Set();
function reportBrowserError(message, stack, where) {
  try {
    const token = localStorage.getItem('erp_token'), msg = String(message || '').slice(0, 500);
    if (!token || !msg || reportedErrors.has(msg) || reportedErrors.size >= 5) return;
    reportedErrors.add(msg);
    fetch('/api/v1/logs/browser-error', {
      method: 'POST', keepalive: true,
      headers: { 'Content-Type': 'application/json', 'X-Tenant-ID': localStorage.getItem('erp_tenant_id') || 'default', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ message: msg, where, stack: String(stack || '').split(location.origin).join('').slice(0, 4000), screen: location.hash.split('?')[0].slice(0, 80) })
    }).catch(() => {});
  } catch (e) { /* reporting must never raise an error of its own */ }
}
window.addEventListener('error', (e) => {
  // Extensions and other sites' scripts arrive here too, with no file of ours.
  if (!e.filename || !e.filename.startsWith(location.origin + '/')) return;
  reportBrowserError(e.message, e.error?.stack, `${e.filename.slice(location.origin.length).split("?")[0]}:${e.lineno}:${e.colno}`);
});
window.addEventListener('unhandledrejection', (e) => {
  const r = e.reason;
  if (!r || r.name === 'AbortError') return; // a view switch or a timeout, already handled
  reportBrowserError(r.message || String(r), r.stack, '');
});

// API Helper wrapper
// BLD-036: apiFetch had no timeout at all - a hung connection (dead proxy,
// stalled DB, a Wi-Fi drop mid-request) waited forever with no
// distinguishable state from a normal slow response, and once
// guardAgainstDoubleSubmit (below) starts disabling the trigger button for
// the duration of a call, an unbounded wait would leave that button disabled
// forever with no way out. Overridable per call via options.timeoutMs (0
// disables it) for the rare caller that legitimately expects longer.
const DEFAULT_API_TIMEOUT_MS = 30000;

// 47.11.2: one request for identical reads in flight. 47.10.6: last failed read.
const inflightGets = new Map();
// 47.11.2: reads a view makes while it opens are aborted by the next view switch
// (a stale answer never paints over the new screen) and counted against its budget.
let viewAbort = new AbortController(), viewReadsOpen = false, viewReads = 0, viewReadView = '';
const VIEW_READ_BUDGET = { default: 10, 'doctype-table': 12, home: 16, pos: 16, reports: 14 };
function beginViewReads(view) {
  viewAbort.abort(); viewAbort = new AbortController(); inflightGets.clear();
  viewReadsOpen = true; viewReads = 0; viewReadView = view;
}
function endViewReads() { viewReadsOpen = false; }
// 47.11.2: a settled view keeps reading - paging, a filter, a search, a report run. Those reads belong to
// the view and are dropped, quietly, when it is left. Writes never are, nor is anything the shell keeps
// (favourites, the inbox, the catalog): pass keepAcrossViews for a read that must outlive its view.
function isViewBoundRead(url) {
  const path = String(url).split('?')[0];
  if (path.startsWith('/api/v1/reports/run/')) return true;
  const pre = '/api/v1/doc/';
  return path.startsWith(pre) && path.length > pre.length && !path.includes('/', pre.length) && path.slice(pre.length) !== 'UserShortcut';
}
function noteViewRead(url) {
  if (!viewReadsOpen) return;
  const budget = VIEW_READ_BUDGET[viewReadView] || VIEW_READ_BUDGET.default;
  if (++viewReads === budget + 1 && (/^(localhost|127.0.0.1)$/.test(location.hostname) || document.getElementById('environment-banner'))) console.warn(`[view-budget] ${viewReadView}: over ${budget} reads on open`, url);
}
let lastLoadFailure = null;

// Stage 141.4: a burst of refused calls is one message, not one per call.
let rateLimitToastAt = 0;
async function showRateLimitToast(response) {
  if (Date.now() - rateLimitToastAt < 20000) return;
  rateLimitToastAt = Date.now();
  showToast(await getErrorMessage(response, 'Rate limit exceeded. Please throttle your requests.'), { variant: 'warning', title: 'Rate Limit' });
}

// 193: a list the role may not read gets the server's own refusal (GLOBAL-0011)
// here, so a screen's side lookup (channels on PIM Dashboard) leaves no 403 in the log.
function refusedListRead(url) {
  const p = state.permissions;
  if (!p || !p.loaded || p.isAdmin) return null;
  const m = /^\/api\/v1\/doc\/([A-Za-z0-9_]+)(?:\?|$)/.exec(url);
  if (!m || m[1] === 'UserShortcut' || p.doctypes.has(m[1])) return null;
  return new Response(JSON.stringify({ error: 'You do not have permission to perform this action. Please contact your administrator.', code: 'GLOBAL-0011', user_action: 'Contact admin for access.' }), { status: 403, headers: { 'Content-Type': 'application/json' } });
}

// 234.1: counts writes, as each starts and ends. A screen that redraws a list
// from its last copy (Purchase Orders) uses the copy only while this count is
// the one it was fetched under, so no save ever shows an old status.
let apiWriteSeq = 0;

// 297.1: a deploy reaches every open tab by itself - no hard refresh. Every API
// reply names the server's build (X-ERP-Build: VIEW_MODULE_VERSION of the files
// on disk). When it is not this tab's, the tab reloads at a moment that loses
// nothing: a sidebar entry or Back/Forward (the address bar holds the target),
// a tab hidden a minute, or one left alone ten minutes at the top of a screen.
// A plain reload is enough because every file carries the release's ?v=. It
// waits while a write is on its way, a dialog is open, the till has lines, a
// typed field is unsaved, or a screen holds work that outlives a screen change
// (holdUpdateWhile). What sits in localStorage, sessionStorage or IndexedDB
// (offline sales, the session, filters, drafts) survives the reload untouched.
let serverBuild = '';
let writesOpen = 0;
let lastInputAt = Date.now();
let hiddenSince = 0;
let navUpdateArmedAt = 0;
let updateTimer = 0;
const updateHolds = new Map(); // name -> () => true while that screen holds unsaved work
function holdUpdateWhile(name, busy) { updateHolds.set(name, busy); }
// 446.1-446.3: work a screen holds before it is saved (a half-typed PO, a goods
// receipt being keyed in) is kept in this browser, so a reload - F5, a new
// build, a closed tab - draws it again. It goes when the screen saves or
// cancels it, and with Reset. Kept per sign-in: one person never gets another's.
// A screen registers keepWorkOf(name, read) when it draws; read() returns the
// work, null when there is none, or undefined to leave the kept copy alone.
const KEEP_PREFIX = 'erp_keep:';
const keepReaders = new Map(); // name -> { who, read }
let keepTimer = 0;
function keepWho() { return `${localStorage.getItem('erp_tenant_id') || 'default'}:${localStorage.getItem('erp_username') || ''}`; }
function keptWork(name) {
  try { return JSON.parse(localStorage.getItem(`${KEEP_PREFIX}${keepWho()}:${name}`) || 'null'); } catch (_) { return null; }
}
function keepWorkOf(name, read) { keepReaders.set(name, { who: keepWho(), read }); }
function keepWorkNow() {
  clearTimeout(keepTimer);
  if (!localStorage.getItem('erp_token')) return;
  const who = keepWho();
  keepReaders.forEach((r, name) => {
    if (r.who !== who) return; // drawn before a sign-out: not this person's
    let work;
    try { work = r.read(); } catch (_) { return; }
    if (work === undefined) return;
    try {
      if (work === null) localStorage.removeItem(`${KEEP_PREFIX}${who}:${name}`);
      else localStorage.setItem(`${KEEP_PREFIX}${who}:${name}`, JSON.stringify(work));
    } catch (_) { /* storage full or off: the work stays on screen only */ }
  });
}
['input', 'change', 'click', 'keydown'].forEach(t => document.addEventListener(t, () => {
  if (!keepReaders.size) return;
  clearTimeout(keepTimer);
  keepTimer = setTimeout(keepWorkNow, 400);
}, { capture: true, passive: true }));
window.addEventListener('pagehide', keepWorkNow);
document.addEventListener('visibilitychange', () => { if (document.hidden) keepWorkNow(); });
{
  const nativeFetch = window.fetch.bind(window);
  window.fetch = function (input, init) {
    const method = String((init && init.method) || (input && input.method) || 'GET').toUpperCase();
    const write = method !== 'GET' && method !== 'HEAD';
    if (write) writesOpen++;
    const sent = nativeFetch(input, init);
    sent.then(r => { const b = r.headers.get('X-ERP-Build'); if (b) noteServerBuild(b); }, () => {});
    return write ? sent.finally(() => { writesOpen--; }) : sent;
  };
}
function noteServerBuild(build) {
  serverBuild = build;
  if (build !== VIEW_MODULE_VERSION && !updateTimer) updateTimer = setInterval(() => reloadForUpdate('idle'), 30000);
}
// Only fields the user typed into count: a screen sets some by code (the
// till's payment mode, a report's layout picker), and those are not work.
const typedFields = new WeakSet();
function typedUnsaved() {
  return [...document.querySelectorAll('#view-root :is(input, textarea, select), #dynamic-modal :is(input, textarea, select)')].some(f => typedFields.has(f) && (
    f.tagName === 'SELECT' ? [...f.options].some(o => o.selected !== o.defaultSelected)
      : /^(checkbox|radio)$/.test(f.type) ? f.checked !== f.defaultChecked
        : !/^(search|hidden|button|submit|reset)$/.test(f.type) && f.value !== f.defaultValue));
}
function reloadForUpdate(why) {
  if (!serverBuild || serverBuild === VIEW_MODULE_VERSION || writesOpen > 0 || posCart.length || quickCreateReturn) return false;
  for (const busy of updateHolds.values()) { try { if (busy()) return false; } catch { return false; } }
  if (document.querySelector('.modal-overlay.open, .modal-overlay.active, .custom-dialog-backdrop:not(.hidden), dialog[open]')) return false;
  if (why === 'idle') {
    const quiet = document.hidden ? Date.now() - hiddenSince > 60000
      : Date.now() - lastInputAt > 600000 && !document.getElementById('view-root')?.scrollTop;
    if (!quiet || !localStorage.getItem('erp_token') || typedUnsaved()) return false;
  }
  let tried = {};
  try { tried = JSON.parse(sessionStorage.getItem('erp_build_reload') || '{}'); } catch { /* storage off: no record */ }
  if (tried.build === serverBuild && Date.now() - tried.at < 600000) return false; // one try per build each ten minutes
  try { sessionStorage.setItem('erp_build_reload', JSON.stringify({ build: serverBuild, at: Date.now() })); } catch { /* reload anyway */ }
  location.reload();
  return true;
}
['keydown', 'pointerdown', 'input'].forEach(t => document.addEventListener(t, (e) => {
  lastInputAt = Date.now();
  if (t === 'input' && e.isTrusted && e.target instanceof Element) typedFields.add(e.target);
}, { capture: true, passive: true }));
document.addEventListener('visibilitychange', () => {
  if (document.hidden) { hiddenSince = Date.now(); return; }
  // Back after five minutes away: one cheap public call tells the tab the build.
  if (hiddenSince && Date.now() - hiddenSince > 300000) fetch('/api/v1/version', { cache: 'no-store' }).catch(() => {});
  hiddenSince = 0;
});
document.addEventListener('click', (e) => {
  if (!e.target.closest?.('#app-sidebar .menu-item:not(.menu-item-group):not(.submenu-parent)')) return;
  navUpdateArmedAt = Date.now();
  viewQuery = { route: '', query: '', push: false }; // 431.2: a menu entry opens its screen plain
}, true);
// 370.6: a Back/Forward render puts the screen back as it was left
// (shell-steady.js backMemoSave/backMemoApply); shownHash is the address of
// the screen on view now.
let backNavAt = 0;
let shownHash = '';
window.addEventListener('popstate', () => { navUpdateArmedAt = Date.now(); backNavAt = Date.now(); });

// 431.2: each history entry this tab adds carries how many app screens lie behind it
// (erpDepth), whoever adds it (a screen, a txn page, CRM, a setup detour), so the title's
// Back arrow (shortcuts.js) shows only when Back stays in the app. A replace keeps the depth.
(() => {
  const push = history.pushState.bind(history), replace = history.replaceState.bind(history);
  const depth = () => (history.state && history.state.erpDepth) || 0;
  const obj = s => (s && typeof s === 'object' ? s : {});
  history.pushState = (s, t, u) => push({ ...obj(s), erpDepth: depth() + 1 }, t, u);
  history.replaceState = (s, t, u) => replace(depth() && obj(s).erpDepth == null ? { ...obj(s), erpDepth: depth() } : s, t, u);
})();

// 290.3: every read of /api/v1/doc gives each record its version. A save of
// that record whose body still carries it sends it as expected_version, so a
// save over someone else's newer edit is refused (409) instead of silently
// overwriting it (24.10). A body with no version, or with its own
// expected_version, goes as it is. Saves of one record go one at a time, and
// a second save from the same copy asks for the version the first one made.
const docSaveVersions = new Map(); // 'tenant|Doctype/id' -> { base, latest }
const docSaveTurns = new Map();
function docSaveKey(url, method) {
  if (method !== 'POST' && method !== 'PUT' && method !== 'PATCH') return '';
  const m = /^\/api\/v1\/doc\/([A-Za-z0-9_]+)\/([^/?#]+)(?:\?|$)/.exec(url);
  return m ? `${localStorage.getItem('erp_tenant_id') || 'default'}|${m[1]}/${m[2]}` : '';
}
async function saveDocWithVersion(key, url, options) {
  let body = options.body;
  let base = null;
  if (typeof body === 'string' && body.charAt(0) === '{') {
    try {
      const doc = JSON.parse(body);
      if (doc && doc.expected_version === undefined && typeof doc.version === 'number') {
        base = doc.version;
        const own = docSaveVersions.get(key);
        doc.expected_version = own && own.base === base ? own.latest : base;
        body = JSON.stringify(doc);
      }
    } catch { /* not JSON: sent as it is */ }
  }
  const response = await apiFetchOnce(url, body === options.body ? options : { ...options, body });
  if (base !== null && response && response.ok) {
    try {
      const out = await response.clone().json();
      if (typeof out.version === 'number') docSaveVersions.set(key, { base, latest: out.version });
    } catch { /* no version back: the next save sends its own */ }
  }
  return response;
}
function saveDocInTurn(key, url, options) {
  const run = (docSaveTurns.get(key) || Promise.resolve()).then(() => saveDocWithVersion(key, url, options));
  const settled = run.catch(() => {});
  docSaveTurns.set(key, settled);
  settled.then(() => { if (docSaveTurns.get(key) === settled) docSaveTurns.delete(key); });
  return run;
}

async function apiFetch(url, options = {}) {
  if (options.method && options.method !== 'GET') {
    apiWriteSeq++;
    const saveKey = docSaveKey(url, options.method);
    try { return await (saveKey ? saveDocInTurn(saveKey, url, options) : apiFetchOnce(url, options)); } finally { apiWriteSeq++; }
  }
  if (options.body || options.signal) return apiFetchOnce(url, options);
  const refused = refusedListRead(url);
  if (refused) return refused;
  const key = url + '|' + JSON.stringify(options.headers || {});
  let pending = inflightGets.get(key);
  if (!pending) {
    pending = apiFetchOnce(url, options).finally(() => { if (inflightGets.get(key) === pending) inflightGets.delete(key); });
    inflightGets.set(key, pending);
  }
  const response = await pending;
  return response && response.clone();
}

// Stage 49.4.7a: apiFetch's commandKey option names a money / stock command
// (a journal voucher, a payroll run...). The call carries an Idempotency-Key;
// the same call sent again after no answer (a timeout, a dropped line) reuses
// it, so the server answers the first result instead of posting twice. Any
// answer but "still being processed" retires the key.
const pendingCommandKeys = new Map();
function commandKeyFor(scope, url, body) {
  let sig = `${url}|`;
  if (typeof body === 'string') {
    try { const o = JSON.parse(body); if (o && typeof o === 'object') delete o.idempotency_key; sig += JSON.stringify(o); } catch { sig += body; }
  }
  const held = pendingCommandKeys.get(scope);
  if (held && held.sig === sig) return held.key;
  const key = globalThis.crypto?.randomUUID?.() || `${Date.now()}-${Math.random().toString(36).slice(2)}`;
  pendingCommandKeys.set(scope, { sig, key });
  return key;
}

// 49.12.3: a strip while an administrator has the business read-only. It
// never takes a click (pointer-events: none), so it cannot cover a button.
function setReadOnlyBanner(on) {
  let strip = document.getElementById('read-only-banner');
  if (!on) { if (strip) strip.remove(); return; }
  if (strip) return;
  strip = document.createElement('div');
  strip.id = 'read-only-banner';
  strip.setAttribute('role', 'status');
  strip.textContent = 'Read-only · changes paused';
  document.body.appendChild(strip);
}

// 297.6: a call cut by a dropped line (slow or patchy internet) is sent again
// after 1, 2, 4 and 8 s - while the browser says it is offline, as soon as the
// line is back - with a strip saying so. Only what is safe to send twice is: a
// read, or a write with a command key, which the server answers once
// (49.4.7a). Any other write is never resent; its effect is unknown.
const NET_RETRY_WAITS = [1000, 2000, 4000, 8000];
let netWaiting = 0;
function setNetRetryStrip(on) {
  let strip = document.getElementById('net-retry-strip');
  if (!on) { if (strip) strip.remove(); return; }
  if (strip) return;
  strip = document.createElement('div');
  strip.id = 'net-retry-strip';
  strip.setAttribute('role', 'status');
  strip.textContent = 'Connection lost · retrying';
  document.body.appendChild(strip);
}
function waitForLine(ms, signal) {
  return new Promise(resolve => {
    let timer = 0;
    const done = go => { clearTimeout(timer); removeEventListener('online', onOnline); signal?.removeEventListener('abort', onAbort); resolve(go); };
    const onOnline = () => done(true);
    const onAbort = () => done(false);
    if (signal?.aborted) return resolve(false);
    signal?.addEventListener('abort', onAbort);
    if (!navigator.onLine) addEventListener('online', onOnline);
    timer = setTimeout(() => done(true), navigator.onLine ? ms : Math.max(ms, 30000));
  });
}
// 451.2: a call the per-minute limit refused waits here, with a quiet strip
// of its own (an answer to another call must not take it away).
let limitWaiting = 0;
function setBusyStrip(on) {
  let strip = document.getElementById('busy-strip');
  if (!on) { if (strip) strip.remove(); return; }
  if (strip) return;
  strip = document.createElement('div');
  strip.id = 'busy-strip';
  strip.setAttribute('role', 'status');
  strip.textContent = 'Busy · continuing';
  document.body.appendChild(strip);
}
function waitOrAbort(ms, signal) {
  return new Promise(resolve => {
    if (signal?.aborted) return resolve(false);
    const onAbort = () => { clearTimeout(timer); resolve(false); };
    const timer = setTimeout(() => { signal?.removeEventListener('abort', onAbort); resolve(true); }, ms);
    signal?.addEventListener('abort', onAbort, { once: true });
  });
}

async function apiFetchOnce(url, options = {}, limitTry = 0, netTry = 0) {
  const token = localStorage.getItem('erp_token');
  const isRead = !options.method || options.method === 'GET';
  const tenantID = localStorage.getItem('erp_tenant_id') || 'default';

  const headers = {
    'Content-Type': 'application/json',
    'X-Tenant-ID': tenantID,
    ...options.headers
  };

  if (token) {
    headers['Authorization'] = `Bearer ${token}`;
  }
  if (options.commandKey) headers['Idempotency-Key'] = commandKeyFor(options.commandKey, url, options.body);

  const timeoutMs = options.timeoutMs === 0 ? 0 : (options.timeoutMs || DEFAULT_API_TIMEOUT_MS);
  const controller = options.signal ? null : new AbortController();
  const timeoutId = controller && timeoutMs > 0 ? setTimeout(() => controller.abort(), timeoutMs) : null;
  const viewSignal = controller && isRead && !options.keepAcrossViews && (viewReadsOpen || isViewBoundRead(url)) ? viewAbort.signal : null;
  const onViewAbort = () => controller.abort();
  if (viewSignal) { if (!netTry) noteViewRead(url); viewSignal.addEventListener('abort', onViewAbort); }

  let response;
  try {
    response = await fetch(url, {
      ...options,
      headers,
      signal: options.signal || (controller ? controller.signal : undefined)
    });
  } catch (err) {
    if (viewSignal && viewSignal.aborted) return null; // the view is gone
    // 297.6: a dropped line - not a timeout, not a cancel - on a call that is safe to send twice.
    if (err.name !== 'AbortError' && (isRead || options.commandKey) && netTry < NET_RETRY_WAITS.length) {
      netWaiting++;
      setNetRetryStrip(true);
      const go = await waitForLine(NET_RETRY_WAITS[netTry], viewSignal || options.signal);
      netWaiting--;
      if (go) return apiFetchOnce(url, options, limitTry, netTry + 1);
      if (!netWaiting) setNetRetryStrip(false);
      return null; // the view is gone
    }
    if (!netWaiting) setNetRetryStrip(false);
    if (isRead) lastLoadFailure = { status: 0, at: Date.now() };
    if (timeoutId && err.name === 'AbortError') {
      // A mutating call's server-side effect is genuinely unknown once the
      // client gives up waiting - never claim "nothing was changed" here.
      const isMutating = !!options.method && options.method !== 'GET';
      await showCustomAlert(isMutating
        ? 'The request timed out waiting for a response. If this was a save, refresh and check whether it went through before trying again.'
        : 'The request timed out. Please check your connection and try again.', 'Request Timed Out');
    } else {
      await showCustomAlert('Unable to reach the server. Please check your connection and try again.', 'Connection Error');
    }
    return null;
  } finally {
    if (timeoutId) clearTimeout(timeoutId);
    if (viewSignal) viewSignal.removeEventListener('abort', onViewAbort);
  }
  setNetRetryStrip(false); // an answer came: the line is back
  if (options.commandKey && response.status !== 409) pendingCommandKeys.delete(options.commandKey);

  if (response.status === 401) {
    logout(await getErrorMessage(response, 'Session expired. Please log in again.'));
    return null;
  }
  // Stage 57.17: the server refuses everything but setting a new password
  // while the account is on one an administrator issued.
  if (response.status === 403 && response.headers.get('X-Password-Change-Required') === '1') {
    showPasswordChangeScreen();
    return null;
  }
  if (response.status === 429) {
    // 47.11.2, 451.2: the per-minute limit refuses a call before anything runs
    // and says how long to wait (Retry-After), so the call - a read or a save -
    // is waited out quietly and sent again while its screen is open: a user is
    // never stopped or told about the app's own limit. At most two waits, then
    // the message. A 429 without Retry-After is a handler's own and is shown.
    const wait = Number(response.headers.get('Retry-After')) || 0;
    if (wait > 0 && wait <= 65 && limitTry < 2) {
      limitWaiting++;
      setBusyStrip(true);
      const go = await waitOrAbort(wait * 1000, viewSignal || options.signal);
      if (!--limitWaiting) setBusyStrip(false);
      if (go) return apiFetchOnce(url, options, limitTry + 1, netTry);
      return null; // the view is gone
    }
    await showRateLimitToast(response);
    return null;
  }
  if (!response.ok && isRead) lastLoadFailure = { status: response.status, at: Date.now() };
  // 49.12.3: read-only mode - the server says on every answer; the banner follows.
  const readOnly = response.headers.get('X-Read-Only');
  if (readOnly) setReadOnlyBanner(readOnly === '1');
  else if (response.headers.get('X-Refused') === 'READ_ONLY') setReadOnlyBanner(true);
  // Stage 139: a saved write, for shortcuts.js's after-save bar.
  if (!isRead && response.ok) dispatchEvent(new CustomEvent('erp:write', { detail: { url, method: options.method, response } }));

  return response;
}

// apiUpload (Stage 15.2): apiFetch always forces 'Content-Type':
// 'application/json', which breaks a multipart/form-data upload (the
// browser needs to set that header itself, with the boundary parameter).
// This duplicates apiFetch's auth/tenant/401/429 handling but omits
// Content-Type entirely so fetch can set it correctly for FormData bodies.
// BLD-036: same timeout reasoning as apiFetch above, but a longer default -
// this carries file/CSV uploads, which legitimately take longer than a plain
// JSON call.
const DEFAULT_UPLOAD_TIMEOUT_MS = 90000;

async function apiUpload(url, formData, timeoutMs = DEFAULT_UPLOAD_TIMEOUT_MS) {
  const token = localStorage.getItem('erp_token');
  const tenantID = localStorage.getItem('erp_tenant_id') || 'default';
  const headers = { 'X-Tenant-ID': tenantID };
  if (token) headers['Authorization'] = `Bearer ${token}`;

  const controller = timeoutMs > 0 ? new AbortController() : null;
  const timeoutId = controller ? setTimeout(() => controller.abort(), timeoutMs) : null;

  let response;
  try {
    response = await fetch(url, { method: 'POST', headers, body: formData, signal: controller ? controller.signal : undefined });
  } catch (err) {
    if (controller && err.name === 'AbortError') {
      await showCustomAlert('The upload timed out waiting for a response. Check whether the import/upload went through before trying again.', 'Request Timed Out');
    } else {
      await showCustomAlert('Unable to reach the server. Please check your connection and try again.', 'Connection Error');
    }
    return null;
  } finally {
    if (timeoutId) clearTimeout(timeoutId);
  }
  if (response.status === 401) {
    logout(await getErrorMessage(response, 'Session expired. Please log in again.'));
    return null;
  }
  // Stage 57.17: the server refuses everything but setting a new password
  // while the account is on one an administrator issued.
  if (response.status === 403 && response.headers.get('X-Password-Change-Required') === '1') {
    showPasswordChangeScreen();
    return null;
  }
  if (response.status === 429) {
    await showRateLimitToast(response);
    return null;
  }
  return response;
}

// Server-issued document number placeholder (Stage 30.6). Every transaction
// create screen used to ask the maker to type the document number, which was
// then sent as the document id - so two makers picking the same number meant
// the second save silently overwrote the first, and nothing stopped a typo or
// an out-of-order number entering the books. The number now comes from the
// tenant's Prefix Configs series, under a row lock, on save.
//
// The field is kept (rather than removed) so the form still reads the same and
// the maker can see which series the number will come from before committing.
// It renders read-only with a placeholder, matching the convention the generic
// record form already used for PurchaseRequisition's code field.
function autoNumberField(label, seriesKey, width = '180px') {
  return `
    <div class="form-group s-50435f">
      <label class="form-label">${label}</label>
      <input type="text" class="form-input" data-css="width: ${width};" readonly tabindex="-1"
             placeholder="Auto (${seriesKey} series)"
             title="Issued automatically from the ${seriesKey} series when you save. Administrators set the format under Prefix Configurations.">
    </div>
  `;
}

// employeePickerField / attachEmployeePicker are shared core: view-hr.js and view-expenses.js
// both use them, and ES-module chunks cannot see each other's top level (47.8.2).
function employeePickerField(id, width = '200px') {
  return `
      <div class="form-group s-50435f">
        <label class="form-label" for="${id}">Employee</label>
        <input type="text" id="${id}" class="form-input" data-css="width: ${width};"
               placeholder="Search, or click to browse" autocomplete="off">
      </div>`;
}

function attachEmployeePicker(id) {
  attachLinkTypeahead(document.getElementById(id), 'Employee');
}

// Reusable master-data autosuggest (Stage 18.2): search-as-you-type over
// GET /api/v1/doc/{doctype}?q= on a plain <input>. Additive only - the box
// stays free text; nothing validates or blocks a value (Stage 17.9's call).
function attachTypeahead(inputEl, doctype, opts = {}) {
  const valueFields = opts.valueFields || ['code', 'name', 'id'];
  // Stage 118.3 (the user: "No code need to show any where"): the name alone;
  // openMenu adds the code only where two rows share a name.
  const labelFn = opts.labelFn || (doc => doc.name || doc.code || doc.id || '');
  const limit = opts.limit || 8;
  // Opt-in, off by default (Stage 30.5.8): groupBy - a heading per distinct
  // value of that field, first-appearance order (Location: shop / warehouse /
  // HO); showAllOnFocus - an empty box opens on the list, browsable like the
  // <select> it replaced.
  const groupBy = opts.groupBy || null;
  const showAllOnFocus = !!opts.showAllOnFocus;
  const browseLimit = opts.browseLimit || 50;

  let menu = null;
  let items = [];
  let activeIndex = -1;
  let debounceTimer = null;
  let requestSeq = 0;
  let resultsCapped = false;
  let createFor = ''; // 303.1: the typed text a "+ Create" row under the results offers ('' = none)

  function onDocMouseDown(e) {
    if (menu && !menu.contains(e.target) && e.target !== inputEl) closeMenu();
  }

  function removeMenuElement() {
    if (menu) { menu.remove(); menu = null; }
    document.removeEventListener('mousedown', onDocMouseDown, true);
    window.removeEventListener('scroll', placeMenu, true);
    window.removeEventListener('resize', placeMenu);
    cancelAnimationFrame(trackFrame);
    trackFrame = 0;
  }

  // While a list is open, follow its box through layout shifts too (a banner
  // or preview above it changing height), not only scroll/resize - checked
  // once per frame, and only while a list is open.
  let trackFrame = 0;
  let trackedAt = '';
  function trackBox() {
    if (!menu) { trackFrame = 0; return; }
    const r = inputEl.getBoundingClientRect();
    const at = `${r.top},${r.left}`;
    if (at !== trackedAt) { trackedAt = at; placeMenu(); }
    trackFrame = requestAnimationFrame(trackBox);
  }

  // placeMenu (Stage 57): opens upward when there is no room below, keeps clear
  // of the fixed environment banner, follows its box on scroll and closes when
  // the box leaves the screen (a stale fixed position put rows under the banner).
  function placeMenu(e) {
    if (!menu) return;
    if (e && e.type === 'scroll' && e.target && menu.contains(e.target)) return;
    const rect = inputEl.getBoundingClientRect();
    const banner = document.getElementById('environment-banner');
    const topLimit = (banner ? banner.getBoundingClientRect().bottom : 0) + 4;
    if (rect.bottom < topLimit || rect.top > window.innerHeight) { closeMenu(); return; }
    menu.style.left = `${Math.max(4, Math.min(rect.left, window.innerWidth - menu.offsetWidth - 4))}px`;
    const below = window.innerHeight - rect.bottom - 8;
    const above = rect.top - topLimit - 4;
    const natural = Math.min(menu.scrollHeight, 220);
    const openUp = below < natural && above > below;
    const room = Math.max(80, openUp ? above : below);
    menu.style.maxHeight = `${Math.min(220, room)}px`;
    const h = Math.min(natural, room);
    menu.style.top = `${openUp ? Math.max(topLimit, rect.top - h - 4) : rect.bottom + 4}px`;
  }

  function closeMenu() {
    removeMenuElement();
    items = [];
    activeIndex = -1;
    resultsCapped = false;
    createFor = '';
  }

  // Stage 57.2: create the record here, seeded with the typed text. The menu
  // is a child of <body>: torn down before the dialog opens, or it is left
  // floating over it. Committed through pick(), so a field storing something
  // other than the code (valueFields - the HSN number) gets the right value.
  // opts.onCreate: the screen's own create form (the till's phone-first customer, 85.C6).
  function startCreate(typed) {
    closeMenu();
    (opts.onCreate ? opts.onCreate(typed) : openQuickCreate(doctype, typed)).then(doc => { if (doc && inputEl.isConnected) pick(doc); });
  }

  function pick(doc) {
    let val = '';
    for (const f of valueFields) {
      if (doc[f] !== undefined && doc[f] !== null && doc[f] !== '') { val = doc[f]; break; }
    }
    // Stage 41: opts.onPick lets a caller take over what a selection means,
    // for the one case the valueFields list cannot express - a control whose
    // VISIBLE value and whose STORED value are different fields of the same
    // record (the POS location box shows "Bandra Flagship", the request sends
    // "BKC01"). Everything else is unaffected: with no onPick this behaves
    // exactly as before.
    if (typeof opts.onPick === 'function') {
      closeMenu();
      opts.onPick(doc, val);
      inputEl.focus();
      return;
    }
    // Stage 57.1: a name-display field shows the record's name and keeps the
    // code as its value - see installNameDisplay.
    if (inputEl._nameDisplay) inputEl._nameDisplay.commit(doc, val);
    else inputEl.value = val;
    closeMenu();
    inputEl.dispatchEvent(new Event('change', { bubbles: true }));
    inputEl.focus();
  }

  function highlight(idx) {
    if (!menu) return;
    const rows = menu.querySelectorAll('.typeahead-item');
    rows.forEach(r => r.classList.remove('active'));
    if (idx >= 0 && rows[idx]) {
      rows[idx].classList.add('active');
      rows[idx].scrollIntoView({ block: 'nearest' });
    }
    activeIndex = idx;
  }

  function openMenu() {
    removeMenuElement();
    activeIndex = -1;
    if (inputEl.readOnly || inputEl.disabled) return; // a frozen box offers no list (118.2)
    // Stage 30.5.1: zero matches used to close the menu silently, which is
    // indistinguishable from "the search hasn't run yet". Show a dead-end
    // row that names the record type and links to where one is created -
    // the same affordance an empty <select> now gets, for the other picker
    // control. Deliberately not selectable: it isn't a value.
    const isEmpty = items.length === 0;
    menu = document.createElement('div');
    menu.className = 'typeahead-menu';
    const rect = inputEl.getBoundingClientRect();
    menu.style.left = `${rect.left}px`;
    menu.style.top = `${rect.bottom + 4}px`;
    menu.style.width = `${Math.min(Math.max(rect.width, opts.menuWidth || 180), window.innerWidth - 8)}px`; // 410.4: opts.menuWidth for long rows
    if (isEmpty) {
      const row = document.createElement('div');
      row.className = 'typeahead-item typeahead-item-empty';
      // Stage 57.2: create it here, seeded with the typed text (fallback: full form).
      const typed = typedTextOf(inputEl).trim();
      const label = getDoctypeLabel(doctype), h = escapeHTMLText(label);
      // 410.4: a picker with its own list says why it is empty (opts.emptyText).
      const emptyText = typeof opts.emptyText === 'function' ? opts.emptyText() : opts.emptyText;
      if (emptyText) {
        row.textContent = emptyText;
      } else if (opts.noQuickCreate) {
        row.innerHTML = `No matching ${h}`;
      } else if (!canCreateDoctype(doctype)) {
        row.innerHTML = `No matching ${h}. ${SETUP_MSG.missingNoAccess(h).replace(/^No [^.]*\. /, '')}`;
      } else {
        row.innerHTML = `No matching ${h}<a href="#" class="empty-state-link typeahead-create"></a>`;
        row.querySelector('a').textContent = typed ? `+ Create “${typed}”` : `+ Create a new ${label}`;
        row.querySelector('a').addEventListener('mousedown', (e) => { e.preventDefault(); startCreate(typed); });
      }
      menu.appendChild(row);
      document.body.appendChild(menu);
      document.addEventListener('mousedown', onDocMouseDown, true);
      placeMenu();
      window.addEventListener('scroll', placeMenu, true);
      window.addEventListener('resize', placeMenu); if (!trackFrame) { trackedAt = ''; trackFrame = requestAnimationFrame(trackBox); }
      return;
    }
    // Grouping reorders `items` itself rather than only reordering the DOM,
    // because highlight()/pick() address rows by index into `items` - the two
    // orders have to stay identical or the arrow keys select the wrong record.
    if (groupBy) items = groupItemsBy(items, groupBy);
    let lastGroup = null;
    const seen = {};
    items.forEach(d => { const l = labelFn(d); seen[l] = (seen[l] || 0) + 1; });
    // 380.1: an Item row says which design it is - "imported necklace set ·
    // D00008" - so a search by Design No echoes it. The design's code shows at
    // once; its own Design No replaces it when /items/describe answers.
    const itemMenu = doctype === 'Item' && typeof opts.source !== 'function';
    const designOf = d => (itemMenu ? String(d.design_no || d.family || d.parent_product_code || '') : '');
    const rowText = (doc, design) => {
      const l = labelFn(doc);
      const named = design && !l.includes(design) ? `${l} · ${design}` : l;
      return seen[l] > 1 && (doc.code || doc.id) !== l && (doc.code || doc.id) !== design ? `${named} — ${doc.code || doc.id}` : named;
    };
    const rowEls = [];
    items.forEach((doc) => {
      if (groupBy) {
        const g = groupValue(doc, groupBy);
        if (g !== lastGroup) {
          lastGroup = g;
          if (g) {
            const heading = document.createElement('div');
            heading.className = 'typeahead-group';
            heading.textContent = g;
            menu.appendChild(heading);
          }
        }
      }
      const row = document.createElement('div');
      row.className = 'typeahead-item';
      row.textContent = rowText(doc, designOf(doc));
      rowEls.push(row);
      if (opts.titleFn) row.title = opts.titleFn(doc) || ''; // Stage 66
      row.addEventListener('mousedown', (e) => { e.preventDefault(); pick(doc); });
      menu.appendChild(row);
    });
    // 303.1 (the user: "Not alllowing me to create new product type"): "Tikka"
    // found only "maang tikka", and the create link above shows only when
    // nothing matches - so a new name close to an old one could not be made.
    // When no row is the typed text itself (name or code), a create row
    // follows the results. It is the last .typeahead-item, at index
    // items.length, so the arrow keys and Enter reach it too. Masters only:
    // a lookup of a transaction (a GRN's PO) is not where one is made.
    const typed = typedTextOf(inputEl).trim();
    const t = typed.toLowerCase();
    const master = (state.activeDoctypes || []).some(d => d.name === doctype && d.document_type === 'Master');
    // 380.1: a Design No that matched is found, not new - no create row for it.
    const isTyped = v => v !== undefined && v !== null && String(v).trim().toLowerCase() === t;
    let createRow = null;
    if (t && master && typeof opts.source !== 'function' && !opts.noQuickCreate && canCreateDoctype(doctype) &&
        !items.some(d => [labelFn(d), d.code, d.name, d.id, designOf(d)].some(isTyped))) {
      createFor = typed;
      const row = createRow = document.createElement('div');
      row.className = 'typeahead-item typeahead-item-create';
      row.textContent = `+ Create “${typed}”`;
      row.addEventListener('mousedown', (e) => { e.preventDefault(); startCreate(typed); });
      menu.appendChild(row);
    }
    if (itemMenu && items.length) {
      const shown = menu;
      itemIdentities(items.map(d => d.code || d.id).filter(Boolean)).then(ids => {
        if (menu !== shown) return; // a newer search redrew the list
        let matched = false;
        items.forEach((doc, i) => {
          const design = (ids.get(doc.code || doc.id) || {}).design_no;
          if (!design || !rowEls[i]) return;
          rowEls[i].textContent = rowText(doc, design);
          matched = matched || isTyped(design);
        });
        if (matched && createRow) {
          createRow.remove();
          createFor = '';
          if (activeIndex >= items.length) highlight(-1);
        }
      }).catch(() => {});
    }
    // A browse that filled its page looks identical to a browse that returned
    // everything, so a user replacing a <select> with this could reasonably
    // conclude the tenant has 50 employees. Say so instead. Not a
    // .typeahead-item, so it stays outside the keyboard-navigable index.
    if (resultsCapped) {
      const note = document.createElement('div');
      note.className = 'typeahead-note';
      note.textContent = `Showing the first ${items.length} — type to search the rest.`;
      menu.appendChild(note);
    }
    document.body.appendChild(menu);
    document.addEventListener('mousedown', onDocMouseDown, true);
    placeMenu();
    window.addEventListener('scroll', placeMenu, true);
    window.addEventListener('resize', placeMenu); if (!trackFrame) { trackedAt = ''; trackFrame = requestAnimationFrame(trackBox); }
  }

  // Stage 53.3: opts.filters narrows the picker with field=value filters (off by default).
  // Stage 127.7: searches identity fields only (q_fields=@identity); opts.anyField searches every field.
  // Ask 371.2: an Item box searches like the till (q_by=all, 363.3) - every
  // word must match across Design No, Design ID, Combination ID, barcode, name
  // and attribute values, so "D00008 red 7" works in any item box.
  const typeaheadFilters = { ...(opts.filters || {}) };
  if (doctype === 'Item' && !typeaheadFilters.q_by && !opts.anyField && typeof opts.source !== 'function') {
    delete typeaheadFilters.q_fields;
    typeaheadFilters.q_by = 'all';
  }
  if (!typeaheadFilters.q_fields && !typeaheadFilters.q_by && !opts.anyField && typeof opts.source !== 'function') typeaheadFilters.q_fields = '@identity';
  const filterParams = Object.entries(typeaheadFilters)
    .map(([k, v]) => `&${encodeURIComponent(k)}=${encodeURIComponent(v)}`)
    .join('');

  // Stage 66: opts.source(q, { browse }) -> rows (or null) replaces the record search.
  async function search(q, { browse = false } = {}) {
    const seq = ++requestSeq;
    if (!q && !browse) { closeMenu(); return; }
    const pageSize = browse ? browseLimit : limit;
    let rows;
    if (typeof opts.source === 'function') {
      rows = await opts.source(q, { browse });
      if (seq !== requestSeq) return;
      if (!rows) { closeMenu(); return; }
    } else {
      const res = await apiFetch(`/api/v1/doc/${doctype}?q=${encodeURIComponent(q)}&limit=${pageSize}${filterParams}`);
      if (seq !== requestSeq) return; // a newer keystroke's request already superseded this one
      if (!res || !res.ok) { closeMenu(); return; }
      rows = await res.json();
      if (seq !== requestSeq) return;
    }
    // 55.0F: the form closed while this was in flight - no stray list.
    if (!inputEl.getClientRects().length) { closeMenu(); return; }
    items = rows;
    resultsCapped = !opts.source && browse && items.length >= pageSize;
    openMenu();
  }

  inputEl.setAttribute('autocomplete', 'off');
  inputEl.dataset.ta = '1'; // Stage 150: a picker
  // 2026-10-10: a screen that switches the record type a box searches (Sticker
  // Printing's Module: GRN / Transfer Order) attaches again. That stacked a
  // second picker on the box - the first kept searching the old type, and its
  // menu sat over the new one. Re-attaching now replaces the earlier picker.
  inputEl._typeaheadListeners?.abort();
  const listeners = new AbortController();
  inputEl._typeaheadListeners = listeners;
  listeners.signal.addEventListener('abort', () => { clearTimeout(debounceTimer); closeMenu(); });
  inputEl.addEventListener('input', () => {
    clearTimeout(debounceTimer);
    // What the user typed - on a name-display field .value is the committed
    // code, which is not what they are searching for.
    const q = typedTextOf(inputEl).trim();
    // 66.10: a browsable box emptied to choose again shows the list again.
    debounceTimer = setTimeout(() => search(q, { browse: showAllOnFocus && !q }), 250);
  }, { signal: listeners.signal });
  if (showAllOnFocus) {
    // 66.10: a click is asking for the choices, so a box that already holds
    // one (Edit Item's HSN) opens on the list too - as its <select> did.
    // 130.2: an empty box already focused (list closed) opens on a click too.
    let focusedAt = 0;
    inputEl.addEventListener('click', () => {
      if (menu || (!inputEl.value.trim() && Date.now() - focusedAt < 500)) return;
      clearTimeout(debounceTimer);
      search('', { browse: true });
    }, { signal: listeners.signal });
    inputEl.addEventListener('focus', () => {
      // Only the empty case browses. Focusing a field that already holds a
      // value (tabbing back through a half-filled form, or the focus()
      // pick() itself performs) must not blow the picked value's menu open
      // again over the top of the next field.
      if (inputEl.value.trim()) return;
      focusedAt = Date.now();
      clearTimeout(debounceTimer);
      search('', { browse: true });
    }, { signal: listeners.signal });
  }
  inputEl.addEventListener('keydown', (e) => {
    // 267.2: Escape also cancels a list still waiting to open (scanner Enter).
    if (e.key === 'Escape') { clearTimeout(debounceTimer); requestSeq++; }
    if (!menu) return;
    // 382.1: the "No matching" row closes on Escape, and on Enter, which goes
    // on to the screen's own handler (the till's Mobile box looks the number up).
    if (items.length === 0) {
      if (e.key === 'Escape') { e.stopPropagation(); closeMenu(); }
      else if (e.key === 'Enter') closeMenu();
      return;
    }
    if (e.key === 'ArrowDown') { e.preventDefault(); highlight(Math.min(activeIndex + 1, items.length - (createFor ? 0 : 1))); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); highlight(Math.max(activeIndex - 1, 0)); }
    else if (e.key === 'Enter') {
      if (activeIndex >= 0) {
        e.preventDefault();
        // A screen-specific Enter handler (e.g. POS's scan-to-add) may also
        // be registered on this same input - stop it from also firing when
        // a suggestion is being picked instead. Only works if this listener
        // was attached before that one, so attachLinkTypeahead() call sites
        // that share Enter with another handler must run first.
        e.stopImmediatePropagation();
        if (activeIndex === items.length) startCreate(createFor); // 303.1: the create row
        else pick(items[activeIndex]);
      }
    }
    // Escape closes the list only - not the form it sits in (55.0F).
    else if (e.key === 'Escape') { e.stopPropagation(); closeMenu(); }
  }, { signal: listeners.signal });
}

// Grouping support for attachTypeahead's `groupBy` (Stage 30.5.8).
// Kept out of the closure so both halves - the bucketing and the
// "has the heading changed?" test - read the field the same way; a doc
// whose group field is missing, null or "" is one ungrouped bucket that
// sorts last and renders with no heading, rather than a heading reading
// "undefined".
function groupValue(doc, field) {
  const v = doc ? doc[field] : undefined;
  return (v === undefined || v === null || v === '') ? '' : String(v);
}

function groupItemsBy(docs, field) {
  const order = [];
  const buckets = new Map();
  docs.forEach(doc => {
    const key = groupValue(doc, field);
    if (!buckets.has(key)) { buckets.set(key, []); order.push(key); }
    buckets.get(key).push(doc);
  });
  const named = order.filter(k => k !== '');
  const unnamed = order.filter(k => k === '');
  return named.concat(unnamed).reduce((acc, k) => acc.concat(buckets.get(k)), []);
}

// 30.5.8: per-doctype picker defaults, applied by attachLinkTypeahead() on every screen.
// Presentation only; a doctype missing here takes the plain default.
const TYPEAHEAD_DOCTYPE_OPTS = {
  // 103 records across Store / Warehouse / HO. A flat list of eight codes
  // gave no way to tell a shop from a warehouse.
  //
  // The name only (Stage 118.3); a location with no name shows its code.
  Location: { groupBy: 'type', showAllOnFocus: true },
  // Browsable because this control replaced a <select> that listed everyone
  // (30.5.8) - without it, the conversion would have been a net loss for a
  // user who does not know the employee codes.
  Employee: { showAllOnFocus: true },
  Vendor: { showAllOnFocus: true }, // Stage 64.7
  // 2026-10-09: a Bin record has no code or name - its human identifier is
  // bin_code and its id is a generated UUID. With the defaults the picker
  // listed and stored that UUID, so Putaway, Bin Conditions and LPN all sent
  // a "bin" no engine could find ("bin ... not found"). bin_code is what the
  // engines look a bin up by.
  Bin: {
    valueFields: ['bin_code'],
    labelFn: doc => doc.bin_code || doc.id || '',
  },
};

function attachLinkTypeahead(inputEl, doctype, opts = {}) {
  if (!inputEl) return;
  inputEl.dataset.linkDoctype = doctype;
  // Stage 57.1: name shown, code stored. Installed before the typeahead's own
  // listeners; skipped where the caller owns the split (onPick) or the value
  // (valueFields).
  if (typeof opts.onPick !== 'function' && !opts.valueFields && !opts.keepCode && !(TYPEAHEAD_DOCTYPE_OPTS[doctype] || {}).valueFields) {
    installNameDisplay(inputEl, doctype);
  }
  attachTypeahead(inputEl, doctype, { ...(TYPEAHEAD_DOCTYPE_OPTS[doctype] || {}), ...opts });
  // Stage 41: the setup hint rides along here, the one door every picker
  // goes through (30.5.8), so it covers every screen. opts.noSetupHint opts
  // out (a free-text catalogue, a transaction lookup). 131.1: its create link
  // uses the screen's own form (opts.onCreate), as the menu's does.
  if (!opts.noSetupHint) attachSetupHint(inputEl, doctype, opts.onCreate);
}

// attachSuggestList (294.1, the user: "No dropdown should show like this"): a
// free-text box that suggests from a fixed list, in the app's own picker menu.
// It replaces <datalist>, whose popup the browser draws (black in Edge) and
// looks like no other list in the app. `words` is an array, or a function
// returning one (read on every search); an entry is a string or { value,
// label }. Anything else can still be typed. A pick fires input and change,
// as a datalist pick did.
function attachSuggestList(inputEl, words, opts = {}) {
  if (!inputEl) return;
  const max = opts.max || 200;
  let picked = null; // the value just picked: its own input event must not reopen the list
  attachTypeahead(inputEl, '', {
    showAllOnFocus: true,
    labelFn: r => r.label,
    source: (q) => {
      if (picked !== null && q === picked) return null;
      picked = null;
      const t = q.toLowerCase();
      const rows = [];
      for (const w of (typeof words === 'function' ? words() : words) || []) {
        const value = String(typeof w === 'string' ? w : w.value);
        const label = typeof w === 'string' ? w : String(w.label || value);
        if (!t || label.toLowerCase().includes(t) || value.toLowerCase().includes(t)) rows.push({ code: value, label });
        if (rows.length >= max) break;
      }
      return rows.length ? rows : null;
    },
    onPick: (r) => {
      picked = r.code.trim();
      inputEl.value = r.code;
      inputEl.dispatchEvent(new Event('input', { bubbles: true }));
      inputEl.dispatchEvent(new Event('change', { bubbles: true }));
    },
  });
  // A typed word box keeps its text across a working-store switch (view-store.js
  // skips pickers only because their box shows a name, not the value).
  delete inputEl.dataset.ta;
}

// ---------------------------------------------------------------------------
// attachCodeNamePicker (Stage 41): the user sees and searches a record's NAME,
// the hidden input submits its CODE. Typed text resolves on blur (code, short
// code or name); text that matches nothing clears the hidden value.
function attachCodeNamePicker(displayEl, hiddenEl, doctype, opts = {}) {
  if (!displayEl || !hiddenEl) return;
  const codeOf = doc => doc.code || doc.id || '';
  const nameOf = doc => doc.name || codeOf(doc);
  // Stage 53.3: this control makes its OWN two lookups below (resolve-on-blur
  // and seed-the-name) besides the menu's. They have to carry opts.filters as
  // well, or a narrowed picker leaks the records it is meant to exclude - type
  // "HO" into a sellable-locations-only box, tab away, and the blur resolver
  // would happily commit the one location the filter exists to keep out.
  const filterQS = Object.entries(opts.filters || {})
    .map(([k, v]) => `&${encodeURIComponent(k)}=${encodeURIComponent(v)}`)
    .join('');

  const commit = (doc) => {
    hiddenEl.value = doc ? codeOf(doc) : '';
    displayEl.value = doc ? nameOf(doc) : displayEl.value;
    displayEl.dataset.resolved = doc ? '1' : '';
    // The change event fires on the HIDDEN input, because that is the element
    // holding the value callers care about and the one they already listen to.
    hiddenEl.dispatchEvent(new Event('change', { bubbles: true }));
  };

  attachLinkTypeahead(displayEl, doctype, { ...opts, onPick: commit });

  // Resolve free-typed text on blur. Deferred so a click on a typeahead row
  // (which blurs the input) is handled by onPick first and this sees the
  // already-resolved state instead of racing it.
  displayEl.addEventListener('blur', () => setTimeout(async () => {
    const text = displayEl.value.trim();
    if (!text) { hiddenEl.value = ''; displayEl.dataset.resolved = ''; hiddenEl.dispatchEvent(new Event('change', { bubbles: true })); return; }
    if (displayEl.dataset.resolved === '1' && nameOf({ name: displayEl.value }) === displayEl.value && hiddenEl.value) return;
    const res = await apiFetch(`/api/v1/doc/${doctype}?q=${encodeURIComponent(text)}&limit=10${filterQS}`);
    if (!res || !res.ok) return;
    const rows = await res.json();
    const lower = text.toLowerCase();
    const exact = (rows || []).find(d =>
      String(codeOf(d)).toLowerCase() === lower ||
      String(d.short_code || '').toLowerCase() === lower ||
      String(d.name || '').toLowerCase() === lower);
    if (exact) commit(exact);
    else { hiddenEl.value = ''; displayEl.dataset.resolved = ''; hiddenEl.dispatchEvent(new Event('change', { bubbles: true })); }
  }, 200));

  // Show the name for a code the screen already had (a re-render restoring a
  // previously chosen location), so the box doesn't come back showing the raw
  // code this control exists to hide.
  const seed = hiddenEl.value.trim();
  if (seed && !displayEl.value.trim()) {
    apiFetch(`/api/v1/doc/${doctype}?q=${encodeURIComponent(seed)}&limit=10${filterQS}`).then(res => {
      if (!res || !res.ok) return;
      return res.json().then(rows => {
        const match = (rows || []).find(d => String(codeOf(d)).toLowerCase() === seed.toLowerCase());
        if (match) { displayEl.value = nameOf(match); displayEl.dataset.resolved = '1'; }
        else displayEl.value = seed;
      });
    });
  }
}

// ---------------------------------------------------------------------------
// Names, not codes (Stage 57.1): the box shows the name while `.value`, which
// every caller reads, still returns the code. Code on hover (title).
// ---------------------------------------------------------------------------
const NATIVE_INPUT_VALUE = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value');

// linkDocCache memoises reference -> record lookups for the session, so
// showing names does not turn every re-render into another burst of
// requests against the per-session rate limit.
// 297.7: it keeps the last 1000 codes used, not every one of the day - a
// record is a few KB, and a code that dropped out is fetched again when a
// screen shows it. A Map keeps insertion order, so the first key is the
// least recently used.
const linkDocCache = new Map();
const LINK_DOC_CACHE_MAX = 1000;
function keepLinkDoc(key, p) {
  linkDocCache.delete(key);
  linkDocCache.set(key, p);
  if (linkDocCache.size > LINK_DOC_CACHE_MAX) linkDocCache.delete(linkDocCache.keys().next().value);
  return p;
}

function linkDisplayName(doc) {
  if (!doc) return '';
  // 2026-10-09: some masters are named by `label` (Product Attribute
  // Definition) or `title`, not `name` - those showed their code.
  return String(doc.name || doc.label || doc.title || doc.code || doc.id || '');
}

function linkCodeOf(doc) {
  if (!doc) return '';
  return String(doc.code || doc.name || doc.id || '');
}

function rememberLinkDoc(doctype, doc) {
  if (!doctype || !doc) return;
  const p = Promise.resolve(doc);
  [doc.id, doc.code].filter(Boolean).forEach(ref => keepLinkDoc(`${doctype}|${ref}`, p));
}

// lookupLinkDoc: by id, then exact code (pre-51.1 records).
function lookupLinkDoc(doctype, ref) {
  ref = String(ref == null ? '' : ref).trim();
  if (!doctype || !ref) return Promise.resolve(null);
  const key = `${doctype}|${ref}`;
  if (linkDocCache.has(key)) return keepLinkDoc(key, linkDocCache.get(key));
  const pending = (async () => {
    const byId = await apiFetch(`/api/v1/doc/${encodeURIComponent(doctype)}/${encodeURIComponent(ref)}`);
    if (byId && byId.ok) return byId.json();
    const search = await apiFetch(`/api/v1/doc/${encodeURIComponent(doctype)}?q=${encodeURIComponent(ref)}&limit=10`);
    if (!search || !search.ok) return null;
    const lower = ref.toLowerCase();
    return ((await search.json()) || []).find(d =>
      String(d.code || '').toLowerCase() === lower || String(d.id || '').toLowerCase() === lower) || null;
  })().catch(() => null);
  return keepLinkDoc(key, pending);
}

// 451.1: the names of many references of one type in a few calls - an Item
// through the describe call the detail lines already make (200 a call, not a
// record read), any other type 20 references a read, by code and then by id.
// One read per cell (by id, then a search) spent a session's 100 record reads
// a minute on one list: minn's Sticker Printing history, an SKU a row, over
// 1000 items. A reference neither read finds keeps its code.
const LINK_BATCH = 20; // the most values one list filter takes (maxListFilterValues)
async function linkNamesFor(doctype, refs) {
  const names = new Map();
  let todo = [];
  for (const ref of new Set(refs)) {
    const key = `${doctype}|${ref}`;
    if (linkDocCache.has(key)) names.set(ref, linkDisplayName(await keepLinkDoc(key, linkDocCache.get(key))));
    else todo.push(ref);
  }
  if (!todo.length) return names;
  if (doctype === 'Item') {
    const ids = await itemIdentities(todo);
    todo.forEach(ref => { const it = ids.get(ref); if (it && it.name) names.set(ref, it.name); });
    return names;
  }
  for (const field of ['code', 'id']) {
    for (let i = 0; i < todo.length; i += LINK_BATCH) {
      const chunk = todo.slice(i, i + LINK_BATCH);
      const res = await apiFetch(`/api/v1/doc/${encodeURIComponent(doctype)}?${chunk.map(r => `${field}=${encodeURIComponent(r)}`).join('&')}&limit=${LINK_BATCH}`);
      if (!res || !res.ok) break; // 422: the type has no such field
      for (const d of (await res.json().catch(() => null)) || []) {
        rememberLinkDoc(doctype, d);
        const ref = chunk.find(r => r === String(d[field] ?? ''));
        if (ref) names.set(ref, linkDisplayName(d));
      }
    }
    todo = todo.filter(r => !names.has(r));
    if (!todo.length) break;
  }
  return names;
}

// typedTextOf is what is visibly in the box - what the user typed, or the
// name being shown - as opposed to .value, which on a name-display field is
// the committed code.
function typedTextOf(inputEl) {
  return inputEl && inputEl._nameDisplay ? inputEl._nameDisplay.typedText() : (inputEl ? inputEl.value : '');
}

function installNameDisplay(inputEl, doctype) {
  if (!inputEl || inputEl._nameDisplay || !(inputEl instanceof HTMLInputElement) || !NATIVE_INPUT_VALUE) return;
  const nativeGet = () => NATIVE_INPUT_VALUE.get.call(inputEl);
  const nativeSet = v => NATIVE_INPUT_VALUE.set.call(inputEl, v);
  let committed = null; // the code callers read; null = the box holds free text
  let seq = 0;          // invalidates a lookup the user has since typed over

  const show = (code, doc) => {
    committed = code;
    const name = linkDisplayName(doc);
    nativeSet(name || code);
    inputEl.title = name && name !== code ? code : '';
  };

  Object.defineProperty(inputEl, 'value', {
    configurable: true,
    get() {
      // An emptied box is empty whatever was committed before - covers
      // form.reset() and anything else that clears the field natively.
      if (nativeGet() === '') return '';
      return committed !== null ? committed : nativeGet();
    },
    set(v) {
      const code = v == null ? '' : String(v);
      const mySeq = ++seq;
      nativeSet(code);
      inputEl.title = '';
      committed = code === '' ? null : code;
      if (!code) return;
      // Programmatic fills show the code briefly, then the name.
      lookupLinkDoc(doctype, code).then(doc => {
        if (mySeq !== seq || !doc || nativeGet() !== code) return;
        show(code, doc);
      });
    }
  });

  // Typing starts a new free-text value; what was committed no longer is.
  inputEl.addEventListener('input', () => { seq++; committed = null; inputEl.title = ''; });

  // Exact name/code typed and tabbed away: resolve it (unambiguous matches only).
  inputEl.addEventListener('blur', () => setTimeout(async () => {
    if (committed !== null || !inputEl.isConnected) return;
    const text = nativeGet().trim();
    if (!text) return;
    const mySeq = ++seq;
    const res = await apiFetch(`/api/v1/doc/${encodeURIComponent(doctype)}?q=${encodeURIComponent(text)}&limit=10`);
    if (!res || !res.ok || mySeq !== seq) return;
    const lower = text.toLowerCase();
    const exact = ((await res.json()) || []).filter(d =>
      [d.code, d.id, d.name, d.short_code].some(v => String(v || '').toLowerCase() === lower));
    if (exact.length !== 1 || nativeGet().trim() !== text) return;
    const code = linkCodeOf(exact[0]);
    rememberLinkDoc(doctype, exact[0]);
    show(code, exact[0]);
    if (code !== text) inputEl.dispatchEvent(new Event('change', { bubbles: true }));
  }, 200));

  inputEl._nameDisplay = {
    commit(doc, code) { ++seq; rememberLinkDoc(doctype, doc); show(code || linkCodeOf(doc), doc); },
    typedText: nativeGet
  };
  // A field filled before this was attached (an edit form, a restored
  // screen) resolves its name too.
  const initial = nativeGet();
  if (initial) inputEl.value = initial;
}

// List half: names swapped in for data-link-ref cells and whole-cell master
// series codes "<RecordType>/..." (document numbers are not record types).
const linkNameMapCache = new Map();
// 200.2: the last map fetched per type, kept past the 60 s refresh, so a table
// drawn again (a search keystroke, a second visit) gets its names before it paints.
const linkNameReady = new Map();
function linkNameMap(doctype) {
  if (!linkNameMapCache.has(doctype)) {
    linkNameMapCache.set(doctype, (async () => {
      // 356.2: the map serves every screen for a minute, so leaving the screen
      // that asked for it must not cancel the read.
      const res = await apiFetch(`/api/v1/doc/${encodeURIComponent(doctype)}?limit=1000`, { keepAcrossViews: true });
      if (!res || !res.ok) throw new Error(`${doctype} names not read`);
      const map = new Map();
      const rows = (await res.json()) || [];
      rows.forEach(d => {
        const name = d.name || d.label || d.title;
        if (name) [d.id, d.code].filter(Boolean).forEach(k => map.set(String(k), String(name)));
      });
      // All records fitted: a value not in the map is not a code (60.5).
      map.complete = rows.length < 1000;
      linkNameReady.set(doctype, map);
      return map;
    })().catch(() => {
      // 356.2: a failed read is not a long list. Marked complete, it leaves
      // codes as they are instead of looking up every cell one by one - a
      // "Store Name" cell was asked for as a store id.
      return linkNameReady.get(doctype) || Object.assign(new Map(), { complete: true });
    }));
    setTimeout(() => linkNameMapCache.delete(doctype), 60000);
  }
  return linkNameMapCache.get(doctype);
}

const SERIES_CODE_RE = /^([A-Z][A-Za-z]+)\/[A-Za-z0-9-]+(?:\/[A-Za-z0-9-]+)*$/;
function seriesDoctypeOf(text) {
  const m = SERIES_CODE_RE.exec(text);
  return m && state.activeDoctypes.some(d => d.name === m[1]) ? m[1] : null;
}

// 60.5: a plain cell under a Vendor/Store/SKU/Customer header shows its name.
// Design, Combination and Barcode columns keep their codes.
const COLUMN_LINK_RE = {
  Vendor: /^(vendor|supplier)( name| code| id)?( \(.*\))?$/,
  Location: /^(((from|to|source|destination|target) )?(location|store|warehouse|facility)( name| code)?( \(.*\))?|from|to)$/,
  Customer: /^customer( name| code| id)?( \(.*\))?$/,
  Item: /^(sku|item|item code|product)( \(.*\))?$/
};
function columnLinkCells(root) {
  const out = new Map();
  root.querySelectorAll('table').forEach(t => {
    const head = t.tHead && t.tHead.rows[t.tHead.rows.length - 1];
    const types = head ? [...head.cells].map(th => {
      const x = th.textContent.trim().toLowerCase();
      return Object.keys(COLUMN_LINK_RE).find(d => COLUMN_LINK_RE[d].test(x) && state.activeDoctypes.some(a => a.name === d));
    }) : [];
    if (types.some(Boolean)) t.querySelectorAll(':scope > tbody > tr').forEach(r => {
      if (r.cells.length === types.length) [...r.cells].forEach((td, i) => types[i] && out.set(td, types[i]));
    });
  });
  return out;
}

// now: only the types already fetched, run as the table is drawn (200.2).
async function sweepLinkNames(root, now) {
  if (!root || now && (!linkNameReady.size || !root.querySelector('td:not([data-link-swept]), [data-link-ref]:not([data-link-swept]), [data-item-detail]:not([data-link-swept])'))) return;
  const later = d => now && d && !linkNameReady.has(d);
  const targets = [];
  root.querySelectorAll('[data-link-ref]:not([data-link-swept])').forEach(el => {
    if (later(el.dataset.linkDoctype)) return;
    el.dataset.linkSwept = '1';
    const host = el.querySelector(':scope > .copyable-cell > span:first-child') || el;
    targets.push({ el: host, doctype: el.dataset.linkDoctype, ref: el.dataset.linkRef });
  });
  const columnTypes = columnLinkCells(root);
  const codeLines = [];
  root.querySelectorAll('td:not([data-link-swept])').forEach(td => {
    const host = td.children.length === 0 ? td : td.querySelector(':scope > .copyable-cell > span:first-child');
    const text = host && !host.children.length && host.textContent.trim();
    const doctype = text && (seriesDoctypeOf(text) || columnTypes.get(td));
    if (later(doctype) || now && !text) return; // a cell still being filled waits for the full pass
    td.dataset.linkSwept = '1';
    if (!text) {
      // 363.5: an entry line shows "name" with the code in a grey line under
      // it; that line becomes "Design No · Combination ID".
      const muted = columnTypes.get(td) === 'Item' && [...td.children].find(c => /^(DIV|SMALL)$/.test(c.tagName) && !c.children.length);
      const ref = muted && muted.textContent.trim();
      if (ref && /^\S+$/.test(ref)) codeLines.push({ el: muted, ref });
      return;
    }
    // A master's own list keeps its Code column: there the code is the
    // record's identity, shown beside its name, not a reference to decode.
    if (doctype && !(currentView === 'doctype-table' && currentDoctype === doctype)) targets.push({ el: host, doctype, ref: text });
  });
  // 375.4: an item away from a table cell - a card, a cart line, a search
  // row - marks its place with data-item-detail="<code>" and gets the same
  // lines; what the place holds stays until they arrive.
  root.querySelectorAll('[data-item-detail]:not([data-link-swept])').forEach(el => {
    el.dataset.linkSwept = '1';
    if (el.dataset.itemDetail) codeLines.push({ el, ref: el.dataset.itemDetail });
  });
  if (!targets.length && !codeLines.length) return;
  const byDoctype = {};
  // 245.6: a type the role may not read keeps its codes - asking for its
  // records only drew a 403 per cell (a Cashier's rule list naming a Vendor).
  targets.forEach(t => { if (t.doctype && t.ref && canReadDoctype(t.doctype)) (byDoctype[t.doctype] = byDoctype[t.doctype] || []).push(t); });
  for (const [doctype, list] of Object.entries(byDoctype)) {
    const map = now ? (linkNameMap(doctype), linkNameReady.get(doctype)) : await linkNameMap(doctype);
    const show = (t, name) => {
      if (name && name !== t.ref && t.el.isConnected) {
        t.el.textContent = name;
        t.el.title = t.ref;
      }
    };
    // Past the first 1000 records of a type, the names on screen are read
    // together (451.1), never one read per cell.
    const misses = [];
    list.forEach(t => { const name = map.get(t.ref); if (!name && !map.complete) misses.push(t); else show(t, name); });
    if (misses.length) {
      const names = await linkNamesFor(doctype, misses.map(t => t.ref));
      misses.forEach(t => show(t, names.get(t.ref)));
    }
  }
  // 363.1, 375.1: an item in a table shows its full detail under its name -
  // Design No, Combination ID, barcode, then each attribute - all but what
  // the row already has a column for.
  const items = (byDoctype.Item || []).filter(t => t.el.closest('td'));
  const lines = canReadDoctype('Item') ? codeLines : [];
  if (!items.length && !lines.length) return;
  const ids = await itemIdentities([...items, ...lines].map(t => t.ref));
  items.forEach(t => {
    const it = ids.get(t.ref);
    if (!it || !t.el.isConnected || t.el.querySelector('.item-identity')) return;
    t.el.append(...itemDetailLines(it, tableHeadings(t.el.closest('table'))));
  });
  // An entry line's grey code line becomes the same detail.
  lines.forEach(t => {
    const it = ids.get(t.ref);
    const detail = it && t.el.isConnected ? itemDetailLines(it, tableHeadings(t.el.closest('table'))) : [];
    if (detail.length) t.el.replaceChildren(...detail);
  });
}

function tableHeadings(table) {
  const head = table && table.tHead && table.tHead.rows[table.tHead.rows.length - 1];
  return head ? [...head.cells].map(th => th.textContent.trim().toLowerCase()) : [];
}

// 375.1: the lines shown under an item's name, every value with its label:
// "Design No D00004 · Combination ID D00004-Red · Barcode 890..." and then
// "Colour Red · Polish Temple · Size 2". A value one of the table's columns
// (heads, lower case) already shows is left out.
function itemDetailLines(it, heads = []) {
  const has = re => heads.some(h => re.test(h));
  const ids = [
    !has(/\bdesign\b/) && it.design_no && ['Design No', it.design_no],
    !has(/\bcombination\b/) && it.code && ['Combination ID', it.code],
    !has(/\bbarcode\b/) && it.barcode && it.barcode !== it.code && ['Barcode', it.barcode]
  ].filter(Boolean);
  const attrs = (it.attrs || []).filter(a => a.value && !heads.includes(String(a.label || '').toLowerCase()) && !heads.includes(String(a.code || '').toLowerCase()))
    .map(a => [a.label || a.code, a.value]);
  return [ids, attrs].filter(l => l.length).map(pairs => {
    const line = document.createElement('small');
    line.className = 'item-identity';
    pairs.forEach(([label, value], i) => {
      const b = document.createElement('b');
      b.textContent = value;
      line.append(i ? ' · ' + label + ' ' : label + ' ', b);
    });
    return line;
  });
}

// 363.1: one call per screen for its items (/api/v1/items/describe), each
// kept a minute like the names.
const itemIdentityCache = new Map();
async function itemIdentities(refs) {
  const want = [...new Set(refs)].filter(r => !itemIdentityCache.has(r));
  for (let i = 0; i < want.length; i += 200) {
    const chunk = want.slice(i, i + 200);
    const reply = apiFetch(`/api/v1/items/describe?skus=${encodeURIComponent(chunk.join(','))}`)
      .then(res => (res && res.ok ? res.json() : {})).catch(() => ({}));
    chunk.forEach(r => itemIdentityCache.set(r, reply.then(m => (m && m[r]) || null)));
    setTimeout(() => chunk.forEach(r => itemIdentityCache.delete(r)), 60000);
  }
  return new Map(await Promise.all([...new Set(refs)].map(async r => [r, await itemIdentityCache.get(r)])));
}

// Installed once; debounced so a table rendering row by row is swept once.
let linkNameObserver = null;
function startLinkNameSweep() {
  const root = document.getElementById('view-root');
  if (!root || linkNameObserver) return;
  let timer = null;
  linkNameObserver = new MutationObserver(() => {
    sweepLinkNames(root, true);
    clearTimeout(timer);
    timer = setTimeout(() => sweepLinkNames(root), 120);
  });
  linkNameObserver.observe(root, { childList: true, subtree: true });
  sweepLinkNames(root);
  // 200.2: store and vendor names fetched while the first screen sits idle, so the
  // first list with those columns draws with its names, not a moment later.
  setTimeout(() => ['Location', 'Vendor'].forEach(d => canReadDoctype(d) && linkNameMap(d)), 1500);
}

// localISODate is a Date's LOCAL day as YYYY-MM-DD. toISOString() converts
// to UTC first, so in India local midnight became the previous day - the
// Appointment Calendar's next-day arrow did nothing (Stage 57).
function localISODate(d) {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

// ---------------------------------------------------------------------------
// One date picker for every date field (Stage 57.6). The native input and its
// YYYY-MM-DD value stay; only the picker is replaced, by view-pickers.js,
// loaded on first open (NFR-COST-001). One observer marks every date input.
// ---------------------------------------------------------------------------
function loadPickers() {
  return loadViewModule('/view-pickers.js?v=1');
}

function enhanceDateInput(input) {
  if (!input || input.dataset.datePicker === '1' || input.readOnly || input.disabled) return;
  input.dataset.datePicker = '1';
  // A click opens it beside the box and leaves focus in the box, so typing a
  // date still works; Alt+Down or F4 opens it and moves focus into it.
  input.addEventListener('click', (e) => { e.preventDefault(); loadPickers().then(m => m.openDatePicker(input, false)); });
  input.addEventListener('keydown', (e) => {
    if ((e.altKey && e.key === 'ArrowDown') || e.key === 'F4') { e.preventDefault(); loadPickers().then(m => m.openDatePicker(input, true)); }
  });
}

// Number boxes (user rules, 2026-10-17): no up/down (spinners hidden in
// styles.css, wheel/arrow steps stopped here) and only a number typed or
// pasted - browsers let e, + (Firefox: any text) in.
let numberStepGuardsInstalled = false;
function installNumberStepGuards() {
  if (numberStepGuardsInstalled) return;
  numberStepGuardsInstalled = true;
  const isNum = el => el instanceof HTMLInputElement && el.type === 'number';
  document.addEventListener('wheel', e => { if (isNum(e.target) && e.target === document.activeElement) e.target.blur(); }, { passive: true });
  document.addEventListener('keydown', e => { if (isNum(e.target) && (/^Arrow(Up|Down)$|^[^\d.-]$/.test(e.key) && !e.ctrlKey && !e.metaKey)) e.preventDefault(); }, true);
  document.addEventListener('paste', e => { if (isNum(e.target) && !/^\s*-?\d*\.?\d*\s*$/.test(e.clipboardData.getData('text'))) e.preventDefault(); }, true);
}

let datePickerObserver = null;
function startDatePickerEnhancer() {
  if (datePickerObserver) return;
  const sweep = () => document.querySelectorAll('input[type="date"]:not([data-date-picker])').forEach(enhanceDateInput);
  let timer = null;
  datePickerObserver = new MutationObserver(() => { clearTimeout(timer); timer = setTimeout(sweep, 60); });
  datePickerObserver.observe(document.body, { childList: true, subtree: true });
  sweep();
}

// ---------------------------------------------------------------------------
// Inline quick-create (Stage 57.2): a missing master is created in a small
// dialog over the current form (required fields only, same /meta rules as the
// full form) and dropped into the field that needed it. Dialog: view-pickers.js.
async function openQuickCreate(doctype, seedText) {
  return (await loadPickers()).openQuickCreateDialog(doctype, seedText);
}

// quickCreateIntoInput runs a quick-create for one field and, on success,
// fills that field with the new record exactly as a pick would.
async function quickCreateIntoInput(inputEl, doctype, seedText) {
  const doc = await openQuickCreate(doctype, seedText);
  if (!doc || !inputEl || !inputEl.isConnected) return doc;
  const code = linkCodeOf(doc);
  if (inputEl._nameDisplay) inputEl._nameDisplay.commit(doc, code);
  else inputEl.value = code;
  inputEl.dispatchEvent(new Event('change', { bubbles: true }));
  inputEl.focus();
  return doc;
}

// defaultSelectValue (Stage 57.4): a new record's Status starts on Active.
function defaultSelectValue(field, options) {
  if (field && String(field.fieldname).toLowerCase() === 'status' && options.includes('Active')) return 'Active';
  // 55.11 (ask 179): a record that goes through approval starts Draft, Master
  // or not - StewardshipChange, PriceListVersion and MediaRuleException opened
  // with a blank required Status and the browser blocked Save.
  if (field && String(field.fieldname).toLowerCase() === 'status' && options.includes('Draft')) return 'Draft';
  return '';
}

// attachHSNPicker (Stage 57.3; smart since 66): view-pickers.js, on first use.
function attachHSNPicker(hsnInput, gstInput) {
  if (hsnInput) loadPickers().then(m => m.attachSmartHSNPicker(hsnInput, gstInput));
}

// JSON line editor (30.5.3): a JSONTable / JSONMap field as an add-line table, driven by the
// column spec in the field's `options`. It keeps the JSON in the hidden input the form saves.
function renderJSONLineEditor(fg, f, existingVal) {
  const isMap = f.fieldtype === 'JSONMap';
  let cols = [];
  if (isMap) {
    cols = [
      { key: '__key', label: 'Parameter', type: 'text', required: true },
      { key: '__value', label: 'Value', type: 'text' }
    ];
  } else {
    try { cols = JSON.parse(f.options || '[]'); } catch (e) { cols = []; }
  }

  const hidden = document.createElement('input');
  hidden.type = 'hidden';
  hidden.name = f.fieldname;
  fg.appendChild(hidden);

  // Parse whatever is already stored. A value that isn't valid JSON is not
  // discarded - it is handed to the raw-JSON escape hatch below, so a record
  // saved before this Stage (or edited through the API) can still be opened
  // and repaired rather than silently emptied.
  let rows = [];
  let unparseable = '';
  const raw = (existingVal === undefined || existingVal === null) ? '' : String(existingVal);
  if (raw.trim()) {
    try {
      const parsed = JSON.parse(raw);
      if (isMap && parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
        rows = Object.entries(parsed).map(([k, v]) => ({ __key: k, __value: v }));
      } else if (!isMap && Array.isArray(parsed)) {
        rows = parsed;
      } else {
        unparseable = raw;
      }
    } catch (e) {
      unparseable = raw;
    }
  }

  const wrap = document.createElement('div');
  wrap.className = 'json-line-editor';
  fg.appendChild(wrap);

  // Empty string rather than "[]"/"{}" for an untouched optional field, so an
  // optional list that was never filled in stays absent instead of being
  // stored as an empty array - which is what it was before this Stage.
  const serialise = () => {
    const live = collect();
    if (live.length === 0) {
      hidden.value = raw.trim() && !unparseable ? (isMap ? '{}' : '[]') : '';
      return;
    }
    if (isMap) {
      const obj = {};
      live.forEach(r => { if (String(r.__key || '').trim()) obj[r.__key] = r.__value; });
      hidden.value = JSON.stringify(obj);
    } else {
      hidden.value = JSON.stringify(live);
    }
  };

  // 84 / 73.C.7: a row starts from what is stored, so keys with no column
  // (engine-written totals, flags) survive a save, and an untouched cell
  // keeps its stored type.
  const collect = () => Array.from(wrap.querySelectorAll('[data-line-row]')).map(tr => {
    const orig = tr._line || {};
    const row = { ...orig };
    cols.forEach(c => {
      const input = tr.querySelector(`[data-line-key="${c.key}"]`);
      if (!input) return;
      const v = input.value;
      if (v === String(orig[c.key] ?? '')) return;
      if (v === '') { delete row[c.key]; return; }
      row[c.key] = (c.type === 'number') ? Number(v) : v;
    });
    return row;
  }).filter(r => Object.keys(r).length > 0);

  const draw = () => {
    wrap.innerHTML = `
      <table class="json-line-table">
        <thead>
          <tr>${cols.map(c => `<th>${escapeHTMLText(c.label || c.key)}${c.required ? '<span class="required">*</span>' : ''}</th>`).join('')}<th></th></tr>
        </thead>
        <tbody></tbody>
      </table>
      <button type="button" class="btn btn-outline btn-sm json-line-add">+ Add Line</button>
      ${unparseable ? `<div class="empty-state-hint">This field holds a value the editor could not read. It is shown below as raw JSON so it can be repaired; the lines above are ignored while it is set.</div>
        <textarea class="form-textarea json-line-raw" rows="3">${escapeHTMLText(unparseable)}</textarea>` : ''}
    `;
    const tbody = wrap.querySelector('tbody');
    if (rows.length === 0) {
      tbody.innerHTML = `<tr><td colspan="${cols.length + 1}" class="json-line-empty">No lines yet.</td></tr>`;
    }
    rows.forEach((r, idx) => tbody.appendChild(buildRow(r, idx)));

    wrap.querySelector('.json-line-add').addEventListener('click', () => {
      rows = collect();
      rows.push({});
      draw();
      serialise();
    });

    const rawEl = wrap.querySelector('.json-line-raw');
    if (rawEl) {
      rawEl.addEventListener('input', () => { hidden.value = rawEl.value; });
      hidden.value = unparseable;
    }
  };

  const buildRow = (r, idx) => {
    const tr = document.createElement('tr');
    tr.setAttribute('data-line-row', String(idx));
    tr._line = r;
    cols.forEach(c => {
      const td = document.createElement('td');
      const input = document.createElement('input');
      input.className = 'form-input';
      input.setAttribute('data-line-key', c.key);
      input.type = c.type === 'number' ? 'number' : 'text';
      input.value = (r[c.key] === undefined || r[c.key] === null) ? '' : r[c.key];
      input.addEventListener('input', serialise);
      input.addEventListener('change', serialise);
      td.appendChild(input);
      // A link column is a live typeahead against the target doctype, which
      // is also what gives it 30.5.1's "none exist yet" affordance for free.
      if (c.type === 'link' && c.link) attachLinkTypeahead(input, c.link);
      tr.appendChild(td);
    });
    const actions = document.createElement('td');
    const del = document.createElement('button');
    del.type = 'button';
    del.className = 'btn btn-outline btn-sm';
    del.textContent = 'Remove';
    del.addEventListener('click', () => {
      rows = collect();
      rows.splice(idx, 1);
      draw();
      serialise();
    });
    actions.appendChild(del);
    tr.appendChild(actions);
    return tr;
  };

  draw();
  serialise();
}

// escapeHTMLText makes an arbitrary user-supplied string safe to interpolate
// into a template literal that becomes innerHTML. Used where an empty state
// echoes back what the user typed.
function escapeHTMLText(s) {
  return String(s ?? '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

// --- 47.8.2: delegated action dispatch ------------------------------------
// Inline onclick="f('${id}')" needs CSP 'unsafe-inline' and is an injection
// sink (a quote in an id closes the attribute). actionAttrs + this dispatcher:
// the name and args travel as escaped data attributes, one delegated listener
// per event calls window[name] - no eval, same functions the inline reached.

// ACTION_ARG_ELEMENT and friends are the sentinels that replace a handler's
// old `this`/`this.value`/`this.checked` references. JSON cannot carry a DOM
// node, so the dispatcher substitutes them at call time.
const ACTION_ARG_ELEMENT = '$el';
const ACTION_ARG_VALUE = '$value';
const ACTION_ARG_CHECKED = '$checked';
// $event is for the form handlers that took `event` so they could call
// preventDefault() themselves - index.html's modal submits do this.
const ACTION_ARG_EVENT = '$event';

// actionAttrs renders the data attributes for one delegated action.
//
//   actionAttrs('resetUserMFA', [u.id, u.username])
//     -> data-act="resetUserMFA" data-act-args="[&quot;U1&quot;,&quot;ann&quot;]"
//
// Options: {prevent: true} calls event.preventDefault(), {stop: true} calls
// event.stopPropagation() - the two things the inline handlers used to do
// inline before calling their function.
function actionAttrs(fn, args, opts) {
  const options = opts || {};
  let out = 'data-act="' + escapeHTMLText(fn) + '"';
  if (args && args.length) {
    // JSON.stringify first, then HTML-escape: the result is inert data in a
    // quoted attribute no matter what the arguments contain.
    out += ' data-act-args="' + escapeHTMLText(JSON.stringify(args)) + '"';
  }
  // The event is always written out explicitly rather than inferred from the
  // element's tag: a <button> inside a <label>, or a <select> someone clicks
  // rather than changes, both make tag-sniffing guess wrong, and a handler
  // that fires on the wrong event is worse than one that does not fire.
  if (options.on && options.on !== 'click') out += ' data-act-on="' + escapeHTMLText(options.on) + '"';
  if (options.prevent) out += ' data-act-prevent="1"';
  if (options.stop) out += ' data-act-stop="1"';
  return out;
}

// resolveActionArgs substitutes the element sentinels and returns the real
// argument list.
function resolveActionArgs(raw, el, event) {
  if (!raw) return [];
  let parsed;
  try {
    parsed = JSON.parse(raw);
  } catch (err) {
    console.error('[action] unparseable data-act-args', raw, err);
    return null;
  }
  if (!Array.isArray(parsed)) {
    console.error('[action] data-act-args is not an array', raw);
    return null;
  }
  return parsed.map((a) => {
    if (a === ACTION_ARG_ELEMENT) return el;
    if (a === ACTION_ARG_VALUE) return el.value;
    if (a === ACTION_ARG_CHECKED) return el.checked;
    if (a === ACTION_ARG_EVENT) return event;
    return a;
  });
}

// resolveActionFunction: a data-act name must be (1) a plain identifier,
// (2) an own property of window and (3) not a native built-in, so a stray
// record value can break a button but never reach eval/Function.
const ACTION_NAME_RE = /^[A-Za-z_$][\w$]*$/;

function resolveActionFunction(name) {
  if (!name || !ACTION_NAME_RE.test(name)) return null;
  if (!Object.prototype.hasOwnProperty.call(window, name)) return null;
  const fn = window[name];
  if (typeof fn !== 'function') return null;
  // Function.prototype.toString on a native function yields "[native code]".
  // Read through the prototype so a function that defines its own toString
  // cannot disguise itself.
  if (Function.prototype.toString.call(fn).includes('[native code]')) return null;
  return fn;
}

function handleDelegatedAction(event) {
  const el = event.target.closest('[data-act]');
  if (!el) return;
  // Only handle the event type this element was authored for, so a data-act
  // on a <select> does not also fire when someone clicks it.
  const wanted = el.getAttribute('data-act-on') || 'click';
  if (wanted !== event.type) return;
  if (el.hasAttribute('data-act-prevent')) event.preventDefault();
  if (el.hasAttribute('data-act-stop')) event.stopPropagation();
  if (el.disabled) return;

  const name = el.getAttribute('data-act');
  const fn = resolveActionFunction(name);
  if (!fn) {
    // A missing function is a programming error, not something to retry or
    // surface to the user as a failure of their action. Logged loudly so it
    // shows up in the browser-boundary smoke run rather than failing silently.
    console.error('[action] no such action function: ' + name);
    return;
  }
  const args = resolveActionArgs(el.getAttribute('data-act-args'), el, event);
  if (args === null) return;
  try {
    fn.apply(null, args);
  } catch (err) {
    console.error('[action] ' + name + ' threw', err);
  }
}

// goToDefaultView replaces an inline handler that chained two calls in one
// attribute (`setActiveMenu(...); renderView(...)`). The dispatcher calls one
// function per action deliberately - it has no statement sequencing and no
// eval - so a chained handler becomes a named function instead.
function goToDefaultView() {
  setActiveMenu(STATIC_VIEW_MENU_IDS[DEFAULT_VIEW]);
  renderView(DEFAULT_VIEW);
}
window.goToDefaultView = goToDefaultView;

// selectFieldText replaces an inline `this.select()` handler.
function selectFieldText(el) {
  if (el && typeof el.select === 'function') el.select();
}
window.selectFieldText = selectFieldText;

// Registered once, on document, in the bubble phase - so markup rendered at
// any time (including into a scratch buffer and swapped in) is covered with
// no per-render wiring. 'change' is listed separately because it does not
// bubble identically for every control type.
document.addEventListener('click', handleDelegatedAction);
document.addEventListener('change', handleDelegatedAction);
// 'submit' is listed because index.html's modal forms used onsubmit. The
// handlers call event.preventDefault() themselves, which is why they receive
// the event through the $event sentinel rather than relying on data-act-prevent.
document.addEventListener('submit', handleDelegatedAction);
// 'input' is what actionAttrs' on:'input' authors (a live preview as you
// type); without it those handlers never ran - the Number Series preview sat
// still while the prefix and separator changed (user, 2026-10-18).
document.addEventListener('input', handleDelegatedAction);

// makeClickable turns a plain <div>-with-a-click-listener tile into something
// a keyboard/screen-reader user can actually reach and activate. Found during
// the BLD-038 accessibility sweep: several existing "clickable stat-card"
// tiles (exec dashboard, OMS tiles, Home's approvals count) only ever bound a
// 'click' listener to a bare <div>, so they had no tab stop and no way to
// activate them without a mouse. Applies role/tabindex/keydown once so future
// tiles of the same shape get it for free instead of repeating this by hand.
function makeClickable(el, handler) {
  el.setAttribute('role', 'button');
  el.setAttribute('tabindex', '0');
  el.addEventListener('click', handler);
  el.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      handler(e);
    }
  });
}

// ---------------------------------------------------------------------------
// Field formats (Stage 40.2): GSTIN, email, phone, PAN, IFSC, PIN and URL
// inputs get a placeholder, keystroke filtering, upper-casing and a message on
// blur; blank is never an error. Specs come from GET /api/v1/meta/field-formats,
// the list ValidateDocument enforces, so the two cannot drift. Delegated on
// document plus one sweep per render, so every screen and modal is covered.
// ---------------------------------------------------------------------------

let FIELD_FORMATS = [];
// Stage 41: the suffixes that mark a field as a DERIVED companion of a
// formatted one rather than one itself - "phone_country" holds "US", not a
// phone number. Served by the same endpoint as the tokens, for the same
// reason: a second copy here would drift, and the drift shows up as a
// keystroke filter on a field the user cannot type a valid value into.
let FIELD_FORMAT_EXCLUDED_SUFFIXES = [];
// Stage 47.6.1: explicit semantic metadata, served by the same endpoint so the
// browser and the server cannot disagree about what an input holds. The case
// that forced it: mobile-pick-wave-id contains "mobile", so token inference
// gave the RF Wave ID box the phone keystroke filter and a wave id lost its
// letters as the operator typed - silently, on a device where nobody could see
// it happen.
let FIELD_SEMANTICS = {};
let FIELD_SCAN_SEMANTICS = [];

async function loadFieldFormats() {
  try {
    const res = await apiFetch('/api/v1/meta/field-formats');
    if (!res || !res.ok) return;
    const data = await res.json();
    window.FIELD_META = data; // Stage 76: country, its states, its tax-ID rule
    FIELD_FORMATS = (data && data.formats) || [];
    FIELD_FORMAT_EXCLUDED_SUFFIXES = (data && data.excluded_suffixes) || [];
    FIELD_SEMANTICS = (data && data.semantics) || {};
    FIELD_SCAN_SEMANTICS = (data && data.scan) || [];
  } catch (e) {
    // A missing spec list degrades to "no hints, no filtering" - the server
    // still validates on save, so nothing becomes unsafe, just less helpful.
    console.debug('[field-formats] not available', e);
  }
}

// isDerivedCompanionField mirrors the server's function of the same name.
function isDerivedCompanionField(name) {
  const n = String(name || '').toLowerCase().trim();
  return FIELD_FORMAT_EXCLUDED_SUFFIXES.some(suf => {
    if (!n.endsWith(suf)) return false;
    // `_type` is a derived companion only when it still contains a format
    // token (e.g. phone_type). A domain attribute such as stone_type is a
    // real Item input and must remain editable.
    if (suf === '_type' && !FIELD_FORMATS.some(spec => (spec.tokens || []).some(tok => tok && n.includes(tok)))) return false;
    return true;
  });
}

// fieldSemantic mirrors the server's FieldSemantic: whole identifier first,
// then its "-"/"_" separated words (188.1: camelCase words too).
function fieldSemantic(name) {
  const raw = String(name || '').trim();
  const n = raw.toLowerCase();
  if (!n) return '';
  if (FIELD_SEMANTICS[n]) return FIELD_SEMANTICS[n];
  for (const w of raw.replace(/([a-z0-9])([A-Z])/g, '$1_$2').toLowerCase().split(/[-_.]/)) {
    if (FIELD_SEMANTICS[w]) return FIELD_SEMANTICS[w];
  }
  return '';
}

// isScanField reports whether an input holds a machine-read code - a barcode,
// wave, LPN, lot or serial. The RF shell uses it to keep scanner focus and to
// keep character filters away from codes that legitimately contain letters.
function isScanField(name) {
  return FIELD_SCAN_SEMANTICS.indexOf(fieldSemantic(name)) >= 0;
}

// Stage 85.E1 (77.1): scan without Enter, on every scan box. A scanner types a
// code as one burst; when a burst of 4+ keys under 35 ms apart stops, the box
// gets the Enter its screen already listens for. Typing by hand is slower and
// untouched; a scanner that sends its own Enter cancels the extra one.
(() => {
  let box = null, last = 0, fast = 0, timer = 0;
  const scanBox = t => t && t.tagName === 'INPUT' && !t.readOnly && (t.classList.contains('pos-scan-input') || /^scan/i.test(t.placeholder || '') || isScanField(t.id || t.name));
  document.addEventListener('keydown', e => {
    if (e.key === 'Enter') { clearTimeout(timer); fast = 0; return; }
    const t = e.target;
    if (!e.key || e.key.length !== 1 || !scanBox(t)) return;
    const now = performance.now();
    fast = t === box && now - last < 35 ? fast + 1 : 0;
    box = t; last = now;
    clearTimeout(timer);
    if (fast >= 3) timer = setTimeout(() => { fast = 0; t.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', code: 'Enter', bubbles: true })); }, 60);
  }, true);
})();

// detectFieldFormat mirrors the server's DetectFieldFormat: an explicit
// semantic wins, then first token match, from the server's own priority order.
function detectFieldFormat(name) {
  const n = String(name || '').toLowerCase().trim();
  if (!n || isDerivedCompanionField(n)) return null;
  const semantic = fieldSemantic(name); // 188.1: raw name keeps camelCase words
  if (semantic && semantic !== 'phone') return null;
  for (const spec of FIELD_FORMATS) {
    for (const tok of (spec.tokens || [])) {
      if (n.includes(tok)) return spec;
    }
  }
  return null;
}

// fieldFormatFor resolves an element's format from whichever identifier the
// screen happened to use. Bespoke screens name inputs by id ("po-vendor"),
// the generic form uses name (the fieldname) - both are checked, plus an
// explicit data-field-format escape hatch for anything neither covers.
function fieldFormatFor(el) {
  if (!el || el.tagName !== 'INPUT') return null;
  const explicit = el.getAttribute('data-field-format');
  if (explicit) return FIELD_FORMATS.find(f => f.key === explicit) || null;
  const type = (el.getAttribute('type') || 'text').toLowerCase();
  // 472.9: a file box holds a file, never a typed value. The Media Library's
  // ".zip" upload (pim-medlib-bulk-zip) was read as a ZIP/PIN code, and the
  // pincode rule emptied the chosen file on every pick.
  if (type === 'number' || type === 'checkbox' || type === 'radio' || type === 'hidden' || type === 'date' || type === 'file') return null;
  return detectFieldFormat(el.getAttribute('name') || el.id || '');
}

// Escapes a server-supplied character class for safe use inside a RegExp
// character set. The server sends e.g. "0-9+\\-() " - ranges are intentional,
// so this only guards the bracket characters that would break the class.
function fieldFormatCharRegex(allowed) {
  if (!allowed) return null;
  try {
    return new RegExp('[^' + allowed.replace(/\]/g, '\\]').replace(/\^/g, '\\^') + ']', 'g');
  } catch (e) {
    return null;
  }
}

function applyFieldFormatInput(el, spec) {
  const before = el.value;
  let v = before;
  if (spec.uppercase) v = v.toUpperCase();
  const strip = fieldFormatCharRegex(spec.allowed_chars);
  if (strip) v = v.replace(strip, '');
  if (spec.max_len && v.length > spec.max_len) v = v.slice(0, spec.max_len);
  if (v !== before) {
    // Preserve the caret: rewriting .value otherwise jumps it to the end on
    // every keystroke, which makes editing the middle of a GSTIN impossible.
    const pos = el.selectionStart;
    const removed = before.length - v.length;
    el.value = v;
    if (pos !== null && el.setSelectionRange) {
      const next = Math.max(0, pos - removed);
      try { el.setSelectionRange(next, next); } catch (e) { /* not a text input */ }
    }
  }
}

// showFieldFormatMessage puts the rule and an example directly under the
// input. Deliberately not a modal or a toast: this is guidance while typing,
// and DisplayStyle for these codes in the message catalog is already
// "Inline field message".
function showFieldFormatMessage(el, message) {
  let note = el.nextElementSibling;
  if (!note || !note.classList || !note.classList.contains('field-format-note')) {
    note = document.createElement('div');
    note.className = 'field-format-note';
    el.insertAdjacentElement('afterend', note);
  }
  note.textContent = message || '';
  note.classList.toggle('field-format-bad', !!message);
  el.classList.toggle('field-format-invalid', !!message);
}

function validateFieldFormatInput(el, spec) {
  const v = (el.value || '').trim();
  // Empty is always fine. This is the "not mandatory" guarantee, and it has
  // to hold here too or the form would contradict the server.
  if (!v) { showFieldFormatMessage(el, ''); return; }
  // 410.5: a vendor's GSTIN box also takes URP (not registered for GST).
  if (el.dataset.urp === '1' && v.toUpperCase() === 'URP') { showFieldFormatMessage(el, ''); return; }
  showFieldFormatMessage(el, fieldFormatValueIsValid(spec, v) ? '' : spec.hint);
}

// 410.5: a vendor's GSTIN box (record form, quick create) takes URP for a
// supplier not registered for GST, and a vendor saved that way shows URP.
function markVendorURPInput(input, record) {
  if (!input || !vendorGSTINRequired()) return;
  input.dataset.urp = '1';
  input.setAttribute('placeholder', 'GSTIN, or URP if not registered');
  if (record && record.gst_unregistered && !String(record.gstin || '').trim() && !input.value) input.value = 'URP';
}

// vendorGSTINRequired mirrors the server's ruleMandatory: a GSTIN only where
// the field is a GSTIN, an India tenant (elsewhere it holds a TRN or VAT no.).
function vendorGSTINRequired() {
  return ((window.FIELD_META && window.FIELD_META.country) || 'IN') === 'IN';
}

// Client-side shape checks, kept deliberately loose - the server's regexes are
// authoritative and run on save. These exist to catch the obvious mistake
// while the cursor is still in the box.
function fieldFormatValueIsValid(spec, v) {
  switch (spec.key) {
    case 'email':   return /^[^\s@,;]+@[^\s@,;]+\.[A-Za-z]{2,}$/.test(v);
    case 'gstin':   return (!spec.pattern || new RegExp(spec.pattern).test(v)) && (!spec.checksum || !window.fieldChecksumOK || fieldChecksumOK(spec.checksum, v));
    case 'pan':     return v.length === 10;
    case 'ifsc':    return v.length === 11 && v[4] === '0';
    case 'pincode': return /^[1-9][0-9]{5}$/.test(v);
    case 'url':     return /^https?:\/\/[^\s]+\.[^\s]+$/.test(v);
    case 'phone':   return !/[A-Za-z]/.test(v);
    default:        return true;
  }
}

// decorateFieldFormats stamps placeholders and hints onto every recognised
// input inside a container. Idempotent - a re-render decorates the new nodes
// and leaves an already-decorated one alone.
function decorateFieldFormats(root) {
  if (!FIELD_FORMATS.length || !root) return;
  root.querySelectorAll('input').forEach(el => {
    if (el.dataset.fieldFormatDone === '1') return;
    const spec = fieldFormatFor(el);
    if (!spec) return;
    el.dataset.fieldFormatDone = '1';
    el.dataset.fieldFormatKey = spec.key;
    if (!el.getAttribute('placeholder') && spec.placeholder) el.setAttribute('placeholder', spec.placeholder);
    if (spec.max_len && !el.getAttribute('maxlength')) el.setAttribute('maxlength', String(spec.max_len));
    if (spec.key === 'email' && !el.getAttribute('inputmode')) el.setAttribute('inputmode', 'email');
    if (spec.key === 'phone' && !el.getAttribute('inputmode')) el.setAttribute('inputmode', 'tel');
    if (spec.key === 'pincode' && !el.getAttribute('inputmode')) el.setAttribute('inputmode', 'numeric');
    if (!el.getAttribute('title')) el.setAttribute('title', spec.hint);
  });
}

// One delegated pair of listeners for the whole app, so an input added by a
// modal or a line editor after this ran is covered without re-binding.
function initFieldFormatListeners() {
  document.addEventListener('input', (e) => {
    const spec = fieldFormatFor(e.target);
    if (spec) applyFieldFormatInput(e.target, spec);
    if (spec && spec.key === 'gstin' && window.fillStateFromTaxId) fillStateFromTaxId(e.target);
  }, true);

  document.addEventListener('blur', (e) => {
    const spec = fieldFormatFor(e.target);
    if (spec) validateFieldFormatInput(e.target, spec);
  }, true);
}

// openSetupDoctype navigates to a Master doctype's list, exactly as clicking
// it in the Setup flyout does. Kept in sync with renderSidebarSubmenu()'s own
// click handler (it sets the same active classes) so arriving here from a hint
// leaves the sidebar looking the way arriving here from the menu does.
window.openSetupDoctype = function (doctype, editId) {
  document.querySelectorAll('.submenu-item').forEach(i => i.classList.remove('active'));
  document.querySelectorAll('.menu-item').forEach(i => i.classList.remove('active'));
  const setupMenu = document.getElementById('menu-master-definition');
  if (setupMenu) setupMenu.classList.add('active');
  closeSubmenus();
  // Every call site of this function is a "create the missing master"
  // shortcut surfaced from inside another screen - none of them are the
  // sidebar's own Setup-menu navigation (that has its own separate click
  // handler in renderSidebarSubmenu()). Capture where we're leaving from so
  // the list this opens can offer a way back - see quickCreateReturn.
  const originTitle = document.querySelector('.page-title')?.textContent || null;
  // Stage 57.2: close an open new-record form first (keeping its values) and
  // reopen it on return; one history entry so browser Back returns.
  const modal = document.getElementById('dynamic-modal');
  let reopenForm = null;
  if (modal && modal.classList.contains('open') && !editingDocID) {
    reopenForm = { doctype: currentDoctype, values: snapshotFormValues(document.getElementById('dynamic-modal-form')) };
    if (typeof window.closeDynamicModal === 'function') window.closeDynamicModal();
  }
  quickCreateReturn = {
    forDoctype: doctype, view: currentView, label: originTitle,
    originDoctype: currentView === 'doctype-table' ? currentDoctype : null,
    reopenForm, editId,
    hash: window.location.hash,
    pushed: false
  };
  // One history entry for the detour, so the browser's Back button returns
  // to where the user came from. Normal navigation stays on replaceState
  // (saveNavState) - this is the one place a Back press has a clear meaning.
  try {
    history.pushState({ erpSetupDetour: true }, '', window.location.href);
    quickCreateReturn.pushed = true;
  } catch (e) { /* not addressable here - the Back to X link still works */ }
  currentDoctype = doctype;
  currentSearchQuery = '';
  currentTablePage = 1;
  // Stage 65.8: editId opens that record's form (PO's Edit store); saving it returns.
  Promise.resolve(renderView('doctype-table')).then(() => { if (editId) window.editDocRecord(editId); });
};

// snapshot/restoreFormValues: carry a half-filled form across a detour; a select
// whose options are not loaded yet keeps the value in data-pending-value.
function snapshotFormValues(form) {
  const values = {};
  if (!form) return values;
  form.querySelectorAll('[name]').forEach(el => {
    if (el.type === 'checkbox') values[el.name] = el.checked;
    else if (el.type !== 'file' && el.value !== '') values[el.name] = el.value;
  });
  return values;
}

function restoreFormValues(form, values) {
  if (!form || !values) return;
  Object.entries(values).forEach(([name, value]) => {
    const el = form.querySelector(`[name="${CSS.escape(name)}"]`);
    if (!el || el.readOnly) return;
    if (el.type === 'checkbox') { el.checked = !!value; return; }
    if (el.tagName === 'SELECT' && ![...el.options].some(o => o.value === value)) { el.dataset.pendingValue = value; return; }
    el.value = value;
  });
}

// performQuickCreateReturn: back to the origin view and list, reopening a
// new-record form with its values and the just-created record filled in.
async function performQuickCreateReturn(target, createdId) {
  if (target.originDoctype) {
    currentDoctype = target.originDoctype;
    currentSearchQuery = '';
    currentTablePage = 1;
  }
  await renderView(target.view);
  if (!target.reopenForm || typeof window.openDynamicModal !== 'function') return;
  currentDoctype = target.reopenForm.doctype;
  await window.openDynamicModal();
  const form = document.getElementById('dynamic-modal-form');
  restoreFormValues(form, target.reopenForm.values);
  if (createdId && form) {
    const waiting = [...form.querySelectorAll(`[data-link-doctype="${CSS.escape(target.forDoctype)}"]`)]
      .find(el => !el.value);
    if (waiting) {
      if (waiting.tagName === 'SELECT' && ![...waiting.options].some(o => o.value === createdId)) waiting.dataset.pendingValue = createdId;
      else waiting.value = createdId;
    }
  }
}

// returnFromQuickCreate: "Back to X" and post-save return, one-shot. A pushed
// detour entry is unwound with history.back(); hashchange finishes the return.
window.returnFromQuickCreate = function (createdId) {
  const target = quickCreateReturn;
  if (!target) return;
  if (createdId) target.createdId = createdId;
  if (target.pushed && history.state && history.state.erpSetupDetour) {
    history.back();
    return;
  }
  quickCreateReturn = null;
  performQuickCreateReturn(target, target.createdId);
};

// setupLink renders "Setup » Brand" as a real link into that list. Uses an
// inline onclick like the DocType Builder's own module flyout does, rather
// than introducing a second delegation scheme for one link.
function setupLink(doctype, label) {
  const text = label || `Setup &raquo; ${getDoctypeLabel(doctype)}`;
  return `<a href="#" class="empty-state-link" ${actionAttrs('openSetupDoctype', [doctype], { prevent: true })}>${text}</a>`;
}

// emptyHint is the next-step line under an empty state or an empty picker.
// `next` is either a plain string (guidance that points at a control already
// on this screen) or a doctype name to link to.
function emptyHint(next, { asLink = false } = {}) {
  const body = asLink ? setupLink(next) : next;
  return `<div class="empty-state-hint">${body}</div>`;
}

// emptyPickerHint (30.5.1): the line under a <select> or typeahead whose
// target list is empty, rendered right after the control.
function emptyPickerHint(doctype, label) {
  return `<div class="empty-state-hint">No ${escapeHTMLText(getDoctypeLabel(label || doctype))} records exist yet &mdash; ${setupLink(doctype, 'create one first')}.</div>`;
}

// Setup guidance (Stage 41): one vocabulary (SETUP_MSG), hooked once in
// attachLinkTypeahead() and renderView(); always shown when the list is
// empty, on focus otherwise, never a dialog; no link a user cannot follow
// ("ask your administrator" instead, from state.permissions).

// The whole vocabulary. Three sentences, one place.
const SETUP_MSG = {
  // Nothing exists yet and the user can fix it themselves.
  missing: (label) => `No ${label} has been set up yet.`,
  // Nothing exists yet and the user is not allowed to fix it. Deliberately
  // says who to ask and what to ask for - "contact your administrator" with
  // no object is the message people ignore.
  missingNoAccess: (label) => `No ${label} has been set up yet. You do not have access to add one &mdash; ask your administrator to set up ${label}.`,
  // Records exist; this is the quiet nudge for when none of them is the one
  // the user wants.
  addMore: (label) => `Can't find the ${label} you need?`
};

// --- deep links -----------------------------------------------------------
//   #/setup/<Doctype>  - a Master record type's list
//   #/view/<view>      - a named view, the same strings renderViewContent takes
// extra ({page, search}) is passed only by saveNavState (BLD-034); other callers
// omit it and land on page 1 with no search.
function deepLinkForDoctype(doctype, extra) {
  let link = `#/setup/${encodeURIComponent(doctype)}`;
  if (extra && (extra.page > 1 || extra.search)) {
    const qs = new URLSearchParams();
    if (extra.page > 1) qs.set('p', String(extra.page));
    if (extra.search) qs.set('q', extra.search);
    link += `?${qs.toString()}`;
  }
  return link;
}
function deepLinkForView(view, query) { return `#/view/${encodeURIComponent(view)}${query ? `?${query}` : ''}`; }

// parseDeepLink reads the current fragment, or returns null when there isn't
// one. Tolerant of a stale/hand-edited hash: an unrecognised shape is null,
// which falls through to the normal restore-last-view path. BLD-034: a
// 'setup' link's optional ?p=/q= (see deepLinkForDoctype) is parsed off
// before splitting the path on '/', so a page/search-carrying self-link
// doesn't corrupt the doctype segment.
function parseDeepLink() {
  const raw = (window.location.hash || '').replace(/^#/, '');
  if (!raw.startsWith('/')) return null;
  const [pathPart, queryPart] = raw.slice(1).split('?');
  const parts = pathPart.split('/');
  if (parts.length < 2 || !parts[1]) return null;
  const value = decodeURIComponent(parts[1]);
  if (parts[0] === 'setup') {
    const link = { kind: 'setup', doctype: value };
    if (queryPart) {
      const qs = new URLSearchParams(queryPart);
      const p = parseInt(qs.get('p'), 10);
      if (p > 1) link.page = p;
      if (qs.get('q')) link.search = qs.get('q');
    }
    return link;
  }
  if (parts[0] === 'view') return { kind: 'view', view: value, query: queryPart || '' };
  return null;
}

// navigateToDeepLink applies a parsed link. Returns false when it could not
// (an unknown doctype, or one this role cannot read) so the caller can fall
// back rather than render an empty screen with no explanation.
async function navigateToDeepLink(link) {
  if (!link) return false;
  if (link.kind === 'setup') {
    const known = state.activeDoctypes.some(d => d.name === link.doctype);
    if (!known || !canReadDoctype(link.doctype)) return false;
    // BLD-037: plain navigation, not openSetupDoctype(), whose quickCreateReturn showed a bogus
    // "Back to home" on a cold deep link; restoreActiveMenuState lights the menu instead.
    currentDoctype = link.doctype;
    // BLD-034: an actual same-tab refresh's self-written link (see
    // saveNavState) carries the page/search it left off at; a hint's or a
    // shared/bookmarked link never does (deepLinkForDoctype's other
    // callers don't pass them), so both still land clean on page 1/no
    // search exactly as before.
    currentSearchQuery = link.search || '';
    currentTablePage = link.page || 1;
    await renderView('doctype-table');
    restoreActiveMenuState('doctype-table', link.doctype);
    return true;
  }
  if (link.kind === 'view') {
    // 439.2: a pasted link to a screen whose menu entry this role cannot see
    // (operator-only, a capability, a module that is off) opened it anyway.
    const menuId = STATIC_VIEW_MENU_IDS[link.view.split(':')[0]];
    if (menuId && !isHomeActionVisible({ menuId })) return false;
    viewQuery = { route: link.view, query: link.query || '', push: false }; // 431.2
    await renderView(link.view);
    restoreActiveMenuState(link.view); // Stage 64.6: browser Back/Forward lands here too
    return true;
  }
  return false;
}

// One listener, so a hash typed/pasted into the address bar of an already-open
// tab navigates too - not only a fresh tab. Guarded on being signed in.
window.addEventListener('hashchange', () => {
  if (!localStorage.getItem('erp_token')) return;
  // Stage 57.2: Back from a setup detour lands on the entry it pushed from -
  // finish the return there (reopening the form the user was in) rather
  // than as a plain deep link, which would only show the list.
  if (quickCreateReturn && quickCreateReturn.pushed && window.location.hash === quickCreateReturn.hash) {
    const target = quickCreateReturn;
    quickCreateReturn = null;
    performQuickCreateReturn(target, target.createdId);
    return;
  }
  const link = parseDeepLink();
  if (!link) return;
  navigateToDeepLink(link).then(ok => {
    if (ok) return;
    // 319.2: a pasted link to a list this role cannot read (or that is not
    // here) did nothing, and the address bar kept it over the screen still
    // showing. Say why, and put the address back on that screen. 439.2: the
    // same for a screen.
    if (link.kind === 'view') {
      const v = link.view.split(':')[0];
      showToast(`No access to ${(LAZY_VIEW_MODULES[v] || [])[2] || 'this screen'}`, { variant: 'warning' });
    } else {
      const known = state.activeDoctypes.some(d => d.name === link.doctype);
      showToast(known ? `No access to ${getDoctypeLabel(link.doctype)}` : 'No such list', { variant: 'warning' });
    }
    history.replaceState(history.state, '', currentScreenLink());
  });
});

// --- setup status ---------------------------------------------------------

async function fetchSetupStatus() {
  try {
    const res = await apiFetch('/api/v1/setup/status');
    if (!res || !res.ok) return;
    const data = await res.json();
    const byDoctype = {};
    (data.masters || []).forEach(m => { byDoctype[m.doctype] = m; });
    state.setupStatus = { byDoctype, loaded: true };
  } catch (e) {
    // Guidance is an enhancement; failing to load it must never break a
    // screen. Everything downstream treats "not loaded" as "no hint".
    console.error('Error fetching setup status:', e);
  }
}

// refreshSetupStatus is called after a master record is created so a hint that
// said "no Vendors" stops saying it the moment one exists.
async function refreshSetupStatus() {
  if (!state.setupStatus.loaded) return;
  await fetchSetupStatus();
}

// isDoctypeSetUp answers the question every hint asks. `undefined` (not
// loaded, or a doctype the status query didn't return) counts as set up, so an
// unknown never produces a false alarm.
function isDoctypeSetUp(doctype) {
  const entry = state.setupStatus.byDoctype[doctype];
  if (!entry) return true;
  return (entry.active || 0) > 0;
}

// --- the standard hint ----------------------------------------------------

// setupOpenLinks renders the pair of affordances every hint ends with: an
// inline link that navigates in place, and an explicit open-in-new-tab button.
//
// Both are real <a href>s to the deep link, so ctrl/middle-click and "Open
// link in new tab" work; the in-place one cancels the default click so no
// fragment is pushed onto the history stack.
function setupOpenLinks(doctype, inlineLabel) {
  const href = deepLinkForDoctype(doctype);
  const label = escapeHTMLText(getDoctypeLabel(doctype));
  return `<a href="${href}" class="empty-state-link" ${actionAttrs('openSetupDoctype', [doctype], { prevent: true })}>${inlineLabel}</a>` +
    `<a href="${href}" target="_blank" rel="noopener" class="setup-hint-newtab" title="Open ${label} setup in a new tab" aria-label="Open ${label} setup in a new tab">` +
    `<svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" aria-hidden="true">` +
    `<path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"></path><polyline points="15 3 21 3 21 9"></polyline><line x1="10" y1="14" x2="21" y2="3"></line>` +
    `</svg></a>`;
}

// setupHintHTML is the standard hint, in whichever of the three forms applies.
// `mode` is 'missing' (nothing exists) or 'addMore' (records exist, this is
// the quiet nudge).
function setupHintHTML(doctype, mode) {
  const label = escapeHTMLText(getDoctypeLabel(doctype));
  if (!canCreateDoctype(doctype)) {
    // The no-access sentence shows for a missing master (why they are stuck),
    // not for addMore (noise to someone who cannot create one).
    return mode === 'missing'
      ? `<span class="setup-hint-text setup-hint-blocked">${SETUP_MSG.missingNoAccess(label)}</span>`
      : '';
  }
  if (mode === 'missing') {
    return `<span class="setup-hint-text">${SETUP_MSG.missing(label)}</span> ${setupOpenLinks(doctype, `Set up ${label}`)}`;
  }
  return `<span class="setup-hint-text">${SETUP_MSG.addMore(label)}</span> ${setupOpenLinks(doctype, `Add a ${label}`)}`;
}

// attachSetupHint puts the standard hint under one picker and keeps it right.
//
// Called from attachLinkTypeahead, which is why every picker in the app gets
// it without a single call site changing. Idempotent - re-attaching to the
// same input (a screen that re-renders) replaces the hint rather than
// stacking a second one.
function attachSetupHint(inputEl, doctype, onCreate) {
  if (!inputEl || !doctype || !inputEl.parentElement) return;

  let hint = inputEl.parentElement.querySelector(`[data-setup-hint="${doctype}"]`);
  if (!hint) {
    hint = document.createElement('div');
    hint.className = 'setup-hint';
    hint.setAttribute('data-setup-hint', doctype);
    inputEl.insertAdjacentElement('afterend', hint);
  }

  const paint = (focused) => {
    // Only Master record types are in setupStatus. A picker whose target is a
    // transaction (a GRN picking its Purchase Order) gets no hint at all -
    // "set up Purchase Orders" is not advice, and inventing a hint for a
    // doctype we know nothing about is exactly the noise this avoids.
    if (!state.setupStatus.byDoctype[doctype]) { hint.innerHTML = ''; hint.classList.remove('visible'); return; }
    const missing = !isDoctypeSetUp(doctype);
    // Missing is always shown - the user cannot proceed and needs to know.
    // Present is shown only on focus, so a form with eight pickers isn't
    // eight permanent lines of advice nobody asked for.
    if (!missing && !focused) { hint.innerHTML = ''; hint.classList.remove('visible'); return; }
    const html = setupHintHTML(doctype, missing ? 'missing' : 'addMore');
    hint.innerHTML = html;
    hint.classList.toggle('visible', !!html);
    hint.classList.toggle('setup-hint-missing', missing);
    // Stage 57.2: a field hint creates the record inline and fills the field.
    const primary = hint.querySelector('a.empty-state-link');
    if (primary) {
      ['data-act', 'data-act-args', 'data-act-prevent'].forEach(a => primary.removeAttribute(a));
      primary.addEventListener('mousedown', (e) => e.preventDefault()); // keep focus, so blur does not repaint it away
      primary.addEventListener('click', (e) => {
        e.preventDefault();
        const typed = typedTextOf(inputEl).trim();
        onCreate ? onCreate(typed) : quickCreateIntoInput(inputEl, doctype, typed);
      });
    }
  };

  paint(false);
  inputEl.addEventListener('focus', () => paint(true));
  // A click inside the hint (the link) must not tear it down before the click
  // lands, so the blur repaint is deferred a tick.
  inputEl.addEventListener('blur', () => setTimeout(() => paint(false), 150));
}

// --- module-level banner --------------------------------------------------
//
// The per-field hint answers "this one picker is empty". It cannot answer
// "this whole screen will not work until you set two other things up first",
// because the user meets that wall before touching any field. VIEW_SETUP_PREREQS
// is that second answer: the masters each screen genuinely needs.
//
// Kept deliberately short per view - only what the screen truly cannot work
// without. A banner listing eight things is the nag this is trying not to be.
const VIEW_SETUP_PREREQS = {
  'pos': ['Location', 'Item'],
  'purchase-orders': ['Vendor', 'Item'],
  'purchase-requisitions': ['Item'],
  'grn': ['Vendor', 'Location'],
  'purchase-returns': ['Vendor'],
  'asn': ['Vendor', 'Location'],
  'rfq': ['Vendor', 'Item'],
  'putaway': ['Location', 'Bin'],
  'bin-conditions': ['Bin'],
  'bin-tools': ['Location'],
  'cycle-count': ['Location', 'Bin'],
  'lpn': ['Bin'],
  'bin-replenishment': ['Location', 'Bin'],
  'location-movement': ['Location', 'Bin'],
  'wave-picking': ['Location'],
  'oms': ['Item', 'Location'],
  'manufacturing': ['Item', 'Location'],
  'hr': ['Employee'],
  'assets': ['Location'],
  'expenses': ['Employee'],
  'pim': ['Item'],
  'stickers': ['Item']
};

// Stage 45: no dismiss. Previously a click on the banner's x hid it for the
// rest of the browser session (sessionStorage) - the user asked for that to
// go away entirely: as long as a screen's prerequisites are genuinely unmet,
// the banner is not something the user should be able to make disappear
// while the underlying gap is still there, every visit.
//
// renderSetupBanner prepends the banner to a rendered view when that view's
// prerequisites are not met. Called from renderView, so no screen has to
// remember to do it.
function renderSetupBanner(view) {
  const root = document.getElementById('view-root');
  if (!root || !state.setupStatus.loaded) return;
  const existing = document.getElementById('setup-banner');
  if (existing) existing.remove();

  const prereqs = (VIEW_SETUP_PREREQS[view] || [])
    .filter(dt => state.setupStatus.byDoctype[dt])
    .filter(dt => !isDoctypeSetUp(dt));
  if (prereqs.length === 0) return;

  const canFixAny = prereqs.some(canCreateDoctype);
  const banner = document.createElement('div');
  banner.id = 'setup-banner';
  banner.className = 'setup-banner' + (canFixAny ? '' : ' setup-banner-blocked');
  banner.innerHTML = `
    <div class="setup-banner-body">
      <strong>This screen needs some setup first.</strong>
      <ul class="setup-banner-list">
        ${prereqs.map(dt => `<li>${setupHintHTML(dt, 'missing')}</li>`).join('')}
      </ul>
    </div>
  `;
  root.insertBefore(banner, root.firstChild);
}

// ===========================================================================
// Country-driven phone input rules (Stage 41)
//
// The server cleans and validates every phone number regardless (see
// engines/phone.go). This makes the browser agree with it *while typing*, so
// "phone numbers are 10 digits here" is something the field enforces rather
// than something a rejection message explains afterwards.
// ===========================================================================

// phoneRule returns the tenant's rule, or null before /api/v1/localization has
// landed - in which case nothing is restricted, which is the safe direction.
function phoneRule() {
  return (state.localization && state.localization.rule) || null;
}

// isPhoneFieldName mirrors engines.IsPhoneField. The token list comes from the
// server rather than being retyped here, so the two cannot drift.
function isPhoneFieldName(name) {
  const n = String(name || '').toLowerCase();
  if (!n || isDerivedCompanionField(n)) return false;
  // The country-specific decorator must honor the same semantics as the
  // format matcher; "mobile-pick-wave-id" is a wave, not a phone number.
  const semantic = fieldSemantic(name); // 188.1: raw name keeps camelCase words
  if (semantic) return semantic === 'phone';
  // Missing semantic metadata must not install a destructive input filter.
  if (!Object.keys(FIELD_SEMANTICS).length) return false;
  const tokens = (state.localization && state.localization.phone_field_tokens) || [];
  return tokens.some(t => n.includes(t));
}

// applyPhoneInputRule turns one text input into a phone input: numeric
// keyboard on mobile, a live filter that drops anything that isn't a digit
// (or a single leading +), a hard digit cap, and an inline hint naming the
// expected length.
//
// The cap is the country's own maximum - 10 for India. A number typed with a
// leading '+' is an explicit international number, so it is capped at E.164's
// 15 digits instead and left for the server to resolve: refusing to let
// someone type a foreign number would defeat the point of accepting foreign
// orders at all.
function applyPhoneInputRule(input) {
  const rule = phoneRule();
  if (!input || !rule || input.dataset.phoneRuleApplied === '1') return;
  input.dataset.phoneRuleApplied = '1';
  input.setAttribute('inputmode', 'tel');
  input.setAttribute('autocomplete', 'tel');
  if (!input.placeholder) input.placeholder = `e.g. ${rule.example}`;

  const clean = () => {
    const raw = input.value;
    const plus = raw.trim().startsWith('+') ? '+' : '';
    let digits = raw.replace(/[^0-9]/g, '');
    const limit = plus ? 15 : rule.max_length;
    if (digits.length > limit) digits = digits.slice(0, limit);
    const next = plus + digits;
    if (next !== raw) {
      // Preserve the caret when the edit was a pure strip at the end, which
      // is the overwhelmingly common case (typing, or pasting a formatted
      // number). Anything else just goes to the end - acceptable, and far
      // less annoying than the caret jumping on every keystroke.
      const atEnd = input.selectionStart === raw.length;
      input.value = next;
      if (!atEnd) {
        const pos = Math.min(input.selectionStart || next.length, next.length);
        try { input.setSelectionRange(pos, pos); } catch (e) { /* not a text input */ }
      }
    }
  };

  input.addEventListener('input', clean);
  input.addEventListener('blur', clean);
  clean();

  // The hint sits under the field so the rule is visible before the first
  // keystroke, not only after a rejection. A compact field (the till's Mobile
  // box, ask 215.1) opts out with data-phone-hint="off"; its placeholder says it.
  if (input.dataset.phoneHint === 'off' || !input.parentElement || input.parentElement.querySelector('.phone-rule-hint')) return;
  const hint = document.createElement('div');
  hint.className = 'empty-state-hint phone-rule-hint';
  hint.innerHTML = `${escapeHTMLText(rule.name)} numbers are ${escapeHTMLText(rule.length_label)}. ` +
    `For another country, start with <code>+</code> and its dialling code.`;
  input.insertAdjacentElement('afterend', hint);
}

// applyPhoneRulesIn sweeps a container and wires every phone-shaped field in
// it. One call per rendered form beats remembering to wire each field.
function applyPhoneRulesIn(container) {
  if (!container || !phoneRule()) return;
  container.querySelectorAll('input[type="text"], input[type="tel"], input:not([type])').forEach(input => {
    const semantic = fieldSemantic(input.name) || fieldSemantic(input.id);
    if (semantic && semantic !== 'phone') return;
    if (isPhoneFieldName(input.name) || isPhoneFieldName(input.id)) applyPhoneInputRule(input);
  });
}

// Auth: login screen, logout, and app-shell visibility

// Holds the short-lived enrollment/challenge token between the initial
// username+password submit and the follow-up TOTP code submit, for
// MFA-mandatory roles (see engines.RequiresMFA / Stage 13.3). Never
// persisted - it's only good for one MFA step and expires in minutes.
let pendingMFAToken = null;

function showLoginScreen() {
  document.getElementById('login-screen').classList.remove('hidden');
  document.getElementById('app-root').classList.add('hidden');
  document.title = 'Sign in | Wholeops';
  loadViewModule('/shell-identity.js').catch(() => {}); // 130.7: environment badge
  // Always land back on the username/password step, not a stale MFA screen
  // left over from a previous, unfinished login attempt.
  pendingMFAToken = null;
  pendingSessionData = null;
  passwordChangeShowing = false;
  document.getElementById('password-change-form')?.classList.add('hidden');
  showLoginStep('login-form'); // 186.2
  document.getElementById('mfa-enroll-screen').classList.add('hidden');
  document.getElementById('mfa-challenge-screen').classList.add('hidden');
  document.getElementById('mfa-recovery-screen').classList.add('hidden');
  setRecoveryCodeMode(false);
}

// 32.5: the session earned by an MFA step, parked while the display-once
// recovery codes are on screen. Held in memory only - the token must not
// reach localStorage until the user has actually acknowledged the codes,
// otherwise a refresh mid-screen would enter the app and the codes would be
// lost for good (the server keeps only their hashes).
let pendingSessionData = null;

// showPasswordChangeScreen (Stage 57.17): forced "set your own password" after
// an administrator chose it. apiMiddleware enforces the same on every call.
let passwordChangeShowing = false;
function showPasswordChangeScreen() {
  if (passwordChangeShowing) return;
  passwordChangeShowing = true;
  document.getElementById('app-root').classList.add('hidden');
  document.getElementById('login-screen').classList.remove('hidden');
  document.title = 'Sign in | Wholeops';
  ['login-form', 'mfa-enroll-screen', 'mfa-challenge-screen'].forEach(id => document.getElementById(id)?.classList.add('hidden'));
  document.querySelectorAll('.login-card > .login-subtitle').forEach(el => el.classList.add('hidden'));
  const form = document.getElementById('password-change-form');
  form.reset();
  document.getElementById('pwchange-error').classList.add('hidden');
  form.classList.remove('hidden');
  document.getElementById('pwchange-current').focus();
}

async function handlePasswordChangeSubmit(event) {
  event.preventDefault();
  const errorEl = document.getElementById('pwchange-error');
  const fail = (msg) => { errorEl.textContent = msg; errorEl.classList.remove('hidden'); };
  errorEl.classList.add('hidden');
  const current = document.getElementById('pwchange-current').value;
  const next = document.getElementById('pwchange-new').value;
  const confirm = document.getElementById('pwchange-confirm').value;
  if (!current || !next) return fail('Enter the password you signed in with and a new one.');
  if (next !== confirm) return fail('The two new passwords do not match.');
  if (next === current) return fail('Choose a password different from the one you were given.');
  const btn = document.getElementById('pwchange-submit');
  btn.disabled = true;
  try {
    const res = await apiFetch('/api/v1/me/change-password', {
      method: 'POST',
      body: JSON.stringify({ current_password: current, new_password: next })
    });
    if (!res) return;
    if (!res.ok) return fail(await getErrorMessage(res, 'Could not set the new password.'));
    const data = await res.json().catch(() => ({}));
    if (data.token) localStorage.setItem('erp_token', data.token);
    passwordChangeShowing = false;
    document.getElementById('password-change-form').classList.add('hidden');
    document.querySelectorAll('.login-card > .login-subtitle').forEach(el => el.classList.remove('hidden'));
    document.getElementById('login-form').classList.remove('hidden');
    showApp();
    init();
    showToast('Your new password is set.', { variant: 'success' });
  } finally {
    btn.disabled = false;
  }
}

// 186.2: Forgot password. The e-mailed link opens /#password_reset?token=...
// (handleForgotPassword): in the hash, the token never reaches a server or
// proxy log, and bootstrap clears it from the address bar at once.
let resetToken = '';
function showLoginStep(id) {
  ['login-form', 'forgot-form', 'reset-form'].forEach(f => document.getElementById(f)?.classList.toggle('hidden', f !== id));
  document.querySelectorAll('.login-card > .login-subtitle').forEach(el => el.classList.toggle('hidden', id !== 'login-form'));
}

function showForgotForm() {
  document.getElementById('forgot-form').reset();
  ['forgot-sent', 'forgot-error'].forEach(id => document.getElementById(id).classList.add('hidden'));
  document.getElementById('forgot-submit').disabled = false;
  document.getElementById('forgot-user').value = document.getElementById('login-username').value.trim();
  showLoginStep('forgot-form');
  document.getElementById('forgot-user').focus();
}

async function handleForgotSubmit(event) {
  event.preventDefault();
  const errorEl = document.getElementById('forgot-error');
  const fail = (msg) => { errorEl.textContent = msg; errorEl.classList.remove('hidden'); btn.disabled = false; };
  const btn = document.getElementById('forgot-submit');
  const user = document.getElementById('forgot-user').value.trim();
  errorEl.classList.add('hidden');
  if (!user) return fail('Enter your username or e-mail.');
  btn.disabled = true;
  try {
    const res = await fetch('/api/v1/auth/forgot-password', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Tenant-ID': localStorage.getItem('erp_tenant_id') || 'default' },
      body: JSON.stringify({ username_or_email: user })
    });
    if (!res.ok) return fail(await getErrorMessage(res, 'Could not send the link. Try again.'));
    // The same reply whether or not the account exists (no enumeration).
    const sent = document.getElementById('forgot-sent');
    sent.textContent = 'If that account has an e-mail, the link is on its way. No e-mail on file? Ask an administrator.';
    sent.classList.remove('hidden');
  } catch {
    fail('Unable to reach the server. Please try again.');
  }
}

function showResetForm(token) {
  resetToken = token;
  document.getElementById('app-root').classList.add('hidden');
  document.getElementById('login-screen').classList.remove('hidden');
  document.title = 'Sign in | Wholeops';
  document.getElementById('reset-form').reset();
  document.getElementById('reset-error').classList.add('hidden');
  showLoginStep('reset-form');
  document.getElementById('reset-new').focus();
}

async function handleResetSubmit(event) {
  event.preventDefault();
  const errorEl = document.getElementById('reset-error');
  const fail = (msg) => { errorEl.textContent = msg; errorEl.classList.remove('hidden'); };
  errorEl.classList.add('hidden');
  const next = document.getElementById('reset-new').value;
  if (!next) return fail('Enter a new password.');
  if (next !== document.getElementById('reset-confirm').value) return fail('The two passwords do not match.');
  const btn = document.getElementById('reset-submit');
  btn.disabled = true;
  try {
    const res = await fetch('/api/v1/auth/reset-password', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Tenant-ID': localStorage.getItem('erp_tenant_id') || 'default' },
      body: JSON.stringify({ token: resetToken, new_password: next })
    });
    if (!res.ok) return fail(await getErrorMessage(res, 'Could not set the new password.'));
    resetToken = '';
    showLoginScreen();
    showToast('Your new password is set. Sign in with it.', { variant: 'success' });
  } catch {
    fail('Unable to reach the server. Please try again.');
  } finally {
    btn.disabled = false;
  }
}

function showApp() {
  document.getElementById('login-screen').classList.add('hidden');
  document.getElementById('app-root').classList.remove('hidden');
  updateSidebarUserInfo();
  resumeMyTasks();
}

// 297.3: the Tasks button (task-progress.js). A screen that queues a long task
// calls trackTask(id, label) - id is "job:<id>" or "export:<id>" - and the bar
// runs in the top bar while the user works elsewhere. The module loads only
// when a task exists: this browser keeps a running task's id until it ends,
// so a reload or a second tab picks the bar up again, and a tab with nothing
// running asks the server nothing.
function myTasksKey() {
  return `erp_tasks:${localStorage.getItem('erp_tenant_id') || 'default'}:${localStorage.getItem('erp_username') || ''}`;
}
function trackTask(id, label) {
  return loadViewModule('/task-progress.js').then(m => m.tasksStart(id, label)).catch(() => {});
}
// watchTasks(fn): a screen shows its own task's live bar again when the user
// comes back to it. Returns a stop function; nothing loads while no task runs.
function watchTasks(fn) {
  let stop = () => {};
  let stopped = false;
  if (loadedViewModules.has('/task-progress.js') || hasMyTasks()) {
    loadViewModule('/task-progress.js').then(m => { if (!stopped) stop = m.tasksWatch(fn); }).catch(() => {});
  }
  return () => { stopped = true; stop(); };
}
function hasMyTasks() {
  try { return (localStorage.getItem(myTasksKey()) || '[]') !== '[]'; } catch (_) { return false; }
}
function resumeMyTasks() {
  if (hasMyTasks()) loadViewModule('/task-progress.js').then(m => m.tasksResume()).catch(() => {});
}
window.addEventListener('storage', e => { if (e.key === myTasksKey() && e.newValue) resumeMyTasks(); });

// Stage 82: the industry profile is chosen in Configuration → Industry
// (view-admin.js renderConfigIndustry), not in the top bar.

function updateSidebarUserInfo() {
  const username = localStorage.getItem('erp_username') || '';
  const role = localStorage.getItem('erp_role') || '';
  const avatarEl = document.getElementById('sidebar-avatar');
  const nameEl = document.getElementById('sidebar-username');
  const roleEl = document.getElementById('sidebar-role');
  const popoverNameEl = document.getElementById('account-popover-name');
  const popoverRoleEl = document.getElementById('account-popover-role');
  if (nameEl) nameEl.textContent = username;
  if (roleEl) roleEl.textContent = role;
  if (popoverNameEl) popoverNameEl.textContent = username;
  if (popoverRoleEl) popoverRoleEl.textContent = role;
  if (avatarEl) avatarEl.textContent = (username.slice(0, 2) || '??').toUpperCase();
}

// Fetches the logged-in user's own profile (email, linked employee, saved
// idle-timeout preference) once per session - used to fill in the account
// popover's email line and to seed the idle-timeout auto-logout timer.
// Silent no-op on failure (e.g. offline): the sidebar already has
// username/role from localStorage, this is just the enrichment layer.
async function fetchAndApplyProfile() {
  const res = await apiFetch('/api/v1/me');
  if (!res || !res.ok) return;
  const data = await res.json();
  state.profile = data;
  loadViewModule('/shell-identity.js').then(m => m.applyCompanyName(data.company_name)).catch(() => {});
  const emailEl = document.getElementById('account-popover-email');
  if (emailEl) emailEl.textContent = data.email || '';
  setupIdleTimeout(data.idle_timeout_minutes);
  // Reconcile the theme with the server-stored per-user preference (the source
  // of truth across devices) - applies + re-caches locally, no write-back.
  if (data.theme_preference) setTheme(data.theme_preference, false);
}

function logout(message) {
  stopIdleTimeout();
  const overlay = document.getElementById('signout-overlay');
  if (overlay) overlay.classList.remove('hidden');
  // 162.15: end the session on the server too (plain fetch: a refused token must not loop back here).
  const tok = localStorage.getItem('erp_token');
  if (tok) fetch('/api/v1/auth/logout', { method: 'POST', keepalive: true, headers: { 'X-Tenant-ID': localStorage.getItem('erp_tenant_id') || 'default', Authorization: 'Bearer ' + tok } }).catch(() => {});
  localStorage.removeItem('erp_token');
  localStorage.removeItem('erp_username');
  localStorage.removeItem('erp_role');
  sessionStorage.removeItem('erp_shell');
  state.profile = null;
  setTimeout(() => {
    if (overlay) overlay.classList.add('hidden');
    showLoginScreen();
    if (message) {
      showCustomAlert(message, 'Signed Out');
    }
  }, 500);
}

// Idle auto-logout (Stage 21) from the Profile preference; 0 = never, only
// the JWT's own expiry applies. Stage 67.1: last activity is shared across
// tabs, so an idle tab no longer signs out the one in use.
let idleTimeoutTimer = null;
let idleTimeoutMinutes = 0;
let idleActivityNotedAt = 0;
const IDLE_ACTIVITY_EVENTS = ['mousemove', 'keydown', 'click', 'scroll', 'wheel', 'touchstart'];
const IDLE_ACTIVITY_KEY = 'erp_last_activity';

function noteIdleActivity() {
  const now = Date.now();
  if (now - idleActivityNotedAt < 5000) return;
  idleActivityNotedAt = now;
  localStorage.setItem(IDLE_ACTIVITY_KEY, String(now));
}

function armIdleTimer() {
  if (!idleTimeoutMinutes) return;
  if (idleTimeoutTimer) clearTimeout(idleTimeoutTimer);
  const lastActivity = Math.max(idleActivityNotedAt, parseInt(localStorage.getItem(IDLE_ACTIVITY_KEY), 10) || 0);
  const remainingMs = lastActivity + idleTimeoutMinutes * 60 * 1000 - Date.now();
  if (remainingMs <= 0) {
    logout('You were signed out due to inactivity.');
    return;
  }
  idleTimeoutTimer = setTimeout(armIdleTimer, remainingMs);
}

function setupIdleTimeout(minutes) {
  stopIdleTimeout();
  idleTimeoutMinutes = minutes || 0;
  if (!idleTimeoutMinutes) return;
  IDLE_ACTIVITY_EVENTS.forEach(evt => document.addEventListener(evt, noteIdleActivity, { capture: true, passive: true }));
  idleActivityNotedAt = 0;
  noteIdleActivity();
  armIdleTimer();
}

function stopIdleTimeout() {
  if (idleTimeoutTimer) clearTimeout(idleTimeoutTimer);
  idleTimeoutTimer = null;
  IDLE_ACTIVITY_EVENTS.forEach(evt => document.removeEventListener(evt, noteIdleActivity, { capture: true }));
}

async function handleLoginSubmit(event) {
  event.preventDefault();
  const username = document.getElementById('login-username').value.trim();
  const password = document.getElementById('login-password').value;
  const errorEl = document.getElementById('login-error');
  const submitBtn = document.getElementById('login-submit-btn');
  errorEl.classList.add('hidden');
  submitBtn.disabled = true;

  try {
    const tenantID = localStorage.getItem('erp_tenant_id') || 'default';
    const res = await fetch('/api/v1/login', {
      method: 'POST',
      // 195.1: a browser driven by automation says so; the server then wants Guide's key.
      headers: Object.assign({ 'Content-Type': 'application/json', 'X-Tenant-ID': tenantID }, navigator.webdriver ? { 'X-ERP-Automated': '1' } : {}),
      body: JSON.stringify({ username, password, device_token: localStorage.getItem('erp_mfa_device:' + username) || '' })
    });
    const data = await res.json();
    if (!res.ok) {
      errorEl.textContent = data.error || 'Login failed. Please check your credentials.';
      errorEl.classList.remove('hidden');
      return;
    }

    if (data.mfa_enrollment_required) {
      pendingMFAToken = data.enrollment_token;
      await startMFAEnrollment();
      return;
    }
    if (data.mfa_required) {
      pendingMFAToken = data.challenge_token;
      document.getElementById('login-form').classList.add('hidden');
      document.getElementById('mfa-challenge-screen').classList.remove('hidden');
      // 125.8: remember this device, for the client's days (0 = off).
      document.getElementById('mfa-remember-days').textContent = data.remember_days;
      document.getElementById('mfa-remember-row').classList.toggle('hidden', !data.remember_days);
      if (data.passkey_available) loadViewModule('/passkey-client.js').then((m) => m.offerPasskey(document.getElementById('mfa-challenge-screen'), data.challenge_token, completeLogin)); // 49.2.3
      return;
    }

    completeLogin(data);
  } catch (err) {
    errorEl.textContent = 'Unable to reach the server. Please try again.';
    errorEl.classList.remove('hidden');
  } finally {
    submitBtn.disabled = false;
  }
}

// completeLogin stores the session (and a remembered device) and enters the app.
function completeLogin(data) {
  if (data.device_token) localStorage.setItem('erp_mfa_device:' + data.user, data.device_token);
  localStorage.setItem('erp_token', data.token);
  localStorage.setItem('erp_username', data.user);
  localStorage.setItem('erp_role', data.role);
  pendingMFAToken = null;
  document.getElementById('login-form').reset();
  document.getElementById('mfa-enroll-form').reset();
  document.getElementById('mfa-challenge-form').reset();
  setRecoveryCodeMode(false);
  // Stage 57.17: an administrator chose this password - set your own first.
  if (data.password_change_required === 'true') {
    showPasswordChangeScreen();
    return;
  }
  showApp();
  init();

  // 32.5: a recovery code means the authenticator is likely gone - say what to do.
  if (data.used_recovery_code) {
    const left = Number(data.recovery_codes_remaining || 0);
    showToast(
      `Signed in with a recovery code - ${left} left. Open Profile to set up a new authenticator device.`,
      { variant: left <= 2 ? 'danger' : 'warning', title: 'Two-factor recovery', ms: 12000 });
  }
}

// startMFAEnrollment: a fresh TOTP secret and the first-time setup screen.
async function startMFAEnrollment() {
  const errorEl = document.getElementById('login-error');
  try {
    const res = await fetch('/api/v1/auth/mfa/enroll', {
      method: 'POST',
      headers: { 'Authorization': `Bearer ${pendingMFAToken}` }
    });
    const data = await res.json();
    if (!res.ok) {
      errorEl.textContent = data.error || 'Failed to start MFA enrollment. Please try logging in again.';
      errorEl.classList.remove('hidden');
      pendingMFAToken = null;
      return;
    }
    document.getElementById('mfa-enroll-secret').textContent = data.secret;
    document.getElementById('login-form').classList.add('hidden');
    document.getElementById('mfa-enroll-screen').classList.remove('hidden');
  } catch (err) {
    errorEl.textContent = 'Unable to reach the server. Please try again.';
    errorEl.classList.remove('hidden');
  }
}

async function submitMFACode(url, codeInputId, errorElId, submitBtnId) {
  const code = document.getElementById(codeInputId).value.trim();
  const errorEl = document.getElementById(errorElId);
  const submitBtn = document.getElementById(submitBtnId);
  errorEl.classList.add('hidden');
  submitBtn.disabled = true;
  try {
    const res = await fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'Authorization': `Bearer ${pendingMFAToken}` },
      body: JSON.stringify({ code, remember_device: document.getElementById('mfa-remember').checked })
    });
    const data = await res.json();
    if (!res.ok) {
      errorEl.textContent = data.error || 'Invalid code. Please try again.';
      errorEl.classList.remove('hidden');
      return;
    }
    // 32.5: enrollment's recovery codes are shown once, before the app.
    if (Array.isArray(data.recovery_codes) && data.recovery_codes.length) {
      pendingSessionData = data;
      showRecoveryCodesScreen(data.recovery_codes);
      return;
    }
    completeLogin(data);
  } catch (err) {
    errorEl.textContent = 'Unable to reach the server. Please try again.';
    errorEl.classList.remove('hidden');
  } finally {
    submitBtn.disabled = false;
  }
}

async function handleMFAEnrollSubmit(event) {
  event.preventDefault();
  await submitMFACode('/api/v1/auth/mfa/activate', 'mfa-enroll-code', 'mfa-enroll-error', 'mfa-enroll-submit-btn');
}

async function handleMFAChallengeSubmit(event) {
  event.preventDefault();
  await submitMFACode('/api/v1/auth/mfa/verify', 'mfa-challenge-code', 'mfa-challenge-error', 'mfa-challenge-submit-btn');
}

// --- 32.5: MFA recovery codes: sign in with one, save them, change device.

// setRecoveryCodeMode switches the one code input between TOTP and recovery code.
function setRecoveryCodeMode(on) {
  const input = document.getElementById('mfa-challenge-code');
  const label = document.querySelector('label[for="mfa-challenge-code"]');
  const hint = document.getElementById('mfa-challenge-hint');
  if (!input || !label || !hint) return;
  if (on) {
    input.setAttribute('pattern', '[A-Za-z0-9 -]{10,14}');
    input.setAttribute('maxlength', '14');
    input.setAttribute('inputmode', 'text');
    input.setAttribute('autocomplete', 'off');
    input.setAttribute('placeholder', 'XXXXX-XXXXX');
    label.textContent = 'Recovery code';
    hint.innerHTML = 'Have your phone? <a href="#" id="mfa-use-totp-link">Use an authenticator code</a>';
    document.getElementById('mfa-use-totp-link').addEventListener('click', (e) => { e.preventDefault(); setRecoveryCodeMode(false); });
  } else {
    input.setAttribute('pattern', '[0-9]{6}');
    input.setAttribute('maxlength', '6');
    input.setAttribute('inputmode', 'numeric');
    input.setAttribute('autocomplete', 'one-time-code');
    input.removeAttribute('placeholder');
    label.textContent = '6-digit code';
    hint.innerHTML = 'Lost your phone? <a href="#" id="mfa-use-recovery-link">Use a recovery code</a>';
    document.getElementById('mfa-use-recovery-link').addEventListener('click', (e) => { e.preventDefault(); setRecoveryCodeMode(true); });
  }
  input.value = '';
}

// showRecoveryCodesScreen renders the display-once list and gates the
// Continue button on the acknowledgement checkbox - the one moment these
// codes are recoverable, since the server stores only their hashes.
function showRecoveryCodesScreen(codes) {
  document.getElementById('mfa-recovery-codes').textContent = codes.join('\n');
  document.getElementById('login-form').classList.add('hidden');
  document.getElementById('mfa-enroll-screen').classList.add('hidden');
  document.getElementById('mfa-challenge-screen').classList.add('hidden');
  const ack = document.getElementById('mfa-recovery-ack');
  const cont = document.getElementById('mfa-recovery-continue-btn');
  ack.checked = false;
  cont.disabled = true;
  document.getElementById('mfa-recovery-screen').classList.remove('hidden');
}

function recoveryCodesText() {
  return document.getElementById('mfa-recovery-codes').textContent;
}

// downloadRecoveryCodes writes the codes to a local .txt via an object URL -
// no server round-trip and no new dependency, the same approach the report
// exports already take.
function downloadRecoveryCodes() {
  const blob = new Blob(
    ['Wholeops ERP two-factor recovery codes\n' +
     'Each code can be used once, in place of your authenticator code.\n\n' +
     recoveryCodesText() + '\n'],
    { type: 'text/plain' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = 'wholeops-erp-recovery-codes.txt';
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
}

function bindRecoveryCodeScreen() {
  const ack = document.getElementById('mfa-recovery-ack');
  const cont = document.getElementById('mfa-recovery-continue-btn');
  ack.addEventListener('change', () => { cont.disabled = !ack.checked; });
  cont.addEventListener('click', () => {
    const data = pendingSessionData;
    pendingSessionData = null;
    document.getElementById('mfa-recovery-screen').classList.add('hidden');
    if (data) completeLogin(data);
  });
  document.getElementById('mfa-recovery-copy-btn').addEventListener('click', async () => {
    try {
      await navigator.clipboard.writeText(recoveryCodesText());
      showToast('Recovery codes copied to the clipboard', { variant: 'success' });
    } catch (err) {
      showToast('Could not copy - please select the codes and copy them manually', { variant: 'warning' });
    }
  });
  document.getElementById('mfa-recovery-download-btn').addEventListener('click', downloadRecoveryCodes);
  document.getElementById('mfa-use-recovery-link').addEventListener('click', (e) => { e.preventDefault(); setRecoveryCodeMode(true); });
}

function bootstrap() {
  document.getElementById('login-form').addEventListener('submit', handleLoginSubmit);
  document.getElementById('mfa-enroll-form').addEventListener('submit', handleMFAEnrollSubmit);
  document.getElementById('mfa-challenge-form').addEventListener('submit', handleMFAChallengeSubmit);
  document.getElementById('password-change-form').addEventListener('submit', handlePasswordChangeSubmit);
  document.getElementById('pwchange-signout').addEventListener('click', () => {
    passwordChangeShowing = false;
    document.getElementById('password-change-form').classList.add('hidden');
    document.querySelectorAll('.login-card > .login-subtitle').forEach(el => el.classList.remove('hidden'));
    logout();
  });
  bindRecoveryCodeScreen();
  // 186.2: Forgot password and the e-mailed reset link.
  document.getElementById('login-forgot-link').addEventListener('click', (e) => { e.preventDefault(); showForgotForm(); });
  document.getElementById('forgot-form').addEventListener('submit', handleForgotSubmit);
  document.getElementById('forgot-back').addEventListener('click', showLoginScreen);
  document.getElementById('reset-form').addEventListener('submit', handleResetSubmit);
  document.getElementById('reset-back').addEventListener('click', showLoginScreen);
  const reset = /^#password_reset\?token=([0-9a-f]+)$/.exec(location.hash);
  if (reset) {
    history.replaceState(null, '', location.pathname + location.search);
    showResetForm(reset[1]);
    return;
  }

  // 125.2: Control Panel Open (view-handoff.js).
  const handoff = /^#operator_handoff=([\w-]+)$/.exec(location.hash);
  if (handoff) {
    history.replaceState(null, '', location.pathname + location.search);
    loadViewModule('./view-handoff.js').then(m => m.redeemOperatorHandoff(handoff[1]));
    return;
  }
  if (localStorage.getItem('erp_token')) {
    loadViewModule('/shell-identity.js').catch(() => {}); // 141.3: brand at once
    loadViewModule('/print-agent.js').catch(() => {}); // 234.5
    showApp();
    paintLastShell();
    holdMenuForBoot(); // 391.1: from the first frame, not from init
    // 234.5: header paints before init; the timer is for a background tab
    let started = 0;
    const start = () => started++ || init();
    requestAnimationFrame(() => setTimeout(start, 0));
    setTimeout(start, 1000);
  } else {
    showLoginScreen();
  }
}

// Initializer
async function init() {
  // Stage 141.5: sign-out stays on this page, so signing in again ran this a
  // second time and doubled every listener - one click on the menu toggle hid
  // and re-showed the menu. A second sign-in reloads instead: one set of
  // listeners, and nothing of the previous session left in memory.
  if (init.ran) {
    document.getElementById('app-root').classList.add('hidden');
    location.reload();
    return;
  }
  init.ran = true;
  setupEventListeners();
  setupModuleFlyouts();
  setupOfflineSync();
  // Stage 40.2: the delegated listeners are bound before anything renders, so
  // an input created by the very first view is already covered.
  initFieldFormatListeners();

  // Stage 40.3 / 41 / ask 207 (162.5): independent boot calls go out together, so boot pays
  // for the slowest, not the sum. The Data Healer strip joins (waited for at most 1 s) so it
  // never pushes the first view down (CLS).
  const healerReady = loadViewModule('/view-data-healer.js?v=1').then(() => window.dataHealer?.mount(currentView, currentView === 'doctype-table' ? currentDoctype : '')).catch(() => {});
  // 391.1: one menu draw, when its three reads are in (not after the healer's wait).
  const menu = document.querySelector('.sidebar-menu');
  holdMenuForBoot();
  const menuReady = Promise.all([fetchRegisteredDoctypes(), fetchAndApplyPermissions(), fetchAndApplyModules()]).finally(() => {
    menuBootHold = false;
    try { renderSidebarSubmenu(); applyModuleEntitlements(); } finally { menu.style.visibility = ''; }
  });
  await Promise.all([
    fetchLabels(),
    menuReady,
    loadFieldFormats(),
    fetchSetupStatus(),
    fetchLocalization(),
    loadViewModule('/print-agent.js').catch(() => {}), // 234.5: window.PrintAgent before any view
    Promise.race([healerReady, new Promise(resolve => setTimeout(resolve, 1000))])
  ]);
  applyProductPathRouting();
  // BLD-045: before the first view, not after - off production this banner is the LCP.
  fetchAndRenderEnvironmentBanner();
  const scrollAtUnload = loadNavScroll();
  await restoreLastView();
  restoreNavScroll(scrollAtUnload);
  fetchAndApplyProfile();
  loadAppVersion();
  loadViewModule('/view-store.js?v=1').then(m => m.mountStoreSwitch()).catch(() => {});
}

// Stage 47.0.5: fetch once at boot and show a strip at the top of the page.
// Deliberately not on the critical init() Promise.all above: nothing else
// waits on it, and a slow/failed fetch should never delay the first view.
//
// Stage 64.5: short notices only (the build caveats stay in the API), each
// with a close button remembered per message, so a new message still shows.
const ENV_BANNER_DISMISSED_KEY = 'erp.envBanner.dismissed';
async function fetchAndRenderEnvironmentBanner() {
  try {
    const res = await apiFetch('/api/v1/system/environment');
    if (!res || !res.ok) return;
    const data = await res.json();
    if (data.external_side_effects) return;
    const fullText = `SIMULATED ENVIRONMENT (${data.env}) - outside calls are OFF`;
    try {
      if (localStorage.getItem(ENV_BANNER_DISMISSED_KEY) === fullText) return;
    } catch (e) { /* storage blocked: just show it */ }

    const banner = document.createElement('div');
    banner.id = 'environment-banner';

    const textEl = document.createElement('span');
    textEl.className = 'env-banner-text';
    textEl.textContent = fullText;
    banner.appendChild(textEl);

    // BLD-037: a real <button>, not the whole strip made clickable - this
    // message is read, not acted on, so only the explicit toggle needs a
    // keyboard/AX target (a native button gets that for free, no
    // makeClickable() role/tabindex retrofit needed).
    const toggle = document.createElement('button');
    toggle.type = 'button';
    toggle.className = 'env-banner-toggle';
    toggle.textContent = 'Show more';
    toggle.hidden = true;
    toggle.setAttribute('aria-expanded', 'false');
    banner.appendChild(toggle);

    const closeBtn = document.createElement('button');
    closeBtn.type = 'button';
    closeBtn.className = 'env-banner-close';
    closeBtn.textContent = '×';
    closeBtn.title = 'Close';
    closeBtn.setAttribute('aria-label', 'Close this notice');
    banner.appendChild(closeBtn);

    document.body.appendChild(banner);
    document.body.classList.add('env-banner-active');

    const syncBannerHeight = () => {
      document.body.style.paddingTop = `${banner.offsetHeight}px`;
    };
    // Only the collapsed single line can actually overflow - once expanded
    // the toggle always stays visible (as "Show less"), so this only needs
    // to re-measure while collapsed.
    const checkTruncation = () => {
      if (banner.classList.contains('env-banner-expanded')) return;
      toggle.hidden = textEl.scrollWidth <= textEl.clientWidth + 1;
      syncBannerHeight();
    };
    toggle.addEventListener('click', () => {
      const expanded = banner.classList.toggle('env-banner-expanded');
      toggle.textContent = expanded ? 'Show less' : 'Show more';
      toggle.setAttribute('aria-expanded', String(expanded));
      toggle.hidden = false;
      syncBannerHeight();
    });
    closeBtn.addEventListener('click', () => {
      window.removeEventListener('resize', checkTruncation);
      banner.remove();
      document.body.classList.remove('env-banner-active');
      document.body.style.paddingTop = '';
      try { localStorage.setItem(ENV_BANNER_DISMISSED_KEY, fullText); } catch (e) { /* closes for this page only */ }
    });
    // 162.5 (ask 191): measure on the next frame. Measuring now forced a full
    // layout in the middle of the boot, which the views then redo.
    requestAnimationFrame(checkTruncation);
    window.addEventListener('resize', checkTruncation);
  } catch (e) {
    // Non-critical - never block the app on this.
  }
}

// fetchLocalization loads the tenant's home country and its phone rule, so the
// browser can enforce the same digit rule the server will.
async function fetchLocalization() {
  try {
    const res = await apiFetch('/api/v1/localization');
    if (!res || !res.ok) return;
    state.localization = await res.json();
  } catch (err) {
    // Same posture as fetchSetupStatus: this is an enhancement over
    // server-side validation, never a substitute for it, so a failure here
    // just means fields stay unrestricted rather than wrongly restricted.
    console.error('Error fetching localization:', err);
  }
}

async function fetchLabels() {
  try {
    const res = await apiFetch('/api/v1/labels');
    if (!res) return;
    if (res.ok) {
      state.labels = await res.json();
    } else {
      await showApiError(res, 'Failed to load label overlays.');
    }
  } catch (err) {
    console.error('Error fetching labels:', err);
  }
}

// 22.6: which doctype(s) gate each sidebar item, from what each handler's own
// role check enforces. Visible if the role reads ANY listed doctype
// (`doctypes`), is HR/Admin (`adminOnly`, as requireHRAdmin), or the item is
// `open` (no role_permissions gate server-side: Reports, Finance/GL, POS,
// Approvals, Fixed Assets). An unlisted menu id is open the same way.
const MENU_PERMISSION_MAP = {
  'menu-home': { open: true },
  'menu-pos': { doctypes: ['POSCart', 'POSSession'] },
  'menu-pos-profiles': { doctypes: ['POSProfile'] },
  'menu-pos-offline-sync': { doctypes: ['POSOfflineSyncVariance'] },
  'menu-pos-offline-gaps': { doctypes: ['POSOfflineQueueGap'] },
  'menu-pos-offline-sales': { capability: 'pos.offline_validate' }, // 49.5.6a

  'menu-finance': { modules: ['Finance'] },
  'menu-approvals': { open: true },
  'menu-vendor-invoices': { doctypes: ['VendorInvoice'] },
  'menu-payment-proposals': { doctypes: ['PaymentProposal', 'VendorInvoice'] },
  'menu-bank-reconciliation': { doctypes: ['BankAccount', 'BankStatementLine'] },
  'menu-finance-notes': { doctypes: ['DebitNote'] },
  'menu-finance-vcn': { doctypes: ['VendorCreditNote'] },
  'menu-finance-cn': { doctypes: ['CreditNote'] },
  'menu-sales-invoices': { doctypes: ['SalesInvoice'] },
  'menu-journal-vouchers': { doctypes: ['JournalVoucher'] },
  'menu-finance-close-tasks': { doctypes: ['PeriodCloseTaskRule'] }, // 340.18
  'menu-finance-exceptions': { doctypes: ['AccountingException'] }, // 340.14

	'menu-oms': { modules: ['OMS'] },
  'menu-customers': { doctypes: ['Customer'] },
  // Stage 57.17: these two had no rule at all, so every role saw them.
  // 455.2: the screen's own list, ReturnRequest. SalesReturn (never read there) hid it from the Store Manager who approves and refunds.
  'menu-returns': { doctypes: ['ReturnRequest'] },
  'menu-loyalty': { doctypes: ['LoyaltyPointAdjustment'] },
  'menu-rf-traceability': { modules: ['Inventory'] },

  'menu-reports': { open: true },

  'menu-purchase-requisitions': { doctypes: ['PurchaseRequisition'] },
  'menu-purchase-orders': { doctypes: ['PurchaseOrder'] },
  'menu-grn': { doctypes: ['GRN'] },
  'menu-purchase-returns': { doctypes: ['PurchaseReturn'] },
  'menu-vendors': { doctypes: ['Vendor'] },
  'menu-product-photos': { update: ['ProductFamily', 'Item'] }, // 401.1: on top of data-like Purchase Order
  'menu-rfq': { doctypes: ['RFQ'] },

  'menu-inventory': { modules: ['Inventory'] },
  'menu-transfers': { doctypes: ['TransferOrder'] },
  'menu-inventory-planning': { doctypes: ['SupplyProposal'] }, // 323.13
  'menu-stock-moves': { doctypes: ['StockMove'] },
  'menu-stock-locations': { adminOnly: true },
  'menu-location-movement': { modules: ['Inventory'] },
  'menu-bins': { doctypes: ['Bin'] },
  // handlers_wms.go has no role_permissions check today (its own header
  // comment: "All role-open... a warehouse operator role doesn't exist
  // separately from Store Manager/Cashier/HR-Admin") - { open: true } here
  // matches that actual server behavior rather than inventing a UI-only gate.
  // 132.18: what each screen reads, not its module - Guide, as a Cashier,
  // opened these from the menu into "no permission" and a stuck Loading.
  'menu-putaway': { doctypes: ['ASN'] }, // GET /wms/inbound-work reads ASN
  'menu-crm-pipeline': { doctypes: ['SalesQuotation'] }, // /crm/opportunities
  'menu-crm-tickets': { doctypes: ['ServiceTicket'] },
  'menu-crm-settings': { update: 'Campaign' }, // the server's can_manage
  'menu-crm-ready': { update: 'Campaign' }, // 288.3: left CRM Settings, same gate
  'menu-crm-meta': { update: 'Campaign' }, // 486.1: same gate; the accounts are admin-only
  'menu-einvoice': { capability: 'finance.statements' }, // /einvoice/documents (on top of data-like Finance)
  // 162.4: a screen whose data the role cannot read is hidden, on top of the borrowed module rule.
  'menu-finance-trial-balance': { capability: 'finance.statements' },
  'menu-finance-chart-of-accounts': { capability: 'finance.statements' },
  // Stage 42.2.10: same role-open convention as the rest of the WMS
  // floor-ops screens (handlers_warehouse_task.go's cockpit route has no
  // role_permissions check either).
  'menu-warehouse-cockpit': { modules: ['Inventory'] },
  'menu-wms-labour': { doctypes: ['LaborOperation', 'LaborStandard'] }, // 162.4
  'menu-bin-conditions': { modules: ['Inventory'] },
  'menu-bin-tools': { modules: ['Inventory'] },
  'menu-cycle-count': { modules: ['Inventory'] },
  // Stage 26.5: same role-open convention as the rest of the WMS floor-ops
  // screens above (handlers_wms_enterprise.go has no role_permissions check
  // either) - menu-asn is the exception, gated by the ASN doctype itself
  // since it goes through the generic /api/v1/doc/ASN endpoint.
  'menu-asn': { doctypes: ['ASN'] },
  'menu-lpn': { modules: ['Inventory'] },
  'menu-bin-replenishment': { modules: ['Inventory'] },
  'menu-wave-picking': { modules: ['Inventory'] },
  'menu-mobile-picking': { modules: ['Inventory'] },
  'menu-stickers': { modules: ['Inventory', 'PIM'] },
  // Stage 42.3: DockDoor/Trailer/HoldCode/Hold/HoldReleaseRequest all ride
  // the generic doctype-table screen, gated by the doctype's own
  // role_permissions exactly like menu-bins/menu-asn above. Appointment and
  // YardCheckIn have dedicated screens (calendar / yard board) but are
  // gated the same way since both still read/write through the generic
  // /api/v1/doc/{doctype} endpoint underneath.
  'menu-dock-doors': { doctypes: ['DockDoor'] },
  'menu-appointments': { doctypes: ['Appointment'] },
  'menu-yard-board': { doctypes: ['YardCheckIn'] },
  'menu-trailers': { doctypes: ['Trailer'] },
  'menu-holds': { doctypes: ['Hold'] },
  'menu-place-hold': { modules: ['Inventory'] },
  'menu-hold-release-requests': { doctypes: ['HoldReleaseRequest'] },
  'menu-crossdock-plans': { doctypes: ['CrossDockPlan'] },
  'menu-rf-receiving': { doctypes: ['GRN'] },
  // Stage 42.4: same "gated by the doctype's own role_permissions" pattern
  // as the Stage 42.3 rows above - Sortation/Loading read/write through the
  // generic /api/v1/doc/{doctype} endpoint underneath their dedicated screens.
  'menu-waves': { doctypes: ['Wave'] },
  'menu-sortation': { doctypes: ['SortSlot'] },
  'menu-loading': { doctypes: ['LoadingTask'] },

  // 132.18: or files their own leave / grievance (self-service, e.g. Cashier) - HR shows such a
  // role My Requests and its own Leave / Grievances (view-hr.js hides every tab it cannot read).
  'menu-hr': { doctypes: ['Employee', 'Leave', 'Grievance'] },
  // Stage 151: each HR page's own entry, on top of menu-hr's rule - the record it shows; payroll needs hr.payroll.
  'menu-hr-attendance': { doctypes: ['Attendance'] },
  'menu-hr-leave': { doctypes: ['Leave'] },
  'menu-hr-roster': { doctypes: ['ShiftAssignment'] },
  'menu-hr-payroll': { capability: 'hr.payroll' },
  'menu-hr-payroll-export': { capability: 'hr.payroll' },
  'menu-hr-payroll-tax': { capability: 'hr.payroll' },
  'menu-hr-loans': { capability: 'hr.payroll' },
  'menu-hr-onboarding': { doctypes: ['OnboardingChecklist'] },
  'menu-hr-appraisals': { doctypes: ['Appraisal'] },
  'menu-hr-calibration': { doctypes: ['Appraisal'] },
  'menu-hr-training': { doctypes: ['TrainingRecord'] },
  'menu-hr-grievances': { doctypes: ['Grievance'] },
  'menu-hr-people': { doctypes: ['Employee'] },
  // 288.2: the pages split out of Calibration, Tax & Benefits and People.
  'menu-hr-rating-spread': { doctypes: ['Appraisal'] },
  'menu-hr-pf-ecr': { capability: 'hr.payroll' },
  'menu-hr-form-24q': { capability: 'hr.payroll' },
  'menu-hr-arrears': { capability: 'hr.payroll' },
  'menu-hr-certificates': { doctypes: ['TrainingRecord'] },
  'menu-hr-accept-offer': { doctypes: ['JobOffer'] },
  'menu-hr-onboarding-login': { adminOnly: true },
  'menu-assets': { doctypes: ['Asset'] },
  'menu-expenses': { doctypes: ['ExpenseClaim'] },

  'menu-manufacturing': { doctypes: ['BOM', 'ProductionOrder'] },
  'menu-mfg-scar': { doctypes: ['SupplierCAR'] }, // 439.4: on top of data-like Manufacturing; SCAR readers only
  'menu-pim': { modules: ['PIM'] },
  // 162.4: each PIM page's own data, on top of the borrowed module rule (Dashboard, Media Library,
  // Checklists and Reports only need the module).
  // 472.10: these two rules sat on the entries as data-doctype, which claimed the lists - so Product
  // Family and PIM Product Group left Setup and were titled Workbench and My Work.
  'menu-pim-workbench': { doctypes: ['ProductFamily'] },
  'menu-pim-my-work': { doctypes: ['PIMProductGroup'] }, // its template runner reads the groups
  'menu-pim-templates': { doctypes: ['ChannelCategoryTemplate'] },
  'menu-pim-feeds': { doctypes: ['PIMFeed'] },
  'menu-pim-design-values': { doctypes: ['ProductAttributeValue'] },
  'menu-pim-stewardship': { doctypes: ['AttributeStewardship'] },
  'menu-pim-range': { doctypes: ['Assortment'] },
  'menu-pim-markdown': { doctypes: ['MarkdownPlan'] },
  'menu-pim-drift': { doctypes: ['Item'] },
  'menu-pim-category-rules': { doctypes: ['CategoryAttributeRule'] },
  'menu-pim-ai-photos': { doctypes: ['ProductMedia'], adminOnly: true }, // ask 413: keys and setup
  'menu-pim-products': { doctypes: ['ProductFamily'] }, // 500.2: the Products list reads designs
  'menu-pim-ai-drafts': { doctypes: ['ProductMedia'], update: ['ProductFamily', 'Item'] }, // ask 413: approve or reject is an owner update
  // 163.3: the reports read content, media and attribute values; any one of them shows the page.
  'menu-pim-reports': { doctypes: ['ProductContent', 'ProductMedia', 'ProductAttributeValue'] },

  'menu-users': { adminOnly: true },
  'menu-roles': { adminOnly: true },
  'menu-prefix-configs': { adminOnly: true },
  'menu-approval-rules': { adminOnly: true },
  'menu-dynamic-labels': { adminOnly: true },
  'menu-doctype-builder': { devOnly: true },
  'menu-extension-hooks': { devOnly: true },
  // 55.21 (ask 191): API keys, OAuth clients and AI assistants are the client's own (admin.api-credentials).
  // 205.5: a role holding api.share (Share module API) shares only its own modules' API.
  'menu-api-access': { adminOnly: true, capability: ['api.share', 'admin.api-credentials'] },
  'menu-addons': { adminOnly: true, capability: ['admin.api-credentials'] }, // 370.18
  'menu-subscription': { adminOnly: true }, // 50.12: the client's own plan, usage and invoices
  // Ask 191: the Auditor template's whole job is these logs (audit.logs), so its role sees them too; each log
  // then needs its own capability - Admin holds no system.logs (Stage 125), and Security Events is admin-only.
  'menu-audit-logs': { adminOnly: true, capability: 'audit.logs' },
  'menu-log-system': { capability: 'system.logs', strict: true },
  'menu-log-jobs': { capability: 'jobs.view' },
  'menu-log-security': { adminOnly: true },
  'menu-log-security-access': { adminOnly: true }, // 311.1
  'menu-log-security-trace': { adminOnly: true },
  'menu-log-security-notify': { adminOnly: true },
  'menu-log-security-emergency': { adminOnly: true },
  'menu-privacy-approvals': { adminOnly: true, capability: 'admin.privacy-approval' }, // 49.12.5
  // System Status dashboard (Stage 26.1.2) - reuses the same HR/Admin-only
  // gate as the ops-visibility endpoints it reads (requireHRAdmin on
  // handleDeploymentStatus/handleBackupStatus, Stage 25.8).
  'menu-system-status': { devOnly: true },
  // Configuration / system settings (Stage 28.1) - HR/Admin-only, same gate
  // as GET/PUT /api/v1/admin/settings.
  // 132.15: also a role whose template holds admin.settings (Setup Operator).
  'menu-configuration': { adminOnly: true, capability: 'admin.settings' },
  'menu-stores': { doctypes: ['Location'] }, // item 301: Settings › Stores
  // Tenant Entitlements admin screen (Stage 26.1.4) - reads/writes
  // cross-tenant module entitlements, HR/Admin-only same as every other
  // admin/tenant-control endpoint it calls.
  'menu-tenant-entitlements': { opOnly: true },
  // Tenant Usage/health dashboard (Stage 26.1.5) - same HR/Admin-only gate
  // as handleTenantUsage.
  'menu-tenant-usage': { opOnly: true },
  'menu-platform-console': { opOnly: true },
  'menu-control-panel': { opOnly: true }
};

// Module navigation registry (BLD-021); @ entries are views without a menu. module_manifest_test.go
// parses this literal as strict JSON: no comments or trailing commas inside. "core" (Home) and
// "reports" can never be switched off.
const MENU_MODULE_MAP = {
  "menu-home": {
    "module": "core",
    "views": [
      "home",
      "supplier-portal"
    ]
  },
  "menu-reprint": {
    "module": "core",
    "views": [
      "reprint"
    ]
  },
  "menu-putaway": {
    "module": "wms",
    "views": [
      "putaway"
    ]
  },
  "menu-warehouse-cockpit": {
    "module": "wms",
    "views": [
      "warehouse-cockpit"
    ]
  },
  "menu-place-hold": {
    "module": "wms",
    "views": [
      "place-hold"
    ]
  },
  "menu-bin-tools": {
    "module": "wms",
    "views": [
      "bin-tools"
    ]
  },
  "menu-bin-conditions": {
    "module": "wms",
    "views": [
      "bin-conditions"
    ]
  },
  "menu-cycle-count": {
    "module": "wms",
    "views": [
      "cycle-count"
    ]
  },
  "menu-lpn": {
    "module": "wms",
    "views": [
      "lpn"
    ]
  },
  "menu-bin-replenishment": {
    "module": "wms",
    "views": [
      "bin-replenishment"
    ]
  },
  "menu-location-movement": {
    "module": "wms",
    "views": [
      "location-movement"
    ]
  },
  "menu-wave-picking": {
    "module": "wms",
    "views": [
      "wave-picking"
    ]
  },
  "menu-oms": {
    "module": "oms",
    "views": [
      "oms"
    ]
  },
  "menu-returns": {
    "module": "oms",
    "views": [
      "returns"
    ]
  },
  "menu-loyalty": {
    "module": "crm_loyalty",
    "views": [
      "loyalty",
      "crm"
    ]
  },
  "menu-service-desk": {
    "module": "service",
    "views": [
      "service-desk"
    ]
  },
  "menu-rf-traceability": {
    "module": "wms",
    "views": [
      "rf-traceability"
    ]
  },
  "menu-purchase-requisitions": {
    "module": "procurement",
    "views": []
  },
  "menu-purchase-orders": {
    "module": "procurement",
    "views": [
      "purchase-orders",
      "purchase-contracts",
      "purchase-jobs",
      "service-entry",
      "product-photos"
    ]
  },
  "menu-grn": {
    "module": "procurement",
    "views": [
      "grn",
      "gate-entry"
    ]
  },
  "menu-purchase-returns": {
    "module": "procurement",
    "views": [
      "purchase-returns"
    ]
  },
  "menu-asn": {
    "module": "procurement",
    "views": [
      "asn"
    ]
  },
  "menu-vendors": {
    "module": "procurement",
    "views": []
  },
  "menu-rfq": {
    "module": "rfq",
    "views": [
      "rfq"
    ]
  },
  "menu-stickers": {
    "module": "stickers",
    "views": [
      "stickers"
    ]
  },
  "menu-hr": {
    "module": "hr",
    "views": [
      "hr"
    ]
  },
  "menu-assets": {
    "module": "assets",
    "views": [
      "assets"
    ]
  },
  "menu-expenses": {
    "module": "expenses",
    "views": [
      "expenses"
    ]
  },
  "menu-manufacturing": {
    "module": "manufacturing",
    "views": [
      "manufacturing"
    ]
  },
  "menu-pim": {
    "module": "pim",
    "views": [
      "pim"
    ]
  },
  "menu-pos": {
    "module": "sales",
    "views": [
      "pos"
    ]
  },
  "menu-pos-offline-sales": {
    "module": "sales",
    "views": [
      "offline-sales"
    ]
  },
  "menu-pos-sales-history": {
    "module": "sales",
    "views": [
      "sales-history"
    ]
  },
  "menu-finance": {
    "module": "finance",
    "views": [
      "finance",
      "einvoice",
      "tds",
      "tds-certificates",
      "tally-opening"
    ]
  },
  "menu-appointments": {
    "module": "wms",
    "views": [
      "appointment-calendar"
    ]
  },
  "menu-yard-board": {
    "module": "wms",
    "views": [
      "yard-board"
    ]
  },
  "menu-rf-receiving": {
    "module": "wms",
    "views": [
      "rf-receiving"
    ]
  },
  "menu-sortation": {
    "module": "wms",
    "views": [
      "sortation"
    ]
  },
  "menu-loading": {
    "module": "wms",
    "views": [
      "loading-dock"
    ]
  },
  "asn-create-btn": {
    "module": "core",
    "views": []
  },
  "@mobile-picking": {
    "module": "wms",
    "views": [
      "mobile-picking"
    ]
  },
  "menu-approvals": {
    "module": "core",
    "views": [
      "approvals"
    ]
  },
  "menu-reports": {
    "module": "reports",
    "views": [
      "reports"
    ]
  },
  "@doctype-table": {
    "module": "core",
    "views": [
      "doctype-table"
    ]
  },
  "menu-doctype-builder": {
    "module": "core",
    "views": [
      "doctype-builder"
    ]
  },
  "@prefix-configs": {
    "module": "core",
    "views": [
      "prefix-configs"
    ]
  },
  "@approval-rules": {
    "module": "core",
    "views": [
      "approval-rules"
    ]
  },
  "@dynamic-labels": {
    "module": "core",
    "views": [
      "dynamic-labels"
    ]
  },
  "hook-register-btn": {
    "module": "core",
    "views": [
      "extension-hooks"
    ]
  },
  "@extension-hook-log": {
    "module": "core",
    "views": [
      "extension-hook-log"
    ]
  },
  "menu-api-access": {
    "module": "core",
    "views": [
      "api-access"
    ]
  },
  "menu-addons": {
    "module": "core",
    "views": [
      "addons"
    ]
  },
  "menu-subscription": {
    "module": "core",
    "views": [
      "subscription"
    ]
  },
  "custom-dialog-close-btn": {
    "module": "core",
    "views": [
      "audit-logs"
    ]
  },
  "menu-privacy-approvals": {
    "module": "core",
    "views": [
      "privacy-approvals"
    ]
  },
  "menu-dataquality": {
    "module": "core",
    "views": [
      "dataquality"
    ]
  },
  "menu-datahealer": {
    "module": "core",
    "views": [
      "datahealer"
    ]
  },
  "menu-migration": {
    "module": "core",
    "views": [
      "migration"
    ]
  },
  "menu-migration-history": {
    "module": "core",
    "views": [
      "migration-history"
    ]
  },
  "menu-stores": {
    "module": "core",
    "views": [
      "stores"
    ]
  },
  "@system-status": {
    "module": "core",
    "views": [
      "system-status"
    ]
  },
  "config-save-btn": {
    "module": "core",
    "views": [
      "configuration"
    ]
  },
  "@tenant-entitlements": {
    "module": "core",
    "views": [
      "tenant-entitlements"
    ]
  },
  "@tenant-usage": {
    "module": "core",
    "views": [
      "tenant-usage"
    ]
  },
  "@platform-console": {
    "module": "core",
    "views": [
      "platform-console"
    ]
  },
  "@control-panel": {
    "module": "core",
    "views": [
      "control-panel"
    ]
  },
  "account-menu-profile-btn": {
    "module": "core",
    "views": [
      "profile"
    ]
  },
  "menu-knowledge-center": {
    "module": "core",
    "views": [
      "help"
    ]
  },
  "menu-stock-locations": {
    "module": "inventory",
    "views": [
      "stock-locations"
    ]
  },
  "menu-stock-moves": {
    "module": "inventory",
    "views": [
      "stock-moves"
    ]
  },
  "menu-stock-requests": {
    "module": "inventory",
    "views": [
      "stock-requests"
    ]
  },
  "menu-inventory-planning": {
    "module": "inventory",
    "views": [
      "inventory-planning"
    ]
  },
  "transfer-create-btn": {
    "module": "inventory",
    "views": [
      "transfers"
    ]
  },
  "dashboard-save-btn": {
    "module": "inventory",
    "views": [
      "inventory"
    ]
  },
  "mfa-newdevice-btn": {
    "module": "core",
    "views": [
      "users"
    ]
  },
  "menu-roles": {
    "module": "core",
    "views": [
      "roles"
    ]
  },
  "menu-vendor-invoices": {
    "module": "procurement",
    "views": [
      "vendor-invoices"
    ]
  },
  "menu-payment-proposals": {
    "module": "finance",
    "views": [
      "payment-proposals"
    ]
  },
  "menu-bank-reconciliation": {
    "module": "finance",
    "views": [
      "bank-reconciliation",
      "bank-files"
    ]
  },
  "menu-finance-notes": {
    "module": "finance",
    "views": [
      "finance-notes"
    ]
  },
  "menu-journal-vouchers": {
    "module": "finance",
    "views": [
      "journal-vouchers"
    ]
  },
  "menu-sales-invoices": {
    "module": "sales",
    "views": [
      "sales-invoices"
    ]
  }
};

function canReadDoctype(doctype) {
  return state.permissions.isAdmin || state.permissions.doctypes.has(doctype);
}

// 30.5.7: hide what the role cannot do (the server decides).
const canDo = (verb, doctype) => state.permissions.isAdmin || state.permissions[verb].has(doctype);
function canCreateDoctype(doctype) { return !state.permissions.ownScreen?.has(doctype) && canDo('create', doctype); } // 132.10: made on their own screen
function canUpdateDoctype(doctype) { return canDo('update', doctype); }
function canDeleteDoctype(doctype) { return canDo('delete', doctype); }

function isMenuRuleVisible(rule) {
  if (!rule || rule.open) return true;
  if (rule.adminOnly) return state.permissions.isAdmin || [].concat(rule.capability || []).some(c => state.permissions.capabilities.has(c));
  // 132.18; strict (ask 191): a capability even a client's Admin may lack, such as system.logs.
  if (rule.capability) return (!rule.strict && state.permissions.isAdmin) || state.permissions.capabilities.has(rule.capability);
  if (rule.devOnly) return state.permissions.isSuperAdmin; // 125.6
  if (rule.opOnly) return state.permissions.isOperator; // 132.10: the server's operator allowlist
  if (rule.update) return [].concat(rule.update).some(canUpdateDoctype);
  if (rule.doctypes) return state.permissions.isAdmin || rule.doctypes.some(canReadDoctype);
  // 57.17: a module shows once the role can read anything in it.
  if (rule.modules) {
    return state.permissions.isAdmin ||
      state.activeDoctypes.some(d => rule.modules.includes(d.module) && canReadDoctype(d.name));
  }
  return true;
}

// applySidebarPermissions hides (rather than removes) menu items the
// current role has no read access to, then hides a whole flyout module
// once every one of its own flyout children is hidden - an empty arrow
// with nothing behind it is worse than no entry at all. Re-run whenever
// permissions or the dynamic Setup submenu (renderSidebarSubmenu) change.
// Stage 88.1: data-like="<id>" borrows that entry's rules; a data-doctype entry needs its list active and
// readable. A second-level row (li.has-subflyout) hides once everything in its own menu is hidden.
function applyBorrowedMenuRules() {
  document.querySelectorAll('.sidebar-menu [data-like], .sidebar-menu [data-doctype]').forEach(el => {
    const li = el.closest('li'), name = el.dataset.doctype;
    const d = name && state.activeDoctypes.find(x => x.name === name);
    // 132.18: an entry's own rule (MENU_PERMISSION_MAP[its id]) applies on top of the borrowed one.
    const own = MENU_PERMISSION_MAP[el.id];
    li.classList.toggle('perm-hidden', name ? !d || !isMenuRuleVisible({ doctypes: [name] }) : !(isMenuRuleVisible(MENU_PERMISSION_MAP[el.dataset.like]) && (!own || isMenuRuleVisible(own))));
    if (state.modules.loaded) li.classList.toggle('module-hidden', !isMenuModuleVisible(name ? d && d.module_key : (MENU_MODULE_MAP[el.dataset.like] || {}).module));
  });
  ['perm-hidden', 'module-hidden'].forEach(cls => document.querySelectorAll('li.has-subflyout').forEach(row => {
    const items = [...row.querySelectorAll('.menu-subflyout > li')].filter(li => li.querySelector('a'));
    row.classList.toggle(cls, items.length > 0 && items.every(li => li.classList.contains(cls)));
  }));
}

function applySidebarPermissions() {
  if (menuBootHold) return; // 391.1
  Object.keys(MENU_PERMISSION_MAP).forEach(id => {
    const el = document.getElementById(id);
    if (!el) return;
    // closest('li') (not '.menu-item-container') so a flyout child's own
    // <li> is what gets hidden, not the whole module's outer
    // '.menu-item-container.has-flyout' <li> it's nested inside.
    const item = el.closest('li');
    if (!item) return;
    item.classList.toggle('perm-hidden', !isMenuRuleVisible(MENU_PERMISSION_MAP[id]));
  });
  applyBorrowedMenuRules();

  // Hide a flyout module once it has no visible children left - including
  // Setup, whose submenu is built dynamically (renderSidebarSubmenu) and
  // may legitimately have zero <li> children for a role with no Master
  // doctype read access at all; [].every(...) is vacuously true, which is
  // exactly "hide" for that empty case too.
  document.querySelectorAll('.has-flyout').forEach(container => {
    // Only <li>s that actually carry a navigable entry count. Since 30.5.4
    // the Setup flyout also contains a filter row, module group headings and
    // an Advanced divider; none of those are ever perm-hidden, so counting
    // them would make the "every child is hidden" test permanently false and
    // the flyout would stay visible for a role with no Master read access at
    // all. The vacuous-true case is preserved deliberately: zero real entries
    // still means hide (see the comment above).
    const items = Array.from(container.querySelectorAll('.menu-flyout > li'))
      .filter(li => li.querySelector('.submenu-item[data-view], .menu-item') && !li.hasAttribute('data-cross-module'));
    const allHidden = items.every(li => li.classList.contains('perm-hidden'));
    container.classList.toggle('perm-hidden', allHidden);
  });
  syncFlyoutHeadings();
}

// isMenuModuleVisible mirrors isMenuRuleVisible: an item with no
// MENU_MODULE_MAP entry (an is_core module, or no module gate at all) is
// always visible; an unverified entitlement set hides gated navigation until
// the server confirms it. Direct views use the same fail-closed rule.
function isMenuModuleVisible(moduleKey) {
  if (!moduleKey) return true;
  if (state.modules.enabled === null) return false;
  return state.modules.enabled.has(moduleKey);
}

// applyModuleEntitlements (Stage 27) is applySidebarPermissions()'s sibling:
// same hide-rather-than-remove approach, same "collapse an empty flyout"
// follow-up pass, but driven by which PRODUCTS this tenant licensed rather
// than which doctypes this role can read - a WMS-only tenant and an
// HR/Admin-role WMS-only tenant should see the same trimmed-down sidebar.
// Uses its own 'module-hidden' class (not 'perm-hidden') so this pass can
// never accidentally un-hide something applySidebarPermissions already
// hid, or vice versa - an item needs both checks to pass to show at all.
function applyModuleEntitlements() {
  if (menuBootHold) return; // 391.1
  Object.keys(MENU_MODULE_MAP).forEach(id => {
    const el = document.getElementById(id);
    if (!el) return;
    const item = el.closest('li');
    if (!item) return;
    item.classList.toggle('module-hidden', !isMenuModuleVisible(MENU_MODULE_MAP[id].module));
  });
  applyBorrowedMenuRules();

  document.querySelectorAll('.has-flyout').forEach(container => {
    // Section headings (Stage 57) are never module-hidden themselves, so
    // they must not count or an empty flyout could never collapse.
    const items = Array.from(container.querySelectorAll('.menu-flyout > li')).filter(li => !li.classList.contains('submenu-group-label') && !li.hasAttribute('data-cross-module'));
    const allHidden = items.length > 0 && items.every(li => li.classList.contains('module-hidden'));
    container.classList.toggle('module-hidden', allHidden);
  });
  syncFlyoutHeadings();
}

// syncFlyoutHeadings hides a static flyout's section heading (the Stock
// menu's "WMS", Stage 57) when every entry under it is hidden for this role
// or tenant, so a heading never sits over nothing. Setup's own dynamically
// built headings are left to renderSidebarSubmenu.
function syncFlyoutHeadings() {
  // 55.5a: each pass above collapses a menu only when its own class hides every
  // entry, so a menu hidden half by role and half by product stayed as an empty
  // header (the Cashier's Inventory / WMS / Setup). Collapse rows, then menus.
  const gone = li => ['perm-hidden', 'module-hidden', 'empty-hidden'].some(c => li.classList.contains(c));
  document.querySelectorAll('li.has-subflyout').forEach(row => {
    const items = [...row.querySelectorAll('.menu-subflyout > li')].filter(li => li.querySelector('a'));
    row.classList.toggle('empty-hidden', items.length > 0 && items.every(gone));
  });
  document.querySelectorAll('.has-flyout').forEach(container => {
    const items = [...container.querySelectorAll(':scope > .menu-flyout > li')]
      .filter(li => !li.classList.contains('submenu-group-label') && li.querySelector('.submenu-item[data-view], .menu-item') && !li.hasAttribute('data-cross-module'));
    container.classList.toggle('empty-hidden', items.length > 0 && items.every(gone));
  });
  document.querySelectorAll('.has-flyout > .menu-flyout > li.submenu-group-label').forEach(heading => {
    if (heading.closest('#submenu-master, .submenu')) return;
    let sibling = heading.nextElementSibling;
    let anyVisible = false;
    while (sibling && !sibling.classList.contains('submenu-group-label')) {
      if (sibling.querySelector('.menu-item') && !gone(sibling)) { anyVisible = true; break; }
      sibling = sibling.nextElementSibling;
    }
    heading.classList.toggle('hidden', !anyVisible);
  });
}

// Stage 141.3: this browser's last good copy of a boot read, per user. A call
// with no answer (refused 429, offline) uses it, so a refresh never empties
// the menu; a real answer (even an error) always wins.
async function bootData(res, name) {
  try {
    const key = `erp_boot_${name}:${localStorage.getItem('erp_tenant_id')}:${localStorage.getItem('erp_username')}`;
    if (!res) return JSON.parse(localStorage.getItem(key));
    if (!res.ok) return null;
    const data = await res.json();
    localStorage.setItem(key, JSON.stringify(data));
    return data;
  } catch (_) { return null; }
}

async function fetchAndApplyModules() {
  try {
    const data = await bootData(await apiFetch('/api/v1/me/modules'), 'modules');
    if (data) {
      state.modules = {
        enabled: new Set(data.enabled_modules || []),
        solePackage: data.sole_package || null,
        nav: data.nav,
        loaded: true
      };
    }
  } catch (err) {
    console.error('Error fetching module entitlements:', err);
  }
  applyModuleEntitlements();
}

// applyProductPathRouting (Stage 27): navigation only, never access control. A tenant whose
// modules resolve to one product (state.modules.solePackage) has "/" rewritten to that
// product's URL (e.g. /wms) via replaceState; others are untouched.
function applyProductPathRouting() {
  if (location.pathname === '/' && state.modules.solePackage) {
    history.replaceState(null, '', state.modules.solePackage.url_prefix);
  }
}

async function fetchAndApplyPermissions() {
  try {
    const data = await bootData(await apiFetch('/api/v1/me/permissions'), 'permissions');
    if (data) {
      state.permissions = {
        isAdmin: !!data.is_admin,
        isSuperAdmin: !!data.is_super_admin,
        isOperator: !!data.is_platform_operator,
        ownScreen: new Set(data.own_screen || []),
        doctypes: new Set(data.doctypes || []),
        create: new Set(data.create || []),
        update: new Set(data.update || []),
        delete: new Set(data.delete || []),
        // Stage 47.2.3: capability-gated actions show from this, not a role name.
        capabilities: new Set(data.capabilities || []),
        loaded: true
      };
    }
  } catch (err) {
    console.error('Error fetching permissions:', err);
  }
  // renderSidebarSubmenu() re-filters the dynamic Setup submenu by the
  // permissions just loaded, and itself calls applySidebarPermissions() at
  // the end - covers both the static menu items and the dynamic ones in
  // one pass.
  renderSidebarSubmenu();
}

async function fetchRegisteredDoctypes() {
  try {
    const res = await apiFetch('/api/v1/meta/doctypes');
    if (!res) return;
    if (res.ok) {
      state.activeDoctypes = await res.json();
      renderSidebarSubmenu();
    } else {
      await showApiError(res, 'Failed to load registered record types.');
    }
  } catch (err) {
    console.error('Error fetching doctypes:', err);
  }
}

// Stage 30.5.4: the Setup flyout used to be a flat alphabetical dump of every
// Master doctype. It is grouped by each doctype's own `module`, filterable,
// and the system-internal ones (doctype_meta.setup_advanced) sit under an
// "Advanced" label. Stage 88.1 (user decision D1, 2026-10-18): the flyout
// lists module names only, each opening its lists beside it; typing in the
// filter lists every match flat. A list with its own menu entry
// (data-doctype, e.g. CRM > Customers) is not repeated here.
let setupMenuFilter = '';
// 234.5: menu and search names sort without Intl. The page's first Intl.Collator
// sort cost 160-350 ms on a 6x-throttled phone at boot (a plain sort: 6 ms).
// Ignores case, then exact - the collator's order for English names.
function labelOrder(a, b) {
  const x = String(a).toLowerCase(), y = String(b).toLowerCase();
  return x < y ? -1 : x > y ? 1 : a < b ? -1 : a > b ? 1 : 0;
}
// Stage 88.1: Inventory-module lists that belong to the ERP side; every other one is filed under WMS.
// A new ERP inventory list is added here.
const SETUP_INVENTORY_ERP = ['Item', 'ItemAttribute', 'ItemBarcode', 'ItemException', 'ItemType', 'ReorderPointConfig', 'BackflushRule'];
// Stage 88.1.14: print setup is its own Setup group, whatever module the list is filed under.
const SETUP_PRINTING = ['PrintTemplate', 'PrintProfile', 'StickerTemplate', 'Printer', 'PrinterAssignment']; // PrintProfile: Stage 127.4
// Stage 88.2.9 / 88.4: a module's own setup page heads its list; Templates stands for both template lists.
const SETUP_PAGES = { OMS: '<li><a class="submenu-item" id="menu-oms-settings" data-go="oms:settings" data-like="menu-oms">OMS settings</a></li>', Printing: '<li><a class="submenu-item" id="menu-templates" data-go="doctype-table" data-doctype="PrintTemplate">Templates</a></li><li><a class="submenu-item" id="menu-reprint" data-go="reprint">Reprint</a></li><li><a class="submenu-item" id="menu-branding" data-go="doctype-table" data-doctype="LegalEntity">Company branding</a></li>' };

// 162.5 (ask 192): a Setup module row's lists are written into the page when
// the row first opens, not at boot - building every hidden list cost 109 ms
// of innerHTML on a 4x-throttled cold load. Rows that hold a module's own
// setup page (SETUP_PAGES) are built at once: the menu's permission pass
// reads those entries. Every other row holds only lists this role can read,
// so it is never hidden and needs nothing until it opens.
let pendingSetupRows = new Map(); // row -> { html, names }
function fillSetupRow(row) {
  const pending = pendingSetupRows.get(row);
  if (!pending) return;
  pendingSetupRows.delete(row);
  row.querySelector('.menu-subflyout').innerHTML = pending.html;
}
// The Ctrl+K index reads every menu entry, so it fills them all first.
// 234.5: in one parse - a write per row cost a Trusted Types trial report each.
window.fillSetupMenuRows = () => {
  const rows = [...pendingSetupRows.keys()];
  if (!rows.length) return;
  const tpl = document.createElement('template');
  tpl.innerHTML = rows.map(r => `<ul>${pendingSetupRows.get(r).html}</ul>`).join('');
  [...tpl.content.children].forEach((ul, i) => rows[i].querySelector('.menu-subflyout').replaceChildren(...ul.childNodes));
  pendingSetupRows.clear();
};
function fillSetupRowFor(doctype) {
  for (const [row, pending] of pendingSetupRows) if (pending.names.has(doctype)) fillSetupRow(row);
}

function renderSidebarSubmenu() {
  if (menuBootHold) return; // 391.1: init draws the menu once
  const sub = document.getElementById('submenu-master');
  if (!sub) return;
  sub.replaceChildren();
  pendingSetupRows = new Map();

  // 162.5 (ask 191): the lists with their own menu entry, read once - a query per doctype was a cold-load cost.
  const ownEntry = new Set(Array.from(document.querySelectorAll('.sidebar-menu [data-doctype]'), a => a.dataset.doctype));
  const visible = state.activeDoctypes.filter(d => d.document_type === 'Master' && canReadDoctype(d.name) && !['PrintTemplate', 'StickerTemplate'].includes(d.name) &&
    !ownEntry.has(d.name));
  const needle = setupMenuFilter.trim().toLowerCase();
  const groupOf = d => SETUP_PRINTING.includes(d.name) ? 'Printing' : d.module === 'Inventory' && !SETUP_INVENTORY_ERP.includes(d.name) ? 'WMS' : (d.module || 'Other');
  // BLD-045: each label once; the sort below rebuilt both labels per comparison.
  const labels = new Map();
  const label = d => labels.get(d) || labels.set(d, String(getDoctypeLabel(d.name))).get(d);
  const matches = d =>
    !needle ||
    d.name.toLowerCase().includes(needle) ||
    label(d).toLowerCase().includes(needle) ||
    groupOf(d).toLowerCase().includes(needle);

  // The filter row is a <li> so it is a legal child of the <ul>, but it holds
  // no .submenu-item - which is exactly how applySidebarPermissions() tells
  // it apart from a real entry when deciding whether the whole flyout is empty.
  const tools = document.createElement('li');
  tools.className = 'submenu-tools';
  // 234.5: built as nodes, not markup - no HTML parse on each filter keystroke.
  const filterInput = Object.assign(document.createElement('input'), { type: 'text', className: 'submenu-filter', id: 'setup-menu-filter', placeholder: 'Filter setup lists...', defaultValue: setupMenuFilter, autocomplete: 'off' });
  tools.appendChild(filterInput);
  sub.appendChild(tools);
  filterInput.addEventListener('input', (e) => {
    setupMenuFilter = e.target.value;
    renderSidebarSubmenu();
    // Re-rendering replaced the node the user is typing into, so focus and
    // caret have to be restored or every keystroke after the first is lost.
    const fresh = document.getElementById('setup-menu-filter');
    if (fresh) { fresh.focus(); fresh.setSelectionRange(fresh.value.length, fresh.value.length); }
  });
  // Escape inside the filter clears it rather than closing the whole menu,
  // which is what the document-level Escape handler would otherwise do.
  filterInput.addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && setupMenuFilter) {
      e.stopPropagation();
      setupMenuFilter = '';
      renderSidebarSubmenu();
      document.getElementById('setup-menu-filter')?.focus();
    }
  });

  const entry = d => `<li><a class="submenu-item" data-view="${escapeHTMLText(d.name)}">${escapeHTMLText(label(d))}</a></li>`;
  const byModule = {};
  visible.filter(matches).forEach(d => (byModule[groupOf(d)] = byModule[groupOf(d)] || []).push(d));
  // 234.5: every module row is written in one go. A row each cost an HTML parse
  // and a Trusted Types trial report each (49.4.3) - ~300 ms of a phone's boot.
  const lazyRows = [];
  const rowsHTML = Object.keys(byModule).sort().map(mod => {
    const list = byModule[mod].sort((a, b) => labelOrder(label(a), label(b)));
    const advanced = list.filter(d => d.setup_advanced).map(entry).join('');
    const items = (SETUP_PAGES[mod] || '') + list.filter(d => !d.setup_advanced).map(entry).join('') + (advanced ? `<li class="submenu-group-label">Advanced</li>${advanced}` : '');
    if (needle) return `<li class="submenu-group-label">${escapeHTMLText(mod)}</li>${items}`;
    const lazy = !SETUP_PAGES[mod];
    if (lazy) lazyRows.push({ html: items, names: new Set(list.map(d => d.name)) });
    return `<li class="has-subflyout"${lazy ? ' data-setup-lazy' : ''}><a class="menu-item submenu-parent">${escapeHTMLText(mod)}</a><ul class="menu-subflyout">${lazy ? '' : items}</ul></li>`;
  }).join('');
  const rowsOut = rowsHTML || (needle ? '<li class="submenu-group-label">No setup list matches that.</li>' : '');
  if (rowsOut) sub.insertAdjacentHTML('beforeend', rowsOut);
  sub.querySelectorAll(':scope > li[data-setup-lazy]').forEach((row, i) => {
    row.removeAttribute('data-setup-lazy');
    pendingSetupRows.set(row, lazyRows[i]);
  });
  bindSubFlyoutRows(sub);
  // Setup's own flyout trigger has no read access left once every Master
  // doctype it lists is filtered out - re-evaluate the flyout-hiding pass
  // now that the list this depends on just changed.
  applySidebarPermissions();

  // One listener for every list entry, including those a row writes when it
  // first opens (module rows carry no data-view). 162.5: it replaces one
  // listener per entry, bound at boot.
  if (sub.dataset.entryClickBound) return;
  sub.dataset.entryClickBound = '1';
  sub.addEventListener('click', (e) => {
    const item = e.target.closest('.submenu-item[data-view]');
    if (!item || !sub.contains(item)) return;
    e.preventDefault();
    document.querySelectorAll('.submenu-item').forEach(i => i.classList.remove('active'));
    document.querySelectorAll('.menu-item').forEach(i => i.classList.remove('active'));

    document.getElementById('menu-master-definition').classList.add('active');
    item.classList.add('active');

    const doctype = item.getAttribute('data-view');
    currentDoctype = doctype;
    currentSearchQuery = '';
    currentTablePage = 1;
    renderView('doctype-table');
  });
}

// --- Navigation (Stage 47.6.3; desktop hide 65.8) ---------------------------
// Below the breakpoint the sidebar is an off-canvas drawer: Escape closes it
// and focus moves in and back (WCAG 2.1.2 / 2.4.3; ring scanners send only
// Tab/Enter). Above it the same toggle hides or shows the column. The query
// mirrors styles.css, read through matchMedia so zoom is honoured.
const NAV_DRAWER_QUERY = '(max-width: 820px)';

function navDrawerIsActive() {
  return window.matchMedia && window.matchMedia(NAV_DRAWER_QUERY).matches;
}

function setNavDrawer(open) {
  const container = document.getElementById('app-root');
  const toggle = document.getElementById('nav-toggle');
  const scrim = document.getElementById('nav-scrim');
  if (!container) return;
  container.classList.toggle('nav-open', !!open);
  if (toggle) {
    toggle.setAttribute('aria-expanded', open ? 'true' : 'false');
    toggle.setAttribute('aria-label', open ? 'Close navigation' : 'Open navigation');
  }
  // `hidden`, so the scrim also leaves the accessibility tree.
  if (scrim) scrim.hidden = !open;
  if (open) {
    // Focus into the drawer, and back to the toggle on close.
    const first = document.querySelector('#app-sidebar .menu-item');
    if (first && first.focus) first.focus();
  } else if (toggle && navDrawerIsActive() && toggle.focus) {
    toggle.focus();
  }
}

function closeNavDrawer() {
  setNavDrawer(false);
}

// BLD-038: a closed `.modal-overlay` is only transparent, so it stayed in the
// tab order. Each modal's open/close sets `.inert` itself (a MutationObserver
// lost the race with openFieldModal's synchronous focus()); this one-time pass
// inerts the overlays nothing has opened yet.
function initModalInertSync() {
  document.querySelectorAll('.modal-overlay').forEach(overlay => {
    overlay.inert = !overlay.classList.contains('open');
  });
}

function initNavDrawer() {
  const toggle = document.getElementById('nav-toggle');
  const scrim = document.getElementById('nav-scrim');
  const container = document.getElementById('app-root');
  if (!toggle || !container) return;

  // Stage 65.8 ("hide left menu like gmail"), remembered per browser.
  const showNav = (shown) => {
    container.classList.toggle('nav-hidden', !shown);
    toggle.setAttribute('aria-expanded', String(shown));
    toggle.setAttribute('aria-label', toggle.title = shown ? 'Hide menu' : 'Show menu');
  };
  let navHidden = false;
  try { navHidden = localStorage.getItem('erp_nav_hidden') === '1'; } catch (_) { /* blocked */ }
  if (!navDrawerIsActive()) showNav(!navHidden);
  toggle.addEventListener('click', (e) => {
    e.preventDefault();
    if (!navDrawerIsActive()) {
      navHidden = !container.classList.contains('nav-hidden');
      showNav(!navHidden);
      try { localStorage.setItem('erp_nav_hidden', navHidden ? '1' : ''); } catch (_) { /* blocked */ }
      return;
    }
    setNavDrawer(!container.classList.contains('nav-open'));
  });
  if (scrim) scrim.addEventListener('click', closeNavDrawer);

  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && container.classList.contains('nav-open')) {
      closeNavDrawer();
    }
  });

  // Picking a destination closes the drawer (delegated: covers the built
  // Setup submenu); a module row with a flyout is a disclosure, not one.
  const sidebar = document.getElementById('app-sidebar');
  if (sidebar) {
    sidebar.addEventListener('click', (e) => {
      if (!navDrawerIsActive()) return;
      const item = e.target && e.target.closest && e.target.closest('.menu-item');
      if (item && !item.matches('.menu-item-group, .submenu-parent')) closeNavDrawer();
    });
  }

  // Back above the breakpoint (rotation, zoom): no drawer state left behind.
  if (window.matchMedia) {
    const mq = window.matchMedia(NAV_DRAWER_QUERY);
    const onChange = () => { if (!mq.matches) { closeNavDrawer(); showNav(!navHidden); } };
    if (mq.addEventListener) mq.addEventListener('change', onChange);
    else if (mq.addListener) mq.addListener(onChange);
  }
}

function setupEventListeners() {
  // Stage 47.6.3: the operator-width navigation drawer.
  initNavDrawer();
  initModalInertSync();

  // Main Navigation links
  document.getElementById('menu-home').addEventListener('click', (e) => {
    e.preventDefault();
    setActiveMenu('menu-home');
    closeSubmenus();
    renderView('home');
  });
  // Stage 120: the logo = the Home menu item (which also closes the drawer).
  document.querySelectorAll('.brand-link').forEach(link => link.addEventListener('click', (e) => {
    e.preventDefault();
    document.getElementById('menu-home').click();
  }));

  document.getElementById('menu-doctype-builder').addEventListener('click', (e) => {
    e.preventDefault();
    setActiveMenu('menu-doctype-builder');
    closeSubmenus();
    renderView('doctype-builder');
  });

  document.getElementById('menu-pos').addEventListener('click', (e) => {
    e.preventDefault();
    setActiveMenu('menu-pos');
    closeSubmenus();
    renderView('pos');
  });

	document.getElementById('menu-oms').addEventListener('click', (e) => {
		e.preventDefault();
		setActiveMenu('menu-oms');
		closeSubmenus();
		renderView('oms');
	});

  const rfMenu = document.getElementById('menu-rf-traceability');
  if (rfMenu) {
    rfMenu.addEventListener('click', (e) => {
      e.preventDefault();
      setActiveMenu('menu-rf-traceability');
      closeSubmenus();
      renderView('rf-traceability');
    });
  }

  const returnsMenu = document.getElementById('menu-returns');
  if (returnsMenu) {
    returnsMenu.addEventListener('click', (e) => {
      e.preventDefault();
      setActiveMenu('menu-returns');
      closeSubmenus();
      renderView('returns');
    });
  }
  document.getElementById('menu-approvals').addEventListener('click', (e) => {
    e.preventDefault();
    setActiveMenu('menu-approvals');
    closeSubmenus();
    renderView('approvals');
  });

  document.getElementById('menu-vendor-invoices').addEventListener('click', (e) => {
    e.preventDefault();
    setActiveMenu('menu-vendor-invoices');
    closeSubmenus();
    renderView('vendor-invoices');
  });

  document.getElementById('menu-payment-proposals').addEventListener('click', (e) => {
    e.preventDefault();
    setActiveMenu('menu-payment-proposals');
    closeSubmenus();
    renderView('payment-proposals');
  });

  document.getElementById('menu-bank-reconciliation').addEventListener('click', (e) => {
    e.preventDefault();
    setActiveMenu('menu-bank-reconciliation');
    closeSubmenus();
    renderView('bank-reconciliation');
  });

  document.getElementById('menu-sales-invoices').addEventListener('click', (e) => {
    e.preventDefault();
    setActiveMenu('menu-sales-invoices');
    closeSubmenus();
    renderView('sales-invoices');
  });


  // Stage 88.1: an entry declared data-go="<view>[:tab]" (data-doctype for a list) needs no listener of its own.
  document.querySelector('.sidebar-menu').addEventListener('click', (e) => {
    const a = e.target.closest('a[data-go]');
    if (!a) return;
    e.preventDefault();
    setActiveMenu(a.id);
    closeSubmenus();
    if (a.dataset.doctype) { currentDoctype = a.dataset.doctype; currentSearchQuery = ''; currentTablePage = 1; }
    renderView(a.dataset.go);
  });

  document.getElementById('menu-knowledge-center').addEventListener('click', (e) => {
    e.preventDefault();
    setActiveMenu('menu-knowledge-center');
    closeSubmenus();
    currentHelpSlug = '';
    renderView('help');
  });

  document.getElementById('menu-rfq').addEventListener('click', (e) => {
    e.preventDefault();
    setActiveMenu('menu-rfq');
    closeSubmenus();
    renderView('rfq');
  });

  document.getElementById('menu-stickers').addEventListener('click', (e) => {
    e.preventDefault();
    setActiveMenu('menu-stickers');
    closeSubmenus();
    renderView('stickers');
  });

  document.getElementById('menu-assets').addEventListener('click', (e) => {
    e.preventDefault();
    setActiveMenu('menu-assets');
    closeSubmenus();
    renderView('assets');
  });

  document.getElementById('menu-expenses').addEventListener('click', (e) => {
    e.preventDefault();
    setActiveMenu('menu-expenses');
    closeSubmenus();
    renderView('expenses');
  });

  // Purchase Requisition (Stage 26.3.2) - same generic doctype-table pattern
  // as Vendors/Bins below: its schema is flat (no line items), so
  // unlike GRN/Purchase Orders it doesn't need a bespoke screen, just this
  // sidebar entry plus the Submit-for-Approval/Convert row actions added to
  // the generic table itself (renderDocTable).
  document.getElementById('menu-purchase-requisitions').addEventListener('click', (e) => { e.preventDefault(); setActiveMenu('menu-purchase-requisitions'); closeSubmenus(); currentDoctype = 'PurchaseRequisition'; currentSearchQuery = ''; currentTablePage = 1; renderView('doctype-table'); });

  document.getElementById('menu-purchase-orders').addEventListener('click', (e) => {
    e.preventDefault();
    setActiveMenu('menu-purchase-orders');
    closeSubmenus();
    renderView('purchase-orders');
  });

  // GRN Workbench (Stage 26.3.1) - dedicated screen, same pattern as
  // Purchase Orders above rather than the generic doctype-table view: GRN's
  // one mandatory field (received_items) is a JSON blob no one could
  // realistically hand-type, so this needs its own line-item form.
  document.getElementById('menu-grn').addEventListener('click', (e) => {
    e.preventDefault();
    setActiveMenu('menu-grn');
    closeSubmenus();
    renderView('grn');
  });

  // Purchase Return (Stage 57.15) - dedicated screen for the same reason as
  // the GRN Workbench: its lines come from the GRN, not from hand-typed JSON.
  document.getElementById('menu-purchase-returns').addEventListener('click', (e) => {
    e.preventDefault();
    setActiveMenu('menu-purchase-returns');
    closeSubmenus();
    renderView('purchase-returns');
  });

  // "Vendors" is a real doctype now (Stage 13.9) - point it at the same
  // generic doctype-table view the Master Definition submenu already uses,
  // rather than a bespoke screen.
  document.getElementById('menu-vendors').addEventListener('click', (e) => {
    e.preventDefault();
    setActiveMenu('menu-vendors');
    closeSubmenus();
    currentDoctype = 'Vendor';
    currentSearchQuery = '';
    currentTablePage = 1;
    renderView('doctype-table');
  });

  // Stage 30.5.5 retired the old Stores master (nothing could select one; its
  // fields moved to Location). Settings › Stores (item 301, data-go="stores")
  // is view-stores.js over the Location records, not that master.

  // POS Profile (Stage 20.6) - same generic doctype-table pattern as Vendors above.
  document.getElementById('menu-pos-profiles').addEventListener('click', (e) => { e.preventDefault(); setActiveMenu('menu-pos-profiles'); closeSubmenus(); currentDoctype = 'POSProfile'; currentSearchQuery = ''; currentTablePage = 1; renderView('doctype-table'); });

  // Bin (Stage 20.16) - same generic doctype-table pattern as POS Profile/Vendors above.
  document.getElementById('menu-bins').addEventListener('click', (e) => { e.preventDefault(); setActiveMenu('menu-bins'); closeSubmenus(); currentDoctype = 'Bin'; currentSearchQuery = ''; currentTablePage = 1; renderView('doctype-table'); });

  // Stage 42.3.1/42.3.4/42.3.5: masters/logs on the generic doctype-table
  // pattern, same as Bin above.
  document.getElementById('menu-dock-doors').addEventListener('click', (e) => { e.preventDefault(); setActiveMenu('menu-dock-doors'); closeSubmenus(); currentDoctype = 'DockDoor'; currentSearchQuery = ''; currentTablePage = 1; renderView('doctype-table'); });
  document.getElementById('menu-trailers').addEventListener('click', (e) => { e.preventDefault(); setActiveMenu('menu-trailers'); closeSubmenus(); currentDoctype = 'Trailer'; currentSearchQuery = ''; currentTablePage = 1; renderView('doctype-table'); });
  document.getElementById('menu-holds').addEventListener('click', (e) => { e.preventDefault(); setActiveMenu('menu-holds'); closeSubmenus(); currentDoctype = 'Hold'; currentSearchQuery = ''; currentTablePage = 1; renderView('doctype-table'); });
  document.getElementById('menu-hold-release-requests').addEventListener('click', (e) => { e.preventDefault(); setActiveMenu('menu-hold-release-requests'); closeSubmenus(); currentDoctype = 'HoldReleaseRequest'; currentSearchQuery = ''; currentTablePage = 1; renderView('doctype-table'); });
  document.getElementById('menu-crossdock-plans').addEventListener('click', (e) => { e.preventDefault(); setActiveMenu('menu-crossdock-plans'); closeSubmenus(); currentDoctype = 'CrossDockPlan'; currentSearchQuery = ''; currentTablePage = 1; renderView('doctype-table'); });
  document.getElementById('menu-rf-receiving').addEventListener('click', (e) => { e.preventDefault(); setActiveMenu('menu-rf-receiving'); closeSubmenus(); renderView('rf-receiving'); });
  document.getElementById('menu-waves').addEventListener('click', (e) => { e.preventDefault(); setActiveMenu('menu-waves'); closeSubmenus(); currentDoctype = 'Wave'; currentSearchQuery = ''; currentTablePage = 1; renderView('doctype-table'); });
  document.getElementById('menu-sortation').addEventListener('click', (e) => { e.preventDefault(); setActiveMenu('menu-sortation'); closeSubmenus(); renderView('sortation'); });
  document.getElementById('menu-loading').addEventListener('click', (e) => { e.preventDefault(); setActiveMenu('menu-loading'); closeSubmenus(); renderView('loading-dock'); });
  document.getElementById('menu-appointments').addEventListener('click', (e) => { e.preventDefault(); setActiveMenu('menu-appointments'); closeSubmenus(); renderView('appointment-calendar'); });
  document.getElementById('menu-yard-board').addEventListener('click', (e) => { e.preventDefault(); setActiveMenu('menu-yard-board'); closeSubmenus(); renderView('yard-board'); });
  document.getElementById('menu-place-hold').addEventListener('click', (e) => { e.preventDefault(); setActiveMenu('menu-place-hold'); closeSubmenus(); renderView('place-hold'); });

  // Offline Sync Review (Stage 20.13) - same generic doctype-table pattern as POS Profile/Bin above.
  document.getElementById('menu-pos-offline-sync').addEventListener('click', (e) => { e.preventDefault(); setActiveMenu('menu-pos-offline-sync'); closeSubmenus(); currentDoctype = 'POSOfflineSyncVariance'; currentSearchQuery = ''; currentTablePage = 1; renderView('doctype-table'); });

  // Offline Queue Gaps (24.36) - same generic doctype-table pattern as Offline Sync Review above.
  document.getElementById('menu-pos-offline-gaps').addEventListener('click', (e) => { e.preventDefault(); setActiveMenu('menu-pos-offline-gaps'); closeSubmenus(); currentDoctype = 'POSOfflineQueueGap'; currentSearchQuery = ''; currentTablePage = 1; renderView('doctype-table'); });

  ['menu-inventory', 'menu-journal-vouchers', 'menu-transfers', 'menu-stock-moves', 'menu-stock-locations', 'menu-location-movement', 'menu-putaway', 'menu-warehouse-cockpit', 'menu-bin-conditions', 'menu-bin-tools', 'menu-cycle-count', 'menu-asn', 'menu-lpn', 'menu-bin-replenishment', 'menu-wave-picking', 'menu-mobile-picking', 'menu-users', 'menu-roles', 'menu-prefix-configs', 'menu-approval-rules', 'menu-dynamic-labels', 'menu-extension-hooks', 'menu-api-access', 'menu-addons', 'menu-subscription', 'menu-audit-logs', 'menu-system-status', 'menu-configuration', 'menu-tenant-entitlements', 'menu-tenant-usage', 'menu-platform-console', 'menu-control-panel'].forEach(id => {
    const btn = document.getElementById(id);
    if (btn) {
      btn.addEventListener('click', (e) => {
        e.preventDefault();
        setActiveMenu(id);
        closeSubmenus();
        const viewName = id.replace('menu-', '');
        renderView(viewName);
      });
    }
  });

  // Stage 139: the top box is the Ctrl+K box only; a record list searches in
  // its own box (handleTableSearch), so typing here no longer redraws a list.
  loadViewModule('./shortcuts.js').catch(e => console.error('[139] shortcuts', e));
  shellSteady = loadViewModule('./shell-steady.js').catch(() => null); // 152

  // Refresh (Stage 53.17: was labelled "Sync"). Re-fetches the two things that
  // go stale when an administrator changes a label or a doctype field, and
  // touches nothing else - every cache, and every half-finished screen, is
  // deliberately left exactly as it was. That is the whole distinction from
  // Reset below.
  document.getElementById('sync-btn').addEventListener('click', async () => {
    if (await showCustomConfirm('Re-fetch labels and screen definitions from the server?\n\nEverything you have open stays as it is, and cached data is kept. If you need a genuinely clean slate, use Reset in the user menu (bottom left) instead.', 'Refresh')) {
      await fetchLabels();
      await fetchRegisteredDoctypes();
      (window.rerenderKeeping || renderView)(currentView, true);
      showToast('Labels and screen definitions re-fetched.', { variant: 'success', title: 'Refreshed' });
    }
  });

  document.getElementById('reset-btn')?.addEventListener('click', resetClientState);

  // Stage 39.5: contextual help for the screen you are on.
  document.getElementById('help-btn')?.addEventListener('click', () => openHelpDrawer(currentView));

  setupAccountMenu();
}

// Reset (Stage 53.17): drops what Refresh and F5 keep (F5 reads the same
// sessionStorage back) - the SWR cache, in-memory state, nav state, unsaved
// screen work incl. the POS till and the kept PO and goods receipt (446). Keeps the session and theme, and refuses
// while unsynced offline sales are queued (real sales, not cache).
async function resetClientState() {
  // Guard first, before anything is cleared and before the user is asked to
  // confirm - there is no point confirming an action that must not proceed.
  const queued = getOfflineQueue().length;
  if (queued > 0) {
    await showCustomAlert(
      `${queued} offline sale${queued === 1 ? '' : 's'} ${queued === 1 ? 'is' : 'are'} still waiting to reach the server. Reset will not run while that is true - these are completed sales, not cached data, and clearing them would lose them.\n\nReconnect and let them sync (or click the offline badge on the POS screen to sync now), then try Reset again.`,
      'Unsynced Sales — Reset Blocked');
    return;
  }

  const confirmed = await showCustomConfirm(
    'Reset clears every cached copy this browser is holding and discards all unsaved work on screen — including anything in the POS till that has not been completed.\n\n' +
    'Your login, your theme and everything already saved on the server are untouched, and nothing is deleted from the server.\n\n' +
    'Reset now?', 'Reset');
  if (!confirmed) return;

  // 1. The cache the user actually means. Collect the keys first and delete
  //    afterwards: removing from sessionStorage while iterating it by index
  //    reindexes the remaining entries and silently skips every other one.
  try {
    const swrKeys = [];
    for (let i = 0; i < sessionStorage.length; i++) {
      const key = sessionStorage.key(i);
      if (key && key.startsWith(SWR_PREFIX)) swrKeys.push(key);
    }
    swrKeys.forEach(k => sessionStorage.removeItem(k));
    sessionStorage.removeItem('erp_setup_advanced_open');
  } catch (e) {
    // Private browsing / quota / storage disabled. A cache that cannot be read
    // cannot be stale either, so this is not a failure worth stopping for.
  }

  // 2. The sidebar's remembered shape. Left to rebuild from the fresh doctype
  //    list rather than from a remembered one that may name retired screens.
  try { localStorage.removeItem(NAV_STATE_KEY); } catch (e) { /* see above */ }

  // 2b. 446: this person's kept work (a half-typed PO, a goods receipt). The
  //     readers go first, so the screen code about to be dropped (step 5)
  //     cannot write it back as the page hides.
  keepReaders.clear();
  clearTimeout(keepTimer);
  window.screenKeepClear?.(); // 513.3: and the screen a refresh would put back
  try {
    const mine = `${KEEP_PREFIX}${keepWho()}:`;
    const keys = [];
    for (let i = 0; i < localStorage.length; i++) {
      const key = localStorage.key(i);
      if (key && key.startsWith(mine)) keys.push(key);
    }
    keys.forEach(k => localStorage.removeItem(k));
  } catch (e) { /* see above */ }

  // 3. In-memory caches. Re-fetched immediately below; emptied first so a
  //    failed re-fetch shows an honest empty screen rather than stale rows
  //    the user would have no way to recognise as stale.
  state.activeDoctypes = [];
  state.activeDocFields = [];
  state.docData = [];
  state.docTotal = 0;
  state.docTotalEstimated = false;
  state.prefixConfigs = [];
  state.approvalRules = [];
  state.labels = {};
  state.auditLogs = [];
  state.systemLogs = [];
  quickCreateReturn = null;

  // 4. The till. Called through window because view-pos.js is lazy-loaded
  //    (BLD-041) - on a browser that has never opened POS the module is not
  //    there, and that is not an error, it is simply nothing to clear.
  posCart = [];
  posCartNumber = '';
  posOpenSessionId = '';
  if (typeof window.clearPOSTillState === 'function') {
    try { window.clearPOSTillState(); } catch (e) { /* the screen is about to be rebuilt anyway */ }
  }

  // 5. The screen code itself. Dropping the module registry alone would not be
  //    enough - the next import() would be served the identical URL out of the
  //    browser's HTTP cache. The bust param is what makes the re-fetch real,
  //    and re-importing under a new URL also re-runs each module's top-level
  //    state (a frozen till, a locked store) back to its initial values.
  viewModuleCacheBust = String(Date.now());
  loadedViewModules.clear();
  viewModuleLoadAttempts.clear();

  // 6. Rebuild from the server.
  await fetchLabels();
  await fetchRegisteredDoctypes();
  await fetchAndApplyPermissions();
  renderView(currentView);
  showToast('Cached data cleared and reloaded from the server.', { variant: 'success', title: 'Reset Complete' });
}

// Account menu: a single clickable avatar/name trigger in the sidebar
// footer that opens a small popover (My Profile / Sign Out), replacing the
// Theme (Stage 28.2): light / dark / system. 'system' (and any unknown value)
// lets the CSS media query follow the OS; 'light'/'dark' force a choice. The
// choice is cached in localStorage (applied pre-paint by the inline script in
// index.html <head>, so there's no light-mode flash) and persisted per-user
// server-side via PUT /api/v1/me, so it follows the user across devices -
// reconciled against the server value on load in fetchAndApplyProfile.
const THEME_STORAGE_KEY = 'erp-theme';
const VALID_THEMES = ['light', 'dark', 'system'];

function getStoredTheme() {
  const t = localStorage.getItem(THEME_STORAGE_KEY);
  return VALID_THEMES.includes(t) ? t : 'system';
}

function applyTheme(pref) {
  const t = VALID_THEMES.includes(pref) ? pref : 'system';
  document.documentElement.setAttribute('data-theme', t);
  document.querySelectorAll('.theme-seg-btn').forEach(btn => {
    btn.classList.toggle('active', btn.getAttribute('data-theme-choice') === t);
  });
}

function setTheme(pref, persistToServer) {
  applyTheme(pref);
  try { localStorage.setItem(THEME_STORAGE_KEY, pref); } catch (e) {}
  if (persistToServer && localStorage.getItem('erp_token')) {
    // Fire-and-forget: a failed save just means the choice stays local this
    // session; it's already applied and cached either way.
    apiFetch('/api/v1/me', { method: 'PUT', body: JSON.stringify({ theme_preference: pref }) });
  }
}

// old bare logout icon button. Closes on an outside click, Escape, or after
// either action so it never lingers open behind a navigated-away view.
function setupAccountMenu() {
  const menu = document.getElementById('account-menu');
  const trigger = document.getElementById('account-menu-trigger');
  const popover = document.getElementById('account-popover');
  if (!menu || !trigger || !popover) return;

  const closeAccountMenu = () => {
    menu.classList.remove('open');
    popover.classList.add('hidden');
    trigger.setAttribute('aria-expanded', 'false');
  };
  const toggleAccountMenu = () => {
    const opening = popover.classList.contains('hidden');
    if (opening) {
      menu.classList.add('open');
      popover.classList.remove('hidden');
      trigger.setAttribute('aria-expanded', 'true');
    } else {
      closeAccountMenu();
    }
  };

  trigger.addEventListener('click', (e) => {
    e.stopPropagation();
    toggleAccountMenu();
  });
  document.addEventListener('click', (e) => {
    if (!menu.contains(e.target)) closeAccountMenu();
  });
  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') closeAccountMenu();
  });

  document.getElementById('account-menu-profile-btn').addEventListener('click', () => {
    closeAccountMenu();
    setActiveMenu(null);
    closeSubmenus();
    renderView('profile');
  });

  document.getElementById('logout-btn').addEventListener('click', async () => {
    closeAccountMenu();
    if (await showCustomConfirm('Are you sure you want to log out?')) {
      logout();
    }
  });

  // Theme selector: reflect the current choice and wire the three segments.
  applyTheme(getStoredTheme());
  document.querySelectorAll('.theme-seg-btn').forEach(btn => {
    btn.addEventListener('click', (e) => {
      e.stopPropagation();
      setTheme(btn.getAttribute('data-theme-choice'), true);
    });
  });
}

// ---------------------------------------------------------------------------
// Release identity: the quiet "v0.1.0 · 4 Oct 2026" line under the profile
// chip in the sidebar footer.
//
// Nothing here is hand-maintained. The semver comes from the embedded
// internal/server/VERSION file and the release date is derived server-side
// from the -ldflags build timestamp that manage.ps1, deploy/deploy.ps1,
// promote.ps1 and CI all stamp into every release build - so a deploy
// updates what this shows by itself, with no file to remember to edit.
// ---------------------------------------------------------------------------

// Public route, so a plain fetch rather than apiFetch: it still renders if a
// tenant/permission call fails; no-store, to show the binary running now.
// Stage 141.4: one request per page - shell-identity.js reads the same.
function versionInfo() {
  return (versionInfo.p ||= fetch('/api/v1/version', { cache: 'no-store' }).then(r => (r.ok ? r.json() : null)).catch(() => null));
}

async function loadAppVersion() {
  const line = document.getElementById('app-version-line');
  if (!line) return;
  const info = await versionInfo(); // offline or blocked: the line stays hidden
  if (!info || !info.version) return;

  // The sidebar carries the bare number. Everything else - the word
  // "Version", the word "Released", the spelled-out month - was stripped on
  // the user's call (2026-10-04): this is a reference string, not a sentence.
  line.textContent = info.version;

  const num = document.getElementById('app-version-pop-num');
  const date = document.getElementById('app-version-pop-date');
  if (num) num.textContent = info.version;
  if (date) date.textContent = formatReleaseDate(info.release_date) || 'dev build';

  line.classList.remove('hidden');
  setupAppVersionPopup();
}

// "4/10/26" from "2026-10-04" - day/month/two-digit year, built from the ISO
// parts rather than toLocaleDateString. Locale formatting was the first
// implementation and was wrong here twice over: it renders US month-first
// ("10/4/26") on a US-locale browser, inverting the day and month for an
// Indian reader, and it cannot be pinned without hardcoding a locale anyway.
// Returns '' for the empty release_date an unstamped `go build` produces,
// which the caller renders as a dev build.
function formatReleaseDate(isoDate) {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(isoDate || '');
  if (!m) return '';
  const [, year, month, day] = m;
  return `${Number(day)}/${Number(month)}/${year.slice(2)}`;
}

// Hover, keyboard focus and tap all open the popup; it closes on leave, blur,
// Escape, or an outside click. Touch needs the click path because a device
// with no pointer never fires mouseenter - which is exactly why the native
// `title` tooltip this replaced was unreachable on a phone.
function setupAppVersionPopup() {
  const line = document.getElementById('app-version-line');
  const pop = document.getElementById('app-version-pop');
  if (!line || !pop || line.dataset.popupBound) return;
  line.dataset.popupBound = '1';

  const show = () => { pop.classList.remove('hidden'); line.setAttribute('aria-expanded', 'true'); };
  const hide = () => { pop.classList.add('hidden'); line.setAttribute('aria-expanded', 'false'); };

  // 377.3: pointer events, so a tap's enter does not open what its click
  // then toggles shut. A mouse gets the same enter and leave as before.
  line.addEventListener('pointerenter', (e) => { if (isHoverPointer(e)) show(); });
  line.addEventListener('pointerleave', (e) => { if (isHoverPointer(e)) hide(); });
  line.addEventListener('focus', show);
  line.addEventListener('blur', hide);
  // 377.3: Chrome on a phone focuses the button as the finger lands, which
  // opens the popup, so the click then toggled it shut. A finger's tap goes
  // by the state it found; a mouse and the keyboard toggle as before.
  let tapFoundOpen = null;
  line.addEventListener('pointerdown', (e) => {
    tapFoundOpen = isHoverPointer(e) ? null : !pop.classList.contains('hidden');
  });
  line.addEventListener('pointercancel', () => { tapFoundOpen = null; });
  line.addEventListener('click', (e) => {
    e.stopPropagation();
    if (tapFoundOpen !== null) {
      const wasOpen = tapFoundOpen;
      tapFoundOpen = null;
      wasOpen ? hide() : show();
      return;
    }
    pop.classList.contains('hidden') ? show() : hide();
  });
  document.addEventListener('click', (e) => {
    if (!pop.classList.contains('hidden') && !line.contains(e.target)) hide();
  });
  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') hide();
  });
}


function setActiveMenu(menuId) {
  document.querySelectorAll('.menu-item').forEach(item => item.classList.remove('active'));
  document.querySelectorAll('.submenu-item').forEach(item => item.classList.remove('active'));
  const activeMenu = document.getElementById(menuId);
  if (!activeMenu) return;
  activeMenu.classList.add('active');
  // Nav redesign: a screen inside a module's flyout also marks that
  // module's own trigger active, so the sidebar still shows which module
  // you're in once the flyout itself closes (mouse moves away).
  const flyoutParent = activeMenu.closest('.has-flyout');
  if (flyoutParent) {
    const groupTrigger = flyoutParent.querySelector('.menu-item-group');
    if (groupTrigger && groupTrigger !== activeMenu) groupTrigger.classList.add('active');
  }
  // 373.2: and the group row it sits in, so an open menu shows which group holds this screen.
  activeMenu.closest('.has-subflyout')?.querySelector(':scope > .submenu-parent')?.classList.add('active');
}

// Visual gap between a module row and its flyout panel. The same value is
// spanned by the invisible hover bridge below, so the gap is only a gap to
// the eye - never to the pointer.
const FLYOUT_GAP_PX = 8;
// Grace period before a flyout closes once the pointer has genuinely left
// both the module row and the flyout. Long enough to survive an overshoot,
// short enough not to feel sticky.
const FLYOUT_HIDE_DELAY_MS = 200;

// One shared hide timer for the whole sidebar, deliberately not one per
// container (Stage 28.5 fix): with per-container timers, sliding from module
// A down to module B left A's already-scheduled timer running, and 200ms
// later it fired the *global* closeSubmenus() and shut B's freshly-opened
// flyout. The menu vanished from under the pointer and the click that
// followed landed on the page behind it - which is what "I click the menu
// and nothing opens" actually was. A single timer means opening anything
// cancels the pending close, whichever module scheduled it.
let flyoutHideTimer = null;
// Dwell before hovering a *different* module row takes the open menu away
// from the current one. Its only job is to stop a fast sweep down the sidebar
// strobing every module's menu on the way past; it sits well under the ~100ms
// a human reads as instant, so a row you actually stop on opens with no
// perceptible wait.
const FLYOUT_SWITCH_DELAY_MS = 60;
// Longer dwell, applied ONLY while the pointer is genuinely still travelling
// into the panel that is already open - i.e. cutting the corner diagonally
// across the rows between that module and the item it is aiming at. It is
// re-evaluated on every move, so the moment the pointer stops aiming the wait
// collapses back to FLYOUT_SWITCH_DELAY_MS instead of running to term.
const FLYOUT_AIM_GRACE_MS = 220;
let flyoutOpenTimer = null;
// Which container a pending open belongs to, so leaving row B can never cancel
// an open that row C has already scheduled.
let flyoutOpenTarget = null;

// Pointer trail for the aim test, sampled over a short window rather than
// frame to frame: at 120Hz a single frame's delta is sub-pixel and mostly
// noise, which is why the previous test came out true on idle jitter.
const AIM_WINDOW_MS = 90;
// Minimum horizontal travel across that window to count as a deliberate reach
// for the panel rather than drift.
const AIM_MIN_DX_PX = 12;
// Vertical tolerance on where the trajectory is projected to cross the panel.
const AIM_SLOP_PX = 24;

let flyoutPointerSamples = [];
document.addEventListener('pointermove', (e) => {
  const now = performance.now();
  flyoutPointerSamples.push({ x: e.clientX, y: e.clientY, t: now });
  // Keep just enough history to span AIM_WINDOW_MS. The length cap is a
  // belt-and-braces bound: at a real pointer's 8-16ms sample rate the time
  // test alone holds this at ~12 entries, but it never prunes at all for
  // samples that share a timestamp, so the cap keeps a synthetic or coalesced
  // burst from growing the array without limit.
  while (flyoutPointerSamples.length > 2 &&
         (now - flyoutPointerSamples[1].t > AIM_WINDOW_MS || flyoutPointerSamples.length > 32)) {
    flyoutPointerSamples.shift();
  }
}, { passive: true, capture: true });

// True only when the pointer is heading into the open flyout panel: moving right,
// fast enough to be deliberate, and aimed at the panel's vertical span (a looser
// test made every module switch wait the 500 ms aim grace at random).
function pointerAimingAtOpenFlyout(exceptContainer) {
  const openContainer = document.querySelector('.has-flyout.flyout-open');
  if (!openContainer || openContainer === exceptContainer) return false;
  const panel = openContainer.querySelector('.menu-flyout');
  if (!panel) return false;

  const first = flyoutPointerSamples[0];
  const last = flyoutPointerSamples[flyoutPointerSamples.length - 1];
  if (!first || !last || first === last) return false;
  // Pointer has come to rest - resting is intent to switch, not to travel.
  if (performance.now() - last.t > AIM_WINDOW_MS * 2) return false;

  const dx = last.x - first.x;
  const dy = last.y - first.y;
  if (dx < AIM_MIN_DX_PX) return false;

  const r = panel.getBoundingClientRect();
  const runway = r.left - last.x;
  if (runway <= 0) return false;   // already level with or past the panel
  const projectedY = last.y + (dy / dx) * runway;
  return projectedY >= r.top - AIM_SLOP_PX && projectedY <= r.bottom + AIM_SLOP_PX;
}

function cancelFlyoutHide() {
  if (flyoutHideTimer) { clearTimeout(flyoutHideTimer); flyoutHideTimer = null; }
}

// 377.4: a finger does not hover. A tap sends pointerenter as it lands and
// pointerleave as it lifts, and iPhone Safari drops the click when the enter
// has just opened a menu. So the flyout opened, the leave shut it 200 ms
// later, and only sometimes did a click come in time to reopen it ("once it
// is working once not"). Touch opens by tap and closes by a tap elsewhere;
// a mouse and a pen keep hover exactly as before.
function isHoverPointer(e) {
  return !e || e.pointerType !== 'touch';
}

// 326.1: one popup at a time. A page's own drop-down list or date picker is
// drawn above every layer, so a menu opened by hover while one shows sat on
// the page beside it. :open matches a select or input while its picker shows;
// a browser without :open never blocks the menu.
function pagePickerOpen() {
  const el = document.activeElement;
  if (!el || (el.tagName !== 'SELECT' && el.tagName !== 'INPUT') || el.closest('.has-flyout')) return false;
  try { return el.matches(':open'); } catch { return false; }
}

// Pass a container to cancel only an open that container itself scheduled.
function cancelFlyoutOpen(onlyFor) {
  if (onlyFor && flyoutOpenTarget && flyoutOpenTarget !== onlyFor) return;
  if (flyoutOpenTimer) { clearTimeout(flyoutOpenTimer); flyoutOpenTimer = null; }
  flyoutOpenTarget = null;
}

function scheduleFlyoutHide() {
  cancelFlyoutHide();
  flyoutHideTimer = setTimeout(() => { flyoutHideTimer = null; closeSubmenus(); }, FLYOUT_HIDE_DELAY_MS);
}

// Positions a module's flyout beside its trigger (JS-computed, not CSS
// position:absolute, so it's never clipped by .sidebar-menu's own
// overflow-y:auto) and shows it.
function openFlyout(container) {
  const trigger = container.querySelector('.menu-item-group');
  const flyout = container.querySelector('.menu-flyout');
  if (!trigger || !flyout) return;

  // Any pending close is for a menu the pointer has since come back to (or
  // moved on from) - either way it must not fire against this one. Exactly
  // one module flyout is open at a time.
  cancelFlyoutHide();
  closeSubmenus(container);

  const rect = trigger.getBoundingClientRect();
  const margin = 12;
  flyout.classList.add('open');   // must be displayed before scrollHeight is meaningful
  // Stage 88.1: on a phone the drawer is nearly full width, so the menu overlaps it rather than run off-screen.
  flyout.style.left = `${Math.round(Math.max(0, Math.min(rect.right + FLYOUT_GAP_PX, innerWidth - 8 - flyout.offsetWidth)))}px`;
  // Stage 88.1: data-fill="<module>:<fn>" fills a flyout from a lazy module the first time it opens.
  const [file, fill] = (flyout.dataset.fill || '').split(':');
  if (fill && !flyout.dataset.filled) {
    flyout.dataset.filled = '1';
    loadViewModule(`/${file}?v=1`).then(m => m[fill](flyout)).then(() => {
      applySidebarPermissions();
      bindSubFlyoutRows(flyout);
      if (container.classList.contains('flyout-open')) openFlyout(container);
    }).catch(() => delete flyout.dataset.filled);
  }

  // A long flyout (Stock's 11 screens, Master Definition's ~25 master
  // doctypes) anchored to a trigger low in the sidebar used to be capped at
  // the space *below* that trigger, which pushed its last items off the
  // bottom of the screen - reachable only by scrolling inside the menu, and
  // in practice not reachable at all, because the pointer had to leave the
  // menu to get there. Instead: give it its natural height where that fits,
  // and slide the whole panel up so its bottom stays on screen. Only a menu
  // taller than the entire viewport still scrolls internally.
  const viewportMax = Math.max(120, window.innerHeight - margin * 2);
  const naturalHeight = flyout.scrollHeight;
  const height = Math.min(naturalHeight, viewportMax);
  let top = Math.round(rect.top);
  if (top + height > window.innerHeight - margin) {
    top = Math.round(Math.max(margin, window.innerHeight - margin - height));
  }
  flyout.style.top = `${top}px`;
  flyout.style.maxHeight = `${viewportMax}px`;
  container.classList.add('flyout-open');

  // Invisible hover bridge over that gap. The gap is outside the container's
  // own box, so a pointer crossing it - or pausing in it, which anyone
  // reaching for a submenu item does - fired container's mouseleave and
  // started the close. The bridge is a child of the container, so the
  // mouseenter/mouseleave pair counts it as "still on the menu", and it is
  // pure hit area: transparent, painted nothing, removed from the flow.
  let bridge = container.querySelector('.menu-flyout-bridge');
  if (!bridge) {
    bridge = document.createElement('div');
    bridge.className = 'menu-flyout-bridge';
    bridge.setAttribute('aria-hidden', 'true');
    container.appendChild(bridge);
  }
  // Spans the full vertical range of both the row and the panel, since the
  // panel may now sit above the row as well as below it.
  const bridgeTop = Math.min(top, Math.round(rect.top));
  const bridgeBottom = Math.max(top + height, Math.round(rect.bottom));
  bridge.style.top = `${bridgeTop}px`;
  bridge.style.left = `${Math.round(rect.right)}px`;
  bridge.style.width = `${FLYOUT_GAP_PX + 2}px`;
  bridge.style.height = `${bridgeBottom - bridgeTop}px`;
  bridge.style.display = 'block';
}

// Closes every open module flyout. Pass a container to leave that one open
// (used by openFlyout to swap which module is showing without a flicker).
function closeSubmenus(except) {
  if (!except) cancelFlyoutOpen();
  document.querySelectorAll('.has-flyout.flyout-open').forEach(c => {
    if (c === except) return;
    c.classList.remove('flyout-open');
    const f = c.querySelector('.menu-flyout');
    if (f) f.classList.remove('open');
    closeSubFlyouts(c);
    const b = c.querySelector('.menu-flyout-bridge');
    if (b) b.style.display = 'none';
  });
  // Defensive: catch any flyout left marked open without its container class.
  document.querySelectorAll('.menu-flyout.open').forEach(f => {
    if (except && except.contains(f)) return;
    f.classList.remove('open');
  });
}

// Module-grouped sidebar (Stage 20): hover or click a module to show its screens in a
// flyout. Idempotent per container (data-flyout-bound), so views may re-run it.
// Stage 88.1: a row's second menu is a DOM child of the row, flush with the flyout;
// switching rows waits a moment so a diagonal reach does not swap it.
let subFlyoutTimer = null;
function closeSubFlyouts(scope, except) {
  scope.querySelectorAll('.subflyout-open').forEach(row => {
    if (row === except) return;
    row.classList.remove('subflyout-open');
    row.querySelector('.menu-subflyout').classList.remove('open');
  });
}
function openSubFlyout(row) {
  clearTimeout(subFlyoutTimer);
  fillSetupRow(row); // 162.5: a Setup row's lists are written on first open
  const flyout = row.closest('.menu-flyout'), panel = row.querySelector('.menu-subflyout');
  closeSubFlyouts(flyout, row);
  panel.classList.add('open');
  panel.classList.toggle('cols-2', panel.children.length > 14);
  row.classList.add('subflyout-open');
  const f = flyout.getBoundingClientRect(), r = row.getBoundingClientRect(), m = 12;
  const max = Math.max(120, innerHeight - m * 2), h = Math.min(panel.scrollHeight, max);
  panel.style.left = `${Math.round(Math.max(m, Math.min(f.right - 2, innerWidth - m - panel.offsetWidth)))}px`;
  panel.style.top = `${Math.round(Math.max(m, Math.min(r.top - 7, innerHeight - m - h)))}px`;
  panel.style.maxHeight = `${max}px`;
}
function bindSubFlyoutRows(flyout) {
  flyout.querySelectorAll(':scope > li').forEach(row => {
    if (row.dataset.subBound) return;
    row.dataset.subBound = '1';
    const sub = row.classList.contains('has-subflyout');
    row.addEventListener('pointerenter', (e) => {
      if (!isHoverPointer(e)) return; // 377.4
      clearTimeout(subFlyoutTimer);
      if (sub && !flyout.querySelector('.subflyout-open')) return openSubFlyout(row);
      if (!row.classList.contains('subflyout-open')) subFlyoutTimer = setTimeout(() => sub ? openSubFlyout(row) : closeSubFlyouts(flyout), 150);
    });
    row.addEventListener('pointerleave', () => clearTimeout(subFlyoutTimer));
    // Focusable, so a tap keeps focus inside the module (focusout would otherwise close it on a phone).
    if (sub) { row.firstElementChild.tabIndex = 0; row.firstElementChild.addEventListener('click', () => openSubFlyout(row)); }
  });
}

let moduleFlyoutDocListenersBound = false;
function setupModuleFlyouts() {
  // Sibling entries with no flyout of their own (Home, Knowledge Center). Hovering one should put the open menu away - but on
  // the same dwell rule as switching modules, because the diagonal from a
  // module row down to an item near the bottom of its flyout sweeps straight
  // across these too. Without this they were dead zones: the pointer sat on
  // one with nothing listening, and the close scheduled on the way out of
  // the module row went through unopposed.
  document.querySelectorAll('.menu-item-container:not(.has-flyout)').forEach(item => {
    if (item.dataset.flyoutBound) return;
    item.dataset.flyoutBound = '1';
    item.addEventListener('pointerenter', (e) => {
      if (!isHoverPointer(e)) return; // 377.4
      cancelFlyoutOpen();
      cancelFlyoutHide();
      const delay = pointerAimingAtOpenFlyout(null) ? FLYOUT_AIM_GRACE_MS : FLYOUT_SWITCH_DELAY_MS;
      flyoutHideTimer = setTimeout(() => { flyoutHideTimer = null; closeSubmenus(); }, delay);
    });
  });

  document.querySelectorAll('.has-flyout').forEach(container => {
    if (container.dataset.flyoutBound) return;
    const trigger = container.querySelector('.menu-item-group');
    const flyout = container.querySelector('.menu-flyout');
    if (!trigger || !flyout) return;
    container.dataset.flyoutBound = '1';
    bindSubFlyoutRows(flyout);
    const show = () => { cancelFlyoutOpen(); openFlyout(container); };

    // When the pointer arrived on this row. The dwell is measured from here
    // rather than restarted per move, so the required wait only ever counts
    // down - a re-evaluated aim test can shorten it but never extend it.
    let hoverStart = 0;

    // Hover-open. Instant when nothing is open yet; when another module's
    // menu is already showing, this row has to be dwelt on briefly before it
    // takes over, so a pointer merely travelling across it on the way to that
    // other menu doesn't yank it away mid-reach.
    const showOnHover = () => {
      if (pagePickerOpen()) return; // 326.1
      cancelFlyoutHide();
      if (container.classList.contains('flyout-open')) return;
      if (!document.querySelector('.has-flyout.flyout-open')) { cancelFlyoutOpen(); show(); return; }
      if (!hoverStart) hoverStart = performance.now();
      const needed = pointerAimingAtOpenFlyout(container) ? FLYOUT_AIM_GRACE_MS : FLYOUT_SWITCH_DELAY_MS;
      const remaining = Math.max(0, needed - (performance.now() - hoverStart));
      if (remaining === 0) { cancelFlyoutOpen(); show(); return; }
      cancelFlyoutOpen();
      flyoutOpenTarget = container;
      flyoutOpenTimer = setTimeout(() => {
        flyoutOpenTimer = null;
        flyoutOpenTarget = null;
        show();
      }, remaining);
    };

    const onPointerEnter = (e) => { if (!isHoverPointer(e)) return; hoverStart = performance.now(); showOnHover(); };

    // Open as soon as the pointer reaches the module row or its arrow, and
    // keep it open for as long as the pointer is anywhere in the container's
    // subtree - the row, the bridge, or the flyout itself. Because the flyout
    // and bridge are DOM children of the container (even though both are
    // position:fixed), moving between them never leaves the container, so
    // mouseleave only fires when the pointer has genuinely gone elsewhere.
    // Pointer events cover both the persistent sidebar and the dynamically
    // rendered Schema Designer module list; focus keeps it keyboard-usable.
    container.addEventListener('pointerenter', onPointerEnter);
    trigger.addEventListener('pointerenter', onPointerEnter);
    // pointermove, not just pointerenter: while the pointer is resting on a
    // module row, no enter event will ever fire again, so anything that shut
    // the menu meanwhile (navigating from it, a click elsewhere, Escape) left
    // it shut even though the cursor was still sitting right there. Any
    // movement at all over the row brings it straight back.
    //
    // It also re-runs the aim test on a pending open, which is what stops the
    // aim grace from outliving the reach it was granted for: sweep towards the
    // open panel and this row waits, stop sweeping and it opens on the next
    // move. Previously a pending timer made this handler a no-op, so whichever
    // delay was picked on entry ran to term no matter what the pointer did.
    container.addEventListener('pointermove', (e) => { if (isHoverPointer(e)) showOnHover(); });
    // pointerleave, NOT mouseleave: pointer events fire ahead of their
    // compatibility mouse events, so a mouseleave here landed *after* the
    // next row's pointerenter had already cancelled the pending close - it
    // then scheduled a fresh close that nothing cancelled, and the menu shut
    // 260ms later while the pointer was still on its way to it. Same family
    // on both sides keeps the order leave-then-enter.
    container.addEventListener('pointerleave', (e) => {
      if (!isHoverPointer(e)) return; // 377.4
      hoverStart = 0;
      cancelFlyoutOpen(container);
      scheduleFlyoutHide();
    });
    container.addEventListener('focusin', show);
    container.addEventListener('focusout', (e) => {
      if (!container.contains(e.relatedTarget)) scheduleFlyoutHide();
    });

    // Clicking the module row only ever OPENS - it is a fallback for touch
    // and for anyone who clicks out of habit, never a toggle. A toggle here
    // meant a row you had already hovered open closed on the click, so the
    // menu appeared to need clicking two or three times to stick. Closing is
    // moving away, clicking outside the nav, or Escape.
    trigger.addEventListener('click', (e) => {
      e.preventDefault();
      show();
    });
  });

  if (moduleFlyoutDocListenersBound) return;
  moduleFlyoutDocListenersBound = true;
  document.addEventListener('click', (e) => {
    if (!e.target.closest('.has-flyout')) closeSubmenus();
  });
  // 326.1: close on the press too. A drop-down list opens on pointerdown and
  // takes the click, so a menu the pointer had just crossed stayed open beside
  // it. Capture, so a screen that stops the event still closes the menu.
  document.addEventListener('pointerdown', (e) => {
    if (!e.target.closest?.('.has-flyout')) closeSubmenus();
  }, true);
  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') closeSubmenus();
  });
  window.addEventListener('resize', () => closeSubmenus());
  const sidebarMenu = document.querySelector('.sidebar-menu');
  // Scrolling the sidebar moves the trigger the flyout is anchored to, so
  // reposition the open one instead of closing it - closing mid-scroll was
  // another way the menu disappeared while the user was still using it.
  if (sidebarMenu) {
    sidebarMenu.addEventListener('scroll', () => {
      const open = document.querySelector('.has-flyout.flyout-open');
      if (open) openFlyout(open);
    });
  }
}

// Global search (top bar): the Ctrl+K box lives in shortcuts.js (Stage 139),
// loaded once signed in - screens, codes, report numbers, documents.

// Maps a static view name to the sidebar menu item that represents it, for
// restoring the correct highlighted item after a refresh. doctype-table is
// handled separately below since it points at a submenu item, not a top-level one.
const STATIC_VIEW_MENU_IDS = {
  home: 'menu-home',
  pos: 'menu-pos',
  finance: 'menu-finance',
	oms: 'menu-oms',
  'rf-traceability': 'menu-rf-traceability',
  returns: 'menu-returns',
  loyalty: 'menu-loyalty',
  'service-desk': 'menu-service-desk',
  approvals: 'menu-approvals',
  reports: 'menu-reports',
  help: 'menu-knowledge-center',
  rfq: 'menu-rfq',
  stickers: 'menu-stickers',
  'appointment-calendar': 'menu-appointments',
  'yard-board': 'menu-yard-board',
  'place-hold': 'menu-place-hold',
  'rf-receiving': 'menu-rf-receiving',
  sortation: 'menu-sortation',
  'loading-dock': 'menu-loading',
  hr: 'menu-hr',
  assets: 'menu-assets',
  expenses: 'menu-expenses',
  manufacturing: 'menu-manufacturing',
  pim: 'menu-pim',
  'doctype-builder': 'menu-doctype-builder',
  vendors: 'menu-vendors',
  stores: 'menu-stores',
  'purchase-orders': 'menu-purchase-orders',
  grn: 'menu-grn',
  'purchase-returns': 'menu-purchase-returns',
  inventory: 'menu-inventory',
  transfers: 'menu-transfers',
  'stock-moves': 'menu-stock-moves',
  'stock-locations': 'menu-stock-locations',
  'location-movement': 'menu-location-movement',
  putaway: 'menu-putaway',
  'warehouse-cockpit': 'menu-warehouse-cockpit',
  'bin-conditions': 'menu-bin-conditions',
  'bin-tools': 'menu-bin-tools',
  'cycle-count': 'menu-cycle-count',
  asn: 'menu-asn',
  lpn: 'menu-lpn',
  'bin-replenishment': 'menu-bin-replenishment',
  'wave-picking': 'menu-wave-picking',
  'mobile-picking': 'menu-mobile-picking',
  users: 'menu-users',
  roles: 'menu-roles',
  'prefix-configs': 'menu-prefix-configs',
  'approval-rules': 'menu-approval-rules',
  'dynamic-labels': 'menu-dynamic-labels',
  'extension-hooks': 'menu-extension-hooks',
  'extension-hook-log': 'menu-extension-hooks',
  'api-access': 'menu-api-access',
  addons: 'menu-addons',
  subscription: 'menu-subscription',
  'audit-logs': 'menu-audit-logs',
  'privacy-approvals': 'menu-privacy-approvals',
  'system-status': 'menu-system-status',
  'configuration': 'menu-configuration',
  'tenant-entitlements': 'menu-tenant-entitlements',
  'tenant-usage': 'menu-tenant-usage',
  'platform-console': 'menu-platform-console',
  'control-panel': 'menu-control-panel',
  'vendor-invoices': 'menu-vendor-invoices',
  'payment-proposals': 'menu-payment-proposals',
  'bank-reconciliation': 'menu-bank-reconciliation',
  'bank-files': 'menu-bank-reconciliation',
  'finance-notes': 'menu-finance-notes',
  'sales-invoices': 'menu-sales-invoices',
  'journal-vouchers': 'menu-journal-vouchers'
};

// Only called once, from restoreLastView() below, when the app first loads
// (or after a browser refresh) and needs to re-highlight whatever the user
// was last on. Deliberately NOT called from ordinary sidebar clicks - the
// user just clicked that item themselves and can already see it, so forcing
// a scroll there would just be unwanted extra motion on every click.
// {block: 'center'} rather than 'nearest' so a below-the-fold item lands
// comfortably mid-list instead of snapped flush against the bottom edge.
function scrollActiveMenuIntoView() {
  const active = document.querySelector('.sidebar-menu .menu-item.active, .sidebar-menu .submenu-item.active');
  if (active) active.scrollIntoView({ block: 'nearest' }); // 152.3: the menu moves only to show it
}
// 162.5 (ask 192): on a cold load the scroll waited for nothing yet forced a
// layout of the whole page before the screen's first paint. It now runs just
// after the next paint (the timeout queued inside the frame callback).
function scrollActiveMenuIntoViewAfterPaint() {
  requestAnimationFrame(() => setTimeout(scrollActiveMenuIntoView, 0));
}

function restoreActiveMenuState(view, doctype) {
  closeSubmenus();
  if (view === 'doctype-table' && doctype) {
    const submenu = document.getElementById('submenu-master');
    fillSetupRowFor(doctype); // 162.5: only the row that holds this list
    const item = submenu ? submenu.querySelector(`.submenu-item[data-view="${doctype}"]`) : null;
    if (item) {
      document.querySelectorAll('.menu-item').forEach(i => i.classList.remove('active'));
      document.querySelectorAll('.submenu-item').forEach(i => i.classList.remove('active'));
      document.getElementById('menu-master-definition').classList.add('active');
      item.classList.add('active');
      // Flyout itself stays closed on restore (it's a hover overlay now,
      // not an inline-expand section) - only the highlight is restored.
      scrollActiveMenuIntoViewAfterPaint();
      syncDocumentTitle(); // a deep link renders before it highlights (162.5)
      return;
    }
  }
  // Also runs (and correctly clears any stale highlight) for a view with no
  // sidebar entry of its own, e.g. the Profile screen - setActiveMenu(undefined)
  // still clears every .active class even though it won't find an element to add one to.
  // Stage 88.1: an entry declared for this exact view (or list) wins.
  // Stage 151: a bare "hr" link names no tab; the screen sets the one it opened.
  if (!doctype && !view.includes(':') && view === currentView && currentViewTab) view = `${view}:${currentViewTab}`;
  const own = document.querySelector(doctype ? `.sidebar-menu [data-doctype="${doctype}"]` : `.sidebar-menu [data-go="${view}"]`);
  setActiveMenu(own ? own.id : doctype && view === 'doctype-table' ? listMenuEntryId(doctype) : STATIC_VIEW_MENU_IDS[view.split(':')[0]]);
  scrollActiveMenuIntoViewAfterPaint();
  syncDocumentTitle();
}

// 246.1: a report cell or document link opens #/setup/<Type>?q=<id>, a list most types have no entry of their own
// for. Light the entry whose menu rule names that type alone (one in the type's own module first), else the module.
const MODULE_MENU_GROUP = { POS: 'module-pos', Sales: 'module-pos', Finance: 'module-finance', OMS: 'module-fulfillment', CRM: 'module-crm',
  Service: 'module-crm', Reports: 'module-reports', Procurement: 'module-procurement', Inbound: 'module-procurement', Inventory: 'module-inventory',
  HR: 'module-hr', Manufacturing: 'module-manufacturing', Quality: 'module-manufacturing', PIM: 'module-pim', Core: 'module-admin' };
function listMenuEntryId(doctype) {
  const meta = state.activeDoctypes.find(d => d.name === doctype);
  const group = meta && MODULE_MENU_GROUP[meta.module];
  const named = Object.keys(MENU_PERMISSION_MAP).filter(id => {
    const types = MENU_PERMISSION_MAP[id].doctypes;
    return types && types.length === 1 && types[0] === doctype && document.getElementById(id);
  });
  const inModule = id => {
    const row = document.getElementById(id).closest('.has-flyout');
    const trigger = row && row.querySelector('.menu-item-group');
    return trigger && trigger.id === group;
  };
  return named.find(inModule) || named[0] || group;
}

// Restores whatever view/doctype/search/page the user was last on instead of
// always bouncing back to DEFAULT_VIEW after a refresh. Falls back to
// DEFAULT_VIEW if the saved doctype no longer exists (e.g. it was deleted
// elsewhere), or if the saved view itself no longer exists - which every
// browser that was last on the retired Dashboard has in localStorage, and
// which would otherwise restore to a permanently blank screen.
async function restoreLastView() {
  // Stage 39.4: /help and /help/<slug> are real URLs. A tab opened on one must
  // land on that article, ahead of any deep link or saved view - the whole
  // point of giving articles their own URL is that the link works cold.
  // A hash naming another screen means the tab moved on from the article
  // (saveNavState writes where it is now), so that screen wins.
  const helpPathLink = parseDeepLink();
  if ((location.pathname === '/help' || location.pathname.startsWith('/help/')) &&
      (!helpPathLink || (helpPathLink.kind === 'view' && helpPathLink.view === 'help'))) {
    currentHelpSlug = decodeURIComponent(location.pathname.slice('/help/'.length) || '');
    // 210.1: /help/<slug>#<section> opens the article at that section.
    const helpHash = location.hash.slice(1);
    currentHelpAnchor = helpHash && !helpHash.startsWith('/') ? decodeURIComponent(helpHash) : '';
    await renderView('help');
    return;
  }

  // Stage 41: a deep link beats the saved view. This is what makes the
  // hints' "open in a new tab" affordance real - the new tab arrives carrying
  // #/setup/Vendor and must land on Vendors, not on whatever screen the
  // original tab happened to leave in localStorage. A link that can't be
  // resolved (unknown record type, or one this role can't read) falls through
  // to the normal restore rather than showing an empty screen.
  const saved = loadNavState();
  const nav = state.modules.nav; // 47.14.5
  const land = nav ? await loadViewModule('./shell-nav.js').then(m => m.applyShellNav(nav, MENU_MODULE_MAP, !saved || location.hash === '#/')).catch(() => '') : '';
  const link = parseDeepLink();
  if (link && await navigateToDeepLink(link)) return;

  let view = land || (localStorage.getItem('erp_role') === 'Supplier' ? 'supplier-portal' : DEFAULT_VIEW);
  let doctype = '';
  let searchQuery = '';
  let page = 1;

  if (!land && saved && saved.view) {
    if (saved.view === 'doctype-table') {
      if (state.activeDoctypes.some(d => d.name === saved.doctype)) {
        view = 'doctype-table';
        doctype = saved.doctype;
        searchQuery = saved.searchQuery || '';
        page = saved.page || 1;
      }
    } else if (saved.view !== 'dashboard') {
      view = saved.view;
    }
  }

  currentDoctype = doctype;
  currentSearchQuery = searchQuery;
  currentTablePage = page;
  restoreActiveMenuState(view, doctype);
  await renderView(view);
}

// Router
// renderView (32.2) wraps renderViewContent with the feedback: it clears the old
// screen and shows a loading placeholder first, so a click is seen to register.
// Stage 45: navigation is not serialised (menu clicks, deep links and
// restoreLastView all call it), so viewRenderToken lets a stale call clean up
// its own placeholder but never touch #view-root once a newer call has started.
let viewRenderToken = 0;
let shellSteady = null; // 513.1: shell-steady.js, loaded at sign-in; each draw asks it for a refresh's kept screen

// Stage 120: tab title = the highlighted screen (not its module) | Wholeops.
function syncDocumentTitle() {
  const active = document.querySelector('#app-sidebar .submenu-item.active, #app-sidebar .menu-item.active:not(.menu-item-group)') ||
    document.querySelector('#app-sidebar .menu-item-group.active');
  let label = active ? (active.querySelector('span') || active).textContent.replace(/\s+/g, ' ').trim() : '';
  // 284.3: a module's Home entry names its module in the tab ("CRM home").
  const group = label === 'Home' && active.closest('.menu-flyout')?.previousElementSibling;
  if (group) label = `${(group.querySelector('span') || group).textContent.trim()} home`;
  document.title = label ? `${label} | Wholeops` : 'Wholeops';
}

// 488.4: a screen's first fill (New PO's preview) that a redraw in place
// waits for too, under 488.2's cap.
const viewSwapWaits = [];
window.holdViewSwap = p => { viewSwapWaits.push(p); };

// keep (Stage 150: a store switch, Refresh): the screen stays, unclickable,
// until the new one swaps in at the same scroll - no blank, no Loading.
async function renderView(view, keep) {
  const myToken = ++viewRenderToken;
  viewSwapWaits.length = 0;
  keep = keep || bootSnap; bootSnap = false;
  beginViewReads(view);
  // Stage 47.6.2: the RF shell hides the sidebar and the top bar while a task
  // is open, so leaving it has to put them back. Set here - the one place every
  // view change passes through - and with the Loading frame, so the screen
  // moves once, on the click, not again when it fills in (200.2).
  document.body.classList.toggle('rf-shell', view.split(':')[0] === 'rf-traceability');
  const root = document.getElementById('view-root');
  const top = root.scrollTop;
  if (!keep && shownHash) window.backMemoSave?.(shownHash, root); // 370.6
  if (keep) root.setAttribute('aria-busy', 'true');
  else { root.innerHTML = ''; root.scrollTop = 0; }

  // 488.3: the quiet outline of a screen (title, toolbar, a list), not
  // "Loading..." on a blank page; the word stays for screen readers.
  const placeholder = document.createElement('div');
  placeholder.className = 'view-loading';
  placeholder.setAttribute('role', 'status');
  placeholder.innerHTML = '<div class="view-loading-outline" aria-hidden="true"><span></span><span></span><div><span></span><span></span><span></span><span></span><span></span><span></span></div></div><span class="view-loading-text">Loading&hellip;</span>';
  if (!keep) root.appendChild(placeholder);

  // Built off #view-root, so a stale call throws away nodes never shown -
  // but attached to the document, off-screen (display:none skips layout and
  // broke sticky headers): a renderer's getElementById for elements it just
  // made finds nothing in a detached node (Stage 42.2.7: Putaway, Bin
  // Conditions and Wave Picking all broke that way). First in the body, so
  // with keep it finds them, not the old screen's twins.
  const scratch = document.createElement('div');
  scratch.style.cssText = 'position:absolute; left:-99999px; top:0; width:1px; overflow:hidden;';
  document.body.prepend(scratch);
  try {
    await renderViewContent(view, scratch);
    // 513.1: after a refresh, what this screen held goes back in before it
    // shows - its boxes, its ticks, its search run again (shell-steady.js).
    const keptBy = Date.now() + 2500;
    const kept = myToken === viewRenderToken && shellSteady
      ? shellSteady.then(m => m && m.keepApply(location.hash, () => (scratch.isConnected ? scratch : root), () => myToken === viewRenderToken))
      : null;
    // 488.2: a redraw in place (F5's copy, Refresh, a store switch) swaps in
    // with its names and its title's star, so a code never flashes where a
    // name was; capped, and what is still out arrives on the screen as before.
    if (keep && myToken === viewRenderToken) {
      const favs = loadViewModule('./shortcuts.js').then(m => m.shortcutFavsReady);
      await Promise.race([Promise.all([sweepLinkNames(scratch), favs, ...viewSwapWaits.splice(0)]).catch(() => {}), new Promise(r => setTimeout(r, 1000))]);
    }
    if (kept) await Promise.race([kept, new Promise(r => setTimeout(r, Math.max(0, keptBy - Date.now())))]);
  } finally {
    // finally, not after the await: a renderer that throws must not leave a
    // permanent "Loading..." on screen, which would be a worse lie than the
    // blank panel this replaces.
    placeholder.remove();
    if (myToken === viewRenderToken) endViewReads();
    if (myToken !== viewRenderToken) { scratch.remove(); return; }
    // 152.4: no entrance; shell-steady.js keeps scrolls, focus; marks changes.
    const memo = keep && window.steadyMemo?.(root);
    if (keep) root.replaceChildren();
    root.removeAttribute('aria-busy');
    root.removeAttribute('data-boot-snap'); // 488.1
    root.classList.toggle('view-steady', !!keep);
    // Moving a node blurs it: a box the renderer focused (OMS Ship's Courier
    // box, 57.26(h)) gets its focus back once it is on screen.
    const focusedInView = scratch.contains(document.activeElement) ? document.activeElement : null;
    while (scratch.firstChild) root.appendChild(scratch.firstChild);
    scratch.remove();
    if (focusedInView?.isConnected) focusedInView.focus({ preventScroll: true });
    if (keep) { root.scrollTop = top; window.steadyApply?.(memo, root); }
    else if (Date.now() - backNavAt < 3000) window.backMemoApply?.(location.hash, root); // 370.6
    backNavAt = 0;
    shownHash = location.hash;
    syncDocumentTitle();
    // Chromium can cache a stale containing-block rect for sticky content (a
    // frozen table header) inserted into a scroll container in the reflow that
    // gives it its overflow - it then scrolls away. One forced layout read
    // after paint fixes it, for every view's tables at once.
    requestAnimationFrame(() => { void root.offsetHeight; });
    // 234.1: idle time, not a timer that ran before the next input or frame.
    if (window.requestIdleCallback) requestIdleCallback(() => translateDOM(root), { timeout: 500 });
    else setTimeout(() => translateDOM(root), 50);
    // Stage 40.2: placeholders and hints for every recognised input, here once.
    decorateFieldFormats(root);
    // Stage 41: in finally, so a screen that failed still names missing setup.
    renderSetupBanner(view);
    // Ask 207: a waiting heal's strip, and its panel on a covered list.
    window.dataHealer?.mount(view, view === 'doctype-table' ? currentDoctype : '');
    applyPhoneRulesIn(root);
    // Stage 57.1: names instead of stored codes in every table, this view and
    // whatever it renders later (installed once, then self-sustaining).
    startLinkNameSweep();
    // Stage 57.6: the shared date picker, same once-installed pattern.
    startDatePickerEnhancer();
    installNumberStepGuards();
  }
}

async function renderViewContent(view, root) {
  // Stage 88.1: "view:tab" opens one tab of a tabbed screen as its own page; the screen reads currentViewTab.
  // Stage 88.2: retired screens open their OMS step.
  view = ({ fulfillment: 'oms:pick', marketplace: 'oms:ship' })[view] || view;
  [view, currentViewTab = ''] = view.split(':');
  if (viewQuery.route !== (currentViewTab ? `${view}:${currentViewTab}` : view)) viewQuery = { route: '', query: '', push: false }; // 431.2
  // Drop a pending quick-create return once navigation leaves its two screens
  // (see quickCreateReturn's declaration).
  if (quickCreateReturn) {
    const stillRelevant = view === quickCreateReturn.view ||
      (view === 'doctype-table' && currentDoctype === quickCreateReturn.forDoctype);
    if (!stillRelevant) quickCreateReturn = null;
  }

  // BLD-021: direct links and restored navigation obey the same registry as
  // sidebar visibility. The server independently enforces the entitlement.
  const entry = Object.values(MENU_MODULE_MAP).find(item => item.views.includes(view));
  if (!state.modules.loaded) await fetchAndApplyModules();
  const moduleKey = view === 'doctype-table'
    ? (state.activeDoctypes.find(item => item.name === currentDoctype) || {}).module_key
    : entry && entry.module;
  if (!moduleKey || !isMenuModuleVisible(moduleKey)) {
    currentView = view;
    document.body.classList.remove('rf-shell');
    root.innerHTML = '<div class="table-panel state-denied" role="status"><h2>Unavailable</h2><p>This page is not available for your current modules. Contact your administrator if you need access.</p></div>';
    return;
  }
  currentView = view;
  saveNavState();
  // 297.1: a newer build is out and this move carries nothing but the address.
  if (Date.now() - navUpdateArmedAt < 3000 && reloadForUpdate('nav')) return;
  navUpdateArmedAt = 0;

  if (view === 'home') {
    await renderHomeView(root);
  } else if (LAZY_VIEW_MODULES[view]) {
    await renderLazyView(view, root, LAZY_VIEW_MODULES[view]);
  } else {
    renderMockModuleView(root, view);
  }
}

// Translate labels in DOM dynamically
// 234.1: the whole page once per set of labels (the sidebar and header do not
// change between screens), then only the screen just drawn.
let labelsWalkedSrc = null;
function translateDOM(root) {
  if (!Object.keys(state.labels).length) return; // BLD-045: nothing to swap, skip the page walk
  if (labelsWalkedSrc !== state.labels || !root) { labelsWalkedSrc = state.labels; root = document; }
  const elements = root.querySelectorAll('.page-title, .page-subtitle, .card-title, .card-desc, th, td, label, span, h1, h2, h3, a');
  elements.forEach(el => {
    if (el.children.length === 0 && el.textContent.trim() !== '') {
      const orig = el.textContent.trim();
      const trans = getTranslatedLabel(orig);
      if (trans !== orig) {
        el.textContent = trans;
      }
    }
  });
}

// BLD-037: humanizes a raw PascalCase/camelCase identifier ("PurchaseOrder",
// "POSCart") into spaced words ("Purchase Order", "POS Cart"). No migration
// ever seeds a tenant's custom_labels, so any doctype nobody has explicitly
// relabeled - the common case - used to reach the caller as the bare
// internal name, wherever getTranslatedLabel is called (page titles, the
// Setup sidebar, dialog headings, ~30 call sites). Idempotent: an
// already-spaced string or a standalone all-caps acronym ("Sales Invoice",
// "GRN") has no lower-to-upper or upper-run-to-upper+lower transition to
// anchor on, so it passes through unchanged.
function humanizeIdentifier(text) {
  return text
    // an acronym run right before a capitalized word: "GSTReturn" -> "GST Return".
    .replace(/([A-Z]+)([A-Z][a-z])/g, '$1 $2')
    // a lowercase letter or digit directly followed by an uppercase: "PurchaseOrder" -> "Purchase Order"
    .replace(/([a-z0-9])([A-Z])/g, '$1 $2')
    // a letter directly followed by a digit: "Item2" -> "Item 2"
    .replace(/([A-Za-z])([0-9])/g, '$1 $2');
}

// 162.5 (ask 193): lower-cased once per labels object (state.labels is only ever replaced, never edited in
// place). translateDOM asks this for every leaf on the page after each view switch; lower-casing every label
// for every leaf was O(leaves x labels). The first label with a given lower-cased name still wins.
let labelLookupSrc = null, labelLookup = null;
function getTranslatedLabel(text) {
  if (!text) return '';
  if (labelLookupSrc !== state.labels) {
    labelLookupSrc = state.labels;
    labelLookup = new Map();
    for (const [orig, custom] of Object.entries(state.labels)) { const k = orig.toLowerCase(); if (!labelLookup.has(k)) labelLookup.set(k, custom); }
  }
  const hit = labelLookup.get(text.toLowerCase());
  return hit !== undefined ? hit : text;
}

// getDoctypeLabel is getTranslatedLabel plus the identifier humanizer above,
// for the specific call sites that render a DOCTYPE NAME as a heading -
// never for translateDOM()'s blind whole-page sweep (above), which calls
// getTranslatedLabel directly on arbitrary leaf text (banners, table cells,
// numbers...) and depends on its untouched-when-no-match behavior to stay a
// safe no-op - humanizing there mangled real strings like "3PL" -> "3 PL"
// and "/api/v1/" -> "/api/v 1/" (found live, reverted before shipping).
// Already-humanized text never matches translateDOM's later re-scan (its
// raw doctype-name keys have no space), so the two passes cannot conflict.
// 403.9: a record type shown under another name; what is stored keeps its name.
const DOCTYPE_SHOWN_AS = { Voucher: 'Coupon', CouponOnPurchase: 'Coupon on purchase' };
function getDoctypeLabel(name) {
  const custom = getTranslatedLabel(name);
  if (custom === name && DOCTYPE_SHOWN_AS[name]) return DOCTYPE_SHOWN_AS[name];
  return humanizeIdentifier(custom);
}

// BLD-035: a shared translation from a document's real stored `status` value
// (the vocabulary engines/approval.go and the vendor-invoice/POS finalize
// paths actually use - Draft/Pending Approval/Approved/Rejected/Paid/
// Cancelled) into the sentence a save/submit/decide action should show. This
// is the fix for MC-042/MC-089 ("a 200 response alone never renders 'Paid'"):
// every generic save used to close its dialog and re-render with no message
// at all, regardless of whether the document was a plain Draft or had just
// been quietly reset to Pending Approval. Every caller passes the doctype's
// own label so the same status reads naturally for different record kinds.
function describeDocumentStatusOutcome(doctypeLabel, status) {
  switch (status) {
    case 'Draft':
      return `${doctypeLabel} saved as Draft.`;
    case 'Pending Approval':
      return `${doctypeLabel} saved - now pending approval.`;
    case 'Approved':
      return `${doctypeLabel} approved.`;
    case 'Rejected':
      return `${doctypeLabel} rejected.`;
    case 'Paid':
      return `${doctypeLabel} paid.`;
    case 'Cancelled':
      return `${doctypeLabel} cancelled.`;
    default:
      return `${doctypeLabel} saved.`;
  }
}

// My Profile and its two-factor recovery panel: view-profile.js (LAZY_VIEW_MODULES, 164.4).

// Users: view-users.js (Stage 85.A2, with its Stores section).

// Built-in roles with full access (the Roles screen itself is view-roles.js).
function isAdminRoleName(name) {
  return ['superadmin', 'hr/admin', 'hradmin', 'admin'].includes(String(name || '').toLowerCase().replace(/\s+/g, ''));
}

// Home (BLD-033): the task screens this session can reach, gated by the
// same menuId as the sidebar (never by role name). 180.1: Home is for
// dashboards, not shortcuts - this list no longer draws tiles; it only
// decides the empty state and which masters "Get started" names.
const HOME_QUICK_ACTIONS = [
  { id: 'pos', label: 'Point of Sale', desc: 'Ring up sales, take payment, handle receipted returns.', view: 'pos', menuId: 'menu-pos' },
  { id: 'warehouse-cockpit', label: 'WMS home', desc: 'Open tasks, exceptions, waves and inbound for one location.', view: 'warehouse-cockpit', menuId: 'menu-warehouse-cockpit' },
  { id: 'purchase-orders', label: 'Purchase Orders', desc: 'Raise and track orders to vendors.', view: 'doctype-table', doctype: 'PurchaseOrder', menuId: 'menu-purchase-orders' },
  { id: 'purchase-requisitions', label: 'Purchase Requisitions', desc: 'Requests waiting to become a purchase order.', view: 'doctype-table', doctype: 'PurchaseRequisition', menuId: 'menu-purchase-requisitions' },
  { id: 'grn', label: 'Goods Receipt (GRN)', desc: 'Receive against open purchase orders.', view: 'doctype-table', doctype: 'GRN', menuId: 'menu-grn' },
  { id: 'vendor-invoices', label: 'Vendor Invoices', desc: 'Match and process what the company owes.', view: 'doctype-table', doctype: 'VendorInvoice', menuId: 'menu-vendor-invoices' },
  { id: 'payment-proposals', label: 'Payment Proposals', desc: 'Review and release vendor payments.', view: 'doctype-table', doctype: 'PaymentProposal', menuId: 'menu-payment-proposals' },
  { id: 'finance', label: 'Finance home', desc: 'Journals, period close, tax and the statements that come out of them.', view: 'finance', menuId: 'menu-finance' },
  { id: 'approvals', label: 'Approvals', desc: 'Documents waiting on your sign-off.', view: 'approvals', menuId: 'menu-approvals' },
  { id: 'sales-invoices', label: 'Sales Invoices', desc: 'What customers owe the company.', view: 'sales-invoices', menuId: 'menu-sales-invoices' },
  { id: 'journal-vouchers', label: 'Journal Vouchers', desc: 'Manual entries: accruals, corrections, opening balances.', view: 'journal-vouchers', menuId: 'menu-journal-vouchers' },
  { id: 'oms', label: 'Orders', desc: 'Track orders across every channel.', view: 'oms', menuId: 'menu-oms' },
  { id: 'pending', label: 'Pending Orders', desc: 'Accept or reject new channel orders.', view: 'oms:pending', menuId: 'menu-oms' },
  { id: 'returns', label: 'Returns', desc: 'Process customer returns and exceptions.', view: 'returns', menuId: 'menu-returns' },
  { id: 'hr', label: 'HR & People', desc: 'Leave and attendance.', view: 'hr', menuId: 'menu-hr' }
];

// isHomeActionVisible reuses the exact predicates the sidebar itself is
// gated by (isMenuRuleVisible/canReadDoctype/isMenuModuleVisible) - no
// second definition of "can this session actually get there" to drift from
// the real one.
function isHomeActionVisible(action) {
  const permRule = MENU_PERMISSION_MAP[action.menuId];
  if (permRule && !isMenuRuleVisible(permRule)) return false;
  if (action.doctype && !canReadDoctype(action.doctype)) return false;
  const moduleEntry = MENU_MODULE_MAP[action.menuId];
  if (moduleEntry && !isMenuModuleVisible(moduleEntry.module)) return false;
  return true;
}

function navigateHomeAction(action) {
  setActiveMenu(action.menuId);
  closeSubmenus();
  if (action.view === 'doctype-table') {
    currentDoctype = action.doctype;
    currentSearchQuery = '';
    currentTablePage = 1;
  }
  renderView(action.view);
}

// 244.1 / 340.2: Home's last waiting approvals, valid only for the same token and write sequence.
let homePendingLast = null;

async function renderHomeView(container) {
  const visible = HOME_QUICK_ACTIONS.filter(isHomeActionVisible);

  const header = document.createElement('div');
  header.className = 'page-header';
  header.innerHTML = `
    <div class="page-title-section">
      <h1 class="page-title">Home</h1>
    </div>
  `;
  container.appendChild(header);
  // 91.3 / 100.3.2: an admin's "finish setting up" card, the role's home dashboard.
  const guide = container.appendChild(document.createElement('div'));
  loadViewModule('/view-dashboards.js').then(m => m.mountHomeExtras(guide)).catch(() => {});

  if (visible.length === 0) {
    const empty = document.createElement('div');
    empty.className = 'table-panel';
    empty.style.padding = '24px';
    empty.innerHTML = `<p>No screens are set up for your role yet. Contact your administrator for access.</p>`;
    container.appendChild(empty);
    return;
  }

  // Today's work: approvals waiting on this session. ListPendingApprovals is
  // already scoped server-side to the caller's own role/location (see
  // renderApprovalsView's comment) - a safe, cheap call for anyone, since
  // Approvals (menu-approvals) is open to every role already.
  const statsRow = document.createElement('div');
  // BLD-037: plain .dashboard-stats-row (shared with Finance/exec-dashboard/
  // System Status/Tenant Usage, which all reliably render 3-4+ cards that
  // fill the row) stretches a LONE card to the full row width via its
  // auto-fit/1fr grid - Home only ever renders this one approvals-count
  // card, so it read as a half-empty panel. home-stats-row caps card width
  // here only, same scoped-override precedent as .oms-tile above.
  statsRow.className = 'dashboard-stats-row home-stats-row';
  container.appendChild(statsRow);
  if (isHomeActionVisible({ menuId: 'menu-approvals' })) {
    // 340.2: the card (Waiting · Due soon · Overdue) and the waiting rows with
    // Approve / Reject / Approve all are drawn by view-home-approvals.js,
    // loaded alongside the list.
    const homeApprovals = loadViewModule('/view-home-approvals.js');
    const draw = items => homeApprovals.then(m => m.mountHomeApprovals(statsRow, items));
    const fetchItems = async () => {
      const seq = apiWriteSeq;
      const tok = localStorage.getItem('erp_token');
      const res = await apiFetch('/api/v1/approval/pending');
      if (!res || !res.ok) return null;
      const items = (await res.json()) || [];
      if (seq === apiWriteSeq) homePendingLast = { items, seq, tok };
      return items;
    };
    // 244.1: a revisit draws the last rows at once and refreshes them behind,
    // so the phone switch to Home no longer waits on a round trip (234.1's pattern).
    const last = homePendingLast && homePendingLast.seq === apiWriteSeq
      && homePendingLast.tok === localStorage.getItem('erp_token') ? homePendingLast : null;
    if (last) {
      draw(last.items).catch(() => {});
      fetchItems().then(items => { if (items && statsRow.isConnected) return draw(items); }).catch(() => {});
    } else {
      try {
        const items = await fetchItems();
        if (items) await draw(items);
      } catch (e) {
        // Best-effort, same as every other dashboard tile - a failed count
        // must never block the rest of Home from rendering.
      }
    }
  }

  // 205.20: API access that needs attention (expiring, rotating, failing). Only
  // for who may open API access; the tile appears only when something is open.
  if (state.permissions.isAdmin || state.permissions.capabilities.has('api.share')) {
    loadViewModule('/view-api-access.js')
      .then(m => m.mountApiAccessAttention(statsRow)).catch(() => {});
  }

  // 370.6: the rest of My work (orders, catalog, CRM, exceptions) under the
  // approvals, each row with why it is yours, how long it has waited and the
  // next step. Same module instance as the My work screen (?v=1).
  if (isHomeActionVisible({ menuId: 'menu-approvals' })) {
    const work = container.appendChild(document.createElement('div'));
    loadViewModule('/view-inbox.js?v=1').then(m => m.mountHomeWork(work)).catch(() => {});
  }

  // Scope-led setup: only the masters behind what THIS session can actually
  // reach - not a blanket "set up everything" nag. Reuses the exact same
  // setupHintHTML/isDoctypeSetUp Stage 41 already built for per-field hints.
  const missingMasters = [];
  visible.forEach(action => {
    if (!action.doctype) return;
    if (!state.setupStatus.byDoctype[action.doctype]) return; // not a Master, no hint to give
    if (!isDoctypeSetUp(action.doctype) && !missingMasters.includes(action.doctype)) {
      missingMasters.push(action.doctype);
    }
  });
  if (missingMasters.length > 0) {
    const setupPanel = document.createElement('div');
    setupPanel.className = 'table-panel setup-banner';
    setupPanel.style.marginBottom = '24px';
    setupPanel.innerHTML = `
      <div class="setup-banner-body">
        <strong>Get started</strong>
        <ul class="setup-banner-list">
          ${missingMasters.map(dt => `<li>${setupHintHTML(dt, 'missing')}</li>`).join('')}
        </ul>
      </div>
    `;
    container.appendChild(setupPanel);
  }
}

// POS / Billing screen - cashier/barcode-scan-to-sell UI against the
// already-working checkout/availability APIs (Stage 13.4). Kept independent
// of the generic DocType table view since a checkout cart isn't a plain
// CRUD record: it's built up client-side line by line before a single
// POST /api/v1/checkout submits the whole thing atomically.
/* BLD-041: view-pos.js is loaded with native import() on first view visit. */
function getOfflineQueue() {
  try {
    return JSON.parse(localStorage.getItem(OFFLINE_QUEUE_KEY) || '[]');
  } catch (e) {
    return [];
  }
}

function saveOfflineQueue(queue) {
  localStorage.setItem(OFFLINE_QUEUE_KEY, JSON.stringify(queue));
  renderOfflineQueueBadge();
  // 24.36: beacon the queue's new state to the server on every mutation
  // (push, or drained by a sync), not just on a timer - the single choke
  // point every queue change already runs through, so this needs no
  // separate call site of its own. Best-effort/fire-and-forget: see
  // sendOfflineQueueHeartbeat's own header comment for why this can't be
  // made fully reliable.
  sendOfflineQueueHeartbeat();
}

// Stage 76.10: a till numbers the sales it queues offline from its own
// series, so the customer's receipt carries the bill number the sale posts
// under. The series (base and running digits) is registered once per store
// while online and kept in this browser; the running number counts per
// financial year. With no series yet the sale queues unnumbered and the
// server gives it the store's next number when it posts.
const TILL_SERIES_KEY = 'erp_pos_till_series';
let tillSeriesAsked = '';
function readTillSeries() {
  try { return JSON.parse(localStorage.getItem(TILL_SERIES_KEY) || '{}') || {}; } catch { return {}; }
}
function saveTillSeries(all) {
  try { localStorage.setItem(TILL_SERIES_KEY, JSON.stringify(all)); } catch { /* storage blocked: sales queue unnumbered */ }
}
async function ensureTillSeries(store) {
  if (!store || !navigator.onLine || readTillSeries()[store] || tillSeriesAsked === store) return;
  const token = localStorage.getItem('erp_token');
  if (!token) return;
  tillSeriesAsked = store; // a refusal is not asked again until the page reloads
  try {
    const res = await fetch('/api/v1/pos/till-series', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'Authorization': `Bearer ${token}`, 'X-Tenant-ID': localStorage.getItem('erp_tenant_id') || 'default' },
      body: JSON.stringify({ location: store })
    });
    if (!res.ok) return;
    const s = await res.json();
    const all = readTillSeries();
    all[store] = { base: s.base, digits: s.digits, till: s.till, next: {} };
    saveTillSeries(all);
  } catch { tillSeriesAsked = ''; }
}
function takeOfflineBillNumber(store, when = new Date()) {
  const all = readTillSeries();
  const s = all[store];
  if (!s || !s.base || !(s.digits > 0)) return '';
  const start = when.getMonth() < 3 ? when.getFullYear() - 1 : when.getFullYear();
  const yy = String(start % 100).padStart(2, '0') + String((start + 1) % 100).padStart(2, '0');
  const n = (Number((s.next || {})[yy]) || 0) + 1;
  const number = s.base + yy + String(n).padStart(s.digits, '0');
  if (number.length !== 16) return '';
  s.next = { ...(s.next || {}), [yy]: n };
  saveTillSeries(all);
  return number;
}

function queueOfflinePOSCart(payload) {
  if (!payload.offline_bill_number) {
    const number = takeOfflineBillNumber(payload.location);
    if (number) payload.offline_bill_number = number; // 76.10
  }
  const queue = getOfflineQueue();
  queue.push({ cartNumber: payload.cart_number, location: payload.location, payload, queuedAt: new Date().toISOString() });
  saveOfflineQueue(queue);
}

// 24.36: best-effort beacon of the queued offline cart_numbers, so a queue lost before sync leaves
// a server trace (engines.detectOfflineQueueGap). fetch keepalive, not sendBeacon, as it needs auth
// headers; a failure is silent and never blocks selling.
function sendOfflineQueueHeartbeat() {
  if (!posOpenSessionId || !posLocation) return;
  const token = localStorage.getItem('erp_token');
  if (!token) return;
  const tenantID = localStorage.getItem('erp_tenant_id') || 'default';
  const cartNumbers = getOfflineQueue().map(e => e.cartNumber);
  fetch('/api/v1/pos/offline-heartbeat', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'Authorization': `Bearer ${token}`, 'X-Tenant-ID': tenantID },
    body: JSON.stringify({ session_id: posOpenSessionId, location: posLocation, cart_numbers: cartNumbers }),
    keepalive: true
  }).catch(() => {});
}

// Renders/updates the small badge in the POS session bar showing how many
// sales are still queued offline. A no-op on any screen other than POS
// (the element just won't exist), so this is safe to call from anywhere -
// in particular from the global online-event/poll handlers in
// setupOfflineSync(), which don't know or care which view is on screen.
function renderOfflineQueueBadge() {
  const badge = document.getElementById('pos-offline-queue-badge');
  if (!badge) return;
  const queue = getOfflineQueue();
  if (queue.length === 0) {
    badge.classList.add('hidden');
    badge.textContent = '';
    return;
  }
  badge.classList.remove('hidden');
  badge.textContent = `${queue.length} sale${queue.length === 1 ? '' : 's'} queued offline`;
}

// Dedicated from apiFetch (same reasoning apiUpload's own header comment
// gives for its own bespoke fetch wrapper): a genuine network failure here
// means "queue this sale and keep selling," not apiFetch's default of a
// blocking "Unable to reach the server" alert - a cashier mid-shift can't
// stop to dismiss a dialog every time connectivity blips. A reachable
// server that responds 401/429 is not an offline condition, so those still
// get apiFetch's normal handling. Returns 'queued' (queued locally), null
// (401/429 already handled, same convention apiFetch itself uses), or the
// raw Response for the caller to interpret as usual.
async function checkoutOnlineOrQueue(payload) {
  if (!navigator.onLine) {
    queueOfflinePOSCart(payload);
    return 'queued';
  }
  const token = localStorage.getItem('erp_token');
  const tenantID = localStorage.getItem('erp_tenant_id') || 'default';
  const headers = { 'Content-Type': 'application/json', 'X-Tenant-ID': tenantID };
  if (token) headers['Authorization'] = `Bearer ${token}`;
  let response;
  try {
    response = await fetch('/api/v1/checkout', { method: 'POST', headers, body: JSON.stringify(payload) });
  } catch (err) {
    queueOfflinePOSCart(payload);
    return 'queued';
  }
  if (response.status === 401) {
    logout(await getErrorMessage(response, 'Session expired. Please log in again.'));
    return null;
  }
  // Stage 57.17: the server refuses everything but setting a new password
  // while the account is on one an administrator issued.
  if (response.status === 403 && response.headers.get('X-Password-Change-Required') === '1') {
    showPasswordChangeScreen();
    return null;
  }
  if (response.status === 429) {
    await showRateLimitToast(response);
    return null;
  }
  return response;
}

// Replays the offline queue in original order (oldest first) once back
// online. Stops at the first entry that still can't reach the server (a
// flaky reconnect, not just a flat-out offline/online flag) and leaves
// that one plus everything after it queued for the next attempt - never
// reorders or drops a cart just because a later one in the queue happened
// to succeed first. A cart the server outright rejects (not a network
// failure - a real validation error) is surfaced to the user and dropped
// rather than retried forever, which would otherwise block the shift from
// ever closing over one sale that can never succeed as-is.
async function trySyncOfflineQueue() {
  if (offlineSyncInFlight || !navigator.onLine) return;
  const queue = getOfflineQueue();
  if (queue.length === 0) return;
  offlineSyncInFlight = true;

  const token = localStorage.getItem('erp_token');
  const tenantID = localStorage.getItem('erp_tenant_id') || 'default';
  const headers = { 'Content-Type': 'application/json', 'X-Tenant-ID': tenantID };
  if (token) headers['Authorization'] = `Bearer ${token}`;

  let syncedCount = 0;
  let i = 0;
  // Only true when the loop stopped because the server genuinely couldn't
  // be reached (or the session expired) - never for a rejection, which is
  // deliberately dropped instead of retried forever (see header comment).
  let stoppedForReconnect = false;
  try {
    for (; i < queue.length; i++) {
      const entry = queue[i];
      let response;
      try {
        response = await fetch('/api/v1/checkout', {
          method: 'POST',
          headers,
          body: JSON.stringify({ ...entry.payload, offline_synced: true, sold_at: entry.queuedAt }) // 49.5.6a: held for validation
        });
      } catch (err) {
        stoppedForReconnect = true;
        break;
      }
      if (response.ok) {
        syncedCount++;
        continue;
      }
      if (response.status === 401) {
        stoppedForReconnect = true;
        logout('Session expired while syncing offline sales. Log in again to finish syncing.');
        break;
      }
      // 49.12.3: read-only mode (423) is temporary - keep the sale for later.
      if (response.status === 423) {
        stoppedForReconnect = true;
        break;
      }
      const msg = await getErrorMessage(response, 'Offline sale failed to sync.');
      await showCustomAlert(`Sale ${entry.cartNumber} could not be synced and was removed from the offline queue - it needs manual attention: ${msg}`, 'Offline Sync Failed');
      // Dropped: the loop continues to i+1 without adding this entry back.
    }
  } finally {
    saveOfflineQueue(stoppedForReconnect ? queue.slice(i) : []);
    offlineSyncInFlight = false;
    if (syncedCount > 0) showToast(`${syncedCount} offline sale${syncedCount === 1 ? '' : 's'} sent for validation.`, { variant: 'success' });
  }
}

// Registered once in init(). 'online' is the main trigger; the 30s poll is the fallback.
// 24.36: 'visibilitychange'/'pagehide' re-beacon the queue before the tab hides or closes.
function setupOfflineSync() {
  window.addEventListener('online', trySyncOfflineQueue);
  setInterval(() => {
    if (getOfflineQueue().length > 0) trySyncOfflineQueue();
  }, 30000);
  const reheartbeat = () => { if (getOfflineQueue().length > 0) sendOfflineQueueHeartbeat(); };
  document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'hidden') reheartbeat(); });
  window.addEventListener('pagehide', reheartbeat);
}

function todayISO() {
  const d = new Date();
  const pad = n => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

// Stage 29.7.4: the trial balance is now an as-at-a-date statement (the API
// requires as_of), so the screen owns a date and defaults it to today. Kept
// at module scope so switching tabs and back doesn't silently reset a date
// the user deliberately chose.
let financeTrialBalanceAsOf = todayISO();

function batchCellHTML(line) {
  if (!line || !line.batch_no) return '<span class="text-muted">&mdash;</span>';
  const safeBatch = escapeHTMLText(line.batch_no);
  if (!line.expiry_date) return `<strong>${safeBatch}</strong>`;
  const expiry = String(line.expiry_date).slice(0, 10);
  const days = Math.floor((new Date(expiry + 'T00:00:00Z') - new Date(new Date().toISOString().slice(0, 10) + 'T00:00:00Z')) / 86400000);
  let badge = '';
  if (!isNaN(days)) {
    if (days < 0) badge = `<span class="badge badge-danger">expired</span>`;
    else if (days <= 7) badge = `<span class="badge badge-danger">${days}d left</span>`;
    else if (days <= 30) badge = `<span class="badge badge-warning">${days}d left</span>`;
  }
  return `<strong>${safeBatch}</strong><br><small class="text-muted">${escapeHTMLText(formatDay(expiry))}</small> ${badge}`;
}

// Stage 47.14.2: "03 Feb 2026" from "2026-02-03" (or an ISO date-time) - the
// month as a word, so 03/02 can never read as 2 March. Built from the ISO
// parts, not toLocaleDateString (see formatReleaseDate). Anything else is
// returned as given. 47.14.2a: in the client's date order (Feb 03, 2026 /
// 2026 Feb 03).
const FORMAT_DAY_MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
function formatDay(value) {
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(String(value ?? ''));
  if (!m || Number(m[2]) < 1 || Number(m[2]) > 12) return value == null ? '' : String(value);
  const mon = FORMAT_DAY_MONTHS[Number(m[2]) - 1], order = state.localization?.date_order;
  return order === 'MDY' ? `${mon} ${m[3]}, ${m[1]}` : order === 'YMD' ? `${m[1]} ${mon} ${m[3]}` : `${m[3]} ${mon} ${m[1]}`;
}


// 162.5 (ask 193): one formatter each, made on first use. n.toLocaleString(locale, options) builds a new
// Intl.NumberFormat per call (~0.3 ms, x4 on a throttled laptop, per money cell); the output is the same.
let moneyFmt = null, plainNumberFmt = null;
function formatMoney(v) {
  const n = Number(v);
  if (!isFinite(n)) return '0.00';
  return (moneyFmt = moneyFmt || new Intl.NumberFormat('en-IN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })).format(n);
}
// 47.14.2: counts and plain numbers, grouped like formatMoney (not the browser's own locale).
function formatNumber(v) {
  const n = Number(v);
  // 234.5: a whole number under 1,000 has no grouping, so it skips Intl - the
  // first NumberFormat cost ~185 ms on the phone profile at boot (Data Healer strip).
  if (Number.isInteger(n) && n > -1000 && n < 1000) return String(n);
  return isFinite(n) ? (plainNumberFmt = plainNumberFmt || new Intl.NumberFormat('en-IN', { maximumFractionDigits: 2 })).format(n) : '0';
}
// 47.14.2: a Date or timestamp as "03 Feb 2026 14:05" (dateOnly drops the time), in the client's date order.
function formatDateTime(v, dateOnly) {
  if (typeof v === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(v)) return formatDay(v); // 319.12: was /^d{4}-.../
  const d = v instanceof Date ? v : new Date(v);
  if (isNaN(d)) return v == null ? '' : String(v);
  const p = n => String(n).padStart(2, '0');
  const day = formatDay(`${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`);
  return dateOnly ? day : `${day} ${p(d.getHours())}:${p(d.getMinutes())}`;
}


let agentLastError = '';

// 164.4: PrintBridge flow is print-agent-flow.js, loaded on the first print; it replaces these stubs.
const lazyAgent = name => (...args) => loadViewModule('./print-agent-flow.js').then(m => m[name](...args));
function agentTryConnect(...a) { return lazyAgent('agentTryConnect')(...a); }
function agentLogJob(...a) { return lazyAgent('agentLogJob')(...a); }
function agentTryPrint(...a) { return lazyAgent('agentTryPrint')(...a); }
function agentPrintMarketplaceDocument(...a) { return lazyAgent('agentPrintMarketplaceDocument')(...a); }

// Stage 58: the sticker template designer is public/sticker-studio.js (its
// state lives there); stickerFieldText/renderStickerElementHTML used by
// renderPrintSheet above come from view-printing.js.


// BLD-041: asset, transfer, expense, manufacturing, HR and printing screens
// are native modules registered in LAZY_VIEW_MODULES above.

// PIM (Product Information Management) Foundation MVP (Stage 15). Product
// Family / Attribute Definition / Family Attribute are plain generic
// doctypes - their tabs below just navigate to the same generic
// doctype-table view "Vendors" already uses (menu-vendors, above), rather
// than duplicating list/table rendering. Workbench is the one bespoke
// screen, since it needs the completeness score/missing-field data the
// generic doc endpoint doesn't have.
let currentPIMTab = 'dashboard', currentViewTab = '';
let currentPIMFamilyFilter = '';
let currentPIMSelectedItem = '';
const PIM_TABS = [
  { id: 'dashboard', label: 'Home' },
  { id: 'workbench', label: 'Workbench' },
	{ id: 'reports', label: 'Reports' },
  // Stage 36.2. My Work is the task inbox (36.2.7); the two doctype-backed
  // tabs beside it are the authoring surfaces for templates and workflow
  // definitions, which need no bespoke screen - the generic doctype table
  // already gives them a list, a form, RBAC, audit and CSV import.
  { id: 'my-work', label: 'My Work' },
  // Stage 36.6.3: catalog-wide media browse/search/tag/bulk. No doctype -
  // same bespoke-screen treatment as Dashboard/Workbench/Reports/My Work,
  // since it needs thumbnails, filters and a bulk zip action the generic
  // doctype table doesn't have.
  { id: 'media-library', label: 'Media Library' },
  { id: 'category-rules', label: 'Category Rules' },
  { id: 'task-templates', label: 'Task Templates', doctype: 'PIMTaskTemplate' },
  { id: 'workflows', label: 'Workflows', doctype: 'PIMWorkflowDefinition' },
  { id: 'families', label: 'Product Families', doctype: 'ProductFamily' },
  { id: 'attributes', label: 'Attribute Definitions', doctype: 'ProductAttributeDef' },
  { id: 'attribute-groups', label: 'Attribute Groups', doctype: 'ProductAttributeGroup' },
  { id: 'family-attributes', label: 'Family Attributes', doctype: 'ProductFamilyAttribute' },
  { id: 'channels', label: 'Channels', doctype: 'Channel' },
  { id: 'channel-category-map', label: 'Category Mapping', doctype: 'ChannelCategoryMap' },
  { id: 'channel-field-map', label: 'Field Mapping', doctype: 'ChannelFieldMap' },
  { id: 'channel-validation-rules', label: 'Validation Rules', doctype: 'ChannelValidationRule' },
  // 55.11 (ask 179): an approved, in-date lower image count for one item on one channel.
  { id: 'media-exceptions', label: 'Image Exceptions', doctype: 'MediaRuleException' },
  // 47.13.6 (ask 185): a reviewed declaration pack on for one category tree.
  { id: 'declaration-packs', label: 'Declaration Packs', doctype: 'DeclarationPack' },
  // 26.4.10: the internal reviewer's side of the supplier portal. Suppliers
  // themselves sign in with the limited 'Supplier' role and reach the same
  // doctype through the generic table screen - there is no second app, and no
  // second list/table implementation here either.
  { id: 'supplier-submissions', label: 'Supplier Submissions', doctype: 'SupplierSubmission' },
  // Stage 36.3 import depth. Also closes that stage's own stated gap (no
  // frontend surface yet) - the generic doctype table already gives
  // create/list/edit/RBAC/audit for free, so a tab is the whole fix.
  { id: 'import-templates', label: 'Import Templates', doctype: 'PIMImportTemplate' },
  { id: 'import-schedules', label: 'Import Schedules', doctype: 'PIMImportSchedule' },
  // Stage 36.4 export & syndication depth. "Run" (export templates) and
  // "Share Link" (catalogs) are row actions added in the generic table's
  // action-button wiring below, PIM_DOCTYPE_ROW_ACTIONS - the templates and
  // schedules besides them need no bespoke screen either.
  { id: 'export-templates', label: 'Export Templates', doctype: 'PIMExportTemplate' },
  { id: 'export-schedules', label: 'Export Schedules', doctype: 'PIMExportSchedule' },
  { id: 'catalogs', label: 'Catalogs', doctype: 'PIMCatalog' }
];

// Stage 26.4.3: taxonomy doctypes whose audit_logs trail (already captured
// by the existing db trigger, no new storage) can be viewed via a "History"
// row action in the generic doctype table - see viewTaxonomyHistory below.
const TAXONOMY_HISTORY_DOCTYPES = new Set(['ProductFamily', 'ProductAttributeDef', 'ProductFamilyAttribute', 'ProductAttributeGroup']);

// Doctypes reachable from a PIM tab (plus ProductContent, reachable from the
// PIM dashboard's "pending approval" shortcut) - renderDocTableView() checks
// this to decide whether to stay inside the PIM shell (header + tab bar)
// instead of replacing it, so clicking e.g. "Product Families" doesn't feel
// like it left PIM for an unrelated full-page master list.
const PIM_DOCTYPES = new Set([...PIM_TABS.filter(t => t.doctype).map(t => t.doctype), 'ProductContent']);

// Renders the "PIM" title + sub-tab bar shared by every PIM screen, whether
// that's renderPIMView's own Dashboard/Workbench/Reports tabs or a
// doctype-table view reached via one of the doctype-backed tabs (see
// PIM_DOCTYPES above). Always reflects currentPIMTab - callers set it first.
function docTableListParams(page, search) {
  const offset = (page - 1) * itemsPerPage;
  // count=true (BLD-034) is opt-in on the server - it runs a second real
  // COUNT(*) query, so only this screen's own pagination footer asks for
  // it; the endpoint's dozen-plus other callers (Link-field typeaheads
  // chief among them, firing on every keystroke) don't pay for a number
  // they never read.
  const params = new URLSearchParams({ limit: String(itemsPerPage), offset: String(offset), count: 'true' });
  if (search) params.set('q', search);
  const tf = window.docTableFilter; // 74.1.1: category tab
  if (tf && tf.doctype === currentDoctype) params.set(tf.field, tf.value);
  return params;
}

async function fetchDocTablePage(doctype, page, search) {
  const params = docTableListParams(page, search);
  const dataRes = await apiFetch(`/api/v1/doc/${doctype}?${params.toString()}`);
  if (!dataRes || !dataRes.ok) return undefined;
  const records = await dataRes.json();
  // X-Total-Count (BLD-034) is additive - an intermediary or test double
  // that doesn't forward it still renders correctly, just unable to say
  // whether more rows exist past this page.
  const totalHeader = dataRes.headers.get('X-Total-Count');
  const offset = (page - 1) * itemsPerPage;
  const total = totalHeader !== null ? (parseInt(totalHeader, 10) || 0) : offset + records.length;
  return { records, total, estimated: dataRes.headers.get('X-Total-Count-Estimated') === 'true',
    byNumber: dataRes.headers.get('X-Search-Scope') === 'number' }; // 297.4: a big list searched by number
}

async function fetchDocTableData(doctype, page, search) {
  const metaRes = await apiFetch(`/api/v1/doc/${doctype}/meta`);
  if (!metaRes || !metaRes.ok) return undefined;
  const pageData = await fetchDocTablePage(doctype, page, search);
  if (!pageData) return undefined;
  return { fields: await metaRes.json(), records: pageData.records, total: pageData.total, estimated: pageData.estimated, byNumber: pageData.byNumber };
}

// cfgEsc is a historical alias for escapeHTMLText. It used to be a second,
// byte-for-byte identical copy of the same five replacements - two escaping
// helpers for one job, which is exactly the parallel-implementation problem
// the 47.8.1 sink review exists to find: a change to the escape rules (adding
// backticks, say) would have had to be made twice, and missing one would
// leave 55 call sites across five view modules quietly on the old behaviour.
//
// Delegating rather than renaming all 55 call sites: one implementation is
// the whole point, and this achieves it with one edit instead of 55 in a tree
// other sessions are editing. Renaming the remaining callers is a separate,
// purely mechanical follow-up.
function cfgEsc(s) {
  return escapeHTMLText(s);
}


function renderMockModuleView(container, view) {
  const header = document.createElement('div');
  header.className = 'page-header';
  header.innerHTML = `
    <div class="page-title-section">
      <h1 class="page-title">${view.charAt(0).toUpperCase() + view.slice(1).replace('-', ' ')}</h1>
    </div>
  `;
  container.appendChild(header);

  const panel = document.createElement('div');
  panel.className = 'table-panel';
  panel.style.padding = '48px';
  panel.style.textAlign = 'center';
  panel.innerHTML = `
    <div class="s-97ed11">
      <svg width="64" height="64" viewBox="0 0 24 24" fill="none" stroke="var(--primary-color)" stroke-width="1.5">
        <path d="M14.7 6.3a1 1 0 0 0 0 1.4l1.6 1.6a1 1 0 0 0 1.4 0l3.77-3.77a6 6 0 0 1-7.94 7.94l-6.91 6.91a2.12 2.12 0 0 1-3-3l6.91-6.91a6 6 0 0 1 7.94-7.94l-3.76 3.76z"/>
      </svg>
      <h2 class="s-0e284a">Module Setup Pending</h2>
      <p class="text-muted s-ecdd89">
        This screen is not set up yet. Use <b>Setup</b>, or <b>Database Schema Design</b> to add its fields.
      </p>
      <button class="btn btn-secondary" ${actionAttrs('goToDefaultView')}>Back to Reports</button>
    </div>
  `;
  container.appendChild(panel);
}

// 164.4: bulk-import dialog code is view-import-modal.js, loaded on first use; it replaces these stubs.
const lazyImportModal = name => (...args) => loadViewModule('./view-import-modal.js').then(() => window[name](...args));
window.openImportModal = lazyImportModal('openImportModal');
window.closeImportModal = lazyImportModal('closeImportModal');
window.downloadImportTemplate = lazyImportModal('downloadImportTemplate');
window.handleBulkImportSubmit = e => { e.preventDefault(); return lazyImportModal('handleBulkImportSubmit')(e); };
window.handleBulkImportPreview = lazyImportModal('handleBulkImportPreview');

// ---------------------------------------------------------------------------
// Knowledge Center (Stage 39.3-39.5)
//
// Articles are rendered to HTML at build time by cmd/genkb and embedded in the
// server binary; this file only fetches, lists and displays them. Nothing here
// parses Markdown, and nothing here needs to: the browser receives inert,
// already-escaped HTML, which is why article text can never execute.
//
// Search is a lookup against a prebuilt inverted index (index fetched once,
// cached for the session) rather than a scan over article bodies or a search
// service. For a corpus of this size that is a few lines of set intersection.
// ---------------------------------------------------------------------------

let helpIndexCache = null;
let helpSearchCache = null;
let currentHelpSlug = '';
// 210.1: the section the next article render scrolls to and marks; the article
// render clears it.
let currentHelpAnchor = '';

async function openHelpDrawer(screenID) {
  let helpModule;
  try {
    helpModule = await loadViewModule('/view-help.js?v=1');
  } catch (error) {
    console.error('[BLD-041] Help module failed to load', error);
    await showCustomAlert('The Knowledge Center could not be loaded. Check your connection and try again.', 'Help');
    return;
  }
  return helpModule.openHelpDrawer(screenID);
}

window.openHelpDrawer = openHelpDrawer;
window.addEventListener('DOMContentLoaded', bootstrap);

// 47.14.4: opens the in-app help at "<article slug>#<anchor>" - the entry for
// one error code - closing the error dialog first.
async function openHelpAnchor(target) {
  const [slug, anchor] = String(target || '').split('#');
  if (!slug) return;
  const ok = document.getElementById('custom-dialog-ok-btn');
  if (ok) ok.click();
  currentHelpSlug = slug;
  currentHelpAnchor = anchor || '';
  history.pushState({}, '', '/help/' + encodeURIComponent(slug));
  await renderView('help');
}
