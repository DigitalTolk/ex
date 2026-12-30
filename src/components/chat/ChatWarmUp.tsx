import { startTransition, useEffect, useState } from 'react';
import { MessageInput } from '@/components/chat/MessageInput';
import { MessageList } from '@/components/chat/MessageList';
import type { Message } from '@/types';

// How long the phone's list has been still before the chat screen is prepared.
export const WARM_UP_DELAY_MS = 1500;
// Each part is out of the DOM again once drawn.
const STEP_MS = 200;

const SAMPLE: Message = {
  id: 'warm-up',
  parentID: '',
  authorID: '',
  body: 'A **sample** with `code`, a [link](/) and :wave:\n\n- one\n- two',
  createdAt: '2024-01-01T09:00:00Z',
} as Message;

const SAMPLE_PAGES = [{ items: [SAMPLE] }];
const NO_USERS = {};
/* v8 ignore next -- never called: the sample is inert and has no older page, so nothing sends or loads */
/* istanbul ignore next -- never called: the sample is inert and has no older page, so nothing sends or loads */
const ignore = () => undefined;

// ChatWarmUp draws a message and the message box once, out of sight, while a
// phone sits on its list. The browser compiles code the first time it runs,
// so the first chat of a session took two to three times as long to appear as
// the same chat later, and slid in empty. Nothing here belongs to a chat: no
// ids, no draft, nothing to read or to send.
export function ChatWarmUp() {
  const [step, setStep] = useState<'waiting' | 'message' | 'box' | 'done'>('waiting');
  useEffect(() => {
    if (step === 'done') return;
    const next = { waiting: 'message', message: 'box', box: 'done' } as const;
    const timer = setTimeout(
      // In slices, so a finger scrolling the list never waits for it.
      () => startTransition(() => setStep(next[step])),
      step === 'waiting' ? WARM_UP_DELAY_MS : STEP_MS,
    );
    return () => clearTimeout(timer);
  }, [step]);
  if (step === 'waiting' || step === 'done') return null;
  return (
    <div className="pointer-events-none invisible fixed inset-0 flex flex-col overflow-hidden" aria-hidden="true" inert data-testid="chat-warm-up">
      {step === 'message' ? (
        <MessageList
          pages={SAMPLE_PAGES}
          hasNextPage={false}
          isFetchingNextPage={false}
          isLoading={false}
          fetchNextPage={ignore}
          userMap={NO_USERS}
          readOnly
        />
      ) : (
        <MessageInput onSend={ignore} />
      )}
    </div>
  );
}
