---
doc_id: DOC-SOP-VIDEO-SCRIPTS-20261005
title: ERP SOP video voice and on-screen scripts
type: reference
status: draft
owner: product-owner
approvers: [operations-owner, finance-owner]
audience: [trainers, operators, administrators]
applies_to: 2026-10-05 modular training edition
authority: proposed-policy
confidentiality: internal
last_verified: 2026-11-17
review_by: 2027-02-15
supersedes: none
superseded_by: none
---

# Human narration and caption script

Use a normal speaking pace. Leave a beat after each save so a viewer can read
the generated number. These are prompts for a human narrator, not text-to-speech
instructions. The first edition is intentionally silent with readable captions;
record optional human narration as a separate per-segment audio file in a video
editor when an approved speaker is available.

## Legal entity

“The company itself is a legal entity. Its name and GSTIN were set at sign-up.
Under Setup, Legal Entity, open it and fill in the rest once: the address,
city, state and PIN code as registered for GST, the phone and email, the bank
details and the terms to print. Save. Every invoice prints them.”

## Number series

“Every document number comes from a series. Under Setup, Prefix Configurations,
find the series and choose Edit: prefix, separator, number length, the year and
the store code make the number, and the preview shows the next one. A GST
invoice number may be at most 16 characters; the list warns when a series makes
a longer one. Change it and Save Series. Numbers already issued do not change.”

## HSN code

“An item's GST rate comes from its HSN or SAC code. Under Setup, HSN Code,
choose New, type the code and a description, the default GST rate, and save.
Add each code the business sells, then give each item its code.”

## Department setup

“Before anyone raises a request, the responsible department needs to exist.
Open Department under Setup. Create a clear, recognizable name, save it, and
check it appears in the list. The system assigns its code; don't invent one.”

## Vendor setup

“Before a purchase order—or a receipt against that order—confirm the supplier.
Open Vendor under Setup. Enter the legal/trading name, its GSTIN (or URP if the
supplier is not registered) and the other fields your organization requires.
Save and find the record again. This training
supplier is synthetic; a real supplier's tax and bank details need approval.”

## Category, product type and item name

“An item is built from the lists above it. Create the category and the product
type once, then the item name: pick its category and product type, and give it
its HSN and GST rate. Every item sold under that name starts from it.”

## Item setup

“Confirm the item before ordering or receiving it. Pick its item name from the
list, then enter the name people recognize, the barcode, HSN/tax setup and cost
against approved master data. This is training data, not tax advice. Save and
read it back.”

## Location check

“Every PO and receipt needs the correct destination. Find the receiving
warehouse by name and confirm it is active and linked to the right entity.
If it is missing, an administrator must set it up before the transaction.”

## Requisition create

“Now raise the request. Describe what is needed in ordinary words, enter the
quantity and estimate, and select the responsible department. Save as Draft.
Read back the generated requisition number and the quantity before handing it
to the buyer.”

## PO create

“Choose the supplier, billing location and delivery warehouse by their names.
Add the item, quantity and agreed rate. Check the displayed totals, then create
the Draft PO. The system gives it a number. Draft is not permission to receive.”

## PO submit

“The buyer finds the Draft PO in the list and sends it for approval. It now
shows Pending Approval. The buyer's part is done; nothing can be received yet.”

## PO approval

“A different authorized approver opens Approvals,
checks the supplier, destination, lines and amount, and records a decision.
The buyer must not approve their own order.”

## GRN post

“Start from the approved PO and choose Receive goods. Its remaining lines load.
Key the supplier's bill from the delivery: invoice number, date and amount
including GST. Save the receipt, then work its steps: verify the quantity and
condition, check the prices against the order, enter the MRP, and post. Posting
puts the stock in the warehouse and records the supplier's bill, already matched.
Leave it in Payables for accounts to pay. A partial or rejected receipt needs its
own exception lesson; do not silently treat damaged stock as saleable.”

## Role setup

“Access is given by role, not person by person. Create a role named for the job,
tick only the module that job needs, and save. Everyone given this role sees that
module and nothing else.”

## User setup

“Now the person. Enter their username, choose the role you just made and the
department they work in, and save. They sign in and see only their module. Give a new password through the
reset flow, never by sharing one.”

## Access review

“Every few months, confirm who still needs access. Under Logs, Access Review,
the privileged sessions show who signed in with high rights, when and from
where. Each user shows their role, stores and last review; overdue ones are
marked. Confirm the ones who still need it. Revoke asks for a reason and
switches access off at once.”

## Notification template

“What a customer is told, and when, is a notification template. Under Setup,
Notification Template, choose New: the event (order placed, refund processed and
others), the channel (SMS, WhatsApp or email) and the message, with the order's
details placed where the double braces are. Set it Active and save. It is sent
once that channel's provider is connected.”

## Bin and zone setup

“A bin is a numbered shelf position inside a warehouse. Create it by name and
code at its warehouse. If its zone does not exist yet, create the zone from the
same form — you do not have to leave and come back.”

## Request for quotation

“Before ordering, ask suppliers for prices. Choose where the goods go, add each
item and quantity, and create the RFQ. Invite the vendor and mark it Sent. When a
vendor replies by phone or on paper, key their reply on their row: price, lead
time and terms. Compare the quotes side by side, then award the best one. The
award creates a Draft purchase order and the RFQ points to it.”

## Stock transfer

“Stock moves from the warehouse to the shop on a transfer order. Choose both
locations by name, add the item and quantity, create it and send it for
approval. Nothing leaves the warehouse until someone else approves it.”

## Transfer approval

“A Store Manager at the sending warehouse, not the person who made the
transfer, checks where it goes, what and how much, and approves it.”

## Transfer dispatch and receipt

“The warehouse dispatches the approved transfer: the stock is now in transit,
not lost. The shop receives it on the same order, and Inventory shows the units
at the shop.”

## Open the till

“Choose the shop in the top bar, then count the opening cash — the float — and
open the till. No sale can be rung up until the till is open.”

## Cash sale

“Search the item by name or scan it. Check the quantity and price in the cart.
Every bill has a customer: take their mobile number, or choose Walk-in when they
do not give one. Complete Sale opens the Payment step with the whole bill on cash: type
the cash handed over, see the change, and Save bill. A bill paid two ways is two amounts
in the same step. The receipt shows exactly what was charged and collected.”

## Close the till

“At the end of the shift, count the cash in the drawer and enter it. The system
compares it with what it expects and shows any difference. Close the till; the
day's summary is saved for the store manager.”

## Supplier bill

“The supplier's bill was keyed on the goods receipt, so it is already here and
matched to the order and the receipt. Never key it a second time. If the quantity
or price had disagreed with what was received, the match would hold the bill and
show why. Find the matched bill and pay it; the GST on it becomes input credit.”

## Phone order

“A customer orders by phone. Enter them by name, add the items, choose cash on
delivery or prepaid, and save. The order gets a number the customer can quote.
You keyed it in, so it is accepted at once and goes straight to the warehouse's
pick queue.”

## Pick, pack and dispatch

“On Pick, open the order's task and scan each unit off the shelf. Go to Pack,
scan each unit into the box, weigh it and confirm the bill is inside. Pack, bill
and label closes the box, makes its GST bill and books the courier for the
delivery pincode. Print the label and stick it on the box: a parcel goes on a
manifest only once its label is printed. On Make manifest, make the manifest for
the courier; on Manifests, raise the gate pass for the vehicle and hand over.
Stock leaves the books at handover, the parcel moves to On the way, and the
order shows as shipped. A short pick ships what was found and the rest goes back to be
reserved.”

## Channel order accept

“Orders from a sales channel, the website or a marketplace, arrive by themselves
with their stock reserved. Under Order Management, Pending Orders, check each one
can be fulfilled, then Accept it, or Reject it with a reason. An accepted order
is Released to Pick like any other; its source and the channel's own reference
stay on it.”

## Online customer return

“When a customer sends back part of a shipped online order, open the order in
Order Management and choose Return / RTO. Pick Customer return, how many of which
item came back, the store it goes back to, and the reason, then Raise return. It
waits under Returns: approve, receive, inspect and refund it there.”

## Settle the order's invoice

“The invoice was made and posted at Pack, for what went in the box, with its
GST. When the customer's payment arrives, settle it so the customer's balance is
cleared.”

## Raise a journal voucher

“For an adjustment no other screen makes — a month-end accrual — raise a journal
voucher. Enter the narration, then each debit and credit line by account name.
Debits must equal credits. Save as Draft and submit it for approval.”

## Approve a journal voucher

“A controller, not the person who raised it, checks the lines and approves.
Only then is it posted to the accounts. A posted voucher is corrected by
reversing it, never by editing it.”

## Period close

“At month end, open Financial Accounting, Accounting Periods and create the month
if it is not there. Close tasks lists the five checks every close needs; each has
an owner, a live system check, and a sign-off with the evidence of what was
checked. When every task is signed, Close period. Postings dated inside a closed
month are refused; reopening it needs a reason and a second person's approval.”

## Bank account

“Open Financial Accounting, Bank Reconciliation and choose Manage Bank Accounts.
Add the account once: bank name, account number, IFSC, branch, and the ledger
account its payments post to (1100, Cash/Bank, unless you keep one per bank).”

## Bank statement import

“Download the statement from the bank as CSV. On Bank Reconciliation choose
Statement Lines / Import CSV, then Bulk Import: Download Template gives the
columns. Choose the file, Preview to check every row without writing, then
Import. Each line comes in Unmatched.”

## Bank reconciliation

“Pick the bank account and choose Exact match: a line is matched to a posting of
the same amount and direction within three days. Rule match allows a tolerance or
uses the reference. What stays open is money the books do not have yet, such as
bank charges: book it with a journal voucher and match again.”

## Customer setup

“Confirm the customer exists before billing or refunding them. Enter the name,
save, and find it in the list. The code is generated.”

## Debit note

“When a supplier owes you money back — a rebate, a shortfall — raise a debit
note against them and the order it relates to. Save it as Draft, then post it.
Posting reduces what you owe that supplier.”

## Credit note

“When you owe a customer money back, raise a credit note for them by name, with
the reason. Post it. A posted note cannot be edited; a mistake is put right with
a new note.”

## ASN

“Before the truck arrives, the vendor says what is on it. Under Procurement, ASN,
choose New ASN: the PO, the receiving location, the carrier and tracking number,
the expected date, and each item with the quantity being shipped. Save it.
Receiving now knows what is coming.”

## Receipt from ASN

“Start the receipt from the purchase order as usual, then type the ASN and choose
Load Items from ASN: the lines become what the vendor shipped. Count what is
really on the truck and correct any line that differs. Key the vendor's invoice,
then verify, check prices, enter the MRP and post. The PO keeps any units not
received open.”

## PO short-close

“When the vendor will not send the rest, close the PO's open balance. Open the
row's menu and choose Balance: each line shows ordered, received, accepted,
rejected, damaged, returned and open, so a receipt that does not match shows
here. Pick the reason, add a note and choose Short-close. The PO is Closed and
takes no more receipts; rejected or damaged goods still held go on a draft
purchase return.”

## Dock door

“Trucks are booked onto dock doors. Under Setup, Dock Door, choose New: the
location, whether it takes inbound, outbound or both, its service window and how
many trucks it takes at once. Set it Active and save. Set up each door once.”

## Planning policy

“Planning keeps each store stocked between a minimum and a maximum. Under
Planning, Planning Policies, choose New: what it applies to (a location, a
category, everything), the policy type such as Min-max, and the minimum and
maximum. Set it Active and save. Set each rule once.”

## Planning run

“Planning runs by itself every night; Run now runs it at once. Under Planning,
Proposals, each line shows the item, the location it is for, where it comes from
and how many. Tick the lines to take, then Approve: draft purchase orders and
stock requests are made. Reject asks for a reason.”

## Inbound appointment

“Book the vendor's truck before it comes. Under Warehouse, Appointment Calendar,
choose New Appointment: the dock door, Inbound, the carrier and trailer number,
the ASN it brings, the date and the time. Save. The calendar shows the booking,
and receiving follows the ASN when the truck arrives.”

## Second bin

“Add a second bin in the same warehouse — the place stock will move to.”

## Putaway

“Received stock waits in the receiving area until it is put away. Choose the
item and the bin it goes to, and confirm. The bin now holds it.”

## Bin-to-bin move

“To re-slot stock inside one warehouse, choose the bin it is in, the item and
quantity, and the bin it goes to. The move is refused, with the reason, if the
destination cannot take it. Every move is in the stock ledger with both bins.”

## Stock adjustment

“When stock on the shelf no longer matches the books, open Inventory, Stock
Adjustment and choose New. Pick the store, the loss class (Damage, Expiry, Theft,
Shrinkage) and a note. Add the item, type the change (minus to take off, plus to
add) and pick the reason. Preview shows stock before and after, its value and the
ledger entry; then save. Where an approval rule covers adjustments it waits for
approval; a posted adjustment is undone only with Reverse and a reason.”

## Hold code

“A hold code says why stock is held. Under Setup, Hold Code, choose New, type a
description, pick the category (Quality, Compliance, Damage, Investigation) and
save; the system gives the code. Set each one up once.”

## Count reason

“A count that differs from the books needs a reason. Under Setup, Reason Code,
choose New, type a description, pick the category Cycle Count Variance, set it
Active with its kind of loss or gain, and save. Set each reason up once.”

## Cycle count

“Count from Stock on Hand. Search the item, then choose Count on its row (and
Start blind count for this item, where the screen offers it): the count opens
with the item and the store filled in. Count what is really on the
shelf before looking at any figure, type it as the Counted Qty and save. The
count session number is given for you.”

## Count reconcile

“Under Inventory, Cycle Count, type the count session and choose Reconcile
Session. A count that matches the books posts at once. A difference goes to the
store manager for approval: pick its reason on the line. Nothing changes in
stock until it is approved.”

## Count approval

“The store manager signs in with their own account and opens Approvals. The
count shows the item, the store and the difference. Approve it, and the
difference posts: Stock on Hand now shows what was counted.”

## Stock valuation

“What is the stock worth? Under Reports, Report Catalog, choose Inventory
Valuation and Run. Each row shows the quantity on hand, its cost and its value;
the total is the stock value on the books.”

## Place a hold

“Open Inventory, Place Hold. Pick the hold code, the item, the location and the
quantity, and give the reason; the screen shows what the hold does to what can be
sold. Place Hold: those units can no longer be sold, picked or moved.”

## Hold release request

“When the check passes, open Inventory, Hold Release Requests and choose New.
Pick the hold, give the release reason, save, and submit it for approval. The
person who asks does not release it.”

## Hold release approval

“The store manager opens Approvals with their own account and approves the
release. The hold shows Released and the units are available again.”

## Product group

“Group the products a promotion will cover. Name the group and add the items
by barcode. One group can be used by many offers.”

## Coupon offer

“Create the offer: what it gives — ten percent — which product group it applies
to, the coupon code customers will quote, and the dates it runs. Save it active.”

## Coupon at the till

“At the till (open it with the float first if it is closed), ring up an item from
the group and enter the customer's coupon. The discount appears as its own line,
and the receipt shows it.”

## Loyalty member

“A customer joins the loyalty programme once. Under Setup, Customer, choose New
Customer, type the name and the mobile number, and save. The till finds the
customer by that number; points start at none.”

## Loyalty earn

“Ring up the items, then type the member's mobile and press Enter: the system puts
them on the bill. Take payment and complete the sale. The bill earns 1 point for
every 100 spent; Settings, Loyalty holds the rate.”

## Loyalty redeem

“On the customer's next bill, ring up the items and find them by mobile. Choose
Redeem Points: the till shows their points and the most this bill can take. Type
the points to use; they come off the total, 1 point for 1 rupee, and are spent
only when the sale completes. A large redemption waits for a manager's approval.”

## Loyalty readback

“In CRM, Loyalty, Customer Points, search the customer by name or mobile. Their
balance and tier are on top, and every point is a line: earned, redeemed, at
which store, by which cashier and when it expires. Adjust points fixes a wrong
balance with a reason.”

## Return at the till

“On the till's Return tab, scan the customer's bill, or type its number or their
mobile and pick the bill from the list. The lines show what can still come back: Return all, or type a smaller
quantity. Raise Return. No money is paid at this point; the store manager takes it
from here.”

## Return refund

“On Returns, the store manager approves the return, chooses Receive Goods once the
item is in hand, and inspects it: Sellable goes back into stock, Damaged does not.
Then Refund: the money goes back the way the bill was paid, or as store credit if
the customer asks. The return closes and the tax on it is reversed.”

## Purchase return

“Choose the goods receipt the goods arrived on. The lines show what can still be
returned — never more than arrived. Enter the quantity, choose the reason (damaged
goods need a photo attached), save, then post. Stock leaves and a debit note is raised against the supplier
automatically.”

## Add an employee

“Enter the employee's name, pick their department from the list, then location
and joining date, and save. They can now have a salary, leave and attendance.”

## Salary structure

“Give the employee their salary structure: the earnings and deductions each
month. Payroll reads it; nobody types salaries month by month.”

## Leave

“The employee applies for leave with the dates and type. Their manager approves
it from the leave list. Approved leave is counted in payroll.”

## Attendance

“Mark the day's attendance for the employee. Payroll uses it with leave to work
out the days paid.”

## Payroll

“Run payroll for the month and location. Check each payslip, then post. Posting
books the salary cost and what is owed to staff in the accounts.”

## Expense claim

“An employee claims back money they spent. Enter who, where, the date, the
category, the amount and the GST on the bill, and the purpose. Save and submit
it; it goes to that location's manager.”

## Approve an expense claim

“The manager checks who claimed, what for and how much, then approves. The claim
moves on to finance.”

## Pay an expense claim

“Finance checks the claim against the receipt and verifies it, then marks it
paid when the money is sent. The expense and any GST credit are posted.”

## Register a fixed asset

“Record equipment the business will use for years: its category, cost, useful
life, location and the person responsible. Save, then capitalise it. The
confirmation shows what posts - Fixed Assets against GRN Suspense - and the
monthly depreciation. Confirm, and depreciation starts.”

## Transfer an asset

“When the asset moves, transfer it: choose the new location by name and who is
responsible now, then confirm. The register shows where it is.”

## Dispose of an asset

“When an asset is sold, scrapped or lost, dispose of it. Choose Dispose on its
row, say how it is leaving and what was received, and into which account. The
panel shows the book value and the gain or loss; Confirm shows the entry before
anything posts. Choose Dispose asset. It cannot be undone.”

## Appraisal cycle

“An appraisal runs in a cycle. Under HR, Appraisals, choose Manage cycles, then
New: the period, and the KRAs everyone is rated on with their weights. Set it
Active and save.”

## Appraisal

“Choose the cycle, then Start on the employee's row. Enter the self ratings the
employee gave and the manager ratings, out of 5; the weighted overall is worked
out. Add comments and Submit for review. The appraiser cannot approve their own
submission.”

## Appraisal review

“The reviewer signs in with their own account, opens the submitted appraisal,
may change the manager ratings, and chooses Approve review, or Return with what
must change. An approved appraisal is final.”

## Finished product

“Set up the product you will make like any other item: its item name first,
under the same category and product type, then the item itself. It needs its
own record before it can have a bill of materials.”

## Bill of materials

“List what one unit is made from: each raw material and how much. Save it. Every
production order of this product uses it.”

## Production order

“Order a quantity to be made. Issue the raw materials to it, then receive the
finished goods. Raw material stock goes down and finished stock goes up.”

## Quality inspection

“Inspect the batch. Choose production output and the production order; its item
and location come from the order. Enter how many were inspected and each reading
with Pass or Fail. Record it: the result follows from the readings. Submit it for
approval.”

## Approve an inspection

“A store manager approves the result in Approvals. Only an approved inspection
counts.”

## Failed inspection

“Goods received are inspected under Manufacturing, Quality Inspections: choose
New Inspection, Goods received, the GRN and the item, the quantity inspected and
the defects, and the readings. Record it. A failed incoming inspection is decided
on its row: choose Decide, then Hold stock, Rework, or Use as-is by concession
with a reason. A hold needs a Quality hold code. Every fail raises a
non-conformance report.”

## Product family

“A family is a kind of product that shares the same information — gift hampers,
say. Create it by name.”

## Attribute

“Define a piece of information products carry — pack size — with a clear label.”

## Required attribute

“Link the attribute to the family and make it mandatory for completeness. Every
product in the family must now have it.”

## Product in its family

“Edit the product and choose its family. From now on it is scored against what
that family requires.”

## Workbench

“Open the Workbench. The product shows its completeness and what is missing.
Fill each missing value, then the selling content — title, short and long
description. Submit it for approval; only approved content counts as complete.”

## Product photos

“Product photos go in by the hundred as one ZIP file. Name each file by item
code, two underscores and its role, such as main-image or gallery. Under PIM,
Media Library, choose the ZIP under Bulk upload and Upload ZIP: each photo goes
to its item in its role, and a file that breaks a rule is listed with why while
the rest go in. Search the item to see its photos. A new main image replaces the
old one.”

## Service contract

“Record the customer's maintenance contract: the customer, the asset it covers,
the dates and the number of visits included. The contract counts the visits used
as tickets close.”

## Log a service ticket

“When the customer calls, log a ticket: customer, asset, what is wrong,
priority and the dates you must respond and resolve by. Link the contract. Save:
the system gives the ticket its number. Then assign it to the technician by username.”

## Work a ticket to closure

“Each step is one button on the ticket's row. Start when work begins. Resolve,
saying what was done — a ticket cannot be resolved without a note. Close it once
the customer confirms; one visit is used from the contract.”

## Customer date of birth

“A birthday campaign can only greet customers whose date of birth is on file.
Edit the customer and add it. Only the day and month are used.”

## Birthday campaign

“Name the campaign, choose the Birthday trigger and the channel, and write the message — the
customer-name placeholder is replaced with each customer's name. Enter what it
costs and save it active. Every hour the system finds today's birthdays and
sends the message once.”

## Campaign return

“In Reports, open the Report Catalog and run Campaign ROI. It shows how many
customers the campaign reached, what they spent since, the cost, and the return
on it.”

## Lapsed customer campaign

“To win back customers who stopped coming, open CRM, Campaigns and choose New
Campaign. Pick the trigger Lapsed Customer and the number of days without a
purchase (90 here), the channel, the message ({{customer_name}} becomes each
name) and the cost, then make it Active. The system checks every hour and
messages each lapsed customer once; Campaign ROI shows who came back.”

## GST position

“Before filing, open Reports and the GST Return Summary for the period. It shows
GST collected on sales, GST paid on purchases that can be claimed back, and the
net to pay. A negative net means credit to carry forward.”

## Catalog report and export

“Every other report is in the Report Catalog. Choose one — the Stock Ledger, for
example — and run it. Export in Background builds the file while you work;
download the CSV when it is ready.”

## Label printer

“Record the label printer once: a recognisable name, where it sits, Active, used
for Stickers, and its language, DPI and label size. Until silent printing is set
up, labels open in the normal print dialog.”

## Label reprint

“A torn or lost label is re-printed from the print history on Sticker Printing.
Choose Reprint on the earlier print: the same receipt, item, printer and copies
load. Close the preview, set the copies to what is needed, pick the reprint
reason and add a note, then Print on the line. The print history keeps every
re-print with who, when, how many and why.”

## Labels for a goods receipt

“Print labels from the receipt itself. Choose Goods Receipt and the printer,
then pick the document: its labels open in a preview at once, one for each
accepted unit. Print there. The run is logged against the receipt.”
