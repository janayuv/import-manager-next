import fs from 'node:fs';
import path from 'node:path';
import { AUDIT_ROUTES, installWailsRuntimeMock } from '../wails-mocks.mjs';

export async function runA11yDarkAudit(page, { baseUrl, outDir }) {
  const shotBase = path.join(outDir, 'screenshots');

  const unknownMethods = new Map();
  let cur = 'init';
  await installWailsRuntimeMock(page, {
    onUnknownMethod: ({ methodId, methodName }) => {
      const key = `${methodId}:${cur}`;
      if (!unknownMethods.has(key)) {
        unknownMethods.set(key, { methodId, methodName, context: cur });
      }
    },
  });
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.goto(`${baseUrl}/`, { waitUntil: 'domcontentloaded' });
  await page.waitForTimeout(350);

  const results = {
    darkClassActive: false,
    a11yIssues: [],
    darkModeIssues: [],
    unknownWailsMethods: [],
    consoleErrors: [],
    pageErrors: [],
  };
  page.on('console', (msg) => {
    if (msg.type() === 'error') results.consoleErrors.push({ route: cur, text: msg.text() });
  });
  page.on('pageerror', (err) => {
    results.pageErrors.push({ route: cur, message: String((err && err.message) || err) });
  });

  for (const vp of [
    { w: 1344, h: 801, label: '1344' },
    { w: 1366, h: 768, label: '1366' },
    { w: 1920, h: 1080, label: '1920' },
  ]) {
    const shotDir = path.join(shotBase, `dark-${vp.label}`);
    fs.mkdirSync(shotDir, { recursive: true });
    await page.setViewportSize({ width: vp.w, height: vp.h });

    for (const r of AUDIT_ROUTES) {
      cur = `${r.slug}@${vp.label}`;
      await page.goto(`${baseUrl}/#${r.path}`, { waitUntil: 'domcontentloaded' });
      await page.waitForTimeout(450);
      await page
        .locator('text=Loading workspace module...')
        .waitFor({ state: 'hidden', timeout: 4000 })
        .catch(() => {});
      await page.waitForTimeout(150);

      await page.screenshot({ path: path.join(shotDir, `${r.slug}.png`), fullPage: false });

    const audit = await page.evaluate(() => {
      const htmlDark = document.documentElement.classList.contains('dark');

      const headings = Array.from(document.querySelectorAll('h1,h2,h3,h4,h5,h6')).filter((h) => {
        const st = window.getComputedStyle(h);
        return st.display !== 'none' && st.visibility !== 'hidden';
      });
      const levels = headings.map((h) => Number(h.tagName.slice(1)));
      const missingH1 = !levels.includes(1);
      const headingSkips = [];
      for (let i = 1; i < levels.length; i++) {
        if (levels[i] - levels[i - 1] > 1) {
          headingSkips.push(`h${levels[i - 1]}->h${levels[i]}`);
        }
      }

      const unnamedButtons = [];
      for (const b of document.querySelectorAll('button, [role="button"]')) {
        const rect = b.getBoundingClientRect();
        if (rect.width === 0 || rect.height === 0) continue;
        const hasForLabel = b.id && document.querySelector(`label[for="${CSS.escape(b.id)}"]`);
        const name = (
          b.innerText ||
          b.getAttribute('aria-label') ||
          b.getAttribute('aria-labelledby') ||
          b.getAttribute('title') ||
          (hasForLabel ? hasForLabel.innerText : '') ||
          ''
        ).trim();
        if (!name) {
          unnamedButtons.push({
            cls: String(b.className || '').slice(0, 60),
            html: b.outerHTML.slice(0, 100),
          });
        }
      }

      const unnamedLinks = [];
      for (const a of document.querySelectorAll('a[href]')) {
        const rect = a.getBoundingClientRect();
        if (rect.width === 0 || rect.height === 0) continue;
        const name = (
          a.innerText ||
          a.getAttribute('aria-label') ||
          a.getAttribute('title') ||
          ''
        ).trim();
        if (!name) {
          unnamedLinks.push({
            href: a.getAttribute('href'),
            html: a.outerHTML.slice(0, 100),
          });
        }
      }

      const unlabeledInputs = [];
      for (const inp of document.querySelectorAll('input, select, textarea')) {
        if (inp.type === 'hidden' || inp.getAttribute('aria-hidden') === 'true') continue;
        const rect = inp.getBoundingClientRect();
        if (rect.width === 0 || rect.height === 0) continue;
        const id = inp.id;
        const hasLabel =
          (id && document.querySelector(`label[for="${CSS.escape(id)}"]`)) ||
          inp.closest('label') ||
          inp.getAttribute('aria-label') ||
          inp.getAttribute('aria-labelledby');
        if (!hasLabel) {
          unlabeledInputs.push({
            tag: inp.tagName.toLowerCase(),
            type: inp.type || '',
            placeholder: inp.getAttribute('placeholder') || '',
            id: id || '',
          });
        }
      }

      const missingAlt = Array.from(document.querySelectorAll('img')).filter(
        (img) => !img.hasAttribute('alt'),
      ).length;
      const tablesWithoutTh = Array.from(document.querySelectorAll('table')).filter(
        (t) => t.querySelectorAll('th').length === 0,
      ).length;

      function parseRgb(str) {
        const m = str.match(/rgba?\((\d+),\s*(\d+),\s*(\d+)(?:,\s*([\d.]+))?\)/);
        if (!m) return null;
        return {
          r: Number(m[1]),
          g: Number(m[2]),
          b: Number(m[3]),
          a: m[4] === undefined ? 1 : Number(m[4]),
        };
      }
      function relLum(c) {
        const f = (v) => {
          v /= 255;
          return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
        };
        return 0.2126 * f(c.r) + 0.7152 * f(c.g) + 0.0722 * f(c.b);
      }
      function contrast(c1, c2) {
        const l1 = relLum(c1);
        const l2 = relLum(c2);
        return (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
      }
      function effectiveBg(el) {
        let p = el;
        while (p) {
          const bg = parseRgb(window.getComputedStyle(p).backgroundColor);
          if (bg && bg.a > 0.1) return bg;
          p = p.parentElement;
        }
        return { r: 15, g: 23, b: 42, a: 1 };
      }

      const hardcodedLightSurface = [];
      const lowContrastSamples = [];

      const els = Array.from(document.querySelectorAll('main *, header *, aside *'));
      for (const el of els) {
        const st = window.getComputedStyle(el);
        if (st.display === 'none' || st.visibility === 'hidden') continue;
        const rect = el.getBoundingClientRect();
        if (rect.width < 40 || rect.height < 20) continue;
        const bg = parseRgb(st.backgroundColor);
        if (bg && bg.a > 0.8 && relLum(bg) > 0.75 && !el.closest('button')) {
          hardcodedLightSurface.push({
            tag: el.tagName.toLowerCase(),
            cls: String(el.className || '').slice(0, 80),
            bg: st.backgroundColor,
            text: (el.innerText || '').trim().slice(0, 40),
          });
        }
      }

      for (const el of Array.from(
        document.querySelectorAll(
          'main h1, main h2, main h3, main p, main span, main td, main th, main label, main button',
        ),
      )) {
        const st = window.getComputedStyle(el);
        if (st.display === 'none' || st.visibility === 'hidden' || Number(st.opacity) < 0.5) continue;
        if (
          !el.childNodes ||
          !Array.from(el.childNodes).some((n) => n.nodeType === 3 && n.textContent.trim().length > 1)
        ) {
          continue;
        }
        const fg = parseRgb(st.color);
        const bg = effectiveBg(el);
        if (fg && bg) {
          const cr = contrast(fg, bg);
          if (cr < 3.0) {
            lowContrastSamples.push({
              tag: el.tagName.toLowerCase(),
              text: (el.innerText || '').trim().slice(0, 40),
              color: st.color,
              bg: `rgb(${bg.r},${bg.g},${bg.b})`,
              ratio: Math.round(cr * 100) / 100,
              cls: String(el.className || '').slice(0, 60),
            });
          }
        }
      }

      return {
        htmlDark,
        missingH1,
        headingSkips,
        unnamedButtonsCount: unnamedButtons.length,
        unnamedButtonsSample: unnamedButtons.slice(0, 5),
        unnamedLinksCount: unnamedLinks.length,
        unlabeledInputsCount: unlabeledInputs.length,
        unlabeledInputsSample: unlabeledInputs.slice(0, 5),
        missingAlt,
        tablesWithoutTh,
        hardcodedLightSurfaceCount: hardcodedLightSurface.length,
        hardcodedLightSurfaceSample: hardcodedLightSurface.slice(0, 5),
        lowContrastCount: lowContrastSamples.length,
        lowContrastSample: lowContrastSamples.slice(0, 5),
      };
    });

    if (audit.htmlDark) results.darkClassActive = true;
    if (
      audit.missingH1 ||
      audit.headingSkips.length > 0 ||
      audit.unnamedButtonsCount > 0 ||
      audit.unnamedLinksCount > 0 ||
      audit.unlabeledInputsCount > 0 ||
      audit.missingAlt > 0 ||
      audit.tablesWithoutTh > 0
    ) {
      results.a11yIssues.push({
        route: cur,
        missingH1: audit.missingH1,
        headingSkips: audit.headingSkips,
        unnamedButtonsCount: audit.unnamedButtonsCount,
        unnamedButtonsSample: audit.unnamedButtonsSample,
        unnamedLinksCount: audit.unnamedLinksCount,
        unlabeledInputsCount: audit.unlabeledInputsCount,
        unlabeledInputsSample: audit.unlabeledInputsSample,
        missingAlt: audit.missingAlt,
        tablesWithoutTh: audit.tablesWithoutTh,
      });
    }
    if (!audit.htmlDark || audit.hardcodedLightSurfaceCount > 0 || audit.lowContrastCount > 0) {
      results.darkModeIssues.push({
        route: cur,
        htmlDark: audit.htmlDark,
        hardcodedLightSurfaceCount: audit.hardcodedLightSurfaceCount,
        hardcodedLightSurfaceSample: audit.hardcodedLightSurfaceSample,
        lowContrastCount: audit.lowContrastCount,
        lowContrastSample: audit.lowContrastSample,
      });
    }
    }
  }

  results.unknownWailsMethods = Array.from(unknownMethods.values());
  return results;
}
