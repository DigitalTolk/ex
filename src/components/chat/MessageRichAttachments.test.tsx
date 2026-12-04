import { fireEvent, render, screen, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { renderMarkdown } from '@/lib/markdown';
import { TagSearchProvider, useTagState } from '@/context/TagSearchContext';
import { MessageRichAttachments } from './MessageRichAttachments';

// Wrapped, not replaced: every test still renders real markdown, and the
// re-render test can count how often a field is parsed.
vi.mock('@/lib/markdown', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/markdown')>();
  return { ...actual, renderMarkdown: vi.fn(actual.renderMarkdown) };
});

describe('MessageRichAttachments', () => {
  it('renders nothing without attachments', () => {
    const { container } = render(<MessageRichAttachments attachments={[]} />);
    expect(container).toBeEmptyDOMElement();
  });

  it.each([false, true])('renders Mattermost attachment variants and reports image loads (rich: %s)', (rich) => {
    const onContentHeightChange = vi.fn();
    render(
      <MessageRichAttachments
        onContentHeightChange={onContentHeightChange}
        attachments={[
          {
            rich,
            color: 'not-a-color',
            author_name: 'Build Bot',
            author_icon: '/media/author.webp',
            title: 'Plain title',
            text: '**Body**',
            fields: [
              { title: 'Short', value: 'Yes', short: true },
              { title: 'Wide', value: '[Logs](https://example.com/logs)', short: false },
            ],
            image_url: '/media/image.webp',
            image_width: 400,
            image_height: 300,
            footer_icon: '/media/footer.webp',
            footer: 'ci',
          },
          {
            rich,
            color: '#0a0',
            pretext: 'Deploy',
            author_name: 'Linked Bot',
            author_link: 'https://example.com/bot',
            title: 'Linked report',
            title_link: 'https://example.com/report',
            thumb_url: '/media/thumb.webp',
          },
        ]}
      />,
    );

    const cards = screen.getAllByTestId('message-rich-attachment');
    expect(cards).toHaveLength(2);
    expect(cards[0]).toHaveClass('border-2', 'bg-background');
    expect(screen.getByText('Build Bot')).toBeInTheDocument();
    expect(screen.getByText('Plain title')).toBeInTheDocument();
    expect(screen.getByText('Short')).toBeInTheDocument();
    expect(screen.getByText('Wide')).toBeInTheDocument();
    expect(screen.getByText('Linked Bot')).toHaveAttribute('href', 'https://example.com/bot');
    expect(screen.getByText('Linked report')).toHaveAttribute('href', 'https://example.com/report');

    // image_url renders explicit intrinsic dimensions when provided so the
    // virtualised list can reserve space (no layout shift on decode).
    const mainImage = document.querySelector('img[src="/media/image.webp"]');
    expect(mainImage).toHaveAttribute('width', '400');
    expect(mainImage).toHaveAttribute('height', '300');

    for (const image of document.querySelectorAll('img')) {
      fireEvent.load(image);
    }
    expect(onContentHeightChange).toHaveBeenCalledTimes(4);
  });

  it.each([false, true])('links author and title only to absolute http(s) URLs (rich: %s)', (rich) => {
    render(
      <MessageRichAttachments
        attachments={[
          { rich, author_name: 'Share bot', author_link: 'smb://attacker.example/share', title: 'Diag', title_link: 'ms-msdt:/id PCWDiagnostic' },
          { rich, author_name: 'Relative bot', author_link: '/auth/desktop/complete?code=X', title: 'Mail', title_link: 'mailto:x@example.com' },
        ]}
      />,
    );
    for (const text of ['Share bot', 'Diag', 'Relative bot', 'Mail']) {
      expect(screen.getByText(text).closest('a')).toBeNull();
    }
  });

  it.each([false, true])('strips unsafe-scheme links and image srcs (rich: %s)', (rich) => {
    render(
      <MessageRichAttachments
        attachments={[
          {
            rich,
            author_name: 'Evil Bot',
            author_icon: 'javascript:alert(1)',
            author_link: 'javascript:alert(1)',
            title: 'Evil title',
            title_link: 'data:text/html,<script>alert(1)</script>',
            thumb_url: 'javascript:alert(1)',
            image_url: 'data:text/html,evil',
            footer: 'ci',
            footer_icon: 'vbscript:msgbox(1)',
          },
        ]}
      />,
    );

    // Author name + title still render as plain text, but without an href.
    expect(screen.getByText('Evil Bot').closest('a')).toBeNull();
    expect(screen.getByText('Evil title').closest('a')).toBeNull();
    // No <img> survives the unsafe scheme filter.
    expect(document.querySelectorAll('img')).toHaveLength(0);
  });

  it('does not re-parse unchanged markdown fields when the message row re-renders', () => {
    // A message row re-renders for hover, reactions, presence and edits of
    // other fields; the webhook card's markdown is unchanged by all of them.
    const attachment = {
      pretext: 'Deploy *started*',
      text: '**Body**',
      fields: [{ title: 'Env', value: '`prod`', short: true }],
    };
    const onContentHeightChange = () => undefined;
    const parse = vi.mocked(renderMarkdown);
    const { rerender } = render(
      <MessageRichAttachments attachments={[attachment]} onContentHeightChange={onContentHeightChange} />,
    );
    expect(parse).toHaveBeenCalledTimes(3);
    parse.mockClear();

    // The same content in a fresh array/object (the WS patch path rebuilds
    // the message object) parses nothing again.
    rerender(
      <MessageRichAttachments attachments={[{ ...attachment, fields: [...attachment.fields] }]} onContentHeightChange={onContentHeightChange} />,
    );
    expect(parse).not.toHaveBeenCalled();
    expect(screen.getByText('Body').tagName).toBe('STRONG');

    // Changing one field re-parses only that field.
    rerender(
      <MessageRichAttachments attachments={[{ ...attachment, text: '**Edited**' }]} onContentHeightChange={onContentHeightChange} />,
    );
    expect(parse).toHaveBeenCalledTimes(1);
    expect(parse).toHaveBeenCalledWith('**Edited**', undefined);
    expect(screen.getByText('Edited').tagName).toBe('STRONG');
  });

  it("does not re-parse a reader's card text either: its mention options stay the same", () => {
    const attachment = { text: '**Body**' };
    const parse = vi.mocked(renderMarkdown);
    const { rerender } = render(<MessageRichAttachments attachments={[attachment]} currentUserId="u-1" />);
    expect(parse).toHaveBeenCalledWith('**Body**', expect.objectContaining({ currentUserId: 'u-1' }));
    parse.mockClear();
    rerender(<MessageRichAttachments attachments={[{ ...attachment }]} currentUserId="u-1" />);
    expect(parse).not.toHaveBeenCalled();
  });
});

// Every webhook card is one card, whoever posted it: the page's surface, a
// hairline outline that starts in the card's hue, and a status icon so the
// meaning never rests on the hue alone. No side bar and no tinted fill.
describe('MessageRichAttachments looks', () => {
  it.each([false, true])('draws the same outlined card for a classic and a rich webhook (rich: %s)', (rich) => {
    render(
      <MessageRichAttachments
        attachments={[
          { rich, color: '#32cd32', pretext: 'Monitor', title: 'bastion service went up!', fields: [{ title: 'Ping', value: '90ms', short: false }] },
          { rich, color: 'good', text: 'Slack colour name', image_url: '/media/unsized.webp' },
        ]}
      />,
    );
    const [card, named] = screen.getAllByTestId('message-rich-attachment');
    for (const each of [card, named]) {
      expect(each).toHaveClass('card-outline', '[--card-hue:var(--card-mark-green)]', 'rounded-lg');
      // The hue is in the outline alone: no bar, no fill, no inline colour.
      expect(each).not.toHaveAttribute('style');
      expect(each.className).not.toMatch(/bg-rt-|border-l-/);
    }
    // Pretext is the line above the card, not part of it.
    expect(card).not.toHaveTextContent('Monitor');
    expect(screen.getByText('Monitor').closest('[data-testid="message-rich-attachment"]')).toBeNull();
    expect(screen.getByText('Ping').tagName).toBe('DT');
    // An image with no known size still draws, without width/height.
    expect(named.querySelector('img')).not.toHaveAttribute('width');
    expect(named.querySelector('img')).not.toHaveAttribute('height');
  });

  it.each([
    ['green', 'Success'],
    ['good', 'Success'],
    ['#FF0000', 'Error'],
    ['danger', 'Error'],
    ['orange', 'Warning'],
    ['warning', 'Warning'],
    ['blue', 'Information'],
    ['purple', 'Note'],
    ['brown', 'Note'],
    ['#888', 'Note'],
  ])('leads a %s card\'s title with the %s icon', (color, label) => {
    render(<MessageRichAttachments attachments={[{ color, title: 'Status', text: 'Details' }]} />);
    const icon = screen.getByTestId('card-status-icon');
    expect(icon).toHaveAccessibleName(label);
    // Solid: filled with the card's mark hue, the glyph cut out.
    expect(icon).toHaveClass('fill-[var(--card-hue)]', 'text-background');
    // Right before the title, on its line.
    expect(icon.parentElement).toHaveTextContent('Status');
    expect(icon.nextSibling).toHaveTextContent('Status');
  });

  it('gives a card with no colour no icon and the plain border', () => {
    render(<MessageRichAttachments attachments={[{ title: 'Nightly backup finished', text: 'No colour sent.' }, { text: 'No title either' }]} />);
    const [titled, bare] = screen.getAllByTestId('message-rich-attachment');
    expect(screen.queryByTestId('card-status-icon')).toBeNull();
    for (const card of [titled, bare]) {
      expect(card).toHaveClass('border-2', 'border-border', 'bg-background');
      expect(card).not.toHaveClass('card-outline', 'flex');
    }
  });

  it("lets the sender's own emoji stand in for the status icon", () => {
    render(<MessageRichAttachments attachments={[{ icon: '🚀', color: 'green', title: 'api deployed' }]} />);
    expect(screen.queryByTestId('card-status-icon')).toBeNull();
    expect(screen.getByTestId('message-rich-attachment')).toHaveTextContent('🚀api deployed');
  });

  it('leads a card that has no title with its status icon, beside the text', () => {
    render(<MessageRichAttachments attachments={[{ color: 'red', text: 'Deploy to production failed' }]} />);
    const card = screen.getByTestId('message-rich-attachment');
    expect(card).toHaveClass('flex');
    expect(card.firstElementChild).toBe(screen.getByTestId('card-status-icon'));
    expect(card.lastElementChild).toHaveTextContent('Deploy to production failed');
  });
});

// A card needs no mark from the server to draw all it carries: one posted
// before rich webhooks were marked shows its blocks and its icon like any
// other. (Such cards once fell to a second renderer that drew neither.)
describe('MessageRichAttachments without the rich mark', () => {
  it('draws an unmarked card’s blocks', () => {
    render(
      <MessageRichAttachments
        attachments={[
          { color: '#E01E5A', blocks: [{ type: 'section', block_id: 'b1', text: { type: 'markdown', text: '**TypeError** in PaymentForm.tsx' } }] },
        ]}
      />,
    );
    const card = screen.getByTestId('message-rich-attachment');
    expect(card).toContainElement(screen.getByTestId('message-blocks'));
    expect(screen.getByText('TypeError').tagName).toBe('STRONG');
    expect(card).toHaveClass('card-outline', '[--card-hue:var(--card-mark-red)]');
  });

  it('draws an unmarked card’s icon', () => {
    render(<MessageRichAttachments attachments={[{ icon: '🚨', color: 'red', text: 'Deploy to production failed' }]} />);
    const card = screen.getByTestId('message-rich-attachment');
    expect(card).toHaveTextContent('🚨');
    expect(card).toHaveClass('flex');
  });
});

describe('MessageRichAttachments with blocks', () => {
  it('draws a card’s blocks inside its coloured bar', () => {
    render(
      <MessageRichAttachments
        attachments={[
          {
            rich: true,
            color: '#D97706',
            text: 'card',
            blocks: [{ type: 'section', block_id: 'b1', text: { type: 'markdown', text: '**A3** due Fri' } }],
          },
        ]}
      />,
    );
    const cardEl = screen.getByTestId('message-rich-attachment');
    expect(cardEl).toContainElement(screen.getByTestId('message-blocks'));
    expect(screen.getByText('A3').tagName).toBe('STRONG');
  });

  it('heads a card with its icon and title, keeps pretext above it and the footer under a rule', () => {
    render(
      <MessageRichAttachments
        attachments={[
          { rich: true, icon: '🚀', title: 'api deployed', pretext: 'Release 2.14', text: 'All checks passed.', fields: [{ title: 'Version', value: 'v2.14.0', short: true }], footer: 'deploy-bot' },
          { rich: true, icon: 'not_a_known_emoji', text: 'No title' },
          { rich: true, icon: '🚨', text: 'Deploy failed' },
        ]}
      />,
    );
    const [card, bare, untitled] = screen.getAllByTestId('message-rich-attachment');
    // Without a title, the icon leads the first line instead of a header.
    expect(untitled).toHaveClass('flex');
    expect(untitled.firstElementChild).toHaveTextContent('🚨');
    expect(untitled.lastElementChild).toHaveTextContent('Deploy failed');
    expect(card.firstElementChild!.firstElementChild).toHaveTextContent('🚀api deployed');
    expect(card).not.toHaveTextContent('Release 2.14');
    expect(screen.getByText('Release 2.14').closest('[data-testid="message-rich-attachment"]')).toBeNull();
    expect(screen.getByText('Version').tagName).toBe('DT');
    expect(screen.getByText('deploy-bot')).toHaveClass('border-t');
    // An icon ex can't draw is left out, never ":name:".
    expect(bare).not.toHaveTextContent(':not_a_known_emoji:');
  });
});

describe('MessageRichAttachments card header', () => {
  it('draws a band in the card colour with a summary, a solid badge and a verdict column', () => {
    render(
      <MessageRichAttachments
        attachments={[
          {
            rich: true,
            color: 'danger',
            header_style: 'band',
            title: 'Deploy failed',
            title_meta: '3 of 12 failed',
            badge: { text: 'P1', color: 'red' },
            verdict: { label: 'Failed', value: '3' },
            text: 'Rolled back.',
          },
        ]}
      />,
    );
    const card = screen.getByTestId('message-rich-attachment');
    const verdict = screen.getByTestId('card-verdict');
    // The verdict leads the card, in its tint, and replaces the title's status icon.
    expect(card.firstElementChild).toBe(verdict);
    expect(verdict).toHaveClass('bg-rt-red-bg');
    expect(within(verdict).getByRole('img', { name: 'Error' })).toHaveClass('text-rt-red');
    expect(within(verdict).getByText('Failed')).toHaveClass('uppercase', 'text-rt-red');
    expect(within(verdict).getByText('3')).toHaveClass('text-2xl');
    expect(screen.queryByTestId('card-status-icon')).toBeNull();
    const title = screen.getByTestId('card-title');
    expect(title).toHaveClass('bg-rt-red-bg', '-mx-4');
    expect(within(title).getByText('3 of 12 failed')).toHaveClass('text-muted-foreground');
    // On a strip in its own colour the badge is filled, so it doesn't vanish.
    expect(within(title).getByTestId('block-badge')).toHaveClass('bg-rt-red', 'text-background');
  });

  it('keeps a badge of another colour light on a band, and the status icon without a verdict', () => {
    render(
      <MessageRichAttachments
        attachments={[{ rich: true, color: 'good', header_style: 'band', title: 'Nightly', badge: { text: 'Beta', color: 'blue' } }]}
      />,
    );
    const title = screen.getByTestId('card-title');
    expect(title).toHaveClass('bg-rt-green-bg');
    expect(within(title).getByTestId('block-badge')).toHaveClass('bg-rt-blue-bg', 'text-rt-blue');
    expect(within(title).getByTestId('card-status-icon')).toBeInTheDocument();
    expect(screen.queryByTestId('card-verdict')).toBeNull();
  });

  it('draws no band or verdict on a card without a colour, and a light badge without a band', () => {
    render(
      <MessageRichAttachments
        attachments={[
          { rich: true, header_style: 'band', verdict: { label: 'Done' }, title: 'Plain', badge: { text: 'Info', color: 'gray' } },
          { rich: true, color: 'good', badge: { text: 'Ok', color: 'green' }, title: 'Unbanded' },
        ]}
      />,
    );
    const [plain, unbanded] = screen.getAllByTestId('card-title');
    expect(plain.className).not.toMatch(/bg-rt-/);
    expect(screen.queryByTestId('card-verdict')).toBeNull();
    expect(screen.queryByText('Done')).toBeNull();
    expect(within(unbanded).getByTestId('block-badge')).toHaveClass('bg-rt-green-bg');
  });

  it('draws a verdict with only its icon when it has no label or value, and leads an untitled card with it', () => {
    render(<MessageRichAttachments attachments={[{ rich: true, color: 'warning', verdict: {}, text: 'Disk at 91%' }]} />);
    const card = screen.getByTestId('message-rich-attachment');
    const verdict = screen.getByTestId('card-verdict');
    expect(card).toHaveClass('flex');
    expect(verdict).toHaveTextContent('');
    expect(within(verdict).getByRole('img', { name: 'Warning' })).toBeInTheDocument();
    // The verdict stands in for the status icon a titleless card leads with.
    expect(screen.queryByTestId('card-status-icon')).toBeNull();
    expect(screen.queryByTestId('card-title')).toBeNull();
  });

  it("opens a #tag's search from a reader's card text", () => {
    function TagProbe() {
      return <output data-testid="active-tag">{useTagState().activeTag ?? ''}</output>;
    }
    render(
      <TagSearchProvider>
        <MessageRichAttachments attachments={[{ rich: true, text: 'Deployed #release' }]} currentUserId="u-1" />
        <TagProbe />
      </TagSearchProvider>,
    );
    fireEvent.click(screen.getByTestId('hashtag-pill'));
    expect(screen.getByTestId('active-tag')).toHaveTextContent('release');
  });
});
