package backup_test

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/pbkdf2"

	"github.com/janayuv/import-manager-next/backend/app/bootstrap"
	"github.com/janayuv/import-manager-next/backend/crypto"
	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/models"
)

func setupBackupEnv(t *testing.T) *bootstrap.Runtime {
	t.Helper()
	t.Setenv("IMPORT_MANAGER_DB_KEY", "backup-test-key-0123456789abcdef0123")
	t.Setenv("IMPORT_MANAGER_KEYRING_FILE", filepath.Join(t.TempDir(), "keyring.json"))
	dir := filepath.Join(t.TempDir(), "appdata")
	rt, err := bootstrap.Initialize(nil, dir)
	if err != nil {
		t.Fatalf("bootstrap failed: %v", err)
	}
	t.Cleanup(func() { _ = rt.Shutdown() })

	if _, err := rt.Security.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("admin setup failed: %v", err)
	}
	return rt
}

func encryptLegacyIMBK1(passphrase string, plain []byte) []byte {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	nonce := make([]byte, 12)
	_, _ = rand.Read(nonce)
	key := pbkdf2.Key([]byte(passphrase), salt, 100_000, 32, sha256.New)
	blk, _ := aes.NewCipher(key)
	gcm, _ := cipher.NewGCM(blk)
	ct := gcm.Seal(nil, nonce, plain, nil)
	out := append([]byte("IMBK1"), salt...)
	out = append(out, nonce...)
	out = append(out, ct...)
	return out
}

func TestBackupIMBK2IMKeyRestoreSafetyAndSchedules(t *testing.T) {
	rt := setupBackupEnv(t)

	baselineList, err := rt.Suppliers.List(models.SupplierPageRequest{Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("list baseline suppliers: %v", err)
	}
	baselineCount := baselineList.TotalCount

	s1, err := rt.Suppliers.Create(models.SupplierInput{
		SupplierName: "Before Snapshot Exports",
		Country:      "Germany",
		Email:        "snap@before.de",
		IsActive:     true,
	})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}

	// 1. Create IMBK2 encrypted backup + save passphrase to isolated keyring
	rec, err := rt.Backup.CreateBackup(models.CreateBackupRequest{
		Passphrase:    "BackupPass#2026",
		SavePassToKey: true,
		Notes:         "Pre-upgrade snapshot",
	})
	if err != nil {
		t.Fatalf("CreateBackup failed: %v", err)
	}
	if !rec.SidecarExists || rec.SizeBytes <= 0 || len(rec.SHA256) != 64 {
		t.Fatalf("unexpected backup record: %+v", rec)
	}
	hasPass, err := rt.Backup.HasSavedBackupPassphrase()
	if err != nil || !hasPass {
		t.Fatalf("expected saved backup passphrase in keyring, got %v (err=%v)", hasPass, err)
	}

	// 2. Export & re-import .imkey bundle
	imkeyPath := filepath.Join(t.TempDir(), "vault.imkey")
	expRes, err := rt.Backup.ExportIMKey(imkeyPath, "", "TransportKey#99")
	if err != nil || !expRes.HasBackupPass {
		t.Fatalf("ExportIMKey failed: %+v err=%v", expRes, err)
	}
	if err := rt.Backup.ClearBackupPassphrase(); err != nil {
		t.Fatalf("ClearBackupPassphrase failed: %v", err)
	}
	impRes, err := rt.Backup.ImportIMKey(imkeyPath, "TransportKey#99")
	if err != nil || !impRes.StoredInKeyring {
		t.Fatalf("ImportIMKey failed: %+v err=%v", impRes, err)
	}

	// 3. Dry-run verification succeeds using imported passphrase from keyring
	drySummary, err := rt.Backup.RestoreBackup(models.RestoreBackupRequest{
		BackupPath:    rec.Path,
		DryRun:        true,
		VerifySidecar: true,
	})
	if err != nil {
		t.Fatalf("DryRun restore failed: %v", err)
	}
	if !drySummary.DryRun || !drySummary.SidecarVerified || !drySummary.ForeignKeysOK || drySummary.BackupFormat != "IMBK2" {
		t.Fatalf("unexpected dry-run summary: %+v", drySummary)
	}
	if drySummary.TableCounts["suppliers"] != int64(baselineCount+1) {
		t.Fatalf("expected %d suppliers in dry-run counts, got %d", baselineCount+1, drySummary.TableCounts["suppliers"])
	}

	// 4. Corrupt sidecar and confirm restore rejects tampered hash
	origSidecar, _ := os.ReadFile(rec.Path + ".sha256")
	_ = os.WriteFile(rec.Path+".sha256", []byte(strings.Repeat("0", 64)+"\n"), 0o600)
	if _, err := rt.Backup.RestoreBackup(models.RestoreBackupRequest{
		BackupPath:    rec.Path,
		DryRun:        true,
		VerifySidecar: true,
	}); err == nil {
		t.Fatal("expected sidecar corruption error, got nil")
	}
	_ = os.WriteFile(rec.Path+".sha256", origSidecar, 0o600)

	// 5. Mutate DB after snapshot
	if _, err := rt.Suppliers.Create(models.SupplierInput{
		SupplierName: "Post Snapshot Supplier",
		Country:      "Japan",
		Email:        "after@post.jp",
		IsActive:     true,
	}); err != nil {
		t.Fatalf("create second supplier: %v", err)
	}

	// 6. Execute live restore and verify database rolls back to s1 only + creates safety backup
	restored, err := rt.Backup.RestoreBackup(models.RestoreBackupRequest{
		BackupPath:    rec.Path,
		DryRun:        false,
		VerifySidecar: true,
	})
	if err != nil {
		t.Fatalf("live RestoreBackup failed: %v", err)
	}
	if restored.SafetyBackupPath == "" || !restored.ForeignKeysOK {
		t.Fatalf("expected safety backup path & FK OK, got %+v", restored)
	}
	if _, err := os.Stat(restored.SafetyBackupPath); err != nil {
		t.Fatalf("safety backup file missing on disk: %v", err)
	}

	list, err := rt.Suppliers.List(models.SupplierPageRequest{Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("List post-restore failed: %v", err)
	}
	if list.TotalCount != baselineCount+1 {
		t.Fatalf("expected %d suppliers after restore (rolling back Post Snapshot Supplier), got total=%d", baselineCount+1, list.TotalCount)
	}
	foundS1 := false
	for _, item := range list.Items {
		if item.ID == s1.ID {
			foundS1 = true
		}
		if item.SupplierName == "Post Snapshot Supplier" {
			t.Fatalf("Post Snapshot Supplier should have been rolled back by restore")
		}
	}
	if !foundS1 {
		t.Fatalf("expected pre-snapshot supplier %s after restore", s1.ID)
	}

	// 7. Verify legacy IMBK1 (100k PBKDF2) backup decrypt & dry-run compatibility
	snapPlain := filepath.Join(t.TempDir(), "raw_legacy.db")
	if _, err := rt.DB.DB().Exec(`VACUUM INTO ?`, snapPlain); err != nil {
		t.Fatalf("vacuum raw snap: %v", err)
	}
	rawSnapBytes, _ := os.ReadFile(snapPlain)
	imbk1Bytes := encryptLegacyIMBK1("LegacyPass#1", rawSnapBytes)
	imbk1Path := filepath.Join(t.TempDir(), "legacy.imbk1")
	_ = os.WriteFile(imbk1Path, imbk1Bytes, 0o600)

	imbk1Res, err := rt.Backup.RestoreBackup(models.RestoreBackupRequest{
		BackupPath: imbk1Path,
		Passphrase: "LegacyPass#1",
		DryRun:     true,
	})
	if err != nil || imbk1Res.BackupFormat != "IMBK1" || !imbk1Res.ForeignKeysOK {
		t.Fatalf("IMBK1 compatibility dry-run failed: %+v err=%v", imbk1Res, err)
	}

	// 8. Schedules CRUD
	sched, err := rt.Backup.SaveBackupSchedule(models.SaveBackupScheduleInput{
		Name:           "Nightly Local Vault",
		CronExpr:       "0 2 * * *",
		Destination:    "local",
		RetentionCount: 7,
		RetentionDays:  30,
		Enabled:        true,
	})
	if err != nil || sched.ID == 0 {
		t.Fatalf("SaveBackupSchedule failed: %+v err=%v", sched, err)
	}
	scheds, err := rt.Backup.ListBackupSchedules()
	if err != nil || len(scheds) != 1 {
		t.Fatalf("ListBackupSchedules expected 1, got %d err=%v", len(scheds), err)
	}
	if err := rt.Backup.DeleteBackupSchedule(sched.ID); err != nil {
		t.Fatalf("DeleteBackupSchedule failed: %v", err)
	}

	// 9. DeleteBackupRecord and DeleteBackupFile
	bks, err := rt.Backup.ListBackups()
	if err != nil || len(bks) == 0 {
		t.Fatalf("ListBackups expected at least 1 backup, got len=%d err=%v", len(bks), err)
	}
	targetBk := bks[0]
	if _, err := os.Stat(targetBk.Path); err != nil {
		t.Fatalf("expected backup file to exist before delete: %v", err)
	}
	if err := rt.Backup.DeleteBackupRecord(targetBk.ID, true); err != nil {
		t.Fatalf("DeleteBackupRecord failed: %v", err)
	}
	if _, err := os.Stat(targetBk.Path); !os.IsNotExist(err) {
		t.Fatalf("expected backup file to be removed from disk, got err=%v", err)
	}
	if _, err := os.Stat(targetBk.Path + ".sha256"); !os.IsNotExist(err) {
		t.Fatalf("expected sidecar file to be removed from disk, got err=%v", err)
	}
	bksAfter, err := rt.Backup.ListBackups()
	if err != nil {
		t.Fatalf("ListBackups after delete failed: %v", err)
	}
	for _, b := range bksAfter {
		if b.ID == targetBk.ID {
			t.Fatalf("expected backup record %d to be deleted from table", targetBk.ID)
		}
	}
}

func TestBackupRestoreCrossMachinePortable(t *testing.T) {
	// 1. Simulate Machine A with Key A
	t.Setenv("IMPORT_MANAGER_DB_KEY", "machine-a-key-11111111111111111111111111111111")
	t.Setenv("IMPORT_MANAGER_KEYRING_FILE", filepath.Join(t.TempDir(), "keyring_a.json"))
	dirA := filepath.Join(t.TempDir(), "appdata_a")
	rtA, err := bootstrap.Initialize(nil, dirA)
	if err != nil {
		t.Fatalf("bootstrap A failed: %v", err)
	}
	defer func() { _ = rtA.Shutdown() }()

	if _, err := rtA.Security.CompleteAdminSetup("admin", "AdminPassA#123"); err != nil {
		t.Fatalf("admin setup A failed: %v", err)
	}

	// Insert distinct data on Machine A
	sup, err := rtA.Suppliers.Create(models.SupplierInput{
		SupplierName: "Machine A Global Supplier",
		Country:      "Germany",
		Email:        "global@machine-a.de",
		IsActive:     true,
	})
	if err != nil {
		t.Fatalf("create supplier on A: %v", err)
	}

	backupRec, err := rtA.Backup.CreateBackup(models.CreateBackupRequest{
		Passphrase: "UserCrossMachinePass#1",
		Notes:      "Exported for Machine B",
	})
	if err != nil {
		t.Fatalf("create backup on A failed: %v", err)
	}

	// 2. Simulate Machine B with a completely different database encryption key Key B
	t.Setenv("IMPORT_MANAGER_DB_KEY", "machine-b-key-22222222222222222222222222222222")
	t.Setenv("IMPORT_MANAGER_KEYRING_FILE", filepath.Join(t.TempDir(), "keyring_b.json"))
	dirB := filepath.Join(t.TempDir(), "appdata_b")
	rtB, err := bootstrap.Initialize(nil, dirB)
	if err != nil {
		t.Fatalf("bootstrap B failed: %v", err)
	}
	defer func() { _ = rtB.Shutdown() }()

	if _, err := rtB.Security.CompleteAdminSetup("admin", "AdminPassB#456"); err != nil {
		t.Fatalf("admin setup B failed: %v", err)
	}

	// 3. Restore backup on Machine B using ONLY the passphrase
	res, err := rtB.Backup.RestoreBackup(models.RestoreBackupRequest{
		BackupPath:    backupRec.Path,
		Passphrase:    "UserCrossMachinePass#1",
		DryRun:        false,
		VerifySidecar: true,
	})
	if err != nil {
		t.Fatalf("restore on Machine B failed: %v", err)
	}

	if !res.ForeignKeysOK || res.IntegrityCheck != "ok" {
		t.Fatalf("restore on B verification failed: %+v", res)
	}

	// 4. Confirm Machine B now has Machine A's data
	listB, err := rtB.Suppliers.List(models.SupplierPageRequest{Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("list on B failed: %v", err)
	}
	found := false
	for _, s := range listB.Items {
		if s.ID == sup.ID && s.SupplierName == "Machine A Global Supplier" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("Machine B did not find restored supplier %s", sup.ID)
	}
}

func TestBackupSchedulerSafetyAndHealthIndicators(t *testing.T) {
	rt := setupBackupEnv(t)
	ctx := context.Background()

	// 1. Initial health before any backups
	health0, err := rt.Backup.GetBackupHealth(ctx)
	if err != nil {
		t.Fatalf("GetBackupHealth failed: %v", err)
	}
	if health0.Status != "CRITICAL" {
		t.Fatalf("expected CRITICAL health when 0 backups exist, got %s", health0.Status)
	}

	// 2. Create schedule with retention count 2
	sched, err := rt.Backup.SaveBackupSchedule(models.SaveBackupScheduleInput{
		Name:           "Hourly Automated Vault",
		CronExpr:       "0 * * * *",
		Destination:    "local",
		RetentionCount: 2,
		RetentionDays:  7,
		Enabled:        true,
	})
	if err != nil {
		t.Fatalf("SaveBackupSchedule failed: %v", err)
	}

	// 3. Execute scheduled backup 1
	rec1, err := rt.Backup.ExecuteScheduledBackup(ctx, sched.ID)
	if err != nil {
		t.Fatalf("ExecuteScheduledBackup 1 failed: %v", err)
	}
	if rec1.Status != "completed" || !rec1.SidecarExists {
		t.Fatalf("unexpected rec1: %+v", rec1)
	}

	// 4. Verify health becomes HEALTHY
	health1, err := rt.Backup.GetBackupHealth(ctx)
	if err != nil || health1.Status != "HEALTHY" || health1.VerifiedBackups < 1 {
		t.Fatalf("expected HEALTHY health, got %+v (err=%v)", health1, err)
	}

	// 5. Invariant check: Pruning when only 1 completed backup exists must NOT delete anything
	pruned, err := rt.Backup.PruneRetainedBackups(ctx, sched)
	if err != nil || pruned != 0 {
		t.Fatalf("expected 0 pruned when 1 backup exists, got %d (err=%v)", pruned, err)
	}

	// 6. Create additional backups to test retention pruning
	time.Sleep(10 * time.Millisecond)
	rec2, err := rt.Backup.ExecuteScheduledBackup(ctx, sched.ID)
	if err != nil || rec2.Status != "completed" {
		t.Fatalf("ExecuteScheduledBackup 2 failed: %v", err)
	}
	time.Sleep(10 * time.Millisecond)
	rec3, err := rt.Backup.ExecuteScheduledBackup(ctx, sched.ID)
	if err != nil {
		t.Fatalf("ExecuteScheduledBackup 3 failed: %v", err)
	}

	// 7. Verify latest verified backup (rec3) still exists on disk and in database
	bks, err := rt.Backup.ListBackups()
	if err != nil {
		t.Fatalf("ListBackups failed: %v", err)
	}
	foundRec3 := false
	for _, b := range bks {
		if b.ID == rec3.ID {
			foundRec3 = true
		}
	}
	if !foundRec3 {
		t.Fatalf("latest verified backup %d was deleted by retention pruning! Must never delete latest recovery point.", rec3.ID)
	}
	if _, err := os.Stat(rec3.Path); err != nil {
		t.Fatalf("latest verified backup file missing from disk: %v", err)
	}

	// 8. Test missed schedule catch-up on startup
	pastTime := time.Now().UTC().Add(-2 * time.Hour).Format(time.RFC3339)
	_ = rt.Backup.MarkScheduleExecuted(sched.ID, pastTime, pastTime)
	dueBackups, err := rt.Backup.CheckAndRunDueSchedules(ctx)
	if err != nil {
		t.Fatalf("CheckAndRunDueSchedules failed: %v", err)
	}
	if len(dueBackups) == 0 {
		t.Fatalf("expected dueBackups to catch up on schedule in the past, got 0")
	}
}

type stubCloudUploader struct {
	uploaded []string
	failErr  error
}

func (s *stubCloudUploader) UploadScheduledBackup(_ context.Context, _ string, localFilePath string) (models.GoogleDriveRemoteFile, error) {
	if s.failErr != nil {
		return models.GoogleDriveRemoteFile{}, s.failErr
	}
	s.uploaded = append(s.uploaded, localFilePath)
	return models.GoogleDriveRemoteFile{
		ID:      "cloud-id-" + filepath.Base(localFilePath),
		Name:    filepath.Base(localFilePath),
		Locator: "gdrive:cloud-id-" + filepath.Base(localFilePath),
	}, nil
}

func TestBackupDriveUploadScopedRetentionAndScheduleControls(t *testing.T) {
	rt := setupBackupEnv(t)
	ctx := context.Background()

	// 1. Create a manual backup first — must NEVER be pruned by a schedule's retention limit
	manualRec, err := rt.Backup.CreateBackup(models.CreateBackupRequest{
		Passphrase:    "ManualVault#1",
		SavePassToKey: true,
		Destination:   "local",
		Notes:         "Pre-audit manual backup",
	})
	if err != nil {
		t.Fatalf("CreateBackup manual failed: %v", err)
	}

	// 2. Attach stub cloud uploader and test CreateBackup with destination='gdrive'
	uploader := &stubCloudUploader{}
	rt.Backup.SetCloudUploader(uploader)

	cloudManual, err := rt.Backup.CreateBackup(models.CreateBackupRequest{
		Destination: "gdrive",
		Notes:       "Manual cloud backup",
	})
	if err != nil {
		t.Fatalf("CreateBackup gdrive failed: %v", err)
	}
	if cloudManual.CloudStatus != "synced" || cloudManual.CloudFileID == "" {
		t.Fatalf("expected cloudManual synced with cloudFileId, got %+v", cloudManual)
	}

	// 3. Create a schedule with destination='gdrive', retentionCount=1, enabled=true
	sched, err := rt.Backup.SaveBackupSchedule(models.SaveBackupScheduleInput{
		Name:           "Cloud Nightly",
		CronExpr:       "0 2 * * *",
		TimeZone:       "Asia/Kolkata",
		Destination:    "gdrive",
		RetentionCount: 1,
		RetentionDays:  30,
		Enabled:        true,
	})
	if err != nil {
		t.Fatalf("SaveBackupSchedule failed: %v", err)
	}
	if sched.NextRun == "" {
		t.Fatalf("expected SaveBackupSchedule to compute initial NextRun, got empty")
	}

	// Verify brand-new future schedule does NOT run immediately on CheckAndRunDueSchedules
	due0, err := rt.Backup.CheckAndRunDueSchedules(ctx)
	if err != nil {
		t.Fatalf("CheckAndRunDueSchedules failed: %v", err)
	}
	if len(due0) != 0 {
		t.Fatalf("expected 0 due schedules for future schedule, got %d", len(due0))
	}

	// 4. Pause schedule, verify RunScheduleNow still works on demand
	paused, err := rt.Backup.ToggleBackupSchedule(sched.ID, false)
	if err != nil || paused.Enabled {
		t.Fatalf("ToggleBackupSchedule pause failed: %+v err=%v", paused, err)
	}
	run1, err := rt.Backup.RunScheduleNow(sched.ID)
	if err != nil {
		t.Fatalf("RunScheduleNow 1 failed: %v", err)
	}
	if run1.CloudStatus != "synced" || run1.ScheduleID != sched.ID {
		t.Fatalf("expected run1 cloud synced for schedule %d, got %+v", sched.ID, run1)
	}

	// Re-enable and simulate a Drive outage on run 2 -> local succeeds, schedule marks 'partial'
	resumed, err := rt.Backup.ToggleBackupSchedule(sched.ID, true)
	if err != nil || !resumed.Enabled {
		t.Fatalf("ToggleBackupSchedule enable failed: %+v err=%v", resumed, err)
	}
	uploader.failErr = os.ErrDeadlineExceeded
	run2, err := rt.Backup.RunScheduleNow(sched.ID)
	if err != nil {
		t.Fatalf("expected RunScheduleNow 2 to preserve verified local backup on cloud error, got err=%v", err)
	}
	if run2.Status != "completed" || run2.CloudStatus != "failed" {
		t.Fatalf("expected run2 local completed + cloud failed, got %+v", run2)
	}

	scheds, err := rt.Backup.ListBackupSchedules()
	if err != nil || len(scheds) != 1 || scheds[0].LastStatus != "partial" || scheds[0].ConsecutiveFailures != 1 {
		t.Fatalf("expected schedule lastStatus='partial' failures=1, got %+v (err=%v)", scheds, err)
	}

	// 5. Verify manual backups were NOT pruned by schedule retentionCount=1
	allBackups, err := rt.Backup.ListBackups()
	if err != nil {
		t.Fatalf("ListBackups failed: %v", err)
	}
	foundManual := false
	foundCloudManual := false
	foundRun1 := false
	foundRun2 := false
	for _, b := range allBackups {
		switch b.ID {
		case manualRec.ID:
			foundManual = true
		case cloudManual.ID:
			foundCloudManual = true
		case run1.ID:
			foundRun1 = true
		case run2.ID:
			foundRun2 = true
		}
	}
	if !foundManual || !foundCloudManual {
		t.Fatalf("manual backups must never be pruned by schedule retention! manual=%v cloudManual=%v", foundManual, foundCloudManual)
	}
	if foundRun1 || !foundRun2 {
		t.Fatalf("expected run1 pruned and run2 retained under retentionCount=1; foundRun1=%v foundRun2=%v", foundRun1, foundRun2)
	}
}

func TestPreUpdateSnapshotPrefixPruningAndActiveOps(t *testing.T) {
	rt := setupBackupEnv(t)
	ctx := context.Background()

	if rt.Backup.IsOperationRunning() {
		t.Fatalf("expected IsOperationRunning=false initially")
	}

	// Create a restore/migration safety backup that MUST NOT be pruned by pre-update cleanup
	safetyRec, err := rt.Backup.CreateSafetySnapshot(ctx, "admin", "", "Restore safety snapshot")
	if err != nil {
		t.Fatalf("CreateSafetySnapshot: %v", err)
	}
	if !strings.HasPrefix(filepath.Base(safetyRec.Path), "safety_backup_") {
		t.Fatalf("expected safety_backup_ prefix, got %s", safetyRec.Path)
	}

	// Create 3 pre_update snapshots with distinct modtimes and prune keeping newest 2
	var prePaths []string
	for i := 0; i < 3; i++ {
		rec, pErr := rt.Backup.CreatePreUpdateSnapshot(ctx, "system", "Pre-update snapshot")
		if pErr != nil {
			t.Fatalf("CreatePreUpdateSnapshot %d: %v", i, pErr)
		}
		if !strings.HasPrefix(filepath.Base(rec.Path), "pre_update_") {
			t.Fatalf("expected pre_update_ prefix, got %s", rec.Path)
		}
		ts := time.Now().Add(time.Duration(i) * time.Minute)
		_ = os.Chtimes(rec.Path, ts, ts)
		_ = os.Chtimes(rec.Path+".sha256", ts, ts)
		prePaths = append(prePaths, rec.Path)
	}

	if err := rt.Backup.PrunePreUpdateSnapshots(2); err != nil {
		t.Fatalf("PrunePreUpdateSnapshots: %v", err)
	}

	// Oldest 1 pre_update_* (and its .sha256) should be deleted; newest 2 + safety_backup_* preserved
	for i := 0; i < 1; i++ {
		if _, statErr := os.Stat(prePaths[i]); !os.IsNotExist(statErr) {
			t.Fatalf("expected old pre_update snapshot %s to be pruned", prePaths[i])
		}
		if _, statErr := os.Stat(prePaths[i] + ".sha256"); !os.IsNotExist(statErr) {
			t.Fatalf("expected old pre_update sidecar %s.sha256 to be pruned", prePaths[i])
		}
	}
	for i := 1; i < 3; i++ {
		if _, statErr := os.Stat(prePaths[i]); statErr != nil {
			t.Fatalf("expected recent pre_update snapshot %s to remain: %v", prePaths[i], statErr)
		}
	}
	if _, statErr := os.Stat(safetyRec.Path); statErr != nil {
		t.Fatalf("expected safety_backup snapshot %s to remain untouched: %v", safetyRec.Path, statErr)
	}
}

type blockingCloudUploader struct {
	started chan struct{}
	release chan struct{}
}

func (b *blockingCloudUploader) UploadScheduledBackup(_ context.Context, _ string, localFilePath string) (models.GoogleDriveRemoteFile, error) {
	close(b.started)
	<-b.release
	return models.GoogleDriveRemoteFile{
		ID:      "cloud-id-" + filepath.Base(localFilePath),
		Name:    filepath.Base(localFilePath),
		Locator: "gdrive:cloud-id-" + filepath.Base(localFilePath),
	}, nil
}

func TestBackupIsOperationRunningTrueWhileUploadInFlight(t *testing.T) {
	rt := setupBackupEnv(t)
	blocker := &blockingCloudUploader{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	rt.Backup.SetCloudUploader(blocker)

	done := make(chan error, 1)
	go func() {
		_, err := rt.Backup.CreateBackup(models.CreateBackupRequest{
			Passphrase:  "TestPass#2026",
			Destination: "gdrive",
			Notes:       "In-flight busy check",
		})
		done <- err
	}()

	select {
	case <-blocker.started:
	case err := <-done:
		t.Fatalf("CreateBackup finished unexpectedly before upload started: %v", err)
	case <-time.After(90 * time.Second):
		t.Fatalf("timed out waiting for backup upload to start")
	}

	if !rt.Backup.IsOperationRunning() {
		close(blocker.release)
		<-done
		t.Fatalf("expected IsOperationRunning()=true while backup/upload is in flight")
	}

	close(blocker.release)
	if err := <-done; err != nil {
		t.Fatalf("CreateBackup failed: %v", err)
	}
	if rt.Backup.IsOperationRunning() {
		t.Fatalf("expected IsOperationRunning()=false after backup completed")
	}
}

func TestBackupMultiCompanyIsolationAndRestoreCompanyGuard(t *testing.T) {
	rt := setupBackupEnv(t)

	// 1. Create supplier in PRIMARY and take backup
	primarySup, err := rt.Suppliers.Create(models.SupplierInput{
		SupplierName: "Primary Only Supplier",
		Country:      "India",
		Email:        "primary@example.com",
		IsActive:     true,
	})
	if err != nil {
		t.Fatalf("create primary supplier: %v", err)
	}
	recPrimary, err := rt.Backup.CreateBackup(models.CreateBackupRequest{
		Passphrase:    "MultiCompany#2026",
		SavePassToKey: true,
		Notes:         "Primary snapshot",
	})
	if err != nil {
		t.Fatalf("CreateBackup primary failed: %v", err)
	}
	if filepath.Base(filepath.Dir(recPrimary.Path)) != "PRIMARY" {
		t.Fatalf("expected primary backup in PRIMARY folder, got %s", recPrimary.Path)
	}
	if !strings.HasPrefix(recPrimary.Filename, "PRIMARY_backup_") {
		t.Fatalf("expected PRIMARY_backup_ filename prefix, got %s", recPrimary.Filename)
	}

	// 2. Create second company ACME and switch immediately
	acme, err := rt.Company.CreateCompany(models.CreateCompanyInput{
		Name:              "Acme Exports Pvt Ltd",
		ShortCode:         "ACME",
		GSTIN:             "27AAACA1234A1Z5",
		SwitchImmediately: true,
	})
	if err != nil {
		t.Fatalf("CreateCompany ACME failed: %v", err)
	}

	acmeSup, err := rt.Suppliers.Create(models.SupplierInput{
		SupplierName: "Acme Exclusive Supplier",
		Country:      "Germany",
		Email:        "acme@example.de",
		IsActive:     true,
	})
	if err != nil {
		t.Fatalf("create ACME supplier: %v", err)
	}
	recAcme, err := rt.Backup.CreateBackup(models.CreateBackupRequest{
		Passphrase: "MultiCompany#2026",
		Notes:      "Acme snapshot",
	})
	if err != nil {
		t.Fatalf("CreateBackup ACME failed: %v", err)
	}
	if filepath.Base(filepath.Dir(recAcme.Path)) != "ACME" {
		t.Fatalf("expected ACME backup in ACME folder, got %s", recAcme.Path)
	}
	if !strings.HasPrefix(recAcme.Filename, "ACME_backup_") {
		t.Fatalf("expected ACME_backup_ filename prefix, got %s", recAcme.Filename)
	}

	// 3. Dry-run primary backup while ACME is active -> succeeds with MISMATCH metadata
	drySummary, err := rt.Backup.RestoreBackup(models.RestoreBackupRequest{
		BackupPath:    recPrimary.Path,
		DryRun:        true,
		VerifySidecar: true,
	})
	if err != nil {
		t.Fatalf("dry-run mismatch failed unexpectedly: %v", err)
	}
	if drySummary.CompanyMatchStatus != "MISMATCH" {
		t.Fatalf("expected CompanyMatchStatus=MISMATCH, got %q", drySummary.CompanyMatchStatus)
	}
	if drySummary.BackupCompany == nil || drySummary.BackupCompany.ShortCode != "PRIMARY" {
		t.Fatalf("expected BackupCompany.ShortCode=PRIMARY, got %+v", drySummary.BackupCompany)
	}
	if drySummary.ActiveCompany == nil || drySummary.ActiveCompany.ShortCode != "ACME" {
		t.Fatalf("expected ActiveCompany.ShortCode=ACME, got %+v", drySummary.ActiveCompany)
	}

	// 4. Live restore primary backup while ACME is active -> blocked by default, ACME data intact
	if _, err := rt.Backup.RestoreBackup(models.RestoreBackupRequest{
		BackupPath:    recPrimary.Path,
		DryRun:        false,
		VerifySidecar: true,
	}); err == nil || !strings.Contains(err.Error(), "COMPANY_MISMATCH") {
		t.Fatalf("expected COMPANY_MISMATCH error, got %v", err)
	}
	listAcme, err := rt.Suppliers.List(models.SupplierPageRequest{Page: 1, PageSize: 100})
	if err != nil || listAcme.TotalCount != 1 || listAcme.Items[0].ID != acmeSup.ID {
		t.Fatalf("expected ACME supplier intact after blocked restore, got %+v (err=%v)", listAcme, err)
	}

	// 5. Override with wrong confirmation code -> blocked
	if _, err := rt.Backup.RestoreBackup(models.RestoreBackupRequest{
		BackupPath:               recPrimary.Path,
		DryRun:                   false,
		VerifySidecar:            true,
		AllowCompanyMismatch:     true,
		ConfirmTargetCompanyCode: "WRONG",
	}); err == nil || !strings.Contains(err.Error(), "COMPANY_MISMATCH_CONFIRM_REQUIRED") {
		t.Fatalf("expected COMPANY_MISMATCH_CONFIRM_REQUIRED error, got %v", err)
	}

	// 6. Override with correct active short code "ACME" -> succeeds & preserves ACME registry link
	overrideRes, err := rt.Backup.RestoreBackup(models.RestoreBackupRequest{
		BackupPath:               recPrimary.Path,
		DryRun:                   false,
		VerifySidecar:            true,
		AllowCompanyMismatch:     true,
		ConfirmTargetCompanyCode: "ACME",
	})
	if err != nil {
		t.Fatalf("override restore failed: %v", err)
	}
	if !overrideRes.ForeignKeysOK || overrideRes.SafetyBackupPath == "" {
		t.Fatalf("unexpected override restore summary: %+v", overrideRes)
	}
	activeAfterOverride, err := rt.Company.GetActiveCompany()
	if err != nil || activeAfterOverride.ID != acme.ID {
		t.Fatalf("expected active company ID %s preserved after override, got %+v (err=%v)", acme.ID, activeAfterOverride, err)
	}
	listAfterOverride, err := rt.Suppliers.List(models.SupplierPageRequest{Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("list suppliers after override failed: %v", err)
	}
	foundPrimarySup := false
	for _, s := range listAfterOverride.Items {
		if s.ID == primarySup.ID {
			foundPrimarySup = true
		}
	}
	if !foundPrimarySup {
		t.Fatalf("expected primary supplier %s after override restore", primarySup.ID)
	}

	// Restore ACME's own backup cleanly (MATCH)
	if _, err := rt.Backup.RestoreBackup(models.RestoreBackupRequest{
		BackupPath:               recAcme.Path,
		DryRun:                   false,
		VerifySidecar:            true,
		AllowCompanyMismatch:     true,
		ConfirmTargetCompanyCode: "ACME",
	}); err != nil {
		t.Fatalf("restore ACME backup failed: %v", err)
	}

	// 7. Legacy untagged backup (no company_profile rows) -> LEGACY_UNTAGGED, blocked without override, succeeds with override
	plainSnap := filepath.Join(t.TempDir(), "untagged.db")
	if _, err := rt.DB.DB().Exec(`VACUUM INTO ?`, plainSnap); err != nil {
		t.Fatalf("vacuum untagged snap: %v", err)
	}
	untaggedMgr, err := connection.OpenEncrypted(plainSnap, "backup-test-key-0123456789abcdef0123")
	if err != nil {
		t.Fatalf("open untagged snap: %v", err)
	}
	if _, err := untaggedMgr.DB().Exec(`DELETE FROM company_profile;`); err != nil {
		_ = untaggedMgr.Close()
		t.Fatalf("clear company_profile in untagged snap: %v", err)
	}
	_ = untaggedMgr.Close()

	untaggedBytes, err := os.ReadFile(plainSnap)
	if err != nil {
		t.Fatalf("read untagged snap: %v", err)
	}
	encUntagged, err := crypto.EncryptBackupIMBK2(untaggedBytes, "MultiCompany#2026")
	if err != nil {
		t.Fatalf("encrypt untagged snap: %v", err)
	}
	untaggedPath := filepath.Join(t.TempDir(), "legacy_untagged.imbk2")
	if err := os.WriteFile(untaggedPath, encUntagged, 0o600); err != nil {
		t.Fatalf("write untagged backup: %v", err)
	}

	dryUntagged, err := rt.Backup.RestoreBackup(models.RestoreBackupRequest{
		BackupPath:    untaggedPath,
		DryRun:        true,
		VerifySidecar: false,
	})
	if err != nil {
		t.Fatalf("dry-run untagged failed: %v", err)
	}
	if dryUntagged.CompanyMatchStatus != "LEGACY_UNTAGGED" {
		t.Fatalf("expected LEGACY_UNTAGGED, got %q", dryUntagged.CompanyMatchStatus)
	}
	if _, err := rt.Backup.RestoreBackup(models.RestoreBackupRequest{
		BackupPath:    untaggedPath,
		DryRun:        false,
		VerifySidecar: false,
	}); err == nil || !strings.Contains(err.Error(), "COMPANY_MISMATCH") {
		t.Fatalf("expected COMPANY_MISMATCH for untagged live restore without override, got %v", err)
	}
	if _, err := rt.Backup.RestoreBackup(models.RestoreBackupRequest{
		BackupPath:               untaggedPath,
		DryRun:                   false,
		VerifySidecar:            false,
		AllowCompanyMismatch:     true,
		ConfirmTargetCompanyCode: "ACME",
	}); err != nil {
		t.Fatalf("untagged live restore with override failed: %v", err)
	}
	activeAfterUntagged, err := rt.Company.GetActiveCompany()
	if err != nil || activeAfterUntagged.ID != acme.ID || activeAfterUntagged.ShortCode != "ACME" {
		t.Fatalf("expected ACME company_profile preserved after untagged restore, got %+v (err=%v)", activeAfterUntagged, err)
	}
}

