import { useCallback, useMemo } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { knownUsers, sortedUserIDs, usersBatchQuery } from '@/lib/users-batch';
import type { User } from '@/types';

// Resolves a set of user IDs to user records (lib/users-batch). Several views
// (Sidebar DM avatars, ChannelView member map, ConversationView participant
// map, Activity) share it so the cache key, dedup, and stale time stay
// consistent.
export function useUsersBatch(ids: string[]) {
  const qc = useQueryClient();
  const sortedIDs = useMemo(() => sortedUserIDs(ids), [ids]);
  // A grown id set is a new query; keep showing the names already known
  // while it loads instead of flashing every row to its fallback. A view
  // opening for the first time shows those other views have loaded.
  const placeholderData = useCallback(
    (previous: User[] | undefined) => previous ?? knownUsers(qc, sortedIDs),
    [qc, sortedIDs],
  );
  const query = useQuery({ ...usersBatchQuery(qc, sortedIDs), enabled: sortedIDs.length > 0, placeholderData });
  const map = useMemo(() => {
    const m = new Map<string, User>();
    for (const u of query.data ?? []) m.set(u.id, u);
    return m;
  }, [query.data]);
  return { ...query, map };
}
