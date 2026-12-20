package gmail_agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/transactions"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

const (
	eventGmailProposalsUpdated = "gmail:proposals_updated"

	emailStatusProcessed = "PROCESSED"
	emailStatusFailed    = "FAILED"

	proposalActionCreate   = "CREATE_SHIPMENT"
	proposalActionUpdate   = "UPDATE_SHIPMENT"
	proposalActionNoAction = "NO_ACTION"

	approvalPendingReview   = "PENDING_REVIEW"
	approvalNeedsMasterData = "NEEDS_MASTER_DATA"
	approvalApproved        = "APPROVED"
	approvalRejected        = "REJECTED"
	approvalIgnored         = "IGNORED"

	gmailAIExtractTimeout = 2 * time.Minute
)

var (
	reNonAlnum = regexp.MustCompile(`[^A-Z0-9]+`)
	reMultiWS  = regexp.MustCompile(`\s+`)

	supplierCorpTokens = map[string]bool{
		"ltd":          true,
		"limited":      true,
		"inc":          true,
		"incorporated": true,
		"corp":         true,
		"corporation":  true,
		"llc":          true,
		"llp":          true,
		"gmbh":         true,
		"plc":          true,
		"co":           true,
		"company":      true,
		"pvt":          true,
		"pte":          true,
		"private":      true,
		"sdn":          true,
		"bhd":          true,
		"sa":           true,
		"bv":           true,
		"kk":           true,
		"ag":           true,
		"nv":           true,
		"oy":           true,
		"ab":           true,
		"as":           true,
		"spa":          true,
		"srl":          true,
		"pte.":         true,
	}
)

type matchedShipmentRecord struct {
	ID            string
	SupplierID    string
	SupplierName  string
	InvoiceNumber string
	InvoiceDate   string
	GoodsCategory string
	InvoiceValue  float64
	Currency      string
	Incoterm      string
	ShipmentMode  string
	ShipmentType  string
	BLAWBNumber   string
	BLAWBDate     string
	VesselName    string
	ContainerNo   string
	GrossWeightKg float64
	ETD           string
	ETA           string
	RevisedETA    string
	ActualETD     string
	ActualETA     string
	BOEID         string
	ForwarderName string
	CHAName       string
	DONumber      string
	DOReleaseDate string
	DOStatus      string
	Status        string
	IsFrozen      bool
}

type itemMasterMatch struct {
	ID          string
	PartNumber  string
	Description string
	Unit        string
	UnitPrice   float64
	HSNCode     string
	BCD         string
	SWS         string
	IGST        string
}

type supplierMasterMatch struct {
	ID        string
	Name      string
	ShortName string
}

// SubmitPreparedEmail persists frontend-extracted attachment text (PDF/.xlsx/image), runs AI extraction
// with any supplied rendered page images, matches existing shipments, validates Masters, and stages a proposal.
func (s *Service) SubmitPreparedEmail(emailID string, prepared []models.GmailPreparedAttachmentInput, imageDataUrls []string) (models.GmailProposalDetail, error) {
	sess, err := s.security.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.GmailProposalDetail{}, err
	}
	if s.isRestoring() {
		return models.GmailProposalDetail{}, connection.ErrRestoreInProgress
	}

	cleanEmailID := strings.TrimSpace(emailID)
	if cleanEmailID == "" {
		return models.GmailProposalDetail{}, gmailErr("emailId is required", nil)
	}
	db := s.activeDB()
	companyID := s.activeCompanyID()
	if db == nil {
		return models.GmailProposalDetail{}, gmailErr("database handle unavailable", nil)
	}

	ctx, cancel := context.WithTimeout(context.Background(), gmailAIExtractTimeout)
	defer cancel()

	var currentStatus string
	err = db.QueryRowContext(ctx, `SELECT processing_status FROM gmail_agent_emails WHERE id = ?`, cleanEmailID).Scan(&currentStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return models.GmailProposalDetail{}, gmailErr("email not found", nil)
	}
	if err != nil {
		return models.GmailProposalDetail{}, gmailErr("load staged email", err)
	}

	var totalProps, approvedProps int
	var firstPropID string
	_ = db.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN approval_status = ? THEN 1 ELSE 0 END), 0),
		       COALESCE(MIN(id), '')
		FROM gmail_agent_proposals
		WHERE email_id = ? AND approval_status <> ?`,
		approvalApproved, cleanEmailID, approvalObsolete,
	).Scan(&totalProps, &approvedProps, &firstPropID)
	if totalProps > 0 {
		if approvedProps == totalProps {
			return models.GmailProposalDetail{}, gmailErr("proposal for this email is already approved", nil)
		}
		if currentStatus == emailStatusProcessed && firstPropID != "" {
			return loadProposalDetail(ctx, db, firstPropID)
		}
	}

	if !s.tryAcquireEmailAI(cleanEmailID) {
		return models.GmailProposalDetail{}, gmailErr("AI extraction is already in progress for this email", nil)
	}
	defer s.releaseEmailAI(cleanEmailID)

	// Re-check after acquiring per-email lock in case a concurrent worker just staged the proposal.
	err = db.QueryRowContext(ctx, `SELECT processing_status FROM gmail_agent_emails WHERE id = ?`, cleanEmailID).Scan(&currentStatus)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return models.GmailProposalDetail{}, gmailErr("reload staged email", err)
	}
	totalProps, approvedProps, firstPropID = 0, 0, ""
	_ = db.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN approval_status = ? THEN 1 ELSE 0 END), 0),
		       COALESCE(MIN(id), '')
		FROM gmail_agent_proposals
		WHERE email_id = ? AND approval_status <> ?`,
		approvalApproved, cleanEmailID, approvalObsolete,
	).Scan(&totalProps, &approvedProps, &firstPropID)
	if totalProps > 0 {
		if approvedProps == totalProps {
			return models.GmailProposalDetail{}, gmailErr("proposal for this email is already approved", nil)
		}
		if currentStatus == emailStatusProcessed && firstPropID != "" {
			return loadProposalDetail(ctx, db, firstPropID)
		}
	}

	if err := persistPreparedAttachmentsTx(ctx, db, cleanEmailID, prepared); err != nil {
		return models.GmailProposalDetail{}, err
	}

	extractor := s.getAIExtractor(false)
	if extractor == nil {
		return models.GmailProposalDetail{}, gmailErr("AI extractor is not configured", nil)
	}

	detail, err := s.extractAndStageProposal(ctx, db, companyID, cleanEmailID, sess.UserID, imageDataUrls, extractor)
	if err != nil {
		_, _ = db.ExecContext(ctx, `
			UPDATE gmail_agent_emails
			SET error_message = ?, updated_at = ?
			WHERE id = ? AND processing_status != ?`,
			err.Error(), time.Now().UTC().Format(time.RFC3339), cleanEmailID, emailStatusProcessed,
		)
		return models.GmailProposalDetail{}, err
	}
	return detail, nil
}

// ProcessPendingAIEmails extracts, matches, and validates all staged emails currently in PENDING_AI status.
func (s *Service) ProcessPendingAIEmails(ctx context.Context) error {
	sess, err := s.security.RequirePermission(security.PermDataWrite)
	if err != nil {
		return err
	}
	if s.isRestoring() {
		return connection.ErrRestoreInProgress
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), gmailSyncTimeout)
		defer cancel()
	}
	_, err = s.processPendingAIEmails(ctx, sess.UserID)
	return err
}

func (s *Service) processPendingAIEmails(ctx context.Context, actorUserID string) (int, error) {
	extractor := s.getAIExtractor(actorUserID == "scheduler")
	if extractor == nil {
		return 0, nil
	}
	db := s.activeDB()
	companyID := s.activeCompanyID()
	if db == nil {
		return 0, gmailErr("database handle unavailable", nil)
	}

	rows, err := db.QueryContext(ctx, `
		SELECT id
		FROM gmail_agent_emails
		WHERE processing_status = ?
		ORDER BY received_at ASC, created_at ASC`,
		emailStatusPendingAI,
	)
	if err != nil {
		return 0, gmailErr("list pending AI emails", err)
	}
	var emailIDs []string
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			_ = rows.Close()
			return 0, gmailErr("scan pending AI email", scanErr)
		}
		emailIDs = append(emailIDs, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, gmailErr("iterate pending AI emails", err)
	}
	_ = rows.Close()

	processed := 0
	var errs []string
	for _, emailID := range emailIDs {
		if ctxErr := ctx.Err(); ctxErr != nil {
			errs = append(errs, ctxErr.Error())
			break
		}
		if s.isRestoring() {
			return processed, connection.ErrRestoreInProgress
		}
		if s.activeCompanyID() != companyID || s.activeDB() != db {
			return processed, gmailErr("active company changed during AI email processing", nil)
		}

		didProcess, procErr := s.processSinglePendingAIEmail(ctx, db, companyID, emailID, actorUserID, extractor)
		if procErr != nil {
			if errors.Is(procErr, connection.ErrRestoreInProgress) {
				return processed, connection.ErrRestoreInProgress
			}
			errs = append(errs, procErr.Error())
			continue
		}
		if didProcess {
			processed++
		}
	}

	if len(errs) > 0 {
		return processed, gmailErr("some PENDING_AI emails failed", errors.New(strings.Join(errs, "; ")))
	}
	return processed, nil
}

func (s *Service) processSinglePendingAIEmail(
	ctx context.Context,
	db *sql.DB,
	companyID string,
	emailID string,
	actorUserID string,
	extractor AIExtractor,
) (bool, error) {
	if ensureExisting, err := ensureExistingProposalProcessed(ctx, db, emailID); err != nil {
		return false, fmt.Errorf("email %s: %w", emailID, err)
	} else if ensureExisting {
		return false, nil
	}

	if !s.tryAcquireEmailAI(emailID) {
		return false, nil
	}
	defer s.releaseEmailAI(emailID)

	if ensureExisting, err := ensureExistingProposalProcessed(ctx, db, emailID); err != nil {
		return false, fmt.Errorf("email %s: %w", emailID, err)
	} else if ensureExisting {
		return false, nil
	}

	if _, exErr := s.extractAndStageProposal(ctx, db, companyID, emailID, actorUserID, nil, extractor); exErr != nil {
		if errors.Is(exErr, connection.ErrRestoreInProgress) {
			return false, connection.ErrRestoreInProgress
		}
		if ensureExisting, _ := ensureExistingProposalProcessed(ctx, db, emailID); ensureExisting {
			return false, nil
		}
		transient := isTransientAIError(exErr)
		nextStatus := emailStatusFailed
		if transient {
			nextStatus = emailStatusPendingAI
		}
		_, _ = db.ExecContext(ctx, `
			UPDATE gmail_agent_emails
			SET processing_status = ?, error_message = ?, updated_at = ?
			WHERE id = ?
			  AND processing_status != ?
			  AND NOT EXISTS (SELECT 1 FROM gmail_agent_proposals p WHERE p.email_id = gmail_agent_emails.id)`,
			nextStatus, exErr.Error(), time.Now().UTC().Format(time.RFC3339), emailID, emailStatusProcessed,
		)
		if !transient {
			return false, fmt.Errorf("email %s: %v", emailID, exErr)
		}
		return false, nil
	}
	return true, nil
}

func ensureExistingProposalProcessed(ctx context.Context, db *sql.DB, emailID string) (bool, error) {
	var activeCount int
	qErr := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gmail_agent_proposals WHERE email_id = ? AND approval_status <> ?`, emailID, approvalObsolete).Scan(&activeCount)
	if qErr != nil {
		return false, gmailErr("check existing proposals", qErr)
	}
	if activeCount > 0 {
		_, _ = db.ExecContext(ctx, `
			UPDATE gmail_agent_emails
			SET processing_status = ?, error_message = '', updated_at = ?
			WHERE id = ? AND processing_status != ?`,
			emailStatusProcessed, time.Now().UTC().Format(time.RFC3339), emailID, emailStatusProcessed,
		)
		return true, nil
	}
	return false, nil
}

// RecheckMasters re-validates Supplier and Item Master lookups for a staged proposal, updating HSN/duty preview
// fields from item_master and transitioning NEEDS_MASTER_DATA -> PENDING_REVIEW once all masters exist.
func (s *Service) RecheckMasters(proposalID string) (models.GmailProposalDetail, error) {
	return s.recheckMastersInternal(proposalID, "", nil)
}

// RecheckMastersWithSupplier links an operator-selected active Supplier Master (when non-empty) and re-validates
// Supplier and Item Master lookups for a staged proposal.
func (s *Service) RecheckMastersWithSupplier(proposalID, supplierID string) (models.GmailProposalDetail, error) {
	return s.recheckMastersInternal(proposalID, supplierID, nil)
}

// RecheckMastersWithOverrides applies operator-edited line items (such as modified Part Numbers) and selected supplier,
// then re-validates Supplier and Item Master lookups for a staged proposal.
func (s *Service) RecheckMastersWithOverrides(proposalID, supplierID string, editedLines []models.ApproveGmailInvoiceLineInput) (models.GmailProposalDetail, error) {
	return s.recheckMastersInternal(proposalID, supplierID, editedLines)
}

// ReAnalyzeProposal resets a non-approved staged email so attachment prep and/or OpenRouter AI extraction
// can run again from scratch while preserving the existing proposal ID.
func (s *Service) ReAnalyzeProposal(proposalID string) (models.GmailProposalDetail, error) {
	return s.ReAnalyzeProposalWithInstruction(proposalID, "")
}

// ReAnalyzeProposalWithInstruction saves optional operator instructions for this email and resets it for fresh AI extraction.
func (s *Service) ReAnalyzeProposalWithInstruction(proposalID, instruction string) (models.GmailProposalDetail, error) {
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
	companyID := s.activeCompanyID()
	if db == nil {
		return models.GmailProposalDetail{}, gmailErr("database handle unavailable", nil)
	}

	ctx, cancel := context.WithTimeout(context.Background(), gmailAIExtractTimeout)
	defer cancel()

	var emailID, approvalStatus string
	err = db.QueryRowContext(ctx, `
		SELECT email_id, approval_status
		FROM gmail_agent_proposals
		WHERE id = ?`, cleanID,
	).Scan(&emailID, &approvalStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return models.GmailProposalDetail{}, gmailErr("proposal not found", nil)
	}
	if err != nil {
		return models.GmailProposalDetail{}, gmailErr("load proposal", err)
	}
	if approvalStatus == approvalApproved {
		return models.GmailProposalDetail{}, gmailErr("approved proposals cannot be re-analyzed", nil)
	}

	if !s.tryAcquireEmailAI(emailID) {
		return models.GmailProposalDetail{}, gmailErr("AI extraction is already in progress for this email", nil)
	}
	defer s.releaseEmailAI(emailID)

	if err := saveEmailAIInstruction(ctx, db, emailID, instruction); err != nil {
		return models.GmailProposalDetail{}, gmailErr("persist AI instruction", err)
	}

	var binaryCount int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM gmail_agent_attachments
		WHERE email_id = ?
		  AND LENGTH(COALESCE(encrypted_payload, X'')) > 0
		  AND (
			LOWER(filename) LIKE '%.pdf'
			OR LOWER(filename) LIKE '%.xlsx'
			OR LOWER(filename) LIKE '%.xlsm'
			OR LOWER(filename) LIKE '%.png'
			OR LOWER(filename) LIKE '%.jpg'
			OR LOWER(filename) LIKE '%.jpeg'
			OR LOWER(filename) LIKE '%.webp'
		  )`, emailID,
	).Scan(&binaryCount); err != nil {
		return models.GmailProposalDetail{}, gmailErr("check attachment payloads", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if binaryCount > 0 {
		if err := transactions.WithinTx(ctx, db, func(tx *sql.Tx) error {
			if _, attErr := tx.ExecContext(ctx, `
				UPDATE gmail_agent_attachments
				SET prep_status = 'PENDING', prep_error = ''
				WHERE email_id = ?
				  AND LENGTH(COALESCE(encrypted_payload, X'')) > 0
				  AND (
					LOWER(filename) LIKE '%.pdf'
					OR LOWER(filename) LIKE '%.xlsx'
					OR LOWER(filename) LIKE '%.xlsm'
					OR LOWER(filename) LIKE '%.png'
					OR LOWER(filename) LIKE '%.jpg'
					OR LOWER(filename) LIKE '%.jpeg'
					OR LOWER(filename) LIKE '%.webp'
				  )`, emailID,
			); attErr != nil {
				return fmt.Errorf("reset attachments for re-prep: %w", attErr)
			}
			if _, emlErr := tx.ExecContext(ctx, `
				UPDATE gmail_agent_emails
				SET processing_status = ?, error_message = '', updated_at = ?
				WHERE id = ?`,
				emailStatusPendingPrep, now, emailID,
			); emlErr != nil {
				return fmt.Errorf("reset email to PENDING_PREP: %w", emlErr)
			}
			return nil
		}); err != nil {
			return models.GmailProposalDetail{}, gmailErr("re-queue proposal for attachment prep", err)
		}
		s.emitEvent(eventGmailPrepNeeded, map[string]any{"emailId": emailID, "proposalId": cleanID})
		s.emitEvent(eventGmailProposalsUpdated, map[string]any{"proposalId": cleanID, "action": "reanalyze_queued"})
		return loadProposalDetail(ctx, db, cleanID)
	}

	extractor := s.getAIExtractor(false)
	if extractor == nil {
		return models.GmailProposalDetail{}, gmailErr("AI extractor is not configured", nil)
	}

	if _, updErr := db.ExecContext(ctx, `
		UPDATE gmail_agent_emails
		SET processing_status = ?, error_message = '', updated_at = ?
		WHERE id = ?`,
		emailStatusPendingAI, now, emailID,
	); updErr != nil {
		return models.GmailProposalDetail{}, gmailErr("reset email to PENDING_AI", updErr)
	}

	detail, extErr := s.extractAndStageProposal(ctx, db, companyID, emailID, sess.UserID, nil, extractor)
	if extErr != nil {
		return models.GmailProposalDetail{}, extErr
	}
	s.emitEvent(eventGmailProposalsUpdated, map[string]any{"proposalId": detail.Summary.ID, "action": "reanalyzed"})
	return detail, nil
}

func (s *Service) recheckMastersInternal(proposalID, preferredSupplierID string, editedLines []models.ApproveGmailInvoiceLineInput) (models.GmailProposalDetail, error) {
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

	return s.recheckProposalCore(ctx, db, sess.UserID, cleanID, preferredSupplierID, editedLines, true)
}

func (s *Service) recheckProposalCore(
	ctx context.Context,
	db *sql.DB,
	actorUserID string,
	cleanID string,
	preferredSupplierID string,
	editedLines []models.ApproveGmailInvoiceLineInput,
	emitAndAudit bool,
) (models.GmailProposalDetail, error) {
	var (
		emailID            string
		docCategory        string
		matchedShipmentID  sql.NullString
		resolvedSupplierID sql.NullString
		extractedRaw       string
		approvalStatus     string
	)
	err := db.QueryRowContext(ctx, `
		SELECT email_id, doc_category, matched_shipment_id, resolved_supplier_id, extracted_json, approval_status
		FROM gmail_agent_proposals
		WHERE id = ?`, cleanID,
	).Scan(&emailID, &docCategory, &matchedShipmentID, &resolvedSupplierID, &extractedRaw, &approvalStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return models.GmailProposalDetail{}, gmailErr("proposal not found", nil)
	}
	if err != nil {
		return models.GmailProposalDetail{}, gmailErr("load proposal", err)
	}
	if approvalStatus == approvalApproved {
		return models.GmailProposalDetail{}, gmailErr("approved proposals cannot be rechecked", nil)
	}

	effectivePreferredSupplierID := strings.TrimSpace(preferredSupplierID)
	if effectivePreferredSupplierID != "" {
		validID, _, vErr := resolveSupplierMaster(ctx, db, "", effectivePreferredSupplierID)
		if vErr != nil {
			return models.GmailProposalDetail{}, gmailErr("validate selected supplier", vErr)
		}
		if validID == "" {
			return models.GmailProposalDetail{}, gmailErr("selected supplier was not found or is inactive", nil)
		}
		effectivePreferredSupplierID = validID
	} else {
		effectivePreferredSupplierID = strings.TrimSpace(resolvedSupplierID.String)
	}

	var extracted models.GmailExtractedPayload
	if strings.TrimSpace(extractedRaw) != "" {
		if uErr := json.Unmarshal([]byte(extractedRaw), &extracted); uErr != nil {
			return models.GmailProposalDetail{}, gmailErr("parse stored extracted payload", uErr)
		}
	}
	extracted.DocCategory = normalizeDocCategory(extracted.DocCategory, docCategory)

	if len(editedLines) > 0 {
		extracted.Lines = applyEditedLinesToPayload(extracted.Lines, editedLines)
	}

	preSupplierID, _, err := resolveSupplierMaster(ctx, db, extracted.SupplierName, effectivePreferredSupplierID)
	if err != nil {
		return models.GmailProposalDetail{}, gmailErr("resolve supplier during recheck", err)
	}

	var matched *matchedShipmentRecord
	var matchReason string
	if sid := strings.TrimSpace(matchedShipmentID.String); sid != "" {
		if sh, shErr := loadActiveShipmentByID(ctx, db, sid); shErr == nil {
			matched = &sh
		}
	}
	if matched != nil {
		var existingReason string
		_ = db.QueryRowContext(ctx, `SELECT COALESCE(match_reason, '') FROM gmail_agent_proposals WHERE id = ?`, cleanID).Scan(&existingReason)
		if strings.HasPrefix(existingReason, "Matched by Container ") {
			eligible, eligErr := isEligibleContainerMatch(ctx, db, *matched, extracted, preSupplierID)
			if eligErr != nil {
				return models.GmailProposalDetail{}, gmailErr("validate existing container match", eligErr)
			}
			if !eligible {
				matched = nil
				existingReason = ""
			}
		}
		matchReason = existingReason
	}
	if matched == nil {
		matched, matchReason, err = matchExistingShipment(ctx, db, extracted, preSupplierID)
		if err != nil {
			return models.GmailProposalDetail{}, gmailErr("match existing shipment", err)
		}
	} else if matchReason == "" {
		matchReason = fmt.Sprintf("Matched shipment %s", matched.ID)
	}

	proposalAction := deriveProposalAction(extracted.DocCategory, matched != nil)
	diff := emptyProposalDiff()
	if matched != nil {
		diff, err = buildShipmentDiff(ctx, db, *matched, extracted)
		if err != nil {
			return models.GmailProposalDetail{}, gmailErr("build shipment diff", err)
		}
	}

	resolveAlternatePartNumbersFromAttachments(ctx, db, emailID, &extracted)

	resolvedSupID, missingAlert, err := ValidateProposalMasters(ctx, db, &extracted, proposalAction, effectivePreferredSupplierID, matched)
	if err != nil {
		return models.GmailProposalDetail{}, gmailErr("validate proposal masters", err)
	}

	nextApproval := approvalStatus
	if approvalStatus != approvalRejected && approvalStatus != approvalIgnored {
		if missingAlert.HasMissing {
			nextApproval = approvalNeedsMasterData
		} else {
			nextApproval = approvalPendingReview
		}
	}

	extractedBytes, err := json.Marshal(extracted)
	if err != nil {
		return models.GmailProposalDetail{}, gmailErr("marshal extracted payload", err)
	}
	diffBytes, err := json.Marshal(diff)
	if err != nil {
		return models.GmailProposalDetail{}, gmailErr("marshal diff payload", err)
	}
	missingBytes, err := json.Marshal(missingAlert)
	if err != nil {
		return models.GmailProposalDetail{}, gmailErr("marshal missing masters alert", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if err := transactions.WithinTx(ctx, db, func(tx *sql.Tx) error {
		_, uErr := tx.ExecContext(ctx, `
			UPDATE gmail_agent_proposals
			SET proposal_action = ?,
			    matched_shipment_id = ?,
			    match_reason = ?,
			    resolved_supplier_id = ?,
			    extracted_json = ?,
			    diff_json = ?,
			    missing_masters_json = ?,
			    approval_status = ?,
			    updated_at = ?
			WHERE id = ?`,
			proposalAction,
			nullIfEmpty(matchedShipmentIDVal(matched)),
			matchReason,
			nullIfEmpty(resolvedSupID),
			string(extractedBytes),
			string(diffBytes),
			string(missingBytes),
			nextApproval,
			now,
			cleanID,
		)
		return uErr
	}); err != nil {
		return models.GmailProposalDetail{}, gmailErr("persist rechecked proposal", err)
	}

	if emitAndAudit {
		if s.audit != nil {
			_ = s.audit.RecordTableAudit("gmail_agent", cleanID, "RECHECK_MASTERS", actorUserID, nil, map[string]any{
				"approvalStatus": nextApproval,
				"hasMissing":     missingAlert.HasMissing,
				"supplierId":     resolvedSupID,
			}, nil)
		}
		s.emitEvent(eventGmailProposalsUpdated, map[string]any{
			"proposalId":     cleanID,
			"emailId":        emailID,
			"approvalStatus": nextApproval,
		})
	}

	return loadProposalDetail(ctx, db, cleanID)
}

func (s *Service) refreshOverlappingPendingProposals(
	ctx context.Context,
	db *sql.DB,
	actorUserID string,
	approvedProposalID string,
	approvedShipmentID string,
	invNumber string,
	blNumber string,
) {
	if db == nil {
		return
	}
	normInv := normalizeRef(invNumber)
	normBL := normalizeRef(blNumber)
	rows, err := db.QueryContext(ctx, `
		SELECT id, COALESCE(matched_shipment_id, ''), extracted_json
		FROM gmail_agent_proposals
		WHERE id <> ?
		  AND approval_status IN (?, ?)`,
		approvedProposalID, approvalPendingReview, approvalNeedsMasterData,
	)
	if err != nil {
		return
	}
	var toRefresh []string
	for rows.Next() {
		var pid, matchedSID, extRaw string
		if scanErr := rows.Scan(&pid, &matchedSID, &extRaw); scanErr != nil {
			continue
		}
		overlaps := approvedShipmentID != "" && strings.TrimSpace(matchedSID) == approvedShipmentID
		if !overlaps && strings.TrimSpace(extRaw) != "" {
			var ext models.GmailExtractedPayload
			if json.Unmarshal([]byte(extRaw), &ext) == nil {
				if (normInv != "" && normalizeRef(ext.InvoiceNumber) == normInv) ||
					(normBL != "" && normalizeRef(ext.BLAWBNumber) == normBL) {
					overlaps = true
				}
			}
		}
		if overlaps {
			toRefresh = append(toRefresh, pid)
		}
	}
	_ = rows.Close()

	for _, pid := range toRefresh {
		_, _ = s.recheckProposalCore(ctx, db, actorUserID, pid, "", nil, false)
	}
}

func (s *Service) extractAndStageProposal(
	ctx context.Context,
	db *sql.DB,
	expectedCompanyID string,
	emailID string,
	actorUserID string,
	imageDataURLs []string,
	extractor AIExtractor,
) (models.GmailProposalDetail, error) {
	if s.isRestoring() {
		return models.GmailProposalDetail{}, connection.ErrRestoreInProgress
	}
	if s.activeCompanyID() != expectedCompanyID || s.activeDB() != db {
		return models.GmailProposalDetail{}, gmailErr("active company changed before AI extraction", nil)
	}

	var subject, fromHeader, forwardedFrom, receivedAt, bodyText string
	err := db.QueryRowContext(ctx, `
		SELECT subject, from_header, forwarded_from, received_at, body_text
		FROM gmail_agent_emails
		WHERE id = ?`, emailID,
	).Scan(&subject, &fromHeader, &forwardedFrom, &receivedAt, &bodyText)
	if errors.Is(err, sql.ErrNoRows) {
		return models.GmailProposalDetail{}, gmailErr("email not found", nil)
	}
	if err != nil {
		return models.GmailProposalDetail{}, gmailErr("load email for AI extraction", err)
	}

	// Two-stage router:
	//  - Case A (pure v2 email or attachment-less customs query/payment): handle directly via v2 router.
	//  - Case B (mixed bundle: commercial invoice/BL + v2 doc like CHA bill/COO): run shipment extractor
	//    on ONLY shipment attachments AND also stage each v2 attachment as an independent sibling!
	//  - Case C (normal shipment email): run standard shipment extractor unchanged.
	v2Targets, shipmentAttIDs, _, tErr := partitionEmailAttachments(ctx, db, emailID, subject, bodyText)
	if tErr != nil {
		return models.GmailProposalDetail{}, gmailErr("triage email attachments", tErr)
	}
	if len(v2Targets) > 0 && len(shipmentAttIDs) == 0 {
		firstPropID, _, sErr := s.stageV2AttachmentProposals(ctx, db, emailID, subject, fromHeader, bodyText, v2Targets, 1, false)
		if sErr != nil {
			return models.GmailProposalDetail{}, sErr
		}
		return loadProposalDetail(ctx, db, firstPropID)
	}

	shipAttFilter := make(map[string]bool, len(shipmentAttIDs))
	for _, id := range shipmentAttIDs {
		shipAttFilter[id] = true
	}

	attRows, err := db.QueryContext(ctx, `
		SELECT id, filename, mime_type, extracted_text
		FROM gmail_agent_attachments
		WHERE email_id = ? AND prep_status = ? AND TRIM(extracted_text) != ''
		ORDER BY created_at ASC, id ASC`,
		emailID, attPrepReady,
	)
	if err != nil {
		return models.GmailProposalDetail{}, gmailErr("load ready attachments", err)
	}
	var aiAtts []models.AIExtractedLogisticsAttachment
	var usedShipAttIDs []string
	for attRows.Next() {
		var attID string
		var a models.AIExtractedLogisticsAttachment
		if scanErr := attRows.Scan(&attID, &a.Filename, &a.MimeType, &a.ExtractedText); scanErr != nil {
			_ = attRows.Close()
			return models.GmailProposalDetail{}, gmailErr("scan ready attachment", scanErr)
		}
		// In a mixed bundle, pass ONLY shipment/invoice attachments to ExtractLogisticsEmail.
		if len(v2Targets) > 0 && !shipAttFilter[attID] {
			continue
		}
		usedShipAttIDs = append(usedShipAttIDs, attID)
		aiAtts = append(aiAtts, a)
	}
	if rowsErr := attRows.Err(); rowsErr != nil {
		_ = attRows.Close()
		return models.GmailProposalDetail{}, gmailErr("iterate ready attachments", rowsErr)
	}
	_ = attRows.Close()

	customInstruction := loadEmailAIInstruction(ctx, db, emailID)
	gmailCfg, _ := s.loadConfigUnlocked()

	aiRes, err := extractor.ExtractLogisticsEmail(ctx, models.AIExtractedLogisticsInput{
		Subject:            subject,
		FromHeader:         fromHeader,
		ForwardedFrom:      forwardedFrom,
		ReceivedAt:         receivedAt,
		BodyText:           bodyText,
		Attachments:        aiAtts,
		ImageDataURLs:      imageDataURLs,
		CustomInstructions: customInstruction,
		ProviderOverride:   gmailCfg.AIProvider,
		ModelOverride:      gmailCfg.AIModel,
	})
	if err != nil {
		return models.GmailProposalDetail{}, gmailErr("AI logistics extraction failed", err)
	}

	if s.isRestoring() {
		return models.GmailProposalDetail{}, connection.ErrRestoreInProgress
	}
	if s.activeCompanyID() != expectedCompanyID || s.activeDB() != db {
		return models.GmailProposalDetail{}, gmailErr("active company changed during AI extraction", nil)
	}

	extracted := aiResultToExtractedPayload(aiRes)

	preSupplierID, _, err := resolveSupplierMaster(ctx, db, extracted.SupplierName, "")
	if err != nil {
		return models.GmailProposalDetail{}, gmailErr("resolve supplier master", err)
	}

	matched, matchReason, err := matchExistingShipment(ctx, db, extracted, preSupplierID)
	if err != nil {
		return models.GmailProposalDetail{}, gmailErr("match existing shipment", err)
	}

	proposalAction := deriveProposalAction(extracted.DocCategory, matched != nil)
	diff := emptyProposalDiff()
	if matched != nil {
		diff, err = buildShipmentDiff(ctx, db, *matched, extracted)
		if err != nil {
			return models.GmailProposalDetail{}, gmailErr("build shipment diff", err)
		}
	}

	resolveAlternatePartNumbersFromTexts(&extracted, ctx, db, attachmentExtractedTexts(aiAtts))

	resolvedSupplierID, missingAlert, err := ValidateProposalMasters(ctx, db, &extracted, proposalAction, "", matched)
	if err != nil {
		return models.GmailProposalDetail{}, gmailErr("validate proposal masters", err)
	}

	approvalStatus := approvalPendingReview
	if missingAlert.HasMissing {
		approvalStatus = approvalNeedsMasterData
	}

	extractedBytes, err := json.Marshal(extracted)
	if err != nil {
		return models.GmailProposalDetail{}, gmailErr("marshal extracted payload", err)
	}
	diffBytes, err := json.Marshal(diff)
	if err != nil {
		return models.GmailProposalDetail{}, gmailErr("marshal diff payload", err)
	}
	missingBytes, err := json.Marshal(missingAlert)
	if err != nil {
		return models.GmailProposalDetail{}, gmailErr("marshal missing masters alert", err)
	}

	shipAttIDsBytes, _ := json.Marshal(usedShipAttIDs)
	if len(usedShipAttIDs) == 0 {
		shipAttIDsBytes = []byte("[]")
	}
	proposalID := "PRP-" + uuid.NewString()
	now := time.Now().UTC().Format(time.RFC3339)

	if err := transactions.WithinTx(ctx, db, func(tx *sql.Tx) error {
		if _, insErr := tx.ExecContext(ctx, `
			INSERT INTO gmail_agent_proposals (
				id, email_id, proposal_seq, source_attachment_key, source_attachment_ids_json,
				proposal_action, doc_category,
				matched_shipment_id, match_reason, resolved_supplier_id,
				extracted_json, raw_extracted_json, diff_json, missing_masters_json,
				approval_status, model_used, created_at, updated_at
			) VALUES (?, ?, 1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(email_id, source_attachment_key) DO UPDATE SET
				proposal_seq = excluded.proposal_seq,
				source_attachment_ids_json = excluded.source_attachment_ids_json,
				proposal_action = excluded.proposal_action,
				doc_category = excluded.doc_category,
				matched_shipment_id = excluded.matched_shipment_id,
				match_reason = excluded.match_reason,
				resolved_supplier_id = excluded.resolved_supplier_id,
				extracted_json = excluded.extracted_json,
				raw_extracted_json = excluded.raw_extracted_json,
				diff_json = excluded.diff_json,
				missing_masters_json = excluded.missing_masters_json,
				approval_status = excluded.approval_status,
				model_used = excluded.model_used,
				updated_at = excluded.updated_at
			WHERE gmail_agent_proposals.approval_status <> 'APPROVED'`,
			proposalID,
			emailID,
			sourceKeyEmailShipment,
			string(shipAttIDsBytes),
			proposalAction,
			extracted.DocCategory,
			nullIfEmpty(matchedShipmentIDVal(matched)),
			matchReason,
			nullIfEmpty(resolvedSupplierID),
			string(extractedBytes),
			string(extractedBytes),
			string(diffBytes),
			string(missingBytes),
			approvalStatus,
			strings.TrimSpace(aiRes.ModelUsed),
			now,
			now,
		); insErr != nil {
			return fmt.Errorf("upsert proposal: %w", insErr)
		}

		if scanErr := tx.QueryRowContext(ctx, `SELECT id FROM gmail_agent_proposals WHERE email_id = ? AND source_attachment_key = ?`, emailID, sourceKeyEmailShipment).Scan(&proposalID); scanErr != nil {
			return fmt.Errorf("resolve persisted proposal id: %w", scanErr)
		}

		if _, updErr := tx.ExecContext(ctx, `
			UPDATE gmail_agent_emails
			SET processing_status = ?, error_message = '', updated_at = ?
			WHERE id = ?`,
			emailStatusProcessed, now, emailID,
		); updErr != nil {
			return fmt.Errorf("mark email processed: %w", updErr)
		}
		return nil
	}); err != nil {
		return models.GmailProposalDetail{}, gmailErr("stage proposal", err)
	}

	if len(v2Targets) > 0 {
		if _, _, v2Err := s.stageV2AttachmentProposals(ctx, db, emailID, subject, fromHeader, bodyText, v2Targets, 2, true); v2Err != nil {
			return models.GmailProposalDetail{}, v2Err
		}
	}

	if s.audit != nil {
		_ = s.audit.RecordTableAudit("gmail_agent", proposalID, "CREATE_PROPOSAL", actorUserID, nil, map[string]any{
			"emailId":           emailID,
			"proposalAction":    proposalAction,
			"docCategory":       extracted.DocCategory,
			"matchedShipmentId": matchedShipmentIDVal(matched),
			"approvalStatus":    approvalStatus,
		}, nil)
	}
	s.emitEvent(eventGmailProposalsUpdated, map[string]any{
		"proposalId":     proposalID,
		"emailId":        emailID,
		"approvalStatus": approvalStatus,
	})

	return loadProposalDetail(ctx, db, proposalID)
}

func persistPreparedAttachmentsTx(ctx context.Context, db *sql.DB, emailID string, prepared []models.GmailPreparedAttachmentInput) error {
	return transactions.WithinTx(ctx, db, func(tx *sql.Tx) error {
		now := time.Now().UTC().Format(time.RFC3339)
		for _, p := range prepared {
			attID := strings.TrimSpace(p.AttachmentID)
			if attID == "" {
				continue
			}
			status := normalizePreparedStatus(p.PrepStatus, p.ExtractedText)
			if _, err := tx.ExecContext(ctx, `
				UPDATE gmail_agent_attachments
				SET extracted_text = ?, prep_status = ?, prep_error = ?
				WHERE id = ? AND email_id = ?`,
				p.ExtractedText, status, strings.TrimSpace(p.PrepError), attID, emailID,
			); err != nil {
				return gmailErr(fmt.Sprintf("update prepared attachment %s", attID), err)
			}
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE gmail_agent_emails
			SET processing_status = ?, error_message = '', updated_at = ?
			WHERE id = ? AND processing_status = ?`,
			emailStatusPendingAI, now, emailID, emailStatusPendingPrep,
		); err != nil {
			return gmailErr("update email status to PENDING_AI", err)
		}
		return nil
	})
}

func normalizePreparedStatus(rawStatus, extractedText string) string {
	switch strings.ToUpper(strings.TrimSpace(rawStatus)) {
	case attPrepReady, attPrepUnsupported, attPrepFailed:
		return strings.ToUpper(strings.TrimSpace(rawStatus))
	default:
		if strings.TrimSpace(extractedText) != "" {
			return attPrepReady
		}
		return attPrepFailed
	}
}

func isTransientAIError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "disabled") ||
		strings.Contains(msg, "not configured") ||
		strings.Contains(msg, "rate limit") ||
		strings.Contains(msg, "daily ai call limit") ||
		strings.Contains(msg, "openrouter api error (429)") ||
		strings.Contains(msg, "openrouter api error (500)") ||
		strings.Contains(msg, "openrouter api error (502)") ||
		strings.Contains(msg, "openrouter api error (503)") ||
		strings.Contains(msg, "openrouter api error (504)") ||
		strings.Contains(msg, "too many requests") ||
		strings.Contains(msg, "bad gateway") ||
		strings.Contains(msg, "service unavailable") ||
		strings.Contains(msg, "gateway timeout") ||
		strings.Contains(msg, "deadline exceeded") ||
		strings.Contains(msg, "timeout") ||
		strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "eof") ||
		strings.Contains(msg, "temporary")
}

func normalizeShipmentMode(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	key := strings.TrimSpace(reMultiWS.ReplaceAllString(strings.NewReplacer("_", " ", "-", " ").Replace(strings.ToLower(trimmed)), " "))
	switch key {
	case "sea", "ocean", "sea freight", "maritime", "vessel":
		return "Sea"
	case "air", "air freight", "airfreight", "air cargo", "flight":
		return "Air"
	case "road", "road transport", "truck", "surface":
		return "Road"
	case "rail", "rail freight", "train":
		return "Rail"
	case "courier", "express", "express courier", "parcel":
		return "Courier"
	default:
		return trimmed
	}
}

func normalizeShipmentType(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	key := strings.TrimSpace(reMultiWS.ReplaceAllString(strings.NewReplacer("_", " ", "-", " ").Replace(strings.ToLower(trimmed)), " "))
	switch key {
	case "fcl", "full container", "full container load":
		return "FCL"
	case "lcl", "less than container", "less than container load", "consolidation":
		return "LCL"
	case "air", "air cargo", "aircargo", "air freight":
		return "Air Cargo"
	case "courier", "courier parcel", "express":
		return "Courier"
	case "breakbulk", "break bulk":
		return "Breakbulk"
	default:
		return trimmed
	}
}

var shipmentStatusAliases = map[string]string{
	"docs rcvd":           "docs-rcvd",
	"docu received":       "docs-rcvd",
	"documents received":  "docs-rcvd",
	"docs received":       "docs-rcvd",
	"document received":   "docs-rcvd",
	"in transit":          "in-transit",
	"intransit":           "in-transit",
	"transit":             "in-transit",
	"shipped":             "in-transit",
	"departed":            "in-transit",
	"on water":            "in-transit",
	"sailing":             "in-transit",
	"customs clearance":   "customs-clearance",
	"customs":             "customs-clearance",
	"under clearance":     "customs-clearance",
	"clearance":           "customs-clearance",
	"ready dly":           "ready-dly",
	"ready for delivery":  "ready-dly",
	"ready delivery":      "ready-dly",
	"do released":         "ready-dly",
	"in warehouse":        "in-warehouse",
	"warehouse":           "in-warehouse",
	"warehoused":          "in-warehouse",
	"partially delivered": "partially-delivered",
	"partial delivery":    "partially-delivered",
	"delivered":           "delivered",
	"cancelled":           "cancelled",
	"canceled":            "cancelled",
	"finalized":           "finalized",
	"finalised":           "finalized",
	"closed":              "closed",
	"completed":           "completed",
}

func normalizeAllowedShipmentStatus(raw string) (string, bool) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return "", false
	}
	if canonical, ok := allowedShipmentStatuses[trimmed]; ok {
		return canonical, true
	}
	key := strings.TrimSpace(reMultiWS.ReplaceAllString(strings.NewReplacer("_", " ", "-", " ").Replace(trimmed), " "))
	if canonical, ok := shipmentStatusAliases[key]; ok {
		return canonical, true
	}
	return "", false
}

func normalizeExtractedStatus(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if canonical, ok := normalizeAllowedShipmentStatus(trimmed); ok {
		return canonical
	}
	return trimmed
}

func normalizeContainerSizeType(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	compact := strings.NewReplacer("'", "", "\"", "", "`", "", "_", "", "-", "", " ", "").Replace(strings.ToLower(trimmed))
	switch compact {
	case "20", "20ft", "20gp", "20dv", "20dc", "20st", "20standard":
		return "20FT"
	case "40", "40ft", "40gp", "40dv", "40dc", "40st", "40standard":
		return "40FT"
	case "40hc", "40hq", "40fthc", "40highcube", "40fthighcube":
		return "40FT_HC"
	case "45", "45ft", "45hc", "45hq", "45gp":
		return "45FT"
	case "lcl":
		return "LCL"
	case "air":
		return "AIR"
	default:
		return strings.ToUpper(trimmed)
	}
}

func aiResultToExtractedPayload(res models.AIExtractedLogisticsResult) models.GmailExtractedPayload {
	containers := make([]models.GmailExtractedContainer, 0, len(res.Containers))
	seenCont := make(map[string]struct{}, len(res.Containers))
	for _, c := range res.Containers {
		num := strings.ToUpper(strings.TrimSpace(c.ContainerNumber))
		if num == "" {
			continue
		}
		norm := normalizeRef(num)
		if _, exists := seenCont[norm]; exists {
			continue
		}
		seenCont[norm] = struct{}{}
		containers = append(containers, models.GmailExtractedContainer{
			ContainerNumber:   num,
			ContainerSizeType: normalizeContainerSizeType(c.ContainerSizeType),
		})
	}

	// Strict HSN compliance: never populate HSNCode/DutyPercent/SWSPercent/IGSTPercent from AI/invoice.
	lines := make([]models.GmailExtractedLine, 0, len(res.Lines))
	for _, ln := range res.Lines {
		partNo := strings.TrimSpace(ln.PartNumber)
		desc := strings.TrimSpace(ln.Description)
		if partNo == "" && desc == "" {
			continue
		}
		unit := strings.TrimSpace(ln.Unit)
		if unit == "" {
			unit = "NOS"
		}
		lines = append(lines, models.GmailExtractedLine{
			PartNumber:  partNo,
			Description: desc,
			Unit:        unit,
			Quantity:    ln.Quantity,
			UnitPrice:   ln.UnitPrice,
			Matched:     false,
		})
	}

	hasData := strings.TrimSpace(res.InvoiceNumber) != "" ||
		strings.TrimSpace(res.BLAWBNumber) != "" ||
		len(containers) > 0 ||
		len(lines) > 0
	fallbackCat := "UNRELATED"
	if hasData {
		fallbackCat = "MIXED"
	}

	return models.GmailExtractedPayload{
		DocCategory:   normalizeDocCategory(res.DocCategory, fallbackCat),
		SupplierName:  strings.TrimSpace(res.SupplierName),
		GoodsCategory: strings.TrimSpace(res.GoodsCategory),
		Incoterm:      strings.ToUpper(strings.TrimSpace(res.Incoterm)),
		ShipmentMode:  normalizeShipmentMode(res.ShipmentMode),
		ShipmentType:  normalizeShipmentType(res.ShipmentType),
		Status:        normalizeExtractedStatus(res.Status),
		InvoiceNumber: strings.TrimSpace(res.InvoiceNumber),
		InvoiceDate:   strings.TrimSpace(res.InvoiceDate),
		Currency:      strings.ToUpper(strings.TrimSpace(res.Currency)),
		TotalValue:    res.TotalValue,
		BLAWBNumber:   strings.TrimSpace(res.BLAWBNumber),
		BLAWBDate:     strings.TrimSpace(res.BLAWBDate),
		VesselName:    strings.TrimSpace(res.VesselName),
		ForwarderName: strings.TrimSpace(res.ForwarderName),
		CHAName:       strings.TrimSpace(res.CHAName),
		DONumber:      strings.TrimSpace(res.DONumber),
		DOReleaseDate: strings.TrimSpace(res.DOReleaseDate),
		DOStatus:      strings.ToUpper(strings.TrimSpace(res.DOStatus)),
		ETD:           strings.TrimSpace(res.ETD),
		ETA:           strings.TrimSpace(res.ETA),
		RevisedETA:    strings.TrimSpace(res.RevisedETA),
		ActualETD:     strings.TrimSpace(res.ActualETD),
		ActualETA:     strings.TrimSpace(res.ActualETA),
		GrossWeightKg: res.GrossWeightKg,
		Containers:    containers,
		Lines:         lines,
		Notes:         strings.TrimSpace(res.Notes),
		Confidence:    strings.ToUpper(strings.TrimSpace(res.Confidence)),
	}
}

func normalizeDocCategory(raw, fallback string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "PRE_ALERT", "UPCOMING_SHIPMENT", "COMMERCIAL_INVOICE", "BL_DETAILS", "MIXED", "UNRELATED":
		return strings.ToUpper(strings.TrimSpace(raw))
	default:
		if fallback != "" {
			return fallback
		}
		return "MIXED"
	}
}

func deriveProposalAction(docCategory string, hasMatch bool) string {
	if hasMatch {
		return proposalActionUpdate
	}
	if strings.EqualFold(strings.TrimSpace(docCategory), "UNRELATED") {
		return proposalActionNoAction
	}
	return proposalActionCreate
}

func normalizeRef(raw string) string {
	upper := strings.ToUpper(strings.TrimSpace(raw))
	if upper == "" {
		return ""
	}
	return reNonAlnum.ReplaceAllString(upper, "")
}

func matchedShipmentIDVal(m *matchedShipmentRecord) string {
	if m == nil {
		return ""
	}
	return m.ID
}

func nullIfEmpty(s string) any {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return nil
	}
	return trimmed
}

// matchExistingShipment finds an active shipment deterministically: BL/AWB# -> Invoice# -> Container#.
func matchExistingShipment(
	ctx context.Context,
	db *sql.DB,
	extracted models.GmailExtractedPayload,
	resolvedSupplierID string,
) (*matchedShipmentRecord, string, error) {
	// 1. BL / AWB Number
	if normBL := normalizeRef(extracted.BLAWBNumber); normBL != "" {
		candidates, err := queryActiveShipments(ctx, db, `TRIM(COALESCE(s.bl_awb_number, '')) != ''`)
		if err != nil {
			return nil, "", err
		}
		var best *matchedShipmentRecord
		for i := range candidates {
			if normalizeRef(candidates[i].BLAWBNumber) == normBL {
				if resolvedSupplierID != "" && candidates[i].SupplierID == resolvedSupplierID {
					c := candidates[i]
					return &c, fmt.Sprintf("Matched by BL/AWB %s", strings.TrimSpace(extracted.BLAWBNumber)), nil
				}
				if best == nil {
					c := candidates[i]
					best = &c
				}
			}
		}
		if best != nil {
			return best, fmt.Sprintf("Matched by BL/AWB %s", strings.TrimSpace(extracted.BLAWBNumber)), nil
		}
	}

	// 2. Invoice Number (disambiguated by resolvedSupplierID when multiple suppliers share an invoice#)
	if rawInv := strings.TrimSpace(extracted.InvoiceNumber); rawInv != "" {
		normInv := normalizeRef(rawInv)
		candidates, err := queryActiveShipments(ctx, db, `TRIM(COALESCE(s.invoice_number, '')) != ''`)
		if err != nil {
			return nil, "", err
		}
		var exactBest, normBest *matchedShipmentRecord
		for i := range candidates {
			c := candidates[i]
			if strings.EqualFold(strings.TrimSpace(c.InvoiceNumber), rawInv) {
				if resolvedSupplierID != "" && c.SupplierID == resolvedSupplierID {
					return &c, fmt.Sprintf("Matched by Invoice %s", rawInv), nil
				}
				if exactBest == nil {
					copyC := c
					exactBest = &copyC
				}
			} else if normInv != "" && normalizeRef(c.InvoiceNumber) == normInv {
				if resolvedSupplierID != "" && c.SupplierID == resolvedSupplierID {
					return &c, fmt.Sprintf("Matched by Invoice %s", rawInv), nil
				}
				if normBest == nil {
					copyC := c
					normBest = &copyC
				}
			}
		}
		if exactBest != nil {
			return exactBest, fmt.Sprintf("Matched by Invoice %s", rawInv), nil
		}
		if normBest != nil {
			return normBest, fmt.Sprintf("Matched by Invoice %s", rawInv), nil
		}
	}

	// 3. Container Number (via shipment_containers or legacy shipments.container_number)
	// Guard against reused/consolidated containers: never match terminal, frozen/reconciled-BOE,
	// or BL/Invoice/Supplier-conflicting shipments by container number alone.
	if len(extracted.Containers) > 0 {
		for _, cont := range extracted.Containers {
			normCont := normalizeRef(cont.ContainerNumber)
			if normCont == "" {
				continue
			}
			rows, err := db.QueryContext(ctx, `
				SELECT sc.shipment_id, sc.container_number
				FROM shipment_containers sc
				JOIN shipments s ON s.id = sc.shipment_id
				WHERE sc.deleted_at IS NULL
				  AND s.deleted_at IS NULL
				ORDER BY COALESCE(s.created_at, '') DESC, s.id DESC`)
			if err != nil {
				return nil, "", fmt.Errorf("query shipment_containers for match: %w", err)
			}
			var candidateIDs []string
			seenSID := make(map[string]struct{})
			for rows.Next() {
				var sid, cNum string
				if scanErr := rows.Scan(&sid, &cNum); scanErr != nil {
					_ = rows.Close()
					return nil, "", scanErr
				}
				if normalizeRef(cNum) == normCont {
					if _, seen := seenSID[sid]; !seen {
						seenSID[sid] = struct{}{}
						candidateIDs = append(candidateIDs, sid)
					}
				}
			}
			if rowsErr := rows.Err(); rowsErr != nil {
				_ = rows.Close()
				return nil, "", rowsErr
			}
			_ = rows.Close()

			if len(candidateIDs) > 0 {
				var containerCandidates []matchedShipmentRecord
				for _, sid := range candidateIDs {
					sh, shErr := loadActiveShipmentByID(ctx, db, sid)
					if errors.Is(shErr, sql.ErrNoRows) {
						continue
					}
					if shErr != nil {
						return nil, "", fmt.Errorf("load container candidate shipment %s: %w", sid, shErr)
					}
					containerCandidates = append(containerCandidates, sh)
				}
				best, eligErr := pickBestEligibleContainerMatch(ctx, db, containerCandidates, extracted, resolvedSupplierID)
				if eligErr != nil {
					return nil, "", eligErr
				}
				if best != nil {
					return best, fmt.Sprintf("Matched by Container %s", cont.ContainerNumber), nil
				}
			}

			// Fallback to legacy shipments.container_number column
			legacyCandidates, err := queryActiveShipments(ctx, db, `TRIM(COALESCE(s.container_number, '')) != ''`)
			if err != nil {
				return nil, "", err
			}
			var legacyMatched []matchedShipmentRecord
			for i := range legacyCandidates {
				if containerSummaryMatches(legacyCandidates[i].ContainerNo, normCont) {
					legacyMatched = append(legacyMatched, legacyCandidates[i])
				}
			}
			if len(legacyMatched) > 0 {
				legacyBest, eligErr := pickBestEligibleContainerMatch(ctx, db, legacyMatched, extracted, resolvedSupplierID)
				if eligErr != nil {
					return nil, "", eligErr
				}
				if legacyBest != nil {
					return legacyBest, fmt.Sprintf("Matched by Container %s", cont.ContainerNumber), nil
				}
			}
		}
	}

	return nil, "", nil
}

func isTerminalShipmentStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "delivered", "completed", "finalized", "closed", "cancelled":
		return true
	default:
		return false
	}
}

func containerSummaryMatches(rawSummary, normTarget string) bool {
	if normTarget == "" {
		return false
	}
	if normalizeRef(rawSummary) == normTarget {
		return true
	}
	for _, part := range strings.FieldsFunc(rawSummary, func(r rune) bool {
		return r == ',' || r == ';' || r == '/'
	}) {
		if normalizeRef(part) == normTarget {
			return true
		}
	}
	return false
}

// isEligibleContainerMatch verifies that a shipment matched solely by container number is still open/mutable
// and does not conflict with extracted supplier, BL/AWB, or commercial invoice references.
func isEligibleContainerMatch(
	ctx context.Context,
	db *sql.DB,
	sh matchedShipmentRecord,
	extracted models.GmailExtractedPayload,
	resolvedSupplierID string,
) (bool, error) {
	if sh.IsFrozen || isTerminalShipmentStatus(sh.Status) {
		return false, nil
	}
	blockedReason, err := checkShipmentBlockedReason(ctx, db, sh)
	if err != nil {
		return false, err
	}
	if blockedReason != "" {
		return false, nil
	}
	if resolvedSupplierID != "" && strings.TrimSpace(sh.SupplierID) != "" && strings.TrimSpace(sh.SupplierID) != resolvedSupplierID {
		return false, nil
	}
	if extBL, shipBL := normalizeRef(extracted.BLAWBNumber), normalizeRef(sh.BLAWBNumber); extBL != "" && shipBL != "" && extBL != shipBL {
		return false, nil
	}
	if extInv, shipInv := normalizeRef(extracted.InvoiceNumber), normalizeRef(sh.InvoiceNumber); extInv != "" && shipInv != "" && extInv != shipInv {
		return false, nil
	}
	return true, nil
}

func pickBestEligibleContainerMatch(
	ctx context.Context,
	db *sql.DB,
	candidates []matchedShipmentRecord,
	extracted models.GmailExtractedPayload,
	resolvedSupplierID string,
) (*matchedShipmentRecord, error) {
	var fallback *matchedShipmentRecord
	for i := range candidates {
		sh := candidates[i]
		eligible, err := isEligibleContainerMatch(ctx, db, sh, extracted, resolvedSupplierID)
		if err != nil {
			return nil, err
		}
		if !eligible {
			continue
		}
		if resolvedSupplierID != "" && sh.SupplierID == resolvedSupplierID {
			c := sh
			return &c, nil
		}
		if fallback == nil {
			c := sh
			fallback = &c
		}
	}
	return fallback, nil
}

const shipmentSelectCols = `
	SELECT s.id, s.supplier_id, COALESCE(sup.supplier_name, ''),
	       s.invoice_number, s.invoice_date, s.goods_category,
	       s.invoice_value, s.invoice_currency, s.incoterm,
	       COALESCE(s.shipment_mode, ''), COALESCE(s.shipment_type, ''),
	       COALESCE(s.bl_awb_number, ''), COALESCE(s.bl_awb_date, ''),
	       COALESCE(s.vessel_name, ''), COALESCE(s.container_number, ''),
	       COALESCE(s.gross_weight_kg, 0),
	       COALESCE(s.etd, ''), COALESCE(s.eta, ''),
	       COALESCE(s.revised_eta, ''), COALESCE(s.actual_etd, ''), COALESCE(s.actual_eta, ''),
	       COALESCE(s.boe_id, ''), COALESCE(s.forwarder_name, ''), COALESCE(s.cha_name, ''),
	       COALESCE(s.do_number, ''), COALESCE(s.do_release_date, ''), COALESCE(s.do_status, ''),
	       COALESCE(s.status, ''), s.is_frozen
	FROM shipments s
	LEFT JOIN suppliers sup ON sup.id = s.supplier_id`

func scanMatchedShipment(scanner interface{ Scan(dest ...any) error }) (matchedShipmentRecord, error) {
	var sh matchedShipmentRecord
	err := scanner.Scan(
		&sh.ID, &sh.SupplierID, &sh.SupplierName,
		&sh.InvoiceNumber, &sh.InvoiceDate, &sh.GoodsCategory,
		&sh.InvoiceValue, &sh.Currency, &sh.Incoterm,
		&sh.ShipmentMode, &sh.ShipmentType,
		&sh.BLAWBNumber, &sh.BLAWBDate,
		&sh.VesselName, &sh.ContainerNo,
		&sh.GrossWeightKg,
		&sh.ETD, &sh.ETA,
		&sh.RevisedETA, &sh.ActualETD, &sh.ActualETA,
		&sh.BOEID, &sh.ForwarderName, &sh.CHAName,
		&sh.DONumber, &sh.DOReleaseDate, &sh.DOStatus,
		&sh.Status, &sh.IsFrozen,
	)
	return sh, err
}

type rowContextQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func loadActiveShipmentByID(ctx context.Context, q rowContextQuerier, id string) (matchedShipmentRecord, error) {
	row := q.QueryRowContext(ctx, shipmentSelectCols+` WHERE s.id = ? AND s.deleted_at IS NULL`, strings.TrimSpace(id))
	return scanMatchedShipment(row)
}

func queryActiveShipments(ctx context.Context, db *sql.DB, extraWhere string) ([]matchedShipmentRecord, error) {
	where := "s.deleted_at IS NULL"
	if strings.TrimSpace(extraWhere) != "" {
		where += " AND " + extraWhere
	}
	rows, err := db.QueryContext(ctx, shipmentSelectCols+` WHERE `+where+` ORDER BY COALESCE(s.created_at, '') DESC, s.id DESC`)
	if err != nil {
		return nil, fmt.Errorf("query active shipments: %w", err)
	}
	defer rows.Close()

	var out []matchedShipmentRecord
	for rows.Next() {
		sh, scanErr := scanMatchedShipment(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("scan shipment: %w", scanErr)
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

func emptyProposalDiff() models.GmailProposalDiff {
	return models.GmailProposalDiff{
		Fields:        []models.GmailDiffField{},
		AddContainers: []models.GmailExtractedContainer{},
		InvoiceAction: "NONE",
	}
}

// buildShipmentDiff computes scalar field diffs, new containers (ADD_CONTAINER), invoice staging
// (ADD_INVOICE vs invoiceAlreadyExists), and frozen/reconciled BOE protection warnings.
func buildShipmentDiff(ctx context.Context, db *sql.DB, sh matchedShipmentRecord, extracted models.GmailExtractedPayload) (models.GmailProposalDiff, error) {
	diff := models.GmailProposalDiff{
		MatchedShipmentID:    sh.ID,
		MatchedInvoiceNumber: sh.InvoiceNumber,
		MatchedBLAWBNumber:   sh.BLAWBNumber,
		MatchedSupplierID:    sh.SupplierID,
		MatchedSupplierName:  sh.SupplierName,
		Fields:               []models.GmailDiffField{},
		AddContainers:        []models.GmailExtractedContainer{},
		InvoiceAction:        "NONE",
	}

	appendEmptyOnly := func(field, label, oldVal, newVal string) {
		o := strings.TrimSpace(oldVal)
		n := strings.TrimSpace(newVal)
		if o == "" && n != "" {
			diff.Fields = append(diff.Fields, models.GmailDiffField{
				Field:    field,
				Label:    label,
				OldValue: "",
				NewValue: n,
				Selected: true,
			})
		}
	}

	appendLiveUpdate := func(field, label, oldVal, newVal string, caseInsensitive bool) {
		o := strings.TrimSpace(oldVal)
		n := strings.TrimSpace(newVal)
		if n == "" {
			return
		}
		same := o == n
		if caseInsensitive {
			same = strings.EqualFold(o, n)
		}
		if !same {
			diff.Fields = append(diff.Fields, models.GmailDiffField{
				Field:    field,
				Label:    label,
				OldValue: o,
				NewValue: n,
				Selected: true,
			})
		}
	}

	// Empty-only scalar fields
	appendEmptyOnly("goodsCategory", "Goods Category", sh.GoodsCategory, extracted.GoodsCategory)
	appendEmptyOnly("incoterm", "Incoterm", sh.Incoterm, extracted.Incoterm)
	appendEmptyOnly("shipmentMode", "Shipment Mode", sh.ShipmentMode, extracted.ShipmentMode)
	appendEmptyOnly("shipmentType", "Shipment Type", sh.ShipmentType, extracted.ShipmentType)
	appendEmptyOnly("invoiceNumber", "Invoice Number", sh.InvoiceNumber, extracted.InvoiceNumber)
	appendEmptyOnly("invoiceDate", "Invoice Date", sh.InvoiceDate, extracted.InvoiceDate)
	appendEmptyOnly("invoiceCurrency", "Currency", sh.Currency, extracted.Currency)
	if sh.InvoiceValue == 0 && extracted.TotalValue > 0 {
		diff.Fields = append(diff.Fields, models.GmailDiffField{
			Field:    "invoiceValue",
			Label:    "Invoice Value",
			OldValue: "",
			NewValue: strconv.FormatFloat(extracted.TotalValue, 'f', -1, 64),
			Selected: true,
		})
	}
	appendEmptyOnly("etd", "Planned ETD", sh.ETD, extracted.ETD)
	appendEmptyOnly("eta", "Planned ETA", sh.ETA, extracted.ETA)

	// Live transit / schedule / logistics update fields
	appendLiveUpdate("blAwbNumber", "BL / AWB Number", sh.BLAWBNumber, extracted.BLAWBNumber, true)
	appendLiveUpdate("blAwbDate", "BL / AWB Date", sh.BLAWBDate, extracted.BLAWBDate, false)
	appendLiveUpdate("vesselName", "Vessel Name", sh.VesselName, extracted.VesselName, false)
	appendLiveUpdate("forwarderName", "Forwarder", sh.ForwarderName, extracted.ForwarderName, false)
	appendLiveUpdate("chaName", "CHA", sh.CHAName, extracted.CHAName, false)
	appendLiveUpdate("doNumber", "DO Number", sh.DONumber, extracted.DONumber, false)
	appendLiveUpdate("doReleaseDate", "DO Release Date", sh.DOReleaseDate, extracted.DOReleaseDate, false)
	appendLiveUpdate("doStatus", "DO Status", sh.DOStatus, extracted.DOStatus, true)
	appendLiveUpdate("revisedEta", "Revised ETA", sh.RevisedETA, extracted.RevisedETA, false)
	appendLiveUpdate("actualEtd", "Actual ETD", sh.ActualETD, extracted.ActualETD, false)
	appendLiveUpdate("actualEta", "Actual ETA", sh.ActualETA, extracted.ActualETA, false)
	if extracted.GrossWeightKg > 0 && math.Abs(sh.GrossWeightKg-extracted.GrossWeightKg) > 0.001 {
		oldStr := ""
		if sh.GrossWeightKg > 0 {
			oldStr = strconv.FormatFloat(sh.GrossWeightKg, 'f', -1, 64)
		}
		diff.Fields = append(diff.Fields, models.GmailDiffField{
			Field:    "grossWeightKg",
			Label:    "Gross Weight (Kg)",
			OldValue: oldStr,
			NewValue: strconv.FormatFloat(extracted.GrossWeightKg, 'f', -1, 64),
			Selected: true,
		})
	}

	// Containers: detect new containers not yet present on shipment_containers / shipments.container_number
	existingConts := make(map[string]struct{})
	if normLegacy := normalizeRef(sh.ContainerNo); normLegacy != "" {
		existingConts[normLegacy] = struct{}{}
	}
	contRows, err := db.QueryContext(ctx, `
		SELECT container_number
		FROM shipment_containers
		WHERE shipment_id = ? AND deleted_at IS NULL`, sh.ID,
	)
	if err != nil {
		return diff, fmt.Errorf("query existing containers: %w", err)
	}
	for contRows.Next() {
		var cNum string
		if scanErr := contRows.Scan(&cNum); scanErr != nil {
			_ = contRows.Close()
			return diff, scanErr
		}
		if norm := normalizeRef(cNum); norm != "" {
			existingConts[norm] = struct{}{}
		}
	}
	if rowsErr := contRows.Err(); rowsErr != nil {
		_ = contRows.Close()
		return diff, rowsErr
	}
	_ = contRows.Close()

	for _, c := range extracted.Containers {
		norm := normalizeRef(c.ContainerNumber)
		if norm == "" {
			continue
		}
		if _, exists := existingConts[norm]; !exists {
			existingConts[norm] = struct{}{}
			diff.AddContainers = append(diff.AddContainers, c)
		}
	}

	// Invoice & line items check
	hasExtractedInvoice := len(extracted.Lines) > 0 || strings.TrimSpace(extracted.InvoiceNumber) != "" || extracted.TotalValue > 0
	if hasExtractedInvoice {
		var invID, invStatus string
		invErr := db.QueryRowContext(ctx, `
			SELECT id, status
			FROM invoices
			WHERE shipment_id = ? AND deleted_at IS NULL
			ORDER BY id DESC
			LIMIT 1`, sh.ID,
		).Scan(&invID, &invStatus)
		if invErr != nil && !errors.Is(invErr, sql.ErrNoRows) {
			return diff, fmt.Errorf("check existing shipment invoice: %w", invErr)
		}
		if invErr == nil && invID != "" {
			diff.InvoiceAlreadyExists = true
			diff.ExistingInvoiceID = invID
			diff.ExistingInvoiceStatus = invStatus
			diff.InvoiceAction = "NONE"
		} else {
			diff.InvoiceAction = "ADD_INVOICE"
		}
	}

	blockedReason, err := checkShipmentBlockedReason(ctx, db, sh)
	if err != nil {
		return diff, err
	}
	diff.BlockedReason = blockedReason

	return diff, nil
}

func checkShipmentBlockedReason(ctx context.Context, q rowContextQuerier, sh matchedShipmentRecord) (string, error) {
	if sh.IsFrozen {
		return fmt.Sprintf("Shipment %s is frozen and locked against automated updates.", sh.ID), nil
	}

	var reconStatus string
	err := q.QueryRowContext(ctx, `
		SELECT status
		FROM boe_calculations
		WHERE shipment_id = ?
		  AND deleted_at IS NULL
		  AND LOWER(TRIM(status)) IN ('reconciled', 'closed')
		ORDER BY created_at DESC, id DESC
		LIMIT 1`, sh.ID,
	).Scan(&reconStatus)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("check BOE calculation reconciliation: %w", err)
	}
	if err == nil && reconStatus != "" {
		return fmt.Sprintf("Shipment %s has a %s BOE and cannot be overwritten.", sh.ID, reconStatus), nil
	}

	var boeStage, beNumber string
	err = q.QueryRowContext(ctx, `
		SELECT COALESCE(bd.boe_stage, ''), COALESCE(bd.be_number, '')
		FROM boe_details bd
		WHERE bd.deleted_at IS NULL
		  AND UPPER(TRIM(COALESCE(bd.boe_stage, ''))) = 'FINAL_COPY'
		  AND (
		      bd.id = ?
		      OR EXISTS (
		          SELECT 1
		          FROM boe_calculations bc
		          WHERE bc.shipment_id = ? AND bc.boe_id = bd.id AND bc.deleted_at IS NULL
		      )
		  )
		LIMIT 1`, sh.BOEID, sh.ID,
	).Scan(&boeStage, &beNumber)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("check BOE stage: %w", err)
	}
	if err == nil && boeStage != "" {
		if beNumber != "" {
			return fmt.Sprintf("Shipment %s is linked to finalized BOE %s (%s) and cannot be overwritten.", sh.ID, beNumber, boeStage), nil
		}
		return fmt.Sprintf("Shipment %s is linked to a finalized BOE (%s) and cannot be overwritten.", sh.ID, boeStage), nil
	}

	return "", nil
}

// ValidateProposalMasters strictly checks Supplier and Item Master matches for a proposal,
// populates HSN/duty/SWS/IGST preview fields exclusively from items (never from AI/invoice),
// and produces a detailed missing-masters alert when any dependency is missing.
func ValidateProposalMasters(
	ctx context.Context,
	db *sql.DB,
	extracted *models.GmailExtractedPayload,
	proposalAction string,
	existingSupplierID string,
	matchedShipment *matchedShipmentRecord,
) (string, models.GmailMissingMastersAlert, error) {
	invNo := strings.TrimSpace(extracted.InvoiceNumber)
	alert := models.GmailMissingMastersAlert{
		InvoiceNumber: invNo,
		MissingParts:  []models.GmailMissingPartInfo{},
	}

	// Always clear and re-hydrate Item Master preview fields strictly from items table.
	for i := range extracted.Lines {
		ln := &extracted.Lines[i]
		ln.ItemID = ""
		ln.MasterItemDescription = ""
		ln.MasterUnit = ""
		ln.HSNCode = ""
		ln.DutyPercent = 0
		ln.SWSPercent = 0
		ln.IGSTPercent = 0
		ln.MasterUnitPrice = 0
		ln.PriceDiverged = false
		ln.Matched = false

		partNo := strings.TrimSpace(ln.PartNumber)
		if partNo == "" {
			if proposalAction != proposalActionNoAction {
				alert.MissingParts = append(alert.MissingParts, models.GmailMissingPartInfo{
					PartNumber:    "",
					Description:   strings.TrimSpace(ln.Description),
					InvoiceNumber: invNo,
				})
			}
			continue
		}

		item, found, err := lookupActiveItemByPartNumber(ctx, db, partNo)
		if err != nil {
			return "", alert, err
		}
		if !found {
			if proposalAction != proposalActionNoAction {
				alert.MissingParts = append(alert.MissingParts, models.GmailMissingPartInfo{
					PartNumber:    partNo,
					Description:   strings.TrimSpace(ln.Description),
					InvoiceNumber: invNo,
				})
			}
			continue
		}

		ln.Matched = true
		ln.ItemID = item.ID
		ln.MasterItemDescription = item.Description
		ln.MasterUnit = item.Unit
		ln.HSNCode = item.HSNCode
		ln.DutyPercent = parseMasterPercent(item.BCD)
		ln.SWSPercent = parseMasterPercent(item.SWS)
		ln.IGSTPercent = parseMasterPercent(item.IGST)
		ln.MasterUnitPrice = item.UnitPrice
		ln.PriceDiverged = item.UnitPrice > 0 && ln.UnitPrice > 0 && math.Abs(ln.UnitPrice-item.UnitPrice) > 0.0001
	}

	if proposalAction == proposalActionNoAction {
		return "", alert, nil
	}

	resolvedSupplierID, _, err := resolveSupplierMaster(ctx, db, extracted.SupplierName, existingSupplierID)
	if err != nil {
		return "", alert, err
	}
	if resolvedSupplierID == "" && proposalAction == proposalActionUpdate && matchedShipment != nil && strings.TrimSpace(matchedShipment.SupplierID) != "" {
		supID, _, supErr := resolveSupplierMaster(ctx, db, "", matchedShipment.SupplierID)
		if supErr != nil {
			return "", alert, supErr
		}
		resolvedSupplierID = supID
	}

	if resolvedSupplierID == "" {
		alert.MissingSupplier = true
		alert.MissingSupplierName = strings.TrimSpace(extracted.SupplierName)
	}

	alert.HasMissing = alert.MissingSupplier || len(alert.MissingParts) > 0
	if alert.HasMissing {
		refLabel := "this email"
		if invNo != "" {
			refLabel = fmt.Sprintf("Invoice %s", invNo)
		} else if bl := strings.TrimSpace(extracted.BLAWBNumber); bl != "" {
			refLabel = fmt.Sprintf("BL/AWB %s", bl)
		}

		var segments []string
		if alert.MissingSupplier {
			if alert.MissingSupplierName != "" {
				segments = append(segments, fmt.Sprintf("Supplier '%s'", alert.MissingSupplierName))
			} else {
				segments = append(segments, "Supplier (unidentified)")
			}
		}
		if len(alert.MissingParts) > 0 {
			parts := make([]string, 0, len(alert.MissingParts))
			for _, p := range alert.MissingParts {
				if p.PartNumber != "" {
					parts = append(parts, p.PartNumber)
				} else if p.Description != "" {
					parts = append(parts, fmt.Sprintf("(blank part: %s)", p.Description))
				} else {
					parts = append(parts, "(blank part number)")
				}
			}
			segments = append(segments, fmt.Sprintf("Part No(s): %s", strings.Join(parts, ", ")))
		}
		alert.Message = fmt.Sprintf(
			"Unavailable / not matched for %s: %s. Create missing Masters and click Recheck Masters.",
			refLabel,
			strings.Join(segments, "; "),
		)
	}

	return resolvedSupplierID, alert, nil
}

func resolveSupplierMaster(ctx context.Context, db *sql.DB, extractedName, preferredID string) (string, string, error) {
	if pid := strings.TrimSpace(preferredID); pid != "" {
		var id, name string
		err := db.QueryRowContext(ctx, `
			SELECT id, supplier_name
			FROM suppliers
			WHERE id = ? AND deleted_at IS NULL AND is_active = 1
			LIMIT 1`, pid,
		).Scan(&id, &name)
		if err == nil && id != "" {
			return id, name, nil
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", "", fmt.Errorf("lookup supplier by id: %w", err)
		}
	}

	raw := strings.TrimSpace(extractedName)
	if raw == "" {
		return "", "", nil
	}

	rows, err := db.QueryContext(ctx, `
		SELECT id, supplier_name, COALESCE(short_name, '')
		FROM suppliers
		WHERE deleted_at IS NULL AND is_active = 1
		ORDER BY supplier_name ASC, id ASC`)
	if err != nil {
		return "", "", fmt.Errorf("list active suppliers: %w", err)
	}
	defer rows.Close()

	var all []supplierMasterMatch
	for rows.Next() {
		var s supplierMasterMatch
		if scanErr := rows.Scan(&s.ID, &s.Name, &s.ShortName); scanErr != nil {
			return "", "", scanErr
		}
		all = append(all, s)
	}
	if err := rows.Err(); err != nil {
		return "", "", err
	}

	// Pass 1: exact case-insensitive match on supplier_name or short_name
	for _, s := range all {
		if strings.EqualFold(strings.TrimSpace(s.Name), raw) ||
			(strings.TrimSpace(s.ShortName) != "" && strings.EqualFold(strings.TrimSpace(s.ShortName), raw)) {
			return s.ID, s.Name, nil
		}
	}

	// Pass 2: normalized company-name match (ignoring corporate suffixes, punctuation & Unicode spaces)
	targetNorm := normalizeSupplierName(raw)
	if targetNorm == "" {
		return "", "", nil
	}
	var normMatches []supplierMasterMatch
	for _, s := range all {
		if normalizeSupplierName(s.Name) == targetNorm ||
			(strings.TrimSpace(s.ShortName) != "" && normalizeSupplierName(s.ShortName) == targetNorm) {
			normMatches = append(normMatches, s)
		}
	}
	if len(normMatches) == 1 {
		return normMatches[0].ID, normMatches[0].Name, nil
	}
	if len(normMatches) > 1 {
		return "", "", nil
	}

	// Pass 3: unique core-token prefix match (e.g., "INZI Controls Co., Ltd. (Korea)" vs "INZI Controls Co Ltd")
	targetCore := coreSupplierTokens(raw)
	if len(targetCore) >= 2 {
		var prefixMatches []supplierMasterMatch
		for _, s := range all {
			if tokenPrefixMatch(targetCore, coreSupplierTokens(s.Name)) ||
				(strings.TrimSpace(s.ShortName) != "" && tokenPrefixMatch(targetCore, coreSupplierTokens(s.ShortName))) {
				prefixMatches = append(prefixMatches, s)
			}
		}
		if len(prefixMatches) == 1 {
			return prefixMatches[0].ID, prefixMatches[0].Name, nil
		}
	}
	return "", "", nil
}

func tokenizeSupplierAlnum(raw string) []string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if lower == "" {
		return nil
	}
	var tokens []string
	var cur strings.Builder
	for _, r := range lower {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	// Strip common leading honorific prefixes ("M/s", "M/s.", "Ms", "Messrs").
	if len(tokens) >= 3 && tokens[0] == "m" && tokens[1] == "s" {
		tokens = tokens[2:]
	} else if len(tokens) >= 2 && (tokens[0] == "ms" || tokens[0] == "messrs") {
		tokens = tokens[1:]
	}
	return tokens
}

func normalizeSupplierName(raw string) string {
	tokens := tokenizeSupplierAlnum(raw)
	if len(tokens) == 0 {
		return ""
	}
	// Strip trailing corporate suffix words iteratively (e.g. "co ltd", "pvt ltd", "co., ltd.").
	for len(tokens) > 1 {
		last := tokens[len(tokens)-1]
		if !supplierCorpTokens[last] {
			break
		}
		tokens = tokens[:len(tokens)-1]
		if len(tokens) > 1 && tokens[len(tokens)-1] == "and" && (last == "co" || last == "company") {
			tokens = tokens[:len(tokens)-1]
		}
	}
	return strings.Join(tokens, " ")
}

func coreSupplierTokens(raw string) []string {
	tokens := tokenizeSupplierAlnum(raw)
	if len(tokens) == 0 {
		return nil
	}
	core := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		if !supplierCorpTokens[tok] {
			core = append(core, tok)
		}
	}
	if len(core) == 0 {
		return tokens
	}
	return core
}

func tokenPrefixMatch(a, b []string) bool {
	if len(a) < 2 || len(b) < 2 {
		return false
	}
	shorter, longer := a, b
	if len(b) < len(a) {
		shorter, longer = b, a
	}
	for i := range shorter {
		if shorter[i] != longer[i] {
			return false
		}
	}
	return true
}

func emailAIInstructionKey(emailID string) string {
	return "gmail_ai_instruction_" + strings.TrimSpace(emailID)
}

func saveEmailAIInstruction(ctx context.Context, db *sql.DB, emailID, instruction string) error {
	key := emailAIInstructionKey(emailID)
	trimmed := strings.TrimSpace(instruction)
	if trimmed == "" {
		_, err := db.ExecContext(ctx, `DELETE FROM app_settings WHERE key = ?`, key)
		return err
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO app_settings (key, value, updated_at)
		VALUES (?, ?, strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, trimmed,
	)
	return err
}

func loadEmailAIInstruction(ctx context.Context, db *sql.DB, emailID string) string {
	var raw string
	err := db.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = ?`, emailAIInstructionKey(emailID)).Scan(&raw)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(raw)
}

func applyEditedLinesToPayload(existing []models.GmailExtractedLine, edited []models.ApproveGmailInvoiceLineInput) []models.GmailExtractedLine {
	out := make([]models.GmailExtractedLine, 0, len(edited))
	for i, ed := range edited {
		pn := strings.TrimSpace(ed.PartNumber)
		desc := strings.TrimSpace(ed.Description)
		unit := strings.TrimSpace(ed.Unit)
		if i < len(existing) {
			if desc == "" {
				desc = existing[i].Description
			}
			if unit == "" {
				unit = existing[i].Unit
			}
		}
		if unit == "" {
			unit = "NOS"
		}
		if pn == "" && desc == "" {
			continue
		}
		out = append(out, models.GmailExtractedLine{
			PartNumber:      pn,
			Description:     desc,
			Unit:            unit,
			Quantity:        ed.Quantity,
			UnitPrice:       ed.UnitPrice,
			ContainerNumber: strings.TrimSpace(ed.ContainerNumber),
		})
	}
	return out
}

func attachmentExtractedTexts(atts []models.AIExtractedLogisticsAttachment) []string {
	out := make([]string, 0, len(atts))
	for _, a := range atts {
		if strings.TrimSpace(a.ExtractedText) != "" {
			out = append(out, a.ExtractedText)
		}
	}
	return out
}

func resolveAlternatePartNumbersFromAttachments(ctx context.Context, db *sql.DB, emailID string, extracted *models.GmailExtractedPayload) {
	rows, err := db.QueryContext(ctx, `
		SELECT extracted_text
		FROM gmail_agent_attachments
		WHERE email_id = ? AND prep_status = ? AND TRIM(extracted_text) != ''`,
		emailID, attPrepReady,
	)
	if err != nil {
		return
	}
	defer rows.Close()
	var texts []string
	for rows.Next() {
		var txt string
		if rows.Scan(&txt) == nil && strings.TrimSpace(txt) != "" {
			texts = append(texts, txt)
		}
	}
	resolveAlternatePartNumbersFromTexts(extracted, ctx, db, texts)
}

func resolveAlternatePartNumbersFromTexts(extracted *models.GmailExtractedPayload, ctx context.Context, db *sql.DB, texts []string) {
	if extracted == nil || len(extracted.Lines) == 0 || len(texts) == 0 {
		return
	}
	altLookup := extractMarkdownAltPartMap(texts)
	if len(altLookup) == 0 {
		return
	}
	for i := range extracted.Lines {
		ln := &extracted.Lines[i]
		pn := strings.TrimSpace(ln.PartNumber)
		if pn == "" {
			continue
		}
		if _, found, err := lookupActiveItemByPartNumber(ctx, db, pn); err == nil && found {
			continue
		}
		for _, cand := range altLookup[normalizeRef(pn)] {
			if item, found, err := lookupActiveItemByPartNumber(ctx, db, cand); err == nil && found {
				ln.PartNumber = item.PartNumber
				break
			}
		}
	}
}

func extractMarkdownAltPartMap(texts []string) map[string][]string {
	out := make(map[string][]string)
	addPair := func(a, b string) {
		na := normalizeRef(a)
		nb := normalizeRef(b)
		if na == "" || nb == "" || na == nb {
			return
		}
		out[na] = append(out[na], b)
		out[nb] = append(out[nb], a)
	}

	for _, raw := range texts {
		lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
		for i := 0; i+1 < len(lines); i++ {
			hdr := strings.TrimSpace(lines[i])
			sep := strings.TrimSpace(lines[i+1])
			if !strings.HasPrefix(hdr, "|") || !strings.Contains(sep, "---") {
				continue
			}
			cols := strings.Split(strings.Trim(hdr, "|"), "|")
			partIdx, altIdx := -1, -1
			for ci, c := range cols {
				lc := strings.ToLower(strings.TrimSpace(c))
				if lc == "part no." || lc == "part no" {
					partIdx = ci
				} else if lc == "alt part no." || lc == "alt part no" {
					altIdx = ci
				}
			}
			if partIdx < 0 || altIdx < 0 {
				continue
			}
			for j := i + 2; j < len(lines); j++ {
				rowLine := strings.TrimSpace(lines[j])
				if !strings.HasPrefix(rowLine, "|") {
					break
				}
				vals := strings.Split(strings.Trim(rowLine, "|"), "|")
				if partIdx < len(vals) && altIdx < len(vals) {
					addPair(strings.TrimSpace(vals[partIdx]), strings.TrimSpace(vals[altIdx]))
				}
			}
		}
	}
	return out
}

func lookupActiveItemByPartNumber(ctx context.Context, db *sql.DB, partNumber string) (itemMasterMatch, bool, error) {
	pn := strings.TrimSpace(partNumber)
	if pn == "" {
		return itemMasterMatch{}, false, nil
	}
	var item itemMasterMatch
	err := db.QueryRowContext(ctx, `
		SELECT id, part_number, item_description, unit, unit_price, hsn_code,
		       COALESCE(bcd, ''), COALESCE(sws, ''), COALESCE(igst, '')
		FROM items
		WHERE deleted_at IS NULL
		  AND is_active = 1
		  AND LOWER(TRIM(part_number)) = LOWER(TRIM(?))
		LIMIT 1`, pn,
	).Scan(
		&item.ID, &item.PartNumber, &item.Description, &item.Unit, &item.UnitPrice, &item.HSNCode,
		&item.BCD, &item.SWS, &item.IGST,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return itemMasterMatch{}, false, nil
	}
	if err != nil {
		return itemMasterMatch{}, false, fmt.Errorf("lookup item %q: %w", pn, err)
	}
	return item, true, nil
}

func parseMasterPercent(raw string) float64 {
	trimmed := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "%"))
	if trimmed == "" {
		return 0
	}
	v, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		return 0
	}
	return v
}

func loadProposalDetail(ctx context.Context, db *sql.DB, proposalID string) (models.GmailProposalDetail, error) {
	var (
		detail             models.GmailProposalDetail
		matchedShipmentID  sql.NullString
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

	err := db.QueryRowContext(ctx, `
		SELECT p.id, p.email_id, e.gmail_message_id, e.subject, e.from_header, e.forwarded_from, e.received_at,
		       p.proposal_action, p.doc_category, p.approval_status,
		       p.matched_shipment_id, p.match_reason,
		       p.resolved_supplier_id, COALESCE(sup.supplier_name, ''),
		       COALESCE(shp.invoice_number, ''), COALESCE(shp.bl_awb_number, ''),
		       p.model_used, p.created_at, p.updated_at,
		       e.snippet, e.body_text, e.processing_status, e.error_message,
		       p.extracted_json, p.diff_json, p.missing_masters_json,
		       p.approved_shipment_id, p.approved_invoice_id, p.reviewed_by, p.reviewed_at, p.rejection_reason,
		       p.proposal_seq,
		       (SELECT COUNT(*) FROM gmail_agent_proposals ps WHERE ps.email_id = p.email_id AND ps.approval_status <> 'OBSOLETE') AS sibling_count,
		       COALESCE(p.source_attachment_ids_json, '[]'),
		       COALESCE(p.sub_payload_json, '{}'),
		       COALESCE(p.applied_vendor_rules_json, '[]'),
		       COALESCE(p.approved_entity_type, ''),
		       COALESCE(p.approved_entity_id, '')
		FROM gmail_agent_proposals p
		INNER JOIN gmail_agent_emails e ON e.id = p.email_id
		LEFT JOIN suppliers sup ON sup.id = p.resolved_supplier_id AND sup.deleted_at IS NULL
		LEFT JOIN shipments shp ON shp.id = p.approved_shipment_id AND shp.deleted_at IS NULL
		WHERE p.id = ?`, strings.TrimSpace(proposalID),
	).Scan(
		&detail.Summary.ID, &detail.Summary.EmailID, &detail.Summary.GmailMessageID,
		&detail.Summary.Subject, &detail.Summary.FromHeader, &detail.Summary.ForwardedFrom, &detail.Summary.ReceivedAt,
		&detail.Summary.ProposalAction, &detail.Summary.DocCategory, &detail.Summary.ApprovalStatus,
		&matchedShipmentID, &detail.Summary.MatchReason,
		&resolvedSupplierID, &resolvedSupName,
		&approvedInv, &approvedBL,
		&detail.Summary.ModelUsed, &detail.Summary.CreatedAt, &detail.Summary.UpdatedAt,
		&detail.Snippet, &detail.BodyText, &detail.ProcessingStatus, &detail.ErrorMessage,
		&extractedRaw, &diffRaw, &missingRaw,
		&detail.ApprovedShipmentID, &detail.ApprovedInvoiceID, &detail.ReviewedBy, &detail.ReviewedAt, &detail.RejectionReason,
		&detail.Summary.ProposalSeq, &detail.Summary.SiblingCount, &srcAttRaw,
		&detail.SubPayloadJSON, &appliedRulesRaw,
		&detail.ApprovedEntityType, &detail.ApprovedEntityID,
	)
	if strings.TrimSpace(srcAttRaw) != "" {
		_ = json.Unmarshal([]byte(srcAttRaw), &detail.Summary.SourceAttachmentIDs)
	}
	if strings.TrimSpace(appliedRulesRaw) != "" {
		_ = json.Unmarshal([]byte(appliedRulesRaw), &detail.AppliedVendorRules)
		detail.Summary.AppliedRuleCount = len(detail.AppliedVendorRules)
	}
	detail.Summary.ApprovedEntityType = detail.ApprovedEntityType
	detail.Summary.ApprovedEntityID = detail.ApprovedEntityID
	if errors.Is(err, sql.ErrNoRows) {
		return models.GmailProposalDetail{}, gmailErr("proposal not found", nil)
	}
	if err != nil {
		return models.GmailProposalDetail{}, gmailErr("load proposal detail", err)
	}

	detail.Summary.MatchedShipmentID = matchedShipmentID.String
	detail.Summary.ApprovedShipmentID = strings.TrimSpace(detail.ApprovedShipmentID)
	detail.Summary.ResolvedSupplierID = resolvedSupplierID.String
	detail.Summary.ResolvedSupplierName = resolvedSupName.String

	if strings.TrimSpace(extractedRaw) != "" {
		_ = json.Unmarshal([]byte(extractedRaw), &detail.Extracted)
	}
	if detail.Extracted.Containers == nil {
		detail.Extracted.Containers = []models.GmailExtractedContainer{}
	}
	if detail.Extracted.Lines == nil {
		detail.Extracted.Lines = []models.GmailExtractedLine{}
	}

	detail.Diff = emptyProposalDiff()
	if strings.TrimSpace(diffRaw) != "" {
		_ = json.Unmarshal([]byte(diffRaw), &detail.Diff)
	}
	if detail.Diff.Fields == nil {
		detail.Diff.Fields = []models.GmailDiffField{}
	}
	if detail.Diff.AddContainers == nil {
		detail.Diff.AddContainers = []models.GmailExtractedContainer{}
	}

	detail.MissingMasters = models.GmailMissingMastersAlert{
		MissingParts: []models.GmailMissingPartInfo{},
	}
	if strings.TrimSpace(missingRaw) != "" {
		_ = json.Unmarshal([]byte(missingRaw), &detail.MissingMasters)
	}
	if detail.MissingMasters.MissingParts == nil {
		detail.MissingMasters.MissingParts = []models.GmailMissingPartInfo{}
	}

	detail.Summary.ExtractedSupplier = detail.Extracted.SupplierName
	detail.Summary.InvoiceNumber = detail.Extracted.InvoiceNumber
	if strings.TrimSpace(detail.Summary.InvoiceNumber) == "" && strings.TrimSpace(approvedInv) != "" {
		detail.Summary.InvoiceNumber = strings.TrimSpace(approvedInv)
	}
	detail.Summary.BLAWBNumber = detail.Extracted.BLAWBNumber
	if strings.TrimSpace(detail.Summary.BLAWBNumber) == "" && strings.TrimSpace(approvedBL) != "" {
		detail.Summary.BLAWBNumber = strings.TrimSpace(approvedBL)
	}
	detail.Summary.HasMissingMasters = detail.MissingMasters.HasMissing
	detail.Summary.BlockedReason = detail.Diff.BlockedReason

	single := []models.GmailProposalSummary{detail.Summary}
	annotateDuplicateWarnings(ctx, db, single)
	detail.Summary = single[0]

	attRows, err := db.QueryContext(ctx, `
		SELECT id, email_id, filename, mime_type, size_bytes, extracted_text, prep_status, prep_error,
		       CASE WHEN encrypted_payload IS NOT NULL AND LENGTH(encrypted_payload) > 0 THEN 1 ELSE 0 END,
		       created_at
		FROM gmail_agent_attachments
		WHERE email_id = ?
		ORDER BY created_at ASC, id ASC`, detail.Summary.EmailID,
	)
	if err != nil {
		return models.GmailProposalDetail{}, gmailErr("load proposal attachments", err)
	}
	defer attRows.Close()

	atts := make([]models.GmailEmailAttachmentInfo, 0)
	for attRows.Next() {
		var a models.GmailEmailAttachmentInfo
		var hasPayload int
		if scanErr := attRows.Scan(
			&a.ID, &a.EmailID, &a.Filename, &a.MimeType, &a.SizeBytes,
			&a.ExtractedText, &a.PrepStatus, &a.PrepError, &hasPayload, &a.CreatedAt,
		); scanErr != nil {
			return models.GmailProposalDetail{}, gmailErr("scan proposal attachment", scanErr)
		}
		a.HasPayload = hasPayload == 1
		atts = append(atts, a)
	}
	if err := attRows.Err(); err != nil {
		return models.GmailProposalDetail{}, gmailErr("iterate proposal attachments", err)
	}
	detail.Attachments = atts
	detail.Summary.AttachmentCount = len(atts)

	return detail, nil
}

type activeProposalRef struct {
	ID             string
	ProposalAction string
	ApprovalStatus string
	ShipmentID     string
	SupplierID     string
	NormInv        string
	RawInv         string
	NormBL         string
	RawBL          string
}

func suppliersCompatibleForDup(a, b string) bool {
	sa := strings.TrimSpace(a)
	sb := strings.TrimSpace(b)
	return sa == "" || sb == "" || sa == sb
}

func annotateDuplicateWarnings(ctx context.Context, db *sql.DB, summaries []models.GmailProposalSummary) {
	if db == nil || len(summaries) == 0 {
		return
	}
	rows, err := db.QueryContext(ctx, `
		SELECT p.id, p.proposal_action, p.approval_status,
		       COALESCE(NULLIF(TRIM(p.approved_shipment_id), ''), COALESCE(p.matched_shipment_id, '')),
		       COALESCE(p.resolved_supplier_id, ''),
		       COALESCE(shp.invoice_number, ''), COALESCE(shp.bl_awb_number, ''),
		       p.extracted_json
		FROM gmail_agent_proposals p
		LEFT JOIN shipments shp ON shp.id = p.approved_shipment_id AND shp.deleted_at IS NULL
		WHERE p.approval_status NOT IN (?, ?)`,
		approvalRejected, approvalIgnored,
	)
	if err != nil {
		return
	}
	defer rows.Close()

	var active []activeProposalRef
	for rows.Next() {
		var (
			rec        activeProposalRef
			shpInv     string
			shpBL      string
			extRaw     string
		)
		if scanErr := rows.Scan(
			&rec.ID, &rec.ProposalAction, &rec.ApprovalStatus,
			&rec.ShipmentID, &rec.SupplierID,
			&shpInv, &shpBL, &extRaw,
		); scanErr != nil {
			continue
		}
		rec.ShipmentID = strings.TrimSpace(rec.ShipmentID)
		rec.SupplierID = strings.TrimSpace(rec.SupplierID)
		if strings.TrimSpace(extRaw) != "" {
			var ext models.GmailExtractedPayload
			if json.Unmarshal([]byte(extRaw), &ext) == nil {
				rec.RawInv = strings.TrimSpace(ext.InvoiceNumber)
				rec.RawBL = strings.TrimSpace(ext.BLAWBNumber)
			}
		}
		if rec.RawInv == "" {
			rec.RawInv = strings.TrimSpace(shpInv)
		}
		if rec.RawBL == "" {
			rec.RawBL = strings.TrimSpace(shpBL)
		}
		rec.NormInv = normalizeRef(rec.RawInv)
		rec.NormBL = normalizeRef(rec.RawBL)
		active = append(active, rec)
	}
	if len(active) < 2 {
		return
	}

	for i := range summaries {
		s := &summaries[i]
		if s.ApprovalStatus == approvalRejected || s.ApprovalStatus == approvalIgnored || s.ProposalAction == proposalActionNoAction {
			continue
		}
		effShipID := strings.TrimSpace(s.ApprovedShipmentID)
		if effShipID == "" {
			effShipID = strings.TrimSpace(s.MatchedShipmentID)
		}
		normInv := normalizeRef(s.InvoiceNumber)
		normBL := normalizeRef(s.BLAWBNumber)

		peerCount := 0
		hasApprovedPeer := false
		for _, peer := range active {
			if peer.ID == s.ID || peer.ProposalAction == proposalActionNoAction {
				continue
			}
			sameShipment := effShipID != "" && peer.ShipmentID == effShipID
			sameRef := suppliersCompatibleForDup(s.ResolvedSupplierID, peer.SupplierID) &&
				((normInv != "" && peer.NormInv == normInv) || (normBL != "" && peer.NormBL == normBL))

			isDup := false
			if peer.ProposalAction == s.ProposalAction && (sameShipment || sameRef) {
				isDup = true
			} else if s.ProposalAction == proposalActionCreate && s.ApprovalStatus != approvalApproved && peer.ApprovalStatus == approvalApproved && sameRef {
				isDup = true
			}
			if isDup {
				peerCount++
				if peer.ApprovalStatus == approvalApproved {
					hasApprovedPeer = true
				}
			}
		}
		if peerCount == 0 {
			continue
		}

		var refParts []string
		if inv := strings.TrimSpace(s.InvoiceNumber); inv != "" {
			refParts = append(refParts, "INV "+inv)
		}
		if bl := strings.TrimSpace(s.BLAWBNumber); bl != "" {
			refParts = append(refParts, "BL "+bl)
		}
		if len(refParts) == 0 && effShipID != "" {
			refParts = append(refParts, "Shipment "+effShipID)
		}
		refDesc := strings.Join(refParts, " / ")
		if refDesc == "" {
			refDesc = "the same shipment"
		}
		msg := fmt.Sprintf("Duplicate %s: %d active proposals target %s", s.ProposalAction, peerCount+1, refDesc)
		if s.ApprovalStatus != approvalApproved && hasApprovedPeer {
			msg += " (one is already approved)"
		}
		s.DuplicateWarning = msg
	}
}
