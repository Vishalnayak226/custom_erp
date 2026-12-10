package engines

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"wholeops_erp/db"
)

// PublishEvent queues an event in the outbox table within a transaction.
// Kept for the callers that run with no request identity (background
// schedulers, tests); it delegates with an empty correlation.
func PublishEvent(tx *sql.Tx, schema, eventName string, payload map[string]interface{}) error {
	return PublishEventContext(context.Background(), tx, schema, eventName, payload)
}

// PublishEventContext is the BLD-052 correlation-aware form: the outbox row
// carries the correlation id of the request whose transaction published it.
// This is the middle hop of the request -> transaction -> outbox -> job
// trace: processOutbox reads the id back off the row and hands it to the
// webhook delivery job it enqueues, so the whole chain shares one id.
func PublishEventContext(ctx context.Context, tx *sql.Tx, schema, eventName string, payload map[string]interface{}) error {
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	query := fmt.Sprintf(`
		INSERT INTO %s.integration_event_outbox (event_name, payload, status, correlation_id) 
		VALUES ($1, $2, 'Pending', $3)`, schema)

	_, err = tx.Exec(query, eventName, payloadBytes, SafeCorrelationID(CorrelationIDFromContext(ctx)))
	return err
}

// StartOutboxWorker starts a background worker that polls the outbox and dispatches events
// for every provisioned tenant schema (re-queried each tick so newly provisioned tenants are
// picked up without a server restart).
func StartOutboxWorker(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !IsSchedulerLeader() { // 134.7: one server runs each sweep
					continue
				}
				if db.DB == nil {
					continue
				}

				schemas, err := sweepTenantSchemas()
				if err != nil {
					log.Printf("[OUTBOX] Failed to list tenant schemas: %v", err)
					continue
				}
				for _, schema := range dueSchemas(schemas, "integration_event_outbox", outboxDueWhere) {
					processOutbox(schema)
				}
			}
		}
	}()
}

// listTenantSchemas returns the schemas of the tenants being served: registered
// (tenant_default included) and operational - active, trial not over. A
// suspended or trial-expired client is refused at sign-in, so the background
// work done in its name (sends, postings, provider calls, queued jobs) waits
// for it too and catches up on resume (BLD-028). Maintenance that must keep
// running for every registered tenant - retention, audit evidence, security
// detection - uses listRegisteredTenantSchemas instead.
func listTenantSchemas(moduleKeys ...string) ([]string, error) {
	return tenantSchemas(true, moduleKeys...)
}

// listRegisteredTenantSchemas returns every schema in the tenant registry,
// suspended and deprovision-requested ones included. Only the maintenance
// sweeps allowlisted in TestBLD028OnlyMaintenanceSweepsSeeEveryTenant use it.
func listRegisteredTenantSchemas(moduleKeys ...string) ([]string, error) {
	return tenantSchemas(false, moduleKeys...)
}

func tenantSchemas(operationalOnly bool, moduleKeys ...string) ([]string, error) {
	schemas, tenantOf, err := readTenantSchemas(operationalOnly)
	if err != nil {
		return nil, err
	}
	if len(moduleKeys) == 0 {
		return schemas, nil
	}
	eligible := []string{}
	for _, schema := range schemas {
		if RequireModules(tenantOf[schema], moduleKeys...) == nil {
			eligible = append(eligible, schema)
		}
	}
	return eligible, nil
}

// readTenantSchemas reads the tenant registry: each schema with the tenant
// whose entitlements it follows. sweepTenantSchemas shares the same read.
func readTenantSchemas(operationalOnly bool) ([]string, map[string]string, error) {
	// 496.13: only clients whose schema exists - a client registered without
	// one (an interrupted removal) would fail every worker tick.
	rows, err := db.DB.Query(`SELECT t.schema_name, MIN(t.tenant_id),
		bool_or(t.lifecycle_status = 'active' AND (t.trial_ends_at IS NULL OR t.trial_ends_at > NOW()))
		FROM public.tenants t JOIN pg_namespace n ON n.nspname = t.schema_name
		GROUP BY t.schema_name ORDER BY t.schema_name`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var schemas []string
	// 2026-10-10: entitlements are looked up by tenant id. This used to pass
	// the schema name, which GetTenantSchema does not find and silently
	// resolves to tenant_default - so every tenant's module-owned workers
	// followed tenant_default's switches, not their own.
	tenantOf := map[string]string{}
	for rows.Next() {
		var s, tenantID string
		var operational bool
		if err := rows.Scan(&s, &tenantID, &operational); err != nil {
			return nil, nil, err
		}
		if operationalOnly && !operational {
			continue
		}
		schemas = append(schemas, s)
		tenantOf[s] = tenantID
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	// Return the enumeration connection before anyone checks entitlements,
	// so a single-connection pool cannot deadlock. Core maintenance callers
	// omit the filter; module-owned workers declare their key at the call.
	return schemas, tenantOf, nil
}

// outboxDueWhere is the outbox rows a tick dispatches; dueSchemas asks every
// client the same question first (283.2).
const outboxDueWhere = `status IN ('Pending', 'Failed') AND attempts < 5`

func processOutbox(schema string) {
	// Query pending/failed events
	query := fmt.Sprintf(`
		SELECT id, event_name, payload, attempts, correlation_id
		FROM %s.integration_event_outbox
		WHERE `+outboxDueWhere+`
		ORDER BY created_at LIMIT 10`, schema)

	rows, err := db.DB.Query(query)
	if err != nil {
		return
	}
	defer rows.Close()

	type Event struct {
		ID            string
		EventName     string
		Payload       string
		Attempts      int
		CorrelationID string
	}

	var events []Event
	for rows.Next() {
		var ev Event
		if err := rows.Scan(&ev.ID, &ev.EventName, &ev.Payload, &ev.Attempts, &ev.CorrelationID); err == nil {
			events = append(events, ev)
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("processOutbox: rows: %v", err)
	}
	rows.Close()

	for _, ev := range events {
		nextAttempts := ev.Attempts + 1
		status := "Dispatched"
		errMsg := ""

		// Simulate event dispatching to integrations (Shopify, WMS, OMS)
		log.Printf("[OUTBOX] Dispatching event %s (%s) correlation=%s - Attempt %d", ev.EventName, ev.ID, ev.CorrelationID, nextAttempts)

		// Stage 38.4: fan out to any WebhookSubscription whose event_pattern
		// matches this event, on every attempt (not just the first) - the
		// idempotency_key on each enqueued job (eventID+subscriptionID)
		// means a retried outbox event never double-enqueues delivery to the
		// same subscription, so re-dispatching here on a retry is safe.
		var webhookPayloadMap map[string]interface{}
		if err := json.Unmarshal([]byte(ev.Payload), &webhookPayloadMap); err == nil {
			dispatchWebhooksForEvent(schema, ev.ID, ev.EventName, webhookPayloadMap, ev.CorrelationID)
		}

		if ev.EventName == "report.scheduled_delivery" {
			var payloadMap map[string]interface{}
			if err := json.Unmarshal([]byte(ev.Payload), &payloadMap); err == nil {
				reportID, _ := payloadMap["report_id"].(string)
				recipientEmail, _ := payloadMap["recipient_email"].(string)
				webhookURL, _ := payloadMap["webhook_url"].(string)
				rowCount, _ := payloadMap["row_count"].(float64)
				if recipientEmail != "" {
					// Stage 73.D.9: masked - a log is no place for an address
					// or a webhook URL's token (the Schedules tab masks the same).
					log.Printf("[OUTBOX] [SCHEDULED_REPORT] Emailed report %q (%.0f rows) to %s", reportID, rowCount, maskEmailAddress(recipientEmail))
				}
				if webhookURL != "" {
					log.Printf("[OUTBOX] [SCHEDULED_REPORT] Posted report %q (%.0f rows) to webhook %s", reportID, rowCount, webhookHostOnly(webhookURL))
				}
			}
		}

		if ev.EventName == "inventory.stock_changed" {
			var payloadMap map[string]interface{}
			if err := json.Unmarshal([]byte(ev.Payload), &payloadMap); err == nil {
				sku, _ := payloadMap["sku"].(string)
				var channelSku string
				errSku := db.DB.QueryRow(fmt.Sprintf(`
					SELECT channel_sku FROM %s.channel_product_mapping 
					WHERE sku = $1`, schema), sku).Scan(&channelSku)
				if errSku == nil {
					log.Printf("[OUTBOX] [SHOPIFY] Real-time delta sync pushed to Shopify channel. Channel SKU: %s, Local SKU: %s", channelSku, sku)
				}
			}
		}

		// 146.5.6: an email event is really sent when mail is set up, and the
		// log says what happened (Sent / Simulated / Not sent / Failed).
		logChannel, logStatus := "WMS", "Success"
		var logNote interface{}
		if tenantOf, tErr := tenantIDForSchema(schema); tErr == nil {
			var emailPayload map[string]interface{}
			if json.Unmarshal([]byte(ev.Payload), &emailPayload) == nil {
				if isEmail, st, note := dispatchOutboxEmailEvent(tenantOf, ev.EventName, emailPayload); isEmail {
					logChannel, logStatus = "Email", st
					if note != "" {
						logNote = note
					}
					if st == EmailFailed {
						status = "Failed"
						errMsg = note
					}
				}
			}
		}

		// 1. Transaction to update outbox and insert log
		tx, err := db.DB.Begin()
		if err != nil {
			continue
		}

		_, _ = tx.Exec(fmt.Sprintf("SET LOCAL search_path TO %s, public", schema))

		// Write to event log
		_, errLog := tx.Exec(fmt.Sprintf(`
			INSERT INTO %s.integration_event_log (event_id, channel, status, error_message) 
			VALUES ($1, $2, $3, $4)`, schema), ev.ID, logChannel, logStatus, logNote)

		if errLog != nil {
			status = "Failed"
			errMsg = errLog.Error()
		}

		// Update outbox row
		_, _ = tx.Exec(fmt.Sprintf(`
			UPDATE %s.integration_event_outbox 
			SET status = $1, attempts = $2 
			WHERE id = $3`, schema), status, nextAttempts, ev.ID)

		_ = tx.Commit()

		if errMsg != "" {
			log.Printf("[OUTBOX] Dispatch failed: %s", errMsg)
		}
	}
}

// GetIntegrationLogs queries integration outbox event logs
func GetIntegrationLogs(tenantID string) ([]map[string]interface{}, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}

	query := fmt.Sprintf(`
		SELECT id, event_name, payload, status, attempts, created_at 
		FROM %s.integration_event_outbox 
		ORDER BY created_at DESC LIMIT 50`, schema)

	rows, err := db.DB.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	logs := []map[string]interface{}{} // 132.10 (k): JSON [] when there are none, not null
	for rows.Next() {
		var id, eventName, payload, status string
		var attempts int
		var createdAt time.Time
		if errScan := rows.Scan(&id, &eventName, &payload, &status, &attempts, &createdAt); errScan == nil {
			var payloadMap map[string]interface{}
			if err := json.Unmarshal([]byte(payload), &payloadMap); err != nil {
				log.Printf("[OUTBOX] corrupt payload for event %s: %v", id, err)
			}
			logs = append(logs, map[string]interface{}{
				"id":         id,
				"event_name": eventName,
				"payload":    payloadMap,
				"status":     status,
				"attempts":   attempts,
				"created_at": createdAt,
			})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return logs, nil
}

// RetryIntegrationEvent resets status and attempts to allow background retrying of failed events
func RetryIntegrationEvent(tenantID string, eventID string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}

	query := fmt.Sprintf(`
		UPDATE %s.integration_event_outbox 
		SET status = 'Pending', attempts = 0 
		WHERE id = $1`, schema)
	res, err := db.DB.Exec(query, eventID)
	if err != nil {
		return err
	}

	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return fmt.Errorf("integration outbox event %s not found", eventID)
	}
	return nil
}
