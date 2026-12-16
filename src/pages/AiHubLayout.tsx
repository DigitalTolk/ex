import { useEffect, useRef } from 'react';
import { NavLink, Outlet, useLocation } from 'react-router-dom';
import { useWorkspaceSettings } from '@/hooks/useSettings';
import { visibleAiHubTabs } from '@/lib/ai-hub';

// AiHubLayout is the pathless layout route behind the sidebar's single
// "Agents" entry: a tab strip for the agent-feature pages (Agents, Skills,
// Schedules, Connectors, and Runners once an admin turns it on) above
// whichever page the URL names. The pages themselves and
// their routes are untouched, so /skills and /connectors deep links, the
// permalinks in chat and the connector callback flows all keep working — the
// sidebar just stops listing them one by one.
export default function AiHubLayout() {
  const { data: settings } = useWorkspaceSettings();
  const tabs = visibleAiHubTabs(settings?.runnersInApp === true);
  const { pathname } = useLocation();
  const stripRef = useRef<HTMLElement>(null);
  // On a phone the strip is wider than the screen: keep the open tab in view
  // (Projects, say, starts off the right edge).
  // No tab is open on /runners while its switch is off; jsdom has no
  // scrollIntoView at all.
  useEffect(() => {
    const strip = stripRef.current as HTMLElement;
    strip.querySelector('[aria-current="page"]')?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' });
  }, [pathname, tabs.length]);
  return (
    <div className="flex min-h-0 flex-1 flex-col" data-testid="ai-hub">
      {/* The line under the tabs is an inset shadow, not a border: the strip
          scrolls, and a tab pulled down over a border (-mb-px) stuck out of
          it, so the strip scrolled a pixel and cut the open tab's underline. */}
      <nav
        ref={stripRef}
        aria-label="AI sections"
        className="mx-auto flex w-full max-w-4xl shrink-0 gap-1 overflow-x-auto px-4 pt-2 shadow-[inset_0_-1px_0_var(--color-border)] sm:px-6"
      >
        {tabs.map(({ to, label, Icon }) => (
          <NavLink
            key={to}
            to={to}
            className={({ isActive }) =>
              `inline-flex items-center gap-1.5 whitespace-nowrap border-b-2 px-3 py-2 text-sm transition-colors ${
                isActive
                  ? 'border-primary font-semibold text-foreground'
                  : 'border-transparent text-muted-foreground hover:border-border hover:text-foreground'
              }`
            }
          >
            <Icon className="h-4 w-4 shrink-0" aria-hidden="true" />
            {label}
          </NavLink>
        ))}
      </nav>
      <Outlet />
    </div>
  );
}
