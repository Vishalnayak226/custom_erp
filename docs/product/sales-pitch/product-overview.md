---
doc_id: DOC-PROD-418
title: Wholeops product overview
type: reference
status: draft
owner: product-owner
approvers: [product-owner, business-owner]
audience: [clients, sales]
applies_to: the detailed overview of Wholeops a salesperson emails to a client
authority: projection
confidentiality: customer
last_verified: 2026-12-02
review_by: 2027-03-02
supersedes: none
superseded_by: none
---

# Wholeops

One system for your stores, warehouse and online orders

Billing · Purchasing · Stock · Warehouse · Online orders · Accounts · Payroll · Customers

## At a glance

Wholeops is one system for a retailer that runs stores, a warehouse and online orders. A sale,
a goods receipt or a transfer is entered once, and **stock, loyalty points and the accounts move
together**. There is no second system to update and no Excel to match at month-end.

<!-- stats -->
- **0.2 s** or less to save a bill at the till
- **400+** ready reports, from sales to GST
- **0.33 s** for the slowest of those reports

These figures were measured on a client's live system, not in a lab. Bills saved in 61 to 184
milliseconds, and every one of the 421 reports ran, the slowest in 330 milliseconds.

This overview goes through Wholeops one area at a time: what your team does in it, the checks
it makes, and what you see afterwards. Features marked **(pilot)** are built and tested, and we
start them together with you.

## Five everyday problems, one system

| Today | With Wholeops |
|---|---|
| Stock on the screen never matches the shelf | Every sale, receipt and transfer moves stock as it happens |
| Billing, warehouse, online orders and accounts sit in different tools | One system and one record, from the till to the books |
| Month-end takes days of matching Excel sheets | Accounts and GST come straight from the day's work |
| Discounts and refunds go through with nobody checking | Above your limit, a second person approves |
| New staff take weeks to learn the system | Training by role, with guides and short videos |

## How it fits together

<!-- columns -->
| Sell | Buy and store | Fulfil online | Run the business |
|---|---|---|---|
| Store billing (POS) | Purchase orders | Order routing | Accounts and GST |
| Returns and exchanges | Goods receipt and checks | Pick, pack, ship | Payroll and HR |
| Offers and loyalty | Warehouse bins | Returns and refunds | 400+ reports |
| Store phone app | Barcode labels | Product catalogue | Approvals and roles |

Each step starts from what the one before it recorded:

Purchase order → Goods receipt → Stock and MRP → Sale → Accounts and GST

The goods receipt opens from the purchase order, the vendor's bill from the goods receipt, and
the accounts post by themselves. Nobody keys the same thing twice.

Everything runs in the web browser, so store PCs need nothing installed. Store staff also get a
phone app. Silent label printing needs one small helper program, PrintBridge, on the PC that
prints.

## Who uses it

<!-- plain -->
| Who | What they do in Wholeops |
|---|---|
| **Owner and head office** | See sales, stock and margins across every store, and approve what is above their limit |
| **Store manager** | Opens and closes the till, approves discounts, checks stock and today's sales on the phone |
| **Cashier** | Bills, takes advances, handles large and business bills, prints the bill |
| **Buyer** | Raises purchase orders and follows them to the goods receipt |
| **Warehouse team** | Receives, checks quality, puts away into bins, picks and packs |
| **Online order desk** | Accepts, routes and ships online orders, and handles their returns |
| **Accountant** | Matches and pays vendor bills, runs GST and the ledgers |
| **HR** | Attendance, leave, loans and payroll |

Each person sees only the screens and the stores their role allows.

## Store billing (POS)

The till is where a retailer earns its money and where most of it leaks. Wholeops keeps
billing fast and puts a check in front of every risky step.

Open the till → Scan → Offers apply → Take payment → Print the bill → Close the till

### At the counter

- **Scan and go.** A barcode scan adds the item at once, with no Enter key. To search, type any
  words in any order, such as the design, the colour and the size.
- **Sells only from a selling store.** The till sells from the store the cashier is working
  at, and only from a store set up to sell, so nothing is billed against the warehouse by mistake.
- **Offers work themselves out.** Head office sets up offers once. They apply as the cart is
  built, and the Savings panel shows each offer, each coupon, the bill discount and points, with
  the total saved.
- **Payments.** Cash, UPI or card, or split between them. A bill saves in 0.2 seconds or less.
- **Customer advances.** Take money now for an order, an alteration or an item kept aside. Each
  advance gets its own receipt voucher, and GST on it follows what your accountant decides.
- **Returns and exchanges.** Made against the original bill, so the refund matches what was sold.
- **Sales history.** Find any bill or return by its number, the customer's mobile or name, a
  GSTIN or an online order number.

### Large bills and business buyers

- **₹50,000 or more** to a buyer with no GSTIN: the till asks for the buyer's address.
- **Above ₹2,00,000:** the buyer's PAN, or their signed Form 97 declaration.
- **₹2,00,000 or more in cash** from one customer in a day is refused. Their cash bills earlier
  that day, at any of your stores, count too.
- **B2B bills:** the buyer's GSTIN is checked as it is typed, and the bill carries
  their legal name, address, PO number and date, so they can claim the GST back.

The till warns while the cashier is still billing, and the server refuses a bill that is still
missing something. A walk-in bill cannot carry these: the cashier takes the customer's mobile.

### Controls

<!-- cards -->
- **Discount limits** A discount above your limit waits for a manager to approve it
- **Till close** The cashier counts the cash; the system shows expected, counted and the difference, and a difference goes to a manager
- **Card and UPI totals** At close, the card terminal's and the UPI totals are checked as well as the cash
- **Business rules on the server** The legal checks run on the server, not only on the screen, so no till can skip them

<!-- note -->
**Pilots:** billing with no internet (offline till), card payments straight from a Pine Labs
terminal, sales incentives for salespeople, and custom jewellery orders priced from the day's
metal rate.

## The store phone app

Store staff carry the store in their pocket. The app works with the same records as the
computer, so nothing needs to be copied across.

<!-- cards -->
- **Check any item** Scan it to see the price, the MRP, the stock in this store and in your other stores, and how old the batch is
- **Approvals on the move** Whatever is waiting for a manager can be decided from the phone
- **Receive by scanning** Open a delivery or a transfer and scan each piece; a line turns green when it matches, amber when short and red when extra
- **Ask for stock** Request stock from the warehouse or another store, seeing what each one has free
- **Today's sales** Managers see the day's sales for their store
- **Basket for the till** Build a customer's basket on the floor and bill it at the counter

<!-- note -->
**Pilot:** stock counts by scanning, where several phones count one shelf or one full count
together.

## Purchasing and vendors

From the order to the payment, each step starts from the one before. Nothing is keyed twice,
and nothing is paid that was not received.

Purchase order → Receive → Verify → Price check → MRP and post → Match the bill → Pay

### The purchase order

- **GST worked out for you.** Prices can include GST or have it added on top. You set which is
  normal for your business, and any one PO can differ when a vendor quotes the other way.
- **The right tax.** The store that is buying and the vendor's state decide whether the PO
  carries IGST, or CGST and SGST.
- **Approval by amount.** A PO above the limit you set waits for an approver before the vendor
  can be sent it.

### Receiving in five steps

<!-- steps -->
1. **Receive** What arrived and what the invoice says, against the vendor's open POs
2. **Verify** What is really in hand, and at what price
3. **Price check** Each line against the last purchase price
4. **MRP and post** A suggested MRP; stock, barcodes and accounts post
5. **Pay** In full or in part, with TDS where it applies

- **Nothing enters stock until step 4,** so a mistake earlier is fixed by going back a step.
  Each step can be done by a different person.
- **Price changes are seen at once.** Lines split into new items, same price as last time, and
  price changed. Goods at the same price can go on the shelf today while a price change is
  still being decided.
- **MRP from your rules.** Each line shows its cost, the current MRP, a suggested MRP from your
  pricing rule, rounded to a price ending such as ₹x99, and the margin.
- **Extra goods need approval.** Goods beyond what the PO asked for wait for an approver, or
  go back to the vendor.
- **Barcode stickers** print straight from the posted receipt, each with its own lot's MRP.

### Quality check on arrival

Inspect → Pass or fail → Held stock → Non-conformance report → Closed

- **Inspect what arrives.** Record readings against an inspection plan, or your own. One failed
  reading fails the inspection.
- **Failed stock is held,** so it cannot be sold, and the failure is recorded in a
  non-conformance report that is closed once it is put right.

### The vendor's bill and returns

- **The bill is made for you.** The vendor's bill comes from what was typed at receiving, and a
  debit or credit note is raised by itself when the invoice and what you received differ.
- **Three-way match.** Before it is paid, the bill is checked against the PO and what was
  actually accepted, within a tolerance you set (2% unless you change it).
- **Duplicate bills held.** The same vendor bill entered twice is held, so it is never paid twice.
- **Purchase returns** go back against the goods receipt they came in on, with a debit note to
  the vendor. Goods rejected or damaged at receiving carry no cost.
- **Stock cost by itself.** Each item has one cost across all stores, the value in hand divided
  by the units in hand, and every sale books its cost at that rate.

<!-- note -->
**Pilots:** requests for quotation to several vendors, and batch and serial number tracking.

## Warehouse (WMS)

Every unit has a bin, so pickers walk straight to it instead of searching the racks.

Goods receipt → Put away → Bin → Pick by bin → Pack → Dispatch

<!-- cards -->
- **Racks and bins** Set up the racks and bins of each warehouse or store, and every item is allocated to a bin
- **Put-away** Received units wait for put-away until they are placed in a bin; putting away more than arrived is refused
- **Bin moves** Moving stock from one bin to another is recorded, so the bin on screen is the bin on the rack
- **Pick by bin** The pick list shows the bin for every line, so the picker goes straight to it
- **Pack** Picked goods are packed and checked before they leave
- **Transfers** Between stores and the warehouse; the receiving store scans the goods in on a phone

<!-- note -->
**Pilots:** wave picking, where many orders are picked in one walk, and stock counts.

## Online orders (OMS)

Website, phone and WhatsApp orders run through one queue, from the moment they arrive to the
customer's door. Every online order follows the same steps:

Accept → Assign a store → Pick → Pack → Bill → Manifest → Hand over

### Routing

- **Your rules decide the store.** Nearest pincode, most stock, lowest workload, oldest stock,
  or a split shipment from more than one store.
- **Next best store.** If a store cannot fill an order, it moves on to the next one, and the
  reason is recorded.
- **Urgent first.** An expedited order is marked and goes to the top of the queue.

### One page for each order

Every line with its own status and store, the stock held for it, the pick and pack work, the
shipments, bills, returns and refunds, the messages sent to the customer and the full history
of who did what.

### Shipping

- **Labels first.** A label is printed for each parcel, and a parcel whose label was not printed
  is kept off the manifest.
- **Manifest and gate pass.** Parcels are grouped into a manifest numbered from the store's own
  series. The gate pass records the vehicle number and the driver.
- **Hand over.** One click dispatches every parcel on the manifest, makes each order's bill and
  marks the order shipped once all its parcels have gone.

### Returns

Approve → Receive → Quality check → Refund

The return, the stock coming back and the refund are recorded in one go, so stock and money
never disagree, and clicking twice never refunds twice.

<!-- note -->
**Today,** orders go out with your own courier and a manifest. Courier links such as Delhivery
or Shiprocket are not live yet. A live link to a marketplace or a Shopify store is a pilot.

## Product catalogue (PIM)

One place for everything that describes a product, ready for every channel you sell on.

<!-- cards -->
- **Attributes** Colour, size, material and your own attributes, defined once and used on every product
- **Images** Kept with the product, in one place
- **Channel files** Export files laid out for Shopify, Amazon and Myntra, checked column by column against each channel's own layout
- **One record** The catalogue, the till and online orders use the same product, so a change shows everywhere

<!-- note -->
**Pilot:** publishing straight to a live Shopify store. Today the channel files are exported as
CSV.

## Accounts and GST

The accounts are written by the day's work. A bill, a receipt, a vendor bill and a payslip
each post their own entries, so month-end is a review, not a rebuild.

<!-- cards -->
- **Sales side** Sales invoices, customer receipts and credit notes
- **GST** GSTR-1 and the sales register, with each line split into taxable value and GST at the item's rate, as the GST invoice prints it
- **Receivables** Ageing of what each customer owes
- **Payables** Vendor bills matched to the PO and the goods receipt, then paid, with TDS where it applies
- **Books** Trial balance, ledgers and a day book of every voucher
- **Cost of sales** Each sale books its stock cost by itself

Finance reports are open only to finance roles, wherever they are run, exported or shown.

<!-- note -->
**Pilots:** bank reconciliation, closing an accounting period, several GSTINs under one company,
fixed assets and expenses. GST e-invoices (IRN) and e-way bills are not live yet.

## HR and payroll

Attendance, leave, loans and payroll in one place, posted to the accounts.

- **Attendance and leave.** Employees apply for leave themselves and see their balance as they
  apply. A request over the balance, or one that overlaps another, is refused with the reason.
- **Loans and advances** to staff are recovered from the payslip.
- **Payroll.** Days absent and unpaid leave count as loss of pay. Each payslip shows gross, PF,
  ESI, PT, TDS and loan deductions, and net pay, worked out to the paise.
- **Income tax.** The new or the old regime for each employee, with their declared deductions.
- **Salary revisions** are approved before payroll uses them.
- **Post and reconcile.** Payslips post to the ledger, and a payroll reconciliation sets the
  payslips beside the ledger and the bank, so anything not yet posted or paid shows up.
- **Salaries stay private.** Only payroll roles can see them.

<!-- note -->
**Pilots:** expense claims, and sales incentives worked out from each salesperson's sales.

## Customers and loyalty (CRM)

Know who your customers are, what they buy and how to reach them, with their consent.

- **One page for each customer.** Their stage, RFM group and tier, bills, spend after returns,
  average bill, points, sizes, preferred store and salesperson, and whether they agreed to
  hear from you by SMS, WhatsApp and email.
- **Segments.** Build a group from rules on spend, visits, last purchase, category, brand,
  store, tier or birthday month. The count updates as you type, you can see why any customer
  is in it, and each saved version is kept.
- **Uploaded lists** of phone numbers expire on the date you set and never count as consent.
- **Ready customer reports,** such as customer pulse, RFM and lifecycle, consent audit and
  coupon use.
- **Phone numbers protected.** Staff whose role does not need full numbers see them masked.

<!-- note -->
**Pilot:** WhatsApp and SMS campaigns. They need your own sender account.

## Service tickets

For a business that services what it sells, from the customer's call to the fix.

- **Maintenance contracts** with the visits included; the visits used are counted by
  themselves.
- **Tickets** are numbered, given a priority, assigned, resolved and closed, with each step
  recorded.

## Reports

**421 ready reports.** Every one of them ran on a client's live system, the slowest in 330
milliseconds.

- **Every area.** Sales and POS, inventory, purchasing and goods receipts, stock transfers, GST
  and compliance, online orders, product catalogue, accounts, HR, audit and management reports.
- **Filters you expect.** Dates, store and status. Point-in-time reports, such as current
  stock and ageing, need no dates.
- **Money as the invoice shows it.** Till bills include GST, and item-level figures split each
  line into taxable value and GST, with the item discount and the bill discount shown apart.
- **Run, export or schedule** a report, and each one keeps to the reader's role and stores.
- **Audit trail.** Who created, changed or deleted what, and when, plus each sign-in, print and
  report export.

## Labels and printing

- **Barcode stickers** from a goods receipt or an item list, each with its own lot's MRP.
- **Silent printing.** Labels go straight to the label printer, with no print box to click,
  through PrintBridge, a small helper program on the PC the printer is connected to.

## Control and security

<!-- cards -->
- **Roles** Ready-made roles you can adjust; each person sees only the screens their work needs
- **Stores** Each user works only in the stores they have been given
- **Approvals** Discounts above a limit, refunds, purchase orders and changes to master data go to a second person, by the amount rules you set
- **No self-approval** Nobody approves their own request
- **Two-step sign-in** An authenticator code or a passkey on a phone, laptop or security key, with recovery codes
- **Private fields** Salaries and full customer phone numbers are hidden from roles that do not need them
- **Your data, kept apart** Separate from every other client's, over encrypted connections
- **Backups** Every night, and restoring them is tested
- **Full history** Who changed what, and when
- **Updates are safe** An update never changes your records or resets a password someone has set

For detailed security questions, ask us for the customer security pack.

## Packages

Start with what you need and add the rest later. Switch a module off and **its data is kept**;
switch it back on and everything is where you left it.

<!-- columns -->
| Always included | Choose a package | Add when ready |
|---|---|---|
| Products and stock | Full ERP | HR and payroll |
| Billing and POS | Product catalogue (PIM) | Purchasing and vendors |
| Accounts | Warehouse (WMS) | CRM and loyalty |
| Reports | Online orders (OMS) | Manufacturing (pilot) |
| | | Fixed assets (pilot) |
| | | Expenses (pilot) |

A **pilot** is built and tested, and we run it together with you on its first live use.

Pricing is quoted for each client after the demo, based on the package, the add-ons and the
number of stores.

## Going live

<!-- steps -->
1. **Demo** On your own products and stores
2. **Setup Excel** Stores, items, users and taxes in one workbook
3. **Training** By role, with guides and short videos
4. **Acceptance test** Your team tests it with us
5. **We run it** Hosting, updates and nightly backups

- **Demo.** We show Wholeops on your own products and stores, so your team sees its own work,
  not a sample shop.
- **Setup.** Your stores, items, users and taxes go into one Excel workbook. You see a preview
  of every change before anything is applied, and the workbook can be applied again when
  something changes.
- **Training.** Each role learns only its own work, with a user guide, an admin guide and short
  videos.
- **Acceptance test.** Your team runs its own daily work on the system with us, and you go live
  when it passes. You can start with one store.
- **We run it.** Hosting, updates and nightly backups are ours. Our service target is sign-in in
  under 1 second and saves in under 2 seconds.

## What you need

- A computer or tablet with a current web browser at each till and desk
- An internet connection at each store
- A phone for store staff who receive and transfer stock
- A barcode label printer if you print labels, with PrintBridge on the PC it is connected to

## Questions clients ask

<!-- faq -->
- **Do we need to install anything?** No. Wholeops runs in the web browser. The only install is PrintBridge, on a PC that prints labels.
- **What if the internet goes down?** Billing needs a connection today. Billing with no internet is available as a pilot.
- **Does it make GST e-invoices and e-way bills?** Not yet. GST reports, including GSTR-1, are live.
- **Does it book couriers such as Delhivery or Shiprocket?** Not yet. Today orders go out with your own courier and a manifest.
- **Does it work with Shopify, Amazon and Myntra?** Today you export a product file laid out for each of them. A live link to a Shopify store is a pilot.
- **Can we run more than one company or GSTIN?** Several GSTINs under one company are available as a pilot.
- **Can staff see salaries or customers' phone numbers?** Only the roles you allow. Everyone else sees them hidden or masked.
- **Can we start small?** Yes. Start with billing, stock and accounts in one store, and add modules and stores when you are ready. A module you switch off keeps its data.
- **What does it cost?** We quote after the demo, based on the package, the add-ons and the number of stores.

<!-- lead -->
## See it on your own data

- Book a **30-minute demo** on your own products
- Pick **one store** for a pilot
- **[Your name]** · [Phone] · [Email]
