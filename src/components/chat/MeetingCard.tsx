import { buttonVariants } from '@/components/ui/button';
import { CopyButton } from '@/components/ui/copy-button';
import { PLAIN_CARD } from '@/lib/card-tint';
import { useUsersBatch } from '@/hooks/useUsersBatch';
import { listNames } from '@/lib/list-names';
import { externalHref } from '@/lib/url-safety';
import { cn } from '@/lib/utils';
import type { Meeting } from '@/types';

const NO_IDS: string[] = [];
const dayFormat = new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric' });

// MeetingCard is a Teams meeting started from the chat (/mstmeetings): the
// day and time it starts, who was invited (by name when people were picked),
// and the way in. A fixed height, so the message list measures it right the
// first time. Join has a least width, as so short a word made it look small,
// and tighter sides on phones; the smallest phones also drop the copy button,
// to keep the words whole.
// time is the start's clock time, as messages write it.
export function MeetingCard({ meeting, startsAt, time }: { meeting: Meeting; startsAt: string; time: string }) {
  const starts = new Date(startsAt);
  const title = meeting.title || 'Teams meeting';
  const day = Number.isNaN(starts.getTime()) ? [] : dayFormat.formatToParts(starts);
  const part = (type: 'month' | 'day') => day.find((p) => p.type === type)?.value;
  const picked = meeting.invitedIDs ?? NO_IDS;
  const { map: people } = useUsersBatch(picked);
  const names = picked.flatMap((id) => people.get(id)?.displayName ?? []);
  // By count until every name is known.
  const guests = names.length > 0 && names.length === picked.length ? listNames(names) : meeting.invited;
  const detail = [time, guests ? `${guests} invited` : ''].filter(Boolean).join(' · ');
  return (
    <div
      className={`@container mt-1.5 flex h-16 max-w-md items-center gap-3 rounded-lg p-2 mobile:gap-2.5 ${PLAIN_CARD}`}
      role="group"
      aria-label={title}
      data-testid="meeting-card"
    >
      <span
        className="flex h-11 w-11 shrink-0 flex-col overflow-hidden rounded-md border border-meeting/30 bg-meeting/10 text-center"
        data-testid="meeting-card-day"
      >
        <span className="bg-meeting text-xs font-semibold leading-4 text-file-foreground uppercase">{part('month')}</span>
        <span className="flex flex-1 items-center justify-center text-lg font-bold leading-none">{part('day')}</span>
      </span>
      <span className="min-w-0 flex-1">
        <span className="block truncate text-base font-semibold leading-5 mobile:text-sm" title={title}>{title}</span>
        <span className="block truncate text-xs text-muted-foreground" title={names.length > 2 ? names.join(', ') : undefined}>{detail}</span>
      </span>
      <span className="flex shrink-0 items-center gap-2 mobile:gap-0.5">
        <CopyButton value={meeting.joinURL} label="Copy meeting link" size="icon" className="text-muted-foreground mobile:h-10 mobile:w-9 @max-[15rem]:hidden" />
        <a
          href={externalHref(meeting.joinURL)}
          target="_blank"
          rel="noopener noreferrer"
          aria-label="Join the Teams meeting"
          className={cn(
            buttonVariants(),
            'min-w-16 bg-meeting text-file-foreground mobile:min-w-0 mobile:px-3 mobile:text-sm [a]:hover:bg-meeting/85',
            // A phone's is drawn 36px and taps like 44.
            'relative mobile:h-9 mobile:after:absolute mobile:after:-inset-y-1 mobile:after:inset-x-0',
            'dark:bg-meeting dark:text-file-foreground dark:[a]:hover:bg-meeting/85',
          )}
          data-testid="meeting-card-join"
        >
          Join
        </a>
      </span>
    </div>
  );
}
