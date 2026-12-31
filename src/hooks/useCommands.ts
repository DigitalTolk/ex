import { useMutation, useQuery } from '@tanstack/react-query';
import { apiFetch } from '@/lib/api';
import type { Message } from '@/types';

// Slash commands (server-defined). GET /api/v1/commands lists only the
// commands whose integrations are configured — an empty list simply disables
// the composer's "/" popup, so no separate feature flag is needed.

export interface CommandInfo {
  name: string;
  description: string;
  // The dialog to open before running it, collecting its choices.
  form?: string;
}

export function useCommands(enabled = true) {
  return useQuery<CommandInfo[]>({
    queryKey: ['commands'],
    queryFn: async () => {
      const res = await apiFetch<{ commands: CommandInfo[] }>('/api/v1/commands');
      return Array.isArray(res?.commands) ? res.commands : [];
    },
    enabled,
    // The registry only changes on deploy/config change; refetching per
    // composer mount would be noise.
    staleTime: 5 * 60_000,
  });
}

export interface RunCommandInput {
  command: string;
  parentType: 'channel' | 'conversation';
  parentID: string;
  // A form's choices (see CommandOptions on the server).
  title?: string;
  startAt?: string;
  remindBefore?: number[];
  userIDs?: string[];
  excludedUserIDs?: string[];
}

// Executes a slash command in a chat. The command's result arrives as a
// normal message over the WebSocket (message.new), so success needs no cache
// work here. A notice says what a command that did its job couldn't do.
export function useRunCommand() {
  return useMutation({
    mutationFn: (input: RunCommandInput) =>
      apiFetch<{ message: Message; notice?: string }>('/api/v1/commands/run', {
        method: 'POST',
        body: JSON.stringify(input),
      }),
  });
}
