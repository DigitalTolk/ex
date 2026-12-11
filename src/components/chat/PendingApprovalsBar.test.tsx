// PendingApprovalsBar: the app-wide strip that keeps an agent approval
// waiting on the signed-in user in sight from any chat other than the one on
// screen. Driven through the real approvals store (onRunApproval, the same
// entry the run.approval event uses) and the real decideApproval, with only
// the network, the signed-in user and the toast replaced.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { PendingApprovalsBar } from '@/components/chat/PendingApprovalsBar';
import { onRunApproval, resetAgentApprovalsSessionState } from '@/stores/agent-approvals';
import { setActiveParent } from '@/stores/active-parent';
import { deliverFrame, wsHandlers } from '@/test/ws-frames';

type ApiInit = { method?: string; body?: string };

const mockApiFetch = vi.fn<(path: string, init?: ApiInit) => Promise<unknown>>();
vi.mock('@/lib/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/api')>()),
  apiFetch: (path: string, init?: ApiInit) => mockApiFetch(path, init),
}));

let mockUser: { id: string } | null = { id: 'u-me' };
vi.mock('@/context/AuthContext', () => ({
  useAuth: () => ({ user: mockUser }),
}));

const mockToast = vi.fn();
vi.mock('@/lib/toast', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/toast')>()),
  showToast: (...args: unknown[]) => mockToast(...args),
}));

// A pending permission gate addressed to the signed-in user, in a channel.
function frame(extra: Record<string, unknown> = {}) {
  return {
    approvalID: 'ap-1',
    runID: 'run-1',
    agentID: 'ag-1',
    invokerID: 'u-me',
    agentName: 'gg',
    parentID: 'ch-7',
    parentType: 'channel',
    state: 'pending',
    summary: 'Run git push',
    ...extra,
  };
}

function seed(extra: Record<string, unknown> = {}) {
  act(() => onRunApproval(frame(extra)));
}

function renderBar(channels: { channelID: string; channelName: string }[] | null = [
  { channelID: 'ch-0', channelName: 'random' },
  { channelID: 'ch-7', channelName: 'General Stuff' },
]) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  if (channels) qc.setQueryData(['userChannels'], channels);
  return render(
    <QueryClientProvider client={qc}>
      <PendingApprovalsBar />
    </QueryClientProvider>,
  );
}

const rows = () => screen.queryAllByTestId('pending-approval');

beforeEach(() => {
  mockUser = { id: 'u-me' };
  mockApiFetch.mockReset();
  mockApiFetch.mockResolvedValue({});
  mockToast.mockReset();
  window.history.replaceState(null, '', '/');
});

afterEach(() => {
  // The approvals store is module-global: drop its entries (and their sweep
  // timer) so one test's gate can't show up in the next.
  act(() => resetAgentApprovalsSessionState());
  vi.useRealTimers();
  window.history.replaceState(null, '', '/');
});

describe('PendingApprovalsBar: when it shows', () => {
  it('renders nothing while no approval waits', () => {
    const { container } = renderBar();
    expect(container).toBeEmptyDOMElement();
  });

  it('renders nothing for approvals waiting on someone else', () => {
    seed({ invokerID: 'u-other' });
    const { container } = renderBar();
    expect(container).toBeEmptyDOMElement();
  });

  it('renders nothing while signed out, even for an approval with no invoker', () => {
    mockUser = null;
    seed({ invokerID: '' });
    const { container } = renderBar();
    expect(container).toBeEmptyDOMElement();
  });

  it('leaves the chat on screen to its own card, and shows the others', () => {
    act(() => setActiveParent({ kind: 'channel', id: 'ch-7' }));
    seed();
    const { container } = renderBar();
    expect(container).toBeEmptyDOMElement();

    seed({ approvalID: 'ap-2', parentID: 'dm-9', parentType: 'conversation', summary: 'Read the wiki' });
    expect(rows()).toHaveLength(1);
    expect(rows()[0]).toHaveTextContent('gg needs your approval: Read the wiki');
    expect(screen.getByRole('region', { name: 'Agents waiting on you' })).toBe(screen.getByTestId('pending-approvals-bar'));
  });
});

describe('PendingApprovalsBar: row text', () => {
  it('a permission gate asks for approval, with a hand and Approve / Deny / Open', () => {
    seed();
    renderBar();
    const [row] = rows();
    expect(row).toHaveTextContent('gg needs your approval: Run git push');
    expect(row.querySelector('svg.lucide-hand')).not.toBeNull();
    expect(row.querySelector('svg.lucide-circle-question-mark')).toBeNull();
    expect(within(row).getByRole('button', { name: 'Approve' })).toBeEnabled();
    expect(within(row).getByRole('button', { name: 'Deny' })).toBeEnabled();
    expect(within(row).getByRole('button', { name: 'Open' })).toBeInTheDocument();
    expect(within(row).queryByRole('button', { name: 'Answer' })).toBeNull();
  });

  it('an empty options list is still a permission gate', () => {
    seed({ options: [] });
    renderBar();
    expect(rows()[0]).toHaveTextContent('gg needs your approval');
    expect(within(rows()[0]).getByRole('button', { name: 'Approve' })).toBeInTheDocument();
  });

  it('a question is asked, not approved: only Answer, with a question mark', () => {
    seed({ options: ['Staging', 'Production'], summary: 'Which environment?' });
    renderBar();
    const [row] = rows();
    expect(row).toHaveTextContent('gg is asking you: Which environment?');
    expect(row.querySelector('svg.lucide-circle-question-mark')).not.toBeNull();
    expect(row.querySelector('svg.lucide-hand')).toBeNull();
    expect(within(row).queryByRole('button', { name: 'Approve' })).toBeNull();
    expect(within(row).queryByRole('button', { name: 'Deny' })).toBeNull();
    expect(within(row).getByRole('button', { name: 'Answer' })).toBeInTheDocument();
  });

  it('a draft reply is asked too: it needs its full card to edit and send', () => {
    seed({ replyText: 'Thanks, merged!', summary: 'Reply to Alice' });
    renderBar();
    const [row] = rows();
    expect(row).toHaveTextContent('gg is asking you: Reply to Alice');
    expect(within(row).queryByRole('button', { name: 'Approve' })).toBeNull();
    expect(within(row).getByRole('button', { name: 'Answer' })).toBeInTheDocument();
  });

  it('falls back to "An agent" and drops the colon when the frame names neither', () => {
    seed({ agentName: '', summary: '' });
    renderBar();
    const [row] = rows();
    expect(row.textContent).toBe('An agent needs your approvalApproveDenyOpen');
    expect(row.querySelector('span[title]')).toHaveAttribute('title', '');
  });

  it('shows no countdown and no expiry without a deadline', () => {
    seed();
    renderBar();
    expect(screen.queryByTestId('pending-approval-countdown')).toBeNull();
    expect(rows()[0]).not.toHaveTextContent('Expires at');
  });

  it('shows no countdown and no expiry for an unparseable deadline', () => {
    seed({ deadline: 'not-a-date' });
    renderBar();
    expect(screen.queryByTestId('pending-approval-countdown')).toBeNull();
    expect(rows()[0]).not.toHaveTextContent('Expires at');
  });
});

describe('PendingApprovalsBar: countdown', () => {
  const T0 = new Date('2030-03-04T10:00:00Z').getTime();

  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(T0);
  });

  it('counts down once a second, hidden from screen readers, who get the expiry time', () => {
    const deadline = new Date(T0 + 65_000).toISOString();
    seed({ deadline });
    renderBar();
    const countdown = screen.getByTestId('pending-approval-countdown');
    expect(countdown).toHaveTextContent('1:05 left');
    expect(countdown).toHaveAttribute('aria-hidden', 'true');
    const at = new Date(T0 + 65_000).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
    const sr = rows()[0].querySelector('.sr-only');
    expect(sr).toHaveTextContent(`. Expires at ${at}.`);

    act(() => vi.advanceTimersByTime(1000));
    expect(countdown).toHaveTextContent('1:04 left');
    act(() => vi.advanceTimersByTime(55_000));
    expect(countdown).toHaveTextContent('0:09 left');
  });

  it('rounds a part second up and stops at 0:00 once the deadline passes', () => {
    seed({ deadline: new Date(T0 + 1_500).toISOString() });
    renderBar();
    const countdown = screen.getByTestId('pending-approval-countdown');
    expect(countdown).toHaveTextContent('0:02 left');
    act(() => vi.advanceTimersByTime(1000));
    expect(countdown).toHaveTextContent('0:01 left');
    // Past the deadline, but before the store's sweep drops the card.
    act(() => vi.advanceTimersByTime(5000));
    expect(countdown).toHaveTextContent('0:00 left');
  });

  it('starts ticking only when something waits, catching up at once', () => {
    // Nothing waits yet: the bar keeps no timer of its own (the store and
    // the query cache may hold theirs, counted out here).
    seed({ invokerID: 'u-other' });
    renderBar();
    act(() => vi.advanceTimersByTime(0));
    expect(screen.queryByTestId('pending-approvals-bar')).toBeNull();
    const base = vi.getTimerCount();

    // Ten idle minutes pass with no tick; then a gate arrives.
    vi.setSystemTime(T0 + 10 * 60_000);
    seed({ approvalID: 'ap-2', deadline: new Date(T0 + 11 * 60_000).toISOString() });
    // The first frame still reads the old clock...
    expect(screen.getByTestId('pending-approval-countdown')).toHaveTextContent('11:00 left');
    // ...and catches up at once, not a second later.
    act(() => vi.advanceTimersByTime(0));
    expect(screen.getByTestId('pending-approval-countdown')).toHaveTextContent('1:00 left');
    expect(vi.getTimerCount()).toBe(base + 1);
  });

  it('stops the interval once nothing waits, and on unmount', () => {
    // The gate's chat is on screen: the store holds the gate (and its
    // sweep), the bar shows nothing and keeps no timer.
    act(() => setActiveParent({ kind: 'channel', id: 'ch-7' }));
    seed({ deadline: new Date(T0 + 120_000).toISOString() });
    const { unmount } = renderBar();
    act(() => vi.advanceTimersByTime(0));
    expect(screen.queryByTestId('pending-approvals-bar')).toBeNull();
    const idle = vi.getTimerCount();

    // Elsewhere, the bar ticks once a second.
    act(() => setActiveParent(null));
    act(() => vi.advanceTimersByTime(0));
    expect(screen.getByTestId('pending-approvals-bar')).toBeInTheDocument();
    expect(vi.getTimerCount()).toBe(idle + 1);

    // Back on the gate's chat: the bar steps aside and the tick stops.
    act(() => setActiveParent({ kind: 'channel', id: 'ch-7' }));
    expect(screen.queryByTestId('pending-approvals-bar')).toBeNull();
    expect(vi.getTimerCount()).toBe(idle);

    act(() => setActiveParent(null));
    act(() => vi.advanceTimersByTime(0));
    expect(vi.getTimerCount()).toBe(idle + 1);
    unmount();
    expect(vi.getTimerCount()).toBe(idle);
  });
});

describe('PendingApprovalsBar: answering', () => {
  it('Approve sends the verdict, holds the buttons while it is on its way, and the row goes', async () => {
    let land!: () => void;
    mockApiFetch.mockImplementation(() => new Promise((resolve) => (land = () => resolve({}))));
    seed();
    renderBar();
    fireEvent.click(screen.getByRole('button', { name: 'Approve' }));
    expect(mockApiFetch).toHaveBeenCalledWith('/api/v1/runs/run-1/approvals/ap-1', {
      method: 'POST',
      body: JSON.stringify({ approve: true }),
    });
    expect(screen.getByRole('button', { name: 'Approve' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Deny' })).toBeDisabled();
    land();
    await waitFor(() => expect(screen.queryByTestId('pending-approvals-bar')).toBeNull());
    expect(mockToast).not.toHaveBeenCalled();
  });

  it('Deny sends a denial and the row goes', async () => {
    seed();
    renderBar();
    fireEvent.click(screen.getByRole('button', { name: 'Deny' }));
    await waitFor(() => expect(screen.queryByTestId('pending-approvals-bar')).toBeNull());
    expect(mockApiFetch).toHaveBeenCalledWith('/api/v1/runs/run-1/approvals/ap-1', {
      method: 'POST',
      body: JSON.stringify({ approve: false }),
    });
  });

  it('a verdict that does not land says so and keeps the row to try again', async () => {
    mockApiFetch.mockRejectedValue(new Error('network down'));
    seed();
    renderBar();
    fireEvent.click(screen.getByRole('button', { name: 'Approve' }));
    await waitFor(() => expect(mockToast).toHaveBeenCalledWith("Couldn't send your answer. Try again.", 'error'));
    expect(rows()).toHaveLength(1);
    expect(screen.getByRole('button', { name: 'Approve' })).toBeEnabled();
    expect(screen.getByRole('button', { name: 'Deny' })).toBeEnabled();
  });
});

describe('PendingApprovalsBar: opening the chat', () => {
  it('Open goes to the channel by the slug in the cached channel list', () => {
    seed();
    renderBar();
    fireEvent.click(screen.getByRole('button', { name: 'Open' }));
    expect(window.location.pathname).toBe('/channel/general-stuff');
  });

  it('Answer goes to the conversation', () => {
    seed({ parentID: 'dm-9', parentType: 'conversation', options: ['Yes', 'No'] });
    renderBar();
    fireEvent.click(screen.getByRole('button', { name: 'Answer' }));
    expect(window.location.pathname).toBe('/conversation/dm-9');
  });

  it('does nothing when the channel is not in the cached list', () => {
    seed({ parentID: 'ch-unknown' });
    renderBar();
    fireEvent.click(screen.getByRole('button', { name: 'Open' }));
    expect(window.location.pathname).toBe('/');
  });

  it('does nothing before the channel list has loaded', () => {
    seed();
    renderBar(null);
    fireEvent.click(screen.getByRole('button', { name: 'Open' }));
    expect(window.location.pathname).toBe('/');
  });
});

describe('PendingApprovalsBar: several waiting', () => {
  it('shows the soonest first with "+N more", and expands and collapses the rest', () => {
    const soon = new Date(Date.now() + 60_000).toISOString();
    const later = new Date(Date.now() + 5 * 60_000).toISOString();
    seed({ approvalID: 'ap-b', summary: 'No deadline' });
    seed({ approvalID: 'ap-c', parentID: 'dm-9', parentType: 'conversation', summary: 'Later', deadline: later });
    seed({ approvalID: 'ap-a', summary: 'Soonest', deadline: soon });
    renderBar();

    expect(rows()).toHaveLength(1);
    expect(rows()[0]).toHaveTextContent('Soonest');
    const more = screen.getByRole('button', { name: '+2 more' });
    expect(more).toHaveAttribute('aria-expanded', 'false');

    fireEvent.click(more);
    expect(rows().map((r) => r.querySelector('span[title]')?.getAttribute('title'))).toEqual(['Soonest', 'Later', 'No deadline']);
    const less = screen.getByRole('button', { name: 'Show less' });
    expect(less).toHaveAttribute('aria-expanded', 'true');
    // Only the first row carries the toggle.
    expect(within(rows()[0]).getByTestId('pending-approval-more')).toBe(less);
    expect(screen.getAllByTestId('pending-approval-more')).toHaveLength(1);

    fireEvent.click(less);
    expect(rows()).toHaveLength(1);
    expect(screen.getByRole('button', { name: '+2 more' })).toHaveAttribute('aria-expanded', 'false');
  });

  it('a single waiting approval has no toggle', () => {
    seed();
    renderBar();
    expect(screen.queryByTestId('pending-approval-more')).toBeNull();
  });
});

describe('PendingApprovalsBar: flow', () => {
  it('a gate raised in another chat shows up, is approved from the bar, and goes', async () => {
    // The user is reading ~random when an agent in ~general-stuff asks.
    act(() => setActiveParent({ kind: 'channel', id: 'ch-0' }));
    renderBar();
    expect(screen.queryByTestId('pending-approvals-bar')).toBeNull();

    const opts = { handlers: wsHandlers({ 'run.approval': onRunApproval }) };
    act(() => deliverFrame(opts, 'run.approval', frame({ summary: 'Deploy to staging' })));

    const bar = await screen.findByRole('region', { name: 'Agents waiting on you' });
    expect(within(bar).getByTestId('pending-approval')).toHaveTextContent('gg needs your approval: Deploy to staging');

    fireEvent.click(within(bar).getByRole('button', { name: 'Approve' }));
    await waitFor(() => expect(screen.queryByRole('region', { name: 'Agents waiting on you' })).toBeNull());
    expect(mockApiFetch).toHaveBeenCalledWith('/api/v1/runs/run-1/approvals/ap-1', {
      method: 'POST',
      body: JSON.stringify({ approve: true }),
    });

    // The server's settle frame that follows changes nothing.
    act(() => deliverFrame(opts, 'run.approval', frame({ state: 'approved' })));
    expect(screen.queryByTestId('pending-approvals-bar')).toBeNull();
  });
});
