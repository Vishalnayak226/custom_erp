package engines

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"wholeops_erp/db"

	"github.com/lib/pq"
)

// Item 406.1: one Audit trail report - every record change, sign-in, print
// and export in a client's account, module by module, with who did it
// (a person, System, System · <job> or System · support), when, the old and
// new values and where it came from. It reads audit_logs, which the documents
// triggers fill in the same transaction as each change (406.2), and, for
// dates past the hot year, the audit archive (406.5).

// AuditTrailReportID is the report's id; it needs the audit log right, audit.logs
// (ReportAllowedForRole).
const AuditTrailReportID = "audit-trail"

// auditTrailDefaultDays is how far back a run reads when it names no date
// and no record, so an open run does not scan years of rows.
const auditTrailDefaultDays = 30

// auditTrailActions are the action filter's choices, in the report's words.
var auditTrailActions = []string{"Created", "Changed", "Status", "Deleted", "Restored", "Removed for good", "Printed", "Exported", "Signed in", "Other"}

func init() {
	RegisterReport(ReportDefinition{ID: AuditTrailReportID, Label: "Audit trail", Category: "Admin", StoreKey: "-",
		Params: []ReportParam{
			{Key: "from", Label: "From", Type: "date"}, {Key: "to", Label: "To", Type: "date"},
			{Key: "module", Label: "Module", Type: "text"},
			{Key: "record_type", Label: "Record type", Type: "text"},
			{Key: "record", Label: "Record", Type: "text"},
			{Key: "action", Label: "Action", Type: "select", Options: "," + strings.Join(auditTrailActions, ",")},
			{Key: "who", Label: "Who", Type: "text"},
			{Key: "by", Label: "By", Type: "select", Options: ",Person,System,Support"},
		},
		Columns: []ReportColumn{
			{Key: "when", Label: "When"}, {Key: "module", Label: "Module"}, {Key: "record_type", Label: "Record type"},
			{Key: "record", Label: "Record", Type: "doclink"}, {Key: "action", Label: "Action"}, {Key: "who", Label: "Who"},
			{Key: "source", Label: "From"}, {Key: "change", Label: "Old → new", Sensitive: true, AuditSees: true}, {Key: "reason", Label: "Reason"},
		},
		Run: func(tenantID string, p map[string]string) ([]map[string]interface{}, error) {
			rows, _, err := auditTrailPage(tenantID, p, ReportPage{Limit: maxReportRunRows + 1})
			if err != nil {
				return nil, err
			}
			if len(rows) > maxReportRunRows {
				return nil, reportTooBig(maxReportRunRows)
			}
			return rows, nil
		},
		RunPage: auditTrailPage,
	})
}

// auditTrailWho is how the trail names who did it: a person by their user
// name; automatic work as System or System · <job>; the platform's support
// sign-in as System · support (the person's own name stays in the platform's
// log, 406.3).
func auditTrailWho(userID, username string) (who, by string) {
	switch {
	case userID == "" || userID == "system":
		return "System", "System"
	case strings.HasPrefix(userID, "system:"):
		job := strings.TrimPrefix(userID, "system:")
		job = strings.TrimPrefix(job, "job:")
		return "System · " + job, "System"
	case strings.EqualFold(userID, PlatformSupportUsername):
		return "System · support", "Support"
	}
	if username != "" {
		return username, "Person"
	}
	return userID, "Person"
}

// auditTrailSource is where a change came from: the request's device when
// the row recorded one, else what the actor says (an import, a webhook, a
// job), else a screen.
func auditTrailSource(userID, device string) string {
	if device != "" {
		return device
	}
	switch {
	case userID == "" || userID == "system":
		return "System"
	case strings.HasPrefix(userID, "system:"):
		job := strings.ToLower(userID)
		switch {
		case strings.Contains(job, "import"):
			return "Import"
		case strings.Contains(job, "webhook"):
			return "Webhook"
		}
		return "Job"
	case strings.EqualFold(userID, PlatformSupportUsername):
		return "Support"
	}
	return "Screen"
}

var (
	auditFieldsChanged = regexp.MustCompile(`^Fields changed: (\{.*\}) for Document ID: `)
	auditReasonSuffix  = regexp.MustCompile(`\(reason: (.*)\)$`)
)

// auditTrailChange turns a stored change into "field: old → new; ..." and
// pulls out the reason; any other row shows its own details.
func auditTrailChange(details string) (change, reason string) {
	if m := auditReasonSuffix.FindStringSubmatch(details); m != nil {
		reason = m[1]
		details = strings.TrimSpace(strings.TrimSuffix(details, m[0]))
	}
	m := auditFieldsChanged.FindStringSubmatch(details)
	if m == nil {
		return clipAuditText(details, 300), reason
	}
	var fields map[string]struct {
		Old interface{} `json:"old"`
		New interface{} `json:"new"`
	}
	if json.Unmarshal([]byte(m[1]), &fields) != nil {
		return clipAuditText(details, 300), reason
	}
	keys := make([]string, 0, len(fields))
	for k := range fields {
		if !auditNoise[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s: %s → %s", k, auditTrailValue(fields[k].Old), auditTrailValue(fields[k].New)))
	}
	return clipAuditText(strings.Join(parts, "; "), 600), reason
}

func auditTrailValue(v interface{}) string {
	switch x := v.(type) {
	case nil:
		return "(blank)"
	case string:
		if x == "" {
			return "(blank)"
		}
		return clipAuditText(x, 80)
	case []interface{}:
		return fmt.Sprintf("(%d lines)", len(x))
	case map[string]interface{}:
		return "(details)"
	}
	return clipAuditText(fmt.Sprint(v), 80)
}

func clipAuditText(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// auditTrailPage reads one page of the trail, newest first, filtered in SQL.
func auditTrailPage(tenantID string, p map[string]string, page ReportPage) ([]map[string]interface{}, int, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, 0, err
	}
	// The system's own bookkeeping records are left out, except that asking
	// for a report export is how an export shows: "Exported".
	noise := make([]string, 0, len(activityNoise))
	for d := range activityNoise {
		noise = append(noise, "'"+d+"'")
	}
	sort.Strings(noise)
	from, to := strings.TrimSpace(p["from"]), strings.TrimSpace(p["to"])
	record := strings.TrimSpace(p["record"])
	if from == "" && to == "" && record == "" {
		from = time.Now().AddDate(0, 0, -auditTrailDefaultDays).Format("2006-01-02")
	}
	// 406.5: dates the archive may hold read its rows too, as one list.
	source := schema + ".audit_logs"
	archived, err := auditTrailArchivedRows(tenantID, schema, from, to)
	if err != nil {
		return nil, 0, err
	}
	if len(archived) > 0 {
		source = fmt.Sprintf(`(SELECT created_at, seq, user_id, device, details, entity_type, entity_id, action FROM %s.audit_logs
		  UNION ALL SELECT created_at, seq, user_id, NULL, details, entity_type, entity_id, action FROM pg_temp.audit_trail_archived)`, schema)
	}
	// One row per audit line, with its record type, record, action and who
	// worked out once, so every filter and the paging run in the database.
	inner := fmt.Sprintf(`
		SELECT a.created_at, a.seq, COALESCE(a.user_id, '') AS user_id, COALESCE(u.username, '') AS username,
		       COALESCE(a.device, '') AS device, COALESCE(a.details, '') AS details,
		       COALESCE(a.entity_type, dm.name, '') AS record_type,
		       COALESCE(a.entity_id, substring(a.details from 'Document ID: (\S+)'), '') AS record,
		       COALESCE(pm.display_name, '') AS module,
		       CASE
		         WHEN a.action IN ('CREATE_ReportExportJob', 'DATA_EXPORT') OR a.action LIKE '%%\_EXPORTED' THEN 'Exported'
		         WHEN a.action LIKE 'CREATE\_%%' THEN 'Created'
		         WHEN a.action LIKE 'DELETE\_%%' AND a.details LIKE 'Removed for good%%' THEN 'Removed for good'
		         WHEN a.action LIKE 'DELETE\_%%' OR a.action LIKE 'SOFT\_DELETE\_%%' THEN 'Deleted'
		         WHEN a.action LIKE 'RESTORE\_%%' OR a.action LIKE 'REACTIVATE\_%%' THEN 'Restored'
		         WHEN a.action LIKE 'UPDATE\_%%' AND a.details LIKE 'Fields changed: {%%"status": {"new":%%' THEN 'Status'
		         WHEN a.action LIKE 'UPDATE\_%%' THEN 'Changed'
		         WHEN a.action LIKE 'PRINT\_%%' OR a.action LIKE '%%\_PRINTED' OR a.action LIKE '%%REPRINT%%' THEN 'Printed'
		         WHEN a.action IN ('LOGIN', 'LOGOUT', 'LOGIN_FAILED') THEN 'Signed in'
		         ELSE 'Other'
		       END AS act,
		       a.action AS raw_action,
		       CASE
		         WHEN COALESCE(a.user_id, '') IN ('', 'system') OR a.user_id LIKE 'system:%%' THEN 'System'
		         WHEN lower(a.user_id) = lower($1) THEN 'Support'
		         ELSE 'Person'
		       END AS by_kind
		  FROM %[3]s a
		  LEFT JOIN %[1]s.doctype_meta dm
		         ON dm.name = COALESCE(a.entity_type, substring(a.action from '^(?:CREATE|UPDATE|DELETE|RESTORE|SOFT_DELETE|REACTIVATE)_(.+)$'))
		  LEFT JOIN public.modules pm ON pm.module_key = dm.module_key
		  LEFT JOIN %[1]s.users u ON u.id = a.user_id
		 WHERE a.action !~ '^[A-Z]+-[0-9]{4}$'
		   AND (COALESCE(a.entity_type, dm.name, '') NOT IN (%[2]s) OR a.action = 'CREATE_ReportExportJob')`, schema, strings.Join(noise, ", "), source)
	args := []interface{}{PlatformSupportUsername}
	add := func(cond string, v interface{}) {
		args = append(args, v)
		inner += fmt.Sprintf(" AND "+cond, len(args))
	}
	if from != "" {
		add("a.created_at >= public.erp_day_start($%d::date)", from)
	}
	if to != "" {
		add("a.created_at < public.erp_day_start($%d::date + 1)", to)
	}
	q := `SELECT created_at, user_id, username, device, details, record_type, record, module, act, raw_action, count(*) OVER () FROM (` + inner + `) t WHERE true`
	where := func(cond string, v string) {
		args = append(args, v)
		q += fmt.Sprintf(" AND "+cond, len(args))
	}
	if v := strings.TrimSpace(p["module"]); v != "" {
		where("module ILIKE '%%' || $%d || '%%'", v)
	}
	if v := strings.TrimSpace(p["record_type"]); v != "" {
		where("record_type ILIKE '%%' || $%d || '%%'", v)
	}
	if record != "" {
		where("record ILIKE $%d", record)
	}
	if v := strings.TrimSpace(p["action"]); v != "" {
		where("act = $%d", v)
	}
	if v := strings.TrimSpace(p["who"]); v != "" {
		where("(user_id ILIKE '%%' || $%d || '%%' OR username ILIKE '%%' || $%[1]d || '%%')", v)
	}
	if v := strings.TrimSpace(p["by"]); v != "" {
		where("by_kind = $%d", v)
	}
	order := "DESC"
	if page.Desc {
		order = "ASC"
	}
	q += fmt.Sprintf(" ORDER BY created_at %s, seq %[1]s NULLS LAST", order)
	if page.Limit > 0 {
		q += fmt.Sprintf(" LIMIT %d OFFSET %d", page.Limit, page.Offset)
	}
	query := dbQuery
	if len(archived) > 0 {
		// The archived rows sit in a temporary table for this one read; it
		// goes with the transaction.
		tx, err := db.DB.Begin()
		if err != nil {
			return nil, 0, err
		}
		defer tx.Rollback()
		if err := loadAuditTrailArchived(tx, archived); err != nil {
			return nil, 0, err
		}
		query = tx.Query
	}
	rows, err := query(q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []map[string]interface{}
	total := 0
	for rows.Next() {
		var at time.Time
		var userID, username, device, details, recordType, recordID, module, act, rawAction string
		if err := rows.Scan(&at, &userID, &username, &device, &details, &recordType, &recordID, &module, &act, &rawAction, &total); err != nil {
			return nil, 0, err
		}
		who, _ := auditTrailWho(userID, username)
		change, reason := auditTrailChange(details)
		if act == "Other" || act == "Signed in" || act == "Printed" || act == "Exported" {
			act = auditTrailActionLabel(rawAction, act)
		}
		row := map[string]interface{}{
			"when": catStamp(at), "module": module, "record_type": recordType, "record": recordID,
			"action": act, "who": who, "source": auditTrailSource(userID, device), "change": change, "reason": reason,
		}
		if recordType != "" && recordID != "" && !activityNoise[recordType] {
			row["record_doctype"], row["record_id"] = recordType, recordID
		}
		out = append(out, row)
	}
	return out, total, rows.Err()
}

// auditTrailActionLabel names an event row in words: LOGIN_FAILED is
// "Sign-in failed", ITEM_RELEASE_APPROVED is "Item release approved".
func auditTrailActionLabel(raw, fallback string) string {
	switch raw {
	case "LOGIN":
		return "Signed in"
	case "LOGOUT":
		return "Signed out"
	case "LOGIN_FAILED":
		return "Sign-in failed"
	}
	if raw == "" || strings.HasPrefix(raw, "CREATE_") {
		return fallback
	}
	words := strings.ToLower(strings.ReplaceAll(raw, "_", " "))
	return strings.ToUpper(words[:1]) + words[1:]
}

// 406.5: rows past the hot year move to the audit archive (audit_archive.go:
// one compressed, encrypted file per sealed hour, kept 8 years). A trail whose
// dates reach them reads the archived hours that cover the dates, each checked
// against what its checkpoint sealed; one that fails its check stops the read
// rather than show a trail with a hole in it. A read holds at most about a
// month of archived hours.
const (
	auditTrailArchiveMax     = 800
	auditTrailArchiveRowsMax = 200000
)

func auditTrailArchivedRows(tenantID, schema, from, to string) ([]AuditArchiveRow, error) {
	// Nothing younger than the archive's floor is ever archived.
	if from == "" || from >= time.Now().AddDate(0, 0, -minArchiveAfterDays).Format("2006-01-02") {
		return nil, nil
	}
	// An hour's window ends at its checkpoint and starts after the one before;
	// a day either side covers a row stamped at its transaction's start.
	q := fmt.Sprintf(`SELECT a.id::text FROM %[1]s.audit_archives a
		  JOIN %[1]s.audit_checkpoints c ON c.id = a.checkpoint_id AND c.archive_id = a.id
		 WHERE c.created_at >= public.erp_day_start($1::date) - interval '1 day'`, schema)
	args := []interface{}{from}
	if to != "" {
		args = append(args, to)
		q += fmt.Sprintf(` AND COALESCE((SELECT max(p.created_at) FROM %s.audit_checkpoints p WHERE p.to_seq < a.from_seq), '-infinity'::timestamp)
		         < public.erp_day_start($2::date + 1) + interval '1 day'`, schema)
	}
	q += fmt.Sprintf(" ORDER BY a.from_seq LIMIT %d", auditTrailArchiveMax+1)
	rows, err := dbQuery(q, args...)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) > auditTrailArchiveMax {
		return nil, fmt.Errorf("those dates reach more archived history than one view reads; choose a month or less")
	}
	var out []AuditArchiveRow
	for _, id := range ids {
		m, err := loadAndVerifyArchive(tenantID, schema, id)
		if err != nil {
			return nil, fmt.Errorf("an archived part of the audit trail failed its check, so it is not shown: %w", err)
		}
		out = append(out, m.Rows...)
		if len(out) > auditTrailArchiveRowsMax {
			return nil, fmt.Errorf("those dates reach more archived history than one view reads; choose fewer days")
		}
	}
	return out, nil
}

// loadAuditTrailArchived puts archived rows in pg_temp.audit_trail_archived
// for the transaction, in one statement.
func loadAuditTrailArchived(tx *sql.Tx, rows []AuditArchiveRow) error {
	if _, err := tx.Exec(`CREATE TEMP TABLE audit_trail_archived (created_at timestamp, seq bigint, user_id text,
		details text, entity_type text, entity_id text, action text) ON COMMIT DROP`); err != nil {
		return err
	}
	at := make([]string, len(rows))
	seq := make([]int64, len(rows))
	user, details, etype, eid, action := make([]string, len(rows)), make([]string, len(rows)), make([]string, len(rows)), make([]string, len(rows)), make([]string, len(rows))
	for i, r := range rows {
		at[i] = r.CreatedAt.Format("2006-01-02 15:04:05.999999")
		seq[i], user[i], details[i], etype[i], eid[i], action[i] = r.Seq, r.UserID, r.Details, r.EntityType, r.EntityID, r.Action
	}
	_, err := tx.Exec(`INSERT INTO audit_trail_archived
		SELECT a, s, u, NULLIF(d, ''), NULLIF(t, ''), NULLIF(e, ''), x
		  FROM unnest($1::timestamp[], $2::bigint[], $3::text[], $4::text[], $5::text[], $6::text[], $7::text[]) AS r(a, s, u, d, t, e, x)`,
		pq.Array(at), pq.Array(seq), pq.Array(user), pq.Array(details), pq.Array(etype), pq.Array(eid), pq.Array(action))
	return err
}
