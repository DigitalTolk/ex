import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { dropPrimedWSTicket, primeWSTicket, takeWSTicket } from './ws-ticket';

vi.mock('@/lib/api', () => ({ apiFetch: vi.fn() }));
import { apiFetch } from '@/lib/api';

let count = 0;
beforeEach(() => {
  count = 0;
  vi.useFakeTimers();
  vi.mocked(apiFetch).mockReset().mockImplementation(async () => ({ ticket: `t-${++count}`, expiresIn: 60 }));
});
afterEach(() => {
  dropPrimedWSTicket();
  vi.useRealTimers();
});

const taken = async () => (await takeWSTicket()).res?.ticket;

describe('websocket tickets', () => {
  it('asks for one when none was primed', async () => {
    expect(await taken()).toBe('t-1');
    expect(apiFetch).toHaveBeenCalledWith('/api/v1/ws/ticket', { method: 'POST' });
  });

  it('hands out the primed ticket once', async () => {
    primeWSTicket();
    expect(await taken()).toBe('t-1');
    expect(apiFetch).toHaveBeenCalledTimes(1);
    expect(await taken()).toBe('t-2');
  });

  it('does not use a primed ticket that is close to expiring', async () => {
    primeWSTicket();
    await vi.advanceTimersByTimeAsync(15_000);
    expect(await taken()).toBe('t-2');
  });

  it('asks again when priming failed or answered nothing', async () => {
    vi.mocked(apiFetch).mockRejectedValueOnce(new Error('offline'));
    primeWSTicket();
    expect(await taken()).toBe('t-1');
    vi.mocked(apiFetch).mockResolvedValueOnce(undefined);
    primeWSTicket();
    expect(await taken()).toBe('t-2');
  });

  it('forgets the primed ticket when the session ends', async () => {
    primeWSTicket();
    dropPrimedWSTicket();
    expect(await taken()).toBe('t-2');
  });
});
