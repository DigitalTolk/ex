import type { DraftAttachment } from '@/components/chat/AttachmentChip';
import type { Attachment } from '@/types';

// draftAttachmentsOf turns stored attachments into a composer's chips, in the
// order of `ids`: a saved draft reopened, a message being edited. One not
// loaded (or gone) is left out.
export function draftAttachmentsOf(ids: readonly string[], loaded: ReadonlyMap<string, Attachment>): DraftAttachment[] {
  return ids.flatMap((id) => {
    const att = loaded.get(id);
    if (!att) return [];
    return [
      {
        id: att.id,
        filename: att.filename,
        contentType: att.contentType,
        size: att.size,
        url: att.url,
        squareThumbnailURL: att.squareThumbnailURL,
        progress: 1,
        voice: att.voice,
      },
    ];
  });
}
