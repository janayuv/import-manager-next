import * as React from 'react';
import { registerSessionCleanupCallback } from '@/lib/session-cleanup';

interface UnsavedChangesContextValue {
  dirtySources: string[];
  hasUnsavedChanges: boolean;
  setSourceDirty: (key: string, label: string, dirty: boolean) => void;
}

const UnsavedChangesContext = React.createContext<UnsavedChangesContextValue | null>(null);

export function UnsavedChangesProvider({ children }: { children: React.ReactNode }) {
  const [sources, setSources] = React.useState<Record<string, string>>({});

  React.useEffect(() => {
    return registerSessionCleanupCallback(() => {
      setSources({});
    });
  }, []);

  const setSourceDirty = React.useCallback((key: string, label: string, dirty: boolean) => {
    setSources((prev) => {
      const exists = key in prev;
      if (dirty) {
        if (exists && prev[key] === label) return prev;
        return { ...prev, [key]: label };
      }
      if (!exists) return prev;
      const next = { ...prev };
      delete next[key];
      return next;
    });
  }, []);

  const dirtySources = React.useMemo(() => Object.values(sources), [sources]);
  const hasUnsavedChanges = dirtySources.length > 0;

  const value = React.useMemo<UnsavedChangesContextValue>(
    () => ({ dirtySources, hasUnsavedChanges, setSourceDirty }),
    [dirtySources, hasUnsavedChanges, setSourceDirty],
  );

  return (
    <UnsavedChangesContext.Provider value={value}>
      {children}
    </UnsavedChangesContext.Provider>
  );
}

export function useOptionalUnsavedChanges(): UnsavedChangesContextValue | null {
  return React.useContext(UnsavedChangesContext);
}

export function useUnsavedChangesReporter(key: string, label: string, isDirty: boolean): void {
  const ctx = React.useContext(UnsavedChangesContext);
  const setSourceDirty = ctx?.setSourceDirty;

  React.useEffect(() => {
    if (!setSourceDirty) return;
    setSourceDirty(key, label, isDirty);
  }, [setSourceDirty, key, label, isDirty]);

  React.useEffect(() => {
    if (!setSourceDirty) return;
    return () => {
      setSourceDirty(key, label, false);
    };
  }, [setSourceDirty, key, label]);
}
