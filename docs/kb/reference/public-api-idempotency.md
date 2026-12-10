---
title: Retrying safely (idempotency)
section: Reference
order: 41
summary: Why every mutating call needs an Idempotency-Key, and exactly what the server does with it.
audience: integrator
public: true
last_verified: 2026-12-09
doc_id: DOC-B6C3A9EEF5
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
topic_type: reference
module: platform
task: Retrying safely (idempotency)
prerequisites: Signed-in account with permission for the described task; observe the article prerequisites
---

# Retrying safely (idempotency)

A network timeout does not tell you whether the request arrived. Retrying
without protection is how one customer order becomes two. Every mutating public
endpoint therefore **requires** an `Idempotency-Key` header - it is not
optional, and a request without one is refused before anything happens. This is
enforced generically, for every method other than `GET`, by the same public API
middleware every call already passes through - not per-endpoint, so it applies
automatically the moment a mutating endpoint ships.

> [!NOTE]
> Most of the public API v1 is read-only (`GET`). The calls that change data,
> such as `POST /api/public/v1/actions/{module}/{action}`, follow this
> contract. The example below is illustrative, with a placeholder path.

## Choosing a key

Generate a fresh unique value per logical operation - a UUID is ideal. Reuse the
**same** key for every retry of that operation, and never for a different one.

```
POST <mutating-endpoint> HTTP/1.1
Authorization: Bearer erp_v1_...
X-Tenant-ID: your-tenant
Idempotency-Key: 6f1c9c8e-9f7a-4a1c-9a3e-2b6c1f0d5e44
Content-Type: application/json

{"channel_order_id":"AMZ-1001", "lines":[...]}
```

## What the server does

| Situation | Response |
|---|---|
| First request with this key | Runs normally |
| Identical retry, first attempt finished | Replays the stored response, with `Idempotency-Replayed: true` |
| Identical retry, first attempt still running | `409` with `Retry-After` - wait and retry |
| Identical retry sent with a **rotated** key | Same as with the old key: the stored response, or `409` while it runs |
| Identical retry, the server stopped while the first attempt ran | `409`, outcome unknown - look the record up, then send it with a **new** key |
| Same key, **different** request body | `409` - this is a client bug, not a retry |
| First attempt returned `5xx` | The key is released; your retry is a genuine second attempt |

A server error is never cached. If the server failed, you are entitled to try
again and get a real answer.

A key belongs to your integration, not to one API key: after you rotate an API
key, a retry with the new one still finds the first attempt. If the server
stopped while your first attempt was running (no request runs longer than a
minute), the server cannot know whether it took effect, so it never runs it
again by itself: check whether the record exists, then retry with a new key if
it does not.

> [!NOTE]
> Keys expire after the tenant's configured retention window (24 hours by
> default). After that the same key value is treated as a brand new request, so
> do not rely on a key from last week to deduplicate today's call.

## Practical advice

- Derive the key from your own order identifier, not from a timestamp. Then a
  crash-and-restart retry naturally reuses the same key.
- Store the key alongside your record of the operation, so a retry after a
  process restart can find it.
- Do not include the key in a hash of the request. The server already compares
  the request itself, and a key that changes with the body defeats the purpose.
