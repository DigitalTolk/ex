// The code of each page that is loaded on its first visit. App renders them
// (React.lazy) and links load them ahead (preloadPage), through the same
// import, so a page opened after a hover is already there.
export const pageLoaders = {
  directory: () => import('@/pages/DirectoriesPage'),
  threads: () => import('@/pages/ThreadsPage'),
  drafts: () => import('@/pages/DraftsPage'),
  activity: () => import('@/pages/ActivityPage'),
  search: () => import('@/pages/SearchResultsPage'),
  agents: () => import('@/pages/AgentsPage'),
  skills: () => import('@/pages/SkillsPage'),
  connectors: () => import('@/pages/ConnectorsPage'),
  schedules: () => import('@/pages/SchedulesPage'),
  projects: () => import('@/pages/ProjectsPage'),
  runners: () => import('@/pages/RunnersPage'),
};

// preloadPage loads the code of the page a path opens, if it has its own. A
// failure is left to the visit itself, which has an error screen to show it.
export function preloadPage(pathname: string): void {
  const page = pathname.split('/')[1];
  if (!Object.hasOwn(pageLoaders, page)) return;
  void pageLoaders[page as keyof typeof pageLoaders]().catch(() => undefined);
}
