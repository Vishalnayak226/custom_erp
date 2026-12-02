---
title: Report catalog (part 4)
section: Reference
order: 23
summary: Reports in OMS to Quality, continued from the report catalog.
audience: store manager, finance, category manager, admin
last_verified: 2026-09-10
owner: documentation-maintainer
status: active
topic_type: reference
module: platform
task: Report catalog (part 4)
prerequisites: Authorized access to the relevant ERP task
applies_to: source registries; not release acceptance
screens: [reports]
---

<!-- GENERATED ARTICLE - DO NOT EDIT BY HAND.
     Regenerate: pwsh docs/update-docs.ps1 -Group Content -->

# Report catalog (part 4)

This page continues the [report catalog](report-catalog.md), which lists
every category and explains how to run a report. It holds **112** reports, from
OMS to Quality.

## Contents

- [OMS](#oms) - 27 reports
- [PIM](#pim) - 9 reports
- [PIM / PIMS](#pim-pims) - 16 reports
- [Procurement](#procurement) - 29 reports
- [Procurement & GRN](#procurement-grn) - 27 reports
- [Quality](#quality) - 4 reports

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

## PIM / PIMS

### R7006 Attribute Definition Report

**Report id:** `cat-attribute-definition-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Attribute Name · Attribute Value · Product Family · Family Attribute Required · Status · Created By

**Drill-down:** no.

### R7007 Attribute Group Report

**Report id:** `cat-attribute-group-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Attribute Group · Attribute Name · Sequence No · Mandatory Flag · Status

**Drill-down:** no.

### R7013 Category / Attribute Mapping Report

**Report id:** `cat-category-attribute-mapping-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Product Family · Category Name · Channel · Attribute Name · Attribute Value · Mapping Status · Status

**Drill-down:** no.

### R7012 Channel Publication Error Report

**Report id:** `cat-channel-publication-error-report`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** SKU · Channel SKU · Channel · Publication Status · Publication Error · Retry Count · Last Retry At

**Drill-down:** no.

### R7011 Channel Publication Status

**Report id:** `cat-channel-publication-status`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** SKU · Channel SKU · Channel · Publication Status · Publication Error · Created At · Status

**Drill-down:** no.

### R7010 Channel Readiness Report

**Report id:** `cat-channel-readiness-report`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** SKU · Channel · Completeness % · Media Count · Channel Readiness · Publication Status · Publication Error

**Drill-down:** no.

### R7014 Duplicate SKU / Barcode Exception

**Report id:** `cat-duplicate-sku-barcode-exception`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** SKU · Barcode · EAN Code · Design No · Combination ID · Item Name · Reason · Status

**Drill-down:** no.

### R7008 Family Attribute Mapping Report

**Report id:** `cat-family-attribute-mapping-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Product Family · Attribute Group · Attribute Name · Mandatory Flag · Status

**Drill-down:** no.

### R7009 Media / Image Coverage Report

**Report id:** `cat-media-image-coverage-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Active,Inactive,Draft

**Columns:** SKU · Design No · Combination ID · Item Name · Media Count · Image URL · Channel Readiness · Status

**Drill-down:** no.

### R7004 Missing Attribute Report

**Report id:** `cat-missing-attribute-report`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Product Family · SKU · Item Name · Attribute Name · Family Attribute Required · Channel · Publication Status

**Drill-down:** no.

### R7003 PIM Workbench Queue

**Report id:** `cat-pim-workbench-queue`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Open,In Progress,Blocked,Done,Cancelled

**Columns:** SKU · Item Name · Product Family · Status · Assigned To · Created At · Updated At · Ageing Days

**Drill-down:** no.

### R7016 Price / Inventory Publish Status

**Report id:** `cat-price-inventory-publish-status`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** SKU · Channel SKU · Channel · MRP · Available Qty · ERP Sync Time · Publication Status · Publication Error

**Drill-down:** no.

### R7015 Product Change Audit

**Report id:** `cat-product-change-audit`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Audit ID · SKU · Field Changed · Old Value · New Value · Edit Reason · Edited By · Edited At

**Drill-down:** no.

### R7002 Product Completeness Report

**Report id:** `cat-product-completeness-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Active,Inactive,Draft

**Columns:** Product Family · SKU · Item Name · Completeness % · Missing Attribute Count · Media Count · Channel Readiness · Status

**Drill-down:** no.

### R7005 Product Family / Variant Matrix

**Report id:** `cat-product-family-variant-matrix`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Active,Inactive,Draft

**Columns:** Product Family · Design No · Combination ID · SKU · Item Name · Style · Color · Polish · Size · Status

**Drill-down:** no.

### R7001 Product Master Report

**Report id:** `cat-product-master-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Active,Inactive,Draft

**Columns:** Product Family · Item Code · Item Name · SKU · Design No · Combination ID · Category Name · Brand · Style · Color · Polish · Size · HSN Code · MRP · Status

**Drill-down:** no.

## Procurement

### R2060 Back orders

**Report id:** `backorder-list`

**Parameters:**

- **Location** (`location_code`) - text, optional

**Columns:** SKU · Item · Location · Waiting · Orders · Oldest · In stock · Inward · On PO · In transit · To buy

**Drill-down:** no.

### R3091 Drop-ship lines open

**Report id:** `dropship-open-lines`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Order · Customer · Ship to · Item · Qty · Vendor · Purchase order · PO status · Expected

**Drill-down:** no.

### R9045 Expected arrivals

**Report id:** `expected-arrivals`

**Parameters:**

- **As of** (`as_of`) - date, optional

**Columns:** Due · Store · State · Kind · No. · Line · Vendor / from · Item · Name · Due qty · Still to come · Vendor confirmation · Confirmation no.

**Drill-down:** no.

### R2036 GRN Corrections Log

**Report id:** `grn-corrections`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** When · GRN · Line · SKU · Step · Field · Was · Now · Why · By

**Drill-down:** no.

### R2038 GRN Payments

**Report id:** `grn-payments`

**Parameters:**

- **Vendor (blank = all)** (`vendor`) - text, optional
- **Due only** (`due_only`) - select, optional, one of: ,Yes

**Columns:** GRN · Vendor · Invoice No · Invoiced *(sensitive)* · We owe *(sensitive)* · Paid *(sensitive)* · Due *(sensitive)* · Status · Last paid · Paid by

**Drill-down:** no.

### R2046 GRN Register

**Report id:** `grn-register`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** GRN ID · PO Reference · Item Lines · Status · Date

**Drill-down:** no.

### R2032 GRN Register - every line, every step

**Report id:** `grn-line-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Vendor (blank = all)** (`vendor`) - text, optional

**Columns:** GRN · Child · Store · Vendor · Invoice No · PO · SKU · PO Qty · Received · Invoice Qty · GRN Qty · Rejected · Damaged · PO Price *(sensitive)* · Invoice Price *(sensitive)* · GRN Price *(sensitive)* · GST % · Old MRP · MRP · Batch · Step · Received · Posted

**Drill-down:** no.

### R2049 Gate entries with no goods receipt

**Report id:** `gate-entries-no-grn`

**Parameters:**

- **After hours** (`hours`) - text, optional

**Columns:** Gate entry · Vendor · PO · Location · Parcels · Arrived · Hours waiting

**Drill-down:** no.

### R2035 Goods Receipts Waiting

**Report id:** `grn-waiting`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** GRN · Vendor · Invoice No · Waiting for · Age (days) · Invoice Total *(sensitive)* · Excess awaiting approval

**Drill-down:** no.

### R2040 Goods receipt discrepancies by vendor

**Report id:** `grn-discrepancy-by-vendor`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Vendor · Receipts · Received · Accepted · Rejected · Damaged · Short of the invoice · Invoice difference · Rejected %

**Drill-down:** no.

### R2031 Goods receipts not billed

**Report id:** `grn-not-billed`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Goods receipt · Vendor · Posted · Days · Vendor invoice no.

**Drill-down:** no.

### R9055 Goods received before PO

**Report id:** `goods-before-po`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Receipt · Vendor · Reason · PO due by · Days overdue · Retro PO · State

**Drill-down:** no.

### R2042 Goods received not invoiced (GRNI)

**Report id:** `grni`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Goods receipt · Date · Vendor · Store · Accepted value · Invoiced · Not invoiced · Price difference · Vendor invoices · AP hold

**Drill-down:** no.

### R2033 Invoice vs GRN Differences

**Report id:** `grn-invoice-differences`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Vendor (blank = all)** (`vendor`) - text, optional

**Columns:** Month · Vendor · Receipts · Invoiced *(sensitive)* · Received and verified *(sensitive)* · Difference *(sensitive)* · Debit notes *(sensitive)* · Credit notes *(sensitive)* · Notes

**Drill-down:** no.

### R2030 Late and early receipts

**Report id:** `grn-receipt-timing`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Goods receipt · PO · Vendor · Expected · Received · Timing

**Drill-down:** no.

### R2054 Memo stock

**Report id:** `memo-stock`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Vendor · SKU · Receipt · Received · Sold · Returned · Lost · Open · Rate

**Drill-down:** no.

### R2045 Open Purchase Commitments

**Report id:** `po-commitments`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Age Bucket · PO Count · Committed Amount *(sensitive)*

**Drill-down:** yes - a row's **View Details** opens the transactions behind it.

### R2062 Open-to-buy

**Report id:** `open-to-buy`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Location · Legal entity · Category · Period · Level · Rank · Item or budget · Reason · Value · Budget · On POs · Left · Outcome

**Drill-down:** no.

### R2053 Overdue PO lines

**Report id:** `po-overdue-lines`

**Parameters:**

- **As of** (`as_of`) - date, optional

**Columns:** PO · PO id · Line · Vendor · Item · Name · Due · Days late · Due qty · Still to come · Vendor confirmation · Confirmed on

**Drill-down:** no.

### R2039 PO expected delivery and terms

**Report id:** `po-delivery-and-terms`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** PO · Vendor · Store · Status · Expected delivery · Days late · Payment term · Delivery terms · Freight paid by · Quote valid until · Amendments · Value

**Drill-down:** no.

### R2037 PO vs GRN Price Variance

**Report id:** `grn-po-variance`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Vendor (blank = all)** (`vendor`) - text, optional

**Columns:** Received · Vendor · PO · GRN · SKU · Qty · PO Price *(sensitive)* · GRN Price *(sensitive)* · Variance / unit *(sensitive)* · Variance % · Variance value *(sensitive)*

**Drill-down:** no.

### R2034 Purchase Price Changes

**Report id:** `grn-price-changes`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Vendor (blank = all)** (`vendor`) - text, optional

**Columns:** Received · SKU · Vendor · GRN · Previous Price *(sensitive)* · Previous Vendor · New Price *(sensitive)* · Change % · Old MRP · New MRP

**Drill-down:** no.

### R2047 RFQ Comparison Export

**Report id:** `rfq-comparison`

**Parameters:**

- **RFQ ID** (`rfq_id`) - text, **required**

**Columns:** Quote ID · Vendor · Quoted Price *(sensitive)* · Status

**Drill-down:** no.

### R2043 Rejections and Returns by Reason

**Report id:** `rejections-by-reason`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Vendor (blank = all)** (`vendor`) - text, optional

**Columns:** What · Reason code · Reason · Vendor · Documents · Qty

**Drill-down:** no.

### R2044 Vendor Ledger

**Report id:** `vendor-ledger`

**Parameters:**

- **Vendor (optional)** (`vendor_id`) - text, optional

**Columns:** PO ID · Vendor · PO Number · Total Amount *(sensitive)* · Status · Date

**Drill-down:** no.

### R2041 Vendor document and transport register

**Report id:** `vendor-document-transport-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Goods receipt · Received · Vendor · Store · Invoice no · Invoice date · Challan no · Challan date · LR / AWB · Vehicle · Transporter · Packages

**Drill-down:** no.

### R2050 Vendor invoices dated before their PO

**Report id:** `vendor-invoices-before-po`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Invoice · Vendor · PO · Invoice date · PO date

**Drill-down:** no.

### R2061 Vendor lead time, measured

**Report id:** `vendor-lead-time`

**Parameters:**

- **Vendor (optional)** (`vendor`) - text, optional
- **Days back (optional, 365)** (`days`) - text, optional

**Columns:** Vendor · Level · Category · Item · Receipts · Mean days · Spread (days) · Fastest · Slowest · With a promised date · Late · Late % · Mean days late

**Drill-down:** no.

### R9040 Vendor scorecard

**Report id:** `vendor-scorecard`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Vendor** (`vendor`) - link, optional, one of: Vendor

**Columns:** Vendor · Orders · Receipts · On time · Fill rate · QC reject · Defects per million · Open SCARs · Price variance · Bills · Bill mismatches

**Drill-down:** no.

## Procurement & GRN

### R2010 Cancelled PO Register

**Report id:** `cat-cancelled-po-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Approved,Partially Received,Received,Closed,Rejected,Cancelled

**Columns:** PO Date · PO No · Vendor Name · PO Gross Value · Cancelled Qty · Reason · User Name · Approved By · Status

**Drill-down:** no.

### R2011 Expired PO Report

**Report id:** `cat-expired-po-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Approved,Partially Received,Received,Closed,Rejected,Cancelled

**Columns:** PO Date · PO No · Vendor Name · Store Name · PO Qty · Received Qty · Pending Qty · PO Status · Remarks

**Drill-down:** no.

### R2024 GRN Barcode Generation Register

**Report id:** `cat-grn-barcode-generation-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** GRN Date · GRN No · PO No · Vendor Name · Barcode · SKU · Design No · Combination ID · MRP · Purchase Price *(sensitive)* · Created By

**Drill-down:** no.

### R2023 GRN Cancelled Register

**Report id:** `cat-grn-cancelled-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Received,Approved,Posted,Cancelled

**Columns:** GRN Date · GRN No · PO No · Vendor Name · Received Qty · Reason · User ID · User Name · Approved By · Status

**Drill-down:** no.

### R2021 GRN Itemwise Detail

**Report id:** `cat-grn-itemwise-detail`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Received,Approved,Posted,Cancelled

**Columns:** GRN Date · GRN No · PO No · Vendor Code · Vendor Name · Vendor Invoice No · Item Code · Item Name · SKU · Barcode · Design No · Combination ID · Category Name · Received Qty · Accepted Qty · Rejected Qty · PO Rate · Invoice Rate · Silver Rate / Gram *(sensitive)* · Making Charge / Gram *(sensitive)* · Silver + Making Cost / Gram *(sensitive)* · Purchase Price *(sensitive)* · MRP · User Name · GRN Status

**Drill-down:** no.

### R2022 GRN PO / Invoice Variance

**Report id:** `cat-grn-po-invoice-variance`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Received,Approved,Posted,Cancelled

**Columns:** GRN Date · GRN No · PO No · Vendor Invoice No · Vendor Name · Item Code · Item Name · PO Qty · Received Qty · Invoice Qty · PO Rate · Invoice Rate · Rate Variance · Amount Variance · Debit Note No · Credit Note No (Vendor)

**Drill-down:** no.

### R2025 GRN QC / Rejection Exception

**Report id:** `cat-grn-qc-rejection-exception`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Received,Approved,Posted,Cancelled

**Columns:** GRN Date · GRN No · PO No · Vendor Name · Item Code · Item Name · SKU · Barcode · Design No · Combination ID · Category Name · Received Qty · Accepted Qty · Rejected Qty · Reason Code · Reason · Status · Created By

**Drill-down:** no.

### R2020 GRN Register

**Report id:** `cat-grn-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Received,Approved,Posted,Cancelled

**Columns:** GRN Date · GRN No · PO No · Vendor Code · Vendor Name · Vendor Invoice No · Store Code · Store Name · Received Qty · Accepted Qty · Rejected Qty · GRN Status · Created By

**Drill-down:** no.

### R2027 GRN vs Vendor Invoice Reconciliation

**Report id:** `cat-grn-vs-vendor-invoice-reconciliation`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Received,Approved,Posted,Cancelled

**Columns:** GRN Date · GRN No · PO No · Vendor Invoice No · Vendor Name · Item Code · Item Name · Received Qty · Invoice Qty · Purchase Price *(sensitive)* · Invoice Rate · Amount Variance · Status

**Drill-down:** no.

### R2009 PO Amendment History

**Report id:** `cat-po-amendment-history`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** PO No · PO Date · Amendment No · Amendment Reason · Field Changed · Old Value · New Value · User Name · Edited At · Approved By

**Drill-down:** no.

### R2008 PO Approval Pending Report

**Report id:** `cat-po-approval-pending-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Approved,Partially Received,Received,Closed,Rejected,Cancelled

**Columns:** PO Date · PO No · Vendor Name · PO Gross Value · Approval Status · Created By · Approved By · Remarks

**Drill-down:** no.

### R2012 PO vs GRN Status

**Report id:** `cat-po-vs-grn-status`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Approved,Partially Received,Received,Closed,Rejected,Cancelled

**Columns:** PO No · PO Date · Vendor Name · Item Code · Item Name · Design No · Combination ID · PO Qty · Received Qty · Pending Qty · GRN No · GRN Date · PO Status

**Drill-down:** no.

### R2005 Pending / Open PO Report

**Report id:** `cat-pending-open-po-report`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Approved,Partially Received,Received,Closed,Rejected,Cancelled

**Columns:** PO Date · PO No · Vendor Code · Vendor Name · Store Code · Store Name · Item Code · Item Name · Design No · Combination ID · PO Qty · Received Qty · Pending Qty · PO Status

**Drill-down:** no.

### R2026 Pending GRN / Open Receipt

**Report id:** `cat-pending-grn-open-receipt`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Approved,Partially Received,Received,Closed,Rejected,Cancelled

**Columns:** Receipt Note Date · Receipt Note No · PO No · Vendor Name · Item Code · Item Name · PO Qty · Received Qty · Pending Qty · Status

**Drill-down:** no.

### R2006 Pending PO with Image

**Report id:** `cat-pending-po-with-image`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Approved,Partially Received,Received,Closed,Rejected,Cancelled

**Columns:** PO Date · PO No · Vendor Name · Design No · Item Name · Category Name · PO Qty · Received Qty · Pending Qty · Image URL · PO Status

**Drill-down:** no.

### R2007 Pending PO with Variant Image

**Report id:** `cat-pending-po-with-variant-image`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Approved,Partially Received,Received,Closed,Rejected,Cancelled

**Columns:** PO Date · PO No · Vendor Name · Design No · Combination ID · SKU · Item Name · PO Qty · Received Qty · Pending Qty · Image URL · PO Status

**Drill-down:** no.

### R2015 Purchase Itemwise Detail

**Report id:** `cat-purchase-itemwise-detail`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Received,Approved,Posted,Cancelled

**Columns:** GRN Date · GRN No · Vendor Code · Vendor Name · Vendor Invoice No · Item Code · Item Name · SKU · Barcode · Design No · Combination ID · Category Name · Received Qty · Accepted Qty · Rejected Qty · Purchase Price *(sensitive)* · Taxable Amount · GST % · GST Amount · Net Amount

**Drill-down:** no.

### R2004 Purchase Order Itemwise Detail

**Report id:** `cat-purchase-order-itemwise-detail`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Approved,Partially Received,Received,Closed,Rejected,Cancelled

**Columns:** PO Date · PO No · Vendor Code · Vendor Name · Vendor GSTIN · Store Code · Store Name · Item Code · Item Name · SKU · Barcode · Design No · Combination ID · Category Name · HSN Code · PO Qty · PO Rate · PO Basic Value · GST % · PO GST Amount · PO Gross Value · Received Qty · Pending Qty · PO Status

**Drill-down:** no.

### R2003 Purchase Order Register

**Report id:** `cat-purchase-order-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Approved,Partially Received,Received,Closed,Rejected,Cancelled

**Columns:** PO Date · PO No · Vendor Code · Vendor Name · Vendor GSTIN · Store Code · Store Name · PO Status · PO Qty · PO Basic Value · PO GST Amount · PO Gross Value · Received Qty · Pending Qty · Created By · Approved By

**Drill-down:** no.

### R2014 Purchase Register

**Report id:** `cat-purchase-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Received,Approved,Posted,Cancelled

**Columns:** GRN Date · GRN No · Vendor Code · Vendor Name · Vendor GSTIN · Vendor Invoice No · Vendor Invoice Date · Taxable Amount · CGST Amount · SGST Amount · IGST Amount · Net Amount · Status

**Drill-down:** no.

### R2001 Purchase Requisition Register

**Report id:** `cat-purchase-requisition-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** Purchase Requisition No · Document Date · Store Code · Store Name · Item Code · Item Name · Category Name · Qty · Reason · Approval Status · Created By · Approved By

**Drill-down:** no.

### R2017 Purchase Return Itemwise Detail

**Report id:** `cat-purchase-return-itemwise-detail`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Document No · Return From Outlet · Transaction Source Location · Transaction Destination Location · Vendor Code · Vendor Name · Item Code · Item Name · SKU · Barcode · Design No · Combination ID · Category Name · Qty · GRN No · Purchase Price *(sensitive)* · Taxable Amount · GST Amount · Net Amount · Reason

**Drill-down:** no.

### R2016 Purchase Return Register

**Report id:** `cat-purchase-return-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Document No · Return From Outlet · Transaction Source Location · Transaction Destination Location · Vendor Code · Vendor Name · Qty · Taxable Amount · GST Amount · Net Amount · Debit Note No · Status

**Drill-down:** no.

### R2002 RFQ / Quotation Comparison

**Report id:** `cat-rfq-quotation-comparison`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional

**Columns:** RFQ No · Document Date · Item Code · Item Name · Vendor Code · Vendor Name · Quotation No · PO Qty · PO Rate · Landed Cost *(sensitive)* · GST % · PO Gross Value · Status

**Drill-down:** no.

### R2019 Vendor Credit Note Register

**Report id:** `cat-vendor-credit-note-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Credit Note No (Vendor) · Vendor Code · Vendor Name · GRN No · Vendor Invoice No · Taxable Amount · GST Amount · Net Amount · Reason · Status

**Drill-down:** no.

### R2018 Vendor Debit Note Register

**Report id:** `cat-vendor-debit-note-register`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional

**Columns:** Document Date · Debit Note No · Vendor Code · Vendor Name · GRN No · Vendor Invoice No · Taxable Amount · GST Amount · Net Amount · Reason · Status

**Drill-down:** no.

### R2013 Vendor Performance Summary

**Report id:** `cat-vendor-performance-summary`

**Parameters:**

- **From** (`from`) - date, optional
- **To** (`to`) - date, optional
- **Store** (`location`) - text, optional
- **Status (optional)** (`status`) - select, optional, one of: ,Draft,Pending Approval,Approved,Partially Received,Received,Closed,Rejected,Cancelled

**Columns:** From Date · To Date · Vendor Code · Vendor Name · PO Qty · Received Qty · Rejected Qty · Pending Qty · Amount Variance · Status

**Drill-down:** no.

## Quality

### R7970 AQL Sample Plan

**Report id:** `aql-sample-plan`

**Parameters:**

- **Lot size** (`lot_size`) - text, **required**
- **AQL** (`aql`) - select, optional, one of: 0.065,0.10,0.15,0.25,0.40,0.65,1.0,1.5,2.5,4.0,6.5

**Columns:** Lot size · AQL · Code letter · Sample · Accept at · Reject at · Whole lot

**Drill-down:** no.

### R9060 Inspection lots

**Report id:** `inspection-lots`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Lot · Receipt · Vendor · Item · Store · Qty · Sample · Asked by · Passed · Failed · Status

**Drill-down:** no.

### R9061 Inspections due by stock age

**Report id:** `stock-age-inspections-due`

**Parameters:** none - it runs as soon as you pick it.

**Columns:** Inspection · Store · Rule · Age · Age from · Outcome · Markdown · Due · Days left · Status

**Drill-down:** no.

### R7971 Instruments due for calibration

**Report id:** `calibration-due`

**Parameters:**

- **Show** (`show`) - select, optional, one of: Due and overdue,All

**Columns:** Instrument · Name · Kept at · Last calibrated · Result · Next due · Days overdue · State

**Drill-down:** no.

