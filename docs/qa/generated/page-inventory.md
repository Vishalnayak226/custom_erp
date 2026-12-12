# Page and action inventory

<!-- GENERATED FILE - DO NOT EDIT BY HAND.
     Source: `public/**/*.js`, the shell's view registry in `public/app.js`, `internal/server/routes.go` and `route_capabilities.go`, role templates, the data and settings registries, and the owner table in `docs/product/wholeops-outsider-plan-2026-10-23.md`
     Regenerate: `pwsh docs/update-docs.ps1 -Group Content` -->

> **Generated 2026-09-10.** This page is produced from `public/**/*.js`, the shell's view registry in `public/app.js`, `internal/server/routes.go` and `route_capabilities.go`, role templates, the data and settings registries, and the owner table in `docs/product/wholeops-outsider-plan-2026-10-23.md`, for this source revision.
> It is not release or tenant assurance. Hand edits are lost on the next run - change the source instead.

Stage 135.5. Each front-end file, the screens the shell routes to it, and each API call its source makes, with the handler, module / feature gate, capability and roles enforced for that route. **Roles** are evaluated with `checkRouteCapability`, the check every signed-in request passes, for: Super Admin, Admin, Administrator, Store Supervisor, Cashier, Picker, Warehouse Manager, Accounts Payable, Accounts Receivable, Accountant, HR Manager, Employee Self-Service, Auditor, Integrator, Setup Operator, Privacy Approver, Merchandiser. A module gate also needs the module switched on for the client, and generic record routes also need the role's per-doctype grant. **Methods** are every method registered for the called path; the source is not parsed for which one it sends, and a path built from a base is matched to every route under that base. **Nothing here was inspected live** and tabs are not derived from source: 55.0F records both. **Failure behaviour** is one shared contract for every screen (47.10.6): a refused permission shows *No access*, a missing record *Not found*, any other load failure *Nothing was changed. Trying again is safe.* with a retry. **Command** and **Tests** make this the screen-to-test index (370.16): the `engines` functions the handler calls, directly or through one server helper, leaving out shared helpers more than 25 handlers call; then the test files that reach the route, a server test naming its path or handler first, then an engines test calling its command. Add a screen's regression to the file listed; **none** means no test reaches the route yet.

| Count | |
|---|---|
| Front-end files with screens or API calls | 163 |
| Screens in the shell registry | 91 |
| File-to-route actions | 1464 |
| Registered `/api` routes | 1260 |
| Routes no front-end file calls | 252 |
| Calls matching no route | 5 |
| Routes no test reaches | 144 |

## Screens and front-end files

### `public/addon-notes-panel.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/addon-notes/{doctype}/{id}` | `handleListAddonNotes` |  | signed-in: addons.notes | every signed-in role | `LoadAttachmentParents`, `ListAddonNotes` | `internal/server/handlers_addons_test.go` +1 |

### `public/app.js`

Screens: home (`#/view/home`; help: Finding your way around, verified 2026-09-24; Keyboard shortcuts and quick codes, verified 2026-10-26; Custom dashboards, verified 2026-10-22).  
Owners: Shared contract across M01–M30. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/addons` | `handleListAddons` |  | admin: admin.api-credentials | Super Admin, Admin | `ListAddons` | **none** |
| POST | `/api/v1/addons` | `handleRequestAddon` |  | admin: admin.api-credentials | Super Admin, Admin | `RequestAddon` | `engines/addons_test.go` |
| GET | `/api/v1/approval/pending` | `handleListPendingApprovals` |  | signed-in: approval.default | every signed-in role | `ListPendingApprovals`, `ScopeConstraints` +3 | `internal/server/hr_journeys_test.go` +11 |
| POST | `/api/v1/auth/forgot-password` | `handleForgotPassword` |  | public: auth.default | anyone | `RequestPasswordReset` | `internal/server/timing_test.go` +1 |
| POST | `/api/v1/auth/logout` | `handleLogout` |  | signed-in: auth.default | every signed-in role | `ParseToken`, `EndUserSession` +1 | `internal/server/auth_logout_test.go` +8 |
| POST | `/api/v1/auth/mfa/activate` | `handleMFAActivate` |  | signed-in: auth.default | every signed-in role | `GetUserMFAStatus`, `VerifyTOTPCode` +9 | `internal/server/mfa_recovery_test.go` +12 |
| POST | `/api/v1/auth/mfa/enroll` | `handleMFAEnroll` |  | signed-in: auth.default | every signed-in role | `GenerateTOTPSecret`, `SetPendingMFASecret` +1 | `internal/server/mfa_recovery_test.go` +4 |
| POST | `/api/v1/auth/mfa/verify` | `handleMFAVerify` |  | signed-in: auth.default | every signed-in role | `GetUserMFAStatus`, `VerifyTOTPCode` +8 | `internal/server/login_abuse_test.go` +13 |
| POST | `/api/v1/auth/reset-password` | `handleResetPassword` |  | public: auth.default | anyone | `CompletePasswordReset` | `engines/password_reset_test.go` |
| GET | `/api/v1/availability` | `handleGetAvailability` |  | signed-in: availability.default | every signed-in role | `AvailableToSellMany`, `DesignNumbersOf` +3 | `internal/server/search_item_design_number_test.go` +10 |
| GET | `/api/v1/branding` | `handleBranding` |  | public: version.default | anyone | `GetBranding` | `internal/server/ratelimit_test.go` +1 |
| POST | `/api/v1/checkout` | `handleCheckout` |  | signed-in: checkout.default | every signed-in role | `ValidatePOSSellableLocation`, `SessionForSale` +43 | `internal/server/admission_till_write_test.go` +100 |
| GET | `/api/v1/data-quality` | `handleListDataQuality` |  | signed-in: master.data-quality | every signed-in role | `ListDataQualityIssues` | `engines/data_quality_queue_test.go` |
| GET | `/api/v1/doc-find` | `handleDocFind` |  | signed-in: doc.default | every signed-in role | - | `internal/server/doc_find_test.go` +1 |
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/grn-steps` | `handleGRNStepsInbox` | procurement | signed-in: procurement.default | every signed-in role | `GRNStepAllowed`, `ListGRNInbox` +1 | `engines/grn_inbox_stage148_49_test.go` +10 |
| GET | `/api/v1/heals` | `handleListHeals` |  | signed-in: master.data-healer | every signed-in role | `ListHeals`, `IsSuperAdmin` | `internal/server/handlers_data_healer_test.go` +11 |
| GET | `/api/v1/health` | `handleHealth` |  | public: health.default | anyone | - | `internal/server/pool_exhaustion_49105_test.go` |
| GET | `/api/v1/images` | `handleListOwnerImages` |  | signed-in: images.default | every signed-in role | `ImageOwnerDoctype`, `ItemImagesOrDesign` +1 | `engines/image_drive_test.go` +1 |
| POST | `/api/v1/images` | `handleUploadOwnerImage` |  | signed-in: images.default | every signed-in role | `ImageOwnerDoctype`, `SaveOwnerImage` | `engines/pim_ai_photo_attempts_test.go` +2 |
| GET | `/api/v1/import-batches` | `handleImportBatchList` |  | signed-in: import.default | every signed-in role | `ListImportBatches` | `internal/server/handlers_import_staging_test.go` +1 |
| POST | `/api/v1/import-batches` | `handleImportBatchCreate` |  | signed-in: import.default | every signed-in role | `StageImportBatchFromUploadWithColumns`, `ParseImportColumnPicks` +2 | `internal/server/handlers_import_staging_test.go` +2 |
| GET | `/api/v1/inbox` | `handleTaskInbox` |  | signed-in: approval.default | every signed-in role | `RequireModules`, `ListTaskInbox` | `internal/server/mfa_tiers_test.go` +12 |
| GET | `/api/v1/items/describe` | `handleDescribeItems` |  | signed-in: availability.default | every signed-in role | `DescribeItems`, `HiddenFieldsForRole` | `internal/server/handlers_item_search_test.go` +1 |
| GET | `/api/v1/jobs` | `handleListJobs` |  | signed-in: jobs.view | Super Admin, Admin, Administrator, Auditor | `ListJobs` | `internal/server/tenant_harness_test.go` +2 |
| ANY | `/api/v1/labels` | `handleLabels` |  | signed-in: labels.default | every signed-in role | `GetLabels`, `SaveLabel` +3 | `internal/server/screen_burst_test.go` +2 |
| GET | `/api/v1/localization` | `handleGetLocalization` |  | signed-in: localization.default | every signed-in role | `GetLocalizationInfo` | `internal/server/date_order_test.go` +1 |
| POST | `/api/v1/login` | `handleLogin` |  | public: login.default | anyone | `IsSandboxExpired`, `TenantIsOperational` +14 | `internal/server/auth_test.go` +36 |
| POST | `/api/v1/logs/browser-error` | `handleBrowserError` |  | signed-in: system.default | every signed-in role | `LogSystemError` | `internal/server/handlers_browser_errors_test.go` +1 |
| POST | `/api/v1/me/change-password` | `handleChangePassword` |  | signed-in: me.default | every signed-in role | `ValidatePasswordStrength`, `InvalidateLiveUserState` +4 | `internal/server/security_read_only_test.go` +15 |
| GET | `/api/v1/me/modules` | `handleMyModules` |  | signed-in: me.default | every signed-in role | `ListModuleEntitlements`, `ResolveSoleProductPackage` +1 | `internal/server/screen_burst_test.go` +4 |
| GET | `/api/v1/me/permissions` | `handleMyPermissions` |  | signed-in: me.default | every signed-in role | `IsSuperAdmin`, `CapabilitiesForRole` +1 | `internal/server/finance_journal_voucher_role_test.go` +7 |
| GET | `/api/v1/me` | `handleGetProfile` |  | signed-in: me.default | every signed-in role | `CompanyDisplayName`, `GetSettingBool` +1 | `internal/server/admin_password_reset_test.go` +13 |
| PUT | `/api/v1/me` | `handleUpdateProfile` |  | signed-in: me.default | every signed-in role | `SendRecoveryEmailChangedNotice` | `internal/server/admin_password_reset_test.go` +4 |
| GET | `/api/v1/meta/doctypes` | `handleGetDocTypes` |  | signed-in: meta.default | every signed-in role | `GetDocTypes`, `ListModuleEntitlements` | `internal/server/admin_password_reset_test.go` +13 |
| POST | `/api/v1/meta/doctypes` | `handleSaveDocType` |  | signed-in: meta.default | every signed-in role | `SaveDocType` | `internal/server/admin_password_reset_test.go` +7 |
| GET | `/api/v1/meta/field-formats` | `handleFieldFormats` |  | signed-in: meta.default | every signed-in role | `TenantPhoneCountry`, `FieldFormatSpecsFor` | `internal/server/screen_burst_test.go` +4 |
| POST | `/api/v1/orders` | `handleCreateSalesOrder` | oms | signed-in: oms.default | every signed-in role | `FindSalesOrderByChannelRef`, `CreateSalesOrder` +1 | `internal/server/ai_access_stage148_37_test.go` +18 |
| POST | `/api/v1/pos/offline-heartbeat` | `handlePOSOfflineHeartbeat` |  | signed-in: pos.default | every signed-in role | `GetOpenSessionForCashier`, `RecordOfflineHeartbeat` | `engines/till_cash_test.go` |
| POST | `/api/v1/pos/till-series` | `handlePOSTillSeries` |  | signed-in: pos.default | every signed-in role | `UserStoreAccess`, `ValidateUserMayWorkAt` +1 | `engines/pos_till_series_test.go` +1 |
| ANY | `/api/v1/prefix` | `handlePrefix` |  | signed-in: prefix.default | every signed-in role | `ListNumberSeries`, `SaveNumberSeries` | `engines/number_series_deleted_store_test.go` +2 |
| GET | `/api/v1/ready` | `handleReadiness` |  | public: health.default | anyone | - | **none** |
| GET | `/api/v1/reason-codes` | `handleListReasonCodes` |  | signed-in: doc.default | every signed-in role | `ListReasonCodes`, `ReasonCodesRequired` +1 | `engines/import_migration_test.go` +11 |
| GET | `/api/v1/reports/run/{id}` | `handleRunReport` | reports | signed-in: reports.default | every signed-in role | `WithReportPage`, `RunReportWithControlTotals` +5 | `internal/server/module_manifest_test.go` +16 |
| POST | `/api/v1/reserve` | `handleCreateReservation` |  | signed-in: reserve.default | every signed-in role | `CreateReservation` | `engines/engines_test.go` +10 |
| POST | `/api/v1/returns` | `handleCreateReturnRequest` | oms | signed-in: oms.default | every signed-in role | `RoleHasCapability`, `ValidateReturnReason` +2 | `internal/server/returns_test.go` +7 |
| ANY | `/api/v1/sequence` | `handleSequence` |  | signed-in: sequence.default | every signed-in role | `GenerateSequence` | `engines/document_numbering_test.go` +6 |
| GET | `/api/v1/setup/status` | `handleSetupStatus` |  | signed-in: setup.default | every signed-in role | `GetSetupStatus` | `internal/server/screen_burst_test.go` |
| GET | `/api/v1/stock-age-inspections` | `handleStockAgeInspections` | quality | signed-in: quality.default | every signed-in role | `UserStoreAccess`, `ListStockAgeInspections` +1 | `internal/server/quality_stock_age_off_test.go` +3 |
| POST | `/api/v1/stock-age-inspections` | `handleStockAgeInspections` | quality | signed-in: quality.default | every signed-in role | `UserStoreAccess`, `ListStockAgeInspections` +1 | `internal/server/quality_stock_age_off_test.go` +3 |
| GET | `/api/v1/stock-locations` | `handleStockLocations` |  | signed-in: inventory.default | every signed-in role | `ListStockLocations`, `ListStores` +4 | `engines/inventory_stock_location_split_test.go` +6 |
| POST | `/api/v1/stock-locations` | `handleStockLocations` |  | admin: admin.stock_locations | Super Admin, Admin | `ListStockLocations`, `ListStores` +4 | `engines/inventory_stock_location_split_test.go` +6 |
| GET | `/api/v1/stock-requests` | `handleListStockRequests` | inventory | signed-in: inventory.default | every signed-in role | `ListStockRequests` | `engines/inventory_stock_requests_test.go` |
| POST | `/api/v1/stock-requests` | `handleCreateStockRequest` | inventory | signed-in: inventory.default | every signed-in role | `CreateStockRequest` | `engines/inventory_stock_requests_test.go` +1 |
| GET | `/api/v1/system/environment` | `handleGetEnvironment` |  | signed-in: system.default | every signed-in role | `ExternalSideEffectsEnabled`, `IsSandboxTenant` +2 | `internal/server/handlers_environment_sandbox_test.go` +10 |
| POST | `/api/v1/uploads` | `handleUploadStart` |  | signed-in: import.default | every signed-in role | `StartResumableUpload` | `internal/server/handlers_import_staging_test.go` +1 |
| GET | `/api/v1/version` | `handleVersion` |  | public: version.default | anyone | - | `internal/server/server_test.go` +1 |

### `public/approval-drawer.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/approval/log` | `handleApprovalLog` |  | signed-in: approval.default | every signed-in role | `ModuleForDoctype`, `RequireModules` +2 | `internal/server/approval_log_scope_test.go` +7 |
| DELETE | `/api/v1/attachments/file/{attachmentID}` | `handleRemoveAttachment` |  | signed-in: attachments.default | every signed-in role | `GetAttachment`, `LoadAttachmentParents` +1 | `internal/server/attachments_test.go` +3 |
| GET | `/api/v1/attachments/file/{attachmentID}` | `handleDownloadAttachment` |  | signed-in: attachments.default | every signed-in role | `GetAttachment`, `LoadAttachmentParents` +2 | `internal/server/attachments_test.go` +4 |
| GET | `/api/v1/attachments/{doctype}/{id}` | `handleListAttachments` |  | signed-in: attachments.default | every signed-in role | `LoadAttachmentParents`, `ListAttachments` +1 | `internal/server/attachments_test.go` +5 |
| POST | `/api/v1/attachments/{doctype}/{id}` | `handleAddAttachment` |  | signed-in: attachments.default | every signed-in role | `LoadAttachmentParents`, `AddAttachment` | `internal/server/attachments_test.go` +3 |
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| GET | `/api/v1/finance/dry-run` | `handleFinanceDryRun` |  | signed-in: approval.default | every signed-in role | `ModuleForDoctype`, `RequireModules` +2 | `internal/server/finance_dry_run_test.go` +7 |

### `public/attachments-panel.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| DELETE | `/api/v1/attachments/file/{attachmentID}` | `handleRemoveAttachment` |  | signed-in: attachments.default | every signed-in role | `GetAttachment`, `LoadAttachmentParents` +1 | `internal/server/attachments_test.go` +3 |
| GET | `/api/v1/attachments/file/{attachmentID}` | `handleDownloadAttachment` |  | signed-in: attachments.default | every signed-in role | `GetAttachment`, `LoadAttachmentParents` +2 | `internal/server/attachments_test.go` +4 |
| GET | `/api/v1/attachments/{doctype}/{id}` | `handleListAttachments` |  | signed-in: attachments.default | every signed-in role | `LoadAttachmentParents`, `ListAttachments` +1 | `internal/server/attachments_test.go` +5 |
| POST | `/api/v1/attachments/{doctype}/{id}` | `handleAddAttachment` |  | signed-in: attachments.default | every signed-in role | `LoadAttachmentParents`, `AddAttachment` | `internal/server/attachments_test.go` +3 |

### `public/components/erp-typeahead.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |

### `public/f/f.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/crm/public/feedback` | `handleCRMPublicFeedback` | crm_loyalty | public: crm_loyalty.default | anyone | `GetCRMFeedbackForm`, `SubmitCRMFeedback` | `engines/crm_test.go` |

### `public/grn-steps.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/grn-steps/open-pos` | `handleGRNStepsOpenPOs` | procurement | signed-in: procurement.default | every signed-in role | `GRNStepAllowed`, `OpenPOsForVendor` | `internal/server/grn_steps_store_scope_test.go` |
| GET | `/api/v1/grn-steps/{id}/charges` | `handleGRNChargeLines` | procurement | signed-in: procurement.default | every signed-in role | `GRNStepAllowed`, `GRNChargeLines` | `internal/server/grn_steps_store_scope_test.go` +1 |
| POST | `/api/v1/grn-steps/{id}/correct` | `handleGRNStepsCorrect` | procurement | signed-in: procurement.default | every signed-in role | `GRNStepAllowed`, `CorrectGRNStep` | `engines/grn_steps_test.go` +1 |
| POST | `/api/v1/grn-steps/{id}/pay` | `handleGRNStepsPay` | procurement | signed-in: procurement.default | every signed-in role | `GRNStepAllowed`, `PayGRNStep` | `engines/goods_before_po_stage148_38_test.go` +5 |
| GET | `/api/v1/grn-steps/{id}/piece-codes` | `handleGRNPieceCodesGet` | procurement | signed-in: procurement.default | every signed-in role | `GRNStepAllowed`, `GRNPieceLines` | `engines/piece_codes_test.go` |
| POST | `/api/v1/grn-steps/{id}/piece-codes` | `handleGRNPieceCodesSave` | procurement | signed-in: procurement.default | every signed-in role | `GRNStepAllowed`, `SetGRNPieceCodes` | `engines/piece_codes_test.go` |
| POST | `/api/v1/grn-steps/{id}/post-all` | `handleGRNStepsPostAll` | procurement | signed-in: procurement.default | every signed-in role | `GRNStepAllowed`, `PostAllGRNStep` | `internal/server/admission_till_write_test.go` +2 |
| POST | `/api/v1/grn-steps/{id}/price` | `handleGRNStepsPrice` | procurement | signed-in: procurement.default | every signed-in role | `GRNStepAllowed`, `PriceCheckGRNStep` | `internal/server/grn_steps_store_scope_test.go` +5 |
| POST | `/api/v1/grn-steps/{id}/receive` | `handleGRNStepsReceive` | procurement | signed-in: procurement.default | every signed-in role | `GRNStepAllowed`, `SaveGRNReceive` | `engines/grn_steps_test.go` |
| POST | `/api/v1/grn-steps/{id}/verify` | `handleGRNStepsVerify` | procurement | signed-in: procurement.default | every signed-in role | `GRNStepAllowed`, `VerifyGRNStep` | `internal/server/grn_steps_store_scope_test.go` +8 |
| GET | `/api/v1/grn-steps/{id}` | `handleGRNStepsGet` | procurement | signed-in: procurement.default | every signed-in role | `GRNStepAllowed`, `GetGRNStepView` | `internal/server/grn_steps_store_scope_test.go` +3 |

### `public/like-last-time.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |

### `public/list-columns.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/admin/roles` | `handleListRoles` |  | admin: admin.roles | Super Admin, Admin | - | `internal/server/setup_operator_test.go` +1 |
| POST | `/api/v1/admin/roles` | `handleCreateRole` |  | admin: admin.roles | Super Admin, Admin | `RoleTemplateFor`, `ApplyRoleTemplateMigration` | `internal/server/setup_operator_test.go` +6 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |

### `public/p/p.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/crm/public/preferences` | `handleCRMPublicPreferences` | crm_loyalty | public: crm_loyalty.default | anyone | `GetCRMPreferences`, `SetCRMPreferences` | `engines/crm_test.go` |

### `public/p/vendor.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/procurement/vendor-link/public` | `handleVendorLinkPublic` | procurement | public: procurement.default | anyone | `VendorLinkPublicView` | `engines/vendor_po_link_test.go` |

### `public/passkey-client.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/auth/passkey/options` | `handlePasskeyAssertOptions` |  | signed-in: auth.default | every signed-in role | `PasskeyCredentialIDs`, `NewPasskeyChallenge` +1 | `engines/webauthn_test.go` |
| POST | `/api/v1/auth/passkey/verify` | `handlePasskeyAssertVerify` |  | signed-in: auth.default | every signed-in role | `DecodeB64URL`, `ConsumePasskeyChallenge` +7 | `engines/admin_role_test.go` +8 |
| POST | `/api/v1/me/passkeys/options` | `handlePasskeyRegisterOptions` |  | signed-in: me.default | every signed-in role | `NewPasskeyChallenge`, `PasskeyCredentialIDs` +2 | `engines/webauthn_test.go` |
| DELETE | `/api/v1/me/passkeys/{id}` | `handleDeleteMyPasskey` |  | signed-in: me.default | every signed-in role | `DeletePasskey` | **none** |
| GET | `/api/v1/me/passkeys` | `handleListMyPasskeys` |  | signed-in: me.default | every signed-in role | `ListPasskeys` | **none** |
| POST | `/api/v1/me/passkeys` | `handlePasskeyRegisterFinish` |  | signed-in: me.default | every signed-in role | `DecodeB64URL`, `ConsumePasskeyChallenge` +3 | `engines/webauthn_test.go` |

### `public/pim-catalog-share.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/pim/catalog-share` | `handlePIMCatalogShare` | pim | public: pim.default | anyone | `ResolvePIMCatalogShareToken` | `engines/pim_export_test.go` |

### `public/pos-suggest-more.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/pos/bought-together` | `handlePOSBoughtTogether` |  | signed-in: pos.default | every signed-in role | `UserStoreAccess`, `BoughtTogether` | `internal/server/handlers_pos_bought_together_test.go` +2 |

### `public/print-agent-flow.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/print/agent/log` | `handleAgentPrintLog` | stickers | signed-in: stickers.default | every signed-in role | `GetPrintJobLog`, `LogPrintJob` | `engines/failure_modes_test.go` |
| POST | `/api/v1/print/agent/log` | `handleAgentPrintLog` | stickers | signed-in: stickers.default | every signed-in role | `GetPrintJobLog`, `LogPrintJob` | `engines/failure_modes_test.go` |
| POST | `/api/v1/print/agent/payload` | `handleAgentPrintPayload` | stickers | signed-in: stickers.default | every signed-in role | `ListAgentPrinters`, `PrintKindForJob` +12 | `internal/server/request_envelope_test.go` +9 |

### `public/print-agent.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/print/agent/certificate` | `handleAgentCertificate` | stickers | signed-in: stickers.default | every signed-in role | `AgentCertificatePEM` | `engines/print_agent_test.go` |
| POST | `/api/v1/print/agent/sign` | `handleAgentSign` | stickers | signed-in: stickers.default | every signed-in role | `AgentSignRequest` | `engines/print_agent_test.go` |

### `public/print-check.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |

### `public/print-routing.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/print/agent/assignments` | `handleAgentPrinterChoices` | stickers | signed-in: stickers.default | every signed-in role | `PrinterChoices`, `ListAgentPrinters` +4 | `engines/data_healer_printer_name_test.go` +2 |
| POST | `/api/v1/print/agent/assignments` | `handleAgentPrinterChoices` | stickers | signed-in: stickers.default | every signed-in role | `PrinterChoices`, `ListAgentPrinters` +4 | `engines/data_healer_printer_name_test.go` +2 |

### `public/print-template-studio.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/print/catalog` | `handlePrintCatalog` |  | signed-in: doc.default | every signed-in role | `GetPrintCatalog` | **none** |
| GET | `/api/v1/print/document/{txn}/{id}` | `handlePrintDocument` |  | signed-in: doc.default | every signed-in role | `PrintTxnDoctype`, `PrintRecordData` +5 | `internal/server/location_scope_test.go` +4 |
| POST | `/api/v1/print/templates/{id}/versions/{version}` | `handlePrintTemplateVersionAction` |  | signed-in: doc.default | every signed-in role | `DecidePrintTemplateVersion`, `RestorePrintTemplateVersion` | `engines/gst_inclusive_grn_test.go` |
| GET | `/api/v1/print/templates/{id}/versions` | `handlePrintTemplateVersions` |  | signed-in: doc.default | every signed-in role | `ListPrintTemplateVersions` | `engines/gst_inclusive_grn_test.go` |

### `public/reason-picker.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/reason-codes` | `handleListReasonCodes` |  | signed-in: doc.default | every signed-in role | `ListReasonCodes`, `ReasonCodesRequired` +1 | `engines/import_migration_test.go` +11 |

### `public/shell-identity.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/branding/logo` | `handleBrandingLogo` |  | public: version.default | anyone | `GetBranding`, `BrandLogo` | `internal/server/ratelimit_test.go` +1 |
| GET | `/api/v1/branding` | `handleBranding` |  | public: version.default | anyone | `GetBranding` | `internal/server/ratelimit_test.go` +1 |
| GET | `/api/v1/version` | `handleVersion` |  | public: version.default | anyone | - | `internal/server/server_test.go` +1 |

### `public/shortcuts.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/doc-find` | `handleDocFind` |  | signed-in: doc.default | every signed-in role | - | `internal/server/doc_find_test.go` +1 |
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/inbox` | `handleTaskInbox` |  | signed-in: approval.default | every signed-in role | `RequireModules`, `ListTaskInbox` | `internal/server/mfa_tiers_test.go` +12 |
| GET | `/api/v1/reports/catalog` | `handleReportCatalog` | reports | signed-in: reports.default | every signed-in role | `ListModuleEntitlements`, `ListReportDefinitions` +2 | `internal/server/module_manifest_test.go` +11 |

### `public/sticker-engine.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |

### `public/sticker-studio.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |

### `public/store/store-crm.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/crm/customers/{id}/{part}` | `handleCRMCustomer` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `GetCRMCustomerPage`, `GetCRMTimeline` +7 | `engines/crm_consent_age_test.go` +5 |
| ANY | `/api/v1/crm/customers/{id}` | `handleCRMCustomer` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `GetCRMCustomerPage`, `GetCRMTimeline` +7 | `engines/crm_consent_age_test.go` +5 |
| GET | `/api/v1/crm/customers` | `handleCRMCustomers` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `SearchCRMCustomers` | `engines/crm_test.go` |
| ANY | `/api/v1/crm/holds` | `handleCRMHolds` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMHolds`, `RequestCRMHold` +2 | **none** |
| ANY | `/api/v1/crm/messages` | `handleCRMMessages` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMSends`, `RoleSeesContacts` +2 | `engines/crm_test.go` |
| ANY | `/api/v1/crm/tasks/{id}/{action}` | `handleCRMTasks` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMTasks`, `FinishCRMTask` +2 | **none** |
| ANY | `/api/v1/crm/tasks` | `handleCRMTasks` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMTasks`, `FinishCRMTask` +2 | **none** |
| ANY | `/api/v1/crm/templates` | `handleCRMTemplates` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMTemplates`, `ListCRMTemplateVersions` +4 | `engines/crm_test.go` |

### `public/store/store-earnings.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/store-app/earnings` | `handleStoreAppEarnings` |  | signed-in: store_app.default | every signed-in role | `IncentiveStatementForUser` | `internal/server/sales_incentives_test.go` |

### `public/store/store-floor.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/pos/held-bills` | `handleListHeldPOSBills` |  | signed-in: pos.default | every signed-in role | `ListHeldPOSBills` | `engines/till_cash_test.go` |
| POST | `/api/v1/pos/held-bills` | `handleHoldPOSBill` |  | signed-in: pos.default | every signed-in role | `HoldPOSBill` | `engines/till_cash_test.go` |
| POST | `/api/v1/store-app/orders` | `handleStoreAppOrder` | oms | signed-in: oms.default | every signed-in role | `StoreAppCreateOrder` | `engines/store_app_phone_pin_test.go` |

### `public/store/store-inspect.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/reason-codes` | `handleListReasonCodes` |  | signed-in: doc.default | every signed-in role | `ListReasonCodes`, `ReasonCodesRequired` +1 | `engines/import_migration_test.go` +11 |
| POST | `/api/v1/store-app/inspections/dispose` | `handleStoreAppInspectionDispose` | quality | signed-in: quality.default | every signed-in role | `StoreAppInspectionDispose` | **none** |
| POST | `/api/v1/store-app/inspections/result` | `handleStoreAppInspectionResult` | quality | signed-in: quality.default | every signed-in role | `StoreAppInspectionResult` | **none** |
| GET | `/api/v1/store-app/inspections` | `handleStoreAppInspections` | quality | signed-in: quality.default | every signed-in role | `StoreAppInspectionLots` | **none** |

### `public/store/store-stock.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/grn-steps/{id}/verify` | `handleGRNStepsVerify` | procurement | signed-in: procurement.default | every signed-in role | `GRNStepAllowed`, `VerifyGRNStep` | `internal/server/grn_steps_store_scope_test.go` +8 |
| GET | `/api/v1/store-app/counts` | `handleStoreAppCounts` | wms | signed-in: wms.default | every signed-in role | `StoreAppCountSessions`, `StoreAppSubmitCount` | `engines/store_app_phone_pin_test.go` |
| POST | `/api/v1/store-app/counts` | `handleStoreAppCounts` | wms | signed-in: wms.default | every signed-in role | `StoreAppCountSessions`, `StoreAppSubmitCount` | `engines/store_app_phone_pin_test.go` |
| GET | `/api/v1/store-app/labels` | `handleStoreAppLabels` | stickers | signed-in: stickers.default | every signed-in role | `StoreAppLabelRequests`, `StoreAppRequestLabels` | `engines/store_app_phone_pin_test.go` |
| POST | `/api/v1/store-app/labels` | `handleStoreAppLabels` | stickers | signed-in: stickers.default | every signed-in role | `StoreAppLabelRequests`, `StoreAppRequestLabels` | `engines/store_app_phone_pin_test.go` |
| GET | `/api/v1/store-app/receive/{kind}/{id}` | `handleStoreAppReceiveDocument` |  | signed-in: inventory.default | every signed-in role | `IsModuleEnabled`, `StoreAppReceiveDocument` | `engines/custom_orders_stage148_36_test.go` +4 |
| GET | `/api/v1/store-app/receive` | `handleStoreAppReceiveList` |  | signed-in: inventory.default | every signed-in role | `StoreAppReceiveList`, `IsModuleEnabled` | `engines/custom_orders_stage148_36_test.go` +4 |
| GET | `/api/v1/store-app/sources` | `handleStoreAppSources` | inventory | signed-in: inventory.default | every signed-in role | `StoreAppStockSources` | **none** |
| POST | `/api/v1/transfer/receive` | `handleReceiveTransferOrder` | inventory | signed-in: inventory.default | every signed-in role | `TransferOpenLines`, `ReceiveTransferOrderLines` | `engines/atomicity_commands_test.go` +7 |
| POST | `/api/v1/transfer/submit` | `handleSubmitTransferOrder` | inventory | signed-in: inventory.default | every signed-in role | `SubmitTransferOrderForApproval` | `engines/transfer_lifecycle_test.go` |

### `public/store/store-today.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/store-app/counts` | `handleStoreAppCounts` | wms | signed-in: wms.default | every signed-in role | `StoreAppCountSessions`, `StoreAppSubmitCount` | `engines/store_app_phone_pin_test.go` |
| POST | `/api/v1/store-app/counts` | `handleStoreAppCounts` | wms | signed-in: wms.default | every signed-in role | `StoreAppCountSessions`, `StoreAppSubmitCount` | `engines/store_app_phone_pin_test.go` |
| GET | `/api/v1/store-app/devices` | `handleStoreAppDevices` |  | signed-in: store_app.devices | every signed-in role | `ListStoreAppDevices`, `RegisterStoreAppDevice` | `internal/server/store_app_pin_session_test.go` +1 |
| POST | `/api/v1/store-app/devices` | `handleStoreAppDevices` |  | signed-in: store_app.devices | every signed-in role | `ListStoreAppDevices`, `RegisterStoreAppDevice` | `internal/server/store_app_pin_session_test.go` +1 |
| GET | `/api/v1/store-app/earnings` | `handleStoreAppEarnings` |  | signed-in: store_app.default | every signed-in role | `IncentiveStatementForUser` | `internal/server/sales_incentives_test.go` |
| GET | `/api/v1/store-app/inspections` | `handleStoreAppInspections` | quality | signed-in: quality.default | every signed-in role | `StoreAppInspectionLots` | **none** |
| GET | `/api/v1/store-app/item` | `handleStoreAppItem` |  | signed-in: availability.default | every signed-in role | `StoreAppLookup` | `internal/server/store_app_test.go` |
| GET | `/api/v1/store-app/labels` | `handleStoreAppLabels` | stickers | signed-in: stickers.default | every signed-in role | `StoreAppLabelRequests`, `StoreAppRequestLabels` | `engines/store_app_phone_pin_test.go` |
| POST | `/api/v1/store-app/labels` | `handleStoreAppLabels` | stickers | signed-in: stickers.default | every signed-in role | `StoreAppLabelRequests`, `StoreAppRequestLabels` | `engines/store_app_phone_pin_test.go` |
| GET | `/api/v1/store-app/low-stock` | `handleStoreAppLowStock` | inventory | signed-in: availability.default | every signed-in role | `StoreAppLowStock` | **none** |
| POST | `/api/v1/store-app/orders` | `handleStoreAppOrder` | oms | signed-in: oms.default | every signed-in role | `StoreAppCreateOrder` | `engines/store_app_phone_pin_test.go` |
| GET | `/api/v1/store-app/pin` | `handleStoreAppPIN` |  | signed-in: store_app.default | every signed-in role | `StoreAppPINStatus`, `SetStoreAppPIN` | `internal/server/store_app_pin_session_test.go` +1 |
| POST | `/api/v1/store-app/pin` | `handleStoreAppPIN` |  | signed-in: store_app.default | every signed-in role | `StoreAppPINStatus`, `SetStoreAppPIN` | `internal/server/store_app_pin_session_test.go` +1 |
| GET | `/api/v1/store-app/push` | `handleStoreAppPush` |  | signed-in: store_app.default | every signed-in role | `GetWebPushSubscription`, `SaveWebPushSubscription` | `engines/web_push_test.go` |
| POST | `/api/v1/store-app/push` | `handleStoreAppPush` |  | signed-in: store_app.default | every signed-in role | `GetWebPushSubscription`, `SaveWebPushSubscription` | `engines/web_push_test.go` |
| GET | `/api/v1/store-app/receive` | `handleStoreAppReceiveList` |  | signed-in: inventory.default | every signed-in role | `StoreAppReceiveList`, `IsModuleEnabled` | `engines/custom_orders_stage148_36_test.go` +4 |
| GET | `/api/v1/store-app/sources` | `handleStoreAppSources` | inventory | signed-in: inventory.default | every signed-in role | `StoreAppStockSources` | **none** |
| GET | `/api/v1/store-app/today` | `handleStoreAppToday` | sales | signed-in: store_app.default | every signed-in role | `StoreAppManagerRole`, `StoreAppTodayForUser` | `engines/store_app_phone_pin_test.go` |

### `public/store/store.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/approval/decide` | `handleDecideApproval` |  | signed-in: approval.default | every signed-in role | `DecideApproval`, `FinishApprovedDocument` +3 | `internal/server/admin_password_reset_test.go` +73 |
| POST | `/api/v1/auth/logout` | `handleLogout` |  | signed-in: auth.default | every signed-in role | `ParseToken`, `EndUserSession` +1 | `internal/server/auth_logout_test.go` +8 |
| POST | `/api/v1/auth/mfa/verify` | `handleMFAVerify` |  | signed-in: auth.default | every signed-in role | `GetUserMFAStatus`, `VerifyTOTPCode` +8 | `internal/server/login_abuse_test.go` +13 |
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| GET | `/api/v1/inbox` | `handleTaskInbox` |  | signed-in: approval.default | every signed-in role | `RequireModules`, `ListTaskInbox` | `internal/server/mfa_tiers_test.go` +12 |
| GET | `/api/v1/items/describe` | `handleDescribeItems` |  | signed-in: availability.default | every signed-in role | `DescribeItems`, `HiddenFieldsForRole` | `internal/server/handlers_item_search_test.go` +1 |
| POST | `/api/v1/login` | `handleLogin` |  | public: login.default | anyone | `IsSandboxExpired`, `TenantIsOperational` +14 | `internal/server/auth_test.go` +36 |
| GET | `/api/v1/me/modules` | `handleMyModules` |  | signed-in: me.default | every signed-in role | `ListModuleEntitlements`, `ResolveSoleProductPackage` +1 | `internal/server/screen_burst_test.go` +4 |
| GET | `/api/v1/me/stores` | `handleMyStores` |  | signed-in: me.default | every signed-in role | `ResolveLiveUserState`, `StoresFor` | `internal/server/screen_burst_test.go` +6 |
| POST | `/api/v1/me/working-store` | `handleSwitchWorkingStore` |  | signed-in: me.default | every signed-in role | `SwitchWorkingStore`, `ResolveLiveUserState` +2 | `internal/server/sign_in_test.go` +13 |
| GET | `/api/v1/me` | `handleGetProfile` |  | signed-in: me.default | every signed-in role | `CompanyDisplayName`, `GetSettingBool` +1 | `internal/server/admin_password_reset_test.go` +13 |
| PUT | `/api/v1/me` | `handleUpdateProfile` |  | signed-in: me.default | every signed-in role | `SendRecoveryEmailChangedNotice` | `internal/server/admin_password_reset_test.go` +4 |
| POST | `/api/v1/store-app/device/check` | `handleStoreAppDeviceCheck` |  | public: login.default | anyone | `StoreAppDeviceForToken` | `internal/server/store_app_pin_session_test.go` |
| POST | `/api/v1/store-app/devices/{id}/remove` | `handleStoreAppDeviceRemove` |  | signed-in: store_app.devices | every signed-in role | `RemoveStoreAppDevice` | `engines/store_app_phone_pin_test.go` |
| GET | `/api/v1/store-app/devices` | `handleStoreAppDevices` |  | signed-in: store_app.devices | every signed-in role | `ListStoreAppDevices`, `RegisterStoreAppDevice` | `internal/server/store_app_pin_session_test.go` +1 |
| POST | `/api/v1/store-app/devices` | `handleStoreAppDevices` |  | signed-in: store_app.devices | every signed-in role | `ListStoreAppDevices`, `RegisterStoreAppDevice` | `internal/server/store_app_pin_session_test.go` +1 |
| GET | `/api/v1/store-app/earnings` | `handleStoreAppEarnings` |  | signed-in: store_app.default | every signed-in role | `IncentiveStatementForUser` | `internal/server/sales_incentives_test.go` |
| GET | `/api/v1/store-app/inspections` | `handleStoreAppInspections` | quality | signed-in: quality.default | every signed-in role | `StoreAppInspectionLots` | **none** |
| GET | `/api/v1/store-app/item` | `handleStoreAppItem` |  | signed-in: availability.default | every signed-in role | `StoreAppLookup` | `internal/server/store_app_test.go` |
| POST | `/api/v1/store-app/pin/login` | `handleStoreAppPINLogin` |  | public: login.default | anyone | `IsSandboxExpired`, `TenantIsOperational` +1 | `internal/server/store_app_pin_session_test.go` +5 |
| POST | `/api/v1/store-app/pin/remove` | `handleStoreAppPINRemove` |  | signed-in: store_app.default | every signed-in role | `ClearStoreAppPIN` | **none** |
| GET | `/api/v1/store-app/pin` | `handleStoreAppPIN` |  | signed-in: store_app.default | every signed-in role | `StoreAppPINStatus`, `SetStoreAppPIN` | `internal/server/store_app_pin_session_test.go` +1 |
| POST | `/api/v1/store-app/pin` | `handleStoreAppPIN` |  | signed-in: store_app.default | every signed-in role | `StoreAppPINStatus`, `SetStoreAppPIN` | `internal/server/store_app_pin_session_test.go` +1 |
| GET | `/api/v1/store-app/push/key` | `handleStoreAppPushKey` |  | signed-in: store_app.default | every signed-in role | `WebPushPublicKey` | **none** |
| POST | `/api/v1/store-app/push/off` | `handleStoreAppPushOff` |  | signed-in: store_app.default | every signed-in role | `DeleteWebPushSubscription` | **none** |
| GET | `/api/v1/store-app/push` | `handleStoreAppPush` |  | signed-in: store_app.default | every signed-in role | `GetWebPushSubscription`, `SaveWebPushSubscription` | `engines/web_push_test.go` |
| POST | `/api/v1/store-app/push` | `handleStoreAppPush` |  | signed-in: store_app.default | every signed-in role | `GetWebPushSubscription`, `SaveWebPushSubscription` | `engines/web_push_test.go` |

### `public/task-progress.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/me/tasks/{id}/cancel` | `handleCancelMyTask` |  | signed-in: me.default | every signed-in role | `CancelMyJob`, `CancelReportExportJob` | `engines/export_links_test.go` +1 |
| GET | `/api/v1/me/tasks` | `handleMyTasks` |  | signed-in: me.default | every signed-in role | `ListMyTasks` | `engines/jobs_my_tasks_test.go` |
| GET | `/api/v1/reports/export/{id}` | `handleGetReportExport` | reports | signed-in: reports.default | every signed-in role | `ReportExportJobVisible`, `GetReportExportJob` +1 | `internal/server/mfa_tiers_test.go` +8 |

### `public/trade-docs.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/print/document/{txn}/{id}/log` | `handlePrintDocumentLog` |  | signed-in: doc.default | every signed-in role | `PrintTxnDoctype`, `PrintRecordData` +1 | `internal/server/location_scope_test.go` +3 |
| POST | `/api/v1/print/document/{txn}/{id}/reprint-request` | `handleRequestReprint` |  | signed-in: doc.default | every signed-in role | `PrintTxnDoctype`, `PrintRecordData` +1 | `internal/server/location_scope_test.go` +2 |
| POST | `/api/v1/print/document/{txn}/{id}/send` | `handlePrintDocumentSend` |  | signed-in: doc.default | every signed-in role | `PrintTxnDoctype`, `PrintRecordData` +3 | `engines/channel_shipping_test.go` +13 |
| GET | `/api/v1/print/document/{txn}/{id}` | `handlePrintDocument` |  | signed-in: doc.default | every signed-in role | `PrintTxnDoctype`, `PrintRecordData` +5 | `internal/server/location_scope_test.go` +4 |
| POST | `/api/v1/procurement/purchase-order/{id}/cancel` | `handlePOCancel` | procurement | signed-in: procurement.default | every signed-in role | `CancelPurchaseOrder` | `engines/po_auto_cancel_test.go` |
| GET | `/api/v1/procurement/purchase-order/{id}/excel` | `handleVendorPOExcel` | procurement | signed-in: procurement.default | every signed-in role | `PrintRecordData`, `PrintTxnDoctype` +1 | `engines/print_generic_test.go` |
| GET | `/api/v1/procurement/purchase-order/{id}/images` | `handleGetPOImages` | procurement | signed-in: procurement.default | every signed-in role | `GetPOImages` | `engines/image_drive_test.go` |
| POST | `/api/v1/procurement/purchase-order/{id}/images` | `handleUploadPOImage` | procurement | signed-in: procurement.default | every signed-in role | `SavePOImage` | `engines/image_drive_test.go` |
| GET | `/api/v1/procurement/purchase-order/{id}/print` | `handlePrintPurchaseOrder` | procurement | signed-in: procurement.default | every signed-in role | `PrintRecordData`, `PrintTxnDoctype` +1 | `internal/server/location_scope_test.go` +2 |
| GET | `/api/v1/procurement/purchase-order/{id}/reconciliation` | `handlePOReconciliation` | procurement | signed-in: procurement.default | every signed-in role | `PurchaseOrderReconciliation` | `engines/po_line_control_test.go` +3 |
| POST | `/api/v1/procurement/purchase-order/{id}/send` | `handleSendPurchaseOrder` | procurement | signed-in: procurement.default | every signed-in role | `MarkPurchaseOrderSent` | `engines/procurement_day_limits_test.go` |
| POST | `/api/v1/procurement/purchase-order/{id}/short-close` | `handlePOShortClose` | procurement | signed-in: procurement.default | every signed-in role | `ShortClosePurchaseOrder` | `engines/po_partial_receipt_test.go` +1 |
| GET | `/api/v1/procurement/purchase-order/{id}/vendor-link` | `handleVendorLinkState` | procurement | signed-in: procurement.default | every signed-in role | `VendorLinkPOData`, `LocationOutOfScope` +2 | `engines/scope_policy_test.go` +1 |
| POST | `/api/v1/procurement/purchase-order/{id}/vendor-link` | `handleVendorLinkCreate` | procurement | signed-in: procurement.default | every signed-in role | `VendorLinkPOData`, `LocationOutOfScope` +2 | `engines/scope_policy_test.go` +1 |

### `public/txn-screen.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/stock-locations/txn-header` | `handleStockTxnHeader` |  | signed-in: inventory.default | every signed-in role | `UserStoreAccess`, `ValidateUserMayWorkAt` +1 | `engines/stock_from_to_test.go` +1 |

### `public/unusual-check.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/unusual-values/check` | `handleDocUnusualCheck` |  | signed-in: doc.default | every signed-in role | `UnusualCheckDoctype`, `CheckUnusualValues` | `internal/server/handlers_doc_unusual_test.go` +1 |

### `public/view-addons.js`

Screens: Add-ons (`#/view/addons`; help: Add-ons, verified 2026-12-01).  
Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/addons` | `handleListAddons` |  | admin: admin.api-credentials | Super Admin, Admin | `ListAddons` | **none** |
| POST | `/api/v1/addons` | `handleRequestAddon` |  | admin: admin.api-credentials | Super Admin, Admin | `RequestAddon` | `engines/addons_test.go` |

### `public/view-admin.js`

Screens: Prefix Configurations (`#/view/prefix-configs`; help: Settings and configuration, verified 2026-11-16; A day as an administrator, verified 2026-11-24), Approval Rules (`#/view/approval-rules`; help: Security, Roles & Approvals, verified 2026-11-15; A day as an administrator, verified 2026-11-24), Dynamic Labels (`#/view/dynamic-labels`; help: Settings and configuration, verified 2026-11-16; A day as an administrator, verified 2026-11-24), Extension Hooks (`#/view/extension-hooks`; help: Settings and configuration, verified 2026-11-16; A day as an administrator, verified 2026-11-24), API access (`#/view/api-access`; help: Settings and configuration, verified 2026-11-16; Actions, reports and webhooks through the API, verified 2026-12-11; Authenticating against the public API, verified 2026-11-16; Reading and writing records through the API, verified 2026-11-16), Extension Hook Log (`#/view/extension-hook-log`; help: Settings and configuration, verified 2026-11-16; A day as an administrator, verified 2026-11-24), Integration Logs (`#/view/audit-logs`; help: Security, Roles & Approvals, verified 2026-11-15; A day as an administrator, verified 2026-11-24), Configuration (`#/view/configuration`; help: Your first sign-in, verified 2026-11-14; CRM & Loyalty, verified 2026-11-15; Finance & Tax, verified 2026-11-15; Product Information Management, verified 2026-12-03; Point of Sale, verified 2026-11-16; Procurement, verified 2026-12-03; Settings and configuration, verified 2026-11-16; Country codes and phone number rules, verified 2026-09-10; A day as an administrator, verified 2026-11-24), System Status (`#/view/system-status`; help: Backup & Restore, verified 2026-12-03; Incident Response & Alerting, verified 2026-12-03; Settings and configuration, verified 2026-11-16; A day as an administrator, verified 2026-11-24), Tenant Entitlements (`#/view/tenant-entitlements`; help: Control Panel and Data Console (platform operators), verified 2026-10-18; A day as an administrator, verified 2026-11-24), Tenant Usage (`#/view/tenant-usage`; help: Control Panel and Data Console (platform operators), verified 2026-10-18; A day as an administrator, verified 2026-11-24), Data Console (`#/view/platform-console`; help: Control Panel and Data Console (platform operators), verified 2026-10-18).  
Owners: M01, M30. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/admin/extension/hooks/{id}/log` | `handleGetExtensionHookLog` |  | admin: admin.extension | Super Admin | `IsSuperAdmin`, `GetExtensionHookLog` | `engines/admin_role_test.go` +1 |
| DELETE | `/api/v1/admin/extension/hooks/{id}` | `handleDeleteExtensionHook` |  | admin: admin.extension | Super Admin | `IsSuperAdmin`, `DeleteExtensionHook` | `engines/admin_role_test.go` +2 |
| GET | `/api/v1/admin/extension/hooks` | `handleListExtensionHooks` |  | admin: admin.extension | Super Admin | `IsSuperAdmin`, `ListExtensionHooks` | `engines/admin_role_test.go` +2 |
| POST | `/api/v1/admin/extension/hooks` | `handleCreateExtensionHook` |  | admin: admin.extension | Super Admin | `IsSuperAdmin`, `RegisterExtensionHook` | `engines/admin_role_test.go` +2 |
| POST | `/api/v1/admin/extension/token` | `handleIssueExtensionToken` |  | admin: admin.extension | Super Admin | `IsSuperAdmin`, `SignExtensionToken` | `engines/admin_role_test.go` +2 |
| GET | `/api/v1/admin/industries` | `handleGetIndustries` |  | admin: admin.industries | Super Admin, Admin, Setup Operator | `LibraryIndustries`, `LibraryIndustryForProfile` | `engines/attribute_library_test.go` |
| GET | `/api/v1/admin/industry/lock` | `handleGetIndustryLock` |  | admin: admin.industry | Super Admin, Admin, Setup Operator | `RoleHasCapability`, `GetIndustryLock` | `internal/server/industry_lock_test.go` +3 |
| POST | `/api/v1/admin/industry` | `handleSwitchIndustry` |  | admin: admin.industry | Super Admin, Admin, Setup Operator | `RoleHasCapability`, `GetIndustryLock` +1 | `internal/server/industry_lock_test.go` +4 |
| GET | `/api/v1/admin/packages` | `handleListProductPackages` |  | admin: admin.packages | Super Admin | `IsSuperAdmin`, `ListProductPackages` | `engines/admin_role_test.go` +2 |
| GET | `/api/v1/admin/roles` | `handleListRoles` |  | admin: admin.roles | Super Admin, Admin | - | `internal/server/setup_operator_test.go` +1 |
| POST | `/api/v1/admin/roles` | `handleCreateRole` |  | admin: admin.roles | Super Admin, Admin | `RoleTemplateFor`, `ApplyRoleTemplateMigration` | `internal/server/setup_operator_test.go` +6 |
| GET | `/api/v1/admin/settings` | `handleGetSettings` |  | admin: admin.settings | Super Admin, Admin, Setup Operator | `RoleHasCapability`, `ListSettingsWithValues` +1 | `internal/server/security_read_only_test.go` +5 |
| PUT | `/api/v1/admin/settings` | `handleUpdateSettings` |  | admin: admin.settings | Super Admin, Admin, Setup Operator | `RoleHasCapability`, `SettingIsAdminOnly` +2 | `internal/server/security_read_only_test.go` +155 |
| GET | `/api/v1/admin/tenant-usage` | `handleTenantUsage` |  | admin: admin.tenant-usage | Super Admin | `GetSettingInt`, `NotSupportUserSQL` | `internal/server/platform_lockdown_test.go` +7 |
| POST | `/api/v1/admin/tenant/module-entitlement` | `handleSetModuleEntitlement` |  | admin: admin.tenant | Super Admin | `SetModuleEntitlement` | `internal/server/platform_lockdown_test.go` +12 |
| GET | `/api/v1/admin/tenant/module-entitlements` | `handleGetModuleEntitlements` |  | admin: admin.tenant | Super Admin | `IsSuperAdmin`, `ListModuleEntitlements` | `internal/server/platform_lockdown_test.go` +4 |
| POST | `/api/v1/admin/tenant/package/impact` | `handlePackageImpact` |  | admin: admin.tenant | Super Admin | `ImpactOfPackages` | `engines/saas_subscription_test.go` |
| POST | `/api/v1/admin/tenant/package` | `handleSetTenantPackage` |  | admin: admin.tenant | Super Admin | `TransitionTenantPackages`, `ListModuleEntitlements` | `internal/server/package_selection_test.go` +5 |
| POST | `/api/v1/admin/tenant/provision` | `handleProvisionTenant` |  | admin: admin.tenant | Super Admin | `ProvisionTenantSchema`, `ApplyPackageSelection` +1 | `internal/server/platform_lockdown_test.go` +188 |
| GET | `/api/v1/admin/tenants` | `handleListTenants` |  | admin: admin.tenants | Super Admin | - | `internal/server/platform_lockdown_test.go` |
| ANY | `/api/v1/approval/rules` | `handleApprovalRules` |  | signed-in: approval.default | every signed-in role | `GetApprovalRules`, `UpsertApprovalRule` +1 | `engines/asset_cwip_test.go` +6 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/integration/logs` | `handleGetIntegrationLogs` |  | signed-in: integration.default | every signed-in role | `GetIntegrationLogs` | `engines/engines_test.go` |
| POST | `/api/v1/integration/retry` | `handleRetryIntegrationEvent` |  | signed-in: integration.default | every signed-in role | `RetryIntegrationEvent` | `engines/engines_test.go` |
| POST | `/api/v1/integrations/credentials/disconnect` | `handleConnectorDisconnect` |  | admin: admin.integrations | Super Admin, Admin | `DisconnectConnectorCredentialContext` | `engines/connector_disconnect_test.go` |
| POST | `/api/v1/jobs/{id}/cancel` | `handleCancelJob` |  | signed-in: jobs.manage | Super Admin, Admin, Administrator | `CancelJob` | `engines/jobrunner_test.go` |
| POST | `/api/v1/jobs/{id}/retry` | `handleRetryJob` |  | signed-in: jobs.manage | Super Admin, Admin, Administrator | `ReplayJob` | `engines/environment_test.go` +1 |
| GET | `/api/v1/jobs` | `handleListJobs` |  | signed-in: jobs.view | Super Admin, Admin, Administrator, Auditor | `ListJobs` | `internal/server/tenant_harness_test.go` +2 |
| ANY | `/api/v1/labels` | `handleLabels` |  | signed-in: labels.default | every signed-in role | `GetLabels`, `SaveLabel` +3 | `internal/server/screen_burst_test.go` +2 |
| ANY | `/api/v1/logs/audit` | `handleAuditLogs` |  | signed-in: audit.logs | Super Admin, Admin, Administrator, Auditor | `GetSettingInt` | `internal/server/platform_support_test.go` +9 |
| POST | `/api/v1/logs/system/resolve` | `handleResolveSystemFault` |  | admin: admin.patch | Super Admin | `ResolveSystemFault` | `internal/server/system_faults_test.go` |
| ANY | `/api/v1/logs/system` | `handleSystemLogs` |  | signed-in: system.logs | Super Admin, Administrator, Auditor | `ListSystemFaults` | `internal/server/platform_support_test.go` +2 |
| GET | `/api/v1/ops/alerting-status` | `handleAlertingStatus` |  | signed-in: ops.default | every signed-in role | `IsSuperAdmin`, `OpsAlertDeliveryStatus` | `engines/admin_role_test.go` +2 |
| GET | `/api/v1/ops/backup-status` | `handleBackupStatus` |  | signed-in: ops.default | every signed-in role | `IsSuperAdmin` | `internal/server/handlers_ops_status_test.go` +2 |
| GET | `/api/v1/ops/deployment-status` | `handleDeploymentStatus` |  | signed-in: ops.default | every signed-in role | `IsSuperAdmin` | `engines/admin_role_test.go` +1 |
| GET | `/api/v1/pinelabs/credentials` | `handleGetPineLabsCredentials` |  | signed-in: pinelabs.default | every signed-in role | `GetPineLabsCredentials` | `internal/server/credentials_test.go` +1 |
| POST | `/api/v1/pinelabs/credentials` | `handlePineLabsCredentials` |  | signed-in: pinelabs.default | every signed-in role | `SavePineLabsCredentialBy` | `internal/server/credentials_test.go` +1 |
| GET | `/api/v1/platform/me` | `handlePlatformMe` |  | admin: platform.console | Super Admin | - | **none** |
| POST | `/api/v1/platform/tenants/{tenant}/attribute-library/rules` | `handleApplyCategoryRules` |  | admin: platform.console | Super Admin | `PlatformTenants`, `ImportCategoryRules` | `engines/pim_category_rules_test.go` |
| GET | `/api/v1/platform/tenants/{tenant}/attribute-library` | `handleAttributeLibrary` |  | admin: platform.console | Super Admin | `PlatformTenants`, `AttributeLibraryForTenant` | **none** |
| POST | `/api/v1/platform/tenants/{tenant}/attribute-library` | `handleApplyAttributeLibrary` |  | admin: platform.console | Super Admin | `PlatformTenants`, `ApplyAttributeLibrary` | `engines/pim_attribute_governance_test.go` |
| POST | `/api/v1/platform/tenants/{tenant}/open` | `handleControlPanelOpenTenant` |  | admin: platform.console | Super Admin | `PlatformTenants`, `TenantIsOperational` +2 | `internal/server/platform_support_test.go` +3 |
| POST | `/api/v1/platform/tenants/{tenant}/query-plan` | `handleControlPanelQueryPlan` |  | admin: platform.console | Super Admin | `PlatformTenants`, `ExplainStatement` +1 | `engines/query_explain_test.go` +1 |
| GET | `/api/v1/platform/tenants/{tenant}/query-schema` | `handleControlPanelQuerySchema` |  | admin: platform.console | Super Admin | `PlatformTenants`, `QuerySchema` | `engines/query_explain_test.go` |
| POST | `/api/v1/platform/tenants/{tenant}/records/{doctype}/{id}` | `handlePlatformUpdateRecord` |  | admin: platform.console | Super Admin | `PlatformTenants`, `PlatformUpdateRecord` | `engines/platform_console_test.go` |
| GET | `/api/v1/platform/tenants/{tenant}/records/{doctype}` | `handlePlatformRecords` |  | admin: platform.console | Super Admin | `PlatformTenants`, `PlatformRecords` | `engines/platform_console_test.go` |
| GET | `/api/v1/platform/tenants/{tenant}/records` | `handlePlatformRecordTypes` |  | admin: platform.console | Super Admin | `PlatformTenants`, `PlatformRecordTypes` | `engines/platform_console_test.go` |
| POST | `/api/v1/platform/tenants/{tenant}/status` | `handleControlPanelTenantStatus` |  | admin: platform.console | Super Admin | `SuspendTenant`, `ResumeTenant` +1 | `internal/server/control_panel_pause_resume_test.go` +8 |
| POST | `/api/v1/platform/tenants/{tenant}/tables/{table}/row` | `handlePlatformUpdateRow` |  | admin: platform.console | Super Admin | `PlatformTenants`, `PlatformUpdateRow` | `engines/platform_console_test.go` |
| GET | `/api/v1/platform/tenants/{tenant}/tables/{table}` | `handlePlatformRows` |  | admin: platform.console | Super Admin | `PlatformTenants`, `PlatformRows` | `engines/platform_console_test.go` |
| GET | `/api/v1/platform/tenants/{tenant}/tables` | `handlePlatformTables` |  | admin: platform.console | Super Admin | `PlatformTenants`, `PlatformTables` | **none** |
| POST | `/api/v1/platform/tenants/{tenant}/trial` | `handleControlPanelTenantTrial` |  | admin: platform.console | Super Admin | `SetTenantTrial` | `internal/server/control_panel_pause_resume_test.go` +2 |
| GET | `/api/v1/platform/tenants` | `handlePlatformTenants` |  | admin: platform.console | Super Admin | `PlatformTenants` | **none** |
| ANY | `/api/v1/prefix` | `handlePrefix` |  | signed-in: prefix.default | every signed-in role | `ListNumberSeries`, `SaveNumberSeries` | `engines/number_series_deleted_store_test.go` +2 |
| GET | `/api/v1/razorpay/credentials` | `handleGetRazorpayCredentials` |  | admin: admin.integrations | Super Admin, Admin | `GetRazorpayCredentials` | `engines/finance_payment_links_test.go` |
| POST | `/api/v1/razorpay/credentials` | `handleRazorpayCredentials` |  | admin: admin.integrations | Super Admin, Admin | `SaveRazorpayCredential` | `engines/finance_payment_links_test.go` +1 |
| GET | `/api/v1/setup/path/{step}/history` | `handleSetupStepHistory` |  | signed-in: setup.default | every signed-in role | `ListSetupStepHistory` | `engines/setup_step_history_test.go` |
| POST | `/api/v1/setup/path/{step}/note` | `handleSetupStepNote` |  | admin: admin.setup-path | Super Admin, Admin | `AddSetupStepNote` | `engines/setup_step_history_test.go` |
| GET | `/api/v1/setup/path` | `handleSetupPath` |  | signed-in: setup.default | every signed-in role | `GetSetupPathAs`, `RoleHasCapability` +1 | `internal/server/handlers_setup_path_test.go` +4 |
| GET | `/api/v1/unicommerce/credentials` | `handleGetUnicommerceCredentials` | oms | signed-in: oms.default | every signed-in role | `GetUnicommerceCredentials` | `internal/server/credentials_test.go` +1 |
| POST | `/api/v1/unicommerce/credentials` | `handleUnicommerceCredentials` | oms | signed-in: oms.default | every signed-in role | `SaveUnicommerceCredentialBy` | `internal/server/credentials_test.go` +1 |

### `public/view-ai-access.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/admin/ai-access/clients` | `handleListAIAccessClients` | ai_access | admin: admin.api-credentials | Super Admin, Admin | `ListAIAccessClients` | `internal/server/ai_access_fixa_test.go` +1 |
| POST | `/api/v1/admin/ai-access/clients` | `handleIssueAIAccessClient` | ai_access | admin: admin.api-credentials | Super Admin, Admin | `IssueAIAccessClient` | `internal/server/ai_access_fixa_test.go` +1 |
| DELETE | `/api/v1/admin/api-credentials/{id}` | `handleRevokeAPICredential` |  | admin: admin.api-credentials | Super Admin, Admin | `RevokeAPICredential` | `internal/server/ai_access_stage148_37_test.go` +4 |
| GET | `/api/v1/admin/users` | `handleListUsers` |  | admin: admin.users | Super Admin, Admin | `NotSupportUserSQL` | `internal/server/bld020_boundary_matrix_test.go` +3 |
| POST | `/api/v1/admin/users` | `handleCreateUser` |  | admin: admin.users | Super Admin, Admin | `IsSuperAdmin`, `IsPlatformTenant` +8 | `internal/server/bld020_boundary_matrix_test.go` +16 |

### `public/view-ai-drafts.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/orders/assistant-drafts` | `handleListAssistantDrafts` | ai_access | signed-in: ai_access.default | every signed-in role | `ListAssistantDrafts` | `internal/server/ai_access_fixa_test.go` +2 |
| POST | `/api/v1/orders/{id}/submit-assistant-draft` | `handleSubmitAssistantDraft` | ai_access | signed-in: ai_access.default | every signed-in role | `SubmitAssistantDraft` | `internal/server/ai_access_stage148_37_test.go` |

### `public/view-api-access-detail.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/api-access/attention` | `handleAPIAccessAttention` |  | admin: api.share | Super Admin, Admin | `APIKeyAttentionList` | `internal/server/api_access_wave2_test.go` +1 |
| GET | `/api/v1/api-access/keys/{id}/activity` | `handleAPIAccessActivity` |  | admin: api.share | Super Admin, Admin | `GetAPIKey`, `ListPublicAPITraffic` | `engines/public_api_runtime_test.go` |
| POST | `/api/v1/api-access/keys/{id}/fix` | `handleAPIAccessFix` |  | admin: api.share | Super Admin, Admin | `GetAPIKey`, `FixAPIKey` | **none** |
| PUT | `/api/v1/api-access/keys/{id}/limits` | `handleAPIAccessSetLimits` |  | admin: api.share | Super Admin, Admin | `GetAPIKey`, `SetPublicAPICredentialLimits` | **none** |
| PUT | `/api/v1/api-access/keys/{id}/modules` | `handleAPIAccessUpdateModules` |  | admin: api.share | Super Admin, Admin | `GetAPIKey`, `UpdateAPIKeyModules` | `engines/addons_test.go` |
| GET | `/api/v1/api-access/keys/{id}/openapi.json` | `handleAPIAccessKeyOpenAPI` |  | admin: api.share | Super Admin, Admin | `GetAPIKey`, `APIAccessModules` +3 | `engines/admin_role_test.go` +9 |
| GET | `/api/v1/api-access/keys/{id}/openapi.pdf` | `handleAPIAccessKeyOpenAPIPDF` |  | admin: api.share | Super Admin, Admin | `GetAPIKey`, `APIAccessModules` | `engines/api_access_test.go` |
| GET | `/api/v1/api-access/keys/{id}/postman.json` | `handleAPIAccessKeyPostman` |  | admin: api.share | Super Admin, Admin | `GetAPIKey`, `APIAccessModules` +3 | `engines/admin_role_test.go` +9 |
| POST | `/api/v1/api-access/keys/{id}/rotate` | `handleAPIAccessRotateKey` |  | admin: api.share | Super Admin, Admin | `GetAPIKey`, `ParseAPIOverlap` +1 | `engines/addons_test.go` +1 |
| DELETE | `/api/v1/api-access/keys/{id}/share-docs` | `handleAPIAccessShareDocsWithdraw` |  | admin: api.share | Super Admin, Admin | `GetAPIKey`, `WithdrawShareDocs` | `engines/api_access_wave2_test.go` |
| GET | `/api/v1/api-access/keys/{id}/share-docs` | `handleAPIAccessShareDocsGet` |  | admin: api.share | Super Admin, Admin | `GetAPIKey`, `ShareDocsExpiry` | **none** |
| POST | `/api/v1/api-access/keys/{id}/share-docs` | `handleAPIAccessShareDocsCreate` |  | admin: api.share | Super Admin, Admin | `GetAPIKey`, `SetShareDocs` | `engines/api_access_wave2_test.go` |
| POST | `/api/v1/api-access/keys/{id}/take-over` | `handleAPIAccessTakeOver` |  | admin: api.share | Super Admin, Admin | `GetAPIKey`, `TakeOverAPIKey` | **none** |
| POST | `/api/v1/api-access/keys/{id}/webhooks/deliveries/{d}/resend` | `handleAPIAccessWebhookResend` |  | admin: api.share | Super Admin, Admin | `GetAPIKey`, `ResendKeyWebhookDelivery` | **none** |
| GET | `/api/v1/api-access/keys/{id}/webhooks/deliveries` | `handleAPIAccessWebhookDeliveries` |  | admin: api.share | Super Admin, Admin | `GetAPIKey`, `ListKeyWebhookDeliveries` | `engines/api_access_e2e_test.go` |
| DELETE | `/api/v1/api-access/keys/{id}/webhooks/{sub}` | `handleAPIAccessWebhooksDelete` |  | admin: api.share | Super Admin, Admin | `GetAPIKey`, `DeleteKeyWebhook` | `engines/addons_test.go` |
| GET | `/api/v1/api-access/keys/{id}/webhooks` | `handleAPIAccessWebhooksList` |  | admin: api.share | Super Admin, Admin | `GetAPIKey`, `ListKeyWebhooks` | **none** |
| POST | `/api/v1/api-access/keys/{id}/webhooks` | `handleAPIAccessWebhooksCreate` |  | admin: api.share | Super Admin, Admin | `GetAPIKey`, `CreateKeyWebhook` | `engines/api_access_e2e_test.go` +1 |
| DELETE | `/api/v1/api-access/keys/{id}` | `handleAPIAccessRevokeKey` |  | admin: api.share | Super Admin, Admin | `GetAPIKey`, `RevokeAPICredential` | `internal/server/api_access_contract_test.go` +7 |
| GET | `/api/v1/api-access/keys/{id}` | `handleAPIAccessGetKey` |  | admin: api.share | Super Admin, Admin | `GetAPIKey` | `internal/server/api_access_contract_test.go` +3 |
| GET | `/api/v1/api-access/keys` | `handleAPIAccessListKeys` |  | admin: api.share | Super Admin, Admin | `ListAPIKeys` | `internal/server/api_access_contract_test.go` +4 |
| POST | `/api/v1/api-access/keys` | `handleAPIAccessCreateKey` |  | admin: api.share | Super Admin, Admin | `CreateAPIKey` | `internal/server/api_access_contract_test.go` +6 |
| GET | `/api/v1/api-access/modules` | `handleAPIAccessModules` |  | admin: api.share | Super Admin, Admin | `APIAccessModules` | `internal/server/api_access_contract_test.go` +2 |
| GET | `/api/v1/api-access/openapi.json` | `handleAPIAccessOpenAPI` |  | admin: api.share | Super Admin, Admin | `APIAccessModules`, `ListReportDefinitions` +2 | `internal/server/api_access_wave2_test.go` +10 |
| GET | `/api/v1/api-access/openapi.pdf` | `handleAPIAccessOpenAPIPDF` |  | admin: api.share | Super Admin, Admin | `APIAccessModules` | `internal/server/api_access_contract_test.go` +1 |

### `public/view-api-access.js`

Owners: M28. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |

### `public/view-ask-words.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| DELETE | `/api/v1/reports/ask/words/{word}` | `handleDeleteAskWord` | reports | admin: reports.ask_words | Super Admin, Admin | `DeleteAskWord` | `engines/report_ask_words_test.go` |
| GET | `/api/v1/reports/ask/words` | `handleListAskWords` | reports | admin: reports.ask_words | Super Admin, Admin | `ListAskWords` | `engines/report_ask_words_test.go` |
| POST | `/api/v1/reports/ask/words` | `handleSaveAskWord` | reports | admin: reports.ask_words | Super Admin, Admin | `SaveAskWord` | `engines/report_ask_words_test.go` |

### `public/view-ask.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/reports/ask` | `handleReportAsk` | reports | signed-in: reports.default | every signed-in role | `AskSuggest`, `AskQuestion` | `engines/inventory_store_filter_test.go` +4 |

### `public/view-asset-extras.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/assets/adjust` | `handleAssetAdjust` | assets | signed-in: assets.manage | Super Admin, Admin, Administrator, Store Supervisor, Accountant | `AdjustAsset` | `engines/asset_adjustment_test.go` |
| POST | `/api/v1/assets/cwip/capitalize` | `handleAssetCWIPCapitalize` | assets | signed-in: assets.manage | Super Admin, Admin, Administrator, Store Supervisor, Accountant | `CapitalizeCWIPAsset` | `engines/asset_cwip_test.go` |
| POST | `/api/v1/assets/cwip/start` | `handleAssetCWIPStart` | assets | signed-in: assets.manage | Super Admin, Admin, Administrator, Store Supervisor, Accountant | `MoveAssetToCWIP` | `engines/asset_cwip_test.go` |
| POST | `/api/v1/assets/leases/run` | `handleLeaseRunDue` | assets | signed-in: assets.manage | Super Admin, Admin, Administrator, Store Supervisor, Accountant | `RunLeasePostingsForTenant` | **none** |
| POST | `/api/v1/assets/leases/{id}/activate` | `handleLeaseActivate` | assets | signed-in: assets.manage | Super Admin, Admin, Administrator, Store Supervisor, Accountant | `ActivateLease` | `engines/asset_lease_test.go` |
| GET | `/api/v1/assets/{id}/cwip` | `handleAssetCWIPTotal` | assets | signed-in: assets.manage | Super Admin, Admin, Administrator, Store Supervisor, Accountant | `CWIPCollectedPaise`, `PaiseToRupees` | `engines/asset_cwip_test.go` +7 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |

### `public/view-assets.js`

Screens: Fixed Assets (`#/view/assets`; help: Register and manage fixed assets, verified 2026-12-09).  
Owners: M21–M24. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/assets/capitalize` | `handleCapitalizeAsset` | assets | signed-in: assets.manage | Super Admin, Admin, Administrator, Store Supervisor, Accountant | `CapitalizeAssetWithLife` | `engines/asset_items_test.go` +1 |
| POST | `/api/v1/assets/depreciation/run` | `handleRunAssetDepreciation` | assets | signed-in: assets.manage | Super Admin, Admin, Administrator, Store Supervisor, Accountant | `CanManagePeriodClose`, `RunAssetDepreciation` | `engines/asset_depreciation_test.go` +1 |
| POST | `/api/v1/assets/dispose` | `handleDisposeAsset` | assets | signed-in: assets.manage | Super Admin, Admin, Administrator, Store Supervisor, Accountant | `DisposeAssetWithProceeds` | `engines/asset_adjustment_test.go` +1 |
| GET | `/api/v1/assets/register` | `handleAssetRegister` | assets | signed-in: assets.manage | Super Admin, Admin, Administrator, Store Supervisor, Accountant | `GetAssetRegister` | `engines/asset_cwip_test.go` +1 |
| POST | `/api/v1/assets/transfer` | `handleTransferAsset` | assets | signed-in: assets.manage | Super Admin, Admin, Administrator, Store Supervisor, Accountant | `TransferAsset` | `engines/asset_transfer_lock_test.go` |
| GET | `/api/v1/assets/{id}/disposal-preview` | `handleAssetDisposalPreview` | assets | signed-in: assets.manage | Super Admin, Admin, Administrator, Store Supervisor, Accountant | `PreviewAssetDisposal` | `engines/asset_adjustment_test.go` +1 |
| GET | `/api/v1/assets/{id}/lifecycle` | `handleAssetLifecycle` | assets | signed-in: assets.manage | Super Admin, Admin, Administrator, Store Supervisor, Accountant | `GetAssetLifecycle` | `engines/asset_adjustment_test.go` +2 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |

### `public/view-attribute-library.js`

Owners: M02, M14. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/platform/tenants/{tenant}/attribute-library` | `handleAttributeLibrary` |  | admin: platform.console | Super Admin | `PlatformTenants`, `AttributeLibraryForTenant` | **none** |
| POST | `/api/v1/platform/tenants/{tenant}/attribute-library` | `handleApplyAttributeLibrary` |  | admin: platform.console | Super Admin | `PlatformTenants`, `ApplyAttributeLibrary` | `engines/pim_attribute_governance_test.go` |

### `public/view-b2b-pricing.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/orders/{id}/margin-release` | `handleMarginRelease` | oms | signed-in: oms.default | every signed-in role | `ReleaseMarginHold`, `GetOrderStatus` | `engines/b2b_pricing_test.go` +5 |
| POST | `/api/v1/pricing/endings/apply` | `handlePriceEndingsApply` |  | signed-in: pos.default | every signed-in role | `ApplyPriceListEndings` | `engines/b2b_pricing_test.go` |
| POST | `/api/v1/pricing/endings/preview` | `handlePriceEndingsPreview` |  | signed-in: pos.default | every signed-in role | `PreviewPriceListEndings` | `engines/b2b_pricing_test.go` |
| GET | `/api/v1/pricing/flags` | `handlePricingFlags` | oms | signed-in: oms.default | every signed-in role | `ListFlaggedPriceLines` | **none** |

### `public/view-bank-files.js`

Screens: Bank Files (`#/view/bank-files`; help: Finance & Tax, verified 2026-11-15).  
Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/finance/bank-statement/import` | `handleBankStatementImport` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `PreviewBankStatement`, `ImportBankStatement` | `engines/bank_part_match_test.go` |
| POST | `/api/v1/finance/payment-proposal/{id}/bank-response` | `handlePaymentBankResponse` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `ImportPaymentBankResponse` | `engines/bank_part_match_test.go` +1 |

### `public/view-bin-tools.js`

Screens: Bin Generator (`#/view/bin-tools`; help: Warehouse (WMS) - what each screen is for, verified 2026-10-18).  
Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/wms/bin-generator` | `handleBinGenerator` | wms | signed-in: wms.default | every signed-in role | `GenerateBins` | `internal/server/bin_generator_test.go` +1 |

### `public/view-branding.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| DELETE | `/api/v1/admin/branding/logo` | `handleBrandingLogoAdmin` |  | admin: admin.settings | Super Admin, Admin, Setup Operator | `DeleteBrandLogo`, `GetBranding` +1 | `internal/server/security_read_only_test.go` +2 |
| POST | `/api/v1/admin/branding/logo` | `handleBrandingLogoAdmin` |  | admin: admin.settings | Super Admin, Admin, Setup Operator | `DeleteBrandLogo`, `GetBranding` +1 | `internal/server/security_read_only_test.go` +2 |
| POST | `/api/v1/admin/tenant/feature-flag` | `handleSetFeatureFlag` |  | admin: admin.tenant | Super Admin | `IsSuperAdmin`, `SetFeatureFlag` | `engines/admin_role_test.go` +3 |
| GET | `/api/v1/branding/logo` | `handleBrandingLogo` |  | public: version.default | anyone | `GetBranding`, `BrandLogo` | `internal/server/ratelimit_test.go` +1 |
| GET | `/api/v1/branding` | `handleBranding` |  | public: version.default | anyone | `GetBranding` | `internal/server/ratelimit_test.go` +1 |

### `public/view-bulk-purchase.js`

Owners: M03, M04. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/procurement/bulk-upload/apply` | `handleBulkPurchaseApply` | procurement | signed-in: procurement.default | every signed-in role | `ClientDateOrder`, `CreateWorkbookRun` +2 | `internal/server/bulk_purchase_test.go` |
| POST | `/api/v1/procurement/bulk-upload/preview` | `handleBulkPurchasePreview` | procurement | signed-in: procurement.default | every signed-in role | `ClientDateOrder` | `internal/server/bulk_purchase_test.go` |
| GET | `/api/v1/procurement/bulk-upload/runs/{id}/errors` | `handleBulkPurchaseRunErrors` | procurement | signed-in: procurement.default | every signed-in role | `GetWorkbookRun`, `GetWorkbookRunFile` +6 | `engines/channel_file_test.go` +13 |
| GET | `/api/v1/procurement/bulk-upload/runs/{id}/file` | `handleBulkPurchaseRunFile` | procurement | signed-in: procurement.default | every signed-in role | `GetWorkbookRunFile` | **none** |
| GET | `/api/v1/procurement/bulk-upload/runs/{id}` | `handleBulkPurchaseRun` | procurement | signed-in: procurement.default | every signed-in role | `GetWorkbookRun` | **none** |
| GET | `/api/v1/procurement/bulk-upload/runs` | `handleBulkPurchaseRuns` | procurement | signed-in: procurement.default | every signed-in role | `ListWorkbookRuns` | **none** |
| GET | `/api/v1/procurement/bulk-upload/template` | `handleBulkPurchaseTemplate` | procurement | signed-in: procurement.default | every signed-in role | `CountryRegions`, `TenantPhoneCountry` +3 | `engines/grn_pricing_test.go` +9 |
| GET | `/api/v1/procurement/purchase-order/{id}/images` | `handleGetPOImages` | procurement | signed-in: procurement.default | every signed-in role | `GetPOImages` | `engines/image_drive_test.go` |
| POST | `/api/v1/procurement/purchase-order/{id}/images` | `handleUploadPOImage` | procurement | signed-in: procurement.default | every signed-in role | `SavePOImage` | `engines/image_drive_test.go` |

### `public/view-bulk-sales.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/sales/bulk-upload/apply` | `handleBulkSalesApply` |  | signed-in: finance.default | every signed-in role | `ClientDateOrder`, `CreateWorkbookRun` +2 | `internal/server/bulk_sales_test.go` |
| POST | `/api/v1/sales/bulk-upload/preview` | `handleBulkSalesPreview` |  | signed-in: finance.default | every signed-in role | `ClientDateOrder` | `internal/server/bulk_sales_test.go` |
| GET | `/api/v1/sales/bulk-upload/runs/{id}/file` | `handleBulkSalesRunFile` |  | signed-in: finance.default | every signed-in role | `GetWorkbookRunFile` | **none** |
| GET | `/api/v1/sales/bulk-upload/runs/{id}` | `handleBulkSalesRun` |  | signed-in: finance.default | every signed-in role | `GetWorkbookRun` | **none** |
| GET | `/api/v1/sales/bulk-upload/runs` | `handleBulkSalesRuns` |  | signed-in: finance.default | every signed-in role | `ListWorkbookRuns` | **none** |
| GET | `/api/v1/sales/bulk-upload/template` | `handleBulkSalesTemplate` |  | signed-in: finance.default | every signed-in role | `IndianStateNames`, `WriteXLSXBook` | `engines/import_migration_test.go` +4 |

### `public/view-channel-files.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/marketplace/channels/{channel}/credentials` | `handleChannelConnectorCredentials` | oms / oms_integration | signed-in: oms.default | every signed-in role | `LoadChannelRuntimeConfig`, `GetChannelCredentialInfo` +2 | `engines/channel_buffer_test.go` +8 |
| POST | `/api/v1/marketplace/channels/{channel}/credentials` | `handleChannelConnectorCredentials` | oms / oms_integration | signed-in: oms.default | every signed-in role | `LoadChannelRuntimeConfig`, `GetChannelCredentialInfo` +2 | `engines/channel_buffer_test.go` +8 |
| GET | `/api/v1/marketplace/channels/{channel}/dispatch-sheet` | `handleChannelDispatchSheet` | oms / oms_integration | signed-in: oms.default | every signed-in role | `ChannelDispatchSheet` | `internal/server/channel_files_test.go` +1 |
| POST | `/api/v1/marketplace/channels/{channel}/file-profile/sample` | `handleChannelFileSample` | oms / oms_integration | signed-in: oms.default | every signed-in role | `GuessChannelFileProfile` | `internal/server/channel_files_test.go` +1 |
| GET | `/api/v1/marketplace/channels/{channel}/file-profile` | `handleChannelFileProfile` | oms / oms_integration | signed-in: oms.default | every signed-in role | `LoadChannelFileProfile`, `ChannelFileFields` | `internal/server/channel_files_test.go` +1 |
| POST | `/api/v1/marketplace/channels/{channel}/file-profile` | `handleChannelFileProfileSave` | oms / oms_integration | signed-in: oms.default | every signed-in role | `SaveChannelFileProfile` | `internal/server/channel_files_test.go` +1 |
| GET | `/api/v1/marketplace/channels/{channel}/listings/link-preview` | `handleChannelListingsLinkPreview` | oms / oms_integration | signed-in: oms.default | every signed-in role | `PreviewListingLinks` | `engines/channel_listings_test.go` |
| POST | `/api/v1/marketplace/channels/{channel}/listings/link` | `handleChannelListingsLink` | oms / oms_integration | signed-in: oms.default | every signed-in role | `CommitListingLinks` | `internal/server/channel_listings_test.go` +1 |
| POST | `/api/v1/marketplace/channels/{channel}/listings/pull` | `handleChannelListingsPull` | oms / oms_integration | signed-in: oms.default | every signed-in role | `PullChannelListings` | `internal/server/channel_listings_test.go` +1 |
| POST | `/api/v1/marketplace/channels/{channel}/listings/stock-sync` | `handleChannelListingsStockSync` | oms / oms_integration | signed-in: oms.default | every signed-in role | `SetListingStockSync` | `internal/server/channel_listings_test.go` +2 |
| GET | `/api/v1/marketplace/channels/{channel}/listings` | `handleChannelListings` | oms / oms_integration | signed-in: oms.default | every signed-in role | `ListChannelListings`, `LoadChannelRuntimeConfig` +1 | `internal/server/channel_listings_test.go` +4 |
| POST | `/api/v1/marketplace/channels/{channel}/order-file` | `handleChannelOrderFile` | oms / oms_integration | signed-in: oms.default | every signed-in role | `ImportChannelOrderFile` | `internal/server/channel_files_test.go` +1 |
| POST | `/api/v1/marketplace/channels/{channel}/pull-orders` | `handleChannelOrderPull` | oms / oms_integration | signed-in: oms.default | every signed-in role | `PullChannelOrders` | `engines/channel_fba_test.go` +4 |
| POST | `/api/v1/marketplace/channels/{channel}/push-status` | `handleChannelStatusPush` | oms / oms_integration | signed-in: oms.default | every signed-in role | `PushChannelOrderStatus` | **none** |
| GET | `/api/v1/marketplace/channels/{channel}/setup-check` | `handleChannelSetupCheck` | oms / oms_integration | signed-in: oms.default | every signed-in role | `CheckChannelSetup` | `engines/gst_inclusive_grn_test.go` |
| GET | `/api/v1/marketplace/channels/{channel}/stock-sheet` | `handleChannelStockSheet` | oms / oms_integration | signed-in: oms.default | every signed-in role | `ChannelStockSheet` | `internal/server/channel_files_test.go` +2 |
| POST | `/api/v1/marketplace/channels/{channel}/sync-inventory` | `handleChannelInventorySync` | oms / oms_integration | signed-in: oms.default | every signed-in role | `SyncChannelInventory` | `engines/channel_listings_test.go` +1 |

### `public/view-channel-listings.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/marketplace/channels/{channel}/listings` | `handleChannelListings` | oms / oms_integration | signed-in: oms.default | every signed-in role | `ListChannelListings`, `LoadChannelRuntimeConfig` +1 | `internal/server/channel_listings_test.go` +4 |

### `public/view-consumption.js`

Owners: M07, M10, M20. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/inventory/consumption/book` | `handleConsumptionBookStock` | inventory | signed-in: inventory.default | every signed-in role | `ResolveItemBySKU`, `RefuseNonStockItems` +2 | `engines/barcode_policy_test.go` +4 |
| POST | `/api/v1/inventory/consumption` | `handlePostConsumptionEntry` | inventory | signed-in: inventory.default | every signed-in role | `CanonicalRole`, `PostConsumptionEntry` | `engines/admin_role_test.go` +3 |

### `public/view-control-panel.js`

Screens: Control Panel (`#/view/control-panel`; help: Control Panel and Data Console (platform operators), verified 2026-10-18).  
Owners: M01, M30. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/platform/control-panel` | `handleControlPanel` |  | admin: platform.console | Super Admin | `GetControlPanel` | `internal/server/control_panel_operator_only_test.go` +1 |
| POST | `/api/v1/platform/query-baseline` | `handleControlPanelQueryBaseline` |  | admin: platform.console | Super Admin | `SaveQueryBaseline` | `engines/query_baseline_test.go` |
| GET | `/api/v1/platform/tenants/{tenant}/attribute-library` | `handleAttributeLibrary` |  | admin: platform.console | Super Admin | `PlatformTenants`, `AttributeLibraryForTenant` | **none** |
| POST | `/api/v1/platform/tenants/{tenant}/attribute-library` | `handleApplyAttributeLibrary` |  | admin: platform.console | Super Admin | `PlatformTenants`, `ApplyAttributeLibrary` | `engines/pim_attribute_governance_test.go` |
| POST | `/api/v1/platform/tenants/{tenant}/open` | `handleControlPanelOpenTenant` |  | admin: platform.console | Super Admin | `PlatformTenants`, `TenantIsOperational` +2 | `internal/server/platform_support_test.go` +3 |
| POST | `/api/v1/platform/tenants/{tenant}/query-plan` | `handleControlPanelQueryPlan` |  | admin: platform.console | Super Admin | `PlatformTenants`, `ExplainStatement` +1 | `engines/query_explain_test.go` +1 |
| GET | `/api/v1/platform/tenants/{tenant}/query-schema` | `handleControlPanelQuerySchema` |  | admin: platform.console | Super Admin | `PlatformTenants`, `QuerySchema` | `engines/query_explain_test.go` |
| GET | `/api/v1/platform/tenants/{tenant}/records` | `handlePlatformRecordTypes` |  | admin: platform.console | Super Admin | `PlatformTenants`, `PlatformRecordTypes` | `engines/platform_console_test.go` |
| POST | `/api/v1/platform/tenants/{tenant}/status` | `handleControlPanelTenantStatus` |  | admin: platform.console | Super Admin | `SuspendTenant`, `ResumeTenant` +1 | `internal/server/control_panel_pause_resume_test.go` +8 |
| GET | `/api/v1/platform/tenants/{tenant}/tables` | `handlePlatformTables` |  | admin: platform.console | Super Admin | `PlatformTenants`, `PlatformTables` | **none** |
| POST | `/api/v1/platform/tenants/{tenant}/trial` | `handleControlPanelTenantTrial` |  | admin: platform.console | Super Admin | `SetTenantTrial` | `internal/server/control_panel_pause_resume_test.go` +2 |

### `public/view-crm-meta.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/crm/hooks/meta-leads` | `handleCRMHookMetaLeads` | crm_loyalty | public: crm_loyalty.default | anyone | `VerifyMetaLeadsSubscription`, `HandleMetaLeadsWebhook` | `engines/crm_meta_leads_test.go` |

### `public/view-crm.js`

Screens: CRM (`#/view/crm`; help: CRM & Loyalty, verified 2026-11-15).  
Owners: M19, M24. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/crm/appointments` | `handleCRMAppointments` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMAppointments`, `BookCRMAppointment` +1 | `engines/crm_test.go` |
| ANY | `/api/v1/crm/campaigns` | `handleCRMCampaigns` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMCampaigns`, `PreviewCRMCampaign` +4 | `engines/crm_test.go` |
| ANY | `/api/v1/crm/conversations` | `handleCRMConversations` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMConversations`, `RoleSeesContacts` +3 | `engines/crm_test.go` |
| GET | `/api/v1/crm/customers` | `handleCRMCustomers` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `SearchCRMCustomers` | `engines/crm_test.go` |
| GET | `/api/v1/crm/dashboard` | `handleCRMDashboard` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `GetCRMDashboard` | `engines/crm_consent_age_test.go` |
| GET | `/api/v1/crm/duplicates` | `handleCRMDuplicates` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMDuplicates` | **none** |
| ANY | `/api/v1/crm/holds` | `handleCRMHolds` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMHolds`, `RequestCRMHold` +2 | **none** |
| ANY | `/api/v1/crm/journeys` | `handleCRMJourneys` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMJourneys`, `InstallCRMReadyJourneys` +7 | `engines/crm_meta_lead_journey_test.go` +2 |
| ANY | `/api/v1/crm/leads` | `handleCRMLeads` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMLeads`, `SetCRMLeadStatus` +3 | `engines/b2b_pricing_test.go` +6 |
| ANY | `/api/v1/crm/lifecycle` | `handleCRMLifecycle` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `GetCRMLifecycleCounts`, `SaveCRMLifecycleThresholds` | `engines/print_log_business_day_test.go` |
| ANY | `/api/v1/crm/lists` | `handleCRMLists` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMStaticLists`, `UploadCRMStaticList` | **none** |
| ANY | `/api/v1/crm/loyalty-tier-rules` | `handleLoyaltyTierRules` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `GetLoyaltyTierRules`, `SaveLoyaltyTierRuleRenamed` +1 | `engines/loyalty_admin_test.go` +2 |
| POST | `/api/v1/crm/merges` | `handleCRMMerge` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `PreviewCRMMerge`, `RequestCRMMerge` | `engines/crm_merge_resume_test.go` +1 |
| ANY | `/api/v1/crm/messages` | `handleCRMMessages` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMSends`, `RoleSeesContacts` +2 | `engines/crm_test.go` |
| GET | `/api/v1/crm/meta` | `handleCRMMeta` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `GetCRMLifecycleThresholds`, `RoleSeesContacts` +1 | `engines/abuse_tender_bank_test.go` +5 |
| ANY | `/api/v1/crm/opportunities` | `handleCRMOpportunities` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMOpportunities`, `ListCRMPipelineStages` +8 | `engines/b2b_pricing_test.go` +2 |
| GET | `/api/v1/crm/readiness` | `handleCRMReadiness` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `CRMChannelReadiness` | `engines/guide_enhancement_channel_pack_test.go` |
| ANY | `/api/v1/crm/referrals` | `handleCRMReferrals` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMReferrals`, `RecordCRMReferral` +1 | `engines/crm_coupon_rewards_test.go` +1 |
| ANY | `/api/v1/crm/segments` | `handleCRMSegments` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMSegments`, `CountCRMSegment` +4 | `engines/crm_consent_age_test.go` +4 |
| GET | `/api/v1/crm/sender-presets` | `handleCRMSenderPresets` | crm_loyalty | admin: crm_loyalty.default | Super Admin, Admin | `CRMSenderPresets` | `engines/guide_enhancement_channel_pack_test.go` |
| ANY | `/api/v1/crm/senders` | `handleCRMSenders` | crm_loyalty | admin: crm_loyalty.default | Super Admin, Admin | `ListCRMSenders`, `SaveCRMSender` | `engines/crm_test.go` +1 |
| ANY | `/api/v1/crm/surveys` | `handleCRMSurveys` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMSurveys`, `GetCRMFeedbackSummary` +1 | `engines/crm_test.go` |
| ANY | `/api/v1/crm/tasks` | `handleCRMTasks` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMTasks`, `FinishCRMTask` +2 | **none** |
| ANY | `/api/v1/crm/templates` | `handleCRMTemplates` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMTemplates`, `ListCRMTemplateVersions` +4 | `engines/crm_test.go` |
| ANY | `/api/v1/crm/tickets` | `handleCRMTickets` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMTickets`, `CreateCRMTicket` +3 | **none** |
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |

### `public/view-custom-orders.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/sales/custom-orders/choices` | `handleCustomOrderChoices` | custom_orders | signed-in: custom_orders.default | every signed-in role | `CustomOrderChoices` | `engines/custom_orders_stage148_36_test.go` |
| POST | `/api/v1/sales/custom-orders/quote` | `handleCustomOrderQuote` | custom_orders | signed-in: custom_orders.default | every signed-in role | `PriceCustomOrder` | `internal/server/custom_orders_stage148_36_test.go` +1 |
| POST | `/api/v1/sales/custom-orders` | `handleCreateCustomOrder` | custom_orders | signed-in: custom_orders.default | every signed-in role | `PriceCustomOrder`, `CheckCustomOrderReady` +3 | `internal/server/custom_orders_stage148_36_test.go` +1 |

### `public/view-dashboards.js`

Owners: M25, M26. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/admin/roles` | `handleListRoles` |  | admin: admin.roles | Super Admin, Admin | - | `internal/server/setup_operator_test.go` +1 |
| POST | `/api/v1/admin/roles` | `handleCreateRole` |  | admin: admin.roles | Super Admin, Admin | `RoleTemplateFor`, `ApplyRoleTemplateMigration` | `internal/server/setup_operator_test.go` +6 |
| GET | `/api/v1/admin/settings` | `handleGetSettings` |  | admin: admin.settings | Super Admin, Admin, Setup Operator | `RoleHasCapability`, `ListSettingsWithValues` +1 | `internal/server/security_read_only_test.go` +5 |
| PUT | `/api/v1/admin/settings` | `handleUpdateSettings` |  | admin: admin.settings | Super Admin, Admin, Setup Operator | `RoleHasCapability`, `SettingIsAdminOnly` +2 | `internal/server/security_read_only_test.go` +155 |
| POST | `/api/v1/dashboards/custom/{id}/copy` | `handleCopyCustomDashboard` | reports | signed-in: reports.default | every signed-in role | `CopyCustomDashboard` | `engines/dashboard_custom_test.go` |
| POST | `/api/v1/dashboards/custom/{id}/digest` | `handleScheduleDashboardDigest` | reports | signed-in: reports.default | every signed-in role | `ScheduleCustomDashboardDigest` | **none** |
| DELETE | `/api/v1/dashboards/custom/{id}` | `handleCustomDashboard` | reports | signed-in: reports.default | every signed-in role | `DeleteCustomDashboard`, `GetCustomDashboardFor` | `engines/dashboard_custom_test.go` +1 |
| GET | `/api/v1/dashboards/custom/{id}` | `handleCustomDashboard` | reports | signed-in: reports.default | every signed-in role | `DeleteCustomDashboard`, `GetCustomDashboardFor` | `engines/dashboard_custom_test.go` +1 |
| GET | `/api/v1/dashboards/custom` | `handleCustomDashboards` | reports | signed-in: reports.default | every signed-in role | `ListCustomDashboards`, `SaveCustomDashboard` | `engines/dashboard_custom_test.go` +1 |
| POST | `/api/v1/dashboards/custom` | `handleCustomDashboards` | reports | signed-in: reports.default | every signed-in role | `ListCustomDashboards`, `SaveCustomDashboard` | `engines/dashboard_custom_test.go` +1 |
| GET | `/api/v1/dashboards/datasets` | `handleDashboardDatasets` | reports | signed-in: reports.default | every signed-in role | `ListDashboardDatasets`, `RoleSeesMoney` +2 | `engines/auth_sessions_test.go` +9 |
| POST | `/api/v1/dashboards/export` | `handleDashboardExport` | reports | signed-in: reports.default | every signed-in role | `DashboardDatasetByKey`, `RunDatasetQuery` +2 | `engines/acquirer_upi_statements_test.go` +52 |
| GET | `/api/v1/dashboards/home` | `handleHomeDashboard` | reports | signed-in: reports.default | every signed-in role | `HomeDashboardFor` | `engines/dashboard_custom_test.go` |
| POST | `/api/v1/dashboards/query` | `handleDashboardQuery` | reports | signed-in: reports.default | every signed-in role | `RunDatasetQuery` | `internal/server/security_read_only_test.go` +5 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/grn-steps` | `handleGRNStepsInbox` | procurement | signed-in: procurement.default | every signed-in role | `GRNStepAllowed`, `ListGRNInbox` +1 | `engines/grn_inbox_stage148_49_test.go` +10 |
| GET | `/api/v1/me/stores` | `handleMyStores` |  | signed-in: me.default | every signed-in role | `ResolveLiveUserState`, `StoresFor` | `internal/server/screen_burst_test.go` +6 |
| GET | `/api/v1/reports/run/{id}` | `handleRunReport` | reports | signed-in: reports.default | every signed-in role | `WithReportPage`, `RunReportWithControlTotals` +5 | `internal/server/module_manifest_test.go` +16 |
| GET | `/api/v1/store-app/low-stock` | `handleStoreAppLowStock` | inventory | signed-in: availability.default | every signed-in role | `StoreAppLowStock` | **none** |
| GET | `/api/v1/store-app/today` | `handleStoreAppToday` | sales | signed-in: store_app.default | every signed-in role | `StoreAppManagerRole`, `StoreAppTodayForUser` | `engines/store_app_phone_pin_test.go` |

### `public/view-data-governance.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/admin/data-governance/masked-copy` | `handleMaskedCopy` |  | admin: admin.privacy | Super Admin, Admin | `IsSuperAdmin`, `CreateMaskedCopySandbox` | `engines/admin_role_test.go` +1 |
| GET | `/api/v1/admin/data-governance/retention` | `handleListRetentionPolicies` |  | admin: admin.privacy | Super Admin, Admin | `IsSuperAdmin`, `ListRetentionPolicies` | `engines/admin_role_test.go` +1 |
| PUT | `/api/v1/admin/data-governance/retention` | `handleSaveRetentionPolicy` |  | admin: admin.privacy | Super Admin, Admin | `IsSuperAdmin`, `SaveRetentionPolicy` | `engines/admin_role_test.go` +3 |

### `public/view-data-healer.js`

Screens: Data Healer (`#/view/datahealer`; help: Data Healer, verified 2026-11-15; Settings and configuration, verified 2026-11-16).  
Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/heals/past-names/apply` | `handlePastRenameApply` |  | admin: master.data-healer | Super Admin, Admin | `PastRenameApply` | `internal/server/handlers_data_healer_test.go` +1 |
| POST | `/api/v1/heals/past-names/preview` | `handlePastRenamePreview` |  | admin: master.data-healer | Super Admin, Admin | `PastRenamePreviewFor` | `internal/server/handlers_data_healer_test.go` +1 |
| GET | `/api/v1/heals/{id}/records` | `handleHealRecords` |  | signed-in: master.data-healer | every signed-in role | `HealRecords` | `internal/server/handlers_data_healer_test.go` +10 |
| POST | `/api/v1/heals/{id}/run` | `handleRunHeal` |  | signed-in: master.data-healer | every signed-in role | `RunHeal` | `internal/server/handlers_data_healer_test.go` +10 |
| GET | `/api/v1/heals` | `handleListHeals` |  | signed-in: master.data-healer | every signed-in role | `ListHeals`, `IsSuperAdmin` | `internal/server/handlers_data_healer_test.go` +11 |

### `public/view-data-quality.js`

Screens: Data quality (`#/view/dataquality`; help: Product Information Management, verified 2026-12-03; Settings and configuration, verified 2026-11-16).  
Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/data-quality/scan` | `handleScanDataQuality` |  | signed-in: master.data-quality | every signed-in role | `ScanDataQuality` | `engines/data_quality_queue_test.go` |
| GET | `/api/v1/data-quality` | `handleListDataQuality` |  | signed-in: master.data-quality | every signed-in role | `ListDataQualityIssues` | `engines/data_quality_queue_test.go` |

### `public/view-documents.js`

Screens: Records (`#/view/doctype-table`; help: 14 articles, chosen by record type), Doctype Builder (`#/view/doctype-builder`; help: A day as an administrator, verified 2026-11-24).  
Owners: Shared contract across M01–M30. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/approval/bulk-decide` | `handleBulkDecideApproval` |  | signed-in: approval.default | every signed-in role | `BulkDecideApproval` | `engines/approval_self_decision_test.go` +2 |
| POST | `/api/v1/approval/submit` | `handleSubmitApproval` |  | signed-in: approval.default | every signed-in role | `SupplierCodeForUser`, `LoadAttachmentParents` +2 | `internal/server/dast_workflow_abuse_test.go` +39 |
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/expenses/advance/pay` | `handlePayEmployeeAdvance` | expenses | signed-in: expenses.manage | Super Admin, Admin, Administrator, Store Supervisor, Accounts Payable, Accountant, HR Manager | `PayEmployeeAdvance` | `engines/expense_project_service_test.go` |
| POST | `/api/v1/loyalty/coupons/export` | `handleCouponExport` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `RoleSeesVoucherCodes` | **none** |
| GET | `/api/v1/meta/doctypes` | `handleGetDocTypes` |  | signed-in: meta.default | every signed-in role | `GetDocTypes`, `ListModuleEntitlements` | `internal/server/admin_password_reset_test.go` +13 |
| POST | `/api/v1/meta/doctypes` | `handleSaveDocType` |  | signed-in: meta.default | every signed-in role | `SaveDocType` | `internal/server/admin_password_reset_test.go` +7 |
| DELETE | `/api/v1/meta/{doctype}/fields/{id}` | `handleDeleteFieldDefinition` |  | signed-in: meta.default | every signed-in role | `DeleteFieldDefinition` | **none** |
| PUT | `/api/v1/meta/{doctype}/fields/{id}` | `handleUpdateFieldDefinition` |  | signed-in: meta.default | every signed-in role | `UpdateFieldDefinition` | **none** |
| POST | `/api/v1/meta/{doctype}/fields` | `handleSaveFieldDefinition` |  | signed-in: meta.default | every signed-in role | `SaveFieldDefinition` | **none** |
| POST | `/api/v1/pim/barcode/generate` | `handlePIMGenerateBarcode` | pim | signed-in: pim.default | every signed-in role | `GenerateItemBarcode` | `engines/pim_barcode_length_test.go` |
| POST | `/api/v1/pim/bulk-edit` | `handlePIMBulkEdit` | pim | signed-in: pim.default | every signed-in role | `ResolvePIMBulkTargetIDs`, `BulkUpdateDocuments` | `engines/approval_sod_test.go` +3 |
| POST | `/api/v1/pim/catalogs/{id}/rotate-share-token` | `handlePIMCatalogRotateShareToken` | pim | signed-in: pim.default | every signed-in role | `RotatePIMCatalogShareToken` | `engines/pim_export_test.go` |
| POST | `/api/v1/pim/export-templates/{id}/run` | `handlePIMExportTemplateRun` | pim | signed-in: pim.default | every signed-in role | `RunPIMExport` | `engines/guide_enhancement_channel_pack_test.go` +1 |
| GET | `/api/v1/pim/product-groups/{id}/export.csv` | `handlePIMProductGroupExport` | pim | signed-in: pim.default | every signed-in role | `ExportPIMProductGroupCSV` | `engines/parity_foundations_test.go` |
| GET | `/api/v1/pim/product-groups/{id}/members` | `handlePIMProductGroupMembers` | pim | signed-in: pim.default | every signed-in role | `ResolvePIMProductGroup` | `engines/parity_foundations_test.go` +1 |
| GET | `/api/v1/pim/taxonomy-history/{doctype}/{id}` | `handlePIMTaxonomyHistory` | pim | signed-in: pim.default | every signed-in role | `GetTaxonomyHistory` | `engines/gst_companies_act_controls_posted_document_test.go` |
| POST | `/api/v1/pim/translations/seed` | `handlePIMSeedTranslations` | pim | signed-in: pim.default | every signed-in role | `BulkSeedCatalogTranslations` | `engines/pim_translation_test.go` |
| POST | `/api/v1/procurement/convert-requisition` | `handleConvertRequisition` | procurement | signed-in: procurement.default | every signed-in role | `ConvertRequisitionToOrder` | `internal/server/procurement_handler_gates_test.go` +2 |
| POST | `/api/v1/projects/milestone/complete` | `handleCompleteProjectMilestone` | finance | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `CompleteProjectMilestone` | `engines/expense_project_service_test.go` |
| POST | `/api/v1/projects/revenue/run` | `handleRunProjectRevenue` | finance | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `RunProjectRevenue` | `engines/expense_project_service_test.go` |
| POST | `/api/v1/service/ticket/{id}/assign` | `handleAssignServiceTicket` | service | signed-in: service.default | every signed-in role | `AssignServiceTicket` | `engines/service_desk_history_test.go` +2 |
| POST | `/api/v1/service/ticket/{id}/cancel` | `handleCancelServiceTicket` | service | signed-in: service.default | every signed-in role | `CancelServiceTicket` | `engines/service_management_test.go` |
| POST | `/api/v1/service/ticket/{id}/close` | `handleCloseServiceTicket` | service | signed-in: service.default | every signed-in role | `CloseServiceTicket` | `engines/service_management_test.go` +1 |
| POST | `/api/v1/service/ticket/{id}/resolve` | `handleResolveServiceTicket` | service | signed-in: service.default | every signed-in role | `ResolveServiceTicket` | `engines/service_management_test.go` |
| POST | `/api/v1/service/ticket/{id}/start` | `handleStartServiceTicket` | service | signed-in: service.default | every signed-in role | `StartServiceTicket` | `engines/service_management_test.go` |

### `public/view-einvoice.js`

Screens: E-Invoice (IRN) (`#/view/einvoice`; help: Finance & Tax, verified 2026-11-15).  
Owners: M17, M18. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/einvoice/badges/{doctype}` | `handleEInvoiceBadges` |  | signed-in | every signed-in role | `EInvoiceBadges` | **none** |
| POST | `/api/v1/einvoice/documents/{id}/{action}` | `handleEInvoiceDocumentAction` | finance | signed-in: finance.statements | Super Admin, Admin, Administrator, Store Supervisor, Accounts Payable, Accounts Receivable, Accountant, Auditor | `RevalidateEInvoice`, `SubmitEInvoice` +2 | `engines/einvoice_test.go` +2 |
| GET | `/api/v1/einvoice/documents/{id}` | `handleGetEInvoiceDocument` | finance | signed-in: finance.statements | Super Admin, Admin, Administrator, Store Supervisor, Accounts Payable, Accounts Receivable, Accountant, Auditor | `GetEInvoiceRecordDetail` | **none** |
| GET | `/api/v1/einvoice/documents` | `handleListEInvoiceDocuments` | finance | signed-in: finance.statements | Super Admin, Admin, Administrator, Store Supervisor, Accounts Payable, Accounts Receivable, Accountant, Auditor | `ListEInvoiceRecords` | **none** |
| POST | `/api/v1/einvoice/profiles/{gstin}/test` | `handleTestEInvoiceProfile` | finance | admin: admin.einvoice | Super Admin, Admin | `TestIRPConnection` | **none** |
| GET | `/api/v1/einvoice/profiles` | `handleListEInvoiceProfiles` | finance | signed-in: finance.statements | Super Admin, Admin, Administrator, Store Supervisor, Accounts Payable, Accounts Receivable, Accountant, Auditor | `ListIRPProfiles`, `IRPEnvironment` | `engines/einvoice_test.go` +1 |
| POST | `/api/v1/einvoice/profiles` | `handleSaveEInvoiceProfile` | finance | admin: admin.einvoice | Super Admin, Admin | `SaveIRPProfile` | `engines/einvoice_test.go` +2 |
| POST | `/api/v1/einvoice/run` | `handleRunEInvoiceWorker` | finance | signed-in: finance.statements | Super Admin, Admin, Administrator, Store Supervisor, Accounts Payable, Accounts Receivable, Accountant, Auditor | `RunEInvoiceWorkerOnce` | `engines/einvoice_test.go` +2 |

### `public/view-ewaybill.js`

Owners: M17, M18. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/gst/ewaybills/{doctype}/{id}/{action}` | `handleEWBAction` |  | signed-in: doc.default | every signed-in role | `EnsureEWBRecord`, `GenerateEWB` +4 | `engines/gst_inclusive_grn_test.go` |
| GET | `/api/v1/gst/ewaybills` | `handleListEWBs` |  | signed-in: doc.default | every signed-in role | `RefreshEWBQueue`, `ListEWBs` | `engines/gst_inclusive_grn_test.go` |

### `public/view-expense-bill.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/procurement/expense-bills/{id}/link-po` | `handleLinkExpenseBill` | procurement | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `LinkExpenseBillToPO` | `engines/expense_bill_test.go` |
| GET | `/api/v1/procurement/expense-bills` | `handleListExpenseBills` | procurement | signed-in: procurement.default | every signed-in role | `ListExpenseBills`, `ListExpenseAccounts` +1 | `internal/server/expense_bill_test.go` +11 |
| POST | `/api/v1/procurement/expense-bills` | `handleCreateExpenseBill` | procurement | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `LocationOutOfScope`, `LocationOutOfScopeMessage` +1 | `internal/server/expense_bill_test.go` +4 |

### `public/view-expenses.js`

Screens: Expenses (`#/view/expenses`; help: Submit and settle an expense claim, verified 2026-12-09).  
Owners: M21–M24. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/approval/log` | `handleApprovalLog` |  | signed-in: approval.default | every signed-in role | `ModuleForDoctype`, `RequireModules` +2 | `internal/server/approval_log_scope_test.go` +7 |
| POST | `/api/v1/approval/submit` | `handleSubmitApproval` |  | signed-in: approval.default | every signed-in role | `SupplierCodeForUser`, `LoadAttachmentParents` +2 | `internal/server/dast_workflow_abuse_test.go` +39 |
| DELETE | `/api/v1/attachments/file/{attachmentID}` | `handleRemoveAttachment` |  | signed-in: attachments.default | every signed-in role | `GetAttachment`, `LoadAttachmentParents` +1 | `internal/server/attachments_test.go` +3 |
| GET | `/api/v1/attachments/file/{attachmentID}` | `handleDownloadAttachment` |  | signed-in: attachments.default | every signed-in role | `GetAttachment`, `LoadAttachmentParents` +2 | `internal/server/attachments_test.go` +4 |
| GET | `/api/v1/attachments/{doctype}/{id}` | `handleListAttachments` |  | signed-in: attachments.default | every signed-in role | `LoadAttachmentParents`, `ListAttachments` +1 | `internal/server/attachments_test.go` +5 |
| POST | `/api/v1/attachments/{doctype}/{id}` | `handleAddAttachment` |  | signed-in: attachments.default | every signed-in role | `LoadAttachmentParents`, `AddAttachment` | `internal/server/attachments_test.go` +3 |
| GET | `/api/v1/attachments/{doctype}` | `handleAttachmentCounts` |  | signed-in: attachments.default | every signed-in role | `ModuleForDoctype`, `RequireModules` +3 | `internal/server/attachments_test.go` +12 |
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/expenses/pay` | `handlePayExpenseClaim` | expenses | signed-in: expenses.manage | Super Admin, Admin, Administrator, Store Supervisor, Accounts Payable, Accountant, HR Manager | `PayExpenseClaim` | `engines/expense_project_service_test.go` +4 |
| POST | `/api/v1/expenses/verify` | `handleVerifyExpenseClaim` | expenses | signed-in: expenses.manage | Super Admin, Admin, Administrator, Store Supervisor, Accounts Payable, Accountant, HR Manager | `VerifyExpenseClaim` | **none** |
| GET | `/api/v1/hr/my-employee` | `handleMyEmployeeRecord` |  | signed-in: hr.default | every signed-in role | `GetMyEmployeeRecord` | `engines/hr_ui_step7_test.go` |

### `public/view-finance-coa.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/approval/submit` | `handleSubmitApproval` |  | signed-in: approval.default | every signed-in role | `SupplierCodeForUser`, `LoadAttachmentParents` +2 | `internal/server/dast_workflow_abuse_test.go` +39 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |

### `public/view-finance.js`

Screens: Finance (`#/view/finance`; help: Open a shop and make your first sale, verified 2026-11-15; Finance & Tax, verified 2026-11-15; A day in finance, verified 2026-11-24), Vendor Invoices (`#/view/vendor-invoices`; help: Finance & Tax, verified 2026-11-15; Procurement, verified 2026-12-03; A day in finance, verified 2026-11-24), Payment Proposals (`#/view/payment-proposals`; help: Finance & Tax, verified 2026-11-15; A day in finance, verified 2026-11-24), Bank Reconciliation (`#/view/bank-reconciliation`; help: Finance & Tax, verified 2026-11-15; A day in finance, verified 2026-11-24), Finance Notes (`#/view/finance-notes`; help: Finance & Tax, verified 2026-11-15; A day in finance, verified 2026-11-24), Sales Invoices (`#/view/sales-invoices`; help: Your first order, end to end, verified 2026-11-14; Finance & Tax, verified 2026-11-15; A day in finance, verified 2026-11-24; Troubleshooting by symptom, verified 2026-11-24).  
Owners: M17, M18. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/approval/submit` | `handleSubmitApproval` |  | signed-in: approval.default | every signed-in role | `SupplierCodeForUser`, `LoadAttachmentParents` +2 | `internal/server/dast_workflow_abuse_test.go` +39 |
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/finance/acquirer-settlements/match` | `handleMatchAcquirerSettlements` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `MatchAcquirerSettlements` | `engines/acquirer_upi_statements_test.go` +2 |
| GET | `/api/v1/finance/auditor-pack` | `handleAuditorPack` |  | signed-in: finance.statements | Super Admin, Admin, Administrator, Store Supervisor, Accounts Payable, Accounts Receivable, Accountant, Auditor | `BuildAuditorPack` | `engines/finance_schedule3_test.go` |
| POST | `/api/v1/finance/bank-reconcile` | `handleBankReconcile` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `ReconcileBankStatement` | `engines/bank_part_match_test.go` +1 |
| GET | `/api/v1/finance/bank-reconciliation/lines/{id}/candidates` | `handleBankLineCandidates` |  | signed-in: finance.default | every signed-in role | `BankLineCandidates` | `engines/period_close_bank_test.go` |
| POST | `/api/v1/finance/bank-reconciliation/lines/{id}/{action}` | `handleBankLineAction` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `SuggestBankLineEntry`, `RaiseBankLineEntry` +8 | `engines/bank_part_match_test.go` +5 |
| POST | `/api/v1/finance/bank-reconciliation/rule-match` | `handleBankRuleMatch` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `RuleMatchBankStatement` | `engines/period_close_bank_test.go` |
| GET | `/api/v1/finance/bank-reconciliation/workbench` | `handleBankReconWorkbench` |  | signed-in: finance.default | every signed-in role | `GetBankReconciliationWorkbench` | `engines/period_close_bank_test.go` |
| POST | `/api/v1/finance/credit-note/{id}/post` | `handlePostCreditNote` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `PostCreditNote` | `engines/atomicity_commands_test.go` +8 |
| POST | `/api/v1/finance/debit-note/{id}/post` | `handlePostDebitNote` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `PostDebitNote` | `engines/finance_payables_once_test.go` |
| GET | `/api/v1/finance/payment-proposal/{id}/payment-file` | `handleGeneratePaymentFile` |  | signed-in: finance.default | every signed-in role | `GeneratePaymentFile` | `engines/hr_ui_step7_test.go` +2 |
| POST | `/api/v1/finance/payment-proposal` | `handlePaymentProposal` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `CreatePaymentProposal` | `engines/approval_send_back_test.go` +2 |
| POST | `/api/v1/finance/period-close/{request}/apply` | `handlePeriodCloseApply` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `CanManagePeriodClose`, `ApplyApprovedPeriodClose` | `engines/finance_month_close_test.go` |
| POST | `/api/v1/finance/period-reopen/{request}/apply` | `handlePeriodReopenApply` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `CanManagePeriodClose`, `ApplyApprovedPeriodReopen` | `engines/period_close_bank_test.go` |
| GET | `/api/v1/finance/periods/{id}/close-board` | `handlePeriodCloseBoard` |  | signed-in: finance.default | every signed-in role | `GetPeriodCloseBoard` | `engines/finance_close_rules_test.go` +2 |
| GET | `/api/v1/finance/periods/{id}/close-checklist` | `handlePeriodCloseChecklist` |  | signed-in: finance.default | every signed-in role | `GetPeriodCloseChecklist` | `engines/guide_enhancement_till_close_test.go` |
| POST | `/api/v1/finance/periods/{id}/close-request` | `handlePeriodCloseRequest` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `CanManagePeriodClose`, `RaisePeriodCloseRequest` | `engines/finance_month_close_test.go` |
| POST | `/api/v1/finance/periods/{id}/close-tasks/{task}/{action}` | `handlePeriodCloseTaskAction` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `AssignPeriodCloseTask`, `SignOffPeriodCloseTask` +1 | `engines/finance_close_rules_test.go` +1 |
| POST | `/api/v1/finance/periods/{id}/close` | `handleCloseAccountingPeriod` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `CanManagePeriodClose`, `CloseAccountingPeriodChecked` | `engines/finance_period_close_reason_test.go` |
| POST | `/api/v1/finance/periods/{id}/hold` | `handleHoldAccountingPeriod` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `CanManagePeriodClose`, `SetAccountingPeriodHold` | `engines/gstr1_lock_test.go` |
| POST | `/api/v1/finance/periods/{id}/release` | `handleReleaseAccountingPeriod` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `CanManagePeriodClose`, `SetAccountingPeriodHold` | `engines/gstr1_lock_test.go` |
| POST | `/api/v1/finance/periods/{id}/reopen-request` | `handlePeriodReopenRequest` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `RequestPeriodReopenArea` | `engines/finance_close_rules_test.go` |
| GET | `/api/v1/finance/periods` | `handleAccountingPeriods` |  | signed-in: finance.default | every signed-in role | `ListAccountingPeriods`, `CanManagePeriodClose` +1 | `engines/accounting_periods_test.go` +10 |
| POST | `/api/v1/finance/periods` | `handleAccountingPeriods` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `ListAccountingPeriods`, `CanManagePeriodClose` +1 | `engines/accounting_periods_test.go` +10 |
| POST | `/api/v1/finance/sales-invoice/{id}/cancel` | `handleCancelSalesInvoice` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `CancelSalesInvoice` | `engines/atomicity_ledger_test.go` +7 |
| POST | `/api/v1/finance/sales-invoice/{id}/payment-link` | `handleSalesInvoicePaymentLink` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `CreateInvoicePaymentLink` | `engines/finance_payment_links_test.go` |
| POST | `/api/v1/finance/sales-invoice/{id}/post` | `handlePostSalesInvoice` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `PostSalesInvoice` | `engines/budgeting_test.go` +23 |
| POST | `/api/v1/finance/sales-invoice/{id}/settle` | `handleSettleSalesInvoice` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `PreviewInvoiceSettlement`, `SettleSalesInvoiceAmount` | `engines/finance_customer_write_off_test.go` +5 |
| POST | `/api/v1/finance/sales-invoice/{id}/write-off` | `handleSalesInvoiceWriteOff` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `RaiseCustomerWriteOff` | `engines/finance_customer_write_off_test.go` |
| GET | `/api/v1/finance/set-off/suggestions` | `handleSetOffSuggestions` |  | signed-in: finance.default | every signed-in role | `CanManagePeriodClose`, `SetOffEnabled` +1 | `engines/setoff_test.go` |
| GET | `/api/v1/finance/trial-balance` | `handleTrialBalance` |  | signed-in: finance.statements | Super Admin, Admin, Administrator, Store Supervisor, Accounts Payable, Accounts Receivable, Accountant, Auditor | `GetTrialBalance` | `internal/server/redteam_authz_test.go` +4 |
| POST | `/api/v1/finance/vendor-credit-note/{id}/post` | `handlePostVendorCreditNote` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `PostVendorCreditNote` | `engines/atomicity_ledger_test.go` |
| GET | `/api/v1/procurement/expense-bills` | `handleListExpenseBills` | procurement | signed-in: procurement.default | every signed-in role | `ListExpenseBills`, `ListExpenseAccounts` +1 | `internal/server/expense_bill_test.go` +11 |
| POST | `/api/v1/procurement/expense-bills` | `handleCreateExpenseBill` | procurement | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `LocationOutOfScope`, `LocationOutOfScopeMessage` +1 | `internal/server/expense_bill_test.go` +4 |
| POST | `/api/v1/procurement/vendor-invoice/match` | `handleMatchVendorInvoice` | procurement | signed-in: procurement.default | every signed-in role | `RoleHasCapability`, `MatchVendorInvoiceAs` | `internal/server/procurement_handler_gates_test.go` +5 |
| POST | `/api/v1/procurement/vendor-invoice/pay-with-tds` | `handlePayVendorInvoiceWithTDS` | procurement | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `PayVendorInvoiceWithTDS` | `engines/expense_bill_test.go` +6 |
| POST | `/api/v1/procurement/vendor-invoice/pay` | `handlePayVendorInvoice` | procurement | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `PreviewInvoiceSettlement`, `PayVendorInvoiceAmount` +1 | `engines/atomicity_commands_test.go` +17 |

### `public/view-gate-entry.js`

Screens: Gate entries (`#/view/gate-entry`; help: Procurement, verified 2026-12-03).  
Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/attachments/{doctype}/{id}` | `handleListAttachments` |  | signed-in: attachments.default | every signed-in role | `LoadAttachmentParents`, `ListAttachments` +1 | `internal/server/attachments_test.go` +5 |
| POST | `/api/v1/attachments/{doctype}/{id}` | `handleAddAttachment` |  | signed-in: attachments.default | every signed-in role | `LoadAttachmentParents`, `AddAttachment` | `internal/server/attachments_test.go` +3 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |

### `public/view-golive.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/golive/graph/scope` | `handleGoLiveGraphScope` |  | admin: admin.golive | Super Admin, Admin | `SetGoLiveNodeScope` | `engines/golive_test.go` |
| GET | `/api/v1/golive/graph` | `handleGoLiveGraph` |  | admin: admin.golive | Super Admin, Admin | `GetGoLiveGraph` | `engines/golive_test.go` |
| POST | `/api/v1/golive/packs/{pack}/evidence` | `handleGoLiveEvidence` |  | admin: admin.golive | Super Admin, Admin | `AttachGoLiveEvidence` | `engines/golive_destinations_test.go` +1 |
| POST | `/api/v1/golive/packs/{pack}/signoff` | `handleGoLiveSignOff` |  | admin: admin.golive | Super Admin, Admin | `SignOffGoLivePack` | `internal/server/handlers_golive_test.go` +2 |
| POST | `/api/v1/golive/packs/{pack}/waive/end` | `handleGoLiveWaiveEnd` |  | admin: admin.golive | Super Admin, Admin | `EndGoLiveWaiver` | `engines/golive_test.go` |
| POST | `/api/v1/golive/packs/{pack}/waive` | `handleGoLiveWaive` |  | admin: admin.golive | Super Admin, Admin | `WaiveGoLiveLine` | `engines/golive_signoff_lock_test.go` +1 |
| GET | `/api/v1/golive/packs/{pack}` | `handleGoLivePack` |  | admin: admin.golive | Super Admin, Admin | `GetGoLivePack` | `engines/golive_destinations_test.go` +3 |
| GET | `/api/v1/golive/scope` | `handleGoLiveScopeGet` |  | admin: admin.golive | Super Admin, Admin | `GetGoLiveScope` | `engines/golive_test.go` |
| POST | `/api/v1/golive/scope` | `handleGoLiveScopeSave` |  | admin: admin.golive | Super Admin, Admin | `SaveGoLiveScope` | `engines/golive_test.go` |

### `public/view-gstr-files.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/gstr2b/import` | `handleGSTR2BImport` | reports | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `PreviewGSTR2B`, `ImportGSTR2B` | `engines/gst_returns_files_test.go` |
| POST | `/api/v1/gstr2b/lines/{id}/decision` | `handleGSTR2BDecision` | reports | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `SetGSTR2BDecision` | `engines/gst_returns_files_test.go` |
| POST | `/api/v1/gstr2b/reconcile` | `handleGSTR2BReconcile` | reports | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `ReconcileGSTR2B` | **none** |
| GET | `/api/v1/reports/gstr1-json` | `handleGSTR1JSON` | reports | signed-in: finance.statements | Super Admin, Admin, Administrator, Store Supervisor, Accounts Payable, Accounts Receivable, Accountant, Auditor | `BuildGSTR1` | `engines/gst_returns_files_test.go` |
| GET | `/api/v1/reports/run/{id}` | `handleRunReport` | reports | signed-in: reports.default | every signed-in role | `WithReportPage`, `RunReportWithControlTotals` +5 | `internal/server/module_manifest_test.go` +16 |

### `public/view-gstr1-lock.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/finance/gstr1-filed/{month}/unmark` | `handleGSTR1Unmark` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `UnmarkGSTR1Filed` | `engines/gstr1_lock_test.go` |
| POST | `/api/v1/finance/gstr1-filed/{month}` | `handleGSTR1MarkFiled` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `CanManagePeriodClose`, `MarkGSTR1Filed` | `engines/gst_returns_files_test.go` +1 |
| GET | `/api/v1/finance/gstr1-filed` | `handleGSTR1FiledMonths` |  | signed-in: finance.default | every signed-in role | `CanManagePeriodClose`, `ListGSTR1FiledMonths` | `engines/gstr1_lock_test.go` |

### `public/view-handoff.js`

Owners: M12, M13, M28. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/auth/operator-handoff` | `handleOperatorHandoff` |  | public: auth.default | anyone | `TenantIsOperational`, `RedeemSupportHandoff` +2 | `internal/server/platform_support_test.go` +10 |

### `public/view-help.js`

Screens: Help (`#/view/help`; help: Find help for your task, verified 2026-11-15).  
Owners: Shared contract across M01–M30. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/help/article/{slug}` | `handleHelpArticle` |  | signed-in: help.default | every signed-in role | - | **none** |
| GET | `/api/v1/help/img/{name}` | `handleHelpSnapshot` |  | signed-in: help.default | every signed-in role | - | **none** |
| GET | `/api/v1/help/index` | `handleHelpIndex` |  | signed-in: help.default | every signed-in role | - | **none** |
| GET | `/api/v1/help/search-index` | `handleHelpSearchIndex` |  | signed-in: help.default | every signed-in role | - | **none** |

### `public/view-home-approvals.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/approval/decide-batch` | `handleDecideApprovalBatch` |  | signed-in: approval.default | every signed-in role | `DecideApprovalBatch` | `engines/approval_batch_test.go` +1 |
| POST | `/api/v1/approval/decide` | `handleDecideApproval` |  | signed-in: approval.default | every signed-in role | `DecideApproval`, `FinishApprovedDocument` +3 | `internal/server/admin_password_reset_test.go` +73 |

### `public/view-hr-pay-extras.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/hr/appraisal-cycles/{id}/rating-spread` | `handleAppraisalRatingSpread` | hr | signed-in: hr.default | every signed-in role | `AppraisalRatingSpread` | `engines/hr_tax_benefits_test.go` |
| POST | `/api/v1/hr/appraisals/{id}/calibrate` | `handleCalibrateAppraisal` | hr | signed-in: hr.default | every signed-in role | `CalibrateAppraisal` | `engines/hr_tax_benefits_test.go` |
| GET | `/api/v1/hr/form-24q` | `handleForm24Q` | hr | signed-in: hr.payroll | Super Admin, Admin, Administrator, HR Manager | `Form24QCSV`, `SalaryTDSFormName` | `engines/hr_tax_benefits_test.go` +1 |
| GET | `/api/v1/hr/pf-ecr` | `handlePFECR` | hr | signed-in: hr.payroll | Super Admin, Admin, Administrator, HR Manager | `PFECRRows`, `PFECRText` | `engines/hr_tax_benefits_test.go` |
| GET | `/api/v1/hr/salary-revisions/{id}/arrears` | `handleSalaryRevisionArrears` | hr | signed-in: hr.payroll | Super Admin, Admin, Administrator, HR Manager | `SalaryRevisionArrears` | `engines/hr_tax_benefits_test.go` |

### `public/view-hr-people.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/hr/certificates-expiring` | `handleExpiringCertificates` | hr | signed-in: hr.default | every signed-in role | `ListExpiringCertificates` | `engines/hr_people_test.go` |
| POST | `/api/v1/hr/job-offers/{id}/accept` | `handleAcceptJobOffer` | hr | signed-in: hr.default | every signed-in role | `AcceptJobOffer` | `engines/hr_people_test.go` |
| POST | `/api/v1/hr/onboarding/{id}/create-login` | `handleCreateLoginFromOnboarding` | hr | admin: hr.default | Super Admin, Admin | `OnboardingLoginSource`, `IsSuperAdmin` +8 | `engines/admin_role_test.go` +11 |
| POST | `/api/v1/hr/onboarding/{id}/steps` | `handleOnboardingStep` | hr | signed-in: hr.default | every signed-in role | `SetOnboardingStep` | `engines/hr_journeys_test.go` |
| GET | `/api/v1/hr/people-analytics` | `handlePeopleAnalytics` | hr | signed-in: hr.default | every signed-in role | `PeopleAnalytics` | **none** |

### `public/view-hr.js`

Screens: HR (`#/view/hr`; help: HR & Payroll, verified 2026-12-03).  
Owners: M21–M24. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/approval/decide` | `handleDecideApproval` |  | signed-in: approval.default | every signed-in role | `DecideApproval`, `FinishApprovedDocument` +3 | `internal/server/admin_password_reset_test.go` +73 |
| GET | `/api/v1/approval/log` | `handleApprovalLog` |  | signed-in: approval.default | every signed-in role | `ModuleForDoctype`, `RequireModules` +2 | `internal/server/approval_log_scope_test.go` +7 |
| ANY | `/api/v1/approval/rules` | `handleApprovalRules` |  | signed-in: approval.default | every signed-in role | `GetApprovalRules`, `UpsertApprovalRule` +1 | `engines/asset_cwip_test.go` +6 |
| POST | `/api/v1/approval/submit` | `handleSubmitApproval` |  | signed-in: approval.default | every signed-in role | `SupplierCodeForUser`, `LoadAttachmentParents` +2 | `internal/server/dast_workflow_abuse_test.go` +39 |
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/hr/disburse-loan` | `handleDisburseEmployeeLoan` | hr | signed-in: hr.payroll | Super Admin, Admin, Administrator, HR Manager | `DisburseEmployeeLoan` | `engines/posting_locks_payslip_test.go` |
| GET | `/api/v1/hr/grievance-access` | `handleGrievanceAccess` | hr | signed-in: hr.default | every signed-in role | `GetGrievanceAccess` | `engines/hr_journeys_test.go` |
| GET | `/api/v1/hr/leave-balance` | `handleLeaveBalance` | hr | signed-in: hr.default | every signed-in role | `GetLeaveBalance` | `engines/package_reference_journeys_test.go` +1 |
| GET | `/api/v1/hr/my-employee` | `handleMyEmployeeRecord` |  | signed-in: hr.default | every signed-in role | `GetMyEmployeeRecord` | `engines/hr_ui_step7_test.go` |
| POST | `/api/v1/hr/onboarding/{id}/steps` | `handleOnboardingStep` | hr | signed-in: hr.default | every signed-in role | `SetOnboardingStep` | `engines/hr_journeys_test.go` |
| GET | `/api/v1/hr/payroll-export` | `handlePayrollExport` | hr | signed-in: hr.payroll | Super Admin, Admin, Administrator, HR Manager | `ReportStoreCut`, `GetPayrollExportForStores` | `engines/hr_payroll_export_scope_test.go` |
| POST | `/api/v1/hr/post-payslip` | `handlePostPayslip` | hr | signed-in: hr.payroll | Super Admin, Admin, Administrator, HR Manager | `PostPayslipToGL` | `engines/atomicity_ledger_test.go` +5 |
| POST | `/api/v1/hr/run-payroll` | `handleRunPayroll` | hr | signed-in: hr.payroll | Super Admin, Admin, Administrator, HR Manager | `RunPayroll` | `engines/hr_payroll_concurrency_test.go` +3 |

### `public/view-images.js`

Screens: Product Photos (`#/view/product-photos`; help: Procurement, verified 2026-12-03).  
Owners: M14, M27. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/admin/image-drive/copy` | `handleImageDriveCopyPreview` |  | admin: admin.image_drive | Super Admin, Admin | `PreviewImageDriveCopy` | `engines/image_drive_copy_test.go` |
| POST | `/api/v1/admin/image-drive/copy` | `handleImageDriveCopyStart` |  | admin: admin.image_drive | Super Admin, Admin | `StartImageDriveCopy` | `engines/image_drive_copy_test.go` |
| POST | `/api/v1/admin/image-drive/test` | `handleTestImageDrive` |  | admin: admin.image_drive | Super Admin, Admin | `TestImageDrive` | `engines/image_drive_test.go` |
| GET | `/api/v1/admin/image-drive` | `handleGetImageDrive` |  | admin: admin.image_drive | Super Admin, Admin | `GetImageDrive` | `engines/image_drive_test.go` |
| POST | `/api/v1/admin/image-drive` | `handleSaveImageDrive` |  | admin: admin.image_drive | Super Admin, Admin | `SaveImageDrive` | `engines/image_drive_copy_test.go` +4 |
| GET | `/api/v1/images/drop` | `handleGetDropImages` |  | signed-in: images.default | every signed-in role | `ImageStorage` | **none** |
| POST | `/api/v1/images/drop` | `handleDropImage` |  | signed-in: images.default | every signed-in role | `MatchCatalogImage`, `SaveOwnerImage` | `engines/owner_images_test.go` +3 |
| POST | `/api/v1/images/main` | `handleOwnerImageAction` |  | signed-in: images.default | every signed-in role | `MediaOwner`, `SetMainImage` +1 | `engines/pim_ai_photos_test.go` |
| POST | `/api/v1/images/remove` | `handleOwnerImageAction` |  | signed-in: images.default | every signed-in role | `MediaOwner`, `SetMainImage` +1 | `engines/pim_ai_photos_test.go` |
| GET | `/api/v1/images/{id}/file` | `handleImageFile` |  | signed-in: images.default | every signed-in role | `ReadMediaFile` | `engines/image_drive_copy_test.go` +4 |
| GET | `/api/v1/images/{id}/thumbnail` | `handleImageThumbnail` |  | signed-in: images.default | every signed-in role | `ReadMediaThumbnail`, `ReadMediaFile` | `engines/image_drive_copy_test.go` +4 |
| GET | `/api/v1/images` | `handleListOwnerImages` |  | signed-in: images.default | every signed-in role | `ImageOwnerDoctype`, `ItemImagesOrDesign` +1 | `engines/image_drive_test.go` +1 |
| POST | `/api/v1/images` | `handleUploadOwnerImage` |  | signed-in: images.default | every signed-in role | `ImageOwnerDoctype`, `SaveOwnerImage` | `engines/pim_ai_photo_attempts_test.go` +2 |
| GET | `/api/v1/procurement/purchase-order/{id}/images` | `handleGetPOImages` | procurement | signed-in: procurement.default | every signed-in role | `GetPOImages` | `engines/image_drive_test.go` |
| POST | `/api/v1/procurement/purchase-order/{id}/images` | `handleUploadPOImage` | procurement | signed-in: procurement.default | every signed-in role | `SavePOImage` | `engines/image_drive_test.go` |

### `public/view-import-jobs.js`

Owners: M28. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/import-jobs/{id}/failed-rows.csv` | `handleImportJobFailedRows` |  | signed-in: import.default | every signed-in role | `ImportJobTargetDoctype`, `ImportJobFailedRowsCSV` | `engines/import_reconcile_bld032_test.go` +1 |
| POST | `/api/v1/import-jobs/{id}/resume` | `handleResumeImportJob` |  | signed-in: import.default | every signed-in role | `ImportJobTargetDoctype`, `ResumeImportJob` +2 | `engines/import_file_retention_test.go` +3 |
| GET | `/api/v1/import-jobs/{id}` | `handleImportJobSummary` |  | signed-in: import.default | every signed-in role | `ImportJobTargetDoctype`, `ImportJobSummary` | `engines/import_file_retention_test.go` +3 |

### `public/view-import-modal.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/import/{doctype}/template` | `handleGetImportTemplate` |  | signed-in: import.default | every signed-in role | `GenerateCSVTemplate`, `GenerateItemFamilyCSVTemplate` +1 | `internal/server/handlers_import_staging_test.go` +3 |
| POST | `/api/v1/import/{doctype}` | `handleBulkImport` |  | signed-in: import.default | every signed-in role | `BulkImportCSVContext`, `NamedUpload` +2 | `internal/server/admission_till_write_test.go` +10 |
| POST | `/api/v1/pos/offers/item-lists` | `handleOfferItemListImport` |  | signed-in: pos.default | every signed-in role | `ImportOfferItemLists`, `NamedUpload` | `internal/server/admission_till_write_test.go` +2 |
| POST | `/api/v1/pos/offers/preview` | `handlePOSOffersPreview` |  | signed-in: pos.default | every signed-in role | `CouponEntryLocked`, `EvaluatePOSOffers` +2 | `engines/loyalty_block_test.go` +3 |

### `public/view-import-staging.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/addons` | `handleListAddons` |  | admin: admin.api-credentials | Super Admin, Admin | `ListAddons` | **none** |
| POST | `/api/v1/addons` | `handleRequestAddon` |  | admin: admin.api-credentials | Super Admin, Admin | `RequestAddon` | `engines/addons_test.go` |
| GET | `/api/v1/availability` | `handleGetAvailability` |  | signed-in: availability.default | every signed-in role | `AvailableToSellMany`, `DesignNumbersOf` +3 | `internal/server/search_item_design_number_test.go` +10 |
| GET | `/api/v1/branding` | `handleBranding` |  | public: version.default | anyone | `GetBranding` | `internal/server/ratelimit_test.go` +1 |
| POST | `/api/v1/checkout` | `handleCheckout` |  | signed-in: checkout.default | every signed-in role | `ValidatePOSSellableLocation`, `SessionForSale` +43 | `internal/server/admission_till_write_test.go` +100 |
| GET | `/api/v1/data-quality` | `handleListDataQuality` |  | signed-in: master.data-quality | every signed-in role | `ListDataQualityIssues` | `engines/data_quality_queue_test.go` |
| GET | `/api/v1/doc-find` | `handleDocFind` |  | signed-in: doc.default | every signed-in role | - | `internal/server/doc_find_test.go` +1 |
| GET | `/api/v1/grn-steps` | `handleGRNStepsInbox` | procurement | signed-in: procurement.default | every signed-in role | `GRNStepAllowed`, `ListGRNInbox` +1 | `engines/grn_inbox_stage148_49_test.go` +10 |
| GET | `/api/v1/heals` | `handleListHeals` |  | signed-in: master.data-healer | every signed-in role | `ListHeals`, `IsSuperAdmin` | `internal/server/handlers_data_healer_test.go` +11 |
| GET | `/api/v1/health` | `handleHealth` |  | public: health.default | anyone | - | `internal/server/pool_exhaustion_49105_test.go` |
| GET | `/api/v1/images` | `handleListOwnerImages` |  | signed-in: images.default | every signed-in role | `ImageOwnerDoctype`, `ItemImagesOrDesign` +1 | `engines/image_drive_test.go` +1 |
| POST | `/api/v1/images` | `handleUploadOwnerImage` |  | signed-in: images.default | every signed-in role | `ImageOwnerDoctype`, `SaveOwnerImage` | `engines/pim_ai_photo_attempts_test.go` +2 |
| GET | `/api/v1/import-batches` | `handleImportBatchList` |  | signed-in: import.default | every signed-in role | `ListImportBatches` | `internal/server/handlers_import_staging_test.go` +1 |
| POST | `/api/v1/import-batches` | `handleImportBatchCreate` |  | signed-in: import.default | every signed-in role | `StageImportBatchFromUploadWithColumns`, `ParseImportColumnPicks` +2 | `internal/server/handlers_import_staging_test.go` +2 |
| POST | `/api/v1/import/{doctype}` | `handleBulkImport` |  | signed-in: import.default | every signed-in role | `BulkImportCSVContext`, `NamedUpload` +2 | `internal/server/admission_till_write_test.go` +10 |
| GET | `/api/v1/inbox` | `handleTaskInbox` |  | signed-in: approval.default | every signed-in role | `RequireModules`, `ListTaskInbox` | `internal/server/mfa_tiers_test.go` +12 |
| GET | `/api/v1/jobs` | `handleListJobs` |  | signed-in: jobs.view | Super Admin, Admin, Administrator, Auditor | `ListJobs` | `internal/server/tenant_harness_test.go` +2 |
| ANY | `/api/v1/labels` | `handleLabels` |  | signed-in: labels.default | every signed-in role | `GetLabels`, `SaveLabel` +3 | `internal/server/screen_burst_test.go` +2 |
| GET | `/api/v1/localization` | `handleGetLocalization` |  | signed-in: localization.default | every signed-in role | `GetLocalizationInfo` | `internal/server/date_order_test.go` +1 |
| POST | `/api/v1/login` | `handleLogin` |  | public: login.default | anyone | `IsSandboxExpired`, `TenantIsOperational` +14 | `internal/server/auth_test.go` +36 |
| GET | `/api/v1/me` | `handleGetProfile` |  | signed-in: me.default | every signed-in role | `CompanyDisplayName`, `GetSettingBool` +1 | `internal/server/admin_password_reset_test.go` +13 |
| PUT | `/api/v1/me` | `handleUpdateProfile` |  | signed-in: me.default | every signed-in role | `SendRecoveryEmailChangedNotice` | `internal/server/admin_password_reset_test.go` +4 |
| POST | `/api/v1/orders` | `handleCreateSalesOrder` | oms | signed-in: oms.default | every signed-in role | `FindSalesOrderByChannelRef`, `CreateSalesOrder` +1 | `internal/server/ai_access_stage148_37_test.go` +18 |
| ANY | `/api/v1/prefix` | `handlePrefix` |  | signed-in: prefix.default | every signed-in role | `ListNumberSeries`, `SaveNumberSeries` | `engines/number_series_deleted_store_test.go` +2 |
| GET | `/api/v1/ready` | `handleReadiness` |  | public: health.default | anyone | - | **none** |
| GET | `/api/v1/reason-codes` | `handleListReasonCodes` |  | signed-in: doc.default | every signed-in role | `ListReasonCodes`, `ReasonCodesRequired` +1 | `engines/import_migration_test.go` +11 |
| POST | `/api/v1/reserve` | `handleCreateReservation` |  | signed-in: reserve.default | every signed-in role | `CreateReservation` | `engines/engines_test.go` +10 |
| POST | `/api/v1/returns` | `handleCreateReturnRequest` | oms | signed-in: oms.default | every signed-in role | `RoleHasCapability`, `ValidateReturnReason` +2 | `internal/server/returns_test.go` +7 |
| ANY | `/api/v1/sequence` | `handleSequence` |  | signed-in: sequence.default | every signed-in role | `GenerateSequence` | `engines/document_numbering_test.go` +6 |
| GET | `/api/v1/stock-age-inspections` | `handleStockAgeInspections` | quality | signed-in: quality.default | every signed-in role | `UserStoreAccess`, `ListStockAgeInspections` +1 | `internal/server/quality_stock_age_off_test.go` +3 |
| POST | `/api/v1/stock-age-inspections` | `handleStockAgeInspections` | quality | signed-in: quality.default | every signed-in role | `UserStoreAccess`, `ListStockAgeInspections` +1 | `internal/server/quality_stock_age_off_test.go` +3 |
| GET | `/api/v1/stock-locations` | `handleStockLocations` |  | signed-in: inventory.default | every signed-in role | `ListStockLocations`, `ListStores` +4 | `engines/inventory_stock_location_split_test.go` +6 |
| POST | `/api/v1/stock-locations` | `handleStockLocations` |  | admin: admin.stock_locations | Super Admin, Admin | `ListStockLocations`, `ListStores` +4 | `engines/inventory_stock_location_split_test.go` +6 |
| GET | `/api/v1/stock-requests` | `handleListStockRequests` | inventory | signed-in: inventory.default | every signed-in role | `ListStockRequests` | `engines/inventory_stock_requests_test.go` |
| POST | `/api/v1/stock-requests` | `handleCreateStockRequest` | inventory | signed-in: inventory.default | every signed-in role | `CreateStockRequest` | `engines/inventory_stock_requests_test.go` +1 |
| GET | `/api/v1/uploads/{id}` | `handleUploadGet` |  | signed-in: import.default | every signed-in role | `GetResumableUpload` | `internal/server/handlers_import_staging_test.go` +1 |
| PUT | `/api/v1/uploads/{id}` | `handleUploadPiece` |  | signed-in: import.default | every signed-in role | `PutResumableUploadPiece` | `internal/server/handlers_import_staging_test.go` +1 |
| POST | `/api/v1/uploads` | `handleUploadStart` |  | signed-in: import.default | every signed-in role | `StartResumableUpload` | `internal/server/handlers_import_staging_test.go` +1 |
| GET | `/api/v1/version` | `handleVersion` |  | public: version.default | anyone | - | `internal/server/server_test.go` +1 |

### `public/view-inbox.js`

Screens: Approvals (`#/view/approvals`; help: Open a shop and make your first sale, verified 2026-11-15; Finance & Tax, verified 2026-11-15; Point of Sale, verified 2026-11-16; Procurement, verified 2026-12-03; Security, Roles & Approvals, verified 2026-11-15; A day in finance, verified 2026-11-24; A day as a store manager, verified 2026-11-24).  
Owners: Shared contract across M01–M30. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/inbox` | `handleTaskInbox` |  | signed-in: approval.default | every signed-in role | `RequireModules`, `ListTaskInbox` | `internal/server/mfa_tiers_test.go` +12 |

### `public/view-integration-credentials.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/clevertap/credentials` | `handleGetCleverTapCredentials` |  | signed-in: clevertap.default | every signed-in role | `GetCleverTapCredentials` | `internal/server/credentials_test.go` |
| POST | `/api/v1/clevertap/credentials` | `handleCleverTapCredentials` |  | signed-in: clevertap.default | every signed-in role | `SaveCleverTapCredentialBy` | `internal/server/credentials_test.go` +1 |
| POST | `/api/v1/integrations/credentials/active` | `handleSetConnectorCredentialActive` |  | admin: admin.integrations | Super Admin, Admin | `SetConnectorCredentialActive` | `internal/server/connector_credentials_screen_4985c_test.go` +1 |
| POST | `/api/v1/integrations/credentials/disconnect` | `handleConnectorDisconnect` |  | admin: admin.integrations | Super Admin, Admin | `DisconnectConnectorCredentialContext` | `engines/connector_disconnect_test.go` |
| POST | `/api/v1/integrations/credentials/rotate` | `handleRotateConnectorCredential` |  | admin: admin.integrations | Super Admin, Admin | `RotateConnectorCredential` | `internal/server/connector_credentials_screen_4985c_test.go` +1 |
| GET | `/api/v1/integrations/credentials` | `handleListConnectorCredentials` |  | admin: admin.integrations | Super Admin, Admin | `ListConnectorCredentials`, `CourierProviderNames` | `internal/server/connector_credentials_screen_4985c_test.go` +3 |
| GET | `/api/v1/marketplace/channels/{channel}/credentials` | `handleChannelConnectorCredentials` | oms / oms_integration | signed-in: oms.default | every signed-in role | `LoadChannelRuntimeConfig`, `GetChannelCredentialInfo` +2 | `engines/channel_buffer_test.go` +8 |
| POST | `/api/v1/marketplace/channels/{channel}/credentials` | `handleChannelConnectorCredentials` | oms / oms_integration | signed-in: oms.default | every signed-in role | `LoadChannelRuntimeConfig`, `GetChannelCredentialInfo` +2 | `engines/channel_buffer_test.go` +8 |
| GET | `/api/v1/marketplace/couriers/{provider}/credentials` | `handleCourierCredentials` | oms / oms_integration | signed-in: oms.default | every signed-in role | `GetCourierCredentialInfo`, `SaveCourierCredentialBy` | `internal/server/credentials_test.go` |
| POST | `/api/v1/marketplace/couriers/{provider}/credentials` | `handleCourierCredentials` | oms / oms_integration | signed-in: oms.default | every signed-in role | `GetCourierCredentialInfo`, `SaveCourierCredentialBy` | `internal/server/credentials_test.go` |

### `public/view-inventory-erp.js`

Owners: M07, M10, M20. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/inventory/adjustments/preview` | `handlePreviewInventoryAdjustment` | inventory | signed-in: inventory.default | every signed-in role | `PreviewInventoryAdjustment` | `engines/gst_inclusive_grn_test.go` |
| POST | `/api/v1/inventory/adjustments/{id}/post` | `handlePostInventoryAdjustment` | inventory | signed-in: inventory.default | every signed-in role | `StoreAppManagerRole`, `RefreshAdjustmentSnapshot` +1 | `internal/server/admission_till_write_test.go` +4 |
| POST | `/api/v1/inventory/adjustments/{id}/reverse` | `handleReverseInventoryAdjustment` | inventory | signed-in: inventory.default | every signed-in role | `ReverseInventoryAdjustment`, `DocumentNumber` | `engines/customer_reference_test.go` +5 |
| POST | `/api/v1/inventory/adjustments` | `handleCreateInventoryAdjustment` | inventory | signed-in: inventory.default | every signed-in role | `CreateInventoryAdjustment`, `DocumentNumber` | `engines/customer_reference_test.go` +5 |
| POST | `/api/v1/inventory/challans/{id}/cancel` | `handleCancelDeliveryChallan` | inventory | signed-in: inventory.default | every signed-in role | `CancelDeliveryChallan` | `engines/gst_inclusive_grn_test.go` +1 |
| POST | `/api/v1/inventory/challans/{id}/dispatch` | `handleDispatchDeliveryChallan` | inventory | signed-in: inventory.default | every signed-in role | `DispatchDeliveryChallan` | `internal/server/locked_record_test.go` +1 |
| POST | `/api/v1/inventory/challans/{id}/return` | `handleReturnDeliveryChallan` | inventory | signed-in: inventory.default | every signed-in role | `ReceiveChallanReturn` | `engines/gst_inclusive_grn_test.go` |
| POST | `/api/v1/inventory/challans/{id}/write-off` | `handleRequestChallanWriteOff` | inventory | signed-in: inventory.default | every signed-in role | `RequestChallanWriteOff` | `engines/gst_inclusive_grn_test.go` |
| POST | `/api/v1/inventory/challans` | `handleCreateDeliveryChallan` | inventory | signed-in: inventory.default | every signed-in role | `CreateDeliveryChallan`, `DocumentNumber` | `internal/server/locked_record_test.go` +3 |
| GET | `/api/v1/inventory/dashboard` | `handleInventoryDashboard` | inventory | signed-in: inventory.default | every signed-in role | `InventoryDashboard`, `RoleMaySeeCost` | `internal/server/inventory_stock_test.go` +2 |
| POST | `/api/v1/inventory/material-requests/{id}/issue` | `handleIssueMaterial` | inventory | signed-in: inventory.default | every signed-in role | `IssueMaterial` | `internal/server/inventory_material_issue_access_test.go` +1 |
| POST | `/api/v1/inventory/material-requests/{id}/return` | `handleReturnMaterial` | inventory | signed-in: inventory.default | every signed-in role | `ReturnMaterial`, `DocumentNumber` | `engines/customer_reference_test.go` +2 |
| POST | `/api/v1/inventory/material-requests` | `handleCreateMaterialRequest` | inventory | signed-in: inventory.default | every signed-in role | `CreateMaterialRequest`, `DocumentNumber` | `engines/customer_reference_test.go` +2 |
| POST | `/api/v1/inventory/mrp-changes/{id}/cancel` | `handleCancelMRPChange` | inventory | signed-in: inventory.default | every signed-in role | `CancelMRPChange` | `engines/inventory_test.go` |
| POST | `/api/v1/inventory/mrp-changes` | `handleCreateMRPChange` | inventory | signed-in: inventory.default | every signed-in role | `CreateMRPChange`, `DocumentNumber` | `engines/customer_reference_test.go` +2 |
| GET | `/api/v1/reports/run/{id}` | `handleRunReport` | reports | signed-in: reports.default | every signed-in role | `WithReportPage`, `RunReportWithControlTotals` +5 | `internal/server/module_manifest_test.go` +16 |

### `public/view-inventory-planning.js`

Screens: Planning (`#/view/inventory-planning`; help: Network planning, verified 2026-11-29).  
Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/planning/daily-position/rebuild` | `handleRebuildDailyPosition` | inventory | signed-in: inventory.default | every signed-in role | `QueueDailyPositionRebuild` | **none** |
| POST | `/api/v1/planning/lines/approve` | `handleApprovePlanningLines` | inventory | signed-in: inventory.default | every signed-in role | `ApprovePlanningProposals` | `engines/planning_run_test.go` +1 |
| POST | `/api/v1/planning/lines/{id}/review` | `handleReviewPlanningLine` | inventory | signed-in: inventory.default | every signed-in role | `ReviewPlanningProposal` | **none** |
| GET | `/api/v1/planning/lines` | `handleListPlanningLines` | inventory | signed-in: inventory.default | every signed-in role | `ListPlanningProposals` | `engines/planning_run_test.go` |
| POST | `/api/v1/planning/proposals/reject` | `handleRejectSupplyProposals` | inventory | signed-in: inventory.default | every signed-in role | `RejectSupplyProposals` | `engines/supply_proposals_test.go` |
| POST | `/api/v1/planning/readiness/clear` | `handlePlanningReadinessExclusion` | inventory | signed-in: inventory.default | every signed-in role | `ClearReadinessExclusion`, `ExcludeReadinessIssue` | **none** |
| POST | `/api/v1/planning/readiness/exclude` | `handlePlanningReadinessExclusion` | inventory | signed-in: inventory.default | every signed-in role | `ClearReadinessExclusion`, `ExcludeReadinessIssue` | **none** |
| GET | `/api/v1/planning/readiness` | `handlePlanningReadiness` | inventory | signed-in: inventory.default | every signed-in role | `PlanningReadiness` | **none** |
| GET | `/api/v1/planning/runs/{id}` | `handleGetPlanningRun` | inventory | signed-in: inventory.default | every signed-in role | `GetPlanningRun` | **none** |
| GET | `/api/v1/planning/runs` | `handleListPlanningRuns` | inventory | signed-in: inventory.default | every signed-in role | `ListPlanningRuns` | **none** |
| POST | `/api/v1/planning/runs` | `handlePlanningRunNow` | inventory | signed-in: inventory.default | every signed-in role | `RunPlanning` | `engines/planning_run_test.go` |

### `public/view-item-form.js`

Owners: M02, M14. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/inventory/adjustments` | `handleCreateInventoryAdjustment` | inventory | signed-in: inventory.default | every signed-in role | `CreateInventoryAdjustment`, `DocumentNumber` | `engines/customer_reference_test.go` +5 |
| GET | `/api/v1/inventory/attribute-map/suggest` | `handleSuggestAttributeMap` |  | signed-in: doc.default | every signed-in role | `SuggestAttributeMap` | **none** |
| POST | `/api/v1/inventory/attribute-value` | `handleAddItemAttributeValue` |  | signed-in: doc.default | every signed-in role | `AddDesignAttributeValue`, `MapAttributeValueToItemName` | `engines/item_master_test.go` +1 |
| POST | `/api/v1/inventory/challans` | `handleCreateDeliveryChallan` | inventory | signed-in: inventory.default | every signed-in role | `CreateDeliveryChallan`, `DocumentNumber` | `internal/server/locked_record_test.go` +3 |
| POST | `/api/v1/inventory/consumption` | `handlePostConsumptionEntry` | inventory | signed-in: inventory.default | every signed-in role | `CanonicalRole`, `PostConsumptionEntry` | `engines/admin_role_test.go` +3 |
| GET | `/api/v1/inventory/dashboard` | `handleInventoryDashboard` | inventory | signed-in: inventory.default | every signed-in role | `InventoryDashboard`, `RoleMaySeeCost` | `internal/server/inventory_stock_test.go` +2 |
| GET | `/api/v1/inventory/item-attributes` | `handleGetItemAttributes` |  | signed-in: doc.default | every signed-in role | `ItemAttributesFor` | `engines/item_master_test.go` |
| POST | `/api/v1/inventory/item-setup/fields/list` | `handleCreateItemFieldList` |  | signed-in: doc.default | every signed-in role | `CreateAttributeListFromField` | `engines/item_master_test.go` |
| PUT | `/api/v1/inventory/item-setup/fields` | `handleSaveItemFieldRules` |  | signed-in: doc.default | every signed-in role | `SaveItemFieldRules`, `ItemFieldRules` | `engines/item_master_test.go` |
| GET | `/api/v1/inventory/item-setup` | `handleGetItemSetup` |  | signed-in: doc.default | every signed-in role | `PreviewItemName`, `PreviewItemAlias` +3 | `engines/item_alias_test.go` +1 |
| POST | `/api/v1/inventory/material-requests` | `handleCreateMaterialRequest` | inventory | signed-in: inventory.default | every signed-in role | `CreateMaterialRequest`, `DocumentNumber` | `engines/customer_reference_test.go` +2 |
| POST | `/api/v1/inventory/mrp-changes` | `handleCreateMRPChange` | inventory | signed-in: inventory.default | every signed-in role | `CreateMRPChange`, `DocumentNumber` | `engines/customer_reference_test.go` +2 |
| GET | `/api/v1/inventory/piece-holds` | `handleListPieceHolds` | inventory | signed-in: inventory.default | every signed-in role | `GetSettingBool`, `ListPieceHolds` | `engines/import_migration_test.go` +10 |
| POST | `/api/v1/inventory/piece-holds` | `handlePlacePieceHold` | inventory | signed-in: inventory.default | every signed-in role | `GetSerial`, `PlacePieceHold` | `engines/piece_hold_stage148_41_test.go` +2 |
| GET | `/api/v1/inventory/stock` | `handleInventoryStock` | inventory | signed-in: inventory.default | every signed-in role | `GetSettingInt`, `InventoryStockPage` | `internal/server/inventory_stock_test.go` +9 |
| POST | `/api/v1/inventory/treatment-correction/apply` | `handleTreatmentCorrectionApply` |  | signed-in: doc.default | every signed-in role | `ApplyTreatmentCorrection` | `engines/item_master_test.go` |
| POST | `/api/v1/inventory/treatment-correction/preview` | `handleTreatmentCorrectionPreview` |  | signed-in: doc.default | every signed-in role | `PreviewTreatmentCorrection` | `engines/item_master_test.go` |

### `public/view-jobwork.js`

Owners: M15, M16. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/manufacturing/subcontract-order/charge` | `handleJobWorkCharge` | manufacturing | signed-in: manufacturing.default | every signed-in role | `PostJobWorkCharge` | `engines/gst_inclusive_grn_test.go` +1 |
| POST | `/api/v1/manufacturing/subcontract-order/receive-lines` | `handleReceiveJobWorkLines` | manufacturing | signed-in: manufacturing.default | every signed-in role | `ReceiveJobWork` | `engines/gst_inclusive_grn_test.go` +4 |
| POST | `/api/v1/manufacturing/subcontract-order/receive` | `handleReceiveSubcontractOrder` | manufacturing | signed-in: manufacturing.default | every signed-in role | `ReceiveFromSubcontractor` | `internal/server/manufacturing_posting_access_test.go` +2 |
| POST | `/api/v1/manufacturing/subcontract-order/send` | `handleSendSubcontractOrder` | manufacturing | signed-in: manufacturing.default | every signed-in role | `SendJobWork` | `engines/gst_inclusive_grn_test.go` +3 |

### `public/view-journal-tools.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/approval/submit` | `handleSubmitApproval` |  | signed-in: approval.default | every signed-in role | `SupplierCodeForUser`, `LoadAttachmentParents` +2 | `internal/server/dast_workflow_abuse_test.go` +39 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/finance/fx-revaluation` | `handleFXRevaluation` |  | signed-in: finance.default | every signed-in role | `RevalueOpenForeignItems` | `engines/currency_fx_test.go` +1 |
| POST | `/api/v1/finance/fx-revaluation` | `handleFXRevaluation` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `RevalueOpenForeignItems` | `engines/currency_fx_test.go` +1 |
| POST | `/api/v1/finance/intercompany-transaction` | `handleCreateIntercompanyTransaction` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `CreateIntercompanyTransaction` | `engines/intercompany_test.go` |

### `public/view-journal.js`

Screens: Journal Vouchers (`#/view/journal-vouchers`; help: Finance & Tax, verified 2026-11-15).  
Owners: M17, M18. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/approval/submit` | `handleSubmitApproval` |  | signed-in: approval.default | every signed-in role | `SupplierCodeForUser`, `LoadAttachmentParents` +2 | `internal/server/dast_workflow_abuse_test.go` +39 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/finance/journal-voucher/{id}/retry-post` | `handleRetryPostJournalVoucher` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `RetryPostApprovedJournalVoucher` | `engines/backdated_posting_test.go` +2 |
| POST | `/api/v1/finance/journal-voucher/{id}/reverse` | `handleReverseJournalVoucher` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `ReverseJournalVoucher` | `engines/atomicity_ledger_test.go` +6 |
| POST | `/api/v1/finance/journal-voucher` | `handleCreateJournalVoucher` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `CreateJournalVoucher` | `internal/server/command_keys_test.go` +18 |
| GET | `/api/v1/finance/trial-balance` | `handleTrialBalance` |  | signed-in: finance.statements | Super Admin, Admin, Administrator, Store Supervisor, Accounts Payable, Accounts Receivable, Accountant, Auditor | `GetTrialBalance` | `internal/server/redteam_authz_test.go` +4 |

### `public/view-loyalty.js`

Screens: Loyalty (`#/view/loyalty`; help: CRM & Loyalty, verified 2026-11-15).  
Owners: M19, M24. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/crm/loyalty-tier-rules` | `handleLoyaltyTierRules` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `GetLoyaltyTierRules`, `SaveLoyaltyTierRuleRenamed` +1 | `engines/loyalty_admin_test.go` +2 |
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| ANY | `/api/v1/loyalty/adjustments` | `handleLoyaltyAdjustments` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListLoyaltyAdjustments`, `CanonicalRole` +1 | `engines/admin_role_test.go` +2 |
| GET | `/api/v1/loyalty/campaigns` | `handleLoyaltyCampaignOverview` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCampaignOverview` | `engines/loyalty_overview_test.go` |
| POST | `/api/v1/loyalty/coupons/generate` | `handleCouponGenerate` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `GenerateCoupons` | `engines/voucher_rules_test.go` |
| GET | `/api/v1/loyalty/coupons/{id}/slip` | `handleCouponSlip` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `CouponSlip` | `engines/voucher_rules_test.go` |
| GET | `/api/v1/loyalty/ledger` | `handleLoyaltyLedger` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `GetLoyaltyBalance`, `GetLoyaltyLedger` | `engines/crm_test.go` +14 |
| POST | `/api/v1/loyalty/transfers/{id}/confirm` | `handleLoyaltyTransferConfirm` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `CanonicalRole`, `ConfirmLoyaltyPointsTransfer` | `engines/admin_role_test.go` +1 |
| ANY | `/api/v1/loyalty/transfers` | `handleLoyaltyTransfers` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `LoyaltyTransfersEnabled`, `ListLoyaltyPointsTransfers` +2 | `engines/admin_role_test.go` +1 |
| GET | `/api/v1/loyalty/vouchers` | `handleLoyaltyVoucherOverview` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListVoucherOverview` | `engines/loyalty_overview_test.go` |
| GET | `/api/v1/pos/customer-context` | `handlePOSCustomerContext` |  | signed-in: pos.default | every signed-in role | `TillCustomerContextFor` | `engines/loyalty_admin_test.go` +3 |
| GET | `/api/v1/reports/run/{id}` | `handleRunReport` | reports | signed-in: reports.default | every signed-in role | `WithReportPage`, `RunReportWithControlTotals` +5 | `internal/server/module_manifest_test.go` +16 |

### `public/view-manufacturing-confirmations.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/manufacturing/confirmations` | `handleListProductionConfirmations` | manufacturing | signed-in: manufacturing.default | every signed-in role | `ListProductionConfirmations` | `internal/server/manufacturing_posting_access_test.go` +1 |

### `public/view-manufacturing.js`

Screens: Manufacturing (`#/view/manufacturing`; help: Manufacturing & MRP, verified 2026-11-15).  
Owners: M15, M16. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/manufacturing/acknowledge-bom-variance` | `handleAcknowledgeBOMVariance` | manufacturing | signed-in: manufacturing.default | every signed-in role | `AcknowledgeBOMVariance` | `internal/server/supply_state_bom_variance_test.go` +1 |
| POST | `/api/v1/manufacturing/complete` | `handleCompleteProductionOrder` | manufacturing | signed-in: manufacturing.default | every signed-in role | `CompleteProductionOrder` | `internal/server/manufacturing_posting_access_test.go` +4 |
| POST | `/api/v1/manufacturing/confirm-operation` | `handleConfirmProductionOperation` | manufacturing | signed-in: manufacturing.default | every signed-in role | `ConfirmOperationRecorded` | `internal/server/manufacturing_confirm_replay_test.go` +2 |
| POST | `/api/v1/manufacturing/issue-material` | `handleIssueProductionMaterial` | manufacturing | signed-in: manufacturing.default | every signed-in role | `IssueProductionMaterial` | `internal/server/manufacturing_posting_access_test.go` +8 |
| GET | `/api/v1/manufacturing/material-plan` | `handleProductionMaterialPlan` | manufacturing | signed-in: manufacturing.default | every signed-in role | `ProductionOrderMaterialPlan`, `ProductionMaterialPlan` | `engines/manufacturing_material_plan_test.go` |
| GET | `/api/v1/manufacturing/mrp-suggestions` | `handleMRPSuggestions` | manufacturing | signed-in: manufacturing.default | every signed-in role | `GetSettingInt`, `GetMRPSuggestions` | `internal/server/manufacturing_posting_access_test.go` +7 |
| POST | `/api/v1/manufacturing/partial-complete` | `handlePartialCompleteProductionOrder` | manufacturing | signed-in: manufacturing.default | every signed-in role | `ReportPartialCompletion` | `internal/server/manufacturing_posting_access_test.go` +6 |
| GET | `/api/v1/manufacturing/production-schedule` | `handleGetProductionSchedule` | manufacturing | signed-in: manufacturing.default | every signed-in role | `GetProductionSchedule` | `internal/server/manufacturing_posting_access_test.go` +2 |
| POST | `/api/v1/manufacturing/record-actual-cost` | `handleRecordActualProductionCost` | manufacturing | signed-in: manufacturing.default | every signed-in role | `RecordActualProductionCost` | `internal/server/manufacturing_posting_access_test.go` +1 |
| POST | `/api/v1/manufacturing/rework` | `handleSendProductionToRework` | manufacturing | signed-in: manufacturing.default | every signed-in role | `SendToRework` | `internal/server/manufacturing_posting_access_test.go` +1 |
| POST | `/api/v1/manufacturing/scrap` | `handlePostProductionScrap` | manufacturing | signed-in: manufacturing.default | every signed-in role | `PostScrap` | `internal/server/manufacturing_posting_access_test.go` +2 |

### `public/view-market-harvest.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/pim/market-harvest` | `handlePIMMarketHarvest` | pim | signed-in: pim.default | every signed-in role | `MyntraHarvestRuns`, `MyntraHarvestStatus` | `engines/pim_market_harvest_test.go` |

### `public/view-master-recode.js`

Owners: M02, M14. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/master-codes/Location/code` | `handleLocationCodeChange` |  | admin: admin.master-codes | Super Admin, Admin | `ApplyLocationCodeChange`, `PlanLocationCodeChange` | `engines/location_code_change_test.go` |
| POST | `/api/v1/master-codes/Location/code` | `handleLocationCodeChange` |  | admin: admin.master-codes | Super Admin, Admin | `ApplyLocationCodeChange`, `PlanLocationCodeChange` | `engines/location_code_change_test.go` |
| GET | `/api/v1/master-codes/{doctype}/clean` | `handleMasterCodeClean` |  | admin: admin.master-codes | Super Admin, Admin | `NewMasterCodeFormat`, `ApplyMasterRecode` +2 | `engines/location_cost_center_test.go` +2 |
| POST | `/api/v1/master-codes/{doctype}/clean` | `handleMasterCodeClean` |  | admin: admin.master-codes | Super Admin, Admin | `NewMasterCodeFormat`, `ApplyMasterRecode` +2 | `engines/location_cost_center_test.go` +2 |

### `public/view-migration-history.js`

Screens: Migration history (`#/view/migration-history`; help: Settings and configuration, verified 2026-11-16).  
Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/admin/migration/history` | `handleHistoryRuns` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | `ListHistoryRuns` | `internal/server/handlers_import_migration_history_test.go` +1 |
| POST | `/api/v1/admin/migration/history` | `handleHistoryRunCreate` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | `StartHistoryRun` | `internal/server/handlers_import_migration_history_test.go` +1 |

### `public/view-migration.js`

Screens: Migration (`#/view/migration`; help: Settings and configuration, verified 2026-11-16).  
Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/admin/migration/runs` | `handleMigrationRuns` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | `ListMigrationRuns` | `internal/server/handlers_import_migration_test.go` |
| POST | `/api/v1/admin/migration/runs` | `handleMigrationRunCreate` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | `StartMigrationRun` | `internal/server/handlers_import_migration_test.go` +1 |

### `public/view-offline-sales.js`

Screens: Offline Sales (`#/view/offline-sales`; help: Point of Sale, verified 2026-11-16).  
Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/pos/offline-sales/{id}/reject` | `handleRejectOfflineSale` |  | signed-in: pos.offline_validate | Super Admin, Admin, Administrator, Store Supervisor | `DecideOfflineSale` | `internal/server/pos_offline_sales_held_test.go` |
| POST | `/api/v1/pos/offline-sales/{id}/validate` | `handleValidateOfflineSale` |  | signed-in: pos.offline_validate | Super Admin, Admin, Administrator, Store Supervisor | `DecideOfflineSale` | `internal/server/pos_offline_sales_held_test.go` +1 |
| GET | `/api/v1/pos/offline-sales/{id}` | `handleGetOfflineSale` |  | signed-in: pos.offline_validate | Super Admin, Admin, Administrator, Store Supervisor | `GetOfflineSale` | `internal/server/pos_offline_sales_held_test.go` |
| GET | `/api/v1/pos/offline-sales` | `handleListOfflineSales` |  | signed-in: pos.offline_validate | Super Admin, Admin, Administrator, Store Supervisor | `UserStoreAccess`, `ListOfflineSales` | `internal/server/admission_till_write_test.go` +2 |

### `public/view-oms-channels.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/oms/channels-dashboard/{channel}/drift` | `handleChannelStockDrift` | oms / oms_integration | signed-in: oms.default | every signed-in role | `ChannelStockDrift` | `engines/channel_online_selling_test.go` |
| GET | `/api/v1/oms/channels-dashboard` | `handleChannelsDashboard` | oms / oms_integration | signed-in: oms.default | every signed-in role | `ChannelsDashboard` | `engines/channel_online_selling_test.go` |
| POST | `/api/v1/oms/online-selling/csv` | `handleOnlineStockCSV` | oms / oms_integration | signed-in: oms.default | every signed-in role | `ApplyOnlineStockCSV` | `internal/server/request_envelope_test.go` +1 |
| POST | `/api/v1/oms/online-selling/stock-sync` | `handleOnlineStockSync` | oms / oms_integration | signed-in: oms.default | every signed-in role | `SetOnlineStockSyncByFilter`, `SetOnlineStockSync` | `internal/server/request_envelope_test.go` +1 |
| GET | `/api/v1/oms/online-selling` | `handleOnlineSelling` | oms / oms_integration | signed-in: oms.default | every signed-in role | `OnlineSelling` | `engines/channel_online_selling_test.go` |

### `public/view-oms-freight.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/oms/carrier-claims/{id}/move` | `handleMoveCarrierClaim` | oms | signed-in: oms.default | every signed-in role | `MoveCarrierClaim` | `engines/oms_freight_test.go` |
| POST | `/api/v1/oms/carrier-claims` | `handleRaiseCarrierClaim` | oms | signed-in: oms.default | every signed-in role | `RaiseCarrierClaim` | `engines/oms_freight_test.go` |
| POST | `/api/v1/oms/freight/reconcile` | `handleReconcileFreightInvoices` | oms | signed-in: oms.default | every signed-in role | `ReconcileFreightInvoices` | `engines/oms_freight_test.go` |

### `public/view-oms-steps.js`

Owners: M12, M13, M28. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/fulfillment/task/transition` | `handleFulfillmentTaskTransition` | wms_integration | signed-in: wms.default | every signed-in role | `RejectFulfillmentTask`, `TransitionTaskStatus` +2 | `internal/server/wms_store_scope_test.go` +12 |
| GET | `/api/v1/marketplace/couriers/rates` | `handleCourierRates` | oms / oms_integration | signed-in: oms.default | every signed-in role | `ShopCourierRates` | `engines/courier_test.go` |
| POST | `/api/v1/marketplace/couriers/{provider}/resolve` | `handleCourierResolveBooking` | oms / oms_integration | signed-in: oms.default | every signed-in role | `ResolveUnconfirmedCourierStep`, `ResolveUnconfirmedCourierBooking` | `internal/server/courier_resolve_47118a_test.go` +4 |
| POST | `/api/v1/marketplace/logistics/book` | `handleLogisticsBook` | oms / oms_integration | signed-in: oms.default | every signed-in role | `IsEasyShipOrder`, `CheckCourierServiceability` +2 | `internal/server/wms_store_scope_test.go` +7 |
| POST | `/api/v1/marketplace/logistics/manifest/handover` | `handleHandoverManifest` | oms / oms_integration | signed-in: oms.default | every signed-in role | `HandoverManifest` | `internal/server/wms_store_scope_test.go` +6 |
| POST | `/api/v1/marketplace/logistics/manifest` | `handleGenerateManifest` | oms / oms_integration | signed-in: oms.default | every signed-in role | `LocationOutOfScope`, `LocationOutOfScopeMessage` +1 | `internal/server/wms_store_scope_test.go` +8 |
| POST | `/api/v1/marketplace/logistics/rto` | `handleShipmentRTO` | oms / oms_integration | signed-in: oms.default | every signed-in role | `RecordRTO` | `internal/server/wms_store_scope_test.go` +1 |
| POST | `/api/v1/marketplace/logistics/tracking` | `handleShipmentTracking` | oms / oms_integration | signed-in: oms.default | every signed-in role | `RecordDeliveryEvent` | `internal/server/wms_store_scope_test.go` +3 |
| POST | `/api/v1/oms/backorders/release` | `handleReleaseBackorders` | oms | signed-in: oms.default | every signed-in role | `ReleaseBackorders` | `engines/channel_fba_test.go` +1 |
| POST | `/api/v1/oms/gate-passes/{id}/complete` | `handleGatePassTransition` | oms | signed-in: oms.default | every signed-in role | `IssueGatePass`, `CompleteGatePass` +1 | `engines/shipping_package_test.go` |
| POST | `/api/v1/oms/gate-passes/{id}/issue` | `handleGatePassTransition` | oms | signed-in: oms.default | every signed-in role | `IssueGatePass`, `CompleteGatePass` +1 | `engines/shipping_package_test.go` |
| GET | `/api/v1/oms/gate-passes` | `handleSearchGatePasses` | oms | signed-in: oms.default | every signed-in role | `SearchGatePasses` | `engines/shipping_package_test.go` |
| POST | `/api/v1/oms/gate-passes` | `handleCreateGatePass` | oms | signed-in: oms.default | every signed-in role | `LocationOutOfScope`, `LocationOutOfScopeMessage` +1 | `engines/scope_policy_test.go` +1 |
| POST | `/api/v1/oms/orders/bulk` | `handleOMSBulkAction` | oms | signed-in: oms.default | every signed-in role | `BulkOrderAction` | `engines/oms_console_test.go` +1 |
| GET | `/api/v1/oms/orders/search` | `handleOMSOrderSearch` | oms | signed-in: oms.default | every signed-in role | `SearchOrdersGlobal` | `engines/oms_console_test.go` |
| GET | `/api/v1/oms/orders/{id}` | `handleOMSOrderDetail` | oms | signed-in: oms.default | every signed-in role | `GetOrderConsoleDetail` | `engines/b2b_pricing_test.go` +2 |
| GET | `/api/v1/oms/orders` | `handleOMSOrderList` | oms | signed-in: oms.default | every signed-in role | `ListOrdersForConsole` | `engines/oms_console_test.go` |
| GET | `/api/v1/oms/pick-queue` | `handlePickQueue` | oms | signed-in: oms.default | every signed-in role | `PickTasksInPriorityOrder` | `internal/server/oms_pick_queue_store_test.go` |
| POST | `/api/v1/oms/shipping-packages/{id}/invoice` | `handleInvoiceShippingPackage` | oms | signed-in: oms.default | every signed-in role | `GenerateOMSBillForPackage` | `internal/server/wms_store_scope_test.go` +6 |
| POST | `/api/v1/oms/shipping-packages/{id}/update` | `handleUpdateShippingPackage` | oms | signed-in: oms.default | every signed-in role | `UpdateShippingPackage` | `engines/shipping_package_test.go` |
| GET | `/api/v1/oms/shipping-packages` | `handleListShippingPackages` | oms | signed-in: oms.default | every signed-in role | `ListShippingPackages` | **none** |
| POST | `/api/v1/oms/shipping-packages` | `handleCreateShippingPackage` | oms | signed-in: oms.default | every signed-in role | `CreateShippingPackageFromTask` | `engines/oms_bill_once_test.go` +6 |
| POST | `/api/v1/orders/{id}/pickup` | `handleOrderPickup` | oms | signed-in: oms.default | every signed-in role | `PickupOrderStore`, `LocationOutOfScope` +3 | `engines/oms_store_pickup_test.go` +1 |
| POST | `/api/v1/orders/{id}/release-hold` | `handleReleaseOrderHold` | oms | signed-in: oms.default | every signed-in role | `ReleaseOrderHoldAs`, `GetOrderStatus` | `engines/b2b_pricing_test.go` +8 |
| GET | `/api/v1/wms/bin-contents` | `handleBinContents` | wms | signed-in: wms.default | every signed-in role | `GetBinContents` | `engines/wms_bin_move_test.go` |
| POST | `/api/v1/wms/bin-generator` | `handleBinGenerator` | wms | signed-in: wms.default | every signed-in role | `GenerateBins` | `internal/server/bin_generator_test.go` +1 |
| POST | `/api/v1/wms/bin-move` | `handleBinMove` | wms | signed-in: wms.default | every signed-in role | `MoveBinStock` | `engines/flow_block_test.go` +5 |
| GET | `/api/v1/wms/cockpit` | `handleWarehouseCockpit` | wms | signed-in: wms.default | every signed-in role | `GetWarehouseCockpit` | **none** |
| POST | `/api/v1/wms/condition-transition` | `handleBinConditionTransition` | wms | signed-in: wms.default | every signed-in role | `TransitionBinStockConditionForOwner` | `engines/wms_owner_isolation_test.go` |
| GET | `/api/v1/wms/inbound-work` | `handleInboundWork` | wms | signed-in: wms.default | every signed-in role | `InboundWork` | `engines/guide_enhancement_till_close_test.go` +1 |
| POST | `/api/v1/wms/order-owner` | `handleSetOrderOwner` | wms | signed-in: wms.default | every signed-in role | `SetOrderOwner` | `engines/wms_owner_isolation_test.go` |
| GET | `/api/v1/wms/outbound-work` | `handleOutboundWork` | wms | signed-in: wms.default | every signed-in role | `OutboundWork` | `engines/wms_outbound_work_test.go` |
| GET | `/api/v1/wms/owner-availability` | `handleOwnerAvailability` | wms | signed-in: wms.default | every signed-in role | `OwnerAvailableToSell` | `engines/wms_owner_isolation_test.go` |
| POST | `/api/v1/wms/pack-complete` | `handlePackCompleteValidated` |  | signed-in: wms.default | every signed-in role | `CompletePackTaskWithValidation` | `internal/server/wms_store_scope_test.go` |
| POST | `/api/v1/wms/pack-scan` | `handlePackScan` |  | signed-in: wms.default | every signed-in role | `ScanPackItemQty` | `engines/oms_pick_without_barcode_test.go` |
| GET | `/api/v1/wms/packing-validation` | `handlePackingValidation` | wms | signed-in: wms.default | every signed-in role | `GetPackingValidation` | **none** |
| GET | `/api/v1/wms/pick-list` | `handlePickList` | wms | signed-in: wms.default | every signed-in role | `GenerateBinPickList` | `engines/uom_test.go` +2 |
| POST | `/api/v1/wms/pick-scan` | `handlePickScan` |  | signed-in: wms.default | every signed-in role | `ScanPickItemQty`, `FulfillmentTaskLocationCode` +1 | `internal/server/wms_store_scope_test.go` +2 |
| POST | `/api/v1/wms/piece-codes` | `handlePieceCodeMint` | wms | signed-in: wms.default | every signed-in role | `PieceCodesSwitchedOn`, `PieceCodesOn` +1 | `internal/server/rf_probes_test.go` +1 |
| POST | `/api/v1/wms/putaway` | `handlePutaway` | wms | signed-in: wms.default | every signed-in role | `ReceiptOwner`, `PutawayFillWarning` +1 | `engines/inventory_wms_step6_test.go` +2 |
| POST | `/api/v1/wms/short-pick` | `handleShortPick` |  | signed-in: wms.default | every signed-in role | `ShortPickLine` | `engines/engines_test.go` +3 |
| POST | `/api/v1/wms/work-queue` | `handleWorkQueue` | wms | signed-in: wms.default | every signed-in role | `LocationOutOfScope`, `LocationOutOfScopeMessage` +8 | `internal/server/rf_probes_test.go` +4 |

### `public/view-oms.js`

Screens: OMS (`#/view/oms`; help: Your first order, end to end, verified 2026-11-14; Channel Connectors, verified 2026-12-03; Courier Integrations, verified 2026-12-03; Order Management, verified 2026-12-03; Shopify, verified 2026-12-01; A day as a store manager, verified 2026-11-24; A day as a warehouse operator, verified 2026-11-24; Troubleshooting by symptom, verified 2026-11-24).  
Owners: M12, M13, M28. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/availability` | `handleGetAvailability` |  | signed-in: availability.default | every signed-in role | `AvailableToSellMany`, `DesignNumbersOf` +3 | `internal/server/search_item_design_number_test.go` +10 |
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/marketplace/channels/{channel}/credentials` | `handleChannelConnectorCredentials` | oms / oms_integration | signed-in: oms.default | every signed-in role | `LoadChannelRuntimeConfig`, `GetChannelCredentialInfo` +2 | `engines/channel_buffer_test.go` +8 |
| POST | `/api/v1/marketplace/channels/{channel}/credentials` | `handleChannelConnectorCredentials` | oms / oms_integration | signed-in: oms.default | every signed-in role | `LoadChannelRuntimeConfig`, `GetChannelCredentialInfo` +2 | `engines/channel_buffer_test.go` +8 |
| GET | `/api/v1/marketplace/channels/{channel}/dispatch-sheet` | `handleChannelDispatchSheet` | oms / oms_integration | signed-in: oms.default | every signed-in role | `ChannelDispatchSheet` | `internal/server/channel_files_test.go` +1 |
| GET | `/api/v1/marketplace/channels/{channel}/file-profile` | `handleChannelFileProfile` | oms / oms_integration | signed-in: oms.default | every signed-in role | `LoadChannelFileProfile`, `ChannelFileFields` | `internal/server/channel_files_test.go` +1 |
| POST | `/api/v1/marketplace/channels/{channel}/file-profile` | `handleChannelFileProfileSave` | oms / oms_integration | signed-in: oms.default | every signed-in role | `SaveChannelFileProfile` | `internal/server/channel_files_test.go` +1 |
| GET | `/api/v1/marketplace/channels/{channel}/listings` | `handleChannelListings` | oms / oms_integration | signed-in: oms.default | every signed-in role | `ListChannelListings`, `LoadChannelRuntimeConfig` +1 | `internal/server/channel_listings_test.go` +4 |
| POST | `/api/v1/marketplace/channels/{channel}/order-file` | `handleChannelOrderFile` | oms / oms_integration | signed-in: oms.default | every signed-in role | `ImportChannelOrderFile` | `internal/server/channel_files_test.go` +1 |
| POST | `/api/v1/marketplace/channels/{channel}/pull-orders` | `handleChannelOrderPull` | oms / oms_integration | signed-in: oms.default | every signed-in role | `PullChannelOrders` | `engines/channel_fba_test.go` +4 |
| POST | `/api/v1/marketplace/channels/{channel}/push-status` | `handleChannelStatusPush` | oms / oms_integration | signed-in: oms.default | every signed-in role | `PushChannelOrderStatus` | **none** |
| GET | `/api/v1/marketplace/channels/{channel}/setup-check` | `handleChannelSetupCheck` | oms / oms_integration | signed-in: oms.default | every signed-in role | `CheckChannelSetup` | `engines/gst_inclusive_grn_test.go` |
| GET | `/api/v1/marketplace/channels/{channel}/stock-sheet` | `handleChannelStockSheet` | oms / oms_integration | signed-in: oms.default | every signed-in role | `ChannelStockSheet` | `internal/server/channel_files_test.go` +2 |
| POST | `/api/v1/marketplace/channels/{channel}/sync-inventory` | `handleChannelInventorySync` | oms / oms_integration | signed-in: oms.default | every signed-in role | `SyncChannelInventory` | `engines/channel_listings_test.go` +1 |
| GET | `/api/v1/marketplace/connectors/health` | `handleConnectorHealth` | oms / oms_integration | signed-in: oms.default | every signed-in role | `GetConnectorHealth` | `engines/channel_sync_guard_test.go` +1 |
| GET | `/api/v1/marketplace/logistics/label.pdf` | `handleShippingLabelPDF` | oms / oms_integration | signed-in: oms.default | every signed-in role | `GenerateShippingLabelPDF` | **none** |
| GET | `/api/v1/marketplace/logistics/label` | `handleShippingLabel` | oms / oms_integration | signed-in: oms.default | every signed-in role | `GenerateShippingLabel`, `IsEasyShipBooking` | `engines/engines_test.go` +4 |
| POST | `/api/v1/marketplace/settlement/reconcile` | `handleMarketplaceReconcile` | oms / oms_integration | signed-in: oms.default | every signed-in role | `ProcessMarketplaceSettlement` | `engines/engines_test.go` +2 |
| GET | `/api/v1/marketplace/sku-exceptions` | `handleChannelSKUExceptions` | oms / oms_integration | signed-in: oms.default | every signed-in role | `ListOpenChannelSKUExceptions` | `engines/channel_test.go` |
| GET | `/api/v1/marketplace/sku-mappings` | `handleChannelSKUMappings` | oms / oms_integration | signed-in: oms.default | every signed-in role | `ListChannelSKUMappings`, `UpsertChannelSKUMapping` | `engines/channel_buffer_test.go` +5 |
| POST | `/api/v1/marketplace/sku-mappings` | `handleChannelSKUMappings` | oms / oms_integration | signed-in: oms.default | every signed-in role | `ListChannelSKUMappings`, `UpsertChannelSKUMapping` | `engines/channel_buffer_test.go` +5 |
| GET | `/api/v1/oms/bundles/{sku}/availability` | `handleBundleAvailability` | oms | signed-in: oms.default | every signed-in role | `GetBundleAvailability` | **none** |
| POST | `/api/v1/oms/orders/bulk` | `handleOMSBulkAction` | oms | signed-in: oms.default | every signed-in role | `BulkOrderAction` | `engines/oms_console_test.go` +1 |
| GET | `/api/v1/oms/orders/search` | `handleOMSOrderSearch` | oms | signed-in: oms.default | every signed-in role | `SearchOrdersGlobal` | `engines/oms_console_test.go` |
| POST | `/api/v1/oms/orders/{id}/channel-change-done` | `handleChannelChangeDone` | oms | signed-in: oms.default | every signed-in role | `ClearChannelChange` | `engines/shopify_sync_test.go` |
| GET | `/api/v1/oms/orders/{id}` | `handleOMSOrderDetail` | oms | signed-in: oms.default | every signed-in role | `GetOrderConsoleDetail` | `engines/b2b_pricing_test.go` +2 |
| GET | `/api/v1/oms/orders` | `handleOMSOrderList` | oms | signed-in: oms.default | every signed-in role | `ListOrdersForConsole` | `engines/oms_console_test.go` |
| GET | `/api/v1/oms/promise` | `handlePromisePreview` | oms | signed-in: oms.default | every signed-in role | `UserStoreAccess`, `ValidateUserMayWorkAt` +1 | `engines/oms_order_lifecycle_test.go` +2 |
| GET | `/api/v1/oms/queues/{queue}` | `handleOMSExceptionQueues` | oms | signed-in: oms.default | every signed-in role | `OMSExceptionQueueCounts`, `OMSExceptionQueueCapped` | `engines/oms_exception_queues_test.go` +1 |
| GET | `/api/v1/oms/queues` | `handleOMSExceptionQueues` | oms | signed-in: oms.default | every signed-in role | `OMSExceptionQueueCounts`, `OMSExceptionQueueCapped` | `engines/oms_exception_queues_test.go` +1 |
| POST | `/api/v1/oms/settlements/reconcile` | `handleReconcileMarketplaceSettlements` | oms | signed-in: oms.default | every signed-in role | `ReconcileMarketplaceSettlements` | `engines/posting_locks_payslip_test.go` +1 |
| POST | `/api/v1/oms/settlements/{id}/dispute` | `handleRaiseSettlementDispute` | oms | signed-in: oms.default | every signed-in role | `RaiseSettlementDispute` | **none** |
| POST | `/api/v1/oms/settlements/{id}/resolve` | `handleResolveSettlementDispute` | oms | signed-in: oms.default | every signed-in role | `ResolveSettlementDispute` | `engines/posting_locks_payslip_test.go` |
| POST | `/api/v1/oms/settlements/{id}/write-off` | `handleWriteOffSettlementVariance` | oms | signed-in: oms.default | every signed-in role | `WriteOffSettlementVariance` | `engines/posting_locks_payslip_test.go` +1 |
| GET | `/api/v1/oms/tiles` | `handleOMSConsoleTiles` | oms | signed-in: oms.default | every signed-in role | `OMSConsoleTiles` | **none** |
| DELETE | `/api/v1/oms/views/{id}` | `handleOMSDeleteSavedView` | oms | signed-in: oms.default | every signed-in role | `DeleteOMSView` | `engines/oms_console_test.go` |
| GET | `/api/v1/oms/views` | `handleOMSSavedViews` | oms | signed-in: oms.default | every signed-in role | `ListOMSViews`, `SaveOMSView` | `engines/oms_console_test.go` |
| POST | `/api/v1/oms/views` | `handleOMSSavedViews` | oms | signed-in: oms.default | every signed-in role | `ListOMSViews`, `SaveOMSView` | `engines/oms_console_test.go` |
| POST | `/api/v1/order-lines/{lineId}/hold` | `handleHoldOrderLine` | oms | signed-in: oms.default | every signed-in role | `HoldOrderLine` | `engines/oms_console_test.go` |
| POST | `/api/v1/order-lines/{lineId}/release-hold` | `handleReleaseOrderLineHold` | oms | signed-in: oms.default | every signed-in role | `ReleaseOrderLineHold` | `engines/oms_console_test.go` |
| GET | `/api/v1/orders/assistant-drafts` | `handleListAssistantDrafts` | ai_access | signed-in: ai_access.default | every signed-in role | `ListAssistantDrafts` | `internal/server/ai_access_fixa_test.go` +2 |
| POST | `/api/v1/orders/{id}/cancel` | `handleCancelOrder` | oms | signed-in: oms.default | every signed-in role | `CancelOrder` | `engines/dropship_stage148_32_fix_test.go` +5 |
| POST | `/api/v1/orders/{id}/credit-notes` | `handleOrderCreditNotes` | oms | signed-in: oms.default | every signed-in role | `IssueCancellationCreditNotes` | `internal/server/credit_note_nothing_test.go` +2 |
| POST | `/api/v1/orders/{id}/edit` | `handleEditOrder` | oms | signed-in: oms.default | every signed-in role | `EditSalesOrder` | `engines/customer_reference_test.go` +3 |
| POST | `/api/v1/orders/{id}/lines/{lineId}/substitute` | `handleSubstituteOrderLine` | oms | signed-in: oms.default | every signed-in role | `SubstituteOrderLine` | `engines/oms_substitution_test.go` |
| POST | `/api/v1/orders/{id}/lines` | `handleEditOrderLines` | oms | signed-in: oms.default | every signed-in role | `EditOrderLines` | `engines/dropship_stage148_32_test.go` +2 |
| POST | `/api/v1/orders/{id}/release-hold` | `handleReleaseOrderHold` | oms | signed-in: oms.default | every signed-in role | `ReleaseOrderHoldAs`, `GetOrderStatus` | `engines/b2b_pricing_test.go` +8 |
| POST | `/api/v1/orders/{id}/replacement` | `handleCreateReplacementOrder` | oms | signed-in: oms.default | every signed-in role | `CreateReplacementOrder` | `engines/order_changes_test.go` |
| POST | `/api/v1/orders` | `handleCreateSalesOrder` | oms | signed-in: oms.default | every signed-in role | `FindSalesOrderByChannelRef`, `CreateSalesOrder` +1 | `internal/server/ai_access_stage148_37_test.go` +18 |
| POST | `/api/v1/pricing/line` | `handlePricingLine` |  | signed-in: pos.default | every signed-in role | `ResolveCustomerLink`, `ResolveCustomerLinePrice` +2 | `engines/b2b_pricing_test.go` |
| GET | `/api/v1/reports/run/{id}` | `handleRunReport` | reports | signed-in: reports.default | every signed-in role | `WithReportPage`, `RunReportWithControlTotals` +5 | `internal/server/module_manifest_test.go` +16 |
| POST | `/api/v1/returns` | `handleCreateReturnRequest` | oms | signed-in: oms.default | every signed-in role | `RoleHasCapability`, `ValidateReturnReason` +2 | `internal/server/returns_test.go` +7 |
| POST | `/api/v1/wms/bundles/{operation}` | `handleBundleAssembly` | wms | signed-in: wms.default | every signed-in role | `LocationOutOfScope`, `LocationOutOfScopeMessage` +1 | `internal/server/wms_store_scope_test.go` +2 |

### `public/view-pickers.js`

Owners: M02, M14. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/admin/users` | `handleListUsers` |  | admin: admin.users | Super Admin, Admin | `NotSupportUserSQL` | `internal/server/bld020_boundary_matrix_test.go` +3 |
| POST | `/api/v1/admin/users` | `handleCreateUser` |  | admin: admin.users | Super Admin, Admin | `IsSuperAdmin`, `IsPlatformTenant` +8 | `internal/server/bld020_boundary_matrix_test.go` +16 |
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/finance/trial-balance` | `handleTrialBalance` |  | signed-in: finance.statements | Super Admin, Admin, Administrator, Store Supervisor, Accounts Payable, Accounts Receivable, Accountant, Auditor | `GetTrialBalance` | `internal/server/redteam_authz_test.go` +4 |
| GET | `/api/v1/hsn/suggest` | `handleHSNSuggest` |  | signed-in: doc.default | every signed-in role | `SuggestHSN` | `engines/hsn_suggest_test.go` |
| POST | `/api/v1/lines/resolve` | `handleResolveLineCodes` |  | signed-in: inventory.default | every signed-in role | `ResolveLineCodes` | `internal/server/security_read_only_test.go` +1 |
| GET | `/api/v1/master-codes/Location/code` | `handleLocationCodeChange` |  | admin: admin.master-codes | Super Admin, Admin | `ApplyLocationCodeChange`, `PlanLocationCodeChange` | `engines/location_code_change_test.go` |
| POST | `/api/v1/master-codes/Location/code` | `handleLocationCodeChange` |  | admin: admin.master-codes | Super Admin, Admin | `ApplyLocationCodeChange`, `PlanLocationCodeChange` | `engines/location_code_change_test.go` |
| GET | `/api/v1/master-codes/{doctype}` | `handleMasterCodeSeries` |  | signed-in: meta.default | every signed-in role | `GetMasterCodeSeries` | `engines/number_series_record_code_test.go` +1 |
| POST | `/api/v1/pim/barcode/generate` | `handlePIMGenerateBarcode` | pim | signed-in: pim.default | every signed-in role | `GenerateItemBarcode` | `engines/pim_barcode_length_test.go` |

### `public/view-piece-correction.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/inventory/pieces/{doctype}/{id}` | `handleGetPieceAttributes` | inventory | signed-in: inventory.default | every signed-in role | `GetPieceAttributes` | `engines/piece_attribute_correction_stage148_40_test.go` |

### `public/view-piece-hold.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/inventory/piece-holds/release` | `handleReleasePieceHold` | inventory | signed-in: inventory.default | every signed-in role | `GetSerial`, `ReleasePieceHold` | `engines/piece_hold_stage148_41_test.go` +2 |
| GET | `/api/v1/inventory/piece-holds` | `handleListPieceHolds` | inventory | signed-in: inventory.default | every signed-in role | `GetSettingBool`, `ListPieceHolds` | `engines/import_migration_test.go` +10 |
| POST | `/api/v1/inventory/piece-holds` | `handlePlacePieceHold` | inventory | signed-in: inventory.default | every signed-in role | `GetSerial`, `PlacePieceHold` | `engines/piece_hold_stage148_41_test.go` +2 |

### `public/view-pim-ai-photos.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/admin/ai-photos/models` | `handleAIPhotoModels` | pim | admin: admin.ai_photos | Super Admin, Admin | `AIPhotoModels` | `internal/server/handlers_pim_ai_photos_test.go` |
| POST | `/api/v1/admin/ai-photos/test` | `handleTestAIPhotos` | pim | admin: admin.ai_photos | Super Admin, Admin | `TestAIPhotos` | `internal/server/handlers_pim_ai_photos_test.go` |
| GET | `/api/v1/admin/ai-photos` | `handleGetAIPhotos` | pim | admin: admin.ai_photos | Super Admin, Admin | `GetAIPhotos` | `internal/server/handlers_pim_ai_photos_test.go` +1 |
| POST | `/api/v1/admin/ai-photos` | `handleSaveAIPhotos` | pim | admin: admin.ai_photos | Super Admin, Admin | `SaveAIPhotos` | `internal/server/handlers_pim_ai_photos_test.go` +3 |
| POST | `/api/v1/pim/ai-photos/drafts/{id}/approve` | `handleApproveAIPhoto` | pim | signed-in: images.default | every signed-in role | `AIPhotoDraftOwner`, `ApproveAIPhoto` | `internal/server/handlers_pim_ai_photos_test.go` +1 |
| GET | `/api/v1/pim/ai-photos/drafts/{id}/file` | `handleAIPhotoDraftFile` | pim | signed-in: images.default | every signed-in role | `AIPhotoDraftOwner`, `ReadAIPhotoDraft` | `engines/pim_ai_photos_test.go` |
| POST | `/api/v1/pim/ai-photos/drafts/{id}/reject` | `handleRejectAIPhoto` | pim | signed-in: images.default | every signed-in role | `AIPhotoDraftOwner`, `RejectAIPhoto` | `internal/server/handlers_pim_ai_photos_test.go` +1 |
| GET | `/api/v1/pim/ai-photos/drafts/{id}/thumbnail` | `handleAIPhotoDraftFile` | pim | signed-in: images.default | every signed-in role | `AIPhotoDraftOwner`, `ReadAIPhotoDraft` | `engines/pim_ai_photos_test.go` |
| GET | `/api/v1/pim/ai-photos/drafts` | `handleListAIPhotoDrafts` | pim | signed-in: images.default | every signed-in role | `ListAIPhotoDrafts` | `internal/server/handlers_pim_ai_photos_test.go` +1 |
| GET | `/api/v1/pim/ai-photos/runs/{id}` | `handleAIPhotoRun` | pim | signed-in: pim.default | every signed-in role | `AIPhotoRun` | **none** |
| POST | `/api/v1/pim/ai-photos/runs` | `handleStartAIPhotoRun` | pim | signed-in: images.default | every signed-in role | `ImageOwnerDoctype`, `StartAIPhotoRun` | `internal/server/handlers_pim_ai_photos_test.go` +1 |
| GET | `/api/v1/pim/ai-photos/status` | `handleAIPhotoStatus` | pim | signed-in: pim.default | every signed-in role | `AIPhotoBalanceFor`, `GetAIPhotoStatus` | `engines/pim_ai_photo_attempts_test.go` +1 |
| GET | `/api/v1/pim/ai-photos/usage` | `handleAIPhotoUsage` | pim | signed-in: pim.default | every signed-in role | `AIPhotoUsageFor` | `engines/pim_ai_photo_attempts_test.go` +1 |

### `public/view-pim-category-rules.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/pim/category-rules` | `handlePIMCategoryRules` | pim | signed-in: pim.default | every signed-in role | `EffectiveCategoryRules` | `engines/pim_category_rules_test.go` |

### `public/view-pim-data.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/pim/channel-templates/load` | `handlePIMChannelTemplateLoad` | pim | signed-in: pim.default | every signed-in role | `LoadChannelTemplate` | `engines/pim_channel_template_test.go` |
| GET | `/api/v1/pim/channel-templates/{id}/coverage` | `handlePIMChannelTemplateCoverage` | pim | signed-in: pim.default | every signed-in role | `ChannelTemplateCoverage` | `engines/pim_channel_template_test.go` |
| GET | `/api/v1/pim/checklists/{id}` | `handlePIMChecklist` | pim | signed-in: pim.default | every signed-in role | `PIMTaskChecklistFor` | `engines/pim_task_checklist_test.go` |
| GET | `/api/v1/pim/checklists` | `handlePIMChecklists` | pim | signed-in: pim.default | every signed-in role | `ListPIMChecklistTasks`, `CreatePIMChecklistTask` | `engines/pim_task_checklist_test.go` |
| POST | `/api/v1/pim/checklists` | `handlePIMChecklists` | pim | signed-in: pim.default | every signed-in role | `ListPIMChecklistTasks`, `CreatePIMChecklistTask` | `engines/pim_task_checklist_test.go` |
| POST | `/api/v1/pim/design-tags` | `handlePIMDesignTags` | pim | signed-in: pim.default | every signed-in role | `BulkTagItems` | `engines/pim_design_tags_test.go` |
| GET | `/api/v1/pim/design-values` | `handlePIMDesignValues` | pim | signed-in: pim.default | every signed-in role | `DesignValueGrid`, `SetDesignAttributeValues` | `engines/pim_attribute_types_test.go` +2 |
| POST | `/api/v1/pim/design-values` | `handlePIMDesignValues` | pim | signed-in: pim.default | every signed-in role | `DesignValueGrid`, `SetDesignAttributeValues` | `engines/pim_attribute_types_test.go` +2 |
| POST | `/api/v1/pim/feeds/{id}/run` | `handlePIMFeedRun` | pim | signed-in: pim.default | every signed-in role | `RunPIMFeed` | `internal/server/pim_feed_export_test.go` +1 |

### `public/view-pim-extras.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/pim/items/merge` | `handlePIMItemMerge` | pim | signed-in: pim.default | every signed-in role | `MayMergeItems`, `PreviewItemMerge` +1 | `engines/pim_item_merge_test.go` |
| GET | `/api/v1/pim/live-on/{itemCode}` | `handlePIMLiveOn` | pim | signed-in: pim.default | every signed-in role | `ItemLiveOn` | `engines/pim_slices_test.go` |

### `public/view-pim-products.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/approval/submit` | `handleSubmitApproval` |  | signed-in: approval.default | every signed-in role | `SupplierCodeForUser`, `LoadAttachmentParents` +2 | `internal/server/dast_workflow_abuse_test.go` +39 |
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/pim/completeness/{itemCode}` | `handlePIMCompleteness` | pim | signed-in: pim.default | every signed-in role | `CalculateCompleteness`, `CheckPublishReadiness` | `engines/pim_category_rules_test.go` +4 |
| GET | `/api/v1/pim/content-assist/{itemCode}` | `handlePIMContentAssist` | pim | signed-in: pim.default | every signed-in role | `GenerateContentSuggestion` | `engines/pim_content_assist_test.go` |
| GET | `/api/v1/pim/products` | `handleListPIMProducts` | pim | signed-in: pim.default | every signed-in role | `ListPIMProducts` | `engines/pim_products_test.go` |
| POST | `/api/v1/pim/publish` | `handlePIMPublish` | pim | signed-in: pim.default | every signed-in role | `QueuePublish`, `GetPublishJobStatus` | **none** |

### `public/view-pim-range.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/marketplace/channels/{channel}/listings/pull` | `handleChannelListingsPull` | oms / oms_integration | signed-in: oms.default | every signed-in role | `PullChannelListings` | `internal/server/channel_listings_test.go` +1 |
| POST | `/api/v1/pim/assortment/bulk` | `handleAssortmentBulk` | pim | signed-in: pim.default | every signed-in role | `BulkAddAssortment` | `engines/pim_range_test.go` |
| GET | `/api/v1/pim/listing-drift` | `handleListingDrift` | pim | signed-in: pim.default | every signed-in role | `ChannelDrift`, `LoadChannelRuntimeConfig` +1 | `engines/channel_buffer_test.go` +4 |
| GET | `/api/v1/pim/markdown-calendar` | `handleMarkdownCalendar` | pim | signed-in: pim.default | every signed-in role | `MarkdownCalendar` | **none** |
| POST | `/api/v1/pim/markdowns/aged-stock-drafts` | `handleMarkdownAgedStockDrafts` | pim | signed-in: pim.default | every signed-in role | `UserStoreAccess`, `DraftAgedStockMarkdowns` | `internal/server/handlers_pim_markdown_aged_test.go` +2 |
| POST | `/api/v1/pim/publish` | `handlePIMPublish` | pim | signed-in: pim.default | every signed-in role | `QueuePublish`, `GetPublishJobStatus` | **none** |

### `public/view-pim-stewardship.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/approval/submit` | `handleSubmitApproval` |  | signed-in: approval.default | every signed-in role | `SupplierCodeForUser`, `LoadAttachmentParents` +2 | `internal/server/dast_workflow_abuse_test.go` +39 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/pim/media-order` | `handlePIMMediaOrder` | pim | signed-in: pim.default | every signed-in role | `ListMediaForItemChannel`, `SetChannelImageOrder` | `engines/pim_stewardship_test.go` |
| POST | `/api/v1/pim/media-order` | `handlePIMMediaOrder` | pim | signed-in: pim.default | every signed-in role | `ListMediaForItemChannel`, `SetChannelImageOrder` | `engines/pim_stewardship_test.go` |
| GET | `/api/v1/pim/stewardship/{attribute}` | `handlePIMStewardshipDetail` | pim | signed-in: pim.default | every signed-in role | `StewardshipDetail` | `engines/pim_stewardship_test.go` |
| GET | `/api/v1/pim/stewardship` | `handlePIMStewardship` | pim | signed-in: pim.default | every signed-in role | `StewardshipOverview`, `StewardshipLookups` | `engines/pim_stewardship_test.go` |

### `public/view-pim.js`

Screens: PIM (`#/view/pim`; help: Channel Connectors, verified 2026-12-03; Product Groups, verified 2026-11-15; Product Information Management, verified 2026-12-03; A day as a category manager, verified 2026-11-24).  
Owners: M14, M27. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/approval/log` | `handleApprovalLog` |  | signed-in: approval.default | every signed-in role | `ModuleForDoctype`, `RequireModules` +2 | `internal/server/approval_log_scope_test.go` +7 |
| POST | `/api/v1/approval/submit` | `handleSubmitApproval` |  | signed-in: approval.default | every signed-in role | `SupplierCodeForUser`, `LoadAttachmentParents` +2 | `internal/server/dast_workflow_abuse_test.go` +39 |
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/pim/assignable-users` | `handlePIMAssignableUsers` | pim | signed-in: pim.default | every signed-in role | `ListPIMAssignableUsers` | **none** |
| POST | `/api/v1/pim/bulk-edit` | `handlePIMBulkEdit` | pim | signed-in: pim.default | every signed-in role | `ResolvePIMBulkTargetIDs`, `BulkUpdateDocuments` | `engines/approval_sod_test.go` +3 |
| GET | `/api/v1/pim/catalog-share` | `handlePIMCatalogShare` | pim | public: pim.default | anyone | `ResolvePIMCatalogShareToken` | `engines/pim_export_test.go` |
| GET | `/api/v1/pim/category-rules` | `handlePIMCategoryRules` | pim | signed-in: pim.default | every signed-in role | `EffectiveCategoryRules` | `engines/pim_category_rules_test.go` |
| POST | `/api/v1/pim/channels/{code}/apply-pack` | `handlePIMApplyChannelPack` | pim | signed-in: pim.default | every signed-in role | `ApplyChannelPack` | `engines/guide_enhancement_channel_pack_test.go` |
| GET | `/api/v1/pim/checklists` | `handlePIMChecklists` | pim | signed-in: pim.default | every signed-in role | `ListPIMChecklistTasks`, `CreatePIMChecklistTask` | `engines/pim_task_checklist_test.go` |
| POST | `/api/v1/pim/checklists` | `handlePIMChecklists` | pim | signed-in: pim.default | every signed-in role | `ListPIMChecklistTasks`, `CreatePIMChecklistTask` | `engines/pim_task_checklist_test.go` |
| GET | `/api/v1/pim/completeness/{itemCode}` | `handlePIMCompleteness` | pim | signed-in: pim.default | every signed-in role | `CalculateCompleteness`, `CheckPublishReadiness` | `engines/pim_category_rules_test.go` +4 |
| GET | `/api/v1/pim/content-assist-shapes` | `handlePIMContentAssistShapes` | pim | signed-in: pim.default | every signed-in role | `ListPIMContentAssistShapes` | **none** |
| GET | `/api/v1/pim/content-assist/{itemCode}` | `handlePIMContentAssist` | pim | signed-in: pim.default | every signed-in role | `GenerateContentSuggestion` | `engines/pim_content_assist_test.go` |
| POST | `/api/v1/pim/content/{id}/rollback` | `handlePIMContentRollback` | pim | signed-in: pim.default | every signed-in role | `RollbackProductContentVersion` | **none** |
| GET | `/api/v1/pim/content/{id}/versions` | `handlePIMContentVersions` | pim | signed-in: pim.default | every signed-in role | `ListProductContentVersions` | **none** |
| GET | `/api/v1/pim/dashboard` | `handlePIMDashboard` | pim | signed-in: pim.default | every signed-in role | `GetPIMDashboard` | `internal/server/pim_dashboard_test.go` +1 |
| POST | `/api/v1/pim/design-tags` | `handlePIMDesignTags` | pim | signed-in: pim.default | every signed-in role | `BulkTagItems` | `engines/pim_design_tags_test.go` |
| GET | `/api/v1/pim/design-values` | `handlePIMDesignValues` | pim | signed-in: pim.default | every signed-in role | `DesignValueGrid`, `SetDesignAttributeValues` | `engines/pim_attribute_types_test.go` +2 |
| POST | `/api/v1/pim/design-values` | `handlePIMDesignValues` | pim | signed-in: pim.default | every signed-in role | `DesignValueGrid`, `SetDesignAttributeValues` | `engines/pim_attribute_types_test.go` +2 |
| POST | `/api/v1/pim/export-templates/{id}/run` | `handlePIMExportTemplateRun` | pim | signed-in: pim.default | every signed-in role | `RunPIMExport` | `engines/guide_enhancement_channel_pack_test.go` +1 |
| GET | `/api/v1/pim/import-jobs/{id}/errors.csv` | `handlePIMImportJobErrors` | pim | signed-in: pim.default | every signed-in role | `ImportJobTargetDoctype`, `GetImportJobErrorCSV` | **none** |
| GET | `/api/v1/pim/import-schedules` | `handlePIMImportSchedules` | pim | signed-in: pim.default | every signed-in role | `ListPIMImportSchedules` | **none** |
| POST | `/api/v1/pim/import-templates/{id}/import` | `handlePIMImportTemplateRun` | pim | signed-in: pim.default | every signed-in role | `RunPIMImportTemplateContext`, `NamedUpload` +1 | `engines/import_controls_test.go` +3 |
| GET | `/api/v1/pim/import-templates/{id}/preview-mapping` | `handlePIMImportTemplatePreviewMapping` | pim | signed-in: pim.default | every signed-in role | `PreviewPIMImportTemplateMapping` | **none** |
| POST | `/api/v1/pim/import-templates/{id}/preview` | `handlePIMImportTemplateRun` | pim | signed-in: pim.default | every signed-in role | `RunPIMImportTemplateContext`, `NamedUpload` +1 | `engines/import_controls_test.go` +3 |
| GET | `/api/v1/pim/import-templates` | `handlePIMImportTemplates` | pim | signed-in: pim.default | every signed-in role | `ListPIMImportTemplates` | **none** |
| GET | `/api/v1/pim/listing-drift` | `handleListingDrift` | pim | signed-in: pim.default | every signed-in role | `ChannelDrift`, `LoadChannelRuntimeConfig` +1 | `engines/channel_buffer_test.go` +4 |
| GET | `/api/v1/pim/markdown-calendar` | `handleMarkdownCalendar` | pim | signed-in: pim.default | every signed-in role | `MarkdownCalendar` | **none** |
| GET | `/api/v1/pim/market-harvest` | `handlePIMMarketHarvest` | pim | signed-in: pim.default | every signed-in role | `MyntraHarvestRuns`, `MyntraHarvestStatus` | `engines/pim_market_harvest_test.go` |
| GET | `/api/v1/pim/media-order` | `handlePIMMediaOrder` | pim | signed-in: pim.default | every signed-in role | `ListMediaForItemChannel`, `SetChannelImageOrder` | `engines/pim_stewardship_test.go` |
| POST | `/api/v1/pim/media-order` | `handlePIMMediaOrder` | pim | signed-in: pim.default | every signed-in role | `ListMediaForItemChannel`, `SetChannelImageOrder` | `engines/pim_stewardship_test.go` |
| GET | `/api/v1/pim/media/bulk-download` | `handlePIMMediaBulkDownload` | pim | signed-in: pim.default | every signed-in role | `ResolvePIMBulkTargetIDs`, `BulkDownloadMediaZip` | `engines/parity_foundations_test.go` +1 |
| POST | `/api/v1/pim/media/bulk-upload` | `handlePIMMediaBulkUpload` | pim | signed-in: pim.default | every signed-in role | `BulkUploadMediaZip` | `engines/pim_dam_test.go` |
| GET | `/api/v1/pim/media/search` | `handlePIMMediaSearch` | pim | signed-in: pim.default | every signed-in role | `SearchMedia` | `engines/pim_dam_test.go` |
| POST | `/api/v1/pim/media/upload` | `handlePIMMediaUpload` | pim | signed-in: pim.default | every signed-in role | `SaveMediaFile` | `engines/dependency_failure_test.go` +3 |
| POST | `/api/v1/pim/media/{id}/deactivate` | `handlePIMMediaDeactivate` | pim | signed-in: pim.default | every signed-in role | `DeactivateMedia` | **none** |
| GET | `/api/v1/pim/media/{id}/file` | `handlePIMMediaFile` | pim | signed-in: pim.default | every signed-in role | `ReadMediaFile` | `engines/image_drive_copy_test.go` +4 |
| POST | `/api/v1/pim/media/{id}/metadata` | `handlePIMMediaUpdateMetadata` | pim | signed-in: pim.default | every signed-in role | `UpdateMediaMetadata` | `engines/pim_dam_test.go` |
| GET | `/api/v1/pim/media/{id}/thumbnail` | `handlePIMMediaThumbnail` | pim | signed-in: pim.default | every signed-in role | `ReadMediaThumbnail` | `engines/image_drive_copy_test.go` +2 |
| GET | `/api/v1/pim/media/{id}/transform/{preset}` | `handlePIMMediaTransform` | pim | signed-in: pim.default | every signed-in role | `ReadMediaTransform` | `engines/image_drive_test.go` +1 |
| GET | `/api/v1/pim/media` | `handlePIMMediaList` | pim | signed-in: pim.default | every signed-in role | `ListMediaForItem` | `engines/pim_ai_photo_cutout_test.go` +1 |
| GET | `/api/v1/pim/products` | `handleListPIMProducts` | pim | signed-in: pim.default | every signed-in role | `ListPIMProducts` | `engines/pim_products_test.go` |
| GET | `/api/v1/pim/publish-log` | `handlePIMPublishLog` | pim | signed-in: pim.default | every signed-in role | `ListPublishLogForItem` | **none** |
| GET | `/api/v1/pim/publish-preview` | `handlePIMPublishPreview` | pim | signed-in: pim.default | every signed-in role | `PreviewChannelDiff`, `CheckChannelListing` | `engines/connector_amazon_listing_test.go` |
| POST | `/api/v1/pim/publish` | `handlePIMPublish` | pim | signed-in: pim.default | every signed-in role | `QueuePublish`, `GetPublishJobStatus` | **none** |
| GET | `/api/v1/pim/related-products/{itemCode}` | `handlePIMRelatedProducts` | pim | signed-in: pim.default | every signed-in role | `FindRelatedProducts` | `engines/pim_related_test.go` |
| GET | `/api/v1/pim/reports/{name}` | `handlePIMReport` | pim | signed-in: pim.default | every signed-in role | `ListPIMReport` | **none** |
| GET | `/api/v1/pim/search-feed.csv` | `handlePIMSearchFeedExport` | pim | signed-in: pim.default | every signed-in role | `StreamSearchFeedExportCSVContext`, `IsCancellation` +1 | `engines/bld046_request_cancellation_test.go` +2 |
| GET | `/api/v1/pim/stewardship` | `handlePIMStewardship` | pim | signed-in: pim.default | every signed-in role | `StewardshipOverview`, `StewardshipLookups` | `engines/pim_stewardship_test.go` |
| POST | `/api/v1/pim/task-templates/{code}/instantiate` | `handlePIMTaskTemplateInstantiate` | pim | signed-in: pim.default | every signed-in role | `InstantiatePIMTaskTemplate` | `engines/pim_tasks_test.go` |
| GET | `/api/v1/pim/task-templates` | `handlePIMTaskTemplates` | pim | signed-in: pim.default | every signed-in role | `ListPIMTaskTemplates` | **none** |
| POST | `/api/v1/pim/tasks/bulk` | `handlePIMTaskBulk` | pim | signed-in: pim.default | every signed-in role | `ResolvePIMTaskTargets`, `BulkPIMTaskAction` | `engines/pim_tasks_test.go` |
| POST | `/api/v1/pim/tasks/{id}/{action}` | `handlePIMTaskAction` | pim | signed-in: pim.default | every signed-in role | `SetPIMTaskStatus`, `ReassignPIMTask` +3 | `engines/pim_tasks_test.go` |
| GET | `/api/v1/pim/tasks` | `handlePIMTasks` | pim | signed-in: pim.default | every signed-in role | `ListPIMTasks`, `CreatePIMTask` | `engines/pim_tasks_test.go` +1 |
| POST | `/api/v1/pim/tasks` | `handlePIMTasks` | pim | signed-in: pim.default | every signed-in role | `ListPIMTasks`, `CreatePIMTask` | `engines/pim_tasks_test.go` +1 |
| GET | `/api/v1/pim/transform-rules` | `handlePIMTransformRules` | pim | signed-in: pim.default | every signed-in role | `ListPIMTransformRules`, `ListPIMTransformFunctions` | `engines/pim_transform_test.go` |
| GET | `/api/v1/pim/workbench` | `handlePIMWorkbench` | pim | signed-in: pim.default | every signed-in role | `ListWorkbenchSKUs`, `ParseSKUPaste` | `engines/pim_category_rules_test.go` +1 |
| POST | `/api/v1/pim/workflow-runs/{id}/action` | `handlePIMWorkflowRunAction` | pim | signed-in: pim.default | every signed-in role | `SetPIMWorkflowRunState` | `engines/pim_tasks_test.go` |
| GET | `/api/v1/pim/workflow-runs` | `handlePIMWorkflowRuns` | pim | signed-in: pim.default | every signed-in role | `ListPIMWorkflowRuns` | `engines/pim_tasks_test.go` |
| POST | `/api/v1/pim/workflows/{code}/start` | `handlePIMWorkflowStart` | pim | signed-in: pim.default | every signed-in role | `StartPIMWorkflowForGroup`, `StartPIMWorkflowRun` | `engines/pim_tasks_test.go` |
| GET | `/api/v1/pim/workflows` | `handlePIMWorkflows` | pim | signed-in: pim.default | every signed-in role | `ListPIMWorkflowDefinitions`, `ListPIMWorkflowConditions` | `engines/pim_tasks_test.go` |

### `public/view-planning.js`

Owners: M25, M26. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/planning/proposals/approve` | `handleApproveSupplyProposals` | inventory | signed-in: inventory.default | every signed-in role | `ApproveSupplyProposals` | `engines/backorder_list_test.go` +3 |
| POST | `/api/v1/planning/proposals/generate` | `handleGenerateSupplyProposals` | inventory | signed-in: inventory.default | every signed-in role | `GenerateSupplyProposals` | `engines/backorder_list_test.go` +2 |
| POST | `/api/v1/planning/proposals/reject` | `handleRejectSupplyProposals` | inventory | signed-in: inventory.default | every signed-in role | `RejectSupplyProposals` | `engines/supply_proposals_test.go` |
| GET | `/api/v1/planning/proposals` | `handleListSupplyProposals` | inventory | signed-in: inventory.default | every signed-in role | `ListSupplyProposals` | `engines/backorder_list_test.go` +2 |

### `public/view-pos-customer.js`

Owners: M05, M06, M19. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/pos/advances/refund` | `handlePOSAdvanceRefund` |  | signed-in: pos.default | every signed-in role | `SessionForSale`, `RefundCustomerAdvance` | `engines/customer_advance_test.go` +1 |
| GET | `/api/v1/pos/advances` | `handlePOSAdvances` |  | signed-in: pos.default | every signed-in role | `ListCustomerAdvances`, `StoreCreditBalance` +3 | `engines/customer_advance_test.go` +4 |
| POST | `/api/v1/pos/advances` | `handlePOSAdvances` |  | signed-in: pos.default | every signed-in role | `ListCustomerAdvances`, `StoreCreditBalance` +3 | `engines/customer_advance_test.go` +4 |
| GET | `/api/v1/pos/customer-lookup` | `handlePOSCustomerLookup` |  | signed-in: pos.default | every signed-in role | `LookupCustomerByGSTIN`, `LookupCustomerByPhone` | `engines/pos_b2b_test.go` +1 |
| GET | `/api/v1/pos/high-value-policy` | `handlePOSHighValuePolicy` |  | signed-in: pos.default | every signed-in role | `HighValuePolicyFor`, `GetSettingBool` +1 | `engines/import_migration_test.go` +10 |
| GET | `/api/v1/pos/salesmen` | `handlePOSSalesmen` |  | signed-in: pos.default | every signed-in role | `StoreSalesmen` | `engines/pos_tender_master_test.go` |
| POST | `/api/v1/pos/store-credit/otp/start` | `handleStoreCreditOTPStart` |  | signed-in: pos.default | every signed-in role | `StartStoreCreditOTP` | `engines/stored_value_breakage_test.go` |
| POST | `/api/v1/pos/store-credit/otp/verify` | `handleStoreCreditOTPVerify` |  | signed-in: pos.default | every signed-in role | `VerifyStoreCreditOTP` | `engines/stored_value_breakage_test.go` |
| GET | `/api/v1/pos/tenders` | `handlePOSTenders` |  | signed-in: pos.default | every signed-in role | `StoreTenders` | `engines/pos_upi_qr_test.go` |
| POST | `/api/v1/pos/walk-in-customer` | `handlePOSWalkInCustomer` |  | signed-in: pos.default | every signed-in role | `UserStoreAccess`, `ValidateUserMayWorkAt` +1 | `engines/pos_b2b_test.go` +2 |

### `public/view-pos-extras.js`

Owners: M05, M06, M19. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/availability` | `handleGetAvailability` |  | signed-in: availability.default | every signed-in role | `AvailableToSellMany`, `DesignNumbersOf` +3 | `internal/server/search_item_design_number_test.go` +10 |
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/images/{id}/file` | `handleImageFile` |  | signed-in: images.default | every signed-in role | `ReadMediaFile` | `engines/image_drive_copy_test.go` +4 |
| GET | `/api/v1/images/{id}/thumbnail` | `handleImageThumbnail` |  | signed-in: images.default | every signed-in role | `ReadMediaThumbnail`, `ReadMediaFile` | `engines/image_drive_copy_test.go` +4 |
| GET | `/api/v1/images` | `handleListOwnerImages` |  | signed-in: images.default | every signed-in role | `ImageOwnerDoctype`, `ItemImagesOrDesign` +1 | `engines/image_drive_test.go` +1 |
| POST | `/api/v1/images` | `handleUploadOwnerImage` |  | signed-in: images.default | every signed-in role | `ImageOwnerDoctype`, `SaveOwnerImage` | `engines/pim_ai_photo_attempts_test.go` +2 |
| POST | `/api/v1/pos/bills/{id}/cancel` | `handleCancelPOSBill` | oms | signed-in: pos.default | every signed-in role | `CancelPOSBillBy` | `engines/pos_bill_cancel_test.go` |
| POST | `/api/v1/pos/bills/{id}/correct` | `handleCorrectPOSBill` |  | signed-in: pos.default | every signed-in role | `CorrectPOSBill` | `engines/pos_bill_correct_test.go` +1 |
| GET | `/api/v1/pos/bills/{id}/correction` | `handlePOSBillCorrection` |  | signed-in: pos.default | every signed-in role | `POSBillCorrectionStateFor` | `engines/pos_bill_correct_test.go` |
| GET | `/api/v1/pos/bills` | `handlePOSBills` |  | signed-in: pos.default | every signed-in role | `UserStoreAccess`, `GetSettingBool` +1 | `engines/import_migration_test.go` +11 |
| GET | `/api/v1/pos/customer-context` | `handlePOSCustomerContext` |  | signed-in: pos.default | every signed-in role | `TillCustomerContextFor` | `engines/loyalty_admin_test.go` +3 |
| POST | `/api/v1/pos/exchange/start` | `handleStartPOSExchange` | oms | signed-in: pos.default | every signed-in role | `StartTillExchange` | `engines/found_stage148_51_56_test.go` +3 |
| POST | `/api/v1/pos/gift-card/balance` | `handleGiftCardBalance` |  | signed-in: pos.default | every signed-in role | `CouponEntryLocked`, `StoredValueBalance` +1 | `engines/gst_inclusive_grn_test.go` +5 |
| POST | `/api/v1/pos/gift-card/issue` | `handleIssueGiftCard` |  | signed-in: pos.default | every signed-in role | `ValidatePOSSellableLocation`, `UserStoreAccess` +3 | `engines/pos_allocation_test.go` +7 |
| POST | `/api/v1/pos/held-bills/{id}/{action}` | `handleHeldPOSBillAction` |  | signed-in: pos.default | every signed-in role | `ResumePOSBill`, `DiscardPOSBill` | `engines/till_cash_test.go` |
| GET | `/api/v1/pos/held-bills` | `handleListHeldPOSBills` |  | signed-in: pos.default | every signed-in role | `ListHeldPOSBills` | `engines/till_cash_test.go` |
| POST | `/api/v1/pos/held-bills` | `handleHoldPOSBill` |  | signed-in: pos.default | every signed-in role | `HoldPOSBill` | `engines/till_cash_test.go` |
| GET | `/api/v1/pos/lost-sales/offer` | `handlePOSLostSaleOffer` |  | signed-in: pos.default | every signed-in role | `LostSaleOfferFor` | `engines/pos_lost_sales_test.go` |
| POST | `/api/v1/pos/lost-sales` | `handlePOSLostSale` |  | signed-in: pos.default | every signed-in role | `UserStoreAccess`, `ValidateUserMayWorkAt` +1 | `engines/pos_lost_sales_test.go` +1 |
| POST | `/api/v1/pos/loyalty/redemption/start` | `handleStartPOSRedemption` | crm_loyalty | signed-in: pos.default | every signed-in role | `StartTillLoyaltyRedemption` | `engines/pos_allocation_test.go` |
| POST | `/api/v1/pos/loyalty/redemption/verify` | `handleVerifyPOSRedemption` | crm_loyalty | signed-in: pos.default | every signed-in role | `VerifyTillLoyaltyOTP` | `engines/pos_allocation_test.go` |
| POST | `/api/v1/pos/price-override` | `handlePOSPriceOverride` |  | signed-in: pos.price_override | Super Admin, Admin, Administrator, Store Supervisor | `RecordPriceOverride` | `internal/server/pos_pricing_test.go` |
| GET | `/api/v1/pos/salesmen` | `handlePOSSalesmen` |  | signed-in: pos.default | every signed-in role | `StoreSalesmen` | `engines/pos_tender_master_test.go` |
| POST | `/api/v1/pos/session/cash-movement` | `handlePOSCashMovement` |  | signed-in: pos.default | every signed-in role | `RecordPOSCashMovement`, `SessionCashPosition` | `internal/server/pos_cash_movement_replay_test.go` +3 |
| POST | `/api/v1/pos/session/close` | `handlePOSSessionClose` |  | signed-in: pos.default | every signed-in role | `ClosePOSSession`, `RecordDeclaredTenders` +1 | `engines/atomicity_ledger_test.go` +5 |
| GET | `/api/v1/pos/session/summary` | `handlePOSSessionSummary` |  | signed-in: pos.default | every signed-in role | `SessionCashPosition` | `engines/customer_advance_test.go` +2 |
| POST | `/api/v1/pos/session/takeover` | `handlePOSSessionTakeover` |  | signed-in: pos.default | every signed-in role | `TakeOverPOSSession` | `engines/till_cash_test.go` |
| GET | `/api/v1/pos/tenders` | `handlePOSTenders` |  | signed-in: pos.default | every signed-in role | `StoreTenders` | `engines/pos_upi_qr_test.go` |
| GET | `/api/v1/returns/eligibility` | `handleReturnEligibility` | oms | signed-in: oms.default | every signed-in role | `ResolveReturnEligibility`, `BillCancelStateFor` | `internal/server/returns_test.go` +2 |
| POST | `/api/v1/returns` | `handleCreateReturnRequest` | oms | signed-in: oms.default | every signed-in role | `RoleHasCapability`, `ValidateReturnReason` +2 | `internal/server/returns_test.go` +7 |
| GET | `/api/v1/store-app/devices` | `handleStoreAppDevices` |  | signed-in: store_app.devices | every signed-in role | `ListStoreAppDevices`, `RegisterStoreAppDevice` | `internal/server/store_app_pin_session_test.go` +1 |
| POST | `/api/v1/store-app/devices` | `handleStoreAppDevices` |  | signed-in: store_app.devices | every signed-in role | `ListStoreAppDevices`, `RegisterStoreAppDevice` | `internal/server/store_app_pin_session_test.go` +1 |
| GET | `/api/v1/store-app/item` | `handleStoreAppItem` |  | signed-in: availability.default | every signed-in role | `StoreAppLookup` | `internal/server/store_app_test.go` |
| POST | `/api/v1/store-app/pin/login` | `handleStoreAppPINLogin` |  | public: login.default | anyone | `IsSandboxExpired`, `TenantIsOperational` +1 | `internal/server/store_app_pin_session_test.go` +5 |
| GET | `/api/v1/store-app/pin` | `handleStoreAppPIN` |  | signed-in: store_app.default | every signed-in role | `StoreAppPINStatus`, `SetStoreAppPIN` | `internal/server/store_app_pin_session_test.go` +1 |
| POST | `/api/v1/store-app/pin` | `handleStoreAppPIN` |  | signed-in: store_app.default | every signed-in role | `StoreAppPINStatus`, `SetStoreAppPIN` | `internal/server/store_app_pin_session_test.go` +1 |
| POST | `/api/v1/stored-value/cards/action` | `handleGiftCardAction` |  | signed-in: pos.default | every signed-in role | `CanonicalRole`, `SetStoredValueBlocked` +3 | `engines/admin_role_test.go` +4 |
| POST | `/api/v1/stored-value/cards` | `handleRegisterGiftCards` |  | signed-in: pos.default | every signed-in role | `CanonicalRole`, `RegisterStoredValueCards` | `engines/admin_role_test.go` +5 |

### `public/view-pos.js`

Screens: POS (`#/view/pos`; help: Your first order, end to end, verified 2026-11-14; Open a shop and make your first sale, verified 2026-11-15; Point of Sale, verified 2026-11-16; A day as a cashier, verified 2026-11-24; A day as a store manager, verified 2026-11-24; Troubleshooting by symptom, verified 2026-11-24).  
Owners: M05, M06, M19. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/availability` | `handleGetAvailability` |  | signed-in: availability.default | every signed-in role | `AvailableToSellMany`, `DesignNumbersOf` +3 | `internal/server/search_item_design_number_test.go` +10 |
| POST | `/api/v1/checkout` | `handleCheckout` |  | signed-in: checkout.default | every signed-in role | `ValidatePOSSellableLocation`, `SessionForSale` +43 | `internal/server/admission_till_write_test.go` +100 |
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/items/search-by` | `handleItemSearchBy` |  | signed-in: availability.default | every signed-in role | `GetDesignMatrix` | `internal/server/handlers_item_search_test.go` +1 |
| GET | `/api/v1/me` | `handleGetProfile` |  | signed-in: me.default | every signed-in role | `CompanyDisplayName`, `GetSettingBool` +1 | `internal/server/admin_password_reset_test.go` +13 |
| PUT | `/api/v1/me` | `handleUpdateProfile` |  | signed-in: me.default | every signed-in role | `SendRecoveryEmailChangedNotice` | `internal/server/admin_password_reset_test.go` +4 |
| POST | `/api/v1/pos/quote` | `handlePOSQuote` |  | signed-in: pos.default | every signed-in role | `CouponEntryLocked`, `ResolvePOSQuote` +4 | `engines/adversarial_invariants_test.go` +21 |
| GET | `/api/v1/pos/session/current` | `handlePOSSessionCurrent` |  | signed-in: pos.default | every signed-in role | `GetOpenSessionForCashier`, `POSSessionAutoOpen` | `engines/pos_session_auto_open_test.go` +1 |
| POST | `/api/v1/pos/session/open` | `handlePOSSessionOpen` |  | signed-in: pos.default | every signed-in role | `UserStoreAccess`, `ValidateUserMayWorkAt` +1 | `engines/pos_sellable_location_test.go` +2 |

### `public/view-printing.js`

Screens: Sticker Printing (`#/view/stickers`; help: Printing - stickers and document templates, verified 2026-10-19; A day as a category manager, verified 2026-11-24; A day as a warehouse operator, verified 2026-11-24).  
Owners: M27. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/print/agent/printers` | `handleAgentPrinters` | stickers | signed-in: stickers.default | every signed-in role | `ListAgentPrinters` | `engines/data_healer_printer_name_test.go` +2 |
| GET | `/api/v1/stickers/documents` | `handleStickerSourceDocs` | stickers | signed-in: stickers.default | every signed-in role | `DoctypeIsTransaction`, `SearchStickerSourceDocs` | `engines/gate_entry_test.go` +3 |
| GET | `/api/v1/stickers/history` | `handlePrintHistory` | stickers | signed-in: stickers.default | every signed-in role | `GetPrintHistory` | `engines/sticker_document_source_test.go` |
| GET | `/api/v1/stickers/preview` | `handlePreviewStickers` | stickers | signed-in: stickers.default | every signed-in role | `PreviewDocumentStickerLines` | `engines/sticker_document_source_test.go` |
| POST | `/api/v1/stickers/print` | `handlePrintStickers` | stickers | signed-in: stickers.default | every signed-in role | `PrintStickersForDocument`, `SKUSelections` +2 | `engines/sticker_document_source_test.go` +3 |

### `public/view-privacy-requests.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/admin/privacy/requests/{id}/decide` | `handleDecideDataSubjectRequest` |  | admin: admin.privacy | Super Admin, Admin | `DecideDataSubjectRequest` | `engines/consent_test.go` +3 |
| POST | `/api/v1/admin/privacy/requests/{id}/execute` | `handleExecuteDataSubjectRequest` |  | admin: admin.privacy | Super Admin, Admin | `RunDataSubjectRequest` | `engines/consent_test.go` +1 |
| GET | `/api/v1/admin/privacy/requests` | `handleListDataSubjectRequests` |  | admin: admin.privacy | Super Admin, Admin | `ListDataSubjectRequests` | `engines/privacy_rights_test.go` |
| POST | `/api/v1/admin/privacy/requests` | `handleCreateDataSubjectRequest` |  | admin: admin.privacy | Super Admin, Admin | `RequestDataSubjectCorrection` | `engines/privacy_rights_sweep_test.go` |

### `public/view-procurement.js`

Screens: Advance Shipment Notices (`#/view/asn`; help: Procurement, verified 2026-12-03; A day as a warehouse operator, verified 2026-11-24), Purchase Orders (`#/view/purchase-orders`; help: Open a shop and make your first sale, verified 2026-11-15; Procurement, verified 2026-12-03; A day as a store manager, verified 2026-11-24; Troubleshooting by symptom, verified 2026-11-24), Goods Receipt (`#/view/grn`; help: Open a shop and make your first sale, verified 2026-11-15; Inventory & Warehouse Operations, verified 2026-11-15; Procurement, verified 2026-12-03; Batch, Serial & Expiry Traceability, verified 2026-11-15; A day as a store manager, verified 2026-11-24; A day as a warehouse operator, verified 2026-11-24; Troubleshooting by symptom, verified 2026-11-24), Purchase Return (`#/view/purchase-returns`; help: Procurement, verified 2026-12-03).  
Owners: M03, M04. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/approval/pending` | `handleListPendingApprovals` |  | signed-in: approval.default | every signed-in role | `ListPendingApprovals`, `ScopeConstraints` +3 | `internal/server/hr_journeys_test.go` +11 |
| POST | `/api/v1/approval/submit` | `handleSubmitApproval` |  | signed-in: approval.default | every signed-in role | `SupplierCodeForUser`, `LoadAttachmentParents` +2 | `internal/server/dast_workflow_abuse_test.go` +39 |
| POST | `/api/v1/crm/customer/merge` | `handleMergeCustomers` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `MergeCustomers` | `engines/crm_analytics_test.go` +2 |
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/finance/charge-entries/bill` | `handleBillChargeEntries` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `BillChargeEntries` | `engines/charge_codes_test.go` |
| GET | `/api/v1/grn-steps/open-pos` | `handleGRNStepsOpenPOs` | procurement | signed-in: procurement.default | every signed-in role | `GRNStepAllowed`, `OpenPOsForVendor` | `internal/server/grn_steps_store_scope_test.go` |
| GET | `/api/v1/grn-steps/{id}/charges` | `handleGRNChargeLines` | procurement | signed-in: procurement.default | every signed-in role | `GRNStepAllowed`, `GRNChargeLines` | `internal/server/grn_steps_store_scope_test.go` +1 |
| GET | `/api/v1/grn-steps` | `handleGRNStepsInbox` | procurement | signed-in: procurement.default | every signed-in role | `GRNStepAllowed`, `ListGRNInbox` +1 | `engines/grn_inbox_stage148_49_test.go` +10 |
| GET | `/api/v1/inventory/item-setup` | `handleGetItemSetup` |  | signed-in: doc.default | every signed-in role | `PreviewItemName`, `PreviewItemAlias` +3 | `engines/item_alias_test.go` +1 |
| POST | `/api/v1/manufacturing/subcontract-order/receive` | `handleReceiveSubcontractOrder` | manufacturing | signed-in: manufacturing.default | every signed-in role | `ReceiveFromSubcontractor` | `internal/server/manufacturing_posting_access_test.go` +2 |
| POST | `/api/v1/manufacturing/subcontract-order/send` | `handleSendSubcontractOrder` | manufacturing | signed-in: manufacturing.default | every signed-in role | `SendJobWork` | `engines/gst_inclusive_grn_test.go` +3 |
| GET | `/api/v1/procurement/contract/{id}/summary` | `handlePurchaseContractSummary` | procurement | signed-in: procurement.default | every signed-in role | `PurchaseContractSummary` | `engines/purchase_contract_test.go` |
| POST | `/api/v1/procurement/design-attribute` | `handleAddDesignAttributeValue` | procurement | signed-in: procurement.default | every signed-in role | `AddDesignAttributeValue`, `MapAttributeValueToItemName` | `engines/item_master_test.go` +1 |
| GET | `/api/v1/procurement/design-matrix` | `handleGetDesignMatrix` | procurement | signed-in: procurement.default | every signed-in role | `GetDesignMatrixFor` | `engines/item_master_test.go` |
| POST | `/api/v1/procurement/design/match` | `handleMatchDesign` | procurement | signed-in: procurement.default | every signed-in role | `FindMatchingDesignForVendor` | `engines/grn_steps_test.go` |
| GET | `/api/v1/procurement/design/{code}` | `handleGetDesign` | procurement | signed-in: procurement.default | every signed-in role | `GetDesign` | `engines/grn_pricing_test.go` |
| POST | `/api/v1/procurement/purchase-order/preview` | `handlePreviewPurchaseOrder` | procurement | signed-in: procurement.default | every signed-in role | `PriceDesignRows`, `StampPOPricing` +3 | `internal/server/po_design_agreement_test.go` +9 |
| POST | `/api/v1/procurement/purchase-order/{id}/cancel` | `handlePOCancel` | procurement | signed-in: procurement.default | every signed-in role | `CancelPurchaseOrder` | `engines/po_auto_cancel_test.go` |
| POST | `/api/v1/procurement/purchase-order/{id}/line/{n}/close-rest` | `handlePOLineCloseRest` | procurement | signed-in: procurement.default | every signed-in role | `StopPOLine`, `ClosePOLineRest` | `engines/po_line_control_test.go` |
| POST | `/api/v1/procurement/purchase-order/{id}/line/{n}/control` | `handlePOLineControl` | procurement | signed-in: procurement.default | every signed-in role | `SetPOLineControl` | `engines/expected_arrivals_stage148_34_test.go` +1 |
| POST | `/api/v1/procurement/purchase-order/{id}/line/{n}/stop` | `handlePOLineStop` | procurement | signed-in: procurement.default | every signed-in role | `StopPOLine`, `ClosePOLineRest` | `engines/po_line_control_test.go` |
| GET | `/api/v1/procurement/purchase-order/{id}/reconciliation` | `handlePOReconciliation` | procurement | signed-in: procurement.default | every signed-in role | `PurchaseOrderReconciliation` | `engines/po_line_control_test.go` +3 |
| POST | `/api/v1/procurement/purchase-order/{id}/short-close` | `handlePOShortClose` | procurement | signed-in: procurement.default | every signed-in role | `ShortClosePurchaseOrder` | `engines/po_partial_receipt_test.go` +1 |
| GET | `/api/v1/procurement/purchase-returns/context` | `handlePurchaseReturnContext` | procurement | signed-in: procurement.default | every signed-in role | `IsApprovalGated`, `GetPurchaseReturnable` | `engines/approval_sod_test.go` +2 |
| POST | `/api/v1/procurement/purchase-returns/{id}/post` | `handlePostPurchaseReturn` | procurement | signed-in: procurement.default | every signed-in role | `GetPurchaseReturn`, `PostPurchaseReturn` | `engines/atomicity_ledger_test.go` +9 |
| GET | `/api/v1/reports/run/{id}` | `handleRunReport` | reports | signed-in: reports.default | every signed-in role | `WithReportPage`, `RunReportWithControlTotals` +5 | `internal/server/module_manifest_test.go` +16 |

### `public/view-product-sheet.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/pim/product-sheet/import` | `handleProductSheet` | pim | signed-in: pim.default | every signed-in role | `ImportProductSheet`, `NamedUpload` | `internal/server/product_sheet_fixa_test.go` +5 |
| POST | `/api/v1/pim/product-sheet/preview` | `handleProductSheet` | pim | signed-in: pim.default | every signed-in role | `ImportProductSheet`, `NamedUpload` | `internal/server/product_sheet_fixa_test.go` +5 |

### `public/view-profile.js`

Screens: Profile (`#/view/profile`; help: Your first sign-in, verified 2026-11-14; Security, Roles & Approvals, verified 2026-11-15).  
Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/me/change-password` | `handleChangePassword` |  | signed-in: me.default | every signed-in role | `ValidatePasswordStrength`, `InvalidateLiveUserState` +4 | `internal/server/security_read_only_test.go` +15 |
| POST | `/api/v1/me/mfa/devices/forget` | `handleForgetMyMFADevices` |  | signed-in: me.default | every signed-in role | `ForgetMFADevices` | **none** |
| POST | `/api/v1/me/mfa/recovery-codes/regenerate` | `handleMFARegenerateRecoveryCodes` |  | signed-in: me.default | every signed-in role | `GetUserMFAStatus`, `GenerateRecoveryCodes` +1 | `engines/tenant_lifecycle_walk_test.go` |
| GET | `/api/v1/me/mfa/recovery-codes` | `handleMFARecoveryStatus` |  | signed-in: me.default | every signed-in role | `GetUserMFAStatus`, `CountUnusedRecoveryCodes` +2 | `engines/tenant_lifecycle_walk_test.go` |
| POST | `/api/v1/me/mfa/reenroll/cancel` | `handleMFAReenrollCancel` |  | signed-in: me.default | every signed-in role | `CancelReenroll` | **none** |
| POST | `/api/v1/me/mfa/reenroll/confirm` | `handleMFAReenrollConfirm` |  | signed-in: me.default | every signed-in role | `GetPendingReenrollSecret`, `VerifyTOTPCode` +4 | `internal/server/mfa_recovery_test.go` +3 |
| POST | `/api/v1/me/mfa/reenroll` | `handleMFAReenrollStart` |  | signed-in: me.default | every signed-in role | `GenerateTOTPSecret`, `SetPendingReenrollSecret` +1 | `internal/server/mfa_recovery_test.go` +3 |
| GET | `/api/v1/me` | `handleGetProfile` |  | signed-in: me.default | every signed-in role | `CompanyDisplayName`, `GetSettingBool` +1 | `internal/server/admin_password_reset_test.go` +13 |
| PUT | `/api/v1/me` | `handleUpdateProfile` |  | signed-in: me.default | every signed-in role | `SendRecoveryEmailChangedNotice` | `internal/server/admin_password_reset_test.go` +4 |

### `public/view-purchase-contracts.js`

Screens: Contracts (`#/view/purchase-contracts`; help: Purchase contracts and service entries, verified 2026-11-14).  
Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/procurement/contract/{id}/activate` | `handleActivatePurchaseContract` | procurement | signed-in: procurement.default | every signed-in role | `ActivatePurchaseContract` | `engines/purchase_contract_test.go` |
| POST | `/api/v1/procurement/contract/{id}/close` | `handleClosePurchaseContract` | procurement | signed-in: procurement.default | every signed-in role | `ClosePurchaseContract` | **none** |
| GET | `/api/v1/procurement/contract/{id}/summary` | `handlePurchaseContractSummary` | procurement | signed-in: procurement.default | every signed-in role | `PurchaseContractSummary` | `engines/purchase_contract_test.go` |

### `public/view-purchase-jobs.js`

Screens: Purchase to Store (`#/view/purchase-jobs`; help: Procurement, verified 2026-12-03).  
Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/procurement/purchase-jobs` | `handleListPurchaseJobs` | procurement | signed-in: procurement.default | every signed-in role | `ListPurchaseJobs` | `engines/procurement_purchase_to_store_test.go` +1 |
| POST | `/api/v1/procurement/purchase-jobs` | `handlePurchaseJobUpload` | procurement | signed-in: procurement.default | every signed-in role | `PurchaseJobFromFile` | `engines/procurement_purchase_to_store_test.go` +1 |

### `public/view-purchase-trust.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/procurement/purchase-rate-history` | `handlePurchaseRateHistory` | procurement | signed-in: procurement.default | every signed-in role | `RoleMaySeeCost`, `ItemPurchaseRateHistory` | `internal/server/purchase_trust_access_test.go` +1 |
| GET | `/api/v1/procurement/vendor-scorecard` | `handleVendorScorecard` | procurement | signed-in: procurement.default | every signed-in role | `VendorScorecardFor` | `engines/quality_supplier_scar_test.go` +1 |

### `public/view-quality-scar.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/quality/aql-plan` | `handleAQLPlan` | quality | signed-in: quality.default | every signed-in role | `AQLSamplePlan` | `engines/quality_aql_sampling_test.go` |
| POST | `/api/v1/quality/scar/{id}/step` | `handleAdvanceSCAR` | quality | signed-in: quality.default | every signed-in role | `AdvanceSCAR` | `engines/quality_supplier_scar_test.go` |
| POST | `/api/v1/quality/scar` | `handleOpenSCAR` | quality | signed-in: quality.default | every signed-in role | `OpenSCAR` | `engines/quality_supplier_scar_test.go` |

### `public/view-quality.js`

Owners: M15, M16. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/approval/submit` | `handleSubmitApproval` |  | signed-in: approval.default | every signed-in role | `SupplierCodeForUser`, `LoadAttachmentParents` +2 | `internal/server/dast_workflow_abuse_test.go` +39 |
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/quality/coa/{id}/reject` | `handleRejectCertificateOfAnalysis` | quality | signed-in: quality.default | every signed-in role | `RejectCertificateOfAnalysis` | `engines/quality_maintenance_test.go` |
| POST | `/api/v1/quality/coa/{id}/release` | `handleReleaseCertificateOfAnalysis` | quality | signed-in: quality.default | every signed-in role | `ReleaseCertificateOfAnalysis` | `engines/quality_maintenance_test.go` |
| POST | `/api/v1/quality/coa` | `handleCreateCertificateOfAnalysis` | quality | signed-in: quality.default | every signed-in role | `CreateCertificateOfAnalysis` | `engines/quality_maintenance_test.go` |
| POST | `/api/v1/quality/inspection/{id}/dispose` | `handleDisposeQualityInspection` | quality | signed-in: quality.default | every signed-in role | `DisposeQualityInspection` | `engines/quality_inspection_test.go` |
| POST | `/api/v1/quality/inspection` | `handleRecordQualityInspection` | quality | signed-in: quality.default | every signed-in role | `RecordQualityInspection` | `engines/quality_aql_sampling_test.go` +1 |
| POST | `/api/v1/quality/maintenance-order/{id}/cancel` | `handleCancelMaintenanceOrder` | quality | signed-in: quality.default | every signed-in role | `CancelMaintenanceOrder` | `engines/quality_maintenance_test.go` |
| POST | `/api/v1/quality/maintenance-order/{id}/complete` | `handleCompleteMaintenanceOrder` | quality | signed-in: quality.default | every signed-in role | `CompleteMaintenanceOrderWith` | `engines/maintenance_cost_test.go` +1 |
| POST | `/api/v1/quality/maintenance-order/{id}/schedule` | `handleScheduleMaintenanceOrder` | quality | signed-in: quality.default | every signed-in role | `ScheduleMaintenanceOrderOn` | `engines/quality_inspection_test.go` |
| POST | `/api/v1/quality/maintenance-order/{id}/start` | `handleStartMaintenanceOrder` | quality | signed-in: quality.default | every signed-in role | `StartMaintenanceOrderBy` | `engines/maintenance_cost_test.go` +1 |
| POST | `/api/v1/quality/maintenance-order` | `handleCreateMaintenanceOrder` | quality | signed-in: quality.default | every signed-in role | `CreateMaintenanceOrder` | `engines/maintenance_cost_test.go` |
| POST | `/api/v1/quality/ncr/{id}/close` | `handleCloseNonConformanceReport` | quality | signed-in: quality.default | every signed-in role | `CloseNonConformanceWithEvidence` | `engines/quality_inspection_test.go` |
| POST | `/api/v1/quality/ncr/{id}/investigate` | `handleInvestigateNonConformanceReport` | quality | signed-in: quality.default | every signed-in role | `InvestigateNonConformanceReport` | `engines/quality_inspection_test.go` +1 |
| POST | `/api/v1/quality/ncr/{id}/plan-corrective-action` | `handlePlanCorrectiveAction` | quality | signed-in: quality.default | every signed-in role | `PlanCorrectiveActionFor` | `engines/quality_inspection_test.go` |
| POST | `/api/v1/quality/ncr` | `handleCreateNonConformanceReport` | quality | signed-in: quality.default | every signed-in role | `RaiseNonConformance` | **none** |

### `public/view-receipt.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/finance/receipts/open-items` | `handleCustomerOpenItems` |  | signed-in: finance.statements | Super Admin, Admin, Administrator, Store Supervisor, Accounts Payable, Accounts Receivable, Accountant, Auditor | `CustomerOpenItems` | `engines/guide_enhancement_till_close_test.go` |
| GET | `/api/v1/finance/receipts` | `handleCustomerReceipts` |  | signed-in: finance.statements | Super Admin, Admin, Administrator, Store Supervisor, Accounts Payable, Accounts Receivable, Accountant, Auditor | `ListCustomerReceipts`, `RecordCustomerReceipt` | `engines/finance_payment_links_test.go` +3 |
| POST | `/api/v1/finance/receipts` | `handleCustomerReceipts` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `ListCustomerReceipts`, `RecordCustomerReceipt` | `engines/finance_payment_links_test.go` +3 |

### `public/view-reports.js`

Screens: Reports (`#/view/reports`; help: Audit trail, verified 2026-12-01; Finding your way around, verified 2026-09-24; Keyboard shortcuts and quick codes, verified 2026-10-26; Open a shop and make your first sale, verified 2026-11-15; What this system is, verified 2026-11-24; CRM & Loyalty, verified 2026-11-15; Custom dashboards, verified 2026-10-22; Finance & Tax, verified 2026-11-15; Inventory & Warehouse Operations, verified 2026-11-15; Product Information Management, verified 2026-12-03; Point of Sale, verified 2026-11-16; Procurement, verified 2026-12-03; Batch, Serial & Expiry Traceability, verified 2026-11-15; Report catalog (part 2), verified 2026-09-10; Report catalog (part 3), verified 2026-09-10; Report catalog (part 4), verified 2026-09-10; Report catalog (part 5), verified 2026-09-10; Report catalog, verified 2026-09-10; A day as a category manager, verified 2026-11-24; A day in finance, verified 2026-11-24; A day as a store manager, verified 2026-11-24), Inventory (`#/view/inventory`; help: Finding your way around, verified 2026-09-24; Open a shop and make your first sale, verified 2026-11-15; Inventory & Warehouse Operations, verified 2026-11-15; A day as a store manager, verified 2026-11-24; Troubleshooting by symptom, verified 2026-11-24).  
Owners: M25, M26. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/admin/master-merges` | `handleMasterMerges` |  | admin: admin.master-merges | Super Admin, Admin | `ListMasterMerges`, `RequestMasterMerge` | `engines/master_merge_test.go` |
| POST | `/api/v1/admin/master-merges` | `handleMasterMerges` |  | admin: admin.master-merges | Super Admin, Admin | `ListMasterMerges`, `RequestMasterMerge` | `engines/master_merge_test.go` |
| ANY | `/api/v1/crm/segments` | `handleCRMSegments` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMSegments`, `CountCRMSegment` +4 | `engines/crm_consent_age_test.go` +4 |
| DELETE | `/api/v1/dashboards/layouts/{id}` | `handleDeleteDashboardLayout` | reports | signed-in: reports.default | every signed-in role | `DeleteDashboardLayout` | `engines/dashboard_test.go` |
| GET | `/api/v1/dashboards/layouts` | `handleDashboardLayouts` | reports | signed-in: reports.default | every signed-in role | `ListDashboardLayouts`, `SaveDashboardLayout` | `engines/dashboard_custom_test.go` +2 |
| POST | `/api/v1/dashboards/layouts` | `handleDashboardLayouts` | reports | signed-in: reports.default | every signed-in role | `ListDashboardLayouts`, `SaveDashboardLayout` | `engines/dashboard_custom_test.go` +2 |
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/finance/reconciliation/exceptions` | `handleReconciliationException` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `SetReconciliationException` | `engines/dashboard_kpi_confidence_test.go` +4 |
| GET | `/api/v1/inventory/stock` | `handleInventoryStock` | inventory | signed-in: inventory.default | every signed-in role | `GetSettingInt`, `InventoryStockPage` | `internal/server/inventory_stock_test.go` +9 |
| GET | `/api/v1/pim/media/{id}/thumbnail` | `handlePIMMediaThumbnail` | pim | signed-in: pim.default | every signed-in role | `ReadMediaThumbnail` | `engines/image_drive_copy_test.go` +2 |
| GET | `/api/v1/reports/drilldown/{id}` | `handleReportDrillDown` | reports | signed-in: reports.default | every signed-in role | `RunReportDrillDownContext` | `engines/report_store_scope_test.go` |
| POST | `/api/v1/reports/export/{id}/cancel` | `handleCancelReportExport` | reports | signed-in: reports.default | every signed-in role | `CancelReportExportJob` | `engines/export_links_test.go` |
| GET | `/api/v1/reports/export/{id}` | `handleGetReportExport` | reports | signed-in: reports.default | every signed-in role | `ReportExportJobVisible`, `GetReportExportJob` +1 | `internal/server/mfa_tiers_test.go` +8 |
| POST | `/api/v1/reports/export` | `handleCreateReportExport` | reports | signed-in: reports.default | every signed-in role | `CreateReportExportJob`, `LogSystemError` | `internal/server/module_manifest_test.go` +9 |
| GET | `/api/v1/reports/exports` | `handleListMyReportExports` | reports | signed-in: reports.default | every signed-in role | `ListMyReportExportJobs` | `engines/export_links_test.go` +1 |
| GET | `/api/v1/reports/gst-return-summary` | `handleGSTReturnSummary` | reports | signed-in: finance.statements | Super Admin, Admin, Administrator, Store Supervisor, Accounts Payable, Accounts Receivable, Accountant, Auditor | `GetGSTReturnSummary` | `engines/gst_returns_files_test.go` +2 |
| GET | `/api/v1/reports/payables-ageing` | `handlePayablesAgeingReport` | reports | signed-in: finance.statements | Super Admin, Admin, Administrator, Store Supervisor, Accounts Payable, Accounts Receivable, Accountant, Auditor | `GetPayablesAgeingReport` | **none** |
| GET | `/api/v1/reports/receivables-ageing` | `handleReceivablesAgeingReport` | reports | signed-in: finance.statements | Super Admin, Admin, Administrator, Store Supervisor, Accounts Payable, Accounts Receivable, Accountant, Auditor | `GetReceivablesAgeingReport` | **none** |
| GET | `/api/v1/reports/run/{id}` | `handleRunReport` | reports | signed-in: reports.default | every signed-in role | `WithReportPage`, `RunReportWithControlTotals` +5 | `internal/server/module_manifest_test.go` +16 |
| GET | `/api/v1/reports/runs/{id}` | `handleRecentReportRuns` | reports | signed-in: reports.default | every signed-in role | `ListRecentReportRuns` | `engines/report_schedules_test.go` |
| POST | `/api/v1/reports/schedules/{kind}/{id}/{action}` | `handleReportScheduleAction` | reports | signed-in: reports.default | every signed-in role | `SetReportSchedulePaused`, `ClaimReportScheduleRun` | `engines/report_schedules_test.go` +1 |
| GET | `/api/v1/reports/schedules` | `handleListReportSchedules` | reports | signed-in: reports.default | every signed-in role | `ListReportSchedules` | `engines/report_schedules_test.go` |

### `public/view-reprint.js`

Screens: Reprint (`#/view/reprint`; help: Printing - stickers and document templates, verified 2026-10-19).  
Owners: M27. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/print/history` | `handleDocumentPrintHistory` |  | signed-in: doc.default | every signed-in role | `EnabledModuleDoctypes`, `ListDocumentPrints` | `engines/print_history_test.go` |

### `public/view-returns.js`

Screens: Returns (`#/view/returns`; help: Returns and refunds, verified 2026-11-15).  
Owners: M06. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/refunds/{id}/approve` | `handleApproveRefundRequest` | oms | signed-in: oms.default | every signed-in role | `CheckRefundStoreAccess`, `ApproveRefundRequest` | `engines/engines_test.go` +8 |
| POST | `/api/v1/refunds/{id}/process` | `handleProcessRefundRequest` | oms | signed-in: oms.default | every signed-in role | `CheckRefundStoreAccess`, `ProcessRefundRequest` | `engines/atomicity_ledger_test.go` +10 |
| POST | `/api/v1/returns/{id}/approve` | `handleApproveReturnRequest` | oms | signed-in: oms.default | every signed-in role | `CheckReturnStoreAccess`, `ApproveReturnRequest` | `internal/server/returns_test.go` +14 |
| POST | `/api/v1/returns/{id}/qc` | `handleApplyReturnQC` | oms | signed-in: oms.default | every signed-in role | `CheckReturnStoreAccess`, `SetDocumentStockField` +1 | `engines/bld017_economic_properties_test.go` +17 |
| POST | `/api/v1/returns/{id}/receive` | `handleReceiveReturnRequest` | oms | signed-in: oms.default | every signed-in role | `CheckReturnStoreAccess`, `ReceiveReturnRequest` | `internal/server/admission_till_write_test.go` +16 |
| POST | `/api/v1/returns/{id}/reject` | `handleRejectReturnRequest` | oms | signed-in: oms.default | every signed-in role | `CheckReturnStoreAccess`, `RejectReturnRequest` | `internal/server/returns_test.go` +2 |
| POST | `/api/v1/returns/{id}/reverse-pickup` | `handleScheduleReturnReversePickup` | oms | signed-in: oms.default | every signed-in role | `CheckReturnStoreAccess`, `ScheduleReturnReversePickup` | `internal/server/page_inventory_test.go` +2 |

### `public/view-rf-traceability.js`

Screens: RF Traceability (`#/view/rf-traceability`; help: RF lot and serial tasks, verified 2026-12-08; Warehouse (WMS) - what each screen is for, verified 2026-10-18).  
Owners: M08–M11. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/grn-steps/open-pos` | `handleGRNStepsOpenPOs` | procurement | signed-in: procurement.default | every signed-in role | `GRNStepAllowed`, `OpenPOsForVendor` | `internal/server/grn_steps_store_scope_test.go` |
| GET | `/api/v1/grn-steps/{id}` | `handleGRNStepsGet` | procurement | signed-in: procurement.default | every signed-in role | `GRNStepAllowed`, `GetGRNStepView` | `internal/server/grn_steps_store_scope_test.go` +3 |
| GET | `/api/v1/grn-steps` | `handleGRNStepsInbox` | procurement | signed-in: procurement.default | every signed-in role | `GRNStepAllowed`, `ListGRNInbox` +1 | `engines/grn_inbox_stage148_49_test.go` +10 |
| POST | `/api/v1/wms/batch/consume` | `handleBatchConsume` | wms | signed-in: wms.default | every signed-in role | `ValidateBatchForIssue`, `ValidateSerialForIssue` +4 | `engines/serial_issue_gate_test.go` +1 |
| POST | `/api/v1/wms/batch/expiry-sweep` | `handleBatchExpirySweep` | wms | signed-in: wms.default | every signed-in role | `SweepExpiredBatches` | `engines/traceability_test.go` |
| POST | `/api/v1/wms/batch/putaway` | `handleBatchPutaway` | wms | signed-in: wms.default | every signed-in role | `RecordBatchPutaway` | `engines/traceability_test.go` |
| POST | `/api/v1/wms/piece-codes` | `handlePieceCodeMint` | wms | signed-in: wms.default | every signed-in role | `PieceCodesSwitchedOn`, `PieceCodesOn` +1 | `internal/server/rf_probes_test.go` +1 |
| POST | `/api/v1/wms/serial/status` | `handleSerialStatus` | wms | signed-in: wms.default | every signed-in role | `TransitionSerialStatus` | `engines/piece_hold_stage148_41_test.go` +1 |
| POST | `/api/v1/wms/work-queue` | `handleWorkQueue` | wms | signed-in: wms.default | every signed-in role | `LocationOutOfScope`, `LocationOutOfScopeMessage` +8 | `internal/server/rf_probes_test.go` +4 |

### `public/view-rfq.js`

Screens: Request for Quotation (`#/view/rfq`; help: Procurement, verified 2026-12-03).  
Owners: M03, M04. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/rfq/save` | `handleSaveRFQ` | rfq | signed-in: rfq.default | every signed-in role | `SaveRFQ` | `engines/rfq_sourcing_test.go` |
| POST | `/api/v1/rfq/{id}/award` | `handleAwardRFQ` | rfq | signed-in: rfq.default | every signed-in role | `AwardRFQ` | `engines/rfq_sourcing_test.go` |
| GET | `/api/v1/rfq/{id}/comparison` | `handleRFQComparison` | rfq | signed-in: rfq.default | every signed-in role | `GetRFQComparison` | `engines/rfq_sourcing_test.go` |
| POST | `/api/v1/rfq/{id}/decline` | `handleDeclineRFQ` | rfq | signed-in: rfq.default | every signed-in role | `DeclineRFQ` | `engines/rfq_sourcing_test.go` |
| POST | `/api/v1/rfq/{id}/invite` | `handleInviteRFQVendors` | rfq | signed-in: rfq.default | every signed-in role | `InviteRFQVendors` | `engines/rfq_sourcing_test.go` |
| POST | `/api/v1/rfq/{id}/quote` | `handleRecordVendorQuote` | rfq | signed-in: rfq.default | every signed-in role | `RecordVendorQuote` | `engines/rfq_sourcing_test.go` |

### `public/view-roles.js`

Screens: Roles (`#/view/roles`; help: Security, Roles & Approvals, verified 2026-11-15; A day as an administrator, verified 2026-11-24; Which journey is mine, verified 2026-11-24).  
Owners: M29. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/admin/role-permissions/changes` | `handleRoleGrantChanges` |  | admin: admin.role-permissions | Super Admin, Admin | `ListRoleGrantChanges` | `internal/server/role_change_test.go` |
| POST | `/api/v1/admin/role-permissions/rollback` | `handleRoleGrantRollback` |  | admin: admin.role-permissions | Super Admin, Admin | `RollbackRoleGrantChange` | `internal/server/role_change_test.go` +1 |
| GET | `/api/v1/admin/role-permissions` | `handleRolePermissions` |  | admin: admin.role-permissions | Super Admin, Admin | `PreviewRoleGrantChange`, `ChangeRoleGrants` | `internal/server/role_change_test.go` +1 |
| POST | `/api/v1/admin/role-permissions` | `handleRolePermissions` |  | admin: admin.role-permissions | Super Admin, Admin | `PreviewRoleGrantChange`, `ChangeRoleGrants` | `internal/server/role_change_test.go` +1 |
| GET | `/api/v1/admin/roles/landing` | `handleRoleLanding` |  | admin: admin.roles | Super Admin, Admin | `SetRoleLanding`, `ResolveRoleLanding` +1 | `internal/server/shell_ui_contract_test.go` +1 |
| POST | `/api/v1/admin/roles/landing` | `handleRoleLanding` |  | admin: admin.roles | Super Admin, Admin | `SetRoleLanding`, `ResolveRoleLanding` +1 | `internal/server/shell_ui_contract_test.go` +1 |
| GET | `/api/v1/admin/roles/stores` | `handleRoleStores` |  | admin: admin.roles | Super Admin, Admin | `ListRoleStoreAccess`, `GetRoleStoreAccess` +3 | `internal/server/role_change_test.go` +2 |
| POST | `/api/v1/admin/roles/stores` | `handleRoleStores` |  | admin: admin.roles | Super Admin, Admin | `ListRoleStoreAccess`, `GetRoleStoreAccess` +3 | `internal/server/role_change_test.go` +2 |
| GET | `/api/v1/admin/roles` | `handleListRoles` |  | admin: admin.roles | Super Admin, Admin | - | `internal/server/setup_operator_test.go` +1 |
| POST | `/api/v1/admin/roles` | `handleCreateRole` |  | admin: admin.roles | Super Admin, Admin | `RoleTemplateFor`, `ApplyRoleTemplateMigration` | `internal/server/setup_operator_test.go` +6 |
| GET | `/api/v1/admin/users` | `handleListUsers` |  | admin: admin.users | Super Admin, Admin | `NotSupportUserSQL` | `internal/server/bld020_boundary_matrix_test.go` +3 |
| POST | `/api/v1/admin/users` | `handleCreateUser` |  | admin: admin.users | Super Admin, Admin | `IsSuperAdmin`, `IsPlatformTenant` +8 | `internal/server/bld020_boundary_matrix_test.go` +16 |

### `public/view-sales-history.js`

Screens: Sales History (`#/view/sales-history`; help: Point of Sale, verified 2026-11-16).  
Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| GET | `/api/v1/pos/sales-history` | `handlePOSSalesHistory` |  | signed-in: pos.default | every signed-in role | `UserStoreAccess`, `SearchSalesHistory` | `internal/server/admission_till_write_test.go` +3 |
| GET | `/api/v1/returns/eligibility` | `handleReturnEligibility` | oms | signed-in: oms.default | every signed-in role | `ResolveReturnEligibility`, `BillCancelStateFor` | `internal/server/returns_test.go` +2 |

### `public/view-sales-invoice.js`

Owners: M17, M18. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/pricing/line` | `handlePricingLine` |  | signed-in: pos.default | every signed-in role | `ResolveCustomerLink`, `ResolveCustomerLinePrice` +2 | `engines/b2b_pricing_test.go` |

### `public/view-security-notify.js`

Screens: Privacy approvals (`#/view/privacy-approvals`; help: Privacy approvals, verified 2026-11-14).  
Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/admin/security/export/backfill` | `handleSecurityExportBackfill` |  | admin: admin.audit-logs | Super Admin, Admin | `StartSecurityExportBackfill` | `engines/security_export_backfill_test.go` |
| POST | `/api/v1/admin/security/export/test` | `handleSecurityExportTest` |  | admin: admin.audit-logs | Super Admin, Admin | `TestSecurityExport` | `engines/security_export_test.go` |
| GET | `/api/v1/admin/security/export` | `handleSecurityExportStatus` |  | admin: admin.audit-logs | Super Admin, Admin | `GetSecurityExportStatus` | `internal/server/handlers_security_notify_test.go` +3 |
| POST | `/api/v1/admin/security/export` | `handleSecurityExportSave` |  | admin: admin.audit-logs | Super Admin, Admin | `SaveSecurityExport`, `GetSecurityExportStatus` | `internal/server/handlers_security_notify_test.go` +3 |
| GET | `/api/v1/admin/security/notify/approvers` | `handleNotifyApprovers` |  | admin: admin.audit-logs | Super Admin, Admin | `NotifyApproverCandidates` | `internal/server/handlers_security_notify_test.go` +1 |
| POST | `/api/v1/admin/security/notify/decide` | `handleNotifyDecide` |  | admin: admin.audit-logs | Super Admin, Admin | `RecordNotifyDecision` | `internal/server/handlers_security_notify_test.go` +1 |
| GET | `/api/v1/admin/security/notify/decisions` | `handleNotifyDecisions` |  | admin: admin.privacy-approval | Super Admin, Admin, Privacy Approver | `RoleHasCapability`, `ListNotifyDecisions` | `internal/server/handlers_security_notify_test.go` +3 |
| POST | `/api/v1/admin/security/notify/incidents` | `handleNotifyIncidentOpen` |  | admin: admin.audit-logs | Super Admin, Admin | `OpenNotifyIncident` | `internal/server/handlers_security_notify_test.go` +1 |
| GET | `/api/v1/admin/security/notify/matrix` | `handleNotifyMatrix` |  | admin: admin.audit-logs | Super Admin, Admin | `CurrentNotifyMatrix`, `NotifyMatrixVersions` | `internal/server/handlers_security_notify_test.go` +1 |
| POST | `/api/v1/admin/security/notify/matrix` | `handleNotifyMatrixSave` |  | admin: admin.audit-logs | Super Admin, Admin | `SaveNotifyMatrix` | `internal/server/handlers_security_notify_test.go` +1 |
| POST | `/api/v1/admin/security/notify/review` | `handleNotifyReview` |  | admin: admin.privacy-approval | Super Admin, Admin, Privacy Approver | `RoleHasCapability`, `ReviewNotifyDecision` | `internal/server/handlers_security_notify_test.go` +3 |

### `public/view-security.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/admin/audit-logs/forensic-export` | `handleForensicExport` |  | admin: admin.audit-logs | Super Admin, Admin | `BuildForensicPack`, `EncryptEvidencePack` | `engines/security_evidence_encryption_test.go` +1 |
| POST | `/api/v1/admin/audit-logs/seal-legacy` | `handleSealLegacyAudit` |  | admin: admin.audit-logs | Super Admin, Admin | `SealLegacyAuditRows` | `engines/audit_seal_legacy_test.go` |
| GET | `/api/v1/admin/security/access-reviews` | `handleListAccessReviews` |  | admin: admin.users | Super Admin, Admin | `ListAccessReviews` | `engines/identity_access_review_test.go` |
| POST | `/api/v1/admin/security/access-reviews` | `handleRecordAccessReview` |  | admin: admin.users | Super Admin, Admin | `IsPlatformSupportUser`, `RecordAccessReview` | `engines/identity_access_review_test.go` |
| POST | `/api/v1/admin/security/detections/run` | `handleRunSecurityDetections` |  | admin: admin.audit-logs | Super Admin, Admin | `RunSecurityDetections` | `engines/one_evidence_test.go` +3 |
| POST | `/api/v1/admin/security/freeze-exports` | `handleFreezeExports` |  | admin: admin.audit-logs | Super Admin, Admin | `SetExportFreeze` | `internal/server/security_ops_test.go` +2 |
| POST | `/api/v1/admin/security/freeze-integrations` | `handleFreezeIntegrations` |  | admin: admin.audit-logs | Super Admin, Admin | `SetIntegrationFreeze` | `internal/server/security_ops_test.go` +1 |
| GET | `/api/v1/admin/security/posture` | `handleSecurityPosture` |  | admin: admin.audit-logs | Super Admin, Admin | `GetSecurityPosture` | `internal/server/security_ops_test.go` +7 |
| POST | `/api/v1/admin/security/read-only` | `handleReadOnlyMode` |  | admin: admin.audit-logs | Super Admin, Admin | `SetReadOnlyMode` | `internal/server/security_read_only_test.go` |
| POST | `/api/v1/admin/security/sessions/end` | `handleEndPrivilegedSession` |  | admin: admin.audit-logs | Super Admin, Admin | `EndPrivilegedSession` | `internal/server/privileged_sessions_test.go` |
| GET | `/api/v1/admin/security/sessions` | `handleListPrivilegedSessions` |  | admin: admin.audit-logs | Super Admin, Admin | `ListPrivilegedSessions` | `internal/server/privileged_sessions_test.go` |
| POST | `/api/v1/admin/security/sign-out-all` | `handleSignOutAllUsers` |  | admin: admin.audit-logs | Super Admin, Admin | `SignOutAllUsers` | **none** |
| POST | `/api/v1/admin/security/sign-out-user` | `handleSignOutUserEverywhere` |  | admin: admin.audit-logs | Super Admin, Admin | `IsPlatformSupportUser`, `SignOutUserEverywhere` | `internal/server/security_ops_test.go` +1 |
| GET | `/api/v1/admin/security/trail` | `handleSecurityTrail` |  | admin: admin.audit-logs | Super Admin, Admin | `InvestigationTrail` | `engines/security_test.go` |
| GET | `/api/v1/admin/users` | `handleListUsers` |  | admin: admin.users | Super Admin, Admin | `NotSupportUserSQL` | `internal/server/bld020_boundary_matrix_test.go` +3 |
| POST | `/api/v1/admin/users` | `handleCreateUser` |  | admin: admin.users | Super Admin, Admin | `IsSuperAdmin`, `IsPlatformTenant` +8 | `internal/server/bld020_boundary_matrix_test.go` +16 |

### `public/view-service-desk.js`

Screens: Service desk (`#/view/service-desk`; help: CRM & Loyalty, verified 2026-11-15).  
Owners: M21–M24. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/projects/milestone/complete` | `handleCompleteProjectMilestone` | finance | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `CompleteProjectMilestone` | `engines/expense_project_service_test.go` |
| POST | `/api/v1/projects/revenue/run` | `handleRunProjectRevenue` | finance | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `RunProjectRevenue` | `engines/expense_project_service_test.go` |
| GET | `/api/v1/projects/{id}/ledger` | `handleProjectLedger` | finance | signed-in: finance.default | every signed-in role | `ProjectLedger` | `engines/service_desk_test.go` |
| GET | `/api/v1/service/contracts/{id}` | `handleServiceContractView` | service | signed-in: service.default | every signed-in role | `ServiceContractView` | `engines/service_desk_test.go` |
| GET | `/api/v1/service/desk` | `handleServiceDesk` | service | signed-in: service.default | every signed-in role | `ServiceDesk` | `engines/service_desk_history_test.go` +1 |
| POST | `/api/v1/service/ticket` | `handleCreateServiceTicket` | service | signed-in: service.default | every signed-in role | `CreateServiceTicket` | `engines/service_desk_history_test.go` +3 |

### `public/view-service-entry.js`

Screens: Service entries (`#/view/service-entry`; help: Purchase contracts and service entries, verified 2026-11-14).  
Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/procurement/service-entry/po/{id}` | `handleServiceBalance` | procurement | signed-in: procurement.default | every signed-in role | `ServiceBalanceForPO` | **none** |
| POST | `/api/v1/procurement/service-entry/{id}/accept` | `handleAcceptServiceEntrySheet` | procurement | signed-in: procurement.default | every signed-in role | `AcceptServiceEntrySheet` | `engines/service_entry_test.go` |

### `public/view-set-off.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/finance/set-off/pairs/{id}/balances` | `handleSetOffBalances` |  | signed-in: finance.default | every signed-in role | `CanManagePeriodClose`, `GetSetOffBalances` | `engines/setoff_test.go` |
| GET | `/api/v1/finance/set-off/suggestions` | `handleSetOffSuggestions` |  | signed-in: finance.default | every signed-in role | `CanManagePeriodClose`, `SetOffEnabled` +1 | `engines/setoff_test.go` |
| POST | `/api/v1/finance/set-off/{id}/reverse` | `handleSetOffReverse` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `CanManagePeriodClose`, `ReverseSetOff` | `engines/setoff_test.go` |
| GET | `/api/v1/finance/set-off/{id}/statement` | `handleSetOffStatement` |  | signed-in: finance.default | every signed-in role | `CanManagePeriodClose`, `GetSetOffStatement` | `engines/setoff_test.go` |

### `public/view-setup-workbook.js`

Owners: M01, M30. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/admin/setup-workbook/apply` | `handleSetupWorkbookApply` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | `ReadXLSX`, `GetDocTypeMeta` +3 | `internal/server/setup_workbook_test.go` +25 |
| GET | `/api/v1/admin/setup-workbook/export` | `handleSetupWorkbookExport` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | `BusinessToday` | `internal/server/security_ops_test.go` +48 |
| POST | `/api/v1/admin/setup-workbook/preview` | `handleSetupWorkbookPreview` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | `ReadXLSX`, `GetDocTypeMeta` | `internal/server/setup_workbook_test.go` +25 |
| GET | `/api/v1/admin/setup-workbook/runs/{id}/file` | `handleSetupWorkbookRunFile` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | `GetSetupWorkbookRun`, `GetSetupWorkbookRunFile` | `internal/server/setup_operator_test.go` |
| GET | `/api/v1/admin/setup-workbook/runs/{id}` | `handleSetupWorkbookRun` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | `GetSetupWorkbookRun` | `internal/server/setup_operator_test.go` |
| GET | `/api/v1/admin/setup-workbook/runs` | `handleSetupWorkbookRuns` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | `ListSetupWorkbookRuns` | `internal/server/setup_operator_test.go` |
| GET | `/api/v1/admin/setup-workbook/template` | `handleSetupWorkbookTemplate` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | - | **none** |

### `public/view-shopify.js`

Owners: M12, M13, M28. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/crm/segments` | `handleCRMSegments` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMSegments`, `CountCRMSegment` +4 | `engines/crm_consent_age_test.go` +4 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/integrations/credentials/disconnect` | `handleConnectorDisconnect` |  | admin: admin.integrations | Super Admin, Admin | `DisconnectConnectorCredentialContext` | `engines/connector_disconnect_test.go` |
| GET | `/api/v1/shopify/{channel}` | `handleShopifyOverview` |  | signed-in: oms.default | every signed-in role | `GetShopifyOverview` | `internal/server/security_rest_test.go` +1 |

### `public/view-stock-age.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/stock-age-inspections` | `handleStockAgeInspections` | quality | signed-in: quality.default | every signed-in role | `UserStoreAccess`, `ListStockAgeInspections` +1 | `internal/server/quality_stock_age_off_test.go` +3 |
| POST | `/api/v1/stock-age-inspections` | `handleStockAgeInspections` | quality | signed-in: quality.default | every signed-in role | `UserStoreAccess`, `ListStockAgeInspections` +1 | `internal/server/quality_stock_age_off_test.go` +3 |

### `public/view-stock-locations.js`

Screens: Stock Locations (`#/view/stock-locations`; help: Inventory & Warehouse Operations, verified 2026-11-15), Move Stock (`#/view/stock-moves`; help: Inventory & Warehouse Operations, verified 2026-11-15).  
Owners: M07, M10, M20. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/stock-locations/balance` | `handleStockLocationBalance` |  | signed-in: inventory.default | every signed-in role | `UserStoreAccess`, `ValidateUserMayWorkAt` +1 | `engines/stock_defaults_test.go` +4 |
| POST | `/api/v1/stock-locations/defaults` | `handleStockLocationDefault` |  | admin: admin.stock_locations | Super Admin, Admin | `SetStockLocationDefault` | `engines/stock_defaults_test.go` +1 |
| GET | `/api/v1/stock-locations/doc-lines` | `handleStockDocLines` |  | signed-in: inventory.default | every signed-in role | `UserStoreAccess`, `ValidateUserMayWorkAt` +2 | `engines/stock_locations_doc_lines_test.go` +2 |
| POST | `/api/v1/stock-locations/move` | `handleMoveStock` |  | signed-in: inventory.default | every signed-in role | `UserStoreAccess`, `ValidateUserMayWorkAt` +1 | `internal/server/admission_till_write_test.go` +5 |
| POST | `/api/v1/stock-locations/stores` | `handleStoreStockLocations` |  | admin: admin.stock_locations | Super Admin, Admin | `SetStoreStockLocations` | **none** |
| GET | `/api/v1/stock-locations` | `handleStockLocations` |  | signed-in: inventory.default | every signed-in role | `ListStockLocations`, `ListStores` +4 | `engines/inventory_stock_location_split_test.go` +6 |
| POST | `/api/v1/stock-locations` | `handleStockLocations` |  | admin: admin.stock_locations | Super Admin, Admin | `ListStockLocations`, `ListStores` +4 | `engines/inventory_stock_location_split_test.go` +6 |

### `public/view-stock-requests.js`

Screens: Stock Requests (`#/view/stock-requests`; help: Inventory & Warehouse Operations, verified 2026-11-15).  
Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| POST | `/api/v1/stock-requests/accept` | `handleAcceptStockRequest` | inventory | signed-in: inventory.default | every signed-in role | `AcceptStockRequest` | `engines/inventory_stock_requests_test.go` |
| POST | `/api/v1/stock-requests/auto-run` | `handleAutoRunStockRequests` | inventory | signed-in: inventory.default | every signed-in role | `RunAutoStockRequests` | `engines/inventory_stock_requests_test.go` |
| GET | `/api/v1/stock-requests/reasons` | `handleStockRequestReasons` | inventory | signed-in: inventory.default | every signed-in role | `ListStockRequestReasons` | **none** |
| POST | `/api/v1/stock-requests/reject` | `handleRejectStockRequest` | inventory | signed-in: inventory.default | every signed-in role | `RejectStockRequest` | `engines/inventory_stock_requests_test.go` |
| POST | `/api/v1/stock-requests/sources` | `handleStockRequestSources` | inventory | signed-in: inventory.default | every signed-in role | `SuggestRequestSources` | `engines/inventory_stock_requests_test.go` |
| GET | `/api/v1/stock-requests` | `handleListStockRequests` | inventory | signed-in: inventory.default | every signed-in role | `ListStockRequests` | `engines/inventory_stock_requests_test.go` |
| POST | `/api/v1/stock-requests` | `handleCreateStockRequest` | inventory | signed-in: inventory.default | every signed-in role | `CreateStockRequest` | `engines/inventory_stock_requests_test.go` +1 |

### `public/view-store.js`

Owners: M07, M10, M20. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/admin/roles/stores` | `handleRoleStores` |  | admin: admin.roles | Super Admin, Admin | `ListRoleStoreAccess`, `GetRoleStoreAccess` +3 | `internal/server/role_change_test.go` +2 |
| POST | `/api/v1/admin/roles/stores` | `handleRoleStores` |  | admin: admin.roles | Super Admin, Admin | `ListRoleStoreAccess`, `GetRoleStoreAccess` +3 | `internal/server/role_change_test.go` +2 |
| POST | `/api/v1/admin/users/location` | `handleSetUserLocation` |  | admin: admin.users | Super Admin, Admin | `IsPlatformSupportUser`, `SetUserDepartment` +3 | `internal/server/platform_support_test.go` +9 |
| GET | `/api/v1/admin/users/stores` | `handleUserStores` |  | admin: admin.users | Super Admin, Admin | `ListStores`, `IsPlatformSupportUser` +3 | `internal/server/platform_support_test.go` +6 |
| POST | `/api/v1/admin/users/stores` | `handleUserStores` |  | admin: admin.users | Super Admin, Admin | `ListStores`, `IsPlatformSupportUser` +3 | `internal/server/platform_support_test.go` +6 |
| GET | `/api/v1/me/stores` | `handleMyStores` |  | signed-in: me.default | every signed-in role | `ResolveLiveUserState`, `StoresFor` | `internal/server/screen_burst_test.go` +6 |
| POST | `/api/v1/me/working-store` | `handleSwitchWorkingStore` |  | signed-in: me.default | every signed-in role | `SwitchWorkingStore`, `ResolveLiveUserState` +2 | `internal/server/sign_in_test.go` +13 |

### `public/view-stores.js`

Screens: Stores (`#/view/stores`; help: Settings and configuration, verified 2026-11-16).  
Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |

### `public/view-subscription.js`

Screens: Subscription (`#/view/subscription`; help: Your Subscription, verified 2026-11-15; Settings and configuration, verified 2026-11-16).  
Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/saas/subscription` | `handleMySubscription` |  | admin: finance.default | Super Admin, Admin | `GetSaaSSubscription`, `SaaSUsageStatement` +2 | `internal/server/handlers_saas_billing_test.go` +2 |

### `public/view-supplier-portal.js`

Screens: Supplier portal (`#/view/supplier-portal`; help: The supplier portal, verified 2026-11-14).  
Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/supplier-portal/asn` | `handleSupplierPortalSendASN` | procurement | signed-in: supplier_portal.default | every signed-in role | `IsSupplierRole`, `ResolveSupplierVendor` +1 | `internal/server/supplier_portal_orders_test.go` +1 |
| GET | `/api/v1/supplier-portal/asns` | `handleSupplierPortalASNs` | procurement | signed-in: supplier_portal.default | every signed-in role | - | `internal/server/supplier_portal_orders_test.go` |
| GET | `/api/v1/supplier-portal/bills` | `handleSupplierPortalBills` | procurement | signed-in: supplier_portal.default | every signed-in role | - | `internal/server/supplier_portal_orders_test.go` |
| GET | `/api/v1/supplier-portal/orders` | `handleSupplierPortalOrders` | procurement | signed-in: supplier_portal.default | every signed-in role | - | `internal/server/supplier_portal_orders_test.go` |
| GET | `/api/v1/supplier-portal/payments` | `handleSupplierPortalPayments` | procurement | signed-in: supplier_portal.default | every signed-in role | - | `internal/server/supplier_portal_orders_test.go` |

### `public/view-tally-opening.js`

Screens: Tally Opening (`#/view/tally-opening`; help: Finance & Tax, verified 2026-11-15).  
Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/finance/tally-opening/preview` | `handleTallyOpeningPreview` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `PreviewTallyOpening` | `engines/finance_opening_balances_test.go` |
| POST | `/api/v1/finance/tally-opening/send` | `handleTallyOpeningSend` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `SendTallyOpening` | `engines/finance_opening_balances_test.go` +1 |
| GET | `/api/v1/finance/tally-opening` | `handleTallyOpeningStatus` |  | signed-in: finance.default | every signed-in role | `GetTallyOpening` | `engines/finance_opening_balances_test.go` |

### `public/view-tds-returns.js`

Screens: TDS (`#/view/tds`; help: Finance & Tax, verified 2026-11-15), TDS Certificates (`#/view/tds-certificates`; help: Finance & Tax, verified 2026-11-15).  
Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/approval/submit` | `handleSubmitApproval` |  | signed-in: approval.default | every signed-in role | `SupplierCodeForUser`, `LoadAttachmentParents` +2 | `internal/server/dast_workflow_abuse_test.go` +39 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/finance/tds/certificates/{id}/received` | `handleTDSCertificateReceived` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `MarkTDSCertificateReceived` | `engines/tds_vendor_returns_test.go` |
| GET | `/api/v1/finance/tds/certificates` | `handleTDSCertificates` |  | signed-in: finance.default | every signed-in role | `TDSCertificates` | `engines/tds_vendor_returns_test.go` |
| POST | `/api/v1/finance/tds/certificates` | `handleOpenTDSCertificate` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `OpenTDSCertificate` | `engines/tds_vendor_returns_test.go` |
| POST | `/api/v1/finance/tds/deposit/{id}/challan` | `handleRecordTDSChallan` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `RecordTDSChallan` | `engines/tds_vendor_returns_test.go` |
| POST | `/api/v1/finance/tds/deposit` | `handleCreateTDSDeposit` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `CreateTDSDeposit` | `engines/tds_vendor_returns_test.go` |
| GET | `/api/v1/finance/tds/due` | `handleTDSDue` |  | signed-in: finance.default | every signed-in role | `TDSDueList`, `BusinessToday` | `engines/acquirer_upi_statements_test.go` +46 |

### `public/view-transfer-allocation.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/transfer/allocation` | `handleTransferAllocationRun` | inventory | signed-in: inventory.default | every signed-in role | `GetAllocationRun` | `internal/server/admission_till_write_test.go` +1 |
| POST | `/api/v1/transfer/allocation` | `handleTransferAllocationUpload` | inventory | signed-in: inventory.default | every signed-in role | `RunStoreAllocation` | `internal/server/admission_till_write_test.go` +1 |

### `public/view-transfers.js`

Screens: Stock Movement (`#/view/transfers`; help: Inventory & Warehouse Operations, verified 2026-11-15; A day as a store manager, verified 2026-11-24; A day as a warehouse operator, verified 2026-11-24; Troubleshooting by symptom, verified 2026-11-24).  
Owners: M07, M10, M20. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/approval/decide` | `handleDecideApproval` |  | signed-in: approval.default | every signed-in role | `DecideApproval`, `FinishApprovedDocument` +3 | `internal/server/admin_password_reset_test.go` +73 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/stock-locations/doc-lines` | `handleStockDocLines` |  | signed-in: inventory.default | every signed-in role | `UserStoreAccess`, `ValidateUserMayWorkAt` +2 | `engines/stock_locations_doc_lines_test.go` +2 |
| POST | `/api/v1/transfer/approve-direct` | `handleApproveTransferOrderDirect` | inventory | signed-in: inventory.default | every signed-in role | `ApproveTransferOrderDirect` | `engines/transfer_lifecycle_test.go` |
| POST | `/api/v1/transfer/cancel` | `handleCancelTransferOrder` | inventory | signed-in: inventory.default | every signed-in role | `CancelTransferOrder` | `engines/posted_stays_posted_test.go` +3 |
| GET | `/api/v1/transfer/detail` | `handleTransferDetail` | inventory | signed-in: inventory.default | every signed-in role | `GetTransferDetail` | **none** |
| POST | `/api/v1/transfer/dispatch` | `handleDispatchTransferOrder` | inventory | signed-in: inventory.default | every signed-in role | `DispatchTransferOrderOpts` | `internal/server/admission_till_write_test.go` +1 |
| POST | `/api/v1/transfer/receive` | `handleReceiveTransferOrder` | inventory | signed-in: inventory.default | every signed-in role | `TransferOpenLines`, `ReceiveTransferOrderLines` | `engines/atomicity_commands_test.go` +7 |
| POST | `/api/v1/transfer/return` | `handleReturnTransferToSource` | inventory | signed-in: inventory.default | every signed-in role | `ReturnTransferToSource` | `engines/inventory_transit_posting_test.go` +1 |
| POST | `/api/v1/transfer/submit` | `handleSubmitTransferOrder` | inventory | signed-in: inventory.default | every signed-in role | `SubmitTransferOrderForApproval` | `engines/transfer_lifecycle_test.go` |
| POST | `/api/v1/wms/cartonization/suggest` | `handleCartonizationSuggest` | wms | signed-in: wms.default | every signed-in role | `SuggestCartonization` | `engines/wms_enterprise_test.go` |
| POST | `/api/v1/wms/transfer/pack` | `handlePackTransferOrder` | wms | signed-in: wms.default | every signed-in role | `PackTransferOrder` | `engines/transfer_store_scope_test.go` |

### `public/view-users.js`

Screens: Users (`#/view/users`; help: Security, Roles & Approvals, verified 2026-11-15; A day as an administrator, verified 2026-11-24).  
Owners: M29. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/admin/roles` | `handleListRoles` |  | admin: admin.roles | Super Admin, Admin | - | `internal/server/setup_operator_test.go` +1 |
| POST | `/api/v1/admin/roles` | `handleCreateRole` |  | admin: admin.roles | Super Admin, Admin | `RoleTemplateFor`, `ApplyRoleTemplateMigration` | `internal/server/setup_operator_test.go` +6 |
| POST | `/api/v1/admin/users/location` | `handleSetUserLocation` |  | admin: admin.users | Super Admin, Admin | `IsPlatformSupportUser`, `SetUserDepartment` +3 | `internal/server/platform_support_test.go` +9 |
| POST | `/api/v1/admin/users/reset-mfa` | `handleAdminResetUserMFA` |  | admin: admin.users | Super Admin, Admin | `IsPlatformSupportUser` | `internal/server/mfa_recovery_test.go` +1 |
| POST | `/api/v1/admin/users/reset-password` | `handleRequestPasswordReset` |  | admin: admin.users | Super Admin, Admin | `IsPlatformSupportUser`, `RequestAdminPasswordReset` | `internal/server/admin_password_reset_test.go` +1 |
| POST | `/api/v1/admin/users/status` | `handleSetUserStatus` |  | admin: admin.users | Super Admin, Admin | `IsPlatformSupportUser`, `MarkUserReactivated` +1 | `internal/server/platform_support_test.go` +6 |
| GET | `/api/v1/admin/users/stores` | `handleUserStores` |  | admin: admin.users | Super Admin, Admin | `ListStores`, `IsPlatformSupportUser` +3 | `internal/server/platform_support_test.go` +6 |
| POST | `/api/v1/admin/users/stores` | `handleUserStores` |  | admin: admin.users | Super Admin, Admin | `ListStores`, `IsPlatformSupportUser` +3 | `internal/server/platform_support_test.go` +6 |
| POST | `/api/v1/admin/users/supplier` | `handleSetUserSupplier` |  | admin: admin.users | Super Admin, Admin | `IsPlatformSupportUser` | `internal/server/platform_support_test.go` |
| GET | `/api/v1/admin/users` | `handleListUsers` |  | admin: admin.users | Super Admin, Admin | `NotSupportUserSQL` | `internal/server/bld020_boundary_matrix_test.go` +3 |
| POST | `/api/v1/admin/users` | `handleCreateUser` |  | admin: admin.users | Super Admin, Admin | `IsSuperAdmin`, `IsPlatformTenant` +8 | `internal/server/bld020_boundary_matrix_test.go` +16 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |

### `public/view-vendor-advance.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/procurement/combine-requisitions` | `handleCombineRequisitions` | procurement | signed-in: procurement.default | every signed-in role | `CombineRequisitionLines` | `internal/server/purchase_trust_access_test.go` +1 |
| POST | `/api/v1/procurement/vendor-advances/{id}/apply` | `handleApplyVendorAdvance` | procurement | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `ApplyVendorAdvance` | `engines/vendor_advance_stage148_50_test.go` +1 |
| POST | `/api/v1/procurement/vendor-advances/{id}/cancel` | `handleCancelVendorAdvance` | procurement | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `CancelVendorAdvance` | `engines/vendor_advance_stage148_50_test.go` +1 |
| POST | `/api/v1/procurement/vendor-advances/{id}/refund` | `handleRefundVendorAdvance` | procurement | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `RefundVendorAdvance` | `engines/vendor_advance_test.go` |
| POST | `/api/v1/procurement/vendor-advances` | `handleGiveVendorAdvance` | procurement | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `GiveVendorAdvance` | `engines/vendor_advance_stage148_50_test.go` +1 |
| POST | `/api/v1/procurement/vendor-rebates/calculate` | `handleCalculateVendorRebates` | procurement | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `CalculateVendorRebates` | `engines/vendor_rebate_test.go` |
| POST | `/api/v1/procurement/vendor-rebates/{id}/settle` | `handleSettleVendorRebateClaim` | procurement | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `SettleVendorRebateClaim` | `engines/vendor_rebate_test.go` |
| POST | `/api/v1/procurement/vendor-rebates/{id}/submit` | `handleSubmitVendorRebateClaim` | procurement | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `SubmitVendorRebateClaim` | `engines/vendor_rebate_test.go` |

### `public/view-vendor-link.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/procurement/purchase-order/{id}/vendor-link` | `handleVendorLinkState` | procurement | signed-in: procurement.default | every signed-in role | `VendorLinkPOData`, `LocationOutOfScope` +2 | `engines/scope_policy_test.go` +1 |
| POST | `/api/v1/procurement/purchase-order/{id}/vendor-link` | `handleVendorLinkCreate` | procurement | signed-in: procurement.default | every signed-in role | `VendorLinkPOData`, `LocationOutOfScope` +2 | `engines/scope_policy_test.go` +1 |
| POST | `/api/v1/procurement/vendor-link/file/{id}/review` | `handleVendorLinkFileReview` | procurement | signed-in: procurement.default | every signed-in role | `VendorLinkPOData`, `LocationOutOfScope` +2 | `engines/scope_policy_test.go` +1 |
| GET | `/api/v1/procurement/vendor-link/file/{id}` | `handleVendorLinkFile` | procurement | signed-in: procurement.default | every signed-in role | `VendorLinkPOData`, `LocationOutOfScope` +2 | `engines/scope_policy_test.go` +1 |
| POST | `/api/v1/procurement/vendor-link/proposal/{id}/apply` | `handleVendorLinkApply` | procurement | signed-in: procurement.default | every signed-in role | `VendorLinkPOData`, `LocationOutOfScope` +2 | `engines/scope_policy_test.go` +1 |
| POST | `/api/v1/procurement/vendor-link/proposal/{id}/reject` | `handleVendorLinkReject` | procurement | signed-in: procurement.default | every signed-in role | `VendorLinkPOData`, `LocationOutOfScope` +2 | `engines/scope_policy_test.go` +1 |

### `public/view-vendor-onboarding.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/approval/decide` | `handleDecideApproval` |  | signed-in: approval.default | every signed-in role | `DecideApproval`, `FinishApprovedDocument` +3 | `internal/server/admin_password_reset_test.go` +73 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/procurement/vendor-onboarding/request` | `handleVendorOnboardingRequest` | procurement | signed-in: procurement.default | every signed-in role | `RequestVendorOnboarding` | `engines/vendor_onboarding_test.go` |

### `public/view-warehouse.js`

Screens: Putaway (`#/view/putaway`; help: Inventory & Warehouse Operations, verified 2026-11-15; Warehouse (WMS) - what each screen is for, verified 2026-10-18; A day as a warehouse operator, verified 2026-11-24), WMS home (`#/view/warehouse-cockpit`; help: Inventory & Warehouse Operations, verified 2026-11-15; Warehouse (WMS) - what each screen is for, verified 2026-10-18), Appointment Calendar (`#/view/appointment-calendar`; help: Dock appointments, verified 2026-12-09; Warehouse (WMS) - what each screen is for, verified 2026-10-18), Yard Board (`#/view/yard-board`; help: Warehouse (WMS) - what each screen is for, verified 2026-10-18; Trailer check-in and yard movement, verified 2026-12-09), Place Hold (`#/view/place-hold`; help: Place and release an inventory hold, verified 2026-10-18; Warehouse (WMS) - what each screen is for, verified 2026-10-18), RF Receiving (`#/view/rf-receiving`; help: Inventory & Warehouse Operations, verified 2026-11-15; Warehouse (WMS) - what each screen is for, verified 2026-10-18), Sortation (`#/view/sortation`; help: Sort orders into put-wall slots, verified 2026-12-09; Warehouse (WMS) - what each screen is for, verified 2026-10-18), Loading Dock (`#/view/loading-dock`; help: Load cartons and record departure, verified 2026-12-09; Warehouse (WMS) - what each screen is for, verified 2026-10-18), Bin Conditions (`#/view/bin-conditions`; help: Warehouse (WMS) - what each screen is for, verified 2026-10-18; A day as a warehouse operator, verified 2026-11-24), Cycle Count (`#/view/cycle-count`; help: Inventory & Warehouse Operations, verified 2026-11-15; Warehouse (WMS) - what each screen is for, verified 2026-10-18; A day as a warehouse operator, verified 2026-11-24), License Plates (`#/view/lpn`; help: Warehouse (WMS) - what each screen is for, verified 2026-10-18; A day as a warehouse operator, verified 2026-11-24), Bin Replenishment (`#/view/bin-replenishment`; help: Warehouse (WMS) - what each screen is for, verified 2026-10-18; A day as a warehouse operator, verified 2026-11-24), Location Movement (`#/view/location-movement`; help: Warehouse (WMS) - what each screen is for, verified 2026-10-18), Wave Picking (`#/view/wave-picking`; help: Inventory & Warehouse Operations, verified 2026-11-15; Batch, Serial & Expiry Traceability, verified 2026-11-15; Warehouse (WMS) - what each screen is for, verified 2026-10-18; A day as a warehouse operator, verified 2026-11-24), Mobile Picking (`#/view/mobile-picking`; help: Warehouse (WMS) - what each screen is for, verified 2026-10-18; A day as a warehouse operator, verified 2026-11-24).  
Owners: M08–M11. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/availability` | `handleGetAvailability` |  | signed-in: availability.default | every signed-in role | `AvailableToSellMany`, `DesignNumbersOf` +3 | `internal/server/search_item_design_number_test.go` +10 |
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/fulfillment/task/transition` | `handleFulfillmentTaskTransition` | wms_integration | signed-in: wms.default | every signed-in role | `RejectFulfillmentTask`, `TransitionTaskStatus` +2 | `internal/server/wms_store_scope_test.go` +12 |
| GET | `/api/v1/stock-locations` | `handleStockLocations` |  | signed-in: inventory.default | every signed-in role | `ListStockLocations`, `ListStores` +4 | `engines/inventory_stock_location_split_test.go` +6 |
| POST | `/api/v1/stock-locations` | `handleStockLocations` |  | admin: admin.stock_locations | Super Admin, Admin | `ListStockLocations`, `ListStores` +4 | `engines/inventory_stock_location_split_test.go` +6 |
| GET | `/api/v1/wms/bin-contents` | `handleBinContents` | wms | signed-in: wms.default | every signed-in role | `GetBinContents` | `engines/wms_bin_move_test.go` |
| POST | `/api/v1/wms/bin-move` | `handleBinMove` | wms | signed-in: wms.default | every signed-in role | `MoveBinStock` | `engines/flow_block_test.go` +5 |
| POST | `/api/v1/wms/bin-replenishment/execute` | `handleBinReplenishmentExecute` | wms | signed-in: wms.default | every signed-in role | `ExecuteBinReplenishment` | `engines/warehouse_task_test.go` +1 |
| GET | `/api/v1/wms/bin-replenishment/suggestions` | `handleBinReplenishmentSuggestions` | wms | signed-in: wms.default | every signed-in role | `GetBinReplenishmentSuggestions` | `engines/wms_enterprise_test.go` |
| GET | `/api/v1/wms/cockpit` | `handleWarehouseCockpit` | wms | signed-in: wms.default | every signed-in role | `GetWarehouseCockpit` | **none** |
| POST | `/api/v1/wms/condition-transition` | `handleBinConditionTransition` | wms | signed-in: wms.default | every signed-in role | `TransitionBinStockConditionForOwner` | `engines/wms_owner_isolation_test.go` |
| POST | `/api/v1/wms/cross-dock/check` | `handleCrossDockCheck` | wms | signed-in: wms.default | every signed-in role | `CheckCrossDockOpportunity` | `engines/wms_enterprise_test.go` |
| POST | `/api/v1/wms/cross-dock/planned-putaway` | `handlePlannedCrossDockPutaway` | wms | signed-in: wms.default | every signed-in role | `LocationOutOfScope`, `LocationOutOfScopeMessage` +1 | `engines/scope_policy_test.go` |
| POST | `/api/v1/wms/cross-dock/putaway` | `handleCrossDockPutaway` | wms | signed-in: wms.default | every signed-in role | `LocationOutOfScope`, `LocationOutOfScopeMessage` +1 | `engines/scope_policy_test.go` +2 |
| GET | `/api/v1/wms/cycle-count/abc-plan` | `handleABCCycleCountPlan` | wms | signed-in: wms.default | every signed-in role | `GetABCCycleCountPlan`, `WithoutItemsLeftOutOfCycleCounts` | `engines/wms_cycle_count_skip_test.go` +1 |
| POST | `/api/v1/wms/cycle-count/post-adjustment` | `handleRetryCycleCountPost` | wms | signed-in: wms.default | every signed-in role | `PostCycleCountAdjustment` | `engines/adjustment_test.go` +7 |
| POST | `/api/v1/wms/cycle-count/reconcile` | `handleReconcileCycleCount` | wms | signed-in: wms.default | every signed-in role | `ReconcileCycleCountDetailed` | `internal/server/wms_store_scope_test.go` +2 |
| POST | `/api/v1/wms/cycle-count/recount/request` | `handleRequestRecount` | wms | signed-in: wms.default | every signed-in role | `RequestRecount` | `engines/stock_controls_556_test.go` +1 |
| POST | `/api/v1/wms/cycle-count/recount/submit` | `handleSubmitRecountValue` | wms | signed-in: wms.default | every signed-in role | `SubmitRecountValue` | `engines/cycle_count_recount_test.go` +1 |
| GET | `/api/v1/wms/cycle-count/session` | `handleCycleCountSessionLines` | wms | signed-in: wms.default | every signed-in role | `CycleCountSessionLines` | `engines/stock_controls_556_test.go` |
| POST | `/api/v1/wms/cycle-count/variance-reason` | `handleSetCycleCountVarianceReason` | wms | signed-in: wms.default | every signed-in role | `SetCycleCountVarianceReason` | `engines/cycle_count_recount_test.go` +1 |
| POST | `/api/v1/wms/hold/place` | `handlePlaceHold` | wms | signed-in: wms.default | every signed-in role | `LocationOutOfScope`, `LocationOutOfScopeMessage` +1 | `engines/scope_policy_test.go` +1 |
| GET | `/api/v1/wms/inbound-work` | `handleInboundWork` | wms | signed-in: wms.default | every signed-in role | `InboundWork` | `engines/guide_enhancement_till_close_test.go` +1 |
| GET | `/api/v1/wms/loading/bol` | `handleBillOfLading` | wms | signed-in: wms.default | every signed-in role | `GetLoadingTask`, `BillOfLading` | **none** |
| POST | `/api/v1/wms/loading/complete` | `handleLoadingComplete` | wms | signed-in: wms.default | every signed-in role | `CompleteLoadingTask` | `engines/wms_loading_complete_once_test.go` |
| POST | `/api/v1/wms/loading/create` | `handleLoadingTaskCreate` | wms | signed-in: wms.default | every signed-in role | `CreateLoadingTask` | `engines/gst_inclusive_grn_test.go` |
| POST | `/api/v1/wms/loading/depart` | `handleLoadingDepart` | wms | signed-in: wms.default | every signed-in role | `RecordPalletExchange`, `DepartLoadingTask` | `engines/gst_inclusive_grn_test.go` |
| POST | `/api/v1/wms/loading/scan` | `handleLoadingScan` | wms | signed-in: wms.default | every signed-in role | `ScanCartonToTrailer` | `internal/server/wms_store_scope_test.go` |
| POST | `/api/v1/wms/lpn/assign` | `handleLPNAssign` | wms | signed-in: wms.default | every signed-in role | `AssignToLPN` | `engines/wms_enterprise_test.go` |
| GET | `/api/v1/wms/lpn/contents` | `handleLPNContents` | wms | signed-in: wms.default | every signed-in role | `GetLPNContents` | `engines/wms_enterprise_test.go` |
| GET | `/api/v1/wms/outbound-work` | `handleOutboundWork` | wms | signed-in: wms.default | every signed-in role | `OutboundWork` | `engines/wms_outbound_work_test.go` |
| GET | `/api/v1/wms/pick-list` | `handlePickList` | wms | signed-in: wms.default | every signed-in role | `GenerateBinPickList` | `engines/uom_test.go` +2 |
| GET | `/api/v1/wms/putaway/suggest-bin` | `handleSuggestPutawayBin` | wms | signed-in: wms.default | every signed-in role | `SuggestPutawayPlan` | `engines/putaway_split_test.go` |
| POST | `/api/v1/wms/putaway` | `handlePutaway` | wms | signed-in: wms.default | every signed-in role | `ReceiptOwner`, `PutawayFillWarning` +1 | `engines/inventory_wms_step6_test.go` +2 |
| POST | `/api/v1/wms/sortation/assign-wave` | `handleSortSlotAssignWave` | wms | signed-in: wms.default | every signed-in role | `AssignWaveToSortSlots` | `engines/gst_inclusive_grn_test.go` |
| POST | `/api/v1/wms/sortation/assign` | `handleSortSlotAssign` | wms | signed-in: wms.default | every signed-in role | `AssignSortSlot` | `engines/wms_wave_lifecycle_transitions_test.go` |
| POST | `/api/v1/wms/sortation/clear` | `handleSortSlotClear` | wms | signed-in: wms.default | every signed-in role | `ClearSortSlot` | `engines/wms_wave_lifecycle_transitions_test.go` |
| POST | `/api/v1/wms/sortation/confirm` | `handleSortSlotConfirm` | wms | signed-in: wms.default | every signed-in role | `ConfirmSortSlot` | `internal/server/wms_store_scope_test.go` +1 |
| POST | `/api/v1/wms/sortation/provision-slots` | `handleSortSlotProvision` | wms | signed-in: wms.default | every signed-in role | `ProvisionSortSlots` | `engines/gst_inclusive_grn_test.go` +1 |
| GET | `/api/v1/wms/sortation/slots` | `handleSortSlotList` | wms | signed-in: wms.default | every signed-in role | `ListSortSlots` | **none** |
| POST | `/api/v1/wms/wave/from-selection` | `handleWaveFromSelection` | wms | signed-in: wms.default | every signed-in role | `LocationOutOfScope`, `LocationOutOfScopeMessage` +1 | `engines/scope_policy_test.go` +1 |
| POST | `/api/v1/wms/wave/pick-confirm` | `handleWavePickConfirm` | wms | signed-in: wms.default | every signed-in role | `ConfirmWavePickLine` | `engines/gst_inclusive_grn_test.go` +2 |
| GET | `/api/v1/wms/wave/pick-list` | `handleWavePickList` | wms | signed-in: wms.default | every signed-in role | `GenerateWavePickList`, `WavePickConfirmations` | `engines/gst_inclusive_grn_test.go` +4 |
| POST | `/api/v1/wms/wave/template/run` | `handleWaveTemplateRun` | wms | signed-in: wms.default | every signed-in role | `RunWaveTemplateAutoCreate` | **none** |
| POST | `/api/v1/wms/wave/transition` | `handleWaveTransition` | wms | signed-in: wms.default | every signed-in role | `TransitionWaveStatus` | `engines/transfer_waves_test.go` +2 |
| POST | `/api/v1/wms/yard/check-in` | `handleYardCheckIn` | wms | signed-in: wms.default | every signed-in role | `CheckInTrailer` | `engines/wms_inbound_work_test.go` |
| POST | `/api/v1/wms/yard/{id}/door` | `handleYardAssignDoor` | wms | signed-in: wms.default | every signed-in role | `AssignYardDoor` | `engines/wms_inbound_work_test.go` |

### `public/view-wholesale.js`

Owners: not in the plan's table. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/finance/summary-invoices/preview` | `handlePreviewSummaryInvoices` | wholesale | signed-in: finance.default | every signed-in role | `PreviewSummaryInvoices` | `engines/found_stage148_51_56_test.go` +2 |
| POST | `/api/v1/finance/summary-invoices` | `handleCreateSummaryInvoices` | wholesale | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `CreateSummaryInvoices` | `engines/found_stage148_51_56_test.go` +2 |
| POST | `/api/v1/procurement/dropship-confirm` | `handleConfirmDropShip` | wholesale | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `ConfirmDropShip` | `engines/dropship_stage148_32_fix_test.go` +1 |
| GET | `/api/v1/procurement/dropship-lines` | `handleOpenDropShipLines` | wholesale | signed-in: wholesale.default | every signed-in role | `OpenDropShipLines` | `engines/dropship_stage148_32_fix_test.go` +1 |

### `public/view-wms-labour.js`

Owners: M08–M11. Live inspection: not recorded.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| POST | `/api/v1/wms/billing/invoices` | `handleCapturedChargeInvoice` | wms | signed-in: wms.default | every signed-in role | `GenerateInvoiceFromCapturedCharges` | `engines/wms_labour_billing_depth_test.go` |
| GET | `/api/v1/wms/billing/review` | `handleBillingReview` | wms | signed-in: wms.default | every signed-in role | `BillingReview` | `engines/wms_outbound_work_test.go` |
| POST | `/api/v1/wms/billing/storage/capture` | `handleCaptureStorageCharges` | wms | signed-in: wms.default | every signed-in role | `CaptureStorageCharges` | `engines/wms_labour_billing_depth_test.go` |
| GET | `/api/v1/wms/labor/plan` | `handleLaborPlan` | wms | signed-in: wms.default | every signed-in role | `GetLaborPlan` | `engines/wms_labour_billing_depth_test.go` |
| GET | `/api/v1/wms/labor/standard-preview` | `handleLaborStandardPreview` | wms | signed-in: wms.default | every signed-in role | `ExplainLaborStandard` | `engines/wms_outbound_work_test.go` |

No screen and no API call: `api-claim.js`, `api-docs-viewer.js`, `api-docs.js`, `api-key-once.js`, `charts.js`, `db.js`, `image-viewer.js`, `photo-lighten.js`, `print-align.js`, `print-pdf.js`, `row-actions.js`, `shell-nav.js`, `shell-steady.js`, `store/sw.js`, `templates-page.js`, `theme-boot.js`, `view-api-access-grid.js`, `view-crm-messaging.js`, `view-crm-sales.js`, `view-crm-service.js`, `view-document-links.js`, `view-help-steps.js`.

## Screens missing an owner or a help article

23 of 91 screens. An owner comes from the plan's page ownership table, an article from a Knowledge Center article's `screens:` list.

| Screen | View | File | Owner | Help article |
|---|---|---|---|---|
| Add-ons | `addons` | `public/view-addons.js` | missing | yes |
| Bank Files | `bank-files` | `public/view-bank-files.js` | missing | yes |
| Bin Generator | `bin-tools` | `public/view-bin-tools.js` | missing | yes |
| Data Healer | `datahealer` | `public/view-data-healer.js` | missing | yes |
| Data quality | `dataquality` | `public/view-data-quality.js` | missing | yes |
| Gate entries | `gate-entry` | `public/view-gate-entry.js` | missing | yes |
| Planning | `inventory-planning` | `public/view-inventory-planning.js` | missing | yes |
| Migration history | `migration-history` | `public/view-migration-history.js` | missing | yes |
| Migration | `migration` | `public/view-migration.js` | missing | yes |
| Offline Sales | `offline-sales` | `public/view-offline-sales.js` | missing | yes |
| Profile | `profile` | `public/view-profile.js` | missing | yes |
| Contracts | `purchase-contracts` | `public/view-purchase-contracts.js` | missing | yes |
| Purchase to Store | `purchase-jobs` | `public/view-purchase-jobs.js` | missing | yes |
| Sales History | `sales-history` | `public/view-sales-history.js` | missing | yes |
| Privacy approvals | `privacy-approvals` | `public/view-security-notify.js` | missing | yes |
| Service entries | `service-entry` | `public/view-service-entry.js` | missing | yes |
| Stock Requests | `stock-requests` | `public/view-stock-requests.js` | missing | yes |
| Stores | `stores` | `public/view-stores.js` | missing | yes |
| Subscription | `subscription` | `public/view-subscription.js` | missing | yes |
| Supplier portal | `supplier-portal` | `public/view-supplier-portal.js` | missing | yes |
| Tally Opening | `tally-opening` | `public/view-tally-opening.js` | missing | yes |
| TDS | `tds` | `public/view-tds-returns.js` | missing | yes |
| TDS Certificates | `tds-certificates` | `public/view-tds-returns.js` | missing | yes |

## Generic Setup pages

Each record type is one generic list and form (`#/view/doctype-table`, `view-documents.js` and the shell's document form), owned per the plan by the shared contract across M01-M30. Who may read or change a record type is the role's per-doctype grant (Settings → Roles), on top of the routes below. Record types from the data registry snapshot captured 2026-09-09; types added since appear at the next capture.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| ANY | `/api/v1/doc/{doctype}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +228 |
| GET | `/api/v1/doc/{doctype}/meta` | `handleGetDocTypeMeta` |  | signed-in: doc.default | every signed-in role | `GetDocTypeMeta`, `FilterFieldMetaForRole` +3 | `internal/server/action_only_status_test.go` +51 |
| ANY | `/api/v1/doc/{doctype}/{id}` | `handleGenericDoc` |  | signed-in: doc.default | every signed-in role | `SupplierCodeForUser`, `ModuleForDoctype` +110 | `internal/server/action_only_status_test.go` +226 |
| POST | `/api/v1/doc/{doctype}/{id}/reactivate` | `handleReactivateMasterDocument` |  | signed-in: doc.default | every signed-in role | `ValidateMasterDataRules` | `internal/server/soft_delete_test.go` +13 |

| Module | Record types |
|---|---|
| CRM | Campaign, LoyaltyRedemptionRequest, Voucher |
| Core | CostCenter, Department, HelpArticleFeedback, LegalEntity, Location |
| Finance | Asset, BackdatedPostingRequest, BankAccount, BankStatementLine, Budget, CreditNote, Currency, DebitNote, DeferredRevenueSchedule, ExchangeRate, ExpenseClaim, GLPost, IntercompanyTransaction, JournalVoucher, LandedCostVoucher, MarketplaceSettlement, MarketplaceSettlementLine, PaymentProposal, PrepaidExpenseSchedule, Project, TDSSection |
| HR | Appraisal, AppraisalCycle, Attendance, Employee, EmployeeLoan, Grievance, Leave, OnboardingChecklist, Payslip, SalaryStructure, Shift, ShiftAssignment, TrainingProgram, TrainingRecord |
| Inbound | ASN |
| Integrations | WebhookSubscription |
| Inventory | AllocationStrategy, Appointment, Bin, BinReplenishmentRule, CapturedCharge, CartonType, ChargeCode, ChargeContract, ChargeGroup, CrossDockPlan, CycleClass, CycleCountLine, DockDoor, FloorAssistRequest, FulfillmentTask, Hold, HoldCode, HoldReleaseRequest, Item, LPN, LaborAllowance, LaborElement, LaborOperation, LaborStandard, LoadingTask, LogisticsBooking, PackStation, PackTemplate, PackingValidationTemplate, PhysicalInventory, PreShipValidationRule, Printer, PutawayStrategy, RateGroup, ReceiptValidationRule, ReorderPointConfig, RoboticsIntegrationCredential, SortSlot, SortStation, StockLedgerEntry, StorageBalanceSnapshot, StorageBillingRate, TaskCompletionLog, TaskDispatchStrategy, Trailer, TransferOrder, TravelSection, UserWorkSchedule, WarehouseTask, Wave, WaveTemplate, WeeklySchedule, YardCheckIn, Zone |
| Manufacturing | BOM, ProductionOrder, QualityInspection, Routing, SubcontractOrder, WorkCenter |
| Master Data | Batch, Brand, Color, LottableConstraint, Model, SerialNumber, Size, Style, UOM, UOMConversion |
| OMS | AllocationRule, BundleAssembly, ChannelSKUException, ChannelSyncRun, CourierServiceArea, CourierTrackingEvent, GatePass, Manifest, NDRCase, NotificationChannelConfig, NotificationLog, NotificationTemplate, OMSSavedView, ProductBundle, ReasonCode, RefundRequest, ReturnRequest, SalesOrder, SalesOrderLine, ShippingPackage, StatusTransitionRule |
| PIM | Channel, ChannelCategoryMap, ChannelFieldMap, ChannelValidationRule, CompetitorPrice, ContentAssistLog, ImportJob, PIMCatalog, PIMExportSchedule, PIMExportTemplate, PIMImportSchedule, PIMImportTemplate, PIMProductGroup, PIMProductProfile, PIMTask, PIMTaskTemplate, PIMTransformRule, PIMWorkflowDefinition, PIMWorkflowRun, ProductAttributeDef, ProductAttributeGroup, ProductAttributeValue, ProductContent, ProductFamily, ProductFamilyAttribute, ProductMedia, SupplierSubmission |
| POS | Offer, POSInvoice |
| Procurement | GRN, PurchaseOrder, PurchaseRequisition, PurchaseRequisitionDescription, RFQ, Vendor, VendorInvoice, VendorQuote |
| Quality | CertificateOfAnalysis, InspectionPlan, MaintenanceOrder, MaintenanceSchedule, NonConformanceReport |
| Reports | DashboardDigest, DashboardLayout, ReportColumnProfile, ReportExportJob, ReportFilterPreset, ReportRunLog, ScheduledReport |
| Sales | Customer, POSCart, POSCostingGap, POSOfflineQueueGap, POSOfflineSyncVariance, POSPriceOverride, POSProfile, POSSession, PriceListVersion, RecurringSalesContract, SalesInvoice, SalesReturn |
| Service | ServiceContract, ServiceTicket |

## Configuration settings

Settings → Configuration renders the settings registry by module, through the routes below.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| GET | `/api/v1/admin/settings` | `handleGetSettings` |  | admin: admin.settings | Super Admin, Admin, Setup Operator | `RoleHasCapability`, `ListSettingsWithValues` +1 | `internal/server/security_read_only_test.go` +5 |
| PUT | `/api/v1/admin/settings` | `handleUpdateSettings` |  | admin: admin.settings | Super Admin, Admin, Setup Operator | `RoleHasCapability`, `SettingIsAdminOnly` +2 | `internal/server/security_read_only_test.go` +155 |
| POST | `/api/v1/shopify/{channel}/settings` | `handleShopifySettings` |  | signed-in: oms.default | every signed-in role | `SaveShopifySettings` | `engines/channel_listings_test.go` +5 |

| Module | Settings |
|---|---|
| App branding | 1 |
| Assets | 1 |
| CRM | 38 |
| Expenses | 3 |
| Finance | 24 |
| GST & Compliance | 1 |
| HR | 4 |
| HR & Payroll | 3 |
| Imports | 1 |
| Inventory | 48 |
| Localization | 2 |
| Loyalty | 14 |
| Manufacturing | 6 |
| Navigation | 2 |
| Notifications | 1 |
| OMS | 23 |
| Orders | 12 |
| PIM | 8 |
| PIM / PIMS | 2 |
| Platform | 34 |
| Platform billing | 1 |
| Point of Sale | 19 |
| Printing | 6 |
| Procurement | 23 |
| Procurement & GRN | 16 |
| Quality | 4 |
| Reports | 12 |
| Sales | 3 |
| Sales & Returns | 5 |
| Security | 30 |
| Service | 4 |
| Stock Transfer | 1 |
| Store app | 1 |
| Warehouse | 17 |

## Routes no front-end file calls

Integration, device, webhook or customer-link routes, calls built in a way the scan cannot read, or routes nothing uses. Inspect before relying on either.

| Method | Route | Handler | Gate | Capability | Roles | Command | Tests |
|---|---|---|---|---|---|---|---|
| POST | `/api/v1/addons/check` | `handleCheckAddon` |  | admin: admin.api-credentials | Super Admin, Admin | `CheckAddon` | `engines/addons_test.go` |
| GET | `/api/v1/addons/{id}` | `handleGetAddon` |  | admin: admin.api-credentials | Super Admin, Admin | `GetAddon` | `engines/addons_test.go` |
| GET | `/api/v1/addons/{id}/export` | `handleExportAddon` |  | admin: admin.api-credentials | Super Admin, Admin | `ExportAddon` | `engines/addons_test.go` |
| POST | `/api/v1/addons/{id}/handover` | `handleHandOverAddon` |  | admin: admin.api-credentials | Super Admin, Admin | `HandOverAddon` | `engines/addons_test.go` |
| POST | `/api/v1/addons/{id}/pause` | `handleAddonState` |  | admin: admin.api-credentials | Super Admin, Admin | `PauseAddon`, `ResumeAddon` +2 | `engines/addons_test.go` |
| POST | `/api/v1/addons/{id}/resume` | `handleAddonState` |  | admin: admin.api-credentials | Super Admin, Admin | `PauseAddon`, `ResumeAddon` +2 | `engines/addons_test.go` |
| POST | `/api/v1/addons/{id}/revoke` | `handleAddonState` |  | admin: admin.api-credentials | Super Admin, Admin | `PauseAddon`, `ResumeAddon` +2 | `engines/addons_test.go` |
| POST | `/api/v1/addons/{id}/rollback` | `handleRollbackAddon` |  | admin: admin.api-credentials | Super Admin, Admin | `RequestAddonRollback` | `engines/addons_test.go` |
| POST | `/api/v1/addons/{id}/secret` | `handleRenewAddonSecret` |  | admin: admin.api-credentials | Super Admin, Admin | `RenewAddonWebhookSecret` | `engines/addons_test.go` |
| GET | `/api/v1/admin/access-preview` | `handleAccessPreview` |  | admin: admin.access-preview | Super Admin, Admin | `ExplainAccess`, `IsSuperAdmin` | `engines/admin_role_test.go` +2 |
| POST | `/api/v1/admin/api-credentials` | `handleIssueAPICredential` |  | admin: admin.api-credentials | Super Admin, Admin | `NormalizeAPICredentialPurpose`, `CheckAPICredentialPurposeFree` +4 | `internal/server/ai_access_stage148_37_test.go` +6 |
| GET | `/api/v1/admin/api-credentials` | `handleListAPICredentials` |  | admin: admin.api-credentials | Super Admin, Admin | `ListAPICredentials`, `PublicAPIScopes` | `internal/server/ai_access_stage148_37_test.go` +5 |
| PUT | `/api/v1/admin/api-credentials/{id}/limits` | `handleSetAPICredentialLimits` |  | admin: admin.api-credentials | Super Admin, Admin | `SetPublicAPICredentialLimits`, `ResolvePublicAPICredentialLimits` | **none** |
| POST | `/api/v1/admin/api-credentials/{id}/rotate` | `handleRotateAPICredential` |  | admin: admin.api-credentials | Super Admin, Admin | `RotateAPICredential`, `OAuthClientFromIssued` | `engines/api_credential_policy_test.go` +2 |
| GET | `/api/v1/admin/api-credentials/{id}/traffic` | `handleListAPICredentialTraffic` |  | admin: admin.api-credentials | Super Admin, Admin | `ListPublicAPITraffic`, `ResolvePublicAPICredentialLimits` | `engines/public_api_runtime_test.go` |
| GET | `/api/v1/admin/api-traffic` | `handleListAPICredentialTraffic` |  | admin: admin.api-traffic | Super Admin, Admin | `ListPublicAPITraffic`, `ResolvePublicAPICredentialLimits` | `engines/public_api_runtime_test.go` |
| POST | `/api/v1/admin/audit-logs/archive` | `handleRunAuditArchive` |  | admin: admin.audit-logs | Super Admin, Admin | `RunAuditArchive` | `engines/audit_archive_test.go` +1 |
| GET | `/api/v1/admin/audit-logs/archives` | `handleListAuditArchives` |  | admin: admin.audit-logs | Super Admin, Admin | `ListAuditArchives` | **none** |
| GET | `/api/v1/admin/audit-logs/archives/{id}` | `handleReadAuditArchive` |  | admin: admin.audit-logs | Super Admin, Admin | `ReadAuditArchive` | `engines/audit_archive_test.go` |
| GET | `/api/v1/admin/audit-logs/archives/{id}/export` | `handleExportAuditArchive` |  | admin: admin.audit-logs | Super Admin, Admin | `ReadAuditArchive` | `internal/server/security_ops_test.go` +1 |
| POST | `/api/v1/admin/audit-logs/archives/{id}/restore` | `handleRestoreAuditArchive` |  | admin: admin.audit-logs | Super Admin, Admin | `RestoreAuditArchive` | `engines/audit_archive_test.go` |
| POST | `/api/v1/admin/audit-logs/checkpoint` | `handleWriteAuditCheckpoint` |  | admin: admin.audit-logs | Super Admin, Admin | `WriteAuditCheckpoint` | `engines/audit_archive_test.go` +3 |
| GET | `/api/v1/admin/audit-logs/evidence` | `handleVerifyAuditEvidence` |  | admin: admin.audit-logs | Super Admin, Admin | `VerifyAuditEvidence`, `RecordAuditVerification` +1 | `engines/audit_archive_test.go` +4 |
| GET | `/api/v1/admin/audit-logs/verify` | `handleVerifyAuditLogChain` |  | admin: admin.audit-logs | Super Admin, Admin | `VerifyAuditLogChain` | **none** |
| POST | `/api/v1/admin/master-merges/{id}/undo` | `handleMasterMergeUndo` |  | admin: admin.master-merges | Super Admin, Admin | `UnmergeMasters` | `engines/master_merge_test.go` |
| GET | `/api/v1/admin/migration/history/{id}` | `handleHistoryRun` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | `GetHistoryRun` | `internal/server/handlers_import_migration_history_test.go` |
| POST | `/api/v1/admin/migration/history/{id}/check` | `handleHistoryRunCheck` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | `GetHistoryRun`, `CheckHistoryRun` | `engines/import_migration_history_test.go` |
| POST | `/api/v1/admin/migration/history/{id}/closing` | `handleHistoryRunClosing` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | `GetHistoryRun`, `RoleHasCapability` +1 | `engines/import_migration_history_test.go` +2 |
| POST | `/api/v1/admin/migration/history/{id}/discard` | `handleHistoryRunDiscard` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | `GetHistoryRun`, `DiscardHistoryRun` | `engines/import_migration_history_test.go` |
| GET | `/api/v1/admin/migration/history/{id}/documents` | `handleHistoryRunDocuments` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | `GetHistoryRun`, `SearchHistoryVouchers` | `engines/import_migration_history_test.go` |
| POST | `/api/v1/admin/migration/history/{id}/finish` | `handleHistoryRunFinish` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | `GetHistoryRun`, `RoleHasCapability` +1 | `internal/server/handlers_import_migration_history_test.go` +3 |
| POST | `/api/v1/admin/migration/history/{id}/post` | `handleHistoryRunPost` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | `GetHistoryRun`, `RoleHasCapability` +1 | `internal/server/handlers_import_migration_history_test.go` +3 |
| POST | `/api/v1/admin/migration/history/{id}/stock-values` | `handleHistoryRunStockValues` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | `GetHistoryRun`, `RoleHasCapability` +1 | `engines/import_migration_history_test.go` +2 |
| GET | `/api/v1/admin/migration/runs/{id}` | `handleMigrationRun` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | `GetMigrationRun` | `internal/server/handlers_import_migration_test.go` |
| POST | `/api/v1/admin/migration/runs/{id}/confirm` | `handleMigrationRunConfirm` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | - | `internal/server/handlers_import_migration_test.go` |
| POST | `/api/v1/admin/migration/runs/{id}/continue` | `handleMigrationRunContinue` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | - | **none** |
| POST | `/api/v1/admin/migration/runs/{id}/detect` | `handleMigrationRunDetect` |  | admin: admin.setup-workbook | Super Admin, Admin, Setup Operator | `GetMigrationRun`, `DetectMigrationRun` | `engines/import_migration_test.go` |
| GET | `/api/v1/admin/modules` | `handleListModules` |  | admin: admin.modules | Super Admin | `IsSuperAdmin`, `ListModules` | `engines/admin_role_test.go` +4 |
| POST | `/api/v1/admin/patch/approve` | `handleApprovePatchProposal` |  | admin: admin.patch | Super Admin | `IsSuperAdmin`, `DecidePatchProposal` | `engines/admin_role_test.go` +1 |
| GET | `/api/v1/admin/patch/proposals` | `handleListPatchProposals` |  | admin: admin.patch | Super Admin | `IsSuperAdmin`, `ListPatchProposals` | `engines/admin_role_test.go` +1 |
| POST | `/api/v1/admin/patch/reject` | `handleRejectPatchProposal` |  | admin: admin.patch | Super Admin | `IsSuperAdmin`, `DecidePatchProposal` | `engines/admin_role_test.go` +1 |
| POST | `/api/v1/admin/privacy/legal-hold` | `handleSetSubjectLegalHold` |  | admin: admin.privacy | Super Admin, Admin | `SetSubjectLegalHold` | `engines/privacy_rights_test.go` |
| GET | `/api/v1/admin/public-api/openapi.json` | `handlePublicAPIOpenAPISpec` |  | admin: admin.public-api | Super Admin, Admin | - | **none** |
| GET | `/api/v1/admin/role-templates` | `handleListRoleTemplates` |  | admin: admin.role-templates | Super Admin, Admin | `RoleTemplates` | `internal/server/authorization_contract_test.go` +3 |
| POST | `/api/v1/admin/role-templates/apply` | `handleApplyRoleTemplates` |  | admin: admin.role-templates | Super Admin, Admin | `ApplyRoleTemplateMigration` | `engines/privilege_baseline_test.go` +1 |
| GET | `/api/v1/admin/role-templates/migrations` | `handleListRoleTemplateMigrations` |  | admin: admin.role-templates | Super Admin, Admin | `ListRoleTemplateMigrations` | `engines/role_templates_test.go` |
| GET | `/api/v1/admin/role-templates/plan` | `handleRoleTemplatePlan` |  | admin: admin.role-templates | Super Admin, Admin | `PlanRoleTemplateMigration` | `engines/privilege_baseline_test.go` +1 |
| POST | `/api/v1/admin/role-templates/revert` | `handleRevertRoleTemplates` |  | admin: admin.role-templates | Super Admin, Admin | `RevertRoleTemplateMigration` | `engines/privilege_baseline_test.go` +1 |
| GET | `/api/v1/admin/saas/costs` | `handleSaaSCosts` |  | admin: admin.tenant | Super Admin | `SaaSUsagePeriod`, `SaaSTenantCosts` | `engines/pim_ai_photo_attempts_test.go` +1 |
| GET | `/api/v1/admin/saas/plan` | `handleSaaSPlans` |  | admin: admin.tenant | Super Admin | `UpsertSaaSPlan`, `GetSaaSPlan` | `engines/saas_subscription_test.go` |
| POST | `/api/v1/admin/saas/plan` | `handleSaaSPlans` |  | admin: admin.tenant | Super Admin | `UpsertSaaSPlan`, `GetSaaSPlan` | `engines/saas_subscription_test.go` |
| POST | `/api/v1/admin/saas/reconcile` | `handleSaaSReconcile` |  | admin: admin.tenant | Super Admin | `ReconcileSaaSSubscriptions` | `engines/saas_subscription_test.go` |
| POST | `/api/v1/admin/saas/subscribe` | `handleSaaSSubscribe` |  | admin: admin.tenant | Super Admin | `StartSaaSSubscription` | `engines/saas_subscription_test.go` |
| POST | `/api/v1/admin/sandbox-tenants` | `handleProvisionSandboxTenant` |  | admin: admin.sandbox-tenants | Super Admin | `ProvisionSandboxTenant` | `engines/engines_test.go` +6 |
| GET | `/api/v1/admin/sandbox-tenants` | `handleListSandboxTenants` |  | admin: admin.sandbox-tenants | Super Admin | `ListSandboxTenants` | `internal/server/platform_lockdown_test.go` +1 |
| DELETE | `/api/v1/admin/sandbox-tenants/{id}` | `handleDeleteSandboxTenant` |  | admin: admin.sandbox-tenants | Super Admin | `DeleteSandboxTenant` | `engines/engines_test.go` +2 |
| POST | `/api/v1/admin/sandbox-tenants/{id}/reset` | `handleResetSandboxTenant` |  | admin: admin.sandbox-tenants | Super Admin | `ResetSandboxTenant` | `engines/import_file_retention_test.go` +1 |
| POST | `/api/v1/admin/scale-test` | `handleScaleTest` |  | admin: admin.scale-test | Super Admin | `SeedScaleTestData`, `RunScaleSimulation` | `internal/server/gst_controls_scale_test.go` +3 |
| GET | `/api/v1/admin/sod-conflicts` | `handleSoDCatalog` |  | admin: admin.sod-conflicts | Super Admin, Admin | `RolesWithStoredGrants`, `ExplainAccess` +1 | `engines/gst_inclusive_grn_test.go` +1 |
| POST | `/api/v1/admin/tenant/host-slug` | `handleSetTenantHostSlug` |  | admin: admin.tenant | Super Admin | - | `internal/server/platform_lockdown_test.go` |
| GET | `/api/v1/admin/tenant/version` | `handleGetTenantVersion` |  | admin: admin.tenant | Super Admin | `IsSuperAdmin` | `engines/admin_role_test.go` +1 |
| POST | `/api/v1/attachments/file/{attachmentID}/remove` | `handleRemoveAttachment` |  | signed-in: attachments.default | every signed-in role | `GetAttachment`, `LoadAttachmentParents` +1 | `engines/attachments_type_rules_test.go` |
| GET | `/api/v1/clevertap/logs` | `handleListCleverTapLogs` |  | signed-in: clevertap.default | every signed-in role | `ListCleverTapEventLogs` | **none** |
| ANY | `/api/v1/crm/appointments/{id}/{action}` | `handleCRMAppointments` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMAppointments`, `BookCRMAppointment` +1 | `engines/crm_test.go` |
| ANY | `/api/v1/crm/campaign-runs/{id}/{action}` | `handleCRMCampaignRun` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `GetCRMCampaignResults`, `SetCRMCampaignRunState` | `engines/crm_test.go` |
| ANY | `/api/v1/crm/campaigns/{id}` | `handleCRMCampaigns` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMCampaigns`, `PreviewCRMCampaign` +4 | `engines/crm_test.go` |
| ANY | `/api/v1/crm/campaigns/{id}/{part}` | `handleCRMCampaigns` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMCampaigns`, `PreviewCRMCampaign` +4 | `engines/crm_test.go` |
| ANY | `/api/v1/crm/conversations/{id}` | `handleCRMConversations` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMConversations`, `RoleSeesContacts` +3 | `engines/crm_test.go` |
| ANY | `/api/v1/crm/conversations/{id}/{part}` | `handleCRMConversations` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMConversations`, `RoleSeesContacts` +3 | `engines/crm_test.go` |
| ANY | `/api/v1/crm/holds/{id}/{action}` | `handleCRMHolds` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMHolds`, `RequestCRMHold` +2 | **none** |
| ANY | `/api/v1/crm/hooks/email` | `handleCRMHook` | crm_loyalty | public: crm_loyalty.default | anyone | `HandleCRMProviderCallback` | **none** |
| ANY | `/api/v1/crm/hooks/sms` | `handleCRMHook` | crm_loyalty | public: crm_loyalty.default | anyone | `HandleCRMProviderCallback` | **none** |
| ANY | `/api/v1/crm/hooks/webhook` | `handleCRMHook` | crm_loyalty | public: crm_loyalty.default | anyone | `HandleCRMProviderCallback` | **none** |
| ANY | `/api/v1/crm/hooks/whatsapp` | `handleCRMHookWhatsApp` | crm_loyalty | public: crm_loyalty.default | anyone | `VerifyCRMWhatsAppSubscription`, `HandleCRMWhatsAppWebhook` | `engines/crm_test.go` |
| ANY | `/api/v1/crm/journeys/{id}` | `handleCRMJourneys` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMJourneys`, `InstallCRMReadyJourneys` +7 | `engines/crm_meta_lead_journey_test.go` +2 |
| ANY | `/api/v1/crm/journeys/{id}/{part}` | `handleCRMJourneys` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMJourneys`, `InstallCRMReadyJourneys` +7 | `engines/crm_meta_lead_journey_test.go` +2 |
| ANY | `/api/v1/crm/leads/{id}` | `handleCRMLeads` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMLeads`, `SetCRMLeadStatus` +3 | `engines/b2b_pricing_test.go` +6 |
| ANY | `/api/v1/crm/leads/{id}/{part}` | `handleCRMLeads` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMLeads`, `SetCRMLeadStatus` +3 | `engines/b2b_pricing_test.go` +6 |
| POST | `/api/v1/crm/loyalty-redemption/initiate` | `handleInitiateSecureLoyaltyRedemption` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `InitiateSecureLoyaltyRedemption` | `engines/loyalty_redemption_security_test.go` |
| POST | `/api/v1/crm/loyalty-redemption/verify` | `handleVerifySecureLoyaltyRedemption` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `VerifyAndRedeemLoyaltyOTP` | `engines/loyalty_redemption_security_test.go` |
| ANY | `/api/v1/crm/messages/{id}/{part}` | `handleCRMMessages` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMSends`, `RoleSeesContacts` +2 | `engines/crm_test.go` |
| ANY | `/api/v1/crm/meta-ads/accounts` | `handleMetaAdAccounts` | crm_loyalty | admin: crm_loyalty.default | Super Admin, Admin | `ListMetaAdAccounts`, `SaveMetaAdAccount` | `engines/crm_meta_ads_test.go` +1 |
| ANY | `/api/v1/crm/meta-ads/accounts/{id}` | `handleMetaAdAccounts` | crm_loyalty | admin: crm_loyalty.default | Super Admin, Admin | `ListMetaAdAccounts`, `SaveMetaAdAccount` | `engines/crm_meta_ads_test.go` +1 |
| POST | `/api/v1/crm/meta-ads/accounts/{id}/pull` | `handleMetaAdAccountPull` | crm_loyalty | admin: crm_loyalty.default | Super Admin, Admin | `PullMetaAdAccountNow` | `engines/crm_meta_ads_test.go` |
| POST | `/api/v1/crm/meta-ads/accounts/{id}/test` | `handleMetaAdAccountTest` | crm_loyalty | admin: crm_loyalty.default | Super Admin, Admin | `TestMetaAdAccount` | `engines/crm_meta_ads_test.go` |
| ANY | `/api/v1/crm/opportunities/{id}` | `handleCRMOpportunities` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMOpportunities`, `ListCRMPipelineStages` +8 | `engines/b2b_pricing_test.go` +2 |
| ANY | `/api/v1/crm/opportunities/{id}/{part}` | `handleCRMOpportunities` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMOpportunities`, `ListCRMPipelineStages` +8 | `engines/b2b_pricing_test.go` +2 |
| ANY | `/api/v1/crm/pipeline/{part}` | `handleCRMPipelineConfig` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMPipelineStages`, `SaveCRMPipelineStages` +5 | `engines/crm_test.go` +2 |
| POST | `/api/v1/crm/public/unsubscribe` | `handleCRMPublicUnsubscribe` | crm_loyalty | public: crm_loyalty.default | anyone | `CRMUnsubscribe` | **none** |
| ANY | `/api/v1/crm/referrals/{id}/{part}` | `handleCRMReferrals` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMReferrals`, `RecordCRMReferral` +1 | `engines/crm_coupon_rewards_test.go` +1 |
| ANY | `/api/v1/crm/segments/{id}` | `handleCRMSegments` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMSegments`, `CountCRMSegment` +4 | `engines/crm_consent_age_test.go` +4 |
| ANY | `/api/v1/crm/senders/{id}` | `handleCRMSenders` | crm_loyalty | admin: crm_loyalty.default | Super Admin, Admin | `ListCRMSenders`, `SaveCRMSender` | `engines/crm_test.go` +1 |
| POST | `/api/v1/crm/senders/{id}/test` | `handleCRMSenderTest` | crm_loyalty | admin: crm_loyalty.default | Super Admin, Admin | `TestCRMSender` | `engines/guide_enhancement_channel_pack_test.go` |
| ANY | `/api/v1/crm/stores/{store}/slots` | `handleCRMStoreSlots` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMSlots`, `GetCRMStoreSlots` +1 | `engines/crm_test.go` |
| GET | `/api/v1/crm/stores/{store}/slots/{day}` | `handleCRMStoreSlots` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMSlots`, `GetCRMStoreSlots` +1 | `engines/crm_test.go` |
| ANY | `/api/v1/crm/surveys/{id}` | `handleCRMSurveys` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMSurveys`, `GetCRMFeedbackSummary` +1 | `engines/crm_test.go` |
| ANY | `/api/v1/crm/surveys/{id}/{part}` | `handleCRMSurveys` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMSurveys`, `GetCRMFeedbackSummary` +1 | `engines/crm_test.go` |
| ANY | `/api/v1/crm/tasks/{id}` | `handleCRMTasks` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMTasks`, `FinishCRMTask` +2 | **none** |
| ANY | `/api/v1/crm/templates/{id}` | `handleCRMTemplates` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMTemplates`, `ListCRMTemplateVersions` +4 | `engines/crm_test.go` |
| ANY | `/api/v1/crm/templates/{id}/{part}` | `handleCRMTemplates` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMTemplates`, `ListCRMTemplateVersions` +4 | `engines/crm_test.go` |
| ANY | `/api/v1/crm/tickets/{id}` | `handleCRMTickets` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMTickets`, `CreateCRMTicket` +3 | **none** |
| ANY | `/api/v1/crm/tickets/{id}/{part}` | `handleCRMTickets` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ListCRMTickets`, `CreateCRMTicket` +3 | **none** |
| POST | `/api/v1/crm/voucher-holds/{action}` | `handleCRMVoucherHold` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ReleaseCRMVoucher`, `ReserveCRMVoucher` | `engines/crm_test.go` |
| POST | `/api/v1/crm/voucher/redeem` | `handleRedeemVoucher` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `RedeemVoucher` | `engines/crm_test.go` +3 |
| POST | `/api/v1/crm/voucher/validate` | `handleValidateVoucher` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `ValidateVoucher` | `engines/voucher_test.go` |
| POST | `/api/v1/data-quality/{id}/status` | `handleSetDataQualityStatus` |  | signed-in: master.data-quality | every signed-in role | `SetDataQualityStatus` | `engines/data_quality_queue_test.go` |
| ANY | `/api/v1/debug/panic` | `handleDebugPanic` |  | signed-in: debug.default | every signed-in role | - | **none** |
| POST | `/api/v1/doc/{doctype}/{id}/reactivate` | `handleReactivateMasterDocument` |  | signed-in: doc.default | every signed-in role | `ValidateMasterDataRules` | `internal/server/soft_delete_test.go` +13 |
| GET | `/api/v1/einvoice/reconciliation` | `handleEInvoiceReconciliation` | finance | signed-in: finance.statements | Super Admin, Admin, Administrator, Store Supervisor, Accounts Payable, Accounts Receivable, Accountant, Auditor | `ReconcileEInvoices` | `engines/einvoice_test.go` |
| POST | `/api/v1/finance/intercompany-transaction/{id}/retry-post` | `handleRetryPostIntercompanyTransaction` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `RetryPostApprovedIntercompanyTransaction` | `engines/intercompany_test.go` +1 |
| POST | `/api/v1/finance/journal-voucher/recurring` | `handleCreateRecurringJournalTemplate` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `CreateRecurringJournalTemplate` | `engines/journal_voucher_test.go` |
| POST | `/api/v1/finance/landed-cost-voucher` | `handleCreateLandedCostVoucher` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `CreateLandedCostVoucher` | `engines/costing_test.go` +5 |
| POST | `/api/v1/finance/landed-cost-voucher/{id}/apply` | `handleApplyLandedCostVoucher` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `ApplyLandedCostVoucher` | `engines/costing_test.go` +3 |
| POST | `/api/v1/finance/payment-proposal/{id}/execute` | `handleExecutePaymentProposal` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `ExecutePaymentProposal` | `engines/payment_run_approval_test.go` |
| POST | `/api/v1/finance/payment-proposal/{id}/record-utr` | `handleRecordPaymentUTR` |  | signed-in: finance.post | Super Admin, Admin, Administrator, Accounts Payable, Accounts Receivable, Accountant | `RecordPaymentUTRBy` | `engines/vendor_master_test.go` |
| GET | `/api/v1/finance/payment-proposal/{id}/utrs` | `handleListPaymentUTRs` |  | signed-in: finance.default | every signed-in role | `ListPaymentUTRs` | `engines/payment_file_test.go` |
| GET | `/api/v1/finance/trial-balance/presentation` | `handleTrialBalancePresentationCurrency` |  | signed-in: finance.statements | Super Admin, Admin, Administrator, Store Supervisor, Accounts Payable, Accounts Receivable, Accountant, Auditor | `GetTrialBalanceInPresentationCurrency` | **none** |
| POST | `/api/v1/fulfillment/return` | `handleFulfillmentReturn` | wms / wms_integration | signed-in: wms.default | every signed-in role | `LogSystemError` | `internal/server/returns_test.go` +1 |
| POST | `/api/v1/grn-steps/{id}/post/{child}` | `handleGRNStepsPostChild` | procurement | signed-in: procurement.default | every signed-in role | `GRNStepAllowed`, `PostGRNChildStep` | `engines/charge_codes_test.go` +5 |
| POST | `/api/v1/gst/calculate` | `handleCalculateGST` |  | signed-in: gst.default | every signed-in role | `CalculateGST` | `engines/bld017_economic_properties_test.go` +3 |
| GET | `/api/v1/help/public/article` | `handleHelpPublicArticle` |  | public: help.default | anyone | - | **none** |
| GET | `/api/v1/help/public/index` | `handleHelpPublicIndex` |  | public: help.default | anyone | - | **none** |
| GET | `/api/v1/help/public/search-index` | `handleHelpPublicSearchIndex` |  | public: help.default | anyone | - | **none** |
| GET | `/api/v1/hr/salary-components` | `handleSalaryComponentsPreview` | hr | signed-in: hr.payroll | Super Admin, Admin, Administrator, HR Manager | `CalculateSalaryComponents` | **none** |
| GET | `/api/v1/import-batches/{id}` | `handleImportBatchGet` |  | signed-in: import.default | every signed-in role | `LoadImportBatch` | `internal/server/handlers_import_staging_test.go` +3 |
| POST | `/api/v1/import-batches/{id}/approve` | `handleImportBatchApprove` |  | signed-in: import.default | every signed-in role | - | **none** |
| POST | `/api/v1/import-batches/{id}/commit` | `handleImportBatchCommit` |  | signed-in: import.default | every signed-in role | - | `internal/server/handlers_import_staging_test.go` |
| POST | `/api/v1/import-batches/{id}/discard` | `handleImportBatchDiscard` |  | signed-in: import.default | every signed-in role | - | **none** |
| POST | `/api/v1/import-batches/{id}/preview` | `handleImportBatchPreview` |  | signed-in: import.default | every signed-in role | - | **none** |
| POST | `/api/v1/import-batches/{id}/reconcile` | `handleImportBatchReconcile` |  | signed-in: import.default | every signed-in role | - | **none** |
| POST | `/api/v1/import-batches/{id}/resume` | `handleImportBatchResume` |  | signed-in: import.default | every signed-in role | - | **none** |
| GET | `/api/v1/import-batches/{id}/rows` | `handleImportBatchRows` |  | signed-in: import.default | every signed-in role | `LoadImportBatch`, `ListImportBatchRows` | `engines/import_crash_test.go` +2 |
| POST | `/api/v1/import-batches/{id}/validate` | `handleImportBatchValidate` |  | signed-in: import.default | every signed-in role | - | **none** |
| POST | `/api/v1/import/{doctype}/detect-columns` | `handleImportDetectColumns` |  | signed-in: import.default | every signed-in role | `DetectImportColumnsFromHead` | `engines/import_column_match_test.go` |
| GET | `/api/v1/import/{doctype}/load-order` | `handleImportLoadOrder` |  | signed-in: import.default | every signed-in role | `ImportLoadOrder` | `internal/server/handlers_import_staging_test.go` |
| POST | `/api/v1/integration/bigcommerce/webhook/{channelCode}` | `handleBigCommerceWebhook` | oms | signed-in: oms.default | every signed-in role | `VerifyWebhookHMACAny`, `GetChannelWebhookSecrets` +6 | `engines/channel_bigcommerce_redelivery_test.go` +9 |
| POST | `/api/v1/integration/courier/{provider}/tracking` | `handleCourierTrackingWebhook` | oms / oms_integration | signed-in: oms.default | every signed-in role | `VerifyCourierWebhook`, `NoteInboundWebhookEvent` +3 | `internal/server/handlers_courier_test.go` +6 |
| POST | `/api/v1/integration/razorpay/subscription-webhook` | `handleSaaSSubscriptionWebhook` |  | public: finance.default | anyone | `SaaSBillingTenant`, `VerifyWebhookHMACAny` +5 | `engines/finance_payment_links_test.go` +5 |
| POST | `/api/v1/integration/razorpay/webhook` | `handleRazorpayWebhook` |  | public: finance.default | anyone | `VerifyWebhookHMACAny`, `GetChannelWebhookSecrets` +5 | `engines/finance_payment_links_test.go` +6 |
| POST | `/api/v1/integration/shopify/order` | `handleShopifyOrderWebhook` | oms / oms_integration | signed-in: oms.default | every signed-in role | `NoteInboundWebhookEvent`, `ImportChannelSalesOrder` | `internal/server/bld031_shopify_webhook_contract_test.go` +7 |
| POST | `/api/v1/integration/shopify/product/map` | `handleShopifyProductMap` | oms / oms_integration | signed-in: oms.default | every signed-in role | `NoteInboundWebhookEvent`, `MapChannelProduct` | `internal/server/bld031_shopify_webhook_contract_test.go` +2 |
| POST | `/api/v1/integration/shopify/webhook` | `handleShopifyWebhook` |  | public: oms.default | anyone | `ShopifyWebhookSigner`, `NoteInboundWebhookEvent` +4 | `internal/server/security_ops_test.go` +7 |
| POST | `/api/v1/integrations/clevertap/segment-sync` | `handleCleverTapSegmentSync` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `VerifyCleverTapWebhookPasscode`, `ReceiveCleverTapSegmentSync` | **none** |
| POST | `/api/v1/inventory/pieces/{doctype}/{id}/correct` | `handleCorrectPieceAttributes` | inventory | signed-in: inventory.default | every signed-in role | `CorrectPieceAttributes` | `engines/piece_attribute_correction_stage148_40_test.go` |
| POST | `/api/v1/loyalty/redeem` | `handleRedeemLoyaltyPoints` | crm_loyalty | signed-in: crm_loyalty.default | every signed-in role | `RedeemLoyaltyPoints` | `engines/crm_test.go` +3 |
| GET | `/api/v1/manufacturing/active-bom` | `handleActiveBOMForItem` | manufacturing | signed-in: manufacturing.default | every signed-in role | `GetActiveBOMForItem` | `internal/server/manufacturing_posting_access_test.go` |
| GET | `/api/v1/marketplace/connectors` | `handleConnectorDescriptors` | oms / oms_integration | signed-in: oms.default | every signed-in role | `ListConnectorDescriptors` | `engines/channel_test.go` |
| POST | `/api/v1/marketplace/couriers/{provider}/awb` | `handleCourierAllocateAWB` | oms / oms_integration | signed-in: oms.default | every signed-in role | `BookEasyShip`, `AllocateCourierAWB` | `internal/server/courier_resolve_47118a_test.go` +4 |
| POST | `/api/v1/marketplace/couriers/{provider}/cancel` | `handleCourierCancel` | oms / oms_integration | signed-in: oms.default | every signed-in role | `CancelCourierShipment` | `internal/server/courier_screen_47118bs_test.go` +4 |
| POST | `/api/v1/marketplace/couriers/{provider}/pickup` | `handleCourierPickup` | oms / oms_integration | signed-in: oms.default | every signed-in role | `ScheduleCourierPickup` | `internal/server/courier_screen_47118bs_test.go` +4 |
| GET | `/api/v1/marketplace/logistics/serviceability` | `handleCourierServiceability` | oms / oms_integration | signed-in: oms.default | every signed-in role | `CheckCourierServiceability` | `engines/engines_test.go` |
| POST | `/api/v1/marketplace/ndr/{id}/resolve` | `handleNDRResolve` | oms / oms_integration | signed-in: oms.default | every signed-in role | `ResolveNDR` | `internal/server/wms_store_scope_test.go` +2 |
| POST | `/api/v1/oms/gate-passes/{id}/discard` | `handleGatePassTransition` | oms | signed-in: oms.default | every signed-in role | `IssueGatePass`, `CompleteGatePass` +1 | `engines/shipping_package_test.go` |
| POST | `/api/v1/oms/gate-passes/{id}/update` | `handleUpdateGatePass` | oms | signed-in: oms.default | every signed-in role | `UpdateGatePass` | `engines/shipping_package_test.go` |
| POST | `/api/v1/oms/shipping-packages/{id}/cancel` | `handleCancelShippingPackage` | oms | signed-in: oms.default | every signed-in role | `CancelShippingPackage` | `engines/posted_stays_posted_test.go` |
| POST | `/api/v1/oms/shipping-packages/{id}/split` | `handleSplitShippingPackage` | oms | signed-in: oms.default | every signed-in role | `SplitShippingPackage` | `engines/oms_bill_shipping_stage148_46_test.go` +4 |
| POST | `/api/v1/optimization/forecast` | `handleDemandForecast` | advanced_forecasting | signed-in: optimization.default | every signed-in role | `ForecastDemand` | `internal/server/server_test.go` +1 |
| GET | `/api/v1/optimization/replenishment-suggestions` | `handleReplenishmentSuggestions` | advanced_forecasting | signed-in: optimization.default | every signed-in role | `GetReplenishmentSuggestions` | `engines/engines_test.go` +1 |
| GET | `/api/v1/optimization/sla-breaches` | `handleSLABreaches` | advanced_forecasting | signed-in: optimization.default | every signed-in role | `GetSettingFloat`, `GetSLABreaches` | `engines/engines_test.go` +2 |
| POST | `/api/v1/orders/{id}/convert-to-bill` | `handleConvertOrderToBill` | oms | signed-in: oms.default | every signed-in role | `ConvertOrderToBill` | `engines/oms_convert_to_bill_test.go` |
| POST | `/api/v1/orders/{id}/hold` | `handlePlaceOrderHold` | oms | signed-in: oms.default | every signed-in role | `PlaceOrderHold` | **none** |
| POST | `/api/v1/orders/{id}/payment` | `handleRecordOrderPayment` | oms | signed-in: oms.default | every signed-in role | `RecordOrderPayment` | `engines/oms_payment_events_test.go` |
| POST | `/api/v1/orders/{id}/priority` | `handleSetOrderPriority` | oms | signed-in: oms.default | every signed-in role | `SetOrderPriority` | `engines/oms_console_test.go` |
| POST | `/api/v1/orders/{id}/release-to-fulfillment` | `handleReleaseOrderToFulfillment` | oms | signed-in: oms.default | every signed-in role | `ReleaseOrderToFulfillment` | `engines/moving_cost_pieces_test.go` +10 |
| POST | `/api/v1/orders/{id}/split` | `handleSplitOrder` | oms | signed-in: oms.default | every signed-in role | `SplitOrder` | `engines/oms_console_test.go` |
| POST | `/api/v1/orders/{id}/switch-facility` | `handleSwitchOrderFacility` | oms | signed-in: oms.default | every signed-in role | `SwitchOrderFacility` | `engines/inventory_wms_step6_test.go` +1 |
| POST | `/api/v1/pim/channels/{code}/credentials` | `handleSaveChannelCredential` | pim | signed-in: pim.default | every signed-in role | `SaveChannelCredential` | `engines/channel_bigcommerce_redelivery_test.go` +21 |
| POST | `/api/v1/pim/channels/{code}/pull-state` | `handlePIMChannelPullState` | pim | signed-in: pim.default | every signed-in role | `ResolvePIMBulkTargetIDs`, `BulkPullChannelState` | `engines/parity_foundations_test.go` |
| POST | `/api/v1/pim/import-schedules/{id}/rotate-hook-token` | `handlePIMImportScheduleRotateHookToken` | pim | signed-in: pim.default | every signed-in role | `RotatePIMImportHookToken` | **none** |
| POST | `/api/v1/pim/import/hook` | `handlePIMImportHook` | pim | public: pim.default | anyone | `ResolvePIMImportScheduleByHookToken`, `PIMImportScheduleRunAs` +4 | `engines/import_controls_test.go` +4 |
| POST | `/api/v1/pim/import/{doctype}/preview` | `handlePIMImportPreview` | pim | signed-in: pim.default | every signed-in role | `BulkImportCSVContext` | `internal/server/request_envelope_test.go` +1 |
| POST | `/api/v1/pim/market-harvest/reparse` | `handlePIMMarketHarvestReparse` | pim | signed-in: pim.default | every signed-in role | `ReparseMyntraHarvest` | `engines/pim_market_harvest_test.go` |
| POST | `/api/v1/pim/market-harvest/runs` | `handlePIMMarketHarvestRun` | pim | signed-in: pim.default | every signed-in role | `EnqueueMyntraHarvest` | `engines/pim_market_harvest_test.go` |
| GET | `/api/v1/pim/media/transform-presets` | `handlePIMMediaTransformPresets` | pim | signed-in: pim.default | every signed-in role | `ListPIMMediaTransformPresets` | **none** |
| GET | `/api/v1/pim/products/{design}` | `handleGetPIMProduct` | pim | signed-in: pim.default | every signed-in role | `GetPIMProduct` | `engines/pim_products_test.go` |
| GET | `/api/v1/pim/publish/{jobID}` | `handlePIMPublishJobStatus` | pim | signed-in: pim.default | every signed-in role | `GetPublishJobStatus` | **none** |
| POST | `/api/v1/pim/workflow-runs/bulk` | `handlePIMWorkflowRunBulk` | pim | signed-in: pim.default | every signed-in role | `BulkPIMWorkflowRunAction` | **none** |
| POST | `/api/v1/pinelabs/reconcile` | `handlePineLabsReconcile` |  | signed-in: pinelabs.default | every signed-in role | `ReconcilePineLabsTransactions` | `engines/bld031_provider_extension_contract_test.go` |
| POST | `/api/v1/pinelabs/transaction` | `handlePineLabsTransaction` |  | signed-in: pinelabs.default | every signed-in role | `RecordPineLabsTransaction` | `engines/bld031_provider_extension_contract_test.go` |
| GET | `/api/v1/pinelabs/transactions` | `handleListPineLabsTransactions` |  | signed-in: pinelabs.default | every signed-in role | `ListPineLabsTransactions` | `engines/bld031_provider_extension_contract_test.go` |
| GET | `/api/v1/pos/loyalty/redemption/status` | `handlePOSRedemptionStatus` | crm_loyalty | signed-in: pos.default | every signed-in role | `TillRedemptionApprovalStatus` | `engines/pos_allocation_test.go` |
| POST | `/api/v1/pos/payment/confirm` | `handlePOSPaymentConfirm` |  | signed-in: pos.default | every signed-in role | `ConfirmPOSSale`, `RoleMaySeeCost` | **none** |
| POST | `/api/v1/pos/payment/void` | `handlePOSPaymentVoid` |  | signed-in: pos.default | every signed-in role | `VoidPOSSale` | **none** |
| GET | `/api/v1/print/qz/assignments` | `handleAgentPrinterChoices` | stickers | signed-in: stickers.default | every signed-in role | `PrinterChoices`, `ListAgentPrinters` +4 | `engines/data_healer_printer_name_test.go` +2 |
| POST | `/api/v1/print/qz/assignments` | `handleAgentPrinterChoices` | stickers | signed-in: stickers.default | every signed-in role | `PrinterChoices`, `ListAgentPrinters` +4 | `engines/data_healer_printer_name_test.go` +2 |
| GET | `/api/v1/print/qz/certificate` | `handleAgentCertificate` | stickers | signed-in: stickers.default | every signed-in role | `AgentCertificatePEM` | `engines/print_agent_test.go` |
| GET | `/api/v1/print/qz/log` | `handleAgentPrintLog` | stickers | signed-in: stickers.default | every signed-in role | `GetPrintJobLog`, `LogPrintJob` | `engines/failure_modes_test.go` |
| POST | `/api/v1/print/qz/log` | `handleAgentPrintLog` | stickers | signed-in: stickers.default | every signed-in role | `GetPrintJobLog`, `LogPrintJob` | `engines/failure_modes_test.go` |
| POST | `/api/v1/print/qz/payload` | `handleAgentPrintPayload` | stickers | signed-in: stickers.default | every signed-in role | `ListAgentPrinters`, `PrintKindForJob` +12 | `engines/customer_reference_test.go` +8 |
| GET | `/api/v1/print/qz/printers` | `handleAgentPrinters` | stickers | signed-in: stickers.default | every signed-in role | `ListAgentPrinters` | `engines/data_healer_printer_name_test.go` +2 |
| POST | `/api/v1/print/qz/sign` | `handleAgentSign` | stickers | signed-in: stickers.default | every signed-in role | `AgentSignRequest` | `engines/print_agent_test.go` |
| GET | `/api/v1/procurement/purchase-jobs/{id}` | `handleGetPurchaseJob` | procurement | signed-in: procurement.default | every signed-in role | `GetPurchaseJob` | `engines/procurement_purchase_to_store_test.go` +1 |
| POST | `/api/v1/procurement/purchase-jobs/{id}/transfer` | `handlePurchaseJobTransfer` | procurement | signed-in: procurement.default | every signed-in role | `MakePurchaseJobTransfer` | `engines/procurement_purchase_to_store_test.go` +1 |
| POST | `/api/v1/procurement/purchase-order/{id}/images/main` | `handlePOImageMain` | procurement | signed-in: procurement.default | every signed-in role | `SetPOImageMain` | `engines/image_drive_test.go` |
| POST | `/api/v1/procurement/purchase-order/{id}/images/remove` | `handlePOImageRemove` | procurement | signed-in: procurement.default | every signed-in role | `RemovePOImage` | `engines/image_drive_test.go` |
| POST | `/api/v1/procurement/purchase-order/{id}/vendor-link/revoke` | `handleVendorLinkRevoke` | procurement | signed-in: procurement.default | every signed-in role | `VendorLinkPOData`, `LocationOutOfScope` +2 | `engines/scope_policy_test.go` +1 |
| ANY | `/api/v1/procurement/vendor-link/public/invoice` | `handleVendorLinkPublicInvoice` | procurement | public: procurement.default | anyone | `SubmitVendorInvoice` | `engines/review_fixes_test.go` +1 |
| ANY | `/api/v1/procurement/vendor-link/public/proposal` | `handleVendorLinkPublicProposal` | procurement | public: procurement.default | anyone | `SubmitVendorProposal` | `engines/review_fixes_test.go` +1 |
| POST | `/api/v1/refunds/{id}/reject` | `handleRejectRefundRequest` | oms | signed-in: oms.default | every signed-in role | `CheckRefundStoreAccess`, `RejectRefundRequest` | `engines/returns_store_scope_test.go` |
| GET | `/api/v1/reports/current-stock` | `handleCurrentStockReport` | reports | signed-in: reports.default | every signed-in role | `GetSettingInt`, `ReportStoreCut` +1 | `internal/server/bld029_noisy_neighbor_test.go` +10 |
| GET | `/api/v1/reports/sales-register` | `handleSalesRegisterReport` | reports | signed-in: finance.statements | Super Admin, Admin, Administrator, Store Supervisor, Accounts Payable, Accounts Receivable, Accountant, Auditor | `ReportStoreCut`, `GetSalesRegisterReportForStores` | `internal/server/report_old_endpoints_store_cut_test.go` |
| GET | `/api/v1/reports/vendor-ledger` | `handleVendorLedgerReport` | reports | signed-in: finance.statements | Super Admin, Admin, Administrator, Store Supervisor, Accounts Payable, Accounts Receivable, Accountant, Auditor | `GetVendorLedgerReport` | `engines/po_partial_receipt_test.go` |
| GET | `/api/v1/rfq/quotes` | `handleGetVendorQuotesForRFQ` | rfq | signed-in: rfq.default | every signed-in role | `GetVendorQuotesForRFQ` | **none** |
| POST | `/api/v1/rfq/select-quote` | `handleSelectWinningQuote` | rfq | signed-in: rfq.default | every signed-in role | `SelectWinningQuote` | **none** |
| POST | `/api/v1/security/csp-report` | `handleCSPReport` |  | public: security.default | anyone | - | `internal/server/cors_boundary_test.go` +2 |
| POST | `/api/v1/shopify/{channel}/credentials` | `handleShopifyCredentials` |  | signed-in: oms.default | every signed-in role | `LoadShopifyChannel`, `ChannelCredentialFields` +2 | `engines/channel_stock_price_test.go` +9 |
| POST | `/api/v1/shopify/{channel}/do/{action}` | `handleShopifyAction` |  | signed-in: oms.default | every signed-in role | `LoadShopifyCredential`, `CheckShopifyChannel` +12 | `engines/channel_listings_test.go` +8 |
| GET | `/api/v1/shopify/{channel}/links` | `handleShopifyLinks` |  | signed-in: oms.default | every signed-in role | `ListShopifyLinks` | `engines/channel_listings_test.go` +2 |
| GET | `/api/v1/shopify/{channel}/mismatch` | `handleShopifyMismatch` |  | signed-in: oms.default | every signed-in role | `ShopifyStockMismatch` | `engines/shopify_sync_test.go` |
| POST | `/api/v1/shopify/{channel}/settings` | `handleShopifySettings` |  | signed-in: oms.default | every signed-in role | `SaveShopifySettings` | `engines/channel_listings_test.go` +5 |
| POST | `/api/v1/transfer/allocation/decide` | `handleTransferAllocationDecide` | inventory | signed-in: inventory.default | every signed-in role | `DecideAllocationRun` | `engines/transfer_allocation_test.go` |
| GET | `/api/v1/transfer/allocation/grn-sheet` | `handleTransferAllocationGRNSheet` | inventory | signed-in: inventory.default | every signed-in role | `GetGRNAllocationSheet`, `WriteXLSXBook` | `engines/import_migration_test.go` +4 |
| POST | `/api/v1/transfer/cancel-lines` | `handleCancelTransferLines` | inventory | signed-in: inventory.default | every signed-in role | `CancelTransferLines` | `engines/po_line_control_test.go` |
| GET | `/api/v1/unicommerce/inventory-syncs` | `handleListUnicommerceInventorySyncs` | oms | signed-in: oms.default | every signed-in role | `ListUnicommerceInventorySyncs` | **none** |
| POST | `/api/v1/unicommerce/order` | `handleUnicommerceOrder` | oms | signed-in: oms.default | every signed-in role | `ImportUnicommerceSalesOrder` | **none** |
| GET | `/api/v1/unicommerce/orders` | `handleListUnicommerceOrders` | oms | signed-in: oms.default | every signed-in role | `ListUnicommerceOrders` | **none** |
| GET | `/api/v1/wms/batch/allocation-preview` | `handleBatchAllocationPreview` | wms | signed-in: wms.default | every signed-in role | `AllocateFromStock`, `ResolveAllocationStrategy` | `engines/gst_inclusive_grn_test.go` +4 |
| POST | `/api/v1/wms/batch/status` | `handleBatchStatus` | wms | signed-in: wms.default | every signed-in role | `SetBatchStatus` | `engines/traceability_test.go` |
| GET | `/api/v1/wms/billing/charges` | `handleCapturedCharges` | wms | signed-in: wms.default | every signed-in role | `ListCapturedCharges`, `CaptureManualCharge` | `engines/wms_labour_billing_depth_test.go` +1 |
| POST | `/api/v1/wms/billing/charges` | `handleCapturedCharges` | wms | signed-in: wms.default | every signed-in role | `ListCapturedCharges`, `CaptureManualCharge` | `engines/wms_labour_billing_depth_test.go` +1 |
| GET | `/api/v1/wms/billing/storage` | `handleStorageBillingV2` | wms | signed-in: wms.default | every signed-in role | `GetStorageBillingV2` | `engines/wms_labour_billing_depth_test.go` |
| POST | `/api/v1/wms/billing/storage/snapshot` | `handleStorageBalanceSnapshot` | wms | signed-in: wms.default | every signed-in role | `CaptureStorageBalanceSnapshot` | `engines/wms_labour_billing_depth_test.go` |
| GET | `/api/v1/wms/bin-replenishment/demand-driven` | `handleDemandDrivenReplenishmentSuggestions` | wms | signed-in: wms.default | every signed-in role | `GetDemandDrivenReplenishmentSuggestions` | `engines/wms_inventory_control_depth_test.go` |
| GET | `/api/v1/wms/bin-replenishment/dynamic-pickface` | `handleDynamicPickFaceSuggestions` | wms | signed-in: wms.default | every signed-in role | `GetDynamicPickFaceSuggestions` | **none** |
| POST | `/api/v1/wms/bin-replenishment/dynamic-pickface/apply` | `handleApplyDynamicPickFaceMinMax` | wms | signed-in: wms.default | every signed-in role | `ApplyDynamicPickFaceMinMax` | **none** |
| GET | `/api/v1/wms/bin-replenishment/wave` | `handleWaveReplenishmentSuggestions` | wms | signed-in: wms.default | every signed-in role | `GetWaveReplenishmentSuggestions` | **none** |
| POST | `/api/v1/wms/cartonization/suggest-v2` | `handleCartonizationSuggestV2` | wms | signed-in: wms.default | every signed-in role | `SuggestCartonizationV2` | `engines/wms_wave_lifecycle_transitions_test.go` |
| GET | `/api/v1/wms/cycle-count/plan` | `handleCycleCountPlan` | wms | signed-in: wms.default | every signed-in role | `GetCycleCountPlan`, `WithoutItemsLeftOutOfCycleCounts` | `engines/wms_cycle_count_skip_test.go` +1 |
| GET | `/api/v1/wms/facility/children` | `handleFacilityChildren` | wms | signed-in: wms.default | every signed-in role | `GetChildLocations` | **none** |
| POST | `/api/v1/wms/facility/copy` | `handleFacilityCopy` | wms | signed-in: wms.default | every signed-in role | `LocationOutOfScope`, `LocationOutOfScopeMessage` +1 | `engines/scope_policy_test.go` +1 |
| GET | `/api/v1/wms/facility/descendants` | `handleFacilityDescendants` | wms | signed-in: wms.default | every signed-in role | `GetFacilityDescendants` | `engines/wms_inventory_control_depth_test.go` |
| POST | `/api/v1/wms/lpn/deconsolidate` | `handleDeconsolidateLPN` | wms | signed-in: wms.default | every signed-in role | `DeconsolidateLPN` | `engines/wms_wave_lifecycle_transitions_test.go` |
| POST | `/api/v1/wms/owner-stock/assign` | `handleOwnerStockAssign` | wms | signed-in: wms.default | every signed-in role | `RecordOwnerStock` | `engines/redteam_owner_allocation_test.go` +2 |
| POST | `/api/v1/wms/owner-stock/consume` | `handleOwnerStockConsume` | wms | signed-in: wms.default | every signed-in role | `ConsumeOwnerStock` | `engines/wms_inventory_control_depth_test.go` |
| POST | `/api/v1/wms/owner-stock/correct` | `handleCorrectOwnerStock` | wms | signed-in: wms.default | every signed-in role | `CanonicalRole`, `SetOwnerSliceQty` | `engines/admin_role_test.go` +1 |
| POST | `/api/v1/wms/owner/assign-warehouse` | `handleWarehouseOwnerAssign` | wms | signed-in: wms.default | every signed-in role | `LocationOutOfScope`, `LocationOutOfScopeMessage` +1 | `engines/scope_policy_test.go` +1 |
| GET | `/api/v1/wms/owner/mixed-locations` | `handleMixedOwnerLocations` | wms | signed-in: wms.default | every signed-in role | `ListMixedOwnerLocations`, `SingleOwnerEnforced` | `engines/wms_single_owner_test.go` |
| GET | `/api/v1/wms/pack-template/resolve` | `handlePackTemplateResolve` | wms | signed-in: wms.default | every signed-in role | `ResolvePackTemplate` | **none** |
| POST | `/api/v1/wms/physical-inventory/cancel` | `handlePhysicalInventoryCancel` | wms | signed-in: wms.default | every signed-in role | `CancelPhysicalInventory` | `engines/wms_store_scope_test.go` +1 |
| POST | `/api/v1/wms/physical-inventory/close` | `handlePhysicalInventoryClose` | wms | signed-in: wms.default | every signed-in role | `ClosePhysicalInventory` | `engines/wms_inventory_control_depth_test.go` +1 |
| POST | `/api/v1/wms/physical-inventory/reconcile` | `handlePhysicalInventoryReconcile` | wms | signed-in: wms.default | every signed-in role | `ReconcilePhysicalInventory` | `engines/wms_inventory_control_depth_test.go` |
| POST | `/api/v1/wms/physical-inventory/start` | `handlePhysicalInventoryStart` | wms | signed-in: wms.default | every signed-in role | `LocationOutOfScope`, `LocationOutOfScopeMessage` +1 | `internal/server/wms_store_scope_test.go` +4 |
| POST | `/api/v1/wms/physical-inventory/submit-count` | `handlePhysicalInventorySubmitCount` | wms | signed-in: wms.default | every signed-in role | `SubmitPhysicalInventoryCount` | `internal/server/wms_store_scope_test.go` +1 |
| POST | `/api/v1/wms/robotics/event` | `handleRoboticsEvent` | wms | signed-in: wms.default | every signed-in role | `VerifyRoboticsAPIKey`, `ProcessRoboticsPutaway` +2 | `engines/wms_p2_test.go` |
| POST | `/api/v1/wms/serial/putaway` | `handleSerialPutaway` | wms | signed-in: wms.default | every signed-in role | `LocationOutOfScope`, `LocationOutOfScopeMessage` +1 | `engines/scope_policy_test.go` |
| POST | `/api/v1/wms/tasks/next` | `handleNextTask` | wms | signed-in: wms.default | every signed-in role | `LocationOutOfScope`, `LocationOutOfScopeMessage` +1 | `engines/scope_policy_test.go` +1 |
| POST | `/api/v1/wms/tasks/transition` | `handleTransitionTask` | wms | signed-in: wms.default | every signed-in role | `TransitionWarehouseTaskStatus` | `engines/warehouse_task_test.go` +2 |
| POST | `/api/v1/wms/vas/complete` | `handleVASTaskComplete` | wms | signed-in: wms.default | every signed-in role | `CompleteVASTask` | `engines/wms_vas_test.go` |
| POST | `/api/v1/wms/vas/create` | `handleVASTaskCreate` | wms | signed-in: wms.default | every signed-in role | `LocationOutOfScope`, `LocationOutOfScopeMessage` +1 | `engines/scope_policy_test.go` +2 |
| POST | `/api/v1/wms/wave/assign` | `handleWaveAssign` | wms | signed-in: wms.default | every signed-in role | `AssignToWave` | `engines/wms_wave_assign_atomic_test.go` |
| POST | `/api/v1/wms/wave/create` | `handleWaveCreate` | wms | signed-in: wms.default | every signed-in role | `LocationOutOfScope`, `LocationOutOfScopeMessage` +1 | `engines/scope_policy_test.go` +4 |
| GET | `/api/v1/wms/wave/monitor` | `handleWaveMonitor` | wms | signed-in: wms.default | every signed-in role | `GetWaveMonitor` | `engines/wms_vas_test.go` |

## Calls matching no registered route

A path in front-end source that no `/api` registration in routes.go matches: a comment, a path built from pieces, or a call that will fail.

| File | Call |
|---|---|
| `api-claim.js` | `/api/public/v1/developer-links/{}/claim` |
| `api-docs-viewer.js` | `/api/public/v1/me` |
| `api-docs.js` | `/api/public/v1/docs/{}` |
| `app.js` | `/api/v` |
| `view-crm.js` | `/api/{}` |
