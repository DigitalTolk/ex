import { useEffect, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { CircleHelp, Hand } from 'lucide-react';
import { TONE_CLASSES } from '@/components/banner-tone';
import { Button } from '@/components/ui/button';
import { useAuth } from '@/context/AuthContext';
import { approvalDeepLink, decideApproval } from '@/lib/approvals';
import { navigateInApp } from '@/lib/navigate-in-app';
import { showToast } from '@/lib/toast';
import { useActiveParentStore } from '@/stores/active-parent';
import { usePendingApprovals, type PendingApproval } from '@/stores/agent-approvals';

// PendingApprovalsBar keeps an agent run that is waiting on you in sight
// wherever you are in the app. The approval card itself lives in the chat the
// run is in, and the OS notification is gone after a few seconds, so a gate
// raised while you were in another chat used to sit unseen until it expired
// and the run gave up. Approvals for the chat on screen are left to its card.

// A permission gate is answered right here; a question or a draft reply
// needs its full card, so those only offer Open.
function decidable(a: PendingApproval): boolean {
  return !a.replyText && !(a.options && a.options.length > 0);
}

function remaining(deadline: string | undefined, now: number): string {
  if (!deadline) return '';
  const ms = Date.parse(deadline) - now;
  if (!Number.isFinite(ms)) return '';
  const s = Math.max(0, Math.ceil(ms / 1000));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')} left`;
}

function expiresAt(deadline: string | undefined): string {
  const t = deadline ? Date.parse(deadline) : NaN;
  return Number.isFinite(t) ? new Date(t).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' }) : '';
}

// useNow ticks once a second while something is counting down.
function useNow(active: boolean): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!active) return;
    // Catch up at once after an idle spell, then every second.
    const first = setTimeout(() => setNow(Date.now()), 0);
    const id = setInterval(() => setNow(Date.now()), 1000);
    return () => {
      clearTimeout(first);
      clearInterval(id);
    };
  }, [active]);
  return now;
}

export function PendingApprovalsBar() {
  const { user } = useAuth();
  const all = usePendingApprovals();
  const activeID = useActiveParentStore((s) => s.parent?.id ?? null);
  const [expanded, setExpanded] = useState(false);
  const [busy, setBusy] = useState<string | null>(null);
  const queryClient = useQueryClient();

  const waiting = all.filter((a) => a.invokerID === user?.id && a.parentID !== activeID);
  const now = useNow(waiting.length > 0);
  if (waiting.length === 0) return null;

  const shown = expanded ? waiting : waiting.slice(0, 1);
  const more = waiting.length - 1;

  const open = (a: PendingApproval) => {
    const link = approvalDeepLink(queryClient, a.parentID, a.parentType);
    if (link) navigateInApp(link);
  };
  const decide = async (a: PendingApproval, approve: boolean) => {
    setBusy(a.approvalID);
    const ok = await decideApproval({ approvalID: a.approvalID, runID: a.runID, approve });
    setBusy(null);
    if (!ok) showToast("Couldn't send your answer. Try again.", 'error');
  };

  return (
    <div role="region" aria-label="Agents waiting on you" data-testid="pending-approvals-bar">
      {shown.map((a, i) => {
        const asks = !decidable(a);
        const who = a.agentName || 'An agent';
        const left = remaining(a.deadline, now);
        const at = expiresAt(a.deadline);
        const pending = busy === a.approvalID;
        return (
          // Text and buttons side by side on a wide screen; on a phone the
          // text takes two lines and the buttons sit under it.
          <div
            key={a.approvalID}
            data-testid="pending-approval"
            className={`flex shrink-0 flex-col gap-1.5 border-b px-4 py-2 text-sm sm:flex-row sm:items-center sm:justify-between sm:gap-3 ${TONE_CLASSES.warn}`}
          >
            <div className="flex min-w-0 items-center gap-2">
              {asks ? (
                <CircleHelp className="h-4 w-4 shrink-0" aria-hidden="true" />
              ) : (
                <Hand className="h-4 w-4 shrink-0" aria-hidden="true" />
              )}
              <span className="line-clamp-2 min-w-0 break-words sm:line-clamp-1" title={a.summary}>
                <strong className="font-semibold">{who}</strong> {asks ? 'is asking you' : 'needs your approval'}
                {a.summary ? `: ${a.summary}` : ''}
                {at && <span className="sr-only">. Expires at {at}.</span>}
              </span>
            </div>
            <div className="flex shrink-0 flex-wrap items-center gap-2 pl-6 sm:pl-0">
              {left && (
                <span className="text-xs tabular-nums" aria-hidden="true" data-testid="pending-approval-countdown">
                  {left}
                </span>
              )}
              {!asks && (
                <>
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={pending}
                    onClick={() => decide(a, true)}
                    data-testid="pending-approval-approve"
                  >
                    Approve
                  </Button>
                  <Button
                    size="sm"
                    variant="ghost"
                    disabled={pending}
                    onClick={() => decide(a, false)}
                    data-testid="pending-approval-deny"
                  >
                    Deny
                  </Button>
                </>
              )}
              <Button size="sm" variant="ghost" onClick={() => open(a)} data-testid="pending-approval-open">
                {asks ? 'Answer' : 'Open'}
              </Button>
              {i === 0 && more > 0 && (
                <Button
                  size="sm"
                  variant="ghost"
                  aria-expanded={expanded}
                  onClick={() => setExpanded((v) => !v)}
                  data-testid="pending-approval-more"
                >
                  {expanded ? 'Show less' : `+${more} more`}
                </Button>
              )}
            </div>
          </div>
        );
      })}
    </div>
  );
}
