package engines

// Stage 73.4.2.2: backorders and preorders. An order taken for stock that is
// not in hand is held as ALLOCATION_FAILED ("Waiting for stock") with its
// promise date (73.4.2.1) telling the customer when. ReleaseBackorders retries
// those orders oldest first, so the earliest customer gets the stock that
// lands; with orders.backorder_auto_release on, a worker does it on its own.
//
// It only calls ReleaseOrderHold, the same release a person's Retry runs, so a
// backorder can never be reserved by a rule the manual path would refuse.

import (
	"context"
	"fmt"
	"log"
	"time"

	"wholeops_erp/db"
)

const SettingBackorderAutoRelease = "orders.backorder_auto_release"

func init() {
	RegisterSetting(SettingDefinition{Key: SettingBackorderAutoRelease, Module: "Orders", Label: "Release backorders when stock lands",
		Type: SettingTypeBool, Default: "false",
		Description: "On: orders waiting for stock are retried every 15 minutes, oldest first, and reserved once stock covers them."})
}

// ReleaseBackorders retries every order waiting for stock, oldest first, and
// returns how many are now reserved and how many still wait.
func ReleaseBackorders(tenantID, actor string) (released, waiting int, err error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return 0, 0, err
	}
	ids, err := backorderIDs(schema)
	if err != nil {
		return 0, 0, err
	}
	for _, id := range ids {
		// 332.3: the automatic retry never places an order at a store that
		// rejected it.
		if err := releaseOrderHoldWith(tenantID, id, false, "", true); err != nil {
			waiting++
			continue
		}
		// Released: it was with Pick before a store rejected it and went back.
		// Shipped: an FBA order booked shipped from its FBA location (402.9).
		if status, _, err := GetOrderStatus(tenantID, id); err == nil && (status == "Reserved" || status == OrderStatusReleased || status == "Shipped") {
			released++
			LogAuditEvent(tenantID, actor, "ORDER_BACKORDER_RELEASED", "SUCCESS", id)
			continue
		}
		waiting++
	}
	return released, waiting, nil
}

// backorderIDs is every order waiting for stock that the automatic retry may
// take, oldest first. An order a hop handed to a person (332.3) waits for that
// person's Retry instead.
func backorderIDs(schema string) ([]string, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id FROM %s.documents
		WHERE doctype = 'SalesOrder' AND deleted_at IS NULL
		  AND data->>'order_status' = 'On Hold' AND data->>'hold_reason' = $1
		  AND COALESCE(data->>'route_by_person', '') <> 'true'
		ORDER BY created_at, id LIMIT 500`, schema), HoldAllocationFailed)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// StartBackorderReleaser runs ReleaseBackorders for every tenant that has the
// setting on and an order waiting for stock.
func StartBackorderReleaser(ctx context.Context, interval time.Duration) {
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
				schemas, err := sweepTenantSchemas()
				if err != nil {
					continue
				}
				for _, schema := range schemas {
					if !GetSettingBoolForSchema(schema, SettingBackorderAutoRelease) {
						continue
					}
					var waiting bool
					if db.DB.QueryRow(fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s.documents WHERE doctype = 'SalesOrder' AND deleted_at IS NULL
						AND data->>'order_status' = 'On Hold' AND data->>'hold_reason' = $1)`, schema), HoldAllocationFailed).Scan(&waiting) != nil || !waiting {
						continue
					}
					tenantID, err := tenantIDForSchema(schema)
					if err != nil {
						continue
					}
					if _, _, err := ReleaseBackorders(tenantID, "system"); err != nil {
						log.Printf("[BACKORDER] %s: %v", schema, err)
					}
				}
			}
		}
	}()
}
