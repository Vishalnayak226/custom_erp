package engines

// 405.5: the OMS Channels dashboard - one row per channel: stock listed
// (SKUs, units, value), revenue and orders today / 7 / 30 days, open orders,
// failed syncs and order issues, and on demand the ERP-vs-platform stock
// difference. Shopify's difference is read back from Shopify; a marketplace
// or file channel is compared with the last stock it was sent (or the last
// sheet made for it), since those platforms are not asked for their number.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"wholeops_erp/db"
)

// channelStockDiffRowsMax bounds the rows one stock difference check returns.
const channelStockDiffRowsMax = 500

// ChannelDashboardRow is one channel on the Channels dashboard.
type ChannelDashboardRow struct {
	Channel        string   `json:"channel"`
	Platform       string   `json:"platform"`
	State          string   `json:"state"`
	Paused         []string `json:"paused,omitempty"`
	StockHeld      bool     `json:"stock_held"`
	LastSyncAt     string   `json:"last_sync_at"`
	LastStatus     string   `json:"last_status"`
	LastError      string   `json:"last_error,omitempty"`
	CredentialsSet bool     `json:"credentials_set"`
	File           bool     `json:"file"`

	ListedSKUs  int     `json:"listed_skus"`
	ListedUnits int64   `json:"listed_units"`
	ListedValue float64 `json:"listed_value"`
	StockOff    int     `json:"stock_off"`

	RevenueToday float64 `json:"revenue_today"`
	Revenue7d    float64 `json:"revenue_7d"`
	Revenue30d   float64 `json:"revenue_30d"`
	OrdersToday  int     `json:"orders_today"`
	Orders7d     int     `json:"orders_7d"`
	Orders30d    int     `json:"orders_30d"`

	OpenOrders     int `json:"open_orders"`
	OnHold         int `json:"on_hold"`
	ChangesPending int `json:"changes_pending"`
	SKUExceptions  int `json:"sku_exceptions"`
	FailedSyncs24h int `json:"failed_syncs_24h"`
	StockNotSent   int `json:"stock_not_sent"`
}

// ChannelStockDiffRow is one SKU whose stock differs between the ERP and the
// platform (Platform is what the platform shows, or was last sent).
type ChannelStockDiffRow struct {
	SKU        string `json:"sku"`
	Name       string `json:"name,omitempty"`
	ChannelSKU string `json:"channel_sku,omitempty"`
	Store      string `json:"store,omitempty"`
	ERP        int    `json:"erp"`
	Platform   int    `json:"platform"`
	Note       string `json:"note,omitempty"`
}

// ChannelStockDiff is one channel's stock difference check.
type ChannelStockDiff struct {
	Channel   string                `json:"channel"`
	Source    string                `json:"source"` // "shopify", "last sent" or "last sheet"
	Checked   int                   `json:"checked"`
	Different int                   `json:"different"`
	Rows      []ChannelStockDiffRow `json:"rows"`
	CheckedAt string                `json:"checked_at"`
}

// safeNumSQL is a JSON text field as a number, 0 when it is not one.
func safeNumSQL(expr string) string {
	return fmt.Sprintf(`(CASE WHEN %[1]s ~ '^-?[0-9]+(\.[0-9]+)?$' THEN (%[1]s)::numeric ELSE 0 END)`, expr)
}

// ChannelsDashboard is every active channel's row.
func ChannelsDashboard(tenantID string) ([]ChannelDashboardRow, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	health, err := GetConnectorHealth(tenantID)
	if err != nil {
		return nil, err
	}
	loc := BusinessLocation()
	now := time.Now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	from7, from30 := today.AddDate(0, 0, -6), today.AddDate(0, 0, -29)
	hasLinks := tableExists(schema, "shopify_links")
	out := make([]ChannelDashboardRow, 0, len(health))
	for _, h := range health {
		r := ChannelDashboardRow{Channel: h.Channel, Platform: h.Platform, State: h.State, Paused: h.Paused, StockHeld: h.StockHeld,
			LastSyncAt: h.LastSyncAt, LastStatus: h.LastStatus, LastError: h.LastError, CredentialsSet: h.CredentialsSet,
			SKUExceptions: h.OpenExceptions, FailedSyncs24h: h.Failures24h, StockNotSent: h.StockNotSent}
		var file bool
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(jsonb_typeof(data->'file_profile'),'')='object' FROM %s.documents WHERE doctype='Channel' AND id=$1 AND deleted_at IS NULL`, schema), h.Channel).Scan(&file)
		r.File = file
		if strings.EqualFold(h.Platform, "Shopify") && hasLinks {
			_ = db.DB.QueryRow(fmt.Sprintf(`
				SELECT COUNT(*), COALESCE(SUM(u),0), COALESCE(SUM(u * p),0)
				  FROM (SELECT COALESCE(l.last_price,0) AS p,
				               (SELECT COALESCE(SUM(%s),0) FROM jsonb_each_text(l.last_stock) e) AS u
				          FROM %s.shopify_links l WHERE l.channel = $1) x`, safeNumSQL("e.value"), schema), h.Channel).Scan(&r.ListedSKUs, &r.ListedUnits, &r.ListedValue)
		} else {
			price := fmt.Sprintf(`COALESCE(NULLIF(%s,0), %s)`, safeNumSQL("i.data->>'sale_price'"), safeNumSQL("i.data->>'mrp'"))
			_ = db.DB.QueryRow(fmt.Sprintf(`
				SELECT COUNT(*), COALESCE(SUM(GREATEST(m.last_sent_qty,0)),0), COALESCE(SUM(GREATEST(m.last_sent_qty,0) * %s),0)
				  FROM %s.channel_product_mapping m
				  LEFT JOIN %s.documents i ON i.doctype = 'Item' AND i.id = m.sku AND i.deleted_at IS NULL
				 WHERE m.channel = $1`, price, schema, schema), h.Channel).Scan(&r.ListedSKUs, &r.ListedUnits, &r.ListedValue)
		}
		r.ListedValue = round2(r.ListedValue)
		r.StockOff = len(listingStockOff(tenantID, h.Channel))

		total := safeNumSQL("data->>'total_amount'")
		_ = db.DB.QueryRow(fmt.Sprintf(`
			SELECT COALESCE(SUM(t) FILTER (WHERE created_at >= $2::timestamptz),0), COUNT(*) FILTER (WHERE created_at >= $2::timestamptz),
			       COALESCE(SUM(t) FILTER (WHERE created_at >= $3::timestamptz),0), COUNT(*) FILTER (WHERE created_at >= $3::timestamptz),
			       COALESCE(SUM(t),0), COUNT(*)
			  FROM (SELECT created_at, %s AS t FROM %s.documents
			         WHERE doctype = 'SalesOrder' AND deleted_at IS NULL AND data->>'channel' = $1
			           AND COALESCE(data->>'order_status', status, '') <> 'Cancelled'
			           AND created_at >= $4::timestamptz) x`, total, schema),
			h.Channel, today, from7, from30).Scan(&r.RevenueToday, &r.OrdersToday, &r.Revenue7d, &r.Orders7d, &r.Revenue30d, &r.Orders30d)
		r.RevenueToday, r.Revenue7d, r.Revenue30d = round2(r.RevenueToday), round2(r.Revenue7d), round2(r.Revenue30d)

		_ = db.DB.QueryRow(fmt.Sprintf(`
			SELECT COUNT(*) FILTER (WHERE st NOT IN ('Shipped','Delivered','Closed','Cancelled')),
			       COUNT(*) FILTER (WHERE st = 'On Hold' OR status = 'On Hold'),
			       COUNT(*) FILTER (WHERE pending <> '')
			  FROM (SELECT COALESCE(data->>'order_status', status, '') AS st, status, COALESCE(data->>'channel_change_pending','') AS pending
			          FROM %s.documents WHERE doctype = 'SalesOrder' AND deleted_at IS NULL AND data->>'channel' = $1) x`, schema),
			h.Channel).Scan(&r.OpenOrders, &r.OnHold, &r.ChangesPending)
		out = append(out, r)
	}
	return out, nil
}

// ChannelStockDrift checks one channel's stock difference. SKUs whose stock
// push is switched off are left out: the platform keeps its own number then.
func ChannelStockDrift(ctx context.Context, tenantID, channel string) (ChannelStockDiff, error) {
	res := ChannelStockDiff{Channel: channel, Rows: []ChannelStockDiffRow{}, CheckedAt: time.Now().UTC().Format(time.RFC3339)}
	cfg, err := LoadChannelRuntimeConfig(tenantID, channel)
	if err != nil || (cfg.Status != "" && !strings.EqualFold(cfg.Status, "Active")) {
		return res, onlineErr("INTEGR-4811", fmt.Sprintf("Channel %s is not an active channel.", channel))
	}
	off := listingStockOff(tenantID, channel)
	if strings.EqualFold(cfg.Platform, "Shopify") {
		res.Source = "shopify"
		rows, err := ShopifyStockMismatch(ctx, tenantID, channel)
		if err != nil {
			return res, err
		}
		links, _ := ListShopifyLinks(tenantID, channel)
		for _, l := range links {
			if l.InventoryItemID != "" && !off[l.SKU] {
				res.Checked++
			}
		}
		for _, m := range rows {
			if off[m.SKU] {
				continue
			}
			res.Different++
			if len(res.Rows) < channelStockDiffRowsMax {
				res.Rows = append(res.Rows, ChannelStockDiffRow{SKU: m.SKU, Name: m.Name, Store: m.Store, ERP: m.ERP, Platform: m.Shopify})
			}
		}
		return res, nil
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return res, err
	}
	var file bool
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(jsonb_typeof(data->'file_profile'),'')='object' FROM %s.documents WHERE doctype='Channel' AND id=$1 AND deleted_at IS NULL`, schema), channel).Scan(&file)
	res.Source = "last sent"
	if file {
		res.Source = "last sheet"
	}
	updates, err := channelStockUpdates(tenantID, channel, cfg)
	if err != nil {
		return res, err
	}
	sent, err := loadChannelStockSent(schema, channel)
	if err != nil {
		return res, err
	}
	bySKU := map[string]string{}
	if mappings, mErr := ListChannelSKUMappings(tenantID, channel); mErr == nil {
		for _, m := range mappings {
			bySKU[m.ChannelSKU] = m.SKU
		}
	}
	for _, u := range updates {
		res.Checked++
		s, ok := sent[u.ChannelSKU]
		row := ChannelStockDiffRow{SKU: bySKU[u.ChannelSKU], ChannelSKU: u.ChannelSKU, Store: u.LocationCode, ERP: u.Quantity, Platform: s.Qty}
		switch {
		case !ok || !s.Known:
			row.Note = "Never sent"
		case s.Refused != "":
			row.Note = "Refused: " + redactAndBoundLogField(s.Refused, 160)
		case s.Qty != u.Quantity:
			row.Note = "Changed since sent"
		default:
			continue
		}
		res.Different++
		if len(res.Rows) < channelStockDiffRowsMax {
			res.Rows = append(res.Rows, row)
		}
	}
	sort.Slice(res.Rows, func(i, j int) bool { return res.Rows[i].SKU < res.Rows[j].SKU })
	return res, nil
}
