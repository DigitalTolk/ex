import { describe, expect, it } from 'vitest';
import { QueryClient } from '@tanstack/react-query';
import { approvalDeepLink } from '@/lib/approvals';
import { queryKeys } from '@/lib/query-keys';

function client(channels?: { channelID: string; channelName: string }[]) {
  const qc = new QueryClient();
  if (channels) qc.setQueryData(queryKeys.userChannels(), channels);
  return qc;
}

describe('approvalDeepLink', () => {
  it('links a conversation by its id, with no lookup', () => {
    expect(approvalDeepLink(client(), 'dm-9', 'conversation')).toBe('/conversation/dm-9');
  });

  it('links a channel by the slug of its name in the cached channel list', () => {
    const qc = client([
      { channelID: 'ch-0', channelName: 'random' },
      { channelID: 'ch-7', channelName: 'General Stuff' },
    ]);
    expect(approvalDeepLink(qc, 'ch-7', 'channel')).toBe('/channel/general-stuff');
  });

  it('gives no link for a channel missing from the cached list', () => {
    expect(approvalDeepLink(client([{ channelID: 'ch-0', channelName: 'random' }]), 'ch-7', 'channel')).toBe('');
  });

  it('gives no link before the channel list has loaded', () => {
    expect(approvalDeepLink(client(), 'ch-7', 'channel')).toBe('');
  });
});
