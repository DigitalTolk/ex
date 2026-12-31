import { afterEach, describe, expect, it, vi } from 'vitest';
import { pageLoaders, preloadPage } from './page-loaders';

afterEach(() => vi.restoreAllMocks());

describe('page loaders', () => {
  it.each(Object.entries(pageLoaders))('loads the %s page', async (_name, load) => {
    expect(typeof (await load()).default).toBe('function');
  });

  it('loads the code of the page a path opens, and nothing for the others', () => {
    const threads = vi.spyOn(pageLoaders, 'threads').mockResolvedValue({ default: () => null } as never);
    preloadPage('/threads');
    expect(threads).toHaveBeenCalledTimes(1);
    for (const path of ['/', '/channel/threads', '/constructor', '/admin']) expect(() => preloadPage(path)).not.toThrow();
    expect(threads).toHaveBeenCalledTimes(1);
  });

  it('leaves a failed load to the visit', async () => {
    vi.spyOn(pageLoaders, 'drafts').mockRejectedValue(new Error('chunk gone'));
    preloadPage('/drafts');
    // An unhandled rejection would fail the run.
    await new Promise((resolve) => setTimeout(resolve));
  });
});
