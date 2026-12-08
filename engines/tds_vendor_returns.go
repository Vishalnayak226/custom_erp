package engines

// Item 340.8: TDS under the Income-tax Act 2025.
//
//   - Yearly thresholds. A TDS section can carry a yearly threshold as well as
//     the per-payment one. "Tax the whole year": once a vendor's payments in
//     the year cross it, this payment is taxed and the earlier untaxed ones
//     are caught up from it. "Tax only the excess" (purchase of goods): only
//     the part of the year above the threshold is taxed. No yearly threshold
//     keeps the old per-payment rule.
//   - The monthly due list: TDS deducted (vendor payments and posted
//     payslips, both credit 2300) against what was deposited, due on the 7th
//     of the next month and on 30 April for March.
//   - TDSDeposit: paying one month's TDS of one section to the government is
//     money leaving the bank, so it is approved (340.3); the challan is then
//     recorded, which posts Dr 2300 Cr the bank.
//   - Form 140 (was 26Q): the quarter's vendor deductions with PAN, payment
//     code and the challan that paid them, as a registered report.
//   - Form 131 (was 16A): each vendor's certificate for a quarter, downloaded
//     from TRACES and kept as a file on a TDSCertificate record.
//
// Out of scope, said so in the guide: the higher no-PAN rate (section 206AA
// of the old Act), interest and fees on a late deposit, and the return
// utility's own file format (the CA's utility imports the Form 140 export).

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
	"wholeops_erp/db"
)

const (
	tdsDepositDoctype     = "TDSDeposit"
	tdsCertificateDoctype = "TDSCertificate"
	tdsPayableAccount     = "2300"
	tdsSalarySection      = "SALARY"
	tdsBasisExcess        = "Tax only the excess"
)

var (
	tdsPANPattern = regexp.MustCompile(`^[A-Z]{5}[0-9]{4}[A-Z]$`)
	tdsBSRPattern = regexp.MustCompile(`^[0-9]{7}$`)
	tdsMonthRe    = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)
	tdsFinYearRe  = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}$`)
)

func init() {
	// One deposit is checked against the month's open amount at a time.
	RegisterApprovalSubmitLock(tdsDepositDoctype, func(string, string, map[string]interface{}) string { return "tds-deposit" })
	RegisterApprovalSubmitCheck(tdsDepositDoctype, checkTDSDepositSubmit)
}

// tdsQuerier is a *sql.DB or a *sql.Tx.
type tdsQuerier interface {
	QueryRow(query string, args ...interface{}) *sql.Row
	Query(query string, args ...interface{}) (*sql.Rows, error)
}

type tdsSection struct {
	Code, PaymentCode, Basis string
	Rate, Threshold, Annual  float64
}

func loadTDSSections(q tdsQuerier, schema string) (map[string]tdsSection, error) {
	rows, err := q.Query(fmt.Sprintf(`SELECT id, data FROM %s.documents WHERE doctype = 'TDSSection' AND deleted_at IS NULL`, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]tdsSection{}
	for rows.Next() {
		var id string
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		var d map[string]interface{}
		if json.Unmarshal(raw, &d) != nil {
			continue
		}
		out[id] = tdsSection{Code: id, PaymentCode: strings.TrimSpace(strField(d, "payment_code")), Basis: strField(d, "annual_basis"),
			Rate: numFromInterface(d["rate_percent"]), Threshold: numFromInterface(d["threshold_amount"]), Annual: numFromInterface(d["annual_threshold"])}
	}
	return out, rows.Err()
}

func loadTDSSection(q tdsQuerier, schema, code string) (tdsSection, error) {
	var raw []byte
	err := q.QueryRow(fmt.Sprintf(`SELECT data FROM %s.documents WHERE doctype = 'TDSSection' AND id = $1 AND deleted_at IS NULL`, schema), code).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return tdsSection{}, paymentRunErr("FIN-1734", "TDS section %q is not set up", code)
	} else if err != nil {
		return tdsSection{}, err
	}
	var d map[string]interface{}
	if err := json.Unmarshal(raw, &d); err != nil {
		return tdsSection{}, fmt.Errorf("TDS section %s has corrupt stored data: %v", code, err)
	}
	return tdsSection{Code: code, PaymentCode: strings.TrimSpace(strField(d, "payment_code")), Basis: strField(d, "annual_basis"),
		Rate: numFromInterface(d["rate_percent"]), Threshold: numFromInterface(d["threshold_amount"]), Annual: numFromInterface(d["annual_threshold"])}, nil
}

// vendorPAN is the vendor's PAN, or the PAN inside its GSTIN (characters
// 3-12) when none is entered. source is "Vendor", "GSTIN" or "" (missing).
func vendorPAN(v map[string]interface{}) (pan, source string) {
	if p := strings.ToUpper(strings.TrimSpace(strField(v, "pan"))); tdsPANPattern.MatchString(p) {
		return p, "Vendor"
	}
	if g := strings.ToUpper(strings.TrimSpace(strField(v, "gstin"))); len(g) == 15 && tdsPANPattern.MatchString(g[2:12]) {
		return g[2:12], "GSTIN"
	}
	return "", ""
}

// TDSDeduction is one payment TDS was worked out on: a vendor bill paid with
// TDS, or a posted payslip (section SALARY).
type TDSDeduction struct {
	DocType     string  `json:"doctype"`
	DocID       string  `json:"doc_id"`
	PartyID     string  `json:"party_id"`
	PartyName   string  `json:"party_name"`
	PAN         string  `json:"pan"`
	PANSource   string  `json:"pan_source"`
	Section     string  `json:"section"`
	Base        float64 `json:"base"`
	Rate        float64 `json:"rate"`
	TDS         float64 `json:"tds"`
	CatchUpBase float64 `json:"catch_up_base,omitempty"`
	Date        string  `json:"date"`
}

type tdsVendorCache struct {
	q      tdsQuerier
	schema string
	seen   map[string]tdsVendorRef
}

type tdsVendorRef struct{ id, name, pan, panSource string }

func (c *tdsVendorCache) get(ref string) tdsVendorRef {
	if r, ok := c.seen[ref]; ok {
		return r
	}
	r := tdsVendorRef{id: ref, name: ref}
	if id, v, ok := findVendorRow(c.q, c.schema, ref); ok {
		r.id, r.name = id, firstNonEmpty(strField(v, "name"), id)
		r.pan, r.panSource = vendorPAN(v)
	}
	c.seen[ref] = r
	return r
}

// vendorTDSDeductions are the bills paid with TDS, under section (all when
// empty). A bill paid before 340.8 has no tds_base / tds_date stamped: its
// base is the bill less GST and its date the TDS payment's.
func vendorTDSDeductions(q tdsQuerier, schema, section string, sections map[string]tdsSection) ([]TDSDeduction, error) {
	query := fmt.Sprintf(`SELECT id, data, public.erp_local_date(updated_at)::text FROM %s.documents
		WHERE doctype = 'VendorInvoice' AND deleted_at IS NULL AND COALESCE(data->>'tds_section', '') <> ''
		  AND ($1 = '' OR data->>'tds_section' = $1)`, schema)
	rows, err := q.Query(query, section)
	if err != nil {
		return nil, err
	}
	type raw struct {
		id, updated string
		data        map[string]interface{}
	}
	var list []raw
	for rows.Next() {
		var r raw
		var b []byte
		if err := rows.Scan(&r.id, &b, &r.updated); err != nil {
			rows.Close()
			return nil, err
		}
		if json.Unmarshal(b, &r.data) == nil {
			list = append(list, r)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	vendors := &tdsVendorCache{q: q, schema: schema, seen: map[string]tdsVendorRef{}}
	out := make([]TDSDeduction, 0, len(list))
	for _, r := range list {
		d := r.data
		sec := strField(d, "tds_section")
		base := numFromInterface(d["tds_base"])
		if _, stamped := d["tds_base"]; !stamped {
			amount := numFromInterface(d["invoice_amount"])
			gst := numFromInterface(d["gst_amount"])
			if gst <= 0 || gst >= amount {
				gst = 0
			}
			if isExpenseBill(d) {
				gst = expenseBillGST(d, amount)
			}
			base = amount - gst
		}
		rate := numFromInterface(d["tds_rate"])
		if _, stamped := d["tds_rate"]; !stamped {
			rate = sections[sec].Rate
		}
		date := dateOnly(strField(d, "tds_date"))
		if date == "" {
			if entries, err := readSettlementEntries(d, "payments"); err == nil {
				for _, e := range entries {
					if e.Kind == settlementKindPaymentTDS {
						date = dateOnly(e.Date)
					}
				}
			}
		}
		date = firstNonEmpty(date, r.updated)
		v := vendors.get(firstNonEmpty(strField(d, "vendor_id"), strField(d, "vendor")))
		out = append(out, TDSDeduction{DocType: "VendorInvoice", DocID: r.id, PartyID: v.id, PartyName: v.name, PAN: v.pan, PANSource: v.panSource,
			Section: sec, Base: base, Rate: rate, TDS: numFromInterface(d["tds_amount"]), CatchUpBase: numFromInterface(d["tds_catch_up_base"]), Date: date})
	}
	return out, nil
}

// salaryTDSDeductions are posted payslips that withheld TDS, by pay month.
func salaryTDSDeductions(q tdsQuerier, schema string) ([]TDSDeduction, error) {
	rows, err := q.Query(fmt.Sprintf(`SELECT p.id, COALESCE(p.data->>'employee_id', ''), COALESCE(e.data->>'name', ''), COALESCE(e.data->>'pan', ''),
		COALESCE(p.data->>'period_to', ''), COALESCE((p.data->>'gross_pay')::numeric, 0)::float8, COALESCE((p.data->>'tds_deduction')::numeric, 0)::float8
		FROM %s.documents p LEFT JOIN %s.documents e ON e.doctype = 'Employee' AND e.id = p.data->>'employee_id'
		WHERE p.doctype = 'Payslip' AND p.status = 'Posted' AND p.deleted_at IS NULL
		  AND COALESCE(p.data->>'tds_deduction', '') ~ '^[0-9.]+$' AND (p.data->>'tds_deduction')::numeric > 0`, schema, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TDSDeduction
	for rows.Next() {
		var d TDSDeduction
		if err := rows.Scan(&d.DocID, &d.PartyID, &d.PartyName, &d.PAN, &d.Date, &d.Base, &d.TDS); err != nil {
			return nil, err
		}
		d.DocType, d.Section, d.Date = "Payslip", tdsSalarySection, dateOnly(d.Date)
		out = append(out, d)
	}
	return out, rows.Err()
}

// TDSWorking is how one payment's TDS was worked out.
type TDSWorking struct {
	Base        float64 `json:"base"`
	Rate        float64 `json:"rate"`
	TDS         float64 `json:"tds"`
	CatchUpBase float64 `json:"catch_up_base,omitempty"`
	YearBefore  float64 `json:"year_before"`
}

// tdsForPaymentTx works out the TDS on a payment of base (without GST) to the
// vendor of billID under section, dated date. It holds the vendor-and-section
// lock for the rest of tx, so two payments to one vendor at the same moment
// see each other's year.
func tdsForPaymentTx(tx *sql.Tx, schema, tenantID, section, vendorRef, billID string, base float64, date string) (TDSWorking, error) {
	sec, err := loadTDSSection(tx, schema, section)
	if err != nil {
		return TDSWorking{}, err
	}
	w := TDSWorking{Base: base, Rate: sec.Rate}
	if base <= 0 {
		return w, nil
	}
	if sec.Annual <= 0 {
		if base >= sec.Threshold {
			w.TDS = math.Round(base * sec.Rate / 100)
		}
		return w, nil
	}
	vendor := (&tdsVendorCache{q: tx, schema: schema, seen: map[string]tdsVendorRef{}}).get(vendorRef).id
	if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtext($1))`, tenantID+":tds:"+section+":"+vendor); err != nil {
		return w, err
	}
	prior, err := vendorTDSDeductions(tx, schema, section, map[string]tdsSection{section: sec})
	if err != nil {
		return w, err
	}
	fy := financialYear(date)
	var untaxed float64
	for _, d := range prior {
		if d.DocID == billID || d.PartyID != vendor || financialYear(d.Date) != fy {
			continue
		}
		w.YearBefore += d.Base
		if d.TDS <= 0 {
			untaxed += d.Base
		}
		untaxed -= d.CatchUpBase
	}
	after := w.YearBefore + base
	if sec.Basis == tdsBasisExcess {
		if taxable := after - math.Max(w.YearBefore, sec.Annual); taxable > 0 {
			w.TDS = math.Round(taxable * sec.Rate / 100)
		}
		return w, nil
	}
	if after < sec.Annual && (sec.Threshold <= 0 || base < sec.Threshold) {
		return w, nil
	}
	tds := base * sec.Rate / 100
	if after >= sec.Annual && untaxed > 0 && sec.Rate > 0 {
		// The earlier payments of the year are taxed now, from this payment,
		// which cannot give more than itself.
		catch := untaxed * sec.Rate / 100
		if tds+catch > base {
			catch = math.Max(base-tds, 0)
		}
		w.CatchUpBase = math.Round(catch*100/sec.Rate*100) / 100
		tds += catch
	}
	w.TDS = math.Round(tds)
	return w, nil
}

// stampTDSWorking records on the bill what its TDS was worked out on, which
// the year's later payments and Form 140 read.
func stampTDSWorking(data map[string]interface{}, w TDSWorking, date string) {
	data["tds_base"] = math.Round(w.Base*100) / 100
	data["tds_rate"] = w.Rate
	data["tds_date"] = date
	if w.CatchUpBase > 0 {
		data["tds_catch_up_base"] = w.CatchUpBase
	}
}

// ---- The monthly due list and deposits -------------------------------------

// TDSDepositRef is one deposit against a month and section.
type TDSDepositRef struct {
	ID          string  `json:"id"`
	Status      string  `json:"status"`
	Amount      float64 `json:"amount"`
	BankAccount string  `json:"bank_account"`
	ChallanNo   string  `json:"challan_no,omitempty"`
	BSRCode     string  `json:"bsr_code,omitempty"`
	DepositDate string  `json:"deposit_date,omitempty"`
	month       string
	section     string
}

// TDSDueRow is one month's TDS of one section.
type TDSDueRow struct {
	Month       string          `json:"month"`
	Section     string          `json:"section"`
	PaymentCode string          `json:"payment_code"`
	Deducted    float64         `json:"deducted"`
	Deposited   float64         `json:"deposited"`
	InApproval  float64         `json:"in_approval"`
	Open        float64         `json:"open"`
	DueDate     string          `json:"due_date"`
	Overdue     bool            `json:"overdue"`
	Deposits    []TDSDepositRef `json:"deposits"`
}

// tdsDueDate is the 7th of the next month; March's TDS is due on 30 April.
func tdsDueDate(month string) string {
	t, err := time.Parse("2006-01", month)
	if err != nil {
		return ""
	}
	if t.Month() == time.March {
		return fmt.Sprintf("%d-04-30", t.Year())
	}
	n := t.AddDate(0, 1, 0)
	return fmt.Sprintf("%d-%02d-07", n.Year(), int(n.Month()))
}

// tdsDeposits are the deposits on file. One counts as Deposited only when its
// challan posting is in the ledger: a record typed in elsewhere pays nothing.
func tdsDeposits(q tdsQuerier, schema string) ([]TDSDepositRef, error) {
	rows, err := q.Query(fmt.Sprintf(`SELECT d.id, d.status, d.data,
		EXISTS (SELECT 1 FROM %s.gl_postings g WHERE g.idempotency_key = 'TDSDeposit:' || d.id || ':DEPOSIT')
		FROM %s.documents d WHERE d.doctype = 'TDSDeposit' AND d.deleted_at IS NULL`, schema, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TDSDepositRef
	for rows.Next() {
		var r TDSDepositRef
		var raw []byte
		var posted bool
		if err := rows.Scan(&r.ID, &r.Status, &raw, &posted); err != nil {
			return nil, err
		}
		var d map[string]interface{}
		if json.Unmarshal(raw, &d) != nil {
			continue
		}
		if r.Status == "Deposited" && !posted {
			continue
		}
		r.Amount = numFromInterface(d["amount"])
		r.BankAccount, r.ChallanNo, r.BSRCode, r.DepositDate = strField(d, "bank_account"), strField(d, "challan_no"), strField(d, "bsr_code"), strField(d, "deposit_date")
		r.month, r.section = strField(d, "month"), strField(d, "section")
		out = append(out, r)
	}
	return out, rows.Err()
}

func tdsAllDeductions(q tdsQuerier, schema string) ([]TDSDeduction, map[string]tdsSection, error) {
	sections, err := loadTDSSections(q, schema)
	if err != nil {
		return nil, nil, err
	}
	vendor, err := vendorTDSDeductions(q, schema, "", sections)
	if err != nil {
		return nil, nil, err
	}
	salary, err := salaryTDSDeductions(q, schema)
	if err != nil {
		return nil, nil, err
	}
	return append(vendor, salary...), sections, nil
}

func tdsDueRows(q tdsQuerier, schema, finYear, today string) ([]TDSDueRow, error) {
	deductions, sections, err := tdsAllDeductions(q, schema)
	if err != nil {
		return nil, err
	}
	deposits, err := tdsDeposits(q, schema)
	if err != nil {
		return nil, err
	}
	byKey := map[string]*TDSDueRow{}
	row := func(month, section string) *TDSDueRow {
		k := month + "|" + section
		if r, ok := byKey[k]; ok {
			return r
		}
		r := &TDSDueRow{Month: month, Section: section, PaymentCode: sections[section].PaymentCode, DueDate: tdsDueDate(month), Deposits: []TDSDepositRef{}}
		byKey[k] = r
		return r
	}
	for _, d := range deductions {
		if d.TDS <= 0 || len(d.Date) < 7 || (finYear != "" && financialYear(d.Date) != finYear) {
			continue
		}
		row(d.Date[:7], d.Section).Deducted += d.TDS
	}
	for _, dep := range deposits {
		if !tdsMonthRe.MatchString(dep.month) || (finYear != "" && financialYear(dep.month+"-01") != finYear) {
			continue
		}
		r := row(dep.month, dep.section)
		switch dep.Status {
		case "Deposited":
			r.Deposited += dep.Amount
		case "Pending Approval", "Approved":
			r.InApproval += dep.Amount
		}
		r.Deposits = append(r.Deposits, dep)
	}
	out := make([]TDSDueRow, 0, len(byKey))
	for _, r := range byKey {
		r.Deducted, r.Deposited, r.InApproval = round2(r.Deducted), round2(r.Deposited), round2(r.InApproval)
		r.Open = round2(r.Deducted - r.Deposited - r.InApproval)
		r.Overdue = r.Open > 0 && r.DueDate != "" && today > r.DueDate
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Month != out[j].Month {
			return out[i].Month < out[j].Month
		}
		return out[i].Section < out[j].Section
	})
	return out, nil
}

// TDSDueList is the year's TDS by month and section: deducted, deposited,
// waiting for approval, and what is still to pay (finYear "" = this year).
func TDSDueList(tenantID, finYear string) ([]TDSDueRow, error) {
	if finYear == "" {
		finYear = financialYear(BusinessToday())
	}
	if !tdsFinYearRe.MatchString(finYear) {
		return nil, paymentRunErr("FIN-1738", "financial year must look like 2026-27")
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	return tdsDueRows(db.DB, schema, finYear, BusinessToday())
}

func tdsOpenFor(q tdsQuerier, schema, month, section string) (float64, error) {
	rows, err := tdsDueRows(q, schema, financialYear(month+"-01"), BusinessToday())
	if err != nil {
		return 0, err
	}
	for _, r := range rows {
		if r.Month == month && r.Section == section {
			return r.Open, nil
		}
	}
	return 0, nil
}

// CreateTDSDeposit drafts the deposit of what is still open for a month and
// section, from bankAccount. It is then sent for approval.
func CreateTDSDeposit(tenantID, month, section, bankAccount, userID string) (string, float64, error) {
	if !tdsMonthRe.MatchString(month) {
		return "", 0, paymentRunErr("FIN-1735", "month must look like 2026-04")
	}
	if strings.TrimSpace(bankAccount) == "" {
		return "", 0, paymentRunErr("FIN-1735", "choose the bank account the TDS is paid from")
	}
	if _, err := bankAccountGLCode(tenantID, bankAccount); err != nil {
		return "", 0, err
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", 0, err
	}
	open, err := tdsOpenFor(db.DB, schema, month, section)
	if err != nil {
		return "", 0, err
	}
	if open <= 0 {
		return "", 0, paymentRunErr("FIN-1735", "no TDS of section %s is left to deposit for %s", section, month)
	}
	id := NewDocID("TDSD")
	data := map[string]interface{}{"id": id, "code": id, "month": month, "section": section, "amount": open,
		"bank_account": bankAccount, "status": "Draft"}
	b, err := json.Marshal(data)
	if err != nil {
		return "", 0, err
	}
	if _, err := db.DB.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, 'TDSDeposit', $2, 'Draft', $3)`, schema), id, b, userID); err != nil {
		return "", 0, err
	}
	LogAuditEvent(tenantID, userID, "CREATE_TDS_DEPOSIT", "SUCCESS", fmt.Sprintf("Drafted TDS deposit %s: section %s, %s, %.2f", id, section, month, open))
	return id, open, nil
}

// checkTDSDepositSubmit: a deposit goes for approval only for what is still
// open (deposits already waiting count against it) and from a bank account
// that posts to the ledger.
func checkTDSDepositSubmit(tenantID, docID string, data map[string]interface{}) error {
	month, section := strField(data, "month"), strField(data, "section")
	amount := numFromInterface(data["amount"])
	if !tdsMonthRe.MatchString(month) || section == "" || amount <= 0 {
		return paymentRunErr("FIN-1735", "TDS deposit %s needs a month, a section and an amount", docID)
	}
	if _, err := bankAccountGLCode(tenantID, strField(data, "bank_account")); err != nil {
		return err
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	open, err := tdsOpenFor(db.DB, schema, month, section)
	if err != nil {
		return err
	}
	if amount > open+0.005 {
		return paymentRunErr("FIN-1735", "TDS deposit %s is %.2f but only %.2f of section %s is open for %s", docID, amount, math.Max(open, 0), section, month)
	}
	return nil
}

// RecordTDSChallan records the challan of an approved deposit and posts it:
// Dr 2300 TDS payable, Cr the bank. The same challan again changes nothing.
func RecordTDSChallan(tenantID, depositID, challanNo, bsrCode, date, userID string) error {
	challanNo, bsrCode, date = strings.TrimSpace(challanNo), strings.TrimSpace(bsrCode), strings.TrimSpace(date)
	if challanNo == "" || len(challanNo) > 20 {
		return paymentRunErr("FIN-1737", "enter the challan number")
	}
	if !tdsBSRPattern.MatchString(bsrCode) {
		return paymentRunErr("FIN-1737", "the BSR code is the bank branch's 7 digits")
	}
	if _, err := time.Parse("2006-01-02", date); err != nil || date > BusinessToday() {
		return paymentRunErr("FIN-1737", "enter the date the bank took the deposit (not a future date)")
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := db.SetSearchPath(tx, schema); err != nil {
		return err
	}
	var raw []byte
	var status string
	err = tx.QueryRow(fmt.Sprintf(`SELECT data, status FROM %s.documents WHERE doctype = 'TDSDeposit' AND id = $1 AND deleted_at IS NULL FOR UPDATE`, schema), depositID).Scan(&raw, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return paymentRunErr("FIN-1736", "TDS deposit %s was not found", depositID)
	} else if err != nil {
		return err
	}
	var data map[string]interface{}
	if err := json.Unmarshal(raw, &data); err != nil {
		return fmt.Errorf("TDS deposit %s has corrupt stored data: %v", depositID, err)
	}
	key := "TDSDeposit:" + depositID + ":DEPOSIT"
	if status == "Deposited" {
		if strField(data, "challan_no") == challanNo && strField(data, "bsr_code") == bsrCode {
			return nil
		}
		return paymentRunErr("FIN-1736", "TDS deposit %s is already recorded under challan %s", depositID, strField(data, "challan_no"))
	}
	if status != "Approved" {
		return paymentRunErr("FIN-1736", "TDS deposit %s is %s - the challan is recorded once it is approved", depositID, status)
	}
	amount := RupeesToPaise(numFromInterface(data["amount"]))
	if amount <= 0 {
		return paymentRunErr("FIN-1735", "TDS deposit %s has no amount", depositID)
	}
	bankGL, err := bankAccountGLCode(tenantID, strField(data, "bank_account"))
	if err != nil {
		return err
	}
	if err := PostDoubleEntryTx(tx, tenantID, schema, tdsDepositDoctype, depositID,
		map[string]int64{tdsPayableAccount: amount}, map[string]int64{bankGL: amount}, date, key); err != nil {
		return fmt.Errorf("GL posting failed, deposit not recorded: %v", err)
	}
	data["challan_no"], data["bsr_code"], data["deposit_date"] = challanNo, bsrCode, date
	data["status"], data["posting_key"] = "Deposited", key
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = $1, status = 'Deposited', updated_at = CURRENT_TIMESTAMP WHERE doctype = 'TDSDeposit' AND id = $2`, schema), b, depositID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	LogAuditEvent(tenantID, userID, "RECORD_TDS_CHALLAN", "SUCCESS", fmt.Sprintf("TDS deposit %s paid under challan %s (BSR %s) on %s", depositID, challanNo, bsrCode, date))
	return nil
}

// ---- Form 140 and Form 131 --------------------------------------------------

// tdsQuarterRange is the first and last day of a quarter of a financial year.
func tdsQuarterRange(finYear, quarter string) (string, string, error) {
	var sy int
	if !tdsFinYearRe.MatchString(finYear) {
		return "", "", paymentRunErr("FIN-1738", "financial year must look like 2026-27")
	}
	fmt.Sscanf(finYear, "%d-", &sy)
	switch quarter {
	case "Q1":
		return fmt.Sprintf("%d-04-01", sy), fmt.Sprintf("%d-06-30", sy), nil
	case "Q2":
		return fmt.Sprintf("%d-07-01", sy), fmt.Sprintf("%d-09-30", sy), nil
	case "Q3":
		return fmt.Sprintf("%d-10-01", sy), fmt.Sprintf("%d-12-31", sy), nil
	case "Q4":
		return fmt.Sprintf("%d-01-01", sy+1), fmt.Sprintf("%d-03-31", sy+1), nil
	}
	return "", "", paymentRunErr("FIN-1738", "quarter must be Q1, Q2, Q3 or Q4")
}

// Form140Rows are the quarter's vendor deductions, each with the challan
// that paid its month and section (blank until it is deposited).
func Form140Rows(tenantID, finYear, quarter string) ([]map[string]interface{}, error) {
	from, to, err := tdsQuarterRange(finYear, quarter)
	if err != nil {
		return nil, err
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	sections, err := loadTDSSections(db.DB, schema)
	if err != nil {
		return nil, err
	}
	deductions, err := vendorTDSDeductions(db.DB, schema, "", sections)
	if err != nil {
		return nil, err
	}
	deposits, err := tdsDeposits(db.DB, schema)
	if err != nil {
		return nil, err
	}
	paid := map[string][]TDSDepositRef{}
	for _, d := range deposits {
		if d.Status == "Deposited" {
			paid[d.month+"|"+d.section] = append(paid[d.month+"|"+d.section], d)
		}
	}
	sort.Slice(deductions, func(i, j int) bool {
		if deductions[i].Section != deductions[j].Section {
			return deductions[i].Section < deductions[j].Section
		}
		if deductions[i].PartyName != deductions[j].PartyName {
			return deductions[i].PartyName < deductions[j].PartyName
		}
		return deductions[i].Date < deductions[j].Date
	})
	out := []map[string]interface{}{}
	for _, d := range deductions {
		if d.Date < from || d.Date > to || d.Base <= 0 {
			continue
		}
		panNote := ""
		switch d.PANSource {
		case "GSTIN":
			panNote = "From GSTIN"
		case "":
			panNote = "Missing"
		}
		var challan, bsr, cdate []string
		for _, dep := range paid[d.Date[:7]+"|"+d.Section] {
			challan, bsr, cdate = append(challan, dep.ChallanNo), append(bsr, dep.BSRCode), append(cdate, dep.DepositDate)
		}
		out = append(out, map[string]interface{}{
			"section": d.Section, "payment_code": sections[d.Section].PaymentCode,
			"vendor_id": d.PartyID, "vendor_name": d.PartyName, "pan": d.PAN, "pan_note": panNote,
			"bill_id": d.DocID, "bill_id_doctype": "VendorInvoice", "bill_id_id": d.DocID,
			"date": d.Date, "amount": d.Base, "rate": d.Rate, "tds": d.TDS,
			"challan_no": strings.Join(challan, "; "), "bsr_code": strings.Join(bsr, "; "), "challan_date": strings.Join(cdate, "; "),
		})
	}
	return out, nil
}

func init() {
	RegisterReport(ReportDefinition{
		ID: "tds-form-140", Label: "Form 140 (TDS on vendors)", Category: "Finance", StoreKey: "-",
		Columns: []ReportColumn{
			{Key: "section", Label: "Section"}, {Key: "payment_code", Label: "Payment code"},
			{Key: "vendor_id", Label: "Vendor"}, {Key: "vendor_name", Label: "Vendor name"},
			{Key: "pan", Label: "PAN", Sensitive: true, FinanceSees: true}, {Key: "pan_note", Label: "PAN note"},
			{Key: "bill_id", Label: "Bill", Type: "doclink"}, {Key: "date", Label: "Paid on"},
			{Key: "amount", Label: "Amount paid", Total: true}, {Key: "rate", Label: "Rate %"}, {Key: "tds", Label: "TDS", Total: true},
			{Key: "challan_no", Label: "Challan"}, {Key: "bsr_code", Label: "BSR code"}, {Key: "challan_date", Label: "Challan date"},
		},
		Params: []ReportParam{
			{Key: "fin_year", Label: "Financial year", Type: "text", Required: true},
			{Key: "quarter", Label: "Quarter", Type: "select", Options: "Q1,Q2,Q3,Q4", Required: true},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			return Form140Rows(tenantID, params["fin_year"], params["quarter"])
		},
	})
}

// TDSCertificateRow is one vendor's Form 131 for a quarter: the TDS the
// quarter withheld and the certificate on file, if any.
type TDSCertificateRow struct {
	VendorID      string  `json:"vendor_id"`
	VendorName    string  `json:"vendor_name"`
	PAN           string  `json:"pan"`
	TDS           float64 `json:"tds"`
	CertificateID string  `json:"certificate_id,omitempty"`
	Status        string  `json:"status"`
}

// TDSCertificates lists every vendor with TDS in the quarter and its Form 131.
func TDSCertificates(tenantID, finYear, quarter string) ([]TDSCertificateRow, error) {
	from, to, err := tdsQuarterRange(finYear, quarter)
	if err != nil {
		return nil, err
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	deductions, err := vendorTDSDeductions(db.DB, schema, "", map[string]tdsSection{})
	if err != nil {
		return nil, err
	}
	byVendor := map[string]*TDSCertificateRow{}
	for _, d := range deductions {
		if d.Date < from || d.Date > to || d.TDS <= 0 {
			continue
		}
		r, ok := byVendor[d.PartyID]
		if !ok {
			r = &TDSCertificateRow{VendorID: d.PartyID, VendorName: d.PartyName, PAN: d.PAN, Status: "Not started"}
			byVendor[d.PartyID] = r
		}
		r.TDS = round2(r.TDS + d.TDS)
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id, status, COALESCE(data->>'vendor', '') FROM %s.documents
		WHERE doctype = 'TDSCertificate' AND deleted_at IS NULL AND data->>'fin_year' = $1 AND data->>'quarter' = $2`, schema), finYear, quarter)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, status, vendor string
		if err := rows.Scan(&id, &status, &vendor); err != nil {
			return nil, err
		}
		if r, ok := byVendor[vendor]; ok {
			r.CertificateID, r.Status = id, status
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]TDSCertificateRow, 0, len(byVendor))
	for _, r := range byVendor {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].VendorName < out[j].VendorName })
	return out, nil
}

// OpenTDSCertificate is the vendor's Form 131 record for the quarter, made
// (Waiting) the first time, so its PDF can be attached.
func OpenTDSCertificate(tenantID, vendorID, finYear, quarter, userID string) (string, error) {
	rows, err := TDSCertificates(tenantID, finYear, quarter)
	if err != nil {
		return "", err
	}
	for _, r := range rows {
		if r.VendorID != vendorID {
			continue
		}
		if r.CertificateID != "" {
			return r.CertificateID, nil
		}
		schema, err := db.GetTenantSchema(tenantID)
		if err != nil {
			return "", err
		}
		id := NewDocID("F131")
		b, err := json.Marshal(map[string]interface{}{"id": id, "code": id, "vendor": vendorID, "fin_year": finYear, "quarter": quarter,
			"tds_amount": r.TDS, "status": "Waiting"})
		if err != nil {
			return "", err
		}
		// One record per vendor and quarter, even when two people open it at once.
		res, err := db.DB.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by)
			SELECT $1, 'TDSCertificate', $2, 'Waiting', $3
			WHERE NOT EXISTS (SELECT 1 FROM %s.documents WHERE doctype = 'TDSCertificate' AND deleted_at IS NULL
			                  AND data->>'vendor' = $4 AND data->>'fin_year' = $5 AND data->>'quarter' = $6)`, schema, schema),
			id, b, userID, vendorID, finYear, quarter)
		if err != nil {
			return "", err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return OpenTDSCertificate(tenantID, vendorID, finYear, quarter, userID)
		}
		LogAuditEvent(tenantID, userID, "OPEN_TDS_CERTIFICATE", "SUCCESS", fmt.Sprintf("Form 131 %s for vendor %s, %s %s", id, vendorID, finYear, quarter))
		return id, nil
	}
	return "", paymentRunErr("FIN-1739", "vendor %s had no TDS in %s %s", vendorID, finYear, quarter)
}

// MarkTDSCertificateReceived marks a Form 131 received once its file is on it.
func MarkTDSCertificateReceived(tenantID, certificateID, userID string) error {
	data, status, err := fetchDocData(tenantID, tdsCertificateDoctype, certificateID)
	if err != nil || status == "" {
		return paymentRunErr("FIN-1739", "Form 131 record %s was not found", certificateID)
	}
	if status == "Received" {
		return nil
	}
	counts, err := CountAttachments(tenantID, tdsCertificateDoctype, []string{certificateID})
	if err != nil {
		return err
	}
	if counts[certificateID] == 0 {
		return paymentRunErr("FIN-1739", "attach the Form 131 PDF first")
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	data["status"] = "Received"
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = $1, status = 'Received', updated_at = CURRENT_TIMESTAMP
		WHERE doctype = 'TDSCertificate' AND id = $2`, schema), b, certificateID); err != nil {
		return err
	}
	LogAuditEvent(tenantID, userID, "TDS_CERTIFICATE_RECEIVED", "SUCCESS", fmt.Sprintf("Form 131 %s received", certificateID))
	return nil
}

// SalaryTDSFormName is the salary TDS return's name for a financial year:
// Form 138 from 2026-27 (Income-tax Act 2025), Form 24Q before.
func SalaryTDSFormName(finYear string) string {
	var sy int
	if _, err := fmt.Sscanf(finYear, "%d-", &sy); err == nil && sy >= 2026 {
		return "Form 138"
	}
	return "Form 24Q"
}
