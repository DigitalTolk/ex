package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/DigitalTolk/ex/internal/apperr"
	"github.com/DigitalTolk/ex/internal/events"
	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/pubsub"
	"github.com/DigitalTolk/ex/internal/store"
	classicshape "github.com/DigitalTolk/ex/internal/webhookcompat"
)

var (
	slackLinkPattern = regexp.MustCompile(`<([^<>|!]+)(?:\|([^<>]+))?>`)
	// mattermostUserPattern is a mention by name ("@alice") or by email
	// ("@alice@example.com"). An address is tried whole first, so one that
	// names nobody here stays as typed — never a mention of whoever shares
	// the name before its "@".
	mattermostUserPattern = regexp.MustCompile(`(^|[^\w@])@([A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}|[A-Za-z0-9._-]+)\b`)
	// classicMattermostUserPattern is the by-name-only mention a classic
	// webhook has always had: its senders' text keeps reading as it did.
	classicMattermostUserPattern = regexp.MustCompile(`(^|[^\w@])@([A-Za-z0-9._-]+)\b`)
	mattermostChannelToken       = regexp.MustCompile(`(^|[^\w~])~([A-Za-z0-9][A-Za-z0-9_-]*)\b`)
)

type IncomingWebhookStore interface {
	Create(ctx context.Context, wh *model.IncomingWebhook) error
	Get(ctx context.Context, id string) (*model.IncomingWebhook, error)
	List(ctx context.Context) ([]*model.IncomingWebhook, error)
	Update(ctx context.Context, wh *model.IncomingWebhook) error
	Delete(ctx context.Context, id string) error
}

type WebhookChannelResolver interface {
	GetByID(ctx context.Context, id string) (*model.Channel, error)
	GetBySlug(ctx context.Context, slug string) (*model.Channel, error)
}

type WebhookImageProxy interface {
	ProxyImageURL(ctx context.Context, rawURL string) string
	ProxyImageWithSize(ctx context.Context, rawURL string) (string, int, int)
}

type WebhookDMResolver interface {
	GetOrCreateDM(ctx context.Context, userA, userB string) (*model.Conversation, error)
}

// WebhookUserResolver resolves a DM target or an @mention to a user: by exact
// email, by ID, or through the user search index (display names, email
// local-parts). Implemented by UserService. There is deliberately no
// directory walk: paging every user on an unauthenticated ingress, once per
// unknown name, cost O(directory) reads per payload.
type WebhookUserResolver interface {
	GetByID(ctx context.Context, id string) (*model.User, error)
	GetByEmail(ctx context.Context, email string) (*model.User, error)
	Search(ctx context.Context, query string, limit int) ([]*model.User, error)
}

const (
	// maxWebhookRefLookups caps how many distinct @user refs — and, separately,
	// how many distinct ~channel refs — one payload gets looked up. A 1 MiB
	// payload can name thousands; past the cap a ref stays the plain text the
	// sender wrote.
	maxWebhookRefLookups = 20
	// webhookUserSearchLimit is how many search candidates a display-name
	// lookup considers: the exact match ranks at the top, and every candidate
	// costs the search a user read.
	webhookUserSearchLimit = 10
	// webhookImageConcurrency bounds one payload's parallel image lookups.
	webhookImageConcurrency = 8
)

// WebhookBotProvisioner creates (or returns) the machine account a webhook
// direct-messages from. Implemented by UserService.
type WebhookBotProvisioner interface {
	EnsureBotUser(ctx context.Context, botID, displayName string) (*model.User, error)
}

// WebhookMembershipResolver checks whether the webhook creator is a member
// of a channel — used to gate channel overrides into private channels.
type WebhookMembershipResolver interface {
	GetMembership(ctx context.Context, channelID, userID string) (*model.ChannelMembership, error)
}

type IncomingWebhookPayload struct {
	Text        string                    `json:"text"`
	Channel     string                    `json:"channel"`
	Username    string                    `json:"username"`
	IconURL     string                    `json:"icon_url"`
	IconEmoji   string                    `json:"icon_emoji"`
	Attachments []model.MessageAttachment `json:"attachments"`
	// RootID posts the message as a reply in the thread of an earlier post
	// by this webhook (the id ExecuteMessage returned for it).
	RootID string `json:"root_id"`
	// Blocks lay the message out (Block Kit); Text stays its fallback.
	Blocks model.Blocks `json:"blocks"`
	// BotToken is the app's bearer token from the request's Authorization
	// header (never from the body): without it, buttons that call the app
	// are refused.
	BotToken string `json:"-"`
	// Template names a layout saved on the (rich) webhook, filled from Data:
	// the message is the template with its {{placeholders}} replaced.
	Template string         `json:"template"`
	Data     map[string]any `json:"data"`

	// rich holds, unread, what only a rich webhook reads (see UnmarshalJSON).
	rich richPayloadJSON
}

// richPayloadJSON is a payload's rich-only parts as they arrived: kept raw,
// so reading a classic webhook's post never touches them.
type richPayloadJSON struct {
	blocks           json.RawMessage
	attachmentBlocks []json.RawMessage
	template         json.RawMessage
	data             json.RawMessage
}

// webhookAttachmentJSON reads an attachment's own fields; its blocks stay raw.
type webhookAttachmentJSON struct {
	model.MessageAttachment
	Blocks json.RawMessage `json:"blocks"`
}

// UnmarshalJSON reads a payload exactly as classic webhooks always have —
// text, channel, username, icons, attachments, root_id — and keeps the
// rich-only fields (blocks, attachments' blocks, template, data) raw. A
// classic webhook therefore accepts every payload it accepted before rich
// webhooks existed, whatever those fields hold: a stray "template": 5, or a
// Slack block ex doesn't model, used to be ignored and still is. Only a rich
// webhook reads them (readRich), and only its post can fail on them.
func (p *IncomingWebhookPayload) UnmarshalJSON(data []byte) error {
	// Accepted or refused, and with which words, exactly as before rich
	// webhooks: main's payload shape decides (a frozen copy of it). Its
	// fields are a subset of the ones below with the same types, so whatever
	// it accepts the decode below accepts too.
	if err := json.Unmarshal(data, new(classicshape.IncomingWebhookPayload)); err != nil {
		return err
	}
	type plain IncomingWebhookPayload // no methods: no recursion
	var in struct {
		plain
		Attachments []webhookAttachmentJSON `json:"attachments"`
		Blocks      json.RawMessage         `json:"blocks"`
		Template    json.RawMessage         `json:"template"`
		Data        json.RawMessage         `json:"data"`
	}
	// Can't fail once the classic shape decoded: the same fields with the
	// same types, and everything else kept raw.
	_ = json.Unmarshal(data, &in)
	*p = IncomingWebhookPayload(in.plain)
	p.rich = richPayloadJSON{blocks: in.Blocks, template: in.Template, data: in.Data}
	if in.Attachments != nil {
		p.Attachments = make([]model.MessageAttachment, len(in.Attachments))
		p.rich.attachmentBlocks = make([]json.RawMessage, len(in.Attachments))
		for i, a := range in.Attachments {
			p.Attachments[i] = a.MessageAttachment
			p.rich.attachmentBlocks[i] = a.Blocks
		}
	}
	return nil
}

// readRich reads the rich-only fields UnmarshalJSON kept raw. A payload built
// in code (not decoded) has none, and keeps the values it was given.
func (p *IncomingWebhookPayload) readRich() error {
	read := func(raw json.RawMessage, into any, field string) error {
		if len(raw) == 0 {
			return nil
		}
		if err := json.Unmarshal(raw, into); err != nil {
			return apperr.Reject(ErrInvalidPayload, "webhook: %s: %s", field, err.Error())
		}
		return nil
	}
	if err := read(p.rich.blocks, &p.Blocks, "blocks"); err != nil {
		return err
	}
	for i, raw := range p.rich.attachmentBlocks {
		if err := read(raw, &p.Attachments[i].Blocks, fmt.Sprintf("attachments[%d].blocks", i)); err != nil {
			return err
		}
	}
	if err := read(p.rich.template, &p.Template, "template"); err != nil {
		return err
	}
	if err := read(p.rich.data, &p.Data, "data"); err != nil {
		return err
	}
	p.rich = richPayloadJSON{}
	return nil
}

type IncomingWebhookService struct {
	store       IncomingWebhookStore
	channels    WebhookChannelResolver
	messages    *MessageService
	images      WebhookImageProxy
	dms         WebhookDMResolver
	users       WebhookUserResolver
	bots        WebhookBotProvisioner
	memberships WebhookMembershipResolver
	publisher   Publisher
	baseURL     string
}

func NewIncomingWebhookService(store IncomingWebhookStore, channels WebhookChannelResolver, messages *MessageService, images WebhookImageProxy, baseURL string) *IncomingWebhookService {
	return &IncomingWebhookService{store: store, channels: channels, messages: messages, images: images, baseURL: strings.TrimRight(baseURL, "/")}
}

func (s *IncomingWebhookService) SetDMResolver(dms WebhookDMResolver) { s.dms = dms }

func (s *IncomingWebhookService) SetUserResolver(users WebhookUserResolver) { s.users = users }

func (s *IncomingWebhookService) SetBotProvisioner(b WebhookBotProvisioner) { s.bots = b }

func (s *IncomingWebhookService) SetMembershipResolver(m WebhookMembershipResolver) {
	s.memberships = m
}

func (s *IncomingWebhookService) SetPublisher(p Publisher) { s.publisher = p }

// WebhookActor is the person managing webhooks, with their stored system role
// (the auth middleware refreshes the role claim from the user store on every
// request). Anyone but a guest manages their own webhooks; a system admin
// manages everyone's.
type WebhookActor struct {
	ID   string
	Role model.SystemRole
}

func (a WebhookActor) check() error {
	if a.ID == "" {
		return apperr.Invalid("webhook: actor required")
	}
	if a.Role == model.SystemRoleGuest {
		return apperr.Forbidden("webhook: guests cannot manage webhooks")
	}
	return nil
}

// owned loads a webhook the actor may change. Someone else's webhook reads as
// missing rather than forbidden: its ID is its secret URL.
func (s *IncomingWebhookService) owned(ctx context.Context, actor WebhookActor, id string) (*model.IncomingWebhook, error) {
	wh, err := s.store.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("webhook: get: %w", err)
	}
	if actor.Role != model.SystemRoleAdmin && wh.CreatedBy != actor.ID {
		return nil, fmt.Errorf("webhook: get: %w", store.ErrNotFound)
	}
	return wh, nil
}

// ensureTargetAllowed refuses a private channel the webhook's creator is not
// in: every post re-checks that (ensureCreatorCanPost), so such a webhook
// could never deliver.
func (s *IncomingWebhookService) ensureTargetAllowed(ctx context.Context, wh *model.IncomingWebhook, ch *model.Channel) error {
	if s.ensureCreatorCanPost(ctx, wh, ch) != nil {
		return apperr.Forbidden("webhook: a private channel needs the webhook's creator as a member")
	}
	return nil
}

func (s *IncomingWebhookService) Create(ctx context.Context, actor WebhookActor, in *model.IncomingWebhook) (*model.IncomingWebhook, error) {
	if err := actor.check(); err != nil {
		return nil, err
	}
	if in == nil || strings.TrimSpace(in.Title) == "" || in.ChannelID == "" {
		return nil, apperr.Invalid("webhook: title and channel are required")
	}
	if len([]rune(in.Description)) > 500 {
		return nil, apperr.Invalid("webhook: description must be 500 characters or fewer")
	}
	if in.Kind != "" && in.Kind != model.WebhookKindRich {
		return nil, apperr.Invalid(`webhook: kind must be "" (classic) or "rich"`)
	}
	ch, err := s.channels.GetByID(ctx, in.ChannelID)
	if err != nil {
		return nil, fmt.Errorf("webhook: channel: %w", err)
	}
	if ch.Archived {
		return nil, fmt.Errorf("webhook: %w", ErrChannelArchived)
	}
	now := time.Now()
	id, err := randomWebhookID()
	if err != nil {
		return nil, err
	}
	profileURL := s.proxyImage(ctx, in.ProfileImageURL)
	wh := &model.IncomingWebhook{
		ID:              id,
		Title:           strings.TrimSpace(in.Title),
		Description:     strings.TrimSpace(in.Description),
		ChannelID:       ch.ID,
		ChannelName:     ch.Name,
		ChannelSlug:     ch.Slug,
		LockToChannel:   in.LockToChannel,
		Username:        strings.TrimSpace(in.Username),
		ProfileImageURL: profileURL,
		Kind:            in.Kind,
		CreatedBy:       actor.ID,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if wh.Username == "" {
		wh.Username = "webhook"
	}
	if err := s.ensureTargetAllowed(ctx, wh, ch); err != nil {
		return nil, err
	}
	if err := s.store.Create(ctx, wh); err != nil {
		return nil, fmt.Errorf("webhook: create: %w", err)
	}
	s.publishChanged(ctx)
	return wh, nil
}

// List returns every webhook to a system admin and the actor's own to anyone
// else.
func (s *IncomingWebhookService) List(ctx context.Context, actor WebhookActor) ([]*model.IncomingWebhook, error) {
	if err := actor.check(); err != nil {
		return nil, err
	}
	all, err := s.store.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, wh := range all {
		wh.Present()
	}
	if actor.Role == model.SystemRoleAdmin {
		return all, nil
	}
	return slices.DeleteFunc(all, func(wh *model.IncomingWebhook) bool { return wh.CreatedBy != actor.ID }), nil
}

// Update edits an existing webhook's configurable fields. The ID, secret
// (the ID is the secret), creator, and creation time are preserved; the
// target channel is re-resolved so name/slug stay consistent.
func (s *IncomingWebhookService) Update(ctx context.Context, actor WebhookActor, id string, in *model.IncomingWebhook) (*model.IncomingWebhook, error) {
	if err := actor.check(); err != nil {
		return nil, err
	}
	if id == "" {
		return nil, apperr.Invalid("webhook: id required")
	}
	if in == nil || strings.TrimSpace(in.Title) == "" || in.ChannelID == "" {
		return nil, apperr.Invalid("webhook: title and channel are required")
	}
	if len([]rune(in.Description)) > 500 {
		return nil, apperr.Invalid("webhook: description must be 500 characters or fewer")
	}
	existing, err := s.owned(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	ch, err := s.channels.GetByID(ctx, in.ChannelID)
	if err != nil {
		return nil, fmt.Errorf("webhook: channel: %w", err)
	}
	if ch.Archived {
		return nil, fmt.Errorf("webhook: %w", ErrChannelArchived)
	}
	if err := s.ensureTargetAllowed(ctx, existing, ch); err != nil {
		return nil, err
	}
	existing.Title = strings.TrimSpace(in.Title)
	existing.Description = strings.TrimSpace(in.Description)
	existing.ChannelID = ch.ID
	existing.ChannelName = ch.Name
	existing.ChannelSlug = ch.Slug
	existing.LockToChannel = in.LockToChannel
	existing.Username = strings.TrimSpace(in.Username)
	if existing.Username == "" {
		existing.Username = "webhook"
	}
	existing.ProfileImageURL = s.proxyImage(ctx, in.ProfileImageURL)
	existing.UpdatedAt = time.Now()
	if err := s.store.Update(ctx, existing); err != nil {
		return nil, fmt.Errorf("webhook: update: %w", err)
	}
	s.publishChanged(ctx)
	return existing.Present(), nil
}

func (s *IncomingWebhookService) Delete(ctx context.Context, actor WebhookActor, id string) error {
	if err := actor.check(); err != nil {
		return err
	}
	if id == "" {
		return apperr.Invalid("webhook: id required")
	}
	if _, err := s.owned(ctx, actor, id); err != nil {
		return err
	}
	if err := s.store.Delete(ctx, id); err != nil {
		return err
	}
	s.publishChanged(ctx)
	return nil
}

// publishChanged broadcasts a data-less nudge on the global channel so
// connected clients refetch their webhook list. The payload carries no
// webhook details — the list endpoint answers each caller with only the
// webhooks they may see, so nobody learns anything from the event itself.
func (s *IncomingWebhookService) publishChanged(ctx context.Context) {
	if s.publisher == nil {
		return
	}
	events.Publish(ctx, s.publisher, pubsub.GlobalChannelEvents(), events.EventWebhookChanged, map[string]any{})
}

func (s *IncomingWebhookService) URL(wh *model.IncomingWebhook) string {
	if wh == nil || s.baseURL == "" {
		return ""
	}
	if wh.IsRich() {
		return s.baseURL + "/hooks/v2/" + wh.ID
	}
	return s.baseURL + "/hooks/" + wh.ID
}

// ErrWebhookDMRejected marks an Execute payload whose direct-message target
// cannot be served (resolver not wired, or the webhook tried to DM its own
// creator). A sentinel rather than string matching: the handler maps it to a
// 400 with a FIXED user-facing message — the wrapped detail is for logs only,
// never for the unauthenticated caller.
var ErrWebhookDMRejected = errors.New("webhook: direct-message target rejected")

// ErrInvalidPayload: a rich webhook's blocks, template or data don't have
// the shape ex reads (a classic webhook never reads them).
var ErrInvalidPayload = errors.New("invalid payload")

// ErrWebhookUnavailable marks an infrastructure failure rather than a bad
// request. The handler maps it to 503 so the caller retries.
var ErrWebhookUnavailable = errors.New("webhook: delivery temporarily unavailable")

func (s *IncomingWebhookService) Execute(ctx context.Context, id string, payload IncomingWebhookPayload) error {
	_, err := s.ExecuteMessage(ctx, id, payload)
	return err
}

// ExecuteMessage delivers a webhook payload and returns the stored message,
// so callers can thread follow-ups under it via RootID.
func (s *IncomingWebhookService) ExecuteMessage(ctx context.Context, id string, payload IncomingWebhookPayload) (*model.Message, error) {
	wh, err := s.store.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("webhook: get: %w", err)
	}
	return s.execute(ctx, wh, wh.IsRich(), payload)
}

// ErrWrongWebhookURL: each kind of webhook has its own URL — classic
// /hooks/{id}, rich /hooks/v2/{id} — and a payload sent to the other one is
// refused, so the classic URL only ever runs the classic path.
var ErrWrongWebhookURL = errors.New("webhook: wrong URL for this webhook")

// ExecuteClassic delivers a payload sent to the classic URL, /hooks/{id}.
func (s *IncomingWebhookService) ExecuteClassic(ctx context.Context, id string, payload IncomingWebhookPayload) (*model.Message, error) {
	return s.executeAt(ctx, id, false, payload)
}

// ExecuteRich delivers a payload sent to the rich URL, /hooks/v2/{id}.
func (s *IncomingWebhookService) ExecuteRich(ctx context.Context, id string, payload IncomingWebhookPayload) (*model.Message, error) {
	return s.executeAt(ctx, id, true, payload)
}

func (s *IncomingWebhookService) executeAt(ctx context.Context, id string, rich bool, payload IncomingWebhookPayload) (*model.Message, error) {
	wh, err := s.store.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("webhook: get: %w", err)
	}
	if wh.IsRich() != rich {
		if rich {
			return nil, apperr.Reject(ErrWrongWebhookURL, "this is a classic webhook: post to its /hooks/ URL")
		}
		return nil, apperr.Reject(ErrWrongWebhookURL, "this is a rich webhook: post to its /hooks/v2/ URL")
	}
	return s.execute(ctx, wh, rich, payload)
}

func (s *IncomingWebhookService) execute(ctx context.Context, wh *model.IncomingWebhook, rich bool, payload IncomingWebhookPayload) (*model.Message, error) {
	var err error
	if rich {
		// Only a rich webhook reads the rich-only fields at all.
		if err := payload.readRich(); err != nil {
			return nil, err
		}
	} else {
		// A classic webhook posts what it always posted: blocks (top-level or
		// in cards) and an Authorization header are ignored, never refused —
		// Slack-style senders often include blocks next to their text.
		payload = classicPayload(payload)
		if payload.Text == "" && len(payload.Attachments) == 0 {
			return nil, errClassicWebhookEmptyPayload
		}
	}
	if payload.Template != "" {
		if payload, err = fillTemplate(wh, payload); err != nil {
			return nil, err
		}
	}
	// The payload limits come first: every later step — the DM target lookup,
	// mention lookups, image fetches into S3 — costs work bounded only by them.
	if err := validateWebhookPayload(payload); err != nil {
		return nil, err
	}
	target, err := s.targetParent(ctx, wh, payload.Channel)
	if err != nil {
		return nil, err
	}
	username := strings.TrimSpace(payload.Username)
	if username == "" {
		username = wh.Username
	}
	if username == "" {
		username = "webhook"
	}
	// Elements that call the app need the app's bot token: the webhook URL
	// alone, which can leak, must not be enough to post a button or picker
	// that makes the real app act for whoever uses it. Checked on the raw
	// payload, before any lookup or fetch the blocks would cost.
	verified := false
	if payload.BotToken != "" {
		if !botTokenMatches(wh, payload.BotToken, time.Now()) {
			return nil, apperr.Reject(ErrInvalidBotToken, "that bot token isn't this webhook's")
		}
		verified = true
	}
	if !verified && hasAppButtons(payload.Blocks, payload.Attachments) {
		return nil, apperr.Reject(ErrBotTokenRequired, "buttons that call an app need the app's bot token (Authorization: Bearer)")
	}
	body, attachments, blocks, err := s.content(ctx, payload, rich)
	if err != nil {
		return nil, err
	}
	iconURL := payload.IconURL
	iconEmoji := normalizeEmojiName(payload.IconEmoji)
	if iconEmoji != "" {
		// icon_emoji wins over icon_url and the creation-time avatar; the
		// emoji is rendered as the avatar client-side.
		iconURL = ""
	}
	avatarURL := s.proxyImages(ctx, iconURL, attachments)
	if rich {
		blocks = s.proxyBlockImages(ctx, blocks, attachments)
	}
	if iconEmoji == "" && avatarURL == "" {
		avatarURL = wh.ProfileImageURL
	}
	// Webhook posts are authored by the webhook bot, NOT the human who created
	// the webhook. Attributing them to wh.CreatedBy would make the message
	// "their own" everywhere that keys off AuthorID — suppressing their unread
	// badge, hiding their desktop alert's counterpart, and even letting them
	// edit/delete the bot's message. The creator is just the configurer; the
	// private-channel post gate still uses wh.CreatedBy from the webhook record.
	//
	// Channel posts carry the "webhook" sentinel, since the webhook is not a
	// channel member. DM posts carry the bot's real account ID: the bot is a
	// participant of the conversation, and the notification fan-out excludes
	// the author from its audience — which is precisely what leaves the
	// recipient as the only person notified.
	return s.messages.SendWebhook(ctx, WebhookMessageInput{
		ParentID:        target.parentID,
		ParentType:      target.parentType,
		AuthorID:        target.authorID,
		Body:            body,
		Username:        username,
		AvatarURL:       avatarURL,
		IconEmoji:       iconEmoji,
		Attachments:     attachments,
		ParentMessageID: strings.TrimSpace(payload.RootID),
		WebhookID:       wh.ID,
		Blocks:          blocks,
		AppButtons:      verified,
		OwnerID:         wh.CreatedBy,
	})
}

// appContent is content for an app's answer to a click: checked like a post,
// and its cards' images fetched into ex like a post's.
func (s *IncomingWebhookService) appContent(ctx context.Context, payload IncomingWebhookPayload) (string, []model.MessageAttachment, model.Blocks, error) {
	if err := validateWebhookPayload(payload); err != nil {
		return "", nil, nil, err
	}
	body, attachments, blocks, err := s.content(ctx, payload, true)
	if err != nil {
		return "", nil, nil, err
	}
	s.proxyImages(ctx, "", attachments)
	blocks = s.proxyBlockImages(ctx, blocks, attachments)
	return body, attachments, blocks, nil
}

// hasAppButtons reports whether blocks — a message's or its cards' — hold an
// element that calls the app: a button that is neither a link nor a
// built-in, or any element that picks a value (select, menu, picker).
func hasAppButtons(blocks model.Blocks, attachments []model.MessageAttachment) bool {
	callsApp := func(e model.BlockElement) bool {
		return model.IsMessageInteractive(e.Type) || (e.Type == model.ElementButton && e.URL == "" && e.ExAction == "")
	}
	calls := func(bs model.Blocks) bool {
		for _, b := range bs {
			if b.Accessory != nil && callsApp(*b.Accessory) {
				return true
			}
			for _, e := range b.Elements {
				if callsApp(e) {
					return true
				}
			}
		}
		return false
	}
	if calls(blocks) {
		return true
	}
	for _, a := range attachments {
		if calls(a.Blocks) {
			return true
		}
	}
	return false
}

// PreviewMessage shows the actor what a payload would post — its text,
// blocks and cards, normalized and checked exactly as Execute does — without
// posting it. Images stay the payload's own URLs: nothing is fetched or
// stored for a preview.
func (s *IncomingWebhookService) PreviewMessage(ctx context.Context, actor WebhookActor, payload IncomingWebhookPayload) (*model.Message, error) {
	if err := actor.check(); err != nil {
		return nil, err
	}
	if err := payload.readRich(); err != nil {
		return nil, err
	}
	if err := validateWebhookPayload(payload); err != nil {
		return nil, err
	}
	body, attachments, blocks, err := s.content(ctx, payload, true)
	if err != nil {
		return nil, err
	}
	body = s.messages.canonicalizeMachineContent(ctx, WebhookAuthorID, body, blocks, attachments)
	username := strings.TrimSpace(payload.Username)
	if username == "" {
		username = "webhook"
	}
	return &model.Message{
		ID:                 "preview",
		AuthorID:           WebhookAuthorID,
		Body:               body,
		Blocks:             blocks,
		MessageAttachments: attachments,
		WebhookUsername:    username,
		WebhookIconEmoji:   normalizeEmojiName(payload.IconEmoji),
		CreatedAt:          time.Now(),
	}, nil
}

// content turns a payload into what a message stores: its text with
// mentions rewritten, its cards sanitized, and — for a rich webhook — its
// blocks normalized and, when it has no text, a fallback text drawn from the
// blocks. A classic webhook's content is its text and cards alone, rewritten
// exactly as classic webhooks always were.
func (s *IncomingWebhookService) content(ctx context.Context, payload IncomingWebhookPayload, rich bool) (string, []model.MessageAttachment, model.Blocks, error) {
	refs := s.newRefs()
	refs.classic = !rich
	body := refs.translate(ctx, payload.Text)
	attachments := make([]model.MessageAttachment, len(payload.Attachments))
	for i, a := range payload.Attachments {
		attachments[i] = refs.sanitizeAttachment(ctx, a)
		attachments[i].Rich = rich
	}
	if !rich {
		return body, attachments, nil, nil
	}
	blocks, err := s.blockNormalizer(ctx, refs).normalizeMessage(ctx, payload.Blocks, attachments)
	if err != nil {
		return "", nil, nil, err
	}
	if strings.TrimSpace(body) == "" {
		body = blocksFallbackText(blocks, attachments)
	}
	return body, attachments, blocks, nil
}

// blockNormalizer normalizes one payload's blocks: their markdown is
// rewritten like the payload's text, and allowed_users resolve by user ID
// or exact email — never the search index, which a list of 50 names would
// turn into 50 searches on an unauthenticated ingress.
func (s *IncomingWebhookService) blockNormalizer(ctx context.Context, refs *webhookRefs) *blockNormalizer {
	return newBlockNormalizer(
		func(text string) string { return refs.translate(ctx, text) },
		func(ctx context.Context, ref string) string {
			if s.users == nil || ref == "" {
				return ""
			}
			if u, err := s.users.GetByID(ctx, ref); err == nil && u != nil {
				return u.ID
			}
			if strings.Contains(ref, "@") {
				if u, err := s.users.GetByEmail(ctx, ref); err == nil && u != nil {
					return u.ID
				}
			}
			return ""
		},
	)
}

// errWebhookEmptyPayload rejects a payload with no text, attachments or
// blocks.
var errWebhookEmptyPayload = apperr.Invalid("webhook: text, attachments or blocks required")

// errClassicWebhookEmptyPayload rejects a classic webhook's payload with no
// text or attachments — its blocks don't count, as they are ignored.
var errClassicWebhookEmptyPayload = apperr.Invalid("webhook: text or attachments required")

// classicPayload is what a classic webhook reads of a payload: no blocks —
// top-level or in cards — no card icons or header extras, and no bot token.
func classicPayload(p IncomingWebhookPayload) IncomingWebhookPayload {
	p.Blocks = nil
	p.BotToken = ""
	p.Template, p.Data = "", nil
	if len(p.Attachments) > 0 {
		atts := make([]model.MessageAttachment, len(p.Attachments))
		for i, a := range p.Attachments {
			a.Blocks, a.Icon = nil, ""
			a.TitleMeta, a.Badge, a.HeaderStyle, a.Verdict = "", nil, "", nil
			atts[i] = a
		}
		p.Attachments = atts
	}
	return p
}

// validateWebhookPayload applies SendWebhook's payload limits before anything
// is looked up or fetched for the payload. SendWebhook checks them again on
// the translated result.
func validateWebhookPayload(p IncomingWebhookPayload) error {
	if p.Text == "" && len(p.Attachments) == 0 && len(p.Blocks) == 0 {
		return errWebhookEmptyPayload
	}
	if err := ValidateAttachmentCount(len(p.Attachments)); err != nil {
		return err
	}
	return ValidateMessageBody(p.Text)
}

// normalizeEmojiName strips the optional surrounding colons and
// whitespace from an icon_emoji value (Mattermost accepts ":tada:" or
// "tada"). Returns "" when nothing usable remains.
func normalizeEmojiName(raw string) string {
	return strings.Trim(strings.TrimSpace(raw), ":")
}

// webhookTarget is where a delivery lands and who it is authored as.
type webhookTarget struct {
	parentID   string
	parentType string
	authorID   string
}

// isDMTarget reports whether the channel field names a person: Mattermost's
// "@name" or a bare email. Channel slugs never contain "@".
func isDMTarget(raw string) bool { return strings.Contains(strings.TrimSpace(raw), "@") }

func (s *IncomingWebhookService) targetParent(ctx context.Context, wh *model.IncomingWebhook, raw string) (webhookTarget, error) {
	if isDMTarget(raw) {
		// Reject rather than quietly redirect to the bound channel.
		if wh.LockToChannel {
			return webhookTarget{}, fmt.Errorf("%w: webhook is locked to its channel and cannot direct-message", ErrWebhookDMRejected)
		}
		return s.targetDM(ctx, wh, raw)
	}
	ch, err := s.targetChannel(ctx, wh, raw)
	if err != nil {
		return webhookTarget{}, err
	}
	return webhookTarget{parentID: ch.ID, parentType: ParentChannel, authorID: WebhookAuthorID}, nil
}

func (s *IncomingWebhookService) targetChannel(ctx context.Context, wh *model.IncomingWebhook, raw string) (*model.Channel, error) {
	if wh.LockToChannel || strings.TrimSpace(raw) == "" {
		ch, err := s.channels.GetByID(ctx, wh.ChannelID)
		if err != nil {
			return nil, err
		}
		if ch.Archived {
			return nil, ErrChannelArchived
		}
		// Re-check the creator can still post: a webhook bound to a private
		// channel must stop posting once its creator loses access to that
		// channel (same gate as channel overrides). Public channels always
		// pass, so default public webhooks are unaffected.
		if err := s.ensureCreatorCanPost(ctx, wh, ch); err != nil {
			return nil, err
		}
		return ch, nil
	}
	name := strings.TrimSpace(raw)
	if strings.HasPrefix(name, "@") {
		return nil, store.ErrNotFound
	}
	name = strings.TrimPrefix(name, "#")
	ch := s.resolveChannel(ctx, name)
	if ch == nil {
		return nil, store.ErrNotFound
	}
	if err := s.ensureCreatorCanPost(ctx, wh, ch); err != nil {
		return nil, err
	}
	return ch, nil
}

// resolveChannel looks up a channel by slug then by ID, skipping archived
// channels. Returns nil when nothing matches.
func (s *IncomingWebhookService) resolveChannel(ctx context.Context, name string) *model.Channel {
	if ch, err := s.channels.GetBySlug(ctx, name); err == nil && ch != nil && !ch.Archived {
		return ch
	}
	if ch, err := s.channels.GetByID(ctx, name); err == nil && ch != nil && !ch.Archived {
		return ch
	}
	return nil
}

// ensureCreatorCanPost gates channel overrides: posting to a public
// channel is always allowed, but posting to a private channel requires
// the webhook creator to be a member (mirroring Mattermost). When the
// membership resolver isn't wired we fail closed for private channels.
func (s *IncomingWebhookService) ensureCreatorCanPost(ctx context.Context, wh *model.IncomingWebhook, ch *model.Channel) error {
	if ch.Type != model.ChannelTypePrivate {
		return nil
	}
	if s.memberships == nil || wh.CreatedBy == "" {
		return store.ErrNotFound
	}
	if _, err := s.memberships.GetMembership(ctx, ch.ID, wh.CreatedBy); err != nil {
		return store.ErrNotFound
	}
	return nil
}

// targetDM resolves a DM target to the bot↔recipient conversation. The
// creator configures the integration; they are not a party to its messages.
func (s *IncomingWebhookService) targetDM(ctx context.Context, wh *model.IncomingWebhook, raw string) (webhookTarget, error) {
	if s.dms == nil || s.users == nil || s.bots == nil {
		return webhookTarget{}, fmt.Errorf("%w: resolver is not configured", ErrWebhookDMRejected)
	}
	targetName := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "@"))
	if targetName == "" {
		return webhookTarget{}, store.ErrNotFound
	}
	target, err := s.findWebhookTargetUser(ctx, targetName)
	if err != nil {
		return webhookTarget{}, err
	}
	// Addressable by ID despite being hidden from search; a bot-to-bot DM has
	// no reader.
	if target.IsBot {
		return webhookTarget{}, fmt.Errorf("%w: cannot direct-message a bot account", ErrWebhookDMRejected)
	}
	bot, err := s.bots.EnsureBotUser(ctx, WebhookBotUserID(wh.ID), wh.Username)
	if err != nil {
		return webhookTarget{}, fmt.Errorf("%w: provision bot: %w", ErrWebhookUnavailable, err)
	}
	conv, err := s.dms.GetOrCreateDM(ctx, bot.ID, target.ID)
	if err != nil {
		// A missing user still surfaces as ErrNotFound; the handler checks
		// that first.
		return webhookTarget{}, fmt.Errorf("%w: open conversation: %w", ErrWebhookUnavailable, err)
	}
	return webhookTarget{parentID: conv.ID, parentType: ParentConversation, authorID: bot.ID}, nil
}

// findWebhookTargetUser resolves a @name / id / email to a user: an exact
// email or ID with one indexed read each, a display name or email local-part
// through the user search index. A miss after those is a miss —
// store.ErrNotFound; a failed search is ErrWebhookUnavailable, so a DM
// caller retries instead of being told its target does not exist.
func (s *IncomingWebhookService) findWebhookTargetUser(ctx context.Context, targetName string) (*model.User, error) {
	needle := strings.ToLower(strings.TrimSpace(targetName))
	if strings.Contains(needle, "@") {
		if user, err := s.users.GetByEmail(ctx, needle); err == nil && user != nil {
			return user, nil
		}
	}
	// ULID target (webhook configs may carry raw user IDs). A miss is one
	// cheap point read.
	if user, err := s.users.GetByID(ctx, targetName); err == nil && user != nil && user.ID == targetName {
		return user, nil
	}
	candidates, err := s.users.Search(ctx, needle, webhookUserSearchLimit)
	if err != nil {
		return nil, fmt.Errorf("%w: search users: %w", ErrWebhookUnavailable, err)
	}
	if user := matchWebhookUser(candidates, targetName, needle); user != nil {
		return user, nil
	}
	return nil, store.ErrNotFound
}

// matchWebhookUser returns the first user in the page matching by ID,
// display name, email, or email local-part.
func matchWebhookUser(users []*model.User, targetName, needle string) *model.User {
	for _, user := range users {
		if user == nil {
			continue
		}
		display := strings.ToLower(strings.TrimSpace(user.DisplayName))
		email := strings.ToLower(strings.TrimSpace(user.Email))
		local := email
		if at := strings.Index(local, "@"); at >= 0 {
			local = local[:at]
		}
		if user.ID == targetName || display == needle || email == needle || local == needle {
			return user
		}
	}
	return nil
}

// webhookRefs resolves one payload's @user and ~channel references. Each
// distinct ref is looked up once, and at most maxWebhookRefLookups distinct
// refs of each kind are looked up at all — a user lookup is an ID read plus a
// search, and a 1 MiB payload can name thousands of refs. A memoised nil is a
// ref that resolved to nobody.
type webhookRefs struct {
	s        *IncomingWebhookService
	users    map[string]*model.User
	channels map[string]*model.Channel
	// classic: a classic webhook's text — mentions by name only, as before
	// rich webhooks added mentions by email.
	classic bool
}

func (s *IncomingWebhookService) newRefs() *webhookRefs {
	return &webhookRefs{s: s, users: map[string]*model.User{}, channels: map[string]*model.Channel{}}
}

func (r *webhookRefs) user(ctx context.Context, ref string) *model.User {
	if u, seen := r.users[ref]; seen || len(r.users) >= maxWebhookRefLookups {
		return u
	}
	u, err := r.s.findWebhookTargetUser(ctx, ref)
	if err != nil {
		u = nil
	}
	r.users[ref] = u
	return u
}

func (r *webhookRefs) channel(ctx context.Context, ref string) *model.Channel {
	if ch, seen := r.channels[ref]; seen || len(r.channels) >= maxWebhookRefLookups {
		return ch
	}
	ch := r.s.resolveChannel(ctx, ref)
	r.channels[ref] = ch
	return ch
}

// sanitizeAttachment translates an attachment's markup and drops unsafe
// links. Its images are resolved separately, in parallel (proxyImages).
func (r *webhookRefs) sanitizeAttachment(ctx context.Context, a model.MessageAttachment) model.MessageAttachment {
	a.Pretext = r.translate(ctx, a.Pretext)
	a.Text = r.translate(ctx, a.Text)
	for i := range a.Fields {
		a.Fields[i].Value = r.translate(ctx, a.Fields[i].Value)
	}
	// Clickable link fields are author-controlled and rendered as <a href> by
	// the client — drop any non-http(s)/mailto scheme (javascript:, data:, …)
	// so a webhook payload can't smuggle a script-URL into a link. Mirrors the
	// markdown link authority (isSafeURL); image fields go through proxyImage.
	if !isSafeURL(a.AuthorLink) {
		a.AuthorLink = ""
	}
	if !isSafeURL(a.TitleLink) {
		a.TitleLink = ""
	}
	if len(a.Footer) > 300 {
		a.Footer = a.Footer[:300] + "..."
	}
	return a
}

// proxyImages resolves a payload's images — the icon, and each attachment's
// author icon, image, thumbnail and footer icon — concurrently, and returns
// the proxied icon. Each lookup writes only its own field, so the result does
// not depend on the order the lookups finish in. Done one after another, a
// post with two attachments waited on nine S3 round trips in a row.
func (s *IncomingWebhookService) proxyImages(ctx context.Context, iconURL string, atts []model.MessageAttachment) string {
	var g errgroup.Group
	g.SetLimit(webhookImageConcurrency)
	var icon string
	g.Go(func() error { icon = s.proxyImage(ctx, iconURL); return nil })
	for i := range atts {
		a := &atts[i]
		g.Go(func() error { a.AuthorIcon = s.proxyImage(ctx, a.AuthorIcon); return nil })
		// image_url is the only attachment image with a variable display box,
		// so we capture its intrinsic dimensions for the client to reserve
		// space. The thumb (fixed 75×75) and 16×16 icons don't need them.
		g.Go(func() error {
			a.ImageURL, a.ImageWidth, a.ImageHeight = s.proxyImageWithSize(ctx, a.ImageURL)
			return nil
		})
		g.Go(func() error { a.ThumbURL = s.proxyImage(ctx, a.ThumbURL); return nil })
		g.Go(func() error { a.FooterIcon = s.proxyImage(ctx, a.FooterIcon); return nil })
	}
	// The lookups report failure by clearing their field, never by error.
	_ = g.Wait()
	return icon
}

// slackSubteamPattern matches Slack's labelled user-group reference,
// "<!subteam^S0123|@oncall>"; group 1 is the handle without its "@".
var slackSubteamPattern = regexp.MustCompile(`<!subteam\^[^|>]+\|@?([^>]+)>`)

// proxyBlockImages routes every image in blocks — and in the cards' blocks
// — through ex's image proxy, measuring each, so no client ever loads the
// app's own server. Each distinct address is fetched once. An image the
// proxy refuses is dropped — as is every image when no image store is
// configured: passing the app's address through would let it watch who
// reads the message. An image block goes, an accessory goes, a context row
// loses it (and goes if empty).
func (s *IncomingWebhookService) proxyBlockImages(ctx context.Context, blocks model.Blocks, atts []model.MessageAttachment) model.Blocks {
	type proxied struct {
		url  string
		w, h int
	}
	got := map[string]*proxied{}
	visit := func(bs model.Blocks, each func(raw string, set func(p *proxied))) {
		for i := range bs {
			b := &bs[i]
			if b.Type == model.BlockImage {
				each(b.ImageURL, func(p *proxied) { b.ImageURL, b.ImageWidth, b.ImageHeight = p.url, p.w, p.h })
			}
			if b.Accessory != nil && b.Accessory.Type == model.ElementImage {
				a := b.Accessory
				each(a.ImageURL, func(p *proxied) { a.ImageURL = p.url })
			}
			for j := range b.Elements {
				if e := &b.Elements[j]; e.Type == model.ElementImage {
					each(e.ImageURL, func(p *proxied) { e.ImageURL = p.url })
				}
			}
		}
	}
	all := func(each func(raw string, set func(p *proxied))) {
		visit(blocks, each)
		for i := range atts {
			visit(atts[i].Blocks, each)
		}
	}
	all(func(raw string, _ func(*proxied)) { got[raw] = &proxied{} })
	if s.images != nil {
		var g errgroup.Group
		g.SetLimit(webhookImageConcurrency)
		for raw, p := range got {
			g.Go(func() error { p.url, p.w, p.h = s.proxyImageWithSize(ctx, raw); return nil })
		}
		_ = g.Wait()
	}
	all(func(raw string, set func(*proxied)) { set(got[raw]) })
	for i := range atts {
		atts[i].Blocks = withoutLostImages(atts[i].Blocks)
	}
	return withoutLostImages(blocks)
}

// withoutLostImages drops the images the proxy couldn't take.
func withoutLostImages(bs model.Blocks) model.Blocks {
	if len(bs) == 0 {
		return bs
	}
	out := bs[:0]
	for _, b := range bs {
		if b.Type == model.BlockImage && b.ImageURL == "" {
			continue
		}
		if b.Accessory != nil && b.Accessory.Type == model.ElementImage && b.Accessory.ImageURL == "" {
			b.Accessory = nil
		}
		if b.Type == model.BlockContext {
			kept := b.Elements[:0]
			for _, e := range b.Elements {
				if e.Type != model.ElementImage || e.ImageURL != "" {
					kept = append(kept, e)
				}
			}
			if b.Elements = kept; len(kept) == 0 {
				continue
			}
		}
		out = append(out, b)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// TranslateMarkup turns Mattermost (and Slack) message markup into ex's:
// ~channel and @user references into mentions, @channel and <!channel> into
// @all, <url|label> into a link. The Mattermost-compatible API posts with it.
// Mentions stay by name only, as for a classic webhook.
func (s *IncomingWebhookService) TranslateMarkup(ctx context.Context, text string) string {
	refs := s.newRefs()
	refs.classic = true
	return refs.translate(ctx, text)
}

func (r *webhookRefs) translate(ctx context.Context, text string) string {
	text = strings.ReplaceAll(text, "<!channel>", "@all")
	text = strings.ReplaceAll(text, "<!all>", "@all")
	text = strings.ReplaceAll(text, "<!here>", "@here")
	// A Slack user-group reference keeps its label, "@oncall": the message
	// service turns a typed handle of an enabled group into its mention.
	text = slackSubteamPattern.ReplaceAllString(text, "@$1")
	text = slackLinkPattern.ReplaceAllStringFunc(text, func(match string) string {
		// FindStringSubmatch of a string the SAME pattern just matched
		// always yields the full group set — no guard needed.
		parts := slackLinkPattern.FindStringSubmatch(match)
		href := parts[1]
		label := parts[2]
		if strings.HasPrefix(href, "#") {
			if mention, ok := r.channelMention(ctx, strings.TrimPrefix(href, "#")); ok {
				return mention
			}
			if label != "" {
				return "~" + label
			}
		}
		if userRef := strings.TrimPrefix(href, "@"); userRef != href || label == "" {
			if mention, ok := r.userMention(ctx, userRef); ok {
				return mention
			}
		}
		if label == "" {
			return href
		}
		return "[" + label + "](" + href + ")"
	})
	text = mattermostChannelToken.ReplaceAllStringFunc(text, func(match string) string {
		parts := mattermostChannelToken.FindStringSubmatch(match)
		if mention, ok := r.channelMention(ctx, parts[2]); ok {
			return parts[1] + mention
		}
		return match
	})
	userPattern := mattermostUserPattern
	if r.classic {
		userPattern = classicMattermostUserPattern
	}
	return userPattern.ReplaceAllStringFunc(text, func(match string) string {
		parts := userPattern.FindStringSubmatch(match)
		if strings.Contains(parts[2], "@") {
			if mention, ok := r.userMention(ctx, parts[2]); ok {
				return parts[1] + mention
			}
			return match
		}
		name := strings.ToLower(parts[2])
		switch name {
		case "all":
			return parts[1] + "@all"
		case "channel":
			return parts[1] + "@all"
		case "here":
			return parts[1] + "@here"
		}
		if mention, ok := r.userMention(ctx, parts[2]); ok {
			return parts[1] + mention
		}
		return match
	})
}

func (r *webhookRefs) channelMention(ctx context.Context, ref string) (string, bool) {
	if r.s.channels == nil {
		return "", false
	}
	ref = strings.TrimSpace(strings.TrimPrefix(ref, "#"))
	if ref == "" {
		return "", false
	}
	ch := r.channel(ctx, ref)
	if ch == nil {
		return "", false
	}
	return "~[" + ch.ID + "|" + ch.Slug + "]", true
}

func (r *webhookRefs) userMention(ctx context.Context, ref string) (string, bool) {
	if r.s.users == nil {
		return "", false
	}
	user := r.user(ctx, ref)
	if user == nil {
		return "", false
	}
	name := strings.TrimSpace(user.DisplayName)
	if name == "" {
		name = user.Email
	}
	if name == "" {
		name = user.ID
	}
	return "@[" + user.ID + "|" + name + "]", true
}

func (s *IncomingWebhookService) proxyImage(ctx context.Context, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || s.images == nil {
		return raw
	}
	if u, err := url.Parse(raw); err != nil || !u.IsAbs() || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return s.images.ProxyImageURL(ctx, raw)
}

// proxyImageWithSize is the dimension-aware variant of proxyImage used
// for attachment image_url. It returns the cached URL plus intrinsic
// width/height (0,0 when unknown or when no proxy is configured).
func (s *IncomingWebhookService) proxyImageWithSize(ctx context.Context, raw string) (string, int, int) {
	raw = strings.TrimSpace(raw)
	if raw == "" || s.images == nil {
		return raw, 0, 0
	}
	if u, err := url.Parse(raw); err != nil || !u.IsAbs() || (u.Scheme != "http" && u.Scheme != "https") {
		return "", 0, 0
	}
	return s.images.ProxyImageWithSize(ctx, raw)
}

func randomWebhookID() (string, error) {
	var b [32]byte
	if _, err := randRead(b[:]); err != nil {
		return "", fmt.Errorf("webhook: random id: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}
