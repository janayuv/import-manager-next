package tally

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/janayuv/import-manager-next/backend/database/transactions"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/ai"
	"github.com/janayuv/import-manager-next/backend/services/security"
	"github.com/janayuv/import-manager-next/backend/validation"
)

const (
	tallyFirewallRuleSetVersion = "v1"
	targetKindShipmentVoucher   = "SHIPMENT_VOUCHER"
	targetKindExpenseVoucher    = "EXPENSE_VOUCHER"
)

var (
	reInvNonAlnum = regexp.MustCompile(`[^A-Z0-9]+`)
	reInvFYToken  = regexp.MustCompile(`(?:20\d{2}20\d{2}|20\d{2}\d{2}|\d{2}[-/]\d{2})`)
)

func normalizeFuzzyInvoiceNo(raw string) string {
	upper := strings.ToUpper(strings.TrimSpace(raw))
	if upper == "" {
		return ""
	}
	upper = reInvFYToken.ReplaceAllString(upper, "")
	clean := reInvNonAlnum.ReplaceAllString(upper, "")
	clean = strings.TrimLeft(clean, "0")
	return clean
}

func computeTallyAuditCacheKey(sourceHash, ruleSetVersion, provider, model string) string {
	h := sha256.New()
	for _, p := range []string{sourceHash, ruleSetVersion, provider, model} {
		h.Write([]byte(strings.TrimSpace(p)))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func highestSeverityRiskLevel(findings []models.TallyAIAuditFinding) string {
	hasHigh := false
	hasWarn := false
	hasInfo := false
	for _, f := range findings {
		switch strings.ToUpper(strings.TrimSpace(f.Severity)) {
		case "HIGH_RISK":
			hasHigh = true
		case "WARN":
			hasWarn = true
		case "INFO":
			hasInfo = true
		}
	}
	switch {
	case hasHigh:
		return "HIGH_RISK"
	case hasWarn:
		return "WARN"
	case hasInfo:
		return "INFO"
	default:
		return "CLEAN"
	}
}

func runDeterministicExpenseFirewall(
	db *sql.DB,
	inv models.ExpenseInvoice,
	settings models.TallySettings,
	preview *models.TallyVoucherPreview,
) []models.TallyAIAuditFinding {
	var findings []models.TallyAIAuditFinding

	// 1. FUZZY_DUP_INVOICE
	if db != nil && strings.TrimSpace(inv.ServiceProviderID) != "" {
		targetNorm := normalizeFuzzyInvoiceNo(inv.InvoiceNo)
		targetDate, _ := validation.NormalizeDate(inv.InvoiceDate)
		rows, err := db.Query(`
			SELECT id, COALESCE(invoice_no, ''), COALESCE(invoice_date, ''), COALESCE(total_amount_paise, 0)
			FROM expense_invoices
			WHERE id != ? AND service_provider_id = ? AND deleted_at IS NULL`,
			inv.ID, inv.ServiceProviderID,
		)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var otherID, otherNo, otherDate string
				var otherTotal int64
				if scanErr := rows.Scan(&otherID, &otherNo, &otherDate, &otherTotal); scanErr != nil {
					continue
				}
				otherNorm := normalizeFuzzyInvoiceNo(otherNo)
				if targetNorm != "" && otherNorm != "" && targetNorm == otherNorm {
					findings = append(findings, models.TallyAIAuditFinding{
						ID:             "taf_det_dup_" + uuid.NewString()[:8],
						RuleCode:       "FUZZY_DUP_INVOICE",
						Severity:       "HIGH_RISK",
						SourceEngine:   "DETERMINISTIC",
						Title:          "Possible duplicate vendor invoice number",
						Detail:         fmt.Sprintf("Invoice %q matches normalized format of existing invoice %q (ID %s) from the same provider.", inv.InvoiceNo, otherNo, otherID),
						RecommendedFix: "Verify whether this bill was already entered under a different FY prefix or punctuation.",
					})
					break
				}
				if inv.TotalAmountPaise > 0 && otherTotal > 0 {
					diff := inv.TotalAmountPaise - otherTotal
					if diff < 0 {
						diff = -diff
					}
					tol := inv.TotalAmountPaise * 2 / 100
					if tol < 100 {
						tol = 100
					}
					if diff <= tol && targetDate != "" {
						otherDateNorm, _ := validation.NormalizeDate(otherDate)
						if t1, e1 := time.Parse("2006-01-02", targetDate); e1 == nil {
							if t2, e2 := time.Parse("2006-01-02", otherDateNorm); e2 == nil {
								days := math.Abs(t1.Sub(t2).Hours() / 24.0)
								if days <= 15 {
									findings = append(findings, models.TallyAIAuditFinding{
										ID:             "taf_det_amt_" + uuid.NewString()[:8],
										RuleCode:       "FUZZY_DUP_INVOICE",
										Severity:       "WARN",
										SourceEngine:   "DETERMINISTIC",
										Title:          "Similar amount invoice within 15 days",
										Detail:         fmt.Sprintf("Same service provider has invoice %q dated %s for ₹%.2f (within 2%% of ₹%.2f).", otherNo, otherDateNorm, float64(otherTotal)/100.0, float64(inv.TotalAmountPaise)/100.0),
										RecommendedFix: "Confirm this is a separate billing and not a duplicate re-submission.",
									})
									break
								}
							}
						}
					}
				}
			}
		}

		// 2. TDS_HISTORY_DRIFT (only meaningful for taxable base >= ₹30,000)
		if inv.TotalTDSPaise == 0 && inv.BaseAmountPaise >= 3000000 {
			histRows, hErr := db.Query(`
				SELECT ei.total_tds_paise
				FROM expense_invoices ei
				INNER JOIN tally_expense_logs l ON l.expense_invoice_id = ei.id
				WHERE ei.service_provider_id = ? AND ei.id != ? AND ei.deleted_at IS NULL
				  AND l.entry_kind = 'EXPENSE_BILL' AND l.status IN ('PUSHED', 'MANUAL_DONE')
				ORDER BY l.pushed_at DESC
				LIMIT 10`, inv.ServiceProviderID, inv.ID,
			)
			if hErr == nil {
				defer histRows.Close()
				totalHist := 0
				withTDS := 0
				for histRows.Next() {
					var tds int64
					if sErr := histRows.Scan(&tds); sErr == nil {
						totalHist++
						if tds > 0 {
							withTDS++
						}
					}
				}
				if totalHist >= 2 && float64(withTDS)/float64(totalHist) >= 0.70 {
					findings = append(findings, models.TallyAIAuditFinding{
						ID:             "taf_det_tds_" + uuid.NewString()[:8],
						RuleCode:       "TDS_HISTORY_DRIFT",
						Severity:       "WARN",
						SourceEngine:   "DETERMINISTIC",
						Title:          "TDS missing compared to vendor history",
						Detail:         fmt.Sprintf("%d of last %d posted bills from this provider included TDS, but this ₹%.2f bill has ₹0 TDS.", withTDS, totalHist, float64(inv.BaseAmountPaise)/100.0),
						RecommendedFix: "Verify whether TDS under 194C/194J applies or if a lower-deduction certificate is on file.",
					})
				}
			}
		}
	}

	// 3. ROUND_OFF_ANOMALY
	if preview != nil && strings.TrimSpace(settings.ExpenseRoundOffLedger) != "" {
		for _, ln := range preview.Lines {
			if ln.OmittedInXML {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(ln.Ledger), strings.TrimSpace(settings.ExpenseRoundOffLedger)) && ln.AmountINR > 5 {
				findings = append(findings, models.TallyAIAuditFinding{
					ID:             "taf_det_rnd_" + uuid.NewString()[:8],
					RuleCode:       "ROUND_OFF_ANOMALY",
					Severity:       "WARN",
					SourceEngine:   "DETERMINISTIC",
					Title:          "Abnormal round-off adjustment",
					Detail:         fmt.Sprintf("Round-off ledger %q has an adjustment of ₹%d (> ₹5 threshold).", ln.Ledger, ln.AmountINR),
					RecommendedFix: "Inspect invoice line amounts and GST rounding before pushing.",
				})
			}
		}
	}

	return findings
}

func runDeterministicShipmentFirewall(preview *models.TallyVoucherPreview) []models.TallyAIAuditFinding {
	var findings []models.TallyAIAuditFinding
	if preview == nil {
		return findings
	}
	if preview.TotalDrINR != preview.TotalCrINR {
		findings = append(findings, models.TallyAIAuditFinding{
			ID:             "taf_det_bal_" + uuid.NewString()[:8],
			RuleCode:       "ROUND_OFF_ANOMALY",
			Severity:       "HIGH_RISK",
			SourceEngine:   "DETERMINISTIC",
			Title:          "Voucher Dr/Cr imbalance",
			Detail:         fmt.Sprintf("Total Dr (₹%d) does not equal Total Cr (₹%d).", preview.TotalDrINR, preview.TotalCrINR),
			RecommendedFix: "Refresh preview and verify rounding on voucher lines.",
		})
	}
	return findings
}

type rawAIAuditFinding struct {
	RuleCode       string `json:"ruleCode"`
	Severity       string `json:"severity"`
	Title          string `json:"title"`
	Detail         string `json:"detail"`
	RecommendedFix string `json:"recommendedFix"`
}

type rawAIAuditResponse struct {
	Summary  string              `json:"summary"`
	Findings []rawAIAuditFinding `json:"findings"`
}

// RunPrePushAudit executes deterministic + AI semantic compliance auditing (Check 6), caching by
// sha256(source_hash | rule_set_version | provider | model). Gracefully records AI_LAYER_SKIPPED
// if the LLM is unavailable or disabled.
func (s *Service) RunPrePushAudit(targetKind, targetID, entryKind string) (models.TallyAIAuditReport, error) {
	s.mu.Lock()
	locked := true
	defer func() {
		if locked {
			s.mu.Unlock()
		}
	}()
	if s.switching {
		return models.TallyAIAuditReport{}, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return models.TallyAIAuditReport{}, err
	}
	db := s.db
	if db == nil {
		return models.TallyAIAuditReport{}, errors.New("database is not initialized")
	}

	tKind := strings.ToUpper(strings.TrimSpace(targetKind))
	tID := strings.TrimSpace(targetID)
	eKind := strings.ToUpper(strings.TrimSpace(entryKind))
	if tID == "" {
		return models.TallyAIAuditReport{}, errors.New("targetId is required")
	}

	compID := s.resolveCompanyIDLocked()
	var preview *models.TallyVoucherPreview
	var detFindings []models.TallyAIAuditFinding
	var auditPayload any

	switch tKind {
	case targetKindExpenseVoucher:
		if eKind == "" {
			eKind = EntryKindExpenseBill
		}
		ctxData, cErr := loadExpenseSafetyContext(db, compID, tID)
		if cErr != nil {
			return models.TallyAIAuditReport{}, cErr
		}
		in := buildExpenseMapperInput(db, compID, eKind, ctxData, models.TallyExpensePushRequest{
			ExpenseInvoiceID: tID,
			EntryKind:        eKind,
		}, nil, false, nil, false)
		p, pErr := BuildExpenseVoucherPreview(in)
		if pErr != nil {
			return models.TallyAIAuditReport{}, pErr
		}
		preview = &p
		detFindings = runDeterministicExpenseFirewall(db, ctxData.inv, ctxData.settings, preview)
		auditPayload = map[string]any{
			"entryKind": eKind,
			"provider":  ctxData.sp.Name,
			"gstin":     ctxData.sp.GSTIN,
			"treatment": ctxData.sp.GSTTreatment,
			"invoiceNo": ctxData.inv.InvoiceNo,
			"isCHA":     ctxData.inv.IsPaidByClearingAgent,
			"lines":     preview.Lines,
			"remarks":   ctxData.inv.Remarks,
			"narration": preview.Narration,
		}
	case targetKindShipmentVoucher:
		if eKind == "" {
			eKind = EntryKindInvoice
		}
		in, pErr := s.prepareSafetyInputsLocked(db, compID, models.TallyPushRequest{
			ShipmentID: tID,
			EntryKind:  eKind,
		})
		if pErr != nil {
			return models.TallyAIAuditReport{}, pErr
		}
		if in.preview == nil {
			if in.previewErr != nil {
				return models.TallyAIAuditReport{}, in.previewErr
			}
			return models.TallyAIAuditReport{}, errors.New("voucher preview could not be constructed")
		}
		preview = in.preview
		detFindings = runDeterministicShipmentFirewall(preview)
		auditPayload = map[string]any{
			"entryKind": eKind,
			"supplier":  in.calcCtx.Shipment.SupplierName,
			"incoterm":  in.calcCtx.Shipment.Incoterm,
			"lines":     preview.Lines,
			"narration": preview.Narration,
		}
	default:
		return models.TallyAIAuditReport{}, fmt.Errorf("invalid targetKind %q (expected SHIPMENT_VOUCHER or EXPENSE_VOUCHER)", targetKind)
	}

	provider, model := "none", "none"
	aiRunner := s.aiRunner
	if aiRunner != nil {
		p, m := aiRunner.GetActiveModelSignature(ai.TaskTallyAudit)
		if p != "" {
			provider = p
		}
		if m != "" {
			model = m
		}
	}

	cacheKey := computeTallyAuditCacheKey(preview.SourceHash, tallyFirewallRuleSetVersion, provider, model)
	if existing, found := loadAuditRunByCacheKey(db, tKind, tID, eKind, cacheKey); found {
		existing.Cached = true
		return existing, nil
	}

	findings := make([]models.TallyAIAuditFinding, 0, len(detFindings)+2)
	findings = append(findings, detFindings...)
	modelUsed := ""
	summary := "Deterministic compliance checks completed."

	if aiRunner == nil {
		findings = append(findings, models.TallyAIAuditFinding{
			ID:           "taf_skip_" + uuid.NewString()[:8],
			RuleCode:     "AI_LAYER_SKIPPED",
			Severity:     "INFO",
			SourceEngine: "AI",
			Title:        "AI semantic check skipped",
			Detail:       "AI service is not attached; only deterministic compliance checks ran.",
		})
	} else {
		payloadBytes, _ := json.Marshal(auditPayload)
		sysPrompt := "You are an Indian GST/TDS & Tally Prime compliance auditor for import logistics vouchers. " +
			"Inspect the voucher for: (1) PURE_AGENT_SPLIT (statutory customs duty / port wharfage / shipping line DO mixed into taxable CHA invoice), " +
			"(2) RCM_MISSING (GTA transport or overseas freight at 0% GST without RCM/OVERSEAS treatment), " +
			"(3) NARRATION_AND_REF_SANITY (missing BOE/shipment reference or suspicious narration). " +
			"Return ONLY valid JSON: {\"summary\":string,\"findings\":[{\"ruleCode\":\"PURE_AGENT_SPLIT|RCM_MISSING|NARRATION_AND_REF_SANITY\",\"severity\":\"INFO|WARN|HIGH_RISK\",\"title\":string,\"detail\":string,\"recommendedFix\":string}]}. " +
			"Return an empty findings array if clean. Never invent amounts." +
			ai.UntrustedDataGuardrailInstruction()
		userPrompt := ai.WrapUntrustedData("UNTRUSTED_TALLY_VOUCHER", string(payloadBytes), 6000)

		// Release s.mu during the slow external LLM call so other Tally screens & pushes never freeze.
		s.mu.Unlock()
		locked = false
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		rawResp, used, aiErr := aiRunner.CompleteTextForTask(ctx, sess.UserID, "tally_audit", ai.TaskTallyAudit, sysPrompt, userPrompt, 1024)
		cancel()
		s.mu.Lock()
		locked = true
		if s.switching || s.db != db {
			return models.TallyAIAuditReport{}, errWaitingForCompanySwitch
		}

		if aiErr != nil {
			findings = append(findings, models.TallyAIAuditFinding{
				ID:           "taf_skip_" + uuid.NewString()[:8],
				RuleCode:     "AI_LAYER_SKIPPED",
				Severity:     "INFO",
				SourceEngine: "AI",
				Title:        "AI semantic check skipped",
				Detail:       fmt.Sprintf("AI check unavailable (%s). Deterministic checks completed cleanly.", aiErr.Error()),
			})
		} else {
			modelUsed = used
			var parsed rawAIAuditResponse
			if uErr := json.Unmarshal([]byte(extractTallyJSONPayload(rawResp)), &parsed); uErr == nil {
				if strings.TrimSpace(parsed.Summary) != "" {
					summary = strings.TrimSpace(parsed.Summary)
				}
				for _, f := range parsed.Findings {
					sev := strings.ToUpper(strings.TrimSpace(f.Severity))
					if sev != "INFO" && sev != "WARN" && sev != "HIGH_RISK" {
						sev = "WARN"
					}
					if strings.TrimSpace(f.Title) == "" && strings.TrimSpace(f.Detail) == "" {
						continue
					}
					findings = append(findings, models.TallyAIAuditFinding{
						ID:             "taf_ai_" + uuid.NewString()[:8],
						RuleCode:       defaultIfEmpty(f.RuleCode, "NARRATION_AND_REF_SANITY"),
						Severity:       sev,
						SourceEngine:   "AI",
						Title:          strings.TrimSpace(f.Title),
						Detail:         strings.TrimSpace(f.Detail),
						RecommendedFix: strings.TrimSpace(f.RecommendedFix),
					})
				}
			}
		}
	}

	riskLevel := highestSeverityRiskLevel(findings)
	if riskLevel == "CLEAN" && strings.TrimSpace(summary) == "Deterministic compliance checks completed." {
		summary = "No deterministic or AI compliance issues detected."
	}

	report := models.TallyAIAuditReport{
		ID:             "tar_" + uuid.NewString(),
		TargetKind:     tKind,
		TargetID:       tID,
		EntryKind:      eKind,
		CacheKey:       cacheKey,
		SourceHash:     preview.SourceHash,
		RuleSetVersion: tallyFirewallRuleSetVersion,
		RiskLevel:      riskLevel,
		Summary:        summary,
		ModelUsed:      modelUsed,
		Cached:         false,
		CreatedBy:      sess.UserID,
		CreatedAt:      time.Now().UTC().Format("2006-01-02T15:04:05Z"),
		Findings:       findings,
	}

	if err := transactions.WithinTx(context.Background(), db, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`
			INSERT INTO tally_ai_audit_runs (
				id, target_kind, target_id, entry_kind, cache_key, source_hash,
				rule_set_version, risk_level, summary, model_used, created_by, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			report.ID, report.TargetKind, report.TargetID, report.EntryKind, report.CacheKey, report.SourceHash,
			report.RuleSetVersion, report.RiskLevel, report.Summary, report.ModelUsed, report.CreatedBy, report.CreatedAt,
		); err != nil {
			return fmt.Errorf("insert tally_ai_audit_runs: %w", err)
		}
		for i := range report.Findings {
			report.Findings[i].AuditRunID = report.ID
			f := report.Findings[i]
			if _, err := tx.Exec(`
				INSERT INTO tally_ai_audit_findings (
					id, audit_run_id, rule_code, severity, source_engine, title, detail, recommended_fix
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				f.ID, f.AuditRunID, f.RuleCode, f.Severity, f.SourceEngine, f.Title, f.Detail, f.RecommendedFix,
			); err != nil {
				return fmt.Errorf("insert tally_ai_audit_findings: %w", err)
			}
		}
		return nil
	}); err != nil {
		return models.TallyAIAuditReport{}, err
	}

	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "TALLY_AI_PREPUSH_AUDIT", tKind, tID, "SUCCESS", "INFO", map[string]any{
			"entryKind": eKind,
			"riskLevel": riskLevel,
			"findings":  len(findings),
			"modelUsed": modelUsed,
		})
	}
	return report, nil
}

// GetLatestPrePushAudit fetches the latest stored audit run matching (targetKind, targetID, entryKind, sourceHash).
func (s *Service) GetLatestPrePushAudit(targetKind, targetID, entryKind, sourceHash string) (*models.TallyAIAuditReport, error) {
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
	rep, found := loadLatestAuditRun(db, strings.ToUpper(strings.TrimSpace(targetKind)), strings.TrimSpace(targetID), strings.ToUpper(strings.TrimSpace(entryKind)), strings.TrimSpace(sourceHash))
	if !found {
		return nil, nil
	}
	return &rep, nil
}

// AcknowledgeAuditFinding marks an audit finding as acknowledged with a required operator reason.
func (s *Service) AcknowledgeAuditFinding(findingID, reason string) (models.TallyAIAuditFinding, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallyAIAuditFinding{}, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return models.TallyAIAuditFinding{}, err
	}
	db := s.db
	if db == nil {
		return models.TallyAIAuditFinding{}, errors.New("database is not initialized")
	}
	cleanID := strings.TrimSpace(findingID)
	cleanReason := strings.TrimSpace(reason)
	if cleanID == "" {
		return models.TallyAIAuditFinding{}, errors.New("findingId is required")
	}
	if cleanReason == "" {
		return models.TallyAIAuditFinding{}, errors.New("acknowledge reason is required")
	}

	now := time.Now().UTC().Format(time.RFC3339)
	res, err := db.Exec(`
		UPDATE tally_ai_audit_findings
		SET acknowledged_by = ?, acknowledged_at = ?, acknowledge_reason = ?
		WHERE id = ?`, sess.UserID, now, cleanReason, cleanID,
	)
	if err != nil {
		return models.TallyAIAuditFinding{}, fmt.Errorf("acknowledge finding: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return models.TallyAIAuditFinding{}, errors.New("audit finding not found")
	}

	var f models.TallyAIAuditFinding
	if err := db.QueryRow(`
		SELECT id, audit_run_id, rule_code, severity, source_engine, title, detail, recommended_fix,
		       acknowledged_by, acknowledged_at, acknowledge_reason
		FROM tally_ai_audit_findings WHERE id = ?`, cleanID,
	).Scan(
		&f.ID, &f.AuditRunID, &f.RuleCode, &f.Severity, &f.SourceEngine, &f.Title, &f.Detail, &f.RecommendedFix,
		&f.AcknowledgedBy, &f.AcknowledgedAt, &f.AcknowledgeReason,
	); err != nil {
		return models.TallyAIAuditFinding{}, err
	}

	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "TALLY_AI_FINDING_ACK", "tally_ai_audit_findings", cleanID, "SUCCESS", "INFO", map[string]any{
			"ruleCode": f.RuleCode,
			"reason":   cleanReason,
		})
	}
	return f, nil
}

func loadAuditFindings(db *sql.DB, auditRunID string) []models.TallyAIAuditFinding {
	rows, err := db.Query(`
		SELECT id, audit_run_id, rule_code, severity, source_engine, title, detail, recommended_fix,
		       acknowledged_by, acknowledged_at, acknowledge_reason
		FROM tally_ai_audit_findings
		WHERE audit_run_id = ?
		ORDER BY CASE severity WHEN 'HIGH_RISK' THEN 0 WHEN 'WARN' THEN 1 ELSE 2 END, id ASC`, auditRunID,
	)
	if err != nil {
		return []models.TallyAIAuditFinding{}
	}
	defer rows.Close()
	out := make([]models.TallyAIAuditFinding, 0)
	for rows.Next() {
		var f models.TallyAIAuditFinding
		if err := rows.Scan(
			&f.ID, &f.AuditRunID, &f.RuleCode, &f.Severity, &f.SourceEngine, &f.Title, &f.Detail, &f.RecommendedFix,
			&f.AcknowledgedBy, &f.AcknowledgedAt, &f.AcknowledgeReason,
		); err == nil {
			out = append(out, f)
		}
	}
	return out
}

func loadAuditRunByCacheKey(db *sql.DB, targetKind, targetID, entryKind, cacheKey string) (models.TallyAIAuditReport, bool) {
	var rep models.TallyAIAuditReport
	err := db.QueryRow(`
		SELECT id, target_kind, target_id, entry_kind, cache_key, source_hash,
		       rule_set_version, risk_level, summary, model_used, created_by, created_at
		FROM tally_ai_audit_runs
		WHERE target_kind = ? AND target_id = ? AND entry_kind = ? AND cache_key = ?
		ORDER BY created_at DESC, rowid DESC LIMIT 1`,
		targetKind, targetID, entryKind, cacheKey,
	).Scan(
		&rep.ID, &rep.TargetKind, &rep.TargetID, &rep.EntryKind, &rep.CacheKey, &rep.SourceHash,
		&rep.RuleSetVersion, &rep.RiskLevel, &rep.Summary, &rep.ModelUsed, &rep.CreatedBy, &rep.CreatedAt,
	)
	if err != nil {
		return models.TallyAIAuditReport{}, false
	}
	rep.Findings = loadAuditFindings(db, rep.ID)
	return rep, true
}

func loadLatestAuditRun(db *sql.DB, targetKind, targetID, entryKind, sourceHash string) (models.TallyAIAuditReport, bool) {
	var rep models.TallyAIAuditReport
	query := `
		SELECT id, target_kind, target_id, entry_kind, cache_key, source_hash,
		       rule_set_version, risk_level, summary, model_used, created_by, created_at
		FROM tally_ai_audit_runs
		WHERE target_kind = ? AND target_id = ? AND entry_kind = ?`
	args := []any{targetKind, targetID, entryKind}
	if sourceHash != "" {
		query += ` AND source_hash = ?`
		args = append(args, sourceHash)
	}
	query += ` ORDER BY created_at DESC, rowid DESC LIMIT 1`
	err := db.QueryRow(query, args...).Scan(
		&rep.ID, &rep.TargetKind, &rep.TargetID, &rep.EntryKind, &rep.CacheKey, &rep.SourceHash,
		&rep.RuleSetVersion, &rep.RiskLevel, &rep.Summary, &rep.ModelUsed, &rep.CreatedBy, &rep.CreatedAt,
	)
	if err != nil {
		return models.TallyAIAuditReport{}, false
	}
	rep.Findings = loadAuditFindings(db, rep.ID)
	return rep, true
}

// buildCheck6Firewall evaluates Check 6 ("Compliance & AI Firewall") using fast deterministic rules
// plus any persisted audit run matching preview.SourceHash (never calls an LLM during push execution).
func buildCheck6Firewall(
	db *sql.DB,
	targetKind string,
	targetID string,
	entryKind string,
	settings models.TallySettings,
	preview *models.TallyVoucherPreview,
	detFindings []models.TallyAIAuditFinding,
) (models.TallySafetyCheck, []string, []string) {
	chk := models.TallySafetyCheck{
		ID:     "ai_compliance_firewall",
		Name:   "Compliance & AI Firewall (Check 6)",
		Status: checkStatusPass,
		Passed: true,
	}
	if !settings.AIFirewallEnabled {
		chk.Status = checkStatusSkipped
		chk.Passed = true
		chk.Message = "Disabled in Tally Settings (Check 6 skipped)"
		return chk, nil, nil
	}
	if preview == nil || db == nil {
		chk.Status = checkStatusSkipped
		chk.Message = "Skipped because voucher preview is unavailable"
		return chk, nil, nil
	}

	var blockReasons []string
	var warnings []string

	stored, hasStored := loadLatestAuditRun(db, targetKind, targetID, entryKind, preview.SourceHash)
	seenDetCodes := make(map[string]bool)

	if hasStored {
		for _, f := range stored.Findings {
			if strings.EqualFold(f.RuleCode, "AI_LAYER_SKIPPED") {
				continue
			}
			if f.SourceEngine == "DETERMINISTIC" {
				seenDetCodes[f.RuleCode+"|"+f.Title] = true
			}
			if strings.TrimSpace(f.AcknowledgedAt) != "" {
				continue
			}
			msg := fmt.Sprintf("[%s] %s", f.RuleCode, f.Title)
			if f.Severity == "HIGH_RISK" && settings.AIFirewallStrictBlock {
				blockReasons = append(blockReasons, msg+" (acknowledge with reason or resolve before pushing)")
			} else if f.Severity == "HIGH_RISK" || f.Severity == "WARN" {
				warnings = append(warnings, msg)
			}
		}
	}

	for _, f := range detFindings {
		if seenDetCodes[f.RuleCode+"|"+f.Title] {
			continue
		}
		msg := fmt.Sprintf("[%s] %s", f.RuleCode, f.Title)
		if f.Severity == "HIGH_RISK" && settings.AIFirewallStrictBlock {
			blockReasons = append(blockReasons, msg+" (run Compliance Audit & acknowledge with reason to override)")
		} else if f.Severity == "HIGH_RISK" || f.Severity == "WARN" {
			warnings = append(warnings, msg)
		}
	}

	if len(blockReasons) > 0 {
		chk.Status = checkStatusBlock
		chk.Passed = false
		chk.Message = strings.Join(blockReasons, "; ")
		return chk, blockReasons, warnings
	}
	if len(warnings) > 0 {
		chk.Status = checkStatusWarn
		chk.Passed = true
		chk.Message = strings.Join(warnings, "; ")
		return chk, nil, warnings
	}
	if hasStored {
		chk.Message = fmt.Sprintf("Compliance firewall clean (audit %s)", stored.RiskLevel)
	} else {
		chk.Message = "Deterministic firewall checks passed (AI audit optional)"
	}
	return chk, nil, nil
}
