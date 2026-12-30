import { afterEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import { MessageList } from './MessageList';
import type { Message } from '@/types';

// Nothing in an opened chat may move by itself: the newest message stands
// right above the composer from the first frame on, whatever loads later.

const realFetch = globalThis.fetch;
afterEach(() => {
  globalThis.fetch = realFetch;
});

const messages: Message[] = Array.from({ length: 30 }, (_, i) => ({
  id: `m-${i}`,
  parentID: 'ch-1',
  authorID: i % 2 ? 'u-1' : 'u-2',
  body: `Message ${i}`,
  createdAt: new Date(Date.UTC(2026, 4, 8, 10, i)).toISOString(),
}));

const pane = () => document.querySelector<HTMLElement>('[data-testid="message-list-first-paint"]');
const scroller = () => document.querySelector<HTMLElement>('[data-testid="virtuoso-scroller"]')!;
const lastRow = (root: HTMLElement) => root.querySelector<HTMLElement>('[data-message-id="m-29"]')!;
const fromEnd = () => scroller().scrollHeight - scroller().scrollTop - scroller().clientHeight;
const painted = () => new Promise<void>((resolve) => requestAnimationFrame(() => setTimeout(resolve)));

async function openChat(shown = messages, loadOlder?: () => void) {
  globalThis.fetch = vi.fn(async () => new Response('[]', { headers: { 'Content-Type': 'application/json' } })) as typeof fetch;
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <div data-testid="frame" style={{ height: 420, display: 'flex', flexDirection: 'column' }}>
          <MessageList
            pages={[{ items: [...shown].reverse() }]}
            hasNextPage={!!loadOlder}
            isFetchingNextPage={false}
            isLoading={false}
            fetchNextPage={loadOlder ?? vi.fn()}
            currentUserId="u-1"
            channelId="ch-1"
            channelSlug="general"
            userMap={{ 'u-1': { displayName: 'Alice' }, 'u-2': { displayName: 'Bob' } }}
          />
        </div>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}
async function openAndSettle(shown = messages, loadOlder?: () => void) {
  await openChat(shown, loadOlder);
  await vi.waitFor(() => expect(pane()).toBeNull(), { timeout: 5000 });
  await vi.waitFor(() => expect(fromEnd()).toBeLessThanOrEqual(1), { timeout: 5000 });
}
// A row that gets its height late, as a picture or a card does.
const grow = (px: number) => {
  const late = document.createElement('div');
  late.style.height = `${px}px`;
  lastRow(scroller()).append(late);
  lastRow(scroller()).style.flexWrap = 'wrap';
};

describe('an opened chat', () => {
  it('shows the newest message in one place, also when the pane changes height, before and after the list takes over', async () => {
    await openChat();
    const first = pane()!;
    const frame = document.querySelector<HTMLElement>('[data-testid="frame"]')!;
    expect(Math.round(lastRow(first).getBoundingClientRect().bottom)).toBe(Math.round(first.getBoundingClientRect().bottom));
    // The composer below gets its real height a moment later.
    frame.style.height = '399px';
    expect(Math.round(lastRow(first).getBoundingClientRect().bottom)).toBe(Math.round(first.getBoundingClientRect().bottom));
    const at = lastRow(first).getBoundingClientRect().top;
    await vi.waitFor(() => expect(pane()).toBeNull(), { timeout: 5000 });
    expect(Math.abs(lastRow(scroller()).getBoundingClientRect().top - at)).toBeLessThanOrEqual(1);
  });

  it('stays at the newest message when a row grows long after it settled', async () => {
    await openAndSettle();
    // Past the opening's own re-aiming at the end, which gives up after 10
    // still frames (useInitialBottomSettle) and used to hide this.
    for (let i = 0; i < 20; i += 1) await painted();
    grow(300);
    await vi.waitFor(() => expect(scroller().scrollHeight).toBeGreaterThan(700), { timeout: 5000 });
    await vi.waitFor(() => expect(fromEnd()).toBeLessThanOrEqual(1), { timeout: 5000 });
  });

  it('asks for older messages only once the reader scrolls up, or has no room to', async () => {
    // Low rows, all of them within what is drawn ahead of the pane.
    const short = messages.map((m, i) => ({ ...m, authorID: 'u-1', createdAt: new Date(Date.UTC(2026, 4, 8, 10, 0, i)).toISOString() }));
    const loadOlder = vi.fn();
    await openAndSettle(short, loadOlder);
    for (let i = 0; i < 20; i += 1) await painted();
    expect(loadOlder).not.toHaveBeenCalled();
    scroller().scrollTop -= 60;
    await vi.waitFor(() => expect(loadOlder).toHaveBeenCalledTimes(1), { timeout: 5000 });
  });

  it('asks for older messages at once when those loaded do not fill the pane, or on a try to scroll once they no longer do', async () => {
    const loadOlder = vi.fn();
    const { unmount } = await openChat(messages.slice(-3), loadOlder);
    await vi.waitFor(() => expect(loadOlder).toHaveBeenCalled(), { timeout: 5000 });
    await unmount();
    loadOlder.mockClear();
    await openAndSettle(messages.map((m, i) => ({ ...m, authorID: 'u-1', createdAt: new Date(Date.UTC(2026, 4, 8, 10, 0, i)).toISOString() })), loadOlder);
    for (let i = 0; i < 20; i += 1) await painted();
    document.querySelector<HTMLElement>('[data-testid="frame"]')!.style.height = '2000px';
    await vi.waitFor(() => expect(scroller().scrollHeight).toBe(scroller().clientHeight), { timeout: 5000 });
    scroller().dispatchEvent(new WheelEvent('wheel', { deltaY: -40, bubbles: true }));
    expect(loadOlder).toHaveBeenCalledTimes(1);
  });

  it('stays where the reader clicked when the click made the row grow', async () => {
    await openAndSettle();
    const top = scroller().scrollTop;
    lastRow(scroller()).dispatchEvent(new PointerEvent('pointerdown', { bubbles: true }));
    grow(300);
    for (let i = 0; i < 5; i += 1) await painted();
    expect(Math.abs(scroller().scrollTop - top)).toBeLessThanOrEqual(1);
    expect(fromEnd()).toBeGreaterThan(200);
  });
});
