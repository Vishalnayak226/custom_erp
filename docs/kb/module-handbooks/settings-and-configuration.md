---
doc_id: KB-SETTINGS-001
title: Settings and configuration
type: procedure
status: draft
owner: documentation-maintainer
approvers: [documentation-maintainer, documentation-maintainer]
audience: admin
applies_to: source documentation; scoped release acceptance required
authority: canonical
confidentiality: internal
last_verified: 2026-11-16
review_by: 2027-02-16
supersedes: none
superseded_by: none
section: Module Handbooks
order: 95
summary: The Settings screens an admin runs the business with - settings, number series, labels, data checks, heals after a release, moving data in from another system, hooks, API keys, the plan and system health.
screens: [configuration, stores, dataquality, datahealer, migration, migration-history, prefix-configs, dynamic-labels, extension-hooks, extension-hook-log, api-access, subscription, system-status]
screen_sections: [configuration=configuration, stores=stores, dataquality=data-quality, datahealer=data-healer, migration=migration, migration-history=migration-history, prefix-configs=prefix-configs-document-numbers, dynamic-labels=dynamic-labels, extension-hooks=extension-hooks, extension-hook-log=extension-hooks, api-access=api-access, subscription=subscription, system-status=system-status]
topic_type: how-to
module: settings
task: Run the business settings
prerequisites: An Admin or Super Admin login
failure_behavior: Reload the screen before retrying; keep the error code and the record you were changing when you escalate.
---

# Settings and configuration

These are the screens under **Settings** that change how the whole business
works. Most need an Admin; Extension Hooks needs a Super Admin. Users, roles
and approval rules have their own handbook:
[Security and approvals](security-approvals.md).

## Configuration

> [!WHAT]
> One screen for every operational setting, one module at a time: return
> windows, match tolerances, cycle-count intervals, session length and more.

> [!WHY]
> A change takes effect at once, everywhere, with no restart and no code
> change. Numbers outside their allowed range are refused, so a typing slip
> cannot stop the system.

> [!USECASE]
> The owner allows returns for 45 days instead of 30. The admin opens **Sales
> & Returns**, sets the sales return window to 45 and saves. The next return
> at any store uses 45 days.

> [!HOW]

1. Open **Settings → Configuration**.
2. Pick the module on the left.
3. Change the values you need.
4. Click **Save Changes**.

A setting you never changed shows its default. **Credentials** and **Data
governance** in the same menu open their own parts of this screen.

## Stores

> [!WHAT]
> Every store, warehouse and HO in one list, each on its own page. These are
> the same Location records as Setup → Location; there is no second list.

> [!WHY]
> A purchase order is refused when its billing store has no State and its
> legal entity has no GSTIN or State (`PURCHA-4965`). The list flags those
> stores **No State**, so they are fixed before anyone raises a PO there.

> [!USECASE]
> A buyer's PO at a new store is refused. The admin opens **Settings →
> Stores**, picks the **No State** view, opens the store, chooses Karnataka
> under **Address & GST** and clicks **Save store**. The PO now saves.

> [!HOW]

1. Open **Settings → Stores**.
2. Click a store's code to open its page, or **New Store** to add one.
3. Fill in the sections. **Legal entity** is required.
4. Click **Save store**.

A red **No State** marks a store a purchase order would refuse. *From legal
entity* means the store takes its State from its legal entity. Opened from a
purchase order (**Edit store** or **Open store**), saving goes back to it.

## Data quality

> [!WHAT]
> A queue of master-data problems: customers sharing a phone or email,
> vendors sharing a GSTIN or a name, items with the same name, and records
> with missing or wrong tax details.

> [!WHY]
> Duplicates split a customer's history and loyalty, and wrong tax details
> end up on invoices and GST returns. The queue finds them before they cost
> money.

> [!USECASE]
> Two cashiers created the same customer with the phone 98200 12345. The
> scan lists both records. The admin merges them in CRM; the next scan marks
> the problem Fixed.

> [!HOW]

1. Open **Settings → Data quality**.
2. Click **Scan now**.
3. Open each record and correct it.
4. Click **Scan now** again: corrected problems become **Fixed**.
5. To accept a problem as it is, click **Ignore** and give a reason.

A scan never adds a problem twice. A Fixed problem that comes back is opened
again; an Ignored one stays ignored until you click **Reopen**.

## Data Healer

> [!WHAT]
> A heal is a one-time fix that brings records made before a release up to
> what the new release expects. **Data Healer** lists every heal and whether
> it is waiting or done.

> [!WHY]
> A release never changes your data by itself. A heal shows you every change
> before it runs, and it runs only once.

> [!USECASE]
> After a release, items need a short alias for labels. A strip above every
> screen says a heal is waiting. The admin opens it, types over two of the
> suggested aliases, and clicks **Run heal**. The strip goes away.

> [!HOW]

1. Click **Fix now** on the strip, or open **Settings → Data Healer**.
2. Open the waiting heal.
3. Check the value each record will get; type over any you want different.
4. Click **Run heal**.

While a heal waits, the records it covers cannot be saved from their screen.
Users who cannot run it see **Ask your admin**. Done is final. Full detail:
[Data Healer](../admin-operations/data-healer.md).

## Migration

> [!WHAT]
> **Migration** reads the export of the system you used before, works out
> what each file holds, and loads your masters: locations, units, HSN codes,
> categories, brands, vendors, customers, employees and items.

> [!WHY]
> Moving over by hand means retyping every master. Migration reads the files
> as they are, shows you what it found, and changes nothing until you click
> **Load**.

> [!USECASE]
> A shop moves from its old billing software. The owner exports its masters
> to Excel and uploads the files. Migration finds the vendors and items,
> asks for the State of two vendors with no GSTIN, and loads the rest.

> [!HOW]

1. Open **Settings → Migration** and click **New migration**.
2. Choose the exported files (.xlsx, .csv, .txt, .xml or a .zip of them) and
   click **Read files**.
3. Check what each part will be loaded as. Fix a column, or give a value for
   every row, where it asks.
4. Click **Check again**, then **Load**.

Past bills and invoices move with **Migration history** (below). Loading the
same files again changes nothing. A run left half-way goes on from where it
stopped when you open it and click **Continue**.

## Migration history

> [!WHAT]
> **Migration history** posts the old system's past documents, from a start
> date to the cut-over, each on its own date with its own number, then checks
> the books against the old system's closing figures and locks those months.

> [!WHY]
> Your ledgers, stock and customer balances carry their history, and you can
> find any old bill by its number. Nothing else happens as history posts: no
> messages, e-invoices, loyalty points or marketplace updates.

> [!USECASE]
> A shop moves from Tally at the end of March. It loads the balances as on the
> day before April of last year, then last year's Tally day book. Every ledger
> agrees with Tally's closing trial balance; Finish locks the year.

> [!HOW]

1. Open **Settings → Migration history** and click **New history**.
2. Give the start date and the cut-over date, choose the day book (Tally XML,
   or a sheet of voucher lines) and click **Read**.
3. Under **Not found**, choose an account for each ledger, and a SKU or
   location where asked. Click **Check again**, then **Post**.
4. Under **Closing figures**, choose the old books' closing trial balance and
   stock summary and click **Tie out**.
5. When nothing differs, click **Finish**. The Go-Live Cutover line *Past
   documents tie out at cut-over* then passes.

Use history or an opening at cut-over, not both. Full detail: User Guide
§17.1.

## Prefix Configs: document numbers

> [!WHAT]
> The number series behind every document: purchase orders, bills, transfers,
> items and the rest.

> [!WHY]
> Each store and each financial year gets the numbers your accounts and
> auditors expect, without anyone typing them.

> [!USECASE]
> The Pune store (Short Code PUN) wants its own run of bill numbers. The
> admin edits the sales bill series, sets **Store in the number** to Yes and
> **Restart numbering** to every financial year, checks the preview and
> saves. Pune's next bill carries PUN and starts again at 1 each April.

![A new number series: prefix, length, when it restarts, and how the next number looks](../img/prefix-config-new.webp)

> [!HOW]

1. Open **Settings → Customize → Prefix Configs**.
2. Pick a group beside **New Series** to narrow the list.
3. Click **Edit** on the series.
4. Set the prefix, separator, number length, suffix, **Restart numbering**,
   the year and **Store in the number**; the preview shows the next number.
5. Click **Save**.

Full detail: Admin Guide §B.3.2.

## Dynamic Labels

> [!WHAT]
> Your own words for the system's labels, for example "Design Number" where
> the app says "SKU".

> [!WHY]
> Staff see the words of their own trade, so screens need less training.

> [!USECASE]
> A jewellery business calls a brand a "Collection". The admin adds a rule
> from `Brand` to `Collection`; every screen shows Collection from then on.

> [!HOW]

1. Open **Settings → Customize → Dynamic Labels**.
2. Click **Add Translation Rule**.
3. Enter the label exactly as it shows now, then your word.
4. To undo, click **Remove** on the rule.

The change shows the next time a screen opens.

## Extension Hooks

> [!WHAT]
> Lets a developer you hire be told when something happens in the ERP, such
> as a document being saved, without access to the database.

> [!WHY]
> Your own systems stay in step with the ERP while it stays closed to them.
> The call log shows every call, so a missing update is easy to trace.

> [!USECASE]
> A developer's app needs every new vendor. The Super Admin registers a hook
> on Vendor with the developer's `https://` address. Next day the developer
> says one vendor never arrived; **View Log** shows that call and the error
> their server sent back.

> [!HOW]

1. Open **Settings → Customize → Extension Hooks**.
2. Choose the hook point and record type, enter the `https://` address and a
   timeout, and click **Register Hook**.
3. Click **View Log** to see a hook's last 100 calls.
4. To stop a hook, click **Delete**.
5. To give a developer a short-lived token, open **Settings → Customize →
   Extension tokens**, pick the record type and minutes (at most 1440), click
   **Issue Token** and copy it: it is shown once.

## API access

> [!WHAT]
> The keys an outside system uses to call the ERP's API: an API key or an
> OAuth client, each limited to the scopes it needs.

> [!WHY]
> Each system gets its own key with only the access it needs. You can see its
> calls, change its secret, or cut it off without affecting anyone else.

> [!USECASE]
> A courier partner needs to read orders. The admin issues a key with only
> the order scope and sends the secret once. Months later the partner
> changes staff, and the admin clicks **Rotate** to issue a new secret.

> [!HOW]

1. Open **Settings → Customize → API access**.
2. Click **+ New API access**, name it and tick only the scopes it needs.
3. Click **Issue** and copy the secret: it is shown once.
4. Use **Rotate** for a new secret, **Revoke** to stop it, and **Recent
   calls** to see its traffic.

Full detail: [API authentication](../reference/public-api-authentication.md).

## Subscription

> [!WHAT]
> Your plan, when the paid period ends, this month's use against what the plan
> includes, and the GST invoice for each payment.

> [!WHY]
> You can see whether the account is paid up and how much of the plan you use
> before anything stops working.

> [!USECASE]
> The accountant needs last month's invoice for input tax. The admin opens
> **Subscription** and reads the GST invoice for that payment under
> **Invoices**: taxable amount, CGST and SGST or IGST, and the total.

> [!HOW]

1. Open **Settings → Customize → Subscription**.
2. Read the status, plan and period end at the top.
3. Check this month's use against the plan.
4. Find each payment's GST invoice under **Invoices**.

Only an Admin sees this screen, and nothing on it changes the plan; plans are
chosen and paid with the platform owner. Full detail:
[Your Subscription](../admin-operations/subscription.md).

## System Status

> [!WHAT]
> What is running where: the latest deployment in each environment, the
> deployment history, and the backup and restore-drill history.

> [!WHY]
> Answers "what version is live?" without logging in to the server, and shows
> when nobody has tested a restore for too long.

> [!USECASE]
> Before a store opening the admin checks that the last restore drill is
> recent. It shows a warning badge, so they ask the operator to run one
> before the weekend.

> [!HOW]

1. Open **Settings → Monitoring → System Status**.
2. Read **Latest Deployment by Environment**.
3. Open **Settings → Monitoring → Backup history** and check for a warning
   badge. **Deployment history** lists every deployment.

The screen is read-only. Rows appear only when the deploy and backup scripts
record them, so an empty table means the scripts have not run against this
database.
