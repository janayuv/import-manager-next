import * as React from 'react';
import { z } from 'zod';
import { useForm } from 'react-hook-form';
import { zodResolver } from '@hookform/resolvers/zod';
import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import QRCode from 'qrcode';
import { AlertTriangle, CheckCircle2, Copy, Download, KeyRound, RefreshCw, Shield, Unlock, UserCheck } from 'lucide-react';
import { toast } from 'sonner';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { useAuth } from '@/contexts/AuthContext';
import { emitAppAction } from '@/lib/app-events';
import {
  securityService,
  type LabeledLockoutStatus,
  type LockoutStatus,
  type SecurityDashboardMetrics,
  type SecuritySettings,
  type SecurityTrendPoint,
  type SessionInfo,
  type TOTPSetupBeginResult,
  type TOTPStatus,
} from '@/services/security-service';
import type { UserActivityEntry } from '@/services/audit-service';

const policySchema = z.object({
  idleTimeoutMinutes: z.coerce.number().int().min(1).max(1440),
  lockoutThreshold: z.coerce.number().int().min(1).max(20),
  lockoutWindowMinutes: z.coerce.number().int().min(1).max(1440),
  lockoutDurationMinutes: z.coerce.number().int().min(1).max(1440),
  passwordHistoryDepth: z.coerce.number().int().min(1).max(24),
});

const changePasswordSchema = z
  .object({
    currentPassword: z.string().min(1, 'Current password is required'),
    newPassword: z
      .string()
      .min(8, 'New password must be at least 8 characters')
      .regex(/[A-Z]/, 'Include at least one uppercase letter')
      .regex(/[a-z]/, 'Include at least one lowercase letter')
      .regex(/[0-9]/, 'Include at least one digit')
      .regex(/[^A-Za-z0-9]/, 'Include at least one special character'),
    confirmPassword: z.string(),
  })
  .refine((v) => v.newPassword === v.confirmPassword, {
    message: 'New passwords do not match',
    path: ['confirmPassword'],
  });

type PolicyFormValues = z.infer<typeof policySchema>;
type ChangePasswordValues = z.infer<typeof changePasswordSchema>;

export function SecurityCenterPage() {
  const { session } = useAuth();
  const [metrics, setMetrics] = React.useState<SecurityDashboardMetrics | null>(null);
  const [trends, setTrends] = React.useState<SecurityTrendPoint[]>([]);
  const [sessions, setSessions] = React.useState<SessionInfo[]>([]);
  const [lockout, setLockout] = React.useState<LockoutStatus | null>(null);
  const [labeledLockouts, setLabeledLockouts] = React.useState<LabeledLockoutStatus[]>([]);
  const [totpStatus, setTotpStatus] = React.useState<TOTPStatus | null>(null);
  const [totpSetupOpen, setTotpSetupOpen] = React.useState(false);
  const [totpCurrentPassword, setTotpCurrentPassword] = React.useState('');
  const [totpBegin, setTotpBegin] = React.useState<TOTPSetupBeginResult | null>(null);
  const [totpQrDataUrl, setTotpQrDataUrl] = React.useState('');
  const [totpVerifyCode, setTotpVerifyCode] = React.useState('');
  const [totpActionMode, setTotpActionMode] = React.useState<'none' | 'regenerate' | 'disable'>('none');
  const [totpActionPassword, setTotpActionPassword] = React.useState('');
  const [totpBusy, setTotpBusy] = React.useState(false);
  const [issuedRecoveryCodes, setIssuedRecoveryCodes] = React.useState<string[] | null>(null);
  const [savedCodesConfirmed, setSavedCodesConfirmed] = React.useState(false);
  const [events, setEvents] = React.useState<UserActivityEntry[]>([]);
  const [eventsPageSize, setEventsPageSize] = React.useState(5);
  const [eventsCurrentPage, setEventsCurrentPage] = React.useState(1);
  const [policyVersion, setPolicyVersion] = React.useState<number>(1);
  const [loading, setLoading] = React.useState(true);

  React.useEffect(() => {
    setEventsCurrentPage(1);
  }, [eventsPageSize]);

  const totalEventsPages = Math.max(1, Math.ceil(events.length / eventsPageSize));
  const safeEventsPage = Math.min(eventsCurrentPage, totalEventsPages);
  const pagedEvents = React.useMemo(() => {
    const start = (safeEventsPage - 1) * eventsPageSize;
    return events.slice(start, start + eventsPageSize);
  }, [events, safeEventsPage, eventsPageSize]);

  const policyForm = useForm<PolicyFormValues>({
    resolver: zodResolver(policySchema),
    defaultValues: {
      idleTimeoutMinutes: 30,
      lockoutThreshold: 5,
      lockoutWindowMinutes: 15,
      lockoutDurationMinutes: 15,
      passwordHistoryDepth: 5,
    },
  });

  const pwForm = useForm<ChangePasswordValues>({
    resolver: zodResolver(changePasswordSchema),
    defaultValues: { currentPassword: '', newPassword: '', confirmPassword: '' },
  });

  const loadAll = React.useCallback(async () => {
    setLoading(true);
    try {
      const targetUser = session?.username ?? 'admin';
      const [m, t, s, activeSess, lockStatus, authEvents, allLocks, totpSt] = await Promise.all([
        securityService.getSecurityDashboardMetrics(),
        securityService.getSecurityTrendSeries(14),
        securityService.getSecuritySettings(),
        securityService.getActiveSessions(),
        securityService.getLockoutStatus(targetUser),
        securityService.getRecentAuthEvents(50),
        securityService.getAllLockoutStatuses ? Promise.resolve(securityService.getAllLockoutStatuses()).catch(() => []) : Promise.resolve([]),
        securityService.getTOTPStatus ? Promise.resolve(securityService.getTOTPStatus()).catch(() => null) : Promise.resolve(null),
      ]);
      setMetrics(m);
      setTrends(t);
      setSessions(activeSess);
      setLockout(lockStatus);
      setLabeledLockouts(allLocks ?? []);
      setTotpStatus(totpSt);
      setEvents(authEvents);
      setPolicyVersion(s.policyVersion);
      policyForm.reset({
        idleTimeoutMinutes: s.idleTimeoutMinutes,
        lockoutThreshold: s.lockoutThreshold,
        lockoutWindowMinutes: s.lockoutWindowMinutes,
        lockoutDurationMinutes: s.lockoutDurationMinutes,
        passwordHistoryDepth: s.passwordHistoryDepth,
      });
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, [session?.username, policyForm]);

  React.useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const onSavePolicy = async (values: PolicyFormValues) => {
    try {
      const payload: SecuritySettings = {
        ...values,
        policyVersion,
      };
      const updated = await securityService.updateSecuritySettings(payload);
      setPolicyVersion(updated.policyVersion);
      emitAppAction({ type: 'security-policy-updated' });
      toast.success(`Security policy updated (v${updated.policyVersion})`);
      await loadAll();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const onChangePassword = async (values: ChangePasswordValues) => {
    try {
      await securityService.changePassword(values.currentPassword, values.newPassword);
      pwForm.reset();
      toast.success('Administrator password updated');
      await loadAll();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleResetLockout = async (userId: string) => {
    try {
      await securityService.resetAccountLockout(userId);
      toast.success(`Cleared lockout for ${userId}`);
      await loadAll();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleTerminateSession = async (sessionId: string) => {
    try {
      await securityService.terminateSessionForAdmin(sessionId);
      toast.success('Session terminated');
      await loadAll();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleBeginTOTPSetup = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!totpCurrentPassword) {
      toast.error('Current password is required');
      return;
    }
    setTotpBusy(true);
    try {
      const res = await securityService.beginTOTPSetup(totpCurrentPassword);
      const qr = await QRCode.toDataURL(res.otpauthUrl, { width: 180, margin: 1 });
      setTotpBegin(res);
      setTotpQrDataUrl(qr);
      setTotpCurrentPassword('');
      setTotpVerifyCode('');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setTotpBusy(false);
    }
  };

  const handleConfirmTOTPSetup = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!totpVerifyCode.trim()) {
      toast.error('Enter the 6-digit verification code from Google Authenticator');
      return;
    }
    setTotpBusy(true);
    try {
      const codes = await securityService.confirmTOTPSetup(totpVerifyCode.trim());
      setTotpBegin(null);
      setTotpQrDataUrl('');
      setTotpVerifyCode('');
      setTotpSetupOpen(false);
      setSavedCodesConfirmed(false);
      setIssuedRecoveryCodes(codes);
      toast.success('Google Authenticator enabled');
      await loadAll();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setTotpBusy(false);
    }
  };

  const handleRegenerateCodes = async (e: React.FormEvent) => {
    e.preventDefault();
    setTotpBusy(true);
    try {
      const codes = await securityService.regenerateRecoveryCodes(totpActionPassword);
      setTotpActionPassword('');
      setTotpActionMode('none');
      setSavedCodesConfirmed(false);
      setIssuedRecoveryCodes(codes);
      toast.success('Recovery codes regenerated');
      await loadAll();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setTotpBusy(false);
    }
  };

  const handleDisableTOTP = async (e: React.FormEvent) => {
    e.preventDefault();
    setTotpBusy(true);
    try {
      await securityService.disableTOTP(totpActionPassword);
      setTotpActionPassword('');
      setTotpActionMode('none');
      setIssuedRecoveryCodes(null);
      toast.success('Google Authenticator recovery disabled');
      await loadAll();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setTotpBusy(false);
    }
  };

  const handleCopyCodes = async (codes: string[]) => {
    try {
      await navigator.clipboard.writeText(codes.join('\n'));
      toast.success('Recovery codes copied to clipboard');
    } catch {
      toast.error('Failed to copy recovery codes');
    }
  };

  const handleDownloadCodes = (codes: string[]) => {
    const body = [
      'Import Manager — One-Time Recovery Codes',
      'Keep these codes in a safe place. Each code can be used once if you lose access to Google Authenticator.',
      '',
      ...codes,
      '',
    ].join('\n');
    const blob = new Blob([body], { type: 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = 'import-manager-recovery-codes.txt';
    a.click();
    URL.revokeObjectURL(url);
  };

  const effectiveLockouts: LabeledLockoutStatus[] = React.useMemo(() => {
    if (labeledLockouts.length > 0) return labeledLockouts;
    if (lockout) {
      return [
        {
          scope: 'login',
          label: `${lockout.userId || session?.username || 'admin'} (Sign-in)`,
          status: lockout,
        },
      ];
    }
    return [];
  }, [labeledLockouts, lockout, session?.username]);

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">Security Center</h1>
          <p className="text-sm text-muted-foreground">
            Authentication telemetry, Argon2id credentials, lockout controls, and active desktop sessions.
          </p>
        </div>
        <Button variant="outline" onClick={() => void loadAll()} disabled={loading}>
          <RefreshCw className={`h-4 w-4 ${loading ? 'animate-spin' : ''}`} />
          Refresh
        </Button>
      </div>

      <div className="grid gap-4 md:grid-cols-5">
        <Card>
          <CardHeader className="pb-2">
            <CardDescription>Active Sessions</CardDescription>
            <CardTitle className="text-2xl">{metrics?.activeSessions ?? 0}</CardTitle>
          </CardHeader>
        </Card>
        <Card>
          <CardHeader className="pb-2">
            <CardDescription>Locked Accounts</CardDescription>
            <CardTitle className="text-2xl">{metrics?.lockedAccounts ?? 0}</CardTitle>
            {(metrics?.resetLockedAccounts ?? 0) > 0 && (
              <p className="text-xs text-amber-600 dark:text-amber-400">
                + {metrics?.resetLockedAccounts} password reset lock
              </p>
            )}
          </CardHeader>
        </Card>
        <Card>
          <CardHeader className="pb-2">
            <CardDescription>Failed Logins (24h)</CardDescription>
            <CardTitle className="text-2xl">{metrics?.failedLogins24h ?? 0}</CardTitle>
          </CardHeader>
        </Card>
        <Card>
          <CardHeader className="pb-2">
            <CardDescription>Users With Roles</CardDescription>
            <CardTitle className="text-2xl">{metrics?.totalUsersWithRoles ?? 0}</CardTitle>
          </CardHeader>
        </Card>
        <Card>
          <CardHeader className="pb-2">
            <CardDescription>Policy Version</CardDescription>
            <CardTitle className="text-2xl">v{metrics?.policyVersion ?? policyVersion}</CardTitle>
          </CardHeader>
        </Card>
      </div>

      <div className="grid gap-6 lg:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <Shield className="h-4 w-4 text-primary" />
              Authentication &amp; Lockout Trend (14 Days)
            </CardTitle>
          </CardHeader>
          <CardContent className="h-64">
            {trends.length === 0 ? (
              <div className="flex h-full items-center justify-center text-sm text-muted-foreground">
                No authentication events recorded in the last 14 days.
              </div>
            ) : (
              <ResponsiveContainer width="100%" height="100%">
                <BarChart data={trends}>
                  <CartesianGrid strokeDasharray="3 3" stroke="hsl(var(--border))" />
                  <XAxis dataKey="date" tick={{ fontSize: 11 }} />
                  <YAxis allowDecimals={false} tick={{ fontSize: 11 }} />
                  <Tooltip />
                  <Bar dataKey="authEvents" name="Auth Events" fill="#2563eb" radius={[4, 4, 0, 0]} />
                  <Bar dataKey="failedAttempts" name="Failed Attempts" fill="#dc2626" radius={[4, 4, 0, 0]} />
                </BarChart>
              </ResponsiveContainer>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">Security &amp; Lockout Policy</CardTitle>
            <CardDescription>
              Updates increment security policy version ({policyVersion}) and write to the audit trail.
            </CardDescription>
          </CardHeader>
          <CardContent>
            <form onSubmit={policyForm.handleSubmit(onSavePolicy)} className="grid grid-cols-2 gap-4">
              <div className="space-y-1">
                <Label htmlFor="idleTimeoutMinutes">Idle Timeout (mins)</Label>
                <Input id="idleTimeoutMinutes" type="number" {...policyForm.register('idleTimeoutMinutes')} />
              </div>
              <div className="space-y-1">
                <Label htmlFor="lockoutThreshold">Lockout Threshold</Label>
                <Input id="lockoutThreshold" type="number" {...policyForm.register('lockoutThreshold')} />
              </div>
              <div className="space-y-1">
                <Label htmlFor="lockoutWindowMinutes">Attempt Window (mins)</Label>
                <Input id="lockoutWindowMinutes" type="number" {...policyForm.register('lockoutWindowMinutes')} />
              </div>
              <div className="space-y-1">
                <Label htmlFor="lockoutDurationMinutes">Lockout Duration (mins)</Label>
                <Input id="lockoutDurationMinutes" type="number" {...policyForm.register('lockoutDurationMinutes')} />
              </div>
              <div className="col-span-2 space-y-1">
                <Label htmlFor="passwordHistoryDepth">Password History Depth (1-24)</Label>
                <Input id="passwordHistoryDepth" type="number" {...policyForm.register('passwordHistoryDepth')} />
              </div>
              <div className="col-span-2 flex justify-end">
                <Button type="submit" disabled={policyForm.formState.isSubmitting}>
                  Save Security Policy
                </Button>
              </div>
            </form>
          </CardContent>
        </Card>
      </div>

      <div className="grid gap-6 lg:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle className="text-base">Change Administrator Password</CardTitle>
            <CardDescription>
              Enforces complexity rules and prevents reuse of recent historical passwords.
            </CardDescription>
          </CardHeader>
          <CardContent>
            <form onSubmit={pwForm.handleSubmit(onChangePassword)} className="space-y-3">
              <div className="space-y-1">
                <Label htmlFor="currentPassword">Current Password</Label>
                <Input id="currentPassword" type="password" {...pwForm.register('currentPassword')} />
              </div>
              <div className="space-y-1">
                <Label htmlFor="newPassword">New Password</Label>
                <Input id="newPassword" type="password" {...pwForm.register('newPassword')} />
                {pwForm.formState.errors.newPassword && (
                  <p className="text-xs text-destructive">{pwForm.formState.errors.newPassword.message}</p>
                )}
              </div>
              <div className="space-y-1">
                <Label htmlFor="confirmPassword">Confirm New Password</Label>
                <Input id="confirmPassword" type="password" {...pwForm.register('confirmPassword')} />
                {pwForm.formState.errors.confirmPassword && (
                  <p className="text-xs text-destructive">{pwForm.formState.errors.confirmPassword.message}</p>
                )}
              </div>
              <Button type="submit" disabled={pwForm.formState.isSubmitting}>
                Update Password
              </Button>
            </form>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="flex items-center justify-between text-base">
              <span>Account Lockout Status</span>
              {effectiveLockouts.some((l) => l.status.isLocked) ? (
                <Badge variant="destructive">Lock Active</Badge>
              ) : (
                <Badge variant="success">Unlocked</Badge>
              )}
            </CardTitle>
            <CardDescription>
              Sign-in and Password Reset lockout counters are tracked independently.
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="space-y-2">
              {effectiveLockouts.map((entry) => (
                <div
                  key={entry.status.userId}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-md border bg-muted/30 px-3 py-2 text-xs"
                >
                  <div>
                    <p className="font-medium text-foreground">{entry.label}</p>
                    <p className="text-muted-foreground">
                      Failures in window: {entry.status.failureCount} / {entry.status.threshold}
                    </p>
                  </div>
                  <div className="flex items-center gap-2">
                    <Badge variant={entry.status.isLocked ? 'destructive' : 'success'}>
                      {entry.status.isLocked ? `Locked (${entry.status.remainingSecs}s)` : 'Unlocked'}
                    </Badge>
                    {entry.status.isLocked && (
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => void handleResetLockout(entry.status.userId)}
                      >
                        <Unlock className="h-3.5 w-3.5" />
                        Clear Lockout
                      </Button>
                    )}
                  </div>
                </div>
              ))}
            </div>
            <div className="space-y-2">
              <p className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                Active Desktop Sessions
              </p>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>User</TableHead>
                    <TableHead>Role</TableHead>
                    <TableHead>Expires</TableHead>
                    <TableHead stickyActions className="text-right">Action</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {sessions.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={4} className="text-center text-muted-foreground">
                        No active sessions
                      </TableCell>
                    </TableRow>
                  ) : (
                    sessions.map((s) => (
                      <TableRow key={s.sessionId}>
                        <TableCell className="font-medium">
                          <span className="inline-flex items-center gap-1.5">
                            <UserCheck className="h-3.5 w-3.5 text-emerald-600" />
                            {s.username}
                          </span>
                        </TableCell>
                        <TableCell>{s.role}</TableCell>
                        <TableCell className="font-mono text-xs">{s.expiresAt.slice(0, 19)}</TableCell>
                        <TableCell className="text-right">
                          <Button
                            size="sm"
                            variant="outline"
                            onClick={() => void handleTerminateSession(s.sessionId)}
                          >
                            Revoke
                          </Button>
                        </TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </div>
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <CardTitle className="flex items-center gap-2 text-base">
                <KeyRound className="h-4 w-4 text-primary" />
                Password Recovery (Google Authenticator)
              </CardTitle>
              <CardDescription>
                Offline 6-digit TOTP recovery stored inside your encrypted database so it works across all your PCs.
              </CardDescription>
            </div>
            <Badge variant={totpStatus?.enabled ? 'success' : 'outline'}>
              {totpStatus?.enabled ? 'Configured' : 'Not Configured'}
            </Badge>
          </div>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="flex items-start gap-2 rounded-md border border-amber-500/30 bg-amber-500/10 p-3 text-xs text-amber-900 dark:text-amber-200">
            <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
            <div>
              When Google Authenticator is enabled, <code>--recovery</code> mode also requires an authenticator or one-time recovery code. Save your recovery codes safely—if you lose both your phone and all recovery codes, the password cannot be reset.
            </div>
          </div>

          {issuedRecoveryCodes && (
            <div className="space-y-3 rounded-lg border border-emerald-500/40 bg-emerald-500/5 p-4">
              <div className="flex items-center gap-2 text-sm font-semibold text-emerald-700 dark:text-emerald-300">
                <CheckCircle2 className="h-4 w-4" />
                Save Your One-Time Recovery Codes
              </div>
              <p className="text-xs text-muted-foreground">
                Each code can be used once to reset your password if you lose your authenticator device. They will not be shown again.
              </p>
              <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                {issuedRecoveryCodes.map((code) => (
                  <code
                    key={code}
                    className="rounded border bg-background px-2 py-1.5 text-center font-mono text-xs font-semibold"
                  >
                    {code}
                  </code>
                ))}
              </div>
              <div className="flex flex-wrap gap-2">
                <Button type="button" size="sm" variant="outline" onClick={() => void handleCopyCodes(issuedRecoveryCodes)}>
                  <Copy className="h-3.5 w-3.5" />
                  Copy All
                </Button>
                <Button type="button" size="sm" variant="outline" onClick={() => handleDownloadCodes(issuedRecoveryCodes)}>
                  <Download className="h-3.5 w-3.5" />
                  Download .txt
                </Button>
              </div>
              <label className="flex items-center gap-2 text-xs font-medium">
                <input
                  id="totp-saved-codes-checkbox"
                  type="checkbox"
                  className="h-4 w-4 rounded border-input"
                  checked={savedCodesConfirmed}
                  onChange={(e) => setSavedCodesConfirmed(e.target.checked)}
                />
                <span>I have saved my recovery codes in a safe place</span>
              </label>
              <Button
                type="button"
                size="sm"
                disabled={!savedCodesConfirmed}
                onClick={() => {
                  setIssuedRecoveryCodes(null);
                  setSavedCodesConfirmed(false);
                }}
              >
                Done
              </Button>
            </div>
          )}

          {totpStatus?.enabled ? (
            <div className="space-y-3">
              {totpStatus.remainingRecoveryCodes <= 2 && (
                <div className="flex items-start gap-2 rounded-md border border-destructive/40 bg-destructive/10 p-3 text-xs text-destructive">
                  <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
                  <span>
                    Only {totpStatus.remainingRecoveryCodes} recovery code{totpStatus.remainingRecoveryCodes === 1 ? '' : 's'} remaining. Regenerate your recovery codes now to prevent permanent lockout.
                  </span>
                </div>
              )}

              <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border bg-muted/30 p-3 text-xs">
                <div className="space-y-0.5">
                  <p className="font-medium text-foreground">
                    Authenticator linked{totpStatus.confirmedAt ? ` on ${totpStatus.confirmedAt.slice(0, 10)}` : ''}
                  </p>
                  <p className="text-muted-foreground">
                    Remaining unused recovery codes: <strong>{totpStatus.remainingRecoveryCodes}</strong>
                  </p>
                </div>
                <div className="flex flex-wrap gap-2">
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={() => {
                      setTotpActionMode((m) => (m === 'regenerate' ? 'none' : 'regenerate'));
                      setTotpActionPassword('');
                    }}
                  >
                    Regenerate Recovery Codes
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="destructive"
                    onClick={() => {
                      setTotpActionMode((m) => (m === 'disable' ? 'none' : 'disable'));
                      setTotpActionPassword('');
                    }}
                  >
                    Disable Authenticator
                  </Button>
                </div>
              </div>

              {totpActionMode !== 'none' && (
                <form
                  onSubmit={totpActionMode === 'regenerate' ? handleRegenerateCodes : handleDisableTOTP}
                  className="flex flex-wrap items-end gap-2 rounded-md border p-3"
                >
                  <div className="flex-1 min-w-[200px] space-y-1">
                    <Label htmlFor="totp-action-password" className="text-xs">
                      Current Password ({totpActionMode === 'regenerate' ? 'Regenerate Codes' : 'Disable Authenticator'})
                    </Label>
                    <Input
                      id="totp-action-password"
                      type="password"
                      value={totpActionPassword}
                      onChange={(e) => setTotpActionPassword(e.target.value)}
                      required
                    />
                  </div>
                  <Button type="submit" size="sm" variant={totpActionMode === 'disable' ? 'destructive' : 'default'} disabled={totpBusy}>
                    {totpActionMode === 'regenerate' ? 'Confirm Regenerate' : 'Confirm Disable'}
                  </Button>
                  <Button type="button" size="sm" variant="outline" onClick={() => setTotpActionMode('none')}>
                    Cancel
                  </Button>
                </form>
              )}
            </div>
          ) : !issuedRecoveryCodes ? (
            <div className="space-y-3">
              {!totpSetupOpen ? (
                <Button type="button" variant="outline" onClick={() => setTotpSetupOpen(true)}>
                  <KeyRound className="h-4 w-4" />
                  Setup Google Authenticator
                </Button>
              ) : !totpBegin ? (
                <form onSubmit={handleBeginTOTPSetup} className="space-y-3 rounded-md border p-4">
                  <div className="space-y-1">
                    <Label htmlFor="totp-setup-current-password">Verify Current Password</Label>
                    <Input
                      id="totp-setup-current-password"
                      type="password"
                      placeholder="Enter your current password to begin"
                      value={totpCurrentPassword}
                      onChange={(e) => setTotpCurrentPassword(e.target.value)}
                    />
                  </div>
                  <div className="flex gap-2">
                    <Button type="submit" size="sm" disabled={totpBusy}>
                      Generate QR Code
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={() => {
                        setTotpSetupOpen(false);
                        setTotpCurrentPassword('');
                      }}
                    >
                      Cancel
                    </Button>
                  </div>
                </form>
              ) : (
                <form onSubmit={handleConfirmTOTPSetup} className="space-y-4 rounded-md border p-4">
                  <div className="flex flex-col gap-4 sm:flex-row sm:items-center">
                    {totpQrDataUrl && (
                      <img
                        src={totpQrDataUrl}
                        alt="Google Authenticator QR Code"
                        className="h-44 w-44 rounded border bg-white p-2"
                      />
                    )}
                    <div className="space-y-2 text-xs">
                      <p className="font-medium text-foreground">
                        1. Scan this QR code in Google Authenticator (or enter the key manually):
                      </p>
                      <div className="flex items-center gap-2">
                        <code className="rounded border bg-muted px-2 py-1 font-mono text-xs break-all">
                          {totpBegin.secret}
                        </code>
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          onClick={() => {
                            void navigator.clipboard.writeText(totpBegin.secret);
                            toast.success('Secret key copied');
                          }}
                        >
                          <Copy className="h-3.5 w-3.5" />
                        </Button>
                      </div>
                      <p className="text-muted-foreground">Setup expires in 10 minutes.</p>
                    </div>
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor="totp-verify-code">2. 6-Digit Verification Code</Label>
                    <div className="flex gap-2">
                      <Input
                        id="totp-verify-code"
                        placeholder="123456"
                        value={totpVerifyCode}
                        onChange={(e) => setTotpVerifyCode(e.target.value)}
                      />
                      <Button type="submit" size="sm" disabled={totpBusy}>
                        Verify &amp; Enable
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        onClick={() => {
                          setTotpBegin(null);
                          setTotpQrDataUrl('');
                          setTotpSetupOpen(false);
                        }}
                      >
                        Cancel
                      </Button>
                    </div>
                  </div>
                </form>
              )}
            </div>
          ) : null}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="text-base">Recent Security &amp; Authentication Events</CardTitle>
        </CardHeader>
        <CardContent>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Timestamp</TableHead>
                <TableHead>Severity</TableHead>
                <TableHead>Action</TableHead>
                <TableHead>User</TableHead>
                <TableHead>Status</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {events.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={5} className="text-center text-muted-foreground">
                    No authentication activity logged yet.
                  </TableCell>
                </TableRow>
              ) : (
                pagedEvents.map((ev) => (
                  <TableRow key={ev.id}>
                    <TableCell className="font-mono text-xs">{ev.timestamp}</TableCell>
                    <TableCell>
                      <Badge variant={ev.severity === 'CRITICAL' || ev.severity === 'WARNING' ? 'warning' : 'outline'}>
                        {ev.severity}
                      </Badge>
                    </TableCell>
                    <TableCell className="font-mono text-xs">{ev.actionName}</TableCell>
                    <TableCell>{ev.userId}</TableCell>
                    <TableCell>{ev.status}</TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>

          {/* Pagination Controls */}
          <div className="flex flex-col sm:flex-row items-center justify-between gap-3 text-xs text-muted-foreground pt-4 border-t">
            <div className="flex items-center gap-2">
              <span>Rows per page:</span>
              <Select
                value={String(eventsPageSize)}
                onValueChange={(val) => {
                  setEventsPageSize(Number(val));
                  setEventsCurrentPage(1);
                }}
              >
                <SelectTrigger className="h-8 w-[72px] text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="5">5</SelectItem>
                  <SelectItem value="10">10</SelectItem>
                  <SelectItem value="20">20</SelectItem>
                  <SelectItem value="50">50</SelectItem>
                </SelectContent>
              </Select>
              <span>
                Showing {events.length === 0 ? 0 : (safeEventsPage - 1) * eventsPageSize + 1} to{' '}
                {Math.min(safeEventsPage * eventsPageSize, events.length)} of {events.length} events
              </span>
            </div>
            <div className="flex items-center gap-2">
              <Button
                variant="outline"
                size="sm"
                disabled={safeEventsPage <= 1}
                onClick={() => setEventsCurrentPage((p) => Math.max(1, p - 1))}
              >
                Previous
              </Button>
              <span className="text-xs font-medium">
                Page {safeEventsPage} of {totalEventsPages}
              </span>
              <Button
                variant="outline"
                size="sm"
                disabled={safeEventsPage >= totalEventsPages}
                onClick={() => setEventsCurrentPage((p) => Math.min(totalEventsPages, p + 1))}
              >
                Next
              </Button>
            </div>
          </div>
        </CardContent>
      </Card>
    </div>
  );
}
