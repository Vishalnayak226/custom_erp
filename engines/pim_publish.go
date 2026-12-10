package engines

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"
	"wholeops_erp/db"
)

// Channel Publishing (Stage 15.2, PIM Blueprint V2 §7/§11/§14). The queue
// worker resolves the channel's platform to a registered connector
// (engines/connector.go: Shopify, BigCommerce, Magento / AdobeCommerce) and
// calls its PublishProduct with the channel's stored credential. A channel
// with no platform, "Generic" or an unrecognised one falls back to the stub
// connector, which makes no outbound call and returns a fabricated
// STUB-<item> external id - a stated fallback, not a real publish. A
// Shopify channel goes through the Shopify page's publish instead
// (publishOneShopifyJob, Stage 135.22), so its product is linked. Events
// reuse the existing outbox (engines.PublishEvent, engines/outbox.go)
// rather than a new system.

type PublishReadiness struct {
	Ready         bool     `json:"ready"`
	MissingFields []string `json:"missing_fields"`
}

// CheckPublishReadiness validates an item is 100% complete for the
// channel's default_locale (including that channel's own mandatory field
// mappings, via CalculateCompleteness's channelID param) and has its
// category mapped, before allowing a publish to be queued.
func CheckPublishReadiness(tenantID, itemCode, channelCode string) (*PublishReadiness, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}

	var defaultLocale string
	if err := db.DB.QueryRow(channelByRefSQL(schema, `COALESCE(data->>'default_locale', 'en')`), channelCode).Scan(&defaultLocale); err != nil {
		return nil, fmt.Errorf("channel not found: %v", err)
	}
	if defaultLocale == "" {
		defaultLocale = "en"
	}

	comp, err := CalculateCompleteness(tenantID, itemCode, defaultLocale, channelCode)
	if err != nil {
		return nil, err
	}
	missing := append([]string{}, comp.MissingFields...)

	itemData, _, err := fetchItemDoc(tenantID, itemCode)
	if err != nil {
		return nil, err
	}
	if category, _ := itemData["category"].(string); category != "" {
		var mapCount int
		_ = db.DB.QueryRow(fmt.Sprintf(`
			SELECT COUNT(*) FROM %s.documents
			WHERE doctype = 'ChannelCategoryMap' AND data->>'channel' = $1 AND data->>'erp_category' = $2`, schema), channelCode, category).Scan(&mapCount)
		if mapCount == 0 {
			missing = append(missing, fmt.Sprintf("category mapping for %q on channel %q", category, channelCode))
		}
	}

	// Stage 26.4.7: channel validation packs - business rules beyond simple
	// field presence (minimum image count, title length, a required tag),
	// configured per channel via the ChannelValidationRule doctype. A no-op
	// for a channel with no rules configured (every pre-26.4.7 Channel).
	ruleFailures, err := evaluateChannelValidationRules(tenantID, itemCode, channelCode, defaultLocale)
	if err != nil {
		return nil, err
	}
	missing = append(missing, ruleFailures...)

	// 47.13.6 (ask 185): an approved declaration pack in date for the item's
	// category (on this channel or every channel) needs its required fields.
	declFailures, err := declarationPublishFailures(tenantID, itemCode, channelCode, itemData)
	if err != nil {
		return nil, err
	}
	missing = append(missing, declFailures...)

	return &PublishReadiness{Ready: len(missing) == 0, MissingFields: missing}, nil
}

type channelValidationRule struct {
	RuleType  string
	RuleValue string
	Message   string
}

// fetchChannelValidationRules returns the Active ChannelValidationRule rows
// configured for a channel (Stage 26.4.7).
func fetchChannelValidationRules(tenantID, channelCode string) ([]channelValidationRule, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT COALESCE(data->>'rule_type', ''), COALESCE(data->>'rule_value', ''), COALESCE(data->>'message', '')
		FROM %s.documents WHERE doctype = 'ChannelValidationRule' AND data->>'channel' = $1 AND status = 'Active' AND deleted_at IS NULL`, schema), channelCode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []channelValidationRule
	for rows.Next() {
		var r channelValidationRule
		if err := rows.Scan(&r.RuleType, &r.RuleValue, &r.Message); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func channelRuleFailureMessage(rule channelValidationRule, detail string) string {
	if rule.Message != "" {
		return fmt.Sprintf("%s: %s", rule.RuleType, rule.Message)
	}
	return fmt.Sprintf("%s: %s", rule.RuleType, detail)
}

// countChannelImages only counts active, externally presentable image assets.
// Certificates, QC evidence and videos are media, but cannot satisfy a
// marketplace's minimum product-image requirement.
func countChannelImages(media []ProductMediaAsset) int {
	count := 0
	for _, asset := range media {
		if asset.Status != "Active" || !strings.HasPrefix(asset.FileType, "image/") {
			continue
		}
		switch asset.MediaRole {
		case "Main Image", "Gallery", "Variant Image", "Lifestyle":
			count++
		}
	}
	return count
}

func tagListContains(tags, target string) bool {
	target = strings.ToLower(strings.TrimSpace(target))
	if target == "" {
		return true
	}
	for _, t := range strings.Split(tags, ",") {
		if strings.ToLower(strings.TrimSpace(t)) == target {
			return true
		}
	}
	return false
}

// evaluateChannelValidationRules checks an item's current media count/
// approved-content title+tags against a channel's configured validation
// pack, returning one human-readable failure message per broken rule (added
// straight into CheckPublishReadiness's existing missing-fields list, not a
// second parallel readiness concept).
func evaluateChannelValidationRules(tenantID, itemCode, channelCode, locale string) ([]string, error) {
	rules, err := fetchChannelValidationRules(tenantID, channelCode)
	if err != nil || len(rules) == 0 {
		return nil, err
	}

	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	var title, tags string
	_ = db.DB.QueryRow(fmt.Sprintf(`
		SELECT COALESCE(data->>'title', ''), COALESCE(data->>'tags', '')
		FROM %s.documents WHERE doctype = 'ProductContent' AND data->>'product_id' = $1 AND data->>'language' = $2 AND status = 'Approved'
		ORDER BY updated_at DESC LIMIT 1`, schema), itemCode, locale).Scan(&title, &tags)
	media, err := ListMediaForItem(tenantID, itemCode)
	if err != nil {
		return nil, err
	}
	imageCount := countChannelImages(media)

	var failures []string
	for _, rule := range rules {
		switch rule.RuleType {
		case "Min Images":
			minCount, _ := strconv.Atoi(rule.RuleValue)
			if imageCount < minCount {
				if allowed, ok := mediaRuleExceptionMin(schema, itemCode, channelCode); ok && imageCount >= allowed {
					continue
				}
				failures = append(failures, channelRuleFailureMessage(rule, fmt.Sprintf("requires at least %d image(s), item has %d", minCount, imageCount)))
			}
		case "Max Title Length":
			maxLen, _ := strconv.Atoi(rule.RuleValue)
			if maxLen > 0 && len(title) > maxLen {
				failures = append(failures, channelRuleFailureMessage(rule, fmt.Sprintf("title is %d characters, exceeds the %d limit", len(title), maxLen)))
			}
		case "Required Tag":
			if !tagListContains(tags, rule.RuleValue) {
				failures = append(failures, channelRuleFailureMessage(rule, fmt.Sprintf("missing required tag %q", rule.RuleValue)))
			}
		}
	}
	return failures, nil
}

// mediaRuleExceptionMin (55.11, ask 179) returns the lowest image count an
// Approved MediaRuleException accepts for this item on this channel, if one is
// still in date (no last day, or a last day of today or later in the business
// day). A Draft, Pending, Rejected, deleted or expired exception never counts.
func mediaRuleExceptionMin(schema, itemCode, channelCode string) (int, bool) {
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT COALESCE(data->>'min_images', ''), COALESCE(data->>'valid_until', '')
		FROM %s.documents
		WHERE doctype = 'MediaRuleException' AND status = 'Approved' AND deleted_at IS NULL
		  AND data->>'item_code' = $1 AND data->>'channel' = $2`, schema), itemCode, channelCode)
	if err != nil {
		return 0, false
	}
	defer rows.Close()
	today := BusinessToday()
	best, found := 0, false
	for rows.Next() {
		var minStr, until string
		if rows.Scan(&minStr, &until) != nil {
			continue
		}
		if until = strings.TrimSpace(until); until != "" && len(until) >= 10 && until[:10] < today {
			continue
		}
		n, err := strconv.ParseFloat(strings.TrimSpace(minStr), 64)
		if err != nil || n < 0 {
			continue
		}
		if !found || int(n) < best {
			best, found = int(n), true
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("mediaRuleExceptionMin: rows: %v", err)
	}
	return best, found
}

// computePublishPayloadHash hashes what would actually be published (the
// approved content for the channel's default locale) - the idempotency key
// (blueprint's "idempotency key required" rule): re-queuing the same
// unchanged item/channel is then a detectable no-op in QueuePublish.
func computePublishPayloadHash(tenantID, itemCode, channelCode string) string {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return ""
	}
	var defaultLocale string
	_ = db.DB.QueryRow(channelByRefSQL(schema, `COALESCE(data->>'default_locale', 'en')`), channelCode).Scan(&defaultLocale)
	if defaultLocale == "" {
		defaultLocale = "en"
	}
	var title, shortDesc, longDesc string
	_ = db.DB.QueryRow(fmt.Sprintf(`
		SELECT COALESCE(data->>'title', ''), COALESCE(data->>'short_desc', ''), COALESCE(data->>'long_desc', '')
		FROM %s.documents WHERE doctype = 'ProductContent' AND data->>'product_id' = $1 AND data->>'language' = $2 AND status = 'Approved'
		ORDER BY updated_at DESC LIMIT 1`, schema), itemCode, defaultLocale).Scan(&title, &shortDesc, &longDesc)
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%s|%s|%s", itemCode, channelCode, title, shortDesc, longDesc)))
	return hex.EncodeToString(sum[:])
}

// QueuePublish validates readiness and inserts a pim_publish_queue row.
// Idempotent: if an unchanged item/channel/content combination (same
// payload_hash) already has a Queued/Processing/Published job, no new row
// is inserted - re-queuing an unchanged item is a detected no-op rather
// than a duplicate listing.
func QueuePublish(tenantID, itemCode, channelCode, actorUserID string) (jobID int, alreadyQueued bool, err error) {
	readiness, err := CheckPublishReadiness(tenantID, itemCode, channelCode)
	if err != nil {
		return 0, false, err
	}
	if !readiness.Ready {
		return 0, false, fmt.Errorf("item is not ready to publish to %s: %s", channelCode, strings.Join(readiness.MissingFields, "; "))
	}

	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return 0, false, err
	}
	payloadHash := computePublishPayloadHash(tenantID, itemCode, channelCode)

	// 483.6: the check and the insert hold a lock on the item, channel and
	// content, so two presses at once queue one job.
	qtx, err := db.DB.Begin()
	if err != nil {
		return 0, false, err
	}
	defer qtx.Rollback()
	if _, err := qtx.Exec(`SELECT pg_advisory_xact_lock(hashtext($1))`, schema+":pim-publish:"+itemCode+":"+channelCode+":"+payloadHash); err != nil {
		return 0, false, err
	}
	var existingID int
	err = qtx.QueryRow(fmt.Sprintf(`
		SELECT job_id FROM %s.pim_publish_queue
		WHERE item_code = $1 AND channel_code = $2 AND payload_hash = $3 AND status IN ('Queued','Processing','Published')
		ORDER BY job_id DESC LIMIT 1`, schema), itemCode, channelCode, payloadHash).Scan(&existingID)
	if err == nil {
		return existingID, true, nil
	}

	var newJobID int
	err = qtx.QueryRow(fmt.Sprintf(`
		INSERT INTO %s.pim_publish_queue (item_code, channel_code, payload_hash, status)
		VALUES ($1, $2, $3, 'Queued') RETURNING job_id`, schema), itemCode, channelCode, payloadHash).Scan(&newJobID)
	if err != nil {
		return 0, false, err
	}
	if err := qtx.Commit(); err != nil {
		return 0, false, err
	}

	if tx, errTx := db.DB.Begin(); errTx == nil {
		_ = db.SetSearchPath(tx, schema)
		_ = PublishEvent(tx, schema, "pim.publish.queued", map[string]interface{}{
			"job_id": newJobID, "item_code": itemCode, "channel_code": channelCode, "actor": actorUserID,
		})
		_ = tx.Commit()
	}

	return newJobID, false, nil
}

type PublishJobStatus struct {
	JobID        int    `json:"job_id"`
	ItemCode     string `json:"item_code"`
	ChannelCode  string `json:"channel_code"`
	Status       string `json:"status"`
	RetryCount   int    `json:"retry_count"`
	ExternalID   string `json:"external_id,omitempty"`
	ErrorMessage string `json:"error_message,omitempty"`
}

func GetPublishJobStatus(tenantID string, jobID int) (*PublishJobStatus, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	s := &PublishJobStatus{JobID: jobID}
	err = db.DB.QueryRow(fmt.Sprintf(`SELECT item_code, channel_code, status, retry_count FROM %s.pim_publish_queue WHERE job_id = $1`, schema), jobID).
		Scan(&s.ItemCode, &s.ChannelCode, &s.Status, &s.RetryCount)
	if err != nil {
		return nil, fmt.Errorf("publish job not found: %v", err)
	}
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(external_id, ''), COALESCE(error_message, '') FROM %s.pim_publish_log WHERE job_id = $1 ORDER BY created_at DESC LIMIT 1`, schema), jobID).
		Scan(&s.ExternalID, &s.ErrorMessage)
	return s, nil
}

type PublishLogEntry struct {
	JobID        int    `json:"job_id"`
	ChannelCode  string `json:"channel_code"`
	Status       string `json:"status"`
	ExternalID   string `json:"external_id"`
	ErrorMessage string `json:"error_message"`
	ErrorCode    string `json:"error_code,omitempty"`
	CreatedAt    string `json:"created_at"`
}

// ListPublishLogForItem returns the most recent publish attempts for an
// item across all channels, for the Workbench detail panel.
func ListPublishLogForItem(tenantID, itemCode string) ([]PublishLogEntry, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT job_id, channel_code, status, COALESCE(external_id, ''), COALESCE(error_message, ''), COALESCE(error_code, ''), created_at::text
		FROM %s.pim_publish_log WHERE item_code = $1 ORDER BY created_at DESC LIMIT 20`, schema), itemCode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []PublishLogEntry
	for rows.Next() {
		var e PublishLogEntry
		if err := rows.Scan(&e.JobID, &e.ChannelCode, &e.Status, &e.ExternalID, &e.ErrorMessage, &e.ErrorCode, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// advanceProfileToPublishOutcome is the one place allowed to write a
// publishOwnedStatuses value directly (bypassing deriveAndPersistProfileStatus's
// normal derive-from-completeness path), since it reflects a real publish
// attempt outcome rather than a routine completeness recompute. Takes
// schema directly (not tenantID) since processPublishQueue only has schema,
// same as processOutbox's own shape (engines/outbox.go).
func advanceProfileToPublishOutcome(schema, itemCode, publishStatus string) {
	profileStatus := "Publish Failed"
	if publishStatus == "Published" {
		profileStatus = "Published"
	}
	_, _ = db.DB.Exec(fmt.Sprintf(`
		UPDATE %s.documents
		SET data = jsonb_set(data, '{enrichment_status}', to_jsonb($1::text)), status = $1, updated_at = CURRENT_TIMESTAMP
		WHERE doctype = 'PIMProductProfile' AND id = $2`, schema), profileStatus, pimProductProfileID(itemCode))
}

// StartPublishQueueWorker starts a background worker that processes Queued
// pim_publish_queue rows across every provisioned tenant schema - mirrors
// StartOutboxWorker's exact shape (engines/outbox.go).
func StartPublishQueueWorker(ctx context.Context, interval time.Duration) {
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
				schemas, err := sweepTenantSchemas("pim")
				if err != nil {
					log.Printf("[PIM-PUBLISH] Failed to list tenant schemas: %v", err)
					continue
				}
				for _, schema := range dueSchemas(schemas, "pim_publish_queue", publishQueueDueWhere) {
					processPublishQueue(schema)
				}
			}
		}
	}()
}

// publishQueueDueWhere is the rows a tick publishes; dueSchemas asks every
// client the same question first (283.2).
const publishQueueDueWhere = `status = 'Queued'`

// publishUnconfirmedAfter is how long a job may stay Processing before it is
// taken as interrupted mid-send (483.6).
const publishUnconfirmedAfter = 30 * time.Minute

func processPublishQueue(schema string) {
	// 483.6: a job left Processing was claimed and maybe sent, but its result
	// was never written (a crash, a failed write). Sending it again could list
	// the item twice, so it waits for a person: pull the channel's state, then
	// queue again.
	_, _ = db.DB.Exec(fmt.Sprintf(`
		WITH stuck AS (
			UPDATE %[1]s.pim_publish_queue SET status = 'Unconfirmed', updated_at = CURRENT_TIMESTAMP
			WHERE status = 'Processing' AND updated_at < CURRENT_TIMESTAMP - make_interval(secs => $1)
			RETURNING job_id, item_code, channel_code)
		INSERT INTO %[1]s.pim_publish_log (job_id, item_code, channel_code, status, error_message)
		SELECT job_id, item_code, channel_code, 'Unconfirmed', 'The send was interrupted before its result was saved - the channel may already have it. Pull its state, then queue it again.' FROM stuck`, schema),
		publishUnconfirmedAfter.Seconds())

	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT job_id, item_code, channel_code, payload_hash FROM %s.pim_publish_queue
		WHERE `+publishQueueDueWhere+` ORDER BY created_at LIMIT 10`, schema))
	if err != nil {
		return
	}
	type job struct {
		id          int
		itemCode    string
		channelCode string
		hash        string
	}
	var jobs []job
	for rows.Next() {
		var j job
		if err := rows.Scan(&j.id, &j.itemCode, &j.channelCode, &j.hash); err == nil {
			jobs = append(jobs, j)
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("processPublishQueue: rows: %v", err)
	}
	rows.Close()

	tenantID, errTenant := tenantIDForSchema(schema)
	if errTenant != nil {
		log.Printf("[PIM-PUBLISH] Failed to resolve tenant for schema %s: %v", schema, errTenant)
		return
	}

	for _, j := range jobs {
		platform, _ := fetchChannelPlatform(tenantID, j.channelCode)
		connector := resolveConnector(platform)

		capacity, window := connector.RateLimit()
		if !allowConnectorCall(j.channelCode, capacity, window) {
			// Outbound budget exhausted for this channel right now - leave the
			// job Queued (not Failed) so the next tick retries it, exactly like
			// the existing retry_count/backoff shape already handles a real
			// platform error below.
			continue
		}

		// 483.6: claim the job before sending, so a second worker skips it.
		claim, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.pim_publish_queue SET status = 'Processing', updated_at = CURRENT_TIMESTAMP WHERE job_id = $1 AND status = 'Queued'`, schema), j.id)
		if err != nil {
			continue
		}
		if n, _ := claim.RowsAffected(); n == 0 {
			continue
		}
		requeue := func() {
			_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.pim_publish_queue SET status = 'Queued', updated_at = CURRENT_TIMESTAMP WHERE job_id = $1 AND status = 'Processing'`, schema), j.id)
		}
		// 483.6: the job sends the approved content it was queued with. The
		// send is built from what is approved now, so content approved again
		// since then is not sent under this job: it must be queued again.
		if current := computePublishPayloadHash(tenantID, j.itemCode, j.channelCode); current != j.hash {
			_ = finishPublishJob(schema, j.id, j.itemCode, j.channelCode, "Superseded", 0, "", "", "The approved content changed after this was queued - queue it again to send the new version.", nil)
			continue
		}

		var externalID string
		var payload *ChannelProductPayload
		var publishErr error
		if strings.EqualFold(platform, "Shopify") {
			externalID, payload, publishErr = publishOneShopifyJob(tenantID, schema, j.itemCode, j.channelCode)
		} else {
			externalID, payload, publishErr = publishOneJob(tenantID, schema, connector, j.itemCode, j.channelCode)
		}
		// CONN-0225 (Stage 25.6): a circuit-breaker-open error is the same
		// shape as the allowConnectorCall rate-limit check just above - a
		// transient, this-platform-is-busy-right-now condition, not a real
		// per-job failure - so it gets the identical "leave Queued, don't
		// touch retry_count, try again next tick" treatment rather than
		// falling into the generic Failed branch below.
		if verr, ok := publishErr.(*ValidationError); ok && verr.Code == "CONN-0225" {
			requeue()
			continue
		}
		status := "Published"
		errMsg := ""
		errCode := ""
		if publishErr != nil {
			status = "Failed"
			errMsg = publishErr.Error()
			if verr, ok := publishErr.(*ValidationError); ok && verr.Code != "" {
				// Stage 26.4.8: now also recorded in its own error_code
				// column (not only ever embedded in the free-text message)
				// so a caller can filter/classify without string-parsing.
				errCode = verr.Code
				errMsg = "[" + verr.Code + "] " + errMsg
			}
			externalID = ""
		}
		var payloadSnapshot []byte
		if payload != nil {
			payloadSnapshot, _ = json.Marshal(payload)
		}

		retryIncrement := 0
		if status == "Failed" {
			retryIncrement = 1
		}
		// 483.6: the outcome and its log row are one write. If it fails the
		// job stays Processing - never Queued, which would send it again - and
		// turns Unconfirmed for a person after publishUnconfirmedAfter.
		if updErr := finishPublishJob(schema, j.id, j.itemCode, j.channelCode, status, retryIncrement, externalID, errCode, errMsg, payloadSnapshot); updErr != nil {
			log.Printf("[PIM-PUBLISH] job %d was %s but its result could not be saved: %v", j.id, status, updErr)
			continue
		}

		if tx, errTx := db.DB.Begin(); errTx == nil {
			_ = db.SetSearchPath(tx, schema)
			eventName := "pim.publish.published"
			if status != "Published" {
				eventName = "pim.publish.failed"
			}
			_ = PublishEvent(tx, schema, eventName, map[string]interface{}{
				"job_id": j.id, "item_code": j.itemCode, "channel_code": j.channelCode, "external_id": externalID, "platform": platform,
			})
			_ = tx.Commit()
		}

		advanceProfileToPublishOutcome(schema, j.itemCode, status)
		log.Printf("[PIM-PUBLISH] job %d: %s -> %s via %s (%s)", j.id, j.itemCode, j.channelCode, platform, status)
	}
}

// finishPublishJob records a claimed job's outcome and its log row in one
// transaction (483.6). Only a job still Processing - claimed by this worker -
// is finished.
func finishPublishJob(schema string, jobID int, itemCode, channelCode, status string, retryIncrement int, externalID, errCode, errMsg string, payloadSnapshot []byte) error {
	tx, err := db.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(fmt.Sprintf(`UPDATE %s.pim_publish_queue SET status = $1, retry_count = retry_count + $2, updated_at = CURRENT_TIMESTAMP WHERE job_id = $3 AND status = 'Processing'`, schema), status, retryIncrement, jobID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("job %d is no longer Processing", jobID)
	}
	if _, err := tx.Exec(fmt.Sprintf(`
		INSERT INTO %s.pim_publish_log (job_id, item_code, channel_code, status, external_id, error_message, error_code, payload_snapshot) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, schema),
		jobID, itemCode, channelCode, status, externalID, errMsg, errCode, payloadSnapshot); err != nil {
		return err
	}
	return tx.Commit()
}

// fetchChannelPlatform returns a Channel's platform field ("" if unset -
// resolveConnector falls back to the stub in that case).
func fetchChannelPlatform(tenantID, channelCode string) (string, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", err
	}
	var platform string
	err = db.DB.QueryRow(channelByRefSQL(schema, `COALESCE(data->>'platform', '')`), channelCode).Scan(&platform)
	if err != nil {
		return "", err
	}
	return platform, nil
}

// channelByRefSQL (319.10) selects cols from the one Channel ($1) names: by
// record id, else by code. The screens send a Channel's code (the link
// convention), and an older Channel's id is a UUID, not its code.
func channelByRefSQL(schema, cols string) string {
	return fmt.Sprintf(`SELECT %s FROM %s.documents WHERE doctype = 'Channel' AND deleted_at IS NULL
		  AND (id = $1 OR data->>'code' = $1) ORDER BY (id = $1) DESC, id LIMIT 1`, cols, schema)
}

// publishOneJob builds the outbound payload, loads the channel's credential
// (best-effort - the stub connector ignores it, and a real connector's own
// PublishProduct reports a missing credential as its error), and calls
// the resolved connector with a bounded context. Separated from
// processPublishQueue so each attempt's panic/timeout safety (already
// handled one level down inside doConnectorRequest) has a clean boundary.
func publishOneJob(tenantID, schema string, connector ChannelConnector, itemCode, channelCode string) (externalID string, payload *ChannelProductPayload, err error) {
	payload, err = BuildChannelPayload(tenantID, itemCode, channelCode)
	if err != nil {
		return "", nil, fmt.Errorf("failed to build channel payload: %v", err)
	}

	cred, credErr := getChannelCredential(tenantID, channelCode)
	if credErr != nil {
		cred = map[string]string{}
	}

	ctx, cancel := context.WithTimeout(withOutsideCallsSchema(context.Background(), schema), 20*time.Second) // 49.8.7a
	defer cancel()
	externalID, err = connector.PublishProduct(ctx, cred, *payload)
	return externalID, payload, err
}

// publishOneShopifyJob (Stage 135.22) sends an item on a Shopify channel the
// way the Shopify page does: its design as one product with all its
// variants, or the item alone, linked in shopify_links so price and stock
// sync reach it and a re-publish updates the same product. The connector's
// PublishProduct sends no product id, so it made a second, unlinked product
// on every publish. The payload is still built and returned for the publish
// log and the diff preview.
func publishOneShopifyJob(tenantID, schema, itemCode, channelCode string) (string, *ChannelProductPayload, error) {
	payload, err := BuildChannelPayload(tenantID, itemCode, channelCode)
	if err != nil {
		return "", nil, fmt.Errorf("failed to build channel payload: %v", err)
	}
	code := itemCode
	var design string
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(NULLIF(data->>'family', ''), data->>'parent_product_code', '') FROM %s.documents WHERE doctype = 'Item' AND id = $1`, schema), itemCode).Scan(&design)
	if design != "" {
		code = design
	}
	ctx, cancel := context.WithTimeout(withOutsideCallsSchema(context.Background(), schema), 60*time.Second) // 49.8.7a
	defer cancel()
	res, err := PublishToShopify(ctx, tenantID, channelCode, []string{code}, "pim-publish")
	if err != nil {
		return "", payload, err
	}
	if len(res.Errors) > 0 {
		return "", payload, fmt.Errorf("%s", strings.Join(res.Errors, "; "))
	}
	var productGID string
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT product_gid FROM %s.shopify_links WHERE channel = $1 AND sku = $2`, schema), channelCode, itemCode).Scan(&productGID)
	return productGID, payload, nil
}

// PreviewChannelDiff (Stage 26.4.7: "per-channel diff preview before
// publish") shows exactly what would be sent to a channel right now,
// field-by-field against the payload actually used in the last publish
// attempt for this item+channel (pim_publish_log.payload_snapshot, Stage
// 26.4.7) - not a live call to the platform to fetch its current state
// (which would mean adding a per-platform "read back" API call this
// framework doesn't otherwise need), a stated scope limit rather than a
// faked diff. HasPriorSnapshot is false the very first time an item is
// published to a channel, since no snapshot exists yet to diff against.
type ChannelDiffField struct {
	Field   string `json:"field"`
	Old     string `json:"old"`
	New     string `json:"new"`
	Changed bool   `json:"changed"`
}

type ChannelDiffPreview struct {
	ItemCode         string             `json:"item_code"`
	ChannelCode      string             `json:"channel_code"`
	HasPriorSnapshot bool               `json:"has_prior_snapshot"`
	Fields           []ChannelDiffField `json:"fields"`
}

func PreviewChannelDiff(tenantID, itemCode, channelCode string) (*ChannelDiffPreview, error) {
	current, err := BuildChannelPayload(tenantID, itemCode, channelCode)
	if err != nil {
		return nil, err
	}

	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	var snapshotStr string
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT payload_snapshot::text FROM %s.pim_publish_log
		WHERE item_code = $1 AND channel_code = $2 AND payload_snapshot IS NOT NULL
		ORDER BY created_at DESC LIMIT 1`, schema), itemCode, channelCode).Scan(&snapshotStr)

	var prior ChannelProductPayload
	hasPrior := false
	if err == nil {
		if unmarshalErr := json.Unmarshal([]byte(snapshotStr), &prior); unmarshalErr == nil {
			hasPrior = true
		}
	}

	return buildChannelDiff(itemCode, channelCode, prior, *current, hasPrior), nil
}

// buildChannelDiff is the one field-by-field comparison both
// PreviewChannelDiff (against the last payload we SENT) and PullChannelState
// (against what the channel actually HOLDS, 36.4.5) build their preview
// from, so the two "what changed" views can never disagree about which
// fields they compare or how.
func buildChannelDiff(itemCode, channelCode string, prior, current ChannelProductPayload, hasPrior bool) *ChannelDiffPreview {
	preview := &ChannelDiffPreview{ItemCode: itemCode, ChannelCode: channelCode, HasPriorSnapshot: hasPrior}

	addField := func(name, oldVal, newVal string) {
		preview.Fields = append(preview.Fields, ChannelDiffField{Field: name, Old: oldVal, New: newVal, Changed: oldVal != newVal})
	}
	addField("title", prior.Title, current.Title)
	addField("description", prior.Description, current.Description)
	addField("image_count", strconv.Itoa(len(prior.Images)), strconv.Itoa(len(current.Images)))
	if prior.ProductType != "" || current.ProductType != "" { // 402.3
		addField("product_type", prior.ProductType, current.ProductType)
	}

	attrKeys := map[string]bool{}
	for k := range prior.Attributes {
		attrKeys[k] = true
	}
	for k := range current.Attributes {
		attrKeys[k] = true
	}
	keys := make([]string, 0, len(attrKeys))
	for k := range attrKeys {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		addField("attribute:"+k, prior.Attributes[k], current.Attributes[k])
	}

	return preview
}

// ChannelReader is an optional capability a ChannelConnector may implement:
// read a product's current state back from the platform by its external id.
// Deliberately NOT part of the ChannelConnector interface every connector
// must satisfy - only Shopify implements it so far (a stated scope limit,
// not a guess: BigCommerce/Magento's REST product-read shapes are real work
// this stage does not do). Callers type-assert rather than requiring it.
type ChannelReader interface {
	FetchProductState(ctx context.Context, cred map[string]string, externalID string) (ChannelProductPayload, error)
}

// lastExternalIDForChannel returns the most recent external id this item was
// published to this channel under - PullChannelState has nothing to read
// back without one; an item never published to this channel has no state to
// pull.
func lastExternalIDForChannel(tenantID, itemCode, channelCode string) (string, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", err
	}
	var externalID string
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT COALESCE(external_id, '') FROM %s.pim_publish_log
		WHERE item_code = $1 AND channel_code = $2 AND status = 'Published' AND external_id IS NOT NULL AND external_id <> ''
		ORDER BY created_at DESC LIMIT 1`, schema), itemCode, channelCode).Scan(&externalID)
	if err != nil {
		return "", fmt.Errorf("item %q has no prior successful publish to channel %q to read back", itemCode, channelCode)
	}
	return externalID, nil
}

// PullChannelState (Stage 36.4.5) deepens PreviewChannelDiff from "last
// payload we sent" toward "what the channel actually holds" - for channels
// whose adapter supports a read (see ChannelReader). A channel that does not
// implement it refuses by name rather than silently falling back to the
// snapshot diff, which would look like a live read while actually being the
// same thing PreviewChannelDiff already offers.
func PullChannelState(tenantID, itemCode, channelCode string) (*ChannelDiffPreview, error) {
	desired, err := BuildChannelPayload(tenantID, itemCode, channelCode)
	if err != nil {
		return nil, err
	}
	externalID, err := lastExternalIDForChannel(tenantID, itemCode, channelCode)
	if err != nil {
		return nil, err
	}
	platform, err := fetchChannelPlatform(tenantID, channelCode)
	if err != nil {
		return nil, err
	}
	connector := resolveConnector(platform)
	reader, ok := connector.(ChannelReader)
	if !ok {
		return nil, fmt.Errorf("channel %q (platform %q) does not support reading state back", channelCode, platform)
	}
	// A live read hits the exact same platform API the publish queue does,
	// so it draws from the same RateLimit() budget (allowConnectorCall,
	// engines/connector_http.go) - not a second unbounded call path against
	// a real connector's documented limit.
	capacity, window := connector.RateLimit()
	if !allowConnectorCall(channelCode, capacity, window) {
		return nil, fmt.Errorf("channel %q's outbound call budget is exhausted right now - try again shortly", channelCode)
	}
	cred, credErr := getChannelCredential(tenantID, channelCode)
	if credErr != nil {
		cred = map[string]string{}
	}
	ctx, cancel := context.WithTimeout(WithOutsideCallsTenant(context.Background(), tenantID), 20*time.Second) // 49.8.7a
	defer cancel()
	live, err := reader.FetchProductState(ctx, cred, externalID)
	if err != nil {
		return nil, err
	}
	// Framed the same direction buildChannelDiff always reads ("old" -> "new"):
	// here "old" is what the platform currently holds and "new" is what a
	// republish would send, so Changed means "publishing now would change
	// something," exactly like the snapshot-diff case.
	return buildChannelDiff(itemCode, channelCode, live, *desired, true), nil
}

// ChannelPullOutcome is one item's result from BulkPullChannelState - a
// per-item outcome list, the same "report exactly which succeeded/failed and
// why" shape 36.2.5's bulk task/workflow actions and 36.3's variant preflight
// already use, rather than one failure aborting the whole batch.
type ChannelPullOutcome struct {
	ItemCode string              `json:"item_code"`
	Error    string              `json:"error,omitempty"`
	Diff     *ChannelDiffPreview `json:"diff,omitempty"`
}

// BulkPullChannelState runs PullChannelState over a selection - the read-back
// half of 36.4.5's "bulk channel download."
func BulkPullChannelState(tenantID, channelCode string, itemCodes []string) []ChannelPullOutcome {
	out := make([]ChannelPullOutcome, 0, len(itemCodes))
	for _, code := range itemCodes {
		diff, err := PullChannelState(tenantID, code, channelCode)
		if err != nil {
			out = append(out, ChannelPullOutcome{ItemCode: code, Error: err.Error()})
			continue
		}
		out = append(out, ChannelPullOutcome{ItemCode: code, Diff: diff})
	}
	return out
}
