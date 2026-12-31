import { isNativePlatform } from '@/lib/capacitor';
import type { VoiceNote } from '@/types';

// Records a voice note from the microphone, with its waveform measured as it
// goes: what a message shows before any of its audio is loaded.

// The server takes a minute more (maxVoiceNote in attachment_voice.go).
export const MAX_VOICE_NOTE_MS = 10 * 60 * 1000;
// Shorter than this is a slip of the finger, not a note.
export const MIN_VOICE_NOTE_MS = 700;
export const WAVEFORM_POINTS = 64;

const LEVEL_INTERVAL_MS = 100;
// With no sound at all for this long, the microphone is probably muted.
const SILENT_AFTER_MS = 2000;

// AAC in an MP4 first: every browser and phone plays and seeks it. The rest is
// for browsers that can't record it (Firefox).
const FORMATS = [
  { mimeType: 'audio/mp4;codecs=mp4a.40.2', extension: 'm4a' },
  { mimeType: 'audio/webm;codecs=opus', extension: 'webm' },
  { mimeType: 'audio/ogg;codecs=opus', extension: 'ogg' },
];

function recordingFormat() {
  if (typeof MediaRecorder === 'undefined') return undefined;
  return FORMATS.find((f) => MediaRecorder.isTypeSupported(f.mimeType));
}

// Ex's own apps can use the microphone only from the version that asks the
// phone or computer for it, and those versions say so in their user agent.
// Older Android apps have no Capacitor on this page, only a WebView's "; wv".
function appLacksMicrophone(): boolean {
  const ua = navigator.userAgent;
  const isApp = isNativePlatform() || /; wv\)|\bElectron\//.test(ua);
  return isApp && !/\bex-mic\b/.test(ua);
}

// Whether a voice note can be recorded here at all. (A page not served over
// HTTPS has no mediaDevices.)
export function canRecordVoice(): boolean {
  return !!navigator.mediaDevices?.getUserMedia && recordingFormat() !== undefined && !appLacksMicrophone();
}

export interface RecordedNote {
  file: File;
  voice: VoiceNote;
}

export interface VoiceRecording {
  // Loudness so far, 0 to 1, one every LEVEL_INTERVAL_MS.
  readonly levels: readonly number[];
  elapsedMs: () => number;
  // Nothing at all heard for a while: a muted or wrong microphone.
  isSilent: () => boolean;
  finish: () => Promise<RecordedNote>;
  cancel: () => void;
}

// startVoiceRecording asks for the microphone and starts recording. It rejects
// when there is none or it is refused. onEnded runs when the recording ends by
// itself: at the longest length, or when the microphone goes away.
export async function startVoiceRecording(onEnded: () => void): Promise<VoiceRecording> {
  const format = recordingFormat();
  if (!format) throw new Error('This browser cannot record audio.');
  const stream = await navigator.mediaDevices.getUserMedia({
    audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true },
  });
  const context = new AudioContext();
  let timer = 0;
  // The microphone (and the browser's recording mark) goes off with the note.
  const release = () => {
    window.clearInterval(timer);
    stream.getTracks().forEach((track) => track.stop());
    void context.close();
  };
  try {
    const analyser = context.createAnalyser();
    context.createMediaStreamSource(stream).connect(analyser);
    // Made after the permission prompt, so it may start suspended. Safari
    // rejects this when the recording is dropped before it has resumed.
    context.resume().catch(() => {});
    const recorder = new MediaRecorder(stream, { mimeType: format.mimeType, audioBitsPerSecond: 64_000 });
    const chunks: Blob[] = [];
    const levels: number[] = [];
    const samples = new Float32Array(analyser.fftSize);
    let ending = false;
    recorder.ondataavailable = (e) => chunks.push(e.data);
    const stopped = new Promise<void>((resolve) => {
      recorder.onstop = () => {
        resolve();
        if (!ending) onEnded();
      };
    });
    recorder.start();
    const startedAt = performance.now();
    let endedAt = 0;
    const elapsedMs = () => (endedAt || performance.now()) - startedAt;
    timer = window.setInterval(() => {
      analyser.getFloatTimeDomainData(samples);
      levels.push(loudness(samples));
      if (elapsedMs() >= MAX_VOICE_NOTE_MS) recorder.stop();
    }, LEVEL_INTERVAL_MS);
    return {
      levels,
      elapsedMs,
      isSilent: () => elapsedMs() > SILENT_AFTER_MS && levels.every((level) => level === 0),
      finish: async () => {
        ending = true;
        endedAt = performance.now();
        if (recorder.state !== 'inactive') recorder.stop();
        await stopped;
        release();
        const type = format.mimeType.split(';')[0];
        return {
          file: new File(chunks, `Voice note ${fileTime(new Date())}.${format.extension}`, { type }),
          voice: {
            durationMs: Math.max(1, Math.min(MAX_VOICE_NOTE_MS, Math.round(endedAt - startedAt))),
            waveform: waveformOf(levels),
          },
        };
      },
      cancel: () => {
        ending = true;
        release();
      },
    };
  } catch (err) {
    release();
    throw err;
  }
}

// How loud a stretch of samples is, 0 to 1: the ear hears in decibels, so
// quiet speech still shows. Below -55 dB is room noise.
export function loudness(samples: Float32Array): number {
  let sum = 0;
  for (const s of samples) sum += s * s;
  const db = 10 * Math.log10(sum / samples.length || Number.MIN_VALUE);
  return Math.max(0, Math.min(1, (db + 55) / 45));
}

// resampleLevels stretches or squeezes a waveform to `count` points, keeping
// the loudest of those a point stands for.
export function resampleLevels(levels: readonly number[], count: number): number[] {
  return Array.from({ length: count }, (_, i) => {
    const from = Math.floor((i * levels.length) / count);
    const to = Math.max(from + 1, Math.floor(((i + 1) * levels.length) / count));
    return Math.max(0, ...levels.slice(from, to));
  });
}

// The waveform kept with a note: WAVEFORM_POINTS whole numbers, 0 to 100, with
// its loudest point at the top so a quiet recording shows its shape too.
export function waveformOf(levels: readonly number[]): number[] {
  const points = resampleLevels(levels, WAVEFORM_POINTS);
  const top = Math.max(...points) || 1;
  // The power spreads out speech, which is all near the top in decibels.
  return points.map((p) => Math.round((p / top) ** 1.8 * 100));
}

function fileTime(d: Date): string {
  const two = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())} ${two(d.getHours())}.${two(d.getMinutes())}`;
}

// What to tell someone whose recording didn't start.
export function microphoneErrorMessage(err: unknown): string {
  const name = (err as { name?: string }).name;
  if (name === 'NotAllowedError' || name === 'SecurityError') {
    return 'ex can\'t use your microphone. Allow it in your browser or system settings, then try again.';
  }
  if (name === 'NotFoundError') return 'No microphone found.';
  return 'Couldn\'t start recording. Another app may be using your microphone.';
}
