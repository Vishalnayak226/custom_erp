package engines

import (
	"encoding/json"
	"testing"
	"wholeops_erp/db"
)

func TestVendorInvoice3WayMatchAndPayment(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}

	const sku = "TEST-VI-SKU"
	const poID = "TEST-VI-PO"
	const grnID = "TEST-VI-GRN"

	cleanup := func() {
		db.DB.Exec("DELETE FROM " + schema + ".documents WHERE id LIKE 'TEST-VI-%'")
		db.DB.Exec("DELETE FROM " + schema + ".gl_postings WHERE document_type = 'VendorInvoice' AND document_id LIKE 'TEST-VI-%'")
	}
	cleanup()
	defer cleanup()

	seedPOAndGRN := func(poAmount float64, grnQty int) {
		poItems, _ := json.Marshal([]map[string]interface{}{{"sku": sku, "qty": 10, "rate": poAmount / 10}})
		poData := map[string]interface{}{"id": poID, "code": poID, "total_amount": poAmount, "items": string(poItems), "status": "Approved"}
		poBytes, _ := json.Marshal(poData)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, 'PurchaseOrder', $2, 'Approved', 'system')", poID, poBytes); err != nil {
			t.Fatalf("seed PO: %v", err)
		}
		grnItems, _ := json.Marshal([]map[string]interface{}{{"sku": sku, "qty": grnQty}})
		grnData := map[string]interface{}{"id": grnID, "code": grnID, "po_id": poID, "received_items": string(grnItems), "status": "Received"}
		grnBytes, _ := json.Marshal(grnData)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, 'GRN', $2, 'Received', 'system')", grnID, grnBytes); err != nil {
			t.Fatalf("seed GRN: %v", err)
		}
	}

	seedInvoice := func(id string, amount float64, vendor string, invoiceNumber string, fy string) {
		data := map[string]interface{}{
			"id": id, "invoice_number": invoiceNumber, "vendor_id": vendor, "po_id": poID, "grn_id": grnID,
			"invoice_amount": amount, "financial_year": fy, "status": "Draft",
		}
		bytes, _ := json.Marshal(data)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, 'VendorInvoice', $2, 'Draft', 'system')", id, bytes); err != nil {
			t.Fatalf("seed invoice %s: %v", id, err)
		}
	}

	t.Run("a matching trio (PO=GRN=Invoice) matches within tolerance", func(t *testing.T) {
		cleanup()
		seedPOAndGRN(1000, 10)
		seedInvoice("TEST-VI-INV1", 1000, "VEND01", "INV-001", "TEST-FY")

		matched, err := Match3Way(tenantID, poID, grnID, "TEST-VI-INV1", 2.0)
		if err != nil {
			t.Fatalf("Match3Way: %v", err)
		}
		if !matched {
			t.Fatalf("expected a match for an exact trio")
		}
		var status string
		db.DB.QueryRow("SELECT status FROM " + schema + ".documents WHERE id='TEST-VI-INV1'").Scan(&status)
		if status != "Matched" {
			t.Fatalf("expected status Matched, got %s", status)
		}
	})

	t.Run("a mismatched invoice amount holds for review", func(t *testing.T) {
		cleanup()
		seedPOAndGRN(1000, 10)
		seedInvoice("TEST-VI-INV2", 1500, "VEND01", "INV-002", "TEST-FY")

		matched, err := Match3Way(tenantID, poID, grnID, "TEST-VI-INV2", 2.0)
		if err != nil {
			t.Fatalf("Match3Way: %v", err)
		}
		if matched {
			t.Fatalf("expected a mismatch for a 50%% over-billed invoice")
		}
		var status string
		db.DB.QueryRow("SELECT status FROM " + schema + ".documents WHERE id='TEST-VI-INV2'").Scan(&status)
		if status != "MismatchHold" {
			t.Fatalf("expected status MismatchHold, got %s", status)
		}
	})

	t.Run("a short-received GRN also causes a mismatch even if invoice equals PO", func(t *testing.T) {
		cleanup()
		seedPOAndGRN(1000, 5) // only half received
		seedInvoice("TEST-VI-INV3", 1000, "VEND01", "INV-003", "TEST-FY")

		matched, err := Match3Way(tenantID, poID, grnID, "TEST-VI-INV3", 2.0)
		if err != nil {
			t.Fatalf("Match3Way: %v", err)
		}
		if matched {
			t.Fatalf("expected a mismatch when GRN received value is half the invoice amount")
		}
	})

	t.Run("Matched invoice can be paid and posts a balanced GL entry", func(t *testing.T) {
		cleanup()
		seedPOAndGRN(1000, 10)
		seedInvoice("TEST-VI-INV4", 1000, "VEND01", "INV-004", "TEST-FY")
		if _, err := Match3Way(tenantID, poID, grnID, "TEST-VI-INV4", 2.0); err != nil {
			t.Fatalf("Match3Way: %v", err)
		}

		paid, pending, err := PayVendorInvoice(tenantID, "TEST-VI-INV4", "system", "HR/Admin", "")
		if err != nil {
			t.Fatalf("PayVendorInvoice: %v", err)
		}
		if pending {
			t.Fatalf("a Matched invoice should pay immediately, not route to approval")
		}
		if paid != 1000 {
			t.Fatalf("expected paid=1000, got %d", paid)
		}
		// gl_postings stores paise (Stage 45): a 1000-rupee settlement is
		// 100000 paise.
		var cash, suspense int64
		db.DB.QueryRow("SELECT COALESCE(SUM(debit),0) FROM " + schema + ".gl_postings WHERE document_id='TEST-VI-INV4' AND account_code='2100'").Scan(&suspense)
		db.DB.QueryRow("SELECT COALESCE(SUM(credit),0) FROM " + schema + ".gl_postings WHERE document_id='TEST-VI-INV4' AND account_code='1100'").Scan(&cash)
		if suspense != 100000 || cash != 100000 {
			t.Fatalf("expected balanced GL debit/credit of 100000 paise, got suspense_debit=%d cash_credit=%d", suspense, cash)
		}

		if _, _, err := PayVendorInvoice(tenantID, "TEST-VI-INV4", "system", "HR/Admin", ""); err == nil {
			t.Fatalf("expected a second payment attempt to be rejected")
		}
	})

	// 24.11: overriding a MismatchHold invoice no longer pays inline - it
	// routes through the same maker-checker approval engine PurchaseOrder
	// (Stage 13.8) already uses, and only actually pays once a *different*
	// user approves it via DecideApproval/FinalizeVendorInvoiceOverridePayment.
	t.Run("MismatchHold cannot be paid without an override reason; with one it routes to approval and pays once approved", func(t *testing.T) {
		cleanup()
		seedPOAndGRN(1000, 10)
		seedInvoice("TEST-VI-INV5", 1500, "VEND01", "INV-005", "TEST-FY")
		if _, err := Match3Way(tenantID, poID, grnID, "TEST-VI-INV5", 2.0); err != nil {
			t.Fatalf("Match3Way: %v", err)
		}

		if _, _, err := PayVendorInvoice(tenantID, "TEST-VI-INV5", "system", "Store Manager", ""); err == nil {
			t.Fatalf("expected payment without override to be rejected for a MismatchHold invoice")
		}

		// Real seeded user IDs (db/migrations/migration.sql) - documents.created_by has
		// a foreign key to tenant_default.users, and PayVendorInvoice's
		// override branch reassigns created_by to the requesting user (see
		// its own comment for why), so this must be a real user id, not an
		// arbitrary string.
		const makerID = "manager1" // Store Manager
		const checkerID = "admin"  // HR/Admin
		paid, pending, err := PayVendorInvoice(tenantID, "TEST-VI-INV5", makerID, "Store Manager", "Vendor confirmed price increase via email")
		if err != nil {
			t.Fatalf("expected an override submission to succeed: %v", err)
		}
		if !pending || paid != 0 {
			t.Fatalf("expected the override to be claimed for approval (paid=0, pending=true), got paid=%d pending=%v", paid, pending)
		}
		var status string
		db.DB.QueryRow("SELECT status FROM " + schema + ".documents WHERE id='TEST-VI-INV5'").Scan(&status)
		if status != "Pending Approval" {
			t.Fatalf("expected status Pending Approval after override submission, got %s", status)
		}

		// Same maker cannot approve their own override (maker-checker), a
		// different HR/Admin checker can, and only then does the payment
		// actually post.
		withSelfApproval(t, tenantID, SelfApprovalNobody) // Stage 92: the submitter may not decide
		if err := DecideApproval(tenantID, "VendorInvoice", "TEST-VI-INV5", makerID, "HR/Admin", "HO", "Approved", ""); err == nil {
			t.Fatalf("expected the maker to be blocked from approving their own override")
		}
		if err := DecideApproval(tenantID, "VendorInvoice", "TEST-VI-INV5", checkerID, "HR/Admin", "HO", "Approved", "looks legitimate"); err != nil {
			t.Fatalf("expected a different HR/Admin checker to approve: %v", err)
		}
		finalPaid, err := FinalizeVendorInvoiceOverridePayment(tenantID, "TEST-VI-INV5", checkerID)
		if err != nil {
			t.Fatalf("FinalizeVendorInvoiceOverridePayment: %v", err)
		}
		if finalPaid != 1500 {
			t.Fatalf("expected finalized payment of 1500, got %d", finalPaid)
		}
		db.DB.QueryRow("SELECT status FROM " + schema + ".documents WHERE id='TEST-VI-INV5'").Scan(&status)
		if status != "Paid" {
			t.Fatalf("expected status Paid after finalization, got %s", status)
		}
	})

	// FA-20261005-01: the audit's own fixture. PO 100 @ 10 + 18% GST
	// (total_amount 1000, grand_total 1180); GRN received 80, accepted 75.
	// The supplier's correct bill is 75 x 10 x 1.18 = 885 - it used to be
	// held because it was compared with the whole PO and with an untaxed GRN.
	seedTaxedPOAndPartialGRN := func() {
		poItems, _ := json.Marshal([]map[string]interface{}{{"sku": sku, "qty": 100, "rate": 10}})
		poBytes, _ := json.Marshal(map[string]interface{}{"id": poID, "code": poID, "total_amount": 1000, "grand_total": 1180, "items": string(poItems), "status": "Approved"})
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, 'PurchaseOrder', $2, 'Approved', 'system')", poID, poBytes); err != nil {
			t.Fatalf("seed PO: %v", err)
		}
		grnItems, _ := json.Marshal([]map[string]interface{}{{"sku": sku, "ordered_qty": 100, "qty": 80, "accepted_qty": 75, "rejected_qty": 5}})
		grnBytes, _ := json.Marshal(map[string]interface{}{"id": grnID, "code": grnID, "po_id": poID, "received_items": string(grnItems), "status": "Approved"})
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, 'GRN', $2, 'Approved', 'system')", grnID, grnBytes); err != nil {
			t.Fatalf("seed GRN: %v", err)
		}
	}

	t.Run("FA-01: a tax-inclusive bill for the accepted part of a partial receipt matches", func(t *testing.T) {
		cleanup()
		seedTaxedPOAndPartialGRN()
		seedInvoice("TEST-VI-INV7", 885, "VEND01", "INV-007", "TEST-FY")
		// No PO/GRN passed: the invoice's own references are used.
		m, err := MatchVendorInvoice(tenantID, "TEST-VI-INV7", "", "", 2.0)
		if err != nil {
			t.Fatalf("MatchVendorInvoice: %v", err)
		}
		if !m.Matched || m.Status != "Matched" {
			t.Fatalf("expected 885 to match 75 accepted x 10 x 1.18, got %s: %v", m.Status, m.Reasons)
		}
	})

	t.Run("FA-01: billing received-but-rejected goods holds, with a reason", func(t *testing.T) {
		cleanup()
		seedTaxedPOAndPartialGRN()
		seedInvoice("TEST-VI-INV8", 944, "VEND01", "INV-008", "TEST-FY") // 80 x 10 x 1.18
		m, err := MatchVendorInvoice(tenantID, "TEST-VI-INV8", "", "", 2.0)
		if err != nil {
			t.Fatalf("MatchVendorInvoice: %v", err)
		}
		if m.Matched || len(m.Reasons) == 0 {
			t.Fatalf("expected a hold with a reason for billing 5 rejected units, got matched=%v reasons=%v", m.Matched, m.Reasons)
		}
	})

	t.Run("FA-01: a second bill for the same GRN holds even at the right amount", func(t *testing.T) {
		cleanup()
		seedTaxedPOAndPartialGRN()
		seedInvoice("TEST-VI-INV9A", 885, "VEND01", "INV-009A", "TEST-FY")
		seedInvoice("TEST-VI-INV9B", 885, "VEND01", "INV-009B", "TEST-FY")
		if m, err := MatchVendorInvoice(tenantID, "TEST-VI-INV9A", "", "", 2.0); err != nil || !m.Matched {
			t.Fatalf("first bill should match: %v %v", err, m.Reasons)
		}
		m, err := MatchVendorInvoice(tenantID, "TEST-VI-INV9B", "", "", 2.0)
		if err != nil {
			t.Fatalf("MatchVendorInvoice: %v", err)
		}
		if m.Matched {
			t.Fatalf("expected the duplicate bill for the same goods to be held")
		}
	})

	glSum := func(doc, account, side string) int64 {
		var v int64
		db.DB.QueryRow("SELECT COALESCE(SUM("+side+"),0) FROM "+schema+".gl_postings WHERE document_id=$1 AND account_code=$2", doc, account).Scan(&v)
		return v
	}

	t.Run("ITC: paying a GST bill clears goods to 2100 and the GST to 1500 Input Credit", func(t *testing.T) {
		cleanup()
		seedTaxedPOAndPartialGRN()
		seedInvoice("TEST-VI-INV11", 885, "VEND01", "INV-011", "TEST-FY")
		m, err := MatchVendorInvoice(tenantID, "TEST-VI-INV11", "", "", 2.0)
		if err != nil || !m.Matched {
			t.Fatalf("match: %v %v", err, m.Reasons)
		}
		if _, _, err := PayVendorInvoice(tenantID, "TEST-VI-INV11", "system", "HR/Admin", ""); err != nil {
			t.Fatalf("pay: %v", err)
		}
		// 885 = 750 taxable + 135 GST (18%).
		if got := glSum("TEST-VI-INV11", "2100", "debit"); got != 75000 {
			t.Fatalf("2100 debit = %d paise, want 75000 (taxable value only)", got)
		}
		if got := glSum("TEST-VI-INV11", "1500", "debit"); got != 13500 {
			t.Fatalf("1500 GST Input Credit debit = %d paise, want 13500", got)
		}
		if got := glSum("TEST-VI-INV11", "1100", "credit"); got != 88500 {
			t.Fatalf("1100 cash credit = %d paise, want 88500 (the whole bill)", got)
		}
	})

	t.Run("ITC: TDS is deducted on the value excluding GST", func(t *testing.T) {
		cleanup()
		db.DB.Exec("DELETE FROM " + schema + ".documents WHERE id = 'TEST-VI-194C'")
		defer db.DB.Exec("DELETE FROM " + schema + ".documents WHERE id = 'TEST-VI-194C'")
		sec, _ := json.Marshal(map[string]interface{}{"section_code": "TEST-VI-194C", "rate_percent": 2, "threshold_amount": 0})
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ('TEST-VI-194C', 'TDSSection', $1, 'Active', 'system')", sec); err != nil {
			t.Fatalf("seed TDS section: %v", err)
		}
		seedTaxedPOAndPartialGRN()
		seedInvoice("TEST-VI-INV12", 885, "VEND01", "INV-012", "TEST-FY")
		if m, err := MatchVendorInvoice(tenantID, "TEST-VI-INV12", "", "", 2.0); err != nil || !m.Matched {
			t.Fatalf("match: %v", err)
		}
		net, tds, err := PayVendorInvoiceWithTDS(tenantID, "TEST-VI-INV12", "TEST-VI-194C", "system")
		if err != nil {
			t.Fatalf("pay with TDS: %v", err)
		}
		// 2% of 750 (not of 885) = 15; supplier receives 885 - 15 = 870.
		if tds != 15 || net != 870 {
			t.Fatalf("tds=%d net=%d, want tds=15 net=870", tds, net)
		}
		if got := glSum("TEST-VI-INV12", "1500", "debit"); got != 13500 {
			t.Fatalf("1500 debit = %d, want 13500", got)
		}
	})

	t.Run("FA-01: a PO/GRN that disagrees with the invoice's own is refused", func(t *testing.T) {
		cleanup()
		seedTaxedPOAndPartialGRN()
		seedInvoice("TEST-VI-INV10", 885, "VEND01", "INV-010", "TEST-FY")
		if _, err := MatchVendorInvoice(tenantID, "TEST-VI-INV10", "TEST-VI-OTHER-PO", "", 2.0); err == nil {
			t.Fatalf("expected a mismatched PO reference to be refused")
		}
	})

	t.Run("duplicate vendor+invoice_number+financial_year is rejected at the database level", func(t *testing.T) {
		cleanup()
		seedPOAndGRN(1000, 10)
		seedInvoice("TEST-VI-INV6A", 1000, "VEND01", "INV-DUP", "TEST-FY")
		data := map[string]interface{}{
			"id": "TEST-VI-INV6B", "invoice_number": "INV-DUP", "vendor_id": "VEND01", "po_id": poID, "grn_id": grnID,
			"invoice_amount": 999, "financial_year": "TEST-FY", "status": "Draft",
		}
		bytes, _ := json.Marshal(data)
		_, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, 'VendorInvoice', $2, 'Draft', 'system')", "TEST-VI-INV6B", bytes)
		if err == nil {
			t.Fatalf("expected duplicate vendor+invoice_number+financial_year to be rejected")
		}
	})
}
