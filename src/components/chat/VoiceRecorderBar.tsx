import { useEffect, useState, type SyntheticEvent } from 'react';
import { Loader2, RotateCcw, Send, Square, Trash2 } from 'lucide-react';
import { formatClock } from '@/lib/format';
import type { VoiceRecording } from '@/lib/voice-recorder';
import type { VoiceIntent, VoicePhase } from './useVoiceNote';

interface VoiceRecorderBarProps {
  phase: VoicePhase;
  recording: VoiceRecording | null;
  intent: VoiceIntent;
  onDiscard: () => void;
  onDeliver: (intent: VoiceIntent) => void;
}

const BUTTON =
  'flex h-7 w-7 shrink-0 items-center justify-center rounded-md text-muted-foreground outline-none hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50 mobile:h-9 mobile:w-9 mobile:rounded-full';
const SEND =
  'flex h-7 w-7 shrink-0 items-center justify-center rounded-md bg-foreground text-background outline-none hover:bg-foreground/85 focus-visible:ring-2 focus-visible:ring-ring/50 dark:bg-brand dark:text-brand-foreground dark:hover:bg-brand-hover mobile:h-9 mobile:w-9 mobile:rounded-full';

// A press leaves a phone's keyboard up: closing it would move the bar from
// under the finger, and the tap would be lost.
function keepFocus(event: SyntheticEvent) {
  event.preventDefault();
}

// VoiceRecorderBar takes the toolbar's place (a phone's whole row) while a
// voice note records, at the same height, so nothing around it moves.
export function VoiceRecorderBar({ phase, recording, intent, onDiscard, onDeliver }: VoiceRecorderBarProps) {
  const failed = phase === 'failed';
  return (
    <div
      className="flex min-w-0 flex-1 items-center gap-2 px-2 py-1 mobile:px-1 mobile:py-0.5"
      role="group"
      aria-label="Voice note"
      data-testid="voice-recorder"
      onMouseDown={keepFocus}
      onPointerDown={keepFocus}
    >
      {phase === 'uploading' ? (
        <p className="flex h-7 flex-1 items-center gap-2 px-1 text-sm text-muted-foreground mobile:h-9" role="status">
          <Loader2 className="h-4 w-4 animate-spin" aria-hidden />
          {intent === 'send' ? 'Sending voice note…' : 'Adding voice note…'}
        </p>
      ) : (
        <>
          <button type="button" className={BUTTON} onClick={onDiscard} aria-label="Discard voice note">
            <Trash2 className="h-4 w-4" />
          </button>
          {failed ? (
            <p className="min-w-0 flex-1 truncate text-sm text-destructive" role="alert">
              Couldn&apos;t upload your voice note.
            </p>
          ) : (
            <LiveLevels recording={recording} />
          )}
          {!failed && (
            <button
              type="button"
              className={BUTTON}
              onClick={() => onDeliver('attach')}
              disabled={!recording}
              aria-label="Stop and add to message"
              title="Stop and add to message"
            >
              <Square className="h-3.5 w-3.5 fill-current" />
            </button>
          )}
          <button
            type="button"
            className={SEND}
            onClick={() => onDeliver(failed ? intent : 'send')}
            disabled={!failed && !recording}
            aria-label={failed ? 'Try again' : 'Send voice note'}
          >
            {failed ? <RotateCcw className="h-4 w-4" /> : <Send className="h-4 w-4" />}
          </button>
        </>
      )}
    </div>
  );
}

// More than the widest composer shows: the row clips the oldest.
const SHOWN_LEVELS = 200;

// The time so far and the sound coming in, newest at the right. Redraws itself
// ten times a second, so the composer around it doesn't.
function LiveLevels({ recording }: { recording: VoiceRecording | null }) {
  const [, setTick] = useState(0);
  useEffect(() => {
    if (!recording) return;
    const timer = window.setInterval(() => setTick((n) => n + 1), 100);
    return () => window.clearInterval(timer);
  }, [recording]);
  const levels = recording?.levels ?? [];
  const from = Math.max(0, levels.length - SHOWN_LEVELS);
  return (
    <>
      <span className="h-2 w-2 shrink-0 rounded-full bg-destructive motion-safe:animate-pulse" aria-hidden />
      <span className="sr-only" role="status">{recording ? 'Recording' : 'Starting the microphone'}</span>
      <span className="shrink-0 text-sm tabular-nums" role="timer" data-testid="voice-time">
        {/* The recording is the clock: it moves with every tick. */}
        {formatClock((recording?.elapsedMs() ?? 0) / 1000)}
      </span>
      {recording?.isSilent() ? (
        <p className="min-w-0 flex-1 truncate text-sm text-muted-foreground" role="status">
          No sound from your microphone
        </p>
      ) : (
        <div className="flex h-6 min-w-0 flex-1 items-center justify-end gap-0.5 overflow-hidden" aria-hidden data-testid="voice-levels">
          {levels.slice(from).map((level, i) => (
            <span
              key={from + i}
              className="w-0.5 shrink-0 rounded-full bg-muted-foreground"
              style={{ height: `${Math.max(10, level * 100)}%` }}
            />
          ))}
        </div>
      )}
    </>
  );
}
