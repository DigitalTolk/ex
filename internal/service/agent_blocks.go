package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/DigitalTolk/ex/internal/apperr"
	"github.com/DigitalTolk/ex/internal/events"
	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/store"
)

// AgentLayout is what an agent's post may carry besides its text, as a rich
// webhook's payload does: top-level blocks and cards (a webhook's
// attachments: a coloured card with a title, fields, a badge, a header band
// or a verdict column, and blocks of its own).
type AgentLayout struct {
	Blocks model.Blocks
	Cards  []model.MessageAttachment
}

// Empty reports a layout with neither blocks nor cards: a plain post.
func (l AgentLayout) Empty() bool { return len(l.Blocks) == 0 && len(l.Cards) == 0 }

// AgentLayoutChecker normalizes the layout an agent posts
// (IncomingWebhookService.AgentLayout).
type AgentLayoutChecker interface {
	AgentLayout(ctx context.Context, layout AgentLayout) (AgentLayout, error)
}

// SetAgentLayout wires the checker for agents' blocks and cards.
func (s *MessageService) SetAgentLayout(c AgentLayoutChecker) { s.agentLayout = c }

// AgentLayout checks an agent's blocks and cards with the rich webhooks'
// rules, minus what an agent can't back: no button or picker that calls an
// app (an agent has none to receive the click), no image anywhere (ex would
// fetch whatever URL a prompt put there; agents attach files instead) and no
// allowed_users. Links and the built-in actions (ack, vote) stay. Refusals
// name the agent's own field (cards[0], not a webhook's attachments[0]).
func (s *IncomingWebhookService) AgentLayout(ctx context.Context, layout AgentLayout) (AgentLayout, error) {
	if err := agentBlockRefusal("blocks", layout.Blocks); err != nil {
		return AgentLayout{}, err
	}
	if err := ValidateAttachmentCount(len(layout.Cards)); err != nil {
		return AgentLayout{}, invalidBlocks("cards: at most %d per message", MaxAttachmentsPerMessage)
	}
	refs := s.newRefs()
	cards := make([]model.MessageAttachment, len(layout.Cards))
	for i, c := range layout.Cards {
		at := fmt.Sprintf("cards[%d]", i)
		if c.AuthorIcon != "" || c.ImageURL != "" || c.ThumbURL != "" || c.FooterIcon != "" {
			return AgentLayout{}, invalidBlocks("%s: agents can't put images on cards (author_icon, image_url, thumb_url, footer_icon); attach the file instead", at)
		}
		if err := agentBlockRefusal(at+".blocks", c.Blocks); err != nil {
			return AgentLayout{}, err
		}
		cards[i] = refs.sanitizeAttachment(ctx, c)
		cards[i].Rich = true
	}
	if hasAppButtons(layout.Blocks, cards) {
		return AgentLayout{}, invalidBlocks("blocks: an agent's buttons can only open a link (url) or be a built-in action (ex_action ack or vote)")
	}
	blocks, err := s.blockNormalizer(ctx, refs).normalizeMessage(ctx, layout.Blocks, cards)
	if err != nil {
		return AgentLayout{}, asAgentCards(err)
	}
	return AgentLayout{Blocks: blocks, Cards: cards}, nil
}

// asAgentCards words a card refusal for an agent: the checks it shares with
// webhooks name a webhook's attachments, which an agent calls cards.
func asAgentCards(err error) error {
	var r *apperr.Rejection
	if errors.As(err, &r) {
		return &apperr.Rejection{Kind: r.Kind, Message: strings.ReplaceAll(r.Message, "attachments[", "cards[")}
	}
	return err
}

// agentBlockRefusal names the first part of blocks an agent may not post.
func agentBlockRefusal(where string, blocks model.Blocks) error {
	for i, b := range blocks {
		at := fmt.Sprintf("%s[%d]", where, i)
		if b.Type == model.BlockImage {
			return invalidBlocks("%s: agents can't post image blocks; attach the file instead", at)
		}
		elements := b.Elements
		if b.Accessory != nil {
			elements = append([]model.BlockElement{*b.Accessory}, elements...)
		}
		for _, e := range elements {
			if e.Type == model.ElementImage {
				return invalidBlocks("%s: agents can't post images in blocks; attach the file instead", at)
			}
			if len(e.AllowedUsers) > 0 {
				return invalidBlocks("%s: allowed_users isn't available to agents", at)
			}
		}
		if err := agentBlockRefusal(at+".blocks", b.Blocks); err != nil {
			return err
		}
	}
	return nil
}

// maxAgentLeadChars bounds the text an agent sends next to blocks: it opens
// the layout as a section, which holds this much.
const maxAgentLeadChars = maxSectionChars

// agentContent is an agent post's stored text and layout. With blocks, the
// agent's text, if any, opens them as a markdown section and stays the
// message's body (its mentions alert and hand the turn on as in any agent
// post); with no text, the blocks' own text is the body notifications and
// search use. With cards alone, the text is required: it is drawn above them
// as a webhook's text is, and it is what notifications show.
func (s *MessageService) agentContent(ctx context.Context, body string, layout AgentLayout) (string, AgentLayout, error) {
	if layout.Empty() {
		return body, AgentLayout{}, nil
	}
	if s.agentLayout == nil {
		return "", AgentLayout{}, invalidBlocks("blocks and cards aren't available here; send markdown text instead")
	}
	body = strings.TrimSpace(body)
	switch {
	case len(layout.Blocks) > 0:
		if utf8.RuneCountInString(body) > maxAgentLeadChars {
			return "", AgentLayout{}, invalidBlocks("with blocks, the text can be at most %d characters; move the rest into the blocks", maxAgentLeadChars)
		}
		if body != "" {
			lead := model.Block{Type: model.BlockSection, Text: &model.TextObject{Type: model.TextMarkdown, Text: body}}
			layout.Blocks = append(model.Blocks{lead}, layout.Blocks...)
		}
	case body == "":
		return "", AgentLayout{}, invalidBlocks("cards need a short text with them: the line above the cards, which notifications show")
	}
	out, err := s.agentLayout.AgentLayout(ctx, layout)
	if err != nil {
		return "", AgentLayout{}, err
	}
	if out.Empty() {
		return "", AgentLayout{}, invalidBlocks("blocks: none of them is a kind ex draws")
	}
	if body == "" {
		body = blocksFallbackText(out.Blocks, out.Cards)
	}
	return body, out, nil
}

// SendAsAgentRunLayout is SendAsAgentRun with blocks and cards
// (agentContent).
func (s *MessageService) SendAsAgentRunLayout(ctx context.Context, agentID, invokerID, parentID, parentType, body, parentMessageID, runID string, layout AgentLayout, attachmentIDs ...string) (*model.Message, error) {
	if layout.Empty() {
		return s.SendAsAgentRun(ctx, agentID, invokerID, parentID, parentType, body, parentMessageID, runID, attachmentIDs...)
	}
	body, out, err := s.agentContent(ctx, body, layout)
	if err != nil {
		return nil, err
	}
	return s.sendRun(ctx, agentID, invokerID, parentID, parentType, body, parentMessageID, false, runID, out, attachmentIDs...)
}

// ErrNotAgentsMessage refuses an agent's update of a message that isn't its
// own post for the same person.
var ErrNotAgentsMessage = errors.New("not the agent's message")

// UpdateAsAgent replaces the text, blocks and cards of one of the agent's own posts
// for invokerID: a status card that fills in as the work goes. It changes the
// message the way an app's messages.update does: live for everyone, no
// "edited" label, nobody notified again (a mention added here alerts no one;
// to reach someone, post). Files stay; tallies stay for buttons still there.
func (s *MessageService) UpdateAsAgent(ctx context.Context, agentID, invokerID, parentID, parentType, msgID, body string, layout AgentLayout) (*model.Message, error) {
	if err := s.checkWriteAccess(ctx, invokerID, parentID, parentType); err != nil {
		return nil, err
	}
	if strings.TrimSpace(body) == "" && layout.Empty() {
		return nil, apperr.Invalid("message: body, blocks or cards required")
	}
	body, out, err := s.agentContent(ctx, body, layout)
	if err != nil {
		return nil, err
	}
	if err := ValidateMessageBody(body); err != nil {
		return nil, err
	}
	for attempt := 1; ; attempt++ {
		stored, err := s.messages.GetMessage(ctx, parentID, msgID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, apperr.NotFound("message not found")
		}
		if err != nil {
			return nil, fmt.Errorf("message: get: %w", err)
		}
		if stored.Deleted {
			return nil, apperr.NotFound("message not found")
		}
		if stored.AuthorID != agentID || stored.AgentInvokerID != invokerID {
			return nil, apperr.Reject(ErrNotAgentsMessage, "you can only update messages you posted for the same person")
		}
		msg := withOwnTallies(stored)
		msg.Body, msg.Blocks, msg.MessageAttachments = body, out.Blocks, out.Cards
		kept := msg.ActionTallies[:0]
		for _, t := range msg.ActionTallies {
			if _, ok := ButtonAt(msg, t.BlockID, t.ActionID); ok {
				kept = append(kept, t)
			}
		}
		msg.ActionTallies = kept
		if len(kept) == 0 {
			msg.ActionTallies = nil
		}
		prev := msg.Version
		msg.Version = prev + 1
		err = s.messages.UpdateMessageIfVersion(ctx, msg, prev)
		if errors.Is(err, store.ErrVersionConflict) && attempt < actionAttempts {
			continue
		}
		if errors.Is(err, store.ErrVersionConflict) {
			return nil, apperr.Conflict("the message changed meanwhile, try again")
		}
		if err != nil {
			return nil, fmt.Errorf("message: update: %w", err)
		}
		s.attachRendered(ctx, msg)
		s.publishEvent(ctx, parentID, parentType, events.EventMessageEdited, msg)
		s.indexMessage(ctx, msg, parentType)
		if s.activity != nil && msg.Body != stored.Body {
			s.activity.MessageEdited(ctx, msg, parentType)
		}
		return msg, nil
	}
}
