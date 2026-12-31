import { readFileSync } from 'node:fs';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { SIDEBAR_WIDTH } from '@/lib/panel-width';
import { SIDEBAR_THEME_STORAGE_KEY } from '@/stores/sidebar-theme';

// index.html draws a loading screen shaped like the screen that follows. Its
// script can't import the app's rules, so this runs it as the browser does.

const html = readFileSync('index.html', 'utf8');
const script = /<script>([\s\S]*?)<\/script>/.exec(html)![1];
const root = document.documentElement;

function boot({ path = '/', width = 1400, touch = false, dark = false, desktop = false } = {}) {
  window.history.replaceState({}, '', path);
  let change = () => {};
  const system = { matches: dark, addEventListener: (_: string, fn: () => void) => { change = fn; } };
  vi.stubGlobal('innerWidth', width);
  vi.stubGlobal('matchMedia', (query: string) => (query.includes('pointer') ? { matches: touch } : system));
  if (desktop) vi.stubGlobal('__EX_DESKTOP__', {});
  new Function(script)();
  return { system, change: () => change() };
}
const clean = () => {
  for (const name of ['data-boot', 'data-boot-dark-sidebar', 'class', 'style']) root.removeAttribute(name);
  window.history.replaceState({}, '', '/');
};
beforeEach(clean);
afterEach(() => {
  clean();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('the loading screen of index.html', () => {
  it.each([
    ['full', { width: 1024 }],
    ['compact', { width: 1023 }],
    ['compact', { width: 500 }],
    ['phone-list', { width: 390, touch: true }],
    ['phone-chat', { width: 390, touch: true, path: '/channel/general' }],
    ['compact', { width: 500, touch: true, desktop: true }],
    ['plain', { path: '/login' }],
    ['plain', { path: '/invite/abc', width: 390, touch: true }],
    ['full', { path: '/inviting' }],
  ])('is %s for %j', (shape, at) => {
    boot(at);
    expect(root.dataset.boot).toBe(shape);
  });

  it('follows the theme picked in the app over the system one, live', () => {
    const { system, change } = boot({ dark: true });
    expect(root.classList.contains('dark')).toBe(true);
    system.matches = false;
    change();
    expect(root.classList.contains('dark')).toBe(false);
    localStorage.setItem('theme', 'dark');
    change();
    expect(root.classList.contains('dark')).toBe(true);
    localStorage.setItem('theme', 'light');
    system.matches = true;
    change();
    expect(root.classList.contains('dark')).toBe(false);
  });

  it('has the sidebar as the user left it', () => {
    boot();
    expect(root.style.getPropertyValue('--boot-column')).toBe('');
    expect(html).toContain(`var(--boot-column, ${SIDEBAR_WIDTH.defaultWidth}px)`);
    expect(root.hasAttribute('data-boot-dark-sidebar')).toBe(true);
    clean();
    localStorage.setItem(SIDEBAR_WIDTH.key, '300');
    expect(script).toContain(`column >= ${SIDEBAR_WIDTH.min} && column <= ${SIDEBAR_WIDTH.max}`);
    localStorage.setItem(SIDEBAR_THEME_STORAGE_KEY, '{"state":{"theme":"light"}}');
    boot();
    expect(root.style.getPropertyValue('--boot-column')).toBe('300px');
    expect(root.hasAttribute('data-boot-dark-sidebar')).toBe(false);
  });

  it('still draws when storage is blocked', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('blocked'); });
    boot();
    expect(root.dataset.boot).toBe('full');
  });
});
