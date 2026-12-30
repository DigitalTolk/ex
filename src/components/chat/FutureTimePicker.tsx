import { TriangleAlert } from 'lucide-react';
import { Calendar, CalendarDayButton } from '@/components/ui/calendar';
import { TimeWheel } from '@/components/ui/time-wheel';
import type { FutureTime } from '@/hooks/useFutureTime';
import { hourCycleOf } from '@/lib/clock-time';
import { dayKey } from '@/lib/format';

// A quick pick fills the calendar and time with a ready-made instant; the
// reader can still adjust before confirming.
export interface QuickPick {
  key: string;
  label: string;
  at: (now: Date) => Date;
}

// The reader's clock style, from a fixed date so no clock is read.
const HOUR_CYCLE = hourCycleOf(new Date(2024, 0, 1, 13).toLocaleTimeString(undefined, { hour: 'numeric' }));

// FutureTimePicker is the day and time of a reminder, a scheduled message or
// a meeting: a row of quick picks that fill both in one tap, a calendar, and
// wheels for the time (spin, tap or type them, like a phone's alarm).
export function FutureTimePicker({ time, quickPicks, onEnter }: { time: FutureTime; quickPicks: QuickPick[]; onEnter: () => void }) {
  return (
    <>
      <div className="flex flex-wrap gap-1.5" role="group" aria-label="Quick picks">
        {quickPicks.map((quick) => (
          <button
            key={quick.key}
            type="button"
            onClick={() => {
              const now = new Date();
              time.pick(quick.at(now), now);
            }}
            data-testid={`reminder-quick-${quick.key}`}
            className="rounded-full border border-border px-2.5 py-1 text-xs text-foreground transition-colors hover:bg-muted mobile:py-1.5 mobile:text-sm"
          >
            {quick.label}
          </button>
        ))}
      </div>
      <div className="flex flex-col gap-3 sm:flex-row sm:items-start">
        <Calendar
          mode="single"
          // A tap on the chosen day keeps it chosen. Unrequired, it cleared
          // the date: late in the evening the seed is already tomorrow,
          // and tapping tomorrow left "Pick a date." on Set.
          required
          selected={time.day}
          onSelect={(day) => time.setDay(dayKey(day))}
          month={time.month}
          onMonthChange={time.setMonth}
          // A phone stacks it over the time field, as wide as the field.
          className="rounded-md border border-border max-sm:w-full"
          components={{
            DayButton: (props) => <CalendarDayButton {...props} data-testid={`reminder-day-${dayKey(props.day.date)}`} />,
          }}
        />
        <div className="flex min-w-0 flex-1 flex-col items-center justify-center gap-3 self-stretch">
          <TimeWheel value={time.clock} onChange={time.setClock} onEnter={onEnter} hourCycle={HOUR_CYCLE} testIdPrefix="reminder" />
        </div>
      </div>
    </>
  );
}

// FutureTimePreview reads the chosen time back ("Sends Tomorrow at 9:00 AM ·
// in 21 h"), or warns that it has already gone.
export function FutureTimePreview({ time, verb }: { time: FutureTime; verb: string }) {
  if (!time.checked) return null;
  const { past, text } = time.checked;
  return (
    <p
      role={past ? 'alert' : undefined}
      data-past={past || undefined}
      className={`flex items-center gap-1.5 text-sm ${past ? 'text-destructive' : 'text-muted-foreground'}`}
      data-testid="reminder-preview"
    >
      {past && <TriangleAlert className="h-4 w-4 shrink-0" aria-hidden />}
      {past ? text : `${verb} ${text}`}
    </p>
  );
}
