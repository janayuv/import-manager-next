package expenses

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/janayuv/import-manager-next/backend/database/transactions"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

const (
	checklistStatusRecorded = "RECORDED"
	checklistStatusMissing  = "MISSING"
	checklistStatusWaived   = "WAIVED"
	batchQueryChunkSize     = 500
)

type standardRuleSpec struct {
	CargoCategory   string
	Incoterm        string
	ExpenseTypeName string
	SortOrder       int
}

var standardExpenseConditionSpecs = []standardRuleSpec{
	// LCL base charges
	{CargoCategory: "LCL", Incoterm: "*", ExpenseTypeName: "Clearing & Forwarding LCL", SortOrder: 10},
	{CargoCategory: "LCL", Incoterm: "*", ExpenseTypeName: "LCL Charges", SortOrder: 20},
	{CargoCategory: "LCL", Incoterm: "*", ExpenseTypeName: "Transport Charges-LCL", SortOrder: 30},
	{CargoCategory: "LCL", Incoterm: "*", ExpenseTypeName: "Warehouse Charges-LCL", SortOrder: 40},
	// FCL base charges
	{CargoCategory: "FCL", Incoterm: "*", ExpenseTypeName: "CFS Charges-FCL", SortOrder: 10},
	{CargoCategory: "FCL", Incoterm: "*", ExpenseTypeName: "Clearing & Forwarding FCL", SortOrder: 20},
	{CargoCategory: "FCL", Incoterm: "*", ExpenseTypeName: "Transport Charges-FCL", SortOrder: 30},
	{CargoCategory: "FCL", Incoterm: "*", ExpenseTypeName: "Warehouse Charges-FCL", SortOrder: 40},
	// AIR base charges
	{CargoCategory: "AIR", Incoterm: "*", ExpenseTypeName: "Clearing&Forwarding-Air", SortOrder: 10},
	{CargoCategory: "AIR", Incoterm: "*", ExpenseTypeName: "Transport Charges-Air", SortOrder: 20},
	{CargoCategory: "AIR", Incoterm: "*", ExpenseTypeName: "Warehouse Charges-Air", SortOrder: 30},
	// Importer-paid freight (EXW, FOB, FCA)
	{CargoCategory: "LCL", Incoterm: "EXW", ExpenseTypeName: "Freight & Transport - Import SEA", SortOrder: 50},
	{CargoCategory: "LCL", Incoterm: "FOB", ExpenseTypeName: "Freight & Transport - Import SEA", SortOrder: 50},
	{CargoCategory: "LCL", Incoterm: "FCA", ExpenseTypeName: "Freight & Transport - Import SEA", SortOrder: 50},
	{CargoCategory: "FCL", Incoterm: "EXW", ExpenseTypeName: "Freight & Transport - Import SEA", SortOrder: 50},
	{CargoCategory: "FCL", Incoterm: "FOB", ExpenseTypeName: "Freight & Transport - Import SEA", SortOrder: 50},
	{CargoCategory: "FCL", Incoterm: "FCA", ExpenseTypeName: "Freight & Transport - Import SEA", SortOrder: 50},
	{CargoCategory: "AIR", Incoterm: "EXW", ExpenseTypeName: "Freight & Transport - Import Air", SortOrder: 50},
	{CargoCategory: "AIR", Incoterm: "FOB", ExpenseTypeName: "Freight & Transport - Import Air", SortOrder: 50},
	{CargoCategory: "AIR", Incoterm: "FCA", ExpenseTypeName: "Freight & Transport - Import Air", SortOrder: 50},
}

// DeriveCargoCategory returns "LCL", "FCL", "AIR", or "" (unknown) from shipment mode and type.
func DeriveCargoCategory(mode, shipmentType string) string {
	m := strings.ToUpper(strings.TrimSpace(mode))
	t := strings.ToUpper(strings.TrimSpace(shipmentType))

	if strings.Contains(t, "LCL") || strings.Contains(m, "LCL") {
		return "LCL"
	}
	if strings.Contains(t, "FCL") || strings.Contains(m, "FCL") {
		return "FCL"
	}
	if m == "AIR" || m == "COURIER" ||
		t == "AIR CARGO" || t == "COURIER" ||
		strings.Contains(m, "DHL") || strings.Contains(t, "DHL") {
		return "AIR"
	}
	return ""
}

// NormalizeIncoterm returns the first whitespace-delimited token in uppercase (e.g. "CIF Chennai" -> "CIF").
func NormalizeIncoterm(incoterm string) string {
	fields := strings.Fields(strings.ToUpper(strings.TrimSpace(incoterm)))
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

// --- Condition Rules CRUD ---

const conditionRuleSelectSQL = `
	SELECT r.id, r.cargo_category, UPPER(TRIM(r.incoterm)), r.expense_type_id,
	       COALESCE(et.name, ''),
	       CASE WHEN et.id IS NOT NULL AND et.deleted_at IS NULL AND COALESCE(et.is_active, 1) = 1 THEN 1 ELSE 0 END,
	       COALESCE(sp.id, ''), COALESCE(sp.name, ''),
	       r.is_required, r.sort_order, r.is_active, COALESCE(r.remarks, ''),
	       COALESCE(r.created_at, ''), COALESCE(r.updated_at, '')
	FROM expense_condition_rules r
	LEFT JOIN expense_types et ON et.id = r.expense_type_id
	LEFT JOIN service_providers sp ON sp.id = r.default_service_provider_id AND sp.deleted_at IS NULL
`

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func scanConditionRule(scanner interface {
	Scan(dest ...any) error
}) (models.ExpenseConditionRule, error) {
	var r models.ExpenseConditionRule
	var etActiveInt, isReqInt, isActInt int
	if err := scanner.Scan(
		&r.ID, &r.CargoCategory, &r.Incoterm, &r.ExpenseTypeID,
		&r.ExpenseTypeName, &etActiveInt,
		&r.DefaultServiceProviderID, &r.DefaultServiceProviderName,
		&isReqInt, &r.SortOrder, &isActInt, &r.Remarks,
		&r.CreatedAt, &r.UpdatedAt,
	); err != nil {
		return models.ExpenseConditionRule{}, err
	}
	r.ExpenseTypeActive = etActiveInt != 0
	r.IsRequired = isReqInt != 0
	r.IsActive = isActInt != 0
	return r, nil
}

// ListExpenseConditionRules returns all non-deleted expense condition rules ordered by category, sortOrder, and type name.
func (s *Service) ListExpenseConditionRules() ([]models.ExpenseConditionRule, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(conditionRuleSelectSQL + `
		WHERE r.deleted_at IS NULL
		ORDER BY CASE r.cargo_category
			WHEN 'LCL' THEN 1
			WHEN 'FCL' THEN 2
			WHEN 'AIR' THEN 3
			ELSE 4
		END, r.sort_order ASC, LOWER(COALESCE(et.name, '')) ASC, r.incoterm ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []models.ExpenseConditionRule{}
	for rows.Next() {
		r, err := scanConditionRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Service) getExpenseConditionRuleByID(id string) (models.ExpenseConditionRule, error) {
	return scanConditionRule(s.db.QueryRow(conditionRuleSelectSQL+` WHERE r.id = ? AND r.deleted_at IS NULL`, id))
}

func normalizeAndValidateConditionRuleInput(tx *sql.Tx, in models.ExpenseConditionRuleInput) (cargoCat, incoterm, etID string, spArg any, cleanSPID string, remarks string, err error) {
	cargoCat = strings.ToUpper(strings.TrimSpace(in.CargoCategory))
	switch cargoCat {
	case "*", "AIR", "FCL", "LCL":
	default:
		return "", "", "", nil, "", "", fmt.Errorf("invalid cargoCategory %q (expected *, AIR, FCL, or LCL)", in.CargoCategory)
	}

	incoterm = NormalizeIncoterm(in.Incoterm)
	if incoterm == "" {
		return "", "", "", nil, "", "", errors.New("incoterm is required (use '*' for all incoterms)")
	}

	if in.SortOrder < 0 {
		return "", "", "", nil, "", "", errors.New("sortOrder cannot be negative")
	}

	etID = strings.TrimSpace(in.ExpenseTypeID)
	if etID == "" {
		return "", "", "", nil, "", "", errors.New("expenseTypeId is required")
	}
	var etCount int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM expense_types WHERE id = ? AND deleted_at IS NULL`, etID).Scan(&etCount); err != nil {
		return "", "", "", nil, "", "", err
	}
	if etCount == 0 {
		return "", "", "", nil, "", "", fmt.Errorf("expense type %q not found", etID)
	}

	cleanSPID = strings.TrimSpace(in.DefaultServiceProviderID)
	if cleanSPID != "" {
		var spCount int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM service_providers WHERE id = ? AND deleted_at IS NULL`, cleanSPID).Scan(&spCount); err != nil {
			return "", "", "", nil, "", "", err
		}
		if spCount == 0 {
			return "", "", "", nil, "", "", fmt.Errorf("service provider %q not found", cleanSPID)
		}
		spArg = cleanSPID
	}

	remarks = strings.TrimSpace(in.Remarks)
	return cargoCat, incoterm, etID, spArg, cleanSPID, remarks, nil
}

// CreateExpenseConditionRule creates and audits a new expense condition rule.
func (s *Service) CreateExpenseConditionRule(in models.ExpenseConditionRuleInput) (models.ExpenseConditionRule, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.ExpenseConditionRule{}, err
	}

	id := "ECR-" + strings.ToUpper(uuid.NewString()[:8])
	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		cargoCat, incoterm, etID, spArg, cleanSPID, remarks, err := normalizeAndValidateConditionRuleInput(tx, in)
		if err != nil {
			return err
		}
		now := time.Now().UTC().Format(time.RFC3339)
		if _, err := tx.Exec(`
			INSERT INTO expense_condition_rules (
				id, cargo_category, incoterm, expense_type_id, default_service_provider_id,
				is_required, sort_order, is_active, remarks, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, cargoCat, incoterm, etID, spArg,
			boolToInt(in.IsRequired), in.SortOrder, boolToInt(in.IsActive), remarks, now, now,
		); err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "unique") {
				return fmt.Errorf("expense condition rule already exists for %s / %s", cargoCat, incoterm)
			}
			return err
		}
		auditInput := in
		auditInput.CargoCategory = cargoCat
		auditInput.Incoterm = incoterm
		auditInput.ExpenseTypeID = etID
		auditInput.DefaultServiceProviderID = cleanSPID
		auditInput.Remarks = remarks
		return s.audit.RecordTableAuditTx(tx, "expense_condition_rules", id, "INSERT", sess.UserID, nil, auditInput, nil)
	})
	if err != nil {
		return models.ExpenseConditionRule{}, err
	}
	return s.getExpenseConditionRuleByID(id)
}

// UpdateExpenseConditionRule updates and audits an existing expense condition rule.
func (s *Service) UpdateExpenseConditionRule(id string, in models.ExpenseConditionRuleInput) (models.ExpenseConditionRule, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.ExpenseConditionRule{}, err
	}
	cleanID := strings.TrimSpace(id)
	if cleanID == "" {
		return models.ExpenseConditionRule{}, errors.New("rule id is required")
	}

	beforeRule, err := s.getExpenseConditionRuleByID(cleanID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return models.ExpenseConditionRule{}, fmt.Errorf("expense condition rule %q not found", cleanID)
		}
		return models.ExpenseConditionRule{}, err
	}

	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		cargoCat, incoterm, etID, spArg, cleanSPID, remarks, err := normalizeAndValidateConditionRuleInput(tx, in)
		if err != nil {
			return err
		}
		now := time.Now().UTC().Format(time.RFC3339)
		res, err := tx.Exec(`
			UPDATE expense_condition_rules
			SET cargo_category = ?, incoterm = ?, expense_type_id = ?, default_service_provider_id = ?,
			    is_required = ?, sort_order = ?, is_active = ?, remarks = ?, updated_at = ?
			WHERE id = ? AND deleted_at IS NULL`,
			cargoCat, incoterm, etID, spArg,
			boolToInt(in.IsRequired), in.SortOrder, boolToInt(in.IsActive), remarks, now, cleanID,
		)
		if err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "unique") {
				return fmt.Errorf("expense condition rule already exists for %s / %s", cargoCat, incoterm)
			}
			return err
		}
		if aff, _ := res.RowsAffected(); aff == 0 {
			return fmt.Errorf("expense condition rule %q not found", cleanID)
		}
		auditInput := in
		auditInput.CargoCategory = cargoCat
		auditInput.Incoterm = incoterm
		auditInput.ExpenseTypeID = etID
		auditInput.DefaultServiceProviderID = cleanSPID
		auditInput.Remarks = remarks
		return s.audit.RecordTableAuditTx(tx, "expense_condition_rules", cleanID, "UPDATE", sess.UserID, beforeRule, auditInput, nil)
	})
	if err != nil {
		return models.ExpenseConditionRule{}, err
	}
	return s.getExpenseConditionRuleByID(cleanID)
}

// DeleteExpenseConditionRule soft-deletes an expense condition rule.
func (s *Service) DeleteExpenseConditionRule(id string) error {
	sess, err := s.sec.RequirePermission(security.PermDataDelete)
	if err != nil {
		return err
	}
	cleanID := strings.TrimSpace(id)
	if cleanID == "" {
		return errors.New("rule id is required")
	}
	return transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		now := time.Now().UTC().Format(time.RFC3339)
		res, err := tx.Exec(`
			UPDATE expense_condition_rules
			SET deleted_at = ?, deleted_by = ?, updated_at = ?
			WHERE id = ? AND deleted_at IS NULL`,
			now, sess.Username, now, cleanID,
		)
		if err != nil {
			return err
		}
		if aff, _ := res.RowsAffected(); aff == 0 {
			return fmt.Errorf("expense condition rule %q not found", cleanID)
		}
		return s.audit.RecordTableAuditTx(tx, "expense_condition_rules", cleanID, "DELETE", sess.UserID, nil, nil, nil)
	})
}

// --- Exempt Incoterms ---

type rowQuerier interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

func loadExemptIncoterms(q rowQuerier) ([]string, error) {
	rows, err := q.Query(`SELECT UPPER(TRIM(incoterm)) FROM expense_check_exempt_incoterms ORDER BY UPPER(TRIM(incoterm)) ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []string{}
	for rows.Next() {
		var inc string
		if err := rows.Scan(&inc); err != nil {
			return nil, err
		}
		if inc != "" {
			out = append(out, inc)
		}
	}
	return out, rows.Err()
}

// ListExpenseCheckExemptIncoterms returns the configured no-expense incoterms in sorted uppercase order.
func (s *Service) ListExpenseCheckExemptIncoterms() ([]string, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}
	return loadExemptIncoterms(s.db)
}

// SetExpenseCheckExemptIncoterms replaces the configured no-expense incoterms list atomically.
func (s *Service) SetExpenseCheckExemptIncoterms(incoterms []string) ([]string, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]bool, len(incoterms))
	normalized := make([]string, 0, len(incoterms))
	for _, raw := range incoterms {
		norm := NormalizeIncoterm(raw)
		if norm == "" {
			return nil, errors.New("exempt incoterm cannot be empty or whitespace")
		}
		if norm == "*" {
			return nil, errors.New("wildcard '*' cannot be set as an exempt incoterm")
		}
		if !seen[norm] {
			seen[norm] = true
			normalized = append(normalized, norm)
		}
	}
	sort.Strings(normalized)

	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		before, err := loadExemptIncoterms(tx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM expense_check_exempt_incoterms`); err != nil {
			return err
		}
		for _, inc := range normalized {
			if _, err := tx.Exec(`INSERT INTO expense_check_exempt_incoterms (incoterm, created_by) VALUES (?, ?)`, inc, sess.Username); err != nil {
				return err
			}
		}
		return s.audit.RecordTableAuditTx(tx, "expense_check_exempt_incoterms", "global", "UPDATE", sess.UserID, before, normalized, nil)
	})
	if err != nil {
		return nil, err
	}
	return normalized, nil
}

// --- Standard Preset Preview & Seeding ---

func computeStandardPresetPreview(q rowQuerier) (models.StandardRulesPreview, error) {
	preview := models.StandardRulesPreview{
		ToCreate:            []models.StandardRulePreviewItem{},
		AlreadyPresent:      []models.StandardRulePreviewItem{},
		MissingExpenseTypes: []string{},
	}

	// 1. Load existing non-deleted expense_types keyed by lowercase trimmed name.
	etRows, err := q.Query(`SELECT id, name, COALESCE(is_active, 1) FROM expense_types WHERE deleted_at IS NULL`)
	if err != nil {
		return preview, err
	}
	defer etRows.Close()

	type etMatch struct {
		id       string
		isActive bool
	}
	byName := make(map[string]etMatch)
	for etRows.Next() {
		var id, name string
		var act int
		if err := etRows.Scan(&id, &name, &act); err != nil {
			return preview, err
		}
		key := strings.ToLower(strings.TrimSpace(name))
		existing, ok := byName[key]
		if !ok || (!existing.isActive && act != 0) {
			byName[key] = etMatch{id: id, isActive: act != 0}
		}
	}
	if err := etRows.Err(); err != nil {
		return preview, err
	}

	// 2. Load existing non-deleted condition rules keyed by cargo|incoterm|expenseTypeID.
	ruleRows, err := q.Query(`
		SELECT cargo_category, UPPER(TRIM(incoterm)), expense_type_id
		FROM expense_condition_rules
		WHERE deleted_at IS NULL`)
	if err != nil {
		return preview, err
	}
	defer ruleRows.Close()

	existingRules := make(map[string]bool)
	for ruleRows.Next() {
		var cat, inc, etID string
		if err := ruleRows.Scan(&cat, &inc, &etID); err != nil {
			return preview, err
		}
		existingRules[cat+"|"+inc+"|"+etID] = true
	}
	if err := ruleRows.Err(); err != nil {
		return preview, err
	}

	missingSeen := make(map[string]bool)
	for _, spec := range standardExpenseConditionSpecs {
		key := strings.ToLower(strings.TrimSpace(spec.ExpenseTypeName))
		et, found := byName[key]
		if !found {
			if !missingSeen[spec.ExpenseTypeName] {
				missingSeen[spec.ExpenseTypeName] = true
				preview.MissingExpenseTypes = append(preview.MissingExpenseTypes, spec.ExpenseTypeName)
			}
			continue
		}
		item := models.StandardRulePreviewItem{
			CargoCategory:   spec.CargoCategory,
			Incoterm:        spec.Incoterm,
			ExpenseTypeName: spec.ExpenseTypeName,
			ExpenseTypeID:   et.id,
			IsRequired:      true,
			SortOrder:       spec.SortOrder,
		}
		if existingRules[spec.CargoCategory+"|"+spec.Incoterm+"|"+et.id] {
			preview.AlreadyPresent = append(preview.AlreadyPresent, item)
		} else {
			preview.ToCreate = append(preview.ToCreate, item)
		}
	}

	return preview, nil
}

// PreviewStandardExpenseConditionRules returns which standard rules would be created, skipped, or lack matching expense types.
func (s *Service) PreviewStandardExpenseConditionRules() (models.StandardRulesPreview, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return models.StandardRulesPreview{}, err
	}
	return computeStandardPresetPreview(s.db)
}

// SeedStandardExpenseConditionRules inserts missing standard rules linked to existing expense_types without creating new expense types.
func (s *Service) SeedStandardExpenseConditionRules() (models.StandardRulesSeedResult, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.StandardRulesSeedResult{}, err
	}

	result := models.StandardRulesSeedResult{
		CreatedRules:        []models.ExpenseConditionRule{},
		MissingExpenseTypes: []string{},
	}
	var createdIDs []string

	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		preview, err := computeStandardPresetPreview(tx)
		if err != nil {
			return err
		}
		result.SkippedCount = len(preview.AlreadyPresent)
		result.MissingExpenseTypes = preview.MissingExpenseTypes

		now := time.Now().UTC().Format(time.RFC3339)
		for _, item := range preview.ToCreate {
			id := "ECR-" + strings.ToUpper(uuid.NewString()[:8])
			if _, err := tx.Exec(`
				INSERT INTO expense_condition_rules (
					id, cargo_category, incoterm, expense_type_id, default_service_provider_id,
					is_required, sort_order, is_active, remarks, created_at, updated_at
				) VALUES (?, ?, ?, ?, NULL, 1, ?, 1, 'Standard preset', ?, ?)`,
				id, item.CargoCategory, item.Incoterm, item.ExpenseTypeID, item.SortOrder, now, now,
			); err != nil {
				return err
			}
			if err := s.audit.RecordTableAuditTx(tx, "expense_condition_rules", id, "INSERT", sess.UserID, nil, item, nil); err != nil {
				return err
			}
			createdIDs = append(createdIDs, id)
		}
		result.CreatedCount = len(createdIDs)
		return nil
	})
	if err != nil {
		return models.StandardRulesSeedResult{}, err
	}

	for _, id := range createdIDs {
		rule, err := s.getExpenseConditionRuleByID(id)
		if err != nil {
			return models.StandardRulesSeedResult{}, err
		}
		result.CreatedRules = append(result.CreatedRules, rule)
	}
	return result, nil
}

// --- Checklist Engine & Waivers ---

type activeConditionRule struct {
	ID                         string
	CargoCategory              string
	Incoterm                   string
	ExpenseTypeID              string
	ExpenseTypeName            string
	DefaultServiceProviderID   string
	DefaultServiceProviderName string
	IsRequired                 bool
	SortOrder                  int
}

type recordedExpenseStat struct {
	invoiceCount int
	totalPaise   int64
}

type activeWaiver struct {
	reason   string
	waivedBy string
	waivedAt string
}

func loadActiveRulesAndExemptIncoterms(q rowQuerier) ([]activeConditionRule, map[string]bool, error) {
	rows, err := q.Query(`
		SELECT 'RULE' AS kind, r.id, r.cargo_category, UPPER(TRIM(r.incoterm)), r.expense_type_id,
		       COALESCE(et.name, ''), COALESCE(sp.id, ''), COALESCE(sp.name, ''),
		       r.is_required, r.sort_order
		FROM expense_condition_rules r
		JOIN expense_types et ON et.id = r.expense_type_id AND et.deleted_at IS NULL AND COALESCE(et.is_active, 1) = 1
		LEFT JOIN service_providers sp ON sp.id = r.default_service_provider_id AND sp.deleted_at IS NULL
		WHERE r.deleted_at IS NULL AND r.is_active = 1
		UNION ALL
		SELECT 'EXEMPT' AS kind, '', '', UPPER(TRIM(incoterm)), '', '', '', '', 0, 0
		FROM expense_check_exempt_incoterms`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var rules []activeConditionRule
	exempt := make(map[string]bool)
	for rows.Next() {
		var kind string
		var r activeConditionRule
		var isReqInt int
		if err := rows.Scan(
			&kind, &r.ID, &r.CargoCategory, &r.Incoterm, &r.ExpenseTypeID,
			&r.ExpenseTypeName, &r.DefaultServiceProviderID, &r.DefaultServiceProviderName,
			&isReqInt, &r.SortOrder,
		); err != nil {
			return nil, nil, err
		}
		if kind == "EXEMPT" {
			if r.Incoterm != "" {
				exempt[r.Incoterm] = true
			}
			continue
		}
		r.IsRequired = isReqInt != 0
		rules = append(rules, r)
	}
	return rules, exempt, rows.Err()
}

func evaluateChecklist(
	shipmentID, mode, cargoCategory, incoterm string,
	rules []activeConditionRule,
	exempt map[string]bool,
	recorded map[string]recordedExpenseStat,
	waivers map[string]activeWaiver,
) models.ShipmentExpenseChecklist {
	chk := models.ShipmentExpenseChecklist{
		ShipmentID:           shipmentID,
		CargoCategory:        cargoCategory,
		Incoterm:             incoterm,
		CriteriaWarnings:     []string{},
		Items:                []models.ShipmentExpenseChecklistItem{},
		MissingRequiredNames: []string{},
		IsComplete:           true,
	}

	if incoterm != "" && incoterm != "*" && exempt[incoterm] {
		chk.ExemptReason = fmt.Sprintf("%s — no expenses expected", incoterm)
		return chk
	}

	if cargoCategory == "" && strings.Contains(strings.ToUpper(strings.TrimSpace(mode)), "SEA") {
		chk.CriteriaWarnings = append(chk.CriteriaWarnings, "Shipment Type (LCL/FCL) not set — expected expenses can't be checked")
		chk.IsComplete = false
		return chk
	}

	type mergedCandidate struct {
		winner    activeConditionRule
		wildcards int
		required  bool
	}
	merged := make(map[string]*mergedCandidate)

	for _, r := range rules {
		catMatch := r.CargoCategory == "*" || (cargoCategory != "" && cargoCategory != "*" && r.CargoCategory == cargoCategory)
		incMatch := r.Incoterm == "*" || (incoterm != "" && incoterm != "*" && r.Incoterm == incoterm)
		if !catMatch || !incMatch {
			continue
		}

		wildcards := 0
		if r.CargoCategory == "*" {
			wildcards++
		}
		if r.Incoterm == "*" {
			wildcards++
		}

		cand, exists := merged[r.ExpenseTypeID]
		if !exists {
			merged[r.ExpenseTypeID] = &mergedCandidate{
				winner:    r,
				wildcards: wildcards,
				required:  r.IsRequired,
			}
			continue
		}
		if r.IsRequired {
			cand.required = true
		}
		if wildcards < cand.wildcards ||
			(wildcards == cand.wildcards && (r.SortOrder < cand.winner.SortOrder || (r.SortOrder == cand.winner.SortOrder && r.ID < cand.winner.ID))) {
			cand.winner = r
			cand.wildcards = wildcards
		}
	}

	items := make([]models.ShipmentExpenseChecklistItem, 0, len(merged))
	for _, cand := range merged {
		w := cand.winner
		item := models.ShipmentExpenseChecklistItem{
			ExpenseTypeID:              w.ExpenseTypeID,
			ExpenseTypeName:            w.ExpenseTypeName,
			IsRequired:                 cand.required,
			SortOrder:                  w.SortOrder,
			DefaultServiceProviderID:   w.DefaultServiceProviderID,
			DefaultServiceProviderName: w.DefaultServiceProviderName,
			Status:                     checklistStatusMissing,
		}
		if stat, ok := recorded[w.ExpenseTypeID]; ok {
			item.RecordedInvoiceCount = stat.invoiceCount
			item.RecordedAmountPaise = stat.totalPaise
		}
		if wv, ok := waivers[w.ExpenseTypeID]; ok {
			item.Status = checklistStatusWaived
			item.WaiveReason = wv.reason
			item.WaivedBy = wv.waivedBy
			item.WaivedAt = wv.waivedAt
			chk.WaivedCount++
		} else if item.RecordedInvoiceCount > 0 {
			item.Status = checklistStatusRecorded
			chk.RecordedCount++
		} else {
			item.Status = checklistStatusMissing
			chk.MissingCount++
			if item.IsRequired {
				chk.RequiredMissing++
				chk.MissingRequiredNames = append(chk.MissingRequiredNames, item.ExpenseTypeName)
			}
		}
		items = append(items, item)
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].SortOrder != items[j].SortOrder {
			return items[i].SortOrder < items[j].SortOrder
		}
		li := strings.ToLower(items[i].ExpenseTypeName)
		lj := strings.ToLower(items[j].ExpenseTypeName)
		if li != lj {
			return li < lj
		}
		return items[i].ExpenseTypeID < items[j].ExpenseTypeID
	})

	chk.Items = items
	chk.MissingRequiredNames = collectMissingRequiredNames(items)
	chk.IsComplete = chk.RequiredMissing == 0 && len(chk.CriteriaWarnings) == 0
	return chk
}

func collectMissingRequiredNames(items []models.ShipmentExpenseChecklistItem) []string {
	out := []string{}
	for _, it := range items {
		if it.IsRequired && it.Status == checklistStatusMissing {
			out = append(out, it.ExpenseTypeName)
		}
	}
	return out
}

// PreviewExpenseConditions evaluates active rules and exempt incoterms for a hypothetical cargo category and incoterm.
func (s *Service) PreviewExpenseConditions(cargoCategory, incoterm string) (models.ShipmentExpenseChecklist, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return models.ShipmentExpenseChecklist{}, err
	}

	cat := strings.ToUpper(strings.TrimSpace(cargoCategory))
	switch cat {
	case "", "*", "AIR", "FCL", "LCL":
	default:
		return models.ShipmentExpenseChecklist{}, fmt.Errorf("invalid cargoCategory %q (expected *, AIR, FCL, or LCL)", cargoCategory)
	}

	inc := NormalizeIncoterm(incoterm)
	if inc == "" {
		inc = "*"
	}

	rules, exempt, err := loadActiveRulesAndExemptIncoterms(s.db)
	if err != nil {
		return models.ShipmentExpenseChecklist{}, err
	}

	return evaluateChecklist("", "", cat, inc, rules, exempt, nil, nil), nil
}

// BuildChecklists evaluates expense checklists for a slice of shipments in a constant 3 SQL queries (per chunk of 500 IDs).
func (s *Service) BuildChecklists(shipments []models.Shipment) (map[string]models.ShipmentExpenseChecklist, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}

	out := make(map[string]models.ShipmentExpenseChecklist, len(shipments))
	if len(shipments) == 0 {
		return out, nil
	}

	// Query 1: active rules + exempt incoterms
	rules, exempt, err := loadActiveRulesAndExemptIncoterms(s.db)
	if err != nil {
		return nil, err
	}

	seenIDs := make(map[string]bool, len(shipments))
	targetIDs := make([]string, 0, len(shipments))
	for _, sh := range shipments {
		id := strings.TrimSpace(sh.ID)
		if id != "" && !seenIDs[id] {
			seenIDs[id] = true
			targetIDs = append(targetIDs, id)
		}
	}

	recordedByShipment := make(map[string]map[string]recordedExpenseStat, len(targetIDs))
	waiversByShipment := make(map[string]map[string]activeWaiver, len(targetIDs))

	for start := 0; start < len(targetIDs); start += batchQueryChunkSize {
		end := start + batchQueryChunkSize
		if end > len(targetIDs) {
			end = len(targetIDs)
		}
		chunk := targetIDs[start:end]
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}

		// Query 2: grouped recorded expenses for target shipment IDs
		recRows, err := s.db.Query(fmt.Sprintf(`
			SELECT e.shipment_id, e.expense_type_id,
			       COUNT(DISTINCT e.expense_invoice_id),
			       COALESCE(SUM(COALESCE(NULLIF(e.total_amount_paise,0), CAST(ROUND(COALESCE(e.total_amount, e.amount, 0)*100) AS INTEGER), 0)), 0)
			FROM expenses e
			JOIN expense_invoices ei ON ei.id = e.expense_invoice_id AND ei.deleted_at IS NULL
			WHERE e.shipment_id IN (%s) AND e.deleted_at IS NULL
			GROUP BY e.shipment_id, e.expense_type_id`, placeholders), args...)
		if err != nil {
			return nil, err
		}
		for recRows.Next() {
			var shID, etID string
			var stat recordedExpenseStat
			if err := recRows.Scan(&shID, &etID, &stat.invoiceCount, &stat.totalPaise); err != nil {
				_ = recRows.Close()
				return nil, err
			}
			m := recordedByShipment[shID]
			if m == nil {
				m = make(map[string]recordedExpenseStat)
				recordedByShipment[shID] = m
			}
			m[etID] = stat
		}
		if err := recRows.Err(); err != nil {
			_ = recRows.Close()
			return nil, err
		}
		_ = recRows.Close()

		// Query 3: active waivers for target shipment IDs
		wvRows, err := s.db.Query(fmt.Sprintf(`
			SELECT shipment_id, expense_type_id, reason, waived_by, COALESCE(created_at, '')
			FROM shipment_expense_waivers
			WHERE shipment_id IN (%s) AND deleted_at IS NULL`, placeholders), args...)
		if err != nil {
			return nil, err
		}
		for wvRows.Next() {
			var shID, etID string
			var wv activeWaiver
			if err := wvRows.Scan(&shID, &etID, &wv.reason, &wv.waivedBy, &wv.waivedAt); err != nil {
				_ = wvRows.Close()
				return nil, err
			}
			m := waiversByShipment[shID]
			if m == nil {
				m = make(map[string]activeWaiver)
				waiversByShipment[shID] = m
			}
			m[etID] = wv
		}
		if err := wvRows.Err(); err != nil {
			_ = wvRows.Close()
			return nil, err
		}
		_ = wvRows.Close()
	}

	for _, sh := range shipments {
		cat := DeriveCargoCategory(sh.ShipmentMode, sh.ShipmentType)
		inc := NormalizeIncoterm(sh.Incoterm)
		out[sh.ID] = evaluateChecklist(
			sh.ID, sh.ShipmentMode, cat, inc,
			rules, exempt,
			recordedByShipment[sh.ID], waiversByShipment[sh.ID],
		)
	}
	return out, nil
}

// GetShipmentExpenseChecklist computes the expected-vs-recorded/waived checklist for a single shipment.
func (s *Service) GetShipmentExpenseChecklist(shipmentID string) (models.ShipmentExpenseChecklist, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return models.ShipmentExpenseChecklist{}, err
	}
	cleanID := strings.TrimSpace(shipmentID)
	if cleanID == "" {
		return models.ShipmentExpenseChecklist{}, errors.New("shipmentId is required")
	}

	var sh models.Shipment
	err := s.db.QueryRow(`
		SELECT id, COALESCE(incoterm, ''), COALESCE(shipment_mode, ''), COALESCE(shipment_type, '')
		FROM shipments
		WHERE id = ? AND deleted_at IS NULL`, cleanID,
	).Scan(&sh.ID, &sh.Incoterm, &sh.ShipmentMode, &sh.ShipmentType)
	if errors.Is(err, sql.ErrNoRows) {
		return models.ShipmentExpenseChecklist{}, fmt.Errorf("shipment %q not found", cleanID)
	}
	if err != nil {
		return models.ShipmentExpenseChecklist{}, err
	}

	all, err := s.BuildChecklists([]models.Shipment{sh})
	if err != nil {
		return models.ShipmentExpenseChecklist{}, err
	}
	return all[sh.ID], nil
}

func ensureMutableShipmentForWaiver(tx *sql.Tx, shipmentID, action string) error {
	var isFrozen bool
	err := tx.QueryRow(`SELECT COALESCE(is_frozen, 0) FROM shipments WHERE id = ? AND deleted_at IS NULL`, shipmentID).Scan(&isFrozen)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("shipment %q not found", shipmentID)
	}
	if err != nil {
		return err
	}
	if isFrozen {
		return fmt.Errorf("shipment %q is frozen and cannot %s expenses", shipmentID, action)
	}
	return nil
}

// WaiveShipmentExpense marks a shipment's expected expense type as waived with a mandatory reason.
func (s *Service) WaiveShipmentExpense(shipmentID, expenseTypeID, reason string) (models.ShipmentExpenseChecklist, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.ShipmentExpenseChecklist{}, err
	}
	cleanShipID := strings.TrimSpace(shipmentID)
	cleanTypeID := strings.TrimSpace(expenseTypeID)
	cleanReason := strings.TrimSpace(reason)
	if cleanShipID == "" {
		return models.ShipmentExpenseChecklist{}, errors.New("shipmentId is required")
	}
	if cleanTypeID == "" {
		return models.ShipmentExpenseChecklist{}, errors.New("expenseTypeId is required")
	}
	if cleanReason == "" {
		return models.ShipmentExpenseChecklist{}, errors.New("waive reason is required")
	}

	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		if err := ensureMutableShipmentForWaiver(tx, cleanShipID, "waive"); err != nil {
			return err
		}
		var etCount int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM expense_types WHERE id = ? AND deleted_at IS NULL`, cleanTypeID).Scan(&etCount); err != nil {
			return err
		}
		if etCount == 0 {
			return fmt.Errorf("expense type %q not found", cleanTypeID)
		}

		var existingID, existingReason string
		err := tx.QueryRow(`
			SELECT id, reason
			FROM shipment_expense_waivers
			WHERE shipment_id = ? AND expense_type_id = ? AND deleted_at IS NULL`,
			cleanShipID, cleanTypeID,
		).Scan(&existingID, &existingReason)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		if existingID != "" {
			if _, err := tx.Exec(`
				UPDATE shipment_expense_waivers
				SET reason = ?, waived_by = ?
				WHERE id = ? AND deleted_at IS NULL`,
				cleanReason, sess.Username, existingID,
			); err != nil {
				return err
			}
			return s.audit.RecordTableAuditTx(tx, "shipment_expense_waivers", existingID, "UPDATE", sess.UserID,
				map[string]string{"shipmentId": cleanShipID, "expenseTypeId": cleanTypeID, "reason": existingReason},
				map[string]string{"shipmentId": cleanShipID, "expenseTypeId": cleanTypeID, "reason": cleanReason},
				nil,
			)
		}

		id := "SEW-" + strings.ToUpper(uuid.NewString()[:8])
		now := time.Now().UTC().Format(time.RFC3339)
		if _, err := tx.Exec(`
			INSERT INTO shipment_expense_waivers (id, shipment_id, expense_type_id, reason, waived_by, created_at)
			VALUES (?, ?, ?, ?, ?, ?)`,
			id, cleanShipID, cleanTypeID, cleanReason, sess.Username, now,
		); err != nil {
			return err
		}
		return s.audit.RecordTableAuditTx(tx, "shipment_expense_waivers", id, "INSERT", sess.UserID, nil,
			map[string]string{"shipmentId": cleanShipID, "expenseTypeId": cleanTypeID, "reason": cleanReason},
			nil,
		)
	})
	if err != nil {
		return models.ShipmentExpenseChecklist{}, err
	}
	return s.GetShipmentExpenseChecklist(cleanShipID)
}

// UnwaiveShipmentExpense removes an active expense waiver for a mutable shipment.
func (s *Service) UnwaiveShipmentExpense(shipmentID, expenseTypeID string) (models.ShipmentExpenseChecklist, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.ShipmentExpenseChecklist{}, err
	}
	cleanShipID := strings.TrimSpace(shipmentID)
	cleanTypeID := strings.TrimSpace(expenseTypeID)
	if cleanShipID == "" {
		return models.ShipmentExpenseChecklist{}, errors.New("shipmentId is required")
	}
	if cleanTypeID == "" {
		return models.ShipmentExpenseChecklist{}, errors.New("expenseTypeId is required")
	}

	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		if err := ensureMutableShipmentForWaiver(tx, cleanShipID, "unwaive"); err != nil {
			return err
		}

		var waiverID, prevReason string
		err := tx.QueryRow(`
			SELECT id, reason
			FROM shipment_expense_waivers
			WHERE shipment_id = ? AND expense_type_id = ? AND deleted_at IS NULL`,
			cleanShipID, cleanTypeID,
		).Scan(&waiverID, &prevReason)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("active waiver for shipment %q and expense type %q not found", cleanShipID, cleanTypeID)
		}
		if err != nil {
			return err
		}

		now := time.Now().UTC().Format(time.RFC3339)
		res, err := tx.Exec(`
			UPDATE shipment_expense_waivers
			SET deleted_at = ?, deleted_by = ?
			WHERE id = ? AND deleted_at IS NULL`,
			now, sess.Username, waiverID,
		)
		if err != nil {
			return err
		}
		if aff, _ := res.RowsAffected(); aff == 0 {
			return fmt.Errorf("active waiver for shipment %q and expense type %q not found", cleanShipID, cleanTypeID)
		}
		return s.audit.RecordTableAuditTx(tx, "shipment_expense_waivers", waiverID, "DELETE", sess.UserID,
			map[string]string{"shipmentId": cleanShipID, "expenseTypeId": cleanTypeID, "reason": prevReason},
			nil, nil,
		)
	})
	if err != nil {
		return models.ShipmentExpenseChecklist{}, err
	}
	return s.GetShipmentExpenseChecklist(cleanShipID)
}
