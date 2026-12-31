import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  canRecordVoice,
  loudness,
  MAX_VOICE_NOTE_MS,
  microphoneErrorMessage,
  resampleLevels,
  startVoiceRecording,
  WAVEFORM_POINTS,
  waveformOf,
} from './voice-recorder';

// The recorder over fakes of the browser's audio parts, for what a real one
// can't be made to do in a test: other formats, a lost microphone, ten minutes.
// The real recorder runs in MessageInput.voice.browser.test.tsx.

let supported: string[];
let sound: number;
let recorders: FakeRecorder[];
const track = { stop: vi.fn() };
const close = vi.fn();

class FakeRecorder {
  static isTypeSupported = (type: string) => supported.includes(type);
  state = 'inactive';
  ondataavailable?: (e: { data: Blob }) => void;
  onstop?: () => void;
  mimeType: string;
  constructor(_stream: unknown, options: { mimeType: string }) {
    if (options.mimeType === 'broken') throw new Error('no encoder');
    this.mimeType = options.mimeType;
    recorders.push(this);
  }
  start() {
    this.state = 'recording';
  }
  stop() {
    this.state = 'inactive';
    this.ondataavailable?.({ data: new Blob(['sound']) });
    this.onstop?.();
  }
}

class FakeContext {
  resume = () => Promise.resolve();
  close = close;
  createAnalyser = () => ({ fftSize: 8, getFloatTimeDomainData: (out: Float32Array) => out.fill(sound) });
  createMediaStreamSource = () => ({ connect: vi.fn() });
}

const AAC = 'audio/mp4;codecs=mp4a.40.2';
const getUserMedia = vi.fn();

beforeEach(() => {
  vi.useFakeTimers({ now: new Date(2026, 0, 5, 9, 7), toFake: ['setInterval', 'clearInterval', 'performance', 'Date'] });
  supported = [AAC, 'audio/webm;codecs=opus', 'audio/ogg;codecs=opus'];
  sound = 0.2;
  recorders = [];
  track.stop.mockClear();
  close.mockClear();
  getUserMedia.mockReset().mockResolvedValue({ getTracks: () => [track] });
  vi.stubGlobal('MediaRecorder', FakeRecorder);
  vi.stubGlobal('AudioContext', FakeContext);
  Object.defineProperty(navigator, 'mediaDevices', { configurable: true, value: { getUserMedia } });
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  Reflect.deleteProperty(navigator, 'mediaDevices');
});

describe('canRecordVoice', () => {
  it('needs a microphone API and a format it can record', () => {
    expect(canRecordVoice()).toBe(true);
    supported = [];
    expect(canRecordVoice()).toBe(false);
    vi.stubGlobal('MediaRecorder', undefined);
    expect(canRecordVoice()).toBe(false);
    Reflect.deleteProperty(navigator, 'mediaDevices');
    expect(canRecordVoice()).toBe(false);
  });

  const ANDROID_APP = 'Mozilla/5.0 (Linux; Android 14; Phone Build/UP1A; wv) AppleWebKit/537.36 Version/4.0 Chrome/159.0 Mobile Safari/537.36';
  const MAC_APP = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 ex/0.0.23 Chrome/150.0 Electron/42.0 Safari/537.36';
  const IPHONE_APP = 'Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148';
  it.each([
    ['the Android app', ANDROID_APP, false],
    ['the desktop app', MAC_APP, false],
    ['the iPhone app', IPHONE_APP, true],
  ])('in %s, needs a version that says it can', (_, userAgent, native) => {
    if (native) vi.stubGlobal('Capacitor', { isNativePlatform: () => true });
    vi.stubGlobal('navigator', Object.create(navigator, { userAgent: { value: userAgent, configurable: true } }));
    expect(canRecordVoice()).toBe(false);
    vi.stubGlobal('navigator', Object.create(navigator, { userAgent: { value: `${userAgent} ex-mic` } }));
    expect(canRecordVoice()).toBe(true);
  });

  it('needs no such thing in a phone\'s browser', () => {
    vi.stubGlobal('navigator', Object.create(navigator, { userAgent: { value: ANDROID_APP.replace('; wv', '') } }));
    expect(canRecordVoice()).toBe(true);
  });
});

describe('startVoiceRecording', () => {
  it.each([
    [AAC, 'm4a', 'audio/mp4'],
    ['audio/webm;codecs=opus', 'webm', 'audio/webm'],
    ['audio/ogg;codecs=opus', 'ogg', 'audio/ogg'],
  ])('records %s as a .%s file', async (mimeType, extension, type) => {
    supported = [mimeType];
    const recording = await startVoiceRecording(vi.fn());
    vi.advanceTimersByTime(3000);
    const { file, voice } = await recording.finish();
    expect(file.name).toBe(`Voice note 2026-01-05 09.07.${extension}`);
    expect(file.type).toBe(type);
    expect(file.size).toBe(5);
    expect(voice.durationMs).toBe(3000);
    expect(voice.waveform).toEqual(Array(WAVEFORM_POINTS).fill(100));
    expect(track.stop).toHaveBeenCalledTimes(1);
    expect(close).toHaveBeenCalledTimes(1);
    // Its length no longer grows.
    vi.advanceTimersByTime(5000);
    expect(recording.elapsedMs()).toBe(3000);
  });

  it('refuses where nothing can be recorded, without asking for the microphone', async () => {
    supported = [];
    await expect(startVoiceRecording(vi.fn())).rejects.toThrow('cannot record');
    expect(getUserMedia).not.toHaveBeenCalled();
  });

  it('turns the microphone off when the recorder will not start', async () => {
    vi.stubGlobal('MediaRecorder', class extends FakeRecorder {
      override start() {
        throw new Error('no encoder');
      }
    });
    await expect(startVoiceRecording(vi.fn())).rejects.toThrow('no encoder');
    expect(track.stop).toHaveBeenCalledTimes(1);
  });

  it('ends by itself at the longest length, once', async () => {
    const onEnded = vi.fn();
    const recording = await startVoiceRecording(onEnded);
    vi.advanceTimersByTime(MAX_VOICE_NOTE_MS);
    expect(onEnded).toHaveBeenCalledTimes(1);
    const { voice } = await recording.finish();
    expect(voice.durationMs).toBe(MAX_VOICE_NOTE_MS);
    expect(onEnded).toHaveBeenCalledTimes(1);
  });

  it('ends by itself when the microphone goes away, keeping what it heard', async () => {
    const onEnded = vi.fn();
    const recording = await startVoiceRecording(onEnded);
    vi.advanceTimersByTime(1000);
    recorders[0].stop();
    expect(onEnded).toHaveBeenCalledTimes(1);
    expect((await recording.finish()).file.size).toBe(5);
  });

  it('cancel turns the microphone off and reports nothing', async () => {
    const onEnded = vi.fn();
    const recording = await startVoiceRecording(onEnded);
    recording.cancel();
    recorders[0].stop();
    expect(track.stop).toHaveBeenCalledTimes(1);
    expect(onEnded).not.toHaveBeenCalled();
  });

  it('notices a microphone that hears nothing at all', async () => {
    sound = 0;
    const recording = await startVoiceRecording(vi.fn());
    vi.advanceTimersByTime(1000);
    expect(recording.isSilent()).toBe(false);
    vi.advanceTimersByTime(1500);
    expect(recording.isSilent()).toBe(true);
    sound = 0.2;
    vi.advanceTimersByTime(100);
    expect(recording.isSilent()).toBe(false);
    expect((await recording.finish()).voice.waveform).toContain(100);
  });
});

describe('waveform', () => {
  it('measures loudness the way an ear does', () => {
    expect(loudness(new Float32Array(4))).toBe(0);
    expect(loudness(new Float32Array(4).fill(1))).toBe(1);
    expect(loudness(new Float32Array(4).fill(0.001))).toBe(0);
    const speech = loudness(new Float32Array(4).fill(0.03));
    expect(speech).toBeGreaterThan(0.4);
    expect(speech).toBeLessThan(0.7);
  });

  it('squeezes to the loudest of each stretch, and stretches a short one', () => {
    expect(resampleLevels([0, 1, 0.2, 0.4], 2)).toEqual([1, 0.4]);
    expect(resampleLevels([0.5, 1], 4)).toEqual([0.5, 0.5, 1, 1]);
    expect(resampleLevels([], 2)).toEqual([0, 0]);
  });

  it('keeps whole numbers up to 100, and a flat line for silence', () => {
    const wave = waveformOf([0.1, 0.3]);
    expect(wave).toHaveLength(WAVEFORM_POINTS);
    expect(Math.max(...wave)).toBe(100);
    expect(wave.every(Number.isInteger)).toBe(true);
    expect(waveformOf([0, 0])).toEqual(Array(WAVEFORM_POINTS).fill(0));
  });
});

describe('microphoneErrorMessage', () => {
  it.each([
    [new DOMException('', 'NotAllowedError'), "can't use your microphone"],
    [new DOMException('', 'SecurityError'), "can't use your microphone"],
    [new DOMException('', 'NotFoundError'), 'No microphone found'],
    [new DOMException('', 'NotReadableError'), 'Another app'],
    ['odd', 'Another app'],
  ])('%s', (err, says) => {
    expect(microphoneErrorMessage(err)).toContain(says);
  });
});
