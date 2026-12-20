package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"log"
	"os"
	"sync/atomic"

	"github.com/janayuv/import-manager-next/backend/app/bootstrap"
	"github.com/janayuv/import-manager-next/backend/app/config"
	"github.com/janayuv/import-manager-next/backend/app/lifecycle"
	"github.com/janayuv/import-manager-next/backend/services/ai_copilot"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/mobile_sync"
	"github.com/janayuv/import-manager-next/backend/services/security"
	"github.com/janayuv/import-manager-next/backend/services/shipment"
	"github.com/janayuv/import-manager-next/backend/services/tally"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	if code := run(); code != 0 {
		os.Exit(code)
	}
}

func marshalWailsError(err error) []byte {
	var authErr *security.AuthError
	if errors.As(err, &authErr) && authErr != nil {
		b, mErr := json.Marshal(authErr)
		if mErr == nil {
			return b
		}
	}
	var confErr *shipment.ErrConfirmationRequired
	if errors.As(err, &confErr) && confErr != nil {
		b, mErr := json.Marshal(confErr)
		if mErr == nil {
			return b
		}
	}
	return nil
}

func run() int {
	// Initialize Wails application & SingleInstance lock BEFORE opening SQLCipher
	// or running startup recovery/migrations so a duplicate instance exits before
	// touching the live database.
	var windowPtr atomic.Pointer[application.WebviewWindow]
	roGuard := newReadOnlyGuard()
	app := application.New(application.Options{
		Name:         config.AppName,
		Description:  "Import Manager Next Generation Desktop ERP",
		MarshalError: marshalWailsError,
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(assets),
			Middleware: roGuard.Middleware(),
		},
		Windows: devWindowsOptions(),
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "com.janayuv.import-manager-next",
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				if w := windowPtr.Load(); w != nil {
					w.Show()
					w.Focus()
				}
			},
		},
	})

	rt, err := bootstrap.Initialize(os.Args[1:], "")
	if err != nil {
		log.Printf("Import Manager failed to initialize: %v", err)
		return 1
	}
	coord := lifecycle.NewCoordinator(rt)
	defer func() {
		if shutdownErr := coord.Close(); shutdownErr != nil {
			log.Printf("shutdown warning: %v", shutdownErr)
		}
	}()

	appService := NewAppService(rt)
	services := []application.Service{
		application.NewService(appService),
		application.NewService(rt.Memory),
		application.NewService(rt.Security),
		application.NewService(audit.NewQueryService(rt.Audit)),
		application.NewService(rt.Options),
		application.NewService(rt.Suppliers),
		application.NewService(rt.Items),
		application.NewService(rt.Shipments),
		application.NewService(rt.ShipmentWizard),
		application.NewService(rt.Invoices),
		application.NewService(rt.InvoiceWizard),
		application.NewService(rt.PaymentPO),
		application.NewService(rt.BOE),
		application.NewService(rt.BOEEntry),
		application.NewService(rt.BOESummary),
		application.NewService(rt.CBICRates),
		application.NewService(rt.Insurance),
		application.NewService(rt.Expenses),
		application.NewService(rt.ExpenseReports),
		application.NewService(rt.Reports),
		application.NewService(rt.RoDTEP),
		application.NewService(rt.CEPA),
		application.NewService(rt.Dashboard),
		application.NewService(rt.Settings),
		application.NewService(rt.AI),
		application.NewService(ai_copilot.NewControlService(rt.Copilot)),
		application.NewService(rt.GmailAgent),
		application.NewService(rt.Backup),
		application.NewService(rt.GoogleDrive),
		application.NewService(rt.RecycleBin),
		application.NewService(rt.DatabaseManagement),
		application.NewService(rt.Workflow),
		application.NewService(rt.Updater),
		application.NewService(rt.Company),
		application.NewService(tally.NewControlService(rt.Tally)),
		application.NewService(mobile_sync.NewControlService(rt.MobileSync)),
		application.NewService(rt.HealthService),
	}
	roGuard.RegisterServices(services, rt.Logger)
	for _, svc := range services {
		app.RegisterService(svc)
	}

	rt.Updater.SetBusyCheck(func() error {
		if rt.RestoreControl != nil && rt.RestoreControl.IsRestoring() {
			return errors.New("cannot update while a database restore or maintenance operation is in progress; please wait and retry")
		}
		if rt.Backup != nil && rt.Backup.IsOperationRunning() {
			return errors.New("cannot update while a backup operation is in progress; please wait and retry")
		}
		if rt.GoogleDrive != nil && rt.GoogleDrive.IsUploadRunning() {
			return errors.New("cannot update while a Google Drive upload is in progress; please wait and retry")
		}
		if rt.Company != nil && rt.Company.IsSwitching() {
			return errors.New("cannot update while switching companies; please wait and retry")
		}
		if rt.Tally != nil && rt.Tally.IsPushInProgress() {
			return errors.New("cannot update while a Tally voucher push is in progress; please wait and retry")
		}
		return nil
	})
	rt.Updater.SetPreUpdateBackup(func(ctx context.Context) error {
		if rt.Backup == nil {
			return nil
		}
		if _, snapErr := rt.Backup.CreatePreUpdateSnapshot(ctx, "updater", "Pre-update automatic snapshot before updating from v"+rt.Config.AppVersion); snapErr != nil {
			return snapErr
		}
		_ = rt.Backup.PrunePreUpdateSnapshots(3)
		return nil
	})
	rt.Updater.SetQuitFunc(func() {
		app.Quit()
	})

	rt.GmailAgent.SetEventEmitter(func(name string, data any) {
		app.Event.Emit(name, data)
	})
	rt.Copilot.SetEventEmitter(func(name string, data any) {
		app.Event.Emit(name, data)
	})

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Import Manager — Next Generation ERP",
		Width:            1360,
		Height:           840,
		MinWidth:         1024,
		MinHeight:        680,
		BackgroundColour: application.NewRGB(248, 250, 252),
		URL:              "/",
	})
	windowPtr.Store(window)

	// Premium desktop lifecycle memory management:
	// System-initiated trims use AutoTrim directly (no session/audit required, rate-limited).
	window.OnWindowEvent(events.Common.WindowMinimise, func(e *application.WindowEvent) {
		go func() {
			if _, ran := rt.MemoryMgr.AutoTrim("minimise", true); ran {
				rt.Logger.Info("window minimized: executing background working set trim")
			}
		}()
	})

	window.OnWindowEvent(events.Common.WindowFocus, func(e *application.WindowEvent) {
		rt.MemoryMgr.Touch()
	})

	// Low memory pressure handling from OS
	app.Event.OnApplicationEvent(events.Common.LowMemory, func(e *application.ApplicationEvent) {
		go func() {
			if _, ran := rt.MemoryMgr.AutoTrim("low-memory", true); ran {
				rt.Logger.Warn("system low memory detected: executed aggressive memory trim")
			}
		}()
	})

	// Sleep / Hibernate preparation (synchronous & forced: always flush WAL before sleep)
	app.Event.OnApplicationEvent(events.Common.SystemWillSleep, func(e *application.ApplicationEvent) {
		rt.Logger.Info("system sleep detected: flushing database WAL and trimming memory")
		rt.MemoryMgr.ForceTrim("sleep", true)
	})

	if err := app.Run(); err != nil {
		rt.Logger.Error("application exited with error", "error", err)
		log.Printf("application exited with error: %v", err)
		return 1
	}
	return 0
}
