import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { toast } from 'sonner';
import { AppShell } from '@/components/layout/AppShell';
import { TallyExpensesPage } from '@/pages/TallyExpensesPage';
import { useAuth } from '@/contexts/AuthContext';
import { useCompany } from '@/contexts/CompanyContext';
import {
  tallyService,
  type TallyExpensePreviews,
  type TallyExpenseQueueRow,
  type TallyExpenseScanMatch,
  type TallySafetyReport,
  type TallySettings,
} from '@/services/tally-service';

vi.mock('sonner', () => ({
  toast: {
    success: vi.fn(),
    error: vi.fn(),
    info: vi.fn(),
    warning: vi.fn(),
  },
}));

vi.mock('@/contexts/AuthContext', () => ({
  useAuth: vi.fn(),
  useOptionalAuth: () => null,
}));

vi.mock('@/components/gmail/GmailAgentBridge', () => ({
  GmailAgentBridge: () => null,
}));

vi.mock('@/services/gmail-agent-service', () => ({
  gmailAgentService: {
    getPendingCount: vi.fn().mockResolvedValue({ needsActionTotal: 0 }),
  },
}));

vi.mock('@/services/insurance-service', () => ({
  insuranceService: {
    getOverdueCount: vi.fn().mockResolvedValue(0),
  },
}));

vi.mock('@/services/company-service', () => ({
  companyService: {
    listCompanies: vi.fn().mockResolvedValue([]),
    getActiveCompany: vi.fn().mockResolvedValue(null),
  },
}));

vi.mock('@/contexts/CompanyContext', () => ({
  useCompany: vi.fn(),
}));

vi.mock('@/services/tally-service', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/services/tally-service')>();
  return {
    ...actual,
    tallyService: {
      getSettings: vi.fn(),
      listEligibleExpenseInvoices: vi.fn(),
      previewExpenseVouchers: vi.fn(),
      runExpenseSafetyCheck: vi.fn(),
      exportExpenseVoucherXml: vi.fn(),
      pushExpenseVoucher: vi.fn(),
      pushBothExpenseVouchers: vi.fn(),
      verifyExpensePushStatus: vi.fn(),
      resetExpensePushLock: vi.fn(),
      markExpenseManualDone: vi.fn(),
      bulkMarkExpenseManualDone: vi.fn(),
      undoExpenseManualDone: vi.fn(),
      scanTallyExpenseMatches: vi.fn(),
      isPushInProgress: vi.fn(),
    },
  };
});

const baseSettings: TallySettings = {
  id: 1,
  serverUrl: 'http://localhost:9000',
  tallyCompanyName: 'INZI Controls - ICI',
  tallyCompanyGuid: 'guid-ici-1',
  tallyLockDate: '2026-03-31',
  invoiceVoucherType: 'Purchase',
  boeVoucherType: 'Import Purchases',
  defaultPurchaseLedger: 'Raw Materials - Imported',
  igstLedger: 'IGST Receivable (IMPORT)',
  customsDutyLedger: 'Customs Duty Paid(Raw Matl)',
  customsAdvanceLedger: 'Customs Duty Advance',
  boeRefPrefix: '',
  invoiceSupplierRefType: 'New Ref',
  boeAdvanceRefType: 'New Ref',
  readTimeoutSec: 10,
  writeTimeoutSec: 15,
  livePushEnabled: false,
  requireDeliveryForPush: true,
  expenseVoucherType: 'Expenses Journal',
  expenseCgstLedger: 'CGST Receivable',
  expenseSgstLedger: 'SGST Receivable',
  expenseIgstLedger: 'IGST Receivable',
  expenseTdsLedger: 'TDS - Contract',
  expenseRoundOffLedger: 'Round Off',
  expenseDefaultVoucherDate: 'TODAY',
  expenseLineRefSource: 'AUTO',
  expenseNarrationTemplate:
    '{ExpenseLabel} for {Supplier} INVOICE NO {ShipInvRef}[ BOE No {BOERef}][ and TDS deducted @ {TDSRate}% on Rs {BaseINR} Rs {TDSINR}]',
  expenseGoLiveDate: '2026-10-01',
  lastSyncedAt: '2026-12-18T10:00:00Z',
  updatedAt: '2026-12-18T10:00:00Z',
  updatedBy: 'admin',
};

const queueFixtures: TallyExpenseQueueRow[] = [
  {
    expenseInvoiceId: 'EXP-DIRECT-1',
    shipmentId: 'SHP-101',
    shipmentInvoiceNo: 'ICKK-CHEN260827',
    shipmentInvoiceDate: '2026-08-27',
    shipmentMode: 'FCL',
    beNumber: '4808561',
    beDate: '2026-09-20',
    supplierId: 'sup-1',
    supplierName: 'Inzi Controls Korea',
    supplierShortName: 'INZI KOREA',
    serviceProviderId: 'sp-cu',
    serviceProviderName: 'CU Global Logistics',
    invoiceNo: '2026-27/TI00671',
    invoiceDate: '2026-10-05',
    currency: 'INR',
    isPaidByClearingAgent: false,
    clearingAgentId: '',
    clearingAgentName: '',
    chaReimburseInvoiceNo: '',
    chaReimburseInvoiceDate: '',
    chaGroupKey: '',
    chaGroupIndex: 0,
    chaGroupCount: 0,
    baseAmountInr: 29110,
    gstAmountInr: 5240,
    tdsAmountInr: 582,
    grossAmountInr: 34350,
    netPayableInr: 33768,
    isLegacy: false,
    eligible: true,
    needsMapping: false,
    mappingIssues: [],
    eligibilityBadge: 'Ready',
    ineligibleReason: '',
    billStatus: '',
    billVoucherNumber: '',
    billLogId: '',
    chaStatus: '',
    chaVoucherNumber: '',
    chaLogId: '',
    changedAfterPush: false,
    billChangedAfterPush: false,
    chaChangedAfterPush: false,
    driftDiffs: [],
  },
  {
    expenseInvoiceId: 'EXP-CHA-1',
    shipmentId: 'SHP-102',
    shipmentInvoiceNo: 'DEVP/INZI260730-01',
    shipmentInvoiceDate: '2026-07-30',
    shipmentMode: 'LCL',
    beNumber: '5511223',
    beDate: '2026-10-05',
    supplierId: 'sup-1',
    supplierName: 'Inzi Controls Korea',
    supplierShortName: 'INZI KOREA',
    serviceProviderId: 'sp-kailash',
    serviceProviderName: 'Kailash CFS',
    invoiceNo: 'KINVLCL262715765',
    invoiceDate: '2026-10-09',
    currency: 'INR',
    isPaidByClearingAgent: true,
    clearingAgentId: 'sp-manthra',
    clearingAgentName: 'MANTHRA SHIPPING',
    chaReimburseInvoiceNo: '377A',
    chaReimburseInvoiceDate: '2026-10-14',
    chaGroupKey: 'sp-manthra:377A',
    chaGroupIndex: 1,
    chaGroupCount: 2,
    baseAmountInr: 43800,
    gstAmountInr: 7884,
    tdsAmountInr: 876,
    grossAmountInr: 51684,
    netPayableInr: 50808,
    isLegacy: false,
    eligible: true,
    needsMapping: false,
    mappingIssues: [],
    eligibilityBadge: 'Ready',
    ineligibleReason: '',
    billStatus: '',
    billVoucherNumber: '',
    billLogId: '',
    chaStatus: '',
    chaVoucherNumber: '',
    chaLogId: '',
    changedAfterPush: false,
    billChangedAfterPush: false,
    chaChangedAfterPush: false,
    driftDiffs: [],
  },
  {
    expenseInvoiceId: 'EXP-CHA-2',
    shipmentId: 'SHP-102',
    shipmentInvoiceNo: 'DEVP/INZI260730-01',
    shipmentInvoiceDate: '2026-07-30',
    shipmentMode: 'LCL',
    beNumber: '5511223',
    beDate: '2026-10-05',
    supplierId: 'sup-1',
    supplierName: 'Inzi Controls Korea',
    supplierShortName: 'INZI KOREA',
    serviceProviderId: 'sp-total',
    serviceProviderName: 'Total Transport',
    invoiceNo: 'MAAGILI260900290',
    invoiceDate: '2026-10-12',
    currency: 'INR',
    isPaidByClearingAgent: true,
    clearingAgentId: 'sp-manthra',
    clearingAgentName: 'MANTHRA SHIPPING',
    chaReimburseInvoiceNo: '377A',
    chaReimburseInvoiceDate: '2026-10-14',
    chaGroupKey: 'sp-manthra:377A',
    chaGroupIndex: 2,
    chaGroupCount: 2,
    baseAmountInr: 16827,
    gstAmountInr: 3028,
    tdsAmountInr: 337,
    grossAmountInr: 19855,
    netPayableInr: 19518,
    isLegacy: false,
    eligible: true,
    needsMapping: false,
    mappingIssues: [],
    eligibilityBadge: 'Ready',
    ineligibleReason: '',
    billStatus: 'PUSHED',
    billVoucherNumber: '232',
    billLogId: 'log-cha2-bill',
    chaStatus: 'FAILED',
    chaVoucherNumber: '',
    chaLogId: 'log-cha2-cha',
    changedAfterPush: false,
    billChangedAfterPush: false,
    chaChangedAfterPush: false,
    driftDiffs: [],
  },
  {
    expenseInvoiceId: 'EXP-MAP-3',
    shipmentId: 'SHP-103',
    shipmentInvoiceNo: 'AIR-9910',
    shipmentInvoiceDate: '2026-11-01',
    shipmentMode: 'Air',
    beNumber: '',
    beDate: '',
    supplierId: 'sup-1',
    supplierName: 'BS Technics',
    supplierShortName: 'BS TECH',
    serviceProviderId: 'sp-unmapped',
    serviceProviderName: 'Unmapped Air Forwarder',
    invoiceNo: 'UNMAP-003',
    invoiceDate: '2026-11-05',
    currency: 'INR',
    isPaidByClearingAgent: false,
    clearingAgentId: '',
    clearingAgentName: '',
    chaReimburseInvoiceNo: '',
    chaReimburseInvoiceDate: '',
    chaGroupKey: '',
    chaGroupIndex: 0,
    chaGroupCount: 0,
    baseAmountInr: 12000,
    gstAmountInr: 2160,
    tdsAmountInr: 240,
    grossAmountInr: 14160,
    netPayableInr: 13920,
    isLegacy: false,
    eligible: true,
    needsMapping: true,
    mappingIssues: ['Service provider ledger not mapped'],
    eligibilityBadge: 'Needs Mapping',
    ineligibleReason: '',
    billStatus: '',
    billVoucherNumber: '',
    billLogId: '',
    chaStatus: '',
    chaVoucherNumber: '',
    chaLogId: '',
    changedAfterPush: false,
    billChangedAfterPush: false,
    chaChangedAfterPush: false,
    driftDiffs: [],
  },
  {
    expenseInvoiceId: 'EXP-LEGACY-4',
    shipmentId: 'SHP-104',
    shipmentInvoiceNo: 'OLD-SHP-01',
    shipmentInvoiceDate: '2026-08-10',
    shipmentMode: 'FCL',
    beNumber: '1122334',
    beDate: '2026-08-15',
    supplierId: 'sup-1',
    supplierName: 'Inzi Controls Korea',
    supplierShortName: 'INZI KOREA',
    serviceProviderId: 'sp-cu',
    serviceProviderName: 'CU Global Logistics',
    invoiceNo: 'LEGACY-INV-004',
    invoiceDate: '2026-09-15',
    currency: 'INR',
    isPaidByClearingAgent: false,
    clearingAgentId: '',
    clearingAgentName: '',
    chaReimburseInvoiceNo: '',
    chaReimburseInvoiceDate: '',
    chaGroupKey: '',
    chaGroupIndex: 0,
    chaGroupCount: 0,
    baseAmountInr: 10000,
    gstAmountInr: 1800,
    tdsAmountInr: 200,
    grossAmountInr: 11800,
    netPayableInr: 11600,
    isLegacy: true,
    eligible: true,
    needsMapping: false,
    mappingIssues: [],
    eligibilityBadge: 'Ready',
    ineligibleReason: '',
    billStatus: '',
    billVoucherNumber: '',
    billLogId: '',
    chaStatus: '',
    chaVoucherNumber: '',
    chaLogId: '',
    changedAfterPush: false,
    billChangedAfterPush: false,
    chaChangedAfterPush: false,
    driftDiffs: [],
  },
  {
    expenseInvoiceId: 'EXP-FIN-5',
    shipmentId: 'SHP-105',
    shipmentInvoiceNo: 'FIN-SHP-05',
    shipmentInvoiceDate: '2026-10-20',
    shipmentMode: 'LCL',
    beNumber: '9988776',
    beDate: '2026-10-25',
    supplierId: 'sup-1',
    supplierName: 'Inzi Controls Korea',
    supplierShortName: 'INZI KOREA',
    serviceProviderId: 'sp-fb',
    serviceProviderName: 'Freightbridge Logistics',
    invoiceNo: 'FIN-INV-005',
    invoiceDate: '2026-10-28',
    currency: 'INR',
    isPaidByClearingAgent: false,
    clearingAgentId: '',
    clearingAgentName: '',
    chaReimburseInvoiceNo: '',
    chaReimburseInvoiceDate: '',
    chaGroupKey: '',
    chaGroupIndex: 0,
    chaGroupCount: 0,
    baseAmountInr: 27829,
    gstAmountInr: 5010,
    tdsAmountInr: 557,
    grossAmountInr: 32839,
    netPayableInr: 32282,
    isLegacy: false,
    eligible: true,
    needsMapping: false,
    mappingIssues: [],
    eligibilityBadge: 'Ready',
    ineligibleReason: '',
    billStatus: 'MANUAL_DONE',
    billVoucherNumber: '90',
    billLogId: 'log-fin-5',
    chaStatus: '',
    chaVoucherNumber: '',
    chaLogId: '',
    changedAfterPush: true,
    billChangedAfterPush: true,
    chaChangedAfterPush: false,
    driftDiffs: [
      {
        entryKind: 'EXPENSE_BILL',
        field: 'baseAmountPaise',
        pushedValue: '2700000',
        currentValue: '2782900',
      },
    ],
  },
];

function makeExpensePreviewsFixture(
  overrides: Partial<TallyExpensePreviews> = {},
): TallyExpensePreviews {
  return {
    expenseInvoiceId: 'EXP-CHA-1',
    shipmentId: 'SHP-102',
    isPaidByClearingAgent: true,
    eligible: true,
    ineligibleReason: '',
    needsMapping: false,
    mappingIssues: [],
    partyRefAutoReason: 'No pending Dr advance for KINVLCL262715765/09.10.26 in Tally -> New Ref',
    chaRefAutoReason: '377A/14.10.26 already exists in Tally (₹51,684 Cr pending) -> Agst Ref',
    bill: {
      entryKind: 'EXPENSE_BILL',
      shipmentId: 'SHP-102',
      expenseInvoiceId: 'EXP-CHA-1',
      boeId: 'boe-102',
      boeCalcId: '',
      voucherType: 'Expenses Journal',
      numberingMethod: 'Automatic (Manual Override)',
      voucherNumber: '',
      voucherDate: '2026-10-16',
      referenceDateNormalized: '2026-10-16',
      missingDeliveryDate: false,
      primaryRefNo: 'DEVP/INZI260730-01/30.07.26',
      boeRefNo: '5511223/05.10.26',
      refType: 'New Ref',
      autoRefReason: 'No pending Dr advance for KINVLCL262715765/09.10.26 in Tally -> New Ref',
      partyLedgerName: 'Kailash CFS',
      invoiceNumber: 'KINVLCL262715765',
      invoiceDateNormalized: '2026-10-09',
      beNumber: '5511223',
      beDateNormalized: '2026-10-05',
      portCode: 'INMAA1',
      totalAmountInr: 51684,
      totalDrInr: 51684,
      totalCrInr: 51684,
      narration:
        'Warehouse Charges for INZI KOREA INVOICE NO DEVP/INZI260730-01/30.07.26 BOE No 5511223/05.10.26 and TDS deducted @ 2% on Rs 43800 Rs 876',
      remoteId: 'IMPMGR-EXP-comp-1-EXP-CHA-1-BILL',
      sourceHash: 'hash-exp-bill-1',
      sourceInputs: {
        invoiceAmountInr: 0,
        igstInr: 0,
        customsDutyPaidInr: 0,
        grandTotalInr: 0,
        invoiceNumber: '',
        normalizedInvoiceDate: '',
        beNumber: '',
        normalizedBeDate: '',
        boeCalcId: '',
      },
      lines: [
        {
          ledger: 'Warehouse Charges-LCL',
          refNo: 'DEVP/INZI260730-01/30.07.26',
          refType: 'New Ref',
          purpose: 'NEW',
          drCr: 'Dr',
          amountInr: 43800,
          amountLabel: '43800',
          omittedInXml: false,
          isBillwiseOn: true,
          isPartyLedger: false,
          billAllocations: [
            {
              refNo: 'DEVP/INZI260730-01/30.07.26',
              refType: 'New Ref',
              purpose: 'NEW',
              drCr: 'Dr',
              amountInr: 43800,
            },
          ],
        },
        {
          ledger: 'CGST Receivable',
          refNo: 'KINVLCL262715765/09.10.26',
          refType: 'New Ref',
          purpose: 'NEW',
          drCr: 'Dr',
          amountInr: 3942,
          amountLabel: '3942',
          omittedInXml: false,
          isBillwiseOn: true,
          isPartyLedger: false,
          billAllocations: [
            {
              refNo: 'KINVLCL262715765/09.10.26',
              refType: 'New Ref',
              purpose: 'NEW',
              drCr: 'Dr',
              amountInr: 3942,
            },
          ],
        },
        {
          ledger: 'SGST Receivable',
          refNo: 'KINVLCL262715765/09.10.26',
          refType: 'New Ref',
          purpose: 'NEW',
          drCr: 'Dr',
          amountInr: 3942,
          amountLabel: '3942',
          omittedInXml: false,
          isBillwiseOn: true,
          isPartyLedger: false,
          billAllocations: [
            {
              refNo: 'KINVLCL262715765/09.10.26',
              refType: 'New Ref',
              purpose: 'NEW',
              drCr: 'Dr',
              amountInr: 3942,
            },
          ],
        },
        {
          ledger: 'TDS - Contract',
          refNo: '',
          refType: '',
          purpose: '',
          drCr: 'Cr',
          amountInr: 876,
          amountLabel: '876',
          omittedInXml: false,
          isBillwiseOn: false,
          isPartyLedger: false,
        },
        {
          ledger: 'Kailash CFS',
          refNo: 'KINVLCL262715765/09.10.26',
          refType: 'New Ref',
          purpose: 'NEW',
          drCr: 'Cr',
          amountInr: 50808,
          amountLabel: '50808',
          omittedInXml: false,
          isBillwiseOn: true,
          isPartyLedger: true,
          billAllocations: [
            {
              refNo: 'KINVLCL262715765/09.10.26',
              refType: 'New Ref',
              purpose: 'NEW',
              drCr: 'Cr',
              amountInr: 51684,
            },
            {
              refNo: 'KINVLCL262715765/09.10.26/TDS',
              refType: 'New Ref',
              purpose: 'NEW',
              drCr: 'Dr',
              amountInr: 876,
            },
          ],
        },
      ],
      warnings: [],
    },
    cha: {
      entryKind: 'EXPENSE_CHA_REIMB',
      shipmentId: 'SHP-102',
      expenseInvoiceId: 'EXP-CHA-1',
      boeId: 'boe-102',
      boeCalcId: '',
      voucherType: 'Expenses Journal',
      numberingMethod: 'Automatic (Manual Override)',
      voucherNumber: '',
      voucherDate: '2026-10-16',
      referenceDateNormalized: '2026-10-16',
      missingDeliveryDate: false,
      primaryRefNo: 'KINVLCL262715765/09.10.26/TDS',
      boeRefNo: '5511223/05.10.26',
      refType: 'Agst Ref',
      autoRefReason: '377A/14.10.26 already exists in Tally (₹51,684 Cr pending) -> Agst Ref',
      partyLedgerName: 'MANTHRA SHIPPING',
      invoiceNumber: 'KINVLCL262715765',
      invoiceDateNormalized: '2026-10-09',
      beNumber: '5511223',
      beDateNormalized: '2026-10-05',
      portCode: 'INMAA1',
      totalAmountInr: 50808,
      totalDrInr: 50808,
      totalCrInr: 50808,
      narration:
        'Warehouse Charges for INZI KOREA INVOICE NO DEVP/INZI260730-01/30.07.26 BOE No 5511223/05.10.26 and TDS deducted @ 2% on Rs 43800 Rs 876',
      remoteId: 'IMPMGR-EXP-comp-1-EXP-CHA-1-CHA',
      sourceHash: 'hash-exp-bill-1',
      sourceInputs: {
        invoiceAmountInr: 0,
        igstInr: 0,
        customsDutyPaidInr: 0,
        grandTotalInr: 0,
        invoiceNumber: '',
        normalizedInvoiceDate: '',
        beNumber: '',
        normalizedBeDate: '',
        boeCalcId: '',
      },
      lines: [
        {
          ledger: 'Kailash CFS',
          refNo: 'KINVLCL262715765/09.10.26',
          refType: 'Agst Ref',
          purpose: 'SETTLE',
          drCr: 'Dr',
          amountInr: 50808,
          amountLabel: '50808',
          omittedInXml: false,
          isBillwiseOn: true,
          isPartyLedger: false,
          billAllocations: [
            {
              refNo: 'KINVLCL262715765/09.10.26',
              refType: 'Agst Ref',
              purpose: 'SETTLE',
              drCr: 'Dr',
              amountInr: 51684,
            },
            {
              refNo: 'KINVLCL262715765/09.10.26/TDS',
              refType: 'Agst Ref',
              purpose: 'SETTLE',
              drCr: 'Cr',
              amountInr: 876,
            },
          ],
        },
        {
          ledger: 'MANTHRA SHIPPING',
          refNo: '377A/14.10.26',
          refType: 'Agst Ref',
          purpose: 'ADD',
          drCr: 'Cr',
          amountInr: 50808,
          amountLabel: '50808',
          omittedInXml: false,
          isBillwiseOn: true,
          isPartyLedger: true,
          billAllocations: [
            {
              refNo: '377A/14.10.26',
              refType: 'Agst Ref',
              purpose: 'ADD',
              drCr: 'Cr',
              amountInr: 51684,
            },
            {
              refNo: '377A/14.10.26/TDS',
              refType: 'Agst Ref',
              purpose: 'ADD',
              drCr: 'Dr',
              amountInr: 876,
            },
          ],
        },
      ],
      warnings: [],
    },
    billError: '',
    chaError: '',
    logs: [],
    ...overrides,
  };
}

function passingSafetyReport(entryKind = 'EXPENSE_BILL', livePushEnabled = true): TallySafetyReport {
  return {
    shipmentId: 'SHP-102',
    entryKind,
    canPush: livePushEnabled,
    canExportXml: true,
    livePushEnabled,
    booksPeriodVerified: livePushEnabled,
    checks: [
      {
        id: 'local_lock_and_eligibility',
        name: 'Local Lock & Eligibility',
        status: 'PASS',
        passed: true,
        message: 'Expense invoice eligible and no active push lock',
      },
      {
        id: 'math_inputs_and_books_period',
        name: 'Math, Inputs & Books Period',
        status: 'PASS',
        passed: true,
        message: 'Math, dates, lock date, and BooksFrom period verified',
      },
      {
        id: 'loaded_company_guid',
        name: 'Loaded Tally Company Match',
        status: 'PASS',
        passed: true,
        message: 'Matched loaded company by GUID',
      },
      {
        id: 'live_masters_and_billwise',
        name: 'Live Masters & Bill-wise Check',
        status: 'PASS',
        passed: true,
        message: 'Verified ledgers, voucher type, and bill allocations in Tally',
      },
      {
        id: 'live_duplicate_check',
        name: 'Live Tally Duplicate Check',
        status: 'PASS',
        passed: true,
        message: 'No duplicate voucher found in Tally',
      },
    ],
    blockingReasons: livePushEnabled ? [] : ['Live Tally push is disabled (Phase 1a mode)'],
    warnings: [],
  };
}

function setupDefaultMocks(permissions = ['data.read', 'data.write', 'tally.push']) {
  vi.mocked(useAuth).mockReturnValue({
    loading: false,
    setupStatus: null,
    session: {
      sessionId: 'sess-1',
      userId: 'u-admin',
      username: 'admin',
      role: 'administrator',
      permissions,
      rememberMe: false,
      createdAt: '',
      lastActive: '',
      expiresAt: '',
    },
    permissions,
    warningRemainingSeconds: null,
    logoutNotice: null,
    clearLogoutNotice: vi.fn(),
    staySignedIn: vi.fn(),
    hasPermission: (perm: string) => permissions.includes(perm),
    refreshAuth: vi.fn(),
    login: vi.fn(),
    completeSetup: vi.fn(),
    logout: vi.fn(),
  });

  vi.mocked(useCompany).mockReturnValue({
    loading: false,
    isSwitching: false,
    currentCompany: {
      id: 'comp-1',
      name: 'INZI Controls',
      shortCode: 'ICI',
    } as never,
    companies: [],
    switchCompany: vi.fn(),
    createCompany: vi.fn(),
    updateCompany: vi.fn(),
    deleteCompany: vi.fn(),
    refreshCompanies: vi.fn(),
  });

  vi.mocked(tallyService.getSettings).mockResolvedValue({ ...baseSettings });
  vi.mocked(tallyService.listEligibleExpenseInvoices).mockResolvedValue([...queueFixtures]);
  vi.mocked(tallyService.previewExpenseVouchers).mockResolvedValue(makeExpensePreviewsFixture());
  vi.mocked(tallyService.runExpenseSafetyCheck).mockResolvedValue(
    passingSafetyReport('EXPENSE_BILL', true),
  );
  vi.mocked(tallyService.exportExpenseVoucherXml).mockImplementation(async (req) => ({
    logId: `log-xml-${req.entryKind}`,
    entryKind: req.entryKind,
    fileName: `tally-${req.entryKind.toLowerCase()}-${req.expenseInvoiceId}.xml`,
    remoteId: `IMPMGR-EXP-comp-1-${req.expenseInvoiceId}-${req.entryKind === 'EXPENSE_BILL' ? 'BILL' : 'CHA'}`,
    tallyCompanyName: 'INZI Controls - ICI',
    booksPeriodVerified: false,
    notice: 'Books period not verified (offline XML export)',
    xmlContent: `<ENVELOPE>${req.entryKind}</ENVELOPE>`,
    safetyReport: passingSafetyReport(req.entryKind, false),
  }));
  vi.mocked(tallyService.pushExpenseVoucher).mockResolvedValue({
    logId: 'log-push-1',
    entryKind: 'EXPENSE_CHA_REIMB',
    status: 'PUSHED',
    adopted: false,
    remoteId: 'IMPMGR-EXP-comp-1-EXP-CHA-2-CHA',
    tallyMasterId: 'MID-233',
    tallyVoucherNumber: '233',
    alteredCount: 0,
    message: 'Pushed EXPENSE_CHA_REIMB voucher to Tally (MasterID MID-233, Voucher #233)',
    safetyReport: passingSafetyReport('EXPENSE_CHA_REIMB', true),
  });
  vi.mocked(tallyService.pushBothExpenseVouchers).mockResolvedValue({
    bill: {
      logId: 'log-bill-both',
      entryKind: 'EXPENSE_BILL',
      status: 'PUSHED',
      adopted: false,
      remoteId: 'IMPMGR-EXP-comp-1-EXP-CHA-1-BILL',
      tallyMasterId: 'MID-230',
      tallyVoucherNumber: '230',
      alteredCount: 0,
      message: 'Pushed EXPENSE_BILL voucher to Tally (#230)',
      safetyReport: passingSafetyReport('EXPENSE_BILL', true),
    },
    cha: {
      logId: 'log-cha-both',
      entryKind: 'EXPENSE_CHA_REIMB',
      status: 'FAILED',
      adopted: false,
      remoteId: 'IMPMGR-EXP-comp-1-EXP-CHA-1-CHA',
      tallyMasterId: '',
      tallyVoucherNumber: '',
      alteredCount: 0,
      message: 'CHA voucher date (2026-10-15) cannot be earlier than Expense Bill voucher date (2026-10-16)',
      safetyReport: passingSafetyReport('EXPENSE_CHA_REIMB', true),
    },
    allSucceeded: false,
    summary: 'Bill: PUSHED; CHA: FAILED',
  });
  vi.mocked(tallyService.verifyExpensePushStatus).mockResolvedValue({
    logId: 'log-1',
    remoteId: 'IMPMGR-EXP-comp-1-EXP-CHA-1-BILL',
    previousStatus: 'UNKNOWN',
    currentStatus: 'PUSHED',
    foundInTally: true,
    tallyMasterId: 'MID-901',
    tallyVoucherNumber: '901',
    message: 'Verified in Tally',
  });
  vi.mocked(tallyService.resetExpensePushLock).mockResolvedValue(undefined);
  vi.mocked(tallyService.markExpenseManualDone).mockResolvedValue({
    expenseInvoiceId: 'EXP-DIRECT-1',
    skipped: [],
    message: 'Marked EXPENSE_BILL done manually',
  });
  vi.mocked(tallyService.bulkMarkExpenseManualDone).mockResolvedValue({
    markedCount: 2,
    skippedCount: 0,
    results: [],
    errors: [],
    message: 'Marked 2 manual expense voucher(s) done (0 skipped, 0 error(s))',
  });
  vi.mocked(tallyService.undoExpenseManualDone).mockResolvedValue(undefined);
  vi.mocked(tallyService.scanTallyExpenseMatches).mockResolvedValue([]);
  vi.mocked(tallyService.isPushInProgress).mockResolvedValue(false);
}

function renderTallyExpenses(initialEntry = '/tally-expenses') {
  return render(
    <MemoryRouter initialEntries={[initialEntry]}>
      <Routes>
        <Route path="/tally-expenses" element={<TallyExpensesPage />} />
      </Routes>
    </MemoryRouter>,
  );
}

describe('TallyExpensesPage & TallyExpensePreviewDialog', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    setupDefaultMocks();
    if (typeof Element !== 'undefined' && !Element.prototype.scrollIntoView) {
      Element.prototype.scrollIntoView = vi.fn();
    }
    if (!URL.createObjectURL) {
      URL.createObjectURL = vi.fn(() => 'blob:mock-url');
    } else {
      vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:mock-url');
    }
    if (!URL.revokeObjectURL) {
      URL.revokeObjectURL = vi.fn();
    } else {
      vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {});
    }
  });

  it('registers Expense Vouchers desktop-only nav link in AppShell under Tally Prime', async () => {
    render(
      <MemoryRouter initialEntries={['/tally-expenses']}>
        <AppShell />
      </MemoryRouter>,
    );

    const desktopSidebar = screen.getByRole('complementary', { name: 'Sidebar' });
    expect(
      within(desktopSidebar).getByRole('link', { name: /Expense Vouchers/i }),
    ).toHaveAttribute('href', '/tally-expenses');

    fireEvent.click(screen.getByRole('button', { name: /Open navigation menu/i }));
    const mobileDialog = await screen.findByRole('dialog', { name: /Mobile navigation/i });
    expect(within(mobileDialog).queryByRole('link', { name: /Expense Vouchers/i })).not.toBeInTheDocument();
  });

  it('renders KPIs, CHA group badges, N/A for direct CHA status, Needs Mapping, Hide finished, Show legacy, and mode/status filters', async () => {
    renderTallyExpenses();

    expect(await screen.findByText('2026-27/TI00671')).toBeInTheDocument();

    // Verify all 5 KPI summary card counts (Hide finished ON, Show legacy OFF -> 4 active, 1 finished)
    const kpiRegion = screen.getByRole('region', { name: /Expense KPI summary/i });
    const getKpiCard = (label: string) =>
      within(kpiRegion).getByText(label).closest('.rounded-lg') as HTMLElement;

    expect(within(getKpiCard('Ready')).getByRole('heading')).toHaveTextContent('3');
    expect(within(getKpiCard('Ready')).getByText(/of 4 active queue invoices/i)).toBeInTheDocument();
    expect(within(getKpiCard('Needs Mapping')).getByRole('heading')).toHaveTextContent('1');
    expect(within(getKpiCard('Finished')).getByRole('heading')).toHaveTextContent('1');
    expect(within(getKpiCard('Attention Needed')).getByRole('heading')).toHaveTextContent('1');
    expect(within(getKpiCard('Drift Detected')).getByRole('heading')).toHaveTextContent('1');

    // Hide finished is ON by default -> EXP-FIN-5 is in Entry Finished Expenses, not active queue
    const hideFinishedSwitch = screen.getByRole('switch', { name: /Hide finished/i });
    expect(hideFinishedSwitch).toHaveAttribute('data-state', 'checked');
    const finishedHeading = screen.getByText('Entry Finished Expenses');
    const finishedCard = finishedHeading.closest('[class*="rounded"]')!.parentElement!;
    expect(within(finishedCard).getByText('FIN-INV-005')).toBeInTheDocument();

    // Show legacy is OFF by default -> LEGACY-INV-004 (no active log) is hidden,
    // while a legacy row with an active log (XML_EXPORTED) stays visible.
    const showLegacySwitch = screen.getByRole('switch', { name: /Show legacy/i });
    expect(showLegacySwitch).toHaveAttribute('data-state', 'unchecked');
    expect(screen.queryByText('LEGACY-INV-004')).not.toBeInTheDocument();

    // CHA grouping badges (1 of 2 and 2 of 2) & N/A for direct bill
    expect(screen.getByText('CHA 377A · 1 of 2')).toBeInTheDocument();
    expect(screen.getByText('CHA 377A · 2 of 2')).toBeInTheDocument();
    const directRow = screen.getByText('2026-27/TI00671').closest('tr')!;
    expect(within(directRow).getByText('N/A')).toBeInTheDocument();

    // Needs Mapping badge visible on EXP-MAP-3
    expect(screen.getAllByText('Needs Mapping').length).toBeGreaterThanOrEqual(1);

    // Toggle Show legacy ON -> reveals LEGACY-INV-004 and updates Ready KPI count (3 -> 4 of 5 active)
    fireEvent.click(showLegacySwitch);
    expect(await screen.findByText('LEGACY-INV-004')).toBeInTheDocument();
    expect(within(getKpiCard('Ready')).getByRole('heading')).toHaveTextContent('4');
    expect(within(getKpiCard('Ready')).getByText(/of 5 active queue invoices/i)).toBeInTheDocument();

    // Mode filter: CHA Reimbursement Only -> hides direct invoices
    const modeFilter = screen.getByRole('combobox', { name: /Filter by payment mode/i });
    fireEvent.keyDown(modeFilter, { key: 'Enter' });
    fireEvent.click(await screen.findByRole('option', { name: /CHA Reimbursement Only/i }));
    await waitFor(() => {
      expect(screen.queryByText('2026-27/TI00671')).not.toBeInTheDocument();
    });
    expect(screen.getByText('KINVLCL262715765')).toBeInTheDocument();

    // Mode filter: Direct Only -> shows direct invoices, hides CHA
    fireEvent.keyDown(modeFilter, { key: 'Enter' });
    fireEvent.click(await screen.findByRole('option', { name: /Direct Only/i }));
    await waitFor(() => {
      expect(screen.getByText('2026-27/TI00671')).toBeInTheDocument();
    });
    expect(screen.queryByText('KINVLCL262715765')).not.toBeInTheDocument();

    // Reset mode filter to All Modes and check Status filter Needs Mapping
    fireEvent.keyDown(modeFilter, { key: 'Enter' });
    fireEvent.click(await screen.findByRole('option', { name: /All Modes/i }));
    const statusFilter = screen.getByRole('combobox', { name: /Filter queue by status/i });
    fireEvent.keyDown(statusFilter, { key: 'Enter' });
    fireEvent.click(await screen.findByRole('option', { name: /Needs Mapping/i }));
    await waitFor(() => {
      expect(screen.getByText('UNMAP-003')).toBeInTheDocument();
      expect(screen.queryByText('2026-27/TI00671')).not.toBeInTheDocument();
    });

    // Turn Hide finished OFF -> hides Entry Finished Expenses section and returns FIN-INV-005 to main queue
    fireEvent.keyDown(statusFilter, { key: 'Enter' });
    fireEvent.click(await screen.findByRole('option', { name: /All Statuses/i }));
    fireEvent.click(hideFinishedSwitch);
    expect(screen.queryByText('Entry Finished Expenses')).not.toBeInTheDocument();
    expect(await screen.findByText('FIN-INV-005')).toBeInTheDocument();
  });

  it('runs Scan Tally & Match with visible queue IDs and confirms matched rows via bulkMarkExpenseManualDone', async () => {
    const matches: TallyExpenseScanMatch[] = [
      {
        expenseInvoiceId: 'EXP-DIRECT-1',
        entryKind: 'EXPENSE_BILL',
        invoiceNo: '2026-27/TI00671',
        invoiceDate: '2026-10-05',
        serviceProviderName: 'CU Global Logistics',
        vendorRefNo: '2026-27/TI00671/05.10.26',
        chaRefNo: '',
        partyLedgerName: 'CU Global Logistics',
        tallyMasterId: 'MID-630',
        tallyVoucherNumber: '630',
        tallyVoucherType: 'Expenses Journal',
        tallyVoucherDate: '2026-10-06',
        matchedBy: 'ALLOCATION_MATCH',
        expectedAmountInr: 34350,
        tallyAmountInr: 34350,
        message: 'Matched Expenses Journal #630',
      },
      {
        expenseInvoiceId: 'EXP-CHA-1',
        entryKind: 'EXPENSE_CHA_REIMB',
        invoiceNo: 'KINVLCL262715765',
        invoiceDate: '2026-10-09',
        serviceProviderName: 'Kailash CFS',
        vendorRefNo: 'KINVLCL262715765/09.10.26',
        chaRefNo: '377A/14.10.26',
        partyLedgerName: 'MANTHRA SHIPPING',
        tallyMasterId: 'MID-231',
        tallyVoucherNumber: '231',
        tallyVoucherType: 'Expenses Journal',
        tallyVoucherDate: '2026-10-16',
        matchedBy: 'REMOTEID',
        expectedAmountInr: 50808,
        tallyAmountInr: 50808,
        message: 'Matched Expenses Journal #231',
      },
    ];
    vi.mocked(tallyService.scanTallyExpenseMatches).mockResolvedValue(matches);

    renderTallyExpenses();
    expect(await screen.findByText('2026-27/TI00671')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Scan Tally & Match/i }));

    await waitFor(() => {
      expect(tallyService.scanTallyExpenseMatches).toHaveBeenCalledWith(
        expect.arrayContaining(['EXP-DIRECT-1', 'EXP-CHA-1', 'EXP-CHA-2', 'EXP-MAP-3']),
      );
    });

    const scanDialog = await screen.findByRole('dialog');
    expect(within(scanDialog).getByText('MID-630')).toBeInTheDocument();
    expect(within(scanDialog).getByText('630')).toBeInTheDocument();
    expect(within(scanDialog).getByText('MID-231')).toBeInTheDocument();
    expect(within(scanDialog).getByText('231')).toBeInTheDocument();

    fireEvent.click(within(scanDialog).getByRole('button', { name: /Confirm Selected as Manual Done/i }));

    await waitFor(() => {
      expect(tallyService.bulkMarkExpenseManualDone).toHaveBeenCalledWith([
        expect.objectContaining({
          expenseInvoiceId: 'EXP-DIRECT-1',
          entryKind: 'EXPENSE_BILL',
          tallyMasterId: 'MID-630',
          tallyVoucherNumber: '630',
        }),
        expect.objectContaining({
          expenseInvoiceId: 'EXP-CHA-1',
          entryKind: 'EXPENSE_CHA_REIMB',
          tallyMasterId: 'MID-231',
          tallyVoucherNumber: '231',
        }),
      ]);
    });
  });

  it('surfaces res.errors[0] in warning toast when bulkMarkExpenseManualDone returns partial errors', async () => {
    const matches: TallyExpenseScanMatch[] = [
      {
        expenseInvoiceId: 'EXP-DIRECT-1',
        entryKind: 'EXPENSE_BILL',
        invoiceNo: '2026-27/TI00671',
        invoiceDate: '2026-10-05',
        serviceProviderName: 'CU Global Logistics',
        vendorRefNo: '2026-27/TI00671/05.10.26',
        chaRefNo: '',
        partyLedgerName: 'CU Global Logistics',
        tallyMasterId: 'MID-630',
        tallyVoucherNumber: '630',
        tallyVoucherType: 'Expenses Journal',
        tallyVoucherDate: '2026-10-06',
        matchedBy: 'ALLOCATION_MATCH',
        expectedAmountInr: 34350,
        tallyAmountInr: 34350,
        message: 'Matched Expenses Journal #630',
      },
    ];
    vi.mocked(tallyService.scanTallyExpenseMatches).mockResolvedValue(matches);
    vi.mocked(tallyService.bulkMarkExpenseManualDone).mockResolvedValue({
      markedCount: 0,
      skippedCount: 0,
      results: [],
      errors: ['EXP-DIRECT-1 (EXPENSE_BILL): active push lock exists'],
      message: 'Marked 0 manual expense voucher(s) done (0 skipped, 1 error(s))',
    });

    renderTallyExpenses();
    expect(await screen.findByText('2026-27/TI00671')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Scan Tally & Match/i }));
    const scanDialog = await screen.findByRole('dialog');
    fireEvent.click(
      within(scanDialog).getByRole('button', { name: /Confirm Selected as Manual Done/i }),
    );

    await waitFor(() => {
      expect(toast.warning).toHaveBeenCalledWith(
        'Marked 0 manual expense voucher(s) done (0 skipped, 1 error(s)): EXP-DIRECT-1 (EXPENSE_BILL): active push lock exists',
      );
    });
  });

  it('supports quick Mark Done (Bill / CHA / Both) and Undo Manual with required reason from Entry Finished Expenses', async () => {
    renderTallyExpenses();
    expect(await screen.findByText('KINVLCL262715765')).toBeInTheDocument();

    // Direct row popover offers Bill Done only
    const directRow = screen.getByText('2026-27/TI00671').closest('tr')!;
    fireEvent.click(within(directRow).getByRole('button', { name: /Mark Done/i }));
    expect(await screen.findByRole('button', { name: /Bill Done/i })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /CHA Done/i })).not.toBeInTheDocument();
    fireEvent.click(within(directRow).getByRole('button', { name: /Mark Done/i }));

    // CHA row popover offers Bill Done, CHA Done, Both Done
    const chaRow = screen.getByText('KINVLCL262715765').closest('tr')!;
    fireEvent.click(within(chaRow).getByRole('button', { name: /Mark Done/i }));
    fireEvent.click(await screen.findByRole('button', { name: /Both Done/i }));

    const markDialog = await screen.findByRole('dialog');
    fireEvent.change(within(markDialog).getByLabelText(/Voucher No\./i), {
      target: { value: '230/231' },
    });
    fireEvent.change(within(markDialog).getByLabelText(/Voucher Date/i), {
      target: { value: '2026-10-16' },
    });
    fireEvent.change(within(markDialog).getByLabelText(/Note/i), {
      target: { value: 'Booked manually' },
    });
    fireEvent.click(within(markDialog).getByRole('button', { name: /Confirm Mark Done/i }));

    await waitFor(() => {
      expect(tallyService.markExpenseManualDone).toHaveBeenCalledWith({
        expenseInvoiceId: 'EXP-CHA-1',
        entryKind: 'BOTH',
        tallyVoucherNumber: '230/231',
        voucherDate: '2026-10-16',
        note: 'Booked manually',
      });
    });

    // Undo Manual on FIN-INV-005 in Entry Finished Expenses
    const finishedRow = screen.getByText('FIN-INV-005').closest('tr')!;
    fireEvent.click(within(finishedRow).getByRole('button', { name: /Undo Manual/i }));

    const undoDialog = await screen.findByRole('dialog');
    const confirmUndoBtn = within(undoDialog).getByRole('button', { name: /Confirm Undo/i });
    expect(confirmUndoBtn).toBeDisabled();

    fireEvent.change(within(undoDialog).getByLabelText(/Undo Reason/i), {
      target: { value: 'Wrong ledger selected' },
    });
    fireEvent.click(confirmUndoBtn);

    await waitFor(() => {
      expect(tallyService.undoExpenseManualDone).toHaveBeenCalledWith(
        'log-fin-5',
        'Wrong ledger selected',
      );
    });
  });

  it('renders multi-bill-allocation sub-rows, editable RefType overrides, linked Bill+CHA date/narration toggle, and Export Both XMLs in Preview Dialog', async () => {
    renderTallyExpenses('/tally-expenses?expenseInvoiceId=EXP-CHA-1');

    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByRole('tab', { name: /1\. Expense Bill/i })).toBeInTheDocument();
    expect(within(dialog).getByRole('tab', { name: /2\. CHA Reimbursement/i })).toBeInTheDocument();

    // Multi-bill allocation sub-rows on Kailash CFS party line (Gross 51,684 Cr + /TDS 876 Dr)
    const table = within(dialog).getByRole('table');
    expect(within(table).getAllByText('KINVLCL262715765/09.10.26').length).toBeGreaterThanOrEqual(3);
    expect(within(table).getByText('KINVLCL262715765/09.10.26/TDS')).toBeInTheDocument();
    expect(within(table).getAllByText('↳ Bill Allocation').length).toBeGreaterThanOrEqual(2);
    expect(within(table).getAllByText('51,684').length).toBeGreaterThanOrEqual(3);
    expect(within(table).getAllByText('876').length).toBeGreaterThanOrEqual(2);
    expect(within(dialog).getByText(/No pending Dr advance/i)).toBeInTheDocument();

    // Override Party allocation RefType from New Ref -> Agst Ref
    const allocSelect = within(table).getByRole('combobox', {
      name: /Ref Type for Kailash CFS KINVLCL262715765\/09\.10\.26$/i,
    });
    fireEvent.keyDown(allocSelect, { key: 'Enter' });
    fireEvent.click(await screen.findByRole('option', { name: 'Agst Ref' }));

    // Linked Bill + CHA date & narration toggle is ON by default
    const linkToggle = within(dialog).getByRole('switch', {
      name: /Link Bill \+ CHA date & narration/i,
    });
    expect(linkToggle).toHaveAttribute('data-state', 'checked');

    // Edit Bill Voucher Date & Narration while linked -> syncs CHA tab
    fireEvent.change(within(dialog).getByLabelText(/Voucher Date/i), {
      target: { value: '2026-10-18' },
    });
    fireEvent.change(within(dialog).getByLabelText(/^Narration$/i), {
      target: { value: 'Linked narration text' },
    });

    const chaTab = within(dialog).getByRole('tab', { name: /2\. CHA Reimbursement/i });
    fireEvent.mouseDown(chaTab, { button: 0 });
    fireEvent.click(chaTab);

    expect((await within(dialog).findByLabelText(/Voucher Date/i) as HTMLInputElement).value).toBe(
      '2026-10-18',
    );
    expect((within(dialog).getByLabelText(/^Narration$/i) as HTMLTextAreaElement).value).toBe(
      'Linked narration text',
    );
    expect(within(dialog).getByText(/377A\/14\.10\.26 already exists in Tally/i)).toBeInTheDocument();

    // Unlink toggle -> edit CHA date without changing Bill date
    fireEvent.click(linkToggle);
    expect(linkToggle).toHaveAttribute('data-state', 'unchecked');
    fireEvent.change(within(dialog).getByLabelText(/Voucher Date/i), {
      target: { value: '2026-10-20' },
    });

    const billTab = within(dialog).getByRole('tab', { name: /1\. Expense Bill/i });
    fireEvent.mouseDown(billTab, { button: 0 });
    fireEvent.click(billTab);
    expect((await within(dialog).findByLabelText(/Voucher Date/i) as HTMLInputElement).value).toBe(
      '2026-10-18',
    );

    // Export Both XMLs executes sequential Phase 1a exports for Bill then CHA
    fireEvent.click(within(dialog).getByRole('button', { name: /Export Both XMLs/i }));

    await waitFor(() => {
      expect(tallyService.exportExpenseVoucherXml).toHaveBeenCalledTimes(2);
    });
    expect(tallyService.exportExpenseVoucherXml).toHaveBeenNthCalledWith(
      1,
      expect.objectContaining({
        expenseInvoiceId: 'EXP-CHA-1',
        entryKind: 'EXPENSE_BILL',
        voucherDate: '2026-10-18',
        narration: 'Linked narration text',
        billAllocationOverrides: [
          {
            ledger: 'Kailash CFS',
            refNo: 'KINVLCL262715765/09.10.26',
            refType: 'Agst Ref',
          },
        ],
      }),
    );
    expect(tallyService.exportExpenseVoucherXml).toHaveBeenNthCalledWith(
      2,
      expect.objectContaining({
        expenseInvoiceId: 'EXP-CHA-1',
        entryKind: 'EXPENSE_CHA_REIMB',
        voucherDate: '2026-10-20',
        billVoucherDate: '2026-10-18',
        narration: 'Linked narration text',
      }),
    );
  });

  it('supports Push Both and prominently offers Retry CHA only when Bill is PUSHED and CHA is FAILED', async () => {
    vi.mocked(tallyService.getSettings).mockResolvedValue({
      ...baseSettings,
      livePushEnabled: true,
    });

    vi.mocked(tallyService.previewExpenseVouchers)
      .mockResolvedValueOnce(makeExpensePreviewsFixture())
      .mockResolvedValue(
        makeExpensePreviewsFixture({
          logs: [
            {
              id: 'log-bill-pushed-1',
              expenseInvoiceId: 'EXP-CHA-1',
              shipmentId: 'SHP-102',
              clearingAgentId: 'sp-manthra',
              entryKind: 'EXPENSE_BILL',
              voucherType: 'Expenses Journal',
              voucherDate: '2026-10-16',
              totalAmountInr: 51684,
              primaryRefNo: 'DEVP/INZI260730-01/30.07.26',
              vendorRefNo: 'KINVLCL262715765/09.10.26',
              chaRefNo: '',
              chaRefTypeUsed: '',
              partyLedgerName: 'Kailash CFS',
              narration: 'Warehouse Charges',
              remoteId: 'IMPMGR-EXP-comp-1-EXP-CHA-1-BILL',
              status: 'PUSHED',
              tallyMasterId: 'MID-230',
              tallyVoucherNumber: '230',
              tallyCompanyGuid: 'guid-ici-1',
              alteredCount: 0,
              sourceHash: 'hash-exp-bill-1',
              sourceSnapshotJson: '{}',
              requestXml: '',
              responseXml: '',
              errorMessage: '',
              pushedBy: 'admin',
              pushedAt: '2026-12-18T11:00:00Z',
              resetReason: '',
              resetBy: '',
              resetAt: '',
            },
            {
              id: 'log-cha-failed-1',
              expenseInvoiceId: 'EXP-CHA-1',
              shipmentId: 'SHP-102',
              clearingAgentId: 'sp-manthra',
              entryKind: 'EXPENSE_CHA_REIMB',
              voucherType: 'Expenses Journal',
              voucherDate: '2026-10-15',
              totalAmountInr: 50808,
              primaryRefNo: 'KINVLCL262715765/09.10.26/TDS',
              vendorRefNo: 'KINVLCL262715765/09.10.26',
              chaRefNo: '377A/14.10.26',
              chaRefTypeUsed: 'Agst Ref',
              partyLedgerName: 'MANTHRA SHIPPING',
              narration: 'Warehouse Charges',
              remoteId: 'IMPMGR-EXP-comp-1-EXP-CHA-1-CHA',
              status: 'FAILED',
              tallyMasterId: '',
              tallyVoucherNumber: '',
              tallyCompanyGuid: 'guid-ici-1',
              alteredCount: 0,
              sourceHash: 'hash-exp-bill-1',
              sourceSnapshotJson: '{}',
              requestXml: '',
              responseXml: '',
              errorMessage:
                'CHA voucher date (2026-10-15) cannot be earlier than Expense Bill voucher date (2026-10-16)',
              pushedBy: 'admin',
              pushedAt: '2026-12-18T11:00:01Z',
              resetReason: '',
              resetBy: '',
              resetAt: '',
            },
          ],
        }),
      );

    renderTallyExpenses('/tally-expenses?expenseInvoiceId=EXP-CHA-1');
    const dialog = await screen.findByRole('dialog');

    fireEvent.click(within(dialog).getByRole('button', { name: /Push Both \(Bill \+ CHA\)/i }));

    await waitFor(() => {
      expect(tallyService.pushBothExpenseVouchers).toHaveBeenCalledWith(
        expect.objectContaining({ expenseInvoiceId: 'EXP-CHA-1', entryKind: 'EXPENSE_BILL' }),
        expect.objectContaining({ expenseInvoiceId: 'EXP-CHA-1', entryKind: 'EXPENSE_CHA_REIMB' }),
      );
    });

    const retryChaBtn = await within(dialog).findByRole('button', { name: /Retry CHA only/i });
    expect(retryChaBtn).not.toBeDisabled();
    fireEvent.click(retryChaBtn);

    await waitFor(() => {
      expect(tallyService.pushExpenseVoucher).toHaveBeenCalledWith(
        expect.objectContaining({
          expenseInvoiceId: 'EXP-CHA-1',
          entryKind: 'EXPENSE_CHA_REIMB',
          billVoucherDate: '2026-10-16',
        }),
      );
    });
  });

  it('switches to CHA tab and offers Retry CHA only when PushBothExpenseVouchers returns Bill=PUSHED and CHA=BLOCKED without a CHA log row', async () => {
    vi.mocked(tallyService.getSettings).mockResolvedValue({
      ...baseSettings,
      livePushEnabled: true,
    });
    vi.mocked(tallyService.pushBothExpenseVouchers).mockResolvedValue({
      bill: {
        logId: 'log-bill-both-blocked',
        entryKind: 'EXPENSE_BILL',
        status: 'PUSHED',
        adopted: false,
        remoteId: 'IMPMGR-EXP-comp-1-EXP-CHA-1-BILL',
        tallyMasterId: 'MID-230',
        tallyVoucherNumber: '230',
        alteredCount: 0,
        message: 'Pushed EXPENSE_BILL voucher to Tally (#230)',
        safetyReport: passingSafetyReport('EXPENSE_BILL', true),
      },
      cha: {
        logId: '',
        entryKind: 'EXPENSE_CHA_REIMB',
        status: 'BLOCKED',
        adopted: false,
        remoteId: '',
        tallyMasterId: '',
        tallyVoucherNumber: '',
        alteredCount: 0,
        message:
          'CHA voucher date (2026-10-15) cannot be earlier than Expense Bill voucher date (2026-10-16)',
        safetyReport: {
          ...passingSafetyReport('EXPENSE_CHA_REIMB', true),
          canPush: false,
          blockingReasons: [
            'CHA voucher date (2026-10-15) cannot be earlier than Expense Bill voucher date (2026-10-16)',
          ],
        },
      },
      allSucceeded: false,
      summary: 'Bill: PUSHED; CHA: BLOCKED',
    });

    // Backend writes no CHA log row when CHA is BLOCKED; reload returns only the PUSHED Bill log.
    vi.mocked(tallyService.previewExpenseVouchers)
      .mockResolvedValueOnce(makeExpensePreviewsFixture())
      .mockResolvedValue(
        makeExpensePreviewsFixture({
          logs: [
            {
              id: 'log-bill-both-blocked',
              expenseInvoiceId: 'EXP-CHA-1',
              shipmentId: 'SHP-102',
              clearingAgentId: 'sp-manthra',
              entryKind: 'EXPENSE_BILL',
              voucherType: 'Expenses Journal',
              voucherDate: '2026-10-16',
              totalAmountInr: 51684,
              primaryRefNo: 'DEVP/INZI260730-01/30.07.26',
              vendorRefNo: 'KINVLCL262715765/09.10.26',
              chaRefNo: '',
              chaRefTypeUsed: '',
              partyLedgerName: 'Kailash CFS',
              narration: 'Warehouse Charges',
              remoteId: 'IMPMGR-EXP-comp-1-EXP-CHA-1-BILL',
              status: 'PUSHED',
              tallyMasterId: 'MID-230',
              tallyVoucherNumber: '230',
              tallyCompanyGuid: 'guid-ici-1',
              alteredCount: 0,
              sourceHash: 'hash-exp-bill-1',
              sourceSnapshotJson: '{}',
              requestXml: '',
              responseXml: '',
              errorMessage: '',
              pushedBy: 'admin',
              pushedAt: '2026-12-18T11:00:00Z',
              resetReason: '',
              resetBy: '',
              resetAt: '',
            },
          ],
        }),
      );

    renderTallyExpenses('/tally-expenses?expenseInvoiceId=EXP-CHA-1');
    const dialog = await screen.findByRole('dialog');

    fireEvent.click(within(dialog).getByRole('button', { name: /Push Both \(Bill \+ CHA\)/i }));

    const retryChaBtn = await within(dialog).findByRole('button', { name: /Retry CHA only/i });
    expect(retryChaBtn).not.toBeDisabled();
    expect(
      within(dialog).getByRole('tab', { name: /2\. CHA Reimbursement/i }),
    ).toHaveAttribute('aria-selected', 'true');

    fireEvent.click(retryChaBtn);

    await waitFor(() => {
      expect(tallyService.pushExpenseVoucher).toHaveBeenCalledWith(
        expect.objectContaining({
          expenseInvoiceId: 'EXP-CHA-1',
          entryKind: 'EXPENSE_CHA_REIMB',
          billVoucherDate: '2026-10-16',
        }),
      );
    });
  });

  it('shows single tab for direct invoices and disables all mutations without tally.push permission while allowing Scan Tally & Match', async () => {
    setupDefaultMocks(['data.read']);
    vi.mocked(tallyService.previewExpenseVouchers).mockResolvedValue(
      makeExpensePreviewsFixture({
        expenseInvoiceId: 'EXP-DIRECT-1',
        isPaidByClearingAgent: false,
        cha: null,
        chaRefAutoReason: '',
      }),
    );

    renderTallyExpenses('/tally-expenses?expenseInvoiceId=EXP-DIRECT-1');

    expect(await screen.findByText(/Read-only Tally queue access/i)).toBeInTheDocument();

    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByRole('tab', { name: /Expense Bill/i })).toBeInTheDocument();
    expect(within(dialog).queryByRole('tab', { name: /CHA Reimbursement/i })).not.toBeInTheDocument();

    expect(within(dialog).getByRole('button', { name: /Export XML/i })).toBeDisabled();
    expect(within(dialog).getByRole('button', { name: /Push to Tally Prime/i })).toBeDisabled();
    expect(within(dialog).getByRole('button', { name: /Mark as Done Manually/i })).toBeDisabled();
    expect(within(dialog).queryByRole('button', { name: /Export Both XMLs/i })).not.toBeInTheDocument();

    // Close dialog and verify Scan Tally & Match works with data.read while Bulk Confirm requires tally.push
    fireEvent.click(within(dialog).getAllByRole('button', { name: /^Close$/i })[0]!);
    vi.mocked(tallyService.scanTallyExpenseMatches).mockResolvedValue([
      {
        expenseInvoiceId: 'EXP-DIRECT-1',
        entryKind: 'EXPENSE_BILL',
        invoiceNo: '2026-27/TI00671',
        invoiceDate: '2026-10-05',
        serviceProviderName: 'CU Global Logistics',
        vendorRefNo: '2026-27/TI00671/05.10.26',
        partyLedgerName: 'CU Global Logistics',
        tallyMasterId: 'MID-630',
        tallyVoucherNumber: '630',
        tallyVoucherType: 'Expenses Journal',
        tallyVoucherDate: '2026-10-06',
        matchedBy: 'ALLOCATION_MATCH',
        expectedAmountInr: 34350,
        tallyAmountInr: 34350,
        message: 'Matched',
      },
    ]);

    fireEvent.click(screen.getByRole('button', { name: /Scan Tally & Match/i }));
    const scanDialog = await screen.findByRole('dialog');
    expect(
      within(scanDialog).getByRole('button', { name: /Confirm Selected as Manual Done/i }),
    ).toBeDisabled();
  });

  it('paginates Expense Voucher Queue, resets page on filter/toggle changes, and opens Drift Diff modal', async () => {
    const baseRow = queueFixtures[0]!;
    const manyRows: TallyExpenseQueueRow[] = Array.from({ length: 15 }, (_, i) => {
      const idx = String(i + 1).padStart(2, '0');
      return {
        ...baseRow,
        expenseInvoiceId: `EXP-PAGE-${idx}`,
        invoiceNo: `INV-EXP-${idx}`,
        isLegacy: i >= 12,
        billStatus: i === 14 ? 'XML_EXPORTED' : '',
        changedAfterPush: i === 0,
        driftDiffs:
          i === 0
            ? [
                {
                  entryKind: 'EXPENSE_BILL',
                  field: 'baseAmountPaise',
                  pushedValue: '2900000',
                  currentValue: '2911000',
                },
              ]
            : [],
      };
    });
    vi.mocked(tallyService.listEligibleExpenseInvoices).mockResolvedValue(manyRows);

    renderTallyExpenses();
    expect(await screen.findByText('INV-EXP-01')).toBeInTheDocument();
    // 12 non-legacy rows + 1 legacy row with active XML_EXPORTED log (INV-EXP-15) = 13
    expect(screen.getByText(/Showing 1–10 of 13 expenses \(Page 1 of 2\)/i)).toBeInTheDocument();

    // Open Drift Diff dialog
    fireEvent.click(screen.getByRole('button', { name: /Changed after push/i }));
    const driftDialog = await screen.findByRole('dialog');
    expect(within(driftDialog).getByText('2900000')).toBeInTheDocument();
    expect(within(driftDialog).getByText('2911000')).toBeInTheDocument();
    fireEvent.click(within(driftDialog).getAllByRole('button', { name: /^Close$/i })[0]!);

    // Move to Page 2, verify INV-EXP-15 (legacy with active log) is visible, then toggle Show legacy ON -> resets back to Page 1
    fireEvent.click(screen.getByRole('button', { name: /^Next$/i }));
    expect(await screen.findByText(/Page 2 of 2/i)).toBeInTheDocument();
    expect(screen.getByText('INV-EXP-11')).toBeInTheDocument();
    expect(screen.getByText('INV-EXP-15')).toBeInTheDocument();
    expect(screen.queryByText('INV-EXP-13')).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('switch', { name: /Show legacy/i }));
    expect(await screen.findByText(/Showing 1–10 of 15 expenses \(Page 1 of 2\)/i)).toBeInTheDocument();

    // Move to Page 2 again, then search -> resets to Page 1
    fireEvent.click(screen.getByRole('button', { name: /^Next$/i }));
    expect(await screen.findByText(/Page 2 of 2/i)).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText(/Search expense vouchers/i), {
      target: { value: 'INV-EXP-03' },
    });
    expect(await screen.findByText(/Showing 1–1 of 1 expenses \(Page 1 of 1\)/i)).toBeInTheDocument();
  });

  it('handles company switch wait banner, Manual numbering input, 5-check safety panel, and dual-MANUAL_DONE Undo selector', async () => {
    vi.mocked(useCompany).mockReturnValue({
      loading: false,
      isSwitching: true,
      currentCompany: { id: 'comp-1', name: 'INZI Controls', shortCode: 'ICI' } as never,
      companies: [],
      switchCompany: vi.fn(),
      createCompany: vi.fn(),
      updateCompany: vi.fn(),
      deleteCompany: vi.fn(),
      refreshCompanies: vi.fn(),
    });
    vi.mocked(tallyService.isPushInProgress).mockResolvedValue(true);

    const dualFinishedRow: TallyExpenseQueueRow = {
      ...queueFixtures[1]!,
      expenseInvoiceId: 'EXP-DUAL-DONE',
      invoiceNo: 'DUAL-MAN-01',
      billStatus: 'MANUAL_DONE',
      billVoucherNumber: 'MAN-B1',
      billLogId: 'log-dual-b1',
      chaStatus: 'MANUAL_DONE',
      chaVoucherNumber: 'MAN-C1',
      chaLogId: 'log-dual-c1',
    };
    vi.mocked(tallyService.listEligibleExpenseInvoices).mockResolvedValue([dualFinishedRow]);

    const manualPrev = makeExpensePreviewsFixture();
    manualPrev.bill!.numberingMethod = 'Manual';
    vi.mocked(tallyService.previewExpenseVouchers).mockResolvedValue(manualPrev);

    renderTallyExpenses();
    expect(await screen.findByText(/Waiting for Tally push to finish/i)).toBeInTheDocument();

    // Dual MANUAL_DONE row in Entry Finished Expenses allows selecting Bill vs CHA to undo
    const finishedRow = (await screen.findByText('DUAL-MAN-01')).closest('tr')!;
    fireEvent.click(within(finishedRow).getByRole('button', { name: /Undo Manual/i }));

    const undoDialog = await screen.findByRole('dialog');
    fireEvent.click(within(undoDialog).getByRole('button', { name: /CHA Reimbursement \(#MAN-C1\)/i }));
    fireEvent.change(within(undoDialog).getByLabelText(/Undo Reason/i), {
      target: { value: 'Re-push CHA' },
    });
    fireEvent.click(within(undoDialog).getByRole('button', { name: /Confirm Undo/i }));

    await waitFor(() => {
      expect(tallyService.undoExpenseManualDone).toHaveBeenCalledWith('log-dual-c1', 'Re-push CHA');
    });

    // Open Preview and verify Manual numbering warning + 5-check safety panel
    fireEvent.click(within(finishedRow).getByRole('button', { name: /Preview/i }));
    const previewDialog = await screen.findByRole('dialog');
    expect(
      await within(previewDialog).findByText(/Manual Voucher Number Required/i),
    ).toBeInTheDocument();

    fireEvent.change(within(previewDialog).getByLabelText(/Voucher Number/i), {
      target: { value: 'EXP/26-27/99' },
    });
    fireEvent.click(within(previewDialog).getByRole('button', { name: /Run Safety Check/i }));

    await waitFor(() => {
      expect(tallyService.runExpenseSafetyCheck).toHaveBeenCalledWith(
        expect.objectContaining({
          entryKind: 'EXPENSE_BILL',
          voucherNumber: 'EXP/26-27/99',
        }),
      );
    });
    expect(await within(previewDialog).findByText('Live Tally Duplicate Check')).toBeInTheDocument();
  });

  it('surfaces INCIDENT alert banner, Verify in Tally, and Reset Push Lock inside TallyExpensePreviewDialog', async () => {
    vi.mocked(tallyService.previewExpenseVouchers).mockResolvedValue(
      makeExpensePreviewsFixture({
        expenseInvoiceId: 'EXP-INCIDENT-1',
        isPaidByClearingAgent: false,
        cha: null,
        logs: [
          {
            id: 'log-exp-inc-1',
            expenseInvoiceId: 'EXP-INCIDENT-1',
            shipmentId: 'SHP-101',
            clearingAgentId: '',
            entryKind: 'EXPENSE_BILL',
            voucherType: 'Expenses Journal',
            voucherDate: '2026-10-16',
            totalAmountInr: 51684,
            primaryRefNo: 'DEVP/INZI260730-01/30.07.26',
            vendorRefNo: 'KINVLCL262715765/09.10.26',
            chaRefNo: '',
            chaRefTypeUsed: '',
            partyLedgerName: 'Kailash CFS',
            narration: 'Warehouse Charges',
            remoteId: 'IMPMGR-EXP-comp-1-EXP-INCIDENT-1-BILL',
            status: 'INCIDENT',
            tallyMasterId: 'MID-888',
            tallyVoucherNumber: '888',
            tallyCompanyGuid: 'guid-ici-1',
            alteredCount: 1,
            sourceHash: 'hash-exp-bill-1',
            sourceSnapshotJson: '{}',
            requestXml: '<ENVELOPE />',
            responseXml: '<RESPONSE><ALTERED>1</ALTERED></RESPONSE>',
            errorMessage: 'CRITICAL: Tally reported ALTERED=1',
            pushedBy: 'admin',
            pushedAt: '2026-12-18T09:00:00Z',
            resetReason: '',
            resetBy: '',
            resetAt: '',
          },
        ],
      }),
    );

    renderTallyExpenses('/tally-expenses?expenseInvoiceId=EXP-INCIDENT-1');
    const dialog = await screen.findByRole('dialog');

    expect(await within(dialog).findByText(/CRITICAL INCIDENT/i)).toBeInTheDocument();
    expect(within(dialog).getAllByText(/ALTERED=1/i).length).toBeGreaterThanOrEqual(1);

    fireEvent.click(within(dialog).getAllByRole('button', { name: /Verify in Tally/i })[0]!);
    await waitFor(() => {
      expect(tallyService.verifyExpensePushStatus).toHaveBeenCalledWith('log-exp-inc-1');
    });

    fireEvent.click(within(dialog).getAllByRole('button', { name: /Reset Push Lock/i })[0]!);
    fireEvent.change(await within(dialog).findByLabelText(/Reset Reason/i), {
      target: { value: 'Deleted altered voucher in Tally' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: /Confirm Reset/i }));

    await waitFor(() => {
      expect(tallyService.resetExpensePushLock).toHaveBeenCalledWith(
        'log-exp-inc-1',
        'Deleted altered voucher in Tally',
      );
    });
  });
});
