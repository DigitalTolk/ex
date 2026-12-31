import { apiFetch } from '@/lib/api';
import { queryKeys } from '@/lib/query-keys';
import type { TaskResponse } from '@/hooks/useCodingTask';

// codingTaskQuery is the task behind a card; useCodingTask shows it, and
// lib/chat-prefetch loads it before the chat is opened.
export function codingTaskQuery(id: string) {
  return {
    queryKey: queryKeys.codingTask(id),
    queryFn: () => apiFetch<TaskResponse>(`/api/v1/coding-tasks/${id}`),
    staleTime: 10_000,
  };
}
