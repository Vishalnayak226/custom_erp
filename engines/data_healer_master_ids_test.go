package engines

import (
	"fmt"
	"testing"

	"wholeops_erp/db"
)

func masterIDHealState(t *testing.T, tenant string) HealState {
	t.Helper()
	heals, err := ListHeals(tenant)
	if err != nil {
		t.Fatalf("ListHeals: %v", err)
	}
	for _, h := range heals {
		if h.ID == healMasterIDs {
			return h
		}
	}
	t.Fatal("the master-id heal is not listed")
	return HealState{}
}

// 517.1: a Master record with a generated id gets its code as id, only when
// nothing points at it, only when a client runs it, and again when one frees up.
func TestDataHealMasterIDs(t *testing.T) {
	tenant, schema := healTestTenant(t)
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.DB.Exec(fmt.Sprintf(q, schema), args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO %s.doctype_meta (name, module, module_key, document_type) VALUES
		('MIDThing', 'Master Data', 'master_data', 'Master'), ('MIDOrder', 'Master Data', 'master_data', 'Transaction')
		ON CONFLICT (name) DO NOTHING`)
	uuid := func(n int) string { return fmt.Sprintf("0b5c2f1e-517a-4000-8000-%012d", n) }
	thing := func(id, code, name string) {
		healSeed(t, schema, "MIDThing", id, map[string]interface{}{"code": code, "name": name, "id": id})
	}
	free, dup1, dup2 := uuid(1), uuid(5), uuid(6)
	used, usedTable, clash, gone := uuid(2), uuid(3), uuid(4), uuid(7)
	thing(free, "MID-FREE", "Free one") // its CREATE audit row names it: a log, not a pointer
	thing(used, "MID-USED", "Named by an order")
	healSeed(t, schema, "MIDOrder", "MIDO-1", map[string]interface{}{"lines": []interface{}{map[string]interface{}{"thing": used}}})
	thing(usedTable, "MID-TABLE", "Named by a table")
	exec(`INSERT INTO %s.pim_products (design, source) VALUES ($1, 'Test')`, usedTable)
	thing(clash, "MID-TAKEN", "Code taken")
	healSeed(t, schema, "MIDOrder", "MID-TAKEN", map[string]interface{}{})
	thing(dup1, "MID-DUP", "First of two")
	thing(dup2, "MID-DUP", "Second of two")
	thing(gone, "MID-GONE", "Removed")
	exec(`UPDATE %s.documents SET deleted_at = CURRENT_TIMESTAMP WHERE id = $1`, gone)
	thing("IA-MID", "MID-IA", "Built id")                                               // not a generated id
	thing(uuid(8), " MID-SPACE", "Bad code")                                            // cannot be an id
	healSeed(t, schema, "MIDOrder", uuid(9), map[string]interface{}{"code": "MID-TXN"}) // not a Master

	st := masterIDHealState(t, tenant)
	if st.Status != HealStatusWaiting || st.Count != 2 || !st.Repeatable || !st.ReadOnly || len(st.Doctypes) != 0 {
		t.Fatalf("want the heal waiting on 2 records, repeatable, read-only, holding no form: %+v", st)
	}
	_, recs, err := HealRecords(tenant, healMasterIDs)
	if err != nil {
		t.Fatalf("HealRecords: %v", err)
	}
	if len(recs) != 2 || recs[0].ID != free || recs[0].Proposed != "MID-FREE" || recs[0].Current != free || recs[0].Label != "Free one" ||
		recs[0].Doctype != "MIDThing" || recs[1].ID != dup1 || recs[1].Proposed != "MID-DUP" {
		t.Fatalf("want the free record and the first of two, in age order: %+v", recs)
	}

	res, err := RunHeal(tenant, healMasterIDs, "tester", nil)
	if err != nil || res.Fixed != 2 || res.AlreadyDone {
		t.Fatalf("RunHeal: %+v %v", res, err)
	}
	var doctype, dataID, reason, by string
	var version int
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT doctype, data->>'id', COALESCE(edit_reason, ''), COALESCE(updated_by, ''), COALESCE(version, 0) FROM %s.documents WHERE id = 'MID-FREE'`, schema)).
		Scan(&doctype, &dataID, &reason, &by, &version); err != nil {
		t.Fatalf("the moved record: %v", err)
	}
	if doctype != "MIDThing" || dataID != "MID-FREE" || reason == "" || by != "tester" || version < 1 {
		t.Fatalf("moved record: type %q, data id %q, reason %q, by %q, version %d", doctype, dataID, reason, by, version)
	}
	count := func(where string, args ...interface{}) int {
		t.Helper()
		var n int
		if err := db.DB.QueryRow(fmt.Sprintf(`SELECT count(*) FROM %s.documents WHERE `+where, schema), args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(`id = ANY($1::text[])`, "{"+free+","+dup1+"}"); n != 0 {
		t.Fatalf("%d old ids still there", n)
	}
	if n := count(`id = ANY($1::text[])`, "{"+used+","+usedTable+","+clash+","+dup2+","+gone+"}"); n != 5 {
		t.Fatalf("want the 5 left records unmoved, found %d", n)
	}
	if n := count(`id = 'MID-DUP' AND data->>'name' = 'First of two'`); n != 1 {
		t.Fatal("the first of two did not take the code")
	}

	// Nothing left: done for now, and a second run moves nothing.
	if st := masterIDHealState(t, tenant); st.Status != HealStatusDone || st.Count != 0 {
		t.Fatalf("after the run: %+v", st)
	}
	if res, err := RunHeal(tenant, healMasterIDs, "tester", nil); err != nil || res.Fixed != 0 {
		t.Fatalf("second run: %+v %v", res, err)
	}

	// The order that named one goes: that record is free and the heal waits again.
	exec(`DELETE FROM %s.documents WHERE id = 'MIDO-1'`)
	if st := masterIDHealState(t, tenant); st.Status != HealStatusWaiting || st.Count != 1 {
		t.Fatalf("after its order went: %+v", st)
	}
}
