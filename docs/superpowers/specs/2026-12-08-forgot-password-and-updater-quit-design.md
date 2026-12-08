# Forgot Password (Google Authenticator TOTP) & In-App Updater Auto-Close Design

**Date:** 2026-12-08
**Status:** Approved (v2 + final edits)

## 1. Intent & Goals
1. **In-App Updater Auto-Close & Safe Lifecycle:** Fix the bug where launching an update via `ApplyUpdate` leaves the running desktop application open, preventing the NSIS installer from overwriting locked files unless closed manually. Add pre-quit busy guards, a two-step download/install UX, a pre-update safety backup with pruning, installer PID wait + standard-user relaunch support, context-aware scheduler shutdown, and single-instance protection.
2. **Forgot Password via Google Authenticator (TOTP):** Add a self-service **Forgot password?** option on the Desktop Sign-In screen that verifies identity offline using Google Authenticator (RFC 6238 TOTP) or one-time backup recovery codes, suitable for multi-PC workflows where the encrypted SQLCipher database is backed up and restored across machines.

## 2. Non-Goals
- Login-time 2FA enforcement (Google Authenticator is used only for password resets right now; sign-in remains username + password, with optional login 2FA deferred to future work).
- Remote email/SMS OTP delivery (the app is offline-first with no central auth server).
- Removing `--recovery` emergency CLI recovery mode (retained for databases where Google Authenticator has not yet been configured).

---

## 3. Part 1: In-App Updater Auto-Close & Installer Safeguards

### Root Cause
- `backend/services/updater/service.go` (`ApplyUpdate`) starts the downloaded installer and returns `nil` without quitting the app.
- `UpdateDialog.tsx` downloads and immediately invokes `ApplyUpdate` in one click, then only closes the modal (`onOpenChange(false)`).
- `main.go` lacks `SingleInstance` protection and uses `log.Fatal(err)` after `app.Run()`, bypassing `defer coord.Close()`.
- `build/windows/nsis/project.nsi` neither waits for the closing app PID nor offers a finish-page relaunch option.
- `scheduler.RunOnce()` uses `context.Background()` instead of the scheduler's cancellable `ctx`, delaying shutdown when long background jobs run.

### Design

#### A. Two-Step Frontend Flow & Unsaved Input Warning (`UpdateDialog.tsx`)
1. **Step 1 — Download:** Clicking **Download Update** calls `downloadUpdate(url, assetName)` and verifies SHA-256 without quitting or closing the dialog.
2. **Step 2 — Confirm & Install:** Once downloaded, display **Install now — Import Manager will close** along with a clear note that Import Manager will create a quick safety backup, close automatically, and launch the installer. While `applyUpdate` is executing, display `"Creating safety backup..."` progress feedback in the dialog.
3. **Unsaved Wizard Warning:** Track dirty/unsaved state from Shipment Wizard and Invoice Wizard (via a lightweight shared context/registry); if unsaved input exists, show a prominent warning banner inside `UpdateDialog` before the user clicks **Install now — Import Manager will close**.

#### B. New Busy-State APIs, Pre-Quit Guard, Safety Backup & Clean Exit
1. **New Busy-State Methods:**
   - `backup.Service`: Add `activeOps atomic.Int32` incremented/decremented around `CreateBackup`, `CreateSafetySnapshot`, `RestoreBackup`, `CheckAndRunDueSchedules`, and cloud backup uploads, and expose `IsOperationRunning() bool` (`activeOps.Load() > 0`) rather than `execMu.TryLock()`.
   - `company.Service`: Add `switching atomic.Bool` held across the entire `SwitchCompany` execution (including `switchDB`), and expose `IsSwitching() bool`.
   - `RestoreControl.IsRestoring()` already tracks active restore/maintenance barriers.
2. **Busy Operation Guard (`ApplyUpdate`):** Before starting any safety backup or launching the installer, `ApplyUpdate` invokes `canUpdateCheck func() error` checking `RestoreControl.IsRestoring()`, `Backup.IsOperationRunning()`, and `Company.IsSwitching()`. If any is active, `ApplyUpdate` refuses immediately with an actionable error **before** any pre-update backup starts.
3. **Pre-Update Safety Backup & Retention Pruning:** After the busy guard passes, `ApplyUpdate` runs a dedicated `CreatePreUpdateSnapshot` method on `backup.Service` (using prefix `pre_update_` instead of `safety_backup_`) with a generous `2 * time.Minute` timeout. If it fails, abort and surface the error. Automatically prune older `pre_update_*.imbk2` (and `.sha256` sidecars) in `backupsDir`, keeping the most recent 3 `pre_update_*` backups without ever touching `safety_backup_*` snapshots created before restores or legacy migrations.
4. **Windows `.exe` Installer Launch with `--wait-pid=<pid>`:**
   - Accept `.exe` only in `ApplyUpdate` (remove `.msi`, since releases ship the NSIS `.exe` and `msiexec` does not support `--wait-pid`).
   - Keep `cmd.exe /c start "" "<cleanPath>" --wait-pid=<pid>` on Windows so UAC elevation succeeds without Win32 error 740.
5. **Clean App Quit (`quitFunc`) & Scheduler Cancellation:**
   - After recording the `system.update_launched` audit event, `ApplyUpdate` schedules `quitFunc()` (`app.Quit()`) asynchronously (`250ms` via `time.AfterFunc` when `!skipLaunchInTest`) so the Wails IPC promise resolves cleanly to the frontend and `coord.Close()` shuts down the runtime cleanly.
   - Update `scheduler.Scheduler` so both the startup catch-up `go s.RunOnce(ctx)` (wrapped in `s.wg.Add(1)` / `defer s.wg.Done()`) and the ticker loop pass the scheduler's cancellable `ctx` into `RunOnce(ctx)`, and every per-job `context.WithTimeout` derives from `ctx` instead of `context.Background()`. That guarantees `Scheduler.Stop()` cancels and waits for any in-flight catch-up or scheduled job before closing the DB.
6. **`main.go` Lifecycle Fixes:**
   - Configure Wails `SingleInstance` (`UniqueID: "com.janayuv.import-manager-next"`) with `OnSecondInstanceLaunch` focusing/showing the existing window, preventing a second instance from opening against the same database during shutdown/relaunch.
   - Replace `log.Fatal(err)` after `app.Run()` by closing `coord.Close()` before exiting (or returning from a `run() error` helper) so `defer coord.Close()` always runs even on error.

#### C. NSIS Installer Updates (`build/windows/nsis/project.nsi`)
1. **Wait for Running App in `.onInit`:**
   - Parse `--wait-pid=<pid>` from `$CMDLINE` using `${GetParameters}` / `${GetOptions}` (`FileFunc.nsh`).
   - If a PID is provided, call `kernel32::OpenProcess(0x00100000, 0, pid)`. If `OpenProcess` returns `0`, the app has already closed—continue immediately. Otherwise poll `WaitForSingleObject(handle, 500)` up to 30 seconds and always call `CloseHandle(handle)` afterward.
   - If the process is still running after the 30-second timeout, display an `MB_RETRYCANCEL|MB_ICONEXCLAMATION` prompt asking the user to close Import Manager and click **Retry** (or **Cancel**).
2. **Finish Page Relaunch as Standard User (Non-Elevated):**
   - Because `INSTALL_SCOPE=machine` runs the installer elevated, launching the app directly from the finish page would start it under the admin account (wrong Credential Manager & `%APPDATA%` if UAC elevated to a different user). Launch via Explorer instead:
     ```nsis
     !define MUI_FINISHPAGE_RUN
     !define MUI_FINISHPAGE_RUN_TEXT "Launch ${INFO_PRODUCTNAME}"
     !define MUI_FINISHPAGE_RUN_FUNCTION LaunchAsUser
     Function LaunchAsUser
       Exec '"$WINDIR\explorer.exe" "$INSTDIR\${PRODUCT_EXECUTABLE}"'
     FunctionEnd
     ```

---

## 4. Part 2: Forgot Password with Google Authenticator (TOTP) & Recovery Codes

### Storage (Encrypted SQLCipher DB — Portable Across Multiple PCs)
Stored in `app_settings` (encrypted by SQLCipher AES-256 and included in `.imbk2` backups):
- `auth.totp_enabled`: `"true"` / `"false"`
- `auth.totp_secret`: Base32-encoded 160-bit random secret
- `auth.totp_confirmed_at`: RFC3339 timestamp
- `auth.totp_last_used_step`: integer time step string for TOTP replay protection
- `auth.totp_recovery_codes`: JSON array of `{ id, salt, hash, used, usedAt }` where `hash = SHA-256(salt + ":" + normalizedCode)` on 60-bit (`XXXX-XXXX-XXXX`, 12 Base32 chars) one-time codes (8 generated on enable/regeneration).

> **Permanent Lockout & Backup Caveats (Intentional Security Policy):**
> - Once Google Authenticator is enabled, `--recovery` also requires a valid TOTP or recovery code. Losing **both** the authenticator device **and** all unused recovery codes results in permanent inability to reset the administrator password—there is intentionally no further fallback.
> - Restoring an older `.imbk2` backup restores the TOTP secret, `totp_last_used_step`, and recovery-code `used` flags from that backup's point in time, just as it restores the password hash from that backup.

### Backend (`backend/crypto/totp.go` & `backend/services/security/`)

#### A. TOTP Helper (`backend/crypto/totp.go`)
- Pure Go RFC 6238 TOTP (HMAC-SHA1, 6 digits, 30-second period) with `±1` step skew tolerance (`90s` window) and constant-time comparison.
- Injectable clock (`now func() time.Time`) on both TOTP verification and `security.Service` for deterministic unit tests of clock skew, expiry, and replay rejection.
- `otpauth://totp/Import%20Manager:<username>?secret=<SECRET>&issuer=Import%20Manager&algorithm=SHA1&digits=6&period=30` URI builder.
- QR code rendering is handled offline in the frontend using the `qrcode` npm package (no hand-rolled QR encoder, zero external network calls).

#### B. Security Service Methods (`backend/services/security/service.go`)
1. **Concurrency Guard (`totpResetMu sync.Mutex`):** Serialize `ResetPasswordWithRecovery`, `RecoverySetAdminPassword`, `ConfirmTOTPSetup`, `RegenerateRecoveryCodes`, and `DisableTOTP` so concurrent requests cannot race on `totp_last_used_step` or one-time recovery codes.
2. **`AuthSetupStatus`:** Add `TOTPEnabled bool` (`json:"totpEnabled"`).
3. **Enrollment (`BeginTOTPSetup` & `ConfirmTOTPSetup`):**
   - `BeginTOTPSetup(currentPassword string)`:
     - Requires `PermSecurityChangePassword` session.
     - Verifies `currentPassword` against `auth.admin_password_hash` before generating a secret.
     - Stores a pending setup in memory bound to `sessionID` with a **10-minute TTL** (`expiresAt = now + 10m`).
     - Returns `{ secret, otpauthURL, expiresAt }`.
   - `ConfirmTOTPSetup(code string)`:
     - Requires `PermSecurityChangePassword` session.
     - Validates pending setup exists, belongs to the caller's `sessionID`, and has not expired (`now < expiresAt`).
     - Verifies the 6-digit `code` against the pending secret.
     - In a single transaction: saves `auth.totp_enabled="true"`, `auth.totp_secret`, `auth.totp_confirmed_at`, `auth.totp_last_used_step` (set to the matched enrollment step), and 8 hashed one-time recovery codes (`auth.totp_recovery_codes`).
     - Clears pending setup, writes audit log `TOTP_ENABLED`, and returns the 8 plaintext recovery codes once.
4. **Management:**
   - `GetTOTPStatus()`: returns `{ enabled, confirmedAt, remainingRecoveryCodes }`.
   - `RegenerateRecoveryCodes(currentPassword string)`: requires `PermSecurityChangePassword`, verifies `currentPassword`, replaces all 8 recovery codes, logs `TOTP_RECOVERY_CODES_REGENERATED`, returns new plaintext codes once.
   - `DisableTOTP(currentPassword string)`: requires `PermSecurityChangePassword`, verifies `currentPassword`, clears all TOTP keys/codes, logs `TOTP_DISABLED`.
5. **Forgot Password Reset (`ResetPasswordWithRecovery(code, newPassword string)`):**
   - Callable without an active session from the login screen; protected by `totpResetMu`.
   - **Strict Verification-First Order (prevents password-history oracle & Argon2id DoS):**
     1. Check dedicated reset lockout key `"totp_reset:" + adminUser` via `s.lockout.GetStatus`.
     2. Ensure TOTP recovery is enabled (`auth.totp_enabled == "true"`).
     3. Verify `code` against TOTP (with `totp_last_used_step` replay check) OR against unused one-time recovery codes.
        - On failure: record failure against `"totp_reset:" + adminUser` in `s.lockout`, audit `FORGOT_PASSWORD_RESET_FAILED`, and return a **generic** error (`"invalid authenticator or recovery code"` or lockout message). **Never** check password complexity or history before code verification succeeds.
     4. **Only after code verification succeeds:** run `appcrypto.ValidatePasswordComplexity(newPassword)` and `s.checkPasswordHistory(adminUser, newPassword, settings.PasswordHistoryDepth)`.
        - If complexity or history fails, return the validation error **without** consuming the one-time recovery code or advancing `totp_last_used_step`.
     5. **Atomic DB Transaction (`transactions.WithinTx`):**
        - Upsert `auth.admin_password_hash` (Argon2id)
        - Insert row into `auth_password_history`
        - If TOTP matched: upsert `auth.totp_last_used_step`
        - If recovery code matched: mark that code `used = true, usedAt = now` and upsert `auth.totp_recovery_codes`
        - Clear both `adminUser` (login lockout) and `"totp_reset:" + adminUser` (reset lockout) in `auth_lockout_state`
     6. Audit `FORGOT_PASSWORD_RESET_SUCCESS`.
6. **Emergency Recovery Mode (`RecoverySetAdminPassword(newPassword, verificationCode string)`):**
   - Protected by `totpResetMu`.
   - When `recoveryMode` is active **and** `auth.totp_enabled == "true"`, `RecoverySetAdminPassword` enforces the exact same reset lockout + TOTP/recovery-code verification + verification-first ordering + atomic transaction before resetting the admin password (preventing `--recovery` from bypassing Google Authenticator).
   - When `auth.totp_enabled != "true"`, `--recovery` continues to allow resetting the password for unconfigured databases.

#### C. Lockout Metrics & Labeling (`SecurityCenterPage.tsx` & `security/service.go`)
- Explicitly distinguish and label **Sign-in Lockout** (`<admin>`) vs **Password Reset Lockout** (`totp_reset:<admin>`) in Security Center metrics/cards, with separate clear actions so "Locked Accounts" counts and labels are accurate.

### Frontend
1. **`LoginPage.tsx`:**
   - Add a **Forgot password?** action on Desktop Sign-In.
   - If `setupStatus.totpEnabled` is `true`: show form for 6-digit Google Authenticator code (or one-time recovery code) + New Password + Confirm Password.
   - If `setupStatus.totpEnabled` is `false`: show clear instructions for `--recovery` mode and advise enabling Google Authenticator in Security Center afterward.
   - In the `--recovery` panel: if `setupStatus.totpEnabled` is `true`, include the Google Authenticator / recovery code input in the Reset Admin Password form.
2. **`SecurityCenterPage.tsx`:**
   - Add **Password Recovery (Google Authenticator)** card:
     - Prompts for current password to start setup (`BeginTOTPSetup`), renders offline QR code via `qrcode` npm package + copyable Base32 manual key, verifies 6-digit code (`ConfirmTOTPSetup`).
     - Displays the 8 one-time recovery codes with Copy/Download actions, requiring the user to tick **"I have saved my recovery codes"** before completing/dismissing setup.
     - Displays a low-codes warning whenever `remainingRecoveryCodes <= 2`.
     - Supports Regenerate Recovery Codes and Disable Authenticator (both requiring current password).
   - Update Lockout Status card to label both Sign-in Lockout and Password Reset Lockout clearly.

## 5. Verification Plan
- **Go unit tests:**
  - `backend/crypto`: TOTP generation/verification, `±1` step skew with injected clock, recovery code generation/verification.
  - `backend/services/security`: `BeginTOTPSetup` current-password enforcement, session binding & 10-minute expiry, `ConfirmTOTPSetup` replay protection, `ResetPasswordWithRecovery` verification-first ordering (wrong code + reused password returns identical generic error as wrong code alone), reset lockout throttling, atomic transaction on valid reset, clearing login lockout, and `--recovery` TOTP enforcement when TOTP is enabled.
  - `backend/services/updater`: busy guard refuses **before** any backup starts, `.msi` rejected (`.exe` only), `CreatePreUpdateSnapshot` invoked & old `pre_update_*` pruned while leaving `safety_backup_*` untouched, `--wait-pid` passed on launch, `quitFunc` called on success only.
- **Frontend tests (`vitest`):**
  - `App.test.tsx` / `LoginPage`: Forgot password flow (TOTP enabled vs disabled) and `--recovery` with TOTP enabled.
  - `SecurityCenterPage`: TOTP setup blocked from finishing until **"I have saved my recovery codes"** is ticked, low-codes warning (`<= 2`), regenerate, disable, labeled lockouts.
  - `Updates.test.tsx`: Two-step Download -> Install now flow, unsaved wizard warning, error handling.
- **Type-check, Bindings & Full Test Suites:** Regenerate Wails v3 bindings, `npm run type-check`, `npm test`, `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./...`.
