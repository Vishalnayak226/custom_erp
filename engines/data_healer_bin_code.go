package engines

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/lib/pq"
)

// The bin-code heal (342.2, decision 319.8): a bin code names one bin in the
// business. Bin stock is keyed by bin code, item and condition, not by store,
// so two stores' bins of one code share stock rows. Since 342.1 the Bin form
// refuses a code another store uses; this heal renames the bins saved before
// that. For each shared code the store whose Bin record is oldest keeps it,
// and every other store's bin of that code becomes <STORE>-<code> (or the code
// typed on the screen). The rename follows the bin: its Bin record(s), its
// stock rows (bin_stock, batch, owner and LPN rows) and allocations, and the
// open warehouse tasks, open count lines and serial numbers at that store.
// Closed tasks and posted counts keep the code they were done under. Home
// bins and replenishment rules carry no store, so they stay on the kept code.
// The heal waits while a physical inventory is open at an affected store, and
// while a shared bin holds an item two of its stores have on hand (370.2).

const (
	healBinCode   = "bin-code-per-business"
	binCodeMaxLen = 100 // bin_stock.bin_code is VARCHAR(100)
)

func binCodeHeal() healDef {
	return healDef{
		ID: healBinCode, Item: "342.2", Title: "Bin codes shared by stores", FieldLabel: "New bin code",
		Doctypes: []string{"Bin"}, MaxLen: binCodeMaxLen,
		count:   countBinCodeHeal,
		records: binCodeHealRecords,
		check:   checkBinCodeTyped,
		apply:   applyBinCodeHeal,
	}
}

// binCodeSharedSQL lists each (code, store) whose bin must take a new code:
// every store but the one with the oldest Bin record of that code. rep is the
// group's lowest Bin id, the record the screen lists and a typed code is
// keyed on.
const binCodeSharedSQL = `WITH b AS (
	SELECT id, data->>'bin_code' AS code, data->>'location' AS store, created_at
	  FROM %[1]s.documents
	 WHERE doctype = 'Bin' AND deleted_at IS NULL
	   AND COALESCE(data->>'bin_code', '') <> '' AND COALESCE(data->>'location', '') <> ''
), keep AS (
	SELECT DISTINCT ON (code) code, store FROM b ORDER BY code, created_at, id
)
SELECT b.code, b.store, MIN(b.id) AS rep
  FROM b JOIN keep k ON k.code = b.code
 WHERE b.store <> k.store
 GROUP BY b.code, b.store`

type binCodeGroup struct{ code, store, rep string }

// binCodeUnclearSQL lists the bin stock the heal cannot give to one store
// (370.2): under a shared code, a row holding an item that two or more of the
// stores sharing the code have on hand. Such a row may hold both stores'
// pieces, and its store is only whichever wrote it last, so renaming by that
// store would move the other store's pieces (and cartons) with it.
const binCodeUnclearSQL = `WITH b AS (
	SELECT DISTINCT data->>'bin_code' AS code, data->>'location' AS store
	  FROM %[1]s.documents
	 WHERE doctype = 'Bin' AND deleted_at IS NULL
	   AND COALESCE(data->>'bin_code', '') <> '' AND COALESCE(data->>'location', '') <> ''
), shared AS (
	SELECT code FROM b GROUP BY code HAVING COUNT(*) > 1
)
SELECT s.bin_code, s.sku, string_agg(DISTINCT b.store, ', ' ORDER BY b.store)
  FROM %[1]s.bin_stock s
  JOIN shared sh ON sh.code = s.bin_code
  JOIN b ON b.code = s.bin_code
  JOIN %[1]s.inventory_availability a ON a.sku = s.sku AND a.location_code = b.store AND a.on_hand > 0
 WHERE s.qty > 0
 GROUP BY s.bin_code, s.sku
HAVING COUNT(DISTINCT b.store) > 1
 ORDER BY 1, 2`

type binCodeUnclear struct{ code, sku, stores string }

func binCodeUnclearRows(q healQuerier, schema string) ([]binCodeUnclear, error) {
	rows, err := q.Query(fmt.Sprintf(binCodeUnclearSQL, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []binCodeUnclear
	for rows.Next() {
		var u binCodeUnclear
		if err := rows.Scan(&u.code, &u.sku, &u.stores); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func countBinCodeHeal(q healQuerier, schema string) (int, error) {
	var n int
	err := q.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM (`+binCodeSharedSQL+`) g`, schema)).Scan(&n)
	return n, err
}

func checkBinCodeTyped(r HealRecord, typed string) error {
	if n := utf8.RuneCountInString(typed); n > binCodeMaxLen {
		return &ValidationError{Code: "GLOBAL-0002", SubFor: "Bin Code",
			Message: fmt.Sprintf("New bin code for %s has %d characters; keep it to %d.", r.ID, n, binCodeMaxLen)}
	}
	return nil
}

func binCodeGroups(q healQuerier, schema string, limit int) ([]binCodeGroup, error) {
	query := fmt.Sprintf(binCodeSharedSQL+` ORDER BY b.code, b.store`, schema)
	if limit > 0 {
		query += fmt.Sprintf(" LIMIT %d", limit)
	}
	rows, err := q.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []binCodeGroup
	for rows.Next() {
		var g binCodeGroup
		if err := rows.Scan(&g.code, &g.store, &g.rep); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// binCodesInUse is every code a live Bin record or a bin stock row holds.
func binCodesInUse(q healQuerier, schema string) (map[string]bool, error) {
	rows, err := q.Query(fmt.Sprintf(`
		SELECT data->>'bin_code' FROM %[1]s.documents WHERE doctype = 'Bin' AND deleted_at IS NULL AND data ? 'bin_code'
		UNION SELECT bin_code FROM %[1]s.bin_stock
		UNION SELECT bin_code FROM %[1]s.bin_stock_batch
		UNION SELECT bin_code FROM %[1]s.bin_stock_owner
		UNION SELECT bin_code FROM %[1]s.bin_stock_lpn
		UNION SELECT bin_code FROM %[1]s.bin_allocation`, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	used := map[string]bool{}
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		used[c] = true
	}
	return used, rows.Err()
}

// proposeBinCode is <STORE>-<code>, then -2, -3 ... until no bin or stock row
// holds it; the proposal is marked used so the next group cannot take it.
func proposeBinCode(g binCodeGroup, used map[string]bool) string {
	base := g.store + "-" + g.code
	next := base
	for i := 2; used[next]; i++ {
		next = fmt.Sprintf("%s-%d", base, i)
	}
	used[next] = true
	return next
}

func binCodeHealRecords(q healQuerier, schema string, limit int) ([]HealRecord, error) {
	groups, err := binCodeGroups(q, schema, limit)
	if err != nil || len(groups) == 0 {
		return nil, err
	}
	used, err := binCodesInUse(q, schema)
	if err != nil {
		return nil, err
	}
	unclear, err := binCodeUnclearRows(q, schema)
	if err != nil {
		return nil, err
	}
	first := map[string]string{} // code -> the items to count first
	for _, u := range unclear {
		if first[u.code] != "" {
			first[u.code] += ", "
		}
		first[u.code] += u.sku
	}
	out := make([]HealRecord, 0, len(groups))
	for _, g := range groups {
		label := g.code + " at " + g.store
		if first[g.code] != "" {
			label += " · count " + first[g.code] + " first"
		}
		out = append(out, HealRecord{Doctype: "Bin", ID: g.rep, Label: label,
			Current: g.code, Proposed: proposeBinCode(g, used)})
	}
	return out, nil
}

func applyBinCodeHeal(q healQuerier, schema string, typed map[string]string) (fixed, typedUsed int, err error) {
	groups, err := binCodeGroups(q, schema, 0)
	if err != nil || len(groups) == 0 {
		return 0, 0, err
	}
	stores := make([]string, 0, len(groups))
	for _, g := range groups {
		stores = append(stores, g.store)
	}
	var counting []string
	if err := q.QueryRow(fmt.Sprintf(`SELECT COALESCE(array_agg(DISTINCT data->>'location' ORDER BY data->>'location'), '{}')
		FROM %s.documents WHERE doctype = 'PhysicalInventory' AND deleted_at IS NULL
		 AND status NOT IN ('Closed', 'Cancelled') AND data->>'location' = ANY($1)`, schema),
		pq.Array(stores)).Scan(pq.Array(&counting)); err != nil {
		return 0, 0, err
	}
	if len(counting) > 0 {
		return 0, 0, &ValidationError{Code: "GLOBAL-0003", SubFor: "Physical Inventory",
			Message: fmt.Sprintf("a physical inventory is in progress at %s; close or cancel it, then run this heal", strings.Join(counting, ", "))}
	}
	unclear, err := binCodeUnclearRows(q, schema)
	if err != nil {
		return 0, 0, err
	}
	if len(unclear) > 0 {
		parts := make([]string, 0, len(unclear))
		for _, u := range unclear {
			parts = append(parts, fmt.Sprintf("%s in bin %s (stores %s)", u.sku, u.code, u.stores))
		}
		return 0, 0, &ValidationError{Code: "GLOBAL-0003", SubFor: "Bin Stock",
			Message: fmt.Sprintf("bin stock cannot be split between stores for %s; count those bins at each store and move the item out of them, then run this heal", strings.Join(parts, "; "))}
	}
	used, err := binCodesInUse(q, schema)
	if err != nil {
		return 0, 0, err
	}
	// Typed codes first, so a proposal never takes one.
	newCode := make([]string, len(groups))
	for i, g := range groups {
		t := typed["Bin/"+g.rep]
		if t == "" {
			continue
		}
		if used[t] {
			return 0, 0, &ValidationError{Code: "GLOBAL-0003", SubFor: "Bin Code",
				Message: fmt.Sprintf("bin code %s (for %s at %s) is already used; type another", t, g.code, g.store)}
		}
		used[t], newCode[i] = true, t
		typedUsed++
	}
	for i, g := range groups {
		if newCode[i] == "" {
			newCode[i] = proposeBinCode(g, used)
		}
		if n := utf8.RuneCountInString(newCode[i]); n > binCodeMaxLen {
			return 0, 0, &ValidationError{Code: "GLOBAL-0002", SubFor: "Bin Code",
				Message: fmt.Sprintf("new code for %s at %s has %d characters; type one of up to %d", g.code, g.store, n, binCodeMaxLen)}
		}
		if err := renameStoreBin(q, schema, g, newCode[i]); err != nil {
			return 0, 0, err
		}
		fixed++
	}
	return fixed, typedUsed, nil
}

// renameStoreBin moves one store's bin from g.code to to. LPN rows carry no
// store, so they follow the store's bin_stock rows of the same item and
// condition, and are renamed before those rows are.
func renameStoreBin(q healQuerier, schema string, g binCodeGroup, to string) error {
	stmts := []string{
		`UPDATE %[1]s.documents SET data = jsonb_set(data, '{bin_code}', to_jsonb($3::text)),
		        updated_at = CURRENT_TIMESTAMP, version = version + 1
		  WHERE doctype = 'Bin' AND deleted_at IS NULL AND data->>'bin_code' = $1 AND data->>'location' = $2`,
		`UPDATE %[1]s.bin_stock_lpn l SET bin_code = $3, updated_at = CURRENT_TIMESTAMP
		  WHERE l.bin_code = $1 AND EXISTS (SELECT 1 FROM %[1]s.bin_stock s
		        WHERE s.bin_code = $1 AND s.location_code = $2 AND s.sku = l.sku AND s.condition = l.condition)`,
		`UPDATE %[1]s.bin_stock SET bin_code = $3, updated_at = CURRENT_TIMESTAMP WHERE bin_code = $1 AND location_code = $2`,
		`UPDATE %[1]s.bin_stock_batch SET bin_code = $3, updated_at = CURRENT_TIMESTAMP WHERE bin_code = $1 AND location_code = $2`,
		`UPDATE %[1]s.bin_stock_owner SET bin_code = $3, updated_at = CURRENT_TIMESTAMP WHERE bin_code = $1 AND location_code = $2`,
		`UPDATE %[1]s.bin_allocation SET bin_code = $3, updated_at = CURRENT_TIMESTAMP WHERE bin_code = $1 AND location_code = $2`,
		`UPDATE %[1]s.documents SET data = jsonb_set(data, '{from_bin}', to_jsonb($3::text)),
		        updated_at = CURRENT_TIMESTAMP, version = version + 1
		  WHERE doctype = 'WarehouseTask' AND deleted_at IS NULL AND data->>'from_bin' = $1 AND data->>'location_code' = $2
		    AND status NOT IN ('Completed', 'Done', 'Cancelled')`,
		`UPDATE %[1]s.documents SET data = jsonb_set(data, '{to_bin}', to_jsonb($3::text)),
		        updated_at = CURRENT_TIMESTAMP, version = version + 1
		  WHERE doctype = 'WarehouseTask' AND deleted_at IS NULL AND data->>'to_bin' = $1 AND data->>'location_code' = $2
		    AND status NOT IN ('Completed', 'Done', 'Cancelled')`,
		`UPDATE %[1]s.documents SET data = jsonb_set(data, '{bin}', to_jsonb($3::text)),
		        updated_at = CURRENT_TIMESTAMP, version = version + 1
		  WHERE doctype = 'CycleCountLine' AND deleted_at IS NULL AND data->>'bin' = $1 AND data->>'location' = $2
		    AND status <> 'Posted'`,
		`UPDATE %[1]s.documents SET data = jsonb_set(data, '{current_bin}', to_jsonb($3::text)),
		        updated_at = CURRENT_TIMESTAMP, version = version + 1
		  WHERE doctype = 'SerialNumber' AND deleted_at IS NULL AND data->>'current_bin' = $1 AND data->>'location_code' = $2`,
	}
	for _, s := range stmts {
		if _, err := q.Exec(fmt.Sprintf(s, schema), g.code, g.store, to); err != nil {
			return fmt.Errorf("renaming bin %s at %s to %s: %w", g.code, g.store, to, err)
		}
	}
	return nil
}
