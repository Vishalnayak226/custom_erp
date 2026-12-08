package engines

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"testing"

	"wholeops_erp/db"
)

// 474.8: Purchase to Store end to end on a throwaway client. A file with bad
// rows starts nothing and names row, column and reason; a good file makes one
// Draft PO through the PO's save rules; the same file again (and twice at
// once) opens the first job; the steps follow the PO, its posted receipt, the
// one Draft transfer of what is in stock and that transfer's receipt.
func TestPurchaseToStoreJob(t *testing.T) {
	tenantID, schema, insert := stage140Tenant(t)
	for _, l := range []string{"PJ-WH", "PJ-ST"} {
		insert(l, "Location", "Active", "system", map[string]interface{}{"code": l, "name": "Loc " + l, "state": "Karnataka", "type": "Store"})
	}
	insert("PJ-V", "Vendor", "Active", "system", map[string]interface{}{"code": "PJ-V", "name": "Vendor PJ", "state": "Karnataka", "status": "Active"})
	for _, sku := range []string{"PJ-A", "PJ-B"} {
		insert("ITEM-"+sku, "Item", "Active", "system", map[string]interface{}{"code": sku, "name": "Item " + sku, "gst_rate": 18.0, "hsn_code": "1234",
			"standard_cost": 60.0, "tax_treatment": "Taxable", "status": "Active", "item_type": "Product"})
	}
	count := func(q string, args ...interface{}) (n int) {
		t.Helper()
		if err := db.DB.QueryRow(q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	pos := func() int {
		return count("SELECT COUNT(*) FROM " + schema + ".documents WHERE doctype = 'PurchaseOrder'")
	}
	in := PurchaseJobInput{Vendor: "PJ-V", Warehouse: "PJ-WH", Store: "PJ-ST", FileName: "order.csv"}

	// Bad rows: every problem named, nothing made.
	bad := "SKU,Qty,Price,Store qty\nNO-SUCH,2,,\nPJ-A,1.5,,\nPJ-B,3,abc,\nPJ-A,4,,\nPJ-B,2,,5\n"
	p, err := PurchaseJobFromFile(tenantID, "buyer", in, strings.NewReader(bad), true)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"2 SKU": true, "3 Qty": true, "4 Price": true, "6 Store qty": true}
	got := map[string]bool{}
	for _, x := range p.Problems {
		got[strconv.Itoa(x.Row)+" "+x.Column] = true
	}
	for k := range want {
		if !got[k] {
			t.Errorf("no problem for row/column %s in %+v", k, p.Problems)
		}
	}
	// Row 3's SKU is good though its quantity is not, so row 5 repeats it.
	if !got["5 SKU"] {
		t.Errorf("the repeated SKU on row 5 is not named: %+v", p.Problems)
	}
	if _, err := PurchaseJobFromFile(tenantID, "buyer", in, strings.NewReader(bad), false); err == nil || pos() != 0 {
		t.Fatalf("a file with bad rows started: %v, %d PO(s)", err, pos())
	}
	// Store quantities with no store chosen.
	noStore := in
	noStore.Store = ""
	if p, _ := PurchaseJobFromFile(tenantID, "buyer", noStore, strings.NewReader("SKU,Qty,Store qty\nPJ-A,5,2\n"), true); len(p.Problems) != 1 || p.Problems[0].Column != "Store" {
		t.Errorf("store quantities with no store: %+v", p.Problems)
	}

	// A PO rule's refusal (an item with no HSN code) is named at Check, on its row.
	insert("ITEM-PJ-N", "Item", "Active", "system", map[string]interface{}{"code": "PJ-N", "name": "No HSN", "gst_rate": 18.0,
		"standard_cost": 10.0, "tax_treatment": "Taxable", "status": "Active", "item_type": "Product"})
	if p, err := PurchaseJobFromFile(tenantID, "buyer", in, strings.NewReader("SKU,Qty\nPJ-A,1\nPJ-N,2\n"), true); err != nil || len(p.Problems) != 1 || p.Problems[0].Row != 3 || p.Problems[0].Column != "SKU" {
		t.Errorf("a PO rule's refusal at Check: %v %+v", err, p)
	}
	if pos() != 0 {
		t.Fatalf("Check made %d PO(s)", pos())
	}

	// A good file: the preview, then one Draft PO.
	good := "sku,qty,price,store qty\nPJ-A,10,50,4\nPJ-B,5,,\n"
	p, err = PurchaseJobFromFile(tenantID, "buyer", in, strings.NewReader(good), true)
	if err != nil || len(p.Problems) != 0 || len(p.Rows) != 2 || p.Units != 15 || p.StoreUnits != 9 {
		t.Fatalf("preview: %v %+v", err, p)
	}
	p, err = PurchaseJobFromFile(tenantID, "buyer", in, strings.NewReader(good), false)
	if err != nil || p.Job == nil || p.Existing || pos() != 1 {
		t.Fatalf("start: %v %+v, %d PO(s)", err, p, pos())
	}
	jobID, poID := p.Job.ID, p.Job.POID
	po, status, err := fetchDocData(tenantID, "PurchaseOrder", poID)
	if err != nil || status != "Draft" || str(po, "purchase_job_id") != jobID || str(po, "vendor") != "PJ-V" || str(po, "location") != "PJ-WH" {
		t.Fatalf("PO %s: %v %s %+v", poID, err, status, po)
	}
	lines, _ := parsePOLineMaps(str(po, "items"))
	if len(lines) != 2 || strField(lines[0], "sku") != "PJ-A" || numFromInterface(lines[0]["rate"]) != 50 || numFromInterface(lines[1]["qty"]) != 5 {
		t.Fatalf("PO lines: %+v", lines)
	}

	// Replay: the same file opens the first job, as an .xlsx too.
	if p, err := PurchaseJobFromFile(tenantID, "buyer", in, strings.NewReader(good), false); err != nil || !p.Existing || p.Job.ID != jobID || pos() != 1 {
		t.Fatalf("replay: %v %+v, %d PO(s)", err, p, pos())
	}
	book, err := WriteXLSXBook([]XLSXSheet{{Name: "Order", Rows: [][]XLSXCell{
		{{Text: "SKU"}, {Text: "Qty"}, {Text: "Price"}, {Text: "Store qty"}},
		{{Text: "PJ-A"}, {Num: 10, IsNum: true}, {Num: 50, IsNum: true}, {Num: 4, IsNum: true}},
		{{Text: "PJ-B"}, {Num: 5, IsNum: true}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if p, err := PurchaseJobFromFile(tenantID, "buyer", in, bytes.NewReader(book), false); err != nil || !p.Existing || p.Job.ID != jobID || pos() != 1 {
		t.Fatalf("the same rows as .xlsx: %v %+v, %d PO(s)", err, p, pos())
	}
	// Two starts of a new file at the same moment make one job and one PO.
	other := "SKU,Qty\nPJ-B,7\n"
	var wg sync.WaitGroup
	ids := make([]string, 2)
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if p, err := PurchaseJobFromFile(tenantID, "buyer", noStore, strings.NewReader(other), false); err == nil && p.Job != nil {
				ids[i] = p.Job.ID
			}
		}(i)
	}
	wg.Wait()
	if ids[0] == "" || ids[0] != ids[1] || pos() != 2 || count("SELECT COUNT(*) FROM "+schema+".purchase_jobs") != 2 {
		t.Fatalf("two starts at once: jobs %v, %d PO(s)", ids, pos())
	}

	// The steps, read from the documents.
	stepOf := func(j *PurchaseJob, key string) PurchaseJobStep {
		for _, s := range j.Steps {
			if s.Key == key {
				return s
			}
		}
		t.Fatalf("no step %s in %+v", key, j.Steps)
		return PurchaseJobStep{}
	}
	j, err := GetPurchaseJob(tenantID, jobID)
	if err != nil || len(j.Steps) != 4 || j.Steps[0].Done || j.Steps[0].Action != "po" || !strings.HasPrefix(j.Next, "Purchase order") {
		t.Fatalf("new job: %v %+v", err, j)
	}
	if s := stepOf(j, "transfer"); s.Action != "" || s.Status != "Not made" {
		t.Errorf("nothing received, yet the transfer step offers %q (%s)", s.Action, s.Status)
	}
	if _, err := MakePurchaseJobTransfer(tenantID, "keeper", jobID); err == nil {
		t.Error("a transfer was made before anything was received")
	}

	// Approved, and part received on a posted receipt.
	if _, err := db.DB.Exec("UPDATE "+schema+".documents SET status = 'Approved' WHERE id = $1", poID); err != nil {
		t.Fatal(err)
	}
	got1, _ := json.Marshal([]map[string]interface{}{{"sku": "PJ-A", "qty": 10, "accepted_qty": 10}, {"sku": "PJ-B", "qty": 3, "accepted_qty": 3}})
	insert("GRN-PJ-1", "GRN", "Approved", "keeper", map[string]interface{}{"code": "GRN-PJ-1", "po_id": poID, "received_items": string(got1)})
	j, _ = GetPurchaseJob(tenantID, jobID)
	if s := stepOf(j, "receive"); !j.Steps[0].Done || s.Done || s.Status != "Part received" || s.Qty != "13 of 15 units" || s.Action != "receive" {
		t.Fatalf("part received: %+v", s)
	}
	if s := stepOf(j, "transfer"); s.Action != "make-transfer" || s.Qty != "7 of 9 units ready" {
		t.Fatalf("transfer step: %+v", s)
	}

	// The transfer: the store's share of what is in stock, made once.
	if j, err = MakePurchaseJobTransfer(tenantID, "keeper", jobID); err != nil {
		t.Fatal(err)
	}
	if _, err = MakePurchaseJobTransfer(tenantID, "keeper", jobID); err != nil {
		t.Fatal(err)
	}
	tos := count("SELECT COUNT(*) FROM "+schema+".documents WHERE doctype = 'TransferOrder' AND data->>'allocation_run_id' = $1", jobID)
	var toID, items, from, to string
	_ = db.DB.QueryRow("SELECT id, data->>'items', data->>'from_warehouse', data->>'to_warehouse' FROM "+schema+".documents WHERE doctype = 'TransferOrder' AND data->>'allocation_run_id' = $1", jobID).Scan(&toID, &items, &from, &to)
	sent := map[string]int{}
	if ls, err := parseTransferItems(items); err == nil {
		for _, l := range ls {
			sent[l.Sku] += l.Qty
		}
	}
	if tos != 1 || from != "PJ-WH" || to != "PJ-ST" || len(sent) != 2 || sent["PJ-A"] != 4 || sent["PJ-B"] != 3 {
		t.Fatalf("%d transfer(s): %s %s -> %s %s", tos, toID, from, to, items)
	}
	if s := stepOf(j, "transfer"); s.Status != "Draft" || s.Done || s.Action != "transfers" || s.Qty != "7 of 9 units" {
		t.Fatalf("draft transfer step: %+v", s)
	}
	for _, c := range []struct{ status, send, recv string }{{"Dispatched", "Dispatched", "On the way"}, {"Received", "Received", "Received"}} {
		if _, err := db.DB.Exec("UPDATE "+schema+".documents SET status = $1 WHERE id = $2", c.status, toID); err != nil {
			t.Fatal(err)
		}
		j, _ = GetPurchaseJob(tenantID, jobID)
		if s, r := stepOf(j, "transfer"), stepOf(j, "store"); !s.Done || s.Status != c.send || r.Status != c.recv {
			t.Fatalf("transfer %s: send %+v, receive %+v", c.status, s, r)
		}
	}
	if !stepOf(j, "store").Done || j.Next != "Receive at Loc PJ-WH · Warehouse · Loc PJ-WH" {
		t.Errorf("after the store receives, next = %q", j.Next)
	}

	list, err := ListPurchaseJobs(tenantID)
	if err != nil || len(list) != 2 {
		t.Fatalf("list: %v %d", err, len(list))
	}
	for _, l := range list {
		if l.ID == jobID && (l.POStatus != "Approved" || l.TransferStatus != "Received" || l.VendorName != "Vendor PJ" || l.Units != 15) {
			t.Errorf("list row: %+v", l)
		}
	}
	if _, err := GetPurchaseJob(tenantID, "PJ-NOPE"); err == nil {
		t.Error("a job that does not exist was read")
	}
}
