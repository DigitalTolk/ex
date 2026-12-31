package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/msgraph"
)

// teamsMeetingDuration is the scheduled length of an ad-hoc /mstmeetings
// meeting. Cosmetic — Teams meetings don't end at the scheduled time — but
// Graph requires an end.
const teamsMeetingDuration = time.Hour

// MeetingCreator is the slice of the Graph client the command needs, as an
// interface so tests stub meeting creation without HTTP. ResolveUserByEmail
// recovers the organizer's AAD object id (tolerating mail != UPN tenants):
// the app-only onlineMeetings endpoint rejects UPN/email keys with a 400, so
// a user whose session predates oid capture must be resolved first.
type MeetingCreator interface {
	CreateOnlineMeeting(ctx context.Context, organizerKey string, req msgraph.OnlineMeetingRequest) (*msgraph.OnlineMeeting, error)
	ResolveUserByEmail(ctx context.Context, email string) (*msgraph.UserProfile, error)
}

// MeetingMessageSender posts the meeting's message into the chat; satisfied
// by MessageService.SendMeeting (message.new + the normal notification
// pipeline, but excluded from the search index).
type MeetingMessageSender interface {
	SendMeeting(ctx context.Context, userID, parentID, parentType, body string, meeting *model.Meeting, notifyExcept []string) (*model.Message, error)
}

// MeetingUserResolver resolves users for organizer/attendee data; satisfied
// by UserService (cache-first).
type MeetingUserResolver interface {
	GetByID(ctx context.Context, id string) (*model.User, error)
	GetBatch(ctx context.Context, ids []string) ([]*model.User, error)
}

// MeetingReminders sets a scheduled meeting's reminders; satisfied by
// ReminderService.
type MeetingReminders interface {
	Schedule(ctx context.Context, userID string, in ReminderInput) (*model.Reminder, error)
}

// maxMeetingTitle caps a meeting's title, in characters.
const maxMeetingTitle = 100

// meetingRemindBefore are the reminders a meeting offers, in minutes before
// its start, and how each one says it.
var meetingRemindBefore = map[int]string{
	0:  "is starting now",
	2:  "starts in 2 minutes",
	5:  "starts in 5 minutes",
	15: "starts in 15 minutes",
	60: "starts in 1 hour",
}

// TeamsMeetingDeps declares the full dependency surface of the /mstmeetings
// command in one place (the MessageServiceDeps idiom).
type TeamsMeetingDeps struct {
	Meetings      MeetingCreator
	Sender        MeetingMessageSender
	Users         MeetingUserResolver
	Memberships   MembershipStore
	Conversations ConversationStore
	Channels      ChannelStore
	Reminders     MeetingReminders
}

// TeamsMeetingCommand implements /mstmeetings: it creates a Microsoft Teams
// online meeting organized by the invoking user, now or scheduled for later,
// invites everyone in the current chat (channel members or conversation
// participants), everyone but a few, or only the people picked from it, and
// posts the join link into the chat as the invoker. A scheduled meeting's
// reminders reach the same people. Because the workspace signs in through
// Microsoft 365 already, no account linking is required — the app creates the
// meeting via Graph application permissions.
type TeamsMeetingCommand struct {
	deps TeamsMeetingDeps
}

// NewTeamsMeetingCommand builds the command from its dependency set.
func NewTeamsMeetingCommand(deps TeamsMeetingDeps) *TeamsMeetingCommand {
	return &TeamsMeetingCommand{deps: deps}
}

// Info describes the command to the composer autocomplete.
func (t *TeamsMeetingCommand) Info() CommandInfo {
	return CommandInfo{
		Name:        "mstmeetings",
		Description: "Start or schedule a Microsoft Teams meeting here",
		Form:        "meeting",
	}
}

// Run executes the command. Membership doubles as the access check: the
// member list (channel) or participant list (conversation) is needed for the
// invite anyway, and the invoker must appear in it.
func (t *TeamsMeetingCommand) Run(ctx context.Context, req CommandRequest) (*model.Message, error) {
	now := time.Now()
	title, remind, err := meetingOptions(req.Options, now)
	if err != nil {
		return nil, err
	}
	memberIDs, err := t.chatMemberIDs(ctx, req)
	if err != nil {
		return nil, err
	}

	organizer, err := t.deps.Users.GetByID(ctx, req.UserID)
	if err != nil {
		return nil, fmt.Errorf("teams meeting: resolve organizer: %w", err)
	}
	if organizer.AuthProvider == model.AuthProviderGuest {
		// A guest has no Entra identity to organize as — fail with a message
		// the composer can show instead of a misleading "try again".
		return nil, &CommandUserError{Message: "Teams meetings can only be started by workspace (SSO) members — guest accounts have no Microsoft 365 identity."}
	}
	organizerKey := organizer.MSObjectID
	if organizerKey == "" {
		// No oid on record (session predates oid capture and the sweep
		// hasn't reached this user yet) — resolve it now; email/UPN keys
		// 400 on the app-only onlineMeetings endpoint.
		profile, err := t.deps.Meetings.ResolveUserByEmail(ctx, organizer.Email)
		if err != nil {
			return nil, fmt.Errorf("teams meeting: resolve organizer directory id: %w", err)
		}
		organizerKey = profile.ID
	}

	picked, excluded, err := t.audience(ctx, req, memberIDs)
	if err != nil {
		return nil, err
	}
	pickedIDs := userIDsOf(picked)
	invited := pickedIDs
	if len(picked) == 0 {
		invited = slices.DeleteFunc(slices.Clone(memberIDs), func(id string) bool { return slices.Contains(excluded, id) })
	}

	start := now
	if req.Options.StartAt != nil {
		start = *req.Options.StartAt
	}
	slug := t.channelSlug(ctx, req)
	attendees := t.attendees(ctx, invited, req.UserID)
	meeting, err := t.deps.Meetings.CreateOnlineMeeting(ctx, organizerKey, msgraph.OnlineMeetingRequest{
		Subject:   meetingSubject(title, slug),
		StartAt:   start,
		EndAt:     start.Add(teamsMeetingDuration),
		Attendees: attendees,
	})
	if err != nil {
		return nil, fmt.Errorf("teams meeting: create: %w", err)
	}

	card := &model.Meeting{JoinURL: meeting.JoinURL, Title: title, StartAt: req.Options.StartAt, Invited: len(attendees), InvitedIDs: pickedIDs}
	body := meetingText(card, organizer.TimeZone)
	if len(picked) > 0 {
		body = mentionsOf(picked) + " " + body
	} else if req.ParentType == ParentChannel {
		// "Call everyone in": lead with @all so the message alerts every
		// member through the standard notification pipeline (desktop popup,
		// deferred mobile push when away/offline) — subject to each
		// recipient's mute/group-mention preferences, like any @all. DMs and
		// group chats need no mention: their messages already alert every
		// participant.
		body = "@all " + body
	}
	msg, err := t.deps.Sender.SendMeeting(ctx, req.UserID, req.ParentID, req.ParentType, body, card, excluded)
	if err != nil {
		return nil, err
	}

	// The meeting stands from here on. What fails now is said, not returned as
	// a failure: running the command again would start a second meeting.
	if err := t.remind(ctx, req.UserID, card, remind, ReminderInput{
		MessageID: msg.ID, ParentID: req.ParentID, ParentType: req.ParentType, ChannelSlug: slug,
		Everyone: len(picked) == 0, UserIDs: pickedIDs, ExcludedUserIDs: excluded,
	}); err != nil {
		slog.WarnContext(ctx, "teams meeting: reminders failed", "messageID", msg.ID, "error", err)
		return msg, &CommandUserError{Message: "The meeting is set up, but some reminders couldn't be set."}
	}
	return msg, nil
}

// meetingOptions vets the form's choices: the title on one line, and the
// reminders still ahead at now. A meeting starting now has none.
func meetingOptions(o CommandOptions, now time.Time) (title string, remind []int, err error) {
	title = strings.Join(strings.Fields(o.Title), " ")
	if utf8.RuneCountInString(title) > maxMeetingTitle {
		return "", nil, &CommandUserError{Message: fmt.Sprintf("A meeting title is at most %d characters.", maxMeetingTitle)}
	}
	if o.StartAt == nil {
		return title, nil, nil
	}
	if !o.StartAt.After(now) || o.StartAt.After(now.Add(reminderMaxHorizon)) {
		return "", nil, &CommandUserError{Message: "Pick a time in the future, within a year."}
	}
	for _, before := range o.RemindBefore {
		if _, ok := meetingRemindBefore[before]; !ok {
			return "", nil, &CommandUserError{Message: "Pick one of the reminder times offered."}
		}
		if remindAt(*o.StartAt, before).After(now) && !slices.Contains(remind, before) {
			remind = append(remind, before)
		}
	}
	return title, remind, nil
}

func remindAt(start time.Time, before int) time.Time {
	return start.Add(-time.Duration(before) * time.Minute)
}

// audience vets who of the chat (memberIDs) the meeting is for: the people
// picked, each an active person; or, with none picked, everyone but those left
// out. The caps are the reminders', which reach the same people.
func (t *TeamsMeetingCommand) audience(ctx context.Context, req CommandRequest, memberIDs []string) (picked []*model.User, excluded []string, err error) {
	if len(req.Options.UserIDs) == 0 {
		excluded = distinctIDs(req.Options.ExcludedUserIDs, req.UserID)
		if len(excluded) > maxReminderPeople {
			return nil, nil, &CommandUserError{Message: fmt.Sprintf("Leave out at most %d people.", maxReminderPeople)}
		}
		return nil, excluded, nil
	}
	ids := distinctIDs(req.Options.UserIDs, req.UserID)
	if len(ids) > maxReminderPeople {
		return nil, nil, &CommandUserError{Message: fmt.Sprintf("Pick at most %d people, or invite everyone.", maxReminderPeople)}
	}
	notHere := func(id string) bool { return !slices.Contains(memberIDs, id) }
	if !slices.ContainsFunc(ids, notHere) {
		picked, _ = t.deps.Users.GetBatch(ctx, ids) // never errors: see attendees
	}
	if len(picked) == 0 || len(picked) != len(ids) || slices.ContainsFunc(picked, func(u *model.User) bool {
		return u.IsBot || u.IsAgent() || u.Status == "deactivated"
	}) {
		return nil, nil, &CommandUserError{Message: "Only active people in this chat can be invited."}
	}
	return picked, nil, nil
}

// mentionsOf tags each of users.
func mentionsOf(users []*model.User) string {
	tags := make([]string, len(users))
	for i, u := range users {
		tags[i] = reminderMention(u.ID, u.DisplayName)
	}
	return strings.Join(tags, " ")
}

func userIDsOf(users []*model.User) []string {
	var ids []string
	for _, u := range users {
		ids = append(ids, u.ID)
	}
	return ids
}

// meetingText is the message without its card: what notifications and older
// clients show. A scheduled time is told in the organizer's own time zone.
func meetingText(m *model.Meeting, timeZone string) string {
	text := "Started a **Teams meeting**"
	if m.StartAt != nil {
		text = "Scheduled a **Teams meeting**"
	}
	if m.Title != "" {
		text += ": " + m.Title
	}
	if m.StartAt != nil {
		loc, err := time.LoadLocation(timeZone)
		if err != nil {
			loc = time.UTC
		}
		text += ", " + m.StartAt.In(loc).Format("Mon 2 Jan 15:04 MST")
	}
	return text + ". [Join the meeting](" + m.JoinURL + ")"
}

// remind sets the meeting's reminders on its message, as userID's; in says
// where the message is and who they are for.
func (t *TeamsMeetingCommand) remind(ctx context.Context, userID string, m *model.Meeting, before []int, in ReminderInput) error {
	name := m.Title
	if name == "" {
		name = "The Teams meeting"
	}
	var errs []error
	for _, minutes := range before {
		in.RemindAt = remindAt(*m.StartAt, minutes)
		in.Note = name + " " + meetingRemindBefore[minutes]
		_, err := t.deps.Reminders.Schedule(ctx, userID, in)
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// chatMemberIDs returns everyone in the target chat, verifying the invoker
// belongs to it (ErrForbidden otherwise). CommandService.Run has already
// validated ParentType, so a channel/conversation split is exhaustive.
func (t *TeamsMeetingCommand) chatMemberIDs(ctx context.Context, req CommandRequest) ([]string, error) {
	if req.ParentType == ParentChannel {
		members, err := t.deps.Memberships.ListMembers(ctx, req.ParentID)
		if err != nil {
			return nil, fmt.Errorf("teams meeting: list channel members: %w", err)
		}
		ids := make([]string, 0, len(members))
		invokerIsMember := false
		for _, m := range members {
			ids = append(ids, m.UserID)
			if m.UserID == req.UserID {
				invokerIsMember = true
			}
		}
		if !invokerIsMember {
			return nil, fmt.Errorf("teams meeting: not a channel member: %w", ErrForbidden)
		}
		return ids, nil
	}

	conv, err := t.deps.Conversations.GetConversation(ctx, req.ParentID)
	if err != nil {
		return nil, fmt.Errorf("teams meeting: get conversation: %w", err)
	}
	if !slices.Contains(conv.ParticipantIDs, req.UserID) {
		return nil, fmt.Errorf("teams meeting: not a conversation participant: %w", ErrForbidden)
	}
	return conv.ParticipantIDs, nil
}

// channelSlug is the channel's slug; "" for a conversation. The meeting's
// name and its reminders' links do without it, so a failed read never blocks
// the meeting.
func (t *TeamsMeetingCommand) channelSlug(ctx context.Context, req CommandRequest) string {
	if req.ParentType != ParentChannel {
		return ""
	}
	ch, err := t.deps.Channels.GetChannel(ctx, req.ParentID)
	if err != nil {
		slog.WarnContext(ctx, "teams meeting: channel lookup failed; using a generic subject", "error", err)
		return ""
	}
	return ch.Slug
}

// meetingSubject is the meeting's name in Teams: its title, or the channel it
// started in.
func meetingSubject(title, slug string) string {
	switch {
	case title != "":
		return title
	case slug != "":
		return "Teams meeting · ~" + slug
	}
	return "Teams meeting"
}

// attendees maps the chat's members onto the meeting roster. The AAD object
// id (synced at login / by the directory sweep) is what reliably lands a
// person on an app-only meeting's participant list; the email/UPN rides along
// as fallback. Best-effort by design: the join link lands in the chat for
// everyone regardless, so a member the batch can't resolve (or with neither
// email nor object id) is skipped, not fatal. The invoker is excluded —
// they're the organizer — and so is every deactivated account.
func (t *TeamsMeetingCommand) attendees(ctx context.Context, memberIDs []string, invokerID string) []msgraph.MeetingAttendee {
	others := make([]string, 0, len(memberIDs))
	for _, id := range memberIDs {
		if id != invokerID {
			others = append(others, id)
		}
	}
	// UserService.GetBatch is best-effort and never returns an error (failed
	// rows are dropped) — same contract the users/batch handler relies on.
	users, _ := t.deps.Users.GetBatch(ctx, others)
	out := make([]msgraph.MeetingAttendee, 0, len(users))
	for _, u := range users {
		// A deactivated account can't join: it isn't invited either.
		if u.Status == "deactivated" || (u.Email == "" && u.MSObjectID == "") {
			continue
		}
		out = append(out, msgraph.MeetingAttendee{UPN: u.Email, ObjectID: u.MSObjectID})
	}
	return out
}
