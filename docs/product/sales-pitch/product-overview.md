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
last_verified: 2026-12-03
review_by: 2027-03-03
supersedes: none
superseded_by: none
---

# Wholeops

One system for your stores, warehouse and online orders

Billing · Buying · Stock · Warehouse · Online orders · Accounts · Payroll · Customers

**How to read this book.** Each chapter covers one part of Wholeops and starts on its own page.
Features marked (pilot) are built and tested, and we switch them on together with you. Appendix A
lists them all. Shop words such as MRP or GSTIN are explained in Appendix C.

<!-- part: Getting to know Wholeops -->

<!-- icon: store -->
## Meet Wholeops

Wholeops is one computer system that runs a retail business: the stores, the warehouse, online
orders and the accounts.

Think of it as one big notebook that everyone in the business writes in. When a store sells a
shirt, the stock goes down, the customer earns points and the accounts are updated, all at the
same moment. Nobody copies anything into a second system or an Excel sheet.

<!-- stats -->
- **0.2 s** or less to save a bill at the till
- **421** ready reports, from sales to GST
- **0.33 s** for the slowest of those reports

These numbers come from a real client's live system, not from a test. Bills saved in 61 to 184
milliseconds (thousandths of a second), and all 421 reports ran.

### Five everyday problems it fixes

| Today | With Wholeops |
|---|---|
| The computer says 10 shirts, but the shelf has 7 | Every sale, delivery and transfer changes the stock the moment it happens |
| Billing, the warehouse, online orders and accounts each use a different tool | One system and one set of records, from the till to the accounts |
| Month-end takes days of matching Excel sheets | The accounts and GST fill themselves in from the day's work |
| Big discounts and refunds go through with nobody checking | Above the limit you set, a second person must say yes |
| New staff take weeks to learn the system | Each person learns only their own screens, with guides and short videos |

<!-- icon: link -->
## How it all fits together

Every part of Wholeops shares the same records, so each team starts where the last one stopped.

<!-- hub -->
- **One set of records**
- Store billing
- Phone app
- Buying
- Warehouse
- Online orders
- Catalogue
- Accounts and GST
- Payroll
- Customers
- Reports

### Each step starts from the one before

This is how a product travels through the business:

Order from the vendor → Goods arrive → Stock and price → Sold → Accounts and GST

The record of what arrived opens from the order. The vendor's bill opens from what arrived. The
accounts fill themselves in. Nobody types the same thing twice.

<!-- example -->
A store orders 100 kurtas from a vendor. When the box arrives, the team opens that order, counts
98 kurtas and saves. The 98 kurtas are now in stock with their price. The vendor's bill is made
from what was typed in, and the 2 missing kurtas are claimed back from the vendor.

### It runs in a web browser

Wholeops opens in a web browser, like a website, so store computers need nothing installed. Store
staff also get a phone app. The only small program to install is PrintBridge, on the computer
that prints barcode labels, so labels print without a print box popping up.

### Who uses it

<!-- plain -->
| Who | What they do in Wholeops |
|---|---|
| **Owner and head office** | See sales, stock and profit for every store, and approve anything above their limit |
| **Store manager** | Opens and closes the till, approves discounts, checks stock and today's sales on the phone |
| **Cashier** | Makes bills, takes payments and advances, prints the bill |
| **Buyer** | Orders stock from vendors and follows each order until it arrives |
| **Warehouse team** | Receives goods, checks their quality, puts them on the racks, picks and packs |
| **Online order desk** | Accepts online orders, sends them out and handles their returns |
| **Accountant** | Checks and pays vendor bills, files GST, keeps the books |
| **HR** | Attendance, leave, staff loans and salaries |

Each person sees only the screens and the stores their job needs.

<!-- part: The modules -->

<!-- icon: till -->
## Selling at the store (POS)

The till is where a store earns its money, and where money most often goes missing. Wholeops keeps
billing quick and checks every risky step.

Open the till → Scan → Offers apply → Take payment → Print the bill → Close the till

### At the counter

- **Scan and go.** Scanning a barcode adds the item at once, with no need to press Enter. To
  search, type any words in any order, such as "blue kurta M".
- **Sells only from the right store.** The till sells from the store the cashier is working in,
  and only from a store set up to sell, so nothing is billed from the warehouse by mistake.
- **Offers work themselves out.** Head office sets up offers once. They apply as items are added,
  and the Savings panel shows every offer, coupon, discount and loyalty point, with the total saved.
- **Pay any way.** Cash, UPI or card, or a mix of them. A bill saves in 0.2 seconds or less.
- **Advances.** Take money now for an order, an alteration or an item kept aside. Each advance gets
  its own receipt, and your accountant decides how GST applies to it.
- **Returns and exchanges** are made against the original bill, so the refund matches what was paid.
- **Find any old bill** by its number, the customer's mobile number or name, a GSTIN or an online
  order number.

<!-- example -->
A customer buys two shirts and a belt. The shirt offer applies by itself and the Savings panel
shows how much they saved. They pay ₹500 in cash and the rest by UPI, and the bill prints.

### Big bills and business buyers

The law asks for extra details on big bills. Wholeops asks for them at the right moment:

- **₹50,000 or more** to a buyer with no GSTIN: the till asks for the buyer's address.
- **Above ₹2,00,000:** the buyer's PAN, or a signed Form 97 if they have no PAN.
- **₹2,00,000 or more in cash** from one customer in one day is refused. Their cash bills from
  earlier that day, in any of your stores, count too.
- **Bills to a business:** the buyer's GSTIN is checked as it is typed, and the bill shows their
  legal name, address, order number and date, so they can claim the GST back.

The till warns the cashier while they are still billing. If something is still missing, the server
refuses the bill. A walk-in bill cannot carry these details, so the cashier takes the customer's
mobile number.

### Checks that stop leaks

<!-- cards -->
- **Discount limits** A discount above the cashier's limit waits for a manager to approve it
- **Closing the till** The cashier counts the cash. Wholeops shows what should be there, what was counted and the difference, and any difference goes to a manager
- **Card and UPI totals** At closing, the card machine and UPI totals are checked as well as the cash
- **Rules on the server** The legal checks run on the server, not just on the screen, so no till can skip them

<!-- note -->
**Coming as pilots:** billing with no internet (offline till), card payments straight from a Pine
Labs machine, sales incentives for salespeople, and custom jewellery orders priced from the day's
metal rate.

<!-- icon: phone -->
## The store phone app

Store staff carry the store in their pocket. The app uses the same records as the computer, so
nothing needs copying.

<!-- cards -->
- **Check any item** Scan it to see its price, its MRP, the stock in this store and in your other stores, and how old the stock is
- **Approve on the move** Anything waiting for a manager can be approved from the phone
- **Receive by scanning** Open a delivery or a transfer and scan each piece. A line turns green when it matches, amber when pieces are missing and red when there are extra
- **Ask for stock** Ask the warehouse or another store for stock, and see how much each one has free
- **Today's sales** Managers see the day's sales for their store
- **Basket for the till** Build a customer's basket on the shop floor and bill it at the counter

<!-- example -->
A customer asks for a size that is not on the shelf. The salesperson scans the tag, sees two pieces
in another store, and asks that store to send one across.

<!-- note -->
**Coming as a pilot:** stock counts by scanning, where several phones count one shelf, or the
whole store, together.

<!-- icon: truck -->
## Buying from vendors

A vendor is the supplier you buy from. From the order to the payment, each step starts from the one
before. Nothing is typed twice, and nothing is paid for that did not arrive.

Order → Receive → Check → Price check → Set MRP and save → Match the bill → Pay

### The purchase order

A purchase order (PO) is the list of what you want to buy, sent to the vendor.

- **GST worked out for you.** A vendor's price may include GST or have it added on top. You set
  which is normal for you, and any one order can be different.
- **The right kind of GST.** A vendor in another state charges IGST; a vendor in the same state
  charges CGST and SGST. The buying store and the vendor's state decide which, so you do not have to.
- **Approval by amount.** An order above the limit you set waits for an approver before it can
  go to the vendor.

### Receiving goods in five steps

A goods receipt is the record of what arrived. It is done in five steps, and each step can be done
by a different person:

<!-- steps -->
1. **Receive** What arrived and what the vendor's invoice says
2. **Check** What is really there, and at what price
3. **Price check** Each item against the last price paid
4. **Set MRP and save** Stock, barcodes and accounts update
5. **Pay** In full or in part, with TDS where it applies

- **Nothing enters stock until step 4,** so a mistake before that is fixed by going back a step.
- **Price changes stand out.** Items are sorted into new items, same price as last time, and
  price changed. Items at the same price can go on the shelf today, while a price change is still
  being decided.
- **MRP from your rules.** Each item shows its cost, its current MRP, a suggested MRP from your
  pricing rule, rounded to an ending such as 99, and the margin you make on it.
- **Extra goods need approval.** Anything more than the order asked for waits for an approver, or
  goes back to the vendor.
- **Barcode stickers** print straight from the saved receipt, each with its own MRP.

<!-- example -->
You ordered 100 kurtas at ₹400 each. The vendor sends 102 and bills ₹410 each. Wholeops flags the
2 extra pieces for approval and the higher price for a price check, before anything enters stock.

### Quality check on arrival

Inspect → Pass or fail → Hold the stock → Write it up → Close it

- **Inspect what arrives.** Record what you check against an inspection plan (a checklist), or
  your own. One failed check fails the whole inspection.
- **Failed stock is held,** so nobody can sell it. The problem is written up in a non-conformance
  report, which is closed once it is put right.

### The vendor's bill and returns

- **The bill is made for you.** The vendor's bill is made from what was typed in at receiving. If
  the invoice and what arrived differ, a debit or credit note is made by itself.
- **Three-way match.** Before paying, Wholeops checks the bill against the order and against what
  was actually accepted. Small differences within your limit pass (2% unless you change it).
- **No paying twice.** If the same vendor bill is entered twice, the second one is held.
- **Returns to the vendor** go back against the receipt they came in on, with a debit note. Goods
  rejected or damaged at receiving carry no cost.
- **Stock cost worked out for you.** Each item has one cost across all stores: the value of its
  stock divided by the number of pieces. Every sale records its cost at that rate.

<!-- note -->
**Coming as pilots:** asking several vendors for prices at once (RFQ), and batch and serial number
tracking.

<!-- icon: rack -->
## The warehouse (WMS)

Every piece has a bin, a numbered spot on a rack, so pickers walk straight to it instead of
searching.

Goods arrive → Put away → Bin → Pick by bin → Pack → Dispatch

<!-- cards -->
- **Racks and bins** Set up the racks and bins of each warehouse or store, and every item gets a bin
- **Put-away** Goods that arrive wait until they are placed in a bin. Putting away more than arrived is refused
- **Moving between bins** Every move is recorded, so the bin on the screen is the bin on the rack
- **Pick by bin** The pick list shows the bin for every line, so the picker goes straight to it
- **Pack** Picked goods are packed and checked before they leave
- **Transfers** Stock moves between stores and the warehouse, and the store that receives it scans it in on a phone

<!-- example -->
An online order needs a red scarf. The pick list says bin A3-2, so the picker walks straight to
rack A, shelf 3, spot 2.

<!-- note -->
**Coming as pilots:** wave picking, where many orders are picked in one walk, and stock counts.

<!-- icon: parcel -->
## Online orders (OMS)

Orders from your website, by phone and on WhatsApp go into one queue. Each one follows the same
steps, from the moment it arrives to the customer's door.

Accept → Choose a store → Pick → Pack → Bill → Manifest → Hand over

### Choosing which store sends it

- **Your rules decide.** The nearest store by pincode, the one with the most stock, the least busy
  one, the oldest stock first, or a split across more than one store.
- **Next best store.** If a store cannot fill an order, the order moves to the next one, and the
  reason is saved.
- **Urgent first.** An express order is marked and goes to the top of the queue.

<!-- example -->
A customer in Pune orders a dress on your website. Your rule is "nearest store first", so the order
goes to your Pune store, which picks it, packs it, prints the label and hands it to the courier.

### One page for each order

Each order has one page that shows everything about it: each item's status and store, the stock
kept aside for it, the picking and packing, the parcels, the bills, returns and refunds, the
messages sent to the customer, and who did what, and when.

### Sending it out

- **Labels first.** Each parcel gets a printed label, and a parcel with no printed label cannot go
  on the manifest.
- **Manifest and gate pass.** A manifest is the list of parcels handed to the courier together.
  It is numbered from the store's own series. A gate pass records the vehicle number and the driver.
- **Hand over.** One click sends off every parcel on the manifest, makes each order's bill, and
  marks the order shipped once all its parcels have gone.

### Returns

Approve → Receive → Quality check → Refund

The return, the stock coming back and the refund are saved together, so stock and money always
agree. Clicking twice never refunds twice.

<!-- note -->
**Today,** orders go out with your own courier and a manifest. Links to couriers such as Delhivery
or Shiprocket are not live yet. A live link to a marketplace or a Shopify store is a pilot.

<!-- icon: tag -->
## Product catalogue (PIM)

One place for everything that describes a product, ready for every place you sell it.

<!-- cards -->
- **Attributes** Colour, size, fabric and your own details, set up once and used on every product
- **Photos** Kept with the product, in one place
- **Files for each channel** Product files laid out for Shopify, Amazon and Myntra, checked column by column against each one's own layout
- **One record** The catalogue, the till and online orders use the same product, so a change shows everywhere

<!-- example -->
You add a new kurta once, with its colour, sizes and photos. The same kurta then shows at the till,
in online orders and in the product file you upload to Amazon.

<!-- note -->
**Coming as a pilot:** sending products straight to a live Shopify store. Today the channel files
are exported as CSV files.

<!-- icon: book -->
## Accounts and GST

The accounts are written by the day's work. A bill, a payment, a vendor bill and a payslip each
record their own entries, so month-end is a check, not a rebuild.

<!-- cards -->
- **Sales** Sales invoices, payments from customers and credit notes
- **GST** GSTR-1 and the sales register, with each line split into its value before tax and its GST, just as the invoice prints it
- **Money owed to you** How much each customer owes, and for how long
- **Money you owe** Vendor bills matched to the order and the goods receipt, then paid, with TDS where it applies
- **The books** Trial balance, ledgers and a day book of every entry
- **Cost of sales** Each sale records what its stock cost you, by itself

Only finance roles can see finance reports, wherever they are run, saved or shown.

<!-- example -->
A store sells a shirt for ₹1,050. From that one bill, Wholeops records ₹1,000 of sales and ₹50 of
GST, takes the shirt's cost out of the stock value, and adds the line to the GSTR-1 report.

<!-- note -->
**Coming as pilots:** matching the bank statement to the books, closing an accounting period,
several GSTINs under one company, fixed assets and expenses. GST e-invoices (IRN) and e-way bills
are not live yet.

<!-- icon: badge -->
## Staff and payroll (HR)

Attendance, leave, staff loans and salaries in one place, and recorded in the accounts.

- **Attendance and leave.** Staff apply for leave themselves and see how many days they have left.
  A request for more days than they have, or one that clashes with another, is refused with the
  reason.
- **Loans and advances** to staff are taken back from their salary.
- **Salaries.** Days absent and unpaid leave reduce pay. Each payslip shows the full salary, the
  deductions for PF, ESI, professional tax, TDS and loans, and the pay in hand, worked out to the
  paise.
- **Income tax.** The new or the old tax regime for each employee, with what they have declared.
- **Pay rises** are approved before payroll uses them.
- **Checked against the books.** Payslips are recorded in the accounts. A payroll check puts the
  payslips beside the accounts and the bank, so anything not yet recorded or paid shows up.
- **Salaries stay private.** Only payroll roles can see them.

<!-- example -->
A salesperson takes two days of unpaid leave this month. Their payslip shows the full salary, the
two days' pay taken off, the PF and other deductions, and the pay in hand. The salary is recorded
in the accounts by itself.

<!-- note -->
**Coming as pilots:** expense claims, and sales incentives worked out from each salesperson's sales.

<!-- icon: heart -->
## Customers and loyalty (CRM)

Know who your customers are, what they buy and how to reach them, with their permission.

- **One page for each customer.** Their loyalty tier and RFM group, their bills, what they spent
  after returns, their average bill, points, sizes, favourite store and salesperson, and whether
  they agreed to hear from you by SMS, WhatsApp and email.
- **Customer groups.** Build a group from rules such as spend, visits, last purchase, category,
  brand, store, tier or birthday month. The count updates as you type, you can see why each
  customer is in the group, and each saved version is kept.
- **Uploaded phone lists** expire on the date you set, and never count as permission to message.
- **Ready customer reports,** such as customer pulse, RFM and lifecycle, permission (consent) audit
  and coupon use.
- **Phone numbers protected.** Staff who do not need full numbers see them partly hidden.

<!-- example -->
You build a group of customers who spent over ₹10,000 last year but have not visited in three
months. You see exactly who is in it, and why, before you plan an offer for them.

<!-- note -->
**Coming as a pilot:** WhatsApp and SMS campaigns. They need your own sender account.

<!-- icon: ticket -->
## Service and repairs

For a business that services what it sells, from the customer's call to the fix.

Customer calls → Ticket opened → Assigned → Fixed → Closed

- **Service tickets.** A ticket is one customer request. Each ticket is numbered, given a
  priority, assigned to a person, fixed and closed, and every step is recorded.
- **Maintenance contracts** include a number of visits. The visits used are counted by themselves.

<!-- example -->
A customer calls about a machine that has stopped working. A ticket is opened, marked urgent and
given to a technician. When the job is done, the visit is counted against the customer's
maintenance contract.

<!-- icon: chart -->
## Reports

**421 ready reports.** Every one of them has run on a client's live system, and the slowest took
a third of a second.

- **Every area.** Sales and billing, stock, buying and goods receipts, transfers, GST, online
  orders, the product catalogue, accounts, HR, audit and management.
- **The filters you expect.** Dates, store and status. Reports about right now, such as current
  stock, need no dates.
- **Money as the invoice shows it.** Till bills include GST. Item reports split each line into its
  value before tax and its GST, with the item discount and the bill discount shown separately.
- **Run, export or schedule** a report. Each one shows only what the reader's role and stores allow.
- **Audit trail.** Who created, changed or deleted what, and when, plus every sign-in, print and
  report export.

<!-- example -->
The owner wants last month's sales for each store. They open the sales report, pick last month,
and see every store's sales at once, then export the report to share it.

<!-- icon: printer -->
## Labels and printing

Price tags and barcode stickers come straight out of Wholeops.

Goods saved → Stickers ready → Printed → On the shelf

- **Barcode stickers** from a goods receipt or an item list, each with its own MRP.
- **Silent printing.** Labels go straight to the label printer, with no print box to click,
  through PrintBridge, a small helper program on the computer the printer is connected to.

<!-- example -->
98 kurtas arrive and the receipt is saved. One click prints 98 barcode stickers, each with the
right MRP, on the label printer at the receiving desk.

<!-- part: Running it -->

<!-- icon: shield -->
## Keeping it safe

Each person can do only their own job, risky steps need a second person, and your data is backed
up every night.

<!-- cards -->
- **Roles** Ready-made roles you can adjust, so each person sees only the screens their job needs
- **Stores** Each person works only in the stores they have been given
- **Approvals** Big discounts, refunds, purchase orders and changes to master data (the main lists, such as items and prices) go to a second person, using the limits you set
- **No approving your own** Nobody can approve their own request
- **Two-step sign-in** A code from an authenticator app, or a passkey on a phone, laptop or security key, with recovery codes
- **Private details** Salaries and full customer phone numbers are hidden from roles that do not need them
- **Your data, kept apart** Separate from every other client's, and sent over encrypted connections
- **Backups** Every night, and restoring them is tested
- **Full history** Who changed what, and when
- **Safe updates** An update never changes your records or resets a password someone has set

For detailed security questions, ask us for the customer security pack.

<!-- icon: layers -->
## Packages

Start with what you need and add the rest later. Switch a module off and **its data is kept**.
Switch it back on and everything is where you left it.

<!-- columns -->
| Always included | Choose a package | Add when ready |
|---|---|---|
| Products and stock | Full ERP | Staff and payroll |
| Selling at the store | Product catalogue (PIM) | Buying from vendors |
| Accounts | Warehouse (WMS) | Customers and loyalty |
| Reports | Online orders (OMS) | Manufacturing (pilot) |
| | | Fixed assets (pilot) |
| | | Expenses (pilot) |

A **pilot** is built and tested, and we run it together with you the first time it goes live.

Pricing is quoted for each client after the demo, based on the package, the add-ons and the number
of stores.

<!-- icon: flag -->
## Going live

From the first demo to running your stores, in five steps.

<!-- steps -->
1. **Demo** On your own products and stores
2. **Setup Excel** Stores, items, users and taxes in one workbook
3. **Training** By role, with guides and short videos
4. **Acceptance test** Your team tests it with us
5. **We run it** Hosting, updates and nightly backups

- **Demo.** We show Wholeops with your own products and stores, so your team sees its own work,
  not a sample shop.
- **Setup.** Your stores, items, users and taxes go into one Excel workbook. You see a preview of
  every change before anything is applied, and the workbook can be applied again when something
  changes.
- **Training.** Each person learns only their own work, with a user guide, an admin guide and
  short videos.
- **Acceptance test.** Your team runs its own daily work on the system with us, and you go live
  when it passes. You can start with one store.
- **We run it.** Hosting, updates and nightly backups are ours. Our target is sign-in in under
  1 second and saving in under 2 seconds.

### What you need

- A computer or tablet with an up-to-date web browser at each till and desk
- An internet connection at each store
- A phone for staff who receive and transfer stock
- A barcode label printer if you print labels, with PrintBridge on the computer it is connected to

<!-- appendix -->

<!-- icon: star -->
## Pilot features

A pilot is built and tested. We switch it on together with you and run its first live use with you.

| Area | Pilot | What it does |
|---|---|---|
| Selling at the store | Offline till | Keeps billing going when the internet is down |
| | Pine Labs | Card payments straight from a Pine Labs machine |
| | Jewellery orders | Custom orders priced from the day's metal rate |
| | Sales incentives | Rewards worked out from each salesperson's sales |
| Phone app | Stock counts | Several phones count a shelf or a store together |
| Buying | Vendor quotes (RFQ) | Ask several vendors for prices at once |
| | Batch and serial numbers | Track each batch, or each single piece |
| Stock | Consignment stock | A vendor's stock on your shelf, billed when sold |
| Warehouse | Wave picking | Pick many orders in one walk |
| Online orders | Live store link | A live link to Shopify or a marketplace |
| Wholesale | Drop ship | The vendor ships straight to your customer |
| Accounts | Bank matching | Match your bank statement to the books |
| | Period close | Lock a month once its accounts are checked |
| | Several GSTINs | More than one GST number under one company |
| | Fixed assets | Track what you own, like machines and furniture |
| Staff | Expense claims | Staff claim back money they spent for work |
| Customers | WhatsApp and SMS | Messages to customer groups, from your own account |
| Everywhere | AI assistant | Finds stock, orders and reports, and makes drafts |
| Add-on | Manufacturing | Make your own products from raw material |

<!-- icon: question -->
## Questions clients ask

<!-- faq -->
- **Do we need to install anything?** No. Wholeops runs in the web browser. The only install is PrintBridge, on a computer that prints labels.
- **What if the internet goes down?** Billing needs a connection today. Billing with no internet is available as a pilot.
- **Does it make GST e-invoices and e-way bills?** Not yet. GST reports, including GSTR-1, are live.
- **Does it book couriers such as Delhivery or Shiprocket?** Not yet. Today orders go out with your own courier and a manifest.
- **Does it work with Shopify, Amazon and Myntra?** Today you export a product file laid out for each of them. A live link to a Shopify store is a pilot.
- **Can we run more than one company or GSTIN?** Several GSTINs under one company are available as a pilot.
- **Can staff see salaries or customers' phone numbers?** Only the roles you allow. Everyone else sees them hidden or partly hidden.
- **Can we start small?** Yes. Start with billing, stock and accounts in one store, and add modules and stores when you are ready. A module you switch off keeps its data.
- **What does it cost?** We quote after the demo, based on the package, the add-ons and the number of stores.

<!-- icon: words -->
## Words used in this book

<!-- plain -->
| Word | What it means |
|---|---|
| **Advance** | Money a customer pays now for something they collect later |
| **Approval** | A second person saying yes before something goes through |
| **Barcode** | The striped code on a sticker that a scanner reads |
| **Bin** | A numbered spot on a rack where stock is kept |
| **CGST, SGST, IGST** | The parts of GST. A sale inside one state carries CGST (central) and SGST (state); a sale to another state carries IGST (integrated) |
| **Credit note** | A note that lowers what a customer owes you, for example after a return |
| **CSV** | A simple spreadsheet file that other systems can read |
| **Debit note** | A note you send a vendor to claim money back, for example for goods returned or missing |
| **E-invoice (IRN)** | A GST invoice registered on the government portal, which gives it an IRN number |
| **E-way bill** | A government permit needed to move goods above a certain value |
| **Form 97** | The form a buyer signs when they have no PAN |
| **GST** | Goods and Services Tax, the tax on what you buy and sell |
| **GSTIN** | A business's 15-character GST number |
| **GSTR-1** | The GST return that lists your sales |
| **Goods receipt** | The record of what arrived from a vendor |
| **Ledger** | The account page for one thing, such as cash, sales or one vendor |
| **Manifest** | The list of parcels handed to a courier together |
| **Margin** | What you make on an item: its price minus its cost |
| **MRP** | Maximum retail price: the highest price an item may be sold for, printed on it |
| **Non-conformance report** | A report of goods that failed a quality check, and how it was put right |
| **PAN** | A person's or company's income tax number |
| **Pilot** | A feature that is built and tested, which we switch on together with you |
| **POS** | Point of sale: the till where a store bills its customers |
| **Purchase order (PO)** | The list of what you want to buy, sent to a vendor |
| **Put-away** | Placing goods that arrived into their bins |
| **RFM** | How recently, how often and how much a customer buys |
| **Server** | The main computer that keeps your records and runs the checks |
| **TDS** | Tax deducted at source: tax you hold back from a payment and pay to the government |
| **Three-way match** | Checking a vendor's bill against the order and what actually arrived |
| **Till** | The billing counter and its cash drawer |
| **Trial balance** | A list of every account's total, used to check that the books add up |
| **UPI** | Paying straight from a bank account with a phone, often by scanning a QR code |
| **Vendor** | A supplier you buy from |
| **WMS, OMS, PIM, CRM, HR** | Short names for the warehouse, online orders, product catalogue, customers, and staff and payroll |

<!-- lead -->
## See it on your own data

- Book a **30-minute demo** on your own products
- Pick **one store** for a pilot
- **[Your name]** · [Phone] · [Email]
