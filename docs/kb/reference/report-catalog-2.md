---
title: Report catalog (part 2)
section: Reference
order: 21
summary: Reports in Finance to HRMS, continued from the report catalog.
audience: store manager, finance, category manager, admin
last_verified: 2026-09-10
owner: documentation-maintainer
status: active
topic_type: reference
module: platform
task: Report catalog (part 2)
prerequisites: Authorized access to the relevant ERP task
applies_to: source registries; not release acceptance
screens: [reports]
---

<!-- GENERATED ARTICLE - DO NOT EDIT BY HAND.
     Regenerate: pwsh docs/update-docs.ps1 -Group Content -->

# Report catalog (part 2)

This page continues the [report catalog](report-catalog.md), which lists
every category and explains how to run a report. It holds **76** reports, from
Finance to HRMS.

## Contents

- [Finance](#finance) - 50 reports
- [GST & Compliance](#gst-compliance) - 8 reports
- [HR](#hr) - 3 reports
- [HRMS](#hrms) - 15 reports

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

### R5181 Gift Card Breakage

**Report id:** `gift-card-breakage`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** When · Card · Card ID · Event · To income · User · Reason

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

- **Status** (`status`) - select, optional, one of: ,Inactive,Active,Partially redeemed,Fully redeemed,Blocked,Expired,Cancelled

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

### R5180 UPI bills not confirmed

**Report id:** `upi-bills-not-confirmed`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Date · Bill · Store · Cashier · UPI ref · UPI amount · Check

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

## HRMS

### R8002 Attendance Register

**Report id:** `cat-attendance-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Present,Absent,Half Day,Late,On Leave

**Columns:** Attendance Date · Employee ID · Employee Name · Department · Store Name · Shift · Check In · Check Out · Attendance Status

**Drill-down:** no.

### R8011 Attrition Report

**Report id:** `cat-attrition-report`

**Parameters:**

- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Active,Inactive,Exited,On Notice

**Columns:** Document Date · Employee ID · Employee Name · Department · Store Name · Reason · Status

**Drill-down:** no.

### R8009 Employee Loan / Advance Register

**Report id:** `cat-employee-loan-advance-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Employee ID · Employee Name · Advance No · Advance Amount · Advance Adjusted Amount · Advance Balance Amount · Status

**Drill-down:** no.

### R8001 Employee Master Register

**Report id:** `cat-employee-master-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Active,Inactive,Exited,On Notice

**Columns:** Employee ID · Employee Name · Department · Store Code · Store Name · Manager Name · Status · Created At

**Drill-down:** no.

### R8016 Employee Role / Access Mapping

**Report id:** `cat-employee-role-access-mapping`

**Parameters:**

- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Active,Inactive,Exited,On Notice

**Columns:** Employee ID · Employee Name · Department · Store Code · Store Name · User ID · User Name · Status · Approved By

**Drill-down:** no.

### R8010 Headcount Summary

**Report id:** `cat-headcount-summary`

**Parameters:**

- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Active,Inactive,Exited,On Notice

**Columns:** As Of Date · Department · Store Code · Store Name · Headcount · Status

**Drill-down:** no.

### R8003 Late / Overtime Report

**Report id:** `cat-late-overtime-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Present,Absent,Half Day,Late,On Leave

**Columns:** Attendance Date · Employee ID · Employee Name · Shift · Check In · Check Out · Task Duration Min · Attendance Status · Reason

**Drill-down:** no.

### R8004 Leave Register

**Report id:** `cat-leave-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Approved,Rejected,Cancelled

**Columns:** Document Date · Employee ID · Employee Name · Leave Type · Leave Days · From Date · To Date · Approval Status · Manager Name · Reason

**Drill-down:** no.

### R8013 Onboarding Checklist

**Report id:** `cat-onboarding-checklist`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Employee ID · Employee Name · Department · Document Type · Status · User Name · Approved By · Remarks

**Drill-down:** no.

### R8006 Payroll Register

**Report id:** `cat-payroll-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Payroll Period · Employee ID · Employee Name · Department · Gross Salary · Deductions · Net Pay · Payment Status

**Drill-down:** no.

### R8014 Performance Review Summary

**Report id:** `cat-performance-review-summary`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** From Date · To Date · Employee ID · Employee Name · Department · Manager Name · Achievement % · Status · Remarks

**Drill-down:** no.

### R8007 Salary Component Detail

**Report id:** `cat-salary-component-detail`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Payroll Period · Employee ID · Employee Name · Document Type · Gross Salary · Deductions · Net Pay

**Drill-down:** no.

### R8005 Shift / Roster Report

**Report id:** `cat-shift-roster-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Employee ID · Employee Name · Store Name · Department · Shift · Status

**Drill-down:** no.

### R8008 Statutory Deduction Summary

**Report id:** `cat-statutory-deduction-summary`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Payroll Period · Department · Document Type · Deductions · Status

**Drill-down:** no.

### R8015 Training / Certification Register

**Report id:** `cat-training-certification-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Employee ID · Employee Name · Department · Document Type · Status · Remarks

**Drill-down:** no.

