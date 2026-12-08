package engines

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
	"wholeops_erp/db"

	"github.com/lib/pq"
)

// Ask 403: an expired gift card's balance to income and back (403.7), the
// liability register tied to 2610 (403.8), and the customer's code before
// store credit pays (403.11).
func TestStoredValueBreakageAndStoreCreditCode(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schemaName := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schemaName)
	if _, err := ProvisionTenantSchema(tenantID, schemaName, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	insert := func(id, doctype string, data map[string]interface{}) {
		t.Helper()
		raw, _ := json.Marshal(data)
		if _, err := db.DB.Exec("INSERT INTO "+schemaName+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Active', 'system')", id, doctype, raw); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	code := func(err error) string {
		var verr *ValidationError
		if errors.As(err, &verr) {
			return verr.Code
		}
		return ""
	}
	gl := func(doc, account, side string) int64 {
		var v int64
		_ = db.DB.QueryRow(`SELECT COALESCE(SUM(`+side+`), 0) FROM `+schemaName+`.gl_postings WHERE document_id = $1 AND account_code = $2`, doc, account).Scan(&v)
		return v
	}
	const loc = "STORE-BK"
	insert(loc, "Location", map[string]interface{}{"code": loc, "name": "Store BK", "type": "Store", "sellable": "Yes"})

	if GetSettingBool(tenantID, SettingGiftCardBreakage) {
		t.Error("breakage must ship off")
	}
	var has4320 bool
	_ = db.DB.QueryRow(`SELECT EXISTS (SELECT 1 FROM ` + schemaName + `.gl_accounts WHERE account_code = '4320')`).Scan(&has4320)
	if !has4320 {
		t.Fatal("a new client must get 4320 Gift Card Breakage Income from tenant_default")
	}

	reg, err := RegisterStoredValueCards(tenantID, "manager", RegisterCardsRequest{Profile: "Standard Gift Card", Generate: 2})
	if err != nil || len(reg.Numbers) != 2 {
		t.Fatalf("register: %v %+v", err, reg)
	}
	cardA, cardB := reg.Numbers[0], reg.Numbers[1]
	for i, n := range []string{cardA, cardB} {
		if _, err := IssueStoredValue(tenantID, "cashier", StoredValueIssueRequest{CardNumber: n, Amount: float64(1000 * (i + 1)), PaymentMode: "UPI", Location: loc, IdempotencyKey: "bk-" + n}); err != nil {
			t.Fatalf("issue card %d: %v", i, err)
		}
	}
	var cardAID string
	_ = db.DB.QueryRow(`SELECT instrument_id FROM `+schemaName+`.stored_value_instruments WHERE card_number = ANY($1)`, pq.Array(svLookupKeys(cardA))).Scan(&cardAID)
	today := BusinessToday()
	if _, err := db.DB.Exec(`UPDATE `+schemaName+`.stored_value_instruments SET expires_on = $2::date - 1 WHERE instrument_id = $1`, cardAID, today); err != nil {
		t.Fatalf("expire card A: %v", err)
	}

	// --- 403.7 the sweep -----------------------------------------------------------
	if n, err := SweepGiftCardBreakage(tenantID); err != nil || n != 1 {
		t.Fatalf("sweep: %d %v, want 1 card", n, err)
	}
	if v, err := StoredValueBalance(tenantID, cardA); err != nil || v.Status != SVStatusExpired || v.Balance != 0 || v.Funded != 1000 {
		t.Errorf("card A after the sweep: %v %+v (want Expired, 0 left, 1000 loaded)", err, v)
	}
	if v, _ := StoredValueBalance(tenantID, cardB); v.Status != SVStatusActive || v.Balance != 2000 {
		t.Errorf("card B is not expired and keeps its balance: %+v", v)
	}
	if gl(cardAID, "2610", "debit") != 100000 || gl(cardAID, "4320", "credit") != 100000 {
		t.Errorf("breakage posting: 2610 Dr %d, 4320 Cr %d (paise), want 100000 each", gl(cardAID, "2610", "debit"), gl(cardAID, "4320", "credit"))
	}
	if n, err := SweepGiftCardBreakage(tenantID); err != nil || n != 0 {
		t.Errorf("a second sweep moves nothing: %d %v", n, err)
	}
	if gl(cardAID, "4320", "credit") != 100000 {
		t.Errorf("4320 after a second sweep = %d, want 100000", gl(cardAID, "4320", "credit"))
	}
	if _, err := SetStoredValueBlocked(tenantID, "manager", cardA, "lost", true); code(err) != "POSOFF-0434" {
		t.Errorf("blocking an expired card: %v, want POSOFF-0434", err)
	}

	// --- 403.7 reinstate ---------------------------------------------------------------
	t0, _ := time.Parse("2006-01-02", today)
	later := t0.AddDate(0, 0, 30).Format("2006-01-02")
	if _, err := ReinstateStoredValue(tenantID, "manager", cardA, " ", later); code(err) != "POSOFF-0434" {
		t.Errorf("reinstate with no reason: %v", err)
	}
	if _, err := ReinstateStoredValue(tenantID, "manager", cardA, "complaint", today); code(err) != "POSOFF-0434" {
		t.Errorf("reinstate to today: %v", err)
	}
	if _, err := ReinstateStoredValue(tenantID, "manager", cardB, "complaint", later); code(err) != "POSOFF-0434" {
		t.Errorf("reinstate a card that never expired: %v", err)
	}
	v, err := ReinstateStoredValue(tenantID, "manager", cardA, "customer complaint", later)
	if err != nil || v.Status != SVStatusActive || v.Balance != 1000 || v.Funded != 1000 || v.ExpiresOn != later {
		t.Fatalf("reinstate: %v %+v (want Active, 1000 back, still 1000 loaded, expires %s)", err, v, later)
	}
	if gl(cardAID, "4320", "debit") != 100000 || gl(cardAID, "2610", "credit") != 200000 {
		t.Errorf("reinstate posting: 4320 Dr %d, 2610 Cr %d, want 100000 and 200000 (issue + reinstate)", gl(cardAID, "4320", "debit"), gl(cardAID, "2610", "credit"))
	}
	if _, err := ReinstateStoredValue(tenantID, "manager", cardA, "again", later); code(err) != "POSOFF-0434" {
		t.Errorf("a second reinstate: %v", err)
	}

	// --- the Gift Card Breakage report ------------------------------------------------------
	rows, err := giftCardBreakageReport(tenantID, map[string]string{})
	if err != nil || len(rows) != 2 {
		t.Fatalf("breakage report: %v, %d rows, want 2", err, len(rows))
	}
	var net float64
	events := map[string]bool{}
	for _, r := range rows {
		net += r["income"].(float64)
		events[r["event"].(string)] = true
		if strings.Contains(r["card"].(string), cardA[:12]) {
			t.Errorf("the report shows the card number: %v", r["card"])
		}
	}
	if net != 0 || !events["Expired"] || !events["Reinstated"] {
		t.Errorf("report: net income %v, events %v - want 0, Expired and Reinstated", net, events)
	}

	// --- 403.11 store credit needs the customer's code ----------------------------------------
	const cust, cart = "CUST-SC403", "CART-403"
	if StoreCreditNeedsCode(tenantID) || StoreCreditAuthorized(tenantID, RoleCashier, "u1", "cashier", cust, cart, "", "") != nil {
		t.Error("the code ships off, and with it off store credit pays as before")
	}
	if err := SetSetting(tenantID, SettingStoreCreditRequiresOTP, "true", "test"); err != nil {
		t.Fatalf("turn the code on: %v", err)
	}
	if _, err := StartStoreCreditOTP(tenantID, "", cart, "cashier"); code(err) != "POSOFF-1309" {
		t.Errorf("no customer: %v", err)
	}
	if _, err := StartStoreCreditOTP(tenantID, cust, cart, "cashier"); code(err) != "POSOFF-1309" {
		t.Errorf("a customer with no store credit: %v", err)
	}
	tx, err := db.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := issueStoreCreditTx(tx, tenantID, schemaName, cust, 50000, svSource{Doctype: "Test", ID: "T403", User: "test"}, "t403-sc"); err != nil {
		tx.Rollback()
		t.Fatalf("give store credit: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	challenge, err := StartStoreCreditOTP(tenantID, cust, cart, "cashier")
	if err != nil || !strings.HasPrefix(challenge, "SCOTP") {
		t.Fatalf("send the code: %q %v", challenge, err)
	}
	if err := StoreCreditAuthorized(tenantID, RoleCashier, "u1", "cashier", cust, cart, challenge, ""); code(err) != "POSOFF-1309" {
		t.Errorf("a code not yet read back: %v", err)
	}
	if _, err := db.DB.Exec(`UPDATE `+schemaName+`.loyalty_redemption_otp_challenges SET otp_hash = $2 WHERE id = $1`, challenge, hashOTP("123456")); err != nil {
		t.Fatal(err)
	}
	if err := VerifyStoreCreditOTP(tenantID, challenge, "000000"); code(err) != "POSOFF-1309" {
		t.Errorf("a wrong code: %v", err)
	}
	if err := VerifyStoreCreditOTP(tenantID, "LOTP-1", "123456"); code(err) != "POSOFF-1309" {
		t.Errorf("a loyalty code is not a store credit code: %v", err)
	}
	if err := VerifyStoreCreditOTP(tenantID, challenge, "123456"); err != nil {
		t.Fatalf("the right code: %v", err)
	}
	if err := VerifyStoreCreditOTP(tenantID, challenge, "123456"); code(err) != "POSOFF-1309" {
		t.Errorf("a code is used once: %v", err)
	}
	if err := StoreCreditAuthorized(tenantID, RoleCashier, "u1", "cashier", cust, cart, challenge, ""); err != nil {
		t.Errorf("the verified code for this customer and cart: %v", err)
	}
	if err := StoreCreditAuthorized(tenantID, RoleCashier, "u1", "cashier", cust, "CART-OTHER", challenge, ""); code(err) != "POSOFF-1309" {
		t.Errorf("the code is for one cart: %v", err)
	}
	if err := StoreCreditAuthorized(tenantID, RoleCashier, "u1", "cashier", "CUST-OTHER", cart, challenge, ""); code(err) != "POSOFF-1309" {
		t.Errorf("the code is for one customer: %v", err)
	}
	if err := StoreCreditAuthorized(tenantID, RoleCashier, "u1", "cashier", cust, "CART-2", "", "phone lost"); code(err) != "POSOFF-1309" {
		t.Errorf("a cashier cannot skip the code: %v", err)
	}
	if err := StoreCreditAuthorized(tenantID, RoleStoreManager, "u2", "manager", cust, "CART-2", "", "phone lost"); err != nil {
		t.Errorf("a store manager with a reason: %v", err)
	}

	// --- 403.8 the register ties to 2610; store credit (2650) is not counted ---------------
	_, regRows, _, totals, err := RunReportWithControlTotals(context.Background(), tenantID, "stored-value-liability", RoleAdmin, "u-admin", map[string]string{})
	if err != nil || totals == nil {
		t.Fatalf("liability register: %v, totals %v", err, totals)
	}
	if len(regRows) != 3 {
		t.Errorf("register rows = %d, want 3 (two gift cards and the store credit)", len(regRows))
	}
	if !totals.Tied || totals.DetailTotal != 3000 || totals.LedgerTotal == nil || *totals.LedgerTotal != 3000 {
		t.Errorf("control totals: tied %v, detail %v, ledger %v, notes %v - want tied at 3000", totals.Tied, totals.DetailTotal, totals.LedgerTotal, totals.Notes)
	}
	if !strings.Contains(strings.Join(totals.Notes, " "), "1 card(s) on another liability account") {
		t.Errorf("the store credit left out is said: %v", totals.Notes)
	}
	if _, _, _, filtered, err := RunReportWithControlTotals(context.Background(), tenantID, "stored-value-liability", RoleAdmin, "u-admin", map[string]string{"status": "Active"}); err != nil || filtered != nil {
		t.Errorf("a status filter carries no totals: %v %v", err, filtered)
	}
}
