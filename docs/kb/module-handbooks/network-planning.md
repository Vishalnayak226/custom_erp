---
doc_id: DOC-0480F9ED25
title: Network planning
section: Module Handbooks
order: 22
summary: What each store and warehouse needs and where it comes from - the planning run, its proposals, readiness, policies, events, overrides, open-to-buy and the planning reports.
audience: planner, buyer, store manager, admin
last_verified: 2026-11-29
type: procedure
status: draft
owner: documentation-maintainer
approvers: [documentation-maintainer, documentation-maintainer]
applies_to: source documentation; scoped release acceptance required
authority: canonical
confidentiality: internal
review_by: 2027-02-27
supersedes: none
superseded_by: none
verification_scope: metadata and lifecycle classification; domain acceptance pending
screens: [inventory-planning]
screen_sections: [inventory-planning=work-the-proposals]
topic_type: how-to
module: inventory
task: Plan what each location needs and approve it
prerequisites: Supply Proposal read access (update access to run, review or exclude); planning settings set by an administrator (Admin Guide §B.3.12)
failure_behavior: A line refused at approval has moved since it was planned; review it or run again.
---

# Network planning

The planning run works out, for every store and warehouse in one legal entity, what stock each needs and where it should come from: another location that can spare it, or a purchase. Nothing is ordered until a person approves a line. The run never moves stock between legal entities.

## Run the plan

**Inventory › Planning** opens on Home: **To review**, **Urgent**, **Held** and **Last run**. Each tile opens its page.

**Run now** plans every location at once. An administrator can also turn on the nightly run (Admin Guide §B.3.12). Supply Proposals, rebalancing and stock requests use the same calculation, so they agree with the plan.

The run moves stock before it buys. A location that can spare stock above its display floor and its own needs gives it to a location that needs it, if both are in the same legal entity and the stock arrives in time. Otherwise the warehouse sends it, or the line becomes a purchase. Each donor piece is used once. Dead stock is never moved; it goes on the exit list.

**Planning Runs** lists each run: when, by whom (*Nightly* for the night run), the transfers and purchases proposed, how many were urgent, the locations held and the exceptions. **Details** shows each exception, such as a vendor below its minimum order value. Its **Allocator gap** is the pieces the run bought that another choice of donors, under the same rules, could have moved from stock. 0 is normal.

## Work the proposals

**Planning Proposals** opens on **Open**. Switch to **Approved**, **Done**, **Rejected**, **Excluded** or **All**, type a location, or tick **Urgent**.

1. Read **For** (the location that needs the stock), **From** (the sending location, or **Buy** and the vendor) and **Qty**. *now N* means the latest run asks for a different quantity.
2. Click **Why** to see how the run got there: stock on hand, coming and late, the position, sales a day, lead time, safety stock, the service target, the policy and the level it came from, and the need split into customer orders, display floor and policy target.
3. Click **Review** to change one line: a new **Quantity** with a **Reason**, **Pin** to keep the line in the next run, or **Exclude until** a date with a **Reason**.
4. Tick lines and click **Approve**. Each receiving location gets one stock request, with one transfer per sending location, and each vendor gets one Draft purchase order.
5. Tick lines and click **Reject** to drop them, with a reason.

A line is refused at approval when its stock has moved since it was planned or reviewed. The refused lines are listed with the reason: review them or run again. Approving the same line twice makes one order, not two.

## Readiness

Before the plan uses a location, it checks for:

- no legal entity;
- a stock book and stock ledger that differ;
- serials that do not match on hand, when one tag marks one piece;
- negative stock;
- an old Unicommerce stock feed;
- an open transfer between two legal entities.

A location or item with an issue is held and listed on **Planning Readiness**. Fix the cause, or click **Exclude** with a reason to plan without that check; **Clear** brings the check back. Exclusions are audited.

## Policies

**Planning Policies** say how a group of items is planned. A policy's type is *Min-max*, *Reorder point*, *One-for-one*, *Order only*, *Launch* or *Manual/exit*. It also holds lead and review days, safety stock (*Typed* or *Computed*), service and fill-rate targets, and slow and dead days.

A policy applies to every item, a legal entity, a category, a product family (design), a store cluster or one location. The most specific active policy wins. A store × item **Reorder Point Config** still overrides a policy's lead time, safety stock and order limits.

**Service from cost.** A policy with no service target, but with a **holding cost %** (a year) and a **shortage cost** (rupees a piece), gets its target from those two and the item's standard cost: 1 − (daily holding cost × review days ÷ shortage cost), kept between 50% and 99.9%. Without both costs, the *service target* setting applies. **Why** shows which one was used.

## Events and forecast overrides

**Planning Events** raise or lower the forecast between a start date and an end date by an uplift %, for a sale or a festival. Event days are left out of what the forecast learns from.

**Forecast Overrides** set one item's forecast at one location, either as a daily rate or as a change %, never both, and always with a reason. The most specific override wins.

## How the forecast is made

The forecast learns from daily sales, returns and cancels, kept apart. A day the item was out of stock counts as unknown, not as zero sales. A day selling far above normal is left out.

Several forecasting methods are tested on past weeks against *seasonal naive* (repeat the last season), and a method is used only where it does better. A new item (*Launch*) is forecast from a similar item or its family, on the launch ramp. Safety stock is computed only where a policy says *Computed*; a typed figure stays as typed.

## Open-to-buy

A buy is checked against an **Approved Budget** that has an **item category**, a period that covers today and, if you want, a **legal entity** (blank covers every entity). The budget is reduced by the open value of POs created in its period, not counting Cancelled or Rejected POs or closed quantities.

Planned buys are ranked: customer orders first, then the display floor, then forecast, with the least cover first. Once a line does not fit, every line after it is cut too. Only the *Open-to-buy: buyer role* or an administrator can approve a cut line. A buy whose category has no budget is not checked. The **Open-to-buy** report shows each budget and its lines.

## Season buy and policy simulator

The **Season buy** report gives a one-time buy for a season (90 days unless you type another number). For each forecast item it uses the margin, what an unsold piece fetches after the season and the forecast spread, then takes off the stock already there.

The **Policy simulator** report replays one item's daily sales at one location (180 days unless you type another number) under the policy in force and under a candidate you type in: type, min, max, review days, lead days, safety stock or service %. It compares fill rate, stock-out days, average stock and orders. Neither report changes anything.

## Lost sales at the till

A store that records **Asked, not in stock** (Admin Guide §B.3.12) shows it for an item the till cannot sell. The cashier types how many the customer wanted; if the item has a substitute, the cashier can sell that instead. Nothing is sold or taken from stock. Each ask counts as demand in the next run, and the **Lost sales at the till** report lists them by store and item.

## Daily stock history

Each night saves each location's stock for the day. **Rebuild history** on **Planning Runs** fills earlier days from the stock ledger, back as far as *history kept for forecasts*. It skips any item whose ledger total does not match its book, and never overwrites a day that already exists.

## Planning reports

Under **Reports** (Inventory, unless marked):

- **Demand forecast**, **Forecast accuracy (back-test)**, **Forecast overrides vs the model**.
- **Safety stock check**: each safety stock and the service it gives.
- **Stock health and exit list**, **Piece age**: slow and old stock, and what to move out.
- **Planning KPIs**, **Planning runs**, **Redistribution outcome**: stockout days, orders on time, days of cover, approval and override rates; each run; how much of each transfer sold.
- **Vendor lead time, measured** (Procurement) and **Transfer lanes**: measured lead times.
- **Open-to-buy** (Procurement), **Season buy**, **Policy simulator**, **Lost sales at the till**.
