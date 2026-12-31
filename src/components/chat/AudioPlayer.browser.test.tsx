import { afterEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-react';
import { MessageAttachments } from './MessageAttachments';
import { AttachmentChip } from './AttachmentChip';
import { ImageLightbox } from './ImageLightbox';
import { toneWav } from '@/test/audio-fixture';
import { useAudioPlayerStore } from '@/stores/audio-player';
import type { Attachment } from '@/types';

// Voice notes and audio files played by the browser itself, from real files.

let batch: { map: Map<string, Attachment>; isLoading: boolean };
vi.mock('@/hooks/useAttachments', () => ({ useAttachmentsBatch: () => batch }));

const urls: string[] = [];
function urlOf(file: File): string {
  const url = URL.createObjectURL(file);
  urls.push(url);
  return url;
}
afterEach(() => {
  for (const url of urls.splice(0)) URL.revokeObjectURL(url);
});

const WAVE = Array.from({ length: 64 }, (_, i) => (i % 8) * 14);
function audio(over: Partial<Attachment> = {}): Attachment {
  return {
    id: 'a-1', sha256: '', size: 2048, contentType: 'audio/wav', filename: 'standup.wav',
    url: urlOf(toneWav(20)), createdBy: 'u-1', createdAt: '2026-01-05T09:00:00Z', ...over,
  };
}
const voiceNote = (over: Partial<Attachment> = {}) =>
  audio({ filename: 'Voice note.wav', voice: { durationMs: 20_000, waveform: WAVE }, ...over });

function messageWith(...atts: Attachment[]) {
  batch = { map: new Map(atts.map((a) => [a.id, a])), isLoading: false };
  return render(
    <MessageAttachments ids={atts.map((a) => a.id)} messageID="m-1" authorName="Alice" postedAt="2026-01-05T09:00:00Z" />,
  );
}

function moveTo(slider: Element, value: number) {
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(slider, String(value));
  slider.dispatchEvent(new Event('input', { bubbles: true }));
}

describe('a voice note in a message', () => {
  it('shows its waveform and length before anything is loaded, in the box a file takes', async () => {
    const screen = await messageWith(voiceNote({ downloadURL: '/download/a-1' }));
    const row = screen.getByTestId('message-audio');
    await expect.element(row).toBeVisible();
    expect(row.element().getBoundingClientRect().height).toBe(48);
    await expect.element(screen.getByTestId('audio-time')).toHaveTextContent('0:20');
    // Bars all alike, filling the space they have.
    const wave = screen.getByTestId('audio-waveform').element();
    const bars = [...wave.children].map((bar) => bar.getBoundingClientRect());
    expect(bars.every((bar) => bar.width === 2 && bar.height >= 2)).toBe(true);
    expect(wave.getBoundingClientRect().right - bars.at(-1)!.right).toBeLessThan(4);
    const download = screen.getByRole('link', { name: 'Download Voice note.wav' });
    await expect.element(download).toHaveAttribute('href', '/download/a-1');
    await expect.element(download).toHaveAttribute('download', 'Voice note.wav');
  });

  it('plays, moves along, and pauses where it is', async () => {
    const screen = await messageWith(voiceNote());
    await screen.getByRole('button', { name: 'Play voice note' }).click();
    await expect.element(screen.getByTestId('audio-time')).toHaveTextContent('0:01');
    await screen.getByRole('button', { name: 'Pause voice note' }).click();
    await expect.element(screen.getByRole('button', { name: 'Play voice note' })).toBeVisible();
    const slider = screen.getByRole('slider', { name: 'Position in voice note' });
    await expect.element(slider).toHaveAttribute('aria-valuetext', expect.stringMatching(/^0:0[1-4] of 0:20$/));
    const played = screen.getByTestId('audio-waveform').element().querySelectorAll('.bg-foreground');
    expect(played.length).toBeGreaterThan(0);
    expect(played.length).toBeLessThan(screen.getByTestId('audio-waveform').element().children.length);
  });

  it('starts from the place picked on its waveform', async () => {
    const screen = await messageWith(voiceNote());
    moveTo(screen.getByRole('slider').element(), 12);
    await expect.element(screen.getByTestId('audio-time')).toHaveTextContent('0:12');
    moveTo(screen.getByRole('slider').element(), 4);
    await expect.element(screen.getByTestId('audio-time')).toHaveTextContent('0:04');
  });

  it('changes speed for every player at once', async () => {
    const screen = await messageWith(voiceNote(), voiceNote({ id: 'a-2' }));
    await screen.getByTestId('audio-rate').first().click();
    await expect.element(screen.getByTestId('audio-rate').nth(1)).toHaveTextContent('1.5x');
  });

  it('starting one stops the other', async () => {
    const screen = await messageWith(voiceNote(), voiceNote({ id: 'a-2' }));
    await screen.getByRole('button', { name: 'Play voice note' }).first().click();
    await expect.element(screen.getByTestId('audio-play').first()).toHaveAttribute('aria-label', 'Pause voice note');
    await screen.getByTestId('audio-play').nth(1).click();
    await expect.element(screen.getByTestId('audio-play').nth(1)).toHaveAttribute('aria-label', 'Pause voice note');
    await expect.element(screen.getByTestId('audio-play').first()).toHaveAttribute('aria-label', 'Play voice note');
  });
});

describe('an audio file in a message', () => {
  it('shows its name and size with a download, then where it is once played', async () => {
    const screen = await messageWith(audio());
    await expect.element(screen.getByText('standup.wav')).toBeVisible();
    await expect.element(screen.getByText('2.0 KB')).toBeVisible();
    await expect.element(screen.getByTestId('message-attachment-download')).toHaveAttribute('download', 'standup.wav');
    expect(screen.getByRole('slider').elements()).toHaveLength(0);
    await screen.getByRole('button', { name: 'Play standup.wav' }).click();
    await expect.element(screen.getByRole('slider', { name: 'Position in standup.wav' })).toHaveAttribute('max', '20');
    await expect.element(screen.getByTestId('audio-time')).toHaveTextContent('0:01');
  });

  it('becomes an ordinary file when the browser cannot play it', async () => {
    const broken = new File(['not a sound'], 'old.mp3', { type: 'audio/mpeg' });
    const screen = await messageWith(audio({ filename: 'old.mp3', contentType: 'audio/mpeg', url: urlOf(broken) }));
    await screen.getByRole('button', { name: 'Play old.mp3' }).click();
    await expect.element(screen.getByRole('button', { name: 'Open old.mp3' })).toBeVisible();
    await expect.element(screen.getByTestId('message-attachment-download')).toBeVisible();
  });
});

describe('a voice note in the message box', () => {
  const chip = { id: 'd-1', filename: 'Voice note.wav', contentType: 'audio/wav', size: 9, progress: 1, voice: { durationMs: 20_000, waveform: WAVE } };

  it('can be heard before it is sent, and stops when it goes', async () => {
    const screen = await render(<AttachmentChip att={{ ...chip, localURL: urlOf(toneWav(20)) }} onRemove={vi.fn()} />);
    await screen.getByRole('button', { name: 'Play voice note' }).click();
    await vi.waitFor(() => expect(useAudioPlayerStore.getState()).toMatchObject({ id: 'd-1', playing: true }));
    // Its remove button is part of the chip, not hanging off its corner.
    const box = screen.getByTestId('attachment-chip').element().getBoundingClientRect();
    const remove = screen.getByRole('button', { name: 'Remove Voice note.wav' }).element().getBoundingClientRect();
    expect(remove.right).toBeLessThanOrEqual(box.right);
    expect(remove.top).toBeGreaterThanOrEqual(box.top);
    await screen.unmount();
    expect(useAudioPlayerStore.getState()).toMatchObject({ id: null, playing: false });
  });

  it('plays a saved one from its address, and is a plain file without one', async () => {
    const screen = await render(<AttachmentChip att={{ ...chip, url: '/saved' }} />);
    await expect.element(screen.getByTestId('audio-player')).toBeVisible();
    await screen.rerender(<AttachmentChip att={chip} />);
    await expect.element(screen.getByText('Voice note.wav')).toBeVisible();
  });
});

describe('audio in the file viewer', () => {
  it('plays on the download card, and stops when the viewer closes', async () => {
    const file = audio();
    const viewer = (open: boolean) => (
      <ImageLightbox
        open={open} onClose={vi.fn()} index={0} onIndexChange={vi.fn()} authorName="Alice" postedAt={file.createdAt}
        images={[{ id: file.id, url: file.url!, filename: file.filename, contentType: file.contentType, size: file.size }]}
      />
    );
    const screen = await render(viewer(true));
    await screen.getByTestId('image-lightbox-audio').getByTestId('audio-play').click();
    await vi.waitFor(() => expect(useAudioPlayerStore.getState().playing).toBe(true));
    await expect.element(screen.getByTestId('image-lightbox-file-download')).toBeVisible();
    await screen.rerender(viewer(false));
    await vi.waitFor(() => expect(useAudioPlayerStore.getState()).toMatchObject({ id: null, playing: false }));
  });
});
