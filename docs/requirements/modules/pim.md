---
doc_id: DOC-REQ-PIM
title: Product and master data requirements
type: normative
status: draft
owner: data-owner
approvers: [product-owner, data-owner, qa-owner]
audience: [product, engineering, QA]
applies_to: proposed reference configurations; release acceptance required
authority: proposed-policy
confidentiality: internal
last_verified: 2026-12-08
review_by: 2027-03-08
supersedes: none
superseded_by: none
verification_scope: requirement text, links and open-stage references checked against the tree and the tracker on 2026-12-08 (ask 489); domain acceptance pending
---

# Product and master data requirements

Intended behavior drafted from the existing backlog. This does not claim availability. See the [capability catalog](../../generated/capability-catalog.md) for scoped maturity and [PRD core](../product-requirements.md) for shared rules.

## FR-PIM-001

**Golden record.** Define business key, source, steward, effective revision and approval for items and channel projections.

Acceptance: Conflicting supplier records and duplicate SKU/barcode require an attributable merge/reject with provenance.

## FR-PIM-002

**Publication.** Validate mandatory content, media, locale, unit and channel fields before approval and publication.

Acceptance: Invalid content cannot publish; retries retain one effective revision with per-channel outcomes.

## FR-PIM-003

**Import reconciliation.** Preview dependencies/transforms, retain row-level rejects and control totals, and support idempotent reruns.

Acceptance: Dirty repeated 10k/100k packages reconcile attempted/accepted/rejected/unchanged counts without formula execution.

## Review and evidence

The process owner validates the outcome; QA executes the scenarios. [Traceability](../../generated/requirements-traceability.md) identifies implementation/test/help locations. Stages 36 and 47.13 are built; no stage work is open. A test file is not signed execution evidence.
