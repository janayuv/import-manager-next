# Gmail AI Agent Automation Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build an in-app Gmail AI Agent in Import Manager that connects to a dedicated Gmail account (`gmail.readonly`), fetches forwarded pre-alert/upcoming-shipment/invoice/BL emails on manual Sync Now and background polling, extracts structured data via OpenRouter AI + frontend PDF/`xlsx`/image preparation, matches existing shipments, enforces strict Master validation (never importing supplier HSN codes), and stages all creates/updates in a Verify & Approve queue.

**Architecture:** Go `backend/services/gmail_agent` handles OAuth2 loopback (`127.0.0.1:8765/callback`), per-company Credential Manager tokens, Gmail REST API polling, MIME parsing, AES-256-GCM attachment staging in SQLCipher, deterministic shipment matching, Master validation, and transactional Verify & Approve commits. The running Wails React WebView (`GmailAgentBridge`) prepares `.pdf` (via `pdfjs-dist`), `.xlsx` (via `exceljs`), and image attachments and submits extracted text/JPEGs back to Go for `ai.Service.ExtractLogisticsEmail` before surfacing proposals in `GmailAgentPage`.

**Tech Stack:** Go 1.26, Wails v3, SQLCipher (`go-sqlcipher/v4`), React 19, TypeScript, Vitest, `pdfjs-dist`, `exceljs`, OpenRouter API, Gmail REST API v1.

**Spec:** [2026-12-03-gmail-ai-agent-design.md](file:///d:/Import%20System/docs/superpowers/specs/2026-12-03-gmail-ai-agent-design.md)

## Global Constraints

- **No blind auto-approval:** Every shipment/invoice create or update requires explicit user verification and approval in the UI (`PENDING_REVIEW` -> `APPROVED`).
- **No auto-creation of Masters:** Missing Suppliers or Part Numbers trigger `NEEDS_MASTER_DATA` alerts naming the Invoice No and block approval until the operator creates them in Masters and runs **Recheck Masters**.
- **Strict HSN compliance:** Supplier HSN codes from commercial invoices are **never** extracted, stored, or written to `invoice_line_items`; HSN, BCD, SWS, and IGST rates always come strictly from `item_master` (`items` table).
- **1 email = 1 shipment/proposal:** Enforced via `UNIQUE(email_id)` on `gmail_agent_proposals`; complete pre-alerts only (`InvoiceNumber` and valid `InvoiceDate` required before `CREATE_SHIPMENT` approval).
- **Draft invoices by default:** Newly created invoices from Gmail proposals save with `status = 'Draft'` so freight/discount rounding never blocks Verify & Approve.
- **Supported attachments:** `.pdf` (digital + scanned), `.xlsx`, `.csv`, `.txt`, `.png`, `.jpg`, `.jpeg`, `.webp` (max 15 MB each); legacy binary `.xls` is marked `UNSUPPORTED`.
- **Read-only Gmail:** Strictly `https://www.googleapis.com/auth/gmail.readonly` + `userinfo.email`; never modify/delete/label emails in Gmail.
- **Migration audit invariant:** `backend/database/migrations/migrations_audit_test.go` must assert version `28`, `179` tables, and `1` view (`report_view`).
- **RBAC & Company isolation:** `operator`+ (`PermDataRead`/`PermDataWrite`) can view inbox, Sync Now, Recheck Masters, and Approve/Reject; `manager`+ (`PermBackupSettings`) govern OAuth connect/disconnect and sender/polling settings; Gmail OAuth tokens are scoped per `companyID` and rebound on `SetDB`.

## Review Focus

- **Forwarded email sender confusion:** Forwarded emails have the user's main email in Gmail `From:`, while the actual supplier/forwarder is inside `---------- Forwarded message ---------` or PDF headers — verified by `TestSyncAndParseForwardedEmail` (Task 3) and `TestExtractLogisticsEmail_ForwardedSender` (Task 4).
- **Redactor corrupting shipping numbers:** `RedactSensitiveText` masks 10+ digit sequences (`[REDACTED_NUMBER]`), which would destroy 11-digit AWB/BL or long invoice numbers — verified by `TestExtractLogisticsEmail_PreservesShippingRefsWithRedaction` (Task 4).
- **Supplier HSN leaking into invoice lines:** Even if AI or modified client JSON passes an `hsnCode` field, `ApproveProposal` must ignore it and use `item_master.hsn_code` — verified by `TestApproveProposal_IgnoresInvoiceHSNAndUsesItemMaster` (Task 6).
- **Frozen shipment / reconciled BOE overwrite:** Follow-up emails matching a frozen shipment or reconciled BOE must warn and block approval overwrite — verified by `TestMatchShipment_FlagsFrozenOrReconciledBOE` (Task 5) and `TestApproveProposal_RejectsFrozenShipment` (Task 6).
- **Missing Masters blocking & recovery:** Unmatched Supplier or Part Number must list the exact missing items for that Invoice No, block approval, and unlock immediately when `RecheckMasters` runs after Master creation — verified by `TestValidateMasters_MissingSupplierAndPartsAndRecheck` (Task 5).

---

## File Structure

### Backend (`backend/`)
- Create `backend/database/migrations/sql/0028_gmail_ai_agent.sql` — 3 tables (`gmail_agent_emails`, `gmail_agent_attachments`, `gmail_agent_proposals`) + indexes.
- Modify `backend/database/migrations/migrations_audit_test.go` — update expected version (`28`) and table count (`179`).
- Modify `backend/crypto/keystore.go` — add `GmailOAuthClientAccountPrefix` and `GmailOAuthTokensAccountPrefix`.
- Modify `backend/crypto/aesgcm.go` — add `EncryptBytesAESGCM(plaintext, keyMaterial []byte)` and `DecryptBytesAESGCM(blob, keyMaterial []byte)`.
- Create `backend/models/gmail_agent.go` — config, status, email/attachment prep DTOs, extracted logistics payload, diff, missing-masters alert, and approval input structs.
- Modify `backend/models/ai.go` — add `AIExtractedLogisticsInput`, `AIExtractedLogisticsResult`, `AIExtractedLogisticsLine` (without `HSNCode`).
- Modify `backend/services/ai/redactor.go` — add `RedactLogisticsPII(input string) string` (masks GSTIN/PAN/IEC/emails/explicit phone labels without stripping BL/AWB/Invoice/Part numbers).
- Modify `backend/services/ai/service.go` — add `ExtractLogisticsEmail(ctx context.Context, in models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error)`.
- Create `backend/services/gmail_agent/service.go` — `Service` struct, `SetDB`, `SetCompanyID`, `SetEventEmitter`, config load/save, permission checks.
- Create `backend/services/gmail_agent/oauth.go` — loopback OAuth (`127.0.0.1:8765/callback`), per-company token load/save/refresh, Drive OAuth client fallback.
- Create `backend/services/gmail_agent/sync.go` — Gmail REST client, `SyncNow`, `RunScheduledSync`, MIME tree parser, `forwarded_from` parser, encrypted attachment staging, `ListPendingAttachmentPreps`, `GetAttachmentPayload`.
- Create `backend/services/gmail_agent/matcher.go` — `SubmitPreparedEmail`, `matchExistingShipment`, diff builder, frozen/BOE guard, `ValidateProposalMasters`, `RecheckMasters`.
- Create `backend/services/gmail_agent/approve.go` — `ListProposals`, `GetProposalDetail`, `ApproveProposal` (transactional `shipments`, `shipment_containers`, `invoices` Draft, `invoice_line_items` from `item_master`), `RejectProposal`, `IgnoreProposal`.
- Create `backend/services/gmail_agent/service_test.go` — unit/integration tests with mocked Gmail HTTP server, mocked AI extractor, and SQLCipher DB.
- Modify `backend/services/ai/service_test.go` — unit tests for `ExtractLogisticsEmail` & `RedactLogisticsPII`.
- Modify `backend/scheduler/scheduler.go` — add `GmailSyncRunner` interface and `SetGmailRunner`.
- Modify `backend/app/bootstrap/bootstrap.go` & `main.go` — initialize `rt.GmailAgent`, wire `SetDB` + company ID on company switch, attach to scheduler, bind Wails service & application event emitter.

### Frontend (`frontend/src/`)
- Regenerate `frontend/bindings/...` via `wails3 generate bindings -clean=true -ts ./...`.
- Create `frontend/src/services/gmail-agent-service.ts` — typed wrapper around Wails `GmailAgent` bindings.
- Create `frontend/src/components/gmail/GmailAgentBridge.tsx` — background listener for `gmail:prep_needed` preparing PDF (`pdfjs-dist`), `.xlsx` (`exceljs`), and images (`compressImageFileToDataUrl`).
- Create `frontend/src/pages/GmailAgentPage.tsx` — Header, Settings drawer, Split Review Queue, Missing Master Alert banner + Recheck, Diff checkboxes, Editable Shipment/BL/Containers + Invoice Line Items (with Item Master HSN badge), Email/Attachment preview, Verify & Approve / Reject / Ignore.
- Create `frontend/src/pages/GmailAgent.test.tsx` — Vitest tests for `GmailAgentBridge` and `GmailAgentPage`.
- Modify `frontend/src/components/layout/AppShell.tsx` & `frontend/src/App.tsx` — mount `<GmailAgentBridge />`, add `/gmail-agent` route (`data.read`), and add **Email AI Inbox** sidebar link with live pending count badge.

---

### Task 1: Database Migration (`0028_gmail_ai_agent.sql`) & Models

**Files:**
- Create: `backend/database/migrations/sql/0028_gmail_ai_agent.sql`
- Create: `backend/models/gmail_agent.go`
- Modify: `backend/database/migrations/migrations_audit_test.go:25-60`

**Interfaces:**
- Produces SQLite tables: `gmail_agent_emails`, `gmail_agent_attachments`, `gmail_agent_proposals` (`UNIQUE(email_id)`).
- Produces Go models in `package models`: `GmailAgentConfig`, `SaveGmailAgentConfigInput`, `GmailOAuthClientInput`, `GmailOAuthStatus`, `GmailSyncResult`, `GmailPendingAttachment`, `GmailAttachmentPayload`, `GmailPreparedAttachmentInput`, `GmailExtractedPayload`, `GmailDiffField`, `GmailProposalDiff`, `GmailMissingMastersAlert`, `GmailMissingPartInfo`, `GmailProposalSummary`, `GmailProposalDetail`, `ApproveGmailProposalInput`, `GmailSyncCounts`.

- [ ] **Step 1: Write the failing test in `backend/database/migrations/migrations_audit_test.go`**

Update the assertions in `TestReconciledAuthoritativeTableInventory` to expect `res.CurrentVersion == 28`, `len(tables) == 179`, `len(views) == 1`, plus a new test `TestMigration0028_GmailAgentSchema` verifying `gmail_agent_emails`, `gmail_agent_attachments`, `gmail_agent_proposals`, and `UNIQUE(email_id)` enforcement.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/database/migrations -run "TestReconciledAuthoritativeTableInventory|TestMigration0028_GmailAgentSchema"`
Expected: FAIL (`expected 28 applied migrations, got 27`).

- [ ] **Step 3: Create `backend/database/migrations/sql/0028_gmail_ai_agent.sql` and `backend/models/gmail_agent.go`**

Define the 3 tables and 4 indexes per Spec Section 5.1 (enforcing `email_id TEXT NOT NULL UNIQUE REFERENCES gmail_agent_emails(id) ON DELETE CASCADE` on `gmail_agent_proposals`), and define all JSON-tagged structs in `backend/models/gmail_agent.go`.

- [ ] **Step 4: Run migration tests to verify they pass**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/database/migrations/...`
Expected: PASS (`28` migrations, `179` tables, `1` view).

- [ ] **Step 5: Commit**

```bash
git add backend/database/migrations/sql/0028_gmail_ai_agent.sql backend/database/migrations/migrations_audit_test.go backend/models/gmail_agent.go
git commit -m "feat(gmail-agent): add 0028 migration schema and Go models"
```

---

### Task 2: Credential Store Keys, Byte Encryption Helper & Per-Company Gmail OAuth Service

**Files:**
- Modify: `backend/crypto/keystore.go:15-24`
- Modify: `backend/crypto/aesgcm.go`
- Create: `backend/services/gmail_agent/service.go`
- Create: `backend/services/gmail_agent/oauth.go`
- Create: `backend/services/gmail_agent/service_test.go`

**Interfaces:**
- Produces in `crypto`: `GmailOAuthClientAccountPrefix`, `GmailOAuthTokensAccountPrefix`, `EncryptBytesAESGCM(plaintext, keyMaterial []byte) ([]byte, error)`, `DecryptBytesAESGCM(blob, keyMaterial []byte) ([]byte, error)`.
- Produces in `gmail_agent`:
  - `NewService(db *sql.DB, sec *security.Service, aud *audit.Service, secrets crypto.SecretStore, aiSvc AIExtractor, companyID string, dbKey string) *Service`
  - `SetDB(db *sql.DB, companyID string)`
  - `GetConfig() (models.GmailAgentConfig, error)`
  - `SaveConfig(in models.SaveGmailAgentConfigInput) (models.GmailAgentConfig, error)`
  - `SaveClientConfig(in models.GmailOAuthClientInput) error`
  - `GetOAuthStatus() (models.GmailOAuthStatus, error)`
  - `StartOAuthFlow() (string, error)`
  - `CompleteOAuthCode(code, state string) (models.GmailOAuthStatus, error)`
  - `TestConnection() (models.GmailOAuthStatus, error)`
  - `Disconnect() error`

- [ ] **Step 1: Write failing tests in `backend/crypto/crypto_test.go` and `backend/services/gmail_agent/service_test.go`**

Test `EncryptBytesAESGCM` / `DecryptBytesAESGCM` round-trip and tamper rejection; test `SaveClientConfig` (per-company isolation & Drive fallback), `StartOAuthFlow` + `CompleteOAuthCode` against a mock `httptest.Server` token/userinfo endpoint, automatic token refresh, and RBAC enforcement (`operator` denied `SaveConfig`/`StartOAuthFlow`, `manager` allowed).

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/crypto ./backend/services/gmail_agent`
Expected: FAIL (`undefined: EncryptBytesAESGCM` / package does not exist).

- [ ] **Step 3: Implement crypto helpers, `Service`, and `oauth.go`**

Mirror `google_drive/service.go` loopback OAuth (`http://127.0.0.1:8765/callback`, scopes `https://www.googleapis.com/auth/gmail.readonly https://www.googleapis.com/auth/userinfo.email`), storing tokens under `GmailOAuthTokensAccountPrefix + companyID`, and falling back to `crypto.GoogleDriveOAuthClientAccount` when `reuseDriveOAuthClient` is `true` and no company-specific Gmail OAuth client is saved.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/crypto ./backend/services/gmail_agent`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/crypto/keystore.go backend/crypto/aesgcm.go backend/crypto/crypto_test.go backend/services/gmail_agent/service.go backend/services/gmail_agent/oauth.go backend/services/gmail_agent/service_test.go
git commit -m "feat(gmail-agent): add per-company Gmail OAuth and AES-GCM staging helpers"
```

---

### Task 3: Gmail MIME Sync, Forwarded Header Parser & Scheduler Integration

**Files:**
- Create: `backend/services/gmail_agent/sync.go`
- Modify: `backend/services/gmail_agent/service_test.go`
- Modify: `backend/scheduler/scheduler.go`

**Interfaces:**
- Consumes: `oauth.go` `ensureValidAccessToken`, `crypto.EncryptBytesAESGCM` / `DecryptBytesAESGCM`.
- Produces in `gmail_agent`:
  - `SyncNow() (models.GmailSyncResult, error)` (RBAC: `PermDataWrite`)
  - `RunScheduledSync(ctx context.Context) error` (respects `pollingIntervalMinutes` & `RestoreControl`)
  - `ListPendingAttachmentPreps() ([]models.GmailPendingAttachment, error)` (`PermDataRead`)
  - `GetAttachmentPayload(attachmentID string) (models.GmailAttachmentPayload, error)` (`PermDataRead`)
- Produces in `scheduler`: `GmailSyncRunner` interface and `SetGmailRunner(r GmailSyncRunner)`.

- [ ] **Step 1: Write failing tests in `backend/services/gmail_agent/service_test.go`**

Add `TestSyncAndParseForwardedEmail` (mocks Gmail `messages.list`, `messages.get?format=full` with multipart body + PDF attachment + forwarded `---------- Forwarded message ---------` block, verifies `from_header`, `forwarded_from`, encrypted attachment bytes, `PENDING_PREP` status, `gmail_message_id` deduplication on second sync, `allowedSenders` query/filter, and `.xls` marked `UNSUPPORTED`) and `TestRunScheduledSync_RespectsInterval`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/gmail_agent -run "TestSync|TestRunScheduledSync"`
Expected: FAIL (`SyncNow` undefined).

- [ ] **Step 3: Implement `sync.go` and update `backend/scheduler/scheduler.go`**

Implement Gmail REST client (`messages.list`, `messages.get`, `messages.attachments.get`), recursive MIME decoder (base64url decode, HTML tag stripping, `parseForwardedFrom`), encrypted attachment staging (`.pdf`, `.xlsx`, `.csv`, `.txt`, `.png`/`.jpg`/`.jpeg`/`.webp` <= 15 MB; `.xls` -> `UNSUPPORTED`), immediate Go AI trigger when an email has zero `PENDING` attachments, and Wails event emission (`gmail:prep_needed`, `gmail:sync_updated`). Wire `GmailSyncRunner` into `scheduler.RunOnce()`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/gmail_agent ./backend/scheduler`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/services/gmail_agent/sync.go backend/services/gmail_agent/service_test.go backend/scheduler/scheduler.go
git commit -m "feat(gmail-agent): add Gmail MIME sync, forwarded parser, and scheduler polling"
```

---

### Task 4: Logistics Email AI Extractor & Targeted PII Redaction

**Files:**
- Modify: `backend/models/ai.go`
- Modify: `backend/services/ai/redactor.go`
- Modify: `backend/services/ai/service.go`
- Modify: `backend/services/ai/service_test.go`

**Interfaces:**
- Produces in `models`: `AIExtractedLogisticsInput`, `AIExtractedLogisticsResult`, `AIExtractedLogisticsLine` (fields: `PartNumber`, `Description`, `Unit`, `Quantity`, `UnitPrice` — intentionally NO `HSNCode` field), `AIExtractedContainer`.
- Produces in `ai`:
  - `RedactLogisticsPII(input string) string`
  - `ExtractLogisticsEmail(ctx context.Context, in models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error)`

- [ ] **Step 1: Write failing tests in `backend/services/ai/service_test.go`**

Add `TestRedactLogisticsPII_PreservesShippingRefs` (verifies GSTIN/PAN/IEC/emails/labeled phones are masked while 11-digit BL/AWB `17612345678`, container `MSCU1234567`, and invoice numbers remain intact), `TestExtractLogisticsEmail_ForwardedSender`, and `TestExtractLogisticsEmail_PreservesShippingRefsWithRedaction` (verifies mocked OpenRouter response parses `PRE_ALERT`/`MIXED`, containers, line items, and ignores any extra `hsnCode` key in raw AI JSON).

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/ai -run "TestRedactLogisticsPII|TestExtractLogisticsEmail"`
Expected: FAIL (`undefined`).

- [ ] **Step 3: Implement models, `RedactLogisticsPII`, and `ExtractLogisticsEmail`**

Add structs in `backend/models/ai.go`, `RedactLogisticsPII` in `redactor.go`, and `ExtractLogisticsEmail` in `service.go` using `executeMultimodalCompletion` with explicit prompt instructions for forwarded emails and omitting HSN extraction.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/ai`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/models/ai.go backend/services/ai/redactor.go backend/services/ai/service.go backend/services/ai/service_test.go
git commit -m "feat(ai): add ExtractLogisticsEmail multimodal parser with shipping-safe PII redaction"
```

---

### Task 5: Shipment Matcher, Diff Engine & Strict Master Validator

**Files:**
- Create: `backend/services/gmail_agent/matcher.go`
- Modify: `backend/services/gmail_agent/service_test.go`

**Interfaces:**
- Consumes: `ai.Service.ExtractLogisticsEmail`, `sync.go` staging records.
- Produces in `gmail_agent`:
  - `SubmitPreparedEmail(emailID string, prepared []models.GmailPreparedAttachmentInput, imageDataUrls []string) (models.GmailProposalDetail, error)` (`PermDataWrite`)
  - `RecheckMasters(proposalID string) (models.GmailProposalDetail, error)` (`PermDataWrite`)
  - Internal helpers: `matchExistingShipment`, `buildShipmentDiff`, `ValidateProposalMasters`.

- [ ] **Step 1: Write failing tests in `backend/services/gmail_agent/service_test.go`**

Add:
1. `TestMatchShipment_ByBLInvoiceContainerAndDiff`: verifies matching priority (`BL/AWB#` -> `Invoice#` -> `Container#`), scalar field diff (`RevisedETA`, `VesselName`, empty fields), new `ADD_CONTAINER`, and `ADD_INVOICE` vs `invoiceAlreadyExists`.
2. `TestMatchShipment_FlagsFrozenOrReconciledBOE`: verifies frozen shipment or reconciled BOE sets `blockedReason`.
3. `TestValidateMasters_MissingSupplierAndPartsAndRecheck`: verifies missing Supplier or unmatched Part Number sets `NEEDS_MASTER_DATA` with exact alert naming the Invoice No and missing items; after inserting the Supplier/Item into DB and calling `RecheckMasters`, status transitions to `PENDING_REVIEW` with `item_master` HSN & duty rates populated on preview lines.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/gmail_agent -run "TestMatchShipment|TestValidateMasters"`
Expected: FAIL (`undefined`).

- [ ] **Step 3: Implement `matcher.go`**

Implement `SubmitPreparedEmail`, deterministic matching, diff computation, frozen/BOE check, `ValidateProposalMasters`, and `RecheckMasters` (and emit `gmail:proposals_updated` event).

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/gmail_agent`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/services/gmail_agent/matcher.go backend/services/gmail_agent/service_test.go
git commit -m "feat(gmail-agent): add shipment matcher, diff builder, and strict master validation"
```

---

### Task 6: Transactional Verify & Approve Commit, Reject/Ignore & Wails Wiring

**Files:**
- Create: `backend/services/gmail_agent/approve.go`
- Modify: `backend/services/gmail_agent/service_test.go`
- Modify: `backend/app/bootstrap/bootstrap.go`
- Modify: `main.go`

**Interfaces:**
- Produces in `gmail_agent`:
  - `ListProposals(statusFilter string) ([]models.GmailProposalSummary, error)` (`PermDataRead`)
  - `GetProposalDetail(proposalID string) (models.GmailProposalDetail, error)` (`PermDataRead`)
  - `GetPendingCount() (models.GmailSyncCounts, error)` (`PermDataRead`)
  - `ApproveProposal(in models.ApproveGmailProposalInput) (models.GmailProposalDetail, error)` (`PermDataWrite`)
  - `RejectProposal(proposalID, reason string) (models.GmailProposalDetail, error)` (`PermDataWrite`)
  - `IgnoreProposal(proposalID string) (models.GmailProposalDetail, error)` (`PermDataWrite`)
- Modifies `bootstrap.Runtime`: adds `GmailAgent *gmail_agent.Service`, wires `SetDB` + company ID on company switch, registers `scheduler.SetGmailRunner`, and binds `rt.GmailAgent` in `main.go` + passes `app.Event` emitter.

- [ ] **Step 1: Write failing tests in `backend/services/gmail_agent/service_test.go`**

Add:
1. `TestApproveProposal_CreateShipmentAndDraftInvoice`: verifies transactional creation of `shipments`, `shipment_containers`, `invoices` (`status = 'Draft'`), `invoice_line_items`, `APPROVED` proposal status, cleared `encrypted_payload`, and audit entries.
2. `TestApproveProposal_IgnoresInvoiceHSNAndUsesItemMaster`: verifies `ApproveProposal` writes `item_master.hsn_code`, `bcd`, `sws`, `igst` strictly from `items`, ignoring any HSN in client/AI payload.
3. `TestApproveProposal_UpdateShipmentDiffAndContainers`: verifies selected diff fields update without clobbering existing containers.
4. `TestApproveProposal_RejectsFrozenShipment`: verifies frozen shipment returns an error and leaves DB unchanged.
5. `TestApproveProposal_RejectsMissingInvoiceDateOrNumberOnCreate`: verifies incomplete pre-alert cannot create shipment until InvoiceNumber + valid InvoiceDate are supplied.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/gmail_agent -run "TestApproveProposal"`
Expected: FAIL (`undefined`).

- [ ] **Step 3: Implement `approve.go` and wire `bootstrap.go` & `main.go`**

Implement `ListProposals`, `GetProposalDetail`, `GetPendingCount`, transactional `ApproveProposal` (using `transactions.WithTx`), `RejectProposal`, and `IgnoreProposal`. Register `rt.GmailAgent` in `bootstrap.go` and `main.go`, and regenerate Wails bindings:
Run: `wails3 generate bindings -clean=true -ts ./...`

- [ ] **Step 4: Run full Go backend test suite**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./...`
Expected: PASS across all packages.

- [ ] **Step 5: Commit**

```bash
git add backend/services/gmail_agent/approve.go backend/services/gmail_agent/service_test.go backend/app/bootstrap/bootstrap.go main.go frontend/bindings
git commit -m "feat(gmail-agent): implement Verify & Approve commit and Wails service bindings"
```

---

### Task 7: Frontend Service, Background Attachment Bridge & Navigation

**Files:**
- Create: `frontend/src/services/gmail-agent-service.ts`
- Create: `frontend/src/components/gmail/GmailAgentBridge.tsx`
- Modify: `frontend/src/components/layout/AppShell.tsx`
- Modify: `frontend/src/App.tsx`
- Create: `frontend/src/pages/GmailAgent.test.tsx`

**Interfaces:**
- Consumes generated Wails bindings in `frontend/bindings/github.com/janayuv/import-manager-next/backend/services/gmail_agent/service.js`.
- Produces `gmailAgentService` in `frontend/src/services/gmail-agent-service.ts` and `<GmailAgentBridge />` mounted inside `AppShell` (handling `gmail:prep_needed`, `pdfjs-dist` text + 4-page JPEG render, `exceljs` `.xlsx` sheet-to-TSV conversion, and image compression).

- [ ] **Step 1: Write failing Vitest test in `frontend/src/pages/GmailAgent.test.tsx`**

Mock `gmailAgentService`, `document-ai.ts`, and `exceljs` to verify `GmailAgentBridge` processes pending PDF and `.xlsx` attachments and submits `SubmitPreparedEmail` without throwing on unmount or duplicate events.

- [ ] **Step 2: Run Vitest to verify it fails**

Run: `cd frontend && npx vitest run src/pages/GmailAgent.test.tsx`
Expected: FAIL (`Cannot find module`).

- [ ] **Step 3: Implement `gmail-agent-service.ts`, `GmailAgentBridge.tsx`, and wire `AppShell.tsx` + `App.tsx`**

Mount `<GmailAgentBridge />` in `AppShell.tsx`, add **Email AI Inbox** (`/gmail-agent`) nav item under Shipments with live pending badge from `getPendingCount()` + `gmail:proposals_updated` listener, and add lazy route `/gmail-agent` guarded by `RequirePermission permission="data.read"` in `App.tsx`.

- [ ] **Step 4: Run Vitest & type-check to verify they pass**

Run: `cd frontend && npm run type-check && npx vitest run src/pages/GmailAgent.test.tsx`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add frontend/src/services/gmail-agent-service.ts frontend/src/components/gmail/GmailAgentBridge.tsx frontend/src/components/layout/AppShell.tsx frontend/src/App.tsx frontend/src/pages/GmailAgent.test.tsx
git commit -m "feat(gmail-agent): add frontend service wrapper, attachment prep bridge, and route"
```

---

### Task 8: Verify & Approve Split UI & Settings Drawer (`GmailAgentPage.tsx`)

**Files:**
- Create: `frontend/src/pages/GmailAgentPage.tsx`
- Modify: `frontend/src/pages/GmailAgent.test.tsx`

**Interfaces:**
- Consumes `gmailAgentService`, `useAuth()` (`hasPermission('backup.settings')`, `hasPermission('data.write')`), `master-service.ts` (`suppliers` dropdown for manual disambiguation if needed).
- Implements:
  - Header bar (`Connected: <email>`, **Sync Now**, last sync timestamp, **Settings** drawer button).
  - Settings drawer (Manager+ gated: Reuse Drive OAuth Client toggle or Client ID/Secret, Connect/Disconnect/Test Connection, Allowed Sender Emails chips, Polling Interval, Lookback Days).
  - Split Review Queue (`Needs Action` / `Approved` / `Rejected / Ignored`).
  - Missing Master Alert banner (shows exact missing Supplier / Part No(s) for Invoice No, disables Approve, **Recheck Masters** button, links to `/suppliers` and `/items`).
  - Match & Diff card (`Old -> New` field checkboxes on `UPDATE_SHIPMENT`), Editable Shipment/BL/Containers form, Editable Invoice Line Items table (**Master HSN** column labeled *"From Item Master — Invoice HSN ignored"*), Original Email & Attachment Preview drawer, **Approve & Save** (creates Draft invoice), **Reject**, and **Ignore**.

- [ ] **Step 1: Expand `frontend/src/pages/GmailAgent.test.tsx` with failing UI tests**

Test:
1. Missing Master Alert renders missing Supplier & Part Number for Invoice No, disables **Verify & Approve**, and enables it after **Recheck Masters** clears the alert.
2. Invoice line items table displays Item Master HSN with *"From Item Master — Invoice HSN ignored"* notice.
3. Update proposal renders diff checkboxes and submits selected fields + Draft invoice flag to `approveProposal`.
4. Settings drawer restricts OAuth/sender edits when user lacks `backup.settings`.

- [ ] **Step 2: Run Vitest to verify new tests fail**

Run: `cd frontend && npx vitest run src/pages/GmailAgent.test.tsx`
Expected: FAIL (`GmailAgentPage` not implemented).

- [ ] **Step 3: Implement `frontend/src/pages/GmailAgentPage.tsx`**

Build clean, accessible, responsive split-pane Verify & Approve workspace matching existing Shadcn/Tailwind UI conventions in `ShipmentsPage.tsx` and `SettingsPage.tsx`.

- [ ] **Step 4: Run full verification suite (Backend + Frontend + Build)**

Run:
```powershell
go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./...
cd frontend
npm run type-check
npm test
npm run build
```
Expected: All Go tests PASS, TypeScript type-check PASS, all Vitest suites PASS, Vite production build PASS.

- [ ] **Step 5: Commit**

```bash
git add frontend/src/pages/GmailAgentPage.tsx frontend/src/pages/GmailAgent.test.tsx
git commit -m "feat(gmail-agent): add Verify & Approve split UI and Gmail OAuth settings drawer"
```
