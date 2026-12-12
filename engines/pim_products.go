package engines

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"wholeops_erp/db"

	"github.com/lib/pq"
)

// Ask 500 (owner, 2026-12-10: "Streamline pims", "It should show all prduct to
// do dataentry", "Once grn done it should come to pims", "I need best and dead
// easy pims"; decisions 500.1 D1-D6 taken 2026-12-11). PIM's Products list:
// every design a posted GRN received (D1), one row per design (D2), at the
// stage it has reached:
//
//	To fill    one of its items still misses a field the completeness rules
//	           need (core fields, the category's and design's required
//	           attributes, approved content) - D3
//	Photos     no real photo on the design or its items
//	AI photos  a switched-on AI photo kind has nothing in its slot (only while
//	           AI photos are on)
//	Ready      all of the above done
//	Published  live on a channel
//
// Only the entry is kept (pim_products, 500.3); the stage is worked out on
// every read from the same scoring the Workbench uses (ListWorkbenchSKUs), so
// it is never stale. Writes from the product page go through the existing
// document endpoints (attribute values, content), never a second path.

const (
	PIMStageToFill    = "To fill"
	PIMStagePhotos    = "Photos"
	PIMStageAIPhotos  = "AI photos"
	PIMStageReady     = "Ready"
	PIMStagePublished = "Published"

	pimProductsMaxPage = 200
)

// PIMProductStages is the stages in order; To do is every stage before Ready.
var PIMProductStages = []string{PIMStageToFill, PIMStagePhotos, PIMStageAIPhotos, PIMStageReady, PIMStagePublished}

// PIMProductRow is one design on the Products list.
type PIMProductRow struct {
	Design    string `json:"design"`
	Name      string `json:"name"`
	Category  string `json:"category,omitempty"`
	Stage     string `json:"stage"`
	Next      string `json:"next"`
	Items     int    `json:"items"`
	Missing   int    `json:"missing"`
	Photos    int    `json:"photos"`
	AIMade    int    `json:"ai_made"`
	AINeeded  int    `json:"ai_needed"`
	GRN       string `json:"grn,omitempty"`
	EnteredAt string `json:"entered_at"`
}

// PIMProductList is one page of the list, with each stage's count over all of it.
type PIMProductList struct {
	Rows   []PIMProductRow `json:"rows"`
	Total  int             `json:"total"`
	Counts map[string]int  `json:"counts"`
	ToDo   int             `json:"to_do"`
}

// pimProductEntry is one stored entry.
type pimProductEntry struct {
	design, grn string
	at          time.Time
}

// --- entry ---------------------------------------------------------------------

// pimDesignsOfSKUsSQL maps item codes to the designs (ProductFamily) they belong to.
const pimDesignsOfSKUsSQL = `SELECT DISTINCT i.data->>'family' FROM %[1]s.documents i
	WHERE i.doctype = 'Item' AND i.deleted_at IS NULL AND i.id = ANY($1) AND COALESCE(i.data->>'family', '') <> ''
	  AND EXISTS (SELECT 1 FROM %[1]s.documents f WHERE f.doctype = 'ProductFamily' AND f.deleted_at IS NULL
	              AND (f.id = i.data->>'family' OR f.data->>'code' = i.data->>'family'))`

// addPIMProductsFromReceipt (500.3) puts the designs a posted receipt brought
// in on the Products list, once per design; a design already on it keeps its
// first entry. Called once the receipt has committed: a failure is logged and
// never undoes the receipt (the Data Healer's heal catches the design up).
func addPIMProductsFromReceipt(tenantID, grnID, userID string, items []interface{}) {
	var skus []string
	for _, it := range items {
		if m, ok := it.(map[string]interface{}); ok {
			if sku, _ := m["sku"].(string); sku != "" {
				skus = append(skus, sku)
			}
		}
	}
	if len(skus) == 0 {
		return
	}
	if n, err := enterPIMProducts(tenantID, skus, "GRN", grnID, userID); err != nil {
		LogSystemError(tenantID, "", "WARN", "PIMProducts", fmt.Sprintf("GRN %s: its designs could not join PIM's Products list (Settings › Data Healer catches them up): %v", grnID, err), "")
	} else if n > 0 {
		LogAuditEvent(tenantID, userID, "PIM_PRODUCTS", "ENTERED", fmt.Sprintf("GRN %s: %d design(s) on PIM's Products list", grnID, n))
	}
}

func enterPIMProducts(tenantID string, skus []string, source, grnID, userID string) (int, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return 0, err
	}
	res, err := db.DB.Exec(fmt.Sprintf(`INSERT INTO %[1]s.pim_products (design, source, grn, entered_by)
		SELECT d, $2, $3, $4 FROM (`+pimDesignsOfSKUsSQL+`) s(d)
		ON CONFLICT (design) DO NOTHING`, schema), pq.Array(skus), source, grnID, userID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// --- the list -------------------------------------------------------------------

// pimProductFacts is what the stage of one design is worked out from.
type pimProductFacts struct {
	name, category string
	items          []string
	missing        int
	published      bool
	photos         int
	aiKinds        map[string]bool
}

// pimProductStage is a design's stage and what to do next (a few words).
func pimProductStage(f pimProductFacts, aiOn []AIPhotoInstruction) (stage, next string, made, needed int) {
	for _, k := range aiOn {
		needed++
		if f.aiKinds[k.Key] {
			made++
		}
	}
	switch {
	case f.published:
		return PIMStagePublished, "Live", made, needed
	case f.missing > 0:
		return PIMStageToFill, fmt.Sprintf("%d to fill", f.missing), made, needed
	case f.photos == 0:
		return PIMStagePhotos, "Add a photo", made, needed
	case made < needed:
		return PIMStageAIPhotos, fmt.Sprintf("%d of %d AI photos", made, needed), made, needed
	}
	return PIMStageReady, "Publish", made, needed
}

// aiPhotoKindsOn is the AI photo kinds a design needs: the switched-on ones,
// none while AI photos are off.
func aiPhotoKindsOn(tenantID string) ([]AIPhotoInstruction, error) {
	s, err := loadAIPhotos(tenantID)
	if err != nil || s == nil || !s.Enabled {
		return nil, err
	}
	var out []AIPhotoInstruction
	for _, i := range s.Instructions {
		if i.On {
			out = append(out, i)
		}
	}
	return out, nil
}

// pimProductRows works out the stage of every design given (all entries when
// designs is nil), newest entry first.
func pimProductRows(tenantID string, designs []string) ([]PIMProductRow, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	q := fmt.Sprintf(`SELECT design, grn, entered_at FROM %s.pim_products`, schema)
	args := []interface{}{}
	if designs != nil {
		q += ` WHERE design = ANY($1)`
		args = append(args, pq.Array(designs))
	}
	rows, err := db.DB.Query(q+` ORDER BY entered_at DESC, design`, args...)
	if err != nil {
		return nil, err
	}
	var entries []pimProductEntry
	for rows.Next() {
		var e pimProductEntry
		if err := rows.Scan(&e.design, &e.grn, &e.at); err != nil {
			rows.Close()
			return nil, err
		}
		entries = append(entries, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]PIMProductRow, 0, len(entries))
	if len(entries) == 0 {
		return out, nil
	}
	codes := make([]string, len(entries))
	for i, e := range entries {
		codes[i] = e.design
	}
	facts, err := pimProductFactsFor(tenantID, schema, codes)
	if err != nil {
		return nil, err
	}
	aiOn, err := aiPhotoKindsOn(tenantID)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		f := facts[e.design]
		stage, next, made, needed := pimProductStage(f, aiOn)
		out = append(out, PIMProductRow{Design: e.design, Name: f.name, Category: f.category, Stage: stage, Next: next,
			Items: len(f.items), Missing: f.missing, Photos: f.photos, AIMade: made, AINeeded: needed, GRN: e.grn,
			EnteredAt: e.at.UTC().Format(time.RFC3339)})
	}
	return out, nil
}

// pimProductFactsFor reads, set-based, what each design's stage needs: its
// items and their completeness (the Workbench's scoring), its real photos and
// the AI photo kinds in its slots (on the design or any of its items).
func pimProductFactsFor(tenantID, schema string, designs []string) (map[string]pimProductFacts, error) {
	facts := make(map[string]pimProductFacts, len(designs))
	for _, d := range designs {
		facts[d] = pimProductFacts{aiKinds: map[string]bool{}}
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT COALESCE(f.data->>'code', f.id), COALESCE(f.data->>'name', ''), COALESCE(f.data->>'category', '')
		FROM %s.documents f WHERE f.doctype = 'ProductFamily' AND f.deleted_at IS NULL AND (f.id = ANY($1) OR f.data->>'code' = ANY($1))`, schema), pq.Array(designs))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var code, name, category string
		if err := rows.Scan(&code, &name, &category); err != nil {
			rows.Close()
			return nil, err
		}
		if f, ok := facts[code]; ok {
			f.name, f.category = name, category
			facts[code] = f
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// The design's items: the owners its photos may sit on, and what is scored.
	owner := map[string]string{} // media owner (design or item) -> design
	for _, d := range designs {
		owner[d] = d
	}
	rows, err = db.DB.Query(fmt.Sprintf(`SELECT id, data->>'family', COALESCE(data->>'category', '') FROM %s.documents
		WHERE doctype = 'Item' AND deleted_at IS NULL AND data->>'family' = ANY($1) ORDER BY id`, schema), pq.Array(designs))
	if err != nil {
		return nil, err
	}
	var skus []string
	for rows.Next() {
		var id, design, category string
		if err := rows.Scan(&id, &design, &category); err != nil {
			rows.Close()
			return nil, err
		}
		f := facts[design]
		f.items = append(f.items, id)
		if f.category == "" {
			f.category = category
		}
		facts[design] = f
		owner[id] = design
		skus = append(skus, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(skus) > 0 {
		scored, err := ListWorkbenchSKUs(tenantID, "", skus)
		if err != nil {
			return nil, err
		}
		for _, w := range scored {
			d, ok := owner[w.ItemCode]
			if !ok {
				continue
			}
			f := facts[d]
			f.missing += w.MissingCount
			f.published = f.published || w.Status == "Published"
			facts[d] = f
		}
	}
	owners := make([]string, 0, len(owner))
	for o := range owner {
		owners = append(owners, o)
	}
	rows, err = db.DB.Query(fmt.Sprintf(`SELECT data->>'item', COALESCE(data->>'ai_generated', '') = 'Yes', COALESCE(data->>'ai_instruction', '')
		FROM %s.documents WHERE doctype = 'ProductMedia' AND status = 'Active' AND deleted_at IS NULL
		  AND data->>'item' = ANY($1) AND COALESCE(data->>'file_type', '') LIKE 'image/%%'`, schema), pq.Array(owners))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var o, kind string
		var ai bool
		if err := rows.Scan(&o, &ai, &kind); err != nil {
			return nil, err
		}
		d := owner[o]
		f := facts[d]
		if ai {
			f.aiKinds[kind] = true
		} else {
			f.photos++
		}
		facts[d] = f
	}
	return facts, rows.Err()
}

// ListPIMProducts is one page of the Products list. stage is one stage, "To
// do" (every stage before Ready) or "" for all; q matches the design code or name.
func ListPIMProducts(tenantID, stage, q string, limit, offset int) (*PIMProductList, error) {
	all, err := pimProductRows(tenantID, nil)
	if err != nil {
		return nil, err
	}
	out := &PIMProductList{Rows: []PIMProductRow{}, Counts: map[string]int{}}
	for _, s := range PIMProductStages {
		out.Counts[s] = 0
	}
	q = strings.ToLower(strings.TrimSpace(q))
	var shown []PIMProductRow
	for _, r := range all {
		out.Counts[r.Stage]++
		toDo := r.Stage != PIMStageReady && r.Stage != PIMStagePublished
		if toDo {
			out.ToDo++
		}
		switch {
		case stage == "To do" && !toDo:
			continue
		case stage != "" && stage != "To do" && r.Stage != stage:
			continue
		case q != "" && !strings.Contains(strings.ToLower(r.Design), q) && !strings.Contains(strings.ToLower(r.Name), q):
			continue
		}
		shown = append(shown, r)
	}
	// Furthest from done first, then the newest received.
	rank := map[string]int{}
	for i, s := range PIMProductStages {
		rank[s] = i
	}
	sort.SliceStable(shown, func(i, j int) bool { return rank[shown[i].Stage] < rank[shown[j].Stage] })
	out.Total = len(shown)
	if limit <= 0 || limit > pimProductsMaxPage {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	if offset < len(shown) {
		out.Rows = shown[offset:min(offset+limit, len(shown))]
	}
	return out, nil
}

// --- one product ------------------------------------------------------------------

// PIMProductItem is one combination of a design on its product page.
type PIMProductItem struct {
	Code    string   `json:"code"`
	Name    string   `json:"name"`
	Score   float64  `json:"score"`
	Status  string   `json:"status"`
	Missing []string `json:"missing"`
}

// PIMProductField is one field still to fill, with the items that miss it.
// Attribute is the attribute code when it is an attribute value - those are
// filled once for the whole design (500.1 D2); other fields open the item.
type PIMProductField struct {
	Label     string   `json:"label"`
	Attribute string   `json:"attribute,omitempty"`
	Type      string   `json:"type,omitempty"`
	Options   string   `json:"options,omitempty"`
	Content   bool     `json:"content,omitempty"`
	Items     []string `json:"items"`
}

// PIMProductDetail is the product page (500.4): Details, Photos, Publish.
type PIMProductDetail struct {
	PIMProductRow
	ProductItems []PIMProductItem  `json:"product_items"`
	Fields       []PIMProductField `json:"fields"`
	AIKinds      []string          `json:"ai_kinds"`
}

// GetPIMProduct is one design's product page. A design not on the list is not found.
func GetPIMProduct(tenantID, design string) (*PIMProductDetail, error) {
	design = strings.TrimSpace(design)
	rows, err := pimProductRows(tenantID, []string{design})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, &ValidationError{Code: "GLOBAL-0004", Message: fmt.Sprintf("design %s is not on PIM's Products list", design)}
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	out := &PIMProductDetail{PIMProductRow: rows[0], ProductItems: []PIMProductItem{}, Fields: []PIMProductField{}, AIKinds: []string{}}
	if kinds, err := aiPhotoKindsOn(tenantID); err == nil {
		for _, k := range kinds {
			out.AIKinds = append(out.AIKinds, k.Name)
		}
	}
	itemRows, err := db.DB.Query(fmt.Sprintf(`SELECT id, COALESCE(data->>'name', '') FROM %s.documents
		WHERE doctype = 'Item' AND deleted_at IS NULL AND data->>'family' = $1 ORDER BY id LIMIT 100`, schema), design)
	if err != nil {
		return nil, err
	}
	var items []PIMProductItem
	for itemRows.Next() {
		var it PIMProductItem
		if err := itemRows.Scan(&it.Code, &it.Name); err != nil {
			itemRows.Close()
			return nil, err
		}
		items = append(items, it)
	}
	itemRows.Close()
	if err := itemRows.Err(); err != nil {
		return nil, err
	}
	labels, err := pimAttributeLabels(schema)
	if err != nil {
		return nil, err
	}
	byLabel := map[string]*PIMProductField{}
	var order []string
	for _, it := range items {
		c, err := CalculateCompleteness(tenantID, it.Code, "en", "")
		if err != nil {
			return nil, err
		}
		it.Score, it.Status, it.Missing = c.Score, c.EnrichmentStatus, c.MissingFields
		out.ProductItems = append(out.ProductItems, it)
		for _, m := range c.MissingFields {
			f, ok := byLabel[m]
			if !ok {
				f = &PIMProductField{Label: m, Items: []string{}}
				if a, ok := labels[m]; ok {
					f.Attribute, f.Type, f.Options = a.code, a.typ, a.options
				}
				f.Content = strings.HasPrefix(m, "Approved Content")
				byLabel[m] = f
				order = append(order, m)
			}
			f.Items = append(f.Items, it.Code)
		}
	}
	for _, m := range order {
		out.Fields = append(out.Fields, *byLabel[m])
	}
	return out, nil
}

type pimAttrLabel struct{ code, typ, options string }

// pimAttributeLabels maps an attribute's label (as completeness names a missing
// one) to its code, type and options.
func pimAttributeLabels(schema string) (map[string]pimAttrLabel, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT COALESCE(NULLIF(data->>'code', ''), id), COALESCE(NULLIF(data->>'label', ''), id), COALESCE(data->>'value_type', ''), COALESCE(data->>'value_options', '')
		FROM %s.documents WHERE doctype = 'ProductAttributeDef' AND deleted_at IS NULL`, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]pimAttrLabel{}
	for rows.Next() {
		var code, label, typ, options string
		if err := rows.Scan(&code, &label, &typ, &options); err != nil {
			return nil, err
		}
		out[label] = pimAttrLabel{code: code, typ: typ, options: options}
	}
	return out, rows.Err()
}
