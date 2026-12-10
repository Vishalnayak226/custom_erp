package engines

// Ask 495.24 (roadmap 482.2): closing a service ticket uses one visit of its
// contract, however many Closes arrive at once, and tickets closing together
// on one contract each count. Before the fix the ticket and the contract were
// read without locks, so tickets closing at once wrote the same count (on the
// old code three at once added one visit), and two Closes of one ticket could
// each use a visit.

import (
	"fmt"
	"testing"
	"wholeops_erp/db"
)

func TestServiceTicketCloseUsesOneVisit(t *testing.T) {
	e := fiNewEnv(t)
	contract := "SC-" + e.marker
	e.doc("ServiceContract", contract, "Active", fmt.Sprintf(`{"code":%q,"customer":"C-%s","visits_included":10,"visits_used":0}`, contract, e.marker))
	ticket := func(id string) {
		e.doc("ServiceTicket", id, "Resolved", fmt.Sprintf(`{"code":%q,"service_contract_id":%q,"status":"Resolved"}`, id, contract))
	}
	used := func() float64 {
		var n float64
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE((data->>'visits_used')::numeric, 0) FROM %s.documents WHERE doctype = 'ServiceContract' AND id = $1`, e.schema), contract).Scan(&n)
		return n
	}

	// One ticket, four Closes at once: one closes it, one visit is used.
	a := "ST-A-" + e.marker
	ticket(a)
	errs := race495(4, func(int) error { return CloseServiceTicket("default", a, "tester") })
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("%d of 4 Closes of one ticket at once succeeded, want 1 (errors: %v)", ok, errs)
	}
	if s := e.docStatus("ServiceTicket", a); s != "Closed" {
		t.Fatalf("ticket status %q, want Closed", s)
	}
	if n := used(); n != 1 {
		t.Fatalf("visits used after one ticket closed: %v, want 1", n)
	}

	// Three tickets on the contract closing at once: each visit counts.
	ids := []string{"ST-B-" + e.marker, "ST-C-" + e.marker, "ST-D-" + e.marker}
	for _, id := range ids {
		ticket(id)
	}
	for i, err := range race495(len(ids), func(i int) error { return CloseServiceTicket("default", ids[i], "tester") }) {
		if err != nil {
			t.Fatalf("close %s: %v", ids[i], err)
		}
	}
	if n := used(); n != 4 {
		t.Fatalf("visits used after three more tickets closed at once: %v, want 4", n)
	}
}
