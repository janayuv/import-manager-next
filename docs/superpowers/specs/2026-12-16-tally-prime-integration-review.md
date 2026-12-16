# Review: Tally Prime Integration Design (2026-12-16) — Revision 2

**Reviews:** `2026-12-16-tally-prime-integration-design.md`
**Checked against code at:** `c9237b1` (v2.13.4) — `backend/pkg/finance/customs/duty/duty_calc.go`, `backend/services/boe_entry/{service,calculator,icegate_parser}.go`, `backend/models/boe.go`, `backend/repositories/shipment_repo.go`, migrations `0001`–`0031`, `readonly_guard_dev.go`, `backend/services/security/rbac.go`.

**How to use this file:** apply every section below to the design doc, then implement. Where this review and the design disagree, this review wins.

---

## 0. Decisions recorded (user, 2026-12-16)

| # | Topic | Decision |
|---|---|---|
| D-1 | RoDTEP-paid duty | **No RoDTEP split and no RoDTEP details.** The BOE voucher always uses **gross** duty: `Cr Customs Duty Advance = round(CustomsDutyTotal)`. Don't add a scrip ledger or scrip line, and don't show a RoDTEP banner or warning in Preview. Remove the "RoDTEP warning banner" text from the design's Non-Goals. |
| D-2 | Customs Duty Advance ref type | **Pending.** The user will share the current Customs Duty Advance outstanding report. Build the ref type as a setting (§A2); keep the default `New Ref` until it's confirmed. |
| D-3 | All other review points | **Accepted.** |
| D-4 | Narration rupee format | `Rs.123456` (plain digits, no grouping), as in the design's templates. |
| D-5 | Tally location | Support both: same PC (`localhost`) and a Tally server on the LAN. |

What the code confirms is already right:
- `0032` is the correct next migration number (latest is `0031_rodtep_calc_source.sql`).
- One BOE ↔ one shipment is enforced (`EnsureActiveBOEAvailable`), so per-shipment BOE vouchers never need splitting.
- `factory_delivery_date` exists (migration `0014`) and is already back-filled from `date_of_delivery`.
- All duty heads in the saved result are whole-INR (`roundWhole`).

---

## A. Accounting correctness (must fix)

### A1. Compute the "Customs Duty Paid" line by difference, and assert the parts
`duty_calc.go:414` is:
```
CustomsDutyTotal = max(0, round(GrossBCD + SWS + IGST + OtherCustomsDutiesTotal + Interest + RoundOff))
```
The design's formula omits `OtherCustomsDutiesTotal`. It happens to balance today only because `boe_entry/calculator.go` never sets `OtherCustomsDuties`, and `models.BOECalculationResult` doesn't store the total. The day ADD, safeguard duty, AIDC or another cess is wired in, every BOE voucher goes Dr ≠ Cr. The `max(0, …)` clamp can also break the identity.

Replace §3.2 "BOE Entry Amounts" with:
```go
grandTotalINR      := toRupees(result.CustomsDutyTotal)    // gross, per D-1
igstINR            := toRupees(result.IGSTTotal)
customsDutyPaidINR := grandTotalINR - igstINR              // by construction Dr == Cr
componentsINR      := toRupees(result.BCDTotal + result.SWSTotal + result.Interest + result.RoundOffAdjustment)
if customsDutyPaidINR != componentsINR {                    // other duties / clamp / drift
    block("Customs Duty Paid by difference = %d, by components = %d (Δ %d)", ...)
}
if igstINR < 0 || customsDutyPaidINR <= 0 || grandTotalINR <= 0 { block(...) }
```
Voucher lines (unchanged from the design, and gross per D-1):
- `Dr IGST Receivable (IMPORT)` = `igstINR`
- `Dr Customs Duty Paid(Raw Matl)` = `customsDutyPaidINR`
- `Cr Customs Duty Advance` = `grandTotalINR`

### A2. Make the ref type configurable per line (pending D-2)
If the ICEGATE duty payment voucher (Dr Customs Duty Advance / Cr Bank) already creates a bill reference for the BE, the BOE voucher must use **`Agst Ref`** with that same name. A second `New Ref` leaves both the advance and the bill open in Tally's outstanding report for ever.
- Settings: `boe_advance_ref_type` (`New Ref` | `Agst Ref`, default `New Ref`) and `invoice_supplier_ref_type` (default `New Ref`).
- The Customs Duty Advance ref name stays `<boe_ref_prefix><BENo>/<BEDate DD.MM.YY>`, editable in Preview. Once the outstanding report arrives, set the default prefix and format to match the names already in Tally.
- When a line is `Agst Ref`, pre-flight reads the bill's pending amount from Tally (read-only). Block if the bill doesn't exist or its pending amount is less than the line amount, and show the bill name and pending amount.
- Preview grid: the `Ref Type` column shows the configured type per row.

### A3. Exchange rate and number formatting in the narration
`icegate_parser.go` normalises `100 KRW = 7.25 INR` to `0.0725` per unit, so for KRW (the Korean group supplier) and JPY, the narration would print `Exch Rate:0.0725` where the BOE shows `7.25`. Specify:
- Per-100 currencies (KRW, JPY, and any currency the BOE quotes per 100): `Exch Rate:7.25/100`. Others: `Exch Rate:95.9`. Use `strconv.FormatFloat(rate, 'f', -1, 64)` so float artefacts like `95.900000001` never appear.
- `<InvoiceValueFormatted>`: the currency's minor units from `pkg/finance/money/currency.go` (KRW 0 dp, USD/EUR 2 dp).
- `Rs.<CustomsDutyGrandTotal>`: plain digits, `Rs.123456` (D-4). The amount is the gross total `grandTotalINR` (D-1).

---

## S. Tally data safety (must fix)

### S1. Ambiguous outcome: timeouts must not become `FAILED`
If the write times out, or the connection drops after Tally received the request, the voucher may already exist. Marking that `FAILED` releases the local lock and invites a duplicate push. Make these changes:
- Add statuses `PUSHING` and `UNKNOWN`.
- Insert the log row as `PUSHING` **before** the HTTP call, inside a transaction. That makes the partial unique index the concurrency lock (double-click, two windows).
- Index: `... WHERE status IN ('PUSHING','PUSHED','UNKNOWN')`.
- Transport error or timeout → `UNKNOWN`. The UI shows **Verify in Tally**, which looks the voucher up by REMOTEID (read-only) and resolves the row to `PUSHED` (capturing the master ID) or `FAILED`.
- On app start, any row left in `PUSHING` (crash mid-push) becomes `UNKNOWN`.

### S2. Deterministic REMOTEID and a stricter success test
- REMOTEID = `IMPMGR-<companyID>-<shipmentID>-<INVOICE|BOE>`, not a random UUID. A retry, or an XML file imported twice, then collides with the existing voucher instead of creating a second one.
- Success = `CREATED == 1 AND ALTERED == 0 AND ERRORS == 0 AND no LINEERROR`. **`ALTERED > 0` is a critical incident:** it means an existing voucher was changed. Log it, show it prominently and never mark it `PUSHED` silently.
- Store `LASTVCHID` / `LASTMID` from the response in `tally_master_id`.
- Verify on a test company how TallyPrime treats `ACTION="Create"` when the REMOTEID already exists (rejects it, or alters the voucher). The pre-flight REMOTEID check covers both cases, but the test should pin the behaviour down.

### S3. Duplicate check: drop the ±7-day window
The operator can edit the voucher date by more than 7 days, so a date-window check can miss a real duplicate.
- Primary check: an exact REMOTEID/GUID lookup, which doesn't depend on the date.
- Secondary check: `(VoucherType, Reference/BillRef, Amount)` across the **whole financial year** of the voucher date.
- Implement both as a **filtered TDL collection** (`FETCH` only the needed fields, `FILTER` on type/ref). Don't export the Day Book. Tally serves HTTP on its UI thread, so a full Day Book export on a large company freezes Tally for the accountants.

### S4. Company lock: lock on GUID, and check "loaded", not "currently selected"
- `SVCURRENTCOMPANY` in the import request directs the import to that company **if it is loaded**, whichever company is selected on screen. So the check is "the configured company is among the loaded companies", not "the selected company equals X".
- Two Tally companies can share a name (FY splits, restored copies). Store `tally_company_guid` (and the company number) when the user clicks "Use Currently Open Tally Company". Match on GUID first; match on name only as a fallback, with a warning.

### S5. Voucher date vs the Tally books period
Pre-flight must block when the voucher date is before the company's `BooksFrom` or outside its loaded period. Add a `tally_lock_date` setting (books closed up to) and block on or before it. Warn when the voucher date's FY differs from the BE date's FY: Delivery Date can fall in April for a March BE.

### S6. Re-run every check inside `PushVoucher`, and serialise pushes
- The **Run Safety Check** result in the UI is advisory only. `PushVoucher` must re-run checks 1–5 itself, immediately before sending.
- Hold one per-company `sync.Mutex` around the whole pre-flight + push.
- **Company-switch race:** `SwitchCompany` calls `SetDB(newDB)` on every service. A push running during a switch could write its log into the other company's database. Capture `db := s.db` once at the start of `PushVoucher` and use that handle throughout. Alternatively, make `SetDB` take the same mutex, so it waits for any push in progress.

### S7. The XML export path skips the live gates
**Download Tally XML** bypasses the company lock and the live duplicate check. With S2's deterministic REMOTEID, a re-import can't duplicate. Still:
- `XML_EXPORTED` should make the row show "Pending import in Tally". A later live push must do the REMOTEID lookup and, if it finds the voucher, adopt it as `PUSHED` rather than push again.
- Put `<SVCURRENTCOMPANY>` in the file and show the target company name in the download dialog.

---

## D. Source data (fits the existing code)

### D1. Reuse `boe_entry.Service.LoadShipmentContext`; don't re-parse the JSON
It already selects the latest non-deleted calculation (`ORDER BY created_at DESC LIMIT 1`), resolves `BOEID` from `shipments.boe_id` before `boe_calculations.boe_id`, and unmarshals `models.BOECalcParams` / `models.BOECalculationResult`. Call it, or extract its query into a shared repository function, so Tally and BOE Entry always agree on which calculation is current.

Update design §3.1 "BOE Calculation" to read only: `Params.ExchangeRate`, `Result.BCDTotal`, `Result.SWSTotal`, `Result.IGSTTotal`, `Result.Interest`, `Result.RoundOffAdjustment`, `Result.CustomsDutyTotal`, `Result.TotalInvoiceValue`. Remove `RoDTEPScripUtilized` (D-1).

### D2. Eligibility rules
A shipment is eligible only when **all** of these hold:
- the calculation `status = 'Reconciled'`
- the BOE is linked and `deleted_at IS NULL`
- `HasBlockingBCDOverride == false`
- `HasBlockingRoDTEPOverrun == false` (this blocks a calculation with a data error; it doesn't show RoDTEP details)

Otherwise show the reason as a badge (`Awaiting BOE Data`, `BCD override`, `Calculation error`, …).

### D3. Drift detection after push
Add `source_hash` and `source_snapshot_json` to `tally_voucher_logs`. Hash the computed amounts, refs, date and ledger names at push time. If the BOE calculation or shipment is edited later, the queue shows **"Changed after push"** with a diff. The voucher in Tally is then stale, and today nothing would tell anyone.

### D4. Cross-check in the preview (warning, not a block)
`shipments.invoice_value` vs `result.TotalInvoiceValue`: if they differ by more than 0.01, the invoice amount doesn't match what customs assessed.

### D5. Use the money package, not `math.Round` on floats
`invoiceValue * exchangeRate` in float64 can land on `x.4999999` and round the wrong way. Convert to integer minor units and use `pkg/finance/money` (`ApplyRate`, `RoundNearestRupee`, `RoundFloatToRupeePaise`), the same helpers `duty_calc.go` uses. State "round half away from zero to whole rupee" once in §3.2.

---

## T. Tally voucher content

### T1. Build from a "golden voucher" exported from the real Tally (highest-value step)
Before writing the XML builder, open one existing hand-entered voucher of each type (Purchase, Import Purchases) in the live Tally company, export it as XML, and commit the files as `backend/services/tally/testdata/golden_*.xml`. Unit tests then diff the generated XML against them, tag by tag. This settles most of §7 "left to the builder" (DATE/EFFECTIVEDATE, PARTYLEDGERNAME, ISPARTYLEDGER, GST fields, PERSISTEDVIEW) from your own Tally version instead of guesswork.

### T2. Purchase voucher fields to set explicitly
- `PARTYLEDGERNAME` = the mapped supplier ledger.
- `REFERENCE` = invoice number and `REFERENCEDATE` = invoice date (the supplier invoice no./date fields). The secondary duplicate check (S3) and Tally's own reports use them.
- Voucher numbering: if the voucher type uses **Manual** numbering, Tally needs a `VOUCHERNUMBER`. Read the numbering method during sync and either supply a number or block with a clear message.

### T3. GST import reconciliation fields
If the golden IGST voucher (T1) carries BE No / BE Date / Port Code fields for TallyPrime's GSTR-2B import (IMPG) reconciliation, the generated voucher must carry them too. Otherwise every imported voucher shows "unmatched". `boe_details.location` gives the port.

### T4. Name matching
Tally treats master names as case-insensitive. Compare trimmed, case-insensitive names in the master-existence check, but send the canonical spelling from the cache. Add `COLLATE NOCASE` to the cache and mapping keys, and store `TRIM`med values.

### T5. Bill-wise allocation
Attach `BILLALLOCATIONS.LIST` only to ledgers that are bill-wise in Tally (`is_billwise_on` from sync). If a ledger the user expects to be bill-wise (supplier, Customs Duty Advance) comes back as non-bill-wise from sync, warn in the Mapping page. Don't add a manual override toggle that can disagree with Tally.

---

## H. Spec hygiene and wiring

1. **§3.3 contains draft reasoning** ("Wait—let's check Tally Prime behavior!…"). Replace it with the plain rule from T5. Agents implement text like this literally.
2. Make §2 and §3.3 consistent: say that Ref No is **displayed** on every preview row but **sent** only for bill-wise ledgers. Also fix `<InvDate>` vs `<InvoiceDate>` naming, and remove the muddled bill-wise parenthetical in §5.1.
3. **Non-Goals:** replace the "No Separate RoDTEP Scrip Ledger Split" bullet with: "RoDTEP is not shown or split; the BOE voucher always uses gross `CustomsDutyTotal` (D-1)."
4. **Read-only guard:** every new bound method must appear in exactly one list. Missing from the spec: `RunSafetyCheck`, `TestConnection`, `VerifyPushStatus` (S1). All of them make network calls, so they belong in the **blocked** list. Extend `readonly_guard_test.go` to assert that every `tally.Service` method is classified.
5. **Permission:** add `PermTallyPush = "tally.push"` in `rbac.go` (Administrator and Manager by default) for Push, Reset Push Lock and Settings. Keep `data.read` for viewing.
6. **Audit:** call `audit.RecordTableAuditTx` for settings and mapping saves, every push attempt (with outcome), and every Reset Push Lock.
7. **Mobile:** desktop only. Exclude it from `mobile_sync` and hide the routes in the mobile build.
8. **Timeouts:** make them configurable (read 10 s and write 15 s defaults are fine). Ledger sync on a large company can need 30–60 s.
9. **Server URL (D-5):** allow loopback and private LAN addresses only (Tally's HTTP port has no authentication). Add help text: "In TallyPrime, enable the server on port 9000 under Help (F1) > Settings > Connectivity. If Tally runs on another PC, use that PC's LAN IP and allow port 9000 in its firewall."
10. **Sequencing:** Invoice and BOE entries are independent. Add **Push both**, which runs them one after the other and reports each result separately. If one fails, don't roll back the other; Tally has no cross-voucher transaction.

---

## Revised schema deltas (`0032_tally_prime_integration.sql`)

```sql
-- tally_settings: add
tally_company_guid        TEXT NOT NULL DEFAULT '',
tally_lock_date           TEXT NOT NULL DEFAULT '',          -- YYYY-MM-DD, books closed up to
invoice_supplier_ref_type TEXT NOT NULL DEFAULT 'New Ref' CHECK (invoice_supplier_ref_type IN ('New Ref','Agst Ref')),
boe_advance_ref_type      TEXT NOT NULL DEFAULT 'New Ref' CHECK (boe_advance_ref_type IN ('New Ref','Agst Ref')),
read_timeout_sec          INTEGER NOT NULL DEFAULT 10,
write_timeout_sec         INTEGER NOT NULL DEFAULT 15,
live_push_enabled         INTEGER NOT NULL DEFAULT 0,        -- see rollout
-- seed:
INSERT OR IGNORE INTO tally_settings (id) VALUES (1);

-- tally_ledger_cache / tally_voucher_type_cache
name TEXT PRIMARY KEY COLLATE NOCASE
-- tally_category_mappings
goods_category TEXT NOT NULL UNIQUE COLLATE NOCASE

-- tally_voucher_logs: change/add
status TEXT NOT NULL CHECK (status IN ('PUSHING','PUSHED','UNKNOWN','FAILED','XML_EXPORTED','RESET')),
ref_type             TEXT NOT NULL DEFAULT '',
source_hash          TEXT NOT NULL DEFAULT '',
source_snapshot_json TEXT NOT NULL DEFAULT '',
tally_company_guid   TEXT NOT NULL DEFAULT '',
altered_count        INTEGER NOT NULL DEFAULT 0,

CREATE UNIQUE INDEX IF NOT EXISTS idx_tally_active_push
  ON tally_voucher_logs(shipment_id, entry_kind)
  WHERE status IN ('PUSHING','PUSHED','UNKNOWN');
CREATE INDEX IF NOT EXISTS idx_tally_logs_shipment
  ON tally_voucher_logs(shipment_id, entry_kind, pushed_at);
```

---

## Rollout

1. **Phase 1a (no live writes):** Mapping page, Sync (read-only), Preview, **Download Tally XML**. The accountant imports the XML into a **test copy** of the Tally company and checks it against hand-entered vouchers. Confirm the D-2 ref type here.
2. **Phase 1b:** live push behind `live_push_enabled` (default off, Administrator-only toggle). Turn it on after a batch of XML imports has matched.
3. Tests that must exist before 1b:
   - golden-XML diff (T1)
   - property test: Dr == Cr for randomised `BOECalculationResult`, including negative round-off and scrip-used calculations (always gross basis)
   - escaping (`A & B Co., Ltd.`, `<`, quotes, newlines in the narration)
   - KRW narration `Exch Rate:7.25/100`
   - mock-Tally timeout → `UNKNOWN`
   - `ALTERED=1` → incident
   - `Agst Ref` with a missing or short bill → block
   - company switch during a push
   - read-only guard classification

---

## Still open
- **D-2:** the Customs Duty Advance ref type and ref name format, to be confirmed from the user's outstanding report. Only the defaults of `boe_advance_ref_type` and `boe_ref_prefix` change; no code change is needed.
