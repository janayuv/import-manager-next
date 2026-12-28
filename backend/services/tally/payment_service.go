package tally

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

// PreviewPaymentVoucher builds a balanced whole-INR Tally Payment voucher preview for an import payment.
func (s *Service) PreviewPaymentVoucher(paymentID string) (models.TallyPaymentPreviewBundle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallyPaymentPreviewBundle{}, errWaitingForCompanySwitch
	}
	if _, err := s.requirePerm(security.PermDataRead); err != nil {
		return models.TallyPaymentPreviewBundle{}, err
	}
	db := s.db
	if db == nil {
		return models.TallyPaymentPreviewBundle{}, errors.New("database is not initialized")
	}
	settings, err := loadTallySettings(db)
	if err != nil {
		return models.TallyPaymentPreviewBundle{}, err
	}
	return buildPaymentVoucherPreview(db, s.resolveCompanyIDLocked(), settings, paymentID, nil)
}

// ListPaymentPushLogs returns tally_payment_logs entries for paymentID (or recent logs if empty).
func (s *Service) ListPaymentPushLogs(paymentID string) ([]models.TallyPaymentLog, error) {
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
	return queryPaymentPushLogs(db, paymentID)
}

// ExportPaymentVoucherXML builds and records an offline Tally Prime Payment XML export.
func (s *Service) ExportPaymentVoucherXML(req models.TallyPaymentPushRequest) (models.TallyXMLResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallyXMLResult{}, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return models.TallyXMLResult{}, err
	}
	db := s.db
	if db == nil {
		return models.TallyXMLResult{}, errors.New("database is not initialized")
	}
	settings, err := loadTallySettings(db)
	if err != nil {
		return models.TallyXMLResult{}, err
	}

	bundle, err := buildPaymentVoucherPreview(db, s.resolveCompanyIDLocked(), settings, req.PaymentID, &req)
	if err != nil {
		return models.TallyXMLResult{}, err
	}
	if !bundle.Eligible || bundle.Preview == nil {
		return models.TallyXMLResult{}, errors.New(defaultIfEmpty(bundle.IneligibleReason, "payment is not eligible for Tally XML export"))
	}
	if exp := strings.TrimSpace(req.ExpectedSourceHash); exp != "" && exp != bundle.Preview.SourceHash {
		return models.TallyXMLResult{}, errors.New("payment data changed since preview was generated; refresh preview and retry")
	}

	xmlBytes, err := BuildCreateVoucherXML(settings.TallyCompanyName, *bundle.Preview, false)
	if err != nil {
		return models.TallyXMLResult{}, fmt.Errorf("build payment XML: %w", err)
	}

	bankLedger := ""
	if len(bundle.Preview.Lines) > 0 {
		bankLedger = bundle.Preview.Lines[len(bundle.Preview.Lines)-1].Ledger
	}

	logID := uuid.NewString()
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := db.Exec(`
		INSERT INTO tally_payment_logs (
			id, payment_id, voucher_type, voucher_date, total_amount_inr, primary_ref_no,
			party_ledger_name, bank_ledger_name, narration, remote_id, status,
			source_hash, request_xml, pushed_by, pushed_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'XML_EXPORTED', ?, ?, ?, ?)`,
		logID, bundle.PaymentID, bundle.Preview.VoucherType, bundle.Preview.VoucherDate,
		bundle.Preview.TotalAmountINR, bundle.Preview.PrimaryRefNo,
		bundle.Preview.PartyLedgerName, bankLedger, bundle.Preview.Narration,
		bundle.Preview.RemoteID, bundle.Preview.SourceHash, string(xmlBytes),
		sess.UserID, now,
	); err != nil {
		return models.TallyXMLResult{}, fmt.Errorf("record payment XML export log: %w", err)
	}

	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "tally.payment.xml_export", "tally_payment_logs", logID, "SUCCESS", "INFO", map[string]any{
			"paymentId":     bundle.PaymentID,
			"voucherNumber": bundle.VoucherNumber,
			"amountInr":     bundle.Preview.TotalAmountINR,
		})
	}

	safeName := strings.ReplaceAll(bundle.VoucherNumber, "/", "-")
	return models.TallyXMLResult{
		LogID:            logID,
		EntryKind:        "PAYMENT",
		FileName:         fmt.Sprintf("Tally-Payment-%s.xml", safeName),
		RemoteID:         bundle.Preview.RemoteID,
		TallyCompanyName: settings.TallyCompanyName,
		Notice:           "Import this XML via Gateway of Tally > Import > Vouchers.",
		XMLContent:       string(xmlBytes),
	}, nil
}

// PushPaymentVoucher performs a live Tally Prime Payment voucher push with idempotency lock protection.
func (s *Service) PushPaymentVoucher(req models.TallyPaymentPushRequest) (models.TallyPushResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallyPushResult{}, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return models.TallyPushResult{}, err
	}
	db := s.db
	if db == nil {
		return models.TallyPushResult{}, errors.New("database is not initialized")
	}
	settings, err := loadTallySettings(db)
	if err != nil {
		return models.TallyPushResult{}, err
	}
	if !settings.LivePushEnabled {
		return models.TallyPushResult{}, errors.New("live Tally push is disabled in Tally Settings; enable it or use Export Tally XML")
	}

	bundle, err := buildPaymentVoucherPreview(db, s.resolveCompanyIDLocked(), settings, req.PaymentID, &req)
	if err != nil {
		return models.TallyPushResult{}, err
	}
	if !bundle.Eligible || bundle.Preview == nil {
		return models.TallyPushResult{}, errors.New(defaultIfEmpty(bundle.IneligibleReason, "payment is not eligible for Tally push"))
	}
	if exp := strings.TrimSpace(req.ExpectedSourceHash); exp != "" && exp != bundle.Preview.SourceHash {
		return models.TallyPushResult{}, errors.New("payment data changed since preview was generated; refresh preview and retry")
	}
	if strings.TrimSpace(settings.TallyLockDate) != "" && bundle.Preview.VoucherDate <= strings.TrimSpace(settings.TallyLockDate) {
		return models.TallyPushResult{}, fmt.Errorf("voucher date %s is on or before Tally lock date %s", bundle.Preview.VoucherDate, settings.TallyLockDate)
	}

	// Idempotency lock check
	var existingStatus string
	err = db.QueryRow(`
		SELECT status FROM tally_payment_logs
		WHERE payment_id = ? AND status IN (`+activeLockStatusSQL+`)
		LIMIT 1`, bundle.PaymentID).Scan(&existingStatus)
	if err == nil {
		return models.TallyPushResult{}, fmt.Errorf("payment already has active Tally lock (%s)", existingStatus)
	}

	xmlBytes, err := BuildCreateVoucherXML(settings.TallyCompanyName, *bundle.Preview, false)
	if err != nil {
		return models.TallyPushResult{}, fmt.Errorf("build payment XML: %w", err)
	}

	bankLedger := ""
	if len(bundle.Preview.Lines) > 0 {
		bankLedger = bundle.Preview.Lines[len(bundle.Preview.Lines)-1].Ledger
	}

	logID := uuid.NewString()
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := db.Exec(`
		INSERT INTO tally_payment_logs (
			id, payment_id, voucher_type, voucher_date, total_amount_inr, primary_ref_no,
			party_ledger_name, bank_ledger_name, narration, remote_id, status,
			source_hash, request_xml, pushed_by, pushed_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'PUSHING', ?, ?, ?, ?)`,
		logID, bundle.PaymentID, bundle.Preview.VoucherType, bundle.Preview.VoucherDate,
		bundle.Preview.TotalAmountINR, bundle.Preview.PrimaryRefNo,
		bundle.Preview.PartyLedgerName, bankLedger, bundle.Preview.Narration,
		bundle.Preview.RemoteID, bundle.Preview.SourceHash, string(xmlBytes),
		sess.UserID, now,
	); err != nil {
		return models.TallyPushResult{}, fmt.Errorf("acquire payment push lock: %w", err)
	}

	s.pushInProgress.Store(true)
	defer s.pushInProgress.Store(false)

	client, err := s.newTallyClient(settings)
	if err != nil {
		_, _ = db.Exec(`UPDATE tally_payment_logs SET status = 'FAILED', error_message = ? WHERE id = ?`, err.Error(), logID)
		return models.TallyPushResult{}, err
	}

	outcome, sendErr := client.SendCreateVoucher(context.Background(), xmlBytes)
	if sendErr != nil {
		_, _ = db.Exec(`UPDATE tally_payment_logs SET status = 'UNKNOWN', error_message = ? WHERE id = ?`, sendErr.Error(), logID)
		return models.TallyPushResult{
			LogID:     logID,
			EntryKind: "PAYMENT",
			Status:    "UNKNOWN",
			RemoteID:  bundle.Preview.RemoteID,
			Message:   sendErr.Error(),
		}, sendErr
	}

	finalStatus := "FAILED"
	msg := outcome.LineError
	switch {
	case outcome.AlteredIncident || outcome.Altered > 0:
		finalStatus = "INCIDENT"
		msg = fmt.Sprintf("Tally altered %d existing voucher(s) instead of creating", outcome.Altered)
	case outcome.Success && outcome.Created > 0:
		finalStatus = "PUSHED"
		msg = fmt.Sprintf("Payment voucher pushed to Tally (Master ID %s)", outcome.MasterID)
	default:
		if msg == "" {
			msg = fmt.Sprintf("Tally did not create voucher (errors=%d, exceptions=%d)", outcome.Errors, outcome.Exceptions)
		}
	}

	_, _ = db.Exec(`
		UPDATE tally_payment_logs
		SET status = ?, tally_master_id = ?, tally_voucher_number = ?, altered_count = ?, error_message = ?
		WHERE id = ?`,
		finalStatus, outcome.MasterID, outcome.VoucherNumber, outcome.Altered, msg, logID,
	)

	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "tally.payment.push", "tally_payment_logs", logID, finalStatus, "INFO", map[string]any{
			"paymentId":     bundle.PaymentID,
			"voucherNumber": bundle.VoucherNumber,
			"masterId":      outcome.MasterID,
		})
	}

	return models.TallyPushResult{
		LogID:              logID,
		EntryKind:          "PAYMENT",
		Status:             finalStatus,
		RemoteID:           bundle.Preview.RemoteID,
		TallyMasterID:      outcome.MasterID,
		TallyVoucherNumber: outcome.VoucherNumber,
		AlteredCount:       outcome.Altered,
		Message:            msg,
	}, nil
}

func queryPaymentPushLogs(db *sql.DB, paymentID string) ([]models.TallyPaymentLog, error) {
	where := "1=1"
	var args []any
	if pid := strings.TrimSpace(paymentID); pid != "" {
		where = "payment_id = ?"
		args = append(args, pid)
	}
	rows, err := db.Query(fmt.Sprintf(`
		SELECT
			id, payment_id, voucher_type, voucher_date, total_amount_inr, primary_ref_no,
			party_ledger_name, bank_ledger_name, narration, remote_id, status,
			tally_master_id, tally_voucher_number, tally_company_guid, altered_count,
			source_hash, request_xml, response_xml, error_message,
			pushed_by, pushed_at, reset_reason, reset_by, reset_at
		FROM tally_payment_logs
		WHERE %s
		ORDER BY pushed_at DESC
		LIMIT 100`, where), args...)
	if err != nil {
		return nil, fmt.Errorf("query tally_payment_logs: %w", err)
	}
	defer rows.Close()

	var out []models.TallyPaymentLog
	for rows.Next() {
		var l models.TallyPaymentLog
		if sErr := rows.Scan(
			&l.ID, &l.PaymentID, &l.VoucherType, &l.VoucherDate, &l.TotalAmountINR, &l.PrimaryRefNo,
			&l.PartyLedgerName, &l.BankLedgerName, &l.Narration, &l.RemoteID, &l.Status,
			&l.TallyMasterID, &l.TallyVoucherNumber, &l.TallyCompanyGUID, &l.AlteredCount,
			&l.SourceHash, &l.RequestXML, &l.ResponseXML, &l.ErrorMessage,
			&l.PushedBy, &l.PushedAt, &l.ResetReason, &l.ResetBy, &l.ResetAt,
		); sErr != nil {
			return nil, sErr
		}
		out = append(out, l)
	}
	return out, nil
}
