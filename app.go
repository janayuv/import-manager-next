package main

import (
	"context"
	"errors"
	"runtime"
	"time"

	"github.com/janayuv/import-manager-next/backend/app/bootstrap"
	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/integrity"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
	"github.com/janayuv/import-manager-next/backend/memory"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/health"
	"github.com/janayuv/import-manager-next/backend/services/updater"
	winpaths "github.com/janayuv/import-manager-next/backend/windows"
)

// BootstrapInfo exposes core runtime diagnostics, schema status, and SQLCipher health to the React frontend.
type BootstrapInfo struct {
	AppName       string                `json:"appName"`
	AppVersion    string                `json:"appVersion"`
	GoVersion     string                `json:"goVersion"`
	OS            string                `json:"os"`
	Arch          string                `json:"arch"`
	RecoveryMode  bool                  `json:"recoveryMode"`
	SchemaVersion int                   `json:"schemaVersion"`
	Paths         winpaths.AppPaths     `json:"paths"`
	Database      connection.HealthInfo `json:"database"`
	Integrity     integrity.Report      `json:"integrity"`
	Memory        memory.Stats          `json:"memory"`
	ActiveCompany models.Company        `json:"activeCompany"`
}

// AppService provides application metadata, runtime paths, and SQLCipher database health bindings.
type AppService struct {
	rt *bootstrap.Runtime
}

// NewAppService constructs the root Wails-bound service.
func NewAppService(rt *bootstrap.Runtime) *AppService {
	return &AppService{rt: rt}
}

// GetBootstrapInfo returns verified startup configuration, migration version, and SQLCipher health status.
func (s *AppService) GetBootstrapInfo() (BootstrapInfo, error) {
	health, err := s.rt.DB.Health()
	if err != nil {
		return BootstrapInfo{}, err
	}
	integ, err := integrity.Verify(s.rt.DB.DB())
	if err != nil {
		return BootstrapInfo{}, err
	}
	integ.RecoveredWrites = s.rt.Integrity.RecoveredWrites

	var activeComp models.Company
	if s.rt.Company != nil {
		activeComp, _ = s.rt.Company.GetActiveCompany()
	}

	return BootstrapInfo{
		AppName:       s.rt.Config.AppName,
		AppVersion:    s.rt.Config.AppVersion,
		GoVersion:     runtime.Version(),
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		RecoveryMode:  s.rt.Config.RecoveryMode,
		SchemaVersion: s.rt.MigrationResult.CurrentVersion,
		Paths:         s.rt.Config.Paths,
		Database:      health,
		Integrity:     integ,
		Memory:        s.rt.MemoryMgr.GetStats(),
		ActiveCompany: activeComp,
	}, nil
}

// GetMemoryStats returns real-time operating system working set and Go heap allocation metrics.
func (s *AppService) GetMemoryStats() (memory.Stats, error) {
	return s.rt.Memory.GetMemoryStats()
}

// ReportActivity marks real user interaction from the frontend heartbeat to reset the idle timer.
func (s *AppService) ReportActivity() {
	s.rt.Memory.ReportActivity()
}

// TrimMemory requests immediate process working set release, database cache purge, and runtime GC.
func (s *AppService) TrimMemory(aggressive bool) (memory.TrimResult, error) {
	return s.rt.Memory.OptimizeMemory(aggressive)
}

// CheckDatabaseHealth executes a live SQLCipher cipher/WAL/FK/integrity probe.
func (s *AppService) CheckDatabaseHealth() (connection.HealthInfo, error) {
	return s.rt.DB.Health()
}

// ListSchemaMigrations returns applied migration history with SHA-256 checksums and execution timings.
func (s *AppService) ListSchemaMigrations() ([]migrations.AppliedRecord, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return migrations.ListApplied(ctx, s.rt.DB.DB())
}

// CheckForUpdate queries GitHub for client updates.
func (s *AppService) CheckForUpdate() (updater.UpdateCheckResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return s.rt.Updater.CheckForUpdate(ctx)
}

// DownloadUpdate downloads the update binary/installer from GitHub.
func (s *AppService) DownloadUpdate(downloadURL, assetName string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	return s.rt.Updater.DownloadUpdate(ctx, downloadURL, assetName)
}

// ApplyUpdate launches the downloaded installer.
func (s *AppService) ApplyUpdate(installerPath string) error {
	return s.rt.Updater.ApplyUpdate(installerPath)
}

// OpenExternalURL opens a URL in the user's default browser.
func (s *AppService) OpenExternalURL(url string) error {
	return s.rt.Updater.OpenURL(url)
}

// ListCompanies returns all registered companies with their metadata and database paths.
func (s *AppService) ListCompanies() ([]models.Company, error) {
	if s.rt.Company == nil {
		return nil, errors.New("company service not initialized")
	}
	return s.rt.Company.ListCompanies()
}

// GetActiveCompany returns details for the currently active company database.
func (s *AppService) GetActiveCompany() (models.Company, error) {
	if s.rt.Company == nil {
		return models.Company{}, errors.New("company service not initialized")
	}
	return s.rt.Company.GetActiveCompany()
}

// CreateCompany provisions an isolated encrypted database for a new corporate entity.
func (s *AppService) CreateCompany(input models.CreateCompanyInput) (models.Company, error) {
	if s.rt.Company == nil {
		return models.Company{}, errors.New("company service not initialized")
	}
	return s.rt.Company.CreateCompany(input)
}

// UpdateCompany updates corporate identity, tax registrations, or bank details.
func (s *AppService) UpdateCompany(input models.UpdateCompanyInput) (models.Company, error) {
	if s.rt.Company == nil {
		return models.Company{}, errors.New("company service not initialized")
	}
	return s.rt.Company.UpdateCompany(input)
}

// SwitchCompany dynamically switches the active database context to the specified company.
func (s *AppService) SwitchCompany(companyID string) (models.Company, error) {
	if s.rt.Company == nil {
		return models.Company{}, errors.New("company service not initialized")
	}
	return s.rt.Company.SwitchCompany(companyID)
}

// DeleteCompany removes a company from the registry and archives its database file.
func (s *AppService) DeleteCompany(companyID string) error {
	if s.rt.Company == nil {
		return errors.New("company service not initialized")
	}
	return s.rt.Company.DeleteCompany(companyID)
}

// GetSystemHealthSummary returns the aggregated 12-indicator health status.
func (s *AppService) GetSystemHealthSummary() (health.SystemHealthSummary, error) {
	if s.rt.HealthService == nil {
		return health.SystemHealthSummary{}, errors.New("health service not initialized")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return s.rt.HealthService.GetHealthSummary(ctx)
}

// RunManualIntegrityCheck executes a PRAGMA integrity_check.
func (s *AppService) RunManualIntegrityCheck() (string, error) {
	if s.rt.HealthService == nil {
		return "", errors.New("health service not initialized")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return s.rt.HealthService.RunManualIntegrityCheck(ctx)
}

// RunVerifiedBackup triggers an immediate on-demand verified backup.
func (s *AppService) RunVerifiedBackup() (models.BackupRecord, error) {
	if s.rt.HealthService == nil {
		return models.BackupRecord{}, errors.New("health service not initialized")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	return s.rt.HealthService.RunVerifiedBackup(ctx)
}

// RunIdempotentJobRecovery recovers a stuck background job.
func (s *AppService) RunIdempotentJobRecovery(jobID string) error {
	if s.rt.HealthService == nil {
		return errors.New("health service not initialized")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.rt.HealthService.RunIdempotentJobRecovery(ctx, jobID)
}
