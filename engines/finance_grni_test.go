package engines

import (
	"fmt"
	"testing"
	"wholeops_erp/db"
)

// 340.20: Goods Received Not Invoiced. A GRN credits 2120, the vendor bill
// clears it into 2100, and a GRN made before this sits in 2100 until the heal
// moves it. Each test uses its own item, GRN and bill in the shared database.

func (m *mc1481) grniKeys(like string) int {
	m.t.Helper()
	var n int
	q := `SELECT COUNT(DISTINCT idempotency_key) FROM ` + m.schema + `.gl_postings WHERE idempotency_key LIKE $1`
	if err := db.DB.QueryRow(q, like).Scan(&n); err != nil {
		m.t.Fatal(err)
	}
	return n
}

func (m *mc1481) wantGL(doc, account string, want int64) {
	m.t.Helper()
	if got := m.gl(doc, account); got != want {
		m.t.Errorf("%s %s: debit minus credit %d paise, want %d", doc, account, got, want)
	}
}

func (m *mc1481) match(bill, po, grn string, tol float64) {
	m.t.Helper()
	if res, err := MatchVendorInvoice(m.tenant, bill, po, grn, tol); err != nil || !res.Matched {
		m.t.Fatalf("match %s: %v %+v", bill, err, res)
	}
}

func (m *mc1481) setAmount(bill string, amount int) {
	m.t.Helper()
	if _, err := db.DB.Exec(fmt.Sprintf("UPDATE %s.documents SET data = jsonb_set(data, '{invoice_amount}', to_jsonb($2::int)) WHERE id = $1", m.schema), bill, amount); err != nil {
		m.t.Fatal(err)
	}
}

func TestGRNIReceiptCreditsGRNI(t *testing.T) {
	m := newMC1481(t)
	sku := m.item(nil)
	grn, _ := m.receive(sku, 10, 100)
	m.wantGL(grn, "1200", 100000)
	m.wantGL(grn, "2120", -100000)
	m.wantGL(grn, "2100", 0)
	m.wantBalanced(grn)
}

func TestGRNIFullBillClearsIntoPayables(t *testing.T) {
	m := newMC1481(t)
	sku := m.item(nil)
	grn, po := m.receive(sku, 10, 100)
	bill := m.bill(po, grn, 1000, nil)
	m.match(bill, po, grn, 2)
	m.wantGL(grn, "2120", 0)
	m.wantGL(grn, "2100", -100000)
	m.wantBalanced(grn)
	m.match(bill, po, grn, 2) // a second match posts nothing more
	m.wantGL(grn, "2100", -100000)
	m.mustPay(bill)
	m.wantCleared("2100", grn, bill)
	m.wantCleared("2120", grn, bill)
	if got := numFromInterface(m.billData(bill)["grni_cleared_paise"]); got != 100000 {
		t.Errorf("the bill keeps %v cleared, want 100000", got)
	}
}

func TestGRNIPartialBillsClearTheirOwnGoods(t *testing.T) {
	m := newMC1481(t)
	sku := m.item(nil)
	grn, po := m.receive(sku, 10, 100)
	a := m.bill(po, grn, 660, map[string]interface{}{"bill_lines": billLinesJSON(map[string]interface{}{"sku": sku, "qty": 6, "rate": 110})})
	m.match(a, po, grn, 25)
	m.wantGL(grn, "2120", -40000)
	m.wantGL(grn, "2100", -60000)
	b := m.bill(po, grn, 480, map[string]interface{}{"bill_lines": billLinesJSON(map[string]interface{}{"sku": sku, "qty": 4, "rate": 120})})
	m.match(b, po, grn, 25)
	m.wantGL(grn, "2120", 0)
	m.wantGL(grn, "2100", -100000)
	m.match(a, po, grn, 25) // a re-match of either moves nothing
	m.match(b, po, grn, 25)
	m.wantGL(grn, "2120", 0)
	m.wantGL(grn, "2100", -100000)
	m.mustPay(a)
	m.mustPay(b)
	m.wantCleared("2100", grn, a, b)
	m.wantCleared("2120", grn, a, b)
}

func TestGRNIPriceVarianceStaysInPayables(t *testing.T) {
	m := newMC1481(t)
	sku := m.item(nil)
	grn, po := m.receive(sku, 10, 100)
	bill := m.bill(po, grn, 1100, nil)
	m.match(bill, po, grn, 20)
	m.wantGL(grn, "2120", 0)
	m.wantGL(grn, "2100", -100000)
	m.wantGL(bill, "2100", -10000) // the variance, as before
	m.wantBalanced(bill)
	m.setAmount(bill, 1000) // corrected to the GRN's figure
	m.match(bill, po, grn, 20)
	m.wantGL(grn, "2120", 0)
	m.wantGL(grn, "2100", -100000)
	m.wantGL(bill, "2100", 0)
	m.mustPay(bill)
	m.wantCleared("2100", grn, bill)
	m.wantCleared("2120", grn, bill)
}

func TestGRNIHoldAndCancelGiveTheGoodsBack(t *testing.T) {
	m := newMC1481(t)
	sku := m.item(nil)
	grn, po := m.receive(sku, 10, 100)
	bill := m.bill(po, grn, 1000, nil)
	m.match(bill, po, grn, 2)
	m.wantGL(grn, "2120", 0)
	m.setAmount(bill, 1500) // corrected into a hold
	if res, err := MatchVendorInvoice(m.tenant, bill, po, grn, 2); err != nil || res.Matched {
		t.Fatalf("hold: %v %+v", err, res)
	}
	m.wantGL(grn, "2120", -100000)
	m.wantGL(grn, "2100", 0)
	m.setAmount(bill, 1000)
	m.match(bill, po, grn, 2)
	m.wantGL(grn, "2120", 0)
	if err := ReverseVendorBillDifference(m.tenant, bill, "system"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	m.wantGL(grn, "2120", -100000)
	m.wantGL(grn, "2100", 0)
	m.wantBalanced(grn)
	n := m.grniKeys("VendorInvoice:" + bill + ":GRNI:%")
	if err := ReverseVendorBillDifference(m.tenant, bill, "system"); err != nil {
		t.Fatal(err)
	}
	if m.grniKeys("VendorInvoice:"+bill+":GRNI:%") != n {
		t.Errorf("a second cancel posted again")
	}
}

func TestGRNIPurchaseReturnBeforeTheBill(t *testing.T) {
	m := newMC1481(t)
	sku := m.item(nil)
	grn, po := m.receive(sku, 10, 100)
	vendor := m.id("VEND")
	m.doc(vendor, "Vendor", "Active", map[string]interface{}{"code": vendor, "name": vendor})
	if _, err := db.DB.Exec(fmt.Sprintf("UPDATE %s.documents SET data = data || jsonb_build_object('vendor', $2::text) WHERE id = $1", m.schema), po, vendor); err != nil {
		t.Fatal(err)
	}
	ret := m.id("RET")
	p := map[string]interface{}{"grn_id": grn, "reason": "wrong size",
		"return_items": billLinesJSON(map[string]interface{}{"sku": sku, "stock_bucket": "Accepted", "qty": 3})}
	if err := validatePurchaseReturnRules(m.tenant, "", "", nil, p); err != nil {
		t.Fatalf("return refused: %v", err)
	}
	m.doc(ret, "PurchaseReturn", "Draft", p)
	res, err := PostPurchaseReturn(m.tenant, ret, "system", "HQ")
	if err != nil {
		t.Fatalf("post return: %v", err)
	}
	if res.DebitNoteID != "" {
		m.docs = append(m.docs, res.DebitNoteID) // 365.8: cleaned up with the rest, not left in 2100 and 5150
	}
	// 3 of 10 leave GRNI; the debit note's Dr 2100 squares what that credited.
	m.wantGL(grn, "2120", -70000)
	m.wantGL(grn, "2100", -30000)
	m.wantBalanced(grn)
	// The bill for the 7 left clears the rest and is paid.
	bill := m.bill(po, grn, 770, map[string]interface{}{"bill_lines": billLinesJSON(map[string]interface{}{"sku": sku, "qty": 7, "rate": 110})})
	m.match(bill, po, grn, 25)
	m.wantGL(grn, "2120", 0)
	m.mustPay(bill)
	m.wantCleared("2120", grn, ret, bill)
}

func TestGRNIOldStyleGRNInPayablesStillClearsFrom2100(t *testing.T) {
	m := newMC1481(t)
	sku := m.item(nil)
	grn, po := m.receive(sku, 10, 100)
	// A GRN made before 340.20 credited 2100. gl_postings is append-only, so a
	// balancing post moves the receipt there instead of rewriting it.
	tx, err := db.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := PostDoubleEntryTx(tx, m.tenant, m.schema, "GRN", grn, map[string]int64{AccountGRNI: 100000}, map[string]int64{"2100": 100000}, "", "GRN:"+grn+":T-OLDSTYLE"); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	bill := m.bill(po, grn, 1000, nil)
	m.match(bill, po, grn, 2)
	m.wantGL(grn, "2100", -100000)
	m.wantGL(grn, "2120", 0)
	if n := m.grniKeys("VendorInvoice:" + bill + ":GRNI:%"); n != 0 {
		t.Errorf("an old GRN has nothing in GRNI to clear, yet %d clearing posted", n)
	}
	m.mustPay(bill)
	m.wantCleared("2100", grn, bill)
	m.wantCleared("2120", grn, bill)
}

func TestGRNIReconcilesWithReceivedNotBilled(t *testing.T) {
	m := newMC1481(t)
	sku := m.item(nil)
	g1, po1 := m.receive(sku, 10, 100)
	g2, _ := m.receive(sku, 5, 100)
	bill := m.bill(po1, g1, 1000, nil)
	m.match(bill, po1, g1, 2)
	// GRNI is what is received and not billed: the second GRN's value.
	if got := m.glAll("2120", g1, g2, bill); got != -50000 {
		t.Errorf("GRNI %d paise, want the unbilled GRN's -50000", got)
	}
	if open, err := grniOpenQ(db.DB, m.schema, g2); err != nil || open != 50000 {
		t.Errorf("open on the second GRN %d (%v), want 50000", open, err)
	}
	if open, _ := grniOpenQ(db.DB, m.schema, g1); open != 0 {
		t.Errorf("open on the billed GRN %d, want 0", open)
	}
	if n, err := grniOverClearedQ(db.DB, m.schema); err != nil || n != 0 {
		t.Errorf("GRNs cleared past receipt: %d (%v)", n, err)
	}
	// The AP side: the GRN's 2100 credit is exactly the billed goods.
	if got := m.glAll("2100", g1, g2, bill); got != -100000 {
		t.Errorf("2100 %d paise, want the billed GRN's -100000", got)
	}
}

// --- The heal -------------------------------------------------------------

// healOldGRN makes a GRN the way 340.19 and before did: Dr 1200 / Cr 2100.
func healOldGRN(t *testing.T, tenant, schema, id string, rupees int64, billed bool) {
	t.Helper()
	healSeed(t, schema, "GRN", id, map[string]interface{}{"code": id, "vendor": "V-" + id})
	tx, err := db.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	p := rupees * 100
	if err := PostDoubleEntryTx(tx, tenant, schema, "GRN", id, map[string]int64{"1200": p}, map[string]int64{"2100": p}, "",
		fmt.Sprintf("GRN:%s:RECEIPT_COST", id)); err != nil {
		t.Fatalf("old receipt %s: %v", id, err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if billed {
		healSeed(t, schema, "VendorInvoice", "VI-"+id, map[string]interface{}{"grn_id": id, "taxable_amount": float64(rupees), "invoice_amount": float64(rupees)})
	}
}

func grniNet(t *testing.T, schema, doc, account string) int64 {
	t.Helper()
	var n int64
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(SUM(debit - credit), 0) FROM %s.gl_postings WHERE document_id = $1 AND account_code = $2`, schema), doc, account).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func grniHealState(t *testing.T, tenant string) HealState {
	t.Helper()
	list, err := ListHeals(tenant)
	if err != nil {
		t.Fatalf("ListHeals: %v", err)
	}
	for _, h := range list {
		if h.ID == healGRNI {
			return h
		}
	}
	t.Fatal("the GRNI heal is not listed")
	return HealState{}
}

func TestGRNIHealListsRunsAndReplays(t *testing.T) {
	tenant, schema := healTestTenant(t)
	healOldGRN(t, tenant, schema, "GRNI-T-A", 1000, false)
	healOldGRN(t, tenant, schema, "GRNI-T-B", 250, false)
	healOldGRN(t, tenant, schema, "GRNI-T-BILLED", 400, true) // a bill stands on it: stays in 2100

	st := grniHealState(t, tenant)
	if st.Status != HealStatusWaiting || st.Count != 2 || !st.ReadOnly {
		t.Fatalf("want 2 GRNs waiting, read-only, got %+v", st)
	}
	_, recs, err := HealRecords(tenant, healGRNI)
	if err != nil || len(recs) != 2 {
		t.Fatalf("records %v %+v", err, recs)
	}
	if recs[0].ID != "GRNI-T-A" || recs[0].Current != "2100 1000.00" || recs[0].Proposed != "2120 1000.00" {
		t.Errorf("the list shows %+v", recs[0])
	}
	if grniNet(t, schema, "GRNI-T-A", "2120") != 0 {
		t.Fatal("listing moved money")
	}
	res, err := RunHeal(tenant, healGRNI, "admin", nil)
	if err != nil || res.Fixed != 2 {
		t.Fatalf("run: %v %+v", err, res)
	}
	for id, p := range map[string]int64{"GRNI-T-A": 100000, "GRNI-T-B": 25000} {
		if got := grniNet(t, schema, id, "2120"); got != -p {
			t.Errorf("%s GRNI %d, want %d", id, got, -p)
		}
		if got := grniNet(t, schema, id, "2100"); got != 0 {
			t.Errorf("%s 2100 %d, want 0", id, got)
		}
	}
	if got := grniNet(t, schema, "GRNI-T-BILLED", "2100"); got != -40000 {
		t.Errorf("the billed GRN's 2100 moved: %d", got)
	}
	var unbalanced int64
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(SUM(debit - credit), 0) FROM %s.gl_postings`, schema)).Scan(&unbalanced)
	if unbalanced != 0 {
		t.Errorf("the ledger is out of balance by %d", unbalanced)
	}
	if st := grniHealState(t, tenant); st.Status != HealStatusDone || st.Fixed != 2 {
		t.Errorf("after the run: %+v", st)
	}
	res, err = RunHeal(tenant, healGRNI, "admin", nil)
	if err != nil || !res.AlreadyDone || res.Fixed != 0 {
		t.Fatalf("second run: %v %+v", err, res)
	}
	if got := grniNet(t, schema, "GRNI-T-A", "2120"); got != -100000 {
		t.Errorf("a second run moved GRNI to %d", got)
	}
}

func TestGRNIHealNothingToMoveIsDoneAtFirstLook(t *testing.T) {
	tenant, _ := healTestTenant(t)
	if st := grniHealState(t, tenant); st.Status != HealStatusDone || st.DoneBy != "system" || st.Fixed != 0 {
		t.Fatalf("a client with no old GRN should show it done by system, got %+v", st)
	}
}

func TestGRNIHealRollsBackWhenOneGRNFails(t *testing.T) {
	tenant, schema := healTestTenant(t)
	healOldGRN(t, tenant, schema, "GRNI-T-1", 100, false)
	healOldGRN(t, tenant, schema, "GRNI-T-2", 200, false)
	if _, err := db.DB.Exec(fmt.Sprintf(`CREATE FUNCTION %[1]s.grni_t_fail() RETURNS trigger AS $f$ BEGIN RAISE EXCEPTION 'grni test failure'; END $f$ LANGUAGE plpgsql;
		CREATE TRIGGER grni_t_fail BEFORE INSERT ON %[1]s.gl_postings FOR EACH ROW
		WHEN (NEW.document_id = 'GRNI-T-2' AND NEW.account_code = '2120') EXECUTE FUNCTION %[1]s.grni_t_fail()`, schema)); err != nil {
		t.Fatalf("trigger: %v", err)
	}
	if _, err := RunHeal(tenant, healGRNI, "admin", nil); err == nil {
		t.Fatal("the run should have failed")
	}
	if got := grniNet(t, schema, "GRNI-T-1", "2120"); got != 0 {
		t.Errorf("the first GRN moved (%d) though the run failed", got)
	}
	if st := grniHealState(t, tenant); st.Status != HealStatusWaiting || st.Count != 2 {
		t.Errorf("after a failed run: %+v", st)
	}
	if _, err := db.DB.Exec(fmt.Sprintf(`DROP TRIGGER grni_t_fail ON %s.gl_postings`, schema)); err != nil {
		t.Fatal(err)
	}
	if res, err := RunHeal(tenant, healGRNI, "admin", nil); err != nil || res.Fixed != 2 {
		t.Fatalf("rerun: %v %+v", err, res)
	}
	if got := grniNet(t, schema, "GRNI-T-2", "2120"); got != -20000 {
		t.Errorf("the second GRN's GRNI %d, want -20000", got)
	}
}

func TestGRNIHealWrongTenantSeesAndMovesNothing(t *testing.T) {
	a, schemaA := healTestTenant(t)
	b, _ := healTestTenant(t)
	healOldGRN(t, a, schemaA, "GRNI-T-OWN", 500, false)
	if st := grniHealState(t, b); st.Status != HealStatusDone || st.Count != 0 {
		t.Fatalf("another client sees the heal: %+v", st)
	}
	if _, recs, err := HealRecords(b, healGRNI); err != nil || len(recs) != 0 {
		t.Fatalf("another client lists %v %+v", err, recs)
	}
	if res, err := RunHeal(b, healGRNI, "admin", nil); err != nil || res.Fixed != 0 {
		t.Fatalf("another client's run: %v %+v", err, res)
	}
	if got := grniNet(t, schemaA, "GRNI-T-OWN", "2120"); got != 0 {
		t.Errorf("the other client's run moved this client's GRN: %d", got)
	}
	if st := grniHealState(t, a); st.Count != 1 {
		t.Errorf("this client lost its record: %+v", st)
	}
}

func TestGRNIAccountIsInTheChart(t *testing.T) {
	m := newMC1481(t)
	var n int
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.gl_accounts WHERE account_code = '2120'`, m.schema)).Scan(&n); err != nil || n != 1 {
		t.Fatalf("2120 in the chart: %d (%v)", n, err)
	}
}
