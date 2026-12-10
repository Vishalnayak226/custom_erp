package engines

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/lib/pq"

	"wholeops_erp/db"
)

// Item 496.8 (ask 496, smarter ERP phase 3a): aged stock becomes a Draft
// markdown plan. An item is aged at a store when its last GRN into that
// store is older than inventory.aged_markdown_days (the rule of the Ageing
// inventory value report, R9019), it still has stock there, and in the last
// 60 days it sold less than a tenth of that stock. Each store with such
// items gets one Draft MarkdownPlan at inventory.aged_markdown_percent off,
// for 30 days from tomorrow; the merchandiser edits and schedules it on
// Markdowns. An item a live plan (Draft or Scheduled, not yet ended) already
// covers at that store is left out, so pressing again drafts only what is new.

const (
	SettingAgedMarkdownDrafts  = "inventory.aged_markdown_drafts"
	SettingAgedMarkdownDays    = "inventory.aged_markdown_days"
	SettingAgedMarkdownPercent = "inventory.aged_markdown_percent"

	agedMarkdownSalesDays = 60
	agedMarkdownWeakShare = 0.10
	agedMarkdownPlanDays  = 30
	agedMarkdownMaxItems  = 300
	AgedMarkdownSource    = "aged-stock"
)

func init() {
	RegisterSetting(SettingDefinition{Key: SettingAgedMarkdownDrafts, Module: "Inventory",
		Label: "Draft markdown plans from aged stock", Type: SettingTypeBool, Default: "true",
		Description: "Markdowns › From aged stock drafts one plan per store. Nothing is scheduled until a person does it."})
	RegisterSetting(SettingDefinition{Key: SettingAgedMarkdownDays, Module: "Inventory",
		Label: "Aged means no GRN for", Type: SettingTypeInt, Default: "90", Unit: "days",
		Min: settingBound(30), Max: settingBound(730),
		Description: "Days since the item's last GRN into the store."})
	RegisterSetting(SettingDefinition{Key: SettingAgedMarkdownPercent, Module: "Inventory",
		Label: "Markdown on a drafted plan", Type: SettingTypeFloat, Default: "20", Unit: "% off",
		Min: settingBound(1), Max: settingBound(90),
		Description: "The percent off a drafted plan starts with. The plan can be changed before it is scheduled."})
}

// AgedMarkdownDraft is one Draft plan made for one store.
type AgedMarkdownDraft struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Store   string `json:"store"`
	Items   int    `json:"items"`
	LeftOut int    `json:"left_out,omitempty"` // aged items past the plan's limit
}

// AgedMarkdownResult is what one press drafted.
type AgedMarkdownResult struct {
	Drafts  []AgedMarkdownDraft `json:"drafts"`
	Covered int                 `json:"covered"` // aged items a live plan already holds
	Days    int                 `json:"days"`
	Percent float64             `json:"percent"`
}

// ErrAgedMarkdownOff is returned when the client has switched the drafts off.
var ErrAgedMarkdownOff = fmt.Errorf("drafts from aged stock are switched off (Settings › Inventory)")

type agedLine struct {
	store, sku   string
	onHand, sold float64
	lastGRN      string
}

type agedStore struct {
	id, name  string
	warehouse bool
}

// DraftAgedStockMarkdowns drafts the plans for the stores access allows.
func DraftAgedStockMarkdowns(tenantID, userID string, access StoreAccess) (*AgedMarkdownResult, error) {
	if !GetSettingBool(tenantID, SettingAgedMarkdownDrafts) {
		return nil, ErrAgedMarkdownOff
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	days := GetSettingInt(tenantID, SettingAgedMarkdownDays)
	if days < 1 {
		days = 90
	}
	pct := GetSettingFloat(tenantID, SettingAgedMarkdownPercent)
	if !(pct > 0 && pct < 100) {
		pct = 20
	}
	res := &AgedMarkdownResult{Drafts: []AgedMarkdownDraft{}, Days: days, Percent: pct}

	lines, err := agedStockLines(schema, days)
	if err != nil {
		return nil, err
	}
	stores, err := agedStoreDirectory(schema)
	if err != nil {
		return nil, err
	}
	var kept []agedLine
	skus := map[string]bool{}
	for _, l := range lines {
		st, known := stores[strings.ToLower(l.store)]
		if !access.Allows(l.store) || (known && st.warehouse) {
			continue // another person's store, or a warehouse, which sells at no price
		}
		kept = append(kept, l)
		skus[l.sku] = true
	}
	if len(kept) == 0 {
		return res, nil
	}
	category, err := agedItemCategories(schema, skus)
	if err != nil {
		return nil, err
	}
	plans, err := loadMarkdownPlans(tenantID)
	if err != nil {
		return nil, err
	}
	today := BusinessToday()
	var live []markdownPlan
	for _, p := range plans {
		if (p.Status == MarkdownDraft || p.Status == MarkdownScheduled) && (p.To == "" || p.To >= today) {
			live = append(live, p)
		}
	}
	keysOf := map[string][]string{}
	covered := func(store, sku string) bool {
		keys, ok := keysOf[store]
		if !ok {
			keys = storeKeys(tenantID, store)
			keysOf[store] = keys
		}
		for _, p := range live {
			if len(p.Stores) > 0 {
				hit := false
				for _, k := range keys {
					if csvHas(p.Stores, k) {
						hit = true
						break
					}
				}
				if !hit {
					continue
				}
			}
			if csvHas(p.Items, sku) || (p.Category != "" && strings.EqualFold(p.Category, category[sku])) {
				return true
			}
		}
		return false
	}

	byStore := map[string][]agedLine{}
	var order []string
	for _, l := range kept {
		if covered(l.store, l.sku) {
			res.Covered++
			continue
		}
		if _, seen := byStore[l.store]; !seen {
			order = append(order, l.store)
		}
		byStore[l.store] = append(byStore[l.store], l)
	}
	if len(order) == 0 {
		return res, nil
	}
	sort.Strings(order)

	start, _ := time.Parse("2006-01-02", today)
	start = start.AddDate(0, 0, 1)
	from, to := start.Format("2006-01-02"), start.AddDate(0, 0, agedMarkdownPlanDays-1).Format("2006-01-02")

	tx, err := db.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for _, store := range order {
		ls := byStore[store]
		// Most stock first: the lines that free the most shelf lead the plan.
		sort.SliceStable(ls, func(i, j int) bool {
			if ls[i].onHand != ls[j].onHand {
				return ls[i].onHand > ls[j].onHand
			}
			return ls[i].sku < ls[j].sku
		})
		left := 0
		if len(ls) > agedMarkdownMaxItems {
			left = len(ls) - agedMarkdownMaxItems
			ls = ls[:agedMarkdownMaxItems]
		}
		codes := make([]string, len(ls))
		for i, l := range ls {
			codes[i] = l.sku
		}
		ref, label := store, store
		if st, ok := stores[strings.ToLower(store)]; ok {
			ref = st.id // the value the Markdowns store list selects
			if st.name != "" {
				label = st.name
			}
		}
		plan := map[string]interface{}{
			"name":        fmt.Sprintf("Aged stock · %s · %s", label, today),
			"items":       strings.Join(codes, ", "),
			"percent_off": pct,
			"start_date":  from,
			"end_date":    to,
			"stores":      ref,
			"status":      MarkdownDraft,
			"source":      AgedMarkdownSource,
			"aged_days":   days,
		}
		if err := ValidateMarkdownPlan(plan); err != nil {
			return nil, err
		}
		b, _ := json.Marshal(plan)
		id := NewDocID("MDP")
		if _, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, 'MarkdownPlan', $2, $3, $4)`, schema),
			id, b, MarkdownDraft, userID); err != nil {
			return nil, err
		}
		res.Drafts = append(res.Drafts, AgedMarkdownDraft{ID: id, Name: plan["name"].(string), Store: label, Items: len(codes), LeftOut: left})
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return res, nil
}

// agedStockLines reads every store-and-item whose last GRN is older than
// days, with stock still on hand and weak sales. One pass over the ledger,
// the same one the Ageing inventory value report makes.
func agedStockLines(schema string, days int) ([]agedLine, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`WITH moves AS (
			SELECT data->>'warehouse_id' AS store, data->>'item_id' AS sku,
				MAX(created_at) FILTER (WHERE data->>'voucher_type' = 'GRN') AS last_grn,
				COALESCE(SUM(-COALESCE((data->>'qty')::numeric, 0)) FILTER (
					WHERE data->>'voucher_type' IN ('POSInvoice', 'SalesOrder', 'FulfillmentTask')
					AND COALESCE((data->>'qty')::numeric, 0) < 0
					AND created_at >= now() - make_interval(days => $2)), 0) AS sold
			FROM %[1]s.documents WHERE doctype = 'StockLedgerEntry' AND deleted_at IS NULL
			GROUP BY 1, 2)
		SELECT a.location_code, a.sku, SUM(COALESCE(a.on_hand, 0)), to_char(m.last_grn, 'YYYY-MM-DD'), m.sold
		FROM %[1]s.inventory_availability a
		JOIN moves m ON m.store = a.location_code AND m.sku = a.sku
		WHERE m.last_grn < now() - make_interval(days => $1)
		GROUP BY a.location_code, a.sku, m.last_grn, m.sold
		HAVING SUM(COALESCE(a.on_hand, 0)) > 0 AND m.sold < SUM(COALESCE(a.on_hand, 0)) * $3::numeric
		ORDER BY 1, 2 LIMIT 20000`, schema), days, agedMarkdownSalesDays, agedMarkdownWeakShare)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []agedLine
	for rows.Next() {
		var l agedLine
		if err := rows.Scan(&l.store, &l.sku, &l.onHand, &l.lastGRN, &l.sold); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// agedStoreDirectory maps each Location's id and code (lower case) to it.
func agedStoreDirectory(schema string) (map[string]agedStore, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id, COALESCE(data->>'code', ''), COALESCE(data->>'name', ''),
		LOWER(COALESCE(NULLIF(data->>'type', ''), data->>'location_type', ''))
		FROM %s.documents WHERE doctype = 'Location' AND deleted_at IS NULL`, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]agedStore{}
	for rows.Next() {
		var id, code, name, kind string
		if err := rows.Scan(&id, &code, &name, &kind); err != nil {
			return nil, err
		}
		st := agedStore{id: id, name: name, warehouse: strings.Contains(kind, "warehouse")}
		out[strings.ToLower(id)] = st
		if code != "" {
			out[strings.ToLower(code)] = st
		}
	}
	return out, rows.Err()
}

// agedItemCategories reads each item's category, for plans named by category.
func agedItemCategories(schema string, skus map[string]bool) (map[string]string, error) {
	list := make([]string, 0, len(skus))
	for s := range skus {
		list = append(list, s)
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT COALESCE(data->>'code', id), COALESCE(data->>'category', '')
		FROM %s.documents WHERE doctype = 'Item' AND deleted_at IS NULL AND COALESCE(data->>'code', id) = ANY($1)`, schema), pq.Array(list))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var sku, cat string
		if err := rows.Scan(&sku, &cat); err != nil {
			return nil, err
		}
		out[sku] = cat
	}
	return out, rows.Err()
}
