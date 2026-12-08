package engines

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"wholeops_erp/db"
)

// Ask 476 (476.2): correct a saved till bill's payment and salesman. The
// cashier keyed Cash where the customer paid 100 in cash and 100 by card, or
// picked the wrong salesman. While the till the bill was made on is still open
// - the drawer not yet counted and closed - the cashier of that till or a
// Store Manager puts it right, with a reason:
//
//   - the money part of the bill (what points, gift cards and exchange credit
//     left, which stay as they are) is split again across Cash, Card and UPI,
//     same total. One journal moves the difference between the clearing
//     accounts, and every line's allocation (73.1.1) is settled again, so the
//     drawer's expected cash, the tender-wise close and a later return all
//     read the corrected split;
//   - the salesman changes, and the incentive moves with it (148.30).
//
// Items and prices never change here: that is a return or an exchange. A bill
// with a return against it, a cancelled bill, a bill paid on the card
// terminal, or one whose till is closed is refused (POSOFF-1380). The whole
// correction is one transaction under the bill's row lock, the lock a return
// against the bill takes too.

// BillCorrectCode refuses a correction.
const BillCorrectCode = "POSOFF-1380"

// POSBillCorrection is the bill as it should have been paid: the fixed money
// parts, the kind (with the store's tender name and its reference) that takes
// the rest, and the salesman. Reason says why.
type POSBillCorrection struct {
	Tenders          []POSTender `json:"tenders"`
	PaymentMode      string      `json:"payment_mode"`
	PaymentTender    string      `json:"payment_tender"`
	PaymentReference string      `json:"payment_reference"`
	SalesmanID       string      `json:"salesman_id"`
	Reason           string      `json:"reason"`
}

// BillCorrectionPart is one money tender of a bill.
type BillCorrectionPart struct {
	Mode      string  `json:"mode"`
	Name      string  `json:"name,omitempty"`
	Amount    float64 `json:"amount"`
	Reference string  `json:"reference,omitempty"`
}

// BillCorrectionState is what the correction dialog opens on.
type BillCorrectionState struct {
	ID          string               `json:"id"`
	BillNo      string               `json:"bill_no"`
	Store       string               `json:"store"`
	MoneyDue    float64              `json:"money_due"`
	Parts       []BillCorrectionPart `json:"parts"`
	SalesmanID  string               `json:"salesman_id"`
	Corrections int                  `json:"corrections"`
	Can         bool                 `json:"can"`
	Why         string               `json:"why,omitempty"`
}

// BillCorrectionResult says what a correction changed.
type BillCorrectionResult struct {
	ID         string               `json:"id"`
	BillNo     string               `json:"bill_no"`
	Changed    []string             `json:"changed"`
	Parts      []BillCorrectionPart `json:"parts"`
	SalesmanID string               `json:"salesman_id"`
	Replayed   bool                 `json:"replayed,omitempty"`
}

type billRowQuerier interface {
	QueryRow(string, ...interface{}) *sql.Row
}

// loadBillForCorrection reads a till bill's status and data, locked for the
// correction when lock is set.
func loadBillForCorrection(q billRowQuerier, schema, id string, lock bool) (string, map[string]interface{}, error) {
	forUpdate := ""
	if lock {
		forUpdate = " FOR UPDATE"
	}
	var status string
	var raw []byte
	err := q.QueryRow(fmt.Sprintf(`SELECT COALESCE(status, ''), data FROM %s.documents
		WHERE doctype = 'POSCart' AND id = $1 AND deleted_at IS NULL%s`, schema, forUpdate), id).Scan(&status, &raw)
	if err == sql.ErrNoRows {
		return "", nil, &ValidationError{Code: BillCorrectCode, SubFor: id, Message: fmt.Sprintf("no till bill %s was found", id)}
	}
	if err != nil {
		return "", nil, err
	}
	data := map[string]interface{}{}
	if err := json.Unmarshal(raw, &data); err != nil {
		return "", nil, err
	}
	return status, data, nil
}

// billCorrectionRefusal is why the bill cannot be corrected by this user
// ("" when it can), and the code to refuse it with.
func billCorrectionRefusal(q billRowQuerier, schema, role, user, id, status string, data map[string]interface{}) (string, string, error) {
	bill := firstNonEmpty(strField(data, "bill_number"), id)
	switch {
	case status != "Paid":
		return BillCorrectCode, fmt.Sprintf("bill %s is not a paid bill", bill), nil
	case truthy(data["bill_cancelled"]):
		return BillCorrectCode, fmt.Sprintf("bill %s is cancelled", bill), nil
	case truthy(data["authorize_only"]):
		return BillCorrectCode, fmt.Sprintf("bill %s was paid on the card terminal - its payment stays as the terminal took it", bill), nil
	}
	session := strField(data, "pos_session")
	var sessionStatus, cashier string
	if session != "" {
		// 481.1a: inside the correction's transaction the till is read FOR
		// SHARE. Its close holds the till FOR UPDATE while it counts the cash,
		// so a correction either lands before the count or waits and then
		// finds the till closed.
		lock := ""
		if _, inTx := q.(*sql.Tx); inTx {
			lock = " FOR SHARE"
		}
		err := q.QueryRow(fmt.Sprintf(`SELECT COALESCE(status, ''), COALESCE(data->>'cashier', '') FROM %s.documents WHERE doctype = 'POSSession' AND id = $1%s`, schema, lock), session).Scan(&sessionStatus, &cashier)
		if err != nil && err != sql.ErrNoRows {
			return "", "", err
		}
	}
	if sessionStatus != "Open" {
		return BillCorrectCode, fmt.Sprintf("the till bill %s was made on is closed, so its payment is final - take a return and bill it again if it must change", bill), nil
	}
	if role != RoleStoreManager && !HasFullAccess(role) && !strings.EqualFold(strings.TrimSpace(user), strings.TrimSpace(cashier)) {
		return "GLOBAL-0011", fmt.Sprintf("only the cashier of that till or a Store Manager can correct bill %s", bill), nil
	}
	var returned bool
	if err := q.QueryRow(fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s.documents WHERE doctype = 'ReturnRequest' AND deleted_at IS NULL AND data->>'original_order_id' = $1)`, schema), id).Scan(&returned); err != nil {
		return "", "", err
	}
	if returned {
		return BillCorrectCode, fmt.Sprintf("something on bill %s was returned or exchanged - its payment is settled through that return", bill), nil
	}
	alloc, err := billAllocation(data)
	if err != nil {
		return "", "", err
	}
	if len(alloc) == 0 {
		return BillCorrectCode, fmt.Sprintf("bill %s was made before line-wise payments were kept", bill), nil
	}
	for _, l := range alloc {
		for k, v := range l.Tenders {
			if v != 0 && !isPOSMoneyMode(k) && k != TenderLoyaltyPoints && k != TenderGiftCard && k != TenderExchangeCredit {
				return BillCorrectCode, fmt.Sprintf("bill %s was paid by %s, which is not corrected here", bill, k), nil
			}
		}
	}
	return "", "", nil
}

func billAllocation(data map[string]interface{}) ([]SaleLineAllocation, error) {
	raw, ok := data["allocation"]
	if !ok || raw == nil {
		return nil, nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var alloc []SaleLineAllocation
	if err := json.Unmarshal(b, &alloc); err != nil {
		return nil, err
	}
	return alloc, nil
}

// billMoneyByKind is the money a bill took by kind (Cash, Card, UPI), in paise.
func billMoneyByKind(alloc []SaleLineAllocation) map[string]int64 {
	out := map[string]int64{}
	for _, l := range alloc {
		for _, k := range posMoneyModes {
			if v := l.Tenders[k]; v != 0 {
				out[k] += v
			}
		}
	}
	return out
}

// billParts is the bill's money tenders with the store's names and
// references it carries, in till order (Cash, Card, UPI).
func billParts(data map[string]interface{}, byKind map[string]int64) []BillCorrectionPart {
	names, refs := map[string]string{}, map[string]string{}
	if fixed, ok := data["tenders"].([]interface{}); ok {
		for _, f := range fixed {
			if m, ok := f.(map[string]interface{}); ok {
				mode := strField(m, "mode")
				if names[mode] == "" {
					names[mode] = strField(m, "name")
				}
				if refs[mode] == "" {
					refs[mode] = strField(m, "reference")
				}
			}
		}
	}
	mode := firstNonEmpty(strField(data, "payment_mode"), "Cash")
	if names[mode] == "" {
		names[mode] = strField(data, "payment_tender")
	}
	if refs[mode] == "" {
		refs[mode] = strField(data, "payment_reference")
	}
	parts := []BillCorrectionPart{}
	for _, k := range posMoneyModes {
		if p := byKind[k]; p > 0 {
			parts = append(parts, BillCorrectionPart{Mode: k, Name: names[k], Amount: PaiseToRupees(p), Reference: refs[k]})
		}
	}
	return parts
}

func billCorrections(data map[string]interface{}) []interface{} {
	list, _ := data["corrections"].([]interface{})
	return list
}

// POSBillCorrectionStateFor is what the correction dialog shows for a bill:
// its money tenders and salesman, and whether this user may correct it.
func POSBillCorrectionStateFor(tenantID, role, user, id string) (*BillCorrectionState, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	status, data, err := loadBillForCorrection(db.DB, schema, id, false)
	if err != nil {
		return nil, err
	}
	alloc, err := billAllocation(data)
	if err != nil {
		return nil, err
	}
	byKind := billMoneyByKind(alloc)
	var due int64
	for _, p := range byKind {
		due += p
	}
	st := &BillCorrectionState{ID: id, BillNo: firstNonEmpty(strField(data, "bill_number"), id), Store: strField(data, "location"),
		MoneyDue: PaiseToRupees(due), Parts: billParts(data, byKind), SalesmanID: strField(data, "salesman_id"), Corrections: len(billCorrections(data))}
	_, why, err := billCorrectionRefusal(db.DB, schema, role, user, id, status, data)
	if err != nil {
		return nil, err
	}
	st.Can, st.Why = why == "", why
	return st, nil
}

// resettleMoneyTenders splits the bill's money again across its lines: each
// line keeps what it was paid in money, and the new parts settle it in order,
// the way a sale is settled (buildSaleAllocationEligible), so every line still
// adds up to its net exactly.
func resettleMoneyTenders(alloc []SaleLineAllocation, parts []tenderPart) {
	left := make([]int64, len(alloc))
	for i := range alloc {
		if alloc[i].Tenders == nil {
			alloc[i].Tenders = map[string]int64{}
		}
		for _, k := range posMoneyModes {
			left[i] += alloc[i].Tenders[k]
			delete(alloc[i].Tenders, k)
		}
	}
	for _, p := range parts {
		for i, share := range allocatePaise(p.Paise, left) {
			if share != 0 {
				alloc[i].Tenders[p.Key] += share
				left[i] -= share
			}
		}
	}
}

// CorrectPOSBill puts right the payment and the salesman of a till bill whose
// till is still open. A repeat of a correction already made changes nothing.
func CorrectPOSBill(tenantID, role, user, id string, req POSBillCorrection) (*BillCorrectionResult, error) {
	id = strings.TrimSpace(id)
	reason := strings.TrimSpace(req.Reason)
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// 406.3: the bill's audit row names who corrected it.
	if err := SetAuditActorTx(tx, user); err != nil {
		return nil, err
	}
	if err := db.SetSearchPath(tx, schema); err != nil {
		return nil, err
	}
	status, data, err := loadBillForCorrection(tx, schema, id, true)
	if err != nil {
		return nil, err
	}
	if code, why, err := billCorrectionRefusal(tx, schema, role, user, id, status, data); err != nil {
		return nil, err
	} else if why != "" {
		return nil, &ValidationError{Code: code, SubFor: id, Message: why}
	}
	bill := firstNonEmpty(strField(data, "bill_number"), id)
	location := strField(data, "location")
	alloc, err := billAllocation(data)
	if err != nil {
		return nil, err
	}
	oldByKind := billMoneyByKind(alloc)
	var due int64
	for _, p := range oldByKind {
		due += p
	}
	oldParts := billParts(data, oldByKind)

	// The payment as it should have been.
	mode := firstNonEmpty(strings.TrimSpace(req.PaymentMode), "Cash")
	if !isPOSMoneyMode(mode) {
		return nil, &ValidationError{Code: "POSOFF-0605", Message: fmt.Sprintf("%q is not a payment mode the till takes (Cash, Card or UPI)", mode)}
	}
	if err := ValidateStoreTender(tenantID, location, req.PaymentTender, mode); err != nil {
		return nil, err
	}
	fixed := []POSTender{}
	for _, t := range req.Tenders {
		t.Mode, t.Name, t.Reference = strings.TrimSpace(t.Mode), strings.TrimSpace(t.Name), strings.TrimSpace(t.Reference)
		if RupeesToPaise(t.Amount) <= 0 {
			continue
		}
		if err := ValidateStoreTender(tenantID, location, t.Name, t.Mode); err != nil {
			return nil, err
		}
		t.SecondPayment = false
		fixed = append(fixed, t)
	}
	newParts, err := settlePOSTenders(fixed, mode, due)
	if err != nil {
		return nil, err
	}
	if due <= 0 && len(fixed) > 0 {
		return nil, &ValidationError{Code: BillCorrectCode, SubFor: id, Message: fmt.Sprintf("bill %s was paid without money (points, gift card or credit) - there is no payment to split", bill)}
	}
	newByKind := map[string]int64{}
	for _, p := range newParts {
		newByKind[p.Key] += p.Paise
	}
	payNames := map[string]interface{}{"tenders": fixed, "payment_mode": mode,
		"payment_tender": strings.TrimSpace(req.PaymentTender), "payment_reference": strings.TrimSpace(req.PaymentReference)}
	named := make([]interface{}, 0, len(fixed))
	for _, t := range fixed {
		named = append(named, map[string]interface{}{"mode": t.Mode, "name": t.Name, "reference": t.Reference})
	}
	newPartsShown := billParts(map[string]interface{}{"tenders": named, "payment_mode": mode,
		"payment_tender": payNames["payment_tender"], "payment_reference": payNames["payment_reference"]}, newByKind)
	moneyMoved := false
	for _, k := range posMoneyModes {
		if oldByKind[k] != newByKind[k] {
			moneyMoved = true
		}
	}
	paymentChanged := moneyMoved || !sameBillParts(oldParts, newPartsShown)

	oldSalesman := strField(data, "salesman_id")
	newSalesman := strings.TrimSpace(req.SalesmanID)
	salesmanChanged := newSalesman != oldSalesman
	if salesmanChanged {
		if err := ValidateBillSalesman(tenantID, location, newSalesman); err != nil {
			return nil, err
		}
	}
	if !paymentChanged && !salesmanChanged {
		return &BillCorrectionResult{ID: id, BillNo: bill, Changed: []string{}, Parts: oldParts, SalesmanID: oldSalesman, Replayed: true}, nil
	}
	if reason == "" {
		return nil, &ValidationError{Code: BillCorrectCode, SubFor: "reason", Message: fmt.Sprintf("say why bill %s is being corrected", bill)}
	}
	// s.269ST: more cash on the bill is held to the cash limit as at checkout.
	// Total 0 leaves the address and PAN rules, which the bill already met.
	if newByKind["Cash"] > oldByKind["Cash"] {
		if err := CheckHighValue(tenantID, HighValueSale{CustomerID: strField(data, "customer_id"), Cash: PaiseToRupees(newByKind["Cash"]), CartNumber: id}); err != nil {
			return nil, err
		}
	}

	seq := len(billCorrections(data)) + 1
	ref := fmt.Sprintf("CORRECT:%d", seq)
	if moneyMoved {
		debits, credits := map[string]int64{}, map[string]int64{}
		for _, k := range posMoneyModes {
			acct := paymentModeClearingAccount(k)
			if d := newByKind[k] - oldByKind[k]; d > 0 {
				debits[acct] += d
			} else if d < 0 {
				credits[acct] += -d
			}
		}
		if err := PostDoubleEntryTx(tx, tenantID, schema, "POSCart", id, debits, credits, "", fmt.Sprintf("POSCart:%s:%s", id, ref)); err != nil {
			return nil, fmt.Errorf("payment correction posting failed: %v", err)
		}
		resettleMoneyTenders(alloc, newParts)
	}
	if salesmanChanged && incentivesOn(tenantID) {
		var shares []incShare
		if newSalesman != "" {
			shares = []incShare{{newSalesman, 100}}
		}
		if err := moveSaleIncentivesTx(tx, tenantID, schema, "POSCart", id, ref, shares); err != nil {
			return nil, err
		}
	}

	changed := []string{}
	if paymentChanged {
		changed = append(changed, "payment")
	}
	if salesmanChanged {
		changed = append(changed, "salesman")
	}
	entry := map[string]interface{}{"at": time.Now().Format(time.RFC3339), "by": user, "reason": reason, "changed": changed}
	patch := map[string]interface{}{}
	if paymentChanged {
		entry["payment_from"], entry["payment_to"] = oldParts, newPartsShown
		for k, v := range payNames {
			patch[k] = v
		}
		patch["allocation"] = alloc
	}
	if salesmanChanged {
		entry["salesman_from"], entry["salesman_to"] = oldSalesman, newSalesman
		patch["salesman_id"] = newSalesman
	}
	patch["corrections"] = append(billCorrections(data), entry)
	stamp, err := json.Marshal(patch)
	if err != nil {
		return nil, err
	}
	// A till bill carries one salesman; a split from elsewhere goes with the old one.
	drop := ""
	if salesmanChanged {
		drop = " - 'salesman_split'"
	}
	if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = (data%s) || $2::jsonb, updated_at = CURRENT_TIMESTAMP
		WHERE doctype = 'POSCart' AND id = $1`, schema, drop), id, string(stamp)); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	what := []string{}
	if paymentChanged {
		what = append(what, fmt.Sprintf("payment %s -> %s", describeBillParts(oldParts), describeBillParts(newPartsShown)))
	}
	if salesmanChanged {
		what = append(what, fmt.Sprintf("salesman %q -> %q", oldSalesman, newSalesman))
	}
	LogAuditEvent(tenantID, user, "POS_BILL_CORRECTED", "SUCCESS", fmt.Sprintf("Bill %s (%s) corrected: %s. Reason: %s", bill, id, strings.Join(what, "; "), reason))
	return &BillCorrectionResult{ID: id, BillNo: bill, Changed: changed, Parts: newPartsShown, SalesmanID: newSalesman}, nil
}

func sameBillParts(a, b []BillCorrectionPart) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Mode != b[i].Mode || RupeesToPaise(a[i].Amount) != RupeesToPaise(b[i].Amount) || a[i].Name != b[i].Name || a[i].Reference != b[i].Reference {
			return false
		}
	}
	return true
}

func describeBillParts(parts []BillCorrectionPart) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, fmt.Sprintf("%s %.2f", firstNonEmpty(p.Name, p.Mode), p.Amount))
	}
	if len(out) == 0 {
		return "none"
	}
	return strings.Join(out, " + ")
}
