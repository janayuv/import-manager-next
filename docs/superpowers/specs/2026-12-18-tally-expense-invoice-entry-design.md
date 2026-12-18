# Design: Tally Prime Expense Invoice Entry (`Expenses Journal`, CHA Reimbursement, Preview & Safety Gate)

**Date:** 2026-12-18  
**Status:** Approved & Folded (Claude §9 P0/P1/P2 + Live DB Check Integrated — Ready for Implementation Plan)  
**Approach:** Approach 1 — Extend `backend/services/tally` + New `tally_expense_logs` & Expense Mappings (`0034`) + Dedicated `/tally-expenses` Queue  
**Reference Evidence:** 17 exported Tally Prime PDF vouchers (`C:\Users\Yogeswari\Downloads\Tally.Export\`), 2 reference Excel sheets, and read-only inspection of `INZI Controls - ICI` (`180` expense invoices, `tally_ledger_cache`, `tally_voucher_type_cache`)

---

## 1. Intent & Why

Import Manager already records multi-line import expense invoices (`expense_invoices` and `expenses`), calculating base amounts, CGST/SGST/IGST (automatic or manual/partial GST), TDS, and Clearing Agent (CHA) disbursements (`is_paid_by_clearing_agent`, `clearing_agent_id`, `cha_reimburse_invoice_no`, `cha_reimburse_invoice_date`). Today, accounting operators manually re-key every bill into **Tally Prime** as **`Expenses Journal`** vouchers—one voucher for direct vendor bills, and a **two-voucher pair** when a Clearing Agent pays the vendor on the company's behalf.

Extending the existing **Tally Prime** engine (`backend/services/tally/`) lets operators preview the exact Dr/Cr ledger and bill-allocation breakdown, verify live Tally masters and pending bills, export offline XML or push live over HTTP, and track `MANUAL_DONE` / drift status—without duplicating Tally connectivity, company GUID locks, or safety guardrails.

---

## 2. Goals, Non-Goals & Anti-Goals

### Goals
1. **Exact `Expenses Journal` Voucher Structures (Accounting / `As Voucher` Mode, Whole INR, Zero Decimals):**
   - **Voucher 1 — Expense Bill (`EXPENSE_BILL`):**
     - **Expense Lines (`Dr`, grouped by resolved Tally Expense Ledger in first-occurrence order):** Mapped `(ExpenseType, ShipmentMode)` → Tally Expense Ledger (`roundHalfAwayFromZero(amount_paise)` per `expenses` row, summed per resolved ledger). Inside each entry, merge bill allocations with identical `(RefType, RefNo)` by summing amounts. When the synced Tally ledger has `is_billwise_on = true`, emit `New Ref` `<ExpenseLineRefNo>` (resolved via `AUTO`: `Air` → `VendorRef`, other modes → `ShipmentRef`, with per-provider override). Omit `<BILLALLOCATIONS.LIST>` when `is_billwise_on = false` (e.g., `Clearing&Forwarding-Air`).
     - **GST Input Lines (`Dr`, summed per tax head, omitted if `0`):**
       - `CGST Receivable` (configurable, default `CGST Receivable`) = `round(total_cgst_amount_paise)`
       - `SGST Receivable` (configurable, default `SGST Receivable`) = `round(total_sgst_amount_paise)`
       - `IGST Receivable` (configurable, default `IGST Receivable` — distinct from BOE's `IGST Receivable (IMPORT)`) = `round(total_igst_amount_paise)`
       - When `is_billwise_on = true`, `BILLALLOCATIONS.LIST` carries a single merged `New Ref` `<VendorInvNo>/<VendorInvDate DD.MM.YY>`.
     - **Optional Round-Off Line (`Dr` or `Cr`, omitted if `0`):** Only when `expense_invoices.round_off_paise != 0` (see §3.2).
     - **TDS Line (`Cr`, summed, omitted if `0`):** Per-provider `tds_ledger` override or default `expense_tds_ledger` (`TDS - Contract`, `Billwise=0`, no `<BILLALLOCATIONS.LIST>`).
     - **Service Provider Party Line (`Cr` Net = `GrossINR - TDSINR`):** Single `ALLLEDGERENTRIES.LIST` entry for the mapped Service Provider ledger (`ISPARTYLEDGER="Yes"`, `AMOUNT = +(GrossINR - TDSINR)`), carrying **two `<BILLALLOCATIONS.LIST>` rows** (when `is_billwise_on = true`), with party `RefType` resolved via `AUTO` (`Agst Ref` if live pending bill exists on opposite Dr side against an advance, else `New Ref`, editable in Preview):
       1. `<PartyRefType>` `<VendorInvNo>/<VendorInvDate DD.MM.YY>` → `+GrossINR` (`Cr`)
       2. `<PartyRefType>` `<VendorInvNo>/<VendorInvDate DD.MM.YY>/TDS` → `-TDSINR` (`Dr`)
   - **Voucher 2 — CHA Reimbursement Transfer (`EXPENSE_CHA_REIMB`, generated only when `is_paid_by_clearing_agent == true`):**
     - **Original Service Provider Line (`Dr` Net = `GrossINR - TDSINR`):** Single `ALLLEDGERENTRIES.LIST` (`AMOUNT = -(GrossINR - TDSINR)`), carrying **two `<BILLALLOCATIONS.LIST>` rows** (`Purpose = SETTLE`):
       1. `Agst Ref` `<VendorInvNo>/<VendorInvDate DD.MM.YY>` → `-GrossINR` (`Dr`)
       2. `Agst Ref` `<VendorInvNo>/<VendorInvDate DD.MM.YY>/TDS` → `+TDSINR` (`Cr`)
     - **Clearing Agent Party Line (`Cr` Net = `GrossINR - TDSINR`):** Single `ALLLEDGERENTRIES.LIST` (`ISPARTYLEDGER="Yes"`, `AMOUNT = +(GrossINR - TDSINR)`), carrying **two `<BILLALLOCATIONS.LIST>` rows** with `RefType` resolved via **AUTO** (`Agst Ref` [`Purpose = ADD`] if live Tally or local active `tally_expense_logs` already has `CHARef` for that `clearing_agent_id`, else `New Ref` [`Purpose = NEW`], editable in Preview):
       1. `<AutoCHARefType>` `<CHAReimburseInvNo>/<CHAReimburseInvDate DD.MM.YY>` → `+GrossINR` (`Cr`)
       2. `<AutoCHARefType>` `<CHAReimburseInvNo>/<CHAReimburseInvDate DD.MM.YY>/TDS` → `-TDSINR` (`Dr`)
2. **1-to-1 Mapping for CHA Reimbursements:** Each `expense_invoice` with `is_paid_by_clearing_agent = 1` produces one independent `EXPENSE_BILL` + `EXPENSE_CHA_REIMB` pair (even when multiple vendor bills share the same CHA reimbursement invoice number, matching exported Tally Vouchers `230–233`).
3. **Separate Expense Queue & Mappings in the Tally Prime UI:**
   - Dedicated **`/tally-expenses`** route (**Expense Vouchers**) under the **Tally Prime** sidebar group (desktop-only), featuring **Expense Voucher Queue**, **Entry Finished Expenses**, **Hide finished** (default ON), **CHA only / Direct only** filter, quick **Mark Done**, and the Excel-style **Preview → Safety Check → Push / Push Both / Export XML** dialog.
   - New **Service Providers** and **Expense Types** mapping tabs + **Expense Voucher Settings** section in [TallyMappingPage.tsx](file:///d:/Import%20System/frontend/src/pages/TallyMappingPage.tsx), plus an **Expense Logs** sub-filter/view in [TallyAuditLogTab.tsx](file:///d:/Import%20System/frontend/src/components/tally/TallyAuditLogTab.tsx).
4. **Full Safety & Audit Lifecycle:** Reuse the existing 5-check Pre-Flight Safety Gate, `PUSHING`/`PUSHED`/`UNKNOWN`/`INCIDENT`/`XML_EXPORTED`/`MANUAL_DONE`/`RESET` state machine, crash recovery, `SetDB` switch mutex, `source_hash` drift detection, `tally.push` RBAC, and `readonly_guard_dev.go` allow/block classification.

### Non-Goals
- **No Clubbing of Multiple Vendor Bills into One Voucher (Phase 1):** Grouping several `expense_invoices` into a single combined `Expenses Journal` voucher (like Tally Vch 253/254 for Yasuda `YLLIS` + `TLLIS`) is deferred to P2. In Phase 1 (1:1), each `expense_invoice` produces its own Bill (+ CHA) voucher(s); TDS totals (`331 + 50 = 381`) sum to the exact same ledger balance in Tally.
- **No Foreign-Currency Expense Vouchers:** All 180 production expense invoices are `INR`. Non-`INR` expense invoices are flagged ineligible (`Non-INR Expense Unsupported`) rather than guessing exchange conversion.
- **No Inventory / Stock Allocations, `Alter`, `Delete`, or Auto-Created Masters:** Strictly `ACTION="Create"`, `ISINVOICE="No"`.
- **No Mobile / `mobile_sync` Exposure:** Tally Prime remains desktop-only.

### Anti-Goals (Safety Invariants)
1. **Never emit unbalanced (`Dr != Cr`), zero/negative net, or missing-ledger vouchers.**
2. **Never push `EXPENSE_CHA_REIMB` while `EXPENSE_BILL` is unposted/unlocked** (unless `EXPENSE_BILL` is already `PUSHED`, `MANUAL_DONE`, or being pushed first in `PushBothExpenseVouchers`), because Voucher 2 settles Voucher 1's bills via `Agst Ref`.
3. **Never false-positive duplicate-block two distinct vendor bills on the same shipment** just because both carry the same `<ShipInvNo>/<ShipInvDate>` in `<REFERENCE>`. Duplicate checks for expenses must scan `Journal`-family vouchers for the service-provider ledger's bill allocations matching `VendorRef` (case-insensitive, including `/TDS`).
4. **Never mutate or break existing Shipment (`INVOICE` / `BOE`) Tally tables, logs, or tests.**

---

## 3. Source Data, Eligibility, Rounding & Formatting Rules

### 3.1 Source Data & Eligibility
Query `expense_invoices` (`deleted_at IS NULL`) joined with:
- `expenses` (`deleted_at IS NULL`, ordered deterministically by `created_at ASC, id ASC`) + `expense_types`
- `service_providers` (for `service_provider_id` and optional `clearing_agent_id`)
- `shipments` + `suppliers` + optional `boe_details` (`LEFT JOIN boe_details ON boe_details.id = shipments.boe_id AND boe_details.deleted_at IS NULL`)

An expense invoice is **eligible** (`Ready`) when all hold:
1. `UPPER(COALESCE(NULLIF(TRIM(currency), ''), 'INR')) == 'INR'` (else `Non-INR Unsupported`)
2. Has at least 1 active `expenses` line and `net_amount_paise > 0` (else `Invalid Amount`)
3. `expense_invoices.invoice_no` and `expense_invoices.invoice_date` are present and parseable via `validation.NormalizeDate` (else `Missing Invoice Date/No`)
4. If `is_paid_by_clearing_agent == true`: `clearing_agent_id`, `cha_reimburse_invoice_no`, and parseable `cha_reimburse_invoice_date` are present (else `Missing CHA Reimburse Info`)
5. *(Note — my call)* **Not gated on Shipment Delivery (`require_delivery_for_push`) or BOE Reconciliation**: Expense bills may be posted once the vendor bill arrives; if `shipments.boe_id` is missing, Preview still builds with a non-blocking warning and omits the `BOE No ...` clause from Narration.

### 3.2 Whole-INR Rounding & Guaranteed `Dr == Cr` (`pkg/finance/money`)
Exported Tally vouchers (`436`, `2026-27/TI00735`, `MAA2627-12334`) store whole rupees only. To guarantee `Sum(Dr) == Sum(Cr)` even when fractional paise exist on individual lines:
1. Round each `expenses` line's `amount_paise` to whole INR via `toRupees(p) = money.RoundNearestRupee(p) / 100`.
2. Sum GST heads across lines first (in paise), then round each active tax head once to whole INR:
   - `cgstINR = toRupees(sumLineCGSTPaise)`
   - `sgstINR = toRupees(sumLineSGSTPaise)`
   - `igstINR = toRupees(sumLineIGSTPaise)`
   - *(Note: if `expense_invoices.total_*_paise` matches `sumLine*Paise`, they are identical; using line sums ensures consistency.)*
3. Compute `tdsINR = toRupees(sumLineTDSPaise)`.
4. Compute `roundOffINR = toRupees(expense_invoices.round_off_paise)` *(signed: positive = Dr `Round Off` expense, negative = Cr `Round Off` income; omitted in XML when `0`)*.
5. Compute **Gross Party INR by construction**:
   `grossINR = sum(lineAmountINR) + cgstINR + sgstINR + igstINR + roundOffINR`
   `netPartyINR = grossINR - tdsINR`
   - Verify `grossINR > 0`, `tdsINR >= 0`, `netPartyINR > 0`.
   - `EXPENSE_BILL`: `Sum(Dr) = sum(lineAmountINR) + cgstINR + sgstINR + igstINR + max(0, roundOffINR)` and `Sum(Cr) = max(0, -roundOffINR) + tdsINR + (grossINR - tdsINR) = grossINR + max(0, -roundOffINR)` → **`Dr == Cr` always holds**.
   - **Rounding Drift Warning:** Compare `grossINR` against `toRupees(expense_invoices.total_amount_paise)` (the DB stored gross). If `|grossINR - toRupees(total_amount_paise)| > 0` (e.g., ±₹1 due to sub-rupee paise like `3176.96`), show a non-blocking warning banner in Preview so the operator can see the ₹1 whole-rupee alignment.

### 3.3 Dates, References, Bill Allocations & Narration
- **Default Voucher Date (editable in Preview, shared Bill + CHA date):**
  - Controlled by `expense_default_voucher_date` (`'TODAY'` default | `'VENDOR_INVOICE'` | `'CHA_INVOICE'`). `TODAY` uses the local posting date (clamped to the active books period if configured).
  - For CHA reimbursements, both `EXPENSE_BILL` and `EXPENSE_CHA_REIMB` default to the same booking date and share a **Link Bill + CHA date** toggle in Preview (default ON).
  - Date validation rules:
    - Warn (non-blocking) if `VoucherDate < VendorInvoiceDate`.
    - Warn (non-blocking) if CHA `VoucherDate < CHAReimburseInvoiceDate`.
    - Block if `CHAVoucherDate < BillVoucherDate` (cannot settle a future bill via `Agst Ref`).
- **Reference Formats (`DD.MM.YY` via `formatDDMMYY`, always compared case-insensitively):**
  - `VendorRef = "<VendorInvNo>/<formatDDMMYY(VendorInvDate)>"`
  - `VendorTDSRef = VendorRef + "/TDS"`
  - `ShipmentRef = "<ShipInvNo>/<formatDDMMYY(ShipInvDate)>"` (fallback to `VendorRef` if shipment invoice/date missing)
  - `CHARef = "<CHAReimburseInvNo>/<formatDDMMYY(CHAReimburseInvDate)>"`
  - `CHATDSRef = CHARef + "/TDS"`
- **Line & Header Ref Source Resolution (`AUTO` / per-vendor override):**
  - Settings default `expense_line_ref_source = 'AUTO'` (`'AUTO'` | `'SHIPMENT_INVOICE'` | `'VENDOR_INVOICE'`).
  - `tally_service_provider_mappings.line_ref_source` (`'INHERIT'` default | `'SHIPMENT_INVOICE'` | `'VENDOR_INVOICE'`).
  - When effective source is `'AUTO'`: case-insensitive `shipments.shipment_mode == "Air"` → `VENDOR_INVOICE`, all other modes → `SHIPMENT_INVOICE`.
- **Voucher Header `<REFERENCE>` & `<REFERENCEDATE>`:**
  - `EXPENSE_BILL`: `<REFERENCE>` = `VendorRef` (when resolved source is `VENDOR_INVOICE`) else `ShipmentRef`; `<REFERENCEDATE>` = normalized **Voucher Date** (matching Tally PDFs `Ref.: ... dt. <voucher date>`).
  - `EXPENSE_CHA_REIMB`: `<REFERENCE>` = `VendorTDSRef` (matching Tally PDFs `432`, `81`, `231`, `233`, `254`); `<REFERENCEDATE>` = normalized **Voucher Date**.
- **Voucher Numbering (`numbering_method`):**
  - Read `numbering_method` for `expense_voucher_type` from `tally_voucher_type_cache`. Emit `<VOUCHERNUMBER>` only when `numbering_method == "Manual"` or when operator explicitly supplied a number under `Automatic (Manual Override)`.
- **Multi-Bill-Allocation Extension (`models.TallyVoucherLine` & `xml.go`):**
  - Add `Purpose string` (`""` | `"NEW"` | `"SETTLE"` | `"ADD"`) and `BillAllocations []TallyVoucherBillAllocation` (`RefNo`, `RefType`, `Purpose`, `DrCr`, `AmountINR`) to `TallyVoucherLine`.
  - Existing `INVOICE` and `BOE` builders leave `BillAllocations` empty; `BuildCreateVoucherXML` falls back to the single `line.RefNo` / `line.RefType` / `line.AmountINR`.
  - When `len(line.BillAllocations) > 0` and `line.IsBillwiseOn == true`, `BuildCreateVoucherXML` emits one `<BILLALLOCATIONS.LIST>` per element using that element's sign (`Dr` → `"-<amt>"`, `Cr` → `"<amt>"`), verifying that the signed sum of `BillAllocations` equals the parent `ALLLEDGERENTRIES.LIST` signed `AMOUNT`.
  - In the UI Preview table, lines with multiple `BillAllocations` render a primary row showing the ledger and Net `Dr`/`Cr` amount plus indented sub-rows for each bill allocation (`New Ref` / `Agst Ref`, Ref No, Dr/Cr amount), matching Tally's printed voucher layout.
- **Narration Template (editable in Preview, linked Bill + CHA narration when Link toggle is ON):**
  - Settings default `expense_narration_template`:
    `{ExpenseLabel} for {Supplier} INVOICE NO {ShipInvRef}[ BOE No {BOERef}][ and TDS deducted @ {TDSRate}% on Rs {BaseINR} Rs {TDSINR}]`
  - Bracketed `[...]` clauses are omitted whenever any token inside them is empty or `0`.
  - `{ExpenseLabel}` joins unique `tally_expense_type_mappings.narration_label` (falling back to the resolved Tally expense ledger name) with `", "`.
  - Optional per-vendor `tally_service_provider_mappings.narration_template` overrides the global template when non-empty.
  - `{Supplier}` = `COALESCE(NULLIF(TRIM(supplier.short_name), ''), supplier.supplier_name)`.
  - Tokens: `{ExpenseLabel}`, `{Supplier}`, `{ShipInvRef}`, `{BOERef}`, `{BaseINR}`, `{GrossINR}`, `{TDSRate}`, `{TDSINR}`.
  - Used for both `EXPENSE_BILL` and `EXPENSE_CHA_REIMB` (matching Tally PDFs where Voucher 2 keeps the same narration as Voucher 1).

---

## 4. Database Schema (`0034_tally_expense_entries.sql`)

Add per-company tables and columns inside SQLCipher:

1. **Extend `tally_settings` (`ALTER TABLE`):**
   - `expense_voucher_type TEXT NOT NULL DEFAULT 'Expenses Journal'`
   - `expense_cgst_ledger TEXT NOT NULL DEFAULT 'CGST Receivable'`
   - `expense_sgst_ledger TEXT NOT NULL DEFAULT 'SGST Receivable'`
   - `expense_igst_ledger TEXT NOT NULL DEFAULT 'IGST Receivable'`
   - `expense_tds_ledger TEXT NOT NULL DEFAULT 'TDS - Contract'`
   - `expense_round_off_ledger TEXT NOT NULL DEFAULT 'Round Off'`
   - `expense_default_voucher_date TEXT NOT NULL DEFAULT 'TODAY' CHECK (expense_default_voucher_date IN ('TODAY','VENDOR_INVOICE','CHA_INVOICE'))`
   - `expense_line_ref_source TEXT NOT NULL DEFAULT 'AUTO' CHECK (expense_line_ref_source IN ('AUTO','SHIPMENT_INVOICE','VENDOR_INVOICE'))`
   - `expense_narration_template TEXT NOT NULL DEFAULT '{ExpenseLabel} for {Supplier} INVOICE NO {ShipInvRef}[ BOE No {BOERef}][ and TDS deducted @ {TDSRate}% on Rs {BaseINR} Rs {TDSINR}]'`
   - `expense_go_live_date TEXT NOT NULL DEFAULT ''`

2. **`tally_service_provider_mappings`:**
   - `id TEXT PRIMARY KEY`
   - `service_provider_id TEXT NOT NULL UNIQUE REFERENCES service_providers(id)`
   - `tally_ledger_name TEXT NOT NULL COLLATE NOCASE`
   - `line_ref_source TEXT NOT NULL DEFAULT 'INHERIT' CHECK (line_ref_source IN ('INHERIT','SHIPMENT_INVOICE','VENDOR_INVOICE'))`
   - `tds_ledger TEXT NOT NULL DEFAULT '' COLLATE NOCASE`
   - `narration_template TEXT NOT NULL DEFAULT ''`
   - `updated_at TEXT NOT NULL`
   - `updated_by TEXT NOT NULL`

3. **`tally_expense_type_mappings`:**
   - `id TEXT PRIMARY KEY`
   - `expense_type_id TEXT NOT NULL REFERENCES expense_types(id)`
   - `shipment_mode TEXT NOT NULL DEFAULT '' COLLATE NOCASE` *(`''` = any mode fallback; case-insensitive so `"Air"` and `"AIR"` resolve identically)*
   - `tally_expense_ledger TEXT NOT NULL COLLATE NOCASE`
   - `narration_label TEXT NOT NULL DEFAULT ''`
   - `updated_at TEXT NOT NULL`
   - `updated_by TEXT NOT NULL`
   - `UNIQUE (expense_type_id, shipment_mode)`

4. **`tally_expense_logs`:**
   - `id TEXT PRIMARY KEY`
   - `expense_invoice_id TEXT NOT NULL REFERENCES expense_invoices(id)`
   - `shipment_id TEXT NOT NULL DEFAULT ''`
   - `clearing_agent_id TEXT NOT NULL DEFAULT ''`
   - `entry_kind TEXT NOT NULL CHECK (entry_kind IN ('EXPENSE_BILL', 'EXPENSE_CHA_REIMB'))`
   - `voucher_type TEXT NOT NULL`
   - `voucher_date TEXT NOT NULL`
   - `total_amount_inr INTEGER NOT NULL` *(Gross INR for `EXPENSE_BILL`, Net Transfer INR for `EXPENSE_CHA_REIMB`)*
   - `primary_ref_no TEXT NOT NULL` *(Header `<REFERENCE>`)*
   - `vendor_ref_no TEXT NOT NULL` *(`<VendorInvNo>/<VendorInvDate DD.MM.YY>` — used for live duplicate lookup)*
   - `cha_ref_no TEXT NOT NULL DEFAULT ''`
   - `cha_ref_type_used TEXT NOT NULL DEFAULT ''` *(`'New Ref'` | `'Agst Ref'` — audit record of AUTO result)*
   - `party_ledger_name TEXT NOT NULL DEFAULT ''`
   - `narration TEXT NOT NULL`
   - `remote_id TEXT NOT NULL` *(`IMPMGR-EXP-<companyID>-<expenseInvoiceID>-<BILL|CHA>`, or `MANUAL-<uuid>`)*
   - `status TEXT NOT NULL CHECK (status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT','FAILED','XML_EXPORTED','RESET','MANUAL_DONE'))`
   - `tally_master_id TEXT NOT NULL DEFAULT ''`
   - `tally_voucher_number TEXT NOT NULL DEFAULT ''`
   - `tally_company_guid TEXT NOT NULL DEFAULT ''`
   - `altered_count INTEGER NOT NULL DEFAULT 0`
   - `source_hash TEXT NOT NULL DEFAULT ''`
   - `source_snapshot_json TEXT NOT NULL DEFAULT ''`
   - `request_xml TEXT NOT NULL`
   - `response_xml TEXT NOT NULL DEFAULT ''`
   - `error_message TEXT NOT NULL DEFAULT ''`
   - `pushed_by TEXT NOT NULL`
   - `pushed_at TEXT NOT NULL`
   - `reset_reason TEXT NOT NULL DEFAULT ''`
   - `reset_by TEXT NOT NULL DEFAULT ''`
   - `reset_at TEXT NOT NULL DEFAULT ''`
   - Partial unique index:
     `CREATE UNIQUE INDEX IF NOT EXISTS idx_tally_expense_active_push ON tally_expense_logs(expense_invoice_id, entry_kind) WHERE status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT','MANUAL_DONE');`
   - Query index:
     `CREATE INDEX IF NOT EXISTS idx_tally_expense_logs_inv ON tally_expense_logs(expense_invoice_id, entry_kind, pushed_at);`
   - CHA grouping index:
     `CREATE INDEX IF NOT EXISTS idx_tally_expense_logs_cha ON tally_expense_logs(clearing_agent_id, cha_ref_no);`

*(Note: Update `migrations_audit_test.go` and `bootstrap_test.go` expected migration version `33 → 34` and table count `186 → 189`.)*

---

## 5. Architecture, Safety Protocol & Backend Contracts

### 5.1 Golden Voucher Baseline (`T1`) & XML Builder
- **Golden Voucher Baseline (`T1`):** Export the 5 specific `Expenses Journal` vouchers from Tally Prime into `backend/services/tally/testdata/` before finalizing live push:
  - `golden_expense_bill.xml` (Vch **431** / `I24SL1126/071705`)
  - `golden_expense_bill_mixed.xml` (Vch **623** / `436` — billwise-off + billwise-on + multi-allocation GST + vendor ref source)
  - `golden_expense_cha_reimb.xml` (Vch **432** / `I24SL1126/071705` — CHA pair `New Ref`)
  - `golden_expense_cha_agst.xml` (Vch **233** / `MAAGILI260900290` — CHA `Agst Ref (ADD)`)
  - `golden_expense_party_agst.xml` (Vch **57** / `MAASI26-27-09019` — Party `Agst Ref` against advance)
  Verify `<REFERENCEDATE>`, `<PARTYLEDGERNAME>` and `<ISPARTYLEDGER>` on Journal/CHA vouchers, `<ISDEEMEDPOSITIVE>` on allocations, `<VCHENTRYMODE>`, and whether Tally keeps merged allocations intact.
- In `backend/services/tally/xml.go`: extend `BuildCreateVoucherXML` to iterate `line.BillAllocations` when present (falling back to `line.RefNo` / `line.RefType` / `line.AmountINR` when empty) and validate `sum(BillAllocations signed) == line signed amount`.

### 5.2 Safety Gate Adjustments for Expenses (`safety.go` & `client.go`)
1. **Check 1 (Local Lock & Eligibility):**
   - Check `tally_expense_logs` active lock for `(expense_invoice_id, entry_kind)`.
   - For `EXPENSE_CHA_REIMB`, verify `is_paid_by_clearing_agent == true`. When `offlineOnly == false` (live push), require `EXPENSE_BILL` to be `PUSHED` or `MANUAL_DONE` (unless called inside `PushBothExpenseVouchers` after `EXPENSE_BILL` succeeds). When `offlineOnly == true` (offline XML export in Phase 1a), also permit `EXPENSE_BILL` in `XML_EXPORTED` with a non-blocking warning instructing the operator to import the Bill XML into Tally before importing the CHA XML.
   - In `PushBothExpenseVouchers`: if `EXPENSE_BILL` succeeds and `EXPENSE_CHA_REIMB` fails, return `Bill=PUSHED, CHA=FAILED` so Preview offers **"Retry CHA only"**, and **always re-fetch pending bills** before validating `EXPENSE_CHA_REIMB` so Check 4 sees the bills created by `EXPENSE_BILL`.
2. **Check 2 (Math, Inputs & Books Period):**
   - Reuse `CheckMathInputsAndBooksPeriod` with normalized dates, `tally_lock_date`, live `BooksFrom`/`EndingAt`, and `Manual` / `Automatic (Manual Override)` voucher numbering enforcement. (Skip the BOE-specific FY mismatch warning when `BEDateNormalized == ""`.)
   - Enforce date validations from §3.3 (warn if `VoucherDate < VendorInvoiceDate` or CHA `VoucherDate < CHAReimburseInvoiceDate`; block if `CHAVoucherDate < BillVoucherDate`).
   - Emit GST state-code sanity warning (non-blocking) if `service_providers.gstin[0:2]` vs active `company.GSTIN[0:2]` mismatches CGST+SGST vs IGST.
3. **Check 4 (Masters & Purpose-Aware `BillAllocations` Check):**
   - Check every `BillAllocation` using its `Purpose` (`NEW` | `SETTLE` | `ADD`):
     - `SETTLE` (`EXPENSE_CHA_REIMB` vendor side `Agst Ref`, or Party `Agst Ref` against advance): bill must exist on the **opposite** Dr/Cr side in Tally with `|PendingRupees| >= alloc.AmountINR` (else block: *"Vendor bill already paid/partly paid"*).
     - `ADD` (CHA side resolved to `Agst Ref` when sharing a CHA invoice like `377A` or `468A`): bill only needs to exist (no opposite-sign balance block); emit a non-blocking info warning showing the updated bill total (e.g., `377A: 51,684 -> 71,539`).
     - `NEW` (`New Ref` allocations on party/CHA): if a bill with the same name already exists on the **same** side in `FetchPendingBills`, treat as a probable duplicate and block.
4. **Check 5 (Allocation-Based Live Duplicate Scan & `XML_EXPORTED` Adoption):**
   - Add `FetchJournalVouchersInFY` / `FindExistingExpenseVoucher` in `client.go` scanning `Journal`-family voucher types over `[fyStart, fyEnd]`, fetching `MasterId, VoucherNumber, VoucherTypeName, Date, Reference, PartyLedgerName, RemoteId, Amount, AllLedgerEntries.LedgerName, AllLedgerEntries.Amount, AllLedgerEntries.BillAllocations.Name, AllLedgerEntries.BillAllocations.BillType, AllLedgerEntries.BillAllocations.Amount`.
   - Match priority in Go (all ref comparisons case-insensitive, matching `/TDS` and `/tds`):
     1. `RemoteID` (`IMPMGR-EXP-<companyID>-<expenseInvoiceID>-<BILL|CHA>`) → adopts prior `XML_EXPORTED` as `PUSHED`.
     2. Manual `VoucherNumber` (`VoucherType + VoucherNumber`).
     3. Allocation scan across any `Journal`-family voucher on the **service-provider ledger**:
        - For `EXPENSE_BILL`: `VendorRef` present as `Cr` (`New Ref` or `Agst Ref`) on the service-provider ledger → block as duplicate with Tally Vch No and offer **Mark Done (adopt)** (catches clubbed vouchers like Vch `253` containing `TLLIS102603590`).
        - For `EXPENSE_CHA_REIMB`: `VendorRef` present as `Dr Agst Ref` on the service-provider ledger + `CHARef` on the CHA ledger → already transferred → block / offer **Mark Done (adopt)**.
     4. Shipment-ref + amount match is surfaced only as a non-blocking warning.

### 5.3 Service, Concurrency, Audit & Deletion Protection
- **Crash Recovery:** Update `recoverInterruptedPushesLocked` in `service.go` to recover `status = 'PUSHING'` → `'UNKNOWN'` in **both** `tally_voucher_logs` and `tally_expense_logs`.
- **Source Hash Drift (`ComputeExpenseSourceHash`):** Hash immutable fields of `expense_invoice` + sorted `expenses` lines: `ServiceProviderID`, `ShipmentID`, `Currency`, `InvoiceNo`, `NormalizedInvoiceDate`, `IsPaidByClearingAgent`, `ClearingAgentID`, `CHAReimburseInvoiceNo`, `NormalizedCHADate`, `RoundOffPaise`, and per-line `(ExpenseTypeID, AmountPaise, CGSTPaise, SGSTPaise, IGSTPaise, TDSPaise)`. Exclude operator Preview overrides (`VoucherDate`, `PrimaryRefNo`, `Narration`).
- **Soft-Delete Guard (`expenses/service.go`):** Before soft-deleting an `expense_invoice` in `DeleteExpenseInvoice`, check `tally_expense_logs` for any active lock (`PUSHING`, `PUSHED`, `UNKNOWN`, `INCIDENT`, `MANUAL_DONE`) and block deletion with an actionable message until `UndoManualEntryDone` / `ResetPushLock` is run.
- **New `ControlService` RPC Methods (all classified in `readonly_guard_dev.go` & `readonly_guard_test.go`, and gated by `tally.push` for mutations / `data.read` for reads):**
  - Read-only (allow-listed in `readonly_guard_dev.go`):
    - `GetExpenseMappings() (models.TallyExpenseMappingsBundle, error)`
    - `ListEligibleExpenseInvoices(search string) ([]models.TallyExpenseQueueRow, error)`
    - `PreviewExpenseVouchers(expenseInvoiceID string) (models.TallyExpensePreviews, error)`
    - `ListExpensePushLogs(expenseInvoiceID string) ([]models.TallyExpenseLog, error)`
    - `ScanTallyExpenseMatches(expenseInvoiceIDs []string) ([]models.TallyExpenseScanMatch, error)` *(read-only TDL allocation scan)*
  - Mutating / Live Tally (blocked in `readonly_guard_test.go`, require `tally.push`):
    - `SaveExpenseMappings(in models.TallyExpenseMappingsInput) (models.TallyExpenseMappingsBundle, error)`
    - `RunExpenseSafetyCheck(req models.TallyExpensePushRequest) (models.TallySafetyReport, error)`
    - `ExportExpenseVoucherXML(req models.TallyExpensePushRequest) (models.TallyXMLResult, error)`
    - `PushExpenseVoucher(req models.TallyExpensePushRequest) (models.TallyPushResult, error)`
    - `PushBothExpenseVouchers(billReq, chaReq models.TallyExpensePushRequest) (models.TallyExpensePushBothResult, error)`
    - `VerifyExpensePushStatus(logID string) (models.TallyVerifyResult, error)`
    - `ResetExpensePushLock(logID, reason string) error`
    - `MarkExpenseManualDone(req models.TallyExpenseManualDoneRequest) (models.TallyExpenseManualDoneResult, error)`
    - `BulkMarkExpenseManualDone(items []models.TallyExpenseManualDoneRequest) (models.TallyExpenseBulkManualDoneResult, error)`
    - `UndoExpenseManualDone(logID, reason string) error`
  - *(Reuse existing `GetSettings` / `SaveSettings`, `GetCachedMasters`, `TestConnection`, `SyncFromTally`, and update `backend/database/integrity/dependency_guard.go` `ParentChildRegistry` for `tally_service_provider_mappings`, `tally_expense_type_mappings`, and `tally_expense_logs`.)*

---

## 6. Frontend UI Design

1. **Sidebar & Routing (`AppShell.tsx`, `App.tsx`):**
   - Add `{ to: '/tally-expenses', label: 'Expense Vouchers', icon: Receipt, permission: 'data.read' }` under `tally-prime` (`desktopOnly: true`).
2. **New Page `TallyExpensesPage.tsx`:**
   - Mirrors `TallyPushPage.tsx`:
     - Status KPI cards (Ready, Needs Mapping, Finished, Attention Needed, Drift Detected).
     - Filters: Search (Vendor Inv No, Service Provider, CHA, Shipment Inv No, BOE No), Status filter (including `Needs Mapping`), Mode filter (`All`, `Direct Only`, `CHA Reimbursement Only`), **Hide finished** toggle (default ON), and **Show legacy** toggle (default OFF when `expense_go_live_date` is set).
     - Header action **"Scan Tally & Match"**: runs `ScanTallyExpenseMatches` (`data.read`) over visible queue rows and opens a confirmation modal to bulk-apply `MANUAL_DONE` (`tally.push`) with matched Tally MasterID and Voucher Number.
     - **Expense Voucher Queue** table showing: Vendor Inv No & Date, Service Provider (+ CHA badge & `CHA 377A · 1 of 2` group badge when sharing a CHA invoice), Shipment Inv / BOE, Expense Base / GST / TDS / Net Payable (whole INR), `Bill Status` badge, `CHA Transfer Status` badge (or `N/A`), `Drift` badge, and actions (**Mark Done** popover for `Bill` / `CHA` / `Both`, **Preview & Push**). Rows sharing a CHA invoice are grouped cleanly with ordered push indicator.
     - **Entry Finished Expenses** table (when Hide finished is ON) with **Undo Manual** and **Preview**.
3. **New Dialog `TallyExpensePreviewDialog.tsx`:**
   - Two tabs when `isPaidByClearingAgent == true` (`Expense Bill` + `CHA Reimbursement`), single tab when direct.
   - **Link Bill + CHA date & narration** toggle (default ON), Voucher Date picker, Header Reference, Voucher Number (only if `Manual` or `Automatic (Manual Override)`), editable Narration, and editable per-allocation `RefType` (`New Ref` / `Agst Ref`) with AUTO resolution reason tooltip.
   - Excel-style Dr/Cr table rendering Ledger Name, Ref No (with indented sub-rows for merged multi-bill allocations like `New Ref Gross` + `New Ref /TDS`), Ref Type, Debit (INR), Credit (INR).
   - 5-check Pre-Flight Safety Panel + **Export XML**, **Export Both XMLs** (sequential Phase 1a), **Push to Tally Prime**, **Push Both (Bill + CHA)** (with **Retry CHA only** if Bill succeeded and CHA failed), **Mark as Done Manually**, **Undo Manual Done**.
4. **Mapping & Settings Extensions (`TallyMappingPage.tsx` & `TallyAuditLogTab.tsx`):**
   - Add **Expense Voucher Settings** card (`expenseVoucherType` dropdown from `Journal`-parent cache, `expenseCgstLedger`, `expenseSgstLedger`, `expenseIgstLedger`, `expenseTdsLedger`, `expenseRoundOffLedger`, `expenseDefaultVoucherDate`, `expenseLineRefSource`, `expenseNarrationTemplate`, `expenseGoLiveDate`) in the Settings tab.
   - Add **Service Providers** tab (`ServiceProvider` → Tally Creditor Ledger, `lineRefSource`, `tdsLedger`, `narrationTemplate`, auto-suggest matching `Creditors- Expenses` cache + Bill-wise warning) and **Expense Types** tab (`ExpenseType` → Tally Expense Ledger + `narrationLabel`, with optional `+ mode override` sub-rows for `shipment_mode`).
   - Extend `TallyAuditLogTab.tsx` with a scope toggle (`Shipment Logs` | `Expense Logs`) supporting Verify, Reset, Undo Manual, and XML download for expense logs.

---

## 7. Builder Judgment Calls Made in This Spec (For Review)

1. **Dedicated `tally_expense_logs` table (instead of altering `tally_voucher_logs`):** Keeps `shipment_id NOT NULL REFERENCES shipments(id)` and existing `INVOICE`/`BOE` unique indexes untouched.
2. **No Delivery-Done gate on Expense Vouchers:** Expense invoices are often booked against vendor bills independently of factory delivery, and `shipments.boe_id` is treated as optional (warning only if missing).
3. **Hide Finished ON by default on `/tally-expenses`:** Matches `TallyPushPage.tsx` behavior so operators focus on pending expense entries.
4. **Line-level rounding with `PartyGross = Sum(RoundedDrLines)`:** Guarantees `Dr == Cr` in Tally XML without forcing a spurious ₹1 Round Off entry on fractional paise bills (`436`, `2026-27/TI00735`, `MAA2627-12334`).
5. **Block soft-deletion of `expense_invoices` with active Tally locks:** Prevents orphaned `tally_expense_logs` while still allowing edits (which trigger `ChangedAfterPush` drift detection).
6. **Allow offline XML export of `EXPENSE_CHA_REIMB` when `EXPENSE_BILL` is `XML_EXPORTED`:** Lets Phase 1a offline users export both XMLs (or use a sequential "Export Both XMLs" button in Preview) with an ordering warning, while live push still enforces `EXPENSE_BILL` posted first.
7. **Live duplicate matching by `PartyLedgerName` + `VendorRef` / `Gross|Net`:** Prevents false-positive duplicate blocks when multiple bills on the same shipment share `<ShipInvNo>/<ShipInvDate>` in `<REFERENCE>`.
8. **Include `ServiceProviderID`, `ShipmentID`, and `Currency` in `ComputeExpenseSourceHash`:** Reassigning a vendor or shipment after Tally push triggers `ChangedAfterPush` drift detection.

---

## 8. Verification Plan

- **Go Tests (`$env:CGO_ENABLED="1"; go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" -race ./...`):**
  - Migration `0034`: schema version `34`, table count `189`, new `tally_settings` columns, unique active push index on `tally_expense_logs`, `COLLATE NOCASE` on provider mappings & `(expense_type_id, shipment_mode)`.
  - Mapper (`expense_mapper_test.go`): full 12-row fixture suite from §9.17 (`630`, `36`, `623` with billwise-off `C&F-Air` + merged GST, `90` lowercase `/tds`, `80/81`, `431/432`, `230/231`, `232/233` `Agst Ref ADD`, `618` `NEAREST` 3,177/2,64,644 + drift banner, `581`, `57` party `Agst Ref` advance, `253/254` 1:1 split), stored-GST non-recomputation check (`80` = 5,495), `AUTO` ref source (`Air`/`AIR` vs `FCL`/`LCL`), mode-specific mapping fallback, narration template token omission, non-INR rejection.
  - XML (`xml_test.go`): golden-voucher diff against the 5 golden XMLs in §9.12, multi-`BILLALLOCATIONS.LIST` sign & sum checks, XML character escaping.
  - Safety & Service (`expense_service_test.go`): `EXPENSE_CHA_REIMB` blocked if `EXPENSE_BILL` not pushed/done (or allowed offline when `XML_EXPORTED` with warning); `PushBothExpenseVouchers` re-fetches pending bills + `BILL=PUSHED, CHA=FAILED` partial failure; Check 4 `ADD` vs `SETTLE` vs `NEW`; Check 5 allocation scan (`TLLIS102603590` flagged inside Vch 253) + `ScanTallyExpenseMatches`; `expense_go_live_date` filter; `XML_EXPORTED` adoption; `MANUAL_DONE` & `UndoManualEntryDone`; `SetDB` crash recovery of `PUSHING` → `UNKNOWN`; `DeleteExpenseInvoice` blocked when active Tally lock exists.
  - Guard & RBAC: `readonly_guard_test.go` exhaustive classification of all new `ControlService` methods; `tally.push` / `data.read` RBAC enforcement.
- **Frontend Tests (`npm run type-check`, `npm test`):**
  - `TallyExpenses.test.tsx`: queue filtering (`Hide finished`, `Show legacy`, `Direct` / `CHA` mode, `Needs Mapping`), `Scan Tally & Match` bulk confirm flow, manual-done marking & undo, preview dialog editing (linked date/narration toggle, ref-type override), multi-bill-allocation rendering, `Push Both` + `Retry CHA only` flow.
  - `TallyMapping.test.tsx`: Expense settings save, Service Provider (with `lineRefSource`, `tdsLedger`, `narrationTemplate`) & Expense Type (with `shipment_mode` overrides + `narrationLabel`) mappings + auto-suggest + bill-wise warning, Audit Log scope toggle.

---

## 9. Review — Improvements & Suggestions (Claude, 2026-12-18)

**Reviewed against:** all 17 PDFs in `Tally.Export\` (12 Bill vouchers + 5 CHA vouchers), migrations `0001`/`0007`/`0019`/`0032`, `models/tally.go`, `services/tally/{client,safety,mapper,service}.go`.

**Verdict:** The architecture (separate `tally_expense_logs`, reuse of the safety gate, state machine, drift hash, RBAC and guard) is sound. The **voucher content rules** don't yet match how ICI actually books expenses in Tally. The P0 items below change the mapper, the schema and Check 4. Fix them before coding starts, or the first live pushes will differ from the manual entries and could block valid CHA vouchers.

Priority key: **P0** = must change before implementation · **P1** = should change in this phase · **P2** = later phase / nice to have.

### 9.1 P0 — Voucher date is the booking date, not the invoice date (§3.3)

None of the samples uses the vendor invoice date or the CHA invoice date as the voucher date (436 only matches by chance):

| Tally Vch No | Vendor Inv Date | CHA Inv Date | **Voucher Date** |
|---|---|---|---|
| 630 (TI00671) | 29.09.26 | — | **30-Sep-26** |
| 36 (TI00735) | 28.10.26 | — | **2-Nov-26** |
| 90 (C/IL/0926/00960) | 21.09.26 | — | **6-Oct-26** |
| 57 (MAASI26-27-09019) | 14.10.26 | — | **2-Nov-26** |
| 618 / 581 (MOVEMAX) | 29.10.26 / 29.11.26 | — | **31-Oct-26 / 30-Nov-26** |
| 80 + 81 (069065) | 06.11.26 | 07.11.26 (448A) | **9-Nov-26 (both)** |
| 431 + 432 (071705) | 19.11.26 | 23.11.26 (482A) | **25-Nov-26 (both)** |
| 230–233 (KINVLCL / MAAGILI) | 09.10.26 / 15.09.26 | 14.10.26 (377A) | **16-Oct-26 (all four)** |
| 253 + 254 (YLLIS) | 16.09.26 | 16.11.26 (468A) | **18-Nov-26 (both)** |

**Change:**
1. Add the setting `expense_default_voucher_date TEXT NOT NULL DEFAULT 'TODAY' CHECK (… IN ('TODAY','VENDOR_INVOICE','CHA_INVOICE'))`. Use `TODAY` (the posting day) as the default, clamped into the books period. The date stays editable in Preview.
2. **The Bill and CHA vouchers share one date by default.** All 4 pairs have the same date. In Preview, use a single date picker with a "Link Bill + CHA date" toggle (default ON).
3. Validation:
   - Warn (don't block) if voucher date < vendor invoice date.
   - Warn if the CHA voucher date < CHA invoice date.
   - Block if the CHA voucher date < the Bill voucher date, because `Agst Ref` can't settle a future bill.
4. **`<REFERENCEDATE>` = the voucher date, not the vendor invoice date.** Every sample prints `Ref.: … dt. <voucher date>`. The date is already part of the ref string (`/DD.MM.YY`). Confirm with the golden XML in T1 (see 9.12).

### 9.2 P0 — CHA-side ref type must be resolved automatically per CHA invoice (§2 Goal 1, §4 `expense_cha_ref_type`)

One global `New Ref` / `Agst Ref` setting can't reproduce the samples:
- Vch **231** (KINVLCL): MANTHRA `New Ref 377A/14.10.26` 51,684 Cr + `New Ref 377A/14.10.26/TDS` 876 Dr.
- Vch **233** (MAAGILI, **same CHA invoice 377A**): MANTHRA `Agst Ref 377A/14.10.26` 19,855 Cr + `Agst Ref …/TDS` 337 Dr. This is an addition to the same bill, not a settlement.
- Vch **254** (YLLIS): MANTHRA `Agst Ref 468A/16.11.26`, because 468A already existed in Tally.

**Change:** Replace the `expense_cha_ref_type` setting with **AUTO resolution**, keeping a per-voucher override in Preview. Resolve `CHARef` and `CHATDSRef` independently:
1. **Live:** if `FetchPendingBills(CHA ledger)` contains the ref (case-insensitive), use `Agst Ref`. Otherwise use `New Ref`.
2. **Offline / fallback:** if another `tally_expense_logs` row with the same `clearing_agent_id` + `cha_ref_no` is in `PUSHING/PUSHED/UNKNOWN/MANUAL_DONE/XML_EXPORTED`, use `Agst Ref`. Otherwise use `New Ref`.
3. Preview shows the resolved type with its reason (e.g. "377A already exists in Tally (₹51,684 Cr pending) → Agst Ref").
4. In the queue, group rows that share a CHA invoice. Show a "CHA 377A · 1 of 2" badge and push the group in order.

Schema: add `clearing_agent_id TEXT NOT NULL DEFAULT ''` to `tally_expense_logs`, plus `CREATE INDEX idx_tally_expense_logs_cha ON tally_expense_logs(clearing_agent_id, cha_ref_no)`.

### 9.3 P0 — Check 4 must tell "settle" apart from "add to the same bill" (§5.2 Check 4)

Vch 233 posts `Agst Ref 377A` **Cr** against a bill that is already **Cr** pending (51,684). The current rule ("`|pending| >= amount` with compatible sign") would block it or judge it wrongly.

**Change:** add `Purpose` (`NEW` | `SETTLE` | `ADD`) to `TallyVoucherBillAllocation`, set by the mapper:

| Allocation | Purpose | Check 4 rule |
|---|---|---|
| Vendor side of CHA voucher (`Agst Ref VendorRef` Dr, `Agst Ref VendorRef/TDS` Cr) | `SETTLE` | The bill must exist **on the opposite side**, and `|pending| >= amount`. Otherwise block with "Vendor bill already paid/partly paid". |
| CHA side resolved to `Agst Ref` (9.2) | `ADD` | The bill only needs to exist. Show a warning with the new bill total (e.g. 377A: 51,684 → 71,539). |
| Party side `Agst Ref` against an advance (9.6) | `SETTLE` | Same as the first row. |
| Any `New Ref` | `NEW` | If a bill with the same name already exists on the **same side**, treat it as a probable duplicate: block, using the Check 5 message. |

In `PushBothExpenseVouchers`, **re-fetch pending bills after the Bill push succeeds**. Don't reuse the list fetched for the Bill check, because the CHA `SETTLE` check needs the bill that was just created. If the Bill push succeeds and the CHA push fails, the result must be `BILL=PUSHED, CHA=FAILED`, and Preview must offer "Retry CHA only".

### 9.4 P0 — Expense ledgers depend on shipment mode (§4 `tally_expense_type_mappings`)

The samples use mode-specific ledgers: `Clearing&Forwarding-Air`, `Warehouse Charges-Air`, `Transport Charges-Air` (436, air), `Warehouse Charges-LCL` (sea LCL), `Freight & Transport - Import Air`, `LCL Charges`, `Container Charges`. If the app has one expense type such as "Warehouse Charges", a mapping keyed only on `expense_type_id` can't choose `-Air` or `-LCL`.

**Change:** `tally_expense_type_mappings` gets `shipment_mode TEXT NOT NULL DEFAULT ''` (`''` = any mode / fallback). Replace `UNIQUE(expense_type_id)` with `UNIQUE(expense_type_id, shipment_mode)`.
- **Resolver order:** exact `shipments.shipment_mode` match → `''` fallback → unmapped (row status `Needs Mapping`).
- **Mapping UI:** one row per expense type, with an optional "+ mode override" sub-row.
- Before writing the migration, list the live `expense_types` and `shipment_modes` values for ICI and use them in the tests.

### 9.5 P0 — Ref source varies by vendor and mode, not one global setting (§3.3, §4 `expense_line_ref_source`)

- **Vendor ref on expense lines and header:** 436 (MANTHRA, air clearing: `436/31.10.26`), 618 and 581 (MOVEMAX air freight: `MAA2627-12334/29.10.26`).
- **Shipment invoice ref:** every sea/LCL sample (CU Global, Ennore, Kailash, Freightbridge, J-ARK, Total Transport, Yasuda).

**Change:**
- `expense_line_ref_source` gets a new default `'AUTO'`: Air → `VENDOR_INVOICE`, every other mode → `SHIPMENT_INVOICE`. Keep `SHIPMENT_INVOICE` and `VENDOR_INVOICE` as explicit values.
- Add `line_ref_source TEXT NOT NULL DEFAULT 'INHERIT'` (`INHERIT` | `SHIPMENT_INVOICE` | `VENDOR_INVOICE`) to `tally_service_provider_mappings` for per-vendor overrides.
- Header `<REFERENCE>` follows the same resolved source (436 header = `436/31.10.26`).

### 9.6 P1 — Party `Agst Ref` when a bill already exists (advance paid before booking)

Vch **57** (MAASI26-27-09019, J-ARK) books the party with **`Agst Ref`** for both gross (32,340 Cr) and `/TDS` (548 Dr). The bill name already existed on J-ARK, most likely from an advance paid against the vendor ref.

**Change:** for the party allocation, the ref type is AUTO:
- Live pending bill with the same name on the **opposite (Dr) side** → `Agst Ref` (`SETTLE`, settles the advance).
- Same name on the **same (Cr) side** → probable duplicate → block.
- Otherwise → `New Ref`.
- Offline: `New Ref`, with the warning "Check the vendor ledger for advances against this ref".

Every allocation's ref type can be overridden in Preview. Vch 232 and 57 also use `Agst Ref` on the GST and expense lines, which looks like operator habit. Keep `New Ref` as the default for those lines.

### 9.7 P1 — Group Dr lines by ledger and merge identical allocations (§2 Goal 1)

The spec emits "one Dr entry per `expenses` row". The samples keep **one ledger entry per Tally ledger**:
- Vch 253: `LCL Charges` 19,030 with allocations 16,530 + 2,500.
- Vch 623: `CGST Receivable` 460 with allocations 194 + 225 + 41, all on the same ref `436/31.10.26`.

**Change:**
1. Group expense Dr lines by resolved ledger, in first-occurrence order (`created_at, id`). Each GST head stays one entry.
2. Inside an entry, **merge allocations with the same `(RefType, RefNo)`** by summing them, so 436 CGST becomes one `New Ref 436/31.10.26 460 Dr`. The balance effect is identical, and it avoids repeated `New Ref` names in one entry on import. Keep allocations with different refs as separate rows.
3. The preview sub-rows show the merged allocations.

Grouping only matters when two expense types map to the same ledger (expense lines are unique per `(expense_invoice_id, expense_type_id)`, migration `0007`) or when bills are clubbed (9.10). It still has to be deterministic.

### 9.8 P1 — Rounding: MAA2627-12334 is not a valid golden equality case (§3.2, §8)

Tally voucher 618 shows CGST/SGST **3,176.00** each and gross **2,64,642**. The spec says the database holds **3,176.96**. Nearest rounding then gives **3,177** each and gross **2,64,644**, so the app's voucher will differ from the historical manual entry by ₹2. The operator truncated the paise.

**Decision needed (recommended: keep nearest rounding):**
- The mapper test for MAA2627-12334 should assert the app's own result (3,177 / 2,64,644), check that the drift banner shows, and **not** diff against the PDF.
- Only if the accounts team confirms they always truncate paise: add `expense_gst_rounding TEXT NOT NULL DEFAULT 'NEAREST' CHECK (… IN ('NEAREST','FLOOR'))`.

Related check: vch 80 has CGST **5,495**, but 9% × 61,049 = 5,494.41. Tally holds the vendor's printed GST, so the mapper must use the stored `cgst_amount_paise` / `is_manual_gst` values and **never recompute from rates**. Add an assertion for this.

### 9.9 P1 — Duplicate detection must not depend on voucher type or `PARTYLEDGERNAME` (§2 Anti-Goal 3, §5.2 Check 5)

- Historical manual entries may sit under another journal voucher type.
- In a CHA journal, Tally's header `PARTYLEDGERNAME` can be either party.
- Vch 253 holds **two** vendor bill refs (YLLIS + TLLIS).
- Vch 90 uses lowercase `/tds`.

**Change:** after the RemoteID and manual-number checks, Check 5 scans FY vouchers (any `Journal`-family type) for a ledger entry on the **service-provider ledger** that has an allocation named `VendorRef` (case-insensitive, also matching the `/TDS` suffix in any case):

| Voucher | Found allocation | Result |
|---|---|---|
| `EXPENSE_BILL` | `VendorRef` **Cr** (New or Agst) on the vendor ledger | Duplicate → block, show Tally Vch No, offer **Mark Done (adopt)**. |
| `EXPENSE_CHA_REIMB` | `VendorRef` **Dr Agst Ref** on the vendor ledger + `CHARef` on the CHA ledger | Already transferred → block / adopt. |

Keep the shipment-ref + amount rule only as a non-blocking warning. Add a test: pushing TLLIS102603590 as its own invoice must be flagged because its ref already sits inside vch 253.

### 9.10 P1 — Clubbed bills (YLLIS + TLLIS) — keep the Non-Goal, but document what happens

Vch 253/254 club two Yasuda bills (YLLIS 19,506 + TLLIS 2,950) into one Bill voucher and one CHA voucher. All TDS (381 on a 19,030 base) went on `YLLIS…/TDS`.

- **Phase 1 (1:1):** the app produces 2 Bill + 2 CHA vouchers. TDS is split per bill, 331 + 50 = 381, so ledger balances match the clubbed entry.
- Write this into §2 Non-Goals so the accountant expects it.
- **P2:** add "Club bills" for the same service provider + shipment + CHA invoice. The party gets one allocation per vendor ref, and TDS is allocated per bill.

### 9.11 P1 — Bootstrapping the 180 existing invoices

Most of the 180 production invoices are probably already in Tally. On day 1 the queue would show them as `Ready`, and the duplicate risk would depend on the operator clicking Mark Done 180 times.

**Change:**
1. Add the setting `expense_go_live_date TEXT NOT NULL DEFAULT ''`. Invoices dated before it are hidden from the queue by default, behind a "Show legacy" toggle.
2. Add a read-only **"Scan Tally & Match"** bulk action. It runs the 9.9 allocation scan for every visible row and proposes `MANUAL_DONE` (with Tally MasterID and Vch No) for matches. The operator confirms in one dialog. The action is classified `data.read` for the scan and `tally.push` for the confirm.

### 9.12 P1 — Golden XML baseline (T1): export these specific vouchers

| Golden file | Tally Vch | Why |
|---|---|---|
| `golden_expense_bill_mixed.xml` | **623** (436) | Billwise-off ledger + billwise-on ledgers + multi-allocation GST + vendor ref source |
| `golden_expense_bill.xml` | **431** (071705) | Plain LCL bill, shipment ref source |
| `golden_expense_cha_reimb.xml` | **432** (071705) | CHA pair, `New Ref` on CHA |
| `golden_expense_cha_agst.xml` | **233** (MAAGILI) | `Agst Ref` **ADD** on CHA side |
| `golden_expense_party_agst.xml` | **57** (MAASI) | Party `Agst Ref` (advance) |

From these, confirm:
- `REFERENCEDATE`
- `PARTYLEDGERNAME` and `ISPARTYLEDGER` on **both** ledgers of a CHA voucher
- `ISDEEMEDPOSITIVE` on allocations
- `VCHENTRYMODE`
- whether Tally re-splits merged allocations

### 9.13 P1 — Voucher numbering

Expenses Journal numbers in the samples don't follow date order: 630 on 30-Sep, 36 and 57 on 2-Nov, 90 on 6-Oct, 230 on 16-Oct, 618/623 on 31-Oct. The voucher type is probably `Automatic (Manual Override)`, or there are several series or voucher types.

**Change:**
- Read `numbering_method` for the chosen type from `tally_voucher_type_cache`.
- Send `VOUCHERNUMBER` only when the method is `Manual`, or when the operator typed one under Manual Override.
- In Settings, pick the voucher type from the cached list (parent = Journal) rather than free text.
- Check in T1 whether ICI has more than one Journal-family voucher type for expenses.

### 9.14 P1 — Narration: make it a template

Real narrations vary by vendor:
- "Container Charges **Paid for** Inzi controls korea … for Rs34350" (gross amount, no TDS clause)
- "LCL Consignment Warehouse Charges for … and TDS deducted … @ 2% Rs 61049" (base amount)
- "AIR freight Charges **Bill Accounted for** BS TECHNICS … on TDS Calculated for Basic Value of Rs 258290 @ 2% Rs 5166"

The expense label is descriptive text ("LCL Consignment Warehouse Charges"), not the ledger name.

**Change:**
1. Add `expense_narration_template TEXT NOT NULL` with tokens `{ExpenseLabel} {Supplier} {ShipInvRef} {BOERef} {BaseINR} {GrossINR} {TDSRate} {TDSINR}`.
   - Default: `{ExpenseLabel} for {Supplier} INVOICE NO {ShipInvRef}[ BOE No {BOERef}][ and TDS deducted @ {TDSRate}% on Rs {BaseINR} Rs {TDSINR}]`
   - A bracketed clause is dropped when any of its tokens is empty or 0.
2. Add `narration_template TEXT NOT NULL DEFAULT ''` (empty = inherit) to `tally_service_provider_mappings`.
3. Add `narration_label TEXT NOT NULL DEFAULT ''` (empty = ledger name) to `tally_expense_type_mappings`.
4. With multiple labels, `{ExpenseLabel}` joins the unique labels with ", ".
5. In Preview, editing the Bill narration also updates the CHA narration while the link toggle (9.1) is ON.

### 9.15 P2 — Smaller items

1. **TDS ledger per vendor:** every sample uses `TDS - Contract` (194C). Add `tds_ledger TEXT NOT NULL DEFAULT ''` (empty = setting) to `tally_service_provider_mappings` for 194J/194I vendors.
2. **GST type sanity warning:** compare `service_providers.gstin[0:2]` with ICI's state code **33**. Intra-state should be CGST+SGST and inter-state IGST. Warn only. (CU Global = IGST, all others = CGST+SGST in the samples.)
3. **Queue status `Needs Mapping`:** show it when a service provider, the CHA, or any expense type/mode is unmapped, before the operator opens Preview.
4. **Case-insensitive ref compare everywhere:** the `/tds` vs `/TDS` difference in vch 90.
5. **Re-push after RESET:** keep the deterministic RemoteID, as the shipment engine does. ResetPushLock already proves the voucher is absent by REMOTEID.

### 9.16 Schema deltas for `0034` (summary of 9.1–9.15)

```sql
-- tally_settings
ALTER TABLE tally_settings ADD COLUMN expense_default_voucher_date TEXT NOT NULL DEFAULT 'TODAY'
  CHECK (expense_default_voucher_date IN ('TODAY','VENDOR_INVOICE','CHA_INVOICE'));
-- expense_line_ref_source: default 'AUTO'; CHECK IN ('AUTO','SHIPMENT_INVOICE','VENDOR_INVOICE')
-- DROP expense_cha_ref_type (AUTO resolution, 9.2)
ALTER TABLE tally_settings ADD COLUMN expense_narration_template TEXT NOT NULL DEFAULT '<default in 9.14>';
ALTER TABLE tally_settings ADD COLUMN expense_go_live_date TEXT NOT NULL DEFAULT '';
-- optional (9.8): expense_gst_rounding TEXT NOT NULL DEFAULT 'NEAREST' CHECK (… IN ('NEAREST','FLOOR'))

-- tally_service_provider_mappings (+)
line_ref_source TEXT NOT NULL DEFAULT 'INHERIT' CHECK (line_ref_source IN ('INHERIT','SHIPMENT_INVOICE','VENDOR_INVOICE')),
tds_ledger TEXT NOT NULL DEFAULT '' COLLATE NOCASE,
narration_template TEXT NOT NULL DEFAULT ''

-- tally_expense_type_mappings: drop UNIQUE(expense_type_id)
shipment_mode TEXT NOT NULL DEFAULT '',
narration_label TEXT NOT NULL DEFAULT '',
UNIQUE (expense_type_id, shipment_mode)

-- tally_expense_logs (+)
clearing_agent_id TEXT NOT NULL DEFAULT '',
cha_ref_type_used TEXT NOT NULL DEFAULT '',          -- 'New Ref' | 'Agst Ref' (audit of AUTO result)
CREATE INDEX IF NOT EXISTS idx_tally_expense_logs_cha ON tally_expense_logs(clearing_agent_id, cha_ref_no);
```
The table count stays **189**. Only columns and indexes change.

### 9.17 Mapper test fixtures from the 17 PDFs (whole INR, expected Tally output)

| # | Tally Vch | Vendor ref (party) | Expense ledger(s) → line ref | CGST | SGST | IGST | TDS | Gross (party Cr) | Net | CHA voucher |
|---|---|---|---|---|---|---|---|---|---|---|
| 1 | 630 | 2026-27/TI00671/29.09.26 (CU Global Logistics) | Container Charges 29,110 → ShipRef ICKK-CHEN260827/27.08.26 | – | – | 5,240 | 582 | 34,350 | 33,768 | – |
| 2 | 36 | 2026-27/TI00735/28.10.26 (CU Global Logistics) | Container Charges 54,370 → ICKO-CHEN260911/11.09.26 | – | – | 9,787 | 1,087 | 64,157 | 63,070 | – |
| 3 | 623 | 436/31.10.26 (MANTHRA SHIPPING) | C&F-Air 2,150 (**no billwise**); Warehouse-Air 460; Transport-Air 2,500 → **VendorRef** | 460 | 460 | – | 102 | 6,030 | 5,928 | – |
| 4 | 90 | C/IL/0926/00960/21.09.26 (FREIGHTBRIDGE) | LCL Charges 27,829 → NBHS2026081409/14.08.26 | 2,505 | 2,505 | – | 557 | 32,839 | 32,282 | – |
| 5 | 80 / 81 | I24SL1126/069065/06.11.26 (Ennore) | Warehouse-LCL 61,049 → ICK-ICI260915SEA/15.09.26 | **5,495** (vendor value) | 5,495 | – | 1,221 | 72,039 | 70,818 | MANTHRA **New Ref** 448A/07.11.26 |
| 6 | 431 / 432 | I24SL1126/071705/19.11.26 (Ennore) | Warehouse-LCL 45,671 → ICKK-CHEN261014/14.10.26 | 4,110 | 4,110 | – | 913 | 53,891 | 52,978 | MANTHRA **New Ref** 482A/23.11.26 |
| 7 | 230 / 231 | KINVLCL262715765/09.10.26 (Kailash) | Warehouse-LCL 43,800 → DEVP/INZI260730-01/30.07.26 | 3,942 | 3,942 | – | 876 | 51,684 | 50,808 | MANTHRA **New Ref** 377A/14.10.26 |
| 8 | 232 / 233 | MAAGILI260900290/15.09.26 (TOTAL TRANSPORT) | LCL Charges 16,827 → DEVP/INZI260730-01/30.07.26 | 1,514 | 1,514 | – | 337 | 19,855 | 19,518 | MANTHRA **Agst Ref (ADD)** 377A/14.10.26 |
| 9 | 618 | MAA2627-12334/29.10.26 (MOVEMAX) | F&T Import Air 2,58,290 → **VendorRef** | 3,176 Tally / **3,177 app** | same | – | 5,166 | 2,64,642 Tally / **2,64,644 app** | – | – |
| 10 | 581 | MAA2627-12682/29.11.26 (MOVEMAX) | F&T Import Air 4,23,234 → **VendorRef** (partial GST) | 4,467 | 4,467 | – | 8,465 | 4,32,168 | 4,23,703 | – |
| 11 | 57 | MAASI26-27-09019/14.10.26 (J-ARK) | LCL Charges 27,406 → BS-IZ260908L/08.09.26 | 2,467 | 2,467 | – | 548 | 32,340 (**Agst Ref**) | 31,792 | – |
| 12 | 253 / 254 | YLLIS102602591/16.09.26 + TLLIS102603590/11.11.26 (YASUDA) | LCL Charges 16,530 + 2,500 → DEVP/INZI260827-01/27.08.26 | 1,488 + 225 | same | – | 381 | 19,506 + 2,950 | 22,075 | MANTHRA **Agst Ref** 468A/16.11.26 — **clubbed, Phase 1 = 2 vouchers (9.10)** |

**All CHA vouchers:**
- Header `REFERENCE` = `VendorRef/TDS`.
- The vendor line is Dr Net with `Agst Ref VendorRef` Dr Gross + `Agst Ref VendorRef/TDS` Cr TDS.
- The CHA line is Cr Net with `CHARef` Cr Gross + `CHARef/TDS` Dr TDS.
- The narration is identical to the Bill narration.
- The date equals the Bill date.

### 9.18 Suggested edits to earlier sections (for the implementer)

- **§2 Goal 1:**
  - "one per `expenses` row" → "grouped by resolved ledger (9.7)"
  - `expense_cha_ref_type` → AUTO (9.2)
  - Party ref type → AUTO (9.6)
- **§2 Non-Goals:** add the clubbed-bill consequence (9.10).
- **§3.3:**
  - Default Voucher Date → 9.1
  - `<REFERENCEDATE>` → voucher date (9.1)
  - Ref source → AUTO / per vendor (9.5)
  - Narration → template (9.14)
- **§4:** apply 9.16.
- **§5.2:**
  - Check 4 → purpose-aware (9.3)
  - Check 5 → allocation scan (9.9)
  - `PushBoth` → re-fetch pending bills, partial-failure state (9.3)
- **§6:**
  - Linked date/narration toggle (9.1, 9.14)
  - `Needs Mapping` status (9.15)
  - CHA group badge (9.2)
  - "Scan Tally & Match" + go-live date (9.11)
  - Mode-override rows in Expense Types mapping (9.4)
- **§8:**
  - Replace the PDF list with the 9.17 fixture table
  - Add the 5 golden files (9.12)
  - Add tests: AUTO CHA ref (first = New, second = Agst), Check 4 ADD vs SETTLE, TLLIS duplicate inside vch 253, go-live filter, mode-specific mapping fallback
