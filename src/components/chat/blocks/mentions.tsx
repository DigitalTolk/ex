import type { ReactNode } from 'react';
import { UserHoverCard } from '@/components/UserHoverCard';
import { useBlockScope } from './blockScope';

// Mentions inside an app's blocks and cards behave as they do in a message:
// a person opens their profile card, a group its member card, and a channel
// (an ordinary link) opens in place through the app's link router. A closed
// card costs no more than its trigger, so every mention can have one.

// PersonCard opens a person's profile card from anything that stands for
// them: a mention pill, a picture, a name.
export function PersonCard({ userId, name, className, children }: { userId: string; name: string; className?: string; children: ReactNode }) {
  const currentUserId = useBlockScope()?.currentUserId;
  return (
    <UserHoverCard
      userId={userId}
      displayName={name}
      currentUserId={currentUserId}
      showInlineStatus={false}
      triggerClassName={className ?? 'inline cursor-pointer align-baseline'}
    >
      {children}
    </UserHoverCard>
  );
}
