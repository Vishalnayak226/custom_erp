package engines

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"wholeops_erp/db"

	"github.com/lib/pq"
)

// PIM Foundation MVP (Stage 15, PIM Module Developer Blueprint v1.0) plus
// V2 alignment (Stage 15.2, Blueprint V2 - Repo-Enhanced): completeness
// scoring, variant-uniqueness validation, and (as of 15.2) locale/channel-
// scoped completeness plus the PIMProductProfile derived-status write-
// through. The Family/Attribute framework, Content enrichment (approval-
// gated via the existing engines/approval.go, Stage 13.8) and Item's
// family/variant fields are all plain generic doctypes (see
// db/migrations/migration.sql sections 31-32) needing no Go code of their own - this
// file only holds what can't be generic CRUD: scoring a product's
// readiness, deriving its overall enrichment_status, and preventing two
// variant Items from sharing the same option combination under one parent.

// pimProductProfileStatuses that are publish-outcome-owned - CalculateCompleteness
// never downgrades a profile out of one of these; only engines/pim_publish.go
// (or an explicit archive action) does, since completeness recompute has no
// visibility into actual publish attempts.
var publishOwnedStatuses = map[string]bool{
	"Ready to Publish": true,
	"Published":        true,
	"Publish Failed":   true,
	"Archived":         true,
}

// coreItemFields are always checked for completeness regardless of family.
var coreItemFields = []string{"name", "barcode", "category", "hsn_code", "gst_rate", "family"}

type CompletenessResult struct {
	ItemCode           string   `json:"item_code"`
	Family             string   `json:"family"`
	Locale             string   `json:"locale"`
	ChannelID          string   `json:"channel_id,omitempty"`
	Score              float64  `json:"score"`
	TotalChecks        int      `json:"total_checks"`
	PassedChecks       int      `json:"passed_checks"`
	MissingFields      []string `json:"missing_fields"`
	HasApprovedContent bool     `json:"has_approved_content"`
	EnrichmentStatus   string   `json:"enrichment_status"`
}

type WorkbenchEntry struct {
	ItemCode     string  `json:"item_code"`
	Name         string  `json:"name"`
	Family       string  `json:"family"`
	Status       string  `json:"status"`
	Score        float64 `json:"score"`
	MissingCount int     `json:"missing_count"`
}

type familyAttribute struct {
	AttributeCode string
	Label         string
}

func fetchItemDoc(tenantID, itemCode string) (data map[string]interface{}, status string, err error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, "", err
	}
	var dataStr string
	err = db.DB.QueryRow(fmt.Sprintf(`SELECT data, status FROM %s.documents WHERE doctype = 'Item' AND id = $1`, schema), itemCode).Scan(&dataStr, &status)
	if err != nil {
		return nil, "", err
	}
	if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
		return nil, "", err
	}
	return data, status, nil
}

func isFieldFilled(data map[string]interface{}, field string) bool {
	val, exists := data[field]
	if !exists || val == nil {
		return false
	}
	return strings.TrimSpace(fmt.Sprintf("%v", val)) != ""
}

// fetchMandatoryFamilyAttributes returns the attribute code+label pairs
// marked mandatory=Yes for a family. Link field values store the target
// document's id (== its human-readable code, by this codebase's own "id:
// code" creation convention), so a second lookup against
// ProductAttributeDef resolves the display label - no real SQL JOIN is
// possible across JSONB documents, same sequential-lookup pattern
// fetchBOM (engines/manufacturing.go) already uses for its parent_item.
func fetchMandatoryFamilyAttributes(tenantID, family string) ([]familyAttribute, error) {
	if family == "" {
		return nil, nil
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT data->>'attribute' FROM %s.documents
		WHERE doctype = 'ProductFamilyAttribute' AND data->>'family' = $1 AND data->>'mandatory' = 'Yes' ORDER BY id`, schema), family)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var codes []string
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		if code != "" {
			codes = append(codes, code)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]familyAttribute, 0, len(codes))
	for _, code := range codes {
		label := code
		var l string
		if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->>'label', '') FROM %s.documents WHERE doctype = 'ProductAttributeDef' AND id = $1`, schema), code).Scan(&l); err == nil && l != "" {
			label = l
		}
		out = append(out, familyAttribute{AttributeCode: code, Label: label})
	}
	return out, nil
}

// attributeValueID mirrors ProductAttributeValue's Stage 15 base id
// convention ("<item>::<attribute>") for the global/default row, and
// extends it (Stage 26.4.1) with a locale/channel suffix for a scoped
// override row - a distinct document per combination, never colliding with
// the global row a blank locale+channel always resolves to.
func attributeValueID(itemCode, attributeCode, locale, channelCode string, market ...string) string {
	id := itemCode + "::" + attributeCode
	if locale != "" || channelCode != "" {
		id += "::" + locale + "::" + channelCode
	}
	// 47.13.4: a market's own value is its own row, a "::market" suffix on the above.
	if len(market) > 0 && market[0] != "" {
		id += "::" + market[0]
	}
	return id
}

// ResolveAttributeValue (Stage 26.4.1) returns the most specific
// ProductAttributeValue for an item+attribute: an override scoped to both
// locale and channel wins, then locale-only, then channel-only, then the
// global (blank locale, blank channel) row - one query rather than four
// round-trips, using an ORDER BY "does this row match the request" trick
// instead of a procedural fallback chain. Passing "" for locale and/or
// channelCode (the pre-26.4.1 call shape) only ever matches the global row,
// so every existing caller keeps its old behavior unchanged.
func ResolveAttributeValue(tenantID, itemCode, attributeCode, locale, channelCode string) (string, error) {
	value, err := resolveOwnAttributeValue(tenantID, itemCode, attributeCode, locale, channelCode)
	if err != nil || strings.TrimSpace(value) != "" || !GetSettingBool(tenantID, SettingDesignValuesFallback) {
		return value, err
	}
	// 146.5.5: no value of its own - use the design's (the parent Item's).
	schema, serr := db.GetTenantSchema(tenantID)
	if serr != nil {
		return value, nil
	}
	if design := designCodeOf(schema, itemCode); design != "" && design != itemCode {
		if dv, derr := resolveOwnAttributeValue(tenantID, design, attributeCode, locale, channelCode); derr == nil {
			return dv, nil
		}
	}
	return value, nil
}

// resolveOwnAttributeValue is the item's own most specific value.
func resolveOwnAttributeValue(tenantID, itemCode, attributeCode, locale, channelCode string) (string, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", err
	}
	var value string
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT COALESCE(data->>'value', '') FROM %s.documents
		WHERE doctype = 'ProductAttributeValue' AND data->>'item' = $1 AND data->>'attribute' = $2
			AND (COALESCE(data->>'locale', '') = $3 OR COALESCE(data->>'locale', '') = '')
			AND (COALESCE(data->>'channel', '') = $4 OR COALESCE(data->>'channel', '') = '')
		ORDER BY
			(COALESCE(data->>'locale', '') = $3 AND $3 != '') DESC,
			(COALESCE(data->>'channel', '') = $4 AND $4 != '') DESC
		LIMIT 1`, schema), itemCode, attributeCode, locale, channelCode).Scan(&value)
	if err != nil {
		return "", nil // no row yet - not filled, not an error
	}
	return value, nil
}

// attributeValueFilled checks whether ResolveAttributeValue finds a
// non-empty value for this item+attribute, scoped to locale/channel if
// given (blank for both checks only the global row, same as before Stage
// 26.4.1's locale/channel overrides existed).
func attributeValueFilled(tenantID, itemCode, attributeCode, locale, channelCode string) (bool, error) {
	value, err := ResolveAttributeValue(tenantID, itemCode, attributeCode, locale, channelCode)
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(value) != "", nil
}

// hasApprovedContent checks whether a ProductContent for the given locale
// (V2 alignment: locale-scoped, not "any language") exists for the item
// with status Approved.
func hasApprovedContent(tenantID, itemCode, locale string) (bool, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return false, err
	}
	var count int
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT COUNT(*) FROM %s.documents
		WHERE doctype = 'ProductContent' AND data->>'product_id' = $1 AND data->>'language' = $2 AND status = 'Approved'`, schema), itemCode, locale).Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// hasPendingContent checks whether a ProductContent for the given locale is
// currently Pending Approval - used to derive the "Pending Approval"
// enrichment_status.
func hasPendingContent(tenantID, itemCode, locale string) (bool, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return false, err
	}
	var count int
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT COUNT(*) FROM %s.documents
		WHERE doctype = 'ProductContent' AND data->>'product_id' = $1 AND data->>'language' = $2 AND status = 'Pending Approval'`, schema), itemCode, locale).Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

type channelFieldRule struct {
	TargetField string
	SourceField string
}

// fetchChannelMandatoryFields returns the ChannelFieldMap rows marked
// mandatory=Yes for a channel - a field optional in ERP/PIM core can still
// block publish-readiness for that specific channel (V2 §7/§14).
func fetchChannelMandatoryFields(tenantID, channelID string) ([]channelFieldRule, error) {
	if channelID == "" {
		return nil, nil
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT COALESCE(data->>'source_field', ''), COALESCE(data->>'target_field', '') FROM %s.documents
		WHERE doctype = 'ChannelFieldMap' AND data->>'channel' = $1 AND data->>'mandatory' = 'Yes'`, schema), channelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []channelFieldRule
	for rows.Next() {
		var r channelFieldRule
		if err := rows.Scan(&r.SourceField, &r.TargetField); err != nil {
			return nil, err
		}
		if r.SourceField != "" {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

// channelFieldFilled checks a channel field mapping's source_field against
// the Item's own data first (covers core fields like name/barcode), then
// falls back to treating it as a ProductAttributeValue attribute code
// (covers PIM-enriched fields like polish/warranty).
func channelFieldFilled(tenantID, itemCode string, itemData map[string]interface{}, sourceField, locale, channelID string) (bool, error) {
	if _, exists := itemData[sourceField]; exists {
		return isFieldFilled(itemData, sourceField), nil
	}
	return attributeValueFilled(tenantID, itemCode, sourceField, locale, channelID)
}

// scoreCoreCompleteness is the scoring rule shared by CalculateCompleteness
// (one item) and ListWorkbench (many, from bulk lookups): the core fields,
// the family's mandatory attributes, then approved content for the locale.
func scoreCoreCompleteness(data map[string]interface{}, attrs []familyAttribute, filledAttrs map[string]bool, hasContent bool, locale string) (passed, total int, missing []string) {
	missing = []string{}
	for _, f := range coreItemFields {
		total++
		if isFieldFilled(data, f) {
			passed++
		} else if f == "family" {
			missing = append(missing, "Product Family")
		} else {
			missing = append(missing, f)
		}
	}
	for _, a := range attrs {
		total++
		if filledAttrs[a.AttributeCode] {
			passed++
		} else {
			missing = append(missing, a.Label)
		}
	}
	total++
	if hasContent {
		passed++
	} else {
		missing = append(missing, fmt.Sprintf("Approved Content (%s)", locale))
	}
	return passed, total, missing
}

func completenessScore(passed, total int) float64 {
	if total == 0 {
		return 0
	}
	return math.Round(float64(passed)/float64(total)*1000) / 10
}

// CalculateCompleteness scores an Item 0-100 against its core ERP fields,
// its family's mandatory attributes (if a family is set), whether it has
// approved PIM content for the given locale, and (if channelID is set) that
// channel's mandatory field mappings - V2's "Completeness Score =
// valid_required_values / total_required_values for each Family + Channel +
// Locale combination" (blueprint V2 §9). Also derives and write-throughs
// the item's PIMProductProfile.enrichment_status (see the publishOwnedStatuses
// note above the type declarations). locale defaults to "en" if blank.
func CalculateCompleteness(tenantID, itemCode, locale, channelID string) (*CompletenessResult, error) {
	if locale == "" {
		locale = "en"
	}

	data, _, err := fetchItemDoc(tenantID, itemCode)
	if err != nil {
		return nil, fmt.Errorf("item not found: %v", err)
	}
	family, _ := data["family"].(string)

	result := &CompletenessResult{ItemCode: itemCode, Family: family, Locale: locale, ChannelID: channelID}

	attrs, err := fetchMandatoryFamilyAttributes(tenantID, family)
	if err != nil {
		return nil, err
	}
	if ruleIdx, rErr := loadCategoryRuleIndex(tenantID); rErr != nil { // 168.12: the item's category adds or drops attributes
		return nil, rErr
	} else {
		attrs = ruleIdx.mergeAttrs(strField(data, "category"), attrs)
	}
	filledAttrs := make(map[string]bool, len(attrs))
	for _, a := range attrs {
		filled, err := attributeValueFilled(tenantID, itemCode, a.AttributeCode, locale, channelID)
		if err != nil {
			return nil, err
		}
		filledAttrs[a.AttributeCode] = filled
	}

	hasContent, err := hasApprovedContent(tenantID, itemCode, locale)
	if err != nil {
		return nil, err
	}
	result.HasApprovedContent = hasContent
	var missing []string
	result.PassedChecks, result.TotalChecks, missing = scoreCoreCompleteness(data, attrs, filledAttrs, hasContent, locale)

	if channelID != "" {
		channelFields, err := fetchChannelMandatoryFields(tenantID, channelID)
		if err != nil {
			return nil, err
		}
		for _, cf := range channelFields {
			result.TotalChecks++
			filled, err := channelFieldFilled(tenantID, itemCode, data, cf.SourceField, locale, channelID)
			if err != nil {
				return nil, err
			}
			if filled {
				result.PassedChecks++
			} else {
				missing = append(missing, fmt.Sprintf("Channel field: %s", cf.TargetField))
			}
		}
	}

	result.MissingFields = missing
	result.Score = completenessScore(result.PassedChecks, result.TotalChecks)

	pending, err := hasPendingContent(tenantID, itemCode, locale)
	if err != nil {
		return nil, err
	}
	result.EnrichmentStatus, err = deriveAndPersistProfileStatus(tenantID, itemCode, family, result.Score, hasContent, pending, missing)
	if err != nil {
		return nil, err
	}

	return result, nil
}

type itemRow struct {
	ID     string
	Name   string
	Family string
	Status string
}

// 134.6 (47.10.1): most Items the Product Workbench scores per request.
const pimWorkbenchItemCap = 2000

// ListWorkbench is the Product Workbench data source (blueprint section
// 7): every Item with its completeness score, sorted worst-first so the
// least-ready products surface at the top - the most actionable default
// for a daily triage screen.
//
// 149.2: scored from five set-based queries with the same rule as
// CalculateCompleteness (locale "en", no channel), not by calling it per
// Item - ~10 round trips and a profile write each ran a full catalog past
// the request deadline, so the screen never loaded. A PIMProductProfile is
// written back only when its derived status, score or missing list changed.
func ListWorkbench(tenantID, familyFilter string) ([]WorkbenchEntry, error) {
	return ListWorkbenchSKUs(tenantID, familyFilter, nil)
}

// ListWorkbenchSKUs is ListWorkbench narrowed to the pasted item codes (146.5.13).
func ListWorkbenchSKUs(tenantID, familyFilter string, skus []string) ([]WorkbenchEntry, error) {
	const locale = "en"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	// queryStrings runs q (%[1]s is the schema) and returns each row's n text columns.
	queryStrings := func(q string, n int, args ...interface{}) ([][]string, error) {
		rows, err := db.DB.Query(fmt.Sprintf(q, schema), args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out [][]string
		for rows.Next() {
			row := make([]string, n)
			ptrs := make([]interface{}, n)
			for i := range row {
				ptrs[i] = &row[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				return nil, err
			}
			out = append(out, row)
		}
		return out, rows.Err()
	}

	itemQuery := `SELECT id, data, COALESCE(status, ''), COALESCE(data->>'name', ''), COALESCE(data->>'family', '') FROM %[1]s.documents WHERE doctype = 'Item'`
	args := []interface{}{}
	if familyFilter != "" {
		itemQuery += " AND data->>'family' = $1"
		args = append(args, familyFilter)
	}
	if len(skus) > 0 {
		args = append(args, pq.Array(skus))
		itemQuery += fmt.Sprintf(" AND id = ANY($%d)", len(args))
	}
	itemRows, err := queryStrings(itemQuery+fmt.Sprintf(" ORDER BY id LIMIT %d", pimWorkbenchItemCap), 5, args...)
	if err != nil {
		return nil, err
	}
	if len(itemRows) == 0 {
		return []WorkbenchEntry{}, nil
	}
	ids := make([]string, 0, len(itemRows))
	profileIDs := make([]string, 0, len(itemRows))
	for _, r := range itemRows {
		ids = append(ids, r[0])
		profileIDs = append(profileIDs, pimProductProfileID(r[0]))
	}

	attrRows, err := queryStrings(`
		SELECT fa.data->>'family', fa.data->>'attribute', COALESCE(def.data->>'label', '')
		FROM %[1]s.documents fa
		LEFT JOIN %[1]s.documents def ON def.doctype = 'ProductAttributeDef' AND def.id = fa.data->>'attribute'
		WHERE fa.doctype = 'ProductFamilyAttribute' AND fa.data->>'mandatory' = 'Yes'
			AND COALESCE(fa.data->>'family', '') <> '' AND COALESCE(fa.data->>'attribute', '') <> ''
		ORDER BY fa.id`, 3)
	if err != nil {
		return nil, err
	}
	familyAttrs := map[string][]familyAttribute{}
	for _, r := range attrRows {
		label := r[2]
		if label == "" {
			label = r[1]
		}
		familyAttrs[r[0]] = append(familyAttrs[r[0]], familyAttribute{AttributeCode: r[1], Label: label})
	}

	// The most specific value per item+attribute, as ResolveAttributeValue picks it.
	valueRows, err := queryStrings(`
		SELECT DISTINCT ON (data->>'item', data->>'attribute') data->>'item', data->>'attribute', COALESCE(data->>'value', '')
		FROM %[1]s.documents
		WHERE doctype = 'ProductAttributeValue' AND data->>'item' = ANY($1) AND data->>'attribute' IS NOT NULL
			AND COALESCE(data->>'locale', '') IN ($2, '') AND COALESCE(data->>'channel', '') = ''
		ORDER BY data->>'item', data->>'attribute', COALESCE(data->>'locale', '') = $2 DESC`, 3, pq.Array(ids), locale)
	if err != nil {
		return nil, err
	}
	filledAttrs := map[string]map[string]bool{}
	for _, r := range valueRows {
		if filledAttrs[r[0]] == nil {
			filledAttrs[r[0]] = map[string]bool{}
		}
		filledAttrs[r[0]][r[1]] = strings.TrimSpace(r[2]) != ""
	}
	if GetSettingBool(tenantID, SettingDesignValuesFallback) {
		// 146.5.5: a variant with no value of its own counts the design's.
		s, _ := db.GetTenantSchema(tenantID)
		parents, _ := queryStrings(`
			SELECT id, data->>'parent_product_code' FROM %[1]s.documents
			WHERE doctype = 'Item' AND id = ANY($1) AND COALESCE(data->>'parent_product_code','') <> ''`, 2, pq.Array(ids))
		var designs []string
		parentOf := map[string]string{}
		for _, r := range parents {
			parentOf[r[0]] = r[1]
			designs = append(designs, r[1])
		}
		if len(designs) > 0 {
			dRows, _ := queryStrings(`
				SELECT DISTINCT ON (data->>'item', data->>'attribute') data->>'item', data->>'attribute', COALESCE(data->>'value', '')
				FROM %[1]s.documents
				WHERE doctype = 'ProductAttributeValue' AND data->>'item' = ANY($1) AND data->>'attribute' IS NOT NULL
					AND COALESCE(data->>'locale', '') IN ($2, '') AND COALESCE(data->>'channel', '') = ''
				ORDER BY data->>'item', data->>'attribute', COALESCE(data->>'locale', '') = $2 DESC`, 3, pq.Array(designs), locale)
			byDesign := map[string]map[string]bool{}
			for _, r := range dRows {
				if strings.TrimSpace(r[2]) == "" {
					continue
				}
				if byDesign[r[0]] == nil {
					byDesign[r[0]] = map[string]bool{}
				}
				byDesign[r[0]][r[1]] = true
			}
			for item, parent := range parentOf {
				for attr := range byDesign[parent] {
					if filledAttrs[item] == nil {
						filledAttrs[item] = map[string]bool{}
					}
					if !filledAttrs[item][attr] {
						filledAttrs[item][attr] = true
					}
				}
			}
		}
		_ = s
	}

	contentRows, err := queryStrings(`
		SELECT DISTINCT data->>'product_id', status FROM %[1]s.documents
		WHERE doctype = 'ProductContent' AND data->>'product_id' = ANY($1) AND data->>'language' = $2
			AND status IN ('Approved', 'Pending Approval')`, 2, pq.Array(ids), locale)
	if err != nil {
		return nil, err
	}
	approved, pending := map[string]bool{}, map[string]bool{}
	for _, r := range contentRows {
		if r[1] == "Approved" {
			approved[r[0]] = true
		} else {
			pending[r[0]] = true
		}
	}

	profileRows, err := queryStrings(`
		SELECT id, COALESCE(data->>'enrichment_status', ''), COALESCE(data->>'completeness_score', ''), COALESCE(data->>'missing_fields_json', '')
		FROM %[1]s.documents WHERE doctype = 'PIMProductProfile' AND id = ANY($1)`, 4, pq.Array(profileIDs))
	if err != nil {
		return nil, err
	}
	profiles := make(map[string][]string, len(profileRows))
	for _, r := range profileRows {
		profiles[r[0]] = r
	}

	ruleIdx, err := loadCategoryRuleIndex(tenantID) // 168.12: once for the whole list
	if err != nil {
		return nil, err
	}
	out := make([]WorkbenchEntry, 0, len(itemRows))
	var changedProfiles []map[string]interface{}
	for _, r := range itemRows {
		id := r[0]
		var data map[string]interface{}
		if json.Unmarshal([]byte(r[1]), &data) != nil {
			continue // skip an item that fails to score rather than fail the whole workbench
		}
		family, _ := data["family"].(string)
		var attrs []familyAttribute
		if family != "" {
			attrs = familyAttrs[family]
		}
		attrs = ruleIdx.mergeAttrs(strField(data, "category"), attrs)
		passed, total, missing := scoreCoreCompleteness(data, attrs, filledAttrs[id], approved[id], locale)
		score := completenessScore(passed, total)

		// Same write-through as deriveAndPersistProfileStatus, skipped when nothing changed.
		profile, exists := profiles[pimProductProfileID(id)]
		if !exists || !publishOwnedStatuses[profile[1]] {
			status := deriveProfileStatus(family, score, approved[id], pending[id])
			missingJSON, _ := json.Marshal(missing)
			changed := !exists || profile[1] != status || profile[3] != string(missingJSON)
			if !changed {
				stored, err := strconv.ParseFloat(profile[2], 64)
				changed = err != nil || stored != score
			}
			if changed {
				changedProfiles = append(changedProfiles, pimProductProfileData(id, status, score, string(missingJSON)))
			}
		}

		out = append(out, WorkbenchEntry{
			ItemCode:     id,
			Name:         r[3],
			Family:       r[4],
			Status:       r[2],
			Score:        score,
			MissingCount: len(missing),
		})
	}
	if len(changedProfiles) > 0 {
		batch, err := json.Marshal(changedProfiles)
		if err != nil {
			return nil, err
		}
		if _, err := db.DB.Exec(fmt.Sprintf(`
			INSERT INTO %s.documents (id, doctype, data, status, created_by)
			SELECT p->>'id', 'PIMProductProfile', p, p->>'enrichment_status', 'system' FROM jsonb_array_elements($1::jsonb) p
			ON CONFLICT (id) DO UPDATE SET data = EXCLUDED.data, status = EXCLUDED.status, updated_at = CURRENT_TIMESTAMP`, schema), batch); err != nil {
			return nil, err
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score < out[j].Score })
	return out, nil
}

// pimProductProfileID derives the PIMProductProfile document id for an
// item. Deliberately NOT just itemCode: tenant_default.documents.id is a
// single VARCHAR PRIMARY KEY shared across every doctype (not scoped per
// doctype), so a profile using the bare item code would silently collide
// with the Item's own row - the INSERT's ON CONFLICT(id) would match the
// *Item* row, not create/update a profile, and (being DO NOTHING in
// EnsurePIMProductProfile's case) would fail completely silently. Same
// "<item>::suffix" composite-id convention already used for
// ProductAttributeValue/ProductContent (migration.sql section 31).
func pimProductProfileID(itemCode string) string {
	return itemCode + "::profile"
}

// fetchPIMProductProfileStatus returns the current enrichment_status for an
// item's profile, or "" if none exists yet.
func fetchPIMProductProfileStatus(tenantID, itemCode string) (string, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", err
	}
	var status string
	err = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->>'enrichment_status', '') FROM %s.documents WHERE doctype = 'PIMProductProfile' AND id = $1`, schema), pimProductProfileID(itemCode)).Scan(&status)
	if err != nil {
		return "", nil // no profile yet - not an error
	}
	return status, nil
}

// upsertPIMProductProfile writes (create or update) the PIMProductProfile
// row for an item - the write-through cache/derived-status doctype (see
// migration.sql section 32). Never called directly by a user; only from
// EnsurePIMProductProfile (on Item create) and deriveAndPersistProfileStatus
// (on every completeness recalculation).
func upsertPIMProductProfile(tenantID, itemCode, status string, score float64, missingFields []string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	missingJSON, err := json.Marshal(missingFields)
	if err != nil {
		return err
	}
	profileID := pimProductProfileID(itemCode)
	marshaled, err := json.Marshal(pimProductProfileData(itemCode, status, score, string(missingJSON)))
	if err != nil {
		return err
	}
	_, err = db.DB.Exec(fmt.Sprintf(`
		INSERT INTO %s.documents (id, doctype, data, status, created_by)
		VALUES ($1, 'PIMProductProfile', $2, $3, 'system')
		ON CONFLICT (id) DO UPDATE SET data = EXCLUDED.data, status = EXCLUDED.status, updated_at = CURRENT_TIMESTAMP`, schema),
		profileID, marshaled, status)
	return err
}

// pimProductProfileData is a PIMProductProfile's data, as upsertPIMProductProfile
// and ListWorkbench's batch write both store it.
func pimProductProfileData(itemCode, status string, score float64, missingJSON string) map[string]interface{} {
	profileID := pimProductProfileID(itemCode)
	return map[string]interface{}{
		"id":                  profileID,
		"code":                profileID,
		"product_id":          itemCode,
		"enrichment_status":   status,
		"completeness_score":  score,
		"missing_fields_json": missingJSON,
		"last_scored_at":      time.Now().Format(time.RFC3339),
	}
}

// EnsurePIMProductProfile auto-creates a PIMProductProfile (status Draft)
// for a newly created Item - V2 §6.1 step 2, "PIM profile is auto-created
// with status PIM Draft." A no-op if a profile already exists (ON CONFLICT
// DO NOTHING), so it's safe to call unconditionally from the Item-create
// hook in handlers_core_doc_engine.go's handleGenericDoc.
func EnsurePIMProductProfile(tenantID, itemCode string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	profileID := pimProductProfileID(itemCode)
	data := map[string]interface{}{
		"id":                  profileID,
		"code":                profileID,
		"product_id":          itemCode,
		"enrichment_status":   "Draft",
		"completeness_score":  0,
		"missing_fields_json": "[]",
		"last_scored_at":      time.Now().Format(time.RFC3339),
	}
	marshaled, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = db.DB.Exec(fmt.Sprintf(`
		INSERT INTO %s.documents (id, doctype, data, status, created_by)
		VALUES ($1, 'PIMProductProfile', $2, 'Draft', 'system')
		ON CONFLICT (id) DO NOTHING`, schema), profileID, marshaled)
	return err
}

// deriveAndPersistProfileStatus computes the item's overall enrichment_status
// from its current completeness/content state and writes it through to
// PIMProductProfile, returning the (possibly unchanged) status. Deliberately
// never assigns a publishOwnedStatuses value (Ready to Publish/Published/
// Publish Failed/Archived) - those are only ever set by engines/pim_publish.go
// based on real publish attempts, and are left untouched here if already set,
// so a routine completeness recompute (e.g. viewing the Workbench) can never
// silently downgrade an already-published product.
func deriveAndPersistProfileStatus(tenantID, itemCode, family string, score float64, hasApprovedContent, hasPendingContent bool, missingFields []string) (string, error) {
	existing, err := fetchPIMProductProfileStatus(tenantID, itemCode)
	if err != nil {
		return "", err
	}
	if publishOwnedStatuses[existing] {
		return existing, nil
	}

	status := deriveProfileStatus(family, score, hasApprovedContent, hasPendingContent)
	if err := upsertPIMProductProfile(tenantID, itemCode, status, score, missingFields); err != nil {
		return "", err
	}
	return status, nil
}

func deriveProfileStatus(family string, score float64, hasApprovedContent, hasPendingContent bool) string {
	switch {
	case family == "":
		return "Draft"
	case hasPendingContent:
		return "Pending Approval"
	case score >= 100 && hasApprovedContent:
		return "Approved"
	default:
		return "Enrichment In Progress"
	}
}

// normalizeVariantOptions parses the "Key:Value;Key:Value" shorthand
// (case-insensitively) and re-serializes it with sorted keys, so
// "Color:Red;Size:M" and "Size:M;Color:Red" are recognized as the same
// combination.
func normalizeVariantOptions(raw string) string {
	pairs := strings.Split(raw, ";")
	kv := make(map[string]string, len(pairs))
	for _, p := range pairs {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		parts := strings.SplitN(p, ":", 2)
		key := strings.ToLower(strings.TrimSpace(parts[0]))
		if key == "" {
			continue
		}
		val := ""
		if len(parts) == 2 {
			val = strings.ToLower(strings.TrimSpace(parts[1]))
		}
		kv[key] = val
	}

	keys := make([]string, 0, len(kv))
	for k := range kv {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+":"+kv[k])
	}
	return strings.Join(parts, ";")
}

// ValidateItemVariantUniqueness blocks two Items under the same
// parent_product_code from sharing the same variant_option_values
// combination (blueprint sections 9/17: "prevent duplicate variant
// combinations"). A no-op for a standalone Item (no parent/no options set).
// docID is the id of the Item being saved (blank on a create where the
// server will generate a fresh UUID) so it can exclude itself on update.
func ValidateItemVariantUniqueness(tenantID, docID string, payload map[string]interface{}) error {
	parentCode := strings.TrimSpace(strField(payload, "parent_product_code"))
	sibling, err := variantSibling(tenantID, docID, parentCode, strField(payload, "variant_option_values"))
	if err != nil || sibling == "" {
		return err
	}
	return fmt.Errorf("a variant with this exact option combination already exists under parent %q: %s", parentCode, sibling)
}

// variantSibling is the Item other than docID under parentCode with the same
// variant values, or "" when there is none.
func variantSibling(tenantID, docID, parentCode, variantOptions string) (string, error) {
	parentCode = strings.TrimSpace(parentCode)
	normalized := normalizeVariantOptions(strings.TrimSpace(variantOptions))
	if parentCode == "" || normalized == "" {
		return "", nil
	}

	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, COALESCE(data->>'variant_option_values', '') FROM %s.documents
		WHERE doctype = 'Item' AND data->>'parent_product_code' = $1 AND id != $2`, schema), parentCode, docID)
	if err != nil {
		return "", err
	}
	defer rows.Close()

	for rows.Next() {
		var siblingID, siblingOptions string
		if err := rows.Scan(&siblingID, &siblingOptions); err != nil {
			return "", err
		}
		if siblingOptions == "" {
			continue
		}
		if normalizeVariantOptions(siblingOptions) == normalized {
			return siblingID, nil
		}
	}
	return "", rows.Err()
}

// itemVariantAttributeFields lists the Item fields recognized as
// variant-differentiating attributes - a combination's variant values
// (Stage 51.5). Deliberately a small, generic set rather than
// every field an industry profile might add to Item: a continuous/measured
// value (weight, making charge) is a property of the physical unit, not a
// choice that defines a distinct sellable combination, so including it here
// would mint a new "combination" for every slightly different weight instead
// of grouping them under the same SKU. A tenant that already types its own
// variant_option_values keeps working unchanged - PrepareItemVariantCode
// merges these in alongside whatever it already set, never replacing it.
// color/polish added after a real client migration (fashion/imitation
// jewellery, no karat/weight data at all) showed metal_type/purity_karat
// alone don't cover every jewellery business model - a fine-jewellery
// tenant's combinations differ by metal+purity, a fashion-jewellery
// tenant's by color+polish/plating, and this list simply recognizes both.
var itemVariantAttributeFields = []string{"metal_type", "purity_karat", "stone_type", "color", "polish", "size"}

// PrepareItemVariantCode (Stage 51.5) records a new combination's variant
// values from its parent design and attribute fields, and refuses one that
// already exists under that design. A no-op unless this is a create with no
// explicit code and a parent design set.
//
// Stage 117: the Combination ID itself is the next number from the Item
// series (PrepareMasterNumber, which runs after this), like every other Item
// - it used to be the design plus its values (D00001-Red-S), and the user
// wanted a running number like the Design ID's.
func PrepareItemVariantCode(tenantID string, isCreate bool, payload map[string]interface{}) error {
	if !isCreate {
		return nil
	}
	if code, _ := payload["code"].(string); strings.TrimSpace(code) != "" {
		return nil
	}

	// The parent "Design" can be named two ways today: a proper Link to a
	// ProductFamily master (auto-numbered like any other Master doctype -
	// the closest thing this codebase has to a real "Design ID" record) or
	// a bare parent_product_code string that ValidateItemVariantUniqueness
	// already groups siblings by. If a family is linked and no
	// parent_product_code was typed, bridge the two rather than asking the
	// user to enter the same design identity twice.
	family, _ := payload["family"].(string)
	family = strings.TrimSpace(family)
	parentCode, _ := payload["parent_product_code"].(string)
	parentCode = strings.TrimSpace(parentCode)
	if parentCode == "" && family != "" {
		parentCode = family
		payload["parent_product_code"] = parentCode
	}
	if parentCode == "" {
		return nil
	}

	// Merge the recognized discrete variant attributes into whatever
	// variant_option_values the caller already supplied, rather than
	// requiring them to hand-type a "Key:Value;Key:Value" string that
	// duplicates fields they already filled in on the form. An explicit
	// value the caller set for a given key wins over the plain field.
	kv := map[string]string{}
	if existing, _ := payload["variant_option_values"].(string); existing != "" {
		for _, p := range strings.Split(existing, ";") {
			parts := strings.SplitN(p, ":", 2)
			key := strings.TrimSpace(parts[0])
			if key == "" {
				continue
			}
			val := ""
			if len(parts) == 2 {
				val = strings.TrimSpace(parts[1])
			}
			kv[key] = val
		}
	}
	for _, field := range itemVariantAttributeFields {
		if v, ok := payload[field].(string); ok && strings.TrimSpace(v) != "" {
			if _, already := kv[field]; !already {
				kv[field] = strings.TrimSpace(v)
			}
		}
	}
	if len(kv) == 0 {
		return nil
	}

	keys := make([]string, 0, len(kv))
	for k := range kv {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+":"+kv[k])
	}
	payload["variant_option_values"] = strings.Join(parts, ";")

	// Stage 62: the same values again under the same design is a duplicate
	// combination, not a new one - refused here, before a number is drawn.
	if sibling, err := variantSibling(tenantID, "", parentCode, strField(payload, "variant_option_values")); err == nil && sibling != "" {
		return &ValidationError{Code: "GLOBAL-0002", SubFor: "Combination", Message: fmt.Sprintf(
			"combination %s already exists under design %s - use it instead of creating it again", sibling, parentCode)}
	}
	return nil
}
