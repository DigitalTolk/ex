import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import type { ReactNode } from 'react';
import { render } from 'vitest-browser-react';
import { page } from 'vitest/browser';
import { BrowserRouter, Link, useLocation } from 'react-router-dom';
import { AppLayout } from './AppLayout';
import { EditorView } from '@codemirror/view';
import { MarkdownEditor } from '@/components/chat/markdown/MarkdownEditor';
import { SIDEBAR_WIDTH } from '@/lib/panel-width';
import { isApplePlatform } from '@/lib/platform';
import { navigateInApp } from '@/lib/navigate-in-app';

// Back and Forward in the top bar, Slack-style: through the tab's real
// history, beside the sidebar, with the search field still centred.

vi.mock('./MobileTabBar', () => ({ MobileTabBar: () => <nav data-testid="mobile-tab-bar" /> }));
vi.mock('@/components/activity/ActivityPanel', () => ({
  ActivityPanel: () => <div data-testid="activity-panel" />,
}));
// w-full mirrors the real SearchBar root, which fills the centre column.
vi.mock('@/components/SearchBar', () => ({ SearchBar: () => <input aria-label="Search" className="w-full" /> }));
vi.mock('@/context/AuthContext', () => ({
  useAuth: () => ({
    user: { id: 'u-1', displayName: 'Tess', email: 't@x.io', authProvider: 'oidc', systemRole: 2 },
    patchUser: vi.fn(),
  }),
}));
vi.mock('@/context/ThemeContext', () => ({
  useTheme: () => ({ theme: 'light', setTheme: vi.fn() }),
}));
vi.mock('./Sidebar', () => ({ Sidebar: () => <nav data-testid="sidebar-body">channels</nav> }));
// The phone tab bar still draws the account menu.
vi.mock('./AccountMenu', () => ({ AccountMenu: () => <div data-testid="sidebar-account" /> }));
// The icon rail and the column header have their own tests; here they are
// markers, so the layout's structure can be read without their providers.
vi.mock('./SidebarRail', () => ({
  SidebarRail: ({ onNavigate }: { onNavigate?: () => void }) => (
    <nav data-testid="sidebar-rail">
      <button type="button" onClick={onNavigate}>Rail link</button>
    </nav>
  ),
}));
vi.mock('./SidebarColumnHeader', () => ({
  SidebarColumnHeader: ({ children }: { children?: ReactNode }) => <div data-testid="sidebar-column-header">{children}</div>,
}));
vi.mock('@/components/NotificationPermissionBanner', () => ({ NotificationPermissionBanner: () => null }));
vi.mock('@/components/chat/PendingApprovalsBar', () => ({ PendingApprovalsBar: () => null }));
vi.mock('./LoadingBar', () => ({ LoadingBar: () => null }));
vi.mock('@/components/UpdateBanner', () => ({ UpdateBanner: () => null }));
vi.mock('@/hooks/useServerVersion', () => ({
  BUILD_DISPLAY_VERSION: 'browser-test',
  BUILD_VERSION: 'browser-test',
  reportServerVersion: vi.fn(),
  useServerVersion: () => ({ outdated: false }),
}));

const isDesktopProject = window.innerWidth >= 1024;

function Page() {
  const { pathname } = useLocation();
  return (
    <div>
      <p data-testid="path">{pathname}</p>
      <Link to="/channel/b">to b</Link>
      <MarkdownEditor ariaLabel="Message input" initialBody="    hello" />
    </div>
  );
}

let active: { unmount: () => Promise<void> } | null = null;
let start = '';

beforeEach(() => {
  start = window.location.pathname + window.location.search;
  // A fresh entry on top of the tester page: somewhere to go back to, nothing
  // to go forward to. Every test below starts from exactly that.
  window.history.pushState(null, '', '/channel/a');
  if (isDesktopProject) {
    expect(window.navigation).toBeDefined();
    expect(window.navigation.canGoBack).toBe(true);
    expect(window.navigation.canGoForward).toBe(false);
  }
});

afterEach(async () => {
  if (active) await active.unmount();
  active = null;
  window.history.replaceState(null, '', start);
  document.documentElement.classList.remove('electron-mac');
  if (isDesktopProject) await page.viewport(1280, 900);
});

async function renderLayout() {
  active = await render(
    <BrowserRouter>
      <AppLayout>
        <Page />
      </AppLayout>
    </BrowserRouter>,
  );
}

const rect = (selector: string) => document.querySelector(selector)!.getBoundingClientRect();
const centre = (r: DOMRect) => (r.left + r.right) / 2;

describe('Back and Forward in the top bar', () => {
  it('go back and forward through the visited pages', async () => {
    if (!isDesktopProject) return;
    await renderLayout();
    const back = page.getByRole('button', { name: 'Back' });
    const forward = page.getByRole('button', { name: 'Forward' });
    const path = page.getByTestId('path');
    await expect.element(path).toHaveTextContent('/channel/a');
    await expect.element(forward).toBeDisabled();

    await page.getByRole('link', { name: 'to b' }).click();
    await expect.element(path).toHaveTextContent('/channel/b');
    await expect.element(back).toBeEnabled();
    await expect.element(forward).toBeDisabled();

    await back.click();
    await expect.element(path).toHaveTextContent('/channel/a');
    await expect.element(forward).toBeEnabled();

    await forward.click();
    await expect.element(path).toHaveTextContent('/channel/b');
    await expect.element(forward).toBeDisabled();
  });

  // ⌘[ / ⌘] on a Mac, Alt+← / Alt+→ elsewhere — from the page, and from the
  // message box, whose editor uses the same keys for itself otherwise.
  // (Dispatched, not typed: a real ⌘[ would also be the test browser's own.)
  it('go back and forward from the keyboard, also from the message box', async () => {
    if (!isDesktopProject) return;
    const apple = isApplePlatform(navigator.userAgent);
    const chord = (to: 'back' | 'forward'): KeyboardEventInit =>
      apple
        ? { key: to === 'back' ? '[' : ']', code: to === 'back' ? 'BracketLeft' : 'BracketRight', metaKey: true }
        : { key: to === 'back' ? 'ArrowLeft' : 'ArrowRight', code: to === 'back' ? 'ArrowLeft' : 'ArrowRight', altKey: true };
    const press = (target: Element, to: 'back' | 'forward') =>
      target.dispatchEvent(new KeyboardEvent('keydown', { ...chord(to), bubbles: true, cancelable: true }));
    await renderLayout();
    const path = page.getByTestId('path');
    await page.getByRole('link', { name: 'to b' }).click();
    await expect.element(path).toHaveTextContent('/channel/b');

    press(document.body, 'back');
    await expect.element(path).toHaveTextContent('/channel/a');
    press(document.body, 'forward');
    await expect.element(path).toHaveTextContent('/channel/b');

    const editor = page.getByRole('textbox', { name: 'Message input' });
    await editor.click();
    press(editor.element(), 'back');
    await expect.element(path).toHaveTextContent('/channel/a');
    // Not indented, nor anything else, on the way.
    expect(EditorView.findFromDOM(editor.element() as HTMLElement)!.state.doc.toString()).toBe('    hello');
    press(editor.element(), 'forward');
    await expect.element(path).toHaveTextContent('/channel/b');
  });

  it('show their shortcuts on hover', async () => {
    if (!isDesktopProject) return;
    await renderLayout();
    const back = page.getByRole('button', { name: 'Back' });
    await page.getByRole('link', { name: 'to b' }).click();
    await expect.element(back).toBeEnabled();
    await back.hover();
    const label = isApplePlatform(navigator.userAgent) ? '⌘[' : 'Alt ←';
    const shortcut = page.getByText(label, { exact: true });
    await expect.element(shortcut).toBeVisible();
    // The label and its shortcut sit in evenly padded text, not a lopsided
    // key-chip box.
    const tip = getComputedStyle(shortcut.element().closest('[data-slot="tooltip-content"]')!);
    expect(tip.paddingRight).toBe(tip.paddingLeft);
  });

  // Where there is nowhere to go, the message box keeps the keys: ⌘] indents
  // on a Mac, Alt+→ moves by syntax elsewhere — and the browser never sees
  // them (its own ⌘] / Alt+→ could leave the app).
  it('leave the message box its keys where there is nowhere to go', async () => {
    if (!isDesktopProject) return;
    const apple = isApplePlatform(navigator.userAgent);
    await renderLayout();
    const editor = page.getByRole('textbox', { name: 'Message input' });
    await editor.click();
    const view = EditorView.findFromDOM(editor.element() as HTMLElement)!;
    view.dispatch({ selection: { anchor: 0 } });
    const e = new KeyboardEvent('keydown', {
      ...(apple ? { key: ']', code: 'BracketRight', metaKey: true } : { key: 'ArrowRight', code: 'ArrowRight', altKey: true }),
      bubbles: true,
      cancelable: true,
    });
    editor.element().dispatchEvent(e);
    expect(e.defaultPrevented).toBe(true);
    if (apple) expect(view.state.doc.toString()).not.toBe('    hello');
    else expect(view.state.selection.main.head).toBeGreaterThan(0);
    await expect.element(page.getByTestId('path')).toHaveTextContent('/channel/a');
  });

  // Not the dark theme's disabled-button chip, which would read as pressed.
  it('only dim an arrow with nowhere to go, in the dark theme too', async () => {
    if (!isDesktopProject) return;
    document.documentElement.classList.add('dark');
    try {
      await renderLayout();
      const forward = page.getByRole('button', { name: 'Forward' });
      await expect.element(forward).toBeDisabled();
      expect(getComputedStyle(forward.element()).backgroundColor).toBe('rgba(0, 0, 0, 0)');
    } finally {
      document.documentElement.classList.remove('dark');
    }
  });

  // A notification click pushes its page itself, outside the router.
  it('go back from a page a notification opened', async () => {
    if (!isDesktopProject) return;
    await renderLayout();
    const path = page.getByTestId('path');
    await expect.element(path).toHaveTextContent('/channel/a');
    navigateInApp('/channel/c');
    await expect.element(path).toHaveTextContent('/channel/c');
    await expect.element(page.getByRole('button', { name: 'Forward' })).toBeDisabled();

    await page.getByRole('button', { name: 'Back' }).click();
    await expect.element(path).toHaveTextContent('/channel/a');
    await expect.element(page.getByRole('button', { name: 'Forward' })).toBeEnabled();
  });

  it('sit beside the sidebar, with the search centred in the bar', async () => {
    if (!isDesktopProject) return;
    await renderLayout();
    await expect.element(page.getByRole('button', { name: 'Back' })).toBeVisible();
    const sidebar = rect('[data-testid="app-sidebar"]');
    const bar = rect('[data-testid="app-shell-header"]');
    const back = rect('[data-testid="history-back"]');
    const forward = rect('[data-testid="history-forward"]');
    const search = rect('input[aria-label="Search"]');
    expect(back.left - sidebar.right).toBeGreaterThanOrEqual(0);
    expect(back.left - sidebar.right).toBeLessThanOrEqual(12);
    expect(forward.left).toBeGreaterThan(back.right);
    expect(Math.abs(centre(search) - centre(bar))).toBeLessThanOrEqual(1);
    // The search keeps its full width when there is room for it.
    expect(search.width).toBe(576);
  });

  // The narrowest full-tier bar: a 1024px window with the widest sidebar.
  it('keep the search centred and clear of them in the narrowest bar', async () => {
    if (!isDesktopProject) return;
    localStorage.setItem(SIDEBAR_WIDTH.key, String(SIDEBAR_WIDTH.max));
    await page.viewport(1024, 800);
    await expect.poll(() => window.innerWidth, { timeout: 5_000 }).toBe(1024);
    await renderLayout();
    await expect.element(page.getByRole('button', { name: 'Back' })).toBeVisible();
    await expect.poll(() => rect('[data-testid="app-sidebar"]').width).toBe(SIDEBAR_WIDTH.max);
    const bar = rect('[data-testid="app-shell-header"]');
    const forward = rect('[data-testid="history-forward"]');
    const search = rect('input[aria-label="Search"]');
    expect(Math.abs(centre(search) - centre(bar))).toBeLessThanOrEqual(1);
    expect(search.left).toBeGreaterThan(forward.right);
  });

  // The traffic lights sit over the sidebar on this tier, not over the bar.
  it('stay beside the sidebar in the macOS app', async () => {
    if (!isDesktopProject) return;
    document.documentElement.classList.add('electron-mac');
    await renderLayout();
    await expect.element(page.getByRole('button', { name: 'Back' })).toBeVisible();
    const sidebar = rect('[data-testid="app-sidebar"]');
    const bar = rect('[data-testid="app-shell-header"]');
    const search = rect('input[aria-label="Search"]');
    expect(rect('[data-testid="history-back"]').left - sidebar.right).toBeLessThanOrEqual(12);
    expect(Math.abs(centre(search) - centre(bar))).toBeLessThanOrEqual(1);
  });

  it('are not on a phone', async () => {
    if (isDesktopProject) return;
    await renderLayout();
    await expect.element(page.getByTestId('path')).toHaveTextContent('/channel/a');
    expect(document.querySelector('[data-testid="history-back"]')).toBeNull();
    expect(document.querySelector('[data-testid="history-forward"]')).toBeNull();
  });
});
