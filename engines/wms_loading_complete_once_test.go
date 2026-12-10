package engines

// Ask 495.26 (roadmap 482.2): a loading task is completed once, however many
// Completes arrive at once, and its Load warehouse task is logged once. Before
// the fix the status was read, then set to Loaded with no condition, so two
// clicks at once both passed and logged two Load tasks (productivity counted
// twice).

import (
	"fmt"
	"testing"
)

func TestLoadingTaskCompletedOnce(t *testing.T) {
	e := fiNewEnv(t)
	id := "LOAD-" + e.marker
	e.doc("LoadingTask", id, "Loading", fmt.Sprintf(`{"code":%q,"dock_door":"DOCK-%s","trailer_no":"TR-%s","expected_carton_count":0,"scanned_carton_count":0,"status":"Loading"}`,
		id, e.marker, e.marker))

	errs := race495(4, func(int) error { return CompleteLoadingTask("default", id, "system") })
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("%d of 4 Completes at once succeeded, want 1 (errors: %v)", ok, errs)
	}
	if s := e.docStatus("LoadingTask", id); s != "Loaded" {
		t.Fatalf("loading task status %q, want Loaded", s)
	}
	if n := e.count("documents", "doctype = 'WarehouseTask' AND data->>'source_doc_id' = $1", id); n != 1 {
		t.Fatalf("%d Load warehouse tasks logged, want 1", n)
	}
	if err := CompleteLoadingTask("default", id, "system"); err == nil {
		t.Fatal("a later Complete of a Loaded task succeeded")
	}
	if n := e.count("documents", "doctype = 'WarehouseTask' AND data->>'source_doc_id' = $1", id); n != 1 {
		t.Fatalf("%d Load warehouse tasks after a later click, want 1", n)
	}
}
