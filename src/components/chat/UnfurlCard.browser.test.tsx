import { describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-react';

const useUnfurlMock = vi.hoisted(() => vi.fn());
const dismissMutate = vi.hoisted(() => vi.fn());

vi.mock('@/hooks/useUnfurl', () => ({
  useUnfurl: (url: string) => useUnfurlMock(url),
}));

vi.mock('@/hooks/useMessages', () => ({
  useSetNoUnfurl: () => ({ mutate: dismissMutate, isPending: false }),
}));

vi.mock('@/hooks/useEmoji', () => ({
  useEmojiMap: () => ({ data: {} }),
}));

import { UnfurlCard } from './UnfurlCard';

describe('UnfurlCard browser behaviour', () => {
  it('renders nothing while the preview is loading', async () => {
    useUnfurlMock.mockReturnValue({ data: undefined, isLoading: true });
    await render(<UnfurlCard url="https://example.org" messageId="m-1" isAuthor={false} />);
    expect(document.querySelector('[data-testid="unfurl-card"]')).toBeNull();
  });

  it('renders nothing when the preview has no title, description, or image', async () => {
    useUnfurlMock.mockReturnValue({ data: { url: 'https://example.org' }, isLoading: false });
    await render(<UnfurlCard url="https://example.org" messageId="m-1" isAuthor={false} />);
    expect(document.querySelector('[data-testid="unfurl-card"]')).toBeNull();
  });

  it('renders the preview title, description, and image when populated', async () => {
    useUnfurlMock.mockReturnValue({
      data: {
        url: 'https://example.org/page',
        title: 'Example title',
        description: 'A short description.',
        image: 'https://example.org/og.png',
        siteName: 'Example',
      },
      isLoading: false,
    });
    const screen = await render(<UnfurlCard url="https://example.org" messageId="m-1" isAuthor={false} />);
    await expect.element(screen.getByText('Example title')).toBeVisible();
    await expect.element(screen.getByText('A short description.')).toBeVisible();
    const img = document.querySelector('[data-testid="unfurl-card-image"]') as HTMLImageElement;
    expect(img.src).toContain('og.png');
    expect(img.width).toBe(64);
    expect(img.height).toBe(64);
  });

  it('shows the dismiss button only when the viewer is the author', async () => {
    useUnfurlMock.mockReturnValue({
      data: { url: 'https://example.org', title: 'X' },
      isLoading: false,
    });
    await render(<UnfurlCard url="https://example.org" messageId="m-1" isAuthor={true} />);
    const btn = document.querySelector('[data-testid="unfurl-card-dismiss"]') as HTMLButtonElement;
    expect(btn).not.toBeNull();
    btn.click();
    expect(dismissMutate).toHaveBeenCalledWith(
      expect.objectContaining({ messageId: 'm-1', noUnfurl: true }),
    );
  });

  it('does not render the dismiss button when the viewer is not the author', async () => {
    useUnfurlMock.mockReturnValue({
      data: { url: 'https://example.org', title: 'X' },
      isLoading: false,
    });
    await render(<UnfurlCard url="https://example.org" messageId="m-1" isAuthor={false} />);
    expect(document.querySelector('[data-testid="unfurl-card-dismiss"]')).toBeNull();
  });

  it('renders the internal message-link card (avatar, author, body, image, channel)', async () => {
    useUnfurlMock.mockReturnValue({
      data: {
        url: 'https://ex.test/channel/incidents#msg-1',
        kind: 'message',
        siteName: 'ex.test',
        authorName: 'Günter Grodotzki',
        authorAvatarURL: 'https://img/g.png',
        channelLabel: '~Incidents',
        body: 'please do proper RCA',
        createdAt: '2026-06-15T10:00:00Z',
        image: 'https://img/chart.png',
      },
      isLoading: false,
    });
    const screen = await render(<UnfurlCard url="https://ex.test/channel/incidents#msg-1" messageId="m-1" isAuthor={false} />);
    await expect.element(screen.getByText('Günter Grodotzki')).toBeVisible();
    await expect.element(screen.getByText('please do proper RCA')).toBeVisible();
    await expect.element(screen.getByText('Only visible to users in ~Incidents')).toBeVisible();
    expect(document.querySelector('[data-testid="unfurl-message-avatar"]')).not.toBeNull();
    expect(document.querySelector('[data-testid="unfurl-card-image"]')).not.toBeNull();
  });

  it('drops a broken image from the message card (no placeholder in the compact layout)', async () => {
    useUnfurlMock.mockReturnValue({
      data: {
        url: 'https://ex.test/channel/incidents#msg-1',
        kind: 'message',
        siteName: 'ex.test',
        authorName: 'Günter Grodotzki',
        channelLabel: '~Incidents',
        body: 'please do proper RCA',
        createdAt: '2026-06-15T10:00:00Z',
        image: 'https://img/missing.png',
      },
      isLoading: false,
    });
    await render(<UnfurlCard url="https://ex.test/channel/incidents#msg-1" messageId="m-1" isAuthor={false} />);
    const img = document.querySelector('[data-testid="unfurl-card-image"]') as HTMLImageElement;
    expect(img).not.toBeNull();
    img.dispatchEvent(new Event('error'));
    await vi.waitFor(() => {
      expect(document.querySelector('[data-testid="unfurl-card-image"]')).toBeNull();
    });
  });

  it('renders file-type icon rows for non-image attachments (no paperclip emoji)', async () => {
    useUnfurlMock.mockReturnValue({
      data: {
        url: 'https://ex.test/channel/incidents#msg-att',
        kind: 'message',
        siteName: 'ex.test',
        channelLabel: '~Incidents',
        // No author/body/image — the card stands on the attachment rows
        // ALONE, so hasContent() reaches its final attachments arm. One entry
        // has no contentType to cover the `?? ''` icon fallback.
        attachments: [
          { filename: 'report.pdf', contentType: 'application/pdf' },
          { filename: 'notes.txt' },
        ],
      },
      isLoading: false,
    });
    const screen = await render(<UnfurlCard url="https://ex.test/channel/incidents#msg-att" messageId="m-att" isAuthor={false} />);
    await expect.element(screen.getByTestId('unfurl-card-attachments')).toBeVisible();
    await expect.element(screen.getByText('report.pdf')).toBeVisible();
    await expect.element(screen.getByText('notes.txt')).toBeVisible();
    expect(document.body.textContent).not.toContain('📎');
  });

  it('sizes a shared image to the same scaled dimensions as the original message', async () => {
    useUnfurlMock.mockReturnValue({
      data: {
        url: 'https://ex.test/channel/incidents#msg-img',
        kind: 'message',
        siteName: 'ex.test',
        authorName: 'Günter Grodotzki',
        // 1920×1080 → min(1, 320/1920, 288/1080) = 0.1667 → 320×180.
        image: 'https://img/big.png',
        imageWidth: 1920,
        imageHeight: 1080,
      },
      isLoading: false,
    });
    const screen = await render(<UnfurlCard url="https://ex.test/channel/incidents#msg-img" messageId="m-img" isAuthor={false} />);
    const img = (screen.getByTestId('unfurl-card-image').element() as HTMLImageElement);
    expect(img.getAttribute('width')).toBe('320');
    expect(img.getAttribute('height')).toBe('180');
  });

  it('drops an unsafe message-card href and unsafe image src', async () => {
    useUnfurlMock.mockReturnValue({
      data: {
        url: 'javascript:alert(1)',
        kind: 'message',
        siteName: 'ex.test',
        authorName: 'Günter Grodotzki',
        image: 'javascript:alert(1)',
        imageWidth: 1920,
        imageHeight: 1080,
      },
      isLoading: false,
    });
    const screen = await render(<UnfurlCard url="https://ex.test/channel/incidents#msg-x" messageId="m-x" isAuthor={false} />);
    // Card renders (author is shown) but the stretched link has no href and
    // the javascript: image is never mounted.
    await expect.element(screen.getByText('Günter Grodotzki')).toBeVisible();
    expect(document.querySelector('[data-testid="unfurl-message-card"]')?.getAttribute('href')).toBeNull();
    expect(document.querySelector('[data-testid="unfurl-card-image"]')).toBeNull();
  });

  it('renders the message card with an initials fallback and no image/body', async () => {
    useUnfurlMock.mockReturnValue({
      data: {
        url: 'https://ex.test/channel/incidents#msg-2',
        kind: 'message',
        siteName: 'ex.test',
        channelLabel: '~Incidents',
        image: 'https://img/only.png',
      },
      isLoading: false,
    });
    const screen = await render(<UnfurlCard url="https://ex.test/channel/incidents#msg-2" messageId="m-2" isAuthor={false} />);
    await expect.element(screen.getByText('Unknown')).toBeVisible();
    expect(document.querySelector('[data-testid="unfurl-message-avatar"]')).toBeNull();
  });

  it('replaces a broken image with the placeholder slot', async () => {
    useUnfurlMock.mockReturnValue({
      data: { url: 'https://example.org', title: 'X', image: 'https://example.org/missing.png' },
      isLoading: false,
    });
    const screen = await render(<UnfurlCard url="https://example.org" messageId="m-1" isAuthor={false} />);
    const img = document.querySelector('[data-testid="unfurl-card-image"]') as HTMLImageElement;
    img.dispatchEvent(new Event('error'));
    await expect.element(screen.getByTestId('unfurl-card-image-placeholder')).toBeInTheDocument();
  });

  // A linked image's box is the server's measurement, so the message list
  // never shifts: it is the same before the image loads, after it fails, and
  // on a phone it shrinks to fit without changing shape.
  describe('linked image', () => {
    const preview = {
      url: 'https://i.example/g/full.avif',
      kind: 'image',
      // Never loads: the box must not depend on it.
      image: 'https://example.invalid/full.avif',
      imageWidth: 498,
      imageHeight: 522,
    };

    function linkBox() {
      const r = (document.querySelector('[data-testid="unfurl-image-link"]') as HTMLElement).getBoundingClientRect();
      return { width: Math.round(r.width), height: Math.round(r.height) };
    }

    it('holds the measured box before the image loads and after it fails', async () => {
      useUnfurlMock.mockReturnValue({ data: preview, isLoading: false });
      const screen = await render(<UnfurlCard url={preview.url} messageId="m-1" isAuthor={false} />);
      // 275×288 plus the 1px border on each side.
      expect(linkBox()).toEqual({ width: 277, height: 290 });
      await expect.element(screen.getByTestId('unfurl-card-image-placeholder')).toBeInTheDocument();
      expect(linkBox()).toEqual({ width: 277, height: 290 });
    });

    it('shrinks to a narrow column without changing shape', async () => {
      useUnfurlMock.mockReturnValue({ data: preview, isLoading: false });
      const screen = await render(
        <div style={{ width: 140 }}>
          <UnfurlCard url={preview.url} messageId="m-1" isAuthor={false} />
        </div>,
      );
      const ratio = () => {
        const { width, height } = linkBox();
        expect(width).toBeLessThanOrEqual(140);
        return (height - 2) / (width - 2);
      };
      expect(ratio()).toBeCloseTo(288 / 275, 1);
      await expect.element(screen.getByTestId('unfurl-card-image-placeholder')).toBeInTheDocument();
      expect(ratio()).toBeCloseTo(288 / 275, 1);
    });
  });

  // A link preview and a quoted message are the plain card: the page's own
  // surface inside the ordinary 2px border, with no corner mark, no side
  // bar, no tinted fill and no status icon.
  function webCardStyle(screen: Awaited<ReturnType<typeof render>>) {
    const card = screen.getByTestId('unfurl-card').element() as HTMLElement;
    return getComputedStyle(card.querySelector('a') as HTMLElement);
  }
  const WEB = { data: { url: 'https://example.org', title: 'X' }, isLoading: false };
  const QUOTE = {
    data: { kind: 'message', url: 'https://ex.test/channel/general#msg-1', authorName: 'Bob', body: 'On it.' },
    isLoading: false,
  };

  it('outlines the web card evenly, with no side bar', async () => {
    document.documentElement.classList.remove('dark');
    useUnfurlMock.mockReturnValue(WEB);
    const screen = await render(<UnfurlCard url="https://example.org" messageId="m-1" isAuthor={false} />);
    const s = webCardStyle(screen);
    for (const width of [s.borderLeftWidth, s.borderTopWidth, s.borderRightWidth, s.borderBottomWidth]) {
      expect(width).toBe('3px');
    }
    // The ordinary border all the way round, and no coloured outline.
    expect(s.backgroundImage).toBe('none');
    expect(new Set([s.borderLeftColor, s.borderTopColor, s.borderRightColor, s.borderBottomColor]).size).toBe(1);
    expect(s.borderTopColor).not.toBe('rgba(0, 0, 0, 0)');
  });

  it('fills the web card with the base background in light mode (#FCFCFB)', async () => {
    document.documentElement.classList.remove('dark');
    useUnfurlMock.mockReturnValue(WEB);
    const screen = await render(<UnfurlCard url="https://example.org" messageId="m-1" isAuthor={false} />);
    expect(webCardStyle(screen).backgroundColor).toBe('rgb(252, 252, 251)');
  });

  it('fills the web card with the base background in dark mode (#1A1A1A)', async () => {
    document.documentElement.classList.add('dark');
    try {
      useUnfurlMock.mockReturnValue(WEB);
      const screen = await render(<UnfurlCard url="https://example.org" messageId="m-2" isAuthor={false} />);
      expect(webCardStyle(screen).backgroundColor).toBe('rgb(26, 26, 26)');
    } finally {
      document.documentElement.classList.remove('dark');
    }
  });

  it('draws a quoted message as the same plain card, with no side bar and no status icon', async () => {
    document.documentElement.classList.remove('dark');
    useUnfurlMock.mockReturnValue(WEB);
    const web = await render(<UnfurlCard url="https://example.org" messageId="m-1" isAuthor={false} />);
    const webStyle = webCardStyle(web);
    const outline = webStyle.borderTopColor;
    const radius = webStyle.borderRadius;
    await web.unmount();

    useUnfurlMock.mockReturnValue(QUOTE);
    const quote = await render(<UnfurlCard url="https://ex.test/channel/general#msg-1" messageId="m-3" isAuthor={false} />);
    const s = getComputedStyle(quote.getByTestId('unfurl-card').element());
    expect(s.borderLeftWidth).toBe('3px');
    expect(s.borderTopColor).toBe(outline);
    expect(s.backgroundImage).toBe('none');
    expect(s.borderRadius).toBe(radius);
    expect(document.querySelector('[data-testid="card-status-icon"]')).toBeNull();
  });
});
