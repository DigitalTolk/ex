import { create } from 'zustand';

// The app's one audio player: voice notes and audio files all play through a
// single <audio>, so starting one stops the other, and one keeps playing when
// its message scrolls out of the list (a row unmounts there).

export const PLAYBACK_RATES = [1, 1.5, 2];

interface AudioPlayerState {
  // The attachment loaded in the player, if any.
  id: string | null;
  playing: boolean;
  // Seconds. The length is 0 until the browser knows it.
  time: number;
  duration: number;
  rate: number;
  // Addresses this browser couldn't play: those show as plain files.
  failed: ReadonlySet<string>;
}

const IDLE = { id: null, playing: false, time: 0, duration: 0 };

export const useAudioPlayerStore = create<AudioPlayerState>()(() => ({ ...IDLE, rate: 1, failed: new Set<string>() }));

// useCanPlayAudio is false once this browser has failed to play the file: it
// shows as an ordinary file then, to download.
export function useCanPlayAudio(url: string | undefined): boolean {
  return useAudioPlayerStore((s) => !!url && !s.failed.has(url));
}

const { getState, setState } = useAudioPlayerStore;

let element: HTMLAudioElement | null = null;
let url = '';
// Where to start once the file's length is known: Safari drops a position set
// before that.
let startAt = 0;

function player(): HTMLAudioElement {
  if (element) return element;
  const audio = new Audio();
  audio.onplaying = () => setState({ playing: true });
  audio.onpause = () => setState({ playing: false });
  audio.ontimeupdate = () => {
    if (!startAt) setState({ time: audio.currentTime });
  };
  audio.ondurationchange = () => setState({ duration: Number.isFinite(audio.duration) ? audio.duration : 0 });
  audio.onloadedmetadata = () => {
    if (startAt) audio.currentTime = startAt;
    startAt = 0;
  };
  audio.onended = () => {
    audio.currentTime = 0;
    setState({ playing: false, time: 0 });
  };
  audio.onerror = () => {
    setState((s) => ({ ...IDLE, failed: new Set(s.failed).add(url) }));
  };
  element = audio;
  return audio;
}

function play(audio: HTMLAudioElement): void {
  audio.playbackRate = getState().rate;
  // Shown at once; the browser says "playing" only when the sound starts.
  setState({ playing: true });
  // Refused by the browser, or stopped before it began. A file that can't be
  // played reports through onerror.
  audio.play().catch(() => {
    if (audio === element) setState({ playing: !audio.paused });
  });
}

function load(id: string, source: string, at: number): HTMLAudioElement {
  const audio = player();
  audio.pause();
  url = source;
  startAt = at;
  audio.src = source;
  // The rate a new file starts at; it resets on load.
  audio.defaultPlaybackRate = getState().rate;
  setState({ id, time: at, duration: 0, playing: false });
  return audio;
}

export function toggleAudio(id: string, source: string): void {
  if (getState().id !== id) {
    play(load(id, source, 0));
    return;
  }
  const audio = player();
  if (getState().playing) audio.pause();
  else play(audio);
}

// seekAudio moves to a time, in seconds; in one that isn't loaded yet, it
// starts it from there.
export function seekAudio(id: string, source: string, time: number): void {
  if (getState().id !== id) {
    play(load(id, source, time));
    return;
  }
  const audio = player();
  if (audio.readyState === 0) startAt = time;
  else audio.currentTime = time;
  setState({ time });
}

export function pauseAudio(): void {
  element?.pause();
}

// stopAudio pauses and unloads one attachment, if it is the one loaded: its
// file is going away.
export function stopAudio(id: string): void {
  if (getState().id !== id) return;
  pauseAudio();
  setState(IDLE);
}

// For the test setup: the player is module state, and would play on. Its last
// events come later, and would count against the next test's file.
export function resetAudioPlayerForTests(): void {
  pauseAudio();
  if (element) {
    element.onplaying = element.onpause = element.ontimeupdate = element.ondurationchange = null;
    element.onloadedmetadata = element.onended = element.onerror = null;
  }
  element = null;
  url = '';
  startAt = 0;
}

export function nextPlaybackRate(): void {
  const rate = PLAYBACK_RATES[(PLAYBACK_RATES.indexOf(getState().rate) + 1) % PLAYBACK_RATES.length];
  setState({ rate });
  if (element) element.playbackRate = rate;
}
