import * as RawExpensesBindings from '../../bindings/github.com/janayuv/import-manager-next/backend/services/expenses/service.js';
import * as RawExpenseReportBindings from '../../bindings/github.com/janayuv/import-manager-next/backend/services/expense_reports/service.js';
import * as RawReportBindings from '../../bindings/github.com/janayuv/import-manager-next/backend/services/reports/service.js';
import { wrapServiceBindings } from '@/lib/rpc';
import type {
  AllocationLedgerFilter,
  AllocationRunSummary,
  CSVImportResult,
  ExpenseAttachment,
  ExpenseAllocationRecord,
  ExpenseConditionRule,
  ExpenseConditionRuleInput,
  ExpenseInvoice,
  ExpenseInvoiceCalculation,
  ExpenseInvoiceRequest,
  ExpenseLine,
  ExpenseLineInput,
  ExpenseReportFilter,
  ExpenseReportResult,
  ExpenseTaxResolution,
  ExpenseType,
  ExpenseTypeInput,
  LandedCostFilter,
  LandedCostReport,
  MonthlyExpenseAnalysisRow,
  MonthlyExpenseExportEntry,
  MonthlyExpenseExportEntryInput,
  MonthlyExpenseLedgerMapping,
  MonthlyExpenseLedgerMappingItem,
  MonthlyExpensePeriodCol,
  MonthlyExpenseProviderRow,
  MonthlyExpenseProviderSheet,
  MonthlyExpenseReport,
  MonthlyExpenseReportRequest,
  MonthlyExpenseUnmappedType,
  MonthlyImportAnnexureRow,
  MonthlyImportCurrencyTotal,
  MonthlyImportExcludedRow,
  MonthlyImportMissingDateShipment,
  MonthlyImportReport,
  MonthlyImportReportRequest,
  MonthlyImportSummaryRow,
  PartBOERow,
  PartExpenseRow,
  PartItemMasterInfo,
  PartLookupItem,
  PartPeriodAnalysisRequest,
  PartPeriodAnalysisResult,
  PartPeriodSummary,
  PartShipmentRow,
  PartTrendPoint,
  ResolvedTaxRates,
  SaveMonthlyExpenseLedgerMappingsRequest,
  SaveMonthlyExpensePeriodMetaRequest,
  ServiceProvider,
  ServiceProviderInput,
  SetShipmentPaymentReportExclusionRequest,
  SetShipmentPaymentReportExclusionResult,
  ShipmentExpenseChecklist,
  ShipmentExpenseChecklistItem,
  StandardRulePreviewItem,
  StandardRulesPreview,
  StandardRulesSeedResult,
  UpdateReportDescriptionRequest,
  UpdateReportDescriptionResult,
} from '../../bindings/github.com/janayuv/import-manager-next/backend/models/models.js';

export type {
  AllocationLedgerFilter,
  AllocationRunSummary,
  CSVImportResult,
  ExpenseAttachment,
  ExpenseAllocationRecord,
  ExpenseConditionRule,
  ExpenseConditionRuleInput,
  ExpenseInvoice,
  ExpenseInvoiceCalculation,
  ExpenseInvoiceRequest,
  ExpenseLine,
  ExpenseLineInput,
  ExpenseReportFilter,
  ExpenseReportResult,
  ExpenseTaxResolution,
  ExpenseType,
  ExpenseTypeInput,
  LandedCostFilter,
  LandedCostReport,
  MonthlyExpenseAnalysisRow,
  MonthlyExpenseExportEntry,
  MonthlyExpenseExportEntryInput,
  MonthlyExpenseLedgerMapping,
  MonthlyExpenseLedgerMappingItem,
  MonthlyExpensePeriodCol,
  MonthlyExpenseProviderRow,
  MonthlyExpenseProviderSheet,
  MonthlyExpenseReport,
  MonthlyExpenseReportRequest,
  MonthlyExpenseUnmappedType,
  MonthlyImportAnnexureRow,
  MonthlyImportCurrencyTotal,
  MonthlyImportExcludedRow,
  MonthlyImportMissingDateShipment,
  MonthlyImportReport,
  MonthlyImportReportRequest,
  MonthlyImportSummaryRow,
  PartBOERow,
  PartExpenseRow,
  PartItemMasterInfo,
  PartLookupItem,
  PartPeriodAnalysisRequest,
  PartPeriodAnalysisResult,
  PartPeriodSummary,
  PartShipmentRow,
  PartTrendPoint,
  ResolvedTaxRates,
  SaveMonthlyExpenseLedgerMappingsRequest,
  SaveMonthlyExpensePeriodMetaRequest,
  ServiceProvider,
  ServiceProviderInput,
  SetShipmentPaymentReportExclusionRequest,
  SetShipmentPaymentReportExclusionResult,
  ShipmentExpenseChecklist,
  ShipmentExpenseChecklistItem,
  StandardRulePreviewItem,
  StandardRulesPreview,
  StandardRulesSeedResult,
  UpdateReportDescriptionRequest,
  UpdateReportDescriptionResult,
};

const ExpensesBindings = wrapServiceBindings(RawExpensesBindings);
const ExpenseReportBindings = wrapServiceBindings(RawExpenseReportBindings);
const ReportBindings = wrapServiceBindings(RawReportBindings);

export function formatPaiseINR(paise: number): string {
  const rupees = Math.round(paise / 100);
  return rupees.toLocaleString('en-IN', {
    minimumFractionDigits: 0,
    maximumFractionDigits: 0,
  });
}

export const expenseService = {
  listServiceProviders(search = ''): Promise<ServiceProvider[]> {
    return ExpensesBindings.ListServiceProviders(search).then((r) => r ?? []);
  },
  createServiceProvider(input: ServiceProviderInput): Promise<ServiceProvider> {
    return ExpensesBindings.CreateServiceProvider(input);
  },
  updateServiceProvider(id: string, input: ServiceProviderInput): Promise<ServiceProvider> {
    return ExpensesBindings.UpdateServiceProvider(id, input);
  },
  deleteServiceProvider(id: string): Promise<void> {
    return ExpensesBindings.DeleteServiceProvider(id);
  },

  listExpenseTypes(activeOnly = false): Promise<ExpenseType[]> {
    return ExpensesBindings.ListExpenseTypes(activeOnly).then((r) => r ?? []);
  },
  createExpenseType(input: ExpenseTypeInput): Promise<ExpenseType> {
    return ExpensesBindings.CreateExpenseType(input);
  },
  updateExpenseType(id: string, input: ExpenseTypeInput): Promise<ExpenseType> {
    return ExpensesBindings.UpdateExpenseType(id, input);
  },
  deleteExpenseType(id: string): Promise<void> {
    return ExpensesBindings.DeleteExpenseType(id);
  },

  previewCalculation(lines: ExpenseLineInput[]): Promise<ExpenseInvoiceCalculation> {
    return ExpensesBindings.PreviewCalculation(lines);
  },
  mergeDuplicateLines(lines: ExpenseLineInput[]): Promise<ExpenseLineInput[]> {
    return ExpensesBindings.MergeDuplicateLinesAction(lines).then((r) => r ?? []);
  },

  listExpenseInvoices(shipmentId = '', search = ''): Promise<ExpenseInvoice[]> {
    return ExpensesBindings.ListExpenseInvoices(shipmentId, search).then((r) => r ?? []);
  },
  getExpenseInvoice(id: string): Promise<ExpenseInvoice> {
    return ExpensesBindings.GetExpenseInvoice(id);
  },
  createExpenseInvoice(req: ExpenseInvoiceRequest): Promise<ExpenseInvoice> {
    return ExpensesBindings.CreateExpenseInvoice(req);
  },
  createExpenseInvoicesBatch(reqs: ExpenseInvoiceRequest[]): Promise<ExpenseInvoice[]> {
    return ExpensesBindings.CreateExpenseInvoicesBatch(reqs).then((r) => r ?? []);
  },
  updateExpenseInvoice(req: ExpenseInvoiceRequest): Promise<ExpenseInvoice> {
    return ExpensesBindings.UpdateExpenseInvoice(req);
  },
  deleteExpenseInvoice(id: string): Promise<void> {
    return ExpensesBindings.DeleteExpenseInvoice(id);
  },

  listAttachments(expenseId: string): Promise<ExpenseAttachment[]> {
    return ExpensesBindings.ListAttachments(expenseId).then((r) => r ?? []);
  },
  uploadAttachment(
    expenseId: string,
    fileName: string,
    fileType: string,
    base64Data: string,
  ): Promise<ExpenseAttachment> {
    return ExpensesBindings.UploadAttachment(expenseId, fileName, fileType, base64Data);
  },
  deleteAttachment(id: string): Promise<void> {
    return ExpensesBindings.DeleteAttachment(id);
  },

  downloadBulkTemplateCsv(): Promise<string> {
    return ExpensesBindings.DownloadBulkTemplateCSV();
  },
  importBulkCsv(shipmentId: string, content: string): Promise<CSVImportResult> {
    return ExpensesBindings.ImportBulkCSV(shipmentId, content);
  },

  listAllocationRuns(shipmentId: string): Promise<AllocationRunSummary[]> {
    return ExpensesBindings.ListAllocationRuns(shipmentId).then((r) => r ?? []);
  },
  listAllocationHistory(filter: AllocationLedgerFilter = {}): Promise<ExpenseAllocationRecord[]> {
    return ExpensesBindings.ListAllocationHistory(filter).then((r) => r ?? []);
  },

  listExpenseConditionRules(): Promise<ExpenseConditionRule[]> {
    return ExpensesBindings.ListExpenseConditionRules().then((r) => r ?? []);
  },
  createExpenseConditionRule(input: ExpenseConditionRuleInput): Promise<ExpenseConditionRule> {
    return ExpensesBindings.CreateExpenseConditionRule(input);
  },
  updateExpenseConditionRule(id: string, input: ExpenseConditionRuleInput): Promise<ExpenseConditionRule> {
    return ExpensesBindings.UpdateExpenseConditionRule(id, input);
  },
  deleteExpenseConditionRule(id: string): Promise<void> {
    return ExpensesBindings.DeleteExpenseConditionRule(id);
  },

  listExpenseCheckExemptIncoterms(): Promise<string[]> {
    return ExpensesBindings.ListExpenseCheckExemptIncoterms().then((r) => r ?? []);
  },
  setExpenseCheckExemptIncoterms(incoterms: string[]): Promise<string[]> {
    return ExpensesBindings.SetExpenseCheckExemptIncoterms(incoterms).then((r) => r ?? []);
  },

  previewStandardExpenseConditionRules(): Promise<StandardRulesPreview> {
    return ExpensesBindings.PreviewStandardExpenseConditionRules();
  },
  seedStandardExpenseConditionRules(): Promise<StandardRulesSeedResult> {
    return ExpensesBindings.SeedStandardExpenseConditionRules();
  },
  previewExpenseConditions(cargoCategory: string, incoterm: string): Promise<ShipmentExpenseChecklist> {
    return ExpensesBindings.PreviewExpenseConditions(cargoCategory, incoterm);
  },
  getShipmentExpenseChecklist(shipmentId: string): Promise<ShipmentExpenseChecklist> {
    return ExpensesBindings.GetShipmentExpenseChecklist(shipmentId);
  },
  waiveShipmentExpense(
    shipmentId: string,
    expenseTypeId: string,
    reason: string,
  ): Promise<ShipmentExpenseChecklist> {
    return ExpensesBindings.WaiveShipmentExpense(shipmentId, expenseTypeId, reason);
  },
  unwaiveShipmentExpense(shipmentId: string, expenseTypeId: string): Promise<ShipmentExpenseChecklist> {
    return ExpensesBindings.UnwaiveShipmentExpense(shipmentId, expenseTypeId);
  },
  resolveExpenseTaxDefaults(
    serviceProviderId: string,
    expenseTypeIds: string[],
  ): Promise<ExpenseTaxResolution> {
    return ExpensesBindings.ResolveExpenseTaxDefaults(serviceProviderId, expenseTypeIds);
  },
};

export const expenseReportsService = {
  getReport(filter: ExpenseReportFilter): Promise<ExpenseReportResult> {
    return ExpenseReportBindings.GetExpenseReport(filter);
  },
};

export const reportsService = {
  getLandedCostReport(filter: LandedCostFilter): Promise<LandedCostReport> {
    return ReportBindings.GetLandedCostReport(filter);
  },
  exportLandedCostCsv(filter: LandedCostFilter): Promise<string> {
    return ReportBindings.ExportLandedCostCSV(filter);
  },
  getPartPeriodAnalysis(req: PartPeriodAnalysisRequest): Promise<PartPeriodAnalysisResult> {
    return ReportBindings.GetPartPeriodAnalysis(req);
  },
  exportPartPeriodAnalysisCsv(req: PartPeriodAnalysisRequest): Promise<string> {
    return ReportBindings.ExportPartPeriodAnalysisCSV(req);
  },
  searchParts(query: string, limit = 20): Promise<PartLookupItem[]> {
    return ReportBindings.SearchParts(query, limit).then((r) => r ?? []);
  },
  getMonthlyImportReport(req: MonthlyImportReportRequest): Promise<MonthlyImportReport> {
    return ReportBindings.GetMonthlyImportReport(req);
  },
  updateShipmentReportDescription(req: UpdateReportDescriptionRequest): Promise<UpdateReportDescriptionResult> {
    return ReportBindings.UpdateShipmentReportDescription(req);
  },
  getMonthlyImportExcludedCategories(): Promise<string[]> {
    return ReportBindings.GetMonthlyImportExcludedCategories().then((r) => r ?? []);
  },
  setMonthlyImportExcludedCategories(categories: string[]): Promise<string[]> {
    return ReportBindings.SetMonthlyImportExcludedCategories(categories).then((r) => r ?? []);
  },
  setShipmentPaymentReportExclusion(
    req: SetShipmentPaymentReportExclusionRequest,
  ): Promise<SetShipmentPaymentReportExclusionResult> {
    return ReportBindings.SetShipmentPaymentReportExclusion(req);
  },
  getMonthlyExpenseReport(req: MonthlyExpenseReportRequest): Promise<MonthlyExpenseReport> {
    return ReportBindings.GetMonthlyExpenseReport(req);
  },
  listMonthlyExpenseLedgerMappings(): Promise<MonthlyExpenseLedgerMapping[]> {
    return ReportBindings.ListMonthlyExpenseLedgerMappings().then((r) => r ?? []);
  },
  saveMonthlyExpenseLedgerMappings(
    req: SaveMonthlyExpenseLedgerMappingsRequest,
  ): Promise<MonthlyExpenseLedgerMapping[]> {
    return ReportBindings.SaveMonthlyExpenseLedgerMappings(req).then((r) => r ?? []);
  },
  saveMonthlyExpensePeriodMeta(req: SaveMonthlyExpensePeriodMetaRequest): Promise<void> {
    return ReportBindings.SaveMonthlyExpensePeriodMeta(req);
  },
  upsertMonthlyExpenseExportEntry(
    input: MonthlyExpenseExportEntryInput,
  ): Promise<MonthlyExpenseExportEntry> {
    return ReportBindings.UpsertMonthlyExpenseExportEntry(input);
  },
  deleteMonthlyExpenseExportEntry(id: string): Promise<void> {
    return ReportBindings.DeleteMonthlyExpenseExportEntry(id);
  },
};
