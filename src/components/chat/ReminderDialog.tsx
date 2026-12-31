import { useState } from 'react';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { FutureTimePicker, FutureTimePreview, type QuickPick } from '@/components/chat/FutureTimePicker';
import { useFutureTime } from '@/hooks/useFutureTime';
import { useIsMobile } from '@/hooks/useIsMobile';
import { REMINDER_PRESETS, computeReminderTime } from '@/lib/reminder-times';
import { ReminderPeoplePicker } from '@/components/chat/ReminderPeoplePicker';
import { NOBODY_ELSE, type ReminderAudience } from '@/lib/reminder-audience';

interface ReminderDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  // initialValue is a `YYYY-MM-DDTHH:mm` seed (computed by the opener so the
  // impure clock read happens in an event handler, never during render).
  initialValue: string;
  // onConfirm schedules the reminder for the chosen time (and, with people,
  // who it's for, and with a note, its text). It resolves on success (the
  // dialog then closes) and rejects on failure (the dialog stays open and
  // surfaces the error) — so scheduling is never silent.
  onConfirm: (when: Date, audience: ReminderAudience, note: string) => Promise<void>;
  // people adds the Who line: the picker, offering that chat's people.
  people?: ReminderPeople;
  // note adds the optional note field, starting from this text.
  note?: string;
  // copy rewords the dialog for another "pick a future time" use (scheduling
  // a message); reminders use the default.
  copy?: DateTimeDialogCopy;
  // The row of quick picks above the fields; reminders use their presets.
  quickPicks?: QuickPick[];
}

export interface ReminderPeople {
  parentID: string;
  parentType: 'channel' | 'conversation';
  // Who it's for to begin with: a reminder being edited, or "everyone"
  // from the Remind all menu.
  initial?: ReminderAudience;
}

export interface DateTimeDialogCopy {
  title: string;
  inputLabel: string;
  confirm: string;
  confirming: string;
  failed: string;
  // "Sends" / "Reminds you": how the preview line starts.
  previewVerb: string;
}

const REMINDER_COPY: DateTimeDialogCopy = {
  title: 'Remind me',
  inputLabel: 'Reminder time',
  confirm: 'Set reminder',
  confirming: 'Setting…',
  failed: "Couldn't set the reminder — please try again.",
  previewVerb: 'Reminds you',
};

// A reminder for everyone in the chat says so.
const REMIND_ALL_COPY: DateTimeDialogCopy = { ...REMINDER_COPY, title: 'Remind all', previewVerb: 'Reminds everyone' };

// A note's cap, as the server counts it (service.maxReminderNote).
const MAX_NOTE = 500;

const REMINDER_QUICK_PICKS: QuickPick[] = REMINDER_PRESETS.map((preset) => ({
  key: preset.key,
  label: preset.label,
  at: (now) => computeReminderTime(preset.key, now),
}));

// ReminderDialog is the "Custom…" picker for reminders and scheduled sends:
// a calendar for the day, wheels for the time (spin, tap or type them, like a
// phone's alarm), a row of quick picks that fill both in one tap, a reminder's
// Who line (its list of people drops down over the dialog, so the dialog never
// grows), a note, and a preview line that reads the result back ("Sends Tomorrow at 9:00 AM ·
// in 21 h"). Validated to a strictly-future instant before the caller
// schedules it. Mount it fresh per open so the seed re-applies.
export function ReminderDialog({
  open,
  onOpenChange,
  initialValue,
  onConfirm,
  copy: copyProp,
  quickPicks = REMINDER_QUICK_PICKS,
  people,
  note: initialNote,
}: ReminderDialogProps) {
  const time = useFutureTime(initialValue);
  const [audience, setAudience] = useState<ReminderAudience>(() => people?.initial ?? NOBODY_ELSE);
  // The wording follows who it's for: a reminder's preview names everyone,
  // or how many others, whatever the title.
  const base = copyProp ?? (audience.everyone ? REMIND_ALL_COPY : REMINDER_COPY);
  const added = audience.userIDs.length;
  const previewVerb = !people
    ? base.previewVerb
    : audience.everyone
      ? REMIND_ALL_COPY.previewVerb
      : added
        ? `Reminds you and ${added === 1 ? '1 other' : `${added} others`}`
        : base.previewVerb;
  const copy = { ...base, previewVerb };
  const [note, setNote] = useState(initialNote ?? '');
  const [pending, setPending] = useState(false);
  const isMobile = useIsMobile();

  const confirm = async () => {
    const when = time.confirm();
    if (!when) return;
    setPending(true);
    try {
      await onConfirm(when, audience, note.trim());
      onOpenChange(false);
    } catch {
      time.setError(copy.failed);
    } finally {
      setPending(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {/* Mobile: the confirm moves to the top-right header so it is never
          under the keyboard or off the bottom of the screen. */}
      <DialogContent
        size="lg"
        data-testid="reminder-dialog"
        mobileCloseLabel="Cancel"
        mobileAction={
          isMobile
            ? { label: pending ? copy.confirming : copy.confirm, onClick: () => void confirm(), disabled: pending || !!time.checked?.past }
            : undefined
        }
      >
        <DialogHeader>
          <DialogTitle>{copy.title}</DialogTitle>
        </DialogHeader>
        <div className="space-y-3 px-1 py-2">
          {people && (
            <ReminderPeoplePicker parentID={people.parentID} parentType={people.parentType} value={audience} onChange={setAudience} />
          )}
          <FutureTimePicker time={time} quickPicks={quickPicks} onEnter={() => void confirm()} />
          {initialNote !== undefined && (
            <label className="block">
              <span className="mb-1 block text-xs font-medium text-muted-foreground">Note (optional)</span>
              <textarea
                aria-label="Reminder note"
                data-testid="reminder-note"
                placeholder="What it's about, e.g. bring the Q3 numbers"
                maxLength={MAX_NOTE}
                rows={2}
                className="w-full resize-none rounded-md border border-border bg-background px-3 py-2 text-sm mobile:text-base"
                value={note}
                onChange={(e) => setNote(e.target.value)}
              />
            </label>
          )}
          <FutureTimePreview time={time} verb={copy.previewVerb} />
          {time.error && (
            <p className="text-xs text-destructive" data-testid="reminder-error">
              {time.error}
            </p>
          )}
        </div>
        {!isMobile && (
          <DialogFooter>
            <Button variant="ghost" onClick={() => onOpenChange(false)} data-testid="reminder-cancel">
              Cancel
            </Button>
            <Button onClick={confirm} disabled={pending || !!time.checked?.past} data-testid="reminder-confirm">
              {pending ? copy.confirming : copy.confirm}
            </Button>
          </DialogFooter>
        )}
      </DialogContent>
    </Dialog>
  );
}
