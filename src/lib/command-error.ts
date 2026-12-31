import { ApiError } from '@/lib/api';

// commandDenialMessage extracts a server-authored, user-facing denial from a
// failed slash-command run (the backend marks those with a structured error
// message, e.g. "guests can't start Teams meetings"). Anything else — network
// failures, generic 500s — returns null and the caller shows the retry text.
export function commandDenialMessage(err: unknown): string | null {
  if (!(err instanceof ApiError)) return null;
  const payload = err.payload as { error?: { message?: unknown } } | undefined;
  const message = payload?.error?.message;
  return typeof message === 'string' && message !== '' ? message : null;
}
