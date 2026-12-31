import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  nextPlaybackRate,
  pauseAudio,
  resetAudioPlayerForTests,
  seekAudio,
  stopAudio,
  toggleAudio,
  useAudioPlayerStore,
} from './audio-player';

// One <audio> for the whole app, over a fake of it. Real playback runs in
// AudioPlayer.browser.test.tsx.

class FakeAudio {
  static made: FakeAudio[] = [];
  src = '';
  paused = true;
  readyState = 0;
  duration = NaN;
  currentTime = 0;
  playbackRate = 1;
  defaultPlaybackRate = 1;
  refuses = false;
  onplaying?: () => void;
  onpause?: () => void;
  ontimeupdate?: () => void;
  ondurationchange?: () => void;
  onloadedmetadata?: () => void;
  onended?: () => void;
  onerror?: () => void;
  constructor() {
    FakeAudio.made.push(this);
  }
  play() {
    if (this.refuses) return Promise.reject(new DOMException('', 'NotAllowedError'));
    this.paused = false;
    this.onplaying?.();
    return Promise.resolve();
  }
  pause() {
    if (this.paused) return;
    this.paused = true;
    this.onpause?.();
  }
  // The browser has read the file's head.
  loaded(duration: number) {
    this.readyState = 1;
    this.duration = duration;
    this.ondurationchange?.();
    this.onloadedmetadata?.();
  }
}

const state = () => useAudioPlayerStore.getState();
const audio = () => FakeAudio.made[0];

beforeEach(() => {
  FakeAudio.made = [];
  vi.stubGlobal('Audio', FakeAudio);
  resetAudioPlayerForTests();
});

describe('audio player', () => {
  it('plays, pauses and resumes one file', () => {
    toggleAudio('a', '/a');
    audio().loaded(10);
    expect(state()).toMatchObject({ id: 'a', playing: true, duration: 10 });
    audio().currentTime = 4;
    audio().ontimeupdate?.();
    toggleAudio('a', '/a');
    expect(state()).toMatchObject({ id: 'a', playing: false, time: 4 });
    toggleAudio('a', '/a');
    expect(state().playing).toBe(true);
    expect(audio().currentTime).toBe(4);
  });

  it('starting another stops the first, in the same player', () => {
    toggleAudio('a', '/a');
    toggleAudio('b', '/b');
    expect(FakeAudio.made).toHaveLength(1);
    expect(audio().src).toBe('/b');
    expect(state()).toMatchObject({ id: 'b', playing: true, time: 0, duration: 0 });
  });

  it('goes back to the start at the end', () => {
    toggleAudio('a', '/a');
    audio().loaded(3);
    audio().currentTime = 3;
    audio().onended?.();
    expect(state()).toMatchObject({ playing: false, time: 0 });
    expect(audio().currentTime).toBe(0);
  });

  it('seeks in the loaded file', () => {
    toggleAudio('a', '/a');
    audio().loaded(10);
    seekAudio('a', '/a', 6);
    expect(audio().currentTime).toBe(6);
    expect(state().time).toBe(6);
  });

  // Safari drops a position set before it knows the file's length.
  it('starts one not loaded yet from the place picked, once its length is known', () => {
    seekAudio('a', '/a', 6);
    audio().ontimeupdate?.();
    expect(state()).toMatchObject({ id: 'a', playing: true, time: 6 });
    seekAudio('a', '/a', 7);
    audio().loaded(10);
    expect(audio().currentTime).toBe(7);
  });

  it('leaves the length unknown for a recording that does not say', () => {
    toggleAudio('a', '/a');
    audio().loaded(Infinity);
    expect(state().duration).toBe(0);
  });

  it('shows it is not playing when the browser refuses', async () => {
    toggleAudio('a', '/a');
    toggleAudio('a', '/a');
    audio().refuses = true;
    toggleAudio('a', '/a');
    await vi.waitFor(() => expect(state().playing).toBe(false));
    expect(state().failed.size).toBe(0);
  });

  it('remembers what cannot be played, by address', () => {
    toggleAudio('a', '/a');
    audio().onerror?.();
    expect(state()).toMatchObject({ id: null, playing: false });
    expect([...state().failed]).toEqual(['/a']);
  });

  it('steps through the speeds, and keeps one for the next file', () => {
    nextPlaybackRate();
    expect(state().rate).toBe(1.5);
    toggleAudio('a', '/a');
    expect(audio().playbackRate).toBe(1.5);
    nextPlaybackRate();
    expect(audio().playbackRate).toBe(2);
    toggleAudio('b', '/b');
    expect(audio().defaultPlaybackRate).toBe(2);
    nextPlaybackRate();
    expect(state().rate).toBe(1);
  });

  it('stopAudio unloads only its own file; pauseAudio with nothing loaded does nothing', () => {
    pauseAudio();
    toggleAudio('a', '/a');
    stopAudio('b');
    expect(state().playing).toBe(true);
    stopAudio('a');
    expect(state()).toMatchObject({ id: null, playing: false });
    expect(audio().paused).toBe(true);
  });

  it('hears nothing more from a player the test reset dropped', async () => {
    toggleAudio('a', '/a.mp3');
    const dropped = audio();
    dropped.refuses = true;
    pauseAudio();
    toggleAudio('a', '/a.mp3');
    resetAudioPlayerForTests();
    toggleAudio('b', '/b.mp3');
    // Its file is gone by now, and so is its refusal to play.
    dropped.onerror?.();
    dropped.onpause?.();
    await Promise.resolve();
    expect(state()).toMatchObject({ id: 'b', playing: true });
    expect(state().failed.size).toBe(0);
  });
});
