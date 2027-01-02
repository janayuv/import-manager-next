# Changelog

All notable changes to **Import Manager** are documented in this file.

## [2.28.1] - 2027-01-02

### Fixed
- **Bootstrap Migration Test (`bootstrap_test.go`)**:
  - Updated `TestFullBootstrapAndShutdownWithSQLCipher` expected migration version and count from `45` to `46` to match Migration `0046_monthly_expense_report.sql`.

## [2.28.0] - 2027-01-02

### Added
- **Monthly Expense Report (`/reports/monthly-expenses`)**:
  - Added Migration `0046` (`monthly_expense_ledger_mappings`, `monthly_expense_period_meta`, `monthly_expense_export_entries`) with FK delete-protection trigger on `expense_types`.
  - Added `GetMonthlyExpenseReport` on `reports.Service` with integer-paise aggregation across `gross`/`basic`/`net`, `invoice_date`/`delivery_date`, and `billing_party`/`service_provider` CHA attribution modes, rolling multi-month `Analysis` comparison, deterministic + customizable ledger mapping, optional monthly `Sales`/`Remarks`/`Export Clearance` inputs, and exact reconciliation verification.
  - Added `MonthlyExpenseReportPage.tsx` with Recharts trend visualization, `Analysis` & dynamic per-provider breakdown tabs, `Ledger Mapping` dialog, `Optional Inputs` dialog, and formula-driven multi-sheet `.xlsx` export (`monthly-expense-export.ts`).

## [2.27.1] - 2027-01-02

### Changed
- **Expense Lines Grid (`ExpenseLinesGrid.tsx`, `AmountCalculatorPopover.tsx`, `ExpensesPage.tsx`)**:
  - Removed the per-line `Remarks` column and input from the expense lines entry grid (while keeping Invoice Remarks and backend `remarks` compatibility intact).
  - Removed the `Apply + Note` calculator popover button that wrote into line remarks, and moved the `Enter` on last row shortcut to the `TDS %` input.

## [2.27.0] - 2027-01-02

### Added
- **Classic Desktop 2-Row Top Menu Bar (`TopMenuBar.tsx`, `nav-config.ts`, `AppShell.tsx`)**:
  - Replaced the permanent `256px` left sidebar with a 2-row desktop header (`40px` utility bar + `36px` module menu bar) to recover full horizontal width for wide ERP tables and multi-field forms on laptop screens, while retaining the slide-over drawer on mobile (`< 768px`).
  - Added hover-switch dropdowns, keyboard navigation (`Escape`, `ArrowLeft`/`ArrowRight`, `ArrowUp`/`ArrowDown`), permission-filtered multi-column `Admin` menu (*Data & System*, *Automation & Ops*, *Security & Diagnostics*), live Email AI & Overdue Insurance badge rollup on `Import Shipment`, and a header Account menu (`Updates`, `Shortcuts`, `Sign Out`).
- **Laptop Compact Density Mode (`AppShell.tsx`, `index.css`)**:
  - Added a `Compact` / `Comfortable` density toggle (`Ctrl+B`, persisted in `localStorage` under `im_ui_density` and defaulting to `compact` on viewports `<= 1440px`) that tightens `<main>` padding, table cell padding, inputs, and `.ui-page-stack` spacing.

### Changed
- Tightened `<main>` workspace padding, slimmed `AppStatusBar` to `h-6`, and updated the `Ctrl + B` shortcut description in `KeyboardShortcutsDialog.tsx`.

## [2.26.0] - 2027-01-02

### Added
- **Shipment Clearance & Closure Wizard — Step 7: Tally Prime Push (`shipment_wizard`, `StepTallyPrimePanel.tsx`, `ShipmentWizardPage.tsx`)**:
  - Upgraded the wizard from 7 to 8 milestones by adding **Step 7: Tally Prime Push** before **Step 8: All Done — Freeze**.
  - Added `StepTallyPrimePanel.tsx` reusing `TallyVoucherPreviewDialog`, `TallyExpensePreviewDialog`, and `TallyBatchExpensePreviewDialog` for shipment Purchase/BOE vouchers and Expense Bills/CHA Reimbursements (preserving cross-shipment CHA ordering, empty/ineligible guidance links to Step 4 & Step 6, and `tally.push` RBAC).
  - Added live backend reconciliation in `shipment_wizard/service.go` for `TALLY_SHIPMENT_VOUCHERS` and `TALLY_EXPENSE_VOUCHERS` from `tally_voucher_logs` and `tally_expense_logs`, including automatic `BLOCKED` status & reasons on `UNKNOWN`/`INCIDENT` and Freeze Readiness integration.

### Changed
- **Removed Payment from Shipment Clearance & Closure Wizard**:
  - Retired `SUPPLIER_PAYMENT` from canonical wizard activities (automatically soft-deleted for existing workflows) and removed the Step 1 `Supplier Payment (Informational)` card, `WizardPaymentRef` / supplier payment summary fields, and Tally Payment Vouchers from the wizard.

## [2.25.2] - 2027-01-02

### Fixed
- **Prevent Duplicate Active BOE Duty Calculations (`0045_boe_calculations_active_unique.sql`, `boe_entry/service.go`, `recycle_bin/service.go`, `BOEEntryPage.tsx`)**:
  - Added Migration `0045` to re-point attachments from older duplicate active `boe_calculations` rows to the surviving row per `shipment_id`, soft-delete duplicates (`deleted_by = 'migration_0045_dedup'`), and enforce a partial unique index `idx_boe_calculations_active_shipment` on `boe_calculations(shipment_id) WHERE deleted_at IS NULL`.
  - Updated `SaveCalculation` to upsert into an existing active calculation for the same `shipment_id` whenever `params.ID` is omitted (both before RoDTEP checks and inside the save transaction).
  - Synced `saved.id`, `saved.status`, and `saved.boeId` immediately into `BOEEntryPage` state after `saveCalculation` and added a `savingRef` double-submit guard so repeated saves update the existing record instead of creating duplicates.
  - Added `boe_calculations` restore-conflict detection in `RecycleBin.InspectDeletedRecord` when an active calculation already exists for the shipment.
- **Backup Schedule Timezone Error on Windows Production Builds (`backup/cron.go`, `DatabaseBackupsPage.tsx`)**:
  - Imported `_ "time/tzdata"` in `backend/services/backup/cron.go` so Go's embedded IANA timezone database is bundled into `-trimpath` Windows production binaries, fixing `unknown time zone Asia/Kolkata` and `Asia/Calcutta` errors when creating or running backup schedules.
  - Normalized legacy `Asia/Calcutta` browser/WebView2 timezone detection to `Asia/Kolkata` in `DatabaseBackupsPage.tsx` while preserving any existing schedule timezone in the selector.

## [2.25.1] - 2027-01-02

### Fixed
- **Notification Settings Persistence & UI Reliability (`NotificationContext.tsx`, `SettingsPage.tsx`, `ThemeContext.tsx`, `notification-sound.ts`, `index.css`)**:
  - Fixed `SettingsPage.tsx` overwriting saved notification preferences with a stale mount-time snapshot when clicking **Save Settings** or changing **Theme Preset** / **Color Mode**.
  - Serialized and coalesced `settingsService.saveProfile` writes in `NotificationContext.tsx` with synchronous ref updates and optimistic `ThemeContext` sync so rapid consecutive toggles (switches and category mutes) never revert each other, and protected read-only (`viewer`) local edits from being overwritten during session/profile hydration.
  - Resumed suspended `AudioContext` instances in `playNotificationChime()` for reliable chime playback, increased dark-mode toast close-button CSS specificity over Sonner's runtime styles, and updated `frontend/e2e/wails-mocks.mjs` with stateful profile/notification mocks.

## [2.25.0] - 2027-01-02

### Added
- **Enterprise Notification Center & Theme-Synced Toasts**:
  - Added theme-synced `AppToaster` (`frontend/src/components/notifications/AppToaster.tsx`, `frontend/src/index.css`) matched to both Default ERP Slate and Industrial Steel themes across Light and Dark modes, featuring semantic left accent stripes, Lucide icon badges, selectable text, hover-pause countdown progress bars, compact density mode, and zero-flicker Quiet Mode suppression.
  - Added a unified header **Notification Center** (`Alt+Shift+N` shortcut + Command Palette actions) with **Action Alerts** and **Activity** tabs, live unread/critical pulse badge, severity filter chips, automatic session toast capture with one-click **Copy Error**, inline **Acknowledge** for workflow stability alerts, and inline **Quick Settings**.
  - Added a single permission-aware live ERP alert aggregator (`Dashboard.GetNotificationFeed`, allowlisted in `readonly_guard_dev.go`) covering Overdue ETAs, Overdue Open Cover Marine Insurance, active-lock ranked Tally Push issues (Vouchers, Expenses & Payments), Pending Email AI proposals, Expiring RoDTEP scrips, Missing BOE/Expenses, Backup health, and Workflow SLA/Stability alerts.
  - Added SQLCipher-persisted `NotificationPreferences` inside `AppSettingsProfile` (zero database schema migrations) with a **Notifications & Alerts** card in `SettingsPage.tsx` (Toast Position, Quiet Mode, synthesized Web Audio Alert Chime with Test button, Preview Toast, and 8 Category Mute toggles).

## [2.24.1] - 2027-01-01

### Fixed
- **Release Workflow Go Test Timeout (`.github/workflows/release.yml`)**:
  - Added `-timeout 30m` to `go test` in the **Run Go Test Suite** step so `backend/services/backup` (which exceeds Go's default 10m timeout on `windows-latest` runners) completes cleanly during tagged releases.

## [2.24.0] - 2026-12-31

### Added
- **Multi-Company Backup Isolation & Restore Company Guard**:
  - Added tamper-proof `company_profile` inspection inside decrypted `IMBK2`/`IMBK1` payloads (`backend/database/transactions/attached_copy.go`, `backend/services/backup/service.go`) so dry-run reports `MATCH`, `MISMATCH`, or `LEGACY_UNTAGGED` and live restore blocks wrong-company overwrites (`COMPANY_MISMATCH`) unless an explicit admin recovery override (`allowCompanyMismatch` + active company short-code confirmation) is provided.
  - Isolated local backups into per-company subdirectories (`<backupsDir>/<SHORTCODE>/`) with company-prefixed filenames (`<SHORTCODE>_backup_...`, `<SHORTCODE>_sched_<id>_...`, `safety_backup_<SHORTCODE>_...`, `pre_update_<SHORTCODE>_...`).
  - Isolated Google Drive backups into per-company subfolders (`ImportManagerBackups/<SHORTCODE>/`) with independent 30-file retention per company (`backend/services/google_drive/service.go`).
  - Added an **Active Company** banner, company-match status badges with one-click company switching on mismatch, and a mandatory **Confirm Live Database Restore** dialog with short-code override in `DatabaseBackupsPage.tsx`.

### Fixed
- **Persisted Active Company Mount on Startup (`backend/app/bootstrap/bootstrap.go`)**:
  - Mounted the persisted `activeCompanyId` database from `companies_registry.json` during `bootstrap.Initialize` when it differs from the default database path, ensuring secondary companies open their own database immediately upon app restart.

## [2.23.3] - 2026-12-29

### Fixed
- **Payments & Annexure Generator — Exclude Sample / Non-Payment Shipments**:
  - Reused the Monthly Import Report's tri-state exclusion rules (`payment_report_excluded` and `monthly_import_excluded_categories`) via a shared `backend/repositories/payment_exclusion.go` helper so `Sample`, `FOC`, manually excluded, and `cancelled` shipments are omitted by default from `ListInvoicePaymentCandidates` and `GetFEMAPaymentAgingMonitor` while preserving `payment_report_excluded = 0` paid sample overrides.
  - Added `ListInvoicePaymentCandidatesWithOptions` (allowlisted in `readonly_guard_dev.go` with updated Wails bindings) and **"Show excluded / Sample shipments"** toggles in `ProcessPaymentDialog` (Multi-Invoice and Individual Invoice tabs) with category/exclusion badges, `Select All` / `Auto-Allocate` guards, and toggle-off selection pruning, with Go and Vitest coverage.

## [2.23.2] - 2026-12-29

### Fixed
- **Expenses Entry — Exclude Frozen Shipments**:
  - Filtered frozen shipments (`isFrozen === true`) out of the Shipment selector in **New Expense Invoice** (both Single Invoice and Multi-Provider Batch modes) and the **Bulk CSV Import** target shipment dropdown while keeping frozen shipments selectable in read-only ledger/itemized filter dropdowns for historical lookup.
  - Guarded `?shipmentId=` URL preselection, `Restore Draft` recovery (falling back to an active shipment with a warning toast if the draft's shipment was frozen), and Single/Batch submit actions against frozen shipments, with Vitest coverage in `ExpensesReports.test.tsx`.

## [2.23.1] - 2026-12-29

### Fixed
- **Payments & Annexure Generator UX, Dark Mode & Delete Confirmations**:
  - Added Radix `AlertDialog` delete confirmations before removing remittance attachments from disk (`PaymentDetailDrawer`) or deleting corporate AD bank accounts (`PaymentsPage`), with unit test coverage.
  - Replaced hardcoded light-only surfaces and badge colors (`bg-white` on Budget/Strategy fields, `bg-*-50` banners/badges) across `PaymentsPage`, `ProcessPaymentDialog`, `PaymentDetailDrawer`, `FEMAAgingTab`, and `ForexGainLossTab` with design-system semantic tokens and `Badge` variants (`success`, `warning`, `info`, `destructive`, `secondary`) for full dark-mode readability.
  - Improved accessibility and layout across Payments dialogs: added `aria-label` on icon-only buttons and inline table controls, linked `<Label htmlFor>` to input/select `id`s, separated the status badge from the `PaymentDetailDrawer` heading, shortened the clipped UTR placeholder, pinned `ProcessPaymentDialog` footer actions at `1366×768`, and fixed table/badge wrapping and annexure horizontal scroll containment.
  - Updated `frontend/e2e/wails-mocks.mjs` with Phase 1A–4 payment/Tally RPC mocks and `payment.approve` / `tally.push` permissions.

## [2.23.0] - 2026-12-28

### Added
- **Payments & Annexure Generator Overhaul (`0043_payments_integrity_and_batches.sql`, `0044_payments_phase4_compliance_and_tally.sql`)**:
  - **Derived Ledger & FY Voucher Numbering**: Rebuilt payment/PO/invoice balance tracking from `payment_allocations JOIN payments` (`DRAFT`/`PROCESSED` reserve balances), added `payment_voucher_counters` (`PAY/YY-YY/0001`), `ADVANCE_ADJUSTMENT` zero-cash payment type, strict server-side supplier/currency (`EUR/EURO`, `KRW/JPY`) guards, and nullable `inr_equivalent` (leaving legacy non-INR `fx=1.0` blank).
  - **RBAC, Multi-AD Bank Accounts & Lifecycle**: Added dedicated `payment.approve` permission, `company_bank_accounts` manager (supporting multiple AD banks such as Shinhan Bank, KEB Hana Bank, Citi Bank with `tally_ledger_name` and `ad_code`), Draft/Confirm/Cancel lifecycle, same-AD-bank mismatch warning between advance and balance payments, CBIC rate hint vs confirmed bank FX rate, and currency-grouped KPI summaries.
  - **Approval Annexures & Monthly Approval Batches**: Upgraded ExcelJS (live `SUM()` formulas, Draft banners, `KRW`/`JPY` formatting) and jsPDF (company logo, IEC/GSTIN/PAN, overflow-safe wrapping, `Page X of Y` footers) annexures with currency-aware amount-in-words, added multi-supplier Monthly Approval Batch (`MAB/YY-YY/0001`) creation directly from the **Monthly Import Report**, and added an optional Page 1 AD Bank Remittance Covering Sheet (RBI Purpose Code `S0101`/`S0102`/`S0103`, charges bearer `OUR`/`SHA`/`BEN`, zero reference to abolished Form A1).
  - **Treasury UX & Remittance Documents**: Extracted `ProcessPaymentDialog` (beneficiary Missing SWIFT warning, currency-lock pills, 4 allocation strategies) and `PaymentDetailDrawer` (sandboxed remittance attachments including `FORM_145_146`), plus status/currency/date-preset filters and Payment Register Excel export (with optional Realized FX columns).
  - **Realized Forex Gain/Loss & Oct 2026 FEMA Aging Monitor**: Added `ForexGainLossTab` comparing confirmed bank FX rates against latest `boe_calculations` booking rates, and `FEMAAgingTab` tracking unpaid import invoices against supplier contract due dates and AD bank extended due dates alongside open PO advances.
  - **Tally Prime Payment Voucher Integration**: Added `tally_payment_logs` and `PreviewPaymentVoucher` / `ExportPaymentVoucherXML` / `PushPaymentVoucher` building balanced whole-INR Accounting-mode `Payment` vouchers (Supplier `Agst Ref`/`Advance`, Realized Forex Gain/Loss, Bank Charges, AD Bank ledger) gated by `tally.push`, `LivePushEnabled`, `TallyLockDate`, and idempotency locks.

### Fixed
- Loaded PO milestones in `ListPurchaseOrders` and auto-resolved blank `po_milestone_id`, preventing unrecorded PO advances, double-paid balances, and stuck `PARTIALLY_PAID` / `OVER_INVOICED` reconciliation states.
- Updated `DeletePurchaseOrder` and Gmail Agent retry idempotency to ignore `CANCELLED` payments.
- Updated `readonly_guard_dev.go` / `readonly_guard_test.go` for new Tally Payment RPC methods, `bootstrap_test.go` to v44, and `shipment_wizard/wizard_test.go` for draft balance reservation.

## [2.22.1] - 2026-12-27

### Fixed
- **Tally Expense Live Duplicate Check (Check 5) & Match Scan (`backend/services/tally/expense_safety.go`, `expense_service.go`, `backend/models/tally.go`)**:
  - Tightened `CheckExpenseLiveDuplicateAndAdopt` to match existing service provider invoice numbers in Tally whether entered with `/DD.MM.YY`, bare without a date suffix, or with alternate date formats/separators, while preserving boundary and `/TDS` guards so distinct invoices (e.g., `500` vs `5000` or `500/2`), other service providers, and shared CHA reimbursement invoices (`377A`) never falsely block.
  - Extended Check 5 and `ScanTallyExpenseMatches` to also inspect voucher `<REFERENCE>` on Credit party lines (catching non-bill-wise ledgers) and to scan `Purchase`-family voucher types in addition to `Journal`-family voucher types.
  - Added Check 4 `NEW` pending-bill fallback matching on the service provider ledger so bare/alternate-date pending bills in Tally still block even when Check 5 is disabled.

## [2.22.0] - 2026-12-25

### Added
- **Monthly Import Report (`0041_shipment_report_description.sql`, `backend/services/reports/monthly_imports.go`, `frontend/src/lib/monthly-import-export.ts`, `frontend/src/pages/MonthlyImportReportPage.tsx`)**:
  - Added **Expenses & Reports → Monthly Import Report** (`/reports/monthly-imports`) reporting all non-cancelled shipments whose goods reached our premises (factory or warehouse) in the selected month, treating warehouse receipts (`route_type='WAREHOUSE'` with `gate_in_date`) as delivered in the month they entered the warehouse and using `MAX` container arrival date for multi-container shipments.
  - Surfaced arrived shipments lacking a usable receipt date in a `MissingDate` warning banner without failing the report.
  - Added nullable `shipments.report_description` with inline audited editing (permitted on frozen shipments for `data.write` users) and unconfirmed fallback suggestions (`latest supplier description → max 3 distinct item descriptions → goods_category`) with a pre-export confirmation warning.
  - Built an exact-format 2-sheet ExcelJS exporter (`Annexure` + `Summary`) with live `SUMIFS`/`SUMIF` formulas, `EUR → EURO` workbook mapping, `KRW/USD/EURO` currency ordering, UTC-safe `DD-MM-YYYY` dates, and A4 print setup (full-month export independent of screen filters).
  - Added **Sample / Non-Payment Material Exclusion Controls (`0042_shipment_payment_report_exclusion.sql`)** with configurable auto-excluded goods categories (`Sample`, `FOC`, etc.), per-shipment audited manual Exclude/Restore (permitted on frozen shipments), and an on-screen `Excluded` audit tab (never included in Summary totals or Excel export).

## [2.21.0] - 2026-12-21

### Added
- **Tally Safety Check Toggles (`0040_tally_safety_check_toggles.sql`, `backend/services/tally/`, `frontend/src/pages/TallyMappingPage.tsx`)**:
  - Added `live_duplicate_check_enabled` (Check 5) and `ai_firewall_enabled` (Check 6) settings (default enabled) with switches in **Tally Name Mapping → Connection & Settings**, allowing operators to disable full-FY Tally duplicate scans or the Compliance & AI Firewall without blocking live push (local push lock and live bill-wise checks remain active).
  - Hid `TallyAIFirewallPanel` in Shipment and Expense Voucher Preview dialogs and disabled the Strict-block toggle when Check 6 is disabled.

### Fixed
- **Tally Expense Voucher Preview Warnings & Pending-Bill Lookup (`backend/services/tally/client.go`, `expense_mapper.go`, `expense_service.go`, `frontend/src/components/tally/`)**:
  - Scoped `FetchPendingBills` TDL query by `<CHILDOF>` ledger instead of `<BELONGSTO>Yes</BELONGSTO>`, split preview probe (`2.5s`) and pending-bill (`5s`) timeouts, surfaced exact offline/lookup-failure reasons in preview warnings and `AUTO Ref Resolution`, and suppressed advance warnings when bill-by-bill is off or the vendor ledger is unmapped.
  - Silently refreshed offline previews in `TallyExpensePreviewDialog` and `TallyBatchExpensePreviewDialog` after `Run Safety Check` succeeds live while preserving operator edits.
  - Raised the minimum read-timeout floor in `FetchJournalVouchersInFY` from `10s` to `30s` to reduce Check 5 full-FY journal scan timeouts on large Tally companies.

## [2.20.2] - 2026-12-21

### Fixed
- **Tally Voucher Push — Warehouse Delivery Eligibility (`backend/services/tally/mapper.go`, `service.go`, `safety.go`, `frontend/src/components/tally/TallyVoucherPreviewDialog.tsx`)**:
  - Updated `IsShipmentDeliveryDone` and `EvaluateEligibilityWithDelivery` to treat `IN_WAREHOUSE` containers as delivered (our own premises) in the Shipment Voucher Queue, preview, XML export, and live push checks, while keeping shipments with any `PENDING` or `IN_TRANSIT` container at `Awaiting Delivery`.

## [2.20.1] - 2026-12-20

### Fixed
- **AI Insight JSON Hardening (`backend/services/ai/client.go`, `service.go`)**:
  - Repaired unescaped control characters (`\n`, `\r`, `\t`, `< 0x20`) inside JSON strings and trailing commas in `extractJSONPayload`, isolated balanced JSON objects from surrounding prose or code fences, increased `generateInsightBrief` max tokens to `2048`, and tightened the Executive Briefing RFC 8259 JSON prompt.
- **Dashboard Pre-Arrival Filter (`backend/services/dashboard/service.go`)**:
  - Restricted `ArrivingThisWeek` and `OverdueETACount` strictly to pre-arrival statuses (`docs-rcvd`, `docu-received`, `in-transit`) with no delivery, vessel discharge, or customs OOC date so `READY-DLY` and `CUSTOMS-CLEARANCE` shipments do not appear as incoming arrivals.

## [2.20.0] - 2026-12-20

### Added
- **2-Tab Executive Dashboard Command Center (`Daily Action Desk` + `Executive Analytics`)**:
  - Split Dashboard into a default `Daily Action Desk` tab focused on immediate operational queues and an `Executive Analytics` tab for FY financial charts and reporting.
  - Added real-SQL `Dashboard.GetActionQueues()` backend endpoint (no pagination truncation) powering **Arriving This Week** (with overdue ETAs pinned first), **Delivered · Missing Expense Bills**, and **BOE Completed · Delivery Pending** (reusing the exact 3-branch BOE-finalized rule).
  - Integrated Tally Prime pending queues with exact module parity: **Expense Bills Pending Tally Push** and **BOE Voucher & Purchase Invoice Pending Tally Push** with separate status pills, `All` / `BOE Voucher` / `Purchase Invoice` sub-filters, searchable queue table, and 1-click record deep links.
  - Added **Inline Ask AI Command Bar** (English/Tamil), quick prompt chips, per-queue contextual **Ask AI** buttons via the new `open-copilot` app-action event bus into `CopilotDrawer`, and an enriched **AI Daily Priority Digest** with AI-disabled Settings CTA.
  - Added Operational Pulse Strip showing Email AI Inbox pending count, overdue insurance / RoDTEP credit posture, and permission-guarded backup status.

### Fixed
- **Dashboard Analytics & Accuracy**:
  - Upgraded `Expenses & Vol` trend chart to a dual Y-axis `ComposedChart` (left INR expenses, right shipment count).
  - Fixed Top Suppliers `% share` calculation to use total assessable import value (`totalImportValueInr`) instead of the Top-10 subset sum.
  - Cleared stale AI briefings when switching Financial Year and scoped transit telemetry to avoid mixing all-time delays into historical FY views.
  - Added **Show all / Show fewer** expansion to `SuggestionsPanel` when more than 6 suggestions exist.
  - Added permission guards on Dashboard links to `BOE Entry`, `System Health`, and `Backups Console`, and replaced the duplicate Workflow Health KPI card with `Tally & Email AI Queue`.
  - Standardized `OverdueETACount` on local IST date and propagated dynamic `policyReminderDays` into overdue insurance alert titles and suggestions.

## [2.19.1] - 2026-12-20

### Fixed
- **Ask Import Manager — Google Gemini `thoughtSignature` & Parallel Tool Calls (`tool_calling.go`)**:
  - Preserved opaque `thoughtSignature` tokens on Gemini `functionCall` parts across multi-round tool execution (with `thought_signature` snake_case fallback and `thought: true` reasoning filtering) to resolve HTTP 400 `Function call is missing a thought_signature in functionCall parts` errors on Gemini 2.5 / Gemini 3 thinking models.
  - Coalesced consecutive `tool` responses into a single Gemini `role: "user"` turn with multiple `functionResponse` parts for parallel function calls.

### Changed
- **Frontend Dependencies**: Upgraded `jspdf` (`4.2.1`), `dompurify` (`3.5.1`), and `ws` (`8.23.4`).

## [2.19.0] - 2026-12-20

### Added
- **AI Infrastructure, Usage Ledger & Local Provider (`0036_ai_usage_ledger.sql`)**:
  - Added per-task model routing, `ai_usage_ledger` call/token tracking, Local AI provider support (`Ollama` / `LM Studio`), OpenRouter `supported_parameters` tool-capability detection, `<UNTRUSTED_*>` prompt-injection sanitizer, and restore-in-progress guards.
- **Tally Prime & GST/TDS AI Autopilot (`0037_tally_ai_autopilot.sql`)**:
  - Added Check 2 hard `BOE_IGST_DRIFT` blocker, unified GSTIN supply-type resolution check, Check 6 AI Pre-Push Firewall (deterministic + cached AI + optional strict high-risk block + non-blocking `AI_LAYER_SKIPPED` fallback), AI Ledger/Group Mapping Suggestions, and Tally Error Doctor, releasing service mutexes during LLM calls so Tally screens remain responsive.
- **"Ask Import Manager" Live ERP AI Copilot (`0038_ai_copilot_chat.sql`)**:
  - Added Copilot drawer UI (`Ctrl+Shift+K` shortcut and header "Ask AI" button) backed by 12 strict read-only parameterized Go tools, streaming tool-calling orchestrator (OpenAI/Gemini/Anthropic native + `:free` JSON fallback with single-model pinning), isolated daily Copilot quota, company-switch state reset, and DOMPurify markdown/table/chart blocks.
- **Gmail AI Agent 2.0 & Self-Learning Vendor Memory (`0039_gmail_agent_v2_and_vendor_memory.sql`)**:
  - Rebuilt `gmail_agent_proposals` with attachment-anchored multi-proposal identity (`UNIQUE(email_id, source_attachment_key)` with pre-upgrade `'EMAIL_SHIPMENT'` backfill), whole-word per-attachment triage (ignoring small inline/signature images and preserving commercial invoices in mixed bundles), and 5 v2 pipelines (`STAGE_EXPENSE_BILL` with server-side Go GST/TDS + ±₹1 GSTR-2B mismatch guard, `STAGE_BOE` with pre-flight shipment checks & idempotent retry, `STAGE_PAYMENT` via `payment_po.Service` with FX validation & retry idempotency, `ATTACH_COMPLIANCE_DOC` into `boe_attachments`, and `DRAFT_CUSTOMS_REPLY`).
  - Added durable PDF persistence before encrypted payload wipe, per-proposal double-approve locking, and Self-Learning Vendor Memory (`EXPENSE_TYPE_ALIAS` Go post-processing, structural rule promotion, and Vendor Memory management dialog).

## [2.18.1] - 2026-12-20

### Fixed & Added
- **Delivery Reset to In-Transit, Update Delivery Date & BOE Finalization Gate**:
  - Added atomic **Reset to In-Transit** (`ResetDelivery` / `RESET_DELIVERY`) across Step 5 (`StepDeliveryWarehousePanel`), `ShipmentsPage` Quick Delivery, and `ContainerMovementDialog`, available even before BOE finalization to revert wrongly recorded deliveries back to `in-transit` and containers to `PENDING`, plus fixed stale `factoryDeliveryDate` preservation on shipment edit.
  - Added an explicit **Update Delivery Date** (`UPDATE_DELIVERY_DATE`) mode in Step 5 for delivered shipments.
  - Enforced **BOE Finalized** gating (`IsBOEFinalized`) in both UI and backend (`shipment.Service` and `shipment_wizard.Service`) before recording or updating delivery dates, while keeping `MOVE_TO_WAREHOUSE` and `RESET_DELIVERY` available prior to BOE finalization.

## [2.18.0] - 2026-12-19

### Added
- **Expense Conditions, Expected-Expense Checklists & GSTIN Tax Auto-Resolution (`0035_expense_conditions_and_provider_gst.sql`)**:
  - Merged `feat/expense-conditions` including schema migration `v35`, conditional expense rules (`ExpenseConditionsTab`), shipment expected-expense checklists & auto-populated suggested bills (`ShipmentExpenseChecklistCard`), and unified GSTIN-based CGST/SGST/IGST resolution across backend and frontend.

## [2.17.1] - 2026-12-19

### Changed
- **Searchable Shipment Selectors (`ExpensesPage`, `BOEEntryPage`)**:
  - Replaced plain `<Select>` shipment filters in **Import Expenses Ledger** (Expense Invoices & Itemized Expense Details tabs) and the `Shipment *` selector in **BOE Duty Calculation Engine** with `SearchableCombobox` for searching by invoice number, supplier name, incoterm, and BL/AWB.
- **Compact Icon-Only Queue Actions (`TallyPushPage`, `TallyExpensesPage`)**:
  - Converted **Mark Done** and **Preview & Push** buttons in **Tally Voucher Push** and **Expense Vouchers** queue tables to compact icon-only buttons with tooltips and accessible labels so all table columns remain visible.
- **Expense Line Calculator & Clearance Panels**:
  - Added inline `AmountCalculatorPopover` support to `ExpenseLinesGrid` and updated `StepDeliveryExpensesFreezePanels` and `expense-calculator` utilities.

## [2.17.0] - 2026-12-18

### Added
- **Tally Prime By-Shipment Expense Selection, Batch Preview & Direct Push (`/tally-expenses`)**:
  - **By Shipment View (`TallyShipmentExpensesPanel`, `TallyExpensesPage`)**: Added an `All Invoices` / `By Shipment` tab switcher (plus `?shipmentId=` deep-link support) with a searchable shipment selector (`SearchableCombobox`), full unfiltered visibility of all expense invoices linked to the selected shipment, per-row selection & push-scope controls (`Bill + CHA`, `Bill Only`, `CHA Only`), bulk-select legacy exclusion, and inline CHA group ordering warnings (`1 of N` → `N of N`).
  - **Multi-Invoice Batch Preview & Direct Push (`TallyBatchExpensePreviewDialog`, `TallyExpenseVoucherEditor`)**: Extracted a shared voucher editor and added a split-pane batch preview dialog supporting **Apply Date to All** (enforcing `CHAVoucherDate >= BillVoucherDate`), client-side duplicate manual voucher number checks, sequential 5-point pre-flight safety checks, provisional CHA `RefType` locking for push-time `AUTO` re-resolution, live sequential push with confirmation dialog, `UNKNOWN`/`INCIDENT` stop + **Open Single Preview** recovery, **Stop after current**, `Retry Failed` scope recomputation, and Phase 1a sequential **Export Selected XMLs**.

## [2.16.0] - 2026-12-18

### Added
- **Tally Prime Expense Invoice Entry (`Expenses Journal`, CHA Reimbursement, Preview & Safety Gate)**:
  - **Expense Vouchers Queue & Preview (`/tally-expenses`, `TallyExpensesPage`, `TallyExpensePreviewDialog`)**: Dedicated desktop queue for `expense_invoices` with KPI summary cards (`Ready`, `Needs Mapping`, `Finished`, `Attention Needed`, `Drift Detected`), `Hide finished` & `Show legacy` (`expense_go_live_date`) filters, contiguous Clearing Agent (CHA) batch grouping (`CHA <ref> · idx of count`), **Scan Tally & Match** bulk reconciliation (`MANUAL_DONE`), quick **Mark Done** / **Undo Manual**, and two-tab (`Expense Bill` + `CHA Reimbursement`) Excel-style Dr/Cr previews with linked Bill+CHA date/narration, multi-bill-allocation sub-rows, per-allocation `RefType` overrides, **Export Both XMLs**, **Push Both**, and **Retry CHA only**.
  - **Accounting & Multi-Bill XML Engine (`0034_tally_expense_entries.sql`, `expense_mapper.go`, `xml.go`)**: Whole-INR rounding via `money.RoundNearestRupee` guaranteeing `Dr == Cr` by construction, stored GST preservation, multi-`BILLALLOCATIONS.LIST` serialization (`Gross` Cr + `/TDS` Dr on party/CHA ledgers), `AUTO` line/party/CHA reference resolution (`Air` vs `FCL`/`LCL`/`Sea`, `New Ref` vs `Agst Ref (ADD)` on shared CHA bills, `Agst Ref` advance settlement), ledger grouping & allocation merging, and bracket-aware narration templates.
  - **Pre-Flight Safety Gate & Mappings (`expense_safety.go`, `expense_service.go`, `TallyMappingPage`, `TallyAuditLogTab`)**: Purpose-aware Check 4 (`NEW`/`SETTLE`/`ADD`) with live bill re-fetch after `EXPENSE_BILL` push, FY `Journal`-family allocation Check 5 duplicate scan, Service Provider mappings (`lineRefSource`, `tdsLedger`, `narrationTemplate`), mode-aware Expense Type mappings (`shipment_mode COLLATE NOCASE`, `narrationLabel`), `Expense Logs` audit scope, `SetDB` crash recovery on `tally_expense_logs`, active-lock soft-delete guard in `DeleteExpenseInvoice`, `dependency_guard` FK registration, `tally.push` RBAC, and `readonly_guard` coverage.

## [2.14.0] - 2026-12-16

### Added
- **Tally Prime Integration (Invoice Entry, BOE Entry, Safety Gate & Name Mapping)**:
  - **Voucher Preview & Push Gate (`/tally-push`, `TallyPushPage`, `TallyVoucherPreviewDialog`)**: Paginated Shipment Voucher Queue (`10`/`20`/`50`/`100` rows per page, search, status/drift filters, and **Preview for Tally** deep-link from `ReconciledBOEPage`) with Excel-style Accounting (`As Voucher`) previews for **1. Invoice Entry (`Purchase`)** (`round(InvoiceValue × BOEExchangeRate)` via single-round `pkg/finance/money`) and **2. BOE Entry (`Import Purchases`)** (`IGST Receivable (IMPORT)`, `Customs Duty Paid(Raw Matl)`, `Customs Duty Advance` using gross `CustomsDutyTotal`, omitting `0`-INR lines in XML), defaulting Voucher Date to Delivery Date with editable Date, Refs, and KRW/JPY `/100` Narration.
  - **Tally Name Mapping & Settings (`/tally-mapping`, `TallyMappingPage`, `TallyAuditLogTab`)**: Per-company SQLCipher schema (`0032_tally_prime_integration.sql`) storing Tally HTTP URL (loopback & private LAN only), Company GUID lock, Books Lock Date, Voucher/Duty Ledgers, `New Ref`/`Agst Ref` rules, Supplier & Goods Category mappings, read-only Tally master/company sync (`sanitizeTallyXML` stripping `U+0004` / `&#4;` control markers & UTF-16 BOMs), and immutable Push History / Audit Log tab.
  - **Multi-Layer Tally Data Safety**: Create-only XML (`ACTION="Create"`), pre-HTTP `PUSHING` DB lock (`idx_tally_active_push`), `UNKNOWN` timeout recovery + `Verify in Tally`, `INCIDENT` lock on `ALTERED > 0`, 5-point server-side pre-flight checks, Phase 1a (`XML_EXPORTED`) → Phase 1b (`live_push_enabled`, Administrator-only) gate, service-level `BeginDBSwitch`/`SetDB` serialization, `tally.ControlService` RPC facade, `tally.push` RBAC permission, `readonly_guard` coverage, and Recycle Bin / integrity FK dependency registration.

## [2.13.4] - 2026-12-15

### Fixed
- **Full Process-Tree Memory Reporting (`GetProcessTreeMemory`)**: Added Windows descendant process-tree measurement (`import-manager.exe` + `msedgewebview2.exe` children via `CreateToolhelp32Snapshot`, `PROCESS_MEMORY_COUNTERS_EX2` private working set / commit, and `PROCESS_QUERY_LIMITED_INFORMATION` fallback) and surfaced **Total App Memory** (`Backend + WebView2`) with unreadable-process warnings in **System Tools** (`SystemToolsPage`).
- **Memory Manager Concurrency, Idle Watchdog & Sleep WAL Flush**:
  - Removed `Touch()` from `GetMemoryStats()`, added a throttled frontend `useActivityHeartbeat` (`ReportActivity`), and paused **System Tools** polling while the window is hidden (`document.hidden`).
  - Replaced `startWatchdog` respawns with a single lifetime `watchdog()` goroutine using configurable `WatchdogInterval` (default 20 s) so non-aggressive idle trims run once per idle period, and protected shared `db`/`lastActivity` access under mutexes.
  - Added `ForceTrim` for `SystemWillSleep` so database WAL checkpoints are never skipped by `MinTrimInterval`, routed `WindowMinimise` / `LowMemory` through rate-limited `AutoTrim` off the UI/session path, and removed the duplicate `document.hidden` `trimMemory(true)` handler from `AppShell`.

## [2.13.3] - 2026-12-15

### Fixed
- **Email AI Inbox Approved Header Sync & Backfill**: Updated `ApproveProposal` to sync verified/edited header fields (`InvoiceNumber`, `InvoiceDate`, `BLAWBNumber`, `VesselName`, dates, containers, etc.) back into `extracted_json`, and updated `ListProposals` and `loadProposalDetail` to backfill missing `InvoiceNumber` / `BLAWBNumber` from the linked `approved_shipment_id` record so Review Queue cards always display accurate references.
- **Email AI Inbox Duplicate Proposal Warnings & Pending Refresh**: Added `DuplicateWarning` detection (`annotateDuplicateWarnings`) across active proposals sharing the same shipment, Invoice#, or BL/AWB#, surfaced a **`Duplicate`** badge on Review Queue cards and an alert banner in the detail pane (`GmailAgentPage`), and automatically refreshed sibling pending proposals via `refreshOverlappingPendingProposals` when an overlapping proposal is approved.

## [2.13.2] - 2026-12-15

### Fixed
- **Email AI Inbox Container Matching Safeguards**: Prevented container-number fallback matching in `matchExistingShipment` from linking new emails to terminal (`delivered`, `completed`, `finalized`, `closed`, `cancelled`), frozen, or reconciled/`FINAL_COPY`-BOE shipments, or shipments with conflicting BL/AWB, invoice number, or supplier ID; updated `RecheckMasters` to clear and re-evaluate stale `"Matched by Container ..."` proposals that fail these eligibility checks.

## [2.13.1] - 2026-12-13

### Fixed
- **Shipment Wizard `+ Add Expense Bill` Modal & Line Grid**: Widened the Add Expense Bill modal (`max-w-[1380px]`, `min-w-0`) and enforced explicit `min-w-*` column widths and compact numeric padding in `ExpenseLinesGrid` so Basic, CGST, SGST, IGST, TDS%, and Remarks inputs display full values without clipping across desktop viewports.

## [2.13.0] - 2026-12-13

### Security & Data Protection
- **Encryption Key Safety (`GetOrCreateDatabaseKey`)**: Prevented new database key generation when an existing `import_manager.db` file is present on disk and the Windows Credential Manager entry is missing or empty (`ErrDatabaseKeyMissing`), surfacing clear recovery instructions (`IMPORT_MANAGER_DB_KEY`, Credential Manager restore, or `.imbk2` + `ImportIMKey` restore).
- **Audit Log Secret Masking**: Strengthened `audit.Service` masking across write and query paths (`audit_logs` and `user_activity_audit_logs`) to redact nested arrays/JSON strings, context-sensitive `app_settings` / `users` rows, password hashes (`$argon2*`, `$2a$/$2b$/$2y$`), TOTP secrets (`otpauth://`, `totpSecret`, `recoveryCodes`), API keys, and OAuth/Bearer tokens; added matching client-side masking in **Audit Trail** and **User Activity** views (`maskAuditSnapshot`).
- **Database Table Browser (`BrowseTable` & `UpdateTableCell`) Hardening**:
  - Masked protected `app_settings` rows (`auth.*`, `hard_delete_pin`, and sensitive secret/token/hash keys) and `users.password_hash` as `[REDACTED]` in `BrowseTable`, and excluded those fields from `Search` `LIKE` predicates.
  - Blocked server-side `UpdateTableCell` mutations on protected `app_settings` rows and `users`.
  - Fixed `browseAllowlist` typo `"audit_log"` -> `"audit_logs"` with read-time JSON secret redaction applied and accurate Overview table counts.
- **Dev CDP & Live-Audit Isolation**: Gated WebView2 remote debugging (`dev_windows_dev.go`) behind `!production` + explicit `IMPORT_MANAGER_CDP_PORT` bound strictly to `127.0.0.1`; disabled remote debugging in `-tags production` (`dev_windows_prod.go`).

### Bug Fixes
- **Dashboard `"Monthly Import & Customs Duty Trends"` Chart**: Rendered `<Area>` series as direct children of `<AreaChart>` (removing `<React.Fragment>` wrapper and enabling `isAnimationActive={false}`) so both area series and Y-axis domain ticks display reliably with live data.
- **Shipment Wizard OOC / Delivery Date Overwrite Fix**: Keyed `StepBoeFinalCopyPanel` (`initialFinalCopySyncKey`) and `StepDeliveryWarehousePanel` (`prevDeliveryDateRef` / `prevWarehouseNameRef`) effect sync checks so unsaved user edits to OOC date, delivery date, or warehouse name are not overwritten on unrelated state updates.
- **Database Console Lazy Google Drive Listing & Route Error Toasts**: Stopped calling `google_drive.ListBackups` automatically on Database page mount; now lists Drive backups only when Drive is configured/connected and the user opens **Backups & Drive** or clicks Refresh, displaying offline/API failures inline inside the Drive section (`role="alert"`) rather than a sticky toast. Dismissed active `error` toasts automatically upon route navigation (`RouteToastCleanup`).
- **Cold-Import Export Test Timeout**: Lazy-loaded heavy `exceljs` imports so export modules and insurance declaration tests initialize without cold-import timeouts.

### Formatting, Localization & Layout
- **INR vs. Foreign Currency Grouping**: Restricted Indian lakh/crore (`en-IN`) grouping strictly to `INR`/`₹` across shared formatters and tables; formatted foreign currencies (`USD`, `EUR`, `KRW`, etc.) consistently with international (`en-US`) grouping.
- **Compact Landed Cost & CEPA KPIs**: Used compact Cr/L formatting with full precision tooltips and non-truncating layouts on Landed Cost and CEPA Savings summary cards.
- **IST Dates & Date-Only Timezone Safety**: Standardized timestamp display across Audit Trail, User Activity, Expenses, Expense Reports, and Shipments to `Asia/Kolkata` (IST) using the configured Date Display Format, while keeping date-only strings immune to UTC day-shift offsets.
- **Layout & Accessibility Polish**:
  - Replaced `Actions` header text-sniffing with an explicit `<TableHead stickyActions>` prop across all 26 row-action tables cleanly inside scrollable wrappers.
  - Fixed sidebar footer `Updates` overflow, status bar `Shortcuts (?)` scrollbar clipping (`scrollbar-gutter: stable`), BOE Entry `CBIC Statutory`/`Sync CBIC` collision with `Freight (INR)`, Gmail Agent Review Queue tab spacing, Shipment Wizard 7-card `"Pending"` badge truncation, Transit Shipments 6th KPI & `Remarks` wrapping, Dashboard `"Top Suppliers"` angled X-axis label collision, and Activity Log / User Activity expandable JSON rows.
- **Per-Module Pagination**: Added paginated views backed by **Settings -> Rows Per Page** (`useModuleSettings`) for **Expense Reports** (`expenseReports`) and **Operations Center** exception queues (`operationsCenter`).

### Testing & Audit Tooling
- Expanded `npm run audit:ui` across `1344x801`, `1366x768`, and `1920x1080` in both light and dark modes with crore/KRW/long-name realistic fixtures.
- Added isolated read-only and copy-writable audit runner `scripts/live-audit.ps1` (`IMPORT_MANAGER_DATA_DIR`, `IMPORT_MANAGER_DISABLE_SCHEDULER`, `IMPORT_MANAGER_DISABLE_MOBILE_SYNC`, `IMPORT_MANAGER_READ_ONLY` allow-list guard, `-CdpPort`, `-AllowWrites`).
