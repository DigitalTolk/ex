import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ChannelView } from './ChannelView';
import { messagesQueryKey } from '@/lib/chat-queries';
import { queryKeys } from '@/lib/query-keys';

// Opening a channel the user is in: its messages are often in memory before
// its details (name, intro, topic) are, and don't wait for them.

vi.mock('@/components/chat/markdown/MarkdownComposer', () => ({
  MarkdownComposer: () => <textarea aria-label="Message input" />,
}));
vi.mock('@/context/AuthContext', () => {
  const useAuth = () => ({ user: { id: 'u-1', displayName: 'Alice', email: 'a@example.com', systemRole: 'member', status: 'active' } });
  return { useAuth, useOptionalAuth: useAuth };
});
vi.mock('@/context/UnreadContext', () => ({
  useUnread: () => ({ setActiveChannel: vi.fn(), setActiveThread: vi.fn(), isActiveChannel: () => false, isActiveThread: () => false }),
}));
vi.mock('@/context/PresenceContext', () => ({
  usePresence: () => ({ online: new Set<string>(), isOnline: () => false, setUserOnline: vi.fn() }),
}));
const listProps = vi.hoisted(() => ({ last: {} as Record<string, unknown> }));
vi.mock('./MessageList', () => ({
  MessageList: (props: Record<string, unknown>) => {
    listProps.last = props;
    return <div data-testid="list" />;
  },
}));
vi.mock('@/lib/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/api')>()),
  // Nothing answers: what shows is what was in memory.
  apiFetch: vi.fn(() => new Promise(() => {})),
}));

function open({ member = true, archived = false, hasMoreOlder = true } = {}) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  qc.setQueryData(queryKeys.userChannels(), member ? [{ channelID: 'ch-1', channelName: 'general', channelType: 'public', role: 1, archived }] : []);
  qc.setQueryData(messagesQueryKey('channel', 'ch-1'), {
    pages: [{ items: [{ id: 'm-1', parentID: 'ch-1', authorID: 'u-1', body: 'hi', createdAt: '2026-12-01T00:00:00Z' }], hasMoreOlder, hasMoreNewer: false, oldestID: 'm-1', newestID: 'm-1' }],
    pageParams: [{ kind: 'tail' }],
  });
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={['/channel/general']}>
        <Routes>
          <Route path="/channel/:id" element={<ChannelView />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}
beforeEach(() => { listProps.last = {}; });

describe('opening a channel before its details have loaded', () => {
  it('shows its messages, under the channel they belong to', () => {
    open();
    expect(listProps.last).toMatchObject({ isLoading: false, channelId: 'ch-1', channelSlug: 'general' });
  });

  it('waits when they reach the first message, which the channel intro sits on', () => {
    open({ hasMoreOlder: false });
    expect(listProps.last.isLoading).toBe(true);
  });

  it('waits for a channel the user is not in', () => {
    open({ member: false });
    expect(listProps.last.isLoading).toBe(true);
  });

  it('never offers to write in an archived one meanwhile', () => {
    open({ archived: true });
    expect(listProps.last.readOnly).toBe(true);
    expect(screen.queryByLabelText('Message input')).toBeNull();
  });
});
