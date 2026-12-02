---
doc_id: DOC-PROD-WHOLEOPS-IMPROVEMENT
title: Wholeops improvement roadmap
type: reference
status: draft
owner: product-owner
approvers: [product-owner, engineering-owner, operations-owner]
audience: [product, engineering, operations, implementation, finance, qa]
applies_to: Wholeops 0.33.0 and proposed improvements
authority: proposed-policy
confidentiality: internal
last_verified: 2026-11-29
review_by: 2027-02-27
supersedes: none
superseded_by: none
verification_scope: source review and recorded release and load evidence
---

# Wholeops improvement roadmap

Make routine work quick enough for the floor, clear enough for a new joiner, and traceable enough for a financial close. Let customers adapt their workflows and hire developers without forking the ERP. Keep the Go/PostgreSQL architecture and lean browser shell. Reuse the [product roadmap](roadmap.md), [module checklist](../micro_checklist.md), and [operating budgets](../qa/perf-budgets.json) for ownership and release gates.

## Fix transaction recovery first

- **POS bill cancellation.** A return created by the cancellation can cause its own retry to fail the prior-return check. Persist or look up the original command and resume from the last completed step. Stop and resume after return creation, inspection, refund and final bill update. Expect one return, one refund, one audit trail and reconciled tender, tax and stock. This is a source finding awaiting runtime confirmation. [Cancellation engine](../../engines/pos_bill_cancel.go)
- **Duplicate-bin Heal.** The new rule makes bin codes unique per business. The held Heal moves historical carton/pallet rows by matching bin, item and condition to stock at the destination store. For shared codes, preview attribution and hold ambiguous rows for a physical check. Reconcile quantities by store, lot, owner and carton before and after. Test both stores carrying the same item and condition. This is a source finding from `engines/data_healer_bin_code.go` awaiting runtime confirmation. [Build record](../project_ledger.md)
- **Prove each fix where it ships.** Release records put the new bin rule in 0.33.0 and the broader OMS/WMS action guards and legacy-bin Heal in the working tree. Verify the candidate with two stores and restricted roles, including normal work in the user's own store. Continue item 348.4 for consistent report, export and Ask visibility. [Release handover](../ai_handover.md#6-version-control)

## Broad improvement opportunities

| Area | What to improve | How we know it helped |
|---|---|---|
| Screen space | One page, one job. Default to a compact list with one heading and a single action/filter row. Freeze key columns or totals only when helpful. Put secondary fields behind Details. Let roles save visible columns, filters and density. | Compare visible rows and fields before/after at 1366×768. Verify 390 px and 200% zoom. Localize horizontal scroll to grids that need it. |
| Navigation and daily UX | Keep role Home focused on assigned actions with reason, age and next step. Reuse sidebar, shortcuts and saved views. Restore filters, selection and scroll on Back. Jump from the source document to the exact related row or correction. | A new cashier, receiver and buyer finish their first tasks from Home. Record time, clicks, errors and help needed. |
| Fast data entry | Design separate keyboard/scanner and touch layouts for the till and warehouse. Use the same lookup for name, code, barcode and aliases. Carry typed input into quick-create and return to the original draft. Show effect and reason beside consequential actions. | Scan → pay, PO → GRN, and order → pack work with keyboard, scanner and supported phone. Check focus, readable errors and target sizes against relevant [WCAG 2.2](https://www.w3.org/TR/WCAG22/) criteria. |
| Transaction confidence | Use the same saved, pending, posted, failed and outcome-unknown states across modules. Link stock, value, approvals and provider evidence to their source. Give users one place to resume or resolve an exception with the original reference. | Interrupt a real workflow at every durable step. Retrying preserves prior work and every final balance ties. |
| Admin setup | Extend guided setup and the Setup Workbook with role-specific starting profiles. Preview dependencies, permissions, number series, tax/GL mappings and a sample transaction. Show where a setting came from, what it affects and who changed it. Add admin-side effective access preview. | A new admin takes a blank client to its first valid purchase, receipt and sale without a developer. Reapplying the workbook does not duplicate records. |
| Data and migration | Standardize import preview, identity matching, per-row correction, resumable work and import results. Reuse Data Healer for old records with a decision or reconciliation step where facts are ambiguous. | Resume a partially committed import from a saved checkpoint. Reconcile the complete result and verify permission scope. |
| Whole business | Keep one connected test organization for buying, receiving, transfers, POS, OMS, returns, PIM, production, payroll and finance. Carry partial receipts, replenishment exceptions, bank confirmations and controlled reversals into close. | Stock, subledgers and GL agree. Record real roles, device/provider acceptance, and separate Account Head and CA reviews where applicable. |
| Faster browser | Keep screens lazy, use small first responses and server-side search before paging. Batch lookups, cancel obsolete reads, defer images and heavy details, and reuse same-session static data with scope-aware revalidation. | Compare cold/warm journeys on weak links and phones. Track compressed bytes per task, time to first useful screen, and p75 LCP/INP/CLS alongside task completion. [Web Vitals](https://web.dev/articles/vitals) |
| Faster, cheaper server | Finish PostgreSQL planning work under 329.6 and reconciliation beyond current report limits under 329.8. Meter query planning, execution, locks and job backlog separately. Reserve capacity for till/stock writes during imports, reports and add-on jobs. | The eight-tenant laptop run passed at 200 users and failed at 480 and 2,000. Repeat an identical mix before claiming an improvement. Track monthly cost per active tenant, cost per 1,000 completed transactions, and DB/media, backup and support growth. [Load evidence](../qa/journeylab/load-20261128-220940.md) |
| Easier to operate | Give admins a system-health page with actionable failures, named owners, backup age, restore evidence and connector status. Use per-tenant usage and cost before buying capacity. Rehearse staged rollout, alert delivery and restore to a chosen point. | A second operator can act from the runbook, recover the supported environment and reconcile it within the agreed recovery targets. |
| Core developer workflow | Provide a one-command synthetic sandbox and small fixtures for retail, warehouse, OMS and finance. Generate an index linking screen → route → policy → business command → test. Reuse the existing session board, ready check and release guards. | A new developer finds a command, adds a regression and gets a reviewable isolated check without shared client data. |

## Make customer add-ons easy to build and safe to run

Wholeops already has custom metadata, scoped APIs, webhooks and a small Extension SDK. Start with three levels. **Configure** using supported custom fields, settings, views and templates. **Connect** through versioned APIs and durable post-commit events. **Extend a screen** through approved placements such as a read-only order panel or record action, rendered by the ERP or opened at the partner's separate origin. Keep partner code outside the ERP process and shell. [SDK](../../extension-sdk/README.md) · [Public API](../api/public-api-v1.md)

- **Hand off a standalone starter kit.** Include an OpenAPI slice, event schemas, seeded sandbox, sample connector, test credentials, contract tests and a compatibility guide. The partner receives access only to a sandbox and the granted customer scope.
- **Give admins one install screen.** A versioned manifest declares required modules, routes/placements, read/write permissions, store access, event subscriptions and compatibility. Show the permission difference on upgrade. Provide test install, approval, pause, revoke, rollback and data export/retention controls.
- **Protect the transaction path.** Use existing durable webhook delivery for post-commit events. Specify event identity, revision, redacted payloads, retries and safe replay. Route permitted writes through the core commands and their approvals. Prefer declarative local checks for mandatory validation. Any critical-path remote hook needs an explicit timeout and failure policy. Use common event metadata as a reference. [CloudEvents](https://cloudevents.io/)
- **Prove one real add-on.** Let a partner add a packaging-inspection note to a GRN. A posted-receipt event creates one partner record, the GRN shows its status, and any write uses a scoped command. Check replay, partner outage, revocation, a core upgrade and rollback. The warehouse can still receive goods during a partner outage. Expand placements only after this handoff works.

## Build order and scorecard

1. Close the two recovery findings and verify the held store-scope work on the release candidate. Pilot the compact screen pattern on **POS, GRN and Returns** and measure the current tasks before changing layouts.
2. Reuse the proven patterns across modules. In parallel, simplify blank-client setup and finish the measured database and operational recovery work. Use the current role-based journey to prove new money and stock paths before customer expansion.
3. Publish the sandbox and one add-on example for a real partner after compatibility and permission checks. Add further extension points when customer work justifies them.

Keep one scorecard for **task time, unassisted completion, clicks, visible working rows, p75 interaction, p95 server latency, cost per completed job, support tickets, and reconciliation exceptions**; it and the 0.34.0 baseline are in the [task scorecard](../qa/task-scorecard.md). Agree targets against the baseline and use the same devices, roles and data mixes on each rerun. Zero duplicate economic effects and zero unauthorized cross-store effects are pass criteria for the tested cases. This document proposes work. Implementation stays in the module checklist.
