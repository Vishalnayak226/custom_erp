---
doc_id: DOC-PROD-415
title: Sales pitch files - how to use them
type: procedure
status: draft
owner: product-owner
approvers: [product-owner, business-owner]
audience: [sales]
applies_to: the sales pitch deck and the product overview in docs/product/sales-pitch
authority: canonical
confidentiality: internal
last_verified: 2026-12-03
review_by: 2027-03-03
supersedes: none
superseded_by: none
---

# Sales pitch files

This folder holds two files for selling Wholeops:

| File | What it is | Use it to |
|---|---|---|
| `sales-pitch-deck.pptx`, made from [sales-pitch-deck.md](sales-pitch-deck.md) | Twelve slides. Each slide's speaker notes say what to ask or demo on it. | Present in the meeting |
| `wholeops-product-overview.pdf`, made from [product-overview.md](product-overview.md) | An A4 book of about 28 pages in plain words: a contents page, one numbered chapter for each area, and an appendix with the pilots, the questions clients ask and the words used | Email to the client before or after the meeting |

## Make the files

**One click:** double-click `convert-sales-files.cmd` in this folder. In about a minute it writes
`sales-pitch-deck.pptx` and `wholeops-product-overview.pdf` here, replacing the old ones. It
needs PowerPoint for the deck and Microsoft Edge for the PDF. If one of the files is open, it
says so: close it and run it again.

Change the words in the `.md` files, then make the files again. The run replaces both outputs,
so save a copy you have edited under another name.

**Preview the deck in VS Code:** install **Marp for VS Code** (`marp-team.marp-vscode`), open
`sales-pitch-deck.md` and press Ctrl+K V. The preview is only a guide: the one-click PPTX is the
file to present, and its text can be edited in PowerPoint.

## Change the deck

Slides are separated by `---`. Above each slide, a comment sets its layout and the small label
over its title:

```
<!--
_class: cards
_header: At the counter
-->
```

| `_class` | The slide shows |
|---|---|
| `lead` | A dark title slide. A line of words split by `·` becomes a row of chips |
| `split` | A two-column table: today, then with Wholeops |
| `columns` | A table turned into one panel per column |
| `cards` | Each bullet as a card: the **bold** words are its heading |
| `stats` | Each bullet as a big number: the **bold** words are the number |
| `steps` | A numbered list as a timeline |

Any other comment on a slide becomes its speaker notes.

## Change the overview

The overview is printed as a book:

- **Cover:** the first `#` heading, the line under it and the line of words split by `·`. A
  paragraph after those opens the contents page.
- **Parts:** `<!-- part: The modules -->` on its own line starts a part. The part groups the
  contents page and its name shows above each chapter title. Keep the cover's `#` heading the
  only one: the doc checker allows one per document.
- **Chapters:** each `##` heading starts a chapter on a new page, numbered 1, 2, 3. Its first
  paragraph prints larger, and `###` headings are its subheadings.
- **Contents:** made by the converter, with the page each chapter starts on. It prints the book
  twice to find those pages.

Put one of these marks on its own line just above a heading, list, table or paragraph:

| Mark | What it does |
|---|---|
| `<!-- icon: till -->` | Above a `##` heading: the picture beside the chapter title. The pictures are store, link, people, till, phone, truck, rack, parcel, tag, book, badge, heart, ticket, chart, printer, shield, layers, flag, star, question and words |
| `<!-- appendix -->` | Starts the appendix: the chapters after it are lettered A, B, C |
| `<!-- lead -->` | Above the last `##` heading: that chapter becomes the dark back cover |
| `<!-- cards -->` | Cards, two to a row: the **bold** words are each card's heading |
| `<!-- stats -->` | Big numbers: the **bold** words are the number |
| `<!-- steps -->` | A numbered timeline |
| `<!-- columns -->` | One panel per table column |
| `<!-- hub -->` | A list as a diagram: the first item in the middle, the others around it |
| `<!-- plain -->` | A two-column table without the green second column |
| `<!-- note -->` | A paragraph as a shaded note, used for the pilots in each chapter |
| `<!-- example -->` | A paragraph as a yellow *For example* box |
| `<!-- faq -->` | A list of questions and answers: the **bold** words are the question |

A line with `→` between its steps becomes a strip of arrows. A two-column table shows its second
column in green. Words in brackets, such as (pilot), show in grey.

Write it for someone new to retail: short sentences, and a shop word explained the first time it
appears and in *Words used in this book*.

## Before you send it

- Put your name, phone and email on the last slide and on the back cover of the overview.
- Email the PDF. Keep the PPTX for presenting: it carries the speaker notes.
- Neither file has prices, because the commercial model and pricing are not set yet
  ([vision](../vision.md)). Quote after the demo.

## What not to promise yet

Both files claim only what has run on the live system: the Production rows of
[capability maturity](../capability-maturity.md). What is built and tested but not yet live is
labelled a pilot. When a client asks for one of these, say:

| The client asks for | Say |
|---|---|
| GST e-invoice (IRN) or e-way bill | Not live yet. |
| Courier links such as Delhivery or Shiprocket | Not live yet. Today orders go out with your own courier and a manifest. |
| Live sync with Shopify or a marketplace | Product files export today. A live store link is set up with you as a pilot. |
| WhatsApp or SMS campaigns | A pilot, and it needs your own sender account. |
| Offline billing, several GSTINs, consignment stock, jewellery orders priced from the metal rate, wholesale drop ship, sales incentives, AI assistant | Built and tested. We start it with you as a pilot. |
| Manufacturing, fixed assets, expenses | Add-ons, run with you as a pilot. |
| Certifications or uptime guarantees | None yet. Quote the service targets in Going live. |
| Detailed security questions | Ask the product team for the [customer security pack](../../security/customer-security-pack.md). |
