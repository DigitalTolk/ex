package agents

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/DigitalTolk/ex/internal/bedrock"
	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/service"
)

// layoutRecorder is the orchestrator's message service with the layout of
// every post kept, so a test sees the blocks and cards a tool sent.
type layoutRecorder struct {
	*fakeOrchMessages
	mu      sync.Mutex
	layouts []service.AgentLayout
	dests   []string
}

func (r *layoutRecorder) SendAsAgentRunLayout(ctx context.Context, agentID, invokerID, parentID, parentType, body, parentMessageID, runID string, layout service.AgentLayout, attachmentIDs ...string) (*model.Message, error) {
	r.mu.Lock()
	r.layouts = append(r.layouts, layout)
	r.dests = append(r.dests, parentType+"|"+parentID)
	r.mu.Unlock()
	return r.SendAsAgentRun(ctx, agentID, invokerID, parentID, parentType, body, parentMessageID, runID, attachmentIDs...)
}

func (r *layoutRecorder) last(t *testing.T) (service.AgentLayout, string) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.layouts) == 0 {
		t.Fatal("nothing was posted")
	}
	return r.layouts[len(r.layouts)-1], r.dests[len(r.dests)-1]
}

// schemaProp is one property of a tool's input schema.
func schemaProp(t *testing.T, tool bedrock.Tool, name string) map[string]any {
	t.Helper()
	props, _ := tool.Schema["properties"].(map[string]any)
	p, ok := props[name].(map[string]any)
	if !ok {
		t.Fatalf("%s has no %s property: %+v", tool.Name, name, tool.Schema)
	}
	return p
}

func TestServerEngine_PostingToolsCarryBlocksAndCards(t *testing.T) {
	fx := newOrchFixture(t)
	fx.orch.SetOwnerDMResolver(&orchCovDM{convID: "dm-1"})
	rec := &layoutRecorder{fakeOrchMessages: fx.msgs}
	fx.orch.messages = rec
	run := fx.startRun(t)
	tools := NewServerEngine(fx.orch, nil, nil).workspaceTools(run, func(string) {})
	ctx := context.Background()
	post := toolByName(t, tools, "post_message")
	notify := toolByName(t, tools, "notify_owner")

	// post_message carries the full docs; notify_owner points at them. Text
	// is no longer required: blocks or cards alone are a post.
	if d := schemaProp(t, post, "blocks")["description"]; d != AgentBlocksDoc {
		t.Fatalf("post_message blocks doc = %v", d)
	}
	if d := schemaProp(t, post, "cards")["description"]; d != AgentCardsDoc {
		t.Fatalf("post_message cards doc = %v", d)
	}
	if d := schemaProp(t, notify, "blocks")["description"]; d != AgentBlocksRef {
		t.Fatalf("notify_owner blocks doc = %v", d)
	}
	if d := schemaProp(t, notify, "cards")["description"]; d != AgentCardsRef {
		t.Fatalf("notify_owner cards doc = %v", d)
	}
	for _, tool := range []bedrock.Tool{post, notify} {
		if _, ok := tool.Schema["required"]; ok {
			t.Fatalf("%s must not require a body: %+v", tool.Name, tool.Schema["required"])
		}
	}

	for _, tool := range []bedrock.Tool{post, notify} {
		if out, isErr := tool.Call(ctx, json.RawMessage(`{"body":" "}`)); !isErr || out != "bad input: body, blocks or cards required" {
			t.Fatalf("%s empty: %v %q", tool.Name, isErr, out)
		}
	}

	out, isErr := post.Call(ctx, json.RawMessage(`{"blocks":[{"type":"header","text":{"type":"plain_text","text":"Report"}}]}`))
	if isErr || !strings.Contains(out, "posted [m:") {
		t.Fatalf("blocks-only post: %q", out)
	}
	layout, dest := rec.last(t)
	if len(layout.Blocks) != 1 || layout.Blocks[0].Type != model.BlockHeader || layout.Blocks[0].Text.Text != "Report" || dest != service.ParentChannel+"|chan1" {
		t.Fatalf("post layout = %+v to %s", layout, dest)
	}

	out, isErr = post.Call(ctx, json.RawMessage(`{"body":"Smoke tests finished","cards":[{"color":"green","title":"Smoke tests","badge":{"text":"Passed","color":"green"}}]}`))
	if isErr {
		t.Fatalf("card post: %q", out)
	}
	if layout, _ = rec.last(t); len(layout.Cards) != 1 || layout.Cards[0].Badge == nil || layout.Cards[0].Badge.Text != "Passed" {
		t.Fatalf("card layout = %+v", layout)
	}
	if fx.msgs.lastPost() != "Smoke tests finished" {
		t.Fatalf("body = %q", fx.msgs.lastPost())
	}

	out, isErr = notify.Call(ctx, json.RawMessage(`{"cards":[{"title":"Nightly run","color":"red"}]}`))
	if isErr || !strings.Contains(out, "privately") {
		t.Fatalf("card-only notify: %q", out)
	}
	layout, dest = rec.last(t)
	if len(layout.Cards) != 1 || layout.Cards[0].Title != "Nightly run" || dest != service.ParentConversation+"|dm-1" {
		t.Fatalf("notify layout = %+v to %s", layout, dest)
	}
}

func TestAgentLayoutSchemas(t *testing.T) {
	for _, c := range []struct {
		schema map[string]any
		doc    string
		max    int
	}{
		{agentBlocksSchema(true), AgentBlocksDoc, 50},
		{agentBlocksSchema(false), AgentBlocksRef, 50},
		{agentCardsSchema(true), AgentCardsDoc, 10},
		{agentCardsSchema(false), AgentCardsRef, 10},
	} {
		if c.schema["type"] != "array" || c.schema["description"] != c.doc || c.schema["maxItems"] != c.max {
			t.Fatalf("schema = %+v", c.schema)
		}
	}
	// The docs teach what an agent may not do, so a refusal is no surprise.
	if !strings.Contains(AgentBlocksDoc, "Not available to agents: images") || !strings.Contains(AgentCardsDoc, "Cards hold no images") {
		t.Fatal("docs must name the agent limits")
	}
	if !strings.Contains(UpdateMessageDoc, "Only your own messages for the same person can be updated") {
		t.Fatal("update_message doc must name whose messages it changes")
	}
}

func TestBridgeArray(t *testing.T) {
	for _, c := range []struct {
		name string
		v    map[string]any
		n    int
	}{
		{"an array", map[string]any{"blocks": []any{map[string]any{"type": "divider"}}}, 1},
		{"an empty array", map[string]any{"blocks": []any{}}, 0},
		{"the array as a JSON string", map[string]any{"blocks": `[{"type":"divider"},{"type":"divider"}]`}, 2},
		{"an empty JSON array string", map[string]any{"blocks": `[]`}, 0},
		{"a string that is no array", map[string]any{"blocks": `{"type":"divider"}`}, 0},
		{"another type", map[string]any{"blocks": 3.0}, 0},
		{"missing", map[string]any{}, 0},
	} {
		got := bridgeArray(c.v, "blocks")
		if c.n == 0 {
			if got != nil {
				t.Fatalf("%s: got %#v, want nil", c.name, got)
			}
			continue
		}
		if arr, ok := got.([]any); !ok || len(arr) != c.n {
			t.Fatalf("%s: got %#v", c.name, got)
		}
	}
	if bridgeHasLayout(map[string]any{"blocks": []any{}}) || !bridgeHasLayout(map[string]any{"cards": `[{"title":"x"}]`}) ||
		!bridgeHasLayout(map[string]any{"blocks": []any{"x"}}) {
		t.Fatal("bridgeHasLayout")
	}
}

func TestBridgeTools_BlocksAndCards(t *testing.T) {
	h := newBridgeHarness(t)

	// post_to_channel: cards alone are a post; a quoted array is sent as an
	// array; an absent layout is sent as null.
	h.respond(200, `{"messageID":"m5"}`)
	out, isErr := h.call(t, "post_to_channel", `{"channelID":"c","cards":"[{\"title\":\"Deploy\"}]"}`)
	if isErr || !strings.Contains(out, "m5") {
		t.Fatalf("post_to_channel cards: %v %q", isErr, out)
	}
	r := h.last()
	if cards, ok := r.body["cards"].([]any); !ok || len(cards) != 1 || r.body["blocks"] != nil || r.body["body"] != "" {
		t.Fatalf("post_to_channel payload: %+v", r.body)
	}
	if tool := toolByName(t, h.tools, "post_to_channel"); schemaProp(t, tool, "cards")["description"] != AgentCardsRef {
		t.Fatal("post_to_channel must point at post_message's cards doc")
	}

	// send_dm: blocks alone.
	h.respond(200, `{"messageID":"m6"}`)
	if out, isErr := h.call(t, "send_dm", `{"userID":"u","blocks":[{"type":"divider"}]}`); isErr || !strings.Contains(out, "m6") {
		t.Fatalf("send_dm blocks: %v %q", isErr, out)
	}
	if r := h.last(); r.path != "/api/v1/agent/run/dm" || len(r.body["blocks"].([]any)) != 1 || r.body["cards"] != nil {
		t.Fatalf("send_dm payload: %+v", r)
	}
	if out, isErr := h.call(t, "send_dm", `{"userID":"u","blocks":[]}`); !isErr || !strings.Contains(out, "requires userID and body") {
		t.Fatalf("send_dm empty layout: %v %q", isErr, out)
	}
}

func TestBridgeTools_UpdateMessage(t *testing.T) {
	h := newBridgeHarness(t)
	h.respond(http.StatusTeapot, `{}`)
	for _, input := range []string{`{}`, `{"messageID":"[m:]","body":"x"}`, `{"messageID":"m1"}`, `{"messageID":"m1","cards":[]}`} {
		if out, isErr := h.call(t, "update_message", input); !isErr || out != "update_message requires messageID and a body, blocks or cards" {
			t.Fatalf("bad input %s: %v %q", input, isErr, out)
		}
	}
	tool := toolByName(t, h.tools, "update_message")
	if tool.Description != UpdateMessageDoc {
		t.Fatal("update_message must carry UpdateMessageDoc")
	}
	if req, _ := tool.Schema["required"].([]string); len(req) != 1 || req[0] != "messageID" {
		t.Fatalf("required = %v", tool.Schema["required"])
	}

	h.respond(200, `{"messageID":"m 1","updated":true}`)
	out, isErr := h.call(t, "update_message", `{"messageID":"[m:m 1]","body":"Deployed","cards":[{"title":"Deploy","color":"green"}],"channelID":"c9"}`)
	if isErr || out != "updated (messageID=m 1). It stays your reply and its report: finish in it; no follow-up post that repeats or summarises it." {
		t.Fatalf("update_message: %v %q", isErr, out)
	}
	r := h.last()
	if r.method != http.MethodPatch || r.path != "/api/v1/agent/run/messages/m%201" {
		t.Fatalf("request = %s %s", r.method, r.path)
	}
	if r.body["body"] != "Deployed" || r.body["channelID"] != "c9" || r.body["userID"] != "" || r.body["blocks"] != nil || len(r.body["cards"].([]any)) != 1 {
		t.Fatalf("payload = %+v", r.body)
	}

	// Blocks alone, the id without its marker.
	h.respond(200, `{}`)
	if out, isErr := h.call(t, "update_message", `{"messageID":"m2","blocks":"[{\"type\":\"divider\"}]","userID":"u"}`); isErr || !strings.HasPrefix(out, "updated (messageID=m2)") {
		t.Fatalf("blocks-only update: %v %q", isErr, out)
	}
	if r := h.last(); r.path != "/api/v1/agent/run/messages/m2" || r.body["userID"] != "u" || len(r.body["blocks"].([]any)) != 1 {
		t.Fatalf("blocks-only request = %+v", r)
	}

	// A refusal is described for the model.
	h.respond(403, `{"error":{"code":"not_your_message","message":"update rejected: you can only update messages you posted for the same person"}}`)
	if out, isErr := h.call(t, "update_message", `{"messageID":"m3","body":"x"}`); !isErr || !strings.Contains(out, "not permitted: update rejected") {
		t.Fatalf("refused update: %v %q", isErr, out)
	}
}
