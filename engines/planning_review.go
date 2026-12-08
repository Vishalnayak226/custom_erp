package engines

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"wholeops_erp/db"

	"github.com/lib/pq"
)

// Item 323.12 (ask 331, D6 and D10): the planner reviews and approves the
// planning run's proposals. Nothing moves until a person approves it.
//
//	Proposed   the run made it
//	Reviewed   the planner changed the quantity (with a reason) or pinned it;
//	           the next run keeps the planner's quantity
//	Excluded   the planner left the item out at that location until a date;
//	           the run skips it until then
//	Converted  approved: a purchase became a Draft PO (Supply Proposals'
//	           approval), a transfer became a 324 stock request (Origin
//	           Planning) from the location the plan named
//	Done       read, not stored: the PO or transfer it became has closed
//
// Approval re-reads the line: if more stock is on hand or due at the location
// than when the line was planned (or last reviewed), and the quantity no
// longer fits, it refuses that line. Each line must sit inside the approver's
// own slab for a PO (purchases) or a transfer (transfers); a bulk approval
// approves the lines that do and names the ones that do not.

// PlanningReviewInput is one planner decision on one proposal. Exclude goes
// alone; quantity and pin may go together.
type PlanningReviewInput struct {
	Qty          *float64 `json:"qty"`
	Reason       string   `json:"reason"`
	Pin          *bool    `json:"pin"`
	ExcludeUntil string   `json:"exclude_until"`
}

// PlanningProposal is a planning proposal as the Proposals page lists it.
type PlanningProposal struct {
	SupplyProposal
	RunID          string                 `json:"run_id,omitempty"`
	ReasonCode     string                 `json:"reason_code,omitempty"`
	Urgent         bool                   `json:"urgent,omitempty"`
	Value          float64                `json:"value"`
	UnitCost       float64                `json:"unit_cost,omitempty"`
	Vendor         string                 `json:"vendor,omitempty"`
	Pinned         bool                   `json:"pinned,omitempty"`
	ExcludeUntil   string                 `json:"exclude_until,omitempty"`
	OverrideReason string                 `json:"override_reason,omitempty"`
	LatestQty      float64                `json:"latest_qty,omitempty"`
	TargetStatus   string                 `json:"target_status,omitempty"`
	Done           bool                   `json:"done,omitempty"`
	Trace          map[string]interface{} `json:"trace,omitempty"`
}

// PlanningApproveInput names the lines to approve.
type PlanningApproveInput struct {
	IDs  []string `json:"ids"`
	Note string   `json:"note"`
}

// PlanningApproveFailure is one line approval refused, and why.
type PlanningApproveFailure struct {
	ID      string `json:"id"`
	SKU     string `json:"sku,omitempty"`
	Message string `json:"message"`
}

// PlanningApproveResult is what an approval made and what it refused.
type PlanningApproveResult struct {
	Approved  []string                 `json:"approved"`
	Documents []string                 `json:"documents"`
	Failed    []PlanningApproveFailure `json:"failed"`
}

const planningApproveCap = 500

// planningDoneStatuses are the target statuses that make a converted line Done.
var planningDoneStatuses = map[string]bool{"Received": true, "Closed": true, "Completed": true, "Fully Received": true}

func planProposalOpen(st string) bool { return st == ProposalOpen || st == ProposalReviewed }

// ReviewPlanningProposal applies one planner decision to one open line.
func ReviewPlanningProposal(tenantID, userID, id string, in PlanningReviewInput) (*PlanningProposal, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(in.Reason)
	exclude := strings.TrimSpace(in.ExcludeUntil)
	if in.Qty == nil && in.Pin == nil && exclude == "" {
		return nil, planRunErr("change the quantity, pin it or exclude it")
	}
	if exclude != "" && (in.Qty != nil || in.Pin != nil) {
		return nil, planRunErr("exclude on its own - not with a quantity or pin")
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	st, d, err := lockPlanningProposal(tx, schema, id)
	if err != nil {
		return nil, err
	}
	if !planProposalOpen(st) {
		return nil, planRunErr(fmt.Sprintf("this line is %s - it can no longer change", st))
	}
	now := time.Now().UTC().Format(time.RFC3339)
	patch := map[string]interface{}{"reviewed_by": userID, "reviewed_at": now}
	next := ProposalReviewed
	switch {
	case exclude != "":
		until, err := time.Parse("2006-01-02", exclude)
		if err != nil {
			return nil, planRunErr("exclude-until date must be YYYY-MM-DD")
		}
		if until.Format("2006-01-02") < BusinessToday() {
			return nil, planRunErr("exclude-until date is in the past")
		}
		if reason == "" {
			return nil, planRunErr("give a reason for excluding it")
		}
		next = ProposalExcluded
		patch["exclude_until"], patch["exclude_reason"] = exclude, reason
		patch["decided_by"], patch["decided_at"], patch["reason"] = userID, now, reason
	default:
		if in.Qty != nil {
			q := *in.Qty
			if q < 1 || q != math.Floor(q) {
				return nil, planRunErr("quantity must be a whole number, 1 or more - exclude the line to buy none")
			}
			if reason == "" {
				return nil, planRunErr("give a reason for changing the quantity")
			}
			if _, kept := d["original_qty"]; !kept {
				patch["original_qty"] = numFromInterface(d["suggested_qty"])
			}
			patch["approved_qty"], patch["override_reason"] = q, reason
			patch["overridden"] = q != numFromInterface(d["suggested_qty"])
		}
		if in.Pin != nil {
			patch["pinned"] = map[bool]string{true: "Yes", false: "No"}[*in.Pin]
		}
		// The approval check measures from here: the planner saw this stock.
		if supply, err := planningLineSupply(tenantID, schema, str(d, "location"), str(d, "sku"), str(d, "run_id")); err == nil {
			patch["reviewed_supply"] = supply
		}
	}
	b, _ := json.Marshal(patch)
	if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET status = $1, data = data || $2::jsonb, updated_at = CURRENT_TIMESTAMP
		 WHERE id = $3 AND doctype = 'SupplyProposal'`, schema), next, b, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	for k, v := range patch {
		d[k] = v
	}
	LogAuditEvent(tenantID, userID, "PLANNING_PROPOSAL_REVIEWED", "SUCCESS",
		fmt.Sprintf("%s %s at %s: %s", id, str(d, "sku"), str(d, "location"), next))
	p := planningProposalFrom(id, next, d)
	return &p, nil
}

// lockPlanningProposal reads one planning line under a row lock.
func lockPlanningProposal(tx *sql.Tx, schema, id string) (string, map[string]interface{}, error) {
	var st string
	var raw []byte
	err := tx.QueryRow(fmt.Sprintf(`SELECT COALESCE(status, ''), data FROM %s.documents
		 WHERE id = $1 AND doctype = 'SupplyProposal' AND deleted_at IS NULL FOR UPDATE`, schema), id).Scan(&st, &raw)
	if err == sql.ErrNoRows {
		return "", nil, planRunErr("no such proposal: " + id)
	}
	if err != nil {
		return "", nil, err
	}
	d := map[string]interface{}{}
	_ = json.Unmarshal(raw, &d)
	if str(d, "source") != PlanningProposalSource {
		return "", nil, planRunErr(id + " is not a planning proposal - use Supply Proposals")
	}
	return st, d, nil
}

// planningLineSupply is what a location holds and has coming for one item,
// read the way the run reads it: on hand (with inward and QC), open purchase
// orders, transfers already dispatched to it, and what earlier runs ordered
// that has not moved yet (its own run's lines, runID, are siblings, not supply).
func planningLineSupply(tenantID, schema, location, sku, runID string) (float64, error) {
	locs, err := loadRequestLocations(schema)
	if err != nil {
		return 0, err
	}
	l := locs.get(location)
	if l == nil {
		return 0, planRunErr("no such location: " + location)
	}
	refs := []string{l.ID}
	if l.Code != "" && l.Code != l.ID {
		refs = append(refs, l.Code)
	}
	var total float64
	if err := db.DB.QueryRow(fmt.Sprintf(`
		SELECT COALESCE(SUM(COALESCE(available, 0) + COALESCE(inward, 0) + COALESCE(qc_hold, 0)), 0)::float8
		  FROM %s.inventory_availability WHERE location_code = ANY($1) AND sku = $2`, schema),
		pq.Array(refs), sku).Scan(&total); err != nil {
		return 0, err
	}
	r := &planRun{tenantID: tenantID, schema: schema, id: runID, locs: locs, covered: []*requestLocation{l}}
	inbound, err := r.loadInbound()
	if err != nil {
		return 0, err
	}
	for _, rc := range inbound[l.ID+"|"+sku] {
		total += rc.qty
	}
	return round2(total), nil
}

// planningSupplyAtPlan is the line's supply when it was planned or last
// reviewed, and the need it was planned for.
func planningSupplyAtPlan(d map[string]interface{}) (supply, need float64, known bool) {
	trace, _ := d["trace"].(map[string]interface{})
	need = numFromInterface(trace["need"])
	if v, ok := d["reviewed_supply"]; ok {
		return numFromInterface(v), need, true
	}
	pos, ok := trace["position"].(map[string]interface{})
	if !ok {
		return 0, need, false
	}
	return numFromInterface(pos["on_hand"]) + numFromInterface(pos["firm_in"]) + numFromInterface(pos["late_in"]), need, true
}

// planLineQty is what approving the line orders: the planner's quantity on a
// reviewed line, else the run's.
func planLineQty(st string, d map[string]interface{}) float64 {
	if st == ProposalReviewed && numFromInterface(d["approved_qty"]) > 0 {
		return numFromInterface(d["approved_qty"])
	}
	return numFromInterface(d["suggested_qty"])
}

// checkPlanningLine re-reads a line before approval: the approver's slab,
// whether the position moved since the plan, and for a transfer whether the
// source still holds the stock.
func checkPlanningLine(tenantID, schema, role, st string, d map[string]interface{}) error {
	if !planProposalOpen(st) {
		return planRunErr(fmt.Sprintf("this line is %s", st))
	}
	action := str(d, "action")
	if action != ProposalPurchase && action != ProposalTransfer {
		return planRunErr("a planning line is a purchase or a transfer")
	}
	qty := planLineQty(st, d)
	if qty < 1 {
		return planRunErr("nothing to order on this line")
	}
	slab := map[string]string{ProposalPurchase: "PurchaseOrder", ProposalTransfer: "TransferOrder"}[action]
	value := qty * numFromInterface(d["unit_cost"])
	need, err := requiredApproverRole(tenantID, slab, value)
	if err != nil {
		return err
	}
	if need != "" && !roleSatisfies(role, need) {
		return planRunErr(fmt.Sprintf("%s worth %.2f is above your limit - %s approves it", strings.ToLower(action), value, need))
	}
	sku, loc := str(d, "sku"), str(d, "location")
	if before, planned, known := planningSupplyAtPlan(d); known {
		now, err := planningLineSupply(tenantID, schema, loc, sku, str(d, "run_id"))
		if err != nil {
			return err
		}
		moved := now - before
		base := math.Max(planned, qty)
		if st == ProposalReviewed {
			base = qty // the planner chose this quantity against what they saw
		}
		if moved >= 1 && qty > base-moved {
			return planRunErr(fmt.Sprintf("%s at %s: %.0f more on hand or due since it was planned - review it again", sku, loc, moved))
		}
	}
	if action == ProposalTransfer {
		from := str(d, "from_location")
		if from == "" {
			return planRunErr("this transfer names no source")
		}
		var avail float64
		if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(SUM(available), 0)::float8 FROM %s.inventory_availability
			 WHERE location_code = $1 AND sku = $2`, schema), from, sku).Scan(&avail); err != nil {
			return err
		}
		if avail < qty {
			return planRunErr(fmt.Sprintf("%s now holds %.0f of %s - review it again", from, avail, sku))
		}
	}
	return nil
}

// ApprovePlanningProposals approves planning lines. Each line is checked on
// its own; the ones that pass are converted - purchases into Draft POs per
// location, transfers into one stock request per receiving location - and
// the rest come back in Failed with the reason.
func ApprovePlanningProposals(tenantID, userID, role string, in PlanningApproveInput) (*PlanningApproveResult, error) {
	var ids []string
	for _, id := range dedupeStrings(in.IDs) {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	if len(ids) == 0 {
		return nil, planRunErr("choose at least one line")
	}
	if len(ids) > planningApproveCap {
		return nil, planRunErr(fmt.Sprintf("approve at most %d lines at once", planningApproveCap))
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	res := &PlanningApproveResult{Approved: []string{}, Documents: []string{}, Failed: []PlanningApproveFailure{}}
	fail := func(id, sku string, err error) {
		msg := err.Error()
		if ve, ok := err.(*ValidationError); ok {
			msg = ve.Message
		}
		res.Failed = append(res.Failed, PlanningApproveFailure{ID: id, SKU: sku, Message: msg})
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id, COALESCE(status, ''), data FROM %s.documents
		 WHERE doctype = 'SupplyProposal' AND deleted_at IS NULL AND id = ANY($1)`, schema), pq.Array(ids))
	if err != nil {
		return nil, err
	}
	type line struct {
		st string
		d  map[string]interface{}
	}
	found := map[string]line{}
	for rows.Next() {
		var id, st string
		var raw []byte
		if rows.Scan(&id, &st, &raw) != nil {
			continue
		}
		d := map[string]interface{}{}
		_ = json.Unmarshal(raw, &d)
		found[id] = line{st, d}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	buys := map[string][]string{}  // location -> ids
	moves := map[string][]string{} // receiving location -> ids
	var buyIDs []string
	for _, id := range ids {
		ln, ok := found[id]
		if !ok {
			fail(id, "", planRunErr("no such proposal"))
			continue
		}
		if str(ln.d, "source") != PlanningProposalSource {
			fail(id, str(ln.d, "sku"), planRunErr("not a planning proposal - use Supply Proposals"))
			continue
		}
		if err := checkPlanningLine(tenantID, schema, role, ln.st, ln.d); err != nil {
			fail(id, str(ln.d, "sku"), err)
			continue
		}
		loc := str(ln.d, "location")
		if str(ln.d, "action") == ProposalPurchase {
			buyIDs = append(buyIDs, id)
		} else {
			moves[loc] = append(moves[loc], id)
		}
	}
	// 323.27: a buy the open-to-buy walk cuts needs the buyer role.
	if len(buyIDs) > 0 {
		otb, err := planOTB(tenantID, schema)
		if err != nil {
			return nil, err
		}
		for _, id := range buyIDs {
			if err := otb.check(role, id); err != nil {
				fail(id, str(found[id].d, "sku"), err)
				continue
			}
			loc := str(found[id].d, "location")
			buys[loc] = append(buys[loc], id)
		}
	}
	note := strings.TrimSpace(in.Note)
	for _, loc := range sortedStringKeys(buys) {
		group := buys[loc]
		out, err := ApproveSupplyProposals(tenantID, userID, loc, ApproveProposalsInput{IDs: group, Action: ProposalPurchase, Note: note})
		if err != nil {
			for _, id := range group {
				fail(id, str(found[id].d, "sku"), err)
			}
			continue
		}
		res.Approved = append(res.Approved, group...)
		res.Documents = append(res.Documents, out.Documents...)
	}
	for _, loc := range sortedStringKeys(moves) {
		group := moves[loc]
		docs, err := convertPlanningTransfers(tenantID, userID, role, schema, loc, group, note)
		if err != nil {
			for _, id := range group {
				fail(id, str(found[id].d, "sku"), err)
			}
			continue
		}
		res.Approved = append(res.Approved, group...)
		res.Documents = append(res.Documents, docs...)
	}
	sort.Strings(res.Approved)
	if len(res.Approved) > 0 {
		LogAuditEvent(tenantID, userID, "PLANNING_PROPOSALS_APPROVED", "SUCCESS",
			fmt.Sprintf("%d approved, %d refused: %s", len(res.Approved), len(res.Failed), strings.Join(res.Documents, ", ")))
	}
	return res, nil
}

// convertPlanningTransfers turns one receiving location's approved transfer
// lines into a 324 stock request (Origin Planning), each line from the source
// the plan named. The lines stay locked while the request is made, so a
// second approver waits and then finds them converted. Each transfer carries
// the line ids (source_proposal_ids): when a crash left a transfer made but
// its lines open, the retry takes that transfer instead of making a second
// one (blueprint scenario 9).
func convertPlanningTransfers(tenantID, userID, role, schema, loc string, ids []string, note string) ([]string, error) {
	tx, err := db.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	data := map[string]map[string]interface{}{}
	qty := map[string]float64{}
	run := ""
	for _, id := range ids {
		st, d, err := lockPlanningProposal(tx, schema, id)
		if err != nil {
			return nil, err
		}
		if !planProposalOpen(st) {
			return nil, planRunErr(fmt.Sprintf("%s is %s - approved by someone else", id, st))
		}
		data[id], qty[id] = d, planLineQty(st, d)
		if run == "" {
			run = str(d, "run_id")
		}
	}
	locs, err := loadRequestLocations(schema)
	if err != nil {
		return nil, err
	}
	bySource, requestNo, docs := map[string]string{}, map[string]string{}, []string{}
	rows, err := tx.Query(fmt.Sprintf(`SELECT id, COALESCE(data->>'from_warehouse', ''), COALESCE(data->>'request_no', ''),
		       COALESCE(data->>'source_proposal_ids', '')
		  FROM %s.documents
		 WHERE doctype = 'TransferOrder' AND deleted_at IS NULL AND status NOT IN ('Cancelled', 'Rejected')
		   AND string_to_array(COALESCE(data->>'source_proposal_ids', ''), ',') && $1::text[]`, schema), pq.Array(ids))
	if err != nil {
		return nil, err
	}
	adopted := map[string]bool{}
	for rows.Next() {
		var id, from, req, src string
		if rows.Scan(&id, &from, &req, &src) != nil {
			continue
		}
		from = locs.canon(from)
		for _, pid := range strings.Split(src, ",") {
			if _, mine := data[pid]; mine && locs.canon(str(data[pid], "from_location")) == from {
				adopted[pid] = true
				bySource[pid], requestNo[pid] = id, firstNonEmpty(req, id)
			}
		}
		docs = append(docs, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var fresh []string
	var lines []StockRequestLineIn
	bySender := map[string][]string{}
	for _, id := range ids {
		if !adopted[id] {
			from := str(data[id], "from_location")
			fresh = append(fresh, id)
			lines = append(lines, StockRequestLineIn{SKU: str(data[id], "sku"), Qty: qty[id], From: from})
			bySender[from] = append(bySender[from], id)
		}
	}
	if len(fresh) > 0 {
		text := "Planning run " + run + ": " + strings.Join(fresh, ", ")
		if note != "" {
			text = note + " - " + text
		}
		// Planning acts for the whole network: the route's permission is the
		// gate, not the approver's own location.
		sr, err := CreateStockRequest(tenantID, userID, role, "", StockRequestInput{
			Location: loc, Reason: "Replenishment", Note: text, Origin: PlanningProposalSource, Lines: lines,
			SourceIDs: bySender})
		if err != nil {
			return nil, err
		}
		if len(sr.Unplaced) > 0 {
			return nil, planRunErr(fmt.Sprintf("%d line(s) found no source - review them again", len(sr.Unplaced)))
		}
		made := map[string]string{}
		for _, t := range sr.Transfers {
			made[locs.canon(t.From)] = t.ID
			docs = append(docs, t.ID)
		}
		for _, id := range fresh {
			bySource[id] = firstNonEmpty(made[locs.canon(str(data[id], "from_location"))], sr.RequestNo)
			requestNo[id] = sr.RequestNo
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, id := range ids {
		patch, _ := json.Marshal(map[string]interface{}{
			"approved_qty": qty[id], "target_doctype": "TransferOrder", "target_id": bySource[id],
			"request_no": requestNo[id], "decided_by": userID, "decided_at": now, "reason": strings.TrimSpace(note)})
		if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET status = $1, data = data || $2::jsonb, updated_at = CURRENT_TIMESTAMP
			 WHERE id = $3 AND doctype = 'SupplyProposal'`, schema), ProposalConverted, patch, id); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return docs, nil
}

// ListPlanningProposals lists the run's lines, newest first. A converted line
// whose PO or transfer has closed shows as Done; status "Done" lists only those,
// and "Open" lists the lines still to decide (Proposed and Reviewed).
func ListPlanningProposals(tenantID, location, status string) ([]PlanningProposal, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	want, open := status, false
	switch status {
	case "Done":
		want = ProposalConverted
	case "Open":
		want, open = "", true
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT p.id, COALESCE(p.status, ''), p.data, COALESCE(t.status, '')
		  FROM %[1]s.documents p
		  LEFT JOIN %[1]s.documents t ON t.id = p.data->>'target_id' AND t.doctype = p.data->>'target_doctype' AND t.deleted_at IS NULL
		 WHERE p.doctype = 'SupplyProposal' AND p.deleted_at IS NULL AND p.data->>'source' = $3
		   AND ($1 = '' OR p.data->>'location' = $1) AND ($2 = '' OR p.status = $2)
		   AND (NOT $4 OR p.status IN ($5, $6))
		 ORDER BY (p.data->>'urgent' = 'true') DESC, p.updated_at DESC, p.id LIMIT 1000`, schema),
		location, want, PlanningProposalSource, open, ProposalOpen, ProposalReviewed)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PlanningProposal{}
	for rows.Next() {
		var id, st, tst string
		var raw []byte
		if err := rows.Scan(&id, &st, &raw, &tst); err != nil {
			return nil, err
		}
		d := map[string]interface{}{}
		_ = json.Unmarshal(raw, &d)
		p := planningProposalFrom(id, st, d)
		p.TargetStatus = tst
		p.Done = st == ProposalConverted && planningDoneStatuses[tst]
		if status == "Done" && !p.Done {
			continue
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func planningProposalFrom(id, st string, d map[string]interface{}) PlanningProposal {
	trace, _ := d["trace"].(map[string]interface{})
	urgent, _ := d["urgent"].(bool)
	return PlanningProposal{SupplyProposal: proposalFromData(id, st, d), RunID: str(d, "run_id"),
		ReasonCode: str(d, "reason_code"), Urgent: urgent, Value: round2(planLineQty(st, d) * numFromInterface(d["unit_cost"])),
		UnitCost: numFromInterface(d["unit_cost"]), Vendor: str(d, "vendor"), Pinned: str(d, "pinned") == "Yes",
		ExcludeUntil: str(d, "exclude_until"), OverrideReason: str(d, "override_reason"),
		LatestQty: numFromInterface(d["latest_qty"]), Trace: trace}
}
