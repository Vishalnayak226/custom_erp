package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"wholeops_erp/db"
	"wholeops_erp/engines"
)

// Item 496.8: drafting markdown plans from aged stock answers only a role
// that may create a MarkdownPlan, and never an extension token. The drafting
// itself is tested in engines (TestAgedStockDraftsAMarkdownPlan); this test
// writes nothing.
func TestMarkdownAgedStockDraftsNeedTheCreateRight(t *testing.T) {
	db.InitDB(testConnStr())
	ask := func(role, purpose string) int {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/pim/markdowns/aged-stock-drafts", nil)
		req.Header.Set("Resolved-Tenant-ID", "default")
		req.Header.Set("Resolved-Role", role)
		req.Header.Set("Resolved-User-ID", "system")
		if purpose != "" {
			req.Header.Set("Resolved-Purpose", purpose)
		}
		rec := httptest.NewRecorder()
		handleMarkdownAgedStockDrafts(rec, req)
		return rec.Code
	}
	if code := ask(engines.RoleSuperAdmin, "extension"); code != http.StatusForbidden {
		t.Fatalf("extension token: %d, want 403", code)
	}
	if code := ask("No Such Role", ""); code != http.StatusForbidden {
		t.Fatalf("a role with no create right on MarkdownPlan: %d, want 403", code)
	}
}
