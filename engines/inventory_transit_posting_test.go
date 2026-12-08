package engines

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"wholeops_erp/db"
)

// Item 340.17 on a provisioned throwaway client: a dispatch moves value to
// Stock in Transit, the receipt, a shortage or a return clears it, a replay
// posts nothing twice, and a transfer between two GSTINs issues a tax invoice
// whose GST is the sender's output and the receiver's input credit.
func TestInventoryStockInTransit(t *testing.T) {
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
	entity := func(id, gstin string) {
		d := map[string]interface{}{"id": id, "code": id, "name": id}
		if gstin != "" {
			d["gstin"] = gstin
		}
		insert(id, "LegalEntity", "Active", d)
	}
	location := func(id, ent string) {
		insert(id, "Location", "Active", map[string]interface{}{"code": id, "name": id, "legal_entity": ent})
	}
	insert("RC-TIT-LOSS", "ReasonCode", "Active", map[string]interface{}{"code": "RC-TIT-LOSS", "description": "Lost", "category": TransferDiscrepancyReasonCategory})

	// send puts an item with its cost (and tax classification when hsn is set)
	// at from and dispatches a transfer of it.
	send := func(toID, sku string, cost float64, hsn string, from, to string, qty int) {
		t.Helper()
		item := map[string]interface{}{"code": sku, "name": sku, "standard_cost": cost}
		if hsn != "" {
			item["hsn_code"], item["tax_treatment"], item["gst_rate"] = hsn, TaxTreatmentTaxable, 12.0
		}
		insert("ITEM-"+sku, "Item", "Active", item)
		exec("INSERT INTO "+schema+".inventory_availability (sku, location_code, on_hand, available) VALUES ($1, $2, $3, $3)", sku, from, qty)
		lines, _ := json.Marshal([]map[string]interface{}{{"sku": sku, "qty": qty}})
		insert(toID, "TransferOrder", "Approved", map[string]interface{}{"transfer_number": toID, "from_warehouse": from, "to_warehouse": to,
			"status": "Approved", "items": string(lines)})
		if err := DispatchTransferOrder(tenantID, toID, "system"); err != nil {
			t.Fatalf("dispatch %s: %v", toID, err)
		}
	}
	receive := func(toID, key string, line TransferReceiptLine, keepOpen bool) (*TransferMovementResult, error) {
		return ReceiveTransferOrderLines(tenantID, toID, "system", TransferReceiptRequest{ReceiptKey: key, KeepOpen: keepOpen, Lines: []TransferReceiptLine{line}})
	}
	// books is every account's debit and credit paise for one document
	// ("1260 100000/0 ..."), whatever its entity tag.
	books := func(docType, docID string) string {
		t.Helper()
		rows, err := db.DB.Query("SELECT account_code, SUM(debit), SUM(credit) FROM "+schema+".gl_postings "+
			"WHERE document_type = $1 AND document_id = $2 GROUP BY account_code ORDER BY account_code", docType, docID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := ""
		for rows.Next() {
			var a string
			var d, c int64
			if err := rows.Scan(&a, &d, &c); err != nil {
				t.Fatal(err)
			}
			out += fmt.Sprintf("%s %d/%d ", a, d, c)
		}
		return out
	}
	// entityLegs is one entity's postings on a document, by account.
	entityLegs := func(docType, docID, ent string) string {
		t.Helper()
		rows, err := db.DB.Query("SELECT account_code, SUM(debit), SUM(credit) FROM "+schema+".gl_postings "+
			"WHERE document_type = $1 AND document_id = $2 AND COALESCE(entity, '') = $3 GROUP BY account_code ORDER BY account_code", docType, docID, ent)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := ""
		for rows.Next() {
			var a string
			var d, c int64
			if err := rows.Scan(&a, &d, &c); err != nil {
				t.Fatal(err)
			}
			out += fmt.Sprintf("%s %d/%d ", a, d, c)
		}
		return out
	}
	want := func(what, got, exp string) {
		t.Helper()
		if got != exp {
			t.Fatalf("%s: postings [%s], want [%s]", what, got, exp)
		}
	}
	// transitBalance is 1260 on the transfer and on its intercompany stock
	// entries: between two entities the sender's leg clears what crossed.
	transitBalance := func(docID string) (n int64) {
		db.DB.QueryRow("SELECT COALESCE(SUM(debit - credit), 0) FROM "+schema+".gl_postings WHERE account_code = '1260' AND "+
			"((document_type = 'TransferOrder' AND document_id = $1) OR (document_type = 'IntercompanyTransaction' AND document_id LIKE 'ICT-' || $1 || '-R%'))", docID).Scan(&n)
		return
	}
	status := func(id string) (s string) {
		db.DB.QueryRow("SELECT status FROM "+schema+".documents WHERE id = $1", id).Scan(&s)
		return
	}
	count := func(doctype, id string) (n int) {
		db.DB.QueryRow("SELECT COUNT(*) FROM "+schema+".documents WHERE doctype = $1 AND id = $2", doctype, id).Scan(&n)
		return
	}
	code := func(err error) string {
		var v *ValidationError
		if errors.As(err, &v) {
			return v.Code
		}
		return ""
	}

	// One entity (none set up): the plain case.
	location("LOC-TIT-N1", "")
	location("LOC-TIT-N2", "")

	t.Run("dispatch posts Dr transit Cr stock at cost; the receipt and a shortage clear it", func(t *testing.T) {
		send("TO-TIT-1", "TIT-COAT", 100, "", "LOC-TIT-N1", "LOC-TIT-N2", 10)
		want("dispatch", books("TransferOrder", "TO-TIT-1"), "1200 0/100000 1260 100000/0 ")
		// 6 received, 2 damaged (still owned, they arrive), 2 lost
		if _, err := receive("TO-TIT-1", "rk-tit-1", TransferReceiptLine{Sku: "TIT-COAT", Qty: 6, DamagedQty: 2, LostQty: 2, ReasonCode: "RC-TIT-LOSS"}, false); err != nil {
			t.Fatalf("receive: %v", err)
		}
		// 1260: out 100000, back 80000, lost 20000; 1200 gets 80000 back; the loss is 20000
		want("receipt", books("TransferOrder", "TO-TIT-1"), "1200 80000/100000 1260 100000/100000 5190 20000/0 ")
		if b := transitBalance("TO-TIT-1"); b != 0 {
			t.Fatalf("1260 balance %d, want 0 once settled", b)
		}
	})

	t.Run("a retried receipt posts once", func(t *testing.T) {
		send("TO-TIT-2", "TIT-SHIRT", 50, "", "LOC-TIT-N1", "LOC-TIT-N2", 4)
		for i := 0; i < 2; i++ {
			res, err := receive("TO-TIT-2", "rk-tit-2", TransferReceiptLine{Sku: "TIT-SHIRT", Qty: 4}, false)
			if err != nil || res.Replayed != (i == 1) {
				t.Fatalf("receipt %d: %+v %v, want the second replayed", i+1, res, err)
			}
		}
		want("replay", books("TransferOrder", "TO-TIT-2"), "1200 20000/20000 1260 20000/20000 ")
	})

	t.Run("part received, the rest returned to the source: transit clears", func(t *testing.T) {
		send("TO-TIT-3", "TIT-CAP", 30, "", "LOC-TIT-N1", "LOC-TIT-N2", 5)
		if _, err := receive("TO-TIT-3", "rk-tit-3", TransferReceiptLine{Sku: "TIT-CAP", Qty: 2}, true); err != nil {
			t.Fatalf("receive: %v", err)
		}
		if b := transitBalance("TO-TIT-3"); b != 9000 {
			t.Fatalf("1260 balance %d after 2 of 5 received, want 9000 (3 x 30)", b)
		}
		for i := 0; i < 2; i++ { // the retry posts nothing more
			if _, err := ReturnTransferToSource(tenantID, "TO-TIT-3", "system", "RC-TIT-LOSS", "refused", "ret-tit-3", []TransferReturnLine{{Sku: "TIT-CAP", Qty: 3}}); err != nil {
				t.Fatalf("return %d: %v", i+1, err)
			}
		}
		want("return", books("TransferOrder", "TO-TIT-3"), "1200 15000/15000 1260 15000/15000 ")
	})

	t.Run("a transfer dispatched before this item keeps the old posting and no transit entry", func(t *testing.T) {
		send("TO-TIT-4", "TIT-OLD", 20, "", "LOC-TIT-N1", "LOC-TIT-N2", 3)
		exec("UPDATE " + schema + ".documents SET data = data - 'transit_posted' - 'transit_costs' WHERE id = 'TO-TIT-4'")
		exec("DELETE FROM " + schema + ".gl_postings WHERE document_type = 'TransferOrder' AND document_id = 'TO-TIT-4'")
		if _, err := receive("TO-TIT-4", "rk-tit-4", TransferReceiptLine{Sku: "TIT-OLD", Qty: 2, LostQty: 1, ReasonCode: "RC-TIT-LOSS"}, false); err != nil {
			t.Fatalf("receive: %v", err)
		}
		want("old transfer", books("TransferOrder", "TO-TIT-4"), "1200 0/2000 5190 2000/0 ")
	})

	// Four registrations: A (27) -> B (29) is inter-state, C and D are both 24.
	entity("LE-TIT-A", "27AAAAA0000A1Z5")
	entity("LE-TIT-B", "29BBBBB0000B1Z5")
	entity("LE-TIT-C", "24CCCCC0000C1Z5")
	entity("LE-TIT-D", "24DDDDD0000D1Z5")
	for _, l := range [][2]string{{"LOC-TIT-A", "LE-TIT-A"}, {"LOC-TIT-B", "LE-TIT-B"}, {"LOC-TIT-C", "LE-TIT-C"}, {"LOC-TIT-D", "LE-TIT-D"}} {
		location(l[0], l[1])
	}

	t.Run("between two states: tax invoice with IGST, output at the sender, input credit at the receiver", func(t *testing.T) {
		send("TO-TIT-5", "TIT-JACKET", 250, "6101", "LOC-TIT-A", "LOC-TIT-B", 10)
		want("dispatch (sender's entity)", entityLegs("TransferOrder", "TO-TIT-5", "LE-TIT-A"), "1200 0/250000 1260 250000/0 ")
		if _, err := receive("TO-TIT-5", "rk-tit-5", TransferReceiptLine{Sku: "TIT-JACKET", Qty: 8, LostQty: 2, ReasonCode: "RC-TIT-LOSS"}, false); err != nil {
			t.Fatalf("receive: %v", err)
		}
		// 8 crossed at 250 = 2000.00; IGST 12% = 240.00; the 2 lost are the sender's loss
		want("stock entry", books("IntercompanyTransaction", "ICT-TO-TIT-5-R1"), "1200 200000/0 1260 0/200000 1700 200000/0 2500 0/200000 ")
		want("sender's transit", entityLegs("TransferOrder", "TO-TIT-5", "LE-TIT-A"), "1200 0/250000 1260 250000/50000 5190 50000/0 ")
		want("output GST at the sender", entityLegs("IntercompanyTransaction", "ICT-TO-TIT-5-R1-IGST", "LE-TIT-A"), "1700 24000/0 2202 0/24000 ")
		want("input credit at the receiver", entityLegs("IntercompanyTransaction", "ICT-TO-TIT-5-R1-IGST", "LE-TIT-B"), "1500 24000/0 2500 0/24000 ")
		inv, st, err := fetchDocData(tenantID, "TransferInvoice", "TINV-TO-TIT-5-R1")
		if err != nil || st != "Issued" {
			t.Fatalf("invoice: status %q err %v", st, err)
		}
		get := func(k string) float64 { v, _ := parityNumber(inv[k]); return v }
		if get("taxable_value") != 2000 || get("igst") != 240 || get("cgst") != 0 || get("sgst") != 0 || get("invoice_value") != 2240 ||
			inv["supply_type"] != "Inter-state" || inv["from_gstin"] != "27AAAAA0000A1Z5" || inv["to_gstin"] != "29BBBBB0000B1Z5" {
			t.Fatalf("invoice %v", inv)
		}
		if b := transitBalance("TO-TIT-5"); b != 0 {
			t.Fatalf("1260 balance %d, want 0 once settled", b)
		}
		if _, err := receive("TO-TIT-5", "rk-tit-5", TransferReceiptLine{Sku: "TIT-JACKET", Qty: 8, LostQty: 2, ReasonCode: "RC-TIT-LOSS"}, false); err != nil {
			t.Fatalf("replay: %v", err) // posts nothing more
		}
		want("replay", entityLegs("IntercompanyTransaction", "ICT-TO-TIT-5-R1-IGST", "LE-TIT-A"), "1700 24000/0 2202 0/24000 ")
	})

	t.Run("inside one state: CGST and SGST", func(t *testing.T) {
		send("TO-TIT-6", "TIT-TROUSER", 100, "6203", "LOC-TIT-C", "LOC-TIT-D", 5)
		if _, err := receive("TO-TIT-6", "rk-tit-6", TransferReceiptLine{Sku: "TIT-TROUSER", Qty: 5}, false); err != nil {
			t.Fatalf("receive: %v", err)
		}
		// 500.00 at 12% = 60.00: 30.00 + 30.00
		want("CGST at the sender", entityLegs("IntercompanyTransaction", "ICT-TO-TIT-6-R1-CGST", "LE-TIT-C"), "1700 3000/0 2200 0/3000 ")
		want("SGST at the sender", entityLegs("IntercompanyTransaction", "ICT-TO-TIT-6-R1-SGST", "LE-TIT-C"), "1700 3000/0 2201 0/3000 ")
		want("credit at the receiver", entityLegs("IntercompanyTransaction", "ICT-TO-TIT-6-R1-CGST", "LE-TIT-D"), "1500 3000/0 2500 0/3000 ")
		if count("IntercompanyTransaction", "ICT-TO-TIT-6-R1-IGST") != 0 {
			t.Fatal("an IGST entry inside one state")
		}
	})

	t.Run("the intercompany reconciliation sees stock and GST entries, in balance", func(t *testing.T) {
		rows, err := GetIntercompanyReconciliation(tenantID, BusinessToday())
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 2 {
			t.Fatalf("reconciliation %v, want two pairs", rows)
		}
		for _, r := range rows {
			if r["in_balance"] != true {
				t.Fatalf("reconciliation row %v, want in balance", r)
			}
		}
	})

	t.Run("an entity with no GSTIN: no invoice, stock entry only", func(t *testing.T) {
		entity("LE-TIT-E", "")
		entity("LE-TIT-F", "")
		location("LOC-TIT-E", "LE-TIT-E")
		location("LOC-TIT-F", "LE-TIT-F")
		send("TO-TIT-7", "TIT-SOCK", 10, "6115", "LOC-TIT-E", "LOC-TIT-F", 2)
		if _, err := receive("TO-TIT-7", "rk-tit-7", TransferReceiptLine{Sku: "TIT-SOCK", Qty: 2}, false); err != nil {
			t.Fatalf("receive: %v", err)
		}
		if count("TransferInvoice", "TINV-TO-TIT-7-R1") != 0 || count("IntercompanyTransaction", "ICT-TO-TIT-7-R1-IGST") != 0 ||
			count("IntercompanyTransaction", "ICT-TO-TIT-7-R1") != 1 {
			t.Fatal("want the stock entry and no tax invoice")
		}
	})

	t.Run("a bad GSTIN or an unclassified item refuses the receipt, nothing is received", func(t *testing.T) {
		entity("LE-TIT-G", "00ZZZZZ0000Z1Z5") // 00 is no state (99, Centre Jurisdiction, is one)
		entity("LE-TIT-H", "29HHHHH0000H1Z5")
		location("LOC-TIT-G", "LE-TIT-G")
		location("LOC-TIT-H", "LE-TIT-H")
		send("TO-TIT-8", "TIT-BELT", 10, "4203", "LOC-TIT-G", "LOC-TIT-H", 2)
		_, err := receive("TO-TIT-8", "rk-tit-8", TransferReceiptLine{Sku: "TIT-BELT", Qty: 2}, false)
		if code(err) != "FIN-1760" || status("TO-TIT-8") != "Dispatched" || count("TransferInvoice", "TINV-TO-TIT-8-R1") != 0 {
			t.Fatalf("bad GSTIN: %v status %s, want FIN-1760 and still Dispatched", err, status("TO-TIT-8"))
		}
		send("TO-TIT-9", "TIT-TIE", 10, "", "LOC-TIT-A", "LOC-TIT-B", 2) // no hsn
		_, err = receive("TO-TIT-9", "rk-tit-9", TransferReceiptLine{Sku: "TIT-TIE", Qty: 2}, false)
		if code(err) != "FIN-1761" || status("TO-TIT-9") != "Dispatched" {
			t.Fatalf("unclassified item: %v status %s, want FIN-1761 and still Dispatched", err, status("TO-TIT-9"))
		}
	})
}
