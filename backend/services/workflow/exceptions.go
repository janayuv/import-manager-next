package workflow

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/janayuv/import-manager-next/backend/database/transactions"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

func adaptiveSLAHours(priority string) int {
	switch strings.ToUpper(priority) {
	case "CRITICAL":
		return 4
	case "HIGH":
		return 12
	case "MEDIUM":
		return 24
	default:
		return 72
	}
}

func priorityForExceptionType(exType string) string {
	switch exType {
	case "OVERDUE_ETA":
		return "HIGH"
	case "MISSING_BOE":
		return "HIGH"
	case "MISSING_EXPENSE":
		return "MEDIUM"
	default:
		return "MEDIUM"
	}
}

// DetectExceptions scans active non-delivered shipments for OVERDUE_ETA, MISSING_BOE (>7d), and MISSING_EXPENSE,
// computes adaptive SLA deadlines, self-heals stale IN_PROGRESS (>14d) cases back to OPEN, and logs SLA escalations.
func (s *Service) DetectExceptions() (models.ExceptionDetectionResult, error) {
	sess, err := s.security.RequireAnyPermission(security.PermAutomationMutate, security.PermAutomationOpsCenter)
	if err != nil {
		return models.ExceptionDetectionResult{}, err
	}
	res, err := s.runExceptionScanInternal(context.Background(), sess.UserID)
	if err != nil {
		return models.ExceptionDetectionResult{}, err
	}
	_ = s.audit.RecordTableAudit("exception_cases", "scan", "DETECT", sess.UserID, nil, res, nil)
	return res, nil
}

func (s *Service) runExceptionScanInternal(ctx context.Context, actor string) (models.ExceptionDetectionResult, error) {
	return s.runExceptionScanAt(ctx, actor, time.Now().UTC())
}

// runExceptionScanAt executes the exception detector + SLA escalation pass using nowUTC for stored UTC timestamps
// and Asia/Kolkata calendar dates for date-only comparisons.
func (s *Service) runExceptionScanAt(ctx context.Context, actor string, nowUTC time.Time) (models.ExceptionDetectionResult, error) {
	if err := s.restoreCtrl.RequireIdle(); err != nil {
		return models.ExceptionDetectionResult{}, err
	}
	now := nowUTC.UTC()
	nowStr := now.Format("2006-01-02 15:04:05")
	todayStr, sevenDaysAgo := istDateBounds(now)
	fourteenDaysAgo := now.AddDate(0, 0, -14).Format("2006-01-02 15:04:05")

	var out models.ExceptionDetectionResult

	type candidate struct {
		exType     string
		shipmentID string
	}
	var candidates []candidate

	// 1. OVERDUE_ETA: eta before today on active non-delivered shipments
	q1 := `SELECT id FROM shipments
	       WHERE deleted_at IS NULL
	         AND LOWER(COALESCE(status, '')) NOT IN ('delivered', 'cancelled')
	         AND COALESCE(eta, '') != ''
	         AND substr(eta, 1, 10) < ?`
	rows1, err := s.db.QueryContext(ctx, q1, todayStr)
	if err != nil {
		return models.ExceptionDetectionResult{}, fmt.Errorf("query overdue eta: %w", err)
	}
	for rows1.Next() {
		var id string
		if rows1.Scan(&id) == nil {
			candidates = append(candidates, candidate{"OVERDUE_ETA", id})
		}
	}
	_ = rows1.Close()

	// 2. MISSING_BOE: invoice_date <= 7 days ago and no active boe_calculations record
	q2 := `SELECT sh.id FROM shipments sh
	       WHERE sh.deleted_at IS NULL
	         AND LOWER(COALESCE(sh.status, '')) IN ('in-transit', 'customs-clearance', 'docs-rcvd')
	         AND substr(COALESCE(sh.invoice_date, ''), 1, 10) <= ?
	         AND NOT EXISTS (
	           SELECT 1 FROM boe_calculations bc WHERE bc.shipment_id = sh.id AND bc.deleted_at IS NULL
	         )`
	rows2, err := s.db.QueryContext(ctx, q2, sevenDaysAgo)
	if err != nil {
		return models.ExceptionDetectionResult{}, fmt.Errorf("query missing boe: %w", err)
	}
	for rows2.Next() {
		var id string
		if rows2.Scan(&id) == nil {
			candidates = append(candidates, candidate{"MISSING_BOE", id})
		}
	}
	_ = rows2.Close()

	// 3. MISSING_EXPENSE: customs-clearance / ready-dly shipment without active expenses
	q3 := `SELECT sh.id FROM shipments sh
	       WHERE sh.deleted_at IS NULL
	         AND LOWER(COALESCE(sh.status, '')) IN ('customs-clearance', 'ready-dly')
	         AND NOT EXISTS (
	           SELECT 1 FROM expenses ex WHERE ex.shipment_id = sh.id AND ex.deleted_at IS NULL
	         )`
	rows3, err := s.db.QueryContext(ctx, q3)
	if err != nil {
		return models.ExceptionDetectionResult{}, fmt.Errorf("query missing expense: %w", err)
	}
	for rows3.Next() {
		var id string
		if rows3.Scan(&id) == nil {
			candidates = append(candidates, candidate{"MISSING_EXPENSE", id})
		}
	}
	_ = rows3.Close()

	err = transactions.WithinTx(ctx, s.db, func(tx *sql.Tx) error {
		for _, c := range candidates {
			var existingID string
			err := tx.QueryRowContext(ctx,
				`SELECT id FROM exception_cases
				 WHERE exception_type = ? AND entity_id = ? AND status IN ('OPEN', 'IN_PROGRESS')
				 LIMIT 1`,
				c.exType, c.shipmentID,
			).Scan(&existingID)
			if err == nil && existingID != "" {
				out.UpdatedCount++
				continue
			}

			prio := priorityForExceptionType(c.exType)
			slaDeadline := now.Add(time.Duration(adaptiveSLAHours(prio)) * time.Hour).Format("2006-01-02 15:04:05")
			caseID := newID("ex")
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO exception_cases
				 (id, exception_type, entity_type, entity_id, status, priority, created_at, updated_at, sla_deadline, sla_status)
				 VALUES (?, ?, 'shipment', ?, 'OPEN', ?, ?, ?, ?, 'ON_TIME')`,
				caseID, c.exType, c.shipmentID, prio, nowStr, nowStr, slaDeadline,
			); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO exception_lifecycle_events (id, exception_case_id, event_type, user_id, details, created_at)
				 VALUES (?, ?, 'CREATED', ?, ?, ?)`,
				newID("exev"), caseID, actor, fmt.Sprintf("NONE -> OPEN (%s)", c.exType), nowStr,
			); err != nil {
				return err
			}
			out.CreatedCount++
		}

		// Self-heal stale IN_PROGRESS > 14d back to OPEN and advance lifecycle_generation
		staleRows, sErr := tx.QueryContext(ctx,
			`SELECT id FROM exception_cases
			 WHERE status = 'IN_PROGRESS' AND COALESCE(assigned_at, updated_at) < ?`,
			fourteenDaysAgo,
		)
		if sErr == nil {
			var staleIDs []string
			for staleRows.Next() {
				var sid string
				if staleRows.Scan(&sid) == nil {
					staleIDs = append(staleIDs, sid)
				}
			}
			_ = staleRows.Close()

			for _, sid := range staleIDs {
				if _, uErr := tx.ExecContext(ctx,
					`UPDATE exception_cases
					 SET status = 'OPEN', assigned_to = NULL, lifecycle_generation = lifecycle_generation + 1, updated_at = ?
					 WHERE id = ? AND status = 'IN_PROGRESS'`,
					nowStr, sid,
				); uErr == nil {
					if _, lErr := tx.ExecContext(ctx,
						`INSERT INTO exception_lifecycle_events (id, exception_case_id, event_type, user_id, details, created_at)
						 VALUES (?, ?, 'SELF_HEALED', 'self_heal', 'IN_PROGRESS -> OPEN (stale > 14d)', ?)`,
						newID("exev"), sid, nowStr,
					); lErr != nil {
						return lErr
					}
					out.SelfHealedCount++
				}
			}
		}

		// Mark SLA breaches & log escalations cleanly
		breachRows, err := tx.QueryContext(ctx,
			`SELECT id, exception_type FROM exception_cases
			 WHERE status IN ('OPEN', 'IN_PROGRESS') AND sla_status = 'ON_TIME' AND sla_deadline IS NOT NULL AND sla_deadline < ?`,
			nowStr,
		)
		if err == nil {
			var breached [][2]string
			for breachRows.Next() {
				var id, exType string
				if breachRows.Scan(&id, &exType) == nil {
					breached = append(breached, [2]string{id, exType})
				}
			}
			_ = breachRows.Close()

			for _, b := range breached {
				_, _ = tx.ExecContext(ctx,
					`UPDATE exception_cases SET sla_status = 'BREACHED', priority = 'CRITICAL', updated_at = ? WHERE id = ?`,
					nowStr, b[0],
				)
				if _, eErr := tx.ExecContext(ctx,
					`INSERT INTO exception_escalation_log (id, exception_case_id, exception_type, escalation_level, notify_role, details, created_at)
					 VALUES (?, ?, ?, 1, 'admin', 'SLA deadline exceeded', ?)`,
					newID("esc"), b[0], b[1], nowStr,
				); eErr != nil {
					return eErr
				}
				out.EscalatedCount++
			}
		}

		_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM exception_cases WHERE status IN ('OPEN', 'IN_PROGRESS')`).Scan(&out.ActiveOpenCount)
		return nil
	})
	if err != nil {
		return models.ExceptionDetectionResult{}, fmt.Errorf("detect exceptions: %w", err)
	}
	return out, nil
}

// ListExceptions returns exception cases optionally filtered by status or priority.
func (s *Service) ListExceptions(statusFilter, priorityFilter string) ([]models.ExceptionCase, error) {
	if _, err := s.security.RequireAnyPermission(security.PermAutomationView, security.PermAutomationOpsCenter, security.PermDataRead); err != nil {
		return nil, err
	}
	where := []string{"1=1"}
	var args []any
	if st := strings.TrimSpace(statusFilter); st != "" && !strings.EqualFold(st, "all") {
		where = append(where, "ec.status = ?")
		args = append(args, strings.ToUpper(st))
	}
	if pr := strings.TrimSpace(priorityFilter); pr != "" && !strings.EqualFold(pr, "all") {
		where = append(where, "ec.priority = ?")
		args = append(args, strings.ToUpper(pr))
	}

	rows, err := s.db.Query(
		`SELECT ec.id, ec.exception_type, ec.entity_type, ec.entity_id, ec.status, ec.priority,
		        COALESCE(ec.assigned_to, ''), COALESCE(ec.assigned_at, ''), ec.created_at, ec.updated_at,
		        COALESCE(ec.resolved_by, ''), COALESCE(ec.resolved_at, ''), COALESCE(ec.sla_deadline, ''), ec.sla_status,
		        COALESCE(sh.invoice_number, ''), COALESCE(sup.supplier_name, ''), COALESCE(sh.status, ''), COALESCE(sh.eta, '')
		 FROM exception_cases ec
		 LEFT JOIN shipments sh ON ec.entity_type = 'shipment' AND ec.entity_id = sh.id
		 LEFT JOIN suppliers sup ON sh.supplier_id = sup.id
		 WHERE `+strings.Join(where, " AND ")+` ORDER BY ec.created_at DESC LIMIT 200`,
		args...,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []models.ExceptionCase
	for rows.Next() {
		var ex models.ExceptionCase
		if err := rows.Scan(&ex.ID, &ex.ExceptionType, &ex.EntityType, &ex.EntityID, &ex.Status, &ex.Priority,
			&ex.AssignedTo, &ex.AssignedAt, &ex.CreatedAt, &ex.UpdatedAt, &ex.ResolvedBy, &ex.ResolvedAt, &ex.SLADeadline, &ex.SLAStatus,
			&ex.InvoiceNumber, &ex.SupplierName, &ex.ShipmentStatus, &ex.ShipmentETA); err != nil {
			return nil, err
		}
		out = append(out, ex)
	}
	if out == nil {
		out = []models.ExceptionCase{}
	}
	return out, rows.Err()
}

// GetExceptionDetails returns an exception case along with its notes, lifecycle history, and SLA escalations.
func (s *Service) GetExceptionDetails(caseID string) (models.ExceptionCaseDetails, error) {
	if _, err := s.security.RequireAnyPermission(security.PermAutomationView, security.PermAutomationOpsCenter, security.PermDataRead); err != nil {
		return models.ExceptionCaseDetails{}, err
	}
	var out models.ExceptionCaseDetails
	err := s.db.QueryRow(
		`SELECT ec.id, ec.exception_type, ec.entity_type, ec.entity_id, ec.status, ec.priority,
		        COALESCE(ec.assigned_to, ''), COALESCE(ec.assigned_at, ''), ec.created_at, ec.updated_at,
		        COALESCE(ec.resolved_by, ''), COALESCE(ec.resolved_at, ''), COALESCE(ec.sla_deadline, ''), ec.sla_status,
		        COALESCE(sh.invoice_number, ''), COALESCE(sup.supplier_name, ''), COALESCE(sh.status, ''), COALESCE(sh.eta, '')
		 FROM exception_cases ec
		 LEFT JOIN shipments sh ON ec.entity_type = 'shipment' AND ec.entity_id = sh.id
		 LEFT JOIN suppliers sup ON sh.supplier_id = sup.id
		 WHERE ec.id = ?`,
		caseID,
	).Scan(
		&out.Case.ID, &out.Case.ExceptionType, &out.Case.EntityType, &out.Case.EntityID, &out.Case.Status, &out.Case.Priority,
		&out.Case.AssignedTo, &out.Case.AssignedAt, &out.Case.CreatedAt, &out.Case.UpdatedAt,
		&out.Case.ResolvedBy, &out.Case.ResolvedAt, &out.Case.SLADeadline, &out.Case.SLAStatus,
		&out.Case.InvoiceNumber, &out.Case.SupplierName, &out.Case.ShipmentStatus, &out.Case.ShipmentETA,
	)
	if err != nil {
		return models.ExceptionCaseDetails{}, fmt.Errorf("exception case %q not found: %w", caseID, err)
	}

	out.Notes = []models.ExceptionNote{}
	if nRows, nErr := s.db.Query(
		`SELECT note_id, exception_case_id, user_id, note_text, created_at
		 FROM exception_notes WHERE exception_case_id = ? ORDER BY datetime(created_at) DESC, rowid DESC`,
		caseID,
	); nErr == nil {
		defer nRows.Close()
		for nRows.Next() {
			var n models.ExceptionNote
			if nRows.Scan(&n.NoteID, &n.ExceptionCaseID, &n.UserID, &n.NoteText, &n.CreatedAt) == nil {
				out.Notes = append(out.Notes, n)
			}
		}
	}

	out.Lifecycle = []models.ExceptionLifecycleEvent{}
	if lRows, lErr := s.db.Query(
		`SELECT id, exception_case_id, event_type, COALESCE(user_id, ''), COALESCE(details, ''), created_at
		 FROM exception_lifecycle_events WHERE exception_case_id = ? ORDER BY datetime(created_at) DESC, rowid DESC`,
		caseID,
	); lErr == nil {
		defer lRows.Close()
		for lRows.Next() {
			var ev models.ExceptionLifecycleEvent
			if lRows.Scan(&ev.ID, &ev.ExceptionCaseID, &ev.EventType, &ev.UserID, &ev.Details, &ev.CreatedAt) == nil {
				out.Lifecycle = append(out.Lifecycle, ev)
			}
		}
	}

	out.Escalations = []models.ExceptionEscalationRecord{}
	if eRows, eErr := s.db.Query(
		`SELECT id, exception_case_id, exception_type, escalation_level, notify_role, details, created_at
		 FROM exception_escalation_log WHERE exception_case_id = ? ORDER BY datetime(created_at) DESC, rowid DESC`,
		caseID,
	); eErr == nil {
		defer eRows.Close()
		for eRows.Next() {
			var esc models.ExceptionEscalationRecord
			if eRows.Scan(&esc.ID, &esc.ExceptionCaseID, &esc.ExceptionType, &esc.EscalationLevel, &esc.NotifyRole, &esc.Details, &esc.CreatedAt) == nil {
				out.Escalations = append(out.Escalations, esc)
			}
		}
	}

	return out, nil
}

// AddExceptionNote attaches an investigation note to an exception case without changing its status.
func (s *Service) AddExceptionNote(caseID, noteText string) (models.ExceptionNote, error) {
	sess, err := s.security.RequireAnyPermission(security.PermAutomationMutate, security.PermAutomationOpsCenter, security.PermDataWrite)
	if err != nil {
		return models.ExceptionNote{}, err
	}
	trimmed := strings.TrimSpace(noteText)
	if trimmed == "" {
		return models.ExceptionNote{}, errors.New("note text cannot be empty")
	}
	var exists int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM exception_cases WHERE id = ?`, caseID).Scan(&exists); err != nil || exists == 0 {
		return models.ExceptionNote{}, fmt.Errorf("exception case %q not found", caseID)
	}
	nowStr := time.Now().UTC().Format("2006-01-02 15:04:05")
	note := models.ExceptionNote{
		NoteID:          newID("exnote"),
		ExceptionCaseID: caseID,
		UserID:          sess.UserID,
		NoteText:        trimmed,
		CreatedAt:       nowStr,
	}
	if _, err := s.db.Exec(
		`INSERT INTO exception_notes (note_id, exception_case_id, user_id, note_text, created_at)
		 VALUES (?, ?, ?, ?, ?)`,
		note.NoteID, note.ExceptionCaseID, note.UserID, note.NoteText, note.CreatedAt,
	); err != nil {
		return models.ExceptionNote{}, err
	}
	_ = s.audit.RecordTableAudit("exception_notes", note.NoteID, "INSERT", sess.UserID, nil, note, nil)
	return note, nil
}

// TransitionException enforces valid lifecycle transitions (terminal RESOLVED/IGNORED cannot reopen).
func (s *Service) TransitionException(caseID, newStatus, noteText string) (models.ExceptionCase, error) {
	sess, err := s.security.RequireAnyPermission(security.PermAutomationMutate, security.PermAutomationOpsCenter, security.PermDataWrite)
	if err != nil {
		return models.ExceptionCase{}, err
	}
	target := strings.ToUpper(strings.TrimSpace(newStatus))
	if target != "OPEN" && target != "IN_PROGRESS" && target != "RESOLVED" && target != "IGNORED" {
		return models.ExceptionCase{}, fmt.Errorf("invalid exception status %q", newStatus)
	}

	var curStatus, exType, entityID string
	if err := s.db.QueryRow(`SELECT status, exception_type, entity_id FROM exception_cases WHERE id = ?`, caseID).Scan(&curStatus, &exType, &entityID); err != nil {
		return models.ExceptionCase{}, fmt.Errorf("exception case %q not found: %w", caseID, err)
	}
	if (curStatus == "RESOLVED" || curStatus == "IGNORED") && (target == "OPEN" || target == "IN_PROGRESS") {
		return models.ExceptionCase{}, fmt.Errorf("cannot transition terminal exception from %s back to %s", curStatus, target)
	}

	nowStr := time.Now().UTC().Format("2006-01-02 15:04:05")
	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		if target == "RESOLVED" || target == "IGNORED" {
			if _, err := tx.Exec(
				`UPDATE exception_cases SET status = ?, resolved_by = ?, resolved_at = ?, updated_at = ? WHERE id = ?`,
				target, sess.UserID, nowStr, nowStr, caseID,
			); err != nil {
				return err
			}
			if _, err := tx.Exec(
				`INSERT INTO exception_resolution_log (resolution_id, exception_case_id, exception_type, entity_id, status, resolved_by, resolved_at, notes)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				newID("exres"), caseID, exType, entityID, target, sess.UserID, nowStr, strings.TrimSpace(noteText),
			); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(
				`UPDATE exception_cases
				 SET status = ?,
				     assigned_to = COALESCE(NULLIF(assigned_to, ''), ?),
				     assigned_at = COALESCE(assigned_at, ?),
				     lifecycle_generation = CASE WHEN status = 'IN_PROGRESS' AND ? = 'OPEN' THEN lifecycle_generation + 1 ELSE lifecycle_generation END,
				     updated_at = ?
				 WHERE id = ?`,
				target, sess.UserID, nowStr, target, nowStr, caseID,
			); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(
			`INSERT INTO exception_lifecycle_events (id, exception_case_id, event_type, user_id, details, created_at)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			newID("exev"), caseID, "TRANSITION_"+target, sess.UserID, fmt.Sprintf("%s -> %s", curStatus, target), nowStr,
		); err != nil {
			return err
		}
		if strings.TrimSpace(noteText) != "" {
			if _, err := tx.Exec(
				`INSERT INTO exception_notes (note_id, exception_case_id, user_id, note_text, created_at)
				 VALUES (?, ?, ?, ?, ?)`,
				newID("exnote"), caseID, sess.UserID, strings.TrimSpace(noteText), nowStr,
			); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return models.ExceptionCase{}, err
	}

	_ = s.audit.RecordTableAudit("exception_cases", caseID, "TRANSITION", sess.UserID, map[string]string{"status": curStatus}, map[string]string{"status": target}, nil)
	list, err := s.ListExceptions("all", "all")
	if err != nil {
		return models.ExceptionCase{}, err
	}
	for _, ex := range list {
		if ex.ID == caseID {
			return ex, nil
		}
	}
	return models.ExceptionCase{}, errors.New("updated exception not found")
}
