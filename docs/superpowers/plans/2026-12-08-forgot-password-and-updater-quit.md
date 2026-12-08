# Forgot Password (Google Authenticator TOTP) & In-App Updater Auto-Close Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add offline Google Authenticator (TOTP) + one-time recovery-code password reset on the Desktop Sign-In screen (plus Security Center management), and fix the in-app updater so it guards busy operations, creates a pre-update snapshot, launches the `.exe` installer with `--wait-pid`, cleanly quits the app, and supports standard-user relaunch via Explorer.

**Architecture:**
1. **Auth & TOTP Recovery:** Pure Go RFC 6238 TOTP & salted SHA-256 recovery code primitives in `backend/crypto/totp.go` with an injectable clock; `security.Service` manages session-bound 10-minute enrollment (requiring current password), verification-first reset with dedicated `"totp_reset:<user>"` lockout + `totpResetMu`, and `--recovery` TOTP gating; `LoginPage.tsx` and `SecurityCenterPage.tsx` expose the UI with offline QR rendering via `qrcode`.
2. **Updater & Safe Shutdown:** `backup.Service` adds `activeOps` (`IsOperationRunning`) and `CreatePreUpdateSnapshot` (`pre_update_*` prefix + pruning newest 3); `company.Service` adds `switching` (`IsSwitching`); `scheduler.Scheduler` tracks the startup catch-up run in `s.wg` and derives job timeouts from its cancellable `ctx`; `updater.Service` enforces `.exe`-only, busy guard, pre-update snapshot, `--wait-pid`, and delayed `app.Quit()`; `main.go` adds `SingleInstance` and safe `coord.Close()` on error; `project.nsi` adds `.onInit` PID wait + `CloseHandle` and `LaunchAsUser` via `explorer.exe`.

**Tech Stack:** Go 1.26 (`sqlcipher`, Wails v3.1.0), React 19 / TypeScript 5.8, React Hook Form + Zod, `qrcode` npm package, Vitest, NSIS.

**Spec:** [2026-12-08-forgot-password-and-updater-quit-design.md](file:///d:/Import%20System/docs/superpowers/specs/2026-12-08-forgot-password-and-updater-quit-design.md)

## Global Constraints
- `auth.totp_enabled`, `auth.totp_secret`, `auth.totp_confirmed_at`, `auth.totp_last_used_step`, and `auth.totp_recovery_codes` stored in `app_settings` (SQLCipher encrypted).
- TOTP uses HMAC-SHA1, 6 digits, 30s period, `±1` step skew (`90s` window), replay protection via `totp_last_used_step`.
- Recovery codes: 8 codes, 12 Base32 chars (`XXXX-XXXX-XXXX`, 60-bit), stored as salted SHA-256 hashes.
- Strict verification-first order in `ResetPasswordWithRecovery` and `RecoverySetAdminPassword`: lockout check → verify TOTP/recovery code → validate complexity & password history → single atomic transaction (never consume recovery codes or reveal history errors on wrong codes).
- Accept `.exe` only in `ApplyUpdate`; keep `cmd.exe /c start "" <path> --wait-pid=<pid>` on Windows for UAC elevation.
- Pre-update backups MUST use prefix `pre_update_` (never `safety_backup_`), and pruning only deletes older `pre_update_*` files (keep newest 3).
- Frontend QR rendering uses the `qrcode` npm package offline (no external network requests).

## Review Focus
- Wrong TOTP/recovery code paired with a previously used password MUST return the exact same generic verification error as a wrong code paired with a brand-new password (no password-history oracle, no Argon2id DoS).
- Rejecting a weak/reused new password after a valid recovery code MUST NOT mark that recovery code as used.
- `ApplyUpdate` busy guard MUST refuse before `CreatePreUpdateSnapshot` starts when a backup, restore, or company switch is in progress.
- `ConfirmTOTPSetup` recovery codes dialog in `SecurityCenterPage` MUST NOT allow closing/finishing until the `"I have saved my recovery codes"` checkbox is checked.
- `Scheduler.Stop()` MUST cancel and wait for the startup catch-up `RunOnce(ctx)` goroutine cleanly.

---

### Task 1: TOTP & Recovery Code Crypto Primitives

**Files:**
- Create: `backend/crypto/totp.go`
- Test: `backend/crypto/totp_test.go`

**Interfaces:**
- Produces:
  - `RecoveryCodeEntry` struct (`ID`, `Salt`, `Hash`, `Used`, `UsedAt`)
  - `GenerateTOTPSecret() (string, error)`
  - `BuildOTPAuthURI(issuer, account, secret string) string`
  - `GenerateTOTPCode(secret string, at time.Time) (string, error)`
  - `VerifyTOTPCode(secret, code string, at time.Time, lastUsedStep int64) (matched bool, step int64, err error)`
  - `GenerateRecoveryCodes(count int) (plain []string, entries []RecoveryCodeEntry, err error)`
  - `VerifyAndConsumeRecoveryCode(entries []RecoveryCodeEntry, candidate string, at time.Time) (updated []RecoveryCodeEntry, matched bool)`

- [ ] **Step 1: Write failing tests in `backend/crypto/totp_test.go`**
  - Test RFC 6238 code generation & verification across `step-1`, `step`, `step+1` (`±30s` skew) and rejection at `step-2` / `step+2` using explicit `time.Time` values.
  - Test replay protection: verifying a code when `step <= lastUsedStep` returns `matched = false`.
  - Test `BuildOTPAuthURI` formatting for issuer `"Import Manager"` and account `"admin"`.
  - Test `GenerateRecoveryCodes(8)` produces 8 `XXXX-XXXX-XXXX` codes, `VerifyAndConsumeRecoveryCode` matches case-insensitively with or without hyphens, marks only that entry `Used: true`, and rejects reuse on a second call.

- [ ] **Step 2: Run test to verify it fails**
  - Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/crypto/...`
  - Expected: FAIL with undefined TOTP symbols.

- [ ] **Step 3: Implement `backend/crypto/totp.go`**
  - Pure Go RFC 6238 HMAC-SHA1 6-digit 30s TOTP (`crypto/hmac`, `crypto/sha1`, `crypto/subtle`, `encoding/base32`), Base32 normalization, `XXXX-XXXX-XXXX` 12-char Base32 recovery code generation, and salted SHA-256 verification.

- [ ] **Step 4: Run tests to verify pass**
  - Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" -v ./backend/crypto/...`
  - Expected: PASS.

---

### Task 2: Security Service TOTP Enrollment, Verification-First Reset, `--recovery` Gate & Lockout Labeling

**Files:**
- Modify: `backend/services/security/service.go`
- Test: `backend/services/security/security_test.go`

**Interfaces:**
- Consumes: Task 1 (`backend/crypto/totp.go`)
- Produces:
  - `AuthSetupStatus.TOTPEnabled bool`
  - `TOTPSetupBeginResult` (`Secret`, `OTPAuthURL`, `ExpiresAt`)
  - `TOTPStatus` (`Enabled`, `ConfirmedAt`, `RemainingRecoveryCodes`)
  - `AccountLockoutSummary` / extended `SecurityDashboardMetrics` (distinguishing Sign-in vs Password Reset lockouts)
  - `Service.SetClock(now func() time.Time)` (or internal `now` injectable in tests)
  - `Service.GetTOTPStatus() (TOTPStatus, error)`
  - `Service.BeginTOTPSetup(currentPassword string) (TOTPSetupBeginResult, error)`
  - `Service.ConfirmTOTPSetup(code string) ([]string, error)`
  - `Service.RegenerateRecoveryCodes(currentPassword string) ([]string, error)`
  - `Service.DisableTOTP(currentPassword string) error`
  - `Service.ResetPasswordWithRecovery(code, newPassword string) error`
  - `Service.RecoverySetAdminPassword(newPassword, verificationCode string) error`
  - `Service.GetAllLockoutStatuses() ([]LockoutStatus, error)` (or labeled login + reset lockout statuses)

- [ ] **Step 1: Write failing tests in `backend/services/security/security_test.go`**
  - `BeginTOTPSetup` rejects wrong `currentPassword`; when valid, returns `OTPAuthURL` and binds pending secret to `sessionID` with 10-minute TTL (test expired setup and different-session confirmation both fail using injected clock).
  - `ConfirmTOTPSetup` enables TOTP, sets `totp_last_used_step`, returns 8 recovery codes, and sets `AuthSetupStatus.TOTPEnabled = true`.
  - `ResetPasswordWithRecovery`:
    - Wrong code + reused historical password returns the **exact same** generic error as wrong code + brand-new password (proving verification happens before `ValidatePasswordComplexity` / `checkPasswordHistory`).
    - Valid code + weak/reused password returns policy/history error **without** consuming the recovery code (recovery code still works on retry with valid new password).
    - Valid TOTP code resets password, rejects replay of same step, clears both login lockout and `"totp_reset:<user>"` lockout.
    - 5 failed reset attempts lock `"totp_reset:<user>"` and block subsequent attempts even with valid code until cleared/expired.
  - `RecoverySetAdminPassword` in `--recovery` mode:
    - When `auth.totp_enabled == "false"`, works with empty `verificationCode`.
    - When `auth.totp_enabled == "true"`, rejects empty/invalid `verificationCode` and succeeds with valid TOTP or recovery code.
  - `RegenerateRecoveryCodes` and `DisableTOTP` require valid `currentPassword`.
  - `GetSecurityDashboardMetrics` + lockout summary clearly separates Sign-in vs Password Reset lockouts.

- [ ] **Step 2: Run tests to verify failure**
  - Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/security/...`
  - Expected: FAIL (new methods/fields missing).

- [ ] **Step 3: Implement TOTP management & reset logic in `backend/services/security/service.go`**
  - Add `now func() time.Time`, `totpResetMu sync.Mutex`, and `pendingTOTP` state (`sessionID`, `userID`, `secret`, `expiresAt`).
  - Implement all methods following the exact verification-first order and single-transaction persistence from the spec.
  - Update `GetSecurityDashboardMetrics` (count `user_id NOT LIKE 'totp_reset:%'` for login lockouts, or expose `ResetLockedAccounts` / labeled `GetAllLockoutStatuses`) and update `ResetAccountLockout` so admins can clear either login or `totp_reset:<user>` lockout cleanly.

- [ ] **Step 4: Run tests to verify pass**
  - Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" -v ./backend/services/security/...`
  - Expected: PASS.

---

### Task 3: Backup Busy Counter, Pre-Update Snapshot + Pruning, Company Switch Flag, and Scheduler Context/WaitGroup Fix

**Files:**
- Modify: `backend/services/backup/service.go`
- Modify: `backend/services/company/service.go`
- Modify: `backend/scheduler/scheduler.go`
- Test: `backend/services/backup/backup_test.go`, `backend/services/company/company_test.go` (or existing test files), `backend/scheduler/scheduler_test.go`

**Interfaces:**
- Produces:
  - `backup.Service.IsOperationRunning() bool`
  - `backup.Service.CreatePreUpdateSnapshot(ctx context.Context, actor, notes string) (models.BackupRecord, error)`
  - `backup.Service.PrunePreUpdateSnapshots(keep int) error`
  - `company.Service.IsSwitching() bool`
  - `scheduler.Scheduler.RunOnce(ctx context.Context)` (using `s.wg.Add(1)` around startup catch-up and deriving per-job timeouts from `ctx`)

- [ ] **Step 1: Write failing tests**
  - `backup`: Verify `CreatePreUpdateSnapshot` creates `pre_update_*.imbk2` + `.sha256`, `PrunePreUpdateSnapshots(3)` deletes older `pre_update_*` files while preserving all `safety_backup_*` files; verify `activeOps` counter makes `IsOperationRunning()` true during active backup/restore/upload.
  - `company`: Verify `IsSwitching()` is false initially and becomes true while `switchDB` executes (tested via callback hook inside `switchDB`).
  - `scheduler`: Verify `Start()` tracks catch-up `RunOnce(ctx)` in `wg` and cancels its `ctx` when `Stop()` is called so `Stop()` does not return until the cancelled catch-up job exits.

- [ ] **Step 2: Run tests to verify failure**
  - Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/backup/... ./backend/services/company/... ./backend/scheduler/...`

- [ ] **Step 3: Implement changes in `backup/service.go`, `company/service.go`, `scheduler/scheduler.go`**
  - `backup/service.go`: Add `activeOps atomic.Int32` + `beginOp()/endOp()` helper around `CreateBackup`, `CreateSafetySnapshot`, `CreatePreUpdateSnapshot`, `RestoreBackup`, `ExecuteScheduledBackup`/`executeScheduledBackupInternal`, and cloud upload; add `IsOperationRunning() bool`, `CreatePreUpdateSnapshot`, and `PrunePreUpdateSnapshots(keep int)`.
  - `company/service.go`: Add `switching atomic.Bool` set during `SwitchCompany` and `IsSwitching() bool`.
  - `scheduler/scheduler.go`: Wrap startup catch-up in `s.wg.Add(1)` / `defer s.wg.Done()`, pass `ctx` into `RunOnce(ctx)`, and derive every `context.WithTimeout` inside `RunOnce` from `ctx`.

- [ ] **Step 4: Run tests to verify pass**
  - Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/backup/... ./backend/services/company/... ./backend/scheduler/...`
  - Expected: PASS.

---

### Task 4: Updater Busy Guard, Pre-Update Snapshot, `--wait-pid`, `.exe`-Only, `app.Quit()`, `main.go` SingleInstance & NSIS Installer

**Files:**
- Modify: `backend/services/updater/service.go`
- Modify: `backend/services/updater/export_test.go`
- Modify: `app.go`
- Modify: `main.go`
- Modify: `build/windows/nsis/project.nsi`
- Test: `backend/services/updater/updater_test.go`

**Interfaces:**
- Consumes: Task 3 (`backup.Service.IsOperationRunning`, `CreatePreUpdateSnapshot`, `PrunePreUpdateSnapshots`, `company.Service.IsSwitching`, `RestoreControl.IsRestoring`)
- Produces:
  - `updater.Service.SetBusyCheck(fn func() error)`
  - `updater.Service.SetPreUpdateBackup(fn func(ctx context.Context) error)`
  - `updater.Service.SetQuitFunc(fn func())`
  - `updater.Service.ApplyUpdate(installerPath string) error` (`.exe` only, busy guard before backup, pre-update backup, `cmd.exe /c start "" <path> --wait-pid=<pid>`, audit, delayed `quitFunc`)

- [ ] **Step 1: Write failing tests in `backend/services/updater/updater_test.go`**
  - Reject `.msi` installer path (`.exe` only).
  - Busy guard error refuses `ApplyUpdate` **before** `preUpdateBackup` or `quitFunc` is called.
  - Pre-update backup error aborts `ApplyUpdate` before launching installer or calling `quitFunc`.
  - Valid `.exe` update invokes `preUpdateBackup`, records command args containing `--wait-pid=<pid>` (via injectable command builder / test hook), and invokes `quitFunc`.

- [ ] **Step 2: Run tests to verify failure**
  - Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/updater/...`

- [ ] **Step 3: Implement updater, `main.go`, `app.go`, and `project.nsi` updates**
  - `backend/services/updater/service.go`: Enforce `.exe` only; run `busyCheck()` before `preUpdateBackup(2m ctx)`; pass `--wait-pid=<pid>` via `cmd.exe /c start "" <cleanPath> --wait-pid=<pid>` on Windows; schedule `quitFunc` via `time.AfterFunc(250*time.Millisecond, quitFunc)` when `!skipLaunchInTest`.
  - `main.go`: Wire `SingleInstance` (`UniqueID: "com.janayuv.import-manager-next"`), wire `rt.Updater.SetBusyCheck`, `SetPreUpdateBackup`, and `SetQuitFunc(func() { app.Quit() })`, and replace `log.Fatal(err)` after `app.Run()` with explicit `coord.Close()` + `os.Exit(1)` (or `run() error` helper).
  - `build/windows/nsis/project.nsi`: In `.onInit`, parse `--wait-pid=` via `GetParameters`/`GetOptions`, poll `OpenProcess` + `WaitForSingleObject` up to 30s with `CloseHandle` and retry prompt if still running; replace finish launch with `MUI_FINISHPAGE_RUN_FUNCTION LaunchAsUser` using `"$WINDIR\explorer.exe" "$INSTDIR\${PRODUCT_EXECUTABLE}"`.

- [ ] **Step 4: Regenerate Wails v3 bindings & run full Go test suite**
  - Run: `wails3 generate bindings -clean=true -ts ./...`
  - Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./...`
  - Expected: PASS across all Go packages.

---

### Task 5: Frontend Services, QR Dependency, Login Forgot Password, Security Center TOTP & Labeled Lockouts

**Files:**
- Modify: `frontend/package.json` (install `qrcode` and `@types/qrcode`)
- Modify: `frontend/src/services/security-service.ts`
- Modify: `frontend/src/pages/LoginPage.tsx`
- Modify: `frontend/src/pages/admin/SecurityCenterPage.tsx`
- Test: `frontend/src/App.test.tsx`, `frontend/src/pages/SecurityCenter.test.tsx` (new focused test file)

**Interfaces:**
- Consumes: Generated Wails bindings from Task 4 (`SecurityBindings`, `AuthSetupStatus.TOTPEnabled`, `TOTPSetupBeginResult`, `TOTPStatus`, etc.)

- [ ] **Step 1: Install `qrcode` + `@types/qrcode` in `frontend/` and update `security-service.ts`**
  - Run: `npm install qrcode` and `npm install -D @types/qrcode` inside `frontend/`.
  - Add typed wrappers in `security-service.ts` for `getTOTPStatus`, `beginTOTPSetup`, `confirmTOTPSetup`, `regenerateRecoveryCodes`, `disableTOTP`, `resetPasswordWithRecovery`, `getAllLockoutStatuses`, and update `recoverySetAdminPassword(newPassword, verificationCode)`.

- [ ] **Step 2: Write failing frontend tests (`App.test.tsx` + `SecurityCenter.test.tsx`)**
  - `App.test.tsx`:
    - Clicking **Forgot password?** when `totpEnabled: true` renders code + new password + confirm password form, calls `resetPasswordWithRecovery`, and shows success state.
    - Clicking **Forgot password?** when `totpEnabled: false` shows `--recovery` guidance and Security Center setup recommendation.
    - `--recovery` panel requires verification code input when `totpEnabled: true` and passes it to `recoverySetAdminPassword`.
  - `SecurityCenter.test.tsx`:
    - TOTP setup requires entering current password, renders QR code (`<img>` or `<canvas>` data URL) + manual key, verifies 6-digit code, displays 8 recovery codes, and **disables/blocks the Done/Close button until "I have saved my recovery codes" checkbox is checked**.
    - Low-codes warning (`<= 2` remaining codes) renders visibly.
    - Lockout Status card labels Sign-in Lockout and Password Reset Lockout separately.

- [ ] **Step 3: Run tests to verify failure**
  - Run: `npm test -- src/App.test.tsx src/pages/SecurityCenter.test.tsx` (in `frontend/`)

- [ ] **Step 4: Implement `LoginPage.tsx` and `SecurityCenterPage.tsx`**
  - `LoginPage.tsx`: Add Forgot Password dialog/view + `--recovery` TOTP code field when `totpEnabled` is true.
  - `SecurityCenterPage.tsx`: Add Password Recovery (Google Authenticator) card with offline `QRCode.toDataURL(otpauthURL)`, saved-codes confirmation checkbox gate, low-codes warning (`<= 2`), regenerate/disable flows, and labeled Sign-in vs Password Reset lockout rows.

- [ ] **Step 5: Run tests to verify pass**
  - Run: `npm test -- src/App.test.tsx src/pages/SecurityCenter.test.tsx`
  - Expected: PASS.

---

### Task 6: Two-Step `UpdateDialog.tsx` + Unsaved Wizard Warning & Final Full Verification

**Files:**
- Create: `frontend/src/contexts/UnsavedChangesContext.tsx`
- Modify: `frontend/src/App.tsx`
- Modify: `frontend/src/pages/ShipmentWizardPage.tsx`
- Modify: `frontend/src/pages/InvoiceWizardPage.tsx`
- Modify: `frontend/src/components/system/UpdateDialog.tsx`
- Test: `frontend/src/pages/Updates.test.tsx`

- [ ] **Step 1: Write failing tests in `frontend/src/pages/Updates.test.tsx`**
  - Clicking **Download Update** calls `downloadUpdate` ONLY (does NOT call `applyUpdate` or close dialog).
  - After download succeeds, button changes to **Install now — Import Manager will close**; clicking it calls `applyUpdate` and shows `"Creating safety backup..."` while pending.
  - When an active wizard reports unsaved changes via `UnsavedChangesContext`, `UpdateDialog` displays a warning banner about unsaved Shipment/Invoice Wizard input before install.

- [ ] **Step 2: Run test to verify failure**
  - Run: `npm test -- src/pages/Updates.test.tsx` (in `frontend/`)

- [ ] **Step 3: Implement `UnsavedChangesContext.tsx`, wire into wizards & `App.tsx`, and update `UpdateDialog.tsx`**
  - Register dirty flags cleanly on mount/unmount in `ShipmentWizardPage` (unsaved form inputs) and `InvoiceWizardPage` (unsaved lines/fields).
  - Split `UpdateDialog.tsx` into Download -> Install two-step flow with unsaved-changes banner and `"Creating safety backup..."` feedback.

- [ ] **Step 4: Run full verification suite**
  - Frontend: `npm run type-check`, `npm test`, `npm run build` (in `frontend/`).
  - Backend: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./...` (in repo root).
  - Expected: All checks and tests pass with zero warnings/errors.
