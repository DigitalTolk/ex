import { apiFetch } from '@/lib/api';
import { queryKeys } from '@/lib/query-keys';
import { previewsAsLinkCard } from '@/lib/in-app-link';
import { isSharePointURL } from '@/lib/sharepoint';
import type { UnfurlPreview } from '@/hooks/useUnfurl';
import type { Message } from '@/types';

// previewedURL is the link a message shows a preview card for: the first URL
// in its body (skipping code) that isn't a SharePoint file or a link to a
// channel, DM or page of this app. Capped at one to keep messages compact.
export function previewedURL(
  message: Pick<Message, 'noUnfurl' | 'blocks' | 'meeting'>,
  bodyURLs: readonly string[],
  sharePointHosts: readonly string[],
): string | undefined {
  if (message.noUnfurl || message.blocks?.length || message.meeting) return undefined;
  return bodyURLs.find((u) => !isSharePointURL(u, sharePointHosts) && previewsAsLinkCard(u, window.location.origin));
}

// unfurlQuery is one link's preview; useUnfurl shows it, and lib/chat-prefetch
// loads it before the chat is opened.
export function unfurlQuery(url: string | null) {
  return {
    queryKey: queryKeys.unfurl(url ?? ''),
    queryFn: async (): Promise<UnfurlPreview | null> => {
      /* istanbul ignore next -- the query is gated by `enabled: !!url`, so the queryFn never runs with a null/empty url; this guard is defensive (and narrows the type). */
      if (!url) return null;
      try {
        // apiFetch translates 204 → undefined; normalize to null.
        const preview = await apiFetch<UnfurlPreview | undefined>(
          `/api/v1/unfurl?url=${encodeURIComponent(url)}`,
        );
        return preview ?? null;
      } catch {
        // Any failure — non-2xx, network drop, malformed JSON — is
        // treated as "no preview". Caller renders nothing rather than
        // an error state.
        return null;
      }
    },
    // Match the server cache (7 days). Previews rarely change, and the
    // server already de-dupes the upstream fetch via Redis.
    staleTime: 7 * 24 * 60 * 60 * 1000,
    retry: false,
  };
}
