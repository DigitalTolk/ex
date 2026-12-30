import type { Query, QueryClient } from '@tanstack/react-query';
import type { MessageInfiniteData } from '@/lib/chat-queries';
import { currentLayoutTier } from '@/lib/device';
import { queryKeys } from '@/lib/query-keys';

// Chats stay in memory for half an hour after they are left (CHAT_CACHE_MS),
// so going back shows them at once. These bound what that adds up to for
// someone who goes through many: this many chats besides the open one...
export const CHATS_KEPT = 30;
export const CHATS_KEPT_PHONE = 15;
// ...and this many messages of each, or a chat once scrolled far back would
// hold, and draw again, all of its history. A chat opens on its newest
// messages; older ones load again on the way up.
export const MESSAGES_KEPT = 100;

// The chat a query holds the newest messages of. A window opened from a link
// (an anchor in its key) is dropped when it closes.
function chatOf({ queryKey: [name, id, anchor] }: Query): string | undefined {
  return (name === 'channelMessages' || name === 'conversationMessages') && typeof id === 'string' && anchor === null
    ? id
    : undefined;
}

// Not one on screen or loading, nor one with a message still on its way out
// or refused: that row exists nowhere else.
function isIdle(query: Query): boolean {
  return (
    query.getObserversCount() === 0 &&
    query.state.fetchStatus === 'idle' &&
    !(query.state.data as MessageInfiniteData | undefined)?.pages.some((page) => page.items.some((m) => m.pendingState))
  );
}

function trimHistory(qc: QueryClient, query: Query) {
  const data = query.state.data as MessageInfiniteData | undefined;
  if (!data) return;
  let count = 0;
  const last = data.pages.findIndex((page) => {
    count += page.items.length;
    return count >= MESSAGES_KEPT && page.hasMoreOlder && page.oldestID;
  });
  if (last < 0 || last === data.pages.length - 1) return;
  qc.setQueryData<MessageInfiniteData>(
    query.queryKey,
    { pages: data.pages.slice(0, last + 1), pageParams: data.pageParams.slice(0, last + 1) },
    // Not news: a reconnect catches up the chats that changed last.
    { updatedAt: query.state.dataUpdatedAt },
  );
}

// watchChatMemory keeps those bounds, dropping the chats left longest ago.
// It returns the function that stops it.
export function watchChatMemory(qc: QueryClient): () => void {
  const cache = qc.getQueryCache();
  // In the order they were loaded or left.
  const chats = new Set<Query>(cache.getAll().filter(chatOf));
  let timer: ReturnType<typeof setTimeout> | undefined;
  const tidy = () => {
    timer = undefined;
    const idle = [...chats].filter(isIdle);
    const kept = currentLayoutTier() === 'mobile' ? CHATS_KEPT_PHONE : CHATS_KEPT;
    const extra = Math.max(0, idle.length - kept);
    for (const query of idle.slice(0, extra)) {
      cache.remove(query);
      const members = cache.find({ queryKey: queryKeys.channelMembers(chatOf(query)) });
      if (members?.getObserversCount() === 0) cache.remove(members);
    }
    for (const query of idle.slice(extra)) trimHistory(qc, query);
  };
  const stop = cache.subscribe(({ type, query }) => {
    if ((type !== 'added' && type !== 'removed' && type !== 'observerRemoved') || !chatOf(query)) return;
    chats.delete(query);
    if (type === 'removed') return;
    chats.add(query);
    // Behind the switch that caused it, never during it.
    timer ??= setTimeout(tidy, 1000);
  });
  return () => {
    stop();
    clearTimeout(timer);
  };
}
