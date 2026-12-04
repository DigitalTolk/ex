import { useMemo } from 'react';
import { UserHoverCard } from '@/components/UserHoverCard';
import { UserGroupMentionCard } from '@/components/UserGroupMentionCard';
import type { RenderOpts } from '@/lib/markdown';
import { useTagOpen } from '@/context/TagSearchContext';
import { useBlockScope } from './blockScope';

// Mentions in an app's block and card markdown behave as they do in a
// message: a person opens their profile card, a group its member card, and a
// channel (an ordinary link) opens in place through the app's link router,
// and a #tag opens its search.
// Kept apart from mentions.tsx, which exports only components.

// mentionOpts is what renderMarkdown needs to draw block and card markdown
// with clickable mentions, for one reader.
export function mentionOpts(currentUserId?: string, onTagClick?: (tag: string) => void): RenderOpts {
  return {
    currentUserId,
    onTagClick,
    renderUserMention: (userId, displayName, _isSelf, pill) => (
      <UserHoverCard
        userId={userId}
        displayName={displayName}
        currentUserId={currentUserId}
        showInlineStatus={false}
        triggerClassName="inline cursor-pointer align-baseline"
      >
        {pill}
      </UserHoverCard>
    ),
    renderUserGroupMention: (groupId, handle, pill) => (
      <UserGroupMentionCard groupId={groupId} handle={handle} currentUserId={currentUserId}>
        {pill}
      </UserGroupMentionCard>
    ),
  };
}

// useMentionOpts is mentionOpts for the reader of the message being drawn,
// stable while they stay the same (so memoized text doesn't re-render).
export function useMentionOpts(): RenderOpts {
  const currentUserId = useBlockScope()?.currentUserId;
  const { openTag } = useTagOpen();
  return useMemo(() => mentionOpts(currentUserId, openTag), [currentUserId, openTag]);
}
