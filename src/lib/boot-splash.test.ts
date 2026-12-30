import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

// The loading screen of index.html stays until nothing on the first screen is
// still loading. Each test gets the module fresh, as a page load does.

const splash = () => document.getElementById('boot-splash');
const nextMicrotask = () => Promise.resolve();
let lib: typeof import('./boot-splash');

beforeEach(async () => {
  vi.useFakeTimers();
  vi.resetModules();
  lib = await import('./boot-splash');
  const el = document.createElement('div');
  el.id = 'boot-splash';
  document.body.appendChild(el);
});

afterEach(() => {
  splash()?.remove();
  vi.useRealTimers();
});

describe('boot splash', () => {
  it('goes on the first commit when nothing is loading', () => {
    lib.startBootSplashExit();
    expect(splash()).toBeNull();
    // Gone already: the safety cap has nothing left to do.
    vi.advanceTimersByTime(lib.BOOT_SPLASH_MAX_MS);
    expect(splash()).toBeNull();
  });

  it('stays while something loads, and through one loading screen giving way to the next', async () => {
    const releaseAuth = lib.holdBootSplash();
    lib.startBootSplashExit();
    expect(splash()).not.toBeNull();

    releaseAuth();
    const releaseLists = lib.holdBootSplash();
    await nextMicrotask();
    expect(splash()).not.toBeNull();

    releaseLists();
    await nextMicrotask();
    expect(splash()).toBeNull();
  });

  it('waits for React even when a hold ends before the first commit', async () => {
    lib.holdBootSplash()();
    await nextMicrotask();
    expect(splash()).not.toBeNull();
    lib.startBootSplashExit();
    expect(splash()).toBeNull();
  });

  it('never covers the app longer than the cap, whatever is still loading', () => {
    lib.holdBootSplash();
    lib.startBootSplashExit();
    vi.advanceTimersByTime(lib.BOOT_SPLASH_MAX_MS - 1);
    expect(splash()).not.toBeNull();
    vi.advanceTimersByTime(1);
    expect(splash()).toBeNull();
  });

  it('drops the cap when the app unmounts', () => {
    lib.holdBootSplash();
    lib.startBootSplashExit()();
    expect(vi.getTimerCount()).toBe(0);
  });
});
