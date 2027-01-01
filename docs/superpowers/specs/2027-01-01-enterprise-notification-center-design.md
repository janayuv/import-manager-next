# Enterprise Notification Center (Option 2) Design

## 1. Intent & Goals
Upgrade **Import Manager Next** from default unstyled `sonner` toasts and scattered badges into a unified, desktop-ERP-grade notification system:
- **Cohesive Visual Craft:** Theme-synced toasts (`AppToaster`) matching both **Default ERP Slate** and **Industrial Steel** themes in **Light & Dark** modes.
- **Zero Missed Context:** Automatically capture all existing `toast.*` calls into a reviewable per-user/per-company **Activity** log with one-click **Copy Error**, without rewriting existing call sites.
- **Unified Action Alerts:** A single header **Notification Center (Bell)** powered by one fast, read-only Go aggregator (`Dashboard.GetNotificationFeed()`) covering Overdue ETAs, Overdue Insurance, Tally Push failures (Vouchers, Expenses & Payments), Pending Email AI proposals, Expiring RoDTEP scrips, Missing BOE/Expenses, Backup health, and Workflow/SLA alerts.
- **Operator Controls:** Quiet Mode (Do Not Disturb), configurable toast position, compact density, hover-pause progress bar, optional Web Audio chime, and per-category mutes — saved inside existing `AppSettingsProfile` JSON in SQLCipher (**zero DB schema migrations**).

### Non-Goals & Anti-Goals
- No new SQLite tables or schema migrations (zero mobile sync impact).
- No native Windows Action Center OS toasts.
- Never silence `error`, `warning`, or `loading` toasts during Quiet Mode, never leak session toast history across users/companies, and never link read-only users to restricted admin/write routes.

---

## 2. Approaches Considered
1. **Option 1 — Frontend-only Toast & Bell Suite:** Polls multiple existing endpoints from the header and keeps preferences only in `localStorage`. Misses Tally failures and RoDTEP expiry and lacks SQLCipher persistence.
2. **Option 2 — Hybrid Enterprise Notification Center (Selected):** Combines the full frontend Toast & Bell suite with one lightweight, zero-migration Go aggregator (`Dashboard.GetNotificationFeed()`) and persists `NotificationPreferences` inside `AppSettingsProfile` in SQLCipher.
3. **Option 3 — Persistent Event Table + Native OS Toasts:** Adds new DB tables and Windows toast infrastructure, increasing migration and packaging risk.

Option 2 delivers complete ERP alert coverage and SQLCipher-backed preferences with minimal surface area and zero schema-migration risk.

---

## 3. Architecture & Contracts

### Backend (Go — Zero Schema Migrations)
1. **Models (`backend/models/dashboard_settings.go`):**
   - `NotificationPreferences`: `position` (`top-right` | `bottom-right` | `top-center` | `bottom-center`), `quietMode`, `soundEnabled`, `showProgressBar`, `compactMode`, `mutedCategories`.
   - `AppSettingsProfile.Notifications *NotificationPreferences` (`json:"notifications,omitempty"`).
   - `NotificationFeedItem` & `NotificationFeed` structs.
2. **Settings Persistence (`backend/services/settings/service.go`):**
   - `DefaultProfile()` populates default notification preferences (`top-right`, `ShowProgressBar: true`).
   - `SaveProfile()` preserves existing DB `Notifications` when a caller passes `nil`, and `enforceInvariants()` validates allowed positions and deduplicates/filters `MutedCategories` against the 8 canonical categories.
3. **Live Alert Aggregator (`backend/services/dashboard/notifications.go` → `GetNotificationFeed()`):**
   - Enforces `security.PermDataRead` via non-idle-extending `RequirePermission` (`Peek`) and gates privileged items on `backup.create`, `automation.ops_center`, `automation.view`, `automation.mutate`, and `data.write`.
   - Aggregates 8 canonical categories:
     1. `shipments`: Overdue ETAs → `/transit-shipments`
     2. `insurance`: Overdue Open Cover Insurance policies → `/shipments?insuranceFilter=overdue`
     3. `tally`: Active-lock ranked Tally `FAILED`/`INCIDENT`/`UNKNOWN` rows across Vouchers (`/tally-push`), Expenses (`/tally-expenses`), and Payments (`/payments`)
     4. `gmail`: Pending Email AI Inbox proposals (`PENDING_REVIEW` + `NEEDS_MASTER_DATA`) → `/gmail-agent`
     5. `rodtep`: Active RoDTEP scrips expiring ≤30d (`critical` if ≤7d) with `confirmed_balance_paise > 0` → `/rodtep`
     6. `customs`: Missing BOE (`/boe-entry` for `data.write`, `/boe` for read-only) & Delivered missing expenses (`/expenses`)
     7. `backup` (`backup.create`): Mirrors `backup.Service.GetBackupHealth()` → `/database`
     8. `operations`: SLA-breached exceptions (`automation.ops_center` → `/admin/operations-center`) and up to 10 newest unacknowledged `automation_stability_alert` rows (`automation.view` → `/admin/automation-rules`, inline Acknowledge for `automation.mutate` / `automation.ops_center`).

### Frontend (React 19 + Tailwind CSS v4 + Sonner + Radix Popover)
- `NotificationProvider` (`frontend/src/contexts/NotificationContext.tsx`):
  - Captures all existing `toast.*` calls via `useSonner()` (guarded for mocked test environments) into per-user/company `localStorage` Activity (max 60 items, cleared on logout/idle timeout via `session-cleanup.ts`).
  - Tracks acknowledged live alert fingerprints per user/company (preserved across idle timeout).
  - Enforces Quiet Mode (`info`/`success`/`default` suppressed while `error`/`warning`/`loading` and preview toasts remain visible), plays throttled Web Audio chime when enabled, and refreshes live feed on mount, Wails `gmail:*` events, `app-events`, 30s-throttled focus, and 90s visible polling.
- `AppToaster` (`frontend/src/components/notifications/AppToaster.tsx`) + CSS tokens (`frontend/src/index.css`): Theme-synced cards with 3.5px left accent stripe, Lucide icons, hover-pause progress bar, compact mode, and zero-flicker Quiet Mode CSS rule.
- `NotificationCenter` (`frontend/src/components/notifications/NotificationCenter.tsx`): Header Bell popover with Action Alerts / Activity tabs, severity filters, Copy Error button, inline Acknowledge, Quick Settings view, and deep links.
- `NotificationSettingsCard` (`frontend/src/components/settings/NotificationSettingsCard.tsx`) in `SettingsPage.tsx`: Immediate save via `NotificationContext` (SQLCipher for `data.write`, local per-user for read-only), Preview Toast, Test Chime, and 8 Category Mute chips.
- Global shortcut `Alt+Shift+N` (avoiding `Alt+N` in `ExpensesPage.tsx`), Command Palette entries, and `KeyboardShortcutsDialog` entry.
