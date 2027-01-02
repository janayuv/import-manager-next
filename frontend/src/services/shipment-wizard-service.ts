import * as RawShipmentWizardBindings from '../../bindings/github.com/janayuv/import-manager-next/backend/services/shipment_wizard/service.js';
import { wrapServiceBindings } from '@/lib/rpc';
import type {
  BOEAttachment,
  FreezeReadinessReport,
  FreezeWizardRequest,
  SaveWizardBLAWBRequest,
  SaveWizardBOEFinalCopyRequest,
  SaveWizardBOEFirstCopyRequest,
  SaveWizardDeliveryRequest,
  SaveWizardDutyPaymentRequest,
  SaveWizardInvoiceHeaderRequest,
  SetWizardActivityStatusRequest,
  Shipment,
  ShipmentContainer,
  ShipmentContainerInput,
  ShipmentExpenseChecklist,
  ShipmentExpenseChecklistItem,
  ShipmentWizardListFilter,
  ShipmentWizardState,
  ShipmentWizardSummary,
  WizardActivityState,
  WizardBOERef,
  WizardExpenseRef,
  WizardInvoiceRef,
  WizardMilestoneSummary,
  WizardTallySummary,
} from '../../bindings/github.com/janayuv/import-manager-next/backend/models/models.js';

export type {
  BOEAttachment,
  FreezeReadinessReport,
  FreezeWizardRequest,
  SaveWizardBLAWBRequest,
  SaveWizardBOEFinalCopyRequest,
  SaveWizardBOEFirstCopyRequest,
  SaveWizardDeliveryRequest,
  SaveWizardDutyPaymentRequest,
  SaveWizardInvoiceHeaderRequest,
  SetWizardActivityStatusRequest,
  Shipment,
  ShipmentContainer,
  ShipmentContainerInput,
  ShipmentExpenseChecklist,
  ShipmentExpenseChecklistItem,
  ShipmentWizardListFilter,
  ShipmentWizardState,
  ShipmentWizardSummary,
  WizardActivityState,
  WizardBOERef,
  WizardExpenseRef,
  WizardInvoiceRef,
  WizardMilestoneSummary,
  WizardTallySummary,
};

const ShipmentWizardBindings = wrapServiceBindings(RawShipmentWizardBindings);

export type WizardMilestoneKey =
  | 'received_invoice'
  | 'bl_awb'
  | 'boe_first_copy'
  | 'boe_final_copy'
  | 'delivery_warehouse'
  | 'expenses'
  | 'tally_prime'
  | 'freeze';

export type WizardActivityStatus =
  | 'PENDING'
  | 'IN_PROGRESS'
  | 'COMPLETED'
  | 'OPTIONAL'
  | 'BLOCKED';

export type WizardQueueStatusFilter =
  | 'all'
  | 'in_progress'
  | 'in_warehouse'
  | 'ready_to_freeze'
  | 'frozen';

export interface WizardMilestoneMeta {
  key: WizardMilestoneKey;
  stepNumber: number;
  title: string;
  description: string;
}

export const WIZARD_MILESTONES: readonly WizardMilestoneMeta[] = [
  {
    key: 'received_invoice',
    stepNumber: 1,
    title: 'Received Invoice',
    description: 'Supplier invoice header and commercial line items.',
  },
  {
    key: 'bl_awb',
    stepNumber: 2,
    title: 'BL / AWB Details',
    description: 'Forwarder, Bill of Lading / Air Waybill, transit dates, and container registry.',
  },
  {
    key: 'boe_first_copy',
    stepNumber: 3,
    title: 'BOE First Copy',
    description: '1:1 Bill of Entry filing (BE No & Date), First Copy upload, and customs duty challan.',
  },
  {
    key: 'boe_final_copy',
    stepNumber: 4,
    title: 'BOE Final Copy',
    description: 'Final BOE & OOC date and item-wise duty calculation.',
  },
  {
    key: 'delivery_warehouse',
    stepNumber: 5,
    title: 'Delivery / Warehouse',
    description: 'Direct factory delivery, warehouse storage dwell tracking, and container dispatch.',
  },
  {
    key: 'expenses',
    stepNumber: 6,
    title: 'Expenses Entry',
    description: 'CHA, freight, liner, CFS, and warehouse expense bills synced to Landed Cost.',
  },
  {
    key: 'tally_prime',
    stepNumber: 7,
    title: 'Tally Prime Push',
    description: 'Preview, export XML, or push Purchase/BOE and Expense vouchers to Tally Prime.',
  },
  {
    key: 'freeze',
    stepNumber: 8,
    title: 'Freeze Shipment',
    description: 'Review operational, customs, expense, and Tally readiness and lock the shipment ledger.',
  },
] as const;

export function getWizardMilestoneMeta(stepKey: string): WizardMilestoneMeta {
  const normalized = stepKey.trim().toLowerCase();
  const match = WIZARD_MILESTONES.find((m) => m.key === normalized);
  return match ?? WIZARD_MILESTONES[0]!;
}

export const shipmentWizardService = {
  listShipments(filter: ShipmentWizardListFilter = {}): Promise<ShipmentWizardSummary[]> {
    return ShipmentWizardBindings.ListWizardShipments(filter).then((rows) => rows ?? []);
  },
  getWizardState(shipmentId: string): Promise<ShipmentWizardState> {
    return ShipmentWizardBindings.GetWizardState(shipmentId);
  },
  setActiveStep(shipmentId: string, stepKey: string): Promise<void> {
    return ShipmentWizardBindings.SetActiveStep(shipmentId, stepKey);
  },
  setActivityStatus(req: SetWizardActivityStatusRequest): Promise<ShipmentWizardState> {
    return ShipmentWizardBindings.SetActivityStatus(req);
  },
  saveStepInvoiceHeader(req: SaveWizardInvoiceHeaderRequest): Promise<ShipmentWizardState> {
    return ShipmentWizardBindings.SaveStepInvoiceHeader(req);
  },
  saveStepBLAWB(req: SaveWizardBLAWBRequest): Promise<ShipmentWizardState> {
    return ShipmentWizardBindings.SaveStepBLAWB(req);
  },
  saveStepBOEFirstCopy(req: SaveWizardBOEFirstCopyRequest): Promise<ShipmentWizardState> {
    return ShipmentWizardBindings.SaveStepBOEFirstCopy(req);
  },
  unlinkBOE(shipmentId: string): Promise<ShipmentWizardState> {
    return ShipmentWizardBindings.UnlinkBOE(shipmentId);
  },
  saveStepDutyPayment(req: SaveWizardDutyPaymentRequest): Promise<ShipmentWizardState> {
    return ShipmentWizardBindings.SaveStepDutyPayment(req);
  },
  saveStepBOEFinalCopy(req: SaveWizardBOEFinalCopyRequest): Promise<ShipmentWizardState> {
    return ShipmentWizardBindings.SaveStepBOEFinalCopy(req);
  },
  saveStepDeliveryOrWarehouse(req: SaveWizardDeliveryRequest): Promise<ShipmentWizardState> {
    return ShipmentWizardBindings.SaveStepDeliveryOrWarehouse(req);
  },
  uploadBOEStageAttachment(
    shipmentId: string,
    docCategory: string,
    fileName: string,
    base64Content: string,
  ): Promise<BOEAttachment> {
    return ShipmentWizardBindings.UploadBOEStageAttachment(
      shipmentId,
      docCategory,
      fileName,
      base64Content,
    );
  },
  getFreezeReadiness(shipmentId: string): Promise<FreezeReadinessReport> {
    return ShipmentWizardBindings.GetFreezeReadiness(shipmentId);
  },
  freezeShipment(req: FreezeWizardRequest): Promise<ShipmentWizardState> {
    return ShipmentWizardBindings.FreezeShipment(req);
  },
  unfreezeShipment(shipmentId: string): Promise<ShipmentWizardState> {
    return ShipmentWizardBindings.UnfreezeShipment(shipmentId);
  },
};
