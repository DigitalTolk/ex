import { lazy, Suspense, type ComponentProps } from 'react';
import type { MeetingDialog } from './MeetingDialog';

// The meeting form, with its date picker, loads the first time it opens
// instead of shipping with the composer (see LazyReminderDialog).
const MeetingDialogChunk = lazy(() => import('./MeetingDialog').then((m) => ({ default: m.MeetingDialog })));

export function LazyMeetingDialog(props: ComponentProps<typeof MeetingDialog>) {
  return (
    <Suspense fallback={null}>
      <MeetingDialogChunk {...props} />
    </Suspense>
  );
}
