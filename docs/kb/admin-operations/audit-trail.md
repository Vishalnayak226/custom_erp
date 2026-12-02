---
title: Audit trail
section: Admin & Operations
order: 45
summary: See who created, changed, deleted or restored any record, when, from where, and the old and new values.
audience: admin
last_verified: 2026-12-01
screens: [reports]
doc_id: DOC-BA3A67B5EB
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
task: Audit trail
prerequisites: Signed in as Admin, Administrator or Auditor (the audit log right)
---

# Audit trail

**Reports > Admin > Audit trail** lists every change in your company's
account, newest first. Each record that is created, changed, deleted, restored
or removed for good has a row, and so does each status change, sign-in, print
and report export.

## Find who changed a record

1. Open **Reports > Admin > Audit trail**.
2. Type the record's number in **Record**, for example `PO00012`.
3. Click **Run**. You see the record's whole history, at any date.

## Read a row

- **Who** is the person's user name. *System* is automatic work nobody named.
  *System · shopify_sync* (or another job's name) is a named job. *System ·
  support* is the platform's support team working in your account.
- **From** is the device, when one was recorded, or *Screen*, *Job*,
  *Import*, *Webhook*, *Support* or *System*.
- **Old → new** shows each field that changed, for example `mrp: 100 → 120`.
- **Reason** is the reason typed with the change.
- Click the record to open it.

## Narrow the list

Use **From** and **To**, **Module**, **Record type**, **Action**, **Who** (part
of a user name) and **By** (*Person*, *System* or *Support*). With no date and
no record the last 30 days are shown. **Export** saves the rows as a file.

## What to know

- Each row is written in the same step as the change. A change that fails
  leaves no row; a change that is saved always has one.
- Rows cannot be edited and are kept at least 8 years.
- Rows older than a year are moved to a compressed, encrypted archive to
  save space. They still show here: set **From** and **To** to the dates you
  want, a month or less at a time. If an archived part fails its check, the
  report says so and shows nothing rather than a trail with a gap.
- The system's own bookkeeping (report runs, a notification's delivery, stock
  ledger lines, channel sync runs) is not listed.
- Only Admin, Administrator and Auditor see the report; an Auditor sees the
  old and new values in full.
