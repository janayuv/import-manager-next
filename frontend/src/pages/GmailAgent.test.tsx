import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';

const eventListeners = new Map<string, Set<(ev: { name: string; data?: unknown }) => void>>();

vi.mock('@wailsio/runtime', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@wailsio/runtime')>();
  return {
    ...actual,
    Events: {
      ...actual.Events,
      On: vi.fn((eventName: string, cb: (ev: { name: string; data?: unknown }) => void) => {
        let set = eventListeners.get(eventName);
        if (!set) {
          set = new Set();
          eventListeners.set(eventName, set);
        }
        set.add(cb);
        return () => {
          set?.delete(cb);
        };
      }),
    },
  };
});

vi.mock('@/services/gmail-agent-service', () => ({
  gmailAgentService: {
    getOAuthStatus: vi.fn(),
    saveClientConfig: vi.fn(),
    startOAuthFlow: vi.fn(),
    completeOAuthCode: vi.fn(),
    testConnection: vi.fn(),
    disconnect: vi.fn(),
    getConfig: vi.fn(),
    saveConfig: vi.fn(),
    syncNow: vi.fn(),
    listPendingAttachmentPreps: vi.fn(),
    getAttachmentPayload: vi.fn(),
    submitPreparedEmail: vi.fn(),
    processPendingAIEmails: vi.fn(),
    listProposals: vi.fn(),
    getProposalDetail: vi.fn(),
    getPendingCount: vi.fn(),
    recheckMasters: vi.fn(),
    recheckMastersWithSupplier: vi.fn(),
    recheckMastersWithOverrides: vi.fn(),
    reAnalyzeProposal: vi.fn(),
    reAnalyzeProposalWithInstruction: vi.fn(),
    approveProposal: vi.fn(),
    rejectProposal: vi.fn(),
    ignoreProposal: vi.fn(),
  },
}));

vi.mock('@/services/master-service', () => ({
  supplierService: {
    list: vi.fn(),
  },
  optionsService: {
    listAll: vi.fn(),
  },
}));

vi.mock('@/lib/cbic-parser', () => ({
  extractTextFromPdf: vi.fn(),
}));

vi.mock('@/lib/document-ai', () => ({
  renderPdfPagesToDataUrls: vi.fn(),
  compressImageFileToDataUrl: vi.fn(),
}));

const mockWorkbookLoad = vi.fn();
const mockWorkbookEachSheet = vi.fn();

vi.mock('exceljs', () => {
  class MockWorkbook {
    xlsx = {
      load: mockWorkbookLoad,
    };
    eachSheet = mockWorkbookEachSheet;
  }
  return {
    default: {
      Workbook: MockWorkbook,
    },
    Workbook: MockWorkbook,
  };
});

vi.mock('@/services/security-service', () => ({
  securityService: {
    getAuthSetupStatus: vi.fn(),
    getMySession: vi.fn(),
    logout: vi.fn(),
  },
}));

vi.mock('@/services/app-service', () => ({
  reportActivity: vi.fn().mockResolvedValue(undefined),
  trimMemory: vi.fn().mockResolvedValue(undefined),
  openExternalURL: vi.fn().mockResolvedValue(undefined),
  getAppStatusInfo: vi.fn().mockResolvedValue({
    appVersion: '2.9.1',
    dbPath: '',
    dbSizeBytes: 0,
    isEncrypted: true,
    companyId: 'comp_default',
  }),
  listCompanies: vi.fn().mockResolvedValue([]),
}));

vi.mock('@/services/company-service', () => ({
  companyService: {
    listCompanies: vi.fn().mockResolvedValue([]),
    getActiveCompany: vi.fn().mockResolvedValue(null),
  },
}));

vi.mock('@/services/ai-service', () => ({
  aiService: {
    getSettings: vi.fn(),
  },
}));

import { GmailAgentBridge } from '@/components/gmail/GmailAgentBridge';
import { AppShell } from '@/components/layout/AppShell';
import { AuthProvider } from '@/contexts/AuthContext';
import { GmailAgentPage } from '@/pages/GmailAgentPage';
import { extractTextFromPdf } from '@/lib/cbic-parser';
import { compressImageFileToDataUrl, renderPdfPagesToDataUrls } from '@/lib/document-ai';
import { openExternalURL } from '@/services/app-service';
import { aiService } from '@/services/ai-service';
import {
  gmailAgentService,
  type GmailProposalDetail,
  type GmailProposalSummary,
} from '@/services/gmail-agent-service';
import { optionsService, supplierService } from '@/services/master-service';
import { securityService } from '@/services/security-service';

function emitWailsEvent(eventName: string, data?: unknown) {
  const listeners = eventListeners.get(eventName);
  if (!listeners) return;
  for (const cb of [...listeners]) {
    cb({ name: eventName, data });
  }
}

function encodeBase64(text: string): string {
  return btoa(text);
}

describe('GmailAgentBridge & Navigation', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    eventListeners.clear();
    localStorage.clear();

    vi.mocked(securityService.getAuthSetupStatus).mockResolvedValue({
      needsSetup: false,
      adminUsername: 'admin',
      recoveryMode: false,
      totpEnabled: false,
    });
    vi.mocked(securityService.getMySession).mockResolvedValue({
      sessionId: 's1',
      userId: 'u1',
      username: 'admin',
      role: 'administrator',
      permissions: ['data.read', 'data.write'],
      rememberMe: false,
      createdAt: '',
      lastActive: '',
      expiresAt: '',
    });

    vi.mocked(gmailAgentService.listPendingAttachmentPreps).mockResolvedValue([]);
    vi.mocked(gmailAgentService.submitPreparedEmail).mockResolvedValue({} as never);
    vi.mocked(gmailAgentService.getPendingCount).mockResolvedValue({
      pendingReview: 0,
      needsMasterData: 0,
      needsActionTotal: 0,
      pendingPrepEmails: 0,
      approvedCount: 0,
      rejectedCount: 0,
      ignoredCount: 0,
      obsoleteCount: 0,
    });
    vi.mocked(extractTextFromPdf).mockResolvedValue('');
    vi.mocked(renderPdfPagesToDataUrls).mockResolvedValue([]);
    vi.mocked(compressImageFileToDataUrl).mockResolvedValue('data:image/jpeg;base64,img');
    mockWorkbookLoad.mockResolvedValue(undefined);
    mockWorkbookEachSheet.mockImplementation(() => {});
  });

  it('processes pending PDF and .xlsx attachments on mount and submits SubmitPreparedEmail', async () => {
    vi.mocked(gmailAgentService.listPendingAttachmentPreps).mockResolvedValueOnce([
      {
        id: 'ATT-PDF-1',
        emailId: 'EML-1',
        filename: 'commercial_invoice.pdf',
        mimeType: 'application/pdf',
        sizeBytes: 1200,
        prepStatus: 'PENDING',
      },
      {
        id: 'ATT-XLSX-1',
        emailId: 'EML-1',
        filename: 'packing_list.xlsx',
        mimeType: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
        sizeBytes: 850,
        prepStatus: 'PENDING',
      },
    ]);

    vi.mocked(gmailAgentService.getAttachmentPayload)
      .mockResolvedValueOnce({
        id: 'ATT-PDF-1',
        emailId: 'EML-1',
        filename: 'commercial_invoice.pdf',
        mimeType: 'application/pdf',
        sizeBytes: 1200,
        base64Data: encodeBase64('%PDF-1.4 fake'),
        prepStatus: 'PENDING',
      })
      .mockResolvedValueOnce({
        id: 'ATT-XLSX-1',
        emailId: 'EML-1',
        filename: 'packing_list.xlsx',
        mimeType: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
        sizeBytes: 850,
        base64Data: encodeBase64('PKfake-xlsx'),
        prepStatus: 'PENDING',
      });

    vi.mocked(extractTextFromPdf).mockResolvedValue('Invoice No: INV-2026-01\nTotal USD 1500');
    vi.mocked(renderPdfPagesToDataUrls).mockResolvedValue(['data:image/jpeg;base64,page1']);

    mockWorkbookEachSheet.mockImplementation((cb: (ws: unknown) => void) => {
      cb({
        name: 'Packing List',
        eachRow: (rowCb: (row: unknown, rowNumber: number) => void) => {
          rowCb(
            {
              eachCell: (
                _opts: unknown,
                cellCb: (cell: { text?: string; value?: unknown }, col: number) => void,
              ) => {
                cellCb({ text: 'Part No', value: 'Part No' }, 1);
                cellCb({ text: 'Qty', value: 'Qty' }, 2);
              },
            },
            1,
          );
          rowCb(
            {
              eachCell: (
                _opts: unknown,
                cellCb: (cell: { text?: string; value?: unknown }, col: number) => void,
              ) => {
                cellCb({ text: 'PN-100', value: 'PN-100' }, 1);
                cellCb({ text: '25', value: 25 }, 2);
              },
            },
            2,
          );
        },
      });
    });

    render(<GmailAgentBridge />);

    await waitFor(() => {
      expect(gmailAgentService.submitPreparedEmail).toHaveBeenCalledTimes(1);
    });

    expect(renderPdfPagesToDataUrls).toHaveBeenCalledWith(expect.any(Uint8Array), 4);
    expect(gmailAgentService.submitPreparedEmail).toHaveBeenCalledWith(
      'EML-1',
      [
        {
          attachmentId: 'ATT-PDF-1',
          extractedText: 'Invoice No: INV-2026-01\nTotal USD 1500',
          prepStatus: 'READY',
        },
        {
          attachmentId: 'ATT-XLSX-1',
          extractedText: '[Sheet: Packing List]\n| Part No | Qty |\n|---|---|\n| PN-100 | 25 |',
          prepStatus: 'READY',
        },
      ],
      ['data:image/jpeg;base64,page1'],
    );
  });

  it('compresses image attachments and skips duplicate processing on concurrent gmail:prep_needed events', async () => {
    let resolveList!: (items: Awaited<ReturnType<typeof gmailAgentService.listPendingAttachmentPreps>>) => void;
    vi.mocked(gmailAgentService.listPendingAttachmentPreps)
      .mockImplementationOnce(
        () =>
          new Promise((res) => {
            resolveList = res;
          }),
      )
      .mockResolvedValue([]);

    vi.mocked(gmailAgentService.getAttachmentPayload).mockResolvedValueOnce({
      id: 'ATT-IMG-1',
      emailId: 'EML-2',
      filename: 'bl_scan.png',
      mimeType: 'image/png',
      sizeBytes: 300,
      base64Data: encodeBase64('pngbytes'),
      prepStatus: 'PENDING',
    });
    vi.mocked(compressImageFileToDataUrl).mockResolvedValue('data:image/jpeg;base64,compressed');

    render(<GmailAgentBridge />);

    // Emit duplicate events while initial listPendingAttachmentPreps is in flight
    act(() => {
      emitWailsEvent('gmail:prep_needed', { pendingPrepCount: 1 });
      emitWailsEvent('gmail:prep_needed', { pendingPrepCount: 1 });
    });

    await act(async () => {
      resolveList([
        {
          id: 'ATT-IMG-1',
          emailId: 'EML-2',
          filename: 'bl_scan.png',
          mimeType: 'image/png',
          sizeBytes: 300,
          prepStatus: 'PENDING',
        },
      ]);
    });

    await waitFor(() => {
      expect(gmailAgentService.submitPreparedEmail).toHaveBeenCalledTimes(1);
    });

    expect(gmailAgentService.submitPreparedEmail).toHaveBeenCalledWith(
      'EML-2',
      [
        {
          attachmentId: 'ATT-IMG-1',
          extractedText: '',
          prepStatus: 'READY',
        },
      ],
      ['data:image/jpeg;base64,compressed'],
    );
  });

  it('does not throw or submit after unmount during async attachment fetch', async () => {
    let resolvePayload!: (
      val: Awaited<ReturnType<typeof gmailAgentService.getAttachmentPayload>>,
    ) => void;

    vi.mocked(gmailAgentService.listPendingAttachmentPreps).mockResolvedValueOnce([
      {
        id: 'ATT-PDF-UNMOUNT',
        emailId: 'EML-UNMOUNT',
        filename: 'doc.pdf',
        mimeType: 'application/pdf',
        sizeBytes: 100,
        prepStatus: 'PENDING',
      },
    ]);
    vi.mocked(gmailAgentService.getAttachmentPayload).mockImplementationOnce(
      () =>
        new Promise((res) => {
          resolvePayload = res;
        }),
    );

    const { unmount } = render(<GmailAgentBridge />);

    await waitFor(() => {
      expect(gmailAgentService.getAttachmentPayload).toHaveBeenCalledWith('ATT-PDF-UNMOUNT');
    });

    unmount();

    await act(async () => {
      resolvePayload({
        id: 'ATT-PDF-UNMOUNT',
        emailId: 'EML-UNMOUNT',
        filename: 'doc.pdf',
        mimeType: 'application/pdf',
        sizeBytes: 100,
        base64Data: encodeBase64('%PDF'),
        prepStatus: 'PENDING',
      });
    });

    expect(gmailAgentService.submitPreparedEmail).not.toHaveBeenCalled();
  });

  it('wires Email AI Inbox nav item with live pending badge and gmail:proposals_updated refresh in AppShell', async () => {
    vi.mocked(gmailAgentService.getPendingCount)
      .mockResolvedValueOnce({
        pendingReview: 2,
        needsMasterData: 1,
        needsActionTotal: 3,
        pendingPrepEmails: 0,
        approvedCount: 0,
        rejectedCount: 0,
        ignoredCount: 0,
        obsoleteCount: 0,
      })
      .mockResolvedValueOnce({
        pendingReview: 4,
        needsMasterData: 1,
        needsActionTotal: 5,
        pendingPrepEmails: 0,
        approvedCount: 0,
        rejectedCount: 0,
        ignoredCount: 0,
        obsoleteCount: 0,
      });

    render(
      <MemoryRouter>
        <AuthProvider>
          <AppShell />
        </AuthProvider>
      </MemoryRouter>,
    );

    const importShipmentBtn = await screen.findByRole('button', { name: /Import Shipment/i });
    expect(importShipmentBtn).toHaveAttribute('aria-expanded', 'false');

    await waitFor(() => {
      expect(screen.getByText('3')).toBeInTheDocument();
    });

    act(() => {
      emitWailsEvent('gmail:proposals_updated', { proposalId: 'PROP-1' });
    });

    await waitFor(() => {
      expect(screen.getByText('5')).toBeInTheDocument();
    });

    fireEvent.click(importShipmentBtn);
    await waitFor(() => {
      expect(screen.getByRole('menuitem', { name: /Email AI Inbox/i })).toBeInTheDocument();
      expect(screen.getByText('5')).toBeInTheDocument();
    });
  });

  it('handles PDF render canvas error gracefully and marks unknown extensions UNSUPPORTED', async () => {
    vi.mocked(gmailAgentService.listPendingAttachmentPreps).mockResolvedValueOnce([
      {
        id: 'ATT-PDF-CANVAS',
        emailId: 'EML-3',
        filename: 'scanned_notice.pdf',
        mimeType: 'application/pdf',
        sizeBytes: 500,
        prepStatus: 'PENDING',
      },
      {
        id: 'ATT-ZIP-1',
        emailId: 'EML-3',
        filename: 'archive.zip',
        mimeType: 'application/zip',
        sizeBytes: 200,
        prepStatus: 'PENDING',
      },
    ]);

    vi.mocked(gmailAgentService.getAttachmentPayload)
      .mockResolvedValueOnce({
        id: 'ATT-PDF-CANVAS',
        emailId: 'EML-3',
        filename: 'scanned_notice.pdf',
        mimeType: 'application/pdf',
        sizeBytes: 500,
        base64Data: encodeBase64('%PDF-1.4'),
        prepStatus: 'PENDING',
      })
      .mockResolvedValueOnce({
        id: 'ATT-ZIP-1',
        emailId: 'EML-3',
        filename: 'archive.zip',
        mimeType: 'application/zip',
        sizeBytes: 200,
        base64Data: encodeBase64('PKzip'),
        prepStatus: 'PENDING',
      });

    vi.mocked(extractTextFromPdf).mockResolvedValue('Arrival notice text');
    vi.mocked(renderPdfPagesToDataUrls).mockRejectedValue(new Error('Canvas not supported in jsdom'));

    render(<GmailAgentBridge />);

    await waitFor(() => {
      expect(gmailAgentService.submitPreparedEmail).toHaveBeenCalledTimes(1);
    });

    expect(gmailAgentService.submitPreparedEmail).toHaveBeenCalledWith(
      'EML-3',
      [
        {
          attachmentId: 'ATT-PDF-CANVAS',
          extractedText: 'Arrival notice text',
          prepStatus: 'READY',
        },
        {
          attachmentId: 'ATT-ZIP-1',
          extractedText: '',
          prepStatus: 'UNSUPPORTED',
          prepError: 'Unsupported attachment type: application/zip',
        },
      ],
      [],
    );
  });

  it('marks scanned PDF with empty text and failed page render as FAILED instead of READY', async () => {
    vi.mocked(gmailAgentService.listPendingAttachmentPreps).mockResolvedValueOnce([
      {
        id: 'ATT-PDF-EMPTY',
        emailId: 'EML-EMPTY',
        filename: 'blank_scan.pdf',
        mimeType: 'application/pdf',
        sizeBytes: 500,
        prepStatus: 'PENDING',
      },
    ]);

    vi.mocked(gmailAgentService.getAttachmentPayload).mockResolvedValueOnce({
      id: 'ATT-PDF-EMPTY',
      emailId: 'EML-EMPTY',
      filename: 'blank_scan.pdf',
      mimeType: 'application/pdf',
      sizeBytes: 500,
      base64Data: encodeBase64('%PDF-1.4'),
      prepStatus: 'PENDING',
    });

    vi.mocked(extractTextFromPdf).mockResolvedValue('');
    vi.mocked(renderPdfPagesToDataUrls).mockRejectedValue(new Error('Render failed'));

    render(<GmailAgentBridge />);

    await waitFor(() => {
      expect(gmailAgentService.submitPreparedEmail).toHaveBeenCalledTimes(1);
    });

    expect(gmailAgentService.submitPreparedEmail).toHaveBeenCalledWith(
      'EML-EMPTY',
      [
        {
          attachmentId: 'ATT-PDF-EMPTY',
          extractedText: '',
          prepStatus: 'FAILED',
          prepError: 'Failed to extract PDF text or render pages',
        },
      ],
      [],
    );
  });

  it('caps total vision images per email at 4 across multi-PDF and standalone image attachments', async () => {
    vi.mocked(gmailAgentService.listPendingAttachmentPreps).mockResolvedValueOnce([
      {
        id: 'ATT-PDF-A',
        emailId: 'EML-MULTI',
        filename: 'invoice.pdf',
        mimeType: 'application/pdf',
        sizeBytes: 1000,
        prepStatus: 'PENDING',
      },
      {
        id: 'ATT-PDF-B',
        emailId: 'EML-MULTI',
        filename: 'packing.pdf',
        mimeType: 'application/pdf',
        sizeBytes: 1000,
        prepStatus: 'PENDING',
      },
      {
        id: 'ATT-IMG-C',
        emailId: 'EML-MULTI',
        filename: 'bl_scan.png',
        mimeType: 'image/png',
        sizeBytes: 500,
        prepStatus: 'PENDING',
      },
    ]);

    vi.mocked(gmailAgentService.getAttachmentPayload)
      .mockResolvedValueOnce({
        id: 'ATT-PDF-A',
        emailId: 'EML-MULTI',
        filename: 'invoice.pdf',
        mimeType: 'application/pdf',
        sizeBytes: 1000,
        base64Data: encodeBase64('%PDF-A'),
        prepStatus: 'PENDING',
      })
      .mockResolvedValueOnce({
        id: 'ATT-PDF-B',
        emailId: 'EML-MULTI',
        filename: 'packing.pdf',
        mimeType: 'application/pdf',
        sizeBytes: 1000,
        base64Data: encodeBase64('%PDF-B'),
        prepStatus: 'PENDING',
      })
      .mockResolvedValueOnce({
        id: 'ATT-IMG-C',
        emailId: 'EML-MULTI',
        filename: 'bl_scan.png',
        mimeType: 'image/png',
        sizeBytes: 500,
        base64Data: encodeBase64('PNG-C'),
        prepStatus: 'PENDING',
      });

    vi.mocked(extractTextFromPdf).mockResolvedValue('Scanned');
    vi.mocked(renderPdfPagesToDataUrls)
      .mockResolvedValueOnce([
        'data:image/jpeg;base64,pdfA-p1',
        'data:image/jpeg;base64,pdfA-p2',
        'data:image/jpeg;base64,pdfA-p3',
      ])
      .mockResolvedValueOnce([
        'data:image/jpeg;base64,pdfB-p1',
        'data:image/jpeg;base64,pdfB-p2',
        'data:image/jpeg;base64,pdfB-p3',
      ]);
    vi.mocked(compressImageFileToDataUrl).mockResolvedValue('data:image/jpeg;base64,imgC');

    render(<GmailAgentBridge />);

    await waitFor(() => {
      expect(gmailAgentService.submitPreparedEmail).toHaveBeenCalledTimes(1);
    });

    const submittedImages = vi.mocked(gmailAgentService.submitPreparedEmail).mock.calls[0]?.[2] ?? [];
    expect(submittedImages).toHaveLength(4);
    expect(submittedImages).toEqual([
      'data:image/jpeg;base64,imgC',
      'data:image/jpeg;base64,pdfA-p1',
      'data:image/jpeg;base64,pdfB-p1',
      'data:image/jpeg;base64,pdfA-p2',
    ]);
  });
});

function makeSummary(overrides: Partial<GmailProposalSummary> = {}): GmailProposalSummary {
  return {
    id: 'PRP-101',
    emailId: 'EML-101',
    gmailMessageId: 'gm-101',
    subject: 'Fwd: Commercial Invoice INV-2026-099 & BL',
    fromHeader: 'ops@mycompany.com',
    forwardedFrom: 'logistics@acme-supplier.com',
    receivedAt: '2026-12-03T08:00:00Z',
    proposalAction: 'CREATE_SHIPMENT',
    docCategory: 'COMMERCIAL_INVOICE',
    approvalStatus: 'PENDING_REVIEW',
    proposalSeq: 1,
    siblingCount: 1,
    appliedRuleCount: 0,
    matchedShipmentId: '',
    matchReason: '',
    resolvedSupplierId: 'SUP-001',
    resolvedSupplierName: 'Acme Logistics Pvt Ltd',
    extractedSupplier: 'Acme Logistics Pvt Ltd',
    invoiceNumber: 'INV-2026-099',
    blAwbNumber: 'BL-998877',
    hasMissingMasters: false,
    blockedReason: '',
    attachmentCount: 1,
    modelUsed: 'google/gemini-2.5-flash',
    createdAt: '2026-12-03T08:05:00Z',
    updatedAt: '2026-12-03T08:05:00Z',
    ...overrides,
  };
}

function makeDetail(overrides: Partial<GmailProposalDetail> = {}): GmailProposalDetail {
  const summary = overrides.summary ?? makeSummary();
  return {
    summary,
    snippet: 'Please find attached commercial invoice INV-2026-099',
    bodyText: 'Dear Team,\nPlease process invoice INV-2026-099 and BL BL-998877.',
    processingStatus: 'PROCESSED',
    errorMessage: '',
    extracted: {
      docCategory: summary.docCategory,
      supplierName: summary.extractedSupplier || 'Acme Logistics Pvt Ltd',
      goodsCategory: 'Electronics',
      incoterm: 'CIF',
      shipmentMode: 'Sea',
      shipmentType: 'FCL',
      status: 'in-transit',
      invoiceNumber: summary.invoiceNumber || 'INV-2026-099',
      invoiceDate: '2026-12-01',
      currency: 'USD',
      totalValue: 2500,
      blAwbNumber: summary.blAwbNumber || 'BL-998877',
      blAwbDate: '2026-12-02',
      vesselName: 'MSC AURORA',
      forwarderName: 'DHL Global',
      chaName: 'Apex CHA',
      doNumber: '',
      doReleaseDate: '',
      doStatus: 'PENDING',
      etd: '2026-12-02',
      eta: '2026-12-20',
      revisedEta: '',
      actualEtd: '2026-12-02',
      actualEta: '',
      grossWeightKg: 1200,
      containers: [{ containerNumber: 'MSCU1234567', containerSizeType: '40FT' }],
      lines: [
        {
          partNumber: 'PN-100',
          description: 'Microcontroller IC',
          unit: 'PCS',
          quantity: 100,
          unitPrice: 25,
          containerNumber: 'MSCU1234567',
          itemId: 'ITM-001',
          masterItemDescription: 'Microcontroller IC (Master)',
          masterUnit: 'PCS',
          hsnCode: '85423100',
          dutyPercent: 7.5,
          swsPercent: 10,
          igstPercent: 18,
          masterUnitPrice: 25,
          priceDiverged: false,
          matched: true,
        },
      ],
      notes: '',
      confidence: 'HIGH',
    },
    diff: {
      matchedShipmentId: '',
      matchedInvoiceNumber: '',
      matchedBlAwbNumber: '',
      matchedSupplierId: '',
      matchedSupplierName: '',
      fields: [],
      addContainers: [],
      invoiceAction: 'ADD_INVOICE',
      invoiceAlreadyExists: false,
      existingInvoiceId: '',
      existingInvoiceStatus: '',
      blockedReason: '',
    },
    missingMasters: {
      hasMissing: false,
      invoiceNumber: summary.invoiceNumber || 'INV-2026-099',
      missingSupplier: false,
      missingSupplierName: '',
      missingParts: [],
      message: '',
    },
    attachments: [
      {
        id: 'ATT-101',
        emailId: summary.emailId,
        filename: 'invoice.pdf',
        mimeType: 'application/pdf',
        sizeBytes: 24576,
        extractedText: 'Invoice INV-2026-099',
        prepStatus: 'READY',
        hasPayload: true,
        createdAt: '2026-12-03T08:01:00Z',
      },
    ],
    ...overrides,
  };
}

describe('GmailAgentPage Verify & Approve UI & Settings Drawer', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    eventListeners.clear();
    localStorage.clear();

    vi.mocked(securityService.getAuthSetupStatus).mockResolvedValue({
      needsSetup: false,
      adminUsername: 'admin',
      recoveryMode: false,
      totpEnabled: false,
    });
    vi.mocked(securityService.getMySession).mockResolvedValue({
      sessionId: 's1',
      userId: 'u1',
      username: 'manager',
      role: 'manager',
      permissions: ['data.read', 'data.write', 'backup.settings'],
      rememberMe: false,
      createdAt: '',
      lastActive: '',
      expiresAt: '',
    });

    vi.mocked(gmailAgentService.getOAuthStatus).mockResolvedValue({
      connected: true,
      hasClientConfig: true,
      usingDriveClient: true,
      accountEmail: 'imports@company.com',
      tokenExpiry: '2026-12-03T14:00:00Z',
      tokenStatus: 'valid',
    });
    vi.mocked(gmailAgentService.getConfig).mockResolvedValue({
      enabled: true,
      reuseDriveOAuthClient: true,
      allowedSenders: ['ops@company.com'],
      pollingIntervalMinutes: 15,
      lookbackDays: 7,
      aiProvider: '',
      aiModel: '',
      lastSyncAt: '2026-12-03T09:00:00Z',
      lastSyncStatus: 'SUCCESS',
      lastSyncError: '',
      lastSyncNewCount: 2,
    });
    vi.mocked(aiService.getSettings).mockResolvedValue({
      enabled: true,
      provider: 'openrouter',
      primaryModel: 'openrouter/free',
      fallbackModels: [],
      dailyCallLimit: 45,
      redactSensitiveData: true,
      hasApiKey: true,
      apiKeyHint: 'sk-or-••••1111',
      configuredProviders: {
        openrouter: 'sk-or-••••1111',
        google: 'AIza••••2222',
        anthropic: 'sk-ant-••••3333',
      },
      callsUsedToday: 4,
      quotaDateUtc: '2026-12-05',
    });
    vi.mocked(gmailAgentService.getPendingCount).mockResolvedValue({
      pendingReview: 1,
      needsMasterData: 0,
      needsActionTotal: 1,
      pendingPrepEmails: 0,
      approvedCount: 0,
      rejectedCount: 0,
      ignoredCount: 0,
      obsoleteCount: 0,
    });
    vi.mocked(gmailAgentService.listProposals).mockResolvedValue([]);
    vi.mocked(gmailAgentService.getProposalDetail).mockResolvedValue(makeDetail());
    vi.mocked(gmailAgentService.recheckMasters).mockResolvedValue(makeDetail());
    vi.mocked(gmailAgentService.approveProposal).mockResolvedValue(
      makeDetail({ summary: makeSummary({ approvalStatus: 'APPROVED' }) }),
    );
    vi.mocked(gmailAgentService.rejectProposal).mockResolvedValue(
      makeDetail({ summary: makeSummary({ approvalStatus: 'REJECTED' }) }),
    );
    vi.mocked(gmailAgentService.ignoreProposal).mockResolvedValue(
      makeDetail({ summary: makeSummary({ approvalStatus: 'IGNORED' }) }),
    );
    vi.mocked(gmailAgentService.saveConfig).mockImplementation(async (input) => ({
      ...input,
      lastSyncAt: '2026-12-03T09:00:00Z',
      lastSyncStatus: 'SUCCESS',
      lastSyncError: '',
      lastSyncNewCount: 2,
    }));
    vi.mocked(gmailAgentService.saveClientConfig).mockResolvedValue(undefined);
    vi.mocked(gmailAgentService.startOAuthFlow).mockResolvedValue('https://accounts.google.com/o/oauth2/v2/auth?state=st1');
    vi.mocked(gmailAgentService.testConnection).mockResolvedValue({
      connected: true,
      hasClientConfig: true,
      usingDriveClient: true,
      accountEmail: 'imports@company.com',
      tokenStatus: 'valid',
    });
    vi.mocked(gmailAgentService.disconnect).mockResolvedValue(undefined);
    vi.mocked(gmailAgentService.syncNow).mockResolvedValue({
      fetchedCount: 1,
      newEmailsCount: 1,
      skippedCount: 0,
      pendingPrepCount: 0,
      pendingAiCount: 0,
      processedCount: 1,
      errorCount: 0,
      syncedAt: '2026-12-03T10:00:00Z',
      errors: [],
    });

    vi.mocked(supplierService.list).mockResolvedValue({
      items: [
        {
          id: 'SUP-001',
          supplierName: 'Acme Logistics Pvt Ltd',
          shortName: 'ACME',
          country: 'China',
          email: '',
          phone: '',
          beneficiaryName: '',
          bankName: '',
          branch: '',
          bankAddress: '',
          accountNo: '',
          iban: '',
          swiftCode: '',
          isActive: true,
        },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });
    vi.mocked(optionsService.listAll).mockResolvedValue({});
  });

  function renderPage() {
    return render(
      <MemoryRouter>
        <AuthProvider>
          <GmailAgentPage />
        </AuthProvider>
      </MemoryRouter>,
    );
  }

  it('renders Missing Master Alert with missing Supplier & Part Number for Invoice No, disables Verify & Approve, and enables after Recheck Masters', async () => {
    const missingSummary = makeSummary({
      id: 'PRP-MISS-1',
      approvalStatus: 'NEEDS_MASTER_DATA',
      resolvedSupplierId: '',
      resolvedSupplierName: '',
      extractedSupplier: 'Unregistered Vendor Ltd',
      invoiceNumber: 'INV-2026-777',
      hasMissingMasters: true,
    });
    const missingDetail = makeDetail({
      summary: missingSummary,
      extracted: {
        ...makeDetail().extracted,
        supplierName: 'Unregistered Vendor Ltd',
        invoiceNumber: 'INV-2026-777',
        lines: [
          {
            partNumber: 'PN-999',
            description: 'Special Sensor',
            unit: 'PCS',
            quantity: 10,
            unitPrice: 45,
            itemId: '',
            hsnCode: '',
            matched: false,
          },
        ],
      },
      missingMasters: {
        hasMissing: true,
        invoiceNumber: 'INV-2026-777',
        missingSupplier: true,
        missingSupplierName: 'Unregistered Vendor Ltd',
        missingParts: [
          {
            partNumber: 'PN-999',
            description: 'Special Sensor',
            invoiceNumber: 'INV-2026-777',
          },
        ],
        message: 'Create missing masters before approving INV-2026-777',
      },
    });

    const clearedSummary = makeSummary({
      id: 'PRP-MISS-1',
      approvalStatus: 'PENDING_REVIEW',
      resolvedSupplierId: 'SUP-001',
      resolvedSupplierName: 'Acme Logistics Pvt Ltd',
      extractedSupplier: 'Unregistered Vendor Ltd',
      invoiceNumber: 'INV-2026-777',
      hasMissingMasters: false,
    });
    const clearedDetail = makeDetail({
      summary: clearedSummary,
      extracted: {
        ...makeDetail().extracted,
        invoiceNumber: 'INV-2026-777',
      },
    });

    vi.mocked(gmailAgentService.listProposals)
      .mockResolvedValueOnce([missingSummary])
      .mockResolvedValue([clearedSummary]);
    vi.mocked(gmailAgentService.getProposalDetail).mockResolvedValueOnce(missingDetail);
    vi.mocked(gmailAgentService.recheckMasters).mockResolvedValueOnce(clearedDetail);

    renderPage();

    const alert = await screen.findByRole('alert');
    expect(within(alert).getByText(/Missing Master Data/i)).toBeInTheDocument();
    expect(within(alert).getByText(/Unregistered Vendor Ltd/)).toBeInTheDocument();
    expect(within(alert).getByText(/PN-999/)).toBeInTheDocument();
    expect(within(alert).getByText(/INV-2026-777/)).toBeInTheDocument();

    const suppliersLink = within(alert).getByRole('link', { name: /Suppliers/i });
    expect(suppliersLink).toHaveAttribute('href', '/suppliers');
    const itemsLink = within(alert).getByRole('link', { name: /Item Master/i });
    expect(itemsLink).toHaveAttribute('href', '/items');

    const approveBtn = screen.getByRole('button', { name: /Verify & Approve/i });
    expect(approveBtn).toBeDisabled();

    fireEvent.click(within(alert).getByRole('button', { name: /Recheck Masters/i }));

    await waitFor(() => {
      expect(gmailAgentService.recheckMasters).toHaveBeenCalledWith('PRP-MISS-1');
    });

    await waitFor(() => {
      expect(screen.queryByText(/Missing Master Data/i)).not.toBeInTheDocument();
    });
    expect(screen.getByRole('button', { name: /Verify & Approve/i })).toBeEnabled();
  });

  it('displays Item Master HSN with "From Item Master — Invoice HSN ignored" notice and Draft invoice indicator', async () => {
    const summary = makeSummary({ id: 'PRP-HSN-1' });
    const detail = makeDetail({ summary });
    vi.mocked(gmailAgentService.listProposals).mockResolvedValue([summary]);
    vi.mocked(gmailAgentService.getProposalDetail).mockResolvedValue(detail);

    renderPage();

    await waitFor(() => {
      expect(screen.getAllByText(/From Item Master — Invoice HSN ignored/i).length).toBeGreaterThan(0);
    });
    expect(screen.getByText('85423100')).toBeInTheDocument();
    expect(screen.getByText(/saves as Draft/i)).toBeInTheDocument();
  });

  it('renders diff checkboxes on UPDATE_SHIPMENT proposal and submits selected fields plus Draft invoice flag to approveProposal', async () => {
    const updateSummary = makeSummary({
      id: 'PRP-UPD-1',
      proposalAction: 'UPDATE_SHIPMENT',
      docCategory: 'BL_DETAILS',
      matchedShipmentId: 'SHP-042',
      matchReason: 'Matched by Invoice Number INV-2026-099',
    });
    const updateDetail = makeDetail({
      summary: updateSummary,
      diff: {
        matchedShipmentId: 'SHP-042',
        matchedInvoiceNumber: 'INV-2026-099',
        matchedBlAwbNumber: 'OLD-BL-1',
        matchedSupplierId: 'SUP-001',
        matchedSupplierName: 'Acme Logistics Pvt Ltd',
        fields: [
          {
            field: 'vesselName',
            label: 'Vessel Name',
            oldValue: 'MV OLD',
            newValue: 'MSC AURORA',
            selected: true,
          },
          {
            field: 'revisedEta',
            label: 'Revised ETA',
            oldValue: '2026-12-15',
            newValue: '2026-12-22',
            selected: true,
          },
        ],
        addContainers: [{ containerNumber: 'MSCU1234567', containerSizeType: '40FT' }],
        invoiceAction: 'ADD_INVOICE',
        invoiceAlreadyExists: false,
        existingInvoiceId: '',
        existingInvoiceStatus: '',
        blockedReason: '',
      },
    });

    vi.mocked(gmailAgentService.listProposals).mockResolvedValue([updateSummary]);
    vi.mocked(gmailAgentService.getProposalDetail).mockResolvedValue(updateDetail);

    renderPage();

    await waitFor(() => {
      expect(screen.getByText(/Matched Shipment: SHP-042/i)).toBeInTheDocument();
    });

    const vesselCheckbox = screen.getByRole('checkbox', { name: /Vessel Name/i });
    const etaCheckbox = screen.getByRole('checkbox', { name: /Revised ETA/i });
    expect(vesselCheckbox).toBeChecked();
    expect(etaCheckbox).toBeChecked();

    fireEvent.click(etaCheckbox);
    expect(etaCheckbox).not.toBeChecked();

    const draftCheckbox = screen.getByRole('checkbox', { name: /Create Draft Invoice/i });
    expect(draftCheckbox).toBeChecked();

    fireEvent.click(screen.getByRole('button', { name: /Verify & Approve/i }));

    await waitFor(() => {
      expect(gmailAgentService.approveProposal).toHaveBeenCalledTimes(1);
    });

    const submitted = vi.mocked(gmailAgentService.approveProposal).mock.calls[0]?.[0];
    expect(submitted).toBeDefined();
    expect(submitted!.proposalId).toBe('PRP-UPD-1');
    expect(submitted!.selectedDiffFields).toEqual(['vesselName']);
    expect(submitted!.createDraftInvoice).toBe(true);
    expect(submitted!.supplierId).toBe('SUP-001');
  });

  it('restricts OAuth, sender, and polling edits in Settings drawer when user lacks backup.settings', async () => {
    vi.mocked(securityService.getMySession).mockResolvedValue({
      sessionId: 's2',
      userId: 'u2',
      username: 'operator',
      role: 'operator',
      permissions: ['data.read', 'data.write'],
      rememberMe: false,
      createdAt: '',
      lastActive: '',
      expiresAt: '',
    });

    renderPage();

    await waitFor(() => {
      expect(screen.getByText(/Connected: imports@company.com/i)).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: /Settings/i }));

    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByText(/Manager\+ permission \(backup\.settings\) required/i)).toBeInTheDocument();
    expect(within(dialog).getByLabelText(/Reuse Google Drive OAuth Client/i)).toBeDisabled();
    expect(within(dialog).getByRole('button', { name: /Test Connection/i })).toBeDisabled();
    expect(within(dialog).getByRole('button', { name: /Disconnect/i })).toBeDisabled();
    expect(within(dialog).getByPlaceholderText(/Add sender email or @domain\.com/i)).toBeDisabled();
    expect(within(dialog).getByRole('button', { name: /Save Settings/i })).toBeDisabled();
  });

  it('allows Manager+ users to manage sender chips, polling settings, and start Gmail OAuth', async () => {
    vi.mocked(gmailAgentService.getOAuthStatus).mockResolvedValue({
      connected: false,
      hasClientConfig: true,
      usingDriveClient: true,
      tokenStatus: 'disconnected',
    });

    renderPage();

    await waitFor(() => {
      expect(screen.getByText(/Not Connected/i)).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: /Settings/i }));

    const dialog = await screen.findByRole('dialog');
    const senderInput = within(dialog).getByPlaceholderText(/Add sender email or @domain\.com/i);
    fireEvent.change(senderInput, { target: { value: '@forwarder.com' } });
    fireEvent.click(within(dialog).getByRole('button', { name: /^Add$/i }));

    expect(within(dialog).getByRole('button', { name: 'Remove @forwarder.com' })).toBeInTheDocument();

    fireEvent.change(within(dialog).getByLabelText(/Lookback Days/i), { target: { value: '14' } });
    fireEvent.click(within(dialog).getByRole('button', { name: /Save Settings/i }));

    await waitFor(() => {
      expect(gmailAgentService.saveConfig).toHaveBeenCalledWith({
        enabled: true,
        reuseDriveOAuthClient: true,
        allowedSenders: ['ops@company.com', '@forwarder.com'],
        pollingIntervalMinutes: 15,
        lookbackDays: 14,
      });
    });

    fireEvent.click(within(dialog).getByRole('button', { name: /Connect Gmail/i }));
    await waitFor(() => {
      expect(gmailAgentService.startOAuthFlow).toHaveBeenCalledTimes(1);
      expect(openExternalURL).toHaveBeenCalledWith(
        'https://accounts.google.com/o/oauth2/v2/auth?state=st1',
      );
    });
  });

  it('displays Frozen / Reconciled BOE warning banner, disables Verify & Approve, and previews UNSUPPORTED .xls attachments', async () => {
    const blockedSummary = makeSummary({
      id: 'PRP-FRZ-1',
      proposalAction: 'UPDATE_SHIPMENT',
      matchedShipmentId: 'SHP-FROZEN',
      blockedReason: 'Shipment SHP-FROZEN is frozen or linked to a finalized BOE.',
    });
    const blockedDetail = makeDetail({
      summary: blockedSummary,
      diff: {
        matchedShipmentId: 'SHP-FROZEN',
        matchedInvoiceNumber: 'INV-2026-099',
        matchedBlAwbNumber: 'BL-998877',
        matchedSupplierId: 'SUP-001',
        matchedSupplierName: 'Acme Logistics Pvt Ltd',
        fields: [],
        addContainers: [],
        invoiceAction: 'NONE',
        invoiceAlreadyExists: true,
        existingInvoiceId: 'INV-009',
        existingInvoiceStatus: 'Finalized',
        blockedReason: 'Shipment SHP-FROZEN is frozen or linked to a finalized BOE.',
      },
      attachments: [
        {
          id: 'ATT-XLS-1',
          emailId: 'EML-101',
          filename: 'legacy_packing.xls',
          mimeType: 'application/vnd.ms-excel',
          sizeBytes: 12000,
          prepStatus: 'UNSUPPORTED',
          prepError: 'Legacy .xls binary format is unsupported',
          hasPayload: true,
          createdAt: '2026-12-03T08:01:00Z',
        },
      ],
    });

    vi.mocked(gmailAgentService.listProposals).mockResolvedValue([blockedSummary]);
    vi.mocked(gmailAgentService.getProposalDetail).mockResolvedValue(blockedDetail);
    vi.mocked(gmailAgentService.getAttachmentPayload).mockResolvedValue({
      id: 'ATT-XLS-1',
      emailId: 'EML-101',
      filename: 'legacy_packing.xls',
      mimeType: 'application/vnd.ms-excel',
      sizeBytes: 12000,
      base64Data: '',
      prepStatus: 'UNSUPPORTED',
      prepError: 'Legacy .xls binary format is unsupported',
    });

    renderPage();

    const alert = await screen.findByRole('alert');
    expect(within(alert).getByText(/Shipment Protected/i)).toBeInTheDocument();
    expect(
      within(alert).getByText(/Shipment SHP-FROZEN is frozen or linked to a finalized BOE\./i),
    ).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Verify & Approve/i })).toBeDisabled();

    const attachmentsTab = screen.getByRole('tab', { name: /Attachments/i });
    fireEvent.mouseDown(attachmentsTab, { button: 0 });
    fireEvent.click(attachmentsTab);
    const previewBtn = await screen.findByRole('button', { name: /Preview/i });
    fireEvent.click(previewBtn);

    await waitFor(() => {
      expect(gmailAgentService.getAttachmentPayload).toHaveBeenCalledWith('ATT-XLS-1');
    });
    expect(await screen.findByText(/Preview: legacy_packing\.xls/i)).toBeInTheDocument();
    expect(
      screen.getAllByText(/Legacy \.xls binary format is unsupported/i).length,
    ).toBeGreaterThanOrEqual(2);
  });

  it('supports Reject with reason and Ignore actions', async () => {
    const summary = makeSummary({ id: 'PRP-ACT-1' });
    const detail = makeDetail({ summary });
    vi.mocked(gmailAgentService.listProposals).mockResolvedValue([summary]);
    vi.mocked(gmailAgentService.getProposalDetail).mockResolvedValue(detail);

    renderPage();

    await waitFor(() => {
      expect(screen.getByRole('button', { name: /^Reject$/i })).toBeEnabled();
    });

    fireEvent.click(screen.getByRole('button', { name: /^Reject$/i }));
    const dialog = await screen.findByRole('dialog');
    fireEvent.change(within(dialog).getByPlaceholderText(/Optional rejection reason/i), {
      target: { value: 'Duplicate forwarded email' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: /Confirm Reject/i }));

    await waitFor(() => {
      expect(gmailAgentService.rejectProposal).toHaveBeenCalledWith(
        'PRP-ACT-1',
        'Duplicate forwarded email',
      );
    });

    fireEvent.click(screen.getByRole('button', { name: /^Ignore$/i }));
    await waitFor(() => {
      expect(gmailAgentService.ignoreProposal).toHaveBeenCalledWith('PRP-ACT-1');
    });
  });

  it('preserves cleared and decimal values in Qty and Unit Price inputs and submits parsed numbers on approve', async () => {
    const summary = makeSummary({ id: 'PRP-DEC-1' });
    const detail = makeDetail({ summary });
    vi.mocked(gmailAgentService.listProposals).mockResolvedValue([summary]);
    vi.mocked(gmailAgentService.getProposalDetail).mockResolvedValue(detail);

    renderPage();

    const qtyInput = (await screen.findByLabelText('Quantity line 1')) as HTMLInputElement;
    const priceInput = screen.getByLabelText('Unit Price line 1') as HTMLInputElement;

    fireEvent.change(qtyInput, { target: { value: '' } });
    expect(qtyInput.value).toBe('');

    fireEvent.change(priceInput, { target: { value: '' } });
    expect(priceInput.value).toBe('');

    fireEvent.change(qtyInput, { target: { value: '12.5' } });
    fireEvent.change(priceInput, { target: { value: '0.25' } });
    expect(qtyInput.value).toBe('12.5');
    expect(priceInput.value).toBe('0.25');
    expect(screen.getByText('3.13')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Verify & Approve/i }));

    await waitFor(() => {
      expect(gmailAgentService.approveProposal).toHaveBeenCalledTimes(1);
    });
    const submitted = vi.mocked(gmailAgentService.approveProposal).mock.calls[0]?.[0];
    expect(submitted?.invoiceLines[0]?.quantity).toBe(12.5);
    expect(submitted?.invoiceLines[0]?.unitPrice).toBe(0.25);
  });

  it('normalizes AI-extracted mode/type/status/container size, reads lookupOptions.categories, and preserves custom select values', async () => {
    vi.mocked(optionsService.listAll).mockResolvedValue({
      categories: [
        { value: 'Semiconductors', label: 'Semiconductors' },
        { value: 'Electronics', label: 'Electronics' },
      ],
    });

    const summary = makeSummary({ id: 'PRP-NORM-UI' });
    const baseDetail = makeDetail({ summary });
    const detail = makeDetail({
      summary,
      extracted: {
        ...baseDetail.extracted,
        goodsCategory: 'Custom Robotics',
        shipmentMode: 'AIR',
        shipmentType: 'AIR',
        status: 'In Transit',
        containers: [{ containerNumber: 'ONEU7654321', containerSizeType: '40HC' }],
      },
    });
    vi.mocked(gmailAgentService.listProposals).mockResolvedValue([summary]);
    vi.mocked(gmailAgentService.getProposalDetail).mockResolvedValue(detail);

    renderPage();

    const modeSelect = (await screen.findByLabelText('Mode')) as HTMLSelectElement;
    const typeSelect = screen.getByLabelText('Type') as HTMLSelectElement;
    const categorySelect = screen.getByLabelText('Category') as HTMLSelectElement;
    const statusSelect = screen.getByLabelText('Status') as HTMLSelectElement;
    const contSizeSelect = screen.getByLabelText('Container Size 1') as HTMLSelectElement;

    expect(modeSelect.value).toBe('Air');
    expect(typeSelect.value).toBe('Air Cargo');
    expect(statusSelect.value).toBe('in-transit');
    expect(contSizeSelect.value).toBe('40FT_HC');
    expect(categorySelect.value).toBe('Custom Robotics');
    expect(within(categorySelect).getByRole('option', { name: 'Semiconductors' })).toBeInTheDocument();
    expect(within(categorySelect).getByRole('option', { name: 'Custom Robotics' })).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Verify & Approve/i }));
    await waitFor(() => {
      expect(gmailAgentService.approveProposal).toHaveBeenCalledTimes(1);
    });
    const submitted = vi.mocked(gmailAgentService.approveProposal).mock.calls[0]?.[0];
    expect(submitted?.shipmentMode).toBe('Air');
    expect(submitted?.shipmentType).toBe('Air Cargo');
    expect(submitted?.status).toBe('in-transit');
    expect(submitted?.goodsCategory).toBe('Custom Robotics');
    expect(submitted?.containers?.[0]?.containerSizeType).toBe('40FT_HC');
  });

  it('renders Settings dialog with max-h-[90vh] overflow-y-auto scroll container', async () => {
    vi.mocked(gmailAgentService.listProposals).mockResolvedValue([]);
    renderPage();

    const settingsBtn = await screen.findByRole('button', { name: /Settings/i });
    fireEvent.click(settingsBtn);

    const dialog = await screen.findByRole('dialog');
    expect(dialog.className).toContain('max-h-[90vh]');
    expect(dialog.className).toContain('overflow-y-auto');
  });

  it('allows selecting an existing supplier and clicking Recheck Masters to clear Missing Supplier', async () => {
    const missingSupSummary = makeSummary({
      id: 'PRP-SUP-PICK',
      approvalStatus: 'NEEDS_MASTER_DATA',
      resolvedSupplierId: '',
      resolvedSupplierName: '',
      extractedSupplier: 'INZI Controls Co., Ltd.',
      invoiceNumber: 'INV-INZI-9',
      hasMissingMasters: true,
    });
    const missingSupDetail = makeDetail({
      summary: missingSupSummary,
      extracted: {
        ...makeDetail().extracted,
        supplierName: 'INZI Controls Co., Ltd.',
        invoiceNumber: 'INV-INZI-9',
      },
      missingMasters: {
        hasMissing: true,
        invoiceNumber: 'INV-INZI-9',
        missingSupplier: true,
        missingSupplierName: 'INZI Controls Co., Ltd.',
        missingParts: [],
        message: "Unavailable / not matched for Invoice INV-INZI-9: Supplier 'INZI Controls Co., Ltd.'",
      },
    });
    const clearedDetail = makeDetail({
      summary: {
        ...missingSupSummary,
        approvalStatus: 'PENDING_REVIEW',
        resolvedSupplierId: 'SUP-001',
        resolvedSupplierName: 'Acme Logistics Pvt Ltd',
        hasMissingMasters: false,
      },
      missingMasters: {
        hasMissing: false,
        invoiceNumber: 'INV-INZI-9',
        missingSupplier: false,
        missingSupplierName: '',
        missingParts: [],
        message: '',
      },
    });

    vi.mocked(gmailAgentService.listProposals).mockResolvedValue([missingSupSummary]);
    vi.mocked(gmailAgentService.getProposalDetail).mockResolvedValueOnce(missingSupDetail);
    vi.mocked(gmailAgentService.recheckMastersWithSupplier).mockResolvedValueOnce(clearedDetail);

    renderPage();

    const alert = await screen.findByRole('alert');
    expect(within(alert).getByText(/INZI Controls Co\., Ltd\./i)).toBeInTheDocument();

    const supplierTrigger = screen.getByRole('combobox', { name: 'Supplier' });
    fireEvent.click(supplierTrigger);
    const option = await screen.findByText(/Acme Logistics Pvt Ltd/i);
    fireEvent.click(option);

    fireEvent.click(within(alert).getByRole('button', { name: /Recheck Masters/i }));

    await waitFor(() => {
      expect(gmailAgentService.recheckMastersWithSupplier).toHaveBeenCalledWith('PRP-SUP-PICK', 'SUP-001');
    });

    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Verify & Approve/i })).toBeEnabled();
    });
  });

  it('triggers Re-Analyze AI and updates extracted Part Number and Invoice Value', async () => {
    const staleSummary = makeSummary({
      id: 'PRP-STALE-1',
      approvalStatus: 'NEEDS_MASTER_DATA',
      invoiceNumber: 'ICKK-CHEN261203',
      hasMissingMasters: true,
    });
    const staleDetail = makeDetail({
      summary: staleSummary,
      extracted: {
        ...makeDetail().extracted,
        invoiceNumber: 'ICKK-CHEN261203',
        totalValue: 0,
        lines: [
          {
            partNumber: '25630-04650',
            description: 'WTCA(KAPPA 1.0 JD,2PIN)',
            unit: 'NOS',
            quantity: 0,
            unitPrice: 0,
            matched: false,
            itemId: '',
            masterItemDescription: '',
            masterUnit: '',
            hsnCode: '',
            dutyPercent: 0,
            swsPercent: 0,
            igstPercent: 0,
            masterUnitPrice: 0,
            priceDiverged: false,
          },
        ],
      },
      missingMasters: {
        hasMissing: true,
        invoiceNumber: 'ICKK-CHEN261203',
        missingSupplier: false,
        missingSupplierName: '',
        missingParts: [{ partNumber: '25630-04650', description: 'WTCA', invoiceNumber: 'ICKK-CHEN261203' }],
        message: 'Missing part',
      },
    });
    const refreshedDetail = makeDetail({
      summary: {
        ...staleSummary,
        approvalStatus: 'PENDING_REVIEW',
        hasMissingMasters: false,
      },
      extracted: {
        ...makeDetail().extracted,
        invoiceNumber: 'ICKK-CHEN261203',
        totalValue: 47117.38,
        lines: [
          {
            partNumber: '56275361',
            description: 'WTCA(Kappa 1.0 JD,2pin;25630-04650)',
            unit: 'PCS',
            quantity: 2592,
            unitPrice: 18.178,
            matched: true,
            itemId: 'ITM-562',
            masterItemDescription: 'WTCA',
            masterUnit: 'PCS',
            hsnCode: '84818090',
            dutyPercent: 7.5,
            swsPercent: 10,
            igstPercent: 18,
            masterUnitPrice: 18.178,
            priceDiverged: false,
          },
        ],
      },
      missingMasters: {
        hasMissing: false,
        invoiceNumber: 'ICKK-CHEN261203',
        missingSupplier: false,
        missingSupplierName: '',
        missingParts: [],
        message: '',
      },
    });

    vi.mocked(gmailAgentService.listProposals).mockResolvedValue([staleSummary]);
    vi.mocked(gmailAgentService.getProposalDetail).mockResolvedValueOnce(staleDetail);
    vi.mocked(gmailAgentService.reAnalyzeProposal).mockResolvedValueOnce(refreshedDetail);

    renderPage();

    const invValInput = (await screen.findByLabelText('Invoice Value')) as HTMLInputElement;
    expect(invValInput.value).toBe('0');

    fireEvent.click(screen.getByRole('button', { name: /Re-Analyze AI/i }));

    await waitFor(() => {
      expect(gmailAgentService.reAnalyzeProposal).toHaveBeenCalledWith('PRP-STALE-1');
    });

    await waitFor(() => {
      expect((screen.getByLabelText('Invoice Value') as HTMLInputElement).value).toBe('47117.38');
      expect(screen.getByDisplayValue('56275361')).toBeInTheDocument();
    });
  });

  it('prioritizes Commercial Invoice PDFs ahead of BL and Packing List during GmailAgentBridge prep', async () => {
    vi.mocked(gmailAgentService.listPendingAttachmentPreps).mockResolvedValueOnce([
      {
        id: 'ATT-BL-1',
        emailId: 'EML-ORD',
        filename: 'HBL_LOGIBIN2612001.pdf',
        mimeType: 'application/pdf',
        sizeBytes: 1000,
        prepStatus: 'PENDING',
      },
      {
        id: 'ATT-PL-2',
        emailId: 'EML-ORD',
        filename: 'Packing_List.pdf',
        mimeType: 'application/pdf',
        sizeBytes: 1000,
        prepStatus: 'PENDING',
      },
      {
        id: 'ATT-OTH-3',
        emailId: 'EML-ORD',
        filename: 'COO_Certificate.pdf',
        mimeType: 'application/pdf',
        sizeBytes: 1000,
        prepStatus: 'PENDING',
      },
      {
        id: 'ATT-OTH-4',
        emailId: 'EML-ORD',
        filename: 'Insurance.pdf',
        mimeType: 'application/pdf',
        sizeBytes: 1000,
        prepStatus: 'PENDING',
      },
      {
        id: 'ATT-CI-5',
        emailId: 'EML-ORD',
        filename: 'Commercial_Invoice_ICKK.pdf',
        mimeType: 'application/pdf',
        sizeBytes: 1000,
        prepStatus: 'PENDING',
      },
    ]);

    vi.mocked(gmailAgentService.getAttachmentPayload).mockImplementation(async (attId: string) => ({
      id: attId,
      emailId: 'EML-ORD',
      filename: `${attId}.pdf`,
      mimeType: 'application/pdf',
      sizeBytes: 1000,
      base64Data: encodeBase64(`%PDF-${attId}`),
      prepStatus: 'PENDING',
    }));

    vi.mocked(extractTextFromPdf).mockResolvedValue('PDF text');
    vi.mocked(renderPdfPagesToDataUrls).mockImplementation(async (bytes) => {
      const text = new TextDecoder().decode(bytes as Uint8Array);
      return [`data:image/jpeg;base64,${text}`];
    });
    vi.mocked(gmailAgentService.submitPreparedEmail).mockResolvedValueOnce(makeDetail());

    render(<GmailAgentBridge />);

    await waitFor(() => {
      expect(gmailAgentService.submitPreparedEmail).toHaveBeenCalledTimes(1);
    });

    const call = vi.mocked(gmailAgentService.submitPreparedEmail).mock.calls[0];
    expect(call?.[1]?.[0]?.attachmentId).toBe('ATT-CI-5');
    expect(call?.[2]?.[0]).toContain('ATT-CI-5');
    expect(call?.[2]).toHaveLength(4);
  });

  it('toggles Review Queue visibility and expands shipment details pane to full width', async () => {
    const summary = makeSummary({ id: 'PRP-TOGGLE-1' });
    const detail = makeDetail({ summary });
    vi.mocked(gmailAgentService.listProposals).mockResolvedValue([summary]);
    vi.mocked(gmailAgentService.getProposalDetail).mockResolvedValue(detail);

    renderPage();

    expect(await screen.findByText('Review Queue')).toBeInTheDocument();
    const invValInput = (await screen.findByLabelText('Invoice Value')) as HTMLInputElement;
    expect(invValInput).toBeInTheDocument();

    const hideBtn = screen.getByRole('button', { name: /Hide Queue/i });
    fireEvent.click(hideBtn);

    expect(screen.queryByText('Review Queue')).not.toBeInTheDocument();
    expect(screen.getByLabelText('Invoice Value')).toBeInTheDocument();

    const showBtn = screen.getByRole('button', { name: /Show Queue \(1\)/i });
    fireEvent.click(showBtn);

    expect(screen.getByText('Review Queue')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Hide Queue/i })).toBeInTheDocument();
  });

  it('edits extracted Part Number and calls recheckMastersWithOverrides on Recheck Masters', async () => {
    const summary = makeSummary({
      id: 'PRP-EDIT-PART-1',
      approvalStatus: 'NEEDS_MASTER_DATA',
      resolvedSupplierId: 'SUP-001',
      hasMissingMasters: true,
    });
    const baseExtracted = makeDetail().extracted;
    const initialLine = {
      partNumber: 'WRONG-PART-99',
      description: 'Actuator Assy',
      unit: 'NOS',
      quantity: 10,
      unitPrice: 50,
      itemId: 'OLD-ITEM',
      hsnCode: '84818090',
      matched: false,
      dutyPercent: 7.5,
      swsPercent: 10,
      igstPercent: 18,
      masterItemDescription: '',
      masterUnit: '',
      masterUnitPrice: 0,
      priceDiverged: false,
    };
    const initialDetail = makeDetail({
      summary,
      extracted: {
        ...baseExtracted,
        supplierName: 'INZI CONTROLS CO.,LTD',
        invoiceNumber: 'INV-PART-1',
        currency: 'USD',
        totalValue: 500,
        containers: [],
        lines: [initialLine],
      },
      missingMasters: {
        hasMissing: true,
        invoiceNumber: 'INV-PART-1',
        missingSupplier: false,
        missingSupplierName: '',
        missingParts: [
          { partNumber: 'WRONG-PART-99', description: 'Actuator Assy', invoiceNumber: 'INV-PART-1' },
        ],
        message: '1 part number unmatched',
      },
    });
    const matchedDetail = makeDetail({
      summary: { ...summary, approvalStatus: 'PENDING_REVIEW', hasMissingMasters: false },
      extracted: {
        ...initialDetail.extracted,
        lines: [
          {
            ...initialLine,
            partNumber: 'CORRECT-PART-01',
            itemId: 'ITM-001',
            matched: true,
            masterItemDescription: 'Actuator Assy Master',
            masterUnit: 'NOS',
          },
        ],
      },
      missingMasters: {
        hasMissing: false,
        invoiceNumber: 'INV-PART-1',
        missingSupplier: false,
        missingSupplierName: '',
        missingParts: [],
        message: '',
      },
    });

    vi.mocked(gmailAgentService.listProposals).mockResolvedValue([summary]);
    vi.mocked(gmailAgentService.getProposalDetail).mockResolvedValueOnce(initialDetail);
    vi.mocked(gmailAgentService.recheckMastersWithOverrides).mockResolvedValueOnce(matchedDetail);

    renderPage();

    const partInput = (await screen.findByLabelText('Part Number line 1')) as HTMLInputElement;
    expect(partInput.value).toBe('WRONG-PART-99');

    fireEvent.change(partInput, { target: { value: 'CORRECT-PART-01' } });
    const recheckButtons = screen.getAllByRole('button', { name: /Recheck Masters/i });
    fireEvent.click(recheckButtons[recheckButtons.length - 1]!);

    await waitFor(() => {
      expect(gmailAgentService.recheckMastersWithOverrides).toHaveBeenCalledWith(
        'PRP-EDIT-PART-1',
        'SUP-001',
        [
          expect.objectContaining({
            itemId: '',
            partNumber: 'CORRECT-PART-01',
            quantity: 10,
            unitPrice: 50,
          }),
        ],
      );
    });

    expect(await screen.findByText('Master Matched')).toBeInTheDocument();
  });

  it('sends operator custom instructions to reAnalyzeProposalWithInstruction when provided', async () => {
    const summary = makeSummary({ id: 'PRP-INSTR-1', approvalStatus: 'PENDING_REVIEW' });
    const baseExtracted = makeDetail().extracted;
    const initialDetail = makeDetail({
      summary,
      extracted: {
        ...baseExtracted,
        supplierName: 'INZI CONTROLS',
        invoiceNumber: 'INV-INSTR-1',
        currency: 'KRW',
        totalValue: 0,
        containers: [],
        lines: [],
      },
    });
    const updatedDetail = makeDetail({
      summary,
      extracted: {
        ...initialDetail.extracted,
        currency: 'USD',
        totalValue: 12345.67,
      },
    });

    vi.mocked(gmailAgentService.listProposals).mockResolvedValue([summary]);
    vi.mocked(gmailAgentService.getProposalDetail).mockResolvedValueOnce(initialDetail);
    vi.mocked(gmailAgentService.reAnalyzeProposalWithInstruction).mockResolvedValueOnce(updatedDetail);

    renderPage();

    const instrInput = (await screen.findByLabelText('AI Re-Analyze Instructions')) as HTMLInputElement;
    fireEvent.change(instrInput, { target: { value: '  Currency is USD not KRW  ' } });
    fireEvent.click(screen.getByRole('button', { name: /Re-Analyze AI/i }));

    await waitFor(() => {
      expect(gmailAgentService.reAnalyzeProposalWithInstruction).toHaveBeenCalledWith(
        'PRP-INSTR-1',
        'Currency is USD not KRW',
      );
    });

    await waitFor(() => {
      expect((screen.getByLabelText('Invoice Value') as HTMLInputElement).value).toBe('12345.67');
    });
  });

  it('refreshes open proposal detail on gmail:proposals_updated unless action is reanalyze_queued', async () => {
    const summary = makeSummary({ id: 'PRP-LIVE-1', approvalStatus: 'PENDING_REVIEW' });
    const baseExtracted = makeDetail().extracted;
    const firstDetail = makeDetail({
      summary,
      extracted: {
        ...baseExtracted,
        supplierName: 'INZI',
        invoiceNumber: 'INV-LIVE-1',
        currency: 'USD',
        totalValue: 100,
        containers: [],
        lines: [],
      },
    });
    const secondDetail = makeDetail({
      summary,
      extracted: {
        ...firstDetail.extracted,
        totalValue: 9999.5,
      },
    });

    vi.mocked(gmailAgentService.listProposals).mockResolvedValue([summary]);
    vi.mocked(gmailAgentService.getProposalDetail)
      .mockResolvedValueOnce(firstDetail)
      .mockResolvedValueOnce(secondDetail);

    renderPage();

    expect(((await screen.findByLabelText('Invoice Value')) as HTMLInputElement).value).toBe('100');

    emitWailsEvent('gmail:proposals_updated', { proposalId: 'PRP-LIVE-1', action: 'reanalyze_queued' });
    expect(gmailAgentService.getProposalDetail).toHaveBeenCalledTimes(1);

    emitWailsEvent('gmail:proposals_updated', { proposalId: 'PRP-LIVE-1', action: 'reanalyzed' });

    await waitFor(() => {
      expect((screen.getByLabelText('Invoice Value') as HTMLInputElement).value).toBe('9999.5');
    });
  });

  it('displays active AI provider, lets manager switch Email AI Inbox provider in header & settings, and shows proposal modelUsed', async () => {
    const summary = makeSummary({
      id: 'PRP-AI-1',
      approvalStatus: 'PENDING_REVIEW',
      modelUsed: 'gemini-2.5-flash',
    });
    vi.mocked(gmailAgentService.listProposals).mockResolvedValue([summary]);
    vi.mocked(gmailAgentService.getProposalDetail).mockResolvedValue(makeDetail({ summary }));

    renderPage();

    expect(await screen.findByText(/Model:\s*gemini-2\.5-flash/i)).toBeInTheDocument();
    const headerSelect = screen.getByLabelText('Email AI Inbox Provider') as HTMLSelectElement;
    expect(headerSelect.value).toBe('global');

    // Quick-switch Email AI Inbox provider in header to Google Gemini
    fireEvent.change(headerSelect, { target: { value: 'google' } });

    await waitFor(() => {
      expect(gmailAgentService.saveConfig).toHaveBeenCalledWith(
        expect.objectContaining({
          aiProvider: 'google',
          aiModel: '',
        }),
      );
    });

    // Open Settings dialog and configure provider + custom model override
    fireEvent.click(screen.getByRole('button', { name: /^Settings$/i }));
    const dialog = await screen.findByRole('dialog');
    const settingsProviderSelect = within(dialog).getByLabelText('Email AI Provider') as HTMLSelectElement;
    fireEvent.change(settingsProviderSelect, { target: { value: 'anthropic' } });
    const modelInput = within(dialog).getByLabelText('Email AI Model Override') as HTMLInputElement;
    fireEvent.change(modelInput, { target: { value: 'claude-sonnet-4-20250514' } });
    fireEvent.click(within(dialog).getByRole('button', { name: /Save Settings/i }));

    await waitFor(() => {
      expect(gmailAgentService.saveConfig).toHaveBeenLastCalledWith(
        expect.objectContaining({
          aiProvider: 'anthropic',
          aiModel: 'claude-sonnet-4-20250514',
        }),
      );
    });
  });

  it('assigns all invoice lines to a single container in one shot inside Email AI Inbox', async () => {
    const summary = makeSummary({ id: 'PRP-CONT-BULK', approvalStatus: 'PENDING_REVIEW' });
    const baseExtracted = makeDetail().extracted;
    vi.mocked(gmailAgentService.listProposals).mockResolvedValue([summary]);
    vi.mocked(gmailAgentService.getProposalDetail).mockResolvedValue(
      makeDetail({
        summary,
        extracted: {
          ...baseExtracted,
          containers: [{ containerNumber: 'MSCU9998887', containerSizeType: '40FT' }],
          lines: [
            {
              partNumber: 'P-1',
              description: 'Part 1',
              unit: 'PCS',
              quantity: 5,
              unitPrice: 10,
              containerNumber: '',
              matched: true,
              itemId: 'ITM-1',
            },
            {
              partNumber: 'P-2',
              description: 'Part 2',
              unit: 'PCS',
              quantity: 5,
              unitPrice: 20,
              containerNumber: '',
              matched: true,
              itemId: 'ITM-2',
            },
          ],
        },
      }),
    );

    renderPage();

    const assignBtn = await screen.findByRole('button', { name: /Assign All Lines/i });
    fireEvent.click(assignBtn);

    expect((screen.getByLabelText('Container line 1') as HTMLInputElement).value).toBe('MSCU9998887');
    expect((screen.getByLabelText('Container line 2') as HTMLInputElement).value).toBe('MSCU9998887');
  });

  it('displays duplicate badge in queue and warning banner in detail pane when duplicateWarning is present', async () => {
    const summary = makeSummary({
      id: 'PRP-DUP-UI',
      approvalStatus: 'APPROVED',
      proposalAction: 'UPDATE_SHIPMENT',
      invoiceNumber: 'ICKK-CHEN261117',
      blAwbNumber: 'LOGIBIN2611005',
      duplicateWarning: 'Duplicate UPDATE_SHIPMENT: 2 proposals target INV ICKK-CHEN261117 / BL LOGIBIN2611005',
    });
    vi.mocked(gmailAgentService.listProposals).mockResolvedValue([summary]);
    vi.mocked(gmailAgentService.getProposalDetail).mockResolvedValue(
      makeDetail({
        summary,
        approvedShipmentId: 'SHP-088',
      }),
    );

    renderPage();

    expect(await screen.findByText('Duplicate')).toBeInTheDocument();
    expect(
      await screen.findByText(/Duplicate UPDATE_SHIPMENT: 2 proposals target INV ICKK-CHEN261117 \/ BL LOGIBIN2611005/i),
    ).toBeInTheDocument();
  });
});
