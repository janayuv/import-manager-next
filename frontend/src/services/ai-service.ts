import * as RawAIBindings from '../../bindings/github.com/janayuv/import-manager-next/backend/services/ai/service.js';
import { wrapServiceBindings } from '@/lib/rpc';
import type {
  AIConnectionTestResult,
  AICsvHeaderMapResult,
  AIDraftCommunicationInput,
  AIDraftCommunicationResult,
  AIErrorExplanationResult,
  AIExtractedBOEResult,
  AIExtractedInvoiceLine,
  AIExtractedInvoiceResult,
  AIFreeModelOption,
  AIHSNCandidate,
  AIInsightBriefResult,
  AIParsedCBICRate,
  AIParsedCBICResult,
  AIParsedExpenseLine,
  AIParseExpenseLinesResult,
  AISettings,
  AISuggestHSNResult,
  AITaskRoute,
  AITechnicalWriteUpInput,
  AITechnicalWriteUpResult,
  AIUsageFeatureStat,
  AIUsageSummary,
  AIVendorProfile,
  AIVendorRule,
  SaveAISettingsInput,
  SaveAIVendorRuleInput,
} from '../../bindings/github.com/janayuv/import-manager-next/backend/models/models.js';

export type {
  AIConnectionTestResult,
  AICsvHeaderMapResult,
  AIDraftCommunicationInput,
  AIDraftCommunicationResult,
  AIErrorExplanationResult,
  AIExtractedBOEResult,
  AIExtractedInvoiceLine,
  AIExtractedInvoiceResult,
  AIFreeModelOption,
  AIHSNCandidate,
  AIInsightBriefResult,
  AIParsedCBICRate,
  AIParsedCBICResult,
  AIParsedExpenseLine,
  AIParseExpenseLinesResult,
  AISettings,
  AISuggestHSNResult,
  AITaskRoute,
  AITechnicalWriteUpInput,
  AITechnicalWriteUpResult,
  AIUsageFeatureStat,
  AIUsageSummary,
  AIVendorProfile,
  AIVendorRule,
  SaveAISettingsInput,
  SaveAIVendorRuleInput,
};

const AIBindings = wrapServiceBindings(RawAIBindings);

export const aiService = {
  getSettings: (): Promise<AISettings> => AIBindings.GetSettings(),
  saveSettings: (input: SaveAISettingsInput): Promise<AISettings> => AIBindings.SaveSettings(input),
  saveAPIKey: (apiKey: string): Promise<AISettings> => AIBindings.SaveAPIKey(apiKey),
  saveProviderAPIKey: (provider: string, apiKey: string): Promise<AISettings> =>
    AIBindings.SaveProviderAPIKey(provider, apiKey),
  deleteAPIKey: (): Promise<AISettings> => AIBindings.DeleteAPIKey(),
  deleteProviderAPIKey: (provider: string): Promise<AISettings> =>
    AIBindings.DeleteProviderAPIKey(provider),
  listFreeModels: (): Promise<AIFreeModelOption[]> => AIBindings.ListFreeModels(),
  listProviderModels: (provider: string): Promise<AIFreeModelOption[]> =>
    AIBindings.ListProviderModels(provider),
  testConnection: (): Promise<AIConnectionTestResult> => AIBindings.TestConnection(),
  explainError: (errorId: string): Promise<AIErrorExplanationResult> =>
    AIBindings.ExplainError(errorId),
  parseExpenseLines: (rawText: string): Promise<AIParseExpenseLinesResult> =>
    AIBindings.ParseExpenseLines(rawText),
  parseExpenseDocument: (
    rawText: string,
    imageDataUrls: string[],
  ): Promise<AIParseExpenseLinesResult> =>
    AIBindings.ParseExpenseDocument(rawText, imageDataUrls),
  extractCommercialInvoice: (
    rawText: string,
    imageDataUrls: string[],
  ): Promise<AIExtractedInvoiceResult> =>
    AIBindings.ExtractCommercialInvoice(rawText, imageDataUrls),
  draftCommunication: (input: AIDraftCommunicationInput): Promise<AIDraftCommunicationResult> =>
    AIBindings.DraftCommunication(input),
  mapCsvHeaders: (templateHeaders: string[], sampleCsv: string): Promise<AICsvHeaderMapResult> =>
    AIBindings.MapCsvHeaders(templateHeaders, sampleCsv),
  suggestHSN: (
    itemDescription: string,
    technicalWriteUp: string,
    countryOfOrigin: string,
    existingCategories: string[],
  ): Promise<AISuggestHSNResult> =>
    AIBindings.SuggestHSN(itemDescription, technicalWriteUp, countryOfOrigin, existingCategories),
  generateExecutiveBriefing: (metricsJSON: string): Promise<AIInsightBriefResult> =>
    AIBindings.GenerateExecutiveBriefing(metricsJSON),
  explainPartCostVariance: (partSummaryJSON: string): Promise<AIInsightBriefResult> =>
    AIBindings.ExplainPartCostVariance(partSummaryJSON),
  analyzeCepaOpportunities: (cepaSummaryJSON: string): Promise<AIInsightBriefResult> =>
    AIBindings.AnalyzeCepaOpportunities(cepaSummaryJSON),
  extractBOE: (rawText: string, imageDataUrls: string[]): Promise<AIExtractedBOEResult> =>
    AIBindings.ExtractBOE(rawText, imageDataUrls),
  parseCBICNotification: (
    rawText: string,
    imageDataUrls: string[],
  ): Promise<AIParsedCBICResult> => AIBindings.ParseCBICNotification(rawText, imageDataUrls),
  generateTechnicalWriteUp: (
    input: AITechnicalWriteUpInput,
  ): Promise<AITechnicalWriteUpResult> => AIBindings.GenerateTechnicalWriteUp(input),
  getUsageSummary: (days = 30): Promise<AIUsageSummary> => AIBindings.GetUsageSummary(days),
  listVendorProfiles: (): Promise<AIVendorProfile[]> => AIBindings.ListVendorProfiles(),
  listVendorRules: (profileId = ''): Promise<AIVendorRule[]> =>
    AIBindings.ListVendorRules(profileId),
  saveVendorRule: (input: SaveAIVendorRuleInput): Promise<AIVendorRule> =>
    AIBindings.SaveVendorRule(input),
  toggleVendorRule: (ruleId: string, enabled: boolean): Promise<AIVendorRule> =>
    AIBindings.ToggleVendorRule(ruleId, enabled),
  deleteVendorRule: (ruleId: string): Promise<void> => AIBindings.DeleteVendorRule(ruleId),
};
