package engines

// Items 323.11 and 323.25 (asks 323 and 331, decisions D5, D9, D10, D13): the
// network planning run.
//
// One job plans every active location of the pilot entity (all entities, each
// on its own, when the pilot is blank). The nightly worker runs it once per
// business day - the key is client + run date, so a second start that day
// returns the first run - and Run now starts a fresh one. Two runs never
// overlap: the start takes a lock and refuses while another is going.
//
// The steps:
//  1. Readiness (323.3): a held location is skipped and listed.
//  2. Today's stock snapshot (323.4) and the demand history rebuild (323.15).
//  3. The forecast, one cluster at a time (323.18-323.22).
//  4. Every item x location the stock, the forecast, a customer order, a
//     min-max or display-floor policy or a reviewed line names - with no row
//     cap - goes through planSeries: position by due date (a PO counts only
//     when due before the lead time is up), safety stock (323.23), need split
//     by filling order, and what the location could give.
//  5. Redistribution (323.25): one greedy pass fills store needs from aged
//     store stock, warehouses and other stores' spare, in one ledger.
//  6. What no one could give rolls up to the store's warehouse (the nearest
//     active one in its entity). The warehouse plans for its own sales plus
//     the stores it feeds, and buys the rest; a store with no warehouse buys
//     its own. Purchases carry the reject allowance, MOQ and multiple, and a
//     vendor whose lines come to less than the minimum order value is listed.
//  7. Proposals (source Planning) carry their trace. A line a planner
//     reviewed keeps the planner's quantity; a pinned one stays even when no
//     longer needed; an open line no longer needed is withdrawn. Nothing is
//     approved here (D10).
//  8. planning_targets keeps each series' figures; planning_runs keeps the
//     run's counts and exceptions.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"time"
	"wholeops_erp/db"

	"github.com/lib/pq"
)

const (
	planningRunStaleHours = 3   // a Running row older than this is taken as dead
	planningExceptionCap  = 500 // exceptions kept on the run record
	planTargetBatch       = 2000
)

// PlanningException is one thing the run could not plan, or wants seen.
type PlanningException struct {
	Kind     string `json:"kind"`
	Location string `json:"location,omitempty"`
	SKU      string `json:"sku,omitempty"`
	Note     string `json:"note"`
}

// PlanningRunCounts is what a run did.
type PlanningRunCounts struct {
	Locations     int            `json:"locations"`
	Held          int            `json:"held"`
	Positions     int64          `json:"positions"`
	DemandRows    int64          `json:"demand_rows"`
	Forecast      ForecastCounts `json:"forecast"`
	Series        int            `json:"series"`
	Needing       int            `json:"needing"`
	Transfers     int            `json:"transfers"`
	TransferUnits float64        `json:"transfer_units"`
	AllocatorGap  float64        `json:"allocator_gap"` // pieces greedy left short of the best fill (323.30)
	Purchases     int            `json:"purchases"`
	PurchaseUnits float64        `json:"purchase_units"`
	Urgent        int            `json:"urgent"`
	Kept          int            `json:"kept"`
	Withdrawn     int            `json:"withdrawn"`
}

// PlanningRunResult is one run's record.
type PlanningRunResult struct {
	RunID         string              `json:"run_id"`
	RunDate       string              `json:"run_date"`
	Scope         string              `json:"scope"`
	Status        string              `json:"status"`
	Reused        bool                `json:"reused,omitempty"`
	AsOf          string              `json:"as_of"`
	FinishedAt    string              `json:"finished_at,omitempty"`
	PolicyVersion string              `json:"policy_version"`
	ModelVersion  string              `json:"model_version"`
	StartedBy     string              `json:"started_by"`
	Error         string              `json:"error,omitempty"`
	Counts        PlanningRunCounts   `json:"counts"`
	Exceptions    []PlanningException `json:"exceptions"`
}

func planRunErr(msg string) error { return &ValidationError{Code: "PLAN-0557", Message: msg} }

// RunPlanning starts a run. manual is Run now: it always plans afresh.
func RunPlanning(tenantID, userID string, manual bool) (*PlanningRunResult, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	day := BusinessToday()
	id := NewDocIDCompact("PRUN")
	key := tenantID + "|" + day
	if manual {
		key += "|now|" + id
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtext($1))`, schema+":planning-run"); err != nil {
		return nil, err
	}
	var busy bool
	if err := tx.QueryRow(fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s.planning_runs
		 WHERE status = 'Running' AND as_of > CURRENT_TIMESTAMP - make_interval(hours => $1))`, schema),
		planningRunStaleHours).Scan(&busy); err != nil {
		return nil, err
	}
	if busy {
		return nil, planRunErr("a planning run is already going - wait for it to finish")
	}
	if !manual {
		var done string
		err := tx.QueryRow(fmt.Sprintf(`SELECT id FROM %s.planning_runs WHERE idem_key = $1 AND status = 'Done'`, schema), key).Scan(&done)
		if err == nil {
			r, err := GetPlanningRun(tenantID, done)
			if r != nil {
				r.Reused = true
			}
			return r, err
		}
		if err != sql.ErrNoRows {
			return nil, err
		}
		// A failed run today frees its key so the worker may try again.
		if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.planning_runs SET idem_key = idem_key || '|failed|' || id
			 WHERE idem_key = $1`, schema), key); err != nil {
			return nil, err
		}
	}
	entity := strings.TrimSpace(GetSettingString(tenantID, PlanningPilotEntitySetting))
	if _, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s.planning_runs (id, idem_key, run_date, scope, status, started_by)
		 VALUES ($1, $2, $3::date, $4, 'Running', $5)`, schema), id, key, day, entity, userID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	run := &planRun{tenantID: tenantID, schema: schema, userID: userID, id: id, day: day, entity: entity}
	runErr := run.execute()
	status, msg := "Done", ""
	if runErr != nil {
		status, msg = "Failed", runErr.Error()
	}
	counts, _ := json.Marshal(run.counts)
	exc := run.exceptions
	if len(exc) > planningExceptionCap {
		exc = exc[:planningExceptionCap]
	}
	if exc == nil {
		exc = []PlanningException{}
	}
	excJSON, _ := json.Marshal(exc)
	if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.planning_runs SET status = $2, error = $3, counts = $4::jsonb,
		 exceptions = $5::jsonb, policy_version = $6, model_version = $7, finished_at = CURRENT_TIMESTAMP
		 WHERE id = $1`, schema), id, status, msg, string(counts), string(excJSON), run.policyVersion, run.version); err != nil {
		return nil, err
	}
	LogAuditEvent(tenantID, userID, "PLANNING_RUN", strings.ToUpper(status),
		fmt.Sprintf("run %s: %d transfers, %d purchases, %d urgent", id, run.counts.Transfers, run.counts.Purchases, run.counts.Urgent))
	if runErr != nil {
		return nil, runErr
	}
	return GetPlanningRun(tenantID, id)
}

// planRun is one run's working state.
type planRun struct {
	tenantID, schema, userID, id, day, entity string
	version, policyVersion                    string
	today                                     time.Time
	counts                                    PlanningRunCounts
	exceptions                                []PlanningException

	locs     requestLocations
	covered  []*requestLocation // active, not held
	items    map[string]planItem
	book     *policyBook
	leads    leadSources
	feeder   map[string]*requestLocation // store id -> its warehouse
	coords   map[string][2]float64
	service  float64
	excluded map[string]bool   // loc id|sku with a live exclusion
	heldItem map[string]string // loc id|sku held by the readiness check -> why

	lines    map[string]*planLine // loc id|sku, every series with a need
	whIn     map[string]seriesIn  // warehouse id|sku, its own series
	netRate  map[string]float64   // warehouse id|sku, rate of the stores it feeds
	netVar   map[string]float64   // and their variance
	donors   []allocDonor
	needs    []allocNeed
	reviewed []reviewedLine
}

// planLine is one needing series, with what its trace shows.
type planLine struct {
	loc   *requestLocation
	item  planItem
	sku   string
	in    seriesIn
	out   seriesOut
	trace map[string]interface{}
}

func (r *planRun) except(kind string, loc *requestLocation, sku, note string) {
	e := PlanningException{Kind: kind, SKU: sku, Note: note}
	if loc != nil {
		e.Location = firstNonEmpty(loc.Code, loc.ID)
	}
	r.exceptions = append(r.exceptions, e)
}

func (r *planRun) itemFor(sku string) planItem {
	if it, ok := r.items[sku]; ok {
		return it
	}
	return planItem{ID: sku, Code: sku}
}

func (r *planRun) skuKey(sku string) string {
	it := r.itemFor(strings.TrimSpace(sku))
	return firstNonEmpty(it.Code, it.ID)
}

func locRef(l *requestLocation) string { return firstNonEmpty(l.Code, l.ID) }

func isWarehouseLoc(l *requestLocation) bool { return strings.EqualFold(l.Type, "Warehouse") }

func (r *planRun) execute() error {
	t, _ := time.ParseInLocation("2006-01-02", r.day, BusinessLocation())
	r.today = t
	r.version = fmt.Sprintf("fc1-%s-r%s", r.day, r.id)
	r.service = GetSettingFloat(r.tenantID, PlanningServiceTargetSetting)
	if r.service <= 0 {
		r.service = planningDefaultServiceTarget
	}

	// 1. Scope and readiness.
	locs, scope, _, err := planningScopeLocations(r.tenantID, r.schema, r.entity)
	if err != nil {
		return err
	}
	r.locs = locs
	rep, err := planningReadiness(r.tenantID, r.schema, r.entity)
	if err != nil {
		return err
	}
	holds := holdsFromReadiness(rep)
	for _, l := range scope {
		if held, why := holds.held(l.ID, ""); held {
			r.counts.Held++
			r.except("held", l, "", why)
			continue
		}
		r.covered = append(r.covered, l)
	}
	r.counts.Locations = len(r.covered)
	if len(r.covered) == 0 {
		return nil
	}

	// 2. Snapshot and demand history.
	if r.counts.Positions, err = snapshotDailyPosition(r.schema); err != nil {
		return fmt.Errorf("stock snapshot: %w", err)
	}
	if r.counts.DemandRows, err = rebuildDemandHistory(r.tenantID, r.schema); err != nil {
		return fmt.Errorf("demand history: %w", err)
	}

	// 3. Forecast.
	if r.items, err = loadPlanItems(r.schema, nil); err != nil {
		return err
	}
	// An item held at a location (book and ledger differ, negative stock) is
	// neither planned nor a donor there until it is fixed or excluded.
	r.heldItem = map[string]string{}
	for k, why := range holds.items {
		if i := strings.LastIndex(k, "|"); i > 0 {
			r.heldItem[k[:i]+"|"+r.skuKey(k[i+1:])] = why
		}
	}
	hist := planningIntSetting(r.tenantID, PlanningHistoryDaysSetting, planningDefaultHistoryDays)
	events, err := loadPlanningEvents(r.schema, r.today.AddDate(0, 0, -hist))
	if err != nil {
		return err
	}
	overrides, err := loadForecastOverrides(r.schema, r.day)
	if err != nil {
		return err
	}
	outlier := GetSettingFloat(r.tenantID, PlanningOutlierFactorSetting)
	if outlier <= 0 {
		outlier = planningDefaultOutlierFactor
	}
	r.counts.Forecast, err = runForecast(forecastInput{TenantID: r.tenantID, Schema: r.schema, Locs: r.locs,
		Covered: r.covered, Items: r.items, Events: events, Overrides: overrides,
		Ramp: parseLaunchRamp(GetSettingString(r.tenantID, PlanningLaunchRampSetting)), OutlierFactor: outlier,
		HistoryDays: hist, Today: r.today, Version: r.version})
	if err != nil {
		return fmt.Errorf("forecast: %w", err)
	}

	// 4. Every series.
	if r.book, err = loadPolicyBook(r.tenantID, r.schema); err != nil {
		return err
	}
	r.policyVersion = planningPolicyVersion(r.schema)
	if err := r.loadLeads(); err != nil {
		return err
	}
	r.pickFeeders()
	if err := r.loadExclusions(); err != nil {
		return err
	}
	if err := r.loadReviewed(); err != nil {
		return err
	}
	inbound, err := r.loadInbound()
	if err != nil {
		return err
	}
	backOrders, err := r.loadBackOrders()
	if err != nil {
		return err
	}
	promised, err := r.loadPromised()
	if err != nil {
		return err
	}
	r.lines, r.whIn = map[string]*planLine{}, map[string]seriesIn{}
	r.netRate, r.netVar = map[string]float64{}, map[string]float64{}
	for _, l := range r.covered {
		if err := r.planLocation(l, inbound, backOrders, promised); err != nil {
			return fmt.Errorf("location %s: %w", locRef(l), err)
		}
	}

	// 5. Redistribution, after the reviewed lines' claims.
	r.claimReviewed()
	best := allocBestFill(r.needs, r.donors, r.lane) // before allocate spends the spare
	moves, left := allocate(r.needs, r.donors, r.lane)
	r.counts.AllocatorGap = allocGap(best, moves)

	// 6 and 7. Roll up, buy, write.
	purchases := r.rollUp(moves, left)
	if err := r.writeProposals(moves, purchases); err != nil {
		return err
	}
	_, err = db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.planning_targets WHERE run_id <> $1`, r.schema), r.id)
	return err
}

// planningPolicyVersion names the policy set the run used: a change to any
// policy or store x item config changes it.
func planningPolicyVersion(schema string) string {
	var n int
	var at string
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*), COALESCE(to_char(MAX(updated_at), 'YYYYMMDDHH24MISS'), '')
		  FROM %s.documents WHERE doctype IN ('PlanningPolicy', 'ReorderPointConfig') AND deleted_at IS NULL`, schema)).Scan(&n, &at)
	return fmt.Sprintf("pp-%d-%s", n, at)
}

func (r *planRun) loadLeads() error {
	vendor, _, err := vendorLeadTimes(r.schema, 0)
	if err != nil {
		return err
	}
	lanes, err := transferLaneStats(r.schema, r.locs, 0)
	if err != nil {
		return err
	}
	r.leads = leadSources{vendor: vendor, lanes: lanes,
		defDays: float64(planningIntSetting(r.tenantID, PlanningDefaultLeadSetting, planningDefaultLeadDays))}
	return nil
}

// pickFeeders gives each store the nearest active warehouse in its entity
// (a warehouse with an unknown distance comes after every known one).
func (r *planRun) pickFeeders() {
	var pins []string
	var whs []*requestLocation
	for _, l := range r.covered {
		pins = append(pins, l.Pincode)
		if isWarehouseLoc(l) {
			whs = append(whs, l)
		}
	}
	r.coords, _ = pinCoordinates(r.schema, pins)
	r.feeder = map[string]*requestLocation{}
	for _, s := range r.covered {
		if isWarehouseLoc(s) {
			continue
		}
		var best *requestLocation
		bestKm, bestKnown := 0.0, false
		for _, w := range whs {
			if crossesEntities(s, w) {
				continue
			}
			km, known := pinDistanceKm(r.coords, s.Pincode, w.Pincode)
			better := best == nil || (known && !bestKnown) || (known == bestKnown && known && km < bestKm) ||
				(known == bestKnown && !known && w.ID < best.ID)
			if better {
				best, bestKm, bestKnown = w, km, known
			}
		}
		if best != nil {
			r.feeder[s.ID] = best
		}
	}
}

// lane is a move's time and cost: the measured lane time, else the default
// lead time; the cost band by distance (323.6).
func (r *planRun) lane(from, to string) (float64, float64, float64, bool) {
	days := r.leads.defDays
	if st := r.leads.lanes[from+"|"+to]; st != nil && st.n >= planningLeadMinReceipts {
		days = st.mean()
	}
	f, t := r.locs.byID[from], r.locs.byID[to]
	km, known := 0.0, false
	if f != nil && t != nil {
		km, known = pinDistanceKm(r.coords, f.Pincode, t.Pincode)
	}
	_, cost := laneBand(r.tenantID, km, known)
	return days, cost, km, known
}

func (r *planRun) loadExclusions() error {
	r.excluded = map[string]bool{}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT COALESCE(data->>'location', ''), COALESCE(data->>'sku', '') FROM %s.documents
		 WHERE doctype = 'SupplyProposal' AND deleted_at IS NULL AND status = $1
		   AND data->>'source' = $2 AND COALESCE(data->>'exclude_until', '') >= $3`, r.schema),
		ProposalExcluded, PlanningProposalSource, r.day)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var loc, sku string
		if rows.Scan(&loc, &sku) == nil {
			r.excluded[r.locs.canon(loc)+"|"+r.skuKey(sku)] = true
		}
	}
	return rows.Err()
}

// reviewedLine is a planner-reviewed line the run must respect.
type reviewedLine struct {
	id, action, sku, loc, from string // loc and from are location ids
	qty                        float64
	pinned                     bool
}

func (r *planRun) loadReviewed() error {
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, data FROM %s.documents
		 WHERE doctype = 'SupplyProposal' AND deleted_at IS NULL AND status = $1 AND data->>'source' = $2`, r.schema),
		ProposalReviewed, PlanningProposalSource)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var raw []byte
		if rows.Scan(&id, &raw) != nil {
			continue
		}
		var d map[string]interface{}
		if json.Unmarshal(raw, &d) != nil {
			continue
		}
		q := numFromInterface(d["approved_qty"])
		if q <= 0 {
			q = numFromInterface(d["suggested_qty"])
		}
		r.reviewed = append(r.reviewed, reviewedLine{id: id, action: str(d, "action"), sku: r.skuKey(str(d, "sku")),
			loc: r.locs.canon(str(d, "location")), from: r.locs.canon(str(d, "from_location")), qty: q,
			pinned: str(d, "pinned") == "Yes"})
	}
	return rows.Err()
}

// planReceipt is one open receipt and when it is due (zero = no date).
type planReceipt struct {
	qty float64
	due time.Time
}

// loadInbound reads open POs (by expected date) and dispatched transfers (by
// dispatch plus lane time) into the covered locations, keyed loc id|sku.
func (r *planRun) loadInbound() (map[string][]planReceipt, error) {
	out := map[string][]planReceipt{}
	var refs []string
	for _, l := range r.covered {
		refs = append(refs, l.ID)
		if l.Code != "" && l.Code != l.ID {
			refs = append(refs, l.Code)
		}
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, COALESCE(NULLIF(data->>'target_warehouse', ''), data->>'location', ''),
		       COALESCE(data->>'expected_delivery_date', '')
		  FROM %s.documents
		 WHERE doctype = 'PurchaseOrder' AND deleted_at IS NULL AND status IN ('Approved', 'Partially Received')
		   AND COALESCE(NULLIF(data->>'target_warehouse', ''), data->>'location', '') = ANY($1)`, r.schema), pq.Array(refs))
	if err != nil {
		return nil, err
	}
	type po struct{ id, loc, due string }
	var pos []po
	for rows.Next() {
		var p po
		if rows.Scan(&p.id, &p.loc, &p.due) == nil {
			pos = append(pos, p)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, p := range pos {
		ordered, err := fetchPOItemQuantities(r.tenantID, p.id)
		if err != nil {
			continue
		}
		received, _ := fetchGRNAcceptedQuantities(r.tenantID, p.id, "")
		due, _ := planDate(p.due)
		loc := r.locs.canon(p.loc)
		for sku, q := range ordered {
			if open := q - received[sku]; open > 1e-9 {
				k := loc + "|" + r.skuKey(sku)
				out[k] = append(out[k], planReceipt{qty: open, due: due})
			}
		}
	}
	trows, err := db.DB.Query(fmt.Sprintf(`
		SELECT data, COALESCE(data->>'from_warehouse', ''), COALESCE(data->>'to_warehouse', ''),
		       (COALESCE(NULLIF(data->>'dispatched_at', '')::timestamptz, updated_at) AT TIME ZONE public.erp_business_tz())::date::text
		  FROM %s.documents
		 WHERE doctype = 'TransferOrder' AND deleted_at IS NULL AND data->>'to_warehouse' = ANY($1)
		   AND status IN ('Dispatched', 'In Transit', 'Partially Received')`, r.schema), pq.Array(refs))
	if err != nil {
		return nil, err
	}
	defer trows.Close()
	for trows.Next() {
		var raw []byte
		var from, to, sent string
		if trows.Scan(&raw, &from, &to, &sent) != nil {
			continue
		}
		var data map[string]interface{}
		if json.Unmarshal(raw, &data) != nil {
			continue
		}
		bal, err := loadTransferBalances(data)
		if err != nil {
			continue
		}
		fromID, toID := r.locs.canon(from), r.locs.canon(to)
		due := time.Time{}
		if d, ok := planDate(sent); ok {
			days, _, _, _ := r.lane(fromID, toID)
			due = d.AddDate(0, 0, int(math.Ceil(days)))
		}
		for _, b := range bal {
			if open := b.Open(); open > 0 {
				k := toID + "|" + r.skuKey(b.Sku)
				out[k] = append(out[k], planReceipt{qty: float64(open), due: due})
			}
		}
	}
	if err := trows.Err(); err != nil {
		return nil, err
	}
	// What an earlier run already ordered: an approved line whose PO is not
	// yet approved, or whose transfer is not yet sent, is firm supply, so the
	// next run does not order it twice (blueprint scenario 9). Once the PO is
	// approved or the transfer sent, the reads above count it instead. Lines of
	// r.id itself are left out: the approval check reads with the line's run,
	// whose other lines are its siblings, not supply that came in since.
	crows, err := db.DB.Query(fmt.Sprintf(`
		SELECT COALESCE(p.data->>'location', ''), COALESCE(p.data->>'sku', ''),
		       COALESCE(NULLIF(p.data->>'approved_qty', '')::numeric, NULLIF(p.data->>'suggested_qty', '')::numeric, 0)::float8
		  FROM %[1]s.documents p
		  JOIN %[1]s.documents t ON t.id = p.data->>'target_id' AND t.doctype = p.data->>'target_doctype' AND t.deleted_at IS NULL
		 WHERE p.doctype = 'SupplyProposal' AND p.deleted_at IS NULL AND p.status = $1 AND p.data->>'source' = $2
		   AND COALESCE(p.data->>'run_id', '') <> $3
		   AND ((t.doctype = 'PurchaseOrder' AND t.status IN ('Draft', 'Pending Approval'))
		     OR (t.doctype = 'TransferOrder' AND t.status IN ('Draft', 'Pending Approval', 'Approved', 'Packed')))`, r.schema),
		ProposalConverted, PlanningProposalSource, r.id)
	if err != nil {
		return nil, err
	}
	defer crows.Close()
	for crows.Next() {
		var loc, sku string
		var q float64
		if crows.Scan(&loc, &sku, &q) != nil || q <= 0 {
			continue
		}
		k := r.locs.canon(loc) + "|" + r.skuKey(sku)
		out[k] = append(out[k], planReceipt{qty: q})
	}
	return out, crows.Err()
}

func (r *planRun) loadBackOrders() (map[string]float64, error) {
	out := map[string]float64{}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT COALESCE(data->>'location_code', ''), COALESCE(data->>'sku', ''),
		       SUM(COALESCE(NULLIF(data->>'qty', '')::numeric, 0))::float8
		  FROM %s.documents
		 WHERE doctype = 'SalesOrderLine' AND deleted_at IS NULL AND status = 'Pending'
		 GROUP BY 1, 2`, r.schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var loc, sku string
		var q float64
		if rows.Scan(&loc, &sku, &q) == nil && sku != "" && q > 0 {
			out[r.locs.canon(loc)+"|"+r.skuKey(sku)] += q
		}
	}
	return out, rows.Err()
}

// loadPromised is 324's claims on each location's stock: open stock
// requests from it and open rebalance proposals.
func (r *planRun) loadPromised() (map[string]float64, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT DISTINCT sku FROM %s.inventory_availability WHERE available > 0`, r.schema))
	if err != nil {
		return nil, err
	}
	var skus []string
	for rows.Next() {
		var s string
		if rows.Scan(&s) == nil {
			skus = append(skus, s)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	raw, err := stockRequestPromisedFor(r.tenantID, r.schema, r.locs, skus, false)
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for k, q := range raw {
		if i := strings.LastIndex(k, "|"); i > 0 {
			out[k[:i]+"|"+r.skuKey(k[i+1:])] += q
		}
	}
	return out, nil
}

// planStock is one stock row at a location.
type planStock struct{ available, inward, qc float64 }

// planLocation plans one location: every series it has stock, a forecast, a
// customer order, a floor or max policy, or a reviewed line for.
func (r *planRun) planLocation(l *requestLocation, inbound map[string][]planReceipt,
	backOrders, promised map[string]float64) error {
	refs := []string{l.ID}
	if l.Code != "" && l.Code != l.ID {
		refs = append(refs, l.Code)
	}
	stock := map[string]*planStock{}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT sku, COALESCE(available, 0)::float8, COALESCE(inward, 0)::float8, COALESCE(qc_hold, 0)::float8
		  FROM %s.inventory_availability WHERE location_code = ANY($1)`, r.schema), pq.Array(refs))
	if err != nil {
		return err
	}
	for rows.Next() {
		var sku string
		var s planStock
		if rows.Scan(&sku, &s.available, &s.inward, &s.qc) != nil {
			continue
		}
		k := r.skuKey(sku)
		if cur := stock[k]; cur != nil {
			cur.available += s.available
			cur.inward += s.inward
			cur.qc += s.qc
		} else {
			stock[k] = &s
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	fc, err := loadForecasts(r.schema, []string{locRef(l)})
	if err != nil {
		return err
	}
	ages, err := lastSaleAges(r.schema, refs, r.skuKey) // 323.24
	if err != nil {
		return err
	}
	skus := map[string]bool{}
	for k := range stock {
		skus[k] = true
	}
	ref := locRef(l)
	for k := range fc {
		if i := strings.LastIndex(k, "|"); i > 0 && k[i+1:] == ref {
			skus[k[:i]] = true
		}
	}
	prefix := l.ID + "|"
	for k := range backOrders {
		if strings.HasPrefix(k, prefix) {
			skus[k[len(prefix):]] = true
		}
	}
	for _, rv := range r.reviewed {
		if rv.loc == l.ID {
			skus[rv.sku] = true
		}
	}
	seen := map[string]bool{}
	for _, it := range r.items {
		if seen[it.ID] {
			continue
		}
		seen[it.ID] = true
		p := r.book.resolve(it, l)
		if p.DisplayFloor > 0 || (p.Type == PolicyMinMax && p.Max > 0) {
			skus[firstNonEmpty(it.Code, it.ID)] = true
		}
	}

	feeder := r.feeder[l.ID]
	var targets []planTargetRow
	order := make([]string, 0, len(skus))
	for k := range skus {
		order = append(order, k)
	}
	sort.Strings(order)
	for _, sku := range order {
		key := l.ID + "|" + sku
		if why, ok := r.heldItem[key]; ok {
			r.except("held", l, sku, why)
			continue
		}
		it := r.itemFor(sku)
		p := r.book.resolve(it, l)
		in := seriesIn{Policy: p, BackOrders: backOrders[key], Promised: promised[key], ServicePct: r.service, UnitCost: it.Cost}
		if s := stock[sku]; s != nil {
			in.OnHand = s.available + s.inward + s.qc
			in.Available = s.available
		}
		if f, ok := fc[sku+"|"+ref]; ok {
			ff := f
			in.Forecast, in.Rate, in.Sigma = &ff, f.Rate, f.Sigma
		}
		if isWarehouseLoc(l) {
			in.Lead = r.leads.leadFor(p, it, l, nil)
		} else {
			in.Lead = r.leads.leadFor(p, it, l, feeder)
		}
		arrival := r.today.AddDate(0, 0, int(math.Ceil(in.Lead.Days)))
		for _, rc := range inbound[key] {
			if rc.due.IsZero() || !rc.due.After(arrival) {
				in.FirmIn += rc.qty
			} else {
				in.LateIn += rc.qty
			}
		}
		out := planSeries(in)
		r.counts.Series++
		if r.excluded[key] {
			out.Need, out.Tiers = 0, [planTiers]float64{}
		}
		targets = append(targets, planTargetRow{sku: sku, loc: ref, p: p, in: in, out: out, cost: it.Cost})

		if isWarehouseLoc(l) {
			r.whIn[key] = in
		} else if feeder != nil && in.Rate > 0 {
			wk := feeder.ID + "|" + sku
			r.netRate[wk] += in.Rate
			r.netVar[wk] += in.Sigma * in.Sigma
		}
		if out.Spare >= 1 {
			// 323.24: the same grade the Stock health report shows. Slow or
			// excess stock is given first; dead and end-of-life stock goes to
			// the exit list and is never moved automatically (scenario 4).
			h := stockHealthGrade(healthIn{Available: in.Available, Rate: in.Rate, Floor: float64(p.DisplayFloor),
				SlowDays: p.SlowDays, DeadDays: p.DeadDays, SaleAge: ages.of(sku, it, r.today),
				Lifecycle: it.Lifecycle, Policy: p.Type, Warehouse: isWarehouseLoc(l)})
			aged := h.Grade == HealthSlow
			if h.Grade == HealthDead {
				out.Spare = 0
			}
			if out.Spare >= 1 {
				r.donors = append(r.donors, allocDonor{Loc: l.ID, SKU: sku, Entity: l.LegalEntity, Spare: out.Spare,
					Warehouse: isWarehouseLoc(l), Aged: aged})
			}
		}
		if out.Need <= 0 {
			continue
		}
		r.counts.Needing++
		r.lines[key] = &planLine{loc: l, item: it, sku: sku, in: in, out: out, trace: r.traceFor(p, in, out)}
		if isWarehouseLoc(l) {
			continue // a warehouse's own need is planned after the stores (rollUp)
		}
		cover := math.Inf(1)
		if in.Rate > 0 {
			cover = out.Position / in.Rate
		}
		maxLane := math.Max(in.Lead.Days, 1)
		for t := 0; t < planTiers; t++ {
			if out.Tiers[t] > 0 {
				r.needs = append(r.needs, allocNeed{Loc: l.ID, SKU: sku, Entity: l.LegalEntity, Tier: t,
					Qty: out.Tiers[t], Cover: cover, MaxLane: maxLane, UnitCost: it.Cost})
			}
		}
		if in.LateIn > 0 {
			r.except("late receipt", l, sku, fmt.Sprintf("%g due after the lead time", in.LateIn))
		}
	}
	return r.writeTargets(l, targets)
}

// traceFor is the series half of a proposal's trace.
func (r *planRun) traceFor(p ResolvedPolicy, in seriesIn, out seriesOut) map[string]interface{} {
	t := map[string]interface{}{
		"run_id": r.id, "as_of": r.day, "model_version": r.version, "policy_version": r.policyVersion,
		"policy": map[string]interface{}{"level": p.Level, "code": firstNonEmpty(p.PolicyCode, p.ConfigCode), "type": p.Type, "rule": out.Rule},
		"position": map[string]interface{}{"on_hand": in.OnHand, "available": in.Available, "firm_in": in.FirmIn,
			"late_in": in.LateIn, "back_orders": in.BackOrders, "promised": in.Promised, "position": round2(out.Position)},
		"demand": map[string]interface{}{"rate": round4(in.Rate), "sigma": round4(in.Sigma), "lead_days": round2(in.Lead.Days),
			"lead_sd": round2(in.Lead.SD), "lead_source": in.Lead.Source, "review_days": out.ReviewDays,
			"over_lead": out.DemandLead, "over_review": out.DemandReview},
		"safety": map[string]interface{}{"typed": out.SafetyTyped, "computed": out.SafetyComputed, "used": out.SafetyUsed,
			"basis": out.SafetyBasis, "typed_covers_pct": out.ServiceTyped, "service_pct": out.ServiceUsed, "service_from": out.ServiceFrom},
		"display_floor": p.DisplayFloor, "reorder_at": out.ReorderAt, "target": out.Target, "need": out.Need,
		"tiers":  map[string]interface{}{planTierNames[0]: out.Tiers[0], planTierNames[1]: out.Tiers[1], planTierNames[2]: out.Tiers[2]},
		"urgent": out.Urgent,
	}
	if in.Forecast != nil {
		d := t["demand"].(map[string]interface{})
		d["method"], d["confidence"], d["override"] = in.Forecast.Method, in.Forecast.Confidence, in.Forecast.Override
	}
	return t
}

// claimReviewed takes reviewed lines out of the ledger before allocation:
// the planner's transfer uses the donor's spare and fills the receiver.
func (r *planRun) claimReviewed() {
	donorAt := map[string]*allocDonor{}
	for i := range r.donors {
		donorAt[r.donors[i].Loc+"|"+r.donors[i].SKU] = &r.donors[i]
	}
	for _, rv := range r.reviewed {
		rest := rv.qty
		for i := range r.needs {
			n := &r.needs[len(r.needs)-1-i] // fill from the lowest tier up
			if rest <= 0 {
				break
			}
			if n.Loc != rv.loc || n.SKU != rv.sku {
				continue
			}
			take := math.Min(rest, n.Qty)
			n.Qty -= take
			rest -= take
		}
		if rv.action == ProposalTransfer {
			if d := donorAt[rv.from+"|"+rv.sku]; d != nil {
				d.Spare = math.Max(0, d.Spare-rv.qty)
			}
		}
	}
}

// planBuy is one purchase line.
type planBuy struct {
	line   *planLine
	qty    float64
	vendor string
	urgent bool
	reason string
	extra  map[string]interface{}
}

// rollUp sends unmet store needs to their warehouse, plans each warehouse
// for itself plus the stores it feeds, and shapes every purchase.
func (r *planRun) rollUp(moves []allocMove, left map[string][planTiers]float64) []planBuy {
	given := map[string]float64{}
	for _, m := range moves {
		given[m.From+"|"+m.SKU] += m.Qty
	}
	unmet := map[string][planTiers]float64{} // warehouse id|sku
	var buys []planBuy
	for key, rest := range left {
		ln := r.lines[key]
		if ln == nil {
			continue
		}
		total := rest[0] + rest[1] + rest[2]
		if total <= 0 {
			continue
		}
		if w := r.feeder[ln.loc.ID]; w != nil {
			wk := w.ID + "|" + ln.sku
			u := unmet[wk]
			for t := range rest {
				u[t] += rest[t]
			}
			unmet[wk] = u
			continue
		}
		// No warehouse: the store buys for itself.
		r.except("no warehouse", ln.loc, ln.sku, "bought at the store")
		q := shapePurchase(total, ln.out.Position, ln.in.Policy)
		buys = append(buys, planBuy{line: ln, qty: q, vendor: ln.item.Vendor, urgent: ln.out.Urgent,
			reason: planTierReasons[firstTier(rest)] + "/" + planFromBuy})
	}

	whKeys := map[string]bool{}
	for k := range r.whIn {
		whKeys[k] = true
	}
	for k := range r.netRate {
		whKeys[k] = true
	}
	for k := range unmet {
		whKeys[k] = true
	}
	keys := make([]string, 0, len(whKeys))
	for k := range whKeys {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		i := strings.Index(key, "|")
		w := r.locs.byID[key[:i]]
		sku := key[i+1:]
		if w == nil || r.excluded[key] {
			continue
		}
		it := r.itemFor(sku)
		in, ok := r.whIn[key]
		if !ok {
			p := r.book.resolve(it, w)
			in = seriesIn{Policy: p, ServicePct: r.service, UnitCost: it.Cost, Lead: r.leads.leadFor(p, it, w, nil)}
		}
		u := unmet[key]
		owed := u[0] + u[1] + u[2]
		if nr := r.netRate[key]; nr > 0 {
			in.Forecast = nil // own sales and the stores' draw, flat
			in.Rate += nr
			in.Sigma = math.Sqrt(in.Sigma*in.Sigma + r.netVar[key])
		}
		in.OnHand -= given[key] + owed
		in.Available -= given[key]
		out := planSeries(in)
		if out.Need <= 0 && owed <= 0 {
			continue
		}
		need := math.Max(out.Need, owed)
		ln := r.lines[key]
		if ln == nil {
			ln = &planLine{loc: w, item: it, sku: sku}
			r.lines[key] = ln
		}
		ln.in, ln.out = in, out
		ln.trace = r.traceFor(in.Policy, in, out)
		ln.trace["stores"] = map[string]interface{}{"rate": round4(r.netRate[key]), "owed": owed, "given": given[key]}
		urgent := out.Urgent || u[0] > 0
		tier := planTierTarget
		if owed > 0 {
			tier = firstTier(u)
		}
		buys = append(buys, planBuy{line: ln, qty: shapePurchase(need, out.Position, in.Policy), vendor: it.Vendor,
			urgent: urgent, reason: planTierReasons[tier] + "/" + planFromBuy})
	}

	// Minimum order value per location x vendor.
	type grp struct {
		value, min float64
		idx        []int
	}
	groups := map[string]*grp{}
	for i, b := range buys {
		if b.vendor == "" {
			r.except("no vendor", b.line.loc, b.line.sku, "set a default vendor on the item")
		}
		g := groups[b.line.loc.ID+"|"+b.vendor]
		if g == nil {
			g = &grp{}
			groups[b.line.loc.ID+"|"+b.vendor] = g
		}
		g.value += b.qty * b.line.item.Cost
		g.min = math.Max(g.min, b.line.in.Policy.MinValue)
		g.idx = append(g.idx, i)
	}
	for k, g := range groups {
		if g.min > 0 && g.value < g.min {
			for _, i := range g.idx {
				buys[i].extra = map[string]interface{}{"below_min_value": true, "vendor_value": round2(g.value), "min_value": g.min}
			}
			i := strings.Index(k, "|")
			r.except("below vendor minimum", r.locs.byID[k[:i]], "",
				fmt.Sprintf("%s: %.2f of %.2f", firstNonEmpty(k[i+1:], "no vendor"), g.value, g.min))
		}
	}
	return buys
}

func firstTier(t [planTiers]float64) int {
	for i, q := range t {
		if q > 0 {
			return i
		}
	}
	return planTierTarget
}

// planProposalKey matches a run's line to an open proposal.
func planProposalKey(action, sku, loc, from string) string {
	return action + "|" + sku + "|" + loc + "|" + from
}

// writeProposals writes the run's lines as SupplyProposals (source
// Planning), keeps reviewed ones, and withdraws open lines no longer needed.
func (r *planRun) writeProposals(moves []allocMove, buys []planBuy) error {
	type open struct {
		id, status string
		pinned     bool
	}
	existing := map[string]open{}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, status, COALESCE(data->>'action', ''), COALESCE(data->>'sku', ''), COALESCE(data->>'location', ''),
		       COALESCE(data->>'from_location', ''), COALESCE(data->>'pinned', '')
		  FROM %s.documents
		 WHERE doctype = 'SupplyProposal' AND deleted_at IS NULL AND status IN ($1, $2) AND data->>'source' = $3`, r.schema),
		ProposalOpen, ProposalReviewed, PlanningProposalSource)
	if err != nil {
		return err
	}
	for rows.Next() {
		var o open
		var action, sku, loc, from, pin string
		if rows.Scan(&o.id, &o.status, &action, &sku, &loc, &from, &pin) == nil {
			o.pinned = pin == "Yes"
			existing[planProposalKey(action, sku, loc, from)] = o
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	touched := map[string]bool{}
	write := func(action, from string, ln *planLine, qty float64, urgent bool, reason string, extra map[string]interface{}) error {
		loc := locRef(ln.loc)
		pk := planProposalKey(action, ln.sku, loc, from)
		touched[pk] = true
		trace := map[string]interface{}{}
		for k, v := range ln.trace {
			trace[k] = v
		}
		trace["reason"] = reason
		fields := map[string]interface{}{
			"source": PlanningProposalSource, "sku": ln.sku, "item_name": firstNonEmpty(ln.item.Name, ln.sku),
			"location": loc, "available": ln.in.Available, "reorder_point": ln.out.ReorderAt,
			"daily_velocity": round2(ln.in.Rate), "run_id": r.id, "reason_code": reason, "urgent": urgent,
			"unit_cost": ln.item.Cost, "value": round2(qty * ln.item.Cost), "generated_at": now,
		}
		if action == ProposalPurchase {
			fields["vendor"] = ln.item.Vendor
		}
		if from != "" {
			fields["from_location"] = from
		}
		for k, v := range extra {
			fields[k] = v
			trace[k] = v
		}
		fields["trace"] = trace
		if o, ok := existing[pk]; ok && o.status == ProposalReviewed {
			// The planner's quantity stands; show what the run would say now.
			r.counts.Kept++
			patch, _ := json.Marshal(map[string]interface{}{"latest_qty": qty, "latest_run": r.id, "trace": trace, "urgent": urgent})
			_, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = data || $1::jsonb, updated_at = CURRENT_TIMESTAMP
				 WHERE id = $2 AND doctype = 'SupplyProposal'`, r.schema), patch, o.id)
			return err
		}
		fields["suggested_qty"] = qty
		if o, ok := existing[pk]; ok {
			patch, _ := json.Marshal(fields)
			_, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = data || $1::jsonb, updated_at = CURRENT_TIMESTAMP
				 WHERE id = $2 AND doctype = 'SupplyProposal' AND status = $3`, r.schema), patch, o.id, ProposalOpen)
			return err
		}
		id := NewDocIDCompact("SP")
		fields["code"], fields["action"], fields["status"] = id, action, ProposalOpen
		b, _ := json.Marshal(fields)
		_, err := db.DB.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by)
			 VALUES ($1, 'SupplyProposal', $2, $3, $4)`, r.schema), id, b, ProposalOpen, r.userID)
		return err
	}
	for _, m := range moves {
		ln := r.lines[m.To+"|"+m.SKU]
		from := r.locs.byID[m.From]
		if ln == nil || from == nil || m.Qty < 1 {
			continue
		}
		extra := map[string]interface{}{"lane_days": m.LaneDays, "lane_cost": m.CostPerPiece, "tier": planTierNames[m.Tier]}
		if err := write(ProposalTransfer, locRef(from), ln, m.Qty, ln.out.Urgent || m.Tier == planTierOrders, m.Reason, extra); err != nil {
			return err
		}
		r.counts.Transfers++
		r.counts.TransferUnits += m.Qty
		if ln.out.Urgent || m.Tier == planTierOrders {
			r.counts.Urgent++
		}
	}
	for _, b := range buys {
		if b.qty < 1 {
			continue
		}
		if err := write(ProposalPurchase, "", b.line, b.qty, b.urgent, b.reason, b.extra); err != nil {
			return err
		}
		r.counts.Purchases++
		r.counts.PurchaseUnits += b.qty
		if b.urgent {
			r.counts.Urgent++
		}
	}
	for pk, o := range existing {
		if touched[pk] || o.pinned {
			continue
		}
		patch, _ := json.Marshal(map[string]interface{}{"reason": "Not needed in run " + r.id, "decided_at": now, "decided_by": r.userID})
		if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET status = $3, data = data || $1::jsonb, updated_at = CURRENT_TIMESTAMP
			 WHERE id = $2 AND doctype = 'SupplyProposal' AND status IN ($4, $5)`, r.schema),
			patch, o.id, ProposalRejected, ProposalOpen, ProposalReviewed); err != nil {
			return err
		}
		r.counts.Withdrawn++
	}
	return nil
}

// planTargetRow is one series' planning_targets row.
type planTargetRow struct {
	sku, loc string
	p        ResolvedPolicy
	in       seriesIn
	out      seriesOut
	cost     float64
}

func (r *planRun) writeTargets(l *requestLocation, rows []planTargetRow) error {
	ref := locRef(l)
	if _, err := db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.planning_targets WHERE location_code = $1`, r.schema), ref); err != nil {
		return err
	}
	for start := 0; start < len(rows); start += planTargetBatch {
		end := start + planTargetBatch
		if end > len(rows) {
			end = len(rows)
		}
		var sku, lvl, code, typ, src, mode, basis []string
		var lead, sd, rate, sigma, svc, reorderAt, target, pos, need, cost []float64
		var review, typed, computed, used, floor []int64
		for _, t := range rows[start:end] {
			sku = append(sku, t.sku)
			lvl = append(lvl, t.p.Level)
			code = append(code, firstNonEmpty(t.p.PolicyCode, t.p.ConfigCode))
			typ = append(typ, firstNonEmpty(t.p.Type, PolicyReorderPoint))
			src = append(src, t.in.Lead.Source)
			mode = append(mode, firstNonEmpty(t.p.SafetyMode, SafetyTyped))
			basis = append(basis, t.out.SafetyBasis)
			lead = append(lead, round2(t.in.Lead.Days))
			sd = append(sd, round2(t.in.Lead.SD))
			rate = append(rate, round4(t.in.Rate))
			sigma = append(sigma, round4(t.in.Sigma))
			svc = append(svc, t.out.ServiceTyped)
			reorderAt = append(reorderAt, round2(t.out.ReorderAt))
			target = append(target, t.out.Target)
			pos = append(pos, round2(t.out.Position))
			need = append(need, t.out.Need)
			cost = append(cost, t.cost)
			review = append(review, int64(t.out.ReviewDays))
			typed = append(typed, int64(t.out.SafetyTyped))
			computed = append(computed, int64(t.out.SafetyComputed))
			used = append(used, int64(t.out.SafetyUsed))
			floor = append(floor, int64(t.p.DisplayFloor))
		}
		if _, err := db.DB.Exec(fmt.Sprintf(`
			INSERT INTO %s.planning_targets (sku, location_code, run_id, policy_level, policy_code, policy_type,
			       lead_days, lead_sd, lead_source, review_days, rate, sigma, safety_mode, safety_typed, safety_computed,
			       safety_used, safety_basis, service_typed, display_floor, target, position, need, unit_cost, reorder_at)
			SELECT s, $2, $3, lv, cd, ty, ld, sd, src, rv, rt, sg, md, tp, cp, us, bs, sv, fl, tg, ps, nd, ct, ra
			  FROM unnest($1::text[], $4::text[], $5::text[], $6::text[], $7::float8[], $8::float8[], $9::text[],
			              $10::int[], $11::float8[], $12::float8[], $13::text[], $14::int[], $15::int[], $16::int[],
			              $17::text[], $18::float8[], $19::int[], $20::float8[], $21::float8[], $22::float8[], $23::float8[],
			              $24::float8[])
			       AS u(s, lv, cd, ty, ld, sd, src, rv, rt, sg, md, tp, cp, us, bs, sv, fl, tg, ps, nd, ct, ra)
			ON CONFLICT (sku, location_code) DO NOTHING`, r.schema),
			pq.Array(sku), ref, r.id, pq.Array(lvl), pq.Array(code), pq.Array(typ), pq.Array(lead), pq.Array(sd),
			pq.Array(src), pq.Array(review), pq.Array(rate), pq.Array(sigma), pq.Array(mode), pq.Array(typed),
			pq.Array(computed), pq.Array(used), pq.Array(basis), pq.Array(svc), pq.Array(floor), pq.Array(target),
			pq.Array(pos), pq.Array(need), pq.Array(cost), pq.Array(reorderAt)); err != nil {
			return err
		}
	}
	return nil
}

// GetPlanningRun reads one run's record.
func GetPlanningRun(tenantID, id string) (*PlanningRunResult, error) {
	runs, err := listPlanningRuns(tenantID, id, 1)
	if err != nil {
		return nil, err
	}
	if len(runs) == 0 {
		return nil, planRunErr("no such planning run")
	}
	return &runs[0], nil
}

// ListPlanningRuns lists the latest runs, newest first.
func ListPlanningRuns(tenantID string, limit int) ([]PlanningRunResult, error) {
	if limit <= 0 || limit > 200 {
		limit = 30
	}
	return listPlanningRuns(tenantID, "", limit)
}

func listPlanningRuns(tenantID, id string, limit int) ([]PlanningRunResult, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, run_date::text, scope, status, to_char(as_of, 'YYYY-MM-DD"T"HH24:MI:SSOF'),
		       COALESCE(to_char(finished_at, 'YYYY-MM-DD"T"HH24:MI:SSOF'), ''), policy_version, model_version,
		       started_by, error, counts::text, exceptions::text
		  FROM %s.planning_runs WHERE ($1 = '' OR id = $1)
		 ORDER BY as_of DESC LIMIT $2`, schema), id, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PlanningRunResult{}
	for rows.Next() {
		var p PlanningRunResult
		var counts, exc string
		if err := rows.Scan(&p.RunID, &p.RunDate, &p.Scope, &p.Status, &p.AsOf, &p.FinishedAt, &p.PolicyVersion,
			&p.ModelVersion, &p.StartedBy, &p.Error, &counts, &exc); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(counts), &p.Counts)
		_ = json.Unmarshal([]byte(exc), &p.Exceptions)
		if p.Exceptions == nil {
			p.Exceptions = []PlanningException{}
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// StartPlanningWorker runs the nightly plan (D13): every interval it checks
// each client whose run is on and whose hour (business time) has come; the
// run's key makes a second start that day a no-op.
func StartPlanningWorker(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !IsSchedulerLeader() || db.DB == nil {
					continue
				}
				schemas, err := sweepTenantSchemas("inventory")
				if err != nil {
					log.Printf("[PLANNING] could not list tenant schemas: %v", err)
					continue
				}
				hour := time.Now().In(BusinessLocation()).Hour()
				for _, schema := range schemas {
					tenantID, err := tenantIDForSchema(schema)
					if err != nil || !GetSettingBool(tenantID, PlanningRunEnabledSetting) {
						continue
					}
					if hour < GetSettingInt(tenantID, PlanningRunHourSetting) {
						continue
					}
					res, err := RunPlanning(tenantID, "system", false)
					if err != nil {
						log.Printf("[PLANNING] %s: %v", schema, err)
						continue
					}
					if !res.Reused {
						log.Printf("[PLANNING] %s: run %s, %d transfers, %d purchases", schema, res.RunID,
							res.Counts.Transfers, res.Counts.Purchases)
					}
				}
			}
		}
	}()
}

func init() {
	RegisterReport(ReportDefinition{
		ID: "planning-runs", Label: "Planning runs", Category: "Inventory",
		Columns: []ReportColumn{
			{Key: "run_id", Label: "Run"},
			{Key: "run_date", Label: "Date"},
			{Key: "status", Label: "Status"},
			{Key: "scope", Label: "Entity"},
			{Key: "transfers", Label: "Transfers"},
			{Key: "purchases", Label: "Purchases"},
			{Key: "urgent", Label: "Urgent"},
			{Key: "held", Label: "Held"},
			{Key: "exceptions", Label: "Exceptions"},
			{Key: "started_by", Label: "By"},
			{Key: "error", Label: "Error"},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			runs, err := ListPlanningRuns(tenantID, 60)
			if err != nil {
				return nil, err
			}
			out := make([]map[string]interface{}, 0, len(runs))
			for _, x := range runs {
				out = append(out, map[string]interface{}{"run_id": x.RunID, "run_date": x.RunDate, "status": x.Status,
					"scope": firstNonEmpty(x.Scope, "All"), "transfers": x.Counts.Transfers, "purchases": x.Counts.Purchases,
					"urgent": x.Counts.Urgent, "held": x.Counts.Held, "exceptions": len(x.Exceptions),
					"started_by": x.StartedBy, "error": x.Error})
			}
			return out, nil
		},
	})
}
