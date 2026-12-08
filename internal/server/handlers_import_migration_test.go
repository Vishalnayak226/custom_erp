package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"wholeops_erp/db"
	"wholeops_erp/engines"
)

// 419.4-419.7: the migration routes. An upload is kept and recognised and
// nothing is loaded; a floor role is refused; a role that may migrate but did
// not start a run neither lists nor opens nor loads it; an extension token is
// refused; a request with no file is refused.

func migrationUpload(t *testing.T, handler http.Handler, token, name, body string, seq int) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if name != "" {
		fw, _ := mw.CreateFormFile("file", name)
		_, _ = fw.Write([]byte(body))
	}
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/migration/runs", &buf)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Tenant-ID", "default")
	req.RemoteAddr = fmt.Sprintf("198.26.%d.%d:4000", seq/250, seq%250+1)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestMigrationRoutes(t *testing.T) {
	handler, admin := moduleHTTPFixture(t)
	suffix := stage47UniqueID()
	file := "mig-" + suffix + ".csv"
	t.Cleanup(func() {
		db.DB.Exec(`DELETE FROM tenant_default.documents WHERE doctype = 'ImportJob' AND data->>'doctype_name' = $1 AND data->>'file_name' = $2`,
			engines.MigrationRunKind, file)
	})
	seq := 0
	next := func() int { seq++; return seq }
	categories := func() (n int) {
		db.DB.QueryRow(`SELECT COUNT(*) FROM tenant_default.documents WHERE doctype = 'Category' AND data->>'name' = $1`, "MigCat "+suffix).Scan(&n)
		return
	}

	// The admin's upload is kept and recognised; no category is made yet.
	rec := migrationUpload(t, handler, admin, file, "Name,Parent\nMigCat "+suffix+",\n", next())
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body.String())
	}
	var run map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &run); err != nil {
		t.Fatalf("upload body: %v %s", err, rec.Body.String())
	}
	id, _ := run["id"].(string)
	if id == "" || run["status"] != engines.MigrationDetected {
		t.Fatalf("upload: want a run in %q, got %v", engines.MigrationDetected, run)
	}
	if n := categories(); n != 0 {
		t.Fatalf("an upload made %d categories before Load", n)
	}
	if rec := moduleRequest(t, handler, admin, http.MethodGet, "/api/v1/admin/migration/runs/"+id, next()); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Category") {
		t.Fatalf("admin open: %d %s", rec.Code, rec.Body.String())
	}

	// No file at all is refused.
	if rec := migrationUpload(t, handler, admin, "", "", next()); rec.Code == http.StatusCreated || rec.Code >= 500 {
		t.Fatalf("empty upload: %d %s", rec.Code, rec.Body.String())
	}

	// A floor role cannot reach the page's routes.
	cashierID, cleanupCashier := seedStage47User(t, engines.RoleCashier, "")
	t.Cleanup(cleanupCashier)
	cashier := stage47Token(cashierID, engines.RoleCashier, "")
	if rec := moduleRequest(t, handler, cashier, http.MethodGet, "/api/v1/admin/migration/runs", next()); rec.Code != http.StatusForbidden {
		t.Fatalf("cashier list: %d %s", rec.Code, rec.Body.String())
	}

	// The Setup Operator may migrate, but not someone else's run: it is not
	// listed, not found, and cannot be loaded.
	opID, cleanupOp := seedStage47User(t, engines.RoleSetupOperator, "")
	t.Cleanup(cleanupOp)
	op := stage47Token(opID, engines.RoleSetupOperator, "")
	rec = moduleRequest(t, handler, op, http.MethodGet, "/api/v1/admin/migration/runs", next())
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), id) {
		t.Fatalf("operator list: %d, lists the admin's run %v: %s", rec.Code, strings.Contains(rec.Body.String(), id), rec.Body.String())
	}
	for _, path := range []string{"/api/v1/admin/migration/runs/" + id} {
		if rec := moduleRequest(t, handler, op, http.MethodGet, path, next()); rec.Code != http.StatusNotFound {
			t.Fatalf("operator open: %d %s", rec.Code, rec.Body.String())
		}
	}
	for _, step := range []string{"detect", "confirm", "continue"} {
		if rec := moduleRequest(t, handler, op, http.MethodPost, "/api/v1/admin/migration/runs/"+id+"/"+step, next()); rec.Code != http.StatusNotFound {
			t.Fatalf("operator %s: %d %s", step, rec.Code, rec.Body.String())
		}
	}
	if n := categories(); n != 0 {
		t.Fatalf("another user's confirm made %d categories", n)
	}

	// An extension token is refused, whatever its role.
	for _, c := range []struct {
		method, path string
		h            http.HandlerFunc
	}{
		{http.MethodGet, "/api/v1/admin/migration/runs", handleMigrationRuns},
		{http.MethodPost, "/api/v1/admin/migration/runs", handleMigrationRunCreate},
		{http.MethodPost, "/api/v1/admin/migration/runs/" + id + "/confirm", handleMigrationRunConfirm},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(c.method, c.path, nil)
		r.SetPathValue("id", id)
		r.Header.Set("Resolved-Purpose", "extension")
		r.Header.Set("Resolved-Tenant-ID", "default")
		r.Header.Set("Resolved-Role", engines.RoleSuperAdmin)
		c.h(w, r)
		if w.Code != http.StatusForbidden {
			t.Fatalf("extension token %s %s: %d %s", c.method, c.path, w.Code, w.Body.String())
		}
	}
}
