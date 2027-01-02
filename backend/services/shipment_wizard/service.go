package shipment_wizard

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

	"github.com/google/uuid"
	"github.com/janayuv/import-manager-next/backend/database/transactions"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/repositories"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/boe"
	"github.com/janayuv/import-manager-next/backend/services/rodtep/calcsync"
	"github.com/janayuv/import-manager-next/backend/services/security"
	"github.com/janayuv/import-manager-next/backend/validation"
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
	{Key: models.WizardMilestoneBOEFinalCopy, Title: "BOE Final Copy", StepNumber: 4},
	{Key: models.WizardMilestoneDeliveryWarehouse, Title: "Delivery / Warehouse", StepNumber: 5},
	{Key: models.WizardMilestoneExpenses, Title: "Expenses Entry", StepNumber: 6},
	{Key: models.WizardMilestoneTallyPrime, Title: "Tally Prime Push", StepNumber: 7},
	{Key: models.WizardMilestoneFreeze, Title: "All Done — Freeze", StepNumber: 8},
}

var canonicalActivities = []activityDef{
	{Code: models.WizardActivitySupplierInvoice, MilestoneKey: models.WizardMilestoneReceivedInvoice, Label: "Supplier Invoice Header"},
	{Code: models.WizardActivityCommercialInvoiceLines, MilestoneKey: models.WizardMilestoneReceivedInvoice, Label: "Commercial Invoice Lines"},
	{Code: models.WizardActivityBLAWBDetails, MilestoneKey: models.WizardMilestoneBLAWB, Label: "BL / AWB & Transit Details"},
	{Code: models.WizardActivityBOEFirstCopy, MilestoneKey: models.WizardMilestoneBOEFirstCopy, Label: "BOE First Copy Filing"},
	{Code: models.WizardActivityCustomsDutyPayment, MilestoneKey: models.WizardMilestoneBOEFirstCopy, Label: "Customs Duty Payment"},
	{Code: models.WizardActivityBOEFinalCopy, MilestoneKey: models.WizardMilestoneBOEFinalCopy, Label: "BOE Final Copy & Duty Calculation"},
	{Code: models.WizardActivityCargoRoutingAndDelivery, MilestoneKey: models.WizardMilestoneDeliveryWarehouse, Label: "Cargo Routing & Delivery"},
	{Code: models.WizardActivityExpensesEntry, MilestoneKey: models.WizardMilestoneExpenses, Label: "Expenses Entry"},
	{Code: models.WizardActivityTallyShipmentVouchers, MilestoneKey: models.WizardMilestoneTallyPrime, Label: "Tally Shipment Vouchers"},
	{Code: models.WizardActivityTallyExpenseVouchers, MilestoneKey: models.WizardMilestoneTallyPrime, Label: "Tally Expense Vouchers"},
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

// ChecklistProvider evaluates expected-vs-recorded/waived expense checklists for shipments.
type ChecklistProvider interface {
	GetShipmentExpenseChecklist(shipmentID string) (models.ShipmentExpenseChecklist, error)
	BuildChecklists(shipments []models.Shipment) (map[string]models.ShipmentExpenseChecklist, error)
}

// Service orchestrates the Shipment Clearance & Closure Wizard workflow, live canonical reconciliation,
// and resumable shipment queue queries.
type Service struct {
	db                *sql.DB
	shipRepo          *repositories.ShipmentRepository
	invRepo           *repositories.InvoiceRepository
	containerRepo     *repositories.ContainerRepository
	boeSvc            *boe.Service
	sec               *security.Service
	audit             *audit.Service
	attachmentsDir    string
	checklistProvider ChecklistProvider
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

// SetChecklistProvider wires the optional expense checklist provider used for freeze readiness evaluation.
func (s *Service) SetChecklistProvider(provider ChecklistProvider) {
	s.checklistProvider = provider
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

type tallyLogBrief struct {
	Status        string
	VoucherNumber string
}

type canonicalSnapshot struct {
	Shipment               models.Shipment
	Invoices               []models.WizardInvoiceRef
	BOE                    *models.WizardBOERef
	BOEAttachments         []models.BOEAttachment
	Containers             []models.ShipmentContainer
	Expenses               []models.WizardExpenseRef
	TotalExpensesPaise     int64
	Tally                  *models.WizardTallySummary
	TallyVoucherBlocked    bool
	TallyVoucherInProgress bool
	TallyVoucherReason     string
	TallyExpenseBlocked    bool
	TallyExpenseInProgress bool
	TallyExpenseReason     string
}

func nowTimestamp() string {
	return time.Now().UTC().Format("2006-01-02 15:04:05")
}

func localContainerTimestamp() string {
	return time.Now().Format("2006-01-02 15:04:05")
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
	voucherLogsByShip, err := s.loadTallyVoucherLogsGrouped("")
	if err != nil {
		return nil, err
	}
	expenseLogsByShip, err := s.loadTallyExpenseLogsGrouped("")
	if err != nil {
		return nil, err
	}

	var checklistsByShip map[string]models.ShipmentExpenseChecklist
	if s.checklistProvider != nil && len(items) > 0 {
		checklistsByShip, err = s.checklistProvider.BuildChecklists(items)
		if err != nil {
			return nil, err
		}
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
			boeDetailsByID,
			latestCalcByShip[sh.ID],
			attByBOE,
			attByCalc,
			containersByShip[sh.ID],
			expensesByShip[sh.ID],
			totalPaiseByShip[sh.ID],
			voucherLogsByShip[sh.ID],
			expenseLogsByShip[sh.ID],
		)

		reconciled := reconcileActivities(sh, wf.ID, activitiesByShip[sh.ID], snap)
		milestones := buildMilestones(reconciled)
		var chkPtr *models.ShipmentExpenseChecklist
		if c, ok := checklistsByShip[sh.ID]; ok {
			chkCopy := c
			chkPtr = &chkCopy
		}
		readiness := buildFreezeReadiness(sh, reconciled, chkPtr)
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
			ShipmentID:          sh.ID,
			WorkflowID:          wf.ID,
			SupplierID:          sh.SupplierID,
			SupplierName:        sh.SupplierName,
			InvoiceNumber:       sh.InvoiceNumber,
			InvoiceDate:         sh.InvoiceDate,
			InvoiceValue:        sh.InvoiceValue,
			InvoiceCurrency:     sh.InvoiceCurrency,
			ShipmentStatus:      sh.Status,
			CurrentStepKey:      currentStep,
			OverallStatus:       overallStatus,
			CompletedCount:      completedCount,
			OptionalCount:       optionalCount,
			BlockedCount:        blockedCount,
			PendingCount:        pendingCount,
			InProgressCount:     inProgressCount,
			TotalTrackedCount:   totalTracked,
			CompletionPercent:   completionPct,
			CompletedMilestones: completedMilestones,
			TotalMilestones:     len(canonicalMilestones),
			BENumber:            beNumber,
			BOEStage:            boeStage,
			InWarehouse:         inWarehouse,
			IsFrozen:            sh.IsFrozen,
			LastSyncedAt:        wf.LastSyncedAt,
		}

		if searchLower != "" && !matchesWizardSearch(summary, sh, searchLower) {
			continue
		}
		if !matchesQueueFilter(summary, statusFilter) {
			continue
		}
		out = append(out, summary)
	}
	return out, nil
}

// GetWizardState lazily provisions the shipment's workflow & 10 activity rows (if missing),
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

	var expenseChecklist *models.ShipmentExpenseChecklist
	if s.checklistProvider != nil {
		chk, chkErr := s.checklistProvider.GetShipmentExpenseChecklist(sh.ID)
		if chkErr != nil {
			return models.ShipmentWizardState{}, chkErr
		}
		expenseChecklist = &chk
	}

	reconciled := reconcileActivities(sh, wf.ID, persisted, snap)
	milestones := buildMilestones(reconciled)
	readiness := buildFreezeReadiness(sh, reconciled, expenseChecklist)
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
		BOE:                     snap.BOE,
		BOEAttachments:          snap.BOEAttachments,
		Containers:              snap.Containers,
		Expenses:                snap.Expenses,
		TotalExpensesPaise:      snap.TotalExpensesPaise,
		ExpenseChecklist:        expenseChecklist,
		Tally:                   snap.Tally,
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

	// Clean up retired activity rows from pre-existing workflows.
	for _, retiredCode := range []string{"FREIGHT_LINER_CHARGES", "DELIVERY_ORDER", "SUPPLIER_PAYMENT"} {
		if row, exists := persisted[retiredCode]; exists {
			if _, dErr := tx.Exec(`
				UPDATE shipment_clearance_activities
				SET deleted_at = ?, updated_at = ?, updated_by = ?
				WHERE id = ? AND deleted_at IS NULL`,
				now, now, nullIfBlank(userID), row.ID,
			); dErr != nil {
				return workflowRow{}, nil, fmt.Errorf("retire activity %s: %w", retiredCode, dErr)
			}
			delete(persisted, retiredCode)
		}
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

	voucherLogsByShip, err := s.loadTallyVoucherLogsGrouped(sh.ID)
	if err != nil {
		return canonicalSnapshot{}, err
	}
	expenseLogsByShip, err := s.loadTallyExpenseLogsGrouped(sh.ID)
	if err != nil {
		return canonicalSnapshot{}, err
	}
	applyTallySnapshot(&snap, voucherLogsByShip[sh.ID], expenseLogsByShip[sh.ID])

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
	boeDetailsByID map[string]boeDetailRow,
	latestCalc boeCalcRow,
	attByBOE map[string][]models.BOEAttachment,
	attByCalc map[string][]models.BOEAttachment,
	containers []models.ShipmentContainer,
	expenses []models.WizardExpenseRef,
	totalExpensesPaise int64,
	voucherLogs map[string]tallyLogBrief,
	expenseLogs map[string]map[string]tallyLogBrief,
) canonicalSnapshot {
	if invRefs == nil {
		invRefs = []models.WizardInvoiceRef{}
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

	snap := canonicalSnapshot{
		Shipment:           sh,
		Invoices:           invRefs,
		BOE:                boeRef,
		BOEAttachments:     attachments,
		Containers:         containers,
		Expenses:           expenses,
		TotalExpensesPaise: totalExpensesPaise,
	}
	applyTallySnapshot(&snap, voucherLogs, expenseLogs)
	return snap
}

const tallyActiveLockOrderExpr = `CASE WHEN status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT','MANUAL_DONE') THEN 0 WHEN status = 'XML_EXPORTED' THEN 1 ELSE 2 END ASC, pushed_at DESC, rowid DESC`

func (s *Service) loadTallyVoucherLogsGrouped(shipmentID string) (map[string]map[string]tallyLogBrief, error) {
	cleanID := strings.TrimSpace(shipmentID)
	where := ""
	var args []any
	if cleanID != "" {
		where = "WHERE shipment_id = ?"
		args = append(args, cleanID)
	}
	query := fmt.Sprintf(`
		SELECT shipment_id, entry_kind, status, COALESCE(tally_voucher_number, '')
		FROM (
			SELECT shipment_id, entry_kind, status, tally_voucher_number,
			       ROW_NUMBER() OVER (
			           PARTITION BY shipment_id, entry_kind
			           ORDER BY %s
			       ) AS rn
			FROM tally_voucher_logs
			%s
		)
		WHERE rn = 1`, tallyActiveLockOrderExpr, where)

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("query tally_voucher_logs: %w", err)
	}
	defer rows.Close()

	out := make(map[string]map[string]tallyLogBrief)
	for rows.Next() {
		var sid, kind string
		var b tallyLogBrief
		if err := rows.Scan(&sid, &kind, &b.Status, &b.VoucherNumber); err != nil {
			return nil, err
		}
		if out[sid] == nil {
			out[sid] = make(map[string]tallyLogBrief, 2)
		}
		out[sid][strings.ToUpper(strings.TrimSpace(kind))] = b
	}
	return out, rows.Err()
}

func (s *Service) loadTallyExpenseLogsGrouped(shipmentID string) (map[string]map[string]map[string]tallyLogBrief, error) {
	cleanID := strings.TrimSpace(shipmentID)
	where := "WHERE ei.deleted_at IS NULL"
	var args []any
	if cleanID != "" {
		where += " AND ei.shipment_id = ?"
		args = append(args, cleanID)
	}
	query := fmt.Sprintf(`
		SELECT shipment_id, expense_invoice_id, entry_kind, status, COALESCE(tally_voucher_number, '')
		FROM (
			SELECT ei.shipment_id, l.expense_invoice_id, l.entry_kind, l.status, l.tally_voucher_number,
			       ROW_NUMBER() OVER (
			           PARTITION BY l.expense_invoice_id, l.entry_kind
			           ORDER BY CASE WHEN l.status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT','MANUAL_DONE') THEN 0 WHEN l.status = 'XML_EXPORTED' THEN 1 ELSE 2 END ASC, l.pushed_at DESC, l.rowid DESC
			       ) AS rn
			FROM tally_expense_logs l
			JOIN expense_invoices ei ON ei.id = l.expense_invoice_id
			%s
		)
		WHERE rn = 1`, where)

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("query tally_expense_logs: %w", err)
	}
	defer rows.Close()

	out := make(map[string]map[string]map[string]tallyLogBrief)
	for rows.Next() {
		var sid, expID, kind string
		var b tallyLogBrief
		if err := rows.Scan(&sid, &expID, &kind, &b.Status, &b.VoucherNumber); err != nil {
			return nil, err
		}
		if out[sid] == nil {
			out[sid] = make(map[string]map[string]tallyLogBrief)
		}
		if out[sid][expID] == nil {
			out[sid][expID] = make(map[string]tallyLogBrief, 2)
		}
		out[sid][expID][strings.ToUpper(strings.TrimSpace(kind))] = b
	}
	return out, rows.Err()
}

func isTallyFinishedStatus(st string) bool {
	return st == "PUSHED" || st == "MANUAL_DONE"
}

func isTallyAttentionStatus(st string) bool {
	return st == "UNKNOWN" || st == "INCIDENT"
}

func isTallyInProgressStatus(st string) bool {
	switch st {
	case "PUSHED", "MANUAL_DONE", "XML_EXPORTED", "PUSHING", "FAILED":
		return true
	default:
		return false
	}
}

func applyTallySnapshot(
	snap *canonicalSnapshot,
	voucherLogs map[string]tallyLogBrief,
	expenseLogs map[string]map[string]tallyLogBrief,
) {
	invLog := voucherLogs["INVOICE"]
	boeLog := voucherLogs["BOE"]

	summary := &models.WizardTallySummary{
		InvoiceStatus:        invLog.Status,
		InvoiceVoucherNumber: invLog.VoucherNumber,
		BOEStatus:            boeLog.Status,
		BOEVoucherNumber:     boeLog.VoucherNumber,
	}

	var voucherBlockedReasons []string
	if isTallyAttentionStatus(invLog.Status) {
		voucherBlockedReasons = append(voucherBlockedReasons, fmt.Sprintf("Invoice voucher is %s in Tally", invLog.Status))
	}
	if isTallyAttentionStatus(boeLog.Status) {
		voucherBlockedReasons = append(voucherBlockedReasons, fmt.Sprintf("BOE voucher is %s in Tally", boeLog.Status))
	}
	snap.TallyVoucherBlocked = len(voucherBlockedReasons) > 0
	snap.TallyVoucherReason = strings.Join(voucherBlockedReasons, "; ")
	snap.TallyVoucherInProgress = isTallyInProgressStatus(invLog.Status) || isTallyInProgressStatus(boeLog.Status)

	var expBlockedReasons []string
	for _, exp := range snap.Expenses {
		logs := expenseLogs[exp.ID]
		requiredKinds := []string{"EXPENSE_BILL"}
		if exp.IsPaidByClearingAgent {
			requiredKinds = append(requiredKinds, "EXPENSE_CHA_REIMB")
		}
		for _, kind := range requiredKinds {
			summary.TotalExpenseVouchers++
			st := logs[kind].Status
			if isTallyFinishedStatus(st) {
				summary.CompletedExpenseVouchers++
				snap.TallyExpenseInProgress = true
			} else if st == "XML_EXPORTED" {
				summary.ExportedExpenseVouchers++
				snap.TallyExpenseInProgress = true
			} else if isTallyAttentionStatus(st) {
				summary.AttentionExpenseVouchers++
				snap.TallyExpenseBlocked = true
				expBlockedReasons = append(expBlockedReasons, fmt.Sprintf("%s (%s) is %s", exp.InvoiceNo, kind, st))
			} else if isTallyInProgressStatus(st) {
				snap.TallyExpenseInProgress = true
			}
		}
	}
	snap.TallyExpenseReason = strings.Join(expBlockedReasons, "; ")
	snap.Tally = summary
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
		} else if derived == models.WizardStatusBlocked {
			blockerReason = deriveActivityBlockerReason(def.Code, snap)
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

	case models.WizardActivityTallyShipmentVouchers:
		if snap.TallyVoucherBlocked {
			return models.WizardStatusBlocked
		}
		if snap.Tally != nil && isTallyFinishedStatus(snap.Tally.InvoiceStatus) && isTallyFinishedStatus(snap.Tally.BOEStatus) {
			return models.WizardStatusCompleted
		}
		if snap.TallyVoucherInProgress {
			return models.WizardStatusInProgress
		}
		return models.WizardStatusPending

	case models.WizardActivityTallyExpenseVouchers:
		if len(snap.Expenses) == 0 {
			return models.WizardStatusPending
		}
		if snap.TallyExpenseBlocked {
			return models.WizardStatusBlocked
		}
		if snap.Tally != nil && snap.Tally.TotalExpenseVouchers > 0 && snap.Tally.CompletedExpenseVouchers == snap.Tally.TotalExpenseVouchers {
			return models.WizardStatusCompleted
		}
		if snap.TallyExpenseInProgress {
			return models.WizardStatusInProgress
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

func deriveActivityBlockerReason(code string, snap canonicalSnapshot) string {
	switch code {
	case models.WizardActivityTallyShipmentVouchers:
		return snap.TallyVoucherReason
	case models.WizardActivityTallyExpenseVouchers:
		return snap.TallyExpenseReason
	default:
		return ""
	}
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

func buildFreezeReadiness(sh models.Shipment, activities []models.WizardActivityState, checklist *models.ShipmentExpenseChecklist) models.FreezeReadinessReport {
	rep := models.FreezeReadinessReport{
		ShipmentID:              sh.ID,
		IsFrozen:                sh.IsFrozen,
		PendingItems:            make([]models.WizardActivityState, 0),
		BlockedItems:            make([]models.WizardActivityState, 0),
		ExcludedInformational:   make([]string, 0),
		MissingRequiredExpenses: make([]string, 0),
		ExpenseCriteriaWarnings: make([]string, 0),
	}

	for _, act := range activities {
		if act.IsInformational {
			rep.ExcludedInformational = append(rep.ExcludedInformational, act.ActivityCode)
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

	if checklist != nil {
		if len(checklist.MissingRequiredNames) > 0 {
			rep.MissingRequiredExpenses = append(rep.MissingRequiredExpenses, checklist.MissingRequiredNames...)
		}
		if len(checklist.CriteriaWarnings) > 0 {
			rep.ExpenseCriteriaWarnings = append(rep.ExpenseCriteriaWarnings, checklist.CriteriaWarnings...)
		}
	}

	rep.RequiresOverride = len(rep.PendingItems) > 0 ||
		len(rep.BlockedItems) > 0 ||
		len(rep.MissingRequiredExpenses) > 0 ||
		len(rep.ExpenseCriteriaWarnings) > 0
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
	}
	for _, f := range fields {
		if strings.Contains(strings.ToLower(f), q) {
			return true
		}
	}
	return false
}

func matchesQueueFilter(sum models.ShipmentWizardSummary, statusFilter string) bool {
	if statusFilter == "" {
		return true
	}
	switch statusFilter {
	case "in_progress":
		return sum.OverallStatus == models.WizardOverallInProgress
	case "in_warehouse":
		return sum.InWarehouse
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

var allowedWizardShipmentStatuses = map[string]string{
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

// SaveStepInvoiceHeader creates a new shipment (when shipmentId is empty) or updates Milestone 1
// supplier invoice header fields on an existing non-frozen shipment.
func (s *Service) SaveStepInvoiceHeader(req models.SaveWizardInvoiceHeaderRequest) (models.ShipmentWizardState, error) {
	sess, err := s.requirePerm(security.PermDataWrite)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	supplierID := strings.TrimSpace(req.SupplierID)
	if supplierID == "" && strings.TrimSpace(req.SupplierName) != "" {
		resolved, rErr := s.resolveSupplierIDByName(req.SupplierName)
		if rErr != nil {
			return models.ShipmentWizardState{}, rErr
		}
		supplierID = resolved
	}
	if supplierID == "" {
		return models.ShipmentWizardState{}, errors.New("supplierId is required")
	}
	var supCount int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM suppliers WHERE id = ? AND deleted_at IS NULL`, supplierID).Scan(&supCount); err != nil {
		return models.ShipmentWizardState{}, err
	}
	if supCount == 0 {
		return models.ShipmentWizardState{}, fmt.Errorf("supplier %q not found", supplierID)
	}

	invoiceNumber := strings.TrimSpace(req.InvoiceNumber)
	if invoiceNumber == "" {
		return models.ShipmentWizardState{}, errors.New("invoiceNumber is required")
	}
	invoiceDate, err := validation.NormalizeDate(req.InvoiceDate)
	if err != nil || invoiceDate == "" {
		return models.ShipmentWizardState{}, errors.New("valid invoiceDate is required")
	}
	if req.InvoiceValue < 0 {
		return models.ShipmentWizardState{}, errors.New("invoiceValue cannot be negative")
	}

	goodsCategory := strings.TrimSpace(req.GoodsCategory)
	if goodsCategory == "" {
		goodsCategory = "General"
	}
	invoiceCurrency := strings.ToUpper(strings.TrimSpace(req.InvoiceCurrency))
	if invoiceCurrency == "" {
		invoiceCurrency = "USD"
	}
	incoterm := strings.ToUpper(strings.TrimSpace(req.Incoterm))
	if incoterm == "" {
		incoterm = "CIF"
	}

	rawStatus := strings.ToLower(strings.TrimSpace(req.Status))
	var normStatus string
	if rawStatus != "" {
		canon, ok := allowedWizardShipmentStatuses[rawStatus]
		if !ok {
			return models.ShipmentWizardState{}, fmt.Errorf("invalid shipment status %q", req.Status)
		}
		normStatus = canon
	}

	cleanID := strings.TrimSpace(req.ShipmentID)
	now := nowTimestamp()
	createdAt := time.Now().UTC().Format(time.RFC3339)

	if cleanID == "" {
		if dup, dupErr := s.shipRepo.FindDuplicate(supplierID, invoiceNumber, ""); dupErr != nil {
			return models.ShipmentWizardState{}, dupErr
		} else if dup != nil {
			return models.ShipmentWizardState{}, fmt.Errorf("duplicate shipment detected: invoice %q already exists for supplier %s (%s)", invoiceNumber, dup.SupplierName, dup.ID)
		}
		if normStatus == "" {
			normStatus = "docs-rcvd"
		}
		nextID, idErr := s.shipRepo.NextID()
		if idErr != nil {
			return models.ShipmentWizardState{}, idErr
		}
		cleanID = nextID

		err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
			if _, iErr := tx.Exec(`
				INSERT INTO shipments (
					id, supplier_id, invoice_number, invoice_date, goods_category,
					invoice_value, invoice_currency, incoterm,
					do_status, freight_liner_charge_status,
					status, is_frozen, created_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'PENDING', 'PENDING', ?, 0, ?)`,
				cleanID, supplierID, invoiceNumber, invoiceDate, goodsCategory,
				req.InvoiceValue, invoiceCurrency, incoterm, normStatus, createdAt,
			); iErr != nil {
				return fmt.Errorf("insert shipment %s: %w", cleanID, iErr)
			}
			wf, _, provErr := s.ensureWorkflowTx(tx, cleanID, sess.UserID)
			if provErr != nil {
				return provErr
			}
			if s.audit != nil {
				after := map[string]any{
					"id":              cleanID,
					"supplierId":      supplierID,
					"invoiceNumber":   invoiceNumber,
					"invoiceDate":     invoiceDate,
					"goodsCategory":   goodsCategory,
					"invoiceValue":    req.InvoiceValue,
					"invoiceCurrency": invoiceCurrency,
					"incoterm":        incoterm,
					"status":          normStatus,
					"workflowId":      wf.ID,
				}
				if aErr := s.audit.RecordTableAuditTx(tx, "shipments", cleanID, "INSERT", sess.UserID, nil, after, map[string]any{"source": "shipment_wizard"}); aErr != nil {
					return aErr
				}
			}
			return nil
		})
		if err != nil {
			return models.ShipmentWizardState{}, err
		}
	} else {
		before, getErr := s.shipRepo.GetByID(cleanID)
		if getErr != nil {
			return models.ShipmentWizardState{}, getErr
		}
		if before.IsFrozen {
			return models.ShipmentWizardState{}, fmt.Errorf("shipment %s is frozen and cannot be modified", before.ID)
		}
		if dup, dupErr := s.shipRepo.FindDuplicate(supplierID, invoiceNumber, cleanID); dupErr != nil {
			return models.ShipmentWizardState{}, dupErr
		} else if dup != nil {
			return models.ShipmentWizardState{}, fmt.Errorf("duplicate shipment detected: invoice %q already belongs to shipment %s (%s)", invoiceNumber, dup.ID, dup.SupplierName)
		}
		if normStatus == "" {
			normStatus = before.Status
			if normStatus == "" {
				normStatus = "docs-rcvd"
			}
		}

		err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
			wf, _, provErr := s.ensureWorkflowTx(tx, cleanID, sess.UserID)
			if provErr != nil {
				return provErr
			}
			if _, uErr := tx.Exec(`
				UPDATE shipments
				SET supplier_id = ?, invoice_number = ?, invoice_date = ?,
				    goods_category = ?, invoice_value = ?, invoice_currency = ?,
				    incoterm = ?, status = ?
				WHERE id = ? AND deleted_at IS NULL`,
				supplierID, invoiceNumber, invoiceDate,
				goodsCategory, req.InvoiceValue, invoiceCurrency,
				incoterm, normStatus, cleanID,
			); uErr != nil {
				return fmt.Errorf("update shipment invoice header %s: %w", cleanID, uErr)
			}
			if tErr := touchWorkflowSyncTx(tx, wf.ID, sess.UserID, now); tErr != nil {
				return tErr
			}
			if s.audit != nil {
				after := map[string]any{
					"id":              cleanID,
					"supplierId":      supplierID,
					"invoiceNumber":   invoiceNumber,
					"invoiceDate":     invoiceDate,
					"goodsCategory":   goodsCategory,
					"invoiceValue":    req.InvoiceValue,
					"invoiceCurrency": invoiceCurrency,
					"incoterm":        incoterm,
					"status":          normStatus,
				}
				if aErr := s.audit.RecordTableAuditTx(tx, "shipments", cleanID, "UPDATE", sess.UserID, before, after, map[string]any{"source": "shipment_wizard", "step": models.WizardMilestoneReceivedInvoice}); aErr != nil {
					return aErr
				}
			}
			return nil
		})
		if err != nil {
			return models.ShipmentWizardState{}, err
		}
	}

	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "shipment_wizard.save_invoice_header", "shipment", cleanID, "SUCCESS", "INFO", map[string]any{
			"shipmentId":    cleanID,
			"invoiceNumber": invoiceNumber,
		})
	}
	return s.GetWizardState(cleanID)
}

// SaveStepBLAWB updates Milestone 2 BL/AWB, forwarder, vessel, transit dates, and upserts containers
// without deleting existing container movement history.
func (s *Service) SaveStepBLAWB(req models.SaveWizardBLAWBRequest) (models.ShipmentWizardState, error) {
	sess, err := s.requirePerm(security.PermDataWrite)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	cleanID := strings.TrimSpace(req.ShipmentID)
	before, err := s.shipRepo.GetByID(cleanID)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}
	if before.IsFrozen {
		return models.ShipmentWizardState{}, fmt.Errorf("shipment %s is frozen and cannot be modified", before.ID)
	}
	if req.GrossWeightKg < 0 {
		return models.ShipmentWizardState{}, errors.New("grossWeightKg cannot be negative")
	}

	for _, ptr := range []*string{
		&req.BLAWBDate,
		&req.ETD,
		&req.ETA,
		&req.PlannedETD,
		&req.ActualETD,
		&req.PlannedETA,
		&req.RevisedETA,
		&req.ActualETA,
		&req.VesselDischargeDate,
	} {
		norm, dErr := validation.NormalizeDate(*ptr)
		if dErr != nil {
			return models.ShipmentWizardState{}, dErr
		}
		*ptr = norm
	}

	plannedETD := req.PlannedETD
	if plannedETD == "" {
		plannedETD = req.ETD
	}
	legacyETD := req.ETD
	if legacyETD == "" {
		legacyETD = plannedETD
	}
	plannedETA := req.PlannedETA
	if plannedETA == "" {
		plannedETA = req.ETA
	}
	legacyETA := req.ETA
	if legacyETA == "" {
		legacyETA = plannedETA
	}

	blNumber := strings.TrimSpace(req.BLAWBNumber)
	forwarder := strings.TrimSpace(req.ForwarderName)
	vessel := strings.TrimSpace(req.VesselName)
	mode := strings.TrimSpace(req.ShipmentMode)
	shipType := strings.TrimSpace(req.ShipmentType)
	contSummary := strings.TrimSpace(req.ContainerNumber)

	newStatus := before.Status
	curLower := strings.ToLower(strings.TrimSpace(before.Status))
	if (curLower == "" || curLower == "docs-rcvd" || curLower == "docu-received") &&
		(blNumber != "" || legacyETD != "" || req.ActualETD != "") {
		newStatus = "in-transit"
	}

	now := nowTimestamp()
	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		wf, persisted, provErr := s.ensureWorkflowTx(tx, cleanID, sess.UserID)
		if provErr != nil {
			return provErr
		}

		if len(req.Containers) > 0 {
			summary, cErr := upsertWizardContainersTx(tx, cleanID, req.Containers, localContainerTimestamp())
			if cErr != nil {
				return cErr
			}
			if summary != "" {
				contSummary = summary
			}
		} else if contSummary == "" {
			summary, cErr := loadContainerSummaryTx(tx, cleanID)
			if cErr != nil {
				return cErr
			}
			if summary != "" {
				contSummary = summary
			}
		}

		if _, uErr := tx.Exec(`
			UPDATE shipments
			SET shipment_mode = ?, shipment_type = ?, bl_awb_number = ?, bl_awb_date = ?,
			    forwarder_name = ?, vessel_name = ?, container_number = ?, gross_weight_kg = ?,
			    etd = ?, eta = ?, planned_etd = ?, actual_etd = ?,
			    planned_eta = ?, revised_eta = ?, actual_eta = ?, vessel_discharge_date = ?,
			    status = ?
			WHERE id = ? AND deleted_at IS NULL`,
			nullIfBlank(mode), nullIfBlank(shipType), nullIfBlank(blNumber), nullIfBlank(req.BLAWBDate),
			forwarder, nullIfBlank(vessel), nullIfBlank(contSummary), req.GrossWeightKg,
			nullIfBlank(legacyETD), nullIfBlank(legacyETA), nullIfBlank(plannedETD), nullIfBlank(req.ActualETD),
			nullIfBlank(plannedETA), nullIfBlank(req.RevisedETA), nullIfBlank(req.ActualETA), nullIfBlank(req.VesselDischargeDate),
			newStatus, cleanID,
		); uErr != nil {
			return fmt.Errorf("update shipment BL/AWB %s: %w", cleanID, uErr)
		}

		if err := clearActivityPinTx(tx, persisted, models.WizardActivityBLAWBDetails, sess.UserID, now); err != nil {
			return err
		}
		if tErr := touchWorkflowSyncTx(tx, wf.ID, sess.UserID, now); tErr != nil {
			return tErr
		}
		if s.audit != nil {
			after := map[string]any{
				"shipmentMode":        mode,
				"shipmentType":        shipType,
				"blAwbNumber":         blNumber,
				"blAwbDate":           req.BLAWBDate,
				"forwarderName":       forwarder,
				"vesselName":          vessel,
				"containerNumber":     contSummary,
				"grossWeightKg":       req.GrossWeightKg,
				"etd":                 legacyETD,
				"eta":                 legacyETA,
				"status":              newStatus,
				"upsertedContainers":  len(req.Containers),
			}
			if aErr := s.audit.RecordTableAuditTx(tx, "shipments", cleanID, "UPDATE", sess.UserID, before, after, map[string]any{"source": "shipment_wizard", "step": models.WizardMilestoneBLAWB}); aErr != nil {
				return aErr
			}
		}
		return nil
	})
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "shipment_wizard.save_bl_awb", "shipment", cleanID, "SUCCESS", "INFO", map[string]any{
			"shipmentId":  cleanID,
			"blAwbNumber": blNumber,
			"containers":  len(req.Containers),
		})
	}
	return s.GetWizardState(cleanID)
}

// SaveStepBOEFirstCopy creates or links a strict 1:1 boe_details record (boe_stage='FIRST_COPY')
// requiring only BE Number & BE Date, sets shipments.boe_id, and transitions shipment status to customs-clearance.
func (s *Service) SaveStepBOEFirstCopy(req models.SaveWizardBOEFirstCopyRequest) (models.ShipmentWizardState, error) {
	sess, err := s.requirePerm(security.PermDataWrite)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	cleanID := strings.TrimSpace(req.ShipmentID)
	sh, err := s.shipRepo.GetByID(cleanID)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}
	if sh.IsFrozen {
		return models.ShipmentWizardState{}, fmt.Errorf("shipment %s is frozen and cannot be modified", sh.ID)
	}

	reqBOEID := strings.TrimSpace(req.BOEID)
	beNumber := strings.TrimSpace(req.BENumber)
	beDate, err := validation.NormalizeDate(req.BEDate)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}
	firstCopyDate, err := validation.NormalizeDate(req.FirstCopyDate)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}
	if firstCopyDate == "" && beDate != "" {
		firstCopyDate = beDate
	}
	if reqBOEID == "" || beNumber != "" || beDate != "" {
		if beNumber == "" {
			return models.ShipmentWizardState{}, errors.New("beNumber is required")
		}
		if beDate == "" {
			return models.ShipmentWizardState{}, errors.New("valid beDate is required")
		}
	}

	var linkedBOEID string
	now := nowTimestamp()
	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		wf, _, provErr := s.ensureWorkflowTx(tx, sh.ID, sess.UserID)
		if provErr != nil {
			return provErr
		}

		boeID, boeErr := s.upsertBOEForShipmentTx(tx, boeUpsertParams{
			Shipment:      sh,
			ReqBOEID:      reqBOEID,
			BENumber:      beNumber,
			BEDate:        beDate,
			Location:      strings.TrimSpace(req.Location),
			CHAName:       strings.TrimSpace(req.CHAName),
			FirstCopyDate: firstCopyDate,
			TargetStage:   "FIRST_COPY",
			UserID:        sess.UserID,
		})
		if boeErr != nil {
			return boeErr
		}
		linkedBOEID = boeID
		if sErr := calcsync.SyncBOETx(tx, boeID, rodtepOperator(sess), "BOE first copy saved"); sErr != nil {
			return sErr
		}

		if tErr := touchWorkflowSyncTx(tx, wf.ID, sess.UserID, now); tErr != nil {
			return tErr
		}
		return nil
	})
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "shipment_wizard.save_boe_first_copy", "boe_details", linkedBOEID, "SUCCESS", "INFO", map[string]any{
			"shipmentId": sh.ID,
			"boeId":      linkedBOEID,
			"beNumber":   beNumber,
			"beDate":     beDate,
		})
	}
	return s.GetWizardState(sh.ID)
}

// rodtepOperator maps the wizard session to the RoDTEP sync operator.
func rodtepOperator(sess security.SessionInfo) calcsync.Operator {
	return calcsync.Operator{UserID: sess.UserID, Name: sess.Username}
}

// UnlinkBOE clears the 1:1 BOE reference on shipments.boe_id and active boe_calculations.boe_id
// for a non-frozen shipment without deleting the underlying boe_details record.
func (s *Service) UnlinkBOE(shipmentID string) (models.ShipmentWizardState, error) {
	sess, err := s.requirePerm(security.PermDataWrite)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	cleanID := strings.TrimSpace(shipmentID)
	sh, err := s.shipRepo.GetByID(cleanID)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}
	if sh.IsFrozen {
		return models.ShipmentWizardState{}, fmt.Errorf("shipment %s is frozen and cannot be modified", sh.ID)
	}

	now := nowTimestamp()
	prevBOEID := sh.BOEID
	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		wf, _, provErr := s.ensureWorkflowTx(tx, sh.ID, sess.UserID)
		if provErr != nil {
			return provErr
		}

		if prevBOEID == "" {
			_ = tx.QueryRow(`
				SELECT COALESCE(boe_id, '')
				FROM boe_calculations
				WHERE shipment_id = ? AND deleted_at IS NULL AND COALESCE(boe_id, '') != ''
				ORDER BY created_at DESC, id DESC
				LIMIT 1`, sh.ID).Scan(&prevBOEID)
		}

		if _, uErr := tx.Exec(`UPDATE shipments SET boe_id = NULL WHERE id = ? AND deleted_at IS NULL`, sh.ID); uErr != nil {
			return fmt.Errorf("clear shipments.boe_id: %w", uErr)
		}
		if _, uErr := tx.Exec(`UPDATE boe_calculations SET boe_id = NULL WHERE shipment_id = ? AND deleted_at IS NULL`, sh.ID); uErr != nil {
			return fmt.Errorf("clear boe_calculations.boe_id: %w", uErr)
		}
		// Release / reverse RoDTEP holds that the calculation's scrip entries placed on the BOE.
		if sErr := calcsync.SyncBOETx(tx, prevBOEID, rodtepOperator(sess), "BOE unlinked from shipment"); sErr != nil {
			return sErr
		}
		if tErr := touchWorkflowSyncTx(tx, wf.ID, sess.UserID, now); tErr != nil {
			return tErr
		}
		if s.audit != nil {
			if aErr := s.audit.RecordTableAuditTx(
				tx,
				"shipments",
				sh.ID,
				"UPDATE",
				sess.UserID,
				map[string]any{"boeId": prevBOEID},
				map[string]any{"boeId": ""},
				map[string]any{"source": "shipment_wizard", "action": "unlink_boe"},
			); aErr != nil {
				return aErr
			}
		}
		return nil
	})
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "shipment_wizard.unlink_boe", "shipment", sh.ID, "SUCCESS", "INFO", map[string]any{
			"shipmentId":    sh.ID,
			"previousBoeId": prevBOEID,
		})
	}
	return s.GetWizardState(sh.ID)
}

// SaveStepDutyPayment records Milestone 3 customs duty payment fields on the linked boe_details row.
func (s *Service) SaveStepDutyPayment(req models.SaveWizardDutyPaymentRequest) (models.ShipmentWizardState, error) {
	sess, err := s.requirePerm(security.PermDataWrite)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	cleanID := strings.TrimSpace(req.ShipmentID)
	sh, err := s.shipRepo.GetByID(cleanID)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}
	if sh.IsFrozen {
		return models.ShipmentWizardState{}, fmt.Errorf("shipment %s is frozen and cannot be modified", sh.ID)
	}
	if req.DutyPaid < 0 {
		return models.ShipmentWizardState{}, errors.New("dutyPaid cannot be negative")
	}
	payDate, err := validation.NormalizeDate(req.PaymentDate)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	challan := strings.TrimSpace(req.ChallanNumber)
	refID := strings.TrimSpace(req.RefID)
	txnID := strings.TrimSpace(req.TransactionID)
	targetBOEID := strings.TrimSpace(req.BOEID)
	now := nowTimestamp()

	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		wf, persisted, provErr := s.ensureWorkflowTx(tx, sh.ID, sess.UserID)
		if provErr != nil {
			return provErr
		}
		existingBOEID, resolveErr := resolveShipmentBOEIDTx(tx, sh)
		if resolveErr != nil {
			return resolveErr
		}
		if targetBOEID == "" {
			targetBOEID = existingBOEID
		} else if existingBOEID != "" && targetBOEID != existingBOEID {
			return fmt.Errorf(
				"shipment %s is already linked to BOE %s; call UnlinkBOE before recording duty payment for BOE %s",
				sh.ID, existingBOEID, targetBOEID,
			)
		}
		if targetBOEID == "" {
			return fmt.Errorf("no BOE linked to shipment %s; save BOE First Copy before recording duty payment", sh.ID)
		}
		if bErr := repositories.EnsureActiveBOEAvailable(tx, targetBOEID, sh.ID); bErr != nil {
			return bErr
		}

		before, getErr := loadBOEDetailTx(tx, targetBOEID)
		if getErr != nil {
			return getErr
		}

		if _, uErr := tx.Exec(`
			UPDATE boe_details
			SET payment_date = ?, duty_paid = ?, challan_number = ?, ref_id = ?, transaction_id = ?
			WHERE id = ? AND deleted_at IS NULL`,
			nullIfBlank(payDate), req.DutyPaid, nullIfBlank(challan), nullIfBlank(refID), nullIfBlank(txnID), targetBOEID,
		); uErr != nil {
			return fmt.Errorf("update BOE duty payment %s: %w", targetBOEID, uErr)
		}
		if sh.BOEID == "" {
			if _, sErr := tx.Exec(`UPDATE shipments SET boe_id = ? WHERE id = ? AND deleted_at IS NULL`, targetBOEID, sh.ID); sErr != nil {
				return sErr
			}
			if _, cErr := tx.Exec(`UPDATE boe_calculations SET boe_id = ? WHERE shipment_id = ? AND deleted_at IS NULL AND COALESCE(boe_id, '') = ''`, targetBOEID, sh.ID); cErr != nil {
				return cErr
			}
		}
		if sErr := calcsync.SyncBOETx(tx, targetBOEID, rodtepOperator(sess), "customs duty payment recorded"); sErr != nil {
			return sErr
		}
		if err := clearActivityPinTx(tx, persisted, models.WizardActivityCustomsDutyPayment, sess.UserID, now); err != nil {
			return err
		}
		if tErr := touchWorkflowSyncTx(tx, wf.ID, sess.UserID, now); tErr != nil {
			return tErr
		}
		if s.audit != nil {
			after, aLoadErr := loadBOEDetailTx(tx, targetBOEID)
			if aLoadErr == nil {
				if aErr := s.audit.RecordTableAuditTx(tx, "boe_details", targetBOEID, "UPDATE", sess.UserID, before, after, map[string]any{"source": "shipment_wizard", "step": models.WizardActivityCustomsDutyPayment}); aErr != nil {
					return aErr
				}
			}
		}
		return nil
	})
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "shipment_wizard.save_duty_payment", "boe_details", targetBOEID, "SUCCESS", "INFO", map[string]any{
			"shipmentId":    sh.ID,
			"boeId":         targetBOEID,
			"dutyPaid":      req.DutyPaid,
			"challanNumber": challan,
		})
	}
	return s.GetWizardState(sh.ID)
}

// SaveStepBOEFinalCopy promotes the linked BOE to FINAL_COPY, persists Final Copy & OOC dates,
// and syncs shipments.customs_ooc_date.
func (s *Service) SaveStepBOEFinalCopy(req models.SaveWizardBOEFinalCopyRequest) (models.ShipmentWizardState, error) {
	sess, err := s.requirePerm(security.PermDataWrite)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	cleanID := strings.TrimSpace(req.ShipmentID)
	sh, err := s.shipRepo.GetByID(cleanID)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}
	if sh.IsFrozen {
		return models.ShipmentWizardState{}, fmt.Errorf("shipment %s is frozen and cannot be modified", sh.ID)
	}

	beDate, err := validation.NormalizeDate(req.BEDate)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}
	finalCopyDate, err := validation.NormalizeDate(req.FinalCopyDate)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}
	oocDate, err := validation.NormalizeDate(req.OOCDate)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}
	if finalCopyDate == "" && oocDate != "" {
		finalCopyDate = oocDate
	}
	if req.TotalAssessmentValue != nil && *req.TotalAssessmentValue < 0 {
		return models.ShipmentWizardState{}, errors.New("totalAssessmentValue cannot be negative")
	}
	if req.DutyAmount != nil && *req.DutyAmount < 0 {
		return models.ShipmentWizardState{}, errors.New("dutyAmount cannot be negative")
	}

	var linkedBOEID string
	now := nowTimestamp()
	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		wf, persisted, provErr := s.ensureWorkflowTx(tx, sh.ID, sess.UserID)
		if provErr != nil {
			return provErr
		}

		boeID, boeErr := s.upsertBOEForShipmentTx(tx, boeUpsertParams{
			Shipment:             sh,
			ReqBOEID:             strings.TrimSpace(req.BOEID),
			BENumber:             strings.TrimSpace(req.BENumber),
			BEDate:               beDate,
			Location:             strings.TrimSpace(req.Location),
			FinalCopyDate:        finalCopyDate,
			OOCDate:              oocDate,
			TotalAssessmentValue: req.TotalAssessmentValue,
			DutyAmount:           req.DutyAmount,
			TargetStage:          "FINAL_COPY",
			UserID:               sess.UserID,
		})
		if boeErr != nil {
			return boeErr
		}
		linkedBOEID = boeID
		if sErr := calcsync.SyncBOETx(tx, boeID, rodtepOperator(sess), "BOE final copy / OOC saved"); sErr != nil {
			return sErr
		}

		if err := clearActivityPinTx(tx, persisted, models.WizardActivityBOEFinalCopy, sess.UserID, now); err != nil {
			return err
		}
		if tErr := touchWorkflowSyncTx(tx, wf.ID, sess.UserID, now); tErr != nil {
			return tErr
		}
		return nil
	})
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "shipment_wizard.save_boe_final_copy", "boe_details", linkedBOEID, "SUCCESS", "INFO", map[string]any{
			"shipmentId":    sh.ID,
			"boeId":         linkedBOEID,
			"finalCopyDate": finalCopyDate,
			"oocDate":       oocDate,
		})
	}
	return s.GetWizardState(sh.ID)
}

// SaveStepDeliveryOrWarehouse executes Milestone 5 Direct Delivery, Move to Warehouse (auto-provisioning
// LOT-<id>-01 for LCL/Air shipments without containers), or Dispatch from Warehouse via ContainerRepository.ProcessMovement.
func (s *Service) SaveStepDeliveryOrWarehouse(req models.SaveWizardDeliveryRequest) (models.ShipmentWizardState, error) {
	sess, err := s.requirePerm(security.PermDataWrite)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	cleanID := strings.TrimSpace(req.ShipmentID)
	sh, err := s.shipRepo.GetByID(cleanID)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}
	if sh.IsFrozen {
		return models.ShipmentWizardState{}, fmt.Errorf("shipment %s is frozen and cannot be modified", sh.ID)
	}

	actionType := strings.ToUpper(strings.TrimSpace(req.ActionType))
	switch actionType {
	case "DIRECT_DELIVER", "MOVE_TO_WAREHOUSE", "DISPATCH_FROM_WAREHOUSE", "UPDATE_DELIVERY_DATE", "RESET_DELIVERY":
	default:
		return models.ShipmentWizardState{}, fmt.Errorf("invalid actionType %q (expected DIRECT_DELIVER, MOVE_TO_WAREHOUSE, DISPATCH_FROM_WAREHOUSE, UPDATE_DELIVERY_DATE, or RESET_DELIVERY)", req.ActionType)
	}

	if actionType == "RESET_DELIVERY" {
		now := nowTimestamp()
		nowLocal := localContainerTimestamp()
		if err := transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
			wf, persisted, provErr := s.ensureWorkflowTx(tx, sh.ID, sess.UserID)
			if provErr != nil {
				return provErr
			}
			if rErr := s.shipRepo.ResetDeliveryTx(tx, sh.ID, "in-transit", now, nowLocal); rErr != nil {
				return rErr
			}
			if err := clearActivityPinTx(tx, persisted, models.WizardActivityCargoRoutingAndDelivery, sess.UserID, now); err != nil {
				return err
			}
			if tErr := touchWorkflowSyncTx(tx, wf.ID, sess.UserID, now); tErr != nil {
				return tErr
			}
			if s.audit != nil {
				after := map[string]any{
					"actionType":          actionType,
					"status":              "in-transit",
					"dateOfDelivery":      "",
					"factoryDeliveryDate": "",
				}
				if aErr := s.audit.RecordTableAuditTx(tx, "shipments", sh.ID, "UPDATE", sess.UserID, map[string]any{"status": sh.Status, "dateOfDelivery": sh.DateOfDelivery}, after, map[string]any{"source": "shipment_wizard", "step": models.WizardMilestoneDeliveryWarehouse}); aErr != nil {
					return aErr
				}
			}
			return nil
		}); err != nil {
			return models.ShipmentWizardState{}, err
		}
		if s.audit != nil {
			_ = s.audit.RecordUserActivity(sess.UserID, "shipment_wizard.reset_delivery", "shipment", sh.ID, "SUCCESS", "INFO", map[string]any{
				"shipmentId":     sh.ID,
				"previousStatus": sh.Status,
				"previousDate":   sh.DateOfDelivery,
				"status":         "in-transit",
			})
		}
		return s.GetWizardState(sh.ID)
	}

	if (actionType == "DIRECT_DELIVER" || actionType == "DISPATCH_FROM_WAREHOUSE" || actionType == "UPDATE_DELIVERY_DATE") && !sh.IsBOEFinalized {
		return models.ShipmentWizardState{}, fmt.Errorf("cannot record or update delivery date before BOE is finalized for shipment %s; complete BOE Final Copy / OOC first", sh.ID)
	}

	if req.FreeDaysAllowed < 0 {
		return models.ShipmentWizardState{}, errors.New("freeDaysAllowed cannot be negative")
	}
	if req.StorageRatePerDay < 0 {
		return models.ShipmentWizardState{}, errors.New("storageRatePerDay cannot be negative")
	}

	gateInDate, err := validation.NormalizeDate(req.GateInDate)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}
	gateOutDate, err := validation.NormalizeDate(req.GateOutDate)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}
	dateOfDelivery, err := validation.NormalizeDate(req.DateOfDelivery)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}
	factoryDeliveryDate, err := validation.NormalizeDate(req.FactoryDeliveryDate)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}
	emptyReturnDate, err := validation.NormalizeDate(req.EmptyReturnDate)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}
	if dateOfDelivery == "" && factoryDeliveryDate != "" {
		dateOfDelivery = factoryDeliveryDate
	}

	if actionType == "UPDATE_DELIVERY_DATE" {
		if dateOfDelivery == "" {
			return models.ShipmentWizardState{}, errors.New("dateOfDelivery is required")
		}
		existingContainers, err := s.containerRepo.ListByShipment(sh.ID)
		if err != nil {
			return models.ShipmentWizardState{}, err
		}
		byID := make(map[string]models.ShipmentContainer, len(existingContainers))
		hasDeliveredContainer := false
		for _, c := range existingContainers {
			byID[c.ID] = c
			if strings.EqualFold(c.DeliveryStatus, "DELIVERED") {
				hasDeliveredContainer = true
			}
		}
		hasRecordedDelivery := strings.EqualFold(sh.Status, "delivered") ||
			strings.EqualFold(sh.Status, "partially-delivered") ||
			strings.TrimSpace(sh.DateOfDelivery) != "" ||
			strings.TrimSpace(sh.FactoryDeliveryDate) != "" ||
			hasDeliveredContainer
		if !hasRecordedDelivery {
			return models.ShipmentWizardState{}, fmt.Errorf("shipment %s has no recorded delivery date to update; use Direct Delivery or Dispatch from Warehouse first", sh.ID)
		}

		var targetIDs []string
		if len(req.ContainerIDs) > 0 {
			seen := make(map[string]bool, len(req.ContainerIDs))
			for _, cid := range req.ContainerIDs {
				cleanCID := strings.TrimSpace(cid)
				if cleanCID == "" || seen[cleanCID] {
					continue
				}
				if _, ok := byID[cleanCID]; !ok {
					return models.ShipmentWizardState{}, fmt.Errorf("container %q does not belong to active shipment %s", cleanCID, sh.ID)
				}
				seen[cleanCID] = true
				targetIDs = append(targetIDs, cleanCID)
			}
		}

		facDate := factoryDeliveryDate
		if facDate == "" {
			facDate = dateOfDelivery
		}
		cleanRemarks := strings.TrimSpace(req.Remarks)
		now := nowTimestamp()
		nowLocal := localContainerTimestamp()
		if err := transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
			wf, persisted, provErr := s.ensureWorkflowTx(tx, sh.ID, sess.UserID)
			if provErr != nil {
				return provErr
			}
			if _, uErr := tx.Exec(`
				UPDATE shipments
				SET date_of_delivery = ?, factory_delivery_date = ?,
				    empty_return_date = COALESCE(NULLIF(?, ''), empty_return_date),
				    updated_at = ?
				WHERE id = ? AND deleted_at IS NULL`,
				dateOfDelivery, facDate, emptyReturnDate, now, sh.ID,
			); uErr != nil {
				return uErr
			}
			if len(targetIDs) > 0 {
				for _, cid := range targetIDs {
					if _, uErr := tx.Exec(`
						UPDATE shipment_containers
						SET date_of_delivery = ?,
						    empty_return_date = COALESCE(NULLIF(?, ''), empty_return_date),
						    remarks = CASE WHEN ? != '' THEN ? ELSE remarks END,
						    updated_at = ?
						WHERE id = ? AND shipment_id = ? AND deleted_at IS NULL`,
						dateOfDelivery, emptyReturnDate, cleanRemarks, cleanRemarks, nowLocal, cid, sh.ID,
					); uErr != nil {
						return uErr
					}
				}
			} else {
				if _, uErr := tx.Exec(`
					UPDATE shipment_containers
					SET date_of_delivery = ?,
					    empty_return_date = COALESCE(NULLIF(?, ''), empty_return_date),
					    remarks = CASE WHEN ? != '' THEN ? ELSE remarks END,
					    updated_at = ?
					WHERE shipment_id = ? AND UPPER(delivery_status) = 'DELIVERED' AND deleted_at IS NULL`,
					dateOfDelivery, emptyReturnDate, cleanRemarks, cleanRemarks, nowLocal, sh.ID,
				); uErr != nil {
					return uErr
				}
			}
			if err := clearActivityPinTx(tx, persisted, models.WizardActivityCargoRoutingAndDelivery, sess.UserID, now); err != nil {
				return err
			}
			if tErr := touchWorkflowSyncTx(tx, wf.ID, sess.UserID, now); tErr != nil {
				return tErr
			}
			if s.audit != nil {
				after := map[string]any{
					"actionType":          actionType,
					"containerIds":        targetIDs,
					"status":              sh.Status,
					"dateOfDelivery":      dateOfDelivery,
					"factoryDeliveryDate": facDate,
				}
				if aErr := s.audit.RecordTableAuditTx(tx, "shipments", sh.ID, "UPDATE", sess.UserID, map[string]any{"status": sh.Status, "dateOfDelivery": sh.DateOfDelivery}, after, map[string]any{"source": "shipment_wizard", "step": models.WizardMilestoneDeliveryWarehouse}); aErr != nil {
					return aErr
				}
			}
			return nil
		}); err != nil {
			return models.ShipmentWizardState{}, err
		}
		if s.audit != nil {
			_ = s.audit.RecordUserActivity(sess.UserID, "shipment_wizard.update_delivery_date", "shipment", sh.ID, "SUCCESS", "INFO", map[string]any{
				"shipmentId":     sh.ID,
				"actionType":     actionType,
				"dateOfDelivery": dateOfDelivery,
				"containerIds":   targetIDs,
			})
		}
		return s.GetWizardState(sh.ID)
	}

	if actionType == "DISPATCH_FROM_WAREHOUSE" && gateOutDate == "" && dateOfDelivery != "" {
		gateOutDate = dateOfDelivery
	}

	existingContainers, err := s.containerRepo.ListByShipment(sh.ID)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	byID := make(map[string]models.ShipmentContainer, len(existingContainers))
	for _, c := range existingContainers {
		byID[c.ID] = c
	}

	var targetIDs []string
	if len(req.ContainerIDs) > 0 {
		seen := make(map[string]bool, len(req.ContainerIDs))
		for _, cid := range req.ContainerIDs {
			cleanCID := strings.TrimSpace(cid)
			if cleanCID == "" || seen[cleanCID] {
				continue
			}
			if _, ok := byID[cleanCID]; !ok {
				return models.ShipmentWizardState{}, fmt.Errorf("container %q does not belong to active shipment %s", cleanCID, sh.ID)
			}
			seen[cleanCID] = true
			targetIDs = append(targetIDs, cleanCID)
		}
		if len(targetIDs) == 0 {
			return models.ShipmentWizardState{}, errors.New("containerIds contained no valid container IDs")
		}
	} else if len(existingContainers) > 0 {
		for _, c := range existingContainers {
			if actionType == "DISPATCH_FROM_WAREHOUSE" {
				if strings.EqualFold(c.DeliveryStatus, "IN_WAREHOUSE") {
					targetIDs = append(targetIDs, c.ID)
				}
			} else {
				targetIDs = append(targetIDs, c.ID)
			}
		}
		if len(targetIDs) == 0 && actionType == "DISPATCH_FROM_WAREHOUSE" {
			return models.ShipmentWizardState{}, fmt.Errorf("no containers currently in warehouse to dispatch for shipment %s", sh.ID)
		}
	} else {
		if actionType == "DISPATCH_FROM_WAREHOUSE" {
			return models.ShipmentWizardState{}, fmt.Errorf("no containers or cargo lots in warehouse to dispatch for shipment %s", sh.ID)
		}
		lotID, lotNum, lotErr := s.nextAutoLotIdentity(sh.ID)
		if lotErr != nil {
			return models.ShipmentWizardState{}, lotErr
		}
		sizeType := "LCL"
		if strings.EqualFold(strings.TrimSpace(sh.ShipmentMode), "AIR") {
			sizeType = "AIR"
		}
		routeType := "DIRECT"
		if actionType == "MOVE_TO_WAREHOUSE" {
			routeType = "WAREHOUSE"
		}
		createdLot, cErr := s.containerRepo.Create(models.ShipmentContainerInput{
			ID:                lotID,
			ShipmentID:        sh.ID,
			ContainerNumber:   lotNum,
			ContainerSizeType: sizeType,
			RouteType:         routeType,
			FreeDaysAllowed:   req.FreeDaysAllowed,
			StorageRatePerDay: req.StorageRatePerDay,
			DeliveryStatus:    "PENDING",
		})
		if cErr != nil {
			return models.ShipmentWizardState{}, cErr
		}
		targetIDs = []string{createdLot.ID}
	}

	if actionType == "MOVE_TO_WAREHOUSE" && (req.FreeDaysAllowed > 0 || req.StorageRatePerDay > 0) {
		contNow := localContainerTimestamp()
		if err := transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
			for _, cid := range targetIDs {
				if _, uErr := tx.Exec(`
					UPDATE shipment_containers
					SET free_days_allowed = CASE WHEN ? > 0 THEN ? ELSE free_days_allowed END,
					    storage_rate_per_day = CASE WHEN ? > 0 THEN ? ELSE storage_rate_per_day END,
					    warehouse_storage_rate_per_day = CASE WHEN ? > 0 THEN ? ELSE warehouse_storage_rate_per_day END,
					    updated_at = ?
					WHERE id = ? AND shipment_id = ? AND deleted_at IS NULL`,
					req.FreeDaysAllowed, req.FreeDaysAllowed,
					req.StorageRatePerDay, req.StorageRatePerDay,
					req.StorageRatePerDay, req.StorageRatePerDay,
					contNow, cid, sh.ID,
				); uErr != nil {
					return uErr
				}
			}
			return nil
		}); err != nil {
			return models.ShipmentWizardState{}, err
		}
	}

	if err := s.containerRepo.ProcessMovement(models.ContainerMovementAction{
		ShipmentID:      sh.ID,
		ContainerIDs:    targetIDs,
		ActionType:      actionType,
		WarehouseName:   strings.TrimSpace(req.WarehouseName),
		GateInDate:      gateInDate,
		GateOutDate:     gateOutDate,
		DateOfDelivery:  dateOfDelivery,
		TransporterName: strings.TrimSpace(req.TransporterName),
		VehicleNumber:   strings.TrimSpace(req.VehicleNumber),
		LRNumber:        strings.TrimSpace(req.LRNumber),
		EmptyReturnDate: emptyReturnDate,
		Remarks:         strings.TrimSpace(req.Remarks),
	}); err != nil {
		return models.ShipmentWizardState{}, err
	}

	shAfter, err := s.shipRepo.GetByID(sh.ID)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	now := nowTimestamp()
	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		wf, persisted, provErr := s.ensureWorkflowTx(tx, sh.ID, sess.UserID)
		if provErr != nil {
			return provErr
		}

		facDate := factoryDeliveryDate
		if facDate == "" && strings.EqualFold(shAfter.Status, "delivered") {
			facDate = shAfter.DateOfDelivery
		}
		if facDate != "" {
			if _, uErr := tx.Exec(`UPDATE shipments SET factory_delivery_date = ? WHERE id = ? AND deleted_at IS NULL`, facDate, sh.ID); uErr != nil {
				return uErr
			}
		}
		if emptyReturnDate != "" {
			if _, uErr := tx.Exec(`UPDATE shipments SET empty_return_date = ? WHERE id = ? AND deleted_at IS NULL`, emptyReturnDate, sh.ID); uErr != nil {
				return uErr
			}
		}
		if err := clearActivityPinTx(tx, persisted, models.WizardActivityCargoRoutingAndDelivery, sess.UserID, now); err != nil {
			return err
		}
		if tErr := touchWorkflowSyncTx(tx, wf.ID, sess.UserID, now); tErr != nil {
			return tErr
		}
		if s.audit != nil {
			after := map[string]any{
				"actionType":          actionType,
				"containerIds":        targetIDs,
				"status":              shAfter.Status,
				"dateOfDelivery":      shAfter.DateOfDelivery,
				"factoryDeliveryDate": facDate,
				"warehouseName":       strings.TrimSpace(req.WarehouseName),
			}
			if aErr := s.audit.RecordTableAuditTx(tx, "shipments", sh.ID, "UPDATE", sess.UserID, map[string]any{"status": sh.Status, "dateOfDelivery": sh.DateOfDelivery}, after, map[string]any{"source": "shipment_wizard", "step": models.WizardMilestoneDeliveryWarehouse}); aErr != nil {
				return aErr
			}
		}
		return nil
	})
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "shipment_wizard.save_delivery_warehouse", "shipment", sh.ID, "SUCCESS", "INFO", map[string]any{
			"shipmentId":   sh.ID,
			"actionType":   actionType,
			"containerIds": targetIDs,
			"status":       shAfter.Status,
		})
	}
	return s.GetWizardState(sh.ID)
}

// UploadBOEStageAttachment decodes a base64 document (FIRST_COPY, FINAL_COPY, CHALLAN, DO_COPY, OTHER)
// and stores it against the shipment's linked BOE via boe.Service.SaveAttachmentWithCategory.
func (s *Service) UploadBOEStageAttachment(shipmentID, docCategory, fileName, base64Content string) (models.BOEAttachment, error) {
	sess, err := s.requirePerm(security.PermDataWrite)
	if err != nil {
		return models.BOEAttachment{}, err
	}
	if s.boeSvc == nil {
		return models.BOEAttachment{}, errors.New("boe service is not configured")
	}

	cleanID := strings.TrimSpace(shipmentID)
	sh, err := s.shipRepo.GetByID(cleanID)
	if err != nil {
		return models.BOEAttachment{}, err
	}
	if sh.IsFrozen {
		return models.BOEAttachment{}, fmt.Errorf("shipment %s is frozen and cannot be modified", sh.ID)
	}

	boeID := strings.TrimSpace(sh.BOEID)
	var calcID, calcBOEID string
	_ = s.db.QueryRow(`
		SELECT id, COALESCE(boe_id, '')
		FROM boe_calculations
		WHERE shipment_id = ? AND deleted_at IS NULL
		ORDER BY created_at DESC, id DESC
		LIMIT 1`, sh.ID).Scan(&calcID, &calcBOEID)
	if boeID == "" {
		boeID = strings.TrimSpace(calcBOEID)
	}
	if boeID == "" && calcID == "" {
		return models.BOEAttachment{}, fmt.Errorf("shipment %s has no linked BOE; save BOE First Copy before uploading attachments", sh.ID)
	}

	trimmed := strings.TrimSpace(base64Content)
	if strings.HasPrefix(trimmed, "data:") {
		if idx := strings.Index(trimmed, ";base64,"); idx >= 0 {
			trimmed = trimmed[idx+len(";base64,"):]
		}
	}
	payload, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		return models.BOEAttachment{}, errors.New("invalid base64 attachment payload")
	}
	if len(payload) == 0 {
		return models.BOEAttachment{}, errors.New("attachment payload is empty")
	}

	att, err := s.boeSvc.SaveAttachmentWithCategory(calcID, boeID, docCategory, fileName, payload)
	if err != nil {
		return models.BOEAttachment{}, err
	}

	now := nowTimestamp()
	_ = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		wf, _, provErr := s.ensureWorkflowTx(tx, sh.ID, sess.UserID)
		if provErr != nil {
			return provErr
		}
		return touchWorkflowSyncTx(tx, wf.ID, sess.UserID, now)
	})
	return att, nil
}

// GetFreezeReadiness returns the live readiness breakdown across operational, customs, and expense activities
// prior to freezing (excluding informational SUPPLIER_PAYMENT).
func (s *Service) GetFreezeReadiness(shipmentID string) (models.FreezeReadinessReport, error) {
	state, err := s.GetWizardState(shipmentID)
	if err != nil {
		return models.FreezeReadinessReport{}, err
	}
	return state.FreezeReadiness, nil
}

// FreezeShipment freezes a shipment (is_frozen = 1) at Milestone 7, requiring ConfirmIncompleteFreeze=true
// when operational/customs/expense items remain PENDING/IN_PROGRESS/BLOCKED (excluding SUPPLIER_PAYMENT).
func (s *Service) FreezeShipment(req models.FreezeWizardRequest) (models.ShipmentWizardState, error) {
	sess, err := s.requirePerm(security.PermDataWrite)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	state, err := s.GetWizardState(req.ShipmentID)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}
	if state.Shipment.IsFrozen {
		return state, nil
	}

	if state.FreezeReadiness.RequiresOverride && !req.ConfirmIncompleteFreeze {
		return models.ShipmentWizardState{}, fmt.Errorf(
			"cannot freeze shipment %s: %d pending, %d blocked, %d missing required expenses, %d criteria warnings remain; confirmation required (confirmIncompleteFreeze=true)",
			state.Shipment.ID,
			state.FreezeReadiness.PendingCount,
			state.FreezeReadiness.BlockedCount,
			len(state.FreezeReadiness.MissingRequiredExpenses),
			len(state.FreezeReadiness.ExpenseCriteriaWarnings),
		)
	}

	overrideConfirmed := 0
	overrideReason := ""
	if state.FreezeReadiness.RequiresOverride {
		overrideConfirmed = 1
		overrideReason = strings.TrimSpace(req.OverrideReason)
		var expenseNotes []string
		if len(state.FreezeReadiness.MissingRequiredExpenses) > 0 {
			expenseNotes = append(expenseNotes, "Missing required expenses: "+strings.Join(state.FreezeReadiness.MissingRequiredExpenses, ", "))
		}
		if len(state.FreezeReadiness.ExpenseCriteriaWarnings) > 0 {
			expenseNotes = append(expenseNotes, "Expense criteria warnings: "+strings.Join(state.FreezeReadiness.ExpenseCriteriaWarnings, "; "))
		}
		if len(expenseNotes) > 0 {
			suffix := strings.Join(expenseNotes, "; ")
			if overrideReason != "" {
				overrideReason = overrideReason + " | " + suffix
			} else {
				overrideReason = suffix
			}
		}
	}

	now := nowTimestamp()
	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		if _, uErr := tx.Exec(`UPDATE shipments SET is_frozen = 1 WHERE id = ? AND deleted_at IS NULL`, state.Shipment.ID); uErr != nil {
			return fmt.Errorf("freeze shipment %s: %w", state.Shipment.ID, uErr)
		}
		if _, wErr := tx.Exec(`
			UPDATE shipment_clearance_workflows
			SET overall_status = ?, freeze_override_confirmed = ?, freeze_override_reason = ?,
			    last_synced_at = ?, updated_by = ?, updated_at = ?
			WHERE id = ? AND deleted_at IS NULL`,
			models.WizardOverallFrozen, overrideConfirmed, nullIfBlank(overrideReason),
			now, sess.UserID, now, state.WorkflowID,
		); wErr != nil {
			return fmt.Errorf("update workflow freeze state: %w", wErr)
		}
		if _, aErr := tx.Exec(`
			UPDATE shipment_clearance_activities
			SET status = ?, is_status_pinned = 0, completed_at = ?, completed_by = ?, updated_at = ?, updated_by = ?
			WHERE workflow_id = ? AND activity_code = ? AND deleted_at IS NULL`,
			models.WizardStatusCompleted, now, sess.UserID, now, sess.UserID,
			state.WorkflowID, models.WizardActivityShipmentFreeze,
		); aErr != nil {
			return fmt.Errorf("update SHIPMENT_FREEZE activity: %w", aErr)
		}

		if s.audit != nil {
			if aErr := s.audit.RecordTableAuditTx(
				tx,
				"shipments",
				state.Shipment.ID,
				"UPDATE",
				sess.UserID,
				map[string]any{"isFrozen": false},
				map[string]any{"isFrozen": true},
				map[string]any{
					"source":                  "shipment_wizard",
					"freezeOverrideConfirmed": overrideConfirmed == 1,
					"overrideReason":          overrideReason,
					"missingRequiredExpenses": state.FreezeReadiness.MissingRequiredExpenses,
					"expenseCriteriaWarnings": state.FreezeReadiness.ExpenseCriteriaWarnings,
				},
			); aErr != nil {
				return aErr
			}
			if aErr := s.audit.RecordTableAuditTx(
				tx,
				"shipment_clearance_workflows",
				state.WorkflowID,
				"UPDATE",
				sess.UserID,
				map[string]any{"overallStatus": state.OverallStatus, "freezeOverrideConfirmed": state.FreezeOverrideConfirmed},
				map[string]any{"overallStatus": models.WizardOverallFrozen, "freezeOverrideConfirmed": overrideConfirmed == 1, "freezeOverrideReason": overrideReason},
				nil,
			); aErr != nil {
				return aErr
			}
		}
		return nil
	})
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "shipment.freeze", "shipment", state.Shipment.ID, "SUCCESS", "INFO", map[string]any{
			"isFrozen":                true,
			"source":                  "shipment_wizard",
			"freezeOverrideConfirmed": overrideConfirmed == 1,
			"overrideReason":          overrideReason,
			"completedCount":          state.FreezeReadiness.CompletedCount,
			"optionalCount":           state.FreezeReadiness.OptionalCount,
			"pendingCount":            state.FreezeReadiness.PendingCount,
			"blockedCount":            state.FreezeReadiness.BlockedCount,
			"missingRequiredExpenses": state.FreezeReadiness.MissingRequiredExpenses,
			"expenseCriteriaWarnings": state.FreezeReadiness.ExpenseCriteriaWarnings,
		})
	}
	return s.GetWizardState(state.Shipment.ID)
}

// UnfreezeShipment lifts the commercial freeze lock on a shipment and restores workflow editability.
func (s *Service) UnfreezeShipment(shipmentID string) (models.ShipmentWizardState, error) {
	if s.sec == nil {
		return models.ShipmentWizardState{}, errors.New("security service is not configured")
	}
	sess, err := s.sec.RequireAnyPermission(security.PermRoleWrite, security.PermDataWrite)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	cleanID := strings.TrimSpace(shipmentID)
	sh, err := s.shipRepo.GetByID(cleanID)
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	now := nowTimestamp()
	var wfID string
	err = transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		wf, _, provErr := s.ensureWorkflowTx(tx, sh.ID, sess.UserID)
		if provErr != nil {
			return provErr
		}
		wfID = wf.ID

		if _, uErr := tx.Exec(`UPDATE shipments SET is_frozen = 0 WHERE id = ? AND deleted_at IS NULL`, sh.ID); uErr != nil {
			return fmt.Errorf("unfreeze shipment %s: %w", sh.ID, uErr)
		}
		if _, wErr := tx.Exec(`
			UPDATE shipment_clearance_workflows
			SET overall_status = ?, freeze_override_confirmed = 0, freeze_override_reason = NULL,
			    last_synced_at = ?, updated_by = ?, updated_at = ?
			WHERE id = ? AND deleted_at IS NULL`,
			models.WizardOverallInProgress, now, sess.UserID, now, wf.ID,
		); wErr != nil {
			return fmt.Errorf("update workflow unfreeze state: %w", wErr)
		}
		if _, aErr := tx.Exec(`
			UPDATE shipment_clearance_activities
			SET status = ?, is_status_pinned = 0, completed_at = NULL, completed_by = NULL, updated_at = ?, updated_by = ?
			WHERE workflow_id = ? AND activity_code = ? AND deleted_at IS NULL`,
			models.WizardStatusPending, now, sess.UserID, wf.ID, models.WizardActivityShipmentFreeze,
		); aErr != nil {
			return fmt.Errorf("reset SHIPMENT_FREEZE activity: %w", aErr)
		}

		if s.audit != nil {
			if aErr := s.audit.RecordTableAuditTx(
				tx,
				"shipments",
				sh.ID,
				"UPDATE",
				sess.UserID,
				map[string]any{"isFrozen": sh.IsFrozen},
				map[string]any{"isFrozen": false},
				map[string]any{"source": "shipment_wizard"},
			); aErr != nil {
				return aErr
			}
			if aErr := s.audit.RecordTableAuditTx(
				tx,
				"shipment_clearance_workflows",
				wf.ID,
				"UPDATE",
				sess.UserID,
				map[string]any{"overallStatus": wf.OverallStatus, "freezeOverrideConfirmed": wf.FreezeOverrideConfirmed},
				map[string]any{"overallStatus": models.WizardOverallInProgress, "freezeOverrideConfirmed": false},
				nil,
			); aErr != nil {
				return aErr
			}
		}
		return nil
	})
	if err != nil {
		return models.ShipmentWizardState{}, err
	}

	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "shipment.unfreeze", "shipment", sh.ID, "SUCCESS", "SECURITY", map[string]any{
			"isFrozen":   false,
			"source":     "shipment_wizard",
			"workflowId": wfID,
		})
	}
	return s.GetWizardState(sh.ID)
}

func (s *Service) resolveSupplierIDByName(name string) (string, error) {
	n := strings.TrimSpace(name)
	if n == "" {
		return "", nil
	}
	var id string
	err := s.db.QueryRow(`
		SELECT id FROM suppliers
		WHERE deleted_at IS NULL
		  AND (LOWER(TRIM(supplier_name)) = LOWER(?) OR LOWER(TRIM(COALESCE(short_name,''))) = LOWER(?))
		LIMIT 1`, n, n).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func touchWorkflowSyncTx(tx *sql.Tx, workflowID, userID, now string) error {
	_, err := tx.Exec(`
		UPDATE shipment_clearance_workflows
		SET last_synced_at = ?, updated_by = ?, updated_at = ?
		WHERE id = ? AND deleted_at IS NULL`,
		now, nullIfBlank(userID), now, workflowID,
	)
	return err
}

func clearActivityPinTx(tx *sql.Tx, persisted map[string]persistedActivityRow, code, userID, now string) error {
	row, ok := persisted[code]
	if !ok || !row.IsStatusPinned {
		return nil
	}
	_, err := tx.Exec(`
		UPDATE shipment_clearance_activities
		SET is_status_pinned = 0, blocker_reason = NULL, updated_by = ?, updated_at = ?
		WHERE id = ? AND deleted_at IS NULL`,
		nullIfBlank(userID), now, row.ID,
	)
	return err
}

func upsertWizardContainersTx(tx *sql.Tx, shipmentID string, inputs []models.ShipmentContainerInput, now string) (string, error) {
	rows, err := tx.Query(`
		SELECT id, container_number, container_size_type, COALESCE(seal_number,''),
		       route_type, delivery_status, free_days_allowed, storage_rate_per_day,
		       COALESCE(remarks,'')
		FROM shipment_containers
		WHERE shipment_id = ? AND deleted_at IS NULL
		ORDER BY created_at ASC, id ASC`, shipmentID)
	if err != nil {
		return "", fmt.Errorf("load shipment containers: %w", err)
	}
	type existingCont struct {
		ID         string
		Number     string
		SizeType   string
		SealNumber string
		RouteType  string
		Status     string
		FreeDays   int
		Rate       float64
		Remarks    string
	}
	var existingList []existingCont
	byID := make(map[string]existingCont)
	byNumber := make(map[string]existingCont)
	for rows.Next() {
		var c existingCont
		if sErr := rows.Scan(&c.ID, &c.Number, &c.SizeType, &c.SealNumber, &c.RouteType, &c.Status, &c.FreeDays, &c.Rate, &c.Remarks); sErr != nil {
			rows.Close()
			return "", sErr
		}
		existingList = append(existingList, c)
		byID[c.ID] = c
		byNumber[strings.ToLower(strings.TrimSpace(c.Number))] = c
	}
	if rErr := rows.Err(); rErr != nil {
		rows.Close()
		return "", rErr
	}
	rows.Close()

	seenInReq := make(map[string]bool, len(inputs))
	for _, in := range inputs {
		num := strings.TrimSpace(in.ContainerNumber)
		if num == "" {
			return "", errors.New("containerNumber is required for each container row")
		}
		if in.FreeDaysAllowed < 0 {
			return "", fmt.Errorf("freeDaysAllowed cannot be negative for container %q", num)
		}
		if in.StorageRatePerDay < 0 {
			return "", fmt.Errorf("storageRatePerDay cannot be negative for container %q", num)
		}
		var dErr error
		if in.GateInDate, dErr = validation.NormalizeDate(in.GateInDate); dErr != nil {
			return "", fmt.Errorf("invalid gateInDate for container %q: %w", num, dErr)
		}
		if in.GateOutDate, dErr = validation.NormalizeDate(in.GateOutDate); dErr != nil {
			return "", fmt.Errorf("invalid gateOutDate for container %q: %w", num, dErr)
		}
		if in.DateOfDelivery, dErr = validation.NormalizeDate(in.DateOfDelivery); dErr != nil {
			return "", fmt.Errorf("invalid dateOfDelivery for container %q: %w", num, dErr)
		}
		if in.EmptyReturnDate, dErr = validation.NormalizeDate(in.EmptyReturnDate); dErr != nil {
			return "", fmt.Errorf("invalid emptyReturnDate for container %q: %w", num, dErr)
		}
		numKey := strings.ToLower(num)
		if seenInReq[numKey] {
			return "", fmt.Errorf("duplicate container number %q in request", num)
		}
		seenInReq[numKey] = true

		cleanCID := strings.TrimSpace(in.ID)
		matched, hasMatch := byID[cleanCID]
		if !hasMatch && cleanCID == "" {
			matched, hasMatch = byNumber[numKey]
		}

		if hasMatch {
			if other, clash := byNumber[numKey]; clash && other.ID != matched.ID {
				return "", fmt.Errorf("container number %q already exists on shipment %s", num, shipmentID)
			}
			sizeType := strings.TrimSpace(in.ContainerSizeType)
			if sizeType == "" {
				sizeType = matched.SizeType
			}
			routeType := matched.RouteType
			if strings.EqualFold(matched.Status, "PENDING") && strings.TrimSpace(in.RouteType) != "" {
				routeType = strings.ToUpper(strings.TrimSpace(in.RouteType))
			}
			freeDays := matched.FreeDays
			if in.FreeDaysAllowed > 0 || strings.EqualFold(matched.Status, "PENDING") {
				freeDays = in.FreeDaysAllowed
			}
			rate := matched.Rate
			if in.StorageRatePerDay > 0 || strings.EqualFold(matched.Status, "PENDING") {
				rate = in.StorageRatePerDay
			}
			seal := strings.TrimSpace(in.SealNumber)
			if seal == "" {
				seal = matched.SealNumber
			}
			remarks := strings.TrimSpace(in.Remarks)
			if remarks == "" {
				remarks = matched.Remarks
			}

			if _, uErr := tx.Exec(`
				UPDATE shipment_containers
				SET container_number = ?, container_size_type = ?, seal_number = ?,
				    route_type = ?, free_days_allowed = ?, storage_rate_per_day = ?,
				    warehouse_storage_rate_per_day = ?, remarks = ?, updated_at = ?
				WHERE id = ? AND shipment_id = ? AND deleted_at IS NULL`,
				num, sizeType, nullIfBlank(seal),
				routeType, freeDays, rate, rate, nullIfBlank(remarks), now,
				matched.ID, shipmentID,
			); uErr != nil {
				return "", fmt.Errorf("update container %s: %w", matched.ID, uErr)
			}
			delete(byNumber, strings.ToLower(strings.TrimSpace(matched.Number)))
			matched.Number = num
			byNumber[numKey] = matched
			continue
		}

		newID := cleanCID
		if newID == "" {
			newID = "CONT-" + uuid.New().String()[:8]
		}
		sizeType := strings.TrimSpace(in.ContainerSizeType)
		if sizeType == "" {
			sizeType = "40FT"
		}
		routeType := strings.ToUpper(strings.TrimSpace(in.RouteType))
		if routeType == "" {
			routeType = "DIRECT"
		}
		status := strings.ToUpper(strings.TrimSpace(in.DeliveryStatus))
		if status == "" {
			if strings.TrimSpace(in.DateOfDelivery) != "" {
				status = "DELIVERED"
			} else if routeType == "WAREHOUSE" && strings.TrimSpace(in.GateInDate) != "" {
				status = "IN_WAREHOUSE"
			} else {
				status = "PENDING"
			}
		}

		if _, iErr := tx.Exec(`
			INSERT INTO shipment_containers (
				id, shipment_id, container_number, container_size_type,
				seal_number, route_type, warehouse_name, gate_in_date, gate_out_date,
				free_days_allowed, storage_rate_per_day, warehouse_storage_rate_per_day,
				delivery_status, date_of_delivery, remarks, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			newID, shipmentID, num, sizeType,
			nullIfBlank(in.SealNumber), routeType, nullIfBlank(in.WarehouseName), nullIfBlank(in.GateInDate), nullIfBlank(in.GateOutDate),
			in.FreeDaysAllowed, in.StorageRatePerDay, in.StorageRatePerDay,
			status, nullIfBlank(in.DateOfDelivery), nullIfBlank(in.Remarks), now, now,
		); iErr != nil {
			return "", fmt.Errorf("insert container %s: %w", num, iErr)
		}
		created := existingCont{ID: newID, Number: num}
		existingList = append(existingList, created)
		byID[newID] = created
		byNumber[numKey] = created
	}

	return loadContainerSummaryTx(tx, shipmentID)
}

func loadContainerSummaryTx(tx *sql.Tx, shipmentID string) (string, error) {
	sumRows, err := tx.Query(`
		SELECT container_number
		FROM shipment_containers
		WHERE shipment_id = ? AND deleted_at IS NULL
		ORDER BY created_at ASC, id ASC`, shipmentID)
	if err != nil {
		return "", err
	}
	defer sumRows.Close()

	var numbers []string
	for sumRows.Next() {
		var n string
		if sErr := sumRows.Scan(&n); sErr != nil {
			return "", sErr
		}
		if strings.TrimSpace(n) != "" {
			numbers = append(numbers, strings.TrimSpace(n))
		}
	}
	return strings.Join(numbers, ", "), sumRows.Err()
}

type boeUpsertParams struct {
	Shipment             models.Shipment
	ReqBOEID             string
	BENumber             string
	BEDate               string
	Location             string
	CHAName              string
	FirstCopyDate        string
	FinalCopyDate        string
	OOCDate              string
	TotalAssessmentValue *float64
	DutyAmount           *float64
	TargetStage          string
	UserID               string
}

func (s *Service) upsertBOEForShipmentTx(tx *sql.Tx, p boeUpsertParams) (string, error) {
	sh := p.Shipment
	targetBOEID := strings.TrimSpace(p.ReqBOEID)
	beNumber := strings.TrimSpace(p.BENumber)
	beDate := strings.TrimSpace(p.BEDate)

	var (
		before      *boeDetailRow
		isNewBOE    bool
		existingID  string
		needLookup  = targetBOEID == "" && beNumber != "" && beDate != ""
	)

	if needLookup {
		err := tx.QueryRow(`
			SELECT id FROM boe_details
			WHERE be_number = ? AND be_date = ? AND deleted_at IS NULL
			LIMIT 1`, beNumber, beDate).Scan(&existingID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
		if existingID != "" {
			targetBOEID = existingID
		} else if sh.BOEID != "" {
			targetBOEID = sh.BOEID
		} else {
			targetBOEID, err = resolveShipmentBOEIDTx(tx, sh)
			if err != nil {
				return "", err
			}
		}
	} else if targetBOEID == "" {
		var err error
		targetBOEID, err = resolveShipmentBOEIDTx(tx, sh)
		if err != nil {
			return "", err
		}
		if targetBOEID == "" {
			return "", fmt.Errorf("no BOE linked to shipment %s; save BOE First Copy or provide beNumber and beDate", sh.ID)
		}
	}

	if targetBOEID != "" {
		if err := repositories.EnsureActiveBOEAvailable(tx, targetBOEID, sh.ID); err != nil {
			return "", err
		}
		loaded, err := loadBOEDetailTx(tx, targetBOEID)
		if err != nil {
			return "", err
		}
		before = &loaded

		if beNumber == "" {
			beNumber = loaded.BENumber
		}
		if beDate == "" {
			beDate = loaded.BEDate
		}
		if beNumber != "" && beDate != "" {
			var clashID string
			cErr := tx.QueryRow(`
				SELECT id FROM boe_details
				WHERE be_number = ? AND be_date = ? AND id <> ? AND deleted_at IS NULL
				LIMIT 1`, beNumber, beDate, targetBOEID).Scan(&clashID)
			if cErr == nil && clashID != "" {
				return "", fmt.Errorf("active BOE record already exists for BE Number %s and Date %s", beNumber, beDate)
			}
			if cErr != nil && !errors.Is(cErr, sql.ErrNoRows) {
				return "", cErr
			}
		}

		loc := strings.TrimSpace(p.Location)
		if loc == "" {
			loc = loaded.Location
		}
		if loc == "" {
			loc = "INMAA4"
		}

		stage := loaded.BOEStage
		if stage == "" {
			stage = "FIRST_COPY"
		}
		if p.TargetStage == "FINAL_COPY" {
			stage = "FINAL_COPY"
		}

		firstDt := loaded.FirstCopyDate
		if p.FirstCopyDate != "" {
			firstDt = p.FirstCopyDate
		} else if firstDt == "" && stage == "FIRST_COPY" && p.TargetStage == "FIRST_COPY" {
			firstDt = beDate
		}

		finalDt := loaded.FinalCopyDate
		oocDt := loaded.OOCDate
		if p.TargetStage == "FINAL_COPY" {
			finalDt = p.FinalCopyDate
			oocDt = p.OOCDate
		}

		assessVal := loaded.TotalAssessmentValue
		if p.TotalAssessmentValue != nil {
			assessVal = *p.TotalAssessmentValue
		}
		dutyAmt := loaded.DutyAmount
		if p.DutyAmount != nil {
			dutyAmt = *p.DutyAmount
		}

		if _, uErr := tx.Exec(`
			UPDATE boe_details
			SET be_number = ?, be_date = ?, location = ?,
			    total_assessment_value = ?, duty_amount = ?,
			    boe_stage = ?, first_copy_date = ?, final_copy_date = ?, ooc_date = ?
			WHERE id = ? AND deleted_at IS NULL`,
			beNumber, beDate, loc, assessVal, dutyAmt,
			stage, firstDt, finalDt, oocDt, targetBOEID,
		); uErr != nil {
			return "", fmt.Errorf("update boe_details %s: %w", targetBOEID, uErr)
		}
	} else {
		isNewBOE = true
		if beNumber == "" || beDate == "" {
			return "", errors.New("beNumber and beDate are required")
		}
		loc := strings.TrimSpace(p.Location)
		if loc == "" {
			loc = "INMAA4"
		}
		stage := p.TargetStage
		if stage == "" {
			stage = "FIRST_COPY"
		}
		firstDt := p.FirstCopyDate
		if firstDt == "" && stage == "FIRST_COPY" {
			firstDt = beDate
		}
		assessVal := 0.0
		if p.TotalAssessmentValue != nil {
			assessVal = *p.TotalAssessmentValue
		}
		dutyAmt := 0.0
		if p.DutyAmount != nil {
			dutyAmt = *p.DutyAmount
		}

		// Clean any unreferenced soft-deleted phantom matching UNIQUE(be_number, be_date)
		if _, dErr := tx.Exec(`
			DELETE FROM boe_details
			WHERE be_number = ? AND be_date = ? AND deleted_at IS NOT NULL
			  AND NOT EXISTS (SELECT 1 FROM shipments WHERE boe_id = boe_details.id)
			  AND NOT EXISTS (SELECT 1 FROM boe_attachments WHERE boe_id = boe_details.id)`,
			beNumber, beDate,
		); dErr != nil {
			return "", fmt.Errorf("purge phantom boe_details: %w", dErr)
		}

		targetBOEID = "BOE-" + strings.ToUpper(uuid.NewString()[:8])
		if _, iErr := tx.Exec(`
			INSERT INTO boe_details (
				id, be_number, be_date, location, total_assessment_value, duty_amount,
				boe_stage, first_copy_date, final_copy_date, ooc_date
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			targetBOEID, beNumber, beDate, loc, assessVal, dutyAmt,
			stage, firstDt, p.FinalCopyDate, p.OOCDate,
		); iErr != nil {
			return "", fmt.Errorf("create boe_details %s: %w", targetBOEID, iErr)
		}
	}

	newShipStatus := sh.Status
	curLower := strings.ToLower(strings.TrimSpace(sh.Status))
	if curLower == "" || curLower == "docs-rcvd" || curLower == "docu-received" || curLower == "in-transit" {
		newShipStatus = "customs-clearance"
	}

	if p.TargetStage == "FINAL_COPY" {
		if _, uErr := tx.Exec(`
			UPDATE shipments
			SET boe_id = ?, customs_ooc_date = ?, status = ?
			WHERE id = ? AND deleted_at IS NULL`,
			targetBOEID, nullIfBlank(p.OOCDate), newShipStatus, sh.ID,
		); uErr != nil {
			return "", fmt.Errorf("sync shipment BOE/OOC: %w", uErr)
		}
	} else {
		if _, uErr := tx.Exec(`
			UPDATE shipments
			SET boe_id = ?,
			    cha_name = COALESCE(NULLIF(?, ''), cha_name),
			    status = ?
			WHERE id = ? AND deleted_at IS NULL`,
			targetBOEID, p.CHAName, newShipStatus, sh.ID,
		); uErr != nil {
			return "", fmt.Errorf("link shipment BOE: %w", uErr)
		}
	}

	if _, uErr := tx.Exec(`
		UPDATE boe_calculations
		SET boe_id = ?
		WHERE shipment_id = ? AND deleted_at IS NULL`,
		targetBOEID, sh.ID,
	); uErr != nil {
		return "", fmt.Errorf("sync boe_calculations.boe_id: %w", uErr)
	}

	if s.audit != nil {
		after, aErr := loadBOEDetailTx(tx, targetBOEID)
		if aErr == nil {
			if isNewBOE {
				if err := s.audit.RecordTableAuditTx(tx, "boe_details", targetBOEID, "INSERT", p.UserID, nil, after, map[string]any{"source": "shipment_wizard", "shipmentId": sh.ID}); err != nil {
					return "", err
				}
			} else if before != nil {
				if err := s.audit.RecordTableAuditTx(tx, "boe_details", targetBOEID, "UPDATE", p.UserID, *before, after, map[string]any{"source": "shipment_wizard", "shipmentId": sh.ID}); err != nil {
					return "", err
				}
			}
		}
		effectiveOOC := sh.CustomsOOCDate
		effectiveCHA := sh.CHAName
		if p.TargetStage == "FINAL_COPY" {
			effectiveOOC = p.OOCDate
		} else if p.CHAName != "" {
			effectiveCHA = p.CHAName
		}
		if err := s.audit.RecordTableAuditTx(
			tx,
			"shipments",
			sh.ID,
			"UPDATE",
			p.UserID,
			map[string]any{"boeId": sh.BOEID, "status": sh.Status, "customsOocDate": sh.CustomsOOCDate, "chaName": sh.CHAName},
			map[string]any{"boeId": targetBOEID, "status": newShipStatus, "customsOocDate": effectiveOOC, "chaName": effectiveCHA},
			map[string]any{"source": "shipment_wizard"},
		); err != nil {
			return "", err
		}
	}
	return targetBOEID, nil
}

func resolveShipmentBOEIDTx(tx *sql.Tx, sh models.Shipment) (string, error) {
	if strings.TrimSpace(sh.BOEID) != "" {
		return strings.TrimSpace(sh.BOEID), nil
	}
	var calcBOEID string
	err := tx.QueryRow(`
		SELECT COALESCE(boe_id, '')
		FROM boe_calculations
		WHERE shipment_id = ? AND deleted_at IS NULL AND COALESCE(boe_id, '') != ''
		ORDER BY created_at DESC, id DESC
		LIMIT 1`, sh.ID).Scan(&calcBOEID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(calcBOEID), nil
}

func loadBOEDetailTx(tx *sql.Tx, boeID string) (boeDetailRow, error) {
	var d boeDetailRow
	err := tx.QueryRow(`
		SELECT id, be_number, be_date, location, total_assessment_value, duty_amount,
		       COALESCE(payment_date, ''), COALESCE(duty_paid, 0), COALESCE(challan_number, ''),
		       COALESCE(ref_id, ''), COALESCE(transaction_id, ''),
		       COALESCE(boe_stage, 'FIRST_COPY'), COALESCE(first_copy_date, ''),
		       COALESCE(final_copy_date, ''), COALESCE(ooc_date, '')
		FROM boe_details
		WHERE id = ? AND deleted_at IS NULL`, boeID).Scan(
		&d.ID, &d.BENumber, &d.BEDate, &d.Location,
		&d.TotalAssessmentValue, &d.DutyAmount,
		&d.PaymentDate, &d.DutyPaid, &d.ChallanNumber,
		&d.RefID, &d.TransactionID,
		&d.BOEStage, &d.FirstCopyDate, &d.FinalCopyDate, &d.OOCDate,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return boeDetailRow{}, fmt.Errorf("active BOE %q not found", boeID)
	}
	return d, err
}

func (s *Service) nextAutoLotIdentity(shipmentID string) (string, string, error) {
	base := fmt.Sprintf("LOT-%s-01", shipmentID)
	var idUsed int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM shipment_containers WHERE id = ?`, base).Scan(&idUsed); err != nil {
		return "", "", err
	}
	if idUsed == 0 {
		return base, base, nil
	}
	return "LOT-" + shipmentID + "-" + strings.ToUpper(uuid.NewString()[:4]), base, nil
}
