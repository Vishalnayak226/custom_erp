package engines

// Item 323.3 (asks 323 and 331): is the stock data good enough to plan on?
//
// For each active location in scope (the pilot entity, or every entity) the
// check lists what would make a proposal wrong:
//
//   no_entity        the location has no legal entity, so the run cannot keep
//                    entities apart (D4)
//   ledger_mismatch  on hand disagrees with the stock ledger (55.6's finder)
//   serial_mismatch  a serial item's in-stock pieces differ from its on hand
//                    (only when one tag marks one piece, D3)
//   negative         on hand or available is below zero
//   feed_stale       the location's Unicommerce stock is older than the
//                    client's limit
//   cross_entity     an open transfer moves stock between two legal entities
//                    (D4: listed, not refused, until 323.8 exists)
//
// An issue holds proposals for its location (no_entity, feed_stale) or for its
// item at that location (the rest) until it is fixed or a planner excludes it
// by name with a reason. An exclusion with no item covers every item of that
// kind at the location. Nothing here changes stock.

import (
	"fmt"
	"log"
	"sort"
	"strings"
	"time"
	"wholeops_erp/db"
)

const (
	ReadinessNoEntity       = "no_entity"
	ReadinessLedgerMismatch = "ledger_mismatch"
	ReadinessSerialMismatch = "serial_mismatch"
	ReadinessNegative       = "negative"
	ReadinessFeedStale      = "feed_stale"
	ReadinessCrossEntity    = "cross_entity"
	readinessIssueCap       = 5000
)

var readinessKinds = map[string]string{
	ReadinessNoEntity:       "No legal entity",
	ReadinessLedgerMismatch: "Book and ledger differ",
	ReadinessSerialMismatch: "Serials and on hand differ",
	ReadinessNegative:       "Negative stock",
	ReadinessFeedStale:      "Unicommerce feed is old",
	ReadinessCrossEntity:    "Transfer between entities",
}

// readinessHoldsLocation says whether an issue of this kind holds the whole
// location rather than one item there.
func readinessHoldsLocation(kind string) bool {
	return kind == ReadinessNoEntity || kind == ReadinessFeedStale
}

// ReadinessIssue is one thing that stops a location or item being planned.
type ReadinessIssue struct {
	Kind           string `json:"kind"`
	KindLabel      string `json:"kind_label"`
	Location       string `json:"location_code"`
	LocationName   string `json:"location_name"`
	Sku            string `json:"sku,omitempty"`
	Detail         string `json:"detail"`
	Excluded       bool   `json:"excluded"`
	ExcludedReason string `json:"excluded_reason,omitempty"`
	ExcludedBy     string `json:"excluded_by,omitempty"`
}

// ReadinessReport is the check for one scope.
type ReadinessReport struct {
	CheckedAt string           `json:"checked_at"`
	Entity    string           `json:"entity"`
	Locations int              `json:"locations"`
	Open      int              `json:"open"`
	Excluded  int              `json:"excluded"`
	Ready     bool             `json:"ready"`
	Truncated bool             `json:"truncated"`
	ByKind    map[string]int   `json:"by_kind"`
	Issues    []ReadinessIssue `json:"issues"`
}

// planningHolds is what the run may not propose for: whole locations, and
// location|sku pairs.
type planningHolds struct {
	locations map[string]string // location id -> first reason
	items     map[string]string // location id|sku -> first reason
}

func (h planningHolds) held(loc, sku string) (bool, string) {
	if r, ok := h.locations[loc]; ok {
		return true, r
	}
	if r, ok := h.items[loc+"|"+sku]; ok {
		return true, r
	}
	return false, ""
}

// planningScopeLocations is every active location the run covers: the given
// entity's (or the pilot setting's), or every location when both are blank.
func planningScopeLocations(tenantID, schema, entity string) (requestLocations, []*requestLocation, string, error) {
	locs, err := loadRequestLocations(schema)
	if err != nil {
		return locs, nil, "", err
	}
	if strings.TrimSpace(entity) == "" {
		entity = strings.TrimSpace(GetSettingString(tenantID, PlanningPilotEntitySetting))
	}
	var out []*requestLocation
	for _, l := range locs.byID {
		if !l.active() {
			continue
		}
		if entity != "" && l.LegalEntity != "" && !strings.EqualFold(l.LegalEntity, entity) {
			continue
		}
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return locs, out, entity, nil
}

// PlanningReadiness runs the check for entity ("" = the pilot setting, then
// every entity).
func PlanningReadiness(tenantID, entity string) (*ReadinessReport, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	return planningReadiness(tenantID, schema, entity)
}

func planningReadiness(tenantID, schema, entity string) (*ReadinessReport, error) {
	locs, scope, entity, err := planningScopeLocations(tenantID, schema, entity)
	if err != nil {
		return nil, err
	}
	rep := &ReadinessReport{CheckedAt: time.Now().UTC().Format(time.RFC3339), Entity: entity,
		Locations: len(scope), ByKind: map[string]int{}, Issues: []ReadinessIssue{}}
	inScope := map[string]*requestLocation{}
	for _, l := range scope {
		inScope[l.ID] = l
	}
	add := func(kind, rawLoc, sku, detail string) {
		l := inScope[locs.canon(rawLoc)]
		if l == nil {
			return
		}
		if len(rep.Issues) >= readinessIssueCap {
			rep.Truncated = true
			return
		}
		rep.Issues = append(rep.Issues, ReadinessIssue{Kind: kind, KindLabel: readinessKinds[kind],
			Location: l.ID, LocationName: l.label(), Sku: sku, Detail: detail})
	}

	for _, l := range scope {
		if l.LegalEntity == "" {
			add(ReadinessNoEntity, l.ID, "", "set Legal Entity on the location")
		}
	}

	ledger, err := stockBookVsLedger(schema, "", "", true)
	if err != nil {
		return nil, err
	}
	for _, r := range ledger {
		if r.Difference != 0 {
			add(ReadinessLedgerMismatch, r.Location, r.Sku, fmt.Sprintf("book %g, ledger %g", r.OnHand, r.LedgerSum))
		}
	}

	if GetSettingString(tenantID, PlanningTagMarksSetting) == planningTagMarksPiece {
		rows, err := db.DB.Query(fmt.Sprintf(`
			WITH items AS (
				SELECT id AS sku FROM %[1]s.documents
				 WHERE doctype = 'Item' AND deleted_at IS NULL AND data->>'tracking_mode' IN ('Serial', 'Batch and Serial')
				UNION
				SELECT data->>'code' FROM %[1]s.documents
				 WHERE doctype = 'Item' AND deleted_at IS NULL AND data->>'tracking_mode' IN ('Serial', 'Batch and Serial')
				   AND COALESCE(data->>'code', '') <> ''
			), pieces AS (
				SELECT data->>'item' AS sku, data->>'location_code' AS loc, COUNT(*) AS n
				  FROM %[1]s.documents
				 WHERE doctype = 'SerialNumber' AND deleted_at IS NULL AND status = 'InStock'
				 GROUP BY 1, 2
			)
			SELECT COALESCE(ia.sku, p.sku), COALESCE(ia.location_code, p.loc), COALESCE(ia.on_hand, 0), COALESCE(p.n, 0)
			  FROM %[1]s.inventory_availability ia
			  FULL OUTER JOIN pieces p ON p.sku = ia.sku AND p.loc = ia.location_code
			 WHERE COALESCE(ia.sku, p.sku) IN (SELECT sku FROM items)
			   AND COALESCE(ia.on_hand, 0) <> COALESCE(p.n, 0)`, schema))
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var sku, loc string
			var onHand, pieces float64
			if rows.Scan(&sku, &loc, &onHand, &pieces) == nil {
				add(ReadinessSerialMismatch, loc, sku, fmt.Sprintf("on hand %g, pieces in stock %g", onHand, pieces))
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT sku, location_code, on_hand, available FROM %s.inventory_availability
		 WHERE on_hand < 0 OR available < 0 ORDER BY location_code, sku`, schema))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var sku, loc string
		var onHand, avail float64
		if rows.Scan(&sku, &loc, &onHand, &avail) == nil {
			add(ReadinessNegative, loc, sku, fmt.Sprintf("on hand %g, available %g", onHand, avail))
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if hours := GetSettingInt(tenantID, PlanningFeedMaxAgeSetting); hours > 0 {
		frows, err := db.DB.Query(fmt.Sprintf(`
			SELECT store_code, MAX(last_synced_at),
			       MAX(last_synced_at) < CURRENT_TIMESTAMP - make_interval(hours => $1)
			  FROM %s.unicommerce_inventory_sync GROUP BY store_code`, schema), hours)
		if err == nil {
			for frows.Next() {
				var store string
				var last time.Time
				var stale bool
				if frows.Scan(&store, &last, &stale) == nil && stale {
					add(ReadinessFeedStale, store, "", "last stock feed "+last.In(BusinessLocation()).Format("02 Jan 15:04"))
				}
			}
			if err := frows.Err(); err != nil {
				return nil, err
			}
			frows.Close()
		}
	}

	trows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, COALESCE(data->>'code', id), COALESCE(data->>'from_warehouse', ''), COALESCE(data->>'to_warehouse', '')
		  FROM %s.documents
		 WHERE doctype = 'TransferOrder' AND deleted_at IS NULL
		   AND status NOT IN ('Received', 'Closed', 'Cancelled', 'Rejected', 'Completed')`, schema))
	if err != nil {
		return nil, err
	}
	for trows.Next() {
		var id, code, from, to string
		if trows.Scan(&id, &code, &from, &to) != nil {
			continue
		}
		if f, t := locs.get(from), locs.get(to); f != nil && t != nil && crossesEntities(f, t) {
			add(ReadinessCrossEntity, to, "", fmt.Sprintf("%s from %s (%s) to %s (%s)", code, f.label(), f.LegalEntity, t.label(), t.LegalEntity))
		}
	}
	trows.Close()
	if err := trows.Err(); err != nil {
		return nil, err
	}

	excl, err := loadPlanningExclusions(schema)
	if err != nil {
		return nil, err
	}
	for i := range rep.Issues {
		is := &rep.Issues[i]
		if e, ok := excl[is.Kind+"|"+is.Location+"|"+is.Sku]; ok {
			is.Excluded, is.ExcludedReason, is.ExcludedBy = true, e.reason, e.by
		} else if e, ok := excl[is.Kind+"|"+is.Location+"|"]; ok {
			is.Excluded, is.ExcludedReason, is.ExcludedBy = true, e.reason, e.by
		}
		if is.Excluded {
			rep.Excluded++
		} else {
			rep.Open++
			rep.ByKind[is.Kind]++
		}
	}
	sort.SliceStable(rep.Issues, func(i, j int) bool {
		a, b := rep.Issues[i], rep.Issues[j]
		if a.Excluded != b.Excluded {
			return !a.Excluded
		}
		if a.Location != b.Location {
			return a.Location < b.Location
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.Sku < b.Sku
	})
	rep.Ready = rep.Open == 0 && !rep.Truncated
	return rep, nil
}

// holdsFromReadiness turns the open issues into the run's holds. A
// cross-entity transfer is listed but holds nothing: the run itself never
// pairs two entities.
func holdsFromReadiness(rep *ReadinessReport) planningHolds {
	h := planningHolds{locations: map[string]string{}, items: map[string]string{}}
	for _, is := range rep.Issues {
		if is.Excluded || is.Kind == ReadinessCrossEntity {
			continue
		}
		if readinessHoldsLocation(is.Kind) || is.Sku == "" {
			if _, ok := h.locations[is.Location]; !ok {
				h.locations[is.Location] = is.KindLabel
			}
			continue
		}
		key := is.Location + "|" + is.Sku
		if _, ok := h.items[key]; !ok {
			h.items[key] = is.KindLabel
		}
	}
	return h
}

type planningExclusion struct{ reason, by string }

func loadPlanningExclusions(schema string) (map[string]planningExclusion, error) {
	out := map[string]planningExclusion{}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT kind, location_code, sku, reason, excluded_by FROM %s.planning_exclusions`, schema))
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, loc, sku string
		var e planningExclusion
		if rows.Scan(&kind, &loc, &sku, &e.reason, &e.by) == nil {
			out[kind+"|"+loc+"|"+sku] = e
		}
	}
	return out, rows.Err()
}

// ReadinessExclusionInput names one issue to exclude (Sku blank = every item
// of that kind at the location).
type ReadinessExclusionInput struct {
	Kind     string `json:"kind"`
	Location string `json:"location_code"`
	Sku      string `json:"sku"`
	Reason   string `json:"reason"`
}

func readinessErr(msg string) error { return &ValidationError{Code: "PLAN-0557", Message: msg} }

// ExcludeReadinessIssue lets the run plan past one issue. It needs a reason
// and is logged.
func ExcludeReadinessIssue(tenantID, userID string, in ReadinessExclusionInput) error {
	in.Kind, in.Location, in.Sku, in.Reason = strings.TrimSpace(in.Kind), strings.TrimSpace(in.Location), strings.TrimSpace(in.Sku), strings.TrimSpace(in.Reason)
	if _, ok := readinessKinds[in.Kind]; !ok {
		return readinessErr(fmt.Sprintf("%q is not a readiness check", in.Kind))
	}
	if in.Location == "" {
		return readinessErr("choose the location")
	}
	if in.Reason == "" {
		return readinessErr("give a reason")
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	locs, err := loadRequestLocations(schema)
	if err != nil {
		return err
	}
	l := locs.get(in.Location)
	if l == nil {
		return readinessErr(fmt.Sprintf("location %q was not found", in.Location))
	}
	if _, err := db.DB.Exec(fmt.Sprintf(`
		INSERT INTO %s.planning_exclusions (kind, location_code, sku, reason, excluded_by)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (kind, location_code, sku) DO UPDATE
		   SET reason = EXCLUDED.reason, excluded_by = EXCLUDED.excluded_by, excluded_at = CURRENT_TIMESTAMP`, schema),
		in.Kind, l.ID, in.Sku, in.Reason, userID); err != nil {
		return err
	}
	what := l.label()
	if in.Sku != "" {
		what = in.Sku + " at " + what
	}
	LogAuditEvent(tenantID, userID, "PLANNING_EXCLUDE", "SUCCESS", fmt.Sprintf("Excluded %s (%s) from planning checks: %s", what, readinessKinds[in.Kind], in.Reason))
	return nil
}

// ClearReadinessExclusion puts an issue back on the list.
func ClearReadinessExclusion(tenantID, userID string, in ReadinessExclusionInput) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	locs, err := loadRequestLocations(schema)
	if err != nil {
		return err
	}
	loc := locs.canon(in.Location)
	res, err := db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.planning_exclusions WHERE kind = $1 AND location_code = $2 AND sku = $3`, schema),
		strings.TrimSpace(in.Kind), loc, strings.TrimSpace(in.Sku))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return readinessErr("that exclusion was not found")
	}
	LogAuditEvent(tenantID, userID, "PLANNING_EXCLUDE_CLEAR", "SUCCESS", fmt.Sprintf("Cleared planning exclusion %s at %s %s", in.Kind, loc, in.Sku))
	return nil
}

// planningCovers says whether the nightly plan covers a location (D5): then
// 324's automatic stock request stays off there and Planning asks instead.
func planningCovers(tenantID string, l *requestLocation) bool {
	if l == nil || !l.active() || !GetSettingBool(tenantID, PlanningRunEnabledSetting) {
		return false
	}
	entity := strings.TrimSpace(GetSettingString(tenantID, PlanningPilotEntitySetting))
	return entity == "" || l.LegalEntity == "" || strings.EqualFold(l.LegalEntity, entity)
}

// plannedFigures is what the last plan worked out for one item at a location.
type plannedFigures struct {
	ReorderAt, Target, Rate, LeadDays float64
	Safety                            int
}

// plannedFiguresAt reads the last plan's figures for a location the plan
// covers (323.11, D5). The shared reorder calculation uses them, so Supply
// Proposals, rebalance and 324's sourcing see the numbers Planning shows. An
// item the plan has no row for keeps the old calculation; a location the plan
// does not cover, or a failed read, returns nil.
func plannedFiguresAt(tenantID, schema, location string) map[string]plannedFigures {
	if !GetSettingBool(tenantID, PlanningRunEnabledSetting) {
		return nil
	}
	locs, err := loadRequestLocations(schema)
	if err != nil {
		return nil
	}
	l := locs.get(location)
	if !planningCovers(tenantID, l) {
		return nil
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT sku, reorder_at::float8, target::float8, rate::float8, lead_days::float8, safety_used
		  FROM %s.planning_targets WHERE location_code = $1`, schema), locRef(l))
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := map[string]plannedFigures{}
	for rows.Next() {
		var sku string
		var f plannedFigures
		if rows.Scan(&sku, &f.ReorderAt, &f.Target, &f.Rate, &f.LeadDays, &f.Safety) == nil {
			out[sku] = f
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("plannedFiguresAt: rows: %v", err)
	}
	return out
}
