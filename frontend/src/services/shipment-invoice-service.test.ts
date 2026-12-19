import { describe, expect, it } from 'vitest';
import { Call } from '@wailsio/runtime';
import { parseFreezeConfirmationError } from '@/services/shipment-invoice-service';

function makeRuntimeError(message: string, cause?: unknown): Error {
  const err = new Call.RuntimeError(message);
  if (cause !== undefined) {
    (err as Error & { cause?: unknown }).cause = cause;
  }
  return err;
}

describe('parseFreezeConfirmationError', () => {
  it('extracts structured payload from Wails RuntimeError.cause object', () => {
    const err = makeRuntimeError('confirmation required to freeze shipment SHP-1', {
      code: 'CONFIRMATION_REQUIRED',
      message: 'confirmation required to freeze shipment SHP-1',
      shipmentId: 'SHP-1',
      missingRequiredExpenses: ['CHA Charges', 'Liner Charges'],
      criteriaWarnings: ['Shipment incoterm is missing'],
    });

    expect(parseFreezeConfirmationError(err)).toEqual({
      code: 'CONFIRMATION_REQUIRED',
      message: 'confirmation required to freeze shipment SHP-1',
      shipmentId: 'SHP-1',
      missingRequiredExpenses: ['CHA Charges', 'Liner Charges'],
      criteriaWarnings: ['Shipment incoterm is missing'],
    });
  });

  it('extracts structured payload from JSON-stringified RuntimeError.cause', () => {
    const err = makeRuntimeError(
      'confirmation required',
      JSON.stringify({
        code: 'CONFIRMATION_REQUIRED',
        shipmentId: 'SHP-2',
        missingRequiredExpenses: ['Freight'],
        criteriaWarnings: [],
      }),
    );

    expect(parseFreezeConfirmationError(err)).toEqual({
      code: 'CONFIRMATION_REQUIRED',
      message: 'confirmation required',
      shipmentId: 'SHP-2',
      missingRequiredExpenses: ['Freight'],
      criteriaWarnings: [],
    });
  });

  it('returns null for non-confirmation errors and invalid inputs', () => {
    expect(parseFreezeConfirmationError(new Error('confirmation required'))).toBeNull();
    expect(
      parseFreezeConfirmationError(
        makeRuntimeError('unauthenticated', {
          code: 'UNAUTHENTICATED',
          reason: 'IDLE_TIMEOUT',
        }),
      ),
    ).toBeNull();
    expect(parseFreezeConfirmationError(makeRuntimeError('bad json', '{not-json'))).toBeNull();
    expect(parseFreezeConfirmationError(null)).toBeNull();
    expect(parseFreezeConfirmationError('CONFIRMATION_REQUIRED')).toBeNull();
  });
});
