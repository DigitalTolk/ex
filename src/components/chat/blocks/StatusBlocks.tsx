import { Fragment, memo, useMemo, useState, type ReactNode } from 'react';
import {
  Activity,
  Bug,
  Building,
  Calendar,
  Check,
  Circle,
  CircleMinus,
  Clock,
  Cloud,
  Code,
  Cpu,
  ArrowRight,
  ChevronDown,
  Database,
  ExternalLink,
  DollarSign,
  File,
  FlaskConical,
  Folder,
  Gauge,
  GitBranch,
  GitCommitHorizontal,
  GitMerge,
  GitPullRequest,
  Globe,
  Hash,
  Info,
  Layers,
  Link,
  LoaderCircle,
  Lock,
  Mail,
  MapPin,
  MessageSquare,
  Monitor,
  Package,
  Phone,
  RotateCcw,
  Rocket,
  Server,
  Shield,
  Smartphone,
  Star,
  Tag,
  Terminal,
  Timer,
  TrendingDown,
  TrendingUp,
  TriangleAlert,
  User,
  Users,
  X,
  Zap,
  type LucideIcon,
} from 'lucide-react';
import type { Block, BlockBadge, BlockIconName, CheckStatus, RichColor } from '@/types';
import { HUE_TEXT, TINT } from '@/lib/card-tint';
import { cn } from '@/lib/utils';
import { Spans } from './RichText';
import { formatDate } from '@/lib/block-text';
import { externalHref } from '@/lib/url-safety';
import { useUsersBatch } from '@/hooks/useUsersBatch';
import { UserAvatar } from '@/components/UserAvatar';
import { PersonCard } from './mentions';
import { BlockIcon } from './BlockIcon';
import { RichText } from './RichText';
import { getInitials } from '@/lib/format';
import { CopyButton } from '@/components/ui/copy-button';
import type { RichSpan } from '@/types';

// The one drawing for each icon name the server allows (model.BlockIcons).
// A name the client doesn't know draws nothing rather than guessing.
const ICONS: Record<BlockIconName, LucideIcon> = {
  activity: Activity,
  alert: TriangleAlert,
  bug: Bug,
  building: Building,
  calendar: Calendar,
  check: Check,
  clock: Clock,
  cloud: Cloud,
  code: Code,
  cpu: Cpu,
  database: Database,
  dollar: DollarSign,
  file: File,
  flask: FlaskConical,
  folder: Folder,
  gauge: Gauge,
  'git-branch': GitBranch,
  'git-commit': GitCommitHorizontal,
  'git-merge': GitMerge,
  'git-pull-request': GitPullRequest,
  globe: Globe,
  hash: Hash,
  info: Info,
  layers: Layers,
  link: Link,
  lock: Lock,
  mail: Mail,
  'map-pin': MapPin,
  message: MessageSquare,
  monitor: Monitor,
  package: Package,
  phone: Phone,
  retry: RotateCcw,
  rocket: Rocket,
  server: Server,
  shield: Shield,
  smartphone: Smartphone,
  star: Star,
  tag: Tag,
  terminal: Terminal,
  timer: Timer,
  'trending-down': TrendingDown,
  'trending-up': TrendingUp,
  user: User,
  users: Users,
  x: X,
  zap: Zap,
};

function ItemIcon({ name, className }: { name?: BlockIconName; className?: string }) {
  const Icon = name ? ICONS[name] : undefined;
  return Icon ? <Icon className={cn('size-4 shrink-0', className)} aria-hidden /> : null;
}

// A solid fill per palette colour, for progress parts and legend dots.
const FILL: Record<RichColor, string> = {
  gray: 'bg-rt-gray',
  brown: 'bg-rt-brown',
  orange: 'bg-rt-orange',
  yellow: 'bg-rt-yellow',
  green: 'bg-rt-green',
  blue: 'bg-rt-blue',
  purple: 'bg-rt-purple',
  red: 'bg-rt-red',
};

// solid: a filled badge, for a badge that sits on a strip already tinted in
// its own colour (a card's band), where the light tint would vanish.
export function Badge({ badge, solid = false, className }: { badge: BlockBadge; solid?: boolean; className?: string }) {
  return (
    <span
      data-testid="block-badge"
      className={cn(
        'inline-flex shrink-0 items-center rounded-full px-2 text-xs font-semibold leading-5',
        solid ? cn(FILL[badge.color], 'text-background') : cn(TINT[badge.color], HUE_TEXT[badge.color]),
        className,
      )}
    >
      {badge.text}
    </span>
  );
}

// useFold shows a block's first rows and folds the rest behind a button,
// when the app asked for it (collapse_after). Folded rows aren't drawn at
// all, so a long checklist costs nothing until someone opens it.
function useFold(total: number, after?: number): { limit: number; control: ReactNode } {
  const [open, setOpen] = useState(false);
  if (!after || total <= after) return { limit: total, control: null };
  const hidden = total - after;
  return {
    limit: open ? total : after,
    control: (
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className="mt-1 inline-flex items-center gap-1 rounded-md py-0.5 pr-1.5 text-sm text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      >
        <ChevronDown className={cn('size-4 transition-transform motion-reduce:transition-none', open && 'rotate-180')} aria-hidden />
        {open ? 'Show less' : `Show ${hidden} more`}
      </button>
    ),
  };
}

// spansText is rich text as the plain words a reader sees, for copying.
function spansText(spans?: RichSpan[]): string {
  return (spans ?? [])
    .map((span) => {
      switch (span.type) {
        case 'text':
        case 'pill':
          return span.text;
        case 'user':
          return '@' + span.name;
        case 'channel':
          return '~' + span.name;
        case 'emoji':
          return `:${span.name}:`;
        case 'date':
          return formatDate(span.timestamp, span.format) ?? span.fallback ?? '';
      }
    })
    .join('');
}

// RowCopy copies a row's value: the one copy button the app uses everywhere.
function RowCopy({ value, label }: { value?: string; label?: string }) {
  if (!value) return null;
  return <CopyButton value={value} label={label ? `Copy ${label}` : 'Copy'} size="icon-xs" className="shrink-0 text-muted-foreground" />;
}

// Facts: short facts on one wrapping line, each led by its icon; as chips,
// each sits in a rounded box (tinted when it has a colour).
export const FactsBlock = memo(function FactsBlock({ block }: { block: Extract<Block, { type: 'facts' }> }) {
  const chips = block.variant === 'chips';
  return (
    <ul data-testid="block-facts" className={cn('flex min-w-0 flex-wrap items-center text-sm', chips ? 'gap-1.5' : 'gap-x-3.5 gap-y-1 text-muted-foreground')}>
      {block.items.map((item, index) => (
        <li
          key={index}
          className={cn(
            'inline-flex min-w-0 items-center gap-1.5',
            chips && 'rounded-full px-2.5 py-0.5',
            chips && (item.color ? cn(TINT[item.color], HUE_TEXT[item.color]) : 'bg-muted text-foreground'),
            !chips && item.color && HUE_TEXT[item.color],
          )}
        >
          <ItemIcon name={item.icon} />
          <span className="min-w-0 break-words">
            <Spans spans={item.spans} />
          </span>
        </li>
      ))}
    </ul>
  );
});

function formatCount(n: number): string {
  return Number.isInteger(n) ? n.toLocaleString() : n.toLocaleString(undefined, { maximumFractionDigits: 2 });
}

// Progress: one bar split into parts in their colours, a legend that names
// each part with its count (so the bar never rests on colour alone) and an
// optional caption. The parts share the bar by count; a total larger than
// their sum leaves the rest of the bar empty.
export const ProgressBlock = memo(function ProgressBlock({ block }: { block: Extract<Block, { type: 'progress' }> }) {
  const sum = block.items.reduce((acc, p) => acc + (p.count ?? 0), 0);
  const whole = Math.max(sum, block.total ?? 0);
  const summary = block.items.map((p) => `${formatCount(p.count ?? 0)} ${p.label ?? ''}`.trim()).join(', ');
  return (
    <div data-testid="block-progress" className="min-w-0 space-y-1.5">
      <div
        role="img"
        aria-label={block.text ? `${block.text.text}: ${summary}` : summary}
        className="flex h-1.5 w-full overflow-hidden rounded-full bg-muted"
      >
        {block.items.map((part, index) =>
          part.count ? (
            <div key={index} className={FILL[part.color]} style={{ width: `${((part.count / whole) * 100).toFixed(3)}%` }} />
          ) : null,
        )}
      </div>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs text-muted-foreground" aria-hidden>
        {block.items.map((part, index) => (
          <span key={index} className="inline-flex items-center gap-1.5">
            <span className={cn('size-2 rounded-full', FILL[part.color])} />
            {formatCount(part.count ?? 0)}
            {part.label ? ` ${part.label}` : ''}
          </span>
        ))}
        {block.text && <span>{block.text.text}</span>}
      </div>
    </div>
  );
});

// Stats: number tiles read at a glance. Two to a row in a narrow message,
// up to four when there is room (a container query, like columns).
export const StatsBlock = memo(function StatsBlock({ block }: { block: Extract<Block, { type: 'stats' }> }) {
  const wide = Math.min(block.items.length, 4);
  return (
    <div className="@container min-w-0" data-testid="block-stats">
      <div className={cn('grid grid-cols-2 gap-2', wide === 3 && '@md:grid-cols-3', wide === 4 && '@md:grid-cols-4', wide === 1 && 'grid-cols-1')}>
        {block.items.map((tile, index) => (
          <div key={index} className="min-w-0 rounded-lg bg-muted px-3 py-2.5">
            {(tile.label || tile.icon) && (
              <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
                <ItemIcon name={tile.icon} className="size-3.5" />
                <span className="truncate">{tile.label}</span>
              </div>
            )}
            <div className="mt-0.5 flex min-w-0 flex-wrap items-baseline gap-x-1.5">
              {tile.value && (
                <span className={cn('text-xl font-semibold leading-tight tabular-nums', tile.color && HUE_TEXT[tile.color])}>{tile.value}</span>
              )}
              {tile.suffix && <span className="text-sm text-muted-foreground">{tile.suffix}</span>}
              {tile.icons?.map((name, i) => <ItemIcon key={i} name={name} className="size-5 self-center" />)}
              {tile.badge && <Badge badge={tile.badge} className="self-center" />}
            </div>
            {tile.spark && tile.spark.length > 1 && <Sparkline values={tile.spark} color={tile.color} />}
            {tile.progress !== undefined && (
              <div
                role="progressbar"
                aria-valuemin={0}
                aria-valuemax={100}
                aria-valuenow={Math.round(tile.progress * 100)}
                aria-label={tile.label ? `${tile.label}: ${Math.round(tile.progress * 100)}%` : `${Math.round(tile.progress * 100)}%`}
                className="mt-2 h-1.5 w-full overflow-hidden rounded-full bg-background"
              >
                <div className={cn('h-full rounded-full', FILL[tile.color ?? 'blue'])} style={{ width: `${(tile.progress * 100).toFixed(1)}%` }} />
              </div>
            )}
          </div>
        ))}
      </div>
    </div>
  );
});

// Sparkline: a stats tile's trend, drawn from its numbers in a fixed box
// (no layout shift); the tile's value carries the reading, so the line is
// decoration for screen readers.
function Sparkline({ values, color }: { values: number[]; color?: RichColor }) {
  const min = Math.min(...values);
  const span = Math.max(...values) - min || 1;
  const points = values.map((v, i) => `${((i / (values.length - 1)) * 100).toFixed(2)},${(22 - ((v - min) / span) * 20).toFixed(2)}`).join(' ');
  return (
    <svg viewBox="0 0 100 24" preserveAspectRatio="none" className={cn('mt-1.5 h-6 w-full', color ? HUE_TEXT[color] : 'text-muted-foreground')} aria-hidden>
      <polyline points={points} fill="none" stroke="currentColor" strokeWidth={1.75} strokeLinejoin="round" strokeLinecap="round" vectorEffect="non-scaling-stroke" />
    </svg>
  );
}

// Details: label and value rows, labels in their own column on the left.
// A phone stacks each label over its value.
// As a grid, two pairs sit side by side when there's room (a container
// query), each label over its value.
export const DetailsBlock = memo(function DetailsBlock({ block }: { block: Extract<Block, { type: 'details' }> }) {
  const { limit, control } = useFold(block.items.length, block.collapse_after);
  const rows = block.items.slice(0, limit);
  if (block.variant === 'grid') {
    return (
      <div className="@container min-w-0" data-testid="block-details">
        <dl className="grid grid-cols-1 gap-x-6 gap-y-2.5 text-sm @md:grid-cols-2">
          {rows.map((row, index) => (
            <div key={index} className="min-w-0">
              <dt className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
                <ItemIcon name={row.icon} className="size-3.5" />
                <span className="break-words">{row.label}</span>
              </dt>
              <dd className="flex min-w-0 items-center gap-1 break-words">
                <span className="min-w-0">{row.spans && <Spans spans={row.spans} />}</span>
                {row.copy && <RowCopy value={spansText(row.spans)} label={row.label} />}
              </dd>
            </div>
          ))}
        </dl>
        {control}
      </div>
    );
  }
  return (
    <div className="min-w-0">
    <dl data-testid="block-details" className="grid min-w-0 grid-cols-[minmax(0,max-content)_minmax(0,1fr)] gap-x-6 gap-y-1.5 text-sm mobile:grid-cols-1 mobile:gap-y-0.5">
      {rows.map((row, index) => (
        <div key={index} className="contents">
          <dt className="flex min-w-0 items-center gap-1.5 text-muted-foreground mobile:mt-1.5">
            <ItemIcon name={row.icon} />
            <span className="break-words">{row.label}</span>
          </dt>
          <dd className="flex min-w-0 items-center gap-1 break-words">
            <span className="min-w-0">{row.spans && <Spans spans={row.spans} />}</span>
            {row.copy && <RowCopy value={spansText(row.spans)} label={row.label} />}
          </dd>
        </div>
      ))}
    </dl>
    {control}
    </div>
  );
});

// Checklist marks: a shape AND a colour for each status, and a label for
// screen readers, so no status rests on colour alone.
const CHECK: Record<CheckStatus, { icon: LucideIcon; className: string; label: string }> = {
  pass: { icon: Check, className: 'text-rt-green', label: 'Passed' },
  fail: { icon: X, className: 'text-rt-red', label: 'Failed' },
  warn: { icon: TriangleAlert, className: 'text-rt-yellow', label: 'Warning' },
  skip: { icon: CircleMinus, className: 'text-muted-foreground', label: 'Skipped' },
  pending: { icon: Circle, className: 'text-muted-foreground', label: 'Pending' },
  // Spins only for people who haven't asked for less motion.
  running: { icon: LoaderCircle, className: 'text-rt-blue motion-safe:animate-spin', label: 'Running' },
};

// Checklist: one row per item, its mark, text and time; a failed item's
// detail sits under it in a tinted monospace box.
export const ChecklistBlock = memo(function ChecklistBlock({ block }: { block: Extract<Block, { type: 'checklist' }> }) {
  const { limit, control } = useFold(block.items.length, block.collapse_after);
  return (
    <div className="min-w-0">
    <ul data-testid="block-checklist" className="min-w-0 divide-y divide-border text-sm">
      {block.items.slice(0, limit).map((item, index) => {
        const mark = CHECK[item.status];
        const Icon = mark.icon;
        return (
          <li key={index} className="py-1.5 first:pt-0 last:pb-0" data-status={item.status}>
            <div className="flex min-w-0 items-start gap-2">
              <Icon className={cn('mt-0.5 size-4 shrink-0', mark.className)} role="img" aria-label={mark.label} />
              <span className={cn('min-w-0 flex-1 break-words', item.status === 'fail' && 'font-medium')}>
                <Spans spans={item.spans} />
              </span>
              {item.meta && <span className="shrink-0 text-xs leading-5 text-muted-foreground tabular-nums">{item.meta}</span>}
            </div>
            {item.detail && (
              <pre
                className={cn(
                  'mt-1.5 ml-6 overflow-x-auto rounded-md px-2.5 py-1.5 font-mono text-xs whitespace-pre-wrap break-words',
                  item.status === 'fail' ? TINT.red : 'bg-muted',
                )}
              >
                {item.detail}
              </pre>
            )}
          </li>
        );
      })}
    </ul>
    {control}
    </div>
  );
});

// Steps: a pipeline's stages in a row, joined by a line that turns green
// past a stage that passed; stacked when the message is narrow.
export const StepsBlock = memo(function StepsBlock({ block }: { block: Extract<Block, { type: 'steps' }> }) {
  return (
    <div className="@container min-w-0" data-testid="block-steps">
      <ol className="flex flex-col gap-2 @md:flex-row @md:gap-0">
        {block.items.map((step, index) => {
          const mark = CHECK[step.status];
          const Icon = mark.icon;
          const last = index === block.items.length - 1;
          return (
            <li key={index} className="flex min-w-0 items-center gap-2 @md:flex-1 @md:flex-col @md:items-start @md:gap-1.5" data-status={step.status}>
              <div className="flex items-center @md:w-full">
                <span className="flex size-6 shrink-0 items-center justify-center rounded-full bg-muted">
                  <Icon className={cn('size-3.5', mark.className)} role="img" aria-label={mark.label} />
                </span>
                {!last && <span className={cn('mx-2 hidden h-0.5 flex-1 rounded-full @md:block', step.status === 'pass' ? 'bg-rt-green' : 'bg-border')} />}
              </div>
              <div className="min-w-0 @md:pr-2">
                <div className={cn('text-sm break-words', step.status === 'fail' && 'font-medium')}>{step.label}</div>
                {step.meta && <div className="text-xs text-muted-foreground tabular-nums">{step.meta}</div>}
              </div>
            </li>
          );
        })}
      </ol>
    </div>
  );
});

// An event's time for a timeline: the time alone today, with the date
// before that; always in the reader's own zone.
function whenShort(seconds: number): string {
  const at = new Date(seconds * 1000);
  return at.toDateString() === new Date().toDateString() ? (formatDate(seconds, '{time}') ?? '') : (formatDate(seconds, '{date_short}, {time}') ?? '');
}

// Timeline: events down a line, each with its time and a dot in its colour.
export const TimelineBlock = memo(function TimelineBlock({ block }: { block: Extract<Block, { type: 'timeline' }> }) {
  if (block.variant === 'schedule') return <AgendaBlock block={{ type: 'agenda', block_id: block.block_id, items: block.items }} collapseAfter={block.collapse_after} />;
  return <TimelineEvents block={block} />;
});

function TimelineEvents({ block }: { block: Extract<Block, { type: 'timeline' }> }) {
  const { limit, control } = useFold(block.items.length, block.collapse_after);
  return (
    <div className="min-w-0">
    <ol data-testid="block-timeline" className="ml-1.5 min-w-0 border-l border-border text-sm">
      {block.items.slice(0, limit).map((event, index) => (
        <li key={index} className="relative pb-2.5 pl-4 last:pb-0">
          <span className={cn('absolute -left-1.5 top-1.5 size-2.5 rounded-full ring-2 ring-background', FILL[event.color])} aria-hidden />
          <div className="flex min-w-0 items-baseline gap-2">
            <time dateTime={new Date(event.timestamp * 1000).toISOString()} className="shrink-0 text-xs text-muted-foreground tabular-nums">
              {whenShort(event.timestamp)}
            </time>
            <span className="min-w-0 break-words">
              <Spans spans={event.spans} />
            </span>
          </div>
          {event.detail && <div className="mt-0.5 text-xs break-words text-muted-foreground">{event.detail}</div>}
        </li>
      ))}
    </ol>
    {control}
    </div>
  );
}

// The most pictures a stack shows before "+N".
const STACK_MAX = 8;

// People: pictures come from ex's own user records (one batched, cached
// lookup per block), never from a URL in the payload.
export const PeopleBlock = memo(function PeopleBlock({ block }: { block: Extract<Block, { type: 'people' }> }) {
  const ids = useMemo(() => block.items.flatMap((p) => (p.user ? [p.user] : [])), [block.items]);
  const { map } = useUsersBatch(ids);
  const avatar = (user?: string) => (user ? map.get(user)?.avatarURL : undefined);
  if (block.variant === 'stack') {
    const shown = block.items.slice(0, STACK_MAX);
    const more = block.items.length - shown.length;
    const names = block.items.map((p) => p.name).join(', ');
    return (
      <div data-testid="block-people" className="flex min-w-0 items-center gap-2.5">
        <div className="flex -space-x-2" role="img" aria-label={names} title={names}>
          {shown.map((p, index) => {
            const face = (
              <span className="block rounded-full ring-2 ring-background">
                <UserAvatar displayName={p.name ?? ''} avatarURL={avatar(p.user)} className="h-7 w-7" maxInitials={1} />
              </span>
            );
            return p.user ? (
              <PersonCard key={index} userId={p.user} name={p.name ?? ''} className="inline-block cursor-pointer">
                {face}
              </PersonCard>
            ) : (
              <span key={index}>{face}</span>
            );
          })}
          {more > 0 && (
            <span className="flex h-7 min-w-7 items-center justify-center rounded-full bg-muted px-1.5 text-xs font-medium ring-2 ring-background">+{more}</span>
          )}
        </div>
        {block.text && <span className="min-w-0 text-sm text-muted-foreground">{block.text.text}</span>}
      </div>
    );
  }
  return (
    <ul data-testid="block-people" className="grid min-w-0 grid-cols-1 gap-2 @container">
      {block.items.map((p, index) => (
        <li key={index} className="flex min-w-0 items-center gap-2.5">
          {p.user ? (
            <PersonCard userId={p.user} name={p.name ?? ''} className="flex min-w-0 cursor-pointer items-center gap-2.5 hover:underline">
              <UserAvatar displayName={p.name ?? ''} avatarURL={avatar(p.user)} className="h-7 w-7" maxInitials={1} />
              <span className="min-w-0 truncate text-sm font-medium">{p.name}</span>
            </PersonCard>
          ) : (
            <>
              <UserAvatar displayName={p.name ?? ''} className="h-7 w-7" maxInitials={1} />
              <span className="min-w-0 truncate text-sm font-medium">{p.name}</span>
            </>
          )}
          {p.label && <span className="min-w-0 truncate text-sm text-muted-foreground">{p.label}</span>}
        </li>
      ))}
    </ul>
  );
});

// Links: each a row with its icon, title and where it goes. Opens in a new
// tab; nothing about the page is fetched.
export const LinksBlock = memo(function LinksBlock({ block }: { block: Extract<Block, { type: 'links' }> }) {
  return (
    <ul data-testid="block-links" className="min-w-0 space-y-0.5">
      {block.items.map((link, index) => {
        const href = externalHref(link.url);
        if (!href) return null;
        return (
          <li key={index}>
            <a
              href={href}
              target="_blank"
              rel="noreferrer noopener"
              className="group -mx-1.5 flex min-w-0 items-center gap-2.5 rounded-md px-1.5 py-1 hover:bg-muted focus-visible:outline-2 focus-visible:outline-ring"
            >
              <span className="flex size-8 shrink-0 items-center justify-center rounded-md bg-muted group-hover:bg-background">
                <ItemIcon name={link.icon ?? 'link'} />
              </span>
              <span className="min-w-0 flex-1">
                <span className="block truncate text-sm font-medium">{link.text}</span>
                {link.label && <span className="block truncate text-xs text-muted-foreground">{link.label}</span>}
              </span>
              <ExternalLink className="size-3.5 shrink-0 text-muted-foreground" aria-hidden />
            </a>
          </li>
        );
      })}
    </ul>
  );
});

// An event's time range in the reader's zone: one date when it starts and
// ends the same day.
function eventRange(start: number, end?: number): string {
  const from = formatDate(start, '{date_long} · {time}') ?? '';
  if (!end || end === start) return from;
  const sameDay = new Date(start * 1000).toDateString() === new Date(end * 1000).toDateString();
  return `${from} – ${formatDate(end, sameDay ? '{time}' : '{date_long} · {time}') ?? ''}`;
}

// A calendar-page tile for a day, in the reader's zone.
function DateTile({ seconds }: { seconds: number }) {
  const at = new Date(seconds * 1000);
  return (
    <time dateTime={at.toISOString()} className="flex w-12 shrink-0 flex-col overflow-hidden rounded-lg border border-border text-center">
      <span className={cn('py-0.5 text-xs font-semibold uppercase', TINT.red, HUE_TEXT.red)}>{at.toLocaleString(undefined, { month: 'short' })}</span>
      <span className="py-1 text-xl font-semibold leading-tight tabular-nums">{at.getDate()}</span>
    </time>
  );
}

// Event: a date tile, the title, the time range and its facts.
export const EventBlock = memo(function EventBlock({ block }: { block: Extract<Block, { type: 'event' }> }) {
  return (
    <div data-testid="block-event" className="flex min-w-0 gap-3">
      <DateTile seconds={block.start} />
      <div className="min-w-0 flex-1 space-y-1">
        <div className="text-sm font-semibold break-words">{block.text.text}</div>
        <div className="text-sm text-muted-foreground">{eventRange(block.start, block.end)}</div>
        {block.items?.length ? <FactsBlock block={{ type: 'facts', block_id: block.block_id + '-facts', variant: 'inline', items: block.items }} /> : null}
      </div>
    </div>
  );
});

// Record: one tracked thing (a lead, a candidate, an order) with its tile,
// title, subtitle, status badge and rows.
export const RecordBlock = memo(function RecordBlock({ block }: { block: Extract<Block, { type: 'record' }> }) {
  return (
    <div data-testid="block-record" className="min-w-0 space-y-2.5">
      <div className="flex min-w-0 items-center gap-3">
        {block.start ? (
          <DateTile seconds={block.start} />
        ) : (
          <span
            className={cn('flex size-10 shrink-0 items-center justify-center rounded-lg text-base font-semibold', TINT[block.color], HUE_TEXT[block.color])}
            aria-hidden
          >
            {block.icon ? <BlockIcon icon={block.icon} size="md" /> : getInitials(block.text.text).slice(0, 2)}
          </span>
        )}
        <div className="min-w-0 flex-1">
          <div className="truncate text-sm font-semibold">{block.text.text}</div>
          {block.start ? (
            <div className="text-sm text-muted-foreground">{eventRange(block.start, block.end)}</div>
          ) : null}
          {block.subtitle && <div className="truncate text-sm text-muted-foreground">{block.subtitle}</div>}
        </div>
        {block.badge && <Badge badge={block.badge} />}
      </div>
      {block.items?.length ? <DetailsBlock block={{ type: 'details', block_id: block.block_id + '-rows', variant: block.variant, items: block.items }} /> : null}
    </div>
  );
});

// Stars for a rating: the count is in the label, so it never rests on the
// fill alone.
function Stars({ rating }: { rating: number }) {
  return (
    <div className="flex gap-0.5" role="img" aria-label={`${rating} out of 5 stars`}>
      {[1, 2, 3, 4, 5].map((n) => (
        <Star key={n} className={cn('size-4', n <= rating ? 'fill-current text-rt-yellow' : 'text-muted-foreground/40')} aria-hidden />
      ))}
    </div>
  );
}

// Quote (and review, its ready-made form): what someone said, an optional
// rating and who they are.
export const ReviewBlock = memo(function ReviewBlock({ block }: { block: Extract<Block, { type: 'review' | 'quote' }> }) {
  const author = block.author;
  const authorID = author?.user;
  const ids = useMemo(() => (authorID ? [authorID] : []), [authorID]);
  const { map } = useUsersBatch(ids);
  const name = author?.name ?? '';
  const face = <UserAvatar displayName={name} avatarURL={author?.user ? map.get(author.user)?.avatarURL : undefined} className="h-6 w-6" maxInitials={1} />;
  return (
    <figure data-testid="block-review" className="min-w-0 space-y-2 border-l-2 border-border pl-3">
      {block.rating ? <Stars rating={block.rating} /> : null}
      <blockquote className="text-sm">
        <RichText content={block.content} />
      </blockquote>
      {author && (
        <figcaption className="flex min-w-0 items-center gap-2 text-sm">
          {author.user ? (
            <PersonCard userId={author.user} name={name} className="flex min-w-0 cursor-pointer items-center gap-2 hover:underline">
              {face}
              <span className="truncate font-medium">{name}</span>
            </PersonCard>
          ) : (
            name && (
              <>
                {face}
                <span className="truncate font-medium">{name}</span>
              </>
            )
          )}
          {author.label && <span className="truncate text-muted-foreground">{author.label}</span>}
        </figcaption>
      )}
    </figure>
  );
});

// Line items: each line with its note and amount, then the totals; the last
// total is the one that matters, so it is the bold one.
export const LineItemsBlock = memo(function LineItemsBlock({ block }: { block: Extract<Block, { type: 'line_items' }> }) {
  const totals = block.totals ?? [];
  return (
    <div data-testid="block-line-items" className="min-w-0 text-sm">
      <ul className="divide-y divide-border">
        {block.items.map((line, index) => (
          <li key={index} className="flex min-w-0 items-baseline gap-3 py-1.5 first:pt-0">
            <span className="min-w-0 flex-1 break-words">{line.spans ? <Spans spans={line.spans} /> : line.text}</span>
            {line.label && <span className="shrink-0 text-xs text-muted-foreground">{line.label}</span>}
            {line.value && <span className="shrink-0 tabular-nums">{line.value}</span>}
          </li>
        ))}
      </ul>
      {totals.length > 0 && (
        <dl className="mt-1.5 space-y-1 border-t-2 border-border pt-1.5">
          {totals.map((t, index) => {
            const last = index === totals.length - 1;
            return (
              <div key={index} className={cn('flex items-baseline justify-between gap-3', last ? 'text-base font-semibold' : 'text-muted-foreground')}>
                <dt>{t.label}</dt>
                <dd className="tabular-nums">{t.value}</dd>
              </div>
            );
          })}
        </dl>
      )}
    </div>
  );
});

// Bars: a ranked list; each bar is sized against the largest count, and the
// number is written beside its label, so the bar is never the only reading.
export const BarsBlock = memo(function BarsBlock({ block }: { block: Extract<Block, { type: 'bars' }> }) {
  const max = Math.max(0, ...block.items.map((b) => b.count ?? 0));
  return (
    <div data-testid="block-bars" className="min-w-0 space-y-2">
      {block.text && <div className="text-sm font-medium">{block.text.text}</div>}
      <ul className="space-y-2">
        {block.items.map((bar, index) => (
          <li key={index} className="min-w-0 space-y-1">
            <div className="flex min-w-0 items-baseline justify-between gap-3 text-sm">
              <span className="min-w-0 truncate">{bar.text}</span>
              <span className="shrink-0 text-muted-foreground tabular-nums">
                {bar.value || formatCount(bar.count ?? 0)}
                {block.unit && !bar.value ? ` ${block.unit}` : ''}
              </span>
            </div>
            <div className="h-2 w-full overflow-hidden rounded-full bg-muted" aria-hidden>
              <div className={cn('h-full rounded-full', FILL[bar.color])} style={{ width: `${max > 0 ? (((bar.count ?? 0) / max) * 100).toFixed(2) : 0}%` }} />
            </div>
          </li>
        ))}
      </ul>
    </div>
  );
});

// An agenda day's heading: Today, Tomorrow, or the date, in the reader's zone.
function dayHeading(seconds: number): string {
  const day = new Date(seconds * 1000).toDateString();
  const today = new Date();
  const tomorrow = new Date(today.getFullYear(), today.getMonth(), today.getDate() + 1);
  if (day === today.toDateString()) return 'Today';
  if (day === tomorrow.toDateString()) return 'Tomorrow';
  return formatDate(seconds, '{date_long}') ?? '';
}

// Agenda: slots grouped by day, each with its time range and a bar in its
// colour.
export const AgendaBlock = memo(function AgendaBlock({ block, collapseAfter }: { block: Extract<Block, { type: 'agenda' }>; collapseAfter?: number }) {
  const { limit, control } = useFold(block.items.length, collapseAfter);
  const days: { heading: string; slots: typeof block.items }[] = [];
  for (const slot of block.items.slice(0, limit)) {
    const heading = dayHeading(slot.timestamp);
    const last = days[days.length - 1];
    if (last && last.heading === heading) last.slots.push(slot);
    else days.push({ heading, slots: [slot] });
  }
  // One grid for every day: the time column is as wide as the longest
  // range, so 12-hour times never wrap and every row lines up.
  return (
    <div className="min-w-0">
    <div data-testid="block-agenda" className="grid min-w-0 grid-cols-[max-content_minmax(0,1fr)] gap-x-3 gap-y-1.5 text-sm">
      {days.map((day, d) => (
        <Fragment key={d}>
          <h4 className={cn('col-span-2 text-xs font-semibold tracking-wide text-muted-foreground uppercase', d > 0 && 'mt-1.5')}>{day.heading}</h4>
          {day.slots.map((slot, index) => (
            <Fragment key={index}>
              <time dateTime={new Date(slot.timestamp * 1000).toISOString()} className="whitespace-nowrap text-muted-foreground tabular-nums">
                {formatDate(slot.timestamp, '{time}')}
                {slot.end ? ` – ${formatDate(slot.end, '{time}')}` : ''}
              </time>
              <div className={cn('min-w-0 border-l-2 pl-2.5', BORDER[slot.color])}>
                <div className="break-words">
                  <Spans spans={slot.spans} />
                </div>
                {slot.label && <div className="truncate text-xs text-muted-foreground">{slot.label}</div>}
              </div>
            </Fragment>
          ))}
        </Fragment>
      ))}
    </div>
    {control}
    </div>
  );
});

// A left border per palette colour, for agenda slots.
const BORDER: Record<RichColor, string> = {
  gray: 'border-rt-gray',
  brown: 'border-rt-brown',
  orange: 'border-rt-orange',
  yellow: 'border-rt-yellow',
  green: 'border-rt-green',
  blue: 'border-rt-blue',
  purple: 'border-rt-purple',
  red: 'border-rt-red',
};

// List: general rows. Each may lead with an icon tile (tinted when it has a
// colour), a person's picture (their profile card on click) or a status
// mark; has a title and a second line; may end with a value; and may be a
// link as a whole. Footer rows close it, the last one bold.
export const ListBlock = memo(function ListBlock({ block }: { block: Extract<Block, { type: 'list' }> }) {
  const ids = useMemo(() => block.items.flatMap((r) => (r.user ? [r.user] : [])), [block.items]);
  const { map } = useUsersBatch(ids);
  const footer = block.footer ?? [];
  const { limit, control } = useFold(block.items.length, block.collapse_after);
  return (
    <div data-testid="block-list" className="min-w-0 text-sm">
      <ul className={cn(block.variant !== 'plain' && 'divide-y divide-border')}>
        {block.items.slice(0, limit).map((row, index) => {
          const href = row.url ? externalHref(row.url) : undefined;
          const lead = row.status ? (
            (() => {
              const mark = CHECK[row.status];
              const Icon = mark.icon;
              return <Icon className={cn('size-4 shrink-0', mark.className)} role="img" aria-label={mark.label} />;
            })()
          ) : row.user ? (
            <PersonCard userId={row.user} name={row.name ?? ''} className="inline-flex shrink-0 cursor-pointer">
              <UserAvatar displayName={row.name ?? ''} avatarURL={map.get(row.user)?.avatarURL} className="h-8 w-8" maxInitials={1} />
            </PersonCard>
          ) : row.name && !row.icon ? (
            <UserAvatar displayName={row.name} className="h-8 w-8" maxInitials={1} />
          ) : row.icon ? (
            <span
              className={cn(
                'flex size-8 shrink-0 items-center justify-center rounded-md',
                row.color ? cn(TINT[row.color], HUE_TEXT[row.color]) : 'bg-muted',
                href && !row.color && 'group-hover:bg-background',
              )}
            >
              <ItemIcon name={row.icon} />
            </span>
          ) : null;
          const body = (
            <>
              {lead}
              <span className="min-w-0 flex-1">
                <span className={cn('block break-words', href && 'truncate font-medium')}>{row.spans ? <Spans spans={row.spans} /> : row.text}</span>
                {row.label && <span className="block truncate text-xs text-muted-foreground">{row.label}</span>}
              </span>
              {row.value && <span className="shrink-0 tabular-nums">{row.value}</span>}
              {href && <ExternalLink className="size-3.5 shrink-0 text-muted-foreground" aria-hidden />}
            </>
          );
          // The copy button sits beside the row, never inside its link, and
          // copies the words the row shows.
          const shown = row.spans ? spansText(row.spans) : row.text;
          const copy = row.copy ? <RowCopy value={row.value || shown} label={shown} /> : null;
          return (
            <li key={index} className={cn('flex min-w-0 items-center gap-1', block.variant === 'plain' ? 'py-1' : 'py-1.5 first:pt-0 last:pb-0')}>
              {href ? (
                <a
                  href={href}
                  target="_blank"
                  rel="noreferrer noopener"
                  className="group -mx-1.5 flex min-w-0 flex-1 items-center gap-2.5 rounded-md px-1.5 py-0.5 hover:bg-muted focus-visible:outline-2 focus-visible:outline-ring"
                >
                  {body}
                </a>
              ) : (
                <div className="flex min-w-0 flex-1 items-center gap-2.5">{body}</div>
              )}
              {copy}
            </li>
          );
        })}
      </ul>
      {control}
      {footer.length > 0 && (
        <dl className="mt-1.5 space-y-1 border-t-2 border-border pt-1.5">
          {footer.map((t, index) => {
            const last = index === footer.length - 1;
            return (
              <div key={index} className={cn('flex items-baseline justify-between gap-3', last ? 'text-base font-semibold' : 'text-muted-foreground')}>
                <dt>{t.label}</dt>
                <dd className="tabular-nums">{t.value}</dd>
              </div>
            );
          })}
        </dl>
      )}
    </div>
  );
});

// Changes: what changed, before and after. A removed value is struck
// through, an added one marked, and every row says it in words for screen
// readers, so nothing rests on the line-through or the arrow alone.
export const ChangesBlock = memo(function ChangesBlock({ block }: { block: Extract<Block, { type: 'changes' }> }) {
  return (
    <dl data-testid="block-changes" className="grid min-w-0 grid-cols-[minmax(0,max-content)_minmax(0,1fr)] gap-x-6 gap-y-1.5 text-sm mobile:grid-cols-1 mobile:gap-y-0.5">
      {block.items.map((row, index) => {
        const said = row.from && row.to ? `changed from ${row.from} to ${row.to}` : row.to ? `added: ${row.to}` : `removed: ${row.from}`;
        return (
          <div key={index} className="contents">
            <dt className="min-w-0 break-words text-muted-foreground mobile:mt-1.5">{row.label}</dt>
            <dd className="flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-0.5">
              <span className="sr-only">{said}</span>
              <span className="contents" aria-hidden>
                {row.from && <span className="break-words text-muted-foreground line-through">{row.from}</span>}
                {row.from && row.to && <ArrowRight className="size-3.5 shrink-0 text-muted-foreground" />}
                {row.to && <span className="break-words font-medium">{row.to}</span>}
                {!row.from && <Badge badge={{ text: 'Added', color: 'green' }} />}
                {!row.to && <Badge badge={{ text: 'Removed', color: 'red' }} />}
              </span>
            </dd>
          </div>
        );
      })}
    </dl>
  );
});
