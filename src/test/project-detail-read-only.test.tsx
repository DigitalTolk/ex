import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act, render, screen, fireEvent, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import ProjectDetailPage from '@/pages/ProjectDetailPage';
import type { ProjectDetail, ScreenView } from '@/hooks/useProjects';

// The whole project page as different readers see it, with the real screens
// tab and theme card: who may change a project decides what they are offered.

type ApiInit = { method?: string; body?: string };
const mockApiFetch = vi.fn<(path: string, init?: ApiInit) => Promise<unknown>>();
vi.mock('@/lib/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/api')>()),
  apiFetch: (path: string, init?: ApiInit) => mockApiFetch(path, init),
}));
const showToast = vi.hoisted(() => vi.fn());
vi.mock('@/lib/toast', () => ({ showToast }));
vi.mock('@/lib/project-screens', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/project-screens')>()),
  readImageSize: async () => ({ width: 1440, height: 900 }),
}));

const EDIT_URL = 'https://cliffhub.example.com/systems/sys-1';
const ACCESS_LIST =
  "You're not on this project's access list, so it's read-only for you. Ask whoever manages the project to add you.";
const CREATOR_OR_ADMIN = "Only the project's creator or an admin can change this project, so it's read-only for you.";

const screenView: ScreenView = {
  id: 's1', projectKey: 'acme', page: 'Home', description: 'Landing page', viewport: 'desktop', attachmentID: 'a1',
  uploadedBy: 'u-2', createdAt: new Date().toISOString(), updatedAt: new Date().toISOString(), imageURL: '/m/a1',
};

function detail(canEdit: boolean, linked: boolean): ProjectDetail {
  return {
    canManage: false,
    canEdit,
    screens: [screenView],
    ...(linked ? { editURL: EDIT_URL } : {}),
    theme: { filename: 'globals.css', size: 2048, variables: 12, summary: ':root\n  --a: 1', updatedBy: 'u-1', updatedAt: new Date().toISOString() },
    project: {
      key: 'acme', name: 'Acme', repos: [{ path: 'grp/web', role: 'frontend' }], createdBy: 'u-1',
      createdAt: '2026-10-01T00:00:00Z', updatedAt: '2026-10-01T00:00:00Z',
      ...(linked ? { systemID: 'sys-1' } : {}),
      designNotes: 'Radius 8', instructions: 'Run: make dev',
    },
  };
}

const realCreateObjectURL = URL.createObjectURL;
const realRevokeObjectURL = URL.revokeObjectURL;

let current: ProjectDetail;
let writes: { path: string; init?: ApiInit }[];

beforeEach(() => {
  writes = [];
  showToast.mockReset();
  mockApiFetch.mockReset();
  mockApiFetch.mockImplementation(async (path, init) => {
    if (path === '/api/v1/users/batch') return [{ id: 'u-2', displayName: 'Bob', email: 'b@example.com', systemRole: 'member' }];
    if (init?.method) {
      writes.push({ path, init });
      return {};
    }
    if (path === '/api/v1/projects/acme') return current;
    throw new Error('unexpected ' + path);
  });
  // Drafts preview through object URLs, which jsdom lacks. Only those two
  // statics are replaced: the page still parses links with the real URL.
  URL.createObjectURL = (f: Blob) => 'blob:' + (f as File).name;
  URL.revokeObjectURL = () => {};
});

afterEach(() => {
  URL.createObjectURL = realCreateObjectURL;
  URL.revokeObjectURL = realRevokeObjectURL;
});

function renderPage() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={['/projects/acme']}>
        <Routes>
          <Route path="/projects/:key" element={<ProjectDetailPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

// A read-only field is its label paragraph followed by its value.
const fieldValue = (label: string) => screen.getByText(label, { selector: 'p' }).nextElementSibling;

async function pasteScreenshot() {
  const paste = new Event('paste') as ClipboardEvent;
  Object.defineProperty(paste, 'clipboardData', { value: { files: [new File(['x'], 'pasted.png', { type: 'image/png' })] } });
  await act(async () => {
    window.dispatchEvent(paste);
  });
}

// expectScreensReadOnly checks the screens tab offers viewing only.
async function expectScreensReadOnly() {
  const card = await screen.findByTestId('screen-s1');
  expect(within(card).getByRole('button', { name: 'View Home (desktop)' })).toBeInTheDocument();
  expect(screen.queryByTestId('screens-dropzone')).not.toBeInTheDocument();
  expect(screen.queryByTestId('screens-file-input')).not.toBeInTheDocument();
  expect(within(card).queryByRole('button', { name: 'Edit labels' })).not.toBeInTheDocument();
  expect(within(card).queryByRole('button', { name: 'Replace screenshot' })).not.toBeInTheDocument();
  expect(within(card).queryByRole('button', { name: 'Delete screen' })).not.toBeInTheDocument();
  await pasteScreenshot();
  expect(screen.queryByTestId('screen-draft')).not.toBeInTheDocument();
}

// expectNotesReadOnly checks the notes tab shows text and a theme card without actions.
function expectNotesReadOnly() {
  expect(screen.queryByRole('textbox', { name: 'Design notes' })).not.toBeInTheDocument();
  expect(screen.queryByRole('combobox', { name: 'UI library' })).not.toBeInTheDocument();
  expect(fieldValue('Design notes')).toHaveTextContent('Radius 8');
  const theme = screen.getByTestId('theme-card');
  expect(theme).toHaveTextContent('globals.css');
  expect(within(theme).queryByRole('button', { name: /Replace|Upload CSS/ })).not.toBeInTheDocument();
  expect(within(theme).queryByRole('button', { name: 'Paste instead' })).not.toBeInTheDocument();
  expect(within(theme).queryByRole('button', { name: 'Remove theme CSS' })).not.toBeInTheDocument();
}

// expectOverviewReadOnly checks the overview shows its values as text.
function expectOverviewReadOnly() {
  expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument();
  expect(fieldValue('Product name')).toHaveTextContent('Acme');
  expect(fieldValue('Instructions for agents')).toHaveTextContent('Run: make dev');
}

describe('ProjectDetailPage for a reader not on a CliffHub project access list', () => {
  it('says why it is read-only and offers no way to change anything', async () => {
    current = detail(false, true);
    renderPage();
    expect(await screen.findByTestId('project-read-only')).toHaveTextContent(ACCESS_LIST);
    await expectScreensReadOnly();

    fireEvent.click(screen.getByRole('tab', { name: 'Design notes' }));
    expect(screen.getByTestId('project-managed-in-cliffhub')).toHaveTextContent('Design notes and the UI library are edited in CliffHub');
    expectNotesReadOnly();

    fireEvent.click(screen.getByRole('tab', { name: 'Overview' }));
    expect(screen.getByTestId('project-managed-in-cliffhub')).toHaveTextContent(
      "A project's name, app link, description, links and instructions are edited in CliffHub",
    );
    expectOverviewReadOnly();

    fireEvent.click(screen.getByRole('tab', { name: 'Repos' }));
    expect(screen.getByTestId('project-managed-in-cliffhub')).toHaveTextContent('Repos are edited in CliffHub');
    expect(screen.getByText('grp/web')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Add repo' })).not.toBeInTheDocument();

    expect(screen.getByTestId('project-read-only')).toHaveTextContent(ACCESS_LIST);
    expect(writes).toEqual([]);
  });
});

describe('ProjectDetailPage for a reader of a project only ex holds', () => {
  it('says only the creator or an admin can change it, and offers no way to change anything', async () => {
    current = detail(false, false);
    renderPage();
    expect(await screen.findByTestId('project-read-only')).toHaveTextContent(CREATOR_OR_ADMIN);
    await expectScreensReadOnly();

    fireEvent.click(screen.getByRole('tab', { name: 'Design notes' }));
    expect(screen.queryByTestId('project-managed-in-cliffhub')).not.toBeInTheDocument();
    expectNotesReadOnly();

    fireEvent.click(screen.getByRole('tab', { name: 'Overview' }));
    expect(screen.queryByTestId('project-managed-in-cliffhub')).not.toBeInTheDocument();
    expectOverviewReadOnly();

    fireEvent.click(screen.getByRole('tab', { name: 'Repos' }));
    expect(screen.getByText(/Only the project.s creator or an admin can change them/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Add repo' })).not.toBeInTheDocument();
    expect(writes).toEqual([]);
  });

  it('gives the creator or admin message when the CliffHub link is not plain http(s)', async () => {
    current = { ...detail(false, false), editURL: 'javascript:alert(1)' };
    renderPage();
    expect(await screen.findByTestId('project-read-only')).toHaveTextContent(CREATOR_OR_ADMIN);
  });
});

describe('ProjectDetailPage for a reader with edit rights', () => {
  it('shows no notice and offers every edit', async () => {
    current = detail(true, false);
    renderPage();
    const card = await screen.findByTestId('screen-s1');
    expect(screen.queryByTestId('project-read-only')).not.toBeInTheDocument();
    expect(screen.getByTestId('screens-dropzone')).toBeInTheDocument();
    expect(within(card).getByRole('button', { name: 'Edit labels' })).toBeInTheDocument();
    expect(within(card).getByRole('button', { name: 'Replace screenshot' })).toBeInTheDocument();
    expect(within(card).getByRole('button', { name: 'Delete screen' })).toBeInTheDocument();
    await pasteScreenshot();
    expect(await screen.findByTestId('screen-draft')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('tab', { name: 'Design notes' }));
    expect(screen.getByRole('textbox', { name: 'Design notes' })).toHaveValue('Radius 8');
    const theme = screen.getByTestId('theme-card');
    expect(within(theme).getByRole('button', { name: /Replace/ })).toBeInTheDocument();
    expect(within(theme).getByRole('button', { name: 'Remove theme CSS' })).toBeInTheDocument();

    fireEvent.click(screen.getByRole('tab', { name: 'Overview' }));
    expect(screen.getByLabelText('Instructions for agents')).toHaveValue('Run: make dev');

    fireEvent.click(screen.getByRole('tab', { name: 'Repos' }));
    expect(screen.getByRole('button', { name: 'Add repo' })).toBeInTheDocument();
    expect(screen.queryByTestId('project-read-only')).not.toBeInTheDocument();
  });
});
