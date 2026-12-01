import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { SessionRevocationRun } from '@/types/generated';

const apiFetchMock = vi.fn();
vi.mock('@/lib/api', () => ({
  apiFetch: (...args: unknown[]) => apiFetchMock(...args),
}));

import { SessionsAdminPanel } from '@/components/admin/SessionsAdminPanel';

const RUN_URL = '/api/v1/admin/sessions/revoke/r1';
const queued: SessionRevocationRun = { id: 'r1', state: 'queued' };

// Answers the POST with a queued run, then each GET with the next state in
// polls (the last one repeats).
function serve(polls: Array<SessionRevocationRun | Error | string>) {
  let i = 0;
  apiFetchMock.mockImplementation((_url: string, init?: { method?: string }) => {
    if (init?.method === 'POST') return Promise.resolve(queued);
    const next = polls[Math.min(i++, polls.length - 1)];
    return typeof next === 'object' && !(next instanceof Error) ? Promise.resolve(next) : Promise.reject(next);
  });
}

function done(result?: SessionRevocationRun['result']): SessionRevocationRun {
  return { id: 'r1', state: 'done', result };
}

function renderPanel() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <SessionsAdminPanel />
    </QueryClientProvider>,
  );
}

// Opens the confirm dialog and confirms it.
async function signEveryoneOut() {
  const user = userEvent.setup();
  renderPanel();
  await user.click(screen.getByRole('button', { name: 'Sign everyone out' }));
  await user.click(await screen.findByTestId('revoke-sessions-confirm-confirm'));
}

beforeEach(() => {
  apiFetchMock.mockReset();
});

describe('SessionsAdminPanel', () => {
  it('queues the run, follows it while it runs, then says how many were signed out', async () => {
    serve([{ id: 'r1', state: 'running' }, done({ signedOut: 2, sessions: 3, failed: 0 })]);
    await signEveryoneOut();

    expect(apiFetchMock).toHaveBeenCalledWith('/api/v1/admin/sessions/revoke', { method: 'POST' });
    expect(await screen.findByRole('status')).toHaveTextContent('It carries on if you leave this page.');
    expect(screen.getByRole('button', { name: 'Signing out...' })).toBeDisabled();

    expect(await screen.findByText('Signed out 2 people (3 sessions).')).toHaveAttribute('role', 'status');
    expect(apiFetchMock).toHaveBeenCalledWith(RUN_URL);
    expect(screen.getByRole('button', { name: 'Sign everyone out' })).toBeEnabled();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('does nothing when the admin cancels', async () => {
    const user = userEvent.setup();
    renderPanel();
    await user.click(screen.getByRole('button', { name: 'Sign everyone out' }));
    await user.click(await screen.findByTestId('revoke-sessions-confirm-cancel'));

    expect(screen.queryByTestId('revoke-sessions-confirm')).not.toBeInTheDocument();
    expect(apiFetchMock).not.toHaveBeenCalled();
  });

  it('counts one person and one session in the singular', async () => {
    serve([done({ signedOut: 1, sessions: 1, failed: 0 })]);
    await signEveryoneOut();

    expect(await screen.findByText('Signed out 1 person (1 session).')).toBeInTheDocument();
  });

  it('says so when nobody else was signed in', async () => {
    serve([done({ signedOut: 0, sessions: 0, failed: 0 })]);
    await signEveryoneOut();

    expect(await screen.findByText('Nobody else was signed in.')).toBeInTheDocument();
  });

  it('still says the run is done when its numbers were lost', async () => {
    serve([done()]);
    await signEveryoneOut();

    expect(await screen.findByText('Everyone else is signed out.')).toBeInTheDocument();
  });

  // A partial run must not read as a clean one: the admin is told to run it
  // again.
  it.each([
    [1, '1 account could not be signed out.'],
    [2, '2 accounts could not be signed out.'],
  ])('warns when %i account(s) could not be signed out', async (failed, text) => {
    serve([done({ signedOut: 3, sessions: 4, failed })]);
    await signEveryoneOut();

    expect(await screen.findByRole('alert')).toHaveTextContent(text);
    expect(screen.getByRole('status')).toHaveTextContent('Signed out 3 people (4 sessions).');
  });

  it('warns when the run gave up before it finished', async () => {
    serve([{ id: 'r1', state: 'failed' }]);
    await signEveryoneOut();

    expect(await screen.findByRole('alert')).toHaveTextContent('some people may still be signed in');
    expect(screen.getByRole('button', { name: 'Sign everyone out' })).toBeEnabled();
  });

  it.each([
    ['the server error', new Error('admin only'), 'admin only'],
    ['a generic message for a non-Error failure', 'boom', 'Could not sign everyone out'],
  ])('shows %s when the run cannot be queued', async (_name, failure, text) => {
    apiFetchMock.mockRejectedValueOnce(failure);
    await signEveryoneOut();

    expect(await screen.findByRole('alert')).toHaveTextContent(text);
  });

  it.each([
    ['the server error', new Error('not found'), 'not found'],
    ['a generic message for a non-Error failure', 'boom', 'Could not check on the sign-out'],
  ])('shows %s when the run cannot be read', async (_name, failure, text) => {
    serve([failure]);
    await signEveryoneOut();

    expect(await screen.findByRole('alert')).toHaveTextContent(text);
  });

  it('disables the button while the run is being queued', async () => {
    apiFetchMock.mockReturnValueOnce(new Promise(() => {}));
    await signEveryoneOut();

    expect(await screen.findByRole('button', { name: 'Signing out...' })).toBeDisabled();
    expect(screen.queryByRole('status')).not.toBeInTheDocument();
  });
});
