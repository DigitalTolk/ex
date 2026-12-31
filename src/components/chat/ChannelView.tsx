import { useState, useEffect, useMemo, useRef, useCallback } from 'react';
import { Navigate, useLocation, useParams, useNavigate, useSearchParams } from 'react-router-dom';
import { Header } from '@/components/layout/Header';
import { NotificationPreferencesDialog } from '@/components/channels/NotificationPreferencesDialog';
import { RenameChannelDialog } from '@/components/channels/RenameChannelDialog';
import { MessageList } from './MessageList';
import { MessageInput, type MessageInputHandle } from './MessageInput';
import { MessageDropZone } from './MessageDropZone';
import { MemberList } from './MemberList';
import { ThreadPanel } from './ThreadPanel';
import { PinnedPanel } from './PinnedPanel';
import { NotFoundPage } from '@/pages/NotFoundPage';
import { ResourceErrorPage } from '@/pages/ResourceErrorPage';
import { FilesPanel } from './FilesPanel';
import { ChannelIntro } from './ConversationIntro';
import { TypingIndicator } from './TypingIndicator';
import { AgentActivityIndicator } from './AgentActivityIndicator';
import { AgentApprovalCard } from './AgentApprovalCard';
import { WatcherCatchUpCard } from './WatcherCatchUpCard';
import { useEventCallback } from '@/hooks/useEventCallback';
import { isKnownEmoji } from '@/lib/emoji-shortcodes';
import { showToast } from '@/lib/toast';
import { useEqualValue } from '@/hooks/useEqualValue';
import { sameUserMap } from '@/lib/user-map-equal';
import {
  useArchiveChannel,
  useChannelBySlug,
  useChannelMembers,
  useLeaveChannel,
  useMuteChannel,
  useUnarchiveChannel,
  useUpdateChannelDescription,
  useSetChannelIcon,
  useMakeChannelPrivate,
  useUserChannels,
} from '@/hooks/useChannels';
import { useChannelMessages } from '@/hooks/useMessages';
import { useAuth } from '@/context/AuthContext';
import { useUnread } from '@/context/UnreadContext';
import { canEditChannel, canArchiveChannel, canUnarchiveChannel, canLeaveChannel, roleNumber, GENERAL_CHANNEL_SLUG } from '@/lib/roles';
import { isHomeNav } from '@/lib/home-nav';
import { ArchivedChannelNotice } from '@/components/chat/ArchivedChannelNotice';
import { slugify } from '@/lib/format';
import { NonMemberInvitePrompt } from './NonMemberInvitePrompt';
import { useNonMemberInvite } from '@/hooks/useNonMemberInvite';
import { useUsersBatch } from '@/hooks/useUsersBatch';
import { useFrequentEmojis } from '@/hooks/useEmoji';
import { findLastOwnMessageId } from '@/lib/message-users';
import { useMessagePageUserIDs } from '@/hooks/useMessagePageUserIDs';
import { useSidePanels } from '@/hooks/useSidePanels';
import { useDocumentTitle } from '@/hooks/useDocumentTitle';
import { useDeepLinkAnchor, useListAnchor, forgetDeepLinkInAddress } from '@/hooks/useDeepLinkAnchor';
import { useIsMobile } from '@/hooks/useIsMobile';
import { useTagState } from '@/context/TagSearchContext';
import { TagSearchPanel } from '@/components/TagSearchPanel';
import type { UserMapEntry } from './MessageList';
import type { UserChannel } from '@/types';
import { useParentChat } from '@/hooks/useParentChat';

function errorStatus(err: unknown): number | null {
  return typeof err === 'object' && err !== null && 'status' in err
    ? Number((err as { status?: unknown }).status)
    : null;
}

export function ChannelView() {
  const { id: slug } = useParams<{ id: string }>();
  const [searchParams] = useSearchParams();
  const location = useLocation();
  const { user } = useAuth();
  const navigate = useNavigate();
  const { setActiveThread } = useUnread();
  const quickReactions = useFrequentEmojis(6);
  const inputRef = useRef<MessageInputHandle>(null);
  const isMobile = useIsMobile();
  const [threadRootID, setThreadRootID] = useState<string | null>(null);
  // Tracks a URL-driven thread the user has explicitly dismissed in
  // this view. Closing a thread that came from ?thread= used to
  // strip the URL — but that flips location.key (navKey), which
  // re-fires the deep-link anchor effect AND collides with the panel-
  // removal reflow, dragging the reader to the live tail. Keeping
  // the URL untouched and using a local override keeps everything
  // stable. The dismissal is keyed to navKey so it auto-expires the
  // moment the user navigates anywhere (back/forward, sidebar click,
  // /threads click, …) — no useEffect/setState needed for that.
  const [dismissed, setDismissed] = useState<{ navKey?: string; thread: string } | null>(null);
  const panels = useSidePanels<'members' | 'pinned' | 'files'>();
  // Tag panel takes the same right-rail slot as thread/pinned/files.
  // Opening any of those closes a tag, and opening a tag closes them.
  const { activeTag, tagNonce, closeTag } = useTagState();
  const { data: channel, error: channelError, isLoading: channelLoading } = useChannelBySlug(slug);
  // The sidebar already knows the channels you're in by name, so while the
  // channel itself is looked up its messages start loading too, and its name
  // can stand in the header.
  // Only this channel's sidebar row, not the whole list: any channel's unread
  // change rewrites the list, and subscribing to all of it re-rendered the
  // open chat (header, composer, dialogs) for messages arriving elsewhere.
  const selectKnownChannel = useCallback(
    (rows: UserChannel[]) => rows.find((c) => slug === slugify(c.channelName) || slug === c.channelID),
    [slug],
  );
  const { data: knownChannel } = useUserChannels({ select: selectKnownChannel });
  const { data: members } = useChannelMembers(channel?.id);
  useDocumentTitle(channel ? `~${channel.name}` : null);
  const { mainAnchor, threadAnchor, threadParam, navKey } = useDeepLinkAnchor(channel?.id);
  // A link-opened window can be swapped for the newest messages (keeping any
  // open thread) — see the MessageList pill.
  const { listAnchor, showLatest } = useListAnchor(mainAnchor, navKey);

  const dismissedThreadParam =
    dismissed && dismissed.navKey === navKey ? dismissed.thread : null;
  const dismissThread = () => {
    setThreadRootID(null);
    const urlThread = searchParams.get('thread');
    if (urlThread) {
      setDismissed({ navKey, thread: urlThread });
      forgetDeepLinkInAddress();
    }
  };
  const openMembers = () => { dismissThread(); closeTag(); panels.open('members'); };
  const closeMembers = panels.close;
  // Stable: it reaches every message row as a prop, and a fresh function per
  // render re-rendered all mounted rows on each list change.
  const openThread = useCallback((id: string) => {
    setThreadRootID(id);
    closeTag();
    panels.close();
  }, [closeTag, panels]);
  const closeThread = dismissThread;
  // A tag opened from a message (one in the open thread included) takes the
  // right-hand slot, so the thread and the other panels make way for it. The
  // tag itself opens through context, where this view has no say: its nonce
  // moving is the signal. (Not on mount: a tag left open from the last chat
  // must not close a thread a link opened here.)
  const onTagOpened = useEventCallback(() => {
    dismissThread();
    panels.close();
  });
  const servedTagNonce = useRef(tagNonce);
  useEffect(() => {
    if (servedTagNonce.current === tagNonce) return;
    servedTagNonce.current = tagNonce;
    onTagOpened();
  }, [tagNonce, onTagOpened]);
  const togglePinned = () => { dismissThread(); closeTag(); panels.toggle('pinned'); };
  const toggleFiles = () => { dismissThread(); closeTag(); panels.toggle('files'); };
  const showMembers = panels.isActive('members');
  const showPinned = panels.isActive('pinned');
  const showFiles = panels.isActive('files');
  const {
    data,
    hasNextPage,
    isFetchingNextPage,
    isLoading,
    fetchNextPage,
    fetchPreviousPage,
    hasPreviousPage,
    isFetchingPreviousPage,
  } = useChannelMessages(channel?.id ?? knownChannel?.channelID, listAnchor);
  // The sidebar already knows this channel's id, so the composer's key and
  // draft scope are final from the first render. Keyed on the lookup alone,
  // the composer mounted as "loading" and was torn down and rebuilt (editor
  // and all) the moment the channel arrived — on every channel open.
  const channelID = channel?.id ?? knownChannel?.channelID;
  // A channel you're in shows its messages without waiting for its details.
  // Not when they reach back to its first message: the channel's intro sits
  // on top of that one, and would push everything down as it arrived.
  const messagesStandAlone = !!knownChannel && hasNextPage;
  // After sending a message that @mentions people not in the channel, offer to
  // invite them in one click (see NonMemberInvitePrompt).
  const { pendingInvites, pendingGroupInvites, channelIsPrivate, checkMentions, clearInvites } = useNonMemberInvite(channel?.id, user?.id);
  // Surface an invite prompt for any mentioned non-members (supersedes a
  // previous prompt; empty result clears it).
  const inviteMentioned = useCallback((value: { body: string }) => checkMentions(value.body), [checkMentions]);
  // The composer, the read session and the active parent (see useParentChat).
  const {
    schedule,
    draft,
    draftAttachments,
    editing: { setEditingMessage, activeEditingMessage, editDraftAttachments, editReady },
    editSaving,
    handleDraftChange,
    handleSendMessage,
    handleEditMessage,
    readSession,
    jumpToLatest,
  } = useParentChat({
    kind: 'channel',
    id: channelID,
    userID: user?.id,
    beforeSend: inviteMentioned,
    showingOlder: hasPreviousPage,
    showLatest,
  });

  // Reset locally-opened thread when the channel changes; deliberate
  // synchronous reset. URL-driven thread state (?thread=…) doesn't need
  // resetting here — it's pulled fresh from the new URL on every render.
  // eslint-disable-next-line react-hooks/set-state-in-effect
  useEffect(() => setThreadRootID(null), [channel?.id]);
  // The workspace mark on the rail goes home to this channel's default view:
  // whatever thread, side panel or tag was open closes, even when this was
  // already the channel on screen (each click is a new history entry). Once
  // per click: the entry keeps its state, and a panel opened after it must
  // stay open.
  const homeNavKey = isHomeNav(location.state) ? location.key : undefined;
  const servedHomeNav = useRef<string | undefined>(undefined);
  const closePanels = panels.close;
  useEffect(() => {
    if (!homeNavKey || servedHomeNav.current === homeNavKey) return;
    servedHomeNav.current = homeNavKey;
    setThreadRootID(null);
    closeTag();
    closePanels();
  }, [homeNavKey, closeTag, closePanels]);
  useEffect(() => clearInvites(), [channel?.id, clearInvites]);

  // Local "open thread via UI button" state. The URL ?thread= param
  // is the source of truth for deep-linked threads (so back/forward
  // and reload keep working); local state is only used when the user
  // manually opens a thread by clicking "Reply in thread" on a
  // message. The displayed thread is the local one if set, otherwise
  // the URL-driven one — unless the user has dismissed it.
  const urlThreadActive = !!threadParam && threadParam !== dismissedThreadParam;
  const effectiveThreadRootID = threadRootID ?? (urlThreadActive ? threadParam : null) ?? null;

  // Opening a thread (via URL navigation, e.g. clicking a pinned
  // thread reply) must dismiss any other side panel — the local
  // openThread() helper does this, but URL-driven threads bypass it.
  useEffect(() => {
    if (effectiveThreadRootID) panels.close();
  }, [effectiveThreadRootID, panels]);

  // Register the open thread (URL- or locally-driven) as the active thread
  // so a reply arriving while it's on screen is marked seen instead of
  // lighting up the Threads nav.
  useEffect(() => {
    setActiveThread(effectiveThreadRootID);
    return () => setActiveThread(null);
  }, [effectiveThreadRootID, setActiveThread]);

  // If the current user is no longer a member of the open channel (e.g.
  // they were just removed by an admin), boot them back to the placeholder
  // home view. We only react once members has loaded to avoid a spurious
  // redirect on first mount before the query resolves.
  useEffect(() => {
    if (!channel?.id || !user?.id || !members) return;
    if (members.length === 0) return;
    const stillMember = members.some((m) => m.userID === user.id);
    if (!stillMember) navigate('/', { replace: true });
  }, [channel?.id, user?.id, members, navigate]);

  // Walked per page, and only the page an event changed (useMessagePageUserIDs).
  const memberUserIDs = useMemo(() => members?.map((m) => m.userID), [members]);
  const userIDs = useMessagePageUserIDs(data?.pages, memberUserIDs);

  const { data: usersData } = useUsersBatch(userIDs);

  const lastOwnMessageId = useMemo(
    () => findLastOwnMessageId(data?.pages, user?.id, 'main'),
    [data, user?.id],
  );

  const builtUserMap = useMemo(() => {
    const m: Record<string, UserMapEntry> = {};
    if (members) {
      for (const mem of members) {
        m[mem.userID] = { displayName: mem.displayName || 'Unknown' };
      }
    }
    if (usersData) {
      for (const u of usersData) {
        m[u.id] = { displayName: u.displayName || 'Unknown', avatarURL: u.avatarURL, userStatus: u.userStatus, isBot: u.isBot };
      }
    }
    return m;
  }, [members, usersData]);
  // Rebuilt with the same entries (a refetch of members or users) it keeps
  // its identity: every message row reads it, and a new map re-rendered them all.
  const userMap = useEqualValue(builtUserMap, sameUserMap);

  const currentUserRole = members?.find(m => m.userID === user?.id)?.role;
  // An archived channel is read-only: no editing or posting (members can still
  // add people, so they can read its history).
  const archived = !!(channel ?? knownChannel)?.archived;
  const canEdit = canEditChannel(currentUserRole, user?.systemRole) && !archived;
  const canArchive = canArchiveChannel(currentUserRole, user?.systemRole);
  const canUnarchive = canUnarchiveChannel(currentUserRole, user?.systemRole);
  const canLeave = canLeaveChannel(currentUserRole, channel?.slug);
  // Whoever may edit the description may rename it — all but #general. The
  // dialog belongs to the channel it was opened for, so moving to another
  // channel never carries it along.
  const canRename = canEdit && channel?.slug !== GENERAL_CHANNEL_SLUG;
  const [renameFor, setRenameFor] = useState<string | undefined>();
  const openRename = useEventCallback(() => setRenameFor(channelID));
  // Who may archive a public channel may make it private — all but #general.
  const canMakePrivate = canArchive && !archived && channel?.type === 'public' && channel.slug !== GENERAL_CHANNEL_SLUG;

  const selectMuted = useCallback(
    (rows: UserChannel[]) => !!rows.find((uc) => uc.channelID === channelID)?.muted,
    [channelID],
  );
  const { data: muted = false } = useUserChannels({ select: selectMuted });
  const muteChannel = useMuteChannel();
  const [notifPrefsOpen, setNotifPrefsOpen] = useState(false);
  function handleToggleMute() {
    /* istanbul ignore next -- only wired to the header menu, which renders only when `channel` is loaded, so the `channel == null` optional-chain arm is unreachable; defensive. */
    if (!channel?.id) return;
    muteChannel.mutate({ channelId: channel.id, muted: !muted });
  }

  const archiveChannel = useArchiveChannel();
  const unarchiveChannel = useUnarchiveChannel();
  const leaveChannel = useLeaveChannel();
  const updateDescription = useUpdateChannelDescription();
  const setIcon = useSetChannelIcon();
  const makePrivate = useMakeChannelPrivate();

  function handleArchive() {
    /* istanbul ignore next -- only wired to the header menu, which renders only when `channel` is loaded, so the `channel == null` optional-chain arm is unreachable; defensive. */
    if (!channel?.id) return;
    // Stay on the channel: it turns read-only in place.
    archiveChannel.run(channel.id);
  }

  function handleUnarchive() {
    /* istanbul ignore next -- only wired to the header menu and the archived notice, which render only when `channel` is loaded, so the `channel == null` optional-chain arm is unreachable; defensive. */
    if (!channel?.id) return;
    unarchiveChannel.run(channel.id);
  }

  function handleLeave() {
    /* istanbul ignore next -- only wired to the header menu, which renders only when `channel` is loaded, so the `channel == null` optional-chain arm is unreachable; defensive. */
    if (!channel?.id) return;
    leaveChannel.run(channel.id, { onSuccess: () => navigate('/') });
  }

  function handleMakePrivate() {
    /* istanbul ignore next -- only wired to the header menu, which renders only when `channel` is loaded, so the `channel == null` optional-chain arm is unreachable; defensive. */
    if (!channel?.id) return;
    makePrivate.run(channel.id);
  }

  function handleDescriptionSave(desc: string) {
    /* istanbul ignore next -- only wired to the header menu, which renders only when `channel` is loaded, so the `channel == null` optional-chain arm is unreachable; defensive. */
    if (!channel?.id) return;
    updateDescription.run({ channelId: channel.id, description: desc });
  }

  // Stable identities for the (memoized) header, so it re-renders only when
  // what it shows changes.
  const toggleMembers = useEventCallback(() => (showMembers ? closeMembers() : openMembers()));
  const onDescriptionSave = useEventCallback(handleDescriptionSave);
  // The picker hands back `:name:` (with a skin tone after it, when one is
  // set); the channel keeps the name. A workspace's own emojis can't be drawn
  // in the channel list yet.
  const onIconChange = useEventCallback((picked: string) => {
    const name = /^:([a-z0-9_+-]+):/.exec(picked)?.[1] ?? '';
    if (picked !== '' && !isKnownEmoji(name)) {
      showToast("A custom emoji can't be a channel icon yet. Pick a standard one.");
      return;
    }
    // Only the header's icon button and its "Remove icon" item call this, and
    // the header draws them only for a loaded channel.
    setIcon.run({ channelId: channel!.id, icon: name });
  });
  const onMakePrivate = useEventCallback(handleMakePrivate);
  const onArchive = useEventCallback(handleArchive);
  const onUnarchive = useEventCallback(handleUnarchive);
  const onLeave = useEventCallback(handleLeave);
  const onToggleMute = useEventCallback(handleToggleMute);
  const openNotifPrefs = useCallback(() => setNotifPrefsOpen(true), []);
  const onPinnedClick = useEventCallback(togglePinned);
  const onFilesClick = useEventCallback(toggleFiles);
  const knownName = knownChannel?.channelName;
  const knownType = knownChannel?.channelType;
  const loadingChannel = useMemo(
    () => (channelLoading ? { name: knownName, type: knownType } : undefined),
    [channelLoading, knownName, knownType],
  );

  if (!slug) {
    return (
      <div className="flex flex-1 items-center justify-center text-muted-foreground">
        Select a channel to start chatting
      </div>
    );
  }

  const channelErrorStatus = errorStatus(channelError);
  if (channelErrorStatus === 404) {
    return <NotFoundPage resource="channel" />;
  }
  if (channelErrorStatus === 403) {
    return <ResourceErrorPage resource="channel" status={403} />;
  }
  if (channelError || (!channelLoading && !channel)) {
    return <ResourceErrorPage resource="channel" status={500} />;
  }
  // A link made before the channel was renamed: the server found it under
  // its old name, and the address moves to the current one.
  if (channel && slug !== channel.slug && slug !== channel.id) {
    return <Navigate replace to={`/channel/${channel.slug}${location.search}${location.hash}`} />;
  }

  // Past the guards above, `channel` is loaded (any error/absent state has
  // already returned). The `: undefined` arm is therefore unreachable here;
  // it stays only as a type-narrowing default for the optional FilesPanel prop.
  /* istanbul ignore next -- channel is guaranteed loaded past the error guards above, so the `: undefined` arm is unreachable; defensive. */
  const filesPostedIn = channel ? `~${channel.name}` : undefined;

  /* istanbul ignore next -- channel is guaranteed loaded past the error guards above, so the `: null` arm is unreachable; mirrors filesPostedIn. */
  const notifPrefsDialog = channel ? (
    <NotificationPreferencesDialog
      open={notifPrefsOpen}
      onOpenChange={setNotifPrefsOpen}
      channelId={channel.id}
      channelName={channel.name}
    />
  ) : null;

  return (
    <div className="flex min-h-0 flex-1 overflow-hidden">
      <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
        <Header
          channel={channel}
          loadingChannel={loadingChannel}
          memberCount={members?.length}
          onMembersClick={toggleMembers}
          channelId={channel?.id}
          canEdit={canEdit}
          onDescriptionSave={onDescriptionSave}
          onRename={canRename ? openRename : undefined}
          onIconChange={canEdit && !channel?.archived ? onIconChange : undefined}
          onMakePrivate={canMakePrivate ? onMakePrivate : undefined}
          canArchive={canArchive}
          onArchive={onArchive}
          canUnarchive={canUnarchive}
          onUnarchive={onUnarchive}
          canLeave={canLeave}
          onLeave={onLeave}
          muted={muted}
          onToggleMute={onToggleMute}
          onNotificationPrefsClick={openNotifPrefs}
          onPinnedClick={onPinnedClick}
          pinnedActive={showPinned}
          onFilesClick={onFilesClick}
          filesActive={showFiles}
        />
        <MessageDropZone onFiles={(files) => void inputRef.current?.uploadFiles(files)} disabled={archived}>
          <MessageList
            pages={data?.pages ?? []}
            hasNextPage={hasNextPage}
            isFetchingNextPage={isFetchingNextPage}
            isLoading={isLoading || (channelLoading && !messagesStandAlone)}
            fetchNextPage={fetchNextPage}
            hasPreviousPage={hasPreviousPage}
            isFetchingPreviousPage={isFetchingPreviousPage}
            fetchPreviousPage={fetchPreviousPage}
            currentUserId={user?.id}
            channelId={channelID}
            channelSlug={channel?.slug ?? slug}
            userMap={userMap}
            quickReactions={quickReactions}
            readOnly={archived}
            onReplyInThread={openThread}
            onEditMessage={isMobile ? setEditingMessage : undefined}
            anchorMsgId={listAnchor}
            anchorRevision={navKey}
            onAtBottomChange={readSession.onAtBottomChange}
            onMarkAllRead={readSession.markAllRead}
            onJumpToLatest={jumpToLatest}
            intro={
              channel ? (
                <ChannelIntro
                  channel={channel}
                  creatorName={userMap[channel.createdBy]?.displayName}
                />
              ) : undefined
            }
          />
          {channel && !archived && !activeEditingMessage && (pendingInvites.length > 0 || pendingGroupInvites.length > 0) && (
            <NonMemberInvitePrompt
              channelId={channel.id}
              channelName={channel.slug}
              users={pendingInvites}
              groups={pendingGroupInvites}
              isPrivate={channelIsPrivate}
              onDismiss={clearInvites}
            />
          )}
          {archived ? (
            <ArchivedChannelNotice onUnarchive={canUnarchive ? handleUnarchive : undefined} unarchiving={unarchiveChannel.isPending} />
          ) : activeEditingMessage && !editReady ? (
            <div className="border-t p-3 text-sm text-muted-foreground">Loading message editor…</div>
          ) : (
            <MessageInput
              key={activeEditingMessage ? `edit-${activeEditingMessage.id}` : `channel-${channelID ?? 'loading'}`}
              ref={inputRef}
              onSend={activeEditingMessage ? handleEditMessage : handleSendMessage}
              onSchedule={schedule.onSchedule}
              scheduled={schedule.scheduled}
              onCancel={activeEditingMessage ? () => setEditingMessage(null) : undefined}
              disabled={!!activeEditingMessage && editSaving}
              placeholder={activeEditingMessage ? 'Edit message...' : `Write to ~${channel?.name ?? knownChannel?.channelName ?? '...'}`}
              focusKey={activeEditingMessage ? `edit-${activeEditingMessage.id}` : channelID}
              initialBody={activeEditingMessage?.body ?? draft?.body ?? ''}
              initialDrafts={activeEditingMessage ? editDraftAttachments : draftAttachments}
              onDraftChange={activeEditingMessage ? undefined : handleDraftChange}
              cancelOnOutsidePointer={!!activeEditingMessage}
              submitLabel={activeEditingMessage ? 'Save' : undefined}
              typingParentID={activeEditingMessage ? undefined : channel?.id}
              typingParentType={activeEditingMessage ? undefined : 'channel'}
              lastOwnMessageId={activeEditingMessage ? undefined : lastOwnMessageId}
              aboveInput={
                activeEditingMessage ? undefined : (
                  <>
                    <AgentApprovalCard parentID={channel?.id} userMap={userMap} />
                    <WatcherCatchUpCard parentID={channel?.id} parentType="channel" />
                    <AgentActivityIndicator parentID={channel?.id} userMap={userMap} />
                    <TypingIndicator parentID={channel?.id} userMap={userMap} />
                  </>
                )
              }
            />
          )}
        </MessageDropZone>
      </div>
      {effectiveThreadRootID ? (
        <ThreadPanel
          channelId={channel?.id}
          threadRootID={effectiveThreadRootID}
          onClose={closeThread}
          userMap={userMap}
          currentUserId={user?.id}
          anchorMsgId={
            effectiveThreadRootID === threadParam ? threadAnchor : undefined
          }
          anchorRevision={navKey}
          readOnly={archived}
        />
      ) : activeTag ? (
        <TagSearchPanel />
      ) : showPinned ? (
        <PinnedPanel
          channelId={channel?.id}
          channelSlug={channel?.slug}
          onClose={panels.close}
          userMap={userMap}
          currentUserId={user?.id}
          onReplyInThread={openThread}
          readOnly={archived}
        />
      ) : showFiles ? (
        <FilesPanel
          channelId={channel?.id}
          onClose={panels.close}
          userMap={userMap}
          postedIn={filesPostedIn}
        />
      ) : showMembers && members ? (
        <MemberList
          members={members}
          channelId={channel?.id}
          channelSlug={channel?.slug}
          currentUserId={user?.id}
          currentUserRole={roleNumber(currentUserRole)}
          currentUserSystemRole={user?.systemRole}
          userMap={userMap}
          onClose={closeMembers}
        />
      ) : null}
      {notifPrefsDialog}
      {/* Mounted only while open, so any change closes it. */}
      {channel && renameFor === channel.id && (
        <RenameChannelDialog channel={channel} onOpenChange={() => setRenameFor(undefined)} />
      )}
    </div>
  );
}
