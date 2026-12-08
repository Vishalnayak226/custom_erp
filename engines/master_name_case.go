package engines

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"wholeops_erp/db"

	"github.com/lib/pq"
)

// Item 380.3: two masters may not differ only in letter case. Uploads, the
// Setup Workbook and the migration find a category, brand, product type,
// or location by its name ignoring case, so minn's Category *Antique*
// beside *ANTIQUE* made every "Antique" row of a PO upload ambiguous and
// refused. A save (screen, API or CSV import) whose name another live record
// of the same type already has, ignoring case and spacing, is refused with a
// pointer to that record. A save that keeps a record's own name is let
// through, so an old pair can still be edited; the pairs themselves are
// listed by the master-name-case Heal, which renames the newer of each pair -
// never at deploy (CONTRIBUTING Article 5).

const (
	// masterNameKeySQL is masterNameKey in SQL: trimmed, runs of spaces as
	// one, lower case.
	masterNameKeySQL = `lower(regexp_replace(btrim(COALESCE(data->>'name', '')), '\s+', ' ', 'g'))`
)

// masterNameCaseDoctypes are the masters looked up by name ignoring case.
// (A unit is found by its code, so UOM is not one of them.)
var masterNameCaseDoctypes = []string{"Category", "Brand", "ProductType", "Location"}

var masterNameCaseLabels = map[string]string{"Category": "Category", "Brand": "Brand", "ProductType": "Product type", "Location": "Location"}

func isMasterNameCaseDoctype(doctype string) bool {
	_, ok := masterNameCaseLabels[doctype]
	return ok
}

// masterNameKey is how a name is matched: case and spacing do not count.
func masterNameKey(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// CheckMasterNameCase refuses (MASTER-1709) a save of one of the masters
// above whose name another live record of the same type has, ignoring case.
// docID is the record being saved ("" on a create without an id).
func CheckMasterNameCase(tenantID, docID, doctype string, payload map[string]interface{}) error {
	if !isMasterNameCaseDoctype(doctype) {
		return nil
	}
	key := masterNameKey(strField(payload, "name"))
	if key == "" {
		return nil
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil // the generic save reports an unknown client
	}
	if docID != "" {
		var stored sql.NullString
		if db.DB.QueryRow(fmt.Sprintf(`SELECT data->>'name' FROM %s.documents WHERE id = $1 AND doctype = $2 AND deleted_at IS NULL`, schema),
			docID, doctype).Scan(&stored) == nil && masterNameKey(stored.String) == key {
			return nil // its own name, unchanged
		}
	}
	var otherID, otherName string
	err = db.DB.QueryRow(fmt.Sprintf(`SELECT id, COALESCE(data->>'name', '') FROM %s.documents
		WHERE doctype = $1 AND deleted_at IS NULL AND id <> $2 AND `+masterNameKeySQL+` = $3 ORDER BY id LIMIT 1`, schema),
		doctype, docID, key).Scan(&otherID, &otherName)
	if err != nil {
		return nil // none, or a lookup problem the save itself will meet
	}
	return masterNameCaseError(doctype, otherID, otherName)
}

func masterNameCaseError(doctype, otherID, otherName string) error {
	return &ValidationError{Code: "MASTER-1709", SubFor: "Name",
		Message: fmt.Sprintf("%s %s is already called %q. Use it, or pick another name.", masterNameCaseLabels[doctype], otherID, otherName)}
}

// The Heals, one per record type so a pair of categories never holds up a
// location's save: each pair (or larger group) keeps its oldest record's
// name; every newer one is listed with its name and code as the proposed new
// name, and a name typed on the screen is used instead.

func masterNameCaseHeals() []healDef {
	out := make([]healDef, 0, len(masterNameCaseDoctypes))
	for _, dt := range masterNameCaseDoctypes {
		dt := dt
		out = append(out, healDef{
			ID: "name-case-" + strings.ToLower(dt), Item: "380.3", Title: masterNameCaseLabels[dt] + " names differing only in case", FieldLabel: "New name",
			Doctypes: []string{dt}, MaxLen: 140,
			count: func(q healQuerier, schema string) (int, error) { return countMasterNameCaseHeal(q, schema, dt) },
			records: func(q healQuerier, schema string, limit int) ([]HealRecord, error) {
				return masterNameCaseRecords(q, schema, dt, limit)
			},
			check: checkMasterNameCaseTyped,
			apply: func(q healQuerier, schema string, typed map[string]string) (int, int, error) {
				return applyMasterNameCaseHeal(q, schema, dt, typed)
			},
		})
	}
	return out
}

// masterNameTwinsSQL lists every live record of one type whose name an older
// live record of that type already has, ignoring case.
const masterNameTwinsSQL = `WITH m AS (
	SELECT id, doctype, data, created_at, ` + masterNameKeySQL + ` AS k
	FROM %s.documents WHERE doctype = $1 AND deleted_at IS NULL
), r AS (
	SELECT m.*, row_number() OVER (PARTITION BY k ORDER BY created_at, id) AS n FROM m WHERE k <> ''
)
SELECT doctype, id, data::text FROM r WHERE n > 1 ORDER BY k, n`

func countMasterNameCaseHeal(q healQuerier, schema, doctype string) (int, error) {
	var n int
	err := q.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM (`+masterNameTwinsSQL+`) t`, schema), doctype).Scan(&n)
	return n, err
}

func masterNameCaseRecords(q healQuerier, schema, doctype string, limit int) ([]HealRecord, error) {
	query := fmt.Sprintf(masterNameTwinsSQL, schema)
	if limit > 0 {
		query += fmt.Sprintf(" LIMIT %d", limit)
	}
	rows, err := q.Query(query, doctype)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HealRecord
	for rows.Next() {
		var doctype, id, raw string
		if err := rows.Scan(&doctype, &id, &raw); err != nil {
			return nil, err
		}
		var d map[string]interface{}
		if json.Unmarshal([]byte(raw), &d) != nil {
			d = map[string]interface{}{}
		}
		name := strings.TrimSpace(strField(d, "name"))
		code := firstNonEmpty(strings.TrimSpace(strField(d, "code")), id)
		out = append(out, HealRecord{Doctype: doctype, ID: id, Label: masterNameCaseLabels[doctype] + " " + itemAliasHealLabel(d, id),
			Current: name, Proposed: name + " (" + code + ")"})
	}
	return out, rows.Err()
}

func checkMasterNameCaseTyped(r HealRecord, typed string) error {
	if masterNameKey(typed) == masterNameKey(r.Current) {
		return &ValidationError{Code: "MASTER-1709", SubFor: "New name",
			Message: fmt.Sprintf("New name for %s differs from %q only in case.", r.ID, r.Current)}
	}
	return nil
}

func applyMasterNameCaseHeal(q healQuerier, schema, doctype string, typed map[string]string) (fixed, typedUsed int, err error) {
	recs, err := masterNameCaseRecords(q, schema, doctype, 0)
	if err != nil || len(recs) == 0 {
		return 0, 0, err
	}
	ids, names := make([]string, 0, len(recs)), make([]string, 0, len(recs))
	taken := map[string]string{} // doctype|key -> record that takes it in this run
	for _, r := range recs {
		name := strings.TrimSpace(typed[r.Doctype+"/"+r.ID])
		if name != "" {
			typedUsed++
		} else {
			name = r.Proposed
		}
		k := r.Doctype + "|" + masterNameKey(name)
		if other, dup := taken[k]; dup {
			return 0, 0, masterNameCaseError(r.Doctype, other, name)
		}
		taken[k] = r.ID
		ids, names = append(ids, r.ID), append(names, name)
	}
	// A new name must not meet a record that keeps its name.
	for i, r := range recs {
		var otherID, otherName string
		e := q.QueryRow(fmt.Sprintf(`SELECT id, COALESCE(data->>'name', '') FROM %s.documents
			WHERE doctype = $1 AND deleted_at IS NULL AND NOT (id = ANY($2)) AND `+masterNameKeySQL+` = $3 LIMIT 1`, schema),
			r.Doctype, pq.Array(ids), masterNameKey(names[i])).Scan(&otherID, &otherName)
		if e == nil {
			return 0, 0, masterNameCaseError(r.Doctype, otherID, otherName)
		}
		if e != sql.ErrNoRows {
			return 0, 0, e
		}
	}
	// updated_by is whoever runs the heal: RunHeal names them on the transaction.
	res, err := q.Exec(fmt.Sprintf(`UPDATE %s.documents d
		SET data = d.data || jsonb_build_object('name', u.name),
		    updated_at = CURRENT_TIMESTAMP, version = d.version + 1,
		    updated_by = COALESCE(NULLIF(current_setting('erp.actor', true), ''), d.updated_by)
		FROM unnest($1::text[], $2::text[]) AS u(id, name)
		WHERE d.id = u.id AND d.doctype = $3 AND d.deleted_at IS NULL`, schema),
		pq.Array(ids), pq.Array(names), doctype)
	if err != nil {
		return 0, 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), typedUsed, nil
}
