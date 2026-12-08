package engines

import (
	"testing"
	"wholeops_erp/db"
)

// 483.9: a wave assignment of tasks and transfers is one change. A refused
// transfer used to come after the tasks were already tagged and committed,
// and the caller was told only of the refusal.
func TestWaveAssignMixedBatchIsAllOrNothing(t *testing.T) {
	tenantID, schema, insert := stage140Tenant(t)
	const loc, store = "WA9", "WA9-STORE"
	insert(loc, "Location", "Active", "system", map[string]interface{}{"code": loc, "name": "WA9", "type": "Warehouse"})
	task := func(id, status string) {
		insert(id, "FulfillmentTask", status, "system", map[string]interface{}{"location_code": loc,
			"items": []interface{}{map[string]interface{}{"sku": "WA9-SKU", "qty": 1}}})
	}
	task("FT-WA9-0", "Pending")
	task("FT-WA9-1", "Pending")
	task("FT-WA9-DONE", "Dispatched")
	insert("TO-WA9-OK", "TransferOrder", "Approved", "system", map[string]interface{}{"from_warehouse": loc, "to_warehouse": store, "status": "Approved", "items": "[]"})
	insert("TO-WA9-DRAFT", "TransferOrder", "Draft", "system", map[string]interface{}{"from_warehouse": loc, "to_warehouse": store, "items": "[]"})
	if err := SetSetting(tenantID, TransferWavesSetting, "true", "test"); err != nil {
		t.Fatal(err)
	}
	wid, _, err := CreateWave(tenantID, loc, "", []string{"FT-WA9-0"}, "Manual", "system")
	if err != nil {
		t.Fatal(err)
	}
	waveOf := func(id string) (w string) {
		_ = db.DB.QueryRow(`SELECT COALESCE(data->>'wave_id', '') FROM `+schema+`.documents WHERE id = $1`, id).Scan(&w)
		return
	}

	// The second transfer is a Draft: nothing in the request changes.
	_, err = AssignToWave(tenantID, wid, []string{"FT-WA9-1", "FT-WA9-DONE"}, []string{"TO-WA9-OK", "TO-WA9-DRAFT"}, "system")
	if ve, ok := err.(*ValidationError); !ok || ve.Code != "STOCKT-0491" {
		t.Fatalf("a Draft transfer in the batch: %v, want STOCKT-0491", err)
	}
	for _, id := range []string{"FT-WA9-1", "TO-WA9-OK"} {
		if w := waveOf(id); w != "" {
			t.Fatalf("%s joined wave %s although the request was refused", id, w)
		}
	}

	// Corrected and sent again, twice: everything joins once, the finished
	// task is named, and a repeat changes nothing more.
	for round := 1; round <= 2; round++ {
		res, err := AssignToWave(tenantID, wid, []string{"FT-WA9-1", "FT-WA9-DONE"}, []string{"TO-WA9-OK"}, "system")
		if err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		if res.Tasks != 1 || res.Transfers != 1 || len(res.Skipped) != 1 || res.Skipped[0] != "FT-WA9-DONE" {
			t.Fatalf("round %d: %+v, want 1 task, 1 transfer, FT-WA9-DONE skipped", round, res)
		}
	}
	for _, id := range []string{"FT-WA9-0", "FT-WA9-1", "TO-WA9-OK"} {
		if w := waveOf(id); w != wid {
			t.Fatalf("%s is in wave %q, want %s", id, w, wid)
		}
	}
	if w := waveOf("FT-WA9-DONE"); w != "" {
		t.Fatalf("the dispatched task joined wave %s", w)
	}
}
