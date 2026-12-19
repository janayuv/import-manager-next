import { describe, expect, it } from 'vitest';
import { deriveCargoCategory, normalizeIncoterm } from '@/lib/expense-conditions';

describe('deriveCargoCategory', () => {
  it('mirrors Go DeriveCargoCategory for LCL, FCL, AIR, and unknown shipments', () => {
    const cases: Array<[string | undefined, string | undefined, 'LCL' | 'FCL' | 'AIR' | '']> = [
      ['Sea', 'LCL', 'LCL'],
      ['SEA', 'lcl', 'LCL'],
      ['LCL', '', 'LCL'],
      ['Sea', 'FCL', 'FCL'],
      ['SEA', 'fcl', 'FCL'],
      ['FCL', '', 'FCL'],
      ['Air', 'Air Cargo', 'AIR'],
      ['AIR', '', 'AIR'],
      ['Courier', 'Courier', 'AIR'],
      ['DHL', '', 'AIR'],
      ['', 'DHL Express', 'AIR'],
      ['Air', 'Dutiable', 'AIR'],
      ['Sea', '', ''],
      ['Road', '', ''],
      ['Rail', 'Breakbulk', ''],
      [undefined, undefined, ''],
    ];

    for (const [mode, shipmentType, expected] of cases) {
      expect(deriveCargoCategory(mode, shipmentType)).toBe(expected);
    }
  });
});

describe('normalizeIncoterm', () => {
  it('mirrors Go NormalizeIncoterm by returning the first uppercase whitespace token', () => {
    expect(normalizeIncoterm('CIF Chennai')).toBe('CIF');
    expect(normalizeIncoterm('  exw  ')).toBe('EXW');
    expect(normalizeIncoterm('fob')).toBe('FOB');
    expect(normalizeIncoterm('*')).toBe('*');
    expect(normalizeIncoterm('   ')).toBe('');
    expect(normalizeIncoterm(undefined)).toBe('');
  });
});
