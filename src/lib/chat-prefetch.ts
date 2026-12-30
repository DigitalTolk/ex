import type { QueryClient, QueryKey } from '@tanstack/react-query';
import { apiFetch } from '@/lib/api';
import {
  channelBySlugQuery,
  messagesQuery,
  receiveWindow,
  type ChatKind,
  type MessageInfiniteData,
  type MessageWindow,
} from '@/lib/chat-queries';
import { conversationQuery } from '@/lib/conversation-query';
import { currentLayoutTier } from '@/lib/device';
import { codingTaskQuery } from '@/lib/coding-task-query';
import { extractURLs, slugify } from '@/lib/format';
import { collectMessageUserIDs } from '@/lib/message-users';
import { preloadPage } from '@/lib/page-loaders';
import { queryKeys } from '@/lib/query-keys';
import { sortedUserIDs, usersBatchQuery } from '@/lib/users-batch';
import { withArrivals } from '@/lib/tail-loads';
import { parseTaskMarker } from '@/lib/task-marker';
import { previewedURL, unfurlQuery } from '@/lib/unfurl-query';
import type { Channel, Conversation, Message, UserChannel, UserConversation, UserState, WorkspaceSettings } from '@/types';

// Loading chats before they are opened: their details, newest messages, files
// and who wrote them, into the caches the view reads (lib/chat-queries), so
// that opening one waits for nothing. One request for all of them. Reading a
// chat this way marks nothing read (only an attentive user in the open view
// does that) and joins nothing (opening a public channel by its address does).

export interface ChatRef {
  kind: ChatKind;
  id: string;
}

interface PreloadedChat extends ChatRef {
  channel?: Channel;
  conversation?: Conversation;
  messages: MessageWindow;
}

export async function prefetchChats(qc: QueryClient, chats: readonly ChatRef[]): Promise<void> {
  const missing = chats.filter(({ kind, id }) => !isLoadedOrLoading(qc, messagesQuery(kind, id).queryKey));
  if (missing.length === 0) return;
  const ids = (kind: ChatKind) => missing.filter((c) => c.kind === kind).map((c) => c.id).join(',');
  const params = new URLSearchParams({ channels: ids('channel'), conversations: ids('conversation') });
  const answer = apiFetch<{ chats: PreloadedChat[] }>(`/api/v1/chats/preload?${params}`)
    .then(({ chats: loaded }) => new Map(loaded.map((chat) => [chat.id, chat])))
    .catch(() => new Map<string, PreloadedChat>());
  await Promise.all(missing.map((chat) => fileChat(qc, chat, answer)));
  const people = sortedUserIDs(collectMessageUserIDs(missing.flatMap(({ kind, id }) => newestMessages(qc, kind, id))));
  if (people.length > 0) await qc.prefetchQuery({ ...usersBatchQuery(qc, people), retry: 1 });
}

const isLoadedOrLoading = (qc: QueryClient, queryKey: QueryKey) => {
  const state = qc.getQueryState(queryKey);
  return !!state && (state.data !== undefined || state.fetchStatus !== 'idle');
};

const newestMessages = (qc: QueryClient, kind: ChatKind, id: string) =>
  qc.getQueryData<MessageInfiniteData>(messagesQuery(kind, id).queryKey)?.pages[0]?.items ?? [];

// fileChat puts one chat of the answer in the caches. It does so as those
// caches' own queries, so a view that opens meanwhile waits for this request
// instead of sending its own.
async function fileChat(qc: QueryClient, { kind, id }: ChatRef, answer: Promise<Map<string, PreloadedChat>>): Promise<void> {
  const messages = messagesQuery(kind, id);
  // A chat the server left out is asked for the usual way, but only once
  // someone is looking at it.
  const ahead = <T, C>(queryKey: QueryKey, pick: (chat: PreloadedChat) => NoInfer<T>, usual: (ctx: C) => Promise<T>) => {
    const watched = () => (qc.getQueryCache().find({ queryKey, exact: true })?.getObserversCount() ?? 0) > 0;
    return {
      queryFn: async (ctx: C): Promise<T> => {
        const chat = (await answer).get(id);
        if (chat) return pick(chat);
        if (!watched()) throw new Error('chat not loaded ahead');
        return usual(ctx);
      },
      retry: (failures: number) => failures < 1 && watched(),
    };
  };
  const page = ahead(messages.queryKey, (chat) => receiveWindow(qc, kind, id, chat.messages), messages.queryFn);
  await Promise.all([
    // Messages that arrive before the answer does are added to it.
    qc.prefetchInfiniteQuery({ ...messages, ...page, queryFn: (ctx) => withArrivals(id, () => page.queryFn(ctx)) }),
    fileDetails(),
  ]);

  async function fileDetails() {
    const conversation = conversationQuery(id);
    const channel = channelBySlugQuery(slugOfChannel(qc, id));
    // Details in memory stay: the chat may be open at an older message, and
    // failing to load them again would put an error in its place.
    if (qc.getQueryData((kind === 'conversation' ? conversation : channel).queryKey)) return;
    await (kind === 'conversation'
      ? qc.prefetchQuery({ ...conversation, ...ahead(conversation.queryKey, (chat) => chat.conversation as Conversation, conversation.queryFn) })
      : qc.prefetchQuery({ ...channel, ...ahead(channel.queryKey, (chat) => chat.channel as Channel, channel.queryFn) }));
  }
}

// prefetchChat loads the one chat the user is about to open, and the cards in
// it.
export async function prefetchChat(qc: QueryClient, kind: ChatKind, id: string): Promise<void> {
  await prefetchChats(qc, [{ kind, id }]);
  await prefetchCards(qc, newestMessages(qc, kind, id));
}

// Link previews and task cards take their height only once loaded, so a chat
// opened before they were moved as they arrived. Just the newest messages, the
// ones it opens on.
const CARDS_AHEAD = 10;

const shownFirst = (newestFirst: readonly Message[], count: number) =>
  newestFirst.filter((m) => !m.parentMessageID && !m.deleted && !m.system).slice(0, count);

const taskOf = (m: Message) => (m.agentRunID ? parseTaskMarker(m.body) : null);

async function prefetchCards(qc: QueryClient, newestFirst: readonly Message[]): Promise<void> {
  const hosts = qc.getQueryData<WorkspaceSettings>(queryKeys.workspaceSettings())?.sharePointHosts ?? [];
  await Promise.all(
    shownFirst(newestFirst, CARDS_AHEAD).map((m) => {
      const task = taskOf(m);
      if (task) return qc.prefetchQuery(codingTaskQuery(task.id));
      const url = previewedURL(m, extractURLs(m.body), hosts);
      return url ? qc.prefetchQuery(unfurlQuery(url)) : undefined;
    }),
  );
}

// The view looks a channel up by its address.
function slugOfChannel(qc: QueryClient, id: string): string {
  const row = qc.getQueryData<UserChannel[]>(queryKeys.userChannels())?.find((c) => c.channelID === id);
  return row ? slugify(row.channelName) : id;
}

export function channelIDForSlug(qc: QueryClient, slug: string): string | undefined {
  const rows = qc.getQueryData<UserChannel[]>(queryKeys.userChannels());
  return rows?.find((c) => c.channelID === slug || slugify(c.channelName) === slug)?.channelID;
}

// isNewestAddress: a link to a message or a thread opens a window of older
// messages around it (useDeepLinkAnchor), not the chat's newest ones.
export function isNewestAddress({ hash, search }: Pick<Location, 'hash' | 'search'>): boolean {
  return !hash && !new URLSearchParams(search).has('thread');
}

// prefetchLink loads what an in-app link leads to: a page's code, or a chat
// the user is in.
export function prefetchLink(
  qc: QueryClient,
  link: Pick<HTMLAnchorElement, 'origin' | 'pathname' | 'hash' | 'search'>,
): void {
  if (link.origin !== window.location.origin) return;
  preloadPage(link.pathname);
  if (!isNewestAddress(link)) return;
  const [, kind, key] = splitPath(link.pathname);
  if (!key) return;
  if (kind === 'channel') {
    const id = channelIDForSlug(qc, key);
    if (id) void prefetchChat(qc, 'channel', id);
  } else if (kind === 'conversation') {
    const rows = qc.getQueryData<UserConversation[]>(queryKeys.userConversations());
    if (rows?.some((c) => c.conversationID === key)) void prefetchChat(qc, 'conversation', key);
  }
}

// splitPath is a path's decoded parts. A malformed one is kept as it is:
// this runs on whatever is in the address bar while the session is restored,
// where throwing would keep the app from starting.
export function splitPath(pathname: string): string[] {
  return pathname.split('/').map((part) => {
    try {
      return decodeURIComponent(part);
    } catch {
      return part;
    }
  });
}

// likelyNextChats are the chats the user is most likely to open next: those
// that alerted them, then the other unread ones, then their favourites, then
// the latest active. Muted and archived ones are left alone, and what `skip`
// names.
export function likelyNextChats(
  channels: readonly UserChannel[],
  conversations: readonly UserConversation[],
  limit: number,
  skip: (chat: ChatRef) => boolean = () => false,
): ChatRef[] {
  const candidates = [
    ...channels
      .filter((c) => !c.archived)
      .map((c) => ({ kind: 'channel' as const, id: c.channelID, row: c, at: c.lastMessageAt ?? '' })),
    ...conversations.map((c) => ({ kind: 'conversation' as const, id: c.conversationID, row: c, at: c.updatedAt ?? '' })),
  ].filter((chat) => !chat.row.muted && !skip(chat));
  const rank = (row: UserChannel | UserConversation) => {
    if ((row.unreadNotifyCount ?? 0) > 0) return 3;
    if ((row.unreadCount ?? 0) > 0) return 2;
    return row.favorite ? 1 : 0;
  };
  return candidates
    .sort((a, b) => rank(b.row) - rank(a.row) || b.at.localeCompare(a.at))
    .slice(0, limit)
    .map(({ kind, id }) => ({ kind, id }));
}

// prefetchLikelyNext loads those that aren't in memory yet; a phone, on
// mobile data and with less memory, loads fewer. DMs closed in the sidebar
// don't count.
export const CHATS_AHEAD = 10;
export const CHATS_AHEAD_PHONE = 5;
// A task card grows several times over once its task is loaded, which pushed
// a just opened chat up. So those a chat opens on come along, for the few
// chats that have any; every other card waits for the chat to be pointed at.
const TASKS_IN_VIEW = 4;
const TASKS_IN_VIEW_PHONE = 2;
const TASKS_AHEAD = 8;
const TASKS_AHEAD_PHONE = 3;

export async function prefetchLikelyNext(qc: QueryClient): Promise<void> {
  const hidden = new Set(qc.getQueryData<UserState>(queryKeys.userState())?.hiddenConversations);
  const phone = currentLayoutTier() === 'mobile';
  const chats = likelyNextChats(
    qc.getQueryData<UserChannel[]>(queryKeys.userChannels()) ?? [],
    qc.getQueryData<UserConversation[]>(queryKeys.userConversations()) ?? [],
    phone ? CHATS_AHEAD_PHONE : CHATS_AHEAD,
    ({ kind, id }) => hidden.has(id) || isLoadedOrLoading(qc, messagesQuery(kind, id).queryKey),
  );
  await prefetchChats(qc, chats);
  const tasks = chats.flatMap(({ kind, id }) =>
    shownFirst(newestMessages(qc, kind, id), phone ? TASKS_IN_VIEW_PHONE : TASKS_IN_VIEW).flatMap((m) => taskOf(m) ?? []),
  );
  await Promise.all(tasks.slice(0, phone ? TASKS_AHEAD_PHONE : TASKS_AHEAD).map((task) => qc.prefetchQuery(codingTaskQuery(task.id))));
}

// mayPrefetch: not for someone who asked their browser to save data, and not
// while offline.
export function mayPrefetch(): boolean {
  const connection = (navigator as Navigator & { connection?: { saveData?: boolean } }).connection;
  return navigator.onLine && !connection?.saveData;
}
