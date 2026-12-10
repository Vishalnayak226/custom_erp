package engines

import (
	"fmt"
	"testing"

	"wholeops_erp/db"
)

// 472.6: a client made before the change has the shipped Cashier role on
// read-only customers; the heal lists it, Run heal adds create (not edit or
// delete) through ChangeRoleGrants - so it leaves an evidence row - and the
// heal is Done after. A client that changed the Cashier's customer rights
// itself has nothing to heal.
func TestDataHealCashierAddsCustomers(t *testing.T) {
	t.Skip("472.6 is held out of dataHeals() until 497.2 stops the heal strip's late jump")
	tenant, schema := healTestTenant(t)
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.DB.Exec(fmt.Sprintf(q, schema), args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	rights := func() string {
		t.Helper()
		var r string
		if err := db.DB.QueryRow(fmt.Sprintf(`SELECT allow_read::text || allow_create::text || allow_update::text || allow_delete::text
			FROM %s.role_permissions WHERE role = 'Cashier' AND doctype_name = 'Customer'`, schema)).Scan(&r); err != nil {
			t.Fatalf("rights: %v", err)
		}
		return r
	}
	state := func() HealState {
		t.Helper()
		list, err := ListHeals(tenant)
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range list {
			if h.ID == healCashierCustomers {
				return h
			}
		}
		t.Fatal("the heal is not listed")
		return HealState{}
	}
	// As shipped before 472.6: see only.
	exec(`INSERT INTO %s.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete) VALUES ('Cashier', 'Customer', TRUE, FALSE, FALSE, FALSE)
		ON CONFLICT (role, doctype_name) DO UPDATE SET allow_read = TRUE, allow_create = FALSE, allow_update = FALSE, allow_delete = FALSE`)
	if st := state(); st.Status != HealStatusWaiting || st.Count != 1 || st.Item != "472.6" {
		t.Fatalf("waiting on the Cashier role: %+v", st)
	}
	_, recs, err := HealRecords(tenant, healCashierCustomers)
	if err != nil || len(recs) != 1 || recs[0].ID != "Cashier" || recs[0].Proposed != "See and add" {
		t.Fatalf("records: %+v %v", recs, err)
	}
	res, err := RunHeal(tenant, healCashierCustomers, "tester", nil)
	if err != nil || res.Fixed != 1 {
		t.Fatalf("run: %+v %v", res, err)
	}
	if r := rights(); r != "truetruefalsefalse" {
		t.Errorf("Cashier on Customer after the heal: %s, want see and add only", r)
	}
	var evidence int
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.role_grant_changes WHERE role = 'Cashier' AND changed_by = 'data_healer'`, schema)).Scan(&evidence)
	if evidence != 1 {
		t.Errorf("the change has its evidence row: %d", evidence)
	}
	if st := state(); st.Status != HealStatusDone {
		t.Errorf("the heal is Done after its run: %+v", st)
	}

	// Another client changed the Cashier's customer rights itself: nothing to heal.
	tenant2, schema2 := healTestTenant(t)
	if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.role_permissions SET allow_read = TRUE, allow_create = FALSE, allow_update = TRUE WHERE role = 'Cashier' AND doctype_name = 'Customer'`, schema2)); err != nil {
		t.Fatal(err)
	}
	list, err := ListHeals(tenant2)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range list {
		if h.ID == healCashierCustomers && h.Status == HealStatusWaiting {
			t.Errorf("a changed Cashier role is left as the client chose: %+v", h)
		}
	}
}
