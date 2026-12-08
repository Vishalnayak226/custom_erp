package engines

// Item 323.27 (ask 331): the open-to-buy gate on the planning run's purchases.
//
// An open-to-buy budget is an Approved Budget with an item category, and
// optionally a legal entity (blank = every entity), for its own period -
// usually a month. What is already committed is every purchase order raised
// in that period (Draft included, Cancelled and Rejected not) for items of
// that category at a location of that entity, less any part of a line closed
// as not coming.
//
// The run's open purchase lines are ranked by service: urgent first, then
// customer order, display floor and forecast, then the fewest days of cover.
// The Open-to-buy report walks them in that order against what is left; once
// a line does not fit, it and every line after it in that budget is cut.
// Approval uses the same walk: a cut line needs the buyer role
// (planning.otb_approver_role; blank = an administrator), whatever else is
// approved with it. A line with no budget for its category and period is not
// gated.

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"wholeops_erp/db"
)

const (
	PlanningOTBApproverSetting = "planning.otb_approver_role"
	otbCut                     = "Cut - a buyer approves"
	otbWithin                  = "Within budget"
)

func init() {
	RegisterSetting(SettingDefinition{Key: PlanningOTBApproverSetting, Module: "Inventory", Label: "Open-to-buy: buyer role",
		Type: SettingTypeString, Default: "", Description: "Approves a planned buy over its budget. Blank: administrators."})
}

// otbBudget is one open-to-buy budget and what is committed against it.
type otbBudget struct {
	Code, Entity, Category, From, To string
	Amount, Committed                float64
}

func (b *otbBudget) period() string { return b.From + " to " + b.To }

// otbBook is every open-to-buy budget, with the POs already counted.
type otbBook struct {
	budgets []*otbBudget
	locs    requestLocations
	cats    map[string]string
}

// loadOTBBook reads the budgets and adds up the POs of their periods. skus are
// items whose category the caller will ask for (the lines to be gated).
func loadOTBBook(schema string, skus []string) (*otbBook, error) {
	locs, err := loadRequestLocations(schema)
	if err != nil {
		return nil, err
	}
	g := &otbBook{locs: locs, cats: map[string]string{}}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT COALESCE(NULLIF(data->>'code', ''), id), COALESCE(data->>'legal_entity', ''), TRIM(data->>'item_category'),
		       left(data->>'period_start', 10), left(data->>'period_end', 10),
		       COALESCE(NULLIF(data->>'planned_amount', '')::numeric, 0)::float8
		  FROM %s.documents
		 WHERE doctype = 'Budget' AND status = 'Approved' AND deleted_at IS NULL
		   AND COALESCE(TRIM(data->>'item_category'), '') <> ''
		   AND COALESCE(data->>'period_start', '') ~ '^\d{4}-\d{2}-\d{2}' AND COALESCE(data->>'period_end', '') ~ '^\d{4}-\d{2}-\d{2}'
		 ORDER BY 4, 1`, schema))
	if err != nil {
		return nil, err
	}
	from, to := "", ""
	for rows.Next() {
		b := &otbBudget{}
		if err := rows.Scan(&b.Code, &b.Entity, &b.Category, &b.From, &b.To, &b.Amount); err != nil {
			rows.Close()
			return nil, err
		}
		g.budgets = append(g.budgets, b)
		if from == "" || b.From < from {
			from = b.From
		}
		if b.To > to {
			to = b.To
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(g.budgets) == 0 {
		return g, err
	}

	type poLine struct {
		day, loc, sku string
		value         float64
	}
	var lines []poLine
	prows, err := db.DB.Query(fmt.Sprintf(`
		SELECT public.erp_local_date(created_at)::text, COALESCE(NULLIF(data->>'target_warehouse', ''), data->>'location', ''),
		       COALESCE(data->>'items', '')
		  FROM %s.documents
		 WHERE doctype = 'PurchaseOrder' AND deleted_at IS NULL AND COALESCE(status, '') NOT IN ('Cancelled', 'Rejected')
		   AND public.erp_local_date(created_at) BETWEEN $1::date AND $2::date`, schema), from, to)
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, s := range skus {
		want[s] = true
	}
	for prows.Next() {
		var day, loc, raw string
		if prows.Scan(&day, &loc, &raw) != nil || raw == "" {
			continue
		}
		var items []poItemLine
		if json.Unmarshal([]byte(raw), &items) != nil {
			continue
		}
		for _, it := range items {
			if it.Sku == "" || it.Qty <= 0 {
				continue
			}
			net := it.Rate * float64(it.Qty) // the line's value, less the part closed as not coming
			if it.NetValue != nil {
				net = *it.NetValue
			}
			v := net * math.Max(float64(it.Qty)-it.ClosedQty, 0) / float64(it.Qty)
			lines = append(lines, poLine{day, loc, it.Sku, v})
			want[it.Sku] = true
		}
	}
	prows.Close()
	if err := prows.Err(); err != nil {
		return nil, err
	}
	all := make([]string, 0, len(want))
	for s := range want {
		all = append(all, s)
	}
	g.cats = itemCategories(schema, all)
	for _, l := range lines {
		if b := g.budgetFor(l.loc, l.sku, l.day); b != nil {
			b.Committed += l.value
		}
	}
	return g, nil
}

// budgetFor is the budget an item at a location falls under on a day: one for
// the location's entity before one for every entity.
func (g *otbBook) budgetFor(loc, sku, day string) *otbBudget {
	cat := g.cats[sku]
	if cat == "" || len(g.budgets) == 0 {
		return nil
	}
	entity := ""
	if l := g.locs.get(loc); l != nil {
		entity = l.LegalEntity
	}
	var shared *otbBudget
	for _, b := range g.budgets {
		if !strings.EqualFold(b.Category, cat) || day < b.From || day > b.To {
			continue
		}
		if b.Entity != "" && entity != "" && strings.EqualFold(b.Entity, entity) {
			return b
		}
		if b.Entity == "" && shared == nil {
			shared = b
		}
	}
	return shared
}

// otbLine is one open planning purchase, as the gate ranks it.
type otbLine struct {
	ID, Sku, Location, Reason string
	Urgent                    bool
	Value, Cover              float64
}

// otbTier is the service tier of a reason code: customer order, display
// floor, then everything else.
func otbTier(reason string) int {
	switch {
	case strings.HasPrefix(reason, planReasonOrders):
		return planTierOrders
	case strings.HasPrefix(reason, planReasonFloor):
		return planTierFloor
	}
	return planTierTarget
}

// sortOTB puts the lines in service order.
func sortOTB(lines []otbLine) {
	sort.SliceStable(lines, func(i, j int) bool {
		a, b := lines[i], lines[j]
		if a.Urgent != b.Urgent {
			return a.Urgent
		}
		if ta, tb := otbTier(a.Reason), otbTier(b.Reason); ta != tb {
			return ta < tb
		}
		if a.Cover != b.Cover {
			return a.Cover < b.Cover
		}
		if a.Value != b.Value {
			return a.Value < b.Value
		}
		return a.ID < b.ID
	})
}

func otbLineFrom(id, st string, d map[string]interface{}) otbLine {
	urgent, _ := d["urgent"].(bool)
	cover := math.Inf(1)
	if r := numFromInterface(d["daily_velocity"]); r > 0 {
		cover = numFromInterface(d["available"]) / r
	}
	return otbLine{ID: id, Sku: str(d, "sku"), Location: str(d, "location"), Reason: str(d, "reason_code"), Urgent: urgent,
		Value: planLineQty(st, d) * numFromInterface(d["unit_cost"]), Cover: cover}
}

// otbPlan is the one walk the report and approval share: every open planning
// purchase in service order against what is left of its budget. Once a line
// does not fit, it and every line after it under that budget are cut, so a
// lower line never takes money a higher one is waiting for.
type otbPlan struct {
	book     *otbBook
	today    string
	approver string
	under    map[*otbBudget][]otbLine
	budget   map[string]*otbBudget // line id -> its budget
	cut      map[string]bool       // line id -> cut
	leftAt   map[string]float64    // line id -> left after it
	left     map[*otbBudget]float64
}

func planOTB(tenantID, schema string) (*otbPlan, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id, COALESCE(status, ''), data FROM %s.documents
		 WHERE doctype = 'SupplyProposal' AND deleted_at IS NULL AND data->>'source' = $1 AND data->>'action' = $2
		   AND status IN ($3, $4)`, schema), PlanningProposalSource, ProposalPurchase, ProposalOpen, ProposalReviewed)
	if err != nil {
		return nil, err
	}
	var lines []otbLine
	var skus []string
	for rows.Next() {
		var id, st string
		var raw []byte
		if rows.Scan(&id, &st, &raw) != nil {
			continue
		}
		d := map[string]interface{}{}
		_ = json.Unmarshal(raw, &d)
		ln := otbLineFrom(id, st, d)
		lines = append(lines, ln)
		skus = append(skus, ln.Sku)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	book, err := loadOTBBook(schema, skus)
	if err != nil {
		return nil, err
	}
	p := &otbPlan{book: book, today: BusinessToday(), approver: strings.TrimSpace(GetSettingString(tenantID, PlanningOTBApproverSetting)),
		under: map[*otbBudget][]otbLine{}, budget: map[string]*otbBudget{}, cut: map[string]bool{},
		leftAt: map[string]float64{}, left: map[*otbBudget]float64{}}
	sortOTB(lines)
	for _, ln := range lines {
		if b := book.budgetFor(ln.Location, ln.Sku, p.today); b != nil {
			p.under[b] = append(p.under[b], ln)
			p.budget[ln.ID] = b
		}
	}
	for _, b := range book.budgets {
		left, cut := b.Amount-b.Committed, false
		for _, ln := range p.under[b] {
			if cut || ln.Value > left+0.005 {
				cut = true
				p.cut[ln.ID] = true
			} else {
				left -= ln.Value
			}
			p.leftAt[ln.ID] = left
		}
		p.left[b] = left
	}
	return p, nil
}

// check refuses a cut line unless the approver is the buyer.
func (p *otbPlan) check(role, id string) error {
	if !p.cut[id] || HasFullAccess(role) || (p.approver != "" && strings.EqualFold(strings.TrimSpace(role), p.approver)) {
		return nil
	}
	b := p.budget[id]
	return planRunErr(fmt.Sprintf("over the %s open-to-buy (%.2f left) - %s approves it", b.Category, math.Max(p.left[b], 0),
		firstNonEmpty(p.approver, "an administrator")))
}

// OpenToBuyRow is a budget, or one open purchase line under it.
type OpenToBuyRow struct {
	Location  string  `json:"location"`
	Entity    string  `json:"entity"`
	Category  string  `json:"category"`
	Period    string  `json:"period"`
	Level     string  `json:"level"` // Budget, Line
	Rank      int     `json:"rank,omitempty"`
	Sku       string  `json:"sku"`
	Reason    string  `json:"reason"`
	Value     float64 `json:"value"`
	Budget    float64 `json:"budget"`
	Committed float64 `json:"committed"`
	Left      float64 `json:"left"`
	Outcome   string  `json:"outcome"`
}

// OpenToBuy is the report: every budget covering today, its committed POs,
// and the open planning purchases under it in service order with what is cut.
func OpenToBuy(tenantID string) ([]OpenToBuyRow, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	p, err := planOTB(tenantID, schema)
	if err != nil {
		return nil, err
	}
	out := []OpenToBuyRow{}
	for _, b := range p.book.budgets {
		if p.today < b.From || p.today > b.To {
			continue
		}
		entity := firstNonEmpty(b.Entity, "All")
		lines := p.under[b]
		cutN, cutValue := 0, 0.0
		body := make([]OpenToBuyRow, 0, len(lines))
		for i, ln := range lines {
			r := OpenToBuyRow{Location: ln.Location, Entity: entity, Category: b.Category, Period: b.period(), Level: "Line",
				Rank: i + 1, Sku: ln.Sku, Reason: ln.Reason, Value: round2(ln.Value), Left: round2(p.leftAt[ln.ID]), Outcome: otbWithin}
			if p.cut[ln.ID] {
				r.Outcome = otbCut
				cutN++
				cutValue += ln.Value
			}
			body = append(body, r)
		}
		out = append(out, OpenToBuyRow{Entity: entity, Category: b.Category, Period: b.period(), Level: "Budget", Sku: b.Code,
			Budget: round2(b.Amount), Committed: round2(b.Committed), Left: round2(p.left[b]),
			Outcome: fmt.Sprintf("%d lines, %d cut (%.2f)", len(lines), cutN, cutValue)})
		out = append(out, body...)
	}
	return out, nil
}

func init() {
	RegisterReport(ReportDefinition{
		ID: "open-to-buy", Label: "Open-to-buy", Category: "Procurement",
		Columns: []ReportColumn{
			{Key: "location", Label: "Location"},
			{Key: "entity", Label: "Legal entity"},
			{Key: "category", Label: "Category"},
			{Key: "period", Label: "Period"},
			{Key: "level", Label: "Level"},
			{Key: "rank", Label: "Rank"},
			{Key: "sku", Label: "Item or budget"},
			{Key: "reason", Label: "Reason"},
			{Key: "value", Label: "Value"},
			{Key: "budget", Label: "Budget"},
			{Key: "committed", Label: "On POs"},
			{Key: "left", Label: "Left"},
			{Key: "outcome", Label: "Outcome"},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			rows, err := OpenToBuy(tenantID)
			if err != nil {
				return nil, err
			}
			return structsToRows(rows)
		},
	})
}
