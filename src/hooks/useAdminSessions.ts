import { useMutation, useQuery } from '@tanstack/react-query';
import { apiFetch } from '@/lib/api';
import type { SessionRevocationRun } from '@/types/generated';

// How often the admin page asks how a queued run is doing.
export const REVOKE_RUN_POLL_MS = 1000;

export function isRevokeRunInFlight(run: SessionRevocationRun | undefined) {
  return run?.state === 'queued' || run?.state === 'running';
}

// useRevokeAllSessions queues a run that signs every account except the
// caller's out of every device. The server answers at once with the queued
// run; useRevokeRun follows it.
export function useRevokeAllSessions() {
  return useMutation({
    mutationFn: () => apiFetch<SessionRevocationRun>('/api/v1/admin/sessions/revoke', { method: 'POST' }),
  });
}

// useRevokeRun polls a queued run until it is done or failed.
export function useRevokeRun(id: string | undefined) {
  return useQuery({
    queryKey: ['admin', 'sessions', 'revoke', id],
    queryFn: () => apiFetch<SessionRevocationRun>(`/api/v1/admin/sessions/revoke/${encodeURIComponent(String(id))}`),
    enabled: !!id,
    refetchInterval: (query) => (isRevokeRunInFlight(query.state.data) ? REVOKE_RUN_POLL_MS : false),
  });
}
