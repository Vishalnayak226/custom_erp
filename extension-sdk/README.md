---
doc_id: DOC-4B048A58A0
title: Extension SDK — Custom Development Contract
type: reference
status: draft
owner: engineering-owner
approvers: [documentation-maintainer, engineering-owner]
audience: [maintainers, engineering-owner]
applies_to: source documentation; scoped release acceptance required
authority: source
confidentiality: internal
last_verified: 2026-09-09
review_by: 2026-10-09
supersedes: none
superseded_by: none
verification_scope: metadata and lifecycle classification; domain acceptance pending
---

# Extension SDK — Custom Development Contract

This directory is the **entire** contract a hired 3rd-party developer or
outside agency needs to build a custom extension for one client's instance
of this ERP. It contains no core source code, no other client's data, and no
credentials beyond what a specific engagement issues.

**Before a real handoff**: copy this directory out into its own separate git
repository (it has zero dependency on anything else in this codebase) and
hand *that* to the developer, plus a scoped extension token (see below) and
a webhook URL for their own server. Do not give a 3rd-party developer access
to this repository.

## How it works

1. An admin registers a **hook**: `POST /api/v1/admin/extension/hooks`
   `{"hook_point": "document.before_save", "doctype": "PurchaseOrder", "target_url": "https://developer-server/hook", "timeout_ms": 3000}`.
   The response includes a `secret` — shown once, never retrievable again.
   Give this secret to the developer along with their own endpoint URL (they
   already have that part, obviously — it's their server).
2. Whenever a document of that doctype is about to be saved (or has just
   been saved, for `after_save`), this ERP calls the developer's
   `target_url` with a signed JSON payload (see below).
3. If the developer's endpoint needs to read anything else back from the
   ERP (e.g. related records), an admin issues them a **scoped token**:
   `POST /api/v1/admin/extension/token` `{"scope_doctype": "PurchaseOrder", "ttl_minutes": 60}`.
   That token authenticates `GET /api/v1/doc/{doctype}` requests for
   **exactly** the doctype it was scoped to, for **exactly** that tenant,
   **read-only** — nothing else. It is not a login, has no role, and cannot
   be used for any other endpoint.

## Hook points

| hook_point | When | If your endpoint fails or times out |
|---|---|---|
| `document.before_save` | Just before a document is written | **The save is blocked.** Your endpoint is in the critical path — a validation or pricing hook that doesn't run must not let an unreviewed value through. |
| `document.after_save` | Just after a document is written | Logged, save already committed. Your endpoint cannot roll anything back — use this for notifications/sync, not validation. |

## Request your endpoint receives

```json
{
  "hook_point": "document.before_save",
  "doctype": "PurchaseOrder",
  "document_id": "PO-2026-0001",
  "tenant_id": "acme-corp",
  "actor": "u-1042",
  "data": { "...": "the full document payload being saved" }
}
```

`actor` is who the save acts for: the signed-in user's id, or
`system:<worker>` for background work. It sits inside the signed body, so you
can trust it once the signature checks out.

Headers:
- `Content-Type: application/json`
- `X-Signature: sha256=<hex hmac>` — HMAC-SHA256 of the raw request body,
  keyed with the `secret` you were given when the hook was registered.
  **Verify this before trusting the payload** — see the example below.

## Verifying the signature (any language)

```
expected = hex(hmac_sha256(secret, raw_request_body))
if expected != request.headers["X-Signature"].replace("sha256=", ""):
    reject as unauthenticated
```

## What your endpoint should return

- `before_save`: any `2xx` status allows the save to proceed. Any other
  status (or a timeout, or no response) **blocks it** — the caller gets a
  `502` with your rejection surfaced as the error.
- `after_save`: your response is logged but otherwise ignored. Respond
  `2xx` quickly; there is no retry.

## What you will never receive

- This repository's source code.
- Any other client/tenant's data, token, or webhook secret.
- A full user session token (your token has no `role`, cannot log in
  anywhere in the UI, and works on exactly one doctype, read-only).
- Write access via the scoped token — if your extension needs to write
  data back, that happens through your own hook response contract with the
  admin who commissioned the work, not through the scoped token.

## Calling back into the API with your scoped token

```
GET /api/v1/doc/PurchaseOrder
Authorization: Bearer <the token from POST /api/v1/admin/extension/token>
```

Any other doctype, or any non-GET method, returns `403`.

## Add-ons: the partner starter kit (370.17)

An **add-on** is a partner's app installed on a client's ERP from a manifest,
with its own API key that reaches only what the manifest asks for. A client's
admin installs it on **Settings → Add-ons**, and a second admin approves it.
Hooks (above) are for one-off custom work; an add-on is the way to ship the
same app to many clients.

| File | What it is |
|---|---|
| `addon-manifest.schema.json` | The manifest's rules (JSON Schema, draft-07) |
| `addon-manifest.example.json` | A manifest that passes them: start from it |
| `webhook-event.schema.json` | The body of every event delivery, contract version 1 |
| `sample_connector.py` | A receiver that checks the signature, drops repeats, reads the record back and writes its note on a posted GRN |
| `contract_check.py` | Run before every release of your add-on |

The two Python files use the standard library only (Python 3.8+).

### Build against a sandbox, never a live company

1. Ask the ERP's operator for a **sandbox company**. It is a separate client
   with its own expiry, made under Settings → Platform → Clients. It holds no
   client data.
2. Its admin pastes your manifest on **Settings → Add-ons**, clicks
   **Test install** (every problem is listed), then **Send for approval**.
   A second admin approves it in **Approvals**.
3. The admin clicks **Hand over** and sends you the developer link (one use,
   48 hours) and the signing secret. Open the link to get the API key; it is
   shown once.
4. With `ERP_BASE`, `ERP_TENANT` (the sandbox's company code), `ERP_KEY` and
   `WEBHOOK_SECRET` set, start `sample_connector.py` and run
   `python contract_check.py your-manifest.json --connector <your connector URL>`.

The key answers only to the sandbox and only for the modules and stores the
manifest names, at the level it names. `GET /api/public/v1/me` shows exactly
what it reaches, and the contract check fails if that differs from the
manifest. A key never sees another client, and it never changes on the API
access screen: if it leaks, the admin clicks **Revoke** and installs again.

### Shipping a new version

Raise `version` (major.minor.patch) and give the client the new manifest. The
admin's **Test install** shows what changes and marks anything that widens
the key's reach; the same approval applies. A lower version is a rollback; the
same version is refused. Before going to a real client, the client's own admin
installs on their company, never you.

### Compatibility rules

- `manifest_version` is 1. A manifest with a field the server does not know
  is refused, so add a field only when the schema here has it.
- Event deliveries are contract version 1 (`version` in the body and
  `X-Webhook-Version`). Version 1 changes only by adding fields: ignore a field
  you do not know. Removing a field or changing its meaning raises the
  version. Set `requires.event_contract` to the version you read; a server
  that sends an older one refuses the install.
- An event names the record, never its fields. Read the record at
  `payload.record_url` with the key: you then get only the fields the key may
  see, as they are now.
- Check `X-Webhook-Signature-256` (`t=<unix seconds>,v1=<hex>`, HMAC-SHA256 of
  `<t>.<raw body>` keyed with the signing secret) before anything else, and
  refuse a delivery more than five minutes old.
- A retry and a Resend carry the same `id` (also `X-Webhook-Event-Id`): handle
  each id once. Answer 2xx quickly; any other answer is retried with backoff.
- While the add-on is paused, no events are sent. When it resumes, read what
  changed from the records.

### Writing back to a record (370.20)

An add-on never changes the client's record. It writes its own **note** on it,
which the record's screen shows under the placement title from the manifest
(`placements`). The first such add-on is a packaging check on a goods receipt:
on `procurement.GRN.updated` with status `Posted`, it inspects the receipt and
writes its answer.

```
PUT /api/public/v1/addon-notes/GRN/<id>
Idempotency-Key: note-<event id>
{"status": "Passed", "summary": "Cartons sealed, no damage",
 "url": "https://partner.example/inspections/1", "event_id": "<event id>"}
```

- `status` is Pending, Passed or Failed; `summary` is at most 200 characters;
  `url`, if sent, is an https link. Anything else is `APIKEY-0523`.
- The key needs only read access to the document type; the record must be one
  its owner can read. The add-on must be active and its manifest must place it
  on that type, or the answer is `APIKEY-0522`.
- One note per add-on per record: writing again replaces it, so a replayed
  delivery leaves one note. Build the Idempotency-Key from the event id.
- Receiving never waits for you: the event leaves after the GRN has posted.
  If your service is down, the delivery is retried with backoff.
- A paused add-on's note stays on the screen and it cannot write; a revoked
  add-on's note leaves the screen and stays in its export.

`engines/addons_sdk_test.go` holds the two schemas to the server's own types
and payloads, so the schemas here are what the server checks and sends.
