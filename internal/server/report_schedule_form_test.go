package server

import (
	"encoding/json"
	"net/http"
	"testing"
	"wholeops_erp/db"
)

// 424.6 / 424.7: the Reports ▸ Schedules form saves through the generic doc
// API. The server works out the next run, keeps a store manager from naming a
// full-access role to run as, and an edit sent back whole (as the form sends
// it) keeps a paused schedule paused and its last run.
func TestScheduledReportFormSave(t *testing.T) {
	db.InitDB(testConnStr())
	owner, cleanup := seedStage47User(t, "Store Manager", "HO")
	defer cleanup()
	const id = "T424-6-FORM"
	db.DB.Exec(`DELETE FROM tenant_default.documents WHERE id = $1`, id)
	defer db.DB.Exec(`DELETE FROM tenant_default.documents WHERE id = $1`, id)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/doc/{doctype}", apiMiddleware(handleGenericDoc))
	mux.HandleFunc("/api/v1/doc/{doctype}/{id}", apiMiddleware(handleGenericDoc))
	handler := mux.ServeHTTP
	token := stage47Token(owner, "Store Manager", "HO")

	create := map[string]interface{}{"id": id, "status": "Active", "report_id": "grn-waiting", "frequency": "Daily",
		"requested_role": "HR/Admin", "params_json": `{"_period:from":"yesterday"}`, "start_date": "2999-01-01", "run_time": "07:15:00"}
	if rec := doRequest(t, handler, http.MethodPost, "/api/v1/doc/ScheduledReport", token, create); rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var role, next, runTime, end string
	db.DB.QueryRow(`SELECT data->>'requested_role', data->>'next_run_date', data->>'run_time', COALESCE(data->>'end_date', '') FROM tenant_default.documents WHERE id = $1`, id).Scan(&role, &next, &runTime, &end)
	if role != "Store Manager" {
		t.Errorf("a store manager's schedule runs as %q", role)
	}
	if next != "2999-01-01" || runTime != "07:15" || end != "" {
		t.Errorf("next run %q, time %q, end %q", next, runTime, end)
	}

	// Paused, after a run: the form loads it and sends it back with a new end.
	db.DB.Exec(`UPDATE tenant_default.documents SET status = 'Inactive', data = data || '{"last_run_at":"2026-12-01 08:00","last_run_status":"Delivered"}' WHERE id = $1`, id)
	rec := doRequest(t, handler, http.MethodGet, "/api/v1/doc/ScheduledReport/"+id, token, nil)
	var doc map[string]interface{}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &doc) != nil {
		t.Fatalf("open: %d %s", rec.Code, rec.Body.String())
	}
	doc["expected_version"] = doc["version"]
	delete(doc, "version")
	doc["end_date"] = "2999-03-31"
	if rec := doRequest(t, handler, http.MethodPost, "/api/v1/doc/ScheduledReport/"+id, token, doc); rec.Code != http.StatusOK {
		t.Fatalf("edit: %d %s", rec.Code, rec.Body.String())
	}
	var status, lastRun string
	db.DB.QueryRow(`SELECT status, data->>'last_run_at', data->>'end_date' FROM tenant_default.documents WHERE id = $1`, id).Scan(&status, &lastRun, &end)
	if status != "Inactive" || lastRun != "2026-12-01 08:00" || end != "2999-03-31" {
		t.Errorf("after an edit: status %q, last run %q, end %q", status, lastRun, end)
	}

	doc["end_date"] = "2998-12-31"
	delete(doc, "expected_version")
	if rec := doRequest(t, handler, http.MethodPost, "/api/v1/doc/ScheduledReport/"+id, token, doc); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("an end before the start was saved: %d %s", rec.Code, rec.Body.String())
	}
}
