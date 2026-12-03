# Gmail AI Agent Automation — Design Specification

**Date:** 2026-12-03  
**Status:** Ready for Approval  
**Target System:** Import Manager Next Generation (Go 1.26 + Wails v3 + SQLCipher + React 19 / TypeScript)

---

## 1. Intent & Why

Import operations receive shipment pre-alerts, upcoming shipment schedules, commercial invoices, packing lists, and Bills of Lading (BL / AWB) by email—often as multiple emails over days or weeks for a single shipment. Currently, operators manually open forwarded emails/PDFs and re-type shipment headers, vessel/ETD/ETA dates, container numbers, BL details, and invoice line items into Import Manager.

**Objective:** Build an in-app **Gmail AI Agent** that connects to a dedicated Gmail account (`gmail.readonly`), pulls forwarded pre-alert, upcoming shipment, commercial invoice, and BL emails (on manual **Sync Now** and background polling), extracts structured data from both email bodies and attachments (PDF, Excel, images) via the existing OpenRouter AI service, matches against existing shipments when applicable, validates against Master records, and stages every create/update in a **Verify & Approve** review queue before writing to SQLCipher.

---

## 2. Goals, Non-Goals & Anti-Goals

### Goals
1. **Dedicated Gmail OAuth Integration:** Connect a dedicated Gmail account via Google OAuth2 loopback (`http://127.0.0.1:8765/callback`) with `gmail.readonly` + `userinfo.email` scope, reusing the existing Google Cloud OAuth Client ID/Secret setup pattern (and optionally sharing the configured Google Drive OAuth client credentials).
2. **Scoped Email Ingestion (Sync Now + Polling):** Fetch recent unread/new emails forwarded from the user's configured main email ID(s) / approved senders, deduplicating strictly by `gmail_message_id`.
3. **Multimodal Extraction (Body + Attachments):** Parse forwarded email headers/bodies, CSV/text, Excel (`.xlsx`), digital PDFs, scanned PDFs, and images (`.png`/`.jpg`/`.jpeg`/`.webp`) using Go + frontend `pdfjs-dist`/`exceljs` preparation + existing OpenRouter AI service. (Strictly 1 email = 1 shipment/proposal; legacy binary `.xls` is marked `UNSUPPORTED` with a clear notice.)
4. **Match & Propose Updates:** Detect whether an incoming email belongs to an existing shipment (by BL/AWB#, Invoice#, or Container#) and stage a field/container/invoice **diff** (`UPDATE_SHIPMENT`), or stage a `CREATE_SHIPMENT` proposal when unmatched.
5. **Strict Master Validation & HSN Compliance:**
   - Verify extracted Supplier and every Invoice Line Item Part Number against `suppliers` and `item_master`.
   - If any Supplier or Part Number is missing/unmatched, flag a clear alert naming the exact missing details for that Invoice No, block approval until the user creates them in Masters, and provide a **Recheck Masters** action.
   - **Never** import or use the supplier's HSN code from the commercial invoice; always populate HSN and duty/SWS/IGST percentages strictly from `item_master`.
6. **Verify & Approve Queue:** Provide a dedicated UI screen where the user reviews extracted fields, edits if needed, reviews existing-shipment diffs, previews the original email/attachments, and clicks **Approve & Save** (or **Reject** / **Ignore**).

### Non-Goals
- **No blind auto-approval / auto-creation:** Every create or update requires explicit user verification and approval.
- **No auto-creation of Master data:** Never automatically insert into `suppliers` or `items` (`item_master`).
- **No Gmail write/modify operations:** Strictly `gmail.readonly` — never mark read, label, archive, reply, or delete emails in Gmail.
- **No direct scanning of personal/main inbox without forwarding:** Works against the connected dedicated Gmail account (with optional sender filter for the user's main email ID).
- **No BOE modification or overwriting frozen shipments:** Reconciled BOEs and frozen shipments are protected.
- **No `mobile/` app UI or sync schema changes** in this phase.

### Anti-Goals (What Would Make This a Failure)
- Importing supplier-printed HSN codes from invoices instead of `item_master` HSN codes (customs compliance risk).
- Creating duplicate shipments when a follow-up BL or commercial invoice arrives for an existing pre-alert shipment.
- Overwriting populated shipment fields silently without showing a diff to the user.
- Mistaking the user's forwarding email address (`From:`) for the supplier or forwarder.
- Storing unencrypted sensitive commercial invoice attachments on disk outside encrypted storage/SQLCipher.

---

## 3. Constraints & Codebase Findings

1. **Migration Audit Invariant (`backend/database/migrations/migrations_audit_test.go`):**
   - Currently asserts exact version `27`, `176` tables, and `1` view (`report_view`).
   - Adding 3 new tables (`gmail_agent_emails`, `gmail_agent_attachments`, `gmail_agent_proposals`) in `0028_gmail_ai_agent.sql` keeps `1` view (`report_view`) and updates `migrations_audit_test.go` to version `28` and `179` tables.
2. **Frontend Document Preparation (`frontend/src/lib/document-ai.ts` & `exceljs`):**
   - Go (`go.mod`) has no PDF or Excel dependencies, whereas `frontend` already bundles `pdfjs-dist` (text extraction + JPEG page rendering for scanned PDFs) and `exceljs` (`.xlsx` parsing).
   - Therefore, Go fetches and stores emails/attachments, and the running Wails React WebView prepares PDF/`.xlsx`/image payloads via a background listener and submits them back to Go for OpenRouter AI extraction (**Approach A**). Legacy binary `.xls` is not supported by `exceljs` and is flagged `UNSUPPORTED` in the UI.
3. **OpenRouter AI Service & Redaction (`backend/services/ai/service.go`, `redactor.go`):**
   - `ai.Service` enforces daily call limits (`ai_openrouter_config`), RPM pacing, and `RedactSensitiveText` (when `RedactSensitiveData` is enabled).
   - **Important nuance:** `RedactSensitiveText` masks email addresses and any 10+ digit sequence as `[REDACTED_NUMBER]`. A 10–12 digit BL/AWB number, container-related reference, or long invoice number could be masked if passed through `RedactSensitiveText` blindly. For `ExtractLogisticsEmail`, we must either apply targeted PII redaction (redacting GSTIN/PAN/IEC/phone lines while preserving reference/BL/invoice numbers) or bypass numeric-reference masking on clearly labeled shipping fields, and extract deterministic sender/forwarded metadata in Go before AI runs.
4. **Google OAuth2 Pattern & Company Scoping (`backend/services/google_drive/service.go`, `backend/services/security/rbac.go`):**
   - Uses `127.0.0.1:8765/callback` loopback listener, `crypto.SecretStore` (Windows Credential Manager), and user-supplied Google Cloud OAuth Client ID/Secret.
   - **Builder Call — Per-Company Token Isolation:** Because Import Manager supports switching company databases (`bootstrap.SwitchDatabase`) and a dedicated Gmail account may belong to a specific company, Gmail OAuth tokens are stored per active company (`gmail_oauth_tokens_<companyID>`) in Windows Credential Manager and rebound on `SetDB`, while OAuth Client ID/Secret can fall back to `crypto.GoogleDriveOAuthClientAccount` when "Reuse Google Drive OAuth Client Credentials" is enabled (or use `gmail_oauth_client_<companyID>`).
   - **Builder Call — RBAC Permissions:** `operator` and above (`PermDataRead` / `PermDataWrite`) can view the Email AI Inbox, run **Sync Now**, click **Recheck Masters**, and **Verify & Approve / Reject** proposals, whereas connecting/disconnecting Gmail OAuth and editing sender/polling settings require `manager` / `administrator` (`PermBackupSettings`).
   - Reusing the exact redirect URI `http://127.0.0.1:8765/callback` avoids requiring users to configure a second redirect URI in Google Cloud Console (both flows are interactive and never run simultaneously).
5. **Company Switch & Restore Control (`backend/app/bootstrap/bootstrap.go`, `backend/scheduler/scheduler.go`):**
   - Import Manager supports multi-company DB switching (`SetDB(newDB)`) and database restore locking (`RestoreControl.IsRestoring()`).
   - `gmail_agent.Service` must implement `SetDB(db *sql.DB)` (wired into the company switch handler in `bootstrap.go`) and check `RestoreControl` during scheduler polls.
6. **Shipment & Invoice Persistence Invariants:**
   - `ShipmentService` and `0001_initial_schema.sql` require `invoice_number`, `invoice_date`, `goods_category`, `invoice_value`, `invoice_currency`, and `incoterm` (`NOT NULL`), and deduplicate by `(supplier_id, invoice_number)`. Because only complete pre-alerts are sent (incomplete/multi-invoice BLs are entered manually), `ApproveProposal` enforces non-empty `InvoiceNumber` and valid `InvoiceDate` before creating a new shipment.
   - `ShipmentRepository.Update` only syncs `shipment_containers` when `SyncContainers: true` is set (`backend/models/shipment_invoice.go`).
   - `InvoiceWizard.SaveInvoice` (`backend/services/invoice_wizard/service.go`) requires valid `ItemID` references in `items` and writes `HSNCode`, `DutyPercent`, `SWSPercent`, `IGSTPercent` from `item_master`. `GmailAgent` creates new invoices in **`Draft` status by default** (so minor freight/discount/rounding differences never block Verify & Approve; operators finalize in Invoice Wizard when ready) and pulls HSN/duty rates strictly from `item_master` inside a single SQLCipher transaction.

---

## 4. Approaches Considered

- **Approach A (Chosen): Go Gmail Sync + Frontend-Assisted PDF/Excel Preparation** — Go handles OAuth2, Gmail REST API polling, MIME parsing, encrypted staging, shipment matching, master validation, and transactional approval; the open React WebView reuses `pdfjs-dist` and `exceljs` to prepare PDF/Excel/image attachments for Go's OpenRouter AI extraction. Zero new Go dependencies, full scanned-PDF vision support, no external binaries in the Windows installer.
- **Approach B (Rejected): 100% Pure-Go Backend Extraction** — Pure-Go PDF libraries cannot render scanned/image BLs or commercial invoices to JPEGs for vision AI without bundling native Poppler/PDFium binaries into the NSIS installer.
- **Approach C (Rejected): Hybrid Go Excel/Digital-PDF + Frontend Scanned-PDF Fallback** — Duplicates spreadsheet/PDF parsing across Go and TypeScript and adds Go `excelize`/PDF dependencies with minimal gain because the Wails WebView is always active while the desktop app runs.

---

## 5. Detailed Design

### 5.1 Database Schema (`0028_gmail_ai_agent.sql`)

All 3 tables follow SQLCipher conventions (`TEXT PRIMARY KEY`, ISO-8601 timestamps, `deleted_at TEXT` where soft-delete applies):

1. **`gmail_agent_emails`**
   - `id TEXT PRIMARY KEY`
   - `gmail_message_id TEXT NOT NULL UNIQUE`
   - `gmail_thread_id TEXT NOT NULL DEFAULT ''`
   - `from_header TEXT NOT NULL DEFAULT ''` — raw Gmail `From` header (typically the user's main email ID)
   - `forwarded_from TEXT NOT NULL DEFAULT ''` — parsed original sender from `Fwd:` block if present
   - `subject TEXT NOT NULL DEFAULT ''`
   - `received_at TEXT NOT NULL DEFAULT ''`
   - `snippet TEXT NOT NULL DEFAULT ''`
   - `body_text TEXT NOT NULL DEFAULT ''` — plain text (or HTML-stripped text) of email body
   - `processing_status TEXT NOT NULL DEFAULT 'PENDING_PREP'` — `PENDING_PREP` | `PENDING_AI` | `PROCESSED` | `IGNORED` | `FAILED`
   - `error_message TEXT NOT NULL DEFAULT ''`
   - `created_at TEXT NOT NULL`
   - `updated_at TEXT NOT NULL`

2. **`gmail_agent_attachments`**
   - `id TEXT PRIMARY KEY`
   - `email_id TEXT NOT NULL REFERENCES gmail_agent_emails(id) ON DELETE CASCADE`
   - `gmail_attachment_id TEXT NOT NULL DEFAULT ''`
   - `filename TEXT NOT NULL`
   - `mime_type TEXT NOT NULL`
   - `size_bytes INTEGER NOT NULL DEFAULT 0`
   - `encrypted_payload BLOB` — AES-256-GCM encrypted raw bytes (or cleared/NULLed once proposal is `APPROVED` / `REJECTED` / `IGNORED` to keep DB compact; max 15 MB per attachment)
   - `extracted_text TEXT NOT NULL DEFAULT ''` — populated by Go (CSV/text) or frontend (`pdfjs-dist` / `exceljs`)
   - `prep_status TEXT NOT NULL DEFAULT 'PENDING'` — `PENDING` | `READY` | `UNSUPPORTED` | `FAILED`
   - `prep_error TEXT NOT NULL DEFAULT ''`
   - `created_at TEXT NOT NULL`

3. **`gmail_agent_proposals`**
   - `id TEXT PRIMARY KEY`
   - `email_id TEXT NOT NULL UNIQUE REFERENCES gmail_agent_emails(id) ON DELETE CASCADE` — enforces 1 email = 1 shipment/proposal
   - `proposal_action TEXT NOT NULL` — `CREATE_SHIPMENT` | `UPDATE_SHIPMENT` | `NO_ACTION`
   - `doc_category TEXT NOT NULL` — `PRE_ALERT` | `UPCOMING_SHIPMENT` | `COMMERCIAL_INVOICE` | `BL_DETAILS` | `MIXED` | `UNRELATED`
   - `matched_shipment_id TEXT REFERENCES shipments(id) ON DELETE SET NULL`
   - `match_reason TEXT NOT NULL DEFAULT ''` — e.g. `Matched by BL/AWB MAEU123456` or `Matched by Invoice INV-2026-041`
   - `resolved_supplier_id TEXT REFERENCES suppliers(id) ON DELETE SET NULL`
   - `extracted_json TEXT NOT NULL` — canonical JSON of extracted `Shipment`, `BL`, `Containers`, `InvoiceHeader`, and `InvoiceLines` (without HSN)
   - `diff_json TEXT NOT NULL DEFAULT '{}'` — field/container/invoice diff when `proposal_action = 'UPDATE_SHIPMENT'`
   - `missing_masters_json TEXT NOT NULL DEFAULT '{}'` — structured list of missing supplier name and/or missing part numbers for `invoiceNumber`
   - `approval_status TEXT NOT NULL DEFAULT 'PENDING_REVIEW'` — `PENDING_REVIEW` | `NEEDS_MASTER_DATA` | `APPROVED` | `REJECTED` | `IGNORED`
   - `approved_shipment_id TEXT NOT NULL DEFAULT ''`
   - `approved_invoice_id TEXT NOT NULL DEFAULT ''`
   - `reviewed_by TEXT NOT NULL DEFAULT ''`
   - `reviewed_at TEXT NOT NULL DEFAULT ''`
   - `rejection_reason TEXT NOT NULL DEFAULT ''`
   - `model_used TEXT NOT NULL DEFAULT ''`
   - `created_at TEXT NOT NULL`
   - `updated_at TEXT NOT NULL`

Indexes:
- `idx_gmail_emails_status ON gmail_agent_emails(processing_status, received_at DESC)`
- `idx_gmail_attachments_email ON gmail_agent_attachments(email_id, prep_status)`
- `idx_gmail_proposals_status ON gmail_agent_proposals(approval_status, created_at DESC)`
- `idx_gmail_proposals_shipment ON gmail_agent_proposals(matched_shipment_id)`

---

### 5.2 Secret Store & Configuration (`backend/crypto/keystore.go`, `app_settings`)

1. **Windows Credential Manager Keys (`backend/crypto/keystore.go`):**
   - `GmailOAuthClientAccountPrefix = "gmail_oauth_client_"` (per-company optional ClientID + ClientSecret JSON, keyed by `companyID`)
   - `GmailOAuthTokensAccountPrefix = "gmail_oauth_tokens_"` (per-company `accessToken`, `refreshToken`, `expiry`, `email` keyed by `companyID`)
2. **Persisted Settings (`app_settings` key `gmail_agent_config`):**
   ```json
   {
     "enabled": true,
     "reuseDriveOAuthClient": true,
     "allowedSenders": ["main.user@company.com"],
     "pollingIntervalMinutes": 15,
     "lookbackDays": 7,
     "lastSyncAt": "",
     "lastSyncStatus": "",
     "lastSyncError": "",
     "lastSyncNewCount": 0
   }
   ```
   - `allowedSenders`: List of normalized lowercase email addresses or `@domain.com` rules. When non-empty, Gmail search query adds `from:(addr1 OR addr2)` AND Go double-checks the parsed `From` header (allowing forwarded mail from your main email ID while ignoring spam/other senders).

---

### 5.3 Backend Services (`backend/services/gmail_agent/`)

#### OAuth & Gmail REST Client
- Mirrors [google_drive/service.go](file:///d:/Import%20System/backend/services/google_drive/service.go) loopback pattern:
  - `SaveClientConfig`, `GetStatus`, `StartOAuthFlow`, `CompleteOAuthCode`, `Disconnect`, `TestConnection`.
  - Uses `https://www.googleapis.com/auth/gmail.readonly https://www.googleapis.com/auth/userinfo.email` and `access_type=offline&prompt=consent`.
  - Refreshes expired access tokens automatically via `https://oauth2.googleapis.com/token`.
- **Gmail Sync (`SyncNow` & Scheduler Tick):**
  1. Guard with `syncMu` (prevent concurrent syncs) and `RestoreControl.IsRestoring()`.
  2. Query `GET https://gmail.googleapis.com/gmail/v1/users/me/messages?q=<query>&maxResults=50`:
     - `<query>` = `after:<unix(now - lookbackDays)>` + optional `from:(...)`.
  3. Skip any `gmail_message_id` already in `gmail_agent_emails`.
  4. Fetch `GET .../messages/{id}?format=full`.
  5. Walk MIME tree recursively (`multipart/*`, `text/plain`, `text/html`, attachments):
     - Decode base64url body (`text/plain` preferred, fallback HTML stripped cleanly to plain text).
     - Parse forwarded headers (`From:`, `Date:`, `Subject:` inside `---------- Forwarded message ---------` or `Original Message` blocks) into `forwarded_from`.
     - Download relevant attachments (`.pdf`, `.xlsx`, `.csv`, `.txt`, `.png`, `.jpg`, `.jpeg`, `.webp`, max 15 MB each; legacy `.xls` attachments are recorded with `prep_status = 'UNSUPPORTED'` and a clear UI note). Encrypt payload with an internal AES-256-GCM helper (`crypto.EncryptAESGCM` / `DecryptAESGCM` using a local key or DB key) before storing in `gmail_agent_attachments.encrypted_payload`.
  6. Determine initial `processing_status`:
     - If all attachments are `READY` (e.g., plain email body or CSV/TXT only), immediately mark `PENDING_AI` and run AI extraction in Go.
     - If any attachment is PDF/`.xlsx`/Image (`prep_status = 'PENDING'`), mark `PENDING_PREP` and emit Wails event `gmail:prep_needed` so the React background bridge prepares them.

#### Background Scheduler Integration (`backend/scheduler/scheduler.go`)
- Add optional `GmailSyncRunner` interface (`RunScheduledSync(ctx context.Context) error`) to `scheduler.Scheduler`.
- On each 5-minute scheduler tick, `GmailAgent.RunScheduledSync`:
  - Checks `cfg.Enabled`, OAuth connected, and `time.Since(lastSyncAt) >= time.Duration(cfg.PollingIntervalMinutes) * time.Minute`.
  - Runs `SyncNow("scheduler")` if due, and emits Wails event `gmail:sync_updated` if new emails or proposals were added.

---

### 5.4 Attachment Preparation & AI Extraction Pipeline

1. **Frontend Background Bridge (`frontend/src/components/gmail/GmailAgentBridge.tsx`):**
   - Mounted once in `AppShell` (runs quietly in background whenever the app is open).
   - Subscribes to Wails event `gmail:prep_needed` (and runs once on mount if `ListPendingAttachmentPreps()` is non-empty).
   - For each pending attachment:
     - Calls `GetAttachmentPayload(attachmentID)` -> returns `{ filename, mimeType, base64Data }`.
     - **PDF**: uses `extractTextFromPdf` + `renderPdfPagesToDataUrls(bytes, 4)` from [document-ai.ts](file:///d:/Import%20System/frontend/src/lib/document-ai.ts) (renders up to 4 pages as compressed JPEGs if embedded text is sparse or for visual invoice/BL tables).
     - **Excel (`.xlsx`)**: loads workbook via `exceljs`, converts non-empty sheets to tab-delimited text rows (preserving sheet names & headers).
     - **Image (`.png`/`.jpg`/`.webp`)**: compresses via `compressImageFileToDataUrl` from [document-ai.ts](file:///d:/Import%20System/frontend/src/lib/document-ai.ts).
   - Calls `SubmitPreparedEmail(emailID, preparedAttachments[], imageDataUrls[])` -> Go persists `extracted_text`, runs OpenRouter AI extraction, matches shipments, validates Masters, creates the `gmail_agent_proposals` row, and emits `gmail:proposals_updated`.
   - Note: `imageDataUrls` are held only in memory for the OpenRouter request and **not** persisted to SQLCipher; users previewing attachments in the Verify & Approve UI render directly from `GetAttachmentPayload(attachmentID)` on demand.

2. **AI Extraction (`backend/services/ai/service.go` — `ExtractLogisticsEmail`):**
   - Reuses `ai.Service` rate limit, model fallback chain, and OpenRouter client (`client.go`).
   - Prompt receives:
     - Email metadata (`subject`, `receivedAt`, `forwardedFrom`)
     - Email body text + each attachment's filename & `extracted_text`
     - Compressed JPEG data URLs (for scanned PDFs / images)
   - Prompt explicitly instructs the model:
     - Account for forwarded emails (`Fwd:`), extracting the **original supplier/shipper and forwarder/CHA**, NOT the user's forwarding address.
     - Classify `docCategory`: `PRE_ALERT` | `UPCOMING_SHIPMENT` | `COMMERCIAL_INVOICE` | `BL_DETAILS` | `MIXED` | `UNRELATED`.
     - Extract structured `Shipment` + `BL` (`blAwbNumber`, `blAwbDate`, `vesselName`, `forwarderName`, `chaName`, `etd`, `eta`, `revisedEta`, `actualEtd`, `actualEta`, `grossWeightKg`, `incoterm`, `shipmentMode`, `shipmentType`), `Containers[]` (`containerNumber`, `containerSizeType`), `InvoiceHeader` (`invoiceNumber`, `invoiceDate`, `currency`, `totalValue`), and `InvoiceLines[]` (`partNumber`, `description`, `unit`, `quantity`, `unitPrice`).
     - **Explicitly instruct:** *"Do NOT extract or return HSN / HS / tariff codes from the invoice."* And in Go unmarshaling, `AIExtractedLogisticsLine` has **no** `HSNCode` field at all—making it structurally impossible for supplier HSN codes to enter the pipeline.
   - Redaction safety: When `RedactSensitiveData` is enabled, redact GSTIN/PAN/IEC/email-addresses/phone-labeled lines while **preserving** BL/AWB/Container/Invoice/Part numbers so OpenRouter receives accurate logistics identifiers.

---

### 5.5 Shipment Matching, Diff Engine & Strict Master Validation

1. **Shipment Matching (`matchExistingShipment`):**
   - Search active `shipments` (`deleted_at IS NULL`) in deterministic priority:
     1. Normalized `bl_awb_number` (exact uppercase alphanumeric match, non-empty)
     2. Normalized `invoice_number` (exact match; if multiple suppliers share an invoice#, disambiguate by `resolved_supplier_id`)
     3. Normalized `container_number` via `shipment_containers` (`deleted_at IS NULL`)
   - If a match is found:
     - `proposal_action = "UPDATE_SHIPMENT"`, `matched_shipment_id = sh.ID`.
     - Compute `diff_json`:
       - **Scalar shipment fields**: Only propose updates where (a) the current DB field is empty and extracted value is non-empty, OR (b) the field is a live transit milestone/schedule update (`RevisedETA`, `ActualETD`, `ActualETA`, `BLAWBNumber`, `BLAWBDate`, `VesselName`, `ForwarderName`, `CHAName`, `DONumber`, `DOReleaseDate`, `DOStatus`, `GrossWeightKg`) whose extracted value differs from current. Each diff entry carries `{ field, label, oldValue, newValue, selected: true }`.
       - **Containers**: New containers not already in `shipment_containers` (by normalized `containerNumber`) are flagged as `ADD_CONTAINER`.
       - **Invoice & Line Items**: Check if an active invoice with `invoiceNumber` already exists on `sh.ID`. If not, stage `ADD_INVOICE` with its line items; if it already exists, flag `invoiceAlreadyExists: true` (do not silently duplicate or overwrite finalized invoices).
     - **Protection guard**: If `sh.IsFrozen` is true or a reconciled/final BOE is linked, set `blockedReason` so the user sees a prominent warning and cannot accidentally overwrite frozen records.

2. **Master Data Validation (`ValidateProposalMasters`):**
   - Runs automatically after extraction AND whenever the user clicks **Recheck Masters** (or before `ApproveProposal` commits).
   - **Supplier check:**
     - Match `extracted.supplierName` (case-insensitive trimmed, ignoring common suffixes like `CO., LTD`, `PVT LTD`, `INC`, punctuation) against `suppliers.supplier_name` (`deleted_at IS NULL`) — or exact `resolved_supplier_id` if user picked/mapped one, or inherited from `matched_shipment.supplier_id` on `UPDATE_SHIPMENT` when email is a forwarder BL/pre-alert without supplier name.
     - Note: If the email is a forwarder `PRE_ALERT` or `BL_DETAILS` for a brand-new `CREATE_SHIPMENT` and the supplier isn't yet identified or doesn't match `suppliers`, record `missingSupplier` with the extracted supplier/forwarder context and `invoiceNumber` (if present).
   - **Part Number check (for all extracted invoice lines):**
     - Match each `line.partNumber` (trimmed, case-insensitive) against `items.part_number` (`deleted_at IS NULL`).
     - Collect all unmatched lines into `missing_masters_json.missingParts[]` (`{ partNumber, description, invoiceNumber }`).
   - **Status & Alert:**
     - If `missingSupplier` is true OR `len(missingParts) > 0`:
       - Set `approval_status = 'NEEDS_MASTER_DATA'`.
       - Store alert summary: e.g. `"Unavailable / not matched for Invoice <INV-NO>: Supplier '<Name>'; Part No(s): <PART-1>, <PART-2>. Create missing Masters and click Recheck."`
       - Disable **Approve & Save** until resolved and rechecked.
     - Once every line matches `items`:
       - Populate preview fields on each line from `item_master` (`itemId`, `hsnCode`, `dutyPercent`, `swsPercent`, `igstPercent`, `masterUnitPrice`, `priceDiverged`), ensuring the UI clearly shows HSN comes from Item Master.

---

### 5.6 Transactional Verify & Approve Commit (`ApproveProposal`)

On user clicking **Approve & Save** with reviewed/edited payload `ApproveProposalInput`:
1. Re-validate Masters (`SupplierID` exists & active; every invoice line `ItemID` exists & active; re-fetch `HSNCode`, `DutyPercent`, `SWSPercent`, `IGSTPercent` from `items` — never trust client/AI HSN) and for `CREATE_SHIPMENT` validate required `InvoiceNumber`, valid `InvoiceDate`, and no duplicate `(supplier_id, invoice_number)` shipment.
2. Execute inside one SQLCipher transaction (`transactions.WithTx`):
   - If `CREATE_SHIPMENT`:
     - Insert into `shipments` (default status: `in-transit` if `actualEtd` or `blAwbNumber` present, else `docs-rcvd` as editable by user in review).
     - Insert `Containers` into `shipment_containers` (with `SyncContainers: true` logic).
   - If `UPDATE_SHIPMENT`:
     - Verify shipment not frozen; apply only user-selected diff fields to `shipments`.
     - Upsert new `Containers` into `shipment_containers` without wiping existing container warehouse/delivery state.
   - If `invoiceLines` present (and user opted to create invoice):
     - Insert `invoices` with `status = 'Draft'` + `invoice_line_items` (calculating `line_total`, `computed_total`, `price_diverged` vs `item_master.unit_price`, using `item_master` HSN & duty rates; resolving `container_id` by matching container number if specified on line).
     - Update `shipments.invoice_number`, `invoice_date`, `invoice_value`, `invoice_currency` if they changed/improved on an existing shipment (never clobbering without diff approval).
   - Update `gmail_agent_proposals`: `approval_status = 'APPROVED'`, `approved_shipment_id`, `approved_invoice_id`, `reviewed_by`, `reviewed_at`.
   - Clear `gmail_agent_attachments.encrypted_payload = NULL` for the email to reclaim space.
   - Record audit entries via `audit.RecordTableAudit`.

---

### 5.7 Frontend UI & Navigation (`frontend/src/`)

1. **Navigation (`Sidebar` / `App.tsx`):**
   - Add **Email AI Inbox** (`/gmail-agent`) under Shipments/Operations in the sidebar with a live badge showing count of `PENDING_REVIEW + NEEDS_MASTER_DATA` proposals.
   - Mount `<GmailAgentBridge />` in root layout so PDF/Excel prep runs automatically when background sync or Sync Now finds new emails.
2. **Gmail Agent Page (`frontend/src/pages/GmailAgentPage.tsx`):**
   - **Header Bar:** Connection status pill (`Connected: imports@gmail.com` / `Not Connected`), **Sync Now** button, last synced timestamp, and **Settings** drawer/modal button.
   - **Settings Drawer:**
     - Checkbox: *"Reuse Google Drive OAuth Client ID & Secret"* (or enter Gmail-specific Client ID & Secret).
     - **Connect Gmail (OAuth)** / **Disconnect** / **Test Connection** buttons.
     - **Allowed Sender Emails** tag/chip input (e.g., user's main email ID `you@company.com`, optional extra forwarders).
     - **Background Polling Interval** (`5`, `15`, `30`, `60` mins, or `Manual Only`) & **Lookback Days** (default `7`).
   - **Split Review Queue (Verify & Approve):**
     - **Left Pane:** Filter tabs (`Needs Action` = `PENDING_REVIEW` + `NEEDS_MASTER_DATA`, `Approved`, `Rejected / Ignored`), showing subject, forwarded sender, received time, doc category badge, and action badge (`New Shipment`, `Update #BL`, `Missing Masters`).
     - **Right Pane (Review & Edit):**
       - **Missing Master Alert Banner** (when `NEEDS_MASTER_DATA`): Lists exact unmatched Supplier / Part Numbers for that Invoice No + **Recheck Masters** button + quick navigation links to `/suppliers` and `/items`.
       - **Match & Diff Card** (when `UPDATE_SHIPMENT`): Shows matched Shipment (`Invoice#`, `BL#`, `Supplier`) + field-by-field checkboxes (`Old Value -> New Value`).
       - **Editable Shipment & BL Form:** Supplier (dropdown if ambiguous, locked/verified when matched), Mode, Type, Incoterm, Invoice#, Date, Currency, Value, BL/AWB#, BL Date, Vessel, ETD/ETA/Revised ETA, Forwarder, CHA, Gross Weight, Status, and Containers list (`Container No` + `Size`).
       - **Editable Invoice Line Items Table:** Part Number (matched Item Master badge), Description, Unit, Qty, Unit Price, Line Total, and **Master HSN** column (clearly labeled *"From Item Master — Invoice HSN ignored"*).
       - **Original Email & Attachments Drawer/Tabs:** Shows `Forwarded From`, `Subject`, email body text, and attachment preview (renders PDF/image/Excel preview on demand).
       - **Footer Actions:** **Ignore**, **Reject**, **Recheck Masters**, and **Verify & Approve**.

---

## 6. Verification & Testing Plan

1. **Go Backend Tests (`go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./...`):**
   - `migrations_audit_test.go`: verify version `28`, `179` tables, `1` view (`report_view`).
   - `backend/services/gmail_agent/service_test.go`:
     - Mock Google OAuth token exchange & refresh + Gmail REST API (`messages.list`, `messages.get`, `attachments.get`) via `httptest.Server`.
     - Verify forwarded email header parsing (`From` vs `forwarded_from`).
     - Verify `allowedSenders` filtering and `gmail_message_id` deduplication.
     - Verify `matchExistingShipment` (by BL#, Invoice#, Container#) and diff computation.
     - Verify `ValidateProposalMasters` alerts on missing Supplier and missing Part Numbers for an Invoice No, and passes after Masters are created + `RecheckMasters` is called.
     - Verify **HSN invariant**: even if mocked AI/input contains an HSN, `ApproveProposal` writes strictly `item_master.hsn_code` (and duty/SWS/IGST%) into `invoice_line_items`.
     - Verify `ApproveProposal` transaction atomicity and frozen-shipment protection.
   - `backend/services/ai/service_test.go`: test `ExtractLogisticsEmail` JSON parsing & redaction preservation for BL/AWB/Invoice numbers.
2. **Frontend Tests (`cd frontend && npm run type-check && npm test && npm run build`):**
   - Vitest unit tests for `GmailAgentPage` (missing master alert + Recheck flow, diff selection, Verify & Approve submission, HSN badge rendering) and `GmailAgentBridge` (Excel + PDF prep routing).
3. **Wails Binding Regeneration:**
   - Ensure `GmailAgent` service is registered in `main.go` and `bootstrap.go` and Wails TypeScript bindings match the Go method signatures.
