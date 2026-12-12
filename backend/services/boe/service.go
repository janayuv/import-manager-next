package boe

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/janayuv/import-manager-next/backend/database/integrity"
	"github.com/janayuv/import-manager-next/backend/database/transactions"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/repositories"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/rodtep/calcsync"
	"github.com/janayuv/import-manager-next/backend/services/security"
	"github.com/janayuv/import-manager-next/backend/validation"
)

var boeTemplateHeaders = []string{
	"beNumber",
	"beDate",
	"location",
	"totalAssessmentValue",
	"dutyAmount",
	"paymentDate",
	"dutyPaid",
	"challanNumber",
	"refId",
	"transactionId",
}

// Service manages Bill of Entry registry records (boe_details), attachments, and CSV import.
type Service struct {
	db             *sql.DB
	sec            *security.Service
	audit          *audit.Service
	attachmentsDir string
}

// NewService constructs a BOE registry Service.
func NewService(db *sql.DB, sec *security.Service, auditSvc *audit.Service, attachmentsDir string) *Service {
	return &Service{
		db:             db,
		sec:            sec,
		audit:          auditSvc,
		attachmentsDir: attachmentsDir,
	}
}

// SetDB rebinds the service to an active database handle.
func (s *Service) SetDB(db *sql.DB) {
	s.db = db
}

var allowedBOEDocCategories = map[string]bool{
	"FIRST_COPY": true,
	"FINAL_COPY": true,
	"CHALLAN":    true,
	"DO_COPY":    true,
	"OTHER":      true,
}

// List returns active BOE detail records filtered optionally by BE number, location, or challan.
func (s *Service) List(search string) ([]models.BOEDetail, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}
	where := "deleted_at IS NULL"
	var args []any
	if q := strings.TrimSpace(search); q != "" {
		like := "%" + q + "%"
		where += " AND (be_number LIKE ? OR location LIKE ? OR COALESCE(challan_number,'') LIKE ? OR COALESCE(ref_id,'') LIKE ?)"
		args = append(args, like, like, like, like)
	}
	rows, err := s.db.Query(`
		SELECT id, be_number, be_date, location, total_assessment_value, duty_amount,
		       COALESCE(payment_date,''), COALESCE(duty_paid,0), COALESCE(challan_number,''),
		       COALESCE(ref_id,''), COALESCE(transaction_id,''),
		       COALESCE(boe_stage,'FIRST_COPY'), COALESCE(first_copy_date,''),
		       COALESCE(final_copy_date,''), COALESCE(ooc_date,'')
		FROM boe_details
		WHERE `+where+`
		ORDER BY be_date DESC, id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []models.BOEDetail
	for rows.Next() {
		var b models.BOEDetail
		if err := rows.Scan(
			&b.ID, &b.BENumber, &b.BEDate, &b.Location, &b.TotalAssessmentValue, &b.DutyAmount,
			&b.PaymentDate, &b.DutyPaid, &b.ChallanNumber, &b.RefID, &b.TransactionID,
			&b.BOEStage, &b.FirstCopyDate, &b.FinalCopyDate, &b.OOCDate,
		); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// GetByID fetches a single non-deleted BOE detail record.
func (s *Service) GetByID(id string) (models.BOEDetail, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return models.BOEDetail{}, err
	}
	return s.getByIDRaw(id)
}

func (s *Service) getByIDRaw(id string) (models.BOEDetail, error) {
	var b models.BOEDetail
	err := s.db.QueryRow(`
		SELECT id, be_number, be_date, location, total_assessment_value, duty_amount,
		       COALESCE(payment_date,''), COALESCE(duty_paid,0), COALESCE(challan_number,''),
		       COALESCE(ref_id,''), COALESCE(transaction_id,''),
		       COALESCE(boe_stage,'FIRST_COPY'), COALESCE(first_copy_date,''),
		       COALESCE(final_copy_date,''), COALESCE(ooc_date,'')
		FROM boe_details
		WHERE id = ? AND deleted_at IS NULL`, strings.TrimSpace(id)).Scan(
		&b.ID, &b.BENumber, &b.BEDate, &b.Location, &b.TotalAssessmentValue, &b.DutyAmount,
		&b.PaymentDate, &b.DutyPaid, &b.ChallanNumber, &b.RefID, &b.TransactionID,
		&b.BOEStage, &b.FirstCopyDate, &b.FinalCopyDate, &b.OOCDate,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return models.BOEDetail{}, fmt.Errorf("BOE %q not found", id)
	}
	return b, err
}

// Create validates and inserts a new BOE registry entry.
func (s *Service) Create(in models.BOEDetailInput) (models.BOEDetail, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.BOEDetail{}, err
	}
	if err := normalizeBOEInput(&in); err != nil {
		return models.BOEDetail{}, err
	}
	if in.BOEStage == "" {
		in.BOEStage = "FIRST_COPY"
	}
	var exists int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM boe_details WHERE be_number = ? AND be_date = ? AND deleted_at IS NULL`, in.BENumber, in.BEDate).Scan(&exists)
	if exists > 0 {
		return models.BOEDetail{}, fmt.Errorf("active BOE record already exists for BE Number %s and Date %s", in.BENumber, in.BEDate)
	}
	// Purge any soft-deleted phantom with the same (be_number, be_date) so the new active record can be inserted cleanly.
	_, _ = s.db.Exec(`DELETE FROM boe_details WHERE be_number = ? AND be_date = ? AND deleted_at IS NOT NULL`, in.BENumber, in.BEDate)

	id := "BOE-" + strings.ToUpper(uuid.NewString()[:8])
	_, err = s.db.Exec(`
		INSERT INTO boe_details (
			id, be_number, be_date, location, total_assessment_value, duty_amount,
			payment_date, duty_paid, challan_number, ref_id, transaction_id,
			boe_stage, first_copy_date, final_copy_date, ooc_date
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, in.BENumber, in.BEDate, in.Location, in.TotalAssessmentValue, in.DutyAmount,
		nullStr(in.PaymentDate), in.DutyPaid, nullStr(in.ChallanNumber), nullStr(in.RefID), nullStr(in.TransactionID),
		in.BOEStage, in.FirstCopyDate, in.FinalCopyDate, in.OOCDate,
	)
	if err != nil {
		return models.BOEDetail{}, fmt.Errorf("create BOE: %w", err)
	}
	created, err := s.getByIDRaw(id)
	if err != nil {
		return models.BOEDetail{}, err
	}
	if s.audit != nil {
		_ = s.audit.RecordTableAudit("boe_details", id, "INSERT", sess.UserID, nil, created, nil)
		_ = s.audit.RecordUserActivity(sess.UserID, "boe.create", "boe_details", id, "SUCCESS", "INFO", map[string]any{
			"beNumber": created.BENumber,
			"beDate":   created.BEDate,
			"boeStage": created.BOEStage,
		})
	}
	return created, nil
}

// Update updates an existing BOE registry record.
func (s *Service) Update(id string, in models.BOEDetailInput) (models.BOEDetail, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.BOEDetail{}, err
	}
	cleanID := strings.TrimSpace(id)
	before, err := s.getByIDRaw(cleanID)
	if err != nil {
		return models.BOEDetail{}, err
	}
	if err := s.checkLinkedShipmentNotFrozen("", cleanID); err != nil {
		return models.BOEDetail{}, err
	}
	if err := normalizeBOEInput(&in); err != nil {
		return models.BOEDetail{}, err
	}
	if in.BOEStage == "" {
		in.BOEStage = before.BOEStage
		if in.BOEStage == "" {
			in.BOEStage = "FIRST_COPY"
		}
	}
	if in.FirstCopyDate == "" {
		in.FirstCopyDate = before.FirstCopyDate
	}
	if in.FinalCopyDate == "" {
		in.FinalCopyDate = before.FinalCopyDate
	}
	if in.OOCDate == "" {
		in.OOCDate = before.OOCDate
	}

	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		if _, uErr := tx.Exec(`
			UPDATE boe_details SET
				be_number = ?, be_date = ?, location = ?,
				total_assessment_value = ?, duty_amount = ?,
				payment_date = ?, duty_paid = ?, challan_number = ?,
				ref_id = ?, transaction_id = ?,
				boe_stage = ?, first_copy_date = ?, final_copy_date = ?, ooc_date = ?
			WHERE id = ? AND deleted_at IS NULL`,
			in.BENumber, in.BEDate, in.Location, in.TotalAssessmentValue, in.DutyAmount,
			nullStr(in.PaymentDate), in.DutyPaid, nullStr(in.ChallanNumber), nullStr(in.RefID), nullStr(in.TransactionID),
			in.BOEStage, in.FirstCopyDate, in.FinalCopyDate, in.OOCDate,
			cleanID,
		); uErr != nil {
			return uErr
		}
		// Promote calculation-owned RoDTEP reservations to confirmed debits on FINAL_COPY / OOC / challan.
		return calcsync.SyncBOETx(tx, cleanID, calcsync.Operator{UserID: sess.UserID, Name: sess.Username}, "BOE registry updated")
	})
	if err != nil {
		return models.BOEDetail{}, fmt.Errorf("update BOE %s: %w", id, err)
	}
	after, err := s.getByIDRaw(cleanID)
	if err != nil {
		return models.BOEDetail{}, err
	}
	if s.audit != nil {
		_ = s.audit.RecordTableAudit("boe_details", cleanID, "UPDATE", sess.UserID, before, after, nil)
		_ = s.audit.RecordUserActivity(sess.UserID, "boe.update", "boe_details", cleanID, "SUCCESS", "INFO", map[string]any{
			"beNumber": after.BENumber,
			"beDate":   after.BEDate,
			"boeStage": after.BOEStage,
			"dutyPaid": after.DutyPaid,
		})
	}
	return after, nil
}

// UpsertFromParsedBOE creates or updates an active boe_details record matching (beNumber, beDate),
// ensuring it is not already claimed by a different active shipment.
func (s *Service) UpsertFromParsedBOE(in models.BOEDetailInput, shipmentID string) (models.BOEDetail, error) {
	if _, err := s.sec.RequirePermission(security.PermDataWrite); err != nil {
		return models.BOEDetail{}, err
	}
	rawIn := in
	if err := normalizeBOEInput(&in); err != nil {
		return models.BOEDetail{}, err
	}

	var existingID string
	err := s.db.QueryRow(`
		SELECT id FROM boe_details
		WHERE be_number = ? AND be_date = ? AND deleted_at IS NULL
		LIMIT 1`, in.BENumber, in.BEDate).Scan(&existingID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return models.BOEDetail{}, fmt.Errorf("lookup BOE: %w", err)
	}
	if existingID == "" {
		return s.Create(in)
	}

	cleanShipID := strings.TrimSpace(shipmentID)
	if cleanShipID != "" {
		if err := repositories.EnsureActiveBOEAvailable(s.db, existingID, cleanShipID); err != nil {
			return models.BOEDetail{}, err
		}
	}

	before, err := s.getByIDRaw(existingID)
	if err != nil {
		return models.BOEDetail{}, err
	}

	merged := models.BOEDetailInput{
		BENumber:             in.BENumber,
		BEDate:               in.BEDate,
		Location:             firstNonEmpty(rawIn.Location, before.Location),
		TotalAssessmentValue: firstPositive(rawIn.TotalAssessmentValue, before.TotalAssessmentValue),
		DutyAmount:           firstPositive(rawIn.DutyAmount, before.DutyAmount),
		PaymentDate:          firstNonEmpty(rawIn.PaymentDate, before.PaymentDate),
		DutyPaid:             firstPositive(rawIn.DutyPaid, before.DutyPaid),
		ChallanNumber:        firstNonEmpty(rawIn.ChallanNumber, before.ChallanNumber),
		RefID:                firstNonEmpty(rawIn.RefID, before.RefID),
		TransactionID:        firstNonEmpty(rawIn.TransactionID, before.TransactionID),
		BOEStage:             firstNonEmpty(rawIn.BOEStage, before.BOEStage),
		FirstCopyDate:        firstNonEmpty(rawIn.FirstCopyDate, before.FirstCopyDate),
		FinalCopyDate:        firstNonEmpty(rawIn.FinalCopyDate, before.FinalCopyDate),
		OOCDate:              firstNonEmpty(rawIn.OOCDate, before.OOCDate),
	}
	return s.Update(existingID, merged)
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return strings.TrimSpace(a)
	}
	return strings.TrimSpace(b)
}

func firstPositive(a, b float64) float64 {
	if a > 0 {
		return a
	}
	return b
}

// Delete soft-deletes a BOE detail entry after verifying no active calculations depend on it.
func (s *Service) Delete(id string) error {
	sess, err := s.sec.RequirePermission(security.PermDataDelete)
	if err != nil {
		return err
	}
	before, err := s.getByIDRaw(id)
	if err != nil {
		return err
	}
	if depErr, err := integrity.CheckDependencies(context.Background(), s.db, "boe_details", id, true); err != nil {
		return err
	} else if depErr != nil {
		return depErr
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := s.db.Exec(`UPDATE boe_details SET deleted_at = ?, deleted_by = ? WHERE id = ? AND deleted_at IS NULL`, now, sess.UserID, strings.TrimSpace(id)); err != nil {
		return err
	}
	if s.audit != nil {
		_ = s.audit.RecordTableAudit("boe_details", id, "DELETE", sess.UserID, before, nil, map[string]any{"softDelete": true})
		_ = s.audit.RecordUserActivity(sess.UserID, "boe.delete", "boe_details", id, "SUCCESS", "INFO", map[string]any{
			"beNumber": before.BENumber,
			"beDate":   before.BEDate,
		})
	}
	return nil
}

// DownloadTemplateCSV returns a 10-column BOE registry CSV template.
func (s *Service) DownloadTemplateCSV() (string, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return "", err
	}
	return validation.EncodeCSV(boeTemplateHeaders, [][]string{{
		"BE-8822110",
		"2026-11-10",
		"INMAA4",
		"1250000",
		"315000",
		"2026-11-11",
		"315000",
		"CH-99881",
		"REF-01",
		"TXN-4455",
	}})
}

// ImportCSV parses BOE registry CSV (requires beNumber, beDate) with duplicate rejection on (beNumber, beDate).
func (s *Service) ImportCSV(content string) (models.CSVImportResult, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.CSVImportResult{}, err
	}
	headers, rows, err := validation.ParseCSV(content, true)
	if err != nil {
		return models.CSVImportResult{}, err
	}
	idx := validation.HeaderIndex(headers)
	res := models.CSVImportResult{TotalRows: len(rows)}

	for i, row := range rows {
		rowNum := i + 2
		beNo := validation.CellByAliases(row, idx, "beNumber", "be_number")
		beDateRaw := validation.CellByAliases(row, idx, "beDate", "be_date")
		if beNo == "" || beDateRaw == "" {
			res.SkippedRows++
			res.Errors = append(res.Errors, models.CSVImportRowError{Row: rowNum, Message: "beNumber and beDate are required"})
			continue
		}
		beDate, dErr := validation.NormalizeDate(beDateRaw)
		if dErr != nil || beDate == "" {
			res.SkippedRows++
			res.Errors = append(res.Errors, models.CSVImportRowError{Row: rowNum, Message: fmt.Sprintf("invalid beDate %q", beDateRaw)})
			continue
		}

		var exists int
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM boe_details WHERE be_number = ? AND be_date = ? AND deleted_at IS NULL`, beNo, beDate).Scan(&exists)
		if exists > 0 {
			res.SkippedRows++
			res.Errors = append(res.Errors, models.CSVImportRowError{Row: rowNum, Message: fmt.Sprintf("duplicate BE (%s, %s)", beNo, beDate)})
			continue
		}

		// Purge any soft-deleted phantom with the same (be_number, be_date) before inserting.
		_, _ = s.db.Exec(`DELETE FROM boe_details WHERE be_number = ? AND be_date = ? AND deleted_at IS NOT NULL`, beNo, beDate)

		location := validation.CellByAliases(row, idx, "location")
		if location == "" {
			location = "INMAA4"
		}
		assVal, _ := strconv.ParseFloat(strings.ReplaceAll(validation.CellByAliases(row, idx, "totalAssessmentValue", "total_assessment_value"), ",", ""), 64)
		dutyAmt, _ := strconv.ParseFloat(strings.ReplaceAll(validation.CellByAliases(row, idx, "dutyAmount", "duty_amount"), ",", ""), 64)
		dutyPaid, _ := strconv.ParseFloat(strings.ReplaceAll(validation.CellByAliases(row, idx, "dutyPaid", "duty_paid"), ",", ""), 64)
		payDate, _ := validation.NormalizeDate(validation.CellByAliases(row, idx, "paymentDate", "payment_date"))

		id := "BOE-" + strings.ToUpper(uuid.NewString()[:8])
		_, err := s.db.Exec(`
			INSERT INTO boe_details (id, be_number, be_date, location, total_assessment_value, duty_amount, payment_date, duty_paid, challan_number, ref_id, transaction_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, beNo, beDate, location, assVal, dutyAmt,
			nullStr(payDate), dutyPaid,
			nullStr(validation.CellByAliases(row, idx, "challanNumber", "challan_number")),
			nullStr(validation.CellByAliases(row, idx, "refId", "ref_id")),
			nullStr(validation.CellByAliases(row, idx, "transactionId", "transaction_id")),
		)
		if err != nil {
			res.SkippedRows++
			res.Errors = append(res.Errors, models.CSVImportRowError{Row: rowNum, Message: err.Error()})
			continue
		}
		res.ImportedRows++
		if s.audit != nil {
			_ = s.audit.RecordTableAudit("boe_details", id, "INSERT", sess.UserID, nil, map[string]any{"beNumber": beNo, "beDate": beDate}, nil)
		}
	}
	if res.ImportedRows > 0 && s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "boe.import_csv", "boe_details", "", "SUCCESS", "INFO", map[string]any{
			"importedRows": res.ImportedRows,
			"skippedRows":  res.SkippedRows,
		})
	}
	return res, nil
}

// ListAttachments returns stored file attachments for a boe_calculations ID (including any attachments linked to its BOE).
func (s *Service) ListAttachments(calcID string) ([]models.BOEAttachment, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}
	cleanCalcID := strings.TrimSpace(calcID)
	if cleanCalcID == "" {
		return []models.BOEAttachment{}, nil
	}
	var linkedBOEID string
	_ = s.db.QueryRow(`SELECT COALESCE(boe_id, '') FROM boe_calculations WHERE id = ? AND deleted_at IS NULL`, cleanCalcID).Scan(&linkedBOEID)

	var (
		rows *sql.Rows
		err  error
	)
	if strings.TrimSpace(linkedBOEID) != "" {
		rows, err = s.db.Query(`
			SELECT id, COALESCE(boe_calculation_id, ''), COALESCE(boe_id, ''), COALESCE(doc_category, 'OTHER'), file_name, file_path, uploaded_at
			FROM boe_attachments
			WHERE boe_calculation_id = ? OR boe_id = ?
			ORDER BY uploaded_at DESC, id DESC`, cleanCalcID, strings.TrimSpace(linkedBOEID))
	} else {
		rows, err = s.db.Query(`
			SELECT id, COALESCE(boe_calculation_id, ''), COALESCE(boe_id, ''), COALESCE(doc_category, 'OTHER'), file_name, file_path, uploaded_at
			FROM boe_attachments
			WHERE boe_calculation_id = ?
			ORDER BY uploaded_at DESC, id DESC`, cleanCalcID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanBOEAttachments(rows)
}

// ListAttachmentsByBOE returns stored file attachments linked to a boe_details ID (directly or via boe_calculations).
func (s *Service) ListAttachmentsByBOE(boeID string) ([]models.BOEAttachment, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}
	cleanBOEID := strings.TrimSpace(boeID)
	if cleanBOEID == "" {
		return []models.BOEAttachment{}, nil
	}
	rows, err := s.db.Query(`
		SELECT id, COALESCE(boe_calculation_id, ''), COALESCE(boe_id, ''), COALESCE(doc_category, 'OTHER'), file_name, file_path, uploaded_at
		FROM boe_attachments
		WHERE boe_id = ?
		   OR boe_calculation_id IN (
		       SELECT id FROM boe_calculations WHERE boe_id = ? AND deleted_at IS NULL
		   )
		ORDER BY uploaded_at DESC, id DESC`, cleanBOEID, cleanBOEID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanBOEAttachments(rows)
}

func scanBOEAttachments(rows *sql.Rows) ([]models.BOEAttachment, error) {
	var out []models.BOEAttachment
	for rows.Next() {
		var a models.BOEAttachment
		if err := rows.Scan(&a.ID, &a.BOECalculationID, &a.BOEID, &a.DocCategory, &a.FileName, &a.FilePath, &a.UploadedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// SaveAttachment writes a BOE attachment safely into the sandboxed attachmentsDir/boe folder and indexes it in DB.
func (s *Service) SaveAttachment(calcID, fileName string, content []byte) (models.BOEAttachment, error) {
	return s.SaveAttachmentWithCategory(calcID, "", "OTHER", fileName, content)
}

// SaveAttachmentBase64 decodes a base64 (or data-URL) attachment payload and stores it via SaveAttachmentWithCategory.
func (s *Service) SaveAttachmentBase64(calcID, boeID, docCategory, fileName, base64Data string) (models.BOEAttachment, error) {
	clean := strings.TrimSpace(base64Data)
	if idx := strings.Index(clean, ";base64,"); idx >= 0 {
		clean = clean[idx+len(";base64,"):]
	}
	raw, err := base64.StdEncoding.DecodeString(clean)
	if err != nil {
		return models.BOEAttachment{}, fmt.Errorf("invalid base64 attachment payload: %w", err)
	}
	return s.SaveAttachmentWithCategory(calcID, boeID, docCategory, fileName, raw)
}

// SaveAttachmentWithCategory writes a categorized BOE attachment linked to a calculation and/or directly to a BOE detail.
func (s *Service) SaveAttachmentWithCategory(calcID, boeID, docCategory, fileName string, content []byte) (models.BOEAttachment, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.BOEAttachment{}, err
	}
	if s.attachmentsDir == "" {
		return models.BOEAttachment{}, errors.New("attachments directory is not configured")
	}
	if len(content) == 0 || len(content) > 25*1024*1024 {
		return models.BOEAttachment{}, errors.New("attachment size must be between 1 byte and 25 MB")
	}
	baseName := filepath.Base(strings.TrimSpace(fileName))
	if baseName == "" || baseName == "." || baseName == ".." {
		return models.BOEAttachment{}, errors.New("invalid attachment file name")
	}

	cleanCalcID := strings.TrimSpace(calcID)
	cleanBOEID := strings.TrimSpace(boeID)
	if cleanCalcID == "" && cleanBOEID == "" {
		return models.BOEAttachment{}, errors.New("either boeCalculationId or boeId is required")
	}

	normCategory := strings.ToUpper(strings.TrimSpace(docCategory))
	if normCategory == "" {
		normCategory = "OTHER"
	}
	if !allowedBOEDocCategories[normCategory] {
		return models.BOEAttachment{}, fmt.Errorf("invalid docCategory %q", docCategory)
	}

	if cleanCalcID != "" {
		var calcBOEID string
		err := s.db.QueryRow(`SELECT COALESCE(boe_id, '') FROM boe_calculations WHERE id = ? AND deleted_at IS NULL`, cleanCalcID).Scan(&calcBOEID)
		if errors.Is(err, sql.ErrNoRows) {
			return models.BOEAttachment{}, fmt.Errorf("BOE calculation %q not found", cleanCalcID)
		}
		if err != nil {
			return models.BOEAttachment{}, err
		}
		if cleanBOEID == "" && strings.TrimSpace(calcBOEID) != "" {
			cleanBOEID = strings.TrimSpace(calcBOEID)
		}
	}
	if cleanBOEID != "" {
		var boeExists int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM boe_details WHERE id = ? AND deleted_at IS NULL`, cleanBOEID).Scan(&boeExists); err != nil {
			return models.BOEAttachment{}, err
		}
		if boeExists == 0 {
			return models.BOEAttachment{}, fmt.Errorf("BOE %q not found", cleanBOEID)
		}
	}

	if err := s.checkLinkedShipmentNotFrozen(cleanCalcID, cleanBOEID); err != nil {
		return models.BOEAttachment{}, err
	}

	folderKey := cleanCalcID
	if folderKey == "" {
		folderKey = cleanBOEID
	}
	safeFolder := filepath.Base(folderKey)
	if safeFolder == "" || safeFolder == "." || safeFolder == ".." || safeFolder != folderKey {
		return models.BOEAttachment{}, errors.New("invalid attachment folder identifier")
	}

	safeDir := filepath.Join(s.attachmentsDir, "boe", safeFolder)
	if err := os.MkdirAll(safeDir, 0o700); err != nil {
		return models.BOEAttachment{}, err
	}
	attID := "ATT-" + strings.ToUpper(uuid.NewString()[:8])
	relPath := filepath.Join("boe", safeFolder, attID+"_"+baseName)
	fullPath := filepath.Join(s.attachmentsDir, relPath)
	if err := os.WriteFile(fullPath, content, 0o600); err != nil {
		return models.BOEAttachment{}, err
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := s.db.Exec(`
		INSERT INTO boe_attachments (id, boe_calculation_id, boe_id, doc_category, file_name, file_path, uploaded_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		attID, nullStr(cleanCalcID), nullStr(cleanBOEID), normCategory, baseName, relPath, now,
	); err != nil {
		_ = os.Remove(fullPath)
		return models.BOEAttachment{}, err
	}
	created := models.BOEAttachment{
		ID:               attID,
		BOECalculationID: cleanCalcID,
		BOEID:            cleanBOEID,
		DocCategory:      normCategory,
		FileName:         baseName,
		FilePath:         relPath,
		UploadedAt:       now,
	}
	if s.audit != nil {
		_ = s.audit.RecordTableAudit("boe_attachments", attID, "INSERT", sess.UserID, nil, created, map[string]any{
			"boeCalculationId": cleanCalcID,
			"boeId":            cleanBOEID,
			"docCategory":      normCategory,
		})
		_ = s.audit.RecordUserActivity(sess.UserID, "boe_attachment.upload", "boe_attachments", attID, "SUCCESS", "INFO", map[string]any{
			"boeCalculationId": cleanCalcID,
			"boeId":            cleanBOEID,
			"docCategory":      normCategory,
			"fileName":         baseName,
		})
	}
	return created, nil
}

// DeleteAttachment removes a BOE attachment DB record and underlying file after checking linked shipment freeze state.
func (s *Service) DeleteAttachment(id string) error {
	sess, err := s.sec.RequirePermission(security.PermDataDelete)
	if err != nil {
		return err
	}
	cleanID := strings.TrimSpace(id)
	var calcID, boeID, relPath string
	err = s.db.QueryRow(`
		SELECT COALESCE(boe_calculation_id, ''), COALESCE(boe_id, ''), file_path
		FROM boe_attachments
		WHERE id = ?`, cleanID).Scan(&calcID, &boeID, &relPath)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("attachment %q not found", id)
	}
	if err != nil {
		return err
	}
	if err := s.checkLinkedShipmentNotFrozen(calcID, boeID); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM boe_attachments WHERE id = ?`, cleanID); err != nil {
		return err
	}
	if s.attachmentsDir != "" && strings.TrimSpace(relPath) != "" {
		_ = os.Remove(filepath.Join(s.attachmentsDir, relPath))
	}
	if s.audit != nil {
		_ = s.audit.RecordTableAudit("boe_attachments", cleanID, "DELETE", sess.UserID, map[string]any{
			"boeCalculationId": calcID,
			"boeId":            boeID,
		}, nil, nil)
		_ = s.audit.RecordUserActivity(sess.UserID, "boe_attachment.delete", "boe_attachments", cleanID, "SUCCESS", "INFO", map[string]any{
			"boeCalculationId": calcID,
			"boeId":            boeID,
		})
	}
	return nil
}

func (s *Service) checkLinkedShipmentNotFrozen(calcID, boeID string) error {
	cleanCalcID := strings.TrimSpace(calcID)
	cleanBOEID := strings.TrimSpace(boeID)

	var frozenShipmentID string
	if cleanCalcID != "" {
		err := s.db.QueryRow(`
			SELECT s.id
			FROM boe_calculations bc
			JOIN shipments s ON s.id = bc.shipment_id
			WHERE bc.id = ? AND bc.deleted_at IS NULL AND s.deleted_at IS NULL AND s.is_frozen = 1
			LIMIT 1`, cleanCalcID).Scan(&frozenShipmentID)
		if err == nil && frozenShipmentID != "" {
			return fmt.Errorf("shipment %s is frozen and cannot accept BOE updates", frozenShipmentID)
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if cleanBOEID == "" {
			_ = s.db.QueryRow(`SELECT COALESCE(boe_id, '') FROM boe_calculations WHERE id = ? AND deleted_at IS NULL`, cleanCalcID).Scan(&cleanBOEID)
			cleanBOEID = strings.TrimSpace(cleanBOEID)
		}
	}

	if cleanBOEID != "" {
		err := s.db.QueryRow(`
			SELECT id
			FROM shipments
			WHERE boe_id = ? AND deleted_at IS NULL AND is_frozen = 1
			LIMIT 1`, cleanBOEID).Scan(&frozenShipmentID)
		if err == nil && frozenShipmentID != "" {
			return fmt.Errorf("shipment %s is frozen and cannot accept BOE updates", frozenShipmentID)
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		err = s.db.QueryRow(`
			SELECT s.id
			FROM boe_calculations bc
			JOIN shipments s ON s.id = bc.shipment_id
			WHERE bc.boe_id = ? AND bc.deleted_at IS NULL AND s.deleted_at IS NULL AND s.is_frozen = 1
			LIMIT 1`, cleanBOEID).Scan(&frozenShipmentID)
		if err == nil && frozenShipmentID != "" {
			return fmt.Errorf("shipment %s is frozen and cannot accept BOE updates", frozenShipmentID)
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	return nil
}

func normalizeBOEInput(in *models.BOEDetailInput) error {
	in.BENumber = strings.TrimSpace(in.BENumber)
	in.Location = strings.TrimSpace(in.Location)
	if in.BENumber == "" {
		return errors.New("beNumber is required")
	}
	beDate, err := validation.NormalizeDate(in.BEDate)
	if err != nil || beDate == "" {
		return errors.New("valid beDate is required")
	}
	in.BEDate = beDate
	if in.Location == "" {
		in.Location = "INMAA4"
	}
	in.BOEStage = strings.ToUpper(strings.TrimSpace(in.BOEStage))
	if in.BOEStage != "" && in.BOEStage != "FIRST_COPY" && in.BOEStage != "FINAL_COPY" {
		return fmt.Errorf("invalid boeStage %q (expected FIRST_COPY or FINAL_COPY)", in.BOEStage)
	}
	for _, ptr := range []*string{&in.PaymentDate, &in.FirstCopyDate, &in.FinalCopyDate, &in.OOCDate} {
		if strings.TrimSpace(*ptr) != "" {
			norm, dErr := validation.NormalizeDate(*ptr)
			if dErr != nil {
				return dErr
			}
			*ptr = norm
		} else {
			*ptr = ""
		}
	}
	if in.TotalAssessmentValue < 0 || in.DutyAmount < 0 || in.DutyPaid < 0 {
		return errors.New("monetary BOE values cannot be negative")
	}
	return nil
}

func nullStr(s string) any {
	t := strings.TrimSpace(s)
	if t == "" {
		return nil
	}
	return t
}
