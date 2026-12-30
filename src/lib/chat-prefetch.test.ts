import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { InfiniteQueryObserver, QueryClient } from '@tanstack/react-query';
import {
  CHATS_AHEAD,
  CHATS_AHEAD_PHONE,
  likelyNextChats,
  mayPrefetch,
  prefetchChat,
  prefetchChats,
  prefetchLikelyNext,
  prefetchLink,
  splitPath,
  type ChatRef,
} from './chat-prefetch';
import { channelBySlugQuery, messagesQuery, type ChatKind, type MessageInfiniteData } from './chat-queries';
import { conversationQuery } from './conversation-query';
import { pageLoaders } from './page-loaders';
import { queryKeys } from './query-keys';
import { noteArrival } from './tail-loads';
import { markMessageDeletedInCache, updateMessageInCache } from '@/hooks/useMessages';
import type { Message, UserChannel, UserConversation } from '@/types';

vi.mock('@/lib/api', () => ({ apiFetch: vi.fn() }));
import { apiFetch } from '@/lib/api';

const calls = () => vi.mocked(apiFetch).mock.calls.map(([url]) => url);
const link = (href: string) => Object.assign(document.createElement('a'), { href });
const settled = () => new Promise((resolve) => setTimeout(resolve));
let qc: QueryClient;
let items: unknown[];
// Chats the server answers with; the others it leaves out.
let known: Record<string, unknown>;
const message = (id: string, over = {}) => ({ id, authorID: 'u-2', parentID: 'ch-1', body: 'hi', createdAt: '2026-12-01T00:00:00Z', ...over }) as unknown as Message;
const page = (over = {}) => ({ items, hasMoreOlder: false, hasMoreNewer: false, newestID: 'm-1', ...over });
const PRELOAD = (channels: string, conversations = '') => `/api/v1/chats/preload?${new URLSearchParams({ channels, conversations })}`;
const shown = (kind: ChatKind, id: string) => qc.getQueryData<MessageInfiniteData>(messagesQuery(kind, id).queryKey)?.pages.flatMap((p) => p.items.map((m) => m.id));

function answer(url: string): unknown {
  if (url.includes('/chats/preload')) return { chats: Object.values(known) };
  if (url.includes('/messages')) return page();
  return url.includes('/users/') ? [{ id: 'u-2' }] : { id: 'details' };
}

beforeEach(() => {
  items = [message('m-1')];
  known = {
    'ch-1': { kind: 'channel', id: 'ch-1', channel: { id: 'ch-1', slug: 'design-review' }, messages: page({ attachments: { 'm-1': [{ id: 'a-1' }] } }) },
    'dm-1': { kind: 'conversation', id: 'dm-1', conversation: { id: 'dm-1' }, messages: page() },
  };
  qc = new QueryClient();
  qc.setQueryData(queryKeys.userChannels(), [{ channelID: 'ch-1', channelName: 'Design Review' }]);
  qc.setQueryData(queryKeys.userConversations(), [{ conversationID: 'dm-1' }]);
  vi.mocked(apiFetch).mockReset().mockImplementation(async (url) => answer(String(url)));
});
afterEach(() => vi.restoreAllMocks());

describe('prefetchChats', () => {
  it('loads details, messages, files and authors of several chats in two requests, once', async () => {
    const chats: ChatRef[] = [{ kind: 'channel', id: 'ch-1' }, { kind: 'conversation', id: 'dm-1' }];
    await prefetchChats(qc, chats);
    await prefetchChats(qc, chats);
    expect(calls()).toEqual([PRELOAD('ch-1', 'dm-1'), '/api/v1/users/batch']);
    expect(shown('channel', 'ch-1')).toEqual(['m-1']);
    expect(shown('conversation', 'dm-1')).toEqual(['m-1']);
    expect(qc.getQueryData(channelBySlugQuery('design-review').queryKey)).toEqual({ id: 'ch-1', slug: 'design-review' });
    expect(qc.getQueryData(conversationQuery('dm-1').queryKey)).toEqual({ id: 'dm-1' });
    expect(qc.getQueryData(queryKeys.attachment('a-1'))).toEqual({ id: 'a-1' });
  });

  it('adds what happens before the answer: arrivals once and newest first, edits, deletions', async () => {
    let send!: (value: unknown) => void;
    vi.mocked(apiFetch).mockImplementation((url) =>
      String(url).includes('/chats/preload') ? new Promise((resolve) => { send = resolve; }) : Promise.resolve([]),
    );
    items = [message('m-3'), message('m-1')];
    known['ch-1'] = { kind: 'channel', id: 'ch-1', channel: {}, messages: page({ newestID: 'm-3' }) };
    const loading = prefetchChats(qc, [{ kind: 'channel', id: 'ch-1' }]);
    await settled();
    // Out of order, one of them already in the answer, one for another chat.
    noteArrival('ch-1', message('m-5'));
    noteArrival('ch-1', message('m-4'));
    noteArrival('ch-1', message('m-3'));
    noteArrival('ch-2', message('m-9'));
    // Changed after the server read the page.
    updateMessageInCache(qc, 'ch-1', message('m-4', { body: 'edited' }));
    markMessageDeletedInCache(qc, 'ch-1', 'm-1');
    send({ chats: Object.values(known) });
    await loading;
    expect(shown('channel', 'ch-1')).toEqual(['m-5', 'm-4', 'm-3', 'm-1']);
    const [, m4, , m1] = qc.getQueryData<MessageInfiniteData>(messagesQuery('channel', 'ch-1').queryKey)!.pages[0].items;
    expect(m4.body).toBe('edited');
    expect(m1).toMatchObject({ deleted: true, body: '' });
  });

  it('a view that opens meanwhile shares the request', async () => {
    const loading = prefetchChats(qc, [{ kind: 'channel', id: 'ch-1' }]);
    const view = new InfiniteQueryObserver(qc, messagesQuery('channel', 'ch-1'));
    const close = view.subscribe(() => {});
    await loading;
    expect(view.getCurrentResult().data?.pages[0].items).toHaveLength(1);
    expect(calls().filter((u) => String(u).includes('/messages'))).toEqual([]);
    close();
  });

  it.each([
    ['the server leaves out', () => { known = {}; }],
    ['whose request fails', () => {
      vi.mocked(apiFetch).mockImplementation(async (url) => {
        if (String(url).includes('/chats/preload')) throw new Error('offline');
        return answer(String(url));
      });
    }],
    ['whose answer has no chats in it', () => {
      vi.mocked(apiFetch).mockImplementation(async (url) => (String(url).includes('/chats/preload') ? [] : answer(String(url))));
    }],
  ])('a chat %s is asked for as usual, but only when someone looks at it', async (_what, arrange) => {
    arrange();
    await prefetchChats(qc, [{ kind: 'channel', id: 'ch-1' }]);
    expect(calls()).toEqual([PRELOAD('ch-1')]);
    expect(shown('channel', 'ch-1')).toBeUndefined();

    const loading = prefetchChats(qc, [{ kind: 'channel', id: 'ch-1' }]);
    const view = new InfiniteQueryObserver(qc, messagesQuery('channel', 'ch-1'));
    const close = view.subscribe(() => {});
    await loading;
    expect(shown('channel', 'ch-1')).toEqual(['m-1']);
    expect(calls()).toContain('/api/v1/channels/ch-1/messages?limit=50&files=1');
    close();
  });

  it.each<[ChatKind, string, readonly unknown[]]>([
    ['conversation', 'dm-1', conversationQuery('dm-1').queryKey],
    ['channel', 'ch-1', channelBySlugQuery('design-review').queryKey],
  ])('a %s whose details are in memory keeps them when loading its messages fails', async (kind, id, details) => {
    qc.setQueryData(details, { id }, { updatedAt: 1 });
    vi.mocked(apiFetch).mockRejectedValue(new Error('offline'));
    await prefetchChats(qc, [{ kind, id }]);
    // An error here would put the error page in place of the open chat.
    expect(qc.getQueryState(details)).toMatchObject({ status: 'success', error: null, data: { id } });
  });

  it('a chat left out is not asked for once the caches were emptied (signed out)', async () => {
    known = {};
    const loading = prefetchChats(qc, [{ kind: 'channel', id: 'ch-1' }]);
    qc.clear();
    await loading;
    expect(calls()).toEqual([PRELOAD('ch-1')]);
  });

  it('gives an open view its one retry', async () => {
    known = {};
    let failures = 0;
    vi.mocked(apiFetch).mockImplementation(async (url) => {
      if (String(url).includes('/messages') && failures++ === 0) throw new Error('blip');
      return answer(String(url));
    });
    qc.setDefaultOptions({ queries: { retryDelay: 0 } });
    const loading = prefetchChats(qc, [{ kind: 'channel', id: 'ch-1' }]);
    const close = new InfiniteQueryObserver(qc, messagesQuery('channel', 'ch-1')).subscribe(() => {});
    await loading;
    expect(shown('channel', 'ch-1')).toEqual(['m-1']);
    close();
  });

  it('asks about nobody for an empty chat, and files an unlisted channel under its ID', async () => {
    items = [];
    known['ch-9'] = { kind: 'channel', id: 'ch-9', channel: { id: 'ch-9' }, messages: page() };
    await prefetchChats(qc, [{ kind: 'channel', id: 'ch-9' }]);
    expect(calls()).toEqual([PRELOAD('ch-9')]);
    expect(qc.getQueryData(channelBySlugQuery('ch-9').queryKey)).toEqual({ id: 'ch-9' });
  });
});

describe('prefetchChat', () => {
  it('also loads the link previews and task cards of the newest messages', async () => {
    const link = (n: number, over = {}) => message(`m-${n}`, { body: `see https://example.com/${n}`, ...over });
    items = [
      link(1, { deleted: true }), link(2, { system: true }), link(3, { parentMessageID: 'm-9' }),
      link(4, { noUnfurl: true }), link(5, { blocks: [{ type: 'divider' }] }),
      link(6, { body: 'https://files.example.com/plan.docx' }), link(7, { body: 'no link' }),
      link(8, { body: '[task:T1|Fix|created|bug|ex]', agentRunID: 'run-1' }),
      link(9, { body: '[task:T2|Not a card|created|bug|ex]' }),
      ...Array.from({ length: 8 }, (_, i) => link(20 + i)),
    ];
    known = { 'ch-1': { kind: 'channel', id: 'ch-1', channel: {}, messages: page() } };
    qc.setQueryData(queryKeys.workspaceSettings(), { sharePointHosts: ['files.example.com'] });
    const cards = () => calls().filter((u) => /unfurl|coding-tasks/.test(String(u)));
    // Loading several chats ahead leaves the cards out; pointing at one asks for them.
    await prefetchChats(qc, [{ kind: 'channel', id: 'ch-1' }]);
    expect(cards()).toEqual([]);
    await prefetchChat(qc, 'channel', 'ch-1');
    expect(cards()).toEqual([
      '/api/v1/coding-tasks/T1',
      ...[20, 21, 22, 23].map((n) => `/api/v1/unfurl?url=${encodeURIComponent(`https://example.com/${n}`)}`),
    ]);
  });
});

describe('prefetchLink', () => {
  it('loads a channel by its ID, never by its address, which would join it', async () => {
    prefetchLink(qc, link('/channel/design-review'));
    prefetchLink(qc, link('/channel/ch-1'));
    prefetchLink(qc, link('/conversation/dm-1'));
    await settled();
    // The second link leads to the same chat, so it asks for nothing more.
    expect(calls().filter((u) => String(u).includes('preload'))).toEqual([PRELOAD('ch-1'), PRELOAD('', 'dm-1')]);
    expect(calls().filter((u) => String(u).includes('design-review'))).toEqual([]);
  });

  it.each([
    ['a channel the user is not in', '/channel/other'],
    ['a chat the user is not in', '/conversation/dm-9'],
    ['a message, which opens a window around it', '/channel/design-review#msg-m-1'],
    ['a thread', '/channel/design-review?thread=m-1'],
    ['another site', 'https://example.com/channel/design-review'],
    ['no chat at all', '/admin/bots'],
    ['the home page', '/'],
  ])('leaves a link to %s alone', async (_what, href) => {
    prefetchLink(qc, link(href));
    await settled();
    expect(calls()).toEqual([]);
  });

  it('leaves everything alone before the lists have loaded', async () => {
    const empty = new QueryClient();
    prefetchLink(empty, link('/channel/design-review'));
    prefetchLink(empty, link('/conversation/dm-1'));
    await settled();
    expect(calls()).toEqual([]);
  });

  it("loads a page's code", () => {
    const threads = vi.spyOn(pageLoaders, 'threads').mockResolvedValue({ default: () => null } as never);
    prefetchLink(qc, link('/threads'));
    expect(threads).toHaveBeenCalled();
  });
});

describe('splitPath', () => {
  it('decodes an address and survives a malformed one', () => {
    expect(splitPath('/channel/caf%C3%A9')).toEqual(['', 'channel', 'café']);
    expect(splitPath('/channel/%E0%A4%A')).toEqual(['', 'channel', '%E0%A4%A']);
  });
});

describe('likelyNextChats', () => {
  const channel = (channelID: string, over: Partial<UserChannel> = {}) => ({ channelID, channelName: channelID, ...over }) as UserChannel;
  const dm = (conversationID: string, over: Partial<UserConversation> = {}) => ({ conversationID, ...over }) as UserConversation;

  it('puts chats that alerted first, then unread ones, then favourites, then the latest', () => {
    const channels = [
      channel('recent', { lastMessageAt: '2026-12-09' }),
      channel('undated'),
      channel('favourite', { favorite: true, lastMessageAt: '2026-06-01' }),
      channel('unread-old', { unreadCount: 1, lastMessageAt: '2026-12-01' }),
      channel('unread-new', { unreadCount: 1, lastMessageAt: '2026-12-03' }),
      channel('muted', { muted: true, favorite: true }),
      channel('archived', { archived: true, unreadCount: 3 }),
    ];
    const dms = [dm('alerted', { unreadCount: 2, unreadNotifyCount: 2, updatedAt: '2026-11-01' }), dm('dm-undated')];
    const order = ['alerted', 'unread-new', 'unread-old', 'favourite', 'recent', 'undated', 'dm-undated'];
    expect(likelyNextChats(channels, dms, 9).map((c) => c.id)).toEqual(order);
    expect(likelyNextChats(channels, dms, 2)).toEqual([{ kind: 'conversation', id: 'alerted' }, { kind: 'channel', id: 'unread-new' }]);
  });

  it.each([
    ['desktop', 1400, CHATS_AHEAD],
    ['mobile', 393, CHATS_AHEAD_PHONE],
  ])('on %s loads what fits it in one request, without open or closed chats', async (_tier, width, count) => {
    vi.stubGlobal('innerWidth', width);
    qc.setQueryData(queryKeys.userChannels(), Array.from({ length: 12 }, (_, i) => channel(`c${i}`, { lastMessageAt: `2026-12-${30 - i}` })));
    qc.setQueryData(queryKeys.userConversations(), [dm('closed', { updatedAt: '2026-12-31' })]);
    qc.setQueryData(queryKeys.userState(), { hiddenConversations: ['closed'] });
    qc.setQueryData(messagesQuery('channel', 'c0').queryKey, { pages: [], pageParams: [] });
    await prefetchLikelyNext(qc);
    expect(calls()).toEqual([PRELOAD(Array.from({ length: count }, (_, i) => `c${i + 1}`).join(','))]);
    vi.unstubAllGlobals();
  });

  it.each([
    ['desktop', 1400, ['T1', 'T2']],
    ['mobile', 393, ['T1']],
  ])('on %s brings the task cards a chat opens on, which would push it up as they load', async (_tier, width, tasks) => {
    vi.stubGlobal('innerWidth', width);
    const task = (n: number) => message(`m-${n}`, { body: `[task:T${n}|Fix|created|bug|ex]`, agentRunID: 'run-1' });
    items = [task(1), message('m-a'), task(2), message('m-b'), task(3)];
    known = { 'ch-1': { kind: 'channel', id: 'ch-1', channel: {}, messages: page() } };
    qc.setQueryData(queryKeys.userConversations(), []);
    await prefetchLikelyNext(qc);
    expect(calls().filter((u) => String(u).includes('coding-tasks'))).toEqual(tasks.map((t) => `/api/v1/coding-tasks/${t}`));
    vi.unstubAllGlobals();
  });

  it('asks for nothing without the lists', async () => {
    await prefetchLikelyNext(new QueryClient());
    expect(calls()).toEqual([]);
  });
});

describe('mayPrefetch', () => {
  it('not for someone saving data, and not offline', () => {
    expect(mayPrefetch()).toBe(true);
    vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false);
    expect(mayPrefetch()).toBe(false);
    vi.restoreAllMocks();
    vi.stubGlobal('navigator', { onLine: true, connection: { saveData: true } });
    expect(mayPrefetch()).toBe(false);
    vi.unstubAllGlobals();
  });
});
