import * as React from 'react';
import { useNavigate } from 'react-router-dom';
import {
  AlertTriangle,
  BadgePercent,
  CheckCircle2,
  ExternalLink,
  Eye,
  FileDown,
  FileSpreadsheet,
  Globe2,
  Layers,
  Lightbulb,
  Loader2,
  RefreshCw,
  RotateCcw,
  Search,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  TrendingDown,
} from 'lucide-react';
import { AIInsightBriefCard } from '@/components/ai/AIInsightBriefCard';
import { aiService, type AIInsightBriefResult } from '@/services/ai-service';
import {
  Bar,
  BarChart,
  CartesianGrid,
  Legend,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts';
import { toast } from 'sonner';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { ICON_STROKE_WIDTH } from '@/components/ui/icon';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { PageHeader } from '@/components/ui/page-header';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { SkeletonCard, SkeletonChart, SkeletonTable } from '@/components/ui/skeleton';
import { EmptyState, ErrorState } from '@/components/ui/state-view';
import { Switch } from '@/components/ui/switch';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { useCompany } from '@/contexts/CompanyContext';
import { useModuleSettings } from '@/contexts/ThemeContext';
import { exportCEPASavingsExcel, exportCEPASavingsPdf } from '@/lib/cepa-export';
import { downloadTextFile } from '@/lib/download';
import { formatCompactINR, formatINR } from '@/lib/format';
import { cepaService } from '@/services/cepa-service';
import { supplierService, type Supplier } from '@/services/master-service';
import type { CEPASavingsBOERow, CEPASavingsFilter, CEPASavingsReport } from '@/types/cepa';

const EMPTY_FILTER: CEPASavingsFilter = {
  startDate: '',
  endDate: '',
  tradeAgreement: '',
  supplierId: '',
  countryOfOrigin: '',
  onlyReconciled: false,
  search: '',
};

function formatCompactWithTooltip(value: number | undefined | null): string {
  const safe = value ?? 0;
  return Math.abs(safe) >= 1e5 ? formatCompactINR(safe) : formatINR(safe);
}

export function CEPASavingsPage() {
  const navigate = useNavigate();
  const { currentCompany } = useCompany();
  const { itemsPerPage: pageSize } = useModuleSettings('cepaSavings');

  const [filter, setFilter] = React.useState<CEPASavingsFilter>(EMPTY_FILTER);
  const [report, setReport] = React.useState<CEPASavingsReport | null>(null);
  const [suppliers, setSuppliers] = React.useState<Supplier[]>([]);
  const [loading, setLoading] = React.useState(false);
  const [error, setError] = React.useState<string | null>(null);
  const [activeTab, setActiveTab] = React.useState('overview');

  const [boePage, setBoePage] = React.useState(1);
  const [partPage, setPartPage] = React.useState(1);
  const [inspectBoe, setInspectBoe] = React.useState<CEPASavingsBOERow | null>(null);
  const [aiReview, setAiReview] = React.useState<AIInsightBriefResult | null>(null);
  const [reviewingAI, setReviewingAI] = React.useState(false);

  const handleAnalyzeCepaAI = async () => {
    if (!report) return;
    setReviewingAI(true);
    try {
      const payload = {
        kpis: report.kpis,
        complianceIssues: (report.complianceIssues ?? []).slice(0, 10),
        missedOpportunities: (report.missedOpportunities ?? []).slice(0, 10).map((m) => ({
          beNumber: m.beNumber,
          countryOfOrigin: m.countryOfOrigin,
          partNumber: m.partNumber,
          hsnCode: m.hsnCode,
          assessableValue: m.assessableValue,
          appliedBcdRate: m.appliedBcdRate,
          paidBcdAmount: m.paidBcdAmount,
          suggestedAgreement: m.suggestedAgreement,
        })),
      };
      const res = await aiService.analyzeCepaOpportunities(JSON.stringify(payload));
      setAiReview(res);
      toast.success(
        res.cached
          ? 'Loaded cached CEPA AI review'
          : `CEPA review generated (${res.modelUsed || 'OpenRouter'})`,
      );
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to run CEPA AI review');
    } finally {
      setReviewingAI(false);
    }
  };

  React.useEffect(() => {
    void supplierService
      .list({
        search: '',
        status: 'active',
        sortBy: 'supplierName',
        sortDir: 'asc',
        page: 1,
        pageSize: 500,
      })
      .then((res) => setSuppliers(res.items ?? []))
      .catch(() => {});
  }, []);

  const loadReport = React.useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const data = await cepaService.getSavingsReport(filter);
      setReport(data);
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      setError(msg);
      toast.error(`Failed to load CEPA savings: ${msg}`);
    } finally {
      setLoading(false);
    }
  }, [filter]);

  React.useEffect(() => {
    void loadReport();
  }, [loadReport]);

  React.useEffect(() => {
    setBoePage(1);
    setPartPage(1);
  }, [filter, pageSize]);

  const handleExportCsv = async () => {
    try {
      const csv = await cepaService.exportSavingsCsv(filter);
      downloadTextFile('cepa_savings_details.csv', csv);
      toast.success('Exported CEPA Savings CSV');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleExportExcel = async () => {
    if (!report) return;
    try {
      await exportCEPASavingsExcel(report);
      toast.success('Exported CEPA Savings Excel workbook');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleExportPdf = async () => {
    if (!report) return;
    try {
      await exportCEPASavingsPdf(report, currentCompany?.name);
      toast.success('Exported CEPA Savings PDF report');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const boeRows = report?.boeRows ?? [];
  const totalBoePages = Math.max(1, Math.ceil(boeRows.length / pageSize));
  const currentBoePage = Math.min(boePage, totalBoePages);
  const pagedBoeRows = React.useMemo(() => {
    const start = (currentBoePage - 1) * pageSize;
    return boeRows.slice(start, start + pageSize);
  }, [boeRows, currentBoePage, pageSize]);

  const partRows = report?.byPart ?? [];
  const totalPartPages = Math.max(1, Math.ceil(partRows.length / pageSize));
  const currentPartPage = Math.min(partPage, totalPartPages);
  const pagedPartRows = React.useMemo(() => {
    const start = (currentPartPage - 1) * pageSize;
    return partRows.slice(start, start + pageSize);
  }, [partRows, currentPartPage, pageSize]);

  const k = report?.kpis;

  return (
    <div className="ui-page-stack">
      <PageHeader
        title={
          <span className="flex items-center gap-2">
            <BadgePercent className="h-6 w-6 text-primary" strokeWidth={ICON_STROKE_WIDTH} />
            CEPA Savings Details
          </span>
        }
        description="Analyze CEPA preferential duty savings (BCD & cascading SWS only), Certificate of Origin compliance, and unclaimed FTA opportunities."
        actions={
          <>
            <Button variant="outline" size="sm" onClick={() => void loadReport()} disabled={loading}>
              <RefreshCw
                className={`h-4 w-4 ${loading ? 'animate-spin' : ''}`}
                strokeWidth={ICON_STROKE_WIDTH}
              />
              Refresh
            </Button>
            <Button
              variant="outline"
              size="sm"
              onClick={() => void handleAnalyzeCepaAI()}
              disabled={!report || reviewingAI}
            >
              {reviewingAI ? (
                <Loader2 className="h-4 w-4 animate-spin" strokeWidth={ICON_STROKE_WIDTH} />
              ) : (
                <Sparkles className="h-4 w-4 text-primary" strokeWidth={ICON_STROKE_WIDTH} />
              )}
              {reviewingAI ? 'Reviewing...' : 'AI CEPA Review'}
            </Button>
            <Button
              variant="outline"
              size="sm"
              onClick={() => void handleExportCsv()}
              disabled={!report || report.boeRows.length === 0}
            >
              <FileDown className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
              CSV
            </Button>
            <Button
              variant="outline"
              size="sm"
              onClick={() => void handleExportExcel()}
              disabled={!report || report.boeRows.length === 0}
            >
              <FileSpreadsheet className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
              Excel
            </Button>
            <Button
              variant="outline"
              size="sm"
              onClick={() => void handleExportPdf()}
              disabled={!report || report.boeRows.length === 0}
            >
              <FileDown className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
              PDF
            </Button>
          </>
        }
      />

      {/* Filter Bar */}
      <Card>
        <CardContent className="pt-4">
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-6">
            <div className="space-y-1">
              <Label htmlFor="cepa-start-date" className="text-xs">
                From BOE Date
              </Label>
              <Input
                id="cepa-start-date"
                type="date"
                className="h-8 text-xs"
                value={filter.startDate}
                onChange={(e) => setFilter((f) => ({ ...f, startDate: e.target.value }))}
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor="cepa-end-date" className="text-xs">
                To BOE Date
              </Label>
              <Input
                id="cepa-end-date"
                type="date"
                className="h-8 text-xs"
                value={filter.endDate}
                onChange={(e) => setFilter((f) => ({ ...f, endDate: e.target.value }))}
              />
            </div>

            <div className="space-y-1">
              <Label className="text-xs">Trade Agreement</Label>
              <Select
                value={filter.tradeAgreement || 'ALL'}
                onValueChange={(val) =>
                  setFilter((f) => ({ ...f, tradeAgreement: val === 'ALL' ? '' : val }))
                }
              >
                <SelectTrigger className="h-8 text-xs" aria-label="Trade Agreement filter">
                  <SelectValue placeholder="All Agreements" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="ALL">All Agreements</SelectItem>
                  {(report?.tradeAgreements ?? []).map((ag) => (
                    <SelectItem key={ag} value={ag}>
                      {ag}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            <div className="space-y-1">
              <Label className="text-xs">Origin Country</Label>
              <Select
                value={filter.countryOfOrigin || 'ALL'}
                onValueChange={(val) =>
                  setFilter((f) => ({ ...f, countryOfOrigin: val === 'ALL' ? '' : val }))
                }
              >
                <SelectTrigger className="h-8 text-xs" aria-label="Origin Country filter">
                  <SelectValue placeholder="All Origins" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="ALL">All Origins</SelectItem>
                  {(report?.countries ?? []).map((c) => (
                    <SelectItem key={c} value={c}>
                      {c}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            <div className="space-y-1">
              <Label className="text-xs">Supplier</Label>
              <Select
                value={filter.supplierId || 'ALL'}
                onValueChange={(val) =>
                  setFilter((f) => ({ ...f, supplierId: val === 'ALL' ? '' : val }))
                }
              >
                <SelectTrigger className="h-8 text-xs" aria-label="Supplier filter">
                  <SelectValue placeholder="All Suppliers" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="ALL">All Suppliers</SelectItem>
                  {suppliers.map((s) => (
                    <SelectItem key={s.id} value={s.id}>
                      {s.supplierName}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            <div className="space-y-1">
              <Label htmlFor="cepa-search" className="text-xs">
                Search BE / Part / HSN / COO
              </Label>
              <div className="relative">
                <Search className="absolute left-2.5 top-2 h-3.5 w-3.5 text-muted-foreground" />
                <Input
                  id="cepa-search"
                  className="h-8 pl-8 text-xs"
                  placeholder="Part, BE No, COO..."
                  value={filter.search}
                  onChange={(e) => setFilter((f) => ({ ...f, search: e.target.value }))}
                />
              </div>
            </div>
          </div>

          <div className="mt-3 flex flex-wrap items-center justify-between gap-3 border-t border-border/60 pt-3">
            <div className="flex items-center gap-2">
              <Switch
                id="cepa-reconciled-only"
                aria-label="Reconciled BOEs only"
                checked={filter.onlyReconciled}
                onCheckedChange={(checked) =>
                  setFilter((f) => ({ ...f, onlyReconciled: Boolean(checked) }))
                }
              />
              <Label htmlFor="cepa-reconciled-only" className="text-xs font-normal">
                Reconciled BOEs only
              </Label>
            </div>
            <Button
              variant="ghost"
              size="sm"
              className="h-7 gap-1 text-xs"
              onClick={() => setFilter(EMPTY_FILTER)}
            >
              <RotateCcw className="h-3.5 w-3.5" />
              Reset Filters
            </Button>
          </div>
        </CardContent>
      </Card>

      {error && (
        <ErrorState
          title="Unable to compute CEPA savings"
          message={error}
          onRetry={() => void loadReport()}
        />
      )}

      {loading && !report && (
        <div className="space-y-6">
          <div className="ui-grid-cards">
            <SkeletonCard />
            <SkeletonCard />
            <SkeletonCard />
            <SkeletonCard />
          </div>
          <SkeletonChart />
          <SkeletonTable rows={5} />
        </div>
      )}

      {report && k && (
        <>
          {aiReview && (
            <AIInsightBriefCard
              brief={aiReview}
              fallbackTitle="AI CEPA & Origin Compliance Review"
              onDismiss={() => setAiReview(null)}
            />
          )}

          {/* KPI Strip (BCD + SWS Only) */}
          <div className="ui-grid-cards">
            <Card>
              <CardHeader className="flex flex-row items-center justify-between pb-2">
                <CardDescription>Total CEPA Savings (BCD + SWS)</CardDescription>
                <TrendingDown className="h-4 w-4 text-emerald-500" />
              </CardHeader>
              <CardContent>
                <div
                  className="text-2xl font-bold text-emerald-600 dark:text-emerald-400 break-words tabular-nums"
                  title={formatINR(k.totalSavings)}
                >
                  {formatCompactWithTooltip(k.totalSavings)}
                </div>
                <p className="mt-1 text-xs text-muted-foreground break-words">
                  Std {formatCompactWithTooltip(k.standardDutyTotal)} &rarr; CEPA{' '}
                  {formatCompactWithTooltip(k.cepaDutyTotal)}
                </p>
              </CardContent>
            </Card>

            <Card>
              <CardHeader className="flex flex-row items-center justify-between pb-2">
                <CardDescription>BCD vs. Cascading SWS Saved</CardDescription>
                <Layers className="h-4 w-4 text-primary" />
              </CardHeader>
              <CardContent>
                <div className="text-2xl font-bold break-words tabular-nums" title={formatINR(k.bcdSavings)}>
                  {formatCompactWithTooltip(k.bcdSavings)}
                </div>
                <p className="mt-1 text-xs text-muted-foreground break-words">
                  BCD Saved + {formatCompactWithTooltip(k.swsSavings)} SWS Saved
                </p>
              </CardContent>
            </Card>

            <Card>
              <CardHeader className="flex flex-row items-center justify-between pb-2">
                <CardDescription>CEPA Assessable Value &amp; Rate</CardDescription>
                <Globe2 className="h-4 w-4 text-muted-foreground" />
              </CardHeader>
              <CardContent>
                <div
                  className="text-2xl font-bold break-words tabular-nums"
                  title={formatINR(k.totalAssessableValue)}
                >
                  {formatCompactWithTooltip(k.totalAssessableValue)}
                </div>
                <p className="mt-1 text-xs text-muted-foreground">
                  Effective BCD: {k.effectiveStandardBcdRate.toFixed(2)}% &rarr;{' '}
                  <span className="font-semibold text-emerald-600 dark:text-emerald-400">
                    {k.effectiveCepaBcdRate.toFixed(2)}%
                  </span>{' '}
                  ({k.totalCepaBoes} BOEs · {k.totalCepaLines} lines)
                </p>
              </CardContent>
            </Card>

            <Card>
              <CardHeader className="flex flex-row items-center justify-between pb-2">
                <CardDescription>COO Compliance &amp; Alerts</CardDescription>
                {k.cooMissingBoes > 0 ? (
                  <ShieldAlert className="h-4 w-4 text-amber-500" />
                ) : (
                  <ShieldCheck className="h-4 w-4 text-emerald-500" />
                )}
              </CardHeader>
              <CardContent>
                <div className="flex items-baseline gap-2">
                  <span className="text-2xl font-bold">{k.cooCompliancePercent.toFixed(0)}%</span>
                  <span className="text-xs text-muted-foreground">
                    ({k.cooDocumentedBoes}/{k.totalCepaBoes} BOEs documented)
                  </span>
                </div>
                <p className="mt-1 text-xs text-muted-foreground">
                  {k.complianceIssueCount} audit alert{k.complianceIssueCount === 1 ? '' : 's'} &middot;{' '}
                  {k.missedOpportunityCount} missed FTA line{k.missedOpportunityCount === 1 ? '' : 's'}
                </p>
              </CardContent>
            </Card>
          </div>

          <Tabs value={activeTab} onValueChange={setActiveTab} className="space-y-4">
            <TabsList className="flex flex-wrap">
              <TabsTrigger value="overview">Overview &amp; Trends</TabsTrigger>
              <TabsTrigger value="boe-ledger">
                BOE Ledger ({report.boeRows.length})
              </TabsTrigger>
              <TabsTrigger value="parts">
                Part &amp; HSN Savings ({report.byPart.length})
              </TabsTrigger>
              <TabsTrigger value="compliance">
                Compliance &amp; Opportunities (
                {report.complianceIssues.length + report.missedOpportunities.length})
              </TabsTrigger>
            </TabsList>

            {/* Tab 1: Overview & Trends */}
            <TabsContent value="overview" className="space-y-4">
              <Card>
                <CardHeader>
                  <CardTitle className="text-base">Monthly CEPA Duty Savings (BCD + SWS)</CardTitle>
                  <CardDescription>
                    Monthly breakdown of Basic Customs Duty (BCD) and cascading 10% Social Welfare Surcharge (SWS) saved under CEPA. IGST is excluded as it is ITC-creditable and unchanged by CEPA.
                  </CardDescription>
                </CardHeader>
                <CardContent>
                  {report.monthlyTrend.length === 0 ? (
                    <EmptyState
                      title="No CEPA savings data yet"
                      description="Select CEPA as the calculation method in BOE Entry for any shipment line item to track preferential BCD & SWS savings."
                    />
                  ) : (
                    <div className="h-72 w-full">
                      <ResponsiveContainer width="100%" height="100%">
                        <BarChart data={report.monthlyTrend}>
                          <CartesianGrid strokeDasharray="3 3" opacity={0.25} />
                          <XAxis dataKey="period" tick={{ fontSize: 12 }} />
                          <YAxis tick={{ fontSize: 12 }} />
                          <Tooltip
                            formatter={(val: number) => formatINR(Number(val))}
                          />
                          <Legend />
                          <Bar
                            dataKey="bcdSavings"
                            name="BCD Saved"
                            stackId="savings"
                            fill="#10b981"
                          />
                          <Bar
                            dataKey="swsSavings"
                            name="SWS Saved"
                            stackId="savings"
                            fill="#0ea5e9"
                          />
                        </BarChart>
                      </ResponsiveContainer>
                    </div>
                  )}
                </CardContent>
              </Card>

              <div className="grid gap-4 lg:grid-cols-2">
                <Card>
                  <CardHeader>
                    <CardTitle className="text-base">Savings by Trade Agreement</CardTitle>
                    <CardDescription>
                      Distribution of BCD + SWS duty savings across FTAs / CEPAs.
                    </CardDescription>
                  </CardHeader>
                  <CardContent className="overflow-x-auto">
                    {report.byAgreement.length === 0 ? (
                      <p className="text-xs text-muted-foreground">No agreements recorded.</p>
                    ) : (
                      <Table>
                        <TableHeader>
                          <TableRow>
                            <TableHead>Trade Agreement</TableHead>
                            <TableHead className="text-right">BOEs</TableHead>
                            <TableHead className="text-right">BCD Saved</TableHead>
                            <TableHead className="text-right">SWS Saved</TableHead>
                            <TableHead className="text-right">Total Saved</TableHead>
                            <TableHead className="text-right">Share</TableHead>
                          </TableRow>
                        </TableHeader>
                        <TableBody>
                          {report.byAgreement.map((ag) => (
                            <TableRow key={ag.tradeAgreement}>
                              <TableCell className="min-w-[150px] max-w-[230px] whitespace-normal text-xs font-medium leading-snug">
                                {ag.tradeAgreement}
                              </TableCell>
                              <TableCell className="text-right font-mono text-xs tabular-nums">
                                {ag.boeCount}
                              </TableCell>
                              <TableCell
                                className="text-right font-mono text-xs tabular-nums whitespace-nowrap"
                                title={formatINR(ag.bcdSavings)}
                              >
                                {formatCompactWithTooltip(ag.bcdSavings)}
                              </TableCell>
                              <TableCell
                                className="text-right font-mono text-xs tabular-nums whitespace-nowrap"
                                title={formatINR(ag.swsSavings)}
                              >
                                {formatCompactWithTooltip(ag.swsSavings)}
                              </TableCell>
                              <TableCell
                                className="text-right font-mono text-xs font-semibold text-emerald-600 dark:text-emerald-400 tabular-nums whitespace-nowrap"
                                title={formatINR(ag.totalSavings)}
                              >
                                {formatCompactWithTooltip(ag.totalSavings)}
                              </TableCell>
                              <TableCell className="text-right font-mono text-xs tabular-nums whitespace-nowrap">
                                {ag.sharePercent.toFixed(1)}%
                              </TableCell>
                            </TableRow>
                          ))}
                        </TableBody>
                      </Table>
                    )}
                  </CardContent>
                </Card>

                <Card>
                  <CardHeader>
                    <CardTitle className="text-base">Savings by Supplier &amp; Origin</CardTitle>
                    <CardDescription>
                      Top overseas suppliers generating CEPA BCD &amp; SWS duty benefits.
                    </CardDescription>
                  </CardHeader>
                  <CardContent className="overflow-x-auto">
                    {report.bySupplier.length === 0 ? (
                      <p className="text-xs text-muted-foreground">No suppliers recorded.</p>
                    ) : (
                      <Table>
                        <TableHeader>
                          <TableRow>
                            <TableHead>Supplier</TableHead>
                            <TableHead>Origin</TableHead>
                            <TableHead className="text-right">BOEs</TableHead>
                            <TableHead className="text-right">BCD Saved</TableHead>
                            <TableHead className="text-right">Total Saved (BCD+SWS)</TableHead>
                          </TableRow>
                        </TableHeader>
                        <TableBody>
                          {report.bySupplier.map((sup) => (
                            <TableRow key={`${sup.supplierId}-${sup.supplierName}`}>
                              <TableCell className="min-w-[140px] max-w-[220px] whitespace-normal text-xs font-medium leading-snug">
                                {sup.supplierName}
                              </TableCell>
                              <TableCell className="text-xs text-muted-foreground">
                                {sup.countryOfOrigin || '—'}
                              </TableCell>
                              <TableCell className="text-right font-mono text-xs tabular-nums">
                                {sup.boeCount}
                              </TableCell>
                              <TableCell
                                className="text-right font-mono text-xs tabular-nums whitespace-nowrap"
                                title={formatINR(sup.bcdSavings)}
                              >
                                {formatCompactWithTooltip(sup.bcdSavings)}
                              </TableCell>
                              <TableCell
                                className="text-right font-mono text-xs font-semibold text-emerald-600 dark:text-emerald-400 tabular-nums whitespace-nowrap"
                                title={formatINR(sup.totalSavings)}
                              >
                                {formatCompactWithTooltip(sup.totalSavings)}
                              </TableCell>
                            </TableRow>
                          ))}
                        </TableBody>
                      </Table>
                    )}
                  </CardContent>
                </Card>
              </div>
            </TabsContent>

            {/* Tab 2: BOE Ledger */}
            <TabsContent value="boe-ledger" className="space-y-4">
              <Card>
                <CardHeader>
                  <CardTitle className="text-base">Bill of Entry CEPA Savings Ledger</CardTitle>
                  <CardDescription>
                    Counterfactual Standard (BCD + SWS) vs. CEPA assessed (BCD + SWS) per Bill of Entry, including COO audit status.
                  </CardDescription>
                </CardHeader>
                <CardContent>
                  {boeRows.length === 0 ? (
                    <EmptyState
                      title="No CEPA Bills of Entry found"
                      description="Adjust your filters or compute a BOE with calculation method set to CEPA."
                    />
                  ) : (
                    <>
                      <div className="overflow-x-auto">
                        <Table>
                          <TableHeader>
                            <TableRow>
                              <TableHead>BE No / Date</TableHead>
                              <TableHead>Supplier / Invoice</TableHead>
                              <TableHead>Trade Agreement</TableHead>
                              <TableHead>COO Verification</TableHead>
                              <TableHead className="text-right">Assessable</TableHead>
                              <TableHead className="text-right">Std &rarr; CEPA (BCD+SWS)</TableHead>
                              <TableHead className="text-right">BCD Saved</TableHead>
                              <TableHead className="text-right">SWS Saved</TableHead>
                              <TableHead className="text-right">Total Saved</TableHead>
                              <TableHead stickyActions className="text-right">Actions</TableHead>
                            </TableRow>
                          </TableHeader>
                          <TableBody>
                            {pagedBoeRows.map((row) => (
                              <TableRow key={row.boeCalcId}>
                                <TableCell>
                                  <div className="font-mono text-xs font-semibold">
                                    {row.beNumber || 'Pending BE'}
                                  </div>
                                  <div className="text-[11px] text-muted-foreground">
                                    {row.beDate || '—'} {row.location ? `· ${row.location}` : ''}
                                  </div>
                                </TableCell>
                                <TableCell>
                                  <div className="text-xs font-medium">{row.supplierName}</div>
                                  <div className="text-[11px] text-muted-foreground">
                                    {row.invoiceNumber}
                                    {row.countryOfOrigin ? ` · ${row.countryOfOrigin}` : ''}
                                  </div>
                                </TableCell>
                                <TableCell className="max-w-[200px] text-xs">
                                  <div className="truncate" title={row.tradeAgreement}>
                                    {row.tradeAgreement}
                                  </div>
                                  <div className="text-[11px] text-muted-foreground">
                                    {row.cepaLineCount}/{row.totalLineCount} CEPA lines ·{' '}
                                    {row.effectiveStandardBcd.toFixed(1)}% &rarr; {row.effectiveCepaBcd.toFixed(1)}%
                                  </div>
                                </TableCell>
                                <TableCell>
                                  {row.cooDocumented ? (
                                    <div className="space-y-0.5">
                                      <Badge variant="success" className="gap-1 text-[10px]">
                                        <CheckCircle2 className="h-3 w-3" />
                                        {row.certificateOfOriginNo}
                                      </Badge>
                                      <div className="text-[11px] text-muted-foreground">
                                        {row.certificateOfOriginDate}
                                      </div>
                                    </div>
                                  ) : (
                                    <Badge variant="warning" className="gap-1 text-[10px]">
                                      <AlertTriangle className="h-3 w-3" />
                                      COO Missing
                                    </Badge>
                                  )}
                                </TableCell>
                                <TableCell className="text-right font-mono text-xs">
                                  {formatINR(row.assessableValue)}
                                </TableCell>
                                <TableCell className="text-right font-mono text-xs">
                                  <div className="text-muted-foreground line-through">
                                    {formatINR(row.standardTotalDuty)}
                                  </div>
                                  <div className="font-semibold">{formatINR(row.cepaTotalDuty)}</div>
                                </TableCell>
                                <TableCell className="text-right font-mono text-xs">
                                  {formatINR(row.bcdSavings)}
                                </TableCell>
                                <TableCell className="text-right font-mono text-xs">
                                  {formatINR(row.swsSavings)}
                                </TableCell>
                                <TableCell className="text-right font-mono text-xs font-semibold text-emerald-600 dark:text-emerald-400">
                                  {formatINR(row.totalSavings)}
                                </TableCell>
                                <TableCell className="text-right">
                                  <div className="flex items-center justify-end gap-1">
                                    <Button
                                      variant="ghost"
                                      size="sm"
                                      className="h-7 px-2 text-xs"
                                      onClick={() => setInspectBoe(row)}
                                      title="Inspect line-by-line calculation"
                                    >
                                      <Eye className="h-3.5 w-3.5" />
                                    </Button>
                                    <Button
                                      variant="ghost"
                                      size="sm"
                                      className="h-7 px-2 text-xs"
                                      onClick={() =>
                                        navigate(
                                          `/boe-entry?shipmentId=${encodeURIComponent(row.shipmentId)}&calcId=${encodeURIComponent(row.boeCalcId)}`,
                                        )
                                      }
                                      title="Open in BOE Entry"
                                    >
                                      <ExternalLink className="h-3.5 w-3.5" />
                                    </Button>
                                  </div>
                                </TableCell>
                              </TableRow>
                            ))}
                          </TableBody>
                        </Table>
                      </div>

                      {totalBoePages > 1 && (
                        <div className="mt-4 flex items-center justify-between text-xs text-muted-foreground">
                          <span>
                            Page {currentBoePage} of {totalBoePages} ({boeRows.length} BOEs)
                          </span>
                          <div className="flex gap-2">
                            <Button
                              variant="outline"
                              size="sm"
                              disabled={currentBoePage <= 1}
                              onClick={() => setBoePage((p) => Math.max(1, p - 1))}
                            >
                              Previous
                            </Button>
                            <Button
                              variant="outline"
                              size="sm"
                              disabled={currentBoePage >= totalBoePages}
                              onClick={() => setBoePage((p) => Math.min(totalBoePages, p + 1))}
                            >
                              Next
                            </Button>
                          </div>
                        </div>
                      )}
                    </>
                  )}
                </CardContent>
              </Card>
            </TabsContent>

            {/* Tab 3: Part & HSN Savings */}
            <TabsContent value="parts" className="space-y-4">
              <Card>
                <CardHeader>
                  <CardTitle className="text-base">Part &amp; HSN Preferential Duty Savings</CardTitle>
                  <CardDescription>
                    Unit-level landed cost reduction (BCD + SWS) and rate compression per part number and HSN tariff heading.
                  </CardDescription>
                </CardHeader>
                <CardContent>
                  {partRows.length === 0 ? (
                    <EmptyState
                      title="No part-level CEPA savings found"
                      description="No line items matched the current filters."
                    />
                  ) : (
                    <>
                      <div className="overflow-x-auto">
                        <Table>
                          <TableHeader>
                            <TableRow>
                              <TableHead>Part / Description</TableHead>
                              <TableHead>HSN Code</TableHead>
                              <TableHead className="text-right">BOEs / Qty</TableHead>
                              <TableHead className="text-right">Assessable Value</TableHead>
                              <TableHead className="text-right">BCD Rate Drop</TableHead>
                              <TableHead className="text-right">BCD Saved</TableHead>
                              <TableHead className="text-right">SWS Saved</TableHead>
                              <TableHead className="text-right">Total Saved</TableHead>
                              <TableHead className="text-right">Savings / Unit</TableHead>
                            </TableRow>
                          </TableHeader>
                          <TableBody>
                            {pagedPartRows.map((p) => (
                              <TableRow key={`${p.partNumber}-${p.hsnCode}`}>
                                <TableCell>
                                  <div className="font-mono text-xs font-semibold">{p.partNumber}</div>
                                  <div className="max-w-[240px] truncate text-[11px] text-muted-foreground">
                                    {p.description}
                                  </div>
                                </TableCell>
                                <TableCell className="font-mono text-xs">{p.hsnCode || '—'}</TableCell>
                                <TableCell className="text-right font-mono text-xs">
                                  <div>{p.boeCount} BOE{p.boeCount === 1 ? '' : 's'}</div>
                                  <div className="text-[11px] text-muted-foreground">
                                    {p.totalQuantity.toLocaleString()} {p.unit}
                                  </div>
                                </TableCell>
                                <TableCell className="text-right font-mono text-xs">
                                  {formatINR(p.totalAssessableValue)}
                                </TableCell>
                                <TableCell className="text-right font-mono text-xs">
                                  {p.avgStandardBcdRate.toFixed(2)}% &rarr;{' '}
                                  <span className="font-semibold text-emerald-600 dark:text-emerald-400">
                                    {p.avgCepaBcdRate.toFixed(2)}%
                                  </span>
                                </TableCell>
                                <TableCell className="text-right font-mono text-xs">
                                  {formatINR(p.bcdSavings)}
                                </TableCell>
                                <TableCell className="text-right font-mono text-xs">
                                  {formatINR(p.swsSavings)}
                                </TableCell>
                                <TableCell className="text-right font-mono text-xs font-semibold text-emerald-600 dark:text-emerald-400">
                                  {formatINR(p.totalSavings)}
                                </TableCell>
                                <TableCell className="text-right font-mono text-xs">
                                  {formatINR(p.unitSavings)}/{p.unit}
                                </TableCell>
                              </TableRow>
                            ))}
                          </TableBody>
                        </Table>
                      </div>

                      {totalPartPages > 1 && (
                        <div className="mt-4 flex items-center justify-between text-xs text-muted-foreground">
                          <span>
                            Page {currentPartPage} of {totalPartPages} ({partRows.length} parts)
                          </span>
                          <div className="flex gap-2">
                            <Button
                              variant="outline"
                              size="sm"
                              disabled={currentPartPage <= 1}
                              onClick={() => setPartPage((p) => Math.max(1, p - 1))}
                            >
                              Previous
                            </Button>
                            <Button
                              variant="outline"
                              size="sm"
                              disabled={currentPartPage >= totalPartPages}
                              onClick={() => setPartPage((p) => Math.min(totalPartPages, p + 1))}
                            >
                              Next
                            </Button>
                          </div>
                        </div>
                      )}
                    </>
                  )}
                </CardContent>
              </Card>
            </TabsContent>

            {/* Tab 4: Compliance & Opportunities */}
            <TabsContent value="compliance" className="space-y-4">
              <Card>
                <CardHeader>
                  <CardTitle className="flex items-center gap-2 text-base">
                    <ShieldAlert className="h-4 w-4 text-amber-500" />
                    Certificate of Origin &amp; Rate Audit Alerts ({report.complianceIssues.length})
                  </CardTitle>
                  <CardDescription>
                    CEPA-claimed Bills of Entry missing COO documentation or showing zero/negative BCD + SWS duty reduction.
                  </CardDescription>
                </CardHeader>
                <CardContent>
                  {report.complianceIssues.length === 0 ? (
                    <div className="flex items-center gap-2 rounded-md border border-emerald-500/30 bg-emerald-500/10 p-3 text-xs text-emerald-700 dark:text-emerald-300">
                      <CheckCircle2 className="h-4 w-4 shrink-0" />
                      All CEPA Bills of Entry have documented Certificate of Origin details and valid preferential rates.
                    </div>
                  ) : (
                    <Table>
                      <TableHeader>
                        <TableRow>
                          <TableHead>BE No / Date</TableHead>
                          <TableHead>Supplier / Invoice</TableHead>
                          <TableHead>Issue</TableHead>
                          <TableHead>Details</TableHead>
                          <TableHead stickyActions className="text-right">Action</TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {report.complianceIssues.map((iss, idx) => (
                          <TableRow key={`${iss.boeCalcId}-${iss.issueType}-${idx}`}>
                            <TableCell className="font-mono text-xs">
                              <div>{iss.beNumber || 'Pending BE'}</div>
                              <div className="text-[11px] text-muted-foreground">{iss.beDate}</div>
                            </TableCell>
                            <TableCell className="text-xs">
                              <div className="font-medium">{iss.supplierName}</div>
                              <div className="text-[11px] text-muted-foreground">{iss.invoiceNumber}</div>
                            </TableCell>
                            <TableCell>
                              <Badge
                                variant={
                                  iss.severity === 'error'
                                    ? 'destructive'
                                    : iss.severity === 'warning'
                                      ? 'warning'
                                      : 'secondary'
                                }
                              >
                                {iss.issueType}
                              </Badge>
                            </TableCell>
                            <TableCell className="text-xs text-muted-foreground">{iss.message}</TableCell>
                            <TableCell className="text-right">
                              <Button
                                variant="outline"
                                size="sm"
                                className="h-7 text-xs"
                                onClick={() =>
                                  navigate(
                                    `/boe-entry?shipmentId=${encodeURIComponent(iss.shipmentId)}&calcId=${encodeURIComponent(iss.boeCalcId)}`,
                                  )
                                }
                              >
                                Fix in BOE Entry
                              </Button>
                            </TableCell>
                          </TableRow>
                        ))}
                      </TableBody>
                    </Table>
                  )}
                </CardContent>
              </Card>

              <Card>
                <CardHeader>
                  <CardTitle className="flex items-center gap-2 text-base">
                    <Lightbulb className="h-4 w-4 text-primary" />
                    Potential Unclaimed CEPA / FTA Opportunities ({report.missedOpportunities.length})
                  </CardTitle>
                  <CardDescription>
                    Standard-assessed lines from FTA-partner origins (Japan, Korea, UAE, Australia, Singapore, ASEAN, SAFTA) where non-zero BCD was paid.
                  </CardDescription>
                </CardHeader>
                <CardContent>
                  {report.missedOpportunities.length === 0 ? (
                    <p className="text-xs text-muted-foreground">
                      No unclaimed FTA-origin lines with Standard BCD &gt; 0% detected in the selected window.
                    </p>
                  ) : (
                    <div className="overflow-x-auto">
                      <Table>
                        <TableHeader>
                          <TableRow>
                            <TableHead>BE No / Invoice</TableHead>
                            <TableHead>Supplier / Origin</TableHead>
                            <TableHead>Part / HSN</TableHead>
                            <TableHead>Suggested Agreement</TableHead>
                            <TableHead className="text-right">Assessable</TableHead>
                            <TableHead className="text-right">BCD Paid</TableHead>
                            <TableHead stickyActions className="text-right">Action</TableHead>
                          </TableRow>
                        </TableHeader>
                        <TableBody>
                          {report.missedOpportunities.map((opp, idx) => (
                            <TableRow key={`${opp.boeCalcId}-${opp.partNumber}-${idx}`}>
                              <TableCell className="font-mono text-xs">
                                <div>{opp.beNumber || 'Pending BE'}</div>
                                <div className="text-[11px] text-muted-foreground">{opp.invoiceNumber}</div>
                              </TableCell>
                              <TableCell className="text-xs">
                                <div className="font-medium">{opp.supplierName}</div>
                                <div className="text-[11px] text-muted-foreground">{opp.countryOfOrigin}</div>
                              </TableCell>
                              <TableCell className="font-mono text-xs">
                                <div>{opp.partNumber}</div>
                                <div className="text-[11px] text-muted-foreground">HSN {opp.hsnCode || '—'}</div>
                              </TableCell>
                              <TableCell className="max-w-[220px] truncate text-xs" title={opp.suggestedAgreement}>
                                {opp.suggestedAgreement}
                              </TableCell>
                              <TableCell className="text-right font-mono text-xs">
                                {formatINR(opp.assessableValue)}
                              </TableCell>
                              <TableCell className="text-right font-mono text-xs text-amber-600 dark:text-amber-400">
                                {formatINR(opp.paidBcdAmount)} ({opp.appliedBcdRate}%)
                              </TableCell>
                              <TableCell className="text-right">
                                <Button
                                  variant="outline"
                                  size="sm"
                                  className="h-7 text-xs"
                                  onClick={() =>
                                    navigate(
                                      `/boe-entry?shipmentId=${encodeURIComponent(opp.shipmentId)}&calcId=${encodeURIComponent(opp.boeCalcId)}`,
                                    )
                                  }
                                >
                                  Review BOE
                                </Button>
                              </TableCell>
                            </TableRow>
                          ))}
                        </TableBody>
                      </Table>
                    </div>
                  )}
                </CardContent>
              </Card>
            </TabsContent>
          </Tabs>
        </>
      )}

      {/* BOE Line-Item Drilldown Dialog */}
      <Dialog open={Boolean(inspectBoe)} onOpenChange={(open) => !open && setInspectBoe(null)}>
        <DialogContent className="max-w-5xl">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <BadgePercent className="h-5 w-5 text-primary" />
              CEPA Line Breakdown — BE {inspectBoe?.beNumber || 'Pending'} ({inspectBoe?.invoiceNumber})
            </DialogTitle>
            <DialogDescription>
              {inspectBoe?.supplierName} &middot; {inspectBoe?.tradeAgreement} &middot; COO:{' '}
              {inspectBoe?.certificateOfOriginNo || 'Missing'}
            </DialogDescription>
          </DialogHeader>

          {inspectBoe && (
            <div className="max-h-[65vh] overflow-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Part / HSN</TableHead>
                    <TableHead className="text-right">Assessable</TableHead>
                    <TableHead className="text-right">Std BCD%</TableHead>
                    <TableHead className="text-right">CEPA BCD%</TableHead>
                    <TableHead className="text-right">Std (BCD+SWS)</TableHead>
                    <TableHead className="text-right">CEPA (BCD+SWS)</TableHead>
                    <TableHead className="text-right">BCD Saved</TableHead>
                    <TableHead className="text-right">SWS Saved</TableHead>
                    <TableHead className="text-right">Total Saved</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {inspectBoe.lines.map((ln, idx) => (
                    <TableRow key={`${ln.partNumber}-${idx}`}>
                      <TableCell>
                        <div className="font-mono text-xs font-semibold">{ln.partNumber}</div>
                        <div className="text-[11px] text-muted-foreground">
                          {ln.description} &middot; HSN {ln.hsnCode || '—'}
                        </div>
                      </TableCell>
                      <TableCell className="text-right font-mono text-xs">
                        {formatINR(ln.assessableValue)}
                      </TableCell>
                      <TableCell className="text-right font-mono text-xs">
                        {ln.standardBcdRate.toFixed(2)}%
                      </TableCell>
                      <TableCell className="text-right font-mono text-xs font-semibold text-emerald-600 dark:text-emerald-400">
                        {ln.cepaBcdRate.toFixed(2)}%
                      </TableCell>
                      <TableCell className="text-right font-mono text-xs">
                        {formatINR(ln.standardTotalDuty)}
                      </TableCell>
                      <TableCell className="text-right font-mono text-xs">
                        {formatINR(ln.cepaTotalDuty)}
                      </TableCell>
                      <TableCell className="text-right font-mono text-xs">
                        {formatINR(ln.bcdSavings)}
                      </TableCell>
                      <TableCell className="text-right font-mono text-xs">
                        {formatINR(ln.swsSavings)}
                      </TableCell>
                      <TableCell className="text-right font-mono text-xs font-semibold text-emerald-600 dark:text-emerald-400">
                        {formatINR(ln.totalSavings)}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </DialogContent>
      </Dialog>
    </div>
  );
}
