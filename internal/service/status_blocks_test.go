package service

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/DigitalTolk/ex/internal/model"
)

// sbTime is 1 January 2026, a valid Unix time for timelines, records and
// events.
const sbTime int64 = 1767254400

func sbLong(n int) string { return strings.Repeat("x", n) }

func sbItems(n int, it model.BlockItem) []model.BlockItem {
	out := make([]model.BlockItem, n)
	for i := range out {
		out[i] = it
	}
	return out
}

func sbFloat(v float64) *float64 { return &v }

// sbNorm normalizes blocks with richNormalizer, so alice@ex.test resolves to
// Alice and any other person stays as typed.
func sbNorm(t *testing.T, blocks ...model.Block) model.Blocks {
	t.Helper()
	out, err := richNormalizer().normalizeMessage(context.Background(), blocks, nil)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	return out
}

func sbText(spans []model.RichSpan) string { return model.RichSpansPlain(spans) }

func TestStatusBlocks_Facts(t *testing.T) {
	out := sbNorm(t,
		model.Block{Type: model.BlockFacts, Items: []model.BlockItem{
			{Icon: " clock ", Text: "3 min"},
			{Icon: "user", Text: ""}, // no text: skipped
			{Icon: "user", Spans: []model.RichSpan{{Type: model.RichSpanUser, User: "alice@ex.test"}}, Color: "green"},
			{Text: "no icon"},
		}},
		model.Block{Type: model.BlockFacts, Variant: model.FactsChips, Items: []model.BlockItem{{Text: "chip"}}},
		model.Block{Type: model.BlockFacts, Variant: model.FactsInline, Items: []model.BlockItem{{Text: " "}}},
		model.Block{Type: model.BlockFacts, Items: []model.BlockItem{{Text: ""}}}, // nothing left: dropped
	)
	if len(out) != 3 {
		t.Fatalf("blocks = %d, want the empty facts row dropped", len(out))
	}
	f := out[0]
	if f.Variant != model.FactsInline || len(f.Items) != 3 || f.BlockID != "b1" {
		t.Fatalf("facts = %+v", f)
	}
	if f.Items[0].Icon != "clock" || sbText(f.Items[0].Spans) != "3 min" || f.Items[0].Color != "" || f.Items[0].Text != "" {
		t.Fatalf("first fact = %+v, want the trimmed icon and its text as a span", f.Items[0])
	}
	if s := f.Items[1].Spans[0]; s.Type != model.RichSpanUser || s.User != "u-alice" || f.Items[1].Color != "green" {
		t.Fatalf("mention fact = %+v", f.Items[1])
	}
	if f.Items[2].Icon != "" {
		t.Fatalf("a fact without an icon keeps none: %+v", f.Items[2])
	}
	if out[1].Variant != model.FactsChips || out[2].Variant != model.FactsInline {
		t.Fatalf("variants = %q %q", out[1].Variant, out[2].Variant)
	}
}

func TestStatusBlocks_Progress(t *testing.T) {
	out := sbNorm(t,
		model.Block{Type: model.BlockProgress, Total: 10, Text: plain(" 4 of 10 "), Items: []model.BlockItem{
			{Count: 3, Label: " passed ", Color: "green"},
			{Count: 1},
		}},
		model.Block{Type: model.BlockProgress, Total: 5, Text: plain("  "), Items: []model.BlockItem{{Count: 0}}},
		model.Block{Type: model.BlockProgress, Items: []model.BlockItem{{Count: 2}}},
	)
	p := out[0]
	want := []model.BlockItem{{Count: 3, Label: "passed", Color: "green"}, {Count: 1, Color: "gray"}}
	if !reflect.DeepEqual(p.Items, want) || p.Total != 10 || p.Text == nil || p.Text.Text != "4 of 10" || p.Text.Type != model.TextPlain {
		t.Fatalf("progress = %+v", p)
	}
	if out[1].Text != nil || out[1].Total != 5 {
		t.Fatalf("a blank caption is dropped: %+v", out[1])
	}
	if out[2].Text != nil || out[2].Total != 0 {
		t.Fatalf("no caption, no total: %+v", out[2])
	}
}

func TestStatusBlocks_Stats(t *testing.T) {
	out := sbNorm(t, model.Block{Type: model.BlockStats, Items: []model.BlockItem{
		{Label: " Tests ", Value: " 120 ", Suffix: " ms ", Color: "green", Icon: "flask",
			Badge: &model.BlockBadge{Text: " +3% "}, Spark: []float64{1, 2, 3}, Progress: sbFloat(0.5)},
		{Label: "Platforms", Icons: []string{"monitor", " ", "smartphone"}, Badge: &model.BlockBadge{Text: " "},
			Progress: sbFloat(0)},
	}})
	tiles := out[0].Items
	a := tiles[0]
	if a.Label != "Tests" || a.Value != "120" || a.Suffix != "ms" || a.Color != "green" || a.Icon != "flask" {
		t.Fatalf("tile = %+v", a)
	}
	if a.Badge == nil || *a.Badge != (model.BlockBadge{Text: "+3%", Color: "gray"}) {
		t.Fatalf("badge = %+v, want trimmed text in gray", a.Badge)
	}
	if !reflect.DeepEqual(a.Spark, []float64{1, 2, 3}) || a.Progress == nil || *a.Progress != 0.5 {
		t.Fatalf("spark %v progress %v", a.Spark, a.Progress)
	}
	b := tiles[1]
	if !reflect.DeepEqual(b.Icons, []string{"monitor", "smartphone"}) || b.Badge != nil || b.Value != "" || b.Spark != nil {
		t.Fatalf("icon tile = %+v, want the blank icon and badge dropped", b)
	}
	// 0 is a goal not yet started, not "no goal".
	if b.Progress == nil || *b.Progress != 0 {
		t.Fatalf("progress 0 must stay: %v", b.Progress)
	}
}

func TestStatusBlocks_Details(t *testing.T) {
	out := sbNorm(t,
		model.Block{Type: model.BlockDetails, Variant: model.DetailsGrid, CollapseAfter: 3, Items: []model.BlockItem{
			{Label: " Branch ", Icon: "git-branch", Text: "main", Copy: true},
			{Label: " ", Text: ""}, // nothing in it: skipped
			{Label: "Only a label"},
			{Spans: []model.RichSpan{{Text: "only a value"}}},
		}},
		model.Block{Type: model.BlockDetails, Items: []model.BlockItem{{Label: "a", Text: "b"}}},
		model.Block{Type: model.BlockDetails, Items: []model.BlockItem{{}}}, // dropped
	)
	if len(out) != 2 {
		t.Fatalf("blocks = %d, want the empty details dropped", len(out))
	}
	d := out[0]
	if d.Variant != model.DetailsGrid || d.CollapseAfter != 3 || len(d.Items) != 3 {
		t.Fatalf("details = %+v", d)
	}
	if r := d.Items[0]; r.Label != "Branch" || r.Icon != "git-branch" || sbText(r.Spans) != "main" || !r.Copy {
		t.Fatalf("row = %+v", r)
	}
	if d.Items[1].Label != "Only a label" || len(d.Items[1].Spans) != 0 || sbText(d.Items[2].Spans) != "only a value" {
		t.Fatalf("label-only and value-only rows = %+v %+v", d.Items[1], d.Items[2])
	}
	if out[1].Variant != model.DetailsRows || out[1].CollapseAfter != 0 {
		t.Fatalf("default variant = %+v", out[1])
	}
}

func TestStatusBlocks_Checklist(t *testing.T) {
	out := sbNorm(t,
		model.Block{Type: model.BlockChecklist, CollapseAfter: 1, Items: []model.BlockItem{
			{Status: model.CheckPass, Text: "Lint", Meta: " 41s ", Detail: "  all good\n\t "},
			{Status: model.CheckRunning, Spans: []model.RichSpan{{Text: "Deploy", Bold: true}}},
		}},
		model.Block{Type: model.BlockChecklist}, // no items: dropped
	)
	if len(out) != 1 {
		t.Fatalf("blocks = %d, want the empty checklist dropped", len(out))
	}
	c := out[0]
	if c.CollapseAfter != 1 || len(c.Items) != 2 {
		t.Fatalf("checklist = %+v", c)
	}
	// Leading space in a detail is kept (it is monospace); trailing is not.
	if it := c.Items[0]; it.Status != model.CheckPass || sbText(it.Spans) != "Lint" || it.Meta != "41s" || it.Detail != "  all good" {
		t.Fatalf("item = %+v", it)
	}
	if it := c.Items[1]; it.Status != model.CheckRunning || !it.Spans[0].Bold {
		t.Fatalf("spans item = %+v", it)
	}
}

func TestStatusBlocks_Steps(t *testing.T) {
	out := sbNorm(t, model.Block{Type: model.BlockSteps, Items: []model.BlockItem{
		{Status: model.CheckPass, Label: " Build ", Meta: " 2m "},
		{Status: model.CheckPending, Label: "Deploy"},
	}})
	want := []model.BlockItem{{Status: model.CheckPass, Label: "Build", Meta: "2m"}, {Status: model.CheckPending, Label: "Deploy"}}
	if !reflect.DeepEqual(out[0].Items, want) {
		t.Fatalf("steps = %+v", out[0].Items)
	}
}

func TestStatusBlocks_Timeline(t *testing.T) {
	out := sbNorm(t,
		model.Block{Type: model.BlockTimeline, CollapseAfter: 5, Items: []model.BlockItem{
			{Timestamp: sbTime, Text: "Started"},
			{Timestamp: sbTime + 60, End: sbTime + 3600, Spans: []model.RichSpan{{Text: "Kickoff"}}, Color: "red",
				Label: " Room 1 ", Detail: " bring slides "},
		}},
		model.Block{Type: model.BlockTimeline, Variant: model.TimelineSchedule, Items: []model.BlockItem{{Timestamp: sbTime, Text: "Slot"}}},
		model.Block{Type: model.BlockTimeline, Variant: model.TimelineEvents}, // no entries: dropped
	)
	if len(out) != 2 {
		t.Fatalf("blocks = %d, want the empty timeline dropped", len(out))
	}
	tl := out[0]
	if tl.Variant != model.TimelineEvents || tl.CollapseAfter != 5 {
		t.Fatalf("timeline = %+v", tl)
	}
	if e := tl.Items[0]; e.Timestamp != sbTime || e.End != 0 || e.Color != "gray" || sbText(e.Spans) != "Started" {
		t.Fatalf("event = %+v", e)
	}
	if e := tl.Items[1]; e.End != sbTime+3600 || e.Color != "red" || e.Label != "Room 1" || e.Detail != "bring slides" {
		t.Fatalf("slot = %+v", e)
	}
	if out[1].Variant != model.TimelineSchedule {
		t.Fatalf("schedule variant = %q", out[1].Variant)
	}
}

func TestStatusBlocks_People(t *testing.T) {
	out := sbNorm(t,
		model.Block{Type: model.BlockPeople, Text: plain(" 2 reviewers "), Items: []model.BlockItem{
			{User: " alice@ex.test ", Label: " Lead "},
			{User: "Bob Smith"},
		}},
		model.Block{Type: model.BlockPeople, Variant: model.PeopleStack, Text: plain("  "), Items: []model.BlockItem{{User: "u-alice"}}},
		model.Block{Type: model.BlockPeople, Variant: model.PeopleStack}, // nobody: dropped
	)
	if len(out) != 2 {
		t.Fatalf("blocks = %d, want the empty people block dropped", len(out))
	}
	p := out[0]
	want := []model.BlockItem{{User: "u-alice", Name: "Alice", Label: "Lead"}, {Name: "Bob Smith"}}
	if p.Variant != model.PeopleList || !reflect.DeepEqual(p.Items, want) || p.Text == nil || p.Text.Text != "2 reviewers" {
		t.Fatalf("people = %+v", p)
	}
	if out[1].Variant != model.PeopleStack || out[1].Text != nil || out[1].Items[0].User != "u-alice" {
		t.Fatalf("stack = %+v", out[1])
	}
}

func TestStatusBlocks_List(t *testing.T) {
	out := sbNorm(t,
		model.Block{Type: model.BlockList, Variant: model.ListPlain, CollapseAfter: 2, Items: []model.BlockItem{
			{Icon: "rocket", Color: "blue", Text: "Deploy", Label: " prod ", Value: " 3m ", Copy: true},
			{URL: "https://ex.test/pr/1", Text: " PR #1 "},
			{Status: model.CheckFail, Spans: []model.RichSpan{{Text: "Lint"}}},
			{User: "alice@ex.test", Text: "Alice"},
		}, Footer: []model.BlockItem{
			{Label: " Subtotal ", Value: " 10 "},
			{Label: " ", Value: " "}, // empty: skipped
			{Label: "Total", Value: "12"},
		}},
		model.Block{Type: model.BlockList, Items: []model.BlockItem{{Text: "row"}}},
	)
	l := out[0]
	if l.Variant != model.ListPlain || l.CollapseAfter != 2 || len(l.Items) != 4 {
		t.Fatalf("list = %+v", l)
	}
	if r := l.Items[0]; r.Icon != "rocket" || r.Color != "blue" || sbText(r.Spans) != "Deploy" || r.Label != "prod" || r.Value != "3m" || !r.Copy {
		t.Fatalf("icon row = %+v", r)
	}
	// A linked row keeps its title as plain text, never spans.
	if r := l.Items[1]; r.URL != "https://ex.test/pr/1" || r.Text != "PR #1" || r.Spans != nil {
		t.Fatalf("link row = %+v", r)
	}
	if r := l.Items[2]; r.Status != model.CheckFail || r.Icon != "" {
		t.Fatalf("status row = %+v", r)
	}
	if r := l.Items[3]; r.User != "u-alice" || r.Name != "Alice" {
		t.Fatalf("person row = %+v", r)
	}
	want := []model.BlockItem{{Label: "Subtotal", Value: "10"}, {Label: "Total", Value: "12"}}
	if !reflect.DeepEqual(l.Footer, want) {
		t.Fatalf("footer = %+v", l.Footer)
	}
	if out[1].Variant != model.ListDivided || out[1].Footer != nil {
		t.Fatalf("default list = %+v", out[1])
	}
}

func TestStatusBlocks_Record(t *testing.T) {
	out := sbNorm(t,
		model.Block{Type: model.BlockRecord, Text: plain(" Lead: ACME "), Subtitle: " Inbound ", Icon: ":Rocket:",
			Badge: &model.BlockBadge{Text: "HOT", Color: "red"}, Variant: model.DetailsGrid,
			Items: []model.BlockItem{{Label: "Owner", Text: "Alice"}}},
		model.Block{Type: model.BlockRecord, Text: plain("Standup"), Color: "blue", Start: sbTime, End: sbTime + 900},
		model.Block{Type: model.BlockRecord, Text: plain("Open ended"), Start: sbTime},
	)
	r := out[0]
	if r.Text.Text != "Lead: ACME" || r.Text.Type != model.TextPlain || r.Subtitle != "Inbound" || r.Icon != "rocket" || r.Color != "gray" {
		t.Fatalf("record = %+v", r)
	}
	if *r.Badge != (model.BlockBadge{Text: "HOT", Color: "red"}) || r.Variant != model.DetailsGrid || len(r.Items) != 1 || r.Items[0].Label != "Owner" {
		t.Fatalf("record badge and rows = %+v", r)
	}
	if r.Start != 0 || r.End != 0 {
		t.Fatalf("an undated record has no times: %+v", r)
	}
	if d := out[1]; d.Start != sbTime || d.End != sbTime+900 || d.Color != "blue" || d.Icon != "" || d.Items != nil || d.Variant != model.DetailsRows {
		t.Fatalf("dated record = %+v", d)
	}
	if d := out[2]; d.Start != sbTime || d.End != 0 {
		t.Fatalf("open ended record = %+v", d)
	}
}

func TestStatusBlocks_Quote(t *testing.T) {
	words := []model.RichNode{para(txt("Great service"))}
	out := sbNorm(t,
		model.Block{Type: model.BlockQuote, Content: words, Rating: 5, Author: &model.BlockItem{User: " alice@ex.test ", Label: " CTO "}},
		model.Block{Type: model.BlockQuote, Content: words, Author: &model.BlockItem{Text: " Jane Doe "}},
		model.Block{Type: model.BlockQuote, Content: words, Author: &model.BlockItem{User: " "}},
		model.Block{Type: model.BlockQuote, Content: words},
	)
	q := out[0]
	if q.Rating != 5 || model.RichTextPlain(q.Content) != "Great service" {
		t.Fatalf("quote = %+v", q)
	}
	if !reflect.DeepEqual(*q.Author, model.BlockItem{User: "u-alice", Name: "Alice", Label: "CTO"}) {
		t.Fatalf("ex author = %+v", q.Author)
	}
	if !reflect.DeepEqual(*out[1].Author, model.BlockItem{Name: "Jane Doe"}) {
		t.Fatalf("outside author = %+v", out[1].Author)
	}
	if out[2].Author != nil || out[3].Author != nil {
		t.Fatalf("a blank author is dropped: %+v %+v", out[2].Author, out[3].Author)
	}
}

func TestStatusBlocks_Bars(t *testing.T) {
	out := sbNorm(t,
		model.Block{Type: model.BlockBars, Text: plain(" Top errors "), Unit: " ms ", Items: []model.BlockItem{
			{Text: " api ", Count: 12, Value: " 12k "},
			{Text: "web", Count: 0, Color: "red"},
		}},
		model.Block{Type: model.BlockBars, Text: plain(" "), Items: []model.BlockItem{{Text: "one", Count: 1}}},
	)
	b := out[0]
	want := []model.BlockItem{{Text: "api", Count: 12, Value: "12k", Color: "blue"}, {Text: "web", Color: "red"}}
	if !reflect.DeepEqual(b.Items, want) || b.Unit != "ms" || b.Text.Text != "Top errors" {
		t.Fatalf("bars = %+v", b)
	}
	if out[1].Text != nil || out[1].Unit != "" {
		t.Fatalf("a blank title is dropped: %+v", out[1])
	}
}

func TestStatusBlocks_Changes(t *testing.T) {
	out := sbNorm(t, model.Block{Type: model.BlockChanges, Items: []model.BlockItem{
		{Label: " Status ", From: " open ", To: " closed "},
		{Label: "Owner", To: "Alice"},
		{Label: "Tag", From: "beta"},
	}})
	want := []model.BlockItem{{Label: "Status", From: "open", To: "closed"}, {Label: "Owner", To: "Alice"}, {Label: "Tag", From: "beta"}}
	if !reflect.DeepEqual(out[0].Items, want) {
		t.Fatalf("changes = %+v", out[0].Items)
	}
}

func TestStatusBlocks_DividerLabel(t *testing.T) {
	out := sbNorm(t,
		model.Block{Type: model.BlockDivider, Text: plain(" Logs ")},
		model.Block{Type: model.BlockDivider, Text: plain("  ")},
		model.Block{Type: model.BlockDivider},
	)
	if out[0].Text == nil || out[0].Text.Text != "Logs" || out[0].Text.Type != model.TextPlain {
		t.Fatalf("labelled divider = %+v", out[0])
	}
	if out[1].Text != nil || out[2].Text != nil {
		t.Fatalf("a blank label is dropped: %+v %+v", out[1], out[2])
	}
}

func TestStatusBlocks_Tabs(t *testing.T) {
	out := sbNorm(t, model.Block{Type: model.BlockTabs, Tabs: []model.BlockTab{
		{Label: " Summary ", Blocks: model.Blocks{{Type: model.BlockStats, Items: []model.BlockItem{{Label: "Tests", Value: "12"}}}}},
		{Label: "Logs", Blocks: model.Blocks{richPara("panic"), richPara("")}},
	}})
	tabs := out[0].Tabs
	if len(tabs) != 2 || tabs[0].Label != "Summary" || tabs[1].Label != "Logs" {
		t.Fatalf("tabs = %+v", tabs)
	}
	// The empty paragraph is dropped; the panes' blocks take IDs like any
	// other block, before the tabs block itself.
	if len(tabs[1].Blocks) != 1 || tabs[0].Blocks[0].BlockID != "b1" || tabs[1].Blocks[0].BlockID != "b2" || out[0].BlockID != "b3" {
		t.Fatalf("pane blocks = %+v / %+v, tabs id %q", tabs[0].Blocks, tabs[1].Blocks, out[0].BlockID)
	}
}

func TestStatusBlocks_ReadyMadeLayouts(t *testing.T) {
	words := []model.RichNode{para(txt("Loved it"))}
	out := sbNorm(t,
		model.Block{Type: model.BlockLinks, Items: []model.BlockItem{{URL: "https://ex.test/docs", Text: "Docs", Icon: "file", Label: "ex.test"}}},
		model.Block{Type: model.BlockLineItems, Items: []model.BlockItem{{Text: "Seat", Label: "x2", Value: "€20"}},
			Totals: []model.BlockItem{{Label: "Total", Value: "€20"}}},
		model.Block{Type: model.BlockAgenda, Items: []model.BlockItem{
			{Timestamp: sbTime, End: sbTime + 3600, Text: "Kickoff"},
			{Timestamp: sbTime + 7200, Text: "Lunch", Color: "green"},
		}},
		model.Block{Type: model.BlockEvent, Text: plain(" Offsite "), Start: sbTime, End: sbTime + 3600,
			Items: []model.BlockItem{{Icon: "map-pin", Text: "Stockholm"}}},
		model.Block{Type: model.BlockReview, Content: words, Rating: 4},
	)
	if len(out) != 5 {
		t.Fatalf("blocks = %d", len(out))
	}
	links := out[0]
	if links.Type != model.BlockLinks || links.Variant != "" || links.Items[0].URL != "https://ex.test/docs" || links.Items[0].Icon != "file" {
		t.Fatalf("links = %+v", links)
	}
	lines := out[1]
	if lines.Type != model.BlockLineItems || lines.Variant != "" || lines.Footer != nil ||
		!reflect.DeepEqual(lines.Totals, []model.BlockItem{{Label: "Total", Value: "€20"}}) || lines.Items[0].Value != "€20" {
		t.Fatalf("line items = %+v", lines)
	}
	agenda := out[2]
	if agenda.Variant != "" || agenda.Items[0].Color != "blue" || agenda.Items[1].Color != "green" || agenda.Items[0].End != sbTime+3600 {
		t.Fatalf("agenda = %+v", agenda)
	}
	ev := out[3]
	if ev.Text.Text != "Offsite" || ev.Start != sbTime || ev.End != sbTime+3600 || len(ev.Items) != 1 || ev.Items[0].Icon != "map-pin" || ev.Variant != "" {
		t.Fatalf("event = %+v", ev)
	}
	if rv := out[4]; rv.Type != model.BlockReview || rv.Rating != 4 || rv.Author != nil {
		t.Fatalf("review = %+v", rv)
	}
}

func TestStatusBlocks_LinkButton(t *testing.T) {
	link := btn("open", "Open run")
	link.Style, link.URL = model.ButtonLink, "https://ci.ex.test/run/1"
	out := sbNorm(t, model.Block{Type: model.BlockActions, Elements: []model.BlockElement{link}})
	if e := out[0].Elements[0]; e.Style != model.ButtonLink || e.URL != "https://ci.ex.test/run/1" {
		t.Fatalf("link button = %+v", e)
	}
}

// {relative} reads as "in 3 days" in each reader's language.
func TestRichDate_RelativeToken(t *testing.T) {
	got, err := normalizeRich(t, para(model.RichSpan{Type: model.RichSpanDate, Timestamp: sbTime, Format: "due {relative}"}))
	if err != nil || got[0].Spans[0].Format != "due {relative}" {
		t.Fatalf("relative date = %+v %v", got, err)
	}
}

func TestStatusBlocks_Refusals(t *testing.T) {
	one := func(b model.Block) model.Blocks { return model.Blocks{b} }
	facts := func(it ...model.BlockItem) model.Blocks { return one(model.Block{Type: model.BlockFacts, Items: it}) }
	prog := func(total float64, it ...model.BlockItem) model.Blocks {
		return one(model.Block{Type: model.BlockProgress, Total: total, Items: it})
	}
	stat := func(it model.BlockItem) model.Blocks {
		return one(model.Block{Type: model.BlockStats, Items: []model.BlockItem{it}})
	}
	details := func(it ...model.BlockItem) model.Blocks { return one(model.Block{Type: model.BlockDetails, Items: it}) }
	check := func(it model.BlockItem) model.Blocks {
		return one(model.Block{Type: model.BlockChecklist, Items: []model.BlockItem{it}})
	}
	pass := model.BlockItem{Status: model.CheckPass, Text: "ok"}
	steps := func(it model.BlockItem) model.Blocks {
		return one(model.Block{Type: model.BlockSteps, Items: []model.BlockItem{{Status: model.CheckPass, Label: "a"}, it}})
	}
	entry := model.BlockItem{Timestamp: sbTime, Text: "e"}
	timeline := func(it model.BlockItem) model.Blocks {
		return one(model.Block{Type: model.BlockTimeline, Items: []model.BlockItem{it}})
	}
	people := func(it model.BlockItem) model.Blocks {
		return one(model.Block{Type: model.BlockPeople, Items: []model.BlockItem{it}})
	}
	list := func(it model.BlockItem) model.Blocks {
		return one(model.Block{Type: model.BlockList, Items: []model.BlockItem{it}})
	}
	row := model.BlockItem{Text: "row"}
	footer := func(f ...model.BlockItem) model.Blocks {
		return one(model.Block{Type: model.BlockList, Items: []model.BlockItem{row}, Footer: f})
	}
	record := func(mut func(*model.Block)) model.Blocks {
		b := model.Block{Type: model.BlockRecord, Text: plain("Lead")}
		mut(&b)
		return one(b)
	}
	words := []model.RichNode{para(txt("words"))}
	quote := func(mut func(*model.Block)) model.Blocks {
		b := model.Block{Type: model.BlockQuote, Content: words}
		mut(&b)
		return one(b)
	}
	bar := model.BlockItem{Text: "api", Count: 1}
	bars := func(mut func(*model.Block)) model.Blocks {
		b := model.Block{Type: model.BlockBars, Items: []model.BlockItem{bar}}
		mut(&b)
		return one(b)
	}
	change := func(it model.BlockItem) model.Blocks {
		return one(model.Block{Type: model.BlockChanges, Items: []model.BlockItem{it}})
	}
	pane := func(label string, blocks ...model.Block) model.BlockTab {
		return model.BlockTab{Label: label, Blocks: blocks}
	}
	good := pane("ok", richPara("x"))
	tabs := func(ts ...model.BlockTab) model.Blocks { return one(model.Block{Type: model.BlockTabs, Tabs: ts}) }
	link := model.BlockItem{URL: "https://ex.test", Text: "Docs"}
	event := func(mut func(*model.Block)) model.Blocks {
		b := model.Block{Type: model.BlockEvent, Text: plain("Offsite"), Start: sbTime}
		mut(&b)
		return one(b)
	}
	tooManyTabs := make([]model.BlockTab, maxTabs+1)
	for i := range tooManyTabs {
		tooManyTabs[i] = good
	}

	for _, tc := range []struct {
		name   string
		blocks model.Blocks
		want   string
	}{
		// facts
		{"facts: too many", facts(sbItems(maxFactsItems+1, row)...), "blocks[0].items: a facts row holds at most 12 items"},
		{"facts: bad variant", one(model.Block{Type: model.BlockFacts, Variant: "grid"}), "blocks[0].variant: facts are inline or chips"},
		{"facts: text and spans", facts(model.BlockItem{Text: "a", Spans: []model.RichSpan{txt("b")}}), "blocks[0].items[0]: an item has text or spans, not both"},
		{"facts: bad icon", facts(model.BlockItem{Text: "a", Icon: "unicorn"}), "blocks[0].items[0].icon: icon must be one of activity, alert"},
		{"facts: bad colour", facts(model.BlockItem{Text: "a", Color: "pink"}), "blocks[0].items[0].color: colour must be one of"},
		{"facts: bad span", facts(model.BlockItem{Spans: []model.RichSpan{{Text: "a", Link: "javascript:x"}}}), "link must be an http"},

		// progress
		{"progress: no parts", prog(1), "blocks[0].items: a progress bar has 1 to 6 parts"},
		{"progress: too many parts", prog(0, sbItems(maxProgressItems+1, model.BlockItem{Count: 1})...), "a progress bar has 1 to 6 parts"},
		{"progress: negative count", prog(0, model.BlockItem{Count: -1}), "blocks[0].items[0].count: a part's count is 0 to"},
		{"progress: NaN count", prog(0, model.BlockItem{Count: math.NaN()}), "a part's count is 0 to"},
		{"progress: huge count", prog(0, model.BlockItem{Count: maxProgressValue * 10}), "a part's count is 0 to"},
		{"progress: long label", prog(0, model.BlockItem{Count: 1, Label: sbLong(maxItemLabelChars + 1)}), "items[0].label: at most 60 characters"},
		{"progress: bad colour", prog(0, model.BlockItem{Count: 1, Color: "pink"}), "items[0].color: colour must be"},
		{"progress: negative total", prog(-1, model.BlockItem{Count: 1}), "blocks[0].total: total is 0 to"},
		{"progress: NaN total", prog(math.NaN(), model.BlockItem{Count: 1}), "total is 0 to"},
		{"progress: huge total", prog(maxProgressValue*10, model.BlockItem{Count: 1}), "total is 0 to"},
		{"progress: total under the parts", prog(2, model.BlockItem{Count: 3}), "the parts add up to more than total"},
		{"progress: nothing counted", prog(0, model.BlockItem{Count: 0}), "a progress bar needs a count above zero, or a total"},
		{"progress: long caption", one(model.Block{Type: model.BlockProgress, Items: []model.BlockItem{{Count: 1}}, Text: plain(sbLong(maxProgressCaption + 1))}), "blocks[0].text: at most 150 characters"},

		// stats
		{"stats: none", one(model.Block{Type: model.BlockStats}), "blocks[0].items: stats hold 1 to 6 tiles"},
		{"stats: too many", one(model.Block{Type: model.BlockStats, Items: sbItems(maxStatsItems+1, model.BlockItem{Value: "1"})}), "stats hold 1 to 6 tiles"},
		{"stats: long label", stat(model.BlockItem{Value: "1", Label: sbLong(maxItemLabelChars + 1)}), "items[0].label: at most 60"},
		{"stats: long value", stat(model.BlockItem{Value: sbLong(maxStatValueChars + 1)}), "items[0].value: at most 24"},
		{"stats: long suffix", stat(model.BlockItem{Value: "1", Suffix: sbLong(maxStatSuffixChars + 1)}), "items[0].suffix: at most 16"},
		{"stats: bad colour", stat(model.BlockItem{Value: "1", Color: "pink"}), "items[0].color: colour must be"},
		{"stats: bad icon", stat(model.BlockItem{Value: "1", Icon: "unicorn"}), "items[0].icon: icon must be one of"},
		{"stats: too many icons", stat(model.BlockItem{Icons: []string{"x", "x", "x", "x", "x"}}), "items[0].icons: a tile shows at most 4 icons"},
		{"stats: bad icon in a row", stat(model.BlockItem{Icons: []string{"x", "unicorn"}}), "items[0].icons[1]: icon must be one of"},
		{"stats: long badge", stat(model.BlockItem{Value: "1", Badge: &model.BlockBadge{Text: sbLong(maxBadgeChars + 1)}}), "items[0].badge.text: at most 24"},
		{"stats: bad badge colour", stat(model.BlockItem{Value: "1", Badge: &model.BlockBadge{Text: "up", Color: "pink"}}), "items[0].badge.color: colour must be"},
		{"stats: spark of one", stat(model.BlockItem{Value: "1", Spark: []float64{1}}), "items[0].spark: a trend line has 2 to 30 values"},
		{"stats: spark too long", stat(model.BlockItem{Value: "1", Spark: make([]float64, maxSparkValues+1)}), "a trend line has 2 to 30 values"},
		{"stats: NaN spark", stat(model.BlockItem{Value: "1", Spark: []float64{1, math.NaN()}}), "items[0].spark[1]: a value is a number up to"},
		{"stats: infinite spark", stat(model.BlockItem{Value: "1", Spark: []float64{math.Inf(1), 1}}), "spark[0]: a value is a number"},
		{"stats: huge spark", stat(model.BlockItem{Value: "1", Spark: []float64{1, -maxChartValue * 10}}), "spark[1]: a value is a number"},
		{"stats: progress over 1", stat(model.BlockItem{Value: "1", Progress: sbFloat(1.5)}), "items[0].progress: progress is 0 to 1"},
		{"stats: negative progress", stat(model.BlockItem{Value: "1", Progress: sbFloat(-0.1)}), "progress is 0 to 1"},
		{"stats: NaN progress", stat(model.BlockItem{Value: "1", Progress: sbFloat(math.NaN())}), "progress is 0 to 1"},
		{"stats: empty tile", stat(model.BlockItem{Label: "Tests", Icons: []string{" "}}), "items[0]: a tile needs a value or icons"},

		// details
		{"details: too many", details(sbItems(maxDetailsItems+1, row)...), "blocks[0].items: details hold at most 20 rows"},
		{"details: bad variant", one(model.Block{Type: model.BlockDetails, Variant: "table"}), "blocks[0].variant: details are rows or grid"},
		{"details: long label", details(model.BlockItem{Label: sbLong(maxItemLabelChars + 1)}), "items[0].label: at most 60"},
		{"details: text and spans", details(model.BlockItem{Label: "a", Text: "b", Spans: []model.RichSpan{txt("c")}}), "an item has text or spans, not both"},
		{"details: bad icon", details(model.BlockItem{Label: "a", Icon: "unicorn"}), "items[0].icon: icon must be"},
		{"details: collapse too far", one(model.Block{Type: model.BlockDetails, Items: []model.BlockItem{row}, CollapseAfter: maxCollapseAfter + 1}), "blocks[0].collapse_after: collapse_after is 1 to 50"},

		// checklist
		{"checklist: too many", one(model.Block{Type: model.BlockChecklist, Items: sbItems(maxChecklistItems+1, pass)}), "a checklist holds at most 50 items"},
		{"checklist: bad status", check(model.BlockItem{Status: "ok", Text: "a"}), "items[0].status: status is pass, fail, warn, skip, pending or running"},
		{"checklist: text and spans", check(model.BlockItem{Status: model.CheckPass, Text: "a", Spans: []model.RichSpan{txt("b")}}), "not both"},
		{"checklist: no text", check(model.BlockItem{Status: model.CheckPass}), "items[0]: an item needs text"},
		{"checklist: long meta", check(model.BlockItem{Status: model.CheckPass, Text: "a", Meta: sbLong(maxCheckMetaChars + 1)}), "items[0].meta: at most 24"},
		{"checklist: long detail", check(model.BlockItem{Status: model.CheckPass, Text: "a", Detail: sbLong(maxCheckDetailChar + 1)}), "items[0].detail: a detail is at most 1000 characters"},
		{"checklist: negative collapse", one(model.Block{Type: model.BlockChecklist, Items: []model.BlockItem{pass}, CollapseAfter: -1}), "collapse_after is 1 to 50"},

		// steps
		{"steps: one stage", one(model.Block{Type: model.BlockSteps, Items: []model.BlockItem{{Status: model.CheckPass, Label: "a"}}}), "blocks[0].items: steps hold 2 to 8 stages"},
		{"steps: too many", one(model.Block{Type: model.BlockSteps, Items: sbItems(maxSteps+1, model.BlockItem{Status: model.CheckPass, Label: "a"})}), "steps hold 2 to 8 stages"},
		{"steps: bad status", steps(model.BlockItem{Status: "done", Label: "b"}), "items[1].status: status is pass"},
		{"steps: long label", steps(model.BlockItem{Status: model.CheckPass, Label: sbLong(maxStepLabelChars + 1)}), "items[1].label: at most 40"},
		{"steps: no label", steps(model.BlockItem{Status: model.CheckPass, Label: " "}), "items[1]: a stage needs a label"},
		{"steps: long meta", steps(model.BlockItem{Status: model.CheckPass, Label: "b", Meta: sbLong(maxCheckMetaChars + 1)}), "items[1].meta: at most 24"},

		// timeline
		{"timeline: too many", one(model.Block{Type: model.BlockTimeline, Items: sbItems(maxTimelineItems+1, entry)}), "a timeline holds at most 30 entries"},
		{"timeline: bad variant", one(model.Block{Type: model.BlockTimeline, Variant: "gantt"}), "blocks[0].variant: a timeline is events or schedule"},
		{"timeline: no time", timeline(model.BlockItem{Text: "e"}), "items[0].timestamp: an entry needs a time in Unix seconds"},
		{"timeline: time too late", timeline(model.BlockItem{Timestamp: maxRichDateTimestamp + 1, Text: "e"}), "an entry needs a time"},
		{"timeline: end before start", timeline(model.BlockItem{Timestamp: sbTime, End: sbTime - 1, Text: "e"}), "items[0].end: end is after the start, within a week"},
		{"timeline: slot over a week", timeline(model.BlockItem{Timestamp: sbTime, End: sbTime + maxScheduleSlot + 1, Text: "e"}), "end is after the start, within a week"},
		{"timeline: text and spans", timeline(model.BlockItem{Timestamp: sbTime, Text: "e", Spans: []model.RichSpan{txt("f")}}), "not both"},
		{"timeline: no text", timeline(model.BlockItem{Timestamp: sbTime}), "items[0]: an entry needs text"},
		{"timeline: bad colour", timeline(model.BlockItem{Timestamp: sbTime, Text: "e", Color: "pink"}), "items[0].color: colour must be"},
		{"timeline: long label", timeline(model.BlockItem{Timestamp: sbTime, Text: "e", Label: sbLong(maxItemLabelChars + 1)}), "items[0].label: at most 60"},
		{"timeline: long detail", timeline(model.BlockItem{Timestamp: sbTime, Text: "e", Detail: sbLong(maxTimelineDetail + 1)}), "items[0].detail: at most 300"},
		{"timeline: collapse too far", one(model.Block{Type: model.BlockTimeline, Items: []model.BlockItem{entry}, CollapseAfter: maxCollapseAfter + 1}), "collapse_after is 1 to 50"},

		// people
		{"people: too many", one(model.Block{Type: model.BlockPeople, Items: sbItems(maxPeopleItems+1, model.BlockItem{User: "u-alice"})}), "people hold at most 20 people"},
		{"people: bad variant", one(model.Block{Type: model.BlockPeople, Variant: "grid"}), "blocks[0].variant: people are a list or a stack"},
		{"people: long role", people(model.BlockItem{User: "u-alice", Label: sbLong(maxItemLabelChars + 1)}), "items[0].label: at most 60"},
		{"people: nobody named", people(model.BlockItem{User: " "}), "items[0].user: a mention names who or what it mentions"},
		{"people: reference too long", people(model.BlockItem{User: sbLong(maxItemLabelChars*4 + 1)}), "items[0].user: a person is an ex user ID or an email"},
		{"people: long caption", one(model.Block{Type: model.BlockPeople, Items: []model.BlockItem{{User: "u-alice"}}, Text: plain(sbLong(maxProgressCaption + 1))}), "blocks[0].text: at most 150"},

		// list
		{"list: no rows", one(model.Block{Type: model.BlockList}), "blocks[0].items: a list holds 1 to 50 rows"},
		{"list: too many rows", one(model.Block{Type: model.BlockList, Items: sbItems(maxListItems+1, row)}), "a list holds 1 to 50 rows"},
		{"list: bad variant", one(model.Block{Type: model.BlockList, Variant: "cards", Items: []model.BlockItem{row}}), "blocks[0].variant: a list is divided or plain"},
		{"list: script url", list(model.BlockItem{URL: "javascript:alert(1)", Text: "x"}), "items[0].url: url must be an http or https address of at most 3000 characters"},
		{"list: long url", list(model.BlockItem{URL: "https://ex.test/" + sbLong(maxLinkURLChars), Text: "x"}), "items[0].url: url must be"},
		{"list: url with spans", list(model.BlockItem{URL: "https://ex.test", Spans: []model.RichSpan{txt("x")}}), "items[0]: a row with a url takes text, not spans"},
		{"list: url with long title", list(model.BlockItem{URL: "https://ex.test", Text: sbLong(maxListTitleChars + 1)}), "items[0].text: at most 150"},
		{"list: url without title", list(model.BlockItem{URL: "https://ex.test", Text: " "}), "items[0]: a row needs text"},
		{"list: text and spans", list(model.BlockItem{Text: "a", Spans: []model.RichSpan{txt("b")}}), "not both"},
		{"list: no text", list(model.BlockItem{Label: "only a second line"}), "items[0]: a row needs text"},
		{"list: two leads", list(model.BlockItem{Text: "a", Icon: "user", User: "u-alice"}), "items[0]: a row leads with one of icon, user or status"},
		{"list: icon and status", list(model.BlockItem{Text: "a", Icon: "user", Status: model.CheckPass}), "leads with one of icon, user or status"},
		{"list: bad icon", list(model.BlockItem{Text: "a", Icon: "unicorn"}), "items[0].icon: icon must be"},
		{"list: bad status", list(model.BlockItem{Text: "a", Status: "green"}), "items[0].status: status is pass"},
		{"list: nobody named", list(model.BlockItem{Text: "a", User: " "}), "items[0].user: a mention names who"},
		{"list: bad colour", list(model.BlockItem{Text: "a", Color: "pink"}), "items[0].color: colour must be"},
		{"list: long second line", list(model.BlockItem{Text: "a", Label: sbLong(maxListTitleChars + 1)}), "items[0].label: at most 150"},
		{"list: long value", list(model.BlockItem{Text: "a", Value: sbLong(maxListValueChars + 1)}), "items[0].value: at most 32"},
		{"list: collapse too far", one(model.Block{Type: model.BlockList, Items: []model.BlockItem{row}, CollapseAfter: maxCollapseAfter + 1}), "collapse_after is 1 to 50"},
		{"list: too many footer rows", footer(sbItems(maxListFooter+1, model.BlockItem{Label: "a"})...), "blocks[0].footer: at most 6 footer rows"},
		{"list: long footer label", footer(model.BlockItem{Label: sbLong(maxItemLabelChars + 1)}), "footer[0].label: at most 60"},
		{"list: long footer value", footer(model.BlockItem{Label: "a", Value: sbLong(maxListValueChars + 1)}), "footer[0].value: at most 32"},

		// record
		{"record: no title", record(func(b *model.Block) { b.Text = nil }), "blocks[0].text: a record needs a title"},
		{"record: blank title", record(func(b *model.Block) { b.Text = plain(" ") }), "a record needs a title"},
		{"record: long title", record(func(b *model.Block) { b.Text = plain(sbLong(maxRecordTitleChars + 1)) }), "blocks[0].text: at most 150"},
		{"record: long subtitle", record(func(b *model.Block) { b.Subtitle = sbLong(maxRecordSubtitle + 1) }), "blocks[0].subtitle: at most 150"},
		{"record: bad icon", record(func(b *model.Block) { b.Icon = "not an emoji" }), "blocks[0].icon: an icon is an emoji"},
		{"record: bad colour", record(func(b *model.Block) { b.Color = "pink" }), "blocks[0].color: colour must be"},
		{"record: bad badge", record(func(b *model.Block) { b.Badge = &model.BlockBadge{Text: sbLong(maxBadgeChars + 1)} }), "blocks[0].badge.text: at most 24"},
		{"record: end without start", record(func(b *model.Block) { b.End = sbTime }), "blocks[0].start: start is a time in Unix seconds"},
		{"record: start too late", record(func(b *model.Block) { b.Start = maxRichDateTimestamp + 1 }), "start is a time in Unix seconds"},
		{"record: end before start", record(func(b *model.Block) { b.Start, b.End = sbTime, sbTime-1 }), "blocks[0].end: end is after start, within a year"},
		{"record: over a year", record(func(b *model.Block) { b.Start, b.End = sbTime, sbTime+maxRecordSpan+1 }), "end is after start, within a year"},
		{"record: too many rows", record(func(b *model.Block) { b.Items = sbItems(maxRecordRows+1, model.BlockItem{Label: "a"}) }), "blocks[0].items: a record shows at most 12 rows"},
		{"record: bad row", record(func(b *model.Block) { b.Items = []model.BlockItem{{Label: "a", Icon: "unicorn"}} }), "items[0].icon: icon must be"},
		{"record: bad variant", record(func(b *model.Block) { b.Variant = "table" }), "details are rows or grid"},

		// quote
		{"quote: bad words", quote(func(b *model.Block) {
			b.Content = []model.RichNode{{Type: model.RichHeading, Level: 9, Spans: []model.RichSpan{txt("h")}}}
		}), "a heading's level is 1, 2 or 3"},
		{"quote: no words", quote(func(b *model.Block) { b.Content = nil }), "blocks[0].content: a quote needs its words"},
		{"quote: six stars", quote(func(b *model.Block) { b.Rating = 6 }), "blocks[0].rating: a rating is 1 to 5 stars, or 0 for none"},
		{"quote: negative rating", quote(func(b *model.Block) { b.Rating = -1 }), "a rating is 1 to 5 stars"},
		{"quote: long role", quote(func(b *model.Block) { b.Author = &model.BlockItem{Text: "Jane", Label: sbLong(maxItemLabelChars + 1)} }), "blocks[0].author.label: at most 60"},
		{"quote: reference too long", quote(func(b *model.Block) { b.Author = &model.BlockItem{User: sbLong(maxItemLabelChars*4 + 1)} }), "blocks[0].author.user: a person is an ex user ID or an email"},
		{"quote: long name", quote(func(b *model.Block) { b.Author = &model.BlockItem{Text: sbLong(maxItemLabelChars + 1)} }), "blocks[0].author.text: at most 60"},

		// bars
		{"bars: none", bars(func(b *model.Block) { b.Items = nil }), "blocks[0].items: bars hold 1 to 15 rows"},
		{"bars: too many", bars(func(b *model.Block) { b.Items = sbItems(maxBarsItems+1, bar) }), "bars hold 1 to 15 rows"},
		{"bars: long unit", bars(func(b *model.Block) { b.Unit = sbLong(maxChartUnitChars + 1) }), "blocks[0].unit: a unit is at most 8 characters"},
		{"bars: long label", bars(func(b *model.Block) { b.Items = []model.BlockItem{{Text: sbLong(maxItemLabelChars + 1)}} }), "items[0].text: at most 60"},
		{"bars: no label", bars(func(b *model.Block) { b.Items = []model.BlockItem{{Text: " ", Count: 1}} }), "items[0]: a bar needs a label"},
		{"bars: negative count", bars(func(b *model.Block) { b.Items = []model.BlockItem{{Text: "a", Count: -1}} }), "items[0].count: a count is 0 to"},
		{"bars: NaN count", bars(func(b *model.Block) { b.Items = []model.BlockItem{{Text: "a", Count: math.NaN()}} }), "a count is 0 to"},
		{"bars: huge count", bars(func(b *model.Block) { b.Items = []model.BlockItem{{Text: "a", Count: maxProgressValue * 10}} }), "a count is 0 to"},
		{"bars: long value", bars(func(b *model.Block) { b.Items = []model.BlockItem{{Text: "a", Value: sbLong(maxStatValueChars + 1)}} }), "items[0].value: at most 24"},
		{"bars: bad colour", bars(func(b *model.Block) { b.Items = []model.BlockItem{{Text: "a", Color: "pink"}} }), "items[0].color: colour must be"},
		{"bars: long title", bars(func(b *model.Block) { b.Text = plain(sbLong(maxChartTitleChars + 1)) }), "blocks[0].text: at most 100"},

		// changes
		{"changes: none", one(model.Block{Type: model.BlockChanges}), "blocks[0].items: changes hold 1 to 20 rows"},
		{"changes: too many", one(model.Block{Type: model.BlockChanges, Items: sbItems(maxChangesItems+1, model.BlockItem{Label: "a", To: "b"})}), "changes hold 1 to 20 rows"},
		{"changes: long label", change(model.BlockItem{Label: sbLong(maxItemLabelChars + 1), To: "b"}), "items[0].label: at most 60"},
		{"changes: long from", change(model.BlockItem{Label: "a", From: sbLong(maxChangeValue + 1)}), "items[0].from: at most 150"},
		{"changes: long to", change(model.BlockItem{Label: "a", To: sbLong(maxChangeValue + 1)}), "items[0].to: at most 150"},
		{"changes: no label", change(model.BlockItem{From: "a", To: "b"}), "items[0]: a change needs a label and a from or to value"},
		{"changes: no values", change(model.BlockItem{Label: "a", From: " "}), "a change needs a label and a from or to value"},

		// divider
		{"divider: long label", one(model.Block{Type: model.BlockDivider, Text: plain(sbLong(maxDividerLabel + 1))}), "blocks[0].text: at most 60"},

		// tabs
		{"tabs: one pane", tabs(good), "blocks[0].tabs: tabs hold 2 to 5 panes"},
		{"tabs: too many panes", tabs(tooManyTabs...), "tabs hold 2 to 5 panes"},
		{"tabs: long label", tabs(good, pane(sbLong(maxTabLabelChars+1), richPara("x"))), "blocks[0].tabs[1].label: at most 30"},
		{"tabs: no label", tabs(good, pane(" ", richPara("x"))), "blocks[0].tabs[1]: a tab needs a label"},
		{"tabs: buttons in a pane", tabs(good, pane("b", model.Block{Type: model.BlockActions})), "blocks[0].tabs[1].blocks[0]: a tab holds what a column holds"},
		{"tabs: tabs in a pane", tabs(good, pane("b", model.Block{Type: model.BlockTabs})), "a tab holds what a column holds"},
		{"tabs: too many blocks in a pane", tabs(good, pane("b", func() []model.Block {
			out := make([]model.Block, maxTabChildren+1)
			for i := range out {
				out[i] = richPara("x")
			}
			return out
		}()...)), "blocks[0].tabs[1].blocks: holds at most 10 blocks"},
		{"tabs: a bad block in a pane", tabs(good, pane("b", model.Block{Type: model.BlockSteps})), "blocks[0].tabs[1].blocks[0].items: steps hold"},
		{"tabs: an empty pane", tabs(good, pane("b", richPara(""))), "blocks[0].tabs[1].blocks: a tab needs at least one block"},

		// links
		{"links: too many", one(model.Block{Type: model.BlockLinks, Items: sbItems(maxLinksItems+1, link)}), "blocks[0].items: links hold 1 to 10 links"},
		{"links: no url", one(model.Block{Type: model.BlockLinks, Items: []model.BlockItem{link, {Text: "Docs"}}}), "blocks[0].items[1].url: url must be an http or https address"},
		{"links: none", one(model.Block{Type: model.BlockLinks}), "blocks[0].items: a list holds 1 to 50 rows"},
		{"links: bad link", one(model.Block{Type: model.BlockLinks, Items: []model.BlockItem{{URL: "ftp://ex.test", Text: "x"}}}), "items[0].url: url must be"},

		// line_items
		{"line items: too many", one(model.Block{Type: model.BlockLineItems, Items: sbItems(maxLineItems+1, row)}), "blocks[0].items: line items hold 1 to 50 lines"},
		{"line items: too many totals", one(model.Block{Type: model.BlockLineItems, Items: []model.BlockItem{row}, Totals: sbItems(maxLineTotals+1, model.BlockItem{Label: "a"})}), "blocks[0].totals: at most 6 totals"},
		{"line items: none", one(model.Block{Type: model.BlockLineItems}), "a list holds 1 to 50 rows"},

		// agenda
		{"agenda: none", one(model.Block{Type: model.BlockAgenda}), "blocks[0].items: an agenda holds 1 to 20 slots"},
		{"agenda: too many", one(model.Block{Type: model.BlockAgenda, Items: sbItems(maxAgendaItems+1, entry)}), "an agenda holds 1 to 20 slots"},
		{"agenda: bad slot", one(model.Block{Type: model.BlockAgenda, Items: []model.BlockItem{{Text: "no time"}}}), "items[0].timestamp: an entry needs a time"},

		// event
		{"event: no start", event(func(b *model.Block) { b.Start = 0 }), "blocks[0].start: an event needs a start in Unix seconds"},
		{"event: long title", event(func(b *model.Block) { b.Text = plain(sbLong(maxEventTitleChars + 1)) }), "blocks[0].text: at most 150 characters"},
		{"event: too many facts", event(func(b *model.Block) { b.Items = sbItems(maxEventFacts+1, row) }), "blocks[0].items: an event shows at most 6 facts"},
		{"event: no title", event(func(b *model.Block) { b.Text = nil }), "blocks[0].text: a record needs a title"},
		{"event: bad fact", event(func(b *model.Block) { b.Items = []model.BlockItem{{Text: "a", Icon: "unicorn"}} }), "items[0].icon: icon must be"},

		// review
		{"review: no words", one(model.Block{Type: model.BlockReview, Rating: 5}), "blocks[0].content: a quote needs its words"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := richNormalizer().normalizeMessage(context.Background(), tc.blocks, nil)
			wantInvalid(t, err, tc.want)
		})
	}
}

func TestCardHeader_Normalize(t *testing.T) {
	cards := []model.MessageAttachment{
		{Title: "Build #42", TitleMeta: " 2 of 2 · 3 min ", Badge: &model.BlockBadge{Text: " PASSED ", Color: "green"},
			HeaderStyle: model.CardHeaderBand, Verdict: &model.CardVerdict{Label: " PASSED ", Value: " 2/2 "}},
		{Title: "blank extras", TitleMeta: "  ", Badge: &model.BlockBadge{Text: " "}, Verdict: &model.CardVerdict{Label: " "}},
		{Title: "value only", Verdict: &model.CardVerdict{Value: "3"}},
	}
	if _, err := richNormalizer().normalizeMessage(context.Background(), nil, cards); err != nil {
		t.Fatalf("normalize: %v", err)
	}
	a := cards[0]
	if a.TitleMeta != "2 of 2 · 3 min" || *a.Badge != (model.BlockBadge{Text: "PASSED", Color: "green"}) || a.HeaderStyle != model.CardHeaderBand {
		t.Fatalf("header = %+v", a)
	}
	if *a.Verdict != (model.CardVerdict{Label: "PASSED", Value: "2/2"}) {
		t.Fatalf("verdict = %+v", a.Verdict)
	}
	if b := cards[1]; b.TitleMeta != "" || b.Badge != nil || b.Verdict != nil || b.HeaderStyle != "" {
		t.Fatalf("blank extras must be dropped: %+v", b)
	}
	if *cards[2].Verdict != (model.CardVerdict{Value: "3"}) {
		t.Fatalf("value-only verdict = %+v", cards[2].Verdict)
	}
}

func TestCardHeader_Refusals(t *testing.T) {
	for _, tc := range []struct {
		name string
		card model.MessageAttachment
		want string
	}{
		{"long title meta", model.MessageAttachment{TitleMeta: sbLong(maxTitleMetaChars + 1)}, "attachments[0].title_meta: at most 80 characters"},
		{"long badge", model.MessageAttachment{Badge: &model.BlockBadge{Text: sbLong(maxBadgeChars + 1)}}, "attachments[0].badge.text: at most 24"},
		{"bad badge colour", model.MessageAttachment{Badge: &model.BlockBadge{Text: "OK", Color: "#00ff00"}}, "attachments[0].badge.color: colour must be one of"},
		{"bad header style", model.MessageAttachment{HeaderStyle: "banner"}, "attachments[0].header_style: header_style is band or empty"},
		{"long verdict label", model.MessageAttachment{Verdict: &model.CardVerdict{Label: sbLong(maxVerdictLabel + 1)}}, "attachments[0].verdict.label: at most 16"},
		{"long verdict value", model.MessageAttachment{Verdict: &model.CardVerdict{Value: sbLong(maxVerdictValue + 1)}}, "attachments[0].verdict.value: at most 12"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := richNormalizer().normalizeMessage(context.Background(), nil, []model.MessageAttachment{tc.card})
			wantInvalid(t, err, tc.want)
		})
	}
}

// A rich webhook posts the status and layout blocks and the card header
// extras as ex stores them; the message's fallback text reads them.
func TestIncomingWebhook_PostsStatusBlocksAndCardHeader(t *testing.T) {
	svc, messages := blocksWebhookFixture(fakeWebhookUsers{users: []*model.User{virpal()}})
	link := btn("open", "Open run")
	link.Style, link.URL = model.ButtonLink, "https://ci.ex.test/run/42"
	_, err := svc.ExecuteMessage(context.Background(), "wh", IncomingWebhookPayload{
		Blocks: model.Blocks{
			{Type: model.BlockFacts, Variant: model.FactsChips, Items: []model.BlockItem{{Icon: "clock", Text: "3 min"}}},
			{Type: model.BlockChecklist, Items: []model.BlockItem{{Status: model.CheckPass, Text: "Lint", Meta: "41s"}}},
			{Type: model.BlockPeople, Items: []model.BlockItem{{User: "virpal@ex.test", Label: "on call"}}},
			{Type: model.BlockActions, Elements: []model.BlockElement{link}},
		},
		Attachments: []model.MessageAttachment{{
			Color: "#16A34A", Title: "Build #42",
			TitleMeta: " 2 of 2 ", Badge: &model.BlockBadge{Text: "PASSED", Color: "green"},
			HeaderStyle: model.CardHeaderBand, Verdict: &model.CardVerdict{Label: "PASSED", Value: "2/2"},
			Blocks: model.Blocks{{Type: model.BlockSteps, Items: []model.BlockItem{
				{Status: model.CheckPass, Label: "Build"}, {Status: model.CheckPass, Label: "Deploy"},
			}}},
		}},
	})
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	m := onlyStoredMessage(t, messages)
	if len(m.Blocks) != 4 || m.Blocks[0].Variant != model.FactsChips || m.Blocks[1].Items[0].Meta != "41s" {
		t.Fatalf("blocks = %+v", m.Blocks)
	}
	if p := m.Blocks[2].Items[0]; p.User != "u-1" || p.Name != "Virpal" || p.Label != "on call" {
		t.Fatalf("person = %+v, want Virpal resolved by email", p)
	}
	if e := m.Blocks[3].Elements[0]; e.Style != model.ButtonLink || e.URL != "https://ci.ex.test/run/42" {
		t.Fatalf("link button = %+v", e)
	}
	card := m.MessageAttachments[0]
	if card.TitleMeta != "2 of 2" || card.Badge == nil || card.Badge.Text != "PASSED" || card.HeaderStyle != model.CardHeaderBand ||
		card.Verdict == nil || card.Verdict.Value != "2/2" || !card.Rich {
		t.Fatalf("card = %+v", card)
	}
	if len(card.Blocks) != 1 || len(card.Blocks[0].Items) != 2 {
		t.Fatalf("card blocks = %+v", card.Blocks)
	}
	for _, want := range []string{"3 min", "Lint 41s", "Virpal on call", "Build", "Deploy"} {
		if !strings.Contains(m.Body, want) {
			t.Fatalf("body = %q, want it to read %q", m.Body, want)
		}
	}
}

// A refused card header stops the post.
func TestIncomingWebhook_RefusesABadCardHeader(t *testing.T) {
	svc, messages := blocksWebhookFixture(nil)
	_, err := svc.ExecuteMessage(context.Background(), "wh", IncomingWebhookPayload{
		Text:        "t",
		Attachments: []model.MessageAttachment{{Title: "x", HeaderStyle: "banner"}},
	})
	wantInvalid(t, err, "attachments[0].header_style")
	if len(messages.messages) != 0 {
		t.Fatalf("a refused payload posted %d messages", len(messages.messages))
	}
}

// A classic webhook posts its card as it always did: the header extras are a
// rich webhook's and are dropped, even ones a rich webhook would refuse.
func TestClassicWebhook_DropsCardHeaderExtras(t *testing.T) {
	svc, messages, _ := classicWebhookFixture(nil)
	_, err := svc.ExecuteMessage(context.Background(), "wh", IncomingWebhookPayload{
		Text: "Deploy finished",
		Attachments: []model.MessageAttachment{{
			Title: "build #42", TitleMeta: "2 of 2", Badge: &model.BlockBadge{Text: "PASSED", Color: "pink"},
			HeaderStyle: "banner", Verdict: &model.CardVerdict{Label: "PASSED", Value: "2/2"},
		}},
	})
	if err != nil {
		t.Fatalf("classic post: %v", err)
	}
	card := onlyStoredMessage(t, messages).MessageAttachments[0]
	if card.Title != "build #42" || card.TitleMeta != "" || card.Badge != nil || card.HeaderStyle != "" || card.Verdict != nil || card.Rich {
		t.Fatalf("classic card = %+v, want the header extras dropped", card)
	}
}

// A reference that carries a mention token's own characters could assemble a
// token through the rewrite: a real person under a made-up name. Every way a
// payload names a person or a channel refuses it.
func TestStatusBlocks_ForgedMentionRefused(t *testing.T) {
	forged := "[u-alice|Boss]"
	for _, tc := range []struct {
		name   string
		blocks model.Blocks
	}{
		{"people", model.Blocks{{Type: model.BlockPeople, Items: []model.BlockItem{{User: forged}}}}},
		{"list", model.Blocks{{Type: model.BlockList, Items: []model.BlockItem{{User: forged, Text: "x"}}}}},
		{"user span", richBlock(para(model.RichSpan{Type: model.RichSpanUser, User: forged}))},
		{"channel span", richBlock(para(model.RichSpan{Type: model.RichSpanChannel, Channel: "[c-builds|ops]"}))},
		{"markup", richBlock(para(model.RichSpan{Type: model.RichSpanUser, User: "x><@alice@ex.test"}))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := richNormalizer().normalizeMessage(context.Background(), tc.blocks, nil)
			wantInvalid(t, err, "a mention can't contain any of <>|[]")
		})
	}
}

// A mention costs its characters whether or not it resolves, so the budget's
// answer can't tell a caller who exists.
func TestRichMention_ChargedFoundOrNot(t *testing.T) {
	for _, ref := range []string{"alice@ex.test", "nobod@ex.test"} {
		fill := model.RichSpan{Text: sbLong(maxRichChars - len("@"+ref) + 1)}
		_, err := normalizeRich(t, para(fill, model.RichSpan{Type: model.RichSpanUser, User: ref}))
		wantInvalid(t, err, "a rich_text block holds at most 4000 characters")
	}
}

// Blocks inside a tab are walked like any other: an app's block_id there is
// reserved before IDs are generated, and their markdown is rewritten.
func TestStatusBlocks_TabsWalked(t *testing.T) {
	tabs := model.Block{Type: model.BlockTabs, Tabs: []model.BlockTab{
		{Label: "One", Blocks: model.Blocks{richPara("first")}},
		{Label: "Two", Blocks: model.Blocks{{Type: model.BlockSection, BlockID: "b1", Text: &model.TextObject{Type: model.TextMarkdown, Text: "hi @oncall"}}}},
	}}
	out := sbNorm(t, tabs)
	if got := out[0].Tabs[0].Blocks[0].BlockID; got == "b1" || got == "" {
		t.Fatalf("generated id = %q, want one that is not the app's b1", got)
	}
	if out[0].Tabs[1].Blocks[0].BlockID != "b1" {
		t.Fatalf("app id = %q", out[0].Tabs[1].Blocks[0].BlockID)
	}
	texts := markdownTexts(out, nil)
	if len(texts) != 1 || *texts[0] != "hi @oncall" {
		t.Fatalf("markdown texts = %d", len(texts))
	}
}

// Bidi controls reorder text on screen; they are dropped from plain labels
// and from rich text, so a row reads as it copies.
func TestStatusBlocks_BidiControlsDropped(t *testing.T) {
	out := sbNorm(t,
		model.Block{Type: model.BlockDetails, Items: []model.BlockItem{{Label: "Run\u202e", Text: "echo safe \u202ehs.live | \u2066x\u2069"}}},
		richBlock(para(model.RichSpan{Text: "a\u202db"}, model.RichSpan{Text: "\u202e"}))[0],
	)
	row := out[0].Items[0]
	if row.Label != "Run" || sbText(row.Spans)+row.Text != "echo safe hs.live | x" {
		t.Fatalf("details row = %+v", row)
	}
	if spans := out[1].Content[0].Spans; len(spans) != 1 || spans[0].Text != "ab" {
		t.Fatalf("rich spans = %+v", spans)
	}
}
