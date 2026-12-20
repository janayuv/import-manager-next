package gmail_agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/transactions"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/security"
	"github.com/janayuv/import-manager-next/backend/validation"
)

var allowedApprovalStatuses = map[string]bool{
	approvalPendingReview:   true,
	approvalNeedsMasterData: true,
	approvalApproved:        true,
	approvalRejected:        true,
	approvalIgnored:         true,
	approvalObsolete:        true,
}

var allowedShipmentStatuses = map[string]string{
	"docs-rcvd":           "docs-rcvd",
	"docu-received":       "docs-rcvd",
	"in-transit":          "in-transit",
	"customs-clearance":   "customs-clearance",
	"ready-dly":           "ready-dly",
	"in-warehouse":        "in-warehouse",
	"partially-delivered": "partially-delivered",
	"delivered":           "delivered",
	"cancelled":           "cancelled",
	"finalized":           "finalized",
	"closed":              "closed",
	"completed":           "completed",
}

var allowedProposalDOStatuses = map[string]bool{
	"PENDING":      true,
	"HOLD_CHARGES": true,
	"RELEASED":     true,
	"NOT_REQUIRED": true,
}

type validatedApproveLine struct {
	Item            itemMasterMatch
	Quantity        float64
	UnitPrice       float64
	DutyPercent     float64
	SWSPercent      float64
	IGSTPercent     float64
	ContainerNumber string
}

// ListProposals returns staged Gmail proposals filtered by statusFilter (ALL, NEEDS_ACTION, REJECTED_IGNORED, or specific status).
func (s *Service) ListProposals(statusFilter string) ([]models.GmailProposalSummary, error) {
	if _, err := s.security.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}
	db := s.activeDB()
	if db == nil {
		return nil, gmailErr("database handle unavailable", nil)
	}

	whereClause, args := buildProposalStatusFilter(statusFilter)
	query := `
		SELECT p.id, p.email_id, e.gmail_message_id, e.subject, e.from_header, e.forwarded_from, e.received_at,
		       p.proposal_action, p.doc_category, p.approval_status,
		       p.matched_shipment_id, COALESCE(p.approved_shipment_id, ''), p.match_reason,
		       p.resolved_supplier_id, COALESCE(sup.supplier_name, ''),
		       COALESCE(shp.invoice_number, ''), COALESCE(shp.bl_awb_number, ''),
		       p.extracted_json, p.diff_json, p.missing_masters_json,
		       (SELECT COUNT(*) FROM gmail_agent_attachments a WHERE a.email_id = p.email_id) AS attachment_count,
		       p.proposal_seq,
		       (SELECT COUNT(*) FROM gmail_agent_proposals ps WHERE ps.email_id = p.email_id AND ps.approval_status <> 'OBSOLETE') AS sibling_count,
		       COALESCE(p.source_attachment_ids_json, '[]'),
		       COALESCE(p.approved_entity_type, ''),
		       COALESCE(p.approved_entity_id, ''),
		       COALESCE(p.applied_vendor_rules_json, '[]'),
		       p.model_used, p.created_at, p.updated_at
		FROM gmail_agent_proposals p
		INNER JOIN gmail_agent_emails e ON e.id = p.email_id
		LEFT JOIN suppliers sup ON sup.id = p.resolved_supplier_id AND sup.deleted_at IS NULL
		LEFT JOIN shipments shp ON shp.id = p.approved_shipment_id AND shp.deleted_at IS NULL`
	if whereClause != "" {
		query += " WHERE " + whereClause
	}
	query += " ORDER BY e.received_at DESC, p.created_at DESC, p.id DESC"

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, gmailErr("list proposals", err)
	}
	defer rows.Close()

	out := make([]models.GmailProposalSummary, 0)
	for rows.Next() {
		var (
			item               models.GmailProposalSummary
			matchedShipmentID  sql.NullString
			approvedShipmentID string
			resolvedSupplierID sql.NullString
			resolvedSupName    sql.NullString
			approvedInv        string
			approvedBL         string
			extractedRaw       string
			diffRaw            string
			missingRaw         string
			srcAttRaw          string
			appliedRulesRaw    string
		)
		if scanErr := rows.Scan(
			&item.ID, &item.EmailID, &item.GmailMessageID, &item.Subject, &item.FromHeader, &item.ForwardedFrom, &item.ReceivedAt,
			&item.ProposalAction, &item.DocCategory, &item.ApprovalStatus,
			&matchedShipmentID, &approvedShipmentID, &item.MatchReason,
			&resolvedSupplierID, &resolvedSupName,
			&approvedInv, &approvedBL,
			&extractedRaw, &diffRaw, &missingRaw,
			&item.AttachmentCount,
			&item.ProposalSeq, &item.SiblingCount, &srcAttRaw,
			&item.ApprovedEntityType, &item.ApprovedEntityID, &appliedRulesRaw,
			&item.ModelUsed, &item.CreatedAt, &item.UpdatedAt,
		); scanErr != nil {
			return nil, gmailErr("scan proposal summary", scanErr)
		}
		if strings.TrimSpace(srcAttRaw) != "" {
			_ = json.Unmarshal([]byte(srcAttRaw), &item.SourceAttachmentIDs)
		}
		if strings.TrimSpace(appliedRulesRaw) != "" {
			var refs []models.AppliedVendorRuleRef
			if json.Unmarshal([]byte(appliedRulesRaw), &refs) == nil {
				item.AppliedRuleCount = len(refs)
			}
		}
		item.MatchedShipmentID = matchedShipmentID.String
		item.ApprovedShipmentID = strings.TrimSpace(approvedShipmentID)
		item.ResolvedSupplierID = resolvedSupplierID.String
		item.ResolvedSupplierName = resolvedSupName.String

		if strings.TrimSpace(extractedRaw) != "" {
			var ext models.GmailExtractedPayload
			if json.Unmarshal([]byte(extractedRaw), &ext) == nil {
				item.ExtractedSupplier = ext.SupplierName
				item.InvoiceNumber = ext.InvoiceNumber
				item.BLAWBNumber = ext.BLAWBNumber
			}
		}
		if strings.TrimSpace(item.InvoiceNumber) == "" && strings.TrimSpace(approvedInv) != "" {
			item.InvoiceNumber = strings.TrimSpace(approvedInv)
		}
		if strings.TrimSpace(item.BLAWBNumber) == "" && strings.TrimSpace(approvedBL) != "" {
			item.BLAWBNumber = strings.TrimSpace(approvedBL)
		}
		if strings.TrimSpace(diffRaw) != "" {
			var diff models.GmailProposalDiff
			if json.Unmarshal([]byte(diffRaw), &diff) == nil {
				item.BlockedReason = diff.BlockedReason
			}
		}
		if strings.TrimSpace(missingRaw) != "" {
			var missing models.GmailMissingMastersAlert
			if json.Unmarshal([]byte(missingRaw), &missing) == nil {
				item.HasMissingMasters = missing.HasMissing
			}
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, gmailErr("iterate proposal summaries", err)
	}
	annotateDuplicateWarnings(context.Background(), db, out)
	return out, nil
}

func buildProposalStatusFilter(raw string) (string, []any) {
	f := strings.ToUpper(strings.TrimSpace(raw))
	switch f {
	case "", "ALL":
		return "", nil
	case "NEEDS_ACTION":
		return "p.approval_status IN (?, ?)", []any{approvalPendingReview, approvalNeedsMasterData}
	case "REJECTED_IGNORED":
		return "p.approval_status IN (?, ?)", []any{approvalRejected, approvalIgnored}
	default:
		if strings.Contains(f, ",") {
			parts := strings.Split(f, ",")
			var placeholders []string
			var args []any
			for _, part := range parts {
				st := strings.TrimSpace(part)
				if allowedApprovalStatuses[st] {
					placeholders = append(placeholders, "?")
					args = append(args, st)
				}
			}
			if len(placeholders) > 0 {
				return "p.approval_status IN (" + strings.Join(placeholders, ",") + ")", args
			}
		}
		if allowedApprovalStatuses[f] {
			return "p.approval_status = ?", []any{f}
		}
		return "1 = 0", nil
	}
}

// GetProposalDetail loads the full email, attachment metadata, extracted payload, diff, and master state for one proposal.
func (s *Service) GetProposalDetail(proposalID string) (models.GmailProposalDetail, error) {
	if _, err := s.security.RequirePermission(security.PermDataRead); err != nil {
		return models.GmailProposalDetail{}, err
	}
	cleanID := strings.TrimSpace(proposalID)
	if cleanID == "" {
		return models.GmailProposalDetail{}, gmailErr("proposalId is required", nil)
	}
	db := s.activeDB()
	if db == nil {
		return models.GmailProposalDetail{}, gmailErr("database handle unavailable", nil)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return loadProposalDetail(ctx, db, cleanID)
}

// GetPendingCount returns queue counts for navigation badges and Gmail Inbox tabs.
func (s *Service) GetPendingCount() (models.GmailSyncCounts, error) {
	if _, err := s.security.RequirePermission(security.PermDataRead); err != nil {
		return models.GmailSyncCounts{}, err
	}
	db := s.activeDB()
	if db == nil {
		return models.GmailSyncCounts{}, gmailErr("database handle unavailable", nil)
	}

	var counts models.GmailSyncCounts
	err := db.QueryRow(`
		SELECT
			COALESCE(SUM(CASE WHEN approval_status = ? THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN approval_status = ? THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN approval_status = ? THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN approval_status = ? THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN approval_status = ? THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN approval_status = ? THEN 1 ELSE 0 END), 0)
		FROM gmail_agent_proposals`,
		approvalPendingReview,
		approvalNeedsMasterData,
		approvalApproved,
		approvalRejected,
		approvalIgnored,
		approvalObsolete,
	).Scan(
		&counts.PendingReview,
		&counts.NeedsMasterData,
		&counts.ApprovedCount,
		&counts.RejectedCount,
		&counts.IgnoredCount,
		&counts.ObsoleteCount,
	)
	if err != nil {
		return models.GmailSyncCounts{}, gmailErr("count proposals", err)
	}
	counts.NeedsActionTotal = counts.PendingReview + counts.NeedsMasterData

	if err := db.QueryRow(`
		SELECT COUNT(*)
		FROM gmail_agent_emails
		WHERE processing_status = ?`,
		emailStatusPendingPrep,
	).Scan(&counts.PendingPrepEmails); err != nil {
		return models.GmailSyncCounts{}, gmailErr("count pending prep emails", err)
	}

	return counts, nil
}

// RejectProposal marks a staged proposal as REJECTED, clears encrypted attachment payloads, and records an audit entry.
func (s *Service) RejectProposal(proposalID, reason string) (models.GmailProposalDetail, error) {
	return s.markProposalTerminalStatus(proposalID, approvalRejected, strings.TrimSpace(reason))
}

// IgnoreProposal marks a staged proposal and its email as IGNORED, clears encrypted attachment payloads, and records an audit entry.
func (s *Service) IgnoreProposal(proposalID string) (models.GmailProposalDetail, error) {
	return s.markProposalTerminalStatus(proposalID, approvalIgnored, "")
}

func (s *Service) markProposalTerminalStatus(proposalID, targetStatus, reason string) (models.GmailProposalDetail, error) {
	sess, err := s.security.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.GmailProposalDetail{}, err
	}
	if s.isRestoring() {
		return models.GmailProposalDetail{}, connection.ErrRestoreInProgress
	}
	cleanID := strings.TrimSpace(proposalID)
	if cleanID == "" {
		return models.GmailProposalDetail{}, gmailErr("proposalId is required", nil)
	}
	db := s.activeDB()
	if db == nil {
		return models.GmailProposalDetail{}, gmailErr("database handle unavailable", nil)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var emailID string
	now := time.Now().UTC().Format(time.RFC3339)

	if err := transactions.WithinTx(ctx, db, func(tx *sql.Tx) error {
		var currentStatus string
		qErr := tx.QueryRowContext(ctx, `
			SELECT email_id, approval_status
			FROM gmail_agent_proposals
			WHERE id = ?`, cleanID,
		).Scan(&emailID, &currentStatus)
		if errors.Is(qErr, sql.ErrNoRows) {
			return gmailErr("proposal not found", nil)
		}
		if qErr != nil {
			return gmailErr("load proposal", qErr)
		}
		if currentStatus == approvalApproved {
			return gmailErr("approved proposals cannot be modified", nil)
		}

		if _, uErr := tx.ExecContext(ctx, `
			UPDATE gmail_agent_proposals
			SET approval_status = ?,
			    rejection_reason = ?,
			    reviewed_by = ?,
			    reviewed_at = ?,
			    updated_at = ?
			WHERE id = ?`,
			targetStatus, reason, sess.UserID, now, now, cleanID,
		); uErr != nil {
			return gmailErr("update proposal status", uErr)
		}

		if targetStatus == approvalIgnored {
			if eErr := recomputeEmailStatusTx(ctx, tx, emailID, now); eErr != nil {
				return gmailErr("recompute email status", eErr)
			}
		}

		if pErr := clearAttachmentPayloadsIfTerminalTx(ctx, tx, emailID); pErr != nil {
			return gmailErr("clear encrypted attachment payloads", pErr)
		}

		if s.audit != nil {
			auditAction := "REJECT"
			if targetStatus == approvalIgnored {
				auditAction = "IGNORE"
			}
			if aErr := s.audit.RecordTableAuditTx(tx, "gmail_agent_proposals", cleanID, auditAction, sess.UserID,
				map[string]any{"approvalStatus": currentStatus},
				map[string]any{"approvalStatus": targetStatus, "rejectionReason": reason},
				map[string]any{"emailId": emailID},
			); aErr != nil {
				return aErr
			}
		}
		return nil
	}); err != nil {
		return models.GmailProposalDetail{}, err
	}

	s.emitEvent(eventGmailProposalsUpdated, map[string]any{
		"proposalId":     cleanID,
		"emailId":        emailID,
		"approvalStatus": targetStatus,
	})
	return loadProposalDetail(ctx, db, cleanID)
}

// ApproveProposal validates Supplier & Item Masters (enforcing Item Master HSN/duty rates),
// commits shipment/container/draft-invoice mutations inside one atomic SQLCipher transaction,
// clears encrypted attachment payloads, records audit logs, and emits gmail:proposals_updated.
func (s *Service) ApproveProposal(in models.ApproveGmailProposalInput) (models.GmailProposalDetail, error) {
	sess, err := s.security.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.GmailProposalDetail{}, err
	}
	if s.isRestoring() {
		return models.GmailProposalDetail{}, connection.ErrRestoreInProgress
	}

	cleanProposalID := strings.TrimSpace(in.ProposalID)
	if cleanProposalID == "" {
		return models.GmailProposalDetail{}, gmailErr("proposalId is required", nil)
	}
	db := s.activeDB()
	if db == nil {
		return models.GmailProposalDetail{}, gmailErr("database handle unavailable", nil)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var (
		emailID            string
		approvedShipmentID string
		approvedInvoiceID  string
	)
	now := time.Now().UTC().Format(time.RFC3339)

	if err := transactions.WithinTx(ctx, db, func(tx *sql.Tx) error {
		var (
			proposalAction     string
			matchedShipmentID  sql.NullString
			resolvedSupplierID sql.NullString
			extractedRaw       string
			approvalStatus     string
		)
		qErr := tx.QueryRowContext(ctx, `
			SELECT email_id, proposal_action, matched_shipment_id, resolved_supplier_id, extracted_json, approval_status
			FROM gmail_agent_proposals
			WHERE id = ?`, cleanProposalID,
		).Scan(&emailID, &proposalAction, &matchedShipmentID, &resolvedSupplierID, &extractedRaw, &approvalStatus)
		if errors.Is(qErr, sql.ErrNoRows) {
			return gmailErr("proposal not found", nil)
		}
		if qErr != nil {
			return gmailErr("load proposal", qErr)
		}

		switch approvalStatus {
		case approvalApproved:
			return gmailErr("proposal is already approved", nil)
		case approvalRejected, approvalIgnored:
			return gmailErr("rejected or ignored proposals cannot be approved", nil)
		}
		if proposalAction == proposalActionNoAction {
			return gmailErr("NO_ACTION proposals cannot be approved; ignore instead", nil)
		}

		// Re-validate SupplierID against active suppliers inside transaction.
		supplierID := strings.TrimSpace(in.SupplierID)
		if supplierID == "" {
			supplierID = strings.TrimSpace(resolvedSupplierID.String)
		}
		var matchedSh *matchedShipmentRecord
		if proposalAction == proposalActionUpdate {
			sid := strings.TrimSpace(matchedShipmentID.String)
			if sid == "" {
				return gmailErr("matched_shipment_id is missing for UPDATE_SHIPMENT proposal", nil)
			}
			sh, shErr := loadActiveShipmentByID(ctx, tx, sid)
			if errors.Is(shErr, sql.ErrNoRows) {
				return gmailErr(fmt.Sprintf("matched shipment %q no longer exists", sid), nil)
			}
			if shErr != nil {
				return gmailErr("load matched shipment", shErr)
			}
			blockedReason, blkErr := checkShipmentBlockedReason(ctx, tx, sh)
			if blkErr != nil {
				return gmailErr("check shipment protection", blkErr)
			}
			if blockedReason != "" {
				return gmailErr(blockedReason, nil)
			}
			matchedSh = &sh
			if supplierID == "" {
				supplierID = strings.TrimSpace(sh.SupplierID)
			}
		}

		if supplierID == "" {
			return gmailErr("supplierId is required", nil)
		}
		var activeSupName string
		if supErr := tx.QueryRowContext(ctx, `
			SELECT supplier_name
			FROM suppliers
			WHERE id = ? AND deleted_at IS NULL AND is_active = 1
			LIMIT 1`, supplierID,
		).Scan(&activeSupName); errors.Is(supErr, sql.ErrNoRows) {
			return gmailErr(fmt.Sprintf("supplier %q not found or inactive in Supplier Master", supplierID), nil)
		} else if supErr != nil {
			return gmailErr("validate supplier master", supErr)
		}

		// Strictly re-validate every invoice line ItemID against active items and pull HSN/duty/master_unit_price from items.
		validatedLines, lineErr := validateApproveLinesTx(ctx, tx, in.InvoiceLines)
		if lineErr != nil {
			return lineErr
		}

		var containerIDByNorm map[string]string
		switch proposalAction {
		case proposalActionCreate:
			createdSID, contMap, crErr := s.executeCreateShipmentTx(ctx, tx, sess.UserID, supplierID, in, now)
			if crErr != nil {
				return crErr
			}
			approvedShipmentID = createdSID
			containerIDByNorm = contMap

		case proposalActionUpdate:
			contMap, updErr := s.executeUpdateShipmentTx(ctx, tx, sess.UserID, *matchedSh, in, now)
			if updErr != nil {
				return updErr
			}
			approvedShipmentID = matchedSh.ID
			containerIDByNorm = contMap

		default:
			return gmailErr(fmt.Sprintf("unsupported proposal action %q", proposalAction), nil)
		}

		// Create Draft invoice + invoice_line_items when requested and no active invoice already exists on the shipment.
		if in.CreateDraftInvoice && len(validatedLines) > 0 {
			var existingInvID string
			invCheckErr := tx.QueryRowContext(ctx, `
				SELECT id
				FROM invoices
				WHERE shipment_id = ? AND deleted_at IS NULL
				ORDER BY id DESC
				LIMIT 1`, approvedShipmentID,
			).Scan(&existingInvID)
			if invCheckErr != nil && !errors.Is(invCheckErr, sql.ErrNoRows) {
				return gmailErr("check existing shipment invoice", invCheckErr)
			}
			if errors.Is(invCheckErr, sql.ErrNoRows) || existingInvID == "" {
				invID, invErr := s.createDraftInvoiceTx(ctx, tx, sess.UserID, approvedShipmentID, validatedLines, containerIDByNorm)
				if invErr != nil {
					return invErr
				}
				approvedInvoiceID = invID
			}
		}

		// Refresh stored extracted payload headers and lines with verified approval inputs and Item Master data
		// so both detail views and queue summary cards reflect the committed shipment truth.
		var extracted models.GmailExtractedPayload
		if strings.TrimSpace(extractedRaw) != "" {
			_ = json.Unmarshal([]byte(extractedRaw), &extracted)
		}
		syncApprovedPayloadFields(&extracted, in, matchedSh, activeSupName)
		if len(validatedLines) > 0 {
			refreshed := make([]models.GmailExtractedLine, 0, len(validatedLines))
			for _, vl := range validatedLines {
				refreshed = append(refreshed, models.GmailExtractedLine{
					PartNumber:            vl.Item.PartNumber,
					Description:           vl.Item.Description,
					Unit:                  vl.Item.Unit,
					Quantity:              vl.Quantity,
					UnitPrice:             vl.UnitPrice,
					ContainerNumber:       vl.ContainerNumber,
					ItemID:                vl.Item.ID,
					MasterItemDescription: vl.Item.Description,
					MasterUnit:            vl.Item.Unit,
					HSNCode:               vl.Item.HSNCode,
					DutyPercent:           vl.DutyPercent,
					SWSPercent:            vl.SWSPercent,
					IGSTPercent:           vl.IGSTPercent,
					MasterUnitPrice:       vl.Item.UnitPrice,
					PriceDiverged:         vl.Item.UnitPrice > 0 && vl.UnitPrice > 0 && math.Abs(vl.UnitPrice-vl.Item.UnitPrice) > 0.0001,
					Matched:               true,
				})
			}
			extracted.Lines = refreshed
		}
		extractedBytes, err := json.Marshal(extracted)
		if err != nil {
			return gmailErr("marshal updated extracted payload", err)
		}

		if _, uErr := tx.ExecContext(ctx, `
			UPDATE gmail_agent_proposals
			SET approval_status = ?,
			    resolved_supplier_id = ?,
			    extracted_json = ?,
			    missing_masters_json = '{}',
			    approved_shipment_id = ?,
			    approved_invoice_id = ?,
			    reviewed_by = ?,
			    reviewed_at = ?,
			    updated_at = ?
			WHERE id = ?`,
			approvalApproved,
			supplierID,
			string(extractedBytes),
			approvedShipmentID,
			approvedInvoiceID,
			sess.UserID,
			now,
			now,
			cleanProposalID,
		); uErr != nil {
			return gmailErr("mark proposal approved", uErr)
		}

		if cErr := clearAttachmentPayloadsIfTerminalTx(ctx, tx, emailID); cErr != nil {
			return gmailErr("clear encrypted attachment payloads", cErr)
		}

		if s.audit != nil {
			if aErr := s.audit.RecordTableAuditTx(tx, "gmail_agent_proposals", cleanProposalID, "APPROVE", sess.UserID,
				map[string]any{"approvalStatus": approvalStatus},
				map[string]any{
					"approvalStatus":     approvalApproved,
					"approvedShipmentId": approvedShipmentID,
					"approvedInvoiceId":  approvedInvoiceID,
					"supplierId":         supplierID,
					"supplierName":       activeSupName,
				},
				map[string]any{"emailId": emailID, "proposalAction": proposalAction},
			); aErr != nil {
				return aErr
			}
		}
		return nil
	}); err != nil {
		return models.GmailProposalDetail{}, err
	}

	s.refreshOverlappingPendingProposals(ctx, db, sess.UserID, cleanProposalID, approvedShipmentID, in.InvoiceNumber, in.BLAWBNumber)

	s.emitEvent(eventGmailProposalsUpdated, map[string]any{
		"proposalId":         cleanProposalID,
		"emailId":            emailID,
		"approvalStatus":     approvalApproved,
		"approvedShipmentId": approvedShipmentID,
		"approvedInvoiceId":  approvedInvoiceID,
	})
	return loadProposalDetail(ctx, db, cleanProposalID)
}

func syncApprovedPayloadFields(
	extracted *models.GmailExtractedPayload,
	in models.ApproveGmailProposalInput,
	matchedSh *matchedShipmentRecord,
	activeSupName string,
) {
	if extracted == nil {
		return
	}
	if strings.TrimSpace(extracted.SupplierName) == "" && strings.TrimSpace(activeSupName) != "" {
		extracted.SupplierName = strings.TrimSpace(activeSupName)
	}
	setIfNonEmpty := func(dst *string, val, fallback string) {
		if trimmed := strings.TrimSpace(val); trimmed != "" {
			*dst = trimmed
			return
		}
		if strings.TrimSpace(*dst) == "" && strings.TrimSpace(fallback) != "" {
			*dst = strings.TrimSpace(fallback)
		}
	}
	setDateIfNonEmpty := func(dst *string, val, fallback string) {
		if trimmed := strings.TrimSpace(val); trimmed != "" {
			if norm, err := validation.NormalizeDate(trimmed); err == nil && norm != "" {
				*dst = norm
			} else {
				*dst = trimmed
			}
			return
		}
		if strings.TrimSpace(*dst) == "" && strings.TrimSpace(fallback) != "" {
			*dst = strings.TrimSpace(fallback)
		}
	}

	var fbInv, fbInvDate, fbBL, fbBLDate, fbVessel, fbFwd, fbCHA, fbDONum, fbDORel, fbDOSt, fbCat, fbInc, fbMode, fbType, fbStatus, fbCurr, fbETD, fbETA, fbRevETA, fbActETD, fbActETA string
	if matchedSh != nil {
		fbInv = matchedSh.InvoiceNumber
		fbInvDate = matchedSh.InvoiceDate
		fbBL = matchedSh.BLAWBNumber
		fbBLDate = matchedSh.BLAWBDate
		fbVessel = matchedSh.VesselName
		fbFwd = matchedSh.ForwarderName
		fbCHA = matchedSh.CHAName
		fbDONum = matchedSh.DONumber
		fbDORel = matchedSh.DOReleaseDate
		fbDOSt = matchedSh.DOStatus
		fbCat = matchedSh.GoodsCategory
		fbInc = matchedSh.Incoterm
		fbMode = matchedSh.ShipmentMode
		fbType = matchedSh.ShipmentType
		fbStatus = matchedSh.Status
		fbCurr = matchedSh.Currency
		fbETD = matchedSh.ETD
		fbETA = matchedSh.ETA
		fbRevETA = matchedSh.RevisedETA
		fbActETD = matchedSh.ActualETD
		fbActETA = matchedSh.ActualETA
	}

	setIfNonEmpty(&extracted.InvoiceNumber, in.InvoiceNumber, fbInv)
	setDateIfNonEmpty(&extracted.InvoiceDate, in.InvoiceDate, fbInvDate)
	setIfNonEmpty(&extracted.BLAWBNumber, in.BLAWBNumber, fbBL)
	setDateIfNonEmpty(&extracted.BLAWBDate, in.BLAWBDate, fbBLDate)
	setIfNonEmpty(&extracted.VesselName, in.VesselName, fbVessel)
	setIfNonEmpty(&extracted.ForwarderName, in.ForwarderName, fbFwd)
	setIfNonEmpty(&extracted.CHAName, in.CHAName, fbCHA)
	setIfNonEmpty(&extracted.DONumber, in.DONumber, fbDONum)
	setDateIfNonEmpty(&extracted.DOReleaseDate, in.DOReleaseDate, fbDORel)
	setIfNonEmpty(&extracted.DOStatus, strings.ToUpper(strings.TrimSpace(in.DOStatus)), fbDOSt)
	setIfNonEmpty(&extracted.GoodsCategory, in.GoodsCategory, fbCat)
	setIfNonEmpty(&extracted.Incoterm, strings.ToUpper(strings.TrimSpace(in.Incoterm)), fbInc)
	setIfNonEmpty(&extracted.ShipmentMode, in.ShipmentMode, fbMode)
	setIfNonEmpty(&extracted.ShipmentType, in.ShipmentType, fbType)
	if st, ok := normalizeAllowedShipmentStatus(in.Status); ok {
		extracted.Status = st
	} else {
		setIfNonEmpty(&extracted.Status, in.Status, fbStatus)
	}
	setIfNonEmpty(&extracted.Currency, strings.ToUpper(strings.TrimSpace(in.Currency)), fbCurr)
	setDateIfNonEmpty(&extracted.ETD, in.ETD, fbETD)
	setDateIfNonEmpty(&extracted.ETA, in.ETA, fbETA)
	setDateIfNonEmpty(&extracted.RevisedETA, in.RevisedETA, fbRevETA)
	setDateIfNonEmpty(&extracted.ActualETD, in.ActualETD, fbActETD)
	setDateIfNonEmpty(&extracted.ActualETA, in.ActualETA, fbActETA)

	if in.InvoiceValue > 0 {
		extracted.TotalValue = in.InvoiceValue
	}
	if in.GrossWeightKg > 0 {
		extracted.GrossWeightKg = in.GrossWeightKg
	}
	if len(in.Containers) > 0 {
		cleanConts, _ := normalizeProposalContainers(in.Containers, extracted.ShipmentType)
		if len(cleanConts) > 0 {
			extracted.Containers = cleanConts
		}
	}
}

func validateApproveLinesTx(ctx context.Context, tx *sql.Tx, lines []models.ApproveGmailInvoiceLineInput) ([]validatedApproveLine, error) {
	if len(lines) == 0 {
		return nil, nil
	}
	out := make([]validatedApproveLine, 0, len(lines))
	for i, ln := range lines {
		itemID := strings.TrimSpace(ln.ItemID)
		partNo := strings.TrimSpace(ln.PartNumber)
		if itemID == "" && partNo == "" {
			return nil, gmailErr(fmt.Sprintf("line %d: itemId or partNumber is required", i+1), nil)
		}
		if ln.Quantity <= 0 {
			return nil, gmailErr(fmt.Sprintf("line %d: quantity must be positive", i+1), nil)
		}
		if ln.UnitPrice < 0 {
			return nil, gmailErr(fmt.Sprintf("line %d: unitPrice cannot be negative", i+1), nil)
		}

		var item itemMasterMatch
		var err error
		if itemID != "" {
			err = tx.QueryRowContext(ctx, `
				SELECT id, part_number, item_description, unit, unit_price, hsn_code,
				       COALESCE(bcd, ''), COALESCE(sws, ''), COALESCE(igst, '')
				FROM items
				WHERE id = ? AND deleted_at IS NULL AND is_active = 1
				LIMIT 1`, itemID,
			).Scan(
				&item.ID, &item.PartNumber, &item.Description, &item.Unit, &item.UnitPrice, &item.HSNCode,
				&item.BCD, &item.SWS, &item.IGST,
			)
		} else {
			err = tx.QueryRowContext(ctx, `
				SELECT id, part_number, item_description, unit, unit_price, hsn_code,
				       COALESCE(bcd, ''), COALESCE(sws, ''), COALESCE(igst, '')
				FROM items
				WHERE LOWER(TRIM(part_number)) = LOWER(TRIM(?)) AND deleted_at IS NULL AND is_active = 1
				LIMIT 1`, partNo,
			).Scan(
				&item.ID, &item.PartNumber, &item.Description, &item.Unit, &item.UnitPrice, &item.HSNCode,
				&item.BCD, &item.SWS, &item.IGST,
			)
		}
		if errors.Is(err, sql.ErrNoRows) {
			ref := itemID
			if ref == "" {
				ref = partNo
			}
			return nil, gmailErr(fmt.Sprintf("line %d: item %q not found or inactive in Item Master", i+1, ref), nil)
		}
		if err != nil {
			return nil, gmailErr(fmt.Sprintf("line %d: lookup item master", i+1), err)
		}

		out = append(out, validatedApproveLine{
			Item:            item,
			Quantity:        ln.Quantity,
			UnitPrice:       ln.UnitPrice,
			DutyPercent:     parseMasterPercent(item.BCD),
			SWSPercent:      parseMasterPercent(item.SWS),
			IGSTPercent:     parseMasterPercent(item.IGST),
			ContainerNumber: strings.TrimSpace(ln.ContainerNumber),
		})
	}
	return out, nil
}

func (s *Service) executeCreateShipmentTx(
	ctx context.Context,
	tx *sql.Tx,
	userID string,
	supplierID string,
	in models.ApproveGmailProposalInput,
	now string,
) (string, map[string]string, error) {
	invNo := strings.TrimSpace(in.InvoiceNumber)
	if invNo == "" {
		return "", nil, gmailErr("invoiceNumber is required to create a shipment", nil)
	}
	invDate, err := validation.NormalizeDate(in.InvoiceDate)
	if err != nil || invDate == "" {
		return "", nil, gmailErr("valid invoiceDate is required to create a shipment", err)
	}
	if in.InvoiceValue < 0 {
		return "", nil, gmailErr("invoiceValue cannot be negative", nil)
	}
	if in.GrossWeightKg < 0 {
		return "", nil, gmailErr("grossWeightKg cannot be negative", nil)
	}

	var dupID string
	dupErr := tx.QueryRowContext(ctx, `
		SELECT id
		FROM shipments
		WHERE deleted_at IS NULL
		  AND supplier_id = ?
		  AND LOWER(TRIM(invoice_number)) = LOWER(TRIM(?))
		LIMIT 1`, supplierID, invNo,
	).Scan(&dupID)
	if dupErr == nil && dupID != "" {
		return "", nil, gmailErr(fmt.Sprintf("duplicate shipment detected: invoice %q already exists for supplier (%s)", invNo, dupID), nil)
	}
	if dupErr != nil && !errors.Is(dupErr, sql.ErrNoRows) {
		return "", nil, gmailErr("check duplicate shipment", dupErr)
	}

	goodsCat := strings.TrimSpace(in.GoodsCategory)
	if goodsCat == "" {
		goodsCat = "General"
	}
	currency := strings.ToUpper(strings.TrimSpace(in.Currency))
	if currency == "" {
		currency = "USD"
	}
	incoterm := strings.ToUpper(strings.TrimSpace(in.Incoterm))
	if incoterm == "" {
		incoterm = "CIF"
	}

	blDate, err := validation.NormalizeDate(in.BLAWBDate)
	if err != nil {
		return "", nil, gmailErr("invalid blAwbDate", err)
	}
	doRelDate, err := validation.NormalizeDate(in.DOReleaseDate)
	if err != nil {
		return "", nil, gmailErr("invalid doReleaseDate", err)
	}
	etd, err := validation.NormalizeDate(in.ETD)
	if err != nil {
		return "", nil, gmailErr("invalid etd", err)
	}
	eta, err := validation.NormalizeDate(in.ETA)
	if err != nil {
		return "", nil, gmailErr("invalid eta", err)
	}
	revETA, err := validation.NormalizeDate(in.RevisedETA)
	if err != nil {
		return "", nil, gmailErr("invalid revisedEta", err)
	}
	actETD, err := validation.NormalizeDate(in.ActualETD)
	if err != nil {
		return "", nil, gmailErr("invalid actualEtd", err)
	}
	actETA, err := validation.NormalizeDate(in.ActualETA)
	if err != nil {
		return "", nil, gmailErr("invalid actualEta", err)
	}

	doStatus := strings.ToUpper(strings.TrimSpace(in.DOStatus))
	if doStatus == "" {
		doStatus = "PENDING"
	} else if !allowedProposalDOStatuses[doStatus] {
		return "", nil, gmailErr(fmt.Sprintf("invalid doStatus %q", in.DOStatus), nil)
	}

	status := strings.TrimSpace(in.Status)
	if status == "" {
		if actETD != "" || strings.TrimSpace(in.BLAWBNumber) != "" {
			status = "in-transit"
		} else {
			status = "docs-rcvd"
		}
	} else if canonical, ok := normalizeAllowedShipmentStatus(status); ok {
		status = canonical
	} else {
		return "", nil, gmailErr(fmt.Sprintf("invalid shipment status %q", in.Status), nil)
	}

	cleanContainers, contSummary := normalizeProposalContainers(in.Containers, in.ShipmentType)

	shipmentID, err := nextPrefixedIDTx(ctx, tx, "shipments", "SHP-")
	if err != nil {
		return "", nil, gmailErr("allocate shipment id", err)
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO shipments (
			id, supplier_id, invoice_number, invoice_date, goods_category,
			invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type,
			bl_awb_number, bl_awb_date, vessel_name, container_number, gross_weight_kg,
			etd, eta, planned_etd, actual_etd, planned_eta, revised_eta, actual_eta,
			forwarder_name, cha_name, do_number, do_release_date, do_status,
			freight_liner_charge_status, status, is_frozen, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'PENDING', ?, 0, ?)`,
		shipmentID,
		supplierID,
		invNo,
		invDate,
		goodsCat,
		in.InvoiceValue,
		currency,
		incoterm,
		nullIfEmpty(strings.TrimSpace(in.ShipmentMode)),
		nullIfEmpty(strings.TrimSpace(in.ShipmentType)),
		nullIfEmpty(strings.TrimSpace(in.BLAWBNumber)),
		nullIfEmpty(blDate),
		nullIfEmpty(strings.TrimSpace(in.VesselName)),
		nullIfEmpty(contSummary),
		in.GrossWeightKg,
		nullIfEmpty(etd),
		nullIfEmpty(eta),
		nullIfEmpty(etd),
		nullIfEmpty(actETD),
		nullIfEmpty(eta),
		nullIfEmpty(revETA),
		nullIfEmpty(actETA),
		strings.TrimSpace(in.ForwarderName),
		strings.TrimSpace(in.CHAName),
		strings.TrimSpace(in.DONumber),
		doRelDate,
		doStatus,
		status,
		now,
	); err != nil {
		return "", nil, gmailErr("insert shipment", err)
	}

	contMap := make(map[string]string, len(cleanContainers))
	contNow := time.Now().Format("2006-01-02 15:04:05")
	for _, c := range cleanContainers {
		contID := "CONT-" + uuid.NewString()[:8]
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO shipment_containers (
				id, shipment_id, container_number, container_size_type,
				route_type, delivery_status, created_at, updated_at
			) VALUES (?, ?, ?, ?, 'DIRECT', 'PENDING', ?, ?)`,
			contID, shipmentID, c.ContainerNumber, c.ContainerSizeType, contNow, contNow,
		); err != nil {
			return "", nil, gmailErr(fmt.Sprintf("insert container %s", c.ContainerNumber), err)
		}
		contMap[normalizeRef(c.ContainerNumber)] = contID
	}

	if s.audit != nil {
		if aErr := s.audit.RecordTableAuditTx(tx, "shipments", shipmentID, "INSERT", userID, nil, map[string]any{
			"id":            shipmentID,
			"supplierId":    supplierID,
			"invoiceNumber": invNo,
			"invoiceDate":   invDate,
			"invoiceValue":  in.InvoiceValue,
			"currency":      currency,
			"blAwbNumber":   strings.TrimSpace(in.BLAWBNumber),
			"containers":    contSummary,
			"status":        status,
		}, map[string]any{"source": "gmail_agent", "proposalId": in.ProposalID}); aErr != nil {
			return "", nil, aErr
		}
	}

	return shipmentID, contMap, nil
}

func (s *Service) executeUpdateShipmentTx(
	ctx context.Context,
	tx *sql.Tx,
	userID string,
	sh matchedShipmentRecord,
	in models.ApproveGmailProposalInput,
	now string,
) (map[string]string, error) {
	selected := make(map[string]bool, len(in.SelectedDiffFields))
	for _, f := range in.SelectedDiffFields {
		if trimmed := strings.TrimSpace(f); trimmed != "" {
			selected[trimmed] = true
		}
	}

	var setClauses []string
	var setArgs []any
	changedFields := make(map[string]any)

	addCol := func(col string, val any) {
		setClauses = append(setClauses, col+" = ?")
		setArgs = append(setArgs, val)
	}

	if selected["goodsCategory"] && strings.TrimSpace(in.GoodsCategory) != "" {
		v := strings.TrimSpace(in.GoodsCategory)
		addCol("goods_category", v)
		changedFields["goodsCategory"] = v
	}
	if selected["incoterm"] && strings.TrimSpace(in.Incoterm) != "" {
		v := strings.ToUpper(strings.TrimSpace(in.Incoterm))
		addCol("incoterm", v)
		changedFields["incoterm"] = v
	}
	if selected["shipmentMode"] && strings.TrimSpace(in.ShipmentMode) != "" {
		v := strings.TrimSpace(in.ShipmentMode)
		addCol("shipment_mode", v)
		changedFields["shipmentMode"] = v
	}
	if selected["shipmentType"] && strings.TrimSpace(in.ShipmentType) != "" {
		v := strings.TrimSpace(in.ShipmentType)
		addCol("shipment_type", v)
		changedFields["shipmentType"] = v
	}
	if selected["invoiceNumber"] && strings.TrimSpace(in.InvoiceNumber) != "" {
		invNo := strings.TrimSpace(in.InvoiceNumber)
		var dupID string
		dupErr := tx.QueryRowContext(ctx, `
			SELECT id
			FROM shipments
			WHERE deleted_at IS NULL
			  AND id <> ?
			  AND supplier_id = ?
			  AND LOWER(TRIM(invoice_number)) = LOWER(TRIM(?))
			LIMIT 1`, sh.ID, sh.SupplierID, invNo,
		).Scan(&dupID)
		if dupErr == nil && dupID != "" {
			return nil, gmailErr(fmt.Sprintf("duplicate shipment detected: invoice %q already exists on shipment %s", invNo, dupID), nil)
		}
		if dupErr != nil && !errors.Is(dupErr, sql.ErrNoRows) {
			return nil, gmailErr("check duplicate invoice on update", dupErr)
		}
		addCol("invoice_number", invNo)
		changedFields["invoiceNumber"] = invNo
	}
	if selected["invoiceDate"] && strings.TrimSpace(in.InvoiceDate) != "" {
		norm, dErr := validation.NormalizeDate(in.InvoiceDate)
		if dErr != nil || norm == "" {
			return nil, gmailErr("invalid invoiceDate", dErr)
		}
		addCol("invoice_date", norm)
		changedFields["invoiceDate"] = norm
	}
	if selected["invoiceCurrency"] && strings.TrimSpace(in.Currency) != "" {
		v := strings.ToUpper(strings.TrimSpace(in.Currency))
		addCol("invoice_currency", v)
		changedFields["invoiceCurrency"] = v
	}
	if selected["invoiceValue"] {
		if in.InvoiceValue < 0 {
			return nil, gmailErr("invoiceValue cannot be negative", nil)
		}
		addCol("invoice_value", in.InvoiceValue)
		changedFields["invoiceValue"] = in.InvoiceValue
	}
	if selected["etd"] && strings.TrimSpace(in.ETD) != "" {
		norm, dErr := validation.NormalizeDate(in.ETD)
		if dErr != nil {
			return nil, gmailErr("invalid etd", dErr)
		}
		addCol("etd", nullIfEmpty(norm))
		addCol("planned_etd", nullIfEmpty(norm))
		changedFields["etd"] = norm
	}
	if selected["eta"] && strings.TrimSpace(in.ETA) != "" {
		norm, dErr := validation.NormalizeDate(in.ETA)
		if dErr != nil {
			return nil, gmailErr("invalid eta", dErr)
		}
		addCol("eta", nullIfEmpty(norm))
		addCol("planned_eta", nullIfEmpty(norm))
		changedFields["eta"] = norm
	}
	if selected["blAwbNumber"] && strings.TrimSpace(in.BLAWBNumber) != "" {
		v := strings.TrimSpace(in.BLAWBNumber)
		addCol("bl_awb_number", v)
		changedFields["blAwbNumber"] = v
	}
	if selected["blAwbDate"] && strings.TrimSpace(in.BLAWBDate) != "" {
		norm, dErr := validation.NormalizeDate(in.BLAWBDate)
		if dErr != nil {
			return nil, gmailErr("invalid blAwbDate", dErr)
		}
		addCol("bl_awb_date", nullIfEmpty(norm))
		changedFields["blAwbDate"] = norm
	}
	if selected["vesselName"] && strings.TrimSpace(in.VesselName) != "" {
		v := strings.TrimSpace(in.VesselName)
		addCol("vessel_name", v)
		changedFields["vesselName"] = v
	}
	if selected["forwarderName"] && strings.TrimSpace(in.ForwarderName) != "" {
		v := strings.TrimSpace(in.ForwarderName)
		addCol("forwarder_name", v)
		changedFields["forwarderName"] = v
	}
	if selected["chaName"] && strings.TrimSpace(in.CHAName) != "" {
		v := strings.TrimSpace(in.CHAName)
		addCol("cha_name", v)
		changedFields["chaName"] = v
	}
	if selected["doNumber"] && strings.TrimSpace(in.DONumber) != "" {
		v := strings.TrimSpace(in.DONumber)
		addCol("do_number", v)
		changedFields["doNumber"] = v
	}
	if selected["doReleaseDate"] && strings.TrimSpace(in.DOReleaseDate) != "" {
		norm, dErr := validation.NormalizeDate(in.DOReleaseDate)
		if dErr != nil {
			return nil, gmailErr("invalid doReleaseDate", dErr)
		}
		addCol("do_release_date", norm)
		changedFields["doReleaseDate"] = norm
	}
	if selected["doStatus"] && strings.TrimSpace(in.DOStatus) != "" {
		v := strings.ToUpper(strings.TrimSpace(in.DOStatus))
		if !allowedProposalDOStatuses[v] {
			return nil, gmailErr(fmt.Sprintf("invalid doStatus %q", in.DOStatus), nil)
		}
		addCol("do_status", v)
		changedFields["doStatus"] = v
	}
	if selected["revisedEta"] && strings.TrimSpace(in.RevisedETA) != "" {
		norm, dErr := validation.NormalizeDate(in.RevisedETA)
		if dErr != nil {
			return nil, gmailErr("invalid revisedEta", dErr)
		}
		addCol("revised_eta", nullIfEmpty(norm))
		changedFields["revisedEta"] = norm
	}
	if selected["actualEtd"] && strings.TrimSpace(in.ActualETD) != "" {
		norm, dErr := validation.NormalizeDate(in.ActualETD)
		if dErr != nil {
			return nil, gmailErr("invalid actualEtd", dErr)
		}
		addCol("actual_etd", nullIfEmpty(norm))
		changedFields["actualEtd"] = norm
	}
	if selected["actualEta"] && strings.TrimSpace(in.ActualETA) != "" {
		norm, dErr := validation.NormalizeDate(in.ActualETA)
		if dErr != nil {
			return nil, gmailErr("invalid actualEta", dErr)
		}
		addCol("actual_eta", nullIfEmpty(norm))
		changedFields["actualEta"] = norm
	}
	if selected["grossWeightKg"] {
		if in.GrossWeightKg < 0 {
			return nil, gmailErr("grossWeightKg cannot be negative", nil)
		}
		addCol("gross_weight_kg", in.GrossWeightKg)
		changedFields["grossWeightKg"] = in.GrossWeightKg
	}
	if selected["status"] && strings.TrimSpace(in.Status) != "" {
		canonical, ok := normalizeAllowedShipmentStatus(in.Status)
		if !ok {
			return nil, gmailErr(fmt.Sprintf("invalid shipment status %q", in.Status), nil)
		}
		addCol("status", canonical)
		changedFields["status"] = canonical
	}

	if len(setClauses) > 0 {
		query := "UPDATE shipments SET " + strings.Join(setClauses, ", ") + " WHERE id = ? AND deleted_at IS NULL AND is_frozen = 0"
		setArgs = append(setArgs, sh.ID)
		res, err := tx.ExecContext(ctx, query, setArgs...)
		if err != nil {
			return nil, gmailErr("update shipment fields", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, gmailErr(fmt.Sprintf("shipment %s is frozen or deleted", sh.ID), nil)
		}
	}

	// Upsert ONLY new containers without wiping existing containers or their warehouse/delivery status.
	contMap := make(map[string]string)
	var orderedContNumbers []string
	rows, err := tx.QueryContext(ctx, `
		SELECT id, container_number
		FROM shipment_containers
		WHERE shipment_id = ? AND deleted_at IS NULL
		ORDER BY created_at ASC, id ASC`, sh.ID,
	)
	if err != nil {
		return nil, gmailErr("load existing containers", err)
	}
	for rows.Next() {
		var cid, cnum string
		if scanErr := rows.Scan(&cid, &cnum); scanErr != nil {
			_ = rows.Close()
			return nil, gmailErr("scan existing container", scanErr)
		}
		if norm := normalizeRef(cnum); norm != "" {
			contMap[norm] = cid
		}
		if trimmed := strings.TrimSpace(cnum); trimmed != "" {
			orderedContNumbers = append(orderedContNumbers, trimmed)
		}
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		_ = rows.Close()
		return nil, gmailErr("iterate existing containers", rowsErr)
	}
	_ = rows.Close()

	cleanContainers, _ := normalizeProposalContainers(in.Containers, in.ShipmentType)
	contNow := time.Now().Format("2006-01-02 15:04:05")
	addedContainers := 0
	for _, c := range cleanContainers {
		norm := normalizeRef(c.ContainerNumber)
		if _, exists := contMap[norm]; exists {
			continue
		}
		newID := "CONT-" + uuid.NewString()[:8]
		if _, insErr := tx.ExecContext(ctx, `
			INSERT INTO shipment_containers (
				id, shipment_id, container_number, container_size_type,
				route_type, delivery_status, created_at, updated_at
			) VALUES (?, ?, ?, ?, 'DIRECT', 'PENDING', ?, ?)`,
			newID, sh.ID, c.ContainerNumber, c.ContainerSizeType, contNow, contNow,
		); insErr != nil {
			return nil, gmailErr(fmt.Sprintf("insert container %s", c.ContainerNumber), insErr)
		}
		contMap[norm] = newID
		orderedContNumbers = append(orderedContNumbers, c.ContainerNumber)
		addedContainers++
	}

	if addedContainers > 0 {
		summary := strings.Join(orderedContNumbers, ", ")
		if _, uErr := tx.ExecContext(ctx, `
			UPDATE shipments
			SET container_number = ?
			WHERE id = ? AND deleted_at IS NULL`,
			nullIfEmpty(summary), sh.ID,
		); uErr != nil {
			return nil, gmailErr("update shipment container summary", uErr)
		}
		changedFields["addedContainers"] = addedContainers
	}

	if s.audit != nil && len(changedFields) > 0 {
		beforeFields := map[string]any{
			"vesselName":      sh.VesselName,
			"revisedEta":      sh.RevisedETA,
			"actualEtd":       sh.ActualETD,
			"actualEta":       sh.ActualETA,
			"blAwbNumber":     sh.BLAWBNumber,
			"blAwbDate":       sh.BLAWBDate,
			"forwarderName":   sh.ForwarderName,
			"chaName":         sh.CHAName,
			"doNumber":        sh.DONumber,
			"doReleaseDate":   sh.DOReleaseDate,
			"doStatus":        sh.DOStatus,
			"invoiceNumber":   sh.InvoiceNumber,
			"invoiceDate":     sh.InvoiceDate,
			"invoiceCurrency": sh.Currency,
			"invoiceValue":    sh.InvoiceValue,
			"grossWeightKg":   sh.GrossWeightKg,
			"status":          sh.Status,
		}
		if aErr := s.audit.RecordTableAuditTx(tx, "shipments", sh.ID, "UPDATE", userID,
			beforeFields,
			changedFields,
			map[string]any{"source": "gmail_agent", "proposalId": in.ProposalID, "updatedAt": now},
		); aErr != nil {
			return nil, aErr
		}
	}

	return contMap, nil
}

func (s *Service) createDraftInvoiceTx(
	ctx context.Context,
	tx *sql.Tx,
	userID string,
	shipmentID string,
	lines []validatedApproveLine,
	containerIDByNorm map[string]string,
) (string, error) {
	invoiceID, err := nextPrefixedIDTx(ctx, tx, "invoices", "INV-")
	if err != nil {
		return "", gmailErr("allocate invoice id", err)
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO invoices (id, shipment_id, status, line_total_decimals, invoice_total_decimals)
		VALUES (?, ?, 'Draft', 2, 2)`,
		invoiceID, shipmentID,
	); err != nil {
		return "", gmailErr("insert draft invoice", err)
	}

	for _, ln := range lines {
		lineID := "IL-" + uuid.NewString()[:8]
		var containerArg any
		if norm := normalizeRef(ln.ContainerNumber); norm != "" {
			if cid, ok := containerIDByNorm[norm]; ok {
				containerArg = cid
			}
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO invoice_line_items (
				id, invoice_id, item_id, container_id, quantity, unit_price, duty_percent, sws_percent, igst_percent
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			lineID, invoiceID, ln.Item.ID, containerArg, ln.Quantity, ln.UnitPrice,
			ln.DutyPercent, ln.SWSPercent, ln.IGSTPercent,
		); err != nil {
			return "", gmailErr("insert invoice line item", err)
		}
	}

	if s.audit != nil {
		if aErr := s.audit.RecordTableAuditTx(tx, "invoices", invoiceID, "INSERT", userID, nil, map[string]any{
			"id":         invoiceID,
			"shipmentId": shipmentID,
			"status":     "Draft",
			"lineCount":  len(lines),
		}, map[string]any{"source": "gmail_agent"}); aErr != nil {
			return "", aErr
		}
	}

	return invoiceID, nil
}

func normalizeProposalContainers(containers []models.GmailExtractedContainer, shipmentType string) ([]models.GmailExtractedContainer, string) {
	defaultSize := "40FT"
	if strings.Contains(strings.ToUpper(shipmentType), "LCL") {
		defaultSize = "LCL"
	}
	seen := make(map[string]struct{}, len(containers))
	out := make([]models.GmailExtractedContainer, 0, len(containers))
	nums := make([]string, 0, len(containers))
	for _, c := range containers {
		num := strings.ToUpper(strings.TrimSpace(c.ContainerNumber))
		if num == "" {
			continue
		}
		norm := normalizeRef(num)
		if _, exists := seen[norm]; exists {
			continue
		}
		seen[norm] = struct{}{}
		size := strings.ToUpper(strings.TrimSpace(c.ContainerSizeType))
		if size == "" {
			size = defaultSize
		}
		out = append(out, models.GmailExtractedContainer{
			ContainerNumber:   num,
			ContainerSizeType: size,
		})
		nums = append(nums, num)
	}
	return out, strings.Join(nums, ", ")
}

func nextPrefixedIDTx(ctx context.Context, tx *sql.Tx, table, prefix string) (string, error) {
	query := fmt.Sprintf(`SELECT id FROM %s WHERE id LIKE ?`, table)
	rows, err := tx.QueryContext(ctx, query, prefix+"%")
	if err != nil {
		return "", err
	}
	defer rows.Close()

	maxNum := 0
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			return "", scanErr
		}
		if n, convErr := strconv.Atoi(strings.TrimPrefix(id, prefix)); convErr == nil && n > maxNum {
			maxNum = n
		}
	}
	return fmt.Sprintf("%s%03d", prefix, maxNum+1), rows.Err()
}
