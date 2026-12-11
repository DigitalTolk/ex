import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import type { ReactNode } from 'react';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { AppLayout } from './AppLayout';
import { requestOpenChannels, useOpenChannelsRequest } from '@/lib/mobile-nav';

// The compact tier: a fine-pointer device below 1024px gets desktop chrome
// with a TOGGLEABLE overlay sidebar — not the mobile drawer, and (the
// pre-tier bug) not a hamburger that opens nothing.

vi.mock('./Sidebar', () => ({
  Sidebar: ({ onClose }: { onClose: () => void }) => (
    <nav data-testid="sidebar-body">
      <button type="button" data-testid="sidebar-nav-item" onClick={onClose}>
        general
      </button>
    </nav>
  ),
}));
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
vi.mock('./AppTopBar', () => ({
  AppTopBar: ({ onOpenChannels, channelsButtonHidden }: { onOpenChannels?: () => void; channelsButtonHidden?: boolean }) => (
    <header data-testid="app-shell-header">
      <button
        type="button"
        aria-label="Open channels"
        onClick={onOpenChannels}
        className={channelsButtonHidden ? 'invisible' : ''}
      >
        menu
      </button>
    </header>
  ),
}));
vi.mock('@/components/UpdateBanner', () => ({ UpdateBanner: () => null }));
vi.mock('@/components/NotificationPermissionBanner', () => ({ NotificationPermissionBanner: () => null }));
vi.mock('@/components/chat/PendingApprovalsBar', () => ({ PendingApprovalsBar: () => null }));

const originalInnerWidth = window.innerWidth;

function setViewportWidth(width: number) {
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: width });
  // Keep the width-media-query in lockstep with innerWidth for useIsMobile.
  Object.defineProperty(window, 'matchMedia', {
    configurable: true,
    value: vi.fn((query: string) => ({
      matches: query === '(max-width: 767px)' ? width < 768 : false,
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
    })),
  });
  act(() => {
    window.dispatchEvent(new Event('resize'));
  });
}

function renderLayout() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={['/channel/general']}>
        <AppLayout>
          <div data-testid="page-main">main</div>
        </AppLayout>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe('AppLayout compact tier (fine-pointer, narrow window)', () => {
  beforeEach(() => {
    window.__EX_FORCE_DEVICE__ = 'desktop';
    useOpenChannelsRequest.setState({ pending: false });
  });

  afterEach(() => {
    window.__EX_FORCE_DEVICE__ = 'touch'; // jsdom default from setup
    setViewportWidth(originalInnerWidth);
  });

  it('a 700px desktop window is compact: toggle opens the overlay sidebar, not the mobile drawer', () => {
    setViewportWidth(700);
    renderLayout();

    // No mobile drawer (that's the touch tier)…
    expect(screen.queryByTestId('mobile-channel-sidebar')).toBeNull();
    // …and nothing open until toggled.
    expect(screen.queryByTestId('compact-sidebar')).toBeNull();

    fireEvent.click(screen.getByLabelText('Open channels'));
    expect(screen.getByTestId('compact-sidebar')).toBeInTheDocument();
    expect(screen.getByTestId('compact-sidebar-backdrop')).toBeInTheDocument();

    // The toggle closes it again.
    fireEvent.click(screen.getByLabelText('Open channels'));
    expect(screen.queryByTestId('compact-sidebar')).toBeNull();
  });

  it('the 768-1023 tablet band gets the same working toggle (the band used to open nothing)', () => {
    setViewportWidth(900);
    renderLayout();
    fireEvent.click(screen.getByLabelText('Open channels'));
    expect(screen.getByTestId('compact-sidebar')).toBeInTheDocument();
  });

  it('backdrop click, Escape, and sidebar navigation each dismiss the overlay', () => {
    setViewportWidth(700);
    renderLayout();
    const open = () => fireEvent.click(screen.getByLabelText('Open channels'));

    open();
    fireEvent.click(screen.getByTestId('compact-sidebar-backdrop'));
    expect(screen.queryByTestId('compact-sidebar')).toBeNull();

    open();
    // Unrelated keys leave it open; Escape closes.
    fireEvent.keyDown(document.body, { key: 'Enter' });
    expect(screen.getByTestId('compact-sidebar')).toBeInTheDocument();
    fireEvent.keyDown(document.body, { key: 'Escape' });
    expect(screen.queryByTestId('compact-sidebar')).toBeNull();

    open();
    fireEvent.click(within(screen.getByTestId('compact-sidebar')).getByTestId('sidebar-nav-item'));
    expect(screen.queryByTestId('compact-sidebar')).toBeNull();
  });

  // The persistent sidebar exists only on the full tier: a hidden copy here
  // kept a second list (and its queries) alive behind the overlay.
  it('mounts no persistent sidebar on the compact tier', () => {
    setViewportWidth(700);
    renderLayout();
    expect(screen.queryByTestId('app-sidebar')).toBeNull();
  });

  // /activity on a narrow window asks for the list, which here is the overlay.
  it('opens the overlay when the list is requested', () => {
    setViewportWidth(700);
    renderLayout();
    act(() => requestOpenChannels());
    expect(screen.getByTestId('compact-sidebar')).toBeInTheDocument();
  });

  // Regression: on a cold load of /activity the page mounts in the same commit
  // as the layout and asks first — a one-shot event fired before the layout
  // listened was lost, and the overlay never opened.
  it('opens the overlay for a request made before the layout mounted', () => {
    setViewportWidth(700);
    requestOpenChannels();
    renderLayout();
    expect(screen.getByTestId('compact-sidebar')).toBeInTheDocument();
    expect(useOpenChannelsRequest.getState().pending).toBe(false);
  });

  it('growing back to a full-width window closes the overlay', () => {
    setViewportWidth(700);
    renderLayout();
    fireEvent.click(screen.getByLabelText('Open channels'));
    expect(screen.getByTestId('compact-sidebar')).toBeInTheDocument();

    setViewportWidth(1280);
    expect(screen.queryByTestId('compact-sidebar')).toBeNull();
  });

  it('a 700px TOUCH viewport still uses the mobile drawer, untouched', () => {
    window.__EX_FORCE_DEVICE__ = 'touch';
    setViewportWidth(700);
    renderLayout();
    expect(screen.getByTestId('mobile-channel-sidebar')).toBeInTheDocument();
    fireEvent.click(screen.getByLabelText('Open channels'));
    expect(screen.queryByTestId('compact-sidebar')).toBeNull();
  });
});
