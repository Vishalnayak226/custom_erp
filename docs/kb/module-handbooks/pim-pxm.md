---
title: Product Information Management
section: Module Handbooks
order: 50
summary: Items, categories and attributes with locale/channel-aware values, a 0-100 completeness score every publish gate reads, and effective-dated, approval-gated price lists that the POS, the Store app and Shopify price from.
audience: category manager, admin
last_verified: 2026-12-03
screens: [pim, doctype:item, doctype:itemname, module:pim, reports, configuration, dataquality]
screen_sections: [dataquality=data-quality-queue]
doc_id: DOC-12FFD46675
type: procedure
status: draft
owner: documentation-maintainer
approvers: [documentation-maintainer, documentation-maintainer]
applies_to: source documentation; scoped release acceptance required
authority: canonical
confidentiality: internal
review_by: 2027-03-03
supersedes: none
superseded_by: none
verification_scope: metadata and lifecycle classification; domain acceptance pending
topic_type: how-to
module: pim-pxm
task: Product Information Management
prerequisites: Signed-in account with permission for the described task; observe the article prerequisites
---

# Product Information Management

The PIM menu holds its working pages (**Home**, **Workbench**, **My Work**,
**Workflow runs**, **Media Library**, **AI Drafts**, **AI Photos**, **Supplier
Submissions**, **Design Values**, **Catalogs**, **Templates**, **Feeds**,
**Listing Drift**, **Stewardship**, **Category Rules**, **Checklists**, **Range**,
**Markdowns**, **PIM Reports**); every
taxonomy and channel-mapping record type is a **Setup → PIM** list, built on the generic
document machinery — each one that isn't a bespoke screen is a plain
doctype table with create/list/edit/RBAC/audit/CSV-import for free. This
article covers items, categories/attributes and price lists; grouping
products for bulk action is its own article,
[Product Groups](pim-product-groups.md); day-to-day task/workflow handout is
covered in the User Guide's "Handing out PIM work" section and the
**PIM → My Work** page.

## Setting up PIM, in order

PIM has many pages, but you only need a few of them, in this order. Each step
depends on the one before it; skip the ones marked optional until you need
them.

1. **Items first.** Every product is an ordinary Item (Setup → Item), with
   its HSN code and GST rate. PIM enriches Items; it does not create them.
2. **Product Families** tab — create one family per kind of product you
   sell ("Rings", "T-Shirts", "Fabric"). A family is what an item's
   completeness is scored against, so an item with no family cannot be
   scored at all.
3. **Attribute Definitions** tab — create the reusable fields that describe
   your products ("Metal Purity", "Fabric", "Sleeve Length"). One definition
   can serve many families.
4. **Attribute Groups** tab *(optional)* — group related attributes for
   display ("Physical Specifications"). Purely presentational.
5. **Family Attributes** tab — link each attribute to the families it
   belongs to and set **Mandatory for Completeness** to Yes for the ones a product must have before
   it is ready. This list is exactly what completeness checks.
6. **Put each item in its family** — open the Item (Setup → Item, Edit) and
   set its **Product Family**.
7. **Workbench** tab — pick an item and fill it in: its attribute values,
   its descriptive content (submit it for approval; only Approved content
   counts as complete) and its images (here, or in bulk from the **Media
   Library** tab).
8. **Home** and **PIM Reports** — see which items are complete and,
   for the rest, exactly which required values are missing.
9. **Selling online** *(optional)* — **Channels** (one per marketplace or
   web shop), then **Category Mapping** and **Field Mapping** for each
   channel, then **Validation Rules** for what that channel insists on.
   Publish from the item's section on the Workbench.
10. **Working as a team** *(optional)* — Product Groups (bulk work on a set
    of products), **Task Templates** and **Workflows** (handing out work,
    see **My Work**), and the Import/Export templates and Catalogs tabs for
    bulk data in and out.

If you sell only through your own shops (POS), steps 1–8 are all you need.

## Items

The Item master is the one record every other module in this system reads
from — its **HSN Code** and **GST Rate** are what makes it sellable through
POS/OMS/Procurement, both already covered in
[Point of Sale](pos-operations.md) and [Procurement](procurement.md). This
article's job is what PIM adds on top of that core record: categorisation,
enrichment content, locale/channel-aware attributes, and completeness
scoring.

The **New Item** form groups its fields into sections: **Basics**, **Price
and tax**, **Design and variant**, **Batch, serial and expiry**, then
**Barcode and label**, **Handling and storage** and **Selling and
accounting**, which start closed unless they hold something you set. In
**Price and tax**, choosing *Exempt*, *Nil-Rated* or *Zero-Rated* as **Tax
Treatment** sets **GST Rate** to 0 and locks it. **Variant Options** are rows
of **Option** and **Value**: the options are your **Attribute Definitions**
(a *Select* attribute offers its values), **Other…** takes a name that is not
set up, and **+ Add option** adds the next row. The item still stores them as
one `Option:Value;Option:Value` string, so variant codes and the
duplicate-combination check are unchanged.

**Attributes set up for your business.** Your provider can give you your
product attributes from the industry attribute library, each with its
dropdown values already filled in. **Used for** on an Attribute Definition
says where it appears: *Variant* attributes are the Item's variant options,
the PO's design panel and the prints; *Product information* attributes are for
PIM enrichment only. Once you have them, the Item form and the PO offer
exactly those attributes - no one invents a new one mid-transaction (a PO can
still add a new *value*). You can switch an attribute off (**Status**
*Inactive*), and remove or add values as chips; items that already carry a
removed value keep it. An attribute marked **From the attribute library**
cannot be deleted or have its code changed - switch it off instead
(`PIM-0690`).

## Categories and attributes (taxonomy)

Four plain doctypes, all reachable from their own PIM tabs, make up the
taxonomy:

| Doctype | What it is |
|---|---|
| **Product Family** | The category an item belongs to (e.g. "Rings", "Necklaces") — what a completeness score and a family's mandatory-attribute list are both scoped against. |
| **Attribute Definition** | One attribute's definition (e.g. "Polish", "Metal Purity") — a reusable field, not tied to one family. |
| **Attribute Group** | Groups related attributes for display (e.g. "Physical Specifications"). |
| **Family Attribute** | Which attributes are mandatory for which family — this is what a completeness score actually checks against. |

Every field-level change to any of these four is visible via a **History**
row action on its own table — reusing the ordinary audit trail every
document already writes to, not a second version-tracking mechanism.

### Locale and channel-scoped attribute values

An item's actual attribute value (e.g. this specific ring's Polish =
"High") is a separate `ProductAttributeValue` record, and it can be scoped
to a **locale**, a **channel**, both, or neither. Resolving "what is this
item's Polish value" checks, in order: a value scoped to both this locale
*and* this channel, then locale-only, then channel-only, then the global
(unscoped) value — one query, not four round-trips. A caller that doesn't
care about locale/channel scoping (the pre-multi-locale call shape) only
ever sees the global value, so nothing that predates this feature changed
behaviour.

## Completeness scoring

Every item gets a **0-100 completeness score**, scoped to a Family +
Channel + Locale combination, computed as valid-required-values ÷
total-required-values across three sources: the item's own core ERP fields,
its family's mandatory attributes (if a family is set), and — if scored for
a specific channel — that channel's own mandatory field mappings (a field
optional in PIM core can still block one specific channel's readiness). It
also checks whether the item has **Approved** enrichment content for that
locale (`PIM-0231` if content is still Pending Approval, not yet Approved).
The result write-throughs the item's own enrichment status, which is what
drives the Workbench and the readiness reports below — this is the one
number that answers "is this item actually ready to sell/publish," and it's
recomputed live, never cached and forgotten.

A missing Product Family is a hard error (`PIM-0229`) — completeness has
nothing to score against without one. A completeness check that fails
outright (not just scores low) is `PIM-0230`; a channel that specifically
requires a primary image and doesn't have one gets its own dedicated code,
`PIM-0232`, rather than folding into the generic completeness failure.

## Data quality queue

> [!WHAT]
> **Settings → Data quality** lists master-data problems across items,
> customers and vendors, such as duplicates, items without an HSN and an
> invalid GSTIN or PAN.

> [!WHY]
> A scan never adds the same problem twice and closes a problem you have
> fixed. An ignored problem needs a reason.

> [!USECASE]
> A scan finds 3 items with no HSN. You fix each record and click **Fixed**,
> or click **Ignore** with a reason.

**Settings → Data quality** lists master-data problems across items,
customers and vendors: duplicates (customer phone or email, vendor GSTIN or
name, item name), items without an HSN, and an invalid GSTIN or PAN.

> [!HOW]

1. Click **Scan** to refresh the list. A scan never adds the same problem
   twice, and closes a problem you have fixed.
2. Fix the record, then click **Fixed**, or click **Ignore** and write a
   reason (`MASTER-1700` if the reason is missing). **Reopen** brings an
   ignored problem back.
3. Open problems also show in **My work**.

## Price lists

A **Price List Version** is an effective-dated, approval-gated snapshot of
prices per SKU for one price-list code — the same versioning pattern this
system's exchange rates use: approving a new version automatically closes
out (supersedes) any other still-open-ended Approved version of the same
price list, so there is never more than one "current" version in force at a
time. Resolving a price for a SKU as of a given date deliberately still
considers a **Superseded** version, not just the current Approved one —
"superseded" means "no longer the open-ended current version," not "was
never valid," which matters for correctly pricing a backdated document
against whatever was really in force on its date.

### Make a price list version

> [!WHAT]
> A Price List Version is a dated set of SKU prices for a price list, made
> under **Setup → Sales → Price List Version**.

> [!WHY]
> Editing an approved version sends it back to **Pending Approval** and it
> prices nothing until approved again. Approving it supersedes the older open-
> ended version of the same list.

> [!USECASE]
> For the `RETAIL` list you add a version with an **Effective From** date and
> a price per SKU, save it as **Draft**, and click **Submit for Approval**.

Price List Version is a **Setup → Sales** list (the generic list and form;
there is no tab for it on the PIM screen).

> [!HOW]

1. Open **Setup → Sales → Price List Version** and click **New Price List
   Version**.
2. Leave **Version Code** blank (it is numbered on save). Fill in **Price
   List** (the price-list code, e.g. `RETAIL`), **Currency**, **Effective
   From**, and **Effective To** (blank = open-ended). Add one row per SKU to
   **Prices** (**SKU**, **Price**).
3. Set **Status** to **Draft** and save.
4. Click the row's **Submit for Approval** (arrow) button. The status becomes
   **Pending Approval**.
5. The approver (an administrator by default; **Settings → Approval Rules**,
   record type `PriceListVersion`) approves it in **Approvals**. Approving it
   supersedes the older open-ended version of the same price list.

Editing an approved version sends it back to **Pending Approval**, and it
prices nothing until approved again — make a new version to change prices.
A rejected version is edited back to **Draft** and submitted again.

### Where a price list is used

`ResolvePriceForSKU` reads the approved version in force on the date:

- **POS** — a customer's **Contract price list** (on the customer's form)
  first, then **Settings → Configuration → Point of Sale → Default price
  list**, then the item's own Sale Price, then its MRP.
- **Store app** — the price shown for an item uses the default price list.
- **Shopify** — **Price list Shopify sells at** on the channel's Shopify
  page (Admin Guide §B.3.20).

Purchase orders do not use price lists; they price from the item's Purchase
Price (see [Procurement](procurement.md)).

## Channels: category and field mapping

Publishing an item to a channel (see
[Channel Connectors](channel-connectors.md) for the connector/credential
side of this) can need its own category mapping (**Category Mapping**
tab, `ChannelCategoryMap`) and field mapping with per-channel mandatory
flags (**Field Mapping** tab, `ChannelFieldMap`) — this is what lets a
channel require, say, a primary image or a specific field even when PIM
core doesn't. **Validation Rules** (`ChannelValidationRule`) go further:
Min Images / Max Title Length / Required Tag rules evaluated at publish-
readiness time, checked before a publish attempt reaches the connector at
all. On a Shopify channel the publish goes through the Shopify page's
publish: the item's design goes as one linked product with all its
variants, and the field mappings are not sent.

## Supplier submissions

Suppliers reach this system through a limited-role login (the **Supplier**
role, one doctype only) rather than a second application — see
[Security, Roles & Approvals](security-approvals.md) for how that scoping
works. Their submissions land as `SupplierSubmission` records, reviewed
from the **Supplier Submissions** tab through the same maker-checker
approval engine every other approval-gated document uses.

## Field-level edit permissions

Some PIM fields can be restricted to specific roles independent of
whether the role can otherwise edit the record at all — attempting to
change a field you don't have edit rights to is refused with `PIM-0234`,
not silently dropped. A **bulk edit** across many items applies this and
every other validation per-item, so one item failing (a permission
restriction, a bad value) doesn't abort the whole batch — it reports which
ones succeeded and which didn't (`PIM-0235`), rather than an all-or-nothing
transaction across records that have nothing to do with each other.

## Reports

Reached from **Reports → PIM** (or the PIM screen's own **Reports** tab):
**PIM Overdue Tasks**, **PIM Product Group Readiness** (completeness per
item within a group — pairs with [Product Groups](pim-product-groups.md)),
**PIM Stalled Workflow Runs**, and **PIM Task Workload by Assignee**. All
task/workflow-oriented — the User Guide's "Handing out PIM work" section
covers what a task and a workflow run actually are.

## Error codes reference

| Code | Meaning |
|---|---|
| `PIM-0229` | No Product Family is set on this item — completeness cannot be scored. |
| `PIM-0230` | A product completeness check failed outright. |
| `PIM-0231` | (Warning) Enrichment content exists but is still Pending Approval, not yet Approved. |
| `PIM-0232` | A channel requiring a primary image has none. |
| `PIM-0233` | (Info) An uploaded media file's hash matches one already in the library — a duplicate, not an error. |
| `PIM-0234` | Attempted to edit a field this role doesn't have edit rights to. |
| `PIM-0235` | (Warning) A bulk edit succeeded for some items and failed for others — check which. |

## Troubleshooting

**An item's completeness score seems stuck at a low number.** Check, in
order: does it have a Product Family set (`PIM-0229` if not), does that
family have mandatory attributes this item hasn't filled, and does it have
**Approved** (not just submitted) enrichment content for the locale you're
scoring against.

**An attribute value I set doesn't seem to apply.** Check whether you set
it scoped to a specific locale/channel rather than the global value — a
global value only shows through when nothing more specific overrides it,
and if you're checking from a different locale/channel than you set it
under, the global row is what you'll see, not your scoped one.

**A bulk edit reports some items failed.** That's `PIM-0235` — each item is
validated independently, so check the per-item result rather than assuming
the whole batch either fully succeeded or fully failed.

**Need to price something from a Price List and can't find the screen.**
It is under **Setup → Sales → Price List Version**, not on the PIM screen —
see "Make a price list version" above.

**A price list version saved but the till still shows the item's own
price.** Only an **Approved** (or, for an older date, **Superseded**) version
prices anything. Check it was approved in **Approvals**, that **Effective
From** is not in the future, and that the code matches the customer's
**Contract price list** or the POS **Default price list** setting.

## What is not here yet

**Price lists have no screen of their own** — they are kept on the generic
**Setup → Sales → Price List Version** list and form (see "Make a price list
version" above). Purchase orders do not price from them.

**Bulk media/asset operations for a Price List's supporting documents** and
similar cross-cutting DAM features are covered in the Media Library tab,
not this article — that tab is a real, wired screen.