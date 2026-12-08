package engines

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"sync"
	"wholeops_erp/db"
)

// Item 407.2: the ERP makes the Shopify locations a channel needs and links
// them, so nobody types a store into Shopify by hand. Store to store: each
// ERP store that ships online and has no live Shopify location gets one
// (named and addressed from the store), mapped to it. One location: the ERP
// makes or reuses the channel's one location for the stores ticked. Either
// way a full stock send follows, which stocks every linked item there.
//
// Nothing is made before the plan's room is known: Shopify's locationLimit
// counts active locations only, and the run is refused, naming the numbers,
// when it would go over. A Shopify location already named like the store is
// linked instead of made. Making needs the app's write_locations access,
// which only this button uses (the check names it apart from the rest).

const shopifyWriteLocations = "write_locations"

const shopifyLocationRoomQuery = `query { shop { resourceLimits { locationLimit } }
  currentAppInstallation { accessScopes { handle } } }`

const shopifyLocationAddMutation = `mutation add($input: LocationAddInput!) {
  locationAdd(input: $input) { location { id name } userErrors { field message code } } }`

// ShopifyLocationRow is one location the run makes or links.
type ShopifyLocationRow struct {
	Stores   []string `json:"stores"` // the ERP store(s) it holds stock for
	Name     string   `json:"name"`   // the Shopify location's name
	Reuse    string   `json:"reuse,omitempty"`
	Problem  string   `json:"problem,omitempty"`  // why it cannot be made; the row is skipped
	Location string   `json:"location,omitempty"` // the gid, once made or linked
	Made     bool     `json:"made,omitempty"`
	address  map[string]interface{}
}

// ShopifyLocationPlan is what Make Shopify locations shows before it runs,
// and what it did after.
type ShopifyLocationPlan struct {
	Layout     string               `json:"layout"`
	Limit      int                  `json:"limit"`  // the plan's location limit
	Active     int                  `json:"active"` // active Shopify locations now
	Room       int                  `json:"room"`   // how many more can be made
	ToMake     int                  `json:"to_make"`
	CanWrite   bool                 `json:"can_write"` // the app holds write_locations
	Rows       []ShopifyLocationRow `json:"rows"`
	Sent       int                  `json:"sent,omitempty"`        // stock lines sent after
	StockError string               `json:"stock_error,omitempty"` // the stock send's failure, if any
}

// shopifyLocationsMu: one Make at a time, so two clicks never make a store's
// location twice.
var shopifyLocationsMu sync.Mutex

// shopifyProvince is Shopify's province code for an ERP region: the ISO code,
// except where Shopify keeps the older one.
func shopifyProvince(country string, r Region) string {
	if country == "IN" {
		switch r.Short {
		case "OD":
			return "OR"
		case "DH":
			return "DN"
		}
	}
	return r.Short
}

type shopifyStoreRow struct {
	id, name, address, city, pincode, state string
}

// shopifyOnlineStores are the active stores and warehouses that ship online
// orders, by code.
func shopifyOnlineStores(tenantID string) (map[string]shopifyStoreRow, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id, COALESCE(NULLIF(data->>'name', ''), id), COALESCE(data->>'address', ''),
		COALESCE(data->>'city', ''), COALESCE(data->>'pincode', ''), COALESCE(data->>'state', '')
		  FROM %s.documents
		 WHERE doctype = 'Location' AND deleted_at IS NULL
		   AND COALESCE(NULLIF(data->>'status', ''), NULLIF(status, ''), 'Active') = 'Active'
		   AND COALESCE(NULLIF(data->>'type', ''), 'Store') IN ('Store', 'Warehouse')
		   AND COALESCE(data->>'ship_online', '') <> 'No'`, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]shopifyStoreRow{}
	for rows.Next() {
		var s shopifyStoreRow
		if err := rows.Scan(&s.id, &s.name, &s.address, &s.city, &s.pincode, &s.state); err != nil {
			return nil, err
		}
		out[s.id] = s
	}
	return out, rows.Err()
}

// shopifyStoreAddress is the address Shopify gets for a store, or why the
// store cannot be sent (Shopify needs the state for an Indian location).
func shopifyStoreAddress(tenantID string, s shopifyStoreRow) (map[string]interface{}, string) {
	const country = "IN" // the ERP's stores are in India; regions.go holds the list
	r, ok := ResolveRegion(country, s.state)
	if !ok {
		if code, err := LocationStateCode(tenantID, s.id); err == nil && code != "" {
			r, ok = RegionFromTaxCode(country, code)
		}
	}
	if !ok {
		return nil, fmt.Sprintf("store %s has no state: fill it on the store, or its legal entity's GSTIN", s.id)
	}
	addr := map[string]interface{}{"countryCode": country, "provinceCode": shopifyProvince(country, r)}
	if a := strings.Join(strings.Fields(strings.ReplaceAll(s.address, "\n", ", ")), " "); a != "" {
		addr["address1"] = a
	}
	if c := strings.TrimSpace(s.city); c != "" {
		addr["city"] = c
	}
	if z := strings.TrimSpace(s.pincode); z != "" {
		addr["zip"] = z
	}
	return addr, ""
}

// PlanShopifyLocations works out what Make Shopify locations would do; with
// make it does it. layout is the layout to make for ("" is the channel's
// own); codes are the stores ticked (store to store: the stores to make
// locations for, every one that needs one when empty and only planning; one
// location: the stores it adds up, else the saved ones).
func PlanShopifyLocations(ctx context.Context, tenantID, channel, layout string, codes []string, doMake bool, actor string) (ShopifyLocationPlan, error) {
	if doMake {
		shopifyLocationsMu.Lock()
		defer shopifyLocationsMu.Unlock()
	}
	cfg, s, err := LoadShopifyChannel(tenantID, channel)
	if err != nil {
		return ShopifyLocationPlan{}, err
	}
	if layout == "" {
		layout = s.StockLayout
	}
	if layout == "" {
		layout = ShopifyLayoutStores
	}
	if layout != ShopifyLayoutStores && layout != ShopifyLayoutOne {
		return ShopifyLocationPlan{}, shopifyError(fmt.Sprintf("stock layout %q is not one of %s or %s", layout, ShopifyLayoutStores, ShopifyLayoutOne))
	}
	cred, err := shopifyCredFor(tenantID, channel, "stock")
	if err != nil {
		return ShopifyLocationPlan{}, err
	}
	var room struct {
		Shop struct {
			Limits struct {
				LocationLimit int `json:"locationLimit"`
			} `json:"resourceLimits"`
		} `json:"shop"`
		App struct {
			Scopes []struct {
				Handle string `json:"handle"`
			} `json:"accessScopes"`
		} `json:"currentAppInstallation"`
	}
	if err := shopifyGQLWait(ctx, cred, shopifyLocationRoomQuery, nil, &room); err != nil {
		return ShopifyLocationPlan{}, err
	}
	locs, err := shopifyConn().ListLocations(ctx, cred)
	if err != nil {
		return ShopifyLocationPlan{}, err
	}
	plan := ShopifyLocationPlan{Layout: layout, Limit: room.Shop.Limits.LocationLimit, Rows: []ShopifyLocationRow{}}
	for _, sc := range room.App.Scopes {
		plan.CanWrite = plan.CanWrite || sc.Handle == shopifyWriteLocations
	}
	active, byName := map[string]bool{}, map[string]string{}
	inactiveName := map[string]bool{}
	for _, l := range locs {
		key := strings.ToLower(strings.TrimSpace(l.Name))
		if l.Active {
			plan.Active++
			active[l.ID] = true
			byName[key] = l.ID
		} else {
			inactiveName[key] = true
		}
	}
	if plan.Room = plan.Limit - plan.Active; plan.Room < 0 {
		plan.Room = 0
	}
	stores, err := shopifyOnlineStores(tenantID)
	if err != nil {
		return plan, err
	}
	taken := map[string]bool{} // active locations already mapped to a store
	for id := range s.Locations {
		if active[id] {
			taken[id] = true
		}
	}
	if s.OneLocation != "" && active[s.OneLocation] {
		taken[s.OneLocation] = true
	}
	planned := map[string]bool{} // two stores of one name would make one location twice
	row := func(storeCodes []string, name string, from shopifyStoreRow) ShopifyLocationRow {
		r := ShopifyLocationRow{Stores: storeCodes, Name: name}
		key := strings.ToLower(strings.TrimSpace(name))
		if planned[key] {
			r.Problem = fmt.Sprintf("another store is also named %q: rename one of them", name)
			return r
		}
		planned[key] = true
		if id := byName[key]; id != "" && !taken[id] {
			r.Reuse, r.Location = id, id
			return r
		}
		if byName[key] != "" {
			r.Problem = fmt.Sprintf("Shopify location %q is already linked to another store: rename the store", name)
			return r
		}
		if inactiveName[key] {
			r.Problem = fmt.Sprintf("Shopify has a deactivated location named %q: reactivate it in Shopify, then run this again", name)
			return r
		}
		r.address, r.Problem = shopifyStoreAddress(tenantID, from)
		return r
	}

	switch layout {
	case ShopifyLayoutStores:
		linked := map[string]bool{}
		for id, store := range s.Locations {
			if active[id] {
				linked[store] = true
			}
		}
		want := map[string]bool{}
		for _, c := range codes {
			if c = strings.TrimSpace(c); c != "" {
				want[c] = true
			}
		}
		for c := range want {
			if _, ok := stores[c]; !ok {
				return plan, shopifyError(fmt.Sprintf("store %s is not an active store or warehouse that ships online", c))
			}
			if linked[c] {
				return plan, shopifyError(fmt.Sprintf("store %s already has a Shopify location", c))
			}
		}
		if doMake && len(want) == 0 {
			return plan, shopifyError("tick the stores to make Shopify locations for")
		}
		ids := make([]string, 0, len(stores))
		for id := range stores {
			if !linked[id] && (len(want) == 0 || want[id]) {
				ids = append(ids, id)
			}
		}
		sort.Strings(ids)
		for _, id := range ids {
			plan.Rows = append(plan.Rows, row([]string{id}, stores[id].name, stores[id]))
		}
	case ShopifyLayoutOne:
		if s.OneLocation != "" && active[s.OneLocation] {
			break // its one location is live; nothing to make
		}
		picked := []string{}
		seen := map[string]bool{}
		src := codes
		if len(src) == 0 {
			src = s.OneStores
		}
		for _, c := range src {
			if c = strings.TrimSpace(c); c == "" || seen[c] {
				continue
			}
			if _, ok := stores[c]; !ok {
				return plan, shopifyError(fmt.Sprintf("store %s is not an active store or warehouse that ships online", c))
			}
			seen[c] = true
			picked = append(picked, c)
		}
		if len(picked) == 0 {
			return plan, shopifyError("tick the stores the one location adds up first")
		}
		sort.Strings(picked)
		from := stores[picked[0]] // the address: the channel's own store when ticked
		if st, ok := stores[cfg.LocationCode]; ok && seen[cfg.LocationCode] {
			from = st
		}
		name := channelDisplayName(tenantID, channel)
		plan.Rows = append(plan.Rows, row(picked, name, from))
	}
	for _, r := range plan.Rows {
		if r.Problem == "" && r.Reuse == "" {
			plan.ToMake++
		}
	}
	if !doMake {
		return plan, nil
	}

	// Make: refused whole when it cannot all fit or the app cannot write.
	if plan.ToMake > 0 && !plan.CanWrite {
		return plan, shopifyError("the Shopify app needs the write_locations access to make locations: add it in the app's settings, release a new version and install it again")
	}
	if plan.ToMake > plan.Room {
		return plan, shopifyError(fmt.Sprintf("Shopify's plan allows %d locations and the shop has %d active, so %d more can be made, not %d: untick %d store(s), deactivate a location in Shopify, or move to a bigger plan",
			plan.Limit, plan.Active, plan.Room, plan.ToMake, plan.ToMake-plan.Room))
	}
	var makeErr error
	done := 0
	for i := range plan.Rows {
		r := &plan.Rows[i]
		if r.Problem != "" || r.Reuse != "" {
			continue
		}
		var out struct {
			Add struct {
				Location *struct {
					ID string `json:"id"`
				} `json:"location"`
				UserErrors []shopifyUserError `json:"userErrors"`
			} `json:"locationAdd"`
		}
		in := map[string]interface{}{"name": r.Name, "address": r.address, "fulfillsOnlineOrders": true}
		err := shopifyGQLWait(ctx, cred, shopifyLocationAddMutation, map[string]interface{}{"input": in}, &out)
		if err == nil {
			err = shopifyUserErrors(out.Add.UserErrors, fmt.Sprintf("making location %q", r.Name))
		}
		if err == nil && (out.Add.Location == nil || out.Add.Location.ID == "") {
			err = shopifyError(fmt.Sprintf("Shopify made no location for %q", r.Name))
		}
		if err != nil {
			makeErr = err
			break // what was made so far is still linked below
		}
		r.Location, r.Made = out.Add.Location.ID, true
		done++
	}

	// Link what was made or reused, keeping the rest of the settings.
	linkedAny := false
	for _, r := range plan.Rows {
		if r.Location == "" {
			continue
		}
		linkedAny = true
		switch layout {
		case ShopifyLayoutStores:
			for id, store := range s.Locations {
				if store == r.Stores[0] && !active[id] {
					delete(s.Locations, id) // its deactivated location takes no stock anyway
				}
			}
			s.Locations[r.Location] = r.Stores[0]
			s.StockLayout = ShopifyLayoutStores // made for this layout, so it is the one used
		case ShopifyLayoutOne:
			s.StockLayout, s.OneLocation, s.OneStores = ShopifyLayoutOne, r.Location, r.Stores
		}
	}
	if linkedAny {
		s.Buffer = nil
		if err := SaveShopifySettings(tenantID, channel, s, actor); err != nil {
			return plan, err
		}
		names := []string{}
		for _, r := range plan.Rows {
			if r.Location != "" {
				how := "linked"
				if r.Made {
					how = "made"
				}
				names = append(names, fmt.Sprintf("%s (%s, %s)", r.Name, strings.Join(r.Stores, "+"), how))
			}
		}
		LogAuditEvent(tenantID, actor, "INTEGRATION", "SHOPIFY_LOCATIONS_MADE", fmt.Sprintf("channel %s: %s", channel, strings.Join(names, "; ")))
	}
	if makeErr != nil {
		if done > 0 {
			return plan, shopifyError(fmt.Sprintf("%d location(s) made and linked, then Shopify stopped: %v", done, makeErr))
		}
		return plan, makeErr
	}
	// The full send stocks every linked item at the new locations (Shopify
	// takes no quantity for an item not stocked there; PushInventory
	// activates it first).
	if linkedAny && s.SyncStock {
		sent, err := PushShopifyStock(ctx, tenantID, channel, true, nil)
		plan.Sent = sent
		if err != nil {
			plan.StockError = err.Error()
		}
	}
	return plan, nil
}

// channelDisplayName is a channel's name, else its code.
func channelDisplayName(tenantID, channel string) string {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return channel
	}
	var name sql.NullString
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT NULLIF(TRIM(data->>'name'), '') FROM %s.documents WHERE doctype = 'Channel' AND id = $1`, schema), channel).Scan(&name)
	if name.Valid && name.String != "" {
		return name.String
	}
	return channel
}
