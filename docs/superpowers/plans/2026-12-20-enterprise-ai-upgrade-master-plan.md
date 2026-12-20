# Enterprise AI Upgrade — Master Technical Plan (v2)

**Date:** 2026-12-20  
**Status:** Approved & Locked (incorporates Claude Code architectural review)  
**Target Stack:** Go `1.26` + Wails v3 (`v3.1.0`) + SQLCipher (`go-sqlcipher/v4`) + React `19` / TypeScript / Vite / Recharts  
**Baseline:** `v2.18.1`, latest existing migration `0035_expense_conditions_and_provider_gst.sql`

---

## Release Order & Immutable Migration Map

`backend/database/migrations/runner.go` verifies the SHA-256 checksum of every applied migration (`line 163`), so each shippable phase gets its own immutable migration file in strict release order:

| Phase | Pillar / Scope | Migration File |
|---|---|---|
| **Phase 0a** | Shared AI Core: usage telemetry ledger, task-based model routing, prompt-injection sanitizer, local/Ollama provider, isolated Copilot budget counter | `0036_ai_usage_ledger.sql` |
| **Phase 1** | **Pillar 5**: AI Tally Prime & GST/TDS Accounting Autopilot (Check 2 extensions, Check 6 Compliance Firewall, Auto-Mapper, Incident Doctor) | `0037_tally_ai_autopilot.sql` |
| **Phase 0b + Phase 2** | **Pillar 1**: "Ask Import Manager" Live ERP AI Copilot (multi-turn tool calling, SSE streaming, single-model-per-run pinning, JSON-loop fallback, 12 read-only tools, `CopilotDrawer`) | `0038_ai_copilot_chat.sql` |
| **Phase 3** | **Pillar 3**: Gmail AI Agent 2.0 + Self-Learning Vendor Memory (multi-proposal table rebuild, 5 new pipelines, hardened learning thresholds) | `0039_gmail_agent_v2_and_vendor_memory.sql` |

---

## Mandatory Repo Invariants (Apply to All Phases)

1. **Multi-Company DB Rebinding (`SetDB`)**: Every new stateful Go service implements `SetDB(db *sql.DB)` (or `SetDB(db *sql.DB, companyID string)`) and is wired into `Runtime.RebindServices` / `Runtime.SwitchDatabase` in `backend/app/bootstrap/bootstrap.go`.
2. **Restore & Read-Only Guards**:
   - All mutating backend methods check `restoreCtrl.IsRestoring()` and return `connection.ErrRestoreInProgress`.
   - New Wails-bound services are registered in `main.go` *before* `roGuard.RegisterServices(services, rt.Logger)`.
   - Use the `ControlService` facade pattern (matching `backend/services/tally/control_service.go`) so internal lifecycle methods (`SetDB`, `SetEventEmitter`, `BeginDBSwitch`) are never exposed to frontend bindings.
3. **RBAC Enforcement**: Enforce canonical permissions from `backend/services/security/rbac.go` (`PermDataRead`, `PermDataWrite`, `PermTallyPush`, `PermAuditView`, `PermAdminSystemTools`) inside Go — never rely solely on frontend gating.
4. **Deterministic Financial Math**: All INR/paise/duty/tax arithmetic remains in Go (`pkg/finance/*`, `expenses/tax_resolver.go`, `boe_entry/calculator.go`). The LLM orchestrates tools, extracts fields, classifies, and explains — it never computes authoritative financial totals or runs raw SQL.
5. **Audit & Privacy**: All AI write/approval actions log to `audit.RecordUserActivity(...)`; PII redaction (`RedactSensitiveText` / `RedactLogisticsPII`) remains enabled by default; migrations respect `migrations_audit_test.go` and `0013` FK delete-protection triggers.
6. **Migration Immutability**: Never modify an already-applied migration (`0001`–`0035`).

---

## Phase 0a: Shared AI Platform Core (`0036_ai_usage_ledger.sql`)

### Database Schema
- `ai_usage_ledger` (`id`, `user_id`, `feature_tag`, `provider`, `model`, `prompt_tokens`, `completion_tokens`, `latency_ms`, `status CHECK ('SUCCESS','ERROR','CANCELLED')`, `error_summary`, `created_at`)
- Indexes: `idx_ai_usage_created (created_at DESC, feature_tag)`, `idx_ai_usage_provider_day (provider, created_at DESC)`

### Backend (`backend/services/ai/`, `backend/crypto/keystore.go`, `backend/models/ai.go`)
- **Local / Air-Gapped Provider (`ProviderLocal = "local"`)**: OpenAI-compatible endpoint (Ollama / LM Studio / vLLM, default `http://localhost:11434/v1`), optional bearer token (`crypto.LocalAIAPIKeyAccount`), URL validation requiring `http://` or `https://` with non-empty host.
- **Task-Based Model Routing**: Optional per-task overrides in `persistedAIConfig.TaskRoutes` (`tally_audit`, `classification`, `extraction`, `copilot`). Precedence: explicit override → task route → global provider/primary model.
- **Prompt Injection Sanitizer (`sanitizer.go`)**: `WrapUntrustedData(tag, content, maxChars)` escapes closing tag breakouts, truncates cleanly on UTF-8 rune boundaries, and wraps untrusted external input (email bodies, PDF text, Tally XML, vendor rules) in `<TAG>...</TAG>` with `UntrustedDataGuardrailInstruction()`.
- **Token Telemetry & Model Capabilities (`client.go`, `usage.go`)**:
  - Extract `prompt_tokens`/`completion_tokens` (OpenAI/OpenRouter/DeepSeek/Local), `usageMetadata.promptTokenCount`/`candidatesTokenCount` (Gemini), and `usage.input_tokens`/`output_tokens` (Anthropic).
  - Best-effort `recordUsageLedger(...)` on every completion call (success & error).
  - `GetUsageSummary(days)` (`PermDataRead`) aggregating totals and per-feature stats.
  - Parse OpenRouter `/models` `supported_parameters` into `AIFreeModelOption.SupportsTools`; populate static flags for presets and live provider catalogs.
- **Quota Isolation**: Dedicated `CopilotDailyTurnLimit` (default `50`, clamped `1..1000`) stored under `app_settings` key `ai_copilot_usage`, independent from background extraction `DailyCallLimit`.
- **Internal Task Helper**: `CompleteTextForTask(ctx, actorUserID, featureTag, taskTag, systemPrompt, userPrompt, maxTokens)` for downstream services (`tally`, etc.).

### Frontend
- Add `'local'` provider metadata, URL input, and optional bearer token field to `ai-providers.ts` and `OpenRouterAISettingsCard.tsx`.
- Add collapsible Task-Based Model Routing & Copilot Budget controls.
- Display 30-day AI Usage Telemetry summary strip (guarded for partial test mocks) and `Tools` badge on tool-capable models.

---

## Phase 1 (Pillar 5): AI Tally Prime & GST/TDS Accounting Autopilot (`0037_tally_ai_autopilot.sql`)

### Database Schema
- `ALTER TABLE tally_settings ADD COLUMN ai_firewall_strict_block INTEGER NOT NULL DEFAULT 0 CHECK (ai_firewall_strict_block IN (0, 1));`
- `tally_ai_mapping_suggestions` (`id`, `mapping_kind`, `source_entity_id`, `shipment_mode`, `suggested_ledger`, `suggested_tds_ledger`, `suggested_line_ref_source`, `suggested_narration_label`, `confidence`, `rationale`, `status`, `model_used`, `reviewed_by`, `reviewed_at`, `created_at`)
- `tally_ai_audit_runs` (`id`, `target_kind`, `target_id`, `entry_kind`, `cache_key`, `source_hash`, `rule_set_version`, `risk_level`, `summary`, `model_used`, `created_by`, `created_at`)
  - Cache key: `sha256(source_hash | rule_set_version | provider | model)` so changing model or rule-set version invalidates stale audits.
- `tally_ai_audit_findings` (`id`, `audit_run_id`, `rule_code`, `severity`, `source_engine CHECK ('DETERMINISTIC','AI')`, `title`, `detail`, `recommended_fix`, `acknowledged_by`, `acknowledged_at`, `acknowledge_reason`)

### Backend (`backend/services/tally/` + `ControlService`)
Existing Checks 1–5 (including Check 3 `CheckLoadedCompanyGUID` and Check 5 live duplicate check) remain untouched as hard blockers.

1. **Extend Existing Check 2 (Zero-LLM Deterministic Improvements)**:
   - Fold `BOE_IGST_DRIFT` (BOE `igst_amount` vs Tally BOE voucher preview IGST line) into **Check 2** as a **hard blocker**.
   - Extend the existing Check 2 GST state-code sanity warning (`expense_safety.go:282`) to reuse `expenses.ResolveSupplyType(...)` (covering `gst_treatment` + normalized state names) instead of duplicating a second GST check.
2. **New Check 6 (`ai_compliance_firewall`)**:
   - **Deterministic Layer (`source_engine = 'DETERMINISTIC'`)**: `FUZZY_DUP_INVOICE` (normalized invoice no + vendor + ±2% amount + ±15 days), `TDS_HISTORY_DRIFT` (vs vendor's last 10 posted `tally_expense_logs`), `ROUND_OFF_ANOMALY` (> ₹5 or unbalanced).
   - **AI Semantic Layer (`source_engine = 'AI'`)**: `PURE_AGENT_SPLIT` (pass-through statutory/port charges mixed into taxable CHA bills), `RCM_MISSING` (GTA/overseas freight at 0% GST without `RCM`/`OVERSEAS`), `NARRATION_AND_REF_SANITY`.
   - **Gating Policy (by `source_engine` + `severity`)**:
     - Deterministic hard findings always block (in Check 2 or Check 6).
     - AI findings show warnings requiring an acknowledge reason by default; when `tally_settings.ai_firewall_strict_block = 1`, unacknowledged `HIGH_RISK` AI findings block live push.
     - If LLM is disabled/unavailable/rate-limited, record an `INFO` finding (`AI_LAYER_SKIPPED`) and **never block push**.
3. **AI Auto-Mapping Engine (`ai_mapping.go`)**:
   - Deterministic exact/normalized match against `tally_ledger_cache` first, then AI semantic matching for unmapped `suppliers`, `service_providers`, `goods_category`, `(expense_types, shipment_mode)`.
   - Every suggested ledger and TDS ledger is validated verbatim against `tally_ledger_cache`.
   - Operator-reviewed transactional apply into mapping tables + audit log.
4. **Tally Rejection & Incident Doctor (`ai_doctor.go`)**:
   - Deterministically parses `<LINEERROR>`, `<ERRORS>`, `<ALTERED>` from `tally_voucher_logs` / `tally_expense_logs`, then generates concise root-cause guidance + 1-click remediation action (`SYNC_MASTERS`, `OPEN_MAPPING`, `CHECK_LOCK_DATE`, `VERIFY_IN_TALLY`, `RESET_PUSH_LOCK`).

### Frontend
- `TallyMappingPage.tsx`: "AI Auto-Map Unmapped" button + review table + "Accept ≥90% Confidence" bulk apply.
- `TallyPushPage.tsx` & `TallyExpensesPage.tsx`: Check 6 Firewall card in Safety Check drawer (Acknowledge Reason modal), `ai_firewall_strict_block` toggle in Tally Settings, "Diagnose with AI" on `FAILED`/`INCIDENT`/`UNKNOWN` logs.

---

## Phase 0b + Phase 2 (Pillar 1): "Ask Import Manager" Live ERP AI Copilot (`0038_ai_copilot_chat.sql`)

### Database Schema
- `ai_conversations` (`id`, `user_id`, `title`, `pinned`, `created_at`, `updated_at`, `deleted_at`)
- `ai_messages` (`id`, `conversation_id`, `role CHECK ('user','assistant','tool')`, `content_markdown`, `tool_calls_json`, `blocks_json`, `model_used`, `prompt_tokens`, `completion_tokens`, `created_at`)

### Phase 0b Shared Additions (`backend/services/ai/`)
- `tool_calling.go`: Unified multi-turn tool-calling across OpenAI/OpenRouter/DeepSeek/Local (`tools`/`tool_calls`), Gemini (`functionDeclarations`/`functionCall`), and Anthropic (`tools`/`tool_use`).
- `streaming.go`: Provider SSE streaming parser forwarding incremental deltas via injected `eventEmitter`.
- **Single-Model-Per-Run Pinning**: Fallback model switching is allowed **only before the first tool call**; once tool execution starts, the model is pinned for the entire run to preserve tool-call IDs and message history integrity.
- **JSON-Loop Fallback Adapter** (for models with `SupportsTools == false`): Runs behind the exact same orchestrator (shared RBAC, tool registry, and caps) in reduced mode — **1 tool per round, strict JSON validation against registry, max 3 rounds**.
- **Quota**: Count 1 turn per Copilot user question against `CopilotDailyTurnLimit` (never consuming background `DailyCallLimit` per tool round).

### Backend (`backend/services/ai_copilot/` + `ControlService`)
- Bounded orchestrator: `maxToolRounds = 5` (native) / `3` (JSON fallback), `maxToolCallsPerTurn = 10`, `maxResultBytesPerTool = 16 KB`, `turnTimeout = 90s`, `CancelRun(runID)`.
- Wails events: `copilot:run_started`, `copilot:tool_start`, `copilot:tool_done`, `copilot:delta`, `copilot:blocks`, `copilot:completed`, `copilot:error`.
- **12 Strict Read-Only Parameterized Go Tools** (zero raw SQL, zero writes, RBAC checked per tool):
  1. `get_dashboard_overview`
  2. `search_shipments`
  3. `get_shipment_full_dossier`
  4. `analyze_part_landed_cost`
  5. `forecast_duty_and_cashflow`
  6. `query_expenses_and_cha_perf`
  7. `query_rodtep_scrips`
  8. `query_cepa_compliance`
  9. `query_supplier_price_trends`
  10. `query_po_and_advances`
  11. `query_tally_sync_status` (includes Check 6 Audit findings)
  12. `simulate_landed_cost_whatif`
- Structured `blocks_json`: `kpi_strip`, `table` (CSV export), `chart` (Recharts-ready), `entity_links`.

### Frontend
- `<CopilotDrawer />` mounted in `AppShell.tsx` (`Ctrl+K` / header trigger), DOMPurify markdown, collapsible tool traces, inline Recharts charts, deep-links, English/Tamil/Tanglish support, auto-reset on company switch.

---

## Phase 3 (Pillar 3): Gmail AI Agent 2.0 + Self-Learning Vendor Memory (`0039_gmail_agent_v2_and_vendor_memory.sql`)

### Database Schema
1. **Atomic Table Rebuild of `gmail_agent_proposals`** (`_new` / `RENAME TO`; `runner.go` handles `PRAGMA foreign_keys = OFF` outside tx and `PRAGMA foreign_key_check` afterwards; no external table holds a FK into `gmail_agent_proposals`):
   - Add `proposal_seq INTEGER NOT NULL DEFAULT 1` and `source_attachment_ids_json TEXT NOT NULL DEFAULT '[]'` (stable `proposal_seq` derived deterministically from attachment order/ID, **not** LLM output order).
   - Replace `UNIQUE(email_id)` with `UNIQUE(email_id, proposal_seq)`.
   - Expand `doc_category CHECK`: `PRE_ALERT`, `UPCOMING_SHIPMENT`, `COMMERCIAL_INVOICE`, `BL_DETAILS`, `BOE_COPY`, `CHA_EXPENSE_BILL`, `CUSTOMS_QUERY`, `BANK_REMITTANCE`, `COO_INSURANCE`, `MIXED`, `UNRELATED`.
   - Expand `proposal_action CHECK`: `CREATE_SHIPMENT`, `UPDATE_SHIPMENT`, `STAGE_BOE`, `STAGE_EXPENSE_BILL`, `DRAFT_CUSTOMS_REPLY`, `STAGE_PAYMENT`, `ATTACH_COMPLIANCE_DOC`, `NO_ACTION`.
   - Expand `approval_status CHECK`: add `'OBSOLETE'` alongside `PENDING_REVIEW`, `NEEDS_MASTER_DATA`, `APPROVED`, `REJECTED`, `IGNORED`.
   - Add `sub_payload_json`, `raw_extracted_json`, `applied_vendor_rules_json`, `approved_entity_type`, `approved_entity_id`.
2. **Vendor Memory Tables**:
   - `ai_vendor_profiles` (`id`, `entity_kind`, `entity_id`, `sender_domain`, `display_name`, `total_approvals`, `total_corrections`, `created_at`, `updated_at`, `UNIQUE(entity_kind, entity_id, sender_domain)`)
   - `ai_vendor_rules` (`id`, `vendor_profile_id`, `doc_category`, `rule_type`, `source_pattern`, `target_value`, `confidence`, `hit_count`, `is_active`, `created_by`, `created_at`, `updated_at`)
   - `ai_correction_events` (`id`, `vendor_profile_id`, `source_module`, `source_record_id`, `doc_category`, `field_path`, `ai_value`, `human_value`, `corrected_by`, `created_at`)

### Mandatory Multi-Proposal Refactor Checklist (`backend/services/gmail_agent/`)
1. **Attachment Wipe Safety (`approve.go:338, 591`)**: Never wipe `encrypted_payload` for all attachments of `email_id` while any sibling proposal is non-terminal (`PENDING_REVIEW` / `NEEDS_MASTER_DATA`). Clear an attachment's `encrypted_payload` only when every proposal referencing it (or every proposal for that `email_id`) is terminal (`APPROVED` / `REJECTED` / `IGNORED` / `OBSOLETE`).
2. **Safe Sibling Upsert (`matcher.go:926`)**: Replace `ON CONFLICT(email_id)` with `ON CONFLICT(email_id, proposal_seq) DO UPDATE ... WHERE approval_status <> 'APPROVED'`.
3. **All 12 `email_id = ?` Queries**: Refactor `SubmitPreparedEmail`, `ensureExistingProposalProcessed`, failure `NOT EXISTS` guard, and detail loaders to evaluate sibling proposal sets instead of `LIMIT 1`.
4. **Ignore Semantics**: Ignoring one proposal marks only that proposal `IGNORED`; derive email-level `processing_status` from the aggregate state of all sibling proposals.
5. **Leftover Sibling Cleanup**: When re-splitting returns fewer items than previously staged, mark unreferenced non-approved siblings as `OBSOLETE`.

### Two-Stage Email Router & 5 New Pipelines
- **Stage 1 (`triage.go`)**: Deterministic filename/text heuristics first + fast `classification` LLM fallback; splits multi-attachment emails into deterministic `proposal_seq` proposals pinned via `source_attachment_ids_json`.
- **Stage 2 Pipelines**:
  1. `STAGE_BOE` → deterministic `boe_entry/icegate_parser.go` first, `ExtractBOECalculation` fallback → approves into `boe_details` + attaches PDF to `boe_attachments` + pre-fills BOE calculation.
  2. `STAGE_EXPENSE_BILL` → `ParseExpenseDocument` + deterministic Go `EXPENSE_TYPE_ALIAS` resolver + `expenses.ResolveLineTaxRates` → approves into `expense_invoices` + `expenses` + `expense_attachments` (ready for Pillar 5 Tally Firewall).
  3. `DRAFT_CUSTOMS_REPLY` → queries `items.technical_write_up` + past cleared BOE precedents → drafts formal Customs Query reply letter.
  4. `STAGE_PAYMENT` → extracts SWIFT/TT remittance details → stages into `payment_po`.
  5. `ATTACH_COMPLIANCE_DOC` → extracts COO / Marine Insurance policy → attaches PDF and updates CEPA/Insurance metadata.

### Self-Learning Vendor Memory Rules (Hardened Thresholds)
- **`ai_correction_events`**: Always logged on every human correction (passive audit trail).
- **`EXPENSE_TYPE_ALIAS`**: Never injected into prompts. Applied deterministically in Go post-extraction and validated against active `expense_types`. Auto-promotes after **1 edit** if no conflicting alias exists; badged `Mapped via Vendor Alias`.
- **Structural Rules (`PART_COLUMN_HINT`, `CURRENCY_DEFAULT`, `INCOTERM_DEFAULT`, `FIELD_HINT`)**:
  - 1st edit → candidate (`confidence = 0.50`, NOT injected) + UI shows 1-click **"Save as Vendor Rule?"** chip (sets `confidence = 0.85`, active immediately).
  - 2nd consistent edit with zero contradiction → auto-promotes to `confidence = 0.75` (active).
  - Active injection threshold: `confidence >= 0.70` and `is_active = 1`.
- **`CUSTOM_INSTRUCTION`**: Manual only — never auto-learned.
- **Prompt Safety**: Every injected rule is wrapped in `<UNTRUSTED_VENDOR_RULE>...</UNTRUSTED_VENDOR_RULE>` and capped at `240 chars` (max 8 rules per call).
