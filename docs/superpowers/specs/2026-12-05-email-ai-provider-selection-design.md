# Active AI Provider Visibility & Email AI Inbox Provider Selection — Design Specification

**Date:** 2026-12-05
**Status:** Ready for Approval
**Target System:** Import Manager Next Generation (Go 1.26 + Wails v3 + SQLCipher + React 19 / TypeScript)

---

## 1. Intent & Why

Import Manager supports five AI providers (OpenRouter, OpenAI/ChatGPT, Google Gemini, DeepSeek, and Anthropic Claude) with per-provider API keys stored in Windows Credential Manager. Today, two UX and configuration gaps exist:

1. **Unclear active provider in Application Settings:** Clicking a provider tab in `OpenRouterAISettingsCard` switches the form's title, API key input, and model presets to preview/edit that provider, without showing which provider is actually saved as active. Users see green key dots on multiple providers and cannot tell which provider is currently in use.
2. **No provider selection in Email AI Inbox:** `gmail_agent.Service` always delegates extraction to the single global provider in `ai_openrouter_config`, and `GmailAgentPage` neither displays the active AI provider/model nor lets operators choose a dedicated provider (e.g., Gemini or Claude for Vision/PDFs) for Email AI Inbox.

---

## 2. Goals, Non-Goals & Anti-Goals

### Goals
1. **Unambiguous Active Provider Display (Settings):** Show an `Active: <Provider> (<Model>)` badge in `OpenRouterAISettingsCard`, visually mark the currently saved active provider in the provider button group, and display a clear banner when previewing/editing an inactive provider tab.
2. **Dedicated Email AI Inbox Provider & Model Override:** Allow Email AI Inbox (`gmail_agent_config`) to either follow the global AI provider (`""` = Use Global Default) or pin a specific configured provider (`openrouter`, `openai`, `google`, `deepseek`, `anthropic`) and optional model override.
3. **Email AI Inbox Visibility & Quick Switching:** Show the effective AI provider & model in the Email AI Inbox header, provide a quick provider selector in the inbox (and full provider + model settings inside Gmail AI Agent Settings), and show `modelUsed` on each proposal's detail header.
4. **Uniform Guardrails & Sync Consistency:** Respect the chosen Email AI Inbox provider across manual **Sync Now**, frontend attachment prep (`SubmitPreparedEmail`), **Re-Analyze AI**, and background scheduled polling (`RunScheduledSync`), while continuing to enforce global `Enabled`, `RedactSensitiveData`, `DailyCallLimit`, and per-provider RPM limits.

### Non-Goals
- No SQL schema migrations (configuration persists in existing `app_settings` JSON key `gmail_agent_config`).
- No per-email persistent provider column in `gmail_agent_proposals` (existing `model_used` continues to record the actual model used).
- No separate API key storage or separate daily quota bucket for Email AI Inbox (reuses Windows Credential Manager keys and global daily call budget).

### Anti-Goals
- Sending OpenRouter `:free` fallback models to OpenAI/Gemini/DeepSeek/Anthropic when overriding provider without specifying fallback models.
- Returning stale cross-provider cached extraction results (`ExtractLogisticsEmail` cache key must include effective provider & model).
- Breaking isolated unit tests that don't mock `aiService` inside `GmailAgentPage` tests.

---

## 3. Constraints

1. **Wails v3 Bindings:** Adding fields to `models.AIExtractedLogisticsInput`, `models.GmailAgentConfig`, and `models.SaveGmailAgentConfigInput` requires regenerating `frontend/bindings` via `wails3 generate bindings`.
2. **Permissions:**
   - Reading `aiService.getSettings()` requires `data.read`.
   - Saving Gmail AI Agent config (`gmailAgentService.saveConfig`) requires `backup.settings` (`canManageSettings` in `GmailAgentPage`).
   - Saving global AI settings (`aiService.saveSettings`) requires `admin.system_tools | automation.system_agent | backup.settings`.
3. **Provider Selection Persistence:** Email AI Inbox provider/model preference is stored per-company inside `gmail_agent_config` (`app_settings`), matching existing Gmail Agent settings.

---

## 4. Approaches Considered

| Approach | Summary | Trade-offs | Decision |
|---|---|---|---|
| **Option 1: Dedicated Email AI Inbox Provider Override + Active Indicator** | Add optional `aiProvider` / `aiModel` to `GmailAgentConfig` and `providerOverride` / `modelOverride` to `AIExtractedLogisticsInput`; show active provider badges in both Settings and Email AI Inbox. | Touches Go models/services + bindings + React UI, but keeps Error Explainer / Expense Parser independent from Email AI Inbox and survives scheduled sync. | **Selected** |
| **Option 2: Global Switcher in Email AI Inbox** | Render `aiService.saveSettings` switcher inside `GmailAgentPage`. | Simpler (frontend-only), but switching provider in Email AI Inbox silently changes every other AI feature in the app. | Rejected |

---

## 5. Design Details

### 5.1 Backend (`backend/models`, `backend/services/ai`, `backend/services/gmail_agent`)
1. **`backend/models/ai.go`:**
   - Add `ProviderOverride string` (`json:"providerOverride,omitempty"`) and `ModelOverride string` (`json:"modelOverride,omitempty"`) to `AIExtractedLogisticsInput`.
2. **`backend/services/ai/service.go`:**
   - Add `requireReadyWithOverride(allowWhenDisabled bool, providerOverride, modelOverride string) (persistedAIConfig, string, error)`:
     - Load global `cfg` from `ai_openrouter_config` and enforce `cfg.Enabled` unless `allowWhenDisabled`.
     - If `strings.TrimSpace(providerOverride)` is non-empty (and not `"global"` / `"default"`):
       - Normalize `cfg.Provider = normalizeProvider(providerOverride)`.
       - If `strings.TrimSpace(modelOverride)` is non-empty: set `cfg.PrimaryModel = trimmed` and clear `cfg.FallbackModels = nil`.
       - Else if `cfg.Provider != savedProvider`: set `cfg.PrimaryModel = providerDefaultModel(cfg.Provider)` and clear `cfg.FallbackModels = nil` (prevents OpenRouter `:free` fallbacks from leaking to another provider).
     - Else if `strings.TrimSpace(modelOverride)` is non-empty:
       - Set `cfg.PrimaryModel = trimmed` and clear `cfg.FallbackModels = nil`.
     - Resolve API key via `s.resolveAPIKeyForProvider(cfg.Provider)` and return clear error naming the provider if missing.
   - Update `extractLogisticsEmailInternal` to use `s.requireReadyWithOverride(false, in.ProviderOverride, in.ModelOverride)` and include `"provider": cfg.Provider` in the `AI_EXTRACT_LOGISTICS_EMAIL` audit log. (Cache key already hashes `cfg.Provider` and `cfg.PrimaryModel`.)
   - Export `NormalizeProvider(raw string) string` or validate in `gmail_agent` using canonical provider IDs (`""`, `openrouter`, `openai`, `google`, `deepseek`, `anthropic`).
3. **`backend/models/gmail_agent.go` & `backend/services/gmail_agent/service.go`:**
   - Add `AIProvider string` (`json:"aiProvider,omitempty"`) and `AIModel string` (`json:"aiModel,omitempty"`) to `GmailAgentConfig` and `SaveGmailAgentConfigInput`.
   - Normalize `AIProvider` (`""` = global default, otherwise valid provider ID) and trim `AIModel` in `loadConfigFromDB` and `SaveConfig`.
4. **`backend/services/gmail_agent/matcher.go`:**
   - In `extractAndStageProposal`, load `cfg, _ := s.loadConfigUnlocked()` and populate `ProviderOverride: cfg.AIProvider` and `ModelOverride: cfg.AIModel` on `models.AIExtractedLogisticsInput`. This covers `SyncNow`, `RunScheduledSync`, `ProcessPendingAIEmails`, `SubmitPreparedEmail`, and `ReAnalyzeProposal` / `ReAnalyzeProposalWithInstruction`.

### 5.2 Shared Frontend Provider Metadata & Settings Card (`frontend/src`)
1. **Shared provider metadata (`frontend/src/lib/ai-providers.ts`):**
   - Extract `AIProviderId`, `PROVIDER_META`, `PROVIDER_ORDER`, and `normalizeProviderId` from `OpenRouterAISettingsCard.tsx` so both `OpenRouterAISettingsCard` and `GmailAgentPage` share one source of truth (no duplicated provider lists or preset models).
2. **`OpenRouterAISettingsCard.tsx`:**
   - Add an **Active Provider** badge in the card header (`Active: <shortLabel> · <primaryModel>`).
   - Visually distinguish the saved active provider button in the `AI Provider` radiogroup (e.g., small `"Active"` tag/indicator) from the currently inspected tab (`provider`), and show an inline notice when viewing a different provider than the currently saved active one.
3. **`GmailAgentPage.tsx`:**
   - Load `aiService.getSettings()` safely alongside `loadHeaderAndCounts()`.
   - **Header Bar:** Show the effective AI Provider & Model for Email AI Inbox (e.g. `AI: Google Gemini · gemini-2.5-flash` or `AI: OpenRouter (Global) · openrouter/free`) with key/enabled readiness status, plus a compact **Email AI Provider** `<Select>` right in the header toolbar (enabled when `canManageSettings`, updating `aiProvider` immediately via `gmailAgentService.saveConfig`, resetting `aiModel` to `""` when switching providers so the new provider's default/saved model applies cleanly).
   - **Gmail AI Agent Settings Dialog:** Add an **AI Provider for Email AI Inbox** section with:
     - Provider `<Select>` (`Use Global Default (<active global provider>)` + all 5 providers with API key configured status).
     - Optional **Model Override** input + preset quick-pick (with placeholder showing the resolved model when left blank, e.g. `Default: gemini-2.5-flash`).
   - **Proposal Overview Header:** Render a `Model: <modelUsed>` badge when `detail.summary.modelUsed` is present.

---

## 6. Verification Plan

- **Go unit tests:**
  - `backend/services/ai/service_test.go`: verify `ExtractLogisticsEmail` with `ProviderOverride` & `ModelOverride` uses the overridden provider's key/endpoint, skips global OpenRouter fallbacks, keeps cache keys isolated per provider, and errors clearly if the overridden provider has no API key.
  - `backend/services/gmail_agent/service_test.go`: verify `SaveConfig`/`GetConfig` persist `aiProvider` and `aiModel`, and `extractAndStageProposal` forwards them to `AIExtractor`.
- **Bindings & Type-check:**
  - Run `wails3 generate bindings -clean=true -ts ./...` and `npm run type-check`.
- **Frontend unit tests (Vitest):**
  - `OpenRouterAISettingsCard.test.tsx`: verify active provider badge remains visible even when clicking another provider tab.
  - `GmailAgent.test.tsx`: verify Email AI Inbox displays active provider/model, allows selecting a dedicated provider in header & Settings dialog, saves `aiProvider`/`aiModel` via `saveConfig`, and displays `modelUsed` on proposal detail.
