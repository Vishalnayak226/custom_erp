---
doc_id: DOC-78F8FF850A-07
title: User Guide: Reports and customer orders
type: procedure
status: draft
owner: documentation-maintainer
approvers: [documentation-maintainer, documentation-maintainer]
audience: [maintainers, documentation-maintainer]
applies_to: source documentation; scoped release acceptance required
authority: transition-copy
confidentiality: internal
last_verified: 2026-12-09
review_by: 2027-03-09
supersedes: none
superseded_by: none
verification_scope: menu paths, setting and screen names, file references and links checked against the source on 2026-12-09 (ask 497, item 491.4); domain acceptance pending
---

# User Guide: Reports and customer orders

Part 7 of 9 of the [User Guide](user-guide.md). Previous: [Master data](user-guide-master-data.md). Next: [Finance, service, CRM, people and approvals](user-guide-finance-crm-and-approvals.md).

## 9. Running a Report

1. Point at **Reports** in the sidebar, then at the area the report belongs to — **Sales**, **Procurement**, **Inventory**, **WMS**, **OMS**, **CRM**, **Finance**, **Manufacturing**, **PIM**, **HR** and the rest. Its reports open beside it (two columns when there are many); click one and it opens on its own page, which you can bookmark or refresh.
2. To look for one instead, open any report and type the question in **Find a report** — *who owes us*, *stock value*, *who posted* — and the list narrows to the reports that answer it; each report shows its question beside its name. **[report-catalog.md](report-catalog.md)** lists every one, what it answers, and what it needs from you.
3. Set any filters the report offers (date range, store, vendor…). A required date starts on this month to date (or today for an "as of" date). The filters you last ran a report with come back when you return to it.
   - **Period.** A report with a From and To date has a **Period** list above them: *Today*, *Yesterday*, *This week* / *Last week* (weeks start on Monday), *Last 7 days*, *This month* / *Last month*, *Last 30 days*, *This quarter* / *Last quarter*, *This financial year* / *Last financial year* (April to March), *This year* / *Last year*, or *Custom*. A period fills both dates; typing a date yourself turns it back to *Custom*. A saved period is worked out again each time, so *Yesterday* is always the day before.
   - **Several stores.** A **Store** filter that can take more than one opens the store picker: **All stores**, or **Chosen stores** ticked one by one or with **Add a region** / **Add a state** (a region or state pick switches to **Chosen stores**). The report shows the rows of the stores you ticked. **Tender-wise Sales** and **Salesman-wise Sales** show a **Store** column, one row per store, so they take several stores too (424.8). A report that adds up the whole company and cannot split by store takes one store at a time; a list there answers *reads one store at a time* (GLOBAL-0002). **View Details** on a figure that is not split by store asks you to pick one store.
   - **Your stores only.** If you work at some stores rather than all (your store access on the User or Role screen), every report, export and **View Details** shows only those stores' rows, and a store filter naming another store is refused (*You can only see reports for your own stores*). Accountants, auditors and admins see every store.
   - A report with an **image** column shows each item's main picture; one marked with a total sums that column on a **Total** line under the table.
4. **Run.** A line above the results says exactly what was run: the filters, the number of rows, when, and your time zone; amounts are in rupees. A cell with nothing in it is blank, on screen and in a download.
   - **User Activity Log** (R9008) shows each row in plain words: **Edit Action** (*Signed in*, *Changed*, *Exported a report*), **Document Type** (the kind of transaction, such as *Purchase Order*), **Document No** and **Remarks** (*Standard cost: 100 → 95.24*) instead of the system's raw notes. **IP Address** shows only to managers and to roles with the audit log right.
   - **Filter and sort any column (515.2, 515.3).** Each column title has a box under it. Type in it and the report runs again a moment later (or press Enter). Text finds the rows that contain it, in any case. A number finds that number (`5`). `>5`, `>=5`, `<5`, `<=5`, `!=0` and `1..9` compare numbers. Dates work the same way, written `2026-12-02` (`>=2026-12-01`, `2026-12-01..2026-12-31`), or typed as they show (`27 Jul`). `=` alone finds blank cells and `!=` alone filled ones. Boxes in several columns narrow together. Click a column title to sort by it: **▲** up, again for **▼** down, a third time for the report's own order. Numbers sort by value, dates by time, text A to Z, and blanks go last. The filters and sort cover every row, not only the page on screen: the row count, the **Total** line, **Previous** / **Next**, **Export in Background** and **Save Filter** all follow them, and the line above the results lists them. The control totals still describe the whole report. A column hidden with **Columns** stops filtering. On a report of more than 20,000 rows a column filter answers *This report is too large to show*: narrow the report's own filters first.
   - **Large results.** A report opens 500 rows at a time, with **Previous** and **Next** under the table. The row count above it, the **Total** line and the control totals cover every page. A report too big to run answers *This report is too large to show* (REPORT-0161): narrow the filters and run it again, because an export stops at the same size.
   - **Busy.** If many reports are still running for your business (yours or colleagues', including ones someone left), a new one answers *Too many reports are still running…* (GLOBAL-0310) and does not start. Wait a minute and run it again, or use **Export in Background** (step 7) for a big one.
   - **Dashboard.** The Reports screen opens at once and the Dashboard figures fill in a moment later (*Loading dashboard…*). If they cannot load it says so; refresh to try again. Leaving a screen while a page or search is still loading just drops that load; nothing from it appears on the next screen.
5. **Control totals.** Inventory Valuation, Receivables Ageing, Payables Ageing, Sales Register, GST Return Summary and Loyalty Points Liability show a strip above the rows: the **detail** (the rows added up), the **summary** (the same documents totalled separately) and the **ledger** (the GL account balance), with the cut-off they were read at. "Control totals tie" means all three agree; otherwise the differences and what usually explains them are listed. Payables Ageing shows goods received and not yet paid and ties to 2100 GRN Suspense; open purchase orders are in **Open Purchase Commitments**, which has no ledger figure and says so. Loyalty Points Liability ties to 2630 only when loyalty is booked as a liability when earned (Loyalty settings); otherwise it says there is no ledger account. If your role cannot see amounts, you see only whether the totals tie. Inventory Valuation leaves out the units a GRN rejected or found damaged that the store still holds for the supplier, as it leaves out memo stock (370.26): the GRN booked only what it accepted. The stock value columns of the other stock reports (Stock Valuation Summary, Current Stock Itemwise Detail, Stock Aging, Ageing Inventory Value) leave out the same units, store by store; their quantity columns still count every unit on the shelf. A customer return held for checking stays in.
6. Where a report supports it, **View Details** on a row lists the transactions behind that figure, with the same filters, and says so above the lines.
7. **Export in Background** for a large export, up to 20,000 rows. A bar shows while it runs, and you can go to any other screen: the **Tasks** button in the top bar keeps the bar, and a message pops up when the file is ready (click it, then **Download**). Come back to the report and its bar is there again. You can **Cancel** it while it waits. **My exports** (below the results) lists your own exports with their status, any error, **Download CSV** and **Download Excel** (the same rows as an Excel workbook: numbers stay numbers, codes such as a phone number or barcode keep their leading zeros). An export is private to the person who requested it: anyone else opening its link gets *not found*. The link is short-lived - it stops working at the export retention (7 days by default; the list shows **until** when) - and **Revoke** ends it earlier, removing the stored file at once.
8. **Recent runs** (below the results) lists the latest runs of the selected report: who ran it, when, how long it took and how many rows it returned. You see your own runs; an Admin or Super Admin sees everyone's, including those sent by a schedule (shown as *Schedule*).
9. **Schedules.** Reports → **Schedules** lists the scheduled reports and dashboard digests you set up (an Admin or Super Admin sees everyone's, with the owner). Each row shows how often it runs and its **Next run** exactly as the scheduler will act on it — a date and time, **Due now** (it goes out within five minutes), **Paused** or **Ended** — with **Ends** and the date when it has one, when it last ran, the **Result** (*Delivered* with the number of rows, or *Failed* with the reason) and who receives it, as a count and masked addresses such as a***@example.com. **Pause** stops a schedule until you **Resume** it. **Run now** sends it straight away to the same recipients; pressing it again within a minute is refused.
   - **New scheduled report** opens the form: **Report** (type in **Find a report** to narrow the list), the report's own filters (with **Period**, so *Yesterday* or *Last month* is worked out on the day each run goes out), **Repeats** (Daily, Weekly or Monthly), **Starts on**, **Time**, **Ends** (*Never* — it runs until you pause it — or *On date* with the last date), **Email to**, **Webhook URL** and **Runs as** (the role whose access the report is run with; only an admin can pick HR/Admin). **Next run** is worked out from these as you fill them in, and **Last run** shows when it last went out. **Save** takes you back to the list.
   - **Edit** on a row opens the same form. A schedule past its end date shows **Ended** (under Next run and as its status), has no Pause, and sends nothing more; **Edit** it with a later end date, or *Never*, to start it again.
   - **Set up a dashboard digest** opens the digest's own list; there **New**: pick the saved dashboard layout, frequency, first run date and the recipient email.
10. The numbers always come from real recorded transactions — never from someone’s manual guess — so you can trust them.

### 9.1 Your report catalog

Your company's own report catalog — the two report spreadsheets the ERP was set up against — is built in: **252 reports** under **Reports → Sales & POS, Inventory, Procurement & GRN, Stock Transfer, GST & Compliance, E-commerce & Integration, Master Data & Audit, MIS & Management, OMS, PIM / PIMS, Accounting, Expense Management, CRM, HRMS, Manufacturing** and **WMS** (each next to the older group it extends, so *Sales & POS* sits above *Sales*). Every report has exactly the catalog's columns, in the catalog's order and with its names, so a report exported to Excel lines up with the spreadsheet you know.

**Finance reports need a finance role (140.12):** the trial balance, ledgers, statements and every other Finance report - run, exported, scheduled or on a dashboard tile - carry the same right as the Finance screens, so a Cashier no longer sees them. **Day Book** (R5084) lists every voucher of a day, line by line, and balances. **Customer 360** picks its customer by name or number and **Segment Members** picks its segment from a list.

- **Filters.** Most take **From / To** (the document's business date: the bill, PO, GRN or posting date), **Store** (one or more store codes, comma-separated) and, where the document has one, **Status**. A point-in-time report — current stock, stock ageing, AR / AP ageing, the user access matrix — takes no dates. A stock report that shows sales (fast / slow moving, stock cover, turnover) counts the sales in the From / To period, or the last 90 days when you leave the dates blank.
- **Money.** Till bills are GST-inclusive: item-wise figures split each line back into taxable value and GST at the item's rate, exactly as the GST invoice prints them, with the item discount (MRP to selling price) and the bill discount (offers) shown separately. Purchase figures are the GRN's vendor-invoice rates.
- **Blank columns.** A column the ERP does not record stays in the report, blank — for example *Packing Charges*, *Silver Rate / Gram*, *E-Way Bill No* (the ERP does not issue e-way bills), *Target Amount* (no sales targets are kept), clock-in times, or the *IP Address* of an action. Everything else is filled from your records.
- **Codes and names.** A column called *… Code* or *… ID* shows the code; the name column beside it shows the name.
- **On a slow line (297.8).** The list of reports downloads once. After that the Reports menu, the Report Catalog, Ctrl+K and Custom dashboards open without fetching it again, and a reload only checks that it has not changed.
- **Control totals** also run on **Sales Register**, **Stock Valuation Summary**, **GST Document Tax Detail**, **GSTR-1 HSN Summary**, **GSTR-1 B2B / B2C Summary**, **HSN Tax Summary**, **AP Aging** (ties to 2100 GRN Suspense) and **AR Aging** (ties to 1300 Receivables), for the dates and stores you ran them for; with a store chosen, the ledger figure is not compared (the GL holds the whole company).
- **Not built yet (38 catalog rows).** Delivery challans, job work, material issue / receipt, wastage, damage, stock adjustment and receipt notes are documents the ERP does not have yet, so their reports come with those modules; so do the bulk stock upload, e-way bill, lead, opportunity, customer feedback and recruitment reports.

**[report-catalog.md](report-catalog.md)** lists every report with its columns and filters.

**The Trial Balance asks for an "As Of Date"** and starts on today. It shows every posting up to and including that date, so setting it to a month-end gives you that month’s closing position. Every account is listed either way; a date before you started trading correctly shows all zeros.

**The Balance Sheet balances without a year-end journal (340.6).** Its equity section has two rows: **Profit & loss, earlier years** (income less expenses from before the financial year the date falls in) and **Profit & loss, this year** (from the year's first day to the date). Assets therefore equal liabilities plus equity on any date. Nobody posts a closing entry to carry profit forward.


**Stock Ledger** (Reports → Inventory) lists every stock movement — receipts, transfers, sales, putaways, bin moves, production (material issued, goods made: voucher type *ProductionOrder*, the order's number) — oldest first. **Store** is the store the movement happened at and **Location** is where in that store the stock went in or came out: *Main*, *Inward*, *In-Transit*, *QC Hold*, *Damage* or *Purchase Return* (459.3). A line that moved nothing inside its store, such as a bin move, leaves Location blank. Movements posted before this change show a blank Location until an administrator runs the **Stock ledger location** heal (Settings › Data Healer). The **Store (optional)** filter picks one store. **Running Balance** is that item's balance *at that store* after the movement, so it is correct even when you filter by voucher type or date. Report dates show as your local date and time; the CSV export keeps the full timestamp. **UOM**, **Unit Cost**, **Unit Price** and **Tax %** are what the line was posted with, so a later change to the item, its price or its tax does not change them. Every movement posted from 14 Nov 2026 has the UOM and Unit Cost. Unit Cost is the cost the movement was booked at, such as a receipt's purchase rate, a return's original cost, or a finished good's material cost. A movement that books no cost of its own, such as a transfer, a count or a bin move, shows the item's average cost at that moment. **Unit Price** is filled for till sales and sales invoices. **Tax %** is filled for sales invoices, goods receipts, purchase returns and customer returns of an invoiced sale. Lines posted before this change show none of these.

![The report catalog](img/reports.png)

### 9.1a Merge duplicates, order-to-cash mismatches, setup history (Stages 47.13.5, 49.5.5, 47.12.4)

**Merge a duplicate supplier or item (admin only).** Run **Reports → Master Data & Audit → Duplicate Suppliers** (or **Duplicate Items**). Each group has one row marked **Keep**; every other row has a **Merge** button. Click it and type the reason. The merge goes to **Approvals** (*Sent for approval - MMR-...*) and waits for an administrator to approve it (a second one, unless your company lets people approve their own requests); nothing moves until it is approved, and a rejected merge moves nothing. If it can no longer be done when approved (the item took stock meanwhile), the request stays **Approved** and its **Merge error** says why. Once approved, every purchase order, goods receipt, vendor invoice, product picture and other record that pointed at the duplicate now points at the one you kept. Nothing is deleted: the duplicate stays, marked **Merged** and no longer offered for new documents. Posted documents keep the name they were posted with; only their link moves. An item that still holds stock cannot be merged here: use **Merge into...** on its PIM page, which moves the stock and its cost, or bring its stock to zero first. The merge is written to the audit trail, and an administrator can undo it from **Admin → master merges** (`POST /api/v1/admin/master-merges/{id}/undo`): references go back, except any changed again since. Customers are merged in CRM (Possible duplicates), not here. Lines inside a document move too: purchase order items, vendor bill lines, BOM components, price list items, RFQ lines and invited vendors, and every other line list that picks the supplier or item. Stock balances and ledger lines are history and are not moved.

**Order to cash mismatches.** **Reports → Finance → Order to cash mismatches** lists where an order, its shipments, invoices and payments disagree: *Shipped not invoiced*, *Invoiced more than shipped*, *Paid more than invoiced* and *Invoice without order*, each with the quantities, amounts, an owner and a suggested fix. **Dismiss** on a row asks for a note (required) and takes it off the list; set **Include dismissed** to Yes to see dismissed rows with their note and who dismissed them. If the figures change later, the mismatch comes back on its own. When an order's totals agree but its SKUs do not (5 of A shipped, 5 of B invoiced), each SKU gets its own row (*SKU shipped not invoiced*, *SKU invoiced more than shipped*), and an order row names the SKUs that differ. Stock ownership is checked too: *Stock of more than one owner* and *Stock not from the owner* list a location whose stock does not come only from its owner (the one-owner-per-warehouse rule), with the location in the Order column and the owners in the SKU column. Store sales are checked against their events: *Sale without event* is a checkout that completed but whose sale event was never queued; *Event without sale* is a sale event with no completed checkout and no paid cart behind it. Both show the cart in the Order column and look at the last 5 days only. Every open order, shipment, invoice and payment is read (483.10). If a list is too large to read in full (over 50,000 of one kind), a **Reconciliation incomplete** row says which kind was cut short. That row cannot be dismissed, so a short list is never taken as clean. A dismissed row shows **Reopen** (note required) to put it back on the list.

**Setup step history.** On the guided setup (Admin overview), **History** on a step shows each time its state changed - who looked, when, from what to what, and which check failed - and notes added by people. To add a note, type it in **Note** (and a file name or link in **Attachment** if you have one), then click **Add**. History cannot be edited or deleted.

**Cutover migration line and finance checks (Stages 47.12.7 and 47.12.4).** On the Cutover pack, the line *Migration control totals tie to what was loaded* lists each staged import with its stated total, the loaded total, pass or fail and the difference. *Past documents tie out at cut-over* stays open until a loaded history is finished (**Settings → Migration history**). In the guided setup, a step now also shows the Finance start checks that belong to it (open period, INR, accounts, bank, opening balances, ties); a failing one reads **Fix** with the reason and the step is not Ready until it is cleared.

### 9.1b Audit trail — who changed what (406.1)

**Reports → Admin → Audit trail** lists every change in your company's account, newest first: each record created, changed, deleted, restored or removed for good, each status change, and each sign-in, print and report export.

| Column | Shows |
|---|---|
| **When** | Date and time |
| **Module** / **Record type** / **Record** | Where it happened; click the record to open it |
| **Action** | *Created*, *Changed*, *Status*, *Deleted*, *Restored*, *Removed for good*, *Printed*, *Exported*, *Signed in* or the event's name |
| **Who** | The person's user name. *System* is automatic work. *System · shopify_sync* (or another job's name) is a named job. *System · support* is the platform's support team working in your account; the support person's own name is kept in the platform's log. |
| **From** | The device when one was recorded, else *Screen*, *Job*, *Import*, *Webhook*, *Support* or *System* |
| **Old → new** | Each field that changed, for example *mrp: 100 → 120* |
| **Reason** | The reason typed with the change, if any |

**Filters.** **From** / **To**, **Module**, **Record type**, **Record** (a record's number: its whole history at any date), **Action**, **Who** (part of a user name) and **By** (*Person*, *System* or *Support*). With no date and no record, the last 30 days are shown. **Export** works as on any report.

**Who can run it:** roles with the audit log right (Admin, Administrator and Auditor). Other roles do not see it in the list.

**Always complete.** Each row is written in the same step as the change: a change that fails leaves no row, and a change that is saved always has one. Rows cannot be edited, and are kept at least 8 years. The system's own bookkeeping (report runs, a notification's delivery, stock ledger lines) is not listed; the documents it belongs to are.

### 9.2 Custom dashboards — your own charts and numbers

**Reports → Custom dashboards** lists the dashboards you made (**Yours**), the ones others shared with you (**Shared with you**) and nine **Ready-made** ones. Four are about sales: **All sales** (every channel together: net sales, bills and orders, average bill, units, returns, returns %, margin %, units per bill, by day and channel, by store, category and sub-channel, top items, brand by channel), **Store sales** (till bills: the same numbers plus top salesmen, sales by hour, walk-in and known customers, margin % by category), **Online sales** (online orders: by marketplace, returns % by marketplace, the store each order ships from) and **B2B sales** (invoices raised straight to a business: top customers, customers by store). The other four are **Stock** (stock value, units, items low or out, by store and category, slowest stock, units sold by category), **Buying** (purchase orders, ordered and received value, open orders by vendor, orders by status), **Customers** (new customers, new and repeat bills, points earned and used, customers by tier) and **Money** (cash and bank, owed by customers, owed to vendors, postings by account type, expenses by category). **Owner's day** (496.11) has two tables: **Store sales vs the usual weekday** (yesterday's sales, bills and average bill at each store against the same weekday of the last four weeks; a store 30% below or above its usual, or with no sales, is flagged and listed first) and **Needs attention today** (the task inbox's Today queues counted per store, with the oldest and a few examples). To get it every morning, **Copy** it, then **Email me this** → **Daily**. Click one to open it. You see a ready-made dashboard unless your administrator has kept it for some roles.

**How the sales dashboards count.**
- Each sale is counted once, in its **Channel**: *Store* (a paid till bill, at what was paid after offers), *Online* (an online order's lines; cancelled lines and orders are left out) and *B2B* (an invoice raised straight to a business, not one raised from an order, and not a draft or cancelled one). The marketplace or till type is the **Sub-channel**: Amazon, Myntra, *Store bill*, *Till B2B bill* and so on.
- A return is a minus line in the channel of the sale it came from, on the day it was returned. **Net sales** = **Sales** less **Returns**. A rejected or cancelled return does not count.
- All amounts include GST. **Margin %** is worked out without GST, at each item's own GST rate, and only on till bills and their returns, where the cost of each piece is known; where an item's rate depends on its price, the figure is close, not exact.
- You see only the channels your role may read: a role that may not open invoices sees no B2B lines.

**Reading a dashboard.**
1. The figures are for the stores you may see, and money only if your role may see it — a store manager opening the same dashboard as the owner sees their own store. A hidden amount reads *hidden*.
2. Pick the **Dates** (Today, This week, Month to date, Last 30 days, Last month, All dates, or Choose dates), **Stores** (all of yours, one, or several in the store picker, by region or state too), and where the widgets have them a **Brand**, **Category** or **Channel**; every widget follows, except one set to keep its own.
3. A **number** shows the change on the period before (▲ / ▼). Point at a bar, a slice or a dot to see its value.
4. **Click a bar, slice, dot or table row** to see the records behind it — the bills, orders or receipts, each a link to the record. Where a figure has no single record behind it (stock on hand), the click opens that list.
5. The page reloads its figures every few minutes while it is open (an administrator sets how often); **Refresh** reloads now.
6. **CSV** and **XLSX** on a widget download its rows; **PDF** saves the whole dashboard as a landscape A4 PDF; **Email me this** (on your own dashboard) emails it Daily, Weekly or Monthly — each widget as numbers and bars in the email, a report widget as its first 20 rows (only what your role may read), every row in an attached CSV — and the schedule appears under **Reports → Schedules**, where you can pause or run it.
7. **ⓘ** on a widget shows what its figure counts: the period, the store scope, when it was read, the basis (posted ledger, stock ledger or operational records) and who answers for it. The same lines sit in the title's tooltip. When open order-to-cash or stock-ownership mismatches touch a widget's area (and its store, if it has one), the Basis line reads "N open mismatches" instead of the basis; nothing else changes. A widget fed by a report and each executive tile show the same lines, taken from that run: its dates and store, the time it ran, and the report's basis.

**Building one** (if your role may build dashboards — an administrator sets it):
1. **+ New dashboard**, or open a ready-made or shared one and **Copy** it (the copy is yours to change).
2. **+ Add widget**: give it a **Title**, choose **Data from** a dataset (all sales - every channel, sales lines, POS bills, stock on hand, stock movements, purchase orders, goods receipts, transfers, customers, loyalty points, online orders, expenses, ledger postings) or a **report**, then the **Chart** — Number, Bar, Stacked bar, Line, Donut, Table or Pivot — and **By** what (a store, category, salesman, date...; a stacked bar or pivot asks for two). For a date, choose **Per** day, week or month.
3. **Show**: what to add up — *Total of* a value, an *Average*, *Lowest* / *Highest*, a *Count of* rows, *How many different* customers, items..., a *Share (%) of* another figure (returns as a % of sales), or a figure *Per* bill, customer... (sales per bill is the average bill). The last two ask for a second field. Up to three figures side by side.
4. **Only where** narrows it (store *is* Jayanagar, value *at least* 1000...); **Order** and **Show** set the order and how many rows. A number can show the change on the period before. Tick **Keep its own dates and store** to fix this widget's own dates and store instead of following the dashboard's.
5. The **Preview** on the right draws it as you choose. **Add** puts it on the dashboard.
6. On the dashboard, each widget has ◀ ▶ (move earlier / later), − + (narrower / wider), ↕ (height), ✎ (edit) and ✕ (remove). The dates and store you leave set are where the dashboard starts.
7. **Share and home**: share it with **users** (their sign-in names), **roles** or **stores** (everyone working at them), and make it the **Home screen** for roles — those users then see it on Home under the title. Everyone still sees only their own stores.
8. **Save.** Only you (or an administrator) can change it later; others use **Copy**. **Delete** removes it for everyone it was shared with.

### 9.3 Ask — a question about your business (348.1, 348.2)

**Reports → Ask** answers a question typed in plain words. It reads your own reports, with your role and your stores, so it never shows you more than those reports would. No AI service runs and nothing leaves the ERP, unless your administrator has set up the ERP's own model (Admin Guide D.8, 348.3). Then a question Ask cannot read is rewritten by that model first: the **Read as** tag shows the rewrite, and the figures still come from your reports. If your administrator has switched on **Ask uses our AI key** (Admin Guide D.8, 496.12), a question Ask still cannot read goes to your own AI account, which picks one report and its filters: the **Picked by AI** tag names the report, and the answer is that report's first rows, run with your own rights.

1. Type a question and press **Ask**, or click one of the example questions under the box.
2. **Fill-in questions** (470.1, 474.1) sit under the box: ready questions such as **Top [10] [items] [by sales] [all together] [across all stores] [last 30 days]**, **[Sales] [across all stores] [this month]** and **Stock [in every location] [across all stores]**. Each part in a box is a pick list: how many, items / designs / categories / salespeople, by sales or units, all together or per store, which store (or several), which period, which stock location. As you type they change to match your words, with what Ask understood already picked. Change any pick and press the row's **Ask**, or press **Tab** in the box to copy the first one into the box. A fill-in question always gets an answer.
3. The tags above the answer say what it understood: the topic, the dates, the store and the item. When it read your words another way (Hindi, a short form or a slip), the **Read as** tag shows what it read, and **Corrected** lists each word it fixed (*jaynagar → Jayanagar*). If a tag is wrong, reword the question or use a fill-in question.
4. The answer is one line, a few key figures, and the top rows behind them (up to 10; *top 20 items* shows 20, at most 25).
5. **Open …** opens the full report it used; a catalog report opens with the same filters, already run. The buttons beside it open related reports. The chips under them are follow-up questions.

What you can ask:

| Ask about | For example |
|---|---|
| Stock on hand, where it is, what it is worth | *How much gold stock?*, *Where is my stock?*, *Stock value at Koramangala* |
| Slow stock and what to reorder | *What is slow-moving?*, *What should I reorder?* |
| Sales, top items, top customers, margin, returns | *Sales last month*, *Top 5 items this year*, *Margin this quarter*, *Returns last week* |
| Sales by tender (cash, card, UPI) | *HSR Tenderwise Sales*, *payment mode wise sales this month* |
| Stock in one stock location | *Main Location Inventory across all store*, *damaged stock*, *how much is in QC hold at Jayanagar* |
| Money owed, profit, GST | *Who owes us money?*, *What do we owe suppliers?*, *Profit last month*, *GST this month* |
| Open orders and customers | *Open orders*, *How are our customers doing?* |
| What to do next | *How should we grow?* (a few points from your sales trend, slow stock, money owed and margins) |
| Your industry | *What is happening in our industry?*, *gold price trends* |

- **Your own words:** ask the way you talk: *which product sold the most*, *3 best selling items*, *top three*, *what is not moving*, *what should I order*. Hindi typed in English letters works too: *aaj ki sale*, *pichle mahine ka munafa*, *kya mangwana hai*, *udhaar kitna hai*. Short forms (*yday*, *mnth*, *qtr*) and small slips (*slaes*, *yesterady*) are read as the word you meant (462.1).
- **Your business's own words (474.7):** an administrator can teach Ask a word on **Reports → Ask words**, for example *topp* means *top selling product*. Ask reads taught words first, and the **Read as** tag shows the question as it read it.
- **Dates:** today, yesterday, day before yesterday, this or last week, month, quarter or year, *last 30 days*, *past week*, *last 3 months*, *year to date*, a month name (*in October*), a range (*since April*, *April to June*), one day (*3 December*) or a year (*in 2025*, *FY 2025-26*). *This year* and *last year* are the financial year, from 1 April; the first chip under the answer asks again for the calendar year. With no date it uses this month (the last 30 days for top sellers, last month for GST).
- **Top sellers:** *top 3* shows three rows; if fewer items sold, the answer says so. The figures are sales, units and the number of different items. A row is one SKU (*Top selling SKU*, *Top Selling Prod*, *TOPP*). Say *design* (or *style*, *underlying product*) for one row per design across its sizes and colours, *category wise* for categories, *salesperson* for staff; the first chip under a SKU list asks for it by design. *By units* ranks by units sold instead of value. *Per store* (or *store wise*, *separately by store*) ranks the list inside each store: *top 10 designs per store last month* (470.2, 474.2).
- **Store:** name a store or its code; stock value and slow stock then count only that store's stock. A small slip in a store name is read as the store (*Jaynagar*, *Koramangla*). **Several stores:** *HSR and Jayanagar* covers both, one row each. **Or:** *across all stores or HSR and Jayanagar* answers the first and offers the second as the first chip under the answer (470.5, 474.3).
- **Stock in a location** (*Main*, *Inward*, *In-Transit*, *QC Hold*, *Damage*, *On Hold*, *Purchase Return*, or your own by its name) shows that location's stock store by store. When some stores do not use that location, the answer says how many (474.5).
- **Item:** name it (*sales of kurta*); if no item matches, it tries the category. If nothing matches, it says so and answers for every item (*No item matches "zzqxw", so this is for every item…*) (470.6).
- **Nothing found:** when an answer is empty (*No sales this month at HO*), the first chips ask the same question for a longer period and for every store (474.4).
- **Long or pasted questions:** a question copied from a chat tool (*Hi! Can you please provide a detailed breakdown of the top 10 best-selling designs across our HSR and Jayanagar stores for last quarter, ranked by units sold? Thanks.*) is read for what matters; greetings and filler words are skipped. Past 300 letters Ask reads the first sentence it understands, and the box takes up to 2,000 letters (470.6).
- **Industry answers** are general notes on your industry (the industry profile your administrator set) for India, with the date they were written and what they are based on. Treat them as background and check before a big decision.
- **Your rights still apply.** Profit and other finance figures need a finance role; amounts your role cannot see show as •••; a store you do not work at is refused.
- If it cannot tell what you mean, it lists the reports whose names match your words, with example questions, and shows the fill-in questions under the box with what it did understand already picked. The question is kept for 30 days, without your name and with long numbers and email addresses hidden, so an administrator can teach Ask a word for it (474.7).

## 9A. Orders (OMS) — taking and processing customer orders

**OMS → Home** is where the day starts: the four tiles, the buttons for work that needs attention, and the stuck-work queues (§9A.6). **OMS → Orders** shows only the orders list. It is the one screen that follows a customer order all the way through: order → accepted → picked → packed and billed → shipped → invoiced. Each step has a page of its own in the **OMS** menu — **Pending Orders**, **Pick**, **Pack**, **Ship**, **Returns** and **Settlements** (§9A.8–9A.12) — and the Orders page is where you find and change any one order. Orders arrive here from three places, and they all behave identically once they're in:

- a **sales channel** (a marketplace or webstore your administrator has connected),
- **Unicommerce** or another OMS middleware, if that's how your orders are routed,
- or **by hand**, using the panel described below.

### 9A.1 Placing a manual order

Use this for a phone order, a walk-in wholesale order, a replacement, or anything a channel didn't send you.

1. Go to **OMS → Orders** and click **+ New Order** at the top right. The manual order form opens as its own page (**Orders › New manual order**).
2. Fill in:
   - **Customer name** and **Customer phone** — both optional, but they're what makes an order findable later. The phone box only accepts digits, `+`, `-`, `(`, `)` and spaces; it won't let you type letters.
   - **Source** — defaults to "Manual". Change it if you want the order tagged as coming from somewhere specific (a phone line, a trade counter, a particular salesperson).
   - **Reference** — optional, but useful. It's your own order number for this order. If you send the **same reference twice, you get the same order back rather than a duplicate** — so a double-click or a retried entry can't create two orders. The screen then says **Existing Order** and names it, instead of "created".
   - **Customer PO / reference** — optional. For a business customer, their own purchase order number (e.g. *PO-4500123*). It is shown on the order, copied onto the invoice raised from it and printed on that invoice, and **Reports → Sales → Sales by Customer Reference** finds every order and invoice for it. Change it later with the order's **Edit**. A sales invoice made directly (Financial Accounting → Sales Invoice → **+ New Sales Invoice**) has the same **Customer PO / Reference** box.
   - **Payment** — Confirmed (paid), Pending, or Cash on delivery. **Confirmed** and **Cash on delivery** go straight through; **Pending** puts the order On Hold (*PAYMENT_PENDING*) until you edit it to Confirmed once the money arrives.
   - **Address line 1** and **PIN code** — **required.** The order engine has to know where it's going, and stock sourcing and couriers go by the 6-digit PIN code. **Address line 2**, **City** and **State** (picked from the list) complete it; the order shows them together as *Ship to*.
   - **Pickup at store** — optional. For a customer who collects from a store, pick the store instead of typing an address: the address boxes hide and the store's own address is used. The store needs a PIN code under **Locations**. The order goes to that store when it has the stock; otherwise another store packs it and ships it there (§9A.11a).
3. Add items with **+ Add item**: find the item by its **Design ID**, **Combination ID** or **barcode** (letters are fine, e.g. *D100000* or *100000D*; the item name is not searched here). Picking it fills **Available** and **Unit price**:
   - **Available** is the quantity you can sell across every store and warehouse, because the order is sourced from whichever one can fill it. Hover over the number to see it by store. A red **0** means nothing is sellable anywhere, and the order will be refused for stock.
   - **Unit price** comes from the item's sale price, or its MRP if it has no sale price. Change it if you agreed a different price.

   Then set the quantity.
4. Click **Create Order**. The confirmation names the order by its number — `SO/<store>/2627/00001`, from the store that fulfils it — and you're back on the Orders console, with the order in its **Orders** table. That number is what the Orders table shows, and searching for it finds the order.

**A manual order skips Pending Orders.** You keyed it in, so you have already accepted it: once its stock is reserved it goes straight to **Pick**. (A channel order waits on **Pending Orders** for someone to accept it — §9A.8.)

**What happens the moment you click it:** the order goes through exactly the same engine a marketplace order does — stock is checked and **reserved**, the order is allocated, and any hold rules your business has configured are evaluated. This is deliberate. A manual order is a real order, so it can't be allowed to skip the checks a channel order goes through.

That also means a manual order **can be refused**, and the most common reason is *"insufficient stock for reservation"*. That isn't a bug — it's the system declining to promise stock you don't have. Check **Inventory** for that item, receive the stock in (§6), and try again.

### 9A.2 Finding an order, and seeing that it reached the ERP

**If you know any identifier at all, use Search.** It is the first box in the filter row above the Orders table. It searches, in one go: the ERP's own order id, the channel's order id, an **AWB / tracking number**, the **customer's phone number**, the customer's name, and any **SKU** on the order. Each result tells you *which* of those matched, which matters when a SKU search returns forty orders. Type the number the customer read out over the phone and you will find their order.

**If you're working a queue rather than looking for one order, use the filters.** Beside **Search**, in the same row, are the filters: **Channel**, **Status**, **Hold reason**, **Location**, a **From/To** date range, and **SLA breach over** (1 hour / 4 hours / 24 hours). Each dropdown shows a count next to every option, so you can see how much work is behind a filter before you pick it. **Clear filters** resets them.

For a daily starting point, open **OMS → Home**: **Allocation or payment holds** and **Overdue open orders** open the Orders table with that filter set; **Pending Orders** opens that page (§9A.8); **Unmapped channel items** opens **OMS settings** (§9A.13), where the mapping exceptions are. Open an order to see its linked fulfillment tasks, bookings and invoices; those links search the saved record directly. An order without a linked record has not yet produced that downstream step.

**Two phone numbers on an online order (215.15).** The order keeps the customer's phone cleaned (*9876543210*) and, when the website or marketplace sent it another way (*+91 98765 43210*), shows **Sent as** under it. The bill, the till search and Sales History use the cleaned one. A number from abroad is stored with its country and shows on the bill with its code (*+447700900123*).

Filters you use repeatedly can be kept: set them up, then **Save this view** and give it a name. It reappears in the **Saved views…** dropdown. Views are private to you.

**Did my marketplace order actually sync in?** Every order — however it arrived — has a **Source** column showing the system it came from and, underneath, **that system's own order id**. Find the channel's order number there and you have your answer; if it isn't there, it hasn't arrived. You don't need anyone to check a database for you.

**The four tiles on OMS → Home** are live counts, each of which you can click to open the report behind it: integration exceptions, SLA breached, allocation pending, and reconciliation variance.

### 9A.3 Processing an order through to invoice

The Orders table is a working queue. Read a row left to right: order id (with an **Expedite** badge if it's been prioritised — expedited orders sort to the top), source, customer, status with its hold reason, line count, allocated location, age, and value.

**Own-channel orders and returns (140.12).** Website, phone and WhatsApp orders (a channel of your own with no marketplace connector) need no answer pushed back - like Manual they no longer wait in **OMS › Unsent answers**; an older one there clears with **Retry**. On a shipped order, **Return / RTO** raises the return on the order itself: the units coming back, and for a parcel that came back undelivered, **RTO** with its booking. Leave **Back to store** blank and the return is routed to the nearest store by the delivery pincode. A cancelled prepaid order has **Credit note**. The Returns screen's check finds a shipped online order through its invoice.

**To act on one order, click Open.** That gives you the whole order on one page: every line with its own status and allocated location, the reservations behind it, fulfillment tasks, shipments, invoices, returns, refunds, the notification log, and the full audit trail.

Across the top of that page is the action bar:

| Action | What it does |
| --- | --- |
| **Accept - send to Pick** | The next step for a **Reserved** order — the same as **Accept** on Pending Orders (§9A.8): one pick task per location holding its stock, the order becomes **Released**, the tasks appear on **Pick**, and a channel order's channel is told. Clicking it twice does not create a second set. Only shown while the order is Reserved. |
| **Convert to bill** | For goods your store already has in hand (a customer at the counter, a store pickup). On a **Reserved** or **Released** order it accepts the order if needed, picks and packs everything of the order at your working store by SKU, puts it in its package and makes the **OMS bill**, which takes your store's next till bill number, so the till sequence continues (346.8). Lines at other stores stay on **Pick**. Handover is unchanged: a courier order still ships on its manifest, and a pickup is collected with its code. Clicking it again shows the same bill. Only shown while the order is Reserved or Released. |
| **Book shipment** | After a task is packed with no courier yet, opens **OMS → Ship** at that parcel with its PIN filled and the cursor in its **Courier** box (§9A.11, 57.26(h)). It is hidden when a live booking already exists or the order has shipped. |
| **Release hold** | Clears a hold and re-allocates. Only shown while the order is On Hold. |
| **Hold** | Stops the order. Asks for an active Hold reason code, which is recorded. |
| **Edit** | Change the customer, phone, shipping/billing address or payment status (leave billing blank when it is the shipping address). **Saving re-runs the same checks a new order goes through** — so if your edit leaves the order unfulfillable (an address with no PIN code, say) the order is placed On Hold with the reason, rather than saved silently broken. |
| **Reallocate** | Re-runs allocation for lines that haven't been picked yet, letting the engine pick the best location again. Not on a **Released** order: reject its pick task instead. |
| **Switch facility** | Same, but you name the location. Lines already dispatched, cancelled or returned are left alone — the goods have physically moved. On a **Released** order it moves the open pick tasks to that store, which must have the stock (an owner's order: the owner's own stock). The move is shown under **Route**. |
| **Expedite / Set Normal** | Flags the order as urgent. Expedited orders sort to the top of this queue **and** to the top of the warehouse's picking worklist. |
| **Split selected lines** | Tick **split** next to the lines you want fulfilled separately, then click this. They become an independent fulfilment group, picked and shipped on their own. It stays **one order** — one order id for the customer, one invoice chain. You can't split every line out; at least one has to stay. |
| **Cancel order** | Asks for a cancellation reason code. Not offered once an order is Shipped, Delivered, Closed or Cancelled. |

**Holding a single line** rather than the whole order: in the Lines table, click **Hold line**. The order keeps moving; only that line stops, and the stock it was holding is released back into the pool so another order can use it. **Release line** puts it back — re-reserving the stock if it's still available, or leaving the line Pending if it isn't (which is honest: it won't claim stock that no longer exists).

If an action is greyed out, the order has reached a status that closes it (Shipped, Delivered, Closed, Cancelled). An administrator can reopen any of these by configuring a Status Transition Rule.

**Once an order is Released**, the warehouse is already picking it, so **Hold**, **Hold line**, **Reallocate** and **Split** are refused with a message saying so. **Edit** (address, contact) and **Expedite** still work. **Switch facility** moves the open pick tasks to the store you name. **Cancel order** still works until anything is packed: the open pick tasks are stopped (they leave **Pick** — put back anything already picked) and the reserved stock is released. Once a task is **Packed**, cancel is refused — let it ship and raise a return, or mark the shipment RTO. **Edit lines** is described in §9A.7. If the location cannot fulfil it, **Reject** the task on **Pick**; the system re-routes it to the next store the allocation rules choose.

**Acting on many orders at once:** tick the checkboxes in the Orders table — the header checkbox selects the whole page — and a bar appears with **Release Hold**, **Hold** and **Cancel**. Each order is still checked individually, so a mixed selection does what it can and tells you exactly which orders refused and why (an order that has already shipped can't be cancelled, and says so).

**Route.** Once a store rejected a pick task or someone moved it, the order page shows **Route**: each move (when, from, to, why, by), where each open task would go if it were rejected now, and why each other store was passed over.

### 9A.4 The full order-to-cash walkthrough

1. **Order arrives** (channel, middleware, or the manual panel above). Stock is reserved automatically.
2. **Clear any hold.** An order sitting On Hold does not progress. Open it, read the reason, fix it, click **Release hold**. Working a backlog? Filter the queue by **Status = On Hold**, or by the specific **Hold reason**, tick the ones you've resolved and release them together.
3. **Accept it.** A channel order waits on **OMS → Pending Orders**: **Accept** sends it to Pick and tells the channel (§9A.8). A manual order skips this step.
4. **Pick.** On **OMS → Pick** the order's task is waiting at the location holding the stock, expedited ones first. **Pick**, scan each unit, short-pick what cannot be found (§9A.9). Warehouses using wave or mobile picking do the same from those screens.
5. **Pack, bill and label.** On **OMS → Pack**, scan each unit into the box, then **Pack, bill and label**: the package, the **OMS bill** (the customer's GST invoice) and the courier booking with its AWB are made in one go (§9A.10). Print the bill for the box and the label for the outside.
6. **Ship.** On **OMS → Make manifest**, make the manifest for that courier and store; on **OMS → Manifests**, raise the **gate pass** for the vehicle, then **Hand over**. The booking becomes **Handed Over** and, when every task has dispatched, the order becomes **Shipped**. **In-Transit** and **Delivered** are later tracking steps on **OMS → On the way**. Handover takes the shipped quantity out of stock (§9A.11). If the location no longer holds what a task ships, the handover is refused (*mark the rest short first*): short-pick the missing units, then hand over.
7. **The ERP bill.** Handing over makes the **ERP bill** — a posted Sales Invoice — from each parcel's OMS bill, carrying the OMS bill's number (§9A.10). You do not raise or post an invoice for these orders yourself. Settle it when the customer has paid. Notifications show what actually happened: **Queued** (waiting to be sent), **Retrying** (the provider could not be reached; it tries again), **Accepted** (the provider took it, delivery not yet confirmed), **Delivered** or **Failed** (the provider's own answer, or Failed after every retry), and **Skipped-…** when nothing was sent (no template, no channel set up, a sandbox client, or sending switched off). **Sent** appears only on notifications from before this change — it meant "tried", never "delivered". Tell a customer a message reached them only when it says **Delivered**.
8. **Delivered.** Click **Delivered** on the booking (**OMS → On the way**) when the courier confirms delivery; that event moves the order to Delivered.

On **OMS → Settlements**, a manual settlement lets you add real saved channel orders one by one (§9A.12). Changing the channel clears the selection. Do not enter a payout until you have the provider's settlement evidence; this picker alone is not a reconciliation.

If you're comparing this to how Unicommerce or a similar OMS describes the same flow: their "sale order → accept → picklist → invoice → manifest/dispatch" maps onto steps 1–7 above, and their invoice at packing is the OMS bill. The vocabulary differs; the sequence doesn't.

### 9A.5 Invoicing a customer in a foreign currency

Nothing here changes unless you actually set a currency other than your own on a document — if you only ever invoice in your own currency, skip this section entirely.

**Purchase order currency after receipt.** Once goods are received against a PO, its Currency and Exchange Rate are locked; raise a new PO if they were wrong.

**Raising the invoice.** Set **Currency** on the invoice. Leave **Exchange Rate** blank and the rate is looked up automatically, using **the invoice's own date** rather than today's — so back-dating an invoice does not quietly apply this morning's rate. Enter a rate yourself when a contract fixes one; what you type wins.

The invoice keeps the amount you agreed in the customer's currency. Behind it, the accounts record what that is worth in your own currency at that rate. Both numbers matter: one is what the customer owes, the other is what it is worth to you.

**When the customer pays.** Settle the invoice as normal. Two optional details are worth supplying, because between the invoice date and the payment date the rate has almost certainly moved:

- **Settlement date** — the day the money actually reached you. Fill this in whenever you are entering a receipt a few days after the fact, so the rate used is the one that applied on the day rather than today's.
- **Exchange rate** — the rate your bank actually gave you, from the remittance advice. This beats any stored rate; without it the difference simply hides somewhere else in your accounts.

The difference between what you booked and what you actually received is recorded automatically as a foreign-exchange **gain** or **loss**. You do not calculate anything, and you cannot get it wrong by settling late — you just tell it the date and, if you have it, the rate.

**Why the amount you receive may differ from the invoice.** A $1,000 invoice raised when the dollar was 83 and collected when it was 85 brings in ₹85,000 against ₹83,000 booked. That extra ₹2,000 is a genuine gain and appears as one; it is not an error in the invoice. The reverse happens just as often.

**Seeing where you stand.** Under **Reports**, in the Finance category:

- **Open FX Exposure** — every unpaid foreign-currency invoice and what it is worth at today's rate. Worth a look before a large receipt.
- **FX Gain/Loss Register** — every exchange gain and loss that has been recorded, and which document caused it.

If your finance team runs a month-end revaluation, open balances get restated then too; that is described in the Admin Guide and is not something you need to do yourself.

### 9A.6 Stuck work, and an order's whole story

On **OMS → Home**, after those buttons, five more each show how many orders are waiting:

| Queue | What lands in it | What to do |
|---|---|---|
| **Stuck payments** | Open orders whose payment is still Pending after 30 minutes | Confirm the payment (Edit → Payment status) then release the hold — or cancel the order |
| **Carrier exceptions** | Packed tasks with no carrier booking for 4 hours; bookings with no carrier movement for 48 hours; RTO parcels not yet received back | Book the courier on **Ship**; chase the carrier and record tracking or RTO on **Ship**; receive the RTO and run its return QC |
| **Returns and refunds** | Return requests open more than 2 days; refunds waiting more than 1 day | Approve or reject, schedule the pickup, run QC, approve or process the refund |
| **Settlement** | Payout lines in Variance or Disputed; shipped channel orders with no settled payout after the aging period | Raise a dispute, write the variance off with a reason, record the corrected amount, or import and reconcile the payout file |
| **Channel changes** | Edits, cancellations and refunds made in the web shop after picking started (§9A.14), and marketplace cancellations that could not be applied (§9A.15) | Change the order by hand, then mark the row done. |

A queue holding more than 1,000 rows shows its count with a **+** (*1000+*) and lists the oldest 1,000, so the longest-waiting work is never the part left out. Clear those and the next ones come up. Click a button to list its rows, oldest first: the order, why it is there, since when, for how many hours, the next step, and the document to open. Click the order to open it. The same queues appear in **My work** (§10) for anyone allowed to read orders.

**The order screen** now opens with a **Next step** line — the step the system will actually accept next (for example *Confirm payment*, *Accept - send to Pick*, *Book shipment*, *Record delivery or RTO*, *Work the return*) with its button. Below the lines, the **Timeline** lists everything that happened to the order in date order: received, notifications, pick tasks, status changes, bookings, invoices, returns, refunds, replacements and each recorded change with who did it. The section-by-section tables are still there under **Related documents by type**.

**Returns and refunds on the order.** A return or refund raised against the order's invoice is listed on the order itself and counts in the **Returns and refunds** queue — you do not need to look it up separately.

**Who did each step (370.24).** Approve, reject, receive, QC and each refund step record the person signed in, whatever name the screen sends.

**Channel connectors** (on **Setup → OMS → OMS settings**, §9A.13) shows one state per marketplace channel (402.13), the most urgent first:

| State | Means | What to do |
|---|---|---|
| **Not connected** | No credentials yet | An administrator adds them |
| **By file** | No credentials, but a file layout is saved | Use **Files** (§9A.16) |
| **Sign in again** | The marketplace refused the keys | An administrator saves new credentials |
| **Stock held** | A stock push would have emptied many listings at once | Check stock; an administrator sends it once (Admin Guide B.3.20d) |
| **Paused** | Order pull or stock push is paused on the channel | The line under the state says which |
| **Map SKUs** | Orders brought SKUs the ERP does not know | Map them under **SKU exceptions** |
| **Waiting** | Connected, no sync has run yet | None |
| **Failing** | The last sync failed, or half of the last day's did | Read the error under the state |
| **Live** | Syncing | None |

Under the state is the last sync's time, with the error of a failed or held sync (passwords and tokens are masked). **N not sent** counts listings the marketplace refused at the last stock push; point at it to see their SKUs. **24h failures** counts failed syncs in the last day. A push of 200 Amazon listings or more goes as one feed (402.2). Until Amazon has worked through it, **Push ATS** says so; push again later. Its refusals then count under **N not sent**.

**Bundles** are on **OMS settings** too (§9A.13). **Manage definitions** lists your bundles. To make one, click **New Product Bundle**, pick the **Bundle SKU** (the item customers order), a name, the fulfilment and pricing modes, then under **Components** click **+ Add Line** for each item in the bundle with its **Quantity**. The list shows the components as *SKU × quantity*. A bundle cannot contain its own SKU.

### 9A.7 Changing an order: lines, cancelling after release, reship and replacement

**Edit lines** (order Draft, On Hold, Reserved, or Released with nothing picked yet): change a quantity or price, tick **Remove**, or add a line (item code, quantity and unit price). Give a **reason** — it is kept on the order's history. On **Save line changes**:

- extra stock is reserved for any increase, and released for any decrease or removed line, in one step — if there is not enough free stock, nothing changes and you are told how much is available;
- the order total is recalculated; if the payment was **Confirmed** and the new total is higher, the order goes **On Hold** for payment (confirm the extra amount, then release); if it is lower, the order shows **Refund the difference** with the amount;
- a **Released** order goes back to **Reserved** and its untouched pick tasks are cancelled — **Accept** it again (Pending Orders, or **Accept - send to Pick** on the order) so the warehouse picks the edited lines. The channel is not told twice.

Lines cannot change once the warehouse starts picking, once the order is invoiced, for a line that is part of a bundle, or if the change would remove every line (cancel instead).

**Substitute (73.4.2.5).** When an item has a **Substitute item** set (on the item), each unshipped line of it shows **Substitute** on the order. Press it and confirm: the line is swapped for the substitute at the same quantity and price, stock is reserved for the new item and freed for the old one, and the swap is kept on the order's history as a line change. The same limits as **Edit lines** apply.

**Payments (73.4.2.3).** The order's **Payment** shows its state, with any amount refunded and any chargeback under it. Buttons on the order record what happens to the money:

- **Capture payment** (payment not yet Confirmed): the customer has paid. Give the payment reference if you have one. The payment becomes **Confirmed**; an order on hold for **Payment not confirmed** is retried at once.
- **Refund** (payment Confirmed): enter the amount paid back and a reference. Part refunds add up; you cannot refund more than was paid. When all of it is refunded the payment shows **Refunded**. This records the refund - the money itself goes back through your payment provider or a credit note.
- **Chargeback**: the customer's bank took the payment back. Enter the amount and the bank's reason. Then press **Chargeback won** (the payment stands) or **Chargeback lost** (the payment shows **Charged back**) when the bank decides.

Each step is on the order's **Timeline** with who did it.

**Promise date (Stage 148.27).** When your administrator has switched it on, each order line shows a **Promise** date with a short reason, for example "2 in Mumbai, 3 on PO-123 due 3 Nov". It is read from stock, confirmed purchase orders and transfers on the way, plus courier days, and skips closed days. Nothing is reserved by it. **Reports → Sales → Late promise lines** lists lines past their date. The order itself shows **Promised**: the latest line date, or which items have no date yet. On **New Order** a **Promised** column shows each line's date as you type the quantity.

**Backorders and preorders (73.4.2.2).** You can take an order for stock you do not have yet: it is held as **No stock to reserve** (waiting for stock), and its **Promised** date tells the customer when. When stock lands, **OMS → Pending Orders**, **On hold** list, **Retry all waiting for stock** retries every waiting order, oldest first, so the earliest customer gets the stock; the message says how many were reserved and how many still wait. If your administrator switched on **Release backorders when stock lands**, this runs on its own every 15 minutes.

**Hold a piece for a customer (Stage 148.41).** When it is switched on, open **Serial numbers** and press **Hold piece**. Enter the item, the piece, the customer, a **Hold until** day if you want one, and an **Advance** if the customer pays one. Everyone else is stopped at the till, in picking and on dispatch; the named customer's sale uses the piece. Press **Release** on a held row to free it. When the day passes the piece is freed on its own; any advance stays on the customer's account.

**Reship / replace** (order Shipped, Delivered, Closed or Dispatched): choose **Reship** to send the same goods again (lost or undelivered) or **Replacement** for the same or an exchanged item (damaged or wrong). Enter how many of each shipped line to send again — never more than shipped, less anything already sent again — and a reason. The new order is **free of charge**, ships from available stock like any order, shows **Reship of** / **Replacement of** the original, and the original lists it under **Replacements and reships**. Clicking **Create order** twice returns the same new order. Collect the damaged or wrong goods with a return request.

### 9A.8 Pending Orders — accept or reject a channel order

**OMS → Pending Orders** lists the orders waiting for your answer: marketplace and website orders whose stock is reserved, oldest first. Nothing is picked until you answer. (Orders keyed in on the Orders page skip this — §9A.1.)

- **Accept** sends the order to **Pick** and tells the channel it is accepted.
- **Reject** asks for a reason (from your **Cancellation** reasons), cancels the order, releases its stock and tells the channel.
- **Owner** (only where WMS is in use) sets the 3PL client whose stock the order is picked from (§7.2).
- **Open** opens the order itself.

To answer many at once, tick them — the header box ticks the page — and use **Accept** or **Reject** in the bar that appears. Each order is checked on its own, and the message names any that were refused and why. An order marked **Changed after acceptance** was accepted before and then edited; accepting it again re-releases it without telling the channel a second time.

**OMS → Unsent answers** lists every answer the channel did not get: **Not connected** (the channel is not set up — add it under **Setup → PIM → Channel** with its credentials) or **Failed** (the channel refused it after every retry; the reason is shown). Fix the cause and click **Retry**. Amazon and Flipkart take accept / reject in their own seller portals, so their orders show **Not supported** and you answer them there. On a test or training server nothing is sent and the answer shows **Simulated**.

**Accept orders automatically.** A business that does not want this step turns on **Accept channel orders automatically** (**Settings → Configuration → OMS**): channel orders are then accepted as they arrive and go straight to Pick.

**OMS → On hold** is every order that arrived but could not be reserved yet: **No stock to reserve**, **Payment not confirmed**, **Address incomplete** or **An item is not mapped**. So a marketplace or website order is always on this page from the moment it comes in - waiting for your answer on **Pending Orders**, or on **On hold**. An order held for **Over credit limit** shows its owner and since when; it has no Retry, because the Store Manager approves its release in the approval inbox. An order held for **Risk check** (73.4.2.4, when your administrator switched it on) shows why under the badge, for example "COD above 5000" or "blocked PIN code"; call the customer, then press **Release** and confirm, or cancel the order. Releasing records your name on the order. An order held for **Buyer asked to cancel** (402.14) is a marketplace order whose buyer wants it cancelled: see §9A.15. An order held for something else first (payment, say) that also tripped the risk check stops at **Risk check** when that hold is released. Fix the cause (receive the stock, confirm the payment on the order's Edit, complete the address, map the channel SKU in OMS settings) and click **Retry**: the stock is reserved again and the order moves to **Pending Orders**; if it cannot be, the message says why it is still on hold. **Open** shows the order.

### 9A.9 Pick

**OMS → Pick** is the picking worklist: every task with something left to pick, **Expedite** first, then oldest first. Each row shows the **order number** first, then who it is for, the channel and its number, and the task's own id; **Items** lists each item with its quantity and full detail (Design No, Combination ID, barcode, every attribute); then the store, how many units are left to pick, and how long it has waited (375.2, 375.3). Every OMS page shows an order the same way, number first. Pick, Pack and Ship show the tasks of the store picked at the top of the screen; pick **All stores** there to see every store, and **Location** then filters to one.

**Bins on the pick screen (140.12).** The scan panel shows each line's **Bin** with its zone / aisle / rack, from the task's bin reservation. Scan the **bin label** first, then the items: an item that is not in that bin is refused ("TEE is not in bin B2 - it is in B1"). The printed **Pick List** has the same **Bin (zone/aisle/rack)** column. A **wave** pick confirmed on Mobile Picking counts as picked on each order of the wave, so they go on to Pack and the bill. Units picked for an order but not yet shipped are no longer listed as waiting for put-away.

1. **Pick list** prints the task's pick list (its layout is on **Setup → Printing → Templates → OMS**).
2. **Pick** opens the scan panel above the list. Scan each unit's barcode (or type its code and press Enter). Each scan counts one unit; a code that is not on the task says which item it is and is refused. A tracked item's **piece code** counts its unit and names the piece, so dispatch books that piece's cost (§6.15). A piece not in stock, at another store or on another open task is refused. **With a scanner in hand you need not touch the list**: the **Load order** box at the top takes the pick list number (the task), the order number or the channel's own order number - scan it or type it and press Enter, and that task's scan panel opens; then scan the items. A number that is not on the worklist says so (the order is not accepted yet, or is already picked); if its task is at another store, it names that store ("... is at GUIDE-TS2. Switch the store at the top to pick it."). Pack has the same box.
   **No barcode on the goods?** OMS never needs one. Click **Without barcode** beside the scan box, type the **SKU** (the item code, the Combination ID the order was saved with) and the **Qty**, then **Pick**. Leave Qty blank to pick all that is left of that line. It counts like that many scans: more than the line has left is refused, and an SKU that is not on the task is refused. A piece code is still scanned one piece at a time. **Cancel** puts you back in the scan box.
   **The line table** shows each item as a row of plain columns: **Item** (its name), **Design No**, **Combination ID**, **Barcode**, then one column per attribute the task's items have (**Colour**, **Polish**, **Size**, ...), so you can match the piece in your hand without opening anything (374.2). **Pick** at the end of a line picks everything the line has left in one click, with no scan and no typing (374.1); use **Without barcode** for part of a line.
3. If the rest of a line cannot be found, **Short-pick** it with a reason. Its reserved stock is released. If your business holds short picks (Admin Guide, Settings → Warehouse), the missing pieces also go under a *NOT-FOUND* hold, out of sale, and a **Count** task for that bin appears in the Warehouse Cockpit; the count result (Cycle Count, no difference or the approved difference) releases the hold and closes the task.
4. When every line is picked or short-picked, **Go to Pack** takes you to the same task on Pack.

**Reject** asks why: **Not on shelf**, **Damaged**, **No staff**, **Store closed** or **Other**, with an optional note. The task moves to the next store the allocation rules choose, never back to a store that rejected the order, and the message says where it went. If no store has the stock, the order waits for stock on **Pending Orders** (**Retry** there, or the automatic retry, sends it back to Pick). After two moves (an administrator can change this) it waits for a person. **Not on shelf** and **Damaged** also hold that quantity at your store, out of sale, and raise a **Count** task; the count releases it. A moved task shows **Hop 1**, **Hop 2** (or **Moved** when a person moved it). **Reports → OMS → Hop report** shows, per store, its pick tasks, how many came by a hop, how many it started and the average minutes to start, its rejects by reason, its reject % and the orders waiting now after its reject; **View Details** lists that store's rejects. **Store scorecard** (same place) shows each store's reject % over the last 14 days (the administrator can change the period), worst first; **Ranked lower** means new orders and hops go to other stores first while the rate stays high (the administrator sets this; it is off until then). A task in a WMS wave shows its wave instead; pick it on **Mobile Picking** (the button at the top, shown where WMS is in use). **Close** shuts the scan panel; it comes back on its own if you refresh while it is open.

### 9A.10 Pack — and the two bills

**OMS → Pack** lists the tasks that are fully picked, with the same **Order** and **Items** columns as Pick. **Pack** opens the scan panel: scan each picked unit into the box, or click **Pack** at the end of a line to pack all of it (374.1); the lines show the same item columns as Pick. A piece code not scanned at Pick can be scanned here. **Without barcode** works as on Pick: type the SKU and the Qty (blank = all picked and not yet packed). When everything is in, enter the box's **weight** (if you weigh it), tick **Bill and documents are in the box** if your business checks that, and click **Pack, bill and label**. In one go it:

1. marks the task packed,
2. makes the **package**,
3. makes the **OMS bill** for what is in the box, and
4. books the courier — the first courier that serves the order's PIN code — with its **AWB**.

Then **Print bill** prints the OMS bill and **Print label** the courier label; each shows what it will print first, with **Print** and **Close**. If the label printer cannot be reached, the label stays on screen so the AWB can be read off it. If no courier serves the PIN (or the order has none), the parcel is still packed and billed, and waits on **Ship → Book the courier**. A run that stopped part-way shows **Packed - not booked** on Pack; **Finish** runs the rest.

**Two bills, one sale.** The **OMS bill** goes to the customer in the box. It takes the next number in the shipping store's till bill series, so till and online bills run in one sequence (346.8; a business that turned **OMS bills on the store's till bill series** off keeps its own series, **OB/<store>/2627/00001**), and **its number is the GST invoice number**. When the parcel is handed over (§9A.11), the **ERP bill** — an ordinary Sales Invoice — is made from it with the same lines, the same tax and **the OMS bill's number**, and posted. Only the ERP bill posts to the accounts, so GST counts the sale once, under the OMS number. Find either on the order (**Related documents**) or in their lists (Setup → OMS → OMS settings → OMS Bill; Financial Accounting → Sales Invoice). A package billed before this change keeps the Sales Invoice it was billed with. The shipping charge of the order is on the first OMS bill only, as its own line with its own GST, and the ERP bill and the printed bill carry the same line, so the printed total is what posts (Stage 148.46).

### 9A.11 Ship

Shipping is four pages under **OMS**, in this order:

- **Ship** (*Book the courier*) — packed parcels with no courier. Check the **Pincode**, leave **Courier** blank for the first one that serves it (or type one), **Book**. A parcel that already has a live booking is refused (`INTEGR-4719`): use that booking, or cancel it first. Bookings are made only here and on Pack; the Logistics Booking list has no **New**.
- **Make manifest** — booked parcels, grouped by courier and store. **Print label** for each (it shows the label first); a parcel whose label was not printed is held out of the manifest. **Make manifest** groups the rest. A manifest and a package are numbered from their store's series (`MAN/JAY/26/00001`, `PK/JAY/26/000001`; admin guide, Number series).
- **Unconfirmed** next to an AWB means the courier did not answer after the booking was sent, so it may have the shipment. Nothing is ever booked twice: trying again first asks the courier by the booking's reference and keeps the AWB it already gave. A courier that cannot be asked refuses the retry until you click **Resolve**: find the reference on the courier's portal, then type the **AWB found** there, or tick **Not booked there** (the next try books it). Resolving needs permission to edit courier bookings and is recorded in the audit log. A pickup request or a cancellation sent to the courier keeps the same guard: one that got no answer is held as unconfirmed (`INTEGR-4720`) until it is resolved as done or not done from the courier's portal, and one already done is never sent twice. On each booked parcel, **Pickup** (a pickup name and the date and time) asks the courier to collect it, and **Cancel** cancels the shipment at the courier after you confirm. A parcel with a pickup shows **Pickup** and its reference; one cancelled at the courier shows **Cancelled at courier**. **A booking no courier holds** — made with **Book** here, or at a courier this app is not connected to (only Delhivery and Shiprocket are) — has its **Pickup** saved here (**Pickup by hand**) and its **Cancel** done here (**Cancelled**); nothing is sent to a courier (376.1). A cancelled parcel leaves Make manifest and goes back to **Ship** to be booked again. If the courier did not answer, the row shows **Unconfirmed pickup** or **Unconfirmed cancel** with a **Resolve** button: look the parcel up on the courier's portal, then type the pickup reference (or tick **Not scheduled there** / **Not cancelled there**) and save. Until then the same button is not sent again.
- **Manifests** — the open manifests. **Gate pass** asks for the collecting vehicle's number and the driver, and issues the pass. **Hand over** dispatches every parcel on the manifest, closes the gate pass, makes each parcel's ERP bill and moves the order to **Shipped** once all its parcels have gone. Handed-over manifests are under **Handed over**.
- **On the way** — parcels with the courier: **In transit**, **Delivered**, or **RTO** with the courier's reason. Delivered and returned ones are under **Delivered and returned**.

### 9A.11a Store pickup

A pickup order is picked and packed like any other. Packed at the pickup store, it skips the courier: Pack shows **Print bill** and **Go to Store pickup**. Packed at another store, it is booked and handed over to the courier as usual, addressed to the pickup store.

**OMS → Store pickup** (shortcut `PKUP`) has two lists; **Location** narrows both to one store:

- **Coming to the store** — parcels on their way from another store. When one arrives, **Received**. Once every parcel of the order is in, it moves to Ready.
- **Ready for pickup** — orders waiting for the customer, with how long they have waited. The customer got a 6-digit pickup code when the order became ready. **Collected** asks for that code; a customer without it shows ID: tick **Checked ID** and type who collected. A wrong code is refused.

**Collected** hands the order over: it is dispatched, billed and marked **Delivered**. A pickup order never moves to another store by itself; if the store rejects it on Pick, a person decides.

### 9A.12 Settlements

**OMS → Settlements** is the marketplace payout list, with **+ Reconcile Payout** (a payout you already have the figures for). **OMS → Settlement reconciliation** works line by line: **Import / View Settlement Lines** to bring in a marketplace's settlement file, **Run Auto-Reconcile** to match each line against what was billed, and the queue of lines outside tolerance with **Dispute**, **Resolve** and **Write Off**. A payout is reconciled once: **+ Reconcile Payout** with a Settlement ID already reconciled is refused, and each line is cleared once, however many times it is clicked. An order is settled once too: a payout naming an order already settled under another Settlement ID is refused, and the message names that settlement - record a part payout or an adjustment for that order as a settlement line instead.

### 9A.12a Freight — carrier claims and the carrier's invoice

Freight is two pages: **OMS → Carrier claims** and **OMS → Freight invoices**.

**Carrier claims (73.4.2.6).** A shipment the courier lost, damaged or delivered short is claimed back from the courier.

1. **Raise claim** — type the **Booking or AWB**, choose **Lost**, **Damaged** or **Short**, enter the **Amount claimed** and a note. On an order with a shipment, **Carrier claim** on the order does the same with its latest shipment filled in. A booking has one open claim at a time.
2. **File** — once you have sent it to the courier, enter the courier's claim reference. The claim is **Filed**.
3. **Settle** — when the courier pays, enter what it paid (at most what was claimed) and the date. The claim is **Settled**.
4. **Reject** — if the courier refuses, give its reason. An **Open** or **Filed** claim can be rejected.

Each step is in the audit log with your name.

**Freight invoices (73.4.2.7).** Check the courier's bill AWB by AWB against what each booking was quoted.

1. **Import lines** opens the invoice-line list: its **Import** takes a CSV with **Invoice**, **Carrier**, **AWB** and **Charged** (and the invoice date if you have it).
2. Back on **Freight invoices**, press **Reconcile**. Each new line is matched to its booking by AWB and gets the **Expected** charge (the courier's quote, else the booking's shipping charge) and the **Difference**:
   - **Matched** — within the tolerance your administrator set (₹1 unless changed);
   - **Overcharged** / **Undercharged** — outside it; take these up with the courier;
   - **Duplicate** — that AWB is already billed on another line;
   - **No booking** — no booking has that AWB yet. It is checked again on the next **Reconcile**.

Lines that need a look are listed first; the chips above the list count each status and total the overcharge. A line already decided is not changed by a later **Reconcile**.

### 9A.13 OMS settings

**Setup → OMS → OMS settings** holds OMS's configuration on one page: **Channel connectors** (each channel's last sync, **Pull orders**, **Push ATS**, and **Check setup** - administrators - which says whether the channel's saved credentials would connect, which ones are missing, where on the platform to find each one and what to set up there, with the last sync's result; it never shows a saved value), **Unmapped channel SKUs** (map a channel's SKU to your item here), **Bundles and kits** (with assemble / disassemble for stocked kits) and **OMS lists** — every OMS list your role may open (courier service areas, status rules, return requests, the OMS bills and so on).

**Channel listings (146.4.5).** For a channel the ERP can read (Shopify today; the others cannot list their products, and say so) the connector row has a **Listings** button. **Pull** brings the channel's products in and links nothing. **Link by SKU / barcode** shows each listing as a match, a conflict (two items fit, or the item is already linked) or not found; **Link matches** links only the matches. A listing's **Stock sync** tick, when off, keeps that item out of the stock the ERP sends the channel. Until someone pulls, nothing changes.

### 9A.14 Orders from your Shopify shop (Stage 99)

Once an administrator has connected the shop (Admin Guide B.3.20), web-shop orders arrive by themselves, within moments, and are worked like any channel order — Pending Orders, Pick, Pack, Ship.

- **What you see on the order:** the Shopify order number (#1001), the channel, each line at its price after discount (with the discount kept by kind: coupon, voucher, manual or offer, 346.7), the shipping charge (billed as a *Shipping charge* line at the order's GST rate, on the first package invoice only), the order discount, CGST / SGST / IGST as Shopify charged them, how it was paid (and whether it is **COD**), the customer — found by mobile number, or added if new — and the shipping state for GST. An order not yet paid (and not COD) waits on its payment.
- **Where the buyer came from (486.3):** the order's **Came from** shows the ad or site that brought the buyer: the UTM source and medium (for example *facebook / paid*) with the campaign under it, else the referring site; point at it to see the landing page. It is kept from orders that arrive from now on, when Shopify knows it (a buyer who blocks tracking leaves nothing, and the order shows no **Came from**).
- **Changed or cancelled in Shopify:** before picking starts the order here changes with it (lines, quantities, a cancellation). After picking starts nothing is changed for you: the order appears in **OMS → Channel changes** with what changed. Do it by hand — edit the lines, cancel, or return it once shipped — then click **Done** on that row.
- **When you ship:** handing a task to the courier (or dispatching it) sends Shopify the fulfilment with its lines, the carrier and the tracking number, so the customer gets Shopify's shipping email; a part shipment sends only its lines. Cancelling the order here cancels it in Shopify; marking the shipment **RTO** tags the order in Shopify.
- **Refunded in Shopify:** after the order was invoiced, a **Customer Return** is raised against the invoice for the refunded items — work it in Returns as usual. An order shipped in two parcels has a bill each; the return goes against the bill holding the refunded items, back into that bill's store, and shows in **POS → Sales History** as an online return (215.17). Shopify sending the same refund again changes nothing. Before shipping, the refund waits in **Channel changes**. A marketplace that sends no returns: take the parcel back at the till (§4.13).
- **Which store ships it (407.1):** the store mapped to the location Shopify chose, or, when your administrator set the channel to **One location**, one of the stores ticked there.
- **Prices and stock** on the shop follow the ERP: what you sell, receive or move shows on the shop after the next sync (15 minutes by default). Do not change prices or stock in Shopify admin — the next send overwrites them.

### 9A.15 Orders from Amazon, Flipkart and other marketplaces (402.1)

Once an administrator has connected the marketplace (Admin Guide B.3.20b), its orders arrive at each sync and are worked like any channel order — Pending Orders, Pick, Pack, Ship.

- **Orders Amazon ships itself (FBA, 402.9).** If the channel has no **FBA Location**, they never arrive here. If it has one, each arrives already **Shipped** from that location: its stock comes off the FBA location, never a store, and nothing is picked or packed. If the FBA location is short, the order waits in **OMS → On hold** for stock and ships from there once stock reaches it. Stock goes to FBA by a stock transfer to the FBA location.
- **Orders the marketplace has already cancelled** never arrive here.
- **Cancelled in the marketplace** after the order arrived: the order here is cancelled too, with your first **Cancellation** reason code. If it can no longer be cancelled (it has shipped), or you have no Cancellation reason code, it appears in **OMS → Channel changes**. Deal with it by hand, then click **Done**.
- **The buyer asked to cancel** (Amazon, 402.14): the order goes to **OMS → On hold** as **Buyer asked to cancel**, with the buyer's reason under the badge, so it is not packed. Cancel the request in the seller panel; the order here is then cancelled at the next sync. To ship it after all, press **Release** and confirm. The request is held once: a released order is not held again. An order already with the warehouse (its pick is out) is not held; its order page shows **Buyer cancel** with the reason and date.
- **When you ship:** each package that is handed to the courier or dispatched goes to the marketplace once, with its items, carrier and tracking number. A split order sends each package as it leaves. The order shows **Shipment told**: *Sent*, *Failed* (point at it for the reason; it is retried by itself) or *Simulated* on a test server.
- **Amazon Easy Ship** (402.5): Amazon's courier collects the parcel.
  1. On **Pack**, enter the weight and the box's **L**, **W** and **H** (cm) before **Pack, bill and label**. Amazon books the pickup by them.
  2. The courier is **Amazon Easy Ship**, booked with Amazon in its earliest pickup slot. If Amazon refused, the reason shows under the steps. Fix it (often the box size), then press **Book with Amazon** on **Ship → Make manifest**.
  3. The parcel shows **Pickup by Amazon**. **Print label** prints Amazon's own label. A minute after booking, Amazon has made it. Until then, Print says to try again shortly. **Amazon label (PDF)** on the label saves the file.
  4. Amazon marks the order shipped at pickup. To cancel, cancel the order in Seller Central; the booking here is cancelled when you press **Cancel** after that.

### 9A.16 A marketplace without keys: order report in, stock and dispatch sheets out (402.4)

A marketplace the ERP has no keys for (Myntra until its API, or any channel whose seller panel works on files) runs on its own files. Open **Setup → OMS → OMS settings**, and in **Channel connectors** click **Files** on the channel's row.

**Import orders.**

1. Download the new-orders report from the marketplace's seller panel (CSV, tab-separated .txt or Excel).
2. Click **Import orders** and choose the file. Nothing is saved yet: each order is listed with what the import will do.
   - **New**: it comes in.
   - **Already in**: it came in from an earlier file. Importing a file twice adds nothing.
   - **Cancel**: the marketplace cancelled an order that is already here. It is cancelled here too, as in §9A.15.
   - **Cancelled, never imported**: nothing to do.
   - **Shipped by the channel**: the marketplace ships it itself (Amazon FBA). It comes in only on a channel with an FBA Location, already shipped from there (402.9).
   - **Left out**: the line's status says it is pending, or already shipped, delivered or returned.

   Rows the import cannot read are listed with their row number and the reason (no order id, no SKU, a quantity that is not a whole number, an order item already on an earlier row). **Unknown SKUs** names a SKU no item or mapping matches. Such a line comes into **Unmapped channel SKUs** (§9A.13) to map.
3. Click **Import**. Each order shows its result. The orders are worked like any channel order: Pending Orders, Pick, Pack, Ship.

**Stock sheet.** Click **Stock sheet** to download each mapped SKU's sellable stock, less the channel's buffer, under the marketplace's own SKU. A listing whose **Stock sync** is off is left out. Upload the file in the seller panel's stock or inventory upload.

**Dispatch sheet.** Choose the from and to dates (today by default) and click **Dispatch sheet**. Each line dispatched to this channel on those days is listed under the marketplace's order id and order item id, with its quantity, ship date, carrier and tracking number. Upload the file in the seller panel's shipment confirmation upload. A channel without keys sends no shipment by itself, so upload the dispatch sheet after each dispatch run.

**Layout.** Shows which column of the marketplace's files holds what. Until an administrator saves it, each order report's columns are found by their names, and the result says **layout guessed**.

### 9A.17 Every channel on one page, and each SKU's stock switch (405.4, 405.5)

**OMS → Channels** (short code **CHN**) has one row per active channel:

- **State**: Live, Waiting, Failing, Paused, Stock held, Map SKUs, Sign in again, By file or Not connected, with the last sync time.
- **Listed**: the SKUs on the channel, the units last sent, and their value at the selling price. Shopify uses its last stock and price.
- **Today**, **7 days**, **30 days**: order value and order count, leaving out cancelled orders.
- **Open**: orders not yet shipped.
- **Issues**: orders on hold, channel changes waiting, SKUs to map, syncs failed in the last 24 hours, stock not sent, and SKUs whose stock is switched off. Every issue is a badge. **None** means nothing waits.

The last row adds up every channel.

**Check difference** compares the ERP's stock with the channel's:

- **Shopify**: the stock is read back from Shopify for each store.
- **A marketplace**: the stock is compared with the stock last sent to it.
- **A channel worked by files**: the stock is compared with the last stock sheet.

Only the SKUs that differ are listed. The **Note** says why: **Never sent**, **Refused** (with the channel's reason), or **Changed since sent**, which the next sync sends. A SKU whose stock is switched off is not checked. **Download** saves the list as a CSV.

**OMS → Online selling** (short code **ONL**) lists one row per SKU and one column per channel. Each cell shows:

- whether the SKU's stock is sent to that channel (**On** or **Off**);
- the channel price;
- the units last sent;
- the last result: **OK**, **Error** (point at it for the reason), **Never sent** or **Off**.

A SKU not on a channel shows a dash. Search by SKU or name, and narrow by channel or by **Stock**: **On**, **Off**, **With error** or **Never sent**.

**Switching stock on or off** (administrators):

- Click the switch in a cell. **Off** keeps the SKU's stock back from that channel: the ERP stops sending it, and the channel keeps the last number it was sent. Orders still arrive. **On** sends the stock at the next sync.
- To switch many SKUs at once, tick them and click **Turn on** or **Turn off**. With nothing ticked, the buttons act on every SKU the search and filters match, after you confirm the count.
- For a large list, use **Sheet**. Download the **Template**, or **This page** with today's switches. Fill one line per SKU and channel with **on** or **off**, then upload the CSV. The sheet is checked first:
  - If any line is wrong, nothing is applied, and each wrong line is listed with its reason.
  - Otherwise you see how many SKUs turn on, turn off or stay the same. Confirm to apply.

Every switch is recorded in the audit trail (§9.1b), action **ONLINE_STOCK_SYNC**, with who made it and the SKUs. The **Stock sync** tick on a Shopify listing (§9A.13) is the same switch.
