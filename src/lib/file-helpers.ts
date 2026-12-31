import {
  File,
  FileArchive,
  FileAudio,
  FileCode,
  FileImage,
  FileSpreadsheet,
  FileText,
  FileVideo,
  type LucideIcon,
} from 'lucide-react';

export function isImageURL(name: string): boolean {
  return /\.(png|jpg|jpeg|gif|webp|bmp|svg)(\?|$)/i.test(name);
}

export function isImageContentType(ct: string): boolean {
  return /^image\//i.test(ct);
}

export function isImageAttachment(contentType: string, filename = ''): boolean {
  return isImageContentType(contentType) || isImageURL(filename);
}

// HEIC/HEIF photos (what iPhones take) show in few browsers. The server keeps
// the file and makes a WebP copy to show, which the attachment's url serves
// once it exists: alongside its thumbnails. One without (too large to
// convert) is offered as a file.
export function isHeifAttachment(contentType: string, filename = ''): boolean {
  return /^image\/hei[cf]\b/i.test(contentType) || /\.hei[cf]$/i.test(filename);
}

// isShownAsImage reports whether an attachment's url shows as a picture.
export function isShownAsImage(contentType: string, thumbnailURL?: string): boolean {
  return isImageContentType(contentType) && (!isHeifAttachment(contentType) || !!thumbnailURL);
}

// The content type an upload declares: the browser's, or, when it has none
// (a HEIC on a system without the codec), the photo type its name says.
export function uploadContentType(file: File): string {
  if (file.type) return file.type;
  const heif = /\.(hei[cf])$/i.exec(file.name);
  return heif ? `image/${heif[1].toLowerCase()}` : 'application/octet-stream';
}

// Max display box for an inline image thumbnail — shared by the chat
// message list and the message-link preview card so a shared image renders
// at the same size in both.
export const THUMBNAIL_MAX_WIDTH = 320;
export const THUMBNAIL_MAX_HEIGHT = 288;

// Scales intrinsic image dimensions into the thumbnail box, never upscaling.
// Returns {} when the dimensions are unknown so the caller falls back to its
// CSS max-width/height caps.
export function scaleToThumbnail(width?: number, height?: number): { width?: number; height?: number } {
  if (!width || !height) return {};
  const scale = Math.min(1, THUMBNAIL_MAX_WIDTH / width, THUMBNAIL_MAX_HEIGHT / height);
  return { width: Math.round(width * scale), height: Math.round(height * scale) };
}

// Resolves a Lucide icon component for a given attachment. Falls back to
// the generic File glyph when nothing matches. The mapping checks the
// MIME type first (more reliable when present) then the extension —
// some uploads come through with `application/octet-stream` and only
// the filename hints at the kind.
export function iconForAttachment(contentType: string, filename = ''): LucideIcon {
  const ct = contentType.toLowerCase();
  if (ct.startsWith('image/')) return FileImage;
  if (ct.startsWith('video/')) return FileVideo;
  if (ct.startsWith('audio/')) return FileAudio;
  if (ct === 'application/pdf') return FileText;
  if (ct.includes('word') || ct.includes('msword')) return FileText;
  if (ct.includes('sheet') || ct.includes('excel') || ct === 'text/csv') return FileSpreadsheet;
  if (ct.includes('presentation') || ct.includes('powerpoint')) return FileImage;
  if (ct.includes('zip') || ct.includes('rar') || ct.includes('tar') || ct.includes('gzip') || ct.includes('7z')) {
    return FileArchive;
  }
  if (ct.startsWith('text/') || ct.includes('json') || ct.includes('xml')) return FileCode;

  const ext = (filename.match(/\.([^.]+)$/)?.[1] || '').toLowerCase();
  switch (ext) {
    case 'pdf':
      return FileText;
    case 'doc':
    case 'docx':
    case 'odt':
    case 'rtf':
      return FileText;
    case 'xls':
    case 'xlsx':
    case 'ods':
    case 'csv':
    case 'tsv':
      return FileSpreadsheet;
    case 'ppt':
    case 'pptx':
    case 'odp':
      return FileImage;
    case 'zip':
    case 'rar':
    case 'tar':
    case 'gz':
    case '7z':
      return FileArchive;
    case 'mp4':
    case 'mov':
    case 'avi':
    case 'mkv':
    case 'webm':
      return FileVideo;
    case 'mp3':
    case 'wav':
    case 'flac':
    case 'ogg':
    case 'm4a':
      return FileAudio;
    case 'json':
    case 'xml':
    case 'yaml':
    case 'yml':
    case 'js':
    case 'ts':
    case 'tsx':
    case 'jsx':
    case 'go':
    case 'py':
    case 'rb':
    case 'java':
    case 'c':
    case 'h':
    case 'cpp':
    case 'cs':
    case 'rs':
    case 'sh':
    case 'md':
      return FileCode;
  }
  return File;
}

// PDFs get an in-app preview; the extension covers uploads that arrived as
// `application/octet-stream`.
export function isPdfAttachment(contentType: string, filename = ''): boolean {
  return contentType.toLowerCase() === 'application/pdf' || /\.pdf$/i.test(filename);
}

// Sound the app plays itself (AudioPlayer). The extension covers uploads that
// arrived as `application/octet-stream`; one the browser can't play falls back
// to an ordinary file.
export function isAudioAttachment(contentType: string, filename = ''): boolean {
  return /^audio\//i.test(contentType) || /\.(mp3|m4a|wav|ogg|oga|opus|flac|aac)$/i.test(filename);
}

// MP4s and .mov movies play in-app. As with PDFs, the extension covers uploads that arrived
// as `application/octet-stream`; the server checks that a file claiming to be
// one, either way, really is.
export function isVideoAttachment(contentType: string, filename = ''): boolean {
  const type = contentType.toLowerCase();
  // A phone's .mov is QuickTime: it plays when the browser has its codec
  // (HEVC outside Safari may not), and falls back to the download card if not.
  return (
    type === 'video/mp4' || type === 'video/x-m4v' || type === 'video/quicktime' || /\.(mp4|m4v|mov)$/i.test(filename)
  );
}
