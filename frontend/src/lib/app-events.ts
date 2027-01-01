export type AppActionEvent =
  | { type: 'open-command-palette' }
  | { type: 'open-shortcuts' }
  | { type: 'open-updates' }
  | { type: 'open-copilot'; prompt?: string; autoSend?: boolean }
  | { type: 'security-policy-updated' }
  | { type: 'insurance-updated' }
  | { type: 'toggle-notifications' }
  | { type: 'notifications-refresh' };

const EVENT_NAME = 'im:app-action';

export function emitAppAction(detail: AppActionEvent): void {
  if (typeof window === 'undefined') return;
  window.dispatchEvent(new CustomEvent<AppActionEvent>(EVENT_NAME, { detail }));
}

export function subscribeAppActions(handler: (action: AppActionEvent) => void): () => void {
  if (typeof window === 'undefined') return () => {};
  const listener = (event: Event) => {
    const custom = event as CustomEvent<AppActionEvent>;
    if (custom.detail) {
      handler(custom.detail);
    }
  };
  window.addEventListener(EVENT_NAME, listener);
  return () => window.removeEventListener(EVENT_NAME, listener);
}
