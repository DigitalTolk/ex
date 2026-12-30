import { describe, expect, it } from 'vitest';
import { noteArrival, noteChange, withArrivals } from './tail-loads';
import type { Message } from '@/types';

const msg = (id: string, over: Partial<Message> = {}): Message => ({
  id, parentID: 'ch-1', authorID: 'u-1', body: id, createdAt: '2026-12-01T00:00:00Z', ...over,
});
const page = (...ids: string[]) => ({ items: ids.map((id) => msg(id)), newestID: ids[0] });

describe('messages arriving while a chat loads', () => {
  it('join the page that was read before them, newest first and never twice', async () => {
    let answer!: (p: ReturnType<typeof page>) => void;
    const loading = withArrivals('ch-1', () => new Promise<ReturnType<typeof page>>((resolve) => { answer = resolve; }));
    noteArrival('ch-1', msg('03'));
    noteArrival('ch-1', msg('02'));
    noteArrival('ch-1', msg('04'));
    noteArrival('ch-1', msg('035'));
    noteArrival('ch-1', msg('pending-x', { pendingState: 'sending' }));
    noteArrival('ch-2', msg('05'));
    answer(page('02', '01'));
    const got = await loading;
    expect(got.items.map((m) => m.id)).toEqual(['04', '035', '03', '02', '01']);
    expect(got.newestID).toBe('04');
  });

  it('or changing meanwhile show as changed, on the same page', async () => {
    const got = await withArrivals('ch-1', async () => {
      noteChange('ch-1', '01', (m) => ({ ...m, body: 'edited' }));
      noteChange('ch-2', '02', (m) => ({ ...m, body: 'another chat' }));
      return page('02', '01');
    });
    expect(got.items.map((m) => m.body)).toEqual(['02', 'edited']);
    expect(got.newestID).toBe('02');
  });

  it('leave the page alone when it already has them, or when there are none', async () => {
    const quiet = page('01');
    expect(await withArrivals('ch-1', async () => quiet)).toBe(quiet);
    const complete = page('02', '01');
    expect(await withArrivals('ch-1', async () => { noteArrival('ch-1', msg('02')); return complete; })).toBe(complete);
  });

  it('reach every load of the chat that is running, and none after a failed one', async () => {
    const both = await Promise.all([
      withArrivals('ch-1', async () => { await Promise.resolve(); return page('01'); }),
      withArrivals('ch-1', async () => { noteArrival('ch-1', msg('02')); return page('01'); }),
    ]);
    expect(both.map((p) => p.newestID)).toEqual(['02', '02']);
    await expect(withArrivals('ch-1', async () => { throw new Error('down'); })).rejects.toThrow('down');
    const later = page('01');
    noteArrival('ch-1', msg('09'));
    expect(await withArrivals('ch-1', async () => later)).toBe(later);
  });
});
