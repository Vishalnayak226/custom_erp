package engines

import (
	"fmt"
	"strings"
	"wholeops_erp/db"
)

// ConvertedBill is one package's bill made by ConvertOrderToBill.
type ConvertedBill struct {
	TaskID     string `json:"task_id"`
	PackageID  string `json:"package_id"`
	BillID     string `json:"bill_id"`
	BillNumber string `json:"bill_number"`
}

// ConvertOrderToBill (346.8, D2) bills an OMS order in one action, for goods
// the store already has in hand (a customer at the counter, a store pickup),
// without the Pick and Pack screens. An order waiting at Pending is accepted
// first, through Accept's own gate. Then each live task at this store is
// picked and packed in full by typed SKU (197.1's "Without barcode" path, so
// bins and stock move exactly as they do there), completed through the pack
// validation check, put in its package and billed. The bill takes the store's
// till series (oms.bill_pos_series), so the till's sequence continues.
//
// Tasks at other locations are left to their own Pick and Pack. Handover is
// unchanged: a courier order ships on its manifest, and a pickup order is
// collected with its code. Every step is idempotent, so a run that stops
// part-way is finished by running it again, and an order already billed
// returns its bills.
func ConvertOrderToBill(tenantID, orderID, location, userID string) ([]ConvertedBill, error) {
	location = strings.TrimSpace(location)
	if location == "" {
		return nil, &ValidationError{Code: "GLOBAL-0001", SubFor: "SalesOrder", Message: "Choose your store first."}
	}
	schema, order, err := fetchSalesOrder(tenantID, orderID)
	if err != nil {
		return nil, err
	}
	switch status := strField(order, "order_status"); status {
	case "Reserved":
		var here bool
		if err := db.DB.QueryRow(fmt.Sprintf(
			`SELECT EXISTS (SELECT 1 FROM %s.documents WHERE doctype = 'SalesOrderLine' AND data->>'order_id' = $1
			   AND deleted_at IS NULL AND lower(COALESCE(data->>'location_code', '')) = lower($2))`, schema),
			orderID, location).Scan(&here); err != nil {
			return nil, err
		}
		if !here {
			return nil, &ValidationError{Code: "GLOBAL-0019", SubFor: "SalesOrder", Message: fmt.Sprintf("No line of order %s is at %s.", orderID, location)}
		}
		if _, err := AcceptPendingOrder(tenantID, orderID, userID); err != nil {
			return nil, err
		}
	case OrderStatusReleased:
	default:
		return nil, &ValidationError{Code: "GLOBAL-0019", SubFor: "SalesOrder",
			Message: fmt.Sprintf("Order %s is %s. Only an order at Pending or with Pick can be converted to a bill.", orderID, status)}
	}

	rows, err := db.DB.Query(fmt.Sprintf(
		`SELECT id FROM %s.documents WHERE doctype = 'FulfillmentTask' AND data->>'order_id' = $1 AND deleted_at IS NULL
		   AND COALESCE(status, '') NOT IN ('Rejected', $2) AND lower(COALESCE(data->>'location_code', '')) = lower($3)
		 ORDER BY created_at, id`, schema), orderID, FulfillmentTaskCancelled, location)
	if err != nil {
		return nil, err
	}
	var taskIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		taskIDs = append(taskIDs, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(taskIDs) == 0 {
		return nil, &ValidationError{Code: "GLOBAL-0019", SubFor: "SalesOrder", Message: fmt.Sprintf("Nothing of order %s is with Pick at %s.", orderID, location)}
	}

	var out []ConvertedBill
	for _, id := range taskIDs {
		b, err := convertTaskToBill(tenantID, schema, id, userID)
		if err != nil {
			return out, fmt.Errorf("task %s: %w", id, err)
		}
		out = append(out, b)
	}
	numbers := make([]string, 0, len(out))
	for _, b := range out {
		numbers = append(numbers, b.BillNumber)
	}
	LogAuditEvent(tenantID, userID, "OMS_CONVERT_TO_BILL", "SUCCESS",
		fmt.Sprintf("Order %s converted to bill at %s: %s", orderID, location, strings.Join(numbers, ", ")))
	return out, nil
}

// convertTaskToBill picks and packs what is left of one task, completes it,
// and bills its package. A task already packed or dispatched only gets its
// package and bill (both return the existing ones).
func convertTaskToBill(tenantID, schema, taskID, userID string) (ConvertedBill, error) {
	b := ConvertedBill{TaskID: taskID}
	task, err := loadPickPackTask(schema, taskID)
	if err != nil {
		return b, err
	}
	if task.status != "Packed" && !pickPackTerminalStatuses[task.status] {
		// Lines are taken in order, so each call matches its own line even
		// when two lines carry the same SKU (the earlier one is full by then).
		for _, it := range task.items {
			if left := it.Qty - it.ShortQty - it.PickedQty; left > 0 {
				if _, _, err := ScanPickItemQty(tenantID, taskID, it.SKU, left); err != nil {
					return b, err
				}
			}
		}
		if task, err = loadPickPackTask(schema, taskID); err != nil {
			return b, err
		}
		for _, it := range task.items {
			if left := it.PickedQty - it.PackedQty; left > 0 {
				if _, _, err := ScanPackItemQty(tenantID, taskID, it.SKU, left); err != nil {
					return b, err
				}
			}
		}
		if err := CompletePackTaskWithValidation(tenantID, taskID, 0, false, userID); err != nil {
			return b, err
		}
	}
	if b.PackageID, err = CreateShippingPackageFromTask(tenantID, taskID, userID); err != nil {
		return b, err
	}
	b.BillID, b.BillNumber, err = GenerateOMSBillForPackage(tenantID, b.PackageID, userID, PackInvoiceOptions{})
	return b, err
}
