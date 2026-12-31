import { useEffect } from 'react';
import { File as FileIcon, X } from 'lucide-react';
import { isImageAttachment } from '@/lib/file-helpers';
import { formatBytes } from '@/lib/format';
import { stopAudio, useCanPlayAudio } from '@/stores/audio-player';
import type { VoiceNote } from '@/types';
import { AudioPlayer } from './AudioPlayer';

interface DraftAttachment {
  id: string;
  filename: string;
  contentType: string;
  size: number;
  // Object-URL preview for the local file, valid until upload completes.
  localURL?: string;
  // Resolved server preview URL for persisted draft/edit attachments.
  url?: string;
  squareThumbnailURL?: string;
  // [0, 1] while uploading; undefined or 1 means done.
  progress?: number;
  // Where the file goes when not into ex itself ("OneDrive"), named on the
  // chip.
  destination?: string;
  // A file kept there: the markdown link the message carries instead of an
  // attachment (see composerValue).
  link?: string;
  // A voice note: its chip plays it.
  voice?: VoiceNote;
}

interface AttachmentChipProps {
  att: DraftAttachment;
  onRemove?: () => void;
}

export function AttachmentChip({ att, onRemove }: AttachmentChipProps) {
  const isImage = isImageAttachment(att.contentType, att.filename);
  const previewURL = att.localURL ?? att.squareThumbnailURL;
  const uploading = att.progress !== undefined && att.progress < 1;
  const voiceURL = previewURL ?? att.url;
  const canPlay = useCanPlayAudio(voiceURL);
  if (att.voice && voiceURL && canPlay) {
    return <VoiceChip att={att} url={voiceURL} voice={att.voice} onRemove={onRemove} />;
  }
  const pct = Math.max(0, Math.min(1, att.progress ?? 1));
  return (
    <div
      data-testid="attachment-chip"
      data-uploading={uploading ? 'true' : undefined}
      className="group relative flex w-64 items-center gap-2 rounded-md border bg-background p-1.5 pr-2 shadow-sm"
    >
      <div className="relative h-10 w-10 shrink-0 overflow-hidden rounded bg-muted flex items-center justify-center">
        {isImage && previewURL ? (
          <img
            src={previewURL}
            alt=""
            data-testid="attachment-chip-thumb"
            className={`h-full w-full object-cover ${uploading ? 'opacity-60' : ''}`}
          />
        ) : (
          <FileIcon className="h-5 w-5 text-muted-foreground" aria-hidden />
        )}
        {uploading && (
          <div
            className="pointer-events-none absolute inset-0 flex items-center justify-center bg-background/40"
            aria-hidden
          >
            <span className="text-xs font-semibold text-foreground tabular-nums">
              {Math.round(pct * 100)}%
            </span>
          </div>
        )}
      </div>
      <div className="min-w-0 flex-1">
        <p className="text-xs font-medium truncate">{att.filename}</p>
        <p className="text-xs text-muted-foreground truncate">
          {formatBytes(att.size)}
          {att.destination && ` · ${uploading ? 'to' : 'in'} ${att.destination}`}
        </p>
        {uploading && (
          <div
            role="progressbar"
            aria-label={`Uploading ${att.filename}${att.destination ? ` to ${att.destination}` : ''}`}
            aria-valuenow={Math.round(pct * 100)}
            aria-valuemin={0}
            aria-valuemax={100}
            className="mt-1 h-1 w-full overflow-hidden rounded bg-muted"
          >
            <div
              className="h-full bg-primary transition-[width] duration-150"
              style={{ width: `${pct * 100}%` }}
            />
          </div>
        )}
      </div>
      {onRemove && (
        <button
          type="button"
          onClick={onRemove}
          aria-label={`Remove ${att.filename}`}
          className="absolute -right-2 -top-2 inline-flex h-7 w-7 items-center justify-center rounded-full border bg-background text-muted-foreground shadow-sm opacity-100 transition-opacity hover:bg-muted hover:text-foreground md:-right-1.5 md:-top-1.5 md:h-5 md:w-5 md:opacity-0 md:group-hover:opacity-100 md:focus:opacity-100 touch:-right-2 touch:-top-2 touch:h-7 touch:w-7 touch:opacity-100"
        >
          <X className="h-3 w-3" />
        </button>
      )}
    </div>
  );
}

// VoiceChip is a voice note waiting to be sent: a player with its own remove
// button, on one filled bar. On a phone it runs across the row.
function VoiceChip({ att, url, voice, onRemove }: AttachmentChipProps & { url: string; voice: VoiceNote }) {
  const { id } = att;
  // Sent or removed: its local copy goes with the chip.
  useEffect(() => () => stopAudio(id), [id]);
  return (
    <div
      data-testid="attachment-chip"
      className="flex h-11 w-80 max-w-full items-center gap-1 rounded-lg bg-muted px-2 mobile:h-10 mobile:w-full mobile:rounded-full mobile:px-1"
    >
      <AudioPlayer id={id} url={url} filename={att.filename} size={att.size} voice={voice} />
      {onRemove && (
        <button
          type="button"
          onClick={onRemove}
          aria-label={`Remove ${att.filename}`}
          className="flex h-7 w-7 shrink-0 items-center justify-center rounded text-muted-foreground outline-none hover:bg-border hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50 mobile:h-8 mobile:w-8 mobile:rounded-full"
        >
          <X className="h-3.5 w-3.5 mobile:h-4 mobile:w-4" />
        </button>
      )}
    </div>
  );
}

export type { DraftAttachment };
