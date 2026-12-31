import { describe, expect, it } from 'vitest';
import { buildMessageListRows, isGroupedWithPrevious, tailRows } from './MessageListRows';
import type { Message } from '@/types';

// jsdom twin of the browser-suite grouping tests: pins the webhook-identity
// arm (distinct bot usernames under the shared webhook author never group).

function at(id: string, createdAt: string, over: Partial<Message> = {}): Message {
  return { id, parentID: 'ch-1', authorID: 'webhook', body: id, createdAt, ...over } as Message;
}

describe('isGroupedWithPrevious — webhook identities', () => {
  it('keeps distinct webhook usernames as separate groups', () => {
    expect(
      isGroupedWithPrevious(
        at('a', '2026-05-01T10:00:00Z', { webhookUsername: 'CI Bot' }),
        at('b', '2026-05-01T10:01:00Z', { webhookUsername: 'Alerts' }),
      ),
    ).toBe(false);
  });

  it('groups consecutive posts from the same webhook identity', () => {
    expect(
      isGroupedWithPrevious(
        at('a', '2026-05-01T10:00:00Z', { webhookUsername: 'CI Bot' }),
        at('b', '2026-05-01T10:01:00Z', { webhookUsername: 'CI Bot' }),
      ),
    ).toBe(true);
  });
});

describe('buildMessageListRows — the "New messages" line', () => {
  it('goes directly above the first unread message, below its day divider, and starts a fresh group', async () => {
    const { buildMessageListRows, UNREAD_DIVIDER_KEY } = await import('./MessageListRows');
    const a = at('a', '2026-10-07T09:00:00Z', { authorID: 'u-1' });
    const b = at('b', '2026-10-07T09:01:00Z', { authorID: 'u-1' });
    const c = at('c', '2026-10-08T09:00:00Z', { authorID: 'u-1' });
    const plain = buildMessageListRows([a, b]);
    expect(plain.map((r) => r.key)).toEqual([expect.stringMatching(/^day-/), 'a', 'b']);
    expect(plain[2]).toMatchObject({ firstInGroup: false });

    const withLine = buildMessageListRows([a, b], 'b');
    expect(withLine.map((r) => r.kind)).toEqual(['day', 'message', 'unread', 'message']);
    expect(withLine[2].key).toBe(UNREAD_DIVIDER_KEY);
    expect(withLine[3]).toMatchObject({ key: 'b', firstInGroup: true });

    const nextDay = buildMessageListRows([a, c], 'c');
    expect(nextDay.map((r) => r.kind)).toEqual(['day', 'message', 'day', 'unread', 'message']);
  });
});

describe('tailRows', () => {
  const rows = (over: Partial<Message> = {}) =>
    buildMessageListRows(Array.from({ length: 60 }, (_, i) => at(`m-${i}`, `2026-05-01T10:${String(i).padStart(2, '0')}:00Z`, over)), 'm-59');
  const count = (over: Partial<Message> = {}, height = 440) => tailRows(rows(over), height).filter((r) => r.kind === 'message').length;

  it('takes the newest rows that are sure to fill the height, and no more than exist', () => {
    // The message below the unread line starts a group (44), the rest are 24.
    expect(count()).toBe(18);
    expect(tailRows(rows(), 440).at(-1)?.key).toBe('m-59');
    expect(count({}, 100_000)).toBe(60);
    // Down to the day line, which is counted too.
    expect(tailRows(rows(), 100_000)[0].kind).toBe('day');
    expect(tailRows([], 440)).toEqual([]);
  });

  it('takes fewer when files or cards make rows taller, and counts notices as one line', () => {
    expect(count({ attachmentIDs: ['a-1'] })).toBe(6);
    expect(count({ messageAttachments: [{ title: 'One' }, { title: 'Two' }] })).toBe(4);
    expect(count({ system: true })).toBe(19);
  });

  it('takes fewer when messages have several lines, not counting those that draw nothing', () => {
    expect(count({ body: 'one\ntwo\nthree\nfour\nfive' })).toBe(5);
    expect(count({ body: 'one\n\n---\n' })).toBe(18);
    expect(count({ body: '' })).toBe(18);
  });
});
