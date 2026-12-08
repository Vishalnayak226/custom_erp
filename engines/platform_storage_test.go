package engines

import (
	"testing"
	"time"
	"wholeops_erp/db"
)

// Item 407.3: the hourly reading writes one row a day per big table and for
// the whole database, keeps 400 days, and the Storage page reads the newest
// reading and measures growth from the readings 7 and 30 days before it.
func TestStorageReportGrowthAndHistory(t *testing.T) {
	db.InitDB(testConnStr())
	now := time.Now()
	day := func(back int) string { return now.In(istZone).AddDate(0, 0, -back).Format("2006-01-02") }
	const probe = "zz_storage_probe"
	plant := func(back int, name string, bytes int64) {
		t.Helper()
		if _, err := db.DB.Exec(`INSERT INTO public.table_size_history (day, table_name, total_bytes) VALUES ($1::date, $2, $3)
			ON CONFLICT (day, table_name) DO UPDATE SET total_bytes = EXCLUDED.total_bytes`, day(back), name, bytes); err != nil {
			t.Fatal(err)
		}
	}
	// Today's rows go too: with the floor lowered the reading writes every
	// table, and a server's next hourly reading writes today's again.
	cleanup := func() {
		_, _ = db.DB.Exec(`DELETE FROM public.table_size_history WHERE table_name = $1 OR day = $2::date
			OR (table_name IN ('documents', $3) AND day IN ($4::date, $5::date))`, probe, day(0), storageDatabaseRow, day(8), day(31))
	}
	cleanup()
	defer cleanup()
	oldMin := tableSizeMinBytes
	tableSizeMinBytes = 1 // a fresh test database's tables are small
	defer func() { tableSizeMinBytes = oldMin }()

	plant(8, "documents", 1000)
	plant(31, "documents", 500)
	plant(8, storageDatabaseRow, 2000)
	plant(tableSizeHistoryDays+1, probe, 1) // past the 400 days: removed
	plant(tableSizeHistoryDays-1, probe, 1) // inside them: kept

	if err := RecordTableSizes(now); err != nil {
		t.Fatal(err)
	}
	var docsToday, dbToday int64
	if err := db.DB.QueryRow(`SELECT total_bytes FROM public.table_size_history WHERE day = $1::date AND table_name = 'documents'`, day(0)).Scan(&docsToday); err != nil || docsToday <= 0 {
		t.Fatalf("today's row for documents: %d, %v", docsToday, err)
	}
	if err := db.DB.QueryRow(`SELECT total_bytes FROM public.table_size_history WHERE day = $1::date AND table_name = $2`, day(0), storageDatabaseRow).Scan(&dbToday); err != nil || dbToday <= 0 {
		t.Fatalf("today's row for the database: %d, %v", dbToday, err)
	}
	var probes int
	_ = db.DB.QueryRow(`SELECT COUNT(*) FROM public.table_size_history WHERE table_name = $1`, probe).Scan(&probes)
	if probes != 1 {
		t.Errorf("rows past %d days are removed and the rest kept: %d probe rows left, want 1", tableSizeHistoryDays, probes)
	}
	// A second reading the same day overwrites, never adds.
	if err := RecordTableSizes(now); err != nil {
		t.Fatal(err)
	}
	var docRows int
	_ = db.DB.QueryRow(`SELECT COUNT(*) FROM public.table_size_history WHERE day = $1::date AND table_name = 'documents'`, day(0)).Scan(&docRows)
	if docRows != 1 {
		t.Errorf("one row a day per table, got %d", docRows)
	}

	// The page reads the newest reading back; it never measures the files.
	r := StorageNow()
	if r.Error != "" || r.ReadAt == nil || r.DatabaseBytes <= 0 || len(r.Tables) == 0 || len(r.Tables) > storageTablesShown || r.TableCount < len(r.Tables) {
		t.Fatalf("report: error %q, read %v, database %d, %d of %d tables", r.Error, r.ReadAt, r.DatabaseBytes, len(r.Tables), r.TableCount)
	}
	if r.Growth7d == nil || *r.Growth7d != r.DatabaseBytes-2000 {
		t.Errorf("database growth is measured from the reading a week back (2000): %v (now %d)", r.Growth7d, r.DatabaseBytes)
	}
	if r.HistorySince == "" || r.HistorySince > day(tableSizeHistoryDays-1) {
		t.Errorf("history starts at the oldest row kept: %q", r.HistorySince)
	}
	kept := storageKept()
	var docs *StorageTable
	for i := range r.Tables {
		tb := &r.Tables[i]
		if i > 0 && tb.Bytes > r.Tables[i-1].Bytes {
			t.Errorf("largest first: %s (%d) after %s (%d)", tb.Table, tb.Bytes, r.Tables[i-1].Table, r.Tables[i-1].Bytes)
		}
		if tb.Kept != kept[tb.Table] {
			t.Errorf("%s: kept %q, the store list says %q", tb.Table, tb.Kept, kept[tb.Table])
		}
		if tb.Table == "documents" {
			docs = tb
		}
	}
	if docs == nil {
		t.Fatalf("documents is among the largest tables: %+v", r.Tables)
	}
	if docs.Growth7d == nil || *docs.Growth7d != docs.Bytes-1000 || docs.Growth30d == nil || *docs.Growth30d != docs.Bytes-500 {
		t.Errorf("documents grew %v in 7 days and %v in 30 (now %d bytes; readings 1000 and 500)", docs.Growth7d, docs.Growth30d, docs.Bytes)
	}
	if kept["public.table_size_history"] == "" {
		t.Errorf("the history table is a listed, bounded store")
	}
}
