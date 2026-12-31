import { useState } from 'react';
import { combineDateAndClock, describeDelay, formatClockTime, parseClockTime, splitDateTimeSeed, type ClockTime } from '@/lib/clock-time';
import { inputValueForDate } from '@/lib/datetime-input';
import { formatScheduleTime } from '@/lib/schedule-times';
import { localTimeZone } from '@/lib/user-time';

// The calendar's day for a `YYYY-MM-DD` field (local midnight), if any.
const dateOf = (date: string): Date | undefined => combineDateAndClock(date, { hour: 0, minute: 0 }) ?? undefined;

interface Checked {
  // The time chosen, read back: "Tomorrow at 9:00 AM · in 21 h".
  text: string;
  past: boolean;
  minutesAway: number;
}

function check(when: Date | null, now: Date): Checked | null {
  if (!when) return null;
  const away = when.getTime() - now.getTime();
  const at = formatScheduleTime(when, now);
  return {
    text: away <= 0 ? `${at} has already passed` : `${at} · ${describeDelay(away)}`,
    past: away <= 0,
    minutesAway: away / 60_000,
  };
}

// useFutureTime is a "pick a time that hasn't come yet" field: the day and
// clock chosen, and how they compare to now. Rendering never reads the clock:
// the comparison is worked out as something is picked (and from the start,
// given the moment the field opened). seed is a `YYYY-MM-DDTHH:mm` value.
export function useFutureTime(seed: string, openedAt?: Date) {
  const [fields, setFields] = useState(() => splitDateTimeSeed(seed));
  // The month the calendar shows; follows a quick pick, otherwise the reader's.
  const [month, setMonth] = useState(() => dateOf(fields.date));
  const [error, setError] = useState('');
  const chosen = (next = fields): Date | null => {
    const time = parseClockTime(next.time);
    return time ? combineDateAndClock(next.date, time) : null;
  };
  const [checked, setChecked] = useState(() => (openedAt ? check(chosen(), openedAt) : null));
  const update = (next: Partial<typeof fields>) => {
    const all = { ...fields, ...next };
    setFields(all);
    setError('');
    setChecked(check(chosen(all), new Date()));
  };
  return {
    clock: parseClockTime(fields.time),
    day: dateOf(fields.date),
    month,
    setMonth,
    checked,
    error,
    setError,
    setDay: (date: string) => update({ date }),
    setClock: (time: ClockTime) => update({ time: formatClockTime(time) }),
    // A ready-made instant fills both; the reader can still adjust it.
    pick: (at: Date, now: Date) => {
      setFields(splitDateTimeSeed(inputValueForDate(at, localTimeZone())));
      setMonth(at);
      setError('');
      setChecked(check(at, now));
    },
    // The time chosen, if it is still to come; otherwise null, and the error
    // says why.
    confirm: (): Date | null => {
      const when = chosen();
      if (when && when.getTime() > Date.now()) {
        setError('');
        return when;
      }
      setError(when ? 'Pick a time in the future.' : parseClockTime(fields.time) ? 'Pick a date.' : 'Pick a time.');
      return null;
    },
  };
}

export type FutureTime = ReturnType<typeof useFutureTime>;
