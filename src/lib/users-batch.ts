import { hashKey, type QueryClient, type QueryKey } from '@tanstack/react-query';
import { apiFetch } from '@/lib/api';
import { queryKeys } from '@/lib/query-keys';
import type { User } from '@/types';

// usersBatchMax is the most ids /users/batch accepts per request.
const usersBatchMax = 100;

// User records (display name, avatar URL) change rarely; see usersBatchQuery.
const usersStaleMs = 5 * 60_000;

// freshUsers collects the users other batches already hold and that are still
// fresh — not invalidated and inside the stale time. (A user.updated patches
// the batches in place — lib/user-cache — so they stay reusable.)
function freshUsers(qc: QueryClient): Map<string, User> {
  const known = new Map<string, User>();
  for (const q of qc.getQueryCache().findAll({ queryKey: queryKeys.usersBatch() })) {
    // A query with no data counts as stale, so past this point it has some.
    if (q.isStaleByTime(usersStaleMs)) continue;
    for (const u of q.state.data as User[]) known.set(u.id, u);
  }
  return known;
}

// knownUsers is what is already known of ids' users, to show while the rest
// loads; undefined when that is nobody.
export function knownUsers(qc: QueryClient, ids: readonly string[]): User[] | undefined {
  const known = freshUsers(qc);
  const users = ids.flatMap((id) => known.get(id) ?? []);
  return users.length > 0 ? users : undefined;
}

// A set that grows by one id is a new query holding everyone so far; the
// smaller sets it grew from stayed cached until garbage-collected — a channel
// gaining an author per arrival kept a batch per arrival. Once the grown set
// has what they held, an unobserved subset goes (one another view still
// shows stays).
function dropSupersededBatches(qc: QueryClient, current: QueryKey, ids: readonly string[]) {
  const covered = new Set(ids);
  const currentHash = hashKey(current);
  for (const q of qc.getQueryCache().findAll({ queryKey: queryKeys.usersBatch() })) {
    if (q.queryHash === currentHash || q.getObserversCount() > 0) continue;
    if ((q.queryKey[1] as readonly string[]).every((id) => covered.has(id))) qc.getQueryCache().remove(q);
  }
}

export function sortedUserIDs(ids: Iterable<string>): string[] {
  return [...new Set(ids)].sort();
}

// usersBatchQuery resolves a set of user IDs (sortedUserIDs) via /users/batch,
// one request per 100 ids, in parallel. Only ids no fresh batch already holds
// are fetched: a set that grows by one person (a new reaction in the Activity
// list, a new DM) costs one id, not a refetch of everyone.
export function usersBatchQuery(qc: QueryClient, sortedIDs: string[]) {
  return {
    queryKey: queryKeys.usersBatch(sortedIDs),
    queryFn: async ({ queryKey }: { queryKey: QueryKey }) => {
      const known = freshUsers(qc);
      const missing = sortedIDs.filter((id) => !known.has(id));
      const chunks: string[][] = [];
      for (let i = 0; i < missing.length; i += usersBatchMax) chunks.push(missing.slice(i, i + usersBatchMax));
      const pages = await Promise.all(
        chunks.map((ids) =>
          apiFetch<User[]>('/api/v1/users/batch', { method: 'POST', body: JSON.stringify({ ids }) }),
        ),
      );
      const reused = sortedIDs.flatMap((id) => {
        const u = known.get(id);
        return u ? [u] : [];
      });
      dropSupersededBatches(qc, queryKey, sortedIDs);
      return [...reused, ...pages.flatMap((res) => (Array.isArray(res) ? res : []))];
    },
    // User records (display name, avatar URL) change rarely. Cache for
    // 5 minutes and skip the window-focus refetch — every alt-tab back
    // would otherwise re-issue this and cause every Avatar on screen to
    // briefly flash a fallback while the new <img> loads.
    staleTime: usersStaleMs,
    refetchOnWindowFocus: false,
  };
}
