package engines

import "fmt"

// The location level heal (469.2; user 2026-12-05: "Facility level will be
// auto mapped wrt store or warehouse or HO"). Since 469.1 every save fills a
// blank Level from the location's Type (FillLocationLevel). A store,
// warehouse or HO saved before that - most made before Stage 108, or through
// the API - still has none. Run heal gives each its Type as Level, the same
// rule a save applies: only where the Level list offers that Type, and never
// over a Level already set.

const healLocationLevel = "location-level"

// locationLevelWhere picks every live location with a blank Level whose Type
// the tenant's Level list offers.
func locationLevelWhere(schema string) string {
	return fmt.Sprintf(`d.doctype = 'Location' AND d.deleted_at IS NULL
		AND COALESCE(TRIM(d.data->>'level'), '') = '' AND COALESCE(TRIM(d.data->>'type'), '') <> ''
		AND EXISTS (SELECT 1 FROM %s.doctype_fields f
		             WHERE f.doctype_name = 'Location' AND f.fieldname = 'level'
		               AND TRIM(d.data->>'type') = ANY (SELECT TRIM(o) FROM unnest(string_to_array(f.options, ',')) AS o))`, schema)
}

func locationLevelHeal() healDef {
	return healDef{
		ID: healLocationLevel, Item: "469.2", Title: "Store facility level", FieldLabel: "Level",
		Doctypes: []string{"Location"},
		ReadOnly: true,
		count: func(q healQuerier, schema string) (int, error) {
			var n int
			err := q.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.documents d WHERE `, schema) + locationLevelWhere(schema)).Scan(&n)
			return n, err
		},
		records: locationLevelHealRecords,
		check: func(r HealRecord, typed string) error {
			return &ValidationError{Code: "GLOBAL-0002", SubFor: "Level", Message: "This heal takes no typed value."}
		},
		apply: applyLocationLevelHeal,
	}
}

func locationLevelHealRecords(q healQuerier, schema string, limit int) ([]HealRecord, error) {
	query := fmt.Sprintf(`SELECT d.id, COALESCE(NULLIF(TRIM(d.data->>'name'), ''), d.id), TRIM(d.data->>'type')
		FROM %s.documents d WHERE `, schema) + locationLevelWhere(schema) + ` ORDER BY d.id`
	if limit > 0 {
		query += fmt.Sprintf(" LIMIT %d", limit)
	}
	rows, err := q.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HealRecord
	for rows.Next() {
		var id, name, typ string
		if err := rows.Scan(&id, &name, &typ); err != nil {
			return nil, err
		}
		out = append(out, HealRecord{Doctype: "Location", ID: id, Label: fmt.Sprintf("%s · %s", id, name), Current: "—", Proposed: typ})
	}
	return out, rows.Err()
}

// applyLocationLevelHeal gives every such location its Type as Level in one
// statement, inside the heal's transaction. The change is recorded as made by
// whoever ran the heal (RunHeal names them for the transaction, 406.4).
func applyLocationLevelHeal(q healQuerier, schema string, typed map[string]string) (fixed, typedUsed int, err error) {
	res, err := q.Exec(fmt.Sprintf(`UPDATE %s.documents d
		SET data = d.data || jsonb_build_object('level', TRIM(d.data->>'type')),
		    updated_by = COALESCE(NULLIF(current_setting('erp.actor', true), ''), d.updated_by),
		    updated_at = CURRENT_TIMESTAMP, version = d.version + 1
		WHERE `, schema) + locationLevelWhere(schema))
	if err != nil {
		return 0, 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), 0, nil
}
