package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/service"
)

// cardsEnv is a workspace env whose message service checks agents' blocks
// and cards as production wires it (the rich webhooks' agent rules).
func cardsEnv(t *testing.T) *hwsCovEnv {
	t.Helper()
	env := newHwsCovEnv(t)
	env.h.messages.SetAgentLayout(service.NewIncomingWebhookService(nil, nil, nil, nil, ""))
	return env
}

// smokeCard is the card a test-runner agent posts: a green verdict with a
// badge, and a link a prompt could have turned into a script.
const smokeCard = `{"color":"green","title":"Smoke tests","title_link":"javascript:alert(1)","title_meta":"2 of 2",` +
	`"badge":{"text":"Passed","color":"green"},"fields":[{"title":"Branch","value":"main","short":true}]}`

// postedID reads the messageID a posting tool answered with.
func postedID(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var resp struct {
		MessageID string `json:"messageID"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp.MessageID == "" {
		t.Fatalf("no messageID in %s (%v)", rec.Body.String(), err)
	}
	return resp.MessageID
}

// storedMsg finds a stored message by id, wherever it was posted.
func (e *hwsCovEnv) storedMsg(t *testing.T, id string) *model.Message {
	t.Helper()
	for _, m := range e.msgs.messages {
		if m.ID == id {
			return m
		}
	}
	t.Fatalf("message %s not stored", id)
	return nil
}

// errorMessage is the message of a JSON error answer.
func errorMessage(t *testing.T, body []byte) string {
	t.Helper()
	var resp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("not an error answer: %s (%v)", body, err)
	}
	return resp.Error.Message
}

// The flow an agent's post_message with a card takes through the run API:
// the stored message carries the card as a rich card, its unsafe link
// dropped, under the agent's text.
func TestAgentCards_PostMessageStoresRichCards(t *testing.T) {
	env := cardsEnv(t)
	rec := env.do(t, env.h.PostMessage, http.MethodPost, "/", `{"body":"Smoke tests finished","cards":[`+smokeCard+`]}`, "", nil)
	hwsCovWant(t, rec, http.StatusOK, `"remainingPosts":4`)
	m := env.storedMsg(t, postedID(t, rec))
	if m.Body != "Smoke tests finished" || m.AuthorID != "hws-agent" || m.AgentInvokerID != "hws-inv" || m.ParentMessageID != "hws-m1" {
		t.Fatalf("stored = %#v", m)
	}
	if len(m.MessageAttachments) != 1 {
		t.Fatalf("cards = %#v", m.MessageAttachments)
	}
	c := m.MessageAttachments[0]
	if !c.Rich || c.TitleLink != "" || c.Badge == nil || c.Badge.Text != "Passed" || c.TitleMeta != "2 of 2" || !c.Fields[0].Short {
		t.Fatalf("card = %#v", c)
	}

	// Blocks alone post too: their own text becomes the body.
	rec = env.do(t, env.h.PostMessage, http.MethodPost, "/", `{"blocks":[{"type":"header","text":{"type":"plain_text","text":"Release 1.2"}}]}`, "", nil)
	hwsCovWant(t, rec, http.StatusOK, "")
	m = env.storedMsg(t, postedID(t, rec))
	if m.Body != "Release 1.2" || len(m.Blocks) != 1 || m.Blocks[0].Type != model.BlockHeader {
		t.Fatalf("blocks-only post = %#v", m)
	}

	// A refusal names the agent's field.
	rec = env.do(t, env.h.PostMessage, http.MethodPost, "/", `{"body":"x","cards":[{"image_url":"https://x.test/a.png"}]}`, "", nil)
	hwsCovWant(t, rec, http.StatusBadRequest, "cards[0]: agents can't put images on cards")
}

// A model that sends a card's badge as a string is told which key takes
// which type, so it can fix that one key and post again.
func TestAgentCards_WrongTypedArgumentsNameTheKey(t *testing.T) {
	env := cardsEnv(t)
	tools := []struct {
		name string
		h    http.HandlerFunc
		body string
	}{
		{"post_message", env.h.PostMessage, `{"body":"Tests","cards":[{"badge":"Passed"}]}`},
		{"post_to_channel", env.h.PostToChannel, `{"body":"Tests","cards":[{"badge":"Passed"}]}`},
		{"send_dm", env.h.SendDM, `{"userID":"hws-bob","body":"Tests","cards":[{"badge":"Passed"}]}`},
		{"notify_owner", env.h.NotifyOwner, `{"body":"Tests","cards":[{"badge":"Passed"}]}`},
		{"update_message", env.h.UpdateMessage, `{"body":"Tests","cards":[{"badge":"Passed"}]}`},
	}
	for _, tool := range tools {
		t.Run(tool.name, func(t *testing.T) {
			rec := env.do(t, tool.h, http.MethodPost, "/", tool.body, "hws-home", nil)
			hwsCovWant(t, rec, http.StatusBadRequest, "bad_request")
			// Go reports the path as cards.badge (1.26) or cards.0.badge
			// (1.27+); the rest is ours.
			msg := errorMessage(t, rec.Body.Bytes())
			if !strings.HasPrefix(msg, "cards.") || !strings.HasSuffix(msg, "badge must be an object, not a string") {
				t.Fatalf("message = %q", msg)
			}
		})
	}
	for _, c := range []struct{ body, want string }{
		{`{"body":5}`, "body must be a string, not a number"},
		{`{"body":"x","blocks":{}}`, "blocks must be an array, not an object"},
		// Not a field: the whole input is the wrong shape, or not JSON.
		{`[1]`, "invalid JSON"},
		{`{"body":`, "invalid JSON"},
	} {
		rec := env.do(t, env.h.PostMessage, http.MethodPost, "/", c.body, "", nil)
		hwsCovWant(t, rec, http.StatusBadRequest, "")
		if got := errorMessage(t, rec.Body.Bytes()); got != c.want {
			t.Fatalf("%s: message = %q, want %q", c.body, got, c.want)
		}
	}
}

func TestAgentCards_JSONKind(t *testing.T) {
	for _, c := range []struct {
		v    any
		want string
	}{
		{model.BlockBadge{}, "an object"},
		{map[string]any{}, "an object"},
		{&model.BlockBadge{}, "an object"},
		{[]string{}, "an array"},
		{[2]int{}, "an array"},
		{true, "true or false"},
		{"", "a string"},
		{3, "a number"},
		{1.5, "a number"},
	} {
		if got := jsonKind(reflect.TypeOf(c.v)); got != c.want {
			t.Fatalf("jsonKind(%T) = %q, want %q", c.v, got, c.want)
		}
	}
}

func TestAgentCards_PostPreview(t *testing.T) {
	layout := service.AgentLayout{
		Blocks: model.Blocks{{Type: model.BlockHeader, Text: &model.TextObject{Type: model.TextPlain, Text: "Release\n1.2"}}},
		Cards:  []model.MessageAttachment{{Title: "Smoke tests", Text: "all   green"}},
	}
	if got := postPreview("  the text  ", layout); got != "  the text  " {
		t.Fatalf("text wins: %q", got)
	}
	if got := postPreview("   ", service.AgentLayout{}); got != "   " {
		t.Fatalf("no layout: %q", got)
	}
	got := postPreview(" ", layout)
	for _, want := range []string{"Release 1.2", "Smoke tests", "all green"} {
		if !strings.Contains(got, want) {
			t.Fatalf("preview %q missing %q", got, want)
		}
	}
	if strings.Contains(got, "\n") || strings.Contains(got, "  ") {
		t.Fatalf("preview must be one line: %q", got)
	}
}

func TestAgentCards_WorkspaceToolsCarryTheLayout(t *testing.T) {
	t.Run("post_to_channel", func(t *testing.T) {
		env := cardsEnv(t)
		rec := env.do(t, env.h.PostToChannel, http.MethodPost, "/", `{"body":"Deploy done","cards":[`+smokeCard+`]}`, "hws-home", nil)
		hwsCovWant(t, rec, http.StatusOK, `"remainingPosts":4`)
		m := env.storedMsg(t, postedID(t, rec))
		if len(m.MessageAttachments) != 1 || !m.MessageAttachments[0].Rich || m.MessageAttachments[0].TitleLink != "" {
			t.Fatalf("stored = %#v", m)
		}
		// Blocks alone pass the empty-post check.
		rec = env.do(t, env.h.PostToChannel, http.MethodPost, "/", `{"blocks":[{"type":"divider"},{"type":"header","text":{"type":"plain_text","text":"Report"}}]}`, "hws-home", nil)
		hwsCovWant(t, rec, http.StatusOK, "")
	})
	t.Run("send_dm", func(t *testing.T) {
		env := cardsEnv(t)
		rec := env.do(t, env.h.SendDM, http.MethodPost, "/", `{"userID":"hws-bob","body":"Your review","cards":[`+smokeCard+`]}`, "", nil)
		hwsCovWant(t, rec, http.StatusOK, "")
		m := env.storedMsg(t, postedID(t, rec))
		if len(m.MessageAttachments) != 1 || !m.MessageAttachments[0].Rich {
			t.Fatalf("stored = %#v", m)
		}
		rec = env.do(t, env.h.SendDM, http.MethodPost, "/", `{"userID":"hws-bob","blocks":[{"type":"header","text":{"type":"plain_text","text":"Hi"}}]}`, "", nil)
		hwsCovWant(t, rec, http.StatusOK, "")
	})
	t.Run("notify_owner", func(t *testing.T) {
		env := cardsEnv(t)
		rec := env.do(t, env.h.NotifyOwner, http.MethodPost, "/", `{"body":"Nightly run","cards":[`+smokeCard+`]}`, "", nil)
		hwsCovWant(t, rec, http.StatusOK, "Notified your creator via DM.")
		var found *model.Message
		for _, m := range env.msgs.messages {
			if m.Body == "Nightly run" {
				found = m
			}
		}
		if found == nil || len(found.MessageAttachments) != 1 || !found.MessageAttachments[0].Rich {
			t.Fatalf("owner DM = %#v", found)
		}
		rec = env.do(t, env.h.NotifyOwner, http.MethodPost, "/", `{"blocks":[{"type":"header","text":{"type":"plain_text","text":"Done"}}]}`, "", nil)
		hwsCovWant(t, rec, http.StatusOK, "")
	})
	// An approval card quotes the layout's text when the post has none.
	t.Run("gated posts quote their cards", func(t *testing.T) {
		for _, c := range []struct {
			name string
			h    func(*hwsCovEnv) http.HandlerFunc
			body string
		}{
			{"post_to_channel", func(e *hwsCovEnv) http.HandlerFunc { return e.h.PostToChannel }, `{"cards":[{"title":"Quarterly numbers"}]}`},
			{"send_dm", func(e *hwsCovEnv) http.HandlerFunc { return e.h.SendDM }, `{"userID":"hws-bob","cards":[{"title":"Quarterly numbers"}]}`},
		} {
			env := untrustedEnv(t)
			env.h.messages.SetAgentLayout(service.NewIncomingWebhookService(nil, nil, nil, nil, ""))
			rec := env.do(t, c.h(env), http.MethodPost, "/", c.body, "hws-home", nil)
			hwsCovWant(t, rec, http.StatusForbidden, "approval_required")
			if a := env.runs.approvals[env.run.ID]; len(a) != 1 || !strings.Contains(a[0].Summary, "Quarterly numbers") {
				t.Fatalf("%s: approval card = %+v", c.name, a)
			}
		}
	})
}

func TestAgentCards_UpdateMessage(t *testing.T) {
	// post puts a card in the run's thread and returns its id.
	post := func(t *testing.T, env *hwsCovEnv) string {
		t.Helper()
		rec := env.do(t, env.h.PostMessage, http.MethodPost, "/", `{"body":"Deploying","blocks":[{"type":"actions","block_id":"row","elements":[`+
			`{"type":"button","action_id":"keep","text":{"type":"plain_text","text":"Keep"},"ex_action":"vote"},`+
			`{"type":"button","action_id":"drop","text":{"type":"plain_text","text":"Drop"},"ex_action":"vote"}]}]}`, "", nil)
		hwsCovWant(t, rec, http.StatusOK, "")
		return postedID(t, rec)
	}
	patch := func(t *testing.T, env *hwsCovEnv, id, body string) *httptest.ResponseRecorder {
		t.Helper()
		return env.do(t, env.h.UpdateMessage, http.MethodPatch, "/", body, id, nil)
	}

	t.Run("replaces body, blocks and cards in place, keeping tallies of surviving buttons", func(t *testing.T) {
		env := cardsEnv(t)
		id := post(t, env)
		m := env.storedMsg(t, id)
		m.ActionTallies = []model.ActionTally{
			{BlockID: "row", ActionID: "keep", UserIDs: []string{"hws-bob"}},
			{BlockID: "row", ActionID: "drop", UserIDs: []string{"hws-inv"}},
		}
		rec := patch(t, env, "[m:"+id+"]", `{"body":"Deployed","blocks":[{"type":"actions","block_id":"row","elements":[`+
			`{"type":"button","action_id":"keep","text":{"type":"plain_text","text":"Keep"},"ex_action":"vote"}]}],"cards":[`+smokeCard+`]}`)
		hwsCovWant(t, rec, http.StatusOK, `"updated":true`)
		if got := postedID(t, rec); got != id {
			t.Fatalf("answered %s, want %s", got, id)
		}
		m = env.storedMsg(t, id)
		if m.Body != "Deployed" || m.Version != 1 || m.EditedAt != nil {
			t.Fatalf("stored = %#v", m)
		}
		if len(m.Blocks) != 2 || m.Blocks[0].Text.Text != "Deployed" || m.Blocks[1].BlockID != "row" || len(m.Blocks[1].Elements) != 1 {
			t.Fatalf("blocks = %#v", m.Blocks)
		}
		if len(m.MessageAttachments) != 1 || !m.MessageAttachments[0].Rich || m.MessageAttachments[0].TitleLink != "" {
			t.Fatalf("cards = %#v", m.MessageAttachments)
		}
		if len(m.ActionTallies) != 1 || m.ActionTallies[0].ActionID != "keep" {
			t.Fatalf("tallies = %#v", m.ActionTallies)
		}
		// It spent no post.
		if env.run.Spend.Posts != 1 {
			t.Fatalf("posts spent = %d, want 1", env.run.Spend.Posts)
		}
	})
	t.Run("refuses another agent's message", func(t *testing.T) {
		env := cardsEnv(t)
		rec := patch(t, env, "hws-m1", `{"body":"mine now"}`)
		hwsCovWant(t, rec, http.StatusForbidden, "not_your_message")
		if !strings.Contains(rec.Body.String(), "you can only update messages you posted for the same person") {
			t.Fatalf("body = %s", rec.Body.String())
		}
		if env.storedMsg(t, "hws-m1").Body != "root" {
			t.Fatal("a refused update changed the message")
		}
	})
	t.Run("refuses the agent's message for another invoker", func(t *testing.T) {
		env := cardsEnv(t)
		id := post(t, env)
		env.storedMsg(t, id).AgentInvokerID = "hws-bob"
		rec := patch(t, env, id, `{"body":"hijack"}`)
		hwsCovWant(t, rec, http.StatusForbidden, "not_your_message")
	})
	t.Run("an unknown run", func(t *testing.T) {
		env := cardsEnv(t)
		rec := env.do(t, env.h.UpdateMessage, http.MethodPatch, "/", `{"body":"x"}`, "m", env.ghost())
		hwsCovWant(t, rec, http.StatusNotFound, "not_found")
	})
	t.Run("needs a body, blocks or cards", func(t *testing.T) {
		env := cardsEnv(t)
		rec := patch(t, env, "m", `{"body":"  ","channelID":"x"}`)
		hwsCovWant(t, rec, http.StatusBadRequest, "body, blocks or cards required")
	})
	t.Run("a message in another channel", func(t *testing.T) {
		env := cardsEnv(t)
		env.chans.channels["hws-ops"] = &model.Channel{ID: "hws-ops", Name: "ops", Slug: "hws-ops", Type: model.ChannelTypePublic}
		if err := env.members.AddMember(t.Context(), &model.ChannelMembership{ChannelID: "hws-ops", UserID: "hws-inv", Role: model.ChannelRoleMember}, nil); err != nil {
			t.Fatal(err)
		}
		rec := env.do(t, env.h.PostToChannel, http.MethodPost, "/", `{"body":"Deploying"}`, "hws-ops", nil)
		hwsCovWant(t, rec, http.StatusOK, "")
		id := postedID(t, rec)
		// Without channelID the update looks in the run's own channel.
		hwsCovWant(t, patch(t, env, id, `{"body":"Deployed"}`), http.StatusNotFound, "not_found")
		rec = patch(t, env, id, `{"body":"Deployed","channelID":"[ch:hws-ops]"}`)
		hwsCovWant(t, rec, http.StatusOK, `"updated":true`)
		if m := env.storedMsg(t, id); m.Body != "Deployed" || m.ParentID != "hws-ops" {
			t.Fatalf("stored = %#v", m)
		}
	})
	t.Run("a notify_owner message, by the agent's own id", func(t *testing.T) {
		env := cardsEnv(t)
		rec := env.do(t, env.h.NotifyOwner, http.MethodPost, "/", `{"body":"Nightly run started"}`, "", nil)
		hwsCovWant(t, rec, http.StatusOK, "")
		var id string
		for _, m := range env.msgs.messages {
			if m.Body == "Nightly run started" {
				id = m.ID
			}
		}
		rec = patch(t, env, id, `{"body":"Nightly run finished","cards":[`+smokeCard+`],"userID":"[u:hws-agent]"}`)
		hwsCovWant(t, rec, http.StatusOK, `"updated":true`)
		if m := env.storedMsg(t, id); m.Body != "Nightly run finished" || len(m.MessageAttachments) != 1 {
			t.Fatalf("stored = %#v", m)
		}
	})
	t.Run("a DM needs conversations", func(t *testing.T) {
		env := cardsEnv(t)
		rec := env.do(t, env.hBare.UpdateMessage, http.MethodPatch, "/", `{"body":"x","userID":"hws-bob"}`, "m", nil)
		hwsCovWant(t, rec, http.StatusNotFound, "DMs aren't available to this agent")
	})
	t.Run("a DM that can't be opened", func(t *testing.T) {
		env := cardsEnv(t)
		rec := patch(t, env, "m", `{"body":"x","userID":"hws-nobody"}`)
		hwsCovWant(t, rec, http.StatusNotFound, "could not open the DM")
	})
	t.Run("a notify-only watcher can't change public messages", func(t *testing.T) {
		env := cardsEnv(t)
		env.run.ActionMode = model.WatchActionNotify
		rec := patch(t, env, "m", `{"body":"x"}`)
		hwsCovWant(t, rec, http.StatusForbidden, "notify_only")
	})
	t.Run("elsewhere, an untrusted run asks first and quotes the update", func(t *testing.T) {
		env := untrustedEnv(t)
		env.h.messages.SetAgentLayout(service.NewIncomingWebhookService(nil, nil, nil, nil, ""))
		rec := patch(t, env, "m9", `{"cards":[{"title":"Quarterly numbers"}],"channelID":"hws-ops"}`)
		hwsCovWant(t, rec, http.StatusForbidden, "approval_required")
		a := env.runs.approvals[env.run.ID]
		if len(a) != 1 || !strings.Contains(a[0].Summary, "update [m:m9]") || !strings.Contains(a[0].Summary, "Quarterly numbers") {
			t.Fatalf("approval card = %+v", a)
		}
	})
	t.Run("a reply-mode watcher needs an approval", func(t *testing.T) {
		env := cardsEnv(t)
		env.run.ActionMode = model.WatchActionReply
		rec := patch(t, env, "m", `{"body":"x"}`)
		hwsCovWant(t, rec, http.StatusForbidden, "approval_required")
	})
}
