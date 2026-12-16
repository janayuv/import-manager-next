# Design: Tally Prime Integration — Invoice Entry, BOE Entry, Preview Gate & Name Mapping

**Date:** 2026-12-16  
**Status:** Revision 3 Applied (Ready for Implementation Plan)  
**Approach:** Option A — Live Tally Prime XML-over-HTTP (`localhost:9000` or LAN) + Pre-Flight Safety Gate + XML File Export Fallback  
**Review Applied:** [2026-12-16-tally-prime-integration-review.md](./2026-12-16-tally-prime-integration-review.md)

---

## 1. Intent & Why

Import Manager already computes commercial invoice totals, customs duty breakdowns (`BCD`, `SWS`, `IGST`, `Interest / Fine / Penalty`, `Round-off`), and shipment clearance milestones (`BOE`, `Delivery Date`). Currently, accounting teams must manually re-key two vouchers into **Tally Prime** for every cleared import shipment:

1. **Commercial Invoice Purchase Voucher** (`Invoice Value × BOE Exchange Rate`)
2. **Bill of Entry Customs Duty Voucher** (`IGST Receivable (IMPORT)`, `Customs Duty Paid(Raw Matl)`, `Customs Duty Advance`)

Manual entry is slow and prone to rounding, reference, and narration errors. At the same time, **Tally Prime company data must never be damaged, overwritten, or corrupted**. Therefore, the integration must:
- Show an exact **Excel-style Dr/Cr voucher preview** first and push only after explicit operator confirmation.
- Enforce **multi-layer safety gates** (Create-only XML, loaded Tally company GUID lock, books period & lock-date check, live ledger & voucher-type verification, Dr=Cr whole-INR balance check, `PUSHING`/`UNKNOWN` outcome locking, and dual local + live Tally duplicate prevention).
- Provide a **dedicated Name Mapping module** so Import Manager supplier names, goods categories, duty heads, and voucher types map cleanly to exact Tally Prime ledger and voucher type names.

---

## 2. Goals, Non-Goals & Anti-Goals

### Goals
1. **Exact Voucher Structures (Accounting / As-Voucher Mode, Whole INR, No Decimals):**
   - **Invoice Entry (`Purchase` voucher):**
     - `Amount = roundHalfAwayFromZero(InvoiceValue × BOEExchangeRate)` (0 decimals, computed via `pkg/finance/money`, see §3.2)
     - `Cr` Mapped Supplier Ledger — Ref displayed: `<InvoiceNumber>/<InvDate DD.MM.YY>` (`invoice_supplier_ref_type`, default `New Ref`)
     - `Dr` Mapped Purchase Ledger (e.g., `Raw Materials - Imported`) — Ref displayed: `<InvoiceNumber>/<InvDate DD.MM.YY>`
     - `Narration`: `Being <GoodsCategory> Cleared <SupplierDisplay> Inv No: <InvNo>/<InvDate DD.MM.YY> <Currency> :<InvoiceValueFormatted> Exch Rate:<ExchRateFormatted> Bill of Entry No: <BENo>/<BEDate DD.MM.YY> Customs Duty Paid: Rs.<CustomsDutyGrandTotal>`
   - **BOE Entry (`Import Purchases` voucher):**
     - `Dr` `IGST Receivable (IMPORT)` = `toRupees(IGSTTotal)` *(omitted in XML if `0`, see §3.2)* — Ref displayed: `<InvoiceNumber>/<InvDate DD.MM.YY>`
     - `Dr` `Customs Duty Paid(Raw Matl)` = `grandTotalINR - igstINR` *(omitted in XML if `0`, e.g., CEPA 0% BCD/SWS; asserted equal to `BCDTotal + SWSTotal + Interest + RoundOffAdjustment`)* — Ref displayed: `<InvoiceNumber>/<InvDate DD.MM.YY>`
     - `Cr` `Customs Duty Advance` = `grandTotalINR` (`toRupees(CustomsDutyTotal)`) — Ref displayed: `<boe_ref_prefix><BENo>/<BEDate DD.MM.YY>` (`boe_advance_ref_type`, default `New Ref`)
     - `Narration`: `Being Custom Duty Paid <SupplierDisplay> Inv No:<InvNo>/<InvDate DD.MM.YY> Bill of Entry No <BENo>/<BEDate DD.MM.YY> Rs.<CustomsDutyGrandTotal>`
   - **Ref Display vs. XML Rule:** Ref No and Ref Type are **displayed** on every Preview row, while `<BILLALLOCATIONS.LIST>` is **sent in Tally XML only** for ledgers whose synced Tally master has `is_billwise_on = true`.
2. **Default Voucher Date:** Defaults to the shipment's **Delivery Date** (`COALESCE(NULLIF(TRIM(factory_delivery_date), ''), NULLIF(TRIM(date_of_delivery), ''), '')`), normalized via `validation.NormalizeDate` and editable in Preview. If Delivery Date is empty, block push until the operator enters a valid Voucher Date in Preview.
3. **Preview → Verify → Push Workflow:** Operators inspect the full Dr/Cr voucher table, optionally adjust Date / Ref No / Narration, run the live Pre-Flight Safety Check, and explicitly click **Push to Tally Prime** (or **Push Both** sequentially, or **Download Tally XML** as an offline/Phase 1a fallback).
4. **Separate Name Mapping & Settings Module:** Per-company configuration for Tally HTTP URL (loopback or private LAN), Company Lock (GUID + Name), Books Lock Date, Ref Types, Timeouts, Voucher Types, Duty/Advance Ledgers, Default Purchase Ledger, **Supplier → Tally Ledger** mappings, and **Goods Category → Purchase Ledger** mappings, backed by **read-only Ledger & Voucher Type sync from Tally Prime**.

### Non-Goals
- **No Inventory / Stock Item Lines:** Vouchers are posted in **Accounting / As-Voucher mode** (`ISINVOICE="No"`, `ALLLEDGERENTRIES.LIST`), matching both reference Excel sheets. Stock item allocation (`ALLINVENTORYENTRIES.LIST`) is out of scope.
- **No `Alter`, `Delete`, or `Cancel` Operations on Tally:** Import Manager never modifies or deletes existing Tally vouchers.
- **No Auto-Creation of Tally Masters:** Import Manager never creates Ledgers or Voucher Types inside Tally Prime. Unmapped or missing Tally masters hard-block the push with actionable instructions.
- **No Automatic Background Pushing:** Every Tally push requires explicit human review and click-to-push.
- **RoDTEP Scope:** RoDTEP is not shown or split; the BOE voucher always uses gross `CustomsDutyTotal`.

### Anti-Goals (Tally Data Safety Invariants)
1. **Never touch Tally `.900` binary files or drive Tally UI via macros.** Communicate solely via Tally Prime's official XML-over-HTTP server (loopback or private LAN only) or user-imported `.xml` file.
2. **Never push unless the configured Tally Company (`tally_company_guid` primary, name fallback) is loaded in Tally Prime.**
3. **Never push an unbalanced (`Dr ≠ Cr`), zero/negative, or drifted (`grandTotalINR - igstINR != componentSum`) voucher.**
4. **Never treat an ambiguous network timeout as `FAILED`:** Ambiguous writes transition to `UNKNOWN` and hold the local lock until **Verify in Tally** confirms absence or presence via `REMOTEID`.
5. **Never accept `ALTERED > 0` from Tally:** Success requires `CREATED == 1 && ALTERED == 0 && ERRORS == 0` with empty `LINEERROR`. Any `ALTERED > 0` is recorded with `status = 'INCIDENT'` (retaining the active lock) and surfaced as a critical incident.
6. **Never send unescaped XML characters:** Build all XML payloads with Go's `encoding/xml` structs so characters like `&`, `<`, `>`, `"`, `'` and newlines in supplier names, invoice numbers, or narrations are safely escaped.

---

## 3. Source Data, Eligibility & Voucher Computation Rules

### 3.1 Source Data Resolution & Eligibility
Reuse `boe_entry.Service.LoadShipmentContext` (or extract its canonical query into a shared repository helper) so Tally and BOE Entry always agree on which BOE calculation is current (`ORDER BY created_at DESC LIMIT 1`, resolving `BOEID` from `shipments.boe_id` before `boe_calculations.boe_id`).

- **Shipment & Supplier (`shipments` JOIN `suppliers`):**
  - `SupplierID`, `SupplierName`, `SupplierShortName`
  - `InvoiceNumber`, `InvoiceDate`, `InvoiceCurrency`, `InvoiceValue`
  - `GoodsCategory`
  - `DeliveryDate = COALESCE(NULLIF(TRIM(factory_delivery_date), ''), NULLIF(TRIM(date_of_delivery), ''), '')`
- **BOE Details (`boe_details`):**
  - `BENumber`, `BEDate`, `Location` (port code for GST IMPG reconciliation if required by §T3)
- **BOE Calculation (`boe_calculations` unmarshaled into `BOECalcParams` / `BOECalculationResult`):**
  - Read only: `Params.ExchangeRate`, `Result.BCDTotal`, `Result.SWSTotal`, `Result.IGSTTotal`, `Result.Interest`, `Result.RoundOffAdjustment`, `Result.CustomsDutyTotal`, `Result.TotalInvoiceValue`.
- **Eligibility Rules (Queue & Pre-Flight):**
  A shipment is eligible for Tally Preview/Push **only when all hold**:
  1. Latest `boe_calculations.status = 'Reconciled'`
  2. Linked `boe_details` exists and `deleted_at IS NULL`
  3. `Result.HasBlockingBCDOverride == false`
  4. `Result.HasBlockingRoDTEPOverrun == false` *(blocks calculations with data errors without exposing RoDTEP details)*
  - Ineligible shipments display their reason badge (`Awaiting BOE Data`, `Discrepancy Found`, `BCD override`, `Calculation error`, `Missing BOE Link`).
- **Preview Cross-Check (Non-Blocking Warning):**
  If `math.Abs(shipment.InvoiceValue - result.TotalInvoiceValue) > 0.01`, display a prominent warning banner in Preview noting that the shipment invoice value differs from the customs-assessed invoice total.

### 3.2 Exact Integer Rounding & Dr/Cr Balance (`pkg/finance/money`)
All monetary conversions use **round half away from zero to whole rupee** via `backend/pkg/finance/money` (never raw `math.Round` on `float64` products):

- **Invoice Entry Amount (single round straight to whole rupees):**
  1. Resolve currency precision via `cur := money.GetCurrency(shipment.InvoiceCurrency)` (`ScaleFactor`: `1` for KRW/JPY, `100` for USD/EUR/INR, `1000` for BHD/KWD).
  2. Convert `shipment.InvoiceValue` to integer minor units (`invoiceMinor := int64(math.Round(shipment.InvoiceValue * float64(cur.ScaleFactor)))`).
  3. Express the currency-scaled exchange rate as `DecimalRate` and apply `money.ApplyRate` once directly to whole rupees (avoiding double-rounding through paise):
     ```go
     rate := money.DecimalRate{
         PPB: int64(math.Round(boeParams.ExchangeRate * float64(money.RateScale) / float64(cur.ScaleFactor))),
     }
     invoiceAmountINR, err := money.ApplyRate(invoiceMinor, rate) // whole rupees, rounded once
     ```
  - `Cr` Supplier Ledger = `invoiceAmountINR`, `Dr` Purchase Ledger = `invoiceAmountINR`. Block if `err != nil || invoiceAmountINR <= 0`.

- **BOE Entry Amounts:**
  Using `toRupees(v float64) int64 = money.RoundNearestRupee(money.RoundFloatToRupeePaise(v)) / 100`:
  ```go
  grandTotalINR      := toRupees(result.CustomsDutyTotal) // gross
  igstINR            := toRupees(result.IGSTTotal)
  customsDutyPaidINR := grandTotalINR - igstINR          // guarantees Dr == Cr by construction
  componentsINR      := toRupees(result.BCDTotal + result.SWSTotal + result.Interest + result.RoundOffAdjustment)
  if customsDutyPaidINR != componentsINR {
      // Blocks if OtherCustomsDutiesTotal or max(0, ...) clamp introduced drift
      return errorf("Customs Duty Paid by difference = %d, by components = %d (Δ %d)", customsDutyPaidINR, componentsINR, customsDutyPaidINR-componentsINR)
  }
  if igstINR < 0 || customsDutyPaidINR < 0 || grandTotalINR <= 0 {
      return errorf("BOE duty amounts invalid (IGST=%d, DutyPaid=%d, GrandTotal=%d)", igstINR, customsDutyPaidINR, grandTotalINR)
  }
  ```
  - Voucher lines (omit any `Dr` line that is `0` from Tally XML since Tally rejects `AMOUNT = 0` ledger entries; display `"0 (omitted in XML)"` in Preview):
    - `Dr` `IGST Receivable (IMPORT)` = `igstINR` *(omitted in XML when `0`)*
    - `Dr` `Customs Duty Paid(Raw Matl)` = `customsDutyPaidINR` *(omitted in XML when `0`, e.g., CEPA 0% BCD/SWS)*
    - `Cr` `Customs Duty Advance` = `grandTotalINR`

### 3.3 Date, Reference & Narration Formatting
- **Date Normalization & `formatDDMMYY`:** Pass `shipment.InvoiceDate`, `boe.BEDate` (and `DeliveryDate` when non-empty) through `validation.NormalizeDate` before computing `formatDDMMYY` (`YYYY-MM-DD` → `DD.MM.YY`, e.g., `2026-10-08` → `08.10.26`) or XML `<DATE>`/`<EFFECTIVEDATE>` (`YYYYMMDD`). Block Preview push/export if `invoice_date` or `be_date` cannot be parsed.
- **Reference Numbers & Bill-wise Rule:**
  - `Primary Ref No` (`<InvoiceNumber>/<formatDDMMYY(InvoiceDate)>`, e.g., `CNF-2610-03/08.10.26`) is displayed on the Supplier, Purchase, IGST Receivable, and Customs Duty Paid rows in Preview, and set on the voucher header (`<REFERENCE>` = `<InvoiceNumber>/<formatDDMMYY(InvoiceDate)>`, `<REFERENCEDATE>` = normalized Invoice Date).
  - `BOE Ref No` (`<boe_ref_prefix><BENumber>/<formatDDMMYY(BEDate)>`, e.g., `4808561/02.11.26`) is displayed on the `Customs Duty Advance` row in Preview.
  - The `Ref Type` column in Preview displays the configured type per row (`invoice_supplier_ref_type` for Supplier; `boe_advance_ref_type` for Customs Duty Advance).
  - **XML rule:** `<BILLALLOCATIONS.LIST>` is emitted **only** for ledgers whose synced Tally master has `is_billwise_on == true`. If Supplier or Customs Duty Advance is synced as `is_billwise_on == false`, show a warning in the Mapping page (no manual override toggle that disagrees with Tally).
- **Exchange Rate & Number Formatting in Narration:**
  - `<InvoiceValueFormatted>`: formatted with exact minor-unit decimals from `money.GetCurrency(shipment.InvoiceCurrency).MinorUnitDecimals` (e.g., `KRW` → `0` decimals `20791296`; `USD`/`EUR` → `2` decimals `12500.00`).
  - `<ExchRateFormatted>`: Explicit per-100 currency table (`per100 = map[string]bool{"KRW": true, "JPY": true}`). For per-100 currencies, format `strconv.FormatFloat(math.Round(rate*100*1e6)/1e6, 'f', -1, 64) + "/100"` (e.g., `7.25/100`). For 1-unit currencies, format `strconv.FormatFloat(math.Round(rate*1e6)/1e6, 'f', -1, 64)` (e.g., `95.9`), eliminating floating-point artifacts such as `7.249999999999999`.
  - `Rs.<CustomsDutyGrandTotal>`: plain integer digits with no comma grouping (e.g., `Rs.325293`).
- **Default Narrations (editable in Preview):**
  - **Invoice Entry:**  
    `Being <GoodsCategory> Cleared <SupplierDisplay> Inv No: <InvNo>/<InvDate DD.MM.YY> <Currency> :<InvoiceValueFormatted> Exch Rate:<ExchRateFormatted> Bill of Entry No: <BENo>/<BEDate DD.MM.YY> Customs Duty Paid: Rs.<CustomsDutyGrandTotal>`
  - **BOE Entry:**  
    `Being Custom Duty Paid <SupplierDisplay> Inv No:<InvNo>/<InvDate DD.MM.YY> Bill of Entry No <BENo>/<BEDate DD.MM.YY> Rs.<CustomsDutyGrandTotal>`
  - `<SupplierDisplay>` resolves to `COALESCE(NULLIF(TRIM(supplier.short_name), ''), supplier.supplier_name)`.

---

## 4. Database Schema (`0032_tally_prime_integration.sql`)

All Tally tables live inside each company's encrypted SQLCipher database so multi-company switching (`bootstrap.go` `SetDB`) isolates Tally settings, mappings, and push logs per company.

1. **`tally_settings`** (singleton `id = 1 CHECK (id = 1)`, seeded via `INSERT OR IGNORE INTO tally_settings (id) VALUES (1)`):
   - `id INTEGER PRIMARY KEY CHECK (id = 1)`
   - `server_url TEXT NOT NULL DEFAULT 'http://localhost:9000'`
   - `tally_company_name TEXT NOT NULL DEFAULT ''`
   - `tally_company_guid TEXT NOT NULL DEFAULT ''`
   - `tally_lock_date TEXT NOT NULL DEFAULT ''` *(YYYY-MM-DD, books closed up to)*
   - `invoice_voucher_type TEXT NOT NULL DEFAULT 'Purchase'`
   - `boe_voucher_type TEXT NOT NULL DEFAULT 'Import Purchases'`
   - `default_purchase_ledger TEXT NOT NULL DEFAULT 'Raw Materials - Imported'`
   - `igst_ledger TEXT NOT NULL DEFAULT 'IGST Receivable (IMPORT)'`
   - `customs_duty_ledger TEXT NOT NULL DEFAULT 'Customs Duty Paid(Raw Matl)'`
   - `customs_advance_ledger TEXT NOT NULL DEFAULT 'Customs Duty Advance'`
   - `boe_ref_prefix TEXT NOT NULL DEFAULT ''`
   - `invoice_supplier_ref_type TEXT NOT NULL DEFAULT 'New Ref' CHECK (invoice_supplier_ref_type IN ('New Ref','Agst Ref'))`
   - `boe_advance_ref_type TEXT NOT NULL DEFAULT 'New Ref' CHECK (boe_advance_ref_type IN ('New Ref','Agst Ref'))`
   - `read_timeout_sec INTEGER NOT NULL DEFAULT 10`
   - `write_timeout_sec INTEGER NOT NULL DEFAULT 15`
   - `live_push_enabled INTEGER NOT NULL DEFAULT 0` *(Phase 1b gate; Administrator-only toggle)*
   - `last_synced_at TEXT NOT NULL DEFAULT ''`
   - `updated_at TEXT NOT NULL DEFAULT ''`
   - `updated_by TEXT NOT NULL DEFAULT ''`

2. **`tally_ledger_cache`**:
   - `name TEXT PRIMARY KEY COLLATE NOCASE`
   - `parent_group TEXT NOT NULL DEFAULT ''`
   - `is_billwise_on INTEGER NOT NULL DEFAULT 0`
   - `synced_at TEXT NOT NULL`

3. **`tally_voucher_type_cache`**:
   - `name TEXT PRIMARY KEY COLLATE NOCASE`
   - `parent_type TEXT NOT NULL DEFAULT ''`
   - `numbering_method TEXT NOT NULL DEFAULT ''` *(e.g. Automatic, Manual)*
   - `synced_at TEXT NOT NULL`

4. **`tally_supplier_mappings`**:
   - `id TEXT PRIMARY KEY`
   - `supplier_id TEXT NOT NULL UNIQUE REFERENCES suppliers(id)`
   - `tally_ledger_name TEXT NOT NULL COLLATE NOCASE`
   - `updated_at TEXT NOT NULL`
   - `updated_by TEXT NOT NULL`

5. **`tally_category_mappings`**:
   - `id TEXT PRIMARY KEY`
   - `goods_category TEXT NOT NULL UNIQUE COLLATE NOCASE`
   - `tally_purchase_ledger TEXT NOT NULL COLLATE NOCASE`
   - `updated_at TEXT NOT NULL`
   - `updated_by TEXT NOT NULL`

6. **`tally_voucher_logs`**:
   - `id TEXT PRIMARY KEY`
   - `shipment_id TEXT NOT NULL REFERENCES shipments(id)`
   - `boe_id TEXT NOT NULL DEFAULT ''`
   - `boe_calc_id TEXT NOT NULL DEFAULT ''`
   - `entry_kind TEXT NOT NULL CHECK (entry_kind IN ('INVOICE', 'BOE'))`
   - `voucher_type TEXT NOT NULL`
   - `voucher_date TEXT NOT NULL`
   - `total_amount_inr INTEGER NOT NULL`
   - `primary_ref_no TEXT NOT NULL`
   - `boe_ref_no TEXT NOT NULL DEFAULT ''` *(operator-confirmed or default BOE Ref No for Customs Duty Advance)*
   - `ref_type TEXT NOT NULL DEFAULT ''`
   - `narration TEXT NOT NULL`
   - `remote_id TEXT NOT NULL`
   - `status TEXT NOT NULL CHECK (status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT','FAILED','XML_EXPORTED','RESET'))`
   - `tally_master_id TEXT NOT NULL DEFAULT ''`
   - `tally_voucher_number TEXT NOT NULL DEFAULT ''`
   - `tally_company_guid TEXT NOT NULL DEFAULT ''`
   - `altered_count INTEGER NOT NULL DEFAULT 0`
   - `source_hash TEXT NOT NULL DEFAULT ''` *(hash of immutable source inputs only: amounts, invoice no./date, BE no./date, and `boe_calc_id`)*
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
     `CREATE UNIQUE INDEX IF NOT EXISTS idx_tally_active_push ON tally_voucher_logs(shipment_id, entry_kind) WHERE status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT');`
   - Query index:
     `CREATE INDEX IF NOT EXISTS idx_tally_logs_shipment ON tally_voucher_logs(shipment_id, entry_kind, pushed_at);`

---

## 5. Architecture & Tally Prime Safety Protocol

### 5.1 Golden Voucher Baseline & XML Builder (`backend/services/tally/`)
- **Golden Voucher Testdata (`T1`):** Before finalizing the XML builder, export one hand-entered `Purchase` voucher and one hand-entered `Import Purchases` voucher from the target TallyPrime company into `backend/services/tally/testdata/golden_purchase.xml` and `golden_import_purchases.xml`. Unit tests diff generated XML tag-by-tag against those golden baselines (verifying `DATE`, `EFFECTIVEDATE`, `PERSISTEDVIEW`, `PARTYLEDGERNAME`, `ISPARTYLEDGER`, `REFERENCE`, `REFERENCEDATE`, and any GSTR-2B IMPG BE No / BE Date / Port Code tags present on the golden IGST voucher).
- **`client.go` (Tally XML-over-HTTP Client):**
  - **Network Scope:** Validates `server_url` is loopback (`localhost`, `127.0.0.1`, `::1`) or a private LAN host (`ip.IsLoopback() || ip.IsPrivate()`). When `server_url` contains a hostname (e.g. `ACCOUNTS-PC`), resolve it via `net.LookupIP` and reject if any resolved address is public or link-local/cloud-metadata (`169.254.169.254`), because Tally HTTP has no authentication. Uses configurable `read_timeout_sec` (default 10s, allow up to 60s for large ledger syncs) and `write_timeout_sec` (default 15s).
  - **Read-Only Filtered TDL Collections (`Export Data`):**
    1. `GetLoadedCompanies()`: Fetches all **loaded** companies in Tally (`Name`, `GUID`, `BooksFrom`, `StartingFrom`, `EndingAt`, `CompanyNumber`).
    2. `FetchLedgers()`: Exports `Ledger` collection fetching `$Name`, `$Parent`, `$IsBillWiseOn`.
    3. `FetchVoucherTypes()`: Exports `VoucherType` collection fetching `$Name`, `$Parent`, `$NumberingMethod`.
    4. `FetchPendingBills(companyName, ledgerName)`: Used when `ref_type == 'Agst Ref'` to verify the exact bill exists and its pending balance `>= lineAmountINR`.
    5. `FindExistingVoucher(companyName, fyStart, fyEnd, voucherType, remoteID, refNo, amountINR)`: Filtered TDL `Voucher` collection (`FETCH` required fields only, `FILTER` on `RemoteId` or `(VoucherTypeName + Reference/BillRef + Amount)` across the **full Financial Year** of the voucher date — never full Day Book export).
  - **Create-Only Request (`Import Data`):**
    - `<STATICVARIABLES><SVCURRENTCOMPANY>...</SVCURRENTCOMPANY></STATICVARIABLES>`
    - `<VOUCHER REMOTEID="IMPMGR-<companyID>-<shipmentID>-<INVOICE|BOE>" VCHTYPE="..." ACTION="Create" OBJVIEW="Accounting Voucher View">`
    - `<ISINVOICE>No</ISINVOICE>`, `<REFERENCE>`, `<REFERENCEDATE>`, and `<ALLLEDGERENTRIES.LIST>` (Debit `<AMOUNT>` negative + `<ISDEEMEDPOSITIVE>Yes</ISDEEMEDPOSITIVE>`; Credit `<AMOUNT>` positive + `<ISDEEMEDPOSITIVE>No</ISDEEMEDPOSITIVE>`). For `Purchase` (Invoice Entry), explicitly set `<PARTYLEDGERNAME>` to the mapped supplier ledger; for `Import Purchases` (BOE Entry), follow whatever `testdata/golden_import_purchases.xml` uses (or omit `<PARTYLEDGERNAME>` if absent in the golden voucher).
    - **Strict Outcome Evaluation:** Success **only** when `CREATED == 1 && ALTERED == 0 && ERRORS == 0 && LINEERROR == ""`. Any `ALTERED > 0` records `status = 'INCIDENT'` with `altered_count`, surfaces a critical incident alert allowing only **Verify in Tally** or **Reset Push Lock**, and is **never** marked `PUSHED`. Captures `LASTVCHID` / `LASTMID` into `tally_master_id`.

### 5.2 Pre-Flight Safety Gate & Concurrency Control (`safety.go`, `service.go`)
1. **Concurrency & Switch Safety:** One service-level `sync.Mutex` wraps `PushVoucher`, `PushBothVouchers`, and `SetDB`, and `PushVoucher` captures `db := s.db` once at entry so `SwitchCompany` can never cross-write a log into another company's DB. While `SetDB` waits for an active push during `SwitchCompany`, surface `"Waiting for Tally push to finish"` in the UI status indicator.
2. **Pre-HTTP `PUSHING` Lock & Startup / Company-Open Recovery:**
   - Inside a SQLCipher transaction *before* calling Tally HTTP, insert the `tally_voucher_logs` row with `status = 'PUSHING'` (enforcing the partial unique index against double-clicks/concurrent windows).
   - If the HTTP call times out or encounters a transport error, update the row to `status = 'UNKNOWN'` (preserving the lock).
   - Run crash recovery (`UPDATE tally_voucher_logs SET status = 'UNKNOWN' WHERE status = 'PUSHING'`) both at app startup initialization **and** inside `SetDB` whenever another company's DB is opened/switched.
   - The UI provides **Verify in Tally** for `UNKNOWN` and `INCIDENT` rows, querying Tally by `REMOTEID` (read-only) to resolve to `PUSHED` (with `tally_master_id`) or `FAILED`.
3. **Mandatory Checks Re-Run Inside `PushVoucher`:** (The UI "Run Safety Check" is advisory only; `PushVoucher` re-runs all checks 1–5 immediately before transmitting):
   - **Check 1 (Local Lock & Eligibility):** Shipment satisfies §3.1 eligibility; no row in `PUSHING`/`PUSHED`/`UNKNOWN`/`INCIDENT` (unless adopting an `XML_EXPORTED` row via `REMOTEID` match).
   - **Check 2 (Math, Inputs & Books Period):** Normalized dates valid; `voucherDate >= BooksFrom` and within loaded Tally period and `> tally_lock_date`; if voucher date FY differs from BE date FY, emit FY-boundary warning; voucher type numbering is not un-supplied `Manual`; Dr == Cr; §3.2 invariants pass.
   - **Check 3 (Loaded Company Lock):** `tally_company_guid` (primary) or `tally_company_name` (fallback with warning) matches one of Tally's **loaded** companies (`GetLoadedCompanies`).
   - **Check 4 (Live Master & Bill-wise Verification):** Voucher type and all required ledgers exist (trimmed, case-insensitive match via `COLLATE NOCASE`, sending canonical Tally-cached spelling). If `ref_type == 'Agst Ref'`, verify pending bill exists in Tally with pending amount `>= lineAmount`.
   - **Check 5 (Live Duplicate Check):** Run `FindExistingVoucher` across the voucher date's Financial Year by `REMOTEID` and `(VoucherType, Ref/BillRef, Amount)`. If an `XML_EXPORTED` prior log matches `REMOTEID` in Tally, adopt it as `PUSHED` rather than re-pushing; otherwise block on any duplicate.
4. **Drift Detection After Push:** Compute `source_hash` and `source_snapshot_json` strictly from the immutable source inputs (`invoiceAmountINR`, `igstINR`, `customsDutyPaidINR`, `grandTotalINR`, `invoiceNumber`, `normalizedInvoiceDate`, `beNumber`, `normalizedBEDate`, `boeCalcID`) at push/export time — **excluding** operator Preview edits (`voucher_date`, `primary_ref_no`, `boe_ref_no`, `narration`), which are stored in their own columns. Queue recomputes the hash from current source records; if different, displays **"Changed after push"** with a field-level diff.
5. **XML Export Path (`ExportVoucherXML`):** Runs offline-safe local checks only (eligibility, math, mappings, normalized dates, `voucherDate > tally_lock_date`), skipping live Tally checks (`BooksFrom`, loaded company, live duplicates). Embeds `<SVCURRENTCOMPANY>`, deterministic `REMOTEID`, logs `XML_EXPORTED`, and displays `"Books period not verified (offline XML export)"` in the download dialog.
6. **Guarded Lock Reset (`ResetPushLock`):** Requires `PermTallyPush`, non-empty `reason`, and a live Tally `REMOTEID` check confirming the voucher is absent in Tally before updating `PUSHED` / `INCIDENT` → `RESET` (never deletes log rows).

### 5.3 RBAC, Audit Trail, Read-Only Guard & Desktop Scope
- **RBAC (`backend/services/security/rbac.go`):** Add `PermTallyPush = "tally.push"` (default-enabled for `Administrator` and `Manager` roles). Viewing queue/preview/mappings requires `PermDataRead`; saving settings/mappings, syncing from Tally, exporting XML, pushing, verifying, and resetting push lock require `PermTallyPush`. (Live push also checks `tally_settings.live_push_enabled == 1`, toggled only by `Administrator`).
- **Audit Logging:** Call `s.audit.RecordTableAuditTx` for settings saves, mapping saves, every push/export attempt + outcome, and every `ResetPushLock`.
- **Read-Only Guard (`readonly_guard_dev.go` & `readonly_guard_test.go`):**
  - **Allowed when `IMPORT_MANAGER_READ_ONLY=1`:** `ListEligibleShipments`, `GetSettings`, `GetMappings`, `GetCachedMasters`, `PreviewShipmentVouchers`, `ListPushLogs`.
  - **Blocked when `IMPORT_MANAGER_READ_ONLY=1`:** `TestConnection`, `SyncFromTally`, `RunSafetyCheck`, `SaveSettings`, `SaveMappings`, `ExportVoucherXML`, `PushVoucher`, `PushBothVouchers`, `VerifyPushStatus`, `ResetPushLock`.
  - Extend `readonly_guard_test.go` to assert every exported method on `tally.Service` is explicitly classified.
- **Mobile Exclusion:** Desktop-only feature; excluded from `mobile_sync` and mobile builds.

---

## 6. Frontend UI & User Flows

### 6.1 Navigation (`AppShell.tsx`, `App.tsx`)
Add a **Tally Prime** sidebar group:
- **Tally Voucher Push** (`/tally-push`) — `data.read` (actions gated by `tally.push`)
- **Tally Name Mapping** (`/tally-mapping`) — `data.read` (edits/sync gated by `tally.push`)
- Add quick **"Preview for Tally"** link on `ReconciledBOEPage.tsx` (`/tally-push?shipmentId=<id>`).

### 6.2 Tally Voucher Push Page (`/tally-push`)
- **Queue Table:** Lists shipments with BOE calculation & linked BOE, showing eligibility or push status badges (`Ready`, `Awaiting BOE Data`, `BCD override`, `Pending import in Tally`, `Pushed (Vch #...)`, `Verify in Tally (Unknown)`, `Incident (Altered in Tally)`, `Changed after push`, `Failed`).
- **Preview & Push Dialog:**
  - Independent tabs for **1. Invoice Entry (`Purchase`)** and **2. BOE Entry (`Import Purchases`)**, plus **Push Both** (sequential execution reporting each result independently with no cross-voucher rollback).
  - Editable `Voucher Date` (defaults to Delivery Date), `Primary Ref No`, `BOE Ref No`, `Narration` (with Reset to Default).
  - Excel-style preview grid (`Voucher Type | Date | Ledger | Ref No | Ref Type | Dr/Cr | Amount (INR) | Narration`) + Totals row (`Total Dr == Total Cr`).
  - Pre-Flight Safety Panel + `Run Safety Check`, `Download Tally XML` (shows `"Books period not verified (offline XML export)"` notice), `Confirm & Push to Tally` (disabled unless `live_push_enabled` and all checks pass), and `Verify in Tally` / `Reset Push Lock` for `UNKNOWN` and `INCIDENT` rows.

### 6.3 Tally Name Mapping & Settings Page (`/tally-mapping`)
- **Connection & Company Lock:** Loopback/LAN Server URL with port 9000 / firewall help text, configurable Read/Write timeouts, **Test & Sync from Tally**, **Use Currently Open Tally Company** (captures `tally_company_guid` + name), `tally_lock_date`, and Admin-only **Enable Live Push (Phase 1b)** toggle.
- **Voucher Types, Ref Types & Default Ledgers:** Searchable dropdowns from synced Tally cache (`Purchase`, `Import Purchases`, `Raw Materials - Imported`, `IGST Receivable (IMPORT)`, `Customs Duty Paid(Raw Matl)`, `Customs Duty Advance`), warnings if Supplier or Customs Duty Advance is non-bill-wise in Tally or if Voucher Type uses Manual numbering, plus `invoice_supplier_ref_type`, `boe_advance_ref_type`, and `boe_ref_prefix`.
- **Supplier → Tally Ledger & Goods Category → Purchase Ledger Tables:** Explicit save with optional non-auto-saving match suggestions.
- **Push History / Audit Tab:** Full `tally_voucher_logs` viewer (status, Tally Voucher No / MasterID, XML viewer/download, `Verify in Tally`, and guarded `Reset Push Lock`).

---

## 7. Phased Rollout & Required Verification

1. **Phase 1a (No Live Writes):** Migration `0032`, Mapping page, Read-only Tally Sync, Preview, and **Download Tally XML** (import into a **test copy** of the Tally company to validate against golden vouchers `T1` and confirm `D-2` outstanding report format).
2. **Phase 1b (Live Push):** Enable `live_push_enabled` after Phase 1a XML imports match cleanly.
3. **Mandatory Tests Before Phase 1b:**
   - Golden-XML structural diff (`golden_purchase.xml`, `golden_import_purchases.xml`)
   - Property/table test: `Dr == Cr` across randomized `BOECalculationResult` (negative round-off, CEPA 0% BCD, RoDTEP scrip-used always gross)
   - XML escaping (`A & B Co., Ltd.`, `<`, quotes, newlines)
   - KRW/JPY narration (`Exch Rate:7.25/100`) and plain-digit `Rs.123456`
   - Mock-Tally HTTP timeout → `UNKNOWN` + `Verify in Tally` resolution
   - `ALTERED=1` → critical incident rejection
   - `Agst Ref` with missing or insufficient pending bill → block
   - Company switch mutex race test (`SwitchCompany` during push)
   - `readonly_guard_test.go` exhaustive method classification
