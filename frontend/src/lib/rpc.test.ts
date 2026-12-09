import { describe, expect, it, vi, beforeEach } from 'vitest';
import { Call } from '@wailsio/runtime';
import {
  isCallGenerationActive,
  parseAuthError,
  registerAuthSessionBridge,
  suppressToastIfSessionEnded,
  wrapServiceBindings,
  type AuthReason,
} from '@/lib/rpc';

function makeRuntimeError(message: string, cause?: unknown): Error {
  const err = new Call.RuntimeError(message);
  if (cause !== undefined) {
    (err as Error & { cause?: unknown }).cause = cause;
  }
  return err;
}

describe('parseAuthError', () => {
  it('extracts structured AuthErrorPayload from @wailsio/runtime RuntimeError.cause object', () => {
    const err = makeRuntimeError('idle timeout exceeded', {
      code: 'UNAUTHENTICATED',
      reason: 'IDLE_TIMEOUT',
      message: 'idle timeout exceeded',
    });

    expect(parseAuthError(err)).toEqual({
      code: 'UNAUTHENTICATED',
      reason: 'IDLE_TIMEOUT',
      message: 'idle timeout exceeded',
    });
  });

  it('defensively parses JSON-stringified RuntimeError.cause', () => {
    const err = makeRuntimeError(
      'session revoked',
      JSON.stringify({
        code: 'UNAUTHENTICATED',
        reason: 'SESSION_REVOKED',
        message: 'session revoked by administrator',
      }),
    );

    expect(parseAuthError(err)).toEqual({
      code: 'UNAUTHENTICATED',
      reason: 'SESSION_REVOKED',
      message: 'session revoked by administrator',
    });
  });

  it('returns null for non-auth errors and plain English messages without cause.code', () => {
    expect(parseAuthError(new Error('authentication required: idle timeout exceeded'))).toBeNull();
    expect(
      parseAuthError(
        makeRuntimeError('database locked', {
          code: 'DB_BUSY',
          reason: 'IDLE_TIMEOUT',
          message: 'database locked',
        }),
      ),
    ).toBeNull();
    expect(parseAuthError(makeRuntimeError('not json', '{invalid json'))).toBeNull();
    expect(parseAuthError('UNAUTHENTICATED')).toBeNull();
    expect(parseAuthError(null)).toBeNull();
  });
});

describe('wrapServiceBindings', () => {
  let unregister: (() => void) | undefined;

  beforeEach(() => {
    unregister?.();
    unregister = undefined;
  });

  it('returns a new object without mutating a frozen ES module namespace', async () => {
    const frozenNamespace = Object.freeze({
      CONSTANT_VALUE: 42,
      Ping: vi.fn().mockResolvedValue('pong'),
    });

    const wrapped = wrapServiceBindings(frozenNamespace);

    expect(wrapped).not.toBe(frozenNamespace);
    expect(wrapped.CONSTANT_VALUE).toBe(42);
    expect(Object.isFrozen(frozenNamespace)).toBe(true);
    await expect(wrapped.Ping()).resolves.toBe('pong');
  });

  it('invokes onUnauthenticated once across 5 concurrent failing calls in the same generation and ignores non-auth errors', async () => {
    let currentGen = 1;
    const onUnauthenticated = vi.fn((_reason: AuthReason, _callGen: number) => {
      currentGen = 2;
    });
    unregister = registerAuthSessionBridge({
      getSessionGeneration: () => currentGen,
      onUnauthenticated,
    });

    const bindings = wrapServiceBindings({
      FailAuth: (i: number) =>
        Promise.reject(
          makeRuntimeError(`unauthenticated ${i}`, {
            code: 'UNAUTHENTICATED',
            reason: 'IDLE_TIMEOUT',
            message: 'idle timeout exceeded',
          }),
        ),
      FailTransient: () => Promise.reject(new Error('network timeout')),
    });

    const authCalls = Array.from({ length: 5 }, (_, i) => bindings.FailAuth(i));
    const results = await Promise.allSettled([...authCalls, bindings.FailTransient()]);

    expect(results.every((r) => r.status === 'rejected')).toBe(true);
    expect(onUnauthenticated).toHaveBeenCalledTimes(1);
    expect(onUnauthenticated).toHaveBeenCalledWith('IDLE_TIMEOUT', 1);
  });

  it('invokes onUnauthenticated only once per generation even if bridge callback does not synchronously advance generation', async () => {
    const onUnauthenticated = vi.fn();
    unregister = registerAuthSessionBridge({
      getSessionGeneration: () => 1,
      onUnauthenticated,
    });

    const bindings = wrapServiceBindings({
      CallOp: () =>
        Promise.reject(
          makeRuntimeError('expired', {
            code: 'UNAUTHENTICATED',
            reason: 'SESSION_EXPIRED',
            message: 'session expired',
          }),
        ),
    });

    await Promise.allSettled([
      bindings.CallOp(),
      bindings.CallOp(),
      bindings.CallOp(),
      bindings.CallOp(),
      bindings.CallOp(),
    ]);

    expect(onUnauthenticated).toHaveBeenCalledTimes(1);
    expect(onUnauthenticated).toHaveBeenCalledWith('SESSION_EXPIRED', 1);
  });

  it('ignores UNAUTHENTICATED failures from calls started in an older session generation', async () => {
    let currentGen = 1;
    const onUnauthenticated = vi.fn();
    unregister = registerAuthSessionBridge({
      getSessionGeneration: () => currentGen,
      onUnauthenticated,
    });

    let rejectStaleCall!: (err: unknown) => void;
    const bindings = wrapServiceBindings({
      SlowOp: () =>
        new Promise((_resolve, reject) => {
          rejectStaleCall = reject;
        }),
    });

    const pending = bindings.SlowOp();
    expect(isCallGenerationActive(1)).toBe(true);

    // Session transitions to generation 2 before the in-flight generation-1 call rejects
    currentGen = 2;
    expect(isCallGenerationActive(1)).toBe(false);
    expect(suppressToastIfSessionEnded(1)).toBe(true);
    expect(suppressToastIfSessionEnded(2)).toBe(false);

    rejectStaleCall(
      makeRuntimeError('old session expired', {
        code: 'UNAUTHENTICATED',
        reason: 'IDLE_TIMEOUT',
        message: 'old session expired',
      }),
    );

    await expect(pending).rejects.toThrow('old session expired');
    expect(onUnauthenticated).not.toHaveBeenCalled();
  });

  it('rejects normally without invoking onUnauthenticated for methods in skipAuthHandling', async () => {
    const onUnauthenticated = vi.fn();
    unregister = registerAuthSessionBridge({
      getSessionGeneration: () => 1,
      onUnauthenticated,
    });

    const bindings = wrapServiceBindings(
      {
        GetSessionStatus: () =>
          Promise.reject(
            makeRuntimeError('not authenticated', {
              code: 'UNAUTHENTICATED',
              reason: 'NOT_AUTHENTICATED',
              message: 'not authenticated',
            }),
          ),
        ProtectedOp: () =>
          Promise.reject(
            makeRuntimeError('revoked', {
              code: 'UNAUTHENTICATED',
              reason: 'SESSION_REVOKED',
              message: 'revoked',
            }),
          ),
      },
      { skipAuthHandling: ['GetSessionStatus'] },
    );

    await expect(bindings.GetSessionStatus()).rejects.toThrow('not authenticated');
    expect(onUnauthenticated).not.toHaveBeenCalled();

    await expect(bindings.ProtectedOp()).rejects.toThrow('revoked');
    expect(onUnauthenticated).toHaveBeenCalledTimes(1);
    expect(onUnauthenticated).toHaveBeenCalledWith('SESSION_REVOKED', 1);
  });
});
