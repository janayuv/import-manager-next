# Email AI Provider Selection & Single-Shot Container Assignment Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Show the currently active AI provider in Application Settings and Email AI Inbox, allow Email AI Inbox to select its own AI provider/model override, and add single-shot bulk container assignment in Commercial Invoice Wizard, Invoices, and Email AI Inbox.

**Architecture:** Extend `models.AIExtractedLogisticsInput` and `ai.Service` with optional `providerOverride`/`modelOverride` (while preserving global enablement, redaction, and quota limits), persist `aiProvider`/`aiModel` on `GmailAgentConfig` (`app_settings`), regenerate Wails v3 TypeScript bindings, and add shared frontend provider metadata plus single-shot container assignment controls across the invoice/email UIs.

**Tech Stack:** Go 1.26, Wails v3, SQLCipher, React 19, TypeScript, Tailwind CSS, Radix UI, Vitest

**Spec:**
- `docs/superpowers/specs/2026-12-05-email-ai-provider-selection-design.md`
- `docs/superpowers/specs/2026-12-05-single-shot-container-assignment-design.md`

## Global Constraints

- No SQL schema migrations (store `aiProvider` and `aiModel` in existing `gmail_agent_config` JSON in `app_settings`).
- Never send OpenRouter `:free` fallback models to another provider when overriding provider.
- Isolate `ExtractLogisticsEmail` cache entries by effective provider and model (`cfg.Provider`, `cfg.PrimaryModel`).
- Regenerate `frontend/bindings` with `wails3 generate bindings -clean=true -ts ./...` after Go model/service changes.
- Preserve existing `GmailAgent.test.tsx` isolation when `@/services/ai-service` is unmocked.
- Run full Go (`go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./...`) and frontend (`npm run type-check`, `npm test`, `npm run build`) verification before bumping version to `v2.10.9`, committing, pushing to `master`, and tagging `v2.10.9`.

## Review Focus

- Overriding Email AI Inbox to a provider with no saved API key must fail clearly naming that provider (never silently fall back to the global provider's key).
- Overriding Email AI Inbox from OpenRouter to Gemini/Claude/OpenAI/DeepSeek without specifying a model must switch to that provider's default model and clear OpenRouter `:free` fallback models.
- Previewing an un-saved provider tab in `OpenRouterAISettingsCard` must continue displaying the actual saved `Active:` provider badge.
- Single-container auto-selection in `InvoiceWizardPage` must NOT overwrite existing line `containerId` values when editing a draft (including unknown container IDs).
- Bulk-assigning containers in `InvoicesPage` must preserve invoice precision, line order, and `Finalized` status when total still matches shipment value.

---

### Task 1: Backend AI Provider & Model Override (`models/ai.go`, `services/ai`)

**Files:**
- Modify: `backend/models/ai.go:211-222`
- Modify: `backend/services/ai/client.go:52-68`
- Modify: `backend/services/ai/service.go:512-528,1866-1900,2127-2140`
- Test: `backend/services/ai/service_test.go`

**Interfaces:**
- Produces: `models.AIExtractedLogisticsInput.ProviderOverride`, `models.AIExtractedLogisticsInput.ModelOverride`, `ai.NormalizeSupportedProvider(raw string) (string, bool)`

- [ ] **Step 1: Write failing Go test in `backend/services/ai/service_test.go`**
  - Add `TestExtractLogisticsEmail_ProviderOverrideAndIsolation` verifying:
    1. Global provider is `openrouter` with `:free` fallbacks and key saved; `google` has its own key saved and mock server.
    2. Calling `ExtractLogisticsEmail` with `ProviderOverride: "google"` hits the Google endpoint with `gemini-2.5-flash` (not `openrouter/free`), succeeds, and does NOT use OpenRouter's cache.
    3. Calling `ExtractLogisticsEmail` with `ProviderOverride: "anthropic"` when no Anthropic key is saved returns an error mentioning `Anthropic Claude API key is not configured`.
- [ ] **Step 2: Run Go test to verify failure**
  - `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/ai -run TestExtractLogisticsEmail_ProviderOverrideAndIsolation`
- [ ] **Step 3: Implement override support in `backend/models/ai.go`, `backend/services/ai/client.go`, and `backend/services/ai/service.go`**
  - Add `ProviderOverride string` and `ModelOverride string` to `AIExtractedLogisticsInput`.
  - Add exported `NormalizeSupportedProvider(raw string) (string, bool)` in `client.go` (returning `("", false)` for empty/global, `(canonical, true)` for valid providers).
  - Add `requireReadyWithOverride(allowWhenDisabled bool, providerOverride, modelOverride string) (persistedAIConfig, string, error)` in `service.go`.
  - Use `requireReadyWithOverride` inside `extractLogisticsEmailInternal` and record `"provider": cfg.Provider` in the `AI_EXTRACT_LOGISTICS_EMAIL` audit log.
- [ ] **Step 4: Run AI service tests**
  - `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/ai`

---

### Task 2: Backend Gmail Agent AI Provider & Model Persistence (`models/gmail_agent.go`, `services/gmail_agent`)

**Files:**
- Modify: `backend/models/gmail_agent.go:3-24`
- Modify: `backend/services/gmail_agent/service.go:203-270,302-346`
- Modify: `backend/services/gmail_agent/matcher.go:769-785`
- Test: `backend/services/gmail_agent/service_test.go`

**Interfaces:**
- Consumes: `ai.NormalizeSupportedProvider`
- Produces: `models.GmailAgentConfig.AIProvider`, `models.GmailAgentConfig.AIModel`, `models.SaveGmailAgentConfigInput.AIProvider`, `models.SaveGmailAgentConfigInput.AIModel`

- [ ] **Step 1: Write failing Go test in `backend/services/gmail_agent/service_test.go`**
  - Add `TestSaveAndGetConfig_AIProviderAndForwardsToExtractor` verifying `SaveConfig` normalizes/persists `AIProvider` and `AIModel` (and `""` resets to global default), and `SubmitPreparedEmail`/`extractAndStageProposal` passes `ProviderOverride` and `ModelOverride` to `AIExtractor`.
- [ ] **Step 2: Run Go test to verify failure**
  - `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/gmail_agent -run TestSaveAndGetConfig_AIProviderAndForwardsToExtractor`
- [ ] **Step 3: Implement `AIProvider` and `AIModel` in `backend/models/gmail_agent.go`, `backend/services/gmail_agent/service.go`, and `backend/services/gmail_agent/matcher.go`**
- [ ] **Step 4: Regenerate Wails v3 TypeScript bindings and run `gmail_agent` Go tests**
  - `wails3 generate bindings -clean=true -ts ./...`
  - `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/gmail_agent`

---

### Task 3: Shared AI Provider Metadata & Settings Card Active Indicator (`frontend/src`)

**Files:**
- Create: `frontend/src/lib/ai-providers.ts`
- Modify: `frontend/src/components/settings/OpenRouterAISettingsCard.tsx`
- Test: `frontend/src/components/settings/OpenRouterAISettingsCard.test.tsx`

- [ ] **Step 1: Write failing Vitest test in `OpenRouterAISettingsCard.test.tsx`**
  - Assert that `OpenRouterAISettingsCard` shows an `Active:` badge naming the saved provider & model, and continues showing that active provider badge + notice even after clicking `Claude (Anthropic)` without saving.
- [ ] **Step 2: Run test to verify failure**
  - `npm test -- src/components/settings/OpenRouterAISettingsCard.test.tsx`
- [ ] **Step 3: Extract `frontend/src/lib/ai-providers.ts` and update `OpenRouterAISettingsCard.tsx`**
  - Show `Active: <shortLabel> · <primaryModel>` badge in the header, `"Active"` tag on the active provider button, and a clear banner when inspecting another provider tab.
- [ ] **Step 4: Run Vitest to verify pass**

---

### Task 4: Email AI Inbox Provider Visibility & Selector (`frontend/src/pages/GmailAgentPage.tsx`)

**Files:**
- Modify: `frontend/src/pages/GmailAgentPage.tsx`
- Test: `frontend/src/pages/GmailAgent.test.tsx`

- [ ] **Step 1: Write failing Vitest tests in `GmailAgent.test.tsx`**
  - Verify Email AI Inbox header displays active/configured AI provider & model, allows switching provider in the header quick-select (persisting via `gmailAgentService.saveConfig`), allows setting `aiProvider` & `aiModel` in the Settings dialog, and displays `detail.summary.modelUsed` badge on the proposal card.
- [ ] **Step 2: Run test to verify failure**
  - `npm test -- src/pages/GmailAgent.test.tsx`
- [ ] **Step 3: Implement Email AI Inbox provider UI in `GmailAgentPage.tsx`**
  - Safe `aiService.getSettings()` load (`typeof aiService?.getSettings === 'function'`), header provider badge + compact `<Select>`, Settings dialog `AI Provider for Email AI Inbox` + optional `Model Override`, and proposal `Model: <modelUsed>` badge.
- [ ] **Step 4: Run Vitest to verify pass**

---

### Task 5: Single-Shot Container Assignment (`InvoiceWizardPage.tsx`, `InvoicesPage.tsx`, `GmailAgentPage.tsx`)

**Files:**
- Modify: `frontend/src/pages/InvoiceWizardPage.tsx`
- Modify: `frontend/src/pages/InvoicesPage.tsx`
- Modify: `frontend/src/pages/GmailAgentPage.tsx`
- Test: `frontend/src/pages/InvoiceContainerAssignment.test.tsx`, `frontend/src/pages/GmailAgent.test.tsx`

- [ ] **Step 1: Write failing Vitest tests**
  - In `InvoiceContainerAssignment.test.tsx`:
    1. When a shipment has 1 container, `Default Container` auto-selects it and clicking `Assign All` assigns all existing lines (including multi-line pasted or draft lines) to that container in one shot.
    2. When a shipment has multiple containers, selecting a container and clicking `Assign All` / `Assign Unassigned` assigns lines accordingly.
    3. In `InvoicesPage`, viewing a non-frozen invoice with multiple lines and clicking `Assign All Lines` saves all lines with the selected container in one `saveInvoice` call.
  - In `GmailAgent.test.tsx`:
    4. Clicking `Assign All Lines` in proposal Invoice Line Items sets `containerNumber` on every line.
- [ ] **Step 2: Run tests to verify failure**
- [ ] **Step 3: Implement single-shot container assignment across all 3 pages**
- [ ] **Step 4: Run Vitest to verify pass**

---

### Task 6: Full Verification, Version Bump (`v2.10.9`), Commit, Push & Tag Release

**Files:**
- Modify: `backend/app/config/config.go`
- Modify: `build/windows/nsis/project.nsi`
- Modify: `frontend/package.json`
- Modify: `frontend/package-lock.json`

- [ ] **Step 1: Run full verification suites**
  - `cd frontend && npm run type-check && npm test && npm run build`
  - `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./...`
- [ ] **Step 2: Bump version to `2.10.9` in the 4 release files**
- [ ] **Step 3: Stage, commit on `master`, push `master`, create annotated/lightweight tag `v2.10.9`, and push `v2.10.9` to `origin`**
