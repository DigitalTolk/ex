export interface User {
  id: string;
  email: string;
  displayName: string;
  avatarURL?: string;
  createdAt?: string;
  updatedAt?: string;
  systemRole: 'admin' | 'member' | 'guest';
  authProvider?: 'oidc' | 'guest';
  emojiSkinTone?: '' | 'light' | 'medium_light' | 'medium' | 'medium_dark' | 'dark';
  userStatus?: UserStatus;
  timeZone?: string;
  status: string;
  online?: boolean;
  lastSeenAt?: string;
  notificationSettings?: NotificationSettings;
  // Directory attributes synced from Microsoft 365 at SSO login and by the
  // directory sweep (read-only).
  phone?: string;
  manager?: UserManager;
  department?: string;
  // A machine account (a webhook's, the reminder bot's or an API bot), its
  // handle, and an agent ("agent"): neither bots nor agents are someone to
  // tag in a reminder.
  isBot?: boolean;
  username?: string;
  kind?: string;
}

// UserManager is the employee-directory manager reference shown on profile
// surfaces; userID links to their Ex account when they have one.
export interface UserManager {
  displayName: string;
  email?: string;
  userID?: string;
}

// NotificationLevel gates which messages fire a sound + popup (desktop) or
// push (mobile). "mentions" covers mentions, DMs and keyword matches.
export type NotificationLevel = 'all' | 'mentions';

// MobileNotificationLevel adds a "default" sentinel meaning "same as desktop".
export type MobileNotificationLevel = 'default' | 'all' | 'mentions';

// NotificationSettings is the account-level baseline every channel inherits.
// Keywords are global. Per-channel overrides live on UserChannel.
export interface NotificationSettings {
  desktopLevel: NotificationLevel;
  mobileLevel: MobileNotificationLevel;
  threadReplies: boolean;
  ignoreGroupMentions: boolean;
  followAllThreads: boolean;
  keywords?: string[];
  // Do Not Disturb: until then nothing alerts the user. Set through its own
  // endpoint (see useDoNotDisturb).
  snoozeUntil?: string;
}

// ChannelNotificationOverride is the per-channel override payload. Each field
// omitted/undefined means "inherit the account default".
export interface ChannelNotificationOverride {
  desktopLevel?: NotificationLevel;
  mobileLevel?: MobileNotificationLevel;
  threadReplies?: boolean;
  ignoreGroupMentions?: boolean;
  followAllThreads?: boolean;
}

export interface UserStatus {
  emoji: string;
  text: string;
  clearAt?: string;
}

export interface Channel {
  id: string;
  name: string;
  slug: string;
  description?: string;
  // An emoji (the glyph or its name) shown in place of the globe or lock.
  icon?: string;
  type: 'public' | 'private';
  createdBy: string;
  archived: boolean;
  createdAt: string;
  updatedAt?: string;
}

export interface Message {
  id: string;
  parentID: string;
  parentType?: 'channel' | 'conversation';
  authorID: string;
  body: string;
  system?: boolean;
  createdAt: string;
  editedAt?: string;
  parentMessageID?: string;
  replyCount?: number;
  lastReplyAt?: string;
  recentReplyAuthorIDs?: string[];
  reactions?: Record<string, string[]>; // emoji -> user IDs
  attachmentIDs?: string[];
  pinned?: boolean;
  pinnedAt?: string;
  pinnedBy?: string;
  deleted?: boolean;
  noUnfurl?: boolean;
  // Server-rendered hast tree for `body`. Populated on every read
  // path; missing on legacy messages or when the server's renderer
  // is unwired. Frontend prefers this over re-parsing the markdown
  // source per render.
  rendered?: HastNode;
  webhookUsername?: string;
  webhookAvatarURL?: string;
  webhookIconEmoji?: string;
  // Who set up the webhook that posted it; named by the integration card.
  webhookOwnerID?: string;
  messageAttachments?: MessageAttachment[];
  // Agent-authored messages carry the human whose invocation produced them
  // (agents are shared — "gg" alone doesn't say whose task it served).
  agentInvokerID?: string;
  // …and the run that produced them, so "Show activity" can open the run
  // drawer (timeline, artifacts, spend) straight from the message.
  agentRunID?: string;
  // Skills the run USED (explicit /picks + invoke_skill calls) — rendered as
  // badges next to the "for <invoker>" tag.
  agentSkills?: string[];
  // Agent user id → whose watcher brought that agent here (a channel
  // subscription, not a mention). The reaction tooltip names them, since an
  // agent's run-state reactions look the same however it was invoked.
  agentWatchers?: Record<string, string>;
  // Echo of the sender's X-Client-Nonce (only on this client's own sends).
  clientNonce?: string;
  // Client-only: an optimistic row for a message still being sent, or one
  // that failed to send (shown "Not sent" with Retry / Delete).
  pendingState?: 'sending' | 'failed';
  // An app's layout (Block Kit); body stays its plain-text fallback.
  blocks?: Block[];
  // State of the message's built-in actions: who acknowledged, who voted.
  actionTallies?: ActionTally[];
  // Changes made to an app's message so far.
  version?: number;
  // Posted by its app with the app's token: its app buttons reach the app.
  appButtons?: boolean;
}

// ---- Blocks (an app's message layout; the server normalizes every one:
// unknown kinds dropped, IDs assigned, "mrkdwn" stored as "markdown").

export interface BlockText {
  type: 'plain_text' | 'markdown';
  text: string;
}

export interface ConfirmDialog {
  title: BlockText;
  text: BlockText;
  confirm: BlockText;
  deny: BlockText;
}

export interface ButtonElement {
  type: 'button';
  text: BlockText;
  action_id: string;
  value?: string;
  // link: a url button drawn as plain link text.
  style?: 'primary' | 'danger' | 'link';
  url?: string;
  confirm?: ConfirmDialog;
  // Who may see and click it; absent means everyone who sees the message.
  allowed_users?: string[];
  ex_action?: 'ack' | 'vote';
}

// A context row's text: on the wire its text is a plain string.
export interface TextElement {
  type: 'plain_text' | 'markdown';
  text: string;
}

// A small picture: a section's accessory or a context row's. The server
// proxies it; the size is set by where it sits.
export interface ImageElement {
  type: 'image';
  image_url: string;
  alt_text: string;
}

// The elements that pick a value. In a message (actions row or accessory)
// and in a form, using one goes to the app; the server checks every value
// against the stored element.
export type PickerElement =
  | { type: 'static_select'; action_id: string; placeholder?: BlockText; options: SelectOption[]; initial_option?: SelectOption; confirm?: ConfirmDialog }
  | {
      type: 'multi_static_select';
      action_id: string;
      placeholder?: BlockText;
      options: SelectOption[];
      initial_options?: SelectOption[];
      max_selected_items?: number;
      confirm?: ConfirmDialog;
    }
  | { type: 'overflow'; action_id: string; options: SelectOption[]; confirm?: ConfirmDialog }
  | { type: 'datepicker'; action_id: string; placeholder?: BlockText; initial_date?: string; confirm?: ConfirmDialog }
  | { type: 'timepicker'; action_id: string; placeholder?: BlockText; initial_time?: string; confirm?: ConfirmDialog }
  | { type: 'checkboxes'; action_id: string; options: SelectOption[]; initial_options?: SelectOption[]; confirm?: ConfirmDialog }
  | { type: 'radio_buttons'; action_id: string; options: SelectOption[]; initial_option?: SelectOption; confirm?: ConfirmDialog }
  | { type: 'users_select'; action_id: string; placeholder?: BlockText; initial_user?: string; confirm?: ConfirmDialog };

export type RowElement = ButtonElement | PickerElement;

export type Block =
  | { type: 'header'; block_id: string; text: BlockText }
  | { type: 'section'; block_id: string; text?: BlockText; fields?: BlockText[]; accessory?: RowElement | ImageElement }
  | { type: 'actions'; block_id: string; elements: RowElement[] }
  | { type: 'context'; block_id: string; elements: (TextElement | ImageElement)[] }
  // A divider may carry a short label, centred between its lines.
  | { type: 'divider'; block_id: string; text?: BlockText }
  | { type: 'image'; block_id: string; image_url: string; alt_text: string; text?: BlockText; image_width?: number; image_height?: number }
  | { type: 'rich_text'; block_id: string; content: RichNode[] }
  | { type: 'callout'; block_id: string; icon?: string; color: RichColor; content: RichNode[] }
  // A toggle's children are text-only kinds (rich_text, table, divider,
  // section, context); the server refuses anything else.
  | { type: 'toggle'; block_id: string; summary: RichSpan[]; blocks: Block[]; open?: boolean }
  | { type: 'table'; block_id: string; columns: TableColumn[]; rows: TableCell[][] }
  // 2 or 3 columns side by side; each holds text-only kinds, headers,
  // callouts and charts (the server refuses anything else).
  | { type: 'columns'; block_id: string; blocks: Block[] }
  | { type: 'column'; block_id: string; width?: number; blocks?: Block[] }
  | { type: 'chart'; block_id: string; kind: 'bar' | 'line' | 'donut'; text?: BlockText; labels: string[]; series: ChartSeries[]; unit?: string }
  // Status blocks: every icon, colour and status is from a closed set the
  // server checked; texts are capped there.
  | { type: 'facts'; block_id: string; variant: 'inline' | 'chips'; items: FactItem[] }
  | { type: 'progress'; block_id: string; items: ProgressPart[]; total?: number; text?: BlockText }
  | { type: 'stats'; block_id: string; items: StatTile[] }
  | { type: 'details'; block_id: string; variant?: 'rows' | 'grid'; items: DetailRow[]; collapse_after?: number }
  | { type: 'checklist'; block_id: string; items: CheckItem[]; collapse_after?: number }
  | { type: 'steps'; block_id: string; items: StepItem[] }
  | { type: 'timeline'; block_id: string; variant?: 'events' | 'schedule'; items: TimelineEvent[]; collapse_after?: number }
  | { type: 'people'; block_id: string; variant: 'list' | 'stack'; items: PersonItem[]; text?: BlockText }
  | { type: 'links'; block_id: string; items: LinkItem[] }
  // An event: start (and end) are Unix seconds; items are facts (where, who).
  | { type: 'event'; block_id: string; text: BlockText; start: number; end?: number; items?: FactItem[] }
  // Team blocks. A record's icon is an emoji name (like a callout's); its
  // rows are details rows. Amounts are strings the app formatted.
  | {
      type: 'record';
      block_id: string;
      text: BlockText;
      subtitle?: string;
      icon?: string;
      color: RichColor;
      badge?: BlockBadge;
      // Dated: the tile shows the day and the subtitle the time range.
      start?: number;
      end?: number;
      variant?: 'rows' | 'grid';
      items?: DetailRow[];
    }
  // General rows: each leads with an icon tile, a picture or a status mark.
  | { type: 'list'; block_id: string; variant?: 'divided' | 'plain'; items: ListRow[]; footer?: LineTotal[]; collapse_after?: number }
  // 2 to 5 panes, one shown at a time; each holds what a column may hold.
  | { type: 'tabs'; block_id: string; tabs: BlockTab[] }
  | { type: 'changes'; block_id: string; items: ChangeRow[] }
  | { type: 'quote'; block_id: string; content: RichNode[]; rating?: number; author?: PersonItem }
  | { type: 'review'; block_id: string; content: RichNode[]; rating?: number; author?: PersonItem }
  | { type: 'line_items'; block_id: string; items: LineItem[]; totals?: LineTotal[] }
  | { type: 'bars'; block_id: string; items: BarItem[]; unit?: string; text?: BlockText }
  | { type: 'agenda'; block_id: string; items: AgendaSlot[] };

export interface LineItem {
  text?: string;
  spans?: RichSpan[];
  label?: string;
  value?: string;
}

export interface LineTotal {
  label: string;
  value: string;
}

export interface BarItem {
  text: string;
  count?: number;
  value?: string;
  color: RichColor;
}

export interface AgendaSlot {
  timestamp: number;
  end?: number;
  spans: RichSpan[];
  label?: string;
  color: RichColor;
}

// The icons a block may name: built from the tygo mirror of
// internal/model/icons, the one list, so a renamed or added Go icon fails
// `tsc -b` wherever the client draws icons (StatusBlocks.tsx).
export type BlockIconName = (typeof blockIcons)[keyof typeof blockIcons];

export interface BlockBadge {
  text: string;
  color: RichColor;
}

export interface FactItem {
  icon?: BlockIconName;
  spans: RichSpan[];
  color?: RichColor;
}

export interface ProgressPart {
  count?: number;
  label?: string;
  color: RichColor;
}

export interface StatTile {
  label?: string;
  value?: string;
  suffix?: string;
  color?: RichColor;
  icon?: BlockIconName;
  icons?: BlockIconName[];
  badge?: BlockBadge;
  // A trend line (2 to 30 values) and a goal bar (0 to 1).
  spark?: number[];
  progress?: number;
}

export interface DetailRow {
  copy?: boolean;
  label?: string;
  icon?: BlockIconName;
  spans?: RichSpan[];
}

export type CheckStatus = 'pass' | 'fail' | 'warn' | 'skip' | 'pending' | 'running';

export interface StepItem {
  status: CheckStatus;
  label: string;
  meta?: string;
}

export interface TimelineEvent {
  timestamp: number;
  end?: number;
  color: RichColor;
  spans: RichSpan[];
  label?: string;
  detail?: string;
}

export interface BlockTab {
  label: string;
  blocks: Block[];
}

// Only from: removed. Only to: added. Both: changed.
export interface ChangeRow {
  label: string;
  from?: string;
  to?: string;
}

export interface ListRow {
  copy?: boolean;
  icon?: BlockIconName;
  color?: RichColor;
  user?: string;
  name?: string;
  status?: CheckStatus;
  // A row with a url is a link, titled with plain text; otherwise spans.
  url?: string;
  text?: string;
  spans?: RichSpan[];
  label?: string;
  value?: string;
}

// user is the ex user ID the server resolved; absent when nobody matched,
// and then name is what the app sent.
export interface PersonItem {
  user?: string;
  name?: string;
  label?: string;
}

export interface LinkItem {
  url: string;
  text: string;
  label?: string;
  icon?: BlockIconName;
}

export interface CheckItem {
  status: CheckStatus;
  spans: RichSpan[];
  meta?: string;
  detail?: string;
}

export interface ChartSeries {
  name?: string;
  values: number[];
}

export interface TableColumn {
  header?: string;
  align: 'left' | 'center' | 'right';
}

export interface TableCell {
  spans?: RichSpan[];
}

// ---- Rich text (an app's rich_text block): paragraph-level parts holding
// inline pieces. The server has checked every piece; colours are palette
// names (theme tokens), never CSS.

export type RichColor = 'gray' | 'brown' | 'orange' | 'yellow' | 'green' | 'blue' | 'purple' | 'red';

export type RichSpan =
  | {
      type: 'text';
      text: string;
      bold?: boolean;
      italic?: boolean;
      strike?: boolean;
      underline?: boolean;
      code?: boolean;
      color?: RichColor;
      highlight?: RichColor;
      link?: string;
    }
  | { type: 'user'; user: string; name: string }
  | { type: 'channel'; channel: string; name: string }
  | { type: 'emoji'; name: string }
  | { type: 'date'; timestamp: number; format: string; fallback?: string }
  | { type: 'pill'; text: string; color: RichColor };

export interface RichItem {
  spans?: RichSpan[];
  items?: RichItem[];
}

export type RichNode =
  | { type: 'paragraph' | 'quote'; spans: RichSpan[] }
  | { type: 'heading'; level: 1 | 2 | 3; spans: RichSpan[] }
  | { type: 'list'; style: 'bullet' | 'ordered'; items: RichItem[] }
  | { type: 'code'; text: string; language?: string };

// ---- Forms (an app's view: a dialog the app opens for the person who
// clicked). Its blocks are message blocks plus input fields.

export interface SelectOption {
  text: BlockText;
  value: string;
  // A second line (checkboxes, radio buttons).
  description?: BlockText;
  // An overflow option that opens a link instead.
  url?: string;
}

export type InputElement =
  | {
      type: 'plain_text_input';
      action_id: string;
      placeholder?: BlockText;
      multiline?: boolean;
      initial_value?: string;
      min_length?: number;
      max_length?: number;
    }
  | {
      type: 'number_input';
      action_id: string;
      placeholder?: BlockText;
      initial_value?: string;
      is_decimal_allowed?: boolean;
      min_value?: string;
      max_value?: string;
    }
  | { type: 'email_text_input' | 'url_text_input'; action_id: string; placeholder?: BlockText; initial_value?: string }
  | { type: 'multi_users_select'; action_id: string; placeholder?: BlockText; initial_users?: string[]; max_selected_items?: number }
  | Exclude<PickerElement, { type: 'overflow' }>;

export interface InputBlock {
  type: 'input';
  block_id: string;
  label: BlockText;
  hint?: BlockText;
  optional?: boolean;
  // Changes go to the app as they happen, so it can reshape the form.
  dispatch_action?: boolean;
  element: InputElement;
}

export type ViewBlock = Block | InputBlock;

export interface AppView {
  id: string;
  type: 'modal';
  callback_id?: string;
  title: BlockText;
  submit?: BlockText;
  close?: BlockText;
  blocks: ViewBlock[];
  private_metadata?: string;
  external_id?: string;
  notify_on_close?: boolean;
  // A pushed form's place in its stack: the form under it, and the first.
  previous_view_id?: string;
  root_view_id?: string;
  hash: string;
}

// view.opened / view.updated: a form for this person, from an app. Only the
// tab whose click it answers (clickID) shows it.
export interface AppViewEvent {
  view: AppView;
  app: { name: string; avatarURL?: string; iconEmoji?: string };
  clickID?: string;
}

// What a submission came to (POST /api/v1/views/{id}/submit).
export interface ViewSubmitResult {
  action: 'close' | 'errors' | 'update' | 'push' | 'keep';
  errors?: Record<string, string>;
  view?: AppView;
  // A close that closes the whole stack.
  cleared?: boolean;
  notice?: string;
  failed?: boolean;
}

export interface ActionTally {
  blockID: string;
  actionID: string;
  userIDs: string[];
  at: string;
}

// HastNode mirrors the server-side hast tree shape. Three node
// variants share one type — root, element, text. Custom domain
// elements use sentinel `tagName: 'ex-mention-user' | 'ex-hashtag'
// | 'ex-ohmagif' | …` that the renderer's components map maps onto
// the corresponding React component.
export interface HastNode {
  type: 'root' | 'element' | 'text';
  tagName?: string;
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  properties?: Record<string, any>;
  children?: HastNode[];
  value?: string;
}

export interface MessageAttachment {
  fallback?: string;
  color?: string;
  pretext?: string;
  text?: string;
  author_name?: string;
  author_link?: string;
  author_icon?: string;
  title?: string;
  title_link?: string;
  fields?: MessageAttachmentField[];
  image_url?: string;
  image_width?: number;
  image_height?: number;
  thumb_url?: string;
  footer?: string;
  footer_icon?: string;
  // Rich webhooks: an emoji name shown before the title, Notion-style.
  icon?: string;
  // Blocks inside the card sit on its tint.
  blocks?: Block[];
  // Rich webhooks: a summary and a badge at the title's right, a title strip
  // tinted in the card's colour, and an outcome column on the card's left.
  title_meta?: string;
  badge?: BlockBadge;
  header_style?: 'band';
  verdict?: { label?: string; value?: string };
  // Set by the server on a rich webhook's cards, which are drawn tinted; a
  // classic webhook's cards keep their side bar.
  rich?: boolean;
}

export interface MessageAttachmentField {
  title?: string;
  value?: string;
  short?: boolean;
}

export interface MessageDraft {
  id: string;
  userID: string;
  parentID: string;
  parentType: 'channel' | 'conversation';
  parentMessageID?: string;
  body: string;
  attachmentIDs?: string[];
  createdAt: string;
  updatedAt: string;
  // Server-assigned generation token: every accepted write mints a new one,
  // and a save/clear must present the generation it acted on (basisGen) or
  // the server rejects it with 409 + the current state. The client never
  // decides ordering — it only reports events and reconciles.
  gen: string;
}

export interface Attachment {
  id: string;
  sha256: string;
  size: number;
  contentType: string;
  filename: string;
  url?: string; // resolved presigned GET URL — inline (used by <img>/preview)
  downloadURL?: string; // presigned GET URL with forced Content-Disposition: attachment
  thumbnailURL?: string; // 2x WebP preview for single-image message rendering
  squareThumbnailURL?: string; // 2x WebP square preview for compact rows/sidebars
  // Intrinsic pixel dimensions for image attachments. Reported by
  // the browser at upload time and persisted server-side; may be
  // absent on legacy attachments uploaded before this field
  // existed (those backfill on next read). Renderers pass them as
  // width/height attributes on <img> so the layout box is reserved
  // before image decode.
  width?: number;
  height?: number;
  createdBy: string;
  createdAt: string;
}

export interface Conversation {
  id: string;
  type: 'dm' | 'group';
  name?: string;
  participantIDs: string[];
  createdBy?: string;
  activated?: boolean;
  createdAt: string;
  updatedAt?: string;
  // The group became this private channel (same ID and history).
  convertedToChannelID?: string;
}

export interface ChannelMembership {
  channelID: string;
  userID: string;
  // model.ChannelRole, numeric on the wire: 1 member, 2 admin, 3 owner (the
  // lib/roles helpers read it).
  role: number;
  displayName: string;
  joinedAt: string;
}

// One model an admin offers for an engine (Admin › Agents › Models).
export interface AgentModelOption {
  harness: string;
  id: string;
  // What the dropdown shows; the id when blank.
  label?: string;
}

export interface WorkspaceSettings {
  maxUploadBytes: number;
  allowedExtensions: string[];
  // The workspace's ohmagif key, for the GIF picker and the GIFs in
  // messages: the browser asks ohmagif.com directly. Absent, there are no
  // GIFs.
  ohmagifAPIKey?: string;
  // The Runners tab in the AI hub (set up, start and disconnect ex-runner
  // from the app). Off until an admin turns it on.
  runnersInApp?: boolean;
  // Hosts whose links are shared SharePoint files ("*.example.com" matches
  // every subdomain); absent when SharePoint sharing is off.
  sharePointHosts?: string[];
  // Connect to Claude on the Agents page: ex sets up a runner for the
  // person on the shared agent workbench. Off unless the server has one.
  workbenchEnabled?: boolean;
  // The models agents may run on, per engine (Claude Code and Bedrock); the
  // agent forms pick from these. Changed on Admin › Agents.
  agentModels?: AgentModelOption[];
}

export interface IncomingWebhook {
  id: string;
  title: string;
  description?: string;
  channelID: string;
  channelName?: string;
  channelSlug?: string;
  lockToChannel: boolean;
  username?: string;
  profileImageURL?: string;
  createdBy: string;
  createdAt: string;
  updatedAt: string;
  url?: string;
  // 'rich': an app's webhook (blocks, buttons, forms, a bot token). Absent:
  // a classic webhook, which posts text and cards as webhooks always have.
  // Chosen at creation; never changes.
  kind?: string;
  // Interactivity (rich webhooks only): where the app receives clicks, and what has been issued
  // (the values are shown once, when issued, and never again).
  interactivityURL?: string;
  emailSharing?: boolean;
  adminPaused?: boolean;
  hasBotToken?: boolean;
  hasSigningSecret?: boolean;
  // Saved layouts (rich webhooks): the app posts {"template": key, "data"}.
  templates?: MessageTemplate[];
}

export interface MessageTemplate {
  key: string;
  payload: Record<string, unknown>;
  updatedAt: string;
}

export interface InteractionEntry {
  at: string;
  kind: 'click' | 'response_url' | 'test' | 'view_submission' | 'view_closed' | 'api';
  userID?: string;
  actionID?: string;
  result: 'ok' | 'failed' | 'timeout';
  status?: number;
  latencyMs: number;
  error?: string;
}

export interface InteractionStatus {
  webhook: IncomingWebhook;
  pausedForSeconds?: number;
  interactions: InteractionEntry[];
}

export interface InteractionTestResult {
  ok: boolean;
  status?: number;
  latencyMs: number;
  error?: string;
  reply?: string;
}

export interface UserChannel {
  // The member and when they joined: on the wire, unused by the client.
  userID?: string;
  joinedAt?: string;
  channelID: string;
  channelName: string;
  channelType: 'public' | 'private';
  role: number;
  lastReadMsgID?: string;
  // Server-computed unread state (channel.MessageSeq - membership.LastReadSeq).
  // The authoritative source for the sidebar badge on cold load / after
  // reconnect; live message.new events layer a session delta on top.
  unread?: boolean;
  unreadCount?: number;
  // Unread messages that actually ALERTED this user per their notification
  // rules (mentions/keywords/"all messages"; mute suppresses, mention
  // overrides mute). Drives the NUMERIC sidebar badge; plain unread shows
  // only the availability dot. Server-maintained; notification.new events
  // carry the authoritative new value.
  unreadNotifyCount?: number;
  // Read-only: the channel is archived. Listed in the sidebar's Archived
  // section, history readable, nobody can post.
  archived?: boolean;
  // When the channel's last top-level message was posted (absent until one
  // is): the sidebar's "Recent activity" sort.
  lastMessageAt?: string;
  // The channel's emoji, drawn in place of its globe or lock.
  icon?: string;
  muted?: boolean;
  favorite?: boolean;
  categoryID?: string;
  sidebarPosition?: number;
  // Per-channel notification overrides; undefined = inherit account default.
  desktopLevel?: NotificationLevel;
  mobileLevel?: MobileNotificationLevel;
  threadReplies?: boolean;
  ignoreGroupMentions?: boolean;
  followAllThreads?: boolean;
}

export interface SidebarCategory {
  // The category's owner: on the wire, unused by the client.
  userID?: string;
  id: string;
  name: string;
  position: number;
  createdAt?: string;
}

export interface UserConversation {
  // The member, whether the conversation has a first message yet, and when
  // they joined: on the wire, unused by the client.
  userID?: string;
  activated?: boolean;
  joinedAt?: string;
  conversationID: string;
  type: 'dm' | 'group';
  displayName: string;
  participantIDs?: string[];
  avatarURL?: string;
  userStatus?: UserStatus;
  profileResolved?: boolean;
  lastReadMsgID?: string;
  unread?: boolean;
  // Server-computed exact unread count (Conversation.MessageSeq -
  // UserConversation.LastReadSeq) — same seq model as channels. The sidebar
  // layers the live session delta on top.
  unreadCount?: number;
  // Alerted-unread badge, mirroring UserChannel.unreadNotifyCount (DM
  // messages always alert unless muted).
  unreadNotifyCount?: number;
  // The other side of this DM is a bot or a webhook: such a chat can be
  // muted (a chat with a person can't). `muted` is the user's own choice.
  bot?: boolean;
  muted?: boolean;
  favorite?: boolean;
  categoryID?: string;
  sidebarPosition?: number;
  updatedAt?: string;
}

export interface PaginatedResponse<T> {
  items: T[];
  hasMore: boolean;
  nextCursor?: string;
}

export interface CustomEmoji {
  name: string;
  imageURL: string;
  createdBy: string;
  createdAt: string;
  // Pinned into the picker's "Getting Work Done" shelf (set at upload).
  gettingWorkDone?: boolean;
}

export interface UserState {
  threadNotifications: string[];
  hiddenConversations: string[];
  // Skills this user removed from their agents' discovery index — explicit
  // /skill picks still work.
  hiddenSkills: string[];
  // How each sidebar section is sorted (by section key), on every device; a
  // section not listed keeps its default. Absent from older servers.
  sidebarSorts?: Record<string, 'recent' | 'az'>;
}

// How far the user has read one thread, asked when it opens. markedUnreadAt:
// they marked a reply unread (seenAt was rewound to just before it), so a
// newer seen time this device kept from before the mark yields to it.
export interface ThreadReadState {
  seenAt?: string;
  markedUnreadAt?: string;
}

// Outcome of "Mark as unread": a top-level message rewinds the chat so
// unreadCount messages are unread again; a thread reply rewinds the thread's
// seen time to seenAt instead.
export interface MarkUnreadResult {
  parentID: string;
  parentType: 'channel' | 'conversation';
  messageID: string;
  unreadCount: number;
  threadRootID?: string;
  seenAt?: string;
}

export type ActivityType =
  | 'reaction'
  | 'reminder'
  | 'mention'
  | 'thread_reply'
  | 'dm'
  | 'channel_added'
  | 'channel_message';

export type MentionKind = 'user' | 'all' | 'here' | 'keyword' | 'usergroup';

export interface ActivityItem {
  id: string;
  type: ActivityType;
  createdAt: string;
  messageID: string;
  parentID: string;
  parentType: 'channel' | 'conversation';
  // Thread root when the source message is a thread reply — the deep link
  // must open the thread, since replies never render in the main list.
  parentMessageID?: string;
  channelSlug?: string;
  messagePreview?: string;
  // Who acted: the reactor, the message author, or who added you to a channel.
  actorID?: string;
  // Shown instead of resolving actorID (incoming-webhook messages).
  actorName?: string;
  // The actor is an incoming webhook: render actorName as a bot.
  webhook?: boolean;
  // reaction-only
  emoji?: string;
  // channel_added: the channel's name when the item was recorded.
  parentName?: string;
  // mention-only
  mentionKind?: MentionKind;
  // usergroup mentions: the group that named the user.
  userGroupID?: string;
  userGroupHandle?: string;
  read?: boolean;
}

export interface ActivityFeed {
  items: ActivityItem[];
  unread: number;
  // Unread items per type, for the Activity tab dots.
  unreadByType: Partial<Record<ActivityType, number>>;
}

// activity.read: what changed in the stream — one group per event.
export interface ActivityChangedEvent {
  all?: boolean;
  ids?: string[];
  read?: boolean;
  removed?: string[];
  updated?: string[];
  parentID?: string;
  threadRootID?: string;
}

export interface Reminder {
  id: string;
  userID: string;
  messageID: string;
  parentID: string;
  parentType: 'channel' | 'conversation';
  // Thread root when the reminded message is a thread reply.
  parentMessageID?: string;
  channelSlug?: string;
  messagePreview?: string;
  // People tagged besides the owner when it comes due (the reminder bot's
  // reply); none means a personal reminder, the bot's DM to its owner.
  userIDs?: string[];
  // Everyone in the chat instead (userIDs is then empty), but the few the
  // owner left out.
  everyone?: boolean;
  excludedUserIDs?: string[];
  // The owner's context, shown with the reminder when it comes due.
  note?: string;
  remindAt: string;
  createdAt: string;
}

// ScheduledMessage is a message composed now to be posted at sendAt — into a
// channel, a conversation, or a thread (parentMessageID). "failed" keeps one
// that couldn't be delivered, with the reason, so its text isn't lost.
export interface ScheduledMessage {
  id: string;
  userID: string;
  parentID: string;
  parentType: 'channel' | 'conversation';
  parentMessageID?: string;
  body: string;
  attachmentIDs?: string[];
  sendAt: string;
  state: 'pending' | 'failed';
  failReason?: string;
  createdAt: string;
  updatedAt: string;
}

// ---- Wire-shape drift checks (compile-time only) --------------------------
// The interfaces above are the frontend's hand-written views of the backend
// wire types; src/types/generated.ts is the tygo-generated ground truth from
// internal/model (regenerated by `make types`, drift-gated in `make check`).
// Each entry below asserts a hand-written shape is assignable to its wire
// shape, so a renamed json tag, a new required field, or a changed type in Go
// fails `tsc -b` here — while the richer narrowings (string-literal unions,
// docs) stay hand-written.
import type * as blockIcons from './generated-icons';
import type * as wire from './generated';

type AssertAssignable<T extends U, U> = T;

// Required<> is deliberate: it promotes hand-optional fields before the
// comparison, so a wire-guaranteed field may stay optional here (extra
// guards are harmless and test fixtures need not carry it) while a MISSING
// field, a renamed json tag, or a changed type still fails the build.
// HastNode itself has no entry: its Go side has a custom MarshalJSON that
// tygo cannot model, so the hand-written HastNode IS the wire truth and
// generated.ts imports it.
export type WireDriftChecks = [
  AssertAssignable<Required<User>, wire.User>,
  AssertAssignable<Required<Channel>, wire.Channel>,
  AssertAssignable<Required<Conversation>, wire.Conversation>,
  AssertAssignable<Required<Message>, wire.Message>,
  AssertAssignable<Required<MessageAttachment>, wire.MessageAttachment>,
  AssertAssignable<Required<MessageDraft>, wire.MessageDraft>,
  AssertAssignable<Required<MarkUnreadResult>, wire.MarkUnreadResult>,
  AssertAssignable<Required<UserState>, wire.UserState>,
  AssertAssignable<Required<ThreadReadState>, wire.ThreadReadState>,
  AssertAssignable<Required<ScheduledMessage>, wire.ScheduledMessage>,
  AssertAssignable<Required<ActivityItem>, wire.ActivityFeedItem>,
  AssertAssignable<Required<ActivityChangedEvent>, wire.ActivityChangedEvent>,
  AssertAssignable<Required<UserManager>, wire.UserManager>,
  AssertAssignable<Required<NotificationSettings>, wire.NotificationSettings>,
  AssertAssignable<Required<ChannelNotificationOverride>, wire.ChannelNotificationOverride>,
  AssertAssignable<Required<UserStatus>, wire.UserStatus>,
  AssertAssignable<Required<MessageAttachmentField>, wire.MessageAttachmentField>,
  AssertAssignable<Required<Attachment>, wire.Attachment>,
  AssertAssignable<Required<ChannelMembership>, wire.ChannelMembership>,
  AssertAssignable<Required<WorkspaceSettings>, wire.WorkspaceSettings>,
  AssertAssignable<Required<AgentModelOption>, wire.AgentModelOption>,
  AssertAssignable<Required<IncomingWebhook>, wire.IncomingWebhook>,
  AssertAssignable<Required<UserChannel>, wire.UserChannel>,
  AssertAssignable<Required<SidebarCategory>, wire.UserChannelCategory>,
  AssertAssignable<Required<UserConversation>, wire.UserConversation>,
  AssertAssignable<Required<CustomEmoji>, wire.CustomEmoji>,
  // The items are ActivityItem, checked above (Required<> is one level deep).
  AssertAssignable<Required<Omit<ActivityFeed, 'items'>>, Omit<wire.ActivityFeed, 'items'>>,
  AssertAssignable<Required<Reminder>, wire.Reminder>,
];
