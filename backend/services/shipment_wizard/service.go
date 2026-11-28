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
	ID             string `json:"id"`
	WorkflowID     string `json:"workflowId"`
	ShipmentID     string `json:"shipmentId"`
	MilestoneKey   string `json:"milestoneKey"`
	ActivityCode   string `json:"activityCode"`
	Status         string `json:"status"`
	IsStatusPinned bool   `json:"isStatusPinned"`
	BlockerReason  string `json:"blockerReason"`
	Notes          string `json:"notes"`
	CompletedAt    string `json:"completedAt"`
	CompletedBy    string `json:"completedBy"`
	UpdatedAt      string `json:"updatedAt"`
	UpdatedBy      string `json:"updatedBy"`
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
	paymentsByShip, paidByShip, err := s.loadPaymentsGrouped("")
	if err != nil {
		return nil, err
	}
	boeDetailsByID, latestCalcByShip, calcBOEByID, err := s.loadAllBOEsAndCalcs()
	if err != nil {
		return nil, err
	}
	attByBOE, attByCalc, err := s.loadAllBOEAttachments(calcBOEByID)
	if err != nil {
		return nil, err
	}
	containersByShip, err := s.loadAllContainersByShipment()
	if err != nil {
		return nil, err
	}
	expensesByShip, totalPaiseByShip, err := s.loadExpensesGrouped("")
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

		snap := buildSnapshotFromBatch(
			sh,
			invoicesByShip[sh.ID],
			paymentsByShip[sh.ID],
			paidByShip[sh.ID],
			boeDetailsByID,
			latestCalcByShip[sh.ID],
			attByBOE,
			attByCalc,
			containersByShip[sh.ID],
			expensesByShip[sh.ID],
			totalPaiseByShip[sh.ID],
		)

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
	actDef, ok := validActivities[normCode]
	if !ok {
		return models.ShipmentWizardState{}, fmt.Errorf("invalid activityCode %q", req.ActivityCode)
	}

	normStatus := strings.ToUpper(strings.TrimSpace(req.Status))
	if req.Unpin {
		if normStatus != "" && normStatus != models.WizardStatusPending && normStatus != models.WizardStatusInProgress {
			return models.ShipmentWizardState{}, fmt.Errorf("invalid activity status %q when unpinning (expected empty or PENDING)", req.Status)
		}
		normStatus = models.WizardStatusPending
	} else {
		if normCode == models.WizardActivityShipmentFreeze {
			return models.ShipmentWizardState{}, errors.New("shipment freeze state must be changed via FreezeShipment")
		}
		if actDef.IsInformational {
			return models.ShipmentWizardState{}, fmt.Errorf("activity %s is informational-only and cannot be pinned", normCode)
		}
		switch normStatus {
		case models.WizardStatusOptional, models.WizardStatusBlocked, models.WizardStatusCompleted:
		default:
			return models.ShipmentWizardState{}, fmt.Errorf("invalid pin status %q (expected OPTIONAL, BLOCKED, or COMPLETED; use unpin=true to revert)", req.Status)
		}
	}

	sh, err := s.shipRepo.GetByID(cleanShipID)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}
	if sh.IsFrozen {
		return models.ShipmentWizardState{}, fmt.Errorf("shipment %s is frozen and cannot be modified", sh.ID)
	}

	blockerReason := strings.TrimSpace(req.BlockerReason)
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

		notes := before.Notes
		if req.Notes != nil {
			notes = strings.TrimSpace(*req.Notes)
		}

		isPinned := 0
		var compAt, compBy, storedReason string
		if !req.Unpin {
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
			nullIfBlank(compAt), nullIfBlank(compBy), now, sess.UserID, before.ID,
		); uErr != nil {
			return fmt.Errorf("update activity %s: %w", normCode, uErr)
		}

		if s.audit != nil {
			after := persistedActivityRow{
				ID:             before.ID,
				WorkflowID:     before.WorkflowID,
				ShipmentID:     before.ShipmentID,
				MilestoneKey:   before.MilestoneKey,
				ActivityCode:   before.ActivityCode,
				Status:         normStatus,
				IsStatusPinned: isPinned == 1,
				BlockerReason:  storedReason,
				Notes:          notes,
				CompletedAt:    compAt,
				CompletedBy:    compBy,
				UpdatedAt:      now,
				UpdatedBy:      sess.UserID,
			}
			if aErr := s.audit.RecordTableAuditTx(tx, "shipment_clearance_activities", before.ID, "UPDATE", sess.UserID, before, after, nil); aErr != nil {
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

	boeRef, calcID, calcBOEID, err := s.loadShipmentBOE(sh)
	if err != nil {
		return canonicalSnapshot{}, err
	}
	snap.BOE = boeRef

	boeID := sh.BOEID
	if boeRef != nil && boeRef.BOEID != "" {
		boeID = boeRef.BOEID
	}
	attachments, err := s.loadShipmentBOEAttachments(boeID, calcID, calcBOEID)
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

type boeCalcRow struct {
	ID         string
	ShipmentID string
	BOEID      string
	Status     string
	FormJSON   string
	ResultJSON string
}

type boeDetailRow struct {
	ID                   string
	BENumber             string
	BEDate               string
	Location             string
	TotalAssessmentValue float64
	DutyAmount           float64
	PaymentDate          string
	DutyPaid             float64
	ChallanNumber        string
	RefID                string
	TransactionID        string
	BOEStage             string
	FirstCopyDate        string
	FinalCopyDate        string
	OOCDate              string
}

func buildSnapshotFromBatch(
	sh models.Shipment,
	invRefs []models.WizardInvoiceRef,
	payments []models.WizardPaymentRef,
	paidTotal float64,
	boeDetailsByID map[string]boeDetailRow,
	latestCalc boeCalcRow,
	attByBOE map[string][]models.BOEAttachment,
	attByCalc map[string][]models.BOEAttachment,
	containers []models.ShipmentContainer,
	expenses []models.WizardExpenseRef,
	totalExpensesPaise int64,
) canonicalSnapshot {
	if invRefs == nil {
		invRefs = []models.WizardInvoiceRef{}
	}
	if payments == nil {
		payments = []models.WizardPaymentRef{}
	}
	if containers == nil {
		containers = []models.ShipmentContainer{}
	}
	if expenses == nil {
		expenses = []models.WizardExpenseRef{}
	}

	var calcPtr *boeCalcRow
	if latestCalc.ID != "" {
		calcCopy := latestCalc
		calcPtr = &calcCopy
	}
	targetBOEID := strings.TrimSpace(sh.BOEID)
	if targetBOEID == "" && calcPtr != nil {
		targetBOEID = strings.TrimSpace(calcPtr.BOEID)
	}
	var detailPtr *boeDetailRow
	if targetBOEID != "" {
		if d, ok := boeDetailsByID[targetBOEID]; ok {
			detailCopy := d
			detailPtr = &detailCopy
		}
	}
	boeRef := assembleWizardBOERef(calcPtr, detailPtr)

	resolvedBOEID := ""
	if boeRef != nil {
		resolvedBOEID = boeRef.BOEID
	}
	attachments := mergeAttachments(attByBOE[resolvedBOEID], attByCalc[latestCalc.ID])

	return canonicalSnapshot{
		Shipment:           sh,
		Invoices:           invRefs,
		Payments:           payments,
		SupplierPaid:       paidTotal,
		BOE:                boeRef,
		BOEAttachments:     attachments,
		Containers:         containers,
		Expenses:           expenses,
		TotalExpensesPaise: totalExpensesPaise,
	}
}

func (s *Service) loadShipmentPayments(shipmentID string) ([]models.WizardPaymentRef, float64, error) {
	grouped, paidMap, err := s.loadPaymentsGrouped(shipmentID)
	if err != nil {
		return nil, 0, err
	}
	list := grouped[shipmentID]
	if list == nil {
		list = []models.WizardPaymentRef{}
	}
	return list, paidMap[shipmentID], nil
}

func (s *Service) loadPaymentsGrouped(shipmentID string) (map[string][]models.WizardPaymentRef, map[string]float64, error) {
	cleanID := strings.TrimSpace(shipmentID)
	query := `
		SELECT pa.id, pa.payment_id, p.voucher_number, p.payment_date, p.payment_type,
		       p.payment_mode, p.currency, COALESCE(p.reference_number, ''), p.status,
		       COALESCE(pa.po_id, ''), COALESCE(po.po_number, ''),
		       COALESCE(pa.invoice_id, ''), COALESCE(pa.shipment_id, ''),
		       COALESCE(inv.shipment_id, ''),
		       pa.gross_amount, pa.advance_adjusted, pa.deductions, pa.net_paid_amount
		FROM payment_allocations pa
		JOIN payments p ON p.id = pa.payment_id
		LEFT JOIN purchase_orders po ON po.id = pa.po_id AND po.deleted_at IS NULL
		LEFT JOIN invoices inv ON inv.id = pa.invoice_id AND inv.deleted_at IS NULL
		WHERE p.deleted_at IS NULL
		  AND UPPER(COALESCE(p.status, '')) != 'CANCELLED'`
	var args []any
	if cleanID != "" {
		query += ` AND (pa.shipment_id = ? OR inv.shipment_id = ?)`
		args = append(args, cleanID, cleanID)
	} else {
		query += ` AND (COALESCE(pa.shipment_id, '') != '' OR COALESCE(inv.shipment_id, '') != '')`
	}
	query += ` ORDER BY p.payment_date DESC, p.voucher_number DESC, pa.id ASC`

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("query payment allocations: %w", err)
	}
	defer rows.Close()

	grouped := make(map[string][]models.WizardPaymentRef)
	paidTotals := make(map[string]float64)
	seen := make(map[string]map[string]bool)

	addForShip := func(sid string, ref models.WizardPaymentRef) {
		if sid == "" {
			return
		}
		if seen[sid] == nil {
			seen[sid] = make(map[string]bool)
		}
		if seen[sid][ref.AllocationID] {
			return
		}
		seen[sid][ref.AllocationID] = true
		grouped[sid] = append(grouped[sid], ref)
		if strings.EqualFold(strings.TrimSpace(ref.PaymentStatus), "PROCESSED") {
			paidTotals[sid] += ref.GrossAmount
		}
	}

	for rows.Next() {
		var p models.WizardPaymentRef
		var invShipID string
		if err := rows.Scan(
			&p.AllocationID, &p.PaymentID, &p.VoucherNumber, &p.PaymentDate, &p.PaymentType,
			&p.PaymentMode, &p.Currency, &p.ReferenceNumber, &p.PaymentStatus,
			&p.POID, &p.PONumber, &p.InvoiceID, &p.ShipmentID, &invShipID,
			&p.GrossAmount, &p.AdvanceAdjusted, &p.Deductions, &p.NetPaidAmount,
		); err != nil {
			return nil, nil, err
		}
		if cleanID != "" {
			addForShip(cleanID, p)
		} else {
			addForShip(strings.TrimSpace(p.ShipmentID), p)
			addForShip(strings.TrimSpace(invShipID), p)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	for sid, total := range paidTotals {
		paidTotals[sid] = math.Round(total*100) / 100
	}
	return grouped, paidTotals, nil
}

func (s *Service) loadShipmentBOE(sh models.Shipment) (*models.WizardBOERef, string, string, error) {
	var calc boeCalcRow
	err := s.db.QueryRow(`
		SELECT id, shipment_id, COALESCE(boe_id, ''), status, form_values_json, calculation_result_json
		FROM boe_calculations
		WHERE shipment_id = ? AND deleted_at IS NULL
		ORDER BY created_at DESC, id DESC
		LIMIT 1`, sh.ID).Scan(&calc.ID, &calc.ShipmentID, &calc.BOEID, &calc.Status, &calc.FormJSON, &calc.ResultJSON)
	var calcPtr *boeCalcRow
	if err == nil {
		calcPtr = &calc
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, "", "", fmt.Errorf("query boe_calculations for shipment %s: %w", sh.ID, err)
	}

	targetBOEID := strings.TrimSpace(sh.BOEID)
	if targetBOEID == "" && calcPtr != nil {
		targetBOEID = strings.TrimSpace(calcPtr.BOEID)
	}

	var detailPtr *boeDetailRow
	if targetBOEID != "" {
		var d boeDetailRow
		err = s.db.QueryRow(`
			SELECT id, be_number, be_date, location, total_assessment_value, duty_amount,
			       COALESCE(payment_date, ''), COALESCE(duty_paid, 0), COALESCE(challan_number, ''),
			       COALESCE(ref_id, ''), COALESCE(transaction_id, ''),
			       COALESCE(boe_stage, 'FIRST_COPY'), COALESCE(first_copy_date, ''),
			       COALESCE(final_copy_date, ''), COALESCE(ooc_date, '')
			FROM boe_details
			WHERE id = ? AND deleted_at IS NULL`, targetBOEID).Scan(
			&d.ID, &d.BENumber, &d.BEDate, &d.Location,
			&d.TotalAssessmentValue, &d.DutyAmount,
			&d.PaymentDate, &d.DutyPaid, &d.ChallanNumber,
			&d.RefID, &d.TransactionID,
			&d.BOEStage, &d.FirstCopyDate, &d.FinalCopyDate, &d.OOCDate,
		)
		if err == nil {
			detailPtr = &d
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, "", "", fmt.Errorf("query boe_details %s: %w", targetBOEID, err)
		}
	}

	ref := assembleWizardBOERef(calcPtr, detailPtr)
	return ref, calc.ID, strings.TrimSpace(calc.BOEID), nil
}

func (s *Service) loadAllBOEsAndCalcs() (map[string]boeDetailRow, map[string]boeCalcRow, map[string]string, error) {
	calcRows, err := s.db.Query(`
		SELECT id, shipment_id, COALESCE(boe_id, ''), status, form_values_json, calculation_result_json
		FROM boe_calculations
		WHERE deleted_at IS NULL
		ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("query all boe_calculations: %w", err)
	}
	defer calcRows.Close()

	latestCalcByShip := make(map[string]boeCalcRow)
	calcBOEByID := make(map[string]string)
	for calcRows.Next() {
		var c boeCalcRow
		if err := calcRows.Scan(&c.ID, &c.ShipmentID, &c.BOEID, &c.Status, &c.FormJSON, &c.ResultJSON); err != nil {
			return nil, nil, nil, err
		}
		if strings.TrimSpace(c.BOEID) != "" {
			calcBOEByID[c.ID] = strings.TrimSpace(c.BOEID)
		}
		if _, exists := latestCalcByShip[c.ShipmentID]; !exists {
			latestCalcByShip[c.ShipmentID] = c
		}
	}
	if err := calcRows.Err(); err != nil {
		return nil, nil, nil, err
	}

	detailRows, err := s.db.Query(`
		SELECT id, be_number, be_date, location, total_assessment_value, duty_amount,
		       COALESCE(payment_date, ''), COALESCE(duty_paid, 0), COALESCE(challan_number, ''),
		       COALESCE(ref_id, ''), COALESCE(transaction_id, ''),
		       COALESCE(boe_stage, 'FIRST_COPY'), COALESCE(first_copy_date, ''),
		       COALESCE(final_copy_date, ''), COALESCE(ooc_date, '')
		FROM boe_details
		WHERE deleted_at IS NULL`)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("query all boe_details: %w", err)
	}
	defer detailRows.Close()

	boeDetailsByID := make(map[string]boeDetailRow)
	for detailRows.Next() {
		var d boeDetailRow
		if err := detailRows.Scan(
			&d.ID, &d.BENumber, &d.BEDate, &d.Location,
			&d.TotalAssessmentValue, &d.DutyAmount,
			&d.PaymentDate, &d.DutyPaid, &d.ChallanNumber,
			&d.RefID, &d.TransactionID,
			&d.BOEStage, &d.FirstCopyDate, &d.FinalCopyDate, &d.OOCDate,
		); err != nil {
			return nil, nil, nil, err
		}
		boeDetailsByID[d.ID] = d
	}
	return boeDetailsByID, latestCalcByShip, calcBOEByID, detailRows.Err()
}

func assembleWizardBOERef(calc *boeCalcRow, detail *boeDetailRow) *models.WizardBOERef {
	if calc == nil && detail == nil {
		return nil
	}
	ref := &models.WizardBOERef{}
	if calc != nil {
		ref.CalculationID = calc.ID
		ref.CalculationStatus = calc.Status
		ref.HasCalculation = true
		var params models.BOECalcParams
		if json.Unmarshal([]byte(calc.FormJSON), &params) == nil {
			ref.ExchangeRate = params.ExchangeRate
			ref.FreightCost = params.FreightCost
			ref.EXWCost = params.EXWCost
			ref.Interest = params.Interest
		}
		var result models.BOECalculationResult
		if json.Unmarshal([]byte(calc.ResultJSON), &result) == nil {
			ref.AssessableTotal = result.TotalAssessableValue
			ref.CustomsDutyTotal = result.CustomsDutyTotal
			ref.CashCustomsDutyTotal = result.CashCustomsDutyTotal
		}
	}
	if detail != nil {
		ref.BOEID = detail.ID
		ref.BENumber = detail.BENumber
		ref.BEDate = detail.BEDate
		ref.Location = detail.Location
		ref.TotalAssessmentValue = detail.TotalAssessmentValue
		ref.DutyAmount = detail.DutyAmount
		ref.PaymentDate = detail.PaymentDate
		ref.DutyPaid = detail.DutyPaid
		ref.ChallanNumber = detail.ChallanNumber
		ref.RefID = detail.RefID
		ref.TransactionID = detail.TransactionID
		ref.BOEStage = detail.BOEStage
		ref.FirstCopyDate = detail.FirstCopyDate
		ref.FinalCopyDate = detail.FinalCopyDate
		ref.OOCDate = detail.OOCDate
	}
	return ref
}

func (s *Service) loadShipmentBOEAttachments(boeID, calcID, calcBOEID string) ([]models.BOEAttachment, error) {
	cleanBOEID := strings.TrimSpace(boeID)
	cleanCalcID := strings.TrimSpace(calcID)
	cleanCalcBOEID := strings.TrimSpace(calcBOEID)

	if s.boeSvc != nil {
		seen := make(map[string]bool)
		out := make([]models.BOEAttachment, 0)
		if cleanBOEID != "" {
			list, err := s.boeSvc.ListAttachmentsByBOE(cleanBOEID)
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
		if cleanCalcID != "" && (cleanBOEID == "" || cleanCalcBOEID != cleanBOEID) {
			list, err := s.boeSvc.ListAttachments(cleanCalcID)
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
		return out, nil
	}

	if cleanBOEID == "" && cleanCalcID == "" {
		return []models.BOEAttachment{}, nil
	}
	rows, err := s.db.Query(`
		SELECT id, COALESCE(boe_calculation_id, ''), COALESCE(boe_id, ''),
		       COALESCE(doc_category, 'OTHER'), file_name, file_path, uploaded_at
		FROM boe_attachments
		WHERE (? != '' AND boe_id = ?)
		   OR (? != '' AND boe_calculation_id = ?)
		ORDER BY uploaded_at DESC, id DESC`,
		cleanBOEID, cleanBOEID, cleanCalcID, cleanCalcID,
	)
	if err != nil {
		return nil, fmt.Errorf("query boe_attachments: %w", err)
	}
	defer rows.Close()

	out := make([]models.BOEAttachment, 0)
	for rows.Next() {
		var a models.BOEAttachment
		if err := rows.Scan(&a.ID, &a.BOECalculationID, &a.BOEID, &a.DocCategory, &a.FileName, &a.FilePath, &a.UploadedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Service) loadAllBOEAttachments(calcBOEByID map[string]string) (map[string][]models.BOEAttachment, map[string][]models.BOEAttachment, error) {
	rows, err := s.db.Query(`
		SELECT id, COALESCE(boe_calculation_id, ''), COALESCE(boe_id, ''),
		       COALESCE(doc_category, 'OTHER'), file_name, file_path, uploaded_at
		FROM boe_attachments
		ORDER BY uploaded_at DESC, id DESC`)
	if err != nil {
		return nil, nil, fmt.Errorf("query all boe_attachments: %w", err)
	}
	defer rows.Close()

	byBOE := make(map[string][]models.BOEAttachment)
	byCalc := make(map[string][]models.BOEAttachment)
	for rows.Next() {
		var a models.BOEAttachment
		if err := rows.Scan(&a.ID, &a.BOECalculationID, &a.BOEID, &a.DocCategory, &a.FileName, &a.FilePath, &a.UploadedAt); err != nil {
			return nil, nil, err
		}
		if a.BOEID != "" {
			byBOE[a.BOEID] = append(byBOE[a.BOEID], a)
		}
		if a.BOECalculationID != "" {
			byCalc[a.BOECalculationID] = append(byCalc[a.BOECalculationID], a)
			if linkedBOE := calcBOEByID[a.BOECalculationID]; linkedBOE != "" && linkedBOE != a.BOEID {
				byBOE[linkedBOE] = append(byBOE[linkedBOE], a)
			}
		}
	}
	return byBOE, byCalc, rows.Err()
}

func mergeAttachments(lists ...[]models.BOEAttachment) []models.BOEAttachment {
	seen := make(map[string]bool)
	out := make([]models.BOEAttachment, 0)
	for _, list := range lists {
		for _, a := range list {
			if !seen[a.ID] {
				seen[a.ID] = true
				out = append(out, a)
			}
		}
	}
	return out
}

func (s *Service) loadAllContainersByShipment() (map[string][]models.ShipmentContainer, error) {
	rows, err := s.db.Query(`
		SELECT id, shipment_id, container_number, container_size_type,
		       route_type, COALESCE(warehouse_name, ''),
		       COALESCE(gate_in_date, ''), COALESCE(gate_out_date, ''),
		       delivery_status, COALESCE(date_of_delivery, '')
		FROM shipment_containers
		WHERE deleted_at IS NULL
		ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("query all shipment_containers: %w", err)
	}
	defer rows.Close()

	out := make(map[string][]models.ShipmentContainer)
	for rows.Next() {
		var c models.ShipmentContainer
		if err := rows.Scan(
			&c.ID, &c.ShipmentID, &c.ContainerNumber, &c.ContainerSizeType,
			&c.RouteType, &c.WarehouseName,
			&c.GateInDate, &c.GateOutDate,
			&c.DeliveryStatus, &c.DateOfDelivery,
		); err != nil {
			return nil, err
		}
		out[c.ShipmentID] = append(out[c.ShipmentID], c)
	}
	return out, rows.Err()
}

func (s *Service) loadShipmentExpenses(shipmentID string) ([]models.WizardExpenseRef, int64, error) {
	grouped, totals, err := s.loadExpensesGrouped(shipmentID)
	if err != nil {
		return nil, 0, err
	}
	list := grouped[shipmentID]
	if list == nil {
		list = []models.WizardExpenseRef{}
	}
	return list, totals[shipmentID], nil
}

func (s *Service) loadExpensesGrouped(shipmentID string) (map[string][]models.WizardExpenseRef, map[string]int64, error) {
	cleanID := strings.TrimSpace(shipmentID)
	query := `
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
		WHERE ei.deleted_at IS NULL`
	var args []any
	if cleanID != "" {
		query += ` AND ei.shipment_id = ?`
		args = append(args, cleanID)
	}
	query += ` ORDER BY ei.invoice_date DESC, ei.id DESC`

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("query expense_invoices: %w", err)
	}
	defer rows.Close()

	grouped := make(map[string][]models.WizardExpenseRef)
	totals := make(map[string]int64)
	for rows.Next() {
		var r models.WizardExpenseRef
		var isPaidByCA int
		if err := rows.Scan(
			&r.ID, &r.ShipmentID, &r.ServiceProviderID, &r.ServiceProviderName,
			&r.InvoiceNo, &r.InvoiceDate, &r.Currency,
			&isPaidByCA, &r.ClearingAgentName, &r.CHAReimburseInvoiceNo,
			&r.TotalAmountPaise, &r.NetAmountPaise, &r.LineCount, &r.Remarks,
		); err != nil {
			return nil, nil, err
		}
		r.IsPaidByClearingAgent = isPaidByCA == 1
		r.TotalAmountINR = float64(r.TotalAmountPaise) / 100.0
		r.NetAmountINR = float64(r.NetAmountPaise) / 100.0
		grouped[r.ShipmentID] = append(grouped[r.ShipmentID], r)
		totals[r.ShipmentID] += r.TotalAmountPaise
	}
	return grouped, totals, rows.Err()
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
		containerCount := len(snap.Containers)
		var hasInWarehouse, hasInTransit bool
		var deliveredCount int
		for _, c := range snap.Containers {
			switch strings.ToUpper(strings.TrimSpace(c.DeliveryStatus)) {
			case "IN_WAREHOUSE":
				hasInWarehouse = true
			case "IN_TRANSIT":
				hasInTransit = true
			case "DELIVERED":
				deliveredCount++
			}
		}
		allDelivered := containerCount > 0 && deliveredCount == containerCount
		shipSt := strings.ToLower(strings.TrimSpace(sh.Status))

		if containerCount > 0 {
			if !hasInWarehouse && !hasInTransit && !(deliveredCount > 0 && !allDelivered) && (allDelivered || shipSt == "delivered") {
				return models.WizardStatusCompleted
			}
			if hasInWarehouse || hasInTransit || deliveredCount > 0 || shipSt == "in-warehouse" || shipSt == "partially-delivered" {
				return models.WizardStatusInProgress
			}
			return models.WizardStatusPending
		}

		if shipSt == "delivered" || strings.TrimSpace(sh.DateOfDelivery) != "" || strings.TrimSpace(sh.FactoryDeliveryDate) != "" {
			return models.WizardStatusCompleted
		}
		if shipSt == "in-warehouse" || shipSt == "partially-delivered" {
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
