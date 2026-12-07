import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor, fireEvent } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const apiFetchMock = vi.fn();
vi.mock('@/lib/api', () => ({
  apiFetch: (...args: unknown[]) => apiFetchMock(...args),
}));

const navigateMock = vi.fn();
vi.mock('react-router-dom', async () => {
  const actual = await vi.importActual<typeof import('react-router-dom')>('react-router-dom');
  return { ...actual, useNavigate: () => navigateMock };
});

// Base-ui menus need real pointer/focus plumbing jsdom doesn't provide —
// swap for the same pass-through stubs the sidebar/row tests use so the
// sort menu's items are directly clickable.
vi.mock('@/components/ui/dropdown-menu', () => ({
  DropdownMenu: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  DropdownMenuTrigger: ({ children, ...props }: { children: React.ReactNode; [k: string]: unknown }) => (
    <button {...props}>{children}</button>
  ),
  DropdownMenuContent: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  DropdownMenuItem: ({ children, onClick }: { children: React.ReactNode; onClick?: () => void }) => (
    <button onClick={onClick}>{children}</button>
  ),
}));

import SearchResultsPage from '@/pages/SearchResultsPage';

function wrap(initialEntries: string[] = ['/search?q=engineering']) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={initialEntries}>
        <SearchResultsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  apiFetchMock.mockReset();
  navigateMock.mockReset();
});

describe('SearchResultsPage', () => {
  it('renders an empty-state when the query param is missing', () => {
    wrap(['/search']);
    expect(screen.getByText(/type a query in the top bar/i)).toBeInTheDocument();
  });

  it('issues searches against all three indices and renders grouped hits', async () => {
    apiFetchMock.mockImplementation((url: string) => {
      if (url.startsWith('/api/v1/search/messages')) {
        return Promise.resolve({
          total: 1,
          hits: [
            {
              id: 'm-1',
              score: 1,
              _source: {
                body: 'Found a bug in engineering',
                parentId: 'c-1',
                authorId: 'u-1',
                createdAt: '2026-04-28T12:00:00Z',
              },
            },
          ],
        });
      }
      if (url.startsWith('/api/v1/search/channels')) {
        return Promise.resolve({
          total: 1,
          hits: [
            {
              id: 'c-1',
              score: 1,
              _source: { name: 'engineering', slug: 'engineering', description: 'eng team' },
            },
          ],
        });
      }
      if (url.startsWith('/api/v1/search/users')) {
        return Promise.resolve({
          total: 1,
          hits: [
            {
              id: 'u-1',
              score: 1,
              _source: { displayName: 'Alice', email: 'a@x.com', systemRole: 'member' },
            },
          ],
        });
      }
      // Sidebar / batch hydration calls — return empty so the page
      // doesn't blow up on missing fixtures.
      if (url.startsWith('/api/v1/channels') || url.startsWith('/api/v1/conversations')) {
        return Promise.resolve([]);
      }
      if (url.startsWith('/api/v1/users/batch') || url === '/api/v1/users') {
        return Promise.resolve([]);
      }
      if (url.startsWith('/api/v1/users/')) {
        return Promise.resolve({});
      }
      return Promise.resolve({});
    });

    wrap(['/search?q=engineering']);

    await waitFor(() => screen.getByText(/Found a bug in/i));
    expect(screen.getByText('~engineering')).toBeInTheDocument();
    expect(screen.getByText('Alice')).toBeInTheDocument();
  });

  it('shows a no-results state when every index returns 0 hits', async () => {
    apiFetchMock.mockImplementation((url: string) => {
      if (url.startsWith('/api/v1/search')) {
        return Promise.resolve({ total: 0, hits: [] });
      }
      return Promise.resolve([]);
    });
    wrap(['/search?q=zzz']);
    await waitFor(() => expect(screen.getByText(/no results for/i)).toBeInTheDocument());
  });

  it('lets the user filter by tab', async () => {
    apiFetchMock.mockImplementation((url: string) => {
      if (url.startsWith('/api/v1/search/channels')) {
        return Promise.resolve({
          total: 1,
          hits: [{ id: 'c-1', score: 1, _source: { name: 'design', slug: 'design' } }],
        });
      }
      if (url.startsWith('/api/v1/search')) {
        return Promise.resolve({ total: 0, hits: [] });
      }
      return Promise.resolve([]);
    });
    wrap(['/search?q=design']);
    await waitFor(() => screen.getByText('~design'));
    fireEvent.click(screen.getByRole('tab', { name: /people/i }));
    // People tab → channel hit must hide.
    expect(screen.queryByText('~design')).toBeNull();
  });

  it('uses a mobile-friendly horizontal tab strip', async () => {
    apiFetchMock.mockImplementation((url: string) => {
      if (url.startsWith('/api/v1/search')) return Promise.resolve({ total: 0, hits: [] });
      return Promise.resolve([]);
    });

    wrap(['/search?q=design']);

    // The pills on a phone have no line under them; wider, the line is an
    // inset shadow (a border would let -mb-px tabs poke out of the strip).
    const tablist = screen.getByRole('tablist');
    expect(tablist).toHaveClass('overflow-x-auto', 'md:shadow-[inset_0_-1px_0_var(--color-border)]');
    expect(tablist.className).not.toMatch(/(^|\s)border-b(\s|$)/);
    expect(screen.getByRole('tab', { name: /all/i })).toHaveClass('shrink-0', 'rounded-full', 'md:rounded-none');
  });

  it('renders file hits with their filename', async () => {
    apiFetchMock.mockImplementation((url: string) => {
      if (url.startsWith('/api/v1/search/files')) {
        return Promise.resolve({
          total: 1,
          hits: [
            {
              id: 'a-1',
              score: 1,
              _source: {
                filename: 'design.pdf',
                parentIds: ['c-1'],
                messageIds: ['m-7'],
                sharedBy: 'u-1',
                createdAt: '2026-04-28T12:00:00Z',
              },
            },
          ],
        });
      }
      if (url.startsWith('/api/v1/search')) {
        return Promise.resolve({ total: 0, hits: [] });
      }
      if (url === '/api/v1/channels') {
        return Promise.resolve([{ channelID: 'c-1', channelName: 'design', channelType: 'public' }]);
      }
      return Promise.resolve([]);
    });
    wrap(['/search?q=design']);
    // "design" is highlighted inside the filename, splitting it into
    // <mark>design</mark>.pdf — assert each fragment.
    await waitFor(() => expect(screen.getByText(/^design$/i)).toBeInTheDocument());
    expect(screen.getByText(/\.pdf/i)).toBeInTheDocument();
  });

  it('forwards from/in/sort to the messages endpoint', async () => {
    apiFetchMock.mockImplementation(() => Promise.resolve({ total: 0, hits: [] }));
    wrap(['/search?q=hello&from=u-99&in=c-1&sort=newest']);
    await waitFor(() => {
      const calls = apiFetchMock.mock.calls.map((c) => String(c[0]));
      const messagesCall = calls.find((u) => u.startsWith('/api/v1/search/messages'));
      expect(messagesCall).toBeDefined();
      expect(messagesCall).toContain('from=u-99');
      expect(messagesCall).toContain('in=c-1');
      expect(messagesCall).toContain('sort=newest');
    });
  });

  it('clicking a user hit creates a DM and navigates', async () => {
    const conversationCreate = vi.fn((_args: unknown, opts?: { onSuccess?: (c: { id: string }) => void }) => {
      opts?.onSuccess?.({ id: 'conv-7' });
    });
    apiFetchMock.mockImplementation((url: string, init?: { method?: string }) => {
      if (url.startsWith('/api/v1/search/users')) {
        return Promise.resolve({
          total: 1,
          hits: [{ id: 'u-1', score: 1, _source: { displayName: 'Alice', email: 'a@x.com', systemRole: 'member' } }],
        });
      }
      if (url.startsWith('/api/v1/search')) {
        return Promise.resolve({ total: 0, hits: [] });
      }
      if (url === '/api/v1/conversations' && init?.method === 'POST') {
        conversationCreate(init);
        return Promise.resolve({ id: 'conv-7' });
      }
      return Promise.resolve([]);
    });
    wrap(['/search?q=alice&type=people']);
    const card = await screen.findByText('Alice');
    fireEvent.click(card);
    await waitFor(() => expect(navigateMock).toHaveBeenCalledWith('/conversation/conv-7'));
  });

  it('renders file hits even when the parent is not in the user sidebar (no link)', async () => {
    apiFetchMock.mockImplementation((url: string) => {
      if (url.startsWith('/api/v1/search/files')) {
        return Promise.resolve({
          total: 1,
          hits: [
            {
              id: 'a-9',
              score: 1,
              _source: {
                filename: 'notes.txt',
                parentIds: ['unknown-parent'],
                messageIds: ['m-9'],
                sharedBy: 'u-1',
              },
            },
          ],
        });
      }
      if (url.startsWith('/api/v1/search')) {
        return Promise.resolve({ total: 0, hits: [] });
      }
      return Promise.resolve([]);
    });
    wrap(['/search?q=notes&type=files']);
    await screen.findByText(/notes/i);
    const filename = screen.getByText(/notes/i);
    expect(filename.closest('a')).toBeNull();
  });

  it('DMs tab filters messages to parentType=conversation', async () => {
    apiFetchMock.mockImplementation((url: string) => {
      if (url.startsWith('/api/v1/search/messages')) {
        return Promise.resolve({
          total: 2,
          hits: [
            { id: 'm-channel', score: 1, _source: { body: 'in channel', parentId: 'c-1', parentType: 'channel', authorId: 'u-1' } },
            { id: 'm-dm', score: 1, _source: { body: 'in dm', parentId: 'conv-1', parentType: 'conversation', authorId: 'u-1' } },
          ],
        });
      }
      if (url.startsWith('/api/v1/search')) return Promise.resolve({ total: 0, hits: [] });
      return Promise.resolve([]);
    });
    wrap(['/search?q=hello&type=dms']);
    await waitFor(() => screen.getByText(/in dm/i));
    expect(screen.queryByText(/in channel/i)).toBeNull();
  });

  it('runs a filter-only search when q is empty but from= is set', async () => {
    apiFetchMock.mockImplementation((url: string) => {
      if (url.startsWith('/api/v1/users/batch')) {
        return Promise.resolve([{ id: 'u-99', displayName: 'Alice' }]);
      }
      if (url.startsWith('/api/v1/search/messages')) {
        return Promise.resolve({
          total: 1,
          hits: [
            { id: 'm-1', score: 1, _source: { body: 'all from alice', authorId: 'u-99', parentId: 'c-1' } },
          ],
          aggs: { byUser: [{ key: 'u-99', count: 1 }], byParent: [{ key: 'c-1', count: 1 }] },
        });
      }
      if (url.startsWith('/api/v1/search')) return Promise.resolve({ total: 0, hits: [] });
      if (url === '/api/v1/channels') return Promise.resolve([]);
      if (url === '/api/v1/conversations') return Promise.resolve([]);
      return Promise.resolve([]);
    });
    wrap(['/search?from=u-99']);
    await waitFor(() => {
      const calls = apiFetchMock.mock.calls.map((c) => String(c[0]));
      expect(calls.some((u) => u.startsWith('/api/v1/search/messages') && u.includes('from=u-99'))).toBe(true);
    });
  });

  it('renders bucket-driven From + In dropdowns using aggregations', async () => {
    apiFetchMock.mockImplementation((url: string) => {
      if (url.startsWith('/api/v1/search/messages')) {
        return Promise.resolve({
          total: 1,
          hits: [],
          aggs: {
            byUser: [{ key: 'u-1', count: 7 }],
            byParent: [{ key: 'c-1', count: 4 }],
          },
        });
      }
      if (url.startsWith('/api/v1/users/batch')) {
        return Promise.resolve([{ id: 'u-1', displayName: 'Alice' }]);
      }
      if (url === '/api/v1/channels') {
        return Promise.resolve([
          { channelID: 'c-1', channelName: 'engineering', channelType: 'public' },
        ]);
      }
      if (url.startsWith('/api/v1/search')) return Promise.resolve({ total: 0, hits: [] });
      return Promise.resolve([]);
    });
    wrap(['/search?q=hello&type=messages']);
    await waitFor(() => screen.getByTestId('bucket-picker-users'));
    expect(screen.getByTestId('results-sort')).toHaveClass('mobile:h-9', 'mobile:px-3', 'mobile:text-sm');
    expect(screen.getByTestId('bucket-picker-users')).toHaveClass('mobile:h-9', 'mobile:px-3', 'mobile:text-sm');
    fireEvent.click(screen.getByTestId('bucket-picker-users'));
    await waitFor(() => screen.getByText('Alice'));
    expect(screen.getByText('7')).toBeInTheDocument();
    // Selecting a bucket sets ?from= via updateParams.
    fireEvent.click(screen.getByText('Alice'));
    await waitFor(() => screen.getByText(/From: Alice/i));

    fireEvent.click(screen.getByTestId('bucket-picker-channels'));
    await waitFor(() => screen.getByText('~engineering'));
    expect(screen.getByText('4')).toBeInTheDocument();
    fireEvent.click(screen.getByText('~engineering'));
    await waitFor(() => screen.getByText(/In: ~engineering/i));
  });

  it('returns to the All tab (clearing the type param) when All is clicked', async () => {
    apiFetchMock.mockImplementation((url: string) => {
      if (url.startsWith('/api/v1/search')) return Promise.resolve({ total: 0, hits: [] });
      return Promise.resolve([]);
    });
    wrap(['/search?q=design&type=people']);
    const peopleTab = screen.getByRole('tab', { name: /people/i });
    await waitFor(() => expect(peopleTab).toHaveAttribute('aria-selected', 'true'));
    fireEvent.click(screen.getByRole('tab', { name: /all/i }));
    await waitFor(() =>
      expect(screen.getByRole('tab', { name: /all/i })).toHaveAttribute('aria-selected', 'true'),
    );
    expect(peopleTab).toHaveAttribute('aria-selected', 'false');
  });

  it('changes the sort order from the sort menu and resets it via Most relevant', async () => {
    apiFetchMock.mockImplementation((url: string) => {
      if (url.startsWith('/api/v1/search')) return Promise.resolve({ total: 0, hits: [] });
      return Promise.resolve([]);
    });
    wrap(['/search?q=hello&type=messages']);
    await waitFor(() =>
      expect(screen.getByTestId('results-sort')).toHaveTextContent('Sort: Most relevant'),
    );

    fireEvent.click(screen.getByText('Newest first'));
    await waitFor(() =>
      expect(screen.getByTestId('results-sort')).toHaveTextContent('Sort: Newest first'),
    );
    await waitFor(() => {
      const calls = apiFetchMock.mock.calls.map((c) => String(c[0]));
      expect(
        calls.some((u) => u.startsWith('/api/v1/search/messages') && u.includes('sort=newest')),
      ).toBe(true);
    });

    // "Most relevant" is the empty sort — it must DELETE the param (the
    // trigger label reads the URL, so it flips back). No new fetch happens:
    // the unsorted result is still in the React Query cache from mount.
    fireEvent.click(screen.getByText('Most relevant'));
    await waitFor(() =>
      expect(screen.getByTestId('results-sort')).toHaveTextContent('Sort: Most relevant'),
    );
  });

  it('resolves a conversation In-filter to its DM name and clears it from the chip', async () => {
    apiFetchMock.mockImplementation((url: string) => {
      if (url === '/api/v1/conversations') {
        return Promise.resolve([{ conversationID: 'conv-1', type: 'dm', displayName: 'Bob' }]);
      }
      if (url.startsWith('/api/v1/search')) return Promise.resolve({ total: 0, hits: [] });
      return Promise.resolve([]);
    });
    wrap(['/search?q=hello&in=conv-1']);
    await screen.findByText('In: Bob');
    fireEvent.click(screen.getByLabelText('Clear In: Bob'));
    await waitFor(() => expect(screen.queryByText('In: Bob')).toBeNull());
    // With the filter gone the bucket picker takes the chip's place.
    expect(screen.getByTestId('bucket-picker-channels')).toBeInTheDocument();
  });

  it('clicking a message hit author filters the results by that person', async () => {
    apiFetchMock.mockImplementation((url: string) => {
      if (url.startsWith('/api/v1/search/messages')) {
        return Promise.resolve({
          total: 1,
          hits: [
            {
              id: 'm-1',
              score: 1,
              _source: { body: 'hello world', parentId: 'c-1', authorId: 'u-1' },
            },
          ],
        });
      }
      if (url.startsWith('/api/v1/search')) return Promise.resolve({ total: 0, hits: [] });
      if (url.startsWith('/api/v1/users/batch')) {
        return Promise.resolve([{ id: 'u-1', displayName: 'Alice' }]);
      }
      return Promise.resolve([]);
    });
    wrap(['/search?q=hello&type=messages']);
    const authorButton = await screen.findByTitle('Filter results from this person');
    fireEvent.click(authorButton);
    await screen.findByText(/From: Alice/);
  });

  it('renders resilient fallbacks for hits with sparse sources', async () => {
    apiFetchMock.mockImplementation((url: string) => {
      if (url.startsWith('/api/v1/search/users')) {
        return Promise.resolve({ total: 1, hits: [{ id: 'u-9', score: 1, _source: {} }] });
      }
      if (url.startsWith('/api/v1/search/channels')) {
        return Promise.resolve({ total: 1, hits: [{ id: 'c-9', score: 1, _source: {} }] });
      }
      if (url.startsWith('/api/v1/search/files')) {
        return Promise.resolve({ total: 1, hits: [{ id: 'a-9', score: 1, _source: {} }] });
      }
      if (url.startsWith('/api/v1/search')) return Promise.resolve({ total: 0, hits: [] });
      return Promise.resolve([]);
    });
    wrap(['/search?q=zz']);
    // File hit without a filename, parent, or date: unnamed and unlinked.
    const unnamed = await screen.findByText('(unnamed)');
    expect(unnamed.closest('a')).toBeNull();
    // Channel hit without name/slug: the id stands in for both.
    const channel = screen.getByText('~c-9');
    expect(channel.closest('a')).toHaveAttribute('href', '/channel/c-9');
    // User hit without displayName/email/role: the id is the visible name.
    expect(screen.getByText('u-9')).toBeInTheDocument();
  });

  it('renders file hits un-highlighted on a filter-only search (empty query)', async () => {
    apiFetchMock.mockImplementation((url: string) => {
      if (url.startsWith('/api/v1/users/batch')) {
        return Promise.resolve([{ id: 'u-99', displayName: 'Alice' }]);
      }
      if (url.startsWith('/api/v1/search/files')) {
        return Promise.resolve({
          total: 1,
          hits: [
            {
              id: 'a-1',
              score: 1,
              _source: { filename: 'quarterly-report.pdf', sharedBy: 'u-99' },
            },
          ],
        });
      }
      if (url.startsWith('/api/v1/search')) return Promise.resolve({ total: 0, hits: [] });
      return Promise.resolve([]);
    });
    wrap(['/search?from=u-99&type=files']);
    // With no query there is nothing to highlight — the filename renders as
    // one intact text node instead of <mark> fragments.
    expect(await screen.findByText('quarterly-report.pdf')).toBeInTheDocument();
  });

  it('clears the From filter when its chip X is clicked', async () => {
    apiFetchMock.mockImplementation((url: string) => {
      if (url.startsWith('/api/v1/users/batch')) {
        return Promise.resolve([{ id: 'u-99', displayName: 'Alice' }]);
      }
      if (url.startsWith('/api/v1/search')) {
        return Promise.resolve({ total: 0, hits: [] });
      }
      return Promise.resolve([]);
    });
    wrap(['/search?q=x&from=u-99']);
    await screen.findByText(/From: Alice/i);
    fireEvent.click(screen.getByLabelText(/Clear From: Alice/i));
    await waitFor(() => expect(screen.queryByText(/From: Alice/i)).toBeNull());
  });

  // Mattermost's modifiers, typed in the search: "datadog from:Günter".
  describe('from: and in: typed in the search', () => {
    const roster = [{ id: 'u-g', displayName: 'Günter Weber', email: 'gw@example.com' }];
    function serve(users: () => Promise<unknown> = () => Promise.resolve(roster)) {
      apiFetchMock.mockImplementation((url: string) => {
        if (url === '/api/v1/users?all=true') return users();
        if (url.startsWith('/api/v1/users/batch')) return Promise.resolve(roster);
        if (url === '/api/v1/channels') return Promise.resolve([{ channelID: 'c-ops', channelName: 'ops' }]);
        if (url.startsWith('/api/v1/search')) return Promise.resolve({ total: 0, hits: [] });
        return Promise.resolve([]);
      });
    }
    const searched = () => apiFetchMock.mock.calls.map((c) => String(c[0])).filter((u) => u.startsWith('/api/v1/search/messages'));

    it('searches the words in what that person wrote there, shown as the From and In filters', async () => {
      serve();
      wrap([`/search?q=${encodeURIComponent('datadog from:gunter in:~ops')}`]);
      await screen.findByText('From: Günter Weber');
      expect(screen.getByText('In: ~ops')).toBeInTheDocument();
      await waitFor(() => {
        const url = new URL(searched().at(-1)!, 'http://x');
        expect([url.searchParams.get('q'), url.searchParams.get('from'), url.searchParams.get('in')]).toEqual(['datadog', 'u-g', 'c-ops']);
      });
      expect(screen.getByRole('heading', { name: 'Search: datadog from:gunter in:~ops' })).toBeInTheDocument();
    });

    it('clearing a typed filter takes it out of the search too', async () => {
      serve();
      wrap([`/search?q=${encodeURIComponent('datadog from:gunter in:~ops')}`]);
      fireEvent.click(await screen.findByLabelText('Clear From: Günter Weber'));
      await waitFor(() => expect(screen.queryByText('From: Günter Weber')).toBeNull());
      fireEvent.click(screen.getByLabelText('Clear In: ~ops'));
      await waitFor(() => expect(screen.getByRole('heading', { name: 'Search: datadog' })).toBeInTheDocument());
      const url = new URL(searched().at(-1)!, 'http://x');
      expect([url.searchParams.get('q'), url.searchParams.get('from'), url.searchParams.get('in')]).toEqual(['datadog', null, null]);
    });

    it('says so when a modifier names no one, and searches nothing', async () => {
      serve();
      wrap([`/search?q=${encodeURIComponent('datadog from:nobody')}`]);
      expect(await screen.findByTestId('search-unmatched-modifier')).toHaveTextContent('Nothing matches “from:nobody”. Check the name');
      expect(searched()).toEqual([]);
    });

    it('searches the days on:, after: and before: name, as chips that clear', async () => {
      serve();
      wrap([`/search?q=${encodeURIComponent('deploy after:2026-11-01 before:2026-11-10 on:yesterday')}`]);
      expect(await screen.findByText('On: Yesterday')).toBeInTheDocument();
      expect(screen.getByText(/^After: /)).toBeInTheDocument();
      expect(screen.getByText(/^Before: /)).toBeInTheDocument();
      fireEvent.click(screen.getByLabelText('Clear On: Yesterday'));
      fireEvent.click(screen.getByLabelText(/^Clear After: /));
      await waitFor(() => expect(screen.getByRole('heading', { name: 'Search: deploy before:2026-11-10' })).toBeInTheDocument());
      const url = new URL(searched().at(-1)!, 'http://x');
      expect([url.searchParams.get('q'), url.searchParams.get('after'), url.searchParams.get('before')]).toEqual([
        'deploy',
        null,
        new Date(2026, 10, 10).toISOString(),
      ]);
    });

    it('a date alone is a search', async () => {
      serve();
      wrap([`/search?q=${encodeURIComponent('on:today')}`]);
      await waitFor(() => expect(new URL(searched().at(-1)!, 'http://x').searchParams.get('after')).toBeTruthy());
    });

    it('says how to write a day when one isn\'t', async () => {
      serve();
      wrap([`/search?q=${encodeURIComponent('deploy on:someday')}`]);
      expect(await screen.findByTestId('search-unmatched-modifier')).toHaveTextContent("“on:someday” isn't a day. Use a date like 2026-11-20, today or yesterday.");
      expect(screen.getByTestId('search-unmatched-modifier')).not.toHaveTextContent('Check the name');
      expect(searched()).toEqual([]);
    });

    it('waits for the people before searching', async () => {
      serve(() => new Promise(() => {}));
      wrap([`/search?q=${encodeURIComponent('from:gunter')}`]);
      expect(await screen.findByText('Searching…')).toBeInTheDocument();
      expect(searched()).toEqual([]);
    });
  });

  // A search that doesn't come back says so, instead of looking like one
  // that found nothing — and is not sent a second time on its own.
  describe('a search that fails', () => {
    const timedOut = () => Promise.reject(new DOMException('signal timed out', 'TimeoutError'));
    function wrapWithAppRetry() {
      const qc = new QueryClient({ defaultOptions: { queries: { retry: 1, retryDelay: 0 } } });
      return render(
        <QueryClientProvider client={qc}>
          <MemoryRouter initialEntries={['/search?q=engineering']}>
            <SearchResultsPage />
          </MemoryRouter>
        </QueryClientProvider>,
      );
    }

    it('says it timed out, once, and finds the results when tried again', async () => {
      apiFetchMock.mockImplementation((url: string) => (url.startsWith('/api/v1/search/') ? timedOut() : Promise.resolve([])));
      wrapWithAppRetry();
      expect(await screen.findByRole('alert')).toHaveTextContent('Search timed out');
      expect(screen.queryByText(/No results for/)).toBeNull();
      const searches = apiFetchMock.mock.calls.filter(([url]) => String(url).startsWith('/api/v1/search/'));
      expect(searches).toHaveLength(4);

      apiFetchMock.mockImplementation((url: string) =>
        Promise.resolve(
          url.startsWith('/api/v1/search/channels')
            ? { total: 1, hits: [{ id: 'c-1', score: 1, _source: { name: 'engineering', type: 'public' } }] }
            : url.startsWith('/api/v1/search/')
              ? { total: 0, hits: [] }
              : [],
        ),
      );
      fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
      await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
      await waitFor(() => expect(screen.getByRole('tab', { name: /Channels/ })).toHaveTextContent('1'));
    });

    it('says it failed for any other error', async () => {
      apiFetchMock.mockImplementation((url: string) =>
        url.startsWith('/api/v1/search/messages') ? Promise.reject(new Error('internal server error')) : Promise.resolve({ total: 0, hits: [] }),
      );
      wrap();
      expect(await screen.findByRole('alert')).toHaveTextContent('Search failed');
    });

    it('cancels a search the next one overtook', async () => {
      const signals: AbortSignal[] = [];
      apiFetchMock.mockImplementation((url: string, init?: RequestInit) => {
        if (!String(url).startsWith('/api/v1/search/messages')) return Promise.resolve({ total: 0, hits: [] });
        signals.push(init!.signal!);
        return new Promise(() => undefined);
      });
      const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const { rerender } = render(
        <QueryClientProvider client={qc}>
          <MemoryRouter key="a" initialEntries={['/search?q=engineering']}>
            <SearchResultsPage />
          </MemoryRouter>
        </QueryClientProvider>,
      );
      await waitFor(() => expect(signals).toHaveLength(1));
      rerender(
        <QueryClientProvider client={qc}>
          <MemoryRouter key="b" initialEntries={['/search?q=engineers']}>
            <SearchResultsPage />
          </MemoryRouter>
        </QueryClientProvider>,
      );
      await waitFor(() => expect(signals).toHaveLength(2));
      await waitFor(() => expect(signals[0].aborted).toBe(true));
      expect(signals[1].aborted).toBe(false);
    });

    it('reads a hit the index returned without its source', async () => {
      apiFetchMock.mockImplementation((url: string) =>
        Promise.resolve(
          url.startsWith('/api/v1/search/messages')
            ? { total: 1, hits: [{ id: 'm-1', score: 1, _source: null }] }
            : url.startsWith('/api/v1/search/')
              ? { total: 0, hits: [] }
              : [],
        ),
      );
      wrap();
      await waitFor(() => expect(screen.getByRole('tab', { name: /Messages/ })).toHaveTextContent('1'));
    });
  });

  // While a changed search runs, the last results stay, dimmed.
  it('dims the last results while a changed search runs', async () => {
    let hold = false;
    apiFetchMock.mockImplementation((url: string) => {
      if (hold && url.includes('sort=newest')) return new Promise(() => undefined);
      return Promise.resolve(
        url.startsWith('/api/v1/search/messages')
          ? { total: 1, hits: [{ id: 'm-1', score: 1, _source: { body: 'engineering notes', parentId: 'c-1', authorId: 'u-1', createdAt: '2026-04-28T12:00:00Z' } }] }
          : url.startsWith('/api/v1/search/')
            ? { total: 0, hits: [] }
            : [],
      );
    });
    wrap();
    const results = await screen.findByTestId('search-results');
    await waitFor(() => expect(screen.getByRole('tab', { name: /Messages/ })).toHaveTextContent('1'));
    expect(results).not.toHaveAttribute('aria-busy');
    hold = true;
    fireEvent.click(screen.getByRole('button', { name: 'Newest first' }));
    await waitFor(() => expect(screen.getByTestId('search-results')).toHaveAttribute('aria-busy', 'true'));
    expect(screen.getByTestId('search-results')).toHaveClass('opacity-60');
  });
});
