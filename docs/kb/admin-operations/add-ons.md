---
title: Add-ons
section: Admin & Operations
order: 50
summary: Install a partner's add-on from its manifest, approve it, hand its key to the partner, and pause, roll back or revoke it.
audience: admin
last_verified: 2026-12-01
screens: [addons]
doc_id: DOC-81D8C1DEFD
type: procedure
status: draft
owner: documentation-maintainer
approvers: [documentation-maintainer, documentation-maintainer]
applies_to: source documentation; scoped release acceptance required
authority: canonical
confidentiality: internal
review_by: 2027-03-01
supersedes: none
superseded_by: none
verification_scope: metadata and lifecycle classification; domain acceptance pending
topic_type: how-to
module: operations
task: Add-ons
prerequisites: Signed-in Admin or Super Admin with the API credentials right; a second admin to approve
---

# Add-ons

**Settings > Add-ons** lists the add-ons this client has. An add-on is a
partner's program that works with your records through its own API key. Its
**manifest**, a JSON file from the partner, says what it needs: the modules it
reads or writes, the events it is sent, and the documents where it shows a
panel. Nothing changes until a second admin approves.

## Install an add-on

1. Click **+ Install add-on**. Paste the manifest or click **Upload**.
2. Click **Test install**. Every problem is listed at once, and nothing is
   made. A sound manifest shows whether it is an install, an upgrade or a
   rollback, and each change of access. **Wider access** marks a change that
   gives the add-on more.
3. Click **Send for approval**. The add-on shows *Waiting for approval*.
4. Another admin approves or rejects it in **Approvals**. The admin who asked
   cannot approve it.

## Hand the key to the partner

On approval the add-on gets its own API key and, when it names events, a
webhook. Open the add-on and click **Hand over**. Send the partner the one-use
developer link (valid 48 hours) and the webhook signing secret. The partner
opens the link to collect the key. You can make a new link until the partner
opens one.

## Pause, roll back, revoke

- **Pause** stops the key and the webhook at once; **Resume** starts both
  again. Events raised while paused are not sent.
- **Roll back to …** asks to go back to the version before. It goes through
  Approvals like an upgrade.
- **Revoke** ends the key and the webhook for good. If the key or the secret
  leaks, revoke the add-on and install it again.
- **Export** saves the add-on's whole record as JSON. It never holds the key or
  the secret.

An add-on's key is changed only here. On **Settings > API access** its modules,
rotation and webhooks are refused with **APIKEY-0521**.

## Errors

| Code | Meaning |
|---|---|
| APIKEY-0519 | The add-on is paused; its key is refused until **Resume**. |
| APIKEY-0520 | The manifest did not pass its check. Fix each problem listed, then **Test install** again. |
| APIKEY-0521 | The change cannot be made now: a request is waiting in Approvals, or the key belongs to an add-on and changes only on **Add-ons**. |

The full manifest reference is in the admin guide, section "Add-ons".
