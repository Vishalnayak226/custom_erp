---
doc_id: DOC-78F8FF850A-10
title: User Guide: Manufacturing and supply planning
type: procedure
status: draft
owner: documentation-maintainer
approvers: [documentation-maintainer, documentation-maintainer]
audience: [maintainers, documentation-maintainer]
applies_to: source documentation; scoped release acceptance required
authority: transition-copy
confidentiality: internal
last_verified: 2026-12-01
review_by: 2026-12-31
supersedes: none
superseded_by: none
verification_scope: metadata and lifecycle classification; domain acceptance pending
---

# User Guide: Manufacturing and supply planning

Continues [Part 8: Finance, service, CRM, people and approvals](user-guide-finance-crm-and-approvals.md) of the [User Guide](user-guide.md).

## 9F. Manufacturing and supply planning

### 9F.1 Supply proposals — what to buy, move or make (Stage 73.2.18)

**Manufacturing → Supply Proposals.** The planner's list of what a location needs, and the place to turn it into orders.

1. Choose the **Location** and **Propose from**: **Reorder points** (every stock item below its reorder point: how fast it sells × lead time + safety stock — an item's own *Reorder Point Config* wins over the lead time and safety stock on the screen) or **MRP** (manufactured items below their reorder point, and the raw materials their BOM would be short of). Click **Generate proposals**. Running it again refreshes the open proposals instead of adding duplicates. An item's *Reorder Point Config* may also set **Min Order Qty**, **Max Stock Qty** and **Order Multiple**: the suggestion orders up to the maximum, rounds up to the multiple and is never below the minimum; empty means as before.
2. Each row shows the item, where the need came from, what is available (under it, short labels for stock already coming - *+N PO*, *+N transit*, *+N inward* - and *-N waiting* for back orders; a PO already covering the shortfall stops a new proposal), what is needed, the **suggested** quantity and an editable **Quantity**.
3. Tick the rows to supply together and choose how:
   - **Purchase order** — pick the **Vendor**; one Draft PO is created for all the ticked items, priced at their cost (moving average, else the item's standard cost — check the prices before submitting).
   - **Transfer from another location** — pick **From location**; one Draft stock transfer is created. Leave it empty (*As proposed*) to take each item from the store its proposal names: one Draft transfer per store.
   - **Production order** — one Draft production order per ticked item, on its active BOM (an item without a BOM is refused).
   Click **Approve selected**. The message names the documents; open them on Purchase Orders, Inventory → Stock Movement or Manufacturing → Production Orders to review and submit as usual. Approve one location at a time.
4. Rows you will not act on: tick them and **Reject selected** with a reason (in **Note / reason**, or asked for).
5. **Show** switches between open, converted, rejected and all proposals. A converted proposal shows the document it became, who decided and when; that document shows the proposals it came from. A proposal is converted once — approving it again is refused.

**How fast it sells** is the location's average units a day over the last 30 days: paid till bills plus posted sales invoices from that location, less goods returned against those invoices (item 273.5). Returns of till bills are not taken off. Reorder points, MRP and moving stock between stores all use this figure.

Choose **Back orders** in **Propose from** to send the order lines still waiting for stock to buying: one proposal per item for what is not already in stock, inward, on a PO or in transit. Approve them as a Draft PO as usual; nothing is raised on its own. The list itself is **Back orders** under Reports (Procurement), by item and location with the oldest wait (Stage 146.4.3).

**Move before you buy (item 273.2).** Choose **Other stores' spare stock** in **Propose from**. For each item short at the location (the same reorder calculation as **Reorder points**), it finds the other location with the most to spare and proposes a transfer from it: the row says *from* that store, what it *has* and what it *keeps*. A store keeps its own reorder point plus one more lead time of its own sales, so giving stock away never sends it below its reorder point. A warehouse that sells nothing keeps only its safety stock. A switched-off location gives nothing. Stock already promised to another store's open or approved (not yet dispatched) rebalance proposal is not offered twice. The proposal is for what that store can spare, up to what is short. An item no store can spare gets no row; generate **Reorder points** for it to buy. The action is already **Transfer**; leave **From location** empty and **Approve selected** makes one Draft transfer per source store. Nothing moves until that transfer is dispatched on Inventory → Stock Movement. Reject the matching **Reorder** proposal if the transfer covers it.

### 9F.2 BOMs and production orders (Stage 55.12)

**Manufacturing → Production Orders.**

**A new BOM** (**+ New BOM**): enter the **BOM Code** and the **Parent Item** — the finished item it makes. Then fill one row per component: pick the **Item**, enter the **Qty per finished unit** and, if some is lost in making, the **Expected scrap %** (10 means 10% more is issued). **+ Add component** adds a row and **Remove** takes one out; blank rows are skipped. The same item cannot be on two rows (put the total on one) and a BOM cannot use the item it makes. Sub-assemblies, by-products, alternate/effective-dated BOMs, QC requirement and standard cost are set afterwards under Setup → BOM.

**A new production order** (**+ New Production Order**): choose the **BOM** (each one shows its code and the name of the item it makes, 57.26(e)), the **Quantity** and the **Location** the materials are taken from. As soon as all three are filled, the **materials check** shows each component's quantity per unit, the total **Required**, what is **Available** at that location and any **Short** quantity. A short component means **Issue Material** will be refused until the stock arrives — transfer it in (§7) or receive a purchase. Components whose item type is backflushed (packaging) say *as output is reported*: they are taken as finished units are reported, so they never hold up the issue. Click **Create Order**; it is saved as Draft either way.

**The order list** shows each order's BOM and what it makes, **Made / ordered**, the location, status and **Next step**:

| Status | Next step | Who | Buttons |
|---|---|---|---|
| Draft | check materials, then issue them | Planner / store | **Materials** (opens the same check under the row), **Issue Material** |
| Material Issued / In Process | report output | Shop floor | **Complete (Receive FG)** for the rest in one go, **Report Partial** for a batch, **Confirm Operation**, **Scrap** (with a reason), **Rework** |
| Completed, no actual cost | record the actual cost | Planner | **Record Actual Cost** |
| Completed | done | — | — |

Material is issued once: issuing again is refused. **Report Partial** receives that many finished units and backflushes their packaging; the order stays open until everything is made, and reporting more than the order quantity is refused. For an item tracked by serial or batch, it and **Complete (Receive FG)** ask for the **piece codes** or **lot** of what was made, so each carries its own cost (§6.15). You can leave them blank. A code already in use is refused (`FIN-0911`), and an item that keeps neither can't take them (`FIN-0912`). Quality inspections for an order are on **Quality Inspections**; work sent out to a job worker is on **Job Work** (§9F.2a).

**The BOM changed after the material was issued.** The completion that would close the order (**Complete (Receive FG)**, or the **Report Partial** that finishes it) is stopped: *the BOM was changed after this production order's material was issued*. To finish on the changed BOM, the screen asks **Reason to accept it** - type why (for example *cloth substituted, agreed with planning*) and OK: the change is accepted and the completion goes ahead. Cancel leaves the order as it is. Accepting needs permission to change Production Orders, and a reason; it is recorded on the order and in the audit log with who, when, the reason and each component's quantity per unit before and after. It cannot be ticked on the order's record form or set by an import.

**What a finished unit is worth.** Finished goods come into stock at the cost of the material they used: their share of what **Issue Material** took out (at those items' average cost), plus the packaging backflushed for them. The last completion takes whatever is left. By-products come in at no cost. So a production run does not change the stock's total value, and **Inventory Valuation** still agrees with the Inventory Control account. **Record Actual Cost** feeds only the cost variance report; it does not change stock value.

**Confirming an operation with quantities (170.10).** **Confirm Operation** asks for the operation number, then the **Good quantity**, **Scrap quantity**, **Minutes taken** and an **Employee code** (blank = you). Leave the good quantity blank to confirm the whole operation with nothing recorded, as before. An operation can be confirmed in several goes; good plus scrap across them can never pass the order quantity (*That is more than the order quantity*), and the operation counts as confirmed once it reaches it. If the screen gets no answer and you send the same confirmation again, it is recorded once (483.7); a new confirmation, even of the same numbers, is recorded as a new one. **Confirmations** opens the list under the order: operation, good, scrap, minutes, who and when.

**Scrap and rework (170.11).** Where the administrator has turned on *Scrap and rework move stock and cost*, **Scrap** takes the quantity of that item out of the order's location at its average cost and posts the loss to Production Scrap Loss. **Rework** opens a new Draft production order for the quantity, on the same BOM and location, with **Rework of** naming the original; you issue and finish it like any order. Sending more to rework than the order quantity is refused. With the setting off, both only write the order's log.

**By-products (170.12).** A BOM by-product line can carry a **Cost share %**. When output is received, that share of the cost goes to the by-product's average cost and the main product carries the rest. The shares must add up to 100% or less. No share: the by-product comes in at no cost, as before.

**Work in progress (170.13).** Where *Work-in-progress accounting* is on, **Issue Material** posts the material cost to Work in Progress instead of leaving it in stock value; each receipt of finished goods moves its cost back to Inventory; the completion that closes the order sends anything left in WIP to Production Variance. Orders issued before the setting was turned on are not affected.

> **Whole units.** Stock moves in whole units. If a component's quantity per unit times the order quantity (with scrap) is not a whole number — for example 2.2 × 4 = 8.8 — the check and Issue Material round up to the next whole unit (9), so the job is never short. A backflushed component is rounded up on the running total, so partial completions never take more in all than the whole order would.

### 9F.2a Job work (Stage 130.16)

**Manufacturing → Job Work** sends material to a job worker - for polishing or repair (the same item comes back), or to be made into something else (gold into rings) - and tracks every line until it is back.

1. **+ New Job Work Order**: the **Job worker** (a vendor), the **From store**, the **Due back** date and whether the goods are **Capital goods**. Add each line: the item sent, **Qty**, **Lot**, **Gross / Net / Fine weight**, **Purity**, and - when it comes back as something else - **Comes back as** (the output item) and **Output per unit** (how many come out of one unit sent; 0.2 = five units make one). Leave *Comes back as* blank when the same item comes back. **Save order** (it gets a JO number).
   For goods that go straight to the job worker, enter **Received by job worker on**: the statutory return date then counts from that day instead of the send day. Leave it empty otherwise.
2. **Send** (with the vehicle, LR / AWB and transporter) puts the order on a **delivery challan** (§5.8) and dispatches it: the goods stay yours, in the job worker's custody - out of available stock, not out of your stock value. If delivery challans need approval at your company, the order waits as *Challan Pending*; **Send** again once the challan is approved. **Print challan** prints it.
3. **Receive** what came back, line by line and as many times as it takes: **Accepted** and **Rejected** (in the units sent), **Scrap** and **Loss**, the weights back, and a reason for anything rejected, scrapped or lost. For the same item, accepted goes back to sellable stock and rejected to QC hold. For an item made into another, the material used leaves stock and the **Output made** comes in at the material's value (it fills itself from *Output per unit*; type the actual count if it differs) - rejected output goes to QC hold, never to sellable stock. An output tracked by serial or batch shows **Piece codes** or **Lot** under its line, so each piece carries its own cost (§6.15); you can leave them blank. Scrap and loss up to your company's allowed share are booked at once as job-work loss; more waits for approval (a write-off approver sees it in Approvals) and shows as *+N* beside the loss until then.
4. **Book bill** books the job worker's processing bill (bill number and amount) - once per bill number - to job-work conversion cost, spread over the lines by what was accepted.

Each order shows per line *Sent · accepted · rejected · loss · still out* and the net / fine weight still out, its due date (*overdue* when past) and its **statutory** return date (ITC-04: inputs within a year of sending, capital goods within three; ⚠ within 30 days). Overdue orders and orders near the statutory date are flagged once and reminded (*Job Work Overdue*, *Job Work Statutory Return Due* notifications). **Show** picks *To send*, *With job workers* and *Exceptions*. **Reports → Manufacturing**: **Job work outstanding (qty and weight)** and **Job work cost, yield and wastage** (yield against what the material should give, scrap / loss %, processing charge and cost per output).

An order made before this (one item out, one back) works as a one-line order.

### 9F.3 Quality inspections, certificates, non-conformance and maintenance (Stage 55.13)

**Manufacturing → Quality Inspections.** **+ New Inspection**:

1. **Inspecting**: *Goods received (GRN)*, *Production output* or *Goods going out (sales order)*, then the document. For goods received, the **Item** must be one received on that GRN; give the **Location** the stock is at and the **Quantity inspected**. For production output, item and location come from the order.
2. Optionally pick an **Inspection plan** — its parameters and specifications fill the readings table, and every one needs a reading. Without a plan, add your own readings (**+ Add reading**).
3. Mark each reading **Pass** or **Fail** and click **Record inspection**. One Fail fails the inspection.

What happens next is on the list (**Readings** shows what was measured):

- **Production output** → **Submit for approval**. The approver decides it under Approvals; the production order cannot be completed until it is approved, and an approved **Fail** blocks completion.
- **Goods received / going out** → **Decide**. A pass is **accepted** (no stock changes). A fail cannot be accepted: choose **Hold stock** (the quantity stays on hand but cannot be sold or issued until a hold release is approved), **Rework** (held the same way until reworked and released), or **Use as-is (concession)** — this needs a note, and someone other than the inspector must record it. A failed inspection raises a **non-conformance report**; its number appears on the row — click it to go there.

**Certificates.** **+ New Certificate** records a lot's test results (item, batch/lot, optional plan, each result Pass/Fail). A passed certificate can be **Released**; **Reject** moves every bin holding that lot to QC-Hold. A certificate records your own tests — it is not a regulatory certification.

**Non-conformance.** Each report shows what went wrong, where it was found, the item and lot. Work it through: **Investigate** (pick the root cause — reason codes of category *Quality*) → **Plan action** (the corrective action, the **owner** who does it and a due date; overdue ones are flagged) → **Close** (the evidence the action was done — for example a vendor letter, or the next lots passing). **+ New Report** raises one for anything not found by an inspection.

**Sampling by AQL (170.15).** When the inspection plan has an **AQL**, the sample is worked out for you:

1. In **+ New Inspection**, pick the **Inspection plan** and type the whole lot in **Quantity inspected**. A line under the form shows the sample size and the accept and reject numbers (for example lot 1,000 at AQL 1.0: sample 80, accept at 2, reject at 3).
2. Inspect that many units and type the count in **Defects found**.
3. Click **Record inspection**. Defects at or below the accept number record **Pass** (lot accepted); defects at or above the reject number record **Fail**, and the fail follows the same hold and non-conformance path as above.

A plan with no AQL works as before. **Reports → Quality → AQL Sample Plan** shows the plan for any lot size and AQL.

**Supplier actions (170.16).** **Manufacturing → Supplier Actions** lists the corrective action requests (SCARs) sent to vendors.

1. Click **+ New SCAR**. Pick the **Vendor**, type the **Non-conformance** number if there is one (the issue, item and lot are taken from it), the **Reply by** date and the **Issue**, then click **Open SCAR**. A non-conformance can have only one open SCAR.
2. When the vendor replies, click **Root cause**, then **Action**, then **Verify and close** on the row. Each step takes a few words, and they must go in that order. The last one closes the SCAR.

A SCAR past its reply-by date shows **late**.

**Instrument calibration (176.6).** **Setup → Instrument** lists your gauges, scales and meters: code, name, serial number, where it is kept and **Calibrate every (days)** (a whole number, 1 to 3650). Each calibration is a **Calibration Record** (Ctrl+K): the instrument, **Calibrated on** (not a future date), **Result** Pass or Fail, the certificate and who did it. Leave **Next due** alone: on a Pass it is the date plus the interval, on a Fail the same day (a failed instrument must be calibrated again). Set status **Recorded** and save; a recorded calibration cannot be changed. **Reports → Quality → Instruments due for calibration** (R7971) lists instruments never calibrated, overdue, failed, or due within 30 days; **Show All** lists every instrument in use.

**Maintenance.** **+ New Order**: the asset, the work, an optional date (with a date it is Scheduled at once; without, it waits in Draft — use **Schedule**) and a checklist, one task per line. Then **Start**, and **Complete**: tick every checklist task, add the parts used (recorded on the order — take them out of stock separately) and the hours, and write what was done. An order cannot be completed with a task unticked. **+ New Schedule** sets up recurring work (every N days, first due date, checklist); the system raises an order on each due date. Overdue open orders are flagged.

**Maintenance cost and meters (ask 170.8, 170.9).** On **Complete**, add the parts (item, quantity, **Store**), the **Hours**, the **Rate per hour** and the **Downtime** hours; they are always saved on the order. If the organisation turns on *Cost maintenance orders*, completing also takes the parts out of the chosen store and posts the cost; a short store or a missing **Store** stops the completion and nothing is saved. On **Fixed Assets**, a Capitalised asset has a **Reading** button: enter the meter value and unit. A reading below the last one is refused. A schedule can have **Every (meter)** as well as days; the order is raised at whichever comes first, and the meter count restarts at each order.

**Leases, CWIP, impairment and revaluation (ask 170.5-170.7).** **Fixed Assets → Leases** (its own page since 288.2) lists the leases, with **New**: lessee or lessor, the asset, start, months, rent and rate. **Activate** books the right-of-use asset and liability (lessee) and shows the **Schedule**; **Post due** runs the months that have ended, once each. A Draft asset has **To CWIP**; vendor bill lines can name that asset (column **CWIP asset**) and the cost collects on it; **Capitalise** moves the total to the asset and starts depreciation from that date. A Capitalised asset has **Adjust**: **Impairment** (amount, reason) posts the loss; **Revaluation** (new value, reason) up goes to the revaluation reserve, down uses that reserve first and the rest is a loss. Depreciation then continues on the new value over the remaining life. The asset's **Lifecycle** table shows an **Adjusted** column for the year of each impairment or revaluation, and its closing value matches the books. **Dispose** of a revalued asset moves what is left of its reserve to retained earnings; the preview lists that entry too. Once an asset is capitalised, a bill line that names it, including one still waiting for approval, is refused.

### 9F.3a Lots held for inspection, and stock that has sat too long (148.33, 146.3.11)

Where your administrator has switched on **Inspect by rule**, some receipts are held. A goods receipt line of an item that needs a quality check (or from a new vendor, or a vendor whose recent lots were often rejected) is received into **QC hold**: it is in the store but cannot be sold. The receipt itself posts as always. The lot is listed on **Quality, Inspection lots** with its **sample size** (a share of the lot, at least one piece) and the reason it was held. The lot's vendor bill waits (`GOODSR-1330`) while the lot is still being inspected and while any failed unit is still held; see *Failed units* below, so a bill is never stuck for good.

Enter the results on the phone: **Store app, Inspect** (§10A.17). Each result line starts as **Fail**; change the pieces that passed to **Pass**. The lines must add up to the lot (`QUALIT-0600`). If a test has a limit and a reading is outside it, that line is a Fail whatever you chose. Pieces that passed move to available; pieces that failed stay in QC hold and cannot be sold. The lot is **Released**, **Part released** or **Rejected** (when the passed share is below the test's acceptance %). **Karat** and **Weight** you enter are saved on the batch. **Failed units** stay in QC hold and keep the vendor bill waiting until you deal with them on the same Inspect screen: **Scrap** takes them out of stock through a stock adjustment (choose a **Scrap reason** from your Inventory Adjustment reason codes; it posts its own journal) or **Release** puts them back on sale (give a note saying why). There is no quarantine location or return-to-vendor step for held units; a purchase return takes back only what the receipt booked as rejected. Where the item is marked **Warehouse may decide**, a lot can be **Waived** with a reason; a **QC mandatory** item cannot.

Where **Re-inspect stock by age** is on, **Manufacturing, Quality Inspections** shows a **Stock age inspections** section under the list. It lists the stores whose stock has reached the age a rule sets (for example polish on gold items after 90 days), filed 7 days ahead. Nothing is held for sale. Press **Decide** and choose the outcome: **Pass**; **Re-polish** (pick one of the job-work orders in the list); **Markdown** (flags it for a lower price); or **Scrap** (pick the items, quantities and a reason code; a stock adjustment is made). The age is taken from the item's receipt-date barcode where it has one, otherwise from the last receipt into the store; each row says which (*Receipt-date barcode* or *Last receipt*). The age is of the newest receipt, because stock is not tracked per receipt. **Reports, Inspections due by stock age** shows what is due. It also shows the **Markdown** flag; no other screen or price uses that flag yet.
