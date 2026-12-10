package engines

import (
	"strings"
	"testing"
	"wholeops_erp/db"
)

// 496.15: the service desk reads every open ticket's status history in one
// query. Each ticket still gets only its own lines - new ones by the entity
// columns, old one-row-per-field ones by the id they end with - and an old
// line from before a ticket existed is not its history.
func TestServiceDeskHistoriesInOneRead(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	first, err := CreateServiceTicket(tenantID, "Acme", "Pump leaking", "High", "", "", "", "", "desk1")
	if err != nil {
		t.Fatal(err)
	}
	if err := AssignServiceTicket(tenantID, first, "tech1"); err != nil {
		t.Fatal(err)
	}
	second, err := CreateServiceTicket(tenantID, "Beta", "Noise", "Low", "", "", "", "", "desk1")
	if err != nil {
		t.Fatal(err)
	}
	if err := AssignServiceTicket(tenantID, second, "tech2"); err != nil {
		t.Fatal(err)
	}
	old := func(id, from, to, when string) {
		t.Helper()
		if _, err := db.DB.Exec(`INSERT INTO `+schema+`.audit_logs (user_id, action, status, details, created_at)
			VALUES ('tech2', 'UPDATE_ServiceTicket', 'SUCCESS', $1, `+when+`)`,
			`Field "status" modified from "`+from+`" to "`+to+`" for Document ID: `+id); err != nil {
			t.Fatalf("old-style line: %v", err)
		}
	}
	old(second, "Assigned", "InProgress", "CURRENT_TIMESTAMP")
	old(first, "Draft", "Cancelled", "CURRENT_TIMESTAMP - INTERVAL '3 days'")

	desk, err := ServiceDesk(tenantID, "tech1", false)
	if err != nil || len(desk) != 2 {
		t.Fatalf("desk: %v %v", desk, err)
	}
	changes := map[string]string{}
	for _, row := range desk {
		var got []string
		for _, h := range row["history"].([]map[string]interface{}) {
			got = append(got, h["change"].(string))
		}
		changes[row["id"].(string)] = strings.Join(got, " | ")
	}
	if want := `from "Draft" to "Assigned"`; changes[first] != want {
		t.Errorf("first ticket history = %q, want %q (its own line only, not the line from before it existed)", changes[first], want)
	}
	if want := `from "Draft" to "Assigned" | from "Assigned" to "InProgress"`; changes[second] != want {
		t.Errorf("second ticket history = %q, want %q (new line, then the old-style line)", changes[second], want)
	}
}
