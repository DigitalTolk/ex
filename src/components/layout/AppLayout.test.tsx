import { beforeEach, describe, it, expect, vi } from 'vitest';
import type { ReactNode } from 'react';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { BrowserRouter } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { AppLayout } from './AppLayout';
import { resetSidebarModeSessionState, setSidebarMode } from '@/stores/sidebar-mode';

// Mock the Sidebar to avoid pulling in all its dependencies
vi.mock('./Sidebar', () => ({
  Sidebar: ({ onClose }: { onClose: () => void }) => (
    <div data-testid="sidebar">
      <button onClick={onClose}>Close sidebar</button>
    </div>
  ),
}));

// Mock the top bar so we don't need to wire up Auth/Theme/Presence
// providers for AppLayout's own structural assertions. The mock keeps
// the open-channels button and a search input so the existing
// mobile-shell and search-shell expectations still resolve.
// The phone tab bar reads the activity feed too.
vi.mock('./MobileTabBar', () => ({
  MobileTabBar: ({ hidden }: { hidden?: boolean }) => (
    <nav data-testid="mobile-tab-bar" data-hidden={hidden ? 'true' : 'false'}>
      <button type="button" data-testid="mobile-tab-home">Home</button>
    </nav>
  ),
}));
vi.mock('@/components/activity/ActivityPanel', () => ({
  ActivityPanel: () => <div data-testid="activity-panel" />,
}));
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
    <header
      data-testid="app-shell-header"
      data-app-chrome="true"
      className="grid h-14 w-full shrink-0 grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-3 border-b border-border bg-sidebar"
    >
      <button
        type="button"
        onClick={onOpenChannels}
        aria-label="Open channels"
        aria-hidden={channelsButtonHidden}
        tabIndex={channelsButtonHidden ? -1 : 0}
        className={channelsButtonHidden ? 'invisible' : ''}
      >
        menu
      </button>
      <div className="min-w-0 w-full max-w-xl justify-self-center mx-auto">
        <input aria-label="Search" />
      </div>
      <div>account</div>
    </header>
  ),
}));

vi.mock('@/components/UpdateBanner', () => ({
  UpdateBanner: () => <div data-testid="update-banner" />,
}));

vi.mock('@/components/NotificationPermissionBanner', () => ({
  NotificationPermissionBanner: () => <div data-testid="notification-permission-banner" />,
}));

vi.mock('@/components/chat/PendingApprovalsBar', () => ({
  PendingApprovalsBar: () => <div data-testid="pending-approvals-bar" />,
}));

function renderLayout(children: React.ReactNode = <div>Main content</div>) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <BrowserRouter>
        <AppLayout>{children}</AppLayout>
      </BrowserRouter>
    </QueryClientProvider>,
  );
}

// Pointer sequences over the swipe surfaces (pointerdown on the element,
// moves/up on the window). The swipe itself is driven for real in
// AppLayout.browser.test ("channel swipe"); here they pin what a press does
// to the layout state.
function pointerMoveWindow(x: number, y: number) {
  fireEvent.pointerMove(window, { pointerId: 1, clientX: x, clientY: y });
}

function touchSwipe(element: Element, fromX: number, toX: number, y = 200) {
  touchSwipeWithMoves(element, [fromX, Math.round((fromX + toX) / 2), toX], y);
}

function touchSwipeWithMoves(element: Element, points: number[], y = 200) {
  const [fromX, ...moves] = points;
  fireEvent.pointerDown(element, { pointerId: 1, isPrimary: true, button: 0, clientX: fromX, clientY: y });
  for (const x of moves) {
    pointerMoveWindow(x, y + 10);
  }
  const toX = moves.at(-1) ?? fromX;
  fireEvent.pointerUp(window, { pointerId: 1, clientX: toX, clientY: y + 10 });
}

function touchDrag(element: Element, fromX: number, toX: number, y = 200) {
  fireEvent.pointerDown(element, { pointerId: 1, isPrimary: true, button: 0, clientX: fromX, clientY: y });
  pointerMoveWindow(toX, y + 10);
}

function setMobileMatch(matches: boolean) {
  Object.defineProperty(window, 'matchMedia', {
    configurable: true,
    value: vi.fn(() => ({
      matches,
      media: '(max-width: 767px)',
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
    })),
  });
}

describe('AppLayout', () => {
  beforeEach(() => {
    delete window.Capacitor;
    setMobileMatch(false);
    resetSidebarModeSessionState();
  });

  it('renders sidebar', () => {
    renderLayout();
    expect(screen.getByTestId('sidebar')).toBeInTheDocument();
  });

  it('puts the icon rail first, the channel list beside it, and both beside the top bar column', () => {
    renderLayout();
    const aside = screen.getByTestId('app-sidebar');
    const rail = screen.getByTestId('sidebar-rail');
    // The list sits in its frame, right after the rail.
    const frame = rail.nextElementSibling as HTMLElement;
    expect(frame).toHaveAttribute('data-sidebar-frame', 'true');
    expect(frame.firstElementChild).toBe(aside);
    expect(aside.contains(rail)).toBe(false);
    // The sidebar runs the full height: it sits beside the top bar's column,
    // not under it.
    expect(aside.contains(screen.getByTestId('app-shell-header'))).toBe(false);
    expect(frame.parentElement?.contains(screen.getByTestId('app-shell-header'))).toBe(true);
  });

  it('lists Activity instead of channels when the sidebar is on Activity, under its own header', () => {
    setSidebarMode('activity');
    renderLayout();
    const aside = within(screen.getByTestId('app-sidebar'));
    expect(aside.getByTestId('activity-panel')).toBeInTheDocument();
    expect(aside.queryByTestId('sidebar')).toBeNull();
    const header = within(aside.getByTestId('sidebar-column-header'));
    expect(header.getByRole('heading', { name: 'Activity' })).toBeInTheDocument();
    expect(header.getByRole('button', { name: 'Back to chats' })).toBeInTheDocument();
  });

  it('goes back from Activity to the chats with the header arrow', () => {
    setSidebarMode('activity');
    renderLayout();
    fireEvent.click(screen.getByTestId('sidebar-activity-back'));
    const aside = within(screen.getByTestId('app-sidebar'));
    expect(aside.getByTestId('sidebar')).toBeInTheDocument();
    expect(aside.queryByTestId('activity-panel')).toBeNull();
    expect(aside.queryByTestId('sidebar-activity-back')).toBeNull();
  });

  // The channel list fades softly under the header once it scrolls off the
  // top — never at rest, and a switch of list starts the new one unfaded.
  it('fades the channel list under the header only once scrolled', () => {
    renderLayout();
    const aside = screen.getByTestId('app-sidebar');
    const fade = within(aside).getByTestId('sidebar-top-fade');
    expect(fade).toHaveClass('opacity-0');
    const scroller = within(aside).getByTestId('sidebar');
    // A list longer than its view (jsdom lays nothing out).
    Object.defineProperty(scroller, 'scrollHeight', { value: 900, configurable: true });
    Object.defineProperty(scroller, 'clientHeight', { value: 300, configurable: true });
    Object.defineProperty(scroller, 'scrollTop', { value: 40, configurable: true });
    fireEvent.scroll(scroller);
    expect(fade).toHaveClass('opacity-100');
    Object.defineProperty(scroller, 'scrollTop', { value: 0, configurable: true });
    fireEvent.scroll(scroller);
    expect(fade).toHaveClass('opacity-0');
    Object.defineProperty(scroller, 'scrollTop', { value: 40, configurable: true });
    fireEvent.scroll(scroller);
    act(() => setSidebarMode('activity'));
    expect(within(aside).queryByTestId('sidebar-top-fade')).toBeNull();
    act(() => setSidebarMode('home'));
    expect(within(aside).getByTestId('sidebar-top-fade')).toHaveClass('opacity-0');
  });

  it('renders children', () => {
    renderLayout(<p>Test child content</p>);
    expect(screen.getByText('Test child content')).toBeInTheDocument();
  });

  it('renders mobile channels button', () => {
    renderLayout();
    expect(screen.getByLabelText('Open channels')).toBeInTheDocument();
  });

  it('lets the mobile top bar and search fill the full viewport width', () => {
    renderLayout();

    const header = screen.getByTestId('app-shell-header');
    const searchShell = screen.getByLabelText('Search').closest('div')!;
    expect(header).toHaveClass('w-full', 'bg-sidebar', 'border-border');
    expect(searchShell).toHaveClass('w-full', 'max-w-xl', 'justify-self-center');
  });

  it('keeps flex scroll containers shrinkable on mobile Safari', () => {
    renderLayout();

    const header = screen.getByTestId('app-shell-header');
    const bannerBlock = header.parentElement!.nextElementSibling as HTMLElement;
    const bodyShell = bannerBlock.nextElementSibling as HTMLElement;
    const main = bodyShell.querySelector('main')!;
    expect(bodyShell).toHaveClass('min-h-0', 'overflow-hidden');
    expect(main).toHaveClass('min-h-0', 'overflow-hidden');
  });

  it('renders reload, notification and pending-approval banners directly below the app header', () => {
    renderLayout();
    const header = screen.getByTestId('app-shell-header');
    const bannerBlock = header.parentElement!.nextElementSibling as HTMLElement;
    expect(bannerBlock).toHaveAttribute('data-testid', 'app-layout-banners');
    expect(bannerBlock).toContainElement(screen.getByTestId('update-banner'));
    expect(bannerBlock).toContainElement(screen.getByTestId('notification-permission-banner'));
    expect(bannerBlock).toContainElement(screen.getByTestId('pending-approvals-bar'));
    expect(bannerBlock.nextElementSibling?.querySelector('main')).toBeInTheDocument();
  });

  it('keeps the desktop sidebar as a persistent rail that its own navigation never closes', () => {
    renderLayout();

    const aside = screen.getByTestId('app-sidebar');
    expect(aside).toContainElement(screen.getByTestId('sidebar'));
    expect(aside.className).not.toContain('fixed');
    fireEvent.click(within(aside).getByText('Close sidebar'));
    expect(screen.getByTestId('app-sidebar')).toBeInTheDocument();
  });

  it('leaves top safe-area ownership to the app viewport shell', () => {
    const { container } = renderLayout();

    expect(container.querySelector('.pt-\\[env\\(safe-area-inset-top\\)\\]')).toBeNull();
    const shell = container.firstElementChild as HTMLElement;
    expect(shell).toHaveClass('bg-sidebar');
  });

  it('keeps native server switching out of the top bar', () => {
    const resetServer = vi.fn().mockResolvedValue(undefined);
    window.Capacitor = {
      isNativePlatform: () => true,
      Plugins: { ServerNavigation: { resetServer } },
    };

    renderLayout();

    expect(screen.queryByLabelText('Change server')).not.toBeInTheDocument();
    expect(resetServer).not.toHaveBeenCalled();
  });

  it('mobile channels button opens the persistent channel pane without navigating', () => {
    setMobileMatch(true);
    window.history.pushState({}, '', '/channel/general');
    renderLayout();

    const menuBtn = screen.getByLabelText('Open channels');
    // While the drawer is closed the hamburger is shown and focusable.
    expect(menuBtn).not.toHaveClass('invisible');
    expect(menuBtn).toHaveAttribute('tabindex', '0');
    fireEvent.click(menuBtn);

    expect(window.location.pathname).toBe('/channel/general');
    expect(screen.getByTestId('mobile-channel-sidebar')).not.toHaveAttribute('inert');
    expect(screen.getByTestId('mobile-channel-sidebar')).not.toHaveAttribute('aria-hidden');
    expect(document.querySelector('main')).toHaveAttribute('data-mobile-channels-open', 'true');
    // Once the drawer is open the hamburger hides but stays mounted so the
    // header column keeps its width (the search bar must not shift/resize).
    expect(menuBtn).toHaveClass('invisible');
    expect(menuBtn).toHaveAttribute('tabindex', '-1');
  });

  it('closes the persistent mobile channel pane from a sidebar selection', () => {
    setMobileMatch(true);
    window.history.pushState({}, '', '/channel/general');
    renderLayout();

    fireEvent.click(screen.getByLabelText('Open channels'));
    const pane = screen.getByTestId('mobile-channel-sidebar');
    fireEvent.click(within(pane).getByText('Close sidebar'));

    expect(pane).not.toHaveAttribute('aria-hidden');
    expect(pane).toHaveAttribute('inert');
    expect(document.querySelector('main')).toHaveAttribute('data-mobile-channels-open', 'false');
  });

  it('treats the mobile root route as the channel list surface', () => {
    setMobileMatch(true);
    window.history.pushState({}, '', '/');
    const { container } = renderLayout();

    const menuBtn = screen.getByLabelText('Open channels');
    expect(menuBtn).toHaveClass('invisible');
    expect(menuBtn).toHaveAttribute('tabindex', '-1');
    expect(screen.getByTestId('mobile-channel-sidebar')).not.toHaveAttribute('inert');
    expect(container.querySelector('main')).toHaveAttribute('data-mobile-channels-open', 'true');
  });

  it('ignores channel reveal swipes from the mobile root route', () => {
    setMobileMatch(true);
    window.history.pushState({}, '', '/');
    const { container } = renderLayout();
    const main = container.querySelector('main')!;

    touchSwipe(main, 12, 120);

    expect(main).toHaveAttribute('data-mobile-channels-open', 'true');
  });

  it('ignores channel-open swipes entirely on a desktop (non-mobile) layout', () => {
    setMobileMatch(false);
    window.history.pushState({}, '', '/channel/general');
    const { container } = renderLayout();
    const main = container.querySelector('main')!;
    // On desktop the swipe handler bails immediately (!isMobile).
    touchSwipe(main, 12, 160);
    expect(main).not.toHaveAttribute('data-channel-dragging', 'true');
  });

  it('closes the open channel pane on a right-to-left swipe', () => {
    setMobileMatch(true);
    // The mobile root route renders with channels already open, so a
    // leftward swipe commits to the "close" latch.
    window.history.pushState({}, '', '/');
    const { container } = renderLayout();
    const main = container.querySelector('main')!;
    expect(main).toHaveAttribute('data-mobile-channels-open', 'true');
    touchSwipe(main, 220, 40);
    expect(main).toHaveAttribute('data-channel-dragging', 'true');
  });

  it('refuses to open channels when a mobile right sidebar is mounted anywhere', () => {
    setMobileMatch(true);
    window.history.pushState({}, '', '/channel/general');
    const { container } = renderLayout(
      <div data-testid="rs" data-mobile-right-sidebar="true">Right panel</div>,
    );
    const main = container.querySelector('main')!;

    // Swiping on main: the gesture target is not the right sidebar (so the
    // closest() guard passes), but the document-wide right-sidebar query trips
    // canOpenChannelsFromGesture, so the pane must not open.
    touchSwipe(main, 12, 120);
    expect(main).not.toHaveAttribute('data-mobile-channels-open', 'true');
  });

  it('refuses to open channels when the swipe starts on the mobile right sidebar', () => {
    setMobileMatch(true);
    window.history.pushState({}, '', '/channel/general');
    const { container } = renderLayout(
      <div data-testid="rs" data-mobile-right-sidebar="true">Right panel</div>,
    );
    const main = container.querySelector('main')!;
    const rightSidebar = screen.getByTestId('rs');

    // Swiping from within the right sidebar hits the closest() guard directly.
    touchSwipe(rightSidebar, 12, 120);
    expect(main).not.toHaveAttribute('data-mobile-channels-open', 'true');
  });

  it('ignores a sub-threshold horizontal nudge (below the axis lock)', () => {
    setMobileMatch(true);
    window.history.pushState({}, '', '/channel/general');
    const { container } = renderLayout();
    const main = container.querySelector('main')!;

    // 6px of horizontal movement is below CHANNEL_OPEN_AXIS_LOCK_PX (12),
    // so the gesture never latches and the pane stays closed.
    touchSwipe(main, 12, 18);
    expect(main).not.toHaveAttribute('data-mobile-channels-open', 'true');
  });

  it('lets a vertical-dominant drag fall through to native scroll', () => {
    setMobileMatch(true);
    window.history.pushState({}, '', '/channel/general');
    const { container } = renderLayout();
    const main = container.querySelector('main')!;

    // Large vertical movement with smaller horizontal travel → absY >= absX,
    // so the channel-open gesture yields to native scrolling.
    fireEvent.touchStart(main, {
      touches: [{ identifier: 1, target: main, clientX: 12, clientY: 200 }],
      targetTouches: [{ identifier: 1, target: main, clientX: 12, clientY: 200 }],
    });
    fireEvent.touchMove(main, {
      touches: [{ identifier: 1, target: main, clientX: 30, clientY: 320 }],
      targetTouches: [{ identifier: 1, target: main, clientX: 30, clientY: 320 }],
    });
    fireEvent.touchEnd(main, {
      changedTouches: [{ identifier: 1, target: main, clientX: 30, clientY: 320 }],
      targetTouches: [],
      touches: [],
    });
    expect(main).not.toHaveAttribute('data-mobile-channels-open', 'true');
  });

  it('requires a distinct left-edge swipe before moving the mobile chat view', () => {
    setMobileMatch(true);
    window.history.pushState({}, '', '/channel/general');
    const { container } = renderLayout();
    const main = container.querySelector('main')!;

    touchDrag(main, 96, 176);

    expect(main).toHaveAttribute('data-channel-dragging', 'false');
    expect(main).not.toHaveStyle({ transform: 'translate3d(80px, 0, 0)' });
    expect(screen.getByTestId('mobile-channel-sidebar')).toHaveAttribute('inert');
  });

  it('keeps the covered mobile channel pane inert', () => {
    setMobileMatch(true);
    window.history.pushState({}, '', '/channel/general');
    renderLayout();

    const pane = screen.getByTestId('mobile-channel-sidebar');
    expect(pane).not.toHaveAttribute('aria-hidden');
    expect(pane).toHaveAttribute('inert');
  });

  it('keeps the dragged mobile channel pane inert until it is fully opened', () => {
    setMobileMatch(true);
    window.history.pushState({}, '', '/channel/general');
    const { container } = renderLayout();
    const main = container.querySelector('main')!;

    touchDrag(main, 12, 92);

    const pane = screen.getByTestId('mobile-channel-sidebar');
    expect(pane).not.toHaveAttribute('aria-hidden');
    expect(pane).toHaveAttribute('inert');
  });

  it('does not reveal channels on swipe while a right sidebar is open', () => {
    setMobileMatch(true);
    window.history.pushState({}, '', '/channel/general');
    const { container } = renderLayout(<div data-mobile-right-sidebar="true">Thread</div>);
    const main = container.querySelector('main')!;

    touchSwipe(main, 12, 120);

    expect(window.location.pathname).toBe('/channel/general');
  });

  it('settles the mobile view back when the channel swipe is too short', () => {
    setMobileMatch(true);
    window.history.pushState({}, '', '/channel/general');
    const { container } = renderLayout();
    const main = container.querySelector('main')!;

    touchSwipe(main, 12, 50);

    expect(main).toHaveAttribute('data-mobile-channels-open', 'false');
    expect(screen.getByTestId('mobile-channel-sidebar')).toHaveAttribute('inert');
  });

  it('does not reveal channels on a right-to-left touch swipe', () => {
    setMobileMatch(true);
    window.history.pushState({}, '', '/channel/general');
    const { container } = renderLayout();
    const main = container.querySelector('main')!;

    touchSwipe(main, 120, 12);

    expect(main).toHaveAttribute('data-mobile-channels-open', 'false');
    expect(window.location.pathname).toBe('/channel/general');
  });

  it('does not reveal channels when the swipe starts inside a right sidebar', () => {
    setMobileMatch(true);
    window.history.pushState({}, '', '/channel/general');
    const { container } = renderLayout(<div data-mobile-right-sidebar="true">Thread</div>);
    const sidebar = screen.getByText('Thread');

    touchSwipe(sidebar, 12, 120);

    expect(window.location.pathname).toBe('/channel/general');
    expect(container.querySelector('[data-mobile-right-sidebar="true"]')).toBeInTheDocument();
  });

  it('ignores desktop mouse drags for mobile channel swipe navigation', () => {
    window.history.pushState({}, '', '/channel/general');
    const { container } = renderLayout();
    const main = container.querySelector('main')!;

    fireEvent.mouseDown(main, { clientX: 12, clientY: 200 });
    fireEvent.mouseUp(main, { clientX: 120, clientY: 210 });

    expect(window.location.pathname).toBe('/channel/general');
  });

  it('does not render a mobile side-over overlay', () => {
    const { container } = renderLayout();

    expect(container.querySelector('.bg-black\\/50')).toBeNull();
  });
});
