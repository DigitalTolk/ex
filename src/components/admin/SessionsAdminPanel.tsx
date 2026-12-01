import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';
import { isRevokeRunInFlight, useRevokeAllSessions, useRevokeRun } from '@/hooks/useAdminSessions';
import type { SessionRevocation } from '@/types/generated';

const alertClass = 'rounded-md bg-destructive/10 p-3 text-sm text-destructive';
const runAgain = 'Run it again: people who are already signed out are skipped.';

function count(n: number, one: string, many: string) {
  return `${n} ${n === 1 ? one : many}`;
}

function outcome(result: SessionRevocation | undefined) {
  if (!result) return 'Everyone else is signed out.';
  if (result.signedOut === 0) return 'Nobody else was signed in.';
  return `Signed out ${count(result.signedOut, 'person', 'people')} (${count(result.sessions, 'session', 'sessions')}).`;
}

function errorText(err: unknown, fallback: string) {
  return err instanceof Error ? err.message : fallback;
}

/**
 * Signs every member out of every device at once, for when sessions can no
 * longer be trusted. The run is queued on the server, so it finishes even if
 * this page closes or the server restarts; the panel follows it until it is
 * done. The calling admin stays signed in so they can follow up; bots,
 * webhooks and paired runners use their own credentials and keep working.
 */
export function SessionsAdminPanel() {
  const start = useRevokeAllSessions();
  const poll = useRevokeRun(start.data?.id);
  const [confirming, setConfirming] = useState(false);

  const run = poll.data ?? start.data;
  const busy = start.isPending || isRevokeRunInFlight(run);

  return (
    <section className="space-y-4 rounded-lg border bg-card p-5">
      <div>
        <h2 className="text-base font-semibold">Sessions</h2>
        <p className="mt-1 text-sm text-muted-foreground">
          Sign every member out of the web, desktop and mobile apps at once, for
          example after a security incident. Open apps go to the login page right
          away. You stay signed in, and bots, webhooks and paired runners keep
          working.
        </p>
      </div>

      <Button variant="destructive" onClick={() => setConfirming(true)} disabled={busy}>
        {busy ? 'Signing out...' : 'Sign everyone out'}
      </Button>

      {busy && run && (
        <p className="text-sm text-muted-foreground" role="status">
          Signing everyone out. It carries on if you leave this page.
        </p>
      )}
      {run?.state === 'done' && (
        <p className="text-sm" role="status">
          {outcome(run.result)}
        </p>
      )}
      {run?.state === 'done' && !!run.result?.failed && (
        <p className={alertClass} role="alert">
          {count(run.result.failed, 'account', 'accounts')} could not be signed out. {runAgain}
        </p>
      )}
      {run?.state === 'failed' && (
        <p className={alertClass} role="alert">
          The run stopped before it finished, so some people may still be signed in. {runAgain}
        </p>
      )}
      {start.isError && (
        <p className={alertClass} role="alert">
          {errorText(start.error, 'Could not sign everyone out')}
        </p>
      )}
      {poll.isError && (
        <p className={alertClass} role="alert">
          {errorText(poll.error, 'Could not check on the sign-out')}
        </p>
      )}

      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title="Sign everyone out?"
        description="Every member except you is signed out on every device and has to sign in again. This can't be undone."
        confirmLabel="Sign everyone out"
        destructive
        onConfirm={() => start.mutate()}
        testIDPrefix="revoke-sessions-confirm"
      />
    </section>
  );
}
