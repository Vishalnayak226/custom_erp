# Security Scorecard

<!-- GENERATED FILE - DO NOT EDIT BY HAND.
     Source: the security evidence files named in each row
     Regenerate: `pwsh docs/update-docs.ps1 -Group Content` -->

> **Generated 2026-09-10.** This page is produced from the security evidence files named in each row, for this source revision.
> It is not release or tenant assurance. Hand edits are lost on the next run - change the source instead.

Evidence, not one number (Stage 49.17.4). Judged as of 2026-12-08, the newest dated ledger section; *attention* rows need an owner's look.

| Area | Measure | State | Evidence |
|---|---|---|---|
| Attack surface | 1266 routes: integration-credential 5, none 7, public 32, session 1217, static 5 | classified (every route has a capability; tests fail otherwise) | `docs/security/attack_surface.json` |
| Configuration | 57 environment flags, 15 security-critical | listed | `docs/security/attack_surface.json` |
| Dependencies | 2 modules, 2 direct | pinned by go.sum | `docs/security/attack_surface.json` |
| Dependency provenance | ledger updated 2026-11-19 | current | `docs/security/dependency-ledger.json` |
| Open risks | 11 open | attention: 3 review date(s) passed | `docs/security/risk-register.md` |
| Detections | 27 rules (8 page, 19 queue for review) | every rule fires in the drill test | `engines/security_detection.go`, `TestStage49118DetectionDrillCoversEveryRule` |
| Tenant and access negative tests | 0 test functions | run in every release (G10) | `*redteam*_test.go`, `stage49_3*_test.go`, `stage49_4_7*_test.go` |
| Restore drill | last logged 2026-12-01 | current | `docs/operations/restore-drill-log.md` |
| Drill pass rate 2026-07 | restore drills: 2 of 2 passed | all passed | `docs/operations/restore-drill-log.md` |
| Drill pass rate 2026-08 | restore drills: 1 of 1 passed | all passed | `docs/operations/restore-drill-log.md` |
| Drill pass rate 2026-11 | restore drills: 2 of 2 passed | all passed | `docs/operations/restore-drill-log.md` |
| Drill pass rate 2026-12 | restore drills: 1 of 1 passed | all passed | `docs/operations/restore-drill-log.md` |
| Drill pass rate (restore, all) | 6 of 6 passed (100%) | no failed run | `docs/operations/restore-drill-log.md` |
| Drill: Detection drill | held 2026-10-26; no pass/fail recorded | logged 43 days ago | `TestStage49118DetectionDrillCoversEveryRule` |
| Security documents | 30 documents | attention: past review_by - README.md, assurance-evidence-handling.md, audit-and-logging-policy.md, customer-security-pack.md, dependency-inventory.md, human-operations-and-social-engineering.md, insider-scenarios.md, secure-development-lifecycle.md, third-party-risk-register.md, threat-model.md, vulnerability-disclosure-lifecycle.md | `docs/security/*.md` front matter |
| Cadence: threat model review | last 2026-09-09 | current | `docs/security/threat-model.md` |
| Cadence: risk register review | last 2026-11-14 | current | `docs/security/risk-register.md` |
| Cadence: vendor review | last 2026-09-16 | current | `docs/security/third-party-risk-register.md` |
| Cadence: access and detection review | never done | attention: due every 35 days, never logged | `docs/security/assessment-register.md` |
| Cadence: tabletop exercise | never done | attention: due every 100 days, never logged | `docs/security/assessment-register.md` |
| Cadence: program review | last 2026-09-11 | current | `docs/security/secure-development-lifecycle.md` |
| Cadence: independent penetration test | never done | attention: due every 380 days, never logged | `docs/security/assessment-register.md` |
| Assessments | 6 current | attention: 0 expired, 0 external | `docs/security/assessment-register.md` |
| Security lessons | 10, each with a regression test | held by `TestStage49178EveryLessonHasALiveRegressionTest` | `docs/security/security-lessons.md` |
| Bounded state | 24 tables swept, 21 kept as evidence or fixed-size, 8 in-memory capped | every state table registered (`TestStage49182EveryStateTableIsBounded`) | `engines/bounded_state.go` |
| Access recertification | admins without 2FA, API keys to review | live only | Settings → Monitoring → Security Events |
| Audit and data growth | audit rows, lost audit writes, verifier failures | live only | Settings → Monitoring → Security Events |
| User-reported security friction | locked accounts and PINs, password resets, lost authenticators, "not helpful" on the sign-in help (14 days) | live only | Settings → Monitoring → Security Events |
