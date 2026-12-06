# Mobile App Performance, Smooth UI, In-App Updates, Safe Database Restore & Google Drive Fix — Design Specification

**Date:** 2026-12-06  
**Status:** Ready for Approval  
**Target System:** Import Manager Mobile (`mobile/`, Flutter / Dart `^3.12.2`, `sqflite`, Android), PC Companion LAN Endpoint (`backend/services/mobile_sync/`), & Release Workflow (`.github/workflows/release.yml`)

---

## 1. Intent & Why

The Flutter mobile companion app (`import_manager_mobile`, currently `1.9.5+1` in `mobile/pubspec.yaml`) has four interrelated pain points reported by the user:
1. **Sluggish startup & UI jank:** `MainNavigationShell` uses `IndexedStack` to eagerly mount all 5 screens at app launch, firing 5+ concurrent SQLite queries on startup with no query pagination, while `ImbkDecryptor.decrypt` runs 600,000-iteration PBKDF2 + AES-256-GCM decryption and large `boe_calculations` JSON parsing on the UI isolate—freezing animations and spinners.
2. **No in-app software updates like PC:** The Windows desktop app (`backend/services/updater/service.go` + `frontend/src/components/system/UpdateDialog.tsx`) checks GitHub Releases (`janayuv/import-manager-next`), verifies `SHA256SUMS.txt`, downloads the installer, and launches installation. Mobile has no update checker, no APK download/SHA-256 verifier, no `REQUEST_INSTALL_PACKAGES` Android permission/FileProvider setup, and `.github/workflows/release.yml` does not yet build or checksum an `.apk` artifact.
3. **Unsafe / incomplete database restore:** `DBHelper.replaceDatabaseWithFile` deletes the existing SQLite database before verifying that the incoming file opens cleanly or contains valid tables, lacks an automatic rollback copy if replacement fails, and does not notify already-mounted screens or `CompanyService` to refresh after restore.
4. **Google Drive Connect always fails:** `GDriveService` has unused PKCE helpers (`buildPkceAuthorizationUrl`, `exchangeAuthCodeWithPkce`), `defaultClientId` defaults to empty, and `SyncBackupScreen` has no interactive OAuth browser sign-in flow—tapping "Connect Google Drive" opens a dialog whose only action ("Test & Force Token Refresh") immediately errors out unless a raw refresh token was pasted manually. Additionally, `GDriveService.listBackups()` searches all of Drive for `name contains 'import_manager'`, missing backups stored by PC inside the `ImportManagerBackups` folder (`backend/services/google_drive/service.go`).

---

## 2. Goals, Non-Goals & Anti-Goals

### Goals
- **Fast, 60/120fps mobile UI:** Lazy-load navigation tabs, keep visited tab state alive, paginate SQLite list queries cleanly, isolate heavy crypto/JSON work off the UI thread, and add smooth transitions and `RepaintBoundary` isolation.
- **PC-parity GitHub in-app updater for Android:** Check `janayuv/import-manager-next` GitHub Releases, display release notes and `.apk` size, download with progress, verify SHA-256 against `SHA256SUMS.txt`, and trigger Android's native APK installer. Build & checksum the release `.apk` in `.github/workflows/release.yml`.
- **Atomic, validated database restore with rollback & auto-refresh:** Validate incoming `.db`/decrypted `.imbk2`/`.imbk1` SQLite files *before* replacing the active DB, retain a temporary rollback backup until verification succeeds, offer backup file selection on Google Drive, and broadcast a database-change event so all mounted screens and `CompanyService` refresh immediately.
- **Working one-flow Google Drive Connect:** Implement browser-based Google OAuth2 + PKCE loopback (`127.0.0.1`) on mobile matching PC's Desktop/Installed OAuth pattern, resolve `ImportManagerBackups` folder backups accurately, fetch and display the connected Google email, and optionally support importing Drive OAuth credentials from PC over LAN Sync.

### Non-Goals
- Rewriting the mobile app as an offline-write/bidirectional sync client (mobile remains a read/viewer + multi-company restore companion).
- Implementing iOS IPA self-updating (App Store / TestFlight rules disallow arbitrary IPA sideloading; updater targets Android APK and gracefully opens the GitHub Release page on non-Android platforms).
- Reconfiguring release keystore signing infrastructure beyond keeping `.github/workflows/release.yml` buildable with existing Gradle release config (or optional CI keystore secrets if later provided).

### Anti-Goals (Failure Modes to Prevent)
- **Never wipe the user's active SQLite database** when a corrupted, wrong-passphrase, or non-Import-Manager file is selected for restore.
- **Never install an unverified APK** without matching SHA-256 against the release's `SHA256SUMS.txt` (same security invariant as PC's `backend/services/updater/service.go`), and never allow download URLs outside `https://github.com/janayuv/import-manager-next/releases/download/...` (and its HTTPS `*.githubusercontent.com` CDN redirects).
- **Never embed private OAuth `client_secret` or refresh tokens** in source code or APK binaries.

---

## 3. Constraints

- **Target platform & stack:** Flutter `3.50.1` / Dart SDK `^3.12.2` (`3.14.0` installed), `sqflite` (`sqflite_common_ffi` in unit tests), Android Gradle (`com.importmanager.app.import_manager_mobile`, `minSdk = flutter.minSdkVersion`, `targetSdk = flutter.targetSdkVersion`).
- **Existing backup format compatibility:** Must decrypt PC's `IMBK2` (600,000 PBKDF2-HMAC-SHA256 iterations + AES-256-GCM) and `IMBK1` (100,000 iterations) formats as well as plaintext SQLite databases.
- **Existing tests must stay green:** All tests in `mobile/test/` (`company_test.dart`, `crypto_test.dart`, `db_optimization_test.dart`, `gdrive_service_test.dart`, `mobile_sync_service_test.dart`, `widget_test.dart`) must continue passing, including backwards-compatible method signatures on `DBHelper`.
- **Android security & permissions:** Android 8+ requires `android.permission.REQUEST_INSTALL_PACKAGES` and a `FileProvider` `content://` URI to launch APK installation from app storage.

---

## 4. Approaches Considered (Google Drive Connect)

1. **Approach 1 (Selected): Browser OAuth2 + PKCE Loopback on Phone + `ImportManagerBackups` Folder Fix**
   - *How:* Start an ephemeral `HttpServer.bind(InternetAddress.loopbackIPv4, 0)` callback listener on the device, launch Chrome/system browser via `url_launcher` to Google's OAuth2 endpoint (with PKCE `S256` and optional Client Secret for Desktop OAuth clients), capture the authorization code automatically, exchange it for tokens, fetch user email via `userinfo`, and list `.imbk2`/`.imbk1`/`.db` files inside `ImportManagerBackups`.
   - *Trade-off:* Requires entering a Google OAuth Client ID once (or setting `GDRIVE_CLIENT_ID` at build time, or importing via LAN Sync from PC), in exchange for zero SHA-1 keystore fragility across debug/CI builds and full compatibility with PC's Desktop OAuth client.
2. **Approach 2 (Rejected): Native Android Google Sign-In (`google_sign_in`)**
   - *Trade-off:* Breaks with `ApiException: 10` whenever debug vs release SHA-1 fingerprints diverge, and `build.gradle.kts` currently signs release builds with debug keys.
3. **Approach 3 (Rejected): Proxy Drive Backups Through PC Only**
   - *Trade-off:* Fails whenever the user is away from their PC/LAN.

---

## 5. Detailed Design

### 5.1 Fast & Smooth UI (`mobile/lib/`)

1. **Lazy Tab Mounting & Smart Reloading (`main_navigation_shell.dart` + screens)**
   - Track `_visitedTabs = <int>{0}` in `MainNavigationShell`. Build tab `i` only once `i` is visited (render `const SizedBox.shrink()` placeholders for unvisited indices inside `IndexedStack`), eliminating 4 unnecessary SQLite queries at cold start.
   - Add subtle, fast visual feedback on tab switch (e.g., short `AnimatedOpacity` / `AnimatedSwitcher` 150ms curve, optional `HapticFeedback.selectionClick()`).
   - Expose `ValueNotifier<int> dataVersion` on `DBHelper.instance`, incremented whenever `replaceDatabaseWithFile`, `switchDatabase`, or `createFreshCompanyDatabase` completes.
   - In each of the 5 data screens (`UpcomingShipmentsScreen`, `EtdEtaTrackerScreen`, `PartsDutyScreen`, `InvoiceSearchScreen`, `LdcReportScreen`), listen to `DBHelper.instance.dataVersion` (replacing duplicate ad-hoc reload triggers) and track `_loadedVersion`: only trigger a reload when the screen is active (`TickerMode.of(context)` / visibility) or mark `_dirty = true` to refresh cleanly when next shown.

2. **Off-Main-Thread Crypto & JSON Computation (`imbk_decryptor.dart`, `db_helper.dart`)**
   - Move `ImbkDecryptor.decrypt(Uint8List payload, String passphrase)` core PBKDF2 + AES-GCM execution into `Isolate.run(...)` so 600,000 PBKDF2 iterations never block the UI thread or stutter `CircularProgressIndicator`. Keep the public `Future<Uint8List> decrypt(...)` signature unchanged.
   - In `DBHelper._calculateLdcRowsFromBoe`, offload JSON decoding and per-item landed cost calculations to `Isolate.run(...)` when `boeRows.length > 15` (sending raw `List<Map<String, Object?>>` primitives across the isolate boundary).

3. **Paginated SQLite Queries, Indexes & List Rendering (`db_helper.dart` + screens)**
   - Add two additional indexes in `DBHelper._ensureIndexes`:
     - `idx_mob_shipments_eta ON shipments(deleted_at, eta)`
     - `idx_mob_boe_calc_deleted ON boe_calculations(deleted_at)`
   - Add optional `int? limit` and `int offset = 0` parameters to `getUpcomingShipments`, `getShipmentsWithEtdEta`, `getItemsParts`, and `searchInvoices` (defaulting to `null` so existing callers/tests remain 100% compatible), plus lightweight summary/count helpers (e.g., `getUpcomingShipmentCounts`) so KPI cards show accurate totals even while lists load pages of 50 rows on scroll (`ScrollController` near-bottom threshold).
   - Wrap list item cards in `RepaintBoundary` and set `cacheExtent: 600` on `ListView.builder`s for smoother scrolling on 120Hz displays.
   - Remove redundant `app.go` / `main.dart` startup blocking: `CompanyService.instance.init()` runs once and triggers `DBHelper.instance.database` cleanly without double-opening.

---

### 5.2 Google Drive Connect Fix (`gdrive_service.dart`, `sync_backup_screen.dart`, `pubspec.yaml`)

1. **Dependencies:** Add `url_launcher` (to open system browser for Google OAuth consent) to `mobile/pubspec.yaml`.
2. **Interactive Loopback + PKCE OAuth Flow (`GDriveService.signInWithBrowser`):**
   - Bind an ephemeral local TCP listener on `127.0.0.1` (`HttpServer.bind(InternetAddress.loopbackIPv4, 0)`), giving redirect URI `http://127.0.0.1:<port>/callback`.
   - Generate a random `state` nonce and PKCE `codeVerifier` (`generateCodeVerifier()`).
   - Build the Google OAuth2 authorization URL with:
     - `client_id` (supplied by user or `GDRIVE_CLIENT_ID` build define)
     - `redirect_uri`
     - `response_type=code`
     - `scope=https://www.googleapis.com/auth/drive.readonly https://www.googleapis.com/auth/userinfo.email`
     - `code_challenge` (`S256`), `code_challenge_method=S256`
     - `access_type=offline`, `prompt=consent`
     - `state`
   - Open the URL externally via `launchUrl(authUri, mode: LaunchMode.externalApplication)`.
   - Await the single `/callback` HTTP request (with a 2-minute timeout and a clean `cancelSignIn()` handle if the user closes/cancels):
     - Validate `state` matches; respond with a clean HTML confirmation page ("Connected to Import Tracker — you may close this tab and return to the app").
     - Exchange `code` + `code_verifier` (and `client_secret` if the user configured a Desktop/Installed OAuth Client that requires it) at `https://oauth2.googleapis.com/token`.
     - Persist `accessToken`, `refreshToken`, `expiryMs`, `clientId`, and optional `clientSecret` in `SharedPreferences`.
     - Fetch the user's email from `https://www.googleapis.com/oauth2/v2/userinfo` (`email` field) and persist `_accountEmail`.
3. **Fix Backup Discovery (`GDriveService.listBackups`):**
   - Step 1: Query Drive for the folder named `ImportManagerBackups` (`mimeType = 'application/vnd.google-apps.folder' and name = 'ImportManagerBackups' and trashed = false`).
   - Step 2: If found, list files inside `'${folderId}' in parents and trashed = false` (ordered by `modifiedTime desc`, `pageSize=30`) matching `.imbk2`, `.imbk1`, `.imbk`, `.db`, or `.sqlite`.
   - Step 3 (Fallback): If `ImportManagerBackups` does not exist or yields zero files, fall back to searching Drive for `(name contains 'import_manager' or name contains '.imbk2' or name contains '.imbk1') and mimeType != 'application/vnd.google-apps.folder' and trashed = false`.
   - Remove stale hardcoded project ID error text (`project 874914396315`) and surface actionable Google API error messages (e.g., `invalid_client`, `access_denied`, `invalid_grant`, `API not enabled`).
4. **Drive UI Improvements & LAN Client Config Import (`sync_backup_screen.dart`, `mobile_sync_service.dart`, `backend/services/mobile_sync/service.go`):**
   - Replace the confusing "Test & Force Token Refresh" primary action in the Google Drive settings tab with a clear **Sign in with Google** button plus **OAuth Client ID** and **OAuth Client Secret** inputs (Desktop OAuth client credentials required by Google's `127.0.0.1` loopback token exchange; helper text explains it uses the same Desktop Client ID & Secret as PC).
   - Add an authenticated **Copy Drive Config from PC (Wi-Fi)** button when LAN Sync is connected:
     - Backend (`backend/services/mobile_sync/service.go`): add authenticated `GET /api/mobile/gdrive/client-config` (requiring valid mobile session token) that reads the PC's saved Google Drive `clientId` and `clientSecret` from Windows Credential Manager (`crypto.GoogleDriveOAuthClientAccount`) and returns `{ "clientId": "...", "clientSecret": "..." }`. (Deliberately does *not* transmit PC's refresh token over plain LAN HTTP; the user completes Google Sign-In directly on the phone.)
     - Mobile (`MobileSyncService.fetchDriveClientConfig()`): populates the Drive Client ID & Client Secret fields on the phone in one tap so the user can immediately tap **Sign in with Google**.
   - Keep **Disconnect / Clear Credentials** and **Verify Connection** actions.
   - When connected, tapping **Sync from Google Drive** offers both **Quick Sync Latest** and **Choose Backup from Drive** (modal bottom sheet listing `DriveBackupFile` name, size, and timestamp).

---

### 5.3 Safe Database Restore (`db_helper.dart`, `sync_service.dart`, `company_service.dart`, `sync_backup_screen.dart`)

1. **Pre-Swap Validation & Rollback (`DBHelper.replaceDatabaseWithFile`):**
   - Before touching the active database file:
     1. Open `newDbFilePath` in a staging `openDatabase(newDbFilePath, readOnly: true)` check.
     2. Run `PRAGMA quick_check;` (verify `ok`) and verify required core tables (`shipments`, `suppliers`, `items`, `invoices`) exist in `sqlite_master`. Close the staging connection cleanly.
   - Close `_database`, back up the current `<activeDbFileName>` (and `-wal`/`-shm` if present, or checkpoint first via `PRAGMA wal_checkpoint(TRUNCATE);`) to `<activeDbFileName>.rollback`.
   - Copy `newDbFilePath` to `targetPath`, open `_database`, and run `_ensureSchema(_database!)`.
   - If opening or schema verification fails: restore `<activeDbFileName>.rollback` back to `targetPath`, reopen `_database`, delete temporary rollback, and rethrow a clear error. On success, delete `.rollback`.
   - Increment `DBHelper.instance.dataVersion` so all mounted screens reload immediately.
2. **Company Profile Re-sync After Restore (`SyncService` / `CompanyService`):**
   - After `restoreFromBytes` succeeds, call `await CompanyService.instance.syncFromActiveDatabase()` (new method on `CompanyService`) so any `company_profile` metadata inside the restored PC backup updates the active company badge/name and notifies listeners.
3. **Clear Progress Feedback (`SyncBackupScreen`):**
   - Show explicit step feedback during restore ("Downloading backup...", "Decrypting IMBK2...", "Validating & applying database...") without blocking the UI thread.

---

### 5.4 In-App Update Option Like PC (`update_service.dart`, `update_dialog.dart`, Android manifest/provider, `.github/workflows/release.yml`)

1. **Dependencies & Android Config:**
   - Add `package_info_plus` (to read installed `version` + `buildNumber` at runtime) to `mobile/pubspec.yaml`.
   - Add `<uses-permission android:name="android.permission.REQUEST_INSTALL_PACKAGES"/>` in `mobile/android/app/src/main/AndroidManifest.xml`.
   - Configure Android `FileProvider` in `AndroidManifest.xml` + `mobile/android/app/src/main/res/xml/file_paths.xml` and a lightweight `MethodChannel` (`com.importmanager.app/updater`) in `MainActivity.kt` to:
     - Check `packageManager.canRequestPackageInstalls()` (Android 8+) and open `Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES` if needed, or
     - Launch `ACTION_VIEW` with `FileProvider.getUriForFile(...)` (`application/vnd.android.package-archive`, `FLAG_GRANT_READ_URI_PERMISSION | FLAG_ACTIVITY_NEW_TASK`) to start the system APK installer.
2. **Update Service (`mobile/lib/services/app_update_service.dart`):**
   - Mirrors PC's `backend/services/updater/service.go`:
     - Queries `https://api.github.com/repos/janayuv/import-manager-next/releases/latest` (accepting `application/vnd.github.v3+json`, 15s timeout).
     - Compares `tag_name` (stripped of leading `v`/`V`) against installed app version via semantic version comparison (`compareSemver`).
     - Selects the `.apk` asset (preferring `import-manager-mobile*.apk` or any `.apk`) and `SHA256SUMS.txt` asset from the release.
     - Validates download URLs against `https://github.com/janayuv/import-manager-next/releases/download/<tag>/<asset>` (and allows HTTP redirects only to `github.com` / `*.githubusercontent.com` without forwarding auth headers).
     - Streams APK download to temporary app cache/files (`updates/<assetName>.download`), reporting byte progress (`0.0..1.0`) to the UI, computes SHA-256 via `package:cryptography` (`Sha256`), verifies it matches the entry in `SHA256SUMS.txt`, and atomically renames to `updates/<assetName>`.
     - Persists "last checked" timestamp / latest check metadata if helpful.
3. **Update UI (`mobile/lib/ui/widgets/app_update_dialog.dart` + entry points):**
   - Mirrors PC's `UpdateDialog.tsx`: shows Installed Version vs Latest on GitHub, release notes, APK size, download progress bar, **Check Again**, **GitHub Release** external link, **Download & Install**, and clear guidance if Android asks to "Allow from this source".
   - Accessible from:
     - An **App Updates** card/button in `SyncBackupScreen` (showing current version `vX.Y.Z` and badge if an update is found), AND
     - An update icon button (with subtle dot indicator when an update is available) in `MainNavigationShell` / top app bars or a non-intrusive startup check (once per session, silent on offline/rate-limit errors).
4. **Unified Versioning, APK Signing & CI Release Pipeline (`mobile/pubspec.yaml`, `mobile/android/app/build.gradle.kts`, `.github/workflows/release.yml`):**
   - **Unified versioning (`v*.*.*`):** Align `mobile/pubspec.yaml` version with desktop's `2.10.x` line (e.g. `2.10.14+1`), and in `.github/workflows/release.yml` derive `--build-name` from the pushed git tag (`${GITHUB_REF_NAME#v}`, or fallback to `pubspec.yaml` version on `workflow_dispatch`) and `--build-number=${{ github.run_number }}` so the installed APK's version matches `/releases/latest`.
   - **Consistent APK signing:** Configure `mobile/android/app/build.gradle.kts` `signingConfigs.create("release")` to read keystore path/passwords/alias from environment variables (`ANDROID_KEYSTORE_PATH`, `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`, `ANDROID_KEY_PASSWORD`) when present, falling back to `debug` signing only when those env vars are absent (local dev). In `.github/workflows/release.yml`, decode `ANDROID_KEYSTORE_BASE64` (mirroring `WINDOWS_SIGN_CERT_BASE64`) when configured so CI builds use a stable release signing certificate across updates.
   - **CI APK build & checksum:** Add Flutter setup (`subosito/flutter-action@v2`), run `flutter test` in `mobile/`, run `flutter build apk --release`, copy the APK to `bin/import-manager-mobile.apk`, and include `bin\*.apk` in the `Generate Checksums` PowerShell loop so `bin\SHA256SUMS.txt` includes the APK's SHA-256 alongside `.exe` and `.zip`.

---

## 6. What's Left to the Builder

- Exact widget styling/spacing details within `AppTheme` / `AppDesignSystem` tokens (`AppColors`, `AppSpacing`, `AppSemanticColors`).
- Exact helper method names for `SyncBackupScreen` sub-widgets and `MainActivity.kt` `MethodChannel` error codes.
- Choice of keeping `defaultClientId` configurable via `--dart-define=GDRIVE_CLIENT_ID=...` in CI if the repo owner later sets a repository variable.

---

## 7. Verification Plan

1. **Flutter unit & widget tests (`cd mobile; flutter test`):**
   - `crypto_test.dart`: verify isolate-offloaded `ImbkDecryptor.decrypt` passes IMBK2/IMBK1 decryption and wrong-passphrase rejection.
   - `db_optimization_test.dart` + new DB tests: verify pagination (`limit`/`offset`), new indexes, and `replaceDatabaseWithFile` pre-validation + automatic rollback when given a corrupt/invalid file + `dataVersion` increment.
   - `gdrive_service_test.dart`: verify PKCE loopback URL/state validation, token exchange & refresh (with and without `client_secret`), and `ImportManagerBackups` folder-first query + fallback parsing using mocked `http.Client`.
   - New `app_update_service_test.dart`: verify semver comparison, GitHub release asset selection (`.apk` + `SHA256SUMS.txt`), untrusted URL rejection, SHA-256 verification pass/fail.
   - `widget_test.dart`: verify lazy tab mounting in `MainNavigationShell` (unvisited tabs do not fire DB queries on boot) and `AppUpdateDialog` states.
2. **Go backend tests (`go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/mobile_sync/...`):**
   - Verify authenticated `GET /api/mobile/gdrive/client-config` returns saved client config and rejects unauthenticated requests.
3. **Android build check:** `cd mobile; flutter build apk --debug` (or `--release` if SDK/NDK present) and `flutter analyze`.
4. **Workflow YAML syntax check:** Validate `.github/workflows/release.yml` changes.
