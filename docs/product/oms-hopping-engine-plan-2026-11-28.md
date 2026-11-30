---
doc_id: DOC-PRODUCT-OMS-HOPPING-ENGINE-PLAN
title: OMS hopping engine plan
type: reference
status: in-review
owner: product-owner
approvers: [product-owner]
audience: [product, engineering]
applies_to: docs/micro_checklist.md items 325.1, 325.2, 332.1-332.18, 146.4.1
authority: proposed-design
confidentiality: internal
last_verified: 2026-11-28
review_by: 2027-02-26
supersedes: none
superseded_by: none
---

# OMS hopping engine plan (asks 325 and 332, 2026-11-28)

The owner asked whether an online order hops to another store when the first store has no stock,
then sent their *OMS Facility Hopping Architecture* (8 pages) and asked for "the best hopping
engine used in the market" and "an OMS better than Unicommerce, reliable and easy like it".

This plan takes the PDF's design and the patterns the big order managers share (Dynamics 365
Distributed Order Management, SAP sourcing, Sterling, Manhattan, Fluent). In all of them one
routing engine decides placement, every hop and every preview. Each decision is recorded with its
reasons. A hop is one transaction against live stock, and an order that cannot be placed goes to
a person, not to a default warehouse.

## What exists today, and what is wrong with it

- **At order placement** routing is good. The client's rule chain runs per channel: Highest ATS,
  Nearest Pincode, Lowest Workload, Oldest Stock, Split Shipment or Manual. Then the ship-from
  limits apply: online on/off, channels, daily cap, priority and distance. When no store
  qualifies, the order waits for stock (ALLOCATION_FAILED), and that queue can retry by itself.
- **On a store's reject** the code is a separate, older path with five faults:
  1. It ignores the rule chain and the ship-from limits and always picks the highest stock.
  2. When the store that rejected still shows the most stock, nothing happens. Its reservation is
     gone and no new task is made, so the order is **stranded**.
  3. When no store has the stock, it reserves at HO even though HO has none.
  4. The next store's stock is not re-checked under a lock, so two hops or a till sale can
     promise the same piece twice.
  5. Nothing records why the order moved, and nothing stops it moving back and forth.

## Decisions

| # | Decision | Recommended (built this way unless the owner says otherwise) |
|---|---|---|
| D1 | Who routes | Our OMS. This is already decided in 146.4.1 D1; the Unicommerce link serves clients who run Unicommerce. |
| D2 | A reject with no other store | The order waits for stock (On hold, "Waiting for stock"), with the existing automatic retry. Never HO. |
| D3 | How many hops | Two by default (setting). After that, a person routes it. |
| D4 | The rejecting store's stock (325.2) | "Not on shelf" and "Damaged" hold the rejected quantity out of sale and raise a count. The count releases the hold. |
| D5 | A store that never answers | An acceptance timer, off by default. The client sets the minutes, and a task not started in time hops. |
| D6 | What moves | The open quantity of the pick task. A hop follows the same rules as placement, so it splits only when the client's Split Shipment rule allows it. |
| D7 | Store opening hours | **Decided (owner, 2026-11-29, as recommended):** closed days and cut-off hours already exist (148.27); opening hours do not. Build a **Store hours** setting in the same form as Cut-off hours (`HO=10-21`); the timer counts open minutes only. |
| D8 | Store pickup (click and collect) | **Decided (owner, 2026-11-29, as recommended):** there is no pickup order type yet. Build it in phase 3; pickup orders never hop. |

## Order of work

| Phase | What | Needs the owner? |
|---|---|---|
| 1 | The hopping engine (332.1-332.11) | No. Built now. |
| 2 | A sharper engine: a weighted score and reports (332.12-332.14) | No. Built next. |
| 3 | Better than Unicommerce (332.15-332.18) | 332.15-332.17 built (asks 344, 355); 332.18 waits for accounts |

## Phase 1 - The hopping engine (built now)

**Why:** a reject must never strand an order, promise stock twice, or send it to a store that
cannot ship it.

- **332.1 One routing engine.** Placement, hop and preview run the same rule chain and ship-from
  limits. A hop also skips the stores to exclude. Ties go to the lower location code, so the
  same input always gives the same store.
- **332.2 The hop is one transaction (325.1).** Rejecting a task releases its stock, picks the
  next store through 332.1, re-checks that store's stock under a lock and reserves it. If the
  stock went meanwhile, the next store is tried. The order row is locked, so a cancel and a hop
  cannot cross. If no store has the stock, the order waits for stock (D2).
- **332.3 No ping-pong.** Every store that rejected the order is skipped. After the maximum
  number of hops (D3) the order waits on hold for a person, not for the timer. A master switch
  and a per-channel list send hops to a person instead. The automatic retry skips stores that
  rejected the order and never touches an order waiting for a person; a person's Retry may
  choose any store.
- **332.4 Reject reasons and the stock hold (325.2).** Reject asks why: Not on shelf, Damaged,
  No staff, Store closed or Other. The first two hold the quantity and raise a count (D4).
- **332.5 The moved task starts clean.** The new task keeps the order's owner and carries only
  the open quantity, with nothing picked, no pieces named and no bins held. As today, a
  dispatched, rejected or cancelled task cannot be rejected; a picked or packed one still can,
  and its store puts the pieces back.
- **332.6 Acceptance timer (D5).** A task still Pending after the set minutes is rejected as
  "Not accepted in time" and hops. Off by default.
- **332.7 Move to a store.** The order screen's existing **Switch facility** works on an order
  already sent to pick: it moves the open pick tasks to the chosen store, with the same locked
  re-check and the move recorded. Today it is refused once the order is released. Reallocate
  stays closed there, because rejecting the task is the re-plan. The store's own staff can
  reject a task but cannot pick where it goes.
- **332.8 Route on the order screen.** Each hop (from, to, why, who, when), and where the order
  would go if rejected now, with each store's reason for being passed over.
- **332.9 Back to pick by itself.** Release to fulfilment skips lines already on an open task.
  An order that hopped to "waiting for stock" goes back to pick when its stock arrives.
- **332.10 Heal.** Orders the old reject stranded are listed under Settings › Data Healer and
  moved to "waiting for stock".
- **332.11 Guides and tests.** Engine tests cover: the rejecting store is skipped, a store
  showing stock it does not have, no store, the hop limit, ping-pong, a till sale against a hop
  for one piece, cancel against hop, the timer, a move by a person, a split order and the heal.

**Done when** every case above passes in an engine test and a reject on the Pick screen shows
where the order went.

## Phase 2 - A sharper engine (no owner input)

Real distance (kilometres from the PIN master) is already built (146.4.4), so it is not repeated.

- **332.12 Best score.** A new strategy that scores each store on distance, stock depth,
  workload and split, with weights per client. This is the cost model of Dynamics 365 and
  Fluent.
- **332.13 Hop report.** Rejects and hops per store, by reason; time to accept; orders waiting.
- **332.14 Store scorecard.** Each store's reject rate feeds its priority. A store that rejects
  often drops down the list until it improves.

## Phase 3 - Better than Unicommerce

Unicommerce's strength is that a store team needs one screen and one decision. Ours must match
that and add what it lacks: one stock count with POS, one ledger, and holds that a count clears.

Already built, so not repeated: the order promise with store cut-offs and closed days (148.27,
`GET /api/v1/oms/promise`), and per-listing stock sync with the listings pull (146.4.5).

- **332.15 Store opening hours** (D7, built in ask 355). The acceptance timer counts open minutes only.
- **332.16 Store pickup and ship-to-store** (D8, built in ask 355). A pickup order names its store, ships
  to that store's address, goes there first, never hops, and is handed over with a 6-digit code or a
  checked ID (OMS › Store pickup).
- **332.17 Default return store per channel** (UC row 56).
- **332.18 Hops reach the channel.** Shopify `fulfillmentOrderMove` and the Unicommerce facility
  switch are blocked: they need a test store and Unicommerce's API documents (146.4.1).

## Not adopted

| Idea | Why not |
|---|---|
| A separate routing service, outbox and queue (PDF §5) | Routing runs in the order's own transaction. That is safer and lighter. A worker is needed only for channel calls (332.18). |
| A decision table (PDF §2) | The record sits on the task and in the audit log. A new table adds weight for nothing. |
| Shadow mode against Unicommerce | It needs the Unicommerce link first (146.4.1). |

## Guardrails

- No migration. The hop record is stored on the task.
- New settings are off, or keep today's behaviour, except D2-D4, which fix bugs.
- No new route. A reject takes its reason on the existing task route; a move uses Switch facility.
- Engine tests only for what changed (`go test -p 1 -run TestOMSHop ./engines/`).
