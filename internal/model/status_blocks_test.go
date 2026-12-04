package model

import (
	"reflect"
	"testing"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
)

func TestIsCheckStatus(t *testing.T) {
	for _, s := range []string{CheckPass, CheckFail, CheckWarn, CheckSkip, CheckPending, CheckRunning} {
		if !IsCheckStatus(s) {
			t.Errorf("%q should be a checklist status", s)
		}
	}
	for _, s := range []string{"", "ok", "PASS", "done"} {
		if IsCheckStatus(s) {
			t.Errorf("%q should not be a checklist status", s)
		}
	}
}

// The status and layout blocks read as text too: tab labels and panes,
// record headings, quote authors, footer and total rows, and each item's
// words in one line (empty parts and empty items left out).
func TestBlockTexts_StatusBlocks(t *testing.T) {
	text := func(s string) []RichSpan { return []RichSpan{{Type: RichSpanText, Text: s}} }
	got := BlockTexts(Blocks{
		{Type: BlockTabs, Tabs: []BlockTab{{Label: "Summary", Blocks: Blocks{{Type: BlockDivider, Text: &TextObject{Type: TextPlain, Text: "Logs"}}}}}},
		{Type: BlockRecord, Text: &TextObject{Type: TextPlain, Text: "Lead"}, Subtitle: "Inbound", Badge: &BlockBadge{Text: "HOT"},
			Items: []BlockItem{{Label: "Owner", Spans: text("Alice")}}},
		{Type: BlockQuote, Content: []RichNode{{Type: RichParagraph, Spans: text("Great")}}, Author: &BlockItem{Text: "Jane", Label: "CEO"}},
		{Type: BlockQuote, Author: &BlockItem{Name: "Alice"}},
		{Type: BlockQuote, Author: &BlockItem{Name: "Alice", Label: "CTO"}},
		{Type: BlockList, Items: []BlockItem{{Text: "PR #1", Value: "open"}, {Label: " "}, {}}, Footer: []BlockItem{{Label: "Total", Value: "12"}}},
		{Type: BlockLineItems, Totals: []BlockItem{{Label: "Sum", Value: "€5"}}},
		{Type: BlockStats, Items: []BlockItem{{Label: "Tests", Value: "120", Suffix: "ms", Badge: &BlockBadge{Text: "+3%"}}}},
		{Type: BlockPeople, Items: []BlockItem{{User: "u-1", Name: "Alice", Label: "Lead"}}},
		{Type: BlockChanges, Items: []BlockItem{{Label: "Status", From: "open", To: "closed"}}},
		{Type: BlockChecklist, Items: []BlockItem{{Status: CheckPass, Spans: text("Lint"), Meta: "41s"}}},
	}, nil)
	want := []string{
		"Summary", "Logs",
		"Lead", "Inbound", "HOT", "Owner Alice",
		"Great", "Jane CEO",
		"Alice",
		"Alice CTO",
		"Total 12", "PR #1 open",
		"Sum €5",
		"Tests 120 ms +3%",
		"Alice Lead",
		"Status open closed",
		"Lint 41s",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("BlockTexts = %q, want %q", got, want)
	}
}

func TestStatusKindsFitInTogglesAndColumns(t *testing.T) {
	for _, k := range []string{BlockFacts, BlockProgress, BlockStats, BlockDetails, BlockChecklist, BlockSteps, BlockTimeline,
		BlockPeople, BlockList, BlockRecord, BlockQuote, BlockBars, BlockLinks, BlockLineItems, BlockAgenda, BlockEvent,
		BlockReview, BlockChanges} {
		if !IsToggleChild(k) || !IsColumnChild(k) {
			t.Errorf("%s should fit in a toggle and a column", k)
		}
	}
	// Tabs nest no further.
	if IsToggleChild(BlockTabs) || IsColumnChild(BlockTabs) {
		t.Error("tabs should not fit in a toggle or a column")
	}
}

// The new block fields and a card's header extras survive the trip through
// DynamoDB.
func TestStatusBlocksAndCardHeader_DynamoDBRoundTrip(t *testing.T) {
	goal := 0.25
	msg := Message{ID: "m1",
		Blocks: Blocks{
			{Type: BlockStats, Items: []BlockItem{{Label: "Tests", Value: "12", Spark: []float64{1, 2}, Progress: &goal, Badge: &BlockBadge{Text: "up", Color: "green"}}}},
			{Type: BlockTabs, Tabs: []BlockTab{{Label: "A", Blocks: Blocks{{Type: BlockDivider}}}, {Label: "B"}}},
			{Type: BlockRecord, Text: &TextObject{Type: TextPlain, Text: "Standup"}, Start: 10, End: 20, Subtitle: "Daily",
				Rating: 3, Author: &BlockItem{Name: "Alice"}, Footer: []BlockItem{{Label: "f"}}, Totals: []BlockItem{{Label: "t"}},
				Variant: DetailsGrid, Total: 5, CollapseAfter: 4},
		},
		MessageAttachments: []MessageAttachment{{Title: "Build", TitleMeta: "2 of 2", Badge: &BlockBadge{Text: "PASSED", Color: "green"},
			HeaderStyle: CardHeaderBand, Verdict: &CardVerdict{Label: "PASSED", Value: "2/2"}}},
	}
	item, err := attributevalue.MarshalMap(msg)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var back Message
	if err := attributevalue.UnmarshalMap(item, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !reflect.DeepEqual(back.Blocks, msg.Blocks) {
		t.Fatalf("blocks round trip:\n got %#v\nwant %#v", back.Blocks, msg.Blocks)
	}
	if !reflect.DeepEqual(back.MessageAttachments, msg.MessageAttachments) {
		t.Fatalf("card round trip: %#v", back.MessageAttachments)
	}
}
