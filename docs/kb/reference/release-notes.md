---
title: Release notes
section: Reference
order: 25
summary: What shipped and when, generated from the build ledger so this page can't say something the ledger doesn't.
audience: everyone
last_verified: 2026-09-10
owner: documentation-maintainer
status: active
topic_type: reference
module: platform
task: Release notes
prerequisites: Authorized access to the relevant ERP task
applies_to: source registries; not release acceptance
---

<!-- GENERATED ARTICLE - DO NOT EDIT BY HAND.
     Regenerate: pwsh docs/update-docs.ps1 -Group Content -->

# Release notes

Generated from `docs/project_ledger.md`'s own Stage sections - the newest **195** of **417** entries as of this build. Each excerpt is that section's own opening paragraph, not a rewritten summary, so it reads like an engineering build log because that is what it is. Older entries, and the full detail behind any entry, including what was verified and how, are in the ledger itself.

## 2026-12-02

**"All recommended approved, build 370.8, 370.12, 370.13" - touch targets and effect lines, a closing tie-out in Guide `connected`, and per-journey bytes and time in the perf gate** *(public/styles.css, row-actions.js, view-consumption.js, view-finance.js, view-inventory-erp.js, view-oms.js, view-warehouse.js, view-documents.js, view-procurement.js, docs/qa/perf-budget.cjs and its test, docs/qa/perf-budgets.json, docs/operations/browser-performance-budgets.md, two guides; ask 370, erp-85, formerly erp-e7; 370.8, 370.12, 370.13 Done; 370.26 Needs decision; not committed)*

**"One I need for start for sales man to ppt pitch, 2nd one I need a detail pdf to share via mail." / "didn't like ppt. Make more better clear." / "Product overview is same as ppt. I need more detailed. ppt is good. overview more detailed" - a pitch PPTX for the salesperson and a 12-page overview PDF to email, both from one click** *(docs/product/sales-pitch/, ask 418, erp-c4; 418.1-418.5; not committed)*

**"yes build 396.3" - a journey's WhatsApp message that fails goes once as SMS** *(engines/crm_journeys.go, crm_send_gate.go, crm_journey_check.go, crm_timeline.go, crm_test.go, public/view-crm-messaging.js, docs/operations/crm-journeys-setup.md, user guide §9D.6, ask 396, erp-d5; 396.3; not committed)*

## 2026-12-01

**"Make one small pdf/ppt to pitch to client and for sales man to pitch to client" / "Give one bat or something to convert in 1 click in that folder and overwrites" - a sales pitch deck with a one-click PDF and PPTX** *(docs/product/sales-pitch/, ask 414, erp-c4; 414.1-414.2; not committed)*

**"I need bigger space for product list" / "no scrren changes UI with any colun or dropdown, show in pop up" / "loading is not working in grn" / "show pending po to load" / "Only that vendor po should show" - transaction screens keep their secondary groups in popups; the GRN lists only the vendor's pending POs** *(public/txn-screen.js/.css, view-procurement.js, grn-steps.js, view-transfers.js, app.js, view-stock-requests.js, view-oms-steps.js, view-einvoice.js, ask 410, erp-a4; 410.1-410.5; not committed)*

**"why am i getting this error on minn" / "why this changed template completely" - a refused read no longer blanks Sticker Printing or swaps in the built-in label** *(public/sticker-engine.js, public/view-printing.js, ask 411, erp-6d; 411.1-411.3; not committed)*

**"Make the minn sticker asthetic. it looks robotic" / "txt style" / "guide do it" / "Nothing will be italic, Make std sticker text style ... Design will be D: Comb will be C:" / "this style is not looking good" - minn's jewellery tag in a plain upright type, with D: and C: labels** *(minn data through Guide, ask 409; 409.1-409.3; no code)*

**"Change the warehose to current series of 2. & all data point in minn ... I need this exercise with out token in future" / "New one should be next, it is showing 2 still after edit" / "yes" - a store's code changed by the owner in the app, New Store's preview now skips a used number, and the Stores list shows the Renumber line** *(engines/master_codes.go, engines/regions_codes_test.go, public/view-stores.js, public/view-master-recode.js, the numbering admin guide, ask 408, erp-a8; not committed)*

**"how to crack amazon catalog and myntra catalog & inventoy and order push & pull & sync in pims & oms" / "build this." / "i need each markerplace cracked" / "this should be go to oms & pims for client" / "I want code ready only connector should br pluged to sync" - OMS takes marketplace orders shippable, and any marketplace runs by file until its API keys arrive** *(engines/channel_order_status.go, channel_file.go, channel_sync.go, connector_sdk.go, connector_amazon_flipkart.go, orders.go, marketplace.go, oms_discount_types.go, internal/server/handlers_channel_files.go, routes.go, route_capabilities.go, public/view-channel-files.js, view-oms.js, two guides, ask 402, erp-fb; not committed)*

**"image upload is done?" / "set up for r2" / "I need a folder to drop it to aut associate" - Procurement › Product Photos: drop a folder and each photo links itself by name to its design or combination** *(engines/owner_images.go, internal/server/handlers_images.go, routes.go, route_capabilities.go, public/view-images.js, view-images.css, app.js, index.html, shortcut-codes.json, four guides and the KB Procurement handbook, ask 401, erp-76; not committed)*

**"po edit is not workinf fix it. it will be like new po window before grn. GRN edit required before all stage done. before full grn completion edit required." (client-reported) - PO Edit works until the first goods receipt; a steps goods receipt stays editable until its last child posts** *(engines/transactional_validation.go, grn_steps.go, error_catalog_extensions.go, public/view-procurement.js, grn-steps.js, three guides, ask 399, erp-93; not committed)*

**"need best ui for this. its bad. think out of box show me best solution. make it look lik pos" / "Need better UI" - the till's More menu is a POS function pad and the go-live scope answers are tap choices** *(public/view-pos-extras.js, txn-screen.css, view-golive.js, config.css, two guides, ask 395, erp-37; 395.1, 395.2 Done; not committed)*

**"what to do now. explai step by step lik 15 year old" / "how to go to test mode" / "read any and confuired & test" - Razorpay test keys saved on app and the connection tested, nothing booked** *(no code; Guide `act` on app, ask 398, erp-9d; 398.1 Done, 398.2 the owner's step)*

**"how to edit tier" / "yes, build the tier rename" / "Voucher should be targeted ..." - a saved loyalty tier can be renamed, and the voucher ideas judged** *(engines/loyalty_tiering.go, internal/server/handlers_crm.go, public/view-loyalty.js, two guides, ask 397, erp-23; 397.1 Done and archived, 397.2-397.5 Needs decision; not committed)*

**"Mobile browser is not responding correctly" / "if I clicking in the left menu it is not staying to show the flying menu" - a phone's tap opens and keeps a menu, desktop untouched** *(public/app.js, public/styles.css, two user guides, Guide suite `touch`, ask 377, erp-b6; 377.1, 377.3, 377.4 Built, not verified until the owner's iPhone; 377.2 by the ready check; not committed)*

**"read the issue from shopify sync" / "yes build fix 2" - a Shopify publish names the item that has no value for one of its design's options, before anything is sent** *(engines/shopify_sync.go and its test, admin guide B.3.20, user guide master data, KB Shopify handbook, ask 394, erp-0d; 394.1 Done; not committed)*

**"Only summary will show discount clearly" / "all product, group of desgin or combination. bulk upload for that" / "multi store selection, region wise, statewise, all store" - the till shows discounts only in the Savings box; Applies To names its choices and the lists get a search; one store picker with All, Region, State or ticked stores wherever several stores are chosen, reports and dashboards included** *(public/view-pos.js, view-documents.js, view-store.js, view-pickers.js, view-stores.js, view-reports.js, view-dashboards.js, view-api-access.js, store.css, engines/report_store_scope.go and its test, report_registry.go, dashboard_datasets.go, dashboard_kpi_contract.go, kpi_live_confidence.go, store_access.go, migration 389_2, admin and user guides, asks 387-389, erp-8c; 387.1, 388.1-388.2, 389.1-389.5 Done; not committed)*

**"build all" - roadmap phases 2 and 3: role Home actions, saved views, one exception queue, first-sale setup, import preview, metering, health page, sandbox, and an add-on platform whose first add-on writes a packaging note on a GRN** *(ask 370, erp-e7; not committed)*

**"add price in sticker screen" - Print Stickers shows each line's MRP** *(engines/sticker_document_source.go and its test, public/view-printing.js, user guide §7A.1, ask 393, erp-db; 393.1 Done; not committed)*

**"ERP screen is fluctuating a little" - a refresh no longer blinks the left menu** *(public/app.js, ask 391, erp-14; 391.1 Done; not committed)*

**"Need bharatpay integration" - BharatPe was already integrated; the missing check now lists till UPI bills no statement confirms, and BharatPe's own API waits on the owner** *(engines + guides, ask 384, erp-62; 384.1 Done, 384.2 Blocked; not committed)*

**"guide create one item offer and bill offer and show me to apply" - Guide's offer demo, run live while the owner recorded** *(Guide suite + release gate, ask 378, erp-8c; Done, not committed)*

**"Build this" - the runs waiting on the owner: restore drill passed, D00008 found, GUIDE area off, the Nov 3 file stopped by a duplicate category** *(live runs + deploy script + operations docs, ask 380, erp-b5; three Done, the rest back with the owner; not committed)*

**"Suggestion is not coming, Is it not correct practice? if yess, need this" - the till's Mobile box says when no customer matches** *(public + guides, ask 382, erp-8b; Done, not committed)*

**"Build this" - the four small items nobody held: allocator gap, Ask's own model, PrintBridge beside QZ Tray, the LD0801 line** *(engines + public + PrintBridge agent + guides, ask 379, erp-f0; all four Blocked on the owner or real runs; not committed)*

**"Where is the doc for this. I think what is required from me a simple doc required step by step" - the owner checklist as numbered steps** *(docs only, ask 381, erp-c3)*

**"Build this" - the four items called decisions: 276.20 look preview, 51.1a one-paste runner** *(preview page + local script, no app code, ask 383, erp-0a; 276.20 Needs decision, 51.1a Blocked on the owner)*

## 2026-11-30

**"Design search is not working" / "I can order by anything" / "planning should be a group" / "Pick can be without anything" / "everything in all screen all detail, order# matrix ... like 11 year old" / "how to fix this" (Pickup: unsupported courier provider "GUIDE") - item search, menu groups, item detail everywhere and by-hand courier steps** *(engines + server + public + store app + guides, asks 371, 373-376, erp-32; all Built, not verified; 371.3 waits on the owner's read-only script, 376.3 on the owner's OK for a write on app; not committed)*

**"Build all" - the items left open after 0.34.0: stock in transit in the books, the order-dependent finance test, the till's Savings and More… panels, sticker lines to their roll's printer, the last long number series on app, and a live trial of the stop and resume commands** *(engines + server + public + guides, ask 367; 340.17, 365.8, 358.1-358.4, 362.2, 337.6, 352.5 Done; 352.3, 352.4 Built, not verified)*

**"All approved recommened one" / "Continue" - the five open points after 0.34.0: GitHub's browser budgets as one job per run, the report catalog split, the heals checked on both clients, alerts to Telegram** *(release scripts + KB + ops docs, ask 366; 365.5 and 366.1 Done, 365.7 Built, not verified, 366.2 Needs decision, 26.2.2 Blocked; not committed)*

**"Reduce the barcode length to 6 in app and minn guide" / "Earring will be 6 and other will be 8" / "If not build it" - barcode length per client and per category, and a heal that shortens existing barcodes** *(engines + server + public + guides, ask 368; 368.1, 368.3 Done; 368.2 waits on release, deploy and the owner's OK per site)*

**"Once all release and push done, Clean up c drive ... All approved ... but wait untill release" - C: from 35 GB to 112.8 GB free** *(outside the repo, ask 364; 364.1 Done)*

**"Add design number and combination id in all erp's screen ... POS search should work with design and combination color polish size barcode everything" - Design No and Combination ID on every item table and the sticker page; the till's universal search and Search by** *(engines + server + screens + guides, ask 363; 363.1-363.5 Done and archived; not committed, held)*

## 2026-11-29

**"Build phase 3 and redraw what is required" - OMS hopping plan phase 3: store opening hours, and store pickup with ship-to-store** *(engines + server + screens + guides, ask 355; 332.15-332.16 Done and archived; not committed)*

**"For earring need to buy square ring ... which printer I should buy cheap one ... I need two printer" - earring label stock and two sticker printers, checked against the PRN Square design** *(docs only, ask 362; 362.1 Done, 362.2 Needs decision)*

**"Continue with all remaining 340 items" / "continue" - TDS under the Income-tax Act 2025: deposits with approval and challan, Form 140 and Form 131** *(engines + server + public + guides, ask 340; 340.8 Done; not committed, held)*

**"Continue with all remaining 340 items" - a payment run waits for approval, and each bill is paid when the bank confirms it** *(engines + server + public + guides, ask 340; 340.12 Done; not committed, held)*

**"Entire accounting needs to be automated ... approved one by one or in one click" / "All recommended, go ahead" - approve-all as one batch, waiting approvals on Home, profit and loss in the balance sheet's equity** *(engines + server + public + guides, ask 340; 340.1, 340.2, 340.6 Done; not committed, held)*

**"348.4 approved as recommended, build it" - Inventory Valuation and Stock Ageing get a Store filter and keep a store-limited user to their stores; Ask passes the store** *(engines + guides, ask 360, first numbered 356; 348.4 Done; not committed, ships with ask 347)*

**"Need to download pdf and share ... all doc and individual module wise. & Our api module should work seamlessly. Never failing" - API docs as a PDF, one module per section, and a test that every documented call works** *(server + frontend + docs, ask 341; 341.1-341.3 Done; not committed)*

**"build next 10 open items" - the goods receipt line finds an item typed by name; seven open items verified and closed** *(frontend + tracker, ask 356; 356.1 Done, 356.2 Not started; not committed)*

**Wholeops improvement roadmap** *(ask 359)*

The roadmap records the POS cancellation retry and legacy-bin Heal attribution findings, both awaiting isolated runtime checks. It proposes a compact-screen pilot on POS, GRN and Returns, faster browser and server paths, measured operating cost, guided admin setup and an isolated developer sandbox. The first partner add-on uses the existing API and event foundations to attach an inspection note to a GRN. The roadmap specifies measurable acceptance and assigns the existing load, finance and release work to its current owners. This ask covers the plan.

**"see if thing we can use or already using" - an Instagram reel and Anthropic's "Prompting 101" talk, checked against the ERP: nothing to build** *(docs only, ask 357; 357.1)*

**"I need smart information about industry. Search what to know about org. How much in, worth, where, how to strategise, Any query by user should be able to answer." - Reports › Ask: a typed question answered from the client's own reports, plus dated industry notes, with no AI model** *(engines + server + screen + guides, ask 348; 348.1-348.2 Done and archived, 348.3 Not started, 348.4 Needs decision; not committed)*

**"Need more helpful one. It should help the user easily like sql/java auto suggestive table and query" - the Query plan box suggests the client's tables, columns and SQL words while typing** *(engines + server + screen + guide, ask 349; 349.1 Done; not committed)*

**"centralised controlled for asking progress/time. controll stop ... How to resume in 1 click or instruction" - a ready check per piece of work, one board of every session, one stop switch, one resume** *(release scripts + hooks + commands, ask 352; 352.1-352.2 Done, 352.3-352.5 Built, not verified; not committed)*

**"I need suggestion everywhere for example in scheduled report" - every box that names a record, a report or a user lists the matches as you type** *(engines + server + screens + guides, ask 350; 350.1-350.3 Done and archived; held in release/hold.txt)*

**"Read last telegram message ... its not smooth all. Make it mobile browser comparible as well" - the ERP in a phone's browser: no zoom on tap on an iPhone, screens fit between Safari's bars, swipes stay in the page** *(frontend + guides, ask 353; 353.1-353.3 Built, not verified; not committed)*

**"build next 10 open items" - the tier check reads one running total; OMS and WMS actions refuse another store's record; two built items closed** *(engines + server + guides, ask 344; 297.4.1, 319.3, 73.B.7, 332.17 Done; held in release/hold.txt)*

**"All recommended approved for 323.8 and 323.9" - stock that crosses legal entities books an intercompany sale and purchase at cost on each transfer receipt** *(engines + guides, ask 345; 323.8 Done, 323.9 closed with no build; not committed)*

**"All recommended approved, build phase 2" - OMS hopping engine, phase 2: Best Score strategy, hop report, store scorecard** *(engines + guides, ask 343; 332.12-332.14 Done; not committed)*

**"319.8 per business approved, build it" - a bin code names one bin in the business; a Heal renames the bins two stores share** *(engines + guides, ask 342; 319.8, 342.1-342.2 Done; 342.1 in 0.33.0 candidate 0d55c8f, the heal held with ask 346's data_healer.go)*

**"Once all done push all relase all" / "Urgent release" / "push all & release" / "Its been 40 min why it is taking this long? How to prevent this" - 0.32.0, then 0.33.0, live on app and minn; guards before the push, budgets in parallel** *(release + .github + docs/qa + engines, asks 327, 333, 335; 327.1, 333.1-333.2, 335.1-335.4)*

**QA findings pasted ("Cross-store action authorization ... Bin operations can affect another store") / "need to fix once release is done. wait untill done" - warehouse, shipping and count actions refuse another store's record; a bin code two stores share stays in its store** *(engines + internal/server + guides, ask 336; 336.1-336.4 Done; 319.8 needs the owner; not committed)*

**"Prefix bill all changes store to store" / "It will change once I change store right in top" - OMS numbers follow the store: orders with no store take the top store, manifests and packages get series** *(engines + internal/server + db/migrations + public + guides, ask 337; 337.1-337.5 Done, 337.6 needs decision; shipped in 0.33.0, c1a25a9)*

## 2026-11-28

**"Do all in this laptop and same server" / "But test it out" - many tenants on one server tested on this laptop: 200 users pass, 480 and 2,000 fail on query planning** *(cmd/journeylab + engines + db/migrations + docs, ask 329; 329.1-329.8; shipped in 0.32.0, 77a4e23)*

## 2026-11-29

**"All recommended approved & Builldall of above" - inventory planning built: one nightly network run with forecast, safety stock, redistribution and the planning pages** *(engines/ + internal/server/ + db/migrations/ + public/ + guides, ask 331 on ask 323's plan; 323.3-323.7, 323.10-323.29; not committed, held)*

**"read and pln & Build all of above" - OMS hopping engine, phase 1: a store's reject moves the order through the allocation rules** *(engines/ + internal/server/ + public/ + guides, asks 325 and 332; 332.1-332.11, 325.1-325.2; shipped in 0.32.0, b50da58)*

## 2026-11-28

**"How can i get notification in mobile once relese done?" - Release and Deploy message the owner's phone on Telegram** *(release/, ask 334; 334.1; not committed)*

**"Read all the logs see what error came in minn fix it all" - minn's logs read; System Status no longer says backups and drills are missing** *(engines/ + internal/server/ + public/ + deploy/ + guides, ask 330; 330.1; not committed)*

**"Read the telegram folder and fix the template for minn" - minn's jewellery tag barcode ends before the fold** *(minn data through Guide, ask 328; 328.1; no code)*

**"build next 20 untouched items to build" - 13 defects found with Guide on a local copy of HEAD; 11 fixed, 2 wait on the owner** *(engines/ + public/ + admin guide, ask 319; 319.1-319.13; not committed)*

**"start building all of above" - import lookups read the key; an import survives a crash at every step and one real kill** *(engines/ + cmd/journeylab/ + guides, ask 317; 313.2, 313.3, 313.3.1; not committed)*

**"All recommended approved, build 297.5 and 297.8" - the report catalog answers 304, and journeylab sizes the server for 1 lakh users** *(internal/server/ + public/ + cmd/journeylab/ + guides, ask 318; 297.5, 297.8; not committed)*

**"Need a UI where store wh can request in in ui & accept order & proces & dispatch it. or auto trigger" / "Order means inventory request for any case, I need submenu of request reason or can be text like advance order..." - stock requests between locations and a sourcing engine** *(engines + server + public + guides, ask 324; 324.1-324.4; released in 0.32.0, c37bcd9)*

**"Now we have plan throughly the inv planning. I have a recomendation & books to gather knowledge & build this." - the inventory planning plan** *(docs only, ask 323; 323.1-323.30)*

**"How to avoid this kind of things? clash" / "Fix it" - a sidebar menu and a page's drop-down list are never open together** *(public/app.js + user guide, ask 326; 326.1; release 0.32.0, c37bcd9)*

**"see if anything helpful to build" / "Build it" - a reel's 19-point security list, checked against the ERP; the one gap, a guard on SQL built from text, is built** *(internal/securityscan/ + docs, ask 322; 322.1; not committed)*

**"1 click/ meessage it will do all steps" / "It will do you waant print. yes will print" / "buld that" - the bulk PO upload sends the stock on to a store and offers the stickers** *(internal/server/ + engines/ + public/ + guides, ask 320; 320.1-320.2; not committed)*

**"pim has 5 open itm cabe built" - PIM's open items are built; Shopify now drops a removed recommendation list** *(code + guides, ask 321; 321.1)*

**"See the latest image why there is a gap in sequnce of comb id" / "Bulk upload is not working in Min properly ... It should accept and auto fix in erp" - the upload reads bills as a person would** *(internal/server/ + public/ + guides, asks 315 and 316; 315.1, 316.1-316.4; not committed)*

**"Read all and plan below problem statement" - the scaling and recovery plan** *(docs only, ask 313; 313.1-313.4, refines 297.5 and 297.8)*

**"Can you learn something for erp" - Zerodha's Blobasaur, checked against the ERP: nothing to copy** *(docs only, ask 314; 314.1)*

## 2026-11-27

**"approved" - Security Events is five pages under Settings › Monitoring** *(public/ + guides, ask 311; 311.1-311.2, closes 288.3; not committed)*

**"fix it  what is open from above" - a list the user leaves is not a server error; point-in-time recovery still waits for the owner** *(internal/server/ + admin guide, ask 312; not committed)*

**"Analyse the telegram folder and see why min is faciling issue" / "Fix it from here" / "read the log of error for min and see how to fix from here" / "Set up everything from here" - minn's stickers go to the store PC's DP27** *(minn data + public/, ask 310; 310.1-310.2)*

**"Once all activity done, push all release all. Wait for all developement to finish" - 0.30.0 and 0.31.0 live on app and minn** *(release/ + internal/server/ test, ask 308; 308.1)*

**"Is the printer page is better/best for increasing and zoom in and config wise..." / "Printer will be handed over. All should be checked and closed." / "Text style, I need world class" - the LD0801 round shipped and closed, all but the real print** *(public/ + release/ + Guide, ask 289 with ask 286; 286.1-286.3, 289.1-289.3, 275.2)*

**"Is the erp is lightweight for browser? It should work in very kbps speed of internet... If User bulk upload 1Cr row also it should not fail..." / "All recommended approved, build all" - no hard refresh after a deploy, the 2G profile, the tab's footprint, a Tasks bar for long work, imports of any size** *(engines/ + internal/server/ + public/ + db/migrations/ + release/ + guides, ask 297; 297.1/297.3/297.6/297.7 in release 0.30.0, 297.2 in release 0.31.0)*

**"What is open, no one is working start building next 10 itesm" - the Stores screen, print logs on local days, empty-list text cut, CRM Ready to send as its own page** *(engines/ + public/ + guides + KB, ask 309; not committed)*

**"Paid algorithms course ($5); its terms forbid reuse- Is it required? I can get a book" / "& Above each and everypoint approved build it" - point-in-time recovery, the version check on every edit, and "How it works" pages in Help** *(deploy/ + engines/ + internal/server/ + public/ + KB + guides, ask 305; not committed)*

**"Fix open items" - what ask 298 left open: a stale dashboard load, the emailed dashboard's read check and % format, the code map** *(engines/ + internal/server/ + public/ + guides, ask 307; not committed)*

**"Not alllowing me to create new product type" / "I can't any product detail. I want to see everything expaned design number, comb id , color and all attrubute price" - a picker offers "+ Create" beside close matches, and the item grid keeps room for its lines** *(public/ + guides, asks 303 and 304; not committed)*

**"I need proper dashbaord for each sales and all" / "Dasbord with number and visulation. It need control to whom it will be show at role level." - four ready-made sales dashboards on one all-channel dataset, and a role choice for every ready-made dashboard** *(engines/ + internal/server/ + public/ + guides, ask 298; not committed)*

**"This is not looking good this hyper linke in PIMs make better" - PIM Home's setup path as numbered step tiles** *(public/, ask 302; not committed)*

**"All recomened" - Home first in every module with tiles or queues, one job per page in Expenses and PIM My Work, and "one page, one job" in the constitution** *(public/ + guides + KB + CONTRIBUTING.md, ask 300 on ask 284; not committed)*

**"Guide walk me through PO to bill. I will record it also." / "I need store master build that." - Guide's live purchase-to-sale walk on app, and a plan for a Stores screen** *(Guide in ~/dev-tools/guide + tracker, asks 295 and 301; not committed)*

**"No dropdown should show like this. Go rhrough each page guide and tell them and If you can do with out guide also fine." - every suggestion box uses the app's own menu, not the browser's black popup** *(public/ + store app + user guide, ask 294; not committed)*

**"How to create offer group?I should be naviagted from here. & Each naviagtion should open new tab right?" - the offer form links to the Product Group list in a new tab** *(public/ + admin guide + Guide, ask 296; not committed)*

## 2026-11-26

**"Build all of above" - columns each user chooses, one-line rows with a ⋯ menu, short empty lists, one type scale and Home tiles** *(lists + shell + styles + guides, ask 280; not committed)*

**"Each and every page should behave like a river ... 10% to 1000%. No issue" - summary tiles keep words whole at any zoom; the fit suite now catches a broken word** *(public/ CSS + JS + Guide, ask 287; not committed)*

**"Switch MFA to Report on app, write it to minn" - two-factor for sensitive actions now reports on both clients** *(production setting, ask 293; no code)*

**"See what is usefule. Keep knowledge. We can use or build bring it" (three learning sites) - system design lessons kept, two gaps found** *(docs + tracker, ask 290; not committed)*

**"the alert URL ... the offsite storage credentials and the second copies of the key files; the devices for 267.5; running the script that drops the 4 scratch databases; Build above" / "MFA ... Why required? Why disabled?" - scratch databases dropped; the rest needs the owner's accounts, devices or word** *(local Postgres + tracker, ask 291; not committed)*

**"Can erp be made more lightweight and optimized" / "All recommended approved, build all and don't loose feature." - comments stripped as served, lighter idle workers, abandoned queries stop in Postgres** *(server + workers + db driver + guides, asks 283 and 285; not committed)*

**"See telegram. Print quality is not premium. Make it more premium ... It should left aligned barcode text can be center. MRP and Item alias swap. & The Right side text alos one alignement" - a darker, crisper Seznik tag on one grid, and a way for saved templates to take it** *(sticker engine + studio + guides, ask 286; not committed)*

**"OMS home required. Order will show only order. Its for all module. One page will have only one pages required field nothing else" - OMS Home, Orders as a plain list, PIM task counts on the PIM Dashboard** *(screens + guides, ask 284; not committed)*

**"Healer done. Print stikcer from app" - one real sticker from app on the LD0801 after the Data Healer** *(Guide on app, ask 282; no code change)*

**"278.1 ... Recommended (a) ... 278.2 ... Recommended (a) ... Build approved" - a new client's Accountant from its template; HR Manager reads and writes pay fields** *(roles + sensitive fields, ask 279; not committed)*

**"Anything open which is buildable" / "Which are not build being build by other session" - open list checked; nothing buildable left without the owner, two items closed from GitHub evidence** *(tracker only, ask 281; not committed)*

**"Built all of above approved all" - the exchange-price guard, production evidence and the cross-origin switch, and every Guide journey run by its own roles** *(returns engine + production + Guide, ask 278; not committed)*

**"Guide walkthrough all screen and see if the all columns are visible properly in all the url" - column visibility and UI/UX walk of every screen on minn, findings filed for review** *(Guide on minn + QA record + tracker, ask 276; not committed)*

**"Data headel fix. Fix loading issue identified." - Data Healer's Item column no longer looked up as items; Guide pacing ruled out for the minn "Loading..."** *(public/view-data-healer.js + tracker, ask 277; not committed)*

**"Guide test agin and lets handover to minn owner" / "After feedback apply is not working" - minn's LD0801 at the new shift, and Fix from photo answers each press in its dialog** *(Guide on minn + print-check.js + guides, asks 270 and 275; not committed)*

**"All approved recommedation" - sales velocity counts Sales Invoices, less their returns** *(engines + guides, ask 274; not committed)*

**"Make the ERP great. Think out of box and see what can be imporved. Make best. Plan and implement." - move stock before buying, the last price on every PO line, a guard on selling below cost, and a faster velocity read** *(engines + planning/PO/till screens + guides, ask 273; not committed)*

**"Upload the PO in mine then minn" - the client's 2nd purchase file received and moved to the store, ready to bill, on app and minn** *(data only through Guide, ask 271; no code change)*

**"Allow billing in combination also. Search with design or combination and show barcode and select and do billl" - the till bills a combination found by its design no.** *(list search + availability + view-pos.js + guides, ask 272; not committed)*

## 2026-11-25

**"Billing and Shipping add will be same as TOP store selection" - a new PO's addresses start as the top-bar store** *(view-procurement.js + guides, ask 268)*

**"Push and deploy all if nothing is pending to build" - release 0.29.0 (9db21d3) deployed to app and minn** *(release scripts + securityscan + styles.css + one test, ask 265)*

## 2026-11-24

**"Why it is printing so much when i connected printer" - PrintBridge refuses a print to a printer that is off or unplugged instead of letting Windows hold it** *(PrintBridge agent 0.3.3 + public/downloads + guides, ask 249; not committed, held from release)*

**"Make it more smarter, not working" - Fix from photo reads a Line up, the alignment test or the label's own print, not only the check label** *(print-align.js + print-check.js + sticker-engine.js + tests + user and admin guides, ask 257; not committed)*

**"finish it" - the rest of 232.1: twelve KB pages reviewed against the app, the handover back under budget, and release G7 stops on what CI's doclint stops on** *(12 KB pages + handover + developer-setup + doclint message + release G7, ask 264; not committed)*

**"Rename all thos QZ as well" - no "qz" names left in the code; old names keep working where an install depends on them** *(renamed Go/JS files + routes + settings + one migration + one heal + guides + release gate + Guide tool, ask 263; not committed)*

**"Need multi tender & need Tender master to add" / "Need remarks" - split payment and Add tender in the till's Payment Mode box, and remarks on a bill** *(one handler + two engine files + three JS files + tests + user and admin guides, ask 260; not committed)*

**"Show only in one not non inv one" / "Show qty avl as well in the selctn" / "throw error if inv not avl" / "after loading/scanning" - the till sells only what is in stock here** *(engines + one handler + two JS files + test + user guide, ask 262; not committed)*

**"I need city Master after State selctuon. Else cane typed also. Samefor pincode after state can be typed also. Size not required. ..." - City and PIN lists on the customer form; a shorter till form** *(one JS file + shipped PIN directory + generator + guides, ask 261; not committed)*

## 2026-11-23

**"Alredy number typed don't ask number agin. Prepolulate nmber" - the till's New customer form starts with the number already typed** *(one JS file + user guide, ask 259; not committed)*

**"Why QZ is mentioned in checklist. No where QZ should be there as in code as we eliminated aqz from erp. if marketplce rqd then fine keep it" - QZ Tray taken out of everything a user reads** *(two JS files + one Go string + guides + KB + trackers, ask 258; not committed)*

**"so many are crossed in checklist and why present. Move to archive which is done" - every Done item moved out of the live tracker** *(trackers only, ask 256; not committed)*

**"Build all of above" - then "Add in above, Report and all transaction also should sync seemlessly. Means each table should be updated properly.": the lag and code-quality fixes built, and every multi-table write swept so stock, money and logs save together** *(engines + db + one migration + phone pick + guides, asks 252 and 253; not committed)*

**"Read through erp each code and see what can be lagging erp. I need code expert." - then "issue 1st, lighter weight ... proper error displayed in all error, module interconnection, never failing inventory management, smooth UI": a code review for lag and code quality, 8 findings filed, nothing changed** *(review only, asks 248 and 250; tracker only)*

**"Build next 20 items" - a second Guide bug hunt on the working tree: 4 real defects found and fixed** *(navigation + stickers + expense claims + OMS Ship + guides, ask 246; not committed)*

## 2026-11-22

**"Build next 20 items" - a Guide bug hunt on the working tree: 14 real defects found and fixed** *(reports + settings + WMS waves + CRM/HR/stock screens + list sweeps + guides, ask 245; not committed)*

**"Build next 20 items approved all and recommened all" - the phone view switch meets its budget, and the whole browser and server gate is met on the release evidence** *(Home screen + budgets file + trackers, ask 244; not committed)*

**"build next 20 open items", then "approved all" - Guide's write runs on app, PrintBridge down timed on the real agent and fixed to 9.5 s, a real Line up strip printed** *(qz-print.js + two printing guides + Guide suites, ask 243; not committed)*

## 2026-11-20

**"Start building next 20 items. all approved and all recommened" - phone first paint meets its budget, two reports and a screen verified on app, the PO setup guide checked, Guide's PIM run cleans up after itself** *(app shell + PO guide + Guide suites, ask 242; not committed)*

## 2026-11-19

**"Once all build done push and deploy" - 0.28.0 released and deployed** *(release fixes + guard list + tracker, ask 240; d6c4fa9 live on app + minn)*

**"Build next 10 item all appproved recomeded. Dont ask anything just build" - Trusted Types trial behind a flag, browser budgets and journeys made on GitHub for every candidate** *(server header + release gate + release.yml, ask 241; shipped in 0.28.0, the J5 fix not committed)*

**"fast it fast on processing all approved and all recommnded" - lists draw 20 rows first, a lighter phone boot, a faster first search key, G4 bumps every shell script** *(app shell + 3 screens + release script, ask 238; not committed)*

**"compete buildanble next 10 items" - a deleted GRN stops counting, the GRN MRP click, deleted records leave the reports** *(engines + GRN steps screen + guide, ask 239; not committed)*

## 2026-11-17

**"Fix 232.1 and approve the 205.24 write walk and Fix all the above issue and Fix the open items" - CI test fixes, the 205.24 walk, a Workbench bug, a faster G4c** *(tests + release scripts + PIM screen, ask 235; not committed)*

**"Fix all the issue" - each extra print checked to its own printer** *(Guide suite only, ask 236; no repo code change)*

**"Once they finish start working." - perf budgets re-baselined, two layout shifts fixed** *(app shell + CSS + ratchet, ask 233; not committed)*

**"Take necessary action. and build all approved all. release" - 0.27.0 released and deployed** *(release fixes + tracker, ask 232; 584eebd live on app + minn)*

**"Build all the pending above approved recommeded" - Share module API stays Admin only** *(test + KB, ask 228; not committed)*

**"Build next 40 open items" - API access verified end to end, nine bugs fixed** *(public API handlers + key engine + screens + tests, ask 226; not committed)*

**"Fix that as well" - module-route webhook events, APIKEY-0512, extra prints checked** *(middleware + engines + tests + Guide + guides, ask 227; not committed)*

## 2026-11-16

**"build 7" - a live print bug found and fixed, the till's print dialog and Guide's key verified** *(print rasteriser + release gate + Guide suites, ask 225; not committed)*

**"start building next 20 open items" - merged masters move inside line lists, the sticker manual checked against the app** *(master merge + guides, ask 223; not committed)*

**"fix bugs" - the till and scan fixes verified by the Guide journey** *(verification + Guide suite, ask 221; not committed)*

**Knowledge Center pictures get their own budget** *(docs generator + release budget + doclint + standard, ask 222; not committed)*

**"Start next all open next 20 items" - till fixes, B2B till bill IRN, report business day, wrong password keeps you signed in** *(POS + e-invoice + reports + sign-in, ask 220; not committed)*

**"Push all and deploy" - release 0.26.0, deployed to app and minn** *(release + deploy + cold-core and test fixes, ask 219)*

**Every transaction screen has its own lesson, and every module a picture** *(KB handbooks + KB build + guides + Guide suites, ask 217; released in 0.26.0)*

**Best-practice POS: B2B bill, GST cash/PAN rules, three discounts, every standard offer, Sales History, online bills and returns at the till** *(code + migration + tests + guides + Guide suites, ask 215; released in 0.26.0)*

**PrintBridge in its own public repository, the build signs it once a certificate exists, and Test alignment on paper** *(PrintBridge repo + build script + real print, ask 218; released in 0.26.0)*

**Data Healer rule in the constitution, and Guide's key set live** *(constitution + PR template + production config, ask 216; released in 0.26.0)*

## 2026-11-15

**Screens hold still when you type or click - every screen walked, all three roles** *(front end + guide + Guide suite, ask 200; released in 0.26.0)*

**Switch paper, template and printer for one print - at Print, the till and Reprint; profiles by B2B / B2C and user** *(code + migration + tests + guides, ask 213; released in 0.26.0)*

**Data Healer > Past names: change an item's name on documents already made, without SQL** *(code + tests + guides, ask 211 with 201.4; released in 0.26.0)*

**PrintBridge: "did not print" in seconds, no wake-box, and a security review - agent 0.3.2** *(ERP + PrintBridge agent + tests + guides, asks 209 and 212; released in 0.26.0)*

**Help opens the Knowledge Center at your screen's lesson: What, Why, Use case, How, with pictures** *(front end + KB + guides, ask 210; released in 0.26.0)*

**Data Healer: one-time fixes old records catch up through, starting with Item aliases** *(code + migration + tests + guides, ask 207; released in 0.26.0)*

**System Errors becomes a fix list: real faults only, one row per fault, Copy for fix and Resolve** *(code + migration + tests + guides, ask 206; released in 0.26.0)*

**Each screen's short code beside its name in the sidebar menus** *(front end + guides, ask 208; released in 0.26.0)*

**API access for every module, limited by module access - research and plan** *(plan only, ask 205; released in 0.26.0)*

**"Push all and deploy all" - release 0.25.0 once every session was done, deployed to app and minn** *(release + deploy + pipeline fixes, ask 204)*

**"Build everything. All approved" - every buildable open item: SaaS packages and billing, passkeys, tax rules from official sources, Unicommerce, the role checks Guide found, and the owner checklist** *(code + tests + guides + docs, ask 193; shipped in 0.25.0, §379)*

**OMS picks and packs by typed SKU without a barcode; Guide runs PO → GRN → transfer → bill on app** *(code + tests + guide + Guide suites, asks 197 and 198; released in 0.25.0, 53af64d)*

**A short item alias on stickers, the item name from Category + Type, and combinations named by their item name** *(code + migration + tests + guides, asks 199 and 201; released by 0.25.0)*

**A short code for every menu screen, and a switch to turn codes off for a client** *(code + tests + guides, ask 202; released in 0.25.0, 7c43c56)*

**"Build all recommended" - search on very large masters, the panic button off Activity Log, the cold-load gate re-run and three more connected-organisation journeys** *(code + tests + guides + docs, ask 192; NOT COMMITTED)*

**"start building all next 40 itms" + "all recomennded approved" - 37 buildable items: the Customer-create migration, CI that always tests, jobs capabilities, a strict style CSP, a second-replica job test, an API access page, and the doc and walk items** *(code + tests + guides + docs, ask 191; NOT COMMITTED)*

## 2026-11-14

**"Build above pending all approved" - what ask 178 left open: Forgot password from the sign-in screen, a second-admin document's own APPROV code, the ten doclint findings that stop release G7, 57.26's browser walk, and the approved dead-code list where its files were free** *(code + tests + guides + KB, session erp-0f, ask 186; NOT COMMITTED)*

**"Clean up" + "Build half and give me a prompt to build rest 50%(now)" - the first half of ask 187: the local dev data cleaned up, guard tests first, a faster test database on GitHub, a certificate check at deploy, a security-change acknowledgement at release, and every hook naming who it acts for** *(release scripts + CI + code + tests + SDK, session erp-e0, ask 187; NOT COMMITTED)*

**"Build half and give me a prompt to build rest 50%(now)" - the second half of ask 187: QA, UI, Docs and TEN items sorted into buildable, gated and decision; the re-code tool's guide paragraph, sections that keep their rows while they reload, a camelCase field-name fix, and the open decisions with a recommended answer** *(code + tests + guides, session erp-ba, ask 188; NOT COMMITTED)*

**"Build all untouched next 30 items" - PIM, PROC, INV, PRT, CHN, DATA and CFG: a media rule exception that a second person approves, master merges through approval, a registers step on the setup path, till number series for offline bills, one badge per setup-path step, and three decisions with a recommended answer** *(code + tests + migrations + guides, session erp-fa, ask 179; NOT COMMITTED)*

**"C is getting filled. See what we can clean up" - C: from 22.6 GB to 48.7 GB free** *(machine clean-up, no code, ask 181)*

**"I got the new printer, guide test in now" - the new label printer does not take TSPL** *(test only, no code, ask 182)*

**"all recommended" / "Build all don't ask/wait for approval" / "Complete al" - ask 175's decision batch built as recommended: the shipped bootstrap accounts closed, ten screen and save fixes, approval delegation and reminders for every document, the capability checks filed, and every stock ledger line keeping its UOM, cost, price and tax** *(code + tests + migrations + guides, session erp-70, ask 178; NOT COMMITTED)*

Detail is in the tracker under each item id and the ask 178 run header.

**"Recent not required in home. Home is for Dashboards Not shortcuts" - Home loses its Recent list and its quick-action tiles** *(code + guides, ask 180; NOT COMMITTED)*

Detail is in the tracker: the ask 180 run header in the Asks log and 180.1 in *RPT › Dashboards & home*.

**"Once all pushed and deployed start building all the open items" - FIN, TAX, HR, MFG, ASQ and RPT: the gaps left on ask 170, receivable and payable accounts by party group, a cash position, travel requests, corporate cards, field visits, help articles and instrument calibration, and every ask-170 item verified** *(code + tests + guides, session erp-57, ask 176; NOT COMMITTED)*

Detail is in the tracker under each item id (now in the archive) and the ask 176 run header.

**"Why it is taking so much time?" / "i need is 1 min all should be done" - the release suite moves to GitHub's machines and the click's own gates are cut** *(release scripts + CI + guides, session erp-5c, ask 177; NOT COMMITTED)*

Detail is in the tracker: 177.1-177.7 in *OPS › Release pipeline & gates* and the ask 177 run header.

**"Once al push and deployed start build" / "All open items" - TEN, SEC, PLAT, UI, OPS, QA and DOC: what 0.24.0 proves is closed, one decision batch with recommended answers, hidden fields kept off prints and filters, a consent-withdrawal test, and the budgets re-run on a quiet machine** *(code + tests + guides, session erp-70, ask 175; NOT COMMITTED)*

Detail is in the tracker under each item id and the ask 175 run header.

**"push & deploy all" - release 0.24.0 (bfd0ff0) and its deploy to app and minn** *(release + deploy, session erp-5c, ask 174)*

Detail is in the tracker: 174.1 in *OPS › Release pipeline & gates* and the ask 174 run header.

**"Start building next 20 item. Include from prev which was left in half way" - eight decisions built as recommended (a read-only mode, an encrypted evidence pack, buyer e-mails dropped after delivery, no takeover of an unrecorded command claim, the store cut on two old reports and the payroll export), the loyalty spend served by an index, PO and transfer-in line upload, security friction measured, a privacy-requests screen, and two more replayed commands in the E8 journey** *(code + tests + guides, session erp-2b, ask 173; NOT COMMITTED)*

Detail is in the tracker: the ask 173 run header in the Asks log, and each item named below in its sub-module.

## 2026-11-13

**"Start buildng all this. Carfully build I am building parallely other things" - every open FIN, TAX, HR, MFG, ASQ, RPT and PRT item: line-level ledger rows, bank part-matching and files, leases, CWIP, impairment and revaluation, maintenance cost and meters, production confirmations, scrap and WIP costing, lot genealogy, AQL sampling and supplier SCARs, positions, recruitment, exits, disciplinary cases, certificates, calibration, slab TDS / LWF / ECR / 24Q, benefits, salary revisions, a manager's team view, people analytics, holiday calendars, expense limits, staff advances, timesheets, milestones, project revenue, service SLAs, GSTR-1 / 2B files, export under LUT, retention policies, staff and vendor erasure, a masked sandbox copy, a data-quality queue and import load order** *(code + tests + guides, session erp-e9 / erp-d7, ask 170; NOT COMMITTED)*

Detail is in the tracker: the ask 170 run header in the Asks log and 170.1-170.43 in their sub-modules (FIN, TAX, HR, MFG, Assets, Quality, Data).

**"Use in optimal way where laptop is not getted heated up" / "this first priciple for building in the project" - building without overloading the machine becomes the constitution's first principle** *(docs + local settings only, session erp-71; NOT COMMITTED)*

Detail is in the tracker: the ask 172 run header in the Asks log and 172.1 in *OPS › Repository & developer tooling*.

**"Once all built mark done and keep in archive list" / "Clean up all temp file for the project" - the first archive pass, a disk clean-up, and both as rules after every task** *(docs + local machine only, session erp-0b; NOT COMMITTED)*

Detail is in the tracker: the ask 171 run header in the Asks log, 171.1-171.2 in *DOC › Engineering docs & trackers*, 171.3-171.5 in *OPS › Repository & developer tooling*.

**"Complete all this 3" - every open PIM, PROC and INV item: contracts and service POs, supplier onboarding and a supplier portal, product lifecycle, range, markdowns, merge, dated changes, listing drift, category attribute rules, the four procurement decisions, a Myntra price harvester, a photo copy into the image drive, and nine walk-throughs** *(code + guides, session erp-0b; NOT COMMITTED)*

Detail is in the tracker: the ask 168 run header in the Asks log, and each item in *PIM*, *PROC* and *INV*.

**"build all print modules open items" - bin labels through sticker templates, Sales Order as a sticker source, GRN quantity headings that no longer break, and the print items that only needed a live check walked on a scratch server** *(code + tests + guides, ask 167; NOT COMMITTED)*

What changes for existing clients: the Bin list and the Bin Generator have **Print labels**, which opens a dialog (template, copies, Print to the sticker printer, **A4 sheet** for the old print window) with a built-in *Bin label 50 × 25*; **Sales Order** is in the sticker screen's Module list; the built-in GRN print's quantity headings are 10 wide (the table total is still 114). No migration, no new route.

## 2026-11-12

**"Once deploymeent is done, Start next 20 items to build" - a stock ledger key index, cached setup checks, the synthetic client's PO step in batches and a 100k end-to-end run, a smaller `app.js`, reason-code tabs, the last three strict record types, journal voucher lines checked on every save, market-specific product values, a store move from the Users screen, favourites for every role, notification clock badges, erasure that reaches files and saved views, go-live evidence that goes stale, a replay journey, both guides split into parts** *(code + tests + guides, session erp-10, ask 166; NOT COMMITTED)*

What changes for existing clients: the Users screen says when a home-store move went for approval; the Setup reason-code list has category tabs; Security Events shows Due / Overdue on each notification decision and links the incident runbook; a role made in Setup can keep favourites; SetOffVoucher, StewardshipChange and ImportBatch refuse a status move with no rule; a JournalVoucher saved or imported through the generic route is refused when its lines do not balance (FIN-0844) and its total is set from its lines; an erasure also deletes the person's attachment files and saved views; go-live integration evidence goes stale when a destination is added or switched off. The admin Home card's Finance checks can take up to a minute to show a posting change. Both guides are now an index plus part files.

**"all recommended" - four decisions built: strict transitions for the last eight approval / WMS / service record types, a High-severity reason that holds a purchase return or a transfer loss for approval, signed public image addresses for marketplace feeds, a Privacy approver role** *(code + tests + guides, session erp-4c, ask 165; committed in 1c026d1, release 0.23.0)*

What changes for existing clients: PasswordResetRequest, SupplierSubmission, Appraisal, Grievance, LPN, SortSlot, ServiceTicket and Appointment refuse a status move with no rule (GLOBAL-0019), and rejecting one of the four approval records needs a reason; a purchase return or a transfer loss with a High-severity reason waits in Pending Approval; a new Privacy Approver role can be named on a notification decision. Public image addresses stay off until the owner sets `PUBLIC_MEDIA_SIGNING_KEY` and turns the setting on. Two migrations change metadata only (rules, a hold record type, one favourites grant); no client document is touched.

**"Start Building next 20 items" - Cashier no longer sees PIM Reports, labelled fields and darker muted text, one number and date format everywhere, 2,764 inline styles moved to classes, faster screen switches and inbox, a batch-loading synthetic client, a release-candidate check at Deploy, threshold-splitting guard, joiner / mover / leaver approval, sign-in addresses, security-log history backfill, setup checks from the Finance pack** *(code + tests + guides, session erp-0c; released in 0.23.0 `1c026d1`, not yet deployed)*

What changes for existing clients: a Cashier no longer sees PIM Reports; numbers and dates read the same on every screen (day-first, `03 Feb 2026`); saving an Employee no longer re-activates a disabled user and a leaving Employee disables their user; Users shows each user's last sign-in address; the Security tab gains Access review and, on the Event export box, History from / Send history; Deploy stops before the backup when the commit has no passing release-candidate record. Two new settings, both **Off**: `approvals.threshold_split_guard` and `security.identity_change_approval`.

**"Once both done, Push and release ... DO all 4 of above" - the four steps left by "Implement all": the disk clean-up run, a duplicate price-override function removed, recommendations for the rest of the unused code, the old remote branches, then the release** *(session erp-30, was erp-0f)*

Detail is in the tracker under *OPS › Repository & developer tooling* (103.1, 103.4.1, 103.5).

## 2026-11-11

**"Start next 20 open items building" - the ledger in the caller's transaction, 18 more keyed routes, locked-record answers, stated import totals, the reason-code catalogue, faster screen switches, long lists that filter every row, full-disk safety, Go 1.27.4 with govulncheck blocking, the upgrade channel, history / binary / backup secret scans, a bigger synthetic client** *(code + tests + guides, session erp-8c; released in 0.23.0 `1c026d1`, not yet deployed)*

What changes for existing clients: reversing a journal voucher is one step and a second reversal is refused; editing a dispatched challan or a posted purchase return says what to do instead of a bare refusal; an opening-balance import can state its totals and approval refuses a file that does not tie; reason codes gain **Also used in**, **Severity** and **Needs a note**, plus 23 starter codes, and with codes required a transfer shortfall or a sales return needs a code; a second sign-off on a cutover pack is refused; switching back to an open screen no longer redraws its star and views twice; a filter or sort on a long list includes every row; a full disk leaves no partial audit archive or logo; new clients get every starter reason code; backups are written owner-only with the key kept off the command line (the restore drill too); Deploy honours the host's `UPGRADE_CHANNEL`.

**"All approved" - the twelve ask-162 decisions taken as recommended; seven built: store-only material issue, a reason to close a period that is not ready, a role-aware sidebar, server-side sign-out and idle limit, rehearsal on for new clients, a release-evidence schedule, a footprint entry per release** *(code + tests + guides, session erp-e7; shipped in release 0.23.0, `1c026d1`)*

What changes for existing clients: a Cashier no longer sees **Issue** / **Return unused** on Material Issue (Store Manager and HR/Admin do); closing a period with a failing check asks for a reason; the sidebar hides Trial balance, Chart of accounts, WMS labour and four PIM pages from roles that cannot read them; **Sign Out** now ends the session on the server. Unchanged unless a client chooses: the server idle limit is 0 (off); `platform.require_rehearsal` stays Off for existing clients (new clients start On).

**"Implement all" - repository restructure, phase two: migrations in `db/migrations/`, about 480 files renamed, nine unused functions removed, a disk clean-up script for the owner** *(code layout + docs, session erp-0f, run header erp-28; NOT COMMITTED)*

The owner's answer to the Stage 103 decisions and the renames §338 left until the other sessions were idle. Detail is in the tracker under *OPS › Repository & developer tooling*. The owner's explanation is section 6 of `docs/engineering/repository-restructure-2026-11-10.md`, and every old and new path is in `docs/archive/renamed-files-2026-11-11.md`.

**"Build all recomended" - the reel review's three decisions built: Deploy alerts warning, browser errors in the System Log, a browser smoke run as a release gate** *(code + scripts + guides, session erp-10; NOT COMMITTED)*

The user approved the recommended answers to §340's open decisions.

**"Checklist is still organisation required" / "Stage 35 onwards it is not organised" - the stage write-ups filed by module in the archive** *(docs only)*

After §337 the live tracker still ended with 67 `### Stage N` write-ups under Background notes, and the archive held 115 more in no order. A one-off script, not kept in the repo, moved them all into the archive's Background notes:

## 2026-11-10

**"WAtch all insta video and derview the insight and prepare which is required and which is not with reason" - six AI-coding reels judged against the ERP** *(review only, no code)*

Six Instagram reels (CI and tests; SQL injection; exposed keys, open database and an id changed in the URL; the ponytail plugin; one agent with a playbook per job; "vibe coder vs AI engineer") were downloaded, transcribed with a local Whisper model and read frame by frame in scratch, then each claim was checked against the tree. Most is already in place: CI and the full suite on a fresh DB, parameterized SQL (the document filter key passes `safeFilterKeyRe` and the doctype's declared fields), no secrets in `public/`, tenant and insider isolation tests, human-gated destructive steps, skills and scripts as playbooks. Not adopted: ponytail (repeats Article 1 and loads every session), docs via MCP, per-PR agent review and auto fix-PRs, "strip semicolons" sanitizing. Four gaps filed as decisions with a recommendation each: 158.2 production alert webhook never checked, 158.3 browser errors never reported, 158.4 no clicked smoke check in the release, 158.5 UI rules only in Claude's memory (since answered by Article 7, item 159.1). Not committed. Detail: items 158.1-158.5.

**"Arrange in proper std and structured way... one core rule like a constitution" - CONTRIBUTING.md, the layout guard, the root tidy** *(docs + one test + scripts, session erp-3f; NOT COMMITTED)*

Items 159.1-159.3, 103.2, the root part of 103.1, `scripts/archive/` from 103.4, and 158.5 (answered) in `micro_checklist.md` under *OPS › Repository & developer tooling*. The full explanation the user asked for, with every move, deletion, rule and what waits, is `docs/engineering/repository-restructure-2026-11-10.md`.

**"Checklist rebuild task" - the tracker rearranged by ERP module, skeleton permanent** *(docs + one script)*

The user found 120+ stage sections too many to read. `docs/micro_checklist.md` and its archive are now arranged the same way: 24 permanent modules (PIM, PROC, INV, WMS, OMS, POS, CRM, FIN, TAX, HR, MFG, ASQ, RPT, PRT, CHN, DATA, CFG, TEN, SEC, PLAT, UI, OPS, QA, DOC) and 130 sub-modules, with each module's open and built counts in a Module map at the top. All 1,898 top-level items (491 live, 1,407 archived) were sorted into sub-modules by five classifier passes against one taxonomy, then spot-checked. Ids, text and order within a sub-module are unchanged, so code comments and the release commit message still find them. Stage write-ups, minus their items, sit under Background notes in each file, so old stage anchors still resolve. New asks get a run header at the end of the Asks log and items in their sub-module; no new stage sections. `docs/update-checklist-map.ps1` refreshes the counts and *Nothing open.* markers, prints the next free ask number, and fails on a skeleton that differs between the two files, an open item in the archive, or an item outside a module. The release runs it in G7. Its commit-title fallback now reads run headers as well as `## Stage` lines. A session filed Stage 158 the old way mid-rebuild; its five items were moved into modules the same day. Verified: open and built line counts, every item line and every prose line preserved; no broken links; doclint clean; brain claims the new script. CLAUDE.md's documentation conventions rewritten. Not committed. Detail: the "Checklist rebuild task" run header in the tracker's Asks log.

**"WHich are built from checklist archive it" - built work moved out of micro_checklist** *(docs only)*

Same split as §174, by a checkbox-and-status script: 35 closed stages moved whole, and from stages still open 10 closed sub-groups and 475 `[x]` items, into `docs/archive/micro_checklist_closed_stages.md` (724 `[x]` lines). A block moved only with no `[ ]` and no unfinished status or open decision; 12 stages flagged only by stale notes were checked by hand and moved. Stages 49, 146, 148, 155 left alone (other sessions' uncommitted edits). Relative links rewritten for the archive folder, all resolve; open-line count unchanged. Tracker 1,571 KB → 920 KB. Not committed. Detail: the 2026-11-10 entry at the top of micro_checklist.

