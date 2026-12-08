package engines

import (
	"encoding/json"
	"fmt"
	"strings"

	"wholeops_erp/db"
)

// Ask 336: the warehouse and shipping floor actions name their record by id
// or code (a pick task, a package, a wave, a count, a bin). The server holds
// that record to the read rule its list already uses, so a store user cannot
// pick, pack, count or invoice another store's work by sending its id. These
// return the stored data that rule reads.

// CycleCountSessionScope names a cycle-count session for ScopeRecords: the
// session is not a record of its own, only a field its CycleCountLine rows
// share.
const CycleCountSessionScope = "CycleCountSession"

// ScopeRecord is one stored record a floor action is held to.
type ScopeRecord struct {
	Doctype string
	Data    map[string]interface{}
}

// ScopeRecords returns what a floor action naming doctype/id is held to: the
// record itself, or, for a record that carries no store, the records that do
// (a loading task's manifest or dock door, a sort slot's pick task or wave, a
// count session's lines, a courier booking's pick task or manifest, an NDR
// case's booking). A Bin is named by its bin_code, which more than one
// store may use, so every Bin with that code comes back. No rows means no such
// record; the action itself answers that.
func ScopeRecords(tenantID, doctype, id string) ([]ScopeRecord, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	switch doctype {
	case "Bin":
		return scopeRows(schema, "Bin", `data->>'bin_code' = $2`, id)
	case CycleCountSessionScope:
		return scopeRows(schema, "CycleCountLine", `data->>'count_session' = $2`, id)
	}
	rows, err := scopeRows(schema, doctype, `id = $2`, id)
	if err == nil && len(rows) == 0 {
		rows, err = scopeRows(schema, doctype, `data->>'code' = $2`, id)
	}
	if err != nil || len(rows) == 0 {
		return rows, err
	}
	switch doctype {
	case "LoadingTask": // the manifest it loads, else its dock door
		if m := scopeField(rows[0].Data, "manifest_id"); m != "" {
			return ScopeRecords(tenantID, "Manifest", m)
		}
		return ScopeRecords(tenantID, "DockDoor", scopeField(rows[0].Data, "dock_door"))
	case "SortSlot": // the pick task it holds, else its wave
		if t := scopeField(rows[0].Data, "fulfillment_task_id"); t != "" {
			return ScopeRecords(tenantID, "FulfillmentTask", t)
		}
		return ScopeRecords(tenantID, "Wave", scopeField(rows[0].Data, "wave_id"))
	case "LogisticsBooking": // 319.3: the pick task it ships, else its manifest
		if t := scopeField(rows[0].Data, "fulfillment_task_id"); t != "" {
			return ScopeRecords(tenantID, "FulfillmentTask", t)
		}
		if m := scopeField(rows[0].Data, "manifest_id"); m != "" {
			return ScopeRecords(tenantID, "Manifest", m)
		}
	case "NDRCase": // 319.3: the booking it is about
		if b := scopeField(rows[0].Data, "booking_id"); b != "" {
			return ScopeRecords(tenantID, "LogisticsBooking", b)
		}
	}
	return rows, nil
}

// scopeRows reads the live rows of one doctype matching where ($2 is value).
// where is a literal at every caller.
func scopeRows(schema, doctype, where, value string) ([]ScopeRecord, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT data FROM %s.documents
		WHERE doctype = $1 AND deleted_at IS NULL AND `+where+` ORDER BY id LIMIT 50`, schema), doctype, value)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ScopeRecord
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		data := map[string]interface{}{}
		if err := json.Unmarshal(raw, &data); err != nil {
			return nil, err
		}
		out = append(out, ScopeRecord{Doctype: doctype, Data: data})
	}
	return out, rows.Err()
}

func scopeField(data map[string]interface{}, field string) string {
	v, ok := data[field]
	if !ok || v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprintf("%v", v))
}
