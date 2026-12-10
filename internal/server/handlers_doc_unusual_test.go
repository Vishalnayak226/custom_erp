package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"wholeops_erp/db"
	"wholeops_erp/engines"
)

// Item 496.6: the save-warning question answers only a role that may read,
// create or change the doctype (its warnings quote earlier documents), never
// an extension token, and always with a list - empty when there is nothing
// to say or the doctype has no check.
func TestUnusualValueCheckAnswersOnlyWhoMaySeeTheDoctype(t *testing.T) {
	db.InitDB(testConnStr())
	ask := func(role, purpose, body string) (int, map[string]interface{}) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/unusual-values/check", bytes.NewReader([]byte(body)))
		req.Header.Set("Resolved-Tenant-ID", "default")
		req.Header.Set("Resolved-Role", role)
		req.Header.Set("Resolved-User-ID", "system")
		if purpose != "" {
			req.Header.Set("Resolved-Purpose", purpose)
		}
		rec := httptest.NewRecorder()
		handleDocUnusualCheck(rec, req)
		var out map[string]interface{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	po := `{"doctype":"PurchaseOrder","doc":{"vendor":"X","items":"[]"}}`

	if code, _ := ask(engines.RoleSuperAdmin, "extension", po); code != http.StatusForbidden {
		t.Fatalf("extension token: %d, want 403", code)
	}
	if code, _ := ask("No Such Role", "", po); code != http.StatusForbidden {
		t.Fatalf("a role with no right on PurchaseOrder: %d, want 403", code)
	}
	if code, _ := ask(engines.RoleSuperAdmin, "", `{"doctype":"PurchaseOrder"}`); code != http.StatusUnprocessableEntity {
		t.Fatalf("no doc: %d, want 422", code)
	}
	for _, body := range []string{po, `{"doctype":"Item","doc":{}}`} {
		code, out := ask(engines.RoleSuperAdmin, "", body)
		if w, ok := out["warnings"].([]interface{}); code != http.StatusOK || !ok || len(w) != 0 {
			t.Fatalf("%s: %d %v, want 200 with an empty list", body, code, out)
		}
	}
}
