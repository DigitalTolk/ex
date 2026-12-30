import type { Message } from '@/types';

export interface ReactionChange {
  emoji: string;
  userID: string;
  // Added, or taken away.
  on: boolean;
}

// The reactions this tab has toggled and the server hasn't confirmed, by
// message and then emoji. Every version of a message that reaches the caches
// meanwhile (another person's reaction, the echo of an earlier click) still
// lacks them, and would flick them off and on again.
const pending = new Map<string, Map<string, ReactionChange>>();

// withReaction applies one change to a message's reactions, in the order the
// server lists them (by emoji), so nothing moves when its answer lands.
// Returns msg itself when it already is that way.
export function withReaction(msg: Message, { emoji, userID, on }: ReactionChange): Message {
  const people = msg.reactions?.[emoji] ?? [];
  if (people.includes(userID) === on) return msg;
  const next = { ...msg.reactions, [emoji]: on ? [...people, userID] : people.filter((id) => id !== userID) };
  const entries = Object.entries(next)
    .filter(([, users]) => users.length > 0)
    .sort(([a], [b]) => (a < b ? -1 : 1));
  return { ...msg, reactions: Object.fromEntries(entries) };
}

// withPendingReactions is a message as this tab's user left it.
export function withPendingReactions(msg: Message): Message {
  const changes = pending.get(msg.id);
  if (!changes || msg.deleted) return msg;
  return [...changes.values()].reduce(withReaction, msg);
}

// holdReaction keeps a change until the returned settle is called. settle says
// whether the change was still the latest for its emoji: a second click on it
// takes over, and the first one's outcome no longer decides what shows.
export function holdReaction(messageID: string, change: ReactionChange): () => boolean {
  const changes = pending.get(messageID) ?? new Map<string, ReactionChange>();
  changes.set(change.emoji, change);
  pending.set(messageID, changes);
  return () => {
    if (changes.get(change.emoji) !== change) return false;
    changes.delete(change.emoji);
    if (changes.size === 0) pending.delete(messageID);
    return true;
  };
}
