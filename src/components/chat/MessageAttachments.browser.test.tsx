import { describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-react';
import { afterEach } from 'vitest';
import { MessageAttachments } from './MessageAttachments';
import type { Attachment } from '@/types';

// vitest-browser-react cleanup() doesn't await the async unmount, so on
// WebKit a prior render's <img> lingers and global selectors match it.
// Track each mount and await unmount() for a deterministic teardown.
const mounted: Array<{ unmount: () => Promise<void> }> = [];
async function mount(ui: React.ReactElement) {
  const result = await render(ui);
  mounted.push(result);
  return result;
}

// Browser coverage for the message attachment renderer — the single-image
// thumbnail path, the compact file rows + download link, and the
// loading/unavailable skeletons.

let batch: { map: Map<string, Attachment>; isLoading: boolean } = { map: new Map(), isLoading: false };
vi.mock('@/hooks/useAttachments', () => ({
  useAttachmentsBatch: () => batch,
}));

const openSpy = vi.fn();
vi.mock('@/hooks/useAttachmentLightbox', () => ({
  useAttachmentLightbox: () => ({ open: openSpy, lightbox: <div data-testid="lightbox" /> }),
}));

function att(overrides: Partial<Attachment> = {}): Attachment {
  return {
    id: 'a-1',
    filename: 'file.bin',
    contentType: 'application/octet-stream',
    size: 1024,
    url: 'https://files/a-1',
    downloadURL: 'https://files/a-1?download=1',
    ...overrides,
  } as Attachment;
}

function mapOf(...atts: Attachment[]) {
  return new Map(atts.map((a) => [a.id, a]));
}

function base() {
  return { messageID: 'm-1', authorName: 'Alice', postedAt: '2026-05-01T10:00:00Z' };
}

afterEach(async () => {
  for (const m of mounted.splice(0)) await m.unmount();
  batch = { map: new Map(), isLoading: false };
  openSpy.mockClear();
});

describe('MessageAttachments browser', () => {
  it("holds a lone image's thumbnail box while it loads, so the image takes exactly that space", async () => {
    // 1182×324 scales to the thumbnail's box; a picture of that shape stands
    // in for the thumbnail (a real one has its file's proportions).
    const thumbSize = { width: 1182, height: 324 };
    const pixel = `data:image/svg+xml,${encodeURIComponent("<svg xmlns='http://www.w3.org/2000/svg' width='1182' height='324'/>")}`;
    batch = { map: new Map(), isLoading: true };
    const loading = await mount(
      <div style={{ width: 800 }}>
        <MessageAttachments ids={['a-1']} thumbSize={thumbSize} {...base()} />
      </div>,
    );
    const placeholder = loading.getByTestId('message-image-placeholder');
    await expect.element(placeholder).toBeVisible();
    const held = placeholder.element().getBoundingClientRect();
    expect(document.querySelector('[data-testid="message-attachment-loading"]')).toBeNull();
    await loading.unmount();
    mounted.pop();

    batch = {
      map: mapOf(att({ contentType: 'image/png', filename: 'chart.png', thumbnailURL: pixel, width: thumbSize.width, height: thumbSize.height })),
      isLoading: false,
    };
    const loaded = await mount(
      <div style={{ width: 800 }}>
        <MessageAttachments ids={['a-1']} thumbSize={thumbSize} {...base()} />
      </div>,
    );
    const thumb = loaded.getByTestId('message-image-thumb');
    await expect.element(thumb).toBeVisible();
    const shown = thumb.element().getBoundingClientRect();
    expect(Math.round(shown.width)).toBe(Math.round(held.width));
    expect(Math.round(shown.height)).toBe(Math.round(held.height));
  });

  it('keeps the plain loading row when the message has no thumbnail size, or holds several files', async () => {
    batch = { map: new Map(), isLoading: true };
    const screen = await mount(<MessageAttachments ids={['a-1']} {...base()} />);
    await expect.element(screen.getByRole('status', { name: 'Loading attachment' })).toBeVisible();
    expect(document.querySelector('[data-testid="message-image-placeholder"]')).toBeNull();
    await screen.unmount();
    mounted.pop();
    const two = await mount(<MessageAttachments ids={['a-1', 'a-2']} thumbSize={{ width: 10, height: 10 }} {...base()} />);
    await expect.element(two.getByRole('status', { name: 'Loading attachment' }).first()).toBeVisible();
    expect(document.querySelector('[data-testid="message-image-placeholder"]')).toBeNull();
  });

  it('renders nothing when there are no attachment ids', async () => {
    await mount(<MessageAttachments ids={[]} {...base()} />);
    expect(document.querySelector('[data-testid="lightbox"]')).toBeNull();
  });

  it('renders a single image as a big inline thumbnail with reserved dimensions', async () => {
    const image = att({ id: 'img', filename: 'pic.png', contentType: 'image/png', thumbnailURL: 'https://files/pic-thumb.png', squareThumbnailURL: 'https://files/pic-sq.png', width: 640, height: 480 });
    batch = { map: mapOf(image), isLoading: false };
    const screen = await mount(<MessageAttachments ids={['img']} {...base()} />);
    const thumb = document.querySelector('[data-testid="message-image-thumb"]') as HTMLElement;
    expect(thumb).not.toBeNull();
    const img = thumb.querySelector('img') as HTMLImageElement;
    // getThumbnailDimensions scaled the 640×480 down to the 320px cap.
    expect(Number(img.getAttribute('width'))).toBeGreaterThan(0);
    expect(Number(img.getAttribute('height'))).toBeGreaterThan(0);
    await screen.getByTestId('message-image-thumb').click();
    expect(openSpy).toHaveBeenCalledWith('img');
  });

  it('renders a GIF from its animated original, not the static thumbnail', async () => {
    const gif = att({ id: 'gif', filename: 'party.gif', contentType: 'image/gif', url: 'https://files/party.gif', thumbnailURL: 'https://files/party-thumb.png', squareThumbnailURL: 'https://files/party-sq.png' });
    batch = { map: mapOf(gif), isLoading: false };
    await mount(<MessageAttachments ids={['gif']} {...base()} />);
    const img = document.querySelector('[data-testid="message-image-thumb"] img') as HTMLImageElement;
    expect(img.getAttribute('src')).toBe('https://files/party.gif');
  });

  it('falls back to the thumbnail for a GIF that has no original url', async () => {
    const gif = att({ id: 'gif2', filename: 'nourl.gif', contentType: 'image/gif', url: undefined, thumbnailURL: 'https://files/nourl-thumb.png', squareThumbnailURL: 'https://files/nourl-sq.png' });
    batch = { map: mapOf(gif), isLoading: false };
    await mount(<MessageAttachments ids={['gif2']} {...base()} />);
    const img = document.querySelector('[data-testid="message-image-thumb"] img') as HTMLImageElement;
    expect(img.getAttribute('src')).toBe('https://files/nourl-thumb.png');
  });

  it('renders a single image without intrinsic dimensions (no width/height attrs)', async () => {
    const image = att({ id: 'img2', filename: 'pic.png', contentType: 'image/png', thumbnailURL: 'https://files/pic-thumb.png', squareThumbnailURL: 'https://files/pic-sq.png' });
    batch = { map: mapOf(image), isLoading: false };
    await mount(<MessageAttachments ids={['img2']} {...base()} />);
    const img = document.querySelector('[data-testid="message-image-thumb"] img') as HTMLImageElement;
    expect(img.getAttribute('width')).toBeNull();
  });

  it('shows a video with a poster as its frame, at its size, with a play button', async () => {
    const video = att({
      id: 'v-1', filename: 'clip.mp4', contentType: 'video/mp4',
      thumbnailURL: 'https://thumbs/v-1', width: 1280, height: 720,
    });
    batch = { map: mapOf(video), isLoading: false };
    await mount(<MessageAttachments ids={['v-1']} {...base()} />);
    const thumb = document.querySelector('[data-testid="message-image-thumb"]') as HTMLButtonElement;
    expect(thumb.getAttribute('aria-label')).toBe('Play video clip.mp4');
    const img = thumb.querySelector('img') as HTMLImageElement;
    expect(img.getAttribute('src')).toBe('https://thumbs/v-1');
    // The box is reserved before the poster loads.
    expect(Number(img.getAttribute('width'))).toBeGreaterThan(0);
    expect(Number(img.getAttribute('height')) / Number(img.getAttribute('width'))).toBeCloseTo(720 / 1280, 1);
    expect(thumb.querySelector('[data-testid="message-video-play"]')).not.toBeNull();
    thumb.click();
    expect(openSpy).toHaveBeenCalledWith('v-1');
  });

  it("plays a phone's .mov like an MP4", async () => {
    const movie = att({
      id: 'v-2', filename: 'IMG_0042.MOV', contentType: 'video/quicktime',
      thumbnailURL: 'https://thumbs/v-2', width: 1080, height: 1920,
    });
    batch = { map: mapOf(movie), isLoading: false };
    await mount(<MessageAttachments ids={['v-2']} {...base()} />);
    const thumb = document.querySelector('[data-testid="message-image-thumb"]') as HTMLButtonElement;
    expect(thumb.getAttribute('aria-label')).toBe('Play video IMG_0042.MOV');
    expect(thumb.querySelector('[data-testid="message-video-play"]')).not.toBeNull();
    thumb.click();
    expect(openSpy).toHaveBeenCalledWith('v-2');
  });

  it('keeps a video without a poster as a file card', async () => {
    batch = { map: mapOf(att({ id: 'v-1', filename: 'clip.mp4', contentType: 'video/mp4' })), isLoading: false };
    await mount(<MessageAttachments ids={['v-1']} {...base()} />);
    expect(document.querySelector('[data-testid="message-image-thumb"]')).toBeNull();
    expect(document.querySelector('[data-testid="message-attachment-box"]')).not.toBeNull();
  });

  it('marks a video\'s square thumb among several attachments as playable', async () => {
    batch = {
      map: mapOf(
        att({ id: 'v-1', filename: 'clip.mp4', contentType: 'video/mp4', squareThumbnailURL: 'https://thumbs/v-1-sq' }),
        att({ id: 'i-1', filename: 'photo.png', contentType: 'image/png', squareThumbnailURL: 'https://thumbs/i-1-sq' }),
      ),
      isLoading: false,
    };
    await mount(<MessageAttachments ids={['v-1', 'i-1']} {...base()} />);
    const thumbs = document.querySelectorAll('[data-testid="message-attachment-thumb"]');
    expect(thumbs).toHaveLength(2);
    expect(document.querySelectorAll('[data-testid="message-attachment-video-play"]')).toHaveLength(1);
  });

  it('renders multiple attachments as compact rows with image preview + download links', async () => {
    const image = att({ id: 'img3', filename: 'photo.jpg', contentType: 'image/jpeg', squareThumbnailURL: 'https://files/photo-sq.jpg' });
    const pdf = att({ id: 'doc', filename: 'report.pdf', contentType: 'application/pdf' });
    batch = { map: mapOf(image, pdf), isLoading: false };
    await mount(<MessageAttachments ids={['img3', 'doc']} {...base()} />);
    const boxes = document.querySelectorAll('[data-testid="message-attachment-box"]');
    expect(boxes.length).toBe(2);
    // The image row shows a thumbnail <img>; the pdf row shows an icon.
    expect(document.querySelector('[data-testid="message-attachment-box"] img')).not.toBeNull();
    // Each attachment with a url renders a download link.
    const downloads = document.querySelectorAll('[data-testid="message-attachment-download"]');
    expect(downloads.length).toBe(2);
    expect((downloads[0] as HTMLAnchorElement).getAttribute('href')).toContain('download=1');
  });

  it('clicking a compact row opens the lightbox at that attachment', async () => {
    const image = att({ id: 'img3', filename: 'photo.jpg', contentType: 'image/jpeg', squareThumbnailURL: 'https://files/photo-sq.jpg' });
    const pdf = att({ id: 'doc', filename: 'report.pdf', contentType: 'application/pdf' });
    batch = { map: mapOf(image, pdf), isLoading: false };
    await mount(<MessageAttachments ids={['img3', 'doc']} {...base()} />);
    const boxes = document.querySelectorAll('[data-testid="message-attachment-box"]');
    expect(boxes.length).toBe(2);
    (boxes[1] as HTMLElement).click();
    expect(openSpy).toHaveBeenCalledWith('doc');
  });

  it('shows a row-shaped skeleton, the same size as the file row, while attachment metadata is still fetching', async () => {
    batch = { map: new Map(), isLoading: true };
    const loading = await mount(<MessageAttachments ids={['a-1', 'a-2']} {...base()} />);
    const skeleton = loading.getByRole('status', { name: 'Loading attachment' }).first();
    await expect.element(skeleton).toBeVisible();
    const held = skeleton.element().getBoundingClientRect();
    await loading.unmount();
    mounted.pop();
    batch = { map: mapOf(att({ id: 'a-1', filename: 'one.pdf' }), att({ id: 'a-2', filename: 'two.pdf' })), isLoading: false };
    const loaded = await mount(<MessageAttachments ids={['a-1', 'a-2']} {...base()} />);
    const row = loaded.getByTestId('message-attachment-box').first().element().parentElement!.getBoundingClientRect();
    expect(Math.round(row.width)).toBe(Math.round(held.width));
    expect(Math.round(row.height)).toBe(Math.round(held.height));
  });

  it('shows an unavailable placeholder when metadata resolves but the row is missing', async () => {
    batch = { map: new Map(), isLoading: false };
    const screen = await mount(<MessageAttachments ids={['gone']} {...base()} />);
    await expect.element(screen.getByText('Attachment unavailable')).toBeVisible();
  });

  it('reports a content-height change once all attachments are resolved', async () => {
    const pdf = att({ id: 'doc2', filename: 'a.pdf', contentType: 'application/pdf' });
    batch = { map: mapOf(pdf), isLoading: false };
    const onContentHeightChange = vi.fn();
    await mount(<MessageAttachments ids={['doc2']} {...base()} onContentHeightChange={onContentHeightChange} />);
    await vi.waitFor(() => expect(onContentHeightChange).toHaveBeenCalled());
  });
});
