package engines

import (
	"database/sql"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"

	"github.com/lib/pq"

	"wholeops_erp/db"
)

// Item 496.10 (ask 496, smarter ERP phase 4): sell smarter at the till.
//
// Often bought together: pairs of items on the same paid bills of the last
// 90 days, counted per store group (a store's cluster, else the store alone,
// as Planning groups them). A pair on fewer than three bills is chance and is
// dropped; each item keeps its three most frequent partners. The counts are
// worked out once a business day, in the background on the first scan of the
// day, so a scan never waits for them; until they are ready the till shows
// none.
//
// Know the customer: the till's customer context (Stage 73.3.2) already lists
// the recent bills; this adds their item names and the category the customer
// bought most in the last year (tillCustomerTaste).
//
// Both answer only while the till-suggestions switch (pos.suggestions) is on.

const (
	posPairsDays     = 90
	posPairsMinBills = 3
	posPairsTop      = 3
	posRecentItems   = 3 // item names shown on a bill
)

// PairChip is one item to offer beside the one scanned.
type PairChip struct {
	SKU   string `json:"sku"`
	Name  string `json:"name,omitempty"`
	Bills int    `json:"bills"` // paid bills that had both
}

type posPairSet struct {
	day     string
	groupOf map[string]string     // upper-case store id or code -> group
	pairs   map[string][]PairChip // group + "\x00" + sku -> partners, most bills first
}

var posPairsCache = struct {
	sync.Mutex
	byTenant map[string]*posPairSet
	running  map[string]bool
}{byTenant: map[string]*posPairSet{}, running: map[string]bool{}}

// BoughtTogether returns up to three items often bought with sku in store's
// group. It never waits: on the first ask of a business day it starts the
// day's count and answers from the last one (none the very first time).
func BoughtTogether(tenantID, store, sku string) []PairChip {
	if !GetSettingBool(tenantID, SettingPOSSuggest) || strings.TrimSpace(sku) == "" {
		return []PairChip{}
	}
	set := posPairsFor(tenantID, true)
	return set.lookup(store, sku)
}

func (s *posPairSet) lookup(store, sku string) []PairChip {
	if s == nil {
		return []PairChip{}
	}
	store = strings.ToUpper(strings.TrimSpace(store))
	group, ok := s.groupOf[store]
	if !ok {
		group = "LOC:" + store
	}
	out := s.pairs[group+"\x00"+strings.TrimSpace(sku)]
	if out == nil {
		return []PairChip{}
	}
	return out
}

// posPairsFor returns the tenant's counts, starting today's in the background
// when they are older than today (background false counts now, for tests).
func posPairsFor(tenantID string, background bool) *posPairSet {
	today := BusinessToday()
	posPairsCache.Lock()
	cur := posPairsCache.byTenant[tenantID]
	if (cur != nil && cur.day == today) || posPairsCache.running[tenantID] {
		posPairsCache.Unlock()
		return cur
	}
	posPairsCache.running[tenantID] = true
	posPairsCache.Unlock()
	count := func() *posPairSet {
		fresh, err := countPOSPairs(tenantID)
		if err != nil {
			// No chips today rather than a count on every scan; tomorrow tries again.
			log.Printf("[496.10] bought-together count for %s: %v", tenantID, err)
			fresh = &posPairSet{groupOf: map[string]string{}, pairs: map[string][]PairChip{}}
		}
		fresh.day = today
		posPairsCache.Lock()
		posPairsCache.byTenant[tenantID] = fresh
		delete(posPairsCache.running, tenantID)
		posPairsCache.Unlock()
		return fresh
	}
	if background {
		go count()
		return cur
	}
	return count()
}

// forgetPOSPairs drops a tenant's counts (tests, and a removed client).
func forgetPOSPairs(tenantID string) {
	posPairsCache.Lock()
	delete(posPairsCache.byTenant, tenantID)
	posPairsCache.Unlock()
}

// posPaidBill is the WHERE of a paid till bill that was not cancelled.
const posPaidBill = `d.doctype = 'POSCart' AND d.deleted_at IS NULL AND d.status IN ('Paid', 'Settled')
	AND COALESCE(d.data->>'bill_cancelled', '') NOT IN ('true', 'Yes')`

// posBillItems is a bill's lines as a jsonb array, whether they are stored
// as an array or as a JSON string of one.
const posBillItems = `CASE
		WHEN jsonb_typeof(d.data->'items') = 'array' THEN d.data->'items'
		WHEN jsonb_typeof(d.data->'items') = 'string' AND left(d.data->>'items', 1) = '[' THEN (d.data->>'items')::jsonb
		ELSE '[]'::jsonb END`

func countPOSPairs(tenantID string) (*posPairSet, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	set := &posPairSet{groupOf: map[string]string{}, pairs: map[string][]PairChip{}}
	locs, err := loadRequestLocations(schema)
	if err != nil {
		return nil, err
	}
	for _, l := range locs.byID {
		key, _ := clusterKey(l)
		group := strings.ToUpper(key)
		set.groupOf[strings.ToUpper(l.ID)] = group
		if l.Code != "" {
			set.groupOf[strings.ToUpper(l.Code)] = group
		}
	}
	// Each bill's distinct items with its store; the pairs are counted in
	// Go per group, so a group's stores add up before the three-bill floor.
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT d.id, UPPER(COALESCE(d.data->>'location', '')), l->>'sku'
		  FROM %s.documents d
		  CROSS JOIN LATERAL jsonb_array_elements(%s) l
		 WHERE %s AND d.created_at >= now() - make_interval(days => $1) AND COALESCE(l->>'sku', '') <> ''
		 GROUP BY 1, 2, 3
		 ORDER BY 1`, schema, posBillItems, posPaidBill), posPairsDays)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]map[string]map[string]int{} // group -> sku -> partner -> bills
	var bill, group string
	var items []string
	flush := func() {
		if len(items) < 2 {
			return
		}
		g := counts[group]
		if g == nil {
			g = map[string]map[string]int{}
			counts[group] = g
		}
		for _, a := range items {
			if g[a] == nil {
				g[a] = map[string]int{}
			}
			for _, b := range items {
				if a != b {
					g[a][b]++
				}
			}
		}
	}
	for rows.Next() {
		var id, store, sku string
		if err := rows.Scan(&id, &store, &sku); err != nil {
			return nil, err
		}
		if id != bill {
			flush()
			bill, items = id, items[:0]
			if group = set.groupOf[store]; group == "" {
				group = "LOC:" + store
			}
		}
		items = append(items, sku)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	flush()

	names := map[string]bool{}
	for group, bySKU := range counts {
		for sku, partners := range bySKU {
			var top []PairChip
			for other, n := range partners {
				if n >= posPairsMinBills {
					top = append(top, PairChip{SKU: other, Bills: n})
				}
			}
			if len(top) == 0 {
				continue
			}
			sort.Slice(top, func(i, j int) bool {
				if top[i].Bills != top[j].Bills {
					return top[i].Bills > top[j].Bills
				}
				return top[i].SKU < top[j].SKU
			})
			if len(top) > posPairsTop {
				top = top[:posPairsTop]
			}
			for _, c := range top {
				names[c.SKU] = true
			}
			set.pairs[group+"\x00"+sku] = top
		}
	}
	named, err := posItemNames(schema, names)
	if err != nil {
		return nil, err
	}
	for k, chips := range set.pairs {
		for i := range chips {
			chips[i].Name = named[chips[i].SKU]
		}
		set.pairs[k] = chips
	}
	return set, nil
}

// posItemNames reads the names of the given item codes.
func posItemNames(schema string, skus map[string]bool) (map[string]string, error) {
	out := map[string]string{}
	if len(skus) == 0 {
		return out, nil
	}
	list := make([]string, 0, len(skus))
	for s := range skus {
		list = append(list, s)
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT COALESCE(data->>'code', id), COALESCE(data->>'name', '')
		FROM %s.documents WHERE doctype = 'Item' AND deleted_at IS NULL AND COALESCE(data->>'code', id) = ANY($1)`, schema), pq.Array(list))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var sku, name string
		if err := rows.Scan(&sku, &name); err != nil {
			return nil, err
		}
		out[sku] = name
	}
	return out, rows.Err()
}

// tillCustomerTaste adds 496.10's "know the customer" to the till's customer
// context (Stage 73.3.2 already lists the recent bills): the first item names
// on each of those bills and the category the customer bought most units of
// in the last year.
func tillCustomerTaste(schema string, out *TillCustomerContext) error {
	if len(out.RecentBills) > 0 {
		ids := make([]string, len(out.RecentBills))
		for i, b := range out.RecentBills {
			ids[i] = b.CartNumber
		}
		rows, err := db.DB.Query(fmt.Sprintf(`
			SELECT d.id, COALESCE(NULLIF(i.data->>'name', ''), l->>'sku')
			  FROM %s.documents d
			  CROSS JOIN LATERAL jsonb_array_elements(%s) WITH ORDINALITY AS t(l, n)
			  LEFT JOIN %s.documents i ON i.doctype = 'Item' AND i.deleted_at IS NULL AND COALESCE(i.data->>'code', i.id) = l->>'sku'
			 WHERE d.doctype = 'POSCart' AND d.id = ANY($1) AND COALESCE(l->>'sku', '') <> ''
			 ORDER BY d.id, n`, schema, posBillItems, schema), pq.Array(ids))
		if err != nil {
			return err
		}
		names := map[string][]string{}
		for rows.Next() {
			var id, name string
			if err := rows.Scan(&id, &name); err != nil {
				rows.Close()
				return err
			}
			names[id] = append(names[id], name)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for i := range out.RecentBills {
			list := names[out.RecentBills[i].CartNumber]
			if len(list) > posRecentItems {
				out.RecentBills[i].MoreItems = len(list) - posRecentItems
				list = list[:posRecentItems]
			}
			out.RecentBills[i].Items = list
		}
	}
	err := db.DB.QueryRow(fmt.Sprintf(`
		SELECT COALESCE(i.data->>'category', '')
		  FROM %s.documents d
		  CROSS JOIN LATERAL jsonb_array_elements(%s) l
		  JOIN %s.documents i ON i.doctype = 'Item' AND i.deleted_at IS NULL AND COALESCE(i.data->>'code', i.id) = l->>'sku'
		 WHERE %s AND d.data->>'customer_id' = $1 AND d.created_at >= now() - interval '365 days'
		   AND COALESCE(i.data->>'category', '') <> ''
		 GROUP BY 1
		 ORDER BY SUM(CASE WHEN l->>'qty' ~ '^[0-9]+(\.[0-9]+)?$' THEN (l->>'qty')::numeric ELSE 1 END) DESC, 1
		 LIMIT 1`, schema, posBillItems, schema, posPaidBill), out.CustomerID).Scan(&out.FavouriteCategory)
	if err == sql.ErrNoRows {
		return nil
	}
	return err
}
