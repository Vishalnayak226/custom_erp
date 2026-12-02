---
doc_id: DOC-C44AC5B356-08
title: Admin Guide: Warehouse and orders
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

# Admin Guide: Warehouse and orders

Continues [Part 4: Finance, integrations and go-live](admin-guide-finance-integrations-and-go-live.md) of the [Admin Guide](admin-guide.md).

#### B.3.14 Quality and maintenance (Stage 55.13)

Screens: **Manufacturing → Quality Inspections / Certificates / Non-conformance / Maintenance Orders** (lazy module `view-quality.js`; the endpoints are gated by the *quality* module, the tabs sit in Manufacturing). Set up before first use:

- **Inspection plans** (Setup → Inspection Plan): the item, sample size, **Applies to** (Incoming / Production / Outgoing) and the parameters with their specification. An inspection on a plan must record a Pass/Fail reading for every parameter.
- **A hold code of category Quality** (Setup → Hold Code) — used when a failed incoming or outgoing inspection holds stock. The first active one is the default.
- **Reason codes of category Quality** (Setup → Reason Code) — the root causes a non-conformance investigation picks from.
- **Maintenance schedules** (Maintenance → + New Schedule) with a checklist; the background scheduler raises a Scheduled order on each due date and copies the checklist onto it.

Rules the server enforces (`engines/quality_inspection.go`, codes QUALIT-0561..0566): an inspection names a source that exists (Incoming = a GRN and an item received on it; Production = a production order; Outgoing = a sales order) and, for Incoming/Outgoing, a location and quantity; the result is derived (one Fail fails it). A production inspection is decided only through Approvals (the order's QC gate). An incoming/outgoing one is decided once: Pass → Accept; Fail → **Hold stock** / **Rework** (a Hold for the inspected quantity, in the same transaction — released only by an approved hold release) or **Use as-is (concession)** (a note, and not by the inspector). Every failed inspection raises one NonConformanceReport linked to it. A report needs a Quality root cause, then a corrective action with an **owner** (and optional due date), then closing **evidence** (`closed_by` recorded). Maintenance orders go Draft → Scheduled (a date) → In progress (`started_by`) → Completed (notes, every checklist task ticked, parts with quantities, hours, `completed_by`/`completed_at`); parts are recorded, not issued from stock. Each action needs the role's create/update permission on the doctype (HR/Admin and Store Manager have them by default). A Certificate of Analysis records your own lot test results and is not a regulatory certificate; rejecting one moves the lot's binned stock to QC-Hold.

**Assets: leases, CWIP, adjustments, meters, maintenance cost (ask 170.5-170.9).** Setting `assets.maintenance_costing` (default off): when on, completing a maintenance order issues its parts from stock and posts the cost (Dr 5314, Cr 1200 and 5315). New accounts, added by migration: 1420 right-of-use asset, 1421 accumulated ROU depreciation, 2450 lease liability, 4310 rental income, 5311 ROU depreciation, 5312 lease interest, 1450 CWIP, 3500 revaluation reserve, 3100 retained earnings, 5313 impairment, 5314 maintenance expense, 5315 labour absorbed. An hourly worker posts due lease months (idempotent per lease and month); **Post due** on the lease list runs it by hand. Each month's ROU depreciation credits 1421; when the last month posts, 1421 is cleared against 1420 (key `Lease:<id>:CLOSE`). A chart without 1421 credits 1420 directly. Disposing of a revalued asset posts Dr 3500 / Cr 3100 for its remaining reserve (key `Asset:<id>:RESERVE-RELEASE`); if 3100 is missing or not an Equity account the disposal is refused (ASSET-1730). A bill line charged to a CWIP asset re-checks the asset inside the posting, under a lock that capitalisation also takes, so a bill posted after capitalisation (or approved after it) is refused (ASSET-1724). Roles: Super Admin and HR/Admin create leases; Store Manager reads. Adjustments and CWIP actions are recorded in the audit log.

#### B.3.16 Outbound, labour and billing (Stage 55.8)

`GET /api/v1/wms/outbound-work?location=` (`engines/wms_outbound_work.go`, read on FulfillmentTask): Pending/Picking tasks in no wave, open waves with tasks per status and the registered Wave's lifecycle status, open LoadingTasks, and Invoiced ShippingPackages not yet loaded (with their booking's manifest). `POST /api/v1/wms/wave/from-selection` (`location`, optional `wave_id`, `task_ids`; update on FulfillmentTask) checks each task — same location, Pending/Picking, no other wave — and then uses the existing `CreateWave` (a registered Wave, Planned) or `AssignTasksToWave` for an open wave at that location (Planned / Released / In Progress); refused tasks come back by name, INVENT-0499 when none qualify (its message names each task with its reason, the first five, 245.14). The wave lifecycle (Release, Complete) and pick-list allocation are unchanged. Mobile Picking's **Mark packed** uses the ordinary fulfillment transition (Pending → Picking → Packed) only for orders with no shortfall; nothing moves stock until Dispatch.

Labour: `GET /api/v1/wms/labor/standard-preview?code=&qty=` (`engines/wms_labour_explain.go`) returns each component's seconds next to `ResolveLaborStandardTime`'s total and an `agrees` flag; the masters (LaborOperation, LaborElement, TravelSection, LaborAllowance, LaborStandard) stay ordinary records, which the Cockpit's wizard creates in that order. Billing: `GET /api/v1/wms/billing/review?owner=&start=&end=` (read on CapturedCharge) explains each captured charge and storage rate and lists exceptions (missing snapshot days, minimum charge applied, no rate evidence); INVENT-0500 without an owner or a valid period. From this release every captured charge also stores its `base_rate`, `base_amount`, `markup_pct`, `discount_pct` and `minimum_charge`; charges captured earlier show as *no rate evidence*. CapturedCharge and StorageBalanceSnapshot remain read-only to every role (written only by the engine). Billing policy — which events are charged, at what rate, with which minimums — is the client's decision, configured in ChargeCode / RateGroup / ChargeContract / StorageBillingRate.

**Tables written together (items 252.1, 252.2).**
- **Task completion rows.** Put-away, transfer pack and cycle count post write their TaskCompletionLog row in the same transaction as the action. The 3PL handling charge and the **Labor Productivity** report count these rows, so a task can no longer go unbilled because its row was lost. The row must name a real user. If the action ran under an ID with no user record (a service caller or an import), the action still saves, the row is left out, and **System Errors** shows a `TaskCompletionLog` warning naming the task.
- **VAS completion.** `POST /api/v1/wms/vas/complete` consumes the components, makes the output, writes their stock ledger lines and bins the output in one transaction. If any part fails, none of it is kept and the task stays open to retry. The task records `vas_stock_posted_at`, so a retry never posts the stock twice.
- **Wave task counts.** A wave's task count on the wave detail and the wave monitor is counted live from its tasks, so a task added after the wave was made shows at once.

#### B.3.15 Inbound: yard, RF receiving and putaway work (Stage 55.7)

`GET /api/v1/wms/inbound-work?location=` (`engines/wms_inbound_work.go`, needs read on ASN) returns the Expected ASNs with their appointment (`Appointment.asn_id`) and yard record (`YardCheckIn.appointment_id`) and a stage, door-side first, plus *putaway waiting* = on hand − everything in `bin_stock`, for locations with at least one active Bin. Two yard actions are now server actions: `POST /api/v1/wms/yard/check-in` (a trailer not already in the yard; an optional Scheduled appointment becomes CheckedIn — INVENT-0498) and `POST /api/v1/wms/yard/{id}/door` (an active DockDoor with no other trailer AtDoor; the appointment becomes InProgress — INVENT-0497); check-out is unchanged. A GRN carrying `asn_id` is refused when that ASN is no longer Expected (GOODSR-0558, edits of an existing GRN excepted); after a GRN posts, the ASN becomes **Received** (and its appointment **Completed**) once the GRNs against it cover every expected line — a partial receipt leaves it Expected. Set up for operators: Dock Doors, Bins per location (and a putaway strategy for bin suggestions), and the supervisors who watch **FloorAssistRequest** (raised from RF Receiving's *Get a supervisor*). Physical RF-gun acceptance is still to be done on site.

#### B.3.18 OMS steps, the two bills, and the Inventory documents (Stage 88)

**OMS settings.** **Setup → OMS → OMS settings** is OMS's configuration page: channel connectors, unmapped channel SKUs, bundles and every OMS list (USER_GUIDE §9A.13). The working pages are in the **OMS** menu: Orders, Pending Orders, Pick, Pack, Ship, Returns, Settlements. Old bookmarks to *Fulfillment* open Pick, and to *Marketplace* open Ship.

**Channel listings and the product sheet (146.4.5, 146.5.4).** Pull, link and the per-listing **Stock sync** tick are for administrators; the stock push (channel SKU mapping and Shopify links) leaves out an item whose listing is switched off, and behaves as before for items with no pulled listing. Only Shopify can list; the other connectors are refused with INTEGR-4800. The Item list's **Product sheet** needs both create and update rights on Item, ProductAttributeValue and ProductContent, takes a file up to 16 MiB, shares the bulk-upload rate limit and row cap of the other imports, and is CSV only.

**The Pending gate.** Marketplace and website orders wait on **Pending Orders** until someone accepts or rejects them, and the answer is sent to the channel through the job runner (retried with backoff; one that fails every retry stays on the order as *Failed* with a **Retry**). Orders keyed in by staff skip it. To let channel orders through on their own, turn on **Settings → Configuration → OMS → Accept channel orders automatically**. Rejecting cancels the order, so it needs a **Cancellation** reason code; a short-pick needs a **Short Pick** one - the release seeds the usual ones (CAN-*, SP-*). The channel must be set up (**Setup → PIM → Channel**, with its credentials) for the answer to go out; Amazon and Flipkart take accept / reject in their own seller portals. Pick and pack also work for a client with OMS but no WMS.

**The two bills (decisions D4, D5).** Pack makes the **OMS bill**, one per package. It takes the next number in the shipping store's till bill series (`POSBILL`, drawn in the bill's own transaction, so till and online bills share one gapless sequence; setting `oms.bill_pos_series`, on, item 346.8). Turned off, it uses the series **OB** (*OB/<store>/2627/00001*, 16 characters at a two-letter store code - Settings → Customize → Prefix Configs). Bills already issued keep their numbers. Its number is the GST invoice number. Handing the manifest over makes the **ERP bill** (a Sales Invoice carrying the OMS bill's number) and posts it; only that posts to the ledger. If a post is refused (a closed period, say), the Sales Invoice stays Draft for Finance to post and the error is on **Settings → Monitoring → Settings → Monitoring → System Errors** (source *oms-erp-bill*). Packages billed before this change keep their Sales Invoice. The OMS bill prints from its own template (**OMS Bill**, Setup → Printing → Templates → OMS); a printer chosen for *Sales Invoice* prints it too. The order's shipping charge and its GST rate are copied onto the first OMS bill and from it to the ERP bill, which posts the same figures as the printed bill (Stage 148.46). **Convert to bill** on an order (346.8) runs Pick, Pack and the OMS bill in one step for the tasks at the user's working store, for goods already in the store; it needs the OMS module, refuses an order past Pick, and is logged as `OMS_CONVERT_TO_BILL`. Handover and the ERP bill follow as above.

**Stock adjustments (D13).** **Inventory → Stock Adjustment** posts at once unless there is an approval rule for **InventoryAdjustment** (**Settings → Approval Rules**; the amount is the value moved, either way) - then it waits for someone other than its maker. It posts at the moving-average cost against **5190 Stock Adjustment** (added by this release): Dr 5190 / Cr 1200 for stock taken off, the reverse for stock added. Each line needs an **Inventory Adjustment** reason code. Numbers come from the **ADJ** series. Store Managers may raise adjustments; give another role **create** on *InventoryAdjustment* to let it.

**MRP changes (D14).** **Inventory → MRP Change** changes items' MRP from an effective date (series **MRP**, no store). A later date is applied by the job runner at midnight of that day; until then the change can be cancelled. Only HR/Admin may make MRP changes as shipped (Store Managers read them); grant **create** on *MRPChange* to change that.

#### B.3.22 Bin rules, the bin generator and store shipping limits (Stage 146.3 and 146.4)

**One item per bin.** On a **Zone**, set **Bin mix rule** to *Mixed* (default), *Single item* or *Single item single lot*. A **Bin** can carry its own rule, which beats its zone's. Putaway, Location Movement, Bin Replenishment and lot putaway all refuse a second item (or a second lot) into a bin that has stock, and the message names both. Stock already in a bin is never moved by changing the rule.

**Home bins.** Add rows under **Home Bin** (Inventory): SKU, Bin code, Priority (1 first) and **Allow other items**. Putaway's **Suggest Bin** offers the first usable home bin and says so ("home bin X (priority 1)"). A bin that is Full, Blocked, in a count, over capacity or refused by its mix rule is skipped, and the reason is shown. If no home bin is usable the normal putaway strategy runs. A home bin with **Allow other items** = No takes only its own SKU. Load many at once with **Import** on the Home Bin list (columns `sku, bin_code, priority, allow_other_items`).

**Bin generator.** **WMS > Storage & Control > Bin Generator**: pick the Location (and Zone, optional), fill **Aisles** `A-C`, **Racks** `01-12`, **Shelves** `1-4`, **Bins** `1-6` and an optional **Code format** (default `{aisle}-{rack}-{shelf}-{bin}`). **Preview** lists the codes and how many are new; **Create** makes only the new ones, so running it again, or with wider ranges, never duplicates. A bin code names one bin in the whole business: saving a Bin with a code any store already uses is refused, and the message names that store (GLOBAL-0003; items 319.7, 342.1). The generator skips such codes, and **Copy layout** (`POST /api/v1/wms/facility/copy`) refuses the whole copy and lists the codes already taken. Bins saved before this rule with another store's code are renamed by the *Bin codes shared by stores* heal (Settings › Data Healer). Shelf and position are saved on each Bin (**Level**, **Position**). **Print labels** prints a label per bin; with no ranges it prints the bins already at the Location (and Zone, when one is picked).

**Bin labels.** The **Bin** list has **Print labels** too: it prints the ticked bins, or every bin on the page when none is ticked. Both buttons open one dialog: pick the **Template** (the built-in *Bin label 50 × 25*, or any sticker template whose design uses the bin fields), set **Copies** (1-20) and press **Print**. A preview opens; **Print** there sends the labels to this computer's sticker printer (§B.3.4), with the browser print as the fallback. **A4 sheet** keeps the old Code 128 sheet in a print window. The dialog remembers the last template on this computer. To design your own, open **Setup → Printing → Templates → Stickers and barcodes**, start from *Bin label 50 × 25* and use the **Bin** fields (bin code, store / warehouse, zone, aisle, rack, shelf, position; the barcode carries the bin code). Bin designs are not offered for item stickers.

**Pick sequence.** Set **Pick sequence** on a Bin to put it earlier or later on pick lists (lower first). Bins without one follow in the usual zone, aisle, rack, bin order.

**Store shipping limits.** On each **Location**: **Ship channels** (comma list; blank = all), **Online orders** (No keeps it out of online routing), **Daily order cap** (0 = none), **Ship priority** (1 first). **Settings > OMS** holds, for each of channel, online switch, cap and distance, whether the rule is *hard* (store left out) or *soft* (store ranks lower; the default is hard), and **Farthest store to ship from** in km (0 = off). Import PIN, latitude and longitude into **PIN Code** (your own file; none is supplied). *Nearest Pincode* then uses real distance when the order's PIN and every candidate store's PIN are in the master, and the old PIN-number difference otherwise. A store with none of these set, and a tenant with no PIN master, route as before. A fixed channel store (a channel tied to one location) and return routing are not limited. The cap counts orders sent to the store since the business day began.

#### B.3.29 Online selling switches and the Channels page (405.4, 405.5)

**Who sees what.** **OMS → Channels** and **OMS → Online selling** open for every role with OMS and its integration feature. Only administrators can switch stock on or off, by cell, by ticked SKUs, by everything a filter matches, or by sheet. Other roles see **On** or **Off**. Both pages list active **Channel** records only. A channel whose stock push is paused shows *stock paused* under its name.

**What a switch does.** Each SKU on each channel has one switch. It is stored on the channel's SKU mapping, its Shopify link and its listing. If any of the three is off, that SKU's stock is kept back from that channel:

- The stock sync leaves the SKU out.
- The **Stock sheet** of a channel worked by files leaves the SKU out.
- The platform keeps the last number it was sent.

Orders, prices and dispatch are not affected. Turning a SKU on sets all three back on, and the next sync sends its stock. The **Stock sync** tick on a Shopify listing (B.3.20) turns off the listing only. Turning it on also turns on the mapping and the link.

**Sheet.** Columns `sku,channel,stock`, with stock `on` or `off`. The file can be up to 32 MB. A sheet is always checked first, and a sheet with any wrong line applies nothing. A line is wrong when:

- the stock is not on or off;
- the SKU or the channel is missing;
- the channel is not active;
- the SKU is not on that channel;
- the same SKU and channel are already on an earlier line.

**Audit.** Each change writes one audit row with the action **ONLINE_STOCK_SYNC**, the user, the channel and the SKUs. A switch that is already in the asked state writes nothing.

**Difference check.** Shopify is read back live, for each Shopify location mapped to a store. Other channels are compared with the stock last sent, or with the last stock sheet, because those platforms are not asked for their number. The check lists up to 500 differing SKUs. A SKU that is switched off is not checked.

**Error codes.** INTEGR-4810 (unknown **Stock** filter), INTEGR-4811 (channel unknown or not active), INTEGR-4812 (no SKU chosen), INTEGR-4813 (no SKU matches the filter), INTEGR-4814 (sheet empty, unreadable, or without the sku, channel and stock columns), INTEGR-4815 (sheet over 500,000 lines). See [Error codes](error-codes.md).
