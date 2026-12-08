---
doc_id: DOC-REQ-SRV
title: Projects and service requirements
type: normative
status: draft
owner: service-process-owner
approvers: [product-owner, service-process-owner, qa-owner]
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

# Projects and service requirements

Intended behavior drafted from the existing backlog. This does not claim availability. See the [capability catalog](../../generated/capability-catalog.md) for scoped maturity and [PRD core](../product-requirements.md) for shared rules.

## FR-SRV-001

**Engagement scope.** Identify customer, agreement/project, entity, owner, scope and budget before collecting costs/work.

Acceptance: Unauthorized cross-project access and unapproved scope changes fail.

## FR-SRV-002

**Work and billing.** Link time, material, expense, milestone and service completion to an approved billable outcome.

Acceptance: Duplicate time/billing and cancelled requests cannot inflate revenue.

## FR-SRV-003

**Resolution and margin.** Expose response/resolution clock, next action and reconciled project margin.

Acceptance: Reopened cases and late costs remain traceable; dashboards state period and cost basis.

## Review and evidence

The process owner validates the outcome; QA executes the scenarios. [Traceability](../../generated/requirements-traceability.md) identifies implementation/test/help locations. Stages 37.7 and 37.8 are built; no stage work is open. A test file is not signed execution evidence.
