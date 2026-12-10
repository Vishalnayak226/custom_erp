package engines

// 402.10-402.13 (blueprint IN-02, IN-03, IP-01, IP-02, IP-04, IP-05, RL-04,
// ON-01, CT-01): the guards around a marketplace channel's sync. An order pull
// keeps its place and reads again what it could not take in; a stock push
// sends only what changed, goes on past a refused listing and is held when it
// would empty the shop; order pull and stock push can each be paused; and
// Connector health gives each channel one state.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"
	"wholeops_erp/db"

	"github.com/lib/pq"
)

const (
	// channelPullOverlap is how far before its last place a pull starts, for
	// orders the marketplace dates a little late.
	channelPullOverlap = 15 * time.Minute
	// channelPullFirstLookback is how far back a channel's first pull reads.
	channelPullFirstLookback = 24 * time.Hour
	// channelPullMaxLookback bounds a pull after a long stop.
	channelPullMaxLookback = 30 * 24 * time.Hour
	// channelPullRetries is how many times a window with a failed order is
	// read before the pull moves on and names the orders.
	channelPullRetries = 3
	// channelPullFailedKept bounds the failed order ids a channel keeps.
	channelPullFailedKept = 100
	// channelStockResendAfter re-sends an unchanged listing once a day, in
	// case the marketplace changed it.
	channelStockResendAfter = 24 * time.Hour
	// channelStockGuardMin is the fewest listings a push must take to 0
	// before it can be held.
	channelStockGuardMin = 20
)

// channelPullWindow is where an order pull reads from, and the time the
// window opened, which becomes the next pull's place once every order in it
// is taken in. A pull cut off part-way resumes its cursor with the window it
// had. A new window starts at the last place less the overlap, a day back on
// a channel's first pull, and never more than 30 days back.
func channelPullWindow(now time.Time, cursor, cursorFrom, cursorOpened, pulledUntil string) (from, opened time.Time) {
	now = now.UTC()
	if cursor != "" {
		if f, err := time.Parse(time.RFC3339, cursorFrom); err == nil {
			opened = f
			if o, err := time.Parse(time.RFC3339, cursorOpened); err == nil {
				opened = o
			}
			return f, opened
		}
	}
	from = now.Add(-channelPullFirstLookback)
	if p, err := time.Parse(time.RFC3339, pulledUntil); err == nil {
		from = p.Add(-channelPullOverlap)
	}
	if floor := now.Add(-channelPullMaxLookback); from.Before(floor) {
		from = floor
	}
	return from, now
}

// channelPullState is what a channel keeps between order pulls.
type channelPullState struct {
	Cursor       string
	CursorFrom   string
	CursorOpened string
	PulledUntil  string
	Retries      int
	Failed       []string
}

func loadChannelPullState(schema, channel string) channelPullState {
	var s channelPullState
	var retries, failed string
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->>'last_cursor',''),COALESCE(data->>'last_cursor_started_at',''),COALESCE(data->>'last_cursor_opened_at',''),COALESCE(data->>'last_pulled_until',''),COALESCE(data->>'pull_retries',''),COALESCE(data->>'pull_failed','') FROM %s.documents WHERE doctype='Channel' AND id=$1`, schema), channel).Scan(&s.Cursor, &s.CursorFrom, &s.CursorOpened, &s.PulledUntil, &retries, &failed)
	s.Retries, _ = strconv.Atoi(retries)
	if failed != "" {
		_ = json.Unmarshal([]byte(failed), &s.Failed)
	}
	return s
}

// saveChannelPullPage keeps a pull's place after each page, with the orders
// that failed so far, so a pull cut off part-way resumes where it stopped.
func saveChannelPullPage(schema, channel, cursor string, from, opened time.Time, failed []string) error {
	cursorFrom, cursorOpened := "", ""
	if cursor != "" {
		cursorFrom, cursorOpened = from.UTC().Format(time.RFC3339), opened.UTC().Format(time.RFC3339)
	}
	if len(failed) > channelPullFailedKept {
		failed = failed[:channelPullFailedKept]
	}
	if failed == nil {
		failed = []string{}
	}
	return mergeDocData(schema, "Channel", channel, map[string]interface{}{"last_cursor": cursor, "last_cursor_started_at": cursorFrom, "last_cursor_opened_at": cursorOpened, "pull_failed": failed})
}

// finishChannelPullWindow moves the pull's place once a window is read to
// its end. With every order taken in, the next pull starts where this one
// opened. A failed order keeps the place, so the next pull reads the same
// window again, up to channelPullRetries times; then the place moves on and
// the error names the orders. An order with an unknown SKU is not a failure:
// it comes in On Hold (SKU_MAPPING_FAILED) and waits in Map SKUs.
func finishChannelPullWindow(schema, channel string, opened time.Time, retries int, failed []string, firstErr error) error {
	if len(failed) == 0 {
		return mergeDocData(schema, "Channel", channel, map[string]interface{}{"last_pulled_until": opened.UTC().Format(time.RFC3339), "pull_retries": 0, "pull_failed": []string{}})
	}
	shown := failed
	if len(shown) > 10 {
		shown = shown[:10]
	}
	reason := ""
	if firstErr != nil {
		reason = " (" + firstErr.Error() + ")"
	}
	if retries+1 < channelPullRetries {
		if err := mergeDocData(schema, "Channel", channel, map[string]interface{}{"pull_retries": retries + 1, "pull_failed": []string{}}); err != nil {
			return err
		}
		return fmt.Errorf("%d order(s) could not be taken in; the next pull reads them again: %s%s", len(failed), strings.Join(shown, ", "), reason)
	}
	if err := mergeDocData(schema, "Channel", channel, map[string]interface{}{"last_pulled_until": opened.UTC().Format(time.RFC3339), "pull_retries": 0, "pull_failed": []string{}}); err != nil {
		return err
	}
	return fmt.Errorf("%d order(s) could not be taken in after %d tries: %s%s", len(failed), channelPullRetries, strings.Join(shown, ", "), reason)
}

// ConnectorInventoryEach is a connector that sends stock listing by listing
// and says which listings it refused, so one refusal does not stop the rest
// (402.11). results holds one entry per listing it tried, in order, nil when
// sent; err is a failure that stopped the push (a sign-in, a rate limit, the
// marketplace down).
type ConnectorInventoryEach interface {
	PushInventoryEach(ctx context.Context, credentials map[string]string, updates []ConnectorInventoryUpdate) (results []error, err error)
}

// ConnectorStockFeed is a connector that sends a large push as one feed the
// marketplace works through in its own time (402.2): Amazon takes a listing
// a call, five a second, and a whole catalogue in one feed. StockFeedMin is
// the size from which the push uses the feed.
type ConnectorStockFeed interface {
	StockFeedMin() int
	SubmitStockFeed(ctx context.Context, credentials map[string]string, updates []ConnectorInventoryUpdate) (feedID string, err error)
	// StockFeedResult says whether the marketplace is done with a feed. err
	// means it could not be asked; ask again later.
	StockFeedResult(ctx context.Context, credentials map[string]string, feedID string) (StockFeedOutcome, error)
}

// StockFeedOutcome is a finished feed: Failed when the marketplace refused
// the whole feed, else the listings it refused, by their place in the feed
// (1 is the first).
type StockFeedOutcome struct {
	Done    bool
	Failed  string
	Refused map[int]string
}

// channelStockFeedWait is how long a push waits for the marketplace to finish
// a feed before it counts the feed as not sent and sends again.
const channelStockFeedWait = 2 * time.Hour

// channelStockSent is what a channel listing was last sent.
type channelStockSent struct {
	Qty     int
	Known   bool
	At      time.Time
	Refused string
	Price   float64 // 402.2; 0 when no price was sent
}

func loadChannelStockSent(schema, channel string) (map[string]channelStockSent, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT channel_sku,last_sent_qty,last_sent_at,COALESCE(last_send_error,''),COALESCE(last_sent_price,0)::float8 FROM %s.channel_product_mapping WHERE channel=$1`, schema), channel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]channelStockSent{}
	for rows.Next() {
		var sku, refused string
		var qty sql.NullInt64
		var at sql.NullTime
		var price float64
		if err := rows.Scan(&sku, &qty, &at, &refused, &price); err != nil {
			return nil, err
		}
		out[sku] = channelStockSent{Qty: int(qty.Int64), Known: qty.Valid, At: at.Time, Refused: refused, Price: price}
	}
	return out, rows.Err()
}

// channelStockToSend keeps the listings a scheduled push sends: never sent,
// stock or price changed, refused last time, or not sent for a day.
func channelStockToSend(now time.Time, updates []ConnectorInventoryUpdate, sent map[string]channelStockSent) []ConnectorInventoryUpdate {
	out := make([]ConnectorInventoryUpdate, 0, len(updates))
	for _, u := range updates {
		s, ok := sent[u.ChannelSKU]
		if !ok || !s.Known || s.Qty != u.Quantity || (u.Price > 0 && s.Price != u.Price) || s.Refused != "" || now.Sub(s.At) >= channelStockResendAfter {
			out = append(out, u)
		}
	}
	return out
}

// channelStockZeroing counts the listings a push takes from stock to 0, and
// the listings the shop shows in stock now.
func channelStockZeroing(updates []ConnectorInventoryUpdate, sent map[string]channelStockSent) (zeroing, inStock int) {
	for _, s := range sent {
		if s.Known && s.Qty > 0 {
			inStock++
		}
	}
	for _, u := range updates {
		if s, ok := sent[u.ChannelSKU]; ok && s.Known && s.Qty > 0 && u.Quantity == 0 {
			zeroing++
		}
	}
	return zeroing, inStock
}

// channelStockHeld says a push waits for an admin: it would take at least 20
// listings, and more than half of those in stock, to 0. That is what a lost
// stock count or a wrong location looks like (blueprint IP-05).
func channelStockHeld(zeroing, inStock int) bool {
	return zeroing >= channelStockGuardMin && zeroing*2 > inStock
}

// recordChannelStockSent keeps, per listing tried, the quantity sent or the
// refusal.
func recordChannelStockSent(schema, channel string, updates []ConnectorInventoryUpdate, results []error) error {
	var sentSKUs, refusedSKUs, refusals []string
	var sentQty []int64
	var sentPrice []float64
	for i, r := range results {
		if i >= len(updates) {
			break
		}
		if r == nil {
			sentSKUs = append(sentSKUs, updates[i].ChannelSKU)
			sentQty = append(sentQty, int64(updates[i].Quantity))
			sentPrice = append(sentPrice, updates[i].Price)
		} else {
			refusedSKUs = append(refusedSKUs, updates[i].ChannelSKU)
			refusals = append(refusals, redactAndBoundLogField(r.Error(), 300))
		}
	}
	if len(sentSKUs) > 0 {
		if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.channel_product_mapping m SET last_sent_qty=u.qty,last_sent_price=CASE WHEN u.price>0 THEN u.price ELSE m.last_sent_price END,last_sent_at=CURRENT_TIMESTAMP,last_send_error=NULL FROM unnest($1::text[],$2::bigint[],$4::float8[]) AS u(sku,qty,price) WHERE m.channel=$3 AND m.channel_sku=u.sku`, schema), pq.Array(sentSKUs), pq.Array(sentQty), channel, pq.Array(sentPrice)); err != nil {
			return err
		}
	}
	if len(refusedSKUs) > 0 {
		if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.channel_product_mapping m SET last_send_error=u.reason FROM unnest($1::text[],$2::text[]) AS u(sku,reason) WHERE m.channel=$3 AND m.channel_sku=u.sku`, schema), pq.Array(refusedSKUs), pq.Array(refusals), channel); err != nil {
			return err
		}
	}
	return nil
}

// channelStockFeedPending is the feed a channel's last large push went in,
// which the marketplace may still be working through (402.2).
type channelStockFeedPending struct {
	ID       string    `json:"id"`
	SentAt   time.Time `json:"sent_at"`
	Listings int       `json:"listings"`
}

// sendChannelStockFeed sends a large push as one feed. Each listing counts as
// sent, and keeps the feed and its place in it, so the report's refusals land
// on it later.
func sendChannelStockFeed(ctx context.Context, schema, channel string, feed ConnectorStockFeed, cred map[string]string, updates []ConnectorInventoryUpdate) (int, int, error) {
	feedID, err := feed.SubmitStockFeed(ctx, cred, updates)
	if err != nil {
		return 0, len(updates), err
	}
	if err := recordChannelStockSent(schema, channel, updates, make([]error, len(updates))); err != nil {
		return 0, len(updates), err
	}
	skus := make([]string, len(updates))
	places := make([]int64, len(updates))
	for i, u := range updates {
		skus[i], places[i] = u.ChannelSKU, int64(i+1)
	}
	if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.channel_product_mapping m SET last_feed_id=$1,last_feed_message=u.place FROM unnest($2::text[],$3::bigint[]) AS u(sku,place) WHERE m.channel=$4 AND m.channel_sku=u.sku`, schema), feedID, pq.Array(skus), pq.Array(places), channel); err != nil {
		return 0, len(updates), err
	}
	pending := channelStockFeedPending{ID: feedID, SentAt: time.Now().UTC(), Listings: len(updates)}
	if err := mergeDocData(schema, "Channel", channel, map[string]interface{}{"stock_feed": pending}); err != nil {
		return 0, len(updates), err
	}
	return len(updates), 0, nil
}

// settleChannelStockFeed reads the result of the channel's pending feed and
// puts each refusal on its listing, so the next push sends it again. It says
// the push should wait while the marketplace is still working, since a
// listing sent now could be overwritten by the older feed. A feed not done
// after channelStockFeedWait counts as refused whole.
func settleChannelStockFeed(ctx context.Context, schema, channel string, feed ConnectorStockFeed, cred map[string]string) (waiting *channelStockFeedPending, err error) {
	var raw sql.NullString
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT data->'stock_feed' FROM %s.documents WHERE doctype='Channel' AND id=$1`, schema), channel).Scan(&raw); err != nil && err != sql.ErrNoRows {
		return nil, err
	}
	var pending channelStockFeedPending
	if !raw.Valid || json.Unmarshal([]byte(raw.String), &pending) != nil || pending.ID == "" {
		return nil, nil
	}
	out, askErr := feed.StockFeedResult(ctx, cred, pending.ID)
	if askErr != nil || !out.Done {
		if time.Since(pending.SentAt) < channelStockFeedWait {
			return &pending, nil
		}
		out = StockFeedOutcome{Done: true, Failed: fmt.Sprintf("the marketplace had not finished stock feed %s after %s", pending.ID, channelStockFeedWait)}
		if askErr != nil {
			out.Failed += ": " + askErr.Error()
		}
	}
	if out.Failed != "" {
		if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.channel_product_mapping SET last_send_error=$1 WHERE channel=$2 AND last_feed_id=$3`, schema), redactAndBoundLogField(out.Failed, 300), channel, pending.ID); err != nil {
			return nil, err
		}
	} else if len(out.Refused) > 0 {
		places := make([]int64, 0, len(out.Refused))
		reasons := make([]string, 0, len(out.Refused))
		for place, reason := range out.Refused {
			places = append(places, int64(place))
			reasons = append(reasons, redactAndBoundLogField(reason, 300))
		}
		if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.channel_product_mapping m SET last_send_error=u.reason FROM unnest($1::bigint[],$2::text[]) AS u(place,reason) WHERE m.channel=$3 AND m.last_feed_id=$4 AND m.last_feed_message=u.place`, schema), pq.Array(places), pq.Array(reasons), channel, pending.ID); err != nil {
			return nil, err
		}
	}
	done := map[string]interface{}{"id": pending.ID, "sent_at": pending.SentAt, "listings": pending.Listings, "done_at": time.Now().UTC(), "refused": len(out.Refused)}
	if out.Failed != "" {
		done["failed"] = out.Failed
	}
	return nil, mergeDocData(schema, "Channel", channel, map[string]interface{}{"stock_feed": nil, "stock_feed_last": done})
}

// pushChannelStock is the stock push behind the Push ATS button (every
// listing) and the schedule (changes only). Either is held when it would
// empty the shop, until an admin ticks Send held stock once on the channel.
func pushChannelStock(ctx context.Context, tenantID, channelCode string, changesOnly bool) (processed, failed int, err error) {
	cfg, cfgErr := LoadChannelRuntimeConfig(tenantID, channelCode)
	if cfgErr == nil && cfg.PauseStockPush {
		return 0, 0, fmt.Errorf("stock push is paused on channel %s", channelCode)
	}
	started := time.Now()
	status := "Success"
	defer func() {
		if err != nil && status == "Success" {
			status = "Failed"
		}
		recordChannelSyncRun(tenantID, channelCode, "Inventory Push", status, processed, failed, started, err)
	}()
	if cfgErr != nil {
		return 0, 0, cfgErr
	}
	connector, err := ResolveOmnichannelConnector(cfg.Platform)
	if err != nil {
		return 0, 0, err
	}
	cred, err := LoadConnectorCredential(tenantID, channelCode, cfg.Platform)
	if err != nil {
		return 0, 0, err
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return 0, 0, err
	}
	// 402.2: a large push went as a feed. Its refusals come back here, and
	// the push waits while the marketplace is still working through it.
	feed, feeds := connector.(ConnectorStockFeed)
	if feeds {
		waiting, feedErr := settleChannelStockFeed(ctx, schema, channelCode, feed, cred)
		if feedErr != nil {
			return 0, 0, feedErr
		}
		if waiting != nil {
			if changesOnly {
				return 0, 0, nil
			}
			return 0, 0, fmt.Errorf("the marketplace is still working through the stock feed of %d listings sent %d minutes ago; push again once it is done", waiting.Listings, int(time.Since(waiting.SentAt).Minutes()))
		}
	}
	updates, err := channelStockUpdates(tenantID, channelCode, cfg)
	if err != nil {
		return 0, 0, err
	}
	if !connector.Descriptor().PushPrice { // 402.2: only a connector that sends price compares it
		for i := range updates {
			updates[i].Price = 0
		}
	}
	sent, err := loadChannelStockSent(schema, channelCode)
	if err != nil {
		return 0, 0, err
	}
	if changesOnly {
		updates = channelStockToSend(time.Now(), updates, sent)
	}
	zeroing, inStock := channelStockZeroing(updates, sent)
	if channelStockHeld(zeroing, inStock) && !cfg.ReleaseHeldStock {
		status = "Held"
		_ = mergeDocData(schema, "Channel", channelCode, map[string]interface{}{"stock_push_held": map[string]interface{}{"at": time.Now().UTC().Format(time.RFC3339), "zeroing": zeroing, "in_stock": inStock}})
		return 0, 0, fmt.Errorf("stock push held: it would set %d of the %d listings in stock to 0. Check the stock, then tick Send Held Stock Once on channel %s", zeroing, inStock, channelCode)
	}
	if cfg.ReleaseHeldStock || cfg.StockHeld {
		// The tick sends one push; a push that is not held ends the hold.
		_ = mergeDocData(schema, "Channel", channelCode, map[string]interface{}{"stock_push_held": nil, "release_held_stock": false})
	}
	if len(updates) == 0 {
		return 0, 0, nil
	}
	if feeds && len(updates) >= feed.StockFeedMin() {
		return sendChannelStockFeed(ctx, schema, channelCode, feed, cred, updates)
	}
	each, ok := connector.(ConnectorInventoryEach)
	if !ok {
		if err = connector.PushInventory(ctx, cred, updates); err != nil {
			return 0, len(updates), err
		}
		return len(updates), 0, recordChannelStockSent(schema, channelCode, updates, make([]error, len(updates)))
	}
	results, runErr := each.PushInventoryEach(ctx, cred, updates)
	if recordErr := recordChannelStockSent(schema, channelCode, updates, results); recordErr != nil && runErr == nil {
		runErr = recordErr
	}
	var firstRefusal error
	for _, r := range results {
		if r == nil {
			processed++
			continue
		}
		failed++
		if firstRefusal == nil {
			firstRefusal = r
		}
	}
	if runErr != nil {
		return processed, len(updates) - processed, runErr
	}
	if processed == 0 && failed > 0 {
		return 0, failed, fmt.Errorf("every listing was refused: %w", firstRefusal)
	}
	return processed, failed, nil
}

// Channel states on Connector health (402.13), most urgent first.
const (
	ChannelStateNotConnected = "Not connected"
	ChannelStateByFile       = "By file"
	ChannelStateSignIn       = "Sign in again"
	ChannelStateStockHeld    = "Stock held"
	ChannelStatePaused       = "Paused"
	ChannelStateMapSKUs      = "Map SKUs"
	ChannelStateWaiting      = "Waiting"
	ChannelStateFailing      = "Failing"
	ChannelStateLive         = "Live"
)

// channelSignInError says a run failed because the marketplace refused the
// channel's sign-in, which only new keys fix.
func channelSignInError(message string) bool {
	m := strings.ToLower(message)
	for _, sign := range []string{"http 401", "http 403", "invalid_grant", "unauthorized", "unauthorised"} {
		if strings.Contains(m, sign) {
			return true
		}
	}
	return false
}

// channelState is the one state Connector health shows for a channel.
func channelState(h ChannelHealth, byFile bool) string {
	switch {
	case !h.CredentialsSet && byFile:
		return ChannelStateByFile
	case !h.CredentialsSet:
		return ChannelStateNotConnected
	case h.LastStatus == "Failed" && channelSignInError(h.LastError):
		return ChannelStateSignIn
	case h.StockHeld:
		return ChannelStateStockHeld
	case len(h.Paused) > 0:
		return ChannelStatePaused
	case h.OpenExceptions > 0:
		return ChannelStateMapSKUs
	case h.LastStatus == "":
		return ChannelStateWaiting
	case h.LastStatus == "Failed" || h.FailureRate >= 0.5:
		return ChannelStateFailing
	}
	return ChannelStateLive
}

// channelStockNotSent counts a channel's listings the marketplace refused at
// the last push, with the first few.
func channelStockNotSent(schema, channel string) (int, []string) {
	var n int
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.channel_product_mapping WHERE channel=$1 AND last_send_error IS NOT NULL`, schema), channel).Scan(&n)
	if n == 0 {
		return 0, nil
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT channel_sku FROM %s.channel_product_mapping WHERE channel=$1 AND last_send_error IS NOT NULL ORDER BY channel_sku LIMIT 10`, schema), channel)
	if err != nil {
		return n, nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if rows.Scan(&s) == nil {
			out = append(out, s)
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("channelStockNotSent: rows: %v", err)
	}
	return n, out
}
