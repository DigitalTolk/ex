import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render } from 'vitest-browser-react';
import { userEvent } from 'vitest/browser';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MessageInput } from './MessageInput';
import { MeetingDialog } from './MeetingDialog';
import { ApiError } from '@/lib/api';
import { showToast } from '@/lib/toast';

// /mstmeetings opens a form: start a Teams meeting now, or schedule one with
// reminders, for everyone in the chat or only some of them. The real
// dialog and composer run; only the API is stubbed.

const apiFetchMock = vi.hoisted(() => vi.fn());
vi.mock('@/lib/api', async () => ({
  ...(await vi.importActual<typeof import('@/lib/api')>('@/lib/api')),
  apiFetch: (...args: unknown[]) => apiFetchMock(...args),
}));
vi.mock('@/lib/toast', () => ({ showToast: vi.fn() }));

const PEOPLE = ['Bob', 'Carol'].map((displayName) => ({ id: `u-${displayName.toLowerCase()}`, displayName, email: `${displayName}@example.com` }));
let run: (body: Record<string, unknown>) => Promise<unknown>;
const ran = () =>
  apiFetchMock.mock.calls.filter(([path]) => path === '/api/v1/commands/run').map(([, init]) => JSON.parse(init.body));

beforeEach(() => {
  run = async () => ({ message: { id: 'm1' } });
  vi.mocked(showToast).mockReset();
  apiFetchMock.mockReset();
  apiFetchMock.mockImplementation(async (path: string, init?: { body: string }) => {
    if (path === '/api/v1/commands') return { commands: [{ name: 'mstmeetings', description: 'Start or schedule', form: 'meeting' }] };
    if (path === '/api/v1/commands/run') return run(JSON.parse(init!.body));
    if (path.startsWith('/api/v1/users')) return PEOPLE;
    if (path === '/api/v1/channels/chan-1/members') return PEOPLE.map((u) => ({ userID: u.id, displayName: u.displayName }));
    if (path === '/api/v1/conversations/dm-1') return { id: 'dm-1', type: 'dm', participantIDs: ['u-me', 'u-bob'] };
    return [];
  });
});
afterEach(cleanup);

const wrap = (ui: React.ReactElement) =>
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>);

// The form as opened at `openedAt`, in ~chan-1.
async function open(openedAt = new Date()) {
  const onClose = vi.fn();
  const screen = await wrap(
    <MeetingDialog command="mstmeetings" target={{ parentID: 'chan-1', parentType: 'channel' }} openedAt={openedAt} onClose={onClose} />,
  );
  return { screen, onClose };
}
const TARGET = { command: 'mstmeetings', parentID: 'chan-1', parentType: 'channel' };

describe('/mstmeetings in the composer', () => {
  it('opens the form instead of running at once, and posts nothing', async () => {
    const onSend = vi.fn();
    const screen = await wrap(<MessageInput onSend={onSend} typingParentID="chan-1" typingParentType="channel" />);
    await expect.poll(() => apiFetchMock.mock.calls.some(([p]) => p === '/api/v1/commands')).toBe(true);
    await screen.getByLabelText('Message input').click();
    await userEvent.keyboard('/mstmeetings ');
    await screen.getByLabelText('Send message').click();

    await expect.element(screen.getByTestId('meeting-dialog')).toBeVisible();
    expect(ran()).toEqual([]);
    expect(onSend).not.toHaveBeenCalled();

    await screen.getByRole('button', { name: 'Start meeting' }).click();
    await expect.element(screen.getByTestId('meeting-dialog')).not.toBeInTheDocument();
    expect(ran()).toEqual([{ ...TARGET, title: '', excludedUserIDs: [] }]);
  });
});

describe('MeetingDialog', () => {
  it('starts a titled meeting on Enter, for the people picked', async () => {
    const { screen, onClose } = await open();
    await screen.getByRole('button', { name: 'Who to invite: Everyone here · 2 people' }).click();
    await screen.getByTestId('reminder-everyone').click();
    await expect.element(screen.getByTestId('reminder-who-summary')).toHaveTextContent('Pick who to invite');
    await screen.getByLabelText('Invite Bob').click();
    await userEvent.keyboard('{Escape}');
    await expect.element(screen.getByTestId('reminder-who-summary')).toHaveTextContent('Bob');
    await screen.getByLabelText('Title (optional)').fill('  Design review ');
    await userEvent.keyboard('{Enter}');

    await expect.poll(() => onClose.mock.calls.length).toBe(1);
    expect(ran()).toEqual([{ ...TARGET, title: 'Design review', userIDs: ['u-bob'] }]);
  });

  it('leaves someone out', async () => {
    const { screen, onClose } = await open();
    await screen.getByTestId('reminder-who').click();
    await screen.getByLabelText('Invite Carol').click();
    await userEvent.keyboard('{Escape}');
    await expect.element(screen.getByTestId('reminder-who-summary')).toHaveTextContent('Everyone except Carol');
    await screen.getByRole('button', { name: 'Start meeting' }).click();
    await expect.poll(() => onClose.mock.calls.length).toBe(1);
    expect(ran()).toEqual([{ ...TARGET, title: '', excludedUserIDs: ['u-carol'] }]);
  });

  it('asks who, when nobody is picked', async () => {
    const { screen } = await open();
    await screen.getByTestId('reminder-who').click();
    await screen.getByTestId('reminder-everyone').click();
    await userEvent.keyboard('{Escape}');
    await screen.getByRole('button', { name: 'Start meeting' }).click();
    await expect.element(screen.getByTestId('meeting-error')).toHaveTextContent('Pick who to invite.');
    expect(ran()).toEqual([]);

    await screen.getByTestId('reminder-who').click();
    await screen.getByLabelText('Invite Bob').click();
    await expect.element(screen.getByTestId('meeting-error')).not.toBeInTheDocument();
  });

  it('has nobody to pick in a chat with one other person', async () => {
    const screen = await wrap(
      <MeetingDialog command="mstmeetings" target={{ parentID: 'dm-1', parentType: 'conversation' }} openedAt={new Date()} onClose={vi.fn()} />,
    );
    await expect.element(screen.getByTestId('reminder-who')).not.toBeInTheDocument();
    await expect.element(screen.getByLabelText('Title (optional)')).toBeVisible();
  });

  it('schedules one, reminding everyone when picked', async () => {
    const { screen, onClose } = await open();
    await screen.getByRole('radio', { name: 'Schedule' }).click();
    await screen.getByTestId('reminder-quick-nextweek').click();
    await expect.element(screen.getByTestId('reminder-preview')).toMatchTextContent(/^Starts /);
    // On by default: when it starts and 15 minutes before.
    const chip = (name: string) => screen.getByRole('button', { name, exact: true });
    await expect.element(chip('When it starts')).toHaveAttribute('aria-pressed', 'true');
    await chip('When it starts').click();
    await chip('1 hour before').click();
    await expect.element(chip('1 hour before')).toHaveAttribute('aria-pressed', 'true');
    await screen.getByRole('button', { name: 'Schedule', exact: true }).click();

    await expect.poll(() => onClose.mock.calls.length).toBe(1);
    const [sent] = ran();
    expect(sent.remindBefore).toEqual([15, 60]);
    const start = new Date(sent.startAt);
    expect([start.getDay(), start.getHours(), start.getMinutes()]).toEqual([1, 9, 0]);
    expect(start.getTime()).toBeGreaterThan(Date.now());
  });

  it('schedules on Enter in the time', async () => {
    const { screen, onClose } = await open();
    await screen.getByRole('radio', { name: 'Schedule' }).click();
    await screen.getByTestId('reminder-quick-nextweek').click();
    screen.getByRole('spinbutton', { name: 'Hour' }).element().focus();
    await userEvent.keyboard('{Enter}');
    await expect.poll(() => onClose.mock.calls.length).toBe(1);
    expect(new Date(ran()[0].startAt).getHours()).toBe(9);
  });

  it('schedules without reminders when they are off', async () => {
    const { screen, onClose } = await open();
    await screen.getByRole('radio', { name: 'Schedule' }).click();
    await screen.getByTestId('reminder-quick-nextweek').click();
    const chip = (name: string) => screen.getByRole('button', { name, exact: true });
    await expect.element(chip('Off')).toHaveAttribute('aria-pressed', 'false');
    await chip('Off').click();
    await expect.element(chip('Off')).toHaveAttribute('aria-pressed', 'true');
    await expect.element(chip('15 min before')).toHaveAttribute('aria-pressed', 'false');
    // Picking a time turns them back on.
    await chip('2 min before').click();
    await expect.element(chip('Off')).toHaveAttribute('aria-pressed', 'false');
    await chip('Off').click();
    await screen.getByRole('button', { name: 'Schedule', exact: true }).click();
    await expect.poll(() => onClose.mock.calls.length).toBe(1);
    expect(ran()[0].remindBefore).toEqual([]);
  });

  it("doesn't offer a reminder that would already have passed", async () => {
    const { screen } = await open();
    await screen.getByRole('radio', { name: 'Schedule' }).click();
    await screen.getByTestId('reminder-quick-in1h').click();
    const hour = screen.getByRole('button', { name: '1 hour before' });
    await expect.element(hour).toBeDisabled();
    await expect.element(screen.getByRole('button', { name: '15 min before' })).toBeEnabled();
    await screen.getByTestId('reminder-quick-nextweek').click();
    await expect.element(hour).toBeEnabled();
  });

  it("won't schedule for a time that has gone", async () => {
    const { screen } = await open(new Date(Date.now() - 48 * 3600_000));
    await screen.getByRole('radio', { name: 'Schedule' }).click();
    await screen.getByLabelText('Title (optional)').fill('Late');
    await userEvent.keyboard('{Enter}');
    await expect.element(screen.getByTestId('meeting-error')).toHaveTextContent('Pick a time in the future.');
    expect(ran()).toEqual([]);
  });

  it('stays open with the reason when it fails, and runs once however often it is sent', async () => {
    let fail: (err: unknown) => void = () => {};
    run = () => new Promise((_, reject) => (fail = reject));
    const { screen, onClose } = await open();
    await screen.getByLabelText('Title (optional)').fill('Review');
    await userEvent.keyboard('{Enter}');
    await expect.element(screen.getByRole('button', { name: 'Starting…' })).toBeDisabled();
    await userEvent.keyboard('{Enter}');
    expect(ran()).toHaveLength(1);

    fail(new ApiError(403, 'denied', { error: { message: 'Guests can’t start meetings.' } }));
    await expect.element(screen.getByTestId('meeting-error')).toHaveTextContent('Guests can’t start meetings.');
    await expect.element(screen.getByLabelText('Title (optional)')).toHaveValue('Review');

    run = async () => {
      throw new Error('offline');
    };
    await screen.getByRole('radio', { name: 'Schedule' }).click();
    await screen.getByRole('button', { name: 'Schedule', exact: true }).click();
    await expect.element(screen.getByTestId('meeting-error')).toHaveTextContent("Couldn't set up the meeting. Please try again.");
    expect(onClose).not.toHaveBeenCalled();
  });

  it('says so while it schedules', async () => {
    run = () => new Promise(() => {});
    const { screen } = await open();
    await screen.getByRole('radio', { name: 'Schedule' }).click();
    await screen.getByRole('button', { name: 'Schedule', exact: true }).click();
    await expect.element(screen.getByRole('button', { name: 'Scheduling…' })).toBeDisabled();
  });

  it('tells what a meeting that was set up is missing', async () => {
    run = async () => ({ message: { id: 'm1' }, notice: "The meeting is set up, but some reminders couldn't be set." });
    const { screen, onClose } = await open();
    await screen.getByRole('button', { name: 'Start meeting' }).click();
    await expect.poll(() => onClose.mock.calls.length).toBe(1);
    expect(showToast).toHaveBeenCalledWith("The meeting is set up, but some reminders couldn't be set.", 'error');
  });

  it("doesn't start on the Enter that picks a word in an input method", async () => {
    const { screen } = await open();
    const title = screen.getByLabelText('Title (optional)');
    await title.fill('会議');
    title.element().dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', isComposing: true, bubbles: true }));
    await screen.getByRole('radio', { name: 'Schedule' }).click();
    await expect.element(screen.getByTestId('reminder-preview')).toBeVisible();
    expect(ran()).toEqual([]);
  });

  it('cancels', async () => {
    const { screen, onClose } = await open();
    await screen.getByRole('button', { name: 'Cancel' }).click();
    expect(onClose).toHaveBeenCalled();
    expect(ran()).toEqual([]);
  });
});
