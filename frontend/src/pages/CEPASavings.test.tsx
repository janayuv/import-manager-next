import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { CEPASavingsPage } from './CEPASavingsPage';
import { aiService } from '@/services/ai-service';
import { cepaService } from '@/services/cepa-service';
import { supplierService } from '@/services/master-service';
import { CompanyProvider } from '@/contexts/CompanyContext';

vi.mock('@/services/ai-service', () => ({
  aiService: {
    analyzeCepaOpportunities: vi.fn(),
  },
}));

vi.mock('@/services/cepa-service', () => ({
  cepaService: {
    getSavingsReport: vi.fn(),
    exportSavingsCsv: vi.fn(),
  },
}));

vi.mock('@/services/master-service', () => ({
  supplierService: {
    list: vi.fn().mockResolvedValue({ items: [], totalCount: 0, page: 1, pageSize: 500 }),
  },
}));

vi.mock('@/contexts/CompanyContext', () => ({
  useCompany: () => ({
    currentCompany: { id: 'comp-1', name: 'Acme Imports Pvt Ltd' },
  }),
  CompanyProvider: ({ children }: { children: React.ReactNode }) => children,
}));

vi.mock('@/contexts/ThemeContext', () => ({
  useModuleSettings: () => ({ itemsPerPage: 10 }),
}));

vi.mock('recharts', async () => {
  const actual = await vi.importActual<typeof import('recharts')>('recharts');
  return {
    ...actual,
    ResponsiveContainer: ({ children }: { children: React.ReactNode }) => (
      <div style={{ width: 800, height: 300 }}>{children}</div>
    ),
  };
});

describe('CEPASavingsPage', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(supplierService.list).mockResolvedValue({
      items: [],
      totalCount: 0,
      page: 1,
      pageSize: 500,
    });
    vi.mocked(cepaService.getSavingsReport).mockResolvedValue({
      kpis: {
        totalCepaBoes: 1,
        totalCepaLines: 1,
        totalAssessableValue: 100000,
        standardBcdTotal: 7500,
        standardSwsTotal: 750,
        standardDutyTotal: 8250,
        cepaBcdTotal: 0,
        cepaSwsTotal: 0,
        cepaDutyTotal: 0,
        bcdSavings: 7500,
        swsSavings: 750,
        totalSavings: 8250,
        effectiveStandardBcdRate: 7.5,
        effectiveCepaBcdRate: 0,
        cooDocumentedBoes: 1,
        cooMissingBoes: 0,
        cooCompliancePercent: 100,
        complianceIssueCount: 0,
        missedOpportunityCount: 1,
        missedOpportunityValueInr: 1000,
      },
      monthlyTrend: [
        {
          period: '2026-06',
          boeCount: 1,
          assessableValue: 100000,
          bcdSavings: 7500,
          swsSavings: 750,
          totalSavings: 8250,
        },
      ],
      byAgreement: [
        {
          tradeAgreement: 'India-Japan CEPA',
          boeCount: 1,
          lineCount: 1,
          assessableValue: 100000,
          bcdSavings: 7500,
          swsSavings: 750,
          totalSavings: 8250,
          sharePercent: 100,
        },
      ],
      bySupplier: [
        {
          supplierId: 'SUP-JP',
          supplierName: 'Nippon Precision Co',
          countryOfOrigin: 'Japan',
          boeCount: 1,
          assessableValue: 100000,
          bcdSavings: 7500,
          swsSavings: 750,
          totalSavings: 8250,
        },
      ],
      byPart: [
        {
          partNumber: 'JP-BRG-01',
          description: 'Precision Spindle Bearing',
          hsnCode: '84821010',
          unit: 'PCS',
          boeCount: 1,
          totalQuantity: 100,
          totalAssessableValue: 100000,
          avgStandardBcdRate: 7.5,
          avgCepaBcdRate: 0,
          bcdSavings: 7500,
          swsSavings: 750,
          totalSavings: 8250,
          unitSavings: 82.5,
        },
      ],
      boeRows: [
        {
          boeCalcId: 'BOEC-1',
          boeId: 'BOE-1',
          shipmentId: 'SHP-1',
          beNumber: '4455661',
          beDate: '2026-06-12',
          location: 'INMAA1',
          invoiceNumber: 'INV-JP-001',
          supplierId: 'SUP-JP',
          supplierName: 'Nippon Precision Co',
          countryOfOrigin: 'Japan',
          status: 'Reconciled',
          tradeAgreement: 'India-Japan CEPA',
          certificateOfOriginNo: 'COO-JP-88',
          certificateOfOriginDate: '2026-06-08',
          cooDocumented: true,
          cepaLineCount: 1,
          totalLineCount: 1,
          assessableValue: 100000,
          standardBcd: 7500,
          standardSws: 750,
          standardTotalDuty: 8250,
          cepaBcd: 0,
          cepaSws: 0,
          cepaTotalDuty: 0,
          bcdSavings: 7500,
          swsSavings: 750,
          totalSavings: 8250,
          effectiveStandardBcd: 7.5,
          effectiveCepaBcd: 0,
          lines: [
            {
              boeCalcId: 'BOEC-1',
              shipmentId: 'SHP-1',
              beNumber: '4455661',
              beDate: '2026-06-12',
              invoiceNumber: 'INV-JP-001',
              supplierName: 'Nippon Precision Co',
              countryOfOrigin: 'Japan',
              tradeAgreement: 'India-Japan CEPA',
              itemId: 'ITM-JP1',
              partNumber: 'JP-BRG-01',
              description: 'Precision Spindle Bearing',
              hsnCode: '84821010',
              unit: 'PCS',
              quantity: 100,
              assessableValue: 100000,
              standardBcdRate: 7.5,
              standardSwsRate: 10,
              cepaBcdRate: 0,
              cepaSwsRate: 10,
              standardBcd: 7500,
              standardSws: 750,
              standardTotalDuty: 8250,
              cepaBcd: 0,
              cepaSws: 0,
              cepaTotalDuty: 0,
              bcdSavings: 7500,
              swsSavings: 750,
              totalSavings: 8250,
            },
          ],
        },
      ],
      complianceIssues: [],
      missedOpportunities: [
        {
          boeCalcId: 'BOEC-2',
          shipmentId: 'SHP-2',
          beNumber: '4455662',
          beDate: '2026-07-18',
          supplierName: 'Seoul Valves Ltd',
          countryOfOrigin: 'South Korea',
          invoiceNumber: 'INV-KR-002',
          partNumber: 'KR-VLV-02',
          hsnCode: '84812000',
          assessableValue: 10000,
          appliedMethod: 'Standard',
          appliedBcdRate: 10,
          paidBcdAmount: 1000,
          suggestedAgreement: 'India-Korea CEPA',
          note: 'Origin South Korea qualifies under India-Korea CEPA',
        },
      ],
      tradeAgreements: ['India-Japan CEPA'],
      countries: ['Japan', 'South Korea'],
    });
  });

  it('renders BCD + SWS KPI summary, BOE ledger, parts breakdown, and missed opportunities tabs', async () => {
    render(
      <MemoryRouter>
        <CompanyProvider>
          <CEPASavingsPage />
        </CompanyProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText('CEPA Savings Details')).toBeInTheDocument();
      expect(screen.getAllByText('₹8,250.00').length).toBeGreaterThan(0);
      expect(screen.getAllByText('₹7,500.00').length).toBeGreaterThan(0);
    });

    // Switch to BOE Ledger tab
    const boeTab = screen.getByRole('tab', { name: /BOE Ledger/i });
    fireEvent.mouseDown(boeTab, { button: 0 });
    fireEvent.click(boeTab);
    await waitFor(() => {
      expect(screen.getByText('4455661')).toBeInTheDocument();
      expect(screen.getByText('COO-JP-88')).toBeInTheDocument();
    });

    // Open line-by-line drilldown modal
    fireEvent.click(screen.getByTitle('Inspect line-by-line calculation'));
    await waitFor(() => {
      expect(screen.getByText(/CEPA Line Breakdown — BE 4455661/i)).toBeInTheDocument();
    });
    fireEvent.keyDown(document, { key: 'Escape' });

    // Switch to Part & HSN Savings tab
    const partsTab = screen.getByRole('tab', { name: /Part & HSN Savings/i });
    fireEvent.mouseDown(partsTab, { button: 0 });
    fireEvent.click(partsTab);
    await waitFor(() => {
      expect(screen.getByText('JP-BRG-01')).toBeInTheDocument();
    });

    // Switch to Compliance & Opportunities tab
    const complianceTab = screen.getByRole('tab', { name: /Compliance & Opportunities/i });
    fireEvent.mouseDown(complianceTab, { button: 0 });
    fireEvent.click(complianceTab);
    await waitFor(() => {
      expect(screen.getByText('KR-VLV-02')).toBeInTheDocument();
    });

    vi.mocked(aiService.analyzeCepaOpportunities).mockResolvedValue({
      title: 'CEPA Origin Review',
      summary: '1 missed Korea CEPA opportunity identified.',
      bullets: ['Request COO certificate for KR-VLV-02.'],
      focusAction: 'Verify Korea CEPA eligibility before next shipment.',
      modelUsed: 'nvidia/nemotron-3.5-super-vl:free',
      cached: false,
    });

    fireEvent.click(screen.getByRole('button', { name: /AI CEPA Review/i }));
    await waitFor(() =>
      expect(screen.getByText('CEPA Origin Review')).toBeInTheDocument(),
    );
    expect(screen.getByText(/Request COO certificate for KR-VLV-02/)).toBeInTheDocument();
  });
});
