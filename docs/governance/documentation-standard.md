---
doc_id: DOC-GOV-001
title: Documentation standard
type: normative
status: draft
owner: documentation-maintainer
approvers: [product-owner, engineering-owner]
audience: [authors, reviewers, maintainers]
applies_to: repository documentation
authority: proposed-policy
confidentiality: internal
last_verified: 2026-12-08
review_by: 2027-03-08
supersedes: none
superseded_by: none
verification_scope: commands, budgets, file references and the review rule checked against doclint, releasebudget and the KB build on 2026-12-08 (ask 489); owner approval pending
---

# Documentation standard

This is the Stage 48 governance draft. The tooling described here is implemented;
business, legal, UAT and release claims still require their accountable reviewers.
Existing paths remain valid during the transition. See the
[authority matrix](authority-matrix.md) and [document register](document-register.json).

## Types and lifecycle

Use `normative` for requirements/policies, `procedure` for repeatable tasks,
`reference` for facts/navigation, `template` for a blank reusable form, `record`
for an executed observation/decision, and `generated` for a reproducible projection.
Images and generator scripts are registered reference assets with their owning family.

Living documents progress through `draft → in-review → approved → active → deprecated
→ superseded → archived`. Approval requires a named accountable reviewer and review
evidence. A draft must never be presented as a currently supported capability.
Records retain the date, source revision, scope and execution outcome; their lifecycle
is `archived` once captured, without implying the captured system passed.
Generated output is a `projection`, never independent approval or assurance.

Historical evidence is preserved. Corrections are separate dated addenda with links;
do not rewrite a prior audit finding to describe today's implementation. A short
current-authority banner may be added outside the original record body.

## Metadata

New living Markdown uses the scalar and inline-list front matter demonstrated above.
Required fields are `doc_id`, `title`, `type`, `status`, `owner`, `approvers`, `audience`,
`applies_to`, `authority`, `confidentiality`, `last_verified`, `review_by`, `supersedes`
and `superseded_by`. IDs survive moves. `none` is explicit; it is not approval.
Generated files declare their sources through the output manifests. Records additionally
name capture date, release/commit, environment and evidence scope when known; unknown
historical facts must be labelled unknown. Git supplies version history.

Legacy files are classified by [register-policy.json](register-policy.json). These are
provisional role assignments, not accepted personal ownership. A `rebuild` disposition
queues missing metadata/content review; it does not certify the old content. Add actual
front matter when rebuilding each family. Do not insert governance headers into generated
files: change their source or manifest instead.

## Ownership, review and approval

| Family | Accountable owner / approver | Authors and consulted roles | Review |
|---|---|---|---|
| Vision, BRD, PRD, support, roadmap | Product owner | BA, process owners, engineering, QA | Each release; quarterly |
| Module/process requirements | Process owner | BA, module engineer, users, QA | Each workflow change |
| Architecture and ADRs | Engineering owner | Architect, module/data/security owners | Each material design change |
| Data dictionary and MDM | Data owner | Stewards, module engineers, privacy | Each schema/import change |
| Security and privacy | Security owner | Engineering, privacy, operations | Monthly; each control change |
| Legal or compliance claims | Qualified legal/control owner | Product, privacy, security | Before use; applicability change |
| Tests and executed evidence | QA owner | Testers, security, real business users | Each release or execution |
| Runbooks and deployment | Operations owner | SRE, engineering, support | Quarterly; after incidents |
| Help and manuals | Documentation maintainer + module owner | Users, support, QA | Each affected release |

**Review cadence enforced by `doclint` (decided 2026-10-22, Stage 130.18):** a document's
review falls due at the later of its `review_by` and `last_verified` plus 90 days for
normative, procedure and `docs/security/` documents (and capability claims), or 180 days for
reference documents and templates. Records and generated files are not reviewed this way.
CI stays `-strict`: a review past that date fails it.

The owner is responsible for scheduling review and selecting qualified reviewers.
Authors implement changes; consulted roles verify their domain; affected readers are
informed through release notes. Developers and AI may draft and report test observations.
They cannot self-approve business outcomes, legal applicability, customer UAT, compliance,
certification or Production support. Approval evidence is the last step after a concrete
reviewable draft exists. Routine reversible tooling fixes need no additional approval.

## Style, paths and confidentiality

Use one H1, task language, meaningful link labels and repository-relative file links.
New paths use lowercase kebab-case; legacy names remain until a controlled move.
ISO dates belong in immutable record filenames. Never embed workstation usernames,
machine-specific absolute paths, credentials or private contact details. Setup examples
use environment variables and explain any local development configuration explicitly.

Classes are `public`, `customer`, `internal`, `restricted` and `secret-never-in-docs`.
The last class is prohibited in committed documentation. Restricted evidence belongs
in the approved evidence store; this register may link its non-sensitive identifier.
Do not print matched secret values in lint diagnostics.

## Generation and offline validation

```powershell
pwsh docs/update-docs.ps1                 # all declared groups; existing local graph required
pwsh docs/update-docs.ps1 -Check          # compare only, including failure paths
pwsh docs/update-docs.ps1 -Group Content  # guides + OpenAPI + generated KB sources + embedded KB
pwsh docs/update-docs.ps1 -Group Content -Check
go run ./cmd/doclint                     # warning mode; no writes and no network
go run ./cmd/doclint -strict             # nonzero for any remaining finding
go run ./cmd/doclint -fail-on broken-link,broken-anchor,kb-link,generated-drift,capability-evidence
```

Every `-Check` only reads, whether it passes or fails. `pwsh docs/test-docs-safety.ps1`
proves it: it runs each check entry point in a temporary copy of the tree and compares
every file's length, timestamp and SHA-256 before and after. The checks covered are the four
scripts, `gendocs`, `genkb`, the manuals, `brainmap` and `surfacescan`. `go run ./cmd/gendocs`
refuses to write without an explicit `-out` staging root. `go run ./cmd/surfacescan -out
<path under %TEMP%>` generates the attack-surface inventory outside the tree, for copying in
where an in-place overwrite is blocked (Stage 47.15.1).

The guides/KB/brain compatibility wrappers use the same transaction. Brain checks never
run graphify. Refresh the ignored local graph explicitly before a write using
`graphify update .`. CI checks the Content group because a clean checkout has no graph
snapshot. Full clean-checkout graph reproducibility remains a later gate.

Generation uses the explicit date in `generation.json`, never wall-clock time. That date
records a registry verification pass, not a claim that a tenant or release was accepted.
Each output manifest records sources, generator/version, release/scope/schema/tenant and
SHA-256 over UTF-8 with LF. Only checkout line endings are normalized during comparison.
Missing/stale/hand-edited files fail checks. Orphans block publication pending explicit
retirement. No routine docs command connects to a database.

All generators finish before publication; concurrent source/output edits abort it. A
copy failure restores prior file bytes/timestamps. This protects ordinary local failures;
it is not crash-atomic across multiple files. If a process or machine dies mid-copy, rerun
`-Check` and regenerate. No repository files are deleted automatically.

Database permission exports require explicit output root, environment and tenant schema
and are dated assurance snapshots. The legacy committed matrix is historical; route,
scope, field and workflow controls mean grant rows alone are not effective authorization.

## Budgets and migration gates

Ordinary articles: 120 KiB raw; KB search index: 250 KiB; embedded KB text: 2 MiB; KB pictures: 512 KiB, outside the text budget; handover:
150 lines. Report current excesses honestly in warning mode. Generated catalog exceptions
require an explicit owner decision, never an automatic increase. The full docs tree is
excluded from production; only intentionally embedded help is shipped.

Before moving or merging a file: make sure no other session is mid-edit on it, list what
reads its path (docs, code, CI, generators), move it, rewrite every link, and add a row to
the "Where did it go?" table in the [archive index](../archive/readme.md). There are no
redirect stubs; that table is the redirect (Stage 97, 2026-10-19, replacing the stub rule).
Dated or superseded material moves to `docs/archive/` instead of being deleted. Delete only
a file the product owner approved by name, such as a byte-identical copy or a preview that
never took effect. Audits, UAT, incidents, restore drills, decisions and required legal
versions are retained.

Before deleting an approved file (Stage 48.10.3), check five things and write them in
the change: why the deletion is safe (no legal or operational need to keep it); where its
unique content now lives, if any; that every link to it in code, docs, the KB and published
pages is rewritten; that the doc checks (`doclint`, `update-docs.ps1 -Check`,
`update-brain.ps1 -Check`) pass; and the release-note line. Delete by an explicit list of
paths, never a wildcard or a recursive delete (48.10.4); git history keeps the commit
before it.

Stage 48.0/48.1 implement the first foundation. Later Stage 48 gates own support approval,
requirements rebuild, full migration, live walkthroughs and final strict enforcement.

The Content pipeline also validates and generates the capability catalog and requirement
traceability from `docs/product/capability-register.json`. It rejects unsupported maturity
values, missing references and structurally incomplete Production/Certified claims. Qualified
reviewers still verify approval authenticity and results. Each capability also carries its
`checks`: the blueprint's capability rows (`BP-nnn`), each with a status, priority, acceptance
test, evidence and the checklist items that own it. A row is Verified only with evidence
attached, and every checklist item it names must exist in the tracker or its archive. One
register, not two: new work names the row it closes. Search output is compact JSON;
publication enforces its 250 KiB budget, the 2 MiB embedded KB text budget and the 512 KiB picture budget.

## Knowledge Center lessons (210.3-210.5)

A Module Handbook teaches each transaction it covers with up to four lesson
blocks, written as quotes under that transaction's heading:

```markdown
> [!WHAT]
> One or two lines: what the transaction is.

> [!WHY]
> What it protects or saves the user from.

> [!USECASE]
> A worked example from a store, with real-looking numbers.

> [!HOW]

1. The numbered steps. An empty [!HOW] takes the list directly under it.
```

The help dialog shows only **What** and **How**; the full Knowledge Center shows
all four. Write lessons only from what the build does: a use case is an
illustration, never a claim about a feature that does not exist.

`screen_sections: [screen=anchor, ...]` in the front matter sends a screen's
help to a section. The screen must be in the article's `screens:` and the anchor
must be one of its `##`/`###` heading slugs; the build fails otherwise. Help
picks one article for the screen, first match wins:

1. a handbook filed under the main-menu module the screen sits in, with a section for the screen;
2. the article ranked first for the screen (a handbook before a journey, then
   the one listing the screen earliest in its `screens:`), if it has a section for it;
3. a handbook filed under the screen's menu module;
4. the article ranked first.

That article's first entry for the screen is where **Open the full Knowledge
Center** lands; the others are listed under "Also for this screen".

Each handbook's `module:` files it under a main-menu module in the sidebar
(`menuModules` in `internal/kb/build.go`). Where one handbook of a shared module
sits elsewhere in the menu (Fixed Assets and Expenses are `finance` but in HRM),
list the handbook's slug instead; a slug is matched first. A handbook matching
neither shows under **Other** and the build warns.

Screen pictures go in `docs/kb/img/` as lower-case kebab-case `.webp` files of
at most 40 KB each, and are shown with `![caption](../img/name.webp)`. The build
fails on a non-WebP file, an oversized one, a picture no article shows and a
picture an article shows that is missing. The browser loads each one through
the signed-in help API only when it scrolls into view. Regenerate with
`pwsh docs/kb/update-kb.ps1`.

### Step-through pages (290.4)

A fenced block with the language `steps` plays as a step-through: a diagram
that lights the box where each step happens, then the step's title, text and
one tip, with Back / Next, dots and the arrow keys. `public/view-help-steps.js`
loads only for an article that has one. One item per line:

````markdown
```steps
diagram: PO=Purchase order, GRN=Goods receipt, STOCK=Stock
links: PO>GRN, GRN>STOCK

## Receive the goods
Two short sentences: what happens, and what it changes.
Tip: One tip.
show: PO>GRN, GRN
```
````

- `diagram:` the boxes in reading order, `ID=Label`; `links:` the arrows, `A>B`.
  Columns follow the arrows; below 560 px the diagram runs top to bottom.
- Each `## ` line starts a step. `show:` names the boxes and arrows the step
  lights; those from earlier steps stay plain, later ones fade. Any other line
  is the step's text.
- Keep labels to about 16 characters, so they fit their box, and seven steps or fewer.
- Write it only from what the build does, like a lesson. With scripts off,
  and in a printed manual, the block reads as plain text.
- The *How it works* pages under Getting Started (`how-buying-works.md`,
  `how-a-sale-works.md`) are the examples.

## Curated manuals and screenshots

The [manual portal](../user/manuals.md) links reading/print editions generated
from canonical KB topics through `manual-selection.json`. The content pipeline
stages and hashes both manuals; no additional manual assets enter the server.
Internal topic links and heading IDs are namespaced for the combined edition.
Older guides remain transitional inputs until unique-content parity is reviewed.

Use the [screenshot procedure](screenshot-capture.md) and repaired capture harness
before recapturing any living manual asset. A synthetic Chromium test validates
the harness failure gates; human role/device/content review still controls
acceptance of the resulting set.
