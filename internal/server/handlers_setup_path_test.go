package server

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"wholeops_erp/db"
)

// 370.10: ?try=1 on the setup path runs the sample purchase order, goods
// receipt and sale. Its results name stores and vendors, so only a role that
// may run the setup gets them; the steps alone stay open to everyone signed in.
func TestSetupPathTryIsForTheSetupRunner(t *testing.T) {
	db.InitDB(testConnStr())
	call := func(role, query string) (int, map[string]json.RawMessage) {
		r := httptest.NewRequest("GET", "/api/v1/setup/path"+query, nil)
		r.Header.Set("Resolved-Tenant-ID", "default")
		r.Header.Set("Resolved-Role", role)
		r.Header.Set("Resolved-Username", "tester")
		w := httptest.NewRecorder()
		handleSetupPath(w, r)
		var body map[string]json.RawMessage
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		return w.Code, body
	}
	if code, body := call("Cashier", ""); code != 200 || body["steps"] == nil || body["try"] != nil {
		t.Errorf("Cashier, steps only: %d %v", code, body)
	}
	if code, _ := call("Cashier", "?try=1"); code != 403 {
		t.Errorf("Cashier, try: %d, want 403", code)
	}
	code, body := call("Super Admin", "?try=1")
	var tries []map[string]interface{}
	if code != 200 || json.Unmarshal(body["try"], &tries) != nil || len(tries) != 3 {
		t.Fatalf("Super Admin, try: %d %s", code, body["try"])
	}
	for i, id := range []string{"po", "grn", "sale"} {
		if tries[i]["id"] != id || tries[i]["state"] == "" {
			t.Errorf("try %d: %v, want %s with a state", i, tries[i], id)
		}
	}
}
