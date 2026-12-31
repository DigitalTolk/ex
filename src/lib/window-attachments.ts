import type { QueryClient } from '@tanstack/react-query';
import { queryKeys } from '@/lib/query-keys';
import type { Attachment } from '@/types';

export interface AttachmentAccessContext {
  parentID?: string;
  parentType?: 'channel' | 'conversation';
  messageID?: string;
}

// attachmentsBatchKey is the cache key of one set of attachments as read from
// one place. sortedIDs is the set, sorted and comma-joined.
export function attachmentsBatchKey(sortedIDs: string, ctx?: AttachmentAccessContext) {
  return queryKeys.attachmentsBatch(`${sortedIDs}:${ctx?.parentType ?? ''}:${ctx?.parentID ?? ''}:${ctx?.messageID ?? ''}`);
}

// seedWindowAttachments files the attachments a message window came with
// where each message looks for its own (useAttachmentsBatch), so files draw
// with the messages instead of after a request per message.
export function seedWindowAttachments(
  qc: QueryClient,
  parentType: 'channel' | 'conversation',
  parentID: string,
  byMessage: Record<string, Attachment[]>,
): void {
  for (const [messageID, files] of Object.entries(byMessage)) {
    const ids = files.map((a) => a.id).sort().join(',');
    qc.setQueryData(attachmentsBatchKey(ids, { parentType, parentID, messageID }), files);
    for (const a of files) qc.setQueryData(queryKeys.attachment(a.id), a);
  }
}
