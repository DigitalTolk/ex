import { beforeEach, describe, expect, it, vi } from 'vitest';
import { QueryClient } from '@tanstack/react-query';
import { fetchMessageWindow, messagesQuery } from './chat-queries';
import { noteArrival } from './tail-loads';
import { attachmentsBatchKey } from './window-attachments';
import { queryKeys } from './query-keys';
import type { Attachment, Message } from '@/types';

vi.mock('@/lib/api', () => ({ apiFetch: vi.fn() }));
import { apiFetch } from '@/lib/api';

const msg = (id: string): Message => ({ id, parentID: 'c-1', authorID: 'u-1', body: id, createdAt: '2026-12-01T00:00:00Z' });
const win = { items: [msg('02'), msg('01')], hasMoreOlder: false, hasMoreNewer: false, oldestID: '01', newestID: '02' };
let qc: QueryClient;
beforeEach(() => {
  qc = new QueryClient();
  vi.mocked(apiFetch).mockReset();
});

describe('message windows', () => {
  it('bring the files along, filed where each message looks for its own', async () => {
    const files = [{ id: 'b' }, { id: 'a' }] as Attachment[];
    vi.mocked(apiFetch).mockResolvedValue({ ...win, attachments: { '02': files } });
    const page = await fetchMessageWindow(qc, 'conversation', 'c-1', { kind: 'older', cursor: '03' });
    expect(apiFetch).toHaveBeenCalledWith('/api/v1/conversations/c-1/messages?cursor=03&limit=50&files=1');
    expect(page).toEqual(win);
    expect(qc.getQueryData(attachmentsBatchKey('a,b', { parentType: 'conversation', parentID: 'c-1', messageID: '02' }))).toEqual(files);
    expect(qc.getQueryData(queryKeys.attachment('a'))).toEqual({ id: 'a' });
  });

  it('gain a message that arrives while the newest page loads, but not an older one', async () => {
    vi.mocked(apiFetch).mockImplementation(async () => {
      noteArrival('c-1', msg('03'));
      return win;
    });
    const { queryFn } = messagesQuery('channel', 'c-1');
    expect((await queryFn({ client: qc, pageParam: { kind: 'tail' } })).newestID).toBe('03');
    expect((await queryFn({ client: qc, pageParam: { kind: 'older', cursor: '05' } })).newestID).toBe('02');
  });
});
