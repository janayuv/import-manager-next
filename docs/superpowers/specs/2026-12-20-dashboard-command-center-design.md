# Dashboard Command Center Design (Approach C)

**Date:** 2026-12-20  
**Status:** Approved

## Intent & Why
When opening the Import Manager ERP Dashboard each morning, the operator needs immediate visibility into five daily operational action queues without scrolling through analytical charts:
1. Shipments arriving this week (including overdue ETAs pinned first)
2. Delivered shipments missing expense bills
3. Expense bills pending Tally Prime push
4. BOE vouchers **and** Import Purchase Invoices pending Tally Prime push
5. Shipments where BOE is completed/finalized but factory delivery is still pending

The upgrade also integrates the existing multi-provider AI service and read-only AI Copilot directly into the Dashboard, and fixes six verified bugs in the current Dashboard implementation.

## Approaches Considered
- **Approach A (Single scrollable page):** Action Desk above Analytics on one page. Avoids tab switching, but produces a long, visually dense page.
- **Approach B (Frontend-only):** Reuses paginated frontend APIs without Go backend changes. Rejected because paginated shipment lists produce inaccurate queue counts at scale and backend date/config bugs remain unfixed.
- **Approach C (2-Tab Command Center — Selected):** Separates the Dashboard into `Daily Action Desk` (default tab) and `Executive Analytics` (FY financial charts & reporting), backed by real SQL queries in Go, exact Tally queue parity, deep Copilot integration, and full bug fixes.

## Exact Data Rules for the 5 Action Queues
1. **Arriving This Week (`Dashboard.GetActionQueues`):** Non-deleted shipments whose status is not in `delivered`, `completed`, `finalized`, `closed`, `cancelled`, `in-warehouse`, or `partially-delivered`, with non-empty `eta <= today + 7 days` (local IST date). Overdue items (`eta < today`) are sorted first with `isOverdue: true`.
2. **Delivered — Expenses Pending (`Dashboard.GetActionQueues`):** Non-cancelled shipments that are terminal (`delivered`, `completed`, `finalized`, `closed`) or have a delivery date (`factory_delivery_date` or `date_of_delivery`), with zero active `expense_invoices`. Sorted oldest delivery first.
3. **Expense Bills → Tally Pending (`tallyService.listEligibleExpenseInvoices('')`):** Exact parity with `/tally-expenses` — `!isLegacy && (!isExpenseRowFinished(row) || changedAfterPush)`.
4. **BOE Voucher & Purchase Invoice → Tally Pending (`tallyService.listEligibleShipments('')`):** Exact parity with `/tally-push` — `!FINISHED_ENTRY_STATUSES.has(boeStatus) || !FINISHED_ENTRY_STATUSES.has(invoiceStatus) || changedAfterPush`. Includes sub-filter pills: `All Pending`, `BOE Voucher Pending`, `Purchase Invoice Pending`.
5. **BOE Done — Delivery Pending (`Dashboard.GetActionQueues`):** Non-deleted, non-terminal, non-cancelled shipments with no `factory_delivery_date` and no `date_of_delivery`, matching the exact 3-branch BOE-finalized rule from `backend/repositories/shipment_repo.go` (`customs_ooc_date`, `boe_details` final copy/OOC, or reconciled/closed/finalized `boe_calculations`). Sorted oldest BOE/OOC date first.

## AI Integration
- **Copilot Deep-Link Bus:** Extend `AppActionEvent` in `app-events.ts` with `{ type: 'open-copilot'; prompt?: string; autoSend?: boolean }`, handled in `AppShell` and `CopilotDrawer` to launch a fresh conversation and optionally auto-send the prompt.
- **Inline Ask AI Bar & Contextual Queue Buttons:** Tab 1 includes a greeting + Ask AI command bar (English/Tamil) and per-queue "Ask AI" triggers.
- **Enriched AI Daily Priority Briefing:** Includes all 5 queue counts and top aging items, Email AI Inbox pending count, RoDTEP available/expiring credits, CEPA missed savings, and backup posture. Displays a clean Settings CTA if AI is disabled instead of a raw error toast, and clears stale briefings when Financial Year changes.

## Verified Bug Fixes Included
1. Dual Y-axis `ComposedChart` for `Expenses & Vol` trend mode so shipment counts are readable alongside INR expenses.
2. Top Suppliers `% share` uses `overview.kpis.totalImportValueInr` instead of the Top-10 subset sum.
3. FY switch clears stale `aiBrief` and prevents mixing all-time transit delays into historical FYs.
4. Expandable `SuggestionsPanel` (`Show all N` / `Show fewer`) instead of silently clipping at 6 items.
5. Permission-safe navigation guards for BOE Entry, Operations Center, System Health, and Backups Console.
6. Local IST date consistency for `OverdueETACount` and dynamic `OverdueInsuranceReminderDays` in alert titles and suggestions, plus eliminating duplicate Workflow Health KPI display.
