package engines

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"wholeops_erp/db"
)

// Stage 38.4: webhook subscriptions with HMAC signing, retry/backoff and
// DLQ - extends outbox.go/notifications.go per the backlog item's own
// framing. WebhookSubscription is a plain registered doctype (the
// ScheduledReport precedent) - no dedicated create/list/delete handler.
// dispatchWebhooksForEvent is called from processOutbox (engines/outbox.go)
// once an event is already durably committed to integration_event_outbox,
// so a subscription match is only ever enqueued for an event that actually
// happened - no transactional coupling needed with whatever caller
// originally called PublishEvent. Delivery itself rides Stage 38.6's async
// job runner: its own retry/backoff/DeadLettered handling IS this item's
// DLQ, not a second mechanism.

const webhookDeliveryJobType = "webhook_delivery"

func init() {
	RegisterJobHandler(webhookDeliveryJobType, deliverWebhook)
}

// ValidateWebhookSubscriptionDocument is this doctype's only validation
// seam (the Budget/ReorderPointConfig precedent: a pure generic-document
// doctype, no dedicated create function). Refuses an unsafe URL at create
// time rather than only discovering it at delivery time.
func ValidateWebhookSubscriptionDocument(tenantID string, payload map[string]interface{}) error {
	rawURL, _ := payload["url"].(string)
	if err := validateWebhookURL(rawURL); err != nil {
		return err
	}
	secret, _ := payload["secret"].(string)
	if strings.TrimSpace(secret) == "" {
		return fmt.Errorf("a webhook subscription needs a signing secret")
	}
	pattern, _ := payload["event_pattern"].(string)
	if strings.TrimSpace(pattern) == "" {
		return fmt.Errorf("a webhook subscription needs an event_pattern")
	}
	return nil
}

// validateWebhookURL is the one SSRF guard, called both at document-create
// time (a convenience check) and again immediately before every delivery
// attempt (the real guarantee - DNS can change between the two, and a
// create-time-only check would be a classic TOCTOU bypass). https only,
// and every resolved IP must be a genuine public address - no loopback,
// private, link-local, unspecified or multicast target, which is what
// would let a webhook URL be used to probe this server's own internal
// network or cloud metadata endpoint.
func validateWebhookURL(rawURL string) error {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Host == "" {
		return fmt.Errorf("webhook url %q is not a valid URL", rawURL)
	}
	if parsed.Scheme != "https" {
		return fmt.Errorf("webhook url must use https, got %q", parsed.Scheme)
	}
	return resolvesToPublicAddressOnly(parsed.Hostname())
}

// resolvesToPublicAddressOnly reports an error unless every IP a hostname
// resolves to is a genuine public address - no loopback, private,
// link-local, unspecified or multicast target, which is what would let a
// configured URL be used to probe this server's own internal network or
// cloud metadata endpoint. Shared by validateWebhookURL (Stage 38.4 outbound
// webhooks) and engines/extensions.go's validateHookTargetURL (extension
// hooks) so the two outbound-HTTP-to-tenant-configured-URL mechanisms in
// this codebase can't silently drift apart on what "safe" means - BLD-031
// found they already had (extension hooks accepted any https hostname with
// no resolution check at all, registration or delivery time).
func resolvesToPublicAddressOnly(host string) error {
	ips, err := net.LookupIP(host)
	if err != nil || len(ips) == 0 {
		return fmt.Errorf("host %q does not resolve", host)
	}
	for _, ip := range ips {
		if !publicAddress(ip) { // 134.2: the one list, carrier-grade NAT and IPv6 wrappers included
			return fmt.Errorf("host %q resolves to a non-public address (%s) - refused", host, ip)
		}
	}
	return nil
}

// matchEventPattern supports an exact match or a trailing-"*" prefix
// wildcard ("inventory.*" matches "inventory.stock_changed") - deliberately
// no full glob/regex vocabulary, matching this codebase's stated preference
// for the simplest mechanism that covers the real cases (report_registry.go
// makes the identical call against a full query builder).
func matchEventPattern(pattern, eventName string) bool {
	if pattern == eventName {
		return true
	}
	if strings.HasSuffix(pattern, "*") {
		return strings.HasPrefix(eventName, strings.TrimSuffix(pattern, "*"))
	}
	return false
}

// dispatchWebhooksForEvent enqueues one webhook_delivery job per Active
// WebhookSubscription whose event_pattern matches eventName. Called from
// processOutbox once eventID's own outbox row is already committed.
// idempotency_key is eventID+subscriptionID, so a re-run of the same outbox
// event (processOutbox retries a Failed row) never double-enqueues delivery
// to the same subscription.
// dispatchWebhooksForEvent fans one outbox event out to every matching
// subscription. correlationID comes off the outbox row (BLD-052) and is
// stamped onto each delivery job, so a webhook that dead-letters is
// traceable to the request that caused the event.
func dispatchWebhooksForEvent(schema, eventID, eventName string, payload map[string]interface{}, correlationID string) {
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, COALESCE(data->>'url', ''), COALESCE(data->>'secret', ''), COALESCE(data->>'event_pattern', ''), COALESCE(data->>'api_credential_id', ''), COALESCE(data->'events', '[]'::jsonb)
		FROM %s.documents WHERE doctype = 'WebhookSubscription' AND status = 'Active' AND deleted_at IS NULL`, schema))
	if err != nil {
		log.Printf("[WEBHOOK] failed to list subscriptions for %s: %v", schema, err)
		return
	}
	type sub struct {
		id, url, secret, pattern, credID string
		events                           []string
	}
	var subs []sub
	for rows.Next() {
		var s sub
		var rawEvents []byte
		if err := rows.Scan(&s.id, &s.url, &s.secret, &s.pattern, &s.credID, &rawEvents); err == nil {
			_ = json.Unmarshal(rawEvents, &s.events)
			subs = append(subs, s)
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("dispatchWebhooksForEvent: rows: %v", err)
	}
	rows.Close()

	for _, s := range subs {
		if !matchEventPattern(s.pattern, eventName) {
			continue
		}
		// 205.16: a key's subscription gets only its key's modules' events,
		// and document events go to a key's subscription only.
		if s.credID == "" && isDocumentEvent(payload) {
			continue
		}
		if s.credID != "" && !keySubscriptionMayReceive(schema, s.credID, s.events, eventName) {
			continue
		}
		// 134.2: the job carries the subscription, not its signing secret -
		// job rows are listed, retried and dead-lettered, and a secret has
		// no business in that history. deliverWebhook reads it at send time.
		jobPayload := map[string]interface{}{
			"url": s.url, "subscription_id": s.id, "event_name": eventName, "event_payload": redactWebhookPayload(eventName, payload),
			"event_id": eventID, // 370.19: the receiver de-duplicates on it
		}
		if _, err := enqueueJobInSchema(SystemJobContext("outbox"), schema, webhookDeliveryJobType, jobPayload, eventID+"-"+s.id, correlationID); err != nil {
			log.Printf("[WEBHOOK] failed to enqueue delivery for subscription %s: %v", s.id, err)
		}
	}
}

// Redirects are never followed - a URL that validated as public at enqueue
// time could otherwise 3xx to an internal address and reach it anyway - and
// since 134.2 the address is checked again at connect time (outboundDial).
var webhookHTTPClient = newOutboundClient(10*time.Second, false)

const webhookMaxResponseBodyBytes = 64 * 1024

// deliverWebhook is the webhook_delivery job handler (Stage 38.6's runner).
// A sandbox tenant (Stage 38.7) never makes a real outbound call - "all
// external side effects off" for a sandbox is enforced right here, the one
// real outbound HTTP call this whole feature makes.
func deliverWebhook(ctx context.Context, schema string, job Job) (map[string]interface{}, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rawURL, _ := job.Payload["url"].(string)
	secret, _ := job.Payload["secret"].(string) // a job queued before 134.2
	if subID, _ := job.Payload["subscription_id"].(string); subID != "" {
		var active bool
		if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->>'secret', ''), status = 'Active' FROM %s.documents
			WHERE doctype = 'WebhookSubscription' AND id = $1 AND deleted_at IS NULL`, schema), subID).Scan(&secret, &active); err != nil || !active {
			// Deleted or switched off since the event: nothing to deliver.
			return map[string]interface{}{"skipped": true, "reason": "subscription no longer active"}, nil
		}
	}
	eventName, _ := job.Payload["event_name"].(string)
	eventPayload, _ := job.Payload["event_payload"].(map[string]interface{})

	// 170.43: an export queued before the export freeze must not leave after it.
	if isExportDeliveryEvent(eventName) {
		if tenantID, err := tenantIDForSchema(schema); err == nil && GetSettingBool(tenantID, SettingFreezeExports) {
			LogAuditEvent(tenantID, "system", "DATA_EXPORT", "REFUSED_FROZEN", "Webhook "+eventName)
			return map[string]interface{}{"skipped": true, "reason": "exports are paused for this business"}, nil
		}
	}

	if isSandbox, _ := IsSandboxSchema(schema); isSandbox {
		log.Printf("[WEBHOOK] sandbox tenant %s - simulating delivery of %q to %s (no real HTTP call made)", schema, eventName, rawURL)
		noteSandboxSuppressed(schema, eventName+" -> "+sandboxHostOf(rawURL))
		return map[string]interface{}{"simulated": true, "reason": "sandbox tenant"}, nil
	}

	// Stage 47.0.5/47.11.6 Gate 0: this server-wide switch is the sandbox
	// check's twin for every other tenant - a dev/test boot must not deliver
	// a real webhook just because a regression/abuse test or a developer
	// happened to trigger one. 49.8.7a: and a client whose Outside calls
	// setting is off is simulated the same way.
	if ok, reason := OutsideCallsAllowed(schema); !ok {
		log.Printf("[WEBHOOK] %s - simulating delivery of %q to %s (no real HTTP call made)", reason, eventName, rawURL)
		return map[string]interface{}{"simulated": true, "reason": reason}, nil
	}

	if err := validateWebhookURL(rawURL); err != nil {
		return nil, err
	}
	meta := webhookMeta{Attempt: job.Attempts + 1}
	meta.EventID, _ = job.Payload["event_id"].(string)
	meta.SubscriptionID, _ = job.Payload["subscription_id"].(string)
	return sendWebhookEnvelope(ctx, rawURL, secret, eventName, eventPayload, job.ID, meta)
}

// WebhookContractVersion (370.19) is the version of the delivery envelope an
// add-on is built against. It changes only when a field is removed or changes
// meaning; adding a field does not change it.
const WebhookContractVersion = 1

// webhookMeta is what a delivery says about itself beyond the event (370.19).
type webhookMeta struct {
	EventID        string // the outbox event: the same on every retry and replay
	SubscriptionID string
	Attempt        int // 1 on the first try
}

// webhookRedactKeys are payload fields an event of that family never sends to
// a subscription (370.19): a mail body can hold a sign-in or vendor-portal
// link, which is a credential. The mail worker still reads the full event.
var webhookRedactKeys = map[string][]string{"email.": {"body", "html", "text"}}

// redactWebhookPayload is the payload a subscription receives: secret-named
// keys were already masked when the job was queued (redactJobSecrets); this
// also masks the sensitive fields of a named doctype (SensitiveFieldNames, the
// same list the screens deny by default) and the fields above.
func redactWebhookPayload(eventName string, payload map[string]interface{}) map[string]interface{} {
	if payload == nil {
		return nil
	}
	out := make(map[string]interface{}, len(payload))
	for k, v := range payload {
		out[k] = v
	}
	for prefix, keys := range webhookRedactKeys {
		if strings.HasPrefix(eventName, prefix) {
			for _, k := range keys {
				if _, ok := out[k]; ok {
					out[k] = redactedMarker
				}
			}
		}
	}
	if dt, _ := out["doctype"].(string); dt != "" {
		names := SensitiveFieldNames(dt)
		mask := func(m map[string]interface{}) map[string]interface{} {
			c := make(map[string]interface{}, len(m))
			for k, v := range m {
				c[k] = v
			}
			for _, f := range names {
				if _, ok := c[f]; ok {
					c[f] = redactedMarker
				}
			}
			return c
		}
		out = mask(out)
		if data, ok := out["data"].(map[string]interface{}); ok {
			out["data"] = mask(data)
		}
	}
	return out
}

// sendWebhookHTTP is the actual HMAC-sign-and-POST mechanism, kept separate
// from deliverWebhook's sandbox/SSRF guards above it so it can be tested
// directly against an httptest.Server - validateWebhookURL correctly
// refuses 127.0.0.1 (loopback), which is exactly what a local test server
// binds to.
func sendWebhookHTTP(rawURL, secret, eventName string, eventPayload map[string]interface{}, jobID string) (map[string]interface{}, error) {
	return sendWebhookHTTPContext(context.Background(), rawURL, secret, eventName, eventPayload, jobID)
}

func sendWebhookHTTPContext(ctx context.Context, rawURL, secret, eventName string, eventPayload map[string]interface{}, jobID string) (map[string]interface{}, error) {
	return sendWebhookEnvelope(ctx, rawURL, secret, eventName, eventPayload, jobID, webhookMeta{})
}

// sendWebhookEnvelope signs and posts one delivery. The body keeps "event" and
// "payload" as before; 370.19 adds "id" (the event, stable across retries and
// replays), "version" (WebhookContractVersion), "attempt" and
// "subscription_id", and the same three as headers.
func sendWebhookEnvelope(ctx context.Context, rawURL, secret, eventName string, eventPayload map[string]interface{}, jobID string, meta webhookMeta) (map[string]interface{}, error) {
	envelope := map[string]interface{}{"event": eventName, "payload": eventPayload, "version": WebhookContractVersion}
	if meta.EventID != "" {
		envelope["id"] = meta.EventID
	}
	if meta.Attempt > 0 {
		envelope["attempt"] = meta.Attempt
	}
	if meta.SubscriptionID != "" {
		envelope["subscription_id"] = meta.SubscriptionID
	}
	bodyBytes, err := json.Marshal(envelope)
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(bodyBytes)
	signature := hex.EncodeToString(mac.Sum(nil))
	// 134.2: a timestamped signature as well, so a receiver can refuse a
	// captured delivery replayed later: HMAC-SHA256 of "<unix seconds>.<body>".
	// X-Webhook-Signature (body only) stays for receivers built on it.
	ts := fmt.Sprint(time.Now().Unix())
	tmac := hmac.New(sha256.New, []byte(secret))
	tmac.Write([]byte(ts + "."))
	tmac.Write(bodyBytes)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Webhook-Signature", "sha256="+signature)
	req.Header.Set("X-Webhook-Timestamp", ts)
	req.Header.Set("X-Webhook-Signature-256", "t="+ts+",v1="+hex.EncodeToString(tmac.Sum(nil)))
	req.Header.Set("X-Webhook-Event", eventName)
	req.Header.Set("X-Webhook-Delivery", jobID)
	req.Header.Set("X-Webhook-Version", fmt.Sprint(WebhookContractVersion))
	if meta.EventID != "" {
		req.Header.Set("X-Webhook-Event-Id", meta.EventID)
	}
	if meta.Attempt > 0 {
		req.Header.Set("X-Webhook-Attempt", fmt.Sprint(meta.Attempt))
	}

	resp, err := webhookHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	_, _ = io.CopyN(io.Discard, resp.Body, webhookMaxResponseBodyBytes)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("webhook endpoint returned HTTP %d", resp.StatusCode)
	}
	return map[string]interface{}{"status_code": resp.StatusCode}, nil
}
