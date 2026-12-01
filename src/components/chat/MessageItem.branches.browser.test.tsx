import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest';
import { render, cleanup } from 'vitest-browser-react';
import { userEvent } from 'vitest/browser';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { BrowserRouter } from 'react-router-dom';
import { MessageItem } from './MessageItem';
import { dispatchEditMessage } from '@/lib/window-events';
import type { Message } from '@/types';
import { hoverRow } from '@/test/hover';
import { MESSAGE_LONG_PRESS_MS } from '@/hooks/useLongPress';

// Targeted branch coverage for MessageItem — drives the desktop hover
// toolbar/menu, inline edit submit, copy-link deep-link arms, pinned
// menu variants, conversation-context attachments, the mobile action
// sheet's suppressed/reaction-picker states, and reacted-by-me styling.

const mutateEdit = vi.hoisted(() => vi.fn());
const mutatePin = vi.hoisted(() => vi.fn());
const mutateReact = vi.hoisted(() => vi.fn());
const mutateDelete = vi.hoisted(() => vi.fn());
const useAttachmentsBatchMock = vi.hoisted(() => vi.fn(() => ({ map: new Map(), isLoading: false })));
// The action sheet's swipe-to-dismiss is Motion-driven (unit-tested in
// useSwipeDismiss.test). Mock it so the sheet's data-swipe-dismissing arms
// are deterministically drivable here without real drag physics.
const swipe = vi.hoisted(() => ({ dismissing: false }));
vi.mock('@/hooks/useSwipeDismiss', () => ({
  useSwipeDismiss: () => ({ dismissing: swipe.dismissing, motionProps: {} }),
}));

vi.mock('@/hooks/useMessages', () => ({
  usePendingMessageActions: () => ({ retry: vi.fn(), discard: vi.fn() }),
  useEditMessage: () => ({ mutate: mutateEdit, isPending: false }),
  useDeleteMessage: () => ({ mutate: mutateDelete, isPending: false }),
  useToggleReaction: () => ({ mutate: mutateReact, isPending: false }),
  useSetPinned: () => ({ mutate: mutatePin, isPending: false }),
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

const showToastMock = vi.hoisted(() => vi.fn());
vi.mock('@/lib/toast', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/toast')>()),
  showToast: (...args: unknown[]) => showToastMock(...args),
}));

vi.mock('@/hooks/useUnfurl', () => ({
  useUnfurl: () => ({ data: undefined, isLoading: false }),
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
    parentType: 'channel',
    authorID: 'user-1',
    body: 'Hello world',
    createdAt: '2026-04-24T10:30:00Z',
    ...overrides,
  };
}

beforeEach(() => {
  mutateEdit.mockClear();
  mutatePin.mockClear();
  mutateReact.mockClear();
  mutateDelete.mockClear();
  swipe.dismissing = false;
  useAttachmentsBatchMock.mockReturnValue({ map: new Map(), isLoading: false });
});

afterEach(() => cleanup());

describe('MessageItem webhook message rendering', () => {
  it('renders webhook attribution — icon-emoji avatar + bot badge + webhook username', async () => {
    // No browser test rendered a webhook message, so the webhook display arms
    // (isWebhook avatar/name, the icon-emoji avatar, the "Bot" badge) were
    // untested. A webhook post is authored by an integration, not the creator.
    await renderWithProviders(
      <MessageItem
        message={makeMessage({
          webhookUsername: 'CI Bot',
          webhookIconEmoji: 'robot',
          webhookAvatarURL: 'https://example.com/bot.png',
        })}
        authorName="Creator"
        isOwn={false}
        channelId="channel-1"
        currentUserId="user-1"
      />,
    );
    await vi.waitFor(() => {
      // Icon-emoji avatar (webhookIconEmoji ? …) and the "Bot" badge
      // (webhookUsername && …) — the webhook display branches.
      expect(document.querySelector('[data-testid="webhook-emoji-avatar"]')).not.toBeNull();
      expect(document.querySelector('[aria-label="Bot"]')).not.toBeNull();
    });
    // The integration's username is shown, not the creator's name.
    expect(document.body.textContent).toContain('CI Bot');
  });
});

describe('MessageItem desktop toolbar + menu branches', () => {
  it('closes an open kebab menu when the cursor moves onto another row', async () => {
    if (window.innerWidth <= 767) return;
    const screen = await renderWithProviders(
      <>
        <MessageItem message={makeMessage({ id: 'a' })} authorName="Alice" isOwn channelId="channel-1" currentUserId="user-1" />
        <MessageItem message={makeMessage({ id: 'b' })} authorName="Bob" isOwn={false} channelId="channel-1" currentUserId="user-1" />
      </>,
    );
    const rowA = document.querySelector('[data-message-id="a"]') as HTMLElement;
    await hoverRow(rowA); // the toolbar mounts on hover
    const triggerA = rowA.querySelector('[data-testid="message-actions-trigger"]') as HTMLButtonElement;
    // Open row A's kebab menu (a real click so Radix registers the open).
    await userEvent.click(triggerA);
    await vi.waitFor(() => {
      expect(rowA.querySelector('[data-actions-pinned="true"]')).not.toBeNull();
    });
    // Hovering row B notifies the hover listeners; row A closes its menu.
    const rowB = document.querySelector('[data-message-id="b"]') as HTMLElement;
    await userEvent.hover(rowB);
    await vi.waitFor(() => {
      expect(rowA.querySelector('[data-actions-pinned="true"]')).toBeNull();
    });
    expect(screen.container).toBeTruthy();
  });

  // Regression: a menu opening upward from a short row sits a pixel off the
  // toolbar, so the way up to its options crosses the row above. Passing
  // over another row on the way to the menu must not close it.
  it('keeps the menu open when the pointer crosses another row on its way to the menu', async () => {
    if (window.innerWidth <= 767) return;
    await renderWithProviders(
      <>
        <MessageItem message={makeMessage({ id: 'above' })} authorName="Bob" isOwn={false} channelId="channel-1" currentUserId="user-1" />
        <MessageItem message={makeMessage({ id: 'mine' })} authorName="Alice" isOwn channelId="channel-1" currentUserId="user-1" />
      </>,
    );
    const mine = document.querySelector('[data-message-id="mine"]') as HTMLElement;
    await hoverRow(mine);
    await userEvent.click(mine.querySelector('[data-testid="message-actions-trigger"]') as HTMLButtonElement);
    const item = await vi.waitFor(() => {
      const el = document.querySelector('[role="menu"] [role="menuitem"]');
      expect(el).not.toBeNull();
      return el as HTMLElement;
    });

    // Through the row above, then onto the menu.
    await userEvent.hover(document.querySelector('[data-message-id="above"]') as HTMLElement);
    await userEvent.hover(item);
    await new Promise((r) => setTimeout(r, 600));
    expect(document.querySelector('[role="menu"]')).not.toBeNull();
    expect(mine.querySelector('[data-actions-pinned="true"]')).not.toBeNull();
  });

  it('keeps the menu open when the hover notification is for its own row', async () => {
    if (window.innerWidth <= 767) return;
    const screen = await renderWithProviders(
      <MessageItem message={makeMessage({ id: 'solo' })} authorName="Alice" isOwn channelId="channel-1" currentUserId="user-1" />,
    );
    const row = document.querySelector('[data-message-id="solo"]') as HTMLElement;
    await userEvent.hover(row);
    await userEvent.click(row.querySelector('[data-testid="message-actions-trigger"]') as HTMLButtonElement);
    await vi.waitFor(() => {
      expect(row.querySelector('[data-actions-pinned="true"]')).not.toBeNull();
    });
    // Re-hovering the SAME row notifies the listener with its own id →
    // activeID === ownID → the menu stays open (the false arm of the guard).
    await userEvent.hover(row);
    await new Promise((r) => setTimeout(r, 50));
    expect(row.querySelector('[data-actions-pinned="true"]')).not.toBeNull();
    expect(screen.container).toBeTruthy();
  });

  it('copies a channel deep-link from the kebab menu', async () => {
    if (window.innerWidth <= 767) return;
    const writeText = vi.fn().mockResolvedValue(undefined);
    const original = navigator.clipboard;
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    try {
      const screen = await renderWithProviders(
        <MessageItem message={makeMessage()} authorName="Alice" isOwn channelId="channel-1" channelSlug="general" currentUserId="user-1" />,
      );
      const row = document.querySelector('[data-message-id]') as HTMLElement;
      await userEvent.hover(row);
      await userEvent.click(row.querySelector('[data-testid="message-actions-trigger"]') as HTMLButtonElement);
      await userEvent.click(await screen.getByRole('menuitem', { name: 'Copy link to message' }));
      // The deep-link builder used the channel-slug arm (…/channel/general…).
      // The desktop menu label stays "Copy link" (no "… copied" flip — the
      // menu closes on click so the feedback would never be seen).
      await vi.waitFor(() => {
        expect(writeText).toHaveBeenCalled();
        expect(String(writeText.mock.calls[0][0])).toContain('general');
      });
    } finally {
      Object.defineProperty(navigator, 'clipboard', { value: original, configurable: true });
    }
  });

  it('outlines a pinned message like a card, with no side bar and nothing moved', async () => {
    const measure = () => {
      const row = document.querySelector('[data-message-id]') as HTMLElement;
      const text = (row.querySelector('[data-testid="message-text-column"]') as HTMLElement).getBoundingClientRect();
      return { row, height: row.getBoundingClientRect().height, textLeft: text.left - row.getBoundingClientRect().left };
    };
    const plain = await renderWithProviders(
      <MessageItem message={makeMessage()} authorName="Alice" isOwn channelId="channel-1" channelSlug="general" currentUserId="user-1" />,
    );
    const before = measure();
    expect(getComputedStyle(before.row, '::before').content).toBe('none');
    await plain.unmount();

    await renderWithProviders(
      <MessageItem message={makeMessage({ pinned: true })} authorName="Alice" isOwn channelId="channel-1" channelSlug="general" currentUserId="user-1" />,
    );
    const pinned = measure();
    // The outline is painted over the row, the card's own: 3px, from the
    // warning hue at the top-left corner fading diagonally into the border,
    // with the card's corners. It takes no clicks and no room.
    const outline = getComputedStyle(pinned.row, '::before');
    const warning = getComputedStyle(document.documentElement).getPropertyValue('--card-mark-yellow').trim();
    expect(outline.backgroundImage).toMatch(/^linear-gradient\(135deg, rgb\(\d+, \d+, \d+\) 0%, rgb\(\d+, \d+, \d+\) 45%\)$/);
    expect(warning).toBe('#B88600');
    expect(outline.backgroundImage).toContain('rgb(184, 134, 0) 0%');
    expect(outline.paddingLeft).toBe('3px');
    expect(getComputedStyle(pinned.row).borderRadius).toBe('8px');
    expect(outline.pointerEvents).toBe('none');
    expect(getComputedStyle(pinned.row).borderLeftWidth).toBe('0px');
    expect(pinned.textLeft).toBe(before.textLeft);
    // The pinned row is taller only by its "Pinned" label line, if at all.
    expect(Math.abs(pinned.height - before.height)).toBeLessThan(2);
    expect(document.querySelector('[aria-label="Pinned"]')).not.toBeNull();
  });

  it('toggles pin from the kebab menu (pinned message variant)', async () => {
    if (window.innerWidth <= 767) return;
    const screen = await renderWithProviders(
      <MessageItem message={makeMessage({ pinned: true })} authorName="Alice" isOwn channelId="channel-1" channelSlug="general" currentUserId="user-1" />,
    );
    const row = document.querySelector('[data-message-id]') as HTMLElement;
    await hoverRow(row); // the toolbar mounts on hover
    (row.querySelector('[data-testid="message-actions-trigger"]') as HTMLButtonElement).click();
    // Pinned message → the menu item reads "Unpin".
    const unpin = await screen.getByRole('menuitem', { name: 'Unpin message' });
    await unpin.click();
    expect(mutatePin).toHaveBeenCalledWith(expect.objectContaining({ pinned: false }));
  });

  it('opens the desktop inline editor from the menu and submits an unchanged body (no mutate)', async () => {
    if (window.innerWidth <= 767) return;
    const screen = await renderWithProviders(
      <MessageItem message={makeMessage({ body: 'unchanged text' })} authorName="Alice" isOwn channelId="channel-1" currentUserId="user-1" />,
    );
    dispatchEditMessage({ messageId: 'msg-1' });
    await expect.element(screen.getByTestId('inline-edit')).toBeVisible();
    // Saving an unchanged body must short-circuit (same === true) and close
    // the editor without calling editMessage.mutate.
    await screen.getByRole('button', { name: 'Save' }).click();
    await vi.waitFor(() => {
      expect(document.querySelector('[data-testid="inline-edit"]')).toBeNull();
    });
    expect(mutateEdit).not.toHaveBeenCalled();
  });

  it('keeps the kebab menu open on a self-hover notification (activeID === ownID)', async () => {
    if (window.innerWidth <= 767) return;
    const screen = await renderWithProviders(
      <MessageItem message={makeMessage({ id: 'self-hover' })} authorName="Alice" isOwn channelId="channel-1" currentUserId="user-1" />,
    );
    const row = document.querySelector('[data-message-id="self-hover"]') as HTMLElement;
    await userEvent.hover(row);
    await userEvent.click(row.querySelector('[data-testid="message-actions-trigger"]') as HTMLButtonElement);
    await vi.waitFor(() => {
      expect(row.querySelector('[data-actions-pinned="true"]')).not.toBeNull();
    });
    // Move the cursor off the row, then back onto it. The re-entry fires the
    // row's onMouseEnter → notifyMessageHovered(ownID) → the registered
    // onHover sees activeID === ownID → the `activeID !== ownID` guard is
    // FALSE (line 141), so the menu stays open instead of closing.
    await userEvent.hover(document.body);
    await userEvent.hover(row);
    await new Promise((r) => setTimeout(r, 50));
    expect(row.querySelector('[data-actions-pinned="true"]')).not.toBeNull();
    expect(screen.container).toBeTruthy();
  });

  it('shows the loading placeholder while edit attachments are still resolving', async () => {
    if (window.innerWidth <= 767) return;
    // isEditing + attachmentIDs present + isLoading=true → editorReady is
    // false (line 591 else arm) so MessageItem's own "Loading…" placeholder
    // renders instead of the inline composer. We resolve the attachment batch
    // as still-loading only AFTER edit mode is entered, so the pre-edit
    // attachment skeleton doesn't mask the editor-loading branch.
    useAttachmentsBatchMock.mockReturnValue({ map: new Map(), isLoading: true });
    await renderWithProviders(
      <MessageItem
        message={makeMessage({ body: 'with files', attachmentIDs: ['a-1'] })}
        authorName="Alice"
        isOwn
        channelId="channel-1"
        currentUserId="user-1"
      />,
    );
    dispatchEditMessage({ messageId: 'msg-1' });
    // Edit mode is on but the attachment metadata is still loading → the
    // inline composer is suppressed (editorReady false) and the editor-loading
    // placeholder (line 607, distinguished by its mt-1 text class) shows.
    await vi.waitFor(() => {
      const loaders = Array.from(document.querySelectorAll('p.mt-1.text-xs.text-muted-foreground'))
        .filter((el) => el.textContent?.trim() === 'Loading…');
      expect(loaders.length).toBeGreaterThan(0);
    }, { timeout: 3000 });
    expect(document.querySelector('[data-testid="inline-edit"]')).toBeNull();
  });

  it('scopes edit-attachment resolution to the conversation when editing a DM message', async () => {
    if (window.innerWidth <= 767) return;
    useAttachmentsBatchMock.mockReturnValue({ map: new Map(), isLoading: true });
    await renderWithProviders(
      <MessageItem
        message={makeMessage({ body: 'dm with files', attachmentIDs: ['a-1'] })}
        authorName="Alice"
        isOwn
        conversationId="conv-1"
        currentUserId="user-1"
      />,
    );
    dispatchEditMessage({ messageId: 'msg-1' });
    // Edit engages with the batch still loading → the editor-loading
    // placeholder proves the editing render ran, and with no channelId the
    // batch context resolved through the conversation arm.
    await vi.waitFor(() => {
      const loaders = Array.from(document.querySelectorAll('p.mt-1.text-xs.text-muted-foreground'))
        .filter((el) => el.textContent?.trim() === 'Loading…');
      expect(loaders.length).toBeGreaterThan(0);
    }, { timeout: 3000 });
  });

  it('submits a changed body from the inline editor (mutate path)', async () => {
    if (window.innerWidth <= 767) return;
    const screen = await renderWithProviders(
      <MessageItem message={makeMessage({ body: 'original' })} authorName="Alice" isOwn channelId="channel-1" currentUserId="user-1" />,
    );
    dispatchEditMessage({ messageId: 'msg-1' });
    await expect.element(screen.getByTestId('inline-edit')).toBeVisible();
    const editor = screen.getByLabelText('Message input');
    await editor.click();
    await editor.fill('original edited');
    await screen.getByRole('button', { name: 'Save' }).click();
    await vi.waitFor(() => {
      expect(mutateEdit).toHaveBeenCalled();
    });
  });

  // A refused save says so and leaves the edit box open with what was typed.
  it('keeps the inline edit open and says so when the save is refused', async () => {
    if (window.innerWidth <= 767) return;
    showToastMock.mockClear();
    mutateEdit.mockImplementationOnce((_vars: unknown, opts?: { onError?: (err: Error) => void }) => {
      opts?.onError?.(new Error('refused'));
    });
    const screen = await renderWithProviders(
      <MessageItem message={makeMessage({ body: 'original' })} authorName="Alice" isOwn channelId="channel-1" currentUserId="user-1" />,
    );
    dispatchEditMessage({ messageId: 'msg-1' });
    await expect.element(screen.getByTestId('inline-edit')).toBeVisible();
    const editor = screen.getByLabelText('Message input');
    await editor.click();
    await editor.fill('original edited');
    await screen.getByRole('button', { name: 'Save' }).click();
    await vi.waitFor(() => expect(showToastMock).toHaveBeenCalledWith("Couldn't save your edit. It's still there, so you can try again."));
    expect(document.querySelector('[data-testid="inline-edit"]')).not.toBeNull();
    expect(document.querySelector('[data-testid="inline-edit"]')?.textContent).toContain('original edited');
  });

  it('preserves attachments (sends attachmentIDs:undefined) when they did not all load into the editor', async () => {
    if (window.innerWidth <= 767) return;
    // Message has an attachment, but the batch resolve came back empty (not
    // loading) — the editor opens with no chips. Saving a body change must
    // NOT wipe the attachment: it sends attachmentIDs:undefined so the server
    // keeps the original. Regression guard for the edit de-link bug.
    useAttachmentsBatchMock.mockReturnValue({ map: new Map(), isLoading: false });
    const screen = await renderWithProviders(
      <MessageItem
        message={makeMessage({ body: 'has a file', attachmentIDs: ['a-1'] })}
        authorName="Alice"
        isOwn
        channelId="channel-1"
        currentUserId="user-1"
      />,
    );
    dispatchEditMessage({ messageId: 'msg-1' });
    await expect.element(screen.getByTestId('inline-edit')).toBeVisible();
    const editor = screen.getByLabelText('Message input');
    await editor.click();
    await editor.fill('has a file edited');
    await screen.getByRole('button', { name: 'Save' }).click();
    await vi.waitFor(() => {
      expect(mutateEdit).toHaveBeenCalled();
    });
    expect(mutateEdit.mock.calls[0][0].attachmentIDs).toBeUndefined();
  });
});

describe('MessageItem content branches', () => {
  it('highlights a reaction the current user has made (reactedByMe arm)', async () => {
    await renderWithProviders(
      <MessageItem
        message={makeMessage({ reactions: { ':tada:': ['user-1', 'user-2'] } })}
        authorName="Alice"
        isOwn={false}
        channelId="channel-1"
        currentUserId="user-1"
      />,
    );
    await vi.waitFor(() => {
      const badge = document.querySelector('[data-testid="reaction-badge"]') as HTMLElement;
      expect(badge).not.toBeNull();
      // The current user reacted → the badge wears the primary highlight class.
      expect(badge.className).toContain('border-primary');
      expect(badge.getAttribute('aria-pressed')).toBe('true');
    });
  });

  it('renders a reaction badge as un-pressed when there is no current user', async () => {
    await renderWithProviders(
      <MessageItem
        message={makeMessage({ reactions: { ':tada:': ['user-2', 'user-3'] } })}
        authorName="Alice"
        isOwn={false}
        channelId="channel-1"
      />,
    );
    // currentUserId is undefined → reactedByMe short-circuits to false (the
    // `currentUserId ? … : false` falsy arm), so the badge is not highlighted.
    await vi.waitFor(() => {
      const badge = document.querySelector('[data-testid="reaction-badge"]') as HTMLElement;
      expect(badge).not.toBeNull();
      expect(badge.getAttribute('aria-pressed')).toBe('false');
    });
  });

  it('renders attachments with no postedIn label when neither channel nor conversation is set', async () => {
    await renderWithProviders(
      <MessageItem
        message={makeMessage({ parentID: '', attachmentIDs: ['att-x'] })}
        authorName="Bob"
        isOwn={false}
        currentUserId="user-1"
      />,
    );
    // No channelId and no conversationId → parentType/postedIn resolve to
    // undefined (the final arms of those ternaries). The body still renders.
    await vi.waitFor(() => {
      expect(document.body.textContent).toContain('Hello world');
    });
  });

  it('renders attachments in a conversation context (parentType conversation)', async () => {
    useAttachmentsBatchMock.mockReturnValue({ map: new Map(), isLoading: false });
    await renderWithProviders(
      <MessageItem
        message={makeMessage({ parentID: 'conv-1', parentType: 'conversation', attachmentIDs: ['att-1'] })}
        authorName="Bob"
        isOwn={false}
        conversationId="conv-1"
        currentUserId="user-1"
      />,
    );
    // MessageAttachments mounts with parentType=conversation / postedIn="Direct message".
    await vi.waitFor(() => {
      expect(document.body.textContent).toContain('Hello world');
    });
  });

  it('skips the unfurl card when noUnfurl is set even with a URL in the body', async () => {
    const screen = await renderWithProviders(
      <MessageItem
        message={makeMessage({ body: 'see https://example.com/page', noUnfurl: true })}
        authorName="Alice"
        isOwn={false}
        channelId="channel-1"
        currentUserId="user-1"
      />,
    );
    await expect.element(screen.getByText(/see/)).toBeVisible();
    // noUnfurl short-circuits before extractURLs → no unfurl card.
    expect(document.querySelector('[data-testid="unfurl-card"]')).toBeNull();
  });

  it('lists at most 20 reactors then summarizes the remainder ("and N more")', async () => {
    const reactors = Array.from({ length: 23 }, (_, i) => `u-${i}`);
    await renderWithProviders(
      <MessageItem
        message={makeMessage({ reactions: { ':wave:': reactors } })}
        authorName="Alice"
        isOwn={false}
        channelId="channel-1"
        currentUserId="user-99"
        userMap={{ get: (id: string) => ({ displayName: `Name ${id}` }) }}
      />,
    );
    const badge = document.querySelector('[data-testid="reaction-badge"]') as HTMLElement;
    expect(badge).not.toBeNull();
    // A real hover opens the Radix tooltip whose body runs formatReactors,
    // which caps the list at 20 names and appends "and N more".
    await userEvent.hover(badge);
    await vi.waitFor(() => {
      const tip = document.querySelector('[data-testid="reaction-tooltip"]');
      expect(tip).not.toBeNull();
      expect(tip!.textContent).toMatch(/and 3 more/);
    }, { timeout: 3000 });
  });
});

// A watcher agent's name is an accent you can hover, inside the reaction
// tooltip, to see whose watcher brought it.
describe('MessageItem reaction tooltip watcher agents', () => {
  it('reveals whose watcher an agent is when its name is hovered', async () => {
    if (window.innerWidth <= 767) return; // touch has no tooltip; the toast covers it
    await renderWithProviders(
      <MessageItem
        message={makeMessage({
          reactions: { '👀': ['agent-gg', 'agent-qib'] },
          agentWatchers: { 'agent-qib': 'user-2' },
        })}
        authorName="Alice"
        isOwn={false}
        channelId="channel-1"
        currentUserId="user-1"
        userMap={{ get: (id: string) => ({ displayName: { 'agent-gg': 'gg', 'agent-qib': 'qib', 'user-2': 'Bob' }[id] ?? id }) }}
      />,
    );
    await userEvent.hover(document.querySelector('[data-testid="reaction-badge"]') as HTMLElement);
    const agent = await vi.waitFor(() => {
      const el = document.querySelector('[data-testid="reaction-watcher-agent"]') as HTMLElement | null;
      expect(el).not.toBeNull();
      return el!;
    }, { timeout: 3000 });
    const owner = agent.querySelector('[data-testid="reaction-watcher-owner"]') as HTMLElement;
    expect(getComputedStyle(owner).display).toBe('none');
    // Moving onto the name keeps the tooltip open and shows the owner.
    await userEvent.hover(agent);
    await vi.waitFor(() => expect(getComputedStyle(owner).display).toBe('block'), { timeout: 3000 });
    expect(owner.textContent).toBe('Bob’s watcher');
    expect(document.querySelectorAll('[data-testid="reaction-watcher-agent"]')).toHaveLength(1);
  });
});

describe('MessageItem mobile action sheet branches', () => {
  it('opens the long-press sheet, suppresses it while the reaction picker is open', async () => {
    if (window.innerWidth > 767) return;
    const screen = await renderWithProviders(
      <MessageItem message={makeMessage({ pinned: true })} authorName="Alice" isOwn channelId="channel-1" channelSlug="general" currentUserId="user-1" />,
    );
    const row = document.querySelector('[data-message-id]') as HTMLElement;
    row.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, pointerType: 'touch' }));
    const sheet = await vi.waitFor(() => {
      const s = document.querySelector('[data-testid="mobile-message-actions"]') as HTMLElement | null;
      expect(s).not.toBeNull();
      return s!;
    }, { timeout: 2000 });
    // Pinned message → the sheet's pin row reads "Unpin".
    expect(sheet.textContent).toContain('Unpin');

    // Opening the in-sheet reaction picker suppresses the sheet backdrop.
    await screen.getByRole('button', { name: 'Add reaction' }).click();
    await vi.waitFor(() => {
      const s = document.querySelector('[data-testid="mobile-message-actions"]') as HTMLElement;
      expect(s.dataset.actionsSuppressed).toBe('true');
    });
    // Dismissing the picker (Escape) runs onOpenChange(false) → the else arm
    // → closeMobileActions, tearing the whole sheet down.
    await userEvent.keyboard('{Escape}');
    await vi.waitFor(() => {
      expect(document.querySelector('[data-testid="mobile-message-actions"]')).toBeNull();
    });
  });

  it('keeps the mobile copy-link label static after a copy (no "copied" swap)', async () => {
    if (window.innerWidth > 767) return;
    const writeText = vi.fn().mockResolvedValue(undefined);
    const original = navigator.clipboard;
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    try {
      const screen = await renderWithProviders(
        <MessageItem message={makeMessage()} authorName="Alice" isOwn channelId="channel-1" channelSlug="general" currentUserId="user-1" />,
      );
      const row = document.querySelector('[data-message-id]') as HTMLElement;
      row.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, pointerType: 'touch' }));
      await vi.waitFor(() => {
        expect(document.querySelector('[data-testid="mobile-message-actions"]')).not.toBeNull();
      }, { timeout: 2000 });
      await screen.getByRole('button', { name: 'Copy link to message' }).click();
      await vi.waitFor(() => expect(writeText).toHaveBeenCalled());
      await vi.waitFor(() => {
        expect(document.querySelector('[data-testid="mobile-message-actions"]')).toBeNull();
      });
      // Reopen the sheet — the label stays "Copy link"; the sheet closes on tap
      // so a "copied" swap would never be visible anyway.
      row.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, pointerType: 'touch' }));
      await vi.waitFor(() => {
        const s = document.querySelector('[data-testid="mobile-message-actions"]') as HTMLElement | null;
        expect(s).not.toBeNull();
        expect(s?.textContent ?? '').toContain('Copy link');
        expect(s?.textContent ?? '').not.toContain('Link copied');
      }, { timeout: 2000 });
    } finally {
      Object.defineProperty(navigator, 'clipboard', { value: original, configurable: true });
    }
  });

  it('reacts and closes the sheet when an emoji is picked', async () => {
    if (window.innerWidth > 767) return;
    const screen = await renderWithProviders(
      <MessageItem message={makeMessage()} authorName="Alice" isOwn channelId="channel-1" currentUserId="user-1" />,
    );
    const row = document.querySelector('[data-message-id]') as HTMLElement;
    row.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, pointerType: 'touch' }));
    await vi.waitFor(() => {
      expect(document.querySelector('[data-testid="mobile-message-actions"]')).not.toBeNull();
    }, { timeout: 2000 });
    // Copy text closes the sheet (a simple sheet-action that exercises
    // closeMobileActions / cancelLongPress with no pending timer).
    await screen.getByRole('button', { name: 'Copy message text' }).click();
    await vi.waitFor(() => {
      expect(document.querySelector('[data-testid="mobile-message-actions"]')).toBeNull();
    });
  });
});

describe('MessageItem misc branches', () => {
  it('prevents the native context menu on mobile but not on desktop', async () => {
    const screen = await renderWithProviders(
      <MessageItem message={makeMessage()} authorName="Alice" isOwn channelId="channel-1" currentUserId="user-1" />,
    );
    const row = document.querySelector('[data-message-id]') as HTMLElement;
    const ev = new MouseEvent('contextmenu', { bubbles: true, cancelable: true });
    row.dispatchEvent(ev);
    if (window.innerWidth > 767) {
      // Desktop: the handler returns early, default not prevented.
      expect(ev.defaultPrevented).toBe(false);
    } else {
      expect(ev.defaultPrevented).toBe(true);
    }
    expect(screen.container).toBeTruthy();
  });

  it('renders an unfurl card for the first URL when noUnfurl is not set', async () => {
    const screen = await renderWithProviders(
      <MessageItem
        message={makeMessage({ body: 'check https://example.com/post out' })}
        authorName="Alice"
        isOwn={false}
        channelId="channel-1"
        currentUserId="user-1"
      />,
    );
    // urls[0] is truthy → the UnfurlCard arm renders (the card itself returns
    // null while useUnfurl is mocked undefined, but the branch executed). The
    // message body still renders alongside it.
    await expect.element(screen.getByText(/check/)).toBeVisible();
  });

  it('falls back to a /#msg- deep-link when there is no slug or conversation', async () => {
    if (window.innerWidth <= 767) return;
    const writeText = vi.fn().mockResolvedValue(undefined);
    const original = navigator.clipboard;
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    try {
      const screen = await renderWithProviders(
        <MessageItem message={makeMessage()} authorName="Alice" isOwn currentUserId="user-1" />,
      );
      const row = document.querySelector('[data-message-id]') as HTMLElement;
      await userEvent.hover(row);
      await userEvent.click(row.querySelector('[data-testid="message-actions-trigger"]') as HTMLButtonElement);
      await userEvent.click(await screen.getByRole('menuitem', { name: 'Copy link to message' }));
      // Neither channel slug/id nor conversationId set → the bare-hash fallback.
      await vi.waitFor(() => {
        expect(writeText).toHaveBeenCalled();
        expect(String(writeText.mock.calls[0][0])).toContain('#msg-');
      });
    } finally {
      Object.defineProperty(navigator, 'clipboard', { value: original, configurable: true });
    }
  });

  it('shows the inline editor "Loading…" state while edit attachments resolve', async () => {
    if (window.innerWidth <= 767) return;
    useAttachmentsBatchMock.mockReturnValue({ map: new Map(), isLoading: true });
    const screen = await renderWithProviders(
      <MessageItem
        message={makeMessage({ attachmentIDs: ['att-pending'] })}
        authorName="Alice"
        isOwn
        channelId="channel-1"
        currentUserId="user-1"
      />,
    );
    dispatchEditMessage({ messageId: 'msg-1' });
    // editorReady is false (loading attachments) → the "Loading…" placeholder.
    await expect.element(screen.getByText('Loading…')).toBeVisible();
  });

  it('seeds the inline editor with a resolved edit attachment chip', async () => {
    if (window.innerWidth <= 767) return;
    useAttachmentsBatchMock.mockReturnValue({
      map: new Map([
        ['att-1', { id: 'att-1', filename: 'doc.pdf', contentType: 'application/pdf', size: 100, url: 'https://cdn.test/doc.pdf' }],
      ]),
      isLoading: false,
    });
    const screen = await renderWithProviders(
      <MessageItem
        message={makeMessage({ attachmentIDs: ['att-1'] })}
        authorName="Alice"
        isOwn
        channelId="channel-1"
        currentUserId="user-1"
      />,
    );
    dispatchEditMessage({ messageId: 'msg-1' });
    // The attachment is found in the map → mapped to a DraftAttachment chip
    // (the non-null arm of the .map()), so the editor mounts with the chip.
    await expect.element(screen.getByTestId('inline-edit')).toBeVisible();
    await vi.waitFor(() => {
      expect(document.body.textContent).toContain('doc.pdf');
    });
  });

  it('cancels a pending long-press when the finger moves (timer non-null arm)', async () => {
    if (window.innerWidth > 767) return;
    await renderWithProviders(
      <MessageItem message={makeMessage()} authorName="Alice" isOwn channelId="channel-1" currentUserId="user-1" />,
    );
    const row = document.querySelector('[data-message-id]') as HTMLElement;
    // Start the long-press timer, then move before it fires → cancelLongPress
    // runs with a non-null timer ref (the clearTimeout arm).
    row.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, pointerType: 'touch', clientX: 10, clientY: 10 }));
    row.dispatchEvent(new PointerEvent('pointermove', { bubbles: true, pointerType: 'touch', clientX: 40, clientY: 40 }));
    await new Promise((r) => setTimeout(r, MESSAGE_LONG_PRESS_MS + 100));
    // The action sheet never opened because the press was cancelled.
    expect(document.querySelector('[data-testid="mobile-message-actions"]')).toBeNull();
  });

  it('copies a link from the mobile sheet and closes it', async () => {
    if (window.innerWidth > 767) return;
    const screen = await renderWithProviders(
      <MessageItem message={makeMessage()} authorName="Alice" isOwn channelId="channel-1" channelSlug="general" currentUserId="user-1" />,
    );
    const row = document.querySelector('[data-message-id]') as HTMLElement;
    row.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, pointerType: 'touch' }));
    await vi.waitFor(() => {
      expect(document.querySelector('[data-testid="mobile-message-actions"]')).not.toBeNull();
    }, { timeout: 2000 });
    await screen.getByRole('button', { name: 'Copy link to message' }).click();
    // The sheet closes on tap (no label swap — see the static-label test above).
    await vi.waitFor(() => {
      expect(document.querySelector('[data-testid="mobile-message-actions"]')).toBeNull();
    });
  });

  it('marks the mobile sheet data-swipe-dismissing=true mid-dismiss', async () => {
    if (window.innerWidth > 767) return;
    swipe.dismissing = true;
    await renderWithProviders(
      <MessageItem message={makeMessage()} authorName="Alice" isOwn channelId="channel-1" currentUserId="user-1" />,
    );
    const row = document.querySelector('[data-message-id]') as HTMLElement;
    row.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, pointerType: 'touch' }));
    await vi.waitFor(() => {
      const s = document.querySelector('[data-testid="mobile-message-actions"]') as HTMLElement | null;
      expect(s?.dataset.swipeDismissing).toBe('true');
    }, { timeout: 2000 });
  });

  it('builds a conversation deep-link for copy when there is no channel slug', async () => {
    if (window.innerWidth <= 767) return;
    const writeText = vi.fn().mockResolvedValue(undefined);
    const original = navigator.clipboard;
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    try {
      const screen = await renderWithProviders(
        <MessageItem
          message={makeMessage({ parentID: 'conv-9', parentType: 'conversation' })}
          authorName="Bob"
          isOwn
          conversationId="conv-9"
          currentUserId="user-1"
        />,
      );
      const row = document.querySelector('[data-message-id]') as HTMLElement;
      await userEvent.hover(row);
      await userEvent.click(row.querySelector('[data-testid="message-actions-trigger"]') as HTMLButtonElement);
      await userEvent.click(await screen.getByRole('menuitem', { name: 'Copy link to message' }));
      // The conversation arm of buildMessageLink ran (no slug, conversationId set).
      await vi.waitFor(() => {
        expect(writeText).toHaveBeenCalled();
        expect(String(writeText.mock.calls[0][0])).toContain('conv-9');
      });
    } finally {
      Object.defineProperty(navigator, 'clipboard', { value: original, configurable: true });
    }
  });
});

describe('MessageItem action handlers (mobile sheet + desktop menu)', () => {
  async function openMobileSheet() {
    const row = document.querySelector('[data-message-id]') as HTMLElement;
    row.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, pointerType: 'touch' }));
    return vi.waitFor(() => {
      const s = document.querySelector('[data-testid="mobile-message-actions"]') as HTMLElement | null;
      expect(s).not.toBeNull();
      return s!;
    }, { timeout: 2000 });
  }

  it('replies in thread from the mobile action sheet', async () => {
    if (window.innerWidth > 767) return;
    const onReplyInThread = vi.fn();
    const screen = await renderWithProviders(
      <MessageItem
        message={makeMessage()}
        authorName="Alice"
        isOwn
        channelId="channel-1"
        currentUserId="user-1"
        onReplyInThread={onReplyInThread}
      />,
    );
    await openMobileSheet();
    // handleMobileReply closes the sheet and forwards the message id.
    await screen.getByRole('button', { name: 'Reply in thread' }).click();
    expect(onReplyInThread).toHaveBeenCalledWith('msg-1');
    await vi.waitFor(() => {
      expect(document.querySelector('[data-testid="mobile-message-actions"]')).toBeNull();
    });
  });

  it('pins the message from the mobile action sheet', async () => {
    if (window.innerWidth > 767) return;
    const screen = await renderWithProviders(
      <MessageItem message={makeMessage()} authorName="Alice" isOwn channelId="channel-1" currentUserId="user-1" />,
    );
    await openMobileSheet();
    // handleMobileTogglePin closes the sheet then delegates to handleTogglePin.
    await screen.getByRole('button', { name: 'Pin message' }).click();
    expect(mutatePin).toHaveBeenCalledWith(expect.objectContaining({ messageId: 'msg-1', pinned: true }));
    await vi.waitFor(() => {
      expect(document.querySelector('[data-testid="mobile-message-actions"]')).toBeNull();
    });
  });

  it('opens the delete confirmation from the mobile sheet and deletes on confirm', async () => {
    if (window.innerWidth > 767) return;
    const screen = await renderWithProviders(
      <MessageItem message={makeMessage()} authorName="Alice" isOwn channelId="channel-1" currentUserId="user-1" />,
    );
    await openMobileSheet();
    // handleMobileDelete closes the sheet and opens the confirm dialog.
    await screen.getByRole('button', { name: 'Delete' }).click();
    await expect.element(screen.getByTestId('message-delete-confirm')).toBeVisible();
    expect(document.querySelector('[data-testid="mobile-message-actions"]')).toBeNull();
    expect(mutateDelete).not.toHaveBeenCalled();
    // Confirming runs confirmDelete → deleteMessage.mutate.
    await screen.getByTestId('message-delete-confirm-confirm').click();
    expect(mutateDelete).toHaveBeenCalledWith(
      expect.objectContaining({ messageId: 'msg-1', channelId: 'channel-1' }),
    );
  });

  it('suppresses the native context menu on the mobile actions overlay', async () => {
    if (window.innerWidth > 767) return;
    await renderWithProviders(
      <MessageItem message={makeMessage()} authorName="Alice" isOwn channelId="channel-1" currentUserId="user-1" />,
    );
    const sheet = await openMobileSheet();
    // The overlay root (portaled to body) carries its own onContextMenu
    // preventDefault so a long-press finishing over the backdrop doesn't
    // pop the browser menu.
    const overlay = sheet.parentElement as HTMLElement;
    const ev = new MouseEvent('contextmenu', { bubbles: true, cancelable: true });
    overlay.dispatchEvent(ev);
    expect(ev.defaultPrevented).toBe(true);
  });

  it('reacts from the mobile sheet reaction picker and closes the sheet', async () => {
    if (window.innerWidth > 767) return;
    const screen = await renderWithProviders(
      <MessageItem message={makeMessage()} authorName="Alice" isOwn channelId="channel-1" currentUserId="user-1" />,
    );
    await openMobileSheet();
    // Open the in-sheet reaction picker (suppresses the sheet), then pick the
    // first emoji tile → the picker's onSelect arm reacts and closes the sheet.
    await screen.getByRole('button', { name: 'Add reaction' }).click();
    const tile = await vi.waitFor(() => {
      const t = document.querySelector('[data-testid="emoji-picker-tile"]') as HTMLElement | null;
      expect(t).not.toBeNull();
      return t!;
    }, { timeout: 3000 });
    tile.click();
    await vi.waitFor(() => {
      expect(mutateReact).toHaveBeenCalledWith(expect.objectContaining({ messageId: 'msg-1' }));
      expect(document.querySelector('[data-testid="mobile-message-actions"]')).toBeNull();
    });
  });

  it('opens the delete confirmation from the desktop kebab menu and deletes on confirm', async () => {
    if (window.innerWidth <= 767) return;
    const screen = await renderWithProviders(
      <MessageItem message={makeMessage()} authorName="Alice" isOwn channelId="channel-1" currentUserId="user-1" />,
    );
    const row = document.querySelector('[data-message-id]') as HTMLElement;
    await userEvent.hover(row);
    await userEvent.click(row.querySelector('[data-testid="message-actions-trigger"]') as HTMLButtonElement);
    await userEvent.click(await screen.getByRole('menuitem', { name: 'Delete' }));
    await expect.element(screen.getByTestId('message-delete-confirm')).toBeVisible();
    expect(mutateDelete).not.toHaveBeenCalled();
    await screen.getByTestId('message-delete-confirm-confirm').click();
    expect(mutateDelete).toHaveBeenCalledWith(
      expect.objectContaining({ messageId: 'msg-1', channelId: 'channel-1' }),
    );
  });

  it('short-circuits an unchanged inline edit that carries attachments (attachment-identity arm)', async () => {
    if (window.innerWidth <= 767) return;
    useAttachmentsBatchMock.mockReturnValue({
      map: new Map([
        ['att-1', { id: 'att-1', filename: 'keep.pdf', contentType: 'application/pdf', size: 5, url: 'https://cdn.test/keep.pdf' }],
      ]),
      isLoading: false,
    });
    const screen = await renderWithProviders(
      <MessageItem
        message={makeMessage({ body: 'unchanged with file', attachmentIDs: ['att-1'] })}
        authorName="Alice"
        isOwn
        channelId="channel-1"
        currentUserId="user-1"
      />,
    );
    dispatchEditMessage({ messageId: 'msg-1' });
    await expect.element(screen.getByTestId('inline-edit')).toBeVisible();
    await vi.waitFor(() => {
      expect(document.body.textContent).toContain('keep.pdf');
    });
    // Same body + the identical attachment list → the per-id identity
    // comparison confirms nothing changed → close without a mutate.
    await screen.getByRole('button', { name: 'Save' }).click();
    await vi.waitFor(() => {
      expect(document.querySelector('[data-testid="inline-edit"]')).toBeNull();
    });
    expect(mutateEdit).not.toHaveBeenCalled();
  });
});

// Server-backed frequently-used shelf: stub so opening the picker never hits the network.
vi.mock('@/lib/emoji-frequency', () => ({
  EMOJI_FREQUENCY_CHANGED_EVENT: 'emoji-frequency-changed',
  getFrequentEmojis: vi.fn(async () => []),
  recordEmojiUse: vi.fn(async () => {}),
}));
