import { describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-react';
import type { ReactNode } from 'react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import AdminLayout from '@/pages/AdminLayout';
import AiHubLayout from '@/pages/AiHubLayout';
import ProjectDetailPage from '@/pages/ProjectDetailPage';
import SearchResultsPage from '@/pages/SearchResultsPage';

// The underlined tab strips that scroll sideways. A strip that scrolls one
// way scrolls the other too, so a tab pulled down over the strip's bottom
// line (`-mb-px`) stuck out of it: the strip scrolled a pixel up and down
// under the wheel (the scrollbar showed or flashed) and cut the bottom pixel
// off the open tab's underline. The open tab's underline sits on the line,
// as on the strips that don't scroll (Drafts, Directory).

vi.mock('@/context/AuthContext', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/context/AuthContext')>()),
  useAuth: () => ({ user: { id: 'u-1', systemRole: 'admin' } }),
}));

vi.mock('@/hooks/useSettings', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/hooks/useSettings')>()),
  useWorkspaceSettings: () => ({ data: { runnersInApp: true } }),
}));

vi.mock('@/components/projects/ScreensTab', () => ({ ScreensTab: () => <div /> }));

vi.mock('@/lib/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/api')>()),
  apiFetch: async (path: string) => {
    if (path === '/api/v1/projects/acme') {
      return {
        canManage: true,
        canEdit: true,
        screens: [],
        project: {
          key: 'acme',
          name: 'Acme',
          repos: [],
          createdBy: 'u-1',
          createdAt: '2026-10-01T00:00:00Z',
          updatedAt: '2026-10-01T00:00:00Z',
        },
      };
    }
    if (path.startsWith('/api/v1/search/')) return { total: 0, hits: [] };
    return [];
  },
}));

function renderAt(path: string, routes: ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>{routes}</Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

async function expectStripSettled(strip: HTMLElement, open: HTMLElement) {
  await expect.element(open).toBeVisible();
  expect(strip.scrollHeight).toBe(strip.clientHeight);
  // Where the tabs are underlined, the open tab's whole underline is on the
  // strip's bottom line.
  if (getComputedStyle(open).borderBottomWidth === '2px') {
    expect(open.getBoundingClientRect().bottom).toBe(strip.getBoundingClientRect().bottom);
  }
}

describe('underlined tab strips that scroll sideways', () => {
  it('admin', async () => {
    const screen = await renderAt(
      '/admin',
      <Route path="/admin" element={<AdminLayout />}>
        <Route index element={<p>page</p>} />
      </Route>,
    );
    const strip = screen.getByRole('navigation', { name: 'Admin sections' }).element() as HTMLElement;
    await expectStripSettled(strip, strip.querySelector('[aria-current="page"]') as HTMLElement);
  });

  it('agents', async () => {
    const screen = await renderAt(
      '/agents',
      <Route element={<AiHubLayout />}>
        <Route path="/agents" element={<p>page</p>} />
      </Route>,
    );
    const strip = screen.getByRole('navigation', { name: 'AI sections' }).element() as HTMLElement;
    await expectStripSettled(strip, strip.querySelector('[aria-current="page"]') as HTMLElement);
  });

  it('project', async () => {
    const screen = await renderAt('/projects/acme', <Route path="/projects/:key" element={<ProjectDetailPage />} />);
    const strip = screen.getByRole('tablist', { name: 'Project sections' });
    await expect.element(strip).toBeVisible();
    const el = strip.element() as HTMLElement;
    await expectStripSettled(el, el.querySelector('[aria-selected="true"]') as HTMLElement);
  });

  it('search results', async () => {
    const screen = await renderAt('/search?q=engineering', <Route path="/search" element={<SearchResultsPage />} />);
    const open = screen.getByRole('tab', { name: /^All/ });
    await expect.element(open).toBeVisible();
    const el = open.element().closest('[role="tablist"]') as HTMLElement;
    await expectStripSettled(el, open.element() as HTMLElement);
  });
});
