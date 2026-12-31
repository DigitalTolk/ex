import { toneWav } from './audio-file';

// The WebKit Playwright runs on Linux has no MediaRecorder, which every real
// Safari has. This stands in for it there, so a phone has its microphone in
// the tests on every machine; a browser's own recorder is always used instead.
class StandInRecorder {
  static isTypeSupported(type: string): boolean {
    return type.startsWith('audio/mp4');
  }

  state: RecordingState = 'inactive';
  ondataavailable: ((e: { data: Blob }) => void) | null = null;
  onstop: (() => void) | null = null;
  private watch = 0;
  private readonly stream: MediaStream;

  constructor(stream: MediaStream) {
    this.stream = stream;
  }

  start() {
    this.state = 'recording';
    // Like the real one, it ends with its microphone.
    this.watch = window.setInterval(() => {
      if (this.stream.getTracks().every((t) => t.readyState === 'ended')) this.stop();
    }, 50);
  }

  stop() {
    if (this.state === 'inactive') return;
    this.state = 'inactive';
    window.clearInterval(this.watch);
    window.setTimeout(() => {
      this.ondataavailable?.({ data: toneWav(1) });
      this.onstop?.();
    });
  }
}

export function ensureMediaRecorder() {
  if (typeof MediaRecorder === 'undefined') {
    window.MediaRecorder = StandInRecorder as unknown as typeof MediaRecorder;
  }
}
