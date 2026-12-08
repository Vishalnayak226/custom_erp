package engines

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"
	"wholeops_erp/db"
)

// Stage 26.5.6 (WMS Enterprise Maturity Sprint): wave/batch pick-list
// grouping, extending Stage 20.18's GenerateBinPickList (engines/wms.go)
// without changing it - GenerateBinPickList still answers "which bins for
// this one task," this file answers "which bins for every still-open task
// in a wave, visited once, then split back per order." Deliberately reads
// FulfillmentTask.items generically (its own small sku/qty/picked_qty/
// short_qty parse below) rather than importing engines/fulfillment_pickpack.go's
// unexported task-loading helpers, keeping this Stage's files independent of
// each other's internals.

// waveTaskItemRemainder is one task's still-open need for one SKU.
type waveTaskItemRemainder struct {
	TaskID    string
	CreatedAt time.Time
	Sku       string
	Remaining int
}

// AssignTasksToWave (26.5.6) tags a batch of still-open FulfillmentTasks
// with a shared wave_id - a plain additive JSON key (db/migrations/migrations_stage26_5
// _wms_enterprise.sql registers it for generic-table visibility only, it's
// not a new column). Tasks already Packed/Dispatched/Rejected are skipped
// rather than erroring the whole batch, so one already-finished task in a
// batch doesn't block tagging the rest.
func AssignTasksToWave(tenantID, waveID string, taskIDs []string, userID string) (tagged int, err error) {
	if waveID == "" {
		return 0, errors.New("wave id is required")
	}
	if len(taskIDs) == 0 {
		return 0, errors.New("at least one task id is required")
	}
	res, err := AssignToWave(tenantID, waveID, taskIDs, nil, userID)
	return res.Tasks, err
}

// WaveAssignResult is what one wave assignment changed (483.9).
type WaveAssignResult struct {
	Tasks     int `json:"tagged_tasks"`
	Transfers int `json:"tagged_transfers"`
	// Skipped are the tasks left as they were: finished, or not found.
	Skipped []string `json:"skipped_tasks,omitempty"`
}

// AssignToWave tags tasks and transfers into a wave in one transaction
// (483.9). A refused transfer or a failed write leaves every task as it was,
// so the caller can correct the request and send it again; before, the tasks
// tagged ahead of the failure stayed tagged and nothing said which. Tasks
// already finished are skipped and named, as before, not an error.
func AssignToWave(tenantID, waveID string, taskIDs, transferIDs []string, userID string) (WaveAssignResult, error) {
	var res WaveAssignResult
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return res, err
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	if err := SetAuditActorTx(tx, userID); err != nil {
		return res, err
	}
	for _, taskID := range taskIDs {
		r, err := tx.Exec(fmt.Sprintf(`
			UPDATE %s.documents SET data = data || jsonb_build_object('wave_id', $1::text), updated_at = CURRENT_TIMESTAMP
			WHERE doctype = 'FulfillmentTask' AND id = $2 AND status IN ('Pending', 'Picking')`, schema),
			waveID, taskID)
		if err != nil {
			return WaveAssignResult{}, err
		}
		if n, _ := r.RowsAffected(); n > 0 {
			res.Tasks++
		} else {
			res.Skipped = append(res.Skipped, taskID)
		}
	}
	if len(transferIDs) > 0 {
		if res.Transfers, err = assignTransfersToWaveTx(tx, tenantID, schema, waveID, transferIDs, userID); err != nil {
			return WaveAssignResult{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return WaveAssignResult{}, err
	}
	if len(taskIDs) > 0 {
		LogAuditEvent(tenantID, userID, "WMS_WAVE_ASSIGN", "SUCCESS", fmt.Sprintf("Tagged %d of %d task(s) into wave %s", res.Tasks, len(taskIDs), waveID))
	}
	if res.Transfers > 0 {
		LogAuditEvent(tenantID, userID, "WMS_WAVE_ASSIGN_TRANSFER", "SUCCESS", fmt.Sprintf("Added %d transfer(s) to wave %s", res.Transfers, waveID))
	}
	return res, nil
}

// WavePickLine is one consolidated "go to this bin, pick this much of this
// SKU" instruction covering every order in the wave that needs it - a
// picker visits each bin once per wave, not once per order.
type WavePickLine struct {
	Sku     string `json:"sku"`
	BinCode string `json:"bin_code"`
	Zone    string `json:"zone"`
	Aisle   string `json:"aisle"`
	Rack    string `json:"rack"`
	PickQty int    `json:"pick_qty"`
	// Stage 42.1.5: which lot to take, and when it expires. Both omitempty and
	// both empty for a FIFO (non-batch-tracked) allocation, so an existing
	// consumer of this payload sees exactly the JSON it saw before.
	BatchNo    string `json:"batch_no,omitempty"`
	ExpiryDate string `json:"expiry_date,omitempty"`
	pickSeq    int    // Stage 146.3.4: the bin's pick sequence (not serialised)
}

// WaveOrderAllocation is how much of a wave-picked SKU actually ended up
// allocated to one specific task, and how much fell short.
type WaveOrderAllocation struct {
	TaskID       string `json:"task_id"`
	Sku          string `json:"sku"`
	AllocatedQty int    `json:"allocated_qty"`
	Shortfall    int    `json:"shortfall,omitempty"`
}

// GenerateWavePickList (26.5.6) implements the design note validated
// against the retired WMS prototype: aggregate each SKU's total still-open
// qty across every task in the wave, allocate that total FIFO/oldest-stock-
// first across Good-condition bin_stock (bins whose stock has sat longest,
// by updated_at ascending, get consumed first - real inventory rotation,
// not just walk-route convenience), then distribute the allocated qty back
// per order needing it in oldest-task-first order (so an older order isn't
// starved by a newer one when stock falls short), and finally sort the
// resulting consolidated pick lines by zone-then-aisle-then-rack for one
// S-shape walking route covering the whole wave.
func GenerateWavePickList(tenantID, waveID string) ([]WavePickLine, []WaveOrderAllocation, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, nil, err
	}
	// Stage 42.4.2: a registered Wave must be Released (or already In
	// Progress) before it can be picked - a no-op for any waveID that isn't a
	// real Wave document, so every pre-42.4 caller is unaffected.
	if err := waveDispatchGate(tenantID, waveID); err != nil {
		return nil, nil, err
	}
	return buildWavePickList(tenantID, schema, waveID)
}

// buildWavePickList reserves bins for the wave's tasks and returns the walk;
// with the work queue on it also hands each reservation out as a pick task.
func buildWavePickList(tenantID, schema, waveID string) ([]WavePickLine, []WaveOrderAllocation, error) {

	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, data, created_at FROM %s.documents
		WHERE doctype = 'FulfillmentTask' AND data->>'wave_id' = $1 AND status IN ('Pending', 'Picking')`, schema), waveID)
	if err != nil {
		return nil, nil, err
	}
	var remainders []waveTaskItemRemainder
	locationCode := ""
	taskCount := 0
	for rows.Next() {
		var id, dataStr string
		var createdAt time.Time
		if err := rows.Scan(&id, &dataStr, &createdAt); err != nil {
			rows.Close()
			return nil, nil, err
		}
		var data map[string]interface{}
		if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
			continue
		}
		taskLoc, _ := data["location_code"].(string)
		if locationCode == "" {
			locationCode = taskLoc
		} else if taskLoc != "" && taskLoc != locationCode {
			rows.Close()
			return nil, nil, fmt.Errorf("wave %s spans more than one location (%s and %s) - a wave must be single-location", waveID, locationCode, taskLoc)
		}
		taskCount++
		rawItems, _ := data["items"].([]interface{})
		for _, ri := range rawItems {
			m, ok := ri.(map[string]interface{})
			if !ok {
				continue
			}
			sku, _ := m["sku"].(string)
			if sku == "" {
				continue
			}
			remaining := int(numFromInterface(m["qty"]) - numFromInterface(m["picked_qty"]) - numFromInterface(m["short_qty"]))
			if remaining > 0 {
				remainders = append(remainders, waveTaskItemRemainder{TaskID: id, CreatedAt: createdAt, Sku: sku, Remaining: remaining})
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	// Stage 146.3.5: transfers tagged into the wave are picked with the orders.
	trRem, trLoc, trCount, err := waveTransferRemainders(tenantID, schema, waveID)
	if err != nil {
		return nil, nil, err
	}
	if trCount > 0 {
		if locationCode == "" {
			locationCode = trLoc
		} else if trLoc != "" && trLoc != locationCode {
			return nil, nil, fmt.Errorf("wave %s spans more than one location (%s and %s) - a wave must be single-location", waveID, locationCode, trLoc)
		}
		remainders = append(remainders, trRem...)
		taskCount += trCount
	}
	if taskCount == 0 {
		return nil, nil, fmt.Errorf("wave %s has no open (Pending/Picking) tasks", waveID)
	}

	// Stage 59.1: each task reserves its own bins, oldest task first, so an
	// older order is not starved by a newer one when stock falls short - the
	// rule the old pooled allocation enforced, now kept by the order the
	// reservations are made in. The consolidated walk below is read back from
	// those reservations, so it names exactly the stock each task will take
	// (and, from 59.3, only its own owner's stock), and two calls agree.
	sort.SliceStable(remainders, func(i, j int) bool { return remainders[i].CreatedAt.Before(remainders[j].CreatedAt) })
	var taskOrder []string
	seenTask := map[string]bool{}
	for _, r := range remainders {
		if !seenTask[r.TaskID] {
			seenTask[r.TaskID] = true
			taskOrder = append(taskOrder, r.TaskID)
		}
	}
	for _, id := range taskOrder {
		if err := reserveWaveStock(tenantID, id); err != nil {
			return nil, nil, err
		}
	}
	reserved, err := openTaskAllocations(schema, taskOrder)
	if err != nil {
		return nil, nil, err
	}
	emitWavePickTasks(tenantID, schema, waveID, locationCode, reserved)

	type walkKey struct{ sku, bin, batch string }
	walkIdx := map[walkKey]int{}
	var pickLines []WavePickLine
	reservedByTaskSKU := map[[2]string]int{}
	for _, c := range reserved {
		reservedByTaskSKU[[2]string{c.TaskID, c.SKU}] += c.Qty
		k := walkKey{c.SKU, c.BinCode, c.BatchNo}
		if i, ok := walkIdx[k]; ok {
			pickLines[i].PickQty += c.Qty
			continue
		}
		walkIdx[k] = len(pickLines)
		pickLines = append(pickLines, WavePickLine{
			Sku: c.SKU, BinCode: c.BinCode, Zone: c.Zone, Aisle: c.Aisle, Rack: c.Rack,
			PickQty: c.Qty, BatchNo: c.BatchNo, ExpiryDate: c.ExpiryDate, pickSeq: c.PickSeq,
		})
	}

	var allocations []WaveOrderAllocation
	for _, r := range remainders {
		key := [2]string{r.TaskID, r.Sku}
		give := reservedByTaskSKU[key]
		if give > r.Remaining {
			give = r.Remaining
		}
		reservedByTaskSKU[key] -= give
		allocations = append(allocations, WaveOrderAllocation{
			TaskID: r.TaskID, Sku: r.Sku, AllocatedQty: give, Shortfall: r.Remaining - give,
		})
	}

	sort.SliceStable(pickLines, func(i, j int) bool {
		a, b := pickLines[i], pickLines[j]
		wa, wb := binWalk{a.pickSeq, a.Zone, a.Aisle, a.Rack, a.BinCode}, binWalk{b.pickSeq, b.Zone, b.Aisle, b.Rack, b.BinCode}
		if wa != wb {
			return walkBefore(wa, wb)
		}
		// 42.1.5: two lots of one SKU can share a bin, so the walk-route sort
		// needs a final tiebreaker or their order is whatever the map iteration
		// happened to produce - and a pick list that reorders itself between two
		// identical calls is not one a picker can trust.
		return a.BatchNo < b.BatchNo
	})

	return pickLines, allocations, nil
}
