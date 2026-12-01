import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import ProjectsPage from '@/pages/ProjectsPage';
import type { ProjectSource, ProjectSummary } from '@/hooks/useProjects';

type ApiInit = { method?: string; body?: string };
const mockApiFetch = vi.fn<(path: string, init?: ApiInit) => Promise<unknown>>();
vi.mock('@/lib/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/api')>()),
  apiFetch: (path: string, init?: ApiInit) => mockApiFetch(path, init),
}));
const showToast = vi.hoisted(() => vi.fn());
vi.mock('@/lib/toast', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/toast')>()),
  showToast,
}));
// Only an admin may add a project; each test says who is signed in.
const mockUser = vi.hoisted(() => ({ current: null as { id: string; systemRole: string } | null }));
vi.mock('@/context/AuthContext', () => ({ useAuth: () => ({ user: mockUser.current }) }));

const NOW = Date.now();
const daysAgo = (d: number) => new Date(NOW - d * 86_400_000).toISOString();

function projects(): ProjectSummary[] {
  return [
    {
      key: 'acme', name: 'Acme', repos: [], createdBy: 'u-1', createdAt: daysAgo(10), updatedAt: daysAgo(1),
      description: 'Bookings for clients', screenCount: 1, oldestScreenAt: daysAgo(2),
    },
    {
      key: 'beta', name: 'Beta', repos: [], createdBy: 'u-1', createdAt: daysAgo(10), updatedAt: daysAgo(1),
      appURL: 'https://beta.example.com', screenCount: 3, oldestScreenAt: daysAgo(200),
    },
    { key: 'gamma', name: 'Gamma', repos: [], createdBy: 'u-1', createdAt: daysAgo(10), updatedAt: daysAgo(1), screenCount: 0 },
  ];
}

function renderPage() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={['/projects']}>
        <Routes>
          <Route path="/projects" element={<ProjectsPage />} />
          <Route path="/projects/:key" element={<div data-testid="detail-route" />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  mockApiFetch.mockReset();
  showToast.mockReset();
  mockUser.current = { id: 'u-admin', systemRole: 'admin' };
});

describe('ProjectsPage', () => {
  it('lists projects with screen counts and freshness', async () => {
    mockApiFetch.mockImplementation(async (path) => (path === '/api/v1/projects' ? { projects: projects() } : {}));
    renderPage();
    expect(screen.getByTestId('projects-loading')).toBeInTheDocument();
    const acme = await screen.findByTestId('project-row-acme');
    expect(acme).toHaveAttribute('href', '/projects/acme');
    expect(acme).toHaveTextContent('Bookings for clients');
    expect(acme).toHaveTextContent('1 screen');
    expect(acme).toHaveTextContent('Oldest 2 days ago');
    const beta = screen.getByTestId('project-row-beta');
    expect(beta).toHaveTextContent('https://beta.example.com');
    expect(beta).toHaveTextContent('3 screens');
    expect(beta).toHaveTextContent('Oldest may be outdated');
    const gamma = screen.getByTestId('project-row-gamma');
    expect(gamma).toHaveTextContent('No description yet');
    expect(gamma).not.toHaveTextContent('Oldest');
  });

  it('shows the empty state', async () => {
    mockApiFetch.mockResolvedValue({ projects: null });
    renderPage();
    expect(await screen.findByTestId('projects-empty')).toBeInTheDocument();
  });

  it('creates a project and opens it', async () => {
    const posted: unknown[] = [];
    mockApiFetch.mockImplementation(async (path, init) => {
      if (init?.method === 'POST' && path === '/api/v1/projects') {
        posted.push(JSON.parse(init.body!));
        return { project: { key: 'booking-portal' } };
      }
      return { projects: [] };
    });
    renderPage();
    fireEvent.click(await screen.findByRole('button', { name: 'New project' }));
    expect(screen.queryByTestId('projects-empty')).not.toBeInTheDocument();
    const create = screen.getByRole('button', { name: 'Create project' });
    expect(create).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Product name'), { target: { value: ' Booking Portal ' } });
    fireEvent.change(screen.getByLabelText('App link'), { target: { value: 'https://bp.example.com ' } });
    fireEvent.change(screen.getByLabelText('What it is and who uses it'), { target: { value: 'Bookings' } });
    fireEvent.click(create);
    expect(await screen.findByTestId('detail-route')).toBeInTheDocument();
    expect(posted).toEqual([{ name: 'Booking Portal', appURL: 'https://bp.example.com', description: 'Bookings' }]);
  });

  it('shows why a create failed and can cancel', async () => {
    mockApiFetch.mockImplementation(async (_path, init) => {
      if (init?.method === 'POST') throw new Error('project "acme" already exists');
      return { projects: [] };
    });
    renderPage();
    fireEvent.click(await screen.findByRole('button', { name: 'New project' }));
    fireEvent.change(screen.getByLabelText('Product name'), { target: { value: 'Acme' } });
    fireEvent.click(screen.getByRole('button', { name: 'Create project' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('already exists');
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    await waitFor(() => expect(screen.queryByTestId('project-create-form')).not.toBeInTheDocument());
  });

  it('reports a non-Error create failure without a message', async () => {
    mockApiFetch.mockImplementation(async (_path, init) => {
      if (init?.method === 'POST') throw 'boom';
      return { projects: [] };
    });
    renderPage();
    fireEvent.click(await screen.findByRole('button', { name: 'New project' }));
    fireEvent.change(screen.getByLabelText('Product name'), { target: { value: 'Acme' } });
    fireEvent.click(screen.getByRole('button', { name: 'Create project' }));
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't create the project.");
  });

  it('shows Creating… while the create is in flight', async () => {
    let release!: () => void;
    mockApiFetch.mockImplementation(async (_path, init) => {
      if (init?.method === 'POST') {
        await new Promise<void>((r) => (release = r));
        return { project: { key: 'x' } };
      }
      return { projects: [] };
    });
    renderPage();
    fireEvent.click(await screen.findByRole('button', { name: 'New project' }));
    fireEvent.change(screen.getByLabelText('Product name'), { target: { value: 'X' } });
    fireEvent.click(screen.getByRole('button', { name: 'Create project' }));
    expect(await screen.findByRole('button', { name: 'Creating…' })).toBeDisabled();
    release();
    expect(await screen.findByTestId('detail-route')).toBeInTheDocument();
  });
});

describe('ProjectsPage: who may add a project', () => {
  it('offers no New project button to a member', async () => {
    mockUser.current = { id: 'u-member', systemRole: 'member' };
    mockApiFetch.mockImplementation(async (path) => (path === '/api/v1/projects' ? { projects: projects() } : {}));
    renderPage();
    expect(await screen.findByTestId('project-row-acme')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'New project' })).not.toBeInTheDocument();
    expect(screen.queryByTestId('project-create-form')).not.toBeInTheDocument();
  });

  it('offers no New project button while nobody is signed in', async () => {
    mockUser.current = null;
    mockApiFetch.mockResolvedValue({ projects: [] });
    renderPage();
    expect(await screen.findByTestId('projects-empty')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'New project' })).not.toBeInTheDocument();
  });

  it('offers an admin the New project button, which opens the create form', async () => {
    mockApiFetch.mockImplementation(async (path) => (path === '/api/v1/projects' ? { projects: projects() } : {}));
    renderPage();
    expect(await screen.findByTestId('project-row-acme')).toBeInTheDocument();
    // The button waits for the source answer: projects are ex's own here.
    fireEvent.click(await screen.findByRole('button', { name: 'New project' }));
    expect(screen.getByTestId('project-create-form')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'New project' })).not.toBeInTheDocument();
  });
});

describe('ProjectsPage: projects from CliffHub', () => {
  const minutesAgo = (m: number) => new Date(Date.now() - m * 60_000).toISOString();

  // serve answers the list and the sync status; sync stands in for the POST.
  function serve(source: () => ProjectSource | null, list: () => ProjectSummary[], sync: () => Promise<unknown>) {
    mockApiFetch.mockImplementation(async (path, init) => {
      if (path === '/api/v1/project-source/sync' && init?.method === 'POST') return sync();
      if (path === '/api/v1/project-source') return { source: source() };
      if (path === '/api/v1/projects') return { projects: list() };
      throw new Error(`unexpected ${path}`);
    });
  }

  it('says when CliffHub last synced, syncs now, and shows the refreshed status and list', async () => {
    let source: ProjectSource = { provider: 'cliffhub', newURL: 'https://cliffhub.example.com/systems/new', lastSyncAt: minutesAgo(5) };
    let list = projects().slice(0, 1);
    let release!: () => void;
    serve(
      () => source,
      () => list,
      async () => {
        await new Promise<void>((r) => (release = r));
        source = { ...source, lastSyncAt: new Date().toISOString() };
        list = projects().slice(0, 2);
        return { result: {} };
      },
    );
    renderPage();
    const bar = await screen.findByTestId('project-source');
    expect(bar).toHaveTextContent('Projects are CliffHub systems, added and removed there.');
    expect(await within(bar).findByText('Synced 5 minutes ago')).toBeInTheDocument();
    expect(within(bar).getByRole('link', { name: /Open CliffHub/ })).toHaveAttribute(
      'href',
      'https://cliffhub.example.com/systems/new',
    );
    expect(await screen.findByTestId('project-row-acme')).toBeInTheDocument();
    expect(screen.queryByTestId('project-row-beta')).not.toBeInTheDocument();

    fireEvent.click(within(bar).getByRole('button', { name: 'Sync now' }));
    expect(await within(bar).findByRole('button', { name: 'Syncing…' })).toBeDisabled();
    expect(mockApiFetch).toHaveBeenCalledWith('/api/v1/project-source/sync', { method: 'POST' });
    release();

    expect(await within(bar).findByText('Synced just now')).toBeInTheDocument();
    expect(await screen.findByTestId('project-row-beta')).toBeInTheDocument();
    expect(within(bar).getByRole('button', { name: 'Sync now' })).toBeEnabled();
    expect(showToast).not.toHaveBeenCalled();
  });

  it('shows why the last sync failed instead of when it ran', async () => {
    serve(
      () => ({ provider: 'cliffhub', lastSyncAt: minutesAgo(5), lastError: 'CliffHub answered 502' }),
      () => [],
      async () => ({ result: {} }),
    );
    renderPage();
    const bar = await screen.findByTestId('project-source');
    expect(await within(bar).findByRole('alert')).toHaveTextContent('Last sync failed: CliffHub answered 502');
    expect(bar).not.toHaveTextContent('Synced');
    expect(within(bar).queryByRole('link', { name: /Open CliffHub/ })).not.toBeInTheDocument();
  });

  it('toasts a sync that fails, with or without a message', async () => {
    let failure: unknown = new Error('a sync is already running');
    serve(
      () => ({ provider: 'cliffhub', lastSyncAt: minutesAgo(5) }),
      () => [],
      async () => {
        throw failure;
      },
    );
    renderPage();
    const bar = await screen.findByTestId('project-source');
    fireEvent.click(within(bar).getByRole('button', { name: 'Sync now' }));
    await waitFor(() => expect(showToast).toHaveBeenCalledWith('a sync is already running'));
    expect(await within(bar).findByRole('button', { name: 'Sync now' })).toBeEnabled();

    failure = 'odd';
    fireEvent.click(within(bar).getByRole('button', { name: 'Sync now' }));
    await waitFor(() => expect(showToast).toHaveBeenCalledWith('Sync failed'));
    expect(within(bar).getByText('Synced 5 minutes ago')).toBeInTheDocument();
  });

  it('shows the bar before the first sync, without a link that is not plain http(s)', async () => {
    serve(
      () => ({ provider: 'cliffhub', newURL: 'javascript:alert(1)' }),
      () => [],
      async () => ({ result: {} }),
    );
    renderPage();
    const bar = await screen.findByTestId('project-source');
    expect(await screen.findByTestId('projects-empty')).toHaveTextContent(
      'No projects yet. Add a system with a project type in CliffHub and it shows up here.',
    );
    expect(bar).not.toHaveTextContent('Synced');
    expect(within(bar).queryByRole('alert')).not.toBeInTheDocument();
    expect(within(bar).queryByRole('link')).not.toBeInTheDocument();
    expect(within(bar).getByRole('button', { name: 'Sync now' })).toBeEnabled();
  });

  it('offers even an admin no way to add a project: they are added in CliffHub', async () => {
    serve(
      () => ({ provider: 'cliffhub', newURL: 'https://cliffhub.example.com/systems', lastSyncAt: minutesAgo(5) }),
      () => projects(),
      async () => ({ result: {} }),
    );
    renderPage();
    const bar = await screen.findByTestId('project-source');
    expect(await screen.findByTestId('project-row-acme')).toBeInTheDocument();
    expect(within(bar).getByRole('link', { name: /Open CliffHub/ })).toHaveAttribute('href', 'https://cliffhub.example.com/systems');
    expect(screen.queryByRole('button', { name: 'New project' })).not.toBeInTheDocument();
    expect(screen.queryByTestId('project-create-form')).not.toBeInTheDocument();
  });

  it('shows no bar when projects are ex\'s own', async () => {
    // The list waits for the source answer, so once rows show, the null source has landed too.
    let sourceServed!: () => void;
    const served = new Promise<void>((r) => (sourceServed = r));
    mockApiFetch.mockImplementation(async (path) => {
      if (path === '/api/v1/project-source') {
        sourceServed();
        return { source: null };
      }
      await served;
      return { projects: projects() };
    });
    renderPage();
    expect(await screen.findByTestId('project-row-acme')).toBeInTheDocument();
    expect(screen.queryByTestId('project-source')).not.toBeInTheDocument();
  });
});
