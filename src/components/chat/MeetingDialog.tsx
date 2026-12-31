import { useState, type ReactNode } from 'react';
import { FutureTimePicker, FutureTimePreview, type QuickPick } from '@/components/chat/FutureTimePicker';
import { ReminderPeoplePicker } from '@/components/chat/ReminderPeoplePicker';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { useRunCommand } from '@/hooks/useCommands';
import { useConversation } from '@/hooks/useConversations';
import { useFutureTime } from '@/hooks/useFutureTime';
import { useAutoFocusTextInput } from '@/hooks/useHardwareKeyboard';
import { useIsMobile } from '@/hooks/useIsMobile';
import { commandDenialMessage } from '@/lib/command-error';
import { EVERYONE } from '@/lib/reminder-audience';
import { computeReminderTime, toLocalInputValue } from '@/lib/reminder-times';
import { nextHalfHour, SCHEDULE_PRESETS, scheduleTimeFor } from '@/lib/schedule-times';
import { showToast } from '@/lib/toast';
import { cn } from '@/lib/utils';
import type { CommandForm } from './useSlashCommands';

// As the server caps it (service.maxMeetingTitle).
const MAX_TITLE = 100;

const QUICK_PICKS: QuickPick[] = [
  { key: 'in1h', label: 'In 1 hour', at: (now) => computeReminderTime('in1h', now) },
  ...SCHEDULE_PRESETS.map((preset) => ({ key: preset.key, label: preset.label, at: (now: Date) => scheduleTimeFor(preset.key, now) })),
];

// When to remind everyone, in minutes before the start (the server's
// meetingRemindBefore).
const REMIND_BEFORE = [
  { minutes: 0, label: 'When it starts' },
  { minutes: 2, label: '2 min before' },
  { minutes: 5, label: '5 min before' },
  { minutes: 15, label: '15 min before' },
  { minutes: 60, label: '1 hour before' },
];

function Chip({ on, disabled, onClick, children }: { on: boolean; disabled?: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      aria-pressed={on}
      disabled={disabled}
      onClick={onClick}
      className={cn(
        'rounded-full border px-2.5 py-1 text-xs transition-colors disabled:opacity-50 mobile:py-1.5 mobile:text-sm',
        on ? 'border-primary bg-primary text-primary-foreground' : 'border-border enabled:hover:bg-muted',
      )}
    >
      {children}
    </button>
  );
}

function Field({ label, htmlFor, children }: { label: string; htmlFor?: string; children: ReactNode }) {
  const Label = htmlFor ? 'label' : 'div';
  return (
    <div>
      <Label htmlFor={htmlFor} className="mb-1 block text-xs font-medium text-muted-foreground">
        {label}
      </Label>
      {children}
    </div>
  );
}

// MeetingDialog is /mstmeetings' form: start a Teams meeting now, or schedule
// one, with reminders. It is for the whole chat, everyone but a few, or only
// the people picked from it.
export function MeetingDialog({ command, target, openedAt, onClose }: CommandForm & { onClose: () => void }) {
  const [title, setTitle] = useState('');
  const [later, setLater] = useState(false);
  const [audience, setAudience] = useState(EVERYONE);
  const [remind, setRemind] = useState([0, 15]);
  const time = useFutureTime(toLocalInputValue(nextHalfHour(openedAt)), openedAt);
  const { data: conversation } = useConversation(target.parentType === 'conversation' ? target.parentID : undefined);
  // With one other person there is nobody to pick.
  const oneToOne = !!conversation?.participantIDs && conversation.participantIDs.length <= 2;
  const { mutateAsync: run, isPending } = useRunCommand();
  const isMobile = useIsMobile();
  const autoFocus = useAutoFocusTextInput();

  const tooLate = (minutes: number) => !!time.checked && time.checked.minutesAway <= minutes;
  const reminders = remind.filter((minutes) => !tooLate(minutes));
  const toggle = (minutes: number) =>
    setRemind((prev) => (prev.includes(minutes) ? prev.filter((m) => m !== minutes) : [...prev, minutes]));

  const confirm = async () => {
    const when = later ? time.confirm() : null;
    if (isPending || (later && !when)) return;
    if (!audience.everyone && audience.userIDs.length === 0) {
      time.setError('Pick who to invite.');
      return;
    }
    time.setError('');
    try {
      const { notice } = await run({
        command,
        ...target,
        title: title.trim(),
        ...(audience.everyone ? { excludedUserIDs: audience.excludedUserIDs } : { userIDs: audience.userIDs }),
        ...(when && { startAt: when.toISOString(), remindBefore: reminders }),
      });
      if (notice) showToast(notice, 'error');
      onClose();
    } catch (err) {
      time.setError(commandDenialMessage(err) ?? "Couldn't set up the meeting. Please try again.");
    }
  };
  const label = later ? (isPending ? 'Scheduling…' : 'Schedule') : isPending ? 'Starting…' : 'Start meeting';
  const blocked = isPending || (later && !!time.checked?.past);

  return (
    <Dialog open onOpenChange={onClose}>
      {/* A phone confirms from the top bar, clear of the keyboard. */}
      <DialogContent
        size="lg"
        data-testid="meeting-dialog"
        mobileCloseLabel="Cancel"
        mobileAction={isMobile ? { label, onClick: () => void confirm(), disabled: blocked } : undefined}
      >
        <DialogHeader>
          <DialogTitle>Teams meeting</DialogTitle>
        </DialogHeader>
        <div className="space-y-4 px-1 py-2">
          <div className="grid grid-cols-2 gap-1 rounded-lg bg-muted p-1" role="radiogroup" aria-label="When">
            {[false, true].map((value) => (
              <button
                key={String(value)}
                type="button"
                role="radio"
                aria-checked={later === value}
                onClick={() => setLater(value)}
                className={cn(
                  'h-8 rounded-md text-sm font-medium transition-colors mobile:h-10',
                  later === value ? 'bg-background text-foreground shadow-sm' : 'text-muted-foreground hover:text-foreground',
                )}
              >
                {value ? 'Schedule' : 'Start now'}
              </button>
            ))}
          </div>
          <Field label="Title (optional)" htmlFor="meeting-title">
            <Input
              id="meeting-title"
              value={title}
              maxLength={MAX_TITLE}
              // Enter in it starts the meeting.
              autoFocus={autoFocus}
              placeholder="What it's about"
              autoComplete="off"
              onChange={(e) => setTitle(e.target.value)}
              onKeyDown={(e) => {
                // Not the Enter that picks a word in an input method.
                if (e.key === 'Enter' && !e.nativeEvent.isComposing) void confirm();
              }}
            />
          </Field>
          {!oneToOne && (
            <Field label="Who to invite">
              <ReminderPeoplePicker
                {...target}
                purpose="invite"
                value={audience}
                onChange={(next) => {
                  setAudience(next);
                  time.setError('');
                }}
              />
            </Field>
          )}
          {later && (
            <>
              <FutureTimePicker time={time} quickPicks={QUICK_PICKS} onEnter={() => void confirm()} />
              <FutureTimePreview time={time} verb="Starts" />
              <Field label="Remind everyone invited">
                <div className="flex flex-wrap gap-1.5" role="group" aria-label="Remind everyone invited">
                  <Chip on={reminders.length === 0} onClick={() => setRemind([])}>
                    Off
                  </Chip>
                  {REMIND_BEFORE.map(({ minutes, label: text }) => (
                    <Chip key={minutes} on={reminders.includes(minutes)} disabled={tooLate(minutes)} onClick={() => toggle(minutes)}>
                      {text}
                    </Chip>
                  ))}
                </div>
              </Field>
            </>
          )}
          {time.error && (
            <p className="text-sm text-destructive" role="alert" data-testid="meeting-error">
              {time.error}
            </p>
          )}
        </div>
        {!isMobile && (
          <DialogFooter>
            <Button variant="ghost" onClick={onClose}>
              Cancel
            </Button>
            <Button onClick={() => void confirm()} disabled={blocked}>
              {label}
            </Button>
          </DialogFooter>
        )}
      </DialogContent>
    </Dialog>
  );
}
