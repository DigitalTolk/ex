import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen } from '@testing-library/react';
import { AuthProvider, useAuth } from './AuthContext';

vi.mock('@/lib/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/api')>()),
  apiFetch: vi.fn(),
  refreshAccessToken: vi.fn(async () => 'token'),
}));
vi.mock('@/lib/boot-prefetch', () => ({ prefetchApp: vi.fn() }));
import { apiFetch } from '@/lib/api';
import { prefetchApp } from '@/lib/boot-prefetch';
import { primeWSTicket, takeWSTicket } from '@/lib/ws-ticket';

function Probe() {
  const { user, logout } = useAuth();
  return <button onClick={() => void logout()}>{user?.displayName ?? 'nobody'}</button>;
}
afterEach(() => vi.unstubAllGlobals());

describe('restoring a session', () => {
  it("asks for the first screen's data without waiting for the user", async () => {
    let answer!: (user: unknown) => void;
    vi.mocked(apiFetch).mockImplementation(() => new Promise((resolve) => { answer = resolve as typeof answer; }));
    render(<AuthProvider><Probe /></AuthProvider>);
    await vi.waitFor(() => expect(prefetchApp).toHaveBeenCalledTimes(1));
    expect(screen.getByRole('button')).toHaveTextContent('nobody');
    await act(async () => answer({ id: 'u-1', displayName: 'Alice' }));
    expect(screen.getByRole('button')).toHaveTextContent('Alice');
  });

  it("signing out forgets the socket ticket asked for in the user's name", async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(null, { status: 204 })));
    vi.mocked(apiFetch).mockResolvedValue({ id: 'u-1', displayName: 'Alice' });
    render(<AuthProvider><Probe /></AuthProvider>);
    await screen.findByText('Alice');
    vi.mocked(apiFetch).mockResolvedValue({ ticket: 'alice' });
    primeWSTicket();
    vi.mocked(apiFetch).mockResolvedValue({ ticket: 'next' });
    await act(async () => screen.getByRole('button').click());
    await screen.findByText('nobody');
    expect((await takeWSTicket()).res?.ticket).toBe('next');
  });
});
