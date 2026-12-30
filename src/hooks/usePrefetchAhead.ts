import { useEffect } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useUserChannels } from '@/hooks/useChannels';
import { useUserConversations } from '@/hooks/useConversations';
import { watchChatMemory } from '@/lib/chat-memory';
import { mayPrefetch, prefetchLikelyNext, prefetchLink } from '@/lib/chat-prefetch';
import { preloadPage } from '@/lib/page-loaders';

// How long the mouse rests on a link before what it opens is loaded: longer
// than it takes to pass over it, well short of a click.
export const HOVER_INTENT_MS = 70;
// A finger resting this long is a tap or a hold; a scroll cancels it.
export const TOUCH_INTENT_MS = 40;
// The first screen settles before the likely next chats load behind it.
export const IDLE_PREFETCH_MS = 1000;
// The pages one click away on every screen.
const IDLE_PAGES = ['/threads', '/drafts', '/directory', '/activity'];

// Links are watched from the window, one listener for all of them: a hook in
// each sidebar row would run thousands of times for a large account.
function useLinkIntent() {
  const qc = useQueryClient();
  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | undefined;
    let aimed: HTMLAnchorElement | null = null;
    const forget = () => {
      clearTimeout(timer);
      aimed = null;
    };
    const load = (link: HTMLAnchorElement, delay: number) => {
      clearTimeout(timer);
      aimed = link;
      if (!mayPrefetch()) return;
      timer = setTimeout(() => prefetchLink(qc, link), delay);
    };
    const linkOf = (event: Event) =>
      event.target instanceof Element ? event.target.closest<HTMLAnchorElement>('a[href]') : null;
    const onOver = (event: PointerEvent) => {
      if (event.pointerType === 'touch') return;
      const link = linkOf(event);
      if (link === aimed) return;
      if (link) load(link, HOVER_INTENT_MS);
      else forget();
    };
    const onDown = (event: PointerEvent) => {
      const link = linkOf(event);
      if (link) load(link, event.pointerType === 'touch' ? TOUCH_INTENT_MS : 0);
    };
    window.addEventListener('pointerover', onOver, { passive: true });
    window.addEventListener('pointerdown', onDown, { passive: true });
    window.addEventListener('pointercancel', forget);
    return () => {
      forget();
      window.removeEventListener('pointerover', onOver);
      window.removeEventListener('pointerdown', onDown);
      window.removeEventListener('pointercancel', forget);
    };
  }, [qc]);
}

const isLoaded = () => true;

// Once per session, after the first screen: the chats the user will most
// likely open, and the code of the main pages.
function useIdlePrefetch() {
  const qc = useQueryClient();
  const channelsLoaded = useUserChannels({ select: isLoaded }).data === true;
  const conversationsLoaded = useUserConversations({ select: isLoaded }).data === true;
  const ready = channelsLoaded && conversationsLoaded;
  useEffect(() => {
    if (!ready) return;
    const timer = setTimeout(() => {
      if (!mayPrefetch()) return;
      IDLE_PAGES.forEach(preloadPage);
      void prefetchLikelyNext(qc);
    }, IDLE_PREFETCH_MS);
    return () => clearTimeout(timer);
  }, [qc, ready]);
}

// PrefetchAhead loads what the user is about to open, and lets go of what was
// left long ago. A component of its own so the lists it waits for never
// re-render the chat around it.
export function PrefetchAhead() {
  const qc = useQueryClient();
  useEffect(() => watchChatMemory(qc), [qc]);
  useLinkIntent();
  useIdlePrefetch();
  return null;
}
