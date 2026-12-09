import { toast } from 'sonner';

export type AuthReason =
  | 'IDLE_TIMEOUT'
  | 'SESSION_EXPIRED'
  | 'SESSION_REVOKED'
  | 'NOT_AUTHENTICATED';

export interface AuthErrorPayload {
  code: 'UNAUTHENTICATED';
  reason: AuthReason;
  message: string;
}

export interface AuthSessionBridge {
  getSessionGeneration: () => number;
  onUnauthenticated: (reason: AuthReason, callGen: number) => void;
}

const VALID_AUTH_REASONS: ReadonlySet<string> = new Set<AuthReason>([
  'IDLE_TIMEOUT',
  'SESSION_EXPIRED',
  'SESSION_REVOKED',
  'NOT_AUTHENTICATED',
]);

let authBridge: AuthSessionBridge | null = null;
let lastNotifiedGeneration: number | null = null;

/**
 * Extracts a structured AuthErrorPayload from a Wails RuntimeError's `cause`
 * (either an object or a JSON-encoded string). Never matches plain error text.
 */
export function parseAuthError(err: unknown): AuthErrorPayload | null {
  if (!err || typeof err !== 'object') {
    return null;
  }

  let cause: unknown = (err as { cause?: unknown }).cause;
  if (typeof cause === 'string') {
    try {
      cause = JSON.parse(cause) as unknown;
    } catch {
      return null;
    }
  }

  if (!cause || typeof cause !== 'object') {
    return null;
  }

  const record = cause as Record<string, unknown>;
  if (record.code !== 'UNAUTHENTICATED') {
    return null;
  }

  const rawReason = typeof record.reason === 'string' ? record.reason : '';
  const reason: AuthReason = VALID_AUTH_REASONS.has(rawReason)
    ? (rawReason as AuthReason)
    : 'NOT_AUTHENTICATED';

  const message =
    typeof record.message === 'string' && record.message.length > 0
      ? record.message
      : err instanceof Error
        ? err.message
        : '';

  return {
    code: 'UNAUTHENTICATED',
    reason,
    message,
  };
}

/**
 * Connects the central RPC layer to AuthContext's session generation tracker
 * and idempotent endSession handler.
 */
export function registerAuthSessionBridge(handlers: AuthSessionBridge): () => void {
  authBridge = handlers;
  lastNotifiedGeneration = null;
  return () => {
    if (authBridge === handlers) {
      authBridge = null;
      lastNotifiedGeneration = null;
    }
  };
}

/**
 * Returns true when the given RPC call generation is still the active session generation.
 * Defaults to true when no AuthSessionBridge is registered (isolated unit tests).
 */
export function isCallGenerationActive(callGen: number): boolean {
  if (!authBridge) {
    return true;
  }
  return callGen > 0 && callGen === authBridge.getSessionGeneration();
}

/**
 * Dismisses active toasts and returns true if the call belongs to an ended session generation.
 */
export function suppressToastIfSessionEnded(callGen: number): boolean {
  if (!isCallGenerationActive(callGen)) {
    toast.dismiss();
    return true;
  }
  return false;
}

function handleRpcAuthError(err: unknown, callGen: number): void {
  if (!authBridge) {
    return;
  }

  const payload = parseAuthError(err);
  if (!payload) {
    return;
  }

  if (callGen <= 0 || callGen !== authBridge.getSessionGeneration()) {
    return;
  }

  if (lastNotifiedGeneration === callGen) {
    return;
  }

  lastNotifiedGeneration = callGen;
  toast.dismiss();
  queueMicrotask(() => {
    toast.dismiss();
  });
  authBridge.onUnauthenticated(payload.reason, callGen);
}

/**
 * Wraps a Wails v3 bindings module namespace or service object into a new object
 * without mutating the source namespace, intercepting typed UNAUTHENTICATED errors
 * per session generation.
 */
export function wrapServiceBindings<T extends object>(
  bindings: T,
  options?: { skipAuthHandling?: ReadonlyArray<keyof T> },
): T {
  const skipSet = new Set<PropertyKey>(options?.skipAuthHandling ?? []);
  const wrapped: Record<string, unknown> = {};

  for (const key of Object.keys(bindings)) {
    const value = (bindings as Record<string, unknown>)[key];
    if (typeof value !== 'function') {
      wrapped[key] = value;
      continue;
    }

    const skipAuth = skipSet.has(key);
    wrapped[key] = async (...args: unknown[]) => {
      const callGen = authBridge?.getSessionGeneration() ?? 0;
      try {
        return await (value as (...fnArgs: unknown[]) => unknown).apply(bindings, args);
      } catch (err) {
        if (!skipAuth) {
          handleRpcAuthError(err, callGen);
        }
        throw err;
      }
    };
  }

  return wrapped as T;
}
