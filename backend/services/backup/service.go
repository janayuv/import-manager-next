package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/janayuv/import-manager-next/backend/crypto"
	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/transactions"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

// CloudBackupUploader uploads verified local backups to a remote cloud destination (e.g. Google Drive).
type CloudBackupUploader interface {
	UploadScheduledBackup(ctx context.Context, actor, localFilePath string) (models.GoogleDriveRemoteFile, error)
}

// ActiveCompanyProvider resolves the currently active company metadata.
type ActiveCompanyProvider interface {
	GetActiveCompany() (models.Company, error)
}

// Service manages IMBK2 encrypted backups, IMBK2/IMBK1 restore workflows, .imkey export/import, and schedules.
type Service struct {
	db              *sql.DB
	security        *security.Service
	audit           *audit.Service
	secrets         crypto.SecretStore
	restoreCtrl     *connection.RestoreControl
	cloudUploader   CloudBackupUploader
	companyProvider ActiveCompanyProvider
	backupsDir      string
	tempDir         string
	dbKey           string
	execMu          sync.Mutex
	stateMu         sync.RWMutex
	activeOps       atomic.Int32
}

// IsOperationRunning returns true while any backup, safety snapshot, restore, or cloud backup sync is in progress.
func (s *Service) IsOperationRunning() bool {
	return s.activeOps.Load() > 0
}

// NewService constructs a Backup Service instance.
func NewService(
	db *sql.DB,
	sec *security.Service,
	aud *audit.Service,
	secrets crypto.SecretStore,
	restoreCtrl *connection.RestoreControl,
	backupsDir string,
	tempDir string,
	dbKey string,
) *Service {
	return &Service{
		db:          db,
		security:    sec,
		audit:       aud,
		secrets:     secrets,
		restoreCtrl: restoreCtrl,
		backupsDir:  backupsDir,
		tempDir:     tempDir,
		dbKey:       dbKey,
	}
}

// SetCloudUploader attaches a cloud backup uploader (e.g. Google Drive) to the backup service.
func (s *Service) SetCloudUploader(uploader CloudBackupUploader) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.cloudUploader = uploader
}

// SetCompanyProvider attaches the active company provider so backups and restores are scoped and verified per company.
func (s *Service) SetCompanyProvider(provider ActiveCompanyProvider) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.companyProvider = provider
}

func sanitizeCompanySlug(shortCode string) string {
	upper := strings.ToUpper(strings.TrimSpace(shortCode))
	var b strings.Builder
	for _, r := range upper {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "PRIMARY"
	}
	return b.String()
}

func (s *Service) activeCompanyIdentity() models.BackupCompanyIdentity {
	s.stateMu.RLock()
	db := s.db
	provider := s.companyProvider
	s.stateMu.RUnlock()

	if ident, err := transactions.ReadCompanyIdentity(db); err == nil && ident != nil && ident.CompanyID != "" {
		if (ident.Name == "" || ident.ShortCode == "") && provider != nil {
			if activeComp, cErr := provider.GetActiveCompany(); cErr == nil && strings.EqualFold(activeComp.ID, ident.CompanyID) {
				if ident.Name == "" {
					ident.Name = activeComp.Name
				}
				if ident.ShortCode == "" {
					ident.ShortCode = activeComp.ShortCode
				}
			}
		}
		if ident.ShortCode == "" {
			ident.ShortCode = "PRIMARY"
		}
		return *ident
	}

	if provider != nil {
		if activeComp, err := provider.GetActiveCompany(); err == nil && strings.TrimSpace(activeComp.ID) != "" {
			shortCode := strings.TrimSpace(activeComp.ShortCode)
			if shortCode == "" {
				shortCode = "PRIMARY"
			}
			return models.BackupCompanyIdentity{
				CompanyID: activeComp.ID,
				Name:      activeComp.Name,
				ShortCode: shortCode,
				GSTIN:     activeComp.GSTIN,
				IECCode:   activeComp.IECCode,
			}
		}
	}

	return models.BackupCompanyIdentity{
		CompanyID: "comp_default",
		Name:      "Primary Company",
		ShortCode: "PRIMARY",
	}
}

func (s *Service) companyBackupsDir() string {
	slug := sanitizeCompanySlug(s.activeCompanyIdentity().ShortCode)
	return filepath.Join(s.backupsDir, slug)
}

// GetBackupsDirectory returns the local directory where encrypted backups are stored for the active company.
func (s *Service) GetBackupsDirectory() (string, error) {
	if _, err := s.security.RequireAnyPermission(security.PermBackupCreate, security.PermBackupRestore, security.PermBackupSchedule, security.PermBackupSettings); err != nil {
		return "", err
	}
	return s.companyBackupsDir(), nil
}

// SetDB rebinds the service to an active database handle.
func (s *Service) SetDB(db *sql.DB) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.db = db
}

func (s *Service) resolvePassphrase(supplied string) (string, error) {
	if trimmed := strings.TrimSpace(supplied); trimmed != "" {
		return trimmed, nil
	}
	if s.secrets != nil {
		if saved, err := s.secrets.GetSecret(crypto.BackupPassphraseAccount); err == nil && strings.TrimSpace(saved) != "" {
			return saved, nil
		}
	}
	return "", errors.New("backup passphrase is required (supply one or save it in credential manager)")
}

// SaveBackupPassphrase stores the default backup passphrase in Windows Credential Manager.
func (s *Service) SaveBackupPassphrase(passphrase string) error {
	sess, err := s.security.RequirePermission(security.PermBackupSettings)
	if err != nil {
		return err
	}
	if strings.TrimSpace(passphrase) == "" {
		return errors.New("passphrase cannot be empty")
	}
	if s.secrets == nil {
		return errors.New("credential store unavailable")
	}
	if err := s.secrets.SetSecret(crypto.BackupPassphraseAccount, passphrase); err != nil {
		return err
	}
	_ = s.audit.RecordTableAudit("backup_settings", "passphrase", "UPDATE", sess.UserID, nil, map[string]string{"saved": "true"}, nil)
	return nil
}

// HasSavedBackupPassphrase reports whether a default backup passphrase exists in Credential Manager.
func (s *Service) HasSavedBackupPassphrase() (bool, error) {
	if _, err := s.security.RequireAnyPermission(security.PermBackupCreate, security.PermBackupRestore, security.PermBackupSettings); err != nil {
		return false, err
	}
	if s.secrets == nil {
		return false, nil
	}
	val, err := s.secrets.GetSecret(crypto.BackupPassphraseAccount)
	return err == nil && strings.TrimSpace(val) != "", nil
}

// ClearBackupPassphrase removes any saved backup passphrase from Credential Manager.
func (s *Service) ClearBackupPassphrase() error {
	sess, err := s.security.RequirePermission(security.PermBackupSettings)
	if err != nil {
		return err
	}
	if s.secrets == nil {
		return nil
	}
	if err := s.secrets.DeleteSecret(crypto.BackupPassphraseAccount); err != nil {
		return err
	}
	_ = s.audit.RecordTableAudit("backup_settings", "passphrase", "DELETE", sess.UserID, nil, nil, nil)
	return nil
}

func normalizeBackupDestination(dest string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(dest)) {
	case "", "local":
		return "local", nil
	case "gdrive", "drive":
		return "gdrive", nil
	case "both", "local+gdrive":
		return "both", nil
	default:
		return "", fmt.Errorf("unsupported backup destination %q (expected 'local', 'gdrive', or 'both')", dest)
	}
}

func isCloudDestination(dest string) bool {
	return dest == "gdrive" || dest == "both"
}

// CreateBackup builds an atomic hot snapshot via VACUUM INTO, encrypts it as IMBK2 + .sha256, and logs it.
// When destination is "gdrive" or "both", it also uploads the verified archive to Google Drive.
func (s *Service) CreateBackup(req models.CreateBackupRequest) (models.BackupRecord, error) {
	ctx := context.Background()
	sess, err := s.security.RequirePermission(security.PermBackupCreate)
	if err != nil {
		return models.BackupRecord{}, err
	}
	s.activeOps.Add(1)
	defer s.activeOps.Add(-1)

	if err := s.restoreCtrl.RequireIdle(); err != nil {
		return models.BackupRecord{}, err
	}
	passphrase, err := s.resolvePassphrase(req.Passphrase)
	if err != nil {
		return models.BackupRecord{}, err
	}
	dest, err := normalizeBackupDestination(req.Destination)
	if err != nil {
		return models.BackupRecord{}, err
	}
	slug := sanitizeCompanySlug(s.activeCompanyIdentity().ShortCode)
	outDir := strings.TrimSpace(req.OutputDir)
	if outDir == "" {
		outDir = s.companyBackupsDir()
	}

	rec, err := s.createEncryptedBackupInternal(ctx, sess.UserID, passphrase, dest, outDir, fmt.Sprintf("%s_backup", slug), req.Notes, 0, true)
	if err != nil {
		return models.BackupRecord{}, err
	}

	if req.SavePassToKey && s.secrets != nil && strings.TrimSpace(req.Passphrase) != "" {
		_ = s.secrets.SetSecret(crypto.BackupPassphraseAccount, req.Passphrase)
	}

	if isCloudDestination(dest) {
		if err := s.syncRecordToCloud(ctx, sess.UserID, &rec); err != nil {
			_ = s.audit.RecordTableAudit("backups", fmt.Sprintf("%d", rec.ID), "CREATE", sess.UserID, nil, rec, nil)
			return rec, fmt.Errorf("local backup created (%s), but Google Drive upload failed: %w", rec.Filename, err)
		}
	}

	_ = s.audit.RecordTableAudit("backups", fmt.Sprintf("%d", rec.ID), "CREATE", sess.UserID, nil, rec, nil)
	return rec, nil
}

// CreateSafetySnapshot creates a mandatory pre-operation encrypted safety backup on disk (usable by Restore & Migration).
func (s *Service) CreateSafetySnapshot(ctx context.Context, actor, passphrase, notes string) (models.BackupRecord, error) {
	s.activeOps.Add(1)
	defer s.activeOps.Add(-1)

	if strings.TrimSpace(passphrase) == "" {
		if s.secrets != nil {
			if saved, err := s.secrets.GetSecret(crypto.BackupPassphraseAccount); err == nil && saved != "" {
				passphrase = saved
			}
		}
	}
	if strings.TrimSpace(passphrase) == "" {
		passphrase = s.dbKey
	}
	slug := sanitizeCompanySlug(s.activeCompanyIdentity().ShortCode)
	return s.createEncryptedBackupInternal(ctx, actor, passphrase, "local", s.companyBackupsDir(), fmt.Sprintf("safety_backup_%s", slug), notes, 0, false)
}

// CreatePreUpdateSnapshot creates an encrypted pre-update snapshot using the pre_update_ prefix
// so update retention pruning never affects safety_backup_* restore/migration snapshots.
func (s *Service) CreatePreUpdateSnapshot(ctx context.Context, actor, notes string) (models.BackupRecord, error) {
	s.activeOps.Add(1)
	defer s.activeOps.Add(-1)

	passphrase, _ := s.resolvePassphrase("")
	if strings.TrimSpace(passphrase) == "" {
		passphrase = s.dbKey
	}
	slug := sanitizeCompanySlug(s.activeCompanyIdentity().ShortCode)
	return s.createEncryptedBackupInternal(ctx, actor, passphrase, "local", s.companyBackupsDir(), fmt.Sprintf("pre_update_%s", slug), notes, 0, false)
}

// PrunePreUpdateSnapshots removes older pre_update_*.imbk2 files (and .sha256 sidecars), keeping the newest keep files.
func (s *Service) PrunePreUpdateSnapshots(keep int) error {
	if keep < 1 {
		keep = 1
	}
	targetDir := s.companyBackupsDir()
	entries, err := os.ReadDir(targetDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read backups directory: %w", err)
	}
	type candidate struct {
		name    string
		modTime time.Time
	}
	var list []candidate
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "pre_update_") || !strings.HasSuffix(name, ".imbk2") {
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			continue
		}
		list = append(list, candidate{name: name, modTime: info.ModTime()})
	}
	sort.Slice(list, func(i, j int) bool {
		if !list[i].modTime.Equal(list[j].modTime) {
			return list[i].modTime.After(list[j].modTime)
		}
		return list[i].name > list[j].name
	})
	for i := keep; i < len(list); i++ {
		target := filepath.Join(targetDir, list[i].name)
		_ = os.Remove(target)
		_ = os.Remove(target + ".sha256")
	}
	return nil
}

func (s *Service) createEncryptedBackupInternal(
	ctx context.Context,
	actor string,
	passphrase string,
	destination string,
	outDir string,
	prefix string,
	notes string,
	scheduleID int64,
	recordInTable bool,
) (models.BackupRecord, error) {
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return models.BackupRecord{}, fmt.Errorf("prepare backup directory: %w", err)
	}
	if err := os.MkdirAll(s.tempDir, 0o700); err != nil {
		return models.BackupRecord{}, fmt.Errorf("prepare temp directory: %w", err)
	}

	stamp := time.Now().UTC().Format("20060102_150405.000000000")
	stamp = strings.ReplaceAll(stamp, ".", "_")
	snapPath := filepath.Join(s.tempDir, fmt.Sprintf("%s_snap_%s.db", prefix, stamp))
	_ = os.Remove(snapPath)
	defer os.Remove(snapPath)

	if err := s.exportConsistentSnapshot(ctx, snapPath); err != nil {
		return models.BackupRecord{}, err
	}

	snapBytes, err := os.ReadFile(snapPath)
	if err != nil {
		return models.BackupRecord{}, fmt.Errorf("read snapshot payload: %w", err)
	}

	encBytes, err := crypto.EncryptBackupIMBK2(snapBytes, passphrase)
	if err != nil {
		return models.BackupRecord{}, err
	}

	filename := fmt.Sprintf("%s_%s.imbk2", prefix, stamp)
	targetPath := filepath.Join(outDir, filename)
	tmpTargetPath := targetPath + ".tmp"
	if err := os.WriteFile(tmpTargetPath, encBytes, 0o600); err != nil {
		return models.BackupRecord{}, fmt.Errorf("write encrypted backup file: %w", err)
	}
	if err := os.Rename(tmpTargetPath, targetPath); err != nil {
		_ = os.Remove(tmpTargetPath)
		return models.BackupRecord{}, fmt.Errorf("finalize encrypted backup file: %w", err)
	}
	sumHex, err := crypto.WriteSidecarSHA256(targetPath, encBytes)
	if err != nil {
		return models.BackupRecord{}, err
	}

	sizeBytes := int64(len(encBytes))
	createdAt := time.Now().UTC().Format(time.RFC3339)

	rec := models.BackupRecord{
		Filename:      filename,
		Path:          targetPath,
		Destination:   destination,
		SizeBytes:     sizeBytes,
		SHA256:        sumHex,
		CreatedBy:     actor,
		CreatedAt:     createdAt,
		Notes:         notes,
		Status:        "completed",
		SidecarExists: true,
		ScheduleID:    scheduleID,
	}

	if recordInTable {
		id, err := s.insertBackupRow(ctx, rec)
		if err != nil {
			return models.BackupRecord{}, err
		}
		rec.ID = id
	}
	return rec, nil
}

func (s *Service) syncRecordToCloud(ctx context.Context, actor string, rec *models.BackupRecord) error {
	if s.cloudUploader == nil {
		err := errors.New("Google Drive uploader is not initialized")
		rec.CloudStatus = "failed"
		rec.CloudError = err.Error()
		s.updateBackupCloudStatus(ctx, rec.ID, "", "failed", err.Error())
		return err
	}
	remote, err := s.cloudUploader.UploadScheduledBackup(ctx, actor, rec.Path)
	if err != nil {
		rec.CloudStatus = "failed"
		rec.CloudError = err.Error()
		s.updateBackupCloudStatus(ctx, rec.ID, "", "failed", err.Error())
		return err
	}
	rec.CloudFileID = remote.ID
	rec.CloudStatus = "synced"
	rec.CloudError = ""
	s.updateBackupCloudStatus(ctx, rec.ID, remote.ID, "synced", "")
	return nil
}

func (s *Service) updateBackupCloudStatus(ctx context.Context, id int64, cloudFileID, cloudStatus, cloudError string) {
	if id <= 0 {
		return
	}
	_, _ = s.db.ExecContext(ctx,
		`UPDATE backups SET cloud_file_id = ?, cloud_status = ?, cloud_error = ? WHERE id = ?`,
		cloudFileID, cloudStatus, cloudError, id,
	)
}

func (s *Service) exportConsistentSnapshot(ctx context.Context, snapPath string) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire database connection: %w", err)
	}
	defer conn.Close()

	_, _ = conn.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE);`)
	escapedSnap := strings.ReplaceAll(snapPath, "'", "''")

	attachSQL := fmt.Sprintf(`ATTACH DATABASE '%s' AS backup_snap KEY '';`, escapedSnap)
	if _, err := conn.ExecContext(ctx, attachSQL); err == nil {
		defer func() {
			_, _ = conn.ExecContext(context.Background(), `DETACH DATABASE backup_snap;`)
		}()
		if _, expErr := conn.ExecContext(ctx, `SELECT sqlcipher_export('backup_snap');`); expErr != nil {
			return fmt.Errorf("export consistent database snapshot: %w", expErr)
		}
		_, _ = conn.ExecContext(ctx, `DETACH DATABASE backup_snap;`)
		return nil
	}

	// Fallback to VACUUM INTO if ATTACH fails (e.g. non-sqlcipher environment)
	if _, vacErr := conn.ExecContext(ctx, fmt.Sprintf(`VACUUM INTO '%s';`, escapedSnap)); vacErr != nil {
		return fmt.Errorf("create consistent database snapshot: %w", vacErr)
	}
	return nil
}

func (s *Service) insertBackupRow(ctx context.Context, rec models.BackupRecord) (int64, error) {
	var schedID any
	if rec.ScheduleID > 0 {
		schedID = rec.ScheduleID
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO backups (filename, path, destination, size_bytes, sha256, created_by, notes, status, schedule_id, cloud_file_id, cloud_status, cloud_error)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.Filename, rec.Path, rec.Destination, rec.SizeBytes, rec.SHA256, rec.CreatedBy, rec.Notes, rec.Status,
		schedID, rec.CloudFileID, rec.CloudStatus, rec.CloudError,
	)
	if err != nil {
		return 0, fmt.Errorf("record backup metadata: %w", err)
	}
	id, _ := res.LastInsertId()
	return id, nil
}

// ListBackups lists local and synced backup metadata ordered newest-first.
func (s *Service) ListBackups() ([]models.BackupRecord, error) {
	if _, err := s.security.RequireAnyPermission(security.PermBackupCreate, security.PermBackupRestore); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(
		`SELECT id, filename, path, COALESCE(destination, 'local'), COALESCE(size_bytes, 0),
		        COALESCE(sha256, ''), COALESCE(created_by, ''), COALESCE(created_at, ''),
		        COALESCE(notes, ''), COALESCE(status, 'completed'), COALESCE(error_message, ''),
		        COALESCE(schedule_id, 0), COALESCE(cloud_file_id, ''), COALESCE(cloud_status, ''), COALESCE(cloud_error, '')
		 FROM backups ORDER BY id DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("list backups: %w", err)
	}
	defer rows.Close()

	var out []models.BackupRecord
	for rows.Next() {
		var r models.BackupRecord
		if err := rows.Scan(
			&r.ID, &r.Filename, &r.Path, &r.Destination, &r.SizeBytes,
			&r.SHA256, &r.CreatedBy, &r.CreatedAt, &r.Notes, &r.Status, &r.ErrorMessage,
			&r.ScheduleID, &r.CloudFileID, &r.CloudStatus, &r.CloudError,
		); err != nil {
			return nil, err
		}
		if r.Path != "" {
			if _, statErr := os.Stat(r.Path + ".sha256"); statErr == nil {
				r.SidecarExists = true
			}
		}
		out = append(out, r)
	}
	if out == nil {
		out = []models.BackupRecord{}
	}
	return out, rows.Err()
}

// DeleteBackupRecord deletes a backup metadata entry and optionally removes disk artifacts.
func (s *Service) DeleteBackupRecord(id int64, deleteFile bool) error {
	sess, err := s.security.RequirePermission(security.PermBackupCreate)
	if err != nil {
		return err
	}
	var path string
	if err := s.db.QueryRow(`SELECT path FROM backups WHERE id = ?`, id).Scan(&path); err != nil {
		return fmt.Errorf("backup %d not found: %w", id, err)
	}
	if deleteFile && path != "" {
		_ = os.Remove(path)
		_ = os.Remove(path + ".sha256")
	}
	if _, err := s.db.Exec(`DELETE FROM backups WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete backup record: %w", err)
	}
	_ = s.audit.RecordTableAudit("backups", fmt.Sprintf("%d", id), "DELETE", sess.UserID, map[string]string{"path": path}, nil, nil)
	return nil
}

// DeleteBackupFile deletes a local backup file (and sidecar) from disk and removes its record from backups.
func (s *Service) DeleteBackupFile(filePath string) error {
	sess, err := s.security.RequirePermission(security.PermBackupCreate)
	if err != nil {
		return err
	}
	cleanPath := filepath.Clean(strings.TrimSpace(filePath))
	if cleanPath == "" || cleanPath == "." {
		return errors.New("backup file path is required")
	}
	_ = os.Remove(cleanPath)
	_ = os.Remove(cleanPath + ".sha256")
	_, _ = s.db.Exec(`DELETE FROM backups WHERE path = ?`, cleanPath)
	_ = s.audit.RecordTableAudit("backups", cleanPath, "DELETE", sess.UserID, map[string]string{"path": cleanPath}, nil, nil)
	return nil
}

// RestoreBackup validates .sha256 sidecar, decrypts IMBK2 or legacy IMBK1, checks integrity & FKs,
// and performs atomic table replacement under a global restore_control lock (or dry-run simulation).
func (s *Service) RestoreBackup(req models.RestoreBackupRequest) (models.RestoreVerificationSummary, error) {
	ctx := context.Background()
	sess, err := s.security.RequirePermission(security.PermBackupRestore)
	if err != nil {
		return models.RestoreVerificationSummary{}, err
	}
	if strings.TrimSpace(req.BackupPath) == "" {
		return models.RestoreVerificationSummary{}, errors.New("backup path is required")
	}
	passphrase, err := s.resolvePassphrase(req.Passphrase)
	if err != nil {
		return models.RestoreVerificationSummary{}, err
	}

	sidecarPath := req.BackupPath + ".sha256"
	sidecarVerified := false
	if _, statErr := os.Stat(sidecarPath); statErr == nil || req.VerifySidecar {
		if _, err := crypto.VerifyFileSidecarSHA256(req.BackupPath); err != nil {
			return models.RestoreVerificationSummary{}, fmt.Errorf("backup integrity check failed: %w", err)
		}
		sidecarVerified = true
	}

	encBytes, err := os.ReadFile(req.BackupPath)
	if err != nil {
		return models.RestoreVerificationSummary{}, fmt.Errorf("read backup file: %w", err)
	}

	plainDB, format, err := crypto.DecryptBackup(encBytes, passphrase)
	if err != nil {
		return models.RestoreVerificationSummary{}, err
	}

	if err := os.MkdirAll(s.tempDir, 0o700); err != nil {
		return models.RestoreVerificationSummary{}, err
	}
	tempPath := filepath.Join(s.tempDir, fmt.Sprintf("restore_stage_%d.db", time.Now().UnixNano()))
	defer os.Remove(tempPath)
	if err := os.WriteFile(tempPath, plainDB, 0o600); err != nil {
		return models.RestoreVerificationSummary{}, fmt.Errorf("stage decrypted backup: %w", err)
	}

	isPlain, _, err := transactions.DetectSQLitePlaintext(tempPath)
	if err != nil {
		return models.RestoreVerificationSummary{}, err
	}
	attachKey := s.dbKey
	if isPlain {
		attachKey = ""
	}
	inspect, err := transactions.InspectExternalDB(tempPath, attachKey)
	if err != nil {
		return models.RestoreVerificationSummary{}, err
	}
	if !inspect.KeyValid && !isPlain {
		altInspect, altErr := transactions.InspectExternalDB(tempPath, passphrase)
		if altErr == nil && altInspect.KeyValid {
			inspect = altInspect
			attachKey = passphrase
		} else if envSrcKey := strings.TrimSpace(os.Getenv("IMPORT_MANAGER_SOURCE_KEY")); envSrcKey != "" {
			envInspect, envErr := transactions.InspectExternalDB(tempPath, envSrcKey)
			if envErr == nil && envInspect.KeyValid {
				inspect = envInspect
				attachKey = envSrcKey
			}
		}
	}
	if !inspect.KeyValid {
		return models.RestoreVerificationSummary{}, errors.New("decrypted payload could not be opened as a valid SQLite/SQLCipher database (the payload may be an encrypted snapshot from another machine requiring the original database key)")
	}
	if strings.ToLower(inspect.IntegrityCheck) != "ok" {
		return models.RestoreVerificationSummary{}, fmt.Errorf("staged backup failed integrity_check: %s", inspect.IntegrityCheck)
	}
	if inspect.ForeignKeyErrors > 0 {
		return models.RestoreVerificationSummary{}, fmt.Errorf("staged backup failed foreign_key_check (%d violations)", inspect.ForeignKeyErrors)
	}
	for _, coreTbl := range []string{"suppliers", "items", "shipments", "invoices", "app_settings"} {
		if _, ok := inspect.TableCounts[coreTbl]; !ok {
			return models.RestoreVerificationSummary{}, fmt.Errorf("backup archive is missing required ERP table %q", coreTbl)
		}
	}

	var totalRows int64
	for _, c := range inspect.TableCounts {
		totalRows += c
	}

	activeComp := s.activeCompanyIdentity()
	backupComp := inspect.CompanyIdentity
	matchStatus, mismatchReason := evaluateCompanyMatch(activeComp, backupComp)

	summary := models.RestoreVerificationSummary{
		DryRun:                req.DryRun,
		SourcePath:            req.BackupPath,
		BackupFormat:          format,
		PayloadEncrypted:      !isPlain,
		SidecarVerified:       sidecarVerified,
		IntegrityCheck:        inspect.IntegrityCheck,
		ForeignKeysOK:         inspect.ForeignKeyErrors == 0,
		TableCounts:           inspect.TableCounts,
		TotalRows:             totalRows,
		BackupCompany:         backupComp,
		ActiveCompany:         &activeComp,
		CompanyMatchStatus:    matchStatus,
		CompanyMismatchReason: mismatchReason,
	}

	if req.DryRun {
		return summary, nil
	}

	if matchStatus != "MATCH" {
		if !req.AllowCompanyMismatch {
			_ = s.audit.RecordTableAudit("backups", "restore", "RESTORE_BLOCKED_COMPANY_MISMATCH", sess.UserID, nil, summary, nil)
			return models.RestoreVerificationSummary{}, fmt.Errorf("COMPANY_MISMATCH: %s", mismatchReason)
		}
		if strings.TrimSpace(activeComp.ShortCode) == "" ||
			!strings.EqualFold(strings.TrimSpace(req.ConfirmTargetCompanyCode), strings.TrimSpace(activeComp.ShortCode)) {
			return models.RestoreVerificationSummary{}, fmt.Errorf(
				"COMPANY_MISMATCH_CONFIRM_REQUIRED: to override company mismatch, confirmTargetCompanyCode must match the active company short code %q",
				activeComp.ShortCode,
			)
		}
	}

	if err := s.restoreCtrl.RequireIdle(); err != nil {
		return models.RestoreVerificationSummary{}, err
	}
	s.activeOps.Add(1)
	defer s.activeOps.Add(-1)

	s.restoreCtrl.SetRestoring(true, "Restoring encrypted backup "+filepath.Base(req.BackupPath))
	defer s.restoreCtrl.SetRestoring(false, "")

	safetyRec, err := s.CreateSafetySnapshot(ctx, sess.UserID, passphrase, "Pre-restore safety backup before restoring "+filepath.Base(req.BackupPath))
	if err != nil {
		return models.RestoreVerificationSummary{}, fmt.Errorf("create pre-restore safety backup: %w", err)
	}
	summary.SafetyBackupPath = safetyRec.Path

	copyRes, err := transactions.CopyAttachedTables(ctx, s.db, tempPath, attachKey, isPlain, transactions.CopyAttachedOptions{
		ReplaceExisting: true,
		ExcludeTables:   []string{"next_schema_migrations", "schema_migrations", "backups"},
	})
	if err != nil {
		return models.RestoreVerificationSummary{}, fmt.Errorf("apply restored database state: %w", err)
	}
	if copyRes.ForeignKeyErrors > 0 || strings.ToLower(copyRes.IntegrityCheck) != "ok" {
		return models.RestoreVerificationSummary{}, fmt.Errorf("post-restore validation failed (integrity=%s, fkErrors=%d)", copyRes.IntegrityCheck, copyRes.ForeignKeyErrors)
	}

	if err := s.reconcileRestoredCompanyProfile(ctx, activeComp); err != nil {
		return models.RestoreVerificationSummary{}, fmt.Errorf("reconcile restored company profile: %w", err)
	}

	_, _ = s.insertBackupRow(ctx, safetyRec)
	summary.RestoredAt = time.Now().UTC().Format(time.RFC3339)

	_ = s.audit.RecordTableAudit("backups", "restore", "RESTORE", sess.UserID, nil, summary, nil)
	return summary, nil
}

func evaluateCompanyMatch(activeComp models.BackupCompanyIdentity, backupComp *models.BackupCompanyIdentity) (string, string) {
	if backupComp == nil || strings.TrimSpace(backupComp.CompanyID) == "" {
		return "LEGACY_UNTAGGED", fmt.Sprintf(
			"This backup does not contain company profile metadata (legacy archive). Verify it belongs to %q (%s) before restoring.",
			activeComp.Name, activeComp.ShortCode,
		)
	}
	if strings.EqualFold(strings.TrimSpace(backupComp.CompanyID), strings.TrimSpace(activeComp.CompanyID)) {
		return "MATCH", ""
	}
	sameShortCode := strings.TrimSpace(backupComp.ShortCode) != "" &&
		strings.EqualFold(strings.TrimSpace(backupComp.ShortCode), strings.TrimSpace(activeComp.ShortCode))
	sameGSTIN := strings.TrimSpace(backupComp.GSTIN) != "" &&
		strings.EqualFold(strings.TrimSpace(backupComp.GSTIN), strings.TrimSpace(activeComp.GSTIN))
	if sameShortCode || sameGSTIN {
		return "MISMATCH", fmt.Sprintf(
			"Company ID differs (backup=%s, active=%s), although short code/GSTIN matches %q (%s). This is expected when restoring a secondary company on a new PC — verify before overriding.",
			backupComp.CompanyID, activeComp.CompanyID, activeComp.Name, activeComp.ShortCode,
		)
	}
	return "MISMATCH", fmt.Sprintf(
		"Wrong company backup: this archive belongs to %q (%s), but the currently active company is %q (%s). Switch to %q before restoring.",
		backupComp.Name, backupComp.ShortCode, activeComp.Name, activeComp.ShortCode, backupComp.Name,
	)
}

func (s *Service) reconcileRestoredCompanyProfile(ctx context.Context, activeComp models.BackupCompanyIdentity) error {
	if strings.TrimSpace(activeComp.CompanyID) == "" {
		return nil
	}
	var totalRows int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM company_profile`).Scan(&totalRows); err != nil {
		return err
	}
	if totalRows == 0 {
		shortCode := strings.TrimSpace(activeComp.ShortCode)
		if shortCode == "" {
			shortCode = "PRIMARY"
		}
		name := strings.TrimSpace(activeComp.Name)
		if name == "" {
			name = "Primary Company"
		}
		_, err := s.db.ExecContext(ctx, `
			INSERT INTO company_profile (id, name, short_code, iec_code, gstin, base_currency, financial_year_from, financial_year_to)
			VALUES (?, ?, ?, ?, ?, 'INR', '04-01', '03-31')`,
			activeComp.CompanyID, name, shortCode, activeComp.IECCode, activeComp.GSTIN,
		)
		return err
	}
	var matchingRows int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM company_profile WHERE id = ?`, activeComp.CompanyID).Scan(&matchingRows); err != nil {
		return err
	}
	if matchingRows > 0 {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE company_profile
		SET id = ?
		WHERE rowid = (SELECT rowid FROM company_profile ORDER BY created_at DESC LIMIT 1)`,
		activeComp.CompanyID,
	)
	return err
}

// ExportIMKey exports the active backup passphrase encrypted in IMKEY1 format wrapped with transportPassphrase.
func (s *Service) ExportIMKey(outputPath, backupPassphrase, transportPassphrase string) (models.IMKeyOperationResult, error) {
	sess, err := s.security.RequirePermission(security.PermBackupSettings)
	if err != nil {
		return models.IMKeyOperationResult{}, err
	}
	resolvedPass, err := s.resolvePassphrase(backupPassphrase)
	if err != nil {
		return models.IMKeyOperationResult{}, err
	}
	if strings.TrimSpace(outputPath) == "" {
		outputPath = filepath.Join(s.backupsDir, fmt.Sprintf("import_manager_key_%s.imkey", time.Now().UTC().Format("20060102_150405")))
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o700); err != nil {
		return models.IMKeyOperationResult{}, err
	}

	hint := ""
	if len(s.dbKey) >= 8 {
		hint = s.dbKey[:8] + "..."
	}
	now := time.Now().UTC().Format(time.RFC3339)
	blob, err := crypto.EncryptIMKey(transportPassphrase, crypto.IMKeyPayload{
		Version:          1,
		ExportedAt:       now,
		BackupPassphrase: resolvedPass,
		DatabaseKeyHint:  hint,
	})
	if err != nil {
		return models.IMKeyOperationResult{}, err
	}
	if err := os.WriteFile(outputPath, blob, 0o600); err != nil {
		return models.IMKeyOperationResult{}, fmt.Errorf("write .imkey file: %w", err)
	}
	_, _ = crypto.WriteSidecarSHA256(outputPath, blob)
	_ = s.audit.RecordTableAudit("backup_settings", "imkey", "EXPORT", sess.UserID, nil, map[string]string{"file": outputPath}, nil)
	return models.IMKeyOperationResult{
		FilePath:      outputPath,
		HasBackupPass: true,
		CompletedAt:   now,
	}, nil
}

// ImportIMKey decrypts an IMKEY1 file using transportPassphrase and persists the backup passphrase in Credential Manager.
func (s *Service) ImportIMKey(filePath, transportPassphrase string) (models.IMKeyOperationResult, error) {
	sess, err := s.security.RequirePermission(security.PermBackupSettings)
	if err != nil {
		return models.IMKeyOperationResult{}, err
	}
	if s.secrets == nil {
		return models.IMKeyOperationResult{}, errors.New("credential store unavailable")
	}
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return models.IMKeyOperationResult{}, fmt.Errorf("read .imkey file: %w", err)
	}
	payload, err := crypto.DecryptIMKey(transportPassphrase, raw)
	if err != nil {
		return models.IMKeyOperationResult{}, err
	}
	if err := s.secrets.SetSecret(crypto.BackupPassphraseAccount, payload.BackupPassphrase); err != nil {
		return models.IMKeyOperationResult{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_ = s.audit.RecordTableAudit("backup_settings", "imkey", "IMPORT", sess.UserID, nil, map[string]string{"file": filePath}, nil)
	return models.IMKeyOperationResult{
		FilePath:        filePath,
		HasBackupPass:   true,
		StoredInKeyring: true,
		CompletedAt:     now,
	}, nil
}

// ListBackupSchedules returns configured automated backup schedules.
func (s *Service) ListBackupSchedules() ([]models.BackupSchedule, error) {
	if _, err := s.security.RequirePermission(security.PermBackupSchedule); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(
		`SELECT id, name, COALESCE(cron_expr, ''), COALESCE(time_zone, 'UTC'), COALESCE(destination, 'local'),
		        COALESCE(retention_count, 5), COALESCE(retention_days, 30), COALESCE(enabled, 1),
		        COALESCE(last_run, ''), COALESCE(next_run, ''),
		        COALESCE(last_status, ''), COALESCE(last_error, ''), COALESCE(consecutive_failures, 0),
		        COALESCE(created_by, ''), COALESCE(created_at, ''), COALESCE(notes, '')
		 FROM backup_schedules ORDER BY id DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("list backup schedules: %w", err)
	}
	defer rows.Close()

	var out []models.BackupSchedule
	for rows.Next() {
		var sc models.BackupSchedule
		var enabledInt int
		if err := rows.Scan(
			&sc.ID, &sc.Name, &sc.CronExpr, &sc.TimeZone, &sc.Destination,
			&sc.RetentionCount, &sc.RetentionDays, &enabledInt,
			&sc.LastRun, &sc.NextRun,
			&sc.LastStatus, &sc.LastError, &sc.ConsecutiveFailures,
			&sc.CreatedBy, &sc.CreatedAt, &sc.Notes,
		); err != nil {
			return nil, err
		}
		sc.Enabled = enabledInt == 1
		out = append(out, sc)
	}
	if out == nil {
		out = []models.BackupSchedule{}
	}
	return out, rows.Err()
}

// SaveBackupSchedule creates or updates a scheduled backup configuration.
func (s *Service) SaveBackupSchedule(input models.SaveBackupScheduleInput) (models.BackupSchedule, error) {
	sess, err := s.security.RequirePermission(security.PermBackupSchedule)
	if err != nil {
		return models.BackupSchedule{}, err
	}
	if strings.TrimSpace(input.Name) == "" {
		return models.BackupSchedule{}, errors.New("schedule name is required")
	}
	cronExpr := strings.TrimSpace(input.CronExpr)
	if cronExpr == "" {
		cronExpr = "0 2 * * *"
	}
	timeZone := strings.TrimSpace(input.TimeZone)
	if timeZone == "" {
		timeZone = "UTC"
	}
	if err := ValidateCronAndTimezone(cronExpr, timeZone); err != nil {
		return models.BackupSchedule{}, err
	}
	dest, err := normalizeBackupDestination(input.Destination)
	if err != nil {
		return models.BackupSchedule{}, err
	}
	if input.RetentionCount <= 0 {
		input.RetentionCount = 5
	}
	if input.RetentionDays <= 0 {
		input.RetentionDays = 30
	}
	enabledInt := 0
	if input.Enabled {
		enabledInt = 1
	}

	nextRunTime, err := NextRunAfter(cronExpr, timeZone, time.Now().UTC())
	if err != nil {
		return models.BackupSchedule{}, err
	}
	nextRunStr := nextRunTime.Format(time.RFC3339)

	id := input.ID
	if id == 0 {
		res, err := s.db.Exec(
			`INSERT INTO backup_schedules (name, cron_expr, time_zone, destination, retention_count, retention_days, enabled, next_run, created_by, notes)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			strings.TrimSpace(input.Name), cronExpr, timeZone,
			dest, input.RetentionCount, input.RetentionDays, enabledInt, nextRunStr, sess.UserID, input.Notes,
		)
		if err != nil {
			return models.BackupSchedule{}, fmt.Errorf("create backup schedule: %w", err)
		}
		id, _ = res.LastInsertId()
	} else {
		if _, err := s.db.Exec(
			`UPDATE backup_schedules SET name = ?, cron_expr = ?, time_zone = ?, destination = ?,
			        retention_count = ?, retention_days = ?, enabled = ?, next_run = ?, notes = ?
			 WHERE id = ?`,
			strings.TrimSpace(input.Name), cronExpr, timeZone,
			dest, input.RetentionCount, input.RetentionDays, enabledInt, nextRunStr, input.Notes, id,
		); err != nil {
			return models.BackupSchedule{}, fmt.Errorf("update backup schedule: %w", err)
		}
	}

	list, err := s.ListBackupSchedules()
	if err != nil {
		return models.BackupSchedule{}, err
	}
	for _, sc := range list {
		if sc.ID == id {
			_ = s.audit.RecordTableAudit("backup_schedules", fmt.Sprintf("%d", id), "UPSERT", sess.UserID, nil, sc, nil)
			return sc, nil
		}
	}
	return models.BackupSchedule{}, fmt.Errorf("saved schedule %d not found", id)
}

// ToggleBackupSchedule enables or pauses an automated backup schedule.
func (s *Service) ToggleBackupSchedule(id int64, enabled bool) (models.BackupSchedule, error) {
	sess, err := s.security.RequirePermission(security.PermBackupSchedule)
	if err != nil {
		return models.BackupSchedule{}, err
	}
	var cronExpr, timeZone string
	if err := s.db.QueryRow(`SELECT COALESCE(cron_expr, '0 2 * * *'), COALESCE(time_zone, 'UTC') FROM backup_schedules WHERE id = ?`, id).Scan(&cronExpr, &timeZone); err != nil {
		return models.BackupSchedule{}, fmt.Errorf("backup schedule %d not found: %w", id, err)
	}

	enabledInt := 0
	if enabled {
		enabledInt = 1
		nextRunTime, err := NextRunAfter(cronExpr, timeZone, time.Now().UTC())
		if err != nil {
			return models.BackupSchedule{}, err
		}
		if _, err := s.db.Exec(`UPDATE backup_schedules SET enabled = ?, next_run = ? WHERE id = ?`, enabledInt, nextRunTime.Format(time.RFC3339), id); err != nil {
			return models.BackupSchedule{}, fmt.Errorf("toggle backup schedule: %w", err)
		}
	} else {
		if _, err := s.db.Exec(`UPDATE backup_schedules SET enabled = ? WHERE id = ?`, enabledInt, id); err != nil {
			return models.BackupSchedule{}, fmt.Errorf("toggle backup schedule: %w", err)
		}
	}

	list, err := s.ListBackupSchedules()
	if err != nil {
		return models.BackupSchedule{}, err
	}
	for _, sc := range list {
		if sc.ID == id {
			_ = s.audit.RecordTableAudit("backup_schedules", fmt.Sprintf("%d", id), "TOGGLE", sess.UserID, nil, sc, nil)
			return sc, nil
		}
	}
	return models.BackupSchedule{}, fmt.Errorf("schedule %d not found", id)
}

// RunScheduleNow immediately executes a configured schedule regardless of next_run or enabled state.
func (s *Service) RunScheduleNow(scheduleID int64) (models.BackupRecord, error) {
	if _, err := s.security.RequireAnyPermission(security.PermBackupSchedule, security.PermBackupCreate); err != nil {
		return models.BackupRecord{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	return s.executeScheduledBackupInternal(ctx, scheduleID, true)
}

// DeleteBackupSchedule removes a scheduled backup configuration.
func (s *Service) DeleteBackupSchedule(id int64) error {
	sess, err := s.security.RequirePermission(security.PermBackupSchedule)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM backup_schedules WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete backup schedule: %w", err)
	}
	_ = s.audit.RecordTableAudit("backup_schedules", fmt.Sprintf("%d", id), "DELETE", sess.UserID, nil, nil, nil)
	return nil
}

// MarkScheduleExecuted updates last_run/next_run timestamps when the scheduler triggers a backup schedule.
func (s *Service) MarkScheduleExecuted(id int64, lastRun, nextRun string) error {
	_, err := s.db.Exec(`UPDATE backup_schedules SET last_run = ?, next_run = ? WHERE id = ?`, lastRun, nextRun, id)
	return err
}

func (s *Service) markScheduleRunOutcome(id int64, lastRun, nextRun, status, errMsg string, failures int) {
	_, _ = s.db.Exec(
		`UPDATE backup_schedules SET last_run = ?, next_run = ?, last_status = ?, last_error = ?, consecutive_failures = ? WHERE id = ?`,
		lastRun, nextRun, status, errMsg, failures, id,
	)
}

func computeNextRunOrFallback(cronExpr, timeZone string, after time.Time) string {
	if t, err := NextRunAfter(cronExpr, timeZone, after); err == nil {
		return t.Format(time.RFC3339)
	}
	return after.Add(24 * time.Hour).Format(time.RFC3339)
}

func computeRetryNextRun(cronExpr, timeZone string, now time.Time, failures int) string {
	backoff := 15 * time.Minute
	for i := 1; i < failures && i < 6; i++ {
		backoff *= 2
	}
	retryAt := now.Add(backoff)
	if scheduledAt, err := NextRunAfter(cronExpr, timeZone, now); err == nil && scheduledAt.Before(retryAt) {
		return scheduledAt.Format(time.RFC3339)
	}
	return retryAt.Format(time.RFC3339)
}

// ExecuteScheduledBackup executes an enabled scheduled backup job with hot snapshotting, encryption,
// cryptographic sidecar verification, optional Google Drive upload, and scoped retention pruning.
func (s *Service) ExecuteScheduledBackup(ctx context.Context, scheduleID int64) (models.BackupRecord, error) {
	return s.executeScheduledBackupInternal(ctx, scheduleID, false)
}

func (s *Service) executeScheduledBackupInternal(ctx context.Context, scheduleID int64, force bool) (models.BackupRecord, error) {
	s.activeOps.Add(1)
	defer s.activeOps.Add(-1)

	s.execMu.Lock()
	defer s.execMu.Unlock()

	if s.restoreCtrl != nil {
		if err := s.restoreCtrl.RequireIdle(); err != nil {
			return models.BackupRecord{}, err
		}
	}

	var sched models.BackupSchedule
	var enabledInt int
	var lastRunNull, nextRunNull sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, cron_expr, time_zone, destination, retention_count, retention_days, enabled,
		       last_run, next_run, COALESCE(last_status, ''), COALESCE(last_error, ''), COALESCE(consecutive_failures, 0),
		       created_by, created_at, COALESCE(notes, '')
		FROM backup_schedules WHERE id = ?`, scheduleID).Scan(
		&sched.ID, &sched.Name, &sched.CronExpr, &sched.TimeZone, &sched.Destination,
		&sched.RetentionCount, &sched.RetentionDays, &enabledInt,
		&lastRunNull, &nextRunNull, &sched.LastStatus, &sched.LastError, &sched.ConsecutiveFailures,
		&sched.CreatedBy, &sched.CreatedAt, &sched.Notes,
	)
	if err != nil {
		return models.BackupRecord{}, fmt.Errorf("scheduled backup %d not found: %w", scheduleID, err)
	}
	sched.Enabled = enabledInt == 1
	if !sched.Enabled && !force {
		return models.BackupRecord{}, nil
	}

	passphrase, _ := s.resolvePassphrase("")
	if passphrase == "" {
		passphrase = s.dbKey
	}
	if passphrase == "" {
		err := errors.New("cannot execute scheduled backup: no backup passphrase or database key available")
		now := time.Now().UTC()
		failures := sched.ConsecutiveFailures + 1
		s.markScheduleRunOutcome(sched.ID, now.Format(time.RFC3339), computeRetryNextRun(sched.CronExpr, sched.TimeZone, now, failures), "failed", err.Error(), failures)
		return models.BackupRecord{}, err
	}

	dest, normErr := normalizeBackupDestination(sched.Destination)
	if normErr != nil {
		dest = "local"
	}

	// 1. Create hot snapshot + IMBK2 file + .sha256 sidecar
	slug := sanitizeCompanySlug(s.activeCompanyIdentity().ShortCode)
	prefix := fmt.Sprintf("%s_sched_%d", slug, sched.ID)
	rec, err := s.createEncryptedBackupInternal(ctx, "scheduler", passphrase, dest, s.companyBackupsDir(), prefix, sched.Notes, sched.ID, true)
	if err != nil {
		now := time.Now().UTC()
		nowStr := now.Format(time.RFC3339)
		_, _ = s.db.ExecContext(ctx, `
			INSERT INTO backups (filename, path, destination, created_by, notes, status, error_message, schedule_id, created_at)
			VALUES (?, ?, ?, 'scheduler', ?, 'failed', ?, ?, ?)`,
			prefix+"_failed.imbk2", "", dest, sched.Notes, err.Error(), sched.ID, nowStr,
		)
		failures := sched.ConsecutiveFailures + 1
		s.markScheduleRunOutcome(sched.ID, nowStr, computeRetryNextRun(sched.CronExpr, sched.TimeZone, now, failures), "failed", err.Error(), failures)
		return models.BackupRecord{}, fmt.Errorf("scheduled snapshot creation failed: %w", err)
	}

	// 2. Double verification check: verify sidecar and decrypt header in memory
	verifyErr := func() error {
		if _, scErr := crypto.VerifyFileSidecarSHA256(rec.Path); scErr != nil {
			return fmt.Errorf("sidecar verification failed: %w", scErr)
		}
		rawBytes, rErr := os.ReadFile(rec.Path)
		if rErr != nil {
			return rErr
		}
		plainDB, _, dErr := crypto.DecryptBackup(rawBytes, passphrase)
		if dErr != nil {
			return fmt.Errorf("decrypt verification failed: %w", dErr)
		}
		if len(plainDB) < 16 || !strings.HasPrefix(string(plainDB[:16]), "SQLite format 3\x00") {
			return errors.New("decrypted payload header is not a valid SQLite database")
		}
		return nil
	}()

	if verifyErr != nil {
		_ = os.Remove(rec.Path)
		_ = os.Remove(rec.Path + ".sha256")
		_, _ = s.db.ExecContext(ctx, `UPDATE backups SET status = 'failed', error_message = ? WHERE id = ?`, verifyErr.Error(), rec.ID)
		now := time.Now().UTC()
		failures := sched.ConsecutiveFailures + 1
		s.markScheduleRunOutcome(sched.ID, now.Format(time.RFC3339), computeRetryNextRun(sched.CronExpr, sched.TimeZone, now, failures), "failed", verifyErr.Error(), failures)
		return models.BackupRecord{}, fmt.Errorf("backup safety verification check failed: %w", verifyErr)
	}

	// 3. Upload to Google Drive if configured for cloud sync
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)
	nextRunStr := computeNextRunOrFallback(sched.CronExpr, sched.TimeZone, now)

	if isCloudDestination(dest) {
		if uploadErr := s.syncRecordToCloud(ctx, "scheduler", &rec); uploadErr != nil {
			failures := sched.ConsecutiveFailures + 1
			s.markScheduleRunOutcome(sched.ID, nowStr, nextRunStr, "partial", "Local backup verified, but Drive upload failed: "+uploadErr.Error(), failures)
			_, _ = s.PruneRetainedBackups(ctx, sched)
			return rec, nil
		}
	}

	// 4. Mark schedule run & enforce retention policy with safety invariant
	s.markScheduleRunOutcome(sched.ID, nowStr, nextRunStr, "completed", "", 0)
	_, _ = s.PruneRetainedBackups(ctx, sched)

	return rec, nil
}

// PruneRetainedBackups deletes older completed scheduled backups beyond the retention count/days thresholds,
// strictly enforcing the invariant that the latest verified recovery point is never deleted and manual backups are preserved.
func (s *Service) PruneRetainedBackups(ctx context.Context, sched models.BackupSchedule) (int, error) {
	// Safety Invariant 1: If 1 or fewer completed backups exist globally, do NOT delete anything!
	var totalCompleted int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM backups WHERE status = 'completed'`).Scan(&totalCompleted); err != nil {
		return 0, err
	}
	if totalCompleted <= 1 {
		return 0, nil
	}

	// Safety Invariant 2: Find the single latest completed backup ID globally to protect it permanently from pruning.
	var latestGlobalVerifiedID int64
	if err := s.db.QueryRowContext(ctx, `SELECT id FROM backups WHERE status = 'completed' ORDER BY id DESC LIMIT 1`).Scan(&latestGlobalVerifiedID); err != nil {
		return 0, err
	}

	keepCount := int(sched.RetentionCount)
	if keepCount <= 0 {
		keepCount = 5
	}
	keepDays := int(sched.RetentionDays)

	var rows *sql.Rows
	var err error
	if sched.ID > 0 {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, path, COALESCE(created_at, '') FROM backups
			WHERE status = 'completed'
			  AND (schedule_id = ? OR (schedule_id IS NULL AND created_by = 'scheduler'))
			ORDER BY id DESC`, sched.ID)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, path, COALESCE(created_at, '') FROM backups
			WHERE status = 'completed'
			ORDER BY id DESC`)
	}
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	type candidate struct {
		id        int64
		path      string
		createdAt string
	}
	var candidates []candidate
	for rows.Next() {
		var item candidate
		if scanErr := rows.Scan(&item.id, &item.path, &item.createdAt); scanErr == nil {
			candidates = append(candidates, item)
		}
	}

	// Never prune if this scope only has 0 or 1 backup.
	if len(candidates) <= 1 {
		return 0, nil
	}

	cutoff := time.Now().UTC().AddDate(0, 0, -keepDays)
	prunedCount := 0
	for idx, p := range candidates {
		// Never delete the newest backup in this scope or the global latest verified backup.
		if idx == 0 || p.id == latestGlobalVerifiedID {
			continue
		}
		overCount := idx >= keepCount
		overAge := false
		if keepDays > 0 && p.createdAt != "" {
			if t, parseErr := parseBackupTimestamp(p.createdAt); parseErr == nil && t.Before(cutoff) {
				overAge = true
			}
		}
		if !overCount && !overAge {
			continue
		}
		if p.path != "" {
			_ = os.Remove(p.path)
			_ = os.Remove(p.path + ".sha256")
		}
		if _, delErr := s.db.ExecContext(ctx, `DELETE FROM backups WHERE id = ?`, p.id); delErr == nil {
			prunedCount++
		}
	}

	return prunedCount, nil
}

func parseBackupTimestamp(raw string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse("2006-01-02 15:04:05", raw); err == nil {
		return t.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("unrecognized timestamp %q", raw)
}

// CheckAndRunDueSchedules finds all enabled backup schedules that are due or missed,
// executing each sequentially with safety verification.
func (s *Service) CheckAndRunDueSchedules(ctx context.Context) ([]models.BackupRecord, error) {
	if s.restoreCtrl != nil && s.restoreCtrl.IsRestoring() {
		return nil, nil
	}
	s.activeOps.Add(1)
	defer s.activeOps.Add(-1)

	nowStr := time.Now().UTC().Format(time.RFC3339)
	rows, err := s.db.QueryContext(ctx, `
		SELECT id FROM backup_schedules
		WHERE enabled = 1 AND (next_run IS NULL OR next_run = '' OR next_run <= ?)
		ORDER BY id ASC`, nowStr)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var dueIDs []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err == nil {
			dueIDs = append(dueIDs, id)
		}
	}

	var results []models.BackupRecord
	for _, id := range dueIDs {
		rec, runErr := s.ExecuteScheduledBackup(ctx, id)
		if runErr == nil && rec.ID > 0 {
			results = append(results, rec)
		}
	}
	return results, nil
}

// GetBackupHealth evaluates overall backup readiness, health indicators, and safety invariants.
func (s *Service) GetBackupHealth(ctx context.Context) (models.BackupHealthStatus, error) {
	var total, completed, failed int
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN status = 'completed' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN status = 'failed' THEN 1 ELSE 0 END), 0)
		FROM backups`).Scan(&total, &completed, &failed)
	if err != nil {
		return models.BackupHealthStatus{}, err
	}

	status := models.BackupHealthStatus{
		TotalBackups:    total,
		VerifiedBackups: completed,
		FailedBackups:   failed,
	}

	if completed == 0 {
		status.Status = "CRITICAL"
		status.Message = "No verified backups exist. Immediate backup is strongly recommended."
		return status, nil
	}

	var lastCreated, lastFilename, lastStatus, lastCloudStatus string
	err = s.db.QueryRowContext(ctx, `
		SELECT COALESCE(created_at, ''), COALESCE(filename, ''), COALESCE(status, ''), COALESCE(cloud_status, '')
		FROM backups ORDER BY id DESC LIMIT 1`).Scan(&lastCreated, &lastFilename, &lastStatus, &lastCloudStatus)
	if err == nil {
		status.LastBackupTime = lastCreated
		status.LastBackupFilename = lastFilename

		if t, parseErr := parseBackupTimestamp(lastCreated); parseErr == nil {
			status.HoursSinceLast = math.Round(time.Since(t).Hours()*10) / 10.0
		}
	}

	var failingSchedules int
	_ = s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM backup_schedules
		WHERE enabled = 1 AND last_status IN ('failed', 'partial')`).Scan(&failingSchedules)

	if lastStatus == "failed" {
		status.Status = "WARNING"
		status.Message = "The most recent backup attempt failed. Please check system logs and retry."
	} else if lastCloudStatus == "failed" {
		status.Status = "WARNING"
		status.Message = "Latest local backup succeeded, but Google Drive cloud upload failed. Check Drive connection."
	} else if failingSchedules > 0 {
		status.Status = "WARNING"
		status.Message = fmt.Sprintf("%d automated backup schedule(s) reported an error or partial cloud sync.", failingSchedules)
	} else if status.HoursSinceLast > 48.0 {
		status.Status = "WARNING"
		status.Message = fmt.Sprintf("Last backup was completed %.1f hours ago. Consider running a scheduled or manual backup.", status.HoursSinceLast)
	} else {
		status.Status = "HEALTHY"
		status.Message = fmt.Sprintf("Backup system is healthy. Last backup completed %.1f hours ago.", status.HoursSinceLast)
	}

	return status, nil
}
