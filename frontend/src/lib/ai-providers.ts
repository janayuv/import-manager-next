import type { AIFreeModelOption } from '@/services/ai-service';

export type AIProviderId = 'openrouter' | 'openai' | 'google' | 'deepseek' | 'anthropic';

export interface AIProviderMeta {
  id: AIProviderId;
  shortLabel: string;
  title: string;
  subtitle: string;
  keyLabel: string;
  placeholder: string;
  defaultModel: string;
  guardrail: string;
  fetchLabel: string;
  catalogTitle: string;
  dailyLimitHint: string;
  presets: AIFreeModelOption[];
}

export const DEFAULT_FREE_MODEL_PRESETS: AIFreeModelOption[] = [
  { id: 'openrouter/free', name: 'openrouter/free (Auto Free Router)', contextLength: 0, modality: 'text->text' },
  { id: 'meta-llama/llama-3.3-70b-instruct:free', name: 'Llama 3.3 70B Instruct (:free)', contextLength: 131072, modality: 'text->text' },
  { id: 'qwen/qwen-2.5-72b-instruct:free', name: 'Qwen 2.5 72B Instruct (:free)', contextLength: 32768, modality: 'text->text' },
  { id: 'google/gemma-3-27b-it:free', name: 'Gemma 3 27B IT (:free)', contextLength: 96000, modality: 'text+image->text' },
];

export const PROVIDER_META: Record<AIProviderId, AIProviderMeta> = {
  openrouter: {
    id: 'openrouter',
    shortLabel: 'OpenRouter (Free)',
    title: 'OpenRouter AI Assistant (Free Models)',
    subtitle:
      'Opt-in helper for Error Center explanations, unstructured CHA expense text parsing, and follow-up drafts using OpenRouter :free models.',
    keyLabel: 'OpenRouter API Key',
    placeholder: 'sk-or-v1-...',
    defaultModel: 'openrouter/free',
    guardrail:
      'Your API key is stored only in Windows Credential Manager (never in SQLite). OpenRouter :free models are rate-limited (20 RPM, 50/day or 1,000/day with $10+ lifetime credits), and external providers may retain free prompts — keep redaction enabled and verify all AI drafts before saving.',
    fetchLabel: 'Fetch Live :free Models',
    catalogTitle: 'Live OpenRouter Text :free Catalog',
    dailyLimitHint: 'Recommended: 45 for standard free accounts (50/day limit), or up to 1000 if $10+ credits added.',
    presets: DEFAULT_FREE_MODEL_PRESETS,
  },
  openai: {
    id: 'openai',
    shortLabel: 'ChatGPT (OpenAI)',
    title: 'ChatGPT (OpenAI) AI Assistant',
    subtitle:
      'Direct OpenAI API supporting GPT-4o & GPT-4.1 with built-in Vision for scanned PDFs, Excel workbooks, and invoices.',
    keyLabel: 'OpenAI API Key',
    placeholder: 'sk-proj-...',
    defaultModel: 'gpt-4o-mini',
    guardrail:
      'Your OpenAI API key is stored only in Windows Credential Manager (never in SQLite). Requests go directly to api.openai.com using your API quota — keep Redact Sensitive Data enabled and set a Daily Call Budget.',
    fetchLabel: 'Fetch Live OpenAI Models',
    catalogTitle: 'Live OpenAI Chat Catalog',
    dailyLimitHint: 'Daily call limit (1–5000 UTC) across your OpenAI account.',
    presets: [
      { id: 'gpt-4o-mini', name: 'GPT-4o mini (Fast + Vision)', contextLength: 128000, modality: 'text+image->text' },
      { id: 'gpt-4o', name: 'GPT-4o (High Accuracy + Vision)', contextLength: 128000, modality: 'text+image->text' },
      { id: 'gpt-4.1-mini', name: 'GPT-4.1 mini (1M Context + Vision)', contextLength: 1000000, modality: 'text+image->text' },
      { id: 'gpt-4.1', name: 'GPT-4.1 (Flagship + Vision)', contextLength: 1000000, modality: 'text+image->text' },
      { id: 'o4-mini', name: 'o4-mini (Reasoning + Vision)', contextLength: 200000, modality: 'text+image->text' },
    ],
  },
  google: {
    id: 'google',
    shortLabel: 'Google Gemini',
    title: 'Google Gemini AI Assistant',
    subtitle:
      'Direct Google Gemini API (generateContent) with 1M context window and native scanned PDF / image understanding.',
    keyLabel: 'Google Gemini API Key',
    placeholder: 'AIza...',
    defaultModel: 'gemini-2.5-flash',
    guardrail:
      'Your Google Gemini API key is stored only in Windows Credential Manager (never in SQLite). Supports both Google AI Studio free tier and billed API projects — keep Redact Sensitive Data enabled.',
    fetchLabel: 'Fetch Live Gemini Models',
    catalogTitle: 'Live Google Gemini Catalog',
    dailyLimitHint: 'Daily call limit (1–5000 UTC) for your Gemini API key.',
    presets: [
      { id: 'gemini-2.5-flash', name: 'Gemini 2.5 Flash (Recommended + Vision)', contextLength: 1048576, modality: 'text+image->text' },
      { id: 'gemini-2.5-pro', name: 'Gemini 2.5 Pro (Complex Invoices + Vision)', contextLength: 1048576, modality: 'text+image->text' },
      { id: 'gemini-2.0-flash', name: 'Gemini 2.0 Flash (Vision)', contextLength: 1048576, modality: 'text+image->text' },
    ],
  },
  deepseek: {
    id: 'deepseek',
    shortLabel: 'DeepSeek',
    title: 'DeepSeek AI Assistant',
    subtitle:
      'Cost-effective DeepSeek V3/R1 API for structured Excel, CSV, and email text extraction (text-only).',
    keyLabel: 'DeepSeek API Key',
    placeholder: 'sk-...',
    defaultModel: 'deepseek-chat',
    guardrail:
      'Your DeepSeek API key is stored only in Windows Credential Manager (never in SQLite). Note: DeepSeek chat endpoints accept text/spreadsheet data only; scanned image pages are automatically omitted.',
    fetchLabel: 'Fetch Live DeepSeek Models',
    catalogTitle: 'Live DeepSeek Catalog',
    dailyLimitHint: 'Daily call limit (1–5000 UTC) for your DeepSeek API key.',
    presets: [
      { id: 'deepseek-chat', name: 'DeepSeek Chat (V3 — Excel & Text)', contextLength: 65536, modality: 'text->text' },
      { id: 'deepseek-reasoner', name: 'DeepSeek Reasoner (R1 — Complex Text)', contextLength: 65536, modality: 'text->text' },
    ],
  },
  anthropic: {
    id: 'anthropic',
    shortLabel: 'Claude (Anthropic)',
    title: 'Anthropic Claude AI Assistant',
    subtitle:
      'Direct Anthropic Messages API supporting Claude Sonnet & Haiku with Vision and high-accuracy invoice parsing.',
    keyLabel: 'Anthropic Claude API Key',
    placeholder: 'sk-ant-...',
    defaultModel: 'claude-sonnet-4-20250514',
    guardrail:
      'Your Anthropic API key is stored only in Windows Credential Manager (never in SQLite). Supports scanned invoice/BL images and complex multi-page logistics PDFs.',
    fetchLabel: 'Fetch Live Claude Models',
    catalogTitle: 'Live Anthropic Claude Catalog',
    dailyLimitHint: 'Daily call limit (1–5000 UTC) for your Anthropic API key.',
    presets: [
      { id: 'claude-sonnet-4-20250514', name: 'Claude Sonnet 4 (Recommended + Vision)', contextLength: 200000, modality: 'text+image->text' },
      { id: 'claude-3-7-sonnet-latest', name: 'Claude 3.7 Sonnet (Vision)', contextLength: 200000, modality: 'text+image->text' },
      { id: 'claude-3-5-haiku-latest', name: 'Claude 3.5 Haiku (Fast + Vision)', contextLength: 200000, modality: 'text+image->text' },
    ],
  },
};

export const PROVIDER_ORDER: AIProviderId[] = ['openrouter', 'openai', 'google', 'deepseek', 'anthropic'];

export function normalizeProviderId(raw?: string): AIProviderId {
  switch ((raw ?? '').trim().toLowerCase()) {
    case 'openai':
    case 'chatgpt':
      return 'openai';
    case 'google':
    case 'gemini':
      return 'google';
    case 'deepseek':
      return 'deepseek';
    case 'anthropic':
    case 'claude':
      return 'anthropic';
    default:
      return 'openrouter';
  }
}

export function normalizeOptionalProviderId(raw?: string): AIProviderId | '' {
  const cleaned = (raw ?? '').trim().toLowerCase();
  if (!cleaned || cleaned === 'global' || cleaned === 'default') return '';
  return normalizeProviderId(cleaned);
}
