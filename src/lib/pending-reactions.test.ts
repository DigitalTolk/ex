import { describe, expect, it } from 'vitest';
import { holdReaction, withPendingReactions, withReaction } from './pending-reactions';
import type { Message } from '@/types';

const msg = (reactions?: Record<string, string[]>, over: Partial<Message> = {}): Message => ({
  id: 'm-1', parentID: 'ch-1', authorID: 'u-2', body: 'hi', createdAt: '2026-12-01T00:00:00Z', reactions, ...over,
});

describe('withReaction', () => {
  it('adds and takes away one person, in the order the server lists emojis', () => {
    const added = withReaction(msg({ c: ['u-2'], a: ['u-2'] }), { emoji: 'b', userID: 'u-1', on: true });
    expect(Object.entries(added.reactions!)).toEqual([['a', ['u-2']], ['b', ['u-1']], ['c', ['u-2']]]);
    const joined = withReaction(added, { emoji: 'a', userID: 'u-1', on: true });
    expect(joined.reactions!.a).toEqual(['u-2', 'u-1']);
    const left = withReaction(joined, { emoji: 'b', userID: 'u-1', on: false });
    expect(Object.keys(left.reactions!)).toEqual(['a', 'c']);
  });

  it('returns the same message when nothing changes', () => {
    const none = msg();
    expect(withReaction(none, { emoji: 'a', userID: 'u-1', on: false })).toBe(none);
  });
});

describe('held reactions', () => {
  it('stay over every version of the message until settled', () => {
    const settle = holdReaction('m-1', { emoji: 'a', userID: 'u-1', on: true });
    expect(withPendingReactions(msg({ a: ['u-2'] })).reactions).toEqual({ a: ['u-2', 'u-1'] });
    const deleted = msg(undefined, { deleted: true });
    expect(withPendingReactions(deleted)).toBe(deleted);
    expect(settle()).toBe(true);
    const plain = msg({ a: ['u-2'] });
    expect(withPendingReactions(plain)).toBe(plain);
  });

  it('a second click on the same emoji takes over from the first', () => {
    const first = holdReaction('m-1', { emoji: 'a', userID: 'u-1', on: true });
    const second = holdReaction('m-1', { emoji: 'a', userID: 'u-1', on: false });
    const other = holdReaction('m-1', { emoji: 'b', userID: 'u-1', on: true });
    expect(first()).toBe(false);
    expect(withPendingReactions(msg({ a: ['u-1'] })).reactions).toEqual({ b: ['u-1'] });
    expect(second()).toBe(true);
    expect(other()).toBe(true);
  });
});
