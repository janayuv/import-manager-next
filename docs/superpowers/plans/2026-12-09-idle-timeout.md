# Session Idle Timeout & Login Redirect Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Enforce server-authoritative session idle timeout end-to-end across Go/Wails and React so idle sessions cleanly clear volatile client caches and return to `<LoginPage />` with reason-specific notices, while active UI users stay signed in without background polling defeating the timer.

**Architecture:** The Go backend separates non-mutating `GetSessionStatus()` / `RequirePermission()` from backdated `TouchSession(idleMs)` and serializes typed `AuthError` (`UNAUTHENTICATED` + `AuthReason`) via Wails `MarshalError`. On the frontend, a central `wrapServiceBindings` RPC layer enforces single-flight idempotent `endSession(reason)` with a monotonic session generation counter, while `AuthContext` tracks UI activity in `useRef`s, syncs deadlines from server `remainingSeconds`, preserves user-ID-scoped `localStorage` drafts, and clears volatile session caches on logout.

**Tech Stack:** Go 1.26, Wails v3.1.0 (`@wailsio/runtime`), SQLCipher, React 19, TypeScript 5.8, Vitest 3.1, Sonner.

**Spec:** `docs/superpowers/specs/2026-12-09-idle-timeout-design.md`

## Global Constraints
- Go tests & builds run with `CGO_ENABLED=1` and tags `json1,sqlite_fts5,sqlite_foreign_keys`.
- `AuthError` must wrap `ErrUnauthenticated` so `errors.Is(err, security.ErrUnauthenticated)` remains true.
- `MarshalError` in `main.go` must use `errors.As(err, &authErr)` to match wrapped errors.
- Wails v3 bindings (`frontend/bindings/.../*.ts`) are static ES module exports; `wrapServiceBindings` must return a new wrapper object without mutating the module namespace, and `wails3 generate bindings -f '-tags json1,sqlite_fts5,sqlite_foreign_keys' -clean=true -ts ./...` must be run after Go API changes.
- All frontend idle activity refs (`lastActivityRef`, `lastHeartbeatSentRef`, `lastHeartbeatActivityRef`, `heartbeatInFlightRef`, `deadlineRef`, `idleTimeoutMsRef`, `warningShownRef`) must live in `useRef` (zero React re-renders on `mousemove`/`scroll`), with listeners attached `{ passive: true, capture: true }`.
- `visibilitychange` with `document.hidden === true` must never count as activity; `visibilitychange` (visible), `focus`, and input events must check `Date.now() >= deadlineRef.current` before recording activity.
- Warning lead time and heartbeat throttle both use `Math.min(60_000, Math.floor(T_ms / 4))`.
- Only clicking **Stay signed in** dismisses the active warning dialog (passive `mousemove` does not dismiss it).
- Go tests must inject deterministic clocks (`now func() time.Time`, zero `time.Sleep`); Vitest tests must use `vi.useFakeTimers()` / `vi.setSystemTime(...)`.

## Review Focus
- `TouchSession(idleMs)` receiving negative `idleMs`, `idleMs > timeout`, or clock skew must clamp `[0, timeout]` without advancing `lastActive` into the future or reversing an earlier activity timestamp (`Pinned to Task 1`).
- Admin shortening `idleTimeoutMinutes` in `SecurityCenterPage` must keep the saving admin's session valid, emit `security:policy_updated`, and immediately expire any already-idle session on next `GetSessionStatus`/`RequirePermission` (`Pinned to Task 1 & Task 4`).
- `RuntimeError` from `@wailsio/runtime` with `cause` parsed as object or JSON string must trigger `endSession` only for `UNAUTHENTICATED`, never for transient DB/network errors (`Pinned to Task 2`).
- Concurrent RPC failures across a session boundary (calls started in session gen 1 failing after session gen 2 logs in) must be ignored by `rpc.ts` and produce zero error toasts on `LoginPage` (`Pinned to Task 2 & Task 4`).
- Restored `#/...` hash after idle timeout when a lower-privileged user signs in must render `RequirePermission`'s `"Access Denied"` card without leaking the prior user's `localStorage` drafts or company/profile cache (`Pinned to Task 3 & Task 4`).

---

### Task 1: Backend `AuthError`, Non-Mutating `SessionStore`, Backdated `TouchSession`, Revocation Tracking & `MarshalError`

**Files:**
- Modify: `backend/services/security/session.go`
- Modify: `backend/services/security/service.go`
- Modify: `main.go`
- Test: `backend/services/security/security_test.go`
- Create: `main_error_test.go` (tests `marshalWailsError` with wrapped `AuthError`)
- Regenerate: `frontend/bindings/...` via `wails3 generate bindings`

**Interfaces:**
- Produces (Go):
  - `security.AuthErrorCode = "UNAUTHENTICATED"`
  - `security.AuthReason` constants: `ReasonIdleTimeout = "IDLE_TIMEOUT"`, `ReasonSessionExpired = "SESSION_EXPIRED"`, `ReasonSessionRevoked = "SESSION_REVOKED"`, `ReasonNotAuthenticated = "NOT_AUTHENTICATED"`
  - `security.AuthError` struct `{ Code string, Reason AuthReason, Message string }` implementing `error` and `Unwrap() error` -> `ErrUnauthenticated`
  - `security.SessionStatus` struct `{ Session SessionInfo, RemainingSeconds int, IdleTimeoutMinutes int }`
  - `(*security.Service).GetSessionStatus() (SessionStatus, error)`
  - `(*security.Service).TouchSession(idleMs int64) (SessionStatus, error)`
  - `(*security.Service).LogoutWithReason(reason string) error`
  - `marshalWailsError(err error) []byte` in `main.go` wired into `application.Options.MarshalError`

- [ ] **Step 1: Write failing Go tests in `backend/services/security/security_test.go` and `main_error_test.go`**

Add deterministic clock-driven tests covering:
1. `TestSessionIdleTimeoutPeekRequireAndBackdatedTouch`:
   - `GetSessionStatus()` and `RequirePermission()` do NOT extend `sess.lastActive` across time advances.
   - `TouchSession(idleMs)` clamps `idleMs` to `[0, timeout]`, sets `lastActive = max(lastActive, now - clamped)`, and does not stretch a 30m timeout when flushing 7m-old activity at 29m (session expires at `t0 + 7m + 30m`, not `t0 + 29m + 30m`).
   - Calling `TouchSession(0)` or `GetSessionStatus()` after `lastActive + timeout` returns `AuthError{Code: "UNAUTHENTICATED", Reason: "IDLE_TIMEOUT"}` and `errors.Is(err, security.ErrUnauthenticated) == true`.
2. `TestConcurrentExpiryAuditsOnceWithAccurateExpiredAt`:
   - Multiple concurrent `RequirePermission` calls after idle expiry return `IDLE_TIMEOUT`, and `GetRecentAuthEvents` records exactly **1** `SESSION_IDLE_TIMEOUT` event whose `expiredAt` equals `lastActive + timeout` (not the later arrival time).
3. `TestTerminateActiveSessionYieldsSessionRevoked`:
   - `TerminateSessionForAdmin(sess.SessionID)` causes the next `GetSessionStatus()` / `RequirePermission()` to return `AuthError` with `Reason == security.ReasonSessionRevoked`, which clears after a new `Authenticate()` or `LogoutWithReason()`.
4. `TestAdminShorteningIdleTimeoutUpdatesActiveAndExpiresIdle`:
   - Shortening `IdleTimeoutMinutes` from 30 to 1 keeps the saving admin session active (updating `lastActive` to `now`), while a session already idle for 5 minutes expires immediately on `GetSessionStatus()`.
5. `TestMarshalWailsErrorUnwrapsWrappedAuthError` in `main_error_test.go`:
   - `marshalWailsError(fmt.Errorf("wrap: %w", &security.AuthError{Code: security.AuthErrorCode, Reason: security.ReasonIdleTimeout, Message: "idle timeout exceeded"}))` returns JSON decoding to `{"code":"UNAUTHENTICATED","reason":"IDLE_TIMEOUT","message":"..."}`; non-auth errors return `nil`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `CGO_ENABLED=1 go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/security/... .`
Expected: FAIL (undefined symbols `AuthError`, `SessionStatus`, `GetSessionStatus`, `TouchSession`, `LogoutWithReason`, `marshalWailsError`).

- [ ] **Step 3: Implement `AuthError`, `SessionStore` Peek/Touch/Revocation/Concurrent-Expiry in `backend/services/security/session.go`**

- Add `AuthErrorCode`, `AuthReason`, `AuthError` (`Unwrap() error { return ErrUnauthenticated }`), `SessionStatus`, `effectiveIdleTimeout(idleTimeoutMins int) int` (defaults `<= 0` to `DefaultIdleTimeoutMins`).
- Add `lastEndReason AuthReason` to `SessionStore`.
- Add `Peek(idleTimeoutMins int) (SessionStatus, *ExpiredSessionNotice, error)` and `Touch(idleTimeoutMins int, idleMs int64) (SessionStatus, *ExpiredSessionNotice, error)`:
  - Under `s.mu.Lock()`: if `s.activeID == ""`, return `&AuthError{Code: AuthErrorCode, Reason: s.lastEndReason or ReasonNotAuthenticated}`.
  - Check `now.After(sess.expires)` -> `ReasonSessionExpired`, `expiredAt = sess.expires`; or `now.Sub(sess.lastActive) > timeout` -> `ReasonIdleTimeout`, `expiredAt = sess.lastActive.Add(timeout)`. Only the call that deletes `s.sessions[s.activeID]` returns non-nil `*ExpiredSessionNotice{UserID, SessionID, Reason, ExpiredAt}` and sets `s.lastEndReason`.
  - In `Touch`: clamp `idleMs` to `[0, timeout.Milliseconds()]`, set `at := now.Add(-time.Duration(clamped) * time.Millisecond)`; if `at.After(sess.lastActive)` update `sess.lastActive` and `sess.info.LastActive`.
  - Compute `RemainingSeconds = max(0, int(min(sess.lastActive.Add(timeout).Sub(now), sess.expires.Sub(now)).Seconds()))`.
- Make `RequirePermission(perm, idleTimeoutMins)` call `Peek` (non-mutating!), keeping `Current(idleTimeoutMins)` as a thin compatibility wrapper around `Peek` or deprecated internal helper.
- Update `Create()` and `ClearActive()` to clear `s.lastEndReason = ""`; update `Terminate(sessionID)` so if `s.activeID == sessionID` it sets `s.lastEndReason = ReasonSessionRevoked`.
- Update `ListActive(idleTimeoutMins)` to use `effectiveIdleTimeout(idleTimeoutMins)`.

- [ ] **Step 4: Expose `GetSessionStatus`, `TouchSession`, `LogoutWithReason` & audit helper in `backend/services/security/service.go`, wire `MarshalError` in `main.go`**

- In `service.go`:
  - Helper `recordExpiryAudit(notice *ExpiredSessionNotice, idleTimeoutMins int)` writes `SESSION_IDLE_TIMEOUT` (or `SESSION_EXPIRED`) once with `expiredAt` and `idleTimeoutMinutes` metadata when `notice != nil`.
  - `GetMySession()` uses `Peek` (non-mutating) and `recordExpiryAudit`.
  - `GetSessionStatus() (SessionStatus, error)` calls `Peek` (non-mutating), records audit if `notice != nil`, returns `SessionStatus`.
  - `TouchSession(idleMs int64) (SessionStatus, error)` calls `Touch`, records audit if `notice != nil`, returns `SessionStatus`.
  - `LogoutWithReason(reason string) error`: inspects active session via `Peek` (if still active, logs `LOGOUT` or `SESSION_IDLE_TIMEOUT` with `reason`), then calls `s.sessions.ClearActive()`. `Logout()` calls `LogoutWithReason("user_logout")`.
  - `RequirePermission(perm string)` uses `s.sessions.RequirePermission(perm, idle)` returning `notice` so concurrent calls record audit once.
  - `UpdateSecuritySettings` updates `s.sessions.Touch(idle, 0)` on the saving admin's active session after transaction commit so shortening `idleTimeoutMinutes` doesn't boot the admin who clicked Save.
- In `main.go`:
  - Add `marshalWailsError(err error) []byte` using `errors.As(err, &authErr)` and wire `MarshalError: marshalWailsError` in `application.Options`.
- Regenerate Wails TypeScript bindings:
  `wails3 generate bindings -f '-tags json1,sqlite_fts5,sqlite_foreign_keys' -clean=true -ts ./...`

- [ ] **Step 5: Run Go tests & verify passing**

Run: `CGO_ENABLED=1 go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/security/... .`
Expected: PASS

- [ ] **Step 6: Commit Task 1**

```bash
git add backend/services/security/session.go backend/services/security/service.go backend/services/security/security_test.go main.go main_error_test.go frontend/bindings/
git commit -m "feat(security): add non-mutating session peek, backdated touch, and typed auth errors"
```

---

### Task 2: Frontend Centralized RPC Wrapper, Toast-Storm Suppression & Bindings Boundary Guard

**Files:**
- Create: `frontend/src/lib/rpc.ts`
- Modify: `frontend/src/lib/app-events.ts`
- Modify: all 19 files in `frontend/src/services/*.ts`
- Create: `frontend/src/lib/rpc.test.ts`
- Create: `frontend/src/services/bindings-boundary.test.ts`

**Interfaces:**
- Produces (TS):
  - `AuthReason = 'IDLE_TIMEOUT' | 'SESSION_EXPIRED' | 'SESSION_REVOKED' | 'NOT_AUTHENTICATED'`
  - `AuthErrorPayload = { code: 'UNAUTHENTICATED'; reason: AuthReason; message: string }`
  - `parseAuthError(err: unknown): AuthErrorPayload | null`
  - `registerAuthSessionBridge(handlers: { getSessionGeneration: () => number; onUnauthenticated: (reason: AuthReason, callGen: number) => void }): () => void`
  - `isCallGenerationActive(callGen: number): boolean`
  - `wrapServiceBindings<T extends Record<string, unknown>>(bindings: T, options?: { skipAuthHandling?: ReadonlyArray<keyof T> }): T`
  - `AppActionEvent` extended with `{ type: 'security-policy-updated' }`

- [ ] **Step 1: Write failing Vitest tests in `frontend/src/lib/rpc.test.ts` and `frontend/src/services/bindings-boundary.test.ts`**

1. `rpc.test.ts`:
   - `parseAuthError` extracts `{ code: 'UNAUTHENTICATED', reason: 'IDLE_TIMEOUT', message }` from a real `@wailsio/runtime` `RuntimeError` where `err.cause` is an object (and also handles JSON-string `cause` defensively); returns `null` for non-auth errors or English strings without `cause.code`.
   - `wrapServiceBindings` returns a **new** object (does not mutate a frozen ES module namespace `Object.freeze({ ... })`).
   - 5 concurrent wrapped calls failing with `UNAUTHENTICATED` in generation `1` invoke `onUnauthenticated` **once** for generation `1`; non-auth errors do not invoke `onUnauthenticated`.
   - Calls started in generation `1` that fail *after* generation advances to `2` are ignored (`onUnauthenticated` NOT called for generation `2`).
   - Methods listed in `skipAuthHandling` reject normally without invoking `onUnauthenticated`.
2. `bindings-boundary.test.ts`:
   - Recursively reads `frontend/src/**/*.{ts,tsx}` excluding `frontend/src/services/**` and `**/*.test.*`, asserting zero matches for `bindings/` imports.
   - Reads all `frontend/src/services/*.ts` files that import from `bindings/` and asserts they wrap bindings with `wrapServiceBindings`.

- [ ] **Step 2: Run Vitest tests to verify they fail**

Run: `npm --prefix frontend test -- src/lib/rpc.test.ts src/services/bindings-boundary.test.ts`
Expected: FAIL (`Cannot find module '@/lib/rpc'` and direct/unwrapped bindings check).

- [ ] **Step 3: Implement `frontend/src/lib/rpc.ts`, update `frontend/src/lib/app-events.ts`, and wrap all 19 `frontend/src/services/*.ts` files**

- In `rpc.ts`:
  - `wrapServiceBindings` constructs a fresh object preserving all non-function properties and wrapping every function property with async `try/catch`, capturing `callGen = getSessionGeneration()` before invoking `fn(...args)`.
  - On rejection, `parseAuthError(err)` checks `err?.cause` (object or JSON string) for `code === 'UNAUTHENTICATED'`. If matched and not in `skipAuthHandling` and `callGen > 0 && callGen === getSessionGeneration()`, calls `onUnauthenticated(payload.reason, callGen)` (which updates generation synchronously in `AuthContext` so subsequent concurrent rejections in that batch see `callGen !== getSessionGeneration()` and do not re-trigger `onUnauthenticated`).
  - Also export `suppressToastIfSessionEnded(callGen: number)` / call `toast.dismiss()` inside `endSession` + microtask so late error toasts from the failing batch are immediately cleared.
- In `frontend/src/services/security-service.ts`:
  - Add `getSessionStatus(): Promise<SessionStatus>`, `touchSession(idleMs: number): Promise<SessionStatus>`, `logoutWithReason(reason: string): Promise<void>`.
  - Wrap `SecurityBindings` with `wrapServiceBindings(SecurityBindings, { skipAuthHandling: ['GetAuthSetupStatus', 'CompleteAdminSetup', 'Authenticate', 'GetMySession', 'GetSessionStatus', 'ResetPasswordWithRecovery', 'RecoverySetAdminPassword', 'Logout', 'LogoutWithReason'] })`.
- Wrap the remaining 18 service files in `frontend/src/services/*.ts` with `wrapServiceBindings(...)`.
- Add `{ type: 'security-policy-updated' }` to `frontend/src/lib/app-events.ts`.

- [ ] **Step 4: Run Vitest tests & type-check**

Run: `npm --prefix frontend test -- src/lib/rpc.test.ts src/services/bindings-boundary.test.ts; npm --prefix frontend run type-check`
Expected: PASS

- [ ] **Step 5: Commit Task 2**

```bash
git add frontend/src/lib/rpc.ts frontend/src/lib/app-events.ts frontend/src/lib/rpc.test.ts frontend/src/services/
git commit -m "feat(frontend): add central Wails RPC auth wrapper and bindings boundary guard"
```

---

### Task 3: User-ID-Namespaced Drafts & Client Session Cache Isolation

**Files:**
- Create: `frontend/src/lib/session-cleanup.ts`
- Modify: `frontend/src/pages/ExpensesPage.tsx`
- Modify: `frontend/src/pages/InvoiceWizardPage.tsx`
- Modify: `frontend/src/contexts/ThemeContext.tsx`
- Modify: `frontend/src/contexts/CompanyContext.tsx`
- Modify: `frontend/src/contexts/UnsavedChangesContext.tsx`
- Create: `frontend/src/lib/session-cleanup.test.ts`

**Interfaces:**
- Produces (TS):
  - `getUserScopedStorageKey(baseKey: string, userId?: string | null): string | null`
  - `registerSessionCleanupCallback(cb: () => void): () => void`
  - `clearClientSessionCaches(): void`
  - `EXPENSE_DRAFT_STORAGE_BASE = 'im_next_expense_invoice_draft_v1'`
  - `INVOICE_WIZARD_DRAFT_STORAGE_BASE = 'im_next_invoice_wizard_drafts_v1'`

- [ ] **Step 1: Write failing tests in `frontend/src/lib/session-cleanup.test.ts`**

1. `getUserScopedStorageKey` returns `'im_next_invoice_wizard_drafts_v1:alice'` for `userId = 'alice'`, `'im_next_invoice_wizard_drafts_v1:bob'` for `'bob'`, and `null` when unauthenticated.
2. `clearClientSessionCaches()` removes `im_settings_profile` from `localStorage`, runs registered context reset callbacks (`CompanyContext`, `ThemeContext`, `UnsavedChangesContext`), calls `toast.dismiss()`, and **preserves** both `im_theme_profile` and user-scoped drafts (`im_next_expense_invoice_draft_v1:alice`, `im_next_invoice_wizard_drafts_v1:alice`).

- [ ] **Step 2: Run test to verify it fails**

Run: `npm --prefix frontend test -- src/lib/session-cleanup.test.ts`
Expected: FAIL (`Cannot find module '@/lib/session-cleanup'`).

- [ ] **Step 3: Implement `session-cleanup.ts`, update drafts in `ExpensesPage.tsx` & `InvoiceWizardPage.tsx`, and register cleanup in contexts**

- `session-cleanup.ts`: implement `getUserScopedStorageKey`, `registerSessionCleanupCallback`, `clearClientSessionCaches` (removes `im_settings_profile`, invokes registered callbacks, calls `toast.dismiss()`).
- `ExpensesPage.tsx` & `InvoiceWizardPage.tsx`: read `useOptionalAuth()?.session?.userId` and store/load drafts under `${BASE}:${userId}` (falling back to `${BASE}:anonymous` only if `useOptionalAuth()` is `null` in isolated component unit tests, never sharing keys between authenticated users).
- `ThemeContext.tsx`: register cleanup callback that resets `profileRef.current = null` and `setProfileState(null)` (preserving `theme`/`mode` and `im_theme_profile`).
- `CompanyContext.tsx`: register cleanup callback that resets `companies` (`[]`) and `currentCompany` (`null`), and re-runs `refreshCompanies()` when `useAuth().session?.userId` becomes truthy/changes.
- `UnsavedChangesContext.tsx`: register cleanup callback that clears `sources` (`{}`).

- [ ] **Step 4: Run Vitest tests**

Run: `npm --prefix frontend test -- src/lib/session-cleanup.test.ts src/pages/ModulePaginationSettings.test.tsx`
Expected: PASS

- [ ] **Step 5: Commit Task 3**

```bash
git add frontend/src/lib/session-cleanup.ts frontend/src/lib/session-cleanup.test.ts frontend/src/pages/ExpensesPage.tsx frontend/src/pages/InvoiceWizardPage.tsx frontend/src/contexts/ThemeContext.tsx frontend/src/contexts/CompanyContext.tsx frontend/src/contexts/UnsavedChangesContext.tsx
git commit -m "feat(frontend): isolate user drafts by userId and clear session caches on logout"
```

---

### Task 4: Server-Synced `AuthContext` Activity Monitor, Pre-Expiry Warning, Login Notices & Test Suite Alignment

**Files:**
- Modify: `frontend/src/contexts/AuthContext.tsx`
- Create: `frontend/src/components/auth/IdleTimeoutWarningDialog.tsx`
- Modify: `frontend/src/pages/LoginPage.tsx`
- Modify: `frontend/src/pages/admin/SecurityCenterPage.tsx`
- Modify: `frontend/src/App.tsx`
- Create: `frontend/src/contexts/AuthContext.test.tsx`
- Modify: `frontend/src/App.test.tsx`
- Modify existing test files mocking `securityService` / `useAuth` (the 15 test files identified in `rg`)

**Interfaces:**
- Consumes: `securityService.{getSessionStatus, touchSession, logoutWithReason}`, `rpc.{registerAuthSessionBridge, isCallGenerationActive}`, `session-cleanup.clearClientSessionCaches`, `app-events.{emitAppAction, subscribeAppActions}`
- Produces: `AuthContextValue` extended with `logoutNotice: { reason: AuthReason; message: string } | null` and `clearLogoutNotice: () => void`; `<IdleTimeoutWarningDialog />` rendered inside `App` when authenticated and within `warningLeadMs`.

- [ ] **Step 1: Write failing tests in `frontend/src/contexts/AuthContext.test.tsx` and update `frontend/src/App.test.tsx`**

Use `vi.useFakeTimers()` and `vi.setSystemTime(...)` to test:
1. Active UI input throttles `touchSession(idleMs)` at `min(60_000, T_ms / 4)` without causing extra `AuthContext` consumer renders on `mousemove` or `scroll`.
2. Long absence (`visibilitychange` hidden -> jump +40m -> visible -> `mousemove`) does NOT treat hidden or restore as activity, detects `Date.now() >= deadlineRef.current`, confirms via `getSessionStatus()`, and transitions to `<LoginPage />` with `IDLE_TIMEOUT` notice.
3. Warning banner (`role="alertdialog"`, `aria-live="polite"`) appears at `min(60_000, T_ms / 4)` remaining; `mousemove` while warning is open does NOT dismiss it; clicking **"Stay signed in"** awaits `touchSession(0)` (succeeds -> closes warning; fails with `IDLE_TIMEOUT` -> transitions to `<LoginPage />`).
4. Before warning and before proactive logout, pending local activity flushes via `touchSession(Date.now() - lastActivityRef.current)`; transient non-auth errors on `touchSession` do not log out.
5. Proactive deadline check calls `getSessionStatus()` first; if server reports `remainingSeconds > 0` (multi-window extension), reschedules instead of logging out.
6. Single idempotent `endSession(reason)` + `sessionGenerationRef` ignores stale-generation failures and shows distinct `LoginPage` banners for `IDLE_TIMEOUT`, `SESSION_REVOKED`, `SESSION_EXPIRED`, `NOT_AUTHENTICATED`, and clean screen for manual `logout()`.
7. `SecurityCenterPage` save emits `security-policy-updated`, refreshing `AuthContext` deadline immediately; restored `#/...` route with a lower-privileged user renders `"Access Denied"` (`App.test.tsx`).

- [ ] **Step 2: Run tests to verify they fail**

Run: `npm --prefix frontend test -- src/contexts/AuthContext.test.tsx src/App.test.tsx`
Expected: FAIL

- [ ] **Step 3: Implement `AuthContext.tsx`, `IdleTimeoutWarningDialog.tsx`, `LoginPage.tsx`, `SecurityCenterPage.tsx`, `App.tsx`, and update existing test mocks**

- `AuthContext.tsx`:
  - Maintain `sessionGenerationRef`, `endedGenerationRef`, `lastActivityRef`, `lastHeartbeatSentRef`, `lastHeartbeatActivityRef`, `heartbeatInFlightRef`, `deadlineRef`, `idleTimeoutMsRef`, `warningShownRef`, plus React state for `warningRemainingSeconds: number | null` and `logoutNotice`.
  - Implement single idempotent `endSession(reason, callGen?)`: checks `endedGenerationRef.current === sessionGenerationRef.current`, advances `sessionGenerationRef.current`, clears timer/warning, calls `clearClientSessionCaches()`, sets `session = null`, `permissions = []`, and `logoutNotice` mapped by `AuthReason` (unless manual `'USER_LOGOUT'`).
  - Register `registerAuthSessionBridge` with `getSessionGeneration` and `onUnauthenticated: (reason, callGen) => void endSession(reason, callGen)`.
  - Attach `mousemove`, `keydown`, `mousedown`, `scroll`, `touchstart` (`{ passive: true, capture: true }`) plus `visibilitychange` and `focus`.
  - On `authenticate` / `completeSetup` / startup `getSessionStatus` (or `getMySession` fallback for legacy mocks), initialize `deadlineRef` and `idleTimeoutMsRef`, schedule warning/expiry timeout dynamically from `Date.now()`.
  - Subscribe to `subscribeAppActions` for `'security-policy-updated'` -> call `getSessionStatus()` to sync shortened/updated `idleTimeoutMinutes` immediately.
  - Export `staySignedIn()` awaiting `sendHeartbeat(0)`.
- `IdleTimeoutWarningDialog.tsx`: renders `Dialog` / `role="alertdialog"` with `aria-live="polite"` countdown (`MM:SS` or seconds), **"Stay signed in"** button, and **"Sign out now"** button.
- `LoginPage.tsx`: renders `logoutNotice` banner when present; clears notice on submit or user action.
- `SecurityCenterPage.tsx`: after `updateSecuritySettings` succeeds, call `emitAppAction({ type: 'security-policy-updated' })`.
- Update existing `securityService` mocks across test files (`App.test.tsx`, `AdminTablesPagination.test.tsx`, `BOE.test.tsx`, `OpenRouterAISettingsCard.test.tsx`, `CBICRates.test.tsx`, `Dashboard.test.tsx`, `DashboardSettings.test.tsx`, `ExpensesReports.test.tsx`, `GmailAgent.test.tsx`, `InvoiceContainerAssignment.test.tsx`, `MasterData.test.tsx`, `ModulePaginationSettings.test.tsx`, `PartPeriodAnalysis.test.tsx`, `PaymentsAndPO.test.tsx`, `ReconciledBOE.test.tsx`, `SecurityCenter.test.tsx`, `ShipmentsInvoices.test.tsx`, `ShipmentWizard.test.tsx`, `TransitShipments.test.tsx`) to include `getSessionStatus`, `touchSession`, `logoutWithReason` defaults where needed.

- [ ] **Step 4: Run full frontend & backend verification**

Run:
1. `CGO_ENABLED=1 go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./...`
2. `npm --prefix frontend run type-check`
3. `npm --prefix frontend test`
4. `npm --prefix frontend run build`
Expected: ALL PASS with zero skipped assertions.

- [ ] **Step 5: Commit Task 4**

```bash
git add frontend/src/
git commit -m "feat(auth): enforce server-synced idle timeout with warning dialog and login redirect"
```
