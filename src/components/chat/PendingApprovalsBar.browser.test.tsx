// The bar's layout in a real engine, at each project's width: on a wide
// screen the text and the buttons share one line; on a phone the text gets
// up to two lines and the buttons sit under it. The behaviour itself is
// covered in PendingApprovalsBar.test.tsx.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { PendingApprovalsBar } from '@/components/chat/PendingApprovalsBar';
import { onRunApproval, resetAgentApprovalsSessionState } from '@/stores/agent-approvals';

vi.mock('@/context/AuthContext', () => ({
  useAuth: () => ({ user: { id: 'u-me' } }),
}));

// Tailwind's sm breakpoint, where the row switches from stacked to inline.
const SM = 640;

async function renderWith(summary: string) {
  onRunApproval({
    approvalID: 'ap-1',
    runID: 'run-1',
    invokerID: 'u-me',
    agentName: 'gg',
    parentID: 'ch-7',
    parentType: 'channel',
    state: 'pending',
    summary,
    deadline: new Date(Date.now() + 10 * 60_000).toISOString(),
  });
  onRunApproval({ approvalID: 'ap-2', runID: 'run-2', invokerID: 'u-me', parentID: 'ch-8', state: 'pending' });
  const qc = new QueryClient();
  await render(
    <QueryClientProvider client={qc}>
      <PendingApprovalsBar />
    </QueryClientProvider>,
  );
  const row = document.querySelector('[data-testid="pending-approval"]') as HTMLElement;
  const text = row.querySelector('span[title]') as HTMLElement;
  const approve = row.querySelector('[data-testid="pending-approval-approve"]') as HTMLElement;
  const more = row.querySelector('[data-testid="pending-approval-more"]') as HTMLElement;
  return { row, text, approve, more };
}

const lineHeight = (el: HTMLElement) => parseFloat(getComputedStyle(el).lineHeight);

afterEach(() => {
  resetAgentApprovalsSessionState();
});

describe('PendingApprovalsBar layout', () => {
  it('a long summary takes two lines at most on a phone and one on a wide screen, buttons placed to match', async () => {
    const { row, text, approve, more } = await renderWith(
      'Push the release branch to the remote, tag it, open the merge request and post the changelog in the release channel for everyone to read before the deploy window closes tonight',
    );
    const t = text.getBoundingClientRect();
    const b = approve.getBoundingClientRect();
    const lines = Math.round(t.height / lineHeight(text));
    if (window.innerWidth < SM) {
      expect(lines, 'the summary wraps onto exactly two lines').toBe(2);
      expect(b.top, 'the buttons sit under the text').toBeGreaterThanOrEqual(t.bottom);
    } else {
      expect(lines, 'the summary stays on one line').toBe(1);
      expect(b.top, 'the buttons share the line with the text').toBeLessThan(t.bottom);
      expect(b.left, 'the buttons come after the text').toBeGreaterThanOrEqual(t.right);
    }
    // Nothing spills out of the row, the "+1 more" toggle included.
    const r = row.getBoundingClientRect();
    for (const el of [text, approve, more]) {
      const e = el.getBoundingClientRect();
      expect(e.right, `${el.textContent} stays inside the row`).toBeLessThanOrEqual(r.right + 0.5);
    }
  });
});
