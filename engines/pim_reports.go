package engines

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"strconv"
	"wholeops_erp/db"
)

// PIMDashboard is the compact catalog-health snapshot used by the PIM
// dashboard. Its values are deliberately counts, rather than a second
// derived-state table: PIMProductProfile is already the write-through
// snapshot for completeness and enrichment status, while publish jobs and
// media remain authoritative in their dedicated tables/documents.
type PIMDashboard struct {
	TotalProducts           int `json:"total_products"`
	IncompleteProducts      int `json:"incomplete_products"`
	PendingContentApprovals int `json:"pending_content_approvals"`
	ReadyToPublish          int `json:"ready_to_publish"`
	PublishedProducts       int `json:"published_products"`
	MissingMainImages       int `json:"missing_main_images"`
	QueuedPublishJobs       int `json:"queued_publish_jobs"`
	FailedPublishJobs       int `json:"failed_publish_jobs"`
}

// 134.6 (47.10.1): most rows any one PIM quality report returns (channel-mapping-gap is a Channel x Item cross join).
const pimReportRowCap = 5000

// ListPIMReport returns one allowlisted, read-only PIM quality report. The
// row maps keep the HTTP/UI layer generic while the SQL remains explicit and
// reviewable rather than accepting a caller-provided query or identifier.
func ListPIMReport(tenantID, name string) ([]map[string]interface{}, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	queries := map[string]string{
		"content-aging":       fmt.Sprintf(`SELECT id AS content_id, COALESCE(data->>'product_id','') AS item_code, COALESCE(data->>'language','') AS language, status, EXTRACT(DAY FROM CURRENT_TIMESTAMP - updated_at)::int AS age_days FROM %s.documents WHERE doctype = 'ProductContent' AND status IN ('Draft','Pending Approval','Rejected') ORDER BY updated_at ASC`, schema),
		"duplicate-media":     fmt.Sprintf(`SELECT COALESCE(data->>'checksum','') AS checksum, COUNT(*)::int AS media_count, string_agg(COALESCE(data->>'item',''), ', ' ORDER BY data->>'item') AS items FROM %s.documents WHERE doctype = 'ProductMedia' AND status = 'Active' AND deleted_at IS NULL AND COALESCE(data->>'checksum','') <> '' GROUP BY data->>'checksum' HAVING COUNT(*) > 1 ORDER BY media_count DESC, checksum`, schema),
		"channel-mapping-gap": fmt.Sprintf(`SELECT channel.id AS channel_code, item.id AS item_code, COALESCE(item.data->>'category','') AS erp_category FROM %s.documents channel CROSS JOIN %s.documents item WHERE channel.doctype = 'Channel' AND item.doctype = 'Item' AND COALESCE(item.data->>'category','') <> '' AND NOT EXISTS (SELECT 1 FROM %s.documents mapping WHERE mapping.doctype = 'ChannelCategoryMap' AND mapping.data->>'channel' = channel.id AND mapping.data->>'erp_category' = item.data->>'category') ORDER BY channel.id, item.id`, schema, schema, schema),
		"attribute-quality":   fmt.Sprintf(`SELECT id AS attribute_value_id, COALESCE(data->>'item','') AS item_code, COALESCE(data->>'attribute','') AS attribute_code, COALESCE(data->>'value','') AS value, status FROM %s.documents WHERE doctype = 'ProductAttributeValue' AND (BTRIM(COALESCE(data->>'value','')) = '' OR status <> 'Active') ORDER BY item_code, attribute_code`, schema),
		// Stage 26.4.4: media whose expiry_date has passed (or has none set
		// alongside a role that usually needs one, e.g. Certificate) but is
		// still Active - a governance gap, not caught by anything above.
		"media-expiry": fmt.Sprintf(`SELECT id AS media_id, COALESCE(data->>'item','') AS item_code, COALESCE(data->>'media_role','') AS media_role, COALESCE(data->>'expiry_date','') AS expiry_date FROM %s.documents WHERE doctype = 'ProductMedia' AND status = 'Active' AND deleted_at IS NULL AND COALESCE(data->>'expiry_date','') <> '' AND NULLIF(data->>'expiry_date','')::date <= public.erp_today() ORDER BY (data->>'expiry_date')::date ASC`, schema),
		// Stage 26.4.5: content past its owner-set SLA due date that still
		// hasn't reached Approved - a content-workflow health check, same
		// shape as content-aging above but keyed off the SLA field instead
		// of raw age.
		"content-sla-breach": fmt.Sprintf(`SELECT id AS content_id, COALESCE(data->>'product_id','') AS item_code, COALESCE(data->>'owner','') AS owner, status, COALESCE(data->>'sla_due_date','') AS sla_due_date FROM %s.documents WHERE doctype = 'ProductContent' AND status NOT IN ('Approved') AND COALESCE(data->>'sla_due_date','') <> '' AND NULLIF(data->>'sla_due_date','')::date < public.erp_today() ORDER BY (data->>'sla_due_date')::date ASC`, schema),
	}
	query, ok := queries[name]
	if !ok {
		return nil, fmt.Errorf("unknown PIM report %q", name)
	}
	rows, err := db.DB.Query(fmt.Sprintf("%s LIMIT %d", query, pimReportRowCap))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	result := []map[string]interface{}{}
	for rows.Next() {
		values := make([]interface{}, len(columns))
		destinations := make([]interface{}, len(columns))
		for i := range values {
			destinations[i] = &values[i]
		}
		if err := rows.Scan(destinations...); err != nil {
			return nil, err
		}
		row := map[string]interface{}{}
		for i, value := range values {
			if bytes, ok := value.([]byte); ok {
				row[columns[i]] = string(bytes)
			} else if value == nil {
				row[columns[i]] = ""
			} else {
				row[columns[i]] = value
			}
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil && err != sql.ErrNoRows {
		return nil, err
	}
	return result, nil
}

// GetPIMDashboard returns the current tenant's eight PIM catalog-health
// counters. PIMProductProfile is intentionally the source for product and
// enrichment counters: it is the existing per-Item snapshot maintained by
// the completeness/publish workflows, so reading the dashboard never causes
// an expensive rescore or mutates product state.
func GetPIMDashboard(tenantID string) (*PIMDashboard, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}

	dashboard := &PIMDashboard{}
	err = db.DB.QueryRow(fmt.Sprintf(`
		WITH profiles AS (
			SELECT
				COALESCE(data->>'product_id', '') AS product_id,
				COALESCE(NULLIF(data->>'completeness_score', '')::numeric, 0) AS completeness_score,
				COALESCE(data->>'enrichment_status', '') AS enrichment_status
			FROM %s.documents
			WHERE doctype = 'PIMProductProfile'
		)
		SELECT
			COUNT(*)::int,
			COUNT(*) FILTER (WHERE completeness_score < 100)::int,
			(SELECT COUNT(*)::int FROM %s.documents
				WHERE doctype = 'ProductContent' AND status = 'Pending Approval'),
			COUNT(*) FILTER (WHERE enrichment_status = 'Ready to Publish')::int,
			COUNT(*) FILTER (WHERE enrichment_status = 'Published')::int,
			COUNT(*) FILTER (WHERE NOT EXISTS (
				SELECT 1 FROM %s.documents media
				WHERE media.doctype = 'ProductMedia'
					AND media.status = 'Active' AND media.deleted_at IS NULL
					AND media.data->>'item' = profiles.product_id
					AND media.data->>'media_role' = 'Main Image'
			))::int,
			(SELECT COUNT(*)::int FROM %s.pim_publish_queue
				WHERE status IN ('Queued', 'Processing')),
			(SELECT COUNT(*)::int FROM %s.pim_publish_queue WHERE status = 'Failed')
		FROM profiles`, schema, schema, schema, schema, schema)).Scan(
		&dashboard.TotalProducts,
		&dashboard.IncompleteProducts,
		&dashboard.PendingContentApprovals,
		&dashboard.ReadyToPublish,
		&dashboard.PublishedProducts,
		&dashboard.MissingMainImages,
		&dashboard.QueuedPublishJobs,
		&dashboard.FailedPublishJobs,
	)
	if err != nil {
		return nil, err
	}
	return dashboard, nil
}

// GetSearchFeedExportCSV (Stage 26.4.9) is a read-only export of existing
// PIM data shaped for feeding an external search/discovery index (title,
// description, tags as facets, family/category, a ranking hint via the
// completeness score, and whether a main image exists) - a report, not a
// search engine of its own, same "reuse existing patterns" boundary the
// PDF's own §6.1 note draws. Scoped to the "en" default locale content only,
// same simplification BuildChannelPayload/CalculateCompleteness already
// make elsewhere for a single-locale-per-call shape.
// StreamSearchFeedExportCSV (BLD-046, formerly GetSearchFeedExportCSV)
// writes the whole-catalog search/discovery feed directly to w, one product
// row at a time, instead of materializing the entire catalog into a
// []searchFeedRow slice and then a second full in-memory CSV buffer first.
// This export has no natural row cap - a partial search/discovery feed
// would be a wrong feed, not a safely bounded one - so streaming, not
// capping, is the fix that keeps peak memory bounded for a large catalog.
// handlePIMSearchFeedExport is the only caller; it writes straight to the
// HTTP response, which is where the old double-buffering actually cost live
// request memory.
//
// Query/scan intentionally duplicates fetchSearchFeedRows's shape rather
// than reusing it: that function is shared by three other callers
// (pim_catalog.go, pim_export_template.go, pim_product_groups.go) which all
// pass a bounded, non-nil itemCodes and are not the unbounded case this
// exists to fix - changing its signature to stream would touch all three
// for no benefit to them.
func StreamSearchFeedExportCSV(tenantID string, w io.Writer) error {
	return StreamSearchFeedExportCSVContext(context.Background(), tenantID, w)
}

// StreamSearchFeedExportCSVContext is the BLD-046 cancellation-aware form.
// This is the one export path where cancellation is complete rather than
// merely prompt: the query itself runs through QueryContext, so abandoning
// the request cancels the statement on the PostgreSQL backend instead of
// leaving a whole-catalog scan running for a client that has gone away.
func StreamSearchFeedExportCSVContext(ctx context.Context, tenantID string, w io.Writer) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	rows, err := db.DB.QueryContext(ctx, fmt.Sprintf(`
		SELECT
			item.id AS item_code,
			COALESCE(item.data->>'name','') AS name,
			COALESCE(content.data->>'title','') AS title,
			COALESCE(content.data->>'short_desc','') AS short_desc,
			COALESCE(content.data->>'tags','') AS tags,
			COALESCE(item.data->>'family','') AS family,
			COALESCE(item.data->>'category','') AS category,
			COALESCE(NULLIF(profile.data->>'completeness_score','')::numeric, 0) AS completeness_score,
			EXISTS (
				SELECT 1 FROM %s.documents media
				WHERE media.doctype = 'ProductMedia' AND media.status = 'Active' AND media.deleted_at IS NULL
					AND media.data->>'item' = item.id AND media.data->>'media_role' = 'Main Image'
			) AS has_main_image
		FROM %s.documents item
		LEFT JOIN %s.documents profile ON profile.doctype = 'PIMProductProfile' AND profile.id = item.id || '::profile'
		LEFT JOIN %s.documents content ON content.doctype = 'ProductContent' AND content.data->>'product_id' = item.id AND content.data->>'language' = 'en' AND content.status = 'Approved'
		WHERE item.doctype = 'Item' AND item.status != 'Cancelled'
		ORDER BY item.id`, schema, schema, schema, schema))
	if err != nil {
		return err
	}
	defer rows.Close()

	writer := newSafeCSVWriter(w)
	if err := writer.Write([]string{"item_code", "name", "title", "short_desc", "tags", "family", "category", "completeness_score", "has_main_image"}); err != nil {
		return err
	}
	var row searchFeedRow
	written := 0
	for rows.Next() {
		// Checked per chunk, not per row: rows.Next itself already fails once
		// QueryContext's context is cancelled, so this only needs to stop the
		// CSV writing promptly in the window before that surfaces.
		if written%streamExportCancelCheckRows == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		written++
		if err := rows.Scan(&row.ItemCode, &row.Name, &row.Title, &row.ShortDesc, &row.Tags,
			&row.Family, &row.Category, &row.CompletenessScore, &row.HasMainImage); err != nil {
			return err
		}
		if err := writer.Write([]string{row.ItemCode, row.Name, row.Title, row.ShortDesc, row.Tags, row.Family, row.Category,
			strconv.FormatFloat(row.CompletenessScore, 'f', 1, 64), strconv.FormatBool(row.HasMainImage)}); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	writer.Flush()
	return writer.Error()
}

// streamExportCancelCheckRows is how often a streaming export consults ctx
// while writing rows (BLD-046).
const streamExportCancelCheckRows = 256

// searchFeedRow is one product's export-shaped view of its own PIM data.
type searchFeedRow struct {
	ItemCode          string
	Name              string
	Title             string
	ShortDesc         string
	Tags              string
	Family            string
	Category          string
	CompletenessScore float64
	HasMainImage      bool
}

// fetchSearchFeedRows is the single reader behind both the whole-catalog search
// feed above and 36.1.3's per-group export. A nil itemCodes means "every
// sellable product"; a non-nil (possibly empty) slice scopes the read to
// exactly those codes, so a group export cannot drift from the feed's column
// semantics by growing a second query.
func fetchSearchFeedRows(tenantID string, itemCodes []string) ([]searchFeedRow, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	scope, args := "", []interface{}{}
	if itemCodes != nil {
		scope = " AND item.id = ANY($1::text[])"
		args = append(args, pqTextArray(itemCodes))
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT
			item.id AS item_code,
			COALESCE(item.data->>'name','') AS name,
			COALESCE(content.data->>'title','') AS title,
			COALESCE(content.data->>'short_desc','') AS short_desc,
			COALESCE(content.data->>'tags','') AS tags,
			COALESCE(item.data->>'family','') AS family,
			COALESCE(item.data->>'category','') AS category,
			COALESCE(NULLIF(profile.data->>'completeness_score','')::numeric, 0) AS completeness_score,
			EXISTS (
				SELECT 1 FROM %s.documents media
				WHERE media.doctype = 'ProductMedia' AND media.status = 'Active' AND media.deleted_at IS NULL
					AND media.data->>'item' = item.id AND media.data->>'media_role' = 'Main Image'
			) AS has_main_image
		FROM %s.documents item
		LEFT JOIN %s.documents profile ON profile.doctype = 'PIMProductProfile' AND profile.id = item.id || '::profile'
		LEFT JOIN %s.documents content ON content.doctype = 'ProductContent' AND content.data->>'product_id' = item.id AND content.data->>'language' = 'en' AND content.status = 'Approved'
		WHERE item.doctype = 'Item' AND item.status != 'Cancelled'%s
		ORDER BY item.id`, schema, schema, schema, schema, scope), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []searchFeedRow{}
	for rows.Next() {
		var row searchFeedRow
		if err := rows.Scan(&row.ItemCode, &row.Name, &row.Title, &row.ShortDesc, &row.Tags,
			&row.Family, &row.Category, &row.CompletenessScore, &row.HasMainImage); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
