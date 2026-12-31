import { useCallback, useMemo, useState } from 'react';
import { useCommands, useRunCommand } from '@/hooks/useCommands';
import { commandDenialMessage } from '@/lib/command-error';

// What submitting a message did with it, command-wise:
//   'not-a-command' — post it as a normal message;
//   'started'       — a registered slash command is now running instead, or
//                     its form is open;
//   'busy'          — a command is already running, so the re-submit is dropped.
export type SlashCommandOutcome = 'not-a-command' | 'started' | 'busy';

export interface CommandForm {
  command: string;
  target: { parentID: string; parentType: 'channel' | 'conversation' };
  openedAt: Date;
}

interface SlashCommandsOptions {
  variant: 'composer' | 'inline';
  submitLabel?: string;
  onCancel?: () => void;
  typingParentID?: string;
  typingParentType?: 'channel' | 'conversation';
  typingThreadRootID?: string;
}

// useSlashCommands runs a message that is exactly a registered slash command
// (e.g. /mstmeetings) on the server instead of posting it, and tracks the
// running command and its failure for the composer's status lines.
export function useSlashCommands({
  variant,
  submitLabel,
  onCancel,
  typingParentID,
  typingParentType,
  typingThreadRootID,
}: SlashCommandsOptions) {
  // Slash commands run only from a main chat composer: an edit box rewrites an
  // existing message and a thread reply box targets a thread — neither is a
  // place to start a meeting from.
  const commandTarget = useMemo(
    () =>
      variant === 'composer' && submitLabel === undefined && onCancel === undefined &&
      typingThreadRootID === undefined && typingParentID && typingParentType
        ? { parentID: typingParentID, parentType: typingParentType }
        : undefined,
    [variant, submitLabel, onCancel, typingThreadRootID, typingParentID, typingParentType],
  );
  const { data: commands = [] } = useCommands(commandTarget !== undefined);
  const { mutate: runCommand } = useRunCommand();
  const [commandError, setCommandError] = useState('');
  // Name of the slash command currently executing server-side. Commands like
  // /mstmeetings take a few seconds (a Graph round-trip) before their result
  // message lands over the WebSocket — this drives a "Running /x…" status so
  // the composer never looks like it swallowed the command.
  const [pendingCommand, setPendingCommand] = useState('');
  // The command whose form is open, with the chat it was typed in.
  const [commandForm, setCommandForm] = useState<CommandForm | null>(null);
  const slashCommandsProvider = useCallback(() => commands, [commands]);

  const submitCommand = useCallback((trimmed: string, hasAttachments: boolean): SlashCommandOutcome => {
    // A message that is exactly a registered slash command (no attachments)
    // executes instead of posting; anything else — including unknown
    // "/words" — sends as a normal message.
    const command = (() => {
      if (!commandTarget || hasAttachments) return null;
      const name = /^\/([\w-]+)$/.exec(trimmed)?.[1]?.toLowerCase();
      return commands.find((c) => c.name === name) ?? null;
    })();
    const commandName = command?.name;
    // While a command is in flight, swallow a re-submitted command (double
    // Enter must not start two meetings) — the status line is already up.
    // Normal messages still send.
    if (commandName && pendingCommand) return 'busy';
    setCommandError('');
    if (!commandName) return 'not-a-command';
    if (command.form === 'meeting') {
      setCommandForm({ command: commandName, target: commandTarget!, openedAt: new Date() });
      return 'started';
    }
    setPendingCommand(commandName);
    runCommand(
      { command: commandName, parentType: commandTarget!.parentType, parentID: commandTarget!.parentID },
      {
        onSettled: () => setPendingCommand(''),
        onError: (err) =>
          setCommandError(
            commandDenialMessage(err) ?? `Couldn't run /${commandName} — please try again.`,
          ),
      },
    );
    return 'started';
  }, [commandTarget, commands, runCommand, pendingCommand]);

  return {
    // The composer's `/` typeahead — offered only where commands can run.
    slashCommands: commandTarget ? slashCommandsProvider : undefined,
    commandError,
    pendingCommand,
    submitCommand,
    commandForm,
    closeCommandForm: useCallback(() => setCommandForm(null), []),
  };
}
