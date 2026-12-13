import fs from 'node:fs';
import path from 'node:path';
import { createWailsMockMap, installWailsRuntimeMock } from '../wails-mocks.mjs';

export async function runContainerFixedAudit(page, { baseUrl, outDir }) {
  const shotDir = path.join(outDir, 'screenshots', 'container-check');
  fs.mkdirSync(shotDir, { recursive: true });

  const wizState = {
    workflowId: 'wf-1',
    shipment: {
      id: 'SHP-002',
      supplierId: 'sup-2',
      supplierName: 'Koyo Precision Co',
      invoiceNumber: 'INV-2026-101',
      invoiceDate: '2026-11-10',
      goodsCategory: 'Bearings',
      invoiceValue: 18500,
      invoiceCurrency: 'USD',
      incoterm: 'FOB',
      shipmentMode: 'Sea',
      shipmentType: 'FCL',
      blAwbNumber: 'BL-2026',
      blAwbDate: '2026-11-12',
      vesselName: 'MV Pacific',
      containerNumber: 'MSCU1234',
      grossWeightKg: 1200,
      etd: '2026-11-05',
      eta: '2026-12-01',
      status: 'frozen',
      dateOfDelivery: '2026-12-03',
      isFrozen: true,
      createdAt: '',
    },
    currentStepKey: 'freeze',
    overallStatus: 'FROZEN',
    freezeOverrideConfirmed: false,
    lastSyncedAt: '2026-12-12T08:00:00Z',
    completionPercent: 100,
    milestones: [
      { milestoneKey: 'received_invoice', title: 'Received Invoice', status: 'COMPLETED', stepNumber: 1, completedCount: 2, totalCount: 2, optionalCount: 0, pendingCount: 0, blockedCount: 0 },
      { milestoneKey: 'bl_awb', title: 'BL / AWB', status: 'COMPLETED', stepNumber: 2, completedCount: 1, totalCount: 1, optionalCount: 0, pendingCount: 0, blockedCount: 0 },
      { milestoneKey: 'boe_first_copy', title: 'BOE First Copy', status: 'COMPLETED', stepNumber: 3, completedCount: 1, totalCount: 1, optionalCount: 0, pendingCount: 0, blockedCount: 0 },
      { milestoneKey: 'boe_final_copy', title: 'BOE Final Copy', status: 'COMPLETED', stepNumber: 4, completedCount: 1, totalCount: 1, optionalCount: 0, pendingCount: 0, blockedCount: 0 },
      { milestoneKey: 'delivery_warehouse', title: 'Delivery / Warehouse', status: 'COMPLETED', stepNumber: 5, completedCount: 1, totalCount: 1, optionalCount: 0, pendingCount: 0, blockedCount: 0 },
      { milestoneKey: 'expenses', title: 'Expenses', status: 'COMPLETED', stepNumber: 6, completedCount: 1, totalCount: 1, optionalCount: 0, pendingCount: 0, blockedCount: 0 },
      { milestoneKey: 'freeze', title: 'Freeze', status: 'COMPLETED', stepNumber: 7, completedCount: 1, totalCount: 1, optionalCount: 0, pendingCount: 0, blockedCount: 0 },
    ],
    activities: [],
    invoices: [],
    payments: [],
    supplierPaymentPaid: 18500,
    supplierPaymentPending: 0,
    boeAttachments: [],
    containers: [],
    expenses: [],
    totalExpensesPaise: 0,
    freezeReadiness: {
      shipmentId: 'SHP-002',
      isFrozen: true,
      canFreezeWithoutWarning: true,
      requiresOverride: false,
      completedCount: 8,
      optionalCount: 0,
      pendingCount: 0,
      blockedCount: 0,
      pendingItems: [],
      blockedItems: [],
      excludedInformational: [],
      supplierPaymentStatus: 'PAID',
    },
  };

  const mockMap = createWailsMockMap();
  mockMap['1419195916'] = {
    items: Array.from({ length: 18 }, (_, i) => ({
      id: `sup-${i}`,
      supplierName: `Supplier ${i}`,
      shortName: `S${i}`,
      country: 'DE',
      email: `s${i}@test.example`,
      phone: '1234',
      currency: 'EUR',
      paymentTerms: 'Net 30',
      isActive: true,
    })),
    totalCount: 18,
    page: 1,
    pageSize: 20,
  };
  mockMap['1321864000'] = [
    {
      shipmentId: 'SHP-002',
      supplierName: 'Koyo Precision Co',
      invoiceNumber: 'INV-2026-101',
      status: 'frozen',
      currentStepKey: 'freeze',
      overallStatus: 'FROZEN',
      isFrozen: true,
      completionPct: 100,
    },
  ];
  mockMap['729903974'] = wizState;
  mockMap['873760935'] = wizState;
  mockMap['1439182531'] = wizState;
  mockMap['1881401732'] = wizState;

  const unknownMethods = new Map();
  let curTest = 'init';
  await installWailsRuntimeMock(page, {
    mockMap,
    onUnknownMethod: ({ methodId, methodName }) => {
      const key = `${methodId}:${curTest}`;
      if (!unknownMethods.has(key)) {
        unknownMethods.set(key, { methodId, methodName, context: curTest });
      }
    },
  });
  await page.setViewportSize({ width: 1366, height: 768 });
  await page.goto(`${baseUrl}/`, { waitUntil: 'domcontentloaded' });
  await page.waitForTimeout(350);

  const scrollPage = async (y) =>
    await page.evaluate((targetY) => {
      const m = document.querySelector('main');
      if (m && m.scrollHeight > m.clientHeight + 20) {
        m.scrollTop = targetY;
        if (m.scrollTop > 0) return { target: 'main', scrollTop: Math.round(m.scrollTop) };
      }
      window.scrollTo(0, targetY);
      return { target: 'window', scrollTop: Math.round(window.scrollY) };
    }, y);

  const checks = [];

  // 1. Scrolled <Dialog> inside <main> (/suppliers -> Import CSV)
  curTest = 'suppliers-csv-dialog-scrolled';
  await page.goto(`${baseUrl}/#/suppliers`, { waitUntil: 'domcontentloaded' });
  await page.waitForTimeout(500);
  await page
    .locator('text=Loading workspace module...')
    .waitFor({ state: 'hidden', timeout: 5000 })
    .catch(() => {});
  const importBtn = page.getByRole('button', { name: /Import CSV/i }).first();
  await importBtn.waitFor({ state: 'visible', timeout: 5000 });
  const scroll1 = await scrollPage(320);
  await page.waitForTimeout(150);
  await importBtn.evaluate((el) => el.click());
  await page.waitForTimeout(250);

  checks.push(
    await page.evaluate((scrollInfo) => {
      const main = document.querySelector('main');
      const overlay = document.querySelector('.fixed.inset-0');
      const dlg = document.querySelector('[role="dialog"]');
      const ovRect = overlay ? overlay.getBoundingClientRect() : null;
      const dlgRect = dlg ? dlg.getBoundingClientRect() : null;
      return {
        test: 'suppliers-csv-dialog-scrolled',
        scrollInfo,
        containerType: main ? getComputedStyle(main).containerType : null,
        overlayInBody: overlay ? overlay.parentElement === document.body : false,
        overlayRect: ovRect
          ? {
              left: Math.round(ovRect.left),
              top: Math.round(ovRect.top),
              width: Math.round(ovRect.width),
              height: Math.round(ovRect.height),
            }
          : null,
        dialogRect: dlgRect
          ? {
              left: Math.round(dlgRect.left),
              top: Math.round(dlgRect.top),
              width: Math.round(dlgRect.width),
              height: Math.round(dlgRect.height),
            }
          : null,
        viewportCenterDiffX: dlgRect
          ? Math.round((dlgRect.left + dlgRect.right) / 2 - window.innerWidth / 2)
          : null,
        viewportCenterDiffY: dlgRect
          ? Math.round((dlgRect.top + dlgRect.bottom) / 2 - window.innerHeight / 2)
          : null,
      };
    }, scroll1),
  );
  await page.screenshot({ path: path.join(shotDir, 'suppliers-dialog-scrolled.png') });
  await page.keyboard.press('Escape');
  await page.waitForTimeout(150);

  // 2. Command Palette while scrolled
  await page.keyboard.press('Control+k');
  await page.waitForTimeout(200);
  checks.push(
    await page.evaluate(() => {
      const dlg = document.querySelector('[role="dialog"]');
      const rect = dlg ? dlg.getBoundingClientRect() : null;
      return {
        test: 'command-palette-scrolled',
        windowScrollY: Math.round(window.scrollY),
        dialogFound: !!dlg,
        dialogRect: rect
          ? {
              left: Math.round(rect.left),
              top: Math.round(rect.top),
              width: Math.round(rect.width),
              height: Math.round(rect.height),
            }
          : null,
        viewportCenterDiffX: rect
          ? Math.round((rect.left + rect.right) / 2 - window.innerWidth / 2)
          : null,
      };
    }),
  );
  await page.screenshot({ path: path.join(shotDir, 'command-palette-scrolled.png') });
  await page.keyboard.press('Escape');
  await page.waitForTimeout(150);

  // 3. Scrolled <AlertDialog> inside <main> (/shipment-wizard Unfreeze)
  curTest = 'wizard-alertdialog-scrolled';
  await page.goto(`${baseUrl}/#/shipment-wizard?shipmentId=SHP-002`, { waitUntil: 'domcontentloaded' });
  await page.waitForTimeout(500);
  await page
    .locator('text=Loading workspace module...')
    .waitFor({ state: 'hidden', timeout: 5000 })
    .catch(() => {});
  await page.waitForTimeout(200);
  const scroll3 = await scrollPage(260);
  await page.waitForTimeout(150);
  const unfreezeBtn = page.getByRole('button', { name: /Unfreeze/i }).first();
  if (await unfreezeBtn.isVisible().catch(() => false)) {
    await unfreezeBtn.click();
    await page.waitForTimeout(250);
  }
  checks.push(
    await page.evaluate((scrollInfo) => {
      const main = document.querySelector('main');
      const overlay = document.querySelector('.fixed.inset-0');
      const dlg = document.querySelector('[role="alertdialog"], [role="dialog"]');
      const ovRect = overlay ? overlay.getBoundingClientRect() : null;
      const dlgRect = dlg ? dlg.getBoundingClientRect() : null;
      return {
        test: 'wizard-alertdialog-scrolled',
        scrollInfo,
        containerType: main ? getComputedStyle(main).containerType : null,
        foundAlertDialog: !!dlg,
        overlayInBody: overlay ? overlay.parentElement === document.body : false,
        overlayRect: ovRect
          ? {
              left: Math.round(ovRect.left),
              top: Math.round(ovRect.top),
              width: Math.round(ovRect.width),
              height: Math.round(ovRect.height),
            }
          : null,
        dialogRect: dlgRect
          ? {
              left: Math.round(dlgRect.left),
              top: Math.round(dlgRect.top),
              width: Math.round(dlgRect.width),
              height: Math.round(dlgRect.height),
            }
          : null,
        viewportCenterDiffX: dlgRect
          ? Math.round((dlgRect.left + dlgRect.right) / 2 - window.innerWidth / 2)
          : null,
        viewportCenterDiffY: dlgRect
          ? Math.round((dlgRect.top + dlgRect.bottom) / 2 - window.innerHeight / 2)
          : null,
      };
    }, scroll3),
  );
  await page.screenshot({ path: path.join(shotDir, 'wizard-alertdialog-scrolled.png') });

  const failed = checks.filter((c) => {
    if (c.test === 'command-palette-scrolled') {
      return !c.dialogFound || Math.abs(c.viewportCenterDiffX ?? 99) > 2;
    }
    return (
      !c.overlayInBody ||
      !c.overlayRect ||
      c.overlayRect.left !== 0 ||
      c.overlayRect.top !== 0 ||
      c.overlayRect.width !== 1366 ||
      c.overlayRect.height !== 768 ||
      Math.abs(c.viewportCenterDiffX ?? 99) > 2 ||
      Math.abs(c.viewportCenterDiffY ?? 99) > 2
    );
  });

  return {
    checks,
    passed: failed.length === 0,
    failedCount: failed.length,
    unknownWailsMethods: Array.from(unknownMethods.values()),
  };
}
