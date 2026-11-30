---
doc_id: DOC-F63F05CE95
title: Admin SOP — Step-by-Step Procedures
type: template
status: draft
owner: documentation-maintainer
approvers: [documentation-maintainer, documentation-maintainer]
audience: [maintainers, documentation-maintainer]
applies_to: source documentation; scoped release acceptance required
authority: proposed-policy
confidentiality: internal
last_verified: 2026-09-09
review_by: 2026-10-09
supersedes: none
superseded_by: none
verification_scope: metadata and lifecycle classification; domain acceptance pending
---

> Reusable draft template. Fill in the customer, release, roles and evidence, then obtain the accountable owner’s approval before operational use. Existing check marks or examples are not acceptance of a new deployment.

| Adoption record (47.15.5) | Filled in by the customer |
|---|---|
| Customer | |
| Release in use | |
| Roles this SOP covers | |
| Steps changed for this customer | |
| Evidence the steps were walked | |
| Accountable owner (name, role) | |
| Approved on | |

# Admin SOP — Step-by-Step Procedures

This is the deep companion to **[admin-guide.md](admin-guide.md)**. The Guide covers getting the system running (Part A), the operator/platform level (Part C), and developer/CTO level (Part D) as a reference manual. This SOP picks up where its Part B leaves off and gives literal, click-by-click procedures for **every admin-only screen** (the **Settings** sidebar module) and **every maker-checker / approval-gated workflow** in the system — the two categories the task that produced this doc specifically asked to cover in depth.

This document assumes you're already logged in as an **Super Admin** role (ADMIN_GUIDE §A.3) and know the basics from **[user-sop.md](user-sop.md) §1** (record-list screen conventions, error handling). It does not repeat those.

---

## Part A — Settings Screens

These live under the **Settings** flyout in the sidebar. Every action on every one of them is enforced **server-side** as Super Admin-only — that is the real gate, and it holds regardless of what the menu shows. The menu is *also* trimmed per role: a role with no read access to a screen does not see it, and a whole module flyout disappears once every entry inside it is hidden. Since Stage 30.5.7 the same applies within a screen — a role that can read a record type but not create one sees no **New** or **Bulk Import** button, and no row **Edit**/**Delete** icons, rather than discovering the refusal at Save.

### A.1 Users — creating and managing accounts

Sidebar: **Settings** → **Users**.

1. Fill in **Username**, **Password** (8+ characters), **Email**, pick a **Role** from the dropdown (populated from every role the system knows about), and optionally a **Location Code** (defaults to whatever you type — leave blank if not location-scoped).
2. Click **Create User**. It appears in the list below, status **Active**, immediately usable to log in.
3. **Deactivating a user**: click **Deactivate** on their row, confirm. Their login is then rejected exactly like a wrong password — they are not deleted, just locked out. You cannot deactivate the account you're currently logged in as.
4. **Reactivating**: click **Reactivate** on an Inactive user's row, confirm.
5. **Changing a user's location**: click **Set Location** on their row, type the new location code when prompted. This matters because location-scoped authorization on several screens (POS, Stock Transfer, Expenses) checks the acting user's own location — a user stuck on the wrong location code will see permission errors that look unrelated to location until you check this.
6. **MFA reset**: if an Super Admin (or another MFA-required role) loses their authenticator device, there's no button for this on the Users screen — see ADMIN_GUIDE §B.2: run `cmd/reset_mfa` (`go run ./cmd/reset_mfa`) or ask a developer.
7. **Lockouts**: if a user is locked out after repeated failed logins, wait for the automatic lockout window to expire, or clear it directly at the database level (there's no in-app "unlock" button as of this writing).

### A.2 Roles — what each role can use

Sidebar: **Settings** → **Roles**. This controls what each non-admin role can Read/Create/Update/Delete, module by module and record type by record type. **Super Admin and HR/Admin always have full access everywhere** and show as *Full access (built in)*.


![A role's access page: every module with Full access / Read / Create / Update / Delete](img/roles.png)

1. The screen opens on the **list of roles**: what each can reach and which users hold it. **+ New Role** creates one (name, optional description, **Create Role**) and opens its access page.
2. Click a role (or **Set access**) to open its **access page**. Every module is listed.
3. Tick **Read / Create / Update / Delete** (or **Full access**) on a **module** row to give that right on all of its record types. Click the module name to expand it and tick single record types instead. A half-filled box means some of the module's record types have that right.
4. Ticking Create, Update or Delete also ticks Read; clearing Read clears the other three.
5. Click **Save access**. All the ticks on the page are saved together. Until then the bar at the bottom says how many record types changed, **Discard changes** undoes them, and leaving the page asks first.
6. **A role with no access to a record type cannot use it at all — it fails closed, not open.** If a role should be able to see/use something and can't, open the role, tick that record type (or its module), and save — not a code change.

### A.3 Prefix Configs — document numbering formats

Sidebar: **Settings** → **Prefix Configs**. Controls the auto-generated number format (invoice numbers, PO numbers, etc.) for every record type that uses a Code sequence.

1. The list is grouped (Procurement, Sales, POS, Inventory, Manufacturing, Finance, HR, Products & barcodes, …), each series by its plain name — e.g. **Design**, **Combination ID / item**. Pick a group in the drop-down beside **New Series** to see only that group.
2. Click **Edit** on a row. One form holds every setting — **Prefix**, **Separator**, **Number length**, **Suffix**, **Restart numbering**, **Year in the number**, store-wise prefixes — with a live preview of the next number. Click **Save**.
3. **Restart numbering** controls when the running number restarts at 1: every financial year, every month, or never (one continuous series). Full detail: Admin Guide §B.3.2.

### A.4 Dynamic Labels — renaming vocabulary

Sidebar: **Settings** → **Dynamic Labels**. Lets you overlay your industry's own terminology on top of the system's built-in labels (e.g. show "Design Number" everywhere the system would otherwise say "SKU"), without any code change.

1. Click **Add Translation Rule**.
2. Enter the **original word/label** exactly as it currently appears on screen (case-insensitive match, e.g. `Brand`), then the **replacement overlay label** (e.g. `Material Grade`).
3. It takes effect immediately across the app — every label, table header, and button matching the original text switches to your replacement the next time a screen renders.
4. To remove a mapping, click **Remove** on its row and confirm; the original built-in label comes back.

### A.5 Database Schema Design — registering new record types and fields

Sidebar: **Settings** → **Database Schema Design** (internally still called "DocType Builder" in the code/docs history — same thing). This is how you add a brand-new master or transaction record type, or a custom field on an existing one, **without any code change**.

1. **Registering a new record type**: click **Register New Record Type** (top right). You'll be prompted for:
   - **Record Type Name** — the technical identifier (e.g. `WarrantyClaim`).
   - **Module Group** — which sidebar/module grouping it belongs to (e.g. `Procurement`).
   - **Document Type** — type exactly `Master` (a reference list, gets an automatic Setup entry) or `Transaction` (a business document, needs its own screen wired up separately to be reachable — see the note in Part D of this doc about what "Transaction" without a screen looks like today).
2. **Configuring fields on a record type**: on the left, hover a **Module** to reveal its record types in a flyout (works exactly like the sidebar's own module flyouts), then click one to load its field list on the right.
3. Click **Add Field**. You'll be prompted in sequence for:
   - **Field name** (technical identifier, e.g. `material_weight`)
   - **Label** (display text, e.g. `Material Weight`)
   - **Fieldtype** — type exactly one of `Data` (short text), `Number`, `Select` (dropdown), `Check` (boolean), `Date`, `Link` (foreign key to another record type), `JSONTable` (a repeating line table — see below) or `JSONMap` (a key/value list)
   - Whether it's **mandatory** (confirm/cancel)
   - **Options** — for `Select`, a comma-separated choice list; for `Link`, the target record type's name; for `JSONTable`, the column spec (below); otherwise leave blank

   A `JSONTable` field renders as an add-line table on the create form instead of a text box. Its **Options** is a JSON array describing the columns, e.g.

   ```json
   [{"key":"sku","label":"Component SKU","type":"link","link":"Item","required":true},
    {"key":"qty","label":"Qty per Unit","type":"number","required":true}]
   ```

   `type` is `text`, `number` or `link` (with `link` naming the target record type, which makes that cell a live typeahead). A `required` column is enforced on every line at save time, with the error naming the offending line number. `JSONMap` needs no spec — it always renders a two-column Key/Value table.
4. Confirming the last prompt saves the field immediately — it appears in the table and is live on that record type's create form right away.
5. **Deleting a field**: click **Delete** on its row in the field table, confirm. This removes the field definition (existing saved data in that field on old records is not retroactively stripped, it just stops showing).
6. This is different from adding an actual *record* of an existing type (a new Vendor, a new Brand) — that's a normal business-user task done from that record type's own screen (user-sop.md §1).

### A.6 Activity Log — audit trail and error console

Sidebar: **Settings** → **Activity Log** (internally still called "Log Hub"). Three tabs.

1. **Audit Logs** (default tab): every logged user action — who, what action, details, and timestamp. Read-only, no filters beyond what's on screen.
2. **System Errors**: the open faults the server has caught, one row per fault. Each row shows its severity, module, message, **Count** (how many times it happened) and **Last seen**. Click a row to see the full **stack trace**. Use this when a user reports a "Something Went Wrong" screen, especially if they gave you a correlation ID.
   - **Copy for fix** puts a ready-made fix request on the clipboard: module, severity, message, how often it happened, a reference and the trace. Paste it to whoever fixes the code.
   - **Resolve** (Super Admin only) closes the fault once its fix has shipped. It disappears from the list and comes back by itself if it happens again.
   - Refusals a user can correct are not faults and are not listed. Examples are an expired session, a wrong password and a missing permission. Look for those under **Security Events** or in the audit trail.
   - Each night the server also files every fault from the last day into the patch proposal queue, so a fault reaches the fix queue even if nobody copies it.
3. **Integration Payloads**: every outbound webhook/integration event, its status (Dispatched/Success/Failed/etc.), attempt count, and payload preview. A **Failed** row shows a **Retry** button — click it, confirm, and the event is re-queued for delivery.
4. There is no button to test panic recovery on this screen. On a development or test server a developer calls `/api/v1/debug/panic` directly; production does not have that route.

### A.7 Industry — choosing the active industry profile

Sidebar: **Settings** → **Configuration** → **Industry** (first in the list on the left). Admin only; other roles never see it. It changes tenant-wide configuration.

1. The panel shows the **current** industry, who set it and when, and how many times it has been changed.
2. Click the industry you want (Jewelry, Food & Beverage, Automobile, Clothing, Pharmaceuticals & Biotechnology, Metal & Steel Fabrication, Construction & Contracting, Medical Devices, Semiconductors, Agriculture & Perishable Goods). Each shows what it covers. The panel then says what the change does: the industry's fields are added to Item and the setup lists, its labels replace the current ones, its common HSN codes are added, and nothing is deleted.
3. If an industry is already set, type the **Reason for the change** — required, and kept in the audit log.
4. Press **Set industry to …** / **Change industry to …** and confirm. The app re-fetches labels and record types; everyone sees the new fields after they refresh.

Full detail: Admin Guide §B.3.2.1.

---

### A.7 Approval Rules — which role signs off what, and above what amount

Sidebar: **Settings** → **Approval Rules**. The routing table behind every approval-gated document. Full detail on using it is in §B.9; this is the screen itself.

1. The table lists every configured rule: **Record Type**, **Min Amount**, **Max Amount**, **Required Role**.
2. To add or change one, fill in the form and click **Save Rule**. Re-saving the same record type and amount band replaces that rule rather than adding a second.
3. **Leave no gap between bands.** A document whose amount falls in no band cannot be submitted for approval — it is refused with "has no approval rule configured". If one band ends at 49,999 the next must start at 50,000.
4. Overlapping bands are rejected at save time with a message naming the conflict.
5. Every change is written to the Activity Log's Audit Logs tab as `SAVE_APPROVAL_RULE`.

### A.8 Configuration — every operational setting, per module

Sidebar: **Settings** → **Configuration**. **Nothing operational in this system is hardcoded.** 36 settings across 12 modules live here, and every one is read at the point it is used, on every use — so a change takes effect immediately, everywhere, with no restart.


![The Configuration screen, one module at a time](img/configuration.png)

1. Pick a module from the rail on the left (Sales & Returns, Procurement, Point of Sale, Manufacturing, HR & Payroll, CRM, Warehouse, PIM, Security, Platform, Finance, Integrations).
2. Change the values you need and click **Save Changes**.
3. **Numeric settings carry enforced Min/Max guardrails.** A value outside the allowed range is refused at save time with a message naming the bound — deliberately, so a mistyped platform limit cannot take the server down.
4. A setting you have never touched shows its **default**, which is byte-for-byte the constant it replaced. An untouched tenant behaves exactly as it always did.

What lives here, in brief:

| Module | Examples |
|---|---|
| **Sales & Returns** | Sales return window (days) |
| **Procurement** | Vendor-invoice 3-way match tolerance; **PO and GRN edit windows** (0 = no time limit, the default) |
| **Point of Sale** | Cash-drawer variance tolerance; loyalty value per point |
| **Manufacturing** | BOM nesting depth; production cost variance; MRP default lead time |
| **HR & Payroll** | ESI wage ceiling — a statutory figure that should never have needed a redeploy |
| **CRM** | Churn and lapsed-customer thresholds |
| **Warehouse** | The three cycle-count tier intervals; productivity threshold |
| **PIM** | Bulk-edit cap; thumbnail size |
| **Security** | Session token TTL; password-reset TTL; lockout threshold and duration; TOTP drift tolerance |
| **Platform** | Default and maximum list page size; per-tenant concurrency; CSV import batch size; max synchronous report rows; blanket field length cap |

> **One precedence rule worth knowing.** For settings that also have an environment variable (`JWT_EXPIRY_HOURS` is the only one today), the order is **explicit admin edit → environment variable → registered default**. So a deployment that sets the env var still shows the control, and an admin edit still wins over it — the control is never a lie.

#### A.8.1 Integrations

The same screen has an **Integrations** section for the multi-row credential records that aren't simple key/value settings:

- **Pine Labs terminals**, keyed by `terminal_id` — base URL and credentials per terminal.
- **Unicommerce / middleware stores**, keyed by `store_code` — base URL and credentials per store.

Secrets are masked in the list. Saving upserts, and the running workers pick a changed URL up on their next call — no restart. These deliberately exist **only** here; they are not duplicated into the settings list above, because two sources of truth for one URL is exactly the drift this screen exists to remove.

### A.9 Extension Hooks — letting an outside developer subscribe to events

Sidebar: **Settings** → **Extension Hooks**. For a client's own hired developer to react to events in this system without being given database access. See `extension-sdk/README.md` for the developer-facing side.

1. **To register a hook**: fill in the **Hook Point** (which event), the **Doctype** it applies to, the **Target URL** (must be `https://`), and a **Timeout (ms)**. Click **Register Hook**.
2. The table lists every registered hook with whether it's **Enabled**, its timeout, and who created it when.
3. **View Log** opens that hook's **Hook Call Log** — the most recent 100 calls, with what was sent and what came back. This is the first place to look when a developer says "the webhook isn't firing". Each call names who the save acts for (`actor`: the signed-in user, or `system:<worker>` for background work). A save that names no one calls no before-save hook and is refused.
4. **Delete** removes a hook after confirmation.
5. **Settings → Extension tokens** (its own page since 288.2): **Issue Token** mints a scoped token for an external caller: pick the **Scope Doctype** and a **TTL** in minutes (maximum 1440, i.e. one day). **The token is shown once.** Copy it then; it cannot be retrieved afterwards.

> Keep TTLs short and scopes narrow. A scoped token is not a user account — it has no user row behind it, so the live user-state re-check that protects normal sessions does not apply to it. Revoking one means deleting its hook.

### A.10 System Status — deployment and backup health

Sidebar: **Settings** → **Monitoring** → **System Status**, **Deployment history** and **Backup history** (three pages since 288.2). Read-only.

1. **System Status** — the summary cards, then **Latest Deployment by Environment**: one row per environment with build status, git commit, app version, who promoted it and when. Use it to answer "what is actually running on staging right now?" without SSH.
2. **Deployment history** — the same, over time.
3. **Backup history** — backup and restore runs, including the **last restore drill** date, badged as a warning once it goes stale. A backup nobody has ever restored is not a backup; this row is there to make that visible.

Rows appear here because a promote/deploy script recorded them. An empty table means the scripts haven't run against this database, not that nothing is deployed.

### A.11 Tenant Entitlements — which products a tenant has

Sidebar: **Settings** → **Tenant Entitlements**. Controls which modules a tenant can see and use.

1. Pick a **Tenant**. The table shows each module and whether it is enabled for them.
2. Toggle modules and save. The effect is immediate: the tenant's sidebar hides what they're not entitled to, and — the part that matters — the **server refuses requests for a doctype whose module is not granted**, with a `SAAS-0191`. The menu trimming is convenience; this is the enforcement.
3. **Provision Tenant** creates a new tenant schema: enter the **Tenant ID** and **Schema Name**. The new schema is cloned from `tenant_default`, so it inherits every doctype, field, seeded rule and permission grant.

> A module gate applies to *every* doctype mapped to that module. If a tenant reports that one screen 403s while its neighbours work, check this screen before looking at role permissions.

### A.12 Tenant Usage — live load per tenant

Sidebar: **Settings** → **Tenant Usage**. Read-only.

Shows, per tenant: **Active Users**, **In-Flight Requests**, and the **Configured Limits** they're being measured against. The per-tenant concurrency limit itself is a setting (§A.8, Platform). Use this when one tenant reports slowness — if their in-flight count is pinned at the limit, they are being throttled, not failing.

---

## Part B — The Maker-Checker Engine and Every Approval-Gated Workflow

### B.1 How it works, generically

Every approval-gated document follows the same shape: a maker creates it as **Draft**, submits it (an explicit "Submit for Approval" action, or automatically as part of another action like POS checkout), it becomes **Pending Approval**, and it shows up for a checker on the **Approvals** screen (user-sop.md §6) — filtered to whichever role is required for that specific document's amount. The checker clicks **Approve** or **Reject** (optionally with a note on rejection). Once decided, it's permanent and logged (`approval_log`) — there's no silent re-open.

Which role is required, and above what amount, is controlled by rows in an internal `approval_rules` table (per-tenant, per-doctype, banded by a min/max amount). Edit these on **Settings → Approval Rules** — see §B.9. (An earlier version of this SOP said there was no screen for this and gave a curl recipe instead. There is a screen; use it.)

### B.2 Purchase Order approval

- Maker flow: user-sop.md §15 (create Draft, Submit for Approval).
- **Default routing**: 0 – 49,999 → **Store Manager**; 50,000 and above → **Super Admin**. (These are the seeded defaults — see §B.9 to change them.)
- Checker flow: Approvals screen, Approve/Reject as in §B.1.

### B.3 Purchase Requisition approval

A `PurchaseRequisition` record type exists with the same default amount routing as Purchase Orders (0–49,999 → Store Manager, 50,000+ → Super Admin), and it's already wired into the approval engine at the data layer.

Maker flow: **Procurement → Purchase Requisitions** (user-sop.md §15A). Create it, submit it, and it routes exactly like a PO. Checker flow: Approvals screen, as §B.1. (An earlier version of this SOP said there was no screen for this at all. There is one, in the Procurement flyout.)

### B.4 Expense Claim approval

- Maker flow: user-sop.md §25 (create Draft, Submit for Approval).
- **Default routing**: 0 – 4,999 → **Store Manager**; 5,000 and above → **Super Admin**.
- After the manager approval decision, the claim still needs the separate **Finance Verify** and **Mark Paid** steps (user-sop.md §25) — those are not part of the maker-checker engine, they're plain status-transition buttons any authorized user can click without a second sign-off.

### B.5 POS discount-approval gate

- This is the mechanism user-sop.md §3.2 describes from the cashier's side: a sale whose discount is high enough routes to Pending Approval instead of completing immediately.
- **Default routing**: any `POSCart` with a discount at or above the configured threshold → **Store Manager**. Note this routes on the *discount percentage/amount*, not the cart's rupee total, unlike every other amount-routed doctype.
- Checker flow: the sale shows up on the Approvals screen like anything else. Approving it finalizes the sale (posts stock and GL entries) exactly as if the cashier's original checkout had gone straight through; rejecting it cancels the sale — it never posts.

### B.6 Cycle-count variance approval

- A `CycleCountLine` record with any non-zero quantity variance routes to **Store Manager** for approval — this is the "cycle-count variance approval" gate.
- Starting a count and entering counted quantities is done on **Stock → Cycle Count** (user-sop.md §20G); reconciliation runs from the same screen. Variance lines then appear on Approvals and are decided normally. (An earlier version of this SOP said initiation was API-only. It is not.)

### B.7 PIM Content approval (ProductContent)

- Maker flow: user-sop.md §27.2 (Workbench tab → item detail panel → Content → Submit for Approval).
- **Default routing**: any amount → **Super Admin** (ProductContent has no meaningful rupee amount to band on, so it's a single flat rule).
- Checker flow: same Approvals screen, or jump straight to the underlying `ProductContent` record list from PIM home's "Pending approval" card.

### B.8 Vendor Invoice override-payment approval

- Normally a `VendorInvoice` is paid directly once **Matched** (user-sop.md §7) — no approval needed for that path.
- The backend also supports an **override**: paying an invoice that is *not* Matched (e.g. stuck in `MismatchHold`) by supplying an `override_reason`, which claims it as Pending Approval instead of paying immediately, routed by the same engine (default: any amount → **Super Admin**).
- **How to trigger it**: on **Financial Accounting → Vendor Invoice**, a `MismatchHold` invoice shows an **Override & Pay** button alongside **Match**. It prompts for a written reason, refuses to proceed without one, and submits the payment for approval rather than paying immediately — the response says *"Override submitted - routed for approval"*. The reason is stored on the invoice (`payment_override_reason`) and in the approval log. (An earlier version of this SOP said no UI path existed. It does.)

### B.9 Changing approval-rule thresholds/roles

Use **Settings → Approval Rules**. The screen lists every configured rule (record type, amount band, required role) and lets you add or edit one in place: pick the **Record Type**, set **Min Amount** / **Max Amount**, choose the **Required Role**, and click **Save Rule**. Saving the same record type and band again replaces that rule rather than adding a duplicate.

Below the table, **Who approves what** reads the rules back per record type — each band and its role, with any gap below the first band, between bands, above the last, or overlap marked. Pick a record type and type an amount to see which role it goes to; a document submitted for approval at an amount no band covers is refused (*"has no approval rule configured"*), so close the gap before relying on it.

Two things to get right:

- **Leave no gap between bands.** A document whose amount falls in no band cannot be submitted for approval - it is refused (automatic checks such as the till's discount gate treat it as needing no approval). If Store Manager covers 0–49,999, the next band must start at 50,000, not 50,001.
- **Who may approve their own document is a setting** (as shipped: anyone holding the approving role) — see §B.10.

The underlying API (`GET`/`POST /api/v1/approval/rules`, Super Admin-only for writes) is still there if you need to script a bulk change:

```powershell
# 1. Log in and capture the bearer token (replace credentials)
$login = Invoke-RestMethod -Method Post -Uri "http://localhost:8080/api/v1/login" `
  -Headers @{ "Content-Type" = "application/json"; "X-Tenant-ID" = "default" } `
  -Body '{"username":"<admin-username>","password":"<admin-password>"}'
$token = $login.token

# 2. View current rules for a doctype
Invoke-RestMethod -Uri "http://localhost:8080/api/v1/approval/rules" `
  -Headers @{ "Authorization" = "Bearer $token"; "X-Tenant-ID" = "default" }

# 3. Create or update a rule (id omitted = new row; pass the existing id to edit one)
Invoke-RestMethod -Method Post -Uri "http://localhost:8080/api/v1/approval/rules" `
  -Headers @{ "Content-Type" = "application/json"; "Authorization" = "Bearer $token"; "X-Tenant-ID" = "default" } `
  -Body '{"doctype":"PurchaseOrder","min_amount":0,"max_amount":49999,"required_role":"Store Manager"}'
```

`max_amount` can be omitted/`null` for an open-ended top band. The save endpoint runs an overlap check against existing bands for that doctype and rejects a conflicting range with an error message explaining the conflict. Every change here is written to the Activity Log's Audit Logs tab (`SAVE_APPROVAL_RULE`) automatically, same as everything else in this system.

### B.10 Approving your own documents — one setting decides

**Settings → Configuration → Security → Who can approve their own documents** (Stage 92):

| Choice | What it means |
|---|---|
| **Anyone who can approve it (owner-run, sandbox)** (as shipped for a client created before 49.10.6b, and where every sandbox client starts) | The person who submitted a PO, requisition, voucher, transfer... may approve or reject it themselves, as long as their role is the one the amount band names (§B.9) or they are an admin. One person can run the whole purchasing flow alone. |
| **Admins only** | Only a Super Admin may decide their own; everyone else needs a second person. |
| **Nobody - someone else always decides (controlled business)** (where a new client starts, 49.10.6b) | Strict maker-checker: whoever submits can never decide it, at any role or amount. |

**Pick the profile that fits the business (47.12.5):**

- **Controlled business** - more than one person can approve: choose *Nobody*.
- **Owner-run** - the owner raises and approves alone: choose *Anyone*, set **Own decisions above this amount need a reason** (same screen) to the value above which you want a written why, and read **Reports → Own approval decisions** (R9062) once a month for the period you choose.
- **Sandbox** - a trial client starts at *Anyone* so one person can try every flow.

Three things hold whatever you choose:

- **Every own decision is marked.** The approval history shows the comment starting *"[decided by the submitter]"* and the Activity Log has an **APPROVAL_SELF_DECISION** entry. **Reports → Own approval decisions** lists them with the amount and the reason, by date.
- **Above the reason amount, a reason is required.** With **Own decisions above this amount need a reason** above 0, an own decision on a document worth more than that needs a comment of at least 10 characters, or the screen says *"Write why you are deciding your own document"* (APPROV-0842). 0 (as shipped) asks for none.
- **Two flows always need a second admin**: a Super Admin's password reset (§A.1) and an item treatment correction while *A second admin approves item treatment corrections* is on. Trying your own gives *"Someone else must decide this document"* (APPROV-0841): ask another admin. The same code stops the asker of a request that always needs a second person (such as a client reset or purge, an e-invoice cancellation or an access change); no setting lifts it.

When the setting stops you, the screen says *"You cannot approve or reject a document you submitted"* (APPROV-0840): another approver with the required role must decide it, or an admin changes the setting.

**With "Nobody" you need at least two user accounts.** Create them before your first end-to-end run (§A.1):

| Account | Role | Does |
|---|---|---|
| The maker | e.g. **Store Manager** | Creates and submits the PO, GRN, requisition, expense claim |
| The checker | **Super Admin**, or a second Store Manager | Approves or rejects it |

Which role has to approve depends on the amount band (§B.9), so make sure the checker's role is the one your bands actually name. The commonest version of this problem is a two-person setup where both people happen to be Store Managers and the amount lands in the Super Admin band — the document then sits in Approvals with nobody able to decide it.

To confirm your setup works, do the smoke test in USER_GUIDE §14 (the end-to-end worked example) with both accounts before rolling the system out to anyone.

---

## Part C — Finance Admin Procedures

### C.1 Accounting Periods — open and close

Covered from the general-user angle in user-sop.md §5.3; the admin-relevant points:

1. Create periods (Period Name, Start/End Date) ahead of when they're needed — there's no requirement they be contiguous or non-overlapping enforced by the form itself, so be deliberate about your naming/date convention.
2. Before closing, always click **Close Checklist** first and actually read it — it flags things like unposted documents that would otherwise be silently locked out of that period once closed.
3. **Closing is permanent — there is no reopen.** Treat it as the same class of operation as the database restore in ADMIN_GUIDE §C.3: only do it once you're sure, and only after everything that belongs in the period has been posted.

### C.2 Executing a Payment Proposal run

Covered from the general angle in user-sop.md §8. Since 340.12 a run is not executed in one click: it is sent for approval (approval rule `PaymentProposal`, Admin by default, in **Settings → Approval Rules**), the approved run gives the bank file, and each invoice is paid when the bank confirms it (bank response or statement debit). Give the approver role to someone who does not raise runs. Every vendor in a run needs **Bank Account Number** and **IFSC**; the bank file is refused when either changed after approval, so make a new run. A rejected run, or a payment the bank rejects or returns, releases its invoices to be paid again.

### C.3 TDS-aware vendor invoice payment

Covered in user-sop.md §7 step 3. Admin-relevant setup: the TDS sections offered in the **Pay w/ TDS** dropdown come from the `TDSSection` record type (Finance module) — create these first via Setup-style record-list access if the dropdown is empty (fields: Section Code, Description, Threshold Amount, Rate %, Status). The section's per-payment threshold and, when set, its yearly threshold (340.8) are applied automatically, but the person paying still picks the section, so make sure whoever has this role knows which section applies to which vendor. Ask your CA to fill each section's **Payment code**, and set each vendor's **PAN**; the deposit, challan, Form 140 and Form 131 steps are in the user guide (**TDS**).

### C.4 Running a Bank Reconciliation

Covered in user-sop.md §9. Admin-relevant points: reconciliation only *matches* existing `BankStatementLine` records against GL postings — it does not create statement lines from a bank file automatically beyond what Bulk Import CSV brings in. If a reconciliation run reports many unmatched lines, the likely causes are: the statement CSV wasn't imported for the right account/date range, or GL postings for that period haven't happened yet (e.g. an unposted Sales Invoice or unpaid Vendor Invoice).

### C.5 GST validation on Purchase Order and POS checkout

- On the **Purchase Orders** screen (user-sop.md §15), the **Calculate GST** button is a pure calculator against `POST /api/v1/gst/calculate` — it shows the CGST/SGST (intrastate) or IGST (interstate) breakdown for the amount/rate/interstate flag entered, but it does **not** change what gets saved to `total_amount` on the PO (which this system treats as the taxable value throughout its accounting). It's there so a maker can sanity-check the tax math before submitting, not to record a separate tax liability line.
- On **POS checkout**, GST is calculated and posted automatically per line based on each item's HSN-classified rate — there's no separate admin step for this; it's already live for every sale.

### C.6 Report export job lifecycle (queue → poll → download)

Covered from the user's perspective in user-sop.md §14.2. The admin-relevant mechanics: clicking **Export in Background** on the Report Catalog tab queues an async job (`POST /api/v1/reports/export`) rather than generating the CSV inline — this matters for large reports that would otherwise time out a normal request. The screen polls `GET /api/v1/reports/export/{id}` automatically every 2 seconds until the job's status leaves `Pending`; a `Failed` job shows as failed with no further automatic retry (re-run the export from scratch). The actual CSV download (`?download=1`) is fetched as an authenticated blob and handed to the browser as a local file download, not a direct link — this is why you can't just paste an export URL into a new tab and expect it to work; it must go through the app's own authenticated fetch.

---

## Part D — Corrections: the "no screen yet" gaps are closed

**This section used to list nine capabilities as backend-only with no UI. All nine now have screens.** The list was written early and never re-driven against the app, and by the 2026-07-30 usability audit every row of it was false. Leaving it in place cost real time — it sent administrators to hand-rolled API calls for things that were a click away, and it fed the same wrong claims into USER_SOP and the UAT checklist, where a tester could sign a release off without testing eight shipped screens.

It is kept here as a correction rather than deleted, because anyone working from a printed or cached copy of the old table needs to know it was wrong.

| Was listed as "no screen" | Where it actually is |
|---|---|
| **GRN (Goods Receipt Note)** creation | **Procurement → Goods Receipt**. Loads lines from a PO or ASN, posts the receipt, raises stock. USER_SOP §15B. |
| **Purchase Requisition** | **Procurement → Purchase Requisitions**. USER_SOP §15A. |
| **Putaway** (assigning received stock to a bin) | **Stock → Putaway**. USER_SOP §20A. |
| **Pick List** (bin-driven picking) | **Stock → Wave / Batch Picking** (generate and release) and **Stock → Mobile Picking** (the handheld walk order). USER_SOP §20E/§20F. |
| **Bin condition transition** (Good → Damaged etc.) | **Stock → Bin Conditions**. USER_SOP §20B. |
| **Cycle count initiation/counting** | **Stock → Cycle Count**. USER_SOP §20G. Variance approval still lands in Approvals as before. |
| **Approval Rules configuration** | **Settings → Approval Rules**. Full read/write screen — see §B.9, which now documents the screen instead of curl. |
| **Vendor Invoice override-pay** | **Financial Accounting → Vendor Invoice**: a `MismatchHold` invoice shows **Override & Pay**, which demands a written reason and routes it to approval (it does not pay immediately). See §B.8. |
| **Per-record Edit on a record-list screen** | Every row has a pencil **Edit** icon beside its Delete icon. The old claim that it was "verified absent in the UI code itself" was simply wrong, and the delete-and-recreate workaround it recommended destroyed data for no reason. |

**Genuinely still API-only**, verified while rewriting this section — a short list, and none of it is a routine administrative task:

- **Tenant provisioning and module entitlement changes** beyond what **Settings → Tenant Entitlements** exposes (creating a tenant itself is a control-plane operation — ADMIN_GUIDE §A).
- **Changing a record by re-creating it.** A create that reuses the code of a live record of the same type is refused (409, "already exists"); open the record and edit it instead. A deleted record's code can be re-created, which brings it back. Product attribute values and product content are the two exceptions: their screens save them again by key (57.26(j); see the numbering note in §B.3.2).

If you find something else in this SOP that doesn't match the app, the doc is what's wrong. Re-drive it and fix it here.

---

## Glossary Addendum

Terms used in this SOP not already in admin-guide.md's glossary:

| Term | Plain-language meaning |
|---|---|
| **Amount slab / band** | A min–max amount range in `approval_rules` that determines which role must approve a document in that range. |
| **Maker-checker slab routing** | The general mechanism: the amount (or, for POSCart/CycleCountLine, a non-amount value like discount % or variance qty) on a document is checked against configured slabs to decide which role's Approvals inbox it lands in. |
| **Override (Vendor Invoice)** | Paying an invoice that hasn't cleared normal 3-way match, gated behind its own approval instead of being blocked outright. |
| **Async export job** | A background-processed report export, tracked by a job ID, so a large report doesn't have to complete within one HTTP request's timeout. |

---

*See [admin-guide.md](admin-guide.md) for everything outside this SOP's scope: initial setup, `manage.ps1`/`promote.ps1` operations, backup/restore, incident response, and the developer/architecture reference.*
