// The loading screen in index.html covers the app from the first byte of HTML
// until there is something to show. React used to replace it on its first
// render with a loading screen of its own, and a phone then with another:
// three different screens in a row for one wait. Now it stays until no part
// of the app is still loading its first screen; those hold it (holdBootSplash)
// and keep their own look underneath for a wait it doesn't cover.

// It never covers the app longer than this after React has started: the
// screens beneath say what is wrong by then, and offer a way out.
export const BOOT_SPLASH_MAX_MS = 5_000;

const holds = new Set<object>();
let started = false;

function removeBootSplash(): void {
  document.getElementById('boot-splash')?.remove();
}

function removeWhenFree(): void {
  if (started && holds.size === 0) removeBootSplash();
}

// holdBootSplash keeps the splash up; the returned release lets go. One
// loading screen giving way to the next releases and holds in the same
// commit, so the check waits for that to finish.
export function holdBootSplash(): () => void {
  const hold = {};
  holds.add(hold);
  return () => {
    holds.delete(hold);
    queueMicrotask(removeWhenFree);
  };
}

// startBootSplashExit runs on React's first commit.
export function startBootSplashExit(): () => void {
  started = true;
  removeWhenFree();
  const cap = setTimeout(removeBootSplash, BOOT_SPLASH_MAX_MS);
  return () => clearTimeout(cap);
}
