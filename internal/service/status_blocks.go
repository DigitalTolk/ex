package service

import (
	"context"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/model/icons"
)

// Limits of the status blocks (facts, progress, stats, details, checklist)
// and of a card's header extras. Every text has a cap and every set is
// closed (icons, colours, statuses), so a payload can't grow a row without
// bound or draw outside ex's look.
const (
	maxFactsItems      = 12
	maxProgressItems   = 6
	maxStatsItems      = 6
	maxDetailsItems    = 20
	maxChecklistItems  = 50
	maxItemLabelChars  = 60
	maxStatValueChars  = 24
	maxStatSuffixChars = 16
	maxStatIcons       = 4
	maxBadgeChars      = 24
	maxCheckMetaChars  = 24
	maxCheckDetailChar = 1000
	maxProgressCaption = 150
	maxProgressValue   = 1e15
	maxTitleMetaChars  = 80
	maxVerdictLabel    = 16
	maxVerdictValue    = 12
)

// statusBlock normalizes a facts, progress, stats, details or checklist
// block into out; false when it has nothing left to show.
func (n *blockNormalizer) statusBlock(at string, b model.Block, out *model.Block) (bool, error) {
	switch b.Type {
	case model.BlockFacts:
		return n.facts(at, b, out)
	case model.BlockProgress:
		return progress(at, b, out)
	case model.BlockStats:
		return stats(at, b, out)
	case model.BlockDetails:
		return n.details(at, b, out)
	default:
		return n.checklist(at, b, out)
	}
}

func (n *blockNormalizer) facts(at string, b model.Block, out *model.Block) (bool, error) {
	if len(b.Items) > maxFactsItems {
		return false, invalidBlocks("%s.items: a facts row holds at most %d items", at, maxFactsItems)
	}
	switch b.Variant {
	case "", model.FactsInline:
		out.Variant = model.FactsInline
	case model.FactsChips:
		out.Variant = model.FactsChips
	default:
		return false, invalidBlocks("%s.variant: facts are inline or chips", at)
	}
	budget := &richBudget{}
	for i, it := range b.Items {
		iat := fmt.Sprintf("%s.items[%d]", at, i)
		spans, err := n.itemSpans(iat, it, budget)
		if err != nil {
			return false, err
		}
		if len(spans) == 0 {
			continue
		}
		icon, err := blockIcon(iat+".icon", it.Icon)
		if err != nil {
			return false, err
		}
		color, err := richColor(iat+".color", it.Color, "")
		if err != nil {
			return false, err
		}
		out.Items = append(out.Items, model.BlockItem{Icon: icon, Spans: spans, Color: color})
	}
	return len(out.Items) > 0, nil
}

func progress(at string, b model.Block, out *model.Block) (bool, error) {
	if len(b.Items) == 0 || len(b.Items) > maxProgressItems {
		return false, invalidBlocks("%s.items: a progress bar has 1 to %d parts", at, maxProgressItems)
	}
	sum := 0.0
	for i, it := range b.Items {
		iat := fmt.Sprintf("%s.items[%d]", at, i)
		if math.IsNaN(it.Count) || it.Count < 0 || it.Count > maxProgressValue {
			return false, invalidBlocks("%s.count: a part's count is 0 to %g", iat, maxProgressValue)
		}
		label, err := plainText(iat+".label", it.Label, maxItemLabelChars)
		if err != nil {
			return false, err
		}
		color, err := richColor(iat+".color", it.Color, "gray")
		if err != nil {
			return false, err
		}
		sum += it.Count
		out.Items = append(out.Items, model.BlockItem{Count: it.Count, Label: label, Color: color})
	}
	if math.IsNaN(b.Total) || b.Total < 0 || b.Total > maxProgressValue {
		return false, invalidBlocks("%s.total: total is 0 to %g", at, maxProgressValue)
	}
	if b.Total > 0 && b.Total < sum {
		return false, invalidBlocks("%s.total: the parts add up to more than total", at)
	}
	if sum == 0 && b.Total == 0 {
		return false, invalidBlocks("%s: a progress bar needs a count above zero, or a total", at)
	}
	out.Total = b.Total
	if b.Text != nil {
		caption, err := plainText(at+".text", b.Text.Text, maxProgressCaption)
		if err != nil {
			return false, err
		}
		if caption != "" {
			out.Text = &model.TextObject{Type: model.TextPlain, Text: caption}
		}
	}
	return true, nil
}

func stats(at string, b model.Block, out *model.Block) (bool, error) {
	if len(b.Items) == 0 || len(b.Items) > maxStatsItems {
		return false, invalidBlocks("%s.items: stats hold 1 to %d tiles", at, maxStatsItems)
	}
	for i, it := range b.Items {
		iat := fmt.Sprintf("%s.items[%d]", at, i)
		var err error
		tile := model.BlockItem{}
		if tile.Label, err = plainText(iat+".label", it.Label, maxItemLabelChars); err != nil {
			return false, err
		}
		if tile.Value, err = plainText(iat+".value", it.Value, maxStatValueChars); err != nil {
			return false, err
		}
		if tile.Suffix, err = plainText(iat+".suffix", it.Suffix, maxStatSuffixChars); err != nil {
			return false, err
		}
		if tile.Color, err = richColor(iat+".color", it.Color, ""); err != nil {
			return false, err
		}
		if tile.Icon, err = blockIcon(iat+".icon", it.Icon); err != nil {
			return false, err
		}
		if len(it.Icons) > maxStatIcons {
			return false, invalidBlocks("%s.icons: a tile shows at most %d icons", iat, maxStatIcons)
		}
		for j, ic := range it.Icons {
			name, err := blockIcon(fmt.Sprintf("%s.icons[%d]", iat, j), ic)
			if err != nil {
				return false, err
			}
			if name != "" {
				tile.Icons = append(tile.Icons, name)
			}
		}
		if tile.Badge, err = badge(iat+".badge", it.Badge); err != nil {
			return false, err
		}
		if tile.Spark, err = spark(iat+".spark", it.Spark); err != nil {
			return false, err
		}
		if it.Progress != nil {
			p := *it.Progress
			if math.IsNaN(p) || p < 0 || p > 1 {
				return false, invalidBlocks("%s.progress: progress is 0 to 1", iat)
			}
			tile.Progress = &p
		}
		if tile.Value == "" && len(tile.Icons) == 0 {
			return false, invalidBlocks("%s: a tile needs a value or icons", iat)
		}
		out.Items = append(out.Items, tile)
	}
	return true, nil
}

func (n *blockNormalizer) details(at string, b model.Block, out *model.Block) (bool, error) {
	if len(b.Items) > maxDetailsItems {
		return false, invalidBlocks("%s.items: details hold at most %d rows", at, maxDetailsItems)
	}
	switch b.Variant {
	case "", model.DetailsRows:
		out.Variant = model.DetailsRows
	case model.DetailsGrid:
		out.Variant = model.DetailsGrid
	default:
		return false, invalidBlocks("%s.variant: details are rows or grid", at)
	}
	budget := &richBudget{}
	for i, it := range b.Items {
		iat := fmt.Sprintf("%s.items[%d]", at, i)
		label, err := plainText(iat+".label", it.Label, maxItemLabelChars)
		if err != nil {
			return false, err
		}
		spans, err := n.itemSpans(iat, it, budget)
		if err != nil {
			return false, err
		}
		if label == "" && len(spans) == 0 {
			continue
		}
		icon, err := blockIcon(iat+".icon", it.Icon)
		if err != nil {
			return false, err
		}
		out.Items = append(out.Items, model.BlockItem{Label: label, Icon: icon, Spans: spans, Copy: it.Copy})
	}
	var err error
	if out.CollapseAfter, err = collapseAfter(at, b.CollapseAfter); err != nil {
		return false, err
	}
	return len(out.Items) > 0, nil
}

func (n *blockNormalizer) checklist(at string, b model.Block, out *model.Block) (bool, error) {
	if len(b.Items) > maxChecklistItems {
		return false, invalidBlocks("%s.items: a checklist holds at most %d items", at, maxChecklistItems)
	}
	budget := &richBudget{}
	for i, it := range b.Items {
		iat := fmt.Sprintf("%s.items[%d]", at, i)
		if !model.IsCheckStatus(it.Status) {
			return false, invalidBlocks("%s.status: status is pass, fail, warn, skip, pending or running", iat)
		}
		spans, err := n.itemSpans(iat, it, budget)
		if err != nil {
			return false, err
		}
		if len(spans) == 0 {
			return false, invalidBlocks("%s: an item needs text", iat)
		}
		meta, err := plainText(iat+".meta", it.Meta, maxCheckMetaChars)
		if err != nil {
			return false, err
		}
		if utf8.RuneCountInString(it.Detail) > maxCheckDetailChar {
			return false, invalidBlocks("%s.detail: a detail is at most %d characters", iat, maxCheckDetailChar)
		}
		out.Items = append(out.Items, model.BlockItem{Status: it.Status, Spans: spans, Meta: meta, Detail: strings.TrimRight(it.Detail, " \n\t")})
	}
	var err error
	if out.CollapseAfter, err = collapseAfter(at, b.CollapseAfter); err != nil {
		return false, err
	}
	return len(out.Items) > 0, nil
}

// itemSpans is an item's text: Text as one plain span, or its Spans, checked
// like a table cell's (mentions resolved, links and colours checked).
func (n *blockNormalizer) itemSpans(at string, it model.BlockItem, budget *richBudget) ([]model.RichSpan, error) {
	in := it.Spans
	if it.Text != "" {
		if len(in) > 0 {
			return nil, invalidBlocks("%s: an item has text or spans, not both", at)
		}
		in = []model.RichSpan{{Text: it.Text}}
	}
	return n.richSpans(at, in, budget)
}

// plainText trims a plain label, drops bidi controls and checks its length.
func plainText(at, s string, limit int) (string, error) {
	s = strings.TrimSpace(stripBidiControls(s))
	if utf8.RuneCountInString(s) > limit {
		return "", invalidBlocks("%s: at most %d characters", at, limit)
	}
	return s, nil
}

// stripBidiControls drops the characters that reorder text on screen
// (embeddings, overrides, isolates), so what a card shows and what its copy
// button copies read the same.
func stripBidiControls(s string) string {
	if !strings.ContainsFunc(s, isBidiControl) {
		return s
	}
	return strings.Map(func(r rune) rune {
		if isBidiControl(r) {
			return -1
		}
		return r
	}, s)
}

func isBidiControl(r rune) bool {
	return (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069)
}

// blockIcon checks an icon name against ex's set ("" stays "").
func blockIcon(at, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || icons.Valid(name) {
		return name, nil
	}
	return "", invalidBlocks("%s: icon must be one of %s", at, strings.Join(icons.All, ", "))
}

// badge checks a badge's text and colour; nil when there is none.
func badge(at string, b *model.BlockBadge) (*model.BlockBadge, error) {
	if b == nil {
		return nil, nil
	}
	text, err := plainText(at+".text", b.Text, maxBadgeChars)
	if err != nil {
		return nil, err
	}
	if text == "" {
		return nil, nil
	}
	color, err := richColor(at+".color", b.Color, "gray")
	if err != nil {
		return nil, err
	}
	return &model.BlockBadge{Text: text, Color: color}, nil
}

// cardHeader checks a rich card's header extras: the title's summary and
// badge, the tinted band and the verdict column.
func cardHeader(at string, a *model.MessageAttachment) error {
	var err error
	if a.TitleMeta, err = plainText(at+".title_meta", a.TitleMeta, maxTitleMetaChars); err != nil {
		return err
	}
	if a.Badge, err = badge(at+".badge", a.Badge); err != nil {
		return err
	}
	switch a.HeaderStyle {
	case "", model.CardHeaderBand:
	default:
		return invalidBlocks("%s.header_style: header_style is band or empty", at)
	}
	if a.Verdict != nil {
		label, err := plainText(at+".verdict.label", a.Verdict.Label, maxVerdictLabel)
		if err != nil {
			return err
		}
		value, err := plainText(at+".verdict.value", a.Verdict.Value, maxVerdictValue)
		if err != nil {
			return err
		}
		if label == "" && value == "" {
			a.Verdict = nil
		} else {
			a.Verdict = &model.CardVerdict{Label: label, Value: value}
		}
	}
	return nil
}

// Limits of the steps, timeline, people, list, record, quote and bars blocks.
const (
	minSteps            = 2
	maxSteps            = 8
	maxStepLabelChars   = 40
	maxTimelineItems    = 30
	maxTimelineDetail   = 300
	maxScheduleSlot     = 7 * 24 * 60 * 60 // a slot lasts at most a week
	maxPeopleItems      = 20
	maxListItems        = 50
	maxListFooter       = 6
	maxListTitleChars   = 150
	maxListValueChars   = 32
	maxLinkURLChars     = 3000
	maxRecordRows       = 12
	maxRecordTitleChars = 150
	maxRecordSubtitle   = 150
	maxRecordSpan       = 366 * 24 * 60 * 60 // a dated record spans at most a year
	maxQuoteRating      = 5
	maxBarsItems        = 15
)

// moreBlock normalizes a steps, timeline, people, list, record, quote or
// bars block.
func (n *blockNormalizer) moreBlock(at string, b model.Block, out *model.Block) (bool, error) {
	switch b.Type {
	case model.BlockSteps:
		return steps(at, b, out)
	case model.BlockTimeline:
		return n.timeline(at, b, out)
	case model.BlockPeople:
		return n.people(at, b, out)
	case model.BlockList:
		return n.list(at, b, out)
	case model.BlockRecord:
		return n.record(at, b, out)
	case model.BlockQuote:
		return n.quote(at, b, out)
	case model.BlockChanges:
		return changesBlock(at, b, out)
	default:
		return bars(at, b, out)
	}
}

func steps(at string, b model.Block, out *model.Block) (bool, error) {
	if len(b.Items) < minSteps || len(b.Items) > maxSteps {
		return false, invalidBlocks("%s.items: steps hold %d to %d stages", at, minSteps, maxSteps)
	}
	for i, it := range b.Items {
		iat := fmt.Sprintf("%s.items[%d]", at, i)
		if !model.IsCheckStatus(it.Status) {
			return false, invalidBlocks("%s.status: status is pass, fail, warn, skip, pending or running", iat)
		}
		label, err := plainText(iat+".label", it.Label, maxStepLabelChars)
		if err != nil {
			return false, err
		}
		if label == "" {
			return false, invalidBlocks("%s: a stage needs a label", iat)
		}
		meta, err := plainText(iat+".meta", it.Meta, maxCheckMetaChars)
		if err != nil {
			return false, err
		}
		out.Items = append(out.Items, model.BlockItem{Status: it.Status, Label: label, Meta: meta})
	}
	return true, nil
}

// timeline checks events (a time each) or, as a schedule, slots with a start
// and an optional end and a second line.
func (n *blockNormalizer) timeline(at string, b model.Block, out *model.Block) (bool, error) {
	if len(b.Items) > maxTimelineItems {
		return false, invalidBlocks("%s.items: a timeline holds at most %d entries", at, maxTimelineItems)
	}
	switch b.Variant {
	case "", model.TimelineEvents:
		out.Variant = model.TimelineEvents
	case model.TimelineSchedule:
		out.Variant = model.TimelineSchedule
	default:
		return false, invalidBlocks("%s.variant: a timeline is events or schedule", at)
	}
	budget := &richBudget{}
	for i, it := range b.Items {
		iat := fmt.Sprintf("%s.items[%d]", at, i)
		if it.Timestamp <= 0 || it.Timestamp > maxRichDateTimestamp {
			return false, invalidBlocks("%s.timestamp: an entry needs a time in Unix seconds", iat)
		}
		if it.End != 0 && (it.End < it.Timestamp || it.End-it.Timestamp > maxScheduleSlot) {
			return false, invalidBlocks("%s.end: end is after the start, within a week", iat)
		}
		spans, err := n.itemSpans(iat, it, budget)
		if err != nil {
			return false, err
		}
		if len(spans) == 0 {
			return false, invalidBlocks("%s: an entry needs text", iat)
		}
		color, err := richColor(iat+".color", it.Color, "gray")
		if err != nil {
			return false, err
		}
		label, err := plainText(iat+".label", it.Label, maxItemLabelChars)
		if err != nil {
			return false, err
		}
		detail, err := plainText(iat+".detail", it.Detail, maxTimelineDetail)
		if err != nil {
			return false, err
		}
		out.Items = append(out.Items, model.BlockItem{Timestamp: it.Timestamp, End: it.End, Spans: spans, Color: color, Label: label, Detail: detail})
	}
	var err error
	if out.CollapseAfter, err = collapseAfter(at, b.CollapseAfter); err != nil {
		return false, err
	}
	return len(out.Items) > 0, nil
}

// person resolves a person exactly as a mention in the webhook's text does
// (an ID, an email, or a name the user search matches), within the payload's
// lookup budget. Someone ex can't find keeps the name the app gave, with no
// picture.
func (n *blockNormalizer) person(at, ref string, budget *richBudget) (id, name string, err error) {
	ref = strings.TrimSpace(ref)
	if utf8.RuneCountInString(ref) > maxItemLabelChars*4 {
		return "", "", invalidBlocks("%s: a person is an ex user ID or an email", at)
	}
	span, _, err := n.richMention(at, ref, "<@", "@", resolvedUserMention, model.RichSpanUser, budget)
	if err != nil {
		return "", "", err
	}
	if span.Type == model.RichSpanUser {
		return span.User, span.Name, nil
	}
	return "", strings.TrimPrefix(span.Text, "@"), nil
}

func (n *blockNormalizer) people(at string, b model.Block, out *model.Block) (bool, error) {
	if len(b.Items) > maxPeopleItems {
		return false, invalidBlocks("%s.items: people hold at most %d people", at, maxPeopleItems)
	}
	switch b.Variant {
	case "", model.PeopleList:
		out.Variant = model.PeopleList
	case model.PeopleStack:
		out.Variant = model.PeopleStack
	default:
		return false, invalidBlocks("%s.variant: people are a list or a stack", at)
	}
	budget := &richBudget{}
	for i, it := range b.Items {
		iat := fmt.Sprintf("%s.items[%d]", at, i)
		label, err := plainText(iat+".label", it.Label, maxItemLabelChars)
		if err != nil {
			return false, err
		}
		id, name, err := n.person(iat+".user", it.User, budget)
		if err != nil {
			return false, err
		}
		out.Items = append(out.Items, model.BlockItem{User: id, Name: name, Label: label})
	}
	if len(out.Items) == 0 {
		return false, nil
	}
	if b.Text != nil {
		label, err := plainText(at+".text", b.Text.Text, maxProgressCaption)
		if err != nil {
			return false, err
		}
		if label != "" {
			out.Text = &model.TextObject{Type: model.TextPlain, Text: label}
		}
	}
	return true, nil
}

// list checks general rows: one optional lead (an icon, a person or a status
// mark), a title, a second line, a value, an optional link, and footer rows.
func (n *blockNormalizer) list(at string, b model.Block, out *model.Block) (bool, error) {
	if len(b.Items) == 0 || len(b.Items) > maxListItems {
		return false, invalidBlocks("%s.items: a list holds 1 to %d rows", at, maxListItems)
	}
	switch b.Variant {
	case "", model.ListDivided:
		out.Variant = model.ListDivided
	case model.ListPlain:
		out.Variant = model.ListPlain
	default:
		return false, invalidBlocks("%s.variant: a list is divided or plain", at)
	}
	budget := &richBudget{}
	for i, it := range b.Items {
		iat := fmt.Sprintf("%s.items[%d]", at, i)
		row := model.BlockItem{}
		var err error
		if it.URL != "" {
			if len(it.URL) > maxLinkURLChars || !isWebURL(it.URL) {
				return false, invalidBlocks("%s.url: url must be an http or https address of at most %d characters", iat, maxLinkURLChars)
			}
			// The whole row is the link: its title is plain text, so no link
			// or mention sits inside another link.
			if len(it.Spans) > 0 {
				return false, invalidBlocks("%s: a row with a url takes text, not spans", iat)
			}
			row.URL = it.URL
			if row.Text, err = plainText(iat+".text", it.Text, maxListTitleChars); err != nil {
				return false, err
			}
			if row.Text == "" {
				return false, invalidBlocks("%s: a row needs text", iat)
			}
		} else {
			if row.Spans, err = n.itemSpans(iat, it, budget); err != nil {
				return false, err
			}
			if len(row.Spans) == 0 {
				return false, invalidBlocks("%s: a row needs text", iat)
			}
		}
		leads := 0
		for _, set := range []bool{it.Icon != "", it.User != "", it.Status != ""} {
			if set {
				leads++
			}
		}
		if leads > 1 {
			return false, invalidBlocks("%s: a row leads with one of icon, user or status", iat)
		}
		if row.Icon, err = blockIcon(iat+".icon", it.Icon); err != nil {
			return false, err
		}
		if it.Status != "" {
			if !model.IsCheckStatus(it.Status) {
				return false, invalidBlocks("%s.status: status is pass, fail, warn, skip, pending or running", iat)
			}
			row.Status = it.Status
		}
		if it.User != "" {
			if row.User, row.Name, err = n.person(iat+".user", it.User, budget); err != nil {
				return false, err
			}
		}
		if row.Color, err = richColor(iat+".color", it.Color, ""); err != nil {
			return false, err
		}
		if row.Label, err = plainText(iat+".label", it.Label, maxListTitleChars); err != nil {
			return false, err
		}
		if row.Value, err = plainText(iat+".value", it.Value, maxListValueChars); err != nil {
			return false, err
		}
		row.Copy = it.Copy
		out.Items = append(out.Items, row)
	}
	var err error
	if out.CollapseAfter, err = collapseAfter(at, b.CollapseAfter); err != nil {
		return false, err
	}
	if len(b.Footer) > maxListFooter {
		return false, invalidBlocks("%s.footer: at most %d footer rows", at, maxListFooter)
	}
	for i, f := range b.Footer {
		fat := fmt.Sprintf("%s.footer[%d]", at, i)
		label, err := plainText(fat+".label", f.Label, maxItemLabelChars)
		if err != nil {
			return false, err
		}
		value, err := plainText(fat+".value", f.Value, maxListValueChars)
		if err != nil {
			return false, err
		}
		if label == "" && value == "" {
			continue
		}
		out.Footer = append(out.Footer, model.BlockItem{Label: label, Value: value})
	}
	return true, nil
}

// record checks a heading for one thing; with a start it is dated: the tile
// shows the day and the subtitle the time range, in the reader's zone.
func (n *blockNormalizer) record(at string, b model.Block, out *model.Block) (bool, error) {
	if b.Text == nil || strings.TrimSpace(b.Text.Text) == "" {
		return false, invalidBlocks("%s.text: a record needs a title", at)
	}
	title, err := plainText(at+".text", b.Text.Text, maxRecordTitleChars)
	if err != nil {
		return false, err
	}
	if out.Subtitle, err = plainText(at+".subtitle", b.Subtitle, maxRecordSubtitle); err != nil {
		return false, err
	}
	if b.Icon != "" {
		if out.Icon, err = emojiIcon(at+".icon", b.Icon); err != nil {
			return false, err
		}
	}
	if out.Color, err = richColor(at+".color", b.Color, "gray"); err != nil {
		return false, err
	}
	if out.Badge, err = badge(at+".badge", b.Badge); err != nil {
		return false, err
	}
	if b.Start != 0 || b.End != 0 {
		if b.Start <= 0 || b.Start > maxRichDateTimestamp {
			return false, invalidBlocks("%s.start: start is a time in Unix seconds", at)
		}
		if b.End != 0 && (b.End < b.Start || b.End-b.Start > maxRecordSpan) {
			return false, invalidBlocks("%s.end: end is after start, within a year", at)
		}
		out.Start, out.End = b.Start, b.End
	}
	if len(b.Items) > maxRecordRows {
		return false, invalidBlocks("%s.items: a record shows at most %d rows", at, maxRecordRows)
	}
	rows := model.Block{}
	if _, err := n.details(at, model.Block{Items: b.Items, Variant: b.Variant}, &rows); err != nil {
		return false, err
	}
	out.Text = &model.TextObject{Type: model.TextPlain, Text: title}
	out.Items, out.Variant = rows.Items, rows.Variant
	return true, nil
}

func (n *blockNormalizer) quote(at string, b model.Block, out *model.Block) (bool, error) {
	content, err := n.richText(at, b.Content)
	if err != nil {
		return false, err
	}
	if len(content) == 0 {
		return false, invalidBlocks("%s.content: a quote needs its words", at)
	}
	if b.Rating < 0 || b.Rating > maxQuoteRating {
		return false, invalidBlocks("%s.rating: a rating is 1 to %d stars, or 0 for none", at, maxQuoteRating)
	}
	out.Content, out.Rating = content, b.Rating
	if b.Author != nil {
		label, err := plainText(at+".author.label", b.Author.Label, maxItemLabelChars)
		if err != nil {
			return false, err
		}
		author := &model.BlockItem{Label: label}
		if ref := strings.TrimSpace(b.Author.User); ref != "" {
			if author.User, author.Name, err = n.person(at+".author.user", ref, &richBudget{}); err != nil {
				return false, err
			}
		} else if author.Name, err = plainText(at+".author.text", b.Author.Text, maxItemLabelChars); err != nil {
			return false, err
		}
		if author.Name != "" || author.Label != "" {
			out.Author = author
		}
	}
	return true, nil
}

func bars(at string, b model.Block, out *model.Block) (bool, error) {
	if len(b.Items) == 0 || len(b.Items) > maxBarsItems {
		return false, invalidBlocks("%s.items: bars hold 1 to %d rows", at, maxBarsItems)
	}
	if utf8.RuneCountInString(b.Unit) > maxChartUnitChars {
		return false, invalidBlocks("%s.unit: a unit is at most %d characters", at, maxChartUnitChars)
	}
	for i, it := range b.Items {
		iat := fmt.Sprintf("%s.items[%d]", at, i)
		text, err := plainText(iat+".text", it.Text, maxItemLabelChars)
		if err != nil {
			return false, err
		}
		if text == "" {
			return false, invalidBlocks("%s: a bar needs a label", iat)
		}
		if math.IsNaN(it.Count) || it.Count < 0 || it.Count > maxProgressValue {
			return false, invalidBlocks("%s.count: a count is 0 to %g", iat, maxProgressValue)
		}
		value, err := plainText(iat+".value", it.Value, maxStatValueChars)
		if err != nil {
			return false, err
		}
		color, err := richColor(iat+".color", it.Color, "blue")
		if err != nil {
			return false, err
		}
		out.Items = append(out.Items, model.BlockItem{Text: text, Count: it.Count, Value: value, Color: color})
	}
	out.Unit = strings.TrimSpace(b.Unit)
	if b.Text != nil {
		title, err := plainText(at+".text", b.Text.Text, maxChartTitleChars)
		if err != nil {
			return false, err
		}
		if title != "" {
			out.Text = &model.TextObject{Type: model.TextPlain, Text: title}
		}
	}
	return true, nil
}

// Limits of the ready-made layouts that aren't the general blocks' own.
const (
	maxLinksItems      = 10
	maxLineItems       = 50
	maxLineTotals      = 6
	maxAgendaItems     = 20
	maxEventTitleChars = 150
	maxEventFacts      = 6
)

// presetBlock normalizes the ready-made layouts. Each keeps its own kind
// (and so its own look) but runs the general blocks' checks: links and
// line_items a list's, agenda a schedule's, event a dated record's and
// review a quote's.
func (n *blockNormalizer) presetBlock(at string, b model.Block, out *model.Block) (bool, error) {
	switch b.Type {
	case model.BlockLinks:
		if len(b.Items) > maxLinksItems {
			return false, invalidBlocks("%s.items: links hold 1 to %d links", at, maxLinksItems)
		}
		for i, it := range b.Items {
			if it.URL == "" {
				return false, invalidBlocks("%s.items[%d].url: url must be an http or https address of at most %d characters", at, i, maxLinkURLChars)
			}
		}
		keep, err := n.list(at, model.Block{Items: b.Items}, out)
		out.Variant = ""
		return keep, err
	case model.BlockLineItems:
		if len(b.Items) > maxLineItems {
			return false, invalidBlocks("%s.items: line items hold 1 to %d lines", at, maxLineItems)
		}
		if len(b.Totals) > maxLineTotals {
			return false, invalidBlocks("%s.totals: at most %d totals", at, maxLineTotals)
		}
		keep, err := n.list(at, model.Block{Items: b.Items, Footer: b.Totals}, out)
		out.Variant, out.Totals, out.Footer = "", out.Footer, nil
		return keep, err
	case model.BlockAgenda:
		if len(b.Items) == 0 || len(b.Items) > maxAgendaItems {
			return false, invalidBlocks("%s.items: an agenda holds 1 to %d slots", at, maxAgendaItems)
		}
		items := make([]model.BlockItem, len(b.Items))
		for i, it := range b.Items {
			if it.Color == "" {
				it.Color = "blue"
			}
			items[i] = it
		}
		keep, err := n.timeline(at, model.Block{Items: items, Variant: model.TimelineSchedule}, out)
		out.Variant = ""
		return keep, err
	case model.BlockEvent:
		if b.Start <= 0 {
			return false, invalidBlocks("%s.start: an event needs a start in Unix seconds", at)
		}
		if b.Text != nil && utf8.RuneCountInString(b.Text.Text) > maxEventTitleChars {
			return false, invalidBlocks("%s.text: at most %d characters", at, maxEventTitleChars)
		}
		if len(b.Items) > maxEventFacts {
			return false, invalidBlocks("%s.items: an event shows at most %d facts", at, maxEventFacts)
		}
		head := model.Block{}
		if _, err := n.record(at, model.Block{Text: b.Text, Start: b.Start, End: b.End}, &head); err != nil {
			return false, err
		}
		facts := model.Block{}
		if _, err := n.facts(at, model.Block{Items: b.Items}, &facts); err != nil {
			return false, err
		}
		out.Text, out.Start, out.End, out.Items = head.Text, head.Start, head.End, facts.Items
		return true, nil
	default: // review
		return n.quote(at, b, out)
	}
}

// Limits of tabs, changes and the shared options.
const (
	minTabs          = 2
	maxTabs          = 5
	maxTabLabelChars = 30
	maxTabChildren   = 10
	maxChangesItems  = 20
	maxChangeValue   = 150
	maxCollapseAfter = 50
	maxSparkValues   = 30
	maxDividerLabel  = 60
)

// collapseAfter checks a block's collapse_after: 0 shows every row, 1 to 50
// shows that many and folds the rest behind "Show more".
func collapseAfter(at string, v int) (int, error) {
	if v < 0 || v > maxCollapseAfter {
		return 0, invalidBlocks("%s.collapse_after: collapse_after is 1 to %d, or 0 to show every row", at, maxCollapseAfter)
	}
	return v, nil
}

// tabs checks 2 to 5 panes: each a label and the blocks a column may hold
// (text, tables, callouts, charts and the status blocks; no buttons, images
// or further nesting, so what a click reaches stays at the top level).
func (n *blockNormalizer) tabs(ctx context.Context, at string, b model.Block, out *model.Block) (bool, error) {
	if len(b.Tabs) < minTabs || len(b.Tabs) > maxTabs {
		return false, invalidBlocks("%s.tabs: tabs hold %d to %d panes", at, minTabs, maxTabs)
	}
	for i, t := range b.Tabs {
		tat := fmt.Sprintf("%s.tabs[%d]", at, i)
		label, err := plainText(tat+".label", t.Label, maxTabLabelChars)
		if err != nil {
			return false, err
		}
		if label == "" {
			return false, invalidBlocks("%s: a tab needs a label", tat)
		}
		children, err := n.childBlocks(ctx, tat, t.Blocks, maxTabChildren, model.IsColumnChild,
			"a tab holds what a column holds: text, tables, callouts, headers, charts and the status blocks")
		if err != nil {
			return false, err
		}
		if len(children) == 0 {
			return false, invalidBlocks("%s.blocks: a tab needs at least one block", tat)
		}
		out.Tabs = append(out.Tabs, model.BlockTab{Label: label, Blocks: children})
	}
	return true, nil
}

// changesBlock checks before and after rows. A row needs a label and at least one
// side: only "from" reads as removed, only "to" as added.
func changesBlock(at string, b model.Block, out *model.Block) (bool, error) {
	if len(b.Items) == 0 || len(b.Items) > maxChangesItems {
		return false, invalidBlocks("%s.items: changes hold 1 to %d rows", at, maxChangesItems)
	}
	for i, it := range b.Items {
		iat := fmt.Sprintf("%s.items[%d]", at, i)
		label, err := plainText(iat+".label", it.Label, maxItemLabelChars)
		if err != nil {
			return false, err
		}
		from, err := plainText(iat+".from", it.From, maxChangeValue)
		if err != nil {
			return false, err
		}
		to, err := plainText(iat+".to", it.To, maxChangeValue)
		if err != nil {
			return false, err
		}
		if label == "" || (from == "" && to == "") {
			return false, invalidBlocks("%s: a change needs a label and a from or to value", iat)
		}
		out.Items = append(out.Items, model.BlockItem{Label: label, From: from, To: to})
	}
	return true, nil
}

// divider keeps a divider's optional label.
func divider(at string, b model.Block, out *model.Block) error {
	if b.Text == nil {
		return nil
	}
	label, err := plainText(at+".text", b.Text.Text, maxDividerLabel)
	if err != nil {
		return err
	}
	if label != "" {
		out.Text = &model.TextObject{Type: model.TextPlain, Text: label}
	}
	return nil
}

// spark checks a stats tile's trend line: 2 to 30 finite values.
func spark(at string, values []float64) ([]float64, error) {
	if len(values) == 0 {
		return nil, nil
	}
	if len(values) < 2 || len(values) > maxSparkValues {
		return nil, invalidBlocks("%s: a trend line has 2 to %d values", at, maxSparkValues)
	}
	for j, v := range values {
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > maxChartValue {
			return nil, invalidBlocks("%s[%d]: a value is a number up to %g", at, j, maxChartValue)
		}
	}
	return values, nil
}
