package engines

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"
	"wholeops_erp/db"
)

// Pine Labs tables are created in migration.sql section 35:
//   tenant_default.pinelabs_credentials  (terminal_id, api_key, merchant_id, base_url, active)
//   tenant_default.pinelabs_transactions  (transaction_id, terminal_id, cart_number, amount, status, payment_mode, reconciled, reconciled_at, created_at)

// SavePineLabsCredential stores or updates Pine Labs Plutus terminal credentials.
func SavePineLabsCredential(tenantID, terminalID, apiKey, merchantID, baseURL string) error {
	return SavePineLabsCredentialBy(tenantID, terminalID, apiKey, merchantID, baseURL, "", "")
}

// SavePineLabsCredentialBy (49.8.5) also records who saved it and an
// optional expiry (a date or RFC3339; blank = none).
func SavePineLabsCredentialBy(tenantID, terminalID, apiKey, merchantID, baseURL, savedBy, expiresAt string) error {
	if err := checkConnectorRehearsal(tenantID, "pinelabs", terminalID, savedBy); err != nil {
		return err
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	expiry, err := parseCredentialExpiry(expiresAt)
	if err != nil {
		return err
	}
	query := fmt.Sprintf(`
		INSERT INTO %s.pinelabs_credentials (terminal_id, api_key, merchant_id, base_url, active, saved_by, expires_at)
		VALUES ($1, $2, $3, $4, TRUE, NULLIF($5, ''), $6)
		ON CONFLICT (terminal_id) DO UPDATE SET
			api_key = EXCLUDED.api_key,
			merchant_id = EXCLUDED.merchant_id,
			base_url = EXCLUDED.base_url,
			active = TRUE,
			saved_by = COALESCE(EXCLUDED.saved_by, pinelabs_credentials.saved_by),
			expires_at = EXCLUDED.expires_at,
			updated_at = CURRENT_TIMESTAMP`, schema)
	_, err = db.DB.Exec(query, terminalID, apiKey, merchantID, baseURL, savedBy, expiry)
	return err
}

// GetPineLabsCredentials retrieves active Pine Labs terminal credentials.
func GetPineLabsCredentials(tenantID string) ([]map[string]interface{}, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT terminal_id, merchant_id, base_url, active, created_at, `+credentialMetaColumns+`
		FROM %s.pinelabs_credentials
		ORDER BY created_at DESC`, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var creds []map[string]interface{}
	for rows.Next() {
		var terminalID, merchantID, baseURL, createdAt, owner string
		var active bool
		var lastUsed, expires sql.NullTime
		if err := rows.Scan(&terminalID, &merchantID, &baseURL, &active, &createdAt, &owner, &lastUsed, &expires); err == nil {
			row := map[string]interface{}{
				"terminal_id": terminalID,
				"merchant_id": merchantID,
				"base_url":    baseURL,
				"active":      active,
				"created_at":  createdAt,
			}
			credentialMetaFields(row, owner, lastUsed, expires)
			creds = append(creds, row)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return creds, nil
}

// RecordPineLabsTransaction records a payment transaction from a Pine Labs
// Plutus terminal into the ERP. This is called when a POS checkout is
// completed via a Pine Labs terminal (the terminal sends a payment
// confirmation callback, or the cashier enters the terminal response code).
func RecordPineLabsTransaction(tenantID, transactionID, terminalID, cartNumber string, amount float64, paymentMode string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}

	// POSOFF-0243 (Stage 25.7): "Payment terminal not mapped" - previously
	// any terminal_id string was accepted with zero validation; a terminal
	// with no active pinelabs_credentials row is exactly "not mapped" (no
	// admin has configured it via POST /api/v1/integrations/pinelabs/credentials).
	var terminalActive bool
	var expires sql.NullTime
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT active, expires_at FROM %s.pinelabs_credentials WHERE terminal_id = $1`, schema), terminalID).Scan(&terminalActive, &expires)
	if err == sql.ErrNoRows || (err == nil && !terminalActive) {
		return &ValidationError{Code: "POSOFF-0243", Message: fmt.Sprintf("payment terminal %q is not mapped or inactive - configure it before recording transactions", terminalID)}
	} else if err != nil {
		return err
	}
	// 49.8.5: an expired terminal credential is "not mapped" too; a live
	// one records its use.
	if credentialExpired(expires) {
		return &ValidationError{Code: "POSOFF-0243", Message: fmt.Sprintf("payment terminal %q's credentials expired on %s - save new ones", terminalID, expires.Time.UTC().Format("2006-01-02"))}
	}
	touchCredentialUse(schema, "pinelabs_credentials", "terminal_id", terminalID)

	// Check for duplicate transaction
	var exists bool
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT EXISTS(
			SELECT 1 FROM %s.pinelabs_transactions WHERE transaction_id = $1
		)`, schema), transactionID).Scan(&exists)
	if err != nil {
		return err
	}
	if exists {
		return fmt.Errorf("TRANSACTION_ALREADY_RECORDED")
	}

	query := fmt.Sprintf(`
		INSERT INTO %s.pinelabs_transactions (transaction_id, terminal_id, cart_number, amount, status, payment_mode)
		VALUES ($1, $2, $3, $4, 'Completed', $5)`, schema)
	_, err = db.DB.Exec(query, transactionID, terminalID, cartNumber, amount, paymentMode)
	if err != nil {
		return err
	}

	LogAuditEvent(tenantID, "system", "PINELABS_TRANSACTION_RECORDED", "SUCCESS",
		fmt.Sprintf("txn=%s terminal=%s cart=%s amount=%.2f", transactionID, terminalID, cartNumber, amount))
	return nil
}

// ReconcilePineLabsTransactions matches Pine Labs terminal transactions
// against POSCart documents to ensure every terminal payment has a
// corresponding completed sale in the ERP. Returns a reconciliation summary.
func ReconcilePineLabsTransactions(tenantID string) (map[string]interface{}, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}

	// Find all unreconciled Pine Labs transactions
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT pt.id, pt.transaction_id, pt.terminal_id, pt.cart_number, pt.amount, pt.payment_mode, pt.created_at
		FROM %s.pinelabs_transactions pt
		WHERE pt.reconciled = FALSE
		ORDER BY pt.created_at ASC`, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var reconciled int
	var failed int
	var errors []string

	for rows.Next() {
		var id int
		var transactionID, terminalID, cartNumber, paymentMode, createdAt string
		var amount float64
		if err := rows.Scan(&id, &transactionID, &terminalID, &cartNumber, &amount, &paymentMode, &createdAt); err != nil {
			continue
		}

		// Check if the corresponding POSCart exists and is Paid
		var cartStatus string
		err = db.DB.QueryRow(fmt.Sprintf(`
			SELECT status FROM %s.documents
			WHERE doctype = 'POSCart' AND id = $1`, schema), cartNumber).Scan(&cartStatus)
		if err != nil {
			errors = append(errors, fmt.Sprintf("txn=%s: cart %s not found", transactionID, cartNumber))
			failed++
			continue
		}

		if cartStatus != "Paid" {
			errors = append(errors, fmt.Sprintf("txn=%s: cart %s status is %s (expected Paid)", transactionID, cartNumber, cartStatus))
			failed++
			continue
		}

		// Mark as reconciled
		_, err = db.DB.Exec(fmt.Sprintf(`
			UPDATE %s.pinelabs_transactions
			SET reconciled = TRUE, reconciled_at = CURRENT_TIMESTAMP
			WHERE id = $1`, schema), id)
		if err != nil {
			errors = append(errors, fmt.Sprintf("txn=%s: failed to mark reconciled: %v", transactionID, err))
			failed++
			continue
		}
		reconciled++
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	result := map[string]interface{}{
		"reconciled": reconciled,
		"failed":     failed,
		"errors":     errors,
	}
	return result, nil
}

// ListPineLabsTransactions returns all Pine Labs transactions for a tenant.
func ListPineLabsTransactions(tenantID string) ([]map[string]interface{}, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT transaction_id, terminal_id, cart_number, amount, status, payment_mode, reconciled, created_at
		FROM %s.pinelabs_transactions
		ORDER BY created_at DESC LIMIT 50`, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var txns []map[string]interface{}
	for rows.Next() {
		var transactionID, terminalID, cartNumber, status, paymentMode, createdAt string
		var amount float64
		var reconciled bool
		if err := rows.Scan(&transactionID, &terminalID, &cartNumber, &amount, &status, &paymentMode, &reconciled, &createdAt); err == nil {
			txns = append(txns, map[string]interface{}{
				"transaction_id": transactionID,
				"terminal_id":    terminalID,
				"cart_number":    cartNumber,
				"amount":         amount,
				"status":         status,
				"payment_mode":   paymentMode,
				"reconciled":     reconciled,
				"created_at":     createdAt,
			})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return txns, nil
}

// StartPineLabsReconciliationWorker periodically runs reconciliation of
// unreconciled Pine Labs transactions against POSCart documents.
func StartPineLabsReconciliationWorker(ctx context.Context, interval time.Duration) {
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
					log.Printf("[PINELABS] Failed to list tenant schemas: %v", err)
					continue
				}
				for _, schema := range schemas {
					tenantID := schemaToTenantID(schema)
					if tenantID == "" {
						continue
					}
					result, err := ReconcilePineLabsTransactions(tenantID)
					if err != nil {
						LogBackgroundJobError("PINELABS", "Reconciliation", schema, err)
						continue
					}
					rec, _ := result["reconciled"].(int)
					fail, _ := result["failed"].(int)
					if rec > 0 || fail > 0 {
						log.Printf("[PINELABS] Reconciliation for %s: %d reconciled, %d failed", schema, rec, fail)
					}
				}
			}
		}
	}()
}

// schemaToTenantID is a helper to resolve a schema name back to a tenant_id.
// "" means no client could be resolved - never "the default client"
// (db.GetTenantSchema would read it that way), so every caller checks it
// (Stage 49.3.2, TestStage4932NoSilentDefaultClient). tenant_default is
// "default" even on a database whose registry has no row for it.
func schemaToTenantID(schema string) string {
	tenantID, err := tenantIDForSchema(schema)
	if err != nil {
		return ""
	}
	return tenantID
}
