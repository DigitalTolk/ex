import type { ReactNode } from 'react';
import { cardClass } from '@/lib/card-tint';

// The shared chrome for the cards that float above the composer: the approval
// gate and the watcher catch-up ask. Both hand-wrote the same stack and card
// classes, so a tweak to one silently drifted from the other.

export type NoticeAccent = 'approval' | 'catchup';

// Each card is a chat card (lib/card-tint): the approval gate waits on you, so
// it wears the warning outline; the catch-up ask is the plain card.
const CARD: Record<NoticeAccent, string> = {
  approval: cardClass('yellow'),
  catchup: cardClass(),
};

// noticeStackClass lays out a column of notice cards above the composer.
export const noticeStackClass = 'pointer-events-auto mb-1 ml-1 flex w-fit max-w-xl flex-col gap-2';

// NoticeCard is one card: the chat card's outline over an opaque background,
// raised above the composer, with a header strip.
export function NoticeCard({
  accent,
  testID,
  header,
  children,
}: {
  accent: NoticeAccent;
  testID: string;
  header: ReactNode;
  children: ReactNode;
}) {
  return (
    <div data-testid={testID} className={`w-full overflow-hidden rounded-lg shadow-lg ${CARD[accent]}`}>
      <div className="flex items-center gap-2 border-b border-border px-3 py-2">{header}</div>
      <div className="px-3 py-2.5">{children}</div>
    </div>
  );
}
