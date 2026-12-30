package service

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DigitalTolk/ex/internal/model"
)

// stubMeetingReminders records the reminders set, by whose they are.
type stubMeetingReminders struct {
	err error
	got map[string][]ReminderInput
}

func (s *stubMeetingReminders) Schedule(_ context.Context, userID string, in ReminderInput) (*model.Reminder, error) {
	if s.got == nil {
		s.got = map[string][]ReminderInput{}
	}
	s.got[userID] = append(s.got[userID], in)
	return &model.Reminder{}, s.err
}

// recordingMeetingSender keeps the meeting posted; it fails with err.
type recordingMeetingSender struct {
	err          error
	body         string
	meeting      *model.Meeting
	notifyExcept []string
}

func (s *recordingMeetingSender) SendMeeting(_ context.Context, _, _, _, body string, meeting *model.Meeting, notifyExcept []string) (*model.Message, error) {
	if s.err != nil {
		return nil, s.err
	}
	s.body, s.meeting, s.notifyExcept = body, meeting, notifyExcept
	return &model.Message{ID: "msg-1"}, nil
}

// scheduleEnv is ~general with Alice, Bob, Carol and Dave in it, and Erin
// outside.
func scheduleEnv() (*teamsMeetingEnv, *recordingMeetingSender) {
	env := setupTeamsMeeting()
	sender := &recordingMeetingSender{}
	env.cmd.deps.Sender = sender
	env.channels.channels["chan-1"] = &model.Channel{ID: "chan-1", Slug: "general"}
	for _, id := range []string{"alice", "bob", "carol", "dave", "erin"} {
		env.users.users[id] = &model.User{ID: id, DisplayName: strings.ToUpper(id[:1]) + id[1:], Email: id + "@example.com", MSObjectID: "oid-" + id}
		if id != "erin" {
			env.addChannelMember("chan-1", id)
		}
	}
	return env, sender
}

// invitedTo is whose names are on the created meeting's guest list.
func invitedTo(env *teamsMeetingEnv) []string {
	var ids []string
	for _, a := range env.meetings.gotReq.Attendees {
		ids = append(ids, strings.TrimPrefix(a.ObjectID, "oid-"))
	}
	slices.Sort(ids)
	return ids
}

func runMeeting(env *teamsMeetingEnv, o CommandOptions) (*model.Message, error) {
	return env.cmd.Run(context.Background(), CommandRequest{UserID: "alice", ParentID: "chan-1", ParentType: ParentChannel, Options: o})
}

func userMessage(t *testing.T, err error) string {
	t.Helper()
	var userErr *CommandUserError
	if !errors.As(err, &userErr) {
		t.Fatalf("err = %v, want a CommandUserError", err)
	}
	return userErr.Message
}

func TestTeamsMeetingScheduledForLater(t *testing.T) {
	env, sender := scheduleEnv()
	env.users.users["alice"].TimeZone = "Europe/Stockholm"
	start := time.Now().Add(48 * time.Hour).Truncate(time.Minute)

	msg, err := runMeeting(env, CommandOptions{Title: "  Design\n review ", StartAt: &start, RemindBefore: []int{15, 0, 15}})
	if err != nil || msg.ID != "msg-1" {
		t.Fatalf("Run = (%+v, %v)", msg, err)
	}

	req := env.meetings.gotReq
	if req.Subject != "Design review" || !req.StartAt.Equal(start) || !req.EndAt.Equal(start.Add(teamsMeetingDuration)) {
		t.Errorf("created %q %v to %v", req.Subject, req.StartAt, req.EndAt)
	}
	if got := invitedTo(env); !slices.Equal(got, []string{"bob", "carol", "dave"}) {
		t.Errorf("invited %v, want everyone else", got)
	}

	// The chat hears of it with @all, in the organizer's time.
	stockholm, _ := time.LoadLocation("Europe/Stockholm")
	if want := "@all Scheduled a **Teams meeting**: Design review, " + start.In(stockholm).Format("Mon 2 Jan 15:04 MST") +
		". [Join the meeting](https://teams.microsoft.com/l/meetup-join/xyz)"; sender.body != want {
		t.Errorf("posted %q, want %q", sender.body, want)
	}

	// Each picked time once, for everyone in the chat.
	want := []ReminderInput{
		{MessageID: "msg-1", ParentID: "chan-1", ParentType: ParentChannel, ChannelSlug: "general",
			RemindAt: start.Add(-15 * time.Minute), Everyone: true, Note: "Design review starts in 15 minutes"},
		{MessageID: "msg-1", ParentID: "chan-1", ParentType: ParentChannel, ChannelSlug: "general",
			RemindAt: start, Everyone: true, Note: "Design review is starting now"},
	}
	if got := env.reminders.got["alice"]; !reflect.DeepEqual(got, want) {
		t.Errorf("reminders = %+v, want %+v", got, want)
	}
}

// Picked people alone are invited, tagged and reminded.
func TestTeamsMeetingForPickedPeople(t *testing.T) {
	env, sender := scheduleEnv()
	start := time.Now().Add(time.Hour)
	if _, err := runMeeting(env, CommandOptions{
		StartAt: &start, RemindBefore: []int{0}, UserIDs: []string{"carol", "alice", "bob", "carol"}, ExcludedUserIDs: []string{"dave"},
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := invitedTo(env); !slices.Equal(got, []string{"bob", "carol"}) {
		t.Errorf("invited %v", got)
	}
	if !strings.HasPrefix(sender.body, "@[carol|Carol] @[bob|Bob] Scheduled a **Teams meeting**, ") {
		t.Errorf("body = %q", sender.body)
	}
	if !slices.Equal(sender.meeting.InvitedIDs, []string{"carol", "bob"}) || sender.meeting.Invited != 2 || len(sender.notifyExcept) != 0 {
		t.Errorf("meeting = %+v, notifications skip %v", sender.meeting, sender.notifyExcept)
	}
	got := env.reminders.got["alice"]
	if len(got) != 1 || got[0].Everyone || !slices.Equal(got[0].UserIDs, []string{"carol", "bob"}) || len(got[0].ExcludedUserIDs) != 0 {
		t.Errorf("reminders = %+v", got)
	}
}

// Someone left out isn't invited, notified or reminded.
func TestTeamsMeetingForEveryoneButSome(t *testing.T) {
	env, sender := scheduleEnv()
	start := time.Now().Add(time.Hour)
	if _, err := runMeeting(env, CommandOptions{StartAt: &start, RemindBefore: []int{0}, ExcludedUserIDs: []string{"bob", "bob", "alice"}}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := invitedTo(env); !slices.Equal(got, []string{"carol", "dave"}) {
		t.Errorf("invited %v", got)
	}
	if !strings.HasPrefix(sender.body, "@all ") || !slices.Equal(sender.notifyExcept, []string{"bob"}) || sender.meeting.InvitedIDs != nil {
		t.Errorf("posted %q, notifications skip %v, meeting %+v", sender.body, sender.notifyExcept, sender.meeting)
	}
	if got := env.reminders.got["alice"]; len(got) != 1 || !got[0].Everyone || !slices.Equal(got[0].ExcludedUserIDs, []string{"bob"}) {
		t.Errorf("reminders = %+v", got)
	}
}

func TestTeamsMeetingReminderAlreadyPastIsLeftOut(t *testing.T) {
	env, sender := scheduleEnv()
	env.users.users["alice"].TimeZone = "Nowhere/Land"
	start := time.Now().Add(10 * time.Minute)
	if _, err := runMeeting(env, CommandOptions{StartAt: &start, RemindBefore: []int{0, 15}}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := env.reminders.got["alice"]
	if len(got) != 1 || got[0].Note != "The Teams meeting is starting now" {
		t.Errorf("reminders = %+v, want only the one at the start", got)
	}
	// No known time zone: told in UTC.
	if !strings.Contains(sender.body, " UTC. ") {
		t.Errorf("body = %q", sender.body)
	}
}

func TestTeamsMeetingStartedNowHasNoReminders(t *testing.T) {
	env, _ := scheduleEnv()
	if _, err := runMeeting(env, CommandOptions{RemindBefore: []int{0}}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(env.reminders.got) != 0 {
		t.Errorf("reminders = %+v, want none for a meeting that has started", env.reminders.got)
	}
}

func TestTeamsMeetingOptionsRefused(t *testing.T) {
	soon, past, far := time.Now().Add(time.Hour), time.Now().Add(-time.Minute), time.Now().Add(2*reminderMaxHorizon)
	many := make([]string, maxReminderPeople+1)
	for i := range many {
		many[i] = fmt.Sprintf("u-%d", i)
	}
	for name, tc := range map[string]struct {
		options CommandOptions
		want    string
	}{
		"title too long":    {CommandOptions{Title: strings.Repeat("å", maxMeetingTitle+1)}, "at most 100 characters"},
		"in the past":       {CommandOptions{StartAt: &past}, "in the future"},
		"over a year away":  {CommandOptions{StartAt: &far}, "within a year"},
		"reminder unknown":  {CommandOptions{StartAt: &soon, RemindBefore: []int{7}}, "reminder times"},
		"too many picked":   {CommandOptions{UserIDs: many}, "Pick at most 20 people"},
		"too many left out": {CommandOptions{ExcludedUserIDs: many}, "Leave out at most 20 people"},
		"only yourself":     {CommandOptions{UserIDs: []string{"alice"}}, "Only active people"},
		"not in the chat":   {CommandOptions{UserIDs: []string{"erin"}}, "Only active people in this chat"},
		"deactivated":       {CommandOptions{UserIDs: []string{"dave"}}, "Only active people"},
		"a bot":             {CommandOptions{UserIDs: []string{"carol"}}, "Only active people"},
	} {
		t.Run(name, func(t *testing.T) {
			env, sender := scheduleEnv()
			env.users.users["dave"].Status = "deactivated"
			env.users.users["carol"].IsBot = true
			_, err := runMeeting(env, tc.options)
			if got := userMessage(t, err); !strings.Contains(got, tc.want) {
				t.Errorf("message = %q, want %q in it", got, tc.want)
			}
			if env.meetings.gotReq != nil || sender.body != "" {
				t.Error("nothing may be created or posted")
			}
		})
	}
}

// Once the meeting is posted, a failure is told with the message: run again,
// the command would start a second meeting.
func TestTeamsMeetingSaysWhatIsMissing(t *testing.T) {
	start := time.Now().Add(time.Hour)
	options := CommandOptions{StartAt: &start, RemindBefore: []int{0}}

	env, _ := scheduleEnv()
	env.reminders.err = errors.New("redis down")
	msg, err := runMeeting(env, options)
	if got := userMessage(t, err); msg == nil || got != "The meeting is set up, but some reminders couldn't be set." {
		t.Errorf("Run = (%+v, %q)", msg, got)
	}

	// The message itself failing is a plain failure.
	env, sender := scheduleEnv()
	sender.err = errors.New("send failed")
	if msg, err := runMeeting(env, options); err == nil || msg != nil {
		t.Errorf("Run = (%+v, %v), want the failure", msg, err)
	}
}
