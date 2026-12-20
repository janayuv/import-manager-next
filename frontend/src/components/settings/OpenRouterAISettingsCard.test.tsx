import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { AuthProvider } from '@/contexts/AuthContext';
import { AIBoeExtractDialog } from '@/components/ai/AIBoeExtractDialog';
import { AICommunicationDraftDialog } from '@/components/ai/AICommunicationDraftDialog';
import { AIInvoiceExtractDialog } from '@/components/ai/AIInvoiceExtractDialog';
import { CsvImportDialog } from '@/components/master/CsvImportDialog';
import { OpenRouterAISettingsCard } from '@/components/settings/OpenRouterAISettingsCard';
import { ExpensePasteLinesDialog } from '@/components/expenses/ExpenseBulkAndPasteDialogs';
import { aiService } from '@/services/ai-service';

vi.mock('@/services/security-service', () => ({
  securityService: {
    getAuthSetupStatus: vi.fn().mockResolvedValue({
      needsSetup: false,
      adminUsername: 'admin',
      recoveryMode: false,
    }),
    getMySession: vi.fn().mockResolvedValue({
      sessionId: 's1',
      userId: 'admin',
      username: 'admin',
      role: 'administrator',
      permissions: ['data.read', 'data.write', 'admin.system_tools'],
      rememberMe: false,
      createdAt: '',
      lastActive: '',
      expiresAt: '',
    }),
    logout: vi.fn(),
  },
}));

vi.mock('@/services/ai-service', () => ({
  aiService: {
    getSettings: vi.fn(),
    saveSettings: vi.fn(),
    saveAPIKey: vi.fn(),
    saveProviderAPIKey: vi.fn(),
    deleteAPIKey: vi.fn(),
    deleteProviderAPIKey: vi.fn(),
    listFreeModels: vi.fn(),
    listProviderModels: vi.fn(),
    testConnection: vi.fn(),
    explainError: vi.fn(),
    parseExpenseLines: vi.fn(),
    parseExpenseDocument: vi.fn(),
    extractCommercialInvoice: vi.fn(),
    extractBOE: vi.fn(),
    draftCommunication: vi.fn(),
    mapCsvHeaders: vi.fn(),
    getUsageSummary: vi.fn(),
  },
}));

describe('OpenRouter AI UI integrations', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('renders OpenRouter settings card, saves API key, and tests connection', async () => {
    const baseSettings = {
      enabled: false,
      provider: 'openrouter',
      primaryModel: 'openrouter/free',
      fallbackModels: ['meta-llama/llama-3.3-70b-instruct:free'],
      dailyCallLimit: 45,
      redactSensitiveData: true,
      hasApiKey: false,
      apiKeyHint: '',
      callsUsedToday: 0,
      quotaDateUtc: '2026-11-29',
    };
    vi.mocked(aiService.getSettings).mockResolvedValue(baseSettings);
    vi.mocked(aiService.saveAPIKey).mockResolvedValue({
      ...baseSettings,
      hasApiKey: true,
      apiKeyHint: 'sk-or-••••cdef',
    });
    vi.mocked(aiService.testConnection).mockResolvedValue({
      success: true,
      modelUsed: 'openrouter/free',
      message: 'Connected (OK)',
      latencyMs: 120,
    });
    vi.mocked(aiService.listFreeModels).mockResolvedValue([
      { id: 'openrouter/free', name: 'Free Models Router', contextLength: 200000, modality: 'text->text', supportsTools: false },
      { id: 'nvidia/nemotron-3-nano-30b-a3b:free', name: 'NVIDIA Nemotron 3 Nano 30B (:free)', contextLength: 262144, modality: 'text->text', supportsTools: true },
    ]);

    render(
      <AuthProvider>
        <OpenRouterAISettingsCard />
      </AuthProvider>,
    );

    await waitFor(() =>
      expect(screen.getByText('OpenRouter AI Assistant (Free Models)')).toBeInTheDocument(),
    );

    const keyInput = screen.getByLabelText(/OpenRouter API Key/i);
    fireEvent.change(keyInput, { target: { value: 'sk-or-v1-secret123456cdef' } });
    fireEvent.click(screen.getByRole('button', { name: /Save Key/i }));

    await waitFor(() =>
      expect(aiService.saveAPIKey).toHaveBeenCalledWith('sk-or-v1-secret123456cdef'),
    );
    await waitFor(() => expect(screen.getByText(/Saved: sk-or-••••cdef/)).toBeInTheDocument());

    fireEvent.click(screen.getByRole('button', { name: /Fetch Live :free Models/i }));
    await waitFor(() =>
      expect(screen.getByText(/Live OpenRouter Text :free Catalog/)).toBeInTheDocument(),
    );

    fireEvent.click(screen.getByRole('button', { name: /Test Connection/i }));
    await waitFor(() => expect(screen.getByText(/Connected \(OK\)/)).toBeInTheDocument());
  });

  it('parses unstructured expense text via AI inside ExpensePasteLinesDialog', async () => {
    const setPasteText = vi.fn();
    vi.mocked(aiService.parseExpenseLines).mockResolvedValue({
      lines: [
        {
          expenseType: 'Customs Clearance',
          basicAmount: 15000,
          cgstPct: 9,
          sgstPct: 9,
          igstPct: 0,
          tdsPct: 2,
          remarks: 'BOE filing',
        },
      ],
      formattedPasteText: 'Customs Clearance\t15000.00\t9.00\t9.00\t0.00\t2.00\tBOE filing',
      modelUsed: 'openrouter/free',
      cached: false,
      notes: 'Matched 1 line',
    });

    render(
      <ExpensePasteLinesDialog
        open={true}
        onOpenChange={vi.fn()}
        pasteText="CHA charged 15000 for customs clearance plus 18% GST"
        setPasteText={setPasteText}
        onApplyPaste={vi.fn()}
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: /AI Parse Text/i }));

    await waitFor(() =>
      expect(aiService.parseExpenseLines).toHaveBeenCalledWith(
        'CHA charged 15000 for customs clearance plus 18% GST',
      ),
    );
    expect(setPasteText).toHaveBeenCalledWith(
      'Customs Clearance\t15000.00\t9.00\t9.00\t0.00\t2.00\tBOE filing',
    );
    await waitFor(() =>
      expect(screen.getByText(/AI extracted 1 line\(s\)/)).toBeInTheDocument(),
    );
  });

  it('generates supplier follow-up draft in AICommunicationDraftDialog', async () => {
    vi.mocked(aiService.draftCommunication).mockResolvedValue({
      subject: 'Follow-up on PO-2026-01',
      body: 'Dear Bosch team,\n\nPlease share the dispatch schedule for PO-2026-01.',
      modelUsed: 'nvidia/nemotron-3.5-super-vl:free',
    });

    render(
      <AICommunicationDraftDialog
        open={true}
        onOpenChange={vi.fn()}
        seed={{
          purpose: 'po_followup',
          recipientName: 'Bosch GmbH',
          referenceNo: 'PO-2026-01',
          contextSummary: 'Pending 100 NOS of MCU-X86',
        }}
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: /Generate Draft/i }));

    await waitFor(() =>
      expect(aiService.draftCommunication).toHaveBeenCalledWith(
        expect.objectContaining({
          purpose: 'po_followup',
          recipientName: 'Bosch GmbH',
          referenceNo: 'PO-2026-01',
        }),
      ),
    );
    await waitFor(() =>
      expect(screen.getByDisplayValue('Follow-up on PO-2026-01')).toBeInTheDocument(),
    );
    expect(
      screen.getByDisplayValue(/Please share the dispatch schedule for PO-2026-01/),
    ).toBeInTheDocument();
  });

  it('remaps uploaded CSV headers to template schema via AI Map Columns', async () => {
    const onImport = vi.fn().mockResolvedValue({
      totalRows: 1,
      importedRows: 1,
      skippedRows: 0,
      errors: [],
      warnings: [],
    });
    vi.mocked(aiService.mapCsvHeaders).mockResolvedValue({
      targetToSource: {
        'Supplier Name': 'Vendor',
        Email: 'Contact Email',
      },
      modelUsed: 'nvidia/nemotron-3.5-super-vl:free',
      cached: false,
      notes: 'Mapped 2 columns',
    });

    render(
      <CsvImportDialog
        open={true}
        onOpenChange={vi.fn()}
        title="Import Suppliers"
        description="Upload supplier CSV"
        templateFilename="suppliers.csv"
        onDownloadTemplate={vi.fn().mockResolvedValue('Supplier Name,Email,Country\n')}
        onImport={onImport}
        onCompleted={vi.fn().mockResolvedValue(undefined)}
      />,
    );

    const textarea = screen.getByPlaceholderText(/paste RFC 4180 CSV content/i);
    fireEvent.change(textarea, {
      target: { value: 'Vendor,Contact Email\nAcme Co,acme@example.com' },
    });

    fireEvent.click(screen.getByRole('button', { name: /AI Map Columns/i }));

    await waitFor(() =>
      expect(aiService.mapCsvHeaders).toHaveBeenCalledWith(
        ['Supplier Name', 'Email', 'Country'],
        expect.stringContaining('Vendor,Contact Email'),
      ),
    );
    await waitFor(() =>
      expect(screen.getByText(/Mapped 2 of 3 template columns/)).toBeInTheDocument(),
    );

    fireEvent.click(screen.getByRole('button', { name: /Run Import/i }));
    await waitFor(() =>
      expect(onImport).toHaveBeenCalledWith(
        expect.stringMatching(/^Supplier Name,Email,Country[\r\n]+Acme Co,acme@example\.com,/),
      ),
    );
  });

  it('extracts commercial invoice fields and applies preview in AIInvoiceExtractDialog', async () => {
    const onApplyExtracted = vi.fn();
    vi.mocked(aiService.extractCommercialInvoice).mockResolvedValue({
      supplierName: 'Bosch GmbH',
      invoiceNumber: 'INV-2026-99',
      invoiceDate: '2026-11-15',
      currency: 'EUR',
      incoterm: 'CIF',
      totalValue: 2500.5,
      blAwbNumber: 'BL-9988',
      lines: [
        {
          partNumber: 'MCU-X86',
          description: 'Industrial Controller',
          hsnCode: '85423100',
          unit: 'NOS',
          quantity: 10,
          unitPrice: 250.05,
        },
      ],
      formattedPasteText: 'MCU-X86\tIndustrial Controller\tNOS\t10\t250.0500',
      modelUsed: 'nvidia/nemotron-3.5-super-vl:free',
      cached: false,
      notes: 'Extracted 1 line',
    });

    render(
      <AIInvoiceExtractDialog
        open={true}
        onOpenChange={vi.fn()}
        onApplyExtracted={onApplyExtracted}
      />,
    );

    const textarea = screen.getByLabelText(/Extracted or Pasted Invoice Text/i);
    fireEvent.change(textarea, {
      target: { value: 'Commercial Invoice INV-2026-99 Bosch GmbH EUR 2500.50' },
    });

    fireEvent.click(screen.getByRole('button', { name: /Extract Invoice Data/i }));

    await waitFor(() =>
      expect(aiService.extractCommercialInvoice).toHaveBeenCalledWith(
        'Commercial Invoice INV-2026-99 Bosch GmbH EUR 2500.50',
        [],
      ),
    );
    await waitFor(() => expect(screen.getByText('INV-2026-99')).toBeInTheDocument());
    expect(screen.getByText('MCU-X86')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Apply to Invoice Header/i }));
    expect(onApplyExtracted).toHaveBeenCalledWith(
      expect.objectContaining({ invoiceNumber: 'INV-2026-99', currency: 'EUR' }),
    );
  });

  it('extracts BOE and challan fields in AIBoeExtractDialog', async () => {
    const onApplyExtracted = vi.fn();
    vi.mocked(aiService.extractBOE).mockResolvedValue({
      beNumber: '7788991',
      beDate: '2026-11-19',
      location: 'INMAA4',
      oocDate: '',
      totalAssessableValue: 250000,
      totalDuty: 48500,
      dutyPaid: 48500,
      paymentDate: '2026-11-20',
      challanNumber: 'CH-9090',
      refId: 'REF-1',
      transactionId: 'TXN-9',
      modelUsed: 'nvidia/nemotron-3.5-super-vl:free',
      cached: false,
      notes: 'Extracted First Copy + Challan',
    });

    render(
      <AIBoeExtractDialog
        open={true}
        onOpenChange={vi.fn()}
        onApplyExtracted={onApplyExtracted}
      />,
    );

    fireEvent.change(screen.getByLabelText(/BOE \/ Challan Text/i), {
      target: { value: 'BE No 7788991 dt 2026-11-19 INMAA4 Challan CH-9090' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Extract BOE Fields/i }));

    await waitFor(() =>
      expect(aiService.extractBOE).toHaveBeenCalledWith(
        'BE No 7788991 dt 2026-11-19 INMAA4 Challan CH-9090',
        [],
      ),
    );
    await waitFor(() => expect(screen.getByText('7788991')).toBeInTheDocument());
    expect(screen.getByText('CH-9090')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Apply to BOE Form/i }));
    expect(onApplyExtracted).toHaveBeenCalledWith(
      expect.objectContaining({ beNumber: '7788991', challanNumber: 'CH-9090' }),
    );
  });

  it('switches AI provider to ChatGPT/Google/DeepSeek/Claude, saves provider key, and tests connection', async () => {
    const initialSettings = {
      enabled: true,
      provider: 'openrouter',
      primaryModel: 'openrouter/free',
      fallbackModels: ['meta-llama/llama-3.3-70b-instruct:free'],
      dailyCallLimit: 45,
      redactSensitiveData: true,
      hasApiKey: true,
      apiKeyHint: 'sk-or-••••cdef',
      configuredProviders: { openrouter: 'sk-or-••••cdef' },
      callsUsedToday: 1,
      quotaDateUtc: '2026-12-04',
    };
    const afterSaveGoogleKey = {
      ...initialSettings,
      configuredProviders: { openrouter: 'sk-or-••••cdef', google: 'AIza••••5678' },
    };
    const afterSaveGoogleSettings = {
      ...afterSaveGoogleKey,
      provider: 'google',
      primaryModel: 'gemini-2.5-flash',
      fallbackModels: [],
      apiKeyHint: 'AIza••••5678',
    };

    vi.mocked(aiService.getSettings)
      .mockResolvedValueOnce(initialSettings)
      .mockResolvedValueOnce(afterSaveGoogleSettings);
    vi.mocked(aiService.saveProviderAPIKey).mockResolvedValueOnce(afterSaveGoogleKey);
    vi.mocked(aiService.saveSettings).mockResolvedValueOnce(afterSaveGoogleSettings);
    vi.mocked(aiService.testConnection).mockResolvedValueOnce({
      success: true,
      modelUsed: 'gemini-2.5-flash',
      message: 'Connected (OK)',
      latencyMs: 95,
    });

    render(
      <AuthProvider>
        <OpenRouterAISettingsCard />
      </AuthProvider>,
    );

    await waitFor(() =>
      expect(screen.getByRole('button', { name: /Google Gemini/i })).toBeInTheDocument(),
    );
    expect(screen.getByRole('button', { name: /ChatGPT \(OpenAI\)/i })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /DeepSeek/i })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Claude \(Anthropic\)/i })).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Google Gemini/i }));
    await waitFor(() =>
      expect(screen.getByText('Google Gemini AI Assistant')).toBeInTheDocument(),
    );

    const keyInput = screen.getByLabelText(/Google Gemini API Key/i);
    fireEvent.change(keyInput, { target: { value: 'AIza-secret-gemini-5678' } });
    fireEvent.click(screen.getByRole('button', { name: /Save Key/i }));

    await waitFor(() =>
      expect(aiService.saveProviderAPIKey).toHaveBeenCalledWith('google', 'AIza-secret-gemini-5678'),
    );

    fireEvent.click(screen.getByRole('button', { name: /Test Connection/i }));
    await waitFor(() => {
      expect(aiService.saveSettings).toHaveBeenCalledWith(
        expect.objectContaining({
          provider: 'google',
          primaryModel: 'gemini-2.5-flash',
        }),
      );
      expect(aiService.testConnection).toHaveBeenCalled();
    });
    expect(await screen.findByText(/Connected \(OK\) • gemini-2\.5-flash/)).toBeInTheDocument();
  });

  it('keeps displaying the saved active provider badge when inspecting another provider tab', async () => {
    vi.mocked(aiService.getSettings).mockResolvedValue({
      enabled: true,
      provider: 'openrouter',
      primaryModel: 'openrouter/free',
      fallbackModels: [],
      dailyCallLimit: 45,
      redactSensitiveData: true,
      hasApiKey: true,
      apiKeyHint: 'sk-or-••••1111',
      configuredProviders: {
        openrouter: 'sk-or-••••1111',
        openai: 'sk-proj-••••2222',
        google: 'AIza••••3333',
      },
      callsUsedToday: 4,
      quotaDateUtc: '2026-12-05',
    });

    render(
      <AuthProvider>
        <OpenRouterAISettingsCard />
      </AuthProvider>,
    );

    await waitFor(() =>
      expect(screen.getByText(/Active:\s*OpenRouter \(Free\)/i)).toBeInTheDocument(),
    );

    fireEvent.click(screen.getByRole('button', { name: /Claude \(Anthropic\)/i }));

    await waitFor(() =>
      expect(screen.getByText('Anthropic Claude AI Assistant')).toBeInTheDocument(),
    );
    expect(screen.getByText(/Active:\s*OpenRouter \(Free\)/i)).toBeInTheDocument();
    expect(
      screen.getByText(
        (_text, element) =>
          element?.tagName === 'P' &&
          /Currently active global provider is OpenRouter \(Free\)/i.test(element.textContent ?? ''),
      ),
    ).toBeInTheDocument();
  });

  it('supports Local AI URL, task-based model routing persistence, and usage telemetry strip', async () => {
    const baseSettings = {
      enabled: true,
      provider: 'local',
      primaryModel: 'qwen2.5:14b',
      fallbackModels: [],
      dailyCallLimit: 100,
      redactSensitiveData: true,
      localBaseUrl: 'http://localhost:11434/v1',
      copilotDailyTurnLimit: 60,
      copilotTurnsUsedToday: 3,
      taskRoutes: {
        tally_audit: { provider: 'local', model: 'llama3.1:8b' },
      },
      hasApiKey: true,
      apiKeyHint: '',
      callsUsedToday: 7,
      quotaDateUtc: '2026-12-20',
    };
    vi.mocked(aiService.getSettings).mockResolvedValue(baseSettings);
    vi.mocked(aiService.saveSettings).mockResolvedValue({
      ...baseSettings,
      localBaseUrl: 'http://192.168.1.25:1234/v1',
      copilotDailyTurnLimit: 80,
    });
    vi.mocked(aiService.getUsageSummary).mockResolvedValue({
      days: 30,
      totalCalls: 42,
      successCalls: 40,
      errorCalls: 2,
      promptTokens: 12000,
      completionTokens: 3400,
      avgLatencyMs: 650,
      byFeature: [],
    });

    render(
      <AuthProvider>
        <OpenRouterAISettingsCard />
      </AuthProvider>,
    );

    await waitFor(() =>
      expect(screen.getByText('Local / Air-Gapped AI (Ollama / LM Studio)')).toBeInTheDocument(),
    );
    await waitFor(() =>
      expect(screen.getByText('AI Usage Telemetry (Last 30 Days)')).toBeInTheDocument(),
    );
    expect(screen.getByText('42')).toBeInTheDocument();
    expect(screen.getByText('40 / 2')).toBeInTheDocument();
    expect(screen.getByText('12000 / 3400')).toBeInTheDocument();
    expect(screen.getByText('Optional (Keyless Local)')).toBeInTheDocument();

    const urlInput = screen.getByLabelText(/Local Server Base URL/i);
    fireEvent.change(urlInput, { target: { value: 'http://192.168.1.25:1234/v1' } });

    fireEvent.click(screen.getByRole('button', { name: /Task-Based Model Routing & Copilot Budget/i }));
    const copilotInput = screen.getByLabelText(/Copilot Daily Turn Limit/i);
    fireEvent.change(copilotInput, { target: { value: '80' } });

    fireEvent.click(screen.getByRole('button', { name: /Save AI Settings/i }));
    await waitFor(() =>
      expect(aiService.saveSettings).toHaveBeenCalledWith(
        expect.objectContaining({
          provider: 'local',
          localBaseUrl: 'http://192.168.1.25:1234/v1',
          copilotDailyTurnLimit: 80,
          taskRoutes: {
            tally_audit: { provider: 'local', model: 'llama3.1:8b' },
          },
        }),
      ),
    );
  });
});
