---
doc_id: DOC-QA-TASK-SCORECARD
title: Task scorecard - PO to GRN, scan to pay, till return
type: reference
status: draft
owner: qa-owner
approvers: [product-owner]
audience: [product, engineering, QA, implementation]
applies_to: Wholeops 0.34.0 (commit 1fb6c06) and every rerun after a screen, speed or cost change
authority: proposed-policy
confidentiality: internal
last_verified: 2026-12-02
review_by: 2027-03-02
supersedes: none
superseded_by: none
verification_scope: Guide `scorecard` suite on a local scratch copy of 0.34.0 (wholeops_erp_inspect), byRole journey, pace 0.25, at 1366x768, 683x384 (1366x768 at 200% zoom) and Guide's phone (390x664, touch); one run per size
---

# Task scorecard

One scorecard for the three tasks the [improvement roadmap](../product/wholeops-improvement-roadmap.md)
measures first (item 370.4). Rerun it before and after any change to these screens, their speed
or their cost, on the same sizes, roles and data, and compare against the baseline below.

## The three tasks

| Task | What is done | Who does it |
|---|---|---|
| PO -> GRN | Raise a purchase order, submit, approve; receive it on a GRN, verify, price, MRP, post | buyer, approver, receiver |
| Scan -> pay | Bill one unit at the till: customer, scan, cash, Complete Sale | cashier |
| Till return | Return that bill: raised at the till, then approved, received, inspected and refunded in Returns | cashier, store manager |

Guide's `journey` suite does the work, step by step on screen, with each step signed in as its own
role. The scorecard suite runs it with `{ "until": "return" }` and meters only the person's work:
the checks Guide makes after each step (registers, stock ledger, accounts), its sign-ins and
reloads, and its own API reads are left out.

## The measures

| Measure | How it is taken | Kind |
|---|---|---|
| Task time | Modelled: clicks x 1.2 s + keys x 0.28 s + app wait. Guide's own pace never enters it. | modelled |
| Unassisted completion | Guide: the task finished with no medium or high finding on its own steps (an error, a refusal, a step Guide had to finish by API). With people: a new joiner finishes from Home without help (UAT, below). | measured |
| Clicks, keys | What Guide pressed on screen. A sidebar entry, a link or a dialog button is one click. | measured |
| Visible working rows | Per grid the task used: the most rows that fit on screen at once, scrolled to the top. The first row is copied in for the count, so a short list does not limit it. A bar or footer that covers rows stops the count. | measured |
| p75 interaction | 75th percentile of the browser's Event Timing per interaction (INP's measure). An interaction the browser did not report (under 16 ms) counts as 8 ms. | measured |
| p95 server latency | 95th percentile of request sent -> first byte, for the screen's own `/api/` calls. | measured |
| Cost per completed job | Server milliseconds per job: the sum of those calls. Until 370.14 meters the server, this is the proxy. | proxy |
| Support tickets | Tickets about the task from the owner's support desk, per month. | owner |
| Reconciliation exceptions | Medium or high findings from the checks after each step: stock, accounts and registers that do not tie. | measured |

Pass criteria for every run: **zero duplicate economic effects** (the checks after each step find
one stock move, one posting and one document per action) and **zero unauthorized cross-store
effects** (the `storescope` suite, item 370.3).

## Store access: 0.34.0, 2026-12-02 (370.3)

Two stores, a Store Manager, a Cashier and a Warehouse Manager each limited to one of them.

| Result | What |
|---|---|
| Held | PO and GRN read by id (404), POS carts, transfer dispatch and receive (`STORE-0855`), store switch, stock move, till open and sale (`STORE-0850`), count and work queue (403), bill search |
| Leaked, fixed | Approving, rejecting, receiving, inspecting, booking a pickup and refunding another store's return (370.21, `STORE-0850`) |
| Leaked, open | Reading another store's return or transfer by its id (370.22, needs a decision) |
| Gap, open | A Warehouse Manager cannot do a GRN (370.23, needs a decision) |

## How to rerun

On the owner's machine, one run per size, one heavy job at a time:

```
pwsh ~/dev-tools/guide/Guide.ps1 -Suite scorecard -Roles admin -ParamsFile <params.json>
```

| Size | Params |
|---|---|
| Desktop | `{ "size": "desktop" }` - 1366x768 |
| 200% zoom | `{ "size": "zoom200" }` - 683x384, what 1366x768 shows at 200% |
| Phone | `{ "size": "phone", "device": "phone" }` - 390x664, touch |

Each run writes `scorecard-<size>.json` and one picture per screen into its Guide report folder.
`-WorkingTree` measures uncommitted work; the default measures HEAD.

## Baseline: 0.34.0, 2026-12-02

| Task | Size | Done unaided | Task time | Clicks | Keys | App wait | p75 interaction | p95 server | Server ms (calls) | Recon. exceptions |
|---|---|---|---|---|---|---|---|---|---|---|
| PO to GRN | Desktop | yes | 50.7 s | 24 | 67 | 3.1 s | 32 ms | 115 ms | 2708 (72) | 0 |
| PO to GRN | 200% zoom | yes | 50.4 s | 24 | 67 | 2.9 s | 32 ms | 97 ms | 2456 (71) | 0 |
| PO to GRN | Phone | yes | 50.2 s | 24 | 67 | 2.7 s | 32 ms | 96 ms | 2350 (71) | 0 |
| Scan to pay | Desktop | yes | 14.7 s | 6 | 25 | 0.5 s | 32 ms | 242 ms | 484 (19) | 0 |
| Scan to pay | 200% zoom | yes | 14.8 s | 6 | 25 | 0.6 s | 32 ms | 212 ms | 500 (19) | 0 |
| Scan to pay | Phone | yes | 14.9 s | 6 | 25 | 0.7 s | 40 ms | 264 ms | 678 (19) | 0 |
| Till return | Desktop | yes | 29.7 s | 20 | 16 | 1.2 s | 24 ms | 142 ms | 1001 (37) | 0 |
| Till return | 200% zoom | yes | 29.6 s | 20 | 16 | 1.1 s | 24 ms | 104 ms | 914 (35) | 0 |
| Till return | Phone | yes | 30.2 s | 20 | 16 | 1.8 s | 48 ms | 230 ms | 1464 (37) | 0 |

Rows on the first screen: how many working rows of each grid show at once, page at the top. Taller rows or a grid that starts below the first screen give 0; that is what the compact pilot (370.5) changes.

| Grid | Task | Desktop (768 px) | 200% zoom (384 px) | Phone (664 px) |
|---|---|---|---|---|
| Inbox: approvals | PO to GRN | 0 (starts 1828 px down) | 0 (starts 4735 px down) | 0 (starts 4830 px down) |
| Inbox: my work | PO to GRN | 5 | 0 (starts 392 px down) | 0 (starts 505 px down) |
| GRN: lines | PO to GRN | 0 (starts 718 px down) | 0 (starts 994 px down) | 0 (starts 1759 px down) |
| GRN: steps | PO to GRN | 7 | 0 (starts 508 px down) | 0 (starts 709 px down) |
| Home | PO to GRN | 4 | 0 (starts 691 px down) | 0 (starts 976 px down) |
| Purchase orders: list | PO to GRN | 10 | 1 | 4 |
| Purchase orders: new PO lines | PO to GRN | 2 | 0 (starts 903 px down) | 0 (starts 1583 px down) |
| POS: cart | Scan to pay | 3 | 0 (starts 788 px down) | 0 (starts 1427 px down) |
| POS: return lines | Till return | 7 | 0 (starts 501 px down) | 0 (starts 720 px down) |
| Returns: list | Till return | 6 | 0 (starts 321 px down) | 1 |

Found while measuring:

- **New Transfer at 200% zoom and on the phone (370.25):** the Add Line click timed out after 8 s and Dispatch on the screen left the transfer Approved, so Guide made, approved and dispatched the setup transfer by API. Desktop worked. The three timed tasks do not include the transfer.
- **Test customer:** the scratch copy's Cashier role predates 55.5a, so `POST /api/v1/doc/Customer` was refused (403) and the admin added the test customer. Setup only; a client set up after 55.5a lets the Cashier add one.

## What people still measure

Guide finds what a script can: it knows where every button is. Before targets are set, the owner
times one real new cashier, receiver and buyer on these three tasks (stopwatch, help needed, errors)
and keeps the support tickets per task for a month. Those numbers go in this table beside Guide's.
