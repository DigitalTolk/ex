import { vi } from 'vitest';

// Sound for tests: files every browser plays, and a microphone that hears a
// steady tone.
export { toneWav } from './audio-file';

// fakeMicrophone answers getUserMedia with a tone, so the browser's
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
