export type DateDisplayFormat = 'DD/MM/YYYY' | 'YYYY-MM-DD' | 'MM/DD/YYYY';

export const IST_TIME_ZONE = 'Asia/Kolkata';

const DATE_ONLY_OR_MIDNIGHT_RE =
  /^(\d{4})-(\d{2})-(\d{2})(?:$|T00:00:00(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?$|\s+00:00:00(?:\.\d+)?$)/;
const SQLITE_UTC_DATETIME_RE = /^\d{4}-\d{2}-\d{2}\s+\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?$/;
const NAIVE_ISO_DATETIME_RE = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?$/;

export function isINRCurrency(curr?: string | null): boolean {
  const code = (curr ?? '').trim().toUpperCase();
  return code === 'INR' || code === '₹' || code === 'RS' || code === 'RS.';
}

export function getCurrencyLocale(curr?: string | null): 'en-IN' | 'en-US' {
  return isINRCurrency(curr) ? 'en-IN' : 'en-US';
}

export function formatINR(val?: number, decimals = 2): string {
  const safe = val !== undefined && val !== null && Number.isFinite(val) ? val : 0;
  return (
    '₹' +
    safe.toLocaleString('en-IN', {
      minimumFractionDigits: decimals,
      maximumFractionDigits: decimals,
    })
  );
}

export function formatCurr(val?: number, curr = 'USD', decimals = 2): string {
  const code = (curr ?? 'USD').trim() || 'USD';
  const safe = val !== undefined && val !== null && Number.isFinite(val) ? val : 0;
  const formatted = safe.toLocaleString(getCurrencyLocale(code), {
    minimumFractionDigits: decimals,
    maximumFractionDigits: decimals,
  });
  return `${formatted} ${code}`;
}

export interface CurrencyFormatOptions {
  minimumFractionDigits?: number;
  maximumFractionDigits?: number;
  showCurrency?: 'code' | 'symbol' | 'none';
}

export function formatCurrencyAmount(
  val?: number | null,
  curr: string = 'INR',
  options: CurrencyFormatOptions = {},
): string {
  const code = (curr || 'INR').trim() || 'INR';
  const minD = options.minimumFractionDigits ?? 2;
  const maxD = options.maximumFractionDigits ?? Math.max(minD, 2);
  const show = options.showCurrency ?? 'code';
  const safe = val !== undefined && val !== null && Number.isFinite(val) ? val : 0;
  const formatted = safe.toLocaleString(getCurrencyLocale(code), {
    minimumFractionDigits: minD,
    maximumFractionDigits: maxD,
  });
  if (show === 'none') return formatted;
  if (show === 'symbol') {
    return isINRCurrency(code) ? `₹${formatted}` : `${code} ${formatted}`;
  }
  return `${code} ${formatted}`;
}

export function formatCompactINR(value: number | undefined | null): string {
  if (value === undefined || value === null || Number.isNaN(value)) return '₹0';
  const abs = Math.abs(value);
  const sign = value < 0 ? '-' : '';
  if (abs >= 1e7) {
    return `${sign}₹${(abs / 1e7).toFixed(2)} Cr`;
  }
  if (abs >= 1e5) {
    return `${sign}₹${(abs / 1e5).toFixed(2)} L`;
  }
  if (abs >= 1e3) {
    return `${sign}₹${(abs / 1e3).toFixed(1)} K`;
  }
  return `${sign}₹${Math.round(abs).toLocaleString('en-IN')}`;
}

export function formatWholeINR(value: number | undefined | null): string {
  if (value === undefined || value === null || Number.isNaN(value)) return '₹0';
  return `₹${Math.round(value).toLocaleString('en-IN')}`;
}

function formatDateParts(year: string, month: string, day: string, dateFormat?: string): string {
  switch (dateFormat) {
    case 'YYYY-MM-DD':
      return `${year}-${month}-${day}`;
    case 'MM/DD/YYYY':
      return `${month}/${day}/${year}`;
    case 'DD/MM/YYYY':
    default:
      return `${day}/${month}/${year}`;
  }
}

export function parseTimestampToDate(raw?: string | null): Date | null {
  const trimmed = (raw ?? '').trim();
  if (!trimmed) return null;
  let normalized = trimmed;
  if (SQLITE_UTC_DATETIME_RE.test(trimmed)) {
    normalized = `${trimmed.replace(/\s+/, 'T')}Z`;
  } else if (NAIVE_ISO_DATETIME_RE.test(trimmed)) {
    normalized = `${trimmed}Z`;
  }
  const d = new Date(normalized);
  return Number.isNaN(d.getTime()) ? null : d;
}

interface ISTDateParts {
  year: string;
  month: string;
  day: string;
  hour: string;
  minute: string;
  second: string;
}

function getISTParts(d: Date): ISTDateParts {
  const formatter = new Intl.DateTimeFormat('en-GB', {
    timeZone: IST_TIME_ZONE,
    hourCycle: 'h23',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  });
  const out: ISTDateParts = {
    year: '0000',
    month: '01',
    day: '01',
    hour: '00',
    minute: '00',
    second: '00',
  };
  for (const part of formatter.formatToParts(d)) {
    if (
      part.type === 'year' ||
      part.type === 'month' ||
      part.type === 'day' ||
      part.type === 'hour' ||
      part.type === 'minute' ||
      part.type === 'second'
    ) {
      out[part.type] = part.value;
    }
  }
  return out;
}

export function formatDateSetting(
  raw?: string | null,
  dateFormat: string = 'DD/MM/YYYY',
  fallback = '',
): string {
  const trimmed = (raw ?? '').trim();
  if (!trimmed) return fallback;

  const dateOnlyMatch = DATE_ONLY_OR_MIDNIGHT_RE.exec(trimmed);
  if (dateOnlyMatch && dateOnlyMatch[1] && dateOnlyMatch[2] && dateOnlyMatch[3]) {
    return formatDateParts(dateOnlyMatch[1], dateOnlyMatch[2], dateOnlyMatch[3], dateFormat);
  }

  const parsed = parseTimestampToDate(trimmed);
  if (!parsed) return trimmed;
  const parts = getISTParts(parsed);
  return formatDateParts(parts.year, parts.month, parts.day, dateFormat);
}

export function formatDateTimeIST(
  raw?: string | null,
  dateFormat: string = 'DD/MM/YYYY',
  options: { includeSeconds?: boolean; fallback?: string } = {},
): string {
  const trimmed = (raw ?? '').trim();
  const fallback = options.fallback ?? '—';
  if (!trimmed) return fallback;

  const parsed = parseTimestampToDate(trimmed);
  if (!parsed) return trimmed;

  const parts = getISTParts(parsed);
  const dateStr = formatDateParts(parts.year, parts.month, parts.day, dateFormat);
  const includeSeconds = options.includeSeconds ?? true;
  const timeStr = includeSeconds
    ? `${parts.hour}:${parts.minute}:${parts.second}`
    : `${parts.hour}:${parts.minute}`;
  return `${dateStr} ${timeStr} IST`;
}

export function formatTransitDateDisplay(dStr?: string): string {
  if (!dStr) return '';
  const months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
  const dateOnlyMatch = DATE_ONLY_OR_MIDNIGHT_RE.exec(dStr.trim());
  if (dateOnlyMatch && dateOnlyMatch[1] && dateOnlyMatch[2] && dateOnlyMatch[3]) {
    const monIdx = Number.parseInt(dateOnlyMatch[2], 10) - 1;
    const mon = months[monIdx] ?? dateOnlyMatch[2];
    return `${dateOnlyMatch[3]}-${mon}-${dateOnlyMatch[1]}`;
  }
  const d = parseTimestampToDate(dStr);
  if (!d) return dStr;
  const parts = getISTParts(d);
  const monIdx = Number.parseInt(parts.month, 10) - 1;
  return `${parts.day}-${months[monIdx] ?? parts.month}-${parts.year}`;
}
