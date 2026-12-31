import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import { Pause, Play } from 'lucide-react';
import { formatBytes, formatClock } from '@/lib/format';
import { resampleLevels } from '@/lib/voice-recorder';
import { nextPlaybackRate, seekAudio, toggleAudio, useAudioPlayerStore } from '@/stores/audio-player';
import type { VoiceNote } from '@/types';

interface AudioPlayerProps {
  id: string;
  url: string;
  filename: string;
  size: number;
  // A voice note shows its waveform; any other audio, its name.
  voice?: VoiceNote;
}

// AudioPlayer is the inside of an audio row: play, where it is, and its speed.
// The caller draws the box (a message, a draft's chip, the file viewer). Every
// player of one attachment shows the same playback (stores/audio-player).
export function AudioPlayer({ id, url, filename, size, voice }: AudioPlayerProps) {
  const loaded = useAudioPlayerStore((s) => s.id === id);
  const playing = useAudioPlayerStore((s) => s.id === id && s.playing);
  const time = useAudioPlayerStore((s) => (s.id === id ? s.time : 0));
  const known = useAudioPlayerStore((s) => (s.id === id ? s.duration : 0));
  const rate = useAudioPlayerStore((s) => s.rate);
  const duration = known || (voice ? voice.durationMs / 1000 : 0);
  const position = duration > 0 ? Math.min(1, time / duration) : 0;
  const name = voice ? 'voice note' : filename;

  const slider = (
    <input
      type="range"
      min={0}
      max={duration}
      // Fine enough to land on a word, coarse enough for the arrow keys.
      step={Math.max(0.25, duration / 200)}
      value={Math.min(time, duration)}
      disabled={duration === 0}
      onChange={(e) => seekAudio(id, url, Number(e.target.value))}
      aria-label={`Position in ${name}`}
      aria-valuetext={`${formatClock(time)} of ${formatClock(duration)}`}
      className="peer absolute inset-0 z-10 m-0 h-full w-full cursor-pointer touch-pan-y opacity-0 disabled:cursor-default"
      data-testid="audio-position"
    />
  );

  return (
    <div className="flex h-full min-w-0 flex-1 items-center gap-2" data-testid="audio-player">
      <button
        type="button"
        onClick={() => toggleAudio(id, url)}
        aria-label={`${playing ? 'Pause' : 'Play'} ${name}`}
        data-testid="audio-play"
        className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-muted text-foreground outline-none hover:bg-border focus-visible:ring-2 focus-visible:ring-ring/50"
      >
        {playing ? <Pause className="h-4 w-4 fill-current" /> : <Play className="h-4 w-4 translate-x-px fill-current" />}
      </button>
      {voice ? (
        <div className="relative h-8 min-w-0 flex-1">
          {slider}
          <Waveform waveform={voice.waveform} position={position} />
        </div>
      ) : (
        <div className="min-w-0 flex-1">
          <p className="truncate text-xs font-medium" title={filename}>{filename}</p>
          {loaded && duration > 0 ? (
            <div className="relative flex h-4 items-center">
              {slider}
              <div className="h-1 w-full overflow-hidden rounded-full bg-muted-foreground/30 peer-focus-visible:ring-2 peer-focus-visible:ring-ring/50">
                <div className="h-full bg-foreground" style={{ width: `${position * 100}%` }} />
              </div>
            </div>
          ) : (
            <p className="text-xs text-muted-foreground">{formatBytes(size)}</p>
          )}
        </div>
      )}
      {(voice || loaded) && (
        // Time played while it plays or waits part way, else its length.
        <span className="shrink-0 text-xs tabular-nums text-muted-foreground" data-testid="audio-time">
          {formatClock(time > 0 ? time : duration)}
        </span>
      )}
      {(voice || loaded) && (
        <button
          type="button"
          onClick={nextPlaybackRate}
          aria-label={`Playback speed ${rate}x`}
          data-testid="audio-rate"
          className="flex h-7 w-8 shrink-0 items-center justify-center rounded text-xs font-medium tabular-nums text-muted-foreground outline-none hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50"
        >
          {rate}x
        </button>
      )}
    </div>
  );
}

// A 2px bar and a 2px gap, whatever the width: as many as fit, so the bars are
// all alike (stretched to the box, they came out uneven).
const BAR_PITCH = 4;

function Waveform({ waveform, position }: { waveform: readonly number[]; position: number }) {
  const ref = useRef<HTMLDivElement>(null);
  const [count, setCount] = useState(0);
  useLayoutEffect(() => {
    const node = ref.current!;
    const fit = () => setCount(Math.floor((node.clientWidth + BAR_PITCH / 2) / BAR_PITCH));
    fit();
    const observer = new ResizeObserver(fit);
    observer.observe(node);
    return () => observer.disconnect();
  }, []);
  const bars = useMemo(() => resampleLevels(waveform, count), [waveform, count]);
  return (
    <div
      ref={ref}
      className="flex h-full items-center gap-0.5 overflow-hidden rounded peer-focus-visible:ring-2 peer-focus-visible:ring-ring/50"
      aria-hidden
      data-testid="audio-waveform"
    >
      {bars.map((level, i) => (
        <span
          key={i}
          // Silence is a dot: as tall as it is wide.
          className={`min-h-0.5 w-0.5 shrink-0 rounded-full transition-colors ${i < position * count ? 'bg-foreground' : 'bg-muted-foreground/50'}`}
          style={{ height: `${level * 0.75}%` }}
        />
      ))}
    </div>
  );
}
