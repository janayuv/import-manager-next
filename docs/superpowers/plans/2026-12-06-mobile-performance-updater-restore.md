# Mobile Performance, In-App Updater, Safe Restore & Google Drive Fix Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make the Flutter mobile app fast and smooth, fix Google Drive Connect with browser OAuth2 + PKCE loopback and `ImportManagerBackups` folder discovery (plus optional LAN client-config copy from PC), harden SQLite database restore with pre-swap validation and rollback, and add a PC-parity GitHub Releases in-app updater with CI APK builds and checksums.

**Architecture:** Heavy decryption (`ImbkDecryptor`) and large LDC JSON calculations move off the UI thread via `Isolate.run`, `MainNavigationShell` lazy-mounts tabs and subscribes screens to `DBHelper.dataVersion`, and `DBHelper.replaceDatabaseWithFile` validates incoming SQLite databases before swapping with `.rollback` recovery. `GDriveService` adds an ephemeral `127.0.0.1` loopback OAuth2 + PKCE sign-in flow paired with an authenticated PC `/api/mobile/gdrive/client-config` helper, while `AppUpdateService` mirrors `backend/services/updater/service.go` for GitHub Release checks, SHA-256 verification, and Android `FileProvider` APK installation.

**Tech Stack:** Flutter `3.50.1` / Dart `^3.12.2`, `sqflite` (`sqflite_common_ffi` for tests), `cryptography`, `http`, `url_launcher`, `package_info_plus`, Android Kotlin `MethodChannel` + `FileProvider`, Go `1.26`, GitHub Actions (`.github/workflows/release.yml`).

**Spec:** [2026-12-06-mobile-performance-updater-restore-design.md](file:///d:/Import%20System/docs/superpowers/specs/2026-12-06-mobile-performance-updater-restore-design.md)

## Global Constraints

- Target Dart SDK `^3.12.2`, `sqflite` SQLite, Android `applicationId = "com.importmanager.app.import_manager_mobile"`.
- Maintain 100% compatibility with `IMBK2` (600,000 PBKDF2-HMAC-SHA256 iterations + AES-256-GCM), `IMBK1` (100,000 iterations), and plaintext SQLite backup files.
- Never wipe the active SQLite database if an incoming restore file fails integrity (`PRAGMA quick_check`) or missing-table checks.
- Never embed private OAuth `client_secret` or refresh tokens in source code or APKs; never transmit PC refresh tokens over LAN HTTP.
- Never download or install an APK outside `https://github.com/janayuv/import-manager-next/releases/download/...` (and HTTPS `*.githubusercontent.com` CDN redirects) or without matching SHA-256 against `SHA256SUMS.txt`.
- Preserve backwards-compatible signatures on existing `DBHelper` query methods (use optional named parameters `int? limit`, `int offset = 0`).

## Review Focus

- **Corrupt / non-Import-Manager restore file:** `DBHelper.replaceDatabaseWithFile` validates `PRAGMA quick_check` and core tables (`shipments`, `suppliers`, `items`, `invoices`) before touching the active DB and restores `.rollback` if schema init fails (pinned in Task 2).
- **OAuth loopback cancellation, state mismatch & Drive 403/invalid_grant:** `GDriveService.signInWithBrowser` checks `state`, closes the ephemeral `127.0.0.1` HTTP server cleanly on timeout/cancel, and formats actionable Drive errors (pinned in Task 6).
- **Untrusted APK URL or SHA-256 mismatch:** `AppUpdateService` rejects non-repo GitHub URLs, rejects non-HTTPS/unexpected redirect hosts, deletes `.download` temp files on checksum mismatch, and refuses install (pinned in Task 7).
- **Semver comparison with `v` prefix and `+buildNumber`:** `AppUpdateService.compareSemver` strips `v`/`V`, `+build`, and `-prerelease` cleanly so `2.10.14+1` vs `v2.10.14` never triggers a false update loop (pinned in Task 7).
- **Stale hidden/unvisited tabs after restore & off-thread restore UI:** `DBHelper.dataVersion` marks hidden tabs dirty to reload when shown and updates active tab immediately, while `ImbkDecryptor.decrypt` runs inside `Isolate.run` (pinned in Tasks 2 & 4).

---

### Task 1: Dependencies, Unified Version & Android Updater Native Wiring

**Files:**
- Modify: `mobile/pubspec.yaml:19-46`
- Modify: `mobile/android/app/src/main/AndroidManifest.xml:1-49`
- Create: `mobile/android/app/src/main/res/xml/file_paths.xml`
- Modify: `mobile/android/app/src/main/kotlin/com/importmanager/app/import_manager_mobile/MainActivity.kt`
- Modify: `mobile/android/app/build.gradle.kts:28-40`

**Interfaces:**
- Produces:
  - `pubspec.yaml` dependencies `url_launcher` and `package_info_plus`, version `2.10.14+1`
  - Android `MethodChannel('com.importmanager.app/updater')` supporting `canRequestPackageInstalls() -> bool`, `openUnknownAppSourcesSettings() -> bool`, `installApk({'path': String}) -> bool`
  - Gradle release `signingConfigs` reading `ANDROID_KEYSTORE_PATH`, `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`, `ANDROID_KEY_PASSWORD` with debug fallback

- [ ] **Step 1: Update `mobile/pubspec.yaml` version and add packages**
  - Bump `version: 1.9.5+1` to `version: 2.10.14+1`.
  - Add `url_launcher: ^6.3.1` and `package_info_plus: ^8.3.0` under `dependencies:`.
  - Run `cd mobile; flutter pub get` and verify exit code `0`.

- [ ] **Step 2: Configure `REQUEST_INSTALL_PACKAGES` and `FileProvider` on Android**
  - Add `<uses-permission android:name="android.permission.REQUEST_INSTALL_PACKAGES"/>` and `<queries>` intent for `https` URLs (`ACTION_VIEW` with `https` scheme for `url_launcher`) in `mobile/android/app/src/main/AndroidManifest.xml`.
  - Add `<provider android:name="androidx.core.content.FileProvider" android:authorities="${applicationId}.fileprovider" android:exported="false" android:grantUriPermissions="true">` referencing `@xml/file_paths`.
  - Create `mobile/android/app/src/main/res/xml/file_paths.xml` exposing `<files-path name="updates" path="updates/"/>` and `<cache-path name="cache_updates" path="updates/"/>`.

- [ ] **Step 3: Implement `MethodChannel('com.importmanager.app/updater')` in `MainActivity.kt`**
  - Override `configureFlutterEngine` in `mobile/android/app/src/main/kotlin/com/importmanager/app/import_manager_mobile/MainActivity.kt`.
  - Handle `canRequestPackageInstalls` (`Build.VERSION.SDK_INT < Build.VERSION_CODES.O || packageManager.canRequestPackageInstalls()`), `openUnknownAppSourcesSettings` (`Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES` with `package:$packageName`), and `installApk` (resolve `File(path)` -> `FileProvider.getUriForFile(..., "$packageName.fileprovider", file)` -> `Intent(Intent.ACTION_VIEW)` with `application/vnd.android.package-archive`, `FLAG_GRANT_READ_URI_PERMISSION`, `FLAG_ACTIVITY_NEW_TASK`).

- [ ] **Step 4: Wire optional release keystore signing in `mobile/android/app/build.gradle.kts`**
  - Read `System.getenv("ANDROID_KEYSTORE_PATH")`, `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`, `ANDROID_KEY_PASSWORD`.
  - When all four are non-empty and the keystore file exists, configure `signingConfigs.create("release")` and assign it to `buildTypes.release.signingConfig`; otherwise keep `signingConfigs.getByName("debug")` fallback for local dev.

- [ ] **Step 5: Verify Android build compiles and existing tests pass**
  - Run: `cd mobile; flutter analyze; flutter test`
  - Expected: `No issues found!` and all existing tests PASS.

- [ ] **Step 6: Commit**
  - `git add mobile/pubspec.yaml mobile/pubspec.lock mobile/android/`
  - `git commit -m "chore(mobile): add updater dependencies, FileProvider channel, and release keystore config"`

---

### Task 2: Off-Thread Crypto & Safe Atomic Database Restore with Rollback + `dataVersion`

**Files:**
- Modify: `mobile/lib/crypto/imbk_decryptor.dart:26-80`
- Modify: `mobile/lib/database/db_helper.dart:15-45,1040-1076`
- Modify: `mobile/lib/services/company_service.dart:69-93`
- Modify: `mobile/lib/services/sync_service.dart:135-186`
- Test: `mobile/test/crypto_test.dart`, `mobile/test/db_optimization_test.dart`

**Interfaces:**
- Consumes: `CompanyService`, `DBHelper`
- Produces:
  - `ImbkDecryptor.decrypt(Uint8List payload, String passphrase)` executed via `Isolate.run`
  - `ValueNotifier<int> DBHelper.dataVersion` (incremented on `replaceDatabaseWithFile`, `switchDatabase`, `createFreshCompanyDatabase`)
  - `Future<void> DBHelper.validateDatabaseFile(String filePath)`
  - `Future<void> CompanyService.syncFromActiveDatabase()`

- [ ] **Step 1: Write failing tests for corrupt-DB restore preservation & `dataVersion` increment**
  - In `mobile/test/db_optimization_test.dart`, add tests:
    1. `replaceDatabaseWithFile rejects corrupt file and preserves existing active database`: write invalid bytes (and a second test with an empty SQLite DB missing `shipments`/`items` tables) to temp files, verify `DBHelper.instance.replaceDatabaseWithFile(badPath)` throws an `Exception`, verify `DBHelper.instance.getRecordCounts()` still returns intact records and `.rollback` temp file does not linger.
    2. `replaceDatabaseWithFile increments dataVersion on valid SQLite swap`: snapshot a valid DB to temp file, record `before = DBHelper.instance.dataVersion.value`, call `replaceDatabaseWithFile(validCopyPath)`, expect `DBHelper.instance.dataVersion.value, equals(before + 1)`.

- [ ] **Step 2: Run test to verify it fails**
  - Run: `cd mobile; flutter test test/db_optimization_test.dart`
  - Expected: FAIL (`dataVersion` undefined / corrupt DB replaces or fails without validation).

- [ ] **Step 3: Offload `ImbkDecryptor.decrypt` onto `Isolate.run`**
  - In `mobile/lib/crypto/imbk_decryptor.dart`, extract the PBKDF2 + AES-256-GCM decryption into a top-level/static `_decryptInIsolate(_DecryptArgs args)` helper invoked via `Isolate.run(() => _decryptInIsolate(...))`. Keep `ImbkDecryptor.decrypt(Uint8List payload, String passphrase)` signature and exception messages identical.

- [ ] **Step 4: Implement `dataVersion`, `validateDatabaseFile`, and rollback-safe `replaceDatabaseWithFile` in `DBHelper`**
  - Add `final ValueNotifier<int> dataVersion = ValueNotifier<int>(0);` to `DBHelper`.
  - Implement `Future<void> validateDatabaseFile(String filePath)`: open `filePath` read-only, run `PRAGMA quick_check;` (require `'ok'`), and verify `sqlite_master` contains `shipments`, `suppliers`, `items`, and `invoices`, then close in `finally`.
  - In `replaceDatabaseWithFile(String newDbFilePath)`:
    1. Call `await validateDatabaseFile(newDbFilePath)` *before* closing `_database`.
    2. Checkpoint/close `_database`, back up `targetPath` (if present) to `$targetPath.rollback`.
    3. Copy `newDbFilePath` to `targetPath`, open `_database` with `_onConfigure` PRAGMAs + WAL, and run `_ensureSchema(_database!)`.
    4. In `catch`: restore `$targetPath.rollback` over `targetPath`, reopen `_database`, delete `.rollback`, and `rethrow`.
    5. On success, delete `$targetPath.rollback` and increment `dataVersion.value++`.
  - Also increment `dataVersion.value++` in `switchDatabase` (when DB actually changed).

- [ ] **Step 5: Add `CompanyService.syncFromActiveDatabase()` and call it from `SyncService.restoreFromBytes`**
  - Extract the `company_profile` read/merge block in `CompanyService.init()` into `Future<void> syncFromActiveDatabase()` (updates `_activeCompany`, persists updated metadata to `_companies` registry if matching ID, calls `notifyListeners()`).
  - Call `await CompanyService.instance.syncFromActiveDatabase();` at the end of `SyncService.restoreFromBytes(...)`.

- [ ] **Step 6: Run tests to verify they pass**
  - Run: `cd mobile; flutter test test/crypto_test.dart test/db_optimization_test.dart test/company_test.dart`
  - Expected: All tests PASS.

- [ ] **Step 7: Commit**
  - `git add mobile/lib/crypto/imbk_decryptor.dart mobile/lib/database/db_helper.dart mobile/lib/services/company_service.dart mobile/lib/services/sync_service.dart mobile/test/`
  - `git commit -m "feat(mobile): offload IMBK decryption to isolate and harden database restore with validation & rollback"`

---

### Task 3: Paginated Queries, DB Indexes & Off-Thread LDC Calculation

**Files:**
- Modify: `mobile/lib/database/db_helper.dart:196-221,635-1020`
- Test: `mobile/test/db_optimization_test.dart`

**Interfaces:**
- Produces:
  - New indexes `idx_mob_shipments_eta`, `idx_mob_boe_calc_deleted`
  - Optional `int? limit, int offset = 0` parameters on `getUpcomingShipments`, `getShipmentsWithEtdEta`, `getItemsParts`, `searchInvoices`
  - `Future<Map<String, int>> getUpcomingShipmentCounts({String? search, String? statusFilter})`
  - Isolate-offloaded LDC calculation helper `_computeLdcRowsIsolate` in `db_helper.dart`

- [ ] **Step 1: Write failing tests for pagination, new indexes, and `getUpcomingShipmentCounts`**
  - In `mobile/test/db_optimization_test.dart`, add test cases verifying:
    1. `idx_mob_shipments_eta` and `idx_mob_boe_calc_deleted` exist in `sqlite_master`.
    2. `getUpcomingShipments(limit: 2, offset: 0)` and `getUpcomingShipments(limit: 2, offset: 2)` return disjoint slices while `getUpcomingShipmentCounts()` returns total/in-transit/customs counts matching full result.
    3. `getItemsParts(limit: 2, offset: 1)` and `searchInvoices(limit: 2, offset: 0)` respect `limit` and `offset`.

- [ ] **Step 2: Run test to verify it fails**
  - Run: `cd mobile; flutter test test/db_optimization_test.dart`
  - Expected: FAIL (`limit` / `offset` named parameters or `getUpcomingShipmentCounts` not defined).

- [ ] **Step 3: Add indexes, optional pagination params, counts helper, and `Isolate.run` LDC computation in `DBHelper`**
  - Add `idx_mob_shipments_eta` and `idx_mob_boe_calc_deleted` in `_ensureIndexes`.
  - Add optional `int? limit, int offset = 0` to `getUpcomingShipments`, `getShipmentsWithEtdEta` (apply `LIMIT`/`OFFSET` in SQL when `rangeFilter` is `'all'` or null, or slice after range computation when filtered), `getItemsParts`, and `searchInvoices`.
  - Add `getUpcomingShipmentCounts` returning `{'total': ..., 'inTransit': ..., 'customs': ...}` via SQL `SUM(CASE WHEN ...)`.
  - In `_calculateLdcRowsFromBoe`, convert `boeRows` into plain `List<Map<String, Object?>>` and run the JSON parsing loop inside `Isolate.run` when `boeRows.length > 15`.

- [ ] **Step 4: Run tests to verify they pass**
  - Run: `cd mobile; flutter test test/db_optimization_test.dart`
  - Expected: PASS.

- [ ] **Step 5: Commit**
  - `git add mobile/lib/database/db_helper.dart mobile/test/db_optimization_test.dart`
  - `git commit -m "perf(mobile): add SQL pagination, indexes, summary counts, and isolate LDC parsing"`

---

### Task 4: Fast, Smooth UI — Lazy Tab Shell, Scroll Pagination, `RepaintBoundary` & Auto-Refresh on Restore

**Files:**
- Modify: `mobile/lib/constants/app_theme.dart:99-302`
- Modify: `mobile/lib/ui/screens/main_navigation_shell.dart:1-140`
- Modify: `mobile/lib/ui/screens/upcoming_shipments_screen.dart`
- Modify: `mobile/lib/ui/screens/etd_eta_tracker_screen.dart`
- Modify: `mobile/lib/ui/screens/parts_duty_screen.dart`
- Modify: `mobile/lib/ui/screens/invoice_search_screen.dart`
- Modify: `mobile/lib/ui/screens/ldc_report_screen.dart`
- Test: `mobile/test/widget_test.dart`

**Interfaces:**
- Consumes: `DBHelper.instance.dataVersion`, paginated `DBHelper` queries & `getUpcomingShipmentCounts`
- Produces: Lazy-mounted `MainNavigationShell` with smooth page transitions & auto-reloading tabs on restore/company switch

- [ ] **Step 1: Write failing widget test verifying lazy tab mounting in `MainNavigationShell`**
  - In `mobile/test/widget_test.dart`, add test `MainNavigationShell lazily mounts secondary tabs only when visited`:
    - Pump `MainNavigationShell` -> assert `UpcomingShipmentsScreen` is mounted (`findsOneWidget`), while `EtdEtaTrackerScreen`, `PartsDutyScreen`, `InvoiceSearchScreen`, and `LdcReportScreen` are `findsNothing`.
    - Tap `'Parts & Duty'` in `NavigationBar` -> `pump()` -> assert `PartsDutyScreen` is now `findsOneWidget`, and `LdcReportScreen` is still `findsNothing`.

- [ ] **Step 2: Run widget test to verify it fails**
  - Run: `cd mobile; flutter test test/widget_test.dart`
  - Expected: FAIL (`EtdEtaTrackerScreen` etc. eagerly mounted by `IndexedStack`).

- [ ] **Step 3: Implement lazy tab mounting, smooth transitions & `PageTransitionsTheme`**
  - In `mobile/lib/constants/app_theme.dart`, configure crisp `pageTransitionsTheme: const PageTransitionsTheme(builders: { TargetPlatform.android: PredictiveBackPageTransitionsBuilder(), ... })` on both `darkTheme` and `lightTheme`.
  - In `mobile/lib/ui/screens/main_navigation_shell.dart`:
    - Track `_visitedTabs = <int>{0}`.
    - Build tab `i` only if `_visitedTabs.contains(i)` (else `const SizedBox.shrink()`), and call `HapticFeedback.selectionClick()` on tab selection.
    - Add a subtle 150ms fade/slide visual polish around the active tab body.

- [ ] **Step 4: Wire `DBHelper.instance.dataVersion`, scroll pagination (`pageSize = 50`), `cacheExtent: 600`, and `RepaintBoundary` across the 5 screens**
  - Update `UpcomingShipmentsScreen`, `EtdEtaTrackerScreen`, `PartsDutyScreen`, `InvoiceSearchScreen`, and `LdcReportScreen`:
    - Listen to `DBHelper.instance.dataVersion` (plus `CompanyService.instance`). Track `_loadedDataVersion`: if `dataVersion` changes while hidden, mark dirty or reload cleanly so restored data appears immediately without duplicate startup queries.
    - For `UpcomingShipmentsScreen`, `EtdEtaTrackerScreen`, `PartsDutyScreen`, `InvoiceSearchScreen`: load in pages of `50` with a `ScrollController` loading the next page at `maxScrollExtent - 300`, keeping `UpcomingShipmentsScreen` KPI cards backed by `DBHelper.instance.getUpcomingShipmentCounts`.
    - Wrap card builders in `RepaintBoundary` and set `cacheExtent: 600` on `ListView.builder`.

- [ ] **Step 5: Run all widget & unit tests**
  - Run: `cd mobile; flutter analyze; flutter test`
  - Expected: All tests PASS.

- [ ] **Step 6: Commit**
  - `git add mobile/lib/constants/app_theme.dart mobile/lib/ui/screens/ mobile/test/widget_test.dart`
  - `git commit -m "perf(mobile): lazy-mount navigation tabs, paginate lists, add RepaintBoundary and restore auto-refresh"`

---

### Task 5: PC Companion LAN Endpoint for Google Drive OAuth Client Config

**Files:**
- Modify: `backend/services/mobile_sync/service.go:269-274,590-640`
- Modify: `backend/services/mobile_sync/service_test.go`
- Modify: `mobile/lib/services/mobile_sync_service.dart`
- Modify: `mobile/test/mobile_sync_service_test.dart`

**Interfaces:**
- Produces:
  - Go HTTP route `GET /api/mobile/gdrive/client-config` (requires valid session token or Basic auth; returns `{"clientId": "...", "clientSecret": "..."}` or `404` if not configured on PC)
  - Dart `Future<Map<String, String>> MobileSyncService.fetchDriveClientConfig({String? serverUrl, String? email, String? password})`

- [ ] **Step 1: Write failing Go and Dart tests for `/api/mobile/gdrive/client-config`**
  - In `backend/services/mobile_sync/service_test.go`, add `TestHandleDriveClientConfigRequiresAuthAndReturnsSavedClient`:
    - Unauthenticated `GET /api/mobile/gdrive/client-config` returns `401`.
    - Authenticated request when `crypto.GoogleDriveOAuthClientAccount` is saved in `secrets` returns `200` with `clientId` and `clientSecret` (and never exposes any refresh token).
  - In `mobile/test/mobile_sync_service_test.dart`, add `fetchDriveClientConfig parses clientId and clientSecret` using an injected `http.Client` / `MockClient` (from `package:http/testing.dart`).

- [ ] **Step 2: Run tests to verify they fail**
  - Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/mobile_sync/... -run TestHandleDriveClientConfig`
  - Run: `cd mobile; flutter test test/mobile_sync_service_test.dart`
  - Expected: FAIL (`404` / method not defined).

- [ ] **Step 3: Implement `/api/mobile/gdrive/client-config` in Go and `fetchDriveClientConfig` in Dart**
  - In `backend/services/mobile_sync/service.go`: register `mux.HandleFunc("/api/mobile/gdrive/client-config", s.handleDriveClientConfig)`, validate bearer/basic auth via shared helper extracted from `handleSyncLatest`, read `crypto.GoogleDriveOAuthClientAccount` from `s.secrets`, unmarshal `{clientId, clientSecret}`, return `404` if missing/empty, or `200` JSON + record audit event.
  - In `mobile/lib/services/mobile_sync_service.dart`: allow optional `http.Client? httpClient` injection for testability and add `fetchDriveClientConfig(...)` calling `GET $base/api/mobile/gdrive/client-config` (auto-relogging in on 401 if credentials passed, same as `fetchLatestBackup`).

- [ ] **Step 4: Run Go and Dart tests to verify they pass**
  - Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/mobile_sync/...`
  - Run: `cd mobile; flutter test test/mobile_sync_service_test.dart`
  - Expected: PASS.

- [ ] **Step 5: Commit**
  - `git add backend/services/mobile_sync/ mobile/lib/services/mobile_sync_service.dart mobile/test/mobile_sync_service_test.dart`
  - `git commit -m "feat(sync): add authenticated LAN endpoint to copy Google Drive OAuth client config to mobile"`

---

### Task 6: Google Drive OAuth2 + PKCE Loopback Sign-In & `ImportManagerBackups` Folder Discovery

**Files:**
- Modify: `mobile/lib/services/gdrive_service.dart:1-376`
- Modify: `mobile/test/gdrive_service_test.dart`

**Interfaces:**
- Produces:
  - `Future<String> GDriveService.signInWithBrowser({required String clientId, String clientSecret = '', Duration timeout = const Duration(minutes: 2), Future<void> Function(Uri authUri)? urlOpener})`
  - `Future<void> GDriveService.cancelSignIn()`
  - Updated `exchangeAuthCodeWithPkce` supporting optional `clientSecret` (required by Google Desktop OAuth clients) and fetching email via `https://www.googleapis.com/oauth2/v2/userinfo`
  - Updated `listBackups()` resolving `ImportManagerBackups` folder first with `.imbk2`/`.imbk1`/`.db` fallback and actionable error formatting

- [ ] **Step 1: Write failing tests in `mobile/test/gdrive_service_test.dart`**
  - Add tests using `package:http/testing.dart` `MockClient` (injectable into `GDriveService({http.Client? httpClient})`):
    1. `signInWithBrowser completes loopback OAuth, exchanges code with optional clientSecret, and fetches user email`: pass a custom `urlOpener` that extracts `redirect_uri` + `state` from `authUri` and sends an HTTP `GET` to `$redirectUri?code=auth_123&state=$state`; mock `oauth2.googleapis.com/token` and `www.googleapis.com/oauth2/v2/userinfo`; assert `isAuthenticated == true`, `effectiveAccountEmail == 'owner@example.com'`, `effectiveRefreshToken == 'rt_abc'`.
    2. `signInWithBrowser rejects mismatched OAuth state and closes listener cleanly`.
    3. `listBackups queries ImportManagerBackups folder first and falls back to backup extension query if folder absent`.
    4. `listBackups formats actionable Drive 403/invalid_grant errors without stale project ID text`.

- [ ] **Step 2: Run tests to verify they fail**
  - Run: `cd mobile; flutter test test/gdrive_service_test.dart`
  - Expected: FAIL (`signInWithBrowser` / `httpClient` parameter undefined).

- [ ] **Step 3: Implement loopback browser OAuth2 + PKCE and `ImportManagerBackups` folder discovery in `GDriveService`**
  - Allow optional `http.Client?` injection in `GDriveService`.
  - Implement `signInWithBrowser` using `HttpServer.bind(InternetAddress.loopbackIPv4, 0)`, random `state`, `generateCodeVerifier()`, `buildPkceAuthorizationUrl`, and `launchUrl(authUri, mode: LaunchMode.externalApplication)` (or `urlOpener` override for tests). Handle timeout/cancel via `cancelSignIn()` and return clean HTML on `/callback`.
  - Update `exchangeAuthCodeWithPkce` to include `client_secret` when non-empty and call `https://www.googleapis.com/oauth2/v2/userinfo` to populate `_accountEmail`.
  - Update `listBackups` to find `ImportManagerBackups` folder first, list backup files inside it, and fall back to global `.imbk2`/`.imbk1`/`import_manager` query when absent. Replace hardcoded project-ID error string with clear Google API error diagnostics.

- [ ] **Step 4: Run tests to verify they pass**
  - Run: `cd mobile; flutter test test/gdrive_service_test.dart`
  - Expected: PASS.

- [ ] **Step 5: Commit**
  - `git add mobile/lib/services/gdrive_service.dart mobile/test/gdrive_service_test.dart`
  - `git commit -m "fix(mobile): implement Google Drive browser OAuth2 PKCE loopback and ImportManagerBackups folder discovery"`

---

### Task 7: In-App GitHub Updater Service & Dialog (PC Parity)

**Files:**
- Create: `mobile/lib/services/app_update_service.dart`
- Create: `mobile/lib/ui/widgets/app_update_dialog.dart`
- Test: `mobile/test/app_update_service_test.dart`

**Interfaces:**
- Consumes: `package_info_plus`, `cryptography` (`Sha256`), Android `MethodChannel('com.importmanager.app/updater')`
- Produces:
  - `AppUpdateCheckResult` model
  - `AppUpdateService` (`checkForUpdate()`, `downloadUpdate(result, {onProgress})`, `installApk(filePath)`, `compareSemver(v1, v2)`, `validateDownloadUrl(url)`, `parseSha256Sums(body)`)
  - `AppUpdateDialog` widget (`showAppUpdateDialog(BuildContext context)`)

- [ ] **Step 1: Write failing unit tests in `mobile/test/app_update_service_test.dart`**
  - Test `compareSemver`: `'2.10.14'` vs `'2.10.13'` (`> 0`), `'v2.10.14'` vs `'2.10.14+5'` (`== 0`), `'2.10.14-rc.1'` vs `'2.10.14'` (`== 0`).
  - Test `validateDownloadUrl`: accepts `https://github.com/janayuv/import-manager-next/releases/download/v2.10.14/import-manager-mobile.apk`; rejects `http://...`, other repos (`https://github.com/other/repo/releases/download/...`), and raw/arbitrary hosts.
  - Test `checkForUpdate` with `MockClient`: selects `.apk` asset + `SHA256SUMS.txt`, parses expected SHA-256 hash, sets `updateAvailable: true`.
  - Test `downloadUpdate` with `MockClient` & temp directory: passes when SHA-256 matches `SHA256SUMS.txt` and cleans up `.download` on mismatch throwing an integrity error.

- [ ] **Step 2: Run tests to verify they fail**
  - Run: `cd mobile; flutter test test/app_update_service_test.dart`
  - Expected: FAIL (file does not exist).

- [ ] **Step 3: Implement `AppUpdateService` in `mobile/lib/services/app_update_service.dart`**
  - Mirror `backend/services/updater/service.go` logic: query `https://api.github.com/repos/janayuv/import-manager-next/releases/latest`, parse `GitHubRelease`, pick `.apk` asset and `SHA256SUMS.txt`, validate URLs & HTTPS CDN redirects (follow redirects manually via `http.Request` without forwarding auth headers so arbitrary redirect hosts are blocked), stream download to `<appSupportDir>/updates/<assetName>.download` with progress callback, verify SHA-256 via `Sha256`, atomically rename, and invoke `MethodChannel('com.importmanager.app/updater')` (`canRequestPackageInstalls` / `openUnknownAppSourcesSettings` / `installApk`). On non-Android platforms, fall back to launching `releaseURL` via `url_launcher`.

- [ ] **Step 4: Implement `AppUpdateDialog` in `mobile/lib/ui/widgets/app_update_dialog.dart`**
  - Mirror PC's `UpdateDialog.tsx`: Installed vs Latest version header, release notes, APK size, linear download progress indicator, **GitHub Release** link button, **Check Again**, and **Download & Install** / **Install Now** CTA with clear guidance if Android Unknown App Sources permission is required.

- [ ] **Step 5: Run tests to verify they pass**
  - Run: `cd mobile; flutter test test/app_update_service_test.dart`
  - Expected: PASS.

- [ ] **Step 6: Commit**
  - `git add mobile/lib/services/app_update_service.dart mobile/lib/ui/widgets/app_update_dialog.dart mobile/test/app_update_service_test.dart`
  - `git commit -m "feat(mobile): add GitHub Releases in-app updater with SHA-256 verification and APK installer UI"`

---

### Task 8: Sync & Backup Screen Integration, Update Entry Point & CI Release APK Pipeline

**Files:**
- Modify: `mobile/lib/ui/screens/sync_backup_screen.dart`
- Modify: `mobile/lib/ui/screens/main_navigation_shell.dart`
- Modify: `.github/workflows/release.yml:54-102`
- Modify: `mobile/test/widget_test.dart`

**Interfaces:**
- Consumes: `GDriveService.signInWithBrowser`, `MobileSyncService.fetchDriveClientConfig`, `AppUpdateService`, `AppUpdateDialog`, `DBHelper.dataVersion`
- Produces: Complete user-facing Google Drive Sign-In & Backup Picker, In-App Update entry points, and automated release `.apk` + `SHA256SUMS.txt` CI job

- [ ] **Step 1: Write failing widget test for `SyncBackupScreen` Google Drive Sign-In UI & App Updates card**
  - In `mobile/test/widget_test.dart`, add test verifying `SyncBackupScreen` renders the **App Updates** card (`Check for Updates`) and that the Drive connection dialog exposes **OAuth Client ID**, **OAuth Client Secret**, **Sign in with Google**, and **Copy Drive Config from PC (Wi-Fi)** without the broken "Test & Force Token Refresh" primary workflow.

- [ ] **Step 2: Run widget test to verify it fails**
  - Run: `cd mobile; flutter test test/widget_test.dart`
  - Expected: FAIL.

- [ ] **Step 3: Upgrade `SyncBackupScreen` & `MainNavigationShell` update trigger**
  - In `mobile/lib/ui/screens/sync_backup_screen.dart`:
    - Update the Google Drive tab in `_showConnectionSettingsDialog`: Client ID + Client Secret fields, **Copy Drive Config from PC (Wi-Fi)** button (calls `mobileSync.fetchDriveClientConfig()`), **Sign in with Google** button (calls `gdrive.signInWithBrowser(...)` with a Cancel button while waiting for browser callback), and **Disconnect** button.
    - When Drive is authenticated, tapping **Sync from Google Drive** opens a clean bottom sheet listing backups from `ImportManagerBackups` (showing filename, size, modified date, plus quick **Sync Latest** button).
    - Add an **App Updates** card at the bottom/top of `SyncBackupScreen` showing current app version and opening `AppUpdateDialog`.
  - In `mobile/lib/ui/screens/main_navigation_shell.dart` (or subtle header/banner): run a silent one-time session check via `AppUpdateService` on startup and show a subtle update badge dot on the **Sync** destination icon when a newer GitHub release is available.

- [ ] **Step 4: Update `.github/workflows/release.yml` to test, build, sign, and checksum the Android APK**
  - Add Flutter setup (`subosito/flutter-action@v2`, channel `stable`), run `flutter test` in `mobile/`, decode `ANDROID_KEYSTORE_BASE64` when configured (`HAS_ANDROID_KEYSTORE`), extract version name from tag (`${GITHUB_REF_NAME#v}` or `pubspec.yaml` fallback on `workflow_dispatch`), run `flutter build apk --release --build-name=... --build-number=${{ github.run_number }}`, copy `mobile/build/app/outputs/flutter-apk/app-release.apk` to `bin/import-manager-mobile.apk`.
  - Update `Generate Checksums` PowerShell step (`Get-ChildItem "bin\*.exe", "bin\*.zip", "bin\*.apk"`) so `bin\SHA256SUMS.txt` includes `import-manager-mobile.apk`.

- [ ] **Step 5: Run full verification suite**
  - Run: `cd mobile; flutter analyze; flutter test`
  - Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/mobile_sync/...`
  - Run: `cd mobile; flutter build apk --debug`
  - Expected: Zero analyzer issues, all Flutter & Go tests PASS, Android debug APK builds cleanly.

- [ ] **Step 6: Commit**
  - `git add mobile/lib/ui/screens/sync_backup_screen.dart mobile/lib/ui/screens/main_navigation_shell.dart mobile/test/widget_test.dart .github/workflows/release.yml`
  - `git commit -m "feat(mobile): integrate Drive OAuth sign-in, backup picker, in-app updater UI, and CI APK release pipeline"`
