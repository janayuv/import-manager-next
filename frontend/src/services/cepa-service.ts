import * as RawCEPABindings from '../../bindings/github.com/janayuv/import-manager-next/backend/services/cepa/service.js';
import { wrapServiceBindings } from '@/lib/rpc';
import type { CEPASavingsFilter, CEPASavingsReport } from '@/types/cepa';

const CEPABindings = wrapServiceBindings(RawCEPABindings);

export const cepaService = {
  getSavingsReport(filter: CEPASavingsFilter): Promise<CEPASavingsReport> {
    return CEPABindings.GetCEPASavingsReport(filter as any).then((res: any) => ({
      ...res,
      monthlyTrend: res?.monthlyTrend ?? [],
      byAgreement: res?.byAgreement ?? [],
      bySupplier: res?.bySupplier ?? [],
      byPart: res?.byPart ?? [],
      boeRows: (res?.boeRows ?? []).map((r: any) => ({
        ...r,
        lines: r?.lines ?? [],
      })),
      complianceIssues: res?.complianceIssues ?? [],
      missedOpportunities: res?.missedOpportunities ?? [],
      tradeAgreements: res?.tradeAgreements ?? [],
      countries: res?.countries ?? [],
    }));
  },

  exportSavingsCsv(filter: CEPASavingsFilter): Promise<string> {
    return CEPABindings.ExportCEPASavingsCSV(filter as any);
  },
};
