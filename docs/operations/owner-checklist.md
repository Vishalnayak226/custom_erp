---
doc_id: DOC-OPS-OWNER-CHECKLIST
title: Owner checklist
type: procedure
status: draft
owner: product-owner
approvers: [product-owner]
audience: [product-owner]
applies_to: source documentation; current working tree
authority: canonical
confidentiality: internal
last_verified: 2026-12-01
review_by: 2027-01-15
supersedes: none
superseded_by: none
---

# Owner checklist

Only you can do these. Claude builds everything else.

**How it works:** do one box, then tell Claude "done: <the box's name>". Claude checks it and carries on. The small numbers at the end of a box are the tracker items it unblocks; you can ignore them.

**Never paste a key or password into chat.** Type it on the ERP screen the step names, or into the server file (see [The server file](#the-server-file)).

## Start here: the order

1. **§2 Backups** (20 minutes). Today every backup sits on the server it protects.
2. **§1 Alerts to your phone** (5 minutes). Server problems then reach you.
3. **§4 Say "go"** (2 minutes, in chat). Each "go" lets Claude finish a job on production.
4. **§3 Printers** and **§6 Phone and scanner test**, on your next shop visit.
5. **§8 CA and lawyer.** Send them their packs now; the answers take weeks.
6. **§1 Keys**, one account per sitting. Start with what you use: Razorpay, Shopify, IRIS.
7. **§5** On or after 10 December, say "switch on MFA".
8. The rest (§9 drills, §10 release, §11 videos, §12 Tally) when you are ready.

## The server file

§1 and §2 ask you to add lines to `/etc/erp/erp.env` on the server.

1. Open PowerShell and sign in: `ssh <server>` (the `target` the Deploy click uses, in `environments.json`).
2. Run `sudo nano /etc/erp/erp.env`.
3. Add the lines the step gives at the end. Save with Ctrl+O, Enter, then Ctrl+X.
4. Only if the step says so, run `sudo systemctl restart erp` (a few seconds; do it at a quiet hour).
5. Type `exit` and tell Claude "done: <the box's name>".

## 1. Keys and accounts

- [ ] **Alerts to your phone** (5 minutes). *26.2.2, 50.15, 267.6*
  1. Take the token and chat id of the Telegram bot that sends you release notices.
  2. Add to the server file: `OPS_ALERT_WEBHOOK_URL=https://api.telegram.org/bot<token>/sendMessage?chat_id=<chat id>`
  3. Restart (step 4 above). Claude then sends a test alert to your phone.
- [ ] **Razorpay** (10 minutes; full steps in the [admin guide](../guides/admin-guide-finance-integrations-and-go-live.md), section B.3.27). *185.3, 50.12*
  1. Razorpay, in test mode: **Account & Settings › API Keys › Generate key**.
  2. ERP: **Settings › Configuration › Integrations › Razorpay payment links**. Enter the Key ID, the Key Secret and a long webhook secret you make up. Save; the row shows a Webhook URL.
  3. Razorpay: **Account & Settings › Webhooks › Add new webhook**. Paste that URL and the same secret. Tick `payment_link.paid`, `payment_link.expired`, `payment_link.cancelled`.
  4. Later, for real money, do the same with the live keys.

  On app, steps 1 and 2 are done with the test keys (2026-12-01, 398.1). The webhook secret is in `razorpay webhook secret test.txt` beside your keys. Step 3 is done too (2026-12-02, webhook added through Razorpay's API). Left: one test payment on a test invoice, when you say so (398.2).
- [ ] **Client billing** (after Razorpay). *50.12*
  1. Tell Claude which client bills the others (Claude sets `SAAS_BILLING_TENANT`).
  2. Razorpay: add the webhook `/api/v1/integration/razorpay/subscription-webhook?tenant_id=<that client>` for the `subscription.*` events, and add a settlement bank account.
  3. Give Claude your company's GSTIN for the invoices.
- [ ] **Shopify** (15 minutes; full steps in the [admin guide](../guides/admin-guide-finance-integrations-and-go-live.md), section B.3.20). *26.2.1, 99.8.1, 146.5.1, 146.5.12, 332.18, 381.2*
  1. Shopify Dev Dashboard (`dev.shopify.com`), in the organisation that owns the shop: **Apps › Create app**.
  2. **Versions › Create a version**: paste the scopes from B.3.20 step 1, leave the App URL as it is, **Release**.
  3. **Install app** on the shop and approve Shopify's permission page. Copy the app's **Client ID** and **Client secret**.
  4. In Shopify, set the shop's store currency to Indian rupee (INR): the ERP sends rupee prices.
  5. ERP: **Setup › PIM › Channel**, the channel's **Shopify** button. Type the shop address, Client ID and Client secret (never in chat), **Save**, **Test connection**, map each location to a store.
- [ ] **E-invoice (IRIS sandbox).** *75.2.0, 26.2.3, 75.2.11, 75.2.12, 75.2.13, 74.U.2*
  1. Register on the IRIS sandbox twice: as a taxpayer and as an API integrator.
  2. Get a test GSTIN.
  3. Tell Claude "IRIS ready"; Claude shows you where to type the login.
- [ ] **E-way bill.** Get the e-way bill sandbox login and tell Claude. *26.2.4, 74.4.1-74.4.7*
- [ ] **Pine Labs.** Ask your Pine Labs contact for card-terminal sandbox credentials. *26.2.5*
- [ ] **Unicommerce.** *146.4.1, 332.18*
  1. Have ready: the Uniware tenant name (your sub-domain), an admin user and password, the facility codes and the shelf code.
  2. Ask Unicommerce for its returns API pages (they are not public) and send them to Claude.
  3. Type the login on the Unicommerce channel in the ERP (admin guide, section B.3.20a).
- [ ] **BigCommerce or Magento**, only if a client sells there: a test store's API token. *26.2.1*
- [ ] **Messages.** A mail sender account; the DLT SMS registration (entity id, sender header, approved templates); a WhatsApp Business account. *101.3.1*
- [ ] **Bank.** Ask the bank for its statement API or SFTP login. Until then, upload each day's statement file. *73.4.3*
- [ ] **Cloudflare.** Tell Claude "Cloudflare"; it gives you the steps for a token limited to the `wholeops.in` zone, so the firewall can be switched on. *26.1.3b*
- [x] **Railway (test copy of the app).** On railway.com, **Account Settings › Tokens › Create**. Save it in `%USERPROFILE%\.railway\token.txt`. *134.11, 56.1, 56.2, 56.3, 56.5, 56.10, 56.13* - done 2026-12-02; the copy is up. Your admin sign-in is in `%USERPROFILE%\.railway\staging-admin.txt`: add its TOTP secret to an authenticator app.
- [ ] **Once the keys above are in:** one live order through a connector and one courier booking. *55.9*

## 2. Backups (20 minutes, once)

- [ ] **A copy off the server (Cloudflare R2).** *75.1.1, 75.1.7, 49.13.4*
  1. Cloudflare › **R2 › Create bucket**, private, named `erp-backups`.
  2. **R2 › Manage API tokens › Create token**: Object Read & Write, this bucket only. Copy the Access Key ID, the Secret Access Key and the endpoint (`https://<account-id>.r2.cloudflarestorage.com`).
  3. Bucket › **Settings › Object lifecycle rules › Add rule**: `database-30d`, prefix `erp-prod/database/`, delete after 30 days. Add `tenant-30d` the same way for `erp-prod/tenant/`. Never add a rule for all objects; it would delete the photo copies.
  4. Add to the server file (no restart needed; the 02:00 backup reads it):

     ```
     OFFSITE_S3_ENDPOINT=https://<account-id>.r2.cloudflarestorage.com
     OFFSITE_S3_BUCKET=erp-backups
     OFFSITE_S3_ACCESS_KEY_ID=<access key id>
     OFFSITE_S3_SECRET_ACCESS_KEY=<secret access key>
     OFFSITE_S3_PREFIX=erp-prod
     ```

  5. Next morning, tell Claude "done: backups". Claude checks the first copy arrived and restores it once to prove it. Full detail: [backup-restore.md](backup-restore.md).
- [ ] **DigitalOcean backups.** DigitalOcean › **Droplets** › the server › **Backups › Enable** (daily). *75.1.2*
- [ ] **Two keys in your password manager.** *75.1.3, 49.13.4*
  1. On the server: `sudo grep -E '^(BACKUP_ENCRYPTION_KEY|AUDIT_SIGNING_KEY)=' /etc/erp/erp.env`
  2. Copy both lines into your password manager, then run `clear`.
  3. Without the first key, no backup can be restored.

## 3. Printers and shop PCs (at the shop)

Send Claude a photo of each print.

- [ ] **LD0801 jewellery sticker.** Print one sticker and one full row. *154.2, 154.5, 286.1, 289.3*
- [ ] **Y468BT.** Print **Test alignment** once, then one GRN label. *137.3, 143.6*
- [ ] **Tags on a roll.** One Square and one Ring jewellery tag, and the four Seznik tags (one is 100x14.3). In the print dialog, check the paper size stays as set. *106.2, 113.3, 119.1, 119.4*
- [ ] **TSC or Zebra.** One test print through PrintBridge. *58.7, 55.19, 106.3, 98.5.2*
- [ ] **New PrintBridge on a shop PC.** *137.4, 137.5, 137.6*
  1. Run the new installer.
  2. Quit PrintBridge from the tray, then restart the PC.
  3. Check the tray icon is back.
- [ ] **Mac** (only if you have one): print one label through PrintBridge. *31.1.9, 146.3.9*

## 4. Say "go" (in chat, read only unless the line says so)

- [ ] **"go: production reads".** Guide's read-only pass of every screen on app, and the read-only measurements (data growth, cost of each security control, report load, index use on each client). *132.4, 49.18, 49.18.1, 49.18.7, 26.10.6, 47.18.2, 56.6, 329.6.1*
- [ ] **Master-code check** (read only, 1 minute). *51.1a*
  1. In the VS Code terminal, at the repo root, paste: `& "C:\Program Files\Git\bin\bash.exe" .local/audit_master_id_code_drift_prod.sh`
  2. Tell Claude "done: master-code check". Claude reads `.local/audit-51-1a-output.txt`.
- [ ] **"go: query stats".** Claude gives you one command to run on the server (`pg_stat_statements`). *47.9.3*
- [ ] **"go: reset".** The reset on app and minn; an encrypted backup is taken first. *91.4*
- [ ] **"go: role templates".** Moves production roles to the new templates and keeps the before and after. *47.1*
- [ ] **"go: database roles".** Makes the three database roles on the server ([row-level security review](../security/row-level-security-review.md)). *49.3.3*
- [ ] **"go: time servers".** Sets the server clock to India's time servers (NIC / NPL). *47.16.3*

## 5. Say "switch on"

These run in "report only" mode first. After the quiet time, say the word.

- [ ] **On or after 10 December:** say "switch on MFA" (two-step login by role). *162.17*
- [ ] **For a week after each deploy:** let Claude watch errors, speed and queues and write it up. *47.17.6*
- [ ] **After a real client has run for a week:** let Claude measure the background-job load. *176.7, 73.4.5*

## 6. People and devices

- [ ] **Phone, scanner and RF gun** (one hour at the shop). *267.5, 47.6, 47.6.6, 49.14.6, 73.B.11, 102.1.2, 102.1.3, 102.5.2, 47.17.1*
  1. On a shop phone, open the app's `/store/` page, install it and scan one barcode with the camera.
  2. Turn Wi-Fi off, scan, turn it back on. Check nothing is lost or counted twice.
  3. Scan with the barcode scanner (and an RF gun if you have one), wearing gloves, on weak Wi-Fi.
  4. Turn the printer off, print, turn it on. Check one label comes out, not two.
- [ ] **Till without Wi-Fi.** Turn the Wi-Fi off, make one sale, turn it on, check the bill number. *76.10*
- [ ] **Test day with real shop users.** Book them and follow the [run sheet](uat-run-sheet.md). *26.11.5, 55.22, 47.14, 50.13, 50.17, 55.0F, 135.9, 55.11, 74.U.1, 48.11.4, 47.17.2, 50.12*
- [ ] **Outside security tester.** Hire one; the scope is ready in [pentest-scope.md](pentest-scope.md). *26.11.1, 20.5, 47.8.5, 49.10.7, 49.10.4, 49.4.6, 49.4.8, 49.17.7*
- [ ] **Screen-reader user** for one accessibility check. *47.16.6, 55.2*
- [ ] **Second admin**, only needed for two-person approvals. *73.C.5, 49.14.5*
- [ ] **Contacts.** Write your phone number, a backup number and your lawyer's contact in `.local/escalation-contacts.md` (private, never committed). *49.17.3*
- [ ] **CERT-In.** Name the business's point of contact, then run one timed "report in six hours" drill with Claude. *47.16.3*
- [ ] **Pilot.** Name the first pilot client and its go-live date. *50.19, 74.5.7*
- [ ] **Hypercare.** Sign the [hypercare plan](hypercare-plan.md), §7. *26.11.6*
- [ ] **Service walk.** One walk as a real service user, and trace a project's cost from one posted journal. *55.18*
- [ ] **Marketplace sheet.** Load one real Amazon or Myntra category sheet into the marketplace templates. *146.5.2*
- [ ] **Myntra.** Say "go" for one live product fetch. *34.4*
- [ ] **Image drive.** On a client with an image drive: **Settings › Integration**, copy the photos to the drive once. *75.4.3*
- [ ] **minn.** Get the client's corrected file. *143.3*
- [ ] **One question.** Where did you see "GRN 7"? None exists with that number. *121.1*
- [ ] **Monthly.** The access and alerts review in [operating-cadence.md](../security/operating-cadence.md); Claude can prepare it. *49.17.5*

## 7. Tidy up

Nothing to do now.

## 8. Lawyer and CA

- [ ] **CA.** Send the [CA confirmation pack](ca-confirmation-pack.md) and give Claude the signed answers. Also ask the CA to look over payables, receivables and month close. *74.0.1, 74.5.7, 47.17.4, 55.10*
- [ ] **Lawyer: personal data.** How long to keep it (DPDP). *47.16.2*
- [ ] **Lawyer: payments.** Who is responsible for card and payment data. *47.16.5*
- [ ] **Lawyer: client papers.** Terms, privacy notice, data-processing agreement and support terms, including what each package gives ([package entitlements](../product/package-entitlements.md)). *48.6.6, 49.16.1, 49.16.4, 50.12*
- [ ] **Lawyer: incidents.** The incident notice text, and whether a client outside India adds rules. *49.12.5, 47.16.1*

## 9. Drills and a spare machine

Claude runs each drill with you; you only pick the time.

- [ ] **Restore drill** at a quiet hour, timed, from the bucket (§2 first). *49.13.5, 49.13.4, 49.17.3*
- [ ] **Ransomware drill** on a clean, separate server. *49.13.6*
- [ ] **"What if" talk**, 30 minutes, every quarter. *49.12.8*
- [ ] **Emergency-update drill.** *49.15.6*
- [ ] **Rollback drill.** Put the old version back once and check the security-floor warning shows. *49.17.6*
- [ ] **A spare server** for a few days, for the big load tests (1 million rows, 24 hours, many clients). *47.9.1, 47.9.5, 50.10, 50.14, 313.4, 50.12*
- [ ] **A clean server image** for the hardened-setup test. *49.7.8*

## 10. Release and deploy

- [ ] When the other sessions' work is finished, say "release", then "deploy". *177.3, 177.5*
- [ ] After the deploy: on **My Profile**, add a passkey with your phone or a security key, sign out, and sign in with it. *49.2.3*
- [ ] After the deploy: print one label of each printer type (sticker, TSC, Zebra). *184.1*

## 11. When the screens are final

- [ ] Say "record the videos". Every SOP chapter is recorded again once; you review it and add a human voice. *57.12, 57.12a*

## 12. Replace Tally

- [ ] **GST filing.** *340.9*
  1. Take IRIS's GSP subscription (the same company as e-invoice).
  2. On the GST portal, for each GSTIN: **My Profile › Manage API Access › Yes**.
  3. The authorised signatory's mobile gets the OTP for each filing.
- [ ] **On the cut-over day, from Tally to Excel:** the trial balance (detailed, ledger-wise), bills receivable and bills payable (party-wise open bills), the stock summary and the fixed-asset list (cost and depreciation to date).
- [ ] **On the same day:** the GST portal's electronic credit and cash ledger balances; the bank balance and the cheques and payments not yet cleared; the TAN, the TRACES login and the TDS payable list for the open quarter.
- [ ] **Last year's audited balance sheet and P&L**, for the comparative figures.
- [ ] **Keep a CA** for the audit, the income-tax return and GSTR-9/9C. The software cannot sign these. *55.10*

## Only when a client asks

Nothing to do now. Tell Claude when a client wants trays at receiving, a text helper for setting up, or an extra module (treasury, PLM, field service and others).

## Already decided

You approved every recommended answer on 2026-11-15 (ask 193):

- Extra modules wait until a named client needs one.
- Staff security training starts when a second person joins.
- No ISO or SOC certificate until a client contract asks for one.
- You hold every approver role until a second person joins.
- Client billing uses Razorpay ([ADR-009](../architecture/decisions/decision-register.md)); usage over a plan's quota is shown, not charged.
- Escalation table: you hold every role; numbers stay private ([incident runbook §2](incident-runbook.md)).
