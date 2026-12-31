import { beforeEach, describe, it, expect, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { BrowserRouter } from 'react-router-dom';
import { MessageItem } from './MessageItem';
import type { Message } from '@/types';
import { usePresenceStore } from '@/stores/presence';
import { applyLayoutTierClasses } from '@/lib/device';
import { MESSAGE_LONG_PRESS_MS } from '@/hooks/useLongPress';

const mockEditMutate = vi.fn();
const mockDeleteMutate = vi.fn();
const mockReactMutate = vi.fn();
const mockPinMutate = vi.fn();
const useAttachmentsBatchMock = vi.hoisted(() => vi.fn(() => ({ map: new Map(), isLoading: false })));

// The integration card fetches a webhook's owner when it opens; nothing else
// here reaches the API, and by default nothing answers.
const apiFetchMock = vi.hoisted(() => vi.fn((..._args: unknown[]) => new Promise<unknown>(() => {})));
vi.mock('@/lib/api', () => ({ apiFetch: (...args: unknown[]) => apiFetchMock(...args) }));

vi.mock('@/hooks/useMessages', () => ({
  useEditMessage: () => ({ mutate: mockEditMutate, isPending: false }),
  useDeleteMessage: () => ({ mutate: mockDeleteMutate, isPending: false }),
  useToggleReaction: () => ({ mutate: mockReactMutate, isPending: false }),
  useSetPinned: () => ({ mutate: mockPinMutate, isPending: false }),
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

// Mock the dropdown menu so menu items render directly in jsdom
vi.mock('@/components/ui/dropdown-menu');

function renderWithProviders(ui: React.ReactElement) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const result = render(
    <QueryClientProvider client={qc}>
      <BrowserRouter>{ui}</BrowserRouter>
    </QueryClientProvider>,
  );
  // The hover toolbar mounts on hover (MessageItem): hover the row so the
  // tests can reach its actions the way a pointer user does.
  const row = result.container.querySelector('[data-message-id]');
  // A hover is a mouse pointer entering the row (its pointer event's type
  // says it is a mouse, not a finger).
  if (row) fireEvent.pointerEnter(row, { pointerType: 'mouse' });
  return result;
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

function setMobileMatch(matches: boolean) {
  Object.defineProperty(window, 'matchMedia', {
    configurable: true,
    value: vi.fn(() => ({
      matches,
      media: '(max-width: 767px)',
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
    })),
  });
}

// The setup file's matchMedia (no phone width). Several tests switch to a
// phone and don't switch back; without this reset a desktop test shuffled
// after one of them rendered the phone layout.
const desktopMatchMedia = window.matchMedia;

describe('MessageItem', () => {
  beforeEach(() => {
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: desktopMatchMedia });
    delete window.Capacitor;
    useAttachmentsBatchMock.mockReset();
    useAttachmentsBatchMock.mockReturnValue({ map: new Map(), isLoading: false });
  });

  it('renders author name and message body', () => {
    renderWithProviders(
      <MessageItem
        message={makeMessage()}
        authorName="Alice Johnson"
        isOwn={false}
      />,
    );

    expect(screen.getByText('Alice Johnson')).toBeInTheDocument();
    expect(screen.getByText('Hello world')).toBeInTheDocument();
  });

  // One unreadable date must not take the whole chat down.
  it.each([true, false])('renders a message whose date cannot be read (first of its group: %s)', (firstInGroup) => {
    renderWithProviders(
      <MessageItem message={makeMessage({ createdAt: 'soon' })} authorName="Alice" isOwn={false} firstInGroup={firstInGroup} />,
    );
    expect(screen.getByText('Hello world')).toBeInTheDocument();
    expect(screen.queryByText(/invalid/i)).not.toBeInTheDocument();
  });

  it('renders attachment-only messages on mobile', () => {
    setMobileMatch(true);
    useAttachmentsBatchMock.mockReturnValue({
      map: new Map([
        ['att-mobile', {
          id: 'att-mobile',
          sha256: 'sha',
          filename: 'photo.png',
          contentType: 'image/png',
          size: 42,
          url: 'https://cdn/photo.png',
          thumbnailURL: 'https://cdn/photo-thumb.webp',
          squareThumbnailURL: 'https://cdn/photo-square.webp',
          createdBy: 'user-1',
          createdAt: '2026-04-24T10:30:00Z',
        }],
      ]),
      isLoading: false,
    });

    renderWithProviders(
      <MessageItem
        message={makeMessage({ body: '', attachmentIDs: ['att-mobile'] })}
        authorName="Alice Johnson"
        isOwn={false}
        channelId="channel-1"
      />,
    );

    expect(screen.getByLabelText('Open image photo.png')).toBeInTheDocument();
    expect(screen.getByAltText('photo.png')).toHaveClass('max-w-full');
    expect(useAttachmentsBatchMock).toHaveBeenCalledWith(
      ['att-mobile'],
      expect.objectContaining({
        parentID: 'channel-1',
        parentType: 'channel',
        messageID: 'msg-1',
      }),
    );
    setMobileMatch(false);
  });

  it('keeps rendered user and channel mention pills on the text baseline', () => {
    renderWithProviders(
      <MessageItem
        message={makeMessage({ body: '~[channel-1|general] hello @[user-2|Bob]' })}
        authorName="Alice Johnson"
        currentUserId="user-1"
        isOwn={false}
      />,
    );

    const channelPill = screen.getByTestId('channel-mention-pill');
    const userPill = screen.getByTestId('mention-pill');
    const userHoverTrigger = userPill.parentElement;

    expect(channelPill).toHaveClass('inline', 'align-baseline', 'leading-[inherit]');
    expect(userPill).toHaveClass('inline', 'align-baseline', 'leading-[inherit]');
    expect(userHoverTrigger).toHaveClass('inline', 'align-baseline');
    expect(userHoverTrigger).not.toHaveClass('inline-flex');
    expect(userHoverTrigger).not.toHaveClass('align-middle');
  });

  it('does not underline the author name on hover', () => {
    renderWithProviders(
      <MessageItem
        message={makeMessage()}
        authorName="Alice Johnson"
        isOwn={false}
      />,
    );

    expect(screen.getByText('Alice Johnson')).not.toHaveClass('hover:underline');
  });

  it('renders the online indicator on the author avatar', () => {
    // Presence now comes from the per-author store subscription, not a prop.
    usePresenceStore.getState().setUserOnline(makeMessage().authorID, true);
    renderWithProviders(
      <MessageItem
        message={makeMessage()}
        authorName="Alice Johnson"
        authorUserStatus={{ emoji: ':house:', text: 'Working from home' }}
        isOwn={false}
      />,
    );

    expect(screen.getByLabelText('Online')).toBeInTheDocument();
  });

  it('shows formatted time', () => {
    renderWithProviders(
      <MessageItem
        message={makeMessage({ createdAt: '2026-04-24T14:05:00Z' })}
        authorName="Alice"
        isOwn={false}
      />,
    );

    // The time element should be present with the dateTime attribute
    const timeEl = document.querySelector('time[datetime="2026-04-24T14:05:00Z"]');
    expect(timeEl).toBeInTheDocument();
  });

  it('does NOT show "(edited)" when editedAt is undefined', () => {
    renderWithProviders(
      <MessageItem
        message={makeMessage({ editedAt: undefined })}
        authorName="Alice"
        isOwn={false}
      />,
    );

    expect(screen.queryByText('(edited)')).not.toBeInTheDocument();
  });

  it('shows "(edited)" when editedAt is set', () => {
    renderWithProviders(
      <MessageItem
        message={makeMessage({ editedAt: '2026-04-24T11:00:00Z' })}
        authorName="Alice"
        isOwn={false}
      />,
    );

    expect(screen.getByText('(edited)')).toBeInTheDocument();
  });

  it('shows edit/delete buttons for own messages', async () => {
    const user = (await import('@testing-library/user-event')).default.setup();
    renderWithProviders(
      <MessageItem
        message={makeMessage()}
        authorName="Alice"
        isOwn={true}
      />,
    );

    // Edit/Delete are now inside a dropdown — open the "More actions" menu first.
    // The toolbar buttons carry lazy tooltips that mount their primitive on the
    // first hover (replacing the element), so hover first and click the element
    // that remains — the way a pointer reaches it.
    await user.hover(screen.getByLabelText('More actions'));
    await user.click(screen.getByLabelText('More actions'));
    expect(screen.getByText('Edit')).toBeInTheDocument();
    expect(screen.getByText('Delete')).toBeInTheDocument();
  });

  it('enters inline edit mode on desktop when an ex:edit-message event names this message and it is own', async () => {
    renderWithProviders(
      <MessageItem
        message={makeMessage({ id: 'msg-7' })}
        authorName="Alice"
        isOwn={true}
        currentUserId="user-1"
      />,
    );
    expect(screen.queryByTestId('inline-edit')).not.toBeInTheDocument();
    act(() => {
      window.dispatchEvent(
        new CustomEvent('ex:edit-message', { detail: { messageId: 'msg-7' } }),
      );
    });
    expect(await screen.findByTestId('inline-edit')).toBeInTheDocument();
  });

  it('asks the parent composer to edit on mobile instead of rendering inline', () => {
    const originalMatchMedia = window.matchMedia;
    setMobileMatch(true);
    try {
      const onEditMessage = vi.fn();
      const message = makeMessage({ id: 'msg-7' });
      renderWithProviders(
        <MessageItem
          message={message}
          authorName="Alice"
          isOwn={true}
          currentUserId="user-1"
          onEditMessage={onEditMessage}
        />,
      );
      act(() => {
        window.dispatchEvent(
          new CustomEvent('ex:edit-message', { detail: { messageId: 'msg-7' } }),
        );
      });
      expect(onEditMessage).toHaveBeenCalledWith(message);
      expect(screen.queryByTestId('inline-edit')).not.toBeInTheDocument();
    } finally {
      Object.defineProperty(window, 'matchMedia', { configurable: true, value: originalMatchMedia });
    }
  });

  it('does not handle edit events for other peoples messages', () => {
    const onEditMessage = vi.fn();
    renderWithProviders(
      <MessageItem
        message={makeMessage({ id: 'msg-7' })}
        authorName="Alice"
        isOwn={false}
        currentUserId="user-1"
        onEditMessage={onEditMessage}
      />,
    );
    act(() => {
      window.dispatchEvent(
        new CustomEvent('ex:edit-message', { detail: { messageId: 'msg-7' } }),
      );
    });
    expect(onEditMessage).not.toHaveBeenCalled();
  });

  it('ignores ex:edit-message events for other messages', () => {
    renderWithProviders(
      <MessageItem
        message={makeMessage({ id: 'msg-7' })}
        authorName="Alice"
        isOwn={true}
        currentUserId="user-1"
      />,
    );
    act(() => {
      window.dispatchEvent(
        new CustomEvent('ex:edit-message', { detail: { messageId: 'msg-other' } }),
      );
    });
    expect(screen.queryByTestId('inline-edit')).not.toBeInTheDocument();
  });

  it('does not show edit/delete buttons for other people\'s messages', () => {
    renderWithProviders(
      <MessageItem
        message={makeMessage()}
        authorName="Bob"
        isOwn={false}
      />,
    );

    // The "More actions" menu is rendered for everyone now (Copy link
    // and Pin work on any message), but Edit/Delete remain own-only.
    expect(screen.getByLabelText('More actions')).toBeInTheDocument();
    // Mocked DropdownMenuContent renders all items inline — we check
    // by presence of the labels themselves.
    expect(screen.queryByText('Edit')).not.toBeInTheDocument();
    expect(screen.queryByText('Delete')).not.toBeInTheDocument();
    // Pin and Copy link are still available.
    expect(screen.getByLabelText('Pin message')).toBeInTheDocument();
    expect(screen.getByLabelText('Copy link to message')).toBeInTheDocument();
  });

  it('renders author initials in avatar', () => {
    renderWithProviders(
      <MessageItem
        message={makeMessage()}
        authorName="Alice Johnson"
        isOwn={false}
      />,
    );

    expect(screen.getByText('AJ')).toBeInTheDocument();
  });

  it('renders reactions when present', () => {
    renderWithProviders(
      <MessageItem
        message={makeMessage({ reactions: { '👍': ['user-1', 'user-2'], '🎉': ['user-3'] } })}
        authorName="Alice"
        isOwn={false}
        currentUserId="user-1"
      />,
    );
    const list = screen.getByRole('list', { name: /reactions/i });
    expect(list).toBeInTheDocument();
    expect(screen.getByText('👍')).toBeInTheDocument();
    expect(screen.getByText('🎉')).toBeInTheDocument();
  });

  it('shows reaction count', () => {
    renderWithProviders(
      <MessageItem
        message={makeMessage({ reactions: { '👍': ['user-1', 'user-2', 'user-3'] } })}
        authorName="Alice"
        isOwn={false}
        currentUserId="user-1"
      />,
    );
    const reactionBtn = screen.getByRole('listitem');
    expect(reactionBtn).toHaveTextContent('👍');
    expect(reactionBtn).toHaveTextContent('3');
  });

  it('marks own reaction as pressed', () => {
    renderWithProviders(
      <MessageItem
        message={makeMessage({ reactions: { '👍': ['user-1'] } })}
        authorName="Alice"
        isOwn={false}
        currentUserId="user-1"
      />,
    );
    expect(screen.getByRole('listitem')).toHaveAttribute('aria-pressed', 'true');
  });

  it('clicking existing reaction toggles it', async () => {
    const user = (await import('@testing-library/user-event')).default.setup();
    mockReactMutate.mockClear();
    renderWithProviders(
      <MessageItem
        message={makeMessage({ reactions: { '👍': ['user-1'] } })}
        authorName="Alice"
        isOwn={false}
        channelId="channel-1"
        currentUserId="user-1"
      />,
    );
    // The chip's tooltip mounts lazily on first hover and swaps the chip
    // element; a browser hit-tests the click afresh, user-event does not,
    // so hover first and click the chip as it then is.
    await user.hover(screen.getByRole('listitem'));
    await user.click(screen.getByRole('listitem'));
    expect(mockReactMutate).toHaveBeenCalledWith({
      messageId: 'msg-1',
      parentMessageID: undefined,
      emoji: '👍',
      channelId: 'channel-1',
      conversationId: undefined,
      userID: 'user-1',
    });
  });

  it('opens emoji picker from reaction button and selecting an emoji calls toggle', async () => {
    const user = (await import('@testing-library/user-event')).default.setup();
    mockReactMutate.mockClear();
    renderWithProviders(
      <MessageItem
        message={makeMessage()}
        authorName="Alice"
        isOwn={false}
        channelId="channel-1"
        currentUserId="user-1"
      />,
    );
    // Hover first: the lazy tooltip remounts the button on first hover.
    await user.hover(screen.getByLabelText('Add reaction'));
    await user.click(screen.getByLabelText('Add reaction'));
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    // Picker opens on the first category; search to surface the generated
    // activity shortcode.
    await user.type(screen.getByLabelText('Search emojis'), 'tada');
    await user.click(within(screen.getByRole('dialog', { name: /Emoji picker/i })).getByLabelText('React with :tada:'));
    expect(mockReactMutate).toHaveBeenCalledWith({
      messageId: 'msg-1',
      parentMessageID: undefined,
      emoji: ':tada:',
      channelId: 'channel-1',
      conversationId: undefined,
      userID: 'user-1',
    });
  });

  it('opens message actions from long press on touch pointers', async () => {
    const reply = vi.fn();
    const impact = vi.fn().mockResolvedValue(undefined);
    window.Capacitor = {
      isNativePlatform: () => true,
      Plugins: { Haptics: { impact } },
    };
    renderWithProviders(
      <MessageItem
        message={makeMessage()}
        authorName="Alice"
        isOwn={true}
        channelId="channel-1"
        currentUserId="user-1"
        onReplyInThread={reply}
      />,
    );
    const row = screen.getByTestId('message-actions-trigger').closest('[data-message-id]')!;
    act(() => {
      fireEvent.pointerDown(row, { pointerType: 'touch' });
    });
    await act(async () => {
      await new Promise((resolve) => window.setTimeout(resolve, MESSAGE_LONG_PRESS_MS + 10));
    });
    const sheet = screen.getByTestId('mobile-message-actions');
    const overlay = sheet.parentElement!;
    expect(sheet).toBeInTheDocument();
    expect(impact).toHaveBeenCalledWith({ style: 'MEDIUM' });
    expect(overlay).toHaveClass('select-none', '[-webkit-touch-callout:none]', '[-webkit-user-select:none]');
    const contextMenu = new MouseEvent('contextmenu', { bubbles: true, cancelable: true });
    overlay.dispatchEvent(contextMenu);
    expect(contextMenu.defaultPrevented).toBe(true);
    // Reply is the leading tile of the action row, not a full-width bar.
    expect(within(sheet).getByRole('button', { name: 'Reply in thread' })).toHaveClass('flex-1', 'h-20');
    expect(within(sheet).getByLabelText('Copy message text')).toHaveClass('flex-1');
    expect(within(sheet).getByLabelText('Remind me about this message')).toHaveClass('flex-1');
    const reaction = within(sheet).getByLabelText('Add reaction');
    expect(reaction).toBeInTheDocument();
    expect(reaction).toHaveClass('rounded-full');
    expect(within(sheet).getByLabelText('Pin message')).toBeInTheDocument();
    expect(within(sheet).getByText('Edit')).toBeInTheDocument();
    expect(within(sheet).getByText('Delete')).toBeInTheDocument();
  });

  it('does not offer message editing when editing is disabled', async () => {
    const originalMatchMedia = window.matchMedia;
    setMobileMatch(true);
    try {
      renderWithProviders(
        <MessageItem
          message={makeMessage()}
          authorName="Alice"
          isOwn={true}
          channelId="channel-1"
          currentUserId="user-1"
          inThread
          disableEditing
        />,
      );

      expect(screen.queryByText('Edit')).not.toBeInTheDocument();
      const row = screen.getByTestId('message-actions-trigger').closest('[data-message-id]')!;
      act(() => {
        fireEvent.pointerDown(row, { pointerType: 'touch' });
      });
      await act(async () => {
        await new Promise((resolve) => window.setTimeout(resolve, MESSAGE_LONG_PRESS_MS + 10));
      });

      const sheet = screen.getByTestId('mobile-message-actions');
      expect(within(sheet).queryByText('Edit')).not.toBeInTheDocument();
      expect(within(sheet).getByText('Delete')).toBeInTheDocument();
    } finally {
      Object.defineProperty(window, 'matchMedia', { configurable: true, value: originalMatchMedia });
    }
  });

  it('keeps mobile long-press rows vertically pannable and suppresses native callout', () => {
    const originalMatchMedia = window.matchMedia;
    setMobileMatch(true);
    try {
      renderWithProviders(
        <MessageItem
          message={makeMessage()}
          authorName="Alice"
          isOwn={false}
          channelId="channel-1"
          currentUserId="user-1"
        />,
      );
      const row = screen.getByTestId('message-actions-trigger').closest('[data-message-id]')!;

      expect(row).toHaveClass('touch:touch-pan-y', 'touch:[-webkit-touch-callout:none]');
      const contextMenu = new MouseEvent('contextmenu', { bubbles: true, cancelable: true });
      act(() => {
        row.dispatchEvent(contextMenu);
      });
      expect(contextMenu.defaultPrevented).toBe(true);
    } finally {
      Object.defineProperty(window, 'matchMedia', { configurable: true, value: originalMatchMedia });
    }
  });

  describe('on a wide touch screen (iPad in the full tier)', () => {
    // jsdom runs at 1024px on a pinned touch device and matchMedia reports
    // no phone width, so these render the iPad layout: not mobile, but touch.
    it('edits inline from the long-press sheet instead of asking a phone composer', async () => {
      const onEditMessage = vi.fn();
      renderWithProviders(
        <MessageItem
          message={makeMessage()}
          authorName="Alice"
          isOwn={true}
          channelId="channel-1"
          currentUserId="user-1"
          onEditMessage={onEditMessage}
        />,
      );
      const row = screen.getByTestId('message-actions-trigger').closest('[data-message-id]')!;
      act(() => {
        fireEvent.pointerDown(row, { pointerType: 'touch' });
      });
      await act(async () => {
        await new Promise((resolve) => window.setTimeout(resolve, MESSAGE_LONG_PRESS_MS + 10));
      });

      const sheet = screen.getByTestId('mobile-message-actions');
      expect(sheet.parentElement).not.toHaveClass('md:hidden');
      fireEvent.click(within(sheet).getByText('Edit'));

      expect(await screen.findByTestId('inline-edit')).toBeInTheDocument();
      expect(onEditMessage).not.toHaveBeenCalled();
      expect(screen.queryByTestId('mobile-message-actions')).not.toBeInTheDocument();
    });

    it('opens the action sheet from a secondary click while touch is the only pointer', () => {
      renderWithProviders(
        <MessageItem
          message={makeMessage()}
          authorName="Alice"
          isOwn={false}
          channelId="channel-1"
          currentUserId="user-1"
        />,
      );
      const row = screen.getByTestId('message-actions-trigger').closest('[data-message-id]')!;
      expect(screen.getByRole('toolbar', { name: 'Message actions' })).toHaveClass('touch:hidden');

      const contextMenu = new MouseEvent('contextmenu', { bubbles: true, cancelable: true });
      act(() => {
        row.dispatchEvent(contextMenu);
      });

      expect(contextMenu.defaultPrevented).toBe(true);
      expect(screen.getByTestId('mobile-message-actions')).toBeInTheDocument();
    });

    it('does not open the action sheet for a deleted message', () => {
      renderWithProviders(
        <MessageItem
          message={makeMessage({ deleted: true })}
          authorName="Alice"
          isOwn={false}
          channelId="channel-1"
          currentUserId="user-1"
        />,
      );
      const row = document.querySelector('[data-message-id="msg-1"]')!;
      const contextMenu = new MouseEvent('contextmenu', { bubbles: true, cancelable: true });
      act(() => {
        row.dispatchEvent(contextMenu);
      });

      expect(contextMenu.defaultPrevented).toBe(true);
      expect(screen.queryByTestId('mobile-message-actions')).not.toBeInTheDocument();
    });

    it('brings the reaction picker up from the bottom, not out of the top-left corner', async () => {
      // The sheet hides itself while the picker opens, so the picker's trigger
      // has a zero-size rect: anchored to it the panel landed at (0,0).
      const user = (await import('@testing-library/user-event')).default.setup();
      renderWithProviders(
        <MessageItem
          message={makeMessage()}
          authorName="Alice"
          isOwn={false}
          channelId="channel-1"
          currentUserId="user-1"
        />,
      );
      const row = screen.getByTestId('message-actions-trigger').closest('[data-message-id]')!;
      act(() => {
        fireEvent.pointerDown(row, { pointerType: 'touch' });
      });
      await act(async () => {
        await new Promise((resolve) => window.setTimeout(resolve, MESSAGE_LONG_PRESS_MS + 10));
      });

      await user.click(within(screen.getByTestId('mobile-message-actions')).getByLabelText('Add reaction'));

      const portal = screen.getByTestId('popover-portal');
      expect(portal).toHaveAttribute('data-mobile-sheet', 'true');
      expect(portal.style.bottom).toBe('0px');
      expect(portal.style.top).toBe('');
    });

    it('keeps the hover toolbar closed on a finger tap once a trackpad is attached', () => {
      window.__EX_POINTER_DEVICE__ = true;
      try {
        const { container } = renderWithProviders(
          <MessageItem
            message={makeMessage()}
            authorName="Alice"
            isOwn={false}
            channelId="channel-1"
            currentUserId="user-1"
          />,
        );
        const row = container.querySelector('[data-message-id]') as HTMLElement;
        // renderWithProviders hovers the row; put the pointer back outside.
        fireEvent.pointerLeave(row, { pointerType: 'mouse' });
        expect(screen.queryByTestId('message-actions-trigger')).not.toBeInTheDocument();

        // A tap: the touch pointer arrives, then the browser replays mouseenter.
        fireEvent.pointerEnter(row, { pointerType: 'touch' });
        fireEvent.mouseEnter(row);
        expect(screen.queryByTestId('message-actions-trigger')).not.toBeInTheDocument();
        expect(row.dataset.hovered).toBeUndefined();
        fireEvent.pointerLeave(row, { pointerType: 'touch' });

        // A replayed mouseenter with no pointer event before it on this row
        // (the touch landed while the list scrolled and rows ignored it, or
        // the row mounted under the finger) is no hover either.
        fireEvent.mouseEnter(row);
        expect(row.dataset.hovered).toBeUndefined();

        // The trackpad itself still hovers.
        fireEvent.pointerEnter(row, { pointerType: 'mouse' });
        expect(screen.getByTestId('message-actions-trigger')).toBeInTheDocument();
        expect(row.dataset.hovered).toBe('true');
      } finally {
        delete window.__EX_POINTER_DEVICE__;
      }
    });

    // A phone keeps its touch UI with a pointer attached: the iPhone
    // simulator hands the Mac's cursor to the page as a real mouse, and its
    // clicks must not light the row up the way a desktop hover does.
    it('never hovers a row on the phone tier, even for a mouse pointer', () => {
      const originalWidth = window.innerWidth;
      const setWidth = (width: number) => Object.defineProperty(window, 'innerWidth', { configurable: true, value: width });
      setWidth(390);
      applyLayoutTierClasses();
      try {
        const { container } = renderWithProviders(
          <MessageItem
            message={makeMessage()}
            authorName="Alice"
            isOwn={false}
            channelId="channel-1"
            currentUserId="user-1"
          />,
        );
        const row = container.querySelector('[data-message-id]') as HTMLElement;
        fireEvent.pointerEnter(row, { pointerType: 'mouse' });
        expect(row.dataset.hovered).toBeUndefined();
        expect(screen.queryByTestId('message-actions-trigger')).not.toBeInTheDocument();
      } finally {
        setWidth(originalWidth);
        applyLayoutTierClasses();
      }
    });

    it('leaves the secondary click alone once a trackpad is attached (the hover toolbar is back)', () => {
      window.__EX_POINTER_DEVICE__ = true;
      renderWithProviders(
        <MessageItem
          message={makeMessage()}
          authorName="Alice"
          isOwn={false}
          channelId="channel-1"
          currentUserId="user-1"
        />,
      );
      const row = screen.getByTestId('message-actions-trigger').closest('[data-message-id]')!;
      const contextMenu = new MouseEvent('contextmenu', { bubbles: true, cancelable: true });
      act(() => {
        row.dispatchEvent(contextMenu);
      });

      expect(contextMenu.defaultPrevented).toBe(false);
      expect(screen.queryByTestId('mobile-message-actions')).not.toBeInTheDocument();
      // Long-press still works: an iPad user keeps reaching for the screen.
      act(() => {
        fireEvent.pointerDown(row, { pointerType: 'touch' });
      });
    });

    it('leaves the native context menu alone on a desktop device', () => {
      window.__EX_FORCE_DEVICE__ = 'desktop';
      try {
        renderWithProviders(
          <MessageItem
            message={makeMessage()}
            authorName="Alice"
            isOwn={false}
            channelId="channel-1"
            currentUserId="user-1"
          />,
        );
        const row = screen.getByTestId('message-actions-trigger').closest('[data-message-id]')!;
        const contextMenu = new MouseEvent('contextmenu', { bubbles: true, cancelable: true });
        act(() => {
          row.dispatchEvent(contextMenu);
        });

        expect(contextMenu.defaultPrevented).toBe(false);
        expect(screen.queryByTestId('mobile-message-actions')).not.toBeInTheDocument();
      } finally {
        window.__EX_FORCE_DEVICE__ = 'touch';
      }
    });
  });

  it('reacts from the sheet\'s one-tap row and closes it', async () => {
    const user = (await import('@testing-library/user-event')).default.setup();
    setMobileMatch(true);
    mockReactMutate.mockClear();
    renderWithProviders(
      <MessageItem
        message={makeMessage()}
        authorName="Alice"
        isOwn={false}
        channelId="channel-1"
        currentUserId="user-1"
      />,
    );
    const row = screen.getByTestId('message-actions-trigger').closest('[data-message-id]')!;
    act(() => {
      fireEvent.pointerDown(row, { pointerType: 'touch' });
    });
    await act(async () => {
      await new Promise((resolve) => window.setTimeout(resolve, MESSAGE_LONG_PRESS_MS + 10));
    });
    // No history: the stock set fills the row.
    const quick = within(screen.getByTestId('mobile-quick-reactions')).getAllByRole('button');
    expect(quick.map((button) => button.getAttribute('aria-label'))).toEqual([
      'React with :thumbsup:',
      'React with :white_check_mark:',
      'React with :eyes:',
      'React with :tada:',
      'React with :heart:',
      'React with :joy:',
    ]);
    await user.click(quick[0]);

    expect(mockReactMutate).toHaveBeenCalledWith(expect.objectContaining({ messageId: 'msg-1', emoji: ':thumbsup:' }));
    await waitFor(() => expect(screen.queryByTestId('mobile-message-actions')).not.toBeInTheDocument());
  });

  it('closes mobile reaction overlays after picking an emoji', async () => {
    const user = (await import('@testing-library/user-event')).default.setup();
    setMobileMatch(true);
    mockReactMutate.mockClear();
    renderWithProviders(
      <MessageItem
        message={makeMessage()}
        authorName="Alice"
        isOwn={false}
        channelId="channel-1"
        currentUserId="user-1"
      />,
    );
    const row = screen.getByTestId('message-actions-trigger').closest('[data-message-id]')!;
    act(() => {
      fireEvent.pointerDown(row, { pointerType: 'touch' });
    });
    await act(async () => {
      await new Promise((resolve) => window.setTimeout(resolve, MESSAGE_LONG_PRESS_MS + 10));
    });
    expect(document.body.style.overflow).toBe('hidden');
    expect(document.body.style.touchAction).toBe('');
    expect(document.body.style.overscrollBehavior).toBe('');

    await user.click(within(screen.getByTestId('mobile-message-actions')).getByLabelText('Add reaction'));
    expect(document.body.style.overflow).toBe('hidden');
    expect(document.body.style.touchAction).toBe('');
    expect(document.body.style.overscrollBehavior).toBe('');
    await user.type(screen.getByLabelText('Search emojis'), 'tada');
    await user.click(within(screen.getByRole('dialog', { name: /Emoji picker/i })).getByLabelText('React with :tada:'));

    expect(mockReactMutate).toHaveBeenCalledWith({
      messageId: 'msg-1',
      parentMessageID: undefined,
      emoji: ':tada:',
      channelId: 'channel-1',
      conversationId: undefined,
      userID: 'user-1',
    });
    expect(screen.queryByTestId('mobile-message-actions')).not.toBeInTheDocument();
    expect(screen.queryByTestId('popover-portal')).not.toBeInTheDocument();
    expect(document.querySelector('.fixed.inset-0')).toBeNull();
    expect(document.body.style.overflow).toBe('');
    expect(document.body.style.touchAction).toBe('');
    expect(document.body.style.overscrollBehavior).toBe('');

    const wheel = new WheelEvent('wheel', { bubbles: true, cancelable: true });
    row.dispatchEvent(wheel);
    expect(wheel.defaultPrevented).toBe(false);
    const touchMove = new TouchEvent('touchmove', { bubbles: true, cancelable: true });
    row.dispatchEvent(touchMove);
    expect(touchMove.defaultPrevented).toBe(false);
  });

  it('does not render reactions row when no reactions', () => {
    renderWithProviders(
      <MessageItem
        message={makeMessage()}
        authorName="Alice"
        isOwn={false}
        currentUserId="user-1"
      />,
    );
    expect(screen.queryByRole('list', { name: /reactions/i })).not.toBeInTheDocument();
  });

  it('renders Mattermost author overrides and message attachments', () => {
    renderWithProviders(
      <MessageItem
        message={makeMessage({
          authorID: 'webhook',
          body: 'Build finished',
          webhookUsername: 'CI Bot',
          webhookAvatarURL: '/api/v1/media/bot/avatar.png',
          messageAttachments: [{
            color: '#ff8000',
            pretext: 'Deploy',
            title: 'Report',
            title_link: 'https://example.com/report',
            text: '**Passed**',
            fields: [{ title: 'Status', value: 'OK', short: true }],
            image_url: '/api/v1/media/image/report.webp',
            thumb_url: '/api/v1/media/image/thumb.webp',
            footer: 'ci',
          }],
        })}
        authorName="Unknown"
        isOwn={false}
        currentUserId="user-1"
      />,
    );
    expect(screen.getByText('CI Bot')).toBeInTheDocument();
    // A webhook message is marked with a BOT badge (anti-phishing parity).
    expect(screen.getByLabelText('Bot')).toHaveTextContent('BOT');
    expect(screen.getByTestId('message-rich-attachment')).toBeInTheDocument();
    expect(screen.getByText('Report')).toHaveAttribute('href', 'https://example.com/report');
    expect(screen.getByText('Status')).toBeInTheDocument();
    expect(screen.getByText('OK')).toBeInTheDocument();
  });

  it('renders an emoji avatar for icon_emoji webhook messages', () => {
    renderWithProviders(
      <MessageItem
        message={makeMessage({
          authorID: 'webhook',
          body: 'Ship it',
          webhookUsername: 'Release Bot',
          webhookIconEmoji: 'tada',
        })}
        authorName="Unknown"
        isOwn={false}
        currentUserId="user-1"
      />,
    );
    const emojiAvatar = screen.getByTestId('webhook-emoji-avatar');
    expect(emojiAvatar).toHaveAttribute('aria-label', ':tada:');
    // Resolved to the unicode glyph rather than the default user avatar.
    expect(emojiAvatar).toHaveTextContent('🎉');
  });

  it("falls back to initials when ex can't draw the icon_emoji", () => {
    renderWithProviders(
      <MessageItem
        message={makeMessage({
          authorID: 'webhook',
          body: 'Checkout errors above 5%',
          webhookUsername: 'Incident bot',
          // Slack's name; ex's catalog calls it police_car_light.
          webhookIconEmoji: 'rotating_light',
        })}
        authorName="Unknown"
        isOwn={false}
        currentUserId="user-1"
      />,
    );
    expect(screen.queryByTestId('webhook-emoji-avatar')).not.toBeInTheDocument();
    expect(screen.queryByText(':rotating_light:')).not.toBeInTheDocument();
    expect(screen.getAllByText('IB').length).toBeGreaterThan(0);
  });

  it("shows a webhook root's identity for webhook replies in the thread bar", () => {
    renderWithProviders(
      <MessageItem
        message={makeMessage({
          authorID: 'webhook',
          body: 'Task failed',
          webhookUsername: 'Event Radar',
          replyCount: 2,
          recentReplyAuthorIDs: ['webhook'],
        })}
        authorName="Unknown"
        isOwn={false}
        currentUserId="user-1"
      />,
    );
    const avatar = screen.getByTestId('thread-action-avatar-webhook');
    expect(avatar).toHaveTextContent('ER');
    expect(avatar).not.toHaveTextContent('?');
  });

  it('omits the BOT badge for normal user messages', () => {
    renderWithProviders(
      <MessageItem
        message={makeMessage({ body: 'just a person' })}
        authorName="Alice"
        isOwn={false}
        currentUserId="user-1"
      />,
    );
    expect(screen.queryByLabelText('Bot')).not.toBeInTheDocument();
    expect(screen.queryByTestId('webhook-emoji-avatar')).not.toBeInTheDocument();
  });

  it('shows the integration profile card and never the creator avatar for webhook posts', async () => {
    apiFetchMock.mockImplementation((path: unknown) =>
      path === '/api/v1/users/creator-1' ? Promise.resolve({ id: 'creator-1', displayName: 'Günter' }) : new Promise(() => {}),
    );
    renderWithProviders(
      <MessageItem
        message={makeMessage({
          // A channel post is authored by the "webhook" sentinel, which no
          // user lookup resolves: the list passes "Unknown" for it.
          authorID: 'webhook',
          body: 'Deploy done',
          webhookUsername: 'CI Bot',
          webhookOwnerID: 'creator-1',
        })}
        authorName="Unknown"
        authorAvatarURL="/api/v1/media/creator/avatar.png"
        isOwn={false}
        currentUserId="user-1"
      />,
    );
    // No author avatar is rendered for the post.
    expect(document.querySelector('img[src="/api/v1/media/creator/avatar.png"]')).toBeNull();

    // Clicking the name opens the minimal integration card, naming the
    // webhook's owner, never "Unknown".
    fireEvent.click(screen.getByText('CI Bot'));
    expect(screen.getByTestId('hover-card-integration')).toBeInTheDocument();
    expect(
      await screen.findByText('This post was created by an integration from @Günter.'),
    ).toBeInTheDocument();
    expect(screen.queryByText(/@Unknown/)).not.toBeInTheDocument();
    apiFetchMock.mockReset();
    apiFetchMock.mockImplementation(() => new Promise(() => {}));
  });
});

// Server-backed frequently-used shelf: stub so opening the picker never hits the network.
vi.mock('@/lib/emoji-frequency', () => ({
  EMOJI_FREQUENCY_CHANGED_EVENT: 'emoji-frequency-changed',
  getFrequentEmojis: vi.fn(async () => []),
  recordEmojiUse: vi.fn(async () => {}),
}));
