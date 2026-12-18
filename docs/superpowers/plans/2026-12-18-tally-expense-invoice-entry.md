# Tally Prime Expense Invoice Entry Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add `Expenses Journal` voucher preview, pre-flight safety verification, offline XML export, live Tally Prime HTTP push, Clearing Agent (CHA) 2-voucher reimbursement tracking, bulk Tally allocation matching, and Service Provider / Expense Type ledger mapping to the existing Tally Prime integration.

**Architecture:** Extend `backend/services/tally` with a dedicated `tally_expense_logs` table, `tally_service_provider_mappings`, `tally_expense_type_mappings` (keyed by `(expense_type_id, shipment_mode COLLATE NOCASE)`), and expense defaults on `tally_settings` via Migration `0034`. Reuse the service mutex, `SetDB` crash recovery, `pkg/finance/money` whole-INR rounding, `encoding/xml` serialization (extended for multi-`BILLALLOCATIONS.LIST` on party lines), and 5-check Safety Gate (extended with purpose-aware Check 4 `NEW`/`SETTLE`/`ADD` and allocation-based Check 5 duplicate scans), exposed on `/tally-expenses` and `/tally-mapping` in the React/Wails desktop frontend.

**Tech Stack:** Go 1.26, Wails v3, SQLCipher (`go-sqlcipher/v4`), `encoding/xml`, `pkg/finance/money`, React 19, TypeScript 5.8, Tailwind CSS v4, Radix UI, Vitest, Testing Library.

**Spec:** [2026-12-18-tally-expense-invoice-entry-design.md](../specs/2026-12-18-tally-expense-invoice-entry-design.md)

## Global Constraints

- **Data Safety First:** Never touch `.900` files or drive Tally UI; use Tally XML-over-HTTP (`ACTION="Create"`, `ISINVOICE="No"`, `OBJVIEW="Accounting Voucher View"` only — never `Alter`, `Delete`, or auto-create masters).
- **Whole INR & Guaranteed `Dr == Cr`:** Round each expense line, summed `CGST`/`SGST`/`IGST`, `RoundOff`, and `TDS` half-away-from-zero via `money.RoundNearestRupee`; compute `GrossINR = sum(RoundedExpenseLines) + CGST_INR + SGST_INR + IGST_INR + RoundOffINR` and `NetPartyINR = GrossINR - TDS_INR` so `Dr == Cr` holds by construction; never recompute stored GST from rates.
- **Separate Expense Logs & 1:1 Phase 1 CHA Scope:** Persist expense logs in `tally_expense_logs` (`EXPENSE_BILL`, `EXPENSE_CHA_REIMB`) leaving `tally_voucher_logs` untouched; generate 1:1 Bill + CHA voucher pair per `is_paid_by_clearing_agent = 1` invoice; reject non-`INR` expense invoices.
- **Case-Insensitive Refs & Modes:** Normalize and compare all ref strings (`/TDS` vs `/tds`) and `shipment_mode` values (`"Air"` vs `"AIR"`) case-insensitively (`COLLATE NOCASE` / `strings.EqualFold`).
- **Desktop Only & Read-Only Guard:** Excluded from `mobile_sync`; every exported `*tally.ControlService` method must be classified in `readonly_guard_dev.go` (allow-listed for reads) or `readonly_guard_test.go` (`tallyReadOnlyBlockedMethods` for writes/live Tally HTTP); mutations require `tally.push` (`PermTallyPush`).
- **Test Verification:** Backend runs with `$env:CGO_ENABLED="1"; go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" -race ./...`; frontend runs `npm run type-check` and `npm test`.

## Review Focus

1. **Same-Shipment Multiple Vendor Bills vs. Clubbed Bill Duplicate Detection:** Two distinct vendor bills on the same shipment sharing `<ShipInvNo>/<ShipInvDate>` in `<REFERENCE>` must NOT falsely block each other, whereas an invoice whose `VendorRef` already appears inside a clubbed Tally voucher (e.g., `TLLIS102603590` inside Vch `253`) MUST be flagged by Check 5's service-provider allocation scan *(Task 3 & Task 4)*.
2. **CHA Shared Invoice (`377A`) Sequential `New Ref` → `Agst Ref (ADD)` & Re-Fetch After Bill Push:** Pushing two CHA invoices sharing `377A/14.10.26` must resolve the first as `New Ref` (`Purpose=NEW`) and the second as `Agst Ref` (`Purpose=ADD`, non-blocking total warning), and `PushBothExpenseVouchers` must re-fetch live pending bills after `EXPENSE_BILL` succeeds before validating `EXPENSE_CHA_REIMB`'s `SETTLE` allocations *(Task 2 & Task 4)*.
3. **Partial Failure in `PushBothExpenseVouchers` (`BILL=PUSHED, CHA=FAILED`):** If `EXPENSE_BILL` succeeds in Tally and `EXPENSE_CHA_REIMB` fails (e.g., `CHAVoucherDate < BillVoucherDate` or Tally rejection), `EXPENSE_BILL` remains `PUSHED`, `EXPENSE_CHA_REIMB` records `FAILED`, and Preview offers **"Retry CHA only"** *(Task 4 & Task 7)*.
4. **`Air` / `AIR` Case Variants in `AUTO` Ref Source & `shipment_mode` Mapping:** Shipments with `shipment_mode = "AIR"` (uppercase) must match `"Air"` mode overrides and `AUTO` `VENDOR_INVOICE` ref resolution identically to `"Air"` *(Task 1 & Task 2)*.
5. **Active Tally Lock Soft-Delete Guard & `SetDB` Crash Recovery:** `DeleteExpenseInvoice` must reject deletion while any `tally_expense_logs` row is in `('PUSHING','PUSHED','UNKNOWN','INCIDENT','MANUAL_DONE')`, and `SetDB` / `RecoverInterruptedPushes` must transition `PUSHING` → `UNKNOWN` in both `tally_voucher_logs` and `tally_expense_logs` *(Task 4)*.

---

### Task 1: Migration `0034` Schema & Integrity Dependency Registry

**Files:**
- Create: `backend/database/migrations/sql/0034_tally_expense_entries.sql`
- Create: `backend/database/migrations/tally_expense_migration_test.go`
- Modify: `backend/database/migrations/migrations_audit_test.go:25-58`
- Modify: `backend/app/bootstrap/bootstrap_test.go:22-24`
- Modify: `backend/database/integrity/dependency_guard.go:50-61`

**Interfaces:**
- Consumes: `migrations.Run`, `integrity.ParentChildRegistry`
- Produces: Migration `34` adding 10 `tally_settings` columns (`expense_voucher_type`, `expense_cgst_ledger`, `expense_sgst_ledger`, `expense_igst_ledger`, `expense_tds_ledger`, `expense_round_off_ledger`, `expense_default_voucher_date`, `expense_line_ref_source`, `expense_narration_template`, `expense_go_live_date`), tables `tally_service_provider_mappings`, `tally_expense_type_mappings` (with `UNIQUE(expense_type_id, shipment_mode)` where `shipment_mode` is `COLLATE NOCASE`), `tally_expense_logs` (with `idx_tally_expense_active_push`, `idx_tally_expense_logs_inv`, `idx_tally_expense_logs_cha`), and `ParentChildRegistry` entries for `service_providers`, `expense_types`, `expense_invoices`.

- [ ] **Step 1: Write failing migration & dependency guard tests**

Create `backend/database/migrations/tally_expense_migration_test.go` testing:
1. `migrations.Run` reaches `CurrentVersion == 34`.
2. `tally_settings (id=1)` seeds defaults: `expense_voucher_type='Expenses Journal'`, `expense_cgst_ledger='CGST Receivable'`, `expense_sgst_ledger='SGST Receivable'`, `expense_igst_ledger='IGST Receivable'`, `expense_tds_ledger='TDS - Contract'`, `expense_round_off_ledger='Round Off'`, `expense_default_voucher_date='TODAY'`, `expense_line_ref_source='AUTO'`, `expense_go_live_date=''`.
3. `tally_expense_type_mappings` enforces `UNIQUE(expense_type_id, shipment_mode)` case-insensitively (`"Air"` and `"AIR"` collide, while `""` and `"Air"` coexist).
4. `tally_expense_logs` enforces partial unique index `idx_tally_expense_active_push` across `('PUSHING','PUSHED','UNKNOWN','INCIDENT','MANUAL_DONE')` while allowing multiple `'FAILED'` / `'XML_EXPORTED'` / `'RESET'` rows per `(expense_invoice_id, entry_kind)`.

- [ ] **Step 2: Run tests to verify failure**

Run: `$env:CGO_ENABLED="1"; go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/database/migrations/... ./backend/app/bootstrap/...`
Expected: FAIL (`expected version 34, got 33`).

- [ ] **Step 3: Create `0034_tally_expense_entries.sql`, update test inventory & `dependency_guard.go`**

- Write `backend/database/migrations/sql/0034_tally_expense_entries.sql` matching Spec §4 exactly (`tally_settings` `ALTER TABLE` columns without `expense_cha_ref_type`, `tally_service_provider_mappings`, `tally_expense_type_mappings` with `shipment_mode TEXT NOT NULL DEFAULT '' COLLATE NOCASE`, `tally_expense_logs` with `clearing_agent_id`, `cha_ref_type_used`, and all 3 indexes).
- Update `backend/database/migrations/migrations_audit_test.go` (`CurrentVersion != 34`, `len(tables) != 189`).
- Update `backend/app/bootstrap/bootstrap_test.go` (`CurrentVersion != 34 || AppliedCount != 34`).
- Update `backend/database/integrity/dependency_guard.go`: add `{ChildTable: "tally_service_provider_mappings", FKColumn: "service_provider_id"}` under `"service_providers"`, `{ChildTable: "tally_expense_type_mappings", FKColumn: "expense_type_id"}` under `"expense_types"`, and `{ChildTable: "tally_expense_logs", FKColumn: "expense_invoice_id"}` under `"expense_invoices"`.

- [ ] **Step 4: Run tests to verify pass**

Run: `$env:CGO_ENABLED="1"; go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" -race ./backend/database/migrations/... ./backend/database/integrity/... ./backend/app/bootstrap/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add backend/database/migrations/sql/0034_tally_expense_entries.sql backend/database/migrations/tally_expense_migration_test.go backend/database/migrations/migrations_audit_test.go backend/app/bootstrap/bootstrap_test.go backend/database/integrity/dependency_guard.go
git commit -m "feat(tally): add migration 0034 for expense voucher mappings and logs"
```

---

### Task 2: Tally Expense Domain Models, Rounding, `AUTO` Resolvers & Pure Voucher Mapper

**Files:**
- Modify: `backend/models/tally.go:1-170` (and append expense structs)
- Create: `backend/services/tally/expense_mapper.go`
- Test: `backend/services/tally/expense_mapper_test.go`

**Interfaces:**
- Consumes: `models.ExpenseInvoice`, `models.ExpenseLine`, `models.ServiceProvider`, `models.ExpenseType`, `models.Shipment`, `models.BOEDetail`, `models.Supplier`, `money.RoundNearestRupee`, `validation.NormalizeDate`
- Produces:
  - Extended `TallySettings` / `TallySettingsInput` with the 10 expense fields; `TallyVoucherPreview.ReferenceDateNormalized string`; `TallyVoucherBillAllocation { RefNo, RefType, Purpose, DrCr, AmountINR }`; `TallyVoucherLine.BillAllocations []TallyVoucherBillAllocation`.
  - Expense models: `TallyServiceProviderMapping`, `TallyServiceProviderMappingInput`, `TallyExpenseTypeMapping`, `TallyExpenseTypeMappingInput`, `TallyExpenseMappingsInput`, `TallyExpenseMappingsBundle`, `TallyExpenseSourceInputs`, `TallyExpensePreviews`, `TallyExpensePushRequest`, `TallyExpensePushBothResult`, `TallyExpenseQueueRow`, `TallyExpenseLog`, `TallyExpenseManualDoneRequest`, `TallyExpenseManualDoneResult`, `TallyExpenseBulkManualDoneResult`, `TallyExpenseScanMatch`.
  - Pure functions in `package tally`: `BuildExpenseVoucherPreview(input ExpenseMapperInput) (models.TallyVoucherPreview, error)`, `ComputeExpenseSourceHash(src models.TallyExpenseSourceInputs) string`, `EvaluateExpenseEligibility(inv models.ExpenseInvoice, chaDateValid bool) (bool, string)`, `ResolveExpenseLedgerMapping(mappings []models.TallyExpenseTypeMapping, expenseTypeID, shipmentMode string) (models.TallyExpenseTypeMapping, bool)`, `ResolveExpenseLineRefSource(settingSource, providerOverride, shipmentMode string) string`, `FormatExpenseNarration(template string, data ExpenseNarrationData) string`.

- [ ] **Step 1: Write failing unit tests in `backend/services/tally/expense_mapper_test.go`**

Cover all 12 fixtures from Spec §9.17 plus edge cases:
1. `TestBuildExpenseVoucher_Fixtures`: Table-driven tests verifying all 12 PDF fixtures (`630`, `36`, `623` billwise-off `Clearing&Forwarding-Air` + merged `436/31.10.26` CGST/SGST `460`, `90`, `80/81` stored-GST `5,495` non-recomputation, `431/432`, `230/231`, `232/233` `Agst Ref` `ADD` on `377A`, `618` `NEAREST` `3,177`/`2,64,644` + rounding drift warning, `581`, `57` party `Agst Ref` advance `SETTLE`, `253/254` 1:1 split `YLLIS` + `TLLIS`).
2. `TestResolveExpenseLineRefSource_AirCaseInsensitive` *(Review Focus #4)*: `"Air"` and `"AIR"` resolve to `VENDOR_INVOICE` under `AUTO`; `"FCL"`, `"LCL"`, `"Sea"`, `"DHL"` resolve to `SHIPMENT_INVOICE`; provider override (`SHIPMENT_INVOICE` / `VENDOR_INVOICE`) wins over `AUTO`.
3. `TestResolveExpenseLedgerMapping_ModeFallback`: Exact `shipment_mode` match (case-insensitive `"AIR"` → `"Air"`) wins over `""` fallback; missing both returns `false`.
4. `TestFormatExpenseNarration_BracketedClauseOmission`: Missing `BOERef` drops `[ BOE No {BOERef}]`; `TDSINR == 0` drops `[ and TDS deducted ...]`; unique `{ExpenseLabel}` values deduplicate and join with `", "`.
5. `TestEvaluateExpenseEligibility_NonINRAndMissingCHA`: Non-INR (`USD`) returns `(false, "Non-INR Unsupported")`; CHA without `cha_reimburse_invoice_no` returns `(false, "Missing CHA Reimburse Info")`.
6. `TestComputeExpenseSourceHash_IncludesProviderShipmentCurrency`: Mutating `ServiceProviderID`, `ShipmentID`, `Currency`, or any line amount changes `SourceHash`; mutating Preview overrides (`VoucherDate`, `PrimaryRefNo`, `Narration`) leaves `SourceHash` unchanged.

- [ ] **Step 2: Run tests to verify failure**

Run: `$env:CGO_ENABLED="1"; go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/tally/... -run "Test(BuildExpenseVoucher|ResolveExpense|FormatExpenseNarration|EvaluateExpenseEligibility|ComputeExpenseSourceHash)"`
Expected: FAIL (`undefined: BuildExpenseVoucherPreview`).

- [ ] **Step 3: Add models in `backend/models/tally.go` and implement `backend/services/tally/expense_mapper.go`**

- Update `backend/models/tally.go` cleanly without breaking any existing JSON field names on `TallySettings` or `TallyVoucherLine`.
- Implement `expense_mapper.go`:
  - `EntryKindExpenseBill = "EXPENSE_BILL"`, `EntryKindExpenseCHAReimb = "EXPENSE_CHA_REIMB"`.
  - Group expense `Dr` lines by resolved Tally expense ledger (preserving first-occurrence order by `created_at, id`), merging `BillAllocations` with identical `(strings.ToLower(RefType), strings.ToLower(RefNo))` by summing `AmountINR`.
  - `CGST`, `SGST`, `IGST` summed in paise first then rounded via `money.RoundNearestRupee(p) / 100` (omitted if 0); `RoundOffINR` signed; `GrossINR = sum(ExpenseLinesINR) + CGST + SGST + IGST + RoundOffINR`; `NetPartyINR = GrossINR - TDS_INR`.
  - Set `Purpose` (`NEW`, `SETTLE`, `ADD`) on every party/CHA `BillAllocation`, `<REFERENCEDATE>` semantics (`VoucherDate`), and `RemoteID` = `IMPMGR-EXP-<companyID>-<expenseInvoiceID>-<BILL|CHA>`.

- [ ] **Step 4: Run tests to verify pass**

Run: `$env:CGO_ENABLED="1"; go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" -race ./backend/services/tally/...`
Expected: PASS (both existing shipment mapper tests and new expense mapper tests).

- [ ] **Step 5: Commit**

```powershell
git add backend/models/tally.go backend/services/tally/expense_mapper.go backend/services/tally/expense_mapper_test.go
git commit -m "feat(tally): add expense voucher models and whole-INR mapper"
```

---

### Task 3: Multi-Bill-Allocation XML Builder, Golden Baselines (`T1`) & TDL Client Queries

**Files:**
- Create: `backend/services/tally/testdata/golden_expense_bill.xml` *(exported from Tally Prime Vch 431 or verified T1 baseline)*
- Create: `backend/services/tally/testdata/golden_expense_bill_mixed.xml` *(Vch 623)*
- Create: `backend/services/tally/testdata/golden_expense_cha_reimb.xml` *(Vch 432)*
- Create: `backend/services/tally/testdata/golden_expense_cha_agst.xml` *(Vch 233)*
- Create: `backend/services/tally/testdata/golden_expense_party_agst.xml` *(Vch 57)*
- Modify: `backend/services/tally/xml.go:110-220`
- Modify: `backend/services/tally/client.go:490-745`
- Create: `backend/services/tally/expense_xml_client_test.go`

**Interfaces:**
- Consumes: `models.TallyVoucherPreview`, `models.TallyVoucherLine.BillAllocations`
- Produces:
  - Updated `BuildCreateVoucherXML` supporting `line.BillAllocations` (`Dr` → `"-<amt>"`, `Cr` → `"<amt>"`, asserting signed allocation sum equals parent line signed amount).
  - `TallyJournalVoucherRecord` + `(c *TallyClient) FetchJournalVouchersInFY(ctx context.Context, companyName, fyStart, fyEnd string, voucherTypes []string) ([]TallyJournalVoucherRecord, error)` fetching `MasterId, VoucherNumber, VoucherTypeName, Date, Reference, PartyLedgerName, RemoteId, Amount, AllLedgerEntries.LedgerName, AllLedgerEntries.Amount, AllLedgerEntries.BillAllocations.Name, AllLedgerEntries.BillAllocations.BillType, AllLedgerEntries.BillAllocations.Amount`.

- [ ] **Step 1: Export T1 golden XML baselines from Tally Prime & write failing XML/TDL tests**

Export the 5 `Expenses Journal` vouchers from Spec §9.12 (`431`, `623`, `432`, `233`, `57`) into `backend/services/tally/testdata/`, inspect `<REFERENCEDATE>`, `<PARTYLEDGERNAME>`, `<ISPARTYLEDGER>`, `<VCHENTRYMODE>`, and `<BILLALLOCATIONS.LIST>` tags, and write `backend/services/tally/expense_xml_client_test.go` testing:
1. `TestBuildCreateVoucherXML_MultiBillAllocations`: Serializing `EXPENSE_BILL` (party `Net +Cr` with `+Gross` and `-TDS` allocations) and `EXPENSE_CHA_REIMB` (`Dr` Vendor `Agst Ref` and `Cr` CHA), checking XML escaping and signed-sum mismatch error.
2. `TestBuildCreateVoucherXML_MatchesGoldenExpenseBaselines`: Structural diff against all 5 golden XML baselines (`DATE`, `EFFECTIVEDATE`, `REFERENCEDATE`, `PARTYLEDGERNAME`, `ISPARTYLEDGER`, `VOUCHERNUMBER` omission on `Automatic`, `BILLALLOCATIONS.LIST` omitted when `IsBillwiseOn == false`).
3. `TestFetchJournalVouchersInFY_ParsesNestedAllocations`: Mock TDL HTTP server returning nested `ALLLEDGERENTRIES.LIST` -> `BILLALLOCATIONS.LIST` (including mixed-case `/tds` and clubbed Vch `253` containing both `YLLIS102602591` and `TLLIS102603590`) asserts parsed `TallyJournalVoucherRecord` entries.
4. `TestFetchPendingBills_PreservesSignedDrAndCrBalance`: Asserts Cr pending bill (`IsDebit=false`) and Dr TDS/advance bill (`IsDebit=true`) parse `PendingRupees` and `IsDebit` accurately.

- [ ] **Step 2: Run tests to verify failure**

Run: `$env:CGO_ENABLED="1"; go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/tally/... -run "Test(BuildCreateVoucherXML_Multi|BuildCreateVoucherXML_MatchesGoldenExpense|FetchJournalVouchersInFY|FetchPendingBills_Preserves)"`
Expected: FAIL (`undefined: FetchJournalVouchersInFY` / single-bill XML mismatch).

- [ ] **Step 3: Extend `xml.go` and `client.go`**

- In `backend/services/tally/xml.go`: update `BuildCreateVoucherXML` so when `line.IsBillwiseOn` and `len(line.BillAllocations) > 0`, it emits one `tallyXMLBillAllocation` per element (`Dr` = `"-<amt>"`, `Cr` = `"<amt>"`) and returns an error if the signed allocation sum does not equal the line's signed `AmountINR`; also honor `preview.ReferenceDateNormalized` (defaulting to `VoucherDate` for expenses when set, falling back to `InvoiceDateNormalized` for shipments).
- In `backend/services/tally/client.go`: add `TallyJournalVoucherRecord`, `TallyJournalLedgerEntry`, `TallyJournalBillAllocation`, and `FetchJournalVouchersInFY` filtering by `VoucherTypeName` in the supplied `Journal`-family list over `[fyStart, fyEnd]`.

- [ ] **Step 4: Run tests to verify pass**

Run: `$env:CGO_ENABLED="1"; go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" -race ./backend/services/tally/...`
Expected: PASS (all existing `xml_test.go` & `client_test.go` + new tests).

- [ ] **Step 5: Commit**

```powershell
git add backend/services/tally/testdata/golden_expense_*.xml backend/services/tally/xml.go backend/services/tally/client.go backend/services/tally/expense_xml_client_test.go
git commit -m "feat(tally): support multi-bill allocations in XML and FY journal allocation fetch"
```

---

### Task 4: Safety Gate (`Check 1/2/4/5`), Expense Service Lifecycle, `ScanTally` & Delete Guard

**Files:**
- Create: `backend/services/tally/expense_safety.go`
- Create: `backend/services/tally/expense_service.go`
- Modify: `backend/services/tally/service.go:139-156,210-350` (`recoverInterruptedPushesLocked`, `loadTallySettings`, `SaveSettings`)
- Modify: `backend/services/expenses/service.go:995-1025` (`DeleteExpenseInvoice`)
- Test: `backend/services/tally/expense_service_test.go`

**Interfaces:**
- Consumes: `expense_mapper.go`, `xml.go`, `client.go`, `safety.go` (`CheckCompanyAndLock`, `CheckMathInputsAndBooksPeriod`, `indianFinancialYear`), `audit.RecordTableAuditTx`, `security.PermDataRead` / `security.PermTallyPush`
- Produces:
  - Methods on `*tally.Service`: `GetExpenseMappings`, `SaveExpenseMappings`, `ListEligibleExpenseInvoices`, `PreviewExpenseVouchers`, `RunExpenseSafetyCheck`, `ExportExpenseVoucherXML`, `PushExpenseVoucher`, `PushBothExpenseVouchers`, `VerifyExpensePushStatus`, `ResetExpensePushLock`, `MarkExpenseManualDone`, `BulkMarkExpenseManualDone`, `UndoExpenseManualDone`, `ScanTallyExpenseMatches`.
  - Updated `expenses.Service.DeleteExpenseInvoice` blocking soft-deletion when `tally_expense_logs` has an active lock.

- [ ] **Step 1: Write failing safety, service, scan, crash-recovery & delete-guard tests in `backend/services/tally/expense_service_test.go`**

Test cases:
1. `TestExpenseSafety_Check1OfflineVsLiveCHA`: `EXPENSE_CHA_REIMB` blocked when `EXPENSE_BILL` has no log; allowed with warning when `offlineOnly=true` and `EXPENSE_BILL` is `XML_EXPORTED`; blocked when `offlineOnly=false` until `EXPENSE_BILL` is `PUSHED`/`MANUAL_DONE`; blocks if `CHAVoucherDate < BillVoucherDate`.
2. `TestExpenseSafety_Check4PurposeSettleVsAddVsNew` *(Review Focus #2)*: `SETTLE` requires opposite-side pending bill with `|pending| >= amount`; `ADD` (`377A` second bill) passes when same-side bill exists and emits updated total warning; `NEW` blocks when same-side bill already exists.
3. `TestExpenseSafety_Check5AllocationScanAndClubbedDuplicate` *(Review Focus #1)*: Two distinct bills on the same shipment (`500` & `VLI261103408`) do NOT block each other; pushing `TLLIS102603590` when Tally Vch `253` already contains `TLLIS102603590/11.11.26` under `YASUDA` blocks as duplicate with Tally Vch No `253`; case-insensitive `/tds` matches; `XML_EXPORTED` adopts by `RemoteID`.
4. `TestPushBothExpenseVouchers_RefetchAndPartialFailure` *(Review Focus #2 & #3)*: Sequentially pushes `EXPENSE_BILL`, re-fetches pending bills so `EXPENSE_CHA_REIMB` sees newly created bills, succeeds when both valid; when `EXPENSE_CHA_REIMB` fails after `EXPENSE_BILL` succeeds, returns `Bill.Status == "PUSHED"` and `CHA.Status == "FAILED"` so CHA can be retried alone.
5. `TestScanTallyExpenseMatches_AndBulkManualDone`: Single FY fetch proposes `MANUAL_DONE` matches for visible rows (`data.read`) and `BulkMarkExpenseManualDone` commits `MANUAL_DONE` logs (`tally.push`).
6. `TestExpenseService_CrashRecoveryAndDeleteGuard` *(Review Focus #5)*: `SetDB` transitions stuck `PUSHING` rows in `tally_expense_logs` to `UNKNOWN`; `expenses.Service.DeleteExpenseInvoice` rejects soft-delete while `tally_expense_logs` has an active lock and succeeds after `UndoManualEntryDone`.
7. `TestExpenseService_GoLiveDateAndGSTStateSanityWarning`: Invoices before `expense_go_live_date` carry legacy flag; intra-state GSTIN (`33`) with IGST emits non-blocking Check 2 warning.

- [ ] **Step 2: Run tests to verify failure**

Run: `$env:CGO_ENABLED="1"; go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/tally/... -run "Test(ExpenseSafety|PushBothExpenseVouchers|ScanTallyExpense|ExpenseService)"`
Expected: FAIL (`undefined: ListEligibleExpenseInvoices`).

- [ ] **Step 3: Implement `expense_safety.go`, `expense_service.go`, and updates to `service.go` & `expenses/service.go`**

- Update `loadTallySettings` and `SaveSettings` in `backend/services/tally/service.go` for the 10 new `tally_settings` columns, and update `recoverInterruptedPushesLocked` to recover `PUSHING` → `UNKNOWN` in `tally_expense_logs` alongside `tally_voucher_logs`.
- Implement `expense_safety.go` (Check 1, Check 2 date + GST state sanity using active company's `GSTIN[0:2]`, Check 4 `Purpose`-aware `NEW`/`SETTLE`/`ADD`, Check 5 allocation scan) and `expense_service.go` (all 14 methods wrapped in `s.mu` / `s.switching` / `s.pushInProgress` guards and `audit.RecordTableAuditTx`).
- Update `DeleteExpenseInvoice` in `backend/services/expenses/service.go` to check `SELECT id, status FROM tally_expense_logs WHERE expense_invoice_id = ? AND status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT','MANUAL_DONE') LIMIT 1` inside the transaction and fail with an actionable error when present.

- [ ] **Step 4: Run full backend test suite to verify pass**

Run: `$env:CGO_ENABLED="1"; go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" -race ./backend/services/tally/... ./backend/services/expenses/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add backend/services/tally/expense_safety.go backend/services/tally/expense_service.go backend/services/tally/service.go backend/services/expenses/service.go backend/services/tally/expense_service_test.go
git commit -m "feat(tally): implement expense safety gate, push lifecycle, scan-match, and delete guard"
```

---

### Task 5: `ControlService` RPC Exposure, Read-Only Guard, Wails Bindings & `tally-service.ts`

**Files:**
- Modify: `backend/services/tally/control_service.go:100-110`
- Modify: `readonly_guard_dev.go:235-245`
- Modify: `readonly_guard_test.go:85-100,218-275`
- Regenerate: `frontend/bindings/github.com/janayuv/import-manager-next/backend/...`
- Modify: `frontend/src/services/tally-service.ts`

**Interfaces:**
- Consumes: `*tally.Service` methods from Task 4
- Produces: 15 new exported methods on `*tally.ControlService` (5 read-only allow-listed in `readonly_guard_dev.go`, 10 mutating/live blocked in `readonly_guard_test.go`), updated Wails TS bindings, and `tallyService` TypeScript wrappers in `frontend/src/services/tally-service.ts`.

- [ ] **Step 1: Add failing `readonly_guard_test.go` expectations & expose methods on `ControlService`**

- Add the 15 wrapper methods on `backend/services/tally/control_service.go`:
  - Read-only: `GetExpenseMappings`, `ListEligibleExpenseInvoices`, `PreviewExpenseVouchers`, `ListExpensePushLogs`, `ScanTallyExpenseMatches`.
  - Mutating/Live: `SaveExpenseMappings`, `RunExpenseSafetyCheck`, `ExportExpenseVoucherXML`, `PushExpenseVoucher`, `PushBothExpenseVouchers`, `VerifyExpensePushStatus`, `ResetExpensePushLock`, `MarkExpenseManualDone`, `BulkMarkExpenseManualDone`, `UndoExpenseManualDone`.
- Run `readonly_guard_test.go` before updating allow/block maps to verify the exhaustive check catches unclassified methods.

- [ ] **Step 2: Run `readonly_guard_test.go` to verify failure**

Run: `$env:CGO_ENABLED="1"; go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" . -run TestReadOnlyGuard`
Expected: FAIL (`is not classified in readOnlyAllowedMethods or tallyReadOnlyBlockedMethods`).

- [ ] **Step 3: Classify methods in `readonly_guard_dev.go` & `readonly_guard_test.go`, regenerate Wails bindings, and update `tally-service.ts`**

- Add the 5 read-only FQNs to `readOnlyAllowedMethods` in `readonly_guard_dev.go` and `tallyAllowed` in `readonly_guard_test.go`.
- Add the 10 mutating/live FQNs to `tallyReadOnlyBlockedMethods` and `blockedCalls` in `readonly_guard_test.go`.
- Run Wails bindings generator (`wails3 generate bindings -f -clean=false` or `task build` check) and add typed wrapper functions + re-exported types in `frontend/src/services/tally-service.ts`.

- [ ] **Step 4: Run Go guard tests and frontend type-check**

Run: `$env:CGO_ENABLED="1"; go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" -race ./...`
Run (in `frontend/`): `npm run type-check`
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add backend/services/tally/control_service.go readonly_guard_dev.go readonly_guard_test.go frontend/bindings frontend/src/services/tally-service.ts
git commit -m "feat(tally): expose expense Tally RPCs, update read-only guard, and regenerate TS bindings"
```

---

### Task 6: Frontend — Expense Mappings, Settings & Audit Log Scope

**Files:**
- Modify: `frontend/src/pages/TallyMappingPage.tsx`
- Modify: `frontend/src/components/tally/TallyAuditLogTab.tsx`
- Modify: `frontend/src/pages/TallyMapping.test.tsx`

**Interfaces:**
- Consumes: `tallyService.getSettings`, `saveSettings`, `getExpenseMappings`, `saveExpenseMappings`, `listExpensePushLogs`, `verifyExpensePushStatus`, `resetExpensePushLock`, `undoExpenseManualDone`, `expenseService` (`listServiceProviders`, `listExpenseTypes`)
- Produces: **Expense Voucher Settings** card (`expenseVoucherType` dropdown filtered to `Journal` parent types, GST/TDS/RoundOff ledgers, `expenseDefaultVoucherDate`, `expenseLineRefSource`, `expenseNarrationTemplate`, `expenseGoLiveDate`), **Service Providers** mapping tab (`lineRefSource`, `tdsLedger`, `narrationTemplate` + bill-wise warning), **Expense Types** mapping tab (with `+ mode override` sub-rows & `narrationLabel`), and `Shipment Logs | Expense Logs` scope toggle in `TallyAuditLogTab`.

- [ ] **Step 1: Write failing component tests in `frontend/src/pages/TallyMapping.test.tsx`**

Add tests for:
1. Saving **Expense Voucher Settings** (`Expenses Journal`, `TODAY` default date, `AUTO` ref source, `expenseGoLiveDate`).
2. Mapping a **Service Provider** with auto-suggest and per-vendor `lineRefSource` / `tdsLedger` override, plus Bill-wise OFF warning.
3. Mapping an **Expense Type** with a `shipment_mode` override (`Air` → `Clearing&Forwarding-Air`) and `narrationLabel`.
4. Switching `TallyAuditLogTab` between `Shipment Logs` and `Expense Logs` and invoking `undoExpenseManualDone` / `verifyExpensePushStatus`.

- [ ] **Step 2: Run tests to verify failure**

Run (in `frontend/`): `npx vitest run src/pages/TallyMapping.test.tsx`
Expected: FAIL (missing tabs/settings fields).

- [ ] **Step 3: Update `TallyMappingPage.tsx` and `TallyAuditLogTab.tsx`**

Implement the Expense Voucher Settings card, Service Providers tab, Expense Types tab (with mode overrides), and Audit Log scope toggle cleanly following existing `SearchableCombobox` and Radix `Tabs` patterns.

- [ ] **Step 4: Run type-check and tests to verify pass**

Run (in `frontend/`): `npm run type-check; npx vitest run src/pages/TallyMapping.test.tsx`
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add frontend/src/pages/TallyMappingPage.tsx frontend/src/components/tally/TallyAuditLogTab.tsx frontend/src/pages/TallyMapping.test.tsx
git commit -m "feat(tally): add expense settings, provider/type mappings, and expense audit log scope"
```

---

### Task 7: Frontend — `/tally-expenses` Queue, Scan & Match & Preview Dialog

**Files:**
- Modify: `frontend/src/components/layout/AppShell.tsx:151-158`
- Modify: `frontend/src/App.tsx:35-45,259-275`
- Create: `frontend/src/pages/TallyExpensesPage.tsx`
- Create: `frontend/src/components/tally/TallyExpensePreviewDialog.tsx`
- Create: `frontend/src/pages/TallyExpenses.test.tsx`

**Interfaces:**
- Consumes: `tallyService` expense queue, scan, preview, safety, XML export, live push (`PushBothExpenseVouchers`), and manual-done methods.
- Produces: `/tally-expenses` route (**Expense Vouchers** under **Tally Prime** sidebar), `TallyExpensesPage` (KPIs, filters, `Hide finished`, `Show legacy`, CHA group badges `CHA 377A · 1 of 2`, `Scan Tally & Match` bulk confirm modal, **Entry Finished Expenses** table), and `TallyExpensePreviewDialog` (linked Bill+CHA date/narration toggle, editable refs/allocations, multi-bill allocation sub-rows, **Export Both XMLs**, **Push Both**, **Retry CHA only**).

- [ ] **Step 1: Write failing tests in `frontend/src/pages/TallyExpenses.test.tsx`**

Test cases:
1. Queue filtering (`Hide finished` ON by default moves finished rows to **Entry Finished Expenses**; `Show legacy` toggle; `Direct Only` / `CHA Only` filter; `Needs Mapping` badge).
2. CHA grouping badge (`CHA 377A · 1 of 2` / `2 of 2`).
3. **"Scan Tally & Match"** calls `scanTallyExpenseMatches` and confirms matched rows via `bulkMarkExpenseManualDone`.
4. `TallyExpensePreviewDialog`: renders multi-bill-allocation sub-rows (`New Ref Gross` + `New Ref /TDS`), linked Bill+CHA date & narration toggle, `Export Both XMLs`, `Push Both`, and **Retry CHA only** when `Bill=PUSHED` and `CHA=FAILED` *(Review Focus #3)*.
5. Quick **Mark Done** (`Bill` / `CHA` / `Both`) and **Undo Manual** from finished table.

- [ ] **Step 2: Run tests to verify failure**

Run (in `frontend/`): `npx vitest run src/pages/TallyExpenses.test.tsx`
Expected: FAIL (module not found).

- [ ] **Step 3: Implement `TallyExpensesPage.tsx`, `TallyExpensePreviewDialog.tsx`, and wire `AppShell.tsx` + `App.tsx`**

- Register `{ to: '/tally-expenses', label: 'Expense Vouchers', icon: Receipt, permission: 'data.read' }` under `tally-prime` (`desktopOnly: true`) in `AppShell.tsx` and lazy route in `App.tsx`.
- Build `TallyExpensesPage.tsx` and `TallyExpensePreviewDialog.tsx` reusing the UI components, formatting helpers, and RBAC permission checks (`tally.push`) from `TallyPushPage.tsx` / `TallyVoucherPreviewDialog.tsx`.

- [ ] **Step 4: Run full frontend & backend verification**

Run (in `frontend/`): `npm run type-check; npm test`
Run (in repo root): `$env:CGO_ENABLED="1"; go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" -race ./...`
Expected: PASS (0 TypeScript errors, all Vitest and Go tests passing).

- [ ] **Step 5: Commit**

```powershell
git add frontend/src/components/layout/AppShell.tsx frontend/src/App.tsx frontend/src/pages/TallyExpensesPage.tsx frontend/src/components/tally/TallyExpensePreviewDialog.tsx frontend/src/pages/TallyExpenses.test.tsx
git commit -m "feat(tally): add Expense Vouchers queue page, scan-match, and Bill/CHA preview dialog"
```
