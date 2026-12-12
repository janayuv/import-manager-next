import * as RawBoeBindings from '../../bindings/github.com/janayuv/import-manager-next/backend/services/boe/service.js';
import * as RawBoeEntryBindings from '../../bindings/github.com/janayuv/import-manager-next/backend/services/boe_entry/service.js';
import * as RawBoeSummaryBindings from '../../bindings/github.com/janayuv/import-manager-next/backend/services/boe_summary/service.js';
import { wrapServiceBindings } from '@/lib/rpc';
import type {
  BOEAttachment,
  BOECalcLineResult,
  BOECalcParams,
  BOECalculationContext,
  BOECalculationDetail,
  BOECalculationItemInput,
  BOECalculationResult,
  BOECalculationSummary,
  BOEDetail,
  BOEDetailInput,
  BOEOverrideImportResult,
  BOEReconciliationDiff,
  BOERoDTEPDebitEntry,
  BOERoDTEPScripCheck,
  CSVImportResult,
  IncotermRule,
  ParsedBOEDocument,
  ParsedBOEInvoiceSection,
  ParsedBOEItem,
  ParsedBOELicenceDebit,
} from '../../bindings/github.com/janayuv/import-manager-next/backend/models/models.js';

export type {
  BOEAttachment,
  BOECalcLineResult,
  BOECalcParams,
  BOECalculationContext,
  BOECalculationDetail,
  BOECalculationItemInput,
  BOECalculationResult,
  BOECalculationSummary,
  BOEDetail,
  BOEDetailInput,
  BOEOverrideImportResult,
  BOEReconciliationDiff,
  BOERoDTEPDebitEntry,
  BOERoDTEPScripCheck,
  CSVImportResult,
  IncotermRule,
  ParsedBOEDocument,
  ParsedBOEInvoiceSection,
  ParsedBOEItem,
  ParsedBOELicenceDebit,
};

const BoeBindings = wrapServiceBindings(RawBoeBindings);
const BoeEntryBindings = wrapServiceBindings(RawBoeEntryBindings);
const BoeSummaryBindings = wrapServiceBindings(RawBoeSummaryBindings);

export const boeService = {
  list(search = ''): Promise<BOEDetail[]> {
    return BoeBindings.List(search).then((r) => r ?? []);
  },
  getById(id: string): Promise<BOEDetail> {
    return BoeBindings.GetByID(id);
  },
  create(input: BOEDetailInput): Promise<BOEDetail> {
    return BoeBindings.Create(input);
  },
  update(id: string, input: BOEDetailInput): Promise<BOEDetail> {
    return BoeBindings.Update(id, input);
  },
  delete(id: string): Promise<void> {
    return BoeBindings.Delete(id);
  },
  downloadTemplateCsv(): Promise<string> {
    return BoeBindings.DownloadTemplateCSV();
  },
  importCsv(content: string): Promise<CSVImportResult> {
    return BoeBindings.ImportCSV(content);
  },
  listAttachments(calcId: string): Promise<BOEAttachment[]> {
    return BoeBindings.ListAttachments(calcId).then((r) => r ?? []);
  },
  deleteAttachment(id: string): Promise<void> {
    return BoeBindings.DeleteAttachment(id);
  },
  upsertFromParsedBOE(input: BOEDetailInput, shipmentId = ''): Promise<BOEDetail> {
    return BoeBindings.UpsertFromParsedBOE(input, shipmentId);
  },
  saveAttachmentBase64(
    calcId: string,
    boeId: string,
    docCategory: string,
    fileName: string,
    base64Data: string,
  ): Promise<BOEAttachment> {
    return BoeBindings.SaveAttachmentBase64(calcId, boeId, docCategory, fileName, base64Data);
  },
};

export const boeEntryService = {
  loadShipmentContext(shipmentId: string): Promise<BOECalculationContext> {
    return BoeEntryBindings.LoadShipmentContext(shipmentId);
  },
  loadCalculationContext(calcId: string): Promise<BOECalculationContext> {
    return BoeEntryBindings.LoadCalculationContext(calcId);
  },
  previewCalculation(params: BOECalcParams): Promise<BOECalculationResult> {
    return BoeEntryBindings.PreviewCalculation(params);
  },
  parseOverrideCsv(csvContent: string, currentItems: BOECalculationItemInput[]): Promise<BOEOverrideImportResult> {
    return BoeEntryBindings.ParseOverrideCSV(csvContent, currentItems);
  },
  parseBOEDocument(rawText: string, imageDataUrls: string[]): Promise<ParsedBOEDocument> {
    return BoeEntryBindings.ParseBOEDocument(rawText, imageDataUrls);
  },
  saveCalculation(params: BOECalcParams): Promise<BOECalculationSummary> {
    return BoeEntryBindings.SaveCalculation(params);
  },
};

export const boeSummaryService = {
  list(search = '', status = ''): Promise<BOECalculationSummary[]> {
    return BoeSummaryBindings.List(search, status).then((r) => r ?? []);
  },
  getById(calcId: string): Promise<BOECalculationDetail> {
    return BoeSummaryBindings.GetByID(calcId);
  },
  updateStatus(calcId: string, status: string): Promise<void> {
    return BoeSummaryBindings.UpdateStatus(calcId, status);
  },
  delete(calcId: string): Promise<void> {
    return BoeSummaryBindings.Delete(calcId);
  },
};
