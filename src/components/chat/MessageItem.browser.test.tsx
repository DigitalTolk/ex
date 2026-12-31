import { describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { BrowserRouter } from 'react-router-dom';
import { MessageItem } from './MessageItem';
import { expectPaintedAtCenter } from '@/test/browser-assertions';
import { dispatchEditMessage } from '@/lib/window-events';
import type { Message } from '@/types';
import { hoverRow } from '@/test/hover';

// The toasts a row raises, as showToast was called.
const toastListeners = vi.hoisted(() => new Set<(detail: { message: string }) => void>());
vi.mock('@/lib/toast', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/toast')>()),
  showToast: (message: string) => {
    for (const listener of toastListeners) listener({ message });
  },
}));

const useAttachmentsBatchMock = vi.hoisted(() => vi.fn(() => ({ map: new Map(), isLoading: false })));

const toggleReactionMutate = vi.hoisted(() => vi.fn());
vi.mock('@/hooks/useMessages', () => ({
  usePendingMessageActions: () => ({ retry: vi.fn(), discard: vi.fn() }),
  useEditMessage: () => ({ mutate: vi.fn(), isPending: false }),
  useDeleteMessage: () => ({ mutate: vi.fn(), isPending: false }),
  useToggleReaction: () => ({ mutate: toggleReactionMutate, isPending: false }),
  useSetPinned: () => ({ mutate: vi.fn(), isPending: false }),
  useSetNoUnfurl: () => ({ mutate: vi.fn(), isPending: false }),
}));

vi.mock('@/hooks/useEmoji', () => ({
  useEmojis: () => ({ data: [] }),
  useEmojiMap: () => ({ data: {} }),
}));

vi.mock('@/hooks/useAttachments', () => ({
  uploadAttachment: vi.fn(),
  useDeleteDraftAttachment: () => ({ mutateAsync: vi.fn(), mutate: vi.fn(), isPending: false }),
  useAttachment: () => ({ data: undefined, isLoading: false }),
  useAttachmentsBatch: (...args: unknown[]) => useAttachmentsBatchMock(...args),
}));

function renderWithProviders(ui: React.ReactElement) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <BrowserRouter>{ui}</BrowserRouter>
    </QueryClientProvider>,
  );
}

function makeMessage(overrides: Partial<Message> = {}): Message {
  return {
    id: 'msg-1',
    parentID: 'channel-1',
    authorID: 'user-1',
    body: 'Hello world',
    createdAt: '2026-04-24T10:30:00Z',
    ...overrides,
  };
}

describe('MessageItem browser behavior', () => {
  it('shows its hover toolbar above the message, or at the top of the pane when the top of the message is out of view', async () => {
    if (window.innerWidth <= 767) return;
    await renderWithProviders(
      <div data-testid="pane" style={{ height: 200, overflowY: 'auto' }}>
        <div style={{ height: 100 }} />
        <MessageItem message={makeMessage({ body: Array.from({ length: 30 }, (_, i) => `Line ${i}`).join('\n\n') })} authorName="Alice" isOwn={false} channelId="channel-1" />
      </div>,
    );
    const pane = document.querySelector<HTMLElement>('[data-testid="pane"]')!;
    const row = document.querySelector<HTMLElement>('[data-message-id]')!;
    await hoverRow(row);
    const bar = () => document.querySelector('[role="toolbar"][aria-label="Message actions"]')!.getBoundingClientRect();
    // It touches the row, so the pointer can get to it, and covers none of it.
    const overlap = bar().bottom - row.getBoundingClientRect().top;
    expect(overlap).toBeGreaterThan(0);
    expect(overlap).toBeLessThanOrEqual(4);
    pane.scrollTop = 300;
    expect(row.getBoundingClientRect().top).toBeLessThan(pane.getBoundingClientRect().top);
    expect(Math.round(bar().top - pane.getBoundingClientRect().top)).toBe(4);
  });

  it('opens the desktop inline message editor after an empty settled attachment lookup', async () => {
    if (window.innerWidth <= 767) return;
    useAttachmentsBatchMock.mockReturnValue({ map: new Map(), isLoading: false });
    const screen = await renderWithProviders(
      <MessageItem
        message={makeMessage({ attachmentIDs: ['missing-attachment'] })}
        authorName="Alice"
        isOwn={true}
        channelId="channel-1"
        currentUserId="user-1"
      />,
    );

    dispatchEditMessage({ messageId: 'msg-1' });

    const editor = screen.getByTestId('inline-edit');
    await expect.element(editor).toBeVisible();
    await expect.element(screen.getByLabelText('Message input')).toBeVisible();
    expect(document.body.textContent).not.toContain('Loading');
  });

  it('renders quick-reaction shortcuts in the desktop toolbar and reacts on click', async () => {
    if (window.innerWidth <= 767) return;
    toggleReactionMutate.mockClear();
    const screen = await renderWithProviders(
      <MessageItem
        message={makeMessage()}
        authorName="Alice"
        isOwn={false}
        channelId="channel-1"
        currentUserId="user-2"
        quickReactions={[':tada:', ':smile:']}
      />,
    );
    // The toolbar mounts on hover.
    await hoverRow(document.querySelector('[data-message-id]'));
    const btn = screen.getByRole('button', { name: 'React with :tada:' });
    await expect.element(btn).toBeInTheDocument();
    await btn.click();
    expect(toggleReactionMutate).toHaveBeenCalledWith(expect.objectContaining({ emoji: ':tada:' }));
  });

  it('truncates a marathon author name to one line at mobile width (no overflow)', async () => {
    useAttachmentsBatchMock.mockReturnValue({ map: new Map(), isLoading: false });
    const screen = await renderWithProviders(
      <div data-testid="msg-frame" style={{ width: 360 }}>
        <MessageItem
          message={makeMessage()}
          authorName="Extraordinarily Long Webhook Author Name That Goes On And On Forever"
          isOwn={false}
          channelId="channel-1"
          currentUserId="user-2"
        />
      </div>,
    );
    const frame = screen.getByTestId('msg-frame').element() as HTMLElement;
    // The header row (name + timestamp) must not push the message wider than
    // its container…
    expect(frame.scrollWidth).toBeLessThanOrEqual(frame.clientWidth);
    // …and the name itself truncates to a single line instead of wrapping.
    const name = frame.querySelector('span.truncate.font-semibold') as HTMLElement;
    expect(name).not.toBeNull();
    expect(name.getClientRects().length).toBe(1);
  });

  it('keeps the mobile long-press action sheet above the bottom composer', async () => {
    if (window.innerWidth > 767) return;

    await renderWithProviders(
      <>
        <div style={{ position: 'relative', zIndex: 0, transform: 'translateZ(0)' }}>
          <MessageItem
            message={makeMessage()}
            authorName="Alice"
            isOwn={true}
            channelId="channel-1"
            currentUserId="user-1"
          />
        </div>
        <div
          data-testid="bottom-composer"
          style={{
            position: 'fixed',
            inset: 'auto 0 0 0',
            zIndex: 60,
            height: 180,
            background: 'rgb(220, 38, 38)',
            color: 'white',
          }}
        >
          Write to ~general
        </div>
      </>,
    );

    const row = document.querySelector('[data-message-id]'); // the hover toolbar never mounts on touch
    expect(row).not.toBeNull();
    row!.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, pointerType: 'touch' }));

    // Wait for the sheet to mount AND its 180ms slide-up entrance to
    // settle. Reading getBoundingClientRect mid-animation can return
    // a transformed rect with top === innerHeight (translateY(100%) at
    // animation start), producing a flake under CPU contention. We
    // therefore wait until either the animation is no longer running
    // or two consecutive frames report the same top value.
    await vi.waitFor(() => {
      const actions = document.querySelector('[data-testid="mobile-message-actions"]') as HTMLElement | null;
      expect(actions).not.toBeNull();
      const animations = typeof actions!.getAnimations === 'function' ? actions!.getAnimations() : [];
      const stillRunning = animations.some((anim) => anim.playState === 'running');
      expect(stillRunning).toBe(false);
      expect(actions!.getBoundingClientRect().top).toBeLessThan(window.innerHeight);
    }, { timeout: 2000 });

    const sheet = document.querySelector('[data-testid="mobile-message-actions"]') as HTMLElement;
    expect(sheet.parentElement?.parentElement).toBe(document.body);
    expectPaintedAtCenter(sheet, '[data-testid="mobile-message-actions"]');
  });

  it('routes mobile edit immediately even when an attachment lookup has settled empty', async () => {
    if (window.innerWidth > 767) return;
    useAttachmentsBatchMock.mockReturnValue({ map: new Map(), isLoading: false });
    const onEditMessage = vi.fn();
    const screen = await renderWithProviders(
      <MessageItem
        message={makeMessage({ attachmentIDs: ['missing-attachment'] })}
        authorName="Alice"
        isOwn={true}
        channelId="channel-1"
        currentUserId="user-1"
        onEditMessage={onEditMessage}
      />,
    );

    const row = document.querySelector('[data-message-id]'); // the hover toolbar never mounts on touch
    expect(row).not.toBeNull();
    row!.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, pointerType: 'touch' }));

    // 2s, not 1s: the sheet opens only after the MESSAGE_LONG_PRESS_MS hold,
    // and webkit under full-suite CPU load can eat the rest of a 1s window
    // (same rationale as the entrance-animation wait above).
    await vi.waitFor(() => {
      expect(document.querySelector('[data-testid="mobile-message-actions"]')).not.toBeNull();
    }, { timeout: 2000 });
    await screen.getByText('Edit').click();

    await vi.waitFor(() => {
      expect(onEditMessage).toHaveBeenCalledWith(expect.objectContaining({ id: 'msg-1' }));
      expect(document.body.textContent).not.toContain('Loading');
    });
  });

  it('renders reaction badges with their counts', async () => {
    await renderWithProviders(
      <MessageItem
        message={makeMessage({ reactions: { ':thumbsup:': ['user-2', 'user-3'] } })}
        authorName="Alice"
        isOwn={false}
        channelId="channel-1"
        currentUserId="user-1"
      />,
    );
    await vi.waitFor(() => {
      const badge = document.querySelector('[data-testid="reaction-badge"]');
      expect(badge).not.toBeNull();
      expect(badge!.textContent).toContain('2');
    });
    // Mobile chips get a little more padding with a smaller glyph; desktop
    // stays compact with the md glyph. In BOTH cases the chip must not
    // outgrow the add-reaction button beside it (the user-visible rule).
    const badge = document.querySelector('[data-testid="reaction-badge"]') as HTMLElement;
    const style = getComputedStyle(badge);
    if (window.innerWidth <= 767) {
      expect(parseFloat(style.paddingTop)).toBeGreaterThanOrEqual(2);
      expect(parseFloat(style.paddingLeft)).toBeGreaterThanOrEqual(8);
    } else {
      expect(parseFloat(style.paddingTop)).toBe(0);
      expect(parseFloat(style.paddingLeft)).toBe(6);
    }
    const addButton = document.querySelector('[aria-label="Add another reaction"]') as HTMLElement;
    expect(addButton).not.toBeNull();
    expect(badge.getBoundingClientRect().height).toBeLessThanOrEqual(
      addButton.getBoundingClientRect().height,
    );
  });

  it('mobile: long-pressing a reaction chip lists who reacted without toggling', async () => {
    if (window.innerWidth > 767) return;
    toggleReactionMutate.mockClear();
    const toasts: Array<{ message: string }> = [];
    const onToast = (detail: { message: string }) => toasts.push(detail);
    toastListeners.add(onToast);
    try {
      await renderWithProviders(
        <MessageItem
          message={makeMessage({ reactions: { ':thumbsup:': ['user-2', 'user-3'] } })}
          authorName="Alice"
          isOwn={false}
          channelId="channel-1"
          currentUserId="user-1"
          userMap={{ get: (id: string) => ({ displayName: id === 'user-2' ? 'Bob' : 'Carol' }) }}
        />,
      );
      const badge = document.querySelector('[data-testid="reaction-badge"]') as HTMLElement;
      badge.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, pointerType: 'touch' }));
      // The reactor list surfaces as a toast (the hover tooltip is
      // unreachable on touch).
      await vi.waitFor(() => expect(toasts.length).toBe(1), { timeout: 1500 });
      expect(toasts[0].message).toContain('Bob');
      expect(toasts[0].message).toContain('reacted with');
      // The chip press must NOT arm the row's long-press action sheet.
      expect(document.querySelector('[data-testid="mobile-message-actions"]')).toBeNull();
      // The click a touch release fires is swallowed: peeking at reactors
      // must not toggle the viewer's reaction.
      badge.dispatchEvent(new PointerEvent('pointerup', { bubbles: true, pointerType: 'touch' }));
      badge.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }));
      expect(toggleReactionMutate).not.toHaveBeenCalled();
      // A plain tap afterwards still toggles.
      badge.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }));
      expect(toggleReactionMutate).toHaveBeenCalledTimes(1);
    } finally {
      toastListeners.delete(onToast);
    }
  });

  // Touch has no tooltip, so the long-press toast carries the watcher note.
  it('mobile: the long-press toast says whose watcher brought an agent', async () => {
    if (window.innerWidth > 767) return;
    const toasts: Array<{ message: string }> = [];
    const onToast = (detail: { message: string }) => toasts.push(detail);
    toastListeners.add(onToast);
    try {
      await renderWithProviders(
        <MessageItem
          message={makeMessage({
            reactions: { '👀': ['agent-gg', 'agent-qib'] },
            agentWatchers: { 'agent-gg': 'user-1', 'agent-qib': 'user-2' },
          })}
          authorName="Alice"
          isOwn={false}
          channelId="channel-1"
          currentUserId="user-1"
          userMap={{ get: (id: string) => ({ displayName: { 'agent-gg': 'gg', 'agent-qib': 'qib', 'user-2': 'Bob' }[id] ?? id }) }}
        />,
      );
      const badge = document.querySelector('[data-testid="reaction-badge"]') as HTMLElement;
      badge.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, pointerType: 'touch' }));
      await vi.waitFor(() => expect(toasts.length).toBe(1), { timeout: 1500 });
      expect(toasts[0].message).toBe('gg, qib reacted with 👀 · gg for you, qib for Bob');
      badge.dispatchEvent(new PointerEvent('pointerup', { bubbles: true, pointerType: 'touch' }));
    } finally {
      toastListeners.delete(onToast);
    }
  });

  it('invokes onReplyInThread from the desktop thread-reply action on hover', async () => {
    if (window.innerWidth <= 767) return;
    const onReplyInThread = vi.fn();
    await renderWithProviders(
      <MessageItem
        message={makeMessage()}
        authorName="Alice"
        isOwn={false}
        channelId="channel-1"
        currentUserId="user-1"
        onReplyInThread={onReplyInThread}
      />,
    );
    const row = document.querySelector('[data-message-id]') as HTMLElement;
    await hoverRow(row); // the toolbar mounts on hover
    // The desktop hover toolbar exposes the reply control; click the first
    // visible "Reply in thread" button.
    const replyBtn = Array.from(document.querySelectorAll('button[aria-label="Reply in thread"]'))
      .find((b) => (b as HTMLElement).offsetParent !== null) as HTMLButtonElement | undefined;
    expect(replyBtn).toBeDefined();
    replyBtn!.click();
    expect(onReplyInThread).toHaveBeenCalledWith('msg-1');
  });

  it('renders a message in a conversation context (builds the conversation deep-link)', async () => {
    await renderWithProviders(
      <MessageItem
        message={makeMessage({ parentID: 'conv-1', parentType: 'conversation' })}
        authorName="Bob"
        isOwn={false}
        conversationId="conv-1"
        currentUserId="user-1"
      />,
    );
    // The conversation branch of the deep-link builder runs (slug is absent,
    // conversationId present); the row renders its body either way.
    await vi.waitFor(() => {
      expect(document.body.textContent).toContain('Hello world');
    });
  });

  it('renders a deleted message tombstone instead of the body', async () => {
    await renderWithProviders(
      <MessageItem
        message={makeMessage({ deleted: true, body: '' })}
        authorName="Alice"
        isOwn={false}
        channelId="channel-1"
        currentUserId="user-1"
      />,
    );
    await vi.waitFor(() => {
      expect(document.body.textContent).toMatch(/deleted/i);
    });
  });

  it('shows the full avatar + name header for the first message of a group', async () => {
    const screen = await renderWithProviders(
      <MessageItem
        message={makeMessage({ body: 'first of group' })}
        firstInGroup
        authorName="Alice"
        isOwn={false}
        channelId="channel-1"
        currentUserId="user-1"
      />,
    );
    await expect.element(screen.getByText('Alice')).toBeVisible();
    // The first message keeps a real timestamp header, not a gutter stand-in.
    expect(document.querySelector('[data-testid="group-time-gutter"]')).toBeNull();
  });

  it('renders a compact continuation (no name header, hover-only gutter time) when grouped', async () => {
    await renderWithProviders(
      <MessageItem
        message={makeMessage({ body: 'second of group' })}
        firstInGroup={false}
        authorName="Alice"
        isOwn={false}
        channelId="channel-1"
        currentUserId="user-1"
      />,
    );
    await vi.waitFor(() => {
      expect(document.body.textContent).toContain('second of group');
    });
    // Author name header is suppressed on a continuation row…
    expect(document.body.textContent).not.toContain('Alice');
    // …replaced by the gutter timestamp element, whose visibility is tied to
    // row hover via an opacity class (covered across the hovered desktop and
    // non-hovered mobile browser projects).
    const gutter = document.querySelector('[data-testid="group-time-gutter"]');
    expect(gutter).not.toBeNull();
    const time = gutter?.querySelector('time');
    expect(time).not.toBeNull();
    expect(time?.className).toMatch(/opacity-(0|100)/);
  });

  it('a grouped (headerless) message still surfaces its edited marker', async () => {
    await renderWithProviders(
      <MessageItem
        message={makeMessage({ body: 'fixed a typo', editedAt: '2026-07-13T10:00:00Z' })}
        firstInGroup={false}
        authorName="Alice"
        isOwn={false}
        channelId="channel-1"
        currentUserId="user-1"
      />,
    );
    await vi.waitFor(() => {
      expect(document.body.textContent).toContain('fixed a typo');
    });
    // No header row to carry "(edited)" — the marker renders under the body.
    const marker = document.querySelector('[data-testid="grouped-edited-marker"]');
    expect(marker).not.toBeNull();
    expect(marker?.textContent).toBe('(edited)');
  });

  // A message you set a reminder on carries a ⏰: in the header beside the
  // time, or at the end of a grouped (headerless) message's text, after any
  // "(edited)".
  it('marks a message you have a reminder on, with a header or without', async () => {
    const reminder = { id: 'r-1', userID: 'user-1', messageID: 'msg-1', parentID: 'channel-1', parentType: 'channel' as const, remindAt: '2099-01-01T09:00:00Z', createdAt: '' };
    const { rerender } = await renderWithProviders(
      <MessageItem message={makeMessage()} firstInGroup authorName="Alice" isOwn={false} channelId="channel-1" currentUserId="user-1" reminder={reminder} />,
    );
    await vi.waitFor(() => expect(document.querySelector('[data-testid="message-reminder-mark"]')).not.toBeNull());

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    await rerender(
      <QueryClientProvider client={qc}>
        <BrowserRouter>
          <MessageItem message={makeMessage({ body: 'fixed a typo', editedAt: '2026-07-13T10:00:00Z' })} firstInGroup={false} authorName="Alice" isOwn={false} channelId="channel-1" currentUserId="user-1" reminder={reminder} />
        </BrowserRouter>
      </QueryClientProvider>,
    );
    await vi.waitFor(() => expect(document.querySelector('[data-testid="grouped-edited-marker"]')).not.toBeNull());
    expect(document.querySelectorAll('[data-testid="message-reminder-mark"]')).toHaveLength(1);

    await rerender(
      <QueryClientProvider client={qc}>
        <BrowserRouter>
          <MessageItem message={makeMessage({ body: 'pristine' })} firstInGroup={false} authorName="Alice" isOwn={false} channelId="channel-1" currentUserId="user-1" reminder={reminder} />
        </BrowserRouter>
      </QueryClientProvider>,
    );
    await vi.waitFor(() => expect(document.body.textContent).toContain('pristine'));
    expect(document.querySelector('[data-testid="grouped-edited-marker"]')).toBeNull();
    expect(document.querySelector('[data-testid="message-reminder-mark"]')).not.toBeNull();
  });

  it('an unedited grouped message shows no edited marker', async () => {
    await renderWithProviders(
      <MessageItem
        message={makeMessage({ body: 'pristine' })}
        firstInGroup={false}
        authorName="Alice"
        isOwn={false}
        channelId="channel-1"
        currentUserId="user-1"
      />,
    );
    await vi.waitFor(() => {
      expect(document.body.textContent).toContain('pristine');
    });
    expect(document.querySelector('[data-testid="grouped-edited-marker"]')).toBeNull();
  });

  it('the header timestamp never wraps onto a second row, even with a long author name', async () => {
    await renderWithProviders(
      <MessageItem
        message={makeMessage({ body: 'hello' })}
        firstInGroup
        authorName="An Extremely Long Authorname That Forces The Header To Squeeze Everything Else"
        isOwn={false}
        channelId="channel-1"
        currentUserId="user-1"
      />,
    );
    let time: HTMLTimeElement | null = null;
    await vi.waitFor(() => {
      time = document.querySelector('time');
      expect(time).not.toBeNull();
    });
    const rect = (time as unknown as HTMLElement).getBoundingClientRect();
    // One line of text-xs is ~16px; a wrapped label would double that.
    expect(rect.height).toBeLessThan(24);
    expect(getComputedStyle(time as unknown as HTMLElement).whiteSpace).toBe('nowrap');
  });
});
