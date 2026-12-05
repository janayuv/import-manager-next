import { extractTextFromPdf } from '@/lib/cbic-parser';
import { extractStructuredCsv, extractStructuredXlsx } from '@/lib/excel-extractor';

export interface PreparedDocumentPayload {
  text: string;
  imageDataUrls: string[];
  fileName: string;
}

const MAX_IMAGE_WIDTH = 1400;
const JPEG_QUALITY = 0.85;

function canvasToJpegDataUrl(canvas: HTMLCanvasElement): string {
  return canvas.toDataURL('image/jpeg', JPEG_QUALITY);
}

export async function compressImageFileToDataUrl(file: File): Promise<string> {
  const rawUrl = await new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result ?? ''));
    reader.onerror = () => reject(new Error('Failed to read image file'));
    reader.readAsDataURL(file);
  });

  if (typeof document === 'undefined') {
    return rawUrl;
  }

  return new Promise<string>((resolve) => {
    const img = new Image();
    img.onload = () => {
      const scale = img.width > MAX_IMAGE_WIDTH ? MAX_IMAGE_WIDTH / img.width : 1;
      const targetW = Math.max(1, Math.round(img.width * scale));
      const targetH = Math.max(1, Math.round(img.height * scale));
      const canvas = document.createElement('canvas');
      canvas.width = targetW;
      canvas.height = targetH;
      const ctx = canvas.getContext('2d');
      if (!ctx) {
        resolve(rawUrl);
        return;
      }
      ctx.fillStyle = '#ffffff';
      ctx.fillRect(0, 0, targetW, targetH);
      ctx.drawImage(img, 0, 0, targetW, targetH);
      resolve(canvasToJpegDataUrl(canvas));
    };
    img.onerror = () => resolve(rawUrl);
    img.src = rawUrl;
  });
}

export async function renderPdfPagesToDataUrls(
  data: ArrayBuffer | Uint8Array,
  maxPages = 2,
): Promise<string[]> {
  if (typeof document === 'undefined') {
    return [];
  }
  const pdfjsLib = await import('pdfjs-dist');
  if (typeof window !== 'undefined' && !pdfjsLib.GlobalWorkerOptions.workerSrc) {
    try {
      pdfjsLib.GlobalWorkerOptions.workerSrc = new URL(
        'pdfjs-dist/build/pdf.worker.min.mjs',
        import.meta.url,
      ).toString();
    } catch {
      // Ignore in test environments
    }
  }

  const doc = await pdfjsLib.getDocument({ data, useSystemFonts: true }).promise;
  const pageLimit = Math.min(maxPages, doc.numPages);
  const urls: string[] = [];

  for (let i = 1; i <= pageLimit; i++) {
    const page = await doc.getPage(i);
    const baseViewport = page.getViewport({ scale: 1 });
    const scale = Math.min(2, Math.max(1, MAX_IMAGE_WIDTH / Math.max(1, baseViewport.width)));
    const viewport = page.getViewport({ scale });
    const canvas = document.createElement('canvas');
    canvas.width = Math.round(viewport.width);
    canvas.height = Math.round(viewport.height);
    const ctx = canvas.getContext('2d');
    if (!ctx) continue;
    await page.render({ canvasContext: ctx, viewport, canvas }).promise;
    urls.push(canvasToJpegDataUrl(canvas));
  }
  return urls;
}

export interface PdfTextSpan {
  str: string;
  transform?: number[];
}

/**
 * Groups PDF text spans into visual horizontal rows sorted top-to-bottom (Y descending)
 * and left-to-right (X ascending), skipping 90-degree rotated margin labels.
 */
export function groupPdfItemsByLayout(items: PdfTextSpan[], rowTolerance = 3.5): string {
  interface PlacedSpan {
    str: string;
    x: number;
    y: number;
  }
  const spans: PlacedSpan[] = [];

  for (const item of items) {
    const text = (item.str ?? '').trim();
    if (!text) continue;
    const t = item.transform;
    if (!t || t.length < 6) {
      spans.push({ str: text, x: 0, y: 0 });
      continue;
    }
    const skew1 = Math.abs(t[1] ?? 0);
    const skew2 = Math.abs(t[2] ?? 0);
    // Skip vertically rotated table sidebar labels (e.g. A. ITEM DETAILS, B. ITEM DUTY).
    if (skew1 > 0.3 || skew2 > 0.3) {
      continue;
    }
    spans.push({
      str: text,
      x: Number(t[4] ?? 0),
      y: Number(t[5] ?? 0),
    });
  }

  // Sort top-to-bottom first so row bucketing is deterministic regardless of PDF stream order.
  spans.sort((a, b) => b.y - a.y || a.x - b.x);

  const rows: { anchorY: number; items: PlacedSpan[] }[] = [];
  for (const sp of spans) {
    const lastRow = rows[rows.length - 1];
    if (lastRow && Math.abs(sp.y - lastRow.anchorY) <= rowTolerance) {
      lastRow.items.push(sp);
    } else {
      rows.push({ anchorY: sp.y, items: [sp] });
    }
  }

  return rows
    .map((r) =>
      r.items
        .sort((a, b) => a.x - b.x)
        .map((it) => it.str)
        .join(' ')
        .replace(/\s+/g, ' ')
        .trim(),
    )
    .filter(Boolean)
    .join('\n');
}

export async function extractLayoutTextFromPdf(data: ArrayBuffer | Uint8Array): Promise<string> {
  const pdfjsLib = await import('pdfjs-dist');
  if (typeof window !== 'undefined' && !pdfjsLib.GlobalWorkerOptions.workerSrc) {
    try {
      pdfjsLib.GlobalWorkerOptions.workerSrc = new URL(
        'pdfjs-dist/build/pdf.worker.min.mjs',
        import.meta.url,
      ).toString();
    } catch {
      // Ignore in test environments
    }
  }

  const doc = await pdfjsLib.getDocument({ data, useSystemFonts: true }).promise;
  const pageTexts: string[] = [];
  for (let i = 1; i <= doc.numPages; i++) {
    const page = await doc.getPage(i);
    const content = await page.getTextContent();
    const spans = (content.items as unknown[]).filter(
      (it): it is PdfTextSpan => typeof it === 'object' && it !== null && 'str' in it,
    );
    const pageText = groupPdfItemsByLayout(spans);
    if (pageText) {
      pageTexts.push(pageText);
    }
  }
  return pageTexts.join('\n');
}

/**
 * Prepares a PDF, Excel (.xlsx/.xlsm), CSV, or image file for AI text/vision extraction.
 * PDFs extract embedded text and optionally render up to 2 pages as compressed JPEGs for vision models.
 * Spreadsheets extract structured headers, cleaned tables, and totals directly.
 */
export async function prepareDocumentForAI(
  file: File,
  options: { includePdfVision?: boolean; sortByLayout?: boolean } = {},
): Promise<PreparedDocumentPayload> {
  if (file.size > 15 * 1024 * 1024) {
    throw new Error('File exceeds 15 MB limit');
  }
  const lowerName = file.name.toLowerCase();
  const isPdf = file.type === 'application/pdf' || lowerName.endsWith('.pdf');
  const isXlsx =
    lowerName.endsWith('.xlsx') ||
    lowerName.endsWith('.xlsm') ||
    file.type === 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet';
  const isCsv =
    lowerName.endsWith('.csv') ||
    lowerName.endsWith('.tsv') ||
    file.type === 'text/csv';
  const isImage =
    file.type.startsWith('image/') ||
    /\.(png|jpe?g|webp)$/i.test(lowerName);

  if (!isPdf && !isXlsx && !isCsv && !isImage) {
    throw new Error('Supported formats: PDF, XLSX, CSV, PNG, JPG, JPEG, WEBP');
  }

  if (isImage) {
    const imgUrl = await compressImageFileToDataUrl(file);
    return {
      text: '',
      imageDataUrls: [imgUrl],
      fileName: file.name,
    };
  }

  if (isXlsx) {
    const buffer = await file.arrayBuffer();
    const extracted = await extractStructuredXlsx(new Uint8Array(buffer));
    return {
      text: extracted.formattedText,
      imageDataUrls: [],
      fileName: file.name,
    };
  }

  if (isCsv) {
    const rawCsv = await file.text();
    const extracted = extractStructuredCsv(rawCsv, file.name);
    return {
      text: extracted.formattedText,
      imageDataUrls: [],
      fileName: file.name,
    };
  }

  const buffer = await file.arrayBuffer();
  let extractedText = '';
  try {
    extractedText = options.sortByLayout
      ? (await extractLayoutTextFromPdf(buffer.slice(0))).trim()
      : (await extractTextFromPdf(buffer.slice(0))).trim();
  } catch {
    extractedText = '';
  }

  const shouldRenderVision = options.includePdfVision ?? extractedText.length < 120;
  let imageDataUrls: string[] = [];
  if (shouldRenderVision) {
    try {
      imageDataUrls = await renderPdfPagesToDataUrls(buffer.slice(0), 2);
    } catch {
      imageDataUrls = [];
    }
  }

  return {
    text: extractedText,
    imageDataUrls,
    fileName: file.name,
  };
}
