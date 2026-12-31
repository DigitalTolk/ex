package model

import "time"

type Message struct {
	ID         string `json:"id" dynamodbav:"id"`
	ParentID   string `json:"parentID" dynamodbav:"parentID"` // channel or conversation ID
	ParentType string `json:"parentType,omitempty" dynamodbav:"-"`
	AuthorID   string `json:"authorID" dynamodbav:"authorID"`
	Body       string `json:"body" dynamodbav:"body"`
	System     bool   `json:"system,omitempty" dynamodbav:"system,omitempty"`
	// NoIndex keeps the message out of the search index (live indexing AND
	// admin reindex) — for machine-posted ephemera like /mstmeetings join
	// links, where a stale meeting URL surfacing in search is noise. Internal
	// only, never serialized to clients.
	NoIndex bool `json:"-" dynamodbav:"noIndex,omitempty"`
	// NotifyExcept are members this message's notifications skip: a
	// reminder for everyone but them. Internal only, never serialized to
	// clients; stored, so the fan-out's safety net skips them too.
	NotifyExcept    []string   `json:"-" dynamodbav:"notifyExcept,omitempty"`
	ParentMessageID string     `json:"parentMessageID,omitempty" dynamodbav:"parentMessageID,omitempty"` // root message of the thread
	ReplyCount      int        `json:"replyCount,omitempty" dynamodbav:"replyCount,omitempty"`           // count of replies (only set on root messages)
	LastReplyAt     *time.Time `json:"lastReplyAt,omitempty" dynamodbav:"lastReplyAt,omitempty"`         // timestamp of the latest reply (only set on root messages)
	// RecentReplyAuthorIDs holds up to 3 most-recent distinct author IDs
	// for the thread, newest first. Used by the client to render an
	// avatar stack on the thread-action bar without re-fetching the full
	// thread. Only set on root messages.
	RecentReplyAuthorIDs []string            `json:"recentReplyAuthorIDs,omitempty" dynamodbav:"recentReplyAuthorIDs,omitempty"`
	Reactions            map[string][]string `json:"reactions,omitempty" dynamodbav:"reactions,omitempty"`         // emoji -> userIDs that reacted
	AttachmentIDs        []string            `json:"attachmentIDs,omitempty" dynamodbav:"attachmentIDs,omitempty"` // ordered list of attachments referenced by this message
	// ThumbSize is the intrinsic size of the picture a message with one
	// attachment shows as a large thumbnail (an image, or a video's poster),
	// stamped from the attachment when the message is read, never stored.
	// The client reserves that box while the attachment itself loads, so
	// the thumbnail doesn't shift the list when it arrives.
	ThumbSize *ThumbSize `json:"thumbSize,omitempty" dynamodbav:"-"`
	// VoiceNote marks a message whose one attachment is a voice note, stamped
	// like ThumbSize: its alert says so, having no text to show.
	VoiceNote bool       `json:"-" dynamodbav:"-"`
	Pinned    bool       `json:"pinned,omitempty" dynamodbav:"pinned,omitempty"` // pinned to the parent (channel/conversation)
	PinnedAt  *time.Time `json:"pinnedAt,omitempty" dynamodbav:"pinnedAt,omitempty"`
	PinnedBy  string     `json:"pinnedBy,omitempty" dynamodbav:"pinnedBy,omitempty"`
	CreatedAt time.Time  `json:"createdAt" dynamodbav:"createdAt"`
	EditedAt  *time.Time `json:"editedAt,omitempty" dynamodbav:"editedAt,omitempty"`
	// Deleted is set on soft-delete: the row stays in the list so the
	// thread structure (replies referencing this ID) is preserved, but
	// Body / AttachmentIDs / Reactions are cleared and the client
	// renders a "(Message deleted)" placeholder.
	Deleted bool `json:"deleted,omitempty" dynamodbav:"deleted,omitempty"`
	// DeletedAt and DeletedBy record the soft delete; DeletedContent keeps
	// what the message said. None of it is ever served (json:"-"): to
	// everyone but someone reading the table, a deleted message is gone.
	DeletedAt      *time.Time      `json:"-" dynamodbav:"deletedAt,omitempty"`
	DeletedBy      string          `json:"-" dynamodbav:"deletedBy,omitempty"`
	DeletedContent *DeletedContent `json:"-" dynamodbav:"deletedContent,omitempty"`
	// NoUnfurl suppresses the link-preview card the client would
	// otherwise render below the body. Set when the author dismisses
	// the unfurl — the suppression is global (every viewer sees it
	// off), which is what authors expect when the preview is wrong.
	NoUnfurl bool `json:"noUnfurl,omitempty" dynamodbav:"noUnfurl,omitempty"`
	// Rendered is the server-rendered hast tree for Body — populated
	// at read time, never persisted (the `dynamodbav:"-"` tag keeps
	// it out of DDB). Frontend consumers prefer this over re-parsing
	// the markdown source per render. nil means "not yet rendered"
	// (legacy messages, intermediate API paths) — clients fall back
	// to client-side parsing.
	Rendered *HastNode `json:"rendered,omitempty" dynamodbav:"-"`
	// Incoming webhook messages can override the displayed author and carry
	// Mattermost-compatible message attachments. AuthorID remains a stable
	// bot identifier for notifications/search, while these fields drive rendering.
	WebhookUsername    string              `json:"webhookUsername,omitempty" dynamodbav:"webhookUsername,omitempty"`
	WebhookAvatarURL   string              `json:"webhookAvatarURL,omitempty" dynamodbav:"webhookAvatarURL,omitempty"`
	WebhookIconEmoji   string              `json:"webhookIconEmoji,omitempty" dynamodbav:"webhookIconEmoji,omitempty"` // emoji name (no colons) from icon_emoji; rendered as the avatar
	MessageAttachments []MessageAttachment `json:"messageAttachments,omitempty" dynamodbav:"messageAttachments,omitempty"`
	// WebhookID is the incoming webhook that posted the message. Channel
	// webhooks all author as the shared "webhook" sentinel, so this is what
	// lets a webhook continue only ITS OWN threads. Internal only.
	WebhookID string `json:"-" dynamodbav:"webhookID,omitempty"`
	// WebhookOwnerID is the person who set up the webhook that posted the
	// message: the integration card names them. The author can't, being the
	// "webhook" sentinel (or the webhook's bot, in a DM). Empty on posts from
	// before it was recorded.
	WebhookOwnerID string `json:"webhookOwnerID,omitempty" dynamodbav:"webhookOwnerID,omitempty"`
	// AgentInvokerID attributes an agent-authored message to the human whose
	// invocation produced it. Agents are shared ("gg" belongs to no one), so
	// a reader — human or another agent's context bundle — needs this to say
	// "bob's gg said X" rather than an ambiguous "gg said X". Set only on the
	// SendAsAgent path.
	AgentInvokerID string `json:"agentInvokerID,omitempty" dynamodbav:"agentInvokerID,omitempty"`
	// AgentRunID links an agent-authored message to the run that produced it,
	// so the UI can offer "Show activity" (the run drawer: timeline,
	// artifacts, spend) straight from the message.
	AgentRunID string `json:"agentRunID,omitempty" dynamodbav:"agentRunID,omitempty"`
	// AgentSkills names the skills this run actually USED when it posted —
	// explicit /skill picks plus invoke_skill calls, never the template's
	// standing skills. Rendered as badges next to the "for <invoker>" tag, so
	// skill usage is visible to everyone in the thread (run logs are
	// invoker-only, this is the public trace).
	AgentSkills []string `json:"agentSkills,omitempty" dynamodbav:"agentSkills,omitempty"`
	// AgentWatchers maps an agent user id to the person whose WATCHER brought
	// that agent to this message (a channel subscription, not a mention). The
	// agent's run-state reactions look the same either way, so the reaction
	// tooltip reads this to say "gg (watcher set up by Alice)" — otherwise
	// people see an untagged agent react and nobody can tell who asked.
	AgentWatchers map[string]string `json:"agentWatchers,omitempty" dynamodbav:"agentWatchers,omitempty"`
	// Meeting is the video meeting a /mstmeetings message started: clients
	// draw a card with its join button. Body stays the text fallback for
	// notifications and clients that can't draw it. Set by the command only.
	Meeting *Meeting `json:"meeting,omitempty" dynamodbav:"meeting,omitempty"`
	// ClientNonce echoes the sender's client-generated tag (X-Client-Nonce) on
	// the send response and the message.new broadcast, so the sender's client
	// can swap its optimistic "sending" row for the real message whichever
	// arrives first. Never persisted.
	ClientNonce string `json:"clientNonce,omitempty" dynamodbav:"-"`
	// Blocks lay out an app's message (Block Kit); Body stays its plain-text
	// fallback for notifications, search and clients that can't draw them.
	Blocks Blocks `json:"blocks,omitempty" dynamodbav:"blocks,omitempty"`
	// ActionTallies hold the state of the message's built-in actions: who
	// acknowledged, who voted.
	ActionTallies []ActionTally `json:"actionTallies,omitempty" dynamodbav:"actionTallies,omitempty"`
	// Version counts the changes made to an app's message (its blocks, its
	// tallies). A change is written only over the version it was made on, so
	// two at once can't undo each other.
	Version int `json:"version,omitempty" dynamodbav:"version,omitempty"`
	// AppButtons: the message was posted (or last replaced) by its app with
	// the app's bot token, so its app buttons send their clicks to the app.
	// A message posted with the webhook URL alone — which anyone holding a
	// leaked URL could do — never reaches the app.
	AppButtons bool `json:"appButtons,omitempty" dynamodbav:"appButtons,omitempty"`
}

// Tombstone soft-deletes a message in place: it flags Deleted, moves the
// body, attachments and webhook attachments into DeletedContent, and clears
// what readers see — those, the reactions and the pin state. The row itself
// is kept so replies can still resolve their thread root. This is the single
// source of truth for the soft-delete field contract — the service
// soft-delete path, the importer and the offline migrations all call it.
func (m *Message) Tombstone() {
	if !m.Deleted && (m.Body != "" || len(m.AttachmentIDs) > 0 || len(m.MessageAttachments) > 0 || len(m.Blocks) > 0) {
		m.DeletedContent = &DeletedContent{Body: m.Body, AttachmentIDs: m.AttachmentIDs, MessageAttachments: m.MessageAttachments, Blocks: m.Blocks}
	}
	m.Deleted = true
	m.Body = ""
	m.AttachmentIDs = nil
	m.MessageAttachments = nil
	m.Blocks = nil
	m.ActionTallies = nil
	m.Meeting = nil
	m.Reactions = nil
	m.AgentWatchers = nil
	m.Pinned = false
	m.PinnedAt = nil
	m.PinnedBy = ""
}

// Meeting is a video meeting started from a chat.
type Meeting struct {
	JoinURL string `json:"joinURL" dynamodbav:"joinURL"`
	Title   string `json:"title,omitempty" dynamodbav:"title,omitempty"`
	// StartAt is when a scheduled meeting starts; nil started with its message.
	StartAt *time.Time `json:"startAt,omitempty" dynamodbav:"startAt,omitempty"`
	// Invited is how many people were put on its guest list, besides the one
	// who started it.
	Invited int `json:"invited,omitempty" dynamodbav:"invited,omitempty"`
	// InvitedIDs are the people picked for it; empty when it is for the chat.
	InvitedIDs []string `json:"invitedIDs,omitempty" dynamodbav:"invitedIDs,omitempty"`
}

type MessageAttachment struct {
	Fallback   string                   `json:"fallback,omitempty" dynamodbav:"fallback,omitempty"`
	Color      string                   `json:"color,omitempty" dynamodbav:"color,omitempty"`
	Pretext    string                   `json:"pretext,omitempty" dynamodbav:"pretext,omitempty"`
	Text       string                   `json:"text,omitempty" dynamodbav:"text,omitempty"`
	AuthorName string                   `json:"author_name,omitempty" dynamodbav:"authorName,omitempty"`
	AuthorLink string                   `json:"author_link,omitempty" dynamodbav:"authorLink,omitempty"`
	AuthorIcon string                   `json:"author_icon,omitempty" dynamodbav:"authorIcon,omitempty"`
	Title      string                   `json:"title,omitempty" dynamodbav:"title,omitempty"`
	TitleLink  string                   `json:"title_link,omitempty" dynamodbav:"titleLink,omitempty"`
	Fields     []MessageAttachmentField `json:"fields,omitempty" dynamodbav:"fields,omitempty"`
	ImageURL   string                   `json:"image_url,omitempty" dynamodbav:"imageURL,omitempty"`
	// ImageWidth/ImageHeight are the intrinsic pixel dimensions of the
	// S3-cached image_url, captured server-side at send time so the
	// client can render <img width height> and avoid layout shift in the
	// virtualised message list. Not part of the inbound webhook payload.
	ImageWidth  int    `json:"image_width,omitempty" dynamodbav:"imageWidth,omitempty"`
	ImageHeight int    `json:"image_height,omitempty" dynamodbav:"imageHeight,omitempty"`
	ThumbURL    string `json:"thumb_url,omitempty" dynamodbav:"thumbURL,omitempty"`
	Footer      string `json:"footer,omitempty" dynamodbav:"footer,omitempty"`
	FooterIcon  string `json:"footer_icon,omitempty" dynamodbav:"footerIcon,omitempty"`
	// Icon (rich webhooks only) is an emoji name shown before the title,
	// Notion-style.
	Icon string `json:"icon,omitempty" dynamodbav:"icon,omitempty"`
	// Blocks inside a card sit on the card's tint.
	Blocks Blocks `json:"blocks,omitempty" dynamodbav:"blocks,omitempty"`
	// Rich marks a card posted by a rich webhook, drawn tinted. Set by the
	// server, never read from a payload: a classic card keeps the side bar
	// it always had.
	Rich bool `json:"rich,omitempty" dynamodbav:"rich,omitempty"`
}

type MessageAttachmentField struct {
	Title string `json:"title,omitempty" dynamodbav:"title,omitempty"`
	Value string `json:"value,omitempty" dynamodbav:"value,omitempty"`
	Short bool   `json:"short,omitempty" dynamodbav:"short,omitempty"`
}

// ThumbSize is a picture's intrinsic size in pixels.
type ThumbSize struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}
