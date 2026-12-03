# Sidebar Category Reorganization & Collapsible Sections Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Reorganize the `AppShell` sidebar into a pinned `Dashboard` link plus 8 domain-focused collapsible categories (all collapsed by default) with `localStorage` persistence and active-route auto-expansion.

**Architecture:** Extract/define pure navigation configuration (`PINNED_NAV_ITEMS` and `NAV_GROUPS` with `id`, `title`, `items`) and `localStorage` state helpers in `frontend/src/components/layout/AppShell.tsx`, render accessible `<button aria-expanded>` category headers with `ChevronDown`/`ChevronRight` and collapsed `gmailPending` badge support, and keep desktop `w-16` icon-rail mode showing divider-separated icons for all permitted links.

**Tech Stack:** React 19, TypeScript, React Router (`NavLink`, `useLocation`), Tailwind CSS v4, `lucide-react`, Vitest + React Testing Library.

**Spec:** `docs/superpowers/specs/2026-12-03-sidebar-collapsible-categories-design.md`

## Global Constraints

- Pinned top item: `Dashboard` (`/`).
- Exact 8 collapsible categories (all 8 default collapsed): `Import Shipment`, `Procurement & Payments`, `Customs`, `Expenses & Reports`, `Master Data`, `Data & System`, `Automation & Ops`, `Security & Diagnostics`.
- All 35 existing routes, RBAC `permission` gates, and `gmailPending` badge wiring must remain intact.
- Persist expand/collapse state in `localStorage` under `im_sidebar_expanded_groups`.
- Preserve `w-16` icon-only collapsed sidebar (`im_sidebar_hidden`) and mobile drawer navigation.

## Review Focus

- Corrupted or non-object JSON in `localStorage['im_sidebar_expanded_groups']` falls back safely to all categories collapsed.
- Restricted WebView environments where `localStorage.getItem`/`setItem` throws do not break rendering or toggling.
- Navigating to or landing directly on a route inside a collapsed category automatically expands that category.
- When `Import Shipment` is collapsed and `gmailPendingCount > 0`, the pending count badge renders on the `Import Shipment` category header; when expanded, it renders on `Email AI Inbox`.
- Categories where the user lacks permissions for every item do not render at all.

---

### Task 1: Update & Add Sidebar Category & Collapse Tests

**Files:**
- Modify: `frontend/src/App.test.tsx:200-260`
- Modify: `frontend/src/pages/GmailAgent.test.tsx:391-435`

**Interfaces:**
- Consumes: `AppShell` navigation DOM (`button[aria-expanded]` for category toggles, `Dashboard` pinned link, `im_sidebar_expanded_groups` in `localStorage`).

- [ ] **Step 1: Update `App.test.tsx` and `GmailAgent.test.tsx` with assertions for pinned Dashboard, 8 default-collapsed categories, toggling, persistence, and active-route auto-expand**

  - In `frontend/src/App.test.tsx`, update the `Show sidebar` assertions to verify:
    - `Dashboard` link is visible immediately (pinned).
    - All 8 category buttons (`Import Shipment`, `Procurement & Payments`, `Customs`, `Expenses & Reports`, `Master Data`, `Data & System`, `Automation & Ops`, `Security & Diagnostics`) render with `aria-expanded="false"` by default, so links like `RoDTEP Scrips` are not shown until expanded.
    - Clicking `Customs` expands it (`aria-expanded="true"`), reveals `RoDTEP Scrips` and `CEPA Savings Details`, and persists `"customs":true` in `localStorage['im_sidebar_expanded_groups']`.
    - Invalid JSON in `localStorage['im_sidebar_expanded_groups']` still renders cleanly with all categories collapsed.
    - Landing on `#/rodtep` automatically expands `Customs`.
  - In `frontend/src/pages/GmailAgent.test.tsx`, verify that when `Import Shipment` is collapsed by default, the live pending badge `'3'` appears on the `Import Shipment` toggle, updates to `'5'` on `gmail:proposals_updated`, and expanding `Import Shipment` reveals the `Email AI Inbox` link with badge `'5'`.

- [ ] **Step 2: Run targeted tests to verify they fail before implementation**

  Run: `npm test -- src/App.test.tsx src/pages/GmailAgent.test.tsx` (in `frontend/`)
  Expected: FAIL because `AppShell.tsx` still renders old group titles (`Core Operations`, `RoDTEP & CEPA`) without collapsible buttons.

---

### Task 2: Implement Collapsible Category Navigation in `AppShell.tsx`

**Files:**
- Modify: `frontend/src/components/layout/AppShell.tsx`

**Interfaces:**
- Produces:
  - `NavGroup` with `id: string`, `title: string`, `items: NavItem[]`
  - `PINNED_NAV_ITEMS: NavItem[]` (`Dashboard`)
  - `NAV_GROUPS: NavGroup[]` (8 categories covering the remaining 34 items)
  - `SIDEBAR_GROUPS_STORAGE_KEY = 'im_sidebar_expanded_groups'`
  - `readInitialExpandedGroups(): Record<string, boolean>`

- [ ] **Step 1: Update `NAV_GROUPS` and add `PINNED_NAV_ITEMS` + `readInitialExpandedGroups()` in `AppShell.tsx`**

  - Define `PINNED_NAV_ITEMS` containing `{ to: '/', label: 'Dashboard', icon: LayoutDashboard }`.
  - Define the 8 `NAV_GROUPS` with stable `id` slugs (`import-shipment`, `procurement-payments`, `customs`, `expenses-reports`, `master-data`, `data-system`, `automation-ops`, `security-diagnostics`) and the exact item groupings from the spec.
  - Implement `readInitialExpandedGroups()` to safely parse `localStorage[SIDEBAR_GROUPS_STORAGE_KEY]` only when it is a non-null plain object with boolean entries, returning `{}` otherwise (all collapsed by default).

- [ ] **Step 2: Add collapsible state, `localStorage` persistence, active-route auto-expand, and accessible toggle headers in `AppShell`**

  - Use `useLocation()` from `react-router-dom` and an effect to auto-expand the group containing `location.pathname` when navigated to.
  - Render `PINNED_NAV_ITEMS` above the collapsible groups in both expanded sidebar and mobile drawer (and with a divider in `w-16` icon-rail mode).
  - For each group with `visibleItems.length > 0`:
    - In icon-only mode (`collapsed === true`), render divider + all `visibleItems` icons (ignoring section collapse state).
    - In expanded/mobile mode (`collapsed === false`), render a `<button type="button" aria-expanded={isOpen} aria-controls={panelId}>` header showing `group.title`, a `ChevronDown` or `ChevronRight` icon, and the `gmailPending` count badge when collapsed and `gmailPendingCount > 0`.
    - When `isOpen`, render the group's `visibleItems` inside `<div id={panelId}>`.

- [ ] **Step 3: Run tests and type-check to verify everything passes**

  Run in `frontend/`:
  - `npm test -- src/App.test.tsx src/pages/GmailAgent.test.tsx`
  - `npm run type-check`
  - `npm test`
  Expected: All tests pass with 0 failures and `tsc --noEmit` exits 0.
