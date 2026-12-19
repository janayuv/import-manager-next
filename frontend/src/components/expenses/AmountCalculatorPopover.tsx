import * as React from 'react';
import { Calculator, Check, Delete } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { evaluateMathExpression, formatCalcAmountInr } from '@/lib/expense-calculator';

interface AmountCalculatorPopoverProps {
  currentAmountInr: string;
  ariaLabel: string;
  onApply: (amountInr: string, expressionNote?: string) => void;
}

const KEYPAD_ROWS: Array<Array<{ label: string; value: string; span?: number; variant?: 'op' | 'action' }>> = [
  [
    { label: 'C', value: 'CLEAR', variant: 'action' },
    { label: '⌫', value: 'BACK', variant: 'action' },
    { label: '÷', value: '/', variant: 'op' },
    { label: '×', value: '*', variant: 'op' },
  ],
  [
    { label: '7', value: '7' },
    { label: '8', value: '8' },
    { label: '9', value: '9' },
    { label: '−', value: '-', variant: 'op' },
  ],
  [
    { label: '4', value: '4' },
    { label: '5', value: '5' },
    { label: '6', value: '6' },
    { label: '+', value: '+', variant: 'op' },
  ],
  [
    { label: '1', value: '1' },
    { label: '2', value: '2' },
    { label: '3', value: '3' },
    { label: '=', value: 'EVAL', variant: 'op' },
  ],
  [
    { label: '0', value: '0', span: 2 },
    { label: '00', value: '00' },
    { label: '.', value: '.' },
  ],
];

export function AmountCalculatorPopover({
  currentAmountInr,
  ariaLabel,
  onApply,
}: AmountCalculatorPopoverProps) {
  const [open, setOpen] = React.useState(false);
  const [expr, setExpr] = React.useState('');
  const inputRef = React.useRef<HTMLInputElement | null>(null);

  const handleOpenChange = (nextOpen: boolean) => {
    setOpen(nextOpen);
    if (nextOpen) {
      const trimmed = (currentAmountInr || '').trim();
      const num = Number.parseFloat(trimmed);
      setExpr(trimmed && trimmed !== '0' && (!Number.isNaN(num) ? num > 0 : true) ? trimmed : '');
      requestAnimationFrame(() => inputRef.current?.focus());
    }
  };

  const evaluated = React.useMemo(() => evaluateMathExpression(expr), [expr]);
  const hasOperator = /[+\-*/]/.test(expr.replace(/^-/, ''));

  const handleKeyPress = (val: string) => {
    if (val === 'CLEAR') {
      setExpr('');
      return;
    }
    if (val === 'BACK') {
      setExpr((prev) => prev.slice(0, -1));
      return;
    }
    if (val === 'EVAL') {
      if (evaluated !== null) {
        setExpr(formatCalcAmountInr(evaluated));
      }
      return;
    }
    setExpr((prev) => prev + val);
  };

  const handleApply = (withNote: boolean) => {
    if (evaluated === null) return;
    const formatted = formatCalcAmountInr(evaluated);
    onApply(formatted, withNote ? expr.trim() : undefined);
    setOpen(false);
  };

  return (
    <Popover open={open} onOpenChange={handleOpenChange}>
      <PopoverTrigger asChild>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          tabIndex={-1}
          aria-label={ariaLabel}
          title="Calculator (sum split charges)"
          className="h-8 w-7 shrink-0 p-0 text-muted-foreground hover:text-primary"
        >
          <Calculator className="h-3.5 w-3.5" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-64 p-3 space-y-2.5">
        <div className="flex items-center justify-between text-xs">
          <span className="font-semibold text-foreground">Split Charge Calculator</span>
          <span className="font-mono text-[11px] font-semibold text-primary">
            {evaluated !== null ? `= ${formatCalcAmountInr(evaluated)}` : expr.trim() ? 'Invalid' : '0'}
          </span>
        </div>

        <Input
          ref={inputRef}
          aria-label="Calculator expression"
          type="text"
          inputMode="decimal"
          placeholder="e.g. 150+1750+350+1500"
          className="h-8 font-mono text-xs text-right"
          value={expr}
          onChange={(e) => setExpr(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault();
              handleApply(false);
            } else if (e.key === 'Escape') {
              setOpen(false);
            }
          }}
        />

        <div className="grid grid-cols-4 gap-1">
          {KEYPAD_ROWS.flat().map((btn) => (
            <Button
              key={btn.label}
              type="button"
              size="sm"
              variant={btn.variant === 'op' ? 'secondary' : btn.variant === 'action' ? 'outline' : 'ghost'}
              className={`h-8 text-xs font-mono ${btn.span === 2 ? 'col-span-2' : ''} ${
                btn.variant ? 'font-semibold' : 'border border-border/60'
              }`}
              onClick={() => handleKeyPress(btn.value)}
            >
              {btn.value === 'BACK' ? <Delete className="h-3.5 w-3.5" /> : btn.label}
            </Button>
          ))}
        </div>

        <div className="flex items-center gap-1.5 pt-1">
          <Button
            type="button"
            size="sm"
            className="h-7 flex-1 text-xs gap-1"
            disabled={evaluated === null}
            onClick={() => handleApply(false)}
          >
            <Check className="h-3 w-3" />
            Apply
          </Button>
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="h-7 text-xs"
            disabled={evaluated === null || !hasOperator}
            title="Apply total and save expression to Remarks"
            onClick={() => handleApply(true)}
          >
            Apply + Note
          </Button>
        </div>
      </PopoverContent>
    </Popover>
  );
}
