import { vi } from 'vitest';

// Sound for tests: files every browser plays, and a microphone that hears a
// steady tone.

// A mono 8 kHz WAV of a quiet tone.
export function toneWav(seconds: number, name = 'tone.wav'): File {
  const rate = 8000;
  const count = Math.round(rate * seconds);
  const view = new DataView(new ArrayBuffer(44 + count * 2));
  const text = (at: number, s: string) => [...s].forEach((c, i) => view.setUint8(at + i, c.charCodeAt(0)));
  text(0, 'RIFF');
  view.setUint32(4, 36 + count * 2, true);
  text(8, 'WAVEfmt ');
  view.setUint32(16, 16, true);
  view.setUint16(20, 1, true);
  view.setUint16(22, 1, true);
  view.setUint32(24, rate, true);
  view.setUint32(28, rate * 2, true);
  view.setUint16(32, 2, true);
  view.setUint16(34, 16, true);
  text(36, 'data');
  view.setUint32(40, count * 2, true);
  for (let i = 0; i < count; i++) view.setInt16(44 + i * 2, Math.sin(i / 3) * 2000, true);
  return new File([view], name, { type: 'audio/wav' });
}

// fakeMicrophone answers getUserMedia with a tone, so the browser's own
// recorder runs on it. Returns the spy; `stream` is the one last handed out.
export function fakeMicrophone() {
  const mic = { stream: undefined as MediaStream | undefined };
  const getUserMedia = vi.spyOn(navigator.mediaDevices, 'getUserMedia').mockImplementation(async () => {
    const context = new AudioContext();
    void context.resume();
    const tone = context.createOscillator();
    const out = context.createMediaStreamDestination();
    tone.connect(out);
    tone.start();
    mic.stream = out.stream;
    return out.stream;
  });
  return { getUserMedia, mic };
}
