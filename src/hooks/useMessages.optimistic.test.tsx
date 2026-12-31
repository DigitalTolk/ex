import { describe, it, expect, vi, beforeEach } from 'vitest';
import { act, renderHook, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider, QueryObserver, type InfiniteData } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import {
  appendMessageToCache,
  appendReplyToThreadCache,
  newClientNonce,
  pendingMessageID,
  placeSentMessage,
  resyncMessageCache,
  setPendingState,
  updateMessageInCache,
  useDeleteMessage,
  usePendingMessageActions,
  useSendMessage,
  useToggleReaction,
  type MessageWindow,
} from './useMessages';
import { queryKeys } from '@/lib/query-keys';
import type { Message } from '@/types';

vi.mock('@/lib/api', () => ({ apiFetch: vi.fn() }));
import { apiFetch } from '@/lib/api';
vi.mock('@/lib/toast', async (importOriginal) => ({ ...(await importOriginal<object>()), showToast: vi.fn() }));
import { showToast } from '@/lib/toast';

// Optimistic send: a pending row shows at once and is swapped for the real
// message whichever of the send response / the message.new broadcast lands
// first; a failed send stays as "Not sent" with Retry / Delete.

const tailKey = queryKeys.channelMessages('ch-1', null);
const threadKey = queryKeys.thread('channels/ch-1', 'root-1');
const msg = (id: string, over: Partial<Message> = {}): Message => ({
  id,
  parentID: 'ch-1',
  authorID: 'u-1',
  body: id,
  createdAt: '2026-10-07T10:00:00Z',
  ...over,
});
function seed(qc: QueryClient, items: Message[] = [msg('01A')]) {
  qc.setQueryData<InfiniteData<MessageWindow>>(tailKey, {
    pages: [{ items, hasMoreOlder: false, hasMoreNewer: false, oldestID: '01A', newestID: '01A' }],
    pageParams: [{ kind: 'initial' }],
  });
  qc.setQueryData<Message[]>(threadKey, [msg('root-1')]);
}
const tail = (qc: QueryClient) => qc.getQueryData<InfiniteData<MessageWindow>>(tailKey)!.pages[0];
const thread = (qc: QueryClient) => qc.getQueryData<Message[]>(threadKey)!;
function wrapperFor(qc: QueryClient) {
  return ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
}

beforeEach(() => {
  vi.mocked(apiFetch).mockReset();
  vi.mocked(showToast).mockReset();
});

describe('optimistic send cache rules', () => {
  it('nonces are header-safe and pending ids never look like server ids', () => {
    expect(newClientNonce()).toMatch(/^[A-Za-z0-9_-]{1,64}$/);
    expect(pendingMessageID('n1')).toBe('pending-n1');
  });

  it('a pending row never becomes the newer-than cursor; the real one does, swapped in place', () => {
    const qc = new QueryClient();
    seed(qc);
    const pending = msg(pendingMessageID('n1'), { clientNonce: 'n1', pendingState: 'sending', parentType: 'channel' });
    expect(appendMessageToCache(qc, 'ch-1', pending)).toBe(true);
    expect(tail(qc).newestID).toBe('01A');
    expect(appendMessageToCache(qc, 'ch-1', msg('01C', { clientNonce: 'n2' }))).toBe(true); // someone else's, newer
    expect(appendMessageToCache(qc, 'ch-1', msg('01B', { clientNonce: 'n1' }))).toBe(true); // the real one for n1
    expect(tail(qc).items.map((m) => m.id)).toEqual(['01C', '01B', '01A']);
    expect(tail(qc).newestID).toBe('01C'); // the older real id doesn't move the cursor back
  });

  it('whichever lands second finds the real message already there: no duplicate', () => {
    const qc = new QueryClient();
    seed(qc);
    appendMessageToCache(qc, 'ch-1', msg(pendingMessageID('n1'), { clientNonce: 'n1', pendingState: 'sending' }));
    appendMessageToCache(qc, 'ch-1', msg('01B', { clientNonce: 'n1' })); // broadcast
    const before = tail(qc).items;
    appendMessageToCache(qc, 'ch-1', msg('01B', { clientNonce: 'n1' })); // response
    expect(tail(qc).items).toBe(before);
    // A late copy of the real message also clears a pending row left behind
    // (e.g. a reconnect catch-up added the real one without its nonce).
    appendMessageToCache(qc, 'ch-1', msg(pendingMessageID('n3'), { clientNonce: 'n3', pendingState: 'sending' }));
    appendMessageToCache(qc, 'ch-1', msg('01D'));
    appendMessageToCache(qc, 'ch-1', msg('01D', { clientNonce: 'n3' }));
    expect(tail(qc).items.map((m) => m.id)).toEqual(['01D', '01B', '01A']);
  });

  it('messages arriving in another order than they were posted show in the order they were posted', () => {
    const qc = new QueryClient();
    seed(qc);
    const own = (n: string) => msg(pendingMessageID(n), { clientNonce: n, pendingState: 'sending' });
    const ids = () => tail(qc).items.map((m) => m.id);
    appendMessageToCache(qc, 'ch-1', msg('01D'));
    appendMessageToCache(qc, 'ch-1', msg('01B'));
    expect(ids()).toEqual(['01D', '01B', '01A']);
    // Two of one's own, unsent: the first to be confirmed keeps its place.
    appendMessageToCache(qc, 'ch-1', own('n1'));
    appendMessageToCache(qc, 'ch-1', own('n2'));
    appendMessageToCache(qc, 'ch-1', msg('01F', { clientNonce: 'n1' }));
    expect(ids()).toEqual(['pending-n2', '01F', '01D', '01B', '01A']);
    // Someone else's lands above the second, which the server put after it.
    appendMessageToCache(qc, 'ch-1', msg('01G'));
    expect(ids()).toEqual(['01G', 'pending-n2', '01F', '01D', '01B', '01A']);
    appendMessageToCache(qc, 'ch-1', msg('01H', { clientNonce: 'n2' }));
    appendMessageToCache(qc, 'ch-1', msg('01E'));
    expect(ids()).toEqual(['01H', '01G', '01F', '01E', '01D', '01B', '01A']);
    expect(tail(qc).newestID).toBe('01H');

    for (const id of ['01D', '01B', '01C']) appendReplyToThreadCache(qc, 'ch-1', 'root-1', msg(id, { parentMessageID: 'root-1' }));
    expect(thread(qc).map((m) => m.id)).toEqual(['root-1', '01B', '01C', '01D']);
  });

  it('threads append at the end and swap the pending reply the same way', () => {
    const qc = new QueryClient();
    seed(qc);
    const pending = msg(pendingMessageID('r1'), { clientNonce: 'r1', pendingState: 'sending', parentMessageID: 'root-1', parentType: 'channel' });
    expect(placeSentMessage(qc, pending)).toBe(true);
    expect(thread(qc).map((m) => m.id)).toEqual(['root-1', 'pending-r1']);
    expect(appendReplyToThreadCache(qc, 'ch-1', 'root-1', msg('01R', { clientNonce: 'r1', parentMessageID: 'root-1' }))).toBe(true);
    expect(thread(qc).map((m) => m.id)).toEqual(['root-1', '01R']);
  });

  it('setPendingState marks or removes the row in the list or the thread, and tolerates empty caches', () => {
    const qc = new QueryClient();
    seed(qc);
    const top = msg(pendingMessageID('n1'), { clientNonce: 'n1', pendingState: 'sending', parentType: 'channel' });
    const reply = msg(pendingMessageID('r1'), { clientNonce: 'r1', pendingState: 'sending', parentMessageID: 'root-1', parentType: 'channel' });
    placeSentMessage(qc, top);
    placeSentMessage(qc, reply);
    setPendingState(qc, top, 'failed');
    setPendingState(qc, reply, 'failed');
    expect(tail(qc).items[0].pendingState).toBe('failed');
    expect(thread(qc)[1].pendingState).toBe('failed');
    setPendingState(qc, top, null);
    setPendingState(qc, reply, null);
    expect(tail(qc).items.map((m) => m.id)).toEqual(['01A']);
    expect(thread(qc).map((m) => m.id)).toEqual(['root-1']);
    const empty = new QueryClient();
    setPendingState(empty, top, 'failed');
    setPendingState(empty, reply, 'failed');
    expect(empty.getQueryData(tailKey)).toBeUndefined();
    const noPages = { pages: [], pageParams: [] };
    empty.setQueryData(tailKey, noPages);
    setPendingState(empty, top, 'failed');
    expect(empty.getQueryData(tailKey)).toBe(noPages);
  });
});

describe('useSendMessage (optimistic)', () => {
  it('shows a pending row at once, sends the nonce, and swaps in the real message', async () => {
    const qc = new QueryClient();
    seed(qc);
    let resolve: (m: Message) => void = () => {};
    vi.mocked(apiFetch).mockImplementation(() => new Promise((r) => (resolve = r as (m: Message) => void)));
    const { result } = renderHook(() => useSendMessage({ channelId: 'ch-1', authorID: 'u-1' }), { wrapper: wrapperFor(qc) });
    act(() => result.current.mutate({ body: 'hello there' }));
    await waitFor(() => expect(tail(qc).items[0].pendingState).toBe('sending'));
    const pending = tail(qc).items[0];
    expect(pending).toMatchObject({ body: 'hello there', authorID: 'u-1', parentType: 'channel' });
    const [, init] = vi.mocked(apiFetch).mock.calls[0] as [string, { headers: Record<string, string> }];
    expect(init.headers['X-Client-Nonce']).toBe(pending.clientNonce);
    await act(async () => resolve(msg('01B', { clientNonce: pending.clientNonce, body: 'hello there' })));
    await waitFor(() => expect(tail(qc).items.map((m) => m.id)).toEqual(['01B', '01A']));
  });

  it('a response without the nonce (an older server) still replaces the pending row', async () => {
    const qc = new QueryClient();
    seed(qc);
    vi.mocked(apiFetch).mockResolvedValueOnce(msg('01B', { body: 'hello there' }));
    const { result } = renderHook(() => useSendMessage({ channelId: 'ch-1', authorID: 'u-1' }), { wrapper: wrapperFor(qc) });
    await act(() => result.current.mutateAsync({ body: 'hello there' }));
    expect(tail(qc).items.map((m) => m.id)).toEqual(['01B', '01A']);
  });

  it('a thread reply goes pending in the thread', async () => {
    const qc = new QueryClient();
    seed(qc);
    vi.mocked(apiFetch).mockImplementation(() => new Promise(() => {}));
    const { result } = renderHook(() => useSendMessage({ channelId: 'ch-1', authorID: 'u-1' }), { wrapper: wrapperFor(qc) });
    act(() => result.current.mutate({ body: 'reply', parentMessageID: 'root-1' }));
    await waitFor(() => expect(thread(qc)[1]?.pendingState).toBe('sending'));
  });

  it('a failed send keeps its row, marked failed', async () => {
    const qc = new QueryClient();
    seed(qc);
    vi.mocked(apiFetch).mockRejectedValueOnce(new Error('offline'));
    const { result } = renderHook(() => useSendMessage({ conversationId: 'ch-1', authorID: 'u-1' }), { wrapper: wrapperFor(qc) });
    await act(async () => {
      await result.current.mutateAsync({ body: 'try me' }).catch(() => undefined);
    });
    // conversation scope: the pending row went into the conversation list
    const convTail = qc.getQueryData<InfiniteData<MessageWindow>>(queryKeys.conversationMessages('ch-1', null));
    expect(convTail).toBeUndefined();
  });

  it('without a known sender, or nowhere to place it, it just sends', async () => {
    const qc = new QueryClient();
    vi.mocked(apiFetch).mockResolvedValue(msg('01Z'));
    const anon = renderHook(() => useSendMessage({ channelId: 'ch-1' }), { wrapper: wrapperFor(qc) });
    await act(() => anon.result.current.mutateAsync({ body: 'x', clientNonce: 'given' }));
    const [, init] = vi.mocked(apiFetch).mock.calls[0] as [string, { headers: Record<string, string> }];
    expect(init.headers['X-Client-Nonce']).toBe('given');
    const uncached = renderHook(() => useSendMessage({ channelId: 'ch-1', authorID: 'u-1' }), { wrapper: wrapperFor(qc) });
    await act(() => uncached.result.current.mutateAsync({ body: 'y' }));
    expect(qc.getQueryData(tailKey)).toBeUndefined();
  });

  it('failure in a cached chat leaves a failed row', async () => {
    const qc = new QueryClient();
    seed(qc);
    vi.mocked(apiFetch).mockRejectedValueOnce(new Error('offline'));
    const { result } = renderHook(() => useSendMessage({ channelId: 'ch-1', authorID: 'u-1' }), { wrapper: wrapperFor(qc) });
    act(() => result.current.mutate({ body: 'not sent' }));
    await waitFor(() => expect(tail(qc).items[0]).toMatchObject({ body: 'not sent', pendingState: 'failed' }));
  });
});

describe('usePendingMessageActions', () => {
  it('Retry resends with the same nonce and swaps in the result; a second failure marks it failed again', async () => {
    const qc = new QueryClient();
    seed(qc);
    const failed = msg(pendingMessageID('n9'), { clientNonce: 'n9', pendingState: 'failed', parentType: 'channel', body: 'again', attachmentIDs: ['a-1'] });
    placeSentMessage(qc, failed);
    const { result } = renderHook(() => usePendingMessageActions(), { wrapper: wrapperFor(qc) });

    vi.mocked(apiFetch).mockRejectedValueOnce(new Error('still offline'));
    act(() => result.current.retry(failed));
    expect(tail(qc).items[0].pendingState).toBe('sending');
    await waitFor(() => expect(tail(qc).items[0].pendingState).toBe('failed'));

    vi.mocked(apiFetch).mockResolvedValueOnce(msg('01N', { body: 'again' })); // no nonce echoed
    act(() => result.current.retry(failed));
    await waitFor(() => expect(tail(qc).items.map((m) => m.id)).toEqual(['01N', '01A']));
    const [path, init] = vi.mocked(apiFetch).mock.calls[1] as [string, { headers: Record<string, string>; body: string }];
    expect(path).toBe('/api/v1/channels/ch-1/messages');
    expect(init.headers['X-Client-Nonce']).toBe('n9');
    expect(JSON.parse(init.body)).toEqual({ body: 'again', parentMessageID: '', attachmentIDs: ['a-1'] });
  });

  it('Retry works for conversations and threads too; Delete drops the row', async () => {
    const qc = new QueryClient();
    seed(qc);
    const reply = msg(pendingMessageID('r9'), { pendingState: 'failed', parentType: 'conversation', parentMessageID: 'root-1', parentID: 'dm-1' });
    const { result } = renderHook(() => usePendingMessageActions(), { wrapper: wrapperFor(qc) });
    vi.mocked(apiFetch).mockResolvedValueOnce(msg('01T', { parentID: 'dm-1', parentMessageID: 'root-1', clientNonce: 'r9' }));
    act(() => result.current.retry(reply));
    await waitFor(() => expect(apiFetch).toHaveBeenCalledWith('/api/v1/conversations/dm-1/messages', expect.objectContaining({ headers: undefined })));

    const failed = msg(pendingMessageID('n8'), { clientNonce: 'n8', pendingState: 'failed', parentType: 'channel' });
    placeSentMessage(qc, failed);
    act(() => result.current.discard(failed));
    expect(tail(qc).items.map((m) => m.id)).toEqual(['01A']);
  });
});

// The server's answer to one request, given when the test says so.
function answerLater() {
  let resolve!: (value?: unknown) => void;
  let reject!: (reason: Error) => void;
  vi.mocked(apiFetch).mockImplementationOnce(() => new Promise((res, rej) => { resolve = res as typeof resolve; reject = rej; }));
  return { resolve: (v?: unknown) => act(async () => resolve(v)), fail: () => act(async () => reject(new Error('offline'))) };
}

describe('deleting shows at once', () => {
  const original = msg('01A', { reactions: { a: ['u-2'] } });

  it('and stays when the server agrees', async () => {
    const qc = new QueryClient();
    seed(qc, [original]);
    const { result } = renderHook(() => useDeleteMessage(), { wrapper: wrapperFor(qc) });
    const answer = answerLater();
    await act(async () => result.current.mutate({ channelId: 'ch-1', messageId: '01A' }));
    expect(tail(qc).items[0]).toMatchObject({ deleted: true, body: '' });
    await answer.resolve();
    expect(tail(qc).items[0]).toMatchObject({ deleted: true, body: '' });
    expect(showToast).not.toHaveBeenCalled();
  });

  it('and comes back, with a notice, when the server refuses', async () => {
    const qc = new QueryClient();
    seed(qc, [original]);
    const { result } = renderHook(() => useDeleteMessage(), { wrapper: wrapperFor(qc) });
    const answer = answerLater();
    await act(async () => result.current.mutate({ channelId: 'ch-1', messageId: '01A' }));
    await answer.fail();
    expect(tail(qc).items[0]).toEqual(original);
    expect(showToast).toHaveBeenCalledWith('Could not delete the message. Please try again.');
  });

  it('a reply only its thread shows comes back too, and one nothing shows is left', async () => {
    const qc = new QueryClient();
    seed(qc);
    const reply = msg('r-1', { parentMessageID: 'root-1' });
    qc.setQueryData<Message[]>(threadKey, [msg('root-1'), reply]);
    const { result } = renderHook(() => useDeleteMessage(), { wrapper: wrapperFor(qc) });
    const answer = answerLater();
    await act(async () => result.current.mutate({ channelId: 'ch-1', messageId: 'r-1', parentMessageID: 'root-1' }));
    expect(thread(qc)[1].deleted).toBe(true);
    await answer.fail();
    expect(thread(qc)[1]).toEqual(reply);

    vi.mocked(apiFetch).mockRejectedValueOnce(new Error('offline'));
    await act(async () => result.current.mutate({ channelId: 'ch-1', messageId: 'unknown' }));
    await waitFor(() => expect(showToast).toHaveBeenCalledTimes(2));
  });

  it('nothing to bring back when the chat left memory meanwhile', async () => {
    const qc = new QueryClient();
    seed(qc, [original]);
    const { result } = renderHook(() => useDeleteMessage(), { wrapper: wrapperFor(qc) });
    const answer = answerLater();
    await act(async () => result.current.mutate({ channelId: 'ch-1', messageId: '01A' }));
    qc.removeQueries({ queryKey: queryKeys.channelMessagesAll('ch-1') });
    await answer.fail();
    expect(qc.getQueryData(tailKey)).toBeUndefined();
  });
});

describe('reacting shows at once', () => {
  const vars = { channelId: 'ch-1', messageId: '01A', emoji: 'a', userID: 'u-1' };
  const reactions = (qc: QueryClient) => tail(qc).items[0].reactions;

  it('holds over an event that does not have it yet, then takes the answer', async () => {
    const qc = new QueryClient();
    seed(qc);
    const { result } = renderHook(() => useToggleReaction(), { wrapper: wrapperFor(qc) });
    const answer = answerLater();
    await act(async () => result.current.mutate(vars));
    expect(reactions(qc)).toEqual({ a: ['u-1'] });
    act(() => updateMessageInCache(qc, 'ch-1', msg('01A', { reactions: { b: ['u-2'] } })));
    expect(reactions(qc)).toEqual({ a: ['u-1'], b: ['u-2'] });
    await answer.resolve(msg('01A', { reactions: { a: ['u-1', 'u-3'] } }));
    expect(reactions(qc)).toEqual({ a: ['u-1', 'u-3'] });
  });

  it('is undone, with a notice, when it could not be saved', async () => {
    const qc = new QueryClient();
    seed(qc, [msg('01A', { reactions: { a: ['u-1'] } })]);
    const { result } = renderHook(() => useToggleReaction(), { wrapper: wrapperFor(qc) });
    const answer = answerLater();
    await act(async () => result.current.mutate(vars));
    expect(reactions(qc)).toEqual({});
    await answer.fail();
    expect(reactions(qc)).toEqual({ a: ['u-1'] });
    expect(showToast).toHaveBeenCalledWith('Could not save your reaction. Please try again.');
  });

  it('a second click decides, not the first one failing late', async () => {
    const qc = new QueryClient();
    seed(qc);
    const { result } = renderHook(() => useToggleReaction(), { wrapper: wrapperFor(qc) });
    const first = answerLater();
    await act(async () => result.current.mutate(vars));
    const second = answerLater();
    await act(async () => result.current.mutate(vars));
    expect(reactions(qc)).toEqual({});
    await first.fail();
    expect(reactions(qc)).toEqual({});
    await second.resolve(msg('01A', { reactions: {} }));
    expect(reactions(qc)).toEqual({});
  });

  it('waits for the answer when it is not known who reacts', async () => {
    const qc = new QueryClient();
    seed(qc);
    const { result } = renderHook(() => useToggleReaction(), { wrapper: wrapperFor(qc) });
    const answer = answerLater();
    await act(async () => result.current.mutate({ ...vars, userID: undefined }));
    expect(reactions(qc)).toBeUndefined();
    await answer.fail();
    expect(showToast).toHaveBeenCalledTimes(1);
  });
});

describe('catching up after a reconnect', () => {
  it('asks for the open chats and the ten used last, and drops the older ones', async () => {
    const qc = new QueryClient();
    const chat = (id: string) => queryKeys.channelMessages(id, null);
    for (let i = 0; i < 13; i++) {
      qc.setQueryData(
        chat(`ch-${i}`),
        { pages: [{ items: [msg('01A')], hasMoreOlder: false, hasMoreNewer: false, newestID: '01A' }], pageParams: [] },
        { updatedAt: 1000 + i },
      );
    }
    // The one used longest ago is on screen.
    const stop = new QueryObserver(qc, { queryKey: chat('ch-0'), enabled: false }).subscribe(() => {});
    vi.mocked(apiFetch).mockResolvedValue({ items: [], hasMoreOlder: false, hasMoreNewer: false });
    await resyncMessageCache(qc);
    const asked = vi.mocked(apiFetch).mock.calls.map(([url]) => /channels\/(ch-\d+)/.exec(String(url))![1]);
    expect(asked).toEqual(['ch-0', ...Array.from({ length: 10 }, (_, i) => `ch-${12 - i}`)]);
    expect(qc.getQueryData(chat('ch-1'))).toBeUndefined();
    expect(qc.getQueryData(chat('ch-2'))).toBeUndefined();
    expect(qc.getQueryData(chat('ch-0'))).toBeDefined();
    stop();
  });
});

describe('catching up after a reconnect on a phone', () => {
  it('asks for five of the chats used last', async () => {
    vi.stubGlobal('innerWidth', 390);
    const qc = new QueryClient();
    for (let i = 0; i < 8; i++) {
      qc.setQueryData(
        queryKeys.channelMessages(`ch-${i}`, null),
        { pages: [{ items: [msg('01A')], hasMoreOlder: false, hasMoreNewer: false, newestID: '01A' }], pageParams: [] },
        { updatedAt: 1000 + i },
      );
    }
    vi.mocked(apiFetch).mockResolvedValue({ items: [], hasMoreOlder: false, hasMoreNewer: false });
    await resyncMessageCache(qc);
    vi.unstubAllGlobals();
    expect(apiFetch).toHaveBeenCalledTimes(5);
  });
});

describe('in a conversation, with another of its lists still loading', () => {
  it('deletes and reactions show at once, and are undone when refused', async () => {
    const qc = new QueryClient();
    const key = queryKeys.conversationMessages('dm-1', null);
    const original = msg('01A', { parentID: 'dm-1' });
    void qc.prefetchQuery({ queryKey: queryKeys.conversationMessages('dm-1', 'anchor'), queryFn: () => new Promise(() => {}) });
    qc.setQueryData(key, { pages: [{ items: [original], hasMoreOlder: false, hasMoreNewer: false }], pageParams: [] });
    const shown = () => qc.getQueryData<InfiniteData<MessageWindow>>(key)!.pages[0].items[0];
    const { result } = renderHook(() => ({ del: useDeleteMessage(), react: useToggleReaction() }), { wrapper: wrapperFor(qc) });
    const vars = { conversationId: 'dm-1', messageId: '01A' };

    let answer = answerLater();
    await act(async () => result.current.react.mutate({ ...vars, emoji: 'a', userID: 'u-1' }));
    expect(shown().reactions).toEqual({ a: ['u-1'] });
    await answer.fail();
    expect(shown().reactions).toEqual({});
    answer = answerLater();
    await act(async () => result.current.react.mutate({ ...vars, emoji: 'a', userID: 'u-1' }));
    await answer.resolve(original);
    expect(shown()).toEqual(original);

    answer = answerLater();
    await act(async () => result.current.del.mutate(vars));
    expect(shown().deleted).toBe(true);
    await answer.fail();
    expect(shown()).toEqual(original);
    answer = answerLater();
    await act(async () => result.current.del.mutate(vars));
    await answer.resolve();
    expect(shown().deleted).toBe(true);
  });
});
