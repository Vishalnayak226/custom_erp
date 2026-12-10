---
doc_id: DOC-PRODUCT-SMARTER-ERP-PLAN
title: Smarter ERP plan
type: reference
status: approved
owner: product-owner
approvers: [product-owner]
audience: [product, engineering]
applies_to: docs/micro_checklist.md items 496.4, 496.6-496.12
authority: proposed-design
confidentiality: internal
last_verified: 2026-12-09
review_by: 2027-03-09
supersedes: none
superseded_by: none
---

# Smarter ERP plan (ask 496, 2026-12-09)

The owner asked for three test passes until the ERP is rock solid, and then for a plan to make
it smarter ("think out of box"). This is that plan. **The owner approved it on 2026-12-09: "All recommended approved"**
(D1-D5 as recommended below). The three passes come first; then the phases are built in order,
as items 496.6 (Phase 1) to 496.12 (Phase 6); Phase 3 is two items.

**What "smarter" means here.** The [vision](vision.md) promises fewer operational errors and
less reconciliation. So a smart feature must do one of three things: catch a mistake before it
is saved, tell a person what needs them today, or prepare the next document so they only check
it. It suggests, warns or drafts. A person still confirms anything that moves money or stock,
unless the client switches on an automatic step that can be undone (as bank auto-posting does).
Every feature has a client switch, because some clients will not want it (the owner's rule for
till suggestions, ask 346.14).

## What is already smart

Built and shipped, so the plan builds on these and never rebuilds them:

| Area | What it does today | Where |
|---|---|---|
| Purchase | Last rate on each PO line, red above the vendor's last rate by more than 5% | `engines/procurement_last_rate.go` |
| Purchase | A vendor bill number used twice is refused | `checkDuplicateVendorInvoice`, `engines/grn_steps.go` |
| Purchase | Vendor scorecard and rate history on the form | `engines/vendor_scorecard.go`, `public/view-purchase-trust.js` |
| Planning | Cleaned demand, back-tested forecast per cluster, events and launches | `engines/planning_*.go` (ask 323) |
| Planning | Reorder and MRP suggestions become proposals; approving makes a Draft PO, transfer or production order | `engines/supply_proposals.go` |
| Planning | Stock rebalancing between locations | `engines/inventory_rebalance.go` |
| Till | Lists match as the cashier types; selling below cost is caught | `engines/pos_suggestions.go`, `engines/pos_below_cost.go` |
| Orders | Best Score store choice, store scorecard, risk hold for suspect orders | `engines/oms_best_score.go`, `oms_store_scorecard.go`, `oms_risk_hold.go` |
| Finance | Bank lines post themselves (exact match, own transfers), part matching | `engines/finance_bank_autopost.go`, `bank_part_match.go` |
| CRM | Pulse numbers, lapsed high spenders, journeys, segments | `engines/crm_insights.go`, `crm_journeys.go` |
| Products | HSN suggested from the item name; content drafted from the item's own data (offline); AI photos with the client's own key | `engines/hsn_suggest.go`, `pim_content_assist.go`, `pim_ai_photos.go` |
| Setup | Import columns recognised and remembered; text boxes suggest the list they name | `engines/import_column_match.go`, `doctype_field_suggest.go` |
| Reports | Ask reads a question into a report; the client teaches it words | `engines/report_ask_words.go` |
| Reports | Scheduled reports; Daily Business Summary (R9012); stock ageing (R3081, R9019) | `engines/scheduled_reports.go` |
| Work | One task inbox: approvals, order-desk exceptions, catalog tasks | `public/view-inbox.js` |

## Decisions for the owner

Each has a recommended answer; the owner approved all of them as recommended on 2026-12-09.

- **D1. Outside AI for words and questions.** Today product text is drafted offline only (the
  owner's decision of 2026-08-06), while AI photos already use the client's own OpenRouter key.
  *Recommended:* allow the client's own key for words too (Phase 6), off by default, the same
  way AI photos work. Nothing leaves the ERP until the client switches it on.
- **D2. Suggest, never act alone on money or stock.** *Recommended:* yes. An automatic step is
  allowed only when the client switches it on and it can be undone.
- **D3. Where "what needs me today" lives.** *Recommended:* in the existing task inbox, as new
  queues, not a new home page (one page, one job).
- **D4. How the owner hears about the day.** *Recommended:* the scheduled-report channel first
  (email of the Daily Business Summary plus the day's exceptions); WhatsApp once the client's
  messaging provider is set.
- **D5. Order.** *Recommended:* the phases below, in this order; each ships on its own.

## Order and phases

### Phase 1 - Catch the mistake before it is saved (size M)

One shared check in `ValidateDocument`, so every screen and the API get it at once: a value far
from its own history is a warning with the reason, never a refusal. *"Qty 500 - this vendor's
last 10 POs for this item were 20 to 60. Save anyway?"*

- quantity or rate on a PO, GRN, transfer or B2B invoice beyond a band around the same item's
  (and party's) recent history;
- the same vendor and amount on two expenses or bills within 7 days (a bill number used twice is
  already refused);
- a till discount far above what that cashier or store usually gives;
- a journal line to an account that user has never posted to.

Reuses the last-rate and below-cost checks for their bands. Client switch and band width in
Settings. Verified by engine tests per case and a Guide suite that saves each one.

### Phase 2 - Tell each person what needs them today (size M)

New queues in the task inbox, each row opening the screen that acts on it:

- GRNs waiting for QC or put-away more than a day;
- a top seller out of stock at a store while another store holds it (from the rebalance engine);
- POs past their expected date; approvals waiting more than 2 days;
- bank lines left unmatched after auto-posting; tills not closed last night;
- stock below zero anywhere.

Each queue follows the person's role and stores. Verified by a Guide suite that makes one case
of each and finds it in the right person's inbox only.

### Phase 3 - Drafts from what the ERP already knows (size M)

- **Aged stock to markdown:** items past an age (from the stock ageing reports) with weak sales
  become a Draft markdown plan the merchandiser edits and schedules. Today ageing and markdown
  plans exist but are not linked.
- **"Like last time":** on a PO, vendor bill or B2B invoice, one button copies the last document
  for the same party (lines, terms, store) as a new draft.
- Reorder and rebalance already draft POs and transfers; this phase adds no second way.

### Phase 4 - Sell smarter at the till (size M)

- **Often bought together:** pairs of items on the same paid bills, worked out nightly per store
  group, shown as two or three chips when an item is scanned.
- **Know the customer:** the till already finds the customer by phone for price, offers and
  points; it also shows their last three bills and favourite category, so the cashier can say
  "the earrings you liked came in another colour".

Both behind the till-suggestions switch, and the extra lookups load after the bill, never in its
way.

### Phase 5 - Explain the numbers (size S)

- **The owner's day:** each morning the Daily Business Summary plus what changed: each store's
  sales against the same weekday of the last four weeks, flagged when far off, and Phase 2's
  counts.
- **Why:** a dashboard tile that moved opens the rows behind the move.

### Phase 6 - Ask anything (size L, needs D1)

When Ask's own rules cannot read a question, and the client has switched it on with their own
key, the AI picks one catalog report and its filters. The report then runs as the user, so
permissions and store limits hold, and the AI never sees data the user could not.

## How each phase is proven

Every phase follows the same Done bar as ask 496: engine tests for the business rules, a Guide
suite that drives it through the screens, the user and admin guides updated, and three clean
passes before it ships.
