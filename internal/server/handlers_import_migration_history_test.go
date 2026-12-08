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

// 419.8: the history routes. An upload is kept and checked and nothing
// posts; a floor role is refused; the Setup Operator neither lists nor opens
// nor posts the admin's run, and may load and check one of its own but not
// post it (posting needs finance.post); an extension token is refused.

func historyUpload(t *testing.T, handler http.Handler, token, name, body, start, cut string, seq int) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("start_date", start)
	_ = mw.WriteField("cutover_date", cut)
	if name != "" {
		fw, _ := mw.CreateFormFile("file", name)
		_, _ = fw.Write([]byte(body))
	}
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/migration/history", &buf)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Tenant-ID", "default")
	req.RemoteAddr = fmt.Sprintf("198.27.%d.%d:4000", seq/250, seq%250+1)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestMigrationHistoryRoutes(t *testing.T) {
	handler, admin := moduleHTTPFixture(t)
	prefix := "t4198h-" + stage47UniqueID()
	clean := func() {
		db.DB.Exec(`DELETE FROM tenant_default.documents WHERE doctype = 'ImportJob' AND data->>'doctype_name' IN ($1, 'MigrationHistoryFile') AND data->>'file_name' LIKE $2`,
			engines.MigrationHistoryKind, prefix+"%")
	}
	clean()
	t.Cleanup(clean)
	seq := 0
	next := func() int { seq++; return seq }
	book := "Date,Voucher Type,Voucher No,Ledger,Debit,Credit\n03-04-1993,Journal,J-1,5100,100,\n03-04-1993,Journal,J-1,1100,,100\n"
	posted := func() (n int) {
		db.DB.QueryRow(`SELECT COUNT(*) FROM tenant_default.documents WHERE doctype = 'MigratedVoucher' AND data->>'run' IN
			(SELECT id FROM tenant_default.documents WHERE doctype = 'ImportJob' AND data->>'file_name' LIKE $1)`, prefix+"%").Scan(&n)
		return
	}

	rec := historyUpload(t, handler, admin, prefix+"-a.csv", book, "1993-04-01", "1993-04-30", next())
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body.String())
	}
	var run map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &run); err != nil {
		t.Fatalf("upload body: %v %s", err, rec.Body.String())
	}
	id, _ := run["id"].(string)
	if id == "" || run["status"] != engines.HistoryChecked {
		t.Fatalf("upload: want a run in %q, got %v", engines.HistoryChecked, run)
	}
	if rep, _ := run["report"].(map[string]interface{}); rep == nil || rep["vouchers"] != 1.0 {
		t.Fatalf("upload report: %v", run["report"])
	}
	if n := posted(); n != 0 {
		t.Fatalf("an upload posted %d documents", n)
	}
	if rec := historyUpload(t, handler, admin, "", "", "1993-04-01", "1993-04-30", next()); rec.Code == http.StatusCreated || rec.Code >= 500 {
		t.Fatalf("empty upload: %d %s", rec.Code, rec.Body.String())
	}

	cashierID, cleanupCashier := seedStage47User(t, engines.RoleCashier, "")
	t.Cleanup(cleanupCashier)
	cashier := stage47Token(cashierID, engines.RoleCashier, "")
	if rec := moduleRequest(t, handler, cashier, http.MethodGet, "/api/v1/admin/migration/history", next()); rec.Code != http.StatusForbidden {
		t.Fatalf("cashier list: %d %s", rec.Code, rec.Body.String())
	}

	opID, cleanupOp := seedStage47User(t, engines.RoleSetupOperator, "")
	t.Cleanup(cleanupOp)
	op := stage47Token(opID, engines.RoleSetupOperator, "")
	rec = moduleRequest(t, handler, op, http.MethodGet, "/api/v1/admin/migration/history", next())
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), id) {
		t.Fatalf("operator list: %d %s", rec.Code, rec.Body.String())
	}
	if rec := moduleRequest(t, handler, op, http.MethodGet, "/api/v1/admin/migration/history/"+id, next()); rec.Code != http.StatusNotFound {
		t.Fatalf("operator open: %d %s", rec.Code, rec.Body.String())
	}
	for _, step := range []string{"post", "discard", "finish"} {
		if rec := moduleRequest(t, handler, op, http.MethodPost, "/api/v1/admin/migration/history/"+id+"/"+step, next()); rec.Code != http.StatusNotFound {
			t.Fatalf("operator %s: %d %s", step, rec.Code, rec.Body.String())
		}
	}

	// The admin discards; the operator's own run loads and checks, never posts.
	if rec := moduleRequest(t, handler, admin, http.MethodPost, "/api/v1/admin/migration/history/"+id+"/discard", next()); rec.Code != http.StatusOK {
		t.Fatalf("discard: %d %s", rec.Code, rec.Body.String())
	}
	rec = historyUpload(t, handler, op, prefix+"-b.csv", book, "1993-04-01", "1993-04-30", next())
	if rec.Code != http.StatusCreated {
		t.Fatalf("operator upload: %d %s", rec.Code, rec.Body.String())
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &run)
	opRun, _ := run["id"].(string)
	if rec := moduleRequest(t, handler, op, http.MethodPost, "/api/v1/admin/migration/history/"+opRun+"/post", next()); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "GLOBAL-0011") {
		t.Fatalf("operator post: %d %s", rec.Code, rec.Body.String())
	}
	if n := posted(); n != 0 {
		t.Fatalf("a refused post wrote %d documents", n)
	}
	if rec := moduleRequest(t, handler, op, http.MethodPost, "/api/v1/admin/migration/history/"+opRun+"/discard", next()); rec.Code != http.StatusOK {
		t.Fatalf("operator discard: %d %s", rec.Code, rec.Body.String())
	}

	for _, c := range []struct {
		method, path string
		h            http.HandlerFunc
	}{
		{http.MethodGet, "/api/v1/admin/migration/history", handleHistoryRuns},
		{http.MethodPost, "/api/v1/admin/migration/history", handleHistoryRunCreate},
		{http.MethodPost, "/api/v1/admin/migration/history/" + id + "/post", handleHistoryRunPost},
		{http.MethodPost, "/api/v1/admin/migration/history/" + id + "/finish", handleHistoryRunFinish},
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
