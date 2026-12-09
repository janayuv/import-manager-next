import { toast } from 'sonner';

export const EXPENSE_DRAFT_STORAGE_BASE = 'im_next_expense_invoice_draft_v1';
export const INVOICE_WIZARD_DRAFT_STORAGE_BASE = 'im_next_invoice_wizard_drafts_v1';
const SETTINGS_PROFILE_STORAGE_KEY = 'im_settings_profile';

const cleanupCallbacks = new Set<() => void>();

/**
 * Returns a localStorage key scoped to the given authenticated userId, or null
 * when unauthenticated so drafts are never shared across user sessions.
 */
export function getUserScopedStorageKey(baseKey: string, userId?: string | null): string | null {
  if (typeof userId !== 'string') {
    return null;
  }
  const normalized = userId.trim();
  if (!normalized) {
    return null;
  }
  return `${baseKey}:${normalized}`;
}

/**
 * Registers a callback to reset volatile in-memory client state when a session ends.
 * Returns an unsubscribe function.
 */
export function registerSessionCleanupCallback(cb: () => void): () => void {
  cleanupCallbacks.add(cb);
  return () => {
    cleanupCallbacks.delete(cb);
  };
}

/**
 * Clears volatile client session caches and active toasts on logout/idle timeout,
 * while preserving UI theme preference (im_theme_profile) and user-scoped drafts.
 */
export function clearClientSessionCaches(): void {
  if (typeof window !== 'undefined') {
    try {
      window.localStorage.removeItem(SETTINGS_PROFILE_STORAGE_KEY);
    } catch {
      // Ignore storage access errors in restricted WebViews.
    }
  }

  for (const cb of Array.from(cleanupCallbacks)) {
    try {
      cb();
    } catch {
      // Isolate cleanup failures so remaining caches still clear.
    }
  }

  toast.dismiss();
}
