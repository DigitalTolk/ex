import { useQueryClient } from '@tanstack/react-query';
import { ChevronLeft } from 'lucide-react';
import { ChannelIcon } from '@/components/ChannelIcon';
import { UserAvatar } from '@/components/UserAvatar';
import { MessageSkeletons } from '@/components/chat/MessageSkeletons';
import { channelIDForSlug, splitPath } from '@/lib/chat-prefetch';
import { requestOpenChannels } from '@/lib/mobile-nav';
import { queryKeys } from '@/lib/query-keys';
import type { UserChannel, UserConversation } from '@/types';

// OpeningChat stands in for a chat picked on a phone until it renders. A chat
// takes a slow phone a second or two to draw, and the address changes long
// before the route does: it covers the chat that was open before, with the new
// one's name where its own header will be, so the wait never shows an empty
// screen. Its outlines stand still: pulsing takes time from drawing the chat.
// shownPath is the route still on screen.
export function OpeningChat({ shownPath }: { shownPath: string }) {
  const qc = useQueryClient();
  const path = window.location.pathname;
  const [, kind, key] = splitPath(path);
  if (path === shownPath || !key || (kind !== 'channel' && kind !== 'conversation')) return null;
  const channelID = kind === 'channel' ? channelIDForSlug(qc, key) : undefined;
  const channel = qc.getQueryData<UserChannel[]>(queryKeys.userChannels())?.find((c) => c.channelID === channelID);
  const conversation = qc.getQueryData<UserConversation[]>(queryKeys.userConversations())?.find((c) => c.conversationID === key);
  return (
    <div className="absolute inset-0 z-20 flex flex-col bg-background [&_[data-slot=skeleton]]:animate-none" role="status" aria-label="Opening chat" data-testid="opening-chat">
      <div className="flex shrink-0 items-center gap-1 border-b py-3 pr-4 pl-1">
        <button
          type="button"
          onClick={requestOpenChannels}
          aria-label="Back"
          className="-my-1 inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-md text-foreground active:bg-muted"
        >
          <ChevronLeft className="h-6 w-6" />
        </button>
        {channel && <ChannelIcon type={channel.channelType} icon={channel.icon} className="h-5 w-5 shrink-0 text-muted-foreground" />}
        {conversation?.type === 'dm' && (
          <UserAvatar displayName={conversation.displayName || '??'} avatarURL={conversation.avatarURL} className="mr-1 h-7 w-7 shrink-0" />
        )}
        <p className="min-w-0 truncate text-lg font-semibold" data-testid="opening-chat-name">{channel?.channelName ?? conversation?.displayName}</p>
      </div>
      <MessageSkeletons />
    </div>
  );
}
