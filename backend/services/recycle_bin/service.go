package recycle_bin

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/transactions"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/rodtep/calcsync"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

const (
	DefaultPageSize         = 50
	DefaultRetentionDays    = 30
	MaxPageSize             = 200
	settingRetentionDays    = "recycle_retention_days"
	settingAutoPurgeEnabled = "recycle_auto_purge_enabled"
	settingLastPurgeAt      = "recycle_last_purge_at"
)

type fkParentSpec struct {
	ParentTable string
	FKColumn    string
}

type fkChildSpec struct {
	ChildTable string
	FKColumn   string
}

type tableMeta struct {
	Name      string
	LabelExpr string
	Summary   string
	Parents   []fkParentSpec
	Children  []fkChildSpec
}

var canonicalTables = []string{
	"expenses",
	"expense_invoices",
	"boe_calculations",
	"boe_details",
	"invoice_line_items",
	"invoices",
	"shipments",
	"items",
	"suppliers",
	"service_providers",
	"expense_types",
}

// leafFirstPurgeOrder orders tables from leaf entities to root entities so multi-pass
// retention cleanup clears children before parents (including shipments before boe_details).
var leafFirstPurgeOrder = []string{
	"expenses",
	"expense_invoices",
	"boe_calculations",
	"invoice_line_items",
	"invoices",
	"shipments",
	"boe_details",
	"items",
	"suppliers",
	"service_providers",
	"expense_types",
}

var tableRegistry = map[string]tableMeta{
	"suppliers": {
		Name:      "suppliers",
		LabelExpr: `COALESCE(supplier_name, '') || COALESCE(' (' || short_name || ')', '')`,
		Summary:   `COALESCE(country, '') || ' · ' || COALESCE(email, '')`,
		Children: []fkChildSpec{
			{ChildTable: "shipments", FKColumn: "supplier_id"},
			{ChildTable: "items", FKColumn: "supplier_id"},
			{ChildTable: "tally_supplier_mappings", FKColumn: "supplier_id"},
		},
	},
	"items": {
		Name:      "items",
		LabelExpr: `COALESCE(part_number, '') || ' - ' || COALESCE(item_description, '')`,
		Summary:   `'HSN ' || COALESCE(hsn_code, '') || ' · ' || COALESCE(currency, '')`,
		Parents: []fkParentSpec{
			{ParentTable: "suppliers", FKColumn: "supplier_id"},
		},
		Children: []fkChildSpec{
			{ChildTable: "invoice_line_items", FKColumn: "item_id"},
			{ChildTable: "boe_items", FKColumn: "item_id"},
		},
	},
	"shipments": {
		Name:      "shipments",
		LabelExpr: `COALESCE(invoice_number, id) || ' (' || COALESCE(shipment_mode, 'N/A') || ')'`,
		Summary:   `COALESCE(invoice_date, '') || ' · ' || COALESCE(invoice_currency, '')`,
		Parents: []fkParentSpec{
			{ParentTable: "suppliers", FKColumn: "supplier_id"},
			{ParentTable: "boe_details", FKColumn: "boe_id"},
		},
		Children: []fkChildSpec{
			{ChildTable: "invoices", FKColumn: "shipment_id"},
			{ChildTable: "boe_calculations", FKColumn: "shipment_id"},
			{ChildTable: "shipment_containers", FKColumn: "shipment_id"},
			{ChildTable: "expense_invoices", FKColumn: "shipment_id"},
			{ChildTable: "expenses", FKColumn: "shipment_id"},
			{ChildTable: "tally_voucher_logs", FKColumn: "shipment_id"},
		},
	},
	"invoices": {
		Name:      "invoices",
		LabelExpr: `id || ' (' || COALESCE(status, '') || ')'`,
		Summary:   `'Shipment ' || COALESCE(shipment_id, '')`,
		Parents: []fkParentSpec{
			{ParentTable: "shipments", FKColumn: "shipment_id"},
		},
		Children: []fkChildSpec{
			{ChildTable: "invoice_line_items", FKColumn: "invoice_id"},
		},
	},
	"invoice_line_items": {
		Name:      "invoice_line_items",
		LabelExpr: `id`,
		Summary:   `'Invoice ' || COALESCE(invoice_id, '') || ' · Item ' || COALESCE(item_id, '')`,
		Parents: []fkParentSpec{
			{ParentTable: "invoices", FKColumn: "invoice_id"},
			{ParentTable: "items", FKColumn: "item_id"},
		},
	},
	"boe_details": {
		Name:      "boe_details",
		LabelExpr: `COALESCE(be_number, id) || ' (' || COALESCE(be_date, '') || ')'`,
		Summary:   `COALESCE(location, '') || ' · Duty ' || printf('%.2f', COALESCE(duty_amount, 0))`,
		Children: []fkChildSpec{
			{ChildTable: "boe_calculations", FKColumn: "boe_id"},
			{ChildTable: "shipments", FKColumn: "boe_id"},
			{ChildTable: "boe_attachments", FKColumn: "boe_id"},
		},
	},
	"boe_calculations": {
		Name:      "boe_calculations",
		LabelExpr: `COALESCE(invoice_number, id) || ' (' || COALESCE(status, '') || ')'`,
		Summary:   `COALESCE(supplier_name, '') || ' · Shipment ' || COALESCE(shipment_id, '')`,
		Parents: []fkParentSpec{
			{ParentTable: "shipments", FKColumn: "shipment_id"},
			{ParentTable: "boe_details", FKColumn: "boe_id"},
		},
		Children: []fkChildSpec{
			{ChildTable: "boe_items", FKColumn: "boe_calculation_id"},
			{ChildTable: "boe_attachments", FKColumn: "boe_calculation_id"},
		},
	},
	"service_providers": {
		Name:      "service_providers",
		LabelExpr: `COALESCE(name, id)`,
		Summary:   `COALESCE(gstin, 'No GSTIN') || ' · ' || COALESCE(state, '')`,
		Children: []fkChildSpec{
			{ChildTable: "expense_invoices", FKColumn: "service_provider_id"},
			{ChildTable: "expenses", FKColumn: "service_provider_id"},
		},
	},
	"expense_types": {
		Name:      "expense_types",
		LabelExpr: `COALESCE(name, id)`,
		Summary:   `'Default IGST ' || COALESCE(CAST(default_igst_rate AS TEXT), '0') || '%'`,
		Children: []fkChildSpec{
			{ChildTable: "expenses", FKColumn: "expense_type_id"},
		},
	},
	"expense_invoices": {
		Name:      "expense_invoices",
		LabelExpr: `COALESCE(invoice_no, id) || ' (' || COALESCE(invoice_date, '') || ')'`,
		Summary:   `'Shipment ' || COALESCE(shipment_id, '') || ' · Provider ' || COALESCE(service_provider_id, '')`,
		Parents: []fkParentSpec{
			{ParentTable: "shipments", FKColumn: "shipment_id"},
			{ParentTable: "service_providers", FKColumn: "service_provider_id"},
		},
		Children: []fkChildSpec{
			{ChildTable: "expenses", FKColumn: "expense_invoice_id"},
			{ChildTable: "expense_attachments", FKColumn: "expense_invoice_id"},
		},
	},
	"expenses": {
		Name:      "expenses",
		LabelExpr: `COALESCE(invoice_no, id) || ' · ' || COALESCE(remarks, expense_type_id)`,
		Summary:   `'Amount ₹' || printf('%.2f', COALESCE(amount, 0)) || ' · Date ' || COALESCE(invoice_date, '')`,
		Parents: []fkParentSpec{
			{ParentTable: "expense_invoices", FKColumn: "expense_invoice_id"},
			{ParentTable: "shipments", FKColumn: "shipment_id"},
			{ParentTable: "expense_types", FKColumn: "expense_type_id"},
			{ParentTable: "service_providers", FKColumn: "service_provider_id"},
		},
		Children: []fkChildSpec{
			{ChildTable: "expense_attachments", FKColumn: "expense_id"},
		},
	},
}

// Service manages centralized soft-delete browsing, parent-validated restore, dependency-gated purge, and retention cleanup.
type Service struct {
	db          *sql.DB
	security    *security.Service
	audit       *audit.Service
	restoreCtrl *connection.RestoreControl
}

// NewService constructs a Recycle Bin Service instance.
func NewService(db *sql.DB, sec *security.Service, aud *audit.Service, restoreCtrl *connection.RestoreControl) *Service {
	return &Service{
		db:          db,
		security:    sec,
		audit:       aud,
		restoreCtrl: restoreCtrl,
	}
}

// SetDB rebinds the service to an active database handle.
func (s *Service) SetDB(db *sql.DB) {
	s.db = db
}

func validateTable(name string) (tableMeta, error) {
	key := strings.TrimSpace(name)
	meta, ok := tableRegistry[key]
	if !ok {
		return tableMeta{}, fmt.Errorf("invalid recycle bin table %q (must be one of the 11 core allowlisted tables)", name)
	}
	return meta, nil
}

// GetSoftDeleteTables returns the fixed 11 allowlisted tables tracked in the Recycle Bin.
func (s *Service) GetSoftDeleteTables() ([]string, error) {
	if _, err := s.security.RequirePermission(security.PermRecycleBinView); err != nil {
		return nil, err
	}
	out := make([]string, len(canonicalTables))
	copy(out, canonicalTables)
	return out, nil
}

// GetRecycleBinDeletedCount returns the exact aggregate soft-deleted row count across all 11 tables.
func (s *Service) GetRecycleBinDeletedCount() (int64, error) {
	if _, err := s.security.RequirePermission(security.PermRecycleBinView); err != nil {
		return 0, err
	}
	var total int64
	for _, tbl := range canonicalTables {
		var c int64
		q := fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE deleted_at IS NOT NULL`, transactions.QuoteIdent(tbl))
		if err := s.db.QueryRow(q).Scan(&c); err != nil {
			return 0, fmt.Errorf("count deleted rows in %s: %w", tbl, err)
		}
		total += c
	}
	return total, nil
}

// GetRetentionPolicy returns the configured retention days, auto-purge toggle, and last purge timestamp.
func (s *Service) GetRetentionPolicy() (models.RecycleBinRetentionPolicy, error) {
	if _, err := s.security.RequirePermission(security.PermRecycleBinView); err != nil {
		return models.RecycleBinRetentionPolicy{}, err
	}
	return s.loadRetentionPolicy(), nil
}

// SaveRetentionPolicy validates and persists retention settings in app_settings.
func (s *Service) SaveRetentionPolicy(retentionDays int, autoPurgeEnabled bool) (models.RecycleBinRetentionPolicy, error) {
	sess, err := s.security.RequirePermission(security.PermRecycleBinPurge)
	if err != nil {
		return models.RecycleBinRetentionPolicy{}, err
	}
	if s.restoreCtrl != nil {
		if err := s.restoreCtrl.RequireIdle(); err != nil {
			return models.RecycleBinRetentionPolicy{}, err
		}
	}
	if retentionDays < 1 || retentionDays > 3650 {
		return models.RecycleBinRetentionPolicy{}, errors.New("retentionDays must be between 1 and 3650")
	}

	autoVal := "false"
	if autoPurgeEnabled {
		autoVal = "true"
	}

	ctx := context.Background()
	err = transactions.WithinTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := upsertAppSettingTx(ctx, tx, settingRetentionDays, strconv.Itoa(retentionDays)); err != nil {
			return err
		}
		if err := upsertAppSettingTx(ctx, tx, settingAutoPurgeEnabled, autoVal); err != nil {
			return err
		}
		return s.audit.RecordTableAuditTx(tx, "app_settings", settingRetentionDays, "UPDATE", sess.UserID, nil, map[string]any{
			"retentionDays":    retentionDays,
			"autoPurgeEnabled": autoPurgeEnabled,
		}, nil)
	})
	if err != nil {
		return models.RecycleBinRetentionPolicy{}, fmt.Errorf("save retention policy: %w", err)
	}
	return s.loadRetentionPolicy(), nil
}

// GetOverview returns aggregate deleted metrics, expiry counts, distinct actors, and retention policy.
func (s *Service) GetOverview() (models.RecycleBinOverview, error) {
	if _, err := s.security.RequirePermission(security.PermRecycleBinView); err != nil {
		return models.RecycleBinOverview{}, err
	}

	policy := s.loadRetentionPolicy()
	perTable, sumDeleted, err := s.collectPerTableCounts()
	if err != nil {
		return models.RecycleBinOverview{}, err
	}

	tablesAffected := 0
	for _, cnt := range perTable {
		if cnt > 0 {
			tablesAffected++
		}
	}

	expiredCutoff := time.Now().UTC().AddDate(0, 0, -policy.RetentionDays).Format("2006-01-02 15:04:05")
	soonDays := max(0, policy.RetentionDays-7)
	expiringSoonCutoff := time.Now().UTC().AddDate(0, 0, -soonDays).Format("2006-01-02 15:04:05")

	unionSQL := s.buildUnionSelect(canonicalTables, false)
	var expiredCount, expiringSoonCount int64
	var oldestRaw, newestRaw sql.NullString

	aggSQL := fmt.Sprintf(`
		SELECT
			COALESCE(SUM(CASE WHEN datetime(deleted_at) < datetime(?) THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN datetime(deleted_at) >= datetime(?) AND datetime(deleted_at) < datetime(?) THEN 1 ELSE 0 END), 0),
			MIN(deleted_at),
			MAX(deleted_at)
		FROM (%s)
	`, unionSQL)
	if err := s.db.QueryRow(aggSQL, expiredCutoff, expiredCutoff, expiringSoonCutoff).Scan(
		&expiredCount, &expiringSoonCount, &oldestRaw, &newestRaw,
	); err != nil {
		return models.RecycleBinOverview{}, fmt.Errorf("aggregate recycle bin overview: %w", err)
	}

	actorSQL := fmt.Sprintf(`SELECT DISTINCT deleted_by FROM (%s) WHERE TRIM(deleted_by) != '' ORDER BY deleted_by ASC`, unionSQL)
	actorRows, err := s.db.Query(actorSQL)
	if err != nil {
		return models.RecycleBinOverview{}, fmt.Errorf("query deleted_by actors: %w", err)
	}
	defer actorRows.Close()

	actors := make([]string, 0)
	for actorRows.Next() {
		var actor string
		if scanErr := actorRows.Scan(&actor); scanErr == nil && strings.TrimSpace(actor) != "" {
			actors = append(actors, actor)
		}
	}

	return models.RecycleBinOverview{
		TotalDeleted:      sumDeleted,
		TablesAffected:    tablesAffected,
		ExpiredCount:      expiredCount,
		ExpiringSoonCount: expiringSoonCount,
		OldestDeletedAt:   oldestRaw.String,
		NewestDeletedAt:   newestRaw.String,
		PerTableCounts:    perTable,
		Actors:            actors,
		Policy:            policy,
	}, nil
}

// GetDeletedRecords lists soft-deleted rows (PAGE_SIZE=50 by default) with per-table counts and reconciliation checks.
func (s *Service) GetDeletedRecords(tableName, search string, page, pageSize int) (models.RecycleBinListResponse, error) {
	return s.QueryDeletedRecords(models.RecycleBinQueryRequest{
		TableName: tableName,
		Search:    search,
		Page:      page,
		PageSize:  pageSize,
	})
}

// QueryDeletedRecords lists soft-deleted rows with table, actor, age-window, search, and sort filters.
func (s *Service) QueryDeletedRecords(req models.RecycleBinQueryRequest) (models.RecycleBinListResponse, error) {
	if _, err := s.security.RequirePermission(security.PermRecycleBinView); err != nil {
		return models.RecycleBinListResponse{}, err
	}

	page := req.Page
	if page <= 0 {
		page = 1
	}
	pageSize := req.PageSize
	if pageSize <= 0 {
		pageSize = DefaultPageSize
	}
	if pageSize > MaxPageSize {
		pageSize = MaxPageSize
	}

	perTable, sumDeleted, err := s.collectPerTableCounts()
	if err != nil {
		return models.RecycleBinListResponse{}, err
	}

	search := strings.TrimSpace(req.Search)
	deletedBy := strings.TrimSpace(req.DeletedBy)
	ageFilter := strings.TrimSpace(strings.ToLower(req.AgeFilter))

	var targetTables []string
	if strings.TrimSpace(req.TableName) == "" || strings.EqualFold(req.TableName, "all") {
		targetTables = canonicalTables
	} else {
		if _, err := validateTable(req.TableName); err != nil {
			return models.RecycleBinListResponse{}, err
		}
		targetTables = []string{req.TableName}
	}

	policy := s.loadRetentionPolicy()
	now := time.Now().UTC()
	expiredCutoff := now.AddDate(0, 0, -policy.RetentionDays).Format("2006-01-02 15:04:05")
	soonDays := max(0, policy.RetentionDays-7)
	expiringSoonCutoff := now.AddDate(0, 0, -soonDays).Format("2006-01-02 15:04:05")
	last24hCutoff := now.Add(-24 * time.Hour).Format("2006-01-02 15:04:05")
	last7dCutoff := now.AddDate(0, 0, -7).Format("2006-01-02 15:04:05")

	unionParts := make([]string, 0, len(targetTables))
	args := make([]any, 0, len(targetTables)*6)
	for _, tbl := range targetTables {
		meta := tableRegistry[tbl]
		qTbl := transactions.QuoteIdent(tbl)
		part := fmt.Sprintf(
			`SELECT '%s' AS tbl, CAST(id AS TEXT) AS rec_id, (%s) AS label, (%s) AS summary, COALESCE(deleted_at, '') AS deleted_at, COALESCE(deleted_by, '') AS deleted_by
			 FROM %s
			 WHERE deleted_at IS NOT NULL`,
			tbl, meta.LabelExpr, meta.Summary, qTbl,
		)
		if search != "" {
			like := "%" + search + "%"
			part += fmt.Sprintf(` AND (CAST(id AS TEXT) LIKE ? OR (%s) LIKE ? OR (%s) LIKE ? OR COALESCE(deleted_by, '') LIKE ?)`, meta.LabelExpr, meta.Summary)
			args = append(args, like, like, like, like)
		}
		if deletedBy != "" && !strings.EqualFold(deletedBy, "all") {
			part += ` AND COALESCE(deleted_by, '') = ?`
			args = append(args, deletedBy)
		}
		switch ageFilter {
		case "last_24h":
			part += ` AND datetime(deleted_at) >= datetime(?)`
			args = append(args, last24hCutoff)
		case "last_7d":
			part += ` AND datetime(deleted_at) >= datetime(?)`
			args = append(args, last7dCutoff)
		case "expiring_soon":
			part += ` AND datetime(deleted_at) >= datetime(?) AND datetime(deleted_at) < datetime(?)`
			args = append(args, expiredCutoff, expiringSoonCutoff)
		case "expired":
			part += ` AND datetime(deleted_at) < datetime(?)`
			args = append(args, expiredCutoff)
		}
		unionParts = append(unionParts, part)
	}

	fullSubquery := strings.Join(unionParts, " UNION ALL ")

	var filteredTotal int64
	countSQL := fmt.Sprintf(`SELECT COUNT(*) FROM (%s)`, fullSubquery)
	if err := s.db.QueryRow(countSQL, args...).Scan(&filteredTotal); err != nil {
		return models.RecycleBinListResponse{}, fmt.Errorf("count filtered deleted records: %w", err)
	}

	orderClause := resolveOrderClause(req.SortBy)
	offset := (page - 1) * pageSize
	pageSQL := fmt.Sprintf(`SELECT tbl, rec_id, label, summary, deleted_at, deleted_by FROM (%s) %s LIMIT ? OFFSET ?`, fullSubquery, orderClause)
	pageArgs := append(append([]any{}, args...), pageSize, offset)

	rows, err := s.db.Query(pageSQL, pageArgs...)
	if err != nil {
		return models.RecycleBinListResponse{}, fmt.Errorf("query deleted records: %w", err)
	}
	defer rows.Close()

	records := make([]models.RecycleBinRecord, 0)
	for rows.Next() {
		var r models.RecycleBinRecord
		if err := rows.Scan(&r.TableName, &r.RecordID, &r.Label, &r.Summary, &r.DeletedAt, &r.DeletedBy); err != nil {
			return models.RecycleBinListResponse{}, err
		}
		r.AgeDays, r.IsExpired = computeAgeAndExpiry(r.DeletedAt, policy.RetentionDays, now)
		records = append(records, r)
	}
	if err := rows.Err(); err != nil {
		return models.RecycleBinListResponse{}, err
	}

	return models.RecycleBinListResponse{
		TableName:        req.TableName,
		Search:           search,
		Page:             page,
		PageSize:         pageSize,
		Total:            filteredTotal,
		AggregateDeleted: sumDeleted,
		TableSumDeleted:  sumDeleted,
		CountMismatch:    false,
		PerTableCounts:   perTable,
		Rows:             records,
	}, nil
}

// InspectDeletedRecord returns complete field values, parent integrity chain, child dependency breakdown, and conflict diagnostics.
func (s *Service) InspectDeletedRecord(tableName, recordID string) (models.RecycleBinInspectResult, error) {
	if _, err := s.security.RequirePermission(security.PermRecycleBinView); err != nil {
		return models.RecycleBinInspectResult{}, err
	}
	meta, err := validateTable(tableName)
	if err != nil {
		return models.RecycleBinInspectResult{}, err
	}
	cleanID := strings.TrimSpace(recordID)
	if cleanID == "" {
		return models.RecycleBinInspectResult{}, errors.New("recordId is required")
	}

	policy := s.loadRetentionPolicy()
	now := time.Now().UTC()

	var rec models.RecycleBinRecord
	rec.TableName = meta.Name
	recSQL := fmt.Sprintf(
		`SELECT CAST(id AS TEXT), (%s), (%s), COALESCE(deleted_at, ''), COALESCE(deleted_by, '')
		 FROM %s WHERE CAST(id AS TEXT) = ? AND deleted_at IS NOT NULL`,
		meta.LabelExpr, meta.Summary, transactions.QuoteIdent(meta.Name),
	)
	if err := s.db.QueryRow(recSQL, cleanID).Scan(&rec.RecordID, &rec.Label, &rec.Summary, &rec.DeletedAt, &rec.DeletedBy); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return models.RecycleBinInspectResult{}, fmt.Errorf("soft-deleted record %s not found in %s", cleanID, meta.Name)
		}
		return models.RecycleBinInspectResult{}, fmt.Errorf("load record summary: %w", err)
	}
	rec.AgeDays, rec.IsExpired = computeAgeAndExpiry(rec.DeletedAt, policy.RetentionDays, now)

	fields, rawMap, err := s.loadRecordFields(meta.Name, cleanID)
	if err != nil {
		return models.RecycleBinInspectResult{}, err
	}
	rec.RawFields = rawMap

	ctx := context.Background()
	parentChain, anyHardMissing, anySoftDeletedParent, err := s.inspectParentChain(ctx, meta.Name, cleanID)
	if err != nil {
		return models.RecycleBinInspectResult{}, err
	}

	deps, err := s.scanDependencies(ctx, meta, []string{cleanID})
	if err != nil {
		return models.RecycleBinInspectResult{}, err
	}
	childRefs, err := s.scanChildRefs(ctx, meta, cleanID, 50)
	if err != nil {
		return models.RecycleBinInspectResult{}, err
	}

	conflicts, err := s.detectRestoreConflictsForTarget(ctx, meta.Name, cleanID)
	if err != nil {
		return models.RecycleBinInspectResult{}, err
	}
	// Also check unique conflicts for any soft-deleted ancestors if RestoreWithParents would restore them.
	if !anyHardMissing && anySoftDeletedParent {
		for _, pNode := range parentChain {
			if pNode.Status == "soft_deleted" {
				pConf, cErr := s.detectRestoreConflictsForTarget(ctx, pNode.TableName, pNode.RecordID)
				if cErr != nil {
					return models.RecycleBinInspectResult{}, cErr
				}
				conflicts = append(conflicts, pConf...)
			}
		}
	}

	var totalChildCount, activeChildCount, softDeletedChildCount int64
	for _, d := range deps {
		totalChildCount += d.TotalCount
		activeChildCount += d.ActiveCount
		softDeletedChildCount += d.TotalCount - d.ActiveCount
	}
	// Verify whether deep cascade purge would hit non-soft-deletable or active descendants.
	canCascade := totalChildCount > 0 && activeChildCount == 0
	if canCascade {
		_, activeDesc, err := s.collectDescendants(ctx, meta.Name, []string{cleanID})
		if err != nil || len(activeDesc) > 0 {
			canCascade = false
		}
	}

	canRestoreDirect := !anyHardMissing && !anySoftDeletedParent && len(conflicts) == 0
	canRestoreWithParents := !anyHardMissing && anySoftDeletedParent && len(conflicts) == 0

	return models.RecycleBinInspectResult{
		Record:                rec,
		Fields:                fields,
		ParentChain:           parentChain,
		Dependencies:          deps,
		ChildRefs:             childRefs,
		Conflicts:             conflicts,
		CanRestoreDirect:      canRestoreDirect,
		CanRestoreWithParents: canRestoreWithParents,
		CanPurgeDirect:        totalChildCount == 0,
		CanPurgeCascade:       canCascade,
		SoftDeletedChildCount: softDeletedChildCount,
		ActiveChildCount:      activeChildCount,
	}, nil
}

// RestoreDeletedRecords restores records in an allowlisted table after verifying every parent exists and is active.
func (s *Service) RestoreDeletedRecords(tableName string, recordIDs []string) (models.RecycleBinActionResult, error) {
	ctx := context.Background()
	sess, err := s.security.RequirePermission(security.PermRecycleBinRestore)
	if err != nil {
		return models.RecycleBinActionResult{}, err
	}
	if s.restoreCtrl != nil {
		if err := s.restoreCtrl.RequireIdle(); err != nil {
			return models.RecycleBinActionResult{}, err
		}
	}
	meta, err := validateTable(tableName)
	if err != nil {
		return models.RecycleBinActionResult{}, err
	}
	cleanIDs := cleanNonEmpty(recordIDs)
	if len(cleanIDs) == 0 {
		return models.RecycleBinActionResult{}, errors.New("at least one recordId is required")
	}

	missingMap := make(map[string]map[string]struct{})
	for _, id := range cleanIDs {
		for _, p := range meta.Parents {
			q := fmt.Sprintf(`SELECT COALESCE(CAST(%s AS TEXT), '') FROM %s WHERE CAST(id AS TEXT) = ?`,
				transactions.QuoteIdent(p.FKColumn), transactions.QuoteIdent(meta.Name))
			var parentID string
			if err := s.db.QueryRow(q, id).Scan(&parentID); err != nil || strings.TrimSpace(parentID) == "" {
				continue
			}
			var activeCount int
			pQ := fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE CAST(id AS TEXT) = ? AND deleted_at IS NULL`,
				transactions.QuoteIdent(p.ParentTable))
			if err := s.db.QueryRow(pQ, parentID).Scan(&activeCount); err != nil || activeCount == 0 {
				if missingMap[p.ParentTable] == nil {
					missingMap[p.ParentTable] = make(map[string]struct{})
				}
				missingMap[p.ParentTable][parentID] = struct{}{}
			}
		}
	}

	if len(missingMap) > 0 {
		groups := buildMissingParentGroups(missingMap)
		return models.RecycleBinActionResult{
			Action:         "restore",
			TableName:      meta.Name,
			Blocked:        true,
			ErrorCode:      "missing_parent",
			Message:        "Cannot restore record(s) because referenced parent records are missing or deleted.",
			MissingParents: groups,
		}, nil
	}

	var conflicts []models.RecycleBinConflict
	for _, id := range cleanIDs {
		c, err := s.detectRestoreConflictsForTarget(ctx, meta.Name, id)
		if err != nil {
			return models.RecycleBinActionResult{}, err
		}
		conflicts = append(conflicts, c...)
	}
	if len(conflicts) > 0 {
		return models.RecycleBinActionResult{
			Action:    "restore",
			TableName: meta.Name,
			Blocked:   true,
			ErrorCode: "unique_conflict",
			Message:   fmt.Sprintf("Cannot restore because an active record in %s already uses the same unique key (%s).", meta.Name, conflicts[0].Constraint),
			Conflicts: conflicts,
		}, nil
	}

	var restored int
	err = transactions.WithinTx(ctx, s.db, func(tx *sql.Tx) error {
		q := fmt.Sprintf(`UPDATE %s SET deleted_at = NULL, deleted_by = NULL WHERE CAST(id AS TEXT) = ? AND deleted_at IS NOT NULL`, transactions.QuoteIdent(meta.Name))
		for _, id := range cleanIDs {
			res, err := tx.ExecContext(ctx, q, id)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			restored += int(n)
		}
		for _, id := range cleanIDs {
			if sErr := syncRoDTEPAfterRestoreTx(tx, meta.Name, id, sess); sErr != nil {
				return sErr
			}
		}
		return s.audit.RecordTableAuditTx(tx, meta.Name, strings.Join(cleanIDs, ","), "RESTORE", sess.UserID, nil, map[string]any{"restored": restored}, nil)
	})
	if err != nil {
		return models.RecycleBinActionResult{}, fmt.Errorf("restore deleted records: %w", err)
	}

	return models.RecycleBinActionResult{
		Action:         "restore",
		TableName:      meta.Name,
		ProcessedCount: restored,
		SkippedCount:   len(cleanIDs) - restored,
		Message:        fmt.Sprintf("Restored %d record(s) from %s.", restored, meta.Name),
	}, nil
}

// syncRoDTEPAfterRestoreTx re-applies RoDTEP scrip reservations/debits when a BOE calculation (or its BOE)
// comes back from the Recycle Bin. The restore fails cleanly if the scrip balance is no longer available.
func syncRoDTEPAfterRestoreTx(tx *sql.Tx, tableName, recordID string, sess security.SessionInfo) error {
	op := calcsync.Operator{UserID: sess.UserID, Name: sess.Username}
	switch tableName {
	case "boe_calculations":
		var boeID string
		if err := tx.QueryRow(`SELECT COALESCE(boe_id, '') FROM boe_calculations WHERE CAST(id AS TEXT) = ?`, recordID).Scan(&boeID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		return calcsync.SyncBOETx(tx, boeID, op, "calculation restored from Recycle Bin")
	case "boe_details":
		return calcsync.SyncBOETx(tx, recordID, op, "BOE restored from Recycle Bin")
	}
	return nil
}

// RestoreWithParents atomically restores soft-deleted ancestor records top-down before restoring target records.
func (s *Service) RestoreWithParents(tableName string, recordIDs []string) (models.RecycleBinActionResult, error) {
	ctx := context.Background()
	sess, err := s.security.RequirePermission(security.PermRecycleBinRestore)
	if err != nil {
		return models.RecycleBinActionResult{}, err
	}
	if s.restoreCtrl != nil {
		if err := s.restoreCtrl.RequireIdle(); err != nil {
			return models.RecycleBinActionResult{}, err
		}
	}
	meta, err := validateTable(tableName)
	if err != nil {
		return models.RecycleBinActionResult{}, err
	}
	cleanIDs := cleanNonEmpty(recordIDs)
	if len(cleanIDs) == 0 {
		return models.RecycleBinActionResult{}, errors.New("at least one recordId is required")
	}

	plan, hardMissing, err := s.collectRestoreChain(ctx, meta.Name, cleanIDs)
	if err != nil {
		return models.RecycleBinActionResult{}, err
	}
	if len(hardMissing) > 0 {
		return models.RecycleBinActionResult{
			Action:         "restore_cascade",
			TableName:      meta.Name,
			Blocked:        true,
			ErrorCode:      "missing_parent",
			Message:        "Cannot cascade-restore because required parent record(s) no longer exist in the database.",
			MissingParents: buildMissingParentGroups(hardMissing),
		}, nil
	}

	var conflicts []models.RecycleBinConflict
	for _, step := range plan {
		c, err := s.detectRestoreConflictsForTarget(ctx, step.TableName, step.RecordID)
		if err != nil {
			return models.RecycleBinActionResult{}, err
		}
		conflicts = append(conflicts, c...)
	}
	if len(conflicts) > 0 {
		return models.RecycleBinActionResult{
			Action:    "restore_cascade",
			TableName: meta.Name,
			Blocked:   true,
			ErrorCode: "unique_conflict",
			Message:   fmt.Sprintf("Cannot cascade-restore due to an active unique-key conflict in %s (%s).", conflicts[0].TableName, conflicts[0].Constraint),
			Conflicts: conflicts,
		}, nil
	}

	restoredByTable := make(map[string]int)
	totalRestored := 0
	err = transactions.WithinTx(ctx, s.db, func(tx *sql.Tx) error {
		for _, step := range plan {
			q := fmt.Sprintf(`UPDATE %s SET deleted_at = NULL, deleted_by = NULL WHERE CAST(id AS TEXT) = ? AND deleted_at IS NOT NULL`, transactions.QuoteIdent(step.TableName))
			res, err := tx.ExecContext(ctx, q, step.RecordID)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			if n > 0 {
				restoredByTable[step.TableName] += int(n)
				totalRestored += int(n)
			}
		}
		for _, step := range plan {
			if sErr := syncRoDTEPAfterRestoreTx(tx, step.TableName, step.RecordID, sess); sErr != nil {
				return sErr
			}
		}
		return s.audit.RecordTableAuditTx(tx, meta.Name, strings.Join(cleanIDs, ","), "CASCADE_RESTORE", sess.UserID, nil, map[string]any{
			"totalRestored":   totalRestored,
			"restoredByTable": restoredByTable,
		}, nil)
	})
	if err != nil {
		return models.RecycleBinActionResult{}, fmt.Errorf("cascade restore records: %w", err)
	}

	return models.RecycleBinActionResult{
		Action:         "restore_cascade",
		TableName:      meta.Name,
		ProcessedCount: totalRestored,
		Message:        fmt.Sprintf("Restored %d record(s) including parent chain for %s.", totalRestored, meta.Name),
	}, nil
}

// PermanentlyDeleteRecords checks FK dependencies across child tables and permanently deletes safe records.
func (s *Service) PermanentlyDeleteRecords(tableName string, recordIDs []string) (models.RecycleBinActionResult, error) {
	ctx := context.Background()
	sess, err := s.security.RequirePermission(security.PermRecycleBinPurge)
	if err != nil {
		return models.RecycleBinActionResult{}, err
	}
	if s.restoreCtrl != nil {
		if err := s.restoreCtrl.RequireIdle(); err != nil {
			return models.RecycleBinActionResult{}, err
		}
	}
	meta, err := validateTable(tableName)
	if err != nil {
		return models.RecycleBinActionResult{}, err
	}
	cleanIDs := cleanNonEmpty(recordIDs)
	if len(cleanIDs) == 0 {
		return models.RecycleBinActionResult{}, errors.New("at least one recordId is required")
	}

	deps, err := s.scanDependencies(ctx, meta, cleanIDs)
	if err != nil {
		return models.RecycleBinActionResult{}, err
	}
	if len(deps) > 0 {
		parts := make([]string, 0, len(deps))
		for _, d := range deps {
			parts = append(parts, fmt.Sprintf("%s.%s (%d)", d.ChildTable, d.ForeignKey, d.TotalCount))
		}
		return models.RecycleBinActionResult{
			Action:       "purge",
			TableName:    meta.Name,
			Blocked:      true,
			ErrorCode:    "DEPENDENCY",
			Message:      "DEPENDENCY: cannot permanently delete because referencing rows exist in " + strings.Join(parts, ", "),
			Dependencies: deps,
		}, nil
	}

	var purged int
	err = transactions.WithinTx(ctx, s.db, func(tx *sql.Tx) error {
		q := fmt.Sprintf(`DELETE FROM %s WHERE CAST(id AS TEXT) = ? AND deleted_at IS NOT NULL`, transactions.QuoteIdent(meta.Name))
		for _, id := range cleanIDs {
			res, err := tx.ExecContext(ctx, q, id)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			purged += int(n)
		}
		return s.audit.RecordTableAuditTx(tx, meta.Name, strings.Join(cleanIDs, ","), "PURGE", sess.UserID, nil, map[string]any{"purged": purged}, nil)
	})
	if err != nil {
		return models.RecycleBinActionResult{}, fmt.Errorf("permanently delete records: %w", err)
	}

	return models.RecycleBinActionResult{
		Action:         "purge",
		TableName:      meta.Name,
		ProcessedCount: purged,
		SkippedCount:   len(cleanIDs) - purged,
		Message:        fmt.Sprintf("Permanently deleted %d record(s) from %s.", purged, meta.Name),
	}, nil
}

// PurgeWithDeletedChildren permanently deletes soft-deleted target records along with any soft-deleted descendants
// in bottom-up order, while still blocking whenever any active or non-soft-deletable child record exists.
func (s *Service) PurgeWithDeletedChildren(tableName string, recordIDs []string) (models.RecycleBinActionResult, error) {
	ctx := context.Background()
	sess, err := s.security.RequirePermission(security.PermRecycleBinPurge)
	if err != nil {
		return models.RecycleBinActionResult{}, err
	}
	if s.restoreCtrl != nil {
		if err := s.restoreCtrl.RequireIdle(); err != nil {
			return models.RecycleBinActionResult{}, err
		}
	}
	meta, err := validateTable(tableName)
	if err != nil {
		return models.RecycleBinActionResult{}, err
	}
	cleanIDs := cleanNonEmpty(recordIDs)
	if len(cleanIDs) == 0 {
		return models.RecycleBinActionResult{}, errors.New("at least one recordId is required")
	}

	plan, activeBlockers, err := s.collectDescendants(ctx, meta.Name, cleanIDs)
	if err != nil {
		return models.RecycleBinActionResult{}, err
	}
	if len(activeBlockers) > 0 {
		parts := make([]string, 0, len(activeBlockers))
		for _, d := range activeBlockers {
			parts = append(parts, fmt.Sprintf("%s.%s (%d active)", d.ChildTable, d.ForeignKey, d.ActiveCount))
		}
		return models.RecycleBinActionResult{
			Action:       "purge_cascade",
			TableName:    meta.Name,
			Blocked:      true,
			ErrorCode:    "DEPENDENCY",
			Message:      "DEPENDENCY: cannot cascade-purge because active or non-soft-deletable child rows exist in " + strings.Join(parts, ", "),
			Dependencies: activeBlockers,
		}, nil
	}

	purgedByTable := make(map[string]int)
	totalPurged := 0
	err = transactions.WithinTx(ctx, s.db, func(tx *sql.Tx) error {
		for _, step := range plan {
			q := fmt.Sprintf(`DELETE FROM %s WHERE CAST(id AS TEXT) = ? AND deleted_at IS NOT NULL`, transactions.QuoteIdent(step.TableName))
			res, err := tx.ExecContext(ctx, q, step.RecordID)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			if n > 0 {
				purgedByTable[step.TableName] += int(n)
				totalPurged += int(n)
			}
		}
		return s.audit.RecordTableAuditTx(tx, meta.Name, strings.Join(cleanIDs, ","), "CASCADE_PURGE", sess.UserID, nil, map[string]any{
			"totalPurged":   totalPurged,
			"purgedByTable": purgedByTable,
		}, nil)
	})
	if err != nil {
		return models.RecycleBinActionResult{}, fmt.Errorf("cascade purge records: %w", err)
	}

	return models.RecycleBinActionResult{
		Action:         "purge_cascade",
		TableName:      meta.Name,
		ProcessedCount: totalPurged,
		Message:        fmt.Sprintf("Permanently purged %d record(s) including soft-deleted children from %s.", totalPurged, meta.Name),
	}, nil
}

// RestoreBatch restores a mixed-table selection grouped cleanly by table.
func (s *Service) RestoreBatch(items []models.RecycleBinItemRef, includeParents bool) (models.RecycleBinBatchResult, error) {
	if _, err := s.security.RequirePermission(security.PermRecycleBinRestore); err != nil {
		return models.RecycleBinBatchResult{}, err
	}
	grouped, orderedTables, total := groupItemRefs(items)
	if total == 0 {
		return models.RecycleBinBatchResult{}, errors.New("at least one item is required")
	}

	// Process root tables first so parent restores inside the same batch unblock child restores cleanly.
	slices.SortFunc(orderedTables, func(a, b string) int {
		return compareTableOrder(a, b, false)
	})

	outcomes := make([]models.RecycleBinBatchItemOutcome, 0, len(orderedTables))
	processedTotal := 0
	blockedTotal := 0
	for _, tbl := range orderedTables {
		ids := grouped[tbl]
		var res models.RecycleBinActionResult
		var err error
		if includeParents {
			res, err = s.RestoreWithParents(tbl, ids)
		} else {
			res, err = s.RestoreDeletedRecords(tbl, ids)
		}
		if err != nil {
			return models.RecycleBinBatchResult{}, err
		}
		if res.Blocked {
			blockedTotal += len(ids)
		} else {
			processedTotal += res.ProcessedCount
		}
		outcomes = append(outcomes, models.RecycleBinBatchItemOutcome{
			TableName:      tbl,
			RecordIDs:      ids,
			ProcessedCount: res.ProcessedCount,
			Blocked:        res.Blocked,
			ErrorCode:      res.ErrorCode,
			Message:        res.Message,
			MissingParents: res.MissingParents,
			Conflicts:      res.Conflicts,
		})
	}

	return models.RecycleBinBatchResult{
		Action:         "restore_batch",
		RequestedCount: total,
		ProcessedCount: processedTotal,
		BlockedCount:   blockedTotal,
		Message:        fmt.Sprintf("Batch restore finished: %d restored, %d blocked across %d table(s).", processedTotal, blockedTotal, len(orderedTables)),
		Outcomes:       outcomes,
	}, nil
}

// PurgeBatch permanently deletes a mixed-table selection grouped cleanly by table (leaf-first).
func (s *Service) PurgeBatch(items []models.RecycleBinItemRef, cascadeChildren bool) (models.RecycleBinBatchResult, error) {
	if _, err := s.security.RequirePermission(security.PermRecycleBinPurge); err != nil {
		return models.RecycleBinBatchResult{}, err
	}
	grouped, orderedTables, total := groupItemRefs(items)
	if total == 0 {
		return models.RecycleBinBatchResult{}, errors.New("at least one item is required")
	}

	// Process leaf tables first so child purges inside the same batch unblock parent purges.
	slices.SortFunc(orderedTables, func(a, b string) int {
		return compareTableOrder(a, b, true)
	})

	outcomes := make([]models.RecycleBinBatchItemOutcome, 0, len(orderedTables))
	processedTotal := 0
	blockedTotal := 0
	for _, tbl := range orderedTables {
		ids := grouped[tbl]
		var res models.RecycleBinActionResult
		var err error
		if cascadeChildren {
			res, err = s.PurgeWithDeletedChildren(tbl, ids)
		} else {
			res, err = s.PermanentlyDeleteRecords(tbl, ids)
		}
		if err != nil {
			return models.RecycleBinBatchResult{}, err
		}
		if res.Blocked {
			blockedTotal += len(ids)
		} else {
			processedTotal += res.ProcessedCount
		}
		outcomes = append(outcomes, models.RecycleBinBatchItemOutcome{
			TableName:      tbl,
			RecordIDs:      ids,
			ProcessedCount: res.ProcessedCount,
			Blocked:        res.Blocked,
			ErrorCode:      res.ErrorCode,
			Message:        res.Message,
			Dependencies:   res.Dependencies,
		})
	}

	return models.RecycleBinBatchResult{
		Action:         "purge_batch",
		RequestedCount: total,
		ProcessedCount: processedTotal,
		BlockedCount:   blockedTotal,
		Message:        fmt.Sprintf("Batch purge finished: %d permanently deleted, %d blocked across %d table(s).", processedTotal, blockedTotal, len(orderedTables)),
		Outcomes:       outcomes,
	}, nil
}

// PurgeExpiredRecords purges soft-deleted rows older than retentionDays (reading app_settings when <=0).
func (s *Service) PurgeExpiredRecords(retentionDays int) (models.RecycleBinActionResult, error) {
	ctx := context.Background()
	sess, err := s.security.RequirePermission(security.PermRecycleBinPurge)
	if err != nil {
		return models.RecycleBinActionResult{}, err
	}
	if s.restoreCtrl != nil {
		if err := s.restoreCtrl.RequireIdle(); err != nil {
			return models.RecycleBinActionResult{}, err
		}
	}
	return s.purgeExpiredInternal(ctx, retentionDays, sess.UserID)
}

// RetentionRunner adapts *Service for internal background scheduler execution without exposing an unauthenticated Wails IPC method.
type RetentionRunner struct {
	svc *Service
}

// NewRetentionRunner creates a scheduler-facing retention cleanup adapter.
func NewRetentionRunner(svc *Service) *RetentionRunner {
	return &RetentionRunner{svc: svc}
}

// RunScheduledRetentionPurge executes automatic retention cleanup when enabled and due (>=24h since last purge).
func (r *RetentionRunner) RunScheduledRetentionPurge(ctx context.Context) error {
	if r == nil || r.svc == nil || r.svc.db == nil {
		return nil
	}
	if r.svc.restoreCtrl != nil && r.svc.restoreCtrl.IsRestoring() {
		return nil
	}
	policy := r.svc.loadRetentionPolicy()
	if !policy.AutoPurgeEnabled {
		return nil
	}
	if policy.LastPurgeAt != "" {
		if lastTS, ok := parseTimestamp(policy.LastPurgeAt); ok {
			if time.Since(lastTS) < 24*time.Hour {
				return nil
			}
		}
	}
	_, err := r.svc.purgeExpiredInternal(ctx, policy.RetentionDays, "scheduler")
	return err
}

func (s *Service) purgeExpiredInternal(ctx context.Context, retentionDays int, actorID string) (models.RecycleBinActionResult, error) {
	if retentionDays <= 0 {
		retentionDays = s.loadRetentionPolicy().RetentionDays
	}

	cutoff := time.Now().UTC().AddDate(0, 0, -retentionDays).Format("2006-01-02 15:04:05")
	totalPurged := 0
	expiredCandidates := 0
	purgedByTable := make(map[string]int)

	// Collect total expired candidates across all tables on the first pass for accurate SkippedCount.
	for _, tbl := range leafFirstPurgeOrder {
		var c int
		q := fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE deleted_at IS NOT NULL AND datetime(deleted_at) < datetime(?)`, transactions.QuoteIdent(tbl))
		if err := s.db.QueryRowContext(ctx, q, cutoff).Scan(&c); err != nil {
			return models.RecycleBinActionResult{}, err
		}
		expiredCandidates += c
	}

	// Multi-pass leaf-first loop: purging child rows in an earlier pass unblocks expired parents in the next pass.
	for {
		passPurged := 0
		for _, tbl := range leafFirstPurgeOrder {
			meta := tableRegistry[tbl]
			rows, err := s.db.QueryContext(
				ctx,
				fmt.Sprintf(`SELECT CAST(id AS TEXT) FROM %s WHERE deleted_at IS NOT NULL AND datetime(deleted_at) < datetime(?)`, transactions.QuoteIdent(tbl)),
				cutoff,
			)
			if err != nil {
				return models.RecycleBinActionResult{}, err
			}
			var candidates []string
			for rows.Next() {
				var id string
				if scanErr := rows.Scan(&id); scanErr == nil {
					candidates = append(candidates, id)
				}
			}
			_ = rows.Close()

			for _, id := range candidates {
				deps, err := s.scanDependencies(ctx, meta, []string{id})
				if err != nil || len(deps) > 0 {
					continue
				}
				res, err := s.db.ExecContext(ctx, fmt.Sprintf(`DELETE FROM %s WHERE CAST(id AS TEXT) = ? AND deleted_at IS NOT NULL`, transactions.QuoteIdent(tbl)), id)
				if err == nil {
					n, _ := res.RowsAffected()
					if n > 0 {
						purgedByTable[tbl] += int(n)
						totalPurged += int(n)
						passPurged += int(n)
					}
				}
			}
		}
		if passPurged == 0 {
			break
		}
	}

	skipped := max(0, expiredCandidates-totalPurged)
	nowStr := time.Now().UTC().Format(time.RFC3339)
	_ = transactions.WithinTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := upsertAppSettingTx(ctx, tx, settingLastPurgeAt, nowStr); err != nil {
			return err
		}
		return s.audit.RecordTableAuditTx(tx, "recycle_bin", "retention", "PURGE_EXPIRED", actorID, nil, map[string]any{
			"retentionDays": retentionDays,
			"purged":        totalPurged,
			"skipped":       skipped,
			"purgedByTable": purgedByTable,
		}, nil)
	})

	msg := fmt.Sprintf("Purged %d expired soft-deleted record(s) older than %d days.", totalPurged, retentionDays)
	if skipped > 0 {
		msg = fmt.Sprintf("Purged %d expired record(s) older than %d days (%d skipped due to active/linked dependencies).", totalPurged, retentionDays, skipped)
	}
	return models.RecycleBinActionResult{
		Action:         "purge_expired",
		ProcessedCount: totalPurged,
		SkippedCount:   skipped,
		Message:        msg,
	}, nil
}

// GetRecycleBinHistory returns recent restore, purge, and retention cleanup audit entries.
func (s *Service) GetRecycleBinHistory(limit int) ([]models.RecycleBinAuditEntry, error) {
	if _, err := s.security.RequirePermission(security.PermRecycleBinView); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}

	rows, err := s.db.Query(`
		SELECT id, COALESCE(table_name, ''), COALESCE(row_id, ''), COALESCE(action, ''), COALESCE(user_id, ''), COALESCE(after_json, ''), COALESCE(created_at, '')
		FROM audit_logs
		WHERE UPPER(action) IN ('RESTORE', 'CASCADE_RESTORE', 'PURGE', 'CASCADE_PURGE', 'PURGE_EXPIRED')
		   OR (table_name = 'app_settings' AND row_id = ?)
		ORDER BY id DESC
		LIMIT ?
	`, settingRetentionDays, limit)
	if err != nil {
		return nil, fmt.Errorf("query recycle bin history: %w", err)
	}
	defer rows.Close()

	entries := make([]models.RecycleBinAuditEntry, 0)
	for rows.Next() {
		var e models.RecycleBinAuditEntry
		if err := rows.Scan(&e.ID, &e.TableName, &e.RowID, &e.Action, &e.UserID, &e.AfterJSON, &e.CreatedAt); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

func (s *Service) collectPerTableCounts() (map[string]int64, int64, error) {
	perTable := make(map[string]int64, len(canonicalTables))
	var sumDeleted int64
	for _, tbl := range canonicalTables {
		var c int64
		if err := s.db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE deleted_at IS NOT NULL`, transactions.QuoteIdent(tbl))).Scan(&c); err != nil {
			return nil, 0, err
		}
		perTable[tbl] = c
		sumDeleted += c
	}
	return perTable, sumDeleted, nil
}

func (s *Service) buildUnionSelect(tables []string, includeEmpty bool) string {
	_ = includeEmpty
	parts := make([]string, 0, len(tables))
	for _, tbl := range tables {
		meta := tableRegistry[tbl]
		qTbl := transactions.QuoteIdent(tbl)
		parts = append(parts, fmt.Sprintf(
			`SELECT '%s' AS tbl, CAST(id AS TEXT) AS rec_id, (%s) AS label, (%s) AS summary, COALESCE(deleted_at, '') AS deleted_at, COALESCE(deleted_by, '') AS deleted_by FROM %s WHERE deleted_at IS NOT NULL`,
			tbl, meta.LabelExpr, meta.Summary, qTbl,
		))
	}
	return strings.Join(parts, " UNION ALL ")
}

func (s *Service) loadRetentionPolicy() models.RecycleBinRetentionPolicy {
	policy := models.RecycleBinRetentionPolicy{
		RetentionDays:    DefaultRetentionDays,
		AutoPurgeEnabled: false,
	}
	if s.db == nil {
		return policy
	}

	var rawDays string
	if err := s.db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, settingRetentionDays).Scan(&rawDays); err == nil {
		if parsed, pErr := strconv.Atoi(strings.TrimSpace(rawDays)); pErr == nil && parsed > 0 {
			policy.RetentionDays = parsed
		}
	} else {
		// Fallback to legacy app_metadata seed if present
		var metaDays string
		if mErr := s.db.QueryRow(`SELECT value FROM app_metadata WHERE key = ?`, settingRetentionDays).Scan(&metaDays); mErr == nil {
			if parsed, pErr := strconv.Atoi(strings.TrimSpace(metaDays)); pErr == nil && parsed > 0 {
				policy.RetentionDays = parsed
			}
		}
	}

	var rawAuto string
	if err := s.db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, settingAutoPurgeEnabled).Scan(&rawAuto); err == nil {
		policy.AutoPurgeEnabled = strings.EqualFold(strings.TrimSpace(rawAuto), "true") || strings.TrimSpace(rawAuto) == "1"
	}

	var lastPurge string
	if err := s.db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, settingLastPurgeAt).Scan(&lastPurge); err == nil {
		policy.LastPurgeAt = strings.TrimSpace(lastPurge)
	}
	return policy
}

func upsertAppSettingTx(ctx context.Context, tx *sql.Tx, key, value string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO app_settings (key, value, updated_at)
		VALUES (?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP
	`, key, value)
	return err
}

func (s *Service) loadRecordFields(tableName, recordID string) ([]models.RecycleBinField, map[string]any, error) {
	rows, err := s.db.Query(fmt.Sprintf(`SELECT * FROM %s WHERE CAST(id AS TEXT) = ?`, transactions.QuoteIdent(tableName)), recordID)
	if err != nil {
		return nil, nil, fmt.Errorf("inspect record fields: %w", err)
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, nil, err
	}
	if !rows.Next() {
		return nil, nil, fmt.Errorf("record %s not found in %s", recordID, tableName)
	}

	dest := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range dest {
		ptrs[i] = &dest[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return nil, nil, err
	}

	fields := make([]models.RecycleBinField, 0, len(cols))
	rawMap := make(map[string]any, len(cols))
	for i, col := range cols {
		val := dest[i]
		if val == nil {
			fields = append(fields, models.RecycleBinField{Name: col, Value: "", IsNull: true})
			rawMap[col] = nil
			continue
		}
		var formatted string
		switch v := val.(type) {
		case []byte:
			formatted = string(v)
		default:
			formatted = fmt.Sprintf("%v", v)
		}
		fields = append(fields, models.RecycleBinField{Name: col, Value: formatted, IsNull: false})
		rawMap[col] = formatted
	}
	return fields, rawMap, nil
}

func (s *Service) inspectParentChain(ctx context.Context, tableName, recordID string) ([]models.RecycleBinParentNode, bool, bool, error) {
	var nodes []models.RecycleBinParentNode
	anyHardMissing := false
	anySoftDeleted := false
	visited := map[string]bool{tableName + ":" + recordID: true}

	type queueItem struct {
		table string
		id    string
		depth int
	}
	queue := []queueItem{{table: tableName, id: recordID, depth: 1}}

	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]

		meta, ok := tableRegistry[curr.table]
		if !ok {
			continue
		}
		for _, p := range meta.Parents {
			q := fmt.Sprintf(`SELECT COALESCE(CAST(%s AS TEXT), '') FROM %s WHERE CAST(id AS TEXT) = ?`,
				transactions.QuoteIdent(p.FKColumn), transactions.QuoteIdent(meta.Name))
			var parentID string
			if err := s.db.QueryRowContext(ctx, q, curr.id).Scan(&parentID); err != nil || strings.TrimSpace(parentID) == "" {
				continue
			}

			pMeta, pOK := tableRegistry[p.ParentTable]
			labelExpr := "CAST(id AS TEXT)"
			if pOK {
				labelExpr = pMeta.LabelExpr
			}
			var label string
			var deletedAt sql.NullString
			pQ := fmt.Sprintf(`SELECT (%s), deleted_at FROM %s WHERE CAST(id AS TEXT) = ?`, labelExpr, transactions.QuoteIdent(p.ParentTable))
			status := "active"
			if err := s.db.QueryRowContext(ctx, pQ, parentID).Scan(&label, &deletedAt); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					status = "missing"
					anyHardMissing = true
				} else {
					return nil, false, false, err
				}
			} else if deletedAt.Valid {
				status = "soft_deleted"
				anySoftDeleted = true
			}

			nodes = append(nodes, models.RecycleBinParentNode{
				TableName:  p.ParentTable,
				RecordID:   parentID,
				ForeignKey: p.FKColumn,
				ChildTable: curr.table,
				Label:      label,
				Status:     status,
				Depth:      curr.depth,
			})

			key := p.ParentTable + ":" + parentID
			if status != "missing" && !visited[key] {
				visited[key] = true
				queue = append(queue, queueItem{table: p.ParentTable, id: parentID, depth: curr.depth + 1})
			}
		}
	}

	return nodes, anyHardMissing, anySoftDeleted, nil
}

type restorePlanStep struct {
	TableName string
	RecordID  string
	Depth     int
}

func (s *Service) collectRestoreChain(ctx context.Context, tableName string, recordIDs []string) ([]restorePlanStep, map[string]map[string]struct{}, error) {
	hardMissing := make(map[string]map[string]struct{})
	seen := make(map[string]int) // key -> max depth seen
	var walk func(tbl, id string, depth int) error

	walk = func(tbl, id string, depth int) error {
		key := tbl + ":" + id
		if prevDepth, ok := seen[key]; ok && prevDepth >= depth {
			return nil
		}
		seen[key] = depth

		meta, ok := tableRegistry[tbl]
		if !ok {
			return nil
		}
		for _, p := range meta.Parents {
			q := fmt.Sprintf(`SELECT COALESCE(CAST(%s AS TEXT), '') FROM %s WHERE CAST(id AS TEXT) = ?`,
				transactions.QuoteIdent(p.FKColumn), transactions.QuoteIdent(meta.Name))
			var parentID string
			if err := s.db.QueryRowContext(ctx, q, id).Scan(&parentID); err != nil || strings.TrimSpace(parentID) == "" {
				continue
			}

			var deletedAt sql.NullString
			pQ := fmt.Sprintf(`SELECT deleted_at FROM %s WHERE CAST(id AS TEXT) = ?`, transactions.QuoteIdent(p.ParentTable))
			err := s.db.QueryRowContext(ctx, pQ, parentID).Scan(&deletedAt)
			if errors.Is(err, sql.ErrNoRows) {
				if hardMissing[p.ParentTable] == nil {
					hardMissing[p.ParentTable] = make(map[string]struct{})
				}
				hardMissing[p.ParentTable][parentID] = struct{}{}
				continue
			}
			if err != nil {
				return err
			}
			if deletedAt.Valid {
				if err := walk(p.ParentTable, parentID, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}

	for _, id := range recordIDs {
		if err := walk(tableName, id, 0); err != nil {
			return nil, nil, err
		}
	}

	steps := make([]restorePlanStep, 0, len(seen))
	for k, depth := range seen {
		parts := strings.SplitN(k, ":", 2)
		steps = append(steps, restorePlanStep{TableName: parts[0], RecordID: parts[1], Depth: depth})
	}
	// Highest depth (root ancestors) first, target records (depth 0) last.
	slices.SortFunc(steps, func(a, b restorePlanStep) int {
		if a.Depth != b.Depth {
			return b.Depth - a.Depth
		}
		if a.TableName != b.TableName {
			return strings.Compare(a.TableName, b.TableName)
		}
		return strings.Compare(a.RecordID, b.RecordID)
	})
	return steps, hardMissing, nil
}

type purgePlanStep struct {
	TableName string
	RecordID  string
	Depth     int
}

func (s *Service) collectDescendants(ctx context.Context, tableName string, recordIDs []string) ([]purgePlanStep, []models.DependencyCount, error) {
	seen := make(map[string]int)
	blockerMap := make(map[string]*models.DependencyCount)

	var walk func(tbl, id string, depth int) error
	walk = func(tbl, id string, depth int) error {
		key := tbl + ":" + id
		if prevDepth, ok := seen[key]; ok && prevDepth >= depth {
			return nil
		}
		seen[key] = depth

		meta, ok := tableRegistry[tbl]
		if !ok {
			return nil
		}
		for _, child := range meta.Children {
			hasDeleted, err := s.tableHasDeletedAt(ctx, child.ChildTable)
			if err != nil {
				return err
			}
			rows, err := s.db.QueryContext(
				ctx,
				fmt.Sprintf(`SELECT CAST(id AS TEXT) FROM %s WHERE CAST(%s AS TEXT) = ?`, transactions.QuoteIdent(child.ChildTable), transactions.QuoteIdent(child.FKColumn)),
				id,
			)
			if err != nil {
				return fmt.Errorf("traverse children in %s: %w", child.ChildTable, err)
			}
			var childIDs []string
			for rows.Next() {
				var cid string
				if scanErr := rows.Scan(&cid); scanErr == nil {
					childIDs = append(childIDs, cid)
				}
			}
			_ = rows.Close()

			for _, cid := range childIDs {
				if !hasDeleted {
					addBlocker(blockerMap, child.ChildTable, child.FKColumn, true)
					continue
				}
				var deletedAt sql.NullString
				err := s.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT deleted_at FROM %s WHERE CAST(id AS TEXT) = ?`, transactions.QuoteIdent(child.ChildTable)), cid).Scan(&deletedAt)
				if err != nil {
					return err
				}
				if !deletedAt.Valid {
					addBlocker(blockerMap, child.ChildTable, child.FKColumn, true)
					continue
				}
				if err := walk(child.ChildTable, cid, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}

	for _, id := range recordIDs {
		if err := walk(tableName, id, 0); err != nil {
			return nil, nil, err
		}
	}

	if len(blockerMap) > 0 {
		blockers := make([]models.DependencyCount, 0, len(blockerMap))
		for _, b := range blockerMap {
			blockers = append(blockers, *b)
		}
		slices.SortFunc(blockers, func(a, b models.DependencyCount) int {
			return strings.Compare(a.ChildTable+"."+a.ForeignKey, b.ChildTable+"."+b.ForeignKey)
		})
		return nil, blockers, nil
	}

	steps := make([]purgePlanStep, 0, len(seen))
	for k, depth := range seen {
		parts := strings.SplitN(k, ":", 2)
		steps = append(steps, purgePlanStep{TableName: parts[0], RecordID: parts[1], Depth: depth})
	}
	// Deepest leaf descendants first, target records (depth 0) last.
	slices.SortFunc(steps, func(a, b purgePlanStep) int {
		if a.Depth != b.Depth {
			return b.Depth - a.Depth
		}
		if a.TableName != b.TableName {
			return strings.Compare(a.TableName, b.TableName)
		}
		return strings.Compare(a.RecordID, b.RecordID)
	})
	return steps, nil, nil
}

func addBlocker(m map[string]*models.DependencyCount, childTable, fk string, active bool) {
	key := childTable + "." + fk
	entry, exists := m[key]
	if !exists {
		entry = &models.DependencyCount{ChildTable: childTable, ForeignKey: fk}
		m[key] = entry
	}
	entry.TotalCount++
	if active {
		entry.ActiveCount++
	}
}

func (s *Service) scanChildRefs(ctx context.Context, meta tableMeta, recordID string, limit int) ([]models.RecycleBinChildRef, error) {
	if len(meta.Children) == 0 {
		return nil, nil
	}
	refs := make([]models.RecycleBinChildRef, 0)
	for _, child := range meta.Children {
		if len(refs) >= limit {
			break
		}
		hasDeleted, err := s.tableHasDeletedAt(ctx, child.ChildTable)
		if err != nil {
			return nil, err
		}
		labelExpr := "CAST(id AS TEXT)"
		if cMeta, ok := tableRegistry[child.ChildTable]; ok {
			labelExpr = cMeta.LabelExpr
		}
		deletedExpr := "0"
		if hasDeleted {
			deletedExpr = "CASE WHEN deleted_at IS NOT NULL THEN 1 ELSE 0 END"
		}
		q := fmt.Sprintf(
			`SELECT CAST(id AS TEXT), (%s), (%s) FROM %s WHERE CAST(%s AS TEXT) = ? LIMIT ?`,
			labelExpr, deletedExpr, transactions.QuoteIdent(child.ChildTable), transactions.QuoteIdent(child.FKColumn),
		)
		rows, err := s.db.QueryContext(ctx, q, recordID, limit-len(refs))
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var cid, lbl string
			var isDel int
			if scanErr := rows.Scan(&cid, &lbl, &isDel); scanErr == nil {
				refs = append(refs, models.RecycleBinChildRef{
					TableName:     child.ChildTable,
					RecordID:      cid,
					ForeignKey:    child.FKColumn,
					Label:         lbl,
					IsSoftDeleted: isDel == 1,
				})
			}
		}
		_ = rows.Close()
	}
	return refs, nil
}

func (s *Service) detectRestoreConflictsForTarget(ctx context.Context, tableName, recordID string) ([]models.RecycleBinConflict, error) {
	var conflicts []models.RecycleBinConflict
	switch tableName {
	case "suppliers":
		var name string
		if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(supplier_name, '') FROM suppliers WHERE id = ?`, recordID).Scan(&name); err == nil && strings.TrimSpace(name) != "" {
			var cid string
			if err := s.db.QueryRowContext(ctx, `SELECT id FROM suppliers WHERE LOWER(TRIM(supplier_name)) = LOWER(TRIM(?)) AND id != ? AND deleted_at IS NULL LIMIT 1`, name, recordID).Scan(&cid); err == nil {
				conflicts = append(conflicts, models.RecycleBinConflict{
					TableName: tableName, RecordID: recordID, Constraint: "supplier_name", ConflictingID: cid, ConflictingSummary: name,
				})
			}
		}
	case "items":
		var pn string
		if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(part_number, '') FROM items WHERE id = ?`, recordID).Scan(&pn); err == nil && strings.TrimSpace(pn) != "" {
			var cid string
			if err := s.db.QueryRowContext(ctx, `SELECT id FROM items WHERE LOWER(TRIM(part_number)) = LOWER(TRIM(?)) AND id != ? AND deleted_at IS NULL LIMIT 1`, pn, recordID).Scan(&cid); err == nil {
				conflicts = append(conflicts, models.RecycleBinConflict{
					TableName: tableName, RecordID: recordID, Constraint: "part_number", ConflictingID: cid, ConflictingSummary: pn,
				})
			}
		}
	case "shipments":
		var supID, invNo, boeID string
		if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(supplier_id, ''), COALESCE(invoice_number, ''), COALESCE(boe_id, '') FROM shipments WHERE id = ?`, recordID).Scan(&supID, &invNo, &boeID); err == nil {
			if strings.TrimSpace(invNo) != "" {
				var cid string
				if err := s.db.QueryRowContext(ctx, `SELECT id FROM shipments WHERE supplier_id = ? AND LOWER(TRIM(invoice_number)) = LOWER(TRIM(?)) AND id != ? AND deleted_at IS NULL LIMIT 1`, supID, invNo, recordID).Scan(&cid); err == nil {
					conflicts = append(conflicts, models.RecycleBinConflict{
						TableName: tableName, RecordID: recordID, Constraint: "supplier_id + invoice_number", ConflictingID: cid, ConflictingSummary: invNo,
					})
				}
			}
			if strings.TrimSpace(boeID) != "" {
				var cid, cInv string
				if err := s.db.QueryRowContext(ctx, `SELECT id, COALESCE(invoice_number, '') FROM shipments WHERE boe_id = ? AND id != ? AND deleted_at IS NULL LIMIT 1`, boeID, recordID).Scan(&cid, &cInv); err == nil {
					conflicts = append(conflicts, models.RecycleBinConflict{
						TableName: tableName, RecordID: recordID, Constraint: "boe_id", ConflictingID: cid, ConflictingSummary: fmt.Sprintf("Shipment %s already linked to BOE %s", cInv, boeID),
					})
				}
			}
		}
	case "boe_details":
		var beNo, beDate string
		if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(be_number, ''), COALESCE(be_date, '') FROM boe_details WHERE id = ?`, recordID).Scan(&beNo, &beDate); err == nil && strings.TrimSpace(beNo) != "" {
			var cid string
			if err := s.db.QueryRowContext(ctx, `SELECT id FROM boe_details WHERE be_number = ? AND be_date = ? AND id != ? AND deleted_at IS NULL LIMIT 1`, beNo, beDate, recordID).Scan(&cid); err == nil {
				conflicts = append(conflicts, models.RecycleBinConflict{
					TableName: tableName, RecordID: recordID, Constraint: "be_number + be_date", ConflictingID: cid, ConflictingSummary: fmt.Sprintf("%s (%s)", beNo, beDate),
				})
			}
		}
	case "boe_calculations":
		var shipID string
		if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(shipment_id, '') FROM boe_calculations WHERE id = ?`, recordID).Scan(&shipID); err == nil && strings.TrimSpace(shipID) != "" {
			var cid, cInv string
			if err := s.db.QueryRowContext(ctx, `SELECT id, COALESCE(invoice_number, '') FROM boe_calculations WHERE shipment_id = ? AND id != ? AND deleted_at IS NULL LIMIT 1`, shipID, recordID).Scan(&cid, &cInv); err == nil {
				conflicts = append(conflicts, models.RecycleBinConflict{
					TableName: tableName, RecordID: recordID, Constraint: "shipment_id", ConflictingID: cid, ConflictingSummary: fmt.Sprintf("Shipment %s (%s) already has an active BOE calculation", shipID, cInv),
				})
			}
		}
	case "expense_invoices":
		var spID, invNo string
		if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(service_provider_id, ''), COALESCE(invoice_no, '') FROM expense_invoices WHERE id = ?`, recordID).Scan(&spID, &invNo); err == nil && strings.TrimSpace(invNo) != "" {
			var cid string
			if err := s.db.QueryRowContext(ctx, `SELECT id FROM expense_invoices WHERE service_provider_id = ? AND invoice_no = ? AND id != ? AND deleted_at IS NULL LIMIT 1`, spID, invNo, recordID).Scan(&cid); err == nil {
				conflicts = append(conflicts, models.RecycleBinConflict{
					TableName: tableName, RecordID: recordID, Constraint: "service_provider_id + invoice_no", ConflictingID: cid, ConflictingSummary: invNo,
				})
			}
		}
	case "expenses":
		var einvID, etID string
		if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(expense_invoice_id, ''), COALESCE(expense_type_id, '') FROM expenses WHERE id = ?`, recordID).Scan(&einvID, &etID); err == nil && strings.TrimSpace(einvID) != "" {
			var cid string
			if err := s.db.QueryRowContext(ctx, `SELECT id FROM expenses WHERE expense_invoice_id = ? AND expense_type_id = ? AND id != ? AND deleted_at IS NULL LIMIT 1`, einvID, etID, recordID).Scan(&cid); err == nil {
				conflicts = append(conflicts, models.RecycleBinConflict{
					TableName: tableName, RecordID: recordID, Constraint: "expense_invoice_id + expense_type_id", ConflictingID: cid, ConflictingSummary: fmt.Sprintf("%s / %s", einvID, etID),
				})
			}
		}
	case "service_providers":
		var name, gstin string
		if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(name, ''), COALESCE(gstin, '') FROM service_providers WHERE id = ?`, recordID).Scan(&name, &gstin); err == nil {
			if strings.TrimSpace(gstin) != "" {
				var cid string
				if err := s.db.QueryRowContext(ctx, `SELECT id FROM service_providers WHERE gstin = ? AND id != ? AND deleted_at IS NULL LIMIT 1`, gstin, recordID).Scan(&cid); err == nil {
					conflicts = append(conflicts, models.RecycleBinConflict{
						TableName: tableName, RecordID: recordID, Constraint: "gstin", ConflictingID: cid, ConflictingSummary: gstin,
					})
				}
			}
		}
	case "expense_types":
		var name string
		if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(name, '') FROM expense_types WHERE id = ?`, recordID).Scan(&name); err == nil && strings.TrimSpace(name) != "" {
			var cid string
			if err := s.db.QueryRowContext(ctx, `SELECT id FROM expense_types WHERE name = ? AND id != ? AND deleted_at IS NULL LIMIT 1`, name, recordID).Scan(&cid); err == nil {
				conflicts = append(conflicts, models.RecycleBinConflict{
					TableName: tableName, RecordID: recordID, Constraint: "name", ConflictingID: cid, ConflictingSummary: name,
				})
			}
		}
	}
	return conflicts, nil
}

func (s *Service) tableHasDeletedAt(ctx context.Context, tableName string) (bool, error) {
	var count int
	err := s.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM pragma_table_info(%s) WHERE name = 'deleted_at'`, transactions.QuoteIdent(tableName))).Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func (s *Service) scanDependencies(ctx context.Context, meta tableMeta, ids []string) ([]models.DependencyCount, error) {
	if len(meta.Children) == 0 || len(ids) == 0 {
		return nil, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids))
	for _, id := range ids {
		args = append(args, id)
	}

	var out []models.DependencyCount
	for _, child := range meta.Children {
		hasDeleted, err := s.tableHasDeletedAt(ctx, child.ChildTable)
		if err != nil {
			return nil, err
		}

		var totalCnt, activeCnt int64
		totalSQL := fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE CAST(%s AS TEXT) IN (%s)`,
			transactions.QuoteIdent(child.ChildTable), transactions.QuoteIdent(child.FKColumn), placeholders)
		if err := s.db.QueryRowContext(ctx, totalSQL, args...).Scan(&totalCnt); err != nil {
			return nil, fmt.Errorf("scan dependencies on %s: %w", child.ChildTable, err)
		}
		if hasDeleted {
			activeSQL := fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE deleted_at IS NULL AND CAST(%s AS TEXT) IN (%s)`,
				transactions.QuoteIdent(child.ChildTable), transactions.QuoteIdent(child.FKColumn), placeholders)
			_ = s.db.QueryRowContext(ctx, activeSQL, args...).Scan(&activeCnt)
		} else {
			activeCnt = totalCnt
		}

		if totalCnt > 0 {
			out = append(out, models.DependencyCount{
				ChildTable:  child.ChildTable,
				ForeignKey:  child.FKColumn,
				ActiveCount: activeCnt,
				TotalCount:  totalCnt,
			})
		}
	}
	return out, nil
}

func buildMissingParentGroups(missingMap map[string]map[string]struct{}) []models.MissingParentGroup {
	groups := make([]models.MissingParentGroup, 0, len(missingMap))
	for pTbl, idSet := range missingMap {
		ids := make([]string, 0, len(idSet))
		for pid := range idSet {
			ids = append(ids, pid)
		}
		slices.Sort(ids)
		groups = append(groups, models.MissingParentGroup{TableName: pTbl, ParentIDs: ids})
	}
	slices.SortFunc(groups, func(a, b models.MissingParentGroup) int {
		return strings.Compare(a.TableName, b.TableName)
	})
	return groups
}

func groupItemRefs(items []models.RecycleBinItemRef) (map[string][]string, []string, int) {
	grouped := make(map[string][]string)
	seen := make(map[string]struct{})
	total := 0
	for _, it := range items {
		tbl := strings.TrimSpace(it.TableName)
		id := strings.TrimSpace(it.RecordID)
		if tbl == "" || id == "" {
			continue
		}
		k := tbl + ":" + id
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		grouped[tbl] = append(grouped[tbl], id)
		total++
	}
	tables := make([]string, 0, len(grouped))
	for tbl := range grouped {
		tables = append(tables, tbl)
	}
	return grouped, tables, total
}

func compareTableOrder(a, b string, leafFirst bool) int {
	idxA := slices.Index(leafFirstPurgeOrder, a)
	idxB := slices.Index(leafFirstPurgeOrder, b)
	if idxA == idxB {
		return strings.Compare(a, b)
	}
	if leafFirst {
		return idxA - idxB
	}
	return idxB - idxA
}

func resolveOrderClause(sortBy string) string {
	switch strings.ToLower(strings.TrimSpace(sortBy)) {
	case "deleted_at_asc":
		return `ORDER BY datetime(deleted_at) ASC, deleted_at ASC, tbl ASC`
	case "table_asc":
		return `ORDER BY tbl ASC, datetime(deleted_at) DESC`
	case "label_asc":
		return `ORDER BY LOWER(label) ASC, tbl ASC`
	default:
		return `ORDER BY datetime(deleted_at) DESC, deleted_at DESC, tbl ASC`
	}
}

func parseTimestamp(raw string) (time.Time, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, trimmed); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func computeAgeAndExpiry(deletedAt string, retentionDays int, now time.Time) (int, bool) {
	ts, ok := parseTimestamp(deletedAt)
	if !ok {
		return 0, false
	}
	age := int(now.Sub(ts).Hours() / 24)
	if age < 0 {
		age = 0
	}
	expired := ts.Before(now.AddDate(0, 0, -retentionDays))
	return age, expired
}

func cleanNonEmpty(ids []string) []string {
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, raw := range ids {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}
