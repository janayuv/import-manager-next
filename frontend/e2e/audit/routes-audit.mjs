import fs from 'node:fs';
import path from 'node:path';
import { AUDIT_ROUTES, installWailsRuntimeMock } from '../wails-mocks.mjs';

export async function runRoutesAudit(page, { baseUrl, outDir }) {
  const shotBase = path.join(outDir, 'screenshots');
  const unknownMethods = new Map();
  let currentRoute = 'boot';
  let unauthMode = false;

  const findings = {
    consoleErrors: [],
    consoleWarnings: [],
    pageErrors: [],
    failedRequests: [],
    httpErrors: [],
    unknownWailsMethods: [],
    layoutIssues: [],
    routeStatus: [],
  };

  page.on('console', (msg) => {
    const type = msg.type();
    const text = msg.text();
    if (type === 'error') {
      findings.consoleErrors.push({ route: currentRoute, text });
    } else if (type === 'warning') {
      findings.consoleWarnings.push({ route: currentRoute, text });
    }
  });
  page.on('pageerror', (err) => {
    findings.pageErrors.push({
      route: currentRoute,
      message: String((err && err.message) || err),
    });
  });
  page.on('requestfailed', (req) => {
    findings.failedRequests.push({
      route: currentRoute,
      url: req.url(),
      method: req.method(),
      failure: req.failure() ? req.failure().errorText : 'failed',
    });
  });
  page.on('response', (res) => {
    if (res.status() >= 400) {
      findings.httpErrors.push({
        route: currentRoute,
        url: res.url(),
        status: res.status(),
      });
    }
  });

  await installWailsRuntimeMock(page, {
    isUnauth: () => unauthMode,
    onUnknownMethod: ({ methodId, methodName }) => {
      const key = `${methodId}:${currentRoute}`;
      if (!unknownMethods.has(key)) {
        unknownMethods.set(key, { methodId, methodName, context: currentRoute });
      }
    },
  });

  async function inspectLayout(slug, vpLabel) {
    return await page.evaluate(
      ({ slug: s, vpLabel: vp }) => {
        const vw = window.innerWidth;
        const docOverflowX = document.documentElement.scrollWidth - vw;
        const bodyOverflowX = document.body.scrollWidth - vw;
        const rootEl = document.getElementById('root');
        const hasErrorBoundary = /Module Render Error|Something went wrong|Application Error/i.test(
          document.body.innerText || '',
        );

        const overflowingElements = [];
        const clippedTexts = [];
        const tableIssues = [];

        const allEls = Array.from(
          document.querySelectorAll('main *, header *, aside *, form *, [role="dialog"] *'),
        );
        for (const el of allEls) {
          if (el.classList.contains('sr-only')) continue;
          const style = window.getComputedStyle(el);
          if (style.display === 'none' || style.visibility === 'hidden' || style.opacity === '0') {
            continue;
          }
          const rect = el.getBoundingClientRect();
          if (rect.width === 0 || rect.height === 0) continue;

          let inScrollX = false;
          let p = el.parentElement;
          while (p && p !== document.body) {
            const ps = window.getComputedStyle(p);
            if (
              (ps.overflowX === 'auto' || ps.overflowX === 'scroll') &&
              p.scrollWidth > p.clientWidth + 2
            ) {
              inScrollX = true;
              break;
            }
            p = p.parentElement;
          }

          if (!inScrollX && rect.right > vw + 3) {
            overflowingElements.push({
              tag: el.tagName.toLowerCase(),
              cls: String(el.className || '').slice(0, 80),
              text: (el.innerText || '').trim().slice(0, 40),
              right: Math.round(rect.right),
              vw,
            });
          }

          if (
            (style.overflowX === 'hidden' || style.overflowX === 'clip') &&
            el.scrollWidth > el.clientWidth + 4 &&
            style.textOverflow !== 'ellipsis' &&
            !el.closest('svg')
          ) {
            clippedTexts.push({
              tag: el.tagName.toLowerCase(),
              cls: String(el.className || '').slice(0, 80),
              text: (el.innerText || '').trim().slice(0, 40),
              scrollW: el.scrollWidth,
              clientW: el.clientWidth,
            });
          }
        }

        const tables = Array.from(document.querySelectorAll('table'));
        tables.forEach((tbl, idx) => {
          const tr = tbl.getBoundingClientRect();
          let hasScrollWrapper = false;
          let p = tbl.parentElement;
          while (p && p !== document.body) {
            const ps = window.getComputedStyle(p);
            if (ps.overflowX === 'auto' || ps.overflowX === 'scroll') {
              hasScrollWrapper = true;
              break;
            }
            p = p.parentElement;
          }
          const parentRect = tbl.parentElement ? tbl.parentElement.getBoundingClientRect() : tr;
          if (!hasScrollWrapper && tr.width > parentRect.width + 4) {
            tableIssues.push({
              tableIndex: idx,
              issue: 'table_exceeds_non_scroll_parent',
              tableWidth: Math.round(tr.width),
              parentWidth: Math.round(parentRect.width),
            });
          }
          const ths = Array.from(tbl.querySelectorAll('th'));
          const tinyThs = ths
            .filter((th) => {
              const r = th.getBoundingClientRect();
              return r.width > 0 && r.width < 32 && (th.innerText || '').trim().length > 3;
            })
            .map((th) => (th.innerText || '').trim());
          if (tinyThs.length > 0) {
            tableIssues.push({
              tableIndex: idx,
              issue: 'squished_headers',
              headers: tinyThs,
            });
          }
        });

        return {
          slug: s,
          vpLabel: vp,
          docOverflowX,
          bodyOverflowX,
          hasErrorBoundary,
          emptyRoot: !rootEl || (rootEl.innerText || '').trim().length === 0,
          overflowCount: overflowingElements.length,
          overflowSample: overflowingElements.slice(0, 5),
          clippedCount: clippedTexts.length,
          clippedSample: clippedTexts.slice(0, 5),
          tableIssues,
        };
      },
      { slug, vpLabel },
    );
  }

  // Unauthenticated LoginPage at 1344x801, 1366x768 & 1920x1080
  unauthMode = true;
  currentRoute = 'login';
  for (const vp of [
    { w: 1344, h: 801, label: '1344' },
    { w: 1366, h: 768, label: '1366' },
    { w: 1920, h: 1080, label: '1920' },
  ]) {
    const vpDir = path.join(shotBase, vp.label);
    fs.mkdirSync(vpDir, { recursive: true });
    await page.setViewportSize({ width: vp.w, height: vp.h });
    await page.goto('about:blank');
    await page.goto(baseUrl + '/', { waitUntil: 'domcontentloaded' });
    await page.waitForTimeout(450);
    await page.screenshot({ path: path.join(vpDir, 'login.png'), fullPage: false });
    const l = await inspectLayout('login', vp.label);
    findings.routeStatus.push({
      slug: 'login',
      vp: vp.label,
      url: page.url(),
      emptyRoot: l.emptyRoot,
      hasErrorBoundary: l.hasErrorBoundary,
    });
    if (
      l.docOverflowX > 2 ||
      l.bodyOverflowX > 2 ||
      l.overflowCount > 0 ||
      l.clippedCount > 0 ||
      l.tableIssues.length > 0 ||
      l.hasErrorBoundary ||
      l.emptyRoot
    ) {
      findings.layoutIssues.push(l);
    }
  }

  // Authenticated routes at 1344x801, 1366x768 & 1920x1080
  unauthMode = false;
  await page.goto('about:blank');
  await page.goto(baseUrl + '/', { waitUntil: 'domcontentloaded' });
  await page.waitForTimeout(350);

  for (const vp of [
    { w: 1344, h: 801, label: '1344' },
    { w: 1366, h: 768, label: '1366' },
    { w: 1920, h: 1080, label: '1920' },
  ]) {
    const vpDir = path.join(shotBase, vp.label);
    await page.setViewportSize({ width: vp.w, height: vp.h });
    for (const r of AUDIT_ROUTES) {
      currentRoute = `${r.slug}@${vp.label}`;
      await page.goto(`${baseUrl}/#${r.path}`, { waitUntil: 'domcontentloaded' });
      await page.waitForTimeout(500);
      await page
        .locator('text=Loading workspace module...')
        .waitFor({ state: 'hidden', timeout: 4000 })
        .catch(() => {});
      await page.waitForTimeout(200);
      await page.screenshot({ path: path.join(vpDir, `${r.slug}.png`), fullPage: false });
      const l = await inspectLayout(r.slug, vp.label);
      findings.routeStatus.push({
        slug: r.slug,
        vp: vp.label,
        url: page.url(),
        emptyRoot: l.emptyRoot,
        hasErrorBoundary: l.hasErrorBoundary,
      });
      if (
        l.docOverflowX > 2 ||
        l.bodyOverflowX > 2 ||
        l.overflowCount > 0 ||
        l.clippedCount > 0 ||
        l.tableIssues.length > 0 ||
        l.hasErrorBoundary ||
        l.emptyRoot
      ) {
        findings.layoutIssues.push(l);
      }
    }
  }

  findings.unknownWailsMethods = Array.from(unknownMethods.values());
  return findings;
}
