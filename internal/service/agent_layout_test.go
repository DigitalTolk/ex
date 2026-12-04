package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/DigitalTolk/ex/internal/apperr"
	"github.com/DigitalTolk/ex/internal/events"
	"github.com/DigitalTolk/ex/internal/model"
)

// layoutChecker is the agent layout checker production wires: the rich
// webhooks' rules with the agent limits on top.
func layoutChecker() *IncomingWebhookService {
	return NewIncomingWebhookService(nil, nil, nil, nil, "")
}

// layoutFixture is a message service with the agent layout checker wired and
// the invoker (u-alice) a member of ch1, where the agent (u-gg) posts for her.
func layoutFixture(t *testing.T) (*MessageService, *mockMessageStore, *mockPublisher) {
	t.Helper()
	svc, messages, memberships, _, publisher := setupMessageService()
	grantChannelMember(memberships, "ch1", "u-alice")
	svc.SetAgentLayout(layoutChecker())
	return svc, messages, publisher
}

// wantInvalidBlocks asserts an invalid_blocks refusal naming want.
func wantInvalidBlocks(t *testing.T, err error, want string) {
	t.Helper()
	if !errors.Is(err, ErrInvalidBlocks) || !strings.Contains(err.Error(), want) {
		t.Fatalf("want invalid_blocks naming %q, got %v", want, err)
	}
}

func voteBtn(id string) model.BlockElement {
	b := btn(id, id)
	b.ExAction = model.ExActionVote
	return b
}

func TestAgentLayout_Empty(t *testing.T) {
	if !(AgentLayout{}).Empty() {
		t.Fatal("no blocks and no cards is a plain post")
	}
	if (AgentLayout{Blocks: model.Blocks{{Type: model.BlockDivider}}}).Empty() {
		t.Fatal("blocks are a layout")
	}
	if (AgentLayout{Cards: []model.MessageAttachment{{Title: "t"}}}).Empty() {
		t.Fatal("cards are a layout")
	}
}

func TestIncomingWebhookAgentLayout_Refusals(t *testing.T) {
	ctx := context.Background()
	img := model.BlockElement{Type: model.ElementImage}
	only := voteBtn("mine")
	only.AllowedUsers = []string{"u-1"}
	app := btn("app", "Ask the app")
	tooMany := make([]model.MessageAttachment, MaxAttachmentsPerMessage+1)
	cases := []struct {
		name   string
		layout AgentLayout
		want   string
	}{
		{"image block", AgentLayout{Blocks: model.Blocks{{Type: model.BlockImage}}},
			"blocks[0]: agents can't post image blocks; attach the file instead"},
		{"image accessory", AgentLayout{Blocks: model.Blocks{{Type: model.BlockSection, Text: plain("x"), Accessory: &img}}},
			"blocks[0]: agents can't post images in blocks"},
		{"image element", AgentLayout{Blocks: model.Blocks{{Type: model.BlockDivider}, {Type: model.BlockContext, Elements: []model.BlockElement{img}}}},
			"blocks[1]: agents can't post images in blocks"},
		{"allowed_users", AgentLayout{Blocks: model.Blocks{{Type: model.BlockActions, Elements: []model.BlockElement{only}}}},
			"blocks[0]: allowed_users isn't available to agents"},
		{"image nested in a toggle", AgentLayout{Blocks: model.Blocks{{Type: model.BlockToggle, Blocks: model.Blocks{{Type: model.BlockImage}}}}},
			"blocks[0].blocks[0]: agents can't post image blocks"},
		{"too many cards", AgentLayout{Cards: tooMany},
			fmt.Sprintf("cards: at most %d per message", MaxAttachmentsPerMessage)},
		{"card author icon", AgentLayout{Cards: []model.MessageAttachment{{AuthorIcon: "https://x.test/a.png"}}},
			"cards[0]: agents can't put images on cards (author_icon, image_url, thumb_url, footer_icon)"},
		{"card image", AgentLayout{Cards: []model.MessageAttachment{{Title: "ok"}, {ImageURL: "https://x.test/a.png"}}},
			"cards[1]: agents can't put images on cards"},
		{"card thumb", AgentLayout{Cards: []model.MessageAttachment{{ThumbURL: "https://x.test/a.png"}}},
			"cards[0]: agents can't put images on cards"},
		{"card footer icon", AgentLayout{Cards: []model.MessageAttachment{{FooterIcon: "https://x.test/a.png"}}},
			"cards[0]: agents can't put images on cards"},
		{"image in a card's blocks", AgentLayout{Cards: []model.MessageAttachment{{Title: "ok"}, {Blocks: model.Blocks{{Type: model.BlockImage}}}}},
			"cards[1].blocks[0]: agents can't post image blocks"},
		{"app button", AgentLayout{Blocks: model.Blocks{{Type: model.BlockActions, Elements: []model.BlockElement{app}}}},
			"blocks: an agent's buttons can only open a link (url) or be a built-in action (ex_action ack or vote)"},
		{"app button in a card", AgentLayout{Cards: []model.MessageAttachment{{Blocks: model.Blocks{{Type: model.BlockActions, Elements: []model.BlockElement{app}}}}}},
			"blocks: an agent's buttons can only open a link (url)"},
		// The checks shared with webhooks name attachments[0]; an agent reads
		// its own field name.
		{"shared check names cards", AgentLayout{Cards: []model.MessageAttachment{{Title: "ok", Icon: "not an icon!"}}},
			"cards[0].icon"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := layoutChecker().AgentLayout(ctx, c.layout)
			wantInvalidBlocks(t, err, c.want)
			if strings.Contains(err.Error(), "attachments[") {
				t.Fatalf("an agent's refusal must name cards, got %v", err)
			}
			if !got.Empty() {
				t.Fatalf("a refusal returns no layout: %+v", got)
			}
		})
	}
}

func TestIncomingWebhookAgentLayout_SanitizesCardsAndKeepsLinksAndBuiltIns(t *testing.T) {
	link := btn("open", "Open")
	link.URL = "https://ci.example.com/run/1"
	ack := btn("ack", "Acknowledge")
	ack.ExAction = model.ExActionAck
	out, err := layoutChecker().AgentLayout(context.Background(), AgentLayout{
		Blocks: model.Blocks{
			{Type: model.BlockHeader, Text: plain("Deploy")},
			{Type: model.BlockActions, Elements: []model.BlockElement{link, ack}},
		},
		Cards: []model.MessageAttachment{{
			Color: "green", Title: "Smoke tests", TitleLink: "javascript:alert(1)",
			AuthorName: "CI", AuthorLink: "data:text/html,boom",
			Badge:  &model.BlockBadge{Text: "Passed", Color: "green"},
			Blocks: model.Blocks{{Type: model.BlockSection, Text: md("**2/2**")}},
		}, {Title: "Docs", TitleLink: "https://docs.example.com"}},
	})
	if err != nil {
		t.Fatalf("AgentLayout: %v", err)
	}
	if len(out.Blocks) != 2 || out.Blocks[0].BlockID == "" || out.Blocks[1].Elements[0].URL != link.URL {
		t.Fatalf("blocks not normalized: %#v", out.Blocks)
	}
	if len(out.Cards) != 2 {
		t.Fatalf("cards = %#v", out.Cards)
	}
	c := out.Cards[0]
	if !c.Rich || c.TitleLink != "" || c.AuthorLink != "" || c.Badge == nil || c.Badge.Text != "Passed" {
		t.Fatalf("card not sanitized as a rich card: %#v", c)
	}
	if c.Blocks[0].Text.Type != model.TextMarkdown || c.Blocks[0].BlockID == "" {
		t.Fatalf("card blocks not normalized: %#v", c.Blocks)
	}
	if d := out.Cards[1]; !d.Rich || d.TitleLink != "https://docs.example.com" {
		t.Fatalf("a safe link must stay: %#v", d)
	}
}

func TestAsAgentCards_LeavesOtherErrorsAlone(t *testing.T) {
	plainErr := errors.New("attachments[0] broke")
	if got := asAgentCards(plainErr); got != plainErr {
		t.Fatalf("a non-refusal error must pass through unchanged, got %v", got)
	}
	got := asAgentCards(invalidBlocks("attachments[2].blocks[0]: bad"))
	var r *apperr.Rejection
	if !errors.As(got, &r) || r.Message != "cards[2].blocks[0]: bad" || !errors.Is(got, ErrInvalidBlocks) {
		t.Fatalf("refusal not reworded for an agent: %#v", got)
	}
}

// stubLayoutChecker answers every check with a fixed result.
type stubLayoutChecker struct {
	out AgentLayout
	err error
}

func (c stubLayoutChecker) AgentLayout(context.Context, AgentLayout) (AgentLayout, error) {
	return c.out, c.err
}

func TestAgentContent(t *testing.T) {
	ctx := context.Background()
	divider := model.Blocks{{Type: model.BlockDivider}}
	card := []model.MessageAttachment{{Title: "Smoke tests", Color: "green"}}

	t.Run("a plain post keeps its text as sent", func(t *testing.T) {
		svc, _, _ := layoutFixture(t)
		body, out, err := svc.agentContent(ctx, "  hi  ", AgentLayout{})
		if err != nil || body != "  hi  " || !out.Empty() {
			t.Fatalf("plain: %q %+v %v", body, out, err)
		}
	})
	t.Run("no checker wired refuses a layout", func(t *testing.T) {
		svc, _, _, _, _ := setupMessageService()
		_, _, err := svc.agentContent(ctx, "hi", AgentLayout{Blocks: divider})
		wantInvalidBlocks(t, err, "blocks and cards aren't available here; send markdown text instead")
	})
	t.Run("text next to blocks is capped", func(t *testing.T) {
		svc, _, _ := layoutFixture(t)
		_, _, err := svc.agentContent(ctx, strings.Repeat("é", maxAgentLeadChars+1), AgentLayout{Blocks: divider})
		wantInvalidBlocks(t, err, fmt.Sprintf("with blocks, the text can be at most %d characters", maxAgentLeadChars))
	})
	t.Run("text opens the blocks as a markdown section and stays the body", func(t *testing.T) {
		svc, _, _ := layoutFixture(t)
		body, out, err := svc.agentContent(ctx, "  Deploy **done**  ", AgentLayout{Blocks: divider})
		if err != nil || body != "Deploy **done**" {
			t.Fatalf("body = %q, %v", body, err)
		}
		if len(out.Blocks) != 2 || out.Blocks[0].Type != model.BlockSection || out.Blocks[0].Text.Text != "Deploy **done**" ||
			out.Blocks[0].Text.Type != model.TextMarkdown || out.Blocks[1].Type != model.BlockDivider {
			t.Fatalf("lead section missing: %#v", out.Blocks)
		}
	})
	t.Run("blocks alone take their own text as the body", func(t *testing.T) {
		svc, _, _ := layoutFixture(t)
		body, out, err := svc.agentContent(ctx, " ", AgentLayout{Blocks: model.Blocks{{Type: model.BlockHeader, Text: plain("Weekly report")}}})
		if err != nil || body != "Weekly report" || len(out.Blocks) != 1 {
			t.Fatalf("fallback: %q %#v %v", body, out.Blocks, err)
		}
	})
	t.Run("cards alone need text", func(t *testing.T) {
		svc, _, _ := layoutFixture(t)
		_, _, err := svc.agentContent(ctx, "  ", AgentLayout{Cards: card})
		wantInvalidBlocks(t, err, "cards need a short text with them")
	})
	t.Run("cards with text", func(t *testing.T) {
		svc, _, _ := layoutFixture(t)
		body, out, err := svc.agentContent(ctx, "Tests finished", AgentLayout{Cards: card})
		if err != nil || body != "Tests finished" || len(out.Cards) != 1 || !out.Cards[0].Rich || len(out.Blocks) != 0 {
			t.Fatalf("cards: %q %+v %v", body, out, err)
		}
	})
	t.Run("a checker refusal stops the post", func(t *testing.T) {
		svc, _, _ := layoutFixture(t)
		boom := errors.New("checker down")
		svc.SetAgentLayout(stubLayoutChecker{err: boom})
		if _, _, err := svc.agentContent(ctx, "x", AgentLayout{Blocks: divider}); !errors.Is(err, boom) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("blocks of no kind ex draws are refused", func(t *testing.T) {
		svc, _, _ := layoutFixture(t)
		_, _, err := svc.agentContent(ctx, "", AgentLayout{Blocks: model.Blocks{{Type: "hologram"}}})
		wantInvalidBlocks(t, err, "blocks: none of them is a kind ex draws")
	})
}

func TestSendAsAgentRunLayout(t *testing.T) {
	ctx := context.Background()
	t.Run("a plain post is SendAsAgentRun", func(t *testing.T) {
		svc, messages, _ := layoutFixture(t)
		msg, err := svc.SendAsAgentRunLayout(ctx, "u-gg", "u-alice", "ch1", ParentChannel, "hello", "", "run-1", AgentLayout{})
		if err != nil {
			t.Fatalf("send: %v", err)
		}
		stored := messages.messages["ch1#"+msg.ID]
		if stored.Body != "hello" || stored.AuthorID != "u-gg" || stored.AgentInvokerID != "u-alice" || stored.AgentRunID != "run-1" ||
			stored.Blocks != nil || stored.MessageAttachments != nil {
			t.Fatalf("stored = %#v", stored)
		}
	})
	t.Run("a refused layout posts nothing", func(t *testing.T) {
		svc, messages, _ := layoutFixture(t)
		_, err := svc.SendAsAgentRunLayout(ctx, "u-gg", "u-alice", "ch1", ParentChannel, "", "", "run-1",
			AgentLayout{Cards: []model.MessageAttachment{{Title: "x"}}})
		wantInvalidBlocks(t, err, "cards need a short text")
		if len(messages.messages) != 0 {
			t.Fatalf("a refused post was stored: %#v", messages.messages)
		}
	})
	// The flow an agent's post_message with cards takes: the stored message
	// carries the checked blocks and the cards, drawn as rich cards, with
	// unsafe links dropped.
	t.Run("an agent's cards are stored as rich cards with safe links", func(t *testing.T) {
		svc, messages, publisher := layoutFixture(t)
		msg, err := svc.SendAsAgentRunLayout(ctx, "u-gg", "u-alice", "ch1", ParentChannel, "Smoke tests finished", "", "run-1", AgentLayout{
			Blocks: model.Blocks{{Type: model.BlockHeader, Text: plain("Release 1.2")}},
			Cards: []model.MessageAttachment{{
				Color: "green", Title: "Smoke tests", TitleLink: "javascript:alert(1)", TitleMeta: "2 of 2",
				AuthorName: "CI", AuthorLink: "https://ci.example.com",
				Badge:  &model.BlockBadge{Text: "Passed", Color: "green"},
				Fields: []model.MessageAttachmentField{{Title: "Branch", Value: "main", Short: true}},
			}},
		})
		if err != nil {
			t.Fatalf("send: %v", err)
		}
		stored := messages.messages["ch1#"+msg.ID]
		if stored.Body != "Smoke tests finished" || stored.AgentRunID != "run-1" {
			t.Fatalf("stored = %#v", stored)
		}
		if len(stored.Blocks) != 2 || stored.Blocks[0].Text.Text != "Smoke tests finished" || stored.Blocks[1].Type != model.BlockHeader {
			t.Fatalf("blocks = %#v", stored.Blocks)
		}
		if len(stored.MessageAttachments) != 1 {
			t.Fatalf("cards = %#v", stored.MessageAttachments)
		}
		c := stored.MessageAttachments[0]
		if !c.Rich || c.TitleLink != "" || c.AuthorLink != "https://ci.example.com" || c.Badge.Text != "Passed" || c.Fields[0].Value != "main" {
			t.Fatalf("card = %#v", c)
		}
		if len(publisher.published) == 0 {
			t.Fatal("the post was never broadcast")
		}
	})
}

// agentCardMessage is one of u-gg's posts for u-alice: a checklist-style card
// with two vote buttons, both of which have votes.
func agentCardMessage() *model.Message {
	return &model.Message{
		ID: "m1", ParentID: "ch1", AuthorID: "u-gg", AgentInvokerID: "u-alice", Body: "Deploying", Version: 3,
		Blocks: model.Blocks{{Type: model.BlockActions, BlockID: "row", Elements: []model.BlockElement{voteBtn("keep"), voteBtn("drop")}}},
		ActionTallies: []model.ActionTally{
			{BlockID: "row", ActionID: "keep", UserIDs: []string{"u-bob"}},
			{BlockID: "row", ActionID: "drop", UserIDs: []string{"u-bob", "u-carol"}},
		},
		AttachmentIDs: []string{"f1"},
	}
}

func TestUpdateAsAgent(t *testing.T) {
	ctx := context.Background()
	update := func(svc *MessageService, agentID, invokerID, body string, layout AgentLayout) (*model.Message, error) {
		return svc.UpdateAsAgent(ctx, agentID, invokerID, "ch1", ParentChannel, "m1", body, layout)
	}

	t.Run("replaces text, blocks and cards in place, keeping tallies only for surviving buttons", func(t *testing.T) {
		svc, messages, publisher := layoutFixture(t)
		activity := &activityHooks{}
		svc.SetActivityRecorder(activity)
		messages.messages["ch1#m1"] = agentCardMessage()
		msg, err := update(svc, "u-gg", "u-alice", "Deployed", AgentLayout{
			Blocks: model.Blocks{{Type: model.BlockActions, BlockID: "row", Elements: []model.BlockElement{voteBtn("keep")}}},
			Cards:  []model.MessageAttachment{{Title: "Deploy", Color: "green", TitleLink: "javascript:x"}},
		})
		if err != nil {
			t.Fatalf("update: %v", err)
		}
		stored := messages.messages["ch1#m1"]
		if stored.Body != "Deployed" || stored.Version != 4 || msg.Version != 4 || stored.EditedAt != nil {
			t.Fatalf("stored = %#v", stored)
		}
		if len(stored.Blocks) != 2 || stored.Blocks[0].Text.Text != "Deployed" || stored.Blocks[1].BlockID != "row" {
			t.Fatalf("blocks = %#v", stored.Blocks)
		}
		if len(stored.MessageAttachments) != 1 || !stored.MessageAttachments[0].Rich || stored.MessageAttachments[0].TitleLink != "" {
			t.Fatalf("cards = %#v", stored.MessageAttachments)
		}
		if len(stored.ActionTallies) != 1 || stored.ActionTallies[0].ActionID != "keep" || stored.ActionTallies[0].UserIDs[0] != "u-bob" {
			t.Fatalf("tallies = %#v", stored.ActionTallies)
		}
		if len(stored.AttachmentIDs) != 1 || stored.AttachmentIDs[0] != "f1" {
			t.Fatalf("files must stay: %#v", stored.AttachmentIDs)
		}
		if n := len(publisher.published); n == 0 || publisher.published[n-1].event.Type != events.EventMessageEdited {
			t.Fatalf("no message.edited broadcast: %+v", publisher.published)
		}
		if len(activity.edited) != 1 {
			t.Fatalf("activity told %d times, want 1", len(activity.edited))
		}
		// The same text again: Activity is not told about an edit.
		if _, err := update(svc, "u-gg", "u-alice", "Deployed", AgentLayout{}); err != nil {
			t.Fatalf("second update: %v", err)
		}
		if len(activity.edited) != 1 {
			t.Fatalf("an unchanged body must not reach Activity, told %d times", len(activity.edited))
		}
		if stored := messages.messages["ch1#m1"]; stored.ActionTallies != nil || stored.Blocks != nil || stored.MessageAttachments != nil {
			t.Fatalf("a text-only update clears the layout and its tallies: %#v", stored)
		}
	})
	t.Run("refuses another agent's message", func(t *testing.T) {
		svc, messages, _ := layoutFixture(t)
		messages.messages["ch1#m1"] = agentCardMessage()
		_, err := update(svc, "u-qib", "u-alice", "mine now", AgentLayout{})
		if !errors.Is(err, ErrNotAgentsMessage) || !strings.Contains(err.Error(), "you can only update messages you posted for the same person") {
			t.Fatalf("err = %v", err)
		}
		if messages.messages["ch1#m1"].Body != "Deploying" {
			t.Fatal("a refused update changed the message")
		}
	})
	t.Run("refuses the agent's message for another invoker", func(t *testing.T) {
		svc, messages, memberships, _, _ := setupMessageService()
		svc.SetAgentLayout(layoutChecker())
		grantChannelMember(memberships, "ch1", "u-bob")
		messages.messages["ch1#m1"] = agentCardMessage()
		if _, err := update(svc, "u-gg", "u-bob", "hijack", AgentLayout{}); !errors.Is(err, ErrNotAgentsMessage) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("the invoker must still be able to write there", func(t *testing.T) {
		svc, messages, _ := layoutFixture(t)
		messages.messages["ch1#m1"] = agentCardMessage()
		if _, err := update(svc, "u-gg", "u-stranger", "x", AgentLayout{}); !errors.Is(err, ErrForbidden) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("needs a body, blocks or cards", func(t *testing.T) {
		svc, _, _ := layoutFixture(t)
		_, err := update(svc, "u-gg", "u-alice", "  ", AgentLayout{})
		if !errors.Is(err, apperr.ErrValidation) || !strings.Contains(err.Error(), "body, blocks or cards required") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("a refused layout changes nothing", func(t *testing.T) {
		svc, messages, _ := layoutFixture(t)
		messages.messages["ch1#m1"] = agentCardMessage()
		_, err := update(svc, "u-gg", "u-alice", "x", AgentLayout{Blocks: model.Blocks{{Type: model.BlockImage}}})
		wantInvalidBlocks(t, err, "agents can't post image blocks")
		if messages.messages["ch1#m1"].Version != 3 {
			t.Fatal("a refused update was written")
		}
	})
	t.Run("an overlong body is refused", func(t *testing.T) {
		svc, _, _ := layoutFixture(t)
		_, err := update(svc, "u-gg", "u-alice", strings.Repeat("a", MaxMessageBodyChars+1), AgentLayout{})
		if !errors.Is(err, ErrMessageTooLong) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("a missing or deleted message is not found", func(t *testing.T) {
		svc, messages, _ := layoutFixture(t)
		if _, err := update(svc, "u-gg", "u-alice", "x", AgentLayout{}); !errors.Is(err, apperr.ErrNotFound) {
			t.Fatalf("missing: %v", err)
		}
		gone := agentCardMessage()
		gone.Deleted = true
		messages.messages["ch1#m1"] = gone
		if _, err := update(svc, "u-gg", "u-alice", "x", AgentLayout{}); !errors.Is(err, apperr.ErrNotFound) {
			t.Fatalf("deleted: %v", err)
		}
	})
	t.Run("a read failure fails the update", func(t *testing.T) {
		svc, messages, _ := layoutFixture(t)
		messages.getErr = errors.New("dynamo down")
		_, err := update(svc, "u-gg", "u-alice", "x", AgentLayout{})
		if err == nil || !strings.Contains(err.Error(), "message: get: dynamo down") || errors.Is(err, apperr.ErrNotFound) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("a lost race is retried", func(t *testing.T) {
		svc, messages, _ := layoutFixture(t)
		messages.messages["ch1#m1"] = agentCardMessage()
		messages.forcedConflicts = actionAttempts - 1
		if _, err := update(svc, "u-gg", "u-alice", "won", AgentLayout{}); err != nil {
			t.Fatalf("update after %d lost races: %v", actionAttempts-1, err)
		}
		if messages.messages["ch1#m1"].Body != "won" {
			t.Fatal("retried update not stored")
		}
	})
	t.Run("losing every race is a conflict", func(t *testing.T) {
		svc, messages, _ := layoutFixture(t)
		messages.messages["ch1#m1"] = agentCardMessage()
		messages.forcedConflicts = actionAttempts
		_, err := update(svc, "u-gg", "u-alice", "lost", AgentLayout{})
		if !errors.Is(err, apperr.ErrConflict) || !strings.Contains(err.Error(), "the message changed meanwhile") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("a write failure fails the update", func(t *testing.T) {
		svc, messages, publisher := layoutFixture(t)
		messages.messages["ch1#m1"] = agentCardMessage()
		messages.updateErr = errors.New("dynamo down")
		_, err := update(svc, "u-gg", "u-alice", "x", AgentLayout{})
		if err == nil || !strings.Contains(err.Error(), "message: update: dynamo down") {
			t.Fatalf("err = %v", err)
		}
		if len(publisher.published) != 0 {
			t.Fatal("a failed update was broadcast")
		}
	})
}
