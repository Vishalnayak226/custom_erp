package engines

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/lib/pq"
)

// The master-id heal (517.1: the backfill 51.1a decided; owner 2026-12-12,
// "back fill required", "not mandatory", "on off"). A Link field finds a
// Master record by its id, and since 51.1 a new Master record's id is its
// code. A record made before then kept the UUID its save generated, so a Link
// typed by its code never finds it. Run heal gives such a record its code as
// its id.
//
// Only records nothing points at move. The old id is looked for in every
// table of the client - every text, JSON and UUID column - except the history
// logs in masterIDHealHistory, which keep the old id as a record of what was.
// A record still named anywhere else (a document, a stock row, a print log)
// is left as it is: it works by its id today, and moving it would break what
// points at it. Also left: a code already used as an id, a code two records
// share (the first moves), and a code that cannot be an id. Ids built on
// purpose (an ItemBarcode's item::barcode, an ItemAttribute's IA-code) are not
// UUIDs, so they never match.
//
// Repeatable and on no form: each client chooses whether to run it, it never
// holds a page, and it waits again when a record becomes free to move.

const healMasterIDs = "master-ids-to-codes"

// masterIDHealHistory are the logs that name a record without pointing at it.
// Every other table counts: a table missed here only keeps a record where it is.
var masterIDHealHistory = map[string]bool{
	"audit_logs": true, "audit_archives": true, "audit_checkpoints": true, "system_error_logs": true,
	"api_request_log": true, "api_idempotency_keys": true, "command_idempotency": true,
	"user_sessions": true, "privileged_sessions": true,
}

var masterIDHealUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// masterIDMaxLen is documents.id's limit.
const masterIDMaxLen = 100

func masterIDsHeal() healDef {
	return healDef{
		ID: healMasterIDs, Item: "517.1", Title: "Old master ids", FieldLabel: "Id",
		Doctypes: []string{}, ReadOnly: true, Repeatable: true,
		count: func(q healQuerier, schema string) (int, error) {
			recs, err := masterIDHealRecords(q, schema)
			return len(recs), err
		},
		records: func(q healQuerier, schema string, limit int) ([]HealRecord, error) {
			recs, err := masterIDHealRecords(q, schema)
			if limit > 0 && len(recs) > limit {
				recs = recs[:limit]
			}
			return recs, err
		},
		check: func(HealRecord, string) error { return nil },
		apply: applyMasterIDHeal,
	}
}

// masterIDHealCode is code when it can be a document id, else "".
func masterIDHealCode(code string) string {
	if code == "" || code != strings.TrimSpace(code) || len(code) > masterIDMaxLen {
		return ""
	}
	for _, r := range code {
		if unicode.IsControl(r) {
			return ""
		}
	}
	return code
}

// masterIDHealRecords is every live Master record with a generated id that
// can take its code, in type and age order.
func masterIDHealRecords(q healQuerier, schema string) ([]HealRecord, error) {
	// The Master types first, so the scan below reads them by index and never
	// the transactions (most of a big client's documents).
	var masters []string
	if err := q.QueryRow(fmt.Sprintf(`SELECT COALESCE(array_agg(DISTINCT name), '{}') FROM %s.doctype_meta WHERE document_type = 'Master'`, schema)).
		Scan(pq.Array(&masters)); err != nil {
		return nil, err
	}
	if len(masters) == 0 {
		return nil, nil
	}
	rows, err := q.Query(fmt.Sprintf(`SELECT d.id, d.doctype, d.data->>'code', COALESCE(NULLIF(d.data->>'name', ''), d.data->>'code')
		FROM %s.documents d
		WHERE d.deleted_at IS NULL AND d.doctype = ANY($1::text[])
		  AND COALESCE(d.data->>'code', '') <> '' AND d.id <> d.data->>'code'
		  AND d.id ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
		ORDER BY d.doctype, d.created_at, d.id`, schema), pq.Array(masters))
	if err != nil {
		return nil, err
	}
	var recs []HealRecord
	seen := map[string]bool{}
	for rows.Next() {
		var r HealRecord
		var code string
		if err := rows.Scan(&r.ID, &r.Doctype, &code, &r.Label); err != nil {
			rows.Close()
			return nil, err
		}
		code = masterIDHealCode(code)
		if code == "" || seen[code] || !masterIDHealUUID.MatchString(r.ID) {
			continue // two records with one code: the first moves
		}
		seen[code] = true
		r.Current, r.Proposed = r.ID, code
		recs = append(recs, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(recs) == 0 {
		return nil, nil
	}
	codes, olds := make([]string, 0, len(recs)), make([]string, 0, len(recs))
	for _, r := range recs {
		codes, olds = append(codes, r.Proposed), append(olds, r.ID)
	}
	taken := map[string]bool{}
	trows, err := q.Query(fmt.Sprintf(`SELECT id FROM %s.documents WHERE id = ANY($1::text[])`, schema), pq.Array(codes))
	if err != nil {
		return nil, err
	}
	for trows.Next() {
		var id string
		if err := trows.Scan(&id); err != nil {
			trows.Close()
			return nil, err
		}
		taken[id] = true // a removed record keeps its id too
	}
	trows.Close()
	if err := trows.Err(); err != nil {
		return nil, err
	}
	inUse, err := masterIDsInUse(q, schema, olds)
	if err != nil {
		return nil, err
	}
	out := recs[:0]
	for _, r := range recs {
		if !taken[r.Proposed] && !inUse[r.ID] {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// masterIDsInUse is the ids (lower-case UUIDs) named anywhere in the client
// outside the history logs and outside each record's own row: one scan per
// table, every text, JSON, UUID and array column read as text once per row.
func masterIDsInUse(q healQuerier, schema string, ids []string) (map[string]bool, error) {
	alt := make([]string, 0, len(ids))
	for _, id := range ids {
		if masterIDHealUUID.MatchString(id) { // hex and dashes only: safe in a pattern
			alt = append(alt, id)
		}
	}
	inUse := map[string]bool{}
	if len(alt) == 0 {
		return inUse, nil
	}
	pattern := "(" + strings.Join(alt, "|") + ")"
	rows, err := q.Query(`SELECT c.table_name, c.column_name
		FROM information_schema.columns c
		JOIN information_schema.tables t ON t.table_schema = c.table_schema AND t.table_name = c.table_name
		WHERE c.table_schema = $1 AND t.table_type = 'BASE TABLE'
		  AND c.data_type IN ('text', 'character varying', 'character', 'json', 'jsonb', 'uuid', 'ARRAY')
		ORDER BY c.table_name, c.ordinal_position`, schema)
	if err != nil {
		return nil, err
	}
	cols := map[string][]string{}
	var tables []string
	for rows.Next() {
		var table, col string
		if err := rows.Scan(&table, &col); err != nil {
			rows.Close()
			return nil, err
		}
		if masterIDHealHistory[table] {
			continue
		}
		if _, ok := cols[table]; !ok {
			tables = append(tables, table)
		}
		cols[table] = append(cols[table], "t."+pq.QuoteIdentifier(col)+"::text")
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, table := range tables {
		own := "" // a record's own row names itself
		if table == "documents" {
			own = " WHERE lower(m[1]) <> t.id"
		}
		hits, err := q.Query(fmt.Sprintf(`SELECT DISTINCT lower(m[1]) FROM %s.%s t
			CROSS JOIN LATERAL regexp_matches(concat_ws(' ', %s), $1, 'gi') AS m%s`,
			schema, pq.QuoteIdentifier(table), strings.Join(cols[table], ", "), own), pattern)
		if err != nil {
			return nil, err
		}
		for hits.Next() {
			var id string
			if err := hits.Scan(&id); err != nil {
				hits.Close()
				return nil, err
			}
			inUse[id] = true
		}
		hits.Close()
		if err := hits.Err(); err != nil {
			return nil, err
		}
		if len(inUse) == len(alt) {
			break // every id is in use: nothing left to look for
		}
	}
	return inUse, nil
}

func applyMasterIDHeal(q healQuerier, schema string, _ map[string]string) (fixed, typedUsed int, err error) {
	recs, err := masterIDHealRecords(q, schema)
	if err != nil || len(recs) == 0 {
		return 0, 0, err
	}
	olds, codes := make([]string, 0, len(recs)), make([]string, 0, len(recs))
	for _, r := range recs {
		olds, codes = append(olds, r.ID), append(codes, r.Proposed)
	}
	res, err := q.Exec(fmt.Sprintf(`UPDATE %s.documents d
		SET id = u.code,
		    data = CASE WHEN d.data ? 'id' THEN jsonb_set(d.data, '{id}', to_jsonb(u.code)) ELSE d.data END,
		    edit_reason = 'Data Healer: id set to its code (517.1)',
		    updated_by = COALESCE(NULLIF(current_setting('erp.actor', true), ''), d.updated_by),
		    version = COALESCE(d.version, 0) + 1, updated_at = CURRENT_TIMESTAMP
		FROM unnest($1::text[], $2::text[]) AS u(old, code)
		WHERE d.id = u.old AND d.deleted_at IS NULL`, schema), pq.Array(olds), pq.Array(codes))
	if err != nil {
		return 0, 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), 0, nil
}
