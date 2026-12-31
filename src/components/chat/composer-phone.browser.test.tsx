import { describe, expect, it, vi, afterEach } from 'vitest';
import { render } from 'vitest-browser-react';
import { page } from 'vitest/browser';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import { MessageInput } from './MessageInput';
import { formatScheduleTime } from '@/lib/schedule-times';
import type { ScheduledMessage } from '@/types';

// The phone composer in a real browser, with everything a workspace can turn
// on (GIFs, scheduling): every tool is reachable at every phone width, Send
// never leaves the row, and what's scheduled here shows in a strip on top.

vi.mock('@/lib/api', () => ({
  apiFetch: vi.fn().mockResolvedValue([]),
  setAccessToken: vi.fn(),
  getAccessToken: vi.fn(() => null),
  clearAccessToken: vi.fn(),
  refreshAccessToken: vi.fn().mockResolvedValue(null),
  ApiError: class ApiError extends Error {},
}));
vi.mock('@/hooks/useSettings', () => ({
  useWorkspaceSettings: () => ({ data: { maxUploadBytes: 0, allowedExtensions: [], ohmagifAPIKey: 'omg_0123456789abcdefghijklmnopqrstuv' } }),
  useUpdateWorkspaceSettings: () => ({ mutate: vi.fn(), isPending: false }),
}));
vi.mock('@/hooks/useConversations', () => ({
  useOpenDM: () => ({ openDM: vi.fn(), isPending: false }),
  useAllUsers: () => ({ data: [] }),
}));
vi.mock('@/hooks/useAttachments', () => ({
  uploadAttachment: vi.fn(),
  useDeleteDraftAttachment: () => ({ mutateAsync: vi.fn(), mutate: vi.fn(), isPending: false }),
  useAttachment: () => ({ data: undefined, isLoading: false }),
  useAttachmentsBatch: () => ({ map: new Map(), isLoading: false }),
}));

const touch = () => window.__EX_FORCE_DEVICE__ === 'touch';
const initialWidth = window.innerWidth;
const initialHeight = window.innerHeight;

afterEach(async () => {
  await page.viewport(initialWidth, initialHeight);
});

function queued(id: string, over: Partial<ScheduledMessage> = {}): ScheduledMessage {
  return {
    id, userID: 'u-1', parentID: 'ch-1', parentType: 'channel', body: 'Later', state: 'pending',
    sendAt: '2030-01-02T09:00:00Z', createdAt: '2029-01-01T09:00:00Z', updatedAt: '2029-01-01T09:00:00Z', ...over,
  };
}

function ui(scheduled: ScheduledMessage[]) {
  return (
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <div style={{ position: 'fixed', inset: 'auto 0 0 0', width: '100%' }}>
          <MessageInput onSend={vi.fn()} onSchedule={vi.fn()} scheduled={scheduled} />
        </div>
      </MemoryRouter>
    </QueryClientProvider>
  );
}
const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });

async function openComposer(scheduled: ScheduledMessage[] = []) {
  const screen = await render(ui(scheduled));
  await screen.getByLabelText('Message input').click();
  await expect.element(screen.getByLabelText('Attach file')).toBeVisible();
  return screen;
}

const box = (el: Element) => el.getBoundingClientRect();
const middle = (el: Element) => (box(el).left + box(el).right) / 2;
// Send, or the microphone in its place while nothing is written.
const SEND_PLACE = 'Record a voice note';
const WIDTHS = [430, 393, 390, 375, 360, 320];

describe('phone composer', () => {
  it.each(WIDTHS)('fits its row and reaches every tool, %ipx wide', async (width) => {
    if (!touch()) return;
    await page.viewport(width, 844);
    const screen = await openComposer([queued('s1')]);
    await expect.element(screen.getByLabelText('GIF')).toBeVisible();
    const row = screen.getByRole('toolbar', { name: 'Formatting' }).element();
    const send = screen.getByLabelText(SEND_PLACE).element();
    expect(row.scrollWidth).toBeLessThanOrEqual(row.clientWidth);
    expect(box(send).right).toBeLessThanOrEqual(box(row).right);

    const more = screen.getByRole('button', { name: 'More tools' });
    await expect.element(more).toHaveAttribute('aria-expanded', 'false');
    // The same size as its neighbours, icon included.
    // The box less its padding is the drawn square, 28px of the 36px tapped.
    const tile = (el: Element) => { const c = getComputedStyle(el); return [box(el).width - parseFloat(c.paddingLeft) * 2, box(el).height - parseFloat(c.paddingTop) * 2, c.backgroundClip]; };
    expect(tile(more.element())).toEqual([28, 28, 'content-box']);
    const size = (el: Element) => [box(el).width, box(el).height, box(el.querySelector('svg')!).width, ...tile(el)];
    expect(size(more.element())).toEqual(size(screen.getByLabelText('Bold').element()));
    expect(document.querySelector('[aria-label="Quote"]')).toBeNull();
    // Once the composer has finished opening, its row stays put.
    const settled = async () => {
      let last = -1;
      await expect.poll(() => { const now = box(send).top; const same = now === last; last = now; return same; }).toBe(true);
      return box(send);
    };
    const before = await settled();
    await more.click();
    await expect.element(more).toHaveAttribute('aria-expanded', 'true');
    const tools = screen.getByRole('toolbar', { name: 'More tools' });
    for (const name of ['Code', 'Quote', 'List', 'Numbered list', 'Link']) {
      await expect.element(tools.getByRole('button', { name, exact: true })).toBeVisible();
    }
    // The camera shows once, wherever it fits.
    const cameras = [...document.querySelectorAll('[aria-label="Take photo"]')].filter((el) => box(el).width > 0);
    expect(cameras).toHaveLength(1);
    expect(row.contains(cameras[0])).toBe(width >= 390);
    // The new row opened above; Send didn't move.
    expect(box(tools.element()).bottom).toBeLessThanOrEqual(box(row).top + 0.5);
    expect(box(send).left).toBe(before.left);
    expect(tools.element().scrollWidth).toBeLessThanOrEqual(tools.element().clientWidth);

    await tools.getByRole('button', { name: 'Quote' }).click();
    await expect.element(screen.getByRole('button', { name: 'Quote' })).toHaveAttribute('aria-pressed', 'true');
    await more.click();
    await expect.poll(() => document.querySelector('[aria-label="Quote"]')).toBeNull();
  });

  it.each(WIDTHS)('centres what is scheduled here, its ends over the first tool and Send, %ipx wide', async (width) => {
    if (!touch()) return;
    await page.viewport(width, 844);
    const first = queued('s1');
    const screen = await openComposer([first, queued('s2')]);
    const strip = screen.getByTestId('scheduled-strip');
    await expect.element(strip).toBeVisible();
    const link = screen.getByRole('link', { name: `2 scheduled · ${formatScheduleTime(new Date(first.sendAt), new Date())}` });
    await expect.element(link).toHaveAttribute('href', '/drafts?tab=scheduled');
    const close = screen.getByRole('button', { name: 'Hide scheduled messages' }).element();
    expect(Math.abs(middle(close) - middle(screen.getByLabelText(SEND_PLACE).element()))).toBeLessThanOrEqual(1);
    expect(Math.abs(middle(link.element().querySelector('svg')!) - middle(screen.getByLabelText('Bold').element()))).toBeLessThanOrEqual(2.5);
    expect(Math.abs(middle(link.element().lastElementChild!) - middle(strip.element()))).toBeLessThanOrEqual(1);
    // The capsule is as far from the box's edge at the top as Send at its side.
    const composer = document.querySelector('[data-message-composer]')!;
    expect(box(strip.element()).left - box(composer).left).toBeCloseTo(box(composer).right - box(strip.element()).right, 0);
  });

  it('closes, keeps the keyboard, and comes back for a new or failed message', async () => {
    if (!touch()) return;
    await page.viewport(390, 844);
    const screen = await openComposer([queued('s1')]);
    await screen.getByRole('button', { name: 'Hide scheduled messages' }).click();
    await expect.element(screen.getByTestId('scheduled-strip')).not.toBeInTheDocument();
    expect(document.activeElement?.getAttribute('aria-label')).toBe('Message input');
    await screen.rerender(ui([queued('s1'), queued('s2')]));
    await expect.element(screen.getByText(/^2 scheduled/)).toBeVisible();
    await screen.getByRole('button', { name: 'Hide scheduled messages' }).click();
    await expect.element(screen.getByTestId('scheduled-strip')).not.toBeInTheDocument();
    await screen.rerender(ui([queued('s1', { state: 'failed' }), queued('s2')]));
    await expect.element(screen.getByText("1 couldn't be sent · 1 scheduled")).toBeVisible();
    await screen.rerender(ui([queued('s1', { state: 'failed' })]));
    await expect.element(screen.getByText("1 couldn't be sent", { exact: true })).toBeVisible();
  });
});
