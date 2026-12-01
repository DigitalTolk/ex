import { useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { Check, ExternalLink, FolderKanban, Images, Plus, RefreshCw } from 'lucide-react';
import { PageContainer } from '@/components/layout/PageContainer';
import { Button, buttonVariants } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Skeleton } from '@/components/ui/skeleton';
import { useAuth } from '@/context/AuthContext';
import { useDocumentTitle } from '@/hooks/useDocumentTitle';
import {
  useCreateProject,
  useProjectSource,
  useProjects,
  useSyncProjects,
  type ProjectSource,
  type ProjectSummary,
} from '@/hooks/useProjects';
import { externalHref } from '@/lib/url-safety';
import { showToast } from '@/lib/toast';
import { formatRelative } from '@/lib/format';
import { isStale } from '@/lib/project-screens';

// ProjectsPage lists the team's products with their design references
// (plan-projects-design.md §1). A project here is the same one coding tasks
// learn: its repos plus what the design agent copies from — app link, notes
// and labelled screenshots of real pages.
export default function ProjectsPage() {
  useDocumentTitle('Projects');
  const { data: projects, isLoading } = useProjects();
  const { data: source } = useProjectSource();
  const [creating, setCreating] = useState(false);
  // Only an admin adds a project (the server refuses anyone else too), and
  // only while projects are ex's own: with CliffHub on they are its systems,
  // added and removed there. Null means the source answered "ex's own".
  const isAdmin = useAuth().user?.systemRole === 'admin';
  const canAdd = isAdmin && source === null;
  const all = projects ?? [];

  return (
    <PageContainer
      title="Projects"
      description="Your products and what they look like. The design agent copies these screenshots and notes so mockups match the real app — pick a project in chat with /."
      actions={
        canAdd &&
        !creating && (
          <Button size="sm" onClick={() => setCreating(true)}>
            <Plus aria-hidden="true" />
            New project
          </Button>
        )
      }
    >
      {source && <SourceBar source={source} />}
      {creating && (
        <div className="mb-5">
          <CreateProjectForm onDone={() => setCreating(false)} />
        </div>
      )}

      {isLoading && (
        <div className="space-y-2" data-testid="projects-loading">
          {Array.from({ length: 3 }).map((_, i) => (
            <Skeleton key={i} className="h-[68px] w-full rounded-xl" />
          ))}
        </div>
      )}

      {!isLoading && all.length === 0 && !creating && (
        <div className="py-12 text-center text-muted-foreground" data-testid="projects-empty">
          <FolderKanban className="mx-auto mb-3 h-8 w-8" aria-hidden="true" />
          <p>
            {source
              ? 'No projects yet. Add a system with a project type in CliffHub and it shows up here.'
              : 'No projects yet. Add one, upload a few screenshots of its main pages, and the design agent can mock up changes that look like it.'}
          </p>
        </div>
      )}

      {all.length > 0 && (
        <div className="divide-y divide-border/60 overflow-hidden rounded-xl border border-border/60 bg-card">
          {all.map((p) => (
            <ProjectRow key={p.key} project={p} />
          ))}
        </div>
      )}
    </PageContainer>
  );
}

// SourceBar says projects are CliffHub's systems, when they last synced, and
// offers an immediate sync (the poll runs every minute anyway).
function SourceBar({ source }: { source: ProjectSource }) {
  const sync = useSyncProjects();
  const newHref = externalHref(source.newURL);
  return (
    <div
      className="mb-4 flex flex-wrap items-center gap-x-3 gap-y-2 rounded-xl border border-border/60 bg-card px-4 py-3 text-sm"
      data-testid="project-source"
    >
      <p className="min-w-0 flex-1 text-muted-foreground">
        Projects are CliffHub systems, added and removed there. Screens and themes added to them here are saved to CliffHub too.
        {source.lastError ? (
          <span className="block text-destructive" role="alert">
            Last sync failed: {source.lastError}
          </span>
        ) : (
          source.lastSyncAt && <span className="block">Synced {formatRelative(source.lastSyncAt)}</span>
        )}
      </p>
      <div className="flex items-center gap-1">
        <Button
          size="sm"
          variant="ghost"
          disabled={sync.isPending}
          onClick={() =>
            sync.mutate(undefined, {
              onError: (e) => showToast(e instanceof Error ? e.message : 'Sync failed'),
            })
          }
        >
          <RefreshCw aria-hidden="true" className={sync.isPending ? 'animate-spin' : undefined} />
          {sync.isPending ? 'Syncing…' : 'Sync now'}
        </Button>
        {newHref && (
          <a href={newHref} target="_blank" rel="noreferrer noopener" className={buttonVariants({ variant: 'ghost', size: 'sm' })}>
            <ExternalLink aria-hidden="true" />
            Open CliffHub
          </a>
        )}
      </div>
    </div>
  );
}

function ProjectRow({ project }: { project: ProjectSummary }) {
  const stale = isStale(project.oldestScreenAt, new Date());
  return (
    <Link
      to={`/projects/${encodeURIComponent(project.key)}`}
      className="flex items-center gap-3 px-4 py-3 transition-colors hover:bg-muted mobile:flex-wrap mobile:gap-y-1"
      data-testid={`project-row-${project.key}`}
    >
      <FolderKanban className="h-5 w-5 shrink-0 text-muted-foreground" aria-hidden="true" />
      <div className="min-w-0 flex-1">
        <div className="truncate text-sm font-medium">{project.name}</div>
        <div className="truncate text-sm text-muted-foreground">
          {project.description || project.appURL || 'No description yet'}
        </div>
      </div>
      <div className="flex shrink-0 flex-col items-end gap-0.5 text-sm text-muted-foreground mobile:w-full mobile:flex-row mobile:items-center mobile:gap-3 mobile:pl-8 mobile:text-xs">
        <span className="inline-flex items-center gap-1">
          <Images className="h-4 w-4" aria-hidden="true" />
          {project.screenCount} {project.screenCount === 1 ? 'screen' : 'screens'}
        </span>
        {project.oldestScreenAt && (
          <span className={stale ? 'text-pinned' : undefined}>
            {stale ? 'Oldest may be outdated' : `Oldest ${formatRelative(project.oldestScreenAt)}`}
          </span>
        )}
      </div>
    </Link>
  );
}

function CreateProjectForm({ onDone }: { onDone: () => void }) {
  const create = useCreateProject();
  const navigate = useNavigate();
  const [name, setName] = useState('');
  const [appURL, setAppURL] = useState('');
  const [description, setDescription] = useState('');

  const save = () => {
    create.mutate(
      { name: name.trim(), appURL: appURL.trim(), description: description.trim() },
      { onSuccess: (res) => navigate(`/projects/${encodeURIComponent(res.project.key)}`) },
    );
  };

  return (
    <div className="space-y-3 rounded-xl border border-border/60 bg-card p-4" data-testid="project-create-form">
      <div className="flex flex-wrap gap-3">
        <div className="min-w-48 flex-1">
          <Label htmlFor="project-name">Product name</Label>
          <Input
            id="project-name"
            className="mt-1"
            value={name}
            placeholder="Booking Portal"
            maxLength={80}
            onChange={(e) => setName(e.target.value)}
          />
        </div>
        <div className="min-w-64 flex-[2]">
          <Label htmlFor="project-app-url">App link</Label>
          <Input
            id="project-app-url"
            className="mt-1"
            value={appURL}
            placeholder="https://staging.example.com"
            onChange={(e) => setAppURL(e.target.value)}
          />
        </div>
      </div>
      <div>
        <Label htmlFor="project-description">What it is and who uses it</Label>
        <Input
          id="project-description"
          className="mt-1"
          value={description}
          placeholder="Clients book interpreters; admins assign and track bookings."
          maxLength={2000}
          onChange={(e) => setDescription(e.target.value)}
        />
        <p className="mt-0.5 text-sm text-muted-foreground">
          The agent uses this for realistic placeholder content in mockups.
        </p>
      </div>
      {create.isError && (
        <p className="text-sm text-destructive" role="alert">
          Couldn&apos;t create the project{create.error instanceof Error ? `: ${create.error.message}` : ''}.
        </p>
      )}
      <div className="flex gap-2">
        <Button onClick={save} disabled={!name.trim() || create.isPending}>
          <Check aria-hidden="true" />
          {create.isPending ? 'Creating…' : 'Create project'}
        </Button>
        <Button variant="ghost" onClick={onDone} disabled={create.isPending}>
          Cancel
        </Button>
      </div>
    </div>
  );
}
