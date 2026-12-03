# Sidebar Category Reorganization & Collapsible Sections Design

**Date:** 2026-12-03
**Size:** Small change (`frontend/src/components/layout/AppShell.tsx` and sidebar tests)

## Intent & Why
Reorganize the 35 navigation items in [AppShell.tsx](file:///d:/Import%20System/frontend/src/components/layout/AppShell.tsx) into clearer, domain-focused categories with collapsible sections so daily import workflows are cleanly separated from master data and rarely used admin/diagnostic screens, reducing sidebar clutter and vertical scrolling.

## Goals, Non-Goals & Anti-Goals
- **Goals:**
  - Group all 35 existing routes into intuitive workflow categories with no lost routes, permissions, or badges.
  - Keep `Dashboard` pinned at the top outside collapsible sections for constant one-click access.
  - Allow each category to expand/collapse independently, persist state in `localStorage`, and auto-expand when the user navigates to a route inside a collapsed category.
  - Preserve full functionality in both desktop (expanded `w-64` and collapsed `w-16` icon rail) and mobile drawer navigation.
- **Non-Goals:**
  - Changing route paths, page components, RBAC permissions, or `CommandPaletteDialog` command categories.
  - Adding drag-and-drop sidebar customization or user-created groups.
- **Anti-Goals:**
  - Hiding active route visibility or pending `Email AI Inbox` counts when a section is collapsed.
  - Breaking keyboard navigation or screen reader semantics on section headers.

## Constraints
- Must preserve all existing RBAC `permission` gates and `gmailPending` live badge behavior.
- Must use the existing Tailwind CSS v4 + design token system (`index.css`, `lucide-react`, `Button`/`Badge` patterns).
- Must keep `w-16` icon-only sidebar mode (`im_sidebar_hidden`) working cleanly with divider-separated icons and accessible `aria-label` / `title` attributes.
- Existing tests in [App.test.tsx](file:///d:/Import%20System/frontend/src/App.test.tsx) and [GmailAgent.test.tsx](file:///d:/Import%20System/frontend/src/pages/GmailAgent.test.tsx) must pass (with `App.test.tsx` updated for the new category names and new collapsible tests added).

## Approaches Considered
1. **Domain-Focused Categories + Persistent Multi-Open Sections *(Chosen)*:** Split broad buckets (`Core Operations`, `Customs & Finance`) into 8 focused categories plus pinned `Dashboard`. All 8 categories default collapsed, and expand/collapse state persists in `localStorage`. Lets users keep only the sections they are currently working in open without clutter.
2. **Same Categories, Strict Accordion Mode:** Only one category open at a time. Keeps sidebar short, but adds extra clicks when moving between two active workflows (e.g., Import Shipment and Customs).
3. **Minimal 4-Bucket Merge:** Combine into 4 large groups (`Operations`, `Customs & Incentives`, `Expenses & Reports`, `System & Admin`). Fewer headers, but leaves `Operations` (~11 items) and `System & Admin` (~13 items) overly long.

## Design Details (Approved Decisions)
- **Pinned Top Item:**
  - `Dashboard` (`/`)
- **Collapsible Categories & Items (34 grouped items + 1 pinned = 35 total; all 8 categories default collapsed):**
  1. **Import Shipment** *(default collapsed)*: `Email AI Inbox` (`/gmail-agent`, `data.read`, `gmailPending`), `Shipments` (`/shipments`), `Shipment Wizard` (`/shipment-wizard`, `data.read`), `Transit Tracker` (`/transit-shipments`), `Invoices` (`/invoices`), `Invoice Wizard` (`/invoice-wizard`)
  2. **Procurement & Payments** *(default collapsed)*: `Purchase Orders` (`/purchase-orders`), `Payments & Annexures` (`/payments`), `Advance & Material Tracker` (`/advance-reconciliation`)
  3. **Customs** *(default collapsed)*: `BOE Entry` (`/boe-entry`), `BOE Registry` (`/boe`), `Reconciled BOEs` (`/reconciled-boe`), `CBIC Rates` (`/cbic-rates`), `RoDTEP Scrips` (`/rodtep`), `CEPA Savings Details` (`/cepa-savings`, `data.read`)
  4. **Expenses & Reports** *(default collapsed)*: `Expenses` (`/expenses`), `Expense Reports` (`/expense-reports`), `Landed Cost Report` (`/reports/landed-cost`), `Part Period Analysis` (`/part-analysis`)
  5. **Master Data** *(default collapsed)*: `Suppliers` (`/suppliers`), `Item Master` (`/items`)
  6. **Data & System** *(default collapsed)*: `Database & Backups` (`/database`, `backup.create`), `Recycle Bin` (`/recycle-bin`, `recycle_bin.view`), `Settings` (`/settings`)
  7. **Automation & Ops** *(default collapsed)*: `Operations Center` (`/admin/operations-center`, `automation.ops_center`), `Automation Center` (`/admin/automation-center`, `automation.view`), `Automation Rules` (`/admin/automation-rules`, `automation.view`)
  8. **Security & Diagnostics** *(default collapsed)*: `Security Center` (`/admin/security-center`, `security.session_read`), `Roles & Permissions` (`/admin/roles-permissions`, `role.read`), `Audit Trail` (`/admin/activity-log`, `admin.activity_log`), `User Activity` (`/admin/user-activity`, `admin.user_activity`), `System Health` (`/admin/system-health`, `admin.system_health`), `System Tools` (`/admin/system-tools`, `admin.system_tools`), `Error Center` (`/admin/error-center`, `admin.system_health`)
- **Collapse & Persistence Behavior:**
  - Store a `Record<string, boolean>` map of group `id` -> `expanded` in `localStorage` under a dedicated key (`im_sidebar_expanded_groups`), defaulting every category to `false` (collapsed) when unset or invalid.
  - Use `<button type="button" aria-expanded={isOpen} aria-controls={...}>` for each category header with a `ChevronDown`/`ChevronRight` indicator.
  - When a category containing `gmailPending` is collapsed and `gmailPendingCount > 0`, show the pending badge on the category header so alerts remain visible.
  - On route changes (`useLocation()`), if the active route belongs to a currently collapsed category, automatically expand that category.
  - In desktop icon-only mode (`sidebarHidden === true`), render all visible icons grouped with thin horizontal dividers, unaffected by section collapse state.

## Left to Implementation
- Exact header padding, chevron sizing/transition, and active-category highlight styling consistent with existing `AppShell.tsx` tokens.
- Verification via `npm test` and `npm run type-check` (and Playwright/browser check if available).
