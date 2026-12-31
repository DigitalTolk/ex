import type { QueryClient } from '@tanstack/react-query';
import { apiFetch } from '@/lib/api';
import { channelIDForSlug, isNewestAddress, splitPath } from '@/lib/chat-prefetch';
import {
  channelBySlugQuery,
  channelMembersQuery,
  draftsQuery,
  messagesQuery,
  receiveWindow,
  sidebarCategoriesQuery,
  userChannelsQuery,
  userConversationsQuery,
  userStateQuery,
  type MessageWindow,
} from '@/lib/chat-queries';
import { conversationQuery } from '@/lib/conversation-query';
import { currentLayoutTier } from '@/lib/device';
import { GENERAL_CHANNEL_SLUG } from '@/lib/roles';
import { queryKeys } from '@/lib/query-keys';
import { primeWSTicket } from '@/lib/ws-ticket';
import type { Channel } from '@/types';

// Pages that show no chat, signed in or not.
const NO_CHAT = /^\/(login|invite|forgot-password|reset-password|oidc|runner)(\/|$)/;

// prefetchApp asks for everything the first screen shows as soon as there is
// a token, next to the request for the user rather than after it. These used
// to follow one another — the user, then the lists and the channel, then its
// messages — a round trip each, which on a phone is most of the wait. The
// app joins the requests when it renders, so nothing is asked for twice, and
// a request that fails here is retried and reported there as usual.
export function prefetchApp(qc: QueryClient): void {
  const { pathname } = window.location;
  if (NO_CHAT.test(pathname)) return;
  primeWSTicket();
  const lists = [
    qc.prefetchQuery({ ...userChannelsQuery(), retry: 1 }),
    qc.prefetchQuery({ ...userConversationsQuery(), retry: 1 }),
    qc.prefetchQuery({ ...sidebarCategoriesQuery(), retry: 1 }),
    qc.prefetchQuery({ ...draftsQuery(), retry: 1 }),
    qc.prefetchQuery({ ...userStateQuery(), retry: 1 }),
  ];
  const [, kind, key] = splitPath(pathname);
  // A link to a message loads the messages around it (useDeepLinkAnchor),
  // which the view asks for itself.
  const newest = isNewestAddress(window.location);
  if (kind === 'conversation' && key && key !== 'new') {
    void qc.prefetchQuery({ ...conversationQuery(key), retry: 1 });
    if (newest) void qc.prefetchInfiniteQuery({ ...messagesQuery('conversation', key), retry: 1 });
  } else if (kind === 'channel' && key) {
    void prefetchChannel(qc, key, lists[0], newest);
  } else if (pathname === '/' && currentLayoutTier() !== 'mobile') {
    // Where the app opens without an address; a phone opens on its list.
    void prefetchChannel(qc, GENERAL_CHANNEL_SLUG, lists[0], newest);
  }
}

// prefetchChannel loads the channel in the address and, without waiting to
// learn its ID, its messages. The messages go in the cache under the ID once
// the channel or the user's channel list has named it, whichever is first.
async function prefetchChannel(qc: QueryClient, slug: string, channels: Promise<void>, newest: boolean): Promise<void> {
  const channel = qc.prefetchQuery({ ...channelBySlugQuery(slug), retry: 1 });
  const path = `/api/v1/channels/${encodeURIComponent(slug)}/messages?by=slug&limit=50&files=1`;
  let ahead = newest ? apiFetch<MessageWindow>(path).catch(() => null) : null;
  const id = await firstKnown([
    channels.then(() => channelIDForSlug(qc, slug)),
    channel.then(() => qc.getQueryData<Channel | null>(queryKeys.channelBySlug(slug))?.id),
  ]);
  if (!id) return;
  void qc.prefetchQuery({ ...channelMembersQuery(id), retry: 1 });
  if (!newest) return;
  const query = messagesQuery('channel', id);
  await qc.prefetchInfiniteQuery({
    ...query,
    retry: 1,
    // The page loaded ahead serves once. When it was refused (a channel not
    // joined yet, an address that is an ID, a server that doesn't know
    // by=slug), and on any later load, the usual request runs.
    queryFn: async (ctx) => {
      const page = await ahead;
      ahead = null;
      return page?.items ? receiveWindow(qc, 'channel', id, page) : query.queryFn(ctx);
    },
  });
}

// firstKnown is the first of several lookups to come up with an answer.
function firstKnown(lookups: Promise<string | undefined>[]): Promise<string | undefined> {
  return Promise.any(
    lookups.map(async (lookup) => {
      const id = await lookup;
      if (!id) throw new Error('unknown');
      return id;
    }),
  ).catch(() => undefined);
}
