import * as RawInsuranceBindings from '../../bindings/github.com/janayuv/import-manager-next/backend/services/insurance/service.js';
import { wrapServiceBindings } from '@/lib/rpc';
import type {
  MarkInsuranceEmailSentInput,
  OpenCoverConfig,
  OverdueInsuranceAlert,
  RecordInsurancePolicyInput,
  SaveShipmentInsuranceInput,
  ShipmentInsuranceDetail,
  ShipmentInsuranceStatusSummary,
} from '../../bindings/github.com/janayuv/import-manager-next/backend/models/models.js';

export type {
  MarkInsuranceEmailSentInput,
  OpenCoverConfig,
  OverdueInsuranceAlert,
  RecordInsurancePolicyInput,
  SaveShipmentInsuranceInput,
  ShipmentInsuranceDetail,
  ShipmentInsuranceStatusSummary,
};

const InsuranceBindings = wrapServiceBindings(RawInsuranceBindings);

export const insuranceService = {
  getConfig(): Promise<OpenCoverConfig> {
    return InsuranceBindings.GetConfig();
  },
  saveConfig(input: OpenCoverConfig): Promise<OpenCoverConfig> {
    return InsuranceBindings.SaveConfig(input);
  },
  getForShipment(shipmentId: string): Promise<ShipmentInsuranceDetail> {
    return InsuranceBindings.GetForShipment(shipmentId);
  },
  listStatusesForShipments(
    shipmentIds: string[],
  ): Promise<Record<string, ShipmentInsuranceStatusSummary>> {
    return InsuranceBindings.ListStatusesForShipments(shipmentIds).then(
      (res) => (res ?? {}) as Record<string, ShipmentInsuranceStatusSummary>,
    );
  },
  saveIntimation(input: SaveShipmentInsuranceInput): Promise<ShipmentInsuranceDetail> {
    return InsuranceBindings.SaveIntimation(input);
  },
  markEmailSent(input: MarkInsuranceEmailSentInput): Promise<ShipmentInsuranceDetail> {
    return InsuranceBindings.MarkEmailSent(input);
  },
  recordPolicyNumber(input: RecordInsurancePolicyInput): Promise<ShipmentInsuranceDetail> {
    return InsuranceBindings.RecordPolicyNumber(input);
  },
  listOverdue(referenceDate = ''): Promise<OverdueInsuranceAlert[]> {
    return InsuranceBindings.ListOverdue(referenceDate).then((rows) => rows ?? []);
  },
  getOverdueCount(referenceDate = ''): Promise<number> {
    return InsuranceBindings.GetOverdueCount(referenceDate);
  },
};
