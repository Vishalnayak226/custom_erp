---
title: Report catalog (part 2)
section: Reference
order: 21
summary: Reports in HRMS to PIM, continued from the report catalog.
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
every category and explains how to run a report. It holds **149** reports, from
HRMS to PIM.

## Contents

- [HRMS](#hrms) - 15 reports
- [Inventory](#inventory) - 56 reports
- [MIS & Management](#mis-management) - 10 reports
- [Manufacturing](#manufacturing) - 21 reports
- [Master Data & Audit](#master-data-audit) - 11 reports
- [OMS](#oms) - 27 reports
- [PIM](#pim) - 9 reports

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

## Inventory

### R3069 Backflush Consumption

**Report id:** `backflush-consumption`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`store`) - text, optional

**Columns:** Date · Bill · Store · Sold item · Group · Consumed · Qty · Default · Changed · Reason · Rule (version)

**Drill-down:** no.

### R3020 Barcode Reprint / Label History

**Report id:** `cat-barcode-reprint-label-history`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Barcode · SKU · Design No · Combination ID · Store Code · Store Name · Reason · User ID · User Name · Created At

**Drill-down:** no.

### R3009 Barcode-wise Cost & MRP Report

**Report id:** `cat-barcode-wise-cost-and-mrp-report`

**Parameters:**

- **Store** (`location`) - text, optional

**Columns:** As Of Date · Store Code · Store Name · Location Name · Item Code · Item Name · SKU · Barcode · Design No · Combination ID · Category Name · Vendor Name · PO No · GRN No · Purchase Price *(sensitive)* · Landed Cost *(sensitive)* · MRP · Cost Value *(sensitive)* · MRP Value · Margin Amount *(sensitive)* · Margin % *(sensitive)* · Stock Status

**Drill-down:** no.

### R3080 Batch Lookup & Ageing

**Report id:** `batch-ageing`

**Parameters:**

- **Scan batch, barcode or SKU** (`scan`) - text, optional
- **Older than (days)** (`min_age_days`) - text, optional
- **Show** (`show`) - select, optional, one of: All batches,Only with stock left

**Columns:** Batch · Item · Received On · Age (days) · Age Band · GRN · Supplier · Received Qty · Est. Left (FIFO) · Expires · Batch Status

**Drill-down:** no.

### R3071 Consumption by cost centre

**Report id:** `consumption-by-cost-centre`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Cost centre · Department · Issued · Returned · Net consumption

**Drill-down:** no.

### R3076 Current Stock

**Report id:** `current-stock`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** SKU · Location · On Hand · Available to sell · Reserved · Held · Base available · Committed · Safety Stock · Blocked · QC Hold · Damaged · Channel Buffer

**Drill-down:** no.

### R3003 Current Stock Barcode Detail

**Report id:** `cat-current-stock-barcode-detail`

**Parameters:**

- **Store** (`location`) - text, optional

**Columns:** As Of Date · Store Code · Store Name · Location Code · Location Name · Item Code · Item Name · SKU · Barcode · Design No · Combination ID · Category Name · EAN Code · MRP · Purchase Price *(sensitive)* · Stock Status · Rack · Shelf · Box

**Drill-down:** no.

### R3002 Current Stock Itemwise Detail

**Report id:** `cat-current-stock-itemwise-detail`

**Parameters:**

- **Store** (`location`) - text, optional

**Columns:** As Of Date · Store Code · Store Name · Location Code · Location Name · Item Code · Item Name · SKU · Barcode · Design No · Combination ID · Category Name · Available Qty · Blocked Qty · In-Transit Qty · MRP · MRP Value · Stock Status

**Drill-down:** no.

### R3001 Current Stock Summary

**Report id:** `cat-current-stock-summary`

**Parameters:**

- **Store** (`location`) - text, optional

**Columns:** As Of Date · Store Code · Store Name · Location Code · Location Name · Category Name · SKU · Available Qty · Blocked Qty · In-Transit Qty · MRP Value

**Drill-down:** no.

### R3013 Current Stock with Image

**Report id:** `cat-current-stock-with-image`

**Parameters:**

- **Store** (`location`) - text, optional

**Columns:** As Of Date · Store Code · Store Name · Location Name · Design No · Combination ID · SKU · Item Name · Category Name · Available Qty · MRP · Image URL

**Drill-down:** no.

### R3062 Delivery challan register

**Report id:** `delivery-challan-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Date · Challan · Purpose · Store · Party · Item · Lot · Issued · Back good · Back damaged · Back rejected · Written off · Still out · Expected back · Status · E-way bill

**Drill-down:** no.

### R3073 Demand Forecast (Trend)

**Report id:** `demand-forecast`

**Parameters:**

- **SKU** (`sku`) - text, **required**
- **Location** (`location_code`) - text, **required**
- **Forecast Days** (`forecast_days`) - text, **required**

**Columns:** SKU · Location · Forecasted Qty

**Drill-down:** no.

### R3096 Demand forecast

**Report id:** `planning-forecast`

**Parameters:**

- **Location (optional)** (`location`) - text, optional
- **Item (optional)** (`sku`) - text, optional

**Columns:** Item · Location · Per day · Next 28 days · Model per day · Override · Spread per day · Method · Level · Confidence · Computed

**Drill-down:** no.

### R3064 E-way bill register

**Report id:** `ewaybill-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Date · Document · Type · From · To · Value · E-way bill · EWB no · Valid until · Vehicle · Why

**Drill-down:** no.

### R3097 Forecast accuracy (back-test)

**Report id:** `forecast-accuracy`

**Parameters:**

- **Group (optional)** (`group`) - text, optional

**Columns:** Category x cluster · Method · Chosen · WAPE % · Bias % · MAE · MASE · Series · Cut-offs · Run

**Drill-down:** no.

### R3098 Forecast overrides vs the model

**Report id:** `forecast-overrides`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Override · Days scored · Sold · Model said · Override said · Model error · Override error · Closer

**Drill-down:** no.

### R3065 Goods In Receiving

**Report id:** `grn-in-receiving`

**Parameters:**

- **Store code (blank = all)** (`store`) - text, optional

**Columns:** Store · SKU · In receiving · Receipts · Received since

**Drill-down:** no.

### R3063 Goods out on challan, by party

**Report id:** `challan-outstanding-returnables`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Party · Challans · Still out · Value · Not due · Overdue up to 30 days · 31-60 days · Over 60 days

**Drill-down:** no.

### R3083 Held pieces

**Report id:** `held-pieces`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Item · Piece · Customer · Held until · Advance · Store · Held by · Note

**Drill-down:** no.

### R3012 Inventory Matrix Summary

**Report id:** `cat-inventory-matrix-summary`

**Parameters:**

- **Store** (`location`) - text, optional

**Columns:** As Of Date · Store Code · Store Name · Category Name · Design No · Unique Design Count · Available Qty · MRP Value

**Drill-down:** no.

### R3060 Inventory Valuation

**Report id:** `inventory-valuation`

**Parameters:**

- **Store (optional)** (`location`) - text, optional

**Columns:** SKU · Qty On Hand · Unit Cost (Avg) *(sensitive)* · Total Value *(sensitive)* · Costed · Rate From

**Drill-down:** no.

### R3011 Inventory by Location Summary

**Report id:** `cat-inventory-by-location-summary`

**Parameters:**

- **Store** (`location`) - text, optional

**Columns:** As Of Date · Store Code · Store Name · Location Code · Location Name · Closing Stock Qty · Unique Design Count · MRP Value

**Drill-down:** no.

### R3068 Item Classification Register

**Report id:** `item-classification-register`

**Parameters:**

- **Item Type** (`item_type`) - text, optional
- **Sellability** (`sellability`) - select, optional, one of: ,Normal sale,Promo only,Not sellable,Stored-value issue only

**Columns:** SKU · Item · Item Type · Class · Stock · Valuation · Accounting · Sellability · Bill · Capture · Consumption · Item overrides · Status

**Drill-down:** no.

### R3108 Lost sales at the till

**Report id:** `lost-sales`

**Parameters:**

- **Location (optional)** (`location`) - text, optional
- **Days (optional, 30)** (`days`) - text, optional

**Columns:** Location · Item · Asked · Times · Took the substitute · Substitutes · Last asked

**Drill-down:** no.

### R3019 MRP Change Register

**Report id:** `cat-mrp-change-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Document Date · Document No · Store Code · Store Name · Design No · Combination ID · Barcode · MRP · New Value · Reason · Status · Created By · Approved By

**Drill-down:** no.

### R3072 Material issue and return register

**Report id:** `material-issue-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Date · Document · Type · Store · Department · Cost centre · Item · Qty · Value · Status

**Drill-down:** no.

### R3018 Negative Stock Exception

**Report id:** `cat-negative-stock-exception`

**Parameters:**

- **Store** (`location`) - text, optional

**Columns:** As Of Date · Store Code · Store Name · Location Name · SKU · Barcode · Item Name · Closing Stock Qty · Reason · Source Document No

**Drill-down:** no.

### R3070 Non-Valuated Stock

**Report id:** `non-valuated-stock`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** SKU · Item · Item Type · Store · On hand · Available

**Drill-down:** no.

### R3075 Pegged Demand & Supply

**Report id:** `pegged-demand-supply`

**Parameters:**

- **SKU** (`sku`) - text, **required**
- **Location (for on-hand supply)** (`location_code`) - text, optional

**Columns:** Kind · Type · Reference · Qty · Status

**Drill-down:** no.

### R3016 Physical Stock Count Register

**Report id:** `cat-physical-stock-count-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Open,Counting,Review,Closed,Posted

**Columns:** Document Date · Count Reference · Store Code · Store Name · Location Name · System Qty · Physical Qty · Difference Qty · Status · Created By · Approved By

**Drill-down:** no.

### R3017 Physical Stock Variance Report

**Report id:** `cat-physical-stock-variance-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Count Reference · Store Code · Store Name · Location Name · Item Code · Item Name · SKU · Barcode · Design No · Combination ID · Category Name · System Qty · Physical Qty · Difference Qty · Reason · Purchase Price *(sensitive)* · MRP · Approval Status

**Drill-down:** no.

### R3103 Piece age

**Report id:** `piece-age`

**Parameters:**

- **Location (optional)** (`location`) - text, optional
- **Grade (optional)** (`grade`) - select, optional, one of: ,Healthy or protected,Slow or excess,Dead or end of life

**Columns:** Location · Serial · Item · Name · Received · Age (days) · Grade · Cost

**Drill-down:** no.

### R3104 Planning KPIs

**Report id:** `planning-kpis`

**Parameters:**

- **Location (optional)** (`location`) - text, optional
- **Days back (optional, 30)** (`days`) - text, optional

**Columns:** Location · Area · KPI · Value · Unit · Basis

**Drill-down:** no.

### R3099 Planning runs

**Report id:** `planning-runs`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Run · Date · Status · Entity · Transfers · Purchases · Urgent · Held · Exceptions · By · Error

**Drill-down:** no.

### R3107 Policy simulator

**Report id:** `policy-simulator`

**Parameters:**

- **Item** (`sku`) - text, **required**
- **Location** (`location`) - text, **required**
- **Days replayed (optional, 180)** (`days`) - text, optional
- **Candidate type (optional)** (`type`) - text, optional
- **Candidate min (optional)** (`min`) - text, optional
- **Candidate max (optional)** (`max`) - text, optional
- **Candidate review days (optional)** (`review_days`) - text, optional
- **Candidate lead days (optional)** (`lead_days`) - text, optional
- **Candidate safety stock (optional)** (`safety_qty`) - text, optional
- **Candidate service % (optional)** (`service`) - text, optional

**Columns:** Location · Scenario · Policy · Reorder at · Order up to · Review days · Lead days · Demand · Sold · Fill rate % · Stock-out days · Days in stock % · Average stock · Average stock value · Orders · Units ordered

**Drill-down:** no.

### R3105 Redistribution outcome

**Report id:** `redistribution-outcome`

**Parameters:**

- **To location (optional)** (`location`) - text, optional
- **Days after the move (optional)** (`days`) - text, optional
- **Moves in the last days (optional, 180)** (`since`) - text, optional

**Columns:** To · From · Item · Approved · Moved · Sold after · Sell-through % · Donor kept · Donor sold · Donor sell-through % · Lift (points)

**Drill-down:** no.

### R3074 Reorder Suggestions (Configured)

**Report id:** `reorder-suggestions`

**Parameters:**

- **Location** (`location_code`) - text, **required**
- **Default Lead Time (days)** (`default_lead_time_days`) - text, **required**
- **Default Safety Stock** (`default_safety_stock`) - text, **required**

**Columns:** SKU · Location · Available · Daily Velocity · Reorder Point · Suggested Qty · Safety Stock · Lead Time (days) · On Order · In Transit · Waiting · Position

**Drill-down:** no.

### R3100 Safety stock check

**Report id:** `safety-stock-check`

**Parameters:**

- **Location (optional)** (`location`) - text, optional
- **Item (optional)** (`sku`) - text, optional
- **Only big gaps** (`gap_only`) - select, optional, one of: No,Yes

**Columns:** Item · Location · Policy · Mode · Typed · Computed · Used · Gap · Typed covers % · Target · Per day · Spread per day · Lead days · Lead spread · Lead from · Review days · Run

**Drill-down:** no.

### R3106 Season buy

**Report id:** `season-buy`

**Parameters:**

- **Location (optional)** (`location`) - text, optional
- **Category (optional)** (`category`) - text, optional
- **Season days (optional, 90)** (`days`) - text, optional

**Columns:** Location · Item · Category · Price · Cost · Cost of one short · Cost of one over · Critical ratio % · Season demand · Spread · Order up to · Available · Buy · Value

**Drill-down:** no.

### R3081 Stock Ageing (by GRN batch)

**Report id:** `stock-ageing`

**Parameters:**

- **Scan barcode or SKU (optional)** (`scan`) - text, optional
- **Store (optional)** (`location`) - text, optional

**Columns:** Item · On Hand · 0-30 days · 31-60 days · 61-90 days · 91-180 days · Over 180 days · Before batch numbers · Oldest Batch Held · Oldest Received On

**Drill-down:** no.

### R3007 Stock Aging

**Report id:** `cat-stock-aging`

**Parameters:**

- **Store** (`location`) - text, optional

**Columns:** As Of Date · Store Code · Store Name · Location Name · Item Code · Item Name · SKU · Barcode · Design No · Combination ID · Category Name · Available Qty · MRP · Stock Age Days · Age Bucket · Last GRN Date · Last Sale Date · MRP Value

**Drill-down:** no.

### R3079 Stock Book vs Ledger (drift finder)

**Report id:** `stock-book-vs-ledger`

**Parameters:**

- **Item Code (optional)** (`sku`) - text, optional
- **Location (optional)** (`location`) - text, optional
- **Include rows that agree** (`all`) - select, optional, one of: No,Yes

**Columns:** Item · Location · On hand (book) · Ledger total · Difference · Ledger lines · In own locations · Set aside (book) · What it suggests

**Drill-down:** no.

### R3004 Stock Details - Period Wise

**Report id:** `cat-stock-details-period-wise`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** From Date · To Date · Store Code · Store Name · Location Code · Location Name · EAN Code · Barcode · Item Name · Design No · Style · Color · Polish · Size · Brand · Configured Attribute 1 · Configured Attribute 2 · Category Name · Transaction HSN Code · GST % · Item Type · Rack · Shelf · Box · Opening Stock Qty · Inward Qty · Outward Qty · Closing Stock Qty · Stock Value at Purchase Price *(sensitive)* · Stock Value at Landed Cost *(sensitive)* · Stock Value at Selling Price · Stock Value at MRP · Stock Value Excl. Tax

**Drill-down:** no.

### R3078 Stock Ledger

**Report id:** `stock-ledger`

**Parameters:**

- **SKU (optional)** (`sku`) - text, optional
- **Location (optional)** (`location_code`) - text, optional
- **Voucher Type (optional)** (`voucher_type`) - text, optional
- **From (optional)** (`start`) - date, optional
- **To (optional)** (`end`) - date, optional

**Columns:** Date · SKU · Location · Qty Delta · UOM · Running Balance · Voucher Type · Voucher ID · Unit Cost · Unit Price · Tax % · From Location/Bin · To Location/Bin · From Condition · To Condition · User

**Drill-down:** no.

### R3005 Stock Ledger

**Report id:** `cat-stock-ledger`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Movement Date · Store Code · Store Name · Location Code · Location Name · Item Code · Item Name · SKU · Barcode · Design No · Combination ID · Category Name · Movement Type · Qty · Source Document Type · Source Document No · Stock Status · Created By

**Drill-down:** no.

### R3006 Stock Ledger - Category Summary

**Report id:** `cat-stock-ledger-category-summary`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** From Date · To Date · Category Code · Category Name · Store Code · Store Name · Location Code · Location Name · Opening Stock Qty · Inward Qty · Outward Qty · Closing Stock Qty

**Drill-down:** no.

### R3010 Stock Movement History

**Report id:** `cat-stock-movement-history`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Movement Date · Barcode · SKU · Design No · Combination ID · From Location · To Location · Movement Type · Qty · Source Document Type · Source Document No · Created By

**Drill-down:** no.

### R3008 Stock Valuation Summary

**Report id:** `cat-stock-valuation-summary`

**Parameters:**

- **Store** (`location`) - text, optional

**Columns:** As Of Date · Store Code · Store Name · Location Name · Category Name · Closing Stock Qty · Stock Value at Purchase Price *(sensitive)* · Stock Value at Landed Cost *(sensitive)* · Stock Value at MRP · Stock Value Excl. Tax

**Drill-down:** no.

### R3066 Stock adjustment register

**Report id:** `inventory-adjustment-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Date · Adjustment · Store · Item · Qty · Before · After · Reason · Value · Status · Flag

**Drill-down:** no.

### R3077 Stock by Location

**Report id:** `stock-by-location`

**Parameters:**

- **Store code (blank = all)** (`store`) - text, optional

**Columns:** Store · SKU · Main · Inward · In-Transit · QC Hold · Damage · On Hold · Purchase Return · Own locations · Sellable

**Drill-down:** no.

### R3102 Stock health and exit list

**Report id:** `stock-health`

**Parameters:**

- **Location (optional)** (`location`) - text, optional
- **Grade (optional)** (`grade`) - select, optional, one of: ,Healthy or protected,Slow or excess,Dead or end of life,Blocked

**Columns:** Location · Item · Name · Category · Grade · Why · Available · Days of cover (-1 = no demand) · Days since sale · Above target · Value · Vendor · Policy

**Drill-down:** no.

### R3067 Stock losses by reason and store

**Report id:** `inventory-loss-by-reason`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Store · Reason · Lines · Units lost · Value

**Drill-down:** no.

### R3101 Transfer lanes

**Report id:** `transfer-lanes`

**Parameters:**

- **Location (optional)** (`location`) - text, optional
- **Days back (optional, 180)** (`days`) - text, optional

**Columns:** From · To · Transfers · Mean days · Spread (days) · Fastest · Slowest · Km (-1 = not known) · Band · Cost per piece

**Drill-down:** no.

### R3082 Transfer shortages by reason

**Report id:** `transfer-shortage-by-reason`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Reason · Transfers · Damaged · Lost · Returned to source · Excess

**Drill-down:** no.

### R3061 Transfers in transit too long

**Report id:** `transfers-in-transit-long`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Transfer · From · To · Dispatched · Days in transit

**Drill-down:** no.

### R3021 Unique Design Inventory Summary

**Report id:** `cat-unique-design-inventory-summary`

**Parameters:**

- **Store** (`location`) - text, optional

**Columns:** As Of Date · Store Code · Store Name · Category Name · Unique Design Count · Available Qty · MRP Value

**Drill-down:** no.

## MIS & Management

### R9019 Ageing Inventory Value

**Report id:** `cat-ageing-inventory-value`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** As Of Date · Store Name · Category Name · Age Bucket · Closing Stock Qty · Stock Value at Purchase Price *(sensitive)* · Stock Value at MRP

**Drill-down:** no.

### R9015 Category Performance Summary

**Report id:** `cat-category-performance-summary`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** From Date · To Date · Category Name · Sold Qty · Net Sales Amount · Margin Amount *(sensitive)* · Margin % *(sensitive)* · Closing Stock Qty · MRP Value · Sell Through %

**Drill-down:** no.

### R9012 Daily Business Summary

**Report id:** `cat-daily-business-summary`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Store Code · Store Name · Bill Count · Sold Qty · Return Qty · Net Sales Amount · ABV · UPT · Discount Amount · Closing Stock Qty · MRP Value

**Drill-down:** no.

### R9017 Fast / Slow Moving Stock

**Report id:** `cat-fast-slow-moving-stock`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** As Of Date · SKU · Design No · Item Name · Category Name · Available Qty · Sold Qty · Stock Age Days · Last Sale Date · MRP Value · Status

**Drill-down:** no.

### R9016 Gross Margin Summary

**Report id:** `cat-gross-margin-summary`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** From Date · To Date · Store Name · Category Name · Net Sales Amount · Cost Value *(sensitive)* · Margin Amount *(sensitive)* · Margin % *(sensitive)*

**Drill-down:** no.

### R9020 Inventory Turnover Summary

**Report id:** `cat-inventory-turnover-summary`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** From Date · To Date · Store Name · Category Name · Sold Qty · Closing Stock Qty · Inventory Turnover · Sell Through %

**Drill-down:** no.

### R9021 Management Stock & Sales Summary

**Report id:** `cat-management-stock-and-sales-summary`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** From Date · To Date · Store Name · Category Name · Net Sales Amount · Sold Qty · Closing Stock Qty · MRP Value · Margin % *(sensitive)* · Stock Cover Days

**Drill-down:** no.

### R9013 Sales vs Target

**Report id:** `cat-sales-vs-target`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** From Date · To Date · Store Code · Store Name · Target Amount · Net Sales Amount · Achievement % · Rank

**Drill-down:** no.

### R9018 Stock Cover Report

**Report id:** `cat-stock-cover-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** As Of Date · Store Name · Category Name · SKU · Available Qty · Sold Qty · Stock Cover Days · Status

**Drill-down:** no.

### R9014 Store Performance / Ranking

**Report id:** `cat-store-performance-ranking`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** From Date · To Date · Store Code · Store Name · Bill Count · Sold Qty · Net Sales Amount · ABV · UPT · Margin % *(sensitive)* · Rank

**Drill-down:** no.

## Manufacturing

### R7018 BOM Costing Report

**Report id:** `cat-bom-costing-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** BOM Code · Parent Item · Component Item · Component Qty · Purchase Price *(sensitive)* · Standard Cost *(sensitive)* · Cost Value *(sensitive)* · Status

**Drill-down:** no.

### R7017 BOM Register

**Report id:** `cat-bom-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** BOM Code · Parent Item · Component Item · Component Qty · UOM · Status · Created By

**Drill-down:** no.

### R7031 Batch / Lot Traceability

**Report id:** `cat-batch-lot-traceability`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Production Order No · Parent Item · Component Item · Barcode · Source Document No · Movement Type · Qty · Status

**Drill-down:** no.

### R7034 Job work cost, yield and wastage

**Report id:** `job-work-yield`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Order · Job worker · Sent · Came back as · Consumed · Output accepted · Output rejected · Yield % (of expected) · Scrap / loss % · Material value · Processing charge · Cost per output

**Drill-down:** no.

### R7033 Job work outstanding (qty and weight)

**Report id:** `job-work-outstanding`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Order · Job worker · Line · Item · Sent · Accepted · Rejected · Scrap / loss · Loss awaiting approval · Still out · Net weight out · Fine weight out · Sent · Due back · Days overdue · Statutory return by

**Drill-down:** no.

### R7029 MRP Suggestions

**Report id:** `cat-mrp-suggestions`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Proposed,Approved,Rejected,Converted

**Columns:** As Of Date · Component Item · Available Qty · Reserved Qty · MRP Suggestion Qty · Promise Date · Status

**Drill-down:** no.

### R7021 Material Issue / Consumption Report

**Report id:** `cat-material-issue-consumption-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Production Order No · Component Item · Component Qty · Qty · From Location · Work Center · Actual Cost *(sensitive)* · Status

**Drill-down:** no.

### R7022 Material Usage Variance

**Report id:** `cat-material-usage-variance`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Production Order No · Component Item · Component Qty · Qty · Variance Qty · Standard Cost *(sensitive)* · Actual Cost *(sensitive)* · Cost Variance *(sensitive)*

**Drill-down:** no.

### R7040 Production Capacity Schedule

**Report id:** `production-capacity-schedule`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Production Order · Operation Seq · Work Center · Needed Minutes · Finite Date · Infinite Date · Overflow (past due date)

**Drill-down:** no.

### R7035 Production Cost Variance

**Report id:** `production_cost_variance`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Production Order · BOM · Quantity · Standard Cost (Total) · Actual Cost · Variance · Variance % · Flag

**Drill-down:** no.

### R7019 Production Order Register

**Report id:** `cat-production-order-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Released,In Progress,Completed,Closed,Cancelled

**Columns:** Production Order No · Document Date · Parent Item · BOM Code · Planned Qty · Completed Qty · WIP Qty · Work Center · Routing · Status

**Drill-down:** no.

### R7041 Production Order Status

**Report id:** `production-order-status`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Order ID · BOM · Finished Item · Qty · Status · Date

**Drill-down:** no.

### R7023 Production Receipt / Completion

**Report id:** `cat-production-receipt-completion`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Released,In Progress,Completed,Closed,Cancelled

**Columns:** Document Date · Production Order No · Parent Item · Completed Qty · Scrap Qty · Yield % · To Location · QC Result · Status

**Drill-down:** no.

### R7027 Production Schedule

**Report id:** `cat-production-schedule`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Released,In Progress,Completed,Closed,Cancelled

**Columns:** Document Date · Production Order No · Parent Item · Work Center · Planned Qty · Promise Date · Status

**Drill-down:** no.

### R7025 Quality Inspection Report

**Report id:** `cat-quality-inspection-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Released,Rejected,Open,Closed

**Columns:** Document Date · Production Order No · Parent Item · Work Center · QC Result · Rejected Qty · Reason · User Name · Status

**Drill-down:** no.

### R7026 Rework / Rejection Report

**Report id:** `cat-rework-rejection-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Released,Rejected,Open,Closed

**Columns:** Document Date · Production Order No · Parent Item · Rejected Qty · Qty · Reason · QC Result · Status

**Drill-down:** no.

### R7032 Standard vs Actual Cost

**Report id:** `cat-standard-vs-actual-cost`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Released,In Progress,Completed,Closed,Cancelled

**Columns:** Production Order No · Parent Item · Completed Qty · Standard Cost *(sensitive)* · Actual Cost *(sensitive)* · Cost Variance *(sensitive)* · Margin % *(sensitive)*

**Drill-down:** no.

### R7030 Subcontracting / Job Work Report

**Report id:** `cat-subcontracting-job-work-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Job Work No · Vendor Code · Vendor Name · Component Item · Qty · Expected Return Date · Work Result · Status

**Drill-down:** no.

### R7028 Work Center Capacity / Load

**Report id:** `cat-work-center-capacity-load`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** From Date · To Date · Work Center · Planned Qty · Completed Qty · WIP Qty · Achievement %

**Drill-down:** no.

### R7020 Work In Process Report

**Report id:** `cat-work-in-process-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Released,In Progress,Completed,Closed,Cancelled

**Columns:** As Of Date · Production Order No · Parent Item · Work Center · Routing · Planned Qty · Completed Qty · WIP Qty · Actual Cost *(sensitive)* · Status

**Drill-down:** no.

### R7024 Yield / Scrap Analysis

**Report id:** `cat-yield-scrap-analysis`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Released,In Progress,Completed,Closed,Cancelled

**Columns:** From Date · To Date · Production Order No · Parent Item · Planned Qty · Completed Qty · Scrap Qty · Yield % · Reason

**Drill-down:** no.

## Master Data & Audit

### R9007 Approval History Report

**Report id:** `cat-approval-history-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Type · Document No · Approval Status · Approved By · Approved At · Reason · Remarks

**Drill-down:** no.

### R9010 Backdated Entry Report

**Report id:** `cat-backdated-entry-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Pending,Approved,Rejected

**Columns:** Document Type · Document No · Document Date · Created At · Store Name · User ID · User Name · Reason · Status

**Drill-down:** no.

### R9001 Item Master Register

**Report id:** `cat-item-master-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Active,Inactive,Draft

**Columns:** Item Code · Item Name · SKU · Barcode · EAN Code · Design No · Combination ID · Category Name · Subcategory · Brand · Style · Color · Polish · Size · HSN Code · GST % · MRP · Item Type · Status

**Drill-down:** no.

### R9004 Master Data Change Audit

**Report id:** `cat-master-data-change-audit`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Audit ID · Document Type · Document No · Field Changed · Old Value · New Value · Edit Reason · Edited By · Edited At

**Drill-down:** no.

### R9009 Report Download Audit

**Report id:** `cat-report-download-audit`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Report Name · From Date · To Date · User ID · User Name · Export Format · Download At · IP Address

**Drill-down:** no.

### R9006 Role Permission Audit

**Report id:** `cat-role-permission-audit`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Document Date · Document No · Status · Created By · Approved By · Remarks

**Drill-down:** no.

### R9002 Store / Location Master Register

**Report id:** `cat-store-location-master-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Active,Inactive

**Columns:** Legal Entity · Store Code · Store Name · Outlet ID · GSTIN · Location Code · Location Name · Status · Created By · Created At

**Drill-down:** no.

### R9011 Transaction Cancellation Audit

**Report id:** `cat-transaction-cancellation-audit`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Type · Document No · Document Date · Store Name · Edit Action · Reason · User ID · User Name · Approved By · Approved At

**Drill-down:** no.

### R9005 User Access Matrix Report

**Report id:** `cat-user-access-matrix-report`

**Parameters:**

- **Store** (`location`) - text, optional

**Columns:** User ID · User Name · Status · Store Code · Store Name · Created At · Approved By

**Drill-down:** no.

### R9008 User Activity Log

**Report id:** `cat-user-activity-log`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Created At · User ID · User Name · Edit Action · Document Type · Document No · IP Address · Remarks

**Drill-down:** no.

### R9003 Vendor Master Register

**Report id:** `cat-vendor-master-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Active,Inactive

**Columns:** Vendor Code · Vendor Name · Vendor GSTIN · Status · Created By · Created At

**Drill-down:** no.

## OMS

### R6023 ATP / Promise Inventory Report

**Report id:** `cat-atp-promise-inventory-report`

**Parameters:**

- **Store** (`location`) - text, optional

**Columns:** As Of Date · SKU · Item Name · Allocated Location · Available Qty · Reserved Qty · ATP Qty · Promise Date

**Drill-down:** no.

### R6064 Allocation Pending

**Report id:** `allocation-pending`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Order · Customer · Channel · Total Amount *(sensitive)* · Created At

**Drill-down:** no.

### R6024 Channel Order Reconciliation

**Report id:** `cat-channel-order-reconciliation`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Order ID · Channel · Order Status · UC Status · Net Amount · Integration Status · Error Code · Error Message

**Drill-down:** no.

### R6068 Courier Performance

**Report id:** `courier-performance`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Carrier · Total Shipments · Delivered · RTO · RTO Rate % · Avg Handover->Delivered (hrs)

**Drill-down:** no.

### R6016 Fulfilment Status Report

**Report id:** `cat-fulfilment-status-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Order ID · Shipment ID · Shipment Sequence · Allocated Location · Fulfilment Status · Tracking Number · Shipping Provider · Promise Date · SLA Due At · SLA Age Hours · Status

**Drill-down:** no.

### R6078 Hop report

**Report id:** `hop-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Store · Pick tasks · Came by hop · Started · Rejected · Not on shelf · Damaged · No staff · Store closed · Other · Not accepted in time · Moved by a person · Reject % · Minutes to start · Orders waiting

**Drill-down:** yes - a row's **View Details** opens the transactions behind it.

### R6060 OMS Exception Queue

**Report id:** `oms-exception-queue`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Event ID · Event · Status · Attempts · Queued At · Last Error

**Drill-down:** no.

### R6025 OMS Integration Error / Retry

**Report id:** `cat-oms-integration-error-retry`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Created At · Order ID · Shipment ID · Channel · Integration Status · Error Code · Error Message · Retry Count · Last Retry At

**Drill-down:** no.

### R6061 OMS Reconciliation Variance

**Report id:** `oms-reconciliation-variance`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Order · Order Status · Shipment/Booking · Booking Status · Variance

**Drill-down:** no.

### R6062 Order Aging

**Report id:** `order-aging`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Age Bucket · Order Count · Total Amount *(sensitive)*

**Drill-down:** yes - a row's **View Details** opens the transactions behind it.

### R6015 Order Allocation / Reservation Report

**Report id:** `cat-order-allocation-reservation-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Order ID · Shipment ID · SKU · Qty · Allocated Location · Available Qty · Reserved Qty · Allocation Status · Promise Date · Status

**Drill-down:** no.

### R6019 Order Cancellation Report

**Report id:** `cat-order-cancellation-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Order Date · Order ID · Channel · SKU · Qty · Net Amount · Cancellation Reason · User Name · Status

**Drill-down:** no.

### R6014 Order Line Detail

**Report id:** `cat-order-line-detail`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Order Date · Order ID · Channel · Channel SKU · SKU · Item Name · Qty · MRP · Discount Amount · Net Amount · Line Status · Order Status

**Drill-down:** no.

### R6013 Order Register

**Report id:** `cat-order-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Order Date · Order ID · Channel · Customer ID · Customer Name · Customer Mobile · Order Status · Gross Amount · Discount Amount · Net Amount · Payment Status · Status

**Drill-down:** no.

### R6022 Order to Invoice Reconciliation

**Report id:** `cat-order-to-invoice-reconciliation`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Order ID · Shipment ID · Invoice Code · POS Invoice No · Order Status · Invoice Status · POS Bill Status · Package Amount · Net Amount · Variance Qty

**Drill-down:** no.

### R6069 Orphaned Channel Orders (pre-35.1 intake)

**Report id:** `orphaned-channel-orders`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Mapping Table · Channel · Channel Order ID · Legacy Order ID · Last Written

**Drill-down:** no.

### R6018 Pending Order / SLA Aging

**Report id:** `cat-pending-order-sla-aging`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Order Date · Order ID · Shipment ID · Channel · Order Status · Fulfilment Status · SLA Due At · SLA Age Hours · Status

**Drill-down:** no.

### R6021 Refund Status Report

**Report id:** `cat-refund-status-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Order ID · Shipment ID · Customer Name · Refund Amount · Refund Status · Reference No · Created At

**Drill-down:** no.

### R6067 Reserved Stock

**Report id:** `reserved-stock`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** SKU · Location · Reserved · Committed · On Hand · Available

**Drill-down:** no.

### R6020 Return / RTO Register

**Report id:** `cat-return-rto-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Order ID · Shipment ID · Tracking Number · SKU · Qty · Return Status · Reason · Refund Status · Refund Amount

**Drill-down:** no.

### R6066 Return Aging

**Report id:** `return-aging`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Age Bucket · Return Request Count

**Drill-down:** yes - a row's **View Details** opens the transactions behind it.

### R6063 SLA Breach

**Report id:** `sla-breach`

**Parameters:**

- **Threshold (minutes, default 120)** (`threshold_minutes`) - text, optional

**Columns:** Task ID · Order · Location · Status · Minutes Elapsed · Threshold (mins)

**Drill-down:** no.

### R6074 Settlement Variance Queue

**Report id:** `oms-settlement-variance`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Settlement Line · Channel · Channel Order ID · Order · Batch · Gross Amount *(sensitive)* · Expected (Invoiced) *(sensitive)* · Variance *(sensitive)* · Status · Settlement Date

**Drill-down:** no.

### R6017 Split Shipment Report

**Report id:** `cat-split-shipment-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Order ID · Shipment ID · Shipment Sequence · Allocated Location · Qty · Package Amount · Invoice Code · Tracking Number · Fulfilment Status

**Drill-down:** no.

### R6065 Stock Mismatch

**Report id:** `stock-mismatch`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** SKU · Location · On Hand · Available · Reserved · Safety Stock · Blocked · QC Hold · Damaged · Channel Buffer · ATS (negative = over-committed)

**Drill-down:** no.

### R6079 Store scorecard

**Report id:** `store-scorecard`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Store · Pick tasks · Rejected · Reject % · Ranked lower

**Drill-down:** no.

### R6073 Unsettled Marketplace Orders

**Report id:** `oms-unsettled-settlements`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Order · Channel · Order Status · Days Since Ship · Overdue

**Drill-down:** no.

## PIM

### R9036 Attribute fill rate

**Report id:** `pim-attribute-fill-rate`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Attribute · Label · Items · Filled · Missing · Filled %

**Drill-down:** no.

### R9037 Brand vocabulary check

**Report id:** `pim-brand-vocabulary`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Brand on items · Items · Brand master spelling

**Drill-down:** no.

### R9063 Declaration gaps

**Report id:** `declaration-gaps`

**Parameters:**

- **Category** (`category`) - text, optional

**Columns:** Item · Name · Category · Pack · Channel · Missing · Turned on by

**Drill-down:** no.

### R7969 Listing drift

**Report id:** `listing-drift`

**Parameters:**

- **Channel** (`channel`) - text, **required**

**Columns:** Channel · Item · Name · Differs · Listing · Item master

**Drill-down:** no.

### R7038 PIM Overdue Tasks

**Report id:** `pim-task-overdue`

**Parameters:**

- **Assignee (blank = everyone)** (`assignee`) - text, optional

**Columns:** Task · Title · Item · Assignee · Due · Days Overdue · Priority · Status

**Drill-down:** no.

### R7036 PIM Product Group Readiness

**Report id:** `pim-product-group-readiness`

**Parameters:**

- **Product Group ID or code** (`group_id`) - text, **required**

**Columns:** Item · Name · Family · Status · Completeness % · Missing Fields

**Drill-down:** no.

### R7039 PIM Stalled Workflow Runs

**Report id:** `pim-workflow-stalled`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Run · Workflow · Item · Stage · Status · Why It Is Waiting · Age (days) · Open Tasks

**Drill-down:** no.

### R7037 PIM Task Workload by Assignee

**Report id:** `pim-task-workload`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Assignee · Open · In Progress · Blocked · Overdue · Due This Week

**Drill-down:** no.

### R7968 Range by store

**Report id:** `range-by-store`

**Parameters:**

- **Store or channel** (`store`) - text, optional

**Columns:** Store or channel · Item · Name · In range by · From · To

**Drill-down:** no.

