package engines

// 496.13: a client registered without its schema - left by a removal that
// dropped the schema and then stopped before deleting the registry row - made
// every later -migrate run exit at the all-client backfills. Removal now takes
// schema and row in one transaction, and the all-client loops pass over a
// registered client whose schema is gone.

import (
	"fmt"
	"testing"
	"time"
	"wholeops_erp/db"
)

func TestClientRegisteredWithoutSchemaStopsNothing(t *testing.T) {
	db.InitDB(testConnStr())
	suffix := fmt.Sprintf("%d", time.Now().UnixNano()%1_000_000_000)
	tenantID, schema := "debris"+suffix, "tenant_debris"+suffix
	defer dropLifecycleTenant(tenantID, schema)

	if _, err := db.DB.Exec(`INSERT INTO public.tenants (tenant_id, name, schema_name) VALUES ($1, $1, $2)`, tenantID, schema); err != nil {
		t.Fatalf("register a client with no schema: %v", err)
	}

	if _, err := BackfillLocationCostCentersAllTenants(); err != nil {
		t.Errorf("location cost center backfill stopped on a client with no schema: %v", err)
	}
	if _, err := BackfillReturnStockLedgerAllTenants(); err != nil {
		t.Errorf("return stock ledger backfill stopped on a client with no schema: %v", err)
	}
	schemas, _, err := readTenantSchemas(false)
	if err != nil {
		t.Fatalf("readTenantSchemas: %v", err)
	}
	for _, s := range schemas {
		if s == schema {
			t.Errorf("the workers' client list holds %s, whose schema does not exist", schema)
		}
	}
}

func TestDropClientSchemaAndRowTakesBothOrNeither(t *testing.T) {
	db.InitDB(testConnStr())
	suffix := fmt.Sprintf("%d", time.Now().UnixNano()%1_000_000_000)
	tenantID, schema := "dropboth"+suffix, "tenant_dropboth"+suffix
	defer dropLifecycleTenant(tenantID, schema)

	if _, err := db.DB.Exec(`CREATE SCHEMA ` + schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	if _, err := db.DB.Exec(`CREATE TABLE ` + schema + `.documents (id TEXT)`); err != nil {
		t.Fatalf("create table: %v", err)
	}
	if _, err := db.DB.Exec(`INSERT INTO public.tenants (tenant_id, name, schema_name) VALUES ($1, $1, $2)`, tenantID, schema); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := RecordTenantLifecycleEvent(tenantID, TenantEventPurged, "test", "496.13"); err != nil {
		t.Fatalf("record event: %v", err)
	}

	if err := dropClientSchemaAndRow(tenantID, schema, true); err != nil {
		t.Fatalf("dropClientSchemaAndRow: %v", err)
	}
	var rows, schemas, events int
	db.DB.QueryRow(`SELECT COUNT(*) FROM public.tenants WHERE tenant_id = $1`, tenantID).Scan(&rows)
	db.DB.QueryRow(`SELECT COUNT(*) FROM pg_namespace WHERE nspname = $1`, schema).Scan(&schemas)
	db.DB.QueryRow(`SELECT COUNT(*) FROM public.tenant_lifecycle_events WHERE tenant_id = $1`, tenantID).Scan(&events)
	if rows != 0 || schemas != 0 || events != 0 {
		t.Errorf("after removal: registry rows %d, schemas %d, events %d; want 0, 0, 0", rows, schemas, events)
	}

	// The template and an unusable name are refused before anything runs.
	for _, bad := range []string{"tenant_default", `tenant_x"; DROP TABLE public.tenants; --`, ""} {
		if err := dropClientSchemaAndRow("nobody", bad, false); err == nil {
			t.Errorf("dropClientSchemaAndRow(%q) was not refused", bad)
		}
	}
	var def int
	db.DB.QueryRow(`SELECT COUNT(*) FROM pg_namespace WHERE nspname = 'tenant_default'`).Scan(&def)
	if def != 1 {
		t.Fatal("tenant_default is gone")
	}
}
