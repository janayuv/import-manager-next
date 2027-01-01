# Enterprise Notification Center (Option 2) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Upgrade Import Manager Next's notification style and features with theme-synced premium `sonner` toasts, a unified header Notification Center (`Bell`) backed by a single permission-aware Go live alert aggregator (`Dashboard.GetNotificationFeed()`), automatic capture of all ~1,000 existing `toast.*` calls into a per-user/company Activity log, Quiet Mode, synthesized chime, and SQLCipher-persisted notification preferences (zero DB schema migrations).

**Architecture:** Backend adds `NotificationPreferences` inside `AppSettingsProfile` JSON and `Dashboard.GetNotificationFeed()` across 8 ERP alert categories without adding SQLite tables. Frontend adds `NotificationProvider`, `AppToaster`, `NotificationCenter`, and `NotificationSettingsCard` with per-user/company scoping and safe fallbacks for isolated tests.

**Tech Stack:** Go 1.26 (Wails v3.1.0, SQLCipher) + React 19 + TypeScript 5.8 + Tailwind CSS v4 + `sonner@2.0.3` + Radix UI (`Popover`, `Switch`, `Select`) + Lucide icons + Vitest + Go `testing`.

**Spec:** `docs/superpowers/specs/2027-01-01-enterprise-notification-center-design.md`

## Global Constraints
- **Zero SQLite/SQLCipher schema migrations** — reuse existing tables and `app_settings` JSON (`AppSettingsProfile`).
- **Do NOT touch unrelated dirty files** already in the workspace (`mobile/`, `backend/services/ai/`, `backend/services/boe_entry/`) and **do NOT run `git commit`** unless explicitly requested.
- **Zero rewrites of existing `toast.*` call sites** — all ~1,000 existing calls inherit the new toast theme and automatic Activity capture.
- **Idle timeout safety** — `GetNotificationFeed()` uses `s.sec.RequirePermission(...)` (non-mutating `Peek`) so background/focus refreshes never extend the 30-minute idle timer.
- **Graceful optional providers & mocks** — `useOptionalNotifications()` must work when `NotificationProvider` is not mounted, and `useSonner` must be guarded when `sonner` is mocked without `useSonner`.
- **Exact `DashboardSettings.test.tsx` contract** — `SettingsPage.tsx` must NOT mutate `profile` on load to inject `notifications`.

## Review Focus
1. **Read-only (`viewer`) users:** `GetNotificationFeed()` omits `backup` and `operations` alerts when permissions are absent and routes Missing BOE to `/boe`; `NotificationSettingsCard` saves to per-user `localStorage` without calling `settingsService.saveProfile`.
2. **Tally priority ranking & soft deletes:** Entities whose earlier `FAILED` push was later succeeded by `PUSHED`/`MANUAL_DONE` must NOT alert; deleted/cancelled records are excluded.
3. **Quiet Mode precision:** Suppresses `info`, `success`, and plain `toast()` (`type === undefined` → `'default'`) while logging in Activity; never suppresses `error`, `warning`, `loading`, or `NOTIFICATION_PREVIEW_TOAST_ID`.
4. **Logout / Idle timeout & Company isolation:** `clearClientSessionCaches()` clears volatile session Activity history while preserving user-scoped acknowledged fingerprints and preferences.
5. **Shortcut non-collision:** Global shortcut is `Alt+Shift+N` (avoiding `Alt+N` in `ExpensesPage.tsx`), ignored when `e.defaultPrevented` or focus is in inputs.

---

### Task 1: Backend Models & Settings Preferences Persistence (Go)
- [ ] Add `NotificationPreferences`, `NotificationFeedItem`, `NotificationFeed`, and `AppSettingsProfile.Notifications` in `backend/models/dashboard_settings.go`.
- [ ] Update `DefaultProfile()`, `SaveProfile()`, and `enforceInvariants()` in `backend/services/settings/service.go`.
- [ ] Update `backend/services/settings/service_test.go` and verify `go test`.

### Task 2: Backend Live ERP Alert Aggregator (`Dashboard.GetNotificationFeed`)
- [ ] Implement `GetNotificationFeed()` in `backend/services/dashboard/notifications.go`.
- [ ] Add `backend/services/dashboard/notifications_test.go` and verify `go test`.

### Task 3: Regenerate Wails Bindings & Expose Frontend Service Method
- [ ] Run `wails3 generate bindings` and update `frontend/src/services/dashboard-settings-service.ts` and `frontend/src/lib/app-events.ts`.

### Task 4: Frontend Notification Utilities, Synthesized Sound & `NotificationContext`
- [ ] Create `frontend/src/lib/notifications.ts`, `frontend/src/lib/notification-sound.ts`, `frontend/src/contexts/NotificationContext.tsx`, and `frontend/src/contexts/NotificationContext.test.tsx`.

### Task 5: Premium `AppToaster` & Theme-Synced Toast CSS
- [ ] Update `frontend/src/index.css`, create `frontend/src/components/notifications/AppToaster.tsx`, and wire into `frontend/src/App.tsx`.

### Task 6: Header `NotificationCenter` Popover Component
- [ ] Create `frontend/src/components/notifications/NotificationCenter.tsx` and `frontend/src/components/notifications/NotificationCenter.test.tsx`.

### Task 7: `NotificationSettingsCard` & AppShell / Shortcuts / Command Palette Integration
- [ ] Create `frontend/src/components/settings/NotificationSettingsCard.tsx` and `NotificationSettingsCard.test.tsx`.
- [ ] Integrate into `SettingsPage.tsx`, `AppShell.tsx`, `CommandPaletteDialog.tsx`, and `KeyboardShortcutsDialog.tsx`.

### Task 8: Full Verification Suite
- [ ] Run Go tests, `npm run type-check`, `npm test`, and `npm run build`.
