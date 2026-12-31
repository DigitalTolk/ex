import { describe, expect, it, vi } from 'vitest';
import { act, render } from '@testing-library/react';
import { createMemoryRouter, Outlet, RouterProvider } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { AppLayout } from './AppLayout';
import { pauseAudio } from '@/stores/audio-player';

// A voice note stops with the page or the thread its player was on.

vi.mock('@/stores/audio-player', () => ({ pauseAudio: vi.fn() }));
vi.mock('./Sidebar', () => ({ Sidebar: () => null }));
vi.mock('./AccountMenu', () => ({ AccountMenu: () => null }));
vi.mock('./SidebarRail', () => ({ SidebarRail: () => null }));
vi.mock('./SidebarColumnHeader', () => ({ SidebarColumnHeader: () => null }));
vi.mock('./AppTopBar', () => ({ AppTopBar: () => null }));
vi.mock('@/components/UpdateBanner', () => ({ UpdateBanner: () => null }));
vi.mock('@/components/NotificationPermissionBanner', () => ({ NotificationPermissionBanner: () => null }));
vi.mock('@/components/chat/PendingApprovalsBar', () => ({ PendingApprovalsBar: () => null }));

describe('AppLayout: playing sound', () => {
  it('plays on when a thread opens, and stops when it closes or the page changes', async () => {
    const router = createMemoryRouter([{ path: '*', element: <AppLayout><Outlet /></AppLayout> }], {
      initialEntries: ['/channel/general'],
    });
    render(
      <QueryClientProvider client={new QueryClient()}>
        <RouterProvider router={router} />
      </QueryClientProvider>,
    );
    const go = (to: string) => act(() => router.navigate(to));
    await go('/channel/general?thread=m-1');
    expect(pauseAudio).not.toHaveBeenCalled();
    await go('/channel/general');
    expect(pauseAudio).toHaveBeenCalledTimes(1);
    await go('/channel/random');
    expect(pauseAudio).toHaveBeenCalledTimes(2);
  });
});
