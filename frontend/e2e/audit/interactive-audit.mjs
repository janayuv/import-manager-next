import fs from 'node:fs';
import path from 'node:path';
import { AUDIT_ROUTES, installWailsRuntimeMock } from '../wails-mocks.mjs';

const DESTRUCTIVE_RE =
  /delete|purge|remove|reset|revoke|logout|sign out|shutdown|kill|wipe|drop|destroy|restore|rollback|vacuum|rekey|export|download|backup now|run now|apply update|freeze|open folder/i;

export async function runInteractiveAudit(page, { baseUrl, outDir }) {
  const shotDir = path.join(outDir, 'screenshots', 'dialogs');
  fs.mkdirSync(shotDir, { recursive: true });

  let currentContext = 'init';
  const unknownMethods = new Map();
  const results = {
    routesVisited: [],
    tabIssues: [],
    tabsTestedTotal: 0,
    dialogsTested: [],
    dialogIssues: [],
    expensesPopoverCheck: null,
    unknownWailsMethods: [],
    consoleErrors: [],
    pageErrors: [],
  };

  page.on('console', (msg) => {
    if (
      msg.type() === 'error' ||
      (msg.type() === 'warning' &&
        /dialog|aria|radix|title|description|hydration|validate/i.test(msg.text()))
    ) {
      results.consoleErrors.push({ context: currentContext, type: msg.type(), text: msg.text() });
    }
  });
  page.on('pageerror', (err) => {
    results.pageErrors.push({
      context: currentContext,
      message: String((err && err.message) || err),
    });
  });

  await page.addInitScript(() => {
    const origClick = HTMLInputElement.prototype.click;
    HTMLInputElement.prototype.click = function (...args) {
      if (this && this.type === 'file') {
        return;
      }
      return origClick.apply(this, args);
    };
  });

  await installWailsRuntimeMock(page, {
    onUnknownMethod: ({ methodId, methodName }) => {
      const key = `${methodId}:${currentContext}`;
      if (!unknownMethods.has(key)) {
        unknownMethods.set(key, { methodId, methodName, context: currentContext });
      }
    },
  });
  await page.setViewportSize({ width: 1366, height: 768 });
  await page.goto(`${baseUrl}/`, { waitUntil: 'domcontentloaded' });
  await page.waitForTimeout(350);

  for (const r of AUDIT_ROUTES) {
    const routeUrl = `${baseUrl}/#${r.path}`;
    currentContext = r.slug;
    results.routesVisited.push(r.slug);
    await page.goto(routeUrl, { waitUntil: 'domcontentloaded' });
    await page.waitForTimeout(400);
    await page
      .locator('text=Loading workspace module...')
      .waitFor({ state: 'hidden', timeout: 3000 })
      .catch(() => {});
    await page.waitForTimeout(150);

    // 1. Test all visible [role="tab"] tabs
    const tabCount = await page.locator('[role="tab"]').count();
    for (let ti = 0; ti < tabCount; ti++) {
      const tab = page.locator('[role="tab"]').nth(ti);
      const isVis = await tab.isVisible().catch(() => false);
      const isDis = await tab.isDisabled().catch(() => true);
      if (!isVis || isDis) continue;
      const tabName = ((await tab.innerText().catch(() => '')) || '').trim() || `tab-${ti}`;
      currentContext = `${r.slug} [tab:${tabName}]`;
      const errBefore = results.consoleErrors.length + results.pageErrors.length;
      await tab.click({ timeout: 1500 }).catch(() => {});
      await page.waitForTimeout(200);
      results.tabsTestedTotal++;
      const tabCheck = await page.evaluate(() => {
        const vw = window.innerWidth;
        const docOverflowX = document.documentElement.scrollWidth - vw;
        const hasErrBoundary = /Module Render Error|Something went wrong/i.test(
          document.body.innerText || '',
        );
        const panel = document.querySelector(
          '[role="tabpanel"][data-state="active"], [role="tabpanel"]:not([hidden])',
        );
        const emptyPanel = panel ? (panel.innerText || '').trim().length === 0 : false;
        return { docOverflowX, hasErrBoundary, emptyPanel };
      });
      const errAfter = results.consoleErrors.length + results.pageErrors.length;
      if (
        tabCheck.docOverflowX > 2 ||
        tabCheck.hasErrBoundary ||
        tabCheck.emptyPanel ||
        errAfter > errBefore
      ) {
        const shotPath = path.join(shotDir, `${r.slug}-tab-${ti}.png`);
        await page.screenshot({ path: shotPath }).catch(() => {});
        results.tabIssues.push({
          route: r.slug,
          tab: tabName,
          ...tabCheck,
          newErrors: errAfter - errBefore,
          screenshot: shotPath,
        });
      }
    }

    // Reload clean route state before dialog discovery
    await page.goto(routeUrl, { waitUntil: 'domcontentloaded' });
    await page.waitForTimeout(350);
    await page
      .locator('text=Loading workspace module...')
      .waitFor({ state: 'hidden', timeout: 3000 })
      .catch(() => {});

    // 2. Discover candidate buttons inside <main> that may open dialogs
    const candidates = await page.evaluate(() => {
      const main = document.querySelector('main') || document.body;
      const btns = Array.from(main.querySelectorAll('button'));
      return btns
        .map((b, idx) => {
          const rect = b.getBoundingClientRect();
          return {
            idx,
            text: (b.innerText || b.getAttribute('aria-label') || b.getAttribute('title') || '')
              .trim()
              .slice(0, 60),
            disabled: b.disabled || b.getAttribute('aria-disabled') === 'true',
            visible: rect.width > 0 && rect.height > 0,
            hasPopup: b.getAttribute('aria-haspopup'),
            role: b.getAttribute('role'),
          };
        })
        .filter(
          (x) =>
            x.visible &&
            !x.disabled &&
            x.role !== 'tab' &&
            x.role !== 'combobox' &&
            x.role !== 'switch',
        );
    });

    const seenLabels = new Set();
    let testedOnPage = 0;
    for (const c of candidates) {
      if (testedOnPage >= 10) break;
      if (!c.text || DESTRUCTIVE_RE.test(c.text)) continue;
      if (seenLabels.has(c.text.toLowerCase())) continue;
      if (
        !/add|new|create|edit|import|filter|config|setting|detail|view|inspect|preview|explain|draft|calc|upload|connect|manage|schedule|change|setup|enable|register|allocate|reconcile|help|rule|test|verify|select/i.test(
          c.text,
        ) &&
        !c.hasPopup
      ) {
        continue;
      }
      seenLabels.add(c.text.toLowerCase());
      testedOnPage++;

      const btn = page.locator('main button').nth(c.idx);
      if (!(await btn.isVisible().catch(() => false))) continue;
      const liveText = (
        (await btn.innerText().catch(() => '')) ||
        (await btn.getAttribute('aria-label').catch(() => '')) ||
        (await btn.getAttribute('title').catch(() => '')) ||
        ''
      )
        .trim()
        .slice(0, 60);
      if (liveText !== c.text) continue;

      currentContext = `${r.slug} [btn:${c.text}]`;
      const errBefore = results.consoleErrors.length + results.pageErrors.length;
      await btn.click({ timeout: 1500 }).catch(() => {});
      await page.waitForTimeout(250);

      if (!page.url().includes(`#${r.path}`)) {
        await page.goto(routeUrl, { waitUntil: 'domcontentloaded' });
        await page.waitForTimeout(300);
        continue;
      }

      const dlgCount = await page.locator('[role="dialog"], [role="alertdialog"]').count();
      if (dlgCount > 0) {
        const dlgInfo = await page.evaluate(() => {
          const dlg = document.querySelector('[role="dialog"], [role="alertdialog"]');
          if (!dlg) return null;
          const rect = dlg.getBoundingClientRect();
          const vw = window.innerWidth;
          const vh = window.innerHeight;
          const title = (
            dlg.querySelector('h1,h2,h3,[data-slot="dialog-title"]')?.innerText || ''
          ).trim();
          const hasAriaTitle =
            !!dlg.getAttribute('aria-labelledby') || !!dlg.getAttribute('aria-label');
          const inputs = Array.from(dlg.querySelectorAll('input, select, textarea'));
          const unlabeledInputs = inputs.filter((inp) => {
            if (inp.type === 'hidden' || inp.getAttribute('aria-hidden') === 'true') return false;
            const id = inp.id;
            const hasLabel =
              (id && dlg.querySelector(`label[for="${CSS.escape(id)}"]`)) ||
              inp.closest('label') ||
              inp.getAttribute('aria-label') ||
              inp.getAttribute('aria-labelledby');
            return !hasLabel;
          }).length;
          const overflowX = dlg.scrollWidth > dlg.clientWidth + 4;
          const clippedOutsideViewport =
            rect.right > vw + 2 || rect.left < -2 || rect.bottom > vh + 2 || rect.top < -2;
          const hasForm = !!dlg.querySelector('form') || inputs.length > 0;
          const hasSubmit = Array.from(dlg.querySelectorAll('button')).some((b) =>
            /save|create|submit|add|update|confirm|apply/i.test(b.innerText || ''),
          );
          return {
            title,
            hasAriaTitle,
            width: Math.round(rect.width),
            height: Math.round(rect.height),
            overflowX,
            clippedOutsideViewport,
            inputCount: inputs.length,
            unlabeledInputs,
            hasForm,
            hasSubmit,
          };
        });

        let validationTested = false;
        let validationMessages = 0;
        let validationCrashed = false;

        if (dlgInfo && dlgInfo.hasForm && dlgInfo.hasSubmit && /add|new|create|register/i.test(c.text)) {
          const submitBtn = page
            .locator(
              '[role="dialog"] button[type="submit"], [role="dialog"] button:has-text("Save"), [role="dialog"] button:has-text("Create"), [role="dialog"] button:has-text("Add")',
            )
            .first();
          if (await submitBtn.isVisible().catch(() => false)) {
            validationTested = true;
            const eBeforeVal = results.pageErrors.length;
            await submitBtn.click({ timeout: 1200 }).catch(() => {});
            await page.waitForTimeout(200);
            validationCrashed = results.pageErrors.length > eBeforeVal;
            validationMessages = await page
              .evaluate(() => {
                const dlg = document.querySelector('[role="dialog"]');
                if (!dlg) return 0;
                return dlg.querySelectorAll(
                  '[aria-invalid="true"], .text-destructive, [role="alert"], :invalid',
                ).length;
              })
              .catch(() => 0);
          }
        }

        const errAfter = results.consoleErrors.length + results.pageErrors.length;
        const hasIssue =
          !dlgInfo ||
          dlgInfo.overflowX ||
          dlgInfo.clippedOutsideViewport ||
          !dlgInfo.hasAriaTitle ||
          dlgInfo.unlabeledInputs > 0 ||
          validationCrashed ||
          errAfter > errBefore;

        const shotPath = path.join(shotDir, `${r.slug}-dlg-${testedOnPage}.png`);
        if (hasIssue) {
          await page.screenshot({ path: shotPath }).catch(() => {});
          results.dialogIssues.push({
            route: r.slug,
            trigger: c.text,
            ...dlgInfo,
            validationTested,
            validationMessages,
            validationCrashed,
            newErrors: errAfter - errBefore,
            screenshot: shotPath,
          });
        }
        results.dialogsTested.push({
          route: r.slug,
          trigger: c.text,
          title: dlgInfo ? dlgInfo.title : '',
          hasIssue,
          validationTested,
          validationMessages,
        });

        await page.keyboard.press('Escape').catch(() => {});
        await page.waitForTimeout(180);
        if ((await page.locator('[role="dialog"], [role="alertdialog"]').count()) > 0) {
          const closeBtn = page
            .locator(
              '[role="dialog"] button:has-text("Cancel"), [role="dialog"] button:has-text("Close"), [role="dialog"] button[aria-label="Close"]',
            )
            .first();
          if (await closeBtn.isVisible().catch(() => false)) {
            await closeBtn.click().catch(() => {});
            await page.waitForTimeout(180);
          }
          if ((await page.locator('[role="dialog"], [role="alertdialog"]').count()) > 0) {
            await page.mouse.click(12, 12).catch(() => {});
            await page.waitForTimeout(150);
          }
          if ((await page.locator('[role="dialog"], [role="alertdialog"]').count()) > 0) {
            results.dialogIssues.push({
              route: r.slug,
              trigger: c.text,
              issue: 'dialog_did_not_close_on_escape_cancel_or_outside_click',
            });
            await page.goto(routeUrl, { waitUntil: 'domcontentloaded' });
            await page.waitForTimeout(300);
          }
        }
      }
    }

    // 3. Dedicated check for Expenses shipment selector popover outside-click behavior
    if (r.slug === 'expenses') {
      await page.goto('about:blank');
      await page.goto(routeUrl, { waitUntil: 'domcontentloaded' });
      await page.waitForTimeout(350);
      const addExpenseBtn = page
        .getByRole('button', { name: /New Expense Invoice|Add Expense|New Expense/i })
        .first();
      if (await addExpenseBtn.isVisible().catch(() => false)) {
        await addExpenseBtn.click();
        await page.waitForTimeout(250);
        const shipmentCombo = page.locator('main button[role="combobox"][aria-label="Shipment"]').first();
        if (await shipmentCombo.isVisible().catch(() => false)) {
          await shipmentCombo.click();
          await page.waitForTimeout(200);
          const openCount = await page.locator('[role="dialog"]').count();
          await page.mouse.click(500, 140);
          await page.waitForTimeout(200);
          const afterOutsideCount = await page.locator('[role="dialog"]').count();
          results.expensesPopoverCheck = {
            opened: openCount > 0,
            closedOnOutsideClick: openCount > 0 && afterOutsideCount === 0,
            openCount,
            afterOutsideCount,
          };
        }
      }
    }
  }

  results.unknownWailsMethods = Array.from(unknownMethods.values());
  return results;
}
