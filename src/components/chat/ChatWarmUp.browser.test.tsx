import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-react';
import { ChatWarmUp } from './ChatWarmUp';

vi.mock('@/lib/api', async (original) => ({ ...(await original<object>()), apiFetch: vi.fn() }));
import { apiFetch } from '@/lib/api';

beforeEach(() => {
  vi.mocked(apiFetch).mockReset().mockResolvedValue([]);
});

it('draws a message and the message box once, out of reach, and leaves nothing behind', async () => {
  const drawn = new Set<string>();
  const watch = new MutationObserver(() => {
    const warm = document.querySelector('[data-testid="chat-warm-up"]');
    if (!warm) return;
    if (warm.querySelector('[data-message-id]')) drawn.add('message');
    if (warm.querySelector('[contenteditable="true"]')) drawn.add('box');
    expect(warm).toHaveAttribute('inert');
    expect(getComputedStyle(warm).visibility).toBe('hidden');
  });
  watch.observe(document.body, { subtree: true, childList: true });
  const screen = await render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter>
        <input aria-label="Search" />
        <ChatWarmUp />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  const search = () => screen.getByLabelText('Search').element() as HTMLInputElement;
  search().focus();
  await expect.poll(() => [...drawn].sort()).toEqual(['box', 'message']);
  await expect.element(screen.getByTestId('chat-warm-up')).not.toBeInTheDocument();
  watch.disconnect();
  expect(screen.container.querySelector('[data-message-id], [contenteditable]')).toBeNull();
  expect(document.activeElement).toBe(search());
  // It reads what every chat needs; it sends nothing, and asks for nothing
  // of a chat, its messages or a draft.
  for (const [url, options] of vi.mocked(apiFetch).mock.calls) {
    expect(options?.method ?? 'GET').toBe('GET');
    expect(url).not.toMatch(/warm-up|messages|drafts|undefined|\/(channels|conversations)\//);
  }
});
