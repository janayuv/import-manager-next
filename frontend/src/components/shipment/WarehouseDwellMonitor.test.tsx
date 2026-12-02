import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { WarehouseDwellMonitor } from './WarehouseDwellMonitor';
import { shipmentService, type WarehouseDwellSummary } from '@/services/shipment-invoice-service';

vi.mock('@/services/shipment-invoice-service', () => ({
  shipmentService: {
    getWarehouseDwellReport: vi.fn(),
  },
}));

vi.mock('sonner', () => ({
  toast: {
    success: vi.fn(),
    error: vi.fn(),
  },
}));

describe('WarehouseDwellMonitor (Warehouse Dwell Time & Storage Reports)', () => {
  const mockDwellData: WarehouseDwellSummary[] = [
    {
      containerId: 'C-101',
      shipmentId: 'SHP-001',
      supplierName: 'Kobe Steel Ltd',
      invoiceNumber: 'INV-1001',
      blAwbNumber: 'BL-901',
      containerNumber: 'TGHU-40-1111',
      containerSizeType: '40FT',
      warehouseName: 'Central Bonded CFS',
      gateInDate: '2026-11-01',
      gateOutDate: '',
      deliveryStatus: 'IN_WAREHOUSE',
      dateOfDelivery: '',
      dwellDays: 15,
      freeDaysAllowed: 5,
      billableDays: 10,
      storageRatePerDay: 500,
      estimatedCharges: 5000,
      items: [
        {
          itemId: 'I1',
          partNumber: '53297471',
          itemDescription: 'NONWOVEN FILTER',
          unit: 'KG',
          quantity: 3456,
          invoiceId: 'INV-1',
          invoiceStatus: 'Finalized',
        },
      ],
    },
    {
      containerId: 'C-102',
      shipmentId: 'SHP-002',
      supplierName: 'Nippon Carbon',
      invoiceNumber: 'INV-2002',
      blAwbNumber: 'BL-902',
      containerNumber: 'MSCU-20-2222',
      containerSizeType: '20FT',
      warehouseName: 'Port CFS Depot',
      gateInDate: '2026-11-12',
      gateOutDate: '',
      deliveryStatus: 'IN_WAREHOUSE',
      dateOfDelivery: '',
      dwellDays: 4,
      freeDaysAllowed: 5,
      billableDays: 0,
      storageRatePerDay: 300,
      estimatedCharges: 0,
      items: [],
    },
  ];

  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(shipmentService.getWarehouseDwellReport).mockResolvedValue(mockDwellData);
  });

  it('renders KPI metrics and dwell time rows with color badges', async () => {
    render(<WarehouseDwellMonitor />);

    await waitFor(() => {
      expect(screen.getByText('TGHU-40-1111')).toBeInTheDocument();
      expect(screen.getByText('MSCU-20-2222')).toBeInTheDocument();
    });

    // Check KPIs
    expect(screen.getByText('Containers in Warehouse')).toBeInTheDocument();
    expect(screen.getByText('Overstay Risk (> 7 Days)')).toBeInTheDocument();
    expect(screen.getByText('Est. Accrued Storage Charges')).toBeInTheDocument();

    // Check dwell days badge text
    expect(screen.getByText(/15 days \(Overstay\)/)).toBeInTheDocument();
    expect(screen.getByText(/4 days/)).toBeInTheDocument();

    // Check storage cost
    expect(screen.getByText(/10d @ ₹500/)).toBeInTheDocument();
  });

  it('filters table rows based on search input', async () => {
    render(<WarehouseDwellMonitor />);

    await waitFor(() => {
      expect(screen.getByText('TGHU-40-1111')).toBeInTheDocument();
      expect(screen.getByText('MSCU-20-2222')).toBeInTheDocument();
    });

    const searchInput = screen.getByPlaceholderText(/Search container, shipment, warehouse/i);
    fireEvent.change(searchInput, { target: { value: 'Nippon' } });

    expect(screen.queryByText('TGHU-40-1111')).not.toBeInTheDocument();
    expect(screen.getByText('MSCU-20-2222')).toBeInTheDocument();
  });

  it('renders stuffed items column and filters by part number or description safely', async () => {
    render(<WarehouseDwellMonitor />);

    await waitFor(() => {
      expect(screen.getByText('TGHU-40-1111')).toBeInTheDocument();
    });

    // Items column header and rendered item badge
    expect(screen.getByRole('columnheader', { name: 'Items' })).toBeInTheDocument();
    expect(screen.getByText(/53297471/)).toBeInTheDocument();
    expect(screen.getByText(/(3,456|3456)\s*KG/i)).toBeInTheDocument();

    const searchInput = screen.getByPlaceholderText(/Search container, shipment, warehouse/i);

    // Search by part number
    fireEvent.change(searchInput, { target: { value: '53297471' } });
    expect(screen.getByText('TGHU-40-1111')).toBeInTheDocument();
    expect(screen.queryByText('MSCU-20-2222')).not.toBeInTheDocument();

    // Search by item description
    fireEvent.change(searchInput, { target: { value: 'NONWOVEN' } });
    expect(screen.getByText('TGHU-40-1111')).toBeInTheDocument();
    expect(screen.queryByText('MSCU-20-2222')).not.toBeInTheDocument();
  });

  it('truncates item badges beyond 3 items with +N more indicator', async () => {
    vi.mocked(shipmentService.getWarehouseDwellReport).mockResolvedValue([
      {
        ...mockDwellData[0]!,
        items: [
          { itemId: 'I1', partNumber: 'PN-1', itemDescription: 'Item 1', unit: 'PCS', quantity: 10, invoiceId: 'INV-1', invoiceStatus: 'Finalized' },
          { itemId: 'I2', partNumber: 'PN-2', itemDescription: 'Item 2', unit: 'PCS', quantity: 20, invoiceId: 'INV-1', invoiceStatus: 'Finalized' },
          { itemId: 'I3', partNumber: 'PN-3', itemDescription: 'Item 3', unit: 'PCS', quantity: 30, invoiceId: 'INV-1', invoiceStatus: 'Finalized' },
          { itemId: 'I4', partNumber: 'PN-4', itemDescription: 'Item 4', unit: 'PCS', quantity: 40, invoiceId: 'INV-1', invoiceStatus: 'Finalized' },
          { itemId: 'I5', partNumber: 'PN-5', itemDescription: 'Item 5', unit: 'PCS', quantity: 50, invoiceId: 'INV-1', invoiceStatus: 'Finalized' },
        ],
      },
    ]);

    render(<WarehouseDwellMonitor />);

    await waitFor(() => {
      expect(screen.getByText(/PN-1/)).toBeInTheDocument();
    });
    expect(screen.getByText(/PN-2/)).toBeInTheDocument();
    expect(screen.getByText(/PN-3/)).toBeInTheDocument();
    expect(screen.queryByText(/PN-4/)).not.toBeInTheDocument();
    expect(screen.getByText('+2 more')).toBeInTheDocument();
  });
});
