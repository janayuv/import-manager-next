export type CargoCategory = 'LCL' | 'FCL' | 'AIR' | '';

/**
 * Mirrors Go's `expenses.DeriveCargoCategory` for display badges and rule preview.
 * Returns "LCL", "FCL", "AIR", or "" (unknown) from shipment mode and type.
 */
export function deriveCargoCategory(mode?: string, shipmentType?: string): CargoCategory {
  const m = (mode ?? '').trim().toUpperCase();
  const t = (shipmentType ?? '').trim().toUpperCase();

  if (t.includes('LCL') || m.includes('LCL')) {
    return 'LCL';
  }
  if (t.includes('FCL') || m.includes('FCL')) {
    return 'FCL';
  }
  if (
    m === 'AIR' ||
    m === 'COURIER' ||
    t === 'AIR CARGO' ||
    t === 'COURIER' ||
    m.includes('DHL') ||
    t.includes('DHL')
  ) {
    return 'AIR';
  }
  return '';
}

/**
 * Mirrors Go's `expenses.NormalizeIncoterm` for display badges.
 * Returns the first whitespace-delimited token in uppercase (e.g. "CIF Chennai" -> "CIF").
 */
export function normalizeIncoterm(incoterm?: string): string {
  const trimmed = (incoterm ?? '').trim().toUpperCase();
  if (!trimmed) {
    return '';
  }
  return trimmed.split(/\s+/)[0] ?? '';
}
