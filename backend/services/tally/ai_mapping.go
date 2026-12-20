package tally

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/janayuv/import-manager-next/backend/database/transactions"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/ai"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

const (
	mappingKindSupplier        = "SUPPLIER"
	mappingKindCategory        = "CATEGORY"
	mappingKindServiceProvider = "SERVICE_PROVIDER"
	mappingKindExpenseType     = "EXPENSE_TYPE"

	maxAIMappingBatchSize     = 40
	maxAIMappingLedgerCatalog = 120
)

var reMappingNonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

var mappingStopWords = map[string]bool{
	"pvt": true, "private": true, "ltd": true, "limited": true,
	"inc": true, "corp": true, "corporation": true, "llc": true,
	"llp": true, "co": true, "company": true, "the": true, "and": true,
	"of": true, "india": true, "m": true, "s": true, "ms": true,
}

type unmappedTallyEntity struct {
	MappingKind      string
	SourceEntityID   string
	SourceEntityName string
	ShipmentMode     string
}

func normalizeMappingName(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if lower == "" {
		return ""
	}
	cleaned := reMappingNonAlnum.ReplaceAllString(lower, " ")
	tokens := strings.Fields(cleaned)
	kept := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		if mappingStopWords[tok] {
			continue
		}
		kept = append(kept, tok)
	}
	if len(kept) == 0 {
		return strings.Join(tokens, " ")
	}
	return strings.Join(kept, " ")
}

func mappingTokenSet(raw string) map[string]bool {
	out := make(map[string]bool)
	for _, tok := range strings.Fields(normalizeMappingName(raw)) {
		out[tok] = true
	}
	return out
}

func jaccardTokenScore(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for k := range a {
		if b[k] {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union <= 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

func ledgerGroupMatchesKind(parentGroup, mappingKind string) bool {
	g := strings.ToLower(strings.TrimSpace(parentGroup))
	switch mappingKind {
	case mappingKindSupplier, mappingKindServiceProvider:
		return strings.Contains(g, "creditor") || strings.Contains(g, "payable") || strings.Contains(g, "supplier")
	case mappingKindCategory:
		return strings.Contains(g, "purchase") || strings.Contains(g, "direct expense")
	case mappingKindExpenseType:
		return strings.Contains(g, "expense") || strings.Contains(g, "purchase")
	default:
		return false
	}
}

func loadCachedLedgerLookup(db *sql.DB) ([]models.TallyLedger, map[string]models.TallyLedger, []string, error) {
	rows, err := db.Query(`SELECT name, COALESCE(parent_group, ''), COALESCE(is_billwise_on, 0), COALESCE(synced_at, '') FROM tally_ledger_cache ORDER BY name ASC`)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("load tally_ledger_cache: %w", err)
	}
	defer rows.Close()

	var all []models.TallyLedger
	byLower := make(map[string]models.TallyLedger)
	var tdsLedgers []string
	for rows.Next() {
		var l models.TallyLedger
		var bw int
		if scanErr := rows.Scan(&l.Name, &l.ParentGroup, &bw, &l.SyncedAt); scanErr != nil {
			return nil, nil, nil, scanErr
		}
		l.IsBillwiseOn = bw == 1
		all = append(all, l)
		byLower[strings.ToLower(strings.TrimSpace(l.Name))] = l
		if strings.Contains(strings.ToLower(l.Name), "tds") &&
			(strings.Contains(strings.ToLower(l.ParentGroup), "duties") || strings.Contains(strings.ToLower(l.ParentGroup), "tax") || strings.Contains(strings.ToLower(l.ParentGroup), "liabilit")) {
			tdsLedgers = append(tdsLedgers, l.Name)
		}
	}
	return all, byLower, tdsLedgers, rows.Err()
}

func pickDefaultTDSLedger(entityName string, tdsLedgers []string, settingsDefault string, byLower map[string]models.TallyLedger) string {
	lowerName := strings.ToLower(entityName)
	for _, tl := range tdsLedgers {
		lt := strings.ToLower(tl)
		if (strings.Contains(lowerName, "consult") || strings.Contains(lowerName, "professional") || strings.Contains(lowerName, "audit")) &&
			(strings.Contains(lt, "194j") || strings.Contains(lt, "professional")) {
			return tl
		}
		if (strings.Contains(lowerName, "transport") || strings.Contains(lowerName, "freight") || strings.Contains(lowerName, "logistics") || strings.Contains(lowerName, "cha") || strings.Contains(lowerName, "clearing")) &&
			(strings.Contains(lt, "194c") || strings.Contains(lt, "contract")) {
			return tl
		}
	}
	if def := strings.TrimSpace(settingsDefault); def != "" {
		if l, ok := byLower[strings.ToLower(def)]; ok {
			return l.Name
		}
	}
	if len(tdsLedgers) > 0 {
		return tdsLedgers[0]
	}
	return ""
}

func loadUnmappedEntities(db *sql.DB, mappingKind string) ([]unmappedTallyEntity, error) {
	want := strings.ToUpper(strings.TrimSpace(mappingKind))
	if want == "" {
		want = "ALL"
	}
	var out []unmappedTallyEntity

	if want == "ALL" || want == mappingKindSupplier {
		rows, err := db.Query(`
			SELECT s.id, s.supplier_name
			FROM suppliers s
			LEFT JOIN tally_supplier_mappings m ON m.supplier_id = s.id
			WHERE s.deleted_at IS NULL AND COALESCE(s.is_active, 1) = 1
			  AND (m.id IS NULL OR TRIM(COALESCE(m.tally_ledger_name, '')) = '')
			ORDER BY s.supplier_name ASC`)
		if err != nil {
			return nil, fmt.Errorf("load unmapped suppliers: %w", err)
		}
		for rows.Next() {
			var id, name string
			if err := rows.Scan(&id, &name); err == nil && strings.TrimSpace(name) != "" {
				out = append(out, unmappedTallyEntity{
					MappingKind:      mappingKindSupplier,
					SourceEntityID:   id,
					SourceEntityName: strings.TrimSpace(name),
				})
			}
		}
		_ = rows.Close()
	}

	if want == "ALL" || want == mappingKindCategory {
		rows, err := db.Query(`
			SELECT DISTINCT TRIM(sh.goods_category) AS cat
			FROM shipments sh
			LEFT JOIN tally_category_mappings m ON m.goods_category = TRIM(sh.goods_category) COLLATE NOCASE
			WHERE sh.deleted_at IS NULL AND TRIM(COALESCE(sh.goods_category, '')) != ''
			  AND (m.id IS NULL OR TRIM(COALESCE(m.tally_purchase_ledger, '')) = '')
			ORDER BY cat ASC`)
		if err != nil {
			return nil, fmt.Errorf("load unmapped categories: %w", err)
		}
		for rows.Next() {
			var cat string
			if err := rows.Scan(&cat); err == nil && strings.TrimSpace(cat) != "" {
				out = append(out, unmappedTallyEntity{
					MappingKind:      mappingKindCategory,
					SourceEntityID:   strings.TrimSpace(cat),
					SourceEntityName: strings.TrimSpace(cat),
				})
			}
		}
		_ = rows.Close()
	}

	if want == "ALL" || want == mappingKindServiceProvider {
		rows, err := db.Query(`
			SELECT sp.id, sp.name
			FROM service_providers sp
			LEFT JOIN tally_service_provider_mappings m ON m.service_provider_id = sp.id
			WHERE sp.deleted_at IS NULL
			  AND (m.id IS NULL OR TRIM(COALESCE(m.tally_ledger_name, '')) = '')
			ORDER BY sp.name ASC`)
		if err != nil {
			return nil, fmt.Errorf("load unmapped service providers: %w", err)
		}
		for rows.Next() {
			var id, name string
			if err := rows.Scan(&id, &name); err == nil && strings.TrimSpace(name) != "" {
				out = append(out, unmappedTallyEntity{
					MappingKind:      mappingKindServiceProvider,
					SourceEntityID:   id,
					SourceEntityName: strings.TrimSpace(name),
				})
			}
		}
		_ = rows.Close()
	}

	if want == "ALL" || want == mappingKindExpenseType {
		rows, err := db.Query(`
			SELECT et.id, et.name
			FROM expense_types et
			LEFT JOIN tally_expense_type_mappings m ON m.expense_type_id = et.id AND COALESCE(m.shipment_mode, '') = ''
			WHERE et.deleted_at IS NULL AND COALESCE(et.is_active, 1) = 1
			  AND (m.id IS NULL OR TRIM(COALESCE(m.tally_expense_ledger, '')) = '')
			ORDER BY et.name ASC`)
		if err != nil {
			return nil, fmt.Errorf("load unmapped expense types: %w", err)
		}
		for rows.Next() {
			var id, name string
			if err := rows.Scan(&id, &name); err == nil && strings.TrimSpace(name) != "" {
				out = append(out, unmappedTallyEntity{
					MappingKind:      mappingKindExpenseType,
					SourceEntityID:   id,
					SourceEntityName: strings.TrimSpace(name),
					ShipmentMode:     "",
				})
			}
		}
		_ = rows.Close()
	}

	return out, nil
}

func deterministicLedgerMatch(
	entity unmappedTallyEntity,
	ledgers []models.TallyLedger,
	tdsLedgers []string,
	settings models.TallySettings,
	byLower map[string]models.TallyLedger,
) (models.TallyAIMappingSuggestion, bool) {
	entNorm := normalizeMappingName(entity.SourceEntityName)
	entTokens := mappingTokenSet(entity.SourceEntityName)
	if entNorm == "" {
		return models.TallyAIMappingSuggestion{}, false
	}

	var bestLedger models.TallyLedger
	bestScore := 0.0
	bestExact := false

	for _, l := range ledgers {
		lNorm := normalizeMappingName(l.Name)
		if lNorm == "" {
			continue
		}
		groupPreferred := ledgerGroupMatchesKind(l.ParentGroup, entity.MappingKind)
		if entNorm == lNorm {
			score := 0.94
			if groupPreferred {
				score = 0.98
			}
			if score > bestScore {
				bestScore = score
				bestLedger = l
				bestExact = true
			}
			continue
		}
		j := jaccardTokenScore(entTokens, mappingTokenSet(l.Name))
		if j < 0.75 {
			continue
		}
		score := 0.80 + (j-0.75)*0.4
		if groupPreferred {
			score += 0.05
		}
		if score > 0.92 {
			score = 0.92
		}
		if score > bestScore {
			bestScore = score
			bestLedger = l
			bestExact = false
		}
	}

	if bestLedger.Name == "" {
		return models.TallyAIMappingSuggestion{}, false
	}

	reason := fmt.Sprintf("High token match to cached Tally ledger %q (%s)", bestLedger.Name, bestLedger.ParentGroup)
	if bestExact {
		reason = fmt.Sprintf("Exact normalized name match to cached Tally ledger %q (%s)", bestLedger.Name, bestLedger.ParentGroup)
	}
	tdsLedger := ""
	narrationLabel := ""
	if entity.MappingKind == mappingKindServiceProvider {
		tdsLedger = pickDefaultTDSLedger(entity.SourceEntityName, tdsLedgers, settings.ExpenseTDSLedger, byLower)
	}
	if entity.MappingKind == mappingKindExpenseType {
		narrationLabel = entity.SourceEntityName
	}

	return models.TallyAIMappingSuggestion{
		ID:                      "tam_" + uuid.NewString(),
		MappingKind:             entity.MappingKind,
		SourceEntityID:          entity.SourceEntityID,
		SourceEntityName:        entity.SourceEntityName,
		ShipmentMode:            entity.ShipmentMode,
		SuggestedLedger:         bestLedger.Name,
		SuggestedTDSLedger:      tdsLedger,
		SuggestedNarrationLabel: narrationLabel,
		Confidence:              bestScore,
		Rationale:               reason,
		SourceEngine:            "DETERMINISTIC",
		Status:                  "PENDING",
	}, true
}

type rawAIMappingItem struct {
	MappingKind             string  `json:"mappingKind"`
	SourceEntityID          string  `json:"sourceEntityId"`
	SuggestedLedger         string  `json:"suggestedLedger"`
	SuggestedTDSLedger      string  `json:"suggestedTdsLedger"`
	SuggestedNarrationLabel string  `json:"suggestedNarrationLabel"`
	Confidence              float64 `json:"confidence"`
	Rationale               string  `json:"rationale"`
}

// SuggestUnmappedMappings generates deterministic + AI-assisted ledger mapping suggestions for unmapped entities,
// strictly validating every suggested ledger against tally_ledger_cache before persisting as PENDING suggestions.
func (s *Service) SuggestUnmappedMappings(mappingKind string) ([]models.TallyAIMappingSuggestion, error) {
	s.mu.Lock()
	locked := true
	defer func() {
		if locked {
			s.mu.Unlock()
		}
	}()
	if s.switching {
		return nil, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return nil, err
	}
	db := s.db
	if db == nil {
		return nil, errors.New("database is not initialized")
	}

	ledgers, byLower, tdsLedgers, err := loadCachedLedgerLookup(db)
	if err != nil {
		return nil, err
	}
	if len(ledgers) == 0 {
		return nil, errors.New("Tally ledger cache is empty — run Sync from Tally first before auto-mapping")
	}

	settings, err := loadTallySettings(db)
	if err != nil {
		return nil, err
	}

	unmapped, err := loadUnmappedEntities(db, mappingKind)
	if err != nil {
		return nil, err
	}
	if len(unmapped) == 0 {
		return []models.TallyAIMappingSuggestion{}, nil
	}

	var suggestions []models.TallyAIMappingSuggestion
	var remaining []unmappedTallyEntity

	for _, ent := range unmapped {
		if sug, ok := deterministicLedgerMatch(ent, ledgers, tdsLedgers, settings, byLower); ok {
			suggestions = append(suggestions, sug)
		} else {
			remaining = append(remaining, ent)
		}
	}

	// Step 2: AI semantic fallback for unmatched entities (strictly validated against tally_ledger_cache).
	aiRunner := s.aiRunner
	if len(remaining) > 0 && aiRunner != nil {
		if len(remaining) > maxAIMappingBatchSize {
			remaining = remaining[:maxAIMappingBatchSize]
		}
		catalog := make([]map[string]string, 0, maxAIMappingLedgerCatalog)
		for _, l := range ledgers {
			if len(catalog) >= maxAIMappingLedgerCatalog {
				break
			}
			catalog = append(catalog, map[string]string{"name": l.Name, "group": l.ParentGroup})
		}
		entByKey := make(map[string]unmappedTallyEntity, len(remaining))
		reqEntities := make([]map[string]string, 0, len(remaining))
		for _, ent := range remaining {
			key := ent.MappingKind + "|" + ent.SourceEntityID
			entByKey[key] = ent
			reqEntities = append(reqEntities, map[string]string{
				"mappingKind":      ent.MappingKind,
				"sourceEntityId":   ent.SourceEntityID,
				"sourceEntityName": ent.SourceEntityName,
			})
		}

		payloadMap := map[string]any{
			"unmapped":    reqEntities,
			"ledgers":     catalog,
			"tdsLedgers":  tdsLedgers,
		}
		payloadBytes, _ := json.Marshal(payloadMap)
		sysPrompt := "You match unmapped Import Manager ERP entities to existing Tally Prime ledgers. " +
			"Return ONLY a valid JSON array of objects: [{\"mappingKind\":string,\"sourceEntityId\":string,\"suggestedLedger\":string,\"suggestedTdsLedger\":string,\"suggestedNarrationLabel\":string,\"confidence\":number,\"rationale\":string}]. " +
			"CRITICAL: suggestedLedger and suggestedTdsLedger (if non-empty) MUST be copied verbatim from the provided ledgers/tdsLedgers list. Omit entities with no plausible match. Confidence must be 0.0 to 1.0." +
			ai.UntrustedDataGuardrailInstruction()
		userPrompt := ai.WrapUntrustedData("UNTRUSTED_MAPPING_DATA", string(payloadBytes), 18000)

		// Release s.mu during the slow external LLM call so other Tally screens & pushes never freeze.
		s.mu.Unlock()
		locked = false
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		rawResp, modelUsed, aiErr := aiRunner.CompleteTextForTask(ctx, sess.UserID, "tally_auto_map", ai.TaskClassification, sysPrompt, userPrompt, 2048)
		cancel()
		s.mu.Lock()
		locked = true
		if s.switching || s.db != db {
			return nil, errWaitingForCompanySwitch
		}

		if aiErr == nil && strings.TrimSpace(rawResp) != "" {
			var parsed []rawAIMappingItem
			if uErr := json.Unmarshal([]byte(extractTallyJSONPayload(rawResp)), &parsed); uErr == nil {
				for _, item := range parsed {
					key := strings.ToUpper(strings.TrimSpace(item.MappingKind)) + "|" + strings.TrimSpace(item.SourceEntityID)
					ent, ok := entByKey[key]
					if !ok {
						continue
					}
					cached, exists := byLower[strings.ToLower(strings.TrimSpace(item.SuggestedLedger))]
					if !exists {
						// Reject hallucinated ledger names.
						continue
					}
					tdsCanonical := ""
					if t := strings.TrimSpace(item.SuggestedTDSLedger); t != "" {
						if tc, tExists := byLower[strings.ToLower(t)]; tExists {
							tdsCanonical = tc.Name
						}
					}
					conf := item.Confidence
					if conf < 0 {
						conf = 0
					} else if conf > 1 {
						conf = 1
					}
					suggestions = append(suggestions, models.TallyAIMappingSuggestion{
						ID:                      "tam_" + uuid.NewString(),
						MappingKind:             ent.MappingKind,
						SourceEntityID:          ent.SourceEntityID,
						SourceEntityName:        ent.SourceEntityName,
						ShipmentMode:            ent.ShipmentMode,
						SuggestedLedger:         cached.Name,
						SuggestedTDSLedger:      tdsCanonical,
						SuggestedNarrationLabel: strings.TrimSpace(item.SuggestedNarrationLabel),
						Confidence:              conf,
						Rationale:               strings.TrimSpace(item.Rationale),
						SourceEngine:            "AI",
						Status:                  "PENDING",
						ModelUsed:               modelUsed,
					})
				}
			}
		}
	}

	sort.SliceStable(suggestions, func(i, j int) bool {
		if suggestions[i].Confidence != suggestions[j].Confidence {
			return suggestions[i].Confidence > suggestions[j].Confidence
		}
		return suggestions[i].SourceEntityName < suggestions[j].SourceEntityName
	})

	now := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	if err := transactions.WithinTx(context.Background(), db, func(tx *sql.Tx) error {
		for i := range suggestions {
			sug := &suggestions[i]
			sug.CreatedAt = now
			if _, dErr := tx.Exec(`
				DELETE FROM tally_ai_mapping_suggestions
				WHERE status = 'PENDING' AND mapping_kind = ? AND source_entity_id = ? AND shipment_mode = ?`,
				sug.MappingKind, sug.SourceEntityID, sug.ShipmentMode,
			); dErr != nil {
				return dErr
			}
			if _, iErr := tx.Exec(`
				INSERT INTO tally_ai_mapping_suggestions (
					id, mapping_kind, source_entity_id, source_entity_name, shipment_mode,
					suggested_ledger, suggested_tds_ledger, suggested_line_ref_source, suggested_narration_label,
					confidence, rationale, source_engine, status, model_used, created_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'PENDING', ?, ?)`,
				sug.ID, sug.MappingKind, sug.SourceEntityID, sug.SourceEntityName, sug.ShipmentMode,
				sug.SuggestedLedger, sug.SuggestedTDSLedger, sug.SuggestedLineRefSource, sug.SuggestedNarrationLabel,
				sug.Confidence, sug.Rationale, sug.SourceEngine, sug.ModelUsed, sug.CreatedAt,
			); iErr != nil {
				return fmt.Errorf("insert mapping suggestion: %w", iErr)
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}

	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "TALLY_AI_MAP_SUGGEST", "tally_ai_mapping_suggestions", mappingKind, "SUCCESS", "INFO", map[string]any{
			"suggestionCount": len(suggestions),
		})
	}
	return suggestions, nil
}

// ListMappingSuggestions returns stored Tally AI mapping suggestions optionally filtered by status.
func (s *Service) ListMappingSuggestions(status string) ([]models.TallyAIMappingSuggestion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return nil, errWaitingForCompanySwitch
	}
	if _, err := s.requirePerm(security.PermDataRead); err != nil {
		return nil, err
	}
	db := s.db
	if db == nil {
		return nil, errors.New("database is not initialized")
	}

	cleanStatus := strings.ToUpper(strings.TrimSpace(status))
	query := `
		SELECT id, mapping_kind, source_entity_id, source_entity_name, shipment_mode,
		       suggested_ledger, suggested_tds_ledger, suggested_line_ref_source, suggested_narration_label,
		       confidence, rationale, source_engine, status, model_used, reviewed_by, reviewed_at, created_at
		FROM tally_ai_mapping_suggestions`
	var args []any
	if cleanStatus != "" && cleanStatus != "ALL" {
		query += ` WHERE status = ?`
		args = append(args, cleanStatus)
	}
	query += ` ORDER BY confidence DESC, created_at DESC`

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("list tally_ai_mapping_suggestions: %w", err)
	}
	defer rows.Close()

	out := make([]models.TallyAIMappingSuggestion, 0)
	for rows.Next() {
		var m models.TallyAIMappingSuggestion
		if err := rows.Scan(
			&m.ID, &m.MappingKind, &m.SourceEntityID, &m.SourceEntityName, &m.ShipmentMode,
			&m.SuggestedLedger, &m.SuggestedTDSLedger, &m.SuggestedLineRefSource, &m.SuggestedNarrationLabel,
			&m.Confidence, &m.Rationale, &m.SourceEngine, &m.Status, &m.ModelUsed, &m.ReviewedBy, &m.ReviewedAt, &m.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ApplyMappingSuggestions transactionally applies selected PENDING suggestions to their target Tally mapping tables.
func (s *Service) ApplyMappingSuggestions(ids []string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return 0, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return 0, err
	}
	db := s.db
	if db == nil {
		return 0, errors.New("database is not initialized")
	}
	if len(ids) == 0 {
		return 0, nil
	}

	now := time.Now().UTC().Format(time.RFC3339)
	applied := 0

	err = transactions.WithinTx(context.Background(), db, func(tx *sql.Tx) error {
		for _, rawID := range ids {
			id := strings.TrimSpace(rawID)
			if id == "" {
				continue
			}
			var sug models.TallyAIMappingSuggestion
			qErr := tx.QueryRow(`
				SELECT id, mapping_kind, source_entity_id, shipment_mode, suggested_ledger,
				       suggested_tds_ledger, suggested_line_ref_source, suggested_narration_label, status
				FROM tally_ai_mapping_suggestions WHERE id = ?`, id,
			).Scan(
				&sug.ID, &sug.MappingKind, &sug.SourceEntityID, &sug.ShipmentMode, &sug.SuggestedLedger,
				&sug.SuggestedTDSLedger, &sug.SuggestedLineRefSource, &sug.SuggestedNarrationLabel, &sug.Status,
			)
			if errors.Is(qErr, sql.ErrNoRows) || sug.Status != "PENDING" {
				continue
			}
			if qErr != nil {
				return qErr
			}

			switch sug.MappingKind {
			case mappingKindSupplier:
				if _, uErr := tx.Exec(`
					INSERT INTO tally_supplier_mappings (id, supplier_id, tally_ledger_name, updated_at, updated_by)
					VALUES (?, ?, ?, ?, ?)
					ON CONFLICT(supplier_id) DO UPDATE SET
						tally_ledger_name = excluded.tally_ledger_name,
						updated_at = excluded.updated_at,
						updated_by = excluded.updated_by`,
					uuid.NewString(), sug.SourceEntityID, sug.SuggestedLedger, now, sess.UserID,
				); uErr != nil {
					return fmt.Errorf("apply supplier mapping %s: %w", sug.SourceEntityID, uErr)
				}
			case mappingKindCategory:
				if _, uErr := tx.Exec(`
					INSERT INTO tally_category_mappings (id, goods_category, tally_purchase_ledger, updated_at, updated_by)
					VALUES (?, ?, ?, ?, ?)
					ON CONFLICT(goods_category) DO UPDATE SET
						tally_purchase_ledger = excluded.tally_purchase_ledger,
						updated_at = excluded.updated_at,
						updated_by = excluded.updated_by`,
					uuid.NewString(), sug.SourceEntityID, sug.SuggestedLedger, now, sess.UserID,
				); uErr != nil {
					return fmt.Errorf("apply category mapping %s: %w", sug.SourceEntityID, uErr)
				}
			case mappingKindServiceProvider:
				lineRef := strings.ToUpper(strings.TrimSpace(sug.SuggestedLineRefSource))
				if lineRef != RefSourceInherit && lineRef != RefSourceShipmentInvoice && lineRef != RefSourceVendorInvoice {
					lineRef = RefSourceInherit
				}
				if _, uErr := tx.Exec(`
					INSERT INTO tally_service_provider_mappings (
						id, service_provider_id, tally_ledger_name, line_ref_source,
						tds_ledger, narration_template, updated_at, updated_by
					) VALUES (?, ?, ?, ?, ?, '', ?, ?)
					ON CONFLICT(service_provider_id) DO UPDATE SET
						tally_ledger_name = excluded.tally_ledger_name,
						tds_ledger = CASE WHEN excluded.tds_ledger != '' THEN excluded.tds_ledger ELSE tally_service_provider_mappings.tds_ledger END,
						updated_at = excluded.updated_at,
						updated_by = excluded.updated_by`,
					uuid.NewString(), sug.SourceEntityID, sug.SuggestedLedger, lineRef, sug.SuggestedTDSLedger, now, sess.UserID,
				); uErr != nil {
					return fmt.Errorf("apply service provider mapping %s: %w", sug.SourceEntityID, uErr)
				}
			case mappingKindExpenseType:
				if _, uErr := tx.Exec(`
					INSERT INTO tally_expense_type_mappings (
						id, expense_type_id, shipment_mode, tally_expense_ledger, narration_label, updated_at, updated_by
					) VALUES (?, ?, ?, ?, ?, ?, ?)
					ON CONFLICT(expense_type_id, shipment_mode) DO UPDATE SET
						tally_expense_ledger = excluded.tally_expense_ledger,
						narration_label = CASE WHEN excluded.narration_label != '' THEN excluded.narration_label ELSE tally_expense_type_mappings.narration_label END,
						updated_at = excluded.updated_at,
						updated_by = excluded.updated_by`,
					uuid.NewString(), sug.SourceEntityID, sug.ShipmentMode, sug.SuggestedLedger, sug.SuggestedNarrationLabel, now, sess.UserID,
				); uErr != nil {
					return fmt.Errorf("apply expense type mapping %s: %w", sug.SourceEntityID, uErr)
				}
			}

			if _, mErr := tx.Exec(`
				UPDATE tally_ai_mapping_suggestions
				SET status = 'ACCEPTED', reviewed_by = ?, reviewed_at = ?
				WHERE id = ?`, sess.UserID, now, sug.ID,
			); mErr != nil {
				return mErr
			}
			applied++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}

	if s.audit != nil && applied > 0 {
		_ = s.audit.RecordUserActivity(sess.UserID, "TALLY_AI_MAP_APPLY", "tally_ai_mapping_suggestions", "", "SUCCESS", "INFO", map[string]any{
			"appliedCount": applied,
		})
	}
	return applied, nil
}

// RejectMappingSuggestions marks selected PENDING suggestions as REJECTED.
func (s *Service) RejectMappingSuggestions(ids []string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return 0, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return 0, err
	}
	db := s.db
	if db == nil {
		return 0, errors.New("database is not initialized")
	}
	if len(ids) == 0 {
		return 0, nil
	}

	now := time.Now().UTC().Format(time.RFC3339)
	rejected := 0
	err = transactions.WithinTx(context.Background(), db, func(tx *sql.Tx) error {
		for _, rawID := range ids {
			id := strings.TrimSpace(rawID)
			if id == "" {
				continue
			}
			res, uErr := tx.Exec(`
				UPDATE tally_ai_mapping_suggestions
				SET status = 'REJECTED', reviewed_by = ?, reviewed_at = ?
				WHERE id = ? AND status = 'PENDING'`, sess.UserID, now, id,
			)
			if uErr != nil {
				return uErr
			}
			if n, _ := res.RowsAffected(); n > 0 {
				rejected += int(n)
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}

	if s.audit != nil && rejected > 0 {
		_ = s.audit.RecordUserActivity(sess.UserID, "TALLY_AI_MAP_REJECT", "tally_ai_mapping_suggestions", "", "SUCCESS", "INFO", map[string]any{
			"rejectedCount": rejected,
		})
	}
	return rejected, nil
}
