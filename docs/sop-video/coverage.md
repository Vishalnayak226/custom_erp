---
doc_id: DOC-SOP-VIDEO-COVERAGE-20261005
title: ERP SOP video coverage and release register
type: record
status: draft
owner: qa-owner
approvers: [product-owner, operations-owner, finance-owner]
audience: [trainers, product, QA, engineering]
applies_to: local ERP working tree on 2026-12-07 (release 0.39.0 and the till Payment step, 476.1)
authority: historical
confidentiality: internal
last_verified: 2026-12-07
review_by: 2027-03-05
supersedes: none
superseded_by: none
---

# Video coverage register

As of 2026-12-07 (ask 472) the library has **47 chapters and 108 step clips**, in 9 areas,
numbered in watching order (ask 473).

- **59 clips are kept from the 0.27.0 recording.** Each was compared with the same step run
  again on 0.39.0. The owner's rule (2026-12-05) is to re-record only where finished development
  changed the process a clip films. Differences of data, codes or layout alone did not count.
- **5 clips are re-recorded**, 3 on 0.39.0 and 2 on the build after it:
  - Cash sale and coupon sale at the till (476.3): Complete Sale now opens a Payment step. The bill
    is on cash; the cashier types the cash received, sees the change and saves the bill (476.1).
    The two new loyalty clips were filmed again with this step too.
  - Vendor setup: a GSTIN (or URP) is now required.
  - Stock transfer: a second person approves unless a direct-approval limit is set. It is now three
    steps: send, approve and receive.
  - Pick, pack and dispatch: the parcel goes on a manifest by carrier, and the manifest gets the
    gate pass.
- **44 clips are new**, recorded on 0.39.0 against a fresh training database set up by
  `tools/seed.cjs`. They make 22 new chapters, covering every topic this register listed as not
  recorded except the seven below.

Every chapter is a **draft** until its reviewer signs it off. The videos have no voice: each step's
narration is shown as text (owner, 2026-12-05). Recording found and fixed app defects:

- 472.7: a journal voucher dead end.
- 472.8: Cycle Count Variance missing from reason categories.
- 472.9: the Media Library ZIP upload dropping its file.
- 472.10: Product Family and PIM Product Group missing from Setup and showing the wrong titles.

472.6 is open, waiting on a decision. See docs/micro_checklist.md.

## Sign-off list

The reviewer watches the chapter file in `output/` and checks that every step matches how the
business works. Then they write their name and the date in the last column. A chapter with an
open functional defect is not signed off.

| No. | Chapter | Steps | Clips | Reviewer | Signed off (name, date) |
|---|---|---|---|---|---|
| 1.1 | Users and roles | 2 | 2 kept | Administrator | |
| 1.2 | PIM | 6 | 6 kept | Merchandiser | |
| 1.3 | Company setup | 3 | 3 new | Administrator + qualified CA | |
| 1.4 | Product photos | 1 | 1 new | Merchandiser | |
| 2.1 | Purchase requisition | 2 | 2 kept | Buyer | |
| 2.2 | Request for quotation | 4 | 1 re-recorded, 3 kept | Buyer | |
| 2.3 | Purchase order | 7 | 1 re-recorded, 6 kept | Buyer + approver | |
| 2.4 | Goods receipt | 8 | 1 re-recorded, 7 kept | Buyer + receiver | |
| 2.5 | Stickers | 2 | 2 kept | Print owner | |
| 2.6 | Supplier bill | 9 | 1 re-recorded, 8 kept | Account Head | |
| 2.7 | Purchase return | 9 | 1 re-recorded, 8 kept | Buyer + receiver | |
| 2.8 | Debit and credit notes | 10 | 1 re-recorded, 9 kept | Account Head | |
| 2.9 | ASN and a short receipt | 6 | 3 new, 3 kept | Buyer + receiver | |
| 2.10 | Label reprint | 1 | 1 new | Print owner | |
| 3.1 | Bins and zones | 2 | 2 kept | Warehouse owner | |
| 3.2 | Stock transfer | 4 | 2 new, 1 re-recorded, 1 kept | Stock controller | |
| 3.3 | Location movement | 5 | 5 kept | Warehouse owner | |
| 3.4 | Stock correction | 1 | 1 new | Stock controller + Account Head | |
| 3.5 | Stock hold | 4 | 4 new | Stock controller + quality owner | |
| 3.6 | Stock count | 4 | 4 new | Stock controller + Account Head | |
| 3.7 | Stock valuation | 1 | 1 new | Account Head + qualified CA | |
| 3.8 | Inbound appointment | 3 | 3 new | Warehouse owner | |
| 3.9 | Planning | 2 | 2 new | Planner | |
| 4.1 | Point of sale | 3 | 1 re-recorded, 2 kept | Cashier + Account Head | |
| 4.2 | Offers | 5 | 1 re-recorded, 4 kept | Merchandiser | |
| 4.3 | Loyalty points | 5 | 4 new, 1 kept | Commercial owner | |
| 4.4 | Refund | 3 | 2 new, 1 re-recorded | Store manager + Account Head | |
| 5.1 | Online order | 3 | 1 re-recorded, 2 kept | OMS owner + Account Head | |
| 5.2 | Channel order | 1 | 1 new | OMS owner | |
| 5.3 | Online customer return | 3 | 1 new, 1 re-recorded, 1 kept | OMS owner | |
| 5.4 | Customer notifications | 1 | 1 new | OMS owner | |
| 6.1 | Journal voucher | 2 | 2 kept | Account Head | |
| 6.2 | Reports | 2 | 2 kept | Account Head + qualified CA | |
| 6.3 | Period close | 1 | 1 new | Account Head + qualified CA | |
| 6.4 | Bank reconciliation | 4 | 3 new, 1 kept | Account Head | |
| 6.5 | Access review | 1 | 1 new | Security owner | |
| 7.1 | HR | 5 | 5 kept | HR + Account Head | |
| 7.2 | Expense claim | 4 | 4 kept | HR + Account Head | |
| 7.3 | Fixed assets | 4 | 4 kept | Account Head | |
| 7.4 | Asset disposal | 2 | 1 new, 1 kept | Account Head + qualified CA | |
| 7.5 | Appraisal | 4 | 3 new, 1 kept | HR | |
| 8.1 | Manufacturing | 6 | 6 kept | Planner | |
| 8.2 | Quality | 8 | 8 kept | Quality owner | |
| 8.3 | Failed inspection | 2 | 2 new | Quality owner | |
| 9.1 | CRM | 4 | 4 kept | Commercial owner | |
| 9.2 | Service | 4 | 4 kept | Service owner | |
| 9.3 | Lapsed customers | 1 | 1 new | Commercial owner | |

## Not filmed, and why

| Topic | Why | Next |
|---|---|---|
| Variants (designs and combinations) | Can be filmed. Needs design attributes and a combination item set up first. | 472.11 |
| Truck loading | Can be filmed. Needs a packed, manifested parcel that has not left yet, and a trailer. | 472.11 |
| 3PL storage billing | Can be filmed. Needs a storage billing rate and a billing run. | 472.11 |
| Label design | Drawn on the canvas editor; too fragile to script. | Record by hand. |
| Publish to a channel | Needs a live channel connector; outside calls are off on the training database. | When a test channel exists. |
| Connector diagnosis and retry | Needs a failing outside connector; simulated delivery stays off. | When a test connector exists. |
| Backup and restore | Host scripts only; nothing in the app to film. | See the admin guide. |

## Upload

The chapter files in `output/` are what clients watch, one file per chapter, named
`<number> <title>.webm` so a folder sorts in watching order. To share them:

1. Make one Google Drive folder, for example *ERP process videos 2026-12*.
2. Upload every `.webm` file from `output/`, but not `output/previous-*` or `all-ready.webm`.
3. Share the folder view-only with the people who train or use the ERP.

The step clips in `media/` are building blocks, not for sharing. The clips and chapters replaced
in this edition are kept in `media/previous-2026-11-17/` and `output/previous-2026-11-17/` until
the owner signs off the new ones. Upload is the owner's to do.

## Keeping it current

For every future chapter, repeat relevant master setup and explain *why* it matters
before showing the transaction. Reuse a shared setup segment by reference, not by
copying its bytes. If the master changes, one new segment propagates to every
chapter. If the transaction's business fixture changes, mark downstream dependent
clips stale and re-record those, not the whole ERP library. Preserve the old
approved edition until the replacement passes review.
