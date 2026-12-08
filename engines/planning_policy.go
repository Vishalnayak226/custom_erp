package engines

// Item 323.10 (asks 323 and 331, decision D6): planning policies by level.
//
// A PlanningPolicy says how a group of items is planned: its type and its
// numbers. A policy is set for one scope above store x item - every item, a
// legal entity, a category, a product family (design), a store cluster or a
// location - and the most specific active one wins:
//
//	ReorderPointConfig (store x item) > Location > Cluster > Product family >
//	Category > Legal entity > All > the run's defaults
//
// A ReorderPointConfig keeps its place as the most specific level: its lead
// time, safety stock and order limits override the policy's, and the type
// stays the policy's (Reorder point when no policy covers the item).
//
// One bulk read per run (loadPolicyBook) replaces the query per item that
// resolveReorderPointConfig made.

import (
	"encoding/json"
	"fmt"
	"strings"
	"wholeops_erp/db"

	"github.com/lib/pq"
)

// Policy types.
const (
	PolicyMinMax       = "Min-max"
	PolicyReorderPoint = "Reorder point"
	PolicyOneForOne    = "One-for-one"
	PolicyOrderOnly    = "Order only"
	PolicyLaunch       = "Launch"
	PolicyManualExit   = "Manual/exit"

	SafetyTyped    = "Typed"
	SafetyComputed = "Computed"
)

// Policy levels, most specific first.
var policyLevels = []string{"Location", "Cluster", "Product family", "Category", "Legal entity", "All"}

// planningPolicy is one Active PlanningPolicy.
type planningPolicy struct {
	Code, ScopeType, ScopeValue, Type, SafetyMode         string
	Min, Max, DisplayFloor, ReviewDays, LeadDays, MOQ     int
	Multiple, SafetyQty, SlowDays, DeadDays               int
	ServiceTarget, HoldingCostPct, ShortageCost, MinValue float64
	RejectPct, FillTarget                                 float64
}

// rpcRow is one Active ReorderPointConfig.
type rpcRow struct {
	Code                                         string
	LeadDays, SafetyQty, MinOrder, MaxStock, Mul int
}

// ResolvedPolicy is what the run uses for one item at one location, and where
// each part came from (the proposal's trace shows it).
type ResolvedPolicy struct {
	Type           string  `json:"type"`
	Level          string  `json:"level"` // Store x item, Location, ..., All, Default
	PolicyCode     string  `json:"policy_code,omitempty"`
	ConfigCode     string  `json:"config_code,omitempty"` // the ReorderPointConfig, when one applies
	Min            int     `json:"min,omitempty"`
	Max            int     `json:"max,omitempty"`
	DisplayFloor   int     `json:"display_floor,omitempty"`
	ReviewDays     int     `json:"review_days"`
	LeadDays       int     `json:"lead_days"` // typed; 0 = use the measured lead time
	MOQ            int     `json:"moq,omitempty"`
	Multiple       int     `json:"multiple,omitempty"`
	MinValue       float64 `json:"min_value,omitempty"`
	RejectPct      float64 `json:"reject_allowance_pct,omitempty"`
	SafetyMode     string  `json:"safety_mode"`
	SafetyQty      int     `json:"safety_qty"`
	SafetyTyped    bool    `json:"safety_typed"` // a number was given at the winning level
	ServiceTarget  float64 `json:"service_target,omitempty"`
	FillTarget     float64 `json:"fill_rate_target,omitempty"`
	HoldingCostPct float64 `json:"holding_cost_pct,omitempty"`
	ShortageCost   float64 `json:"shortage_cost,omitempty"`
	SlowDays       int     `json:"slow_days"`
	DeadDays       int     `json:"dead_days"`
}

// planItem is what a policy needs to know about an item.
type planItem struct {
	ID, Code, Name, Category, Family, Analogue, Lifecycle, Created, Vendor string
	Cost                                                                   float64
}

// policyBook is every active policy and store x item config, read once.
type policyBook struct {
	scoped map[string]*planningPolicy // level|SCOPE VALUE
	rpc    map[string]rpcRow          // SKU|LOCATION (upper case)
	defs   ResolvedPolicy
	// review is the review period a matched policy gets when it leaves
	// review_days empty. The Default level keeps 0, so an item no policy
	// covers is planned exactly as before (reorder point, no review period).
	review int
}

func planPolicyKey(level, value string) string {
	return level + "|" + strings.ToUpper(strings.TrimSpace(value))
}

// loadPolicyBook reads the policies valid today and every Active
// ReorderPointConfig.
func loadPolicyBook(tenantID, schema string) (*policyBook, error) {
	b := &policyBook{scoped: map[string]*planningPolicy{}, rpc: map[string]rpcRow{}}
	b.defs = ResolvedPolicy{
		Type: PolicyReorderPoint, Level: "Default", SafetyMode: SafetyTyped,
		LeadDays: 0, // measured, else planning.default_lead_days
		SlowDays: planningIntSetting(tenantID, PlanningAgeSlowSetting, planningDefaultAgeSlowDays),
		DeadDays: planningIntSetting(tenantID, PlanningAgeDeadSetting, planningDefaultAgeDeadDays),
	}
	b.review = planningIntSetting(tenantID, PlanningDefaultReviewSetting, planningDefaultReviewDays)
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT data FROM %s.documents
		 WHERE doctype = 'PlanningPolicy' AND deleted_at IS NULL AND COALESCE(data->>'status', status, '') = 'Active'
		   AND (COALESCE(data->>'valid_from', '') = '' OR (data->>'valid_from')::date <= public.erp_today())
		   AND (COALESCE(data->>'valid_to', '') = '' OR (data->>'valid_to')::date >= public.erp_today())
		 ORDER BY COALESCE(data->>'valid_from', '') DESC, id`, schema))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var raw []byte
		if rows.Scan(&raw) != nil {
			continue
		}
		var d map[string]interface{}
		if json.Unmarshal(raw, &d) != nil {
			continue
		}
		p := policyFromData(d)
		k := planPolicyKey(p.ScopeType, p.ScopeValue)
		if p.ScopeType == "All" {
			k = planPolicyKey("All", "")
		}
		if _, dup := b.scoped[k]; !dup { // the latest valid_from wins a tie
			b.scoped[k] = p
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	crows, err := db.DB.Query(fmt.Sprintf(`
		SELECT COALESCE(data->>'code', id), UPPER(COALESCE(data->>'item', '')), UPPER(COALESCE(data->>'location_code', '')),
		       COALESCE(NULLIF(data->>'lead_time_days', '')::numeric, 0)::int, COALESCE(NULLIF(data->>'safety_stock_qty', '')::numeric, 0)::int,
		       COALESCE(NULLIF(data->>'min_order_qty', '')::numeric, 0)::int, COALESCE(NULLIF(data->>'max_stock_qty', '')::numeric, 0)::int,
		       COALESCE(NULLIF(data->>'order_multiple', '')::numeric, 0)::int
		  FROM %s.documents
		 WHERE doctype = 'ReorderPointConfig' AND status = 'Active' AND deleted_at IS NULL`, schema))
	if err != nil {
		return nil, err
	}
	defer crows.Close()
	for crows.Next() {
		var r rpcRow
		var sku, loc string
		if crows.Scan(&r.Code, &sku, &loc, &r.LeadDays, &r.SafetyQty, &r.MinOrder, &r.MaxStock, &r.Mul) == nil {
			if _, dup := b.rpc[sku+"|"+loc]; !dup {
				b.rpc[sku+"|"+loc] = r
			}
		}
	}
	return b, crows.Err()
}

func policyFromData(d map[string]interface{}) *planningPolicy {
	n := func(k string) int { return int(numFromInterface(d[k])) }
	return &planningPolicy{
		Code: str(d, "code"), ScopeType: firstNonEmpty(str(d, "scope_type"), "All"), ScopeValue: str(d, "scope_value"),
		Type: firstNonEmpty(str(d, "policy_type"), PolicyReorderPoint), SafetyMode: firstNonEmpty(str(d, "safety_mode"), SafetyTyped),
		Min: n("min_qty"), Max: n("max_qty"), DisplayFloor: n("display_floor"), ReviewDays: n("review_days"),
		LeadDays: n("lead_time_days"), MOQ: n("moq"), Multiple: n("order_multiple"), SafetyQty: n("safety_stock_qty"),
		SlowDays: n("slow_days"), DeadDays: n("dead_days"), ServiceTarget: numFromInterface(d["service_target"]),
		HoldingCostPct: numFromInterface(d["holding_cost_pct"]), ShortageCost: numFromInterface(d["shortage_cost"]),
		MinValue: numFromInterface(d["min_order_value"]), RejectPct: numFromInterface(d["reject_allowance_pct"]),
		FillTarget: numFromInterface(d["fill_rate_target"]),
	}
}

// scopeValues are the values an item at a location is looked up by, per level.
func scopeValues(it planItem, loc *requestLocation) map[string][]string {
	out := map[string][]string{"All": {""}}
	if loc != nil {
		out["Location"] = []string{loc.ID, loc.Code}
		out["Cluster"] = []string{loc.Cluster}
		out["Legal entity"] = []string{loc.LegalEntity}
	}
	out["Product family"] = []string{it.Family}
	out["Category"] = []string{it.Category}
	return out
}

// resolve is the policy for one item at one location.
func (b *policyBook) resolve(it planItem, loc *requestLocation) ResolvedPolicy {
	r := b.defs
	vals := scopeValues(it, loc)
	for _, level := range policyLevels {
		var p *planningPolicy
		for _, v := range vals[level] {
			if strings.TrimSpace(v) == "" && level != "All" {
				continue
			}
			if p = b.scoped[planPolicyKey(level, v)]; p != nil {
				break
			}
		}
		if p == nil {
			continue
		}
		r = ResolvedPolicy{Type: p.Type, Level: level, PolicyCode: p.Code, Min: p.Min, Max: p.Max, DisplayFloor: p.DisplayFloor,
			ReviewDays: p.ReviewDays, LeadDays: p.LeadDays, MOQ: p.MOQ, Multiple: p.Multiple, MinValue: p.MinValue, RejectPct: p.RejectPct,
			SafetyMode: p.SafetyMode, SafetyQty: p.SafetyQty, SafetyTyped: p.SafetyQty > 0, ServiceTarget: p.ServiceTarget,
			FillTarget: p.FillTarget, HoldingCostPct: p.HoldingCostPct, ShortageCost: p.ShortageCost, SlowDays: p.SlowDays, DeadDays: p.DeadDays}
		if r.ReviewDays <= 0 {
			r.ReviewDays = b.review
		}
		if r.SlowDays <= 0 {
			r.SlowDays = b.defs.SlowDays
		}
		if r.DeadDays <= 0 {
			r.DeadDays = b.defs.DeadDays
		}
		break
	}
	if loc != nil {
		for _, sku := range []string{it.Code, it.ID} {
			if sku == "" {
				continue
			}
			c, ok := b.rpc[strings.ToUpper(sku)+"|"+strings.ToUpper(loc.Code)]
			if !ok {
				c, ok = b.rpc[strings.ToUpper(sku)+"|"+strings.ToUpper(loc.ID)]
			}
			if !ok {
				continue
			}
			r.Level, r.ConfigCode = "Store x item", c.Code
			if c.LeadDays > 0 {
				r.LeadDays = c.LeadDays
			}
			r.SafetyQty, r.SafetyTyped, r.SafetyMode = c.SafetyQty, true, SafetyTyped
			if c.MinOrder > 0 {
				r.MOQ = c.MinOrder
			}
			if c.MaxStock > 0 {
				r.Max = c.MaxStock
			}
			if c.Mul > 0 {
				r.Multiple = c.Mul
			}
			break
		}
	}
	return r
}

// limits is the order shaping the shared reorder calculation applies.
func (r ResolvedPolicy) limits() reorderConfigLimits {
	return reorderConfigLimits{minOrder: r.MOQ, maxStock: r.Max, multiple: r.Multiple}
}

// loadPlanItems reads every item the run may plan, by id and by code.
func loadPlanItems(schema string, skus []string) (map[string]planItem, error) {
	out := map[string]planItem{}
	q := fmt.Sprintf(`
		SELECT id, COALESCE(data->>'code', ''), COALESCE(NULLIF(data->>'name', ''), data->>'item_name', ''),
		       COALESCE(data->>'category', ''), COALESCE(NULLIF(data->>'family', ''), data->>'parent_product_code', ''),
		       COALESCE(data->>'analogue_item', ''), COALESCE(data->>'lifecycle_stage', ''), COALESCE(data->>'default_vendor', ''),
		       COALESCE(NULLIF(data->>'standard_cost', '')::numeric, 0)::float8,
		       public.erp_local_date(created_at)::text
		  FROM %s.documents
		 WHERE doctype = 'Item' AND deleted_at IS NULL`, schema)
	args := []interface{}{}
	if skus != nil {
		q += ` AND (id = ANY($1) OR data->>'code' = ANY($1))`
		args = append(args, pq.Array(skus))
	}
	rows, err := db.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var it planItem
		if err := rows.Scan(&it.ID, &it.Code, &it.Name, &it.Category, &it.Family, &it.Analogue, &it.Lifecycle, &it.Vendor, &it.Cost, &it.Created); err != nil {
			return nil, err
		}
		out[it.ID] = it
		if it.Code != "" {
			out[it.Code] = it
		}
	}
	return out, rows.Err()
}

// planningDocErr is a field-level refusal on a planning master.
func planningDocErr(field, msg string) error {
	return &ValidationError{Code: "PLAN-0557", SubFor: field, Message: msg}
}

func validScopeValue(payload map[string]interface{}, kinds ...string) error {
	scope := strings.TrimSpace(payloadString(payload, "scope_type"))
	if scope == "" {
		return nil
	}
	ok := false
	for _, k := range kinds {
		if k == scope {
			ok = true
		}
	}
	if !ok {
		return planningDocErr("Scope", "scope must be one of "+strings.Join(kinds, ", "))
	}
	if scope != "All" && strings.TrimSpace(payloadString(payload, "scope_value")) == "" {
		return planningDocErr("Scope value", "name the "+strings.ToLower(scope)+" this applies to")
	}
	return nil
}

func validDateOrder(payload map[string]interface{}, fromKey, toKey, toLabel string) error {
	from, to := strings.TrimSpace(payloadString(payload, fromKey)), strings.TrimSpace(payloadString(payload, toKey))
	for _, d := range []string{from, to} {
		if d != "" && !isISODate(d) {
			return planningDocErr(toLabel, "dates must be YYYY-MM-DD")
		}
	}
	if from != "" && to != "" && to < from {
		return planningDocErr(toLabel, "the end date is before the start date")
	}
	return nil
}

func isISODate(s string) bool {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return false
	}
	for i, c := range s {
		if i != 4 && i != 7 && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

func nonNegative(payload map[string]interface{}, fields map[string]string) error {
	for key, label := range fields {
		if v, ok := parityNumber(payload[key]); ok && v < 0 {
			return planningDocErr(label, label+" cannot be negative")
		}
	}
	return nil
}

// ValidatePlanningPolicyDocument checks a policy on every write.
func ValidatePlanningPolicyDocument(tenantID string, payload map[string]interface{}) error {
	if err := validScopeValue(payload, "All", "Legal entity", "Category", "Product family", "Cluster", "Location"); err != nil {
		return err
	}
	if t := strings.TrimSpace(payloadString(payload, "policy_type")); t != "" {
		switch t {
		case PolicyMinMax, PolicyReorderPoint, PolicyOneForOne, PolicyOrderOnly, PolicyLaunch, PolicyManualExit:
		default:
			return planningDocErr("Policy type", "unknown policy type "+t)
		}
		if t == PolicyMinMax {
			mn, _ := parityNumber(payload["min_qty"])
			mx, _ := parityNumber(payload["max_qty"])
			if mx <= 0 || mn > mx {
				return planningDocErr("Max qty", "a min-max policy needs a max at least its min")
			}
		}
	}
	if err := nonNegative(payload, map[string]string{"min_qty": "Min qty", "max_qty": "Max qty", "display_floor": "Display floor",
		"review_days": "Review days", "lead_time_days": "Lead time", "moq": "MOQ", "order_multiple": "Order multiple",
		"safety_stock_qty": "Safety stock", "slow_days": "Slow after", "dead_days": "Dead after", "holding_cost_pct": "Holding cost %",
		"shortage_cost": "Shortage cost", "min_order_value": "Minimum order value", "reject_allowance_pct": "Reject allowance %"}); err != nil {
		return err
	}
	if s, ok := parityNumber(payload["service_target"]); ok && (s < 0 || s >= 100) {
		return planningDocErr("Service target %", "service target is a percent below 100")
	}
	if s, ok := parityNumber(payload["fill_rate_target"]); ok && (s < 0 || s >= 100) {
		return planningDocErr("Fill rate target %", "fill rate target is a percent below 100")
	}
	if m := strings.TrimSpace(payloadString(payload, "safety_mode")); m != "" && m != SafetyTyped && m != SafetyComputed {
		return planningDocErr("Safety stock", "safety stock is Typed or Computed")
	}
	slow, _ := parityNumber(payload["slow_days"])
	dead, _ := parityNumber(payload["dead_days"])
	if slow > 0 && dead > 0 && dead <= slow {
		return planningDocErr("Dead after", "dead must come after slow")
	}
	return validDateOrder(payload, "valid_from", "valid_to", "Valid to")
}

// ValidatePlanningEventDocument checks an event on every write.
func ValidatePlanningEventDocument(tenantID string, payload map[string]interface{}) error {
	if err := validScopeValue(payload, "All", "Legal entity", "Category", "Product family", "Cluster", "Location", "Item"); err != nil {
		return err
	}
	if u, ok := parityNumber(payload["uplift_pct"]); ok && u <= -100 {
		return planningDocErr("Uplift %", "uplift must be above -100%")
	}
	if strings.TrimSpace(payloadString(payload, "start_date")) == "" || strings.TrimSpace(payloadString(payload, "end_date")) == "" {
		if _, has := payload["start_date"]; has {
			return planningDocErr("End date", "an event needs a start and an end date")
		}
	}
	return validDateOrder(payload, "start_date", "end_date", "End date")
}

// ValidateForecastOverrideDocument checks an override on every write: a
// reason, an expiry, and either a rate or a change.
func ValidateForecastOverrideDocument(tenantID string, payload map[string]interface{}) error {
	if err := validScopeValue(payload, "Item", "Product family", "Category"); err != nil {
		return err
	}
	if _, has := payload["reason"]; has && strings.TrimSpace(payloadString(payload, "reason")) == "" {
		return planningDocErr("Reason", "give the reason for the override")
	}
	rate, hasRate := parityNumber(payload["daily_rate"])
	pct, hasPct := parityNumber(payload["change_pct"])
	if hasRate && rate < 0 {
		return planningDocErr("Daily rate", "daily rate cannot be negative")
	}
	if hasPct && pct <= -100 {
		return planningDocErr("Change %", "change must be above -100%")
	}
	if hasRate && hasPct && rate > 0 && pct != 0 {
		return planningDocErr("Change %", "give a daily rate or a change, not both")
	}
	// A rate is one item's daily demand; a family or category has no single
	// rate to replace, so it takes a change.
	if scope := strings.TrimSpace(payloadString(payload, "scope_type")); hasRate && rate > 0 && scope != "" && scope != "Item" {
		return planningDocErr("Daily rate", "a "+strings.ToLower(scope)+" takes a change %, not a daily rate")
	}
	if exp := strings.TrimSpace(payloadString(payload, "expires_on")); exp != "" {
		if !isISODate(exp) {
			return planningDocErr("Expires on", "dates must be YYYY-MM-DD")
		}
		if exp < BusinessToday() && strings.TrimSpace(payloadString(payload, "status")) == "Approved" {
			return planningDocErr("Expires on", "this override has already expired")
		}
	}
	if payloadString(payload, "status") == "Approved" && strings.TrimSpace(payloadString(payload, "expires_on")) == "" {
		return planningDocErr("Expires on", "an approved override needs an expiry date")
	}
	return nil
}
