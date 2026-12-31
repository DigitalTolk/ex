import { createElement, useEffect, useMemo } from 'react';
import { Download, Play } from 'lucide-react';
import { useAttachmentsBatch } from '@/hooks/useAttachments';
import { useAttachmentLightbox } from '@/hooks/useAttachmentLightbox';
import { iconForAttachment, isAudioAttachment, isImageAttachment, isVideoAttachment, scaleToThumbnail } from '@/lib/file-helpers';
import { formatBytes } from '@/lib/format';
import { canPreviewHtml } from '@/lib/html-attachment';
import { AudioPlayer } from './AudioPlayer';
import { useCanPlayAudio } from '@/stores/audio-player';
import { HtmlPreviewButton } from './HtmlPreviewButton';
import type { Attachment, ThumbSize } from '@/types';

interface MessageAttachmentsProps {
  ids: string[];
  parentID?: string;
  parentType?: 'channel' | 'conversation';
  messageID: string;
  authorName: string;
  authorAvatarURL?: string;
  // Human-readable parent label for the lightbox subtitle, e.g.
  // "~general" or "Direct message". Optional.
  postedIn?: string;
  postedAt: string;
  onContentHeightChange?: () => void;
  // The lone thumbnail's size, from the message (thumbSize), so its box is
  // held while the attachment itself loads.
  thumbSize?: ThumbSize;
}


export function MessageAttachments({
  ids,
  parentID,
  parentType,
  messageID,
  authorName,
  authorAvatarURL,
  postedIn,
  postedAt,
  onContentHeightChange,
  thumbSize,
}: MessageAttachmentsProps) {
  const { map, isLoading } = useAttachmentsBatch(ids, { parentID, parentType, messageID });

  // Every message attachment shares the same author + timestamp, so the
  // per-slide header info is identical for every slide.
  const sources = useMemo(
    () =>
      ids.map((id) => {
        const a = map.get(id);
        return {
          key: id,
          slide:
            a?.url
              ? { attachment: a, authorName, authorAvatarURL, postedAt }
              : null,
        };
      }),
    [ids, map, authorName, authorAvatarURL, postedAt],
  );
  const { open, lightbox } = useAttachmentLightbox({ sources, postedIn });

  useEffect(() => {
    if (!onContentHeightChange || isLoading || ids.length === 0) return;
    if (!ids.every((id) => map.has(id))) return;
    const frame = requestAnimationFrame(onContentHeightChange);
    return () => cancelAnimationFrame(frame);
  }, [ids, isLoading, map, onContentHeightChange]);

  if (ids.length === 0) return null;

  // Big inline thumbnail only when this message has exactly one image — or
  // one video with a poster (its frame, kept at upload). Anything else
  // (multiple files, mixed types, lone PDFs) renders as compact attachment
  // boxes — easier to scan and uniform.
  const onlyAttachment = ids.length === 1 ? map.get(ids[0]) : null;
  const showThumb =
    onlyAttachment &&
    onlyAttachment.thumbnailURL &&
    (isImageAttachment(onlyAttachment.contentType, onlyAttachment.filename) ||
      isVideoAttachment(onlyAttachment.contentType, onlyAttachment.filename));

  return (
    <>
      <div className="mt-1.5 flex max-w-full flex-wrap gap-1.5">
        {showThumb ? (
          <ThumbnailButton
            att={onlyAttachment}
            onOpen={() => open(ids[0])}
            onLoad={onContentHeightChange}
          />
        ) : (
          ids.map((id) => {
            const data = map.get(id);
            if (!data) return <AttachmentSkeleton key={id} loading={isLoading} thumbSize={ids.length === 1 ? thumbSize : undefined} />;
            return <AttachmentRow key={id} att={data} onOpen={() => open(id)} />;
          })
        )}
      </div>
      {lightbox}
    </>
  );
}

function AttachmentSkeleton({ loading, thumbSize }: { loading: boolean; thumbSize?: ThumbSize }) {
  if (loading && thumbSize) {
    // The thumbnail's own box (ThumbnailButton's frame and size), so the
    // picture takes exactly this space when it arrives: no layout shift.
    const box = scaleToThumbnail(thumbSize.width, thumbSize.height);
    return (
      <span
        className="relative block max-w-xs overflow-hidden rounded-md border max-md:max-w-full"
        role="status"
        aria-label="Loading image"
        data-testid="message-image-placeholder"
      >
        <span
          className="block max-h-72 max-w-full animate-pulse bg-muted/40"
          style={{ width: box.width, aspectRatio: `${box.width} / ${box.height}` }}
        />
      </span>
    );
  }
  if (loading) {
    // The file row's own shape: its picture square and two lines, shimmering
    // until the file's details arrive and the row replaces it in place.
    return (
      <div
        className="flex h-12 w-64 max-w-full items-center gap-2 rounded-md border bg-background px-2 max-md:w-full"
        role="status"
        aria-label="Loading attachment"
        data-testid="message-attachment-loading"
      >
        <span className="h-8 w-8 shrink-0 animate-pulse rounded-sm bg-muted" />
        <span className="flex min-w-0 flex-1 flex-col gap-1.5">
          <span className="h-2.5 w-28 animate-pulse rounded bg-muted" />
          <span className="h-2.5 w-12 animate-pulse rounded bg-muted" />
        </span>
      </div>
    );
  }
  return (
    <div className="flex h-12 w-64 items-center justify-center rounded-md border border-destructive/30 bg-destructive/5 text-xs text-destructive">
      Attachment unavailable
    </div>
  );
}

function ThumbnailButton({ att, onOpen, onLoad }: { att: Attachment; onOpen: () => void; onLoad?: () => void }) {
  // width/height attrs reserve the layout box pre-decode; CSS caps
  // visible size. Use the rendered thumbnail box, not the full
  // intrinsic image, so the reserved layout matches the chat message.
  const thumbnailDims = scaleToThumbnail(att.width, att.height);
  // GIFs animate only in the full file — the generated thumbnail is a static
  // first frame. Render the original so it plays inline; everything else uses
  // the lighter thumbnail.
  const isGif = att.contentType === 'image/gif';
  const src = isGif ? (att.url ?? att.thumbnailURL) : att.thumbnailURL;
  const isVideo = isVideoAttachment(att.contentType, att.filename);
  return (
    <button
      type="button"
      onClick={onOpen}
      className="relative block max-w-xs overflow-hidden rounded-md border outline-none hover:opacity-90 focus-visible:ring-2 focus-visible:ring-ring/50 max-md:max-w-full"
      aria-label={`${isVideo ? 'Play video' : 'Open image'} ${att.filename}`}
      data-testid="message-image-thumb"
    >
      {src && (
        <img
          src={src}
          alt={att.filename}
          className="h-auto max-h-72 max-w-full"
          width={thumbnailDims.width}
          height={thumbnailDims.height}
          onLoad={onLoad}
        />
      )}
      {isVideo && (
        <span
          className="absolute inset-0 flex items-center justify-center"
          data-testid="message-video-play"
          aria-hidden
        >
          <span className="flex h-12 w-12 items-center justify-center rounded-full bg-black/55 text-white">
            <Play className="h-5 w-5 translate-x-px fill-current" />
          </span>
        </span>
      )}
    </button>
  );
}

// AudioRow is AttachmentRow's box with a player in it: a voice note or an
// audio file, with its download.
function AudioRow({ att, url }: { att: Attachment; url: string }) {
  return (
    <div
      className="flex h-12 w-64 max-w-full items-center gap-1 rounded-md border bg-background pl-2 pr-1 max-md:w-full"
      data-testid="message-audio"
    >
      <AudioPlayer id={att.id} url={url} filename={att.filename} size={att.size} voice={att.voice} />
      <DownloadLink att={att} />
    </div>
  );
}

function DownloadLink({ att }: { att: Attachment }) {
  return (
    <a
      href={att.downloadURL ?? att.url}
      download={att.filename}
      aria-label={`Download ${att.filename}`}
      data-testid="message-attachment-download"
      className="flex h-7 w-7 shrink-0 items-center justify-center rounded text-muted-foreground hover:bg-muted hover:text-foreground"
    >
      <Download className="h-3.5 w-3.5" />
    </a>
  );
}

// AttachmentRow is the compact box used whenever a message has multiple
// attachments or a non-image attachment. Clicking the box opens the
// lightbox; the download icon is its own action so users don't have to
// open then download. HTML files (design mockups) also get a Preview
// action that renders them in a sandboxed frame — only on that click.
function AttachmentRow({ att, onOpen }: { att: Attachment; onOpen: () => void }) {
  const canPlay = useCanPlayAudio(att.url);
  if (att.url && canPlay && (att.voice || isAudioAttachment(att.contentType, att.filename))) return <AudioRow att={att} url={att.url} />;
  const isVideo = isVideoAttachment(att.contentType, att.filename);
  const isImage = att.squareThumbnailURL && (isVideo || isImageAttachment(att.contentType, att.filename));
  const iconType = iconForAttachment(att.contentType, att.filename);
  return (
    <div className="flex h-12 w-64 max-w-full items-center gap-1 rounded-md border bg-background pr-1 max-md:w-full">
      <button
        type="button"
        onClick={onOpen}
        disabled={!att.url}
        // outline-none + focus-visible:ring suppresses the click-focus
        // outline some browsers leave behind without taking away the
        // keyboard focus indicator.
        className="flex h-full min-w-0 flex-1 items-center gap-2 px-2 py-1.5 text-left outline-none focus-visible:ring-2 focus-visible:ring-ring/50 disabled:cursor-not-allowed disabled:opacity-50"
        aria-label={`Open ${att.filename}`}
        data-testid="message-attachment-box"
      >
        {isImage ? (
          <span className="relative h-8 w-8 shrink-0 rounded-sm bg-muted">
            <img
              src={att.squareThumbnailURL}
              alt=""
              data-testid="message-attachment-thumb"
              className="h-8 w-8 rounded-sm object-cover"
              loading="lazy"
            />
            {isVideo && (
              <span
                className="absolute inset-0 flex items-center justify-center rounded-sm bg-black/30 text-white"
                data-testid="message-attachment-video-play"
                aria-hidden
              >
                <Play className="h-3 w-3 fill-current" />
              </span>
            )}
          </span>
        ) : (
          createElement(iconType, {
            className: 'h-4 w-4 shrink-0 text-muted-foreground',
            'aria-hidden': true,
          })
        )}
        <div className="min-w-0 flex-1">
          <p className="truncate text-xs font-medium">{att.filename}</p>
          <p className="text-xs text-muted-foreground">{formatBytes(att.size)}</p>
        </div>
      </button>
      {canPreviewHtml(att) && (
        <HtmlPreviewButton
          attachment={att}
          className="flex h-7 w-7 shrink-0 items-center justify-center rounded text-muted-foreground hover:bg-muted hover:text-foreground"
          iconClassName="h-3.5 w-3.5"
        />
      )}
      {att.url && <DownloadLink att={att} />}
    </div>
  );
}
