import * as React from 'react';
import { RefreshCw, TrendingDown, TrendingUp } from 'lucide-react';
import { toast } from 'sonner';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { formatCurrencyAmount, formatINR } from '@/lib/format';
import { paymentPOService, type ForexGainLossReport } from '@/services/payment-po-service';

interface ForexGainLossTabProps {
  supplierId?: string;
  currency?: string;
  startDate?: string;
  endDate?: string;
  onInspectPayment: (paymentId: string) => void;
}

export function ForexGainLossTab({
  supplierId,
  currency,
  startDate,
  endDate,
  onInspectPayment,
}: ForexGainLossTabProps) {
  const [report, setReport] = React.useState<ForexGainLossReport | null>(null);
  const [loading, setLoading] = React.useState(false);

  const loadReport = React.useCallback(async () => {
    if (typeof paymentPOService.getForexGainLossReport !== 'function') return;
    setLoading(true);
    try {
      const data = await paymentPOService.getForexGainLossReport({
        supplierId: supplierId && supplierId !== 'all' ? supplierId : undefined,
        currency: currency && currency !== 'all' ? currency : undefined,
        startDate: startDate || undefined,
        endDate: endDate || undefined,
        page: 1,
        pageSize: 200,
      });
      setReport(data);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, [supplierId, currency, startDate, endDate]);

  React.useEffect(() => {
    void loadReport();
  }, [loadReport]);

  const netDiff = report?.netForexDiff ?? 0;

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <p className="text-xs text-muted-foreground">
          Compares <strong>BOE Booking Exchange Rate</strong> against confirmed <strong>Bank Remittance FX Rate</strong> on processed non-INR invoice payments.
        </p>
        <Button size="sm" variant="outline" className="h-7 text-xs" onClick={() => void loadReport()} disabled={loading}>
          <RefreshCw className="mr-1 h-3.5 w-3.5" /> Refresh
        </Button>
      </div>

      <div className="grid grid-cols-2 md:grid-cols-4 gap-3">
        <Card>
          <CardHeader className="pb-1 pt-3 px-4">
            <CardTitle className="text-[11px] uppercase text-muted-foreground">BOE Booked (INR)</CardTitle>
          </CardHeader>
          <CardContent className="px-4 pb-3">
            <div className="text-xl font-bold">{formatINR(report?.totalBookedInr ?? 0)}</div>
          </CardContent>
        </Card>
        <Card>
          <CardHeader className="pb-1 pt-3 px-4">
            <CardTitle className="text-[11px] uppercase text-muted-foreground">Bank Paid (INR)</CardTitle>
          </CardHeader>
          <CardContent className="px-4 pb-3">
            <div className="text-xl font-bold">{formatINR(report?.totalPaidInr ?? 0)}</div>
          </CardContent>
        </Card>
        <Card className="border-emerald-200/70">
          <CardHeader className="pb-1 pt-3 px-4 flex flex-row items-center justify-between">
            <CardTitle className="text-[11px] uppercase text-emerald-700">Realized Gain</CardTitle>
            <TrendingUp className="h-4 w-4 text-emerald-600" />
          </CardHeader>
          <CardContent className="px-4 pb-3">
            <div className="text-xl font-bold text-emerald-700">{formatINR(report?.totalGainInr ?? 0)}</div>
          </CardContent>
        </Card>
        <Card className="border-rose-200/70">
          <CardHeader className="pb-1 pt-3 px-4 flex flex-row items-center justify-between">
            <CardTitle className="text-[11px] uppercase text-rose-700">Realized Loss</CardTitle>
            <TrendingDown className="h-4 w-4 text-rose-600" />
          </CardHeader>
          <CardContent className="px-4 pb-3">
            <div className="text-xl font-bold text-rose-700">{formatINR(report?.totalLossInr ?? 0)}</div>
            <div className="text-[11px] text-muted-foreground mt-0.5">
              Net: <span className={netDiff >= 0 ? 'text-emerald-700 font-semibold' : 'text-rose-700 font-semibold'}>
                {netDiff >= 0 ? '+' : ''}{formatINR(netDiff)}
              </span>
            </div>
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader className="pb-2">
          <CardTitle className="text-base">Voucher-Level Realized Forex Breakdown</CardTitle>
          <CardDescription className="text-xs">
            {report?.voucherCount ?? 0} processed non-INR voucher(s) · {report?.missingBoeRateCount ?? 0} allocation(s) awaiting BOE rate
          </CardDescription>
        </CardHeader>
        <CardContent className="p-0">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Voucher #</TableHead>
                <TableHead>Date</TableHead>
                <TableHead>Supplier</TableHead>
                <TableHead className="text-right">Paid FC</TableHead>
                <TableHead className="text-right">Bank FX</TableHead>
                <TableHead className="text-right">BOE Booked INR</TableHead>
                <TableHead className="text-right">Bank Paid INR</TableHead>
                <TableHead className="text-right">Net FX Gain / Loss</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {loading ? (
                <TableRow>
                  <TableCell colSpan={8} className="py-8 text-center text-xs text-muted-foreground">
                    Calculating realized forex variance...
                  </TableCell>
                </TableRow>
              ) : (report?.vouchers || []).length === 0 ? (
                <TableRow>
                  <TableCell colSpan={8} className="py-8 text-center text-xs text-muted-foreground">
                    No processed foreign-currency invoice vouchers match the current filters.
                  </TableCell>
                </TableRow>
              ) : (
                (report?.vouchers || []).map((v) => (
                  <TableRow key={v.paymentId} className="cursor-pointer hover:bg-muted/40" onClick={() => onInspectPayment(v.paymentId)}>
                    <TableCell className="text-xs font-mono font-medium text-primary underline">{v.voucherNumber}</TableCell>
                    <TableCell className="text-xs">{v.paymentDate}</TableCell>
                    <TableCell className="text-xs">{v.supplierName}</TableCell>
                    <TableCell className="text-right font-mono text-xs">{formatCurrencyAmount(v.totalPaidFc, v.currency)}</TableCell>
                    <TableCell className="text-right font-mono text-xs">{v.paymentBankRate.toFixed(4)}</TableCell>
                    <TableCell className="text-right font-mono text-xs">
                      {v.totalBookedInr > 0 ? formatINR(v.totalBookedInr) : '—'}
                    </TableCell>
                    <TableCell className="text-right font-mono text-xs">
                      {v.totalPaidInr > 0 ? formatINR(v.totalPaidInr) : '—'}
                    </TableCell>
                    <TableCell className="text-right text-xs">
                      {v.missingBoeRateCount > 0 && v.totalBookedInr === 0 ? (
                        <Badge variant="outline" className="text-[10px] border-amber-300 bg-amber-50 text-amber-800">
                          BOE Rate Unavailable
                        </Badge>
                      ) : (
                        <Badge
                          variant="outline"
                          className={
                            v.netForexDiff >= 0
                              ? 'border-emerald-300 bg-emerald-50 text-emerald-700 text-[10px]'
                              : 'border-rose-300 bg-rose-50 text-rose-700 text-[10px]'
                          }
                        >
                          {v.netForexDiff >= 0 ? 'Gain +' : 'Loss '}
                          {formatINR(v.netForexDiff)}
                        </Badge>
                      )}
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </CardContent>
      </Card>
    </div>
  );
}
