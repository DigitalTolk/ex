package agents

// The server engine's workspace-parity layer: every portable runner tool,
// driven through the SAME run-tool HTTP API the desktop runner speaks —
// loopback, authed with the run's own token — so post caps, watch-mode
// gating, audit events and error contracts are inherited from the real
// handlers instead of re-implemented. The tool table below transcribes the
// runner's MCP dispatch (ex-electron src/runner/mcp-server.ts), minus what is
// local-only there (shell/files/web, spill files, the CLI permission gateway)
// and what the engine already runs in-process (thread/context/post/notify,
// connectors, approvals).

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/DigitalTolk/ex/internal/bedrock"
)

// runAPI is the engine's loopback client for the run-tool HTTP surface.
type runAPI struct {
	base  string
	token string
	http  *http.Client
	// await, when set, waits on an approval card a handler raised for the
	// call (approval_required) and reports whether the invoker approved; the
	// call is then re-issued once. nil hands the refusal straight back.
	await func(ctx context.Context, approvalID string) bool
}

// call performs one authed run-API request (see send); a request the handler
// held for the invoker's approval is re-issued once if they approve.
func (r *runAPI) call(ctx context.Context, method, path string, body any) (int, map[string]any) {
	status, data := r.send(ctx, method, path, body)
	if status == http.StatusForbidden && data["error"] == "approval_required" && r.await != nil {
		if id, _ := data["approvalID"].(string); id != "" && r.await(ctx, id) {
			return r.send(ctx, method, path, body)
		}
	}
	return status, data
}

// send performs one authed run-API request, returning the status and the
// decoded body with any {error:{code,message}} envelope flattened to top-level
// "error"/"message" — the same shape the runner's callBackend hands its tools.
func (r *runAPI) send(ctx context.Context, method, path string, body any) (int, map[string]any) {
	var reader *bytes.Reader
	if body != nil {
		b, err := marshalJSON(body)
		if err != nil {
			return 0, map[string]any{"message": "request encode failed: " + err.Error()}
		}
		reader = bytes.NewReader(b)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, err := newRequest(ctx, method, r.base+path, reader)
	if err != nil {
		return 0, map[string]any{"message": "request build failed: " + err.Error()}
	}
	req.Header.Set("Authorization", "Bearer "+r.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := r.http.Do(req)
	if err != nil {
		return 0, map[string]any{"message": "run API unreachable: " + err.Error()}
	}
	defer func() { _ = res.Body.Close() }()
	data := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&data)
	if env, ok := data["error"].(map[string]any); ok {
		if code, ok := env["code"].(string); ok {
			data["error"] = code
		}
		if msg, ok := env["message"].(string); ok {
			data["message"] = msg
		}
	}
	return res.StatusCode, data
}

// describeRunFailure is the runner's describeFailure, ported verbatim: a
// structured, actionable rejection so the model knows retry vs stop.
func describeRunFailure(status int, data map[string]any) string {
	msg, _ := data["message"].(string)
	if msg == "" {
		msg = fmt.Sprintf("HTTP %d", status)
	}
	switch {
	case status == 409:
		if code, _ := data["error"].(string); code == "run_closed" {
			return "run is closed; stop all further work (" + msg + ") [retryable=false]"
		}
		return "blocked: " + msg + " — this step is out of order; do a different step, don't just retry [retryable=false]"
	case status == 403 && data["error"] == "approval_required":
		// The engine already waited on the card (runAPI.await): no yes came.
		return "not approved: the invoker did not approve this action — carry on without it [retryable=false]"
	case status == 403:
		return "not permitted: " + msg + " [retryable=false]"
	case status == 429:
		return "rate limited or post cap reached: " + msg + " [retryable=false]"
	case status >= 500:
		return "failed: " + msg + " [retryable=true]"
	default:
		return "failed: " + msg + " [retryable=false]"
	}
}

func dataStr(data map[string]any, key, fallback string) string {
	if s, ok := data[key].(string); ok && s != "" {
		return s
	}
	return fallback
}

// obj / str / num are schema shorthands for the tool table.
func obj(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}
func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

func strList(desc string) map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
}
func num(desc string) map[string]any { return map[string]any{"type": "number", "description": desc} }

// bridgeArray is a tool call's array argument (blocks, cards): the array,
// or the same array sent as a JSON string (models often quote nested JSON);
// nil when there is none.
func bridgeArray(v map[string]any, key string) any {
	switch b := v[key].(type) {
	case []any:
		if len(b) > 0 {
			return b
		}
	case string:
		var out []any
		if json.Unmarshal([]byte(b), &out) == nil && len(out) > 0 {
			return out
		}
	}
	return nil
}

// bridgeHasLayout reports a tool call that carries blocks or cards.
func bridgeHasLayout(v map[string]any) bool {
	return bridgeArray(v, "blocks") != nil || bridgeArray(v, "cards") != nil
}

// bridgeTools is the transcription of the runner's portable workspace tools.
func bridgeTools(api *runAPI) []bedrock.Tool {
	type in = map[string]any
	parse := func(raw json.RawMessage) in {
		v := in{}
		_ = json.Unmarshal(raw, &v)
		return v
	}
	s := func(v in, key string) string {
		out, _ := v[key].(string)
		return strings.TrimSpace(out)
	}
	// simple is the no-argument GET shape (list_channels, list_reminders):
	// call, propagate failure, hand back one text field.
	simple := func(method, path, okKey, okFallback string) func(context.Context, json.RawMessage) (string, bool) {
		return func(ctx context.Context, _ json.RawMessage) (string, bool) {
			status, data := api.call(ctx, method, path, nil)
			if status < 200 || status >= 300 {
				return describeRunFailure(status, data), true
			}
			return dataStr(data, okKey, okFallback), false
		}
	}

	return []bedrock.Tool{
		{
			Name:        "list_channels",
			Description: "List the channels your invoker can see (id, name, topic).",
			Schema:      obj(in{}),
			Call:        simple("GET", "/api/v1/agent/run/channels", "text", "(no channels)"),
		},
		{
			Name:        "create_channel",
			Description: "Create a channel as your invoker. Actions beyond what was asked need request_approval first.",
			Schema: obj(in{"name": str("Channel name."), "description": str("Optional topic."), "private": map[string]any{"type": "boolean", "description": "Private channel."}},
				"name"),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				v := parse(raw)
				name := s(v, "name")
				if name == "" {
					return "create_channel requires a name", true
				}
				status, data := api.call(ctx, "POST", "/api/v1/agent/run/channels", in{"name": name, "description": s(v, "description"), "private": v["private"] == true})
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				return "created ~" + name + " (channelID=" + dataStr(data, "channelID", "?") + ")", false
			},
		},
		{
			Name:        "join_channel",
			Description: "Join a public channel as your invoker (needed before reading or posting there).",
			Schema:      obj(in{"channelID": str("Channel id ([ch:<id>]).")}, "channelID"),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				id := s(parse(raw), "channelID")
				if id == "" {
					return "join_channel requires channelID", true
				}
				status, data := api.call(ctx, "POST", "/api/v1/agent/run/channels/"+url.PathEscape(id)+"/join", nil)
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				return "joined", false
			},
		},
		{
			Name: "read_channel",
			Description: "Read a channel with your invoker's access. Without thread: recent TOP-LEVEL messages only " +
				"(replies are hidden; [thread: N replies] marks where they live). With thread (any message id from " +
				"that thread — a permalink's #msg-<id> works): that thread's actual messages. When a task points at " +
				"a message or thread, read it here directly — do not reconstruct it from search.",
			Schema: obj(in{
				"channelID": str("Channel id."),
				"thread":    str("Any message id inside the thread to read (bare id or [m:<id>]); omit for the channel's top level."),
				"limit":     num("Messages to read (max 50, default 30)."),
			}, "channelID"),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				v := parse(raw)
				id := s(v, "channelID")
				if id == "" {
					return "read_channel requires channelID", true
				}
				limit := 30
				if n, ok := v["limit"].(float64); ok && n > 0 {
					limit = int(n)
					if limit > 50 {
						limit = 50
					}
				}
				path := "/api/v1/agent/run/channels/" + url.PathEscape(id) + "/messages?limit=" + fmt.Sprint(limit)
				if thread := s(v, "thread"); thread != "" {
					path += "&thread=" + url.QueryEscape(thread)
				}
				status, data := api.call(ctx, "GET", path, nil)
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				return dataStr(data, "text", "(no messages)"), false
			},
		},
		{
			Name: "read_pins",
			Description: "List a channel's pinned messages — the durable decisions, links and reference posts " +
				"members chose to keep visible. Check pins before asking a human for standing facts about a channel.",
			Schema: obj(in{"channelID": str("Channel id.")}, "channelID"),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				id := s(parse(raw), "channelID")
				if id == "" {
					return "read_pins requires channelID", true
				}
				status, data := api.call(ctx, "GET", "/api/v1/agent/run/channels/"+url.PathEscape(id)+"/pins", nil)
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				return dataStr(data, "text", "(no pinned messages)"), false
			},
		},
		{
			Name: "read_dm",
			Description: "Read your INVOKER's own direct-message history with one user — pass an id from list_users, " +
				"not a name (they already see it in the " +
				"app). Use it when the task references something said in a DM; accepts the same thread narrowing " +
				"as read_channel.",
			Schema: obj(in{
				"userID": str("The other participant's user id (from list_users or an @-mention)."),
				"thread": str("Optional: any message id inside a DM thread to read just that thread."),
				"limit":  num("Messages to read (max 50, default 30)."),
			}, "userID"),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				v := parse(raw)
				uid := s(v, "userID")
				if uid == "" {
					return "read_dm requires userID", true
				}
				limit := 30
				if n, ok := v["limit"].(float64); ok && n > 0 {
					limit = int(n)
					if limit > 50 {
						limit = 50
					}
				}
				path := "/api/v1/agent/run/dm/" + url.PathEscape(uid) + "/messages?limit=" + fmt.Sprint(limit)
				if thread := s(v, "thread"); thread != "" {
					path += "&thread=" + url.QueryEscape(thread)
				}
				status, data := api.call(ctx, "GET", path, nil)
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				return dataStr(data, "text", "(no messages with that user)"), false
			},
		},
		{
			Name:        "post_to_channel",
			Description: "Post a message to another channel (counts against your post cap; watch modes that bar public posts bar this too).",
			Schema:      obj(in{"channelID": str("Channel id."), "body": str("Message body (markdown). May be empty when blocks are given."), "thread_root": str("Optional [m:<id>] to reply into a thread."), "attachmentIDs": strList("Files to attach: ids from create_file (this run's own files only)."), "blocks": agentBlocksSchema(false), "cards": agentCardsSchema(false)}, "channelID"),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				v := parse(raw)
				id, body := s(v, "channelID"), s(v, "body")
				if id == "" || (body == "" && !bridgeHasLayout(v)) {
					return "post_to_channel requires channelID and body", true
				}
				payload := in{"body": body, "attachmentIDs": v["attachmentIDs"], "blocks": bridgeArray(v, "blocks"), "cards": bridgeArray(v, "cards")}
				if tr := s(v, "thread_root"); tr != "" {
					payload["thread_root"] = tr
				}
				status, data := api.call(ctx, "POST", "/api/v1/agent/run/channels/"+url.PathEscape(id)+"/messages", payload)
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				return "posted (messageID=" + dataStr(data, "messageID", "?") + ")", false
			},
		},
		{
			Name: "search_messages",
			Description: "Full-text search across the workspace with your invoker's access — for DISCOVERY, when " +
				"you have no handle on where something lives. When you already hold a message id, permalink, " +
				"channel or user, read the source directly (read_channel / read_dm / read_pins) instead: search " +
				"returns scattered single messages, never a whole conversation.",
			Schema: obj(in{"query": str("Search terms."), "limit": num("Max results (default 10, max 20).")}, "query"),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				v := parse(raw)
				q := s(v, "query")
				if q == "" {
					return "search_messages requires a query", true
				}
				limit := 10
				if n, ok := v["limit"].(float64); ok && n > 0 {
					limit = int(n)
					if limit > 20 {
						limit = 20
					}
				}
				status, data := api.call(ctx, "GET", "/api/v1/agent/run/search?q="+url.QueryEscape(q)+"&limit="+fmt.Sprint(limit), nil)
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				return dataStr(data, "text", "(no results)"), false
			},
		},
		{
			Name: "add_reaction",
			Description: "Toggle an emoji reaction on a message (e.g. acknowledge without a post). Pass the id from a " +
				"[m:<id>] marker in your context.",
			Schema: obj(in{"messageID": str("Target message id ([m:<id>])."), "emoji": str("Emoji shortcode or literal."), "channelID": str("Channel id when the message is outside this run's parent.")}, "messageID", "emoji"),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				v := parse(raw)
				msgID, emoji := s(v, "messageID"), s(v, "emoji")
				if msgID == "" || emoji == "" {
					return "add_reaction requires messageID and emoji", true
				}
				payload := in{"messageID": msgID, "emoji": emoji}
				if ch := s(v, "channelID"); ch != "" {
					payload["parentID"] = ch
					payload["parentType"] = "channel"
				}
				status, data := api.call(ctx, "POST", "/api/v1/agent/run/reactions", payload)
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				return "reaction toggled", false
			},
		},
		{
			Name: "list_users",
			Description: "Find workspace members by name/email fragment — the ONLY way to turn a person's name into " +
				"the id that send_dm, read_dm and mentions need.",
			Schema: obj(in{"query": str("Name or email fragment (empty = everyone).")}),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				status, data := api.call(ctx, "GET", "/api/v1/agent/run/users?q="+url.QueryEscape(s(parse(raw), "query")), nil)
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				return dataStr(data, "text", "(no matching users)"), false
			},
		},
		{
			Name: "send_dm",
			Description: "Send a direct message as the agent, on your invoker's behalf (counts against the post cap). " +
				"userID must be a real id — call list_users first and pass the id it returns; a name, an @mention or " +
				"a guessed id fails. DMing people beyond what was asked: request_approval first.",
			Schema: obj(in{"userID": str("Recipient user id."), "body": str("Message body. May be empty when blocks are given."), "attachmentIDs": strList("Files to attach: ids from create_file (this run's own files only)."), "blocks": agentBlocksSchema(false), "cards": agentCardsSchema(false)}, "userID"),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				v := parse(raw)
				uid, body := s(v, "userID"), s(v, "body")
				if uid == "" || (body == "" && !bridgeHasLayout(v)) {
					return "send_dm requires userID and body", true
				}
				status, data := api.call(ctx, "POST", "/api/v1/agent/run/dm", in{"userID": uid, "body": body, "attachmentIDs": v["attachmentIDs"], "blocks": bridgeArray(v, "blocks"), "cards": bridgeArray(v, "cards")})
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				return "sent (messageID=" + dataStr(data, "messageID", "?") + ")", false
			},
		},
		{
			Name:        "update_message",
			Description: UpdateMessageDoc,
			Schema: obj(in{"messageID": str("The [m:<id>] your post returned."), "body": str("The new text (markdown). May be empty when blocks are given."), "blocks": agentBlocksSchema(false), "cards": agentCardsSchema(false),
				"channelID": str("Only when the message is in another channel (post_to_channel)."), "userID": str("Only when the message is in a DM: the person's id (send_dm), or your own id for a notify_owner message.")}, "messageID"),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				v := parse(raw)
				msgID := strings.TrimPrefix(strings.Trim(s(v, "messageID"), "[]"), "m:")
				if msgID == "" || (s(v, "body") == "" && !bridgeHasLayout(v)) {
					return "update_message requires messageID and a body, blocks or cards", true
				}
				payload := in{"body": s(v, "body"), "blocks": bridgeArray(v, "blocks"), "cards": bridgeArray(v, "cards"), "channelID": s(v, "channelID"), "userID": s(v, "userID")}
				status, data := api.call(ctx, "PATCH", "/api/v1/agent/run/messages/"+url.PathEscape(msgID), payload)
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				return "updated (messageID=" + msgID + "). It stays your reply and its report: finish in it; no follow-up post that repeats or summarises it.", false
			},
		},
		{
			Name:        "propose_reply",
			Description: "Draft a reply for the invoker to approve — it posts only when they accept (the reply channel for reply-mode watchers).",
			Schema:      obj(in{"text": str("The drafted reply."), "thread_root": str("Optional thread root [m:<id>]."), "reply_to": str("Optional message being answered.")}, "text"),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				v := parse(raw)
				text := s(v, "text")
				if text == "" {
					return "propose_reply requires text (your drafted reply)", true
				}
				payload := in{"text": text}
				if tr := s(v, "thread_root"); tr != "" {
					payload["thread_root"] = tr
				}
				if rt := s(v, "reply_to"); rt != "" {
					payload["reply_to"] = rt
				}
				status, data := api.call(ctx, "POST", "/api/v1/agent/run/propose-reply", payload)
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				return dataStr(data, "text", "reply drafted for approval"), false
			},
		},
		{
			Name:        "link_message",
			Description: "Turn a message reference into a clickable permalink for your reply — always prefer this over pasting a raw [m:<id>] marker.",
			Schema:      obj(in{"message_id": str("The message (bare id or [m:<id>])."), "channel_id": str("Optional channel if not the current one."), "conversation_id": str("Optional DM id."), "thread_root": str("Optional thread root.")}, "message_id"),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				v := parse(raw)
				msgID := s(v, "message_id")
				if msgID == "" {
					return "link_message requires message_id", true
				}
				payload := in{"message_id": msgID}
				for _, k := range []string{"channel_id", "conversation_id", "thread_root"} {
					if val := s(v, k); val != "" {
						payload[k] = val
					}
				}
				status, data := api.call(ctx, "POST", "/api/v1/agent/run/link-message", payload)
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				return dataStr(data, "url", dataStr(data, "text", "link built")), false
			},
		},
		{
			Name:        "set_reminder",
			Description: "Set a reminder for YOUR INVOKER — fires into their notifications, anchored to a message in this thread. Give in_minutes or remind_at (RFC3339 UTC).",
			Schema:      obj(in{"in_minutes": num("Minutes from now."), "remind_at": str("Absolute time, RFC3339 UTC."), "message_id": str("Optional anchor message.")}),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				v := parse(raw)
				payload := in{}
				if n, ok := v["in_minutes"].(float64); ok {
					payload["in_minutes"] = n
				}
				if at := s(v, "remind_at"); at != "" {
					payload["remind_at"] = at
				}
				if len(payload) == 0 {
					return "set_reminder requires in_minutes or remind_at", true
				}
				if m := s(v, "message_id"); m != "" {
					payload["message_id"] = m
				}
				status, data := api.call(ctx, "POST", "/api/v1/agent/run/reminders", payload)
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				return dataStr(data, "text", "reminder set"), false
			},
		},
		{
			Name:        "list_reminders",
			Description: "List your invoker's pending reminders set through agents.",
			Schema:      obj(in{}),
			Call:        simple("GET", "/api/v1/agent/run/reminders", "text", "(no pending reminders)"),
		},
		{
			Name:        "cancel_reminder",
			Description: "Cancel one of the invoker's pending reminders by id.",
			Schema:      obj(in{"reminder_id": str("Reminder id from list_reminders.")}, "reminder_id"),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				id := s(parse(raw), "reminder_id")
				if id == "" {
					return "cancel_reminder requires reminder_id", true
				}
				status, data := api.call(ctx, "DELETE", "/api/v1/agent/run/reminders/"+url.PathEscape(id), nil)
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				return dataStr(data, "text", "reminder canceled"), false
			},
		},
		{
			Name: "list_schedules",
			Description: "List YOUR INVOKER's scheduled orders across every agent: [sch:<id>] agent — when → where — " +
				"instruction. Use this, never a cron or routine feature of your own, when they ask what they have scheduled.",
			Schema: obj(in{}),
			Call:   simple("GET", "/api/v1/agent/run/schedules", "text", "(no scheduled orders)"),
		},
		{
			Name: "create_schedule",
			Description: "Create a SCHEDULED ORDER for your invoker — an agent carries out `instruction` on a clock. " +
				"`schedule` is five-field cron (minute hour day-of-month month day-of-week), e.g. \"0 9 * * 1-5\" = 09:00 on " +
				"weekdays. `timezone` is IANA (e.g. Asia/Kolkata); it defaults to their profile zone, or UTC if they have " +
				"none, so pass it whenever they said a local time. `destination`: \"here\" (default — this conversation), " +
				"\"dm\" (a private DM to them) or a channel id [ch:<id>] they're in. `agent` defaults to you. Only for " +
				"recurring work they asked for; confirm the time back to them.",
			Schema: obj(in{
				"instruction": str("What the agent should do each time it fires."),
				"schedule":    str("Five-field cron spec."),
				"timezone":    str("IANA timezone, e.g. Asia/Kolkata."),
				"destination": str(`"here", "dm", or a channel id.`),
				"agent":       str("Agent slug to carry it out; defaults to you."),
				"connectors":  map[string]any{"type": "array", "description": "Connector slugs to pin.", "items": map[string]any{"type": "string"}},
				"skills":      map[string]any{"type": "array", "description": "Skill ids [sk:<id>] to pin.", "items": map[string]any{"type": "string"}},
			}, "instruction", "schedule"),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				v := parse(raw)
				payload := in{}
				for _, k := range []string{"instruction", "schedule", "timezone", "destination", "agent"} {
					if x := s(v, k); x != "" {
						payload[k] = x
					}
				}
				if payload["instruction"] == nil || payload["schedule"] == nil {
					return "create_schedule requires instruction and schedule", true
				}
				for _, k := range []string{"connectors", "skills"} {
					if list, ok := v[k].([]any); ok {
						payload[k] = list
					}
				}
				status, data := api.call(ctx, "POST", "/api/v1/agent/run/schedules", payload)
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				return dataStr(data, "text", "scheduled"), false
			},
		},
		{
			Name:        "delete_schedule",
			Description: "Remove one of your invoker's scheduled orders by its [sch:<id>] from list_schedules.",
			Schema:      obj(in{"schedule_id": str("Order id from list_schedules.")}, "schedule_id"),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				id := s(parse(raw), "schedule_id")
				if id == "" {
					return "delete_schedule requires schedule_id", true
				}
				status, data := api.call(ctx, "DELETE", "/api/v1/agent/run/schedules/"+url.PathEscape(id), nil)
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				return dataStr(data, "text", "schedule removed"), false
			},
		},
		{
			Name: "pin_message",
			Description: "Pin (or unpin) a message in this conversation as your invoker — only messages in THIS run's " +
				"own channel or DM can be pinned.",
			Schema: obj(in{"message_id": str("The message to pin ([m:<id>])."), "pinned": map[string]any{"type": "boolean", "description": "false to unpin (default true)."}}, "message_id"),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				v := parse(raw)
				msgID := s(v, "message_id")
				if msgID == "" {
					return "pin_message requires message_id", true
				}
				payload := in{"message_id": msgID}
				if b, ok := v["pinned"].(bool); ok {
					payload["pinned"] = b
				}
				status, data := api.call(ctx, "POST", "/api/v1/agent/run/pins", payload)
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				return dataStr(data, "text", "pinned"), false
			},
		},
		{
			Name:        "publish_artifact",
			Description: "Attach a titled document (report, table, long output) to this run's activity drawer instead of flooding the chat; reference it by title in your reply.",
			Schema:      obj(in{"title": str("Artifact title."), "content": str("Full content."), "kind": str("Optional kind (text default).")}, "title", "content"),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				v := parse(raw)
				title, content := s(v, "title"), s(v, "content")
				if title == "" || content == "" {
					return "publish_artifact requires title and content", true
				}
				kind := s(v, "kind")
				if kind == "" {
					kind = "text"
				}
				status, data := api.call(ctx, "POST", "/api/v1/agent/run/artifacts", in{"kind": kind, "title": title, "content": content})
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				return "published (artifactID=" + dataStr(data, "artifactID", "?") + ") — visible in this run's activity drawer; reference it by title in your reply", false
			},
		},
		{
			Name:        "list_skills",
			Description: "List the workspace's skills (reusable instruction packs) with their ids.",
			Schema:      obj(in{}),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				status, data := api.call(ctx, "GET", "/api/v1/agent/run/skills", nil)
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				skills, _ := data["skills"].([]any)
				if len(skills) == 0 {
					return "(no skills defined in this workspace)", false
				}
				var lines []string
				for _, sk := range skills {
					m, _ := sk.(map[string]any)
					lines = append(lines, "[s:"+dataStr(m, "id", "?")+"] "+dataStr(m, "name", "?")+" — "+dataStr(m, "description", ""))
				}
				return strings.Join(lines, "\n"), false
			},
		},
		{
			Name:        "invoke_skill",
			Description: "Load one skill's full instructions by id and follow them for the current task.",
			Schema:      obj(in{"skillID": str("Skill id from list_skills.")}, "skillID"),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				id := s(parse(raw), "skillID")
				if id == "" {
					return "invoke_skill requires skillID", true
				}
				status, data := api.call(ctx, "POST", "/api/v1/agent/run/skills/"+url.PathEscape(id), nil)
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				return "# Skill: " + dataStr(data, "name", id) + "\n\n" + dataStr(data, "instructions", ""), false
			},
		},
		{
			Name:        "claim_task",
			Description: "Claim one named part of a shared task so parallel agents don't collide — a taken label means pick a DIFFERENT part.",
			Schema:      obj(in{"label": str("Short label of the part you're taking.")}, "label"),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				label := s(parse(raw), "label")
				if label == "" {
					return "claim_task requires a label", true
				}
				status, data := api.call(ctx, "POST", "/api/v1/agent/run/claims", in{"label": label})
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				var listing string
				if claims, _ := data["claims"].([]any); len(claims) > 0 {
					var lines []string
					for _, c := range claims {
						lines = append(lines, fmt.Sprintf("- %v", c))
					}
					listing = "\ncurrent claims:\n" + strings.Join(lines, "\n")
				}
				if data["mine"] == true {
					return "claimed — this part is yours." + listing, false
				}
				return "already taken — pick a DIFFERENT part." + listing, false
			},
		},
		{
			Name: "update_memory",
			Description: "Replace your standing memory for THIS INVOKER — durable preferences and context that should shape future runs. " +
				"Send the complete new text; it overwrites the old.",
			Schema: obj(in{"content": str("The full replacement memory text.")}, "content"),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				content := s(parse(raw), "content")
				if content == "" {
					return "update_memory requires content", true
				}
				status, data := api.call(ctx, "POST", "/api/v1/agent/run/memory", in{"content": content})
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				return dataStr(data, "text", "memory updated"), false
			},
		},
		{
			Name: "create_coding_task",
			Description: "Hand CODING WORK (bug fix, feature, dev ticket) to the dev agent — never attempt it here. project = the PRODUCT name; " +
				"repos = its GitLab repositories with roles. For an unknown product, ask the invoker which repos make it up first.",
			Schema: obj(in{
				"project":     str("Product name, e.g. 'CliffHub'."),
				"title":       str("Short task title."),
				"goal":        str("What done looks like."),
				"repos":       map[string]any{"type": "array", "description": "Repos with roles when the project is new.", "items": map[string]any{"type": "object"}},
				"kind":        str("Optional kind (fix/feature/chore)."),
				"base_branch": str("Optional base branch."),
			}, "project", "title", "goal"),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				v := parse(raw)
				project, title, goal := s(v, "project"), s(v, "title"), s(v, "goal")
				if project == "" || title == "" || goal == "" {
					return "create_coding_task requires project, title and goal", true
				}
				payload := in{"project": project, "title": title, "goal": goal}
				for _, k := range []string{"kind", "base_branch"} {
					if val := s(v, k); val != "" {
						payload[k] = val
					}
				}
				if repos, ok := v["repos"].([]any); ok && len(repos) > 0 {
					payload["repos"] = repos
				}
				status, data := api.call(ctx, "POST", "/api/v1/agent/run/coding-task", payload)
				if status < 200 || status >= 300 {
					if status == 409 && dataStr(data, "error", "") == "project_unknown" {
						return dataStr(data, "message", "unknown project") + " — ask the invoker (ask_user) which GitLab repositories make up this product and their roles, then call create_coding_task again with repos [retryable=true]", true
					}
					return describeRunFailure(status, data), true
				}
				return dataStr(data, "text", "coding task created (taskID="+dataStr(data, "taskID", "?")+") — the dev agent takes it from here; end your turn after telling the invoker"), false
			},
		},
		{
			Name:        "set_state",
			Description: "Set your status emoji on the invoking message (e.g. \"🔎\" while researching).",
			Schema:      obj(in{"state": str("A single emoji.")}, "state"),
			Call: func(ctx context.Context, raw json.RawMessage) (string, bool) {
				status, data := api.call(ctx, "POST", "/api/v1/agent/run/state", in{"state": s(parse(raw), "state")})
				if status < 200 || status >= 300 {
					return describeRunFailure(status, data), true
				}
				return "state updated", false
			},
		},
	}
}
