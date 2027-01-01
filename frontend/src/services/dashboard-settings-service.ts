import * as RawDashboardBindings from '../../bindings/github.com/janayuv/import-manager-next/backend/services/dashboard/service.js';
import * as RawSettingsBindings from '../../bindings/github.com/janayuv/import-manager-next/backend/services/settings/service.js';
import { wrapServiceBindings } from '@/lib/rpc';
import type {
  AppSettingsProfile,
  DashboardActionQueues,
  DashboardActivityItem,
  DashboardAlertItem,
  DashboardArrivingShipmentItem,
  DashboardBOEDonePendingDeliveryItem,
  DashboardDeliveredNoExpenseItem,
  DashboardFilter,
  DashboardKPIs,
  DashboardMonthlyTrend,
  DashboardOverview,
  DashboardStatusCount,
  DashboardSupplierSummary,
  ModuleDisplaySettings,
  NotificationFeed,
  NotificationFeedItem,
  NotificationPreferences,
} from '../../bindings/github.com/janayuv/import-manager-next/backend/models/models.js';

export type {
  AppSettingsProfile,
  DashboardActionQueues,
  DashboardActivityItem,
  DashboardAlertItem,
  DashboardArrivingShipmentItem,
  DashboardBOEDonePendingDeliveryItem,
  DashboardDeliveredNoExpenseItem,
  DashboardFilter,
  DashboardKPIs,
  DashboardMonthlyTrend,
  DashboardOverview,
  DashboardStatusCount,
  DashboardSupplierSummary,
  ModuleDisplaySettings,
  NotificationFeed,
  NotificationFeedItem,
  NotificationPreferences,
};

const DashboardBindings = wrapServiceBindings(RawDashboardBindings);
const SettingsBindings = wrapServiceBindings(RawSettingsBindings);

export const dashboardService = {
  getOverview(filter: DashboardFilter): Promise<DashboardOverview> {
    return DashboardBindings.GetOverview(filter);
  },
  getActionQueues(): Promise<DashboardActionQueues> {
    return DashboardBindings.GetActionQueues();
  },
  getNotificationFeed(): Promise<NotificationFeed> {
    return DashboardBindings.GetNotificationFeed();
  },
  invalidateCache(): Promise<void> {
    return DashboardBindings.InvalidateCache();
  },
  rebuildDailySnapshot(): Promise<string> {
    return DashboardBindings.RebuildDailySnapshot();
  },
};

export const settingsService = {
  getProfile(): Promise<AppSettingsProfile> {
    return SettingsBindings.GetProfile();
  },
  saveProfile(profile: AppSettingsProfile): Promise<AppSettingsProfile> {
    return SettingsBindings.SaveProfile(profile);
  },
  resetModuleDefaults(moduleKey: string): Promise<AppSettingsProfile> {
    return SettingsBindings.ResetModuleDefaults(moduleKey);
  },
};

export function applyThemeProfile(profile: Pick<AppSettingsProfile, 'theme' | 'mode'>): void {
  const root = document.documentElement;
  root.setAttribute('data-theme', profile.theme || 'default');
  const prefersDark =
    typeof window !== 'undefined' &&
    typeof window.matchMedia === 'function' &&
    window.matchMedia('(prefers-color-scheme: dark)').matches;
  const dark = profile.mode === 'dark' || (profile.mode === 'system' && prefersDark);
  root.classList.toggle('dark', dark);
}
