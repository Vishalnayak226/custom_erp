package engines

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"wholeops_erp/db"
)

// 481.1b: a Purchase to Store job follows several receipts and transfers to
// the end. The job made one transfer and treated it as the end, so units
// received after it (7 of 9 now, 2 later) could not be sent from the job.
// Now each receipt's new units go on a later wave, a cancelled wave gives its
// units back, two clicks make one wave, and a short-closed PO ends the job
// with what came.
func TestPurchaseToStoreJobInWaves(t *testing.T) {
	tenantID, schema, insert := stage140Tenant(t)
	for _, l := range []string{"PW-WH", "PW-ST"} {
		insert(l, "Location", "Active", "system", map[string]interface{}{"code": l, "name": "Loc " + l, "state": "Karnataka", "type": "Store"})
	}
	insert("PW-V", "Vendor", "Active", "system", map[string]interface{}{"code": "PW-V", "name": "Vendor PW", "state": "Karnataka", "status": "Active"})
	for _, sku := range []string{"PW-A", "PW-B"} {
		insert("ITEM-"+sku, "Item", "Active", "system", map[string]interface{}{"code": sku, "name": "Item " + sku, "gst_rate": 18.0, "hsn_code": "1234",
			"standard_cost": 60.0, "tax_treatment": "Taxable", "status": "Active", "item_type": "Product"})
	}
	in := PurchaseJobInput{Vendor: "PW-V", Warehouse: "PW-WH", Store: "PW-ST", FileName: "waves.csv"}
	start := func(file string) (jobID, poID string) {
		t.Helper()
		p, err := PurchaseJobFromFile(tenantID, "buyer", in, strings.NewReader(file), false)
		if err != nil || p.Job == nil {
			t.Fatalf("start: %v %+v", err, p)
		}
		if _, err := db.DB.Exec("UPDATE "+schema+".documents SET status = 'Approved' WHERE id = $1", p.Job.POID); err != nil {
			t.Fatal(err)
		}
		return p.Job.ID, p.Job.POID
	}
	grn := func(id, poID string, lines ...map[string]interface{}) {
		t.Helper()
		raw, _ := json.Marshal(lines)
		insert(id, "GRN", "Approved", "keeper", map[string]interface{}{"code": id, "po_id": poID, "received_items": string(raw)})
	}
	job := func(id string) (send, recv, receive PurchaseJobStep, next string) {
		t.Helper()
		j, err := GetPurchaseJob(tenantID, id)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range j.Steps {
			switch s.Key {
			case "transfer":
				send = s
			case "store":
				recv = s
			case "receive":
				receive = s
			}
		}
		return send, recv, receive, j.Next
	}
	type wave struct {
		id, run, status string
		skus            map[string]int
	}
	waves := func(jobID string) []wave {
		t.Helper()
		rows, err := db.DB.Query("SELECT id, data->>'allocation_run_id', status, data->>'items' FROM "+schema+".documents WHERE doctype = 'TransferOrder' AND split_part(data->>'allocation_run_id', '/', 1) = $1 ORDER BY created_at, id", jobID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []wave
		for rows.Next() {
			w := wave{skus: map[string]int{}}
			var items string
			if err := rows.Scan(&w.id, &w.run, &w.status, &items); err != nil {
				t.Fatal(err)
			}
			ls, _ := parseTransferItems(items)
			for _, l := range ls {
				w.skus[l.Sku] += l.Qty
			}
			out = append(out, w)
		}
		return out
	}
	set := func(id, status string) {
		t.Helper()
		if _, err := db.DB.Exec("UPDATE "+schema+".documents SET status = $1 WHERE id = $2", status, id); err != nil {
			t.Fatal(err)
		}
	}
	make1 := func(jobID string) {
		t.Helper()
		if _, err := MakePurchaseJobTransfer(tenantID, "keeper", jobID); err != nil {
			t.Fatalf("make transfer: %v", err)
		}
	}

	// 9 ordered, all for the store. The first receipt brings 7; they go and
	// arrive. The job waits on the vendor, with nothing to send.
	jobID, poID := start("sku,qty\nPW-A,6\nPW-B,3\n")
	grn("GRN-PW-1", poID, map[string]interface{}{"sku": "PW-A", "qty": 6, "accepted_qty": 6}, map[string]interface{}{"sku": "PW-B", "qty": 1, "accepted_qty": 1})
	make1(jobID)
	w := waves(jobID)
	if len(w) != 1 || w[0].run != jobID || w[0].skus["PW-A"] != 6 || w[0].skus["PW-B"] != 1 {
		t.Fatalf("first wave: %+v", w)
	}
	set(w[0].id, "Received")
	send, recv, receive, next := job(jobID)
	if !send.Done || !recv.Done || send.Qty != "7 of 9 units" || receive.Done || !strings.HasPrefix(next, "Receive at Loc PW-WH") {
		t.Fatalf("7 of 9 sent and received: send %+v, store %+v, next %q", send, recv, next)
	}

	// The second receipt brings the last 2: the job offers them, and two
	// clicks at once make one more transfer.
	grn("GRN-PW-2", poID, map[string]interface{}{"sku": "PW-B", "qty": 2, "accepted_qty": 2})
	send, recv, _, _ = job(jobID)
	if send.Done || recv.Done || send.Action != "make-transfer" || send.Qty != "7 of 9 units · 2 ready" {
		t.Fatalf("2 more received: send %+v, store %+v", send, recv)
	}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); make1(jobID) }()
	}
	wg.Wait()
	if w = waves(jobID); len(w) != 2 || w[1].run != jobID+"/2" || len(w[1].skus) != 1 || w[1].skus["PW-B"] != 2 {
		t.Fatalf("second wave, two clicks: %+v", w)
	}

	// Cancelled before dispatch: its 2 units come back to the job and go on
	// a new wave, never on the cancelled one's run.
	set(w[1].id, "Cancelled")
	if send, _, _, _ = job(jobID); send.Action != "make-transfer" || send.Qty != "7 of 9 units · 2 ready" {
		t.Fatalf("after the cancel: %+v", send)
	}
	make1(jobID)
	if w = waves(jobID); len(w) != 3 || w[2].run != jobID+"/3" || w[2].skus["PW-B"] != 2 {
		t.Fatalf("third wave: %+v", w)
	}
	set(w[2].id, "Dispatched")
	if send, recv, _, _ = job(jobID); !send.Done || recv.Done || recv.Status != "On the way" || send.Qty != "9 of 9 units" {
		t.Fatalf("third wave on the way: send %+v, store %+v", send, recv)
	}
	set(w[2].id, "Received")
	send, recv, receive, next = job(jobID)
	if !send.Done || !recv.Done || !receive.Done || next != "" || recv.Qty != "9 of 9 units" {
		t.Fatalf("all 9 at the store: send %+v, store %+v, receive %+v, next %q", send, recv, receive, next)
	}
	// Against stock and the PO: what the live waves carry per SKU is what
	// the receipts put in, never more than was ordered.
	carried := map[string]int{}
	for _, x := range w {
		if x.status != "Cancelled" {
			for sku, q := range x.skus {
				carried[sku] += q
			}
		}
	}
	if carried["PW-A"] != 6 || carried["PW-B"] != 3 {
		t.Fatalf("live waves carry %v; received A 6, B 3", carried)
	}
	if make1(jobID); len(waves(jobID)) != 3 {
		t.Fatal("a click with nothing left made a transfer")
	}
	for _, l := range mustListPurchaseJobs(t, tenantID) {
		if l.ID == jobID && l.TransferStatus != "Received" {
			t.Errorf("list row reads the latest wave: %+v", l)
		}
	}

	// Short-closed: 4 ordered, 3 came. The PO is closed short; the job ends
	// once those 3 reach the store, and says 1 is short.
	job2, po2 := start("sku,qty\nPW-A,4\n")
	grn("GRN-PW-3", po2, map[string]interface{}{"sku": "PW-A", "qty": 3, "accepted_qty": 3})
	make1(job2)
	set(waves(job2)[0].id, "Received")
	set(po2, "Short Closed")
	send, recv, receive, next = job(job2)
	if !receive.Done || !send.Done || !recv.Done || next != "" || send.Qty != "3 of 4 units · 1 short" {
		t.Fatalf("short-closed: receive %+v, send %+v, store %+v, next %q", receive, send, recv, next)
	}
}

func mustListPurchaseJobs(t *testing.T, tenantID string) []*PurchaseJob {
	t.Helper()
	list, err := ListPurchaseJobs(tenantID)
	if err != nil {
		t.Fatal(err)
	}
	return list
}
