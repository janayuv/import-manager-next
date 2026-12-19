# Expense Inline Calculator & Gross Total Highlight Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add inline arithmetic evaluation and a per-row calculator popover to `BASIC (INR)` in `ExpenseLinesGrid`, and highlight Gross (`Invoice Total`) instead of Net Payable across expense entry summaries.

**Architecture:** A pure TypeScript recursive-descent expression evaluator in `expense-calculator.ts` powers both inline `BASIC (INR)` evaluation (`Enter` / `=` / blur) and a compact Radix `Popover` calculator component in `ExpenseLinesGrid.tsx` (which is shared by the Shipment Wizard modal and `ExpensesPage`). Gross vs. Net Payable visual emphasis is swapped in `StepDeliveryExpensesFreezePanels.tsx` and `ExpensesPage.tsx`.

**Tech Stack:** React 19, TypeScript, Tailwind CSS v4, Radix UI (`Popover`), Lucide icons, Vitest + Testing Library.

**Spec:** [2026-12-19-expense-calculator-and-gross-highlight-design.md](file:///d:/Import%20System/docs/superpowers/specs/2026-12-19-expense-calculator-and-gross-highlight-design.md)

## Global Constraints
- Must be CSP-safe: no `eval()` or `new Function()` for arithmetic parsing.
- Preserve existing `aria-label` attributes (`Basic (INR)`, `Bill N Basic (INR)`) and decimal string compatibility with `draftLinesToInputs`.
- Frontend-only change; no backend or schema modifications.

## Review Focus
- Leading `=` (e.g. `=150+1750`), Indian comma-grouped numbers (e.g. `1,750+350`), and trailing operators (e.g. `150+`) must not crash or overwrite valid input with `NaN`.
- Division by zero or negative results must return `null` from `evaluateMathExpression` so invalid edits don't corrupt the line.
- Pressing `Enter` inside `BASIC (INR)` to evaluate an expression must call `e.preventDefault()` so it never submits the parent `<form>` prematurely.
- Switching `BASIC (INR)` from `type="number"` to `type="text"` (`inputMode="decimal"`) must still work with `fireEvent.change(..., { target: { value: '50000.00' } })` in existing tests.
- In `ExpensesPage` Single Bill `Computed Totals`, negative `Net Payable` must retain `border-destructive` / `text-destructive` error styling even after removing the normal `text-primary` highlight.

---

### Task 1: Pure Math Expression Evaluator & Formatter

**Files:**
- Modify: `frontend/src/lib/expense-calculator.ts`
- Test: `frontend/src/lib/expense-calculator.test.ts`

**Interfaces:**
- Produces:
  - `evaluateMathExpression(raw: string): number | null`
  - `formatCalcAmountInr(value: number): string`

- [ ] **Step 1: Write failing tests in `frontend/src/lib/expense-calculator.test.ts`**
  - Test `evaluateMathExpression`:
    - `'150+1750+350+1500'` -> `3750`
    - `'= 1,750 + 150.50'` -> `1900.5`
    - `'100 + 20 * 3'` -> `160` (precedence)
    - `'(100 + 20) * 3'` -> `360`
    - `'100 / 0'` -> `null`
    - `'150+'` / `'abc'` / `''` -> `null`
    - `'100 - 250'` -> `null` (negative result rejected for basic amount)
  - Test `formatCalcAmountInr`:
    - `3750` -> `'3750'`
    - `1900.5` -> `'1900.5'` (or `'1900.50'`, rounded to 2 decimals without trailing `.00`)

- [ ] **Step 2: Run Vitest to verify tests fail**
  - Run: `npx vitest run src/lib/expense-calculator.test.ts` (from `frontend/`)

- [ ] **Step 3: Implement `evaluateMathExpression` and `formatCalcAmountInr` in `frontend/src/lib/expense-calculator.ts`**
  - Recursive-descent parser (`expr` -> `term` -> `factor` -> number/parentheses/unary `+`/`-`), stripping leading `=`, commas, and whitespace; returning `null` on invalid tokens, division by zero, non-finite, or `< 0`.

- [ ] **Step 4: Run Vitest to verify tests pass**

---

### Task 2: Inline Math & Per-Row Calculator Popover in `ExpenseLinesGrid`

**Files:**
- Modify: `frontend/src/components/expenses/ExpenseLinesGrid.tsx`
- Test: `frontend/src/components/expenses/ExpenseLinesGrid.test.tsx` (new focused test file)

**Interfaces:**
- Consumes: `evaluateMathExpression`, `formatCalcAmountInr` from `@/lib/expense-calculator`
- Consumes: `Popover`, `PopoverContent`, `PopoverTrigger` from `@/components/ui/popover`

- [ ] **Step 1: Write failing component tests in `frontend/src/components/expenses/ExpenseLinesGrid.test.tsx`**
  - Typing `'150+1750+350+1500'` into `Basic (INR)` and pressing `Enter` evaluates to `'3750'` and calls `onChangeLines` without submitting an enclosing `<form>`.
  - Typing `'1,750+350'` and blurring evaluates to `'2100'`.
  - Clicking the row calculator button opens the popover, entering `'150+1500'` (via keypad or input) and clicking `Apply` updates `Basic (INR)` to `'1650'` and closes the popover.
  - Clicking `Apply + Note` updates `Basic (INR)` to `'1650'` and appends/sets `'150+1500'` in row `Remarks`.

- [ ] **Step 2: Run Vitest to verify tests fail**

- [ ] **Step 3: Update `ExpenseLinesGrid.tsx`**
  - Change `BASIC (INR)` `<Input>` to `type="text"` with `inputMode="decimal"`, evaluate on `Enter` (preventing form submit) and `onBlur`, and show live evaluated preview badge (`= ₹3,750`) when `amountInr` contains an operator.
  - Add a compact `Calculator` icon trigger next to `BASIC (INR)` opening a `Popover` with expression input, live total, 4x4 keypad (`C`, `⌫`, `(`, `)`, `/`, `*`, `-`, `+`, `0-9`, `.`, `=`), `Apply`, and `Apply + Note` (updates `remarks`).

- [ ] **Step 4: Run Vitest to verify `ExpenseLinesGrid.test.tsx` passes**

---

### Task 3: Highlight Gross Total Instead of Net Payable

**Files:**
- Modify: `frontend/src/components/shipment-wizard/StepDeliveryExpensesFreezePanels.tsx:928-939`
- Modify: `frontend/src/pages/ExpensesPage.tsx:2020-2024, 2301-2314, 2367-2373, 2626-2671`

- [ ] **Step 1: Update `StepDeliveryExpensesFreezePanels.tsx`**
  - In `Add Expense Bill` modal footer, style `Gross: INR ...` with `text-primary` and remove `text-primary` from `Net Payable: INR ...`.

- [ ] **Step 2: Update `ExpensesPage.tsx`**
  - Batch per-bill header: display `Gross: INR {formatPaiseINR(billCalc.totalAmountPaise)}` with `text-primary`.
  - Batch per-bill mini summary strip: add/highlight `Gross: INR {formatPaiseINR(billCalc.totalAmountPaise)}` in `font-bold text-primary`, and render `Net: INR ...` in normal unhighlighted text.
  - Batch Summary card: highlight `Combined Gross` (`basePaise + gstPaise + roundOff`) with `border-primary/40 bg-primary/5 text-primary`, and render `Combined Net` as a normal `border bg-card` card.
  - Single Bill `Computed Totals`: highlight `Invoice Total (Gross)` card with `border-primary/40 bg-primary/5` and `text-xl font-extrabold text-primary`, and render `Net Payable` as a normal `border bg-card` card (preserving `border-destructive bg-destructive/10 text-destructive` when `negativeNetPayable` is true).

- [ ] **Step 3: Run full frontend type-check and test suite**
  - Run: `npm run type-check` and `npm test` in `frontend/`.
