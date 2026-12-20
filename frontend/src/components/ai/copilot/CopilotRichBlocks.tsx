import {
  Area,
  AreaChart,
  Bar,
  BarChart,
  CartesianGrid,
  Legend,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts';
import { ArrowUpRight, Download } from 'lucide-react';
import { Button } from '@/components/ui/button';
import type { CopilotTableBlock, CopilotUIBlock } from '@/services/copilot-service';

interface CopilotRichBlocksProps {
  blocks: CopilotUIBlock[];
  onNavigate?: (route: string) => void;
}

const DEFAULT_COLORS = ['#2563eb', '#0ea5e9', '#f59e0b', '#10b981', '#8b5cf6'];

function escapeCsvCell(value: string): string {
  const safe = /^[=+\-@\t\r]/.test(value) ? `'${value}` : value;
  if (/[",\n\r]/.test(safe)) {
    return `"${safe.replace(/"/g, '""')}"`;
  }
  return safe;
}

function downloadTableCsv(title: string | undefined, table: CopilotTableBlock) {
  const lines = [
    table.columns.map((c) => escapeCsvCell(String(c ?? ''))).join(','),
    ...table.rows.map((r) => r.map((cell) => escapeCsvCell(String(cell ?? ''))).join(',')),
  ];
  const blob = new Blob([lines.join('\r\n')], { type: 'text/csv;charset=utf-8;' });
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  const slug = (title || 'copilot-export').toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '');
  link.href = url;
  link.download = `${slug || 'copilot-export'}.csv`;
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  URL.revokeObjectURL(url);
}

export function CopilotRichBlocks({ blocks, onNavigate }: CopilotRichBlocksProps) {
  if (!blocks || blocks.length === 0) return null;

  return (
    <div className="mt-3 space-y-3">
      {blocks.map((block, idx) => {
        if (block.kind === 'kpi_strip' && block.kpis && block.kpis.length > 0) {
          return (
            <div key={`kpi-${idx}`} className="rounded-lg border border-border bg-muted/30 p-3">
              {block.title && (
                <p className="mb-2 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
                  {block.title}
                </p>
              )}
              <div className="grid grid-cols-2 gap-2">
                {block.kpis.map((item, kIdx) => (
                  <div
                    key={`k-${kIdx}`}
                    className="rounded-md border border-border/70 bg-background px-2.5 py-2"
                  >
                    <div className="truncate text-[11px] text-muted-foreground">{item.label}</div>
                    <div className="mt-0.5 truncate text-sm font-semibold text-foreground">{item.value}</div>
                    {item.hint && (
                      <div className="truncate text-[10px] text-muted-foreground">{item.hint}</div>
                    )}
                  </div>
                ))}
              </div>
            </div>
          );
        }

        if (block.kind === 'chart' && block.chart && block.chart.points && block.chart.points.length > 0) {
          const chart = block.chart;
          const series = chart.series || [];
          const data = chart.points.map((pt) => ({
            label: pt.label,
            ...(pt.values || {}),
          }));
          return (
            <div key={`chart-${idx}`} className="rounded-lg border border-border bg-background p-3">
              {block.title && (
                <p className="mb-2 text-xs font-medium text-foreground">{block.title}</p>
              )}
              <div className="h-52 w-full">
                <ResponsiveContainer width="100%" height="100%">
                  {chart.chartType === 'line' ? (
                    <LineChart data={data}>
                      <CartesianGrid strokeDasharray="3 3" opacity={0.25} />
                      <XAxis dataKey="label" tick={{ fontSize: 10 }} />
                      <YAxis tick={{ fontSize: 10 }} width={56} />
                      <Tooltip />
                      <Legend wrapperStyle={{ fontSize: 11 }} />
                      {series.map((s, sIdx) => (
                        <Line
                          key={s.key}
                          type="monotone"
                          dataKey={s.key}
                          name={s.label}
                          stroke={s.color || DEFAULT_COLORS[sIdx % DEFAULT_COLORS.length]}
                          strokeWidth={2}
                          dot={false}
                        />
                      ))}
                    </LineChart>
                  ) : chart.chartType === 'area' ? (
                    <AreaChart data={data}>
                      <CartesianGrid strokeDasharray="3 3" opacity={0.25} />
                      <XAxis dataKey="label" tick={{ fontSize: 10 }} />
                      <YAxis tick={{ fontSize: 10 }} width={56} />
                      <Tooltip />
                      <Legend wrapperStyle={{ fontSize: 11 }} />
                      {series.map((s, sIdx) => {
                        const color = s.color || DEFAULT_COLORS[sIdx % DEFAULT_COLORS.length];
                        return (
                          <Area
                            key={s.key}
                            type="monotone"
                            dataKey={s.key}
                            name={s.label}
                            stroke={color}
                            fill={color}
                            fillOpacity={0.18}
                          />
                        );
                      })}
                    </AreaChart>
                  ) : (
                    <BarChart data={data}>
                      <CartesianGrid strokeDasharray="3 3" opacity={0.25} />
                      <XAxis dataKey="label" tick={{ fontSize: 10 }} />
                      <YAxis tick={{ fontSize: 10 }} width={56} />
                      <Tooltip />
                      <Legend wrapperStyle={{ fontSize: 11 }} />
                      {series.map((s, sIdx) => (
                        <Bar
                          key={s.key}
                          dataKey={s.key}
                          name={s.label}
                          fill={s.color || DEFAULT_COLORS[sIdx % DEFAULT_COLORS.length]}
                          radius={[3, 3, 0, 0]}
                        />
                      ))}
                    </BarChart>
                  )}
                </ResponsiveContainer>
              </div>
            </div>
          );
        }

        if (block.kind === 'table' && block.table && block.table.columns && block.table.columns.length > 0) {
          const table = block.table;
          return (
            <div key={`table-${idx}`} className="overflow-hidden rounded-lg border border-border bg-background">
              <div className="flex items-center justify-between border-b border-border bg-muted/40 px-3 py-1.5">
                <span className="text-xs font-medium text-foreground">{block.title || 'Data Table'}</span>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="h-6 gap-1 px-2 text-[11px]"
                  onClick={() => downloadTableCsv(block.title, table)}
                >
                  <Download className="h-3 w-3" />
                  CSV
                </Button>
              </div>
              <div className="max-h-60 overflow-auto">
                <table className="w-full border-collapse text-left text-[11px]">
                  <thead className="sticky top-0 bg-muted/80 backdrop-blur-xs">
                    <tr>
                      {table.columns.map((col, cIdx) => (
                        <th key={`th-${cIdx}`} className="whitespace-nowrap border-b border-border px-2.5 py-1.5 font-semibold text-foreground">
                          {col}
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {(table.rows || []).map((row, rIdx) => (
                      <tr key={`tr-${rIdx}`} className="border-b border-border/50 last:border-b-0 hover:bg-muted/20">
                        {row.map((cell, cIdx) => (
                          <td key={`td-${cIdx}`} className="whitespace-nowrap px-2.5 py-1.5 text-foreground/90">
                            {cell}
                          </td>
                        ))}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          );
        }

        if (block.kind === 'entity_links' && block.links && block.links.length > 0) {
          return (
            <div key={`links-${idx}`} className="flex flex-wrap gap-1.5">
              {block.links.map((lnk, lIdx) => (
                <button
                  key={`lnk-${lIdx}`}
                  type="button"
                  onClick={() => onNavigate?.(lnk.route)}
                  className="inline-flex items-center gap-1 rounded-full border border-primary/30 bg-primary/5 px-2.5 py-1 text-[11px] font-medium text-primary transition hover:bg-primary/15"
                >
                  <span>{lnk.label}</span>
                  <ArrowUpRight className="h-3 w-3" />
                </button>
              ))}
            </div>
          );
        }

        return null;
      })}
    </div>
  );
}
