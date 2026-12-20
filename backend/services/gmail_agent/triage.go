package gmail_agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/janayuv/import-manager-next/backend/database/transactions"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/boe_entry"
	"github.com/janayuv/import-manager-next/backend/services/expenses"
)

const (
	proposalActionStageBOE          = "STAGE_BOE"
	proposalActionStageExpenseBill  = "STAGE_EXPENSE_BILL"
	proposalActionDraftCustomsReply = "DRAFT_CUSTOMS_REPLY"
	proposalActionStagePayment      = "STAGE_PAYMENT"
	proposalActionAttachCompliance  = "ATTACH_COMPLIANCE_DOC"

	approvalObsolete = "OBSOLETE"

	sourceKeyEmailShipment = "EMAIL_SHIPMENT"
	sourceKeyEmailBody     = "EMAIL_BODY"
)

type triagedAttachment struct {
	ID            string
	Filename      string
	MimeType      string
	ExtractedText string
	DocCategory   string
	Action        string
}

var (
	reMoneyAmount = regexp.MustCompile(`(?:INR|Rs\.?|₹|USD|\$|EUR|€|JPY|¥|KRW|₩)\s*([0-9][0-9,]*(?:\.[0-9]{1,2})?)`)
	reRefNumber   = regexp.MustCompile(`(?i)\b(?:INV(?:OICE)?|BILL|REF|UTR|TT|SWIFT)[\s#:.-]*([A-Z0-9][A-Z0-9/\-]{3,28})`)
	reISODate     = regexp.MustCompile(`\b(20[0-9]{2}-[0-1][0-9]-[0-3][0-9])\b`)
	rePartToken   = regexp.MustCompile(`\b([A-Z0-9]{2,6}-[A-Z0-9]{2,10})\b`)

	// Strict word-boundary regexes so substrings like "cha" inside "purchase" or "coo" inside "cooling" NEVER false-match.
	reWordBOE       = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(boe|be\s+no)(?:[^a-z0-9]|$)`)
	reWordCHA       = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])cha(?:[^a-z0-9]|$)`)
	reWordCOO       = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])coo(?:[^a-z0-9]|$)`)
	reWordBIS       = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])bis(?:[^a-z0-9]|$)`)
	reWordFreight   = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(freight|thc|cfs|demurrage|detention)(?:[^a-z0-9]|$)`)
	reWordBillOrInv = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(bill|inv|invoice|tax\s+invoice|debit\s+note)(?:[^a-z0-9]|$)`)
	reWordShipment  = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(commercial\s+invoice|packing\s+list|proforma\s+invoice|bill\s+of\s+lading|air\s+waybill|awb|pre[\s-]*alert)(?:[^a-z0-9]|$)`)
	reWordPayment   = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(payment\s+advice|remittance\s+advice|swift\s+copy|wire\s+transfer\s+confirmation|tt\s+copy|utr\s+no)(?:[^a-z0-9]|$)`)
	reWordCustomsQ  = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(customs\s+query|query\s+memo|appraising\s+officer|hsn\s+clarification|technical\s+write[\s-]*up\s+required)(?:[^a-z0-9]|$)`)
	reWordCompDoc   = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(certificate\s+of\s+origin|cepa\s+certificate|marine\s+insurance\s+policy|bis\s+certificate|insurance\s+certificate)(?:[^a-z0-9]|$)`)
)

// ClassifyAttachmentHeuristic classifies a SINGLE attachment strictly from its own filename and extracted text.
// Email subject/body are NEVER passed in, preventing one keyword in a pre-alert subject from hijacking every attachment.
// Returns ("", "") for commercial invoices, packing lists, BL/AWB, or ambiguous docs so they stay on the shipment extractor.
func ClassifyAttachmentHeuristic(filename, extractedText string) (docCategory, action string) {
	fn := strings.TrimSpace(filename)
	text := extractedText
	if len(text) > 5000 {
		text = text[:5000]
	}
	lowerText := strings.ToLower(text)

	// 1. Bill of Entry (ICEGATE) — check BEFORE generic shipment guard.
	if (strings.Contains(lowerText, "bill of entry for home consumption")) ||
		(reWordBOE.MatchString(fn) && (strings.Contains(lowerText, "assessable value") || strings.Contains(lowerText, "duty") || strings.TrimSpace(text) == "")) ||
		(strings.Contains(lowerText, "be no") && (strings.Contains(lowerText, "assessable value") || strings.Contains(lowerText, "bcd"))) {
		return "BOE_COPY", proposalActionStageBOE
	}

	// 2. CHA / Freight / Service Provider Expense Bill (word-boundary matched).
	isServiceBillText := strings.Contains(lowerText, "customs house agent") ||
		strings.Contains(lowerText, "clearing charges") ||
		strings.Contains(lowerText, "agency charges") ||
		strings.Contains(lowerText, "thc charges") ||
		strings.Contains(lowerText, "reimbursement bill")
	if isServiceBillText || (reWordCHA.MatchString(fn) && reWordBillOrInv.MatchString(fn)) || (reWordFreight.MatchString(fn) && reWordBillOrInv.MatchString(fn)) {
		if reWordFreight.MatchString(fn) || reWordFreight.MatchString(lowerText) {
			return "FREIGHT_BILL", proposalActionStageExpenseBill
		}
		return "CHA_BILL", proposalActionStageExpenseBill
	}

	// 3. Explicit commercial invoice / packing list / BL / AWB MUST remain on the shipment extractor.
	if reWordShipment.MatchString(fn) || reWordShipment.MatchString(lowerText) {
		return "", ""
	}

	// 4. Customs Query memo.
	if reWordCustomsQ.MatchString(fn) || reWordCustomsQ.MatchString(lowerText) {
		return "CUSTOMS_QUERY", proposalActionDraftCustomsReply
	}

	// 5. Payment Advice / SWIFT / Remittance copy.
	if reWordPayment.MatchString(fn) || reWordPayment.MatchString(lowerText) {
		return "PAYMENT_ADVICE", proposalActionStagePayment
	}

	// 6. Compliance Certificates (COO / BIS / Marine Insurance).
	if reWordCompDoc.MatchString(fn) || reWordCompDoc.MatchString(lowerText) ||
		reWordCOO.MatchString(fn) || reWordBIS.MatchString(fn) ||
		(strings.Contains(strings.ToLower(fn), "insurance") && strings.Contains(strings.ToLower(fn), "policy")) {
		return "COMPLIANCE_CERT", proposalActionAttachCompliance
	}

	return "", ""
}

// ClassifyEmailBodyHeuristic classifies an attachment-less email body (e.g. a plain-text customs query or remittance note).
// Returns ("", "") if the email resembles a shipment pre-alert / commercial invoice.
func ClassifyEmailBodyHeuristic(subject, bodyText string) (docCategory, action string) {
	combined := strings.TrimSpace(subject) + "\n" + strings.TrimSpace(bodyText)
	if len(combined) > 5000 {
		combined = combined[:5000]
	}
	if reWordShipment.MatchString(combined) {
		return "", ""
	}
	if reWordCustomsQ.MatchString(combined) {
		return "CUSTOMS_QUERY", proposalActionDraftCustomsReply
	}
	if reWordPayment.MatchString(combined) {
		return "PAYMENT_ADVICE", proposalActionStagePayment
	}
	return "", ""
}

// buildSubProposalPayload parses a triaged attachment/email deterministically (reusing icegate_parser,
// vendor EXPENSE_TYPE_ALIAS Go post-processing, and item technical_write_up) and returns JSON sub-payload + metadata.
func (s *Service) buildSubProposalPayload(
	ctx context.Context,
	db *sql.DB,
	fromHeader string,
	subject string,
	bodyText string,
	att triagedAttachment,
) (subJSON string, matchedShipID string, resolvedSupID string, appliedRules []models.AppliedVendorRuleRef, modelTag string) {
	modelTag = "heuristic-v2"
	text := strings.TrimSpace(att.ExtractedText)
	if text == "" {
		text = strings.TrimSpace(subject + "\n" + bodyText)
	}

	switch att.Action {
	case proposalActionStageBOE:
		parsed := boe_entry.ParseICEGATEBOEText(text)
		var bcdSum, swsSum, igstSum float64
		var invHint string
		for _, inv := range parsed.Invoices {
			if invHint == "" && strings.TrimSpace(inv.InvoiceNumber) != "" {
				invHint = strings.TrimSpace(inv.InvoiceNumber)
			}
			for _, it := range inv.Items {
				bcdSum += it.BCDAmountINR
				swsSum += it.SWSAmountINR
				igstSum += it.IGSTAmountINR
			}
		}
		payload := models.GmailBOEStagePayload{
			BENumber:        strings.TrimSpace(parsed.BeNumber),
			BEDate:          strings.TrimSpace(parsed.BeDate),   // NEVER fabricate today's date
			PortCode:        strings.TrimSpace(parsed.Location), // NEVER fabricate INMAA1
			AssessableValue: parsed.TotalAssessableValue,
			BCDAmount:       bcdSum,
			SWSAmount:       swsSum,
			IGSTAmount:      igstSum,
			TotalDuty:       parsed.TotalDuty,
			ChallanNumber:   strings.TrimSpace(parsed.ChallanNumber),
			ParserEngine:    "ICEGATE_DETERMINISTIC",
			SourceFilename:  att.Filename,
		}
		if payload.TotalDuty == 0 && (payload.BCDAmount+payload.SWSAmount+payload.IGSTAmount) > 0 {
			payload.TotalDuty = payload.BCDAmount + payload.SWSAmount + payload.IGSTAmount
		}
		matchedShipID = findShipmentIDByTextHints(ctx, db, invHint, text)
		payload.MatchedShipmentID = matchedShipID
		b, _ := json.Marshal(payload)
		return string(b), matchedShipID, "", nil, "icegate-deterministic"

	case proposalActionStageExpenseBill:
		vendorProfID := ""
		providerID := ""
		providerName := ""
		providerGSTIN := ""
		providerState := ""
		if spID, spName, spGST, spState, ok := matchServiceProviderByHeader(ctx, db, fromHeader, text); ok {
			providerID = spID
			providerName = spName
			providerGSTIN = spGST
			providerState = spState
		}
		if s.vendorMemory != nil {
			kind := "SENDER_DOMAIN"
			eid := ""
			if providerID != "" {
				kind = "SERVICE_PROVIDER"
				eid = providerID
			}
			if prof, err := s.vendorMemory.ResolveOrCreateVendorProfile(fromHeader, kind, eid, providerName); err == nil {
				vendorProfID = prof.ID
			}
		}

		var companyGSTIN, companyState string
		_ = db.QueryRowContext(ctx, `SELECT COALESCE(gstin,''), COALESCE(state,'') FROM company_profile LIMIT 1`).Scan(&companyGSTIN, &companyState)
		supplyType := expenses.ResolveSupplyType(companyGSTIN, companyState, providerGSTIN, providerState, "AUTO")

		invNo := extractFirstRegex(reRefNumber, text)
		if invNo == "" {
			invNo = strings.TrimSuffix(att.Filename, ".pdf")
		}
		invDate := extractFirstRegex(reISODate, text)
		amt := extractFirstAmount(text)
		rawLabel := "Agency Charges"
		lowerT := strings.ToLower(text)
		if strings.Contains(lowerT, "freight") {
			rawLabel = "Freight Charges"
		} else if strings.Contains(lowerT, "thc") {
			rawLabel = "THC Charges"
		} else if strings.Contains(lowerT, "cfs") {
			rawLabel = "CFS Charges"
		} else if strings.Contains(lowerT, "clearing") {
			rawLabel = "Clearing Charges"
		}

		line := models.GmailExpenseStageLine{
			RawLabel:  rawLabel,
			AmountINR: amt,
		}
		if supplyType == "INTER_STATE" {
			line.IGSTRate = 18
		} else {
			line.CGSTRate = 9
			line.SGSTRate = 9
		}
		// Apply EXPENSE_TYPE_ALIAS deterministically in Go (NEVER in prompt).
		if s.vendorMemory != nil && vendorProfID != "" {
			if etID, etName, ref := s.vendorMemory.ResolveExpenseTypeAlias(vendorProfID, rawLabel); etID != "" {
				line.ExpenseTypeID = etID
				line.ExpenseTypeName = etName
				line.AliasApplied = true
				if ref != nil {
					appliedRules = append(appliedRules, *ref)
				}
			}
		}
		if line.ExpenseTypeID == "" {
			_ = db.QueryRowContext(ctx, `SELECT id, name FROM expense_types WHERE is_active = 1 ORDER BY name ASC LIMIT 1`).Scan(&line.ExpenseTypeID, &line.ExpenseTypeName)
		}

		matchedShipID = findShipmentIDByTextHints(ctx, db, "", text)
		gstINR := line.AmountINR * (line.CGSTRate + line.SGSTRate + line.IGSTRate) / 100.0
		payload := models.GmailExpenseStagePayload{
			ProviderID:        providerID,
			ProviderName:      providerName,
			VendorInvoiceNo:   invNo,
			VendorInvoiceDate: invDate,
			MatchedShipmentID: matchedShipID,
			Lines:             []models.GmailExpenseStageLine{line},
			TotalBasicINR:     line.AmountINR,
			TotalGSTINR:       gstINR,
			TotalGrossINR:     line.AmountINR + gstINR,
			VendorProfileID:   vendorProfID,
			SourceFilename:    att.Filename,
		}
		b, _ := json.Marshal(payload)
		return string(b), matchedShipID, "", appliedRules, modelTag

	case proposalActionDraftCustomsReply:
		partMatches := rePartToken.FindAllString(strings.ToUpper(text), 10)
		var matchedParts, matchedHSN, techNotes, refBOEs []string
		seenP := map[string]bool{}
		for _, p := range partMatches {
			if seenP[p] {
				continue
			}
			var pn, hsn, writeUp string
			if db.QueryRowContext(ctx,
				`SELECT part_number, COALESCE(hsn_code,''), COALESCE(technical_write_up,'')
				 FROM items WHERE UPPER(part_number) = ? AND deleted_at IS NULL LIMIT 1`, p,
			).Scan(&pn, &hsn, &writeUp) == nil {
				seenP[p] = true
				matchedParts = append(matchedParts, pn)
				if hsn != "" {
					matchedHSN = append(matchedHSN, hsn)
				}
				if strings.TrimSpace(writeUp) != "" {
					techNotes = append(techNotes, fmt.Sprintf("- %s (HSN %s): %s", pn, hsn, strings.TrimSpace(writeUp)))
				}
			}
		}
		rRows, rErr := db.QueryContext(ctx, `SELECT be_number FROM boe_details WHERE deleted_at IS NULL ORDER BY be_date DESC LIMIT 3`)
		if rErr == nil {
			defer rRows.Close()
			for rRows.Next() {
				var be string
				if rRows.Scan(&be) == nil && be != "" {
					refBOEs = append(refBOEs, be)
				}
			}
		}
		draft := "Respected Sir/Madam,\n\nWith reference to your query regarding the imported consignment, please find the technical classification details below:\n\n"
		if len(techNotes) > 0 {
			draft += strings.Join(techNotes, "\n") + "\n\n"
		} else {
			draft += "- Please attach the updated datasheet / technical write-up from Item Master.\n\n"
		}
		if len(refBOEs) > 0 {
			draft += "For reference, identical goods have been cleared previously under BOE(s): " + strings.Join(refBOEs, ", ") + ".\n\n"
		}
		draft += "Regards,\nImport Logistics Team"
		payload := models.GmailCustomsReplyPayload{
			QuerySummary:     strings.TrimSpace(subject),
			MatchedPartNos:   matchedParts,
			MatchedHSNCodes:  matchedHSN,
			DraftReplyText:   draft,
			ReferencedBOENos: refBOEs,
		}
		b, _ := json.Marshal(payload)
		return string(b), "", "", nil, "customs-reply-drafter"

	case proposalActionStagePayment:
		supID, supName := matchSupplierByHeader(ctx, db, fromHeader, text)
		refNo := extractFirstRegex(reRefNumber, text)
		payDate := extractFirstRegex(reISODate, text)
		curr := "USD"
		upper := strings.ToUpper(text)
		for _, c := range []string{"INR", "KRW", "EUR", "JPY", "GBP", "SGD", "USD"} {
			if strings.Contains(upper, c) {
				curr = c
				break
			}
		}
		amt := extractFirstAmount(text)
		var poID, poNo string
		var exRate float64
		if curr == "INR" {
			exRate = 1.0
		}
		if supID != "" {
			_ = db.QueryRowContext(ctx,
				`SELECT id, po_number, COALESCE(exchange_rate, 0) FROM purchase_orders
				 WHERE supplier_id = ? AND deleted_at IS NULL AND status IN ('CONFIRMED','PARTIALLY_PAID')
				 ORDER BY po_date DESC LIMIT 1`, supID,
			).Scan(&poID, &poNo, &exRate)
			if curr == "INR" {
				exRate = 1.0
			}
		}
		payload := models.GmailPaymentStagePayload{
			SupplierID:      supID,
			SupplierName:    supName,
			ReferenceNumber: refNo,
			PaymentDate:     payDate,
			Currency:        curr,
			ExchangeRate:    exRate, // NEVER fabricate 1.0 for foreign currencies
			Amount:          amt,
			PaymentMode:     "TT",
			PaymentType:     "PO_ADVANCE",
			MatchedPOID:     poID,
			MatchedPONumber: poNo,
		}
		b, _ := json.Marshal(payload)
		return string(b), "", supID, nil, modelTag

	default: // ATTACH_COMPLIANCE_DOC
		docKind := "OTHER"
		lower := strings.ToLower(att.Filename + " " + text)
		switch {
		case strings.Contains(lower, "certificate of origin") || reWordCOO.MatchString(att.Filename):
			docKind = "COO"
		case reWordBIS.MatchString(att.Filename) || strings.Contains(lower, "bis certificate"):
			docKind = "BIS"
		case strings.Contains(lower, "insurance"):
			docKind = "INSURANCE"
		case strings.Contains(lower, "bill of lading"):
			docKind = "BL"
		}
		matchedShipID = findShipmentIDByTextHints(ctx, db, "", text)
		payload := models.GmailComplianceAttachPayload{
			DocumentKind:      docKind,
			DocumentNumber:    extractFirstRegex(reRefNumber, text),
			DocumentDate:      extractFirstRegex(reISODate, text),
			MatchedShipmentID: matchedShipID,
			SourceFilename:    att.Filename,
		}
		b, _ := json.Marshal(payload)
		return string(b), matchedShipID, "", nil, modelTag
	}
}

// isIgnorableSignatureImage returns true for small inline email-signature images (e.g. image001.png, logos)
// that contain no extracted text, so they do not trigger a wasted shipment proposal or hide body-only emails.
func isIgnorableSignatureImage(filename, mimeType string, sizeBytes int64, extractedText string) bool {
	if strings.TrimSpace(extractedText) != "" {
		return false
	}
	lowerMime := strings.ToLower(strings.TrimSpace(mimeType))
	lowerName := strings.ToLower(strings.TrimSpace(filename))
	isImg := strings.HasPrefix(lowerMime, "image/")
	if !isImg {
		for _, ext := range []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".ico"} {
			if strings.HasSuffix(lowerName, ext) {
				isImg = true
				break
			}
		}
	}
	if !isImg {
		return false
	}
	if sizeBytes > 0 && sizeBytes <= 32*1024 {
		return true
	}
	if sizeBytes <= 64*1024 {
		for _, token := range []string{"image00", "logo", "signature", "banner", "icon"} {
			if strings.Contains(lowerName, token) {
				return true
			}
		}
	}
	return false
}

// partitionEmailAttachments splits attachments strictly by each attachment's OWN filename + extracted text.
// Small inline/signature images with empty extracted text are ignored.
// Returns (v2Targets, shipmentAttIDs, hasAttachments).
func partitionEmailAttachments(ctx context.Context, db *sql.DB, emailID, subject, bodyText string) (v2Targets []triagedAttachment, shipmentAttIDs []string, hasAny bool, err error) {
	attRows, err := db.QueryContext(ctx,
		`SELECT id, filename, mime_type, COALESCE(size_bytes, 0), extracted_text
		 FROM gmail_agent_attachments
		 WHERE email_id = ?
		 ORDER BY id ASC`,
		emailID,
	)
	if err != nil {
		return nil, nil, false, err
	}
	defer attRows.Close()

	for attRows.Next() {
		var a triagedAttachment
		var sizeBytes int64
		if scanErr := attRows.Scan(&a.ID, &a.Filename, &a.MimeType, &sizeBytes, &a.ExtractedText); scanErr != nil {
			return nil, nil, false, scanErr
		}
		if isIgnorableSignatureImage(a.Filename, a.MimeType, sizeBytes, a.ExtractedText) {
			continue
		}
		hasAny = true
		cat, act := ClassifyAttachmentHeuristic(a.Filename, a.ExtractedText)
		if act != "" {
			a.DocCategory = cat
			a.Action = act
			v2Targets = append(v2Targets, a)
		} else {
			shipmentAttIDs = append(shipmentAttIDs, a.ID)
		}
	}
	if rowsErr := attRows.Err(); rowsErr != nil {
		return nil, nil, false, rowsErr
	}

	// Only classify email body directly when there are NO attachments at all.
	if !hasAny {
		cat, act := ClassifyEmailBodyHeuristic(subject, bodyText)
		if act != "" {
			v2Targets = append(v2Targets, triagedAttachment{
				ID:            "",
				Filename:      "",
				ExtractedText: bodyText,
				DocCategory:   cat,
				Action:        act,
			})
		}
	}

	sort.SliceStable(v2Targets, func(i, j int) bool {
		return v2Targets[i].ID < v2Targets[j].ID
	})
	return v2Targets, shipmentAttIDs, hasAny, nil
}

// stageV2AttachmentProposals upserts each v2 target anchored by source_attachment_key (attachment ID or 'EMAIL_BODY').
// Never overwrites an already-APPROVED sibling and never collides on positional proposal_seq.
func (s *Service) stageV2AttachmentProposals(
	ctx context.Context,
	db *sql.DB,
	emailID string,
	subject string,
	fromHeader string,
	bodyText string,
	v2Targets []triagedAttachment,
	startSeq int,
	keepShipmentKey bool,
) (firstPropID string, stagedKeys []string, err error) {
	if len(v2Targets) == 0 {
		return "", nil, nil
	}

	type preparedSub struct {
		target        triagedAttachment
		sourceKey     string
		seq           int
		subJSON       string
		matchedShipID string
		resolvedSupID string
		appliedRules  []models.AppliedVendorRuleRef
		modelUsed     string
	}
	// Pre-compute ALL payloads before opening WithinTx (SQLite single connection!).
	prepared := make([]preparedSub, 0, len(v2Targets))
	for idx, target := range v2Targets {
		sourceKey := strings.TrimSpace(target.ID)
		if sourceKey == "" {
			sourceKey = sourceKeyEmailBody
		}
		stagedKeys = append(stagedKeys, sourceKey)
		subJSON, matchedShipID, resolvedSupID, appliedRules, modelUsed := s.buildSubProposalPayload(ctx, db, fromHeader, subject, bodyText, target)
		prepared = append(prepared, preparedSub{
			target:        target,
			sourceKey:     sourceKey,
			seq:           startSeq + idx,
			subJSON:       subJSON,
			matchedShipID: matchedShipID,
			resolvedSupID: resolvedSupID,
			appliedRules:  appliedRules,
			modelUsed:     modelUsed,
		})
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if txErr := transactions.WithinTx(ctx, db, func(tx *sql.Tx) error {
		for _, ps := range prepared {
			target := ps.target
			srcAttIDs := []string{}
			if target.ID != "" {
				srcAttIDs = []string{target.ID}
			}
			srcAttBytes, _ := json.Marshal(srcAttIDs)
			rulesBytes, _ := json.Marshal(ps.appliedRules)
			if len(ps.appliedRules) == 0 {
				rulesBytes = []byte("[]")
			}
			extPlaceholder, _ := json.Marshal(models.GmailExtractedPayload{
				DocCategory: target.DocCategory,
				Notes:       strings.TrimSpace(subject),
			})

			propID := "PRP-" + uuid.NewString()
			if _, insErr := tx.ExecContext(ctx, `
				INSERT INTO gmail_agent_proposals (
					id, email_id, proposal_seq, source_attachment_key, source_attachment_ids_json,
					proposal_action, doc_category,
					matched_shipment_id, match_reason, resolved_supplier_id,
					extracted_json, raw_extracted_json, sub_payload_json,
					applied_vendor_rules_json, diff_json, missing_masters_json,
					approval_status, model_used, created_at, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '{}', '{}', ?, ?, ?, ?)
				ON CONFLICT(email_id, source_attachment_key) DO UPDATE SET
					proposal_seq = excluded.proposal_seq,
					source_attachment_ids_json = excluded.source_attachment_ids_json,
					proposal_action = excluded.proposal_action,
					doc_category = excluded.doc_category,
					matched_shipment_id = excluded.matched_shipment_id,
					resolved_supplier_id = excluded.resolved_supplier_id,
					extracted_json = excluded.extracted_json,
					raw_extracted_json = excluded.raw_extracted_json,
					sub_payload_json = excluded.sub_payload_json,
					applied_vendor_rules_json = excluded.applied_vendor_rules_json,
					approval_status = excluded.approval_status,
					model_used = excluded.model_used,
					updated_at = excluded.updated_at
				WHERE gmail_agent_proposals.approval_status <> 'APPROVED'`,
				propID, emailID, ps.seq, ps.sourceKey, string(srcAttBytes),
				target.Action, target.DocCategory,
				nullIfEmpty(ps.matchedShipID), "v2_heuristic_router", nullIfEmpty(ps.resolvedSupID),
				string(extPlaceholder), ps.subJSON, ps.subJSON,
				string(rulesBytes), approvalPendingReview, ps.modelUsed, now, now,
			); insErr != nil {
				return fmt.Errorf("upsert v2 proposal key=%s: %w", ps.sourceKey, insErr)
			}

			var resolvedID string
			if qErr := tx.QueryRowContext(ctx,
				`SELECT id FROM gmail_agent_proposals WHERE email_id = ? AND source_attachment_key = ?`,
				emailID, ps.sourceKey,
			).Scan(&resolvedID); qErr == nil && firstPropID == "" {
				firstPropID = resolvedID
			}
		}

		// Mark leftover non-approved siblings as OBSOLETE by source_attachment_key (never positional seq!).
		keepKeys := append([]string{}, stagedKeys...)
		if keepShipmentKey {
			keepKeys = append(keepKeys, sourceKeyEmailShipment, "")
		}
		placeholders := make([]string, len(keepKeys))
		args := make([]any, 0, len(keepKeys)+4)
		args = append(args, approvalObsolete, now, emailID, approvalApproved, approvalObsolete)
		for i, k := range keepKeys {
			placeholders[i] = "?"
			args = append(args, k)
		}
		q := fmt.Sprintf(`
			UPDATE gmail_agent_proposals
			SET approval_status = ?, updated_at = ?
			WHERE email_id = ?
			  AND approval_status NOT IN (?, ?)
			  AND source_attachment_key NOT IN (%s)`, strings.Join(placeholders, ","))
		if _, obsErr := tx.ExecContext(ctx, q, args...); obsErr != nil {
			return fmt.Errorf("mark obsolete leftover siblings: %w", obsErr)
		}

		if _, eErr := tx.ExecContext(ctx, `
			UPDATE gmail_agent_emails
			SET processing_status = ?, error_message = '', updated_at = ?
			WHERE id = ?`,
			emailStatusProcessed, now, emailID,
		); eErr != nil {
			return fmt.Errorf("mark email processed: %w", eErr)
		}
		return nil
	}); txErr != nil {
		return "", nil, gmailErr("stage v2 multi-proposals", txErr)
	}
	return firstPropID, stagedKeys, nil
}

// tryStageMultiProposalV2 routes PURE v2 emails directly (when there are no shipment/invoice attachments).
// Mixed emails (shipment + v2 attachments) are handled inside extractAndStageProposal so BOTH coexist.
func (s *Service) tryStageMultiProposalV2(
	ctx context.Context,
	db *sql.DB,
	emailID string,
	subject string,
	fromHeader string,
	bodyText string,
) (bool, models.GmailProposalDetail, error) {
	v2Targets, shipmentAttIDs, _, err := partitionEmailAttachments(ctx, db, emailID, subject, bodyText)
	if err != nil {
		return false, models.GmailProposalDetail{}, err
	}
	if len(v2Targets) == 0 || len(shipmentAttIDs) > 0 {
		return false, models.GmailProposalDetail{}, nil
	}
	firstPropID, _, err := s.stageV2AttachmentProposals(ctx, db, emailID, subject, fromHeader, bodyText, v2Targets, 1, false)
	if err != nil {
		return true, models.GmailProposalDetail{}, err
	}
	detail, err := loadProposalDetail(ctx, db, firstPropID)
	return true, detail, err
}

func extractFirstRegex(re *regexp.Regexp, text string) string {
	m := re.FindStringSubmatch(text)
	if len(m) >= 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func extractFirstAmount(text string) float64 {
	m := reMoneyAmount.FindStringSubmatch(text)
	if len(m) < 2 {
		return 0
	}
	cleaned := strings.ReplaceAll(m[1], ",", "")
	v, _ := strconv.ParseFloat(cleaned, 64)
	return v
}

func findShipmentIDByTextHints(ctx context.Context, db *sql.DB, invoiceNo, text string) string {
	if cleanInv := strings.TrimSpace(invoiceNo); cleanInv != "" {
		var id string
		if db.QueryRowContext(ctx, `SELECT id FROM shipments WHERE LOWER(invoice_number) = LOWER(?) AND deleted_at IS NULL LIMIT 1`, cleanInv).Scan(&id) == nil {
			return id
		}
	}
	upper := strings.ToUpper(text)
	rows, err := db.QueryContext(ctx, `SELECT id, invoice_number, COALESCE(bl_awb_number,'') FROM shipments WHERE deleted_at IS NULL ORDER BY invoice_date DESC LIMIT 200`)
	if err != nil {
		return ""
	}
	defer rows.Close()
	for rows.Next() {
		var id, inv, bl string
		if rows.Scan(&id, &inv, &bl) == nil {
			if len(inv) >= 4 && strings.Contains(upper, strings.ToUpper(inv)) {
				return id
			}
			if len(bl) >= 5 && strings.Contains(upper, strings.ToUpper(bl)) {
				return id
			}
		}
	}
	return ""
}

func matchServiceProviderByHeader(ctx context.Context, db *sql.DB, fromHeader, text string) (id, name, gstin, state string, ok bool) {
	lowerFrom := strings.ToLower(fromHeader)
	lowerText := strings.ToLower(text)
	rows, err := db.QueryContext(ctx, `SELECT id, name, COALESCE(gstin,''), COALESCE(state,''), COALESCE(contact_email,'') FROM service_providers WHERE deleted_at IS NULL`)
	if err != nil {
		return "", "", "", "", false
	}
	defer rows.Close()
	for rows.Next() {
		var pid, pname, pgst, pstate, pemail string
		if rows.Scan(&pid, &pname, &pgst, &pstate, &pemail) == nil {
			if pemail != "" && strings.Contains(lowerFrom, strings.ToLower(pemail)) {
				return pid, pname, pgst, pstate, true
			}
			if len(pname) >= 4 && strings.Contains(lowerText, strings.ToLower(pname)) {
				return pid, pname, pgst, pstate, true
			}
		}
	}
	return "", "", "", "", false
}

func matchSupplierByHeader(ctx context.Context, db *sql.DB, fromHeader, text string) (id, name string) {
	lowerFrom := strings.ToLower(fromHeader)
	lowerText := strings.ToLower(text)
	rows, err := db.QueryContext(ctx, `SELECT id, supplier_name, COALESCE(email,'') FROM suppliers WHERE deleted_at IS NULL AND is_active = 1`)
	if err != nil {
		return "", ""
	}
	defer rows.Close()
	for rows.Next() {
		var sid, sname, semail string
		if rows.Scan(&sid, &sname, &semail) == nil {
			if semail != "" && strings.Contains(lowerFrom, strings.ToLower(semail)) {
				return sid, sname
			}
			if len(sname) >= 4 && strings.Contains(lowerText, strings.ToLower(sname)) {
				return sid, sname
			}
		}
	}
	return "", ""
}
