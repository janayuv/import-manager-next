import '@testing-library/jest-dom/vitest';
import { afterAll } from 'vitest';

if (typeof globalThis.ResizeObserver === 'undefined') {
  globalThis.ResizeObserver = class ResizeObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
  };
}

// Clear lingering real intervals (such as @wailsio/runtime/dist/drag.js's 50ms
// dragEnvPoll timer) before jsdom tears down `window`.
const activeIntervals = new Set<ReturnType<typeof globalThis.setInterval>>();
const nativeSetInterval = globalThis.setInterval.bind(globalThis);
const nativeClearInterval = globalThis.clearInterval.bind(globalThis);

globalThis.setInterval = ((...args: Parameters<typeof globalThis.setInterval>) => {
  const id = nativeSetInterval(...args);
  activeIntervals.add(id);
  return id;
}) as typeof globalThis.setInterval;

globalThis.clearInterval = ((id?: ReturnType<typeof globalThis.setInterval>) => {
  if (id !== undefined) {
    activeIntervals.delete(id);
  }
  return nativeClearInterval(id);
}) as typeof globalThis.clearInterval;

if (typeof window !== 'undefined') {
  window.setInterval = globalThis.setInterval;
  window.clearInterval = globalThis.clearInterval;
}

afterAll(() => {
  for (const id of activeIntervals) {
    nativeClearInterval(id);
  }
  activeIntervals.clear();
});
