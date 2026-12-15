import { renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useActivityHeartbeat } from './useActivityHeartbeat';
import * as appService from '@/services/app-service';

vi.mock('@/services/app-service', () => ({
  reportActivity: vi.fn().mockResolvedValue(undefined),
}));

describe('useActivityHeartbeat', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-12-15T10:00:00Z'));
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it('throttles reportActivity pings across user interaction events', () => {
    renderHook(() => useActivityHeartbeat(30_000));

    window.dispatchEvent(new Event('pointerdown'));
    window.dispatchEvent(new Event('keydown'));
    window.dispatchEvent(new Event('wheel'));
    expect(appService.reportActivity).toHaveBeenCalledTimes(1);

    vi.advanceTimersByTime(15_000);
    window.dispatchEvent(new Event('keydown'));
    expect(appService.reportActivity).toHaveBeenCalledTimes(1);

    vi.advanceTimersByTime(16_000);
    window.dispatchEvent(new Event('pointerdown'));
    expect(appService.reportActivity).toHaveBeenCalledTimes(2);
  });
});
