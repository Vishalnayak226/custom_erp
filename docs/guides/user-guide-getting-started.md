---
doc_id: DOC-78F8FF850A-01
title: User Guide: Getting started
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
verification_scope: links checked by doclint; the screen-pages paragraph (POS tabs, a reload keeping the tab and the + New page) checked in a browser on 2026-12-09 (ask 493); the rest of the page not re-walked; owner approval pending
---

# User Guide: Getting started

Part 1 of 9 of the [User Guide](user-guide.md). Next: [Selling and checking stock](user-guide-selling-and-stock.md).

## 1. What is this system?

Think of this system as one big digital notebook that your whole business shares. Instead of writing sales in one notebook, stock in another, and money in a third — everything goes into the same place. That way, everyone (the cashier, the warehouse person, the accountant, the owner) is always looking at the same, up-to-date information.

## 2. Logging In

1. Open the app in your web browser. You'll see a **login screen**.
2. Type in your **username** and **password** (your manager or admin gives these to you).
3. Click **Login**.
4. **The first time you sign in** — and the first time after an administrator has reset your password — you are asked to **Set your own password**: type the password you were given, then your new one twice. Nothing else in the system opens until you have done this, so the password your administrator knows never stays in use. If you forget your password later, ask your administrator to reset it; you will be asked to choose a new one again.
5. Only administrator accounts (Admin and Super Admin) are asked for a **6-digit code** from an authenticator app on their phone. This is called **MFA** (Multi-Factor Authentication) — an extra lock on the door, on top of the password. The authenticator app lists it as **Wholeops ERP** (one set up before December 2026 may still read *CustomERP*; it works the same). Everyone else signs in with username and password only. On your own computer you can tick **Remember this device** to skip the code there for a while (see below).
6. If you type your password wrong too many times in a row, the system will temporarily lock your account to keep it safe. Wait a bit and try again, or ask an admin for help.
7. **Forgot your password?** Click **Forgot password?** under **Sign In**, type your username or e-mail and click **Send reset link**. The e-mail's link opens **Set a new password**: type it twice and click **Set password**, then sign in with it. The link works once and for a limited time (your administrator sets how long). No e-mail on your account? Ask an administrator to reset the password instead.

### If your role uses MFA: your recovery codes

The very first time you set up MFA, the app shows you **ten recovery codes** and asks you to tick a box confirming you have saved them. Take that seriously — **this is the only time they are ever shown.** The system stores only a scrambled fingerprint of each one, so nobody, including your administrator, can look them up for you later.

- **Save them somewhere that is not your phone.** A printed copy in a locked drawer, or your password manager. Saving them on the phone that holds your authenticator app defeats the point: if you lose the phone, you lose both.
- Use **Copy** or **Download** on that screen if it helps — Download saves a small text file.
- **Each code works once.** On the login screen, if you don't have your phone, click **"Lost your phone? Use a recovery code"** and type one in instead of the 6-digit code. Dashes, spaces and capitals don't matter.
- After you sign in with a recovery code, you'll see a message telling you how many you have left. **That message is a prompt to act, not just information** — see below.

### Remember this device (fewer codes on your own computer)

On the code screen, tick **Remember this device for 30 days** before you click **Verify**. For the next 30 days, signing in **on that browser** asks only for your username and password — no code. Your administrator sets the number of days (Configuration → Security → **Remember a device for**; 0 hides the tick box).

- **Tick it only on your own computer or phone.** Never on a shared counter PC, a cyber café or someone else's laptop: anyone who then knows your password could sign in as you there.
- **The password is always asked.** Remembering only skips the 6-digit code.
- **It stops by itself** when the days run out, when you change your password, when you set up a new authenticator, or when an administrator resets your two-factor setup.
- **To stop it yourself** — a lost laptop, a computer you no longer use: **My Profile → Two-Factor Recovery → Forget remembered devices**. Every browser you ticked asks for the code again at its next sign-in, this one included.

### Moving your authenticator to a new phone

Do this *before* you get rid of an old phone if you can, but it also works afterwards as long as you can still sign in (with a recovery code, if need be).

1. Sign in and open **My Profile** from the account menu.
2. In the **Two-Factor Recovery** panel, click **Set up a new authenticator device**.
3. Confirm your **password** (not a code — the whole point is that your old device may be gone).
4. Add the code shown to the authenticator app on your **new** phone, then enter the 6-digit code it displays.
5. Your old device stops working at that moment, and you are given a **fresh set of recovery codes** — save these too; the old set no longer works. Any browser you had ticked **Remember this device** on asks for the new code at its next sign-in.

Your old authenticator keeps working the whole time until step 4 succeeds, so it is safe to start this and change your mind.

### Signing in with a passkey instead of a code

A passkey uses your phone, laptop or security key (with its PIN, fingerprint or face) in place of the 6-digit code. It cannot be used on a look-alike site, so it is the safest second step.

1. Sign in and open **My Profile**. Under **Passkeys**, click **Add a passkey**, name it (for example *Office laptop*) and approve it on your device.
2. Next time, after your password, click **Use a passkey** and approve on the device. The 6-digit code and recovery codes still work.
3. To stop using one, click **Remove** next to it. If you lose the device, ask your administrator to reset your two-factor sign-in: it removes your passkeys as well.

You can keep up to ten passkeys. The button shows only if your browser supports passkeys and you have added one.

The same panel shows **how many recovery codes you have left** and lets you generate a new set at any time (which immediately cancels the old set). If it says you have none, generate some now — with no codes and no phone, only an administrator can get you back in.

**If you have lost both your phone and your codes**, ask an administrator to reset your two-factor setup for you (ADMIN_GUIDE §Users & Roles). You'll be asked to set it up again from scratch at your next login.

Once you're in, you'll see a **sidebar** on the left. **It only shows what your role can actually use** — if a colleague has menu entries you don't, that's your role, not a fault. A whole module disappears if you have no access to anything inside it, and your business only sees the modules it has licensed. Within a screen, buttons you can't use aren't shown either: if you can view a list but not add to it, you'll see a small **"Read-only for your role"** label where the **New** button would be. Ask your administrator if you need more access. A **Read-only · changes paused** strip at the foot of the window means an administrator has paused changes for the whole business: you can open and look up everything, but saves are refused until the strip goes. A till keeps any offline bills and sends them then.

## 3. Finding Your Way Around

The sidebar has **fifteen top-level entries**. Most are module groups: hover one and its screens slide out to the right (click it instead if you are on a touchscreen or using a keyboard). Some groups inside a module (WMS's **Inbound**, each **Setup** module, each **Reports** area, each **Settings** group) open a second menu beside them the same way. Two entries — **Home** and **Knowledge Center** — have no flyout and open straight away. The entry for the screen you are on stays highlighted, also when a link in a report or document opened it; a list with no entry of its own highlights its module. A menu never covers your work: pressing anywhere on the screen closes it, and while a drop-down list or date picker on the screen is open, pointing at the sidebar opens nothing.

**Where you land, and the labels (Stage 47.14.5).** After you sign in the ERP opens on the screen your administrator chose for your role (a cashier on POS, say), and on Home if you cannot open it. A sidebar entry marked **Preview** or **Experimental** is not finished yet; your administrator may hide those. In every list, an empty list is a dashed box, a screen you may not open is amber, and a failure is red with **Retry**. A very long table shows the first rows and adds more as you scroll; **Ctrl+F**, printing or a column sort shows them all. The button under it counts the rows shown of all (*200 / 500*), and a report's **Total** line stays under the table (items 319.4, 319.5).

**Hide the menu for more room.** The **☰** button at the top left, beside the search box, hides the whole sidebar — like Gmail — so the screen you are working in gets the full width. Click it again to bring the menu back. Your browser remembers the choice, so the menu stays hidden (or shown) the next time you sign in. On a phone the same button opens the menu as a slide-out drawer instead. The Wholeops logo heads the sidebar; while the menu is hidden it moves beside **☰** (on a phone just the globe symbol shows there), so it is always on screen. The browser tab names the screen you are on, e.g. *Cost Center | Wholeops*. Your company's name, when your administrator has set it, shows beside the logo and in the tab (*Cost Center - Minn Jewels | Wholeops*). On a test or development copy of the system the sign-in card says so (*Development environment - not the live system*) and every tab title starts with **[Dev]**, so you never mistake it for the live one.

**Every transaction screen looks the same.** POS, Purchase Order, Goods Receipt, Purchase Return, Stock Transfer, Returns, Vendor and Sales Invoices, Debit Notes, Credit Notes and Journal Vouchers are each **one fixed screen that does not scroll** — like a shop's billing screen. Top to bottom:

- **The bar** — the screen's name, a small chip with **who you are signed in as and your store**, the **totals and tax** of what you are entering, and the main button (**Create Draft**, **Save receipt**, **Complete Sale**…).
- **The header boxes** — vendor, addresses, invoice details and so on, packed close together.
- **The add-item row** — scan or search an item and add it.
- **The items** — the only part that scrolls. Its column headings stay in place while you scroll through a long list.

**Lists stand still too.** On a list screen (Stock on Hand, any master list, the list a screen opens on) the list fills the window and scrolls inside its own panel; its headings, filters and pager, and everything above it, stay where they are. On a phone, or a window too short to hold it, the page scrolls as one instead. Setup forms and reading pages (Home, Configuration, Help) scroll as a page, as they need to.

**Any window size, any zoom.** Make the browser window small, or zoom in or out (**Ctrl +** / **Ctrl −**, **Ctrl 0** to reset), and every screen rearranges itself rather than breaking:
- **The top bar** moves its buttons onto a second row when they no longer fit. **Refresh** is the round-arrow icon beside the store button. **Reset** (clears this browser's cached copies and unsaved work) is in the user menu at the bottom left, under **My Profile**.
- **Summary tiles** at the top of a screen (Control Panel, Finance, Reports, System Status) keep every word whole. When a tile gets narrow, its figure and the note under it move onto the next line.
- **A table wider than the window** scrolls sideways, usually inside its own panel and otherwise with the whole page. Nothing is cut off.
- **A transaction screen in a short window** keeps its bar, header and at least a few item rows. The page scrolls to reach the rest, so the items are never squeezed out of sight.

**In a phone's browser** (Safari on an iPhone, Chrome on Android), open the same address and sign in as usual. The menu is the **☰** drawer, and each screen fits between the browser's top and bottom bars, so its last rows and buttons are never hidden under them. Swiping to the end of a list stops there; it does not drag the whole screen or reload the page. On an iPhone, tapping a box no longer zooms the page in. Pinch with two fingers to zoom when you want to. The search box has no keyboard-shortcut hint on a phone (item 353). Tap a module in the menu and its screens open and stay open until you tap a screen or anywhere else. A list's copy button shows beside each code or number all the time, so one tap opens the record and a tap on the button copies it (377). A computer with a mouse keeps the hover menus. On a touch screen the till, Goods Receipt, the handheld receiving and loading screens and the order pick and pack steps get finger-size buttons and a larger scan box; with a mouse, a keyboard or a scanner they stay compact (370.8).

**A button that changes records for good says what it does (370.8).** Under **Post**, **Cancel order**, **Close period**, **Refund** and **Delete**, a short grey line says what the click will do: *Adds 12 units to stock*, *Frees its reserved stock*, *Postings dated in it are refused*, *Records it; sends no money*, *Hidden from every list*. In a row's **⋯** menu it is the item's second line.

**Long tasks run while you work.** A large export, an import or a photo copy runs on the server, not in your browser. When you start one, a **Tasks** button (three lines, with a count) appears in the top bar. Click it to see each task with its bar, how many of how many are done (*1,200 of 5,000*) and the time left. Go to any other screen, or close the tab and sign in again later: the bar is still there. When a task ends, a message pops up (**Done** or **Failed**); click it to open the list. **Cancel** stops a task that is still running, **Download** gets an export's file and **Error file** gets the rows that did not go in. Finished tasks stay in the list for a day. The button shows only while you have a task.

**Creating something and looking at what you've already made are two different pages** — the way Odoo, ERPNext and Zoho work. Every screen where you record something (Purchase Order, Goods Receipt, Purchase Return, Stock Transfer, Location Movement, Journal Vouchers, ASN, RFQ and its quotes, Expenses, Fixed Assets, Payment Proposals, Yard Board, Sticker Printing's Print tab, the manual order in OMS → Orders, Marketplace's settlements / bookings / manifests, Manufacturing's orders, and HR's Attendance, Leave, Payroll, Loans/Advances and My Requests):

- **opens on the list** — what has been saved, newest work and its status, with the count beside the screen's name;
- **long lists page and search the whole list.** Stock Adjustment, Material Issue, Delivery Challan, Job Work, MRP Change and Location Movement show 50 records at a time with **Previous** / **Next**. The count and the range above the list (*1-50 of 71*) are for the whole list, not the page. **Show** and the search box (type, then press Enter) look through every record, so an old one is found even when it is not on the first page. A view the screen works out itself (*Open returns*, *Due back in 7 days*, *Exceptions*) reads every open record at once. Past 500 it says *Newest 500 of N · search narrows*;
- **+ New …** at the top right (for example **+ New Purchase Order**, **+ Mark Attendance**) opens the form as a page of its own, titled with a breadcrumb such as **Purchase Orders › New purchase order**;
- the breadcrumb's first word, or your browser's **Back** button, returns to the list. Anything you half-typed is kept: **+ New** (or **Forward**) brings it back, until you save it or leave the screen. A **purchase order** and a **goods receipt** are kept longer: through a reload, a closed tab or another screen, until you save them or click **Reset**;
- **saving returns you to the list**, where the new record is now shown with its next steps (Submit, Approve, Post, Print…).

The POS till is the exception: it opens ready to sell, and its **Sale** / **Return** / **Advance** tabs switch in place.

A reload (F5) keeps you where you were: every screen opens on the tab you had open (the till's **Return** or **Advance**, an E-way bills or E-invoice tab, a GRN inbox tab), and a **+ New** page stays on New.

It also keeps the screen itself, the way an app on a phone does (item 513). The boxes you typed and the choices you picked come back, with the rows you ticked, the report or search you ran, a dialog you had open (with what you typed in it) and how far down you were. The report or search runs again, so its figures are fresh. Only the screen on view is kept, and only until you close it. Open another screen, cancel or close the dialog, save or finish the document, sign out, close the tab or press **Reset**, and nothing comes back. The till's sale in progress is not kept this way. Lines typed into a document's table are not kept either, except on a purchase order and a goods receipt (they keep their own work).

| Sidebar entry | What lives inside |
|---|---|
| **Home** | Opens directly. This is where you land when you first sign in — see "Home, your landing screen" below. |
| **POS** | POS / Billing (§4) · POS Profiles · Offline Sync Review · Offline Queue Gaps · Offline Sales (§4.12) |
| **Financial Accounting** | Home, Approvals (§10), then **General ledger** (Trial Balance · Chart of Accounts · Accounting Periods · Journal Vouchers) · **Payables** (Vendor Invoice · Payment Proposals · Debit Notes · Vendor Credit Notes) · **Receivables** (Sales Invoice · Customer Credit Notes · E-Invoice (IRN) · E-Invoice Settings) · **Bank** (Bank Reconciliation) |
| **OMS** | Home (§9A) · Orders (§9A) · Pending Orders · On hold · Unsent answers (§9A.8) · Channels · Online selling (§9A.17) · Returns, then two groups that each open beside it: **Fulfilment** (Pick (§9A.9) · Pack (§9A.10) · Ship · Make manifest · Manifests · On the way (§9A.11) · Store pickup (§9A.11a)) · **Settlements & freight** (Settlements · Settlement reconciliation (§9A.12) · Carrier claims · Freight invoices (§9A.12a)). OMS's own configuration — channel connectors, SKU mapping, bundles and its lists — is **Setup → OMS → OMS settings** (§9A.13). |
| **CRM** | Home · Customers · Worklist · Pipeline · Inbox, then three groups: **Marketing** (Segments · Templates · Campaigns · Journeys · Messages · Ready to send) · **Service** (Tickets · Feedback · Service desk · Service Tickets) · **Loyalty** (Customer Points · Tiers · Points Movement · Coupon use · Campaign results · Generate coupons · Coupons · Referrals), then Settings |
| **Reports** | **Home** (live figures), then one entry per area — Sales, Procurement, Inventory, WMS, OMS, CRM, Finance, Manufacturing, PIM, HR and the rest. Point at an area and its reports open beside it (§9). **Schedules** is last. |
| **Procurement** | Purchase Requisitions · Purchase Order (§6) · ASN · **Goods Receipt** · Gate Entry · **Purchase Return** (§6.5) · Vendors · RFQ / Quotes |
| **Inventory** | Home (§5.3) · Stock on Hand (§5) · Inventory Ledger (§5.4) · Stock Movement (§7) · Allocation · Stock Requests · Requests to Fulfil, then three groups: **Planning** (Planning · Planning Proposals · Planning Runs · Planning Readiness · Planning Policies · Planning Events · Forecast Overrides) · **Adjust & issue** (Stock Adjustment (§5.5) · MRP Change (§5.6) · Material Issue · Delivery Challans) · **Locations** (Move Stock · Stock Locations · Locations by Store · Locations by Transaction), then Sticker Printing (§7A) |
| **WMS** | Home · Labour plan · Labour standards · Warehouse Billing, then three groups that each open beside it: **Inbound** (Appointment Calendar · Dock Doors · Yard Board · Trailers · RF Receiving · Putaway · Cross-Dock Plans) · **Storage & Control** (Bin · Bin Conditions · Bin Generator · LPN / Cartons / Pallets · Look up an LPN · Bin Replenishment · Location Movement · Cycle Count · ABC count plan · Count lines · RF Lot & Serial · Holds · Place Hold · Hold Release Requests) · **Outbound** (Waves · Wave / Batch Picking · Mobile Picking · Sortation / Put-Wall · Loading) |
| **HRM** | Home (expense claim counts) · My Requests · Attendance · Leave · Shift Roster, then three groups: **Payroll** (Payroll · Payroll Export · Tax & Benefits · PF ECR · Form 24Q · Salary arrears · Loans/Advances) · **Onboarding** (Onboarding/Offboarding · Accept offer · Login from onboarding) · **Performance** (Appraisals · Calibration · Rating spread · Training), then Grievances · People analytics · Certificates expiring · Fixed Assets (§6.7) · Leases · Expenses |
| **Manufacturing** | Production: Production Orders · Production Schedule · Job Work — Planning: MRP Suggestions · Supply Proposals — Quality: Quality Inspections · Certificates · Non-conformance — Maintenance: Maintenance Orders |
| **PIM** | Home · Workbench · My Work · Workflow runs · Media Library · Supplier Submissions · Design Values, then two groups: **Channels** (Catalogs · Templates · Feeds · Listing Drift) · **Data quality** (Stewardship · Category Rules · Checklists), then Range · Markdowns · PIM Reports. PIM's setup lists (families, attributes, workflows, channel maps, import and export templates) are under **Setup → PIM**. |
| **Setup** | The module names; point at one and its reference lists open beside it (§8) |
| **Settings** | Admin-only: Configuration · Credentials, then four groups that each open beside it: **Users & Access** (Users · Roles · Approval Rules) · **Customize** (Prefix Configs · Dynamic Labels · Database Schema Design · Extension Hooks · Extension tokens) · **Monitoring** (Activity Log · System Errors · Integration Payloads · Async Jobs · Security Events · Access Review · Trace & Evidence · Breach Notifications · Emergency Controls · System Status · Deployment history · Backup history) · **Platform** (Control Panel · Clients · Releases · Certificates · Slow queries · Query plan · Capability maturity · Tenant Entitlements · Tenant Usage · Data Console — platform operator) |

A group (**Planning**, **Fulfilment**, **Marketing**, ...) opens beside its row when you point at it (373). On a phone, a group such as **Inbound** opens under its own row instead of beside it.


![The sidebar, showing its top-level entries](img/sidebar.png)

**You only see what your role can use.** If a module or a screen isn't in your menu, your role doesn't have access to it — that's the system working, not something missing. Ask your administrator if you need it. **Home**, **Reports** and the **Knowledge Center** are there for everyone; if you approve documents, your queue is on **Home** ("waiting on you") even when you have no Finance menu.

**Back and Forward.** The browser's **Back** and **Forward** buttons move between the screens you opened, as on any website — Back from **Reports** returns to the screen you came from, it does not close the system. Moving to another page of a list, or searching it, does not add a step, so one Back press is one screen.

**Notices at the top.** A coloured strip across the top of the page carries a short notice (on a test copy of the system, for example, "SIMULATED ENVIRONMENT"). Click **×** at its right end to close it. It stays closed in that browser until a different notice appears.

**Names, not codes.** Wherever you pick or see a record — a department, a warehouse, a vendor — the screen shows its **name**. The system's own reference (for example `Department/HQ/2026/000001`) is still what gets stored; hover over the box or cell to see it, and the copy button next to a list value still copies it.

**Items show their full detail (363.1, 375.1).** Wherever a table has an **Item**, **SKU** or **Product** column, in every module — the sticker print history, a transfer's lines, a document's item list, an OMS task's items — two small lines under the item's name say exactly what it is: **Design No** D86 · **Combination ID** D86-RED-7 · **Barcode** 8901234567890, then every attribute, **Colour** Red · **Polish** Gold · **Size** 7, in your business's attribute order. Entry lines that list the item's code in grey under its name (stock adjustment, MRP change, material issue and return, delivery challan, job work, sales invoice, a stock request's Send list, late PO lines) show the same lines there instead (363.5). A table that already has its own column for a value (Design No, Barcode, Colour, ...) does not repeat it. A field your role may not see is not shown. Items that are not in a table show the same lines too (375.4): a line in the till's cart, the till's search rows (their attributes, beside the Design No, Combination ID and Barcode columns), the **Mobile Picking** card (the item's name in large type, then its detail), the item **RF Receiving** asks a quantity for, and every item in the **Store app** (§10A.5).

**Copy a document number.** Every document number in a list - a bill, an order, a GRN, a transfer, a return - has a small **Copy** button beside it (ask 339). Click it to copy the number, then paste it into a search box, a message or another screen. Where the number is a link, the link still opens the document.

**Dates.** Click any date box to open a calendar: the arrows change month, clicking the month name lets you jump by month or year, **Today** fills in today and **Clear** empties the box. You can still type a date straight into the box. From the keyboard, **Alt+↓** opens the calendar, the arrow keys move a day or a week, **Page Up/Down** a month, **Enter** picks and **Esc** closes.

### Home, your landing screen

Home is where you land right after signing in (and the "Home" link at the top of the sidebar, or a click on the Wholeops logo, always takes you back there). Home is for dashboards, not shortcuts. It is built from your own role:

- **Finish setting up** (administrators only) — how many setup steps are left and which one is next.
- **Your role's dashboard** — the custom dashboard set as your role's Home (see **9.2 Custom dashboards** in the [reports and orders guide](user-guide-reports-and-orders.md)), with **Open in Dashboards** to work with it in full. If none is set, this part is simply absent.
- **What's waiting on you** — when Approvals is something you use: a card reading *Waiting · due soon · overdue* (click it to open Approvals) and, under the cards, the documents waiting on you, overdue first. Each row has **Approve** and **Reject** (a reason is required to reject); **Approve all** approves every row that may be decided together, in one go (340.2). A document is *Due soon* and *Overdue* after the hours your administrator set for approval reminders and escalation, or after 24 and 48 hours when those are off.
- **My work** (370.6) — under the approvals, the first five other things waiting for you: stuck order-desk queues, catalog tasks, CRM follow-ups, failed or unanswered transactions, data-quality problems. Each row says **Why** it is yours, how long it has been **Waiting** (*40 min*, *5 h*, *3 d*; point at it for the date and time) and the **Next step**, such as *Fix the cause and retry*. **Open** takes you to the screen where you do it; **All** opens the whole **My work** list. When nothing else is waiting, this part is absent.
- **Today's numbers**, beside it, for the screens your role uses. Click a tile to open its list.
  - **Sales today**, with the number of bills, for all your stores. Administrators and Store Managers only.
  - **POs to receive**: approved and part-received purchase orders.
  - **GRNs to price**: goods receipts waiting at the Price step.
  - **Stock alerts**: items running low at your working store, by the same rule as Inventory home. The tile opens it.
- **Get started** — while your company is still setting things up, this names the first master record (a Vendor, an Item, a Location…) you need before the rest of the screen has anything to show, with a link straight to creating it.

Home has no shortcut tiles and no list of recent records. To reach a screen, use the sidebar, or press **Ctrl+K** and pick from **Favourites** or type its name. To get back to a record you opened, press **Ctrl+K**: its **Recent** list holds the last screens, reports and documents you opened.

From your second visit onward you land back on whichever screen you were last using instead of Home, so you can pick up where you left off — click **Home** in the sidebar any time you want to return to it on purpose. Refreshing the browser (F5) works the same way: you stay on the same screen, the menu stays scrolled where it was, and the page comes back at the same scroll position — also after you have read a Help article and moved on. A refresh does not blank the page: from its first moment you see the screen as it was (tab name, menu, top bar, store, the page itself), and the live screen takes its place with its names already filled in. Only what changed meanwhile is briefly tinted. Opening a screen that takes a moment to load shows a faint outline of a screen until it arrives (item 488). The browser's **Back** button works the same way between screens (370.6): the screen you go back to comes back scrolled where you left it, with its search and page, and the row you last clicked on it is tinted so you can see where you were. A link to a list or a screen that you paste into an open ERP tab opens it. If your role cannot open it, a short note says **No access to** *list or screen* (or **No such list**) and the screen you were on stays (items 319.2, 439.2).

**A new version reaches you by itself.** You never need a hard refresh. After an update, the ERP reloads at your next sidebar click, or while the tab sits unused. It waits while you are typing, saving, have a dialog open, or have lines on the till, a purchase order, an RFQ or a return. Offline sales, your sign-in, saved filters and drafts stay.

**A dropped line does not lose your work.** If the connection drops, a strip at the bottom reads **Connection lost · retrying**. Screens that only show data load again by themselves once the line is back, and so do saves the ERP knows are safe to send twice (it sends them with the same key, so they post once). Any other save is never sent twice: you get a message, and you press Save again when the line is back. Screens you have opened once come back at once while their numbers refresh behind.

**The store you are working at is at the top right**, beside Refresh. Everything you do — a sale, a purchase order, a transfer — is done at that store, and the lists you see are its records. If you have been given more than one store, click it and pick another (type to find it in a long list); the screen reloads for that store. With a till session open you cannot switch until you close it. Which stores you can pick is set by an administrator (Users → Stores, Roles → Stores).

**All stores (administrators).** If you may see every store's records, the list starts with **All stores**, and that is where you start: the lists show every store's documents, and new documents are made at your own store. Pick a store and every transaction list - purchase orders, goods receipts, transfers (sent and received), returns, bills, stock moves, and the OMS Pick, Pack and Ship worklists - shows only that store's documents; the button then names the store. Pick **All stores** again to see everything. Picking your own store while on All stores narrows the lists without moving you. Setup lists (vendors, items, employees) always show everything, and finding a bill by mobile number for a return still searches every store (§4.7). Everyone else always sees the lists of the store they are working at.

> **If you are a supplier**, your account is deliberately narrow: you sign in to the same app as everyone else, but the only screen you can reach is **Supplier Submissions**, and within it you see only the submissions filed under your own company — never another supplier's. Fill in the product details you want to propose (the product, the language, a title, and whatever descriptions, tags or image URL you have), save it, then use **Submit for Approval**. A reviewer at the company approves or rejects it; a rejection always carries a written reason, which you can read on the submission itself. Approved text does **not** go live automatically — it becomes a draft that the company still reviews and publishes on its own schedule. If the app tells you your account is not linked to a vendor yet, that's a setup step your contact at the company needs to finish.

**Two search boxes, and they do different things:**

- The **box at the very top of the window** (**Ctrl+K**) opens things. Type "purch" and it offers Purchase Order, Purchase Requisitions and the purchase reports; pick one and it takes you there. It also takes a short code (`PO`), a report number (`R1001`) or a full document number (§3A). It does not filter the list you are on.
- The **box just above a table**, on a screen, filters *that table's records*. This is how you find a particular vendor, item or invoice.

At the top right of most list screens there are **New** and **Bulk Import** buttons. Each row has a tick box (§3A.6), an **Edit** icon and, at the right end, a **⋯** button. Click **⋯** for the row's other actions, such as **Copy**, **History** and **Delete**. On Purchase Orders and Users, the one or two actions that suit the row's status (**Submit for Approval**, **Receive goods**, **Stores**) stay as buttons beside it. Any action your role can't use simply won't be shown.

**Choosing a list's columns.** Most lists, including Purchase Orders, Users and the Chart of Accounts, have a **Columns** button above the table. Click it, tick the columns you want to see, and use the arrows to change their order. The list changes as you tick. Your choice is saved for you when you close the chooser (click **Done**, click elsewhere or press **Esc**). It does not change what anyone else sees. **Reset** drops your own choice, so the list shows your role's view, everyone's, or the standard columns. Tick **Compact rows** to fit more rows on a small screen; it is saved with your columns. Administrators and Store Managers also see **Save for**: pick **Everyone** or a role (for example **Cashier**) and click **Save for**. That view, with its columns, their order and **Compact rows**, is what that role, or everyone, sees until they choose their own. A person's own choice comes first, then their role's view, then everyone's.

**A list wider than the window.** When a list has more columns than fit, scroll it sideways with the bar under the list. On a long list that bar is far down the page, so a copy of it stays at the foot of the window while you scroll; drag it, or hold **Shift** and turn the mouse wheel over the list. To fit a list without scrolling, hide the columns you do not need with **Columns**.

**Updating records with Bulk Import.** A row with an existing ID (or, for a master, its code) changes that record. Fill only the cells you want to change: a **blank cell keeps** what is saved. To empty a field, type `<clear>` in its cell. An ID that belongs to a deleted record, or to a record of another kind, is refused on its row: give that row another code.

In the Bulk Import window, **Download Column Guide** gives a sheet with one row per column: what it means, its format, allowed values, an example and what an update does. Hover a field name on a form to see the same short help.

**When some rows of a Bulk Import fail**, the rows that were right are already saved — fix only the others:

1. On the import result, click **Fix and resume the failed rows** (the same job also opens from **My work**, and from **Setup → Import Job** by typing its job ID into the box above the list).
2. **Download failed rows**. Each row comes with its reason in the last column. Correct the values; keep the **original_row** column as it is.
3. Choose the corrected file and click **Check**. It reports what would happen and saves nothing; **Resume** only becomes clickable after a check.
4. Click **Resume**. Just those rows are imported. The job then shows how many are still to fix and how many were fixed since; repeat for any that still fail.

A row number that is not one of the job's open failed rows is refused, so a row cannot be imported twice.

**Checking an import's totals.** Under the counts, the preview and the import result show **Totals**: for each number column, what was accepted out of what the file held (for example *Qty 5 of 10*). If a total is short, the missing amount is in the failed rows. **Rerun: nothing new** means every accepted row updated a record that was already there, so the file had been imported before. The import job keeps these totals: open it (**Setup → Import Job**, or **Fix and resume** from the result) and its **Totals** line shows rows read, accepted (new and updated) and rejected with each number column's sums, and its **Source** line names the file, its size, its SHA-256 fingerprint, who uploaded it, when, and the import rules version it ran under - so a posted batch can always be traced back to the exact file. After **Import file retention** (an administrator's setting, 30 days by default) a job's stored failed rows and error file are removed; the counts, totals and source stay, and the job says when its rows expired.

**Dates in a file are read day first** unless your admin has set another **Date order** (Admin Guide §B.3.0.2a). `03/02/2026`, `03-02-2026` and `3-Feb-2026` all mean 3 February 2026; `2026-02-03` works too. A date that only makes sense month first, such as `02/13/2026`, is refused with its row number. It is never swapped. Lists show dates as *03 Feb 2026*. With **month first**, `03/02/2026` is 2 March, `13/02/2026` is refused and lists show *Feb 03, 2026*; with **year first**, type `2026/02/03` and lists show *2026 Feb 03*. `2026-02-03` and a month written as a word (`3-Feb-2026`) work in every order.

**Every screen shows dates and amounts the same way.** Dates read *03 Feb 2026* (with the time as *14:05* where one is kept) in your date order, and counts and amounts have thousands grouping (*1,23,456.00*) on lists, dialogs, reports and receipts alike. What you type and what files hold keep their usual form.


**Pressing Save again after "Request Timed Out" (Stage 49.4.7a).** A journal voucher, a stock adjustment, a payroll run, a loan disbursement, a payment proposal's **Execute**, and at the till an advance or a gift card issue are sent with a one-time key. If the screen says the request timed out or the server could not be reached, press the same button again without changing anything: if the first one went through you get its result and nothing is entered twice; if it did not, it is entered now. *This is still being processed* means the first one is still running - wait a moment and look before pressing again. Change any field and it is a new entry.

**"This document was modified by someone else since you last loaded it" (item 290.3).** Two people opened the same record and the other one saved first. Your save is refused so it cannot quietly undo their change. Note what you changed, refresh the page (the record now shows their edit), make your change again and save. This works on every screen that edits a record you opened from its list or its page. Saving the same record twice yourself, or two quick clicks, never gives this message.
---

## 3A. Keyboard Shortcuts and Quick Codes

Press **?** on any screen (when you are not typing in a box) to see every key and code, with **Report numbers** (every report's number), **Guide** (this section, in the Knowledge Center) and **Print** (a shortcut card to keep by the keyboard; it shows the card on paper first, then **Print**). On a Mac, use **⌘** wherever this section says **Ctrl**. Hover over a button to see its key.

### 3A.1 The search box: Ctrl+K

**Ctrl+K** (or **/**) puts you in the search box at the top of the window. Type, then press **Enter** to open the first result, or **↑ ↓** to choose another. **Esc** closes it.

| You type | What opens |
|---|---|
| A name, e.g. `purchase` | Matching screens, record lists and reports |
| A code, e.g. `PO` | That screen (§3A.3) |
| A code and `+`, e.g. `PO+` | A new record on that screen |
| A code and a number, e.g. `PO 42` | Document number 42 of that kind; if several stores have a 42, you pick one |
| A report number, e.g. `R1001` | That report (§3A.4) |
| A full document number, e.g. `PO/HO/26-27/00103` | That document, shown in its record list |
| Nothing (just Ctrl+K) | Your **Favourites**, your **My work** counts and your **Recent** screens |

A code, number or document opens only if your role can open it from the menu; one you cannot open says "No document … that you can open".

**Scan to open:** with the cursor outside any box, scan the barcode printed on a document. It opens as if you had typed its number.

### 3A.2 Keys

**Anywhere**

| Key | Does |
|---|---|
| Ctrl+K or / | Search box |
| ? | The list of keys and codes |
| Alt+N | New record on this screen |
| Alt+1 … Alt+9 | Open favourite 1 to 9 (also from the till) |
| Esc | Close a dialog, menu or the search box |

**Lists**

| Key | Does |
|---|---|
| ↑ ↓ | Move between rows (the row you are on is highlighted) |
| Enter | Open the row |
| Space | Tick the row |

**Forms and New pages**

| Key | Does |
|---|---|
| Ctrl+S | Save |
| Ctrl+Enter | Save and submit (Submit, Post or Send for approval, where the screen has one) |
| Ctrl+P | Print the document |
| Enter | Next field. On New transaction pages only; at the last field it moves to Save, and one more Enter saves |
| Ctrl+D | Add a line (presses the screen's **Add line**, with what you typed) |
| Ctrl+Delete | Remove the line the cursor is on (a box or button in that line) |

**Kept for the browser and the till:** F1-F12, Ctrl+N, Ctrl+T, Ctrl+W and Alt+F / E / D do what your browser does with them. **POS / Billing** keeps its own keys (§4). In a picker or a notes box, Enter still picks or starts a new line.

### 3A.3 Codes

The same codes work for every company. A code shows only if your role has the screen.

The sidebar menus show each screen's code in a small grey column left of its name (**GRN** Goods Receipt), so you can learn them as you go.

Your administrator can switch codes off for the company (**Configuration ▸ Navigation ▸ Short codes**); screens are then found by name, and keys, favourites and report numbers still work.

| Area | Code | Opens |
|---|---|---|
| Go to | `HOME` | Home |
| Go to | `INB` | My work and approvals |
| Go to | `RPT` | Reports home |
| Go to | `RSC` | Report Schedules |
| Go to | `HELP` | Knowledge Center |
| Sales | `POS` | POS / Billing |
| Sales | `POSP` | POS Profiles |
| Sales | `OFR` | Offline Sync Review |
| Sales | `OFG` | Offline Queue Gaps |
| Sales | `OFS` | Offline Sales |
| Sales | `SLH` | Sales History |
| Sales | `OMH` | OMS home |
| Sales | `SO` | Sales Order |
| Sales | `PEND` | Pending Orders |
| Sales | `OHLD` | On hold |
| Sales | `UNS` | Unsent answers |
| Sales | `CHN` | Channels |
| Sales | `ONL` | Online selling |
| Sales | `SI` | Sales Invoice |
| Sales | `SR` | Sales Return |
| Sales | `CN` | Credit Note |
| Sales | `DN` | Debit Note |
| Sales | `EI` | E-Invoice (IRN) |
| Sales | `EIS` | E-Invoice Settings |
| Sales | `STL` | Settlements |
| Sales | `STLR` | Settlement reconciliation |
| Sales | `FRT` | Carrier claims |
| Sales | `FINV` | Freight invoices |
| CRM | `CRM` | CRM home |
| CRM | `CUS` | Customers |
| CRM | `SEG` | Segments |
| CRM | `CTPL` | CRM Templates |
| CRM | `CMP` | Campaigns |
| CRM | `JRN` | Journeys |
| CRM | `MSG` | Messages |
| CRM | `CINB` | CRM Inbox |
| CRM | `TKT` | CRM Tickets |
| CRM | `FBK` | Feedback |
| CRM | `REF` | Referrals |
| CRM | `WKL` | Worklist |
| CRM | `PIPE` | Pipeline |
| CRM | `RTS` | Ready to send |
| CRM | `META` | Meta Ads |
| CRM | `CRMS` | CRM Settings |
| CRM | `VCH` | Coupons |
| CRM | `COP` | Coupon on purchase |
| CRM | `SDK` | Service desk |
| CRM | `SVT` | Service Tickets |
| CRM | `LOY` | Loyalty |
| CRM | `TIER` | Loyalty Tiers |
| CRM | `PTS` | Points Movement |
| CRM | `LOF` | Loyalty coupon use |
| CRM | `CPG` | Generate coupons |
| CRM | `LCR` | Loyalty campaign results |
| Buying | `PRQ` | Purchase Requisition |
| Buying | `RFQ` | Request for Quotation |
| Buying | `PO` | Purchase Order |
| Buying | `PCON` | Purchase Contracts |
| Buying | `PST` | Purchase to Store |
| Buying | `SES` | Service Entry |
| Buying | `PHO` | Product Photos |
| Buying | `ASN` | Advance Shipment Notice |
| Buying | `GE` | Gate Entry |
| Buying | `GRN` | Goods Receipt |
| Buying | `PR` | Purchase Return |
| Buying | `VI` | Vendor Invoice |
| Buying | `VEN` | Vendors |
| Stock | `INV` | Inventory home |
| Stock | `SOH` | Stock on Hand |
| Stock | `SL` | Inventory Ledger |
| Stock | `TO` | Stock Movement (Transfer Order) |
| Stock | `ALC` | Transfer Allocation |
| Stock | `SRQ` | Stock Requests |
| Stock | `SRF` | Requests to Fulfil |
| Stock | `PLN` | Planning |
| Stock | `PLP` | Planning Proposals |
| Stock | `PLR` | Planning Runs |
| Stock | `PLD` | Planning Readiness |
| Stock | `PPL` | Planning Policies |
| Stock | `PLE` | Planning Events |
| Stock | `FCO` | Forecast Overrides |
| Stock | `SA` | Stock Adjustment |
| Stock | `MRP` | MRP Change |
| Stock | `MI` | Material Issue |
| Stock | `DC` | Delivery Challan |
| Stock | `MS` | Move Stock |
| Stock | `LOC` | Stock Locations |
| Stock | `LOCS` | Locations by Store |
| Stock | `LOCT` | Locations by Transaction |
| Stock | `CC` | Cycle Count |
| Stock | `ABC` | ABC count plan |
| Stock | `CCL` | Count lines |
| Stock | `STK` | Sticker Printing |
| Stock | `ITM` | Items |
| Warehouse | `WMS` | WMS home |
| Warehouse | `LAB` | Labour plan |
| Warehouse | `LSTD` | Labour standards |
| Warehouse | `WBIL` | Warehouse Billing |
| Warehouse | `APT` | Appointment Calendar |
| Warehouse | `DOCK` | Dock Doors |
| Warehouse | `YARD` | Yard Board |
| Warehouse | `TRL` | Trailers |
| Warehouse | `RFR` | RF Receiving |
| Warehouse | `PUT` | Putaway |
| Warehouse | `XD` | Cross-Dock Plans |
| Warehouse | `BIN` | Bins |
| Warehouse | `BINC` | Bin Conditions |
| Warehouse | `BING` | Bin Generator |
| Warehouse | `LPN` | LPN / Cartons / Pallets |
| Warehouse | `LPNL` | Look up an LPN |
| Warehouse | `REPL` | Bin Replenishment |
| Warehouse | `LOCM` | Location Movement |
| Warehouse | `RFL` | RF Lot & Serial |
| Warehouse | `HOLD` | Holds |
| Warehouse | `PLH` | Place Hold |
| Warehouse | `HREL` | Hold Release Requests |
| Warehouse | `WVS` | Waves |
| Warehouse | `PICK` | Pick |
| Warehouse | `PACK` | Pack |
| Warehouse | `SHIP` | Ship |
| Warehouse | `MKM` | Make manifest |
| Warehouse | `MNF` | Manifests |
| Warehouse | `OTW` | On the way |
| Warehouse | `PKUP` | Store pickup |
| Warehouse | `WAVE` | Wave / Batch Picking |
| Warehouse | `MPK` | Mobile Picking |
| Warehouse | `SORT` | Sortation / Put-Wall |
| Warehouse | `LOAD` | Loading |
| Money | `GL` | Finance home |
| Money | `TB` | Trial Balance |
| Money | `COA` | Chart of Accounts |
| Money | `PER` | Accounting Periods |
| Money | `CTK` | Close Tasks |
| Money | `EXC` | Exceptions |
| Money | `TDS` | TDS |
| Money | `TDSC` | TDS Certificates |
| Money | `TLY` | Tally Opening |
| Money | `JV` | Journal Voucher |
| Money | `VCN` | Vendor Credit Notes |
| Money | `PAY` | Payment Proposal |
| Money | `BR` | Bank Reconciliation |
| Money | `EXP` | Expense Claim |
| Money | `FA` | Fixed Assets |
| Money | `LSE` | Leases |
| Making | `PRO` | Production Order |
| Making | `PSC` | Production Schedule |
| Making | `JW` | Job Work |
| Making | `PLAN` | MRP Suggestions |
| Making | `SPR` | Supply Proposals |
| Making | `QI` | Quality Inspection |
| Making | `CERT` | Certificates |
| Making | `NCR` | Non-conformance |
| Making | `SCAR` | Supplier Actions |
| Making | `MNT` | Maintenance Orders |
| Products | `PIM` | PIM home |
| Products | `PPRD` | PIM Products |
| Products | `PWB` | PIM Workbench |
| Products | `PMW` | PIM My Work |
| Products | `PWR` | PIM Workflow runs |
| Products | `MED` | Media Library |
| Products | `AID` | AI Drafts |
| Products | `AIP` | AI Photos |
| Products | `SUBM` | Supplier Submissions |
| Products | `CTLG` | Catalogs |
| Products | `PTPL` | PIM Templates |
| Products | `FEED` | Feeds |
| Products | `DVAL` | Design Values |
| Products | `STW` | Stewardship |
| Products | `RNG` | Range |
| Products | `MKD` | Markdowns |
| Products | `DRFT` | Listing Drift |
| Products | `CATR` | Category Rules |
| Products | `CHK` | Checklists |
| Products | `PRPT` | PIM Reports |
| People | `HRH` | HRM home |
| People | `HR` | HR |
| People | `ATT` | Attendance |
| People | `LV` | Leave |
| People | `ROS` | Shift Roster |
| People | `PRL` | Payroll |
| People | `PRX` | Payroll Export |
| People | `PTAX` | Tax & Benefits |
| People | `PFE` | PF ECR |
| People | `TDSR` | Form 24Q |
| People | `ARR` | Salary arrears |
| People | `LOAN` | Loans / Advances |
| People | `ONB` | Onboarding / Offboarding |
| People | `APPR` | Appraisals |
| People | `CAL` | Calibration |
| People | `RSP` | Rating spread |
| People | `TRN` | Training |
| People | `GRV` | Grievances |
| People | `EMP` | People analytics |
| People | `CEX` | Certificates expiring |
| People | `AOF` | Accept offer |
| People | `OBL` | Login from onboarding |
| Admin | `CFG` | Configuration |
| Admin | `STOR` | Stores |
| Admin | `CRED` | Credentials |
| Admin | `DGOV` | Data governance |
| Admin | `DQ` | Data quality |
| Admin | `DH` | Data Healer |
| Admin | `MIG` | Migration |
| Admin | `MIGH` | Migration history |
| Admin | `USR` | Users |
| Admin | `ROLE` | Roles |
| Admin | `RULE` | Approval Rules |
| Admin | `NUM` | Number series (Prefix Configs) |
| Admin | `LBL` | Dynamic Labels |
| Admin | `SCHM` | Database Schema Design |
| Admin | `HOOK` | Extension Hooks |
| Admin | `XTOK` | Extension tokens |
| Admin | `API` | API access |
| Admin | `ADON` | Add-ons |
| Admin | `SUBS` | Subscription |
| Admin | `LOG` | Activity Log |
| Admin | `ERR` | System Errors |
| Admin | `IPL` | Integration Payloads |
| Admin | `JOBS` | Async Jobs |
| Admin | `SEC` | Security Events |
| Admin | `ACCR` | Access Review |
| Admin | `TRCE` | Trace & Evidence |
| Admin | `BRCH` | Breach Notifications |
| Admin | `EMRG` | Emergency Controls |
| Admin | `PRIV` | Privacy approvals |
| Admin | `SYS` | System Status |
| Admin | `DPH` | Deployment history |
| Admin | `BKH` | Backup history |
| Admin | `CP` | Control Panel |
| Admin | `CPC` | Clients |
| Admin | `CPR` | Releases |
| Admin | `CPT` | Certificates |
| Admin | `CPS` | Slow queries |
| Admin | `CPQ` | Query plan |
| Admin | `CPM` | Capability maturity |
| Admin | `CPL` | Server load |
| Admin | `CPD` | Storage |
| Admin | `ENT` | Tenant Entitlements |
| Admin | `USG` | Tenant Usage |
| Admin | `DCON` | Data Console |

### 3A.4 Report numbers

Every report has a fixed number: **R**, then the area digit, then three digits. Sales Register is **R1001**. A number never changes and is never reused, and it is the same for every company, so you can tell anyone "run R3004".

| Numbers | Area |
|---|---|
| R1xxx | Sales & POS |
| R2xxx | Procurement & GRN |
| R3xxx | Inventory, Stock Transfer, External Movement, Inventory Loss & Audit |
| R4xxx | WMS |
| R5xxx | Accounting, Finance, GST & Compliance, Expenses, Assets |
| R6xxx | CRM, OMS, E-commerce & Integration, Service |
| R7xxx | PIM, Manufacturing |
| R8xxx | HR |
| R9xxx | MIS, Master Data & Audit, Admin |

The number shows beside the report's name in the **Reports** menu and the report picker, on the line above the results, and in the name of an exported file (`R1001-Sales-Register-2026-10-26.csv`). To look one up, press **?** and click **Report numbers**, or see the Knowledge Center's **Report catalog**, where every report's heading starts with its number.

### 3A.5 Favourites, recent and after a save

- **☆ beside a screen's title** adds it to your favourites (★); click again to remove it. Favourites follow you to any computer you sign in to.
- **‹ before a screen's title** takes you back to where you were, the same as your browser's Back: the screen you came from, a list from its New page, or the PIM Workbench list from an open product. It shows only when there is somewhere to go back to in this tab. CRM's pages keep their own named link back instead (431.2).
- **Favourites in the left menu**, second from the top: point at it to see every screen you have starred, in the order you starred them, and click one to open it. The first nine carry their key: **Alt+1** opens the first, **Alt+2** the second, up to **Alt+9** - from any screen, the till included. They also come first when you press Ctrl+K.
- **Recent** (in the empty Ctrl+K box) is the last 10 screens, reports and documents you opened in this browser.
- **After you save**, a bar at the bottom of the screen offers **Print**, **New**, **Copy** and, once the document can move on (not while it is a draft or waiting for approval), the **next step**:

| After | Next step |
|---|---|
| Purchase Requisition | Request for Quotation |
| Request for Quotation | Purchase Order |
| Purchase Order (approved) | Goods Receipt against that PO |
| ASN | Goods Receipt |
| Goods Receipt | Vendor Invoice |
| Vendor Invoice | Payment Proposal |
| Sales Order | Pick, then Pack, then Ship |

The bar closes by itself after 15 seconds, or with **×**.

### 3A.6 Less typing

- **Copy a record:** the **Copy** icon on a record-list row, **Copy** on a Purchase Order in the PO list, or **Copy** in the after-save bar. You get a New form with the same details; the number, status and dates are not copied. Check it and save.
- **Your last choice comes back:** a drop-down for store, location, warehouse, counter, salesman, cost centre or payment mode starts on what you last picked on that screen, in this browser. It is highlighted so you can see it was filled for you; change it if needed.
- **Boxes suggest the list:** on a record form or a quick-create dialog, a box that names another record (an item or SKU, customer, vendor, store or location, bin, zone, unit, brand, employee, project, reason, cost centre, currency and the like) lists the matches as you type. Pick one with the mouse, or with the arrow keys and **Enter**. The box shows the record's name and saves its code. A **Report** box (Scheduled Report, a report filter preset or column profile) lists the reports by name. An owner, assigned-to or user box lists the users, if you may open **Users**. A GL account box lists the accounts. You can still type something that is not on the list; where the record must exist (a store, a department), saving still checks it.
- **Report filters and other screens suggest too:** a report or dashboard filter that takes an item, store or vendor lists the matches as you type, and so do the item, store, bin, unit, employee, project and owner boxes on the CRM, OMS, PIM, stock, receipt, warehouse, quality, RFQ and finance screens. Scan boxes and the POS screens work as before.
- **Item boxes search like the till (371.2):** every item box (Stock Request, purchase order, returns, RFQ, a report filter and the rest) matches every word you type, in any order, across Design No, Design ID, Combination ID, barcode, name and attribute values. `D00008 red 7` finds design D00008's red size-7 combination.
- **Item rows name their design (380.1):** each row in an item box's list ends with its Design No, as in `imported necklace set · D00008`. When what you typed is a Design No that matched, there is no **+ Create** row under the list.
- **Unsaved work is kept:** if the tab closes (or the computer restarts) while a New form has details in it, the form offers **Restore** or **Discard** next time. Only the form's own boxes are kept, not the rows of a line table.
- **The columns of a record list:** a list shows up to eight of the record's main columns - its code, name and status first, then the required fields - so it opens quickly. Line tables and long notes stay off the list. Open the record to see every field; the search box above the table still searches every field you may see (on a very long item, customer or vendor list, the identifying ones - next point).
- **Very long lists:** a record whose code, ID or barcode is exactly what you typed comes first. Over 10,000 matches the count is an estimate (*1-50 of about 250,000*) and **Next** works until the last page. On an item, customer or vendor list of over 100,000 records the box searches the identifying fields - code, name, barcode, phone, e-mail, GSTIN and the like - so it stays fast. On any other list of over 100,000 records (bills, stock ledger, orders) the box finds a record by its full number, such as *PF-B1234565*; capitals and spaces around it do not matter. Nothing found reads *No bills numbered "…"*. To find a bill by customer, mobile or date, use **Sales History** (POS) or the list's filters.
- **Saved views:** on a record list, type a search in the box above the table, then pick **Save this search as a view…** in the views drop-down beside it. Pick the view later to run the same search; **Delete this view** removes it. Views are yours and follow you to any computer. The drop-down also lists the searches saved for your role or for everyone. Administrators and Store Managers save one under **Save this search for** (pick **Everyone** or a role, then give it a name); they see every role's, with the role after its name, and only they can delete one.
- **Ticked rows on a record list:** tick rows (or the box in the heading for the whole page; **Space** ticks the row you are on). A bar at the bottom right of the window shows how many are ticked (it floats there, so the list never moves), with **Export** (a CSV of the ticked rows), **Submit for approval** (where the list has that action) and **Delete**. Submit and Delete do up to 40 rows a run; anything that cannot be done is named in the message.
- **Approvals:** on **My work → Approvals**, tick rows and click **Approve ticked** or **Reject ticked** (one reason for all, and a reason is required). The ticked rows go as one batch (340.1): each is checked again and decided exactly as if you had clicked its own button, and the message lists any not done - *changed* (edited after you opened the list: open it again), *decide alone*, or *already decided*. A retried click never decides anything twice. Some documents are never decided in a batch and have no tick box: manual journals, period reopens, write-offs, chart-of-accounts changes, credit releases, client removals, password resets and payment runs. Nor is one you raised, changed or sent for approval.


### 3A.7 Save anyway? A value far from the usual (496.6)

Just before a save, the ERP compares a few values with their own history. When one is far off, it asks **Save anyway?** and says why, for example *Line 1 (D00008): qty 500 - this vendor's last 10 POs for it had 20 to 60.* **OK** saves what you typed; **Cancel** takes you back to change it. It never stops a save.

- **Purchase order, goods receipt, transfer, B2B sales invoice:** a line's quantity or rate outside all of its last 10 (this vendor's, customer's or receiving store's when there are at least three, else anyone's, in the last year) and more than three times the usual, or under a third of it.
- **Vendor bill and expense claim:** the same vendor (or employee) and amount as another bill or claim within 7 days.
- **Till:** a bill discount far above what you gave on your bills of the last 30 days (the store's bills while you have fewer than 20). Only while the till is online.
- **Journal voucher:** an account you have not used in any of your journals, once you have made five.

Your administrator can switch it off or change how far is far (admin guide B.3.0).
