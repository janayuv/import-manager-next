import * as React from 'react';
import { Toaster } from 'sonner';
import { AlertCircle, AlertTriangle, CheckCircle2, Info, Loader2, X } from 'lucide-react';
import { useOptionalNotifications } from '@/contexts/NotificationContext';
import { useOptionalTheme } from '@/contexts/ThemeContext';
import { DEFAULT_NOTIFICATION_PREFERENCES } from '@/lib/notifications';
import { ICON_STROKE_WIDTH } from '@/components/ui/icon';

export function AppToaster() {
  const themeCtx = useOptionalTheme();
  const notifCtx = useOptionalNotifications();

  const mode = themeCtx?.mode ?? 'system';
  const prefs = notifCtx?.preferences ?? DEFAULT_NOTIFICATION_PREFERENCES;
  const duration = prefs.compactMode ? 3500 : 4500;

  return (
    <Toaster
      theme={mode}
      position={prefs.position as 'top-right' | 'bottom-right' | 'top-center' | 'bottom-center'}
      closeButton
      visibleToasts={4}
      gap={10}
      duration={duration}
      className="im-toaster"
      style={{ '--im-toast-duration': `${duration}ms` } as React.CSSProperties}
      icons={{
        success: (
          <span className="flex h-6 w-6 items-center justify-center rounded-md bg-success-subtle text-success">
            <CheckCircle2 className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
          </span>
        ),
        error: (
          <span className="flex h-6 w-6 items-center justify-center rounded-md bg-destructive-subtle text-destructive">
            <AlertCircle className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
          </span>
        ),
        warning: (
          <span className="flex h-6 w-6 items-center justify-center rounded-md bg-warning-subtle text-warning">
            <AlertTriangle className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
          </span>
        ),
        info: (
          <span className="flex h-6 w-6 items-center justify-center rounded-md bg-info-subtle text-info">
            <Info className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
          </span>
        ),
        loading: (
          <span className="flex h-6 w-6 items-center justify-center rounded-md bg-primary/10 text-primary">
            <Loader2 className="h-3.5 w-3.5 animate-spin" strokeWidth={ICON_STROKE_WIDTH} />
          </span>
        ),
        close: <X className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />,
      }}
    />
  );
}
