---
doc_id: DOC-C44AC5B356-13
title: Admin Guide: Meta Ads
type: procedure
status: draft
owner: documentation-maintainer
approvers: [documentation-maintainer, documentation-maintainer]
audience: [maintainers, documentation-maintainer]
applies_to: source documentation; scoped release acceptance required
authority: transition-copy
confidentiality: internal
last_verified: 2026-12-08
review_by: 2027-01-07
supersedes: none
superseded_by: none
verification_scope: metadata and lifecycle classification; domain acceptance pending
---

# Admin Guide: Meta Ads

Continues [Part 4: Finance, integrations and go-live](admin-guide-finance-integrations-and-go-live.md) of the [Admin Guide](admin-guide.md).

#### B.3.21a Meta Ads — ad results and lead forms (ask 486)

**CRM → Meta Ads; administrators only.** The ERP reads the client's own Meta ad results every night. Nothing about customers is sent to Meta.

Once, in Meta Business Manager (**Business settings**):

1. **Users → System users → Add** an admin system user, for example *WholeOps ERP*.
2. **Assign assets** to it: the ad account (*View performance* is enough) and the Facebook Page.
3. **Generate new token** for an app of the business (make one under **Accounts → Apps** if there is none). Tick **ads_read**. For lead forms (below), also tick **leads_retrieval**, **pages_manage_metadata**, **pages_read_engagement** and **pages_show_list**. Choose *Never* for the expiry if Meta offers it.
4. Copy the token. The ad account ID is the number in Ads Manager's account menu (`act_` in front is optional). The Page ID is under the Page's **About → Page transparency**.

In the ERP:

1. **CRM → Meta Ads → + Connect**. Fill the ad account ID, Page ID and token. Fill the app secret if the Meta app has *Require app secret* on, and always for lead forms. Leave **API version** blank to use the current one (v26.0). Save.
2. **Test** checks four things: the account (name, currency, time zone, status), the token (its expiry), the permissions (a missing one is named; results need only **ads_read**) and the Page.
3. **Pull now** starts a pull at once. Otherwise the CRM worker pulls every night after 04:00 in the CRM time zone. The first pull reads 90 days. Later pulls read the last 7 days again, because Meta revises recent figures.

The list shows each account's **Last pull**:

- *Waiting*: Meta asked us to slow down. The pull tries again within the hour.
- *Failed*: the reason is shown. For a refused token, paste a new one and save.

**Remove the token** switches the account off; the results already pulled stay. The token is encrypted like sender secrets and never shown again. Results are in **Reports → CRM → Meta Ads Performance** (R6080, USER_GUIDE §9D.15).

**Lead forms (486.4).** A Lead Ads form fill becomes a CRM lead with the source **Meta Ads**:

1. The token needs the four lead-form permissions above, and the system user needs the Page with *Leads* access.
2. On the account set **Lead forms** to *On*, fill the **App secret** (it checks Meta's signature) and **Save**. The page then shows a **Callback URL** and a **Verify token**.
3. In the Meta app (**developers.facebook.com → your app → Webhooks**) choose **Page**, paste the callback URL and verify token, and subscribe to **leadgen**. Then, in **Graph API Explorer**, with the Page's token, send `POST /<Page ID>/subscribed_apps?subscribed_fields=leadgen` once.
4. Meta sends real leads to the webhook only while the app is *Live*. Every 15 minutes the ERP also reads each form's last 24 hours, so a lead arrives even without the webhook, only later. **Last look** shows that check.

A lead whose phone or email belongs to a customer is linked to them and shows on their timeline. A new person with a phone is also added as a customer at once (486.5, decided 2026-12-08), first came from *Meta Ads* and the campaign (486.11), so a journey can reach them; **Convert** still makes the deal. A ticked consent box on the form is recorded as marketing consent (WhatsApp and SMS for a phone, Email for an email): at once when the lead has a customer, at **Convert** for an email-only lead. A person who asked to be erased is not taken in again. Nothing is sent back to Meta.

**Follow-up and reports.** Each lead's customer gets the journey event *A lead comes from an ad*: **CRM → Journeys → Add the ready-made journeys** adds **Meta lead follow-up** (a WhatsApp at once, a call task for the lead's owner after 2 hours without a reply, ended by the conversion; USER_GUIDE §9D.6). Its WhatsApp template needs Meta's approval like any other. **Lead to Customer Funnel** (R6081) and **Meta Campaigns to Sales** (R6082) are under **Reports → CRM** (USER_GUIDE §9D.15). **Configuration → CRM → Days a Meta campaign gets credit for a customer's sales** (`crm.meta_credit_days`, 1-730, default 90) sets how long a customer's bills and web orders count for the campaign they first came from.
