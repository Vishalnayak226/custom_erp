---
doc_id: DOC-HANDOVER
title: Current developer handover
type: reference
status: active
owner: engineering-owner
approvers: [engineering-owner]
audience: [developers, maintainers]
applies_to: shared development tree; verify state before editing
authority: canonical
confidentiality: internal
last_verified: 2026-11-12
review_by: 2026-12-12
supersedes: historical handover captured 2026-09-10
superseded_by: none
---

# Current developer handover

Start with this page, then use the [live checklist](micro_checklist.md) for open gates and the
[project ledger](project_ledger.md) for dated evidence. Historical entries are context, not a
substitute for checking the current source and worktree.

## Current repository state

- The tree is shared and usually dirty: §6 below names each session's uncommitted work. Keep
  edits you do not recognise.
- The portable Postgres runs on 5490, not the 5435 the `db` package defaults to: always pass
  `TEST_DATABASE_URL` and check the listener before trusting a suite result.
- Build, verification and safety notes for this tree (test database, browser checks, release
  budgets, CSP, alerts, the no-commit rule) are in
  [developer setup](engineering/developer-setup.md#notes-for-this-tree).
- The 2026-10-04 notes that stood here are kept in the
  [archived entries](archive/handovers/ai-handover-2026-10-26.md#repository-state-notes-2026-10-04).

## Durable references

- [Build checklist](product/erp-build-checklist.md) — item scope, dependencies and Done bars.
- [Developer setup](engineering/developer-setup.md) and [service operations](operations/service-operations.md).
- [2026-10-03 prior handover snapshot](archive/handovers/ai-handover-2026-10-03.txt) — the previous
  long-form handoff; follow the live sources above where it is stale.

## 6. Version Control
- **2026-11-29 ask 343 ("All recommended approved, build phase 2") - OMS hopping phase 2: Best Score strategy, hop report, store scorecard. 332.12-332.14 Done and archived** (ledger §495). Not committed; ships with the next release.
  - **Mine, new:** `engines/oms_best_score.go`, `engines/oms_best_score_test.go`, `engines/oms_hop_report.go`, `engines/oms_store_scorecard.go`, `db/migrations/migrations_stage332_12_best_score_strategy.sql` (metadata only).
  - **Mine, whole-file diffs:** `engines/sourcing.go`, `engines/ship_limits.go`, `engines/fulfillment_pickpack.go`, `engines/fulfillment.go` (3 lines), `engines/orders.go` (1 line), `docs/specs/reports/report_numbers.tsv` (R6078, R6079) and `engines/report_catalog_spec_generated.go` (regenerated); guides admin *Finance, integrations and go-live*, user *Reports and orders* §9A.9; `docs/kb/module-handbooks/oms-order-management.md`. By hunk: `docs/brain/brain.map.json` (3 paths).
  - **Verified:** in a worktree of c1a25a9 plus these files: build, vet, 6 new + 17 hop/sourcing/ship-limit/return/report tests, migration twice on custom_erp, guard tests 23/23. The shared tree's `engines` build is broken by another session's untracked `engines/approval_batch.go` (`DocumentStatusOf` redeclared, also in `api_access_extras.go`), not by 343. The `sc.noSplit`/`scorecardRankedLower` break §494 noted was this work mid-write and is gone.
- **2026-11-29 ask 342 ("319.8 per business approved, build it") - a bin code names one bin in the business; Heal `bin-code-per-business` renames the bins two stores share. 319.8, 342.1, 342.2 Done** (ledger §494). Not committed; ships with the next release.
  - **Mine, new:** `engines/data_healer_bin_code.go`, `engines/data_healer_bin_code_test.go`.
  - **Mine, whole-file diffs:** `engines/master_data_validation.go` (`validateBinCodeAtStore`), `engines/wms_facility.go` (`CopyFacilityConfig`), `engines/data_healer.go` (one line in `dataHeals()`), `engines/wms_bin_allocation_test.go`, `engines/wms_inventory_control_depth_test.go`; guides admin *Finance, integrations and go-live* (Bin generator), *Security and operations* (Shipped heals), user *Master data* (Heals so far), *Receiving and transfers*; tracker 319.8, 342.x.
  - **Verified:** in a worktree of HEAD c1a25a9 plus these 7 engines files: build, vet, the new heal test, the extended bin-code and copy tests, 146.3.4/140/49.34/336 bin tests, guard tests 23/23. The shared tree's `engines` build is broken by another session's OMS work (`sc.noSplit` in `oms_best_score.go`/`sourcing.go`, `scorecardRankedLower` in `ship_limits.go`), not by 342.
  - **Note:** after release, the Bin form waits on each tenant until an admin runs the heal (Settings › Data Healer); a tenant with no shared codes records it Done at first look.
- **2026-11-29 ask 336 (QA findings "Cross-store action authorization ... Bin operations can affect another store" / "need to fix once release is done. wait untill done") - warehouse, shipping and count actions refuse another store's record; a shared bin code stays in its store. 336.1-336.4 Done; 319.8 needs the owner** (ledger §492). Not committed; ships with the next release.
  - **Mine, new:** `engines/wms_store_scope.go`, `engines/wms_store_scope_test.go`, `internal/server/wms_store_scope.go`, `internal/server/wms_store_scope_test.go`.
  - **Mine, by hunk (marked `// 336` or "Ask 336"):** internal/server `handlers_wms.go`, `handlers_wms_outbound.go`, `handlers_wms_enterprise.go`, `handlers_wms_inventory_depth.go`, `handlers_shipping_package.go`, `handlers_warehouse_task.go`, `handlers_traceability.go`, `handlers_inbound_work.go`, `handlers_outbound_work.go`; engines `wms.go`, `wms_owner_isolation.go` (+`_test`), `putaway_split.go` (+`_test`), `putaway_rules.go`, `wms_bin_move.go`, `wms_bin_rules.go`, `wms_slotting.go`, `wms_physical_inventory.go`, `transfer_orders.go`, `transfer_store_scope_test.go`, `inventory_wms_step6_test.go`; admin guide *Developer and glossary*; user guide *Receiving and transfers*; tracker 319.8, 336.x; ledger §492.
  - **Verified:** the three new tests, 16 existing putaway/capacity/count tests, the splice scanner, and guard tests 20 of 23. The 3 failing are ask 331's held planning work (`StartPlanningWorker` not in `workerOwner`, six planning override names unreviewed, seven planning and `pos/lost-sales` routes missing from `docs/security/idempotency-audit.md`); they block the next release until ask 331 fixes them or stays out of it. Build and vet of engines and server are clean.
  - **Next:** the owner answers 319.8 (recommended: bin codes unique per business, with a Heal for existing duplicates). The ledger has two §491 headings (asks 337 and 327/333/335), from other sessions; renumber one when those are archived.
- **2026-11-29 asks 327, 333 and 335 (erp-31: "push all & release", "release to app without my permission again", "app and minn", "Its been 40 min why...", "Do it do it. anyhow.", "70 are uncommited yet") - 0.32.0 (b50da58) live on app and minn; 327.1, 333.1, 333.2, 335.2, 335.3 Done and archived; 335.1 Built, not verified; 335.4 waits on erp-ce** (ledger §493).
  - **Deployed:** run 46216167084 green; 6 migrations; backup `custom_erp_20261129T032310Z.dump.enc`, rollback copy `/opt/erp/rollback_20261129_085314`. Left: PITR off, `OPS_ALERT_WEBHOOK_URL` unset. The deploy wrote `release/evidence/backup_restore.json` and redrew the brain files; they ship with the next release.
  - **Mine, by hunk, not committed (ship with the next release):** `release/scripts/Invoke-Release.ps1` (`Get-DbUrl` moved up; laptop guard run before the push, 335.1), `release/guard-tests.txt` (+`TestNoUnreviewedSQLSplice`), `release/README.md` (G10 row, GitHub-run paragraph), `.github/workflows/release.yml` (`budgets` matrix, `journeys`, `evidence` joins with `gh run download`), `docs/qa/perf-budget.cjs` (`--merge`, `mergeParts`), `docs/qa/perf-budget-gate.test.cjs`; `.claude/CLAUDE.md` guard rule (335.2, local).
  - **Verified:** trial run 46221212076 on `trial/335-budget-split` green in 17 minutes (was about 50); `node --test` 5/5; the release script parses. The trial branch was deleted on the owner's word ("delete the trial branch").
  - **Next:** when erp-ce says ask 331 is clean, remove the ask 331 block and erp-31's two "ask 332 + 331" lines from `release/hold.txt`, then Release (335.1's first real run) and Deploy `-Yes` to app and minn (owner's standing OK). Ask 337 stays held.
- **2026-11-28 ask 329 ("Do all in this laptop and same server" / "But test it out") - many tenants on one server, tested on this laptop. 329.1, .2, .4, .5, .7 Done. 329.3: 8 tenants pass at 200 users, fail at 480 and 2,000 on query planning (52 database ms a request, 42 of it planning). 329.6 and 329.8 need the owner's decision** (ledger §490). Shipped in 0.32.0 (77a4e23); the five Done items are moved to the archive.
  - **Mine, new:** `db/migrations/migrations_stage329_4_gl_postings_document_index.sql`; evidence `docs/qa/journeylab/load-20261128-{200943,210555,214048,220940}.{md,json}`.
  - **Mine, by hunk:** `cmd/journeylab/` (`load.go`, `load_test.go`, `client.go`, `cluster.go`, `dbstats.go`, `metrics.go`, `journeylab_test.go`, `soak_import_kill.go`); `engines/transaction_controls.go` (`RunReconciliationChecks` reads like an export) and `_test.go`; `docs/operations/journeylab.md`; admin guide (report size, C.2 sizing); tracker 297.5 and 329.x; ledger §490.
  - **Verified:** vet and the journeylab tests; `TestReconciliationReadsPastTheScreenLimit` fails without the fix and passes with it; four 8-tenant runs on a scratch copy. Scratch server and bench database stopped.
  - **Next:** the owner answers 329.6 (recommended: keep idle connections, prepare the cross-tenant sweep once, then trim unused partial indexes) and 329.8, then rerun 2,000 users.
- **2026-11-29 ask 331 ("All recommended approved & Builldall of above", on ask 323's plan) - inventory planning, phases 0-4. Done: 323.3-323.7 and 323.10-323.29, except 323.17, which is Built, not verified (the till prompt has not been clicked in a browser). Needs decision: 323.8 and 323.9. Not started, by design: 323.30** (ledger §489). Not committed, and held: every path is in the ask 331 block of `release/hold.txt`. erp-31 asked for no commit or push until 0.32.0 is deployed.
  - **Mine, new:**
    - engines:
      - planning: `planning_allocate`, `planning_demand`, `planning_forecast` (+`_adjust`, `_methods`, `_test`), `planning_kpis`, `planning_outcome`, `planning_policy` (+`_simulator`, `_test`), `planning_readiness`, `planning_review`, `planning_run` (+`_test`), `planning_safety`, `planning_season_buy` (+`_test`), `planning_settings`;
      - inventory, procurement and POS: `inventory_daily_position`, `inventory_entity_guard`, `inventory_stock_health` (+`_test`), `inventory_transfer_lanes`, `procurement_vendor_lead_time`, `procurement_open_to_buy` (+`_test`), `pos_lost_sales` (+`_test`).
    - `internal/server/handlers_inventory_planning.go` and `internal/server/pos_lost_sales.go`.
    - `db/migrations/migrations_stage323_4_inventory_planning.sql`.
    - `public/view-inventory-planning.js`.
  - **Mine, by hunk:**
    - engines: `planning.go`, `supply_proposals.go`, `inventory_request_sourcing.go` (`Cluster`, entity pairing), `inventory_rebalance.go`, `inventory_stock_requests.go`, `transactional_validation.go`, `currency.go`;
    - server: `routes.go` (12 routes: `/api/v1/planning/*` and `/api/v1/pos/lost-sales*`), `route_capabilities.go`;
    - public: `public/app.js`, `index.html` (the Planning menus), `view-pos.js`, `view-pos-extras.js` (`posAskedNotInStock`, `recordPOSAsked`), `txn-screen.css` (`.pos-asked`);
    - reports: `docs/specs/reports/report_numbers.tsv` (R2061-R2062, R3096-R3108) and the regenerated `engines/report_catalog_spec_generated.go`;
    - guides: user guide §4.6 and §7.9, admin guide §B.3.12 and its line in `admin-guide.md`, new KB article `docs/kb/module-handbooks/network-planning.md` (Help on the Planning screen; it holds the planning detail, so admin part 3 stays under 120 KiB);
    - records: tracker 323.x and the ask 331 header, ledger §489.
  - **Verified:**
    - Engine tests on custom_erp at 5490: the planning run scenarios, the forecast, safety and history tests, and the open-to-buy, season buy, simulator, lost sales and stock health tests.
    - The server tests for report numbers, routes, short codes and the manifest.
    - Guide `-WorkingTree`: walk of the Planning screens, 0 findings; on custom_erp_inspect, a Run now made 1 urgent purchase line and it showed on Proposals.
    - Scratch servers stopped.
  - **Next:**
    - The owner answers 323.8 (Finance's intercompany treatment) and D3 for 323.9.
    - Click the till's "Asked, not in stock" once in a browser (323.17).
    - Attack surface for the 12 routes: release gate G6 regenerates it at the release.
    - Guard tests: 23 of 23 pass after three fixes (`StartPlanningWorker` in `engines/worker_inventory_bld044_test.go`, six planning names in `internal/server/safe_overrides_test.go`, the 7 POST routes in `docs/security/idempotency-audit.md`). `doclint -strict` is clean; the document register was refreshed. The last two files are held too (they name held code).
    - Brain redraw not run: `internal/server/wms_store_scope.go` (ask 336, another session) is unclaimed, so `update-brain` stops; every ask 331 file is claimed.
    - When the owner says ship: remove the ask 331 block from `hold.txt`, and also the `public/shortcut-codes.json` line that erp-31 added under "ask 332 + 331" at its end (its 7 planning codes point at the held menu). The migration is additive; the nightly run and the till ask are off by default.
- **2026-11-29 ask 332 ("read and pln & Build all of above" / "I need hopping engine, best of best engine used in market" / "I need oms better than unicommerce") with ask 325 folded in - OMS hopping engine phase 1; 332.1-332.11 Done; 332.12-332.18 open (phase 2 not started, D7/D8 wait on the owner, 332.18 blocked)** (ledger §488). Shipped in 0.32.0 (b50da58, by erp-31), with two fixes the GitHub run asked for (`oms_hop.go` SQL literal → `$2`; `short_pick_hold.go` checks `schemaToTenantID`).
  - **Mine, new:** `engines/oms_hop.go`, `engines/oms_hop_test.go`, `engines/data_healer_order_route.go`, `docs/product/oms-hopping-engine-plan-2026-11-28.md`.
  - **Mine, by hunk:** `engines/sourcing.go` (`resolveAllocationPlanScoped`, `coveringFulfillmentNodeExcept`, `ORDER BY location_code`), `ship_limits.go` (`sourceScope.exclude`), `fulfillment.go` (Rejected goes to the hop; release skips lines on a live task), `orders.go` (`releaseOrderHoldWith`), `oms_backorder.go` (`backorderIDs`), `short_pick_hold.go` (`holdNotFoundTx`, `raiseNotFoundCount`, the hold-failure log), `order_changes.go` (cancel locks the order first), `order_mutations.go` (Switch facility on Released), `data_healer.go` (`ReadOnly`, `orderRouteHeal`), `oms_console.go` (`detail["route"]`), `worker_inventory_bld044_test.go` (one map line); `internal/server/handlers_operations.go` (reject reason and note), `routes.go` (`StartHopAcceptanceTimer`); `public/view-oms-steps.js`, `view-oms.js`, `view-data-healer.js`; user guide §9A (order actions, Route, Pick Reject), admin guide B.3 (Store rejects and hops), C.2.2 (order-route heal); tracker 332.12-332.18 and asks 325 and 332 (325.1-325.2 and 332.1-332.11 Done and moved to the archive); ledger §488; `release/hold.txt` (ask 332 block).
  - **Verified:** build and vet clean; 11 `TestOMSHop*` + 72 related engine tests pass (`-p 1`, worktree of c37bcd9 + these files); live hop WH02 → WH01 on a scratch server and the Pick chip, Reject reasons and Route checked in Edge; test order cancelled, scratch server stopped, worktree removed.
  - **Next:** still uncommitted and held with ask 331: `routes.go` (`StartHopAcceptanceTimer`) and its line in `worker_inventory_bld044_test.go`; they ship when 331 does. The `hop_held` order flag is set in `oms_hop.go` and the heal and read in `releaseOrderHoldWith`. `release/hold.txt`: ask 332 block removed. `docs/brain/brain.map.json`: `engines/oms_hop.go` filed under OMS.
- **2026-11-28 ask 334 ("How can i get notification in mobile once relese done?" / "telegram works") - Release and Deploy send a Telegram line to the owner's phone; 334.1 Done** (ledger §487). Not committed.
  - **Mine, new:** `release/scripts/Set-PhoneNotice.ps1`. Local only, never commit: `.local/phone-notice.json` (bot token + chat id; git-ignored).
  - **Mine, by hunk:** `release/scripts/ReleaseCommon.ps1` (`$script:GateName` in `Write-Gate`, `$script:PhoneNoticeFile`, `Get-PhoneNoticeSettings`, `Send-PhoneNotice`, header line), `Invoke-Release.ps1` (trap after the dot-source, `Stop-Release`, dry-run pass, the closing `$done` lines), `Invoke-Deploy.ps1` (`Stop-Deploy`, before the YES prompt, after DEPLOYED), `release/README.md` (folder list, § Phone notices); tracker 334.1 and the ask 334 header; ledger §487.
  - **Verified:** parse, the no-file, bad-file, wrong-token, trap and `-Test` paths, and real messages to the owner's phone (setup line, plus a `-Test` from a fresh pwsh). Settings are a file because Store-build pwsh virtualizes user-variable writes. Brain map not redrawn: `release/scripts/*` already claims the new file, and ask 333's background redraw was due.
  - **Next:** ships with the next release. The running 0.32.0 release (PID 11236) loaded the scripts before the file fix, so its end message may not come; the next click's will.
- **2026-11-29 ask 337 ("Prefix bill all changes store to store" / "It will change once I change store right in top") - OMS numbers follow the store. 337.1-337.4 Done (owner: "all recommended approved"); 337.5 Building: Guide sets OB, and any series over 16 that "26" fixes, to year "26" on app and minn ("guide change in app and minn")** (ledger §491). 337.1-337.3 shipped in 0.33.0 (c1a25a9, candidate/0.33.0).
  - **Mine, new:** `engines/oms_document_numbers_test.go`, `db/migrations/migrations_stage337_2_oms_shipping_series.sql`.
  - **Mine, by hunk:** engines `orders.go` (`SalesOrderInput.SessionStore`), `store_app_floor.go`, `custom_orders_stage148_36.go` (`SaveCustomOrder` takes `sessionStore`) and its `_test.go`, `document_numbering.go` (Manifest, ShippingPackage), `marketplace.go` (`GenerateManifest`), `shipping_package.go` (create, split; ask 336's session also edits this file); server `handlers_orders.go`, `handlers_custom_orders.go`; `public/view-admin.js` (OMS group, names, "Year in the number"); admin guide *Number series*, user guide *Make manifest*; tracker 337.x; ledger §491.
  - **Verified:** the new test, 148.36 and 76.x tests and vet, in a worktree of HEAD plus these files (`engines/putaway_split.go` from ask 336.4 did not compile mid-edit); guard tests 23 pass; migration run twice on custom_erp.
  - **Next:** Guide `act` on app and minn: read pass, then the year change with `-WriteOnly` on `/api/v1/prefix`, then read back. Scripts in the session scratchpad (`series-read.json`, `series-check.js`).
- Older §6 entries (up to the 0.32.0 release c37bcd9 on 2026-11-28) are kept verbatim, newest first, in [archive/handovers/ai-handover-2026-10-26.md](archive/handovers/ai-handover-2026-10-26.md) (moved 2026-11-12, Stage 134.9, 2026-11-14, item 186.1, 2026-11-24, items 264.2 and 265.3, and 2026-11-25, ask 265, and 2026-11-27, ask 289 (twice), and 2026-11-28, ask 327, and 2026-11-29, ask 333, so this page fits its 150-line budget).
