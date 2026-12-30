import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { CHATS_KEPT } from '@/lib/chat-memory';
import { CHATS_AHEAD } from '@/lib/chat-prefetch';
import { HOVER_INTENT_MS, IDLE_PREFETCH_MS, PrefetchAhead, TOUCH_INTENT_MS } from './usePrefetchAhead';
import { queryKeys } from '@/lib/query-keys';

vi.mock('@/lib/api', () => ({ apiFetch: vi.fn() }));
vi.mock('@/lib/page-loaders', () => ({ preloadPage: vi.fn() }));
import { apiFetch } from '@/lib/api';
import { preloadPage } from '@/lib/page-loaders';

const loaded = () =>
  vi.mocked(apiFetch).mock.calls.flatMap(([url]) => new URLSearchParams(/preload\?(.*)/.exec(String(url))?.[1]).get('channels')?.split(',') ?? []);
const wait = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

let channels: { channelID: string; channelName: string; unreadCount?: number }[] | undefined;

function show() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  if (channels) {
    qc.setQueryData(queryKeys.userChannels(), channels);
    qc.setQueryData(queryKeys.userConversations(), []);
  }
  const ui = (
    <QueryClientProvider client={qc}>
      <PrefetchAhead />
      <a href="/channel/one"><span>One</span></a>
      <a href="/channel/two">Two</a>
      <p>Text</p>
    </QueryClientProvider>
  );
  return { qc, ...render(ui) };
}

beforeEach(() => {
  vi.useFakeTimers();
  channels = [{ channelID: 'ch-1', channelName: 'one' }, { channelID: 'ch-2', channelName: 'two' }];
  vi.mocked(preloadPage).mockClear();
  vi.mocked(apiFetch).mockReset().mockImplementation(async (url) =>
    String(url).includes('preload') ? { chats: [] } : [],
  );
});
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

const over = (el: Element | Document, pointerType = 'mouse') => fireEvent.pointerOver(el, { pointerType });
const down = (el: Element, pointerType = 'mouse') => fireEvent.pointerDown(el, { pointerType });

describe('loading what a link leads to', () => {
  it('waits for the mouse to rest on it', async () => {
    show();
    over(screen.getByText('One'));
    await wait(HOVER_INTENT_MS - 1);
    // Moving within the same link doesn't start over.
    over(screen.getByText('One').parentElement!);
    expect(loaded()).toEqual([]);
    await wait(1);
    expect(loaded()).toEqual(['ch-1']);
  });

  it('does nothing for links the mouse only passes', async () => {
    show();
    over(screen.getByText('One'));
    await wait(HOVER_INTENT_MS - 1);
    over(screen.getByText('Two'));
    await wait(HOVER_INTENT_MS - 1);
    over(screen.getByText('Text'));
    over(document);
    await wait(HOVER_INTENT_MS);
    expect(loaded()).toEqual([]);
  });

  it('loads at once on a press', async () => {
    show();
    down(screen.getByText('Two'));
    down(screen.getByText('Text'));
    await wait(0);
    expect(loaded()).toEqual(['ch-2']);
  });

  it('waits for a finger to stay, and a scroll cancels it', async () => {
    show();
    over(screen.getByText('One'), 'touch');
    down(screen.getByText('One'), 'touch');
    fireEvent.pointerCancel(screen.getByText('One'));
    await wait(TOUCH_INTENT_MS);
    expect(loaded()).toEqual([]);
    down(screen.getByText('One'), 'touch');
    await wait(TOUCH_INTENT_MS);
    expect(loaded()).toEqual(['ch-1']);
  });

  it('stops with the app', async () => {
    const { unmount } = show();
    over(screen.getByText('One'));
    unmount();
    await wait(IDLE_PREFETCH_MS);
    expect(loaded()).toEqual([]);
  });

  it('loads nothing ahead while offline', async () => {
    channels = [{ channelID: 'ch-1', channelName: 'one', unreadCount: 2 }];
    vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false);
    show();
    down(screen.getByText('One'));
    await wait(IDLE_PREFETCH_MS);
    expect(loaded()).toEqual([]);
    expect(preloadPage).not.toHaveBeenCalled();
  });
});

describe('loading the likely next chats', () => {
  it('loads the likely next chats and the main pages once the first screen has settled', async () => {
    channels = Array.from({ length: CHATS_AHEAD + 2 }, (_, i) => ({ channelID: `ch-${i}`, channelName: `c${i}`, unreadCount: 1 }));
    show();
    await wait(IDLE_PREFETCH_MS - 1);
    expect(loaded()).toEqual([]);
    await wait(1);
    expect(loaded()).toEqual(channels.slice(0, CHATS_AHEAD).map((c) => c.channelID));
    expect(vi.mocked(preloadPage).mock.calls.map(([p]) => p)).toEqual(['/threads', '/drafts', '/directory', '/activity']);
  });

  it('waits for the lists', async () => {
    channels = undefined;
    vi.mocked(apiFetch).mockImplementation(() => new Promise(() => {}));
    show();
    await wait(IDLE_PREFETCH_MS);
    expect(preloadPage).not.toHaveBeenCalled();
  });

  it('manages with lists that were cleared meanwhile', async () => {
    const { qc } = show();
    await wait(IDLE_PREFETCH_MS - 1);
    vi.spyOn(qc, 'getQueryData').mockReturnValue(undefined);
    await wait(1);
    expect(loaded()).toEqual([]);
    expect(preloadPage).toHaveBeenCalled();
  });

  it('lets go of the chats left longest ago', async () => {
    const { qc } = show();
    for (let i = 0; i < CHATS_KEPT + 5; i++) qc.setQueryData(queryKeys.channelMessages(`old-${i}`), { pages: [], pageParams: [] });
    await wait(1000);
    const kept = qc.getQueryCache().findAll({ queryKey: ['channelMessages'] }).map((q) => q.queryKey[1]);
    expect(kept).not.toContain('old-0');
    expect(kept).toContain(`old-${CHATS_KEPT + 4}`);
  });
});
