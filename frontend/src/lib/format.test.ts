import { describe, expect, it } from 'vitest';
import {
  formatCompactINR,
  formatCurr,
  formatCurrencyAmount,
  formatDateSetting,
  formatDateTimeIST,
  formatINR,
} from './format';

describe('format helpers', () => {
  it('uses Indian lakh/crore grouping only for INR and international grouping for foreign currencies', () => {
    expect(formatINR(330948396.5)).toBe('₹33,09,48,396.50');
    expect(formatCurrencyAmount(357397917, 'INR', { minimumFractionDigits: 0, maximumFractionDigits: 0 })).toBe(
      'INR 35,73,97,917',
    );
    expect(formatCurrencyAmount(25747200, 'KRW')).toBe('KRW 25,747,200.00');
    expect(formatCurrencyAmount(1250000, 'USD')).toBe('USD 1,250,000.00');
    expect(formatCurr(25747200, 'KRW')).toBe('25,747,200.00 KRW');
    expect(formatCurr(250000, 'INR')).toBe('2,50,000.00 INR');
  });

  it('formats large INR amounts compactly in Cr/L/K', () => {
    expect(formatCompactINR(330948396.5)).toBe('₹33.09 Cr');
    expect(formatCompactINR(3688584)).toBe('₹36.89 L');
    expect(formatCompactINR(32000)).toBe('₹32.0 K');
    expect(formatCompactINR(850)).toBe('₹850');
  });

  it('formats date-only and midnight ISO strings according to setting without timezone day shift', () => {
    expect(formatDateSetting('2026-11-10', 'DD/MM/YYYY')).toBe('10/11/2026');
    expect(formatDateSetting('2026-11-10T00:00:00Z', 'DD/MM/YYYY')).toBe('10/11/2026');
    expect(formatDateSetting('2026-11-10T00:00:00Z', 'YYYY-MM-DD')).toBe('2026-11-10');
    expect(formatDateSetting('2026-11-10T00:00:00Z', 'MM/DD/YYYY')).toBe('11/10/2026');
    expect(formatDateSetting('', 'DD/MM/YYYY', '—')).toBe('—');
  });

  it('formats UTC RFC3339 and SQLite timestamps in IST using Date Display Format', () => {
    expect(formatDateTimeIST('2026-12-13T00:12:58Z', 'DD/MM/YYYY')).toBe('13/12/2026 05:42:58 IST');
    expect(formatDateTimeIST('2026-12-12 20:44:36', 'DD/MM/YYYY')).toBe('13/12/2026 02:14:36 IST');
    expect(formatDateTimeIST('2026-12-12 20:44:36', 'YYYY-MM-DD')).toBe('2026-12-13 02:14:36 IST');
    expect(formatDateTimeIST('2026-12-12 20:44:36', 'MM/DD/YYYY')).toBe('12/13/2026 02:14:36 IST');
  });
});
