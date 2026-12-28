package gmail_agent

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/janayuv/import-manager-next/backend/crypto"
	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/transactions"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/ai"
	"github.com/janayuv/import-manager-next/backend/services/expenses"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

type decryptedSourceAttachment struct {
	ID         string
	Filename   string
	MimeType   string
	PlainBytes []byte
}

// clearAttachmentPayloadsIfTerminalTx clears encrypted_payload ONLY once EVERY sibling proposal
// for that email (or every sibling referencing a given attachment) is in a terminal state
// ('APPROVED', 'REJECTED', 'IGNORED', 'OBSOLETE').
// NOTE: Approval pipelines MUST persist decrypted PDFs into boe_attachments / expense_attachments
// BEFORE calling this cleanup!
func clearAttachmentPayloadsIfTerminalTx(ctx context.Context, tx *sql.Tx, emailID string) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT approval_status, COALESCE(source_attachment_ids_json, '[]')
		FROM gmail_agent_proposals
		WHERE email_id = ?`,
		emailID,
	)
	if err != nil {
		return fmt.Errorf("load sibling proposals for payload cleanup: %w", err)
	}
	defer rows.Close()

	activeAttachments := map[string]bool{}
	hasUnscopedActive := false
	total := 0
	for rows.Next() {
		total++
		var st, srcJSON string
		if scanErr := rows.Scan(&st, &srcJSON); scanErr != nil {
			return scanErr
		}
		if st == approvalPendingReview || st == approvalNeedsMasterData {
			var ids []string
			_ = json.Unmarshal([]byte(srcJSON), &ids)
			if len(ids) == 0 {
				hasUnscopedActive = true
			} else {
				for _, id := range ids {
					if strings.TrimSpace(id) != "" {
						activeAttachments[strings.TrimSpace(id)] = true
					}
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if total == 0 || hasUnscopedActive {
		return nil
	}

	attRows, err := tx.QueryContext(ctx, `SELECT id FROM gmail_agent_attachments WHERE email_id = ? AND encrypted_payload IS NOT NULL`, emailID)
	if err != nil {
		return fmt.Errorf("list attachments for cleanup: %w", err)
	}
	var toClear []string
	for attRows.Next() {
		var attID string
		if attRows.Scan(&attID) == nil && !activeAttachments[attID] {
			toClear = append(toClear, attID)
		}
	}
	_ = attRows.Close()

	for _, attID := range toClear {
		if _, uErr := tx.ExecContext(ctx, `UPDATE gmail_agent_attachments SET encrypted_payload = NULL WHERE id = ?`, attID); uErr != nil {
			return fmt.Errorf("clear encrypted payload for %s: %w", attID, uErr)
		}
	}
	return nil
}

// recomputeEmailStatusTx derives gmail_agent_emails.processing_status from all sibling proposals.
func recomputeEmailStatusTx(ctx context.Context, tx *sql.Tx, emailID, now string) error {
	var total, ignoredCnt int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(CASE WHEN approval_status = ? THEN 1 ELSE 0 END), 0)
		FROM gmail_agent_proposals
		WHERE email_id = ?`,
		approvalIgnored, emailID,
	).Scan(&total, &ignoredCnt); err != nil {
		return err
	}
	nextStatus := emailStatusProcessed
	if total > 0 && ignoredCnt == total {
		nextStatus = "IGNORED"
	}
	_, err := tx.ExecContext(ctx, `
		UPDATE gmail_agent_emails
		SET processing_status = ?, updated_at = ?
		WHERE id = ?`,
		nextStatus, now, emailID,
	)
	return err
}

func (s *Service) decryptProposalAttachments(ctx context.Context, db *sql.DB, emailID, srcAttJSON string) ([]decryptedSourceAttachment, error) {
	var srcIDs []string
	_ = json.Unmarshal([]byte(srcAttJSON), &srcIDs)

	var rows *sql.Rows
	var err error
	if len(srcIDs) > 0 {
		placeholders := make([]string, len(srcIDs))
		args := make([]any, 0, len(srcIDs)+1)
		args = append(args, emailID)
		for i, id := range srcIDs {
			placeholders[i] = "?"
			args = append(args, id)
		}
		q := fmt.Sprintf(`
			SELECT id, filename, mime_type, encrypted_payload
			FROM gmail_agent_attachments
			WHERE email_id = ? AND id IN (%s) AND encrypted_payload IS NOT NULL AND LENGTH(encrypted_payload) > 0`,
			strings.Join(placeholders, ","),
		)
		rows, err = db.QueryContext(ctx, q, args...)
	} else {
		rows, err = db.QueryContext(ctx, `
			SELECT id, filename, mime_type, encrypted_payload
			FROM gmail_agent_attachments
			WHERE email_id = ? AND encrypted_payload IS NOT NULL AND LENGTH(encrypted_payload) > 0`,
			emailID,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("query source attachments: %w", err)
	}
	defer rows.Close()

	out := make([]decryptedSourceAttachment, 0)
	for rows.Next() {
		var id, fn, mime string
		var encBlob []byte
		if scanErr := rows.Scan(&id, &fn, &mime, &encBlob); scanErr != nil {
			return nil, scanErr
		}
		if len(encBlob) == 0 {
			continue
		}
		plain, decErr := crypto.DecryptBytesAESGCM(encBlob, []byte(s.dbKey))
		if decErr != nil {
			return nil, fmt.Errorf("decrypt attachment %s: %w", fn, decErr)
		}
		out = append(out, decryptedSourceAttachment{
			ID:         id,
			Filename:   fn,
			MimeType:   mime,
			PlainBytes: plain,
		})
	}
	return out, rows.Err()
}

// ApproveSubProposal commits any of the 5 Gmail Agent 2.0 sub-proposal actions strictly through
// the canonical ERP domain services (expenses.Service, boe.Service, payment_po.Service) — NEVER via
// direct SQL inserts into ERP financial tables.
// It enforces:
//   - per-proposal in-flight concurrency lock + atomic status guard (no double-approval!)
//   - server-side Go tax/round-off/allocation recomputation
//   - durable attachment persistence (expense_attachments / boe_attachments) BEFORE encrypted blob wipe
//   - label-based (never index-based) vendor memory alias learning
func (s *Service) ApproveSubProposal(in models.ApproveGmailSubProposalInput) (models.ApproveGmailSubProposalResult, error) {
	sess, err := s.security.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.ApproveGmailSubProposalResult{}, err
	}
	if s.isRestoring() {
		return models.ApproveGmailSubProposalResult{}, connection.ErrRestoreInProgress
	}
	propID := strings.TrimSpace(in.ProposalID)
	if propID == "" {
		return models.ApproveGmailSubProposalResult{}, gmailErr("proposalId is required", nil)
	}

	// Prevent double-approval races from double-clicks or concurrent workers.
	if !s.tryAcquireProposalApproval(propID) {
		return models.ApproveGmailSubProposalResult{}, gmailErr("proposal approval is already in progress", nil)
	}
	defer s.releaseProposalApproval(propID)

	db := s.activeDB()
	if db == nil {
		return models.ApproveGmailSubProposalResult{}, gmailErr("database handle unavailable", nil)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	var emailID, action, curStatus, rawSubJSON, storedSubJSON, srcAttJSON, prevEntityType, prevEntityID string
	if err := db.QueryRowContext(ctx, `
		SELECT email_id, proposal_action, approval_status, raw_extracted_json, sub_payload_json,
		       COALESCE(source_attachment_ids_json, '[]'),
		       COALESCE(approved_entity_type, ''), COALESCE(approved_entity_id, '')
		FROM gmail_agent_proposals WHERE id = ?`, propID,
	).Scan(&emailID, &action, &curStatus, &rawSubJSON, &storedSubJSON, &srcAttJSON, &prevEntityType, &prevEntityID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return models.ApproveGmailSubProposalResult{}, gmailErr("proposal not found", nil)
		}
		return models.ApproveGmailSubProposalResult{}, gmailErr("load sub-proposal", err)
	}
	if curStatus == approvalApproved {
		return models.ApproveGmailSubProposalResult{}, gmailErr("proposal is already approved", nil)
	}
	if curStatus == approvalRejected || curStatus == approvalIgnored || curStatus == approvalObsolete {
		return models.ApproveGmailSubProposalResult{}, gmailErr("terminal proposals cannot be approved", nil)
	}

	payloadJSON := strings.TrimSpace(in.SubPayloadJSON)
	if payloadJSON == "" {
		payloadJSON = storedSubJSON
	}

	// Snapshot services under lock so we never hold s.mu across domain service calls.
	s.mu.Lock()
	expensesSvc := s.expensesSvc
	boeSvc := s.boeSvc
	paymentPOSvc := s.paymentPOSvc
	vm := s.vendorMemory
	s.mu.Unlock()

	decryptedAtts, decErr := s.decryptProposalAttachments(ctx, db, emailID, srcAttJSON)
	if decErr != nil {
		return models.ApproveGmailSubProposalResult{}, gmailErr("decrypt proposal attachments", decErr)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	var entityType, entityID string
	var correctionInputs []models.AICorrectionEventInput

	switch action {
	case proposalActionStageExpenseBill:
		if expensesSvc == nil {
			return models.ApproveGmailSubProposalResult{}, gmailErr("expenses service is not configured", nil)
		}
		var p models.GmailExpenseStagePayload
		if err := json.Unmarshal([]byte(payloadJSON), &p); err != nil {
			return models.ApproveGmailSubProposalResult{}, gmailErr("invalid expense bill payload", err)
		}
		if strings.TrimSpace(p.ProviderID) == "" || strings.TrimSpace(p.MatchedShipmentID) == "" || strings.TrimSpace(p.VendorInvoiceNo) == "" {
			return models.ApproveGmailSubProposalResult{}, gmailErr("provider, shipment, and vendor invoice number are required to stage an expense bill", nil)
		}
		if strings.TrimSpace(p.VendorInvoiceDate) == "" {
			return models.ApproveGmailSubProposalResult{}, gmailErr("vendor invoice date is required", nil)
		}
		if len(p.Lines) == 0 {
			return models.ApproveGmailSubProposalResult{}, gmailErr("at least one expense line is required", nil)
		}

		// Pair lines by normalized rawLabel (NEVER slice index!) for EXPENSE_TYPE_ALIAS learning.
		var orig models.GmailExpenseStagePayload
		_ = json.Unmarshal([]byte(rawSubJSON), &orig)
		origByLabel := make(map[string]models.GmailExpenseStageLine, len(orig.Lines))
		for _, ol := range orig.Lines {
			k := strings.ToLower(strings.TrimSpace(ol.RawLabel))
			if k != "" {
				origByLabel[k] = ol
			}
		}

		etIDs := make([]string, 0, len(p.Lines))
		for _, ln := range p.Lines {
			etID := strings.TrimSpace(ln.ExpenseTypeID)
			if etID == "" {
				return models.ApproveGmailSubProposalResult{}, gmailErr("each expense line requires a mapped expense type", nil)
			}
			etIDs = append(etIDs, etID)
		}
		taxRes, tErr := expensesSvc.ResolveExpenseTaxDefaults(strings.TrimSpace(p.ProviderID), etIDs)
		if tErr != nil {
			return models.ApproveGmailSubProposalResult{}, gmailErr("resolve server-side GST/TDS rates", tErr)
		}

		reqLines := make([]models.ExpenseLineInput, 0, len(p.Lines))
		var serverGrossPaise int64
		for _, ln := range p.Lines {
			etID := strings.TrimSpace(ln.ExpenseTypeID)
			amountPaise := int64(math.Round(ln.AmountINR * 100))
			if amountPaise <= 0 {
				return models.ApproveGmailSubProposalResult{}, gmailErr("each expense line amount must be positive", nil)
			}
			resolved := taxRes.Rates[etID]
			// Strictly use server-resolved GST/TDS rates (NEVER trust frontend-supplied rates!).
			lineIn := models.ExpenseLineInput{
				ExpenseTypeID: etID,
				AmountPaise:   amountPaise,
				CGSTRateBP:    resolved.CGSTRateBP,
				SGSTRateBP:    resolved.SGSTRateBP,
				IGSTRateBP:    resolved.IGSTRateBP,
				TDSRateBP:     resolved.TDSRateBP,
				IsManualGST:   false,
				Remarks:       strings.TrimSpace(ln.RawLabel),
			}
			calcLine, calcErr := expenses.CalcLinePaise(lineIn)
			if calcErr != nil {
				return models.ApproveGmailSubProposalResult{}, gmailErr("calculate server-side GST for expense line", calcErr)
			}
			serverGrossPaise += calcLine.TotalPaise
			reqLines = append(reqLines, lineIn)
			if k := strings.ToLower(strings.TrimSpace(ln.RawLabel)); k != "" {
				if origLine, ok := origByLabel[k]; ok && strings.TrimSpace(ln.ExpenseTypeName) != "" &&
					!strings.EqualFold(origLine.ExpenseTypeName, ln.ExpenseTypeName) {
					correctionInputs = append(correctionInputs, models.AICorrectionEventInput{
						VendorProfileID: p.VendorProfileID,
						ProposalID:      propID,
						RuleType:        ai.VendorRuleExpenseAlias,
						FieldName:       "expenseType",
						RawValue:        origLine.RawLabel,
						CorrectedValue:  ln.ExpenseTypeName,
						CreatedBy:       sess.UserID,
					})
				}
			}
		}
		serverGrossPaise += p.RoundOffPaise
		if p.TotalGrossINR > 0 && !p.ConfirmTotalMismatch {
			billedGrossPaise := int64(math.Round(p.TotalGrossINR * 100))
			diff := serverGrossPaise - billedGrossPaise
			if diff < 0 {
				diff = -diff
			}
			if diff > 100 {
				return models.ApproveGmailSubProposalResult{}, fmt.Errorf(
					"GSTR-2B total mismatch: server-computed total ₹%.2f differs from billed total ₹%.2f by ₹%.2f (> ₹1.00); review line items/expense type mapping or check Confirm Total Mismatch to proceed",
					float64(serverGrossPaise)/100.0,
					float64(billedGrossPaise)/100.0,
					float64(diff)/100.0,
				)
			}
		}

		expReq := models.ExpenseInvoiceRequest{
			ShipmentID:            strings.TrimSpace(p.MatchedShipmentID),
			ServiceProviderID:     strings.TrimSpace(p.ProviderID),
			InvoiceNo:             strings.TrimSpace(p.VendorInvoiceNo),
			InvoiceDate:           strings.TrimSpace(p.VendorInvoiceDate),
			Currency:              "INR",
			IsPaidByClearingAgent: p.IsReimbursement,
			ClearingAgentID:       strings.TrimSpace(p.ClearingAgentID),
			CHAReimburseInvoiceNo: strings.TrimSpace(p.CHAReimburseInvoiceNo),
			CHAReimburseInvoiceDate: strings.TrimSpace(p.CHAReimburseInvoiceDate),
			RoundOffPaise:         p.RoundOffPaise,
			Remarks:               strings.TrimSpace(p.Remarks),
			IdempotencyKey:        "gmail-prop-" + propID,
			Lines:                 reqLines,
		}
		createdInv, cErr := expensesSvc.CreateExpenseInvoice(expReq)
		if cErr != nil {
			return models.ApproveGmailSubProposalResult{}, gmailErr("stage expense invoice", cErr)
		}
		entityType = "EXPENSE_INVOICE"
		entityID = createdInv.ID

		// Durably persist every source PDF/attachment into expense_attachments BEFORE encrypted blob wipe.
		if len(decryptedAtts) > 0 && len(createdInv.Lines) > 0 {
			for _, att := range decryptedAtts {
				b64 := base64.StdEncoding.EncodeToString(att.PlainBytes)
				if _, upErr := expensesSvc.UploadAttachment(createdInv.Lines[0].ID, att.Filename, att.MimeType, b64); upErr != nil {
					return models.ApproveGmailSubProposalResult{}, gmailErr("persist expense attachment", upErr)
				}
			}
		}

	case proposalActionStageBOE:
		if boeSvc == nil {
			return models.ApproveGmailSubProposalResult{}, gmailErr("BOE service is not configured", nil)
		}
		var p models.GmailBOEStagePayload
		if err := json.Unmarshal([]byte(payloadJSON), &p); err != nil {
			return models.ApproveGmailSubProposalResult{}, gmailErr("invalid BOE payload", err)
		}
		beNum := strings.TrimSpace(p.BENumber)
		beDt := strings.TrimSpace(p.BEDate)
		port := strings.TrimSpace(p.PortCode)
		if beNum == "" || beDt == "" || port == "" {
			return models.ApproveGmailSubProposalResult{}, gmailErr("BE number, BE date (YYYY-MM-DD), and port code are all required (no defaults fabricated)", nil)
		}
		totalDuty := p.TotalDuty
		if totalDuty <= 0 {
			totalDuty = p.BCDAmount + p.SWSAmount + p.IGSTAmount
		}

		// On retry after a partial failure, reuse the BOE this same proposal already created.
		var reusedBOEID string
		if prevEntityType == "BOE" && strings.TrimSpace(prevEntityID) != "" {
			_ = db.QueryRowContext(ctx, `SELECT id FROM boe_details WHERE id = ? AND deleted_at IS NULL LIMIT 1`, strings.TrimSpace(prevEntityID)).Scan(&reusedBOEID)
		}

		// Never silently overwrite an existing active BOE!
		var existingBOEID string
		if reusedBOEID == "" {
			_ = db.QueryRowContext(ctx,
				`SELECT id FROM boe_details WHERE be_number = ? AND be_date = ? AND deleted_at IS NULL LIMIT 1`,
				beNum, beDt,
			).Scan(&existingBOEID)
		}

		var targetBOEID string
		if reusedBOEID != "" {
			targetBOEID = reusedBOEID
		} else if existingBOEID != "" {
			if !p.AllowLinkExisting {
				return models.ApproveGmailSubProposalResult{}, fmt.Errorf(
					"active BOE %s (%s) already exists (%s); open BOE Registry to edit instead of overwriting, or explicitly enable Link Existing",
					beNum, beDt, existingBOEID,
				)
			}
			targetBOEID = existingBOEID
		}

		// Pre-flight shipment validation BEFORE boeSvc.Create so a frozen/conflicting shipment never leaves an orphan BOE.
		if shipID := strings.TrimSpace(p.MatchedShipmentID); shipID != "" {
			var curBOEID string
			var isFrozen bool
			if qErr := db.QueryRowContext(ctx, `SELECT COALESCE(boe_id, ''), COALESCE(is_frozen, 0) FROM shipments WHERE id = ? AND deleted_at IS NULL`, shipID).Scan(&curBOEID, &isFrozen); qErr != nil {
				return models.ApproveGmailSubProposalResult{}, gmailErr(fmt.Sprintf("load shipment %s", shipID), qErr)
			}
			if isFrozen {
				return models.ApproveGmailSubProposalResult{}, fmt.Errorf("shipment %s is frozen and cannot be linked to a BOE", shipID)
			}
			if curBOEID != "" && (targetBOEID == "" || curBOEID != targetBOEID) {
				return models.ApproveGmailSubProposalResult{}, fmt.Errorf("shipment %s is already linked to a different BOE (%s)", shipID, curBOEID)
			}
		}

		if targetBOEID != "" {
			entityID = targetBOEID
		} else {
			createdBOE, bErr := boeSvc.Create(models.BOEDetailInput{
				BENumber:             beNum,
				BEDate:               beDt,
				Location:             port,
				TotalAssessmentValue: p.AssessableValue,
				DutyAmount:           totalDuty,
				ChallanNumber:        strings.TrimSpace(p.ChallanNumber),
				BOEStage:             "FIRST_COPY",
			})
			if bErr != nil {
				return models.ApproveGmailSubProposalResult{}, gmailErr("create BOE record", bErr)
			}
			entityID = createdBOE.ID
			// Immediately record created BOE on the proposal so retries reuse it instead of failing with "already exists".
			_, _ = db.ExecContext(ctx,
				`UPDATE gmail_agent_proposals SET approved_entity_type = 'BOE', approved_entity_id = ?, updated_at = ? WHERE id = ?`,
				entityID, now, propID,
			)
		}
		entityType = "BOE"

		// Link shipments.boe_id when a shipment was matched (with frozen & conflict checks + audit).
		if shipID := strings.TrimSpace(p.MatchedShipmentID); shipID != "" {
			if lErr := transactions.WithinTx(ctx, db, func(tx *sql.Tx) error {
				var curBOEID string
				var isFrozen bool
				qErr := tx.QueryRowContext(ctx, `SELECT COALESCE(boe_id, ''), COALESCE(is_frozen, 0) FROM shipments WHERE id = ? AND deleted_at IS NULL`, shipID).Scan(&curBOEID, &isFrozen)
				if qErr != nil {
					return fmt.Errorf("load shipment %s: %w", shipID, qErr)
				}
				if isFrozen {
					return fmt.Errorf("shipment %s is frozen and cannot be linked to a BOE", shipID)
				}
				if curBOEID != "" && curBOEID != entityID {
					return fmt.Errorf("shipment %s is already linked to a different BOE (%s)", shipID, curBOEID)
				}
				if _, uErr := tx.ExecContext(ctx, `UPDATE shipments SET boe_id = ? WHERE id = ? AND deleted_at IS NULL`, entityID, shipID); uErr != nil {
					return uErr
				}
				if s.audit != nil {
					return s.audit.RecordTableAuditTx(tx, "shipments", shipID, "UPDATE", sess.UserID,
						map[string]any{"boeId": curBOEID},
						map[string]any{"boeId": entityID},
						map[string]any{"source": "gmail_agent_v2", "proposalId": propID},
					)
				}
				return nil
			}); lErr != nil {
				return models.ApproveGmailSubProposalResult{}, gmailErr("link BOE to shipment", lErr)
			}
		}

		// Durably persist every decrypted BOE PDF into boe_attachments BEFORE encrypted blob wipe (idempotent on retry).
		for _, att := range decryptedAtts {
			var attExists int
			_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM boe_attachments WHERE boe_id = ? AND file_name = ?`, entityID, att.Filename).Scan(&attExists)
			if attExists > 0 {
				continue
			}
			if _, aErr := boeSvc.SaveAttachmentWithCategory("", entityID, "FIRST_COPY", att.Filename, att.PlainBytes); aErr != nil {
				return models.ApproveGmailSubProposalResult{}, gmailErr("persist BOE attachment", aErr)
			}
		}

	case proposalActionDraftCustomsReply:
		// Never auto-send email — mark reviewed/approved after operator copies or exports the draft.
		entityType = "CUSTOMS_REPLY"
		entityID = propID

	case proposalActionStagePayment:
		if paymentPOSvc == nil {
			return models.ApproveGmailSubProposalResult{}, gmailErr("payment & PO service is not configured", nil)
		}
		var p models.GmailPaymentStagePayload
		if err := json.Unmarshal([]byte(payloadJSON), &p); err != nil {
			return models.ApproveGmailSubProposalResult{}, gmailErr("invalid payment advice payload", err)
		}
		curr := strings.ToUpper(strings.TrimSpace(p.Currency))
		if curr == "" {
			return models.ApproveGmailSubProposalResult{}, gmailErr("payment currency is required", nil)
		}
		if strings.TrimSpace(p.SupplierID) == "" || p.Amount <= 0 {
			return models.ApproveGmailSubProposalResult{}, gmailErr("supplier and positive amount are required to stage a payment", nil)
		}
		if strings.TrimSpace(p.PaymentDate) == "" {
			return models.ApproveGmailSubProposalResult{}, gmailErr("payment date (YYYY-MM-DD) is required", nil)
		}
		fx := p.ExchangeRate
		if curr == "INR" {
			fx = 1.0
		} else if fx <= 0 || fx == 1.0 {
			return models.ApproveGmailSubProposalResult{}, fmt.Errorf("valid exchange rate (> 0, not 1.0) is required for %s payment", curr)
		}
		invID := strings.TrimSpace(p.MatchedInvoiceID)
		poID := strings.TrimSpace(p.MatchedPOID)
		if invID == "" && poID == "" {
			return models.ApproveGmailSubProposalResult{}, gmailErr("payment must be allocated to a matched Invoice ID or Purchase Order ID", nil)
		}
		payType := strings.ToUpper(strings.TrimSpace(p.PaymentType))
		if payType == "" {
			if invID != "" {
				payType = "SINGLE_INVOICE"
			} else {
				payType = "PO_ADVANCE"
			}
		}
		mode := strings.ToUpper(strings.TrimSpace(p.PaymentMode))
		if mode == "" {
			mode = "TT"
		}
		// Idempotency check: never create a duplicate payment on retry after a partial failure.
		var existingPayID string
		if prevEntityType == "PAYMENT" && strings.TrimSpace(prevEntityID) != "" {
			_ = db.QueryRowContext(ctx, `SELECT id FROM payments WHERE id = ? AND deleted_at IS NULL LIMIT 1`, strings.TrimSpace(prevEntityID)).Scan(&existingPayID)
		}
		if existingPayID == "" {
			_ = db.QueryRowContext(ctx,
				`SELECT id FROM payments WHERE notes LIKE ? AND deleted_at IS NULL AND status != 'CANCELLED' LIMIT 1`,
				"%(proposal "+propID+")%",
			).Scan(&existingPayID)
		}

		if existingPayID != "" {
			entityID = existingPayID
		} else {
			payIn := models.PaymentInput{
				PaymentDate:     strings.TrimSpace(p.PaymentDate),
				SupplierID:      strings.TrimSpace(p.SupplierID),
				PaymentType:     payType,
				PaymentMode:     mode,
				Currency:        curr,
				ExchangeRate:    fx,
				TotalAmount:     p.Amount,
				BankName:        strings.TrimSpace(p.BankName),
				ReferenceNumber: strings.TrimSpace(p.ReferenceNumber),
				Notes:           "Staged via Gmail AI Agent 2.0 (proposal " + propID + ")",
				Allocations: []models.PaymentAllocationInput{{
					POID:          poID,
					POMilestoneID: strings.TrimSpace(p.MatchedMilestoneID),
					InvoiceID:     invID,
					GrossAmount:   p.Amount,
				}},
			}
			createdPay, pErr := paymentPOSvc.CreatePayment(payIn)
			if pErr != nil {
				return models.ApproveGmailSubProposalResult{}, gmailErr("create payment voucher", pErr)
			}
			entityID = createdPay.ID
			// Immediately persist created payment ID on the proposal so retries stay idempotent.
			_, _ = db.ExecContext(ctx,
				`UPDATE gmail_agent_proposals SET approved_entity_type = 'PAYMENT', approved_entity_id = ?, updated_at = ? WHERE id = ?`,
				entityID, now, propID,
			)
		}
		entityType = "PAYMENT"

	case proposalActionAttachCompliance:
		if boeSvc == nil {
			return models.ApproveGmailSubProposalResult{}, gmailErr("BOE service is not configured", nil)
		}
		var p models.GmailComplianceAttachPayload
		if err := json.Unmarshal([]byte(payloadJSON), &p); err != nil {
			return models.ApproveGmailSubProposalResult{}, gmailErr("invalid compliance doc payload", err)
		}
		if len(decryptedAtts) == 0 {
			return models.ApproveGmailSubProposalResult{}, gmailErr("no decrypted compliance attachment is available to save", nil)
		}
		boeID := strings.TrimSpace(p.MatchedBOEID)
		var calcID string
		if boeID == "" && strings.TrimSpace(p.MatchedShipmentID) != "" {
			_ = db.QueryRowContext(ctx, `SELECT COALESCE(boe_id, '') FROM shipments WHERE id = ? AND deleted_at IS NULL`, strings.TrimSpace(p.MatchedShipmentID)).Scan(&boeID)
			_ = db.QueryRowContext(ctx, `SELECT id FROM boe_calculations WHERE shipment_id = ? AND deleted_at IS NULL ORDER BY created_at DESC, id DESC LIMIT 1`, strings.TrimSpace(p.MatchedShipmentID)).Scan(&calcID)
		}
		if boeID == "" && calcID == "" {
			return models.ApproveGmailSubProposalResult{}, gmailErr("link or create a BOE on this shipment before attaching compliance documents", nil)
		}
		docKind := strings.ToUpper(strings.TrimSpace(p.DocumentKind))
		if docKind == "" {
			docKind = "OTHER"
		}
		docCat := "OTHER"
		if docKind == "BL" {
			docCat = "DO_COPY"
		}
		var lastAttID string
		for _, att := range decryptedAtts {
			fname := att.Filename
			prefix := docKind + "_"
			if !strings.HasPrefix(strings.ToUpper(fname), prefix) {
				fname = prefix + fname
			}
			saved, sErr := boeSvc.SaveAttachmentWithCategory(calcID, boeID, docCat, fname, att.PlainBytes)
			if sErr != nil {
				return models.ApproveGmailSubProposalResult{}, gmailErr("persist compliance attachment", sErr)
			}
			lastAttID = saved.ID
		}
		entityType = "BOE_ATTACHMENT"
		entityID = lastAttID

	default:
		return models.ApproveGmailSubProposalResult{}, gmailErr(fmt.Sprintf("unsupported sub-proposal action %q", action), nil)
	}

	// Atomically finalize proposal status with strict WHERE guard to block any concurrent double-approve.
	if txErr := transactions.WithinTx(ctx, db, func(tx *sql.Tx) error {
		res, uErr := tx.ExecContext(ctx, `
			UPDATE gmail_agent_proposals
			SET approval_status = ?,
			    sub_payload_json = ?,
			    approved_entity_type = ?,
			    approved_entity_id = ?,
			    reviewed_by = ?,
			    reviewed_at = ?,
			    updated_at = ?
			WHERE id = ? AND approval_status IN (?, ?)`,
			approvalApproved, payloadJSON, entityType, entityID, sess.UserID, now, now,
			propID, approvalPendingReview, approvalNeedsMasterData,
		)
		if uErr != nil {
			return gmailErr("mark sub-proposal approved", uErr)
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return gmailErr("proposal was already processed concurrently", nil)
		}

		if cErr := clearAttachmentPayloadsIfTerminalTx(ctx, tx, emailID); cErr != nil {
			return cErr
		}
		if s.audit != nil {
			_ = s.audit.RecordTableAuditTx(tx, "gmail_agent_proposals", propID, "APPROVE", sess.UserID,
				map[string]any{"approvalStatus": curStatus},
				map[string]any{"approvalStatus": approvalApproved, "approvedEntityType": entityType, "approvedEntityId": entityID},
				map[string]any{"emailId": emailID, "proposalAction": action},
			)
		}
		return nil
	}); txErr != nil {
		return models.ApproveGmailSubProposalResult{}, txErr
	}

	// Record vendor memory correction events outside the commit tx (never blocks approval).
	var outcomes []models.AICorrectionOutcome
	if vm != nil {
		for _, ci := range correctionInputs {
			if out, cErr := vm.RecordCorrectionEvent(ci); cErr == nil && out.EventID != "" {
				outcomes = append(outcomes, out)
			}
		}
	}

	detail, dErr := loadProposalDetail(ctx, db, propID)
	if dErr != nil {
		return models.ApproveGmailSubProposalResult{}, dErr
	}
	s.emitEvent(eventGmailProposalsUpdated, map[string]any{"proposalId": propID, "emailId": emailID})
	return models.ApproveGmailSubProposalResult{
		Detail:             detail,
		ApprovedEntityType: entityType,
		ApprovedEntityID:   entityID,
		CorrectionOutcomes: outcomes,
	}, nil
}
