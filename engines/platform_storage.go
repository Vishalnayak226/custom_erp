package engines

// Item 407.3 (ask 407, approved in ask 412): "need everywhere least space" /
// "sapce minimizze by system ... waht is best". Space stays small with no
// nightly rewrite and no downtime: each growing log is trimmed in small
// batches (SecurityStateStores, retentionDelete), audit rows past a year move
// to the compressed archive (406.5), and PostgreSQL's autovacuum reuses the
// freed space as it goes. This file is the part the operator sees: the
// Control Panel's Storage page lists each big table's size, its growth over 7
// and 30 days, its dead rows (space autovacuum has still to reuse) and what
// keeps it bounded.
//
// Measuring every table's files is slow on a busy disk (seconds), so the
// hourly sweep takes the reading (RecordTableSizes) and the page only reads
// the newest one back.
//
// Not built: splitting the big logs by month. Turning an existing table into
// a partitioned one rebuilds it at deploy (CONTRIBUTING Article 5), and the
// channel sync runs live in the shared documents table, which cannot be split
// by record type.

import (
	"database/sql"
	"log"
	"time"
	"wholeops_erp/db"
)

const (
	// tableSizeHistoryDays is how long a day's sizes are kept.
	tableSizeHistoryDays = 400
	// storageTablesShown is how many tables the page lists, largest first.
	storageTablesShown = 40
	// storageDatabaseRow is the history row for the whole database.
	storageDatabaseRow = "(database)"
)

// tableSizeMinBytes: a table smaller than this gets no history row, which
// keeps the history to a few dozen rows a day. A var so the test can lower it.
var tableSizeMinBytes int64 = 1 << 20

// StorageTable is one table on the Storage page. A client table is summed
// over every client's schema; a shared one is named "public.<name>".
type StorageTable struct {
	Table    string `json:"table"`
	Bytes    int64  `json:"bytes"`
	Rows     int64  `json:"rows"`      // live rows, PostgreSQL's estimate
	DeadRows int64  `json:"dead_rows"` // rows autovacuum has still to clear
	// Growth since the reading 7 and 30 days earlier; nil when there is none.
	Growth7d  *int64 `json:"growth_7d"`
	Growth30d *int64 `json:"growth_30d"`
	// Kept is what keeps it bounded (SecurityStateStores), "" when the table
	// is not one of those stores.
	Kept string `json:"kept"`
}

// StorageReport is the Storage page: the newest reading. ReadAt is nil until
// the first one is taken.
type StorageReport struct {
	DatabaseBytes int64          `json:"database_bytes"`
	Growth7d      *int64         `json:"growth_7d"`
	Growth30d     *int64         `json:"growth_30d"`
	Tables        []StorageTable `json:"tables"`
	TableCount    int            `json:"table_count"` // tables of tableSizeMinBytes or more in the reading
	HistorySince  string         `json:"history_since,omitempty"`
	ReadAt        *time.Time     `json:"read_at"`
	Error         string         `json:"error,omitempty"`
}

type tableSize struct {
	name              string
	bytes, live, dead int64
}

// readTableSizes measures every table now, largest first, and the whole
// database. It reads the catalog and the statistics PostgreSQL keeps, so it
// changes nothing, but it stats every file: only the hourly sweep runs it.
func readTableSizes() ([]tableSize, int64, error) {
	var total int64
	if err := db.DB.QueryRow(`SELECT pg_database_size(current_database())`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := db.DB.Query(`SELECT CASE WHEN n.nspname = 'public' THEN 'public.' || c.relname ELSE c.relname END,
			SUM(pg_total_relation_size(c.oid))::bigint,
			SUM(pg_stat_get_live_tuples(c.oid))::bigint,
			SUM(pg_stat_get_dead_tuples(c.oid))::bigint
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind = 'r' AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname NOT LIKE 'pg\_%'
		GROUP BY 1
		ORDER BY 2 DESC, 1`)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []tableSize
	for rows.Next() {
		var t tableSize
		if err := rows.Scan(&t.name, &t.bytes, &t.live, &t.dead); err != nil {
			return nil, 0, err
		}
		out = append(out, t)
	}
	return out, total, rows.Err()
}

// RecordTableSizes writes today's row for each table of tableSizeMinBytes or
// more and for the whole database, replacing an earlier reading the same day,
// and removes rows older than tableSizeHistoryDays. The hourly sweep runs it;
// at a few dozen rows a day the removal is one small statement.
func RecordTableSizes(now time.Time) error {
	sizes, total, err := readTableSizes()
	if err != nil {
		return err
	}
	day := now.In(istZone).Format("2006-01-02")
	tx, err := db.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// The day's set is replaced whole, so a table that shrank below the
	// floor since the last reading today does not linger.
	if _, err := tx.Exec(`DELETE FROM public.table_size_history WHERE day = $1::date`, day); err != nil {
		return err
	}
	const insert = `INSERT INTO public.table_size_history (day, table_name, total_bytes, live_rows, dead_rows, read_at)
		VALUES ($1::date, $2, $3, $4, $5, $6)`
	if _, err := tx.Exec(insert, day, storageDatabaseRow, total, 0, 0, now); err != nil {
		return err
	}
	for _, t := range sizes {
		if t.bytes < tableSizeMinBytes {
			break // largest first
		}
		if _, err := tx.Exec(insert, day, t.name, t.bytes, t.live, t.dead, now); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM public.table_size_history WHERE day < $1::date - $2::int`, day, tableSizeHistoryDays); err != nil {
		return err
	}
	return tx.Commit()
}

// tableSizesAround returns each table's newest reading in the week ending
// daysAgo days before day: the figure its growth is measured from.
func tableSizesAround(day string, daysAgo int) (map[string]int64, error) {
	rows, err := db.DB.Query(`SELECT DISTINCT ON (table_name) table_name, total_bytes
		FROM public.table_size_history WHERE day <= $1::date - $2::int AND day > $1::date - $2::int - 7
		ORDER BY table_name, day DESC`, day, daysAgo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var name string
		var b int64
		if err := rows.Scan(&name, &b); err != nil {
			return nil, err
		}
		out[name] = b
	}
	return out, rows.Err()
}

func storageGrowth(then map[string]int64, name string, now int64) *int64 {
	b, ok := then[name] // a nil map reads as no reading
	if !ok {
		return nil
	}
	g := now - b
	return &g
}

// storageKept maps a table to the bound SecurityStateStores gives it.
func storageKept() map[string]string {
	out := map[string]string{}
	for _, s := range SecurityStateStores() {
		if s.Kind == "table" {
			out[s.Name] = s.Bound
		}
	}
	return out
}

// StorageNow is the Storage page: the newest reading and the growth since
// the readings a week and a month before it.
func StorageNow() StorageReport {
	r := StorageReport{Tables: []StorageTable{}}
	var day sql.NullString
	var readAt sql.NullTime
	if err := db.DB.QueryRow(`SELECT day::text, total_bytes, read_at FROM public.table_size_history
		WHERE table_name = $1 ORDER BY day DESC LIMIT 1`, storageDatabaseRow).Scan(&day, &r.DatabaseBytes, &readAt); err != nil {
		if err != sql.ErrNoRows {
			log.Printf("[STORAGE] newest reading: %v", err)
			r.Error = "Could not read the table sizes."
		}
		return r // no reading yet
	}
	r.ReadAt = nullTimePtr(readAt)
	week, err := tableSizesAround(day.String, 7)
	if err == nil {
		var month map[string]int64
		if month, err = tableSizesAround(day.String, 30); err == nil {
			err = fillStorageTables(&r, day.String, week, month)
		}
	}
	if err != nil {
		log.Printf("[STORAGE] reading %s: %v", day.String, err)
		r.Error = "Could not read the table sizes."
		return r
	}
	var since sql.NullString
	if db.DB.QueryRow(`SELECT MIN(day)::text FROM public.table_size_history`).Scan(&since) == nil && since.Valid {
		r.HistorySince = since.String
	}
	return r
}

func fillStorageTables(r *StorageReport, day string, week, month map[string]int64) error {
	r.Growth7d = storageGrowth(week, storageDatabaseRow, r.DatabaseBytes)
	r.Growth30d = storageGrowth(month, storageDatabaseRow, r.DatabaseBytes)
	if err := db.DB.QueryRow(`SELECT COUNT(*) FROM public.table_size_history WHERE day = $1::date AND table_name <> $2`,
		day, storageDatabaseRow).Scan(&r.TableCount); err != nil {
		return err
	}
	rows, err := db.DB.Query(`SELECT table_name, total_bytes, live_rows, dead_rows FROM public.table_size_history
		WHERE day = $1::date AND table_name <> $2 ORDER BY total_bytes DESC, table_name LIMIT $3`, day, storageDatabaseRow, storageTablesShown)
	if err != nil {
		return err
	}
	defer rows.Close()
	kept := storageKept()
	for rows.Next() {
		var t StorageTable
		if err := rows.Scan(&t.Table, &t.Bytes, &t.Rows, &t.DeadRows); err != nil {
			return err
		}
		t.Growth7d, t.Growth30d, t.Kept = storageGrowth(week, t.Table, t.Bytes), storageGrowth(month, t.Table, t.Bytes), kept[t.Table]
		r.Tables = append(r.Tables, t)
	}
	return rows.Err()
}
