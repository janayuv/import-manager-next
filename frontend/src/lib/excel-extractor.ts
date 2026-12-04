import Papa from 'papaparse';

export interface ExtractedExcelLine {
  partNumber: string;
  alternatePartNumber?: string;
  description: string;
  unit: string;
  quantity: number;
  unitPrice: number;
  amount: number;
}

export interface ExtractedExcelSummary {
  supplierName: string;
  invoiceNumber: string;
  invoiceDate: string;
  currency: string;
  incoterm: string;
  shipmentMode: string;
  shipmentType: string;
  blAwbNumber: string;
  blAwbDate: string;
  vesselName: string;
  etd: string;
  eta: string;
  grossWeightKg: number;
  totalValue: number;
  containers: Array<{ containerNumber: string; containerSizeType: string }>;
  lines: ExtractedExcelLine[];
}

export interface ExtractedExcelResult {
  formattedText: string;
  summary: ExtractedExcelSummary;
  sheetCount: number;
}

interface GridCell {
  text: string;
  num: number | null;
  numFmt: string;
  isDate: boolean;
}

interface MergeRange {
  top: number; // 0-based row in filtered visible rows? No, 1-based worksheet coords initially
  left: number;
  bottom: number;
  right: number;
}

type ColumnRole =
  | 'serialNo'
  | 'supplierPartNo'
  | 'customerPartNo'
  | 'partNo'
  | 'description'
  | 'hsCode'
  | 'origin'
  | 'qty'
  | 'unit'
  | 'unitPrice'
  | 'amount'
  | 'netWeight'
  | 'grossWeight'
  | 'pallet'
  | 'cbm'
  | 'dimension'
  | 'vessel'
  | 'voyage'
  | 'etd'
  | 'eta'
  | 'container'
  | 'unknown';

interface TableHeaderInfo {
  headerStartRow: number;
  headerEndRow: number;
  colStart: number;
  colEnd: number;
  headers: string[];
  roles: ColumnRole[];
  currencyHint: string;
  kind: 'INVOICE' | 'PACKING' | 'SHIPPING' | 'OTHER';
}

const ISO_CURRENCIES = new Set([
  'USD',
  'EUR',
  'GBP',
  'INR',
  'JPY',
  'KRW',
  'CNY',
  'RMB',
  'SGD',
  'AED',
  'CHF',
  'AUD',
  'CAD',
  'THB',
  'MYR',
  'VND',
  'TWD',
  'HKD',
]);

const INCOTERMS = ['EXW', 'FCA', 'FAS', 'FOB', 'CFR', 'CIF', 'CPT', 'CIP', 'DAP', 'DPU', 'DDP'];

const CONTAINER_REGEX = /\b([A-Z]{4}\d{7})\b/g;

function emptySummary(): ExtractedExcelSummary {
  return {
    supplierName: '',
    invoiceNumber: '',
    invoiceDate: '',
    currency: '',
    incoterm: '',
    shipmentMode: '',
    shipmentType: '',
    blAwbNumber: '',
    blAwbDate: '',
    vesselName: '',
    etd: '',
    eta: '',
    grossWeightKg: 0,
    totalValue: 0,
    containers: [],
    lines: [],
  };
}

export function cleanNumericPrecision(n: number): number {
  if (!Number.isFinite(n)) return 0;
  if (Math.abs(n) < 1e-12) return 0;
  return Number(n.toPrecision(12));
}

export function formatCleanNumber(n: number, maxDecimals = 6): string {
  const cleaned = cleanNumericPrecision(n);
  if (Number.isInteger(cleaned)) {
    return String(cleaned);
  }
  const factor = Math.pow(10, maxDecimals);
  const rounded = Math.round(cleaned * factor) / factor;
  return String(rounded);
}

function formatDateUTC(d: Date): string {
  if (Number.isNaN(d.getTime())) return '';
  const year = d.getUTCFullYear();
  // Excel uses 1899-12-30/31 for pure time values; skip invalid epoch dates
  if (year < 1970 || year > 2100) return '';
  const month = String(d.getUTCMonth() + 1).padStart(2, '0');
  const day = String(d.getUTCDate()).padStart(2, '0');
  return `${year}-${month}-${day}`;
}

function normalizeWhitespace(s: string): string {
  return s
    .replace(/\u00a0/g, ' ')
    .replace(/[\r\n]+/g, ' ')
    .replace(/\s+/g, ' ')
    .trim();
}

function normalizeCellDateText(raw: string): string {
  const trimmed = normalizeWhitespace(raw);
  if (!trimmed) return '';
  // YYYY-MM-DD or YYYY/MM/DD or YYYY.MM.DD
  let m = trimmed.match(/\b(20\d{2})[-/.](\d{1,2})[-/.](\d{1,2})\b/);
  if (m) {
    const [, y, mo, d] = m;
    const month = Number(mo);
    const day = Number(d);
    if (month >= 1 && month <= 12 && day >= 1 && day <= 31) {
      return `${y}-${String(month).padStart(2, '0')}-${String(day).padStart(2, '0')}`;
    }
  }
  // DD-MM-YYYY or DD/MM/YYYY or DD.MM.YYYY
  m = trimmed.match(/\b(\d{1,2})[-/.](\d{1,2})[-/.](20\d{2})\b/);
  if (m) {
    const [, first, second, y] = m;
    const n1 = Number(first);
    const n2 = Number(second);
    let day = n1;
    let month = n2;
    if (n2 > 12 && n1 <= 12) {
      month = n1;
      day = n2;
    }
    if (month >= 1 && month <= 12 && day >= 1 && day <= 31) {
      return `${y}-${String(month).padStart(2, '0')}-${String(day).padStart(2, '0')}`;
    }
  }
  // DD-MMM-YYYY or DD MMM YYYY (e.g. 15-Sep-2026)
  m = trimmed.match(/\b(\d{1,2})[\s\-/.]([A-Za-z]{3,9})[\s\-/.](20\d{2})\b/);
  if (m && m[2]) {
    const day = Number(m[1]);
    const month = parseMonthName(m[2]);
    const y = m[3];
    if (month > 0 && day >= 1 && day <= 31) {
      return `${y}-${String(month).padStart(2, '0')}-${String(day).padStart(2, '0')}`;
    }
  }
  // MMM DD, YYYY (e.g. Sep 15, 2026)
  m = trimmed.match(/\b([A-Za-z]{3,9})\s+(\d{1,2}),?\s+(20\d{2})\b/);
  if (m && m[1]) {
    const month = parseMonthName(m[1]);
    const day = Number(m[2]);
    const y = m[3];
    if (month > 0 && day >= 1 && day <= 31) {
      return `${y}-${String(month).padStart(2, '0')}-${String(day).padStart(2, '0')}`;
    }
  }
  return '';
}

function parseMonthName(raw: string): number {
  const map: Record<string, number> = {
    jan: 1,
    january: 1,
    feb: 2,
    february: 2,
    mar: 3,
    march: 3,
    apr: 4,
    april: 4,
    may: 5,
    jun: 6,
    june: 6,
    jul: 7,
    july: 7,
    aug: 8,
    august: 8,
    sep: 9,
    sept: 9,
    september: 9,
    oct: 10,
    october: 10,
    nov: 11,
    november: 11,
    dec: 12,
    december: 12,
  };
  return map[raw.trim().toLowerCase()] ?? 0;
}

export function detectCurrency(text: string, numFmt = ''): string {
  const combined = `${text} ${numFmt}`;
  const upper = combined.toUpperCase();
  const isoMatch = upper.match(
    /\b(USD|EUR|GBP|INR|JPY|KRW|CNY|RMB|SGD|AED|CHF|AUD|CAD|THB|MYR|VND|TWD|HKD)\b/,
  );
  if (isoMatch && isoMatch[1]) {
    return isoMatch[1] === 'RMB' ? 'CNY' : isoMatch[1];
  }
  if (combined.includes('€')) return 'EUR';
  if (combined.includes('£')) return 'GBP';
  if (combined.includes('₹')) return 'INR';
  if (combined.includes('₩')) return 'KRW';
  if (upper.includes('US$') || combined.includes('$')) return 'USD';
  if (combined.includes('¥')) return 'JPY';
  return '';
}

export function parseFlexibleNumber(raw: string): number | null {
  const trimmed = normalizeWhitespace(raw);
  if (!trimmed || trimmed === '-' || trimmed === '—' || trimmed === 'N/A' || trimmed === 'NaN') {
    return null;
  }
  // Strip leading/trailing currency symbols or ISO codes (including prefixed US$, S$, Rs., etc.)
  let s = trimmed
    .replace(/(?:US|U\.S\.|CA|AU|SG|HK|NT|NZ|S)\s*\$/gi, '')
    .replace(/\b(USD|EUR|GBP|INR|JPY|KRW|CNY|RMB|SGD|AED|CHF|AUD|CAD|THB|MYR|VND|TWD|HKD|WON|YEN)\b/gi, '')
    .replace(/\bRS\.?\s*/gi, '')
    .replace(/[$€£₹₩¥]/g, '')
    .trim();
  if (!s) return null;

  // Reject if non-numeric letters remain (except scientific notation e/E)
  if (/[a-df-zA-DF-Z]/.test(s)) {
    return null;
  }

  // Handle accounting negatives like (123.45)
  let negative = false;
  if (s.startsWith('(') && s.endsWith(')')) {
    negative = true;
    s = s.slice(1, -1).trim();
  }

  // Handle European format like 1.234,56 vs US/Indian 1,234.56
  if (/^\d{1,3}(\.\d{3})+,\d{1,4}$/.test(s)) {
    s = s.replace(/\./g, '').replace(',', '.');
  } else if (/^\d+,\d{1,2}$/.test(s) && !s.includes('.')) {
    s = s.replace(',', '.');
  } else {
    s = s.replace(/,/g, '');
  }

  s = s.replace(/\s+/g, '');
  if (!/^[-+]?\d*\.?\d+(?:[eE][-+]?\d+)?$/.test(s)) {
    return null;
  }
  const val = Number(s);
  if (!Number.isFinite(val)) return null;
  return cleanNumericPrecision(negative ? -val : val);
}

function unwrapExcelValue(
  rawVal: unknown,
  fallbackText: string,
  numFmt: string,
): { text: string; num: number | null; isDate: boolean } {
  if (rawVal === null || rawVal === undefined) {
    const cleanFallback = normalizeWhitespace(fallbackText);
    return {
      text: cleanFallback,
      num: parseFlexibleNumber(cleanFallback),
      isDate: false,
    };
  }
  if (typeof rawVal === 'number') {
    const cleaned = cleanNumericPrecision(rawVal);
    return {
      text: formatCleanNumber(cleaned),
      num: cleaned,
      isDate: false,
    };
  }
  if (typeof rawVal === 'boolean') {
    return { text: rawVal ? 'TRUE' : 'FALSE', num: null, isDate: false };
  }
  if (typeof rawVal === 'string') {
    const clean = normalizeWhitespace(rawVal);
    return { text: clean, num: parseFlexibleNumber(clean), isDate: false };
  }
  if (rawVal instanceof Date) {
    const iso = formatDateUTC(rawVal);
    return { text: iso || normalizeWhitespace(fallbackText), num: null, isDate: Boolean(iso) };
  }
  if (typeof rawVal === 'object') {
    const obj = rawVal as {
      text?: unknown;
      result?: unknown;
      formula?: unknown;
      sharedFormula?: unknown;
      error?: unknown;
      richText?: Array<{ text?: string }>;
      hyperlink?: string;
    };
    if ('error' in obj && obj.error !== undefined && obj.result === undefined) {
      return { text: '', num: null, isDate: false };
    }
    if (Array.isArray(obj.richText)) {
      const joined = normalizeWhitespace(obj.richText.map((p) => p.text ?? '').join(''));
      return { text: joined, num: parseFlexibleNumber(joined), isDate: false };
    }
    if ('result' in obj && obj.result !== undefined && obj.result !== null) {
      return unwrapExcelValue(obj.result, fallbackText, numFmt);
    }
    if (typeof obj.text === 'string') {
      const clean = normalizeWhitespace(obj.text);
      return { text: clean, num: parseFlexibleNumber(clean), isDate: false };
    }
    if ('formula' in obj || 'sharedFormula' in obj) {
      const cleanFallback = normalizeWhitespace(fallbackText);
      if (cleanFallback && !cleanFallback.startsWith('[object')) {
        return { text: cleanFallback, num: parseFlexibleNumber(cleanFallback), isDate: false };
      }
      return { text: '', num: null, isDate: false };
    }
  }
  const clean = normalizeWhitespace(fallbackText || String(rawVal));
  if (clean === '[object Object]') {
    return { text: '', num: null, isDate: false };
  }
  return { text: clean, num: parseFlexibleNumber(clean), isDate: false };
}

function parseCellRef(ref: string): { row: number; col: number } | null {
  const m = ref.trim().toUpperCase().match(/^([A-Z]+)(\d+)$/);
  if (!m || !m[1] || !m[2]) return null;
  let col = 0;
  const colStr = m[1];
  for (let i = 0; i < colStr.length; i++) {
    col = col * 26 + (colStr.charCodeAt(i) - 64);
  }
  return { row: Number(m[2]), col };
}

function parseMergeRef(rangeStr: string): MergeRange | null {
  const parts = rangeStr.split(':');
  if (parts.length !== 2 || !parts[0] || !parts[1]) return null;
  const start = parseCellRef(parts[0]);
  const end = parseCellRef(parts[1]);
  if (!start || !end) return null;
  return {
    top: Math.min(start.row, end.row),
    left: Math.min(start.col, end.col),
    bottom: Math.max(start.row, end.row),
    right: Math.max(start.col, end.col),
  };
}

function tryEvaluateSimpleFormula(
  formula: string,
  cellNumLookup: (row1: number, col1: number) => number | null,
  visited: Set<string>,
): number | null {
  const f = formula.trim().replace(/^=/, '').toUpperCase();
  if (!f) return null;

  // SUM(A1:A10)
  const sumMatch = f.match(/^SUM\(\s*\$?([A-Z]+)\$?(\d+)\s*:\s*\$?([A-Z]+)\$?(\d+)\s*\)$/);
  if (sumMatch) {
    const start = parseCellRef(`${sumMatch[1]}${sumMatch[2]}`);
    const end = parseCellRef(`${sumMatch[3]}${sumMatch[4]}`);
    if (!start || !end) return null;
    const r1 = Math.min(start.row, end.row);
    const r2 = Math.max(start.row, end.row);
    const c1 = Math.min(start.col, end.col);
    const c2 = Math.max(start.col, end.col);
    if ((r2 - r1 + 1) * (c2 - c1 + 1) > 2000) return null;
    let total = 0;
    let any = false;
    for (let r = r1; r <= r2; r++) {
      for (let c = c1; c <= c2; c++) {
        const v = cellNumLookup(r, c);
        if (v !== null) {
          total += v;
          any = true;
        }
      }
    }
    return any ? cleanNumericPrecision(total) : null;
  }

  // Simple binary arithmetic: A1*B1, A1+B1, A1-B1, A1/B1 (also supports ROUND(..., n))
  let inner = f;
  let roundDecimals: number | null = null;
  const roundMatch = f.match(/^ROUND\((.+),\s*(\d+)\)$/);
  if (roundMatch && roundMatch[1]) {
    inner = roundMatch[1].trim();
    roundDecimals = Number(roundMatch[2]);
  }
  const binMatch = inner.match(/^\$?([A-Z]+)\$?(\d+)\s*([+\-*/])\s*\$?([A-Z]+)\$?(\d+)$/);
  if (binMatch) {
    const leftRef = parseCellRef(`${binMatch[1]}${binMatch[2]}`);
    const rightRef = parseCellRef(`${binMatch[4]}${binMatch[5]}`);
    if (!leftRef || !rightRef) return null;
    const keyL = `${leftRef.row}:${leftRef.col}`;
    const keyR = `${rightRef.row}:${rightRef.col}`;
    if (visited.has(keyL) || visited.has(keyR)) return null;
    const a = cellNumLookup(leftRef.row, leftRef.col);
    const b = cellNumLookup(rightRef.row, rightRef.col);
    if (a === null || b === null) return null;
    let res: number;
    switch (binMatch[3]) {
      case '+':
        res = a + b;
        break;
      case '-':
        res = a - b;
        break;
      case '*':
        res = a * b;
        break;
      case '/':
        if (b === 0) return null;
        res = a / b;
        break;
      default:
        return null;
    }
    if (roundDecimals !== null) {
      const factor = Math.pow(10, roundDecimals);
      res = Math.round(res * factor) / factor;
    }
    return cleanNumericPrecision(res);
  }
  return null;
}

interface WorksheetLike {
  name?: string;
  state?: string;
  model?: { merges?: string[] };
  getColumn?: (col: number) => { hidden?: boolean } | undefined;
  eachRow: (
    cb: (
      row: {
        hidden?: boolean;
        eachCell: (
          opts: { includeEmpty: boolean },
          cellCb: (
            cell: { text?: string; value?: unknown; numFmt?: string; isMerged?: boolean; master?: unknown },
            colNumber: number,
          ) => void,
        ) => void;
      },
      rowNumber: number,
    ) => void,
  ) => void;
}

interface RawWorksheetGrid {
  sheetName: string;
  rows: GridCell[][];
  merges: MergeRange[]; // mapped to filtered 0-based grid coordinates
}

function buildWorksheetGrid(ws: WorksheetLike): RawWorksheetGrid {
  const rowMap = new Map<
    number,
    Map<number, { cell: GridCell; formula: string }>
  >();
  let maxOrigRow = 0;
  let maxOrigCol = 0;
  const visibleOrigRows = new Set<number>();

  ws.eachRow((row, rowNumber) => {
    if (row.hidden === true) return;
    const rowIdx = rowNumber || visibleOrigRows.size + 1;
    visibleOrigRows.add(rowIdx);
    if (rowIdx > maxOrigRow) maxOrigRow = rowIdx;

    const colMap = new Map<number, { cell: GridCell; formula: string }>();
    row.eachCell({ includeEmpty: true }, (rawCell, colNumber) => {
      if (ws.getColumn?.(colNumber)?.hidden === true) return;
      if (colNumber > maxOrigCol) maxOrigCol = colNumber;

      // ExcelJS repeats the master cell's value/text on every slave cell of a merged range;
      // clear slave cells so merged headers/descriptions aren't duplicated across columns.
      if (rawCell.isMerged === true && rawCell.master !== undefined && rawCell.master !== rawCell) {
        colMap.set(colNumber, {
          cell: { text: '', num: null, numFmt: '', isDate: false },
          formula: '',
        });
        return;
      }

      const numFmt = typeof rawCell.numFmt === 'string' ? rawCell.numFmt : '';
      const fallbackText = typeof rawCell.text === 'string' ? rawCell.text : '';
      const unwrapped = unwrapExcelValue(rawCell.value, fallbackText, numFmt);
      let formula = '';
      if (
        rawCell.value &&
        typeof rawCell.value === 'object' &&
        'formula' in (rawCell.value as Record<string, unknown>) &&
        typeof (rawCell.value as { formula?: unknown }).formula === 'string' &&
        (rawCell.value as { result?: unknown }).result === undefined
      ) {
        formula = (rawCell.value as { formula: string }).formula;
      }

      colMap.set(colNumber, {
        cell: {
          text: unwrapped.text,
          num: unwrapped.num,
          numFmt,
          isDate: unwrapped.isDate,
        },
        formula,
      });
    });

    if (colMap.size > 0) {
      rowMap.set(rowIdx, colMap);
    }
  });

  // Evaluate simple uncached formulas if needed
  const evalCache = new Map<string, number | null>();
  const visited = new Set<string>();
  const lookupNum = (r1: number, c1: number): number | null => {
    const key = `${r1}:${c1}`;
    if (evalCache.has(key)) return evalCache.get(key) ?? null;
    const entry = rowMap.get(r1)?.get(c1);
    if (!entry) return null;
    if (entry.cell.num !== null) {
      evalCache.set(key, entry.cell.num);
      return entry.cell.num;
    }
    if (entry.formula && !visited.has(key)) {
      visited.add(key);
      const computed = tryEvaluateSimpleFormula(entry.formula, lookupNum, visited);
      visited.delete(key);
      if (computed !== null) {
        entry.cell.num = computed;
        entry.cell.text = formatCleanNumber(computed);
      }
      evalCache.set(key, computed);
      return computed;
    }
    evalCache.set(key, null);
    return null;
  };

  for (const [r, colMap] of rowMap.entries()) {
    for (const [c, entry] of colMap.entries()) {
      if (entry.formula && entry.cell.num === null) {
        lookupNum(r, c);
      }
    }
  }

  // Build ordered visible column list (preserving gaps inside visible ranges, trimming trailing empties)
  const visibleCols: number[] = [];
  for (let c = 1; c <= maxOrigCol; c++) {
    if (ws.getColumn?.(c)?.hidden === true) continue;
    visibleCols.push(c);
  }
  const origColToIdx = new Map<number, number>();
  visibleCols.forEach((origC, idx) => origColToIdx.set(origC, idx));

  const sortedOrigRows = [...rowMap.keys()].sort((a, b) => a - b);
  const origRowToIdx = new Map<number, number>();
  const rows: GridCell[][] = [];

  for (const origR of sortedOrigRows) {
    const colMap = rowMap.get(origR)!;
    const rowCells: GridCell[] = visibleCols.map((origC) => {
      const entry = colMap.get(origC);
      return entry
        ? entry.cell
        : { text: '', num: null, numFmt: '', isDate: false };
    });
    // Trim trailing empty cells on a copy check; keep uniform width later per panel
    if (rowCells.some((cell) => cell.text !== '')) {
      origRowToIdx.set(origR, rows.length);
      rows.push(rowCells);
    }
  }

  const merges: MergeRange[] = [];
  const rawMerges = ws.model?.merges;
  if (Array.isArray(rawMerges)) {
    for (const mStr of rawMerges) {
      const mr = parseMergeRef(mStr);
      if (!mr) continue;
      // Find mapped 0-based start/end
      let top = -1;
      let bottom = -1;
      for (let r = mr.top; r <= mr.bottom; r++) {
        const idx = origRowToIdx.get(r);
        if (idx !== undefined) {
          if (top === -1) top = idx;
          bottom = idx;
        }
      }
      let left = -1;
      let right = -1;
      for (let c = mr.left; c <= mr.right; c++) {
        const idx = origColToIdx.get(c);
        if (idx !== undefined) {
          if (left === -1) left = idx;
          right = idx;
        }
      }
      if (top >= 0 && bottom >= top && left >= 0 && right >= left) {
        merges.push({ top, left, bottom, right });
      }
    }
  }

  return {
    sheetName: normalizeWhitespace(ws.name || 'Sheet') || 'Sheet',
    rows,
    merges,
  };
}

function classifyHeaderCell(rawLabel: string): ColumnRole {
  const s = normalizeWhitespace(rawLabel)
    .toLowerCase()
    .replace(/[._:()[\]]/g, ' ')
    .replace(/\s+/g, ' ')
    .trim();
  if (!s) return 'unknown';

  // Skip obvious BOM/costing columns
  if (
    s.includes('capa') ||
    s.includes('필요') ||
    s.includes('소요') ||
    s.includes('운반비') ||
    s.includes('박스당') ||
    s.includes('적재')
  ) {
    return 'unknown';
  }

  if (
    s === 'no' ||
    s === 'sr' ||
    s === 'sr no' ||
    s === 'sl' ||
    s === 'sl no' ||
    s === 's no' ||
    s === 'sno' ||
    s === 'seq' ||
    s === 'line' ||
    s === 'line no' ||
    s === '#'
  ) {
    return 'serialNo';
  }
  if (s.includes('hs code') || s.includes('hsn') || s.includes('tariff') || s.includes('cth') || s === 'hs' || s === 'hs no') {
    return 'hsCode';
  }
  if (s === 'origin' || s.includes('country of origin') || s === 'coo' || s.includes('원산지')) {
    return 'origin';
  }
  if (
    s.includes('customer part') ||
    s.includes('buyer part') ||
    s.includes('client part') ||
    s.includes('cust part') ||
    s.includes('customer pn') ||
    s.includes('도번')
  ) {
    return 'customerPartNo';
  }
  if (
    s.includes('supplier part') ||
    s.includes('vendor part') ||
    s.includes('maker part') ||
    s.includes('inzi part') ||
    s.includes('inzi pn') ||
    s.includes('mfg part') ||
    s.includes('oem part')
  ) {
    return 'supplierPartNo';
  }
  if (
    s.includes('part no') ||
    s.includes('part number') ||
    s.includes('part #') ||
    s === 'p/n' ||
    s === 'pn' ||
    s.includes('item code') ||
    s.includes('material code') ||
    s.includes('material no') ||
    s.includes('product code') ||
    s === 'sku' ||
    s.includes('art no') ||
    s.includes('article no') ||
    s.includes('catalog no') ||
    s.includes('model no') ||
    s.includes('품번') ||
    s.includes('자재코드')
  ) {
    return 'partNo';
  }
  if (
    s.includes('description') ||
    s.includes('goods') ||
    s.includes('particulars') ||
    s.includes('commodity') ||
    s.includes('item name') ||
    s.includes('product name') ||
    s === 'desc' ||
    s.includes('품명')
  ) {
    return 'description';
  }
  if (
    s.includes('unit price') ||
    s.includes('u/price') ||
    s.includes('u price') ||
    s === 'u/p' ||
    s === 'up' ||
    s.includes('price/unit') ||
    s.includes('price per unit') ||
    s.includes('unit rate') ||
    s.includes('unit value') ||
    s.includes('unit cost') ||
    s === 'price' ||
    /^price\s+[a-z]{3}$/.test(s) ||
    s === 'rate' ||
    s.includes('fob price') ||
    s.includes('cif price') ||
    s.includes('단가')
  ) {
    return 'unitPrice';
  }
  if (
    s.includes('amount') ||
    s.includes('total price') ||
    s.includes('total value') ||
    s.includes('total amount') ||
    s.includes('line total') ||
    s.includes('ext price') ||
    s.includes('extended price') ||
    s.includes('fob value') ||
    s.includes('cif value') ||
    s === 'total' ||
    /^total\s+[a-z]{3}$/.test(s) ||
    s === 'value' ||
    /^value\s+[a-z]{3}$/.test(s) ||
    s === 'amt' ||
    /^amt\s+[a-z]{3}$/.test(s) ||
    s.includes('금액')
  ) {
    return 'amount';
  }
  if (
    /\bqty\b/.test(s) ||
    /\bq'ty\b/.test(s) ||
    s.includes('quantity') ||
    s === '수량' ||
    s.includes('수량')
  ) {
    return 'qty';
  }
  if (s === 'unit' || s === 'uom' || s === 'u/m' || s === 'unit uom' || s.includes('qty unit') || s === '단위') {
    return 'unit';
  }
  if (s.includes('n w') || s === 'nw' || s.includes('net weight') || s.includes('net wt')) {
    return 'netWeight';
  }
  if (s.includes('g w') || s === 'gw' || s.includes('gross weight') || s.includes('gross wt')) {
    return 'grossWeight';
  }
  if (s === 'plt' || s.includes('pallet')) return 'pallet';
  if (s === 'cbm' || s.includes('volume')) return 'cbm';
  if (s.includes('dimension')) return 'dimension';
  if (s.includes('vessel')) return 'vessel';
  if (s.includes('voy')) return 'voyage';
  if (s === 'etd' || s.includes('sailing')) return 'etd';
  if (s === 'eta' || s.includes('arrival')) return 'eta';
  if (s.includes('container')) return 'container';
  return 'unknown';
}

function isHeaderContinuationToken(text: string): boolean {
  const s = normalizeWhitespace(text).toLowerCase();
  if (!s) return true;
  if (ISO_CURRENCIES.has(s.toUpperCase())) return true;
  return /^(part\s*no\.?|\(.*\)|qty|q'ty|unit|kg|kgs|mm|cbm|pcs|nos|ea|w|l|h|no\.?|amount|price|code|origin|gw|nw)$/i.test(
    s,
  );
}

function rowLooksLikeDataStart(row: GridCell[], colStart: number, colEnd: number): boolean {
  let numCount = 0;
  let hasAlpha = false;
  for (let c = colStart; c <= colEnd; c++) {
    const cell = row[c];
    if (!cell || !cell.text) continue;
    if (cell.num !== null) numCount++;
    else if (/[a-zA-Z가-힣]{3,}/.test(cell.text)) hasAlpha = true;
  }
  return numCount >= 2 && hasAlpha;
}

function detectHorizontalSplits(
  rows: GridCell[][],
  rowStart: number,
  rowEnd: number,
  merges: MergeRange[],
): Array<{ colStart: number; colEnd: number; title: string }> {
  const maxCols = rows.reduce((m, r) => Math.max(m, r.length), 0);
  if (maxCols === 0) return [];

  // Look for a header row in [rowStart..rowEnd] where core table roles repeat horizontally
  const anchorCols: number[] = [];
  for (let r = rowStart; r <= rowEnd; r++) {
    const row = rows[r];
    if (!row) continue;

    // Look ahead 1 row for merged/2-row headers
    const nextRow = r + 1 <= rowEnd ? rows[r + 1] : undefined;
    const rolesInRow: Array<{ col: number; role: ColumnRole; text: string }> = [];

    for (let c = 0; c < row.length; c++) {
      const t1 = row[c]?.text ?? '';
      const t2 = nextRow?.[c]?.text ?? '';
      const role1 = classifyHeaderCell(t1);
      const combinedRole = t1 && t2 ? classifyHeaderCell(`${t1} ${t2}`) : role1;
      const role = role1 !== 'unknown' ? role1 : combinedRole;
      if (role !== 'unknown') {
        rolesInRow.push({ col: c, role, text: t1 });
      }
    }

    if (rolesInRow.length < 4) continue;

    const serialCols = rolesInRow.filter((x) => x.role === 'serialNo').map((x) => x.col);
    const descCols = rolesInRow.filter((x) => x.role === 'description').map((x) => x.col);

    if (serialCols.length >= 2) {
      for (const sc of serialCols) {
        if (!anchorCols.includes(sc)) anchorCols.push(sc);
      }
      break;
    }
    if (descCols.length >= 2) {
      for (const dc of descCols) {
        const startCol = dc > 0 && rolesInRow.some((x) => x.col === dc - 1 && x.role === 'serialNo') ? dc - 1 : dc;
        if (!anchorCols.includes(startCol)) anchorCols.push(startCol);
      }
      break;
    }
  }

  // Filter anchorCols that are at least 3 columns apart
  anchorCols.sort((a, b) => a - b);
  const splitStarts: number[] = [];
  for (const col of anchorCols) {
    const prevSplit = splitStarts[splitStarts.length - 1];
    if (prevSplit === undefined || col - prevSplit >= 3) {
      splitStarts.push(col);
    }
  }

  if (splitStarts.length <= 1) {
    return [{ colStart: 0, colEnd: maxCols - 1, title: '' }];
  }

  // First panel starts at 0 so left metadata columns are included
  splitStarts[0] = 0;

  const panels: Array<{ colStart: number; colEnd: number; title: string }> = [];
  for (let i = 0; i < splitStarts.length; i++) {
    const colStart = splitStarts[i] ?? 0;
    const nextStart = splitStarts[i + 1];
    const colEnd = nextStart !== undefined ? nextStart - 1 : maxCols - 1;
    // Look for a panel banner title in rows [rowStart .. rowStart + 6]
    let title = '';
    for (let r = rowStart; r <= Math.min(rowEnd, rowStart + 6); r++) {
      const row = rows[r];
      if (!row) continue;
      for (let c = colStart; c <= Math.min(colEnd, colStart + 4); c++) {
        const val = row[c]?.text ?? '';
        if (
          /^(commercial\s+invoice|tax\s+invoice|proforma\s+invoice|packing\s+list|packing\s+slip)$/i.test(
            val,
          )
        ) {
          title = val;
          break;
        }
      }
      if (title) break;
    }
    // Also check horizontal merge titles
    if (!title) {
      for (const m of merges) {
        if (m.top >= rowStart && m.top <= rowStart + 6 && m.left >= colStart && m.left <= colStart + 4) {
          const val = rows[m.top]?.[m.left]?.text ?? '';
          if (/invoice|packing/i.test(val)) {
            title = val;
            break;
          }
        }
      }
    }
    panels.push({ colStart, colEnd, title });
  }
  return panels;
}

function resolveMergedLabel(
  rows: GridCell[][],
  merges: MergeRange[],
  r: number,
  c: number,
  colStart: number,
  colEnd: number,
): string {
  const direct = rows[r]?.[c]?.text ?? '';
  if (direct) return direct;
  for (const m of merges) {
    if (r >= m.top && r <= m.bottom && c >= m.left && c <= m.right) {
      if (m.left >= colStart && m.left <= colEnd) {
        return rows[m.top]?.[m.left]?.text ?? '';
      }
    }
  }
  return '';
}

function detectTablesInPanel(
  rows: GridCell[][],
  merges: MergeRange[],
  rowStart: number,
  rowEnd: number,
  colStart: number,
  colEnd: number,
): TableHeaderInfo[] {
  const tables: TableHeaderInfo[] = [];
  let r = rowStart;

  while (r <= rowEnd) {
    const row = rows[r];
    if (!row) {
      r++;
      continue;
    }

    // Check if row r (optionally combined with r+1) forms a table header
    let roleCount = 0;
    let hasInvoiceSignal = false;
    let hasPackingSignal = false;
    let hasShippingSignal = false;
    let bomPenalty = 0;

    for (let c = colStart; c <= colEnd; c++) {
      const t1 = resolveMergedLabel(rows, merges, r, c, colStart, colEnd);
      if (!t1) continue;
      const lower = t1.toLowerCase();
      if (
        lower.includes('capa') ||
        lower.includes('필요댓수') ||
        lower.includes('소요량') ||
        lower.includes('운반비') ||
        lower.includes('박스당')
      ) {
        bomPenalty++;
      }
      const r1 = classifyHeaderCell(t1);
      const t2 = r + 1 <= rowEnd ? (rows[r + 1]?.[c]?.text ?? '') : '';
      const r2 = t1 && t2 ? classifyHeaderCell(`${t1} ${t2}`) : 'unknown';
      const role = r1 !== 'unknown' ? r1 : r2;
      if (role !== 'unknown') {
        roleCount++;
        if (role === 'unitPrice' || role === 'amount') hasInvoiceSignal = true;
        if (role === 'netWeight' || role === 'grossWeight' || role === 'pallet' || role === 'cbm' || role === 'dimension') {
          hasPackingSignal = true;
        }
        if (role === 'vessel' || role === 'voyage' || role === 'etd' || role === 'eta' || role === 'container') {
          hasShippingSignal = true;
        }
      }
    }

    if (roleCount >= 2 && (hasShippingSignal || (roleCount >= 3 && (hasInvoiceSignal || hasPackingSignal)) || roleCount >= 4)) {
      let headerEndRow = r;
      // Check if r+1 is a header continuation row (not a data row!)
      const nextRow = rows[r + 1];
      if (nextRow && !rowLooksLikeDataStart(nextRow, colStart, colEnd)) {
        let contSignals = 0;
        let nonEmpty = 0;
        for (let c = colStart; c <= colEnd; c++) {
          const val = rows[r + 1]?.[c]?.text ?? '';
          if (!val) continue;
          nonEmpty++;
          if (isHeaderContinuationToken(val) || classifyHeaderCell(val) !== 'unknown') {
            contSignals++;
          }
        }
        if (nonEmpty > 0 && contSignals >= Math.ceil(nonEmpty * 0.6)) {
          headerEndRow = r + 1;
        }
      }

      const headers: string[] = [];
      const roles: ColumnRole[] = [];
      let currencyHint = '';

      for (let c = colStart; c <= colEnd; c++) {
        const parts: string[] = [];
        for (let hr = r; hr <= headerEndRow; hr++) {
          const txt =
            hr === r
              ? resolveMergedLabel(rows, merges, hr, c, colStart, colEnd)
              : (rows[hr]?.[c]?.text ?? '');
          if (txt && !parts.some((p) => p.toLowerCase() === txt.toLowerCase())) {
            parts.push(txt);
          }
        }
        const combined = parts.join(' ').trim();
        headers.push(combined);
        const role = classifyHeaderCell(combined);
        roles.push(role);
        if ((role === 'unitPrice' || role === 'amount') && !currencyHint) {
          currencyHint = detectCurrency(combined);
        }
      }

      // Determine kind
      let kind: TableHeaderInfo['kind'] = 'OTHER';
      const hasDescOrPart = roles.some(
        (x) => x === 'description' || x === 'partNo' || x === 'supplierPartNo' || x === 'customerPartNo',
      );
      const hasQty = roles.some((x) => x === 'qty');
      const hasPriceOrAmt = roles.some((x) => x === 'unitPrice' || x === 'amount');

      if (bomPenalty >= 2) {
        kind = 'OTHER';
      } else if (hasDescOrPart && hasPriceOrAmt && (hasQty || roles.includes('unitPrice'))) {
        kind = 'INVOICE';
      } else if (hasPackingSignal && hasDescOrPart) {
        kind = 'PACKING';
      } else if (hasShippingSignal) {
        kind = 'SHIPPING';
      } else if (hasDescOrPart && hasQty) {
        // Packing list or simple Qty-only table
        kind = hasPackingSignal ? 'PACKING' : 'INVOICE';
      }

      tables.push({
        headerStartRow: r,
        headerEndRow,
        colStart,
        colEnd,
        headers,
        roles,
        currencyHint,
        kind,
      });

      r = headerEndRow + 1;
      continue;
    }

    r++;
  }

  return tables;
}

function isPunctuationDivider(raw: string): boolean {
  const trimmed = normalizeWhitespace(raw);
  return trimmed === '' || /^[/\\\-_=*.#~|]+$/.test(trimmed);
}

function isKnownUomToken(raw: string): boolean {
  const s = normalizeWhitespace(raw).toUpperCase().replace(/\./g, '');
  return /^(EA|EACH|PCS|PC|NOS|NO|SET|SETS|KG|KGS|GM|GMS|MT|MTS|M|MTR|MTRS|MM|CM|FT|BOX|BOXES|CTN|CTNS|PLT|PLTS|PALLET|PALLETS|ROLL|ROLLS|LOT|LOTS|BAG|BAGS|DRUM|DRUMS|UNIT|UNITS|PAIR|PAIRS|PRS|SHEET|SHEETS|CAN|CANS|TUBE|TUBES|BTL|BTLS|PKT|PKTS|PACK|PACKS)$/.test(
    s,
  );
}

function isLikelyPartNumberToken(raw: string): boolean {
  const s = normalizeWhitespace(raw);
  if (!s || /\s/.test(s) || s.length < 3 || s.length > 32) return false;
  // Exclude pure small integer sequence numbers (1..999) or decimals/prices
  if (/^\d{1,3}$/.test(s) || /^\d+\.\d+$/.test(s)) return false;
  if (isKnownUomToken(s) || isPunctuationDivider(s)) return false;
  return /^[A-Za-z0-9][A-Za-z0-9._/-]*\d[A-Za-z0-9._/-]*$/.test(s);
}

function refineInvoiceTableColumns(
  rows: GridCell[][],
  table: TableHeaderInfo,
  rowLimit: number,
): void {
  const sampleRows: GridCell[][] = [];
  for (let r = table.headerEndRow + 1; r <= rowLimit && sampleRows.length < 30; r++) {
    const row = rows[r];
    if (!row) continue;
    const texts: string[] = [];
    let hasNum = false;
    for (let c = table.colStart; c <= table.colEnd; c++) {
      const cell = row[c];
      if (cell && cell.text && !isPunctuationDivider(cell.text)) {
        texts.push(cell.text);
        if (cell.num !== null) hasNum = true;
      }
    }
    if (texts.length === 0) continue;
    if (isTableEndBoundary(row, table.colStart, table.colEnd)) break;
    if (isTotalOrSummaryRow(row, table.colStart, table.colEnd, -1, -1, -1)) break;
    // Skip single-banner category sub-header rows (e.g. "SUBSIDIARY MATERIAL FOR AUTOMOBILE PARTS")
    if (!hasNum && texts.length <= 2) continue;
    sampleRows.push(row);
  }
  if (sampleRows.length === 0) return;

  const colStats = (offset: number) => {
    const absCol = table.colStart + offset;
    let nonEmpty = 0;
    let numCount = 0;
    let smallIntCount = 0;
    let partLikeCount = 0;
    let uomCount = 0;
    let currencyOnlyCount = 0;
    let totalLen = 0;
    let alphaWordCount = 0;

    for (const row of sampleRows) {
      const cell = row[absCol];
      if (!cell || !cell.text || isPunctuationDivider(cell.text)) continue;
      nonEmpty++;
      const t = cell.text;
      totalLen += t.length;
      if (cell.num !== null) {
        numCount++;
        if (Number.isInteger(cell.num) && cell.num >= 1 && cell.num <= 999 && /^\d{1,3}$/.test(t.trim())) {
          smallIntCount++;
        }
      } else {
        if (isKnownUomToken(t)) uomCount++;
        if (isLikelyPartNumberToken(t)) partLikeCount++;
        if (detectCurrency(t, '') !== '' && t.replace(/[$€£₹₩¥A-Za-z.\s]/g, '') === '') {
          currencyOnlyCount++;
        }
        if (/[A-Za-z]{3,}/.test(t)) alphaWordCount++;
      }
    }

    return {
      nonEmpty,
      numCount,
      smallIntCount,
      partLikeCount,
      uomCount,
      currencyOnlyCount,
      avgLen: nonEmpty > 0 ? totalLen / nonEmpty : 0,
      alphaWordCount,
    };
  };

  // 1. Disambiguate wide merged 'description' spans (e.g. Goods description spanning [Sl No | Part No | Description])
  let hasSerial = table.roles.includes('serialNo');
  let hasPart = table.roles.some((r) => r === 'partNo' || r === 'supplierPartNo' || r === 'customerPartNo');
  const descOffsets: number[] = [];
  table.roles.forEach((role, idx) => {
    if (role === 'description') descOffsets.push(idx);
  });

  if (descOffsets.length >= 2) {
    const statsList = descOffsets.map((off) => ({ off, st: colStats(off) }));

    // Reclassify small integer sequence column (1, 2, 3...) to serialNo
    if (!hasSerial) {
      for (const item of statsList) {
        if (
          item.st.nonEmpty > 0 &&
          item.st.smallIntCount >= Math.ceil(item.st.nonEmpty * 0.6) &&
          item.st.alphaWordCount === 0
        ) {
          table.roles[item.off] = 'serialNo';
          hasSerial = true;
          break;
        }
      }
    }

    // Among remaining description columns, promote compact alphanumeric code column to partNo if missing
    if (!hasPart) {
      const remainingDesc = statsList.filter((item) => table.roles[item.off] === 'description' && item.st.nonEmpty > 0);
      if (remainingDesc.length >= 2) {
        const partCandidate = remainingDesc.find(
          (item) => item.st.partLikeCount >= Math.ceil(item.st.nonEmpty * 0.6),
        );
        const longestDesc = [...remainingDesc].sort((a, b) => b.st.avgLen - a.st.avgLen)[0];
        if (partCandidate && longestDesc && partCandidate.off !== longestDesc.off) {
          table.roles[partCandidate.off] = 'partNo';
          hasPart = true;
        }
      }
    }

    // Keep the most descriptive remaining 'description' column primary, demote empty/sparse ones
    const finalDesc = statsList.filter((item) => table.roles[item.off] === 'description');
    if (finalDesc.length >= 2) {
      finalDesc.sort((a, b) => {
        if (b.st.nonEmpty !== a.st.nonEmpty) return b.st.nonEmpty - a.st.nonEmpty;
        return b.st.avgLen - a.st.avgLen;
      });
      for (let i = 1; i < finalDesc.length; i++) {
        const extra = finalDesc[i];
        if (extra) table.roles[extra.off] = 'unknown';
      }
    }
  }

  // 2. Disambiguate Quantity vs Unit sub-columns (e.g. Quantity merged over [3,000 | EA])
  const hasUnit = table.roles.includes('unit');
  const qtyOffsets: number[] = [];
  table.roles.forEach((role, idx) => {
    if (role === 'qty') qtyOffsets.push(idx);
  });
  if (qtyOffsets.length >= 1) {
    const candidateOffsets = [...qtyOffsets];
    const lastQty = qtyOffsets[qtyOffsets.length - 1]!;
    if (!hasUnit && lastQty + 1 < table.roles.length && table.roles[lastQty + 1] === 'unknown') {
      candidateOffsets.push(lastQty + 1);
    }
    let pickedQty = false;
    let pickedUnit = hasUnit;
    for (const off of candidateOffsets) {
      const st = colStats(off);
      if (st.nonEmpty === 0) continue;
      if (st.numCount >= Math.ceil(st.nonEmpty * 0.6)) {
        if (!pickedQty) {
          table.roles[off] = 'qty';
          pickedQty = true;
        }
      } else if (!pickedUnit && st.uomCount >= Math.ceil(st.nonEmpty * 0.6)) {
        table.roles[off] = 'unit';
        pickedUnit = true;
      } else if (table.roles[off] === 'qty') {
        table.roles[off] = 'unknown';
      }
    }
  }

  // 3. Disambiguate currency-symbol prefix columns inside merged Unit Price / Amount spans (e.g. ["US$" | 3.383])
  for (const targetRole of ['unitPrice', 'amount'] as const) {
    const roleOffsets: number[] = [];
    table.roles.forEach((role, idx) => {
      if (role === targetRole) roleOffsets.push(idx);
    });
    if (roleOffsets.length === 0) continue;

    const candidates = [...roleOffsets];
    const lastOff = roleOffsets[roleOffsets.length - 1]!;
    if (lastOff + 1 < table.roles.length && table.roles[lastOff + 1] === 'unknown') {
      candidates.push(lastOff + 1);
    }

    let numericOff = -1;
    for (const off of candidates) {
      const st = colStats(off);
      if (st.currencyOnlyCount > 0 && !table.currencyHint) {
        for (const row of sampleRows) {
          const cur = detectCurrency(row[table.colStart + off]?.text ?? '', '');
          if (cur) {
            table.currencyHint = cur;
            break;
          }
        }
      }
      if (numericOff < 0 && st.numCount > 0) {
        numericOff = off;
      }
    }
    if (numericOff >= 0) {
      for (const off of roleOffsets) {
        if (off !== numericOff) table.roles[off] = 'unknown';
      }
      table.roles[numericOff] = targetRole;
    }
  }
}

function isTotalOrSummaryRow(
  row: GridCell[],
  colStart: number,
  colEnd: number,
  partCol: number,
  descCol: number,
  priceCol: number,
): boolean {
  const texts: string[] = [];
  for (let c = colStart; c <= colEnd; c++) {
    const txt = row[c]?.text;
    if (txt) texts.push(txt);
  }
  if (texts.length === 0) return false;

  const priceCell = priceCol >= 0 ? row[priceCol] : undefined;
  const hasUnitPrice = priceCell !== undefined && priceCell.num !== null && priceCell.num > 0;
  const hasPartNo = partCol >= 0 && Boolean(row[partCol]?.text);
  // A genuine summary/total row never carries an individual line item's part number + unit price
  if (hasPartNo && hasUnitPrice) return false;

  const labelPattern =
    /^(?:[gs]\s*[./-]?\s*total|sub\s*-?\s*total|subtotal|grand\s*total|invoice\s*total|net\s*total|total(?:\s+(?:amount|value|qty|quantity|pcs|nos|ea|units?|price|fob|cif|invoice|wt|weight|net|gross))?|ttl|합계|총계|소계)\s*:?$/i;

  for (let c = colStart; c <= colEnd; c++) {
    const t = row[c]?.text ?? '';
    if (!t) continue;
    if (labelPattern.test(t.trim())) return true;
  }

  // Fallback: if no unitPrice and no partNumber, check description/leftmost cell for total phrase
  if (!hasUnitPrice && !hasPartNo) {
    const descText = (descCol >= 0 ? row[descCol]?.text : '') || texts[0] || '';
    if (
      /\b(?:[gs]\s*[./-]\s*total|sub\s*-?\s*total|subtotal|grand\s*total|invoice\s*total|net\s*total)\b|합계|총계|소계/i.test(
        descText,
      )
    ) {
      return true;
    }
  }
  return false;
}

function isTableEndBoundary(row: GridCell[], colStart: number, colEnd: number): boolean {
  const texts: string[] = [];
  for (let c = colStart; c <= colEnd; c++) {
    const txt = row[c]?.text;
    if (txt) texts.push(txt);
  }
  if (texts.length === 0) return false;
  const joined = texts.join(' ');
  return /^(e-?mail|tel\s*no|fax|signed|authorized|for\s+and\s+on\s+behalf|remarks|note:|bank\s+details|beneficiary|swift|iban|구분|zfkb|▣)/i.test(
    joined.trim(),
  );
}

function extractKeyValueMetadata(
  rows: GridCell[][],
  rowStart: number,
  rowEnd: number,
  colStart: number,
  colEnd: number,
  summary: ExtractedExcelSummary,
  kvLines: string[],
) {
  const seenKV = new Set<string>();
  const addKV = (label: string, val: string) => {
    const cleanLabel = normalizeWhitespace(label.replace(/^[①-⑳\d.\s]+/, '').replace(/[:：]+$/, ''));
    const cleanVal = normalizeWhitespace(val);
    if (!cleanLabel || !cleanVal) return;
    const key = `${cleanLabel.toLowerCase()}=${cleanVal}`;
    if (seenKV.has(key)) return;
    seenKV.add(key);
    kvLines.push(`- ${cleanLabel}: ${cleanVal}`);
  };

  for (let r = rowStart; r <= rowEnd; r++) {
    const row = rows[r];
    if (!row) continue;

    for (let c = colStart; c <= colEnd; c++) {
      const cell = row[c];
      if (!cell || !cell.text) continue;
      const label = cell.text;
      const lower = label.toLowerCase().replace(/^[①-⑳\s]+/, '');

      // Check inline "KEY: VALUE"
      const inlineMatch = label.match(/^([A-Za-z0-9\s/.'#()&-]{2,40}?)\s*[:：]\s*(.+)$/);
      if (inlineMatch && inlineMatch[1] && inlineMatch[2]) {
        const k = inlineMatch[1].trim();
        const v = inlineMatch[2].trim();
        applyMetadataField(k, v, summary);
        addKV(k, v);
        continue;
      }

      // Check known box labels where value is to the right OR on the next row
      if (isKnownMetadataLabel(lower)) {
        // 1. Look to the right on the same row (before next label)
        let rightVal = '';
        for (let rc = c + 1; rc <= Math.min(colEnd, c + 6); rc++) {
          const cand = row[rc]?.text ?? '';
          if (!cand) continue;
          if (isKnownMetadataLabel(cand.toLowerCase().replace(/^[①-⑳\s]+/, ''))) break;
          rightVal = cand;
          break;
        }
        if (rightVal) {
          applyMetadataField(lower, rightVal, summary);
          addKV(label, rightVal);
          continue;
        }
        // 2. Look directly below (same column or +/-1 col if label is on a box header)
        if (r + 1 <= rowEnd) {
          const belowRow = rows[r + 1];
          const belowTexts: string[] = [];
          for (let bc = c; bc <= Math.min(colEnd, c + 2); bc++) {
            const bt = belowRow?.[bc]?.text ?? '';
            if (bt && !isKnownMetadataLabel(bt.toLowerCase().replace(/^[①-⑳\s]+/, ''))) {
              belowTexts.push(bt);
              break;
            }
          }
          const val = belowTexts[0];
          if (val) {
            applyMetadataField(lower, val, summary);
            addKV(label, val);
          }
        }
      }
    }
  }
}

function isKnownMetadataLabel(lower: string): boolean {
  const cleaned = lower.replace(/[:：]+$/, '').trim();
  return /^(shipper(\s*\/\s*exporter)?|exporter|seller|supplier|vendor|ship\s*to|consignee|invoice\s*to|buyer|invoice\s*no\.?|inv\.?\s*no\.?|commercial\s*invoice\s*no\.?|date|invoice\s*date|inv\.?\s*date|terms\s*of\s*payment|payment\s*terms|terms\s*of\s*delivery|delivery\s*terms|incoterm[s]?|trade\s*terms|mode|shipment\s*mode|transport\s*mode|port\s*of\s*loading|pol|final\s*destination|pod|port\s*of\s*discharge|country\s*of\s*origin|carrier|vessel(\s*name)?|sailing\s*on\s*or\s*about|etd|eta|b\/?l\s*no\.?|awb\s*no\.?|bl\s*\/\s*awb|currency|remarks|gross\s*weight|total\s*value|booking\s*no\.?)$/i.test(
    cleaned,
  );
}

function applyMetadataField(rawKey: string, rawVal: string, summary: ExtractedExcelSummary) {
  const k = rawKey.toLowerCase().replace(/^[①-⑳\s]+/, '').replace(/[:：.]+$/g, '').trim();
  const v = normalizeWhitespace(rawVal);
  if (!v) return;

  if (/^(shipper|exporter|seller|supplier|vendor)/.test(k) && !summary.supplierName) {
    summary.supplierName = v;
  } else if (/^(invoice\s*no|inv\s*no|commercial\s*invoice\s*no)/.test(k) && !summary.invoiceNumber) {
    summary.invoiceNumber = v;
  } else if (/^(invoice\s*date|inv\s*date|date)$/.test(k) && !summary.invoiceDate) {
    const d = normalizeCellDateText(v);
    if (d) summary.invoiceDate = d;
  } else if (/^(terms\s*of\s*delivery|delivery\s*terms|incoterm|trade\s*terms)/.test(k) && !summary.incoterm) {
    const upper = v.toUpperCase();
    for (const term of INCOTERMS) {
      if (new RegExp(`\\b${term}\\b`).test(upper)) {
        summary.incoterm = term;
        break;
      }
    }
  } else if (/^(mode|shipment\s*mode|transport\s*mode)/.test(k) && !summary.shipmentMode) {
    const upper = v.toUpperCase();
    if (/OCEAN|SEA|VESSEL/.test(upper)) summary.shipmentMode = 'Sea';
    else if (/AIR/.test(upper)) summary.shipmentMode = 'Air';
  } else if (/^(carrier|vessel)/.test(k) && !summary.vesselName) {
    summary.vesselName = v;
  } else if (/^(sailing\s*on\s*or\s*about|etd)/.test(k) && !summary.etd) {
    const d = normalizeCellDateText(v);
    if (d) summary.etd = d;
  } else if (/^(eta)$/.test(k) && !summary.eta) {
    const d = normalizeCellDateText(v);
    if (d) summary.eta = d;
  } else if (/^(b\/?l\s*no|awb\s*no|bl\s*\/\s*awb)/.test(k) && !summary.blAwbNumber) {
    summary.blAwbNumber = v;
  } else if (/^(currency)$/.test(k) && !summary.currency) {
    const cur = detectCurrency(v);
    if (cur) summary.currency = cur;
  } else if (/^remarks$/.test(k)) {
    const upper = v.toUpperCase();
    if (!summary.shipmentType) {
      if (/\bLCL\b/.test(upper)) summary.shipmentType = 'LCL';
      else if (/\bFCL\b/.test(upper)) summary.shipmentType = 'FCL';
    }
  } else if (/gross\s*weight/.test(k) && summary.grossWeightKg <= 0) {
    const n = parseFlexibleNumber(v.replace(/\b(kg|kgs)\b/gi, ''));
    if (n && n > 0) summary.grossWeightKg = n;
  }
}

function scanShippingAndContainerSignals(
  rows: GridCell[][],
  rowStart: number,
  rowEnd: number,
  colStart: number,
  colEnd: number,
  summary: ExtractedExcelSummary,
) {
  const seenContainers = new Set(summary.containers.map((c) => c.containerNumber));
  for (let r = rowStart; r <= rowEnd; r++) {
    const row = rows[r];
    if (!row) continue;
    const rowTexts: string[] = [];
    for (let c = colStart; c <= colEnd; c++) {
      const txt = row[c]?.text;
      if (txt) rowTexts.push(txt);
    }
    const joined = rowTexts.join(' ');
    const upper = joined.toUpperCase();

    if (!summary.shipmentType) {
      if (/\(LCL\)|\bLCL\b/.test(upper)) summary.shipmentType = 'LCL';
      else if (/\(FCL\)|\bFCL\b/.test(upper)) summary.shipmentType = 'FCL';
    }

    let match: RegExpExecArray | null;
    CONTAINER_REGEX.lastIndex = 0;
    while ((match = CONTAINER_REGEX.exec(upper)) !== null) {
      const code = match[1];
      if (code && !seenContainers.has(code)) {
        seenContainers.add(code);
        let sizeType = '';
        if (/40\s*['"]?\s*(HC|HQ|HIGH)/i.test(upper)) sizeType = '40FT_HC';
        else if (/40\s*['"]?\s*(FT|GP|DC|DV)?\b/i.test(upper)) sizeType = '40FT';
        else if (/20\s*['"]?\s*(FT|GP|DC|DV)?\b/i.test(upper)) sizeType = '20FT';
        summary.containers.push({ containerNumber: code, containerSizeType: sizeType });
      }
    }
  }
}

function choosePartNumberColumns(
  table: TableHeaderInfo,
  dataRows: GridCell[][],
): { primaryCol: number; altCol: number } {
  const supplierCols: number[] = [];
  const genericCols: number[] = [];
  const customerCols: number[] = [];

  table.roles.forEach((role, idx) => {
    const absCol = table.colStart + idx;
    if (role === 'supplierPartNo') supplierCols.push(absCol);
    else if (role === 'partNo') genericCols.push(absCol);
    else if (role === 'customerPartNo') customerCols.push(absCol);
  });

  // Prefer explicit supplier/maker/INZI part no if unique & populated, else generic partNo, else customerPartNo
  const candidates = [...supplierCols, ...genericCols, ...customerCols];
  const first = candidates[0];
  if (first === undefined) return { primaryCol: -1, altCol: -1 };
  const second = candidates[1];
  if (second === undefined) return { primaryCol: first, altCol: -1 };

  const countUnique = (col: number) => {
    const vals = new Set<string>();
    let nonEmpty = 0;
    for (const r of dataRows) {
      const t = r[col]?.text ?? '';
      if (t) {
        nonEmpty++;
        vals.add(t.toUpperCase());
      }
    }
    return { nonEmpty, unique: vals.size };
  };

  const u1 = countUnique(first);
  const u2 = countUnique(second);
  if (u1.nonEmpty > 0 && (u1.unique >= u2.unique || supplierCols.includes(first))) {
    return { primaryCol: first, altCol: second };
  }
  if (u2.nonEmpty > u1.nonEmpty) {
    return { primaryCol: second, altCol: first };
  }
  return { primaryCol: first, altCol: second };
}

function processInvoiceTable(
  rows: GridCell[][],
  table: TableHeaderInfo,
  rowLimit: number,
  summary: ExtractedExcelSummary,
): { markdown: string; endRow: number; lineCount: number } {
  refineInvoiceTableColumns(rows, table, rowLimit);
  const { primaryCol, altCol } = choosePartNumberColumns(
    table,
    rows.slice(table.headerEndRow + 1, Math.min(rows.length, table.headerEndRow + 25)),
  );
  const serialIdx = table.roles.indexOf('serialNo');
  const descIdx = table.roles.indexOf('description');
  const qtyIdx = table.roles.indexOf('qty');
  const unitIdx = table.roles.indexOf('unit');
  const priceIdx = table.roles.indexOf('unitPrice');
  const amountIdx = table.roles.indexOf('amount');

  const serialCol = serialIdx >= 0 ? table.colStart + serialIdx : -1;
  const descCol = descIdx >= 0 ? table.colStart + descIdx : -1;
  const qtyCol = qtyIdx >= 0 ? table.colStart + qtyIdx : -1;
  const unitCol = unitIdx >= 0 ? table.colStart + unitIdx : -1;
  const priceCol = priceIdx >= 0 ? table.colStart + priceIdx : -1;
  const amountCol = amountIdx >= 0 ? table.colStart + amountIdx : -1;

  let detectedCurrency = table.currencyHint;
  let totalFromFooter = 0;
  const footerSummaries: string[] = [];
  const extractedLines: ExtractedExcelLine[] = [];
  let consecutiveBlanks = 0;
  let endRow = table.headerEndRow;
  let inSummaryFooter = false;

  for (let r = table.headerEndRow + 1; r <= rowLimit; r++) {
    const row = rows[r];
    if (!row) {
      consecutiveBlanks++;
      if (consecutiveBlanks >= 2 && extractedLines.length > 0) break;
      continue;
    }

    const nonEmptyTexts: string[] = [];
    for (let c = table.colStart; c <= table.colEnd; c++) {
      const txt = row[c]?.text;
      if (txt) nonEmptyTexts.push(txt);
    }
    if (nonEmptyTexts.length === 0 || nonEmptyTexts.every(isPunctuationDivider)) {
      consecutiveBlanks++;
      if (consecutiveBlanks >= 2 && extractedLines.length > 0) break;
      continue;
    }
    consecutiveBlanks = 0;

    if (isTableEndBoundary(row, table.colStart, table.colEnd)) {
      break;
    }

    // Check repeated header mid-table
    const descCellTxt = descCol >= 0 ? row[descCol]?.text : undefined;
    if (descCellTxt && classifyHeaderCell(descCellTxt) === 'description') {
      endRow = r;
      continue;
    }

    if (isTotalOrSummaryRow(row, table.colStart, table.colEnd, primaryCol, descCol, priceCol)) {
      inSummaryFooter = true;
      endRow = r;
      footerSummaries.push(nonEmptyTexts.join(' | '));
      const amtCell = amountCol >= 0 ? row[amountCol] : undefined;
      if (amtCell && amtCell.num !== null && amtCell.num > 0) {
        totalFromFooter = amtCell.num;
        if (!detectedCurrency) {
          detectedCurrency = detectCurrency(amtCell.text, amtCell.numFmt);
        }
      } else {
        // Check rightmost numeric value in the total row
        for (let c = table.colEnd; c >= table.colStart; c--) {
          const cell = row[c];
          if (cell && cell.num !== null && cell.num > 0 && c !== qtyCol) {
            totalFromFooter = cell.num;
            if (!detectedCurrency) {
              detectedCurrency = detectCurrency(cell.text, cell.numFmt);
            }
            break;
          }
        }
      }
      continue;
    }

    // Handle multi-unit sub-total continuation row right after SUB TOTAL (e.g. `18.14 | KG`)
    if (inSummaryFooter) {
      const hasPartOrDesc =
        (primaryCol >= 0 && Boolean(row[primaryCol]?.text)) ||
        (descCol >= 0 && Boolean(row[descCol]?.text));
      const onlyQtyUnit =
        !hasPartOrDesc &&
        ((qtyCol >= 0 && row[qtyCol]?.num !== null) || (unitCol >= 0 && Boolean(row[unitCol]?.text)));
      if (onlyQtyUnit) {
        footerSummaries.push(nonEmptyTexts.join(' | '));
        endRow = r;
        continue;
      }
      break;
    }

    const serialVal = serialCol >= 0 ? row[serialCol]?.text ?? '' : '';
    const partVal = primaryCol >= 0 ? row[primaryCol]?.text ?? '' : '';
    const altPartVal = altCol >= 0 ? row[altCol]?.text ?? '' : '';
    const descVal = descCol >= 0 ? row[descCol]?.text ?? '' : '';
    const unitVal = unitCol >= 0 ? row[unitCol]?.text ?? '' : '';
    const qtyCell = qtyCol >= 0 ? row[qtyCol] : undefined;
    const priceCell = priceCol >= 0 ? row[priceCol] : undefined;
    const amountCell = amountCol >= 0 ? row[amountCol] : undefined;

    const qty = qtyCell?.num ?? 0;
    let unitPrice = priceCell?.num ?? 0;
    let amount = amountCell?.num ?? 0;

    if (!detectedCurrency) {
      detectedCurrency =
        detectCurrency(priceCell?.text ?? '', priceCell?.numFmt ?? '') ||
        detectCurrency(amountCell?.text ?? '', amountCell?.numFmt ?? '');
    }

    if (qty > 0 && unitPrice <= 0 && amount > 0) {
      unitPrice = cleanNumericPrecision(amount / qty);
    } else if (qty > 0 && unitPrice > 0 && amount <= 0) {
      amount = cleanNumericPrecision(qty * unitPrice);
    }

    // Check continuation line (description wrapped onto next row without part/qty/price/serial)
    if (
      extractedLines.length > 0 &&
      !serialVal &&
      !partVal &&
      qty <= 0 &&
      unitPrice <= 0 &&
      amount <= 0 &&
      descVal &&
      !isPunctuationDivider(descVal)
    ) {
      const prev = extractedLines[extractedLines.length - 1];
      if (prev) {
        prev.description = normalizeWhitespace(`${prev.description} ${descVal}`);
      }
      endRow = r;
      continue;
    }

    if (!partVal && !descVal) {
      continue;
    }
    // Skip non-item noise rows that lack both qty and price/amount unless it looks like a real line with partVal
    if (qty <= 0 && unitPrice <= 0 && amount <= 0 && !partVal) {
      continue;
    }

    extractedLines.push({
      partNumber: partVal,
      alternatePartNumber: altPartVal && altPartVal !== partVal ? altPartVal : undefined,
      description: descVal,
      unit: unitVal || 'NOS',
      quantity: qty,
      unitPrice,
      amount,
    });
    endRow = r;
  }

  // Merge into summary (prefer the richest invoice table if multiple exist)
  if (extractedLines.length > 0 && extractedLines.length >= summary.lines.length) {
    summary.lines = extractedLines;
    if (detectedCurrency) summary.currency = detectedCurrency;
    const computedSum = cleanNumericPrecision(
      extractedLines.reduce((acc, ln) => acc + (ln.amount > 0 ? ln.amount : ln.quantity * ln.unitPrice), 0),
    );
    if (totalFromFooter > 0) {
      summary.totalValue = Math.round(totalFromFooter * 100) / 100;
    } else if (computedSum > 0) {
      summary.totalValue = Math.round(computedSum * 100) / 100;
    }
  } else if (detectedCurrency && !summary.currency) {
    summary.currency = detectedCurrency;
  }

  // Render ultra-clean Markdown table (omitting HS code / Origin / empty noise columns!)
  const hasAltPart = extractedLines.some((l) => Boolean(l.alternatePartNumber));
  const hasPrice = priceCol >= 0 || extractedLines.some((l) => l.unitPrice > 0);
  const hasAmount = amountCol >= 0 || extractedLines.some((l) => l.amount > 0);
  const curSuffix = detectedCurrency ? ` (${detectedCurrency})` : '';

  const mdCols: string[] = ['No.'];
  if (primaryCol >= 0) mdCols.push('Part No.');
  if (hasAltPart) mdCols.push('Alt Part No.');
  if (descCol >= 0) mdCols.push('Description');
  if (unitCol >= 0 || extractedLines.some((l) => Boolean(l.unit))) mdCols.push('Unit');
  if (qtyCol >= 0 || extractedLines.some((l) => l.quantity > 0)) mdCols.push('Qty');
  if (hasPrice) mdCols.push(`Unit Price${curSuffix}`);
  if (hasAmount) mdCols.push(`Amount${curSuffix}`);

  const mdRows: string[] = [];
  mdRows.push(`| ${mdCols.join(' | ')} |`);
  mdRows.push(`|${mdCols.map(() => '---').join('|')}|`);

  extractedLines.forEach((ln, idx) => {
    const vals: string[] = [String(idx + 1)];
    if (primaryCol >= 0) vals.push(escapeMdCell(ln.partNumber));
    if (hasAltPart) vals.push(escapeMdCell(ln.alternatePartNumber ?? ''));
    if (descCol >= 0) vals.push(escapeMdCell(ln.description));
    if (unitCol >= 0 || extractedLines.some((l) => Boolean(l.unit))) vals.push(escapeMdCell(ln.unit));
    if (qtyCol >= 0 || extractedLines.some((l) => l.quantity > 0)) vals.push(formatCleanNumber(ln.quantity));
    if (hasPrice) vals.push(formatCleanNumber(ln.unitPrice));
    if (hasAmount) vals.push(formatCleanNumber(Math.round(ln.amount * 10000) / 10000));
    mdRows.push(`| ${vals.join(' | ')} |`);
  });

  if (footerSummaries.length > 0) {
    mdRows.push(`Totals: ${footerSummaries.join(' ; ')}`);
  }

  return {
    markdown: mdRows.join('\n'),
    endRow,
    lineCount: extractedLines.length,
  };
}

function processPackingOrShippingTable(
  rows: GridCell[][],
  table: TableHeaderInfo,
  rowLimit: number,
  summary: ExtractedExcelSummary,
): { markdown: string; endRow: number } {
  const gwIdx = table.roles.indexOf('grossWeight');
  const nwIdx = table.roles.indexOf('netWeight');
  const pltIdx = table.roles.indexOf('pallet');
  const cbmIdx = table.roles.indexOf('cbm');
  const vesselIdx = table.roles.indexOf('vessel');
  const voyIdx = table.roles.indexOf('voyage');
  const etdIdx = table.roles.indexOf('etd');
  const etaIdx = table.roles.indexOf('eta');

  let endRow = table.headerEndRow;
  let consecutiveBlanks = 0;
  const capturedLines: string[] = [];

  for (let r = table.headerEndRow + 1; r <= rowLimit; r++) {
    const row = rows[r];
    if (!row) {
      consecutiveBlanks++;
      if (consecutiveBlanks >= 2) break;
      continue;
    }
    const nonEmpty: string[] = [];
    for (let c = table.colStart; c <= table.colEnd; c++) {
      const txt = row[c]?.text;
      if (txt) nonEmpty.push(txt);
    }
    if (nonEmpty.length === 0) {
      consecutiveBlanks++;
      if (consecutiveBlanks >= 2) break;
      continue;
    }
    consecutiveBlanks = 0;
    if (isTableEndBoundary(row, table.colStart, table.colEnd)) break;

    if (table.kind === 'SHIPPING') {
      const v = vesselIdx >= 0 ? row[table.colStart + vesselIdx]?.text ?? '' : '';
      const voy = voyIdx >= 0 ? row[table.colStart + voyIdx]?.text ?? '' : '';
      const etdRaw = etdIdx >= 0 ? row[table.colStart + etdIdx]?.text ?? '' : '';
      const etaRaw = etaIdx >= 0 ? row[table.colStart + etaIdx]?.text ?? '' : '';
      if (v) {
        const fullVessel = voy && !v.includes(voy) ? `${v} / ${voy}` : v;
        if (!summary.vesselName || fullVessel.length > summary.vesselName.length) {
          summary.vesselName = fullVessel;
        }
      }
      const etd = normalizeCellDateText(etdRaw);
      const eta = normalizeCellDateText(etaRaw);
      if (etd && !summary.etd) summary.etd = etd;
      if (eta && !summary.eta) summary.eta = eta;

      // Also scan all cols of shipping row for ETD/ETA dates if columns weren't labeled ETD/ETA explicitly (e.g. BUSAN / CHENNAI)
      if (!summary.etd || !summary.eta) {
        const datesInRow: string[] = [];
        for (let c = table.colStart; c <= table.colEnd; c++) {
          const d = normalizeCellDateText(row[c]?.text ?? '');
          if (d) datesInRow.push(d);
        }
        const firstDate = datesInRow[0];
        const lastDate = datesInRow[datesInRow.length - 1];
        if (datesInRow.length >= 2 && firstDate && lastDate) {
          if (!summary.etd) summary.etd = firstDate;
          if (!summary.eta) summary.eta = lastDate;
        }
      }
      capturedLines.push(nonEmpty.join(' | '));
      endRow = r;
      if (capturedLines.length >= 6) break;
      continue;
    }

    // Packing list: scan every row for ISO container numbers & look for total row for Gross Weight / PLT / CBM
    scanShippingAndContainerSignals(rows, r, r, table.colStart, table.colEnd, summary);
    if (isTotalOrSummaryRow(row, table.colStart, table.colEnd, -1, -1, -1)) {
      const parts: string[] = [];
      const pltCell = pltIdx >= 0 ? row[table.colStart + pltIdx] : undefined;
      if (pltCell && pltCell.num !== null) {
        parts.push(`PLT: ${formatCleanNumber(pltCell.num)}`);
      }
      const nwCell = nwIdx >= 0 ? row[table.colStart + nwIdx] : undefined;
      if (nwCell && nwCell.num !== null) {
        parts.push(`N.W(KG): ${formatCleanNumber(nwCell.num)}`);
      }
      const gwCell = gwIdx >= 0 ? row[table.colStart + gwIdx] : undefined;
      if (gwCell && gwCell.num !== null) {
        const gw = gwCell.num;
        parts.push(`G.W(KG): ${formatCleanNumber(gw)}`);
        if (gw > 0 && summary.grossWeightKg <= 0) {
          summary.grossWeightKg = Math.round(gw * 1000) / 1000;
        }
      }
      const cbmCell = cbmIdx >= 0 ? row[table.colStart + cbmIdx] : undefined;
      if (cbmCell && cbmCell.num !== null) {
        parts.push(`CBM: ${formatCleanNumber(cbmCell.num)}`);
      }
      if (parts.length > 0) {
        capturedLines.push(`Packing Totals: ${parts.join(' | ')}`);
      } else {
        capturedLines.push(`Packing Totals: ${nonEmpty.join(' | ')}`);
      }
      endRow = r;
      break;
    }
    endRow = r;
  }

  return {
    markdown: capturedLines.join('\n'),
    endRow,
  };
}

function escapeMdCell(s: string): string {
  return s.replace(/\|/g, '\\|').trim();
}

function renderFallbackMarkdownTable(
  rows: GridCell[][],
  rowStart: number,
  rowEnd: number,
  colStart: number,
  colEnd: number,
  maxRows = 80,
): string {
  const nonEmptyCols: number[] = [];
  for (let c = colStart; c <= colEnd; c++) {
    let any = false;
    for (let r = rowStart; r <= Math.min(rowEnd, rowStart + maxRows); r++) {
      if (rows[r]?.[c]?.text) {
        any = true;
        break;
      }
    }
    if (any) nonEmptyCols.push(c);
  }
  if (nonEmptyCols.length === 0) return '';

  const out: string[] = [];
  let count = 0;
  for (let r = rowStart; r <= rowEnd && count < maxRows; r++) {
    const row = rows[r];
    if (!row) continue;
    const vals = nonEmptyCols.map((c) => escapeMdCell(row[c]?.text ?? ''));
    if (!vals.some((v) => v !== '')) continue;
    if (nonEmptyCols.length >= 2) {
      out.push(`| ${vals.join(' | ')} |`);
      if (count === 0) {
        out.push(`|${vals.map(() => '---').join('|')}|`);
      }
    } else if (vals[0]) {
      out.push(vals[0]);
    }
    count++;
  }
  return out.join('\n');
}

function processGridSheet(
  grid: RawWorksheetGrid,
  summary: ExtractedExcelSummary,
): { priority: number; text: string; hasInvoice: boolean } {
  const { sheetName, rows, merges } = grid;
  if (rows.length === 0) {
    return { priority: 99, text: '', hasInvoice: false };
  }

  const maxCols = rows.reduce((m, r) => Math.max(m, r.length), 0);
  const panels = detectHorizontalSplits(rows, 0, rows.length - 1, merges);
  const sections: string[] = [];
  let hasInvoice = false;
  let hasPackingOrShipping = false;
  let splitBlockMaxEndRow = -1;

  for (let pIdx = 0; pIdx < panels.length; pIdx++) {
    const panel = panels[pIdx];
    if (!panel) continue;
    const tables = detectTablesInPanel(
      rows,
      merges,
      0,
      rows.length - 1,
      panel.colStart,
      panel.colEnd,
    );

    const panelTitle = panel.title ? `${sheetName} - ${panel.title}` : sheetName;
    const kvLines: string[] = [];
    const tableBlocks: string[] = [];
    let metaCursor = 0;
    let processedPrimaryInSplit = false;

    for (const table of tables) {
      // In side-by-side split mode, stop after the parallel side-by-side table block so trailing full-width tables aren't sliced across panels.
      if (panels.length > 1 && processedPrimaryInSplit && table.headerStartRow > splitBlockMaxEndRow) {
        break;
      }

      if (table.headerStartRow > metaCursor) {
        extractKeyValueMetadata(
          rows,
          metaCursor,
          table.headerStartRow - 1,
          panel.colStart,
          panel.colEnd,
          summary,
          kvLines,
        );
        scanShippingAndContainerSignals(
          rows,
          metaCursor,
          table.headerStartRow - 1,
          panel.colStart,
          panel.colEnd,
          summary,
        );
      }

      if (table.kind === 'INVOICE') {
        const res = processInvoiceTable(rows, table, rows.length - 1, summary);
        if (res.lineCount > 0) {
          hasInvoice = true;
          tableBlocks.push(res.markdown);
        }
        metaCursor = res.endRow + 1;
        processedPrimaryInSplit = true;
        if (res.endRow > splitBlockMaxEndRow) splitBlockMaxEndRow = res.endRow;
      } else if (table.kind === 'PACKING' || table.kind === 'SHIPPING') {
        const res = processPackingOrShippingTable(rows, table, rows.length - 1, summary);
        hasPackingOrShipping = true;
        if (res.markdown) {
          tableBlocks.push(res.markdown);
        }
        metaCursor = res.endRow + 1;
        processedPrimaryInSplit = true;
        if (res.endRow > splitBlockMaxEndRow) splitBlockMaxEndRow = res.endRow;
      } else {
        // OTHER table (e.g. BOM / working sheet): skip once we already have invoice data to save tokens
        metaCursor = table.headerEndRow + 1;
      }
    }

    // Scan trailing rows after last table only in single-panel mode (split mode handles trailing rows full-width below)
    if (panels.length === 1 && metaCursor < rows.length) {
      extractKeyValueMetadata(
        rows,
        metaCursor,
        rows.length - 1,
        panel.colStart,
        panel.colEnd,
        summary,
        kvLines,
      );
      scanShippingAndContainerSignals(
        rows,
        metaCursor,
        rows.length - 1,
        panel.colStart,
        panel.colEnd,
        summary,
      );
    }

    // If no structured tables were detected at all on this sheet, emit compact fallback Markdown
    if (tables.length === 0) {
      extractKeyValueMetadata(rows, 0, rows.length - 1, panel.colStart, panel.colEnd, summary, kvLines);
      scanShippingAndContainerSignals(rows, 0, rows.length - 1, panel.colStart, panel.colEnd, summary);
      const fb = renderFallbackMarkdownTable(rows, 0, rows.length - 1, panel.colStart, panel.colEnd);
      if (fb) tableBlocks.push(fb);
    }

    const panelParts: string[] = [];
    if (kvLines.length > 0) panelParts.push(kvLines.join('\n'));
    if (tableBlocks.length > 0) panelParts.push(tableBlocks.join('\n\n'));
    if (panelParts.length > 0) {
      sections.push(`[Sheet: ${panelTitle}]\n${panelParts.join('\n\n')}`);
    }
  }

  // Full-width pass for any sections below side-by-side panels (e.g. vessel/voyage schedule below CI+PL)
  if (panels.length > 1 && splitBlockMaxEndRow >= 0 && splitBlockMaxEndRow + 1 < rows.length && maxCols > 0) {
    const tailStart = splitBlockMaxEndRow + 1;
    const tailTables = detectTablesInPanel(rows, merges, tailStart, rows.length - 1, 0, maxCols - 1);
    const tailKV: string[] = [];
    const tailBlocks: string[] = [];
    let tailCursor = tailStart;

    for (const table of tailTables) {
      if (table.headerStartRow > tailCursor) {
        extractKeyValueMetadata(rows, tailCursor, table.headerStartRow - 1, 0, maxCols - 1, summary, tailKV);
        scanShippingAndContainerSignals(rows, tailCursor, table.headerStartRow - 1, 0, maxCols - 1, summary);
      }
      if (table.kind === 'SHIPPING' || table.kind === 'PACKING') {
        const res = processPackingOrShippingTable(rows, table, rows.length - 1, summary);
        hasPackingOrShipping = true;
        if (res.markdown) tailBlocks.push(res.markdown);
        tailCursor = res.endRow + 1;
      } else if (table.kind === 'INVOICE' && !hasInvoice) {
        const res = processInvoiceTable(rows, table, rows.length - 1, summary);
        if (res.lineCount > 0) {
          hasInvoice = true;
          tailBlocks.push(res.markdown);
        }
        tailCursor = res.endRow + 1;
      } else {
        tailCursor = table.headerEndRow + 1;
      }
    }

    if (tailCursor < rows.length) {
      extractKeyValueMetadata(rows, tailCursor, rows.length - 1, 0, maxCols - 1, summary, tailKV);
      scanShippingAndContainerSignals(rows, tailCursor, rows.length - 1, 0, maxCols - 1, summary);
    }

    const tailParts: string[] = [];
    if (tailKV.length > 0) tailParts.push(tailKV.join('\n'));
    if (tailBlocks.length > 0) tailParts.push(tailBlocks.join('\n\n'));
    if (tailParts.length > 0) {
      sections.push(`[Sheet: ${sheetName} - Shipping / Additional]\n${tailParts.join('\n\n')}`);
    }
  }

  let priority = 3;
  const lowerName = sheetName.toLowerCase();
  if (hasInvoice || /invoice|inv|ci\b|commercial|proforma/.test(lowerName)) priority = 0;
  else if (hasPackingOrShipping || /packing|pl\b|bl\b|awb|pre.?alert|shipment/.test(lowerName)) priority = 1;
  else if (sections.length > 0) priority = 2;

  return {
    priority,
    text: sections.join('\n\n'),
    hasInvoice,
  };
}

function buildWorkbookSummaryHeader(summary: ExtractedExcelSummary): string {
  const lines: string[] = [];
  if (summary.supplierName) lines.push(`Supplier: ${summary.supplierName}`);
  if (summary.invoiceNumber) lines.push(`Invoice No: ${summary.invoiceNumber}`);
  if (summary.invoiceDate) lines.push(`Invoice Date: ${summary.invoiceDate}`);
  if (summary.currency) lines.push(`Currency: ${summary.currency}`);
  if (summary.totalValue > 0) lines.push(`Total Value: ${formatCleanNumber(summary.totalValue, 2)}`);
  if (summary.incoterm) lines.push(`Incoterm: ${summary.incoterm}`);
  if (summary.shipmentMode) lines.push(`Mode: ${summary.shipmentMode}`);
  if (summary.shipmentType) lines.push(`Type: ${summary.shipmentType}`);
  if (summary.blAwbNumber) lines.push(`BL / AWB No: ${summary.blAwbNumber}`);
  if (summary.blAwbDate) lines.push(`BL / AWB Date: ${summary.blAwbDate}`);
  if (summary.vesselName) lines.push(`Vessel: ${summary.vesselName}`);
  if (summary.etd) lines.push(`ETD: ${summary.etd}`);
  if (summary.eta) lines.push(`ETA: ${summary.eta}`);
  if (summary.grossWeightKg > 0) lines.push(`Gross Weight (kg): ${formatCleanNumber(summary.grossWeightKg, 3)}`);
  if (summary.containers.length > 0) {
    lines.push(
      `Containers: ${summary.containers
        .map((c) => (c.containerSizeType ? `${c.containerNumber} (${c.containerSizeType})` : c.containerNumber))
        .join(', ')}`,
    );
  }
  if (lines.length === 0) return '';
  return `[Workbook Summary (Extracted)]\n${lines.join('\n')}`;
}

export async function extractStructuredXlsx(bytes: Uint8Array): Promise<ExtractedExcelResult> {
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

  const allSheets: WorksheetLike[] = [];
  workbook.eachSheet((ws) => {
    allSheets.push(ws as unknown as WorksheetLike);
  });

  const visibleSheets = allSheets.filter(
    (ws) => ws.state !== 'hidden' && ws.state !== 'veryHidden',
  );
  const targetSheets = visibleSheets.length > 0 ? visibleSheets : allSheets;

  const summary = emptySummary();
  const processed: Array<{ priority: number; text: string; hasInvoice: boolean }> = [];

  for (const ws of targetSheets) {
    const grid = buildWorksheetGrid(ws);
    if (grid.rows.length === 0) continue;
    const res = processGridSheet(grid, summary);
    if (res.text) processed.push(res);
  }

  processed.sort((a, b) => a.priority - b.priority);

  const blocks: string[] = [];
  const summaryBlock = buildWorkbookSummaryHeader(summary);
  if (summaryBlock) blocks.push(summaryBlock);
  for (const p of processed) {
    blocks.push(p.text);
  }

  return {
    formattedText: blocks.join('\n\n'),
    summary,
    sheetCount: targetSheets.length,
  };
}

export function extractStructuredCsv(rawCsv: string, sheetName = 'CSV'): ExtractedExcelResult {
  const parsed = Papa.parse<string[]>(rawCsv, {
    skipEmptyLines: false,
  });

  const rows: GridCell[][] = [];
  for (const rawRow of parsed.data) {
    if (!Array.isArray(rawRow)) continue;
    const cells: GridCell[] = rawRow.map((val) => {
      const clean = normalizeWhitespace(String(val ?? ''));
      return {
        text: clean,
        num: parseFlexibleNumber(clean),
        numFmt: '',
        isDate: false,
      };
    });
    if (cells.some((c) => c.text !== '')) {
      rows.push(cells);
    }
  }

  const summary = emptySummary();
  const res = processGridSheet({ sheetName, rows, merges: [] }, summary);
  const blocks: string[] = [];
  const summaryBlock = buildWorkbookSummaryHeader(summary);
  if (summaryBlock) blocks.push(summaryBlock);
  if (res.text) blocks.push(res.text);

  return {
    formattedText: blocks.join('\n\n'),
    summary,
    sheetCount: 1,
  };
}
