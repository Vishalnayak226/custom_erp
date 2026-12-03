---
title: Shopify
section: Module Handbooks
order: 46
summary: Connect a Shopify shop - products with their variants, prices and stock per location go out from the ERP; whole orders, changes, refunds and payouts come in; shipping, cancellations and RTO go back.
audience: admin, OMS staff, store manager
last_verified: 2026-12-01
screens: [oms, doctype:channel, doctype:channelsyncrun]
screen_sections: [doctype:channel=connect-administrator]
doc_id: DOC-578C0E348B
type: procedure
status: draft
owner: documentation-maintainer
approvers: [documentation-maintainer, documentation-maintainer]
applies_to: source documentation; scoped release acceptance required
authority: canonical
confidentiality: internal
review_by: 2026-11-21
supersedes: none
superseded_by: none
verification_scope: metadata and lifecycle classification; domain acceptance pending
topic_type: how-to
module: channel-connectors
task: Shopify
prerequisites: An administrator for the setup; a Shopify Dev Dashboard app with the scopes listed below
---

# Shopify

The ERP owns **products, prices and stock**; Shopify owns **online orders and
their payments**. Prices and stock changed in Shopify admin are overwritten at
the next send.

## Connect (administrator)

> [!WHAT]
> This is the one-time set-up that links the ERP to a Shopify shop: an app in
> Shopify, a Channel in the ERP, a connection, store mapping and webhooks.

> [!WHY]
> The ERP owns products, prices and stock, and Shopify owns online orders and
> their payments. **Test connection** names any missing access before you go
> on.

> [!USECASE]
> An administrator links a Shopify shop. They save the shop address, client ID and
> client secret, run **Test connection**, map each Shopify location to a store and
> choose **Webhooks → Register**.

> [!HOW]

1. In the Shopify **Dev Dashboard** (`dev.shopify.com`, the organisation that
   owns the shop): **Apps → Create app**. **Versions → Create a version**:
   leave **Use legacy install flow** and **Embed app** off; Scopes
   `read_products`, `write_products`, `read_inventory`, `write_inventory`,
   `read_locations`, `read_orders`, `write_orders`, `read_customers`,
   `write_merchant_managed_fulfillment_orders`, `write_publications` (and
   `read_shopify_payments_payouts` for payouts, `write_locations` for the
   ERP to make locations, `write_customers` and `write_discounts` for CRM's
   segments and coupon codes); **Release**. **Install app**
   and approve it on Shopify's page. Copy the **Client ID** and **Client
   secret** from **Settings**. Set the shop's store currency to Indian rupee
   (INR): the ERP sends rupee prices, and a new store starts in US dollars.
2. In the ERP: **Setup ▸ PIM ▸ Channel → + New** (without PIM: **Setup ▸
   OMS**, or **Setup ▸ CRM** with CRM alone) with Platform **Shopify**,
   save, then the row's **Shopify** button.
3. **Connect**: shop address, client ID, client secret → **Save** → **Test
   connection** (it shows the shop's currency, flags one that is not INR,
   and names any missing access). The ERP gets the 24-hour
   token and renews it itself. An older custom app's fixed token goes under
   **Fixed token (older app)**. **Own app per module** (two or more of PIM,
   OMS and CRM held): a module's own app, or blank for the main one.
4. **Stores**: **Store to store** (map each Shopify location to a store) or
   **One location** (one Shopify location; the stores ticked are added up);
   set the safety buffer and the price list; **Save**. No location in
   Shopify yet? **Make Shopify locations**: the plan (the plan's free
   locations; Make, Link or Skipped per store), then **Make and link**.
   It maps them and sends all stock there.
5. **Webhooks → Register**.
6. **Publish designs not on Shopify yet** (or **Link existing Shopify
   products** if the shop already sells them).

## PIM, OMS and CRM

The link runs only the parts of the modules the account holds:

- **PIM**: publish products; link by SKU and send prices (or OMS).
- **OMS**: stock and the mismatch report (or PIM); orders, refunds, payouts;
  shipping, cancellations and RTO back.
- **CRM**: web-shop carts.

Without PIM, open the page from **OMS settings ▸ Channel connectors ▸
Shopify**. One app per module is best for a busy shop: each has its own rate
limit, and removing one stops only that module. To take one away:
**Remove**, **Register again**, then uninstall that app in Shopify.

## What happens by itself

- Every sync interval (15 minutes by default): new and changed orders, changed
  prices, changed stock per location. Once a day: all stock, payouts.
- More than 500 changed prices go as one Shopify job. A job still running
  is collected by the next sync; no other price goes until it ends.
- An item Shopify does not stock at a mapped location is stocked there at
  its first stock send.
- A mapped location Shopify has deactivated gets no stock; the others still
  do, and the send names it: **Test connection**, map the store to an active
  location under **Stores**, **Save**.
- One location: Shopify gets the ticked stores' stock added up (a store short
  of stock counts as 0, the buffer comes off once), and only those stores ship
  the channel's orders.
- A newly published product is put on the **Online Store**, so the web shop
  shows it. After that its sales channels are left to Shopify.
- An order comes in whole - number, discounts, shipping, GST, payment, COD,
  customer by mobile number - once only.
- Edited or cancelled in Shopify before picking starts: applied. After: it
  waits in **OMS → Channel changes**; do it by hand, then **Done**.
- Dispatched here: Shopify gets the fulfilment with carrier and tracking.
  Cancelled here: cancelled there. RTO here: tagged there.
- Refunded in Shopify after invoicing: a Customer Return is raised here, against the bill holding the refunded items (one bill per parcel), once however often Shopify sends it.
- Shopify Payments payouts: settlement lines, reconciled with the orders; fees
  to the fees account.
- A run that fails puts one row per part in the administrators' **My work**
  (**Channels**), with the last error; the next good run removes it.
- **Recent runs** are kept 90 days, a failed run a year.

## If something is wrong

- **The Shopify connection is not ready for this** (CONN-0994): save the shop
  address and the client ID and secret, test the connection, map a location.
- **The Shopify app is not installed on this shop**: **Install app** in the
  Dev Dashboard and approve it.
- **Shopify refused the client ID or secret**: copy both again from the app's
  **Settings**.
- A publish run says **item ... has no color** (or another option): that
  design's items do not all have the same options. Set the value under the
  item's **Design and variant**, or make the item inactive, and publish again.
- Orders missing: **Register again**, then **Pull orders now**.
- **This needs the PIM module** (or OMS, CRM): that part belongs to a
  module the account does not hold.
- **Invalid webhook signature** in the log: the webhook secret is not the
  app's client secret.
- Shopify shows a different stock: **Stock mismatch report**, tick, **Send
  now**.

Full steps: Admin Guide B.3.20; working the orders: User Guide §9A.14.
