package engines

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"wholeops_erp/db"

	"github.com/lib/pq"
)

// Item 496.7 (ask 496, smarter ERP phase 2; docs/product/smarter-erp-plan-2026-12-09.md):
// "what needs me today" in the task inbox (D3: new queues in the existing
// inbox, not a new page). Each queue is one row - how many, the oldest, a few
// names - that opens the screen which acts on it:
//   - GRNs received more than a day ago and still not posted;
//   - a top seller out at a store while another store holds it;
//   - POs past their expected delivery date;
//   - bank lines still unmatched a day after their date (auto-posting has
//     had its turn); client-wide, so only for a viewer of every store;
//   - tills not closed by the start of today;
//   - stock below zero.
//
// The facts are read for the whole client at most once every five minutes
// (the inbox and Home's "My work" open often); each viewer then sees only the
// queues their role may read, and only their own stores' rows.

// TodayScope is which queues the viewer's role may read; the HTTP layer fills
// it with the same read checks as the screens the rows open.
type TodayScope struct {
	GRN, Putaway, Planning, PO, Bank, Till bool
}

func (s TodayScope) any() bool {
	return s.GRN || s.Putaway || s.Planning || s.PO || s.Bank || s.Till
}

type todayFact struct {
	Queue, Store, Ref string
	Since             time.Time
}

type todayQueue struct {
	key, title, view, next string
	overdue                bool // waiting is itself late (a day, a due date, last night)
	clientWide             bool // no store: shown only to a viewer of every store
	need                   func(TodayScope) bool
	read                   func(tenantID, schema string) ([]todayFact, error)
}

var todayQueues = []todayQueue{
	{key: "grn_waiting", title: "GRNs waiting over a day", view: "grn", next: "Verify, price and post them", overdue: true,
		need: func(s TodayScope) bool { return s.GRN }, read: todayGRNsWaiting},
	{key: "putaway", title: "Put-away waiting", view: "putaway", next: "Put the stock in its bins",
		need: func(s TodayScope) bool { return s.Putaway }, read: todayPutawayWaiting},
	{key: "top_seller_out", title: "Top sellers out where another store has them", view: "inventory-planning:proposals", next: "Raise a transfer",
		need: func(s TodayScope) bool { return s.Planning }, read: todayTopSellersOut},
	{key: "po_late", title: "POs past their expected date", view: "purchase-orders", next: "Chase the vendor or move the date", overdue: true,
		need: func(s TodayScope) bool { return s.PO }, read: todayPOsLate},
	{key: "bank_unmatched", title: "Bank lines still unmatched", view: "bank-reconciliation", next: "Match or explain them", overdue: true, clientWide: true,
		need: func(s TodayScope) bool { return s.Bank }, read: todayBankUnmatched},
	{key: "till_open", title: "Tills not closed last night", view: "pos", next: "Close the till or take it over", overdue: true,
		need: func(s TodayScope) bool { return s.Till }, read: todayTillsOpen},
	{key: "stock_negative", title: "Stock below zero", view: "inventory-planning:readiness", next: "Find the missing receipt or count it", overdue: true,
		need: func(s TodayScope) bool { return s.Planning }, read: todayStockNegative},
}

const (
	todayCacheTTL   = 5 * time.Minute
	todayTopSellers = 20 // a store's top sellers by 30-day quantity
	todayRefs       = 3  // names shown on a row
)

type todayCacheEntry struct {
	at    time.Time
	facts []todayFact
	errs  map[string]string
}

var todayCache = struct {
	sync.Mutex
	m map[string]todayCacheEntry
}{m: map[string]todayCacheEntry{}}

// Item 496.11: the same counts as a report, "Needs attention today", one row
// per queue and store, for the Owner's day dashboard and its morning email.
// A report has no role of its own, so it lists every queue; who may run it
// is the report's own permission, and the store cut is the report's.
func init() {
	RegisterReport(ReportDefinition{ID: "needs-attention-today", Label: "Needs attention today", Category: "BI",
		Params: []ReportParam{{Key: "location", Label: "Store", Type: "text"}},
		Columns: []ReportColumn{{Key: "queue", Label: "What"}, {Key: "store", Label: "Store"}, {Key: "count", Label: "How many", Total: true},
			{Key: "oldest", Label: "Waiting since"}, {Key: "examples", Label: "For example"}, {Key: "next_step", Label: "Next step"}},
		StoreKey: "store",
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			return NeedsAttentionToday(tenantID, params["location"])
		}})
}

// NeedsAttentionToday counts each Today queue per store (store "" for all).
func NeedsAttentionToday(tenantID, store string) ([]map[string]interface{}, error) {
	facts, _, err := todayFactsFor(tenantID)
	if err != nil {
		return nil, err
	}
	store = strings.TrimSpace(store)
	type key struct{ queue, store string }
	grouped := map[key][]todayFact{}
	for _, f := range facts {
		if store != "" && !strings.EqualFold(f.Store, store) {
			continue
		}
		k := key{f.Queue, f.Store}
		grouped[k] = append(grouped[k], f)
	}
	out := []map[string]interface{}{}
	for _, q := range todayQueues {
		var keys []key
		for k := range grouped {
			if k.queue == q.key {
				keys = append(keys, k)
			}
		}
		sort.Slice(keys, func(i, j int) bool { return keys[i].store < keys[j].store })
		for _, k := range keys {
			fs := grouped[k]
			sort.Slice(fs, func(i, j int) bool { return fs[i].Since.Before(fs[j].Since) })
			refs := make([]string, 0, todayRefs)
			for i := 0; i < len(fs) && i < todayRefs; i++ {
				refs = append(refs, fs[i].Ref)
			}
			oldest := ""
			if q.overdue {
				oldest = fs[0].Since.Format("2006-01-02")
			}
			out = append(out, map[string]interface{}{"queue": q.title, "store": k.store, "count": len(fs), "oldest": oldest,
				"examples": strings.Join(refs, ", "), "next_step": q.next})
		}
	}
	return out, nil
}

// todayFactsFor reads every queue's facts for the client, or the copy read in
// the last five minutes. A queue that cannot be read is named in errs.
func todayFactsFor(tenantID string) ([]todayFact, map[string]string, error) {
	todayCache.Lock()
	if e, ok := todayCache.m[tenantID]; ok && time.Since(e.at) < todayCacheTTL {
		todayCache.Unlock()
		return e.facts, e.errs, nil
	}
	todayCache.Unlock()
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, nil, err
	}
	var facts []todayFact
	errs := map[string]string{}
	for _, q := range todayQueues {
		got, err := q.read(tenantID, schema)
		if err != nil {
			errs[q.key] = err.Error()
			continue
		}
		facts = append(facts, got...)
	}
	todayCache.Lock()
	todayCache.m[tenantID] = todayCacheEntry{at: time.Now(), facts: facts, errs: errs}
	todayCache.Unlock()
	return facts, errs, nil
}

// forgetTodayFacts drops the client's cached facts (tests, and a screen that
// has just cleared a queue may call it).
func forgetTodayFacts(tenantID string) {
	todayCache.Lock()
	delete(todayCache.m, tenantID)
	todayCache.Unlock()
}

// TodayInboxItems is the viewer's "needs me today" rows: one per queue with
// work in it that their role may read, counting only their stores' rows.
func TodayInboxItems(tenantID string, scope TodayScope, access StoreAccess) ([]TaskInboxItem, map[string]string, error) {
	if !scope.any() {
		return nil, nil, nil
	}
	facts, errs, err := todayFactsFor(tenantID)
	if err != nil {
		return nil, nil, err
	}
	byQueue := map[string][]todayFact{}
	for _, f := range facts {
		byQueue[f.Queue] = append(byQueue[f.Queue], f)
	}
	var items []TaskInboxItem
	outErrs := map[string]string{}
	for _, q := range todayQueues {
		if !q.need(scope) {
			continue
		}
		if e, bad := errs[q.key]; bad {
			outErrs["today_"+q.key] = e
			continue
		}
		var mine []todayFact
		for _, f := range byQueue[q.key] {
			if q.clientWide || f.Store == "" {
				if access.All {
					mine = append(mine, f)
				}
			} else if access.All || access.Allows(f.Store) {
				mine = append(mine, f)
			}
		}
		if len(mine) == 0 {
			continue
		}
		sort.SliceStable(mine, func(i, j int) bool { return mine[i].Since.Before(mine[j].Since) })
		var refs []string
		seen := map[string]bool{}
		for _, f := range mine {
			if len(refs) == todayRefs {
				break
			}
			if !seen[f.Ref] {
				seen[f.Ref] = true
				refs = append(refs, f.Ref)
			}
		}
		reason := strings.Join(refs, ", ")
		if n := len(mine) - len(refs); n > 0 {
			reason += fmt.Sprintf(" +%d more", n)
		}
		items = append(items, TaskInboxItem{Source: "Today", Title: fmt.Sprintf("%s: %d", q.title, len(mine)), Reason: reason,
			View: q.view, Queue: q.key, WaitingSince: mine[0].Since, Overdue: q.overdue, Count: len(mine), NextStep: q.next})
	}
	return items, outErrs, nil
}

func todayRows(query string, args ...interface{}) ([][4]string, error) {
	rows, err := db.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][4]string
	for rows.Next() {
		var r [4]string
		if err := rows.Scan(&r[0], &r[1], &r[2], &r[3]); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// todaySince reads a timestamp or a YYYY-MM-DD date; unreadable is now.
func todaySince(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999-07", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	if len(s) >= 10 {
		if t, err := time.Parse("2006-01-02", s[:10]); err == nil {
			return t
		}
	}
	return time.Now()
}

func todayFactsOf(queue string, rows [][4]string, ref func(r [4]string) string) []todayFact {
	out := make([]todayFact, 0, len(rows))
	for _, r := range rows {
		out = append(out, todayFact{Queue: queue, Store: strings.TrimSpace(r[1]), Ref: ref(r), Since: todaySince(r[2])})
	}
	return out
}

// GRNs in the steps flow received more than a day ago and not yet posted.
func todayGRNsWaiting(_ string, schema string) ([]todayFact, error) {
	rows, err := todayRows(fmt.Sprintf(`
		SELECT COALESCE(NULLIF(data->>'code', ''), NULLIF(data->>'grn_no', ''), id), COALESCE(data->>'location', ''),
		       to_char(created_at, 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), COALESCE(data->>'grn_step', '')
		  FROM %s.documents
		 WHERE doctype = 'GRN' AND deleted_at IS NULL AND data->>'flow' = 'steps'
		   AND COALESCE(NULLIF(data->>'grn_step', ''), 'Received') IN ('Received', 'Verified', 'Priced')
		   AND COALESCE(status, '') NOT IN ('Cancelled', 'Rejected')
		   AND created_at < now() - interval '1 day'
		 ORDER BY created_at
		 LIMIT 2000`, schema))
	if err != nil {
		return nil, err
	}
	return todayFactsOf("grn_waiting", rows, func(r [4]string) string { return r[0] }), nil
}

// A store's top sellers (30-day quantity) it has none of, while another
// store has some available.
func todayTopSellersOut(tenantID, schema string) ([]todayFact, error) {
	vel, err := SalesVelocityAllLocations(tenantID, 30)
	if err != nil {
		return nil, err
	}
	type cand struct{ loc, sku string }
	var cands []cand
	skuSet := map[string]bool{}
	for loc, bySKU := range vel {
		type sv struct {
			sku string
			v   float64
		}
		var list []sv
		for sku, v := range bySKU {
			if v > 0 {
				list = append(list, sv{sku, v})
			}
		}
		sort.Slice(list, func(i, j int) bool {
			return list[i].v > list[j].v || (list[i].v == list[j].v && list[i].sku < list[j].sku)
		})
		for i := 0; i < len(list) && i < todayTopSellers; i++ {
			cands = append(cands, cand{loc, list[i].sku})
			skuSet[list[i].sku] = true
		}
	}
	if len(cands) == 0 {
		return nil, nil
	}
	skus := make([]string, 0, len(skuSet))
	for s := range skuSet {
		skus = append(skus, s)
	}
	rows, err := todayRows(fmt.Sprintf(`SELECT sku, location_code, available::text, '' FROM %s.inventory_availability WHERE sku = ANY($1)`, schema), pq.Array(skus))
	if err != nil {
		return nil, err
	}
	avail := map[string]map[string]float64{}
	for _, r := range rows {
		if avail[r[0]] == nil {
			avail[r[0]] = map[string]float64{}
		}
		avail[r[0]][r[1]] = unusualNum(r[2])
	}
	now := time.Now()
	var out []todayFact
	for _, c := range cands {
		if avail[c.sku][c.loc] > 0 {
			continue
		}
		holder, most := "", 0.0
		for loc, a := range avail[c.sku] {
			if loc != c.loc && (a > most || (a == most && a > 0 && loc < holder)) {
				holder, most = loc, a
			}
		}
		if holder != "" {
			out = append(out, todayFact{Queue: "top_seller_out", Store: c.loc, Ref: fmt.Sprintf("%s at %s (%s has %s)", c.sku, c.loc, holder, unusualQtyText(most)), Since: now})
		}
	}
	return out, nil
}

// Issued POs whose expected delivery date has passed.
func todayPOsLate(_ string, schema string) ([]todayFact, error) {
	rows, err := todayRows(fmt.Sprintf(`
		SELECT COALESCE(NULLIF(data->>'po_number', ''), NULLIF(data->>'code', ''), id),
		       COALESCE(NULLIF(data->>'target_warehouse', ''), data->>'location', ''), left(data->>'expected_delivery_date', 10), ''
		  FROM %s.documents
		 WHERE doctype = 'PurchaseOrder' AND deleted_at IS NULL AND status IN ('Approved', 'Partially Received')
		   AND COALESCE(data->>'expected_delivery_date', '') ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}'
		   AND left(data->>'expected_delivery_date', 10) < to_char(public.erp_today(), 'YYYY-MM-DD')
		 ORDER BY 3
		 LIMIT 2000`, schema))
	if err != nil {
		return nil, err
	}
	return todayFactsOf("po_late", rows, func(r [4]string) string { return r[0] }), nil
}

// Bank lines still unmatched (or in exception) a day after their date.
func todayBankUnmatched(_ string, schema string) ([]todayFact, error) {
	rows, err := todayRows(fmt.Sprintf(`
		SELECT COALESCE(NULLIF(data->>'bank_account', ''), 'bank'), '', left(data->>'txn_date', 10), COALESCE(data->>'amount', '')
		  FROM %s.documents
		 WHERE doctype = 'BankStatementLine' AND deleted_at IS NULL
		   AND COALESCE(NULLIF(data->>'match_status', ''), 'Unmatched') IN ('Unmatched', 'Exception')
		   AND COALESCE(data->>'txn_date', '') ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}'
		   AND left(data->>'txn_date', 10) < to_char(public.erp_today() - 1, 'YYYY-MM-DD')
		 ORDER BY 3
		 LIMIT 2000`, schema))
	if err != nil {
		return nil, err
	}
	return todayFactsOf("bank_unmatched", rows, func(r [4]string) string { return r[0] }), nil
}

// Till sessions opened before today that are still open.
func todayTillsOpen(_ string, schema string) ([]todayFact, error) {
	rows, err := todayRows(fmt.Sprintf(`
		SELECT COALESCE(NULLIF(data->>'cashier', ''), created_by, ''), COALESCE(data->>'location', ''),
		       to_char(created_at, 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), ''
		  FROM %s.documents
		 WHERE doctype = 'POSSession' AND deleted_at IS NULL AND status IN ('Open', 'Draft', 'Pending Approval')
		   AND created_at < public.erp_day_start(public.erp_today())
		 ORDER BY created_at
		 LIMIT 2000`, schema))
	if err != nil {
		return nil, err
	}
	return todayFactsOf("till_open", rows, func(r [4]string) string {
		if r[1] == "" {
			return r[0]
		}
		return r[1] + " (" + r[0] + ")"
	}), nil
}

// Stock on hand not yet in a bin, where the store keeps bins - the list the
// Putaway screen shows (putawayWaitingLines). It has no date of its own.
func todayPutawayWaiting(_ string, schema string) ([]todayFact, error) {
	lines, err := putawayWaitingLines(schema, "")
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := make([]todayFact, 0, len(lines))
	for _, l := range lines {
		out = append(out, todayFact{Queue: "putaway", Store: strings.TrimSpace(l.Location), Ref: fmt.Sprintf("%s (%g)", l.Sku, l.Waiting), Since: now})
	}
	return out, nil
}

// Stock on hand below zero, by store and item.
func todayStockNegative(_ string, schema string) ([]todayFact, error) {
	rows, err := todayRows(fmt.Sprintf(`
		SELECT sku, location_code, to_char(updated_at, 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), on_hand::text
		  FROM %s.inventory_availability
		 WHERE on_hand < 0
		 ORDER BY updated_at
		 LIMIT 2000`, schema))
	if err != nil {
		return nil, err
	}
	return todayFactsOf("stock_negative", rows, func(r [4]string) string { return r[0] + " at " + r[1] + " (" + r[3] + ")" }), nil
}

// approvalRowOverdue: an approval waiting past the escalation hours
// (approvals.escalation_hours, 48 as shipped - "approvals waiting more than
// 2 days"), as ListPendingApprovals already marks it under "_approval".
func approvalRowOverdue(doc map[string]interface{}) bool {
	meta, _ := doc["_approval"].(map[string]interface{})
	due, _ := meta["due"].(string)
	return due == "overdue"
}
