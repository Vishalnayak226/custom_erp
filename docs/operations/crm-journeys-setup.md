---
doc_id: DOC-OPS-CRM-JOURNEYS
title: CRM journeys setup
type: procedure
status: draft
owner: product-owner
approvers: [product-owner]
audience: [product-owner]
applies_to: source documentation; current working tree
authority: canonical
confidentiality: internal
last_verified: 2026-12-01
review_by: 2027-03-01
supersedes: none
superseded_by: none
---

# CRM journeys setup

This page sets up each ready-made journey for WhatsApp and SMS, and tests it before any customer gets a message (ask 396).


## Where each setting is

| What | Where |
|---|---|
| The sender, one per channel | CRM › Settings › Senders |
| What a channel still lacks | CRM › Ready to send |
| Message text, WhatsApp name, DLT ID | CRM › Templates |
| Steps, Check, Test, Switch on | CRM › Journeys › open the journey |
| Test numbers, web address for links | Setup › Configuration › CRM |
| The feedback survey | CRM › Feedback |


## WhatsApp, once

1. In Meta: a WhatsApp Business account, a phone number, a permanent access token and the app secret.
2. **CRM › Settings › Senders › + New sender** › *WhatsApp Business Cloud API*. Fill in the phone number ID, the business account ID, the token, the app secret and a verify token you choose. Set it to **Active**.
3. In Meta › Webhooks, give the sender's **Callback URL** and your verify token. Subscribe to *messages*.
4. For each journey, make its template in WhatsApp Manager (see the cards below). Type that name into the ERP template, then click **Check approval with WhatsApp**.

Meta sends the values in the order they first appear in the ERP text: `{{1}}`, `{{2}}`, and so on. Meta refuses a template that starts or ends with a value, so the texts below add a closing word.


## SMS, once

1. On a DLT portal, register the business (principal entity ID) and a sender header. Then register each message text as a DLT template.
2. **CRM › Settings › Senders › + New sender** › *DLT SMS gateway*. Fill in the send URL, the parameter names, the header, the entity ID and the API key. Set it to **Active**.
3. Give the gateway the sender's **Callback URL** for delivery reports.
4. **CRM › Templates › + New**, channel *SMS*: paste the registered text and its **DLT template ID**. In the journey, set the step's channel to *SMS* and pick this template.

The DLT text is the ERP text with each `{{...}}` written as `{#var#}`. Use *Promotional* for offers and *Service Implicit* for service messages.


## Both channels

- **Configuration › CRM › Test numbers and emails**: add your own number. Test sends reach only these numbers.
- **Configuration › CRM › Web address for customer links**: needed for the stop link and the feedback link.
- Make yourself a customer with that number. Under **Consent**, tick *Offers* and *Service messages* for the channel.
- **SMS if WhatsApp fails:** in a WhatsApp step, pick an SMS template here. When the WhatsApp message fails (for example, the number is not on WhatsApp), the same step sends the SMS once. SMS consent and quiet hours still apply. On the timeline that SMS says *instead of WhatsApp*.


## The journeys

Each journey comes switched **Off**. Its WhatsApp template is already made in the ERP.

### Welcome

- **Starts:** when a customer is added. Waits 1 hour, then sends an offer.
- **WhatsApp**, *Marketing*: `Hi {{1}}, welcome to {{2}}! We'll share new arrivals and offers here. To stop: {{3}} Thank you.`
- **Values:** 1 first name · 2 business · 3 stop link.

### Thank you for the first bill

- **Starts:** 2 hours after a customer's first bill. Service message.
- **WhatsApp**, *Utility*: `Thank you for shopping at {{1}}, {{2}}. Your bill {{3}} is saved with us.`
- **Values:** 1 store · 2 first name · 3 bill number.

### Birthday · Anniversary

- **Starts:** on the day. A 10% voucher for 7 days. Not again for 300 days.
- **WhatsApp**, *Marketing*: `Happy birthday, {{1}}! Here is {{2}} for you at {{3}}: code {{4}}, valid till {{5}}. To stop: {{6}} Thank you.`
- **Values:** 1 first name · 2 voucher value · 3 business · 4 code · 5 expiry · 6 stop link. Anniversary has the same order.

### Points about to expire

- **Starts:** 7 days before the points lapse. Service message. Not again for 25 days.
- **Change the ERP text first** so that it starts with a word: `Hi {{customer.first_name|there}}, ...`
- **WhatsApp**, *Utility*: `Hi {{1}}, {{2}} of your {{3}} points expire on {{4}}. Use them on your next visit.`
- **Values:** 1 first name · 2 points · 3 business · 4 expiry date.

### Win back (not seen for 90 days)

- **Starts:** 90 days after the last bill. A 15% voucher for 14 days. If there is still no bill after 14 days, the salesman gets a call task, due in 48 hours. The journey ends when the customer buys. Not again for 180 days.
- **WhatsApp**, *Marketing*: `We miss you, {{1}}! Come back for {{2}} with code {{3}} (till {{4}}). To stop: {{5}} Thank you.`
- **Values:** 1 first name · 2 voucher value · 3 code · 4 expiry · 5 stop link.

### Product arrived

- **Starts:** when a held or asked-for item arrives. Service message.
- **WhatsApp**, *Utility*: `Good news, {{1}}: {{2}} is here at {{3}}.`
- **Values:** 1 first name · 2 item · 3 store.

### Cart left on the web shop

- **Starts:** 1 hour after a web-shop cart is left, once per cart. It ends when that cart is bought.
- **Change the ERP text first** so that it starts with a word and the link is never blank: `Hi {{customer.first_name|there}}, ... waiting for you: {{item.link|our web shop}} To stop: ...`
- **WhatsApp**, *Marketing*: `Hi {{1}}, you left something in your cart at {{2}}. It's still waiting for you: {{3}} To stop: {{4}} Thank you.`
- **Values:** 1 first name · 2 business · 3 cart link · 4 stop link.

### Feedback after a bill

- **Set in:** CRM › Feedback. It is a survey, not a journey: it is sent 2 hours after a bill, not again for 30 days, and a score of 6 or lower opens a ticket.
- **WhatsApp**, *Utility*: `Thank you for shopping at {{1}}, {{2}}. How did we do? Tap to answer: {{3}} Thank you.`
- **Values:** 1 store · 2 first name · 3 feedback link.

Meta has the final say on the category. If it moves a template to *Marketing*, the template still works.


## How to test

1. **No provider yet?** Add a sender of the kind *Test only - nothing leaves* › `deliver`. You can run every step below without a provider account.
2. **Sender:** on a real sender, click **Test connection**.
3. **Template:** click **Preview**. For WhatsApp, also click **Check approval with WhatsApp**.
4. **Journey:** open it. The **Check** list must be all ✓. Each ✗ line says what to fix and where.
5. Type your test customer, then click **Test**. Every message step reaches your phone at once, without the waits, including each *SMS if WhatsApp fails*. Bill, item and voucher values are samples (code `TESTCODE`), and no real voucher is made.
6. Check **CRM › Messages** and your customer page **Timeline**: each test is there, marked *Test*.
7. Click **Switch on**. It is refused while any Check line is red. If something breaks later (a sender switched off, or an approval lost), the journeys list shows **Fix needed**.

Every message after that shows on the customer's timeline: each step, each status (sent, delivered, read, failed) and each reply.
