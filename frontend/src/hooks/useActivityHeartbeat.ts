import * as React from 'react';
import { reportActivity } from '@/services/app-service';

/**
 * Reports throttled user interaction to the backend so idle auto-trim accurately tracks
 * real activity rather than background polling.
 */
export function useActivityHeartbeat(minIntervalMs = 30_000): void {
  React.useEffect(() => {
    let last = 0;
    const ping = () => {
      const now = Date.now();
      if (now - last < minIntervalMs) return;
      last = now;
      void reportActivity().catch(() => {});
    };
    const evts = ['pointerdown', 'keydown', 'wheel'] as const;
    evts.forEach((evt) => window.addEventListener(evt, ping, { passive: true }));
    return () => {
      evts.forEach((evt) => window.removeEventListener(evt, ping));
    };
  }, [minIntervalMs]);
}
