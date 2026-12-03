import * as React from 'react';
import { Events } from '@wailsio/runtime';
import { useOptionalAuth } from '@/contexts/AuthContext';
import { extractTextFromPdf } from '@/lib/cbic-parser';
import { compressImageFileToDataUrl, renderPdfPagesToDataUrls } from '@/lib/document-ai';
import {
  gmailAgentService,
  type GmailPendingAttachment,
  type GmailPreparedAttachmentInput,
} from '@/services/gmail-agent-service';

const MAX_PDF_VISION_PAGES = 4;
const MAX_VISION_IMAGES_PER_EMAIL = 4;

function base64ToUint8Array(base64: string): Uint8Array {
  const cleaned = base64.replace(/\s+/g, '');
  if (!cleaned) {
    return new Uint8Array(0);
  }
  const binary = atob(cleaned);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) {
    bytes[i] = binary.charCodeAt(i);
  }
  return bytes;
}

function inferImageMimeType(filename: string, mimeType: string): string {
  const normalizedMime = mimeType.trim().toLowerCase();
  if (normalizedMime.startsWith('image/')) {
    return normalizedMime;
  }
  const lower = filename.toLowerCase();
  if (lower.endsWith('.jpg') || lower.endsWith('.jpeg')) return 'image/jpeg';
  if (lower.endsWith('.webp')) return 'image/webp';
  return 'image/png';
}

function formatExcelCellValue(cell: { text?: string; value?: unknown }): string {
  const value = cell.value;
  if (value === null || value === undefined) {
    return (cell.text ?? '').trim();
  }
  if (typeof value === 'string' || typeof value === 'number' || typeof value === 'boolean') {
    return String(value).trim();
  }
  if (value instanceof Date) {
    return value.toISOString().slice(0, 10);
  }
  if (typeof value === 'object') {
    const obj = value as {
      text?: string;
      result?: unknown;
      richText?: Array<{ text?: string }>;
    };
    if (Array.isArray(obj.richText)) {
      return obj.richText
        .map((part) => part.text ?? '')
        .join('')
        .trim();
    }
    if ('result' in obj && obj.result !== undefined && obj.result !== null) {
      return String(obj.result).trim();
    }
    if (typeof obj.text === 'string') {
      return obj.text.trim();
    }
  }
  return String(cell.text ?? value).trim();
}

async function extractTextFromXlsx(bytes: Uint8Array): Promise<string> {
  const excelMod = await import('exceljs');
  const WorkbookCtor =
    excelMod.default?.Workbook ??
    (excelMod as unknown as { Workbook?: typeof excelMod.default.Workbook }).Workbook;
  if (!WorkbookCtor) {
    throw new Error('ExcelJS Workbook constructor unavailable');
  }

  const workbook = new WorkbookCtor();
  const buffer = bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength);
  await workbook.xlsx.load(buffer as ArrayBuffer);

  const sheetSections: string[] = [];
  workbook.eachSheet((worksheet) => {
    const rows: string[] = [];
    worksheet.eachRow((row) => {
      const cells: string[] = [];
      row.eachCell({ includeEmpty: true }, (cell, colNumber) => {
        while (cells.length < colNumber - 1) {
          cells.push('');
        }
        cells[colNumber - 1] = formatExcelCellValue(
          cell as { text?: string; value?: unknown },
        );
      });
      while (cells.length > 0 && cells[cells.length - 1] === '') {
        cells.pop();
      }
      if (cells.some((c) => c !== '')) {
        rows.push(cells.join('\t'));
      }
    });

    if (rows.length > 0) {
      const sheetName = worksheet.name || 'Sheet';
      sheetSections.push(`[Sheet: ${sheetName}]\n${rows.join('\n')}`);
    }
  });

  return sheetSections.join('\n\n');
}

async function prepareSingleAttachment(
  att: GmailPendingAttachment,
): Promise<{
  prepared: GmailPreparedAttachmentInput;
  imageDataUrls: string[];
  kind: 'pdf' | 'image' | 'other';
}> {
  const payload = await gmailAgentService.getAttachmentPayload(att.id);
  const filename = payload.filename || att.filename || '';
  const mimeType = payload.mimeType || att.mimeType || '';
  const lowerName = filename.toLowerCase();
  const lowerMime = mimeType.toLowerCase();
  const bytes = base64ToUint8Array(payload.base64Data || '');

  const isPdf = lowerName.endsWith('.pdf') || lowerMime === 'application/pdf';
  if (isPdf) {
    let extractedText = '';
    try {
      extractedText = (await extractTextFromPdf(bytes.slice())).trim();
    } catch {
      extractedText = '';
    }

    let renderedPages: string[] = [];
    try {
      renderedPages = await renderPdfPagesToDataUrls(bytes.slice(), MAX_PDF_VISION_PAGES);
    } catch {
      renderedPages = [];
    }

    if (!extractedText && renderedPages.length === 0) {
      return {
        prepared: {
          attachmentId: att.id,
          extractedText: '',
          prepStatus: 'FAILED',
          prepError: 'Failed to extract PDF text or render pages',
        },
        imageDataUrls: [],
        kind: 'pdf',
      };
    }

    return {
      prepared: {
        attachmentId: att.id,
        extractedText,
        prepStatus: 'READY',
      },
      imageDataUrls: renderedPages,
      kind: 'pdf',
    };
  }

  const isXlsx =
    lowerName.endsWith('.xlsx') ||
    lowerMime === 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet';
  if (isXlsx) {
    try {
      const extractedText = await extractTextFromXlsx(bytes);
      return {
        prepared: {
          attachmentId: att.id,
          extractedText,
          prepStatus: 'READY',
        },
        imageDataUrls: [],
        kind: 'other',
      };
    } catch (err) {
      return {
        prepared: {
          attachmentId: att.id,
          extractedText: '',
          prepStatus: 'FAILED',
          prepError: err instanceof Error ? err.message : 'Failed to parse .xlsx workbook',
        },
        imageDataUrls: [],
        kind: 'other',
      };
    }
  }

  const isImage =
    lowerMime.startsWith('image/') || /\.(png|jpe?g|webp)$/i.test(lowerName);
  if (isImage) {
    try {
      const resolvedMime = inferImageMimeType(filename, mimeType);
      const copy = new Uint8Array(bytes.byteLength);
      copy.set(bytes);
      const file = new File([copy], filename || 'attachment.png', { type: resolvedMime });
      const dataUrl = await compressImageFileToDataUrl(file);
      return {
        prepared: {
          attachmentId: att.id,
          extractedText: '',
          prepStatus: 'READY',
        },
        imageDataUrls: dataUrl ? [dataUrl] : [],
        kind: 'image',
      };
    } catch (err) {
      return {
        prepared: {
          attachmentId: att.id,
          extractedText: '',
          prepStatus: 'FAILED',
          prepError: err instanceof Error ? err.message : 'Failed to compress image attachment',
        },
        imageDataUrls: [],
        kind: 'image',
      };
    }
  }

  return {
    prepared: {
      attachmentId: att.id,
      extractedText: '',
      prepStatus: 'UNSUPPORTED',
      prepError: `Unsupported attachment type: ${mimeType || filename || 'unknown'}`,
    },
    imageDataUrls: [],
    kind: 'other',
  };
}

function attachmentPriorityScore(filename: string): number {
  const lower = filename.trim().toLowerCase();
  if (
    lower.includes('invoice') ||
    lower.includes('inv') ||
    lower.includes('commercial') ||
    lower.includes('proforma') ||
    lower.includes('_ci') ||
    lower.startsWith('ci_') ||
    lower.startsWith('ci-') ||
    lower.includes(' ci')
  ) {
    return 0;
  }
  if (
    lower.includes('bl') ||
    lower.includes('hbl') ||
    lower.includes('mbl') ||
    lower.includes('awb') ||
    lower.includes('lading') ||
    lower.includes('waybill')
  ) {
    return 1;
  }
  return 2;
}

function capEmailVisionImages(standaloneImages: string[], pdfPageLists: string[][]): string[] {
  const capped: string[] = [];
  for (const img of standaloneImages) {
    if (capped.length >= MAX_VISION_IMAGES_PER_EMAIL) {
      return capped;
    }
    capped.push(img);
  }
  const maxPages = pdfPageLists.reduce((max, list) => Math.max(max, list.length), 0);
  for (let pageIdx = 0; pageIdx < maxPages; pageIdx++) {
    for (const pages of pdfPageLists) {
      const page = pages[pageIdx];
      if (page) {
        if (capped.length >= MAX_VISION_IMAGES_PER_EMAIL) {
          return capped;
        }
        capped.push(page);
      }
    }
  }
  return capped;
}

/**
 * Headless background bridge mounted in AppShell that listens for gmail:prep_needed
 * Wails events and prepares pending PDF, .xlsx, and image attachments locally.
 */
export function GmailAgentBridge(): null {
  const auth = useOptionalAuth();
  const mountedRef = React.useRef(true);
  const inFlightRef = React.useRef(false);
  const rerunRequestedRef = React.useRef(false);

  const canProcess =
    auth === null || (Boolean(auth.session) && auth.hasPermission('data.write'));

  const runPendingPrep = React.useCallback(async () => {
    if (!mountedRef.current || !canProcess) {
      return;
    }
    if (inFlightRef.current) {
      rerunRequestedRef.current = true;
      return;
    }

    inFlightRef.current = true;
    try {
      do {
        rerunRequestedRef.current = false;
        const pending = await gmailAgentService.listPendingAttachmentPreps();
        if (!mountedRef.current || !Array.isArray(pending) || pending.length === 0) {
          break;
        }

        const byEmail = new Map<string, GmailPendingAttachment[]>();
        for (const item of pending) {
          const list = byEmail.get(item.emailId);
          if (list) {
            list.push(item);
          } else {
            byEmail.set(item.emailId, [item]);
          }
        }

        for (const [emailId, attachments] of byEmail.entries()) {
          if (!mountedRef.current) {
            return;
          }

          const preparedList: GmailPreparedAttachmentInput[] = [];
          const standaloneImages: string[] = [];
          const pdfPageLists: string[][] = [];

          const sortedAttachments = [...attachments].sort(
            (a, b) => attachmentPriorityScore(a.filename) - attachmentPriorityScore(b.filename),
          );

          for (const att of sortedAttachments) {
            if (!mountedRef.current) {
              return;
            }
            try {
              const result = await prepareSingleAttachment(att);
              preparedList.push(result.prepared);
              if (result.imageDataUrls.length > 0) {
                if (result.kind === 'image') {
                  standaloneImages.push(...result.imageDataUrls);
                } else {
                  pdfPageLists.push(result.imageDataUrls);
                }
              }
            } catch (err) {
              preparedList.push({
                attachmentId: att.id,
                extractedText: '',
                prepStatus: 'FAILED',
                prepError: err instanceof Error ? err.message : 'Attachment preparation failed',
              });
            }
          }

          const imageDataUrls = capEmailVisionImages(standaloneImages, pdfPageLists);

          if (!mountedRef.current) {
            return;
          }

          try {
            await gmailAgentService.submitPreparedEmail(emailId, preparedList, imageDataUrls);
          } catch (err) {
            console.error(`GmailAgentBridge failed to submit email ${emailId}:`, err);
          }
        }
      } while (mountedRef.current && rerunRequestedRef.current);
    } catch (err) {
      console.error('GmailAgentBridge queue error:', err);
    } finally {
      inFlightRef.current = false;
    }
  }, [canProcess]);

  React.useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  React.useEffect(() => {
    if (!canProcess) {
      return;
    }

    void runPendingPrep();

    let unlisten: (() => void) | undefined;
    try {
      unlisten = Events.On('gmail:prep_needed', () => {
        void runPendingPrep();
      });
    } catch {
      // Ignore if Wails runtime event bus is unavailable in non-Wails contexts.
    }

    return () => {
      try {
        unlisten?.();
      } catch {
        // Ignore cleanup errors.
      }
    };
  }, [canProcess, runPendingPrep]);

  return null;
}
