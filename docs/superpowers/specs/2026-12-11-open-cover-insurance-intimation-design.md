# Open Cover Insurance Intimation & Policy Tracking Design

**Date:** 2026-12-11  
**Status:** Draft (Pending Builder Check & User Approval)  
**Target Stack:** Go 1.26 (`wails/v3`, SQLCipher) + React 19 + TypeScript + ExcelJS

---

## 1. Intent & Why

Under the company's Marine Open Cover Insurance policy, shipments where transit insurance falls under the **buyer's scope** (non-CIF / buyer-arranged Incoterms) must be intimated to the insurance agent using the standardized 15-column `Open Cover _ Declaration Format`, after which the agent issues the individual shipment insurance policy.

Because exceptions exist in practice (for example, skipping insurance on a low-risk or differently covered shipment, or explicitly applying cover despite an Incoterm), **a manual per-shipment decision is required** ("Apply Insurance" vs "Not Required"). Once an intimation email is marked sent, the team needs a **7-day overdue reminder** if the returned Policy Number has not yet been entered, so no insured shipment slips through unconfirmed.

---

## 2. Goals, Non-Goals, and Anti-Goals

### Goals
- Classify each shipment's default insurance responsibility using Incoterms 2020 rules (`backend/pkg/finance/customs/valuation/incoterms.go`):
  - **Buyer Scope** (`InsuranceIncluded == false`: `EXW`, `FCA`, `FAS`, `FOB`, `CFR`, `CPT`) → Open Cover insurance applicable by default.
  - **Seller Scope** (`InsuranceIncluded == true`: `CIF`, `CIP`, `DAP`, `DPU`, `DDP`) → Insurance included by seller by default.
- Add an **Insurance Intimation action icon** on every row in `ShipmentsPage.tsx` (status-colored), opening a modal where the user:
  - Makes/updates the manual decision (`APPLY` vs `NOT_REQUIRED`), with an optional reason.
  - Reviews auto-populated **today's CBIC statutory exchange rate** via `cbic_rates.Service.GetEffectiveRate(currency, today)` (using `1.0` when `currency == "INR"`, or manual override with warning if today's verified rate is absent).
  - Edits/confirms the 15 declaration fields (`Packaging`, `Location From`, `Location To`, `Port of Loading`, `Port of Discharge`, `Description of goods`, `Final Sum Insured`, etc.).
  - Exports the exact 15-column `.xlsx` (`Open Cover _ Declaration Format`) via `ExcelJS`.
  - Copies a pre-filled email draft or launches `mailto:` addressed to the configured Insurance Agent, and clicks **Mark Email Sent** (recording `email_sent_at`).
  - Manually enters the returned **Policy Number** (plus optional Policy Date and Remarks).
- Surface **7-day overdue notifications** whenever `decision = 'APPLY'`, `email_sent_at` is recorded, `policy_number` is empty, and `>= 7` days have elapsed from `email_sent_at` to today:
  - Top alert banner + quick filter on `ShipmentsPage.tsx` (`/shipments?insuranceFilter=overdue`).
  - Overdue count badge next to **Shipments** in `AppShell.tsx` sidebar.
  - Urgent alert item in `DashboardOverview.Alerts` and `SuggestionsPanel.tsx`.
- Store global Open Cover defaults (Agent Name, Agent Email, CC, Open Cover Policy No., Default Location To, Default Port of Discharge, Default Packaging, Reminder Days = `7`) on `SettingsPage.tsx`.

### Non-Goals
- Direct in-app email transmission via SMTP or upgrading Gmail Agent OAuth scopes (`gmail.send`).
- Automatic parsing of returned insurance policy PDFs via Gmail AI Agent.
- Automatic mutation of `shipments` valuation fields or `boe_calculations` insurance line fields (existing BOE workflow remains independent).

### Anti-Goals
- Blocking shipment freeze, delivery, or edit operations because of insurance state, or blocking Policy Number entry after a shipment is delivered/frozen.
- Silently using `0` or an unflagged stale exchange rate when today's CBIC rate is missing.
- Adding ~12 insurance/declaration columns directly onto the `shipments` table and coupling them to `ShipmentInput` validation.

---

## 3. Approaches Considered

1. **Approach 1 (Chosen): Dedicated `shipment_insurance_intimations` table + Shipment Row Modal & Notification Badge**
   - Keeps `shipments` schema, `ShipmentRepository`, and freeze logic clean; isolates the 7-day reminder query; permits entering a received Policy Number even after a shipment is delivered or frozen; supports easy batch/single declaration export.
2. **Approach 2 (Rejected): Add all insurance & declaration columns directly on `shipments`**
   - Simpler single-table read, but bloats `shipments`, complicates `ShipmentInput` validation and `shipment_repo.go` queries, and creates conflicts with shipment freeze protection when recording a late Policy Number.

---

## 4. Architecture & Data Model

### 4.1 Database Migration (`0030_open_cover_insurance.sql`)
- Create table `shipment_insurance_intimations`:
  - `id TEXT PRIMARY KEY NOT NULL`
  - `shipment_id TEXT NOT NULL UNIQUE REFERENCES shipments(id) ON DELETE CASCADE`
  - `incoterm TEXT NOT NULL DEFAULT ''`
  - `is_buyer_scope INTEGER NOT NULL DEFAULT 1`
  - `decision TEXT NOT NULL DEFAULT 'PENDING' CHECK (decision IN ('PENDING', 'APPLY', 'NOT_REQUIRED'))`
  - `decision_reason TEXT NOT NULL DEFAULT ''`
  - `decided_by TEXT NOT NULL DEFAULT ''`
  - `decided_at TEXT NOT NULL DEFAULT ''`
  - `description_of_goods TEXT NOT NULL DEFAULT ''`
  - `packaging TEXT NOT NULL DEFAULT ''`
  - `invoice_currency TEXT NOT NULL DEFAULT ''`
  - `invoice_value_fc REAL NOT NULL DEFAULT 0`
  - `cbic_rate_date TEXT NOT NULL DEFAULT ''`
  - `cbic_exchange_rate REAL NOT NULL DEFAULT 0`
  - `cbic_notification_no TEXT NOT NULL DEFAULT ''`
  - `invoice_value_inr REAL NOT NULL DEFAULT 0`
  - `invoice_value_plus_10_inr REAL NOT NULL DEFAULT 0`
  - `final_sum_insured_inr REAL NOT NULL DEFAULT 0`
  - `transit_mode TEXT NOT NULL DEFAULT ''`
  - `location_from TEXT NOT NULL DEFAULT ''`
  - `location_to TEXT NOT NULL DEFAULT ''`
  - `port_of_loading TEXT NOT NULL DEFAULT ''`
  - `port_of_discharge TEXT NOT NULL DEFAULT ''`
  - `bl_awb_lr_gr_no TEXT NOT NULL DEFAULT ''`
  - `bl_awb_lr_gr_date TEXT NOT NULL DEFAULT ''`
  - `email_sent_at TEXT NOT NULL DEFAULT ''` (YYYY-MM-DD or RFC3339; date portion used for 7-day elapsed check)
  - `email_sent_to TEXT NOT NULL DEFAULT ''`
  - `email_subject TEXT NOT NULL DEFAULT ''`
  - `policy_number TEXT NOT NULL DEFAULT ''`
  - `policy_date TEXT NOT NULL DEFAULT ''`
  - `policy_entered_at TEXT NOT NULL DEFAULT ''`
  - `policy_entered_by TEXT NOT NULL DEFAULT ''`
  - `remarks TEXT NOT NULL DEFAULT ''`
  - `created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S', 'now', 'localtime'))`
  - `updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S', 'now', 'localtime'))`
- Index: `idx_sii_overdue ON shipment_insurance_intimations(decision, email_sent_at, policy_number)`.
- Update `backend/database/migrations/migrations_audit_test.go` expected migration version (`29 -> 30`) and table count (`179 -> 180`).

### 4.2 Open Cover Configuration (`app_settings`)
- Persisted under `app_settings` key `open_cover_insurance_config` (JSON):
  - `openCoverPolicyNumber`: string
  - `agentName`: string
  - `agentEmail`: string
  - `agentCc`: string
  - `defaultLocationTo`: string
  - `defaultPortOfDischarge`: string
  - `defaultPackaging`: string
  - `policyReminderDays`: int (default `7`, min `1`)

### 4.3 Backend Service (`backend/services/insurance/` & `backend/models/insurance.go`)
- Construct `insurance.NewService(db, sec, aud, cbicSvc)` in `backend/app/bootstrap/bootstrap.go` (rebind `SetDB` on company switch) and bind in `main.go`.
- **RBAC:** Read methods require `security.PermDataRead`; write methods (`SaveConfig`, `SaveIntimation`, `MarkEmailSent`, `RecordPolicyNumber`) require `security.PermDataWrite` and record entries via `audit.Service.RecordTableAudit`.
- **Key Service Methods:**
  - `GetConfig() (models.OpenCoverConfig, error)` & `SaveConfig(in models.OpenCoverConfig) (models.OpenCoverConfig, error)`
  - `GetForShipment(shipmentID string) (models.ShipmentInsuranceDetail, error)`:
    - Joins active `shipments` + `suppliers` + `company_profile` (active company city/country fallback).
    - Computes `isBuyerScope = !valuation.GetIncotermRule(shipment.Incoterm).InsuranceIncluded`.
    - Looks up today's (`time.Now().Format("2006-01-02")`) CBIC rate via `cbicSvc.GetEffectiveRate(shipment.InvoiceCurrency, today)` (if `INR`, rate = `1.0`, notification = `"INR Base"`). If missing, sets `cbicRateMissing = true` and `cbicRate = 0` (or preserves previously saved `cbicExchangeRate` if the record already exists, while still returning `liveCbicRate` & `liveCbicDate` for user refresh/apply).
    - Computes `invoiceValueInr = round2(invoiceValueFC * rate)` and `invoiceValuePlus10Inr = round2(invoiceValueInr * 1.10)`, defaulting `finalSumInsuredInr` to `invoiceValuePlus10Inr` when unset.
    - Returns merged draft/persisted state + computed `derivedStatus` (`PENDING_DECISION`, `NOT_REQUIRED`, `APPLY_DRAFT`, `EMAIL_SENT_AWAITING_POLICY`, `OVERDUE_POLICY`, `POLICY_RECEIVED`) and `daysSinceEmailSent` / `isOverdue`.
  - `ListStatusesForShipments(shipmentIDs []string) (map[string]models.ShipmentInsuranceStatusSummary, error)`:
    - Batch query returning lightweight status summaries (`decision`, `isBuyerScope`, `emailSentAt`, `policyNumber`, `derivedStatus`, `daysSinceEmailSent`, `isOverdue`) for the visible shipment table page.
  - `SaveIntimation(in models.SaveShipmentInsuranceInput) (models.ShipmentInsuranceDetail, error)`:
    - Upserts decision and all declaration fields; validates `finalSumInsuredInr > 0` and `cbicExchangeRate > 0` when `decision == "APPLY"`.
  - `MarkEmailSent(in models.MarkInsuranceEmailSentInput) (models.ShipmentInsuranceDetail, error)`:
    - Saves current declaration fields if provided, sets `decision = 'APPLY'`, sets `email_sent_at` (defaults to today `YYYY-MM-DD`, allows override), `email_sent_to`, `email_subject`.
  - `RecordPolicyNumber(in models.RecordInsurancePolicyInput) (models.ShipmentInsuranceDetail, error)`:
    - Requires non-empty `policyNumber` (when saving policy receipt; also supports clearing if corrected), sets `policy_date`, `policy_entered_at`, `policy_entered_by`, `remarks`. Allowed even when `shipments.is_frozen == 1`.
  - `ListOverdue(referenceDate string) ([]models.OverdueInsuranceAlert, error)` & `GetOverdueCount(referenceDate string) (int, error)`:
    - Matches active shipments (`s.deleted_at IS NULL`) with `sii.decision = 'APPLY'`, `TRIM(sii.email_sent_at) != ''`, `TRIM(sii.policy_number) = ''`, and `CAST(julianday(refDate) - julianday(substr(sii.email_sent_at, 1, 10)) AS INTEGER) >= reminderDays`.
- **Dashboard Integration:**
  - `dashboard.Service` queries `GetOverdueCount("")` (or shares SQL helper) and appends a `critical` `DashboardAlertItem` (`Kind: "insurance_policy_overdue"`, `Title: "Open Cover Insurance Policy No. Overdue (>7 days)"`, `NavigationTarget: "/shipments?insuranceFilter=overdue"`) when `count > 0`.

### 4.4 Excel Export (`frontend/src/lib/insurance-declaration-export.ts`)
- Builds an `.xlsx` workbook via `ExcelJS`:
  - Worksheet name: `Open Cover _ Declaration Format`
  - Frozen header row 1 (`views: [{ state: 'frozen', ySplit: 1 }]`)
  - Exact columns A–O matching template:
    1. `Sl No`
    2. `Invoice No.` (text `@`)
    3. `Invoice Date` (text `@`)
    4. `Description of goods` (text `@`)
    5. `Packaging`
    6. `Invoice Value` (number `#,##0.00`)
    7. `invoice Value+10%` (formula `=ROUND(F2*1.1,2)` with cached numeric result, `#,##0.00`)
    8. `Final Sum Insured` (numeric value, `#,##0.00`)
    9. `Transit Mode`
    10. `Location From`
    11. `Location To`
    12. `Port of Loading`
    13. `Port of Discharge`
    14. `Awb\Bl\LR\GR No`
    15. `Awb\Bl\LR\GR Date`
  - Also supports exporting a batch of selected/filtered shipments (multi-row `Sl No` 1..N) if called with an array, using the same pure builder.

### 4.5 Frontend UI
- **Shipments Page (`frontend/src/pages/ShipmentsPage.tsx`):**
  - Fetch batch insurance status summaries for displayed rows + global overdue count.
  - Add **Insurance Intimation** icon button in Actions column on every row (visible even when frozen, gated on `canRead` to view / `canWrite` to edit):
    - Amber/Outline shield when Buyer Scope & `PENDING_DECISION`
    -Muted/Slate `ShieldOff` when Seller Scope & `PENDING_DECISION` or `NOT_REQUIRED`
    - Blue `Shield` when `APPLY_DRAFT` or `EMAIL_SENT_AWAITING_POLICY`
    - Red `ShieldAlert` (pulsing/highlighted) when `OVERDUE_POLICY` (>=7 days)
    - Emerald `ShieldCheck` when `POLICY_RECEIVED`
  - Add top overdue warning banner when `overdueCount > 0` with one-click "Show Overdue Only" toggle (and honor `?insuranceFilter=overdue` query param).
- **Insurance Intimation Dialog (`frontend/src/components/shipment/ShipmentInsuranceDialog.tsx`):**
  - Displays Incoterm scope pill (`Buyer Scope — Open Cover Applicable` vs `Seller Scope — Insurance Included by Seller`).
  - Manual decision selector (`Apply Insurance` / `Not Required`) + optional reason.
  - Live **Today's CBIC Rate** panel (`Currency`, `CBIC Date`, `Rate`, `Notification No.`, plus "Refresh Today's CBIC Rate" button and editable override when missing/needed).
  - Editable declaration fields mapped 1:1 to the 15-column Excel format, with real-time `Invoice Value (INR)` and `Invoice Value + 10%` auto-calculation.
  - Intimation actions: **Save Decision & Details**, **Export Excel Declaration (.xlsx)**, **Copy Email Draft**, **Open in Mail App (`mailto:`)** (via `openExternalURL` or anchor), and **Mark Email Sent** (with sent date picker defaulting to today).
  - Policy Receipt card: **Policy No.** input, **Policy Date**, **Remarks**, and **Save Policy No.** button (clears overdue alert and emits app event so sidebar/dashboard counts refresh).
- **Settings Page (`frontend/src/pages/SettingsPage.tsx`):**
  - New **Open Cover Insurance Policy & Agent** card to configure policy number, agent name, agent email/CC, default packaging, default location to, default port of discharge, and reminder threshold days (default 7).
- **Sidebar & Dashboard (`AppShell.tsx`, `SuggestionsPanel.tsx`):**
  - Sidebar badge on **Shipments** (`insuranceOverdue`) showing count of overdue policies (>=7 days without Policy No.), refreshed via Wails/app events on save/policy entry.
  - Dashboard `SuggestionsPanel.tsx` surfaces urgent overdue policy action card via `DashboardOverview.Alerts` / dedicated query.

---

## 5. What Is Left to the Builder

- Exact Tailwind/Shadcn layout details inside `ShipmentInsuranceDialog.tsx` and `SettingsPage.tsx` consistent with existing dialogs in `frontend/src/components/`.
- Exact `mailto:` URL length guard/truncation if remarks/description are unusually long (keep email body concise and tell the user to attach the downloaded `.xlsx`).
- Running `wails3 generate bindings` (or matching generated TS binding stubs + unit tests) and updating `migrations_audit_test.go` and `bindings-boundary.test.ts`.
