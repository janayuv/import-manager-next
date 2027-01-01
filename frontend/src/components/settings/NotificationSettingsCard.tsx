import * as React from 'react';
import { Bell, BellOff, Sparkles, Volume2 } from 'lucide-react';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Label } from '@/components/ui/label';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import { useOptionalNotifications } from '@/contexts/NotificationContext';
import { playNotificationChime } from '@/lib/notification-sound';
import {
  DEFAULT_NOTIFICATION_PREFERENCES,
  NOTIFICATION_CATEGORIES,
  NOTIFICATION_PREVIEW_TOAST_CLASS,
  NOTIFICATION_PREVIEW_TOAST_ID,
  VALID_TOAST_POSITIONS,
  type ToastPosition,
} from '@/lib/notifications';
import { cn } from '@/lib/utils';
import type { NotificationPreferences } from '@/services/dashboard-settings-service';

interface NotificationSettingsCardProps {
  canWrite: boolean;
}

export function NotificationSettingsCard({ canWrite }: NotificationSettingsCardProps) {
  const notifCtx = useOptionalNotifications();
  const [fallbackPrefs, setFallbackPrefs] = React.useState<NotificationPreferences>(
    DEFAULT_NOTIFICATION_PREFERENCES,
  );

  const prefs = notifCtx?.preferences ?? fallbackPrefs;

  const applyPatch = (patch: Partial<NotificationPreferences>) => {
    if (notifCtx) {
      void notifCtx.updatePreferences(patch);
      return;
    }
    setFallbackPrefs((prev) => ({ ...prev, ...patch }));
  };

  const toggleCategory = (catId: string) => {
    if (notifCtx) {
      void notifCtx.toggleMutedCategory(catId);
      return;
    }
    setFallbackPrefs((prev) => {
      const exists = prev.mutedCategories.includes(catId);
      return {
        ...prev,
        mutedCategories: exists
          ? prev.mutedCategories.filter((c) => c !== catId)
          : [...prev.mutedCategories, catId],
      };
    });
  };

  const handlePreviewToast = () => {
    toast.success('Notification preview', {
      id: NOTIFICATION_PREVIEW_TOAST_ID,
      className: NOTIFICATION_PREVIEW_TOAST_CLASS,
      description: 'Live preview of your selected position, density, and progress bar.',
    });
  };

  return (
    <Card>
      <CardHeader className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <CardTitle className="flex items-center gap-2 text-base">
            {prefs.quietMode ? (
              <BellOff className="h-4 w-4 text-warning" />
            ) : (
              <Bell className="h-4 w-4 text-primary" />
            )}
            Notifications &amp; Alerts
          </CardTitle>
          <CardDescription>
            Customize toast popups, Quiet Mode, alert chimes, and live Notification Center categories.
          </CardDescription>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => playNotificationChime('test', { bypassThrottle: true })}
          >
            <Volume2 className="mr-1.5 h-3.5 w-3.5" />
            Test Chime
          </Button>
          <Button type="button" variant="secondary" size="sm" onClick={handlePreviewToast}>
            <Sparkles className="mr-1.5 h-3.5 w-3.5" />
            Preview Toast
          </Button>
        </div>
      </CardHeader>

      <CardContent className="space-y-5">
        <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
          <div className="space-y-1.5">
            <Label htmlFor="settings-toast-position">Toast Position</Label>
            <Select
              value={prefs.position}
              onValueChange={(v) => applyPatch({ position: v as ToastPosition })}
            >
              <SelectTrigger id="settings-toast-position" aria-label="Toast Position">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {VALID_TOAST_POSITIONS.map((pos) => (
                  <SelectItem key={pos.value} value={pos.value}>
                    {pos.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>

          <div className="flex items-center justify-between gap-3 rounded-lg border border-border bg-surface-elevated/40 px-3.5 py-2.5">
            <div className="space-y-0.5">
              <Label htmlFor="settings-quiet-mode" className="text-sm font-medium">
                Quiet Mode (Do Not Disturb)
              </Label>
              <p className="text-xs text-muted-foreground">
                Silences routine popups while still logging Activity; errors stay visible.
              </p>
            </div>
            <Switch
              id="settings-quiet-mode"
              aria-label="Quiet Mode"
              checked={prefs.quietMode}
              onCheckedChange={(checked) => applyPatch({ quietMode: checked })}
            />
          </div>

          <div className="flex items-center justify-between gap-3 rounded-lg border border-border bg-surface-elevated/40 px-3.5 py-2.5">
            <div className="space-y-0.5">
              <Label htmlFor="settings-sound-enabled" className="text-sm font-medium">
                Alert Sound Chime
              </Label>
              <p className="text-xs text-muted-foreground">
                Gentle harmonic tone on errors and new critical alerts.
              </p>
            </div>
            <Switch
              id="settings-sound-enabled"
              aria-label="Alert Sound Chime"
              checked={prefs.soundEnabled}
              onCheckedChange={(checked) => applyPatch({ soundEnabled: checked })}
            />
          </div>

          <div className="flex items-center justify-between gap-3 rounded-lg border border-border bg-surface-elevated/40 px-3.5 py-2.5">
            <div className="space-y-0.5">
              <Label htmlFor="settings-progress-bar" className="text-sm font-medium">
                Toast Progress Bar
              </Label>
              <p className="text-xs text-muted-foreground">
                Displays auto-dismiss timer bar (pauses when hovered).
              </p>
            </div>
            <Switch
              id="settings-progress-bar"
              aria-label="Toast Progress Bar"
              checked={prefs.showProgressBar}
              onCheckedChange={(checked) => applyPatch({ showProgressBar: checked })}
            />
          </div>

          <div className="flex items-center justify-between gap-3 rounded-lg border border-border bg-surface-elevated/40 px-3.5 py-2.5">
            <div className="space-y-0.5">
              <Label htmlFor="settings-compact-mode" className="text-sm font-medium">
                Compact Toast Density
              </Label>
              <p className="text-xs text-muted-foreground">
                Tighter toast padding and 3.5s display duration.
              </p>
            </div>
            <Switch
              id="settings-compact-mode"
              aria-label="Compact Toast Density"
              checked={prefs.compactMode}
              onCheckedChange={(checked) => applyPatch({ compactMode: checked })}
            />
          </div>
        </div>

        <div className="space-y-2">
          <div className="flex items-center justify-between">
            <Label className="text-sm font-medium">Active Notification Center Categories</Label>
            <span className="text-xs text-muted-foreground">
              Click a category to mute or unmute its alerts
            </span>
          </div>
          <div className="flex flex-wrap gap-2">
            {NOTIFICATION_CATEGORIES.map((cat) => {
              const muted = prefs.mutedCategories.includes(cat.id);
              return (
                <button
                  key={cat.id}
                  type="button"
                  aria-pressed={!muted}
                  title={cat.description}
                  onClick={() => toggleCategory(cat.id)}
                  className={cn(
                    'cursor-pointer rounded-full border px-3 py-1 text-xs font-medium transition-colors',
                    muted
                      ? 'border-border bg-muted/40 text-muted-foreground line-through'
                      : 'border-primary/30 bg-primary/10 text-primary hover:bg-primary/15',
                  )}
                >
                  {cat.label}
                </button>
              );
            })}
          </div>
        </div>

        {!canWrite && (
          <p className="text-xs text-muted-foreground">
            Your account has read-only database access. Notification preferences are saved locally
            for your user on this device.
          </p>
        )}
      </CardContent>
    </Card>
  );
}
