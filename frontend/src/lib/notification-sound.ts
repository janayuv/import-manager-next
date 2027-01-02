const CHIME_THROTTLE_MS = 3000;
let lastChimeAt = 0;

type AudioContextCtor = typeof AudioContext;

function resolveAudioContextCtor(): AudioContextCtor | null {
  if (typeof window === 'undefined') return null;
  const win = window as unknown as {
    AudioContext?: AudioContextCtor;
    webkitAudioContext?: AudioContextCtor;
  };
  return win.AudioContext || win.webkitAudioContext || null;
}

/**
 * Plays a gentle two-note harmonic Web Audio chime for errors, critical alerts, or settings testing.
 * Throttled to once every 3s unless bypassThrottle is true.
 */
export function playNotificationChime(
  kind: 'error' | 'critical' | 'test' = 'critical',
  options?: { bypassThrottle?: boolean },
): boolean {
  const nowMs = Date.now();
  if (!options?.bypassThrottle && nowMs - lastChimeAt < CHIME_THROTTLE_MS) {
    return false;
  }

  const Ctor = resolveAudioContextCtor();
  if (!Ctor) return false;

  try {
    const ctx = new Ctor();
    if (ctx.state === 'suspended' && typeof ctx.resume === 'function') {
      void ctx.resume().catch(() => {});
    }
    lastChimeAt = nowMs;
    const t0 = ctx.currentTime;

    const notes = kind === 'error' ? [523.25, 440.0] : [587.33, 880.0];
    notes.forEach((freq, idx) => {
      const osc = ctx.createOscillator();
      const gain = ctx.createGain();
      osc.type = 'sine';
      osc.frequency.setValueAtTime(freq, t0 + idx * 0.085);

      gain.gain.setValueAtTime(0.0001, t0 + idx * 0.085);
      gain.gain.exponentialRampToValueAtTime(0.055, t0 + idx * 0.085 + 0.018);
      gain.gain.exponentialRampToValueAtTime(0.0001, t0 + idx * 0.085 + 0.16);

      osc.connect(gain);
      gain.connect(ctx.destination);
      osc.start(t0 + idx * 0.085);
      osc.stop(t0 + idx * 0.085 + 0.18);
    });

    if (typeof ctx.close === 'function') {
      setTimeout(() => {
        void ctx.close().catch(() => {});
      }, 600);
    }
    return true;
  } catch {
    return false;
  }
}

export function resetNotificationChimeThrottleForTest(): void {
  lastChimeAt = 0;
}
