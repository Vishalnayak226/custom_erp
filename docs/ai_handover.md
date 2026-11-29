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
- **2026-11-28 ask 329 ("Do all in this laptop and same server" / "But test it out") - many tenants on one server, tested on this laptop. 329.1, .2, .4, .5, .7 Done. 329.3: 8 tenants pass at 200 users, fail at 480 and 2,000 on query planning (52 database ms a request, 42 of it planning). 329.6 and 329.8 need the owner's decision** (ledger §490). Not committed; erp-31 asked for no commit or push until 0.32.0 is deployed.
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
    - guides: user guide §4.6 and §7.9, admin guide §B.3.12;
    - records: tracker 323.x and the ask 331 header, ledger §489.
  - **Verified:**
    - Engine tests on custom_erp at 5490: the planning run scenarios, the forecast, safety and history tests, and the open-to-buy, season buy, simulator, lost sales and stock health tests.
    - The server tests for report numbers, routes, short codes and the manifest.
    - Guide `-WorkingTree`: walk of the Planning screens, 0 findings; on custom_erp_inspect, a Run now made 1 urgent purchase line and it showed on Proposals.
    - Scratch servers stopped.
  - **Next:**
    - The owner answers 323.8 (Finance's intercompany treatment) and D3 for 323.9.
    - Click the till's "Asked, not in stock" once in a browser (323.17).
    - Run the generators: graphify, brain, docs, and the attack surface for the 12 routes.
    - When the owner says ship: remove the ask 331 block from `hold.txt`. The migration is additive; the nightly run and the till ask are off by default.
- **2026-11-29 ask 332 ("read and pln & Build all of above" / "I need hopping engine, best of best engine used in market" / "I need oms better than unicommerce") with ask 325 folded in - OMS hopping engine phase 1; 332.1-332.11 Done; 332.12-332.18 open (phase 2 not started, D7/D8 wait on the owner, 332.18 blocked)** (ledger §488). Not committed: erp-31 asked for no commit or push to main until 0.32.0 is deployed.
  - **Mine, new:** `engines/oms_hop.go`, `engines/oms_hop_test.go`, `engines/data_healer_order_route.go`, `docs/product/oms-hopping-engine-plan-2026-11-28.md`.
  - **Mine, by hunk:** `engines/sourcing.go` (`resolveAllocationPlanScoped`, `coveringFulfillmentNodeExcept`, `ORDER BY location_code`), `ship_limits.go` (`sourceScope.exclude`), `fulfillment.go` (Rejected goes to the hop; release skips lines on a live task), `orders.go` (`releaseOrderHoldWith`), `oms_backorder.go` (`backorderIDs`), `short_pick_hold.go` (`holdNotFoundTx`, `raiseNotFoundCount`, the hold-failure log), `order_changes.go` (cancel locks the order first), `order_mutations.go` (Switch facility on Released), `data_healer.go` (`ReadOnly`, `orderRouteHeal`), `oms_console.go` (`detail["route"]`), `worker_inventory_bld044_test.go` (one map line); `internal/server/handlers_operations.go` (reject reason and note), `routes.go` (`StartHopAcceptanceTimer`); `public/view-oms-steps.js`, `view-oms.js`, `view-data-healer.js`; user guide §9A (order actions, Route, Pick Reject), admin guide B.3 (Store rejects and hops), C.2.2 (order-route heal); tracker 332.12-332.18 and asks 325 and 332 (325.1-325.2 and 332.1-332.11 Done and moved to the archive); ledger §488; `release/hold.txt` (ask 332 block).
  - **Verified:** build and vet clean; 11 `TestOMSHop*` + 72 related engine tests pass (`-p 1`, worktree of c37bcd9 + these files); live hop WH02 → WH01 on a scratch server and the Pick chip, Reject reasons and Route checked in Edge; test order cancelled, scratch server stopped, worktree removed.
  - **Next:** commit the files above once erp-31 says 0.32.0 is deployed (shared files by hunk). The `hop_held` order flag is set in `oms_hop.go` and the heal and read in `releaseOrderHoldWith`. `release/hold.txt`: ask 332 block removed. `docs/brain/brain.map.json`: `engines/oms_hop.go` filed under OMS.
- **2026-11-28 ask 334 ("How can i get notification in mobile once relese done?" / "telegram works") - Release and Deploy send a Telegram line to the owner's phone; 334.1 Done** (ledger §487). Not committed.
  - **Mine, new:** `release/scripts/Set-PhoneNotice.ps1`. Local only, never commit: `.local/phone-notice.json` (bot token + chat id; git-ignored).
  - **Mine, by hunk:** `release/scripts/ReleaseCommon.ps1` (`$script:GateName` in `Write-Gate`, `$script:PhoneNoticeFile`, `Get-PhoneNoticeSettings`, `Send-PhoneNotice`, header line), `Invoke-Release.ps1` (trap after the dot-source, `Stop-Release`, dry-run pass, the closing `$done` lines), `Invoke-Deploy.ps1` (`Stop-Deploy`, before the YES prompt, after DEPLOYED), `release/README.md` (folder list, § Phone notices); tracker 334.1 and the ask 334 header; ledger §487.
  - **Verified:** parse, the no-file, bad-file, wrong-token, trap and `-Test` paths, and real messages to the owner's phone (setup line, plus a `-Test` from a fresh pwsh). Settings are a file because Store-build pwsh virtualizes user-variable writes. Brain map not redrawn: `release/scripts/*` already claims the new file, and ask 333's background redraw was due.
  - **Next:** ships with the next release. The running 0.32.0 release (PID 11236) loaded the scripts before the file fix, so its end message may not come; the next click's will.
- Older §6 entries (up to the 0.32.0 release c37bcd9 on 2026-11-28) are kept verbatim, newest first, in [archive/handovers/ai-handover-2026-10-26.md](archive/handovers/ai-handover-2026-10-26.md) (moved 2026-11-12, Stage 134.9, 2026-11-14, item 186.1, 2026-11-24, items 264.2 and 265.3, and 2026-11-25, ask 265, and 2026-11-27, ask 289 (twice), and 2026-11-28, ask 327, and 2026-11-29, ask 333, so this page fits its 150-line budget).
