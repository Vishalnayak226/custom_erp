package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"wholeops_erp/db"
	"wholeops_erp/engines"
)

// 483.2: a public API handler that panics gives back the client and server
// slots it took. The release used to sit after the handler call, so a panic
// skipped it and the slot stayed taken until restart.
func TestPublicAPIPanicReturnsConcurrencySlot(t *testing.T) {
	db.InitDB(testConnStr())
	issued, err := engines.IssueAPICredential("default", "t4832 panic slot", []string{"items:read"}, nil, "system")
	if err != nil {
		t.Fatal(err)
	}
	defer db.DB.Exec(`DELETE FROM tenant_default.api_credentials WHERE id = $1`, issued.Credential.ID)

	counts := func() (int, int) {
		tenantConcurrency.mu.Lock()
		defer tenantConcurrency.mu.Unlock()
		return tenantConcurrency.inFlight["default"], tenantConcurrency.total
	}
	call := func(h http.HandlerFunc) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/public/v1/items", nil)
		req.Header.Set("Authorization", "Bearer "+issued.APIKey)
		req.Header.Set("X-Tenant-ID", "default")
		rec := httptest.NewRecorder()
		publicAPIMiddleware("items:read", h)(rec, req)
		return rec
	}

	tenantBefore, totalBefore := counts()
	// More panics than any client's cap: each one must return its slot, or
	// the later ones are shed (503) instead of reaching the handler.
	limit := perTenantMaxConcurrentRequestsFor("default")
	reached := 0
	for i := 0; i < limit+2; i++ {
		rec := call(func(http.ResponseWriter, *http.Request) {
			reached++
			panic("t4832 injected")
		})
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("panic %d: status %d, want 500: %s", i+1, rec.Code, rec.Body.String())
		}
		if tenant, total := counts(); tenant != tenantBefore || total != totalBefore {
			t.Fatalf("after panic %d: client %d / server %d in flight, want %d / %d", i+1, tenant, total, tenantBefore, totalBefore)
		}
	}
	if reached != limit+2 {
		t.Fatalf("handler reached %d times, want %d (a later call was shed)", reached, limit+2)
	}
	if rec := call(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }); rec.Code != http.StatusOK {
		t.Fatalf("call after the panics: %d %s", rec.Code, rec.Body.String())
	}
}
