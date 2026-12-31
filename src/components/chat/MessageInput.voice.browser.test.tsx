import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-react';
import { userEvent } from 'vitest/browser';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ComponentProps } from 'react';
import { MessageInput } from './MessageInput';
import { fakeMicrophone } from '@/test/audio-fixture';
import { MAX_MESSAGE_BODY_CHARS } from '@/lib/limits';

// Voice notes in the message box, recorded by the browser's own recorder
// (test/media-recorder where it has none) from a microphone that hears a tone.

const upload = vi.hoisted(() => vi.fn());
const apiFetch = vi.hoisted(() => vi.fn());
const showToast = vi.hoisted(() => vi.fn());
vi.mock('@/lib/api', () => ({
  apiFetch,
  setAccessToken: vi.fn(),
  getAccessToken: vi.fn(() => null),
  clearAccessToken: vi.fn(),
  refreshAccessToken: vi.fn().mockResolvedValue(null),
  ApiError: class ApiError extends Error {},
}));
vi.mock('@/lib/toast', () => ({ showToast, clearToasts: vi.fn() }));
vi.mock('@/hooks/useSettings', () => ({
  useWorkspaceSettings: () => ({ data: { maxUploadBytes: 0, allowedExtensions: [] } }),
}));
vi.mock('@/hooks/useConversations', () => ({
  useOpenDM: () => ({ openDM: vi.fn(), isPending: false }),
  useAllUsers: () => ({ data: [] }),
}));
vi.mock('@/hooks/useAttachments', () => ({
  uploadAttachment: upload,
  useDeleteDraftAttachment: () => ({ mutateAsync: vi.fn(), mutate: vi.fn(), isPending: false }),
  useAttachmentsBatch: () => ({ map: new Map(), isLoading: false }),
}));

const phone = () => window.innerWidth <= 767;
let microphone: ReturnType<typeof fakeMicrophone>;

beforeEach(() => {
  apiFetch.mockReset().mockResolvedValue([]);
  showToast.mockReset();
  upload.mockReset().mockImplementation(async (file: File) => ({
    id: 'v-1', filename: file.name, contentType: file.type, size: file.size,
  }));
  microphone = fakeMicrophone();
});
afterEach(() => {
  vi.restoreAllMocks();
});

type Props = Partial<ComponentProps<typeof MessageInput>>;
async function composer(props: Props = {}) {
  const onSend = vi.fn();
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const ui = (
    <QueryClientProvider client={qc}>
      <MessageInput onSend={onSend} {...props} />
    </QueryClientProvider>
  );
  const screen = await render(ui);
  return { screen, onSend };
}
type Screen = Awaited<ReturnType<typeof composer>>['screen'];

const mic = (screen: Screen) => screen.getByRole('button', { name: 'Record a voice note' });
const boxHeight = () => document.querySelector('[data-message-composer]')!.getBoundingClientRect().height;
const micIsOff = () => microphone.mic.stream!.getTracks().every((t) => t.readyState === 'ended');
// A second in: past the length of a slip of the finger.
async function record(screen: Screen) {
  await mic(screen).click();
  await expect.element(screen.getByTestId('voice-time')).toHaveTextContent('0:01');
}
const messagePosts = () => apiFetch.mock.calls.filter(([, init]) => (init as RequestInit | undefined)?.method === 'POST');

describe('voice notes in the message box', () => {
  it('records and sends one, without the box changing height', async () => {
    const { screen, onSend } = await composer();
    const idle = boxHeight();
    await record(screen);
    expect(boxHeight()).toBe(idle);
    expect(screen.getByTestId('voice-levels').element().children.length).toBeGreaterThan(3);
    await screen.getByRole('button', { name: 'Send voice note' }).click();
    await vi.waitFor(() => expect(onSend).toHaveBeenCalledWith({ body: '', attachmentIDs: ['v-1'] }));

    const [file, { voice }] = upload.mock.calls[0] as [File, { voice: { durationMs: number; waveform: number[] } }];
    expect(file.name).toMatch(/^Voice note \d{4}-\d\d-\d\d \d\d\.\d\d\.(m4a|webm|ogg)$/);
    expect(file.size).toBeGreaterThan(500);
    expect(voice.durationMs).toBeGreaterThanOrEqual(1000);
    expect(voice.waveform).toHaveLength(64);
    expect(Math.max(...voice.waveform)).toBe(100);
    expect(micIsOff()).toBe(true);
    await expect.element(mic(screen)).toBeVisible();
    expect(boxHeight()).toBe(idle);
  });

  it('takes the toolbar\'s place on a phone with the keyboard up', async () => {
    if (!phone()) return;
    const { screen, onSend } = await composer();
    await screen.getByLabelText('Message input').click();
    await expect.element(screen.getByRole('toolbar', { name: 'Formatting' })).toBeVisible();
    await record(screen);
    expect(screen.getByRole('toolbar').elements()).toHaveLength(0);
    await expect.element(screen.getByLabelText('Message input')).toBeVisible();
    // The press must not close the keyboard: that moved the bar away from
    // under the finger, and nothing was sent.
    await screen.getByRole('button', { name: 'Send voice note' }).click();
    await vi.waitFor(() => expect(onSend).toHaveBeenCalledTimes(1));
  });

  it('stops into the message, to hear it and write with it first', async () => {
    const { screen, onSend } = await composer();
    await record(screen);
    await screen.getByRole('button', { name: 'Stop and add to message' }).click();
    await expect.element(screen.getByTestId('attachment-chip').getByTestId('audio-player')).toBeVisible();
    expect(onSend).not.toHaveBeenCalled();
    await screen.getByLabelText('Message input').click();
    await userEvent.keyboard('listen to this');
    await screen.getByRole('button', { name: 'Send message' }).click();
    expect(onSend).toHaveBeenCalledWith({ body: 'listen to this', attachmentIDs: ['v-1'] });
  });

  it('sends what is written along with the note', async () => {
    const { screen, onSend } = await composer({ initialBody: 'the plan' });
    if (phone()) return; // The phone's microphone shows only in an empty box.
    await record(screen);
    await screen.getByLabelText('Message input').click();
    await userEvent.keyboard('{Enter}');
    await vi.waitFor(() => expect(onSend).toHaveBeenCalledWith({ body: 'the plan', attachmentIDs: ['v-1'] }));
  });

  it('adds the note to a message that cannot go yet, instead of losing it', async () => {
    if (phone()) return;
    const { screen, onSend } = await composer({ initialBody: 'x'.repeat(MAX_MESSAGE_BODY_CHARS + 1) });
    await record(screen);
    await screen.getByRole('button', { name: 'Send voice note' }).click();
    await expect.element(screen.getByTestId('attachment-chip')).toBeVisible();
    expect(onSend).not.toHaveBeenCalled();
  });

  it('discards one, and a slip of the finger', async () => {
    const { screen, onSend } = await composer();
    await record(screen);
    await screen.getByRole('button', { name: 'Discard voice note' }).click();
    await expect.element(mic(screen)).toBeVisible();
    expect(micIsOff()).toBe(true);

    const clock = vi.spyOn(performance, 'now').mockReturnValue(5000);
    await mic(screen).click();
    await screen.getByRole('button', { name: 'Send voice note' }).click();
    clock.mockRestore();
    await expect.element(mic(screen)).toBeVisible();
    expect(upload).not.toHaveBeenCalled();
    expect(onSend).not.toHaveBeenCalled();
  });

  it('says why it cannot record, and tries again', async () => {
    microphone.getUserMedia.mockRejectedValueOnce(new DOMException('', 'NotAllowedError'));
    const { screen } = await composer();
    await mic(screen).click();
    await expect.element(screen.getByRole('alert')).toMatchTextContent("can't use your microphone");
    await record(screen);
    expect(screen.getByRole('alert').elements()).toHaveLength(0);
  });

  it('says so when the microphone hears nothing', async () => {
    microphone.getUserMedia.mockImplementation(async () => {
      const context = new AudioContext();
      void context.resume();
      return context.createMediaStreamDestination().stream;
    });
    const { screen } = await composer();
    await mic(screen).click();
    await expect.element(screen.getByText('No sound from your microphone')).toBeVisible();
  });

  it('keeps a note that failed to upload, to try again or drop', async () => {
    upload.mockRejectedValueOnce(new Error('offline')).mockRejectedValueOnce(new Error('offline'));
    const { screen, onSend } = await composer();
    await record(screen);
    await screen.getByRole('button', { name: 'Send voice note' }).click();
    await expect.element(screen.getByRole('alert')).toHaveTextContent("Couldn't upload your voice note.");
    const again = screen.getByRole('button', { name: 'Try again' });
    await again.click();
    await vi.waitFor(() => expect(upload).toHaveBeenCalledTimes(2));
    await again.click();
    await vi.waitFor(() => expect(onSend).toHaveBeenCalledWith({ body: '', attachmentIDs: ['v-1'] }));
    expect(upload.mock.calls[2][0]).toBe(upload.mock.calls[0][0]);
  });

  // The failed note took the text's place on a phone: nothing could be
  // written until it was sent or dropped.
  it('lets you write and send while a failed note waits, and keeps it', async () => {
    upload.mockRejectedValueOnce(new Error('offline'));
    const { screen, onSend } = await composer();
    await record(screen);
    await screen.getByRole('button', { name: 'Send voice note' }).click();
    const again = screen.getByRole('button', { name: 'Try again' });
    await expect.element(again).toBeVisible();
    const input = screen.getByLabelText('Message input');
    await expect.element(input).toBeVisible();
    // A new recording would replace the one kept.
    expect(mic(screen).elements()).toHaveLength(0);
    await input.click();
    await userEvent.keyboard('On my way');
    await screen.getByRole('button', { name: 'Send message' }).click();
    await vi.waitFor(() => expect(onSend).toHaveBeenCalledWith({ body: 'On my way', attachmentIDs: [] }));
    await again.click();
    await vi.waitFor(() => expect(onSend).toHaveBeenLastCalledWith({ body: '', attachmentIDs: ['v-1'] }));
    await expect.element(mic(screen)).toBeVisible();
  });

  it('shows it is sending or adding, and takes one press', async () => {
    let done!: () => void;
    upload.mockImplementation(() => new Promise((resolve) => {
      done = () => resolve({ id: 'v-1', filename: 'Voice note.m4a', contentType: 'audio/mp4', size: 1 });
    }));
    const { screen, onSend } = await composer();
    await record(screen);
    await screen.getByRole('button', { name: 'Send voice note' }).click();
    await expect.element(screen.getByText('Sending voice note…')).toBeVisible();
    await vi.waitFor(() => expect(upload).toHaveBeenCalledTimes(1));
    if (!phone()) {
      await screen.getByLabelText('Message input').click();
      await userEvent.keyboard('{Enter}');
      expect(onSend).not.toHaveBeenCalled();
    }
    done();
    await vi.waitFor(() => expect(onSend).toHaveBeenCalledTimes(1));
    await record(screen);
    await screen.getByRole('button', { name: 'Stop and add to message' }).click();
    await expect.element(screen.getByText('Adding voice note…')).toBeVisible();
    await vi.waitFor(() => expect(upload).toHaveBeenCalledTimes(2));
    done();
    await expect.element(screen.getByTestId('attachment-chip')).toBeVisible();
  });

  it('ends a recording that stops by itself in the message', async () => {
    const { screen } = await composer();
    await record(screen);
    // The microphone was unplugged.
    microphone.mic.stream!.getTracks().forEach((t) => t.stop());
    await expect.element(screen.getByTestId('attachment-chip')).toBeVisible();
  });

  it('has no microphone where a message is edited, or where nothing can be recorded', async () => {
    const edit = await composer({ submitLabel: 'Save', onCancel: vi.fn(), initialBody: 'hi' });
    await expect.element(edit.screen.getByRole('button', { name: 'Save' })).toBeVisible();
    expect(mic(edit.screen).elements()).toHaveLength(0);
    await edit.screen.unmount();
    vi.spyOn(MediaRecorder, 'isTypeSupported').mockReturnValue(false);
    const old = await composer();
    await expect.element(old.screen.getByRole('button', { name: 'Send message' })).toBeVisible();
    expect(mic(old.screen).elements()).toHaveLength(0);
  });
});

describe('leaving the chat with a voice note under way', () => {
  const chat: Props = { focusKey: 'ch-1', typingParentID: 'ch-1', typingParentType: 'channel' };

  it('keeps one still recording in that chat\'s draft', async () => {
    const onDraftChange = vi.fn();
    const { screen, onSend } = await composer({ ...chat, onDraftChange });
    await record(screen);
    await screen.unmount();
    await vi.waitFor(() => expect(onDraftChange).toHaveBeenCalledWith({ body: '', attachmentIDs: ['v-1'] }, { notify: true }));
    expect(micIsOff()).toBe(true);
    expect(onSend).not.toHaveBeenCalled();
  });

  async function leaveWhileSending(props: Props, outcome: 'uploaded' | 'failed') {
    let finish!: () => void;
    upload.mockImplementation(() => new Promise((resolve, reject) => {
      finish = () => (outcome === 'uploaded'
        ? resolve({ id: 'v-1', filename: 'Voice note.m4a', contentType: 'audio/mp4', size: 1 })
        : reject(new Error('offline')));
    }));
    const { screen, onSend } = await composer(props);
    await record(screen);
    await screen.getByRole('button', { name: 'Send voice note' }).click();
    await vi.waitFor(() => expect(upload).toHaveBeenCalled());
    await screen.unmount();
    finish();
    return onSend;
  }

  it('sends one already sent off to that chat, never through the next one', async () => {
    const onSend = await leaveWhileSending(chat, 'uploaded');
    await vi.waitFor(() => expect(messagePosts()).toHaveLength(1));
    expect(messagePosts()[0][0]).toBe('/api/v1/channels/ch-1/messages');
    expect(JSON.parse(messagePosts()[0][1].body)).toEqual({ body: '', attachmentIDs: ['v-1'], parentMessageID: '' });
    expect(onSend).not.toHaveBeenCalled();
  });

  it('sends to the thread of a conversation', async () => {
    await leaveWhileSending({ typingParentID: 'dm-1', typingParentType: 'conversation', typingThreadRootID: 'm-1' }, 'uploaded');
    await vi.waitFor(() => expect(messagePosts()).toHaveLength(1));
    expect(messagePosts()[0][0]).toBe('/api/v1/conversations/dm-1/messages');
    expect(JSON.parse(messagePosts()[0][1].body)).toMatchObject({ parentMessageID: 'm-1' });
  });

  it('says so when it could not be sent', async () => {
    apiFetch.mockImplementation(async (path: string) => {
      if (path.endsWith('/messages')) throw new Error('offline');
      return [];
    });
    await leaveWhileSending(chat, 'uploaded');
    await vi.waitFor(() => expect(showToast).toHaveBeenCalledWith("Your voice note couldn't be sent."));
  });

  it('says so when it could not be uploaded', async () => {
    await leaveWhileSending(chat, 'failed');
    await vi.waitFor(() => expect(showToast).toHaveBeenCalledWith("Your voice note couldn't be sent."));
  });

  it('says so when a chat not started yet was left', async () => {
    await leaveWhileSending({}, 'uploaded');
    await vi.waitFor(() => expect(showToast).toHaveBeenCalledWith("Your voice note couldn't be sent."));
    expect(messagePosts()).toHaveLength(0);
  });

  it('tries a failed one once more, for the draft', async () => {
    upload.mockRejectedValue(new Error('offline'));
    const { screen } = await composer(chat);
    await record(screen);
    await screen.getByRole('button', { name: 'Stop and add to message' }).click();
    await expect.element(screen.getByRole('button', { name: 'Try again' })).toBeVisible();
    await screen.unmount();
    await vi.waitFor(() => expect(showToast).toHaveBeenCalledWith("Your voice note couldn't be saved."));
  });

  it('turns the microphone off if it was still starting', async () => {
    const { screen } = await composer(chat);
    let grant!: () => void;
    const context = new AudioContext();
    const stream = context.createMediaStreamDestination().stream;
    microphone.getUserMedia.mockImplementation(() => new Promise((resolve) => { grant = () => resolve(stream); }));
    await mic(screen).click();
    await expect.element(screen.getByRole('button', { name: 'Send voice note' })).toBeDisabled();
    await screen.unmount();
    grant();
    await vi.waitFor(() => expect(stream.getTracks()[0].readyState).toBe('ended'));
    expect(upload).not.toHaveBeenCalled();
  });
});
