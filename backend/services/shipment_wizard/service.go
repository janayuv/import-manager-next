package shipment_wizard

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/janayuv/import-manager-next/backend/database/transactions"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/repositories"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/boe"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

type milestoneDef struct {
	Key        string
	Title      string
	StepNumber int
}

type activityDef struct {
	Code            string
	MilestoneKey    string
	Label           string
	IsInformational bool
}

var canonicalMilestones = []milestoneDef{
	{Key: models.WizardMilestoneReceivedInvoice, Title: "Received Invoice", StepNumber: 1},
	{Key: models.WizardMilestoneBLAWB, Title: "BL / AWB Details", StepNumber: 2},
	{Key: models.WizardMilestoneBOEFirstCopy, Title: "BOE First Copy", StepNumber: 3},
	{Key: models.WizardMilestoneBOEFinalCopy, Title: "BOE Final Copy & DO", StepNumber: 4},
	{Key: models.WizardMilestoneDeliveryWarehouse, Title: "Delivery / Warehouse", StepNumber: 5},
	{Key: models.WizardMilestoneExpenses, Title: "Expenses Entry", StepNumber: 6},
	{Key: models.WizardMilestoneFreeze, Title: "All Done — Freeze", StepNumber: 7},
}

var canonicalActivities = []activityDef{
	{Code: models.WizardActivitySupplierInvoice, MilestoneKey: models.WizardMilestoneReceivedInvoice, Label: "Supplier Invoice Header"},
	{Code: models.WizardActivityCommercialInvoiceLines, MilestoneKey: models.WizardMilestoneReceivedInvoice, Label: "Commercial Invoice Lines"},
	{Code: models.WizardActivitySupplierPayment, MilestoneKey: models.WizardMilestoneReceivedInvoice, Label: "Supplier Payment", IsInformational: true},
	{Code: models.WizardActivityBLAWBDetails, MilestoneKey: models.WizardMilestoneBLAWB, Label: "BL / AWB & Transit Details"},
	{Code: models.WizardActivityBOEFirstCopy, MilestoneKey: models.WizardMilestoneBOEFirstCopy, Label: "BOE First Copy Filing"},
	{Code: models.WizardActivityCustomsDutyPayment, MilestoneKey: models.WizardMilestoneBOEFirstCopy, Label: "Customs Duty Payment"},
	{Code: models.WizardActivityBOEFinalCopy, MilestoneKey: models.WizardMilestoneBOEFinalCopy, Label: "BOE Final Copy & Duty Calculation"},
	{Code: models.WizardActivityFreightLinerCharges, MilestoneKey: models.WizardMilestoneBOEFinalCopy, Label: "Freight & Liner Charges"},
	{Code: models.WizardActivityDeliveryOrder, MilestoneKey: models.WizardMilestoneBOEFinalCopy, Label: "Delivery Order (DO)"},
	{Code: models.WizardActivityCargoRoutingAndDelivery, MilestoneKey: models.WizardMilestoneDeliveryWarehouse, Label: "Cargo Routing & Delivery"},
	{Code: models.WizardActivityExpensesEntry, MilestoneKey: models.WizardMilestoneExpenses, Label: "Expenses Entry"},
	{Code: models.WizardActivityShipmentFreeze, MilestoneKey: models.WizardMilestoneFreeze, Label: "Freeze Shipment"},
}

var (
	validMilestones = buildMilestoneMap()
	validActivities = buildActivityMap()
	validStatuses   = map[string]bool{
		models.WizardStatusPending:    true,
		models.WizardStatusInProgress: true,
		models.WizardStatusCompleted:  true,
		models.WizardStatusOptional:   true,
		models.WizardStatusBlocked:    true,
	}
)

func buildMilestoneMap() map[string]milestoneDef {
	m := make(map[string]milestoneDef, len(canonicalMilestones))
	for _, ms := range canonicalMilestones {
		m[ms.Key] = ms
	}
	return m
}

func buildActivityMap() map[string]activityDef {
	m := make(map[string]activityDef, len(canonicalActivities))
	for _, a := range canonicalActivities {
		m[a.Code] = a
	}
	return m
}

// Service orchestrates the Shipment Clearance & Closure Wizard workflow, live canonical reconciliation,
// and resumable shipment queue queries.
type Service struct {
	db             *sql.DB
	shipRepo       *repositories.ShipmentRepository
	invRepo        *repositories.InvoiceRepository
	containerRepo  *repositories.ContainerRepository
	boeSvc         *boe.Service
	sec            *security.Service
	audit          *audit.Service
	attachmentsDir string
}

// NewService constructs a shipment_wizard Service bound to db and domain collaborators.
func NewService(db *sql.DB, sec *security.Service, auditSvc *audit.Service, attachmentsDir string) *Service {
	return &Service{
		db:             db,
		shipRepo:       repositories.NewShipmentRepository(db),
		invRepo:        repositories.NewInvoiceRepository(db),
		containerRepo:  repositories.NewContainerRepository(db),
		boeSvc:         boe.NewService(db, sec, auditSvc, attachmentsDir),
		sec:            sec,
		audit:          auditSvc,
		attachmentsDir: attachmentsDir,
	}
}

// SetDB rebinds the service and its repositories/collaborators to a new active database handle.
func (s *Service) SetDB(db *sql.DB) {
	s.db = db
	s.shipRepo = repositories.NewShipmentRepository(db)
	s.invRepo = repositories.NewInvoiceRepository(db)
	s.containerRepo = repositories.NewContainerRepository(db)
	if s.boeSvc != nil {
		s.boeSvc.SetDB(db)
	}
}

type workflowRow struct {
	ID                      string
	ShipmentID              string
	CurrentStepKey          string
	OverallStatus           string
	FreezeOverrideConfirmed bool
	FreezeOverrideReason    string
	LastSyncedAt            string
}

type persistedActivityRow struct {
	ID             string
	WorkflowID     string
	ShipmentID     string
	MilestoneKey   string
	ActivityCode   string
	Status         string
	IsStatusPinned bool
	BlockerReason  string
	Notes          string
	CompletedAt    string
	CompletedBy    string
	UpdatedAt      string
	UpdatedBy      string
}

type canonicalSnapshot struct {
	Shipment           models.Shipment
	Invoices           []models.WizardInvoiceRef
	Payments           []models.WizardPaymentRef
	SupplierPaid       float64
	BOE                *models.WizardBOERef
	BOEAttachments     []models.BOEAttachment
	Containers         []models.ShipmentContainer
	Expenses           []models.WizardExpenseRef
	TotalExpensesPaise int64
}

func nowTimestamp() string {
	return time.Now().UTC().Format("2006-01-02 15:04:05")
}

func (s *Service) requirePerm(perm string) (security.SessionInfo, error) {
	if s.sec == nil {
		return security.SessionInfo{}, errors.New("security service is not configured")
	}
	return s.sec.RequirePermission(perm)
}

// ListWizardShipments returns every active shipment with live-reconciled progress, milestone counts,
// and operational badges for the resumable Shipment Wizard queue.
func (s *Service) ListWizardShipments(filter models.ShipmentWizardListFilter) ([]models.ShipmentWizardSummary, error) {
	if _, err := s.requirePerm(security.PermDataRead); err != nil {
		return nil, err
	}

	var items []models.Shipment
	for p := 1; ; p++ {
		page, err := s.shipRepo.List(models.ShipmentPageRequest{
			SupplierID: filter.SupplierID,
			Page:       p,
			PageSize:   500,
			SortBy:     "invoiceDate",
			SortDir:    "DESC",
		})
		if err != nil {
			return nil, err
		}
		items = append(items, page.Items...)
		if len(items) >= page.TotalCount || len(page.Items) == 0 {
			break
		}
	}

	workflowsByShip, err := s.loadWorkflowMap()
	if err != nil {
		return nil, err
	}
	activitiesByShip, err := s.loadPersistedActivitiesByShipment()
	if err != nil {
		return nil, err
	}
	invoicesByShip, err := s.loadAllInvoiceRefsByShipment()
	if err != nil {
		return nil, err
	}

	searchLower := strings.ToLower(strings.TrimSpace(filter.Search))
	statusFilter := normalizeQueueStatusFilter(filter.Status)
	stepFilter := strings.ToLower(strings.TrimSpace(filter.StepKey))

	out := make([]models.ShipmentWizardSummary, 0, len(items))
	for _, sh := range items {
		wf := workflowsByShip[sh.ID]
		currentStep := wf.CurrentStepKey
		if currentStep == "" {
			currentStep = models.WizardMilestoneReceivedInvoice
		}
		if stepFilter != "" && strings.ToLower(currentStep) != stepFilter {
			continue
		}

		snap, err := s.loadCanonicalSnapshot(sh, invoicesByShip[sh.ID])
		if err != nil {
			return nil, err
		}

		reconciled := reconcileActivities(sh, wf.ID, activitiesByShip[sh.ID], snap)
		milestones := buildMilestones(reconciled)
		readiness := buildFreezeReadiness(sh, reconciled)
		overallStatus := computeOverallStatus(sh, readiness)
		completedCount, optionalCount, blockedCount, pendingCount, inProgressCount, totalTracked, completionPct := summarizeTrackedCounts(reconciled)
		completedMilestones := countCompletedMilestones(milestones)

		inWarehouse := strings.EqualFold(sh.Status, "in-warehouse")
		if !inWarehouse {
			for _, c := range snap.Containers {
				if strings.EqualFold(c.DeliveryStatus, "IN_WAREHOUSE") {
					inWarehouse = true
					break
				}
			}
		}

		var beNumber, boeStage string
		if snap.BOE != nil {
			beNumber = snap.BOE.BENumber
			boeStage = snap.BOE.BOEStage
		}

		summary := models.ShipmentWizardSummary{
			ShipmentID:               sh.ID,
			WorkflowID:               wf.ID,
			SupplierID:               sh.SupplierID,
			SupplierName:             sh.SupplierName,
			InvoiceNumber:            sh.InvoiceNumber,
			InvoiceDate:              sh.InvoiceDate,
			InvoiceValue:             sh.InvoiceValue,
			InvoiceCurrency:          sh.InvoiceCurrency,
			ShipmentStatus:           sh.Status,
			CurrentStepKey:           currentStep,
			OverallStatus:            overallStatus,
			CompletedCount:           completedCount,
			OptionalCount:            optionalCount,
			BlockedCount:             blockedCount,
			PendingCount:             pendingCount,
			InProgressCount:          inProgressCount,
			TotalTrackedCount:        totalTracked,
			CompletionPercent:        completionPct,
			CompletedMilestones:      completedMilestones,
			TotalMilestones:          len(canonicalMilestones),
			BENumber:                 beNumber,
			BOEStage:                 boeStage,
			DOStatus:                 sh.DOStatus,
			FreightLinerChargeStatus: sh.FreightLinerChargeStatus,
			InWarehouse:              inWarehouse,
			IsFrozen:                 sh.IsFrozen,
			LastSyncedAt:             wf.LastSyncedAt,
		}

		if searchLower != "" && !matchesWizardSearch(summary, sh, searchLower) {
			continue
		}
		if !matchesQueueFilter(summary, reconciled, statusFilter) {
			continue
		}
		out = append(out, summary)
	}
	return out, nil
}

// GetWizardState lazily provisions the shipment's workflow & 12 activity rows (if missing),
// hydrates canonical ERP domain records, reconciles derived status with pinned overrides,
// and returns the full ShipmentWizardState.
func (s *Service) GetWizardState(shipmentID string) (models.ShipmentWizardState, error) {
	sess, err := s.requirePerm(security.PermDataRead)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	sh, err := s.shipRepo.GetByID(strings.TrimSpace(shipmentID))
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	var wf workflowRow
	var persisted map[string]persistedActivityRow
	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		var provErr error
		wf, persisted, provErr = s.ensureWorkflowTx(tx, sh.ID, sess.UserID)
		return provErr
	})
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	invRefs, err := s.loadShipmentInvoiceRefs(sh.ID)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}
	snap, err := s.loadCanonicalSnapshot(sh, invRefs)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	reconciled := reconcileActivities(sh, wf.ID, persisted, snap)
	milestones := buildMilestones(reconciled)
	readiness := buildFreezeReadiness(sh, reconciled)
	overallStatus := computeOverallStatus(sh, readiness)
	_, _, _, _, _, _, completionPct := summarizeTrackedCounts(reconciled)

	syncTime := nowTimestamp()
	if err := transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		for i := range reconciled {
			act := &reconciled[i]
			prev, ok := persisted[act.ActivityCode]
			if !ok {
				continue
			}
			needsUpdate := prev.Status != act.Status || prev.IsStatusPinned != act.IsStatusPinned || prev.BlockerReason != act.BlockerReason
			if !needsUpdate {
				continue
			}
			pinnedVal := 0
			if act.IsStatusPinned {
				pinnedVal = 1
			}
			var compAt, compBy any
			if act.Status == models.WizardStatusCompleted {
				if strings.TrimSpace(act.CompletedAt) != "" {
					compAt = act.CompletedAt
				} else {
					act.CompletedAt = syncTime
					compAt = syncTime
				}
				if strings.TrimSpace(act.CompletedBy) != "" {
					compBy = act.CompletedBy
				}
			} else {
				act.CompletedAt = ""
				act.CompletedBy = ""
			}
			act.UpdatedAt = syncTime
			if _, uErr := tx.Exec(`
				UPDATE shipment_clearance_activities
				SET status = ?, is_status_pinned = ?, blocker_reason = ?,
				    completed_at = ?, completed_by = ?, updated_at = ?
				WHERE id = ? AND deleted_at IS NULL`,
				act.Status, pinnedVal, nullIfBlank(act.BlockerReason),
				compAt, compBy, syncTime, prev.ID,
			); uErr != nil {
				return fmt.Errorf("sync reconciled activity %s: %w", act.ActivityCode, uErr)
			}
		}

		if wf.OverallStatus != overallStatus || wf.LastSyncedAt == "" {
			if _, wErr := tx.Exec(`
				UPDATE shipment_clearance_workflows
				SET overall_status = ?, last_synced_at = ?, updated_at = ?
				WHERE id = ? AND deleted_at IS NULL`,
				overallStatus, syncTime, syncTime, wf.ID,
			); wErr != nil {
				return fmt.Errorf("sync workflow status: %w", wErr)
			}
			wf.OverallStatus = overallStatus
			wf.LastSyncedAt = syncTime
		}
		return nil
	}); err != nil {
		return models.ShipmentWizardState{}, err
	}

	supplierPending := math.Max(0, sh.InvoiceValue-snap.SupplierPaid)
	supplierPending = math.Round(supplierPending*100) / 100

	return models.ShipmentWizardState{
		WorkflowID:              wf.ID,
		Shipment:                sh,
		CurrentStepKey:          wf.CurrentStepKey,
		OverallStatus:           wf.OverallStatus,
		FreezeOverrideConfirmed: wf.FreezeOverrideConfirmed,
		FreezeOverrideReason:    wf.FreezeOverrideReason,
		LastSyncedAt:            wf.LastSyncedAt,
		CompletionPercent:       completionPct,
		Milestones:              milestones,
		Activities:              reconciled,
		Invoices:                snap.Invoices,
		Payments:                snap.Payments,
		SupplierPaymentPaid:     snap.SupplierPaid,
		SupplierPaymentPending:  supplierPending,
		BOE:                     snap.BOE,
		BOEAttachments:          snap.BOEAttachments,
		Containers:              snap.Containers,
		Expenses:                snap.Expenses,
		TotalExpensesPaise:      snap.TotalExpensesPaise,
		FreezeReadiness:         readiness,
	}, nil
}

// SetActiveStep persists the focused milestone key so the user can resume on that exact step across restarts.
func (s *Service) SetActiveStep(shipmentID, stepKey string) error {
	sess, err := s.requirePerm(security.PermDataWrite)
	if err != nil {
		return err
	}

	cleanID := strings.TrimSpace(shipmentID)
	normStep := strings.ToLower(strings.TrimSpace(stepKey))
	if _, ok := validMilestones[normStep]; !ok {
		return fmt.Errorf("invalid wizard stepKey %q", stepKey)
	}

	sh, err := s.shipRepo.GetByID(cleanID)
	if err != nil {
		return err
	}

	var wfID, prevStep string
	now := nowTimestamp()
	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		wf, _, provErr := s.ensureWorkflowTx(tx, sh.ID, sess.UserID)
		if provErr != nil {
			return provErr
		}
		wfID = wf.ID
		prevStep = wf.CurrentStepKey

		if _, uErr := tx.Exec(`
			UPDATE shipment_clearance_workflows
			SET current_step_key = ?, updated_by = ?, updated_at = ?
			WHERE id = ? AND deleted_at IS NULL`,
			normStep, sess.UserID, now, wf.ID,
		); uErr != nil {
			return fmt.Errorf("update active step: %w", uErr)
		}

		if s.audit != nil {
			if aErr := s.audit.RecordTableAuditTx(
				tx,
				"shipment_clearance_workflows",
				wf.ID,
				"UPDATE",
				sess.UserID,
				map[string]any{"shipmentId": sh.ID, "currentStepKey": prevStep},
				map[string]any{"shipmentId": sh.ID, "currentStepKey": normStep},
				nil,
			); aErr != nil {
				return aErr
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "shipment_wizard.set_active_step", "shipment_clearance_workflow", wfID, "SUCCESS", "INFO", map[string]any{
			"shipmentId":  sh.ID,
			"previousKey": prevStep,
			"stepKey":     normStep,
		})
	}
	return nil
}

// SetActivityStatus pins an independent activity to OPTIONAL, BLOCKED (with reason), or COMPLETED,
// or unpins it back to live canonical derivation. Rejects edits when the shipment is frozen.
func (s *Service) SetActivityStatus(req models.SetWizardActivityStatusRequest) (models.ShipmentWizardState, error) {
	sess, err := s.requirePerm(security.PermDataWrite)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	cleanShipID := strings.TrimSpace(req.ShipmentID)
	normCode := strings.ToUpper(strings.TrimSpace(req.ActivityCode))
	if _, ok := validActivities[normCode]; !ok {
		return models.ShipmentWizardState{}, fmt.Errorf("invalid activityCode %q", req.ActivityCode)
	}

	normStatus := strings.ToUpper(strings.TrimSpace(req.Status))
	if req.Unpin && normStatus == "" {
		normStatus = models.WizardStatusPending
	}
	if !validStatuses[normStatus] {
		return models.ShipmentWizardState{}, fmt.Errorf("invalid activity status %q", req.Status)
	}

	sh, err := s.shipRepo.GetByID(cleanShipID)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}
	if sh.IsFrozen {
		return models.ShipmentWizardState{}, fmt.Errorf("shipment %s is frozen and cannot be modified", sh.ID)
	}

	if normCode == models.WizardActivityShipmentFreeze && !req.Unpin &&
		(normStatus == models.WizardStatusCompleted || normStatus == models.WizardStatusOptional) {
		return models.ShipmentWizardState{}, errors.New("shipment freeze state must be changed via FreezeShipment")
	}

	blockerReason := strings.TrimSpace(req.BlockerReason)
	notes := strings.TrimSpace(req.Notes)
	if !req.Unpin && normStatus == models.WizardStatusBlocked && blockerReason == "" {
		return models.ShipmentWizardState{}, errors.New("blockerReason is required when marking an activity BLOCKED")
	}

	var actID string
	now := nowTimestamp()
	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		_, persisted, provErr := s.ensureWorkflowTx(tx, sh.ID, sess.UserID)
		if provErr != nil {
			return provErr
		}
		before := persisted[normCode]
		actID = before.ID

		isPinned := 0
		var compAt, compBy any
		storedReason := ""
		if !req.Unpin && (normStatus == models.WizardStatusOptional || normStatus == models.WizardStatusBlocked || normStatus == models.WizardStatusCompleted) {
			isPinned = 1
			if normStatus == models.WizardStatusBlocked {
				storedReason = blockerReason
			}
			if normStatus == models.WizardStatusCompleted {
				compAt = now
				compBy = sess.UserID
			}
		}

		if _, uErr := tx.Exec(`
			UPDATE shipment_clearance_activities
			SET status = ?, is_status_pinned = ?, blocker_reason = ?, notes = ?,
			    completed_at = ?, completed_by = ?, updated_at = ?, updated_by = ?
			WHERE id = ? AND deleted_at IS NULL`,
			normStatus, isPinned, nullIfBlank(storedReason), nullIfBlank(notes),
			compAt, compBy, now, sess.UserID, before.ID,
		); uErr != nil {
			return fmt.Errorf("update activity %s: %w", normCode, uErr)
		}

		if s.audit != nil {
			afterObj := map[string]any{
				"shipmentId":     sh.ID,
				"activityCode":   normCode,
				"status":         normStatus,
				"isStatusPinned": isPinned == 1,
				"blockerReason":  storedReason,
				"notes":          notes,
			}
			if aErr := s.audit.RecordTableAuditTx(tx, "shipment_clearance_activities", before.ID, "UPDATE", sess.UserID, before, afterObj, nil); aErr != nil {
				return aErr
			}
		}
		return nil
	})
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "shipment_wizard.set_activity_status", "shipment_clearance_activity", actID, "SUCCESS", "INFO", map[string]any{
			"shipmentId":    sh.ID,
			"activityCode":  normCode,
			"status":        normStatus,
			"unpin":         req.Unpin,
			"blockerReason": blockerReason,
		})
	}

	return s.GetWizardState(sh.ID)
}

func (s *Service) ensureWorkflowTx(tx *sql.Tx, shipmentID, userID string) (workflowRow, map[string]persistedActivityRow, error) {
	now := nowTimestamp()
	var wf workflowRow
	var deletedAt sql.NullString
	var overrideInt int
	var reason, createdAt sql.NullString
	err := tx.QueryRow(`
		SELECT id, shipment_id, current_step_key, overall_status,
		       freeze_override_confirmed, COALESCE(freeze_override_reason, ''),
		       COALESCE(last_synced_at, ''), deleted_at, created_at
		FROM shipment_clearance_workflows
		WHERE shipment_id = ?
		LIMIT 1`, shipmentID).Scan(
		&wf.ID, &wf.ShipmentID, &wf.CurrentStepKey, &wf.OverallStatus,
		&overrideInt, &reason, &wf.LastSyncedAt, &deletedAt, &createdAt,
	)
	wf.FreezeOverrideConfirmed = overrideInt == 1
	wf.FreezeOverrideReason = reason.String

	if errors.Is(err, sql.ErrNoRows) {
		wf = workflowRow{
			ID:             "SCW-" + strings.ToUpper(uuid.NewString()[:8]),
			ShipmentID:     shipmentID,
			CurrentStepKey: models.WizardMilestoneReceivedInvoice,
			OverallStatus:  models.WizardOverallInProgress,
			LastSyncedAt:   now,
		}
		if _, iErr := tx.Exec(`
			INSERT INTO shipment_clearance_workflows (
				id, shipment_id, current_step_key, overall_status,
				freeze_override_confirmed, last_synced_at, created_by, updated_by, created_at, updated_at
			) VALUES (?, ?, ?, ?, 0, ?, ?, ?, ?, ?)`,
			wf.ID, wf.ShipmentID, wf.CurrentStepKey, wf.OverallStatus,
			now, nullIfBlank(userID), nullIfBlank(userID), now, now,
		); iErr != nil {
			return workflowRow{}, nil, fmt.Errorf("create workflow for shipment %s: %w", shipmentID, iErr)
		}
	} else if err != nil {
		return workflowRow{}, nil, fmt.Errorf("lookup workflow for shipment %s: %w", shipmentID, err)
	} else if deletedAt.Valid && strings.TrimSpace(deletedAt.String) != "" {
		if _, rErr := tx.Exec(`
			UPDATE shipment_clearance_workflows
			SET deleted_at = NULL, deleted_by = NULL, updated_by = ?, updated_at = ?
			WHERE id = ?`, nullIfBlank(userID), now, wf.ID); rErr != nil {
			return workflowRow{}, nil, fmt.Errorf("restore workflow %s: %w", wf.ID, rErr)
		}
	}

	persisted, err := loadWorkflowActivitiesTx(tx, wf.ID)
	if err != nil {
		return workflowRow{}, nil, err
	}

	for _, def := range canonicalActivities {
		if _, exists := persisted[def.Code]; exists {
			continue
		}
		actID := "SCA-" + strings.ToUpper(uuid.NewString()[:8])
		if _, iErr := tx.Exec(`
			INSERT INTO shipment_clearance_activities (
				id, workflow_id, shipment_id, milestone_key, activity_code,
				status, is_status_pinned, updated_at, updated_by
			) VALUES (?, ?, ?, ?, ?, ?, 0, ?, ?)`,
			actID, wf.ID, shipmentID, def.MilestoneKey, def.Code,
			models.WizardStatusPending, now, nullIfBlank(userID),
		); iErr != nil {
			return workflowRow{}, nil, fmt.Errorf("provision activity %s: %w", def.Code, iErr)
		}
		persisted[def.Code] = persistedActivityRow{
			ID:           actID,
			WorkflowID:   wf.ID,
			ShipmentID:   shipmentID,
			MilestoneKey: def.MilestoneKey,
			ActivityCode: def.Code,
			Status:       models.WizardStatusPending,
			UpdatedAt:    now,
			UpdatedBy:    userID,
		}
	}

	return wf, persisted, nil
}

func loadWorkflowActivitiesTx(tx *sql.Tx, workflowID string) (map[string]persistedActivityRow, error) {
	rows, err := tx.Query(`
		SELECT id, workflow_id, shipment_id, milestone_key, activity_code,
		       status, is_status_pinned, COALESCE(blocker_reason, ''), COALESCE(notes, ''),
		       COALESCE(completed_at, ''), COALESCE(completed_by, ''),
		       COALESCE(updated_at, ''), COALESCE(updated_by, '')
		FROM shipment_clearance_activities
		WHERE workflow_id = ? AND deleted_at IS NULL`, workflowID)
	if err != nil {
		return nil, fmt.Errorf("query workflow activities: %w", err)
	}
	defer rows.Close()

	out := make(map[string]persistedActivityRow, len(canonicalActivities))
	for rows.Next() {
		var r persistedActivityRow
		var pinned int
		if err := rows.Scan(
			&r.ID, &r.WorkflowID, &r.ShipmentID, &r.MilestoneKey, &r.ActivityCode,
			&r.Status, &pinned, &r.BlockerReason, &r.Notes,
			&r.CompletedAt, &r.CompletedBy, &r.UpdatedAt, &r.UpdatedBy,
		); err != nil {
			return nil, err
		}
		r.IsStatusPinned = pinned == 1
		out[r.ActivityCode] = r
	}
	return out, rows.Err()
}

func (s *Service) loadWorkflowMap() (map[string]workflowRow, error) {
	rows, err := s.db.Query(`
		SELECT id, shipment_id, current_step_key, overall_status,
		       freeze_override_confirmed, COALESCE(freeze_override_reason, ''),
		       COALESCE(last_synced_at, '')
		FROM shipment_clearance_workflows
		WHERE deleted_at IS NULL`)
	if err != nil {
		return nil, fmt.Errorf("query workflows: %w", err)
	}
	defer rows.Close()

	out := make(map[string]workflowRow)
	for rows.Next() {
		var wf workflowRow
		var ov int
		if err := rows.Scan(
			&wf.ID, &wf.ShipmentID, &wf.CurrentStepKey, &wf.OverallStatus,
			&ov, &wf.FreezeOverrideReason, &wf.LastSyncedAt,
		); err != nil {
			return nil, err
		}
		wf.FreezeOverrideConfirmed = ov == 1
		out[wf.ShipmentID] = wf
	}
	return out, rows.Err()
}

func (s *Service) loadPersistedActivitiesByShipment() (map[string]map[string]persistedActivityRow, error) {
	rows, err := s.db.Query(`
		SELECT id, workflow_id, shipment_id, milestone_key, activity_code,
		       status, is_status_pinned, COALESCE(blocker_reason, ''), COALESCE(notes, ''),
		       COALESCE(completed_at, ''), COALESCE(completed_by, ''),
		       COALESCE(updated_at, ''), COALESCE(updated_by, '')
		FROM shipment_clearance_activities
		WHERE deleted_at IS NULL`)
	if err != nil {
		return nil, fmt.Errorf("query activities: %w", err)
	}
	defer rows.Close()

	out := make(map[string]map[string]persistedActivityRow)
	for rows.Next() {
		var r persistedActivityRow
		var pinned int
		if err := rows.Scan(
			&r.ID, &r.WorkflowID, &r.ShipmentID, &r.MilestoneKey, &r.ActivityCode,
			&r.Status, &pinned, &r.BlockerReason, &r.Notes,
			&r.CompletedAt, &r.CompletedBy, &r.UpdatedAt, &r.UpdatedBy,
		); err != nil {
			return nil, err
		}
		r.IsStatusPinned = pinned == 1
		if out[r.ShipmentID] == nil {
			out[r.ShipmentID] = make(map[string]persistedActivityRow, len(canonicalActivities))
		}
		out[r.ShipmentID][r.ActivityCode] = r
	}
	return out, rows.Err()
}

func (s *Service) loadShipmentInvoiceRefs(shipmentID string) ([]models.WizardInvoiceRef, error) {
	summaries, err := s.invRepo.ListByShipment(shipmentID)
	if err != nil {
		return nil, err
	}
	poMap, err := s.loadInvoicePOIDs(shipmentID)
	if err != nil {
		return nil, err
	}
	return toWizardInvoiceRefs(summaries, poMap), nil
}

func (s *Service) loadAllInvoiceRefsByShipment() (map[string][]models.WizardInvoiceRef, error) {
	all, err := s.invRepo.ListAll("", "")
	if err != nil {
		return nil, err
	}
	poMap, err := s.loadInvoicePOIDs("")
	if err != nil {
		return nil, err
	}
	grouped := make(map[string][]models.InvoiceSummary)
	for _, sum := range all {
		grouped[sum.ShipmentID] = append(grouped[sum.ShipmentID], sum)
	}
	out := make(map[string][]models.WizardInvoiceRef, len(grouped))
	for shipID, list := range grouped {
		out[shipID] = toWizardInvoiceRefs(list, poMap)
	}
	return out, nil
}

func (s *Service) loadInvoicePOIDs(shipmentID string) (map[string]string, error) {
	query := `SELECT id, COALESCE(po_id, '') FROM invoices WHERE deleted_at IS NULL`
	var args []any
	if strings.TrimSpace(shipmentID) != "" {
		query += ` AND shipment_id = ?`
		args = append(args, strings.TrimSpace(shipmentID))
	}
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("query invoice po links: %w", err)
	}
	defer rows.Close()

	out := make(map[string]string)
	for rows.Next() {
		var id, poID string
		if err := rows.Scan(&id, &poID); err != nil {
			return nil, err
		}
		if poID != "" {
			out[id] = poID
		}
	}
	return out, rows.Err()
}

func toWizardInvoiceRefs(summaries []models.InvoiceSummary, poMap map[string]string) []models.WizardInvoiceRef {
	out := make([]models.WizardInvoiceRef, 0, len(summaries))
	for _, inv := range summaries {
		out = append(out, models.WizardInvoiceRef{
			ID:                   inv.ID,
			ShipmentID:           inv.ShipmentID,
			Status:               inv.Status,
			LineCount:            inv.LineCount,
			ComputedTotal:        inv.ComputedTotal,
			LineTotalDecimals:    inv.LineTotalDecimals,
			InvoiceTotalDecimals: inv.InvoiceTotalDecimals,
			POID:                 poMap[inv.ID],
		})
	}
	return out
}

func (s *Service) loadCanonicalSnapshot(sh models.Shipment, invRefs []models.WizardInvoiceRef) (canonicalSnapshot, error) {
	if invRefs == nil {
		invRefs = []models.WizardInvoiceRef{}
	}
	snap := canonicalSnapshot{
		Shipment: sh,
		Invoices: invRefs,
	}

	payments, paidTotal, err := s.loadShipmentPayments(sh.ID)
	if err != nil {
		return canonicalSnapshot{}, err
	}
	snap.Payments = payments
	snap.SupplierPaid = paidTotal

	boeRef, calcID, err := s.loadShipmentBOE(sh)
	if err != nil {
		return canonicalSnapshot{}, err
	}
	snap.BOE = boeRef

	boeID := sh.BOEID
	if boeRef != nil && boeRef.BOEID != "" {
		boeID = boeRef.BOEID
	}
	attachments, err := s.loadShipmentBOEAttachments(boeID, calcID)
	if err != nil {
		return canonicalSnapshot{}, err
	}
	snap.BOEAttachments = attachments

	containers, err := s.containerRepo.ListByShipment(sh.ID)
	if err != nil {
		return canonicalSnapshot{}, err
	}
	if containers == nil {
		containers = []models.ShipmentContainer{}
	}
	snap.Containers = containers

	expenses, totalPaise, err := s.loadShipmentExpenses(sh.ID)
	if err != nil {
		return canonicalSnapshot{}, err
	}
	snap.Expenses = expenses
	snap.TotalExpensesPaise = totalPaise

	return snap, nil
}

func (s *Service) loadShipmentPayments(shipmentID string) ([]models.WizardPaymentRef, float64, error) {
	rows, err := s.db.Query(`
		SELECT pa.id, pa.payment_id, p.voucher_number, p.payment_date, p.payment_type,
		       p.payment_mode, p.currency, COALESCE(p.reference_number, ''), p.status,
		       COALESCE(pa.po_id, ''), COALESCE(po.po_number, ''),
		       COALESCE(pa.invoice_id, ''), COALESCE(pa.shipment_id, ''),
		       pa.gross_amount, pa.advance_adjusted, pa.deductions, pa.net_paid_amount
		FROM payment_allocations pa
		JOIN payments p ON p.id = pa.payment_id
		LEFT JOIN purchase_orders po ON po.id = pa.po_id AND po.deleted_at IS NULL
		WHERE p.deleted_at IS NULL
		  AND UPPER(COALESCE(p.status, '')) != 'CANCELLED'
		  AND (
		      pa.shipment_id = ?
		      OR pa.invoice_id IN (
		          SELECT id FROM invoices WHERE shipment_id = ? AND deleted_at IS NULL
		      )
		  )
		ORDER BY p.payment_date DESC, p.voucher_number DESC, pa.id ASC`,
		shipmentID, shipmentID,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("query payment allocations for shipment %s: %w", shipmentID, err)
	}
	defer rows.Close()

	out := make([]models.WizardPaymentRef, 0)
	var processedTotal float64
	for rows.Next() {
		var p models.WizardPaymentRef
		if err := rows.Scan(
			&p.AllocationID, &p.PaymentID, &p.VoucherNumber, &p.PaymentDate, &p.PaymentType,
			&p.PaymentMode, &p.Currency, &p.ReferenceNumber, &p.PaymentStatus,
			&p.POID, &p.PONumber, &p.InvoiceID, &p.ShipmentID,
			&p.GrossAmount, &p.AdvanceAdjusted, &p.Deductions, &p.NetPaidAmount,
		); err != nil {
			return nil, 0, err
		}
		if strings.EqualFold(strings.TrimSpace(p.PaymentStatus), "PROCESSED") {
			processedTotal += p.GrossAmount
		}
		out = append(out, p)
	}
	return out, math.Round(processedTotal*100) / 100, rows.Err()
}

func (s *Service) loadShipmentBOE(sh models.Shipment) (*models.WizardBOERef, string, error) {
	var calcID, calcBOEID, calcStatus, formJSON, resJSON string
	err := s.db.QueryRow(`
		SELECT id, COALESCE(boe_id, ''), status, form_values_json, calculation_result_json
		FROM boe_calculations
		WHERE shipment_id = ? AND deleted_at IS NULL
		ORDER BY created_at DESC, id DESC
		LIMIT 1`, sh.ID).Scan(&calcID, &calcBOEID, &calcStatus, &formJSON, &resJSON)
	hasCalc := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, "", fmt.Errorf("query boe_calculations for shipment %s: %w", sh.ID, err)
	}

	targetBOEID := strings.TrimSpace(sh.BOEID)
	if targetBOEID == "" {
		targetBOEID = strings.TrimSpace(calcBOEID)
	}

	if targetBOEID == "" && !hasCalc {
		return nil, "", nil
	}

	ref := &models.WizardBOERef{
		BOEID:             targetBOEID,
		CalculationID:     calcID,
		CalculationStatus: calcStatus,
		HasCalculation:    hasCalc,
	}

	if hasCalc {
		var params models.BOECalcParams
		if json.Unmarshal([]byte(formJSON), &params) == nil {
			ref.ExchangeRate = params.ExchangeRate
			ref.FreightCost = params.FreightCost
			ref.EXWCost = params.EXWCost
			ref.Interest = params.Interest
		}
		var result models.BOECalculationResult
		if json.Unmarshal([]byte(resJSON), &result) == nil {
			ref.AssessableTotal = result.TotalAssessableValue
			ref.CustomsDutyTotal = result.CustomsDutyTotal
			ref.CashCustomsDutyTotal = result.CashCustomsDutyTotal
		}
	}

	if targetBOEID != "" {
		err = s.db.QueryRow(`
			SELECT id, be_number, be_date, location, total_assessment_value, duty_amount,
			       COALESCE(payment_date, ''), COALESCE(duty_paid, 0), COALESCE(challan_number, ''),
			       COALESCE(ref_id, ''), COALESCE(transaction_id, ''),
			       COALESCE(boe_stage, 'FIRST_COPY'), COALESCE(first_copy_date, ''),
			       COALESCE(final_copy_date, ''), COALESCE(ooc_date, '')
			FROM boe_details
			WHERE id = ? AND deleted_at IS NULL`, targetBOEID).Scan(
			&ref.BOEID, &ref.BENumber, &ref.BEDate, &ref.Location,
			&ref.TotalAssessmentValue, &ref.DutyAmount,
			&ref.PaymentDate, &ref.DutyPaid, &ref.ChallanNumber,
			&ref.RefID, &ref.TransactionID,
			&ref.BOEStage, &ref.FirstCopyDate, &ref.FinalCopyDate, &ref.OOCDate,
		)
		if errors.Is(err, sql.ErrNoRows) {
			ref.BOEID = ""
			if !hasCalc {
				return nil, "", nil
			}
		} else if err != nil {
			return nil, "", fmt.Errorf("query boe_details %s: %w", targetBOEID, err)
		}
	}

	return ref, calcID, nil
}

func (s *Service) loadShipmentBOEAttachments(boeID, calcID string) ([]models.BOEAttachment, error) {
	seen := make(map[string]bool)
	out := make([]models.BOEAttachment, 0)

	if strings.TrimSpace(boeID) != "" && s.boeSvc != nil {
		list, err := s.boeSvc.ListAttachmentsByBOE(boeID)
		if err != nil {
			return nil, err
		}
		for _, a := range list {
			if !seen[a.ID] {
				seen[a.ID] = true
				out = append(out, a)
			}
		}
	}
	if strings.TrimSpace(calcID) != "" && s.boeSvc != nil {
		list, err := s.boeSvc.ListAttachments(calcID)
		if err != nil {
			return nil, err
		}
		for _, a := range list {
			if !seen[a.ID] {
				seen[a.ID] = true
				out = append(out, a)
			}
		}
	}

	// Fallback direct scan if boeSvc wasn't matched or for extra safety on nullable columns
	if len(out) == 0 && (strings.TrimSpace(boeID) != "" || strings.TrimSpace(calcID) != "") {
		rows, err := s.db.Query(`
			SELECT id, COALESCE(boe_calculation_id, ''), COALESCE(boe_id, ''),
			       COALESCE(doc_category, 'OTHER'), file_name, file_path, uploaded_at
			FROM boe_attachments
			WHERE (? != '' AND boe_id = ?)
			   OR (? != '' AND boe_calculation_id = ?)
			ORDER BY uploaded_at DESC, id DESC`,
			strings.TrimSpace(boeID), strings.TrimSpace(boeID),
			strings.TrimSpace(calcID), strings.TrimSpace(calcID),
		)
		if err != nil {
			return nil, fmt.Errorf("query boe_attachments: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var a models.BOEAttachment
			if err := rows.Scan(&a.ID, &a.BOECalculationID, &a.BOEID, &a.DocCategory, &a.FileName, &a.FilePath, &a.UploadedAt); err != nil {
				return nil, err
			}
			if !seen[a.ID] {
				seen[a.ID] = true
				out = append(out, a)
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	return out, nil
}

func (s *Service) loadShipmentExpenses(shipmentID string) ([]models.WizardExpenseRef, int64, error) {
	rows, err := s.db.Query(`
		SELECT ei.id, ei.shipment_id, ei.service_provider_id, COALESCE(sp.name, ''),
		       ei.invoice_no, ei.invoice_date, COALESCE(ei.currency, 'INR'),
		       COALESCE(ei.is_paid_by_clearing_agent, 0),
		       COALESCE(cha.name, ''), COALESCE(ei.cha_reimburse_invoice_no, ''),
		       CASE
		           WHEN COALESCE(ei.total_amount_paise, 0) > 0 THEN ei.total_amount_paise
		           ELSE CAST(ROUND(COALESCE(ei.total_amount, 0) * 100) AS INTEGER)
		       END AS total_paise,
		       CASE
		           WHEN COALESCE(ei.net_amount_paise, 0) > 0 THEN ei.net_amount_paise
		           WHEN COALESCE(ei.total_amount_paise, 0) > 0 THEN ei.total_amount_paise
		           ELSE CAST(ROUND(COALESCE(ei.total_amount, 0) * 100) AS INTEGER)
		       END AS net_paise,
		       COALESCE((
		           SELECT COUNT(*)
		           FROM expenses e
		           WHERE e.expense_invoice_id = ei.id AND e.deleted_at IS NULL
		       ), 0),
		       COALESCE(ei.remarks, '')
		FROM expense_invoices ei
		LEFT JOIN service_providers sp ON sp.id = ei.service_provider_id
		LEFT JOIN service_providers cha ON cha.id = ei.clearing_agent_id
		WHERE ei.shipment_id = ? AND ei.deleted_at IS NULL
		ORDER BY ei.invoice_date DESC, ei.id DESC`, shipmentID)
	if err != nil {
		return nil, 0, fmt.Errorf("query expense_invoices for shipment %s: %w", shipmentID, err)
	}
	defer rows.Close()

	out := make([]models.WizardExpenseRef, 0)
	var totalPaise int64
	for rows.Next() {
		var r models.WizardExpenseRef
		var isPaidByCA int
		if err := rows.Scan(
			&r.ID, &r.ShipmentID, &r.ServiceProviderID, &r.ServiceProviderName,
			&r.InvoiceNo, &r.InvoiceDate, &r.Currency,
			&isPaidByCA, &r.ClearingAgentName, &r.CHAReimburseInvoiceNo,
			&r.TotalAmountPaise, &r.NetAmountPaise, &r.LineCount, &r.Remarks,
		); err != nil {
			return nil, 0, err
		}
		r.IsPaidByClearingAgent = isPaidByCA == 1
		r.TotalAmountINR = float64(r.TotalAmountPaise) / 100.0
		r.NetAmountINR = float64(r.NetAmountPaise) / 100.0
		totalPaise += r.TotalAmountPaise
		out = append(out, r)
	}
	return out, totalPaise, rows.Err()
}

func reconcileActivities(
	sh models.Shipment,
	workflowID string,
	persisted map[string]persistedActivityRow,
	snap canonicalSnapshot,
) []models.WizardActivityState {
	out := make([]models.WizardActivityState, 0, len(canonicalActivities))
	for _, def := range canonicalActivities {
		derived := deriveActivityStatus(def.Code, sh, snap)
		prev := persisted[def.Code]

		finalStatus := derived
		isPinned := prev.IsStatusPinned
		blockerReason := ""

		if derived == models.WizardStatusCompleted {
			finalStatus = models.WizardStatusCompleted
			isPinned = false
		} else if isPinned {
			switch prev.Status {
			case models.WizardStatusOptional, models.WizardStatusBlocked, models.WizardStatusCompleted:
				finalStatus = prev.Status
				if finalStatus == models.WizardStatusBlocked {
					blockerReason = prev.BlockerReason
				}
			default:
				isPinned = false
			}
		}

		out = append(out, models.WizardActivityState{
			ID:              prev.ID,
			WorkflowID:      workflowID,
			ShipmentID:      sh.ID,
			MilestoneKey:    def.MilestoneKey,
			ActivityCode:    def.Code,
			Label:           def.Label,
			Status:          finalStatus,
			DerivedStatus:   derived,
			IsStatusPinned:  isPinned,
			IsInformational: def.IsInformational,
			BlockerReason:   blockerReason,
			Notes:           prev.Notes,
			CompletedAt:     prev.CompletedAt,
			CompletedBy:     prev.CompletedBy,
			UpdatedAt:       prev.UpdatedAt,
			UpdatedBy:       prev.UpdatedBy,
		})
	}
	return out
}

func deriveActivityStatus(code string, sh models.Shipment, snap canonicalSnapshot) string {
	switch code {
	case models.WizardActivitySupplierInvoice:
		if strings.TrimSpace(sh.ID) != "" &&
			strings.TrimSpace(sh.SupplierID) != "" &&
			strings.TrimSpace(sh.InvoiceNumber) != "" &&
			strings.TrimSpace(sh.InvoiceDate) != "" {
			return models.WizardStatusCompleted
		}
		return models.WizardStatusPending

	case models.WizardActivityCommercialInvoiceLines:
		hasDraft := false
		for _, inv := range snap.Invoices {
			if strings.EqualFold(strings.TrimSpace(inv.Status), "Finalized") {
				return models.WizardStatusCompleted
			}
			if strings.EqualFold(strings.TrimSpace(inv.Status), "Draft") || inv.LineCount > 0 {
				hasDraft = true
			}
		}
		if hasDraft || len(snap.Invoices) > 0 {
			return models.WizardStatusInProgress
		}
		return models.WizardStatusPending

	case models.WizardActivitySupplierPayment:
		if snap.SupplierPaid <= 0 {
			return models.WizardStatusPending
		}
		if sh.InvoiceValue <= 0 || snap.SupplierPaid+0.01 >= sh.InvoiceValue {
			return models.WizardStatusCompleted
		}
		return models.WizardStatusInProgress

	case models.WizardActivityBLAWBDetails:
		if strings.TrimSpace(sh.BLAWBNumber) != "" && strings.TrimSpace(sh.BLAWBDate) != "" {
			return models.WizardStatusCompleted
		}
		if strings.TrimSpace(sh.BLAWBNumber) != "" ||
			strings.TrimSpace(sh.BLAWBDate) != "" ||
			strings.TrimSpace(sh.VesselName) != "" ||
			strings.TrimSpace(sh.ForwarderName) != "" ||
			strings.TrimSpace(sh.ETD) != "" ||
			strings.TrimSpace(sh.ETA) != "" ||
			strings.TrimSpace(sh.PlannedETD) != "" ||
			strings.TrimSpace(sh.PlannedETA) != "" ||
			strings.TrimSpace(sh.ShipmentMode) != "" ||
			len(snap.Containers) > 0 {
			return models.WizardStatusInProgress
		}
		return models.WizardStatusPending

	case models.WizardActivityBOEFirstCopy:
		if snap.BOE != nil && strings.TrimSpace(snap.BOE.BENumber) != "" && strings.TrimSpace(snap.BOE.BEDate) != "" {
			return models.WizardStatusCompleted
		}
		return models.WizardStatusPending

	case models.WizardActivityCustomsDutyPayment:
		if snap.BOE != nil && snap.BOE.DutyPaid > 0 &&
			(strings.TrimSpace(snap.BOE.ChallanNumber) != "" || strings.TrimSpace(snap.BOE.PaymentDate) != "") {
			return models.WizardStatusCompleted
		}
		return models.WizardStatusPending

	case models.WizardActivityBOEFinalCopy:
		hasFinalAttachment := false
		for _, att := range snap.BOEAttachments {
			if strings.EqualFold(strings.TrimSpace(att.DocCategory), "FINAL_COPY") {
				hasFinalAttachment = true
				break
			}
		}
		hasFinalEvidence := hasFinalAttachment || strings.TrimSpace(sh.CustomsOOCDate) != ""
		if snap.BOE != nil {
			if strings.EqualFold(strings.TrimSpace(snap.BOE.BOEStage), "FINAL_COPY") ||
				strings.TrimSpace(snap.BOE.FinalCopyDate) != "" ||
				strings.TrimSpace(snap.BOE.OOCDate) != "" {
				hasFinalEvidence = true
			}
		}
		hasCalc := snap.BOE != nil && snap.BOE.HasCalculation
		if hasFinalEvidence && hasCalc {
			return models.WizardStatusCompleted
		}
		if hasFinalEvidence || hasCalc {
			return models.WizardStatusInProgress
		}
		return models.WizardStatusPending

	case models.WizardActivityFreightLinerCharges:
		switch strings.ToUpper(strings.TrimSpace(sh.FreightLinerChargeStatus)) {
		case "PAID":
			return models.WizardStatusCompleted
		case "NOT_REQUIRED":
			return models.WizardStatusOptional
		default:
			return models.WizardStatusPending
		}

	case models.WizardActivityDeliveryOrder:
		switch strings.ToUpper(strings.TrimSpace(sh.DOStatus)) {
		case "RELEASED":
			if strings.TrimSpace(sh.DONumber) != "" || strings.TrimSpace(sh.DOReleaseDate) != "" {
				return models.WizardStatusCompleted
			}
			return models.WizardStatusPending
		case "NOT_REQUIRED":
			return models.WizardStatusOptional
		case "HOLD_CHARGES":
			return models.WizardStatusBlocked
		default:
			return models.WizardStatusPending
		}

	case models.WizardActivityCargoRoutingAndDelivery:
		var hasInWarehouse, hasInTransit, hasDelivered bool
		allDelivered := len(snap.Containers) > 0
		for _, c := range snap.Containers {
			switch strings.ToUpper(strings.TrimSpace(c.DeliveryStatus)) {
			case "IN_WAREHOUSE":
				hasInWarehouse = true
				allDelivered = false
			case "IN_TRANSIT":
				hasInTransit = true
				allDelivered = false
			case "DELIVERED":
				hasDelivered = true
			default:
				allDelivered = false
			}
		}
		shipSt := strings.ToLower(strings.TrimSpace(sh.Status))
		if !hasInWarehouse && (shipSt == "delivered" ||
			strings.TrimSpace(sh.DateOfDelivery) != "" ||
			strings.TrimSpace(sh.FactoryDeliveryDate) != "" ||
			allDelivered) {
			return models.WizardStatusCompleted
		}
		if hasInWarehouse || hasInTransit || hasDelivered || shipSt == "in-warehouse" || shipSt == "partially-delivered" {
			return models.WizardStatusInProgress
		}
		return models.WizardStatusPending

	case models.WizardActivityExpensesEntry:
		if len(snap.Expenses) > 0 {
			return models.WizardStatusCompleted
		}
		return models.WizardStatusPending

	case models.WizardActivityShipmentFreeze:
		if sh.IsFrozen {
			return models.WizardStatusCompleted
		}
		return models.WizardStatusPending
	}
	return models.WizardStatusPending
}

func buildMilestones(activities []models.WizardActivityState) []models.WizardMilestoneSummary {
	byMilestone := make(map[string][]models.WizardActivityState, len(canonicalMilestones))
	for _, act := range activities {
		if act.IsInformational {
			continue
		}
		byMilestone[act.MilestoneKey] = append(byMilestone[act.MilestoneKey], act)
	}

	out := make([]models.WizardMilestoneSummary, 0, len(canonicalMilestones))
	for _, ms := range canonicalMilestones {
		acts := byMilestone[ms.Key]
		total := len(acts)
		completed := 0
		optional := 0
		inProgress := 0
		blocked := 0
		for _, a := range acts {
			switch a.Status {
			case models.WizardStatusCompleted:
				completed++
			case models.WizardStatusOptional:
				optional++
			case models.WizardStatusInProgress:
				inProgress++
			case models.WizardStatusBlocked:
				blocked++
			}
		}

		status := models.WizardStatusPending
		switch {
		case blocked > 0:
			status = models.WizardStatusBlocked
		case total > 0 && optional == total:
			status = models.WizardStatusOptional
		case total > 0 && (completed+optional) == total:
			status = models.WizardStatusCompleted
		case completed > 0 || inProgress > 0:
			status = models.WizardStatusInProgress
		}

		out = append(out, models.WizardMilestoneSummary{
			MilestoneKey:   ms.Key,
			Title:          ms.Title,
			StepNumber:     ms.StepNumber,
			Status:         status,
			CompletedCount: completed + optional,
			TotalCount:     total,
		})
	}
	return out
}

func buildFreezeReadiness(sh models.Shipment, activities []models.WizardActivityState) models.FreezeReadinessReport {
	rep := models.FreezeReadinessReport{
		ShipmentID:            sh.ID,
		IsFrozen:              sh.IsFrozen,
		PendingItems:          make([]models.WizardActivityState, 0),
		BlockedItems:          make([]models.WizardActivityState, 0),
		ExcludedInformational: make([]string, 0),
		SupplierPaymentStatus: models.WizardStatusPending,
	}

	for _, act := range activities {
		if act.IsInformational {
			rep.ExcludedInformational = append(rep.ExcludedInformational, act.ActivityCode)
			if act.ActivityCode == models.WizardActivitySupplierPayment {
				rep.SupplierPaymentStatus = act.Status
			}
			continue
		}
		if act.ActivityCode == models.WizardActivityShipmentFreeze {
			continue
		}

		switch act.Status {
		case models.WizardStatusCompleted:
			rep.CompletedCount++
		case models.WizardStatusOptional:
			rep.OptionalCount++
		case models.WizardStatusBlocked:
			rep.BlockedCount++
			rep.BlockedItems = append(rep.BlockedItems, act)
		default:
			rep.PendingCount++
			rep.PendingItems = append(rep.PendingItems, act)
		}
	}

	rep.RequiresOverride = len(rep.PendingItems) > 0 || len(rep.BlockedItems) > 0
	rep.CanFreezeWithoutWarning = !rep.RequiresOverride
	return rep
}

func computeOverallStatus(sh models.Shipment, readiness models.FreezeReadinessReport) string {
	if sh.IsFrozen {
		return models.WizardOverallFrozen
	}
	if readiness.CanFreezeWithoutWarning {
		return models.WizardOverallReadyToFreeze
	}
	return models.WizardOverallInProgress
}

func summarizeTrackedCounts(activities []models.WizardActivityState) (completed, optional, blocked, pending, inProgress, totalTracked, pct int) {
	for _, a := range activities {
		if a.IsInformational {
			continue
		}
		totalTracked++
		switch a.Status {
		case models.WizardStatusCompleted:
			completed++
		case models.WizardStatusOptional:
			optional++
		case models.WizardStatusBlocked:
			blocked++
		case models.WizardStatusInProgress:
			inProgress++
		default:
			pending++
		}
	}
	if totalTracked > 0 {
		pct = int(math.Round(float64(completed+optional) * 100.0 / float64(totalTracked)))
	}
	return
}

func countCompletedMilestones(milestones []models.WizardMilestoneSummary) int {
	n := 0
	for _, ms := range milestones {
		if ms.Status == models.WizardStatusCompleted || ms.Status == models.WizardStatusOptional {
			n++
		}
	}
	return n
}

func normalizeQueueStatusFilter(raw string) string {
	norm := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(raw)), "-", "_")
	if norm == "all" {
		return ""
	}
	return norm
}

func matchesWizardSearch(sum models.ShipmentWizardSummary, sh models.Shipment, q string) bool {
	fields := []string{
		sum.ShipmentID,
		sum.SupplierName,
		sum.InvoiceNumber,
		sum.BENumber,
		sh.BLAWBNumber,
		sh.DONumber,
	}
	for _, f := range fields {
		if strings.Contains(strings.ToLower(f), q) {
			return true
		}
	}
	return false
}

func matchesQueueFilter(sum models.ShipmentWizardSummary, activities []models.WizardActivityState, statusFilter string) bool {
	if statusFilter == "" {
		return true
	}
	switch statusFilter {
	case "in_progress":
		return sum.OverallStatus == models.WizardOverallInProgress
	case "in_warehouse":
		return sum.InWarehouse
	case "do_hold":
		if strings.EqualFold(sum.DOStatus, "HOLD_CHARGES") {
			return true
		}
		for _, a := range activities {
			if a.ActivityCode == models.WizardActivityDeliveryOrder && a.Status == models.WizardStatusBlocked {
				return true
			}
		}
		return false
	case "ready_to_freeze":
		return sum.OverallStatus == models.WizardOverallReadyToFreeze
	case "frozen":
		return sum.IsFrozen
	default:
		return strings.EqualFold(sum.OverallStatus, statusFilter) || strings.EqualFold(sum.ShipmentStatus, statusFilter)
	}
}

func nullIfBlank(s string) any {
	t := strings.TrimSpace(s)
	if t == "" {
		return nil
	}
	return t
}
