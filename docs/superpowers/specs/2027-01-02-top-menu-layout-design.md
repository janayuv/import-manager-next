# Classic Desktop Top Menu Bar Layout & Laptop Density Design

**Date:** 2027-01-02  
**Status:** Approved  

## Problem
On laptop screens (1024px–1440px, or 1080p at 125%–150% Windows scaling), the permanent `256px` left `<aside>` sidebar in `AppShell.tsx` plus `48px` horizontal `<main>` padding (`sm:p-6`) consumes ~320px of horizontal space before tables or multi-field forms begin, causing fields and columns to clip or require heavy horizontal scrolling.

## Approaches Considered
1. **Option 1: Classic Desktop Top Menu Bar (2-Row ERP Header)** — *Selected*
   - Removes the left `<aside>` completely (+256px horizontal space).
   - Row 1 (`40px`): Utility bar with brand link, `CompanySwitcher`, compact `Search (Ctrl+K)`, `Ask AI`, `NotificationCenter`, Compact Density toggle (`Ctrl+B`), compact `ThemeModeToggle`, and `Account` dropdown (username/role, Updates, Shortcuts, Sign Out).
   - Row 2 (`36px`): Module menu bar (`Dashboard` + 7 dropdown menus: `Import Shipment`, `Procurement`, `Customs`, `Expenses & Reports`, `Master Data`, `Tally Prime` [desktop-only], and `Admin` [3-column grouped menu for `Data & System`, `Automation & Ops`, `Security & Diagnostics`]).
2. **Option 2: Single-Row Top Bar + Mega-Menu + Quick Links** — Saves vertical height (~28px) but adds an extra click for less-frequent modules.
3. **Option 3: Slide-Over Overlay Drawer** — Recovers width, but requires opening the drawer for every page switch.

## Architecture & Key Decisions
- **Shared Nav Config (`nav-config.ts`)**: Single source of truth for all 9 `NAV_GROUPS` (36 routes), permissions, `desktopOnly` flags, and `TOP_MENU_ENTRIES`.
- **Badge Rollup**: `Import Shipment` trigger displays rolled-up `gmailPending` and `insuranceOverdue` badges only when closed (`!isOpen`), avoiding duplicate DOM badges when the dropdown is open.
- **Compact Density (`data-density="compact"`)**: Persisted in `localStorage` (`im_ui_density`), defaulting to `'compact'` on viewports `<= 1440px` and `'comfortable'` on wider screens; `Ctrl+B` toggles density. Unlayered CSS in `index.css` scoped to `main` tightens padding, table cells, inputs, and `.ui-page-stack` spacing.
- **Slim Status Bar & Mobile Drawer**: `AppStatusBar` slims from `h-7` to `h-6`. `< 768px` keeps the slide-over mobile drawer.
