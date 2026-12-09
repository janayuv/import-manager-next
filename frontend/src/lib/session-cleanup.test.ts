import * as React from 'react';
import { act, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { toast } from 'sonner';
import {
  clearClientSessionCaches,
  EXPENSE_DRAFT_STORAGE_BASE,
  getUserScopedStorageKey,
  INVOICE_WIZARD_DRAFT_STORAGE_BASE,
  registerSessionCleanupCallback,
} from '@/lib/session-cleanup';
import { AuthProvider, useAuth } from '@/contexts/AuthContext';
import { CompanyProvider, useCompany } from '@/contexts/CompanyContext';
import { ThemeProvider, useOptionalTheme } from '@/contexts/ThemeContext';
import { UnsavedChangesProvider, useOptionalUnsavedChanges } from '@/contexts/UnsavedChangesContext';
import { InvoiceWizardPage } from '@/pages/InvoiceWizardPage';
import { companyService } from '@/services/company-service';
import { settingsService, type AppSettingsProfile } from '@/services/dashboard-settings-service';
import { securityService } from '@/services/security-service';

vi.mock('sonner', () => ({
  toast: {
    dismiss: vi.fn(),
    success: vi.fn(),
    error: vi.fn(),
    info: vi.fn(),
    loading: vi.fn(),
  },
}));

vi.mock('@/services/security-service', () => ({
  securityService: {
    getAuthSetupStatus: vi.fn(),
    getMySession: vi.fn(),
    authenticate: vi.fn(),
    completeAdminSetup: vi.fn(),
    logout: vi.fn(),
  },
}));

vi.mock('@/services/dashboard-settings-service', () => ({
  applyThemeProfile: vi.fn(),
  settingsService: {
    getProfile: vi.fn(),
    saveProfile: vi.fn(),
    resetModuleDefaults: vi.fn(),
  },
}));

vi.mock('@/services/company-service', () => ({
  companyService: {
    listCompanies: vi.fn(),
    getActiveCompany: vi.fn(),
    switchCompany: vi.fn(),
    createCompany: vi.fn(),
    updateCompany: vi.fn(),
    deleteCompany: vi.fn(),
  },
}));

vi.mock('@/services/master-service', () => ({
  itemService: {
    list: vi.fn().mockResolvedValue({ items: [], totalCount: 0, page: 1, pageSize: 500 }),
  },
}));

vi.mock('@/services/shipment-invoice-service', () => ({
  invoiceService: {
    listActiveShipments: vi.fn().mockResolvedValue([]),
    list: vi.fn().mockResolvedValue([]),
    getDetail: vi.fn(),
  },
  invoiceWizardService: {
    save: vi.fn(),
  },
  shipmentService: {
    getById: vi.fn(),
    getDetail: vi.fn().mockResolvedValue({ containers: [] }),
  },
}));

function makeSession(userId: string) {
  return {
    sessionId: `sess-${userId}`,
    userId,
    username: userId,
    role: 'administrator',
    permissions: ['data.read', 'data.write'],
    rememberMe: false,
    createdAt: '2026-12-09T00:00:00Z',
    lastActive: '2026-12-09T00:00:00Z',
    expiresAt: '2026-12-09T12:00:00Z',
  };
}

const sampleProfile: AppSettingsProfile = {
  schemaVersion: 1,
  theme: 'steel',
  mode: 'dark',
  lineTotalDecimals: 2,
  invoiceTotalDecimals: 2,
  numberFormat: 'en-IN',
  dateFormat: 'DD/MM/YYYY',
  textFormat: 'preserve',
  modules: {},
  updatedAt: '2026-12-09T00:00:00Z',
};

describe('session-cleanup', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    window.localStorage.clear();
  });

  describe('getUserScopedStorageKey', () => {
    it('scopes base key by userId and returns null when unauthenticated', () => {
      expect(getUserScopedStorageKey(INVOICE_WIZARD_DRAFT_STORAGE_BASE, 'alice')).toBe(
        'im_next_invoice_wizard_drafts_v1:alice',
      );
      expect(getUserScopedStorageKey(INVOICE_WIZARD_DRAFT_STORAGE_BASE, 'bob')).toBe(
        'im_next_invoice_wizard_drafts_v1:bob',
      );
      expect(getUserScopedStorageKey(EXPENSE_DRAFT_STORAGE_BASE, 'alice')).toBe(
        'im_next_expense_invoice_draft_v1:alice',
      );
      expect(getUserScopedStorageKey(INVOICE_WIZARD_DRAFT_STORAGE_BASE, null)).toBeNull();
      expect(getUserScopedStorageKey(INVOICE_WIZARD_DRAFT_STORAGE_BASE, undefined)).toBeNull();
      expect(getUserScopedStorageKey(INVOICE_WIZARD_DRAFT_STORAGE_BASE, '')).toBeNull();
      expect(getUserScopedStorageKey(INVOICE_WIZARD_DRAFT_STORAGE_BASE, '   ')).toBeNull();
    });
  });

  describe('clearClientSessionCaches', () => {
    it('removes im_settings_profile, runs registered callbacks, dismisses toasts, and preserves im_theme_profile and user-scoped drafts', () => {
      const themePref = JSON.stringify({ theme: 'steel', mode: 'dark' });
      const expenseDraftAlice = JSON.stringify({ invoiceNo: 'EXP-1', draftLines: [{ amountInr: '100' }] });
      const wizardDraftAlice = JSON.stringify([{ id: 'draft-1', shipmentId: 'SHP-1', savedAt: Date.now(), lines: [] }]);
      const wizardDraftBob = JSON.stringify([{ id: 'draft-2', shipmentId: 'SHP-2', savedAt: Date.now(), lines: [] }]);

      window.localStorage.setItem('im_settings_profile', JSON.stringify(sampleProfile));
      window.localStorage.setItem('im_theme_profile', themePref);
      window.localStorage.setItem(`${EXPENSE_DRAFT_STORAGE_BASE}:alice`, expenseDraftAlice);
      window.localStorage.setItem(`${INVOICE_WIZARD_DRAFT_STORAGE_BASE}:alice`, wizardDraftAlice);
      window.localStorage.setItem(`${INVOICE_WIZARD_DRAFT_STORAGE_BASE}:bob`, wizardDraftBob);

      const cbActive = vi.fn();
      const cbUnsubscribed = vi.fn();
      const unsub1 = registerSessionCleanupCallback(cbActive);
      const unsub2 = registerSessionCleanupCallback(cbUnsubscribed);
      unsub2();

      clearClientSessionCaches();

      expect(window.localStorage.getItem('im_settings_profile')).toBeNull();
      expect(window.localStorage.getItem('im_theme_profile')).toBe(themePref);
      expect(window.localStorage.getItem(`${EXPENSE_DRAFT_STORAGE_BASE}:alice`)).toBe(expenseDraftAlice);
      expect(window.localStorage.getItem(`${INVOICE_WIZARD_DRAFT_STORAGE_BASE}:alice`)).toBe(wizardDraftAlice);
      expect(window.localStorage.getItem(`${INVOICE_WIZARD_DRAFT_STORAGE_BASE}:bob`)).toBe(wizardDraftBob);
      expect(cbActive).toHaveBeenCalledTimes(1);
      expect(cbUnsubscribed).not.toHaveBeenCalled();
      expect(toast.dismiss).toHaveBeenCalledTimes(1);

      unsub1();
    });
  });

  describe('context cleanup integration', () => {
    it('ThemeContext clears profile and im_settings_profile while preserving theme, mode, and im_theme_profile', async () => {
      window.localStorage.setItem('im_theme_profile', JSON.stringify({ theme: 'steel', mode: 'dark' }));
      vi.mocked(securityService.getAuthSetupStatus).mockResolvedValue({
        needsSetup: false,
        adminUsername: 'alice',
        recoveryMode: false,
        totpEnabled: false,
      });
      vi.mocked(securityService.getMySession).mockResolvedValue(makeSession('alice'));
      vi.mocked(settingsService.getProfile).mockResolvedValue(sampleProfile);

      function ThemeProbe() {
        const themeCtx = useOptionalTheme();
        return React.createElement(
          'div',
          null,
          React.createElement('span', { 'data-testid': 'theme' }, themeCtx?.theme),
          React.createElement('span', { 'data-testid': 'mode' }, themeCtx?.mode),
          React.createElement('span', { 'data-testid': 'has-profile' }, themeCtx?.profile ? 'yes' : 'no'),
        );
      }

      render(
        React.createElement(
          AuthProvider,
          null,
          React.createElement(ThemeProvider, null, React.createElement(ThemeProbe)),
        ),
      );

      await waitFor(() => {
        expect(screen.getByTestId('has-profile')).toHaveTextContent('yes');
      });
      expect(window.localStorage.getItem('im_settings_profile')).not.toBeNull();

      act(() => {
        clearClientSessionCaches();
      });

      expect(screen.getByTestId('has-profile')).toHaveTextContent('no');
      expect(screen.getByTestId('theme')).toHaveTextContent('steel');
      expect(screen.getByTestId('mode')).toHaveTextContent('dark');
      expect(window.localStorage.getItem('im_settings_profile')).toBeNull();
      expect(window.localStorage.getItem('im_theme_profile')).toBe(JSON.stringify({ theme: 'steel', mode: 'dark' }));
    });

    it('CompanyContext clears companies/currentCompany on cleanup and re-fetches when session userId changes', async () => {
      vi.mocked(securityService.getAuthSetupStatus).mockResolvedValue({
        needsSetup: false,
        adminUsername: 'alice',
        recoveryMode: false,
        totpEnabled: false,
      });
      vi.mocked(securityService.getMySession).mockRejectedValue(new Error('not signed in'));
      vi.mocked(securityService.authenticate).mockImplementation(async (username: string) => makeSession(username));
      vi.mocked(securityService.logout).mockResolvedValue(undefined);
      vi.mocked(companyService.listCompanies).mockResolvedValue([
        { id: 'comp-1', name: 'Alpha Imports', shortCode: 'ALPHA' } as any,
      ]);
      vi.mocked(companyService.getActiveCompany).mockResolvedValue({
        id: 'comp-1',
        name: 'Alpha Imports',
        shortCode: 'ALPHA',
      } as any);

      function CompanyProbe() {
        const auth = useAuth();
        const { companies, currentCompany } = useCompany();
        return React.createElement(
          'div',
          null,
          React.createElement('span', { 'data-testid': 'company-count' }, String(companies.length)),
          React.createElement('span', { 'data-testid': 'active-company' }, currentCompany?.id ?? 'none'),
          React.createElement(
            'button',
            { type: 'button', onClick: () => void auth.login('alice', 'pw', false) },
            'login-alice',
          ),
          React.createElement(
            'button',
            { type: 'button', onClick: () => void auth.login('bob', 'pw', false) },
            'login-bob',
          ),
        );
      }

      render(
        React.createElement(
          AuthProvider,
          null,
          React.createElement(CompanyProvider, null, React.createElement(CompanyProbe)),
        ),
      );

      await waitFor(() => {
        expect(screen.getByTestId('active-company')).toHaveTextContent('none');
      });
      expect(companyService.listCompanies).not.toHaveBeenCalled();

      await act(async () => {
        screen.getByRole('button', { name: 'login-alice' }).click();
      });

      await waitFor(() => {
        expect(screen.getByTestId('company-count')).toHaveTextContent('1');
        expect(screen.getByTestId('active-company')).toHaveTextContent('comp-1');
      });
      expect(companyService.listCompanies).toHaveBeenCalledTimes(1);

      act(() => {
        clearClientSessionCaches();
      });

      expect(screen.getByTestId('company-count')).toHaveTextContent('0');
      expect(screen.getByTestId('active-company')).toHaveTextContent('none');

      vi.mocked(companyService.listCompanies).mockResolvedValue([
        { id: 'comp-2', name: 'Beta Exports', shortCode: 'BETA' } as any,
      ]);
      vi.mocked(companyService.getActiveCompany).mockResolvedValue({
        id: 'comp-2',
        name: 'Beta Exports',
        shortCode: 'BETA',
      } as any);

      await act(async () => {
        screen.getByRole('button', { name: 'login-bob' }).click();
      });

      await waitFor(() => {
        expect(screen.getByTestId('company-count')).toHaveTextContent('1');
        expect(screen.getByTestId('active-company')).toHaveTextContent('comp-2');
      });
      expect(companyService.listCompanies).toHaveBeenCalledTimes(2);
    });

    it('UnsavedChangesContext clears dirty sources on cleanup', () => {
      function UnsavedProbe() {
        const ctx = useOptionalUnsavedChanges();
        const setSourceDirty = ctx?.setSourceDirty;
        React.useEffect(() => {
          setSourceDirty?.('invoice-wizard', 'Invoice Wizard', true);
        }, [setSourceDirty]);
        return React.createElement(
          'div',
          null,
          React.createElement('span', { 'data-testid': 'dirty' }, ctx?.hasUnsavedChanges ? 'yes' : 'no'),
          React.createElement('span', { 'data-testid': 'count' }, String(ctx?.dirtySources.length ?? 0)),
        );
      }

      render(React.createElement(UnsavedChangesProvider, null, React.createElement(UnsavedProbe)));

      expect(screen.getByTestId('dirty')).toHaveTextContent('yes');
      expect(screen.getByTestId('count')).toHaveTextContent('1');

      act(() => {
        clearClientSessionCaches();
      });

      expect(screen.getByTestId('dirty')).toHaveTextContent('no');
      expect(screen.getByTestId('count')).toHaveTextContent('0');
    });

    it('InvoiceWizardPage isolates drafts by authenticated userId and falls back to :anonymous when AuthProvider is absent', async () => {
      const now = Date.now();
      window.localStorage.setItem(
        `${INVOICE_WIZARD_DRAFT_STORAGE_BASE}:alice`,
        JSON.stringify([
          {
            id: 'draft-alice',
            shipmentId: 'SHP-ALICE',
            label: 'ALICE-INV (SHP-ALICE)',
            savedAt: now,
            lineTotalDecimals: 2,
            invoiceTotalDecimals: 2,
            lines: [],
          },
        ]),
      );
      window.localStorage.setItem(
        `${INVOICE_WIZARD_DRAFT_STORAGE_BASE}:bob`,
        JSON.stringify([
          {
            id: 'draft-bob',
            shipmentId: 'SHP-BOB',
            label: 'BOB-INV (SHP-BOB)',
            savedAt: now,
            lineTotalDecimals: 2,
            invoiceTotalDecimals: 2,
            lines: [],
          },
        ]),
      );
      window.localStorage.setItem(
        `${INVOICE_WIZARD_DRAFT_STORAGE_BASE}:anonymous`,
        JSON.stringify([
          {
            id: 'draft-anon',
            shipmentId: 'SHP-ANON',
            label: 'ANON-INV (SHP-ANON)',
            savedAt: now,
            lineTotalDecimals: 2,
            invoiceTotalDecimals: 2,
            lines: [],
          },
        ]),
      );

      vi.mocked(securityService.getAuthSetupStatus).mockResolvedValue({
        needsSetup: false,
        adminUsername: 'alice',
        recoveryMode: false,
        totpEnabled: false,
      });
      vi.mocked(securityService.getMySession).mockResolvedValue(makeSession('alice'));

      const { unmount } = render(
        React.createElement(
          MemoryRouter,
          null,
          React.createElement(AuthProvider, null, React.createElement(InvoiceWizardPage)),
        ),
      );

      await waitFor(() => {
        expect(screen.getByRole('button', { name: /ALICE-INV \(SHP-ALICE\)/i })).toBeInTheDocument();
      });
      expect(screen.queryByRole('button', { name: /BOB-INV/i })).not.toBeInTheDocument();
      expect(screen.queryByRole('button', { name: /ANON-INV/i })).not.toBeInTheDocument();

      act(() => {
        clearClientSessionCaches();
      });
      expect(window.localStorage.getItem(`${INVOICE_WIZARD_DRAFT_STORAGE_BASE}:alice`)).not.toBeNull();
      unmount();

      render(React.createElement(MemoryRouter, null, React.createElement(InvoiceWizardPage)));
      await waitFor(() => {
        expect(screen.getByRole('button', { name: /ANON-INV \(SHP-ANON\)/i })).toBeInTheDocument();
      });
      expect(screen.queryByRole('button', { name: /ALICE-INV/i })).not.toBeInTheDocument();
    });
  });
});
