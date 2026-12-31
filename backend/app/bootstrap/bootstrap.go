package bootstrap

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/janayuv/import-manager-next/backend/app/config"
	"github.com/janayuv/import-manager-next/backend/crypto"
	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/integrity"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
	"github.com/janayuv/import-manager-next/backend/logging"
	"github.com/janayuv/import-manager-next/backend/memory"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/scheduler"
	"github.com/janayuv/import-manager-next/backend/services/ai"
	"github.com/janayuv/import-manager-next/backend/services/ai_copilot"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/backup"
	"github.com/janayuv/import-manager-next/backend/services/boe"
	"github.com/janayuv/import-manager-next/backend/services/boe_entry"
	"github.com/janayuv/import-manager-next/backend/services/boe_summary"
	"github.com/janayuv/import-manager-next/backend/services/cbic_rates"
	"github.com/janayuv/import-manager-next/backend/services/cepa"
	"github.com/janayuv/import-manager-next/backend/services/company"
	"github.com/janayuv/import-manager-next/backend/services/dashboard"
	"github.com/janayuv/import-manager-next/backend/services/database_management"
	"github.com/janayuv/import-manager-next/backend/services/expense_reports"
	"github.com/janayuv/import-manager-next/backend/services/expenses"
	"github.com/janayuv/import-manager-next/backend/services/gmail_agent"
	"github.com/janayuv/import-manager-next/backend/services/google_drive"
	"github.com/janayuv/import-manager-next/backend/services/health"
	"github.com/janayuv/import-manager-next/backend/services/insurance"
	"github.com/janayuv/import-manager-next/backend/services/invoice"
	"github.com/janayuv/import-manager-next/backend/services/invoice_wizard"
	"github.com/janayuv/import-manager-next/backend/services/item_master"
	memService "github.com/janayuv/import-manager-next/backend/services/memory"
	"github.com/janayuv/import-manager-next/backend/services/mobile_sync"
	"github.com/janayuv/import-manager-next/backend/services/options"
	"github.com/janayuv/import-manager-next/backend/services/payment_po"
	"github.com/janayuv/import-manager-next/backend/services/recycle_bin"
	"github.com/janayuv/import-manager-next/backend/services/reports"
	"github.com/janayuv/import-manager-next/backend/services/rodtep"
	"github.com/janayuv/import-manager-next/backend/services/security"
	"github.com/janayuv/import-manager-next/backend/services/settings"
	"github.com/janayuv/import-manager-next/backend/services/shipment"
	"github.com/janayuv/import-manager-next/backend/services/shipment_wizard"
	"github.com/janayuv/import-manager-next/backend/services/supplier"
	"github.com/janayuv/import-manager-next/backend/services/tally"
	"github.com/janayuv/import-manager-next/backend/services/updater"
	"github.com/janayuv/import-manager-next/backend/services/workflow"
)

// Runtime bundles initialized core infrastructure and domain services for Wails application binding.
type Runtime struct {
	Config             config.Config
	Logger             *logging.Logger
	DB                 *connection.Manager
	RestoreControl     *connection.RestoreControl
	Health             connection.HealthInfo
	MigrationResult    migrations.RunResult
	Integrity          integrity.Report
	Audit              *audit.Service
	Security           *security.Service
	Options            *options.Service
	Suppliers          *supplier.Service
	Items              *item_master.Service
	Shipments          *shipment.Service
	ShipmentWizard     *shipment_wizard.Service
	Invoices           *invoice.Service
	InvoiceWizard      *invoice_wizard.Service
	PaymentPO          *payment_po.Service
	BOE                *boe.Service
	BOEEntry           *boe_entry.Service
	BOESummary         *boe_summary.Service
	CBICRates          *cbic_rates.Service
	Insurance          *insurance.Service
	Expenses           *expenses.Service
	ExpenseReports     *expense_reports.Service
	Reports            *reports.Service
	RoDTEP             *rodtep.Service
	CEPA               *cepa.Service
	Dashboard          *dashboard.Service
	Settings           *settings.Service
	Backup             *backup.Service
	GoogleDrive        *google_drive.Service
	RecycleBin         *recycle_bin.Service
	DatabaseManagement *database_management.Service
	Workflow           *workflow.Service
	WorkflowRunner     *workflow.InternalRunner
	Updater            *updater.Service
	Scheduler          *scheduler.Scheduler
	MemoryMgr          *memory.Manager
	Memory             *memService.Service
	Company            *company.Service
	Tally              *tally.Service
	MobileSync         *mobile_sync.Service
	HealthService      *health.Service
	AI                 *ai.Service
	Copilot            *ai_copilot.Service
	GmailAgent         *gmail_agent.Service
	DBKey              string
}

// Initialize resolves configuration, opens logging, fetches/creates the SQLCipher database key
// via Windows Credential Manager, opens the encrypted database, runs versioned migrations,
// recovers interrupted writes, verifies integrity, and initializes Security & Audit services.
func Initialize(args []string, dataDirOverride string) (*Runtime, error) {
	cfg, err := config.Load(args, dataDirOverride)
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}

	logger, err := logging.New(cfg.Paths.LogsDir)
	if err != nil {
		return nil, fmt.Errorf("init logger: %w", err)
	}

	keyStore := crypto.NewWinCredKeyStoreForDatabase(cfg.Paths.DatabasePath)
	dbKey, err := keyStore.GetOrCreateDatabaseKey()
	if err != nil {
		_ = logger.Close()
		return nil, fmt.Errorf("resolve database encryption key: %w", err)
	}

	dbMgr, err := connection.OpenEncrypted(cfg.Paths.DatabasePath, dbKey)
	if err != nil {
		_ = logger.Close()
		return nil, fmt.Errorf("open encrypted database: %w", err)
	}

	cleanupOnErr := func(wrapErr error) (*Runtime, error) {
		_ = dbMgr.Close()
		_ = logger.Close()
		return nil, wrapErr
	}

	ctx := context.Background()
	migRes, err := migrations.Run(ctx, dbMgr.DB(), cfg.AppVersion, func(fromVer, toVer int) (string, error) {
		snapName := fmt.Sprintf("pre-migration-v%d-to-v%d-%s.db", fromVer, toVer, time.Now().Format("20060102-150405"))
		snapPath := filepath.Join(cfg.Paths.BackupsDir, snapName)
		if _, vacErr := dbMgr.DB().Exec(`VACUUM INTO ?`, snapPath); vacErr != nil {
			return "", fmt.Errorf("vacuum pre-migration backup: %w", vacErr)
		}
		return snapPath, nil
	})
	if err != nil {
		return cleanupOnErr(fmt.Errorf("run database migrations: %w", err))
	}

	recoveredWrites, err := integrity.MarkInterruptedWritesFailed(dbMgr.DB())
	if err != nil {
		return cleanupOnErr(fmt.Errorf("recover interrupted writes: %w", err))
	}

	integRep, err := integrity.Verify(dbMgr.DB())
	if err != nil {
		return cleanupOnErr(fmt.Errorf("verify database integrity: %w", err))
	}
	integRep.RecoveredWrites = recoveredWrites
	if !integRep.IntegrityOK {
		return cleanupOnErr(fmt.Errorf("database integrity check failed: %v", integRep.IntegrityMessages))
	}

	dbHealth, err := dbMgr.Health()
	if err != nil {
		return cleanupOnErr(fmt.Errorf("verify database health: %w", err))
	}

	auditSvc := audit.NewService(dbMgr.DB())
	auditSvc.SetLogger(logger)
	securitySvc := security.NewService(dbMgr.DB(), cfg.RecoveryMode, auditSvc)
	auditSvc.SetPermissionGate(func(perm string) error {
		_, gErr := securitySvc.RequirePermission(perm)
		return gErr
	})
	optionsSvc := options.NewService(dbMgr.DB(), securitySvc, auditSvc)
	supplierSvc := supplier.NewService(dbMgr.DB(), securitySvc, auditSvc)
	itemSvc := item_master.NewService(dbMgr.DB(), securitySvc, auditSvc, cfg.Paths.AttachmentsDir)
	shipSvc := shipment.NewService(dbMgr.DB(), securitySvc, auditSvc)
	shipWizSvc := shipment_wizard.NewService(dbMgr.DB(), securitySvc, auditSvc, cfg.Paths.AttachmentsDir)
	invSvc := invoice.NewService(dbMgr.DB(), securitySvc, auditSvc)
	wizSvc := invoice_wizard.NewService(dbMgr.DB(), securitySvc, auditSvc)
	paymentPOSvc := payment_po.NewService(dbMgr.DB(), securitySvc, auditSvc)
	paymentPOSvc.SetAttachmentsDir(cfg.Paths.AttachmentsDir)
	boeSvc := boe.NewService(dbMgr.DB(), securitySvc, auditSvc, cfg.Paths.AttachmentsDir)
	boeEntrySvc := boe_entry.NewService(dbMgr.DB(), securitySvc, auditSvc)
	boeSummarySvc := boe_summary.NewService(dbMgr.DB(), securitySvc, auditSvc)
	expSvc := expenses.NewService(dbMgr.DB(), securitySvc, auditSvc, cfg.Paths.AttachmentsDir)
	shipSvc.SetChecklistProvider(expSvc)
	shipWizSvc.SetChecklistProvider(expSvc)
	expRepSvc := expense_reports.NewService(dbMgr.DB(), securitySvc)
	repSvc := reports.NewService(dbMgr.DB(), securitySvc, auditSvc)
	rodtepSvc := rodtep.NewService(dbMgr.DB(), securitySvc, auditSvc)
	cepaSvc := cepa.NewService(dbMgr.DB(), securitySvc)
	dashSvc := dashboard.NewService(dbMgr.DB(), securitySvc, auditSvc)
	settingsSvc := settings.NewService(dbMgr.DB(), securitySvc, auditSvc)
	aiSvc := ai.NewService(dbMgr.DB(), securitySvc, auditSvc, keyStore)
	boeEntrySvc.SetAIExtractor(aiSvc)
	restoreCtrl := connection.NewRestoreControl()
	aiSvc.SetRestoreControl(restoreCtrl)
	copilotSvc := ai_copilot.NewService(dbMgr.DB(), securitySvc, auditSvc, ai_copilot.ServiceDeps{
		RestoreControl: restoreCtrl,
		AIRunner:       aiSvc,
		Dashboard:      dashSvc,
		Reports:        repSvc,
		CEPA:           cepaSvc,
		RoDTEP:         rodtepSvc,
		ExpenseReports: expRepSvc,
	})
	backupSvc := backup.NewService(dbMgr.DB(), securitySvc, auditSvc, keyStore, restoreCtrl, cfg.Paths.BackupsDir, cfg.Paths.TempDir, dbKey)
	gdriveSvc := google_drive.NewService(dbMgr.DB(), securitySvc, auditSvc, keyStore, cfg.Paths.BackupsDir)
	backupSvc.SetCloudUploader(gdriveSvc)
	recycleSvc := recycle_bin.NewService(dbMgr.DB(), securitySvc, auditSvc, restoreCtrl)
	dbAdminSvc := database_management.NewService(dbMgr.DB(), dbMgr, securitySvc, auditSvc, restoreCtrl, backupSvc, cfg.Paths.DatabasePath, dbKey, cfg.Paths.TempDir)
	cbicRatesSvc := cbic_rates.NewService(dbMgr.DB(), securitySvc, auditSvc)
	insuranceSvc := insurance.NewService(dbMgr.DB(), securitySvc, auditSvc, cbicRatesSvc)
	workflowSvc := workflow.NewService(dbMgr.DB(), securitySvc, auditSvc, restoreCtrl, cfg.Paths.ExportsDir, cfg.Paths.LogsDir, cfg.AppVersion)
	workflowRunner := workflow.NewInternalRunner(workflowSvc)
	sched := scheduler.New(workflowRunner, backupSvc, restoreCtrl, 5*time.Minute)
	sched.SetLogger(logger)
	sched.SetReadyForDeliveryRunner(shipment.NewReadyForDeliveryRunner(shipSvc, restoreCtrl, logger))
	sched.SetRecycleRunner(recycle_bin.NewRetentionRunner(recycleSvc))

	updaterSvc := updater.NewService(cfg, securitySvc, auditSvc)

	memMgr := memory.NewManager(dbMgr, logger, memory.Config{
		AutoTrimEnabled: true,
	})
	memSvc := memService.NewService(memMgr, securitySvc, auditSvc)

	logger.Info("runtime initialized",
		"app", cfg.AppName,
		"version", cfg.AppVersion,
		"recoveryMode", cfg.RecoveryMode,
		"disableScheduler", cfg.DisableScheduler,
		"disableMobileSync", cfg.DisableMobileSync,
		"readOnlyGuard", cfg.ReadOnlyGuard,
		"cipherVersion", dbHealth.CipherVersion,
		"journalMode", dbHealth.JournalMode,
		"foreignKeysOn", dbHealth.ForeignKeysOn,
		"schemaVersion", migRes.CurrentVersion,
		"migrationsApplied", migRes.AppliedCount,
		"tables", integRep.TableCount,
		"views", integRep.ViewCount,
		"recoveredWrites", recoveredWrites,
		"dataDir", cfg.Paths.DataDir,
		"databasePath", cfg.Paths.DatabasePath,
		"logsDir", cfg.Paths.LogsDir,
		"backupsDir", cfg.Paths.BackupsDir,
		"tempDir", cfg.Paths.TempDir,
	)

	rt := &Runtime{
		Config:             cfg,
		Logger:             logger,
		DB:                 dbMgr,
		RestoreControl:     restoreCtrl,
		Health:             dbHealth,
		MigrationResult:    migRes,
		Integrity:          integRep,
		Audit:              auditSvc,
		Security:           securitySvc,
		Options:            optionsSvc,
		Suppliers:          supplierSvc,
		Items:              itemSvc,
		Shipments:          shipSvc,
		ShipmentWizard:     shipWizSvc,
		Invoices:           invSvc,
		InvoiceWizard:      wizSvc,
		PaymentPO:          paymentPOSvc,
		BOE:                boeSvc,
		BOEEntry:           boeEntrySvc,
		BOESummary:         boeSummarySvc,
		CBICRates:          cbicRatesSvc,
		Insurance:          insuranceSvc,
		Expenses:           expSvc,
		ExpenseReports:     expRepSvc,
		Reports:            repSvc,
		RoDTEP:             rodtepSvc,
		CEPA:               cepaSvc,
		Dashboard:          dashSvc,
		Settings:           settingsSvc,
		AI:                 aiSvc,
		Copilot:            copilotSvc,
		Backup:             backupSvc,
		GoogleDrive:        gdriveSvc,
		RecycleBin:         recycleSvc,
		DatabaseManagement: dbAdminSvc,
		Workflow:           workflowSvc,
		WorkflowRunner:     workflowRunner,
		Updater:            updaterSvc,
		Scheduler:          sched,
		MemoryMgr:          memMgr,
		Memory:             memSvc,
		DBKey:              dbKey,
	}

	companySvc, err := company.NewService(
		cfg.Paths.DataDir,
		cfg.Paths.DatabasePath,
		dbKey,
		cfg.AppVersion,
		dbMgr.DB(),
		securitySvc,
		auditSvc,
		func(newPath string, compID string) (*sql.DB, error) {
			return rt.SwitchDatabase(newPath, compID)
		},
	)
	if err != nil {
		return cleanupOnErr(fmt.Errorf("init company service: %w", err))
	}
	rt.Company = companySvc
	backupSvc.SetCompanyProvider(companySvc)
	gdriveSvc.SetCompanyProvider(companySvc)

	tallySvc := tally.NewService(dbMgr.DB(), boeEntrySvc, securitySvc, auditSvc, companySvc.GetActiveID)
	tallySvc.SetAIRunner(aiSvc)
	rt.Tally = tallySvc

	gmailAgentSvc := gmail_agent.NewService(dbMgr.DB(), securitySvc, auditSvc, keyStore, companySvc.GetActiveID(), dbKey)
	gmailAgentSvc.SetAIExtractor(aiSvc)
	gmailAgentSvc.SetScheduledAIExtractor(ai.NewSystemLogisticsExtractor(aiSvc))
	gmailAgentSvc.SetVendorMemory(aiSvc)
	gmailAgentSvc.SetExpensesService(expSvc)
	gmailAgentSvc.SetBOEService(boeSvc)
	gmailAgentSvc.SetPaymentPOService(paymentPOSvc)
	gmailAgentSvc.SetRestoreControl(restoreCtrl)
	sched.SetGmailRunner(gmailAgentSvc)
	rt.GmailAgent = gmailAgentSvc

	mobileSyncSvc := mobile_sync.NewService(securitySvc, backupSvc, companySvc, auditSvc, keyStore, cfg.Paths.BackupsDir, cfg.AppVersion, logger)
	mobileSyncSvc.SetDB(dbMgr.DB())
	rt.MobileSync = mobileSyncSvc

	healthSvc := health.NewService(
		dbMgr.DB(),
		dbMgr,
		cfg.Paths.DatabasePath,
		securitySvc,
		backupSvc,
		workflowSvc,
		mobileSyncSvc,
		gdriveSvc,
		cfg.Paths,
	)
	rt.HealthService = healthSvc

	// If a secondary company was active in companies_registry.json, mount its database now
	// after all services are attached so RebindServices propagates the active DB everywhere.
	if activeComp, activeErr := companySvc.GetActiveCompany(); activeErr == nil && strings.TrimSpace(activeComp.DatabasePath) != "" {
		cleanActive := filepath.Clean(activeComp.DatabasePath)
		cleanDefault := filepath.Clean(cfg.Paths.DatabasePath)
		if !strings.EqualFold(cleanActive, cleanDefault) {
			if _, statErr := os.Stat(cleanActive); statErr == nil {
				if _, swErr := rt.SwitchDatabase(cleanActive, activeComp.ID); swErr != nil {
					logger.Warn("failed to mount persisted active company database on startup; staying on default", "companyID", activeComp.ID, "path", cleanActive, "error", swErr)
				}
			} else {
				logger.Warn("persisted active company database file not found on startup; staying on default", "companyID", activeComp.ID, "path", cleanActive, "error", statErr)
			}
		}
	}

	if !cfg.ReadOnlyGuard {
		if recErr := tallySvc.RecoverInterruptedPushes(); recErr != nil {
			logger.Warn("tally: failed to recover interrupted pushes on startup", "error", recErr)
		}
	}

	if cfg.DisableScheduler {
		logger.Info("background scheduler disabled via IMPORT_MANAGER_DISABLE_SCHEDULER=1")
	} else if !cfg.RecoveryMode {
		sched.Start()
	}

	if cfg.DisableMobileSync {
		logger.Info("mobile sync server disabled via IMPORT_MANAGER_DISABLE_MOBILE_SYNC=1")
	} else if !cfg.RecoveryMode && mobileSyncSvc.IsEnabled() {
		_ = mobileSyncSvc.Start(mobile_sync.DefaultMobileSyncPort)
	}

	return rt, nil
}

// SwitchDatabase dynamically switches the application's active database connection
// to another company database file, migrating schema and rebinding all active services.
func (r *Runtime) SwitchDatabase(targetPath string, compID string) (*sql.DB, error) {
	if r.RestoreControl != nil && r.RestoreControl.IsRestoring() {
		return nil, errors.New("cannot switch company while database maintenance or restore is in progress")
	}

	if r.Scheduler != nil {
		r.Scheduler.Stop()
	}

	if r.DB != nil {
		_ = r.DB.CheckpointWAL()
	}

	newMgr, err := connection.OpenEncrypted(targetPath, r.DBKey)
	if err != nil {
		if r.Scheduler != nil && !r.Config.RecoveryMode && !r.Config.DisableScheduler {
			r.Scheduler.Start()
		}
		return nil, fmt.Errorf("open target company database: %w", err)
	}

	ctx := context.Background()
	_, err = migrations.Run(ctx, newMgr.DB(), r.Config.AppVersion, nil)
	if err != nil {
		_ = newMgr.Close()
		if r.Scheduler != nil && !r.Config.RecoveryMode && !r.Config.DisableScheduler {
			r.Scheduler.Start()
		}
		return nil, fmt.Errorf("migrate target company database: %w", err)
	}

	integ, err := integrity.Verify(newMgr.DB())
	if err != nil || !integ.IntegrityOK {
		_ = newMgr.Close()
		if r.Scheduler != nil && !r.Config.RecoveryMode && !r.Config.DisableScheduler {
			r.Scheduler.Start()
		}
		return nil, fmt.Errorf("target company database integrity check failed: %v", err)
	}

	// Pause new Tally operations and wait for any in-flight push BEFORE RebindServices
	// mutates r.BOEEntry, r.Security, r.Audit, or closes oldDB.
	if r.Tally != nil {
		r.Tally.BeginDBSwitch()
	}

	oldDB := r.DB
	r.DB = newMgr
	r.Config.Paths.DatabasePath = targetPath

	r.RebindServices(newMgr.DB(), newMgr, targetPath)

	if r.Company != nil {
		r.Company.SetActiveDB(newMgr.DB())
	}
	activeCompID := strings.TrimSpace(compID)
	if activeCompID == "" && r.Company != nil {
		if activeComp, cErr := r.Company.GetActiveCompany(); cErr == nil {
			activeCompID = activeComp.ID
		}
	}
	if r.GmailAgent != nil {
		r.GmailAgent.SetDB(newMgr.DB(), activeCompID)
	}
	if r.Tally != nil {
		r.Tally.SetDB(newMgr.DB(), activeCompID)
	}
	if oldDB != nil {
		_ = oldDB.Close()
	}

	if h, hErr := newMgr.Health(); hErr == nil {
		r.Health = h
	}
	r.Integrity = integ

	if r.Scheduler != nil && !r.Config.RecoveryMode && !r.Config.DisableScheduler {
		r.Scheduler.Start()
	}

	r.Logger.Info("switched active company database", "companyID", compID, "path", targetPath)
	return newMgr.DB(), nil
}

// RebindServices propagates a newly opened database connection to all initialized domain services.
func (r *Runtime) RebindServices(newDB *sql.DB, newMgr *connection.Manager, newPath string) {
	if r.Audit != nil {
		r.Audit.SetDB(newDB)
	}
	if r.Security != nil {
		r.Security.SetDB(newDB)
	}
	if r.Options != nil {
		r.Options.SetDB(newDB)
	}
	if r.Suppliers != nil {
		r.Suppliers.SetDB(newDB)
	}
	if r.Items != nil {
		r.Items.SetDB(newDB)
	}
	if r.Shipments != nil {
		r.Shipments.SetDB(newDB)
	}
	if r.ShipmentWizard != nil {
		r.ShipmentWizard.SetDB(newDB)
	}
	if r.Invoices != nil {
		r.Invoices.SetDB(newDB)
	}
	if r.InvoiceWizard != nil {
		r.InvoiceWizard.SetDB(newDB)
	}
	if r.PaymentPO != nil {
		r.PaymentPO.SetDB(newDB)
	}
	if r.BOE != nil {
		r.BOE.SetDB(newDB)
	}
	if r.BOEEntry != nil {
		r.BOEEntry.SetDB(newDB)
	}
	if r.BOESummary != nil {
		r.BOESummary.SetDB(newDB)
	}
	if r.CBICRates != nil {
		r.CBICRates.SetDB(newDB)
	}
	if r.Insurance != nil {
		r.Insurance.SetDB(newDB)
	}
	if r.Expenses != nil {
		r.Expenses.SetDB(newDB)
		if r.Shipments != nil {
			r.Shipments.SetChecklistProvider(r.Expenses)
		}
		if r.ShipmentWizard != nil {
			r.ShipmentWizard.SetChecklistProvider(r.Expenses)
		}
	}
	if r.ExpenseReports != nil {
		r.ExpenseReports.SetDB(newDB)
	}
	if r.Reports != nil {
		r.Reports.SetDB(newDB)
	}
	if r.RoDTEP != nil {
		r.RoDTEP.SetDB(newDB)
	}
	if r.CEPA != nil {
		r.CEPA.SetDB(newDB)
	}
	if r.Dashboard != nil {
		r.Dashboard.SetDB(newDB)
	}
	if r.Settings != nil {
		r.Settings.SetDB(newDB)
	}
	if r.AI != nil {
		r.AI.SetDB(newDB)
	}
	if r.Copilot != nil {
		r.Copilot.SetDB(newDB)
	}
	if r.Backup != nil {
		r.Backup.SetDB(newDB)
	}
	if r.GoogleDrive != nil {
		r.GoogleDrive.SetDB(newDB)
	}
	if r.RecycleBin != nil {
		r.RecycleBin.SetDB(newDB)
	}
	if r.DatabaseManagement != nil {
		r.DatabaseManagement.SetDB(newDB, newMgr, newPath)
	}
	if r.WorkflowRunner != nil {
		r.WorkflowRunner.SetDB(newDB)
	}
	if r.MemoryMgr != nil {
		r.MemoryMgr.SetDB(newMgr)
	}
	if r.HealthService != nil {
		r.HealthService.SetDB(newDB, newMgr, newPath)
	}
	if r.Copilot != nil {
		r.Copilot.CancelAllRuns()
	}
	if r.MobileSync != nil {
		r.MobileSync.SetDB(newDB)
		// The opt-in setting is stored per company: start or stop the listener to match it.
		if !r.Config.RecoveryMode && !r.Config.DisableMobileSync {
			if err := r.MobileSync.ApplyEnabledSetting(); err != nil && r.Logger != nil {
				r.Logger.Warn("mobile sync: could not apply opt-in setting after company switch", "error", err)
			}
		}
	}
}

// SwitchCompany dynamically switches active company context and returns the newly active profile.
func (r *Runtime) SwitchCompany(compID string) (models.Company, error) {
	if r.Company == nil {
		return models.Company{}, errors.New("company service not initialized")
	}
	return r.Company.SwitchCompany(compID)
}

// Shutdown flushes and closes open database and log handles cleanly.
func (r *Runtime) Shutdown() error {
	var firstErr error
	if r.Copilot != nil {
		r.Copilot.CancelAllRuns()
	}
	if r.MobileSync != nil {
		_ = r.MobileSync.Stop()
	}
	if r.MemoryMgr != nil {
		_ = r.MemoryMgr.Close()
	}
	if r.Scheduler != nil {
		r.Scheduler.Stop()
	}
	if r.DB != nil {
		if err := r.DB.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if r.Logger != nil {
		r.Logger.Info("runtime shutdown complete")
		if err := r.Logger.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
