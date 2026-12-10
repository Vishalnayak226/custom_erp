package engines

// Ask 403 (item 403.7): a gift card that expires with money left on it.
//
// With pos.gift_card_breakage on (off as shipped), an hourly sweep finds each
// Active or Partially redeemed card whose expiry date has passed with a
// balance left. For each card, in one transaction, it writes an EXPIRE event
// that takes the balance to zero and posts that amount from the card's
// liability account (2610) to Gift Card Breakage Income (4320, seeded by
// migrations_stage403_7_gift_card_breakage.sql). The card is locked and its
// status checked again first, and the ledger key carries the event's sequence
// number, so a second run posts nothing twice.
//
// A store manager can reinstate such a card with a reason and a new expiry
// date: a REINSTATE event gives the balance back and the posting is reversed.
// The Gift Card Breakage report lists both. How breakage is taxed is the
// accountant's call; nothing here posts tax.

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"strings"
	"time"

	"wholeops_erp/db"
)

const (
	SettingGiftCardBreakage = "pos.gift_card_breakage"
	AccountGiftCardBreakage = "4320"

	SVEventExpire    = "EXPIRE"
	SVEventReinstate = "REINSTATE"
)

func init() {
	RegisterSetting(SettingDefinition{Key: SettingGiftCardBreakage, Module: "Point of Sale", Label: "Expired gift cards to income",
		Type: SettingTypeBool, Default: "false",
		Description: "Each hour, the balance left on a gift card past its expiry date moves from the gift card liability to Gift Card Breakage Income (4320). A store manager can reinstate the card. Ask your accountant how breakage is taxed before turning this on."})
	RegisterReport(ReportDefinition{
		ID: "gift-card-breakage", Label: "Gift Card Breakage", Category: "Finance",
		Columns: []ReportColumn{
			{Key: "at", Label: "When"}, {Key: "card", Label: "Card"}, {Key: "card_id", Label: "Card ID"}, {Key: "event", Label: "Event"},
			{Key: "income", Label: "To income"}, {Key: "user", Label: "User"}, {Key: "reason", Label: "Reason"},
		},
		Params: []ReportParam{{Key: "from", Label: "From", Type: "date"}, {Key: "to", Label: "To", Type: "date"}},
		Run:    giftCardBreakageReport,
	})
}

// StartGiftCardBreakageWorker runs the sweep every interval on the server
// that leads the schedulers, for each client that turned the setting on.
func StartGiftCardBreakageWorker(ctx context.Context, interval time.Duration) {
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
					log.Printf("[GIFT-CARD-BREAKAGE] Failed to list tenant schemas: %v", err)
					continue
				}
				for _, schema := range schemas {
					if !GetSettingBoolForSchema(schema, SettingGiftCardBreakage) {
						continue
					}
					tenantID, err := tenantIDForSchema(schema)
					if err != nil {
						continue
					}
					if n, err := SweepGiftCardBreakage(tenantID); err != nil {
						log.Printf("[GIFT-CARD-BREAKAGE] %s: %d card(s) moved to income, then: %v", schema, n, err)
					} else if n > 0 {
						log.Printf("[GIFT-CARD-BREAKAGE] %s: %d expired card(s) moved to income", schema, n)
					}
				}
			}
		}
	}()
}

// SweepGiftCardBreakage moves every expired card's balance to income and
// returns how many cards it moved. One card that cannot post (a closed
// period) does not hold up the others; the first such error is returned and
// the card is tried again on the next sweep.
func SweepGiftCardBreakage(tenantID string) (int, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return 0, err
	}
	today := BusinessToday()
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT instrument_id FROM %s.stored_value_instruments
		WHERE status IN ($1, $2) AND balance_paise > 0 AND expires_on IS NOT NULL AND expires_on < $3::date
		ORDER BY expires_on, instrument_id LIMIT 1000`, schema), SVStatusActive, SVStatusPartial, today)
	if err != nil {
		return 0, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	rows.Close()
	moved := 0
	var firstErr error
	for _, id := range ids {
		ok, err := expireGiftCard(tenantID, schema, id, today)
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("card %s: %v", id, err)
			}
			continue
		}
		if ok {
			moved++
		}
	}
	return moved, firstErr
}

// expireGiftCard moves one card's balance to income; false when another run
// or a sale got there first.
func expireGiftCard(tenantID, schema, instrumentID, today string) (bool, error) {
	tx, err := db.DB.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	c, err := scanSVCard(tx.QueryRow(fmt.Sprintf(`SELECT %s FROM %s.stored_value_instruments WHERE instrument_id = $1 FOR UPDATE`, svCardColumns, schema), instrumentID))
	if err != nil {
		return false, err
	}
	if c.effectiveStatus(today) != SVStatusExpired || c.Balance <= 0 {
		return false, nil
	}
	p, err := LoadStoredValueProfile(tenantID, c.Profile)
	if err != nil {
		return false, err
	}
	amount := c.Balance
	src := svSource{Doctype: "GiftCard", ID: c.ID, User: "system", Reason: "expired " + c.ExpiresOn}
	entryID, err := appendSVEvent(tx, schema, &c, SVEventExpire, -amount, SVStatusExpired, src, fmt.Sprintf("breakage|%s|%d", c.ID, c.Seq+1))
	if err != nil {
		return false, err
	}
	if err := PostDoubleEntryTx(tx, tenantID, schema, "StoredValue", c.ID,
		map[string]int64{p.LiabilityAccount: amount}, map[string]int64{AccountGiftCardBreakage: amount},
		"", fmt.Sprintf("StoredValue:%d:EXPIRE", entryID)); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// ReinstateStoredValue gives a card whose balance went to income its balance
// back until a new expiry date, and reverses the posting. Store manager.
func ReinstateStoredValue(tenantID, user, number, reason, newExpiry string) (*StoredValueCardView, error) {
	number = NormalizeCardNumber(number)
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, &ValidationError{Code: "POSOFF-0434", SubFor: MaskCardNumber(number), Message: "say why the card is being reinstated"}
	}
	newExpiry = strings.TrimSpace(newExpiry)
	if _, err := time.Parse("2006-01-02", newExpiry); err != nil || newExpiry <= BusinessToday() {
		return nil, &ValidationError{Code: "POSOFF-0434", SubFor: MaskCardNumber(number), Message: "give the card a new expiry date after today"}
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	c, err := lockSVCardByNumber(tx, schema, number)
	if err != nil {
		return nil, err
	}
	notExpired := &ValidationError{Code: "POSOFF-0434", SubFor: MaskCardNumber(number), Message: fmt.Sprintf("card %s is %s - only a card whose balance went to income on expiry can be reinstated", MaskCardNumber(number), strings.ToLower(c.effectiveStatus(BusinessToday())))}
	if c.Status != SVStatusExpired {
		return nil, notExpired
	}
	var expireEntry, amount int64
	err = tx.QueryRow(fmt.Sprintf(`SELECT entry_id, -amount_paise FROM %s.stored_value_ledger
		WHERE instrument_id = $1 AND event_type = $2 ORDER BY event_seq DESC LIMIT 1`, schema), c.ID, SVEventExpire).Scan(&expireEntry, &amount)
	if err == sql.ErrNoRows || (err == nil && amount <= 0) {
		return nil, notExpired
	}
	if err != nil {
		return nil, err
	}
	p, err := LoadStoredValueProfile(tenantID, c.Profile)
	if err != nil {
		return nil, err
	}
	src := svSource{Doctype: "GiftCard", ID: c.ID, User: user, Reason: reason}
	entryID, err := appendSVEvent(tx, schema, &c, SVEventReinstate, amount, "", src, fmt.Sprintf("reinstate|%d", expireEntry))
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.stored_value_instruments SET expires_on = $2::date WHERE instrument_id = $1`, schema), c.ID, newExpiry); err != nil {
		return nil, err
	}
	if err := PostDoubleEntryTx(tx, tenantID, schema, "StoredValue", c.ID,
		map[string]int64{AccountGiftCardBreakage: amount}, map[string]int64{p.LiabilityAccount: amount},
		"", fmt.Sprintf("StoredValue:%d:REINSTATE", entryID)); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return StoredValueBalance(tenantID, number)
}

func giftCardBreakageReport(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT l.created_at, CASE WHEN i.card_last4 IS NOT NULL THEN '**** ' || i.card_last4 ELSE i.card_number END, i.instrument_id,
		l.event_type, l.amount_paise, COALESCE(l.user_name, ''), COALESCE(l.reason, '')
		FROM %[1]s.stored_value_ledger l JOIN %[1]s.stored_value_instruments i ON i.instrument_id = l.instrument_id
		WHERE l.event_type IN ($1, $2)
		  AND ($3 = '' OR l.created_at >= public.erp_day_start($3::date)) AND ($4 = '' OR l.created_at < public.erp_day_start($4::date + 1))
		ORDER BY l.created_at DESC, l.entry_id DESC LIMIT 20001`, schema),
		SVEventExpire, SVEventReinstate, strings.TrimSpace(params["from"]), strings.TrimSpace(params["to"]))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]interface{}{}
	for rows.Next() {
		var at time.Time
		var card, id, event, user, reason string
		var amount int64
		if err := rows.Scan(&at, &card, &id, &event, &amount, &user, &reason); err != nil {
			return nil, err
		}
		label := "Expired"
		if event == SVEventReinstate {
			label = "Reinstated"
		}
		out = append(out, map[string]interface{}{
			"at": at.Format("2006-01-02 15:04"), "card": svShown(card), "card_id": id, "event": label,
			"income": PaiseToRupees(-amount), "user": user, "reason": reason,
		})
	}
	return out, rows.Err()
}
