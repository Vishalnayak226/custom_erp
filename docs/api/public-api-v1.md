---
doc_id: DOC-B6C9226874
title: Public API v1 Contract
type: reference
status: draft
owner: product-owner
approvers: [documentation-maintainer, product-owner]
audience: [maintainers, product-owner]
applies_to: source documentation; scoped release acceptance required
authority: proposed-design
confidentiality: internal
last_verified: 2026-11-16
review_by: 2027-02-14
supersedes: none
superseded_by: none
verification_scope: metadata and lifecycle classification; domain acceptance pending
---

# Public API v1 Contract

Status: **open; module keys read and write since ask 224 (2026-11-16).** Originally read-only (Stage 38, 2026-08-12). This document is the compatibility policy
required by 38.1. The credential lifecycle (38.2), the safety spine (38.3 rate limits and quotas,
38.5 idempotency, 38.9 traffic log) and the first four read-only endpoints are built; the machine
contract is generated to [`openapi_public_v1.json`](generated/public-v1.json) by 38.8.

Write endpoints arrived with module keys (ask 224), on the idempotency spine that was already in
place under the same middleware.

## Boundary

- Public endpoints will live only under `/api/public/v1/`. Existing `/api/v1/` routes remain the
  private application API and are not made public by this work.
- Every endpoint is curated and registered deliberately. The internal route count is not an API
  surface. **Changed by ask 224 (owner decisions D1-D14 of
  [the API access plan](../product/api-access-all-modules-plan-2026-11-15.md), approved 2026-11-16):**
  a *module key* reaches every document type its modules cover through one records route, each
  type classed read-write, read-only or never (`engines/api_access_doctypes.go`).
- An integration authenticates with an opaque API key and never submits a username/password or
  borrows a browser JWT. A new key (`erp_v2_<company>_...`) carries its company code; an old
  `erp_v1_...` key sends `X-Tenant-ID`.
- A module key acts as its **owner**: every call runs with the owner's role, stores and field
  rules, capped by the modules (View or Change) and document types ticked on the key. An inactive
  owner stops the key. Old scoped keys authorize only their explicit scopes, as before. There is
  no wildcard or implicit Super Admin scope.

The first scope catalog is:

| Scope | Intended stable surface |
|---|---|
| `items:read` | Curated item identity and sellable product data |
| `inventory:read` | Availability reads, with tenant/location boundaries |
| `orders:read` | Curated sales-order status and detail reads |
| `orders:write` | Idempotent order creation/mutation once 38.5 exists |
| `pim:read` | Product content, groups and readiness reads |
| `pim:write` | Explicit PIM mutations once idempotency is available |
| `webhooks:manage` | Public webhook-subscription lifecycle once 38.4 exists |
| `notifications:write` | A notification provider's delivery receipts (Stage 73.2.13) |

These names are defined in `engines/public_api_credentials.go`; issuing an unknown or empty scope is
rejected. Defining a scope does **not** mean its endpoint has shipped.

## Compatibility policy

Within `v1`:

1. Existing fields and successful response meanings are not removed or renamed.
2. New optional response fields may be added. Clients must ignore fields they do not understand.
3. New required request fields, enum changes that invalidate an accepted value, and semantic changes
   require a new API version or an announced deprecation/migration window.
4. Timestamps are RFC3339 UTC. Identifiers are opaque strings even when a current implementation
   happens to use a UUID or business code.
5. Mutating endpoints must require an idempotency key before they can join the public surface (38.5).
6. Errors use the platform error envelope and correlation ID; authentication failures never reveal
   whether a key prefix, tenant, revoked key or expired key was the part that matched.

## Credential lifecycle now available to administrators

After `db/migrations/migrations_stage38_2_api_credentials.sql` is applied, Super Admin human sessions can call:

| Method | Private administration endpoint | Purpose |
|---|---|---|
| `POST` | `/api/v1/admin/api-credentials` | Issue a scoped key; plaintext is returned once |
| `GET` | `/api/v1/admin/api-credentials` | List metadata and the supported scope catalog, never hashes/secrets |
| `POST` | `/api/v1/admin/api-credentials/{id}/rotate` | Atomically issue a replacement and revoke the old key |
| `DELETE` | `/api/v1/admin/api-credentials/{id}` | Revoke immediately |

Only a SHA-256 digest of 256-bit random key material is stored. Issuance, rotation and revocation are
written to the existing audit log.

Stage 38.3/38.8/38.9 add three more, on the same Super Admin gate:

| Method | Private administration endpoint | Purpose |
|---|---|---|
| `PUT` | `/api/v1/admin/api-credentials/{id}/limits` | Pin one key's per-minute and per-day budgets; `null` clears an override |
| `GET` | `/api/v1/admin/api-credentials/{id}/traffic` | Recent calls for one key, plus its effective limits |
| `GET` | `/api/v1/admin/api-traffic` | Recent calls across every key |
| `GET` | `/api/v1/admin/public-api/openapi.json` | The generated OpenAPI document |

An integration key can never read or change its own limits - that is why these are on the private
surface rather than the public one.

## Endpoints available now

| Method | Endpoint | Scope | Returns |
|---|---|---|---|
| `GET` | `/api/public/v1/items` | `items:read` | Paged product list, `updated_since` for incremental polling |
| `GET` | `/api/public/v1/items/{code}` | `items:read` | One product |
| `GET` | `/api/public/v1/inventory?sku=` | `inventory:read` | Available-to-sell per location |
| `GET` | `/api/public/v1/orders/{id}/status` | `orders:read` | Order status, per-line status, shipments |
| `POST` | `/api/public/v1/notifications/{id}/delivery-status` | `notifications:write` | Records `delivered` or `failed` for a notification; `{id}` is the `delivery_id` the webhook carried. Delivered is final; repeating the same status is a no-op. |
| `POST` | `/api/public/v1/oauth/token` | none (client authentication) | OAuth2 client_credentials grant for an `oauth_client` credential (Stage 38.2d): client ID + secret by HTTP Basic or form body, `grant_type=client_credentials`, optional space-separated `scope`, `X-Tenant-ID`. Returns `{access_token, token_type: "Bearer", expires_in, scope}`; a token lives 15 minutes and never outlives its client. Errors use RFC 6749 codes (`invalid_client`, `invalid_scope`, `unsupported_grant_type`). |

Each response is a **curated projection**, not a document dump: the generic internal document API
returns every stored field, so publishing that shape would turn every future internal field into an
accidental public contract. The item projection carries no cost, margin or supplier data, and the
inventory projection publishes availability without the held-back buckets behind it.

## Module-key endpoints (ask 224)

All under `/api/public/v1`, all through the same middleware (authenticate, module ceiling, rate
limit, idempotency, traffic log):

| Method | Endpoint | Needs | Returns |
|---|---|---|---|
| `GET` | `/me` | any key | `{name, key_prefix, auth_mode, status, owner{id,name,active}, modules, doctypes, can_approve, stores, expires_at, limits}` |
| `GET` | `/records/{doctype}` | View | List, as a JSON array (`X-Total-Count` gives the total); filters by field, `q`, `sort`, `limit`, `offset`; `changed_since` (RFC3339) with `cursor` from `X-Next-Cursor` |
| `GET` | `/records/{doctype}/schema` | View | `{doctype, class, module, fields[{fieldname,label,type,required,options,read_only,max_length}]}` |
| `GET` | `/records/{doctype}/{id}` | View | One record |
| `POST`, `PUT`, `DELETE` | `/records/{doctype}[/{id}]` | Change | Create, change or delete a draft, as the owner |
| `POST` | `/records/{doctype}/{id}/submit`, `/cancel` | Change | Moves the record on |
| `POST` | `/records/{doctype}/{id}/approve`, `/reject` | Change + *Can approve* | Approval step |
| `GET` | `/actions`, `POST /actions/{module}/{action}` | per action | Reviewed list of screen actions a key may run |
| `GET` | `/reports`, `/reports/{id}?format=json\|csv` | View | Reports in the key's modules, through the report catalogue. A run that passes the 55 s request limit answers 504 `GLOBAL-0308`: narrow the filters |
| `GET` | `/docs/{token}` | none (link) | A key's OpenAPI spec for a shared docs link; no secret. `?format=pdf` gives the same docs as a PDF, `&module=<key>` one module |
| `POST` | `/developer-links/{token}/claim` | none (link) | A developer link's key, once; never stored |

The screen side is under `/api/v1/api-access/*` (capability `api.share`; Admin always passes; a
holder acts on their own keys only): modules, keys (list, create, get, modules, rotate with
overlap, revoke, take-over, limits), activity, share-docs, `openapi.json`, `postman.json`,
webhooks with deliveries and resend, attention and fix. Refusals are APIKEY-0501 to APIKEY-0514
in the error catalogue; each carries `fix` and `docs_url`.

## Request and response conventions

Every request carries:

| Header | Required | Meaning |
|---|---|---|
| `Authorization: Bearer erp_v2_...`, `erp_v1_...` or `erp_at_...` | always | An API key, or an OAuth access token from `/oauth/token` (Stage 38.2d). Never a user session token, and never an OAuth client's secret. |
| `X-Tenant-ID` | old keys and OAuth | The tenant the credential belongs to. A new `erp_v2_` key carries it. |
| `Idempotency-Key` | mutating methods | Makes a retry safe. Required, not optional. |

Every response carries `X-Correlation-ID`, plus the budget headers `X-RateLimit-Limit`,
`X-RateLimit-Remaining`, `X-Quota-Limit` and `X-Quota-Remaining` - on success and on rejection alike,
so a client can pace itself instead of discovering its limits by being refused. A `429` also carries
`Retry-After`, and its message distinguishes the per-minute burst limit from the daily quota, because
"wait a second" and "wait until midnight" call for different client behaviour.

Idempotency semantics: the first request with a given key runs; an identical retry replays the
stored response with `Idempotency-Replayed: true`; the same key with a *different* body is a `409`
rather than a replay; a still-running duplicate is a `409` with `Retry-After`. A `5xx` is never
stored, so retrying after a server error is a genuine second attempt. Keys expire after
`platform.public_api_idempotency_retention_hours` (default 24). A key belongs to the integration,
not one credential: a retry sent with a rotated credential finds the first attempt. A duplicate of
a request the server stopped under (still unanswered five minutes after it began) is a `409`
saying the outcome is unknown; it is never run again by itself, so check the record and retry
with a new key (495.19).

Unknown paths under `/api/public/v1/` answer a JSON `404`, never the SPA's HTML.
