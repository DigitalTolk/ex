import { useLayoutEffect, useRef } from 'react';
import { Skeleton } from '@/components/ui/skeleton';

// Tailwind's animate-pulse cycle.
const SKELETON_PULSE_MS = 2000;

// MessageSkeletons pulse in step with any set shown before them (the delay puts each
// set at the same point of the shared cycle), so handing over from the
// loading set to the one covering the list never restarts the pulse.
export function MessageSkeletons() {
  const ref = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    ref.current?.style.setProperty('--pulse-delay', `-${Math.round(performance.now() % SKELETON_PULSE_MS)}ms`);
  }, []);
  return (
    <div ref={ref} className="flex-1 p-4 space-y-4 [&_[data-slot=skeleton]]:[animation-delay:var(--pulse-delay)]">
      {Array.from({ length: 5 }).map((_, i) => (
        <div key={i} className="flex items-start gap-3">
          <Skeleton className="h-9 w-9 rounded-full" />
          <div className="space-y-2">
            <Skeleton className="h-4 w-24" />
            <Skeleton className="h-4 w-64" />
          </div>
        </div>
      ))}
    </div>
  );
}
