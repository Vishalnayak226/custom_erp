package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"wholeops_erp/db"
	"wholeops_erp/engines"
)

// Ask 413: the AI photo setup is for an administrator only (never an
// extension token), and the drafts are for whoever may change designs or
// items. A cashier can neither see the keys nor list, approve or reject a
// waiting photo, nor start a run - and a refused try leaves the photo waiting.
// The engine side (wrong client, the portal) is engines/pim_ai_photos_test.go.
func TestAIPhotoRoutesRoles(t *testing.T) {
	db.InitDB(testConnStr())
	for _, k := range []string{
		"GET /api/v1/admin/ai-photos", "POST /api/v1/admin/ai-photos", "POST /api/v1/admin/ai-photos/test", "GET /api/v1/admin/ai-photos/models",
		"GET /api/v1/pim/ai-photos/status", "GET /api/v1/pim/ai-photos/usage", "POST /api/v1/pim/ai-photos/runs", "GET /api/v1/pim/ai-photos/runs/{id}",
		"GET /api/v1/pim/ai-photos/drafts", "GET /api/v1/pim/ai-photos/drafts/{id}/thumbnail", "GET /api/v1/pim/ai-photos/drafts/{id}/file",
		"POST /api/v1/pim/ai-photos/drafts/{id}/approve", "POST /api/v1/pim/ai-photos/drafts/{id}/reject",
	} {
		if _, ok := routeCapabilities[k]; !ok {
			t.Fatalf("%s has no route_capabilities entry", k)
		}
	}
	for _, dt := range []string{"ProductFamily", "Item"} {
		if ok, err := engines.RoleMayOnDoctype("default", engines.RoleCashier, dt, "update"); err != nil || ok {
			t.Fatalf("this test needs a role that may not change %s; the cashier may (%v, %v)", dt, ok, err)
		}
	}

	const mediaID, item = "AIP413-ROLE-MEDIA", "AIP413-ROLE-ITEM"
	cleanup := func() {
		_, _ = db.DB.Exec(`DELETE FROM tenant_default.documents WHERE id = $1`, mediaID)
	}
	cleanup()
	t.Cleanup(cleanup)
	if _, err := db.DB.Exec(`INSERT INTO tenant_default.documents (id, doctype, data, status, created_by) VALUES ($1, 'ProductMedia', $2, 'Draft', 'system')`, mediaID,
		`{"item":"`+item+`","owner_doctype":"Item","ai_generated":"Yes","ai_instruction":"creative","media_role":"Lifestyle","object_key":"Creative/`+item+`/`+item+`.jpg","file_type":"image/jpeg","status":"Draft"}`); err != nil {
		t.Fatal(err)
	}

	call := func(h http.HandlerFunc, method, body, role, purpose string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/x", strings.NewReader(body))
		req.SetPathValue("id", mediaID)
		req.Header.Set("Resolved-Tenant-ID", "default")
		req.Header.Set("Resolved-Role", role)
		req.Header.Set("Resolved-Username", "aiphoto413")
		if purpose != "" {
			req.Header.Set("Resolved-Purpose", purpose)
		}
		rec := httptest.NewRecorder()
		h(rec, req)
		return rec
	}

	setup := map[string]http.HandlerFunc{"read setup": handleGetAIPhotos, "save setup": handleSaveAIPhotos, "test keys": handleTestAIPhotos, "list models": handleAIPhotoModels}
	for what, h := range setup {
		if rec := call(h, http.MethodPost, `{"enabled":false}`, engines.RoleCashier, ""); rec.Code != http.StatusForbidden {
			t.Fatalf("a cashier could %s: %d %s", what, rec.Code, rec.Body.String())
		}
		if rec := call(h, http.MethodPost, `{"enabled":false}`, engines.RoleSuperAdmin, "extension"); rec.Code != http.StatusForbidden {
			t.Fatalf("an extension token could %s: %d", what, rec.Code)
		}
	}
	if rec := call(handleGetAIPhotos, http.MethodGet, "", engines.RoleSuperAdmin, ""); rec.Code != http.StatusOK {
		t.Fatalf("an administrator could not read the setup: %d %s", rec.Code, rec.Body.String())
	}

	drafts := map[string]struct {
		h      http.HandlerFunc
		method string
		body   string
	}{
		"list the drafts":  {handleListAIPhotoDrafts, http.MethodGet, ""},
		"approve a draft":  {handleApproveAIPhoto, http.MethodPost, ""},
		"reject a draft":   {handleRejectAIPhoto, http.MethodPost, ""},
		"start a run":      {handleStartAIPhotoRun, http.MethodPost, `{"owners":[{"doctype":"Item","code":"` + item + `"}],"instructions":["white"]}`},
		"start a run (PF)": {handleStartAIPhotoRun, http.MethodPost, `{"owners":[{"doctype":"ProductFamily","code":"` + item + `"}],"instructions":["white"]}`},
	}
	for what, c := range drafts {
		if rec := call(c.h, c.method, c.body, engines.RoleCashier, ""); rec.Code != http.StatusForbidden {
			t.Fatalf("a cashier could %s: %d %s", what, rec.Code, rec.Body.String())
		}
	}
	var status string
	if err := db.DB.QueryRow(`SELECT status FROM tenant_default.documents WHERE id = $1`, mediaID).Scan(&status); err != nil || status != "Draft" {
		t.Fatalf("a refused try must leave the photo waiting: %q %v", status, err)
	}
	if rec := call(handleListAIPhotoDrafts, http.MethodGet, "", engines.RoleSuperAdmin, ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), mediaID) {
		t.Fatalf("an administrator could not list the drafts: %d %s", rec.Code, rec.Body.String())
	}
}
