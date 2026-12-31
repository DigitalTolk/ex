import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest';
import { render, cleanup } from 'vitest-browser-react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { BrowserRouter } from 'react-router-dom';
import { MessageItem } from './MessageItem';
import { dispatchEditMessage } from '@/lib/window-events';
import type { Meeting, Message } from '@/types';

// A meeting started from the chat (/mstmeetings) shows as a card with its
// join button, in place of the text and link that notifications use.

vi.mock('@/lib/api', async () => ({
  ...(await vi.importActual<typeof import('@/lib/api')>('@/lib/api')),
  apiFetch: vi.fn(async (path: string) =>
    path.startsWith('/api/v1/users') ? ['Bob', 'Carol', 'Dan'].map((displayName) => ({ id: displayName.toLowerCase(), displayName })) : null,
  ),
}));
vi.mock('@/hooks/useMessages', () => ({
  usePendingMessageActions: () => ({ retry: vi.fn(), discard: vi.fn() }),
  useEditMessage: () => ({ mutate: vi.fn(), isPending: false }),
  useDeleteMessage: () => ({ mutate: vi.fn(), isPending: false }),
  useToggleReaction: () => ({ mutate: vi.fn(), isPending: false }),
  useSetPinned: () => ({ mutate: vi.fn(), isPending: false }),
  useSetNoUnfurl: () => ({ mutate: vi.fn(), isPending: false }),
}));
vi.mock('@/hooks/useEmoji', () => ({
  useEmojis: () => ({ data: [] }),
  useEmojiMap: () => ({ data: {} }),
}));
const unfurled = vi.hoisted(() => vi.fn());
vi.mock('@/hooks/useUnfurl', () => ({
  useUnfurl: (url: string | null) => {
    unfurled(url);
    return { data: url ? { url, title: `Preview of ${url}` } : null, isLoading: false };
  },
}));

const JOIN = 'https://teams.example.com/l/meetup-join/1';

function renderRow(meeting: Meeting, createdAt = '2026-12-30T12:00:00') {
  const message: Message = {
    id: 'msg-1',
    parentID: 'ch-1',
    parentType: 'channel',
    authorID: 'me',
    body: `@all Started a **Teams meeting**: [Join the meeting](${JOIN})`,
    createdAt,
    meeting,
  };
  return render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <BrowserRouter>
        <MessageItem message={message} authorName="Me" isOwn channelId="ch-1" currentUserId="me" />
      </BrowserRouter>
    </QueryClientProvider>,
  );
}

beforeEach(() => unfurled.mockReset());
afterEach(cleanup);

describe('MessageItem: a meeting', () => {
  it('shows the card in place of the text, with a way in and no link preview', async () => {
    const screen = await renderRow({ joinURL: JOIN, invited: 4 });

    const join = screen.getByRole('link', { name: 'Join the Teams meeting' });
    await expect.element(join).toHaveAttribute('href', JOIN);
    await expect.element(join).toHaveAttribute('target', '_blank');
    await expect.element(join).toHaveAttribute('rel', 'noopener noreferrer');
    await expect.element(screen.getByText('12:00 PM · 4 invited')).toBeVisible();
    // The day it was, as a calendar shows it.
    await expect.element(screen.getByTestId('meeting-card-day')).toHaveTextContent('Dec30');
    expect(screen.container.textContent).not.toContain('Started a');
    expect(unfurled).not.toHaveBeenCalledWith(JOIN);
  });

  it.each([
    { invitedIDs: ['bob'], says: 'Bob invited', title: null },
    { invitedIDs: ['bob', 'carol', 'dan'], says: 'Bob, Carol and Dan invited', title: 'Bob, Carol, Dan' },
    // Someone unknown: by count.
    { invitedIDs: ['bob', 'gone'], says: '2 invited', title: null },
  ])('names the people picked for it: $says', async ({ invitedIDs, says, title }) => {
    const screen = await renderRow({ joinURL: JOIN, invited: invitedIDs.length, invitedIDs });
    const detail = screen.getByText(`12:00 PM · ${says}`);
    await expect.element(detail).toBeVisible();
    expect(detail.element().getAttribute('title')).toBe(title);
  });

  it('keeps its size whatever it says, and fits the row', async () => {
    const screen = await renderRow({ joinURL: JOIN, invited: 123456 });
    const card = screen.getByTestId('meeting-card').element();
    expect(card.getBoundingClientRect().height).toBe(64);
    expect(card.scrollWidth).toBeLessThanOrEqual(card.clientWidth);
    const join = screen.getByTestId('meeting-card-join').element().getBoundingClientRect();
    expect(join.right).toBeLessThanOrEqual(card.getBoundingClientRect().right);
  });

  it('leaves the count out when nobody could be invited', async () => {
    const screen = await renderRow({ joinURL: JOIN });
    await expect.element(screen.getByText('12:00 PM', { exact: true }).last()).toBeVisible();
    expect(screen.container.textContent).not.toContain('invited');
  });

  it('shows a scheduled meeting by its own title, day and time', async () => {
    const screen = await renderRow({ joinURL: JOIN, title: 'Design review', startAt: '2027-01-05T15:00:00', invited: 2 });
    await expect.element(screen.getByText('Design review', { exact: true })).toBeVisible();
    await expect.element(screen.getByText('3:00 PM · 2 invited')).toBeVisible();
    await expect.element(screen.getByTestId('meeting-card-day')).toHaveTextContent('Jan5');
  });

  it('copies the link', async () => {
    const copy = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue();
    const screen = await renderRow({ joinURL: JOIN, invited: 4 });
    await screen.getByRole('button', { name: 'Copy meeting link' }).click();
    await expect.element(screen.getByRole('button', { name: 'Copied' })).toBeVisible();
    expect(copy).toHaveBeenCalledWith(JOIN);
    copy.mockRestore();
  });

  it('still opens the meeting when its time is unreadable', async () => {
    const screen = await renderRow({ joinURL: JOIN, invited: 4 }, 'not a date');
    await expect.element(screen.getByText('4 invited', { exact: true })).toBeVisible();
    await expect.element(screen.getByTestId('meeting-card-join')).toHaveAttribute('href', JOIN);
  });

  it.skipIf(window.__EX_FORCE_DEVICE__ === 'desktop').each([360, 320])('reads whole on a %ipx phone', async (width) => {
    const screen = await renderRow({ joinURL: JOIN, invited: 4 });
    // The row's avatar and margins take 76px of a phone's width.
    (screen.getByTestId('meeting-card').element() as HTMLElement).style.width = `${width - 76}px`;
    const title = screen.getByText('Teams meeting', { exact: true }).element();
    expect(title.scrollWidth).toBeLessThanOrEqual(title.clientWidth);
    const copy = screen.getByRole('button', { name: 'Copy meeting link' });
    if (width === 320) await expect.element(copy).not.toBeInTheDocument();
    else await expect.element(copy).toBeVisible();
  });

  it('offers no editing: there is no text to edit', async () => {
    const screen = await renderRow({ joinURL: JOIN });
    await expect.element(screen.getByTestId('meeting-card')).toBeVisible();
    // What the composer's Arrow Up sends to edit your last message.
    dispatchEditMessage({ messageId: 'msg-1' });
    await screen.getByTestId('meeting-card-join').hover();
    expect(document.querySelector('[contenteditable=true]')).toBeNull();
    await expect.element(screen.getByTestId('meeting-card')).toBeVisible();
  });

  it('never links to anything but a web address', async () => {
    const screen = await renderRow({ joinURL: 'javascript:alert(1)' });
    await expect.element(screen.getByTestId('meeting-card-join')).not.toHaveAttribute('href');
  });
});
