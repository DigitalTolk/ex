import { useQuery } from '@tanstack/react-query';
import { unfurlQuery } from '@/lib/unfurl-query';

export interface UnfurlPreview {
  url: string;
  title?: string;
  description?: string;
  image?: string;
  // Intrinsic pixel dimensions of `image` (0/absent when unknown) so a
  // shared image preview renders at the same size as the original message.
  imageWidth?: number;
  imageHeight?: number;
  siteName?: string;
  // Internal message-link preview (Slack/Mattermost-style). Present only when
  // kind === 'message'; the card renders an author/body/channel layout.
  // kind === 'image' is a link straight to an image: `image` is that image,
  // measured as imageWidth × imageHeight, and shows instead of a card.
  kind?: 'message' | 'image';
  authorName?: string;
  authorAvatarURL?: string;
  channelLabel?: string;
  body?: string;
  createdAt?: string;
  // Non-image file attachments on the linked message; rendered as
  // icon+filename rows using the same file-type icons as the message list.
  attachments?: UnfurlAttachment[];
}

export interface UnfurlAttachment {
  filename: string;
  contentType?: string;
}

// useUnfurl fetches the link preview for a single URL. Server returns
// 204 (caught here as a null preview) when the page can't be fetched
// or doesn't carry usable metadata; the caller renders nothing for
// those.
export function useUnfurl(url: string | null) {
  return useQuery<UnfurlPreview | null>({
    ...unfurlQuery(url),
    enabled: !!url,
  });
}
