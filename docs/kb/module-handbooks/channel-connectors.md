---
title: Channel Connectors
section: Module Handbooks
order: 45
summary: Push product content out to Shopify, BigCommerce, Magento, Amazon, Flipkart and a dozen private-contract marketplaces through one shared readiness/queue/retry pipeline, and pull their orders back in through the same connector.
audience: category manager, admin, integrator
last_verified: 2026-09-03
screens: [pim, oms, doctype:channel, doctype:channelvalidationrule, doctype:channelcategorymap, doctype:channelfieldmap, doctype:channelsyncrun, doctype:channelskuexception]
screen_sections: [oms=operating-channels-day-to-day-the-oms-workbench]
doc_id: DOC-79BB2AA4C0
type: procedure
status: draft
owner: documentation-maintainer
approvers: [documentation-maintainer, documentation-maintainer]
applies_to: source documentation; scoped release acceptance required
authority: canonical
confidentiality: internal
review_by: 2026-10-09
supersedes: none
superseded_by: none
verification_scope: metadata and lifecycle classification; domain acceptance pending
topic_type: how-to
module: channel-connectors
task: Channel Connectors
prerequisites: Signed-in account with permission for the described task; observe the article prerequisites
---

# Channel Connectors

A **channel connector** is the piece of code that knows how to talk to one
specific outside platform — Shopify's GraphQL API, BigCommerce's REST
catalogue, Magento's REST products endpoint, or a private marketplace
contract like Myntra's. Every connector implements the same small interface
(`PublishProduct` plus a declared `RateLimit`), so the catalogue-publish
pipeline that queues, retries and logs a publish attempt never has to know
which platform it's actually talking to. This ERP ships two families built
on that interface:

- **The PIM catalogue connectors** — BigCommerce and Magento/Adobe
  Commerce — push one Item's approved content out to a storefront. This is
  the older, catalogue-only half (a Shopify channel's PIM publish goes
  through the Shopify page's publish instead, see the Shopify section).
- **The omnichannel connector SDK** — Shopify, Amazon, Flipkart,
  WooCommerce, and a set of private-contract marketplaces (Myntra, Meesho,
  Ajio, Nykaa) and quick-commerce platforms (Blinkit, Zepto, Swiggy Instamart) — adds pulling
  orders in and pushing inventory/order-status out, on top of the same
  catalogue publish. Registering one of these connectors registers it into
  *both* the omnichannel registry and the older publish registry
  (`registerOmnichannelConnector` calls `registerConnector` internally), so
  an Amazon or Flipkart item queues and retries through the exact same
  pipeline a Shopify item does.

## The shared publish pipeline: readiness, queue, worker, log

Every catalogue publish — whichever platform — goes through the same five
steps, all in `engines/pim_publish.go`:

1. **Readiness check** (`CheckPublishReadiness`). An item must be 100%
   complete for the channel's `default_locale` (per `CalculateCompleteness`,
   which already accounts for that channel's own mandatory field mappings),
   have its ERP `category` mapped to the channel via a **ChannelCategoryMap**
   row, and pass every **ChannelValidationRule** configured for the channel
   (`Min Images`, `Max Title Length`, `Required Tag` — a channel with no
   rules configured is unaffected). Any failure is returned as a
   human-readable missing-fields list, not a publish attempt.
2. **Queue** (`QueuePublish`). Inserts a `pim_publish_queue` row with status
   `Queued`. Idempotent: the payload is hashed (item + channel + approved
   title/short/long description for the channel's locale), and re-queuing an
   unchanged item/channel against an existing Queued/Processing/Published job
   returns that job instead of creating a duplicate.
3. **Background worker** (`StartPublishQueueWorker` / `processPublishQueue`).
   A ticker picks up to 10 `Queued` rows per tenant schema per tick, resolves
   the right connector by the channel's `platform` field
   (`resolveConnector`), and calls it. A Shopify channel is the exception:
   its job goes through the Shopify page's publish (below).
4. **Connector call**, rate-limited two ways before the platform is ever
   touched: a per-channel token bucket (`allowConnectorCall`, sized by the
   connector's own declared `RateLimit()`) and a per-platform circuit breaker
   inside the shared outbound helper `doConnectorRequest` (opens after 5
   consecutive failures, cools down 30s, then lets one trial call through). A
   budget-exhausted or breaker-open call leaves the job `Queued` for the next
   tick rather than failing it.
5. **Log and retry**. Every attempt writes a `pim_publish_log` row
   (`external_id` on success, `error_message`/`error_code` on failure). A
   real failure increments `pim_publish_queue.retry_count`; a rate-limit/
   breaker condition (`CONN-0225`) does not — it's treated as "try again next
   tick," not a failed attempt.

This is the pipeline behind the **Channel Publishing** section of an item's
detail panel in the **PIM Workbench** (`renderPIMDetailPanel` — PIM →
Workbench → select an item): a Channel dropdown plus **Preview** and
**Publish** buttons. Preview calls `GET /api/v1/pim/publish-preview`,
Publish calls `POST /api/v1/pim/publish`, and the item's publish history
underneath reads from `GET /api/v1/pim/publish-log`.

## Credential storage

Every connector's credentials (an access token, a shop domain, a store
hash — whatever fields that platform needs) are encrypted at rest with
AES-256-GCM (`encryptChannelCredential`) and can only be written by an
HR/Admin session (`engines.IsSuperAdmin`). Two save endpoints exist,
depending on which registry the platform lives in:

- `POST /api/v1/pim/channels/{code}/credentials` — Shopify, BigCommerce,
  Magento/Adobe Commerce.
- `POST /api/v1/marketplace/channels/{channel}/credentials` — Amazon,
  Flipkart, WooCommerce, and every private-contract channel. This path
  additionally runs the connector's own `ValidateCredentials` check before
  saving, so a channel missing a required field is rejected at save time
  instead of failing on the first real publish.

Both routes read back through the same `getChannelCredential`/
`LoadConnectorCredential` accessor a connector call uses, so there is one
credential store behind either save path, not two.

**Shopify has a screen.** To connect a Shopify channel:

1. Open Setup ▸ PIM ▸ **Channel** and click **+ New** (Platform **Shopify**,
   Channel Type **Website**, Status **Active**), then save.
2. Click the **Shopify** button on the channel's row. The channel's Shopify
   page opens.
3. Under **1. Connect**, enter the shop address, the admin API access token
   and the webhook secret, then click **Save**. Click **Test connection** to
   check them.

That page saves into the same credential store as the two routes above. See
the [Shopify](shopify.md) handbook and Admin Guide §B.3.20 for the whole
page.

> [!WARNING]
> **Every other channel still has no credentials screen** (checked by a
> search of `public/`, 2026-10-24). No screen calls either credentials
> endpoint. **Settings → Configuration → Integrations** covers only Pine Labs
> terminals and Unicommerce. So BigCommerce, Magento, Amazon, Flipkart,
> WooCommerce and every private-contract channel still need an admin or
> integrator to set the `access_token`/`store_hash`/etc. with a direct
> authenticated API call — see `docs/operations/connector-live-verification.md`
> for the procedure. The same applies to `POST /api/v1/pim/channels/{code}/pull-state`
> (reads a product's live state back from the platform to detect drift):
> real and tested, but nothing in the app triggers it.

## Shopify

Uses the Admin **GraphQL** API (`productSet` mutation), not the legacy REST
product endpoints. Credential fields: `shop_domain` (e.g.
`mystore.myshopify.com`) and `access_token` (a private/custom-app Admin API
token — there is no OAuth authorize-redirect flow, since this ERP runs its
own store rather than being distributed to other merchants). Media upload is
a real 3-step staged-upload flow (Shopify does not accept inline binary in
GraphQL): request a signed target per image, `PUT` the bytes, then attach
the staged resource to the product — a media failure logs but does not fail
the publish, since the product itself already saved. `RateLimit()` returns a
conservative static floor (20/minute); the live GraphQL cost/throttle status
is parsed and logged on every call for visibility, though the bucket itself
does not yet adapt to it.

Products go out from the channel's **Shopify page** (Stage 99,
`PublishToShopify` in `engines/shopify_sync.go`), by **design**: a design
becomes one Shopify product with its sizes / colours as real Shopify options
and variants (SKU, barcode, price, MRP as the compare-at price, weight). An
Item in no design goes as a product of its own. Publishing again updates the
same product through the links kept in `shopify_links` — never a duplicate;
an inactive Item drops out of its product and an inactive design is
archived. Pictures go up with the first publish only: the design's, then
each variant's own main picture, attached to that variant. **Link existing
Shopify products** links a shop that already sells the Items, by SKU, else
barcode. The whole page: the [Shopify](shopify.md) handbook and Admin Guide
§B.3.20.

The PIM screen's item-level **Publish** on a Shopify channel takes the same
route: the queue worker publishes the Item's design (all its variants), or
the Item alone if it is in no design, through `PublishToShopify`, so the
product is linked and its price and stock stay in step. The publish log
records the linked Shopify product. PIM's channel attribute mappings
(metafields, tags, product type) are not sent on this route - the Shopify
page's publish sends title, description, brand, HSN, options, variants and
pictures.

## BigCommerce

Uses the REST v3 Catalog API. Credential fields: `access_token` and
`store_hash` (from the store's admin URL). Image upload is a single direct
multipart `POST` — no staged-upload dance the way Shopify needs. BigCommerce
order intake (`ImportBigCommerceOrder`) reads a webhook's bare order id back
over REST v2 (BigCommerce's webhook body carries no order content, unlike
Shopify's), and native webhook signatures are verified as hex HMAC-SHA256
(`VerifyBigCommerceWebhook`) — subscribing to BigCommerce's own webhook API
is a one-time setup action against BigCommerce itself, not something this
connector automates. `RateLimit()` is 100 requests/30s, a safe floor under
even BigCommerce's lowest documented plan tier.

## Magento / Adobe Commerce

One implementation covers both editions (Adobe Commerce is Magento
underneath), differing only in `auth_mode` (`"OpenSource"` or
`"AdobeCommerce"`). Credential fields: `base_url` (host only, no scheme),
`access_token` (a Magento Integration token, or an already-issued Adobe IMS
token — this connector does not implement IMS's own OAuth token-refresh
flow, so the token is expected to already be valid), `auth_mode`, and
optional `store_view_code` (defaults to `"default"`). Media is base64-
encoded inline in the JSON body, unlike either of the other two. Because
Magento Open Source has no native webhooks, `StartMagentoPollWorker` polls
every `auth_mode: OpenSource` channel's `/orders` endpoint on an interval and
imports whatever changed since the last poll (idempotent on `increment_id`);
Adobe Commerce channels are excluded from polling since they get real
webhooks instead. `RateLimit()` is a generic 30/minute floor — Magento does
not document a fixed cost-based budget the way Shopify/BigCommerce do.

## Amazon (Selling Partner API)

Registered through the omnichannel SDK (`amazonSPConnector`), so it also
pulls orders and pushes inventory/status, not just catalogue. Credential
fields: `seller_id`, `marketplace_id`, and either a static `access_token` or
a `refresh_token` + `lwa_client_id` + `lwa_client_secret` triple (the
connector performs the LWA refresh-token exchange itself when no static
token is given). `PullOrders` filters out `Canceled`/`Pending`/
`Unfulfillable` orders before they ever reach the ERP, so a cancelled Amazon
order can't be imported and picked. `RateLimit()` is a strict 5/second,
reflecting Amazon's own documented SP-API throttling.

## Flipkart

Also an omnichannel SDK connector (`flipkartConnector`). Credential fields:
either a static `access_token`, or `app_id` + `app_secret` (the connector
performs the client-credentials OAuth exchange itself). Optional `location_id`
scopes order pulls and inventory pushes to one fulfillment location; optional
`product_id` is required for `PublishProduct`. Order pull reads Flipkart's
shipment-filter API (pre-dispatch states only) rather than a generic orders
endpoint. `RateLimit()` is 20/minute.

## Private-contract channels (Myntra, Meesho, Ajio, Nykaa, Blinkit, Zepto, Swiggy Instamart) and WooCommerce

These platforms' real APIs are negotiated per-integration rather than
public, so `partnerRESTConnector` is one generic implementation whose four
operation paths are supplied as credential fields rather than hard-coded:
`base_url`, `access_token`, and `orders_path`/`inventory_path`/
`catalogue_path`/`status_path` — all four are required at save time
(`ValidateCredentials` rejects a channel missing any of them), since there
is no fallback default the way Magento's `store_view_code` has one. Myntra/
Meesho/Ajio/Nykaa register as `kind: marketplace`; Blinkit/Zepto/Swiggy
Instamart register as `kind: quick_commerce` (additionally
`RequiresLocation`/`NoSplit`, since a quick-commerce order fulfills from one
dark store, not split across locations). `RateLimit()` is a shared 30/minute
floor across all seven.

WooCommerce (`wooCommerceConnector`) is the one connector here with a truly
public, self-hosted API — REST v3 at `/wp-json/wc/v3`, Basic-auth credential
fields `consumer_key`/`consumer_secret` — registered as `kind: webstore`
rather than `marketplace`. `RateLimit()` is 100/minute.

## Discounts on pulled orders (346.7)

Each order line keeps what the channel took off it and which kind of discount
it was, so the OMS bill and the reports split it like a till bill. In the
normalised JSON a private-contract channel sends:

- a line's `unit_price` is what the buyer pays for one unit, after the line's
  discount;
- `discount` is what came off the whole line, `discount_type` names it
  (`offer_item`, `offer_bill`, `coupon`, `voucher`, `manual_item`,
  `manual_bill`; empty means the channel's offer) and `offer_name` is its label;
- on the order, `coupon_code` is the code the buyer typed and `order_discount`
  is a discount on the whole order that the line prices do not carry yet. The
  import spreads it over the lines by value and lowers their unit prices.

An untyped discount is a coupon when a code was typed, else an offer. Loyalty
and return redemption are payments, so a channel cannot send them as a
discount. Shopify reads each line's discount allocations, so a code on the
whole order is taken off the line prices too. A code that is one of the ERP's
vouchers counts as a voucher. WooCommerce takes a line's subtotal less its
total as the coupon's. BigCommerce reads `applied_discounts`, and Magento reads
`discount_amount` with `coupon_code`.

## Operating channels day to day: the OMS Workbench

> [!WHAT]
> **OMS → Orders** is where you watch each channel connector's health once
> credentials exist, and fix unmapped SKUs.

> [!WHY]
> The Channel connectors panel shows last sync status, lag, 24-hour failures
> and open SKU-mapping exceptions. An unmapped SKU stops an inbound order from
> resolving until you map it.

> [!USECASE]
> An order from a channel names a SKU with no ERP item. It appears under
> **Unmapped SKU exceptions**, you map it to a SKU, and the exception is
> resolved.

> [!HOW]

1. Open **OMS → Orders** and read the **Channel connectors** panel: last sync,
   lag and failures for each channel.
2. Click **Pull orders** or **Push ATS** on a channel's row to sync it now.
3. In **Unmapped SKU exceptions**, map each channel SKU to an ERP item.

**OMS → Orders** (`renderOMSWorkbenchView`) is where a connector's
ongoing health is watched and acted on, once credentials exist:

- **Channel connectors** panel — one row per configured channel, reading
  `GET /api/v1/marketplace/connectors/health`: last sync status/time, sync
  lag, 24-hour failure count, and open SKU-mapping exceptions. A
  **Pull orders** button appears for a channel whose connector declares
  `PullOrders`; a **Push ATS** button appears for one declaring
  `PushInventory` — both call
  `POST /api/v1/marketplace/channels/{channel}/pull-orders` and
  `POST /api/v1/marketplace/channels/{channel}/sync-inventory`, respectively.
- **Unmapped SKU exceptions** panel — a channel SKU an inbound order
  referenced with no ERP item mapped to it yet; map it to a SKU (and
  optionally an external product id / location) via
  `POST /api/v1/marketplace/sku-mappings`, resolving the exception.

## Every channel on one page, and each SKU's stock switch (405.4, 405.5)

> [!WHAT]
> **OMS → Channels** (`CHN`) shows each active channel's state, listed stock,
> sales and issues on one row. **OMS → Online selling** (`ONL`) shows each SKU
> against each channel, with a switch that sends or keeps back its stock.

> [!WHY]
> With many channels and many SKUs, you need one place to see which channel
> is behind and one switch to stop a SKU's stock reaching a channel, without
> opening each connector.

> [!USECASE]
> A SKU is kept for the shop counter. Turn its stock off on Amazon: the ERP
> stops sending it, Amazon keeps the last number, and orders still come in.
> Later, turn it on and the next sync sends the stock.

> [!HOW]

1. Open **OMS → Channels**. Read **State** and **Issues** on each row. Click
   **Check difference** to compare the ERP's stock with the channel's.
2. Open **OMS → Online selling**. Search a SKU, or narrow by channel or
   **Stock** (On, Off, With error, Never sent).
3. As an administrator, click a cell's switch, or tick SKUs and click
   **Turn on** / **Turn off**. With nothing ticked, the buttons act on every
   SKU the filters match, after you confirm the count.
4. For thousands of SKUs, click **Sheet**, download the **Template**, fill
   `sku,channel,stock` with `on` or `off`, and upload it. The sheet is
   checked first. A sheet with any wrong line applies nothing.

- One switch per SKU and channel, stored on the SKU mapping, the Shopify
  link and the listing. Any one off keeps the stock back. Turning on sets
  all three on.
- The difference check reads Shopify live. Other channels are compared with
  the stock last sent, or the last stock sheet. Switched-off SKUs are not
  checked.
- Every switch is audited as `ONLINE_STOCK_SYNC` (see the audit trail,
  **Reports → Admin → Audit trail**).
- APIs: `GET /api/v1/oms/online-selling`, `POST /api/v1/oms/online-selling/stock-sync`,
  `POST /api/v1/oms/online-selling/csv` (the body is the sheet itself, `Content-Type: text/csv`;
  `?dry_run=1` checks only),
  `GET /api/v1/oms/channels-dashboard`, `GET /api/v1/oms/channels-dashboard/{channel}/drift`.
- Errors: `INTEGR-4810` to `INTEGR-4815`.

## The 26.4.8 error dictionary

Before this dictionary existed, every connector failure that wasn't a
missing-credential (`CONN-0224`) collapsed into the same generic
`CONN-0226` ("Channel publish failed"). `classifyConnectorError`
(`engines/connector.go`) now matches the platform's own error wording —
Shopify's GraphQL `userErrors`/top-level `errors[]` messages, BigCommerce's
error `title`, Magento's error `message` — against a fixed, ordered list of
substrings, case-insensitive, first match wins:

| Platform wording contains | Code | Meaning |
|---|---|---|
| "already been taken" | `CONN-0228` | Duplicate SKU on channel |
| "already exists" | `CONN-0228` | Duplicate SKU on channel |
| "duplicate" | `CONN-0228` | Duplicate SKU on channel |
| "can't be blank" | `CONN-0227` | Channel field mapping missing |
| "cannot be blank" | `CONN-0227` | Channel field mapping missing |
| "must not be blank" | `CONN-0227` | Channel field mapping missing |
| "is required" | `CONN-0227` | Channel field mapping missing |
| "rate limit" | `CONN-0225` | Channel API rate limited |
| "throttle" | `CONN-0225` | Channel API rate limited |
| "too many requests" | `CONN-0225` | Channel API rate limited |
| *(no match)* | `CONN-0226` | Channel publish failed (unchanged fallback) |

Two things worth knowing about this table: order matters (a specific
duplicate/blank-field pattern is checked before the generic throttle
catch-all, so a message combining both classifies as the more specific
one), and `CONN-0227`'s catalog description ("Channel field mapping
missing") originally meant *this ERP's own* field-map configuration — the
dictionary now also routes a platform's own "this field is required"
rejection there too, since it's the same practical symptom (a required
value never reached the platform) even though the cause can now be either
side. `CONN-0225` is also raised directly, with no message matching needed,
whenever the outbound rate limiter or circuit breaker itself blocks a call
before it's even attempted (`engines/connector_http.go`). Omnichannel SDK
connectors (Amazon/Flipkart/partner channels/WooCommerce) additionally map a
`401`/`403` HTTP status to `CONN-0224` and `429` to `CONN-0225` directly by
status code, before falling through to the same wording-based table
(`DefaultConnectorErrorCode`).

Every catalog code's own user-facing text (from
`internal/server/error_catalog_generated.go`):

| Code | Scenario | User-facing message |
|---|---|---|
| `CONN-0224` | Live connector credentials missing | "Channel credentials are missing. Please configure credentials before publishing." |
| `CONN-0225` | Channel API rate limited | "Channel is rate limiting requests. Publishing will retry automatically." |
| `CONN-0226` | Channel publish failed | "Product could not be published to {channel}. Please review the error details." |
| `CONN-0227` | Channel field mapping missing | "Channel field mapping is missing for required field {field name}." |
| `CONN-0228` | Duplicate SKU on channel | "SKU already exists on the selected channel. Please map to existing listing or change SKU." |

## Troubleshooting

**Publish is refused before it even queues, listing missing fields.** That's
`CheckPublishReadiness` — the item isn't 100% complete for the channel's
default locale, its category has no `ChannelCategoryMap` row for this
channel, or it fails a configured `ChannelValidationRule`. Fix the listed
field(s)/mapping and retry; nothing was queued, so there's no job to retry.

**A publish job sits `Queued` and never moves.** Either the per-channel
outbound budget is exhausted for this tick (`allowConnectorCall`) or that
platform's circuit breaker is open after repeated failures — both are
designed to leave the job `Queued`, not `Failed`, and clear on their own
(the token bucket refills every window; the breaker retries after a 30s
cooldown). Check `pim_publish_log` for the most recent attempt's
`error_code`; a stream of `CONN-0225` entries confirms this rather than a
stuck worker.

**`CONN-0224` — "Channel credentials are missing."** The channel has no
credentials saved, or a required field is blank. For Shopify, fill in
**1. Connect** on the channel's Shopify page (Setup ▸ PIM ▸ **Channel** →
**Shopify** button) and click **Test connection**. For any other channel this
still has to be set with a direct API call — see
`docs/operations/connector-live-verification.md` for field names per
platform.

**`CONN-0228` — a SKU "already exists" on the channel.** The platform
already has a product for this SKU/handle from an earlier manual listing or
an earlier publish attempt under a different flow. Map to the existing
listing on the platform side, or change the SKU, before retrying.

**A Shopify/BigCommerce/Magento product published but has no image.** Media
upload failures are logged but deliberately non-fatal — the product record
itself is the primary outcome. Check the server log for the platform's own
media-rejection message (wrong MIME type, file too large) rather than
assuming the whole publish failed.

**An Amazon/Flipkart/marketplace order never showed up in OMS → Orders.**
Confirm the channel's connector declares `PullOrders` (its connector health
row only shows a **Pull orders** button when it does). An active channel is
also pulled on its own every sync interval (the channel's **Sync Interval
(Minutes)**), so check its last sync run before pulling by hand.

**A marketplace order is stuck as an "Unmapped SKU exception."** The
channel's SKU on the order has no `ChannelSKUMapping` to an ERP item yet.
Map it from the exceptions panel; the next pull or sync resolves it.

## What is not here yet

**Configuring a non-Shopify connector's credentials, and reading back a
product's live drift state, are both real, tested server actions with no app
screen.** Shopify's credentials are set on its own page (see above).
Everything downstream of "credentials already exist" — readiness, queue,
worker, connector call, retry, the OMS health/exceptions panels — is fully
wired and usable from the app. Getting any other channel from zero to its
first real publish still needs an admin or integrator to call
`POST /api/v1/pim/channels/{code}/credentials` (or the `/marketplace/`
equivalent) directly. Building a screen for this — even reusing the
existing **Settings → Configuration → Integrations** pattern already used for Pine
Labs and Unicommerce — is the natural next step, flagged in
`docs/micro_checklist.md`.

Magento/Adobe Commerce's own IMS OAuth token refresh and a fully adaptive
(rather than static-floor) rate budget for Shopify are both stated,
deliberate scope cuts in the connector code itself, not gaps found during
this pass.

See also [Courier Integrations](courier-integrations.md) for the shipping
side of a channel order once it's in the ERP.
