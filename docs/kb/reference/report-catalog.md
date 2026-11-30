---
title: Report catalog
section: Reference
order: 20
summary: Every report you can run, what it asks for, what it returns and whether you can drill into it.
audience: store manager, finance, category manager, admin
last_verified: 2026-09-10
owner: documentation-maintainer
status: active
topic_type: reference
module: platform
task: Report catalog
prerequisites: Authorized access to the relevant ERP task
applies_to: source registries; not release acceptance
screens: [reports]
---

<!-- GENERATED ARTICLE - DO NOT EDIT BY HAND.
     Regenerate: pwsh docs/update-docs.ps1 -Group Content -->

# Report catalog

**486** reports across **28** categories, all reachable from
**Sales & Marketplace » Reports**.

Pick one from the catalog list on that screen, fill in any parameter marked
**required**, and run it. Where a report supports drill-down, clicking a figure
opens the individual transactions behind it. **Export in Background** queues a
CSV for any report large enough to time out a normal request.

Columns marked *sensitive* are masked as `•••` for roles other than Super
Admin and Store Manager. They are masked rather than dropped, so the table has
the same shape whoever runs it and a screenshot from one person lines up with a
screenshot from another.

Each report's heading starts with its permanent number (R1001 is Sales Register).
Type the number in the search box (Ctrl+K) to open the report - see
[Keyboard shortcuts and quick codes](../getting-started/keyboard-shortcuts.md).

The list runs over **4** pages. The contents below cover every category and
open the right page.

## Contents

- [Accounting](#accounting) - 26 reports
- [Admin](#admin) - 8 reports
- [Assets](#assets) - 1 reports
- [BI](#bi) - 1 reports
- [CRM](#crm) - 36 reports
- [E-commerce & Integration](#e-commerce-integration) - 12 reports
- [Exceptions](#exceptions) - 6 reports
- [Expense Management](#expense-management) - 11 reports
- [Expenses](#expenses) - 3 reports
- [Finance](#finance) - 48 reports
- [GST & Compliance](#gst-compliance) - 8 reports
- [HR](#hr) - 3 reports
- [HRMS](report-catalog-2.md#hrms) - 15 reports
- [Inventory](report-catalog-2.md#inventory) - 56 reports
- [MIS & Management](report-catalog-2.md#mis-management) - 10 reports
- [Manufacturing](report-catalog-2.md#manufacturing) - 21 reports
- [Master Data & Audit](report-catalog-2.md#master-data-audit) - 11 reports
- [OMS](report-catalog-2.md#oms) - 27 reports
- [PIM](report-catalog-2.md#pim) - 9 reports
- [PIM / PIMS](report-catalog-3.md#pim-pims) - 16 reports
- [Procurement](report-catalog-3.md#procurement) - 29 reports
- [Procurement & GRN](report-catalog-3.md#procurement-grn) - 27 reports
- [Quality](report-catalog-3.md#quality) - 4 reports
- [Sales](report-catalog-3.md#sales) - 16 reports
- [Sales & POS](report-catalog-3.md#sales-pos) - 22 reports
- [Service](report-catalog-3.md#service) - 1 reports
- [Stock Transfer](report-catalog-3.md#stock-transfer) - 9 reports
- [WMS](report-catalog-4.md#wms) - 50 reports

## Accounting

### R5015 AP Aging

**Report id:** `cat-ap-aging`

**Parameters:**

- **Store** (`location`) - text, optional

**Columns:** Vendor Code · Vendor Name · Vendor Invoice No · Posting Date · Due Date · Outstanding Amount · Aging Bucket · Status

**Drill-down:** no.

### R5016 AR Aging

**Report id:** `cat-ar-aging`

**Parameters:**

- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Approved,Posted,Partially Paid,Paid,Overdue

**Columns:** Customer ID · Customer Name · Sales Invoice No · Posting Date · Due Date · Outstanding Amount · Aging Bucket · Status

**Drill-down:** no.

### R5034 Accounting Audit Trail

**Report id:** `cat-accounting-audit-trail`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Audit ID · Posting Date · Voucher No · Document Type · Document No · Edit Action · Field Changed · Old Value · New Value · User Name · Edited At

**Drill-down:** no.

### R5013 Balance Sheet

**Report id:** `cat-balance-sheet`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** As Of Date · GL Account · Balance

**Drill-down:** no.

### R5027 Bank Reconciliation Report

**Report id:** `cat-bank-reconciliation-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Posting Date · Bank Account · Bank Statement Ref · Voucher No · Reference No · Debit Amount · Credit Amount · Reconciliation Status · Remarks

**Drill-down:** no.

### R5032 Budget vs Actual

**Report id:** `cat-budget-vs-actual`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** From Date · To Date · Department · Cost Center *(sensitive)* · GL Account · Target Amount · Net Amount · Amount Variance · Achievement %

**Drill-down:** no.

### R5014 Cash Flow Statement

**Report id:** `cat-cash-flow-statement`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** From Date · To Date · GL Account · Debit Amount · Credit Amount · Net Amount

**Drill-down:** no.

### R5031 Cost Center P&L

**Report id:** `cat-cost-center-p-and-l`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** From Date · To Date · Department · Cost Center *(sensitive)* · GL Account · Debit Amount · Credit Amount · Net Amount

**Drill-down:** no.

### R5018 Customer Ledger

**Report id:** `cat-customer-ledger`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Posting Date · Customer ID · Customer Name · Document Type · Document No · Debit Amount · Credit Amount · Balance

**Drill-down:** no.

### R5026 Debit / Credit Note Register

**Report id:** `cat-debit-credit-note-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Document Type · Document No · Vendor Code · Customer ID · Taxable Amount · GST Amount · Net Amount · Reason · Status

**Drill-down:** no.

### R5030 Depreciation Schedule

**Report id:** `cat-depreciation-schedule`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Active,Capitalised,Disposed,Retired

**Columns:** From Date · To Date · Item Code · Item Name · Purchase Price *(sensitive)* · Debit Amount · Balance · Status

**Drill-down:** no.

### R5021 Finance Approval Pending Report

**Report id:** `cat-finance-approval-pending-report`

**Parameters:**

- **Store** (`location`) - text, optional

**Columns:** Document Type · Document No · Document Date · Vendor Name · Amount · Approval Level · Pending With · Ageing Days · Status

**Drill-down:** no.

### R5029 Fixed Asset Register

**Report id:** `cat-fixed-asset-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Active,Capitalised,Disposed,Retired

**Columns:** Document Date · Document No · Item Code · Item Name · Store Code · Cost Center *(sensitive)* · Purchase Price *(sensitive)* · Status · Created At

**Drill-down:** no.

### R5010 General Ledger

**Report id:** `cat-general-ledger`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Posting Date · Voucher No · Document Type · Document No · GL Account · Cost Center *(sensitive)* · Debit Amount · Credit Amount · Balance · Remarks

**Drill-down:** no.

### R5033 Intercompany Reconciliation

**Report id:** `cat-intercompany-reconciliation`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Posting Date · Legal Entity · Document Type · Document No · Debit Amount · Credit Amount · Balance · Reconciliation Status

**Drill-down:** no.

### R5025 Journal Voucher Register

**Report id:** `cat-journal-voucher-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Approved,Posted,Reversed,Rejected

**Columns:** Posting Date · Voucher No · GL Account · Cost Center *(sensitive)* · Debit Amount · Credit Amount · Remarks · Created By · Approved By

**Drill-down:** no.

### R5020 Payment Proposal Register

**Report id:** `cat-payment-proposal-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Approved,Paid,Rejected

**Columns:** Payment Proposal No · Posting Date · Vendor Code · Vendor Name · Proposed Payment Amount · Status · Approved By · Approval Date

**Drill-down:** no.

### R5023 Payment Register

**Report id:** `cat-payment-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Payment Date · Voucher No · Vendor Code · Vendor Name · Bank Account · Net Amount · Reference No · Payment Status

**Drill-down:** no.

### R5035 Period Close Checklist

**Report id:** `cat-period-close-checklist`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** From Date · To Date · Legal Entity · Document Type · Status · User Name · Approved By · Approved At · Remarks

**Drill-down:** no.

### R5012 Profit & Loss Statement

**Report id:** `cat-profit-and-loss-statement`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** From Date · To Date · GL Account · Department · Cost Center *(sensitive)* · Debit Amount · Credit Amount · Net Amount

**Drill-down:** no.

### R5024 Receipt Register

**Report id:** `cat-receipt-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Payment Date · Voucher No · Customer ID · Customer Name · Bank Account · Net Amount · Reference No · Status

**Drill-down:** no.

### R5022 Sales Invoice Accounting Register

**Report id:** `cat-sales-invoice-accounting-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Approved,Posted,Partially Paid,Paid,Overdue

**Columns:** Posting Date · Sales Invoice No · Customer ID · Customer Name · Customer GSTIN · Taxable Amount · GST Amount · Net Amount · Outstanding Amount · Status

**Drill-down:** no.

### R5028 TDS Register

**Report id:** `cat-tds-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Posting Date · Vendor Code · Vendor Name · Document No · GL Account · Taxable Amount · GST % · Net Amount · Status

**Drill-down:** no.

### R5011 Trial Balance

**Report id:** `cat-trial-balance`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** From Date · To Date · GL Account · Opening Stock Qty · Debit Amount · Credit Amount · Balance

**Drill-down:** no.

### R5019 Vendor Invoice Register

**Report id:** `cat-vendor-invoice-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Approved,Partially Paid,Paid,Cancelled

**Columns:** Posting Date · Vendor Invoice No · Vendor Code · Vendor Name · Vendor GSTIN · Taxable Amount · GST Amount · Net Amount · Due Date · Payment Status

**Drill-down:** no.

### R5017 Vendor Ledger

**Report id:** `cat-vendor-ledger`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Posting Date · Vendor Code · Vendor Name · Document Type · Document No · Debit Amount · Credit Amount · Balance

**Drill-down:** no.

## Admin

### R9035 Duplicate items

**Report id:** `duplicate-items`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Group · Code · Name · Why it matches · Proposal · Kept because · Transactions · Filled fields · Created

**Drill-down:** no.

### R9034 Duplicate suppliers

**Report id:** `duplicate-suppliers`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Group · Code · Name · Why it matches · Proposal · Kept because · Transactions · Filled fields · Created

**Drill-down:** no.

### R9027 Failed prints and fallbacks

**Report id:** `print-failures`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** When · Print · Document · Printer · Outcome · Detail · By

**Drill-down:** no.

### R9022 Knowledge Center Feedback

**Report id:** `help-article-feedback`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Article Slug · Marked Helpful · Marked Not Helpful · Total Responses · Helpful % · Last Feedback

**Drill-down:** no.

### R9028 Missing regulatory print data

**Report id:** `missing-regulatory-print-data`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Record · Code · Name · Missing · Why it matters

**Drill-down:** no.

### R9062 Own approval decisions

**Report id:** `own-approval-decisions`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Decided · Document type · Document · Decision · Decided by · Role · Amount · Reason

**Drill-down:** no.

### R9033 Print and reprint audit

**Report id:** `print-reprint-audit`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Document · Record · Prints · Reprints · Last reprint reason · Last by · Approved reprints · Anomaly

**Drill-down:** no.

### R9026 Print template coverage

**Report id:** `print-template-coverage`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Print · Record · Templates · Default template · Profiles · Copies · Printed (30 days) · Changes awaiting approval

**Drill-down:** no.

## Assets

### R5079 Asset Register

**Report id:** `asset-register`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Asset ID · Code · Category · Cost *(sensitive)* · Location · Custodian · Status · Accumulated Depreciation *(sensitive)* · Net Block *(sensitive)*

**Drill-down:** no.

## BI

### R9032 Report Performance

**Report id:** `report-performance`

**Parameters:**

- **From (optional)** (`start`) - date, optional
- **To (optional)** (`end`) - date, optional

**Columns:** Report · Runs · Avg Duration (ms) · Max Duration (ms) · Avg Rows · Last Run

**Drill-down:** no.

## CRM

### R6034 Birthday / Anniversary Campaign List

**Report id:** `cat-birthday-anniversary-campaign-list`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Customer ID · Customer Name · Customer Mobile · Campaign · Segment · Last Sale Date · Loyalty Points · Status

**Drill-down:** no.

### R6042 CRM Customer Summary

**Report id:** `crm-customer-summary`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Lifecycle · Customers · Spend (net of returns) *(sensitive)* · Average spend *(sensitive)* · Offers by SMS · Offers by WhatsApp · Offers by email

**Drill-down:** no.

### R6029 Campaign Performance

**Report id:** `cat-campaign-performance`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** From Date · To Date · Campaign · Channel · Bill Count · Net Sales Amount · Discount Amount · Achievement %

**Drill-down:** no.

### R6039 Campaign ROI

**Report id:** `campaign-roi`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Campaign ID · Campaign · Customers Targeted · Attributed Revenue *(sensitive)* · Cost *(sensitive)* · ROI *(sensitive)*

**Drill-down:** no.

### R6045 Campaign Summary

**Report id:** `crm-campaign-summary`

**Parameters:**

- **From** (`from_date`) - date, optional
- **To** (`to_date`) - date, optional

**Columns:** Campaign · Run · Channel · Started · Status · Matched · Hold-out · Not sent · Sent · Delivered · Failed · Bills credited · Sales credited *(sensitive)* · Cost *(sensitive)*

**Drill-down:** no.

### R6052 Clienteling Tasks

**Report id:** `crm-clienteling`

**Parameters:**

- **From** (`from_date`) - date, optional
- **To** (`to_date`) - date, optional

**Columns:** Store · Owner · Kind · Open · Overdue · Done · Appointments

**Drill-down:** no.

### R6041 Cohort Retention

**Report id:** `cohort-retention`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Cohort Month · Cohort Size · Month Offset · Retained

**Drill-down:** no.

### R6036 Complaint / Service Case Register

**Report id:** `cat-complaint-service-case-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Open,In Progress,Resolved,Closed,Cancelled

**Columns:** Case No · Created At · Customer ID · Customer Name · Customer Mobile · Store Name · Case Status · Reason · User Name · Remarks

**Drill-down:** no.

### R6043 Consent Audit

**Report id:** `crm-consent-audit`

**Parameters:**

- **From** (`from_date`) - date, optional
- **To** (`to_date`) - date, optional

**Columns:** Recorded · Customer · Name · Channel · Purpose · Action · Source · Recorded by · Notice · Evidence

**Drill-down:** no.

### R6033 Coupon / Voucher Usage Report

**Report id:** `cat-coupon-voucher-usage-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Customer ID · Customer Name · Coupon Code · Campaign · Sales Invoice No · Discount Amount · Net Amount · Status

**Drill-down:** no.

### R6050 Coupon Use

**Report id:** `crm-coupon-use`

**Parameters:**

- **From** (`from_date`) - date, optional
- **To** (`to_date`) - date, optional

**Columns:** Issued · Code · Customer · Offer · From · Expires · Used · Status

**Drill-down:** no.

### R6048 Credited Sales

**Report id:** `crm-credited-sales`

**Parameters:**

- **From** (`from_date`) - date, optional
- **To** (`to_date`) - date, optional

**Columns:** Bill date · Bill · Store · Customer · Credited to · Message sent · Amount *(sensitive)*

**Drill-down:** no.

### R6058 Customer 360

**Report id:** `customer-360`

**Parameters:**

- **Customer** (`customer_id`) - link, **required**, one of: Customer

**Columns:** Customer · Loyalty Balance *(sensitive)* · POS Purchases · POS Spend *(sensitive)* · Last Purchase · Invoices · Invoice Total *(sensitive)*

**Drill-down:** no.

### R6026 Customer 360 Summary

**Report id:** `cat-customer-360-summary`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Customer ID · Customer Name · Customer Mobile · Segment · Loyalty Points · Last Sale Date · Net Sales Amount · Bill Count · Feedback Score · Status

**Drill-down:** no.

### R6038 Customer Inactivity / Churn Report

**Report id:** `cat-customer-inactivity-churn-report`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Customer ID · Customer Name · Customer Mobile · Last Sale Date · Bill Count · Net Sales Amount · Segment · Status

**Drill-down:** no.

### R6040 Customer Lifetime Value

**Report id:** `customer-lifetime-value`

**Parameters:**

- **Churn Threshold Days (default 90)** (`churn_days`) - text, optional

**Columns:** Customer · Lifetime Value *(sensitive)* · Orders · First Order · Last Order · Churned?

**Drill-down:** no.

### R6037 Customer Merge / Mobile Change Audit

**Report id:** `cat-customer-merge-mobile-change-audit`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Audit ID · Customer ID · Customer Name · Field Changed · Old Value · New Value · Edit Reason · Edited By · Edited At

**Drill-down:** no.

### R6030 Customer Segmentation Report

**Report id:** `cat-customer-segmentation-report`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Customer ID · Customer Name · Customer Mobile · Segment · RFM Score · Bill Count · Net Sales Amount · Last Sale Date

**Drill-down:** no.

### R6076 Customer affinity and next best offer

**Report id:** `customer-affinity`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Customer · Name · Bills · Spend *(sensitive)* · Favourite category · Share of spend % · Last bill · Next best offer · Offer item

**Drill-down:** no.

### R6075 Customer pulse

**Report id:** `crm-pulse`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Measure · Value · How it is counted

**Drill-down:** no.

### R6071 Customers Sharing a Mobile Number

**Report id:** `customer-duplicate-phones`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Mobile *(sensitive)* · Customers · Customer codes and names

**Drill-down:** no.

### R6053 Feedback and NPS

**Report id:** `crm-feedback`

**Parameters:**

- **From** (`from_date`) - date, optional
- **To** (`to_date`) - date, optional

**Columns:** Store · Asked · Answers · Promoters · Detractors · NPS · Tickets opened

**Drill-down:** no.

### R6047 Journey Performance

**Report id:** `crm-journey-performance`

**Parameters:**

- **From** (`from_date`) - date, optional
- **To** (`to_date`) - date, optional

**Columns:** Journey · On · Entered · In it now · Finished · Reached the goal · Messages sent

**Drill-down:** no.

### R6070 Loyalty Ledger Summary

**Report id:** `loyalty-summary`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Customer · Total Earned · Total Redeemed · Current Balance *(sensitive)* · Transactions

**Drill-down:** no.

### R6032 Loyalty Points Ledger

**Report id:** `cat-loyalty-points-ledger`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Customer ID · Customer Name · Sales Invoice No · Sales Return No · Loyalty Points · Edit Action · Balance

**Drill-down:** no.

### R6057 Loyalty Points Liability

**Report id:** `points-liability`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Outstanding Points · Liability Value *(sensitive)* · Customers

**Drill-down:** no.

### R6059 Loyalty Points Movement

**Report id:** `loyalty-points-movement`

**Parameters:**

- **From** (`from_date`) - date, optional
- **To** (`to_date`) - date, optional

**Columns:** Movement · Points · Value *(sensitive)*

**Drill-down:** no.

### R6054 Message Cost

**Report id:** `crm-message-cost`

**Parameters:**

- **From** (`from_date`) - date, optional
- **To** (`to_date`) - date, optional

**Columns:** Month · Channel · Messages · SMS parts · Estimated *(sensitive)* · Charged (reported) *(sensitive)*

**Drill-down:** no.

### R6046 Message Detail

**Report id:** `crm-message-detail`

**Parameters:**

- **From** (`from_date`) - date, optional
- **To** (`to_date`) - date, optional
- **Status** (`status`) - select, optional, one of: ,Queued,Sending,Accepted,Delivered,Read,Failed,Unknown,Suppressed,Expired,Cancelled,HeldOut,Simulated

**Columns:** Queued · From · Customer · Name · Channel · Purpose · Status · Reason · To · SMS parts · Cost *(sensitive)*

**Drill-down:** no.

### R6056 RFM Customer Segmentation

**Report id:** `rfm-segmentation`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Customer · Recency (days) · Frequency · Monetary *(sensitive)* · R · F · M · Segment

**Drill-down:** no.

### R6049 RFM and Lifecycle

**Report id:** `crm-rfm-lifecycle`

**Parameters:**

- **Lifecycle** (`lifecycle`) - select, optional, one of: ,New,Active repeat,Reactivated,At risk,Lapsed,Never bought

**Columns:** Customer · Name · Lifecycle · RFM · Bills · Spend *(sensitive)* · Days since last bill

**Drill-down:** no.

### R6031 Repeat Purchase Report

**Report id:** `cat-repeat-purchase-report`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Customer ID · Customer Name · Customer Mobile · Bill Count · Net Sales Amount · Last Sale Date · Segment

**Drill-down:** no.

### R6055 Sales Pipeline

**Report id:** `crm-pipeline`

**Parameters:**

- **Deals** (`status`) - select, optional, one of: Open,Won,Lost,All

**Columns:** Deal · Customer · Owner · Stage · Value *(sensitive)* · Chance % · Weighted *(sensitive)* · Expected close · Status · Sales order

**Drill-down:** no.

### R6044 Segment Members

**Report id:** `crm-segment-members`

**Parameters:**

- **Segment** (`segment_id`) - segment, **required**

**Columns:** Customer · Name · Phone · Email · Lifecycle · RFM · Bills · Spend *(sensitive)* · Last bill

**Drill-down:** no.

### R6051 Service SLA

**Report id:** `crm-service-sla`

**Parameters:**

- **From** (`from_date`) - date, optional
- **To** (`to_date`) - date, optional

**Columns:** Ticket · Opened · Customer · Store · State · Respond by · Response late · Resolve by · Resolution late

**Drill-down:** no.

### R6077 Suggested segments

**Report id:** `suggested-segments`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Segment · Customers today · Build it with · Why

**Drill-down:** no.

## E-commerce & Integration

### R6002 E-commerce Sales Order Item Detail

**Report id:** `cat-e-commerce-sales-order-item-detail`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Order Date · Order ID · Shipment ID · Invoice Code · Sales Channel · Outlet ID · Outlet Name · Channel SKU · SKU · Item Name · Qty · Line Status · Invoice Status · UC Status · POS Bill Status · POS Invoice No · Package Amount · Tracking Number · Shipping Provider

**Drill-down:** no.

### R6001 E-commerce Sales Order Summary

**Report id:** `cat-e-commerce-sales-order-summary`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Order Date · Order ID · Shipment ID · Shipment Sequence · Invoice Code · Invoice Date · Manifest Code · Sales Channel · Outlet ID · Outlet Name · UC Status · Invoice Status · POS Bill Status · POS Invoice No · Qty · Package Amount · Tracking Number · Shipping Provider

**Drill-down:** no.

### R6005 ERP vs Unicommerce Inventory Reconciliation - Itemwise

**Report id:** `cat-erp-vs-unicommerce-inventory-reconciliation-itemwise`

**Parameters:**

- **Store** (`location`) - text, optional

**Columns:** As Of Date · ERP Sync Time · Outlet ID · Outlet Name · UC Facility Code · SKU · Barcode · ERP Inventory Qty · Unicommerce Inventory Qty · Variance Qty · Variance Status · Mapping Status

**Drill-down:** no.

### R6006 ERP vs Unicommerce Inventory Reconciliation - Summary

**Report id:** `cat-erp-vs-unicommerce-inventory-reconciliation-summary`

**Parameters:**

- **Store** (`location`) - text, optional

**Columns:** As Of Date · Latest ERP Sync Time · SKU · Item Name · ERP Inventory Qty · Unicommerce Inventory Qty · Variance Qty · Mismatch Outlet Count · Variance Status · Mapping Status

**Drill-down:** no.

### R6011 Integration Retry / Failure Audit

**Report id:** `cat-integration-retry-failure-audit`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Created At · Source Document Type · Source Document No · Integration Status · Error Code · Error Message · Retry Count · Last Retry At · User Name

**Drill-down:** no.

### R6007 Inventory Sync Log

**Report id:** `cat-inventory-sync-log`

**Parameters:**

- **Store** (`location`) - text, optional

**Columns:** ERP Sync Time · Outlet ID · Outlet Name · UC Facility Code · SKU · ERP Inventory Qty · Unicommerce Inventory Qty · Integration Status · Error Code · Error Message · Retry Count

**Drill-down:** no.

### R6009 Marketplace Order Status Summary

**Report id:** `cat-marketplace-order-status-summary`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** From Date · To Date · Sales Channel · UC Status · POS Bill Status · Invoice Status · Bill Count · Qty · Net Amount

**Drill-down:** no.

### R6010 Online Return Register

**Report id:** `cat-online-return-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Sales Return No · Original Bill No · Order ID · Shipment ID · Sales Channel · Outlet Name · SKU · Barcode · Return Qty · Net Amount · Status

**Drill-down:** no.

### R6008 Order Sync Log

**Report id:** `cat-order-sync-log`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Created At · Order ID · Shipment ID · Sales Channel · Outlet Name · Integration Status · Error Code · Error Message · Retry Count · Last Retry At

**Drill-down:** no.

### R6012 Outlet / Facility Mapping Summary

**Report id:** `cat-outlet-facility-mapping-summary`

**Parameters:**

- **Store** (`location`) - text, optional

**Columns:** Outlet ID · Outlet Name · UC Facility Code · Mapping Status · Status · Created By

**Drill-down:** no.

### R6003 Pending Sales Order Stock

**Report id:** `cat-pending-sales-order-stock`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Order Date · Order ID · Shipment ID · Outlet Name · SKU · Item Name · Qty · Available Qty · UC Status · POS Bill Status · Status

**Drill-down:** no.

### R6004 Sales Order Integration Error

**Report id:** `cat-sales-order-integration-error`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Order Date · Order ID · Shipment ID · Sales Channel · Integration Status · Error Code · Error Message · Retry Count · Last Retry At

**Drill-down:** no.

## Exceptions

### R9030 Failed Syncs

**Report id:** `exception-failed-syncs`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Event ID · Event · Attempts · Queued

**Drill-down:** no.

### R9024 Inactive Items With Stock

**Report id:** `inactive-items-with-stock`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** SKU · Item · Status · Store · On hand

**Drill-down:** no.

### R9025 Item Exceptions

**Report id:** `item-exceptions`

**Parameters:**

- **Status** (`status`) - select, optional, one of: ,Open,Logged,Resolved

**Columns:** Date · Type · Source · SKU · Store · Code · What happened · Qty · Status

**Drill-down:** no.

### R9023 Item Master Completeness

**Report id:** `item-master-completeness`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** SKU · Item · Item Type · Missing

**Drill-down:** no.

### R9031 Negative Stock Flags

**Report id:** `exception-negative-stock`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Flag ID · SKU · Location · Cart · Shortfall · Resulting Available · Flagged

**Drill-down:** no.

### R9029 Stale Approvals

**Report id:** `exception-stale-approvals`

**Parameters:**

- **Threshold Hours (default 24)** (`threshold_hours`) - text, optional

**Columns:** Doctype · Document · Submitted · Hours Pending

**Drill-down:** no.

## Expense Management

### R5046 Accounting Export Report

**Report id:** `cat-accounting-export-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Claim No · Posting Date · Employee ID · Employee Name · Expense Category · GL Account · Cost Center *(sensitive)* · Eligible Amount · GST Amount · Status

**Drill-down:** no.

### R5038 Approved Pending Payment

**Report id:** `cat-approved-pending-payment`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Submitted,Verified,Paid,Rejected

**Columns:** Claim No · Expense Date · Employee ID · Employee Name · Department · Eligible Amount · Approval Status · Payment Status · SLA Age Hours

**Drill-down:** no.

### R5037 Claims Pending Approval

**Report id:** `cat-claims-pending-approval`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Submitted,Verified,Paid,Rejected

**Columns:** Claim No · Expense Date · Employee ID · Employee Name · Department · Expense Category · Claim Amount · Approval Status · SLA Age Hours · Manager Name

**Drill-down:** no.

### R5042 Department / Category / Month Summary

**Report id:** `cat-department-category-month-summary`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Submitted,Verified,Paid,Rejected

**Columns:** From Date · To Date · Department · Expense Category · Claim Amount · Eligible Amount · Headcount

**Drill-down:** no.

### R5043 Employee Expense Summary

**Report id:** `cat-employee-expense-summary`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Submitted,Verified,Paid,Rejected

**Columns:** From Date · To Date · Employee ID · Employee Name · Department · Claim Amount · Eligible Amount · Payment Status

**Drill-down:** no.

### R5045 Expense Advance Settlement

**Report id:** `cat-expense-advance-settlement`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Submitted,Verified,Paid,Rejected

**Columns:** Document Date · Employee ID · Employee Name · Advance No · Advance Amount · Advance Adjusted Amount · Advance Balance Amount · Status

**Drill-down:** no.

### R5041 Expense Aging / SLA Report

**Report id:** `cat-expense-aging-sla-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Submitted,Verified,Paid,Rejected

**Columns:** Claim No · Expense Date · Employee ID · Department · Claim Amount · Approval Status · Payment Status · SLA Due At · SLA Age Hours · Status

**Drill-down:** no.

### R5036 Expense Claim Register

**Report id:** `cat-expense-claim-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Submitted,Verified,Paid,Rejected

**Columns:** Claim No · Expense Date · Employee ID · Employee Name · Department · Expense Category · Claim Amount · Eligible Amount · Approval Status · Payment Status · Status

**Drill-down:** no.

### R5039 Paid Claims Register

**Report id:** `cat-paid-claims-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Submitted,Verified,Paid,Rejected

**Columns:** Claim No · Expense Date · Employee ID · Employee Name · Eligible Amount · Payment Date · UTR No · Payment Status

**Drill-down:** no.

### R5044 Policy Violation / Exception Report

**Report id:** `cat-policy-violation-exception-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Submitted,Verified,Paid,Rejected

**Columns:** Claim No · Employee ID · Employee Name · Expense Category · Claim Amount · Eligible Amount · Policy Exception · Approval Status · Status

**Drill-down:** no.

### R5040 Rejected / Returned Claims

**Report id:** `cat-rejected-returned-claims`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Submitted,Verified,Paid,Rejected

**Columns:** Claim No · Expense Date · Employee ID · Employee Name · Claim Amount · Approval Status · Reason · Remarks · User Name

**Drill-down:** no.

## Expenses

### R5175 Card lines not matched

**Report id:** `card-lines-unmatched`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Card · Card holder · Date · Description · Amount *(sensitive)* · Claims that fit

**Drill-down:** no.

### R5171 Employee advance balance

**Report id:** `employee-advance-balance`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Employee · Advanced *(sensitive)* · Settled *(sensitive)* · Balance *(sensitive)*

**Drill-down:** no.

### R5174 Travel requests

**Report id:** `travel-requests`

**Parameters:**

- **Status** (`status`) - select, optional, one of: ,Draft,Pending Approval,Approved,Rejected

**Columns:** Request · Employee · Destination · From · To · Status · Estimated *(sensitive)* · Advance paid *(sensitive)* · Claimed *(sensitive)* · Left of estimate *(sensitive)*

**Drill-down:** no.

## Finance

### R5060 Balance Sheet

**Report id:** `balance-sheet`

**Parameters:**

- **As Of** (`as_of`) - date, **required**
- **Cost Center (optional)** (`cost_center`) - text, optional
- **Department (optional)** (`department`) - text, optional
- **Entity (optional)** (`entity`) - text, optional

**Columns:** Account Code · Account Name · Type · Amount *(sensitive)*

**Drill-down:** yes - a row's **View Details** opens the transactions behind it.

### R5178 Balance Sheet (Schedule III)

**Report id:** `schedule3-balance-sheet`

**Parameters:**

- **Financial year (e.g. 2025-26)** (`year`) - text, optional

**Columns:** Ref · Particulars · This year *(sensitive)* · Last year *(sensitive)* · GL accounts

**Drill-down:** no.

### R5078 Bank Book

**Report id:** `bank-book`

**Parameters:**

- **Bank Account** (`bank_account`) - text, **required**

**Columns:** Date · Document Type · Document ID · Debit *(sensitive)* · Credit *(sensitive)* · Running Balance *(sensitive)*

**Drill-down:** no.

### R5047 Budget vs Actual

**Report id:** `budget-variance`

**Parameters:**

- **From** (`start`) - date, **required**
- **To** (`end`) - date, **required**

**Columns:** Cost Center · Account · Planned *(sensitive)* · Actual *(sensitive)* · Variance *(sensitive)*

**Drill-down:** no.

### R5077 Cash Book

**Report id:** `cash-book`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Date · Document Type · Document ID · Debit *(sensitive)* · Credit *(sensitive)* · Running Balance *(sensitive)*

**Drill-down:** no.

### R5049 Cash Flow Forecast

**Report id:** `cash-flow-forecast`

**Parameters:**

- **As Of** (`as_of`) - date, **required**
- **Horizon (days)** (`horizon_days`) - text, optional

**Columns:** Date · Expected Inflow *(sensitive)* · Expected Outflow *(sensitive)* · Projected Balance *(sensitive)*

**Drill-down:** no.

### R5061 Cash Flow Statement

**Report id:** `cash-flow-statement`

**Parameters:**

- **From** (`start`) - date, **required**
- **To** (`end`) - date, **required**

**Columns:** Activity · Cash In *(sensitive)* · Cash Out *(sensitive)* · Net Change *(sensitive)*

**Drill-down:** no.

### R5173 Cash position

**Report id:** `cash-position`

**Parameters:**

- **As of** (`as_of`) - date, optional

**Columns:** Section · Item · Now *(sensitive)* · Week 1 *(sensitive)* · Week 2 *(sensitive)* · Week 3 *(sensitive)* · Week 4 *(sensitive)* · Later *(sensitive)* · Total *(sensitive)*

**Drill-down:** no.

### R5071 Consolidated Trial Balance

**Report id:** `consolidated-trial-balance`

**Parameters:**

- **As Of** (`as_of`) - date, **required**

**Columns:** Account · Account Name · Type · Debit (pre-elimination) *(sensitive)* · Credit (pre-elimination) *(sensitive)* · Debit (consolidated) *(sensitive)* · Credit (consolidated) *(sensitive)*

**Drill-down:** no.

### R5067 Cost Center P&L

**Report id:** `cost-center-pl`

**Parameters:**

- **From** (`start`) - date, **required**
- **To** (`end`) - date, **required**

**Columns:** Cost Center · Name · Type · Amount *(sensitive)*

**Drill-down:** yes - a row's **View Details** opens the transactions behind it.

### R5085 Customer receipts

**Report id:** `customer-receipts`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Customer** (`customer`) - text, optional

**Columns:** Date · Receipt · Customer · Store · Mode · Reference · Amount · TDS · To invoices · Invoices · On account · Advance no.

**Drill-down:** no.

### R5084 Day Book

**Report id:** `day-book`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Date · Voucher type · Voucher · Account · Account name · Debit *(sensitive)* · Credit *(sensitive)* · By

**Drill-down:** no.

### R5054 Deferred Revenue Roll-Forward

**Report id:** `deferred-revenue-roll-forward`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Schedule · Invoice · Total *(sensitive)* · Recognized Months · Term Months · Recognized *(sensitive)* · Remaining *(sensitive)* · Status

**Drill-down:** no.

### R5068 Department P&L

**Report id:** `department-pl`

**Parameters:**

- **From** (`start`) - date, **required**
- **To** (`end`) - date, **required**

**Columns:** Department · Name · Type · Amount *(sensitive)*

**Drill-down:** yes - a row's **View Details** opens the transactions behind it.

### R5048 Dunning Queue

**Report id:** `dunning-queue`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Invoice · Customer · Due Date · Days Overdue · Amount *(sensitive)* · Tier · Last Notified

**Drill-down:** no.

### R5056 E-Invoice / IRN Status Register

**Report id:** `einvoice-irn-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **GSTIN** (`gstin`) - text, optional
- **State** (`state`) - select, optional, one of: ,NEEDS ACTION,QUEUED,UNKNOWN,REJECTED,ACKNOWLEDGED,CANCELLED

**Columns:** Date · Type · Number · Seller GSTIN · IRN state · IRN · Ack No · Ack Date · Made by · Cancelled

**Drill-down:** no.

### R5057 E-Invoice Error / Retry Report

**Report id:** `einvoice-errors`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **GSTIN** (`gstin`) - text, optional

**Columns:** Date · Type · Number · Seller GSTIN · IRN state · Attempts · Next try · Last error / what to fix

**Drill-down:** no.

### R5069 Entity Trial Balance

**Report id:** `entity-trial-balance`

**Parameters:**

- **From** (`start`) - date, **required**
- **To** (`end`) - date, **required**

**Columns:** Entity · Account · Account Name · Type · Debit *(sensitive)* · Credit *(sensitive)*

**Drill-down:** no.

### R5051 FX Gain/Loss Register

**Report id:** `fx-gain-loss-register`

**Parameters:**

- **From (YYYY-MM-DD, default 3 months back)** (`from_date`) - text, optional
- **To (YYYY-MM-DD, default today)** (`to_date`) - text, optional
- **Kind (realised / unrealised, blank for both)** (`kind`) - text, optional

**Columns:** Posted · Kind · Account · Account Name · Document Type · Document · Currency · Rate · Gain · Loss · Net

**Drill-down:** no.

### R5176 Form 140 (TDS on vendors)

**Report id:** `tds-form-140`

**Parameters:**

- **Financial year** (`fin_year`) - text, **required**
- **Quarter** (`quarter`) - select, **required**, one of: Q1,Q2,Q3,Q4

**Columns:** Section · Payment code · Vendor · Vendor name · PAN *(sensitive)* · PAN note · Bill · Paid on · Amount paid · Rate % · TDS · Challan · BSR code · Challan date

**Drill-down:** no.

### R5062 GL Drill-down (by Account)

**Report id:** `gl-drilldown`

**Parameters:**

- **Account Code** (`account_code`) - text, **required**

**Columns:** Document Type · Document ID · Line · Debit *(sensitive)* · Credit *(sensitive)* · Running Balance *(sensitive)* · Date

**Drill-down:** no.

### R5066 GL Posting Review (by poster)

**Report id:** `gl-posting-review`

**Parameters:**

- **From** (`start`) - date, **required**
- **To** (`end`) - date, **required**

**Columns:** Posted by · Source commands · GL lines · Documents · Debit *(sensitive)* · Credit *(sensitive)* · First posted · Last posted

**Drill-down:** yes - a row's **View Details** opens the transactions behind it.

### R5076 GST Return Summary

**Report id:** `gst-return-summary`

**Parameters:**

- **From** (`start`) - date, **required**
- **To** (`end`) - date, **required**

**Columns:** From · To · Taxable Value *(sensitive)* · Output CGST *(sensitive)* · Output SGST *(sensitive)* · Output IGST *(sensitive)* · Total Tax Liability *(sensitive)* · Input Tax Credit *(sensitive)* · Net GST Payable *(sensitive)* · Exempt Value *(sensitive)* · Nil-Rated Value *(sensitive)* · Zero-Rated Value *(sensitive)* · Total Non-Taxable *(sensitive)* · Transactions

**Drill-down:** yes - a row's **View Details** opens the transactions behind it.

### R5170 GSTR-2B reconciliation

**Report id:** `gstr2b-reconciliation`

**Parameters:**

- **Month (YYYY-MM)** (`month`) - text, **required**
- **Status** (`status`) - text, optional

**Columns:** Status · Supplier GSTIN · Supplier · Type · Number · Date · Value · Tax · Bill / note · Why · Decision

**Drill-down:** no.

### R5065 General Journal (who posted what)

**Report id:** `gl-journal`

**Parameters:**

- **From** (`start`) - date, **required**
- **To** (`end`) - date, **required**
- **Document type (optional)** (`document_type`) - text, optional
- **Posted by (username, service:job, or "before attribution")** (`posted_by`) - text, optional
- **Attribution** (`attribution`) - select, optional, one of: All,Attributed,Before attribution

**Columns:** Posted at · Document Type · Document · Account · Account Name · Debit *(sensitive)* · Credit *(sensitive)* · Posted by · Source command

**Drill-down:** no.

### R5083 Gift Card Ledger

**Report id:** `stored-value-ledger`

**Parameters:**

- **Last 4 digits** (`card`) - text, optional
- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** When · Card · # · Event · Amount · Balance after · Source · Store · User · Reason

**Drill-down:** no.

### R5082 Gift Card Liability

**Report id:** `stored-value-liability`

**Parameters:**

- **Status** (`status`) - select, optional, one of: ,Inactive,Active,Partially redeemed,Fully redeemed,Blocked,Cancelled

**Columns:** Card · Card ID · Profile · Status · Loaded · Used / cancelled · Outstanding · Expires · Store issued

**Drill-down:** no.

### R5058 IRN Portal Manual Upload Report

**Report id:** `einvoice-manual-upload`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **GSTIN** (`gstin`) - text, optional

**Columns:** Date · Type · Number · Seller GSTIN · IRN state · Why · IRN (when entered)

**Drill-down:** no.

### R5053 Input credit past its deadline

**Report id:** `itc-past-deadline`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Document · Type · Vendor · Invoice date · Deadline

**Drill-down:** no.

### R5070 Intercompany Reconciliation

**Report id:** `intercompany-reconciliation`

**Parameters:**

- **As Of** (`as_of`) - date, **required**

**Columns:** From Entity · To Entity · IC Ledger Amount *(sensitive)* · From Entity 1700 Balance *(sensitive)* · To Entity 2500 Balance *(sensitive)* · Variance *(sensitive)* · In Balance

**Drill-down:** no.

### R5050 Open FX Exposure

**Report id:** `fx-open-item-exposure`

**Parameters:**

- **As Of (YYYY-MM-DD, default today)** (`as_of`) - text, optional
- **Rate Type (Closing/Spot/Average)** (`rate_type`) - text, optional

**Columns:** Document Type · Document · Currency · Amount (txn) · Booked Rate · Booked (functional) · Carrying · Rate Now · Revalued · Unrealised Movement · Last Revalued · Note

**Drill-down:** no.

### R5088 Order to cash mismatches

**Report id:** `order-to-cash`

**Parameters:**

- **Include dismissed** (`all`) - select, optional, one of: No,Yes

**Columns:** Mismatch · Order · Invoice · Customer · SKU · Shipped qty · Invoiced qty · Invoiced *(sensitive)* · Paid *(sensitive)* · Difference · Owner · What it suggests · Exception · Note

**Drill-down:** no.

### R5072 POS Sale Reconciliation

**Report id:** `pos-sale-reconciliation`

**Parameters:**

- **From** (`from_date`) - date, optional
- **To** (`to_date`) - date, optional

**Columns:** Sale · Status · Payment State · Qty Sold · Qty in Stock Ledger · Cart Total *(sensitive)* · Revenue Posted *(sensitive)* · COGS Posted *(sensitive)* · Tax Posted *(sensitive)* · Tender Posted *(sensitive)* · Points Burned · Event Published · Verdict · Detail

**Drill-down:** no.

### R5074 Payables Ageing

**Report id:** `payables-ageing`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Age Bucket · Open Items · Outstanding Amount *(sensitive)*

**Drill-down:** yes - a row's **View Details** opens the transactions behind it.

### R5055 Prepaid Expense Roll-Forward

**Report id:** `prepaid-expense-roll-forward`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Schedule · Expense Account · Total *(sensitive)* · Recognized Months · Term Months · Recognized *(sensitive)* · Remaining *(sensitive)* · Status

**Drill-down:** no.

### R5059 Profit & Loss

**Report id:** `profit-and-loss`

**Parameters:**

- **From** (`start`) - date, **required**
- **To** (`end`) - date, **required**
- **Cost Center (optional)** (`cost_center`) - text, optional
- **Department (optional)** (`department`) - text, optional
- **Entity (optional)** (`entity`) - text, optional

**Columns:** Account Code · Account Name · Type · Amount *(sensitive)*

**Drill-down:** yes - a row's **View Details** opens the transactions behind it.

### R5179 Profit and Loss (Schedule III)

**Report id:** `schedule3-profit-and-loss`

**Parameters:**

- **Financial year (e.g. 2025-26)** (`year`) - text, optional

**Columns:** Ref · Particulars · This year *(sensitive)* · Last year *(sensitive)* · GL accounts

**Drill-down:** no.

### R5073 Project P&L (Job Costing)

**Report id:** `project-pl`

**Parameters:**

- **From** (`start`) - date, **required**
- **To** (`end`) - date, **required**

**Columns:** Project · Type · Amount *(sensitive)*

**Drill-down:** yes - a row's **View Details** opens the transactions behind it.

### R5172 Project budget vs actual

**Report id:** `project-budget-vs-actual`

**Parameters:**

- **Project** (`project`) - text, **required**

**Columns:** Cost type · Budget *(sensitive)* · Actual *(sensitive)* · Left *(sensitive)*

**Drill-down:** no.

### R5075 Receivables Ageing

**Report id:** `receivables-ageing`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Age Bucket · Invoice Count · Outstanding Amount *(sensitive)*

**Drill-down:** yes - a row's **View Details** opens the transactions behind it.

### R5086 Receivables vs Ledger (by invoice)

**Report id:** `receivables-vs-ledger`

**Parameters:**

- **Include rows that agree** (`all`) - select, optional, one of: No,Yes

**Columns:** Source · Document · Customer · Status · Owed per invoice *(sensitive)* · Owed per ledger (1300) *(sensitive)* · Difference *(sensitive)* · Ledger postings · Owner · What it suggests

**Drill-down:** no.

### R5081 Refunds by method

**Report id:** `refund-methods`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Refund method · Refunds · Amount

**Drill-down:** no.

### R5064 Statutory Audit Export (Full GL)

**Report id:** `statutory-gl-export`

**Parameters:**

- **Period Start** (`start`) - date, **required**
- **Period End** (`end`) - date, **required**

**Columns:** Posting ID · Account Code · Account Name · Type · Document Type · Document ID · Debit *(sensitive)* · Credit *(sensitive)* · Date · Posted by · Source command

**Drill-down:** no.

### R5080 Store credit by customer

**Report id:** `store-credit-liability`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Customer · Credited · Used · Balance · Store Credit Liability (GL)

**Drill-down:** no.

### R5177 Store-day books

**Report id:** `store-day-books`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Store · Day · Bills · Posted · Held offline · Tills open · Exceptions · Status · Gaps

**Drill-down:** no.

### R5063 Tax Ledger

**Report id:** `tax-ledger`

**Parameters:**

- **From (optional)** (`start`) - date, optional
- **To (optional)** (`end`) - date, optional

**Columns:** Account Code · Account Name · Document Type · Document ID · Debit *(sensitive)* · Credit *(sensitive)* · Date

**Drill-down:** no.

### R5087 Threshold splitting

**Report id:** `threshold-splitting`

**Parameters:**

- **From (default 30 days ago)** (`from`) - date, optional
- **To (default today)** (`to`) - date, optional
- **Within % under the limit (default 10)** (`band_pct`) - text, optional
- **At least this many a day (default 2)** (`min_count`) - text, optional

**Columns:** Day · User · Record type · Store · Limit · Records · Together · Together over limit · Record numbers

**Drill-down:** no.

### R5052 Trial Balance in Presentation Currency

**Report id:** `trial-balance-presentation-currency`

**Parameters:**

- **As Of (YYYY-MM-DD, default today)** (`as_of`) - text, optional
- **Present In (ISO code, e.g. USD)** (`presentation_currency`) - text, optional
- **Rate Type (Closing/Spot/Average)** (`rate_type`) - text, optional

**Columns:** Account · Account Name · Type · Balance (functional) · Balance (presentation) · Currency · Rate · Rate Type

**Drill-down:** no.

## GST & Compliance

### R5004 E-Invoice / IRN Status Register

**Report id:** `cat-e-invoice-irn-status-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Document Type · Document No · GSTIN · IRN · Ack No · Ack Date · IRN Status · IRN Error · Status

**Drill-down:** no.

### R5005 E-Invoice Error / Retry Report

**Report id:** `cat-e-invoice-error-retry-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Document No · IRN Status · IRN Error · Retry Count · Last Retry At · User Name · Status

**Drill-down:** no.

### R5009 GST Bill Number / Document Series Audit

**Report id:** `cat-gst-bill-number-document-series-audit`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Document Type · Document No · GST Bill No · Original Bill No · GSTIN · Status · Created By

**Drill-down:** no.

### R5007 GST Document Tax Detail

**Report id:** `cat-gst-document-tax-detail`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Document Type · Document No · GSTIN · Customer GSTIN · HSN Code · Place of Supply · Tax Type · GST % · Taxable Amount · CGST Amount · SGST Amount · IGST Amount · Net Amount

**Drill-down:** no.

### R5002 GSTR-1 B2B / B2C Summary

**Report id:** `cat-gstr-1-b2b-b2c-summary`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** From Date · To Date · GSTIN · Supply Type · Place of Supply · GST % · Taxable Amount · CGST Amount · SGST Amount · IGST Amount · Net Amount

**Drill-down:** no.

### R5001 GSTR-1 HSN Summary

**Report id:** `cat-gstr-1-hsn-summary`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** From Date · To Date · GSTIN · HSN Code · GST % · Qty · Taxable Amount · CGST Amount · SGST Amount · IGST Amount · Net Amount

**Drill-down:** no.

### R5008 HSN Tax Summary

**Report id:** `cat-hsn-tax-summary`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** From Date · To Date · HSN Code · GST % · Qty · Taxable Amount · GST Amount · Net Amount

**Drill-down:** no.

### R5003 IRN Portal Manual Upload Report

**Report id:** `cat-irn-portal-manual-upload-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Document Type · Document No · GSTIN · Customer GSTIN · Place of Supply · Taxable Amount · CGST Amount · SGST Amount · IGST Amount · Net Amount · IRN Status · IRN Error

**Drill-down:** no.

## HR

### R8018 Attendance Summary

**Report id:** `attendance-summary`

**Parameters:**

- **From (optional)** (`start`) - date, optional
- **To (optional)** (`end`) - date, optional

**Columns:** Employee ID · Employee · Department · Present · Absent · Late · Leave · Holiday · Weekly Off · Total Marked Days · Attendance %

**Drill-down:** no.

### R8019 Certificate Expiry

**Report id:** `certificate-expiry`

**Parameters:**

- **Days ahead (optional)** (`days`) - text, optional

**Columns:** Employee ID · Employee · Department · Training · Certificate · Valid until · Days left · Status

**Drill-down:** no.

### R8017 Payroll Reconciliation (gross to bank to GL)

**Report id:** `payroll-reconciliation`

**Parameters:**

- **Pay periods ending from** (`start`) - date, **required**
- **Pay periods ending to** (`end`) - date, **required**

**Columns:** Step · What is compared · Payslips · Source total *(sensitive)* · Compared with *(sensitive)* · Difference *(sensitive)* · Status · Note

**Drill-down:** yes - a row's **View Details** opens the transactions behind it.

