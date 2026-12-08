package engines

import (
	"context"
	"errors"
	"strings"
	"testing"
	"wholeops_erp/db"
)

// Stage 47.9.3d: the operator's EXPLAIN (ANALYZE, BUFFERS) runs one read-only
// SELECT and nothing else, and its failures never quote a stored value.
func TestStage4793dExplainIsOneReadOnlySelect(t *testing.T) {
	for _, bad := range []string{
		"",
		"DELETE FROM documents",
		"select 1; select 2",
		"select 1 -- note",
		"select /* x */ 1",
		"select * from documents where id = $1",
		"select pg_terminate_backend(1)",
		`select "pg_terminate_backend"(1)`,
		"select pg_catalog.pg_advisory_lock(7)",
		"select set_config('search_path', 'public', false)",
		"select query_to_xml('select 1', true, true, '')",
		`select * from U&"d\0061ta"`,
	} {
		_, err := checkExplainStatement(bad)
		var r *ExplainRefusal
		if !errors.As(err, &r) {
			t.Errorf("%q was not refused (err %v)", bad, err)
		}
	}
	if s, err := checkExplainStatement("  SELECT 1;  "); err != nil || s != "SELECT 1" {
		t.Fatalf("a trailing semicolon should be dropped, got %q %v", s, err)
	}

	db.InitDB(testConnStr())
	ctx := context.Background()

	p, err := ExplainStatement(ctx, "default", "SELECT count(*) FROM tenant_?.documents")
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	all := strings.Join(p.Plan, "\n")
	if !strings.Contains(all, "actual time") || !strings.Contains(all, "Execution Time") {
		t.Fatalf("not an ANALYZE plan:\n%s", all)
	}

	// The search path is the client's: an unqualified table resolves.
	if _, err := ExplainStatement(ctx, "default", "SELECT 1 FROM documents LIMIT 1"); err != nil {
		t.Fatalf("unqualified table in the client's schema: %v", err)
	}

	// A data-changing CTE is stopped by the read-only transaction.
	_, err = ExplainStatement(ctx, "default", "WITH d AS (DELETE FROM public.ops_run_log WHERE false RETURNING 1) SELECT * FROM d")
	var r *ExplainRefusal
	if !errors.As(err, &r) || !strings.Contains(r.Error(), "read-only") {
		t.Fatalf("a DELETE inside WITH ran or failed oddly: %v", err)
	}

	// A failed cast quotes the value in Postgres's message; here only its code.
	_, err = ExplainStatement(ctx, "default", "SELECT 'card4111111111111111'::int")
	if err == nil || strings.Contains(err.Error(), "4111") || !strings.Contains(err.Error(), "SQLSTATE 22P02") {
		t.Fatalf("a failed cast leaked or was not reported by code: %v", err)
	}

	// A naming error keeps its message, so the operator can fix it.
	_, err = ExplainStatement(ctx, "default", "SELECT 1 FROM no_such_table_4793")
	if err == nil || !strings.Contains(err.Error(), "no_such_table_4793") {
		t.Fatalf("a naming error lost its message: %v", err)
	}
}

// 349.1: the Query plan box's suggestions list the client's tables first, then
// the shared ones, each with its columns in order - names and types only, one
// entry per name, no partitions.
func TestQuerySchemaListsClientTablesThenShared(t *testing.T) {
	db.InitDB(testConnStr())
	tables, err := QuerySchema(context.Background(), "default")
	if err != nil {
		t.Fatalf("query schema: %v", err)
	}
	seen := map[string]bool{}
	shared := false
	var docs, tenants *QuerySchemaTable
	for i := range tables {
		tb := &tables[i]
		if seen[tb.Name] {
			t.Fatalf("%s is listed twice", tb.Name)
		}
		seen[tb.Name] = true
		if shared && !tb.Shared {
			t.Fatalf("%s (the client's) comes after a shared table", tb.Name)
		}
		shared = shared || tb.Shared
		if len(tb.Columns) == 0 {
			t.Fatalf("%s has no columns", tb.Name)
		}
		switch tb.Name {
		case "documents":
			docs = tb
		case "tenants":
			tenants = tb
		}
	}
	if docs == nil || docs.Shared {
		t.Fatalf("documents should be one of the client's tables: %+v", docs)
	}
	if docs.Columns[0].Name != "id" || docs.Columns[0].Type == "" {
		t.Fatalf("documents' columns should start with id and carry a type: %+v", docs.Columns[:1])
	}
	if tenants == nil || !tenants.Shared {
		t.Fatalf("public.tenants should be listed as shared: %+v", tenants)
	}
}
