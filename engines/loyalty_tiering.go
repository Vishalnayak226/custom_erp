package engines

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"
	"wholeops_erp/db"
)

// Stage 26.7.3: Loyalty tiering + accrual/expiry. loyalty_tier_rules
// (db/migrations/migrations_stage26_7_crm_loyalty.sql) is a small self-service admin
// config table, the same pattern as approval_rules (Stage 24.8): a tier's
// min_spend threshold and its earn_multiplier. Customer.loyalty_tier is an
// additive field, recomputed after every earn (RecomputeLoyaltyTier) off
// lifetime POSCart spend - never manually authoritative, mirroring
// GetLoyaltyBalance's own "never a stored/editable source of truth" rule
// one level up.

// LoyaltyTierRule is one tier's threshold/multiplier.
type LoyaltyTierRule struct {
	ID             int     `json:"id"`
	Tier           string  `json:"tier"`
	MinSpend       float64 `json:"min_spend"`
	EarnMultiplier float64 `json:"earn_multiplier"`
	// Stage 73.3.1: what the tier gives (shown to the cashier), and how many
	// days a customer keeps it after their spend drops below its threshold.
	Benefits  string `json:"benefits"`
	GraceDays int    `json:"grace_days"`
}

// GetLoyaltyTierRules lists every configured tier, lowest threshold first.
func GetLoyaltyTierRules(tenantID string) ([]LoyaltyTierRule, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(
		`SELECT id, tier, min_spend, earn_multiplier, COALESCE(benefits, ''), COALESCE(grace_days, 0) FROM %s.loyalty_tier_rules ORDER BY min_spend ASC`, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var rules []LoyaltyTierRule
	for rows.Next() {
		var r LoyaltyTierRule
		if err := rows.Scan(&r.ID, &r.Tier, &r.MinSpend, &r.EarnMultiplier, &r.Benefits, &r.GraceDays); err != nil {
			return nil, err
		}
		rules = append(rules, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return rules, nil
}

// UpsertLoyaltyTierRule creates or edits one tier's threshold/multiplier.
func UpsertLoyaltyTierRule(tenantID, tier string, minSpend, earnMultiplier float64) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	if tier == "" {
		return fmt.Errorf("tier is required")
	}
	if earnMultiplier <= 0 {
		return fmt.Errorf("earn_multiplier must be positive")
	}
	if minSpend < 0 {
		return fmt.Errorf("min_spend cannot be negative")
	}
	_, err = db.DB.Exec(fmt.Sprintf(`
		INSERT INTO %s.loyalty_tier_rules (tier, min_spend, earn_multiplier) VALUES ($1, $2, $3)
		ON CONFLICT (tier) DO UPDATE SET min_spend = EXCLUDED.min_spend, earn_multiplier = EXCLUDED.earn_multiplier`, schema),
		tier, minSpend, earnMultiplier)
	return err
}

// SaveLoyaltyTierRule (Stage 73.3.1) creates or edits a whole tier from the
// Loyalty screen: threshold, multiplier, benefits and grace.
func SaveLoyaltyTierRule(tenantID string, r LoyaltyTierRule) error {
	_, err := SaveLoyaltyTierRuleRenamed(tenantID, r)
	return err
}

// SaveLoyaltyTierRuleRenamed is SaveLoyaltyTierRule for the Tiers screen: a
// saved tier (ID set) whose name changed is renamed first (RenameLoyaltyTier,
// 397.1), once the numbers have passed, and the rename is returned (nil when
// the name did not change).
func SaveLoyaltyTierRuleRenamed(tenantID string, r LoyaltyTierRule) (*LoyaltyTierRename, error) {
	r.Tier = strings.TrimSpace(r.Tier)
	switch {
	case r.Tier == "":
		return nil, fmt.Errorf("tier is required")
	case r.EarnMultiplier <= 0:
		return nil, fmt.Errorf("earn_multiplier must be positive")
	case r.MinSpend < 0:
		return nil, fmt.Errorf("min_spend cannot be negative")
	case r.GraceDays < 0:
		return nil, fmt.Errorf("grace_days cannot be negative")
	}
	var renamed *LoyaltyTierRename
	if r.ID > 0 {
		var err error
		if renamed, err = RenameLoyaltyTier(tenantID, r.ID, r.Tier); err != nil {
			return nil, err
		}
	}
	if err := UpsertLoyaltyTierRule(tenantID, r.Tier, r.MinSpend, r.EarnMultiplier); err != nil {
		return renamed, err
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return renamed, err
	}
	_, err = db.DB.Exec(fmt.Sprintf(`UPDATE %s.loyalty_tier_rules SET benefits = $2, grace_days = $3 WHERE tier = $1`, schema), r.Tier, r.Benefits, r.GraceDays)
	return renamed, err
}

// LoyaltyTierRename is what renaming a tier moved (397.1).
type LoyaltyTierRename struct {
	From      string `json:"from"`
	To        string `json:"to"`
	Customers int64  `json:"customers"`
	Offers    int64  `json:"offers"`
	Rules     int    `json:"rules"` // segment and journey definitions
}

// RenameLoyaltyTier (397.1) gives a saved tier a new name. The name is the
// tier's key wherever it is used, so one transaction moves it in the rule,
// on every customer holding it, in offers and bonus-points offers aimed at
// it (customer_tier), and in segment and journey rules that test it - every
// version, so a campaign pinned to an old version still finds the same
// customers. The customer timeline keeps the old name: it records what
// happened. Returns nil, nil when the name is unchanged.
func RenameLoyaltyTier(tenantID string, id int, newName string) (*LoyaltyTierRename, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return nil, fmt.Errorf("tier is required")
	}
	if len([]rune(newName)) > 50 {
		return nil, fmt.Errorf("a tier name can be at most 50 characters")
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var old string
	if err := tx.QueryRow(fmt.Sprintf(`SELECT tier FROM %s.loyalty_tier_rules WHERE id = $1 FOR UPDATE`, schema), id).Scan(&old); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("that tier no longer exists - refresh the page")
		}
		return nil, err
	}
	if old == newName {
		return nil, nil
	}
	var clash string
	switch err := tx.QueryRow(fmt.Sprintf(`SELECT tier FROM %s.loyalty_tier_rules WHERE LOWER(tier) = LOWER($1) AND id <> $2 LIMIT 1`, schema), newName, id).Scan(&clash); err {
	case nil:
		return nil, fmt.Errorf("a tier named %s already exists", clash)
	case sql.ErrNoRows:
	default:
		return nil, err
	}
	if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.loyalty_tier_rules SET tier = $2 WHERE id = $1`, schema), id, newName); err != nil {
		return nil, err
	}
	out := &LoyaltyTierRename{From: old, To: newName}
	// Customers and offers compare the name without case (pos_offers.go,
	// loyalty_bonus.go), so the move does too.
	for _, m := range []struct {
		doctype, field string
		n              *int64
	}{{"Customer", "loyalty_tier", &out.Customers}, {"Offer", "customer_tier", &out.Offers}} {
		res, err := tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = jsonb_set(data, ARRAY[$4::text], to_jsonb($2::text)), updated_at = CURRENT_TIMESTAMP
			WHERE doctype = $3 AND LOWER(data->>$4::text) = LOWER($1)`, schema), old, newName, m.doctype, m.field)
		if err != nil {
			return nil, err
		}
		*m.n, _ = res.RowsAffected()
	}
	for _, d := range []struct{ table, key, col string }{
		{"crm_segment_versions", "segment_id || ':' || version", "definition"},
		{"crm_journey_versions", "journey_id || ':' || version", "definition"},
		{"crm_journeys", "id", "draft"},
	} {
		n, err := renameTierInDefinitions(tx, schema, d.table, d.key, d.col, old, newName)
		if err != nil {
			return nil, err
		}
		out.Rules += n
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

// renameTierInDefinitions rewrites every {"field": "tier", "value": from}
// rule inside one JSON column of segment or journey definitions; key is the
// row's key as a text expression. It returns how many rows changed.
func renameTierInDefinitions(tx *sql.Tx, schema, table, key, col, from, to string) (int, error) {
	rows, err := tx.Query(fmt.Sprintf(`SELECT %[3]s, %[4]s::text FROM %[1]s.%[2]s WHERE %[4]s::text LIKE $1 FOR UPDATE`, schema, table, key, col), `%"tier"%`)
	if err != nil {
		return 0, err
	}
	type change struct{ key, def string }
	var changes []change
	for rows.Next() {
		var k, raw string
		if err := rows.Scan(&k, &raw); err != nil {
			rows.Close()
			return 0, err
		}
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.UseNumber()
		var def interface{}
		if dec.Decode(&def) != nil || !renameTierInRule(def, from, to) {
			continue
		}
		b, err := json.Marshal(def)
		if err != nil {
			rows.Close()
			return 0, err
		}
		changes = append(changes, change{k, string(b)})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, c := range changes {
		if _, err := tx.Exec(fmt.Sprintf(`UPDATE %[1]s.%[2]s SET %[4]s = $2::jsonb WHERE %[3]s = $1`, schema, table, key, col), c.key, c.def); err != nil {
			return 0, err
		}
	}
	return len(changes), nil
}

// renameTierInRule walks a definition and renames tier rules in place.
func renameTierInRule(node interface{}, from, to string) bool {
	changed := false
	switch n := node.(type) {
	case map[string]interface{}:
		if f, _ := n["field"].(string); f == "tier" {
			if v, ok := n["value"].(string); ok && strings.EqualFold(strings.TrimSpace(v), from) {
				n["value"] = to
				changed = true
			}
		}
		for _, v := range n {
			if renameTierInRule(v, from, to) {
				changed = true
			}
		}
	case []interface{}:
		for _, v := range n {
			if renameTierInRule(v, from, to) {
				changed = true
			}
		}
	}
	return changed
}

// DeleteLoyaltyTierRule removes one tier - the admin screen's counterpart
// to UpsertLoyaltyTierRule, same convention as DeleteApprovalRule.
func DeleteLoyaltyTierRule(tenantID string, ruleID int) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	res, err := db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.loyalty_tier_rules WHERE id = $1`, schema), ruleID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("loyalty tier rule %d not found", ruleID)
	}
	return nil
}

func customerLoyaltyTier(schema, customerID string) string {
	var dataStr string
	if err := db.DB.QueryRow(fmt.Sprintf(
		`SELECT data FROM %s.documents WHERE doctype = 'Customer' AND id = $1`, schema), customerID).Scan(&dataStr); err != nil {
		return ""
	}
	var data map[string]interface{}
	if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
		return ""
	}
	tier, _ := data["loyalty_tier"].(string)
	return tier
}

// loyaltyEarnMultiplierForCustomer looks up the customer's current tier's
// earn_multiplier - 1 (no boost) if the customer has no formal Customer
// record, no tier set yet, or no rule matches, so tiering is purely additive
// on top of the flat rate rather than a hard dependency of it.
func loyaltyEarnMultiplierForCustomer(tenantID, customerID string) float64 {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return 1
	}
	tier := customerLoyaltyTier(schema, customerID)
	if tier == "" {
		return 1
	}
	var multiplier float64
	if err := db.DB.QueryRow(fmt.Sprintf(
		`SELECT earn_multiplier FROM %s.loyalty_tier_rules WHERE tier = $1`, schema), tier).Scan(&multiplier); err != nil {
		return 1
	}
	return multiplier
}

// RecomputeLoyaltyTier re-evaluates a customer's tier off lifetime Paid
// POSCart spend against loyalty_tier_rules' thresholds (highest threshold
// met wins), and updates Customer.loyalty_tier if it changed. A customer
// with no formal Customer record (e.g. a walk-in identified only by ID) or
// no configured rules is not an error - there's simply nothing to store.
func RecomputeLoyaltyTier(tenantID, customerID string) (string, error) {
	tier, _, err := recomputeLoyaltyTierChanged(tenantID, customerID)
	return tier, err
}

// recomputeLoyaltyTierChanged is RecomputeLoyaltyTier that also says whether
// the stored tier moved (Stage 146.1.1: the daily pass counts changes, and
// every move lands on the customer's timeline).
func recomputeLoyaltyTierChanged(tenantID, customerID string) (string, bool, error) {
	return recomputeLoyaltyTier(tenantID, customerID, false)
}

// recomputeLoyaltyTier with dropOnly set never promotes: the re-check before an
// earn may drop a lapsed tier, but a bill must not lift its own tier before it
// earns (the post-earn pass promotes, as it always did).
func recomputeLoyaltyTier(tenantID, customerID string, dropOnly bool) (string, bool, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", false, err
	}
	// Stage 73.3.1: spend is what the customer's paid bills took (amount_paid,
	// recorded since 73.3.1; older bills' lines less their offer) less what was
	// refunded on them, over the tier window - lifetime when
	// loyalty.tier_window_days is 0. Before this, every bill read 0 here,
	// because nothing ever stored amount_paid, so no one was ever upgraded.
	lifetimeSpend, err := customerTierSpend(tenantID, schema, customerID)
	if err != nil {
		return "", false, err
	}

	rules, err := GetLoyaltyTierRules(tenantID)
	if err != nil {
		return "", false, err
	}
	newTier, newMin := "", -1.0
	for _, r := range rules { // lowest threshold first: the last one reached wins
		if lifetimeSpend >= r.MinSpend {
			newTier, newMin = r.Tier, r.MinSpend
		}
	}
	if newTier == "" && !loyaltyTierLapses(tenantID, schema, customerID) {
		return "", false, nil
	}

	var dataStr string
	if err := db.DB.QueryRow(fmt.Sprintf(
		`SELECT data FROM %s.documents WHERE doctype = 'Customer' AND id = $1`, schema), customerID).Scan(&dataStr); err != nil {
		return newTier, false, nil
	}
	var data map[string]interface{}
	if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
		return newTier, false, nil
	}
	existing, _ := data["loyalty_tier"].(string)
	if dropOnly && newMin >= tierMinSpend(rules, existing) {
		return existing, false, nil
	}
	since, _ := data["loyalty_tier_below_since"].(string)
	grace := 0
	for _, r := range rules {
		if r.Tier == existing {
			grace = r.GraceDays
		}
	}
	nextSince := ""
	switch {
	case existing != "" && newMin < tierMinSpend(rules, existing) && grace > 0:
		// Spend has dropped below the current tier: it is kept for that
		// tier's grace days, counted from the first time this was seen.
		nextSince = since
		if nextSince == "" {
			nextSince = BusinessToday()
		}
		if d, errD := time.Parse("2006-01-02", nextSince); errD == nil && time.Since(d) < time.Duration(grace)*24*time.Hour {
			newTier = existing
		} else {
			nextSince = ""
		}
	}
	if newTier == existing && nextSince == since {
		return newTier, false, nil
	}
	if nextSince == "" {
		delete(data, "loyalty_tier_below_since")
	} else {
		data["loyalty_tier_below_since"] = nextSince
	}
	data["loyalty_tier"] = newTier
	marshaled, err := json.Marshal(data)
	if err != nil {
		return newTier, false, err
	}
	if _, err = db.DB.Exec(fmt.Sprintf(
		`UPDATE %s.documents SET data = $1, updated_at = CURRENT_TIMESTAMP WHERE doctype = 'Customer' AND id = $2`, schema),
		marshaled, customerID); err != nil {
		return newTier, false, err
	}
	if newTier != existing {
		recordLoyaltyTierChange(schema, customerID, existing, newTier)
	}
	return newTier, newTier != existing, nil
}

// tierSpendCartsSQL picks a customer's paid bills inside the tier window
// ($1 customer, $2 window days, 0 = all time). Stage 166.1: it and the refund
// lookup below are served by the two partial indexes of migration 166_1
// (idx_documents_poscart_paid_customer, idx_documents_refund_original_order);
// before them each bill's tier check read every refund the client had.
const tierSpendCartsSQL = `FROM %s.documents WHERE doctype = 'POSCart' AND status = 'Paid' AND data->>'customer_id' = $1
	AND ($2::int = 0 OR created_at >= NOW() - make_interval(days => $2::int))`

// tierSpendPaidSQL sums what those bills took (format: schema).
const tierSpendPaidSQL = `SELECT COALESCE(SUM(` + posCartSpendSQL + `), 0) ` + tierSpendCartsSQL

// tierSpendRefundedSQL sums the processed refunds against those bills
// (format: schema, schema).
const tierSpendRefundedSQL = `SELECT COALESCE(SUM(COALESCE((data->>'net_amount')::numeric, (data->>'amount')::numeric, 0)), 0)
	FROM %s.documents WHERE doctype = 'RefundRequest' AND data->>'status' = 'Processed'
	AND data->>'original_order_id' IN (SELECT id ` + tierSpendCartsSQL + `)`

// tierMinSpend is a tier's threshold, -1 for none.
func tierMinSpend(rules []LoyaltyTierRule, tier string) float64 {
	for _, r := range rules {
		if r.Tier == tier {
			return r.MinSpend
		}
	}
	return -1
}

// posCartSpendSQL is what a paid POSCart took from its customer (Stage
// 73.3.1): amount_paid, which finalization records since then, or for an
// older bill its lines less its offer. Unqualified - for queries over
// documents with no alias.
const posCartSpendSQL = `COALESCE((data->>'amount_paid')::numeric,
	(SELECT COALESCE(SUM((i->>'qty')::numeric * (i->>'sale_price')::numeric), 0) FROM jsonb_array_elements(COALESCE(data->'items', '[]'::jsonb)) i)
	- COALESCE((data->>'offer_discount')::numeric, 0))`

// loyaltyExpiryReferenceDoctype tags the expiry sweep's own Burn rows so
// sweepLoyaltyExpiryForSchema can tell "already expired" apart from a
// customer-initiated redemption without a second transaction_type value -
// every existing balance query (GetLoyaltyBalance, the loyalty-summary/
// points-liability/RFM reports) already treats any non-Earn row as a
// deduction, so this needs zero changes to any of them.
const loyaltyExpiryReferenceDoctype = "LoyaltyExpiry"

// sweepLoyaltyExpiryForSchema expires lapsed Earn lots per customer. Not
// full FIFO lot-consumption (this ledger has no per-lot "remaining" tracking
// to consume against) - a documented approximation: it expires
// min(newly-lapsed-since-last-sweep, current balance), so a customer can
// never be pushed to a negative balance by a lot that a later redemption
// already effectively consumed. The same kind of deliberate simplification
// this file's other constants already carry.
func sweepLoyaltyExpiryForSchema(schema string) {
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT customer_id,
		       COALESCE(SUM(CASE WHEN transaction_type = 'Earn' AND expires_at IS NOT NULL AND expires_at <= CURRENT_TIMESTAMP THEN points ELSE 0 END), 0) AS expired_earned,
		       COALESCE(SUM(CASE WHEN transaction_type = 'Burn' AND reference_doctype = '%s' THEN points ELSE 0 END), 0) AS already_expired,
		       COALESCE(SUM(CASE WHEN transaction_type = 'Earn' THEN points ELSE -points END), 0) AS current_balance
		FROM %s.loyalty_point_ledger GROUP BY customer_id`, loyaltyExpiryReferenceDoctype, schema))
	if err != nil {
		log.Printf("[LOYALTY-EXPIRY] Failed to scan schema %s: %v", schema, err)
		return
	}
	type dueRow struct {
		customerID                                    string
		expiredEarned, alreadyExpired, currentBalance int
	}
	var due []dueRow
	for rows.Next() {
		var r dueRow
		if err := rows.Scan(&r.customerID, &r.expiredEarned, &r.alreadyExpired, &r.currentBalance); err == nil {
			due = append(due, r)
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("sweepLoyaltyExpiryForSchema: rows: %v", err)
	}
	rows.Close()

	for _, r := range due {
		toExpire := r.expiredEarned - r.alreadyExpired
		if toExpire <= 0 {
			continue
		}
		if toExpire > r.currentBalance {
			toExpire = r.currentBalance
		}
		if toExpire <= 0 {
			continue
		}
		if err := insertLoyaltyLedgerEntryInSchema(schema, r.customerID, "Burn", toExpire, loyaltyExpiryReferenceDoctype, "", nil); err != nil {
			log.Printf("[LOYALTY-EXPIRY] Failed to expire %d points for customer %s in schema %s: %v", toExpire, r.customerID, schema, err)
			continue
		}
		// Stage 73.2.12: when accruing, expired points release their liability
		// (breakage) - keyed per customer and day, so a re-run cannot repeat it.
		if loyaltyAccruesForSchema(schema) {
			var tenantID string
			if err := db.DB.QueryRow(`SELECT tenant_id FROM public.tenants WHERE schema_name = $1`, schema).Scan(&tenantID); err == nil {
				day := BusinessToday()
				if err := postLoyaltyValue(tenantID, loyaltyExpiryReferenceDoctype, r.customerID+":"+day, "LoyaltyExpiry:"+r.customerID+":"+day,
					int64(toExpire)*loyaltyPointValuePaise(tenantID), false, ""); err != nil {
					log.Printf("[LOYALTY-EXPIRY] %d points expired for %s but the liability was not released: %v", toExpire, r.customerID, err)
				}
			}
		}
	}
}

// StartLoyaltyExpiryWorker polls every tenant schema (re-queried each tick,
// same convention as StartOutboxWorker) for lapsed loyalty point lots.
func StartLoyaltyExpiryWorker(ctx context.Context, interval time.Duration) {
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
				schemas, err := sweepTenantSchemas("crm_loyalty")
				if err != nil {
					log.Printf("[LOYALTY-EXPIRY] Failed to list tenant schemas: %v", err)
					continue
				}
				for _, schema := range schemas {
					sweepLoyaltyExpiryForSchema(schema)
					runDailyLoyaltyTierPass(schema) // 146.1.1: off unless loyalty.tier_daily_reevaluation
				}
			}
		}
	}()
}
