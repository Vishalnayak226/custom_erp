package engines

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"wholeops_erp/db"
	"wholeops_erp/internal/testfault"
)

// Item 323.8 on a provisioned throwaway client: a transfer between two legal
// entities books an intercompany sale and purchase at cost on each receipt -
// once, in the receipt's own transaction, and never when it cannot post.
func TestInventoryIntercompanyStock(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.DB.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	insert := func(id, doctype, status string, data map[string]interface{}) {
		t.Helper()
		b, _ := json.Marshal(data)
		exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, $4, 'system')", id, doctype, b, status)
	}
	const entA, entB = "LE-ICS-A", "LE-ICS-B"
	insert(entA, "LegalEntity", "Active", map[string]interface{}{"id": entA, "code": "ENT-A", "name": "Entity A"})
	insert(entB, "LegalEntity", "Active", map[string]interface{}{"id": entB, "code": "ENT-B", "name": "Entity B"})
	setEntity := func(id, status string) {
		exec("UPDATE "+schema+".documents SET status = $2 WHERE id = $1", id, status)
	}
	const a1, a2, b1, x1 = "LOC-ICS-A1", "LOC-ICS-A2", "LOC-ICS-B1", "LOC-ICS-X1"
	for _, l := range [][2]string{{a1, "ENT-A"}, {a2, entA}, {b1, entB}, {x1, "ENT-NOPE"}} { // A1 names A by code, A2 by id
		insert(l[0], "Location", "Active", map[string]interface{}{"code": l[0], "name": l[0], "legal_entity": l[1]})
	}
	insert("RC-ICS-DMG", "ReasonCode", "Active", map[string]interface{}{"code": "RC-ICS-DMG", "description": "Damaged", "category": TransferDiscrepancyReasonCategory})

	// send puts an item with its cost at A1 and dispatches a transfer of it.
	send := func(toID, sku string, cost float64, to string, qty int) {
		t.Helper()
		item := map[string]interface{}{"code": sku, "name": sku}
		if cost > 0 {
			item["standard_cost"] = cost
		}
		insert("ITEM-"+sku, "Item", "Active", item)
		exec("INSERT INTO "+schema+".inventory_availability (sku, location_code, on_hand, available) VALUES ($1, $2, $3, $3)", sku, a1, qty)
		lines, _ := json.Marshal([]map[string]interface{}{{"sku": sku, "qty": qty}})
		insert(toID, "TransferOrder", "Approved", map[string]interface{}{"transfer_number": toID, "from_warehouse": a1, "to_warehouse": to,
			"status": "Approved", "items": string(lines)})
		if err := DispatchTransferOrder(tenantID, toID, "system"); err != nil {
			t.Fatalf("dispatch %s: %v", toID, err)
		}
	}
	receive := func(toID, key, sku string, qty int, keepOpen bool) (*TransferMovementResult, error) {
		return ReceiveTransferOrderLines(tenantID, toID, "system", TransferReceiptRequest{ReceiptKey: key, KeepOpen: keepOpen,
			Lines: []TransferReceiptLine{{Sku: sku, Qty: qty}}})
	}
	icDocs := func(toID string) (n int) {
		db.DB.QueryRow("SELECT COUNT(*) FROM "+schema+".documents WHERE doctype = 'IntercompanyTransaction' AND data->>'source_id' = $1", toID).Scan(&n)
		return
	}
	type leg struct {
		entity, account string
		debit, credit   int64
	}
	legs := func(docID string) []leg {
		t.Helper()
		rows, err := db.DB.Query("SELECT COALESCE(entity, ''), account_code, debit, credit FROM "+schema+".gl_postings "+
			"WHERE document_type = 'IntercompanyTransaction' AND document_id = $1 ORDER BY entity, account_code", docID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []leg
		for rows.Next() {
			var l leg
			if err := rows.Scan(&l.entity, &l.account, &l.debit, &l.credit); err != nil {
				t.Fatal(err)
			}
			out = append(out, l)
		}
		return out
	}
	wantLegs := func(docID string, paise int64) {
		t.Helper()
		want := []leg{{entA, "1260", 0, paise}, {entA, "1700", paise, 0}, {entB, "1200", paise, 0}, {entB, "2500", 0, paise}}
		if got := legs(docID); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("%s postings %v, want %v (A: Dr 1700 Cr 1200; B: Dr 1200 Cr 2500)", docID, got, want)
		}
	}
	status := func(id string) (s string) {
		db.DB.QueryRow("SELECT status FROM "+schema+".documents WHERE id = $1", id).Scan(&s)
		return
	}
	onHand := func(sku, loc string) (n int) {
		db.DB.QueryRow("SELECT on_hand FROM "+schema+".inventory_availability WHERE sku = $1 AND location_code = $2", sku, loc).Scan(&n)
		return
	}
	code := func(err error) string {
		var v *ValidationError
		if errors.As(err, &v) {
			return v.Code
		}
		return ""
	}
	booked := 0.0 // rupees every subtest expects posted, for the reconciliation at the end

	t.Run("received and damaged units cross at cost; the lost stay the sender's, extra units are not booked", func(t *testing.T) {
		send("TO-ICS-1", "ICS-COAT", 250.50, b1, 10)
		if _, err := ReceiveTransferOrderLines(tenantID, "TO-ICS-1", "system", TransferReceiptRequest{ReceiptKey: "rk-ics-1", Lines: []TransferReceiptLine{
			{Sku: "ICS-COAT", Qty: 6, DamagedQty: 2, LostQty: 2, ExcessQty: 1, ReasonCode: "RC-ICS-DMG"}}}); err != nil {
			t.Fatalf("receive: %v", err)
		}
		id := intercompanyStockDocID("TO-ICS-1", 1)
		data, st, err := fetchDocData(tenantID, "IntercompanyTransaction", id)
		if err != nil || st != "Posted" {
			t.Fatalf("%s: status %q err %v, want Posted", id, st, err)
		}
		if amt, _ := parityNumber(data["amount"]); amt != 2004 || data["from_entity"] != entA || data["to_entity"] != entB {
			t.Fatalf("%s: amount %v from %v to %v, want 2004 (8 x 250.50) from %s to %s", id, amt, data["from_entity"], data["to_entity"], entA, entB)
		}
		wantLegs(id, 200400)
		to, _, _ := fetchDocData(tenantID, "TransferOrder", "TO-ICS-1")
		if ev := loadTransferEvents(to); len(ev) != 1 || ev[0].Intercompany != id {
			t.Fatalf("receipt event %+v, want it to name %s", ev, id)
		}
		booked += 2004
	})

	t.Run("a retried receipt books once", func(t *testing.T) {
		send("TO-ICS-2", "ICS-SHIRT", 100, b1, 5)
		for i := 0; i < 2; i++ {
			res, err := receive("TO-ICS-2", "rk-ics-2", "ICS-SHIRT", 5, false)
			if err != nil || res.Replayed != (i == 1) {
				t.Fatalf("receipt %d: %+v %v, want the second replayed", i+1, res, err)
			}
		}
		if n := icDocs("TO-ICS-2"); n != 1 {
			t.Fatalf("%d intercompany documents, want 1", n)
		}
		wantLegs(intercompanyStockDocID("TO-ICS-2", 1), 50000)
		booked += 500
	})

	t.Run("two receipts at once: the same key books once, two deliveries book one each", func(t *testing.T) {
		send("TO-ICS-3", "ICS-CAP", 40, b1, 4)
		send("TO-ICS-4", "ICS-BELT", 30, b1, 6)
		var wg sync.WaitGroup
		errs := make([]error, 4)
		for i, r := range []struct {
			to, key, sku string
			qty          int
			keepOpen     bool
		}{{"TO-ICS-3", "rk-ics-3", "ICS-CAP", 4, false}, {"TO-ICS-3", "rk-ics-3", "ICS-CAP", 4, false},
			{"TO-ICS-4", "rk-ics-4a", "ICS-BELT", 3, true}, {"TO-ICS-4", "rk-ics-4b", "ICS-BELT", 3, true}} {
			wg.Add(1)
			go func(i int, to, key, sku string, qty int, keepOpen bool) {
				defer wg.Done()
				_, errs[i] = receive(to, key, sku, qty, keepOpen)
			}(i, r.to, r.key, r.sku, r.qty, r.keepOpen)
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("receipt %d: %v", i+1, err)
			}
		}
		if n := icDocs("TO-ICS-3"); n != 1 {
			t.Fatalf("same key: %d intercompany documents, want 1", n)
		}
		if n := icDocs("TO-ICS-4"); n != 2 || status("TO-ICS-4") != "Received" || onHand("ICS-BELT", b1) != 6 {
			t.Fatalf("two deliveries: %d documents, status %s, %d on hand at B1; want 2, Received, 6", n, status("TO-ICS-4"), onHand("ICS-BELT", b1))
		}
		wantLegs(intercompanyStockDocID("TO-ICS-4", 1), 9000)
		wantLegs(intercompanyStockDocID("TO-ICS-4", 2), 9000)
		booked += 160 + 180
	})

	t.Run("receiver's entity made Inactive on the road: refused, nothing received; books once when Active again", func(t *testing.T) {
		send("TO-ICS-5", "ICS-SCARF", 75, b1, 3)
		setEntity(entB, "Inactive")
		_, err := receive("TO-ICS-5", "rk-ics-5", "ICS-SCARF", 3, false)
		setEntity(entB, "Active")
		if code(err) != "STOCKT-0111" {
			t.Fatalf("receipt with B Inactive: %v, want STOCKT-0111", err)
		}
		if status("TO-ICS-5") != "Dispatched" || onHand("ICS-SCARF", b1) != 0 || icDocs("TO-ICS-5") != 0 || len(legs(intercompanyStockDocID("TO-ICS-5", 1))) != 0 {
			t.Fatalf("after the refusal: status %s, %d at B1, %d documents - want Dispatched, 0, 0", status("TO-ICS-5"), onHand("ICS-SCARF", b1), icDocs("TO-ICS-5"))
		}
		if _, err := receive("TO-ICS-5", "rk-ics-5", "ICS-SCARF", 3, false); err != nil {
			t.Fatalf("retry: %v", err)
		}
		if icDocs("TO-ICS-5") != 1 || onHand("ICS-SCARF", b1) != 3 {
			t.Fatalf("retry: %d documents, %d at B1; want 1, 3", icDocs("TO-ICS-5"), onHand("ICS-SCARF", b1))
		}
		booked += 225
	})

	t.Run("the receiver's leg fails after the sender's: the whole receipt rolls back", func(t *testing.T) {
		send("TO-ICS-6", "ICS-GLOVE", 20, b1, 2)
		disarm := testfault.Arm(t, db.DB, schema, testfault.Step{Label: "ic-to-leg", Table: "gl_postings", On: "INSERT",
			When: "NEW.entity = '" + entB + "'"}, "TO-ICS-6")
		_, err := receive("TO-ICS-6", "rk-ics-6", "ICS-GLOVE", 2, false)
		disarm()
		if !testfault.Hit(err, "ic-to-leg") {
			t.Fatalf("receipt: %v, want the injected failure on B's leg", err)
		}
		if status("TO-ICS-6") != "Dispatched" || onHand("ICS-GLOVE", b1) != 0 || icDocs("TO-ICS-6") != 0 || len(legs(intercompanyStockDocID("TO-ICS-6", 1))) != 0 {
			t.Fatalf("after the failure: status %s, %d at B1, %d documents, A's leg %v - want nothing kept", status("TO-ICS-6"), onHand("ICS-GLOVE", b1),
				icDocs("TO-ICS-6"), legs(intercompanyStockDocID("TO-ICS-6", 1)))
		}
		if _, err := receive("TO-ICS-6", "rk-ics-6", "ICS-GLOVE", 2, false); err != nil {
			t.Fatalf("retry: %v", err)
		}
		wantLegs(intercompanyStockDocID("TO-ICS-6", 1), 4000)
		booked += 40
	})

	t.Run("inside one entity, or with no cost, nothing is booked", func(t *testing.T) {
		send("TO-ICS-7", "ICS-SOCK", 10, a2, 2) // A1 names entity A by code, A2 by id
		send("TO-ICS-8", "ICS-FREE", 0, b1, 2)
		for _, r := range [][2]string{{"TO-ICS-7", "ICS-SOCK"}, {"TO-ICS-8", "ICS-FREE"}} {
			if _, err := receive(r[0], "rk-"+r[0], r[1], 2, false); err != nil {
				t.Fatalf("%s: %v", r[0], err)
			}
			if n := icDocs(r[0]); n != 0 || status(r[0]) != "Received" {
				t.Fatalf("%s: %d documents, status %s; want 0, Received", r[0], n, status(r[0]))
			}
		}
	})

	t.Run("a transfer is refused at creation when an entity cannot take the entry", func(t *testing.T) {
		if err := validateCrossEntityTransfer(tenantID, a1, b1); err != nil {
			t.Fatalf("A1 -> B1, both set up: %v", err)
		}
		if err := validateCrossEntityTransfer(tenantID, a1, a2); err != nil {
			t.Fatalf("A1 -> A2, one entity: %v", err)
		}
		if err := validateCrossEntityTransfer(tenantID, a1, x1); code(err) != "STOCKT-0111" {
			t.Fatalf("A1 -> X1 (entity not set up): %v, want STOCKT-0111", err)
		}
		setEntity(entB, "Inactive")
		err := validateTransferOrderCreateRules(tenantID, map[string]interface{}{"from_warehouse": a1, "to_warehouse": b1})
		setEntity(entB, "Active")
		if code(err) != "STOCKT-0111" {
			t.Fatalf("A1 -> B1 with B Inactive: %v, want STOCKT-0111", err)
		}
	})

	t.Run("the intercompany reconciliation sees every receipt, in balance", func(t *testing.T) {
		rows, err := GetIntercompanyReconciliation(tenantID, BusinessToday())
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0]["from_entity"] != entA || rows[0]["to_entity"] != entB ||
			rows[0]["ic_ledger_amount"] != booked || rows[0]["in_balance"] != true {
			t.Fatalf("reconciliation %v, want one pair %s -> %s of %v, in balance", rows, entA, entB, booked)
		}
	})
}
