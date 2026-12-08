# Backlog Journey Map

<!-- GENERATED FILE - DO NOT EDIT BY HAND.
     Source: `docs/micro_checklist.md` open items, `docs/product/erp-build-checklist.md` JRN table
     Regenerate: `pwsh docs/update-docs.ps1 -Group Content` -->

> **Generated 2026-09-10.** This page is produced from `docs/micro_checklist.md` open items, `docs/product/erp-build-checklist.md` JRN table, for this source revision.
> It is not release or tenant assurance. Hand edits are lost on the next run - change the source instead.

BLD-002: the 258 open checklist items reconciled into the business journeys they serve. Acceptance environment for every journey: Chromium at three viewports, en-IN, tenant tiers Small / Mid / Large (BLD-002 §9). Reference configurations: REF-RETAIL-IN (PIM, OMS, CRM) and REF-WAREHOUSE-IN (WMS, procurement, OMS); a journey in neither is deferred until a customer needs it, which is its exclusion rationale. Item IDs are kept as they are in the checklist.

| Journey | Reference configuration | Owner | Open | Needs decision | Blocked |
|---|---|---|---:|---:|---:|
| JRN-01 POS/store | REF-RETAIL-IN | Store/finance; 47.2–47.4/47.6, Stage 31 | 5 | 1 | 4 |
| JRN-02 OMS/order-to-cash | REF-RETAIL-IN, REF-WAREHOUSE-IN | OMS/operations; Stage 35 | 1 | 0 | 1 |
| JRN-03 returns/refunds | REF-RETAIL-IN | Finance/store; 47.3/49.5 | 0 | 0 | 0 |
| JRN-04 inventory | REF-RETAIL-IN, REF-WAREHOUSE-IN | Inventory controller; Stage 36/47.5 | 11 | 0 | 9 |
| JRN-05 WMS | REF-WAREHOUSE-IN | Warehouse owner; Stage 36/47.6 | 0 | 0 | 0 |
| JRN-06 warehouse billing/3PL | REF-WAREHOUSE-IN | Warehouse/finance; 47.5; mixed owner excluded | 0 | 0 | 0 |
| JRN-07 source-to-pay | REF-WAREHOUSE-IN | Buyer/AP; Stage 37/procurement | 1 | 0 | 1 |
| JRN-08 PIM/catalog/DAM | REF-RETAIL-IN | Product data steward; 26.4/47.13 | 0 | 0 | 0 |
| JRN-09 record-to-report | REF-RETAIL-IN, REF-WAREHOUSE-IN | Qualified accountant; 26.6/Stage 37 | 0 | 0 | 0 |
| JRN-10 FX/intercompany/consolidation | deferred - outside both | Finance policy owner; Stage 37; depth decision DEC-01 | 0 | 0 | 0 |
| JRN-11 revenue schedules | deferred - outside both | Accountant; existing contract engine; separate from SaaS billing | 0 | 0 | 0 |
| JRN-12 India tax | REF-RETAIL-IN, REF-WAREHOUSE-IN | Tax/legal owner; 26.2/26.6/47.16 | 1 | 0 | 1 |
| JRN-13 manufacturing | deferred - outside both | Factory/cost owner; 26.9/Stage 37 | 0 | 0 | 0 |
| JRN-14 quality/maintenance | deferred - outside both | Quality/maintenance owner; chosen industry scope | 0 | 0 | 0 |
| JRN-15 CRM/loyalty | REF-RETAIL-IN | Marketing/privacy/store; 26.7 | 1 | 0 | 1 |
| JRN-16 HR/payroll | deferred - outside both | Qualified HR/payroll owner; 26.8 | 0 | 0 | 0 |
| JRN-17 assets | deferred - outside both | Fixed-asset accountant; Stage 37 | 0 | 0 | 0 |
| JRN-18 expenses | deferred - outside both | Finance/employee owner; existing expenses scope | 0 | 0 | 0 |
| JRN-19 projects/service | deferred - outside both | Service/project owner; Experimental scope preserved | 0 | 0 | 0 |
| JRN-20 reports/analysis | REF-RETAIL-IN, REF-WAREHOUSE-IN | Data/finance/QA; 26.10/47.10 | 0 | 0 | 0 |
| JRN-21 platform/integrations | REF-RETAIL-IN, REF-WAREHOUSE-IN | Integrator/security; Stage 38/49.8 | 2 | 0 | 0 |
| JRN-22 identity/approval/audit | REF-RETAIL-IN, REF-WAREHOUSE-IN | Tenant admin/security; 47.1/47.7/Stage 49 | 37 | 2 | 34 |
| JRN-23 knowledge/implementation | REF-RETAIL-IN, REF-WAREHOUSE-IN | Documentation/implementation; Stage 39/47.15/48.7 | 5 | 0 | 5 |
| Cross-journey acceptance and audits | - | - | 37 | 1 | 28 |
| Engineering housekeeping | - | - | 1 | 0 | 1 |
| Unmapped - place these stages | - | - | 156 | 15 | 35 |

**Unmapped:** Stage 143 (2), Stage 146 (5), Stage 154 (2), Stage 162 (1), Stage 176 (1), Stage 177 (2), Stage 184 (1), Stage 185 (1), Stage 194 (1), Stage 203 (2), Stage 212 (1), Stage 213 (2), Stage 214 (1), Stage 234 (1), Stage 251 (1), Stage 254 (1), Stage 255 (1), Stage 258 (1), Stage 265 (1), Stage 267 (4), Stage 269 (1), Stage 275 (2), Stage 276 (1), Stage 286 (1), Stage 289 (1), Stage 290 (1), Stage 292 (4), Stage 295 (1), Stage 297 (1), Stage 310 (2), Stage 313 (1), Stage 315 (1), Stage 316 (4), Stage 320 (2), Stage 323 (1), Stage 328 (1), Stage 329 (2), Stage 332 (1), Stage 340 (1), Stage 348 (1), Stage 351 (3), Stage 352 (2), Stage 353 (3), Stage 359 (1), Stage 365 (1), Stage 370 (9), Stage 377 (3), Stage 384 (1), Stage 390 (1), Stage 398 (1), Stage 402 (4), Stage 403 (1), Stage 405 (2), Stage 407 (2), Stage 409 (2), Stage 411 (2), Stage 412 (2), Stage 415 (2), Stage 417 (1), Stage 431 (1), Stage 441 (2), Stage 442 (2), Stage 443 (1), Stage 444 (1), Stage 450 (1), Stage 452 (1), Stage 453 (1), Stage 468 (1), Stage 472 (2), Stage 474 (6), Stage 478 (1), Stage 479 (3), Stage 480 (5), Stage 484 (4), Stage 486 (11), Stage 488 (3), Stage 489 (5) - add each to `stageJourney` in `cmd/gendocs/journeys.go`.

## JRN-01 POS/store

- **47.6** Real mobile/RF WMS/POS shell and physical reference journey *(blocked)*
- **102.1.2** Camera scanning *(blocked)*
- **102.1.3** Push alerts *(blocked)*
- **102.5.2** Real phones *(blocked)*
- **31.1.9** Replace QZ Tray with our own lightweight agent (PrintBridge) — Windows deployable; ma... *(decision)*

## JRN-02 OMS/order-to-cash

- **99.8.1** End to end on a real Shopify development store *(blocked)*

## JRN-04 inventory

- **121.1** "GRN 7" not in Print stickers' Document list *(blocked)*
- **106.2** Square and Ring label designs from the client's old PRN files *(blocked)*
- **113.3** A ready design for the Seznik 100 × 14.3 tag *(blocked)*
- **119.1** Four Seznik built-ins: horizontal × 1, horizontal × 3, vertical × 1, vertical × 3 *(blocked)*
- **58.7** Physical printer check
- **119.4** A clean browser print *(blocked)*
- **137.3** Alignment set once per printer
- **137.4** One PrintBridge installer from the ERP *(blocked)*
- **137.5** PrintBridge wakes with the ERP (after installation) *(blocked)*
- **137.6** Quit from the tray comes back after a restart *(blocked)*
- **106.3** POS bill print format from the client's video *(blocked)*

## JRN-07 source-to-pay

- **98.5.2** Walk-through *(blocked)*

## JRN-12 India tax

- **47.16** India-first data lifecycle and compliance-control implementation *(blocked)*

## JRN-15 CRM/loyalty

- **101.3.1** Senders *(blocked)*

## JRN-21 platform/integrations

- **56.6** Prove multi-tenant hosting end to end — this is the item that makes the money
- **56.10** Stand up the backup job itself on Railway

## JRN-22 identity/approval/audit

- **49.2** Identity, authentication, recovery and machine identity *(blocked)*
- **49.2.3** MFA assurance tiers *(blocked)*
- **47.1** Deny-by-default authorization, privacy and segregation of duties *(blocked)*
- **49.3** Deny-by-default authorization, tenant isolation and segregation of duties *(blocked)*
- **49.3.3** Database isolation defense *(blocked)*
- **47.8** Session containment and XSS-resistant browser boundary *(blocked)*
- **49.4** Browser, session, API and request-boundary hardening *(blocked)*
- **49.4.6** Canonical input validation *(blocked)*
- **49.4.8** Browser/API security regression suite *(blocked)*
- **49.7** Database, host, network and deployment hardening *(blocked)*
- **49.7.8** Hardened-deployment test *(blocked)*
- **49.10** Layered security verification and break-the-ERP program *(blocked)*
- **49.10.4** Authenticated application/API DAST *(blocked)*
- **49.10.7** Independent penetration test and retest *(blocked)*
- **49.13** Availability, abuse resistance, backup integrity and ransomware resilience *(blocked)*
- **49.13.4** Backup threat model *(blocked)*
- **49.13.5** Restore is a security control
- **49.13.6** Ransomware/destructive-admin drill *(blocked)*
- **49.12** Incident response, forensic readiness, breach workflow and safe recovery *(blocked)*
- **49.12.5** Notification decision workflow *(blocked)*
- **49.12.8** Tabletop and live drills *(blocked)*
- **49.14** Secure human operations, support, devices and anti-social-engineering controls *(blocked)*
- **49.14.5** Governed break-glass *(decision)*
- **49.14.6** Secure device/browser baseline *(decision)*
- **49.15** Vulnerability disclosure, triage, remediation and security-update lifecycle *(blocked)*
- **49.15.6** Emergency update drill *(blocked)*
- **49.16** Privacy, legal, regulatory and customer security assurance *(blocked)*
- **49.16.1** Applicability register *(blocked)*
- **49.16.4** Contract truth gate *(blocked)*
- **49.17** Security release gate, scorecard and continuous improvement loop *(blocked)*
- **49.17.3** Configuration go-live gate *(blocked)*
- **49.17.5** Fixed operating cadence *(blocked)*
- **49.17.6** Canary and rollback *(blocked)*
- **49.17.7** Independent challenge *(blocked)*
- **49.18** Security weight, performance and storage budget ledger *(blocked)*
- **49.18.1** Per-control before/after measurement: *(blocked)*
- **49.18.7** Multi-year forecast and cleanup drill *(blocked)*

## JRN-23 knowledge/implementation

- **91.4** Run it on app.wholeops.in and minn.wholeops.in *(blocked)*
- **48.6** Security, privacy, compliance and legal document set *(blocked)*
- **48.6.6** Legal document register *(blocked)*
- **48.11** Documentation CI, health reporting and completion gate *(blocked)*
- **48.11.4** Quarterly sampled walkthroughs *(blocked)*

## Cross-journey acceptance and audits

- **55.11** PIM/catalog *(blocked)*
- **73.B.11** Physical RF acceptance *(blocked)*
- **55.9** OMS/marketplace/delivery *(blocked)*
- **55.10** Finance/close *(blocked)*
- **73.4.3** Finance: *(blocked)*
- **74.4.1** Eligibility engine *(blocked)*
- **74.4.2** Pre-submission validation *(blocked)*
- **74.4.3** Provider adapter on the existing pattern *(blocked)*
- **74.4.4** Status models kept apart from the document's own status *(blocked)*
- **74.4.5** Locks and corrections *(blocked)*
- **74.4.7** GST Compliance workbench and reconciliation *(blocked)*
- **73.4.5** Manufacturing / quality: *(blocked)*
- **55.18** Service/projects *(blocked)*
- **55.19** Stickers/printing
- **73.C.5** Remove the throwaway client `batchc55f` *(blocked)*
- **50.12** SaaS and separately sellable modules *(decision)*
- **47.9** Representative-volume performance laboratory and enforced budgets *(blocked)*
- **47.18** Server-space and dependency budget ledger *(blocked)*
- **50.14** Lightweight server and frontend proof
- **55.2** Shared shell/list/form/Help contract
- **47.14** Human-language, state clarity and action-oriented product shell *(blocked)*
- **50.13** UI and accessibility acceptance *(blocked)*
- **50.19** Scoped release and customer handoff *(blocked)*
- **134.11** Railway staging *(blocked)*
- **50.15** Recovery, operations, privacy and security acceptance *(blocked)*
- **74.U.1** Carry the BRD's §10 cases into the UAT run sheet as each module ships: *(blocked)*
- **74.U.2** Add E2E-01..16 to 47.17.1's reference journeys and `docs/operations/uat_run_sheet.md`:
- **47.17** Reference-journey assurance and release evidence pack *(blocked)*
- **50.17** Validate implemented ERP breadth end to end *(blocked)*
- **55.0F** Functional audit and repair gate
- **55.22** Cross-module acceptance
- **74.5.7** Pilot gates *(blocked)*
- **57.12** Full-ERP walkthrough video with segment-level re-recording
- **57.12a** SOP videos to the client - kept open for the end (user, 2026-10-17)
- **50.16** Finish existing Stage 48 *(blocked)*
- **74.0.1** Decisions DEC-01-DEC-22 *(blocked)*
- **135.9** Phases P02-P12 stay with their owners *(blocked)*

## Engineering housekeeping

- **132.4** Whole ERP, every screen and form, each role; production read-only pass when the user says *(blocked)*

## Unmapped

- **409.3** minn's items carry no colour, polish, size or weight, so the tag prints none *(decision)*
- **315.1** minn: why Combination IDs jump from I00284 to I00895
- **431.3** AI Photos: Model is a drop-down
- **415.2** Set up on app, test, then disassociate
- **415.3** Set up on minn
- **417.1** Check the owner's OpenRouter keys on the real portal before the release *(blocked)*
- **478.2** AI photos saved high quality but smaller
- **479.1** Photos made light in the browser before upload
- **479.2** The server makes a stored photo light too
- **479.3** The Images screen takes a photo up to 10 MB, as the PIM upload does
- **146.5.12** Typed product relationships *(blocked)*
- **484.2** PO edit "is not happening"
- **484.3** Cancel a purchase order, or the rest of a part-received one
- **316.1** Bulk purchase upload accepts the client's bills and fixes them itself
- **316.2** Rows to fix download says nothing to fix while bills failed
- **320.1** Bulk PO upload: one click takes the stock to the store that bills it
- **320.2** After the upload, "Print stickers?" prints every received bill's stickers at once
- **316.3** minn: receive every loaded PO, through every step *(decision)*
- **316.4** minn: move the received stock from BLR Warehouse to BLR HSR, ready to bill *(blocked)*
- **323.30** Optimal allocator, only if measured *(blocked)*
- **146.3.9** Weighing scale at pack *(blocked)*
- **472.6** A shipped Cashier cannot add a customer at the till *(decision)*
- **486.4** Meta lead forms become CRM leads
- **486.11** Each customer keeps a first-touch source
- **486.7** Meta Ads Performance report
- **486.10** One Meta API version for every Meta call
- **486.8** Meta campaign to real sales
- **486.5** Journeys start on a Meta lead
- **486.6** Customer journey funnel report
- **403.10** Gift cards and store credit on the web shop
- **486.9** Send store sales and segments back to Meta *(decision)*
- **398.2** Owner: webhook in Razorpay, then one test payment *(blocked)*
- **340.9** File GSTR-1 and GSTR-3B through a GSP, and fetch GSTR-2B *(blocked)*
- **176.7** Finite capacity scheduling *(blocked)*
- **474.7** The owner teaches Ask new words
- **348.3** Optional open-source AI brain *(blocked)*
- **143.6** Barcode print sorted: select the GRN and print *(blocked)*
- **286.1** Premium print on the LD0801: darker, crisper strokes *(blocked)*
- **411.1** A refused template read never prints the built-in label
- **411.2** Sticker Printing never opens blank
- **441.1** A sticker print never needs a second read of its template
- **452.1** minn: "Sticker did not print" still shows
- **484.1** minn: stickers fail with "StretchDIBits failed: The segment is already unlocked"
- **328.1** minn's jewellery tag: barcode must end before the fold line
- **409.2** minn's tag: standard upright text, D: and C: labels
- **267.5** Device and provider acceptance round *(blocked)*
- **154.2** Fix: roll held straight, then Printer preset on Jewellery *(blocked)*
- **154.5** Printer preset: Turn (°) - straighten a print that comes out tilted on the tag *(blocked)*
- **184.1** A new sticker printer works without knowing its language *(blocked)*
- **194.1** Line up a sticker printer in 3 taps, by the user alone
- **203.1** Print asks once to install PrintBridge
- **203.6** Code-signing certificate, so Windows does not warn at the first download
- **212.1** "Did not print" in seconds when PrintBridge is down
- **251.2** The first print on a printer asks how it came out
- **269.1** LD0801: a blank line across the print *(blocked)*
- **275.2** Fix from photo: a greyed-out button says why
- **275.3** 😀 says where it kept the answer
- **255.1** Fix from photo: the photo stays in its box and the result is never off screen
- **258.5** PrintBridge and QZ Tray on one computer *(blocked)*
- **289.3** Release, then close the LD0801 round *(decision)*
- **310.1** minn: stickers print on the store PC's DP27
- **310.2** A store-default printer this computer does not have asks for this computer's own
- **441.2** PrintBridge is ready before the first sticker Print
- **443.1** PrintBridge install is offered once per browser, stickers included
- **444.1** A test server never offers the PrintBridge install; a live client site keeps 441.2
- **213.1** Change the print for this one document before it prints
- **213.5** One switch maps the rest *(decision)*
- **146.5.1** Shopify gets the approved PIM content *(blocked)*
- **405.3** A big price change reaches Shopify in one job *(decision)*
- **407.1** Two Shopify stock layouts, chosen per channel *(blocked)*
- **407.2** Shopify locations made and linked by the ERP *(blocked)*
- **412.1** CRM sends its customer groups and discount codes to Shopify *(decision)*
- **412.2** SHOPIFY-TEST is removed when testing ends
- **486.3** Web-shop orders keep where the buyer came from
- **146.4.1** A real Unicommerce integration *(blocked)*
- **146.5.2** Marketplace templates from their own file, per category, with validation *(blocked)*
- **402.6** Myntra PPMP API *(blocked)*
- **402.7** Live test on the owner's Amazon seller account *(blocked)*
- **402.8** Every other marketplace *(blocked)*
- **402.15** Settlements read from the marketplace *(blocked)*
- **185.3** Razorpay payment links *(blocked)*
- **384.2** BharatPe live API (BharatPeX) *(blocked)*
- **370.18** Add-on install screen from a versioned manifest *(decision)*
- **370.19** Event contract for add-ons
- **370.20** First add-on: packaging-inspection note on a GRN
- **332.18** Hops reach the channel *(blocked)*
- **405.1** A channel's safety buffer is taken once, from that channel only *(decision)*
- **486.1** Connect Meta *(decision)*
- **486.2** Pull Meta ad results every night
- **474.8** Work Assistant: a file becomes PO → GRN → transfer → store receipt as one tracked...
- **474.8.1** Purchase to store: the list and New
- **474.8.2** Preview before start
- **474.8.3** Start makes the draft PO once
- **474.8.4** The job shows each step from the documents
- **370.10** Blank client to first purchase, receipt and sale without a developer
- **162.17** MFA tiers: when to require? *(decision)*
- **484.4** minn's error log: what is left after 484.1-484.3
- **370.14** Cheaper server: metering and protected till writes
- **267.7** Keep speed while the 267 items land
- **297.5** 1 lakh users
- **329.3** The full run on this laptop
- **329.6.1** Trim the partial indexes no live client uses *(blocked)*
- **313.4** Grow the server only where the load test points *(blocked)*
- **488.1** A browser refresh shows the last screen whole from its first frame
- **488.2** The live screen takes over from the copy without codes flashing
- **488.3** Opening a screen shows no "Loading…" text
- **377.4** A tap on a left-menu module keeps its menu open on a phone
- **370.6** Role Home lists assigned actions; Back restores where you were
- **353.3** Phone top bar and menu drawer
- **377.3** A phone behaves like the desktop app on every screen
- **370.5** Compact screen pilot on POS, GRN and Returns
- **353.2** Each screen fits between Safari's bars and scrolls smoothly on a phone
- **353.1** iPhone does not zoom in when a box is tapped
- **377.1** A tap on a list's code or number works the first time on a phone
- **276.20** Look-and-feel direction ("aesthetic and futuristic") *(decision)*
- **177.3** Deploy waits for the GitHub run *(blocked)*
- **177.5** The click's own gates must take about a minute *(blocked)*
- **234.6** G4 does not bump `theme-boot.js?v=`
- **265.8** G13 tries a refused push three times
- **351.7** Release click checks the handover budget first
- **351.8** Ready check compares against a fresh database
- **351.9** An edit after the snapshot no longer stops the release
- **365.7** GitHub run: split each browser budget profile across two jobs
- **450.3** The release commit names a held ask as held
- **489.1** Release and deploy what is green
- **489.2** A waiting release goes ahead of queued checks
- **489.3** Guard parts get 60 minutes, not 20
- **489.4** A click keeps the laptop awake
- **489.5** A file changed only in its imports is not a changed test
- **480.2** The server's key folder becomes `.config/wholeops_erp`, every key carried over unchanged
- **480.3** The database `custom_erp` becomes `wholeops_erp`
- **267.6** One evidence pack for what runs where *(blocked)*
- **290.2** Point-in-time recovery: archive the write-ahead log *(blocked)*
- **370.15** System health page an admin can act on
- **480.1** The Go module `custom_erp` becomes `wholeops_erp`
- **480.4** The GitHub repository becomes `wholeops_erp`
- **480.5** Every tool that names the old database, module or key folder follows
- **370.16** One-command sandbox and a screen-to-test index
- **292.2** Last task: tidy every folder and the root *(decision)*
- **292.3** Last task: code hygiene
- **292.4** Three check rounds, then close
- **352.3** One switch stops every session
- **352.4** One instruction resumes every session after the usage limit
- **442.1** Text the Telegram bot; a Claude session works on it and answers there
- **442.3** Board commands from Telegram
- **453.4** Read production logs and tables without a permission stop
- **468.6** The SOP video recorder waits its turn too
- **254.1** Guide presses Sign In itself when Edge filled the saved login
- **214.1** Guide `journey`: the whole store journey, watched and recorded at human speed
- **295.2** Hide Guide's badge on a walk
- **143.3** The same file on minn *(decision)*
- **359.1** Wholeops improvement roadmap
- **267.4** One organisation cycle through the screens, by real roles
- **472.11** SOP videos: variants, truck loading and 3PL billing chapters
- **390.1** ERP training for the owner, live in chat
- **292.1** Last task: streamline all documentation
