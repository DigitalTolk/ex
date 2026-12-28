import type { SyntheticEvent } from 'react';
import { Clock, TriangleAlert, X } from 'lucide-react';
import { Link } from 'react-router-dom';
import { formatScheduleTime } from '@/lib/schedule-times';
import { closeScheduledStrip, useScheduledStripClosed } from '@/stores/scheduled-strip';
import type { ScheduledMessage } from '@/types';

// scheduledSummary is the strip's one line: how many wait and when the next
// goes out, or that some couldn't be sent. `messages` come soonest first.
function scheduledSummary(messages: ScheduledMessage[], now: Date): { text: string; failed: boolean } {
  const pending = messages.filter((m) => m.state === 'pending');
  const failed = messages.length - pending.length;
  if (failed > 0) {
    const rest = pending.length > 0 ? ` · ${pending.length} scheduled` : '';
    return { text: `${failed} couldn't be sent${rest}`, failed: true };
  }
  return { text: `${pending.length} scheduled · ${formatScheduleTime(new Date(pending[0].sendAt), now)}`, failed: false };
}

// Closing the strip keeps the keyboard up, like the toolbar's buttons.
const keepFocus = (event: SyntheticEvent) => event.preventDefault();

// ScheduledStrip tells a phone's composer what is scheduled from this chat: a
// capsule inside the top of the box, as far in from its edge as Send is at the
// bottom, with its icon over the toolbar's first button and its × over Send.
// Tapping it opens the Scheduled list; × closes it until something new is
// scheduled here (stores/scheduled-strip).
export function ScheduledStrip({ messages }: { messages: ScheduledMessage[] }) {
  const closed = useScheduledStripClosed(messages);
  if (closed) return null;
  const { text, failed } = scheduledSummary(messages, new Date());
  const Icon = failed ? TriangleAlert : Clock;
  return (
    <div
      className="mx-2 mt-2 flex h-7 items-center rounded-full bg-muted text-xs text-muted-foreground"
      data-testid="scheduled-strip"
      onPointerDown={keepFocus}
      onMouseDown={keepFocus}
    >
      <Link to="/drafts?tab=scheduled" className="flex h-full min-w-0 flex-1 items-center" data-testid="composer-scheduled-link">
        <span className="flex w-9 shrink-0 justify-center">
          <Icon className={`h-3.5 w-3.5 ${failed ? 'text-destructive' : ''}`} aria-hidden="true" />
        </span>
        <span className="min-w-0 flex-1 truncate text-center font-medium text-foreground">{text}</span>
      </Link>
      <button
        type="button"
        onClick={() => closeScheduledStrip(messages)}
        className="flex h-full w-9 shrink-0 items-center justify-center rounded-full"
        aria-label="Hide scheduled messages"
      >
        <X className="h-3.5 w-3.5" aria-hidden="true" />
      </button>
    </div>
  );
}
