import { spawn } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { chromium } from 'playwright';
import { runA11yDarkAudit } from './a11y-dark-audit.mjs';
import { runContainerFixedAudit } from './container-fixed-audit.mjs';
import { runInteractiveAudit } from './interactive-audit.mjs';
import { runRoutesAudit } from './routes-audit.mjs';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const FRONTEND_DIR = path.resolve(__dirname, '../..');
const OUT_DIR = path.join(FRONTEND_DIR, 'playwright-report', 'audit');
const PORT = Number(process.env.AUDIT_PORT || 4173);
const BASE_URL = `http://127.0.0.1:${PORT}`;

async function waitForServer(url, timeoutMs = 45000) {
  const start = Date.now();
  while (Date.now() - start < timeoutMs) {
    try {
      const res = await fetch(url);
      if (res.ok) return;
    } catch {}
    await new Promise((r) => setTimeout(r, 300));
  }
  throw new Error(`Timed out waiting for Vite server at ${url}`);
}

function startViteServer() {
  const viteBin = path.join(FRONTEND_DIR, 'node_modules', 'vite', 'bin', 'vite.js');
  const child = spawn(
    process.execPath,
    [viteBin, '--host', '127.0.0.1', '--port', String(PORT), '--strictPort'],
    {
      cwd: FRONTEND_DIR,
      stdio: ['ignore', 'pipe', 'pipe'],
      windowsHide: true,
    },
  );
  child.stderr.on('data', (chunk) => {
    const s = chunk.toString();
    if (s.toLowerCase().includes('error')) process.stderr.write(s);
  });
  return child;
}

function stopProcess(child) {
  if (!child || child.killed) return;
  try {
    child.kill('SIGTERM');
  } catch {}
  setTimeout(() => {
    try {
      if (!child.killed) child.kill('SIGKILL');
    } catch {}
  }, 1500).unref();
}

function collectUnknownMethods({ routes, interactive, a11yDark, containerFixed }) {
  const seen = new Map();
  for (const [pass, list] of [
    ['routes', routes.unknownWailsMethods ?? []],
    ['interactive', interactive.unknownWailsMethods ?? []],
    ['a11y-dark', a11yDark.unknownWailsMethods ?? []],
    ['container-fixed', containerFixed.unknownWailsMethods ?? []],
  ]) {
    for (const item of list) {
      const key = `${item.methodId}:${item.context}`;
      if (!seen.has(key)) {
        seen.set(key, { pass, ...item });
      }
    }
  }
  return Array.from(seen.values());
}

function buildMarkdownSummary({ routes, interactive, a11yDark, containerFixed }) {
  const unknownMethods = collectUnknownMethods({ routes, interactive, a11yDark, containerFixed });
  const nonHeadingA11y = a11yDark.a11yIssues.filter(
    (x) =>
      x.missingH1 ||
      x.unnamedButtonsCount > 0 ||
      x.unnamedLinksCount > 0 ||
      x.unlabeledInputsCount > 0 ||
      x.missingAlt > 0 ||
      x.tablesWithoutTh > 0,
  );
  const headingSkipCount = a11yDark.a11yIssues.filter((x) => x.headingSkips.length > 0).length;

  const lines = [
    '# UI Audit Summary Report (Mocked Vite)',
    '',
    `- **Target:** ${BASE_URL}`,
    `- **Generated:** ${new Date().toISOString()}`,
    '',
    '| Audit Pass | Result | Details |',
    '| :--- | :--- | :--- |',
    `| Routes & Layout (37 routes + login @ 1344, 1366 & 1920) | ${routes.consoleErrors.length === 0 && routes.pageErrors.length === 0 && routes.failedRequests.length === 0 && routes.httpErrors.length === 0 && routes.layoutIssues.length === 0 ? 'PASS' : 'ISSUES'} | Checks: ${routes.routeStatus.length}, Console errors: ${routes.consoleErrors.length}, Page errors: ${routes.pageErrors.length}, HTTP/Req errors: ${routes.failedRequests.length + routes.httpErrors.length}, Layout issues: ${routes.layoutIssues.length}, Warnings: ${routes.consoleWarnings.length} |`,
    `| Interactive Tabs & Dialogs | ${interactive.tabIssues.length === 0 && interactive.dialogIssues.length === 0 && interactive.consoleErrors.length === 0 && interactive.pageErrors.length === 0 ? 'PASS' : 'ISSUES'} | Tabs tested: ${interactive.tabsTestedTotal} (issues: ${interactive.tabIssues.length}), Dialogs tested: ${interactive.dialogsTested.length} (issues: ${interactive.dialogIssues.length}), Expenses popover closed on outside click: ${interactive.expensesPopoverCheck?.closedOnOutsideClick ?? 'n/a'} |`,
    `| Accessibility & Dark Mode | ${a11yDark.darkClassActive && a11yDark.darkModeIssues.length === 0 && nonHeadingA11y.length === 0 && a11yDark.consoleErrors.length === 0 && a11yDark.pageErrors.length === 0 ? 'PASS' : 'ISSUES'} | \`html.dark\`: ${a11yDark.darkClassActive}, Dark issues: ${a11yDark.darkModeIssues.length}, Non-heading a11y issues: ${nonHeadingA11y.length}, Heading skips (\`h1->h3\` card.tsx): ${headingSkipCount} routes |`,
    `| \`@container\` Fixed Overlays (scrolled) | ${containerFixed.passed ? 'PASS' : 'FAIL'} | Checked: ${containerFixed.checks.length}, Failed: ${containerFixed.failedCount} |`,
    `| Mock Completeness (\`wails/runtime\`) | ${unknownMethods.length === 0 ? 'PASS' : 'STALE MOCKS'} | Unmocked method calls: ${unknownMethods.length} |`,
    '',
  ];

  if (unknownMethods.length > 0) {
    lines.push(
      '## Stale Mocks / Unmocked Wails Methods',
      '',
      'Add these methodIDs to `frontend/e2e/wails-mocks.mjs` (see `frontend/e2e/audit/README.md`):',
      '',
      '```json',
      JSON.stringify(unknownMethods, null, 2),
      '```',
      '',
    );
  }

  if (routes.layoutIssues.length > 0) {
    lines.push('## Layout Issues', '', '```json', JSON.stringify(routes.layoutIssues, null, 2), '```', '');
  }
  if (interactive.dialogIssues.length > 0) {
    lines.push('## Dialog Issues', '', '```json', JSON.stringify(interactive.dialogIssues, null, 2), '```', '');
  }
  if (nonHeadingA11y.length > 0) {
    lines.push('## Accessibility Issues (excluding card.tsx heading skips)', '', '```json', JSON.stringify(nonHeadingA11y, null, 2), '```', '');
  }
  return lines.join('\n');
}

async function main() {
  fs.mkdirSync(OUT_DIR, { recursive: true });
  const vite = startViteServer();
  let browser;

  try {
    await waitForServer(BASE_URL);
    browser = await chromium.launch({ headless: true });

    const ctx1 = await browser.newContext();
    const routes = await runRoutesAudit(await ctx1.newPage(), { baseUrl: BASE_URL, outDir: OUT_DIR });
    await ctx1.close();

    const ctx2 = await browser.newContext();
    const interactive = await runInteractiveAudit(await ctx2.newPage(), { baseUrl: BASE_URL, outDir: OUT_DIR });
    await ctx2.close();

    const ctx3 = await browser.newContext();
    const a11yDark = await runA11yDarkAudit(await ctx3.newPage(), { baseUrl: BASE_URL, outDir: OUT_DIR });
    await ctx3.close();

    const ctx4 = await browser.newContext();
    const containerFixed = await runContainerFixedAudit(await ctx4.newPage(), { baseUrl: BASE_URL, outDir: OUT_DIR });
    await ctx4.close();

    const report = { routes, interactive, a11yDark, containerFixed };
    const summaryMd = buildMarkdownSummary(report);

    fs.writeFileSync(path.join(OUT_DIR, 'summary.json'), JSON.stringify(report, null, 2), 'utf8');
    fs.writeFileSync(path.join(OUT_DIR, 'summary.md'), summaryMd, 'utf8');
    console.log(summaryMd);

    const unknownMethods = collectUnknownMethods(report);
    const nonHeadingA11y = a11yDark.a11yIssues.filter(
      (x) =>
        x.missingH1 ||
        x.unnamedButtonsCount > 0 ||
        x.unnamedLinksCount > 0 ||
        x.unlabeledInputsCount > 0 ||
        x.missingAlt > 0 ||
        x.tablesWithoutTh > 0,
    );
    const hasFailure =
      unknownMethods.length > 0 ||
      routes.consoleErrors.length > 0 ||
      routes.pageErrors.length > 0 ||
      routes.failedRequests.length > 0 ||
      routes.httpErrors.length > 0 ||
      routes.layoutIssues.length > 0 ||
      interactive.tabIssues.length > 0 ||
      interactive.dialogIssues.length > 0 ||
      interactive.consoleErrors.length > 0 ||
      interactive.pageErrors.length > 0 ||
      interactive.expensesPopoverCheck?.closedOnOutsideClick === false ||
      !a11yDark.darkClassActive ||
      a11yDark.darkModeIssues.length > 0 ||
      nonHeadingA11y.length > 0 ||
      a11yDark.consoleErrors.length > 0 ||
      a11yDark.pageErrors.length > 0 ||
      !containerFixed.passed;

    if (unknownMethods.length > 0) {
      console.error(
        '\n[audit:ui] FAIL: Stale Wails mocks detected. Unmocked method calls:\n' +
          unknownMethods
            .map((m) => `  - ${m.methodName} (methodID=${m.methodId}, pass=${m.pass}, context=${m.context})`)
            .join('\n'),
      );
    }

    if (hasFailure) {
      process.exitCode = 1;
    }
  } finally {
    if (browser) await browser.close().catch(() => {});
    stopProcess(vite);
  }
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
