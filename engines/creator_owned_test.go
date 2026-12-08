package engines

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"wholeops_erp/db"
)

// 370.7: a role that does not manage views lists the default for everyone,
// its own role's views and its own - never another role's or person's.
func TestColumnProfileReadFilterListsOwnRoleOnly(t *testing.T) {
	spInitDB()
	schema, err := db.GetTenantSchema("default")
	if err != nil {
		t.Fatal(err)
	}
	tag := strings.ToLower(NewDocID("t3707"))
	rows := map[string]string{
		"everyone": `{"scope":"Universal","owner":"manager1"}`,
		"cashiers": `{"scope":"Role","role":"Cashier","owner":"manager1"}`,
		"managers": `{"scope":"Role","role":"Store Manager","owner":"manager1"}`,
		"mine":     `{"scope":"Personal","owner":"cashier1"}`,
		"theirs":   `{"scope":"Personal","owner":"cashier2"}`,
	}
	defer db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.documents WHERE doctype = 'ReportColumnProfile' AND id LIKE $1`, schema), tag+"%")
	for name, data := range rows {
		if _, err := db.DB.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, 'ReportColumnProfile', $2::jsonb, 'Active', 'system')`, schema), tag+"-"+name, data); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.DB.Query(fmt.Sprintf(`SELECT id FROM %s.documents WHERE doctype = 'ReportColumnProfile' AND id LIKE $1 AND `, schema)+ColumnProfileReadFilter(2), tag+"%", "Cashier", "cashier1")
	if err != nil {
		t.Fatal(err)
	}
	defer got.Close()
	var ids []string
	for got.Next() {
		var id string
		if err := got.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, strings.TrimPrefix(id, tag+"-"))
	}
	sort.Strings(ids)
	if strings.Join(ids, ",") != "cashiers,everyone,mine" {
		t.Errorf("a cashier lists %v, want cashiers, everyone, mine", ids)
	}
}

// 276.2: every role keeps its own list and report columns, and only an admin
// or a Store Manager sets (or changes) the default for everyone.
func TestColumnProfileWriteAllowed(t *testing.T) {
	mine := map[string]interface{}{"scope": "Personal", "owner": "cashier1"}
	theirs := map[string]interface{}{"scope": "Personal", "owner": "manager1"}
	everyone := map[string]interface{}{"scope": "Universal", "owner": "manager1"}
	everyoneAsMine := map[string]interface{}{"scope": "Universal", "owner": "cashier1"}
	noOwner := map[string]interface{}{"scope": "Personal"}

	cases := []struct {
		name, role, user string
		record           map[string]interface{}
		want             bool
	}{
		{"own personal", "Cashier", "cashier1", mine, true},
		{"a new record before it is sent", "Cashier", "cashier1", nil, true},
		{"someone else's personal", "Cashier", "cashier1", theirs, false},
		{"the default for everyone", "Cashier", "cashier1", everyone, false},
		{"a default for everyone under their own name", "Cashier", "cashier1", everyoneAsMine, false},
		{"no owner", "Cashier", "cashier1", noOwner, false},
		{"no username on the session", "Cashier", "", noOwner, false},
		{"a role with no grant row", "Accountant", "acc1", map[string]interface{}{"scope": "Personal", "owner": "acc1"}, true},
		{"store manager sets the default", RoleStoreManager, "manager1", everyone, true},
		{"store manager changes anyone's", RoleStoreManager, "manager1", mine, true},
		{"full access sets the default", "Super Admin", "admin", everyone, true},
		// 370.7: a role's view is shared, so only a manager writes it.
		{"a role's view", "Cashier", "cashier1", map[string]interface{}{"scope": "Role", "role": "Cashier", "owner": "cashier1"}, false},
		{"store manager sets a role's view", RoleStoreManager, "manager1", map[string]interface{}{"scope": "Role", "role": "Cashier", "owner": "manager1"}, true},
	}
	for _, c := range cases {
		if got := ColumnProfileWriteAllowed(c.role, c.user, c.record); got != c.want {
			t.Errorf("%s: ColumnProfileWriteAllowed(%q, %q) = %v, want %v", c.name, c.role, c.user, got, c.want)
		}
	}
	if !ColumnProfileManager("Super Admin") || !ColumnProfileManager(RoleStoreManager) || ColumnProfileManager("Cashier") {
		t.Error("ColumnProfileManager: full access and Store Manager manage column profiles; a Cashier does not")
	}
}
