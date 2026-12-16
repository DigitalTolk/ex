package agents

// AgentBlocksDoc teaches a model the blocks its posts may carry: the rich
// webhooks' layout, under the agent rules (service.AgentBlocks). The runner's
// own tool list (ex-runners internal/mcp/tools.json) carries the same text.
const AgentBlocksDoc = "Optional layout, drawn like a rich webhook's blocks. Use it only when structure helps the reader " +
	"(a status report, a table, a comparison, metrics, a checklist); answers, questions and conversation stay plain markdown. " +
	"Your body, when given, opens the layout. Max 50 blocks. Kinds: " +
	`header {"type":"header","text":{"type":"plain_text","text":"…"}}; ` +
	`section {"type":"section","text":{"type":"markdown","text":"…"},"fields":[{"type":"markdown","text":"…"}]} (fields ≤10, shown in two columns); ` +
	`divider {"type":"divider"}; ` +
	`context (small grey line) {"type":"context","elements":[{"type":"markdown","text":"…"}]}; ` +
	`rich_text {"type":"rich_text","content":[nodes]} where a node is {"type":"paragraph","spans":[spans]}, {"type":"heading","level":1-3,"spans":[…]}, ` +
	`{"type":"list","style":"bullet"|"ordered","items":[{"spans":[…],"items":[…]}]}, {"type":"quote","spans":[…]} or {"type":"code","language":"go","text":"…"}, ` +
	`and a span is {"text":"…","bold":true,"italic":true,"code":true,"color":"green","link":"https://…"}, {"type":"pill","text":"Healthy","color":"green"}, ` +
	`{"type":"user","user":"<user id or email>"} or {"type":"emoji","name":"rocket"}; ` +
	`callout {"type":"callout","icon":"warning","color":"orange","content":[nodes]}; ` +
	`table {"type":"table","columns":[{"header":"Service"},{"header":"Rate","align":"right"}],"rows":[[{"text":"api"},{"spans":[{"type":"pill","text":"OK","color":"green"}]}]]} (≤10 columns, ≤50 rows); ` +
	`toggle (collapsed details) {"type":"toggle","summary":[spans],"blocks":[rich_text, table, divider, section or context only]}; ` +
	`columns {"type":"columns","blocks":[{"type":"column","width":1-3,"blocks":[…]}]} (2 or 3 columns; header, callout, chart and the toggle's kinds inside); ` +
	`chart {"type":"chart","kind":"bar"|"line"|"donut","text":{"type":"plain_text","text":"title"},"labels":["Mon","Tue"],"series":[{"name":"Web","values":[1,2]}],"unit":"ms"} ` +
	`(one value per label; name each series when there are several; a donut has one series); ` +
	`facts (icon line) {"type":"facts","items":[{"icon":"clock","text":"3 min"},{"icon":"user","spans":[{"type":"user","user":"…"}]}]} (add "variant":"chips" for chips); ` +
	`progress {"type":"progress","items":[{"count":18,"color":"green","label":"passed"},{"count":1,"color":"red","label":"failed"}],"total":20,"text":{"type":"plain_text","text":"caption"}}; ` +
	`stats (number tiles, 1-6) {"type":"stats","items":[{"label":"Signups","value":"1,284","suffix":"/ 2","color":"green","badge":{"text":"↑ 12%","color":"green"}}]}; ` +
	`details (label/value rows) {"type":"details","items":[{"label":"Owner","text":"…"}]}; ` +
	`checklist {"type":"checklist","items":[{"status":"pass|fail|warn|skip|pending|running","text":"…","meta":"41s","detail":"error output"}]} (ideal for a live card you update); ` +
	`steps (pipeline, 2-8) {"type":"steps","items":[{"status":"pass","label":"Build","meta":"2m"}]}; ` +
	`timeline {"type":"timeline","items":[{"timestamp":1767225600,"color":"red","text":"Alert fired","detail":"…"}]}; ` +
	`people {"type":"people","items":[{"user":"<user id or email>","label":"On call"}]} (add "variant":"stack" and a text label for overlapping pictures); ` +
	`links {"type":"links","items":[{"icon":"file","text":"Runbook","label":"docs.example.com","url":"https://…"}]}; ` +
	`event {"type":"event","text":{"type":"plain_text","text":"Title"},"start":1767225600,"end":1767232800,"items":[facts items]}; ` +
	`list (general rows) {"type":"list","items":[{"icon":"file","color":"blue","text":"…","label":"second line","value":"€120","url":"https://…"},{"user":"<id or email>","text":"…"},{"status":"pass","text":"…"}],"footer":[{"label":"Total","value":"€1,152"}]} (one lead per row: icon, user or status; "variant":"plain" drops dividers); ` +
	`quote {"type":"quote","content":[nodes],"author":{"user":"…"} or {"text":"Name","label":"Role"},"rating":5}; ` +
	`record (one thing) {"type":"record","text":{"type":"plain_text","text":"Title"},"subtitle":"…","color":"blue","badge":{"text":"Open","color":"green"},"items":[{"label":"Owner","text":"…"}]} (give "start"/"end" for a date tile); ` +
	`bars (ranked) {"type":"bars","items":[{"text":"Alice","count":84,"value":"€84k"}]}; ` +
	`tabs (2-5 panes) {"type":"tabs","tabs":[{"label":"Summary","blocks":[…]},{"label":"Logs","blocks":[…]}]}; ` +
	`changes (before → after) {"type":"changes","items":[{"label":"Plan","from":"Team","to":"Business"}]}; ` +
	`options: details and record take "variant":"grid"; timeline takes "variant":"schedule" with "end" and "label" per item; ` +
	`list, checklist, timeline and details take "collapse_after":N; list and details rows take "copy":true; ` +
	`stats tiles take "spark":[numbers] and "progress":0-1; a divider takes "text"; date formats may use {relative}; ` +
	`icons are names like clock timer map-pin monitor smartphone server database user users git-branch git-commit rocket bug alert check x (an unknown one is refused with the full list); ` +
	`actions {"type":"actions","elements":[{"type":"button","text":{"type":"plain_text","text":"Open"},"url":"https://…"}]} ` +
	`or a built-in button {"type":"button","text":{"type":"plain_text","text":"Acknowledge"},"action_id":"ack","ex_action":"ack"|"vote"}. ` +
	"Colours: gray brown orange yellow green blue purple red. Emoji names are CLDR (light_bulb, white_check_mark, warning). " +
	"Not available to agents: images (attach the file instead), buttons or pickers that call an app, and allowed_users. " +
	"A refused layout comes back with the block and the rule it broke; fix that block and post again."

// AgentCardsDoc teaches a model the cards its posts may carry: a rich
// webhook's attachments, under the agent rules (service.AgentLayout). The
// runner's tool list carries the same text.
const AgentCardsDoc = "Optional coloured cards, drawn like a rich webhook's attachments. Use a card when the reply is a result " +
	"with an outcome worth seeing at a glance (tests passed or failed, a deploy, an incident, a review, a summary someone acts on), " +
	"usually one per post; never for chat, short answers or questions. With cards and no blocks, body is required: " +
	"the line above the cards, which notifications show. Max 10. A card: " +
	`{"color":"green","title":"Smoke tests","title_link":"https://…","title_meta":"2 of 2 · 3 min","badge":{"text":"Passed","color":"green"},` +
	`"header_style":"band","verdict":{"label":"Passed","value":"2/2"},"icon":"white_check_mark","pretext":"line above the card","text":"markdown",` +
	`"fields":[{"title":"Branch","value":"main","short":true}],"author_name":"…","author_link":"https://…","footer":"…","blocks":[any blocks kind]}; ` +
	"every key is optional. color (gray brown orange yellow green blue purple red) gives the card its coloured outline and status icon: " +
	"green passed, red failed, yellow or orange a warning, blue information. header_style \"band\" tints the title strip; " +
	"verdict puts the outcome in a coloured column on the left (give it a color); title_meta is a short summary right of the title (≤80 characters); " +
	"badge is a coloured label there; icon is an emoji name before the title. Cards hold no images (attach the file instead) " +
	"and their buttons follow the blocks' rules."

// AgentCardsRef points the other posting tools at post_message's cards doc.
const AgentCardsRef = "Optional coloured cards: the same as post_message's cards (its description lists every key)."

// agentCardsSchema is the cards property of a posting tool's input schema:
// the full doc on post_message, a pointer to it everywhere else.
func agentCardsSchema(full bool) map[string]any {
	doc := AgentCardsRef
	if full {
		doc = AgentCardsDoc
	}
	return map[string]any{
		"type":        "array",
		"items":       map[string]any{"type": "object"},
		"maxItems":    10,
		"description": doc,
	}
}

// AgentBlocksRef points the other posting tools at post_message's blocks
// doc: carrying the whole doc in every tool cost each run its tokens again.
const AgentBlocksRef = "Optional layout: the same blocks as post_message's blocks (its description lists every kind)."

// agentBlocksSchema is the blocks property of a posting tool's input schema:
// the full doc on post_message, a pointer to it everywhere else.
func agentBlocksSchema(full bool) map[string]any {
	doc := AgentBlocksRef
	if full {
		doc = AgentBlocksDoc
	}
	return map[string]any{
		"type":        "array",
		"items":       map[string]any{"type": "object"},
		"maxItems":    50,
		"description": doc,
	}
}

// UpdateMessageDoc describes update_message to a model. The runner's tool
// list carries the same text.
const UpdateMessageDoc = "Replace the text and layout of a message you already posted for this person, live for everyone: " +
	"a status card that fills in as you work (steps ticking off, a table gaining rows, a card turning green) instead of many posts. " +
	"Pass the [m:<id>] your post returned and the WHOLE new content (body, blocks and cards; what you leave out is gone). " +
	"Spends no post and alerts nobody, which is right: your first post alerted the person and they watch it fill in. " +
	"The message stays your reply and its report: progress and the final result go into it, never into a follow-up post " +
	"that repeats or summarises it; post anew only for something the reader doesn't have yet (a question, handing someone the turn). " +
	"Only your own messages for the same person can be updated."
