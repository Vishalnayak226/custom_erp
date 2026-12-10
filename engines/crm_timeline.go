package engines

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"wholeops_erp/db"
)

// Stage 101.1.2 - one timeline per customer: bills, returns, online orders,
// invoices, points, vouchers, messages with their send decision, tickets,
// notes, consent changes, feedback, appointments and journeys, by when they
// happened, newest first, each opening its own record. Paged by time: the
// next page asks for entries before the last one shown.

// CRMTimelineEntry is one thing that happened.
type CRMTimelineEntry struct {
	At         time.Time `json:"at"`
	Kind       string    `json:"kind"`
	Title      string    `json:"title"`
	Detail     string    `json:"detail,omitempty"`
	Amount     *float64  `json:"amount,omitempty"`
	RefDoctype string    `json:"ref_doctype,omitempty"`
	RefID      string    `json:"ref_id,omitempty"`
}

// CRMTimeline is one page of entries.
type CRMTimeline struct {
	Entries []CRMTimelineEntry `json:"entries"`
	More    bool               `json:"more"`
	Next    string             `json:"next,omitempty"`
}

// GetCRMTimeline returns up to limit entries before `before` (RFC 3339; blank
// for the newest), optionally only of the given kinds.
func GetCRMTimeline(tenantID, customerID, before string, limit int, kinds []string) (*CRMTimeline, error) {
	schema, err := crmSchema(tenantID)
	if err != nil {
		return nil, err
	}
	c, err := crmLoadCustomer(schema, customerID)
	if errors.Is(err, ErrCRMNotFound) {
		return nil, crmNotFound("customer", customerID)
	}
	if err != nil {
		return nil, err
	}
	if limit < 1 || limit > 100 {
		limit = 30
	}
	cutoff := time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
	if before = strings.TrimSpace(before); before != "" {
		t, err := time.Parse(time.RFC3339Nano, before)
		if err != nil {
			return nil, crmErr(CRMCodeCustomer, "the page marker is not a time")
		}
		cutoff = t
	}
	phone := strings.TrimSpace(strField(c.Data, "phone"))
	s := schema
	parts := map[string]string{
		"bill": fmt.Sprintf(`SELECT b.created_at, 'bill', 'Bill ' || COALESCE(NULLIF(b.data->>'bill_number', ''), b.id),
			COALESCE(NULLIF(b.data->>'location', '') || ' · ', '') || jsonb_array_length(%s)::text || ' line(s)', %s, 'POSCart', b.id
			FROM %s.documents b WHERE b.doctype = 'POSCart' AND b.status = 'Paid' AND b.deleted_at IS NULL AND b.data->>'customer_id' = $1`,
			crmItemsSQL("b"), crmBillAmountSQL("b"), s),
		"return": fmt.Sprintf(`SELECT r.created_at, 'return', 'Return ' || r.id, 'Bill ' || COALESCE(NULLIF(c.data->>'bill_number', ''), c.id) || ' · ' || r.status,
			%s, 'ReturnRequest', r.id
			FROM %s.documents r JOIN %s.documents c ON c.id = r.data->>'original_order_id' AND c.doctype = 'POSCart'
			WHERE r.doctype = 'ReturnRequest' AND r.deleted_at IS NULL AND c.data->>'customer_id' = $1`, crmNumSQL("r.data->>'total_refund_eligible'"), s, s),
		"invoice": fmt.Sprintf(`SELECT i.created_at, 'invoice', 'Invoice ' || COALESCE(NULLIF(i.data->>'invoice_number', ''), i.id), i.status,
			%s, 'SalesInvoice', i.id FROM %s.documents i WHERE i.doctype = 'SalesInvoice' AND i.deleted_at IS NULL AND i.data->>'customer' = $1`,
			crmNumSQL("i.data->>'total_amount'"), s),
		"points": fmt.Sprintf(`SELECT l.created_at, 'points',
			CASE WHEN l.transaction_type = 'Earn' THEN 'Earned ' ELSE 'Used ' END || l.points::text || ' point(s)',
			COALESCE(l.reference_doctype, '') || ' ' || COALESCE(l.reference_id, '') || CASE WHEN l.pending_until > NOW() THEN ' · pending until ' || to_char(l.pending_until, 'DD Mon') ELSE '' END,
			NULL::numeric, NULL::text, NULL::text FROM %s.loyalty_point_ledger l WHERE l.customer_id = $1 AND l.cancelled_at IS NULL`, s),
		"voucher": fmt.Sprintf(`SELECT v.created_at, 'voucher', 'Voucher ' || COALESCE(v.data->>'code', v.id),
			COALESCE(v.data->>'discount_value', '') || CASE WHEN v.data->>'discount_type' = 'Flat' THEN ' off' ELSE '%% off' END || ' · ' || v.status,
			NULL::numeric, 'Voucher', v.id FROM %s.documents v WHERE v.doctype = 'Voucher' AND v.deleted_at IS NULL AND v.data->>'customer_id' = $1`, s),
		// 396.2: a message says where it came from and every status it went
		// through, from its own history - nothing extra is stored. An SMS
		// sent because the step's WhatsApp message failed says so (396.3).
		"message": fmt.Sprintf(`SELECT m.created_at, 'message', m.channel || ' ' || m.purpose || ' message · ' || m.status,
			concat_ws(' · ',
				CASE m.run_kind
					WHEN 'journey' THEN 'Journey ' || COALESCE((SELECT jj.name FROM %[1]s.crm_journey_runs jr JOIN %[1]s.crm_journeys jj ON jj.id = jr.journey_id
						WHERE jr.id = regexp_replace(m.run_id, ':[0-9]+$', '')), '')
					WHEN 'campaign' THEN 'Campaign ' || COALESCE((SELECT d.data->>'name' FROM %[1]s.crm_campaign_runs cr JOIN %[1]s.documents d ON d.id = cr.campaign_id AND d.doctype = 'Campaign'
						WHERE cr.id = m.run_id), '')
					ELSE initcap(replace(m.run_kind, '_', ' ')) END,
				CASE WHEN m.run_kind = 'journey' AND m.channel = 'SMS' AND EXISTS (SELECT 1 FROM %[1]s.crm_sends w WHERE w.run_kind = 'journey'
					AND w.run_id = m.run_id AND w.customer_id = m.customer_id AND w.channel = 'WhatsApp' AND w.status = 'Failed') THEN 'instead of WhatsApp' END,
				m.reason_code || ': ' || COALESCE(m.reason_detail, ''),
				%[2]s,
				CASE WHEN m.reason_code IS NULL THEN NULLIF(left(COALESCE(m.rendered_body, ''), 160), '') END),
			m.cost_actual, 'CRMSend', m.id FROM %[1]s.crm_sends m WHERE m.customer_id = $1`, s, crmTrailSQL("m.history", "h.e->>'status'")),
		// 396.2: the customer's own WhatsApp / SMS replies.
		"reply": fmt.Sprintf(`SELECT cm.created_at, 'reply', c.channel || ' reply', left(COALESCE(cm.body, ''), 160), NULL::numeric, 'CRMConversation', c.id
			FROM %[1]s.crm_conversation_messages cm JOIN %[1]s.crm_conversations c ON c.id = cm.conversation_id
			WHERE c.customer_id = $1 AND cm.direction = 'in'`, s),
		"ticket": fmt.Sprintf(`SELECT t.created_at, 'ticket', 'Ticket ' || COALESCE(NULLIF(t.data->>'code', ''), t.id) || ' · ' || t.status,
			left(COALESCE(t.data->>'description', ''), 160), NULL::numeric, 'ServiceTicket', t.id
			FROM %s.documents t WHERE t.doctype = 'ServiceTicket' AND t.deleted_at IS NULL AND t.data->>'customer' = $1`, s),
		"note": fmt.Sprintf(`SELECT n.created_at, 'note', 'Note by ' || COALESCE(n.created_by, 'staff'), left(n.note, 300), NULL::numeric, NULL::text, NULL::text
			FROM %s.crm_customer_notes n WHERE n.customer_id = $1`, s),
		"consent": fmt.Sprintf(`SELECT g.created_at, 'consent', initcap(g.action) || ': ' || g.channel || ' ' || g.purpose, g.source || COALESCE(' · ' || g.recorded_by, ''),
			NULL::numeric, NULL::text, NULL::text FROM %s.crm_consent_ledger g WHERE g.customer_id = $1`, s),
		"feedback": fmt.Sprintf(`SELECT COALESCE(f.responded_at, f.created_at), 'feedback',
			CASE WHEN f.score IS NULL THEN 'Feedback asked' ELSE 'Feedback score ' || f.score::text END, left(COALESCE(f.comment, ''), 200),
			NULL::numeric, 'POSCart', f.bill_id FROM %s.crm_feedback f WHERE f.customer_id = $1`, s),
		"appointment": fmt.Sprintf(`SELECT a.slot_start, 'appointment', a.kind || ' at ' || a.store || ' · ' || a.status, COALESCE(a.note, ''), NULL::numeric, 'CRMAppointment', a.id
			FROM %s.crm_appointments a WHERE a.customer_id = $1`, s),
		"task": fmt.Sprintf(`SELECT k.created_at, 'task', initcap(replace(k.kind, '_', ' ')) || ': ' || k.title, k.status || COALESCE(' · ' || k.outcome, ''), NULL::numeric, 'CRMTask', k.id
			FROM %s.crm_tasks k WHERE k.customer_id = $1`, s),
		"tier": fmt.Sprintf(`SELECT e.occurred_at, 'tier', 'Tier ' || COALESCE(NULLIF(e.payload->>'from', ''), 'none') || ' to ' || COALESCE(NULLIF(e.payload->>'to', ''), 'none'),
			'', NULL::numeric, NULL::text, NULL::text FROM %s.crm_events e WHERE e.customer_id = $1 AND e.event_type = 'tier_changed'`, s),
		// 396.2: a journey run shows each step it took, from its own history.
		"journey": fmt.Sprintf(`SELECT j.started_at, 'journey', 'Journey ' || COALESCE(jj.name, j.journey_id) || ' · ' || j.state,
			COALESCE(%[2]s, NULLIF(j.exit_reason, ''), ''), NULL::numeric, 'CRMJourney', j.journey_id
			FROM %[1]s.crm_journey_runs j LEFT JOIN %[1]s.crm_journeys jj ON jj.id = j.journey_id WHERE j.customer_id = $1`, s,
			crmTrailSQL("j.history", "COALESCE(NULLIF(h.e->>'detail', ''), h.e->>'status')")),
	}
	if phone != "" {
		parts["order"] = fmt.Sprintf(`SELECT o.created_at, 'order', 'Order ' || COALESCE(NULLIF(o.data->>'channel_order_id', ''), o.id) || ' · ' || COALESCE(o.data->>'channel', ''),
			COALESCE(o.data->>'order_status', o.status), %s, 'SalesOrder', o.id
			FROM %s.documents o WHERE o.doctype = 'SalesOrder' AND o.deleted_at IS NULL
			  AND right(regexp_replace(COALESCE(o.data->>'customer_phone', ''), '[^0-9]', '', 'g'), 10) = right(regexp_replace($2, '[^0-9]', '', 'g'), 10)
			  AND length(regexp_replace($2, '[^0-9]', '', 'g')) >= 8`, crmNumSQL("o.data->>'total_amount'"), s)
	}
	// 486.4: the customer's leads, a Meta lead form's with its campaign, ad and form.
	if metaTablesReady(s) {
		parts["lead"] = fmt.Sprintf(`SELECT l.created_at, 'lead', 'Lead · ' || l.source || COALESCE(' · ' || NULLIF(a.campaign_name, ''), ''),
			concat_ws(' · ', NULLIF(a.ad_name, ''), NULLIF(a.form_name, ''), l.status), NULL::numeric, 'CRMLead', l.id
			FROM %[1]s.crm_leads l LEFT JOIN %[1]s.crm_lead_ads a ON a.lead_id = l.id WHERE l.customer_id = $1`, s)
	}
	want := map[string]bool{}
	for _, k := range kinds {
		if k = strings.TrimSpace(k); k != "" {
			want[k] = true
		}
	}
	var selects []string
	for _, k := range []string{"bill", "return", "order", "invoice", "points", "voucher", "message", "reply", "ticket", "note", "consent", "feedback", "appointment", "task", "journey", "tier", "lead"} {
		q, ok := parts[k]
		if !ok || (len(want) > 0 && !want[k]) {
			continue
		}
		selects = append(selects, "("+q+")")
	}
	if len(selects) == 0 {
		return &CRMTimeline{Entries: []CRMTimelineEntry{}}, nil
	}
	args := []interface{}{c.ID}
	if phone != "" {
		args = append(args, phone)
	} else {
		args = append(args, "")
	}
	args = append(args, cutoff.UTC().Format("2006-01-02 15:04:05.999999"), limit+1, crmTrailZone(schema))
	// $2 is referenced only by the order part and $5 only by the trails; keep
	// both bound either way.
	query := fmt.Sprintf(`SELECT at, kind, title, COALESCE(detail, ''), amount, COALESCE(ref_doctype, ''), COALESCE(ref_id, '') FROM (%s) t(at, kind, title, detail, amount, ref_doctype, ref_id)
		WHERE at < $3::timestamp AND ($2::text IS NOT NULL) AND ($5::text IS NOT NULL) ORDER BY at DESC LIMIT $4`, strings.Join(selects, " UNION ALL "))
	rows, err := db.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &CRMTimeline{Entries: []CRMTimelineEntry{}}
	for rows.Next() {
		var e CRMTimelineEntry
		var amount *float64
		if err := rows.Scan(&e.At, &e.Kind, &e.Title, &e.Detail, &amount, &e.RefDoctype, &e.RefID); err != nil {
			return nil, err
		}
		if amount != nil {
			v := round2(*amount)
			e.Amount = &v
		}
		out.Entries = append(out.Entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out.Entries) > limit {
		out.Entries = out.Entries[:limit]
		out.More = true
		out.Next = out.Entries[limit-1].At.Format(time.RFC3339Nano)
	}
	return out, nil
}

// crmTrailSQL (396.2) turns a history array ({at, status, detail} entries,
// crmHistoryEntry) into one line, "label DD Mon HH24:MI → ...", in the
// customer time zone ($5). An entry without a proper time shows its label
// alone, so an odd row can never break the timeline.
func crmTrailSQL(col, label string) string {
	return fmt.Sprintf(`(SELECT string_agg(concat_ws(' ', %s,
			CASE WHEN h.e->>'at' ~ '^\d{4}-\d{2}-\d{2}T' THEN to_char((h.e->>'at')::timestamptz AT TIME ZONE $5::text, 'DD Mon HH24:MI') END), ' → ' ORDER BY h.n)
		FROM jsonb_array_elements(CASE WHEN jsonb_typeof(%s) = 'array' THEN %s ELSE '[]'::jsonb END) WITH ORDINALITY h(e, n))`, label, col, col)
}

// crmTrailZone is the CRM time zone as a name Postgres knows. crmLocation
// falls back to a fixed "IST" zone, which Postgres reads as Israel time, so
// anything Go cannot load as a real zone becomes Asia/Kolkata.
func crmTrailZone(schema string) string {
	name := strings.TrimSpace(GetSettingStringForSchema(schema, "crm.time_zone"))
	if _, err := time.LoadLocation(name); err != nil || name == "" || name == "Local" {
		return "Asia/Kolkata"
	}
	return name
}
