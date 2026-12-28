import { create } from 'zustand';
import { createJSONStorage, persist } from 'zustand/middleware';
import { readString, removeKey, writeString } from '@/lib/storage';
import type { ScheduledMessage } from '@/types';

// Which scheduled messages the phone composer's strip was closed over, kept on
// the device. By message rather than by chat, so a newly scheduled one brings
// the strip back, and so does one that has since failed to send.
export const SCHEDULED_STRIP_STORAGE_KEY = 'composer.scheduledStripClosed';

// Sent and deleted messages leave their keys behind: only the latest are kept.
const MAX_CLOSED = 200;

export const useScheduledStripStore = create<{ closed: string[] }>()(
  persist(() => ({ closed: [] as string[] }), {
    name: SCHEDULED_STRIP_STORAGE_KEY,
    storage: createJSONStorage(() => ({ getItem: readString, setItem: writeString, removeItem: removeKey })),
  }),
);

const keyOf = (m: ScheduledMessage) => `${m.id}:${m.state}`;

export function closeScheduledStrip(messages: ScheduledMessage[]): void {
  const keys = messages.map(keyOf);
  useScheduledStripStore.setState((s) => ({
    closed: [...s.closed.filter((k) => !keys.includes(k)), ...keys].slice(-MAX_CLOSED),
  }));
}

// Closed while every one of these messages was there when it was closed.
export function useScheduledStripClosed(messages: ScheduledMessage[]): boolean {
  return useScheduledStripStore((s) => messages.every((m) => s.closed.includes(keyOf(m))));
}
