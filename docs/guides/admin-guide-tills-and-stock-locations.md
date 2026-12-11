---
doc_id: DOC-C44AC5B356-12
title: Admin Guide: Tills and stock locations
type: procedure
status: draft
owner: documentation-maintainer
approvers: [documentation-maintainer, documentation-maintainer]
audience: [maintainers, documentation-maintainer]
applies_to: source documentation; scoped release acceptance required
authority: transition-copy
confidentiality: internal
last_verified: 2026-12-02
review_by: 2026-12-31
supersedes: none
superseded_by: none
verification_scope: metadata and lifecycle classification; domain acceptance pending
---

# Admin Guide: Tills and stock locations

Continues [Part 2: Settings, numbering and batches](admin-guide-settings-numbering-and-batches.md) of the [Admin Guide](admin-guide.md).

#### B.3.0.4 Which locations a till may sell from (`Location.sellable`, Stage 53)

Every **Location** record carries a **Sellable** flag (`Yes` / `No`), next to its Type. It answers one question: *may a POS till ring up a sale here?*

It is deliberately **not** the same question as **Type**. A warehouse with a trade counter does sell; a shop being fitted out does not. Type is what the place *is*; Sellable is what it may *do*. Set them independently.

**What it gates — three places, all of them:**

| Where | Behaviour when `Sellable = No` |
|---|---|
| The **POS till** | The till sells from the working store at the top of the screen; a store with `Sellable = No` shows *"… is not a selling store"* on the session line and offers no Open Session. |
| **Open Session** | Refused, with error `POSOFF-0245`: *"… is not a selling location — a POS till cannot sell from it."* |
| **Complete Sale** | Refused with the same error, independently of the session check. |

Checkout is checked separately from session-open on purpose. An **offline-queued sale replays through checkout without ever re-opening a session**, and a Location can be switched to `No` while a session is still open — neither case would be caught by a session-time check alone.

**How an existing location got its value.** The Stage 53.1 migration backfilled every Location that had no value:

1. A location that has **demonstrably sold before** — a `POSCart` or `POSSession` exists against it — was set to **Yes**.
2. Otherwise, a location typed **Store** was set to **Yes**.
3. Everything else was set to **No**.

Rule 1 exists because of a trap worth understanding before you audit this. The Stage 17.9 migration seeded a Location row for every location code already in use with a **hardcoded Type of `Warehouse`** — so on a tenant whose shops were never re-typed by hand, *every* Location is a "Warehouse". A naive "Store sells, nothing else does" backfill would have left such a tenant with **zero sellable locations and every till refusing every sale**. Rule 1 is what makes the migration a no-op for any till that was working the day before it ran.

> **Check this after the migration, do not assume it.** Run through Setup → Core → **Location** and confirm each shop you actually trade from reads `Sellable = Yes`. The backfill is evidence-based, not clairvoyant: a **newly opened shop that has never rung a sale and was typed `Warehouse`** comes out as `No` and will refuse to open a till until you change it. That is a one-field edit, and it is the correct direction to be wrong in — a refused sale is visible and fixable in seconds, whereas a sale silently booked against head office is neither.

**Three more things to know:**

- **An unregistered location code still sells.** A location code that has no `Location` record at all is permitted. Location is still a free-text column on most doctypes (Stage 17.9 deliberately declined to convert them to Link fields), so refusing unregistered codes would break tenants that never populated the master. Only an explicit `No` — or a `Location` record that resolves to "not sellable" — refuses.
- **A blank flag is derived, not ignored.** The field is optional (making it mandatory would have rejected a save of every pre-existing Location the next time anyone edited one). A Location saved without it is **stamped on save** — `Store` → `Yes`, anything else → `No` — so in practice every row carries a real value. That is also what lets the POS picker filter on `sellable=Yes` and get exactly the set the server would accept; a picker that offered a location checkout would refuse is precisely the drift the stamp prevents.
- **An explicit value is never overwritten.** If you set `Yes` on a warehouse, it stays `Yes`.

#### B.3.0.5 What a POS receipt says about your business (Stage 53)

The receipt header is built from **two master records**, not from anything typed at the till:

- **Location** → the shop's name and code.
- **Location → Legal Entity → LegalEntity** → the company name, **GSTIN** and state.

Plus the bill number, the date and time, and the cashier's username (taken from their resolved identity at checkout, never from the browser).

**Fill in the Legal Entity to get a tax-compliant receipt.** Setup → Core → **LegalEntity**, set `name`, `gstin` (the **State** then fills itself from the GSTIN, and **State Code** shows its short code, e.g. KA) and the address lines, then set **Legal Entity** on each selling Location — a Location left without a State takes its Legal Entity's. Until you do, the receipt prints the shop name and bill details but carries **no company name and no GSTIN**.

This degrades rather than failing, deliberately: a missing Location record, a Location with no legal entity, or an entity with no GSTIN each simply leave that line off. A receipt must always print — the alternative is a cashier holding a paid sale and no paper.

Both print paths build the same header: the server-side ESC-POS/HTML rebuild (`engines/qz_payload.go`, used whenever PrintBridge and a Receipt printer are set up) and the browser fallback. If you ever see them disagree, that is a defect — report it.

#### B.3.0.6 Refresh and Reset — what each one actually clears (Stage 53.17)

Support calls go wrong when these two are treated as the same button at two strengths. They are not. **Refresh** is the round-arrow icon at the top right of the shell. **Reset** is in the user menu at the bottom left, under **My Profile** (item 276.15 moved it there so it is not pressed by mistake).

**Refresh** (`sync-btn`) re-fetches labels and the registered-doctype list, then re-renders. Nothing else is touched. It is the right answer to *"I renamed a field and cannot see it"*.

**Reset** (`reset-btn`) clears, in this order:

1. Every `erp_swr_*` entry in **sessionStorage** — the stale-while-revalidate cache behind every record list and field-metadata read. This is the cache that actually makes a screen lie.
2. `erp_nav_state` in localStorage, so the sidebar rebuilds from the fresh doctype list rather than a remembered shape that may name retired screens.
3. The signed-in person's **kept work** (items 446.1-446.3): every `erp_keep:<tenant>:<user>:*` key in localStorage - the half-typed PO, the half-filled New goods receipt, and what was typed on a receipt's step. The screens write these as the person types and as the page hides, so a reload or a closed tab draws the work again; saving drops them. Reset forgets the writers first, so the screen code it is about to drop cannot write the work back. Another person's kept work on the same browser is left alone.
4. The in-memory `state` caches (doctypes, field metadata, fetched rows, labels, permissions), re-fetched immediately afterwards.
5. The POS till's in-memory state, via `clearPOSTillState()` — called through `window` because `view-pos.js` is lazy-loaded (BLD-041) and may not be present at all.
6. **The lazy view modules themselves** — the registry is cleared *and* a `reset=<timestamp>` param is added to the next `import()`, because clearing the registry alone would re-fetch the identical URL straight out of the browser's HTTP cache.

**Tell users plainly that a browser reload is not a substitute.** F5 re-runs the app against the same sessionStorage and localStorage, so the stale copy is read straight back in. Reset is the only path that drops those copies before rebuilding. F5 also puts back the screen the user had open: its filters, typed boxes, ticked rows, the report or search last run, and an open dialog (item 513, kept in that tab only). A user who wants a screen back on its defaults closes it (opens another screen) or presses Reset.

**What F5 paints while it reloads (item 488).** As a tab reloads it keeps one copy of what was on screen in its own sessionStorage (`erp_shell`): the page, the menu's shape, the top bar, the tab title and the stylesheets the screen used. The next load paints that copy, fully styled, before its first frame (`theme-boot.js`), and swaps in the live screen once its names are in, at most a second later. The copy takes no clicks, is used once and then dropped, is never shared between tabs or people, and is discarded if a release came in between. It is a picture of the screen, not data the app reads back, so it has no bearing on stale data or on Reset.

**Three deliberate non-actions**, each of which has been asked about:

- **It does not sign the user out.** The token, role and username in localStorage are untouched. Resetting a screen must not eject a cashier mid-shift; that is what Sign Out is for.
- **It does not reset the theme.** A personal preference is not stale data.
- **It refuses to run while offline POS sales are queued.** `erp_pos_offline_queue` holds *completed sales that have not reached the server*. They are not cache, and clearing them would destroy them, so Reset blocks with a message naming the count rather than proceeding — the same posture `closePOSSessionFlow` already takes. Let them sync, then Reset.

> **Deploy note.** Lazy view modules are versioned by `VIEW_MODULE_VERSION` in `public/app.js`, which must be kept **in step with `index.html`'s `app.js?v=N` and `db.js?v=N`** on every release. Release gate G4 bumps all three. Before Stage 53.17 the lazy modules had no cache-busting at all, so the shell could update while the screens a user actually looks at kept running the previous deploy's code. A module loads another with its own `?v=` (`import('./x.js' + new URL(import.meta.url).search)`), never a static `import`, and a test fails on any unstamped script (297.1). Open tabs then reload themselves at the next safe moment (admin guide C.2.1).

#### B.3.0.7 Stock locations — what sells, store by store (Stage 85.B)

**Inventory → Stock Locations** (Super Admin). Stock inside a store sits in named locations; this is the master that names them, says which sell and says which each store uses. It is part of the ERP, not the WMS: a client without the warehouse module has all of it.

| Location | What it is | Sells? | Physically in store? |
|---|---|---|---|
| **Main** | the selling stock | always | yes |
| **Inward** | received (goods receipt or transfer in), not yet on sale | never | yes |
| **In-Transit** | sent on a transfer, not received yet | never | **no** |
| **QC Hold** | waiting for a quality check | **your choice** | yes |
| **Damage** | damaged stock | **your choice** | yes |
| **On Hold** | held by a hold code (recall, dispute) | never | yes |
| **Purchase Return** | set aside for the vendor (warehouses) | never | yes |
| your own (*Alteration*, *Display only*, *At repair*…) | stock kept away from sale | never | **your choice** |

- **Names, store kinds, "for new stores" and "in use"** are editable on every location; **+ New Location** adds your own. A location still holding stock cannot be switched off or taken from a store (`STKLOC-0861`) — move the stock out first (**Inventory → Move Stock**).
- **By transaction (ask 432):** Move Stock and New Transfer can load a GRN's or a transfer's items by its number. Loading needs the same rights as saving - create on *StockMove* (Move Stock) or *TransferOrder* (New Transfer) - and the store that holds the stock; a user limited to some stores cannot load another store's receipt (`STORE-0855`). For a transfer (ask 507) it also loads an **ST** (Move Stock) number, and **Current stock** loads everything the From store has available (`?for=transfer&current=1&store=<From>`). Every line loaded for a transfer is capped at what that store has available now (`inventory_availability.available`), and an item it has none of is left out.
- **Stores tab:** which locations each store uses. A store never saved here uses every location marked for new stores; Main is always on.
- **Transactions tab:** each transaction's from / to. **Goods Receipt** and **Transfer In** "to" can be **Inward** (goods are checked before they go on sale) or one of your locations; the receipt lands there in the same transaction. The rest show how they work (a sale takes Main, then any location marked sellable; a sales return goes where its QC result sends it). Every stock movement records the location it went into or came out of by these settings (459.3), so **Stock on Hand** shows **Store** and **Location** apart, **Reports → Stock Ledger** has a **Location** column beside **Store**, and the catalog's Current Stock Summary, Current Stock Itemwise Detail, Inventory by Location Summary and Stock Valuation Summary give one row per store, location and item. Their totals are the same as before. Older movements get their location from the *Stock ledger location* heal (Settings › Data Healer).
- **What "sellable" changes:** the available-to-sell figure everywhere (till, online channels, sourcing, reports, the public API) counts Main plus QC Hold / Damage when you mark them sellable, and a sale that is short in Main takes the rest from them. A sale can never take stock held in your own locations or under a hold code.
- **Corrected at the Stage 85 release — available-to-sell rises where you have damaged or QC stock.** QC Hold and Damage were subtracted from the good stock's figure although they were never part of it (a store with 10 good and 2 damaged showed 8 sellable). They are now counted only if sellable. Expect higher, correct figures on the till and the channels for those items.
- **The WMS follows it:** a bin's condition Good / Damaged / QC-Hold / RTV moves the units into Main / Damage / QC Hold / Purchase Return, and the Bin Conditions screen shows the ERP names.
- **Physically in store? (Stage 107):** says whether a location's stock is on the premises. In-Transit never is - it is already left out of the store's on-hand. For your own locations choose **Not in the store** for stock that has left the building but is still yours (at a repair shop, out for alteration): a **stock count** then does not expect it on the shelf, so it is not reported short. It does not change what sells.
- **Reports:** *Stock by Location*.
