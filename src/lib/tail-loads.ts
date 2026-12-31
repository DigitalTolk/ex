import type { Message } from '@/types';

// What happens in a chat while its newest page is still loading has no cached
// list to go to, and the page may have been read before it happened: a new
// message would be missing, an edited or deleted one shown as it was, until
// the next reload. Loads therefore keep note of it and add it to the page
// they return. Chats load ahead of being opened, so this is common rather
// than a rarity.
interface Missed {
  arrived: Message[];
  changes: { id: string; change: (m: Message) => Message }[];
}
const loads = new Map<string, Set<Missed>>();

// noteArrival hands a new top-level message to its chat's running loads.
export function noteArrival(parentID: string, msg: Message): void {
  if (msg.pendingState) return;
  for (const load of loads.get(parentID) ?? []) load.arrived.push(msg);
}

// noteChange does the same for an edit, a reaction or a deletion.
export function noteChange(parentID: string, id: string, change: (m: Message) => Message): void {
  for (const load of loads.get(parentID) ?? []) load.changes.push({ id, change });
}

export async function withArrivals<W extends { items: Message[]; newestID?: string }>(
  parentID: string,
  load: () => Promise<W>,
): Promise<W> {
  const missed: Missed = { arrived: [], changes: [] };
  const running = loads.get(parentID) ?? new Set();
  running.add(missed);
  loads.set(parentID, running);
  try {
    return addMissed(await load(), missed);
  } finally {
    running.delete(missed);
    if (running.size === 0) loads.delete(parentID);
  }
}

function addMissed<W extends { items: Message[]; newestID?: string }>(page: W, { arrived, changes }: Missed): W {
  if (arrived.length === 0 && changes.length === 0) return page;
  const known = new Set(page.items.map((m) => m.id));
  // Newest first, as the page is.
  const fresh = arrived.filter((m) => !known.has(m.id)).sort((a, b) => (a.id < b.id ? 1 : -1));
  if (fresh.length === 0 && changes.length === 0) return page;
  const items = changes.reduce(
    (list, { id, change }) => list.map((m) => (m.id === id ? change(m) : m)),
    [...fresh, ...page.items],
  );
  return { ...page, items, newestID: fresh[0]?.id ?? page.newestID };
}
