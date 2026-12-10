package engines

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"
	"wholeops_erp/db"

	"github.com/lib/pq"
)

// GetCurrentStockReport lists the same available-to-sell figure used by
// reservation admission, alongside its component restrictions. Raw
// inventory_availability.available alone is NOT sellable after holds etc.
// 134.6 (47.10.3): the report framework's caller - read with a SQL limit one
// past the on-screen report cap, so an oversized result is still refused
// (REPORT-0161) without every row being loaded first.
func GetCurrentStockReport(tenantID string) ([]map[string]interface{}, error) {
	rows, _, err := GetCurrentStockPage(tenantID, CurrentStockFilter{Limit: reportSQLLimit(tenantID)})
	return rows, err
}

// reportSQLLimit (134.6, 47.10.1) is the LIMIT a report's own query takes:
// one past the on-screen cap (platform.max_sync_report_rows), so the report
// framework still refuses an oversized result (REPORT-0161) - and a direct
// report endpoint still stops - without every row being loaded first.
func reportSQLLimit(tenantID string) int {
	n := GetSettingInt(tenantID, "platform.max_sync_report_rows")
	if n <= 0 {
		n = 5000
	}
	return n + 1
}

// CurrentStockFilter is one page of current stock (134.6): Q matches part of
// the SKU or the location code - or, since Stage 145, of the item's name,
// barcode or design - Location narrows to one location; the filter, the count
// and the page are all done in SQL.
type CurrentStockFilter struct {
	Q        string
	Location string
	Limit    int
	Offset   int
	Desc     bool
	// Stores, when StoreCut is set, keeps only these locations (157.4b).
	Stores   []string
	StoreCut bool
}

// GetCurrentStockPage returns one page of current stock and how many rows match.
func GetCurrentStockPage(tenantID string, f CurrentStockFilter) ([]map[string]interface{}, int, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, 0, err
	}
	where, args := "TRUE", []interface{}{}
	// A NUL in the search text is refused by Postgres (22021) - a 500 the
	// release DAST found on Stock on Hand (Stage 145); it can match nothing.
	if q := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(f.Q, "\x00", ""))); q != "" {
		args = append(args, "%"+q+"%")
		where += fmt.Sprintf(` AND (LOWER(sku) LIKE $%[1]d OR LOWER(location_code) LIKE $%[1]d OR sku IN (
			SELECT v.ref FROM %[2]s.documents d, LATERAL (VALUES (d.id), (d.data->>'code')) v(ref)
			 WHERE d.doctype = 'Item' AND d.deleted_at IS NULL AND v.ref IS NOT NULL
			   AND (LOWER(COALESCE(d.data->>'name', '')) LIKE $%[1]d OR LOWER(COALESCE(d.data->>'barcode', '')) LIKE $%[1]d
			        OR LOWER(COALESCE(NULLIF(d.data->>'family', ''), d.data->>'parent_product_code', '')) LIKE $%[1]d)))`, len(args), schema)
	}
	if loc := strings.TrimSpace(f.Location); loc != "" {
		args = append(args, loc)
		where += fmt.Sprintf(" AND location_code = $%d", len(args))
	}
	if f.StoreCut {
		args = append(args, pq.Array(f.Stores))
		where += fmt.Sprintf(" AND location_code = ANY($%d)", len(args))
	}
	var total int
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.inventory_availability WHERE %s`, schema, where), args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if f.Limit <= 0 {
		f.Limit = 100
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	order := "location_code, sku"
	if f.Desc {
		order = "location_code DESC, sku DESC"
	}
	args = append(args, f.Limit, f.Offset)
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT sku, location_code, on_hand, available, committed, reserved, safety_stock,
		       blocked, qc_hold, damaged, channel_buffer, hold_qty
		FROM %s.inventory_availability WHERE %s ORDER BY %s LIMIT $%d OFFSET $%d`, schema, where, order, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	results := []map[string]interface{}{}
	policy := atsPolicyFor(schema)
	for rows.Next() {
		var sku, location string
		var onHand, available, committed, reserved, safetyStock, blocked, qcHold, damaged, channelBuffer, held int
		if err := rows.Scan(&sku, &location, &onHand, &available, &committed, &reserved, &safetyStock,
			&blocked, &qcHold, &damaged, &channelBuffer, &held); err != nil {
			return nil, 0, err
		}
		sellable := computeATS(policy, available, reserved, safetyStock, blocked, qcHold, damaged, channelBuffer, held)
		results = append(results, map[string]interface{}{
			"sku": sku, "location_code": location, "on_hand": onHand,
			"available": available, "available_to_sell": sellable, "committed": committed,
			"reserved": reserved, "safety_stock": safetyStock, "blocked": blocked,
			"qc_hold": qcHold, "damaged": damaged, "channel_buffer": channelBuffer,
			"hold_qty": held,
		})
	}
	return results, total, rows.Err()
}

// SalesRegisterEntry is one completed sale. DataIssue (Stage 30.2.3) is
// normally empty and names the problem when a row could not be read properly -
// see GetSalesRegisterReport for why a bad row is reported rather than
// dropped.
type SalesRegisterEntry struct {
	CartNumber  string    `json:"cart_number"`
	Location    string    `json:"location"`
	PaymentMode string    `json:"payment_mode"`
	Status      string    `json:"status"`
	SaleTotal   float64   `json:"sale_total"`
	CreatedAt   time.Time `json:"created_at"`
	DataIssue   string    `json:"data_issue"`
}

// GetSalesRegisterReport lists completed sales (Paid or Settled POSCarts).
// The sale total isn't a stored column - handleCheckout persists the raw
// checkout request (cart_number/location/payment_mode/items), so this sums
// qty*sale_price from the items array actually saved, the same figures the
// checkout response itself was computed from.
func GetSalesRegisterReport(tenantID string) ([]SalesRegisterEntry, error) {
	return GetSalesRegisterReportForStores(tenantID, nil, false)
}

// GetSalesRegisterReportForStores is the register cut to these stores when cut
// is set (157.4c: the old endpoint takes a store-limited user's stores).
func GetSalesRegisterReportForStores(tenantID string, stores []string, cut bool) ([]SalesRegisterEntry, error) {
	entries, _, err := salesRegisterPage(tenantID, ReportPage{Limit: reportSQLLimit(tenantID), Stores: stores, StoreCut: cut})
	return entries, err
}

// salesRegisterPage is one page of the register and how many sales match (157.4b).
func salesRegisterPage(tenantID string, page ReportPage) ([]SalesRegisterEntry, int, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, 0, err
	}
	where, args := salesRegisterWhere, []interface{}{}
	if page.StoreCut {
		args = append(args, pq.Array(page.Stores))
		where += " AND data->>'location' = ANY($1)"
	}
	var total int
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.documents WHERE %s`, schema, where), args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	order := "DESC"
	if page.Desc {
		order = "ASC"
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, data, status, created_at FROM %s.documents
		WHERE %s
		ORDER BY created_at %s, id %s LIMIT %d OFFSET %d`, schema, where, order, order, page.Limit, page.Offset), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var results []SalesRegisterEntry
	for rows.Next() {
		var id, status, dataStr string
		var createdAt time.Time
		if err := rows.Scan(&id, &dataStr, &status, &createdAt); err != nil {
			return nil, 0, err
		}
		results = append(results, salesRegisterEntryFrom(id, dataStr, status, createdAt))
	}
	return results, total, rows.Err()
}

// salesRegisterWhere is which documents are completed sales.
const salesRegisterWhere = "doctype = 'POSCart' AND status IN ('Paid', 'Settled')"

// eachSalesRegisterRow is the register's EachRow (329.8): every completed sale,
// read once and kept nowhere, for a reconciliation that totals past 20,000 rows.
func eachSalesRegisterRow(tenantID string, _ map[string]string, fn func(map[string]interface{}) error) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id, data, status, created_at FROM %s.documents WHERE %s`, schema, salesRegisterWhere))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, status, dataStr string
		var createdAt time.Time
		if err := rows.Scan(&id, &dataStr, &status, &createdAt); err != nil {
			return err
		}
		row, err := structsToRows(salesRegisterEntryFrom(id, dataStr, status, createdAt))
		if err != nil {
			return err
		}
		if err := fn(row[0]); err != nil {
			return err
		}
	}
	return rows.Err()
}

// salesRegisterEntryFrom reads one sale's register row from its stored cart.
func salesRegisterEntryFrom(id, dataStr, status string, createdAt time.Time) SalesRegisterEntry {
	var cart struct {
		Location    string `json:"location"`
		PaymentMode string `json:"payment_mode"`
		Items       []struct {
			Qty       float64 `json:"qty"`
			SalePrice float64 `json:"sale_price"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(dataStr), &cart); err != nil {
		// 24.18: distinct from the already-covered "old-shaped record
		// with no items field" case (valid JSON, just a different
		// shape, which unmarshals with err == nil and cart.Items empty
		// - that's the report's existing, verified "degrades to 0, not
		// a crash" behavior). This branch is genuinely malformed JSON.
		//
		// Stage 30.2.3: it used to `continue`, dropping the row entirely.
		// In a financial register that is the worst of the three options -
		// the sale silently vanishes from the report and from its total,
		// and only a server log nobody reads says why. It is now listed
		// with a zero total and an explicit data_issue, so a corrupt sale
		// is visible to the person who can go fix it.
		log.Printf("[REPORTS] corrupt POSCart %s: %v", id, err)
		return SalesRegisterEntry{
			CartNumber: id, Status: status, CreatedAt: createdAt,
			DataIssue: "cart data is unreadable - this sale's total could not be computed",
		}
	}

	saleTotal := 0.0
	for _, item := range cart.Items {
		saleTotal += item.Qty * item.SalePrice
	}
	return SalesRegisterEntry{
		CartNumber: id, Location: cart.Location, PaymentMode: cart.PaymentMode,
		Status: status, SaleTotal: saleTotal, CreatedAt: createdAt,
	}
}

// GetVendorLedgerReport lists PurchaseOrders, optionally filtered to one
// vendor - the closest thing to a vendor sub-ledger this codebase's data
// model supports today (no separate AP invoice/payment tracking exists).
func GetVendorLedgerReport(tenantID, vendorFilter string) ([]map[string]interface{}, error) {
	rows, _, err := vendorLedgerPage(tenantID, vendorFilter, ReportPage{Limit: reportSQLLimit(tenantID)})
	return rows, err
}

// vendorLedgerPage is one page of the ledger and how many POs match (157.4b).
func vendorLedgerPage(tenantID, vendorFilter string, page ReportPage) ([]map[string]interface{}, int, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, 0, err
	}
	// Stage 30.2.3: COALESCE'd for the same reason GetCustomerLedgerReport is
	// (engines/finance_reports.go) - a PurchaseOrder missing either
	// text field would 503 the whole report on a NULL-into-string scan.
	query := fmt.Sprintf(`
		SELECT id, COALESCE(data->>'vendor', '') AS vendor,
		       COALESCE(data->>'po_number', '') AS po_number,
		       COALESCE((data->>'total_amount')::numeric, 0) AS total_amount,
		       COALESCE(status, '') AS status, created_at
		FROM %s.documents WHERE doctype = 'PurchaseOrder' AND deleted_at IS NULL`, schema)
	var args []interface{}
	if vendorFilter != "" {
		query += " AND data->>'vendor' = $1"
		args = append(args, vendorFilter)
	}
	var total int
	countSQL := fmt.Sprintf(`SELECT COUNT(*) FROM %s.documents WHERE doctype = 'PurchaseOrder' AND deleted_at IS NULL`, schema)
	if vendorFilter != "" {
		countSQL += " AND data->>'vendor' = $1"
	}
	if err := db.DB.QueryRow(countSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	order := "data->>'vendor', created_at DESC, id DESC"
	if page.Desc {
		order = "data->>'vendor' DESC, created_at, id"
	}
	query += fmt.Sprintf(" ORDER BY %s LIMIT %d OFFSET %d", order, page.Limit, page.Offset)

	rows, err := db.DB.Query(query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var results []map[string]interface{}
	for rows.Next() {
		var id, vendor, poNumber, status string
		var totalAmount float64
		var createdAt time.Time
		if err := rows.Scan(&id, &vendor, &poNumber, &totalAmount, &status, &createdAt); err != nil {
			return nil, 0, err
		}
		results = append(results, map[string]interface{}{
			"id": id, "vendor": vendor, "po_number": poNumber,
			"total_amount": totalAmount, "status": status, "created_at": createdAt,
		})
	}
	return results, total, rows.Err()
}

// PayablesAgeingBucket is one age bucket: received-not-paid value for
// Payables Ageing, open PO value for PO Commitments.
type PayablesAgeingBucket struct {
	Bucket string  `json:"bucket"`
	Count  int     `json:"count"`
	Amount float64 `json:"amount"`
}

// GetPOCommitmentsReport buckets "Approved" (i.e. approved but not yet
// Closed - this codebase's data model has no separate paid/settled flag for
// POs, so Closed is the closest existing proxy for "no longer payable") POs
// by age since creation. These are commitments, not ledger liabilities.
// Stage 73 / 55.10: this was Payables Ageing; that report now ages the GRN
// Suspense sub-ledger (engines/payables_subledger.go) and this view lives on
// as the "po-commitments" report.
func GetPOCommitmentsReport(tenantID string) ([]PayablesAgeingBucket, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT COALESCE((data->>'total_amount')::numeric, 0), created_at AT TIME ZONE current_setting('TimeZone')
		FROM %s.documents WHERE doctype = 'PurchaseOrder' AND status = 'Approved' AND deleted_at IS NULL`, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	buckets := map[string]*PayablesAgeingBucket{
		"0-30":   {Bucket: "0-30 days"},
		"31-60":  {Bucket: "31-60 days"},
		"61-90":  {Bucket: "61-90 days"},
		"90plus": {Bucket: "90+ days"},
	}
	order := []string{"0-30", "31-60", "61-90", "90plus"}

	now := time.Now()
	for rows.Next() {
		var amount float64
		var createdAt time.Time
		if err := rows.Scan(&amount, &createdAt); err != nil {
			return nil, err
		}
		ageDays := int(now.Sub(createdAt).Hours() / 24)
		var key string
		switch {
		case ageDays <= 30:
			key = "0-30"
		case ageDays <= 60:
			key = "31-60"
		case ageDays <= 90:
			key = "61-90"
		default:
			key = "90plus"
		}
		buckets[key].Count++
		buckets[key].Amount += amount
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	results := make([]PayablesAgeingBucket, 0, len(order))
	for _, key := range order {
		results = append(results, *buckets[key])
	}
	return results, nil
}

// GetReceivablesAgeingReport buckets "Approved" (invoiced/AR-recognized but
// not yet Paid - see engines/sales_invoice.go) SalesInvoices by age.
//
// Stage 37.4.3: an invoice that carries a real due_date ages from when it is
// actually due, not from when it was raised - the more meaningful figure for
// collections. An invoice with no due_date (every pre-37.4.3 row, and any
// new one that still leaves it blank) falls back to created_at exactly as
// before, mirroring GetPayablesAgeingReport's PurchaseOrder-Approved
// approximation on the receivable side (Stage 20.33) - unchanged behaviour
// for a tenant that never sets the field.
func GetReceivablesAgeingReport(tenantID string) ([]PayablesAgeingBucket, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	// Stage 73 / 55.10: ages what is still OUTSTANDING (part-receipts and
	// applied credit notes taken off), so the buckets sum to GL 1300.
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT %s, created_at AT TIME ZONE current_setting('TimeZone'), COALESCE(data->>'due_date', '')
		FROM %s.documents WHERE doctype = 'SalesInvoice' AND status = 'Approved' AND deleted_at IS NULL`, salesInvoiceOutstandingSQL, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	buckets := map[string]*PayablesAgeingBucket{
		"0-30":   {Bucket: "0-30 days"},
		"31-60":  {Bucket: "31-60 days"},
		"61-90":  {Bucket: "61-90 days"},
		"90plus": {Bucket: "90+ days"},
	}
	order := []string{"0-30", "31-60", "61-90", "90plus"}

	now := time.Now()
	for rows.Next() {
		var amount float64
		var createdAt time.Time
		var dueDateStr string
		if err := rows.Scan(&amount, &createdAt, &dueDateStr); err != nil {
			return nil, err
		}
		ageFrom := createdAt
		if dueDateStr != "" {
			if parsed, perr := time.ParseInLocation("2006-01-02", dueDateStr, time.Local); perr == nil {
				ageFrom = parsed
			}
		}
		ageDays := int(now.Sub(ageFrom).Hours() / 24)
		if ageDays < 0 {
			// A real due_date can be in the future (not yet due) - unlike
			// created_at, which is always in the past. Clamped into the
			// freshest bucket rather than a negative age, since this report
			// has never distinguished "not yet due" from "just raised".
			ageDays = 0
		}
		var key string
		switch {
		case ageDays <= 30:
			key = "0-30"
		case ageDays <= 60:
			key = "31-60"
		case ageDays <= 90:
			key = "61-90"
		default:
			key = "90plus"
		}
		buckets[key].Count++
		buckets[key].Amount += amount
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	results := make([]PayablesAgeingBucket, 0, len(order))
	for _, key := range order {
		results = append(results, *buckets[key])
	}
	return results, nil
}

// GSTReturnSummary is a periodic GSTR-1/3B-shaped aggregation of GST
// already calculated and posted per-transaction (Stage 13.10/17.5's
// PostSalesGSTBooking) - report-only (Stage 20.29), explicitly not
// e-filing/IRN (that's Stage 20.30/20.31, blocked on real GSP credentials).
// Derived entirely from gl_postings: TaxableValue is account 4100's net
// balance in the window (Sales Revenue net of the tax portion
// PostSalesGSTBooking moves back out of it), and the three tax accounts are
// each account's net credit balance in the same window.
//
// Stage 26.6.11 added the three non-taxable buckets, read from the revenue
// accounts PostExemptSalesReclass moves that turnover into. They are what
// GSTR-1's nil/exempt/non-GST table and GSTR-3B 3.1(b)/3.1(c) need, and their
// existence is also what keeps TaxableValue honest: before this, exempt
// turnover stayed in 4100 and was reported as taxable.
type GSTReturnSummary struct {
	StartDate         string  `json:"start_date"`
	EndDate           string  `json:"end_date"`
	TaxableValue      float64 `json:"taxable_value"`
	OutputCGST        float64 `json:"output_cgst"`
	OutputSGST        float64 `json:"output_sgst"`
	OutputIGST        float64 `json:"output_igst"`
	TotalTaxLiability float64 `json:"total_tax_liability"`
	ExemptValue       float64 `json:"exempt_value"`
	NilRatedValue     float64 `json:"nil_rated_value"`
	ZeroRatedValue    float64 `json:"zero_rated_value"`
	NonTaxableValue   float64 `json:"non_taxable_value"`
	TransactionCount  int     `json:"transaction_count"`
	// InputTaxCredit is the GST paid on purchases and expenses in the period
	// (net debit of 1500 GST Input Credit - supplier bills since 2026-10-07,
	// expense claims since Stage 20), and NetTaxPayable what is left to pay
	// after setting it off. Negative means credit carried forward.
	InputTaxCredit float64 `json:"input_tax_credit"`
	NetTaxPayable  float64 `json:"net_tax_payable"`
}

// glAccountNetBalance returns rupees. gl_postings.debit/credit store paise
// (Stage 45); the SUM below is therefore paise too, converted at this
// function's boundary so every caller (GST return filing among them) keeps
// working in rupees exactly as before.
func glAccountNetBalance(schema, accountCode, startDate, endDate string) (net float64, err error) {
	var netPaise int64
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT COALESCE(SUM(credit), 0) - COALESCE(SUM(debit), 0) FROM %s.gl_postings
		WHERE account_code = $1 AND created_at >= public.erp_day_start($2::date) AND created_at < public.erp_day_start($3::date + 1)`, schema),
		accountCode, startDate, endDate).Scan(&netPaise)
	return PaiseToRupees(netPaise), err
}

// GetGSTReturnSummary aggregates output-tax liability for [startDate, endDate]
// (inclusive, "YYYY-MM-DD").
func GetGSTReturnSummary(tenantID, startDate, endDate string) (*GSTReturnSummary, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	if startDate == "" || endDate == "" {
		return nil, fmt.Errorf("start_date and end_date are required")
	}

	taxableValue, err := glAccountNetBalance(schema, "4100", startDate, endDate)
	if err != nil {
		return nil, err
	}
	cgst, err := glAccountNetBalance(schema, "2200", startDate, endDate)
	if err != nil {
		return nil, err
	}
	sgst, err := glAccountNetBalance(schema, "2201", startDate, endDate)
	if err != nil {
		return nil, err
	}
	igst, err := glAccountNetBalance(schema, "2202", startDate, endDate)
	if err != nil {
		return nil, err
	}

	// Stage 26.6.11: the three non-taxable revenue accounts, read exactly the
	// same way as the tax accounts above. A tenant that has never sold an
	// exempt item simply has no postings to them and gets three zeroes.
	exemptValue, err := glAccountNetBalance(schema, "4110", startDate, endDate)
	if err != nil {
		return nil, err
	}
	nilRatedValue, err := glAccountNetBalance(schema, "4111", startDate, endDate)
	if err != nil {
		return nil, err
	}
	zeroRatedValue, err := glAccountNetBalance(schema, "4112", startDate, endDate)
	if err != nil {
		return nil, err
	}
	// 1500 is an asset: its net is debit-minus-credit, the negative of
	// glAccountNetBalance's credit-minus-debit.
	itcNet, err := glAccountNetBalance(schema, "1500", startDate, endDate)
	if err != nil {
		return nil, err
	}
	inputTaxCredit := 0.0
	if itcNet != 0 {
		inputTaxCredit = -itcNet // never a JSON "-0" when there is no credit
	}

	// Counted on 4100 rather than the exempt accounts too: every sale credits
	// 4100 (PostSalesFinanceBooking books full revenue there before anything
	// is reclassified out of it), so this stays the count of sales in the
	// window and does not double-count a mixed cart that touched both.
	var txnCount int
	if err := db.DB.QueryRow(fmt.Sprintf(`
		SELECT COUNT(DISTINCT document_id) FROM %s.gl_postings
		WHERE account_code = '4100' AND created_at >= public.erp_day_start($1::date) AND created_at < public.erp_day_start($2::date + 1)`, schema),
		startDate, endDate).Scan(&txnCount); err != nil {
		return nil, err
	}

	return &GSTReturnSummary{
		StartDate: startDate, EndDate: endDate,
		TaxableValue: taxableValue, OutputCGST: cgst, OutputSGST: sgst, OutputIGST: igst,
		TotalTaxLiability: cgst + sgst + igst,
		ExemptValue:       exemptValue, NilRatedValue: nilRatedValue, ZeroRatedValue: zeroRatedValue,
		NonTaxableValue:  exemptValue + nilRatedValue + zeroRatedValue,
		TransactionCount: txnCount,
		InputTaxCredit:   inputTaxCredit,
		NetTaxPayable:    cgst + sgst + igst - inputTaxCredit,
	}, nil
}
