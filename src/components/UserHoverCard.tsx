import { Fragment, memo, useEffect, useRef, useState, type ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { MessageSquare } from 'lucide-react';
import { apiFetch } from '@/lib/api';
import { queryKeys } from '@/lib/query-keys';
import { useOpenDM } from '@/hooks/useConversations';
import { useUserGroupsForUser } from '@/hooks/useUserGroups';
import { getInitials } from '@/lib/format';
import { PopoverPortal } from '@/components/PopoverPortal';
import { UserStatusIndicator } from '@/components/UserStatusIndicator';
import { PresenceDot } from '@/components/PresenceDot';
import { presenceNotchStyle } from '@/lib/presence';
import { useIsOnline } from '@/stores/presence';
import { formatStatusUntil } from '@/lib/user-status';
import { formatLastSeen, formatLocalTime, formatTimeZoneDelta, formatTimeZoneName, isValidTimeZone } from '@/lib/user-time';
import type { User, UserStatus } from '@/types';

interface UserHoverCardProps {
  userId: string;
  displayName: string;
  avatarURL?: string;
  userStatus?: UserStatus;
  online?: boolean;
  currentUserId?: string;
  showInlineStatus?: boolean;
  triggerClassName?: string;
  // When set, the card renders the minimal "integration" variant: the
  // display name + "This post was created by an integration from @owner",
  // with no status/email/timezone/DM fields. Used for incoming-webhook posts
  // so they read as an integration, not a person. The owner is fetched by
  // integrationOwnerID when the card opens; without one (posts from before
  // owners were recorded) the card names nobody.
  integration?: boolean;
  integrationOwnerID?: string;
  children: ReactNode;
}

// The popover's subtree — the user fetch, the DM mutation, the router hook
// and the derived fields — lives in UserHoverCardContent and mounts only while
// the card is open. Three cards mount per message row (avatar, name, mention
// pills), so a closed card must cost no more than its trigger span.
function UserHoverCardImpl({
  userId,
  displayName,
  avatarURL,
  userStatus,
  online,
  currentUserId,
  showInlineStatus = true,
  triggerClassName = 'inline-flex cursor-pointer items-center gap-1 align-middle',
  integration,
  integrationOwnerID,
  children,
}: UserHoverCardProps) {
  const [open, setOpen] = useState(false);
  const triggerRef = useRef<HTMLSpanElement>(null);
  // Mention hovers know only userId; author hovers pass `online` and
  // `avatarURL` from their userMap. Fall back to the per-user presence
  // selector (re-renders only when THIS user's flag flips) and the lazy
  // /users fetch so both paths render identical chrome.
  const storeOnline = useIsOnline(userId);
  const effectiveOnline = online ?? storeOnline;
  // The status the open card fetched, so the inline indicator keeps showing
  // it after the card closes (as it did when the fetch lived up here).
  const [fetchedStatus, setFetchedStatus] = useState<UserStatus | undefined>(undefined);
  const inlineStatus = userStatus ?? fetchedStatus;

  return (
    <>
      <span
        ref={triggerRef}
        className={triggerClassName}
        onClick={(e) => {
          e.preventDefault();
          e.stopPropagation();
          setOpen((v) => !v);
        }}
      >
        {children}
        {showInlineStatus && !integration && <UserStatusIndicator status={inlineStatus} />}
      </span>
      <PopoverPortal
        open={open}
        triggerRef={triggerRef}
        onDismiss={() => setOpen(false)}
        estimatedHeight={180}
        estimatedWidth={320}
        preferredSide="bottom"
        preferredAlign="start"
        role="tooltip"
        mobileSheet
        className="w-80 rounded-md border bg-popover p-3 shadow-lg touch:w-screen touch:max-w-none touch:rounded-b-none touch:rounded-t-xl touch:border-b-0 touch:pb-[calc(var(--sheet-safe-bottom,env(safe-area-inset-bottom))+0.75rem)] touch:pl-[max(0.75rem,env(safe-area-inset-left))] touch:pr-[max(0.75rem,env(safe-area-inset-right))]"
      >
        {open ? (
          integration ? (
            <IntegrationCardContent displayName={displayName} avatarURL={avatarURL} ownerID={integrationOwnerID} />
          ) : (
            <UserHoverCardContent
              userId={userId}
              displayName={displayName}
              avatarURL={avatarURL}
              userStatus={userStatus}
              effectiveOnline={effectiveOnline}
              isSelf={currentUserId === userId}
              onClose={() => setOpen(false)}
              onStatus={setFetchedStatus}
            />
          )
        ) : null}
      </PopoverPortal>
    </>
  );
}

export const UserHoverCard = memo(UserHoverCardImpl);

// IntegrationCardContent is the open card of a webhook post: the integration
// and, once fetched, the person who set it up.
function IntegrationCardContent({
  displayName,
  avatarURL,
  ownerID,
}: {
  displayName: string;
  avatarURL?: string;
  ownerID?: string;
}) {
  const { data: owner } = useQuery<Partial<User>>({
    queryKey: queryKeys.user(ownerID ?? ''),
    // Only runs with an ownerID (enabled below); encoded so an ID from a
    // message can only name a user, never another API path.
    queryFn: () => apiFetch<Partial<User>>(`/api/v1/users/${encodeURIComponent(ownerID as string)}`),
    enabled: !!ownerID,
    staleTime: 30_000,
  });
  return (
    <div data-testid="hover-card-integration">
      <div className="flex items-start gap-3">
        <Avatar className="h-12 w-12">
          {avatarURL && <AvatarImage src={avatarURL} alt="" />}
          <AvatarFallback className="bg-primary/10 text-sm">
            {getInitials(displayName)}
          </AvatarFallback>
        </Avatar>
        <div className="flex-1 min-w-0">
          <p className="truncate text-sm font-semibold">{displayName}</p>
          <p className="text-xs text-muted-foreground">Integration</p>
        </div>
      </div>
      <p className="mt-3 text-sm leading-snug text-muted-foreground">
        {owner?.displayName
          ? `This post was created by an integration from @${owner.displayName}.`
          : 'This post was created by an integration.'}
      </p>
    </div>
  );
}

function UserHoverCardContent({
  userId,
  displayName,
  avatarURL,
  userStatus,
  effectiveOnline,
  isSelf,
  onClose,
  onStatus,
}: {
  userId: string;
  displayName: string;
  avatarURL?: string;
  userStatus?: UserStatus;
  effectiveOnline: boolean;
  isSelf: boolean;
  onClose: () => void;
  onStatus: (status: UserStatus | undefined) => void;
}) {
  // The shared "message this person" path: navigates on success, toasts on
  // failure (this card's own copy used to fail silently).
  const { openDM, isPending: openDMPending } = useOpenDM();
  // The enabled groups this person belongs to. A guest viewer is refused
  // (guests can't use groups) and sees none.
  const { data: userGroups = [] } = useUserGroupsForUser(userId);

  // Non-admin viewers receive a limited payload (status, displayName,
  // avatarURL); admins get the full record including authProvider — both
  // paths are sufficient to render the inactive badge correctly.
  const { data: userDetails } = useQuery<Partial<User>>({
    queryKey: queryKeys.user(userId),
    queryFn: () => apiFetch<Partial<User>>(`/api/v1/users/${encodeURIComponent(userId)}`),
    staleTime: 30_000,
  });
  const inactive = userDetails?.status === 'deactivated';
  const effectiveAvatar = avatarURL ?? userDetails?.avatarURL;
  const effectiveStatus = userStatus ?? userDetails?.userStatus;
  useEffect(() => {
    onStatus(userDetails?.userStatus);
  }, [userDetails?.userStatus, onStatus]);
  const lastSeen = formatLastSeen(userDetails?.lastSeenAt, effectiveOnline);
  const effectiveTimeZone = isValidTimeZone(userDetails?.timeZone) ? userDetails.timeZone : undefined;
  const timeZoneDelta = formatTimeZoneDelta(effectiveTimeZone);
  const timeZoneName = formatTimeZoneName(effectiveTimeZone);

  return (
        <div>
          <div data-testid="hover-card-header" className="flex items-start gap-3">
            <div className="relative">
              <Avatar className="h-12 w-12" style={presenceNotchStyle(12)}>
                {effectiveAvatar && <AvatarImage src={effectiveAvatar} alt="" />}
                <AvatarFallback className="bg-primary/10 text-sm">
                  {getInitials(displayName)}
                </AvatarFallback>
              </Avatar>
              <PresenceDot online={effectiveOnline} size={12} testId="hover-online-dot" />
            </div>
            <div className="flex-1 min-w-0">
              <div className="flex items-center gap-1.5">
                <p className="truncate text-sm font-semibold">{displayName}</p>
                <UserStatusIndicator status={effectiveStatus} tooltip={false} />
                {inactive && (
                  <Badge variant="destructive" data-testid="hover-status-inactive">
                    Inactive
                  </Badge>
                )}
              </div>
              <p className="text-xs text-muted-foreground">
                {effectiveOnline ? 'Online' : 'Offline'}
              </p>
              {effectiveStatus && (
                <p
                  data-testid="hover-status-line"
                  title={formatStatusUntil(effectiveStatus.clearAt)}
                  className="mt-1 whitespace-normal break-words text-xs leading-snug text-muted-foreground"
                >
                  {effectiveStatus.text}
                </p>
              )}
            </div>
          </div>
          {/* One label column for every row, sized to the widest label, so the
              values line up whatever each row holds. */}
          <dl className="mt-3 grid grid-cols-[max-content_minmax(0,1fr)] gap-x-3 gap-y-1 text-xs">
            {userDetails?.email && (
              <div className="contents">
                <dt className="whitespace-nowrap text-muted-foreground">Email</dt>
                <dd className="min-w-0 truncate text-right">
                  <a
                    className="text-link transition-colors hover:text-link/80"
                    href={`mailto:${userDetails.email}`}
                  >
                    {userDetails.email}
                  </a>
                </dd>
              </div>
            )}
            {userDetails?.phone && (
              <div className="contents">
                <dt className="whitespace-nowrap text-muted-foreground">Phone</dt>
                <dd className="min-w-0 truncate text-right">
                  <a
                    className="text-link transition-colors hover:text-link/80"
                    href={`tel:${userDetails.phone}`}
                  >
                    {userDetails.phone}
                  </a>
                </dd>
              </div>
            )}
            {userDetails?.department && (
              <div className="contents">
                <dt className="whitespace-nowrap text-muted-foreground">Department</dt>
                <dd className="min-w-0 text-right" data-testid="hover-card-department">
                  <span className="break-words">{userDetails.department}</span>
                </dd>
              </div>
            )}
            {userDetails?.manager && (
              <div className="contents">
                <dt className="whitespace-nowrap text-muted-foreground">Manager</dt>
                <dd className="min-w-0 text-right">
                  <span className="break-words">{userDetails.manager.displayName}</span>
                </dd>
              </div>
            )}
            {effectiveTimeZone && (
              <div className="contents">
                <dt className="whitespace-nowrap text-muted-foreground">Local time</dt>
                <dd className="text-right">
                  {formatLocalTime(effectiveTimeZone)}
                  {timeZoneDelta && <span className="ml-1 text-muted-foreground">({timeZoneDelta})</span>}
                </dd>
              </div>
            )}
            {timeZoneName && (
              <div className="contents">
                <dt className="whitespace-nowrap text-muted-foreground">Timezone</dt>
                <dd className="min-w-0 text-right">
                  <span className="break-words">{timeZoneName}</span>
                </dd>
              </div>
            )}
            {lastSeen && (
              <div className="contents">
                <dt className="whitespace-nowrap text-muted-foreground">Last seen</dt>
                <dd className="text-right">{lastSeen}</dd>
              </div>
            )}
            {userGroups.length > 0 && (
              <div className="contents">
                <dt className="whitespace-nowrap text-muted-foreground">Squads</dt>
                {/* Every squad, wrapping between handles, never inside one. */}
                <dd className="min-w-0 text-right" data-testid="hover-card-usergroups">
                  {userGroups.map((g, i) => (
                    <Fragment key={g.id}>
                      {i > 0 && ', '}
                      <span className="whitespace-nowrap">{`@${g.handle}`}</span>
                    </Fragment>
                  ))}
                </dd>
              </div>
            )}
          </dl>
          {!isSelf && (
            <Button
              size="sm"
              variant="outline"
              className="mt-3 w-full"
              onClick={() => openDM(userId, { onSuccess: onClose })}
              disabled={openDMPending}
            >
              <MessageSquare className="mr-2 h-3.5 w-3.5" />
              Direct message
            </Button>
          )}
        </div>
  );
}
