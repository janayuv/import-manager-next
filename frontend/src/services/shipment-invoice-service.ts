import * as RawShipmentBindings from '../../bindings/github.com/janayuv/import-manager-next/backend/services/shipment/service.js';
import * as RawInvoiceBindings from '../../bindings/github.com/janayuv/import-manager-next/backend/services/invoice/service.js';
import * as RawWizardBindings from '../../bindings/github.com/janayuv/import-manager-next/backend/services/invoice_wizard/service.js';
import { wrapServiceBindings } from '@/lib/rpc';
import type {
  CSVImportResult,
  ContainerItemSummary,
  ContainerMovementAction,
  InvoiceDetail,
  InvoiceLineInput,
  InvoiceLineItem,
  InvoiceSummary,
  ParsedPasteLine,
  SaveInvoiceRequest,
  Shipment,
  ShipmentContainer,
  ShipmentContainerInput,
  ShipmentDetail,
  ShipmentInput,
  ShipmentPage,
  ShipmentPageRequest,
  TransitShipmentFilter,
  TransitShipmentItem,
  TransitShipmentReport,
  TransitShipmentSummary,
  TransitStatusCount,
  WarehouseDwellSummary,
} from '../../bindings/github.com/janayuv/import-manager-next/backend/models/models.js';

export type {
  CSVImportResult,
  ContainerItemSummary,
  ContainerMovementAction,
  InvoiceDetail,
  InvoiceLineInput,
  InvoiceLineItem,
  InvoiceSummary,
  ParsedPasteLine,
  SaveInvoiceRequest,
  Shipment,
  ShipmentContainer,
  ShipmentContainerInput,
  ShipmentDetail,
  ShipmentInput,
  ShipmentPage,
  ShipmentPageRequest,
  TransitShipmentFilter,
  TransitShipmentItem,
  TransitShipmentReport,
  TransitShipmentSummary,
  TransitStatusCount,
  WarehouseDwellSummary,
};

const ShipmentBindings = wrapServiceBindings(RawShipmentBindings);
const InvoiceBindings = wrapServiceBindings(RawInvoiceBindings);
const WizardBindings = wrapServiceBindings(RawWizardBindings);

export interface FreezeConfirmationErrorPayload {
  code: 'CONFIRMATION_REQUIRED';
  message: string;
  shipmentId: string;
  missingRequiredExpenses: string[];
  criteriaWarnings: string[];
}

function toStringArray(value: unknown): string[] {
  if (!Array.isArray(value)) {
    return [];
  }
  return value.filter((item): item is string => typeof item === 'string');
}

/**
 * Extracts structured confirmation details when `shipment.Service.Freeze` or
 * `FreezeWithConfirmation` fails with `*shipment.ErrConfirmationRequired`.
 */
export function parseFreezeConfirmationError(err: unknown): FreezeConfirmationErrorPayload | null {
  if (!err || typeof err !== 'object') {
    return null;
  }

  let candidate: unknown = (err as { cause?: unknown }).cause;
  if (typeof candidate === 'string') {
    try {
      candidate = JSON.parse(candidate) as unknown;
    } catch {
      candidate = null;
    }
  }

  if (!candidate || typeof candidate !== 'object') {
    const direct = err as Record<string, unknown>;
    if (direct.code === 'CONFIRMATION_REQUIRED') {
      candidate = direct;
    } else {
      return null;
    }
  }

  const record = candidate as Record<string, unknown>;
  if (record.code !== 'CONFIRMATION_REQUIRED') {
    return null;
  }

  const message =
    typeof record.message === 'string' && record.message.length > 0
      ? record.message
      : err instanceof Error
        ? err.message
        : '';

  return {
    code: 'CONFIRMATION_REQUIRED',
    message,
    shipmentId: typeof record.shipmentId === 'string' ? record.shipmentId : '',
    missingRequiredExpenses: toStringArray(record.missingRequiredExpenses),
    criteriaWarnings: toStringArray(record.criteriaWarnings),
  };
}

export const shipmentService = {
  list(req: ShipmentPageRequest): Promise<ShipmentPage> {
    return ShipmentBindings.List(req);
  },
  getById(id: string): Promise<Shipment> {
    return ShipmentBindings.GetByID(id);
  },
  getDetail(id: string): Promise<ShipmentDetail> {
    return ShipmentBindings.GetDetail(id);
  },
  checkDuplicate(supplierId: string, invoiceNumber: string, excludeId = ''): Promise<Shipment | null> {
    return ShipmentBindings.CheckDuplicate(supplierId, invoiceNumber, excludeId);
  },
  create(input: ShipmentInput): Promise<Shipment> {
    return ShipmentBindings.Create(input);
  },
  update(id: string, input: ShipmentInput): Promise<Shipment> {
    return ShipmentBindings.Update(id, input);
  },
  freeze(id: string): Promise<Shipment> {
    return ShipmentBindings.Freeze(id);
  },
  freezeWithConfirmation(
    id: string,
    confirmIncomplete: boolean,
    reason: string,
  ): Promise<Shipment> {
    return ShipmentBindings.FreezeWithConfirmation(id, confirmIncomplete, reason);
  },
  unfreeze(id: string): Promise<Shipment> {
    return ShipmentBindings.Unfreeze(id);
  },
  resetDelivery(id: string): Promise<Shipment> {
    return ShipmentBindings.ResetDelivery(id);
  },
  delete(id: string): Promise<void> {
    return ShipmentBindings.Delete(id);
  },
  checkReadyForDelivery(referenceDate = ''): Promise<number> {
    return ShipmentBindings.CheckReadyForDelivery(referenceDate);
  },
  downloadTemplateCsv(): Promise<string> {
    return ShipmentBindings.DownloadTemplateCSV();
  },
  importCsv(fileName: string, content: string): Promise<CSVImportResult> {
    return ShipmentBindings.ImportCSV(fileName, content);
  },
  listContainers(shipmentId: string): Promise<ShipmentContainer[]> {
    return ShipmentBindings.ListContainers(shipmentId);
  },
  createContainer(input: ShipmentContainerInput): Promise<ShipmentContainer> {
    return ShipmentBindings.CreateContainer(input);
  },
  updateContainer(id: string, input: ShipmentContainerInput): Promise<ShipmentContainer> {
    return ShipmentBindings.UpdateContainer(id, input);
  },
  deleteContainer(id: string): Promise<void> {
    return ShipmentBindings.DeleteContainer(id);
  },
  processContainerMovement(action: ContainerMovementAction): Promise<void> {
    return ShipmentBindings.ProcessContainerMovement(action);
  },
  getWarehouseDwellReport(filter = ''): Promise<WarehouseDwellSummary[]> {
    return ShipmentBindings.GetWarehouseDwellReport(filter);
  },
  getTransitShipmentReport(filter: TransitShipmentFilter = {}): Promise<TransitShipmentReport> {
    return ShipmentBindings.GetTransitShipmentReport(filter);
  },
  exportTransitShipmentsCsv(filter: TransitShipmentFilter = {}): Promise<string> {
    return ShipmentBindings.ExportTransitShipmentsCSV(filter);
  },
};

export const invoiceService = {
  list(search = '', status = ''): Promise<InvoiceSummary[]> {
    return InvoiceBindings.List(search, status).then((rows) => rows ?? []);
  },
  getDetail(id: string): Promise<InvoiceDetail> {
    return InvoiceBindings.GetDetail(id);
  },
  delete(id: string): Promise<void> {
    return InvoiceBindings.Delete(id);
  },
  listActiveShipments(): Promise<Shipment[]> {
    return InvoiceBindings.ListActiveShipmentsForInvoicing().then((rows) => rows ?? []);
  },
};

export const invoiceWizardService = {
  parseMultiLinePaste(rawText: string): Promise<ParsedPasteLine[]> {
    return WizardBindings.ParseMultiLinePaste(rawText).then((rows) => rows ?? []);
  },
  saveInvoice(req: SaveInvoiceRequest): Promise<InvoiceDetail> {
    return WizardBindings.SaveInvoice(req);
  },
};
