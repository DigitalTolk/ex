import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { QueryClient, QueryObserver } from '@tanstack/react-query';
import { CHATS_KEPT, CHATS_KEPT_PHONE, MESSAGES_KEPT, watchChatMemory } from './chat-memory';
import type { MessageInfiniteData } from './chat-queries';
import { queryKeys } from './query-keys';
import { currentLayoutTier } from './device';

vi.mock('./device', () => ({ currentLayoutTier: vi.fn(() => 'wide') }));

let qc: QueryClient;
let stop: () => void;
const key = (id: string) => queryKeys.channelMessages(id);
const page = (chat: string, n: number, size = 50, more = true, extra = {}) => ({
  items: Array.from({ length: size }, (_, i) => ({ id: `${chat}-${n}-${i}`, ...extra })),
  hasMoreOlder: more,
  hasMoreNewer: false,
  oldestID: `${chat}-${n}-${size - 1}`,
});
const history = (chat: string, pages: number, size = 50) =>
  ({
    pages: Array.from({ length: pages }, (_, n) => page(chat, n, size, n < pages - 1)),
    pageParams: Array.from({ length: pages }, (_, n) => (n ? { kind: 'older', cursor: `${n}` } : { kind: 'tail' })),
  }) as unknown as MessageInfiniteData;
const load = (id: string, data = history(id, 1)) => qc.setQueryData(key(id), data);
const open = (queryKey: readonly unknown[]) => new QueryObserver(qc, { queryKey, enabled: false }).subscribe(() => undefined);
const inMemory = () => qc.getQueryCache().findAll({ queryKey: ['channelMessages'] }).map((q) => q.queryKey[1]);
const pagesOf = (id: string) => qc.getQueryData<MessageInfiniteData>(key(id))!.pages.length;
const settle = () => vi.advanceTimersByTime(1000);
const ids = (from: number, to: number) => Array.from({ length: to - from }, (_, i) => `ch-${from + i}`);

beforeEach(() => {
  vi.useFakeTimers();
  vi.mocked(currentLayoutTier).mockReturnValue('wide');
  qc = new QueryClient({ defaultOptions: { queries: { gcTime: Infinity } } });
  stop = watchChatMemory(qc);
});
afterEach(() => {
  stop();
  qc.clear();
  vi.useRealTimers();
});

describe('watchChatMemory', () => {
  it.each([
    ['wide', CHATS_KEPT],
    ['mobile', CHATS_KEPT_PHONE],
  ] as const)('keeps the chats left last (%s)', (tier, kept) => {
    vi.mocked(currentLayoutTier).mockReturnValue(tier);
    ids(0, kept + 3).forEach((id) => load(id));
    // Opened and left again: now the latest, not the first to go.
    open(key('ch-0'))();
    settle();
    expect(inMemory()).toHaveLength(kept);
    expect(inMemory()).toEqual(expect.arrayContaining(['ch-0', `ch-${kept + 2}`]));
    expect(inMemory()).not.toEqual(expect.arrayContaining(['ch-1']));
  });

  it('counts the chats that were there before it', () => {
    stop();
    ids(0, CHATS_KEPT).forEach((id) => load(id));
    stop = watchChatMemory(qc);
    load('new');
    settle();
    expect(inMemory()).toHaveLength(CHATS_KEPT);
    expect(inMemory()).not.toContain('ch-0');
  });

  it('leaves alone a chat on screen, one loading, one with an unsent message, and other data', () => {
    load('open');
    const close = open(key('open'));
    void qc.fetchQuery({ queryKey: key('loading'), queryFn: () => new Promise(() => undefined) }).catch(() => undefined);
    load('unsent', { pages: [page('unsent', 0, 1, true, { pendingState: 'failed' })], pageParams: [] } as unknown as MessageInfiniteData);
    qc.setQueryData(queryKeys.channelMessages('linked', 'm-1'), history('linked', 9));
    ids(0, CHATS_KEPT + 2).forEach((id) => load(id));
    settle();
    expect(inMemory()).toHaveLength(CHATS_KEPT + 4);
    expect(inMemory()).toEqual(expect.arrayContaining(['open', 'loading', 'unsent', 'linked']));
    expect(qc.getQueryData<MessageInfiniteData>(queryKeys.channelMessages('linked', 'm-1'))!.pages).toHaveLength(9);
    close();
  });

  it('drops the members of a dropped channel, unless they are on screen', () => {
    ids(0, CHATS_KEPT + 3).forEach((id) => load(id));
    ['ch-0', 'ch-1', 'ch-9'].forEach((id) => qc.setQueryData(queryKeys.channelMembers(id), []));
    const close = open(queryKeys.channelMembers('ch-1'));
    settle();
    const left = ['ch-0', 'ch-1', 'ch-9'].filter((id) => qc.getQueryData(queryKeys.channelMembers(id)));
    expect(left).toEqual(['ch-1', 'ch-9']);
    close();
  });

  it('a chat left after scrolling back keeps its newest messages, ready to load older ones', () => {
    load('long', history('long', 9));
    const before = qc.getQueryState(key('long'))!.dataUpdatedAt;
    const close = open(key('long'));
    settle();
    expect(pagesOf('long')).toBe(9);
    close();
    settle();
    const { pages, pageParams } = qc.getQueryData<MessageInfiniteData>(key('long'))!;
    expect(pages.flatMap((p) => p.items)).toHaveLength(MESSAGES_KEPT);
    expect(pages[1]).toMatchObject({ hasMoreOlder: true, oldestID: 'long-1-49' });
    expect(pageParams).toHaveLength(2);
    expect(qc.getQueryState(key('long'))!.dataUpdatedAt).toBe(before);
  });

  it('keeps short chats and small pages whole', () => {
    load('short', history('short', 2));
    load('small', history('small', 3, 10));
    qc.getQueryCache().build(qc, { queryKey: key('empty') });
    settle();
    expect([pagesOf('short'), pagesOf('small')]).toEqual([2, 3]);
  });

  it('stops', () => {
    ids(0, CHATS_KEPT + 3).forEach((id) => load(id));
    stop();
    settle();
    expect(inMemory()).toHaveLength(CHATS_KEPT + 3);
  });
});
