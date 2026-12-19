# Expense Inline Calculator & Gross Total Highlight Design

**Date:** 2026-12-19
**Status:** Proposed (awaiting approval)
**Scope:** Small change (frontend-only, no backend/schema changes)

## Intent & Why
Vendor invoices (such as CHA/shipping bills) often list multiple split charges that need to be summed into a single canonical Expense Type row (e.g., `150 + 1750 + 350 + 1500` into `Clearing & Forwarding LCL`). Today users leave the app to add these in Windows Calculator and re-type the total. In addition, vendor invoices display the **Gross** amount (Base + GST, before TDS), whereas the expense UI currently highlights **Net Payable**, making quick visual cross-checking against the paper bill harder.

## Goals & Non-Goals
- **Goals:**
  - Support typing arithmetic expressions (`+`, `-`, `*`, `/`, parentheses, commas, decimals) directly in `BASIC (INR)` cells and evaluating them on `Enter`, `=`, or blur.
  - Provide a compact per-row Calculator popover on each `BASIC (INR)` cell with a numeric keypad, keyboard input, live expression/result preview, and one-click apply (with an optional action to copy the breakdown into row `Remarks`).
  - Highlight **Gross** (`Invoice Total`) with the primary accent across all expense entry summary views, and render **Net Payable** in standard unhighlighted styling.
- **Non-Goals:**
  - Adding a multi-line sub-ledger or persisting split breakdowns as separate database rows.
  - Changing backend GST/TDS calculation rules or invoice list/ledger tables outside the entry/preview summaries.

## Constraints
- Must be CSP-safe (no `eval` or `new Function`) — use a pure TypeScript recursive-descent expression evaluator in `frontend/src/lib/expense-calculator.ts`.
- Preserve existing `aria-label` attributes (`Basic (INR)`, `Bill N Basic (INR)`) and decimal string parsing so existing tests and validation stay intact.
- Changes in `ExpenseLinesGrid` automatically serve both the Shipment Wizard (`StepDeliveryExpensesFreezePanels.tsx`) and the Expenses Module (`ExpensesPage.tsx`).

## Approaches Considered
1. **Inline math + per-row calculator popover (Selected):**
   - Switch `BASIC (INR)` from `type="number"` to `type="text"` (`inputMode="decimal"`) with inline expression evaluation on `Enter` / `=` / blur, paired with a compact `Calculator` icon button next to the input opening a `Popover` calculator.
   - *Tradeoff:* Slightly wider `BASIC (INR)` column to fit the icon trigger, and calculator state is scoped to one row at a time — ideal for summing split charges into a single row with zero context switching.
2. **Floating / toolbar mini-calculator (Not selected):**
   - A single calculator button in the grid toolbar opening a movable drawer targeting the last focused cell.
   - *Tradeoff:* Familiar Windows Calculator feel, but requires tracking active cell focus across renders and takes extra clicks per line.

## Design Summary
- **Expression Evaluator (`frontend/src/lib/expense-calculator.ts`):**
  - Add `evaluateMathExpression(raw: string): number | null` supporting `+`, `-`, `*`, `/`, `(`, `)`, whitespace, and Indian/standard comma-grouped decimals (e.g. `1,750 + 150`). Rejects invalid syntax, division by zero, or negative/non-finite results; formats whole rupees without `.00` and fractional amounts up to 2 decimal places (`roundToPaise` / clean INR formatting).
- **Grid Cell & Per-Row Popover (`frontend/src/components/expenses/ExpenseLinesGrid.tsx`):**
  - `BASIC (INR)` input uses `type="text"` (`inputMode="decimal"`). While typing an expression (e.g., `150+1750+350+1500`), a subtle inline `=` preview or instant evaluation on `Enter` / `=` / blur commits the result into `line.amountInr`. Pressing `Enter` evaluates the math without submitting the parent `<form>`.
  - A small `Calculator` button inside/beside the `BASIC (INR)` cell opens a `Popover` containing:
    - Editable expression display + live calculated INR total.
    - Compact 4x4 keypad (`C`, `⌫`, `( )` or `/`, `*`, `-`, `+`, `0-9`, `.`, `=`) plus full keyboard support.
    - **Apply** button (sets row `BASIC (INR)` and closes) and optional **Apply + Note** toggle/action (also writes the expression e.g. `150+1750+350+1500` into `Remarks` when empty or appended).
    - Pre-loads the row's existing positive `BASIC (INR)` value if non-zero so users can immediately add `+ ...` to an existing amount.
- **Gross Total Highlight Swap:**
  - `StepDeliveryExpensesFreezePanels.tsx` (`Add Expense Bill` modal footer): style `Gross: INR ...` with `text-primary` (prominent), and `Net Payable: INR ...` in normal unhighlighted text.
  - `ExpensesPage.tsx` (Single Bill `Computed Totals`): highlight `Invoice Total (Gross)` card with `border-primary/40 bg-primary/5` + `text-xl font-extrabold text-primary`, and style `Net Payable` as a standard card (`border bg-card`, `text-foreground`), keeping `border-destructive` only when net payable is negative.
  - `ExpensesPage.tsx` (Batch Entry): show `Gross: INR ...` with `text-primary` in the per-bill header and mini summary strip (demoting `Net` to plain text), and display/highlight `Combined Gross` instead of `Combined Net` in the Batch Summary card.

## Verification Plan
- Unit tests in `frontend/src/lib/expense-calculator.test.ts` for `evaluateMathExpression` (split sums, commas, operator precedence, invalid input, division by zero).
- Component/integration tests for `ExpenseLinesGrid` (inline math evaluation on Enter/blur, popover calculator keypad + apply, Gross highlight vs Net Payable unhighlighted).
- Run `npm test` and `npm run type-check` in `frontend/`.
