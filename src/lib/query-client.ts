import { QueryClient } from '@tanstack/react-query';
import { queryKeys } from '@/lib/query-keys';

// The app-wide React Query client, extracted so non-component modules (e.g.
// AuthContext's session-invalidation handler) can clear it directly without
// needing a QueryClientProvider ancestor.
export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 30_000,
      retry: 1,
    },
  },
});

// How long a chat and what every chat needs stay in memory after their last
// view closes, so coming back shows them at once. The socket keeps the
// messages current meanwhile; anything on a stale timer is shown and
// refreshed behind it. What a reconnect has to catch up is bounded apart
// (resyncMessageCache).
export const CHAT_CACHE_MS = 30 * 60_000;

// What a chat is drawn with besides its messages. Kept as long as the chats
// are: dropped after React Query's five minutes, every one of these was asked
// for again on the next switch and the chat filled in piece by piece. Their
// stale times still decide when they are refreshed.
for (const queryKey of [
  queryKeys.agents(),
  queryKeys.projects(),
  queryKeys.emojis(),
  queryKeys.allUsers(),
  queryKeys.usersBatch(),
  queryKeys.frequentPeople(),
  queryKeys.userGroupsAll(),
  queryKeys.workspaceSettings(),
  queryKeys.parentWatchers(),
  ['commands'],
  ['attachments-batch'],
  ['attachment'],
  // Cards with a height of their own: without them the chat shifts as they load.
  ['unfurl'],
  ['coding-task'],
]) {
  queryClient.setQueryDefaults(queryKey, { gcTime: CHAT_CACHE_MS });
}
// Every message list and composer reads these two, so the default half minute
// meant asking for them on nearly every switch. No event announces a change
// by someone else, so they still refresh, only less often.
for (const queryKey of [queryKeys.skills(), ['connectors']]) {
  queryClient.setQueryDefaults(queryKey, { gcTime: CHAT_CACHE_MS, staleTime: 2 * 60_000 });
}

// For queries the WebSocket keeps current: ChatPage's handlers patch them in
// place or invalidate them when the server says they changed, and
// refreshAfterGap refetches them after a reconnect or a lost replay cursor.
// Their data never goes stale on a timer, so neither a window refocus nor a
// newly mounted observer refetches them — that only re-requested what the
// socket had already delivered. Poll-based queries keep the defaults.
export const wsLiveQueryOptions = {
  staleTime: Infinity,
  refetchOnWindowFocus: false,
} as const;
