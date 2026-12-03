import { act, render, screen, waitFor } from '@testing-library/react';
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
    listPendingAttachmentPreps: vi.fn(),
    getAttachmentPayload: vi.fn(),
    submitPreparedEmail: vi.fn(),
    getPendingCount: vi.fn(),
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
  trimMemory: vi.fn().mockResolvedValue(undefined),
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

import { GmailAgentBridge } from '@/components/gmail/GmailAgentBridge';
import { AppShell } from '@/components/layout/AppShell';
import { AuthProvider } from '@/contexts/AuthContext';
import { extractTextFromPdf } from '@/lib/cbic-parser';
import { compressImageFileToDataUrl, renderPdfPagesToDataUrls } from '@/lib/document-ai';
import { gmailAgentService } from '@/services/gmail-agent-service';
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
          extractedText: '[Sheet: Packing List]\nPart No\tQty\nPN-100\t25',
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
      })
      .mockResolvedValueOnce({
        pendingReview: 4,
        needsMasterData: 1,
        needsActionTotal: 5,
        pendingPrepEmails: 0,
        approvedCount: 0,
        rejectedCount: 0,
        ignoredCount: 0,
      });

    render(
      <MemoryRouter>
        <AuthProvider>
          <AppShell />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByRole('link', { name: /Email AI Inbox/i })).toBeInTheDocument();
    });

    await waitFor(() => {
      expect(screen.getByText('3')).toBeInTheDocument();
    });

    act(() => {
      emitWailsEvent('gmail:proposals_updated', { proposalId: 'PROP-1' });
    });

    await waitFor(() => {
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
});
