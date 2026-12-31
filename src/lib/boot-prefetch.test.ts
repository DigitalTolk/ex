import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { QueryClient, type InfiniteData } from '@tanstack/react-query';
import { prefetchApp } from './boot-prefetch';
import { currentLayoutTier } from './device';
import { queryKeys } from './query-keys';
import { messagesQuery, type MessageWindow } from './chat-queries';

vi.mock('@/lib/api', () => ({ apiFetch: vi.fn() }));
vi.mock('@/lib/device', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./device')>()),
  currentLayoutTier: vi.fn(() => 'full'),
}));
import { apiFetch } from '@/lib/api';

const LISTS = ['/api/v1/channels', '/api/v1/conversations', '/api/v1/drafts', '/api/v1/sidebar/categories', '/api/v1/user-state', '/api/v1/ws/ticket'];
const window_ = (id: string): MessageWindow => ({
  items: [{ id, parentID: 'ch-1', authorID: 'u-1', body: id, createdAt: '2026-12-01T00:00:00Z' }],
  hasMoreOlder: false, hasMoreNewer: false, oldestID: id, newestID: id,
});
const calls = () => vi.mocked(apiFetch).mock.calls.map(([url]) => String(url));
const chatCalls = () => calls().filter((u) => !LISTS.includes(u)).sort();
const settled = async () => { for (let i = 0; i < 5; i++) await new Promise((resolve) => setTimeout(resolve)); };

let qc: QueryClient;
let answers: Record<string, () => unknown>;
const messages = () => qc.getQueryData<InfiniteData<MessageWindow>>(queryKeys.channelMessages('ch-1', null));

async function startAt(path: string) {
  window.history.replaceState({}, '', path);
  prefetchApp(qc);
  await settled();
}

beforeEach(() => {
  qc = new QueryClient({ defaultOptions: { queries: { retryDelay: 0 } } });
  answers = {
    '/api/v1/channels': () => [{ channelID: 'ch-1', channelName: 'general' }],
    '/api/v1/channels/general': () => ({ id: 'ch-1', name: 'general', slug: 'general' }),
    '/api/v1/channels/general/messages?by=slug&limit=50&files=1': () => window_('ahead'),
    '/api/v1/channels/ch-1/messages?limit=50&files=1': () => window_('usual'),
    '/api/v1/user-state': () => ({}),
  };
  vi.mocked(apiFetch).mockReset().mockImplementation(async (url) => (answers[String(url)] ?? (() => []))());
});
afterEach(() => {
  vi.mocked(currentLayoutTier).mockReturnValue('full');
  window.history.replaceState({}, '', '/');
});

describe('prefetchApp', () => {
  it('asks for a channel, its messages and the lists at once, and files them where the app looks', async () => {
    window.history.replaceState({}, '', '/channel/general');
    prefetchApp(qc);
    // All in the same go: nothing waits for an answer to something else.
    expect(calls().sort()).toEqual([...LISTS, '/api/v1/channels/general', '/api/v1/channels/general/messages?by=slug&limit=50&files=1'].sort());
    await settled();
    expect(messages()?.pages[0].newestID).toBe('ahead');
    expect(chatCalls()).toEqual(['/api/v1/channels/ch-1/members', '/api/v1/channels/general', '/api/v1/channels/general/messages?by=slug&limit=50&files=1']);
    // The page loaded ahead served its one load; a later one asks again.
    await qc.refetchQueries({ queryKey: queryKeys.channelMessages('ch-1', null) });
    expect(messages()?.pages[0].newestID).toBe('usual');
    expect(qc.getQueryData(queryKeys.userState())).toEqual({ threadNotifications: [], hiddenConversations: [], hiddenSkills: [], sidebarSorts: {} });
  });

  it('falls back to the usual request when the one by address is refused', async () => {
    answers['/api/v1/channels/general/messages?by=slug&limit=50&files=1'] = () => { throw new Error('403'); };
    await startAt('/channel/general');
    expect(messages()?.pages[0].newestID).toBe('usual');
  });

  it('or when the server does not answer it with messages', async () => {
    answers['/api/v1/channels/general/messages?by=slug&limit=50&files=1'] = () => ({});
    await startAt('/channel/general');
    expect(messages()?.pages[0].newestID).toBe('usual');
  });

  it('learns the ID from the channel itself when it is in no list', async () => {
    answers['/api/v1/channels'] = () => [];
    await startAt('/channel/general');
    expect(messages()?.pages[0].newestID).toBe('ahead');
  });

  it('files nothing for a channel that does not exist', async () => {
    answers['/api/v1/channels'] = () => [];
    answers['/api/v1/channels/general'] = () => { throw new Error('404'); };
    await startAt('/channel/general');
    expect(messages()).toBeUndefined();
    expect(chatCalls().some((u) => u.endsWith('/members'))).toBe(false);
  });

  it('leaves the messages around a link to the view', async () => {
    await startAt('/channel/general#msg-m-1');
    expect(chatCalls()).toEqual(['/api/v1/channels/ch-1/members', '/api/v1/channels/general']);
    vi.mocked(apiFetch).mockClear();
    await startAt('/conversation/dm-1?thread=m-1');
    expect(chatCalls()).toEqual(['/api/v1/conversations/dm-1']);
  });

  it('loads a conversation and its messages', async () => {
    await startAt('/conversation/dm-1');
    expect(chatCalls()).toEqual(['/api/v1/conversations/dm-1', '/api/v1/conversations/dm-1/messages?limit=50&files=1']);
    expect(qc.getQueryState(messagesQuery('conversation', 'dm-1').queryKey)?.status).toBe('success');
  });

  it('opens on ~general without an address, except on a phone, which opens on its list', async () => {
    await startAt('/');
    expect(chatCalls()).toContain('/api/v1/channels/general');
    vi.mocked(apiFetch).mockClear();
    vi.mocked(currentLayoutTier).mockReturnValue('mobile');
    await startAt('/');
    expect(chatCalls()).toEqual([]);
  });

  it.each(['/threads', '/conversation/new', '/channel', '/conversation'])('loads only the lists on %s', async (path) => {
    await startAt(path);
    expect(calls().sort()).toEqual(LISTS);
  });

  it.each(['/login', '/invite/abc', '/reset-password', '/runner/connect'])('loads nothing on %s', async (path) => {
    await startAt(path);
    expect(calls()).toEqual([]);
  });
});
