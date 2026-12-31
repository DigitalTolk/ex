import { memo, useId, useState, type ReactNode, type RefObject, type SyntheticEvent } from 'react';
import {
  Send,
  Paperclip,
  Camera,
  Mic,
  Bold,
  Italic,
  Strikethrough,
  Code,
  Quote,
  List,
  ListOrdered,
  Link as LinkIcon,
  Smile,
  X,
  Save,
  Clock,
  Ellipsis,
} from 'lucide-react';
import { Link } from 'react-router-dom';
import { ScheduleSendMenu } from '@/components/chat/ScheduleSendMenu';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { formatShortcuts, type FormatShortcut } from '@/lib/format-shortcuts';
import { isApplePlatform } from '@/lib/platform';
import { Button } from '@/components/ui/button';
import { EmojiPicker } from '@/components/EmojiPicker';
import { GifPicker, type PickedGIF } from '@/components/GifPicker';
import type { ActiveFormat, WysiwygEditorHandle } from '@/components/chat/markdown/MarkdownComposer';

interface ComposerToolbarProps {
  editorRef: RefObject<WysiwygEditorHandle | null>;
  activeFormats: Set<ActiveFormat>;
  isMobile: boolean;
  isEditingMode: boolean;
  hideCodeButton?: boolean;
  // The workspace's ohmagif key; null hides the GIF button.
  gifKey: string | null;
  isUploading: boolean;
  // Send (and schedule) live at the toolbar's end.
  showSend: boolean;
  scheduledCount: number;
  canSend: boolean;
  submitLabel?: string;
  onOpenLinkDialog: () => void;
  onPickerOpenChange: (open: boolean) => void;
  onAttach: () => void;
  // Opens the camera to take a photo for the message (touch devices).
  onTakePhoto?: () => void;
  // Records a voice note; absent where the browser can't.
  onRecordVoice?: () => void;
  // Phone, nothing written yet: Send's place holds the microphone.
  micInSendPlace?: boolean;
  onSend: () => void;
  // Present when the message can be sent later instead.
  onSchedule?: (sendAt: Date) => Promise<void>;
  onCancel?: () => void;
}

// ComposerToolbar is the row under the message field: formatting buttons,
// emoji and GIF pickers, attach, and — depending on the composer — Send with
// its schedule options, or an edit box's Cancel / Save. Memoized: the composer
// re-renders on every keystroke, the toolbar only when what it shows changes.
export const ComposerToolbar = memo(function ComposerToolbar({
  editorRef,
  activeFormats: active,
  isMobile,
  isEditingMode,
  hideCodeButton,
  gifKey,
  isUploading,
  showSend,
  scheduledCount,
  canSend,
  submitLabel,
  onOpenLinkDialog,
  onPickerOpenChange,
  onAttach,
  onTakePhoto,
  onRecordVoice,
  micInSendPlace,
  onSend,
  onSchedule,
  onCancel,
}: ComposerToolbarProps) {
  function insertEmojiShortcode(emoji: string) {
    editorRef.current?.insertText(emoji + ' ');
    // Refocus synchronously, inside the pick tap's gesture, so iOS reopens
    // the keyboard. A deferred focus (rAF/microtask) loses the user-gesture
    // context and the keyboard stays closed.
    editorRef.current?.focus();
  }

  function insertGIF(gif: PickedGIF) {
    // Only the GIF's id and its file's size: the message shows the GIF
    // from its files' lasting addresses, which come from the id.
    editorRef.current?.insertText(`![GIF](ohmagif:${gif.id} =${gif.width}x${gif.height}) `);
    // Synchronous refocus (inside the pick gesture) reopens the iOS keyboard.
    editorRef.current?.focus();
  }

  // A phone's row has no room for every tool: the rest open in a second row
  // above it ("More tools"), so Send and the row's buttons stay where they are.
  const [moreOpen, setMoreOpen] = useState(false);
  const moreId = useId();
  const hasMore = isMobile && !isEditingMode;

  const blockButtons = (
    <>
      <ToolbarBtn label="Quote" shortcut={FORMAT_SHORTCUTS.quote} active={active.has('quote')} onClick={() => editorRef.current?.applyBlock('quote')}><Quote className="h-3.5 w-3.5" /></ToolbarBtn>
      <ToolbarBtn label="List" shortcut={FORMAT_SHORTCUTS.ul} active={active.has('ul')} onClick={() => editorRef.current?.applyBlock('ul')}><List className="h-3.5 w-3.5" /></ToolbarBtn>
      <ToolbarBtn label="Numbered list" shortcut={FORMAT_SHORTCUTS.ol} active={active.has('ol')} onClick={() => editorRef.current?.applyBlock('ol')}><ListOrdered className="h-3.5 w-3.5" /></ToolbarBtn>
    </>
  );
  const codeButton = (
    <ToolbarBtn label="Code" shortcut={FORMAT_SHORTCUTS.code} active={active.has('code')} onClick={() => editorRef.current?.applyMark('code')}><Code className="h-3.5 w-3.5" /></ToolbarBtn>
  );
  const linkButton = (
    <ToolbarBtn label="Link" shortcut={FORMAT_SHORTCUTS.link} onClick={onOpenLinkDialog}><LinkIcon className="h-3.5 w-3.5" /></ToolbarBtn>
  );
  // The camera, straight away, on a phone or tablet; a desktop has no such
  // picker (the browser would offer files). Under 390px it would push Send
  // out of the row, so there it sits with the other tools instead.
  const cameraButton = (show: string) =>
    onTakePhoto && (
      <button
        type="button"
        onClick={onTakePhoto}
        disabled={isUploading}
        className={`hidden h-7 w-7 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground disabled:opacity-50 mobile:h-9 mobile:w-9 mobile:max-[359px]:w-8 ${show}`}
        aria-label="Take photo"
        data-testid="composer-take-photo"
      >
        <Camera className="h-3.5 w-3.5" />
      </button>
    );

  // No divider between the message field and the formatting buttons — the
  // spec composer has the toolbar sit flush under the input, not separated
  // by an hr/border.
  return (
    <>
      {hasMore && moreOpen && (
        <div
          id={moreId}
          className="flex items-center gap-0.5 px-2 pt-1"
          role="toolbar"
          aria-label="More tools"
          onMouseDown={keepFocus}
          onPointerDown={keepFocus}
        >
          {codeButton}
          {blockButtons}
          {linkButton}
          {cameraButton('touch:max-[389px]:flex')}
        </div>
      )}
      <div
        className="flex items-center gap-0.5 overflow-x-auto px-2 py-1 [scrollbar-width:none]"
        role="toolbar"
        aria-label="Formatting"
        data-toolbar-placement="bottom"
        onMouseDown={keepFocus}
        onPointerDown={keepFocus}
      >
        <ToolbarBtn label="Bold" shortcut={FORMAT_SHORTCUTS.bold} active={active.has('bold')} onClick={() => editorRef.current?.applyMark('bold')}><Bold className="h-3.5 w-3.5" /></ToolbarBtn>
        <ToolbarBtn label="Italic" shortcut={FORMAT_SHORTCUTS.italic} active={active.has('italic')} onClick={() => editorRef.current?.applyMark('italic')}><Italic className="h-3.5 w-3.5" /></ToolbarBtn>
        <ToolbarBtn label="Strikethrough" shortcut={FORMAT_SHORTCUTS.strike} active={active.has('strike')} onClick={() => editorRef.current?.applyMark('strike')}><Strikethrough className="h-3.5 w-3.5" /></ToolbarBtn>
        {!isMobile && !isEditingMode && !hideCodeButton && codeButton}
        {!isMobile && blockButtons}
        {!isMobile && linkButton}
        <span className="mx-1 h-4 w-px bg-border" aria-hidden />
        <EmojiPicker
          onSelect={insertEmojiShortcode}
          mode="shortcode"
          onOpenChange={onPickerOpenChange}
          trigger={
            <ToolbarBtn label="Emoji"><Smile className="h-3.5 w-3.5" /></ToolbarBtn>
          }
        />
        {gifKey && (
          <GifPicker
            apiKey={gifKey}
            onSelect={insertGIF}
            onOpenChange={onPickerOpenChange}
            trigger={
              // The word, not a picture: no icon reads as "GIF" at this size.
              // Sized as an icon, not as text: as tall as the icons beside it
              // (a 12px line in a 1px border), below the 12px text floor on
              // purpose, and no heavier than their strokes.
              <ToolbarBtn label="GIF">
                <span
                  // eslint-disable-next-line no-restricted-syntax -- the GIF label is sized as an icon, the one approved exception to the type floor
                  className="rounded-sm border border-current px-0.5 text-[10px] font-medium leading-3"
                  aria-hidden="true"
                  data-testid="composer-gif-label"
                >
                  GIF
                </span>
              </ToolbarBtn>
            }
          />
        )}
        <button
          type="button"
          onClick={onAttach}
          disabled={isUploading}
          className="flex h-7 w-7 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground disabled:opacity-50 mobile:h-9 mobile:w-9 mobile:max-[359px]:w-8"
          aria-label="Attach file"
        >
          <Paperclip className="h-3.5 w-3.5" />
        </button>
        {cameraButton(hasMore ? 'touch:min-[390px]:flex' : 'touch:min-[360px]:flex')}
        {onRecordVoice && !isMobile && (
          <button
            type="button"
            onClick={onRecordVoice}
            title="Record a voice note"
            aria-label="Record a voice note"
            className="flex h-7 w-7 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground"
          >
            <Mic className="h-3.5 w-3.5" />
          </button>
        )}
        {hasMore && (
          <button
            type="button"
            onClick={() => setMoreOpen((open) => !open)}
            className={`flex h-9 w-9 max-[359px]:w-8 shrink-0 items-center justify-center rounded-md hover:bg-muted ${PHONE_TILE} ${moreOpen ? 'bg-muted text-foreground' : 'text-muted-foreground'}`}
            aria-label="More tools"
            aria-expanded={moreOpen}
            aria-controls={moreOpen ? moreId : undefined}
          >
            <Ellipsis className="h-3.5 w-3.5" />
          </button>
        )}
        {showSend && (
          <>
            <span className="ml-auto" aria-hidden />
            {scheduledCount > 0 && (
              // Quiet way back to what's queued here; never moves the layout.
              <Link
                to="/drafts?tab=scheduled"
                className="mr-2 flex shrink-0 items-center gap-1 text-xs text-muted-foreground hover:text-foreground"
                data-testid="composer-scheduled-link"
              >
                <Clock className="h-3.5 w-3.5" aria-hidden />
                {scheduledCount} scheduled
              </Link>
            )}
            {onRecordVoice && micInSendPlace ? (
              <PhoneMicButton onClick={onRecordVoice} />
            ) : onSchedule && isMobile ? (
              // Phone: one round Send — tap sends, press and hold for the
              // schedule options (no ⌄ beside it).
              // (No picker-open hook: that drops the keyboard for full-screen
              // pickers, and this one keeps it up.)
              <ScheduleSendMenu
                disabled={!canSend}
                onSchedule={onSchedule}
                hold={{ onSend, label: 'Send message', children: <Send className="h-4 w-4" /> }}
                className={`flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-foreground text-background transition-opacity disabled:pointer-events-none dark:bg-brand dark:text-brand-foreground ${
                  canSend ? '' : 'opacity-40'
                }`}
              />
            ) : onSchedule ? (
              // One button, split: Send, and ⌄ to send later instead — a single
              // shape and colour with a thin inset divider.
              <div
                // Nothing to send: the same colours, faded — never a lighter tint.
                className={`flex h-7 shrink-0 items-stretch overflow-hidden rounded-md bg-foreground text-background transition-opacity dark:bg-brand dark:text-brand-foreground mobile:h-9 mobile:rounded-full ${
                  canSend ? '' : 'opacity-40'
                }`}
                data-testid="split-send"
              >
                {/* A plain button: the wrapper alone colours the control (the
                    Button component would add its own fill to this half). */}
                <button
                  type="button"
                  onClick={onSend}
                  disabled={!canSend}
                  className="flex h-full w-7 items-center justify-center hover:bg-background/15 disabled:pointer-events-none mobile:w-9"
                  aria-label="Send message"
                >
                  <Send className="h-4 w-4" />
                </button>
                <span aria-hidden className="my-1.5 w-px bg-current opacity-30" />
                <ScheduleSendMenu
                  disabled={!canSend}
                  onSchedule={onSchedule}
                  onOpenChange={onPickerOpenChange}
                  className="flex h-full w-5 items-center justify-center hover:bg-background/15 disabled:pointer-events-none mobile:w-7"
                />
              </div>
            ) : (
              <Button
                onClick={onSend}
                disabled={!canSend}
                size="icon"
                className="h-7 w-7 rounded-md bg-foreground text-background hover:bg-foreground/85 dark:bg-brand dark:text-brand-foreground dark:hover:bg-brand-hover dark:disabled:bg-brand-disabled dark:disabled:text-brand-foreground mobile:h-9 mobile:w-9 mobile:rounded-full"
                aria-label="Send message"
              >
                <Send className="h-4 w-4" />
              </Button>
            )}
          </>
        )}
        {isEditingMode && (
          <>
            <span className="ml-auto" aria-hidden />
            <span className="mx-1 h-4 w-px bg-border" aria-hidden />
            {onCancel && (
              <Button
                onClick={onCancel}
                variant="ghost"
                size="icon"
                className="h-7 w-7 rounded-md mobile:h-9 mobile:w-9"
                aria-label="Cancel"
              >
                <X className="h-4 w-4" />
              </Button>
            )}
            <Button
              onClick={onSend}
              disabled={!canSend}
              size="icon"
              className="h-7 w-7 rounded-md bg-foreground text-background hover:bg-foreground/85 dark:bg-brand dark:text-brand-foreground dark:hover:bg-brand-hover mobile:h-9 mobile:w-9 mobile:rounded-full"
              aria-label={submitLabel ?? 'Send message'}
            >
              <Save className="h-4 w-4" />
            </Button>
          </>
        )}
      </div>
    </>
  );
});

// The phone composer's microphone: in Send's place, Send's size, while there is
// nothing to send.
export function PhoneMicButton({ onClick }: { onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-label="Record a voice note"
      className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-muted text-foreground"
    >
      <Mic className="h-4 w-4" />
    </button>
  );
}

// On a phone a button is 36px to tap, but the square behind a pressed or open
// one is drawn 28px (its padding stays clear), so it doesn't crowd Send.
const PHONE_TILE = 'mobile:rounded-[0.625rem] mobile:bg-clip-content mobile:p-1 mobile:max-[359px]:px-0.5';

// A press on a toolbar leaves the caret (and a phone's keyboard) where it is.
// Not a press in a picker opened from it: that is drawn elsewhere on the page,
// yet reaches here through React, and its search field must take focus.
function keepFocus(event: SyntheticEvent) {
  if (event.currentTarget.contains(event.target as Node)) event.preventDefault();
}

// The formatting buttons' keys (the editor binds the same ones).
const FORMAT_SHORTCUTS = formatShortcuts(isApplePlatform(navigator.userAgent));

function ToolbarBtn({
  label,
  shortcut,
  onClick,
  children,
  active,
}: {
  label: string;
  // A formatting button's key, shown with its name on hover.
  shortcut?: FormatShortcut;
  onClick?: () => void;
  children: ReactNode;
  active?: boolean;
}) {
  const className = `flex h-7 w-7 items-center justify-center rounded-md hover:bg-muted mobile:h-9 mobile:w-9 mobile:max-[359px]:w-8 mobile:shrink-0 ${PHONE_TILE} ${
    active ? 'bg-muted text-foreground' : 'text-muted-foreground'
  }`;
  if (!shortcut) {
    // The pickers' triggers (Emoji, GIF) are cloned by their popovers, so
    // they keep the plain title; they are never pressed.
    return (
      <button type="button" onClick={onClick} title={label} aria-label={label} className={className}>
        {children}
      </button>
    );
  }
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            type="button"
            onClick={onClick}
            aria-label={label}
            aria-keyshortcuts={shortcut.aria}
            aria-pressed={active ? 'true' : undefined}
            className={className}
          />
        }
      >
        {children}
      </TooltipTrigger>
      <TooltipContent>
        {label}
        <kbd className="font-sans text-muted-foreground">{shortcut.label}</kbd>
      </TooltipContent>
    </Tooltip>
  );
}
