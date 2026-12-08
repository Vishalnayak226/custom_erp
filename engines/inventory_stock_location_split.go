package engines

import (
	"fmt"

	"wholeops_erp/db"

	"github.com/lib/pq"
)

// Ask 459 (user, 2026-12-05: "store & location are diff", "location & store
// bifurcation"). Stock is kept per store, and inside a store per stock
// location: Main, Inward, In-Transit, QC Hold, Damage, On Hold, Purchase
// Return and the client's own (stock_locations.go). Stock on Hand and the
// current-stock reports show both, so StockAt is a store and an item, and
// stockLocationSplits gives many of them their stock location by location in
// three reads - what StockLocationBalances does for one.

// StockAt is one item at one store.
type StockAt struct {
	Store string
	SKU   string
}

// stockLocationSplits is each key's stock in every location that holds some,
// in the Stock Locations order. A key with no stock gets no entry.
func stockLocationSplits(schema string, keys []StockAt) (map[StockAt][]LocationQty, error) {
	out := map[StockAt][]LocationQty{}
	if len(keys) == 0 {
		return out, nil
	}
	all, err := listStockLocations(db.DB, schema)
	if err != nil {
		return nil, err
	}
	skus, stores := make([]string, len(keys)), make([]string, len(keys))
	for i, k := range keys {
		skus[i], stores[i] = k.SKU, k.Store
	}
	buckets := map[StockAt]bucketRow{}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT a.sku, a.location_code, a.available, a.blocked, a.hold_qty, a.inward, a.in_transit, a.qc_hold, a.damaged, a.rtv, a.reserved
		FROM %s.inventory_availability a
		JOIN unnest($1::text[], $2::text[]) AS k(sku, store) ON a.sku = k.sku AND a.location_code = k.store`, schema), pq.Array(skus), pq.Array(stores))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k StockAt
		var b bucketRow
		if err := rows.Scan(&k.SKU, &k.Store, &b.available, &b.blocked, &b.hold, &b.inward, &b.inTransit, &b.qc, &b.damaged, &b.rtv, &b.reserved); err != nil {
			rows.Close()
			return nil, err
		}
		buckets[k] = b
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	custom := map[StockAt]map[string]int{}
	rows, err = db.DB.Query(fmt.Sprintf(`SELECT b.sku, b.location_code, b.stock_location, b.qty
		FROM %s.stock_location_balance b
		JOIN unnest($1::text[], $2::text[]) AS k(sku, store) ON b.sku = k.sku AND b.location_code = k.store
		WHERE b.qty <> 0`, schema), pq.Array(skus), pq.Array(stores))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k StockAt
		var code string
		var qty int
		if err := rows.Scan(&k.SKU, &k.Store, &code, &qty); err != nil {
			rows.Close()
			return nil, err
		}
		if custom[k] == nil {
			custom[k] = map[string]int{}
		}
		custom[k][code] = qty
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, k := range keys {
		b, ok := buckets[k]
		if !ok {
			continue
		}
		for _, l := range all {
			qty := b.of(l.Bucket)
			if l.Bucket == "custom" {
				qty = custom[k][l.Code]
			}
			if qty == 0 {
				continue
			}
			out[k] = append(out[k], LocationQty{Code: l.Code, Name: l.Name, Qty: qty, Sellable: l.Sellable && l.Active, Bucket: l.Bucket})
		}
	}
	return out, nil
}

// stockLocationNames maps each stock location code to the name the client
// gave it; an unreadable master gives an empty map and codes show as they are.
func stockLocationNames(schema string) map[string]string {
	out := map[string]string{}
	all, err := listStockLocations(db.DB, schema)
	if err != nil {
		return out
	}
	for _, l := range all {
		out[l.Code] = l.Name
	}
	return out
}

// stockLocationName is code's name, the code itself if it has none.
func stockLocationName(names map[string]string, code string) string {
	if n := names[code]; n != "" {
		return n
	}
	return code
}
