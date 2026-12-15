import { render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { SystemToolsPage } from './SystemToolsPage';
import * as appService from '@/services/app-service';

vi.mock('@/services/app-service', () => ({
  getMemoryStats: vi.fn(),
  trimMemory: vi.fn(),
}));

vi.mock('@/services/workflow-service', () => ({
  workflowService: {
    exportDiagnosticsBundle: vi.fn(),
    runOperationsTick: vi.fn(),
    runBackgroundJobNow: vi.fn(),
    pruneResolvedErrors: vi.fn(),
  },
}));

vi.mock('@/components/system/UpdateDialog', () => ({
  UpdateDialog: () => null,
}));

describe('SystemToolsPage memory telemetry', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    Object.defineProperty(document, 'hidden', { configurable: true, value: false });
  });

  it('displays Total App Memory including WebView2 processes alongside Backend Working Set', async () => {
    vi.mocked(appService.getMemoryStats).mockResolvedValue({
      workingSetBytes: 10.6 * 1024 * 1024,
      peakWorkingSetBytes: 136.2 * 1024 * 1024,
      privateUsageBytes: 12.0 * 1024 * 1024,
      app: {
        processCount: 6,
        unreadableCount: 0,
        webViewProcessCount: 5,
        totalWorkingSetBytes: 240 * 1024 * 1024,
        totalPrivateBytes: 230 * 1024 * 1024,
        totalPrivateWorkingSetBytes: 212.8 * 1024 * 1024,
        webViewPrivateWorkingSetBytes: 202.2 * 1024 * 1024,
        webViewPrivateBytes: 218 * 1024 * 1024,
      },
      heapAlloc: 2.3 * 1024 * 1024,
      heapSys: 12 * 1024 * 1024,
      heapIdle: 8 * 1024 * 1024,
      heapInuse: 4 * 1024 * 1024,
      heapReleased: 4 * 1024 * 1024,
      stackInuse: 1 * 1024 * 1024,
      numGC: 222,
      lastGCTime: '',
      memoryLimitBytes: 512 * 1024 * 1024,
      lastTrimTime: '',
      lastTrimReclaimed: 0,
      lastTrimReason: '',
      autoTrimEnabled: true,
      isIdle: false,
    });

    render(<SystemToolsPage />);

    await waitFor(() => {
      expect(screen.getByText('212.8 MB')).toBeInTheDocument();
    });
    expect(screen.getByText('Backend 10.6 MB · WebView2 202.2 MB (6 proc)')).toBeInTheDocument();
    expect(screen.getByText('10.6 MB')).toBeInTheDocument();
    expect(screen.getByText('Peak: 136.2 MB')).toBeInTheDocument();
    expect(screen.getByText('Limit: 512 MB · 222 GCs')).toBeInTheDocument();
  });

  it('shows unreadable process count warning and avoids workingSetBytes fallback', async () => {
    vi.mocked(appService.getMemoryStats).mockResolvedValue({
      workingSetBytes: 15.0 * 1024 * 1024,
      peakWorkingSetBytes: 136.2 * 1024 * 1024,
      privateUsageBytes: 0,
      app: {
        processCount: 4,
        unreadableCount: 2,
        webViewProcessCount: 3,
        totalWorkingSetBytes: 180 * 1024 * 1024,
        totalPrivateBytes: 160 * 1024 * 1024,
        totalPrivateWorkingSetBytes: 150 * 1024 * 1024,
        webViewPrivateWorkingSetBytes: 150 * 1024 * 1024,
        webViewPrivateBytes: 150 * 1024 * 1024,
      },
      heapAlloc: 2.0 * 1024 * 1024,
      heapSys: 10 * 1024 * 1024,
      heapIdle: 6 * 1024 * 1024,
      heapInuse: 4 * 1024 * 1024,
      heapReleased: 4 * 1024 * 1024,
      stackInuse: 1 * 1024 * 1024,
      numGC: 10,
      lastGCTime: '',
      memoryLimitBytes: 512 * 1024 * 1024,
      lastTrimTime: '',
      lastTrimReclaimed: 0,
      lastTrimReason: '',
      autoTrimEnabled: false,
      isIdle: false,
    });

    render(<SystemToolsPage />);

    await waitFor(() => {
      expect(screen.getByText('Backend — · WebView2 150.0 MB (4 proc · 2 unreadable)')).toBeInTheDocument();
    });
    expect(screen.getByText('Paused')).toBeInTheDocument();
  });
});
