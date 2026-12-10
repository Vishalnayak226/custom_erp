package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"wholeops_erp/db"
	"wholeops_erp/engines"
)

// Item 496.10: the till's bought-together chips refuse an extension token
// and answer with a list - empty when there is nothing to ask about. The
// counting itself is tested in engines (TestBoughtTogetherAtTheTill).
func TestPOSBoughtTogetherAnswersWithAList(t *testing.T) {
	db.InitDB(testConnStr())
	ask := func(purpose, query string) (int, map[string]interface{}) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/pos/bought-together"+query, nil)
		req.Header.Set("Resolved-Tenant-ID", "default")
		req.Header.Set("Resolved-Role", engines.RoleSuperAdmin)
		req.Header.Set("Resolved-User-ID", "system")
		if purpose != "" {
			req.Header.Set("Resolved-Purpose", purpose)
		}
		rec := httptest.NewRecorder()
		handlePOSBoughtTogether(rec, req)
		var out map[string]interface{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	if code, _ := ask("extension", "?store=HO&sku=X"); code != http.StatusForbidden {
		t.Fatalf("extension token: %d, want 403", code)
	}
	code, out := ask("", "?store=HO")
	if items, ok := out["items"].([]interface{}); code != http.StatusOK || !ok || len(items) != 0 {
		t.Fatalf("no item scanned: %d %v, want 200 with an empty list", code, out)
	}
}
