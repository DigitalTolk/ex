import { describe, expect, it, vi, beforeEach } from 'vitest';
import { render } from 'vitest-browser-react';
import { page } from 'vitest/browser';
import { BrowserRouter } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { UserHoverCard } from './UserHoverCard';

// Browser coverage for UserHoverCard — exercises trigger render,
// open-on-click (mobile) / hover (desktop), inline status display.

const apiFetchMock = vi.hoisted(() => vi.fn());
vi.mock('@/lib/api', () => ({
  apiFetch: (...args: unknown[]) => apiFetchMock(...args),
}));

const showToastMock = vi.hoisted(() => vi.fn());
vi.mock('@/lib/toast', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/toast')>()),
  showToast: (...args: unknown[]) => showToastMock(...args),
}));

beforeEach(() => {
  apiFetchMock.mockReset();
  apiFetchMock.mockResolvedValue({
    id: 'u-1',
    displayName: 'Alice',
    avatarURL: undefined,
    status: 'active',
    userStatus: undefined,
  });
});

import { usePresenceStore } from '@/stores/presence';

// The hover card reads presence via the per-user store selector now —
// seed the real store instead of mocking the context.
usePresenceStore.setState({ online: new Set<string>(['u-2']) });

function Wrap({ children }: { children: React.ReactNode }) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return (
    <QueryClientProvider client={qc}>
      <BrowserRouter>{children}</BrowserRouter>
    </QueryClientProvider>
  );
}

describe('UserHoverCard browser', () => {
  it('asks for the person by an encoded ID, so an ID can never reach another API path', async () => {
    await render(
      <Wrap>
        <UserHoverCard userId="../admin/settings?x=1" displayName="Alice">
          <span data-testid="odd-id-trigger">Alice</span>
        </UserHoverCard>
      </Wrap>,
    );
    (document.querySelector('[data-testid="odd-id-trigger"]') as HTMLElement).click();
    await expect.poll(() => apiFetchMock.mock.calls.map((c) => c[0])).toContain('/api/v1/users/..%2Fadmin%2Fsettings%3Fx%3D1');
    expect(apiFetchMock.mock.calls.map((c) => c[0])).not.toContain('/api/v1/users/../admin/settings?x=1');
  });

  it('renders the trigger children only when closed', async () => {
    const screen = await render(
      <Wrap>
        <UserHoverCard userId="u-1" displayName="Alice">
          <span>Alice</span>
        </UserHoverCard>
      </Wrap>,
    );
    await expect.element(screen.getByText('Alice')).toBeVisible();
  });

  it('renders the trigger inside a clickable span', async () => {
    await render(
      <Wrap>
        <UserHoverCard userId="u-1" displayName="Alice">
          <span data-testid="user-trigger">Alice</span>
        </UserHoverCard>
      </Wrap>,
    );
    // The trigger span wraps the children; just confirm the structure.
    const wrapper = document.querySelector('[data-testid="user-trigger"]');
    expect(wrapper).not.toBeNull();
    // Trigger's parent is the UserHoverCard's wrapping <span>.
    expect(wrapper!.parentElement?.tagName).toBe('SPAN');
  });

  it('shows the inline status indicator when showInlineStatus and userStatus are set', async () => {
    await render(
      <Wrap>
        <UserHoverCard
          userId="u-1"
          displayName="Alice"
          userStatus={{ emoji: ':wave:', text: 'around', clearAt: '' }}
          showInlineStatus={true}
        >
          <span>Alice</span>
        </UserHoverCard>
      </Wrap>,
    );
    // The inline status component renders inside the trigger.
    const indicator = document.querySelector('[aria-label*="around"], [title*="around"]');
    expect(indicator).not.toBeNull();
  });

  it('respects online prop override', async () => {
    await render(
      <Wrap>
        <UserHoverCard userId="u-1" displayName="Alice" online={true}>
          <span data-testid="online-trigger">Alice</span>
        </UserHoverCard>
      </Wrap>,
    );
    const trigger = document.querySelector('[data-testid="online-trigger"]');
    expect(trigger).not.toBeNull();
  });

  it('renders the rich profile (email + timezone + inactive) when the card is opened', async () => {
    apiFetchMock.mockResolvedValue({
      id: 'u-1',
      displayName: 'Alice',
      email: 'alice@example.com',
      timeZone: 'Asia/Tokyo',
      status: 'inactive',
      userStatus: undefined,
    });
    await render(
      <Wrap>
        <UserHoverCard userId="u-1" displayName="Alice">
          <span data-testid="rich-trigger">Alice</span>
        </UserHoverCard>
      </Wrap>,
    );
    // Open the card (the wrapping span's onClick toggles it).
    (document.querySelector('[data-testid="rich-trigger"]') as HTMLElement).click();
    await expect.element(page.getByText('alice@example.com')).toBeVisible();
    // The valid timezone surfaces its city name (Tokyo).
    expect(document.body.textContent).toMatch(/Tokyo/);
  });

  it('shows phone (as a tel: link) and manager rows when the directory synced them', async () => {
    apiFetchMock.mockResolvedValue({
      id: 'u-1',
      displayName: 'Alice',
      email: 'alice@example.com',
      phone: '+46 70 123 45 67',
      manager: { displayName: 'Boss Person', email: 'boss@example.com', userID: 'u-9' },
      status: 'active',
      userStatus: undefined,
    });
    await render(
      <Wrap>
        <UserHoverCard userId="u-1" displayName="Alice">
          <span data-testid="directory-trigger">Alice</span>
        </UserHoverCard>
      </Wrap>,
    );
    (document.querySelector('[data-testid="directory-trigger"]') as HTMLElement).click();
    await expect.element(page.getByText('+46 70 123 45 67')).toBeVisible();
    const tel = document.querySelector('a[href="tel:+46 70 123 45 67"]');
    expect(tel).not.toBeNull();
    expect(document.body.textContent).toContain('Manager');
    expect(document.body.textContent).toContain('Boss Person');
  });

  it('orders rows as contact info (Email, Phone, Department, Manager) then the time group — matching the Directory page', async () => {
    apiFetchMock.mockResolvedValue({
      id: 'u-1',
      displayName: 'Alice',
      email: 'alice@example.com',
      phone: '+46 70 123 45 67',
      department: 'Engineering',
      manager: { displayName: 'Boss Person' },
      timeZone: 'Asia/Tokyo',
      lastSeenAt: '2026-07-13T10:00:00Z',
      status: 'active',
      userStatus: undefined,
    });
    await render(
      <Wrap>
        <UserHoverCard userId="u-1" displayName="Alice">
          <span data-testid="order-trigger">Alice</span>
        </UserHoverCard>
      </Wrap>,
    );
    (document.querySelector('[data-testid="order-trigger"]') as HTMLElement).click();
    await expect.element(page.getByText('Boss Person')).toBeVisible();
    const labels = Array.from(document.querySelectorAll('dl dt')).map((d) => d.textContent);
    expect(labels).toEqual(['Email', 'Phone', 'Department', 'Manager', 'Local time', 'Timezone', 'Last seen']);
    expect(document.querySelector('[data-testid="hover-card-department"]')!.textContent).toBe('Engineering');
  });

  it('omits the phone and manager rows when the directory attributes are absent', async () => {
    apiFetchMock.mockResolvedValue({
      id: 'u-1',
      displayName: 'Alice',
      email: 'alice@example.com',
      status: 'active',
      userStatus: undefined,
    });
    await render(
      <Wrap>
        <UserHoverCard userId="u-1" displayName="Alice">
          <span data-testid="nodir-trigger">Alice</span>
        </UserHoverCard>
      </Wrap>,
    );
    (document.querySelector('[data-testid="nodir-trigger"]') as HTMLElement).click();
    await expect.element(page.getByText('alice@example.com')).toBeVisible();
    expect(document.body.textContent).not.toContain('Phone');
    expect(document.body.textContent).not.toContain('Manager');
  });

  it('dismisses the open card with Escape (PopoverPortal onDismiss closes it)', async () => {
    apiFetchMock.mockResolvedValue({
      id: 'u-1',
      displayName: 'Alice',
      email: 'alice@example.com',
      status: 'active',
      userStatus: undefined,
    });
    await render(
      <Wrap>
        <UserHoverCard userId="u-1" displayName="Alice">
          <span data-testid="dismiss-trigger">Alice</span>
        </UserHoverCard>
      </Wrap>,
    );
    (document.querySelector('[data-testid="dismiss-trigger"]') as HTMLElement).click();
    await expect.element(page.getByText('alice@example.com')).toBeVisible();
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await expect.element(page.getByText('alice@example.com')).not.toBeInTheDocument();
  });

  it('shows an Inactive badge when the fetched user is deactivated', async () => {
    apiFetchMock.mockResolvedValue({
      id: 'u-1',
      displayName: 'Alice',
      status: 'deactivated',
      userStatus: undefined,
    });
    await render(
      <Wrap>
        <UserHoverCard userId="u-1" displayName="Alice">
          <span data-testid="inactive-trigger">Alice</span>
        </UserHoverCard>
      </Wrap>,
    );
    (document.querySelector('[data-testid="inactive-trigger"]') as HTMLElement).click();
    await expect.element(page.getByTestId('hover-status-inactive')).toHaveTextContent('Inactive');
  });

  it('starts a DM via the "Direct message" button when viewing someone else', async () => {
    apiFetchMock.mockReset();
    // Answered by path: the lazy /users fetch and the person's user groups on
    // open, then the DM create.
    apiFetchMock.mockImplementation((path: string) => {
      if (path === '/api/v1/conversations') return Promise.resolve({ id: 'conv-new', type: 'dm' });
      if (path === '/api/v1/users/u-1/usergroups') return Promise.resolve([]);
      return Promise.resolve({ id: 'u-1', displayName: 'Alice', status: 'active' });
    });
    await render(
      <Wrap>
        <UserHoverCard userId="u-1" displayName="Alice" currentUserId="u-me">
          <span data-testid="dm-trigger">Alice</span>
        </UserHoverCard>
      </Wrap>,
    );
    (document.querySelector('[data-testid="dm-trigger"]') as HTMLElement).click();
    // The card is open (not self) → the Direct message button renders.
    const dmBtn = page.getByRole('button', { name: /Direct message/ });
    await expect.element(dmBtn).toBeVisible();
    (dmBtn.element() as HTMLButtonElement).click();
    // startDM.mutate → POST /conversations → onSuccess navigates.
    await expect
      .poll(() => apiFetchMock.mock.calls.some(([url, opts]) => url === '/api/v1/conversations' && (opts as { method?: string })?.method === 'POST'))
      .toBe(true);
  });

  it('a DM that fails to open says so instead of doing nothing', async () => {
    apiFetchMock.mockReset();
    showToastMock.mockReset();
    // Answered by path: the open card also asks for the person's user groups.
    apiFetchMock.mockImplementation((path: string) => {
      if (path === '/api/v1/conversations') return Promise.reject(new Error('offline'));
      if (path === '/api/v1/users/u-1/usergroups') return Promise.resolve([]);
      return Promise.resolve({ id: 'u-1', displayName: 'Alice', status: 'active' });
    });
    await render(
      <Wrap>
        <UserHoverCard userId="u-1" displayName="Alice" currentUserId="u-me">
          <span data-testid="dm-fail-trigger">Alice</span>
        </UserHoverCard>
      </Wrap>,
    );
    (document.querySelector('[data-testid="dm-fail-trigger"]') as HTMLElement).click();
    const dmBtn = page.getByRole('button', { name: /Direct message/ });
    await expect.element(dmBtn).toBeVisible();
    (dmBtn.element() as HTMLButtonElement).click();
    await expect
      .poll(() => showToastMock.mock.calls.some(([msg]) => msg === 'Could not open the conversation — please try again.'))
      .toBe(true);
  });

  // Every row shares one label column, sized to the widest label, so values
  // line up whatever each row holds. Squads are all listed: on the last row
  // they may wrap, between handles and never inside one. The card is 320px on
  // desktop (the phone sheet is full width).
  describe('details rows', () => {
    const many = ['leadership', 'product-management', 'product-translation-bar', 'platform-engineering-and-reliability'];
    const openCard = async (squads: string[], trigger: string) => {
      apiFetchMock.mockImplementation((path: string) =>
        Promise.resolve(
          path.endsWith('/usergroups')
            ? squads.map((handle) => ({ id: `group-${handle}`, handle }))
            : { id: 'u-1', displayName: 'Alice', email: 'alice@example.com', department: 'Business Operations', lastSeenAt: '2026-07-13T10:00:00Z', status: 'active' },
        ),
      );
      await render(
        <Wrap>
          <UserHoverCard userId="u-1" displayName="Alice">
            <span data-testid={trigger}>Alice</span>
          </UserHoverCard>
        </Wrap>,
      );
      (document.querySelector(`[data-testid="${trigger}"]`) as HTMLElement).click();
      await expect.element(page.getByTestId('hover-card-usergroups')).toBeVisible();
    };
    const card = () => document.querySelector('[data-testid="popover-portal"]') as HTMLElement;
    const rects = (selector: string) => Array.from(document.querySelectorAll(selector)).map((el) => el.getBoundingClientRect());

    it('lines every label and every value up in the same two columns', async () => {
      await openCard(['eng', 'eng-dope'], 'rows-aligned');
      const labels = rects('dl dt');
      const values = rects('dl dd');
      expect(labels.length).toBeGreaterThan(2);
      expect(new Set(labels.map((r) => r.left)).size).toBe(1);
      expect(new Set(labels.map((r) => r.width)).size).toBe(1);
      expect(new Set(values.map((r) => r.left)).size).toBe(1);
      expect(new Set(values.map((r) => r.width)).size).toBe(1);
      expect(document.querySelector('[data-testid="hover-card-usergroups"]')!.previousElementSibling!.textContent).toBe('Squads');
      if (card().dataset.mobileSheet !== 'true') {
        expect(card().getBoundingClientRect().width).toBeCloseTo(320, 1);
      }
    });

    it('lists every squad, wrapping between handles and never inside one', async () => {
      await openCard(many, 'rows-squads');
      const squads = document.querySelector('[data-testid="hover-card-usergroups"]') as HTMLElement;
      expect(squads.textContent).toBe(many.map((h) => `@${h}`).join(', '));
      const handles = Array.from(squads.querySelectorAll('span'));
      expect(handles.map((h) => h.textContent)).toEqual(many.map((h) => `@${h}`));
      // Too long for one line: the row wraps, and each handle stays on one.
      const lineHeight = rects('dl dt')[0].height;
      expect(squads.getBoundingClientRect().height).toBeGreaterThan(lineHeight * 1.5);
      const lines = (el: Element) => {
        const range = document.createRange();
        range.selectNodeContents(el);
        return new Set(Array.from(range.getClientRects()).map((r) => Math.round(r.top))).size;
      };
      for (const h of handles) expect(lines(h)).toBe(1);
      // The label stays on one line beside it.
      expect(lines(squads.previousElementSibling!)).toBe(1);
    });
  });
});
