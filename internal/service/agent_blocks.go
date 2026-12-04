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

// AgentBlockChecker normalizes the blocks an agent posts
// (IncomingWebhookService.AgentBlocks).
type AgentBlockChecker interface {
	AgentBlocks(ctx context.Context, blocks model.Blocks) (model.Blocks, error)
}

// SetAgentBlocks wires the checker for agents' blocks.
func (s *MessageService) SetAgentBlocks(c AgentBlockChecker) { s.agentBlocks = c }

// AgentBlocks checks an agent's blocks with the rich webhooks' rules, minus
// what an agent can't back: no button or picker that calls an app (an agent
// has none to receive the click), no image (ex would fetch whatever URL a
// prompt put there; agents attach files instead) and no allowed_users.
// Links and the built-in actions (ack, vote) stay.
func (s *IncomingWebhookService) AgentBlocks(ctx context.Context, blocks model.Blocks) (model.Blocks, error) {
	if err := agentBlockRefusal("blocks", blocks); err != nil {
		return nil, err
	}
	if hasAppButtons(blocks, nil) {
		return nil, invalidBlocks("blocks: an agent's buttons can only open a link (url) or be a built-in action (ex_action ack or vote)")
	}
	refs := s.newRefs()
	return s.blockNormalizer(ctx, refs).normalizeMessage(ctx, blocks, nil)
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

// agentContent is an agent post's stored text and layout. The agent's text,
// if any, opens the layout as a markdown section and stays the message's body
// (its mentions alert and hand the turn on as in any agent post); with no
// text, the blocks' own text is the body notifications and search use.
func (s *MessageService) agentContent(ctx context.Context, body string, blocks model.Blocks) (string, model.Blocks, error) {
	if len(blocks) == 0 {
		return body, nil, nil
	}
	if s.agentBlocks == nil {
		return "", nil, invalidBlocks("blocks aren't available here; send markdown text instead")
	}
	body = strings.TrimSpace(body)
	if utf8.RuneCountInString(body) > maxAgentLeadChars {
		return "", nil, invalidBlocks("with blocks, the text can be at most %d characters; move the rest into the blocks", maxAgentLeadChars)
	}
	if body != "" {
		lead := model.Block{Type: model.BlockSection, Text: &model.TextObject{Type: model.TextMarkdown, Text: body}}
		blocks = append(model.Blocks{lead}, blocks...)
	}
	out, err := s.agentBlocks.AgentBlocks(ctx, blocks)
	if err != nil {
		return "", nil, err
	}
	if len(out) == 0 {
		return "", nil, invalidBlocks("blocks: none of them is a kind ex draws")
	}
	if body == "" {
		body = blocksFallbackText(out, nil)
	}
	return body, out, nil
}

// SendAsAgentRunBlocks is SendAsAgentRun with a layout (agentContent).
func (s *MessageService) SendAsAgentRunBlocks(ctx context.Context, agentID, invokerID, parentID, parentType, body, parentMessageID, runID string, blocks model.Blocks, attachmentIDs ...string) (*model.Message, error) {
	if len(blocks) == 0 {
		return s.SendAsAgentRun(ctx, agentID, invokerID, parentID, parentType, body, parentMessageID, runID, attachmentIDs...)
	}
	body, out, err := s.agentContent(ctx, body, blocks)
	if err != nil {
		return nil, err
	}
	return s.sendRun(ctx, agentID, invokerID, parentID, parentType, body, parentMessageID, false, runID, out, attachmentIDs...)
}

// ErrNotAgentsMessage refuses an agent's update of a message that isn't its
// own post for the same person.
var ErrNotAgentsMessage = errors.New("not the agent's message")

// UpdateAsAgent replaces the text and layout of one of the agent's own posts
// for invokerID: a status card that fills in as the work goes. It changes the
// message the way an app's messages.update does: live for everyone, no
// "edited" label, nobody notified again (a mention added here alerts no one;
// to reach someone, post). Files stay; tallies stay for buttons still there.
func (s *MessageService) UpdateAsAgent(ctx context.Context, agentID, invokerID, parentID, parentType, msgID, body string, blocks model.Blocks) (*model.Message, error) {
	if err := s.checkWriteAccess(ctx, invokerID, parentID, parentType); err != nil {
		return nil, err
	}
	if strings.TrimSpace(body) == "" && len(blocks) == 0 {
		return nil, apperr.Invalid("message: body or blocks required")
	}
	body, out, err := s.agentContent(ctx, body, blocks)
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
		msg.Body, msg.Blocks = body, out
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
