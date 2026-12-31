import type { InfiniteData, QueryClient } from '@tanstack/react-query';
import { apiFetch } from '@/lib/api';
import { condemnedDraftGens } from '@/lib/draft-generations';
import { queryKeys } from '@/lib/query-keys';
import { CHAT_CACHE_MS, wsLiveQueryOptions } from '@/lib/query-client';
import { withArrivals } from '@/lib/tail-loads';
import { seedWindowAttachments } from '@/lib/window-attachments';
import type {
  Attachment,
  Channel,
  ChannelMembership,
  Message,
  MessageDraft,
  SidebarCategory,
  UserChannel,
  UserConversation,
  UserState,
} from '@/types';

// The one definition of each query a chat opens with, shared by the hooks
// that show them and by the prefetching that runs before anything is mounted
// (lib/boot-prefetch, lib/chat-prefetch): same key, same request, same
// lifetime, so a view that opens joins or reuses what was loaded ahead. They
// live outside the hooks modules, which tests mock wholesale.

export type ChatKind = 'channel' | 'conversation';

export interface MessageWindow {
  items: Message[];
  hasMoreOlder: boolean;
  hasMoreNewer: boolean;
  oldestID?: string;
  newestID?: string;
  // The messages' files by message ID, when the server sends them along (see
  // lib/window-attachments).
  attachments?: Record<string, Attachment[]>;
}

// PageParam encodes which direction (and from which cursor) to fetch.
// `kind: 'tail'` is the initial latest-first page; `around` seeds a
// window centred on a deep-link target.
export type MessagePageParam =
  | { kind: 'tail' }
  | { kind: 'older'; cursor: string }
  | { kind: 'newer'; after: string }
  | { kind: 'around'; msgId: string; before: number; after: number };

export type MessageInfiniteData = InfiniteData<MessageWindow, MessagePageParam>;

export function messagesPath(kind: ChatKind, id: string): string {
  return `/api/v1/${kind === 'channel' ? 'channels' : 'conversations'}/${id}/messages`;
}

// fetchMessageWindow reads one page of a chat's messages, their files along
// with them: those go to the attachment caches, not into the page.
export async function fetchMessageWindow(
  qc: QueryClient,
  kind: ChatKind,
  id: string,
  p: MessagePageParam,
): Promise<MessageWindow> {
  const params = new URLSearchParams();
  switch (p.kind) {
    case 'tail':
      params.set('limit', '50');
      break;
    case 'older':
      params.set('cursor', p.cursor);
      params.set('limit', '50');
      break;
    case 'newer':
      params.set('after', p.after);
      params.set('limit', '50');
      break;
    case 'around':
      params.set('around', p.msgId);
      params.set('before', String(p.before));
      params.set('after_count', String(p.after));
      break;
  }
  params.set('files', '1');
  return receiveWindow(qc, kind, id, await apiFetch<MessageWindow>(`${messagesPath(kind, id)}?${params.toString()}`));
}

export function receiveWindow(qc: QueryClient, kind: ChatKind, id: string, res: MessageWindow): MessageWindow {
  if (!res?.attachments) return res;
  const { attachments, ...page } = res;
  seedWindowAttachments(qc, kind, id, attachments);
  return page;
}

export function messagesQueryKey(kind: ChatKind, id: string, anchorMsgId?: string) {
  return kind === 'channel'
    ? queryKeys.channelMessages(id, anchorMsgId ?? null)
    : queryKeys.conversationMessages(id, anchorMsgId ?? null);
}

// messagesQuery loads a chat's messages, newest page first. `anchorMsgId`
// seeds the initial fetch with a centred window instead of the latest tail
// (deep-link path).
export function messagesQuery(kind: ChatKind, id: string | undefined, anchorMsgId?: string) {
  const chatID = id ?? '';
  return {
    queryKey: messagesQueryKey(kind, chatID, anchorMsgId),
    queryFn: ({ client, pageParam }: { client: QueryClient; pageParam: MessagePageParam }) =>
      pageParam.kind === 'tail'
        ? withArrivals(chatID, () => fetchMessageWindow(client, kind, chatID, pageParam))
        : fetchMessageWindow(client, kind, chatID, pageParam),
    initialPageParam: (anchorMsgId
      ? { kind: 'around', msgId: anchorMsgId, before: 25, after: 25 }
      : { kind: 'tail' }) as MessagePageParam,
    getNextPageParam: (lastPage: MessageWindow): MessagePageParam | undefined =>
      lastPage.hasMoreOlder && lastPage.oldestID ? { kind: 'older', cursor: lastPage.oldestID } : undefined,
    getPreviousPageParam: (firstPage: MessageWindow): MessagePageParam | undefined =>
      firstPage.hasMoreNewer && firstPage.newestID ? { kind: 'newer', after: firstPage.newestID } : undefined,
    // WS handlers keep the cache live; auto-refetch would walk forward
    // and truncate deep-link page chains. See appendMessageToCache.
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    staleTime: Infinity,
    // The WS handlers patch pages surgically and keep message identities;
    // React Query's structural sharing would undo that: a live append shifts
    // every item of the tail page by one index, and the index-wise deep
    // compare then copies all 50 objects — which re-rendered every row on
    // each arrival.
    structuralSharing: false,
    // Drop deep-link windows on unmount so re-entering the channel
    // without an anchor starts fresh from the live tail.
    gcTime: anchorMsgId ? 0 : CHAT_CACHE_MS,
  };
}

export function channelBySlugQuery(slug: string | undefined) {
  return {
    queryKey: queryKeys.channelBySlug(slug),
    queryFn: async () => (await apiFetch<Channel>(`/api/v1/channels/${slug}`)) ?? null,
    gcTime: CHAT_CACHE_MS,
  };
}

export function channelMembersQuery(channelId: string | undefined) {
  return {
    queryKey: queryKeys.channelMembers(channelId),
    queryFn: async () => {
      const res = await apiFetch<ChannelMembership[]>(`/api/v1/channels/${channelId}/members`);
      return Array.isArray(res) ? res : [];
    },
    // members.changed invalidates it (ChatPage).
    ...wsLiveQueryOptions,
    gcTime: CHAT_CACHE_MS,
  };
}

export function userChannelsQuery() {
  return {
    queryKey: queryKeys.userChannels(),
    queryFn: async () => {
      const res = await apiFetch<UserChannel[]>('/api/v1/channels');
      return Array.isArray(res) ? res : [];
    },
    ...wsLiveQueryOptions,
  };
}

export function userConversationsQuery() {
  return {
    queryKey: queryKeys.userConversations(),
    queryFn: async () => {
      const res = await apiFetch<UserConversation[]>('/api/v1/conversations');
      return Array.isArray(res) ? res : [];
    },
    ...wsLiveQueryOptions,
  };
}

export function sidebarCategoriesQuery() {
  return {
    queryKey: queryKeys.sidebarCategories(),
    queryFn: async () => {
      const res = await apiFetch<SidebarCategory[]>('/api/v1/sidebar/categories');
      return Array.isArray(res) ? res : [];
    },
    ...wsLiveQueryOptions,
  };
}

export function draftsQuery() {
  return {
    queryKey: queryKeys.drafts(),
    queryFn: async () => {
      const res = await apiFetch<MessageDraft[]>('/api/v1/drafts');
      // Drop rows whose generation a send has condemned: the send's
      // server-side fold is async, so a refetch racing it can briefly return
      // the just-sent draft. Keyed by GENERATION — a new draft in the same
      // scope carries a fresh gen and is never filtered.
      return Array.isArray(res) ? res.filter((draft) => !condemnedDraftGens.has(draft.gen)) : [];
    },
    ...wsLiveQueryOptions,
  };
}

export function userStateQuery() {
  return {
    queryKey: queryKeys.userState(),
    queryFn: async (): Promise<UserState> => {
      const state = await apiFetch<UserState>('/api/v1/user-state');
      return {
        threadNotifications: state.threadNotifications ?? [],
        hiddenConversations: state.hiddenConversations ?? [],
        hiddenSkills: state.hiddenSkills ?? [],
        sidebarSorts: state.sidebarSorts ?? {},
      };
    },
    ...wsLiveQueryOptions,
  };
}
