import { describe, expect, it } from 'vitest';
import { messagesQuery } from '@/lib/chat-queries';
import { CHAT_CACHE_MS, queryClient } from '@/lib/query-client';
import { queryKeys } from '@/lib/query-keys';

// Coming back to a chat within half an hour shows it, and what it is drawn
// with, from memory.
describe('how long chats stay in memory', () => {
  it.each([queryKeys.agents(), queryKeys.emojis(), queryKeys.usersBatch(['u-1']), queryKeys.attachment('a-1'), queryKeys.unfurl('https://example.com'), queryKeys.codingTask('t-1')])(
    'keeps %j as long as the chats',
    (...key) => {
      expect(queryClient.defaultQueryOptions({ queryKey: key }).gcTime).toBe(CHAT_CACHE_MS);
    },
  );

  it('keeps a chat, but not the window a link opened', () => {
    expect(messagesQuery('channel', 'ch-1').gcTime).toBe(CHAT_CACHE_MS);
    expect(messagesQuery('channel', 'ch-1', 'm-1').gcTime).toBe(0);
  });

  it('refreshes skills and connectors every two minutes, not on every switch', () => {
    expect(queryClient.defaultQueryOptions({ queryKey: queryKeys.skills() }).staleTime).toBe(120_000);
  });
});
