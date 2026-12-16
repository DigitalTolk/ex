// The banner tones, shared by Banner and the banners that lay themselves out.
export type BannerTone = 'info' | 'warn';

export const TONE_CLASSES: Record<BannerTone, string> = {
  info: 'border-sky-300 bg-sky-100 text-sky-900 dark:border-sky-500/40 dark:bg-sky-500/15 dark:text-sky-100',
  warn: 'border-amber-300 bg-amber-100 text-amber-900 dark:border-amber-500/40 dark:bg-amber-500/15 dark:text-amber-100',
};
