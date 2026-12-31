import { useCallback, type RefObject } from 'react';
import type { DraftAttachment } from '@/components/chat/AttachmentChip';
import type { WysiwygEditorHandle } from '@/components/chat/markdown/MarkdownComposer';
import {
  MAX_ATTACHMENTS_PER_MESSAGE,
  MAX_MESSAGE_BODY_CHARS,
  countCodepoints,
} from '@/lib/limits';
import { normalizeEmojiInBody } from '@/lib/emoji-shortcodes';
import { composerValue } from '@/lib/office-upload';
import type { MessageInputValue } from './MessageInput';
import type { SlashCommandOutcome } from './useSlashCommands';

interface ComposerSubmitOptions {
  editorRef: RefObject<WysiwygEditorHandle | null>;
  body: string;
  drafts: DraftAttachment[];
  disabled: boolean;
  isUploading: boolean;
  variant: 'composer' | 'inline';
  isMobile: boolean;
  submitLabel?: string;
  // An edit's save returns its promise: the composer keeps the text until
  // the save lands, so a refused one loses nothing.
  onSend: (value: MessageInputValue) => void | Promise<unknown>;
  onSchedule?: (value: MessageInputValue, sendAt: Date) => Promise<void>;
  submitCommand: (trimmed: string, hasAttachments: boolean) => SlashCommandOutcome;
  clearDraft: () => void;
  collapseMobileComposer: () => void;
}

// useComposerSubmit checks whether the composed message may go and sends it
// (Enter, Send, Save) or schedules it, then empties the composer — always
// from the editor's current text, never from the last render's copy.
export function useComposerSubmit({
  editorRef,
  body,
  drafts,
  disabled,
  isUploading,
  variant,
  isMobile,
  submitLabel,
  onSend,
  onSchedule,
  submitCommand,
  clearDraft,
  collapseMobileComposer,
}: ComposerSubmitOptions) {
  // Codepoint cap mirrors the backend rule: the user pastes "🚀🚀🚀…",
  // each emoji is one user-visible char, and we count it as one — not
  // as four bytes or two UTF-16 units.
  const bodyCodepoints = countCodepoints(composerValue(body, drafts).body);
  const bodyOverLimit = bodyCodepoints > MAX_MESSAGE_BODY_CHARS;
  const attachmentsOverLimit = drafts.length > MAX_ATTACHMENTS_PER_MESSAGE;

  const sendable = useCallback(
    (text: string, files: DraftAttachment[] = drafts) =>
      (text.trim() !== '' || files.length > 0) &&
      !disabled &&
      !isUploading &&
      countCodepoints(composerValue(text, files).body) <= MAX_MESSAGE_BODY_CHARS &&
      files.length <= MAX_ATTACHMENTS_PER_MESSAGE,
    [drafts, disabled, isUploading],
  );
  const canSend = sendable(body);
  // What the editor holds now, for sending. `body` is the last render's copy:
  // the re-render a keystroke schedules can still be pending when Enter or a
  // tap on Send arrives (a busy browser handles input first), and sending it
  // dropped the last characters typed — or made a Save see a changed edit as
  // unchanged and close without saving it.
  const currentBody = useCallback(() => editorRef.current?.getMarkdown() ?? body, [body, editorRef]);

  // clearAfterSubmit empties the composer once its message has gone (sent or
  // scheduled), then either folds the phone composer (and an edit box) away
  // or puts the caret back for the next message.
  const clearAfterSubmit = useCallback(() => {
    clearDraft();
    if (isMobile || submitLabel) {
      collapseMobileComposer();
      return;
    }
    queueMicrotask(() => editorRef.current?.focus());
  }, [clearDraft, isMobile, submitLabel, collapseMobileComposer, editorRef]);

  // submit sends the text with `files`; false when it may not go.
  const submit = useCallback((files: DraftAttachment[]): boolean => {
    const text = currentBody();
    if (!sendable(text, files)) return false;
    const trimmed = text.trim();
    const command = submitCommand(trimmed, files.length > 0);
    if (command === 'busy') return false;
    const sent = command === 'not-a-command' ? onSend(composerValue(normalizeEmojiInBody(trimmed), files)) : undefined;
    if (variant === 'inline') return true; // parent unmounts the inline edit
    // A save empties the composer once it has landed; a failed one keeps the
    // text and files to try again (the caller says what went wrong).
    if (sent instanceof Promise) {
      sent.then(clearAfterSubmit, () => {});
      return true;
    }
    clearAfterSubmit();
    return true;
  }, [sendable, currentBody, onSend, variant, submitCommand, clearAfterSubmit]);

  const handleSend = useCallback(() => void submit(drafts), [submit, drafts]);
  // sendWith sends the message with one more file, just uploaded.
  const sendWith = useCallback((file: DraftAttachment) => submit([...drafts, file]), [submit, drafts]);

  // handleSchedule sends the composed message later. The composer clears only
  // once it's scheduled, so a failure keeps the text.
  const handleSchedule = useCallback(async (sendAt: Date) => {
    const text = currentBody();
    /* istanbul ignore next -- the schedule menu only renders with onSchedule and is disabled while !canSend; defensive */
    if (!sendable(text) || !onSchedule) return;
    await onSchedule(composerValue(normalizeEmojiInBody(text.trim()), drafts), sendAt);
    clearAfterSubmit();
  }, [sendable, currentBody, onSchedule, drafts, clearAfterSubmit]);

  return { canSend, bodyCodepoints, bodyOverLimit, attachmentsOverLimit, handleSend, sendWith, handleSchedule };
}
