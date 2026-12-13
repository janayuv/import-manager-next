# UI Audit Suite (`audit:ui`)

Runs an automated, mocked-Vite Playwright audit across all 37 authenticated routes plus `LoginPage` (`1366×768` and `1920×1080`), interactive tabs/dialogs, dark-mode/accessibility checks, and scrolled `@container` fixed overlay checks.

## Run

```powershell
cd frontend
npm run audit:ui
```

Generated reports and screenshots are written to gitignored `frontend/playwright-report/audit/` (`summary.md`, `summary.json`, `screenshots/`).

## Refreshing Wails Mocks After Regenerating Bindings

Whenever Go backend services change and bindings are regenerated (`task common:generate:bindings` or `wails3 generate bindings -ts ./...`), Wails recalculates numeric `$Call.ByID(<id>)` method hashes or adds new method IDs under `frontend/bindings/`.

If `frontend/e2e/wails-mocks.mjs` is missing any called `methodID`, `npm run audit:ui` **fails loudly and exits non-zero**, printing the resolved Go service/method name (from `frontend/bindings/**/*.ts`), `methodID`, audit pass, and route context.

To refresh `frontend/e2e/wails-mocks.mjs`:

1. Regenerate bindings from the repository root:
   ```powershell
   task common:generate:bindings
   ```
2. Run `npm run audit:ui` in `frontend/`.
3. If unmocked method IDs are reported:
   - Look up the printed service/method in `frontend/bindings/` to inspect its return type (in `models.ts`).
   - Add (or update) `"<methodID>": <sample-json>` inside `BASE_MOCK_MAP` in `frontend/e2e/wails-mocks.mjs`. (If an existing method signature/package changed and its old `methodID` is no longer present in `frontend/bindings/`, migrate its mock payload from the old ID to the new ID.)
   - If a new route was added in `frontend/src/App.tsx`, add `{ slug, path }` to `AUDIT_ROUTES` in `frontend/e2e/wails-mocks.mjs`.
4. Re-run `npm run audit:ui` and confirm `Mock Completeness (wails/runtime)` reports `PASS` with `0` unmocked calls.
