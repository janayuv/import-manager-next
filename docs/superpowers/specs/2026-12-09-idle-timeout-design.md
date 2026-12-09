# Session Idle Timeout & Login Redirect Design

**Date:** 2026-12-09
**Status:** Ready for Plan & `/swarm` Execution (pending final confirmation)
**Scope:** Medium change (Backend security session & Wails error marshaling + Global frontend RPC wrapper, cache/draft isolation, `AuthContext`, `LoginPage`, `SecurityCenterPage`, architectural guard test, and unit/component tests)

## 1. Intent & Why

Currently, the Go backend enforces `auth.idle_timeout_minutes` (default 30 minutes, configurable 1–1440 minutes) inside `SessionStore.Current` (`backend/services/security/session.go`). When the timeout elapses, the backend deletes the in-memory session and returns `ErrUnauthenticated: idle timeout exceeded`.

However, `frontend/src/contexts/AuthContext.tsx` only checks `securityService.getMySession()` once at startup:
1. When a user goes idle, the frontend never clears `session`, keeping the user on the main screen (`AppShell`) with sensitive ERP data visible instead of returning to `<LoginPage />`.
2. When the user clicks something after timeout, backend calls fail with `authentication required: idle timeout exceeded`, surfacing raw error toasts while still stranding the user on the main screen.
3. Conversely, active UI work (typing/reading without RPC calls) does not refresh `lastActive`, while automatic background polling (`setInterval` / Wails `Events.On`) calls backend `RequirePermission(...)` -> `Current(...)` and silently resets `lastActive` forever.

## 2. Goals, Non-Goals, and Anti-Goals

### Goals
- Keep the **backend** as the single source of truth for session expiry and `idleTimeoutMinutes` (`remainingSeconds` and `idleTimeoutMinutes` returned on status/heartbeat calls).
- Prevent idle-timeout stretching via backdated heartbeats (`TouchSession(idleMs)`), so flushing recent UI activity records when the user actually stopped rather than resetting `lastActive` to `now`.
- Prevent automatic/background RPCs from silently resetting `lastActive` by making `RequirePermission` non-mutating and extending `lastActive` only on login (`Create`), explicit `TouchSession(idleMs)`, and explicit `UpdateSecuritySettings` save.
- Track real UI activity in `AuthContext` using `useRef` (zero React re-renders on `mousemove`/`scroll`) with `{ passive: true, capture: true }` listeners, computing all deadlines from `Date.now()` rather than `setTimeout` tick counts.
- Handle minimize/sleep/long absence safely: on `visibilitychange` (visible only—`hidden` never counts as activity) or any input event, check `Date.now() >= deadlineRef.current` **before** recording activity or sending a heartbeat.
- Check the backend (`GetSessionStatus()`) before proactive logout, and send `LogoutWithReason("idle_timeout")` when confirmed expired so multi-window activity or clock drift is respected and audit logs record the true cause/timestamp.
- Return typed `AuthError` codes (`UNAUTHENTICATED` with reasons `IDLE_TIMEOUT`, `SESSION_EXPIRED`, `SESSION_REVOKED`, `NOT_AUTHENTICATED`) via Wails `MarshalError` (using `errors.As`), handled in one centralized frontend RPC wrapper with single-flight idempotent `endSession(reason)`, session generation counter, and toast-storm suppression.
- Clear volatile client session caches (`CompanyContext`, `ThemeContext` settings `profile` / `im_settings_profile`, `UnsavedChangesContext`, active toasts) on logout while **preserving** UI light/dark appearance (`im_theme_profile`) and **user-ID-namespaced** `localStorage` drafts (`im_next_expense_invoice_draft_v1:<userId>`, `im_next_invoice_wizard_drafts_v1:<userId>`) across idle timeouts.

### Non-Goals
- Modifying `backend/memory/memory.go` (`DefaultIdleThreshold = 3 * time.Minute` for memory trimming).
- Persisting desktop login sessions across full app restarts.
- Keeping `AppShell` mounted behind an in-place lock overlay (Approach 2).
- Changing `backend/services/mobile_sync/` (verified as a separate HTTP companion server with 24h bearer tokens, not sharing this React/Wails desktop frontend).

### Anti-Goals
- Unconditional `setInterval` polling of `GetMySession()` (resets `lastActive` and breaks idle timeout).
- String-matching English error messages like `"authentication required"` in frontend error handlers.
- Depending on admin-only `getSecuritySettings()` in `AuthContext` (non-admin roles must still receive `idleTimeoutMinutes`).
- Allowing passive `mousemove` to dismiss an active pre-expiry warning banner.
- Deleting a user's `localStorage` invoice/expense drafts when they time out (namespace by `userId` instead so data stays isolated between users without destroying in-progress drafts).

## 3. Approaches Considered

1. **Approach 1 (Selected): Server-Authoritative Activity Tracking + Typed Global Expiry Redirect**
   - Separates passive permission/status checks from backdated `TouchSession(idleMs)` heartbeats, enforces typed `UNAUTHENTICATED` codes in a central RPC wrapper, isolates client caches and user-scoped drafts on logout, and returns to `<LoginPage />`.
   - Matches the `!session` gate in `App.tsx`, secures unattended ERP screens, and preserves `#/...` hashes (with `RequirePermission` in `ModuleStagePage.tsx` guarding unauthorized routes if a different user signs in).
2. **Approach 2: In-Place Lock Overlay** — Preserves unsaved component state behind a modal, but risks data leakage and requires pausing every active page interval.
3. **Approach 3: Passive Backend Expiry Listener Only** — Leaves unattended screens visible until clicked and expires active typists who make no RPC calls.

## 4. Detailed Architecture

### 4.1 Backend API, Session Store & Typed Errors (`backend/services/security/`, `main.go`)

1. **Typed `AuthError` & Wails `MarshalError`:**
   - Define `AuthErrorCode = "UNAUTHENTICATED"` and `AuthReason`:
     - `ReasonIdleTimeout = "IDLE_TIMEOUT"`
     - `ReasonSessionExpired = "SESSION_EXPIRED"`
     - `ReasonSessionRevoked = "SESSION_REVOKED"`
     - `ReasonNotAuthenticated = "NOT_AUTHENTICATED"`
   - Define `AuthError` implementing `error` and wrapping `ErrUnauthenticated` (`errors.Is(err, ErrUnauthenticated)` stays true for existing Go tests).
   - Wire `MarshalError` in `application.Options` in `main.go` using **`errors.As(err, &authErr)`** (not direct type assertion, so wrapped `fmt.Errorf("...: %w", err)` chains are caught) to serialize JSON `{"code":"UNAUTHENTICATED","reason":"...","message":"..."}` into `RuntimeError.cause` in `@wailsio/runtime`.
   - Verify against the pinned `@wailsio/runtime` (`3.1.0`) in tests that `RuntimeError.cause` receives the parsed JSON object.

2. **Explicit Session API (`backend/services/security/service.go` & `session.go`):**
   - `SessionStatus` struct:
     ```go
     type SessionStatus struct {
         Session            SessionInfo `json:"session"`
         RemainingSeconds   int         `json:"remainingSeconds"`
         IdleTimeoutMinutes int         `json:"idleTimeoutMinutes"`
     }
     ```
   - `GetSessionStatus() (SessionStatus, error)` (**Peek — never extends `lastActive`**): validates the active session against TTL and `idleTimeoutMinutes` (normalized via `effectiveIdleTimeout(idleTimeoutMins)` falling back to `DefaultIdleTimeoutMins = 30`), returning `SessionStatus` with exact `RemainingSeconds` computed from `min(lastActive + T - now, expires - now)`.
   - `TouchSession(idleMs int64) (SessionStatus, error)` (**Backdated Touch**):
     - First validates that the session is not already expired (`expires` or `now.Sub(sess.lastActive) > T`). If already expired, deletes it (under lock, emitting audit once) and returns `AuthError{ReasonIdleTimeout}`.
     - Otherwise backdates the activity timestamp using how long the client has already been idle:
       ```go
       clampedMs := clampInt64(idleMs, 0, timeout.Milliseconds())
       at := now.Add(-time.Duration(clampedMs) * time.Millisecond)
       if at.After(sess.lastActive) {
           sess.lastActive = at
           sess.info.LastActive = at.Format(time.RFC3339)
       }
       ```
     - Recomputes `RemainingSeconds` from `sess.lastActive + T - now` and returns `SessionStatus`. Clicking **"Stay signed in"** passes `idleMs = 0`, setting `sess.lastActive = now`.
     - This prevents the 1.75× timeout stretch when flushing buffered local activity before a warning or expiry check.
   - `LogoutWithReason(reason string) error`: terminates the active session and records audit action `LOGOUT` (or `SESSION_IDLE_TIMEOUT` when `reason == "idle_timeout"`) with `reason` metadata. `Logout()` delegates to `LogoutWithReason("user_logout")`.
   - `GetMySession() (SessionInfo, error)`: kept for compatibility; reads via `Peek` (does **not** mutate `lastActive`) so startup `refreshAuth()` does not extend a session.

3. **Non-Mutating `RequirePermission` (Solving Automatic Background Calls):**
   - Inventory of all automatic/background frontend calls observed in `frontend/src/`:
     1. `AppShell.tsx`: `Events.On('gmail:proposals_updated' | 'gmail:sync_updated')` -> `gmailAgentService.getPendingCount()`
     2. `GmailAgentBridge.tsx`: `Events.On('gmail:prep_needed')` -> `gmailAgentService.listPendingAttachmentPreps()`, `getAttachmentPayload()`, `submitPreparedEmail()`
     3. `GmailAgentPage.tsx`: `Events.On('gmail:proposals_updated' | 'gmail:sync_updated')` -> `loadHeaderAndCounts()`, `loadProposals()`, `loadDetail()`, plus `setInterval(2500)` -> `gmailAgentService.getOAuthStatus()`
     4. `AutomationCenterPage.tsx`: `setInterval(15000)` -> `workflowService.listBackgroundJobs()`, `listAutomationIncidents()`
     5. `SystemHealthPage.tsx`: `setInterval(10000)` -> `getSystemHealthSummary()`
     6. `SystemToolsPage.tsx`: `setInterval(5000)` -> `getMemoryStats()` (currently unauthenticated)
     7. `DatabaseBackupsPage.tsx`: `setInterval(1500)` -> `googleDriveService.getStatus()`
   - **Design rule:** `SessionStore.RequirePermission` validates session existence, TTL, idle timeout, and RBAC permission using **non-mutating `Peek`** (does **not** extend `sess.lastActive`). Only `Create()` (login), `TouchSession(idleMs)`, and explicit `UpdateSecuritySettings` save extend `lastActive`. This guarantees neither the 7 existing background callers nor any future polling interval can defeat the backend idle timeout.

4. **Single-Session Revocation Detection (`SESSION_REVOKED`), Concurrent Expiry & Audit Accuracy:**
   - **How revocation is tracked in this single-process, single-session desktop app:** `main.go` enforces `SingleInstance` and `SessionStore` holds one active session (`s.activeID string`; Wails RPC calls carry no per-call session token). Add `lastEndReason AuthReason` on `SessionStore`:
     - When `Terminate(sessionID)` terminates `s.activeID` (via `TerminateSessionForAdmin`), it deletes the session, clears `s.activeID = ""`, and sets `s.lastEndReason = ReasonSessionRevoked`.
     - When `Peek` / `Touch` / `RequirePermission` sees `s.activeID == ""` and `s.lastEndReason != ""`, it returns `AuthError{Code: ReasonUnauthenticatedCode, Reason: s.lastEndReason}` (e.g. `SESSION_REVOKED`) instead of generic `NOT_AUTHENTICATED`.
     - `Create()` (new login) and `ClearActive()` (manual/proactive logout) clear `s.lastEndReason = ""`.
   - **Concurrent expiry detection & accurate `expiredAt`:** Under `s.mu.Lock()`, when `Peek` / `Touch` / `RequirePermission` detects `now.Sub(sess.lastActive) > timeout` (or `now.After(sess.expires)`), only the call that actually finds and deletes `sess` from `s.sessions` receives `justExpired = true` and `expiredAt = sess.lastActive.Add(timeout)`. Only that single winner writes the `SESSION_IDLE_TIMEOUT` (or `SESSION_EXPIRED`) audit event using `expiredAt`, and sets `s.lastEndReason` so concurrent calls all receive `AuthError{ReasonIdleTimeout}` without duplicate audit entries.
   - Normalize `idleTimeoutMinutes <= 0` to `DefaultIdleTimeoutMins` inside `ListActive` as well as `Current`/`Peek`.

5. **Admin Shortening `idleTimeoutMinutes`:**
   - When an admin lowers `idleTimeoutMinutes` (e.g., 30m -> 1m) in `SecurityCenterPage`:
     - `UpdateSecuritySettings` checks permission under the prior policy, updates `lastActive = now` on the active admin session (since they just clicked Save), and emits `security:policy_updated`.
     - `AuthContext` listens for `security:policy_updated` and calls `GetSessionStatus()`, immediately updating `deadlineRef` from the new `remainingSeconds`.
     - If an already-idle session had `now.Sub(lastActive) > newTimeout`, the next `GetSessionStatus()` / `RequirePermission()` sees it is past `lastActive + newTimeout`, expires it immediately, and returns `IDLE_TIMEOUT` -> `<LoginPage />` without a misleading warning.

### 4.2 Frontend RPC Wrapper, Activity Monitor, Warning & Cache/Draft Isolation

1. **Centralized RPC Wrapper (`frontend/src/lib/rpc.ts`) & Direct-Import Guard:**
   - Because Wails v3 bindings (`frontend/bindings/.../*.ts`) are static ES module exports (cannot be mutated in place), `wrapServiceBindings<T>(bindings: T, options?: { skipAuthHandling?: readonly (keyof T)[] }): T` constructs and returns a **new** object wrapping each function property.
   - Apply `wrapServiceBindings` across all 19 files in `frontend/src/services/*.ts`. Skip auth-expiry redirect for startup/login/logout calls (`GetAuthSetupStatus`, `Authenticate`, `CompleteAdminSetup`, `GetMySession`, `GetSessionStatus`, `ResetPasswordWithRecovery`, `RecoverySetAdminPassword`, `Logout`, `LogoutWithReason`).
   - **Direct import enforcement:** Note that `frontend/` has no ESLint installation in `package.json`; add a Vitest architectural guard test (`frontend/src/services/bindings-boundary.test.ts`) that scans `frontend/src/**/*.{ts,tsx}` (excluding `frontend/src/services/**` and `*.test.*`) and fails if any file imports `bindings/` directly (equivalent to ESLint `no-restricted-imports`, and documented so any future ESLint config mirrors the rule).
   - **Session generation counter & single idempotent `endSession(reason)`:**
     - `AuthContext` maintains a monotonic `sessionGenerationRef` (incremented on `login`/`completeSetup`/`refreshAuth` session start and on `endSession`).
     - Every RPC call captures `const callGen = getCurrentSessionGeneration()` at invocation time; if it fails with `err?.cause?.code === 'UNAUTHENTICATED'`, the wrapper ignores errors from stale generations (`callGen !== getCurrentSessionGeneration()`) and otherwise routes into the single idempotent `endSession(reason)` handler.
     - Inside `endSession(reason)` (shared by the RPC wrapper, deadline timer, and "Stay signed in" failure path):
       - Guards on `endedGenerationRef === sessionGenerationRef` so concurrent RPC failures or overlapping timer + click failures run teardown **exactly once**.
       - Immediately advances `sessionGenerationRef`, sets `session = null`, suppresses/dismisses toasts (`toast.dismiss()` immediately + microtask cleanup, and `isSessionGenerationActive(callGen)` suppresses late error toasts from older-generation in-flight RPCs), clears volatile session caches, and sets `logoutNotice` for `<LoginPage />`.

2. **Non-Rerendering Activity Tracking, Single-Flight Heartbeat & Long-Running Operations (`AuthContext.tsx`):**
   - Explicitly defined refs (zero React re-renders on `mousemove`/`scroll`):
     - `lastActivityRef`: timestamp (`Date.now()`) of the latest valid user UI interaction.
     - `lastHeartbeatSentRef`: timestamp (`Date.now()`) when the latest `TouchSession` RPC was dispatched.
     - `lastHeartbeatActivityRef`: value of `lastActivityRef` that was covered by the latest **successful** `TouchSession` response.
     - `heartbeatInFlightRef`: boolean ensuring at most **one** `TouchSession` RPC is in flight at a time.
     - `deadlineRef`: server-authoritative expiry timestamp (`Date.now() + status.remainingSeconds * 1000`).
     - `idleTimeoutMsRef`: `status.idleTimeoutMinutes * 60_000`.
     - `warningShownRef`: boolean indicating the pre-expiry warning is currently displayed.
   - Attach `mousemove`, `keydown`, `mousedown`, `scroll`, `touchstart` with `{ passive: true, capture: true }`, plus `visibilitychange` and `focus`.
   - On `visibilitychange`: if `document.hidden`, **do nothing**.
   - On `visibilitychange` (visible), `focus`, or any input event:
     ```ts
     const now = Date.now();
     if (now >= deadlineRef.current) {
       void verifyAndExpireIfNeeded();
       return;
     }
     if (warningShownRef.current) {
       // Warning is open: only "Stay signed in" dismisses it.
       return;
     }
     lastActivityRef.current = now;
     maybeHeartbeat();
     ```
   - **Single-flight throttle & backdated flush:**
     - Throttle interval = `Math.min(60_000, Math.floor(idleTimeoutMsRef.current / 4))`.
     - `sendHeartbeat()` skips if `heartbeatInFlightRef.current` is true; otherwise captures `sentActivity = lastActivityRef.current` and `callGen = sessionGenerationRef.current`, calls `TouchSession(Date.now() - sentActivity)`:
       - On success (and matching `callGen`): sets `lastHeartbeatActivityRef.current = sentActivity`, updates `deadlineRef.current = Date.now() + res.remainingSeconds * 1000` and `idleTimeoutMsRef.current = res.idleTimeoutMinutes * 60_000`.
       - On `UNAUTHENTICATED`: routes to `endSession(reason)`.
       - On any other transient error: leaves `lastHeartbeatActivityRef.current` unchanged (does **not** log out) so the next activity or flush retries cleanly.
     - Before showing the warning **and** before calling `verifyAndExpireIfNeeded()`, if `lastActivityRef.current > lastHeartbeatActivityRef.current`, await `sendHeartbeat()` first (sending `idleMs = Date.now() - lastActivityRef.current` so the server backdates `lastActive` accurately).
   - **Proactive Expiry Check (`verifyAndExpireIfNeeded`):**
     - Calls `GetSessionStatus()` (Peek) first:
       - If valid with `remainingSeconds > 0`, updates `deadlineRef.current = Date.now() + status.remainingSeconds * 1000` and reschedules.
       - If `UNAUTHENTICATED` (or `remainingSeconds <= 0`), calls `LogoutWithReason('idle_timeout').catch(() => {})` (ignoring errors if already deleted) and invokes `endSession(reason || 'IDLE_TIMEOUT')`.
   - **Long-running operations & background loops (documented behavior):**
     - Operations that produce no WebView input events for longer than `idleTimeoutMinutes` (e.g., watching a long backup/import progress bar or leaving a native Windows file picker open for minutes) will count as idle and time out as designed; the backend operation itself finishes safely without corrupting state.
     - Frontend-driven loops such as `GmailAgentBridge` (`runPendingPrep`) check `mountedRef.current` before every attachment and email step and handle `submitPreparedEmail` errors inside `try/catch`, so unmounting `AppShell` on idle timeout stops the loop cleanly mid-batch without crashing or leaking into `LoginPage` (note: any `UNAUTHENTICATED` error during unmount is absorbed by `endSession` / generation check).

3. **Warning Interaction Rules & Accessibility:**
   - Warning lead time = `Math.min(60_000, Math.floor(T_ms / 4))` (`15s` when `T = 1m`, `60s` when `T = 30m`).
   - Accessible modal/alert (`role="alertdialog"`, countdown text in an `aria-live="polite"` region).
   - **Dismissal rule:** Only clicking **"Stay signed in"** dismisses the warning; passive mouse movement toward the button does not clear it.
   - Clicking **"Stay signed in"** awaits `TouchSession(0)` (via `sendHeartbeat` with `idleMs = 0`): on success, updates `deadlineRef` and hides the warning; on `UNAUTHENTICATED`, calls `endSession(reason)` immediately.

4. **Client Cache & User-Scoped Draft Isolation (`frontend/src/lib/session-cleanup.ts` & Contexts):**
   - **Draft preservation & user isolation:** Update `ExpensesPage.tsx` (`im_next_expense_invoice_draft_v1:<userId>`) and `InvoiceWizardPage.tsx` (`im_next_invoice_wizard_drafts_v1:<userId>`) to key drafts by the signed-in `session.userId`. **Do NOT delete these drafts on idle timeout or logout**—when the same user signs back in, their in-progress draft is restored, while a different user sees only their own drafts.
   - On `endSession` / manual `logout`, run `clearClientSessionCaches()`:
     - Clear `AuthContext` (`session`, `permissions`, `idleWarning`) and `UnsavedChangesContext` (`sources`).
     - Clear `ThemeContext` DB-backed `profile` (`profile = null`, `profileRef.current = null`) and `localStorage` key `im_settings_profile` on logout/expiry (preserving UI `im_theme_profile` light/dark preference so `<LoginPage />` doesn't flash).
     - Reset `CompanyContext` state (`companies`, `currentCompany`) on logout and re-fetch cleanly when `session` becomes active.
     - Call `toast.dismiss()`.
   - Preserve `window.location.hash` across logout; when a different user signs in at a saved `#/...` route they lack permission for, `RequirePermission` (`frontend/src/pages/ModuleStagePage.tsx`) enforces and renders `"Access Denied"`.

5. **Distinct Login Screen Notices (`LoginPage.tsx`):**
   - Display `logoutNotice` from `AuthContext` by `AuthReason`:
     - `IDLE_TIMEOUT`: `"Your session timed out due to inactivity. Please sign in again."`
     - `SESSION_REVOKED`: `"Your session was terminated by an administrator. Please sign in again."`
     - `SESSION_EXPIRED`: `"Your session expired. Please sign in again."`
     - `NOT_AUTHENTICATED`: `"Authentication required. Please sign in."`
     - Manual `user_logout`: clean login screen with no warning banner.

## 5. Testing Plan
- **Go unit tests (`backend/services/security/security_test.go`):** Inject deterministic clock (`now func() time.Time`, zero `time.Sleep`) to verify:
  - `GetSessionStatus` and `RequirePermission` do **not** extend `lastActive`.
  - `TouchSession(idleMs)` backdates `lastActive` accurately (proving no 1.75× stretch when flushing after throttle) and rejects already-expired sessions with `AuthError{ReasonIdleTimeout}`.
  - Concurrent expiry detection records the `SESSION_IDLE_TIMEOUT` audit event **once** with `expiredAt = lastActive + timeout`.
  - `TerminateSessionForAdmin` on `activeID` yields `ReasonSessionRevoked` on subsequent check.
  - `MarshalError` unwraps `fmt.Errorf("...: %w", authErr)` via `errors.As`.
  - Admin shortening `idleTimeoutMinutes` updates active admin session and expires already-idle sessions immediately.
- **Vitest tests (`frontend/src/contexts/AuthContext.test.tsx`, `frontend/src/services/bindings-boundary.test.ts`, `frontend/src/App.test.tsx`, plus updating `securityService` mocks in existing test files):** Use `vi.useFakeTimers()` and `vi.setSystemTime(...)` to test:
  - `@wailsio/runtime` `RuntimeError.cause` parsing in `rpc.ts`.
  - Direct `bindings/` import architectural guard (`bindings-boundary.test.ts`).
  - Backdated throttle `min(60s, T/4)` + single-flight heartbeat + transient error non-logout.
  - Minimize/sleep (`visibilitychange` hidden -> long jump -> visible) expires immediately without treating restore as activity.
  - Warning only dismissed by **"Stay signed in"** (`TouchSession(0)`), `aria-live` countdown.
  - `GetSessionStatus()` check before proactive logout (multi-window keepalive prevents premature logout).
  - Multi-RPC `UNAUTHENTICATED` storm + stale session generation counter triggers single `endSession`, zero toast storms, preserves user-scoped drafts while clearing volatile caches/company/profile state.
  - Distinct login banners for `IDLE_TIMEOUT` vs `SESSION_REVOKED` vs `SESSION_EXPIRED`.
