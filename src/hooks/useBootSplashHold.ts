import { useLayoutEffect } from 'react';
import { holdBootSplash } from '@/lib/boot-splash';

// useBootSplashHold keeps the page's first loading screen up while the
// calling loading state is mounted (lib/boot-splash).
export function useBootSplashHold(): void {
  useLayoutEffect(() => holdBootSplash(), []);
}
