import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Block, BlockIconName, RichSpan } from '@/types';
import { formatDate } from '@/lib/block-text';
import { copyToClipboard } from '@/lib/clipboard';
import { BlockScope, type BlockScopeValue } from './blockScope';
import { BlockList } from './MessageBlocks';
import { Badge } from './StatusBlocks';

const mockApiFetch = vi.hoisted(() => vi.fn());
vi.mock('@/lib/api', () => ({ apiFetch: (...args: unknown[]) => mockApiFetch(...args) }));
vi.mock('@/lib/clipboard', () => ({ copyToClipboard: vi.fn(async () => {}) }));
// Wrapped, not replaced: dates draw for real, and one test can make the
// formatter give up to show what a block draws then.
vi.mock('@/lib/block-text', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/block-text')>();
  return { ...actual, formatDate: vi.fn(actual.formatDate) };
});

const text = (t: string): RichSpan => ({ type: 'text', text: t });
const label = (t: string) => ({ type: 'plain_text' as const, text: t });

// Noon on 21 October 2026 in the reader's zone: "today" for every date test.
const NOW = new Date(2026, 9, 21, 12, 0, 0);
const secs = (d: Date) => Math.floor(d.getTime() / 1000);
const at = (day: number, hour: number, minute = 0) => secs(new Date(2026, 9, day, hour, minute));
const fmt = (seconds: number, opts: Intl.DateTimeFormatOptions) => new Intl.DateTimeFormat(undefined, opts).format(new Date(seconds * 1000));
const time = (seconds: number) => fmt(seconds, { hour: 'numeric', minute: '2-digit' });
const dateLong = (seconds: number) => fmt(seconds, { weekday: 'long', month: 'long', day: 'numeric', year: 'numeric' });

// A copy button's click settles after the clipboard answers.
const click = (el: HTMLElement) => act(async () => void fireEvent.click(el));

const scope: BlockScopeValue = { interactive: true, appButtons: true, idPrefix: 'msg-m1', currentUserId: 'u-me', act: async () => {} };

function draw(blocks: Block[]) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <BlockScope.Provider value={scope}>
          <BlockList blocks={blocks} />
        </BlockScope.Provider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  mockApiFetch.mockReset();
  // The batch lookup knows Alice's picture; anyone else has none.
  mockApiFetch.mockImplementation(async (path: string) =>
    path === '/api/v1/users/batch' ? [{ id: 'u-alice', displayName: 'Alice', avatarURL: 'https://cdn.ex.test/alice.png' }] : { id: 'u-x', displayName: 'X' },
  );
  vi.useFakeTimers({ toFake: ['Date'] });
  vi.setSystemTime(NOW);
});

// The real formatter, put back after a test that made it give up.
let realFormatDate: typeof formatDate;
beforeAll(() => {
  realFormatDate = vi.mocked(formatDate).getMockImplementation()!;
});

afterEach(() => {
  vi.useRealTimers();
  vi.mocked(formatDate).mockImplementation(realFormatDate);
});

describe('Badge', () => {
  it('is a light tint by default and a solid fill on a strip in its own colour', () => {
    render(
      <>
        <Badge badge={{ text: 'Open', color: 'green' }} className="extra" />
        <Badge badge={{ text: 'Down', color: 'red' }} solid />
      </>,
    );
    const [open, down] = screen.getAllByTestId('block-badge');
    expect(open).toHaveTextContent('Open');
    expect(open).toHaveClass('bg-rt-green-bg', 'text-rt-green', 'extra');
    expect(down).toHaveClass('bg-rt-red', 'text-background');
    expect(down).not.toHaveClass('bg-rt-red-bg');
  });
});

describe('facts', () => {
  it('draws inline facts in their colour and chips in a tinted or plain box, each led by its icon', () => {
    draw([
      {
        type: 'facts',
        block_id: 'f1',
        variant: 'inline',
        items: [
          { icon: 'git-branch', spans: [text('main')], color: 'blue' },
          { spans: [text('no icon')] },
          // A name this client doesn't know draws no icon rather than guessing.
          { icon: 'nope' as BlockIconName, spans: [text('unknown icon')] },
        ],
      },
      {
        type: 'facts',
        block_id: 'f2',
        variant: 'chips',
        items: [
          { icon: 'clock', spans: [text('6 min')], color: 'green' },
          { spans: [text('plain chip')] },
        ],
      },
    ]);
    const [inline, chips] = screen.getAllByTestId('block-facts');
    const main = within(inline).getByText('main').closest('li')!;
    expect(main).toHaveClass('text-rt-blue');
    expect(main.querySelector('svg')).not.toBeNull();
    expect(within(inline).getByText('no icon').closest('li')!.querySelector('svg')).toBeNull();
    expect(within(inline).getByText('unknown icon').closest('li')!.querySelector('svg')).toBeNull();
    expect(inline).toHaveClass('text-muted-foreground');
    expect(within(chips).getByText('6 min').closest('li')).toHaveClass('rounded-full', 'bg-rt-green-bg', 'text-rt-green');
    expect(within(chips).getByText('plain chip').closest('li')).toHaveClass('bg-muted', 'text-foreground');
  });
});

describe('progress', () => {
  it('splits the bar by count, names every part in words and leaves room for a larger total', () => {
    draw([
      {
        type: 'progress',
        block_id: 'p1',
        total: 10,
        text: label('Tests'),
        items: [
          { count: 6, label: 'passed', color: 'green' },
          { count: 1.5, label: 'flaky', color: 'yellow' },
          { label: 'failed', color: 'red' },
          { count: 2, color: 'gray' },
        ],
      },
      { type: 'progress', block_id: 'p2', items: [{ count: 1, label: 'done', color: 'blue' }] },
    ]);
    const [withTotal, plain] = screen.getAllByTestId('block-progress');
    const bar = within(withTotal).getByRole('img');
    expect(bar).toHaveAttribute('aria-label', `Tests: 6 passed, ${(1.5).toLocaleString()} flaky, 0 failed, 2`);
    // A part with no count draws no segment; the rest share the total of 10.
    const parts = [...bar.children] as HTMLElement[];
    expect(parts).toHaveLength(3);
    expect(parts[0].style.width).toBe('60%');
    expect(parts[0]).toHaveClass('bg-rt-green');
    expect(withTotal).toHaveTextContent('Tests');
    // No total and no caption: the parts fill the bar and the label is the summary.
    const plainBar = within(plain).getByRole('img');
    expect(plainBar).toHaveAttribute('aria-label', '1 done');
    expect((plainBar.children[0] as HTMLElement).style.width).toBe('100%');
  });
});

describe('stats', () => {
  it('draws tiles with their label, value, suffix, icons, badge, trend and goal', () => {
    draw([
      {
        type: 'stats',
        block_id: 's4',
        items: [
          { label: 'Uptime', icon: 'activity', value: '99.9', suffix: '%', color: 'green', spark: [1, 3, 2], progress: 0.42 },
          { icon: 'server', value: '12', icons: ['check', 'x'], badge: { text: 'New', color: 'blue' }, spark: [5, 5, 5] },
          { value: '3', spark: [7], progress: 1 },
          { label: 'Errors', value: '0' },
          { label: 'Fifth', value: '5' },
        ],
      },
      { type: 'stats', block_id: 's1', items: [{ label: 'Only', value: '1' }] },
      { type: 'stats', block_id: 's2', items: [{ label: 'A' }, { label: 'B' }] },
      { type: 'stats', block_id: 's3', items: [{ label: 'A' }, { label: 'B' }, { label: 'C' }] },
    ]);
    const [four, one, two, three] = screen.getAllByTestId('block-stats');
    // Up to four a row when there is room; one tile takes the whole row.
    expect(four.firstElementChild).toHaveClass('@md:grid-cols-4');
    expect(one.firstElementChild).toHaveClass('grid-cols-1');
    expect(two.firstElementChild).not.toHaveClass('@md:grid-cols-3', '@md:grid-cols-4');
    expect(three.firstElementChild).toHaveClass('@md:grid-cols-3');

    const tiles = [...four.firstElementChild!.children] as HTMLElement[];
    expect(tiles).toHaveLength(5);
    expect(within(tiles[0]).getByText('99.9')).toHaveClass('text-rt-green');
    expect(within(tiles[0]).getByText('%')).toBeInTheDocument();
    expect(within(tiles[0]).getByRole('progressbar')).toHaveAttribute('aria-label', 'Uptime: 42%');
    expect(within(tiles[0]).getByRole('progressbar').firstElementChild).toHaveClass('bg-rt-green');
    // The trend line is drawn in the tile's colour, from its own numbers.
    expect(tiles[0].querySelector('svg.text-rt-green polyline')).toHaveAttribute('points', '0.00,22.00 50.00,2.00 100.00,12.00');
    // A flat trend sits on the baseline in the plain colour.
    expect(tiles[1].querySelector('svg.text-muted-foreground polyline')).toHaveAttribute('points', '0.00,22.00 50.00,22.00 100.00,22.00');
    expect(within(tiles[1]).getByTestId('block-badge')).toHaveTextContent('New');
    // An icon with no label still heads the tile.
    expect(tiles[1].firstElementChild!.querySelector('svg')).not.toBeNull();
    // One number is no trend; a goal with no label says only its share.
    expect(tiles[2].querySelector('polyline')).toBeNull();
    expect(within(tiles[2]).getByRole('progressbar')).toHaveAttribute('aria-label', '100%');
    expect(within(tiles[2]).getByRole('progressbar').firstElementChild).toHaveClass('bg-rt-blue');
    expect(within(tiles[2]).queryByText('Errors')).toBeNull();
    expect(within(tiles[3]).queryByRole('progressbar')).toBeNull();
  });
});

describe('details', () => {
  it('draws label and value rows, as rows or as a grid, with a copy button where asked', () => {
    draw([
      {
        type: 'details',
        block_id: 'd1',
        items: [
          { label: 'Commit', icon: 'git-commit', spans: [text('abc123')], copy: true },
          { label: 'Empty' },
          // Nothing to copy: no button.
          { label: 'Blank', copy: true },
        ],
      },
      {
        type: 'details',
        block_id: 'd2',
        variant: 'grid',
        items: [
          { label: 'Region', icon: 'globe', spans: [text('eu-west-1')], copy: true },
          { label: 'Owner' },
        ],
      },
    ]);
    const [rows, grid] = screen.getAllByTestId('block-details');
    expect(rows.tagName).toBe('DL');
    expect(within(rows).getByText('Commit').closest('dt')!.querySelector('svg')).not.toBeNull();
    expect(within(rows).getByText('abc123').closest('dd')).toBeInTheDocument();
    expect(within(rows).getAllByRole('button')).toHaveLength(1);
    expect(within(rows).getByRole('button', { name: 'Copy Commit' })).toBeInTheDocument();
    expect(within(grid).getByText('eu-west-1')).toBeInTheDocument();
    expect(within(grid).getByRole('button', { name: 'Copy Region' })).toBeInTheDocument();
    expect(within(grid).getByText('Owner')).toBeInTheDocument();
  });

  it('copies the words a reader sees, whatever the value is made of', async () => {
    draw([
      {
        type: 'details',
        block_id: 'd1',
        items: [
          {
            label: 'Everything',
            copy: true,
            spans: [
              text('Hi '),
              { type: 'pill', text: 'P1', color: 'red' },
              text(' '),
              { type: 'user', user: 'u-alice', name: 'alice' },
              text(' in '),
              { type: 'channel', channel: 'c1', name: 'builds' },
              text(' '),
              { type: 'emoji', name: 'tada' },
              text(' at '),
              { type: 'date', timestamp: at(21, 9, 5), format: '{time}' },
              text(' / '),
              { type: 'date', timestamp: at(21, 9, 5), format: '{ago}', fallback: 'earlier' },
              text(' / '),
              { type: 'date', timestamp: at(21, 9, 5), format: '{ago}' },
            ],
          },
          // No label: the button just says Copy.
          { copy: true, spans: [text('v1.2.3')] },
        ],
      },
    ]);
    await click(screen.getByRole('button', { name: 'Copy Everything' }));
    expect(copyToClipboard).toHaveBeenLastCalledWith(`Hi P1 @alice in ~builds :tada: at ${time(at(21, 9, 5))} / earlier / `);
    expect(screen.getByRole('button', { name: 'Copied' })).toBeInTheDocument();
    await click(screen.getByRole('button', { name: 'Copy' }));
    expect(copyToClipboard).toHaveBeenLastCalledWith('v1.2.3');
  });

  it('folds rows past collapse_after behind a button that opens and closes them', async () => {
    draw([
      {
        type: 'details',
        block_id: 'd1',
        collapse_after: 2,
        items: ['One', 'Two', 'Three', 'Four'].map((l) => ({ label: l, spans: [text(l.toLowerCase())] })),
      },
      // Not more rows than collapse_after: nothing to fold.
      { type: 'details', block_id: 'd2', variant: 'grid', collapse_after: 5, items: [{ label: 'Solo' }] },
    ]);
    expect(screen.queryByText('Three')).toBeNull();
    const more = screen.getByRole('button', { name: 'Show 2 more' });
    expect(more).toHaveAttribute('aria-expanded', 'false');
    fireEvent.click(more);
    expect(await screen.findByText('Four')).toBeInTheDocument();
    const less = screen.getByRole('button', { name: 'Show less' });
    expect(less).toHaveAttribute('aria-expanded', 'true');
    fireEvent.click(less);
    expect(screen.queryByText('Four')).toBeNull();
    expect(screen.getByText('Solo')).toBeInTheDocument();
    expect(screen.getAllByRole('button')).toHaveLength(1);
  });
});

describe('checklist and steps', () => {
  it('marks every status with a shape and a label, and boxes a failure detail in red', () => {
    draw([
      {
        type: 'checklist',
        block_id: 'c1',
        items: [
          { status: 'pass', spans: [text('lint')], meta: '12s' },
          { status: 'fail', spans: [text('unit')], detail: 'expected 1, got 2' },
          { status: 'warn', spans: [text('deps')], detail: '2 outdated' },
          { status: 'skip', spans: [text('e2e')] },
          { status: 'pending', spans: [text('deploy')] },
          { status: 'running', spans: [text('build')] },
        ],
      },
    ]);
    const list = screen.getByTestId('block-checklist');
    expect(within(list).getAllByRole('img').map((i) => i.getAttribute('aria-label'))).toEqual(['Passed', 'Failed', 'Warning', 'Skipped', 'Pending', 'Running']);
    expect(within(list).getByText('12s')).toBeInTheDocument();
    expect(within(list).getByText('unit').closest('span.flex-1')).toHaveClass('font-medium');
    expect(within(list).getByText('expected 1, got 2')).toHaveClass('bg-rt-red-bg');
    expect(within(list).getByText('2 outdated')).toHaveClass('bg-muted');
  });

  it('folds a long checklist', () => {
    draw([
      { type: 'checklist', block_id: 'c1', collapse_after: 1, items: [{ status: 'pass', spans: [text('a')] }, { status: 'pass', spans: [text('b')] }] },
    ]);
    expect(screen.queryByText('b')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Show 1 more' }));
    expect(screen.getByText('b')).toBeInTheDocument();
  });

  it('joins pipeline stages with a line that turns green past a passed one', () => {
    draw([
      {
        type: 'steps',
        block_id: 'st',
        items: [
          { status: 'pass', label: 'Build', meta: '1m' },
          { status: 'fail', label: 'Test' },
          { status: 'pending', label: 'Deploy' },
        ],
      },
    ]);
    const steps = within(screen.getByTestId('block-steps')).getAllByRole('listitem');
    expect(steps.map((s) => s.dataset.status)).toEqual(['pass', 'fail', 'pending']);
    expect(steps[0].querySelector('.bg-rt-green')).not.toBeNull();
    expect(steps[1].querySelector('.bg-border')).not.toBeNull();
    // The last stage has no line after it.
    expect(steps[2].querySelector('.h-0\\.5')).toBeNull();
    expect(within(steps[0]).getByText('1m')).toBeInTheDocument();
    expect(within(steps[1]).getByText('Test')).toHaveClass('font-medium');
  });
});

describe('timeline and agenda', () => {
  it('shows the time alone for today and the date before it otherwise', () => {
    draw([
      {
        type: 'timeline',
        block_id: 't1',
        collapse_after: 2,
        items: [
          { timestamp: at(21, 9), color: 'green', spans: [text('Deployed')], detail: 'by CI' },
          { timestamp: at(19, 15), color: 'red', spans: [text('Rolled back')] },
          { timestamp: at(18, 8), color: 'gray', spans: [text('Opened')] },
        ],
      },
    ]);
    const timeline = screen.getByTestId('block-timeline');
    const times = within(timeline).getAllByRole('listitem').map((li) => li.querySelector('time')!);
    expect(times[0]).toHaveTextContent(time(at(21, 9)));
    expect(times[0]).toHaveAttribute('dateTime', new Date(at(21, 9) * 1000).toISOString());
    expect(times[1]).toHaveTextContent(`${fmt(at(19, 15), { month: 'short', day: 'numeric' })}, ${time(at(19, 15))}`);
    expect(within(timeline).getByText('by CI')).toBeInTheDocument();
    expect(screen.queryByText('Opened')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Show 1 more' }));
    expect(screen.getByText('Opened')).toBeInTheDocument();
  });

  it('groups a schedule by day under Today, Tomorrow or the date', () => {
    draw([
      {
        type: 'timeline',
        block_id: 't1',
        variant: 'schedule',
        items: [
          { timestamp: at(21, 9), end: at(21, 10), color: 'blue', spans: [text('Standup')], label: 'Room 1' },
          { timestamp: at(21, 14), color: 'purple', spans: [text('Review')] },
          { timestamp: at(22, 9), color: 'green', spans: [text('Planning')] },
          { timestamp: at(24, 9), color: 'red', spans: [text('Retro')] },
        ],
      },
    ]);
    const agenda = screen.getByTestId('block-agenda');
    expect(within(agenda).getAllByRole('heading').map((h) => h.textContent)).toEqual(['Today', 'Tomorrow', dateLong(at(24, 9))]);
    expect(within(agenda).getAllByRole('heading')[1]).toHaveClass('mt-1.5');
    expect(within(agenda).getByText('Standup').closest('div.border-l-2')).toHaveClass('border-rt-blue');
    expect(within(agenda).getByText('Room 1')).toBeInTheDocument();
    const slots = agenda.querySelectorAll('time');
    expect(slots[0]).toHaveTextContent(`${time(at(21, 9))} – ${time(at(21, 10))}`);
    expect(slots[1]).toHaveTextContent(time(at(21, 14)));
  });

  it('draws an agenda block of its own, folded after collapse_after when a timeline asks', () => {
    draw([
      { type: 'agenda', block_id: 'a1', items: [{ timestamp: at(23, 9), color: 'gray', spans: [text('Offsite')] }] },
      {
        type: 'timeline',
        block_id: 't2',
        variant: 'schedule',
        collapse_after: 1,
        items: [
          { timestamp: at(21, 9), color: 'blue', spans: [text('First')] },
          { timestamp: at(21, 10), color: 'blue', spans: [text('Second')] },
        ],
      },
    ]);
    expect(screen.getByText('Offsite')).toBeInTheDocument();
    expect(screen.queryByText('Second')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Show 1 more' }));
    expect(screen.getByText('Second')).toBeInTheDocument();
  });

  it('draws an empty time rather than a broken one when a date cannot be drawn', () => {
    vi.mocked(formatDate).mockImplementation(() => undefined);
    draw([
      { type: 'timeline', block_id: 't1', items: [{ timestamp: at(21, 9), color: 'green', spans: [text('This morning')] }, { timestamp: at(1, 9), color: 'green', spans: [text('Earlier')] }] },
      { type: 'agenda', block_id: 'a1', items: [{ timestamp: at(25, 9), color: 'gray', spans: [text('Later')] }] },
      { type: 'event', block_id: 'e1', text: label('Launch'), start: at(21, 9), end: at(21, 10) },
      { type: 'event', block_id: 'e2', text: label('Solo'), start: at(21, 9) },
    ]);
    for (const t of screen.getByTestId('block-timeline').querySelectorAll('time')) expect(t).toHaveTextContent('');
    expect(within(screen.getByTestId('block-agenda')).getByRole('heading')).toHaveTextContent('');
    const [launch, solo] = screen.getAllByTestId('block-event');
    expect(within(launch).getByText('Launch').nextElementSibling).toHaveTextContent(/^–$/);
    expect(within(solo).getByText('Solo').nextElementSibling).toHaveTextContent('');
  });
});

describe('people', () => {
  it('lists people, a known person as a profile trigger with their picture', async () => {
    draw([
      {
        type: 'people',
        block_id: 'p1',
        variant: 'list',
        items: [
          { user: 'u-alice', name: 'Alice', label: 'Reviewer' },
          { user: 'u-ghost' },
          { name: 'Outside Olga' },
          {},
        ],
      },
    ]);
    const rows = within(screen.getByTestId('block-people')).getAllByRole('listitem');
    expect(within(rows[0]).getByText('Reviewer')).toBeInTheDocument();
    expect(within(rows[0]).getByText('Alice').closest('span.cursor-pointer')).not.toBeNull();
    // The picture comes from ex's own records, once the batch lookup answers.
    await waitFor(() => expect(rows[0].querySelector('img')).toHaveAttribute('src', 'https://cdn.ex.test/alice.png'));
    expect(mockApiFetch).toHaveBeenCalledWith('/api/v1/users/batch', expect.objectContaining({ body: JSON.stringify({ ids: ['u-alice', 'u-ghost'] }) }));
    expect(within(rows[2]).getByText('Outside Olga').closest('span.cursor-pointer')).toBeNull();
    expect(rows[3]).toBeInTheDocument();
  });

  it('stacks up to eight faces with a +N for the rest and names everyone', () => {
    const items = Array.from({ length: 10 }, (_, i) => (i === 0 ? { user: 'u-alice', name: 'Alice' } : i === 1 ? { user: 'u-nameless' } : i === 2 ? {} : { name: `P${i}` }));
    draw([
      { type: 'people', block_id: 'p1', variant: 'stack', items, text: label('are watching') },
      { type: 'people', block_id: 'p2', variant: 'stack', items: [{ name: 'Solo' }] },
    ]);
    const [stack, solo] = screen.getAllByTestId('block-people');
    const faces = within(stack).getByRole('img');
    expect(faces).toHaveAttribute('aria-label', 'Alice, , , P3, P4, P5, P6, P7, P8, P9');
    expect(within(stack).getByText('+2')).toBeInTheDocument();
    expect(within(stack).getByText('are watching')).toBeInTheDocument();
    expect(faces.querySelectorAll('span.cursor-pointer')).toHaveLength(2);
    expect(within(solo).queryByText(/^\+/)).toBeNull();
  });
});

describe('links', () => {
  it('links only to safe URLs, each with its icon, title and where it goes', () => {
    draw([
      {
        type: 'links',
        block_id: 'l1',
        items: [
          { url: 'https://ex.test/runbook', text: 'Runbook', label: 'ex.test', icon: 'file' },
          { url: 'https://ex.test/dash', text: 'Dashboard' },
          { url: 'javascript:alert(1)', text: 'Evil' },
        ],
      },
    ]);
    const links = within(screen.getByTestId('block-links')).getAllByRole('link');
    expect(links).toHaveLength(2);
    expect(links[0]).toHaveAttribute('href', 'https://ex.test/runbook');
    expect(links[0]).toHaveAttribute('target', '_blank');
    expect(within(links[0]).getByText('ex.test')).toBeInTheDocument();
    // No icon named: the link icon.
    expect(links[1].querySelectorAll('svg')).toHaveLength(2);
    expect(screen.queryByText('Evil')).toBeNull();
  });
});

describe('event and record', () => {
  it('draws an event with its date tile, range and facts', () => {
    draw([
      { type: 'event', block_id: 'e1', text: label('Launch'), start: at(21, 9), end: at(21, 11), items: [{ icon: 'map-pin', spans: [text('Room 1')] }] },
      { type: 'event', block_id: 'e2', text: label('Offsite'), start: at(21, 9), end: at(23, 17), items: [] },
      { type: 'event', block_id: 'e3', text: label('Instant'), start: at(21, 9), end: at(21, 9) },
    ]);
    const [launch, offsite, instant] = screen.getAllByTestId('block-event');
    const from = `${dateLong(at(21, 9))} · ${time(at(21, 9))}`;
    expect(launch).toHaveTextContent(`${from} – ${time(at(21, 11))}`);
    expect(launch.querySelector('time')).toHaveTextContent(`${fmt(at(21, 9), { month: 'short' })}21`);
    expect(within(launch).getByTestId('block-facts')).toHaveTextContent('Room 1');
    expect(offsite).toHaveTextContent(`${from} – ${dateLong(at(23, 17))} · ${time(at(23, 17))}`);
    expect(within(offsite).queryByTestId('block-facts')).toBeNull();
    expect(within(instant).getByText('Instant').nextElementSibling).toHaveTextContent(from);
  });

  it('draws a record with its tile, subtitle, badge and rows', () => {
    draw([
      {
        type: 'record',
        block_id: 'r1',
        text: label('Acme Corp'),
        subtitle: 'Enterprise lead',
        color: 'purple',
        badge: { text: 'Hot', color: 'red' },
        variant: 'grid',
        items: [{ label: 'Owner', spans: [text('Alice')] }],
      },
      { type: 'record', block_id: 'r2', text: label('Launch'), color: 'blue', icon: 'rocket' },
      { type: 'record', block_id: 'r3', text: label('Kickoff'), color: 'green', start: at(21, 9), end: at(21, 10), items: [] },
    ]);
    const [acme, launch, kickoff] = screen.getAllByTestId('block-record');
    // No icon: the name's initials on the tint.
    expect(within(acme).getByText('AC')).toHaveClass('bg-rt-purple-bg', 'text-rt-purple');
    expect(within(acme).getByText('Enterprise lead')).toBeInTheDocument();
    expect(within(acme).getByTestId('block-badge')).toHaveTextContent('Hot');
    expect(within(acme).getByTestId('block-details')).toHaveTextContent('Alice');
    expect(launch).toHaveTextContent('🚀');
    expect(within(launch).queryByTestId('block-details')).toBeNull();
    expect(kickoff.querySelector('time')).not.toBeNull();
    expect(kickoff).toHaveTextContent(`${dateLong(at(21, 9))} · ${time(at(21, 9))} – ${time(at(21, 10))}`);
  });
});

describe('quote and review', () => {
  it('draws stars, the words and who said them', async () => {
    const content = [{ type: 'paragraph' as const, spans: [text('Fast and friendly')] }];
    draw([
      { type: 'review', block_id: 'v1', content, rating: 4, author: { user: 'u-alice', name: 'Alice', label: 'Customer' } },
      { type: 'quote', block_id: 'v2', content, author: { name: 'Olga' } },
      { type: 'quote', block_id: 'v3', content, author: { label: 'Anonymous' } },
      { type: 'quote', block_id: 'v4', content, author: { user: 'u-nameless' } },
      { type: 'quote', block_id: 'v5', content },
    ]);
    const [review, named, anonymous, nameless, bare] = screen.getAllByTestId('block-review');
    const stars = within(review).getByRole('img', { name: '4 out of 5 stars' });
    expect(stars.querySelectorAll('.fill-current')).toHaveLength(4);
    expect(within(review).getByText('Alice').closest('span.cursor-pointer')).not.toBeNull();
    expect(within(review).getByText('Customer')).toBeInTheDocument();
    expect(within(named).getByText('Olga').closest('span.cursor-pointer')).toBeNull();
    expect(within(named).queryByRole('img', { name: /stars/ })).toBeNull();
    // No name: only the label, no empty face.
    expect(within(anonymous).getByText('Anonymous')).toBeInTheDocument();
    expect(within(anonymous).queryByText('Anonymous')!.parentElement!.children).toHaveLength(1);
    expect(nameless.querySelector('figcaption span.cursor-pointer')).not.toBeNull();
    expect(bare.querySelector('figcaption')).toBeNull();
    expect(mockApiFetch).toHaveBeenCalledWith('/api/v1/users/batch', expect.anything());
  });
});

describe('line items and bars', () => {
  it('lists lines then totals, the last total in bold', () => {
    draw([
      {
        type: 'line_items',
        block_id: 'li',
        items: [
          { text: 'Seats', label: '5 × $10', value: '$50' },
          { spans: [{ type: 'text', text: 'Support', bold: true }], value: '$20' },
          { text: 'Free trial' },
        ],
        totals: [
          { label: 'Tax', value: '$7' },
          { label: 'Total', value: '$77' },
        ],
      },
      { type: 'line_items', block_id: 'li2', items: [{ text: 'Only' }] },
    ]);
    const [invoice, bare] = screen.getAllByTestId('block-line-items');
    expect(within(invoice).getByText('5 × $10')).toBeInTheDocument();
    expect(within(invoice).getByText('Support')).toBeInTheDocument();
    expect(within(invoice).getByText('Total').parentElement).toHaveClass('font-semibold');
    expect(within(invoice).getByText('Tax').parentElement).toHaveClass('text-muted-foreground');
    expect(bare.querySelector('dl')).toBeNull();
  });

  it('sizes each bar against the largest and writes its number beside it', () => {
    draw([
      {
        type: 'bars',
        block_id: 'b1',
        text: label('Top errors'),
        unit: 'hits',
        items: [
          { text: 'Timeout', count: 40, color: 'red' },
          { text: 'Refused', count: 10, value: '10 (25%)', color: 'orange' },
          { text: 'Unknown', color: 'gray' },
        ],
      },
      { type: 'bars', block_id: 'b2', items: [{ text: 'Nothing', color: 'gray' }] },
    ]);
    const [ranked, empty] = screen.getAllByTestId('block-bars');
    expect(within(ranked).getByText('Top errors')).toBeInTheDocument();
    expect(within(ranked).getByText('40 hits')).toBeInTheDocument();
    expect(within(ranked).getByText('10 (25%)')).toBeInTheDocument();
    expect(within(ranked).getByText('0 hits')).toBeInTheDocument();
    const fills = [...ranked.querySelectorAll<HTMLElement>('.h-full')].map((f) => f.style.width);
    expect(fills).toEqual(['100%', '25%', '0%']);
    // All zero: every bar empty, never divided by zero.
    expect(empty.querySelector<HTMLElement>('.h-full')!.style.width).toBe('0%');
    expect(within(empty).getByText('0')).toBeInTheDocument();
  });
});

describe('list', () => {
  it('leads each row with a status mark, a picture, initials or an icon tile', async () => {
    draw([
      {
        type: 'list',
        block_id: 'l1',
        items: [
          { status: 'pass', text: 'Healthy' },
          { user: 'u-alice', name: 'Alice', label: 'On call' },
          { name: 'Outside Olga' },
          { icon: 'server', color: 'green', text: 'api-1', value: '12ms' },
          { icon: 'database', text: 'db-1', url: 'https://ex.test/db' },
          { icon: 'cloud', color: 'blue', text: 'cdn', url: 'https://ex.test/cdn' },
          { icon: 'lock', name: 'Named icon', text: 'vault' },
          { text: 'No lead', url: 'javascript:alert(1)' },
          { user: 'u-nameless' },
        ],
        footer: [
          { label: 'Up', value: '5' },
          { label: 'Total', value: '6' },
        ],
      },
    ]);
    const list = screen.getByTestId('block-list');
    const rows = within(list).getAllByRole('listitem');
    expect(list.querySelector('ul')).toHaveClass('divide-y');
    expect(within(rows[0]).getByRole('img', { name: 'Passed' })).toBeInTheDocument();
    expect(rows[1].querySelector('span.cursor-pointer')).not.toBeNull();
    expect(within(rows[1]).getByText('On call')).toBeInTheDocument();
    expect(rows[2].querySelector('span.cursor-pointer')).toBeNull();
    expect(within(rows[2]).getByText('O')).toBeInTheDocument();
    expect(within(rows[3]).getByText('12ms')).toBeInTheDocument();
    expect(rows[3].querySelector('.bg-rt-green-bg svg')).not.toBeNull();
    // A link row with a plain tile lightens it on hover; a tinted one keeps its tint.
    const db = within(rows[4]).getByRole('link');
    expect(db).toHaveAttribute('href', 'https://ex.test/db');
    expect(db.querySelector('.group-hover\\:bg-background')).not.toBeNull();
    expect(within(rows[4]).getByText('db-1')).toHaveClass('truncate', 'font-medium');
    expect(within(rows[5]).getByRole('link').querySelector('.bg-rt-blue-bg')).not.toHaveClass('group-hover:bg-background');
    // A named row with an icon leads with the icon.
    expect(rows[6].querySelector('.bg-muted svg')).not.toBeNull();
    // An unsafe url is no link at all.
    expect(within(rows[7]).queryByRole('link')).toBeNull();
    expect(within(rows[7]).getByText('No lead').previousElementSibling).toBeNull();
    expect(rows[8].querySelector('span.cursor-pointer')).not.toBeNull();
    expect(within(list).getByText('Total').parentElement).toHaveClass('font-semibold');
    expect(within(list).getByText('Up').parentElement).toHaveClass('text-muted-foreground');
  });

  it('copies a row value, else its title, else its words, beside the row and never inside its link', async () => {
    draw([
      {
        type: 'list',
        block_id: 'l1',
        variant: 'plain',
        items: [
          { text: 'Token', value: 'abc-123', copy: true },
          { text: 'Plain title', copy: true, url: 'https://ex.test/x' },
          { spans: [text('From spans')], copy: true },
          { text: 'No copy' },
        ],
      },
    ]);
    const list = screen.getByTestId('block-list');
    expect(list.querySelector('ul')).not.toHaveClass('divide-y');
    await click(screen.getByRole('button', { name: 'Copy Token' }));
    expect(copyToClipboard).toHaveBeenLastCalledWith('abc-123');
    const titled = screen.getByRole('button', { name: 'Copy Plain title' });
    expect(titled.closest('a')).toBeNull();
    await click(titled);
    expect(copyToClipboard).toHaveBeenLastCalledWith('Plain title');
    await click(screen.getByRole('button', { name: 'Copy From spans' }));
    expect(copyToClipboard).toHaveBeenLastCalledWith('From spans');
    expect(within(list).getAllByRole('button')).toHaveLength(3);
  });

  it('folds rows past collapse_after, above the footer', () => {
    draw([
      { type: 'list', block_id: 'l1', collapse_after: 1, items: [{ text: 'a' }, { text: 'b' }] },
    ]);
    expect(screen.queryByText('b')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Show 1 more' }));
    expect(screen.getByText('b')).toBeInTheDocument();
    expect(screen.getByTestId('block-list').querySelector('dl')).toBeNull();
  });
});

describe('changes', () => {
  it('says each change in words and marks what was added or removed', () => {
    draw([
      {
        type: 'changes',
        block_id: 'ch',
        items: [
          { label: 'Status', from: 'Open', to: 'Closed' },
          { label: 'Owner', to: 'Alice' },
          { label: 'Label', from: 'bug' },
        ],
      },
    ]);
    const changes = screen.getByTestId('block-changes');
    expect(within(changes).getByText('changed from Open to Closed')).toHaveClass('sr-only');
    expect(within(changes).getByText('added: Alice')).toBeInTheDocument();
    expect(within(changes).getByText('removed: bug')).toBeInTheDocument();
    expect(within(changes).getByText('Open')).toHaveClass('line-through');
    expect(within(changes).getAllByTestId('block-badge').map((b) => b.textContent)).toEqual(['Added', 'Removed']);
  });
});
