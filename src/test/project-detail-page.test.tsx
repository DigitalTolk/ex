import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, renderHook, screen, fireEvent, waitFor, within } from '@testing-library/react';
import type { ReactNode } from 'react';
import { useProject } from '@/hooks/useProjects';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import ProjectDetailPage from '@/pages/ProjectDetailPage';
import type { ProjectDetail } from '@/hooks/useProjects';
import { DESIGN_NOTES_TEMPLATE } from '@/lib/project-screens';

type ApiInit = { method?: string; body?: string };
const mockApiFetch = vi.fn<(path: string, init?: ApiInit) => Promise<unknown>>();
vi.mock('@/lib/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/api')>()),
  apiFetch: (path: string, init?: ApiInit) => mockApiFetch(path, init),
}));
const showToast = vi.hoisted(() => vi.fn());
vi.mock('@/lib/toast', () => ({ showToast }));
vi.mock('@/components/projects/ScreensTab', () => ({
  ScreensTab: ({ projectKey, screens, readOnly }: { projectKey: string; screens: unknown[]; readOnly?: boolean }) => (
    <div data-testid="screens-tab" data-read-only={String(readOnly)}>
      {projectKey}:{screens.length}
    </div>
  ),
}));

function detail(over: Partial<ProjectDetail['project']> = {}, canManage = true, canEdit = true): ProjectDetail {
  return {
    canManage,
    canEdit,
    screens: [],
    project: {
      key: 'acme', name: 'Acme', repos: [{ path: 'grp/web', role: 'frontend' }], createdBy: 'u-1',
      createdAt: '2026-10-01T00:00:00Z', updatedAt: '2026-10-01T00:00:00Z', ...over,
    },
  };
}

let current: ProjectDetail;
let patches: unknown[];
let failPatch: unknown;

function install() {
  patches = [];
  failPatch = undefined;
  mockApiFetch.mockImplementation(async (path, init) => {
    if (init?.method === 'PATCH') {
      if (failPatch) throw failPatch;
      const body = JSON.parse(init.body!);
      patches.push(body);
      current = { ...current, project: { ...current.project, ...body } };
      return { project: current.project };
    }
    if (init?.method === 'DELETE') {
      if (failPatch) throw failPatch;
      return {};
    }
    if (path === '/api/v1/projects/acme') return current;
    throw new Error('not found');
  });
}

function renderPage(key = 'acme') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[`/projects/${key}`]}>
        <Routes>
          <Route path="/projects" element={<div data-testid="list-route" />} />
          <Route path="/projects/:key" element={<ProjectDetailPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  mockApiFetch.mockReset();
  showToast.mockReset();
  current = detail();
  install();
});

describe('ProjectDetailPage', () => {
  it('loads, then shows the screens tab by default', async () => {
    renderPage();
    expect(screen.getByTestId('project-loading')).toBeInTheDocument();
    expect(await screen.findByTestId('screens-tab')).toHaveTextContent('acme:0');
    expect(screen.getByTestId('screens-tab')).toHaveAttribute('data-read-only', 'false');
    expect(screen.queryByTestId('project-read-only')).not.toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Acme' })).toBeInTheDocument();
    expect(screen.getByRole('tab', { name: /Screens/ })).toHaveAttribute('aria-selected', 'true');
    expect(screen.queryByRole('link', { name: /Open app/ })).not.toBeInTheDocument();
  });

  it('says so when the project does not exist', async () => {
    renderPage('ghost');
    expect(await screen.findByText(/doesn.t exist or was deleted/)).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Back to projects' })).toHaveAttribute('href', '/projects');
  });

  it('links the app and deletes the project after confirming', async () => {
    current = detail({ appURL: 'https://acme.example.com', description: 'Bookings' });
    renderPage();
    expect(await screen.findByRole('link', { name: /Open app/ })).toHaveAttribute('href', 'https://acme.example.com');
    expect(screen.getByText('Bookings')).toBeInTheDocument();
    fireEvent.click(screen.getByTestId('project-delete'));
    const dialog = await screen.findByRole('dialog');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Delete project' }));
    expect(await screen.findByTestId('list-route')).toBeInTheDocument();
  });

  it('does not link an app URL that is not plain http(s)', async () => {
    current = detail({ appURL: 'smb://attacker.example/share', description: 'Bookings' });
    renderPage();
    expect(await screen.findByText('Bookings')).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: /Open app/ })).not.toBeInTheDocument();
  });

  it('toasts a failed delete', async () => {
    renderPage();
    fireEvent.click(await screen.findByTestId('project-delete'));
    failPatch = new Error('nope');
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Delete project' }));
    await waitFor(() => expect(showToast).toHaveBeenCalledWith('nope'));
    failPatch = 'odd';
    fireEvent.click(screen.getByTestId('project-delete'));
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Delete project' }));
    await waitFor(() => expect(showToast).toHaveBeenCalledWith('Delete failed'));
  });

  it('hides delete from members who cannot manage', async () => {
    current = detail({}, false);
    renderPage();
    await screen.findByTestId('screens-tab');
    expect(screen.queryByTestId('project-delete')).not.toBeInTheDocument();
    // Editing is a separate right: a member who may edit sees no read-only notice.
    expect(screen.queryByTestId('project-read-only')).not.toBeInTheDocument();
    expect(screen.getByTestId('screens-tab')).toHaveAttribute('data-read-only', 'false');
  });

  it('edits design notes starting from the template', async () => {
    renderPage();
    fireEvent.click(await screen.findByRole('tab', { name: 'Design notes' }));
    const notes = screen.getByRole('textbox', { name: 'Design notes' }) as HTMLTextAreaElement;
    expect(notes.value).toBe(DESIGN_NOTES_TEMPLATE);
    const save = screen.getByRole('button', { name: 'Save' });
    expect(save).toBeDisabled();
    fireEvent.change(notes, { target: { value: 'Font: Inter' } });
    fireEvent.click(save);
    await waitFor(() => expect(patches).toEqual([{ designNotes: 'Font: Inter' }]));
    expect(showToast).toHaveBeenCalledWith('Design notes saved', 'success');
  });

  it('shows saved notes and a failed save', async () => {
    current = detail({ designNotes: 'Radius 8' });
    renderPage();
    fireEvent.click(await screen.findByRole('tab', { name: 'Design notes' }));
    const notes = screen.getByRole('textbox', { name: 'Design notes' }) as HTMLTextAreaElement;
    expect(notes.value).toBe('Radius 8');
    failPatch = new Error('too long');
    fireEvent.change(notes, { target: { value: 'Radius 6' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Save failed: too long.');
  });

  it('edits the overview: name, link, description and links', async () => {
    renderPage();
    fireEvent.click(await screen.findByRole('tab', { name: 'Overview' }));
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Product name'), { target: { value: 'Acme 2' } });
    fireEvent.change(screen.getByLabelText('App link'), { target: { value: 'https://a.example.com' } });
    fireEvent.change(screen.getByLabelText('What it is and who uses it'), { target: { value: 'Desc' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add link' }));
    fireEvent.click(screen.getByRole('button', { name: 'Add link' }));
    fireEvent.change(screen.getByLabelText('Link 1 label'), { target: { value: 'Figma' } });
    fireEvent.change(screen.getByLabelText('Link 1 URL'), { target: { value: 'https://figma.example.com' } });
    fireEvent.change(screen.getByLabelText('Link 2 label'), { target: { value: 'Empty' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() =>
      expect(patches).toEqual([
        {
          appURL: 'https://a.example.com',
          description: 'Desc',
          instructions: '',
          links: [{ label: 'Figma', url: 'https://figma.example.com' }],
          name: 'Acme 2',
        },
      ]),
    );
    expect(showToast).toHaveBeenCalledWith('Project saved', 'success');
  });

  it('removes links and leaves the name alone for members', async () => {
    current = detail({ links: [{ label: 'A', url: 'https://a.example.com' }, { label: 'B', url: 'https://b.example.com' }] }, false);
    renderPage();
    fireEvent.click(await screen.findByRole('tab', { name: 'Overview' }));
    expect(screen.getByLabelText('Product name')).toBeDisabled();
    expect(screen.getByText(/Only the project.s creator or an admin can rename it/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Remove link 1' }));
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() =>
      expect(patches).toEqual([
        { appURL: '', description: '', instructions: '', links: [{ label: 'B', url: 'https://b.example.com' }] },
      ]),
    );
  });

  it('caps links at ten', async () => {
    current = detail({ links: Array.from({ length: 10 }, (_, i) => ({ label: `L${i}`, url: `https://${i}.example.com` })) });
    renderPage();
    fireEvent.click(await screen.findByRole('tab', { name: 'Overview' }));
    expect(screen.queryByRole('button', { name: 'Add link' })).not.toBeInTheDocument();
  });

  it('edits repos for managers', async () => {
    renderPage();
    fireEvent.click(await screen.findByRole('tab', { name: 'Repos' }));
    fireEvent.click(screen.getByRole('button', { name: 'Add repo' }));
    fireEvent.change(screen.getByLabelText('Repo 1 role'), { target: { value: 'backend' } });
    fireEvent.change(screen.getByLabelText('Repo 2 path'), { target: { value: 'grp/api' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add repo' }));
    fireEvent.click(screen.getByRole('button', { name: 'Remove repo 3' }));
    fireEvent.click(screen.getByRole('button', { name: 'Add repo' }));
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() =>
      expect(patches).toEqual([
        { repos: [{ path: 'grp/web', role: 'backend' }, { path: 'grp/api', role: 'frontend' }] },
      ]),
    );
    expect(showToast).toHaveBeenCalledWith('Repos saved', 'success');
  });

  it('edits repos for a member who may edit but not manage', async () => {
    current = detail({}, false);
    renderPage();
    fireEvent.click(await screen.findByRole('tab', { name: 'Repos' }));
    fireEvent.change(screen.getByLabelText('Repo 1 role'), { target: { value: 'mobile' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(patches).toEqual([{ repos: [{ path: 'grp/web', role: 'mobile' }] }]));
  });

  it('shows repos read-only to readers without edit rights, including none', async () => {
    current = detail({}, false, false);
    const { unmount } = renderPage();
    fireEvent.click(await screen.findByRole('tab', { name: 'Repos' }));
    expect(screen.getByText('grp/web')).toBeInTheDocument();
    expect(screen.getByText(/Only the project.s creator or an admin can change them/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Add repo' })).not.toBeInTheDocument();
    unmount();
    current = detail({ repos: undefined as unknown as [] }, false, false);
    renderPage();
    fireEvent.click(await screen.findByRole('tab', { name: 'Repos' }));
    expect(screen.getByText(/No repos yet/)).toBeInTheDocument();
  });

  it('reports a failed save without a message for non-Error failures', async () => {
    renderPage();
    fireEvent.click(await screen.findByRole('tab', { name: 'Repos' }));
    failPatch = 'odd';
    fireEvent.click(screen.getByRole('button', { name: 'Add repo' }));
    fireEvent.change(screen.getByLabelText('Repo 2 path'), { target: { value: 'grp/x' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(/^Save failed\.$/);
  });

  it('shows Saving… while a save is in flight, and tolerates a missing screen list', async () => {
    current = { ...detail(), screens: undefined as unknown as [] };
    let release!: () => void;
    mockApiFetch.mockImplementation(async (path, init) => {
      if (init?.method === 'PATCH') {
        await new Promise<void>((r) => (release = r));
        return { project: current.project };
      }
      if (path === '/api/v1/projects/acme') return current;
      throw new Error('not found');
    });
    renderPage();
    expect(await screen.findByTestId('screens-tab')).toHaveTextContent('acme:0');
    fireEvent.click(screen.getByRole('tab', { name: 'Design notes' }));
    fireEvent.change(screen.getByRole('textbox', { name: 'Design notes' }), { target: { value: 'x' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByRole('button', { name: 'Saving…' })).toBeDisabled();
    release();
    expect(await screen.findByRole('button', { name: 'Save' })).toBeInTheDocument();
  });
});

describe('ProjectDetailPage: instructions for agents', () => {
  it('edits and saves the instructions of a project ex holds alone', async () => {
    current = detail({ instructions: 'Run: make dev' });
    renderPage();
    fireEvent.click(await screen.findByRole('tab', { name: 'Overview' }));
    const instructions = screen.getByLabelText('Instructions for agents') as HTMLTextAreaElement;
    expect(instructions.value).toBe('Run: make dev');
    const save = screen.getByRole('button', { name: 'Save' });
    expect(save).toBeDisabled();
    fireEvent.change(instructions, { target: { value: 'Run: make dev\nTest: make check' } });
    expect(save).toBeEnabled();
    fireEvent.click(save);
    await waitFor(() =>
      expect(patches).toEqual([
        { appURL: '', description: '', instructions: 'Run: make dev\nTest: make check', links: [] },
      ]),
    );
    expect(showToast).toHaveBeenCalledWith('Project saved', 'success');
    // The refetched project holds the new text, so nothing is left to save.
    await waitFor(() => expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled());
  });
});

describe('ProjectDetailPage: a project linked to CliffHub', () => {
  const EDIT_URL = 'https://cliffhub.example.com/systems/sys-1';
  // A read-only field is its label paragraph followed by its value.
  const fieldValue = (label: string) => screen.getByText(label, { selector: 'p' }).nextElementSibling;
  function linked(over: Partial<ProjectDetail['project']> = {}, canManage = true): ProjectDetail {
    return { ...detail({ systemID: 'sys-1', ...over }, canManage), editURL: EDIT_URL };
  }

  it('opens the project in CliffHub and offers no delete, even to a manager', async () => {
    current = linked();
    renderPage();
    expect(await screen.findByTestId('project-open-cliffhub')).toHaveAttribute('href', EDIT_URL);
    expect(screen.getByRole('link', { name: /Open in CliffHub/ })).toHaveAttribute('target', '_blank');
    expect(screen.queryByTestId('project-delete')).not.toBeInTheDocument();
  });

  it('shows design notes read-only while the theme stays editable', async () => {
    current = linked({ designNotes: 'Radius 8\nFont: Inter' });
    renderPage();
    fireEvent.click(await screen.findByRole('tab', { name: 'Design notes' }));
    const notice = screen.getByTestId('project-managed-in-cliffhub');
    expect(notice).toHaveTextContent('Design notes and the UI library are edited in CliffHub');
    expect(within(notice).getByRole('link', { name: /Edit in CliffHub/ })).toHaveAttribute('href', EDIT_URL);
    expect(screen.queryByRole('textbox', { name: 'Design notes' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument();
    expect(fieldValue('UI library')).toHaveTextContent('Not set');
    expect(fieldValue('Design notes')).toHaveTextContent('Radius 8 Font: Inter');

    // The stylesheet is ex's own, so a linked project can still set it.
    const theme = screen.getByTestId('theme-card');
    fireEvent.click(within(theme).getByRole('button', { name: 'Paste instead' }));
    fireEvent.change(within(theme).getByLabelText('Paste stylesheet'), { target: { value: ':root { --primary: red; }' } });
    fireEvent.click(within(theme).getByRole('button', { name: 'Save theme' }));
    await waitFor(() =>
      expect(patches).toEqual([{ themeCSS: ':root { --primary: red; }', themeFilename: 'pasted.css' }]),
    );
    expect(showToast).toHaveBeenCalledWith('Theme saved', 'success');
  });

  it('shows the UI library a linked project names', async () => {
    current = linked({ uiLibrary: 'shadcn/ui' });
    renderPage();
    fireEvent.click(await screen.findByRole('tab', { name: 'Design notes' }));
    expect(fieldValue('UI library')).toHaveTextContent('shadcn/ui');
    expect(fieldValue('Design notes')).toHaveTextContent('Not set');
  });

  it('shows the overview read-only, links and instructions included', async () => {
    current = linked({
      appURL: 'https://acme.example.com',
      description: 'Bookings for clients',
      links: [
        { label: 'Figma', url: 'https://figma.example.com/acme' },
        { label: '', url: 'https://storybook.example.com' },
      ],
      instructions: 'Run: make dev',
    });
    renderPage();
    fireEvent.click(await screen.findByRole('tab', { name: 'Overview' }));
    expect(screen.getByTestId('project-managed-in-cliffhub')).toHaveTextContent(
      "A project's name, app link, description, links and instructions are edited in CliffHub",
    );
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument();
    expect(fieldValue('Product name')).toHaveTextContent('Acme');
    expect(fieldValue('App link')).toHaveTextContent('https://acme.example.com');
    expect(fieldValue('What it is and who uses it')).toHaveTextContent('Bookings for clients');
    expect(screen.getByRole('link', { name: 'Figma' })).toHaveAttribute('href', 'https://figma.example.com/acme');
    // A link without a label shows its address.
    expect(screen.getByRole('link', { name: 'https://storybook.example.com' })).toHaveAttribute(
      'href',
      'https://storybook.example.com',
    );
    expect(fieldValue('Instructions for agents')).toHaveTextContent('Run: make dev');
  });

  it('says Not set for every overview field CliffHub left empty', async () => {
    current = linked();
    renderPage();
    fireEvent.click(await screen.findByRole('tab', { name: 'Overview' }));
    expect(fieldValue('Links')).toHaveTextContent('Not set');
    // App link, description, links and instructions.
    expect(screen.getAllByText('Not set')).toHaveLength(4);
  });

  it('shows repos read-only to a manager, with each known default branch', async () => {
    current = linked({
      repos: [
        { path: 'grp/web', role: 'frontend', defaultBranch: 'main' },
        { path: 'grp/api', role: 'backend' },
      ],
    });
    renderPage();
    fireEvent.click(await screen.findByRole('tab', { name: 'Repos' }));
    expect(screen.getByTestId('project-managed-in-cliffhub')).toHaveTextContent('Repos are edited in CliffHub');
    expect(screen.queryByText(/Only the project.s creator or an admin can change them/)).not.toBeInTheDocument();
    expect(screen.getByText('grp/web').nextElementSibling).toHaveTextContent('frontend · main');
    expect(screen.getByText('grp/api').nextElementSibling).toHaveTextContent(/^backend$/);
    expect(screen.queryByRole('button', { name: 'Add repo' })).not.toBeInTheDocument();
  });

  it('treats a CliffHub link that is not plain http(s) as no link at all', async () => {
    current = { ...detail(), editURL: 'javascript:alert(1)' };
    renderPage();
    expect(await screen.findByTestId('project-delete')).toBeInTheDocument();
    expect(screen.queryByTestId('project-open-cliffhub')).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('tab', { name: 'Overview' }));
    expect(screen.queryByTestId('project-managed-in-cliffhub')).not.toBeInTheDocument();
    expect(screen.getByLabelText('Instructions for agents')).toBeInTheDocument();
  });
});

describe('useProject', () => {
  it('stays idle without a key', () => {
    const qc = new QueryClient();
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
    const { result } = renderHook(() => useProject(undefined), { wrapper });
    expect(result.current.fetchStatus).toBe('idle');
    expect(mockApiFetch).not.toHaveBeenCalled();
  });
});
