package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/DigitalTolk/ex/internal/model"
)

// ErrUnknownCommand marks a slash-command invocation whose name isn't
// registered. Handlers map it to 404 so a stale client (offering a command a
// newer deploy removed) gets a clean error instead of a generic 500.
var ErrUnknownCommand = errors.New("command: unknown command")

// CommandUserError is a command failure whose message is safe — and meant —
// to be shown verbatim to the invoking user (e.g. "guests can't start
// meetings"). Anything not wrapped in it stays a generic 500 so internal
// details never leak into the composer.
type CommandUserError struct {
	Message string
}

func (e *CommandUserError) Error() string { return "command: " + e.Message }

// CommandInfo describes a slash command to clients; the composer's "/"
// autocomplete renders exactly this.
type CommandInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Form names the dialog a client opens before running the command, to
	// collect its CommandOptions. A client that doesn't know it runs the
	// command straight away, without options.
	Form string `json:"form,omitempty"`
}

// CommandRequest carries the invocation context of a slash command: who ran
// it and in which chat (channel or conversation).
type CommandRequest struct {
	UserID     string
	ParentID   string
	ParentType string // ParentChannel or ParentConversation
	Options    CommandOptions
}

// CommandOptions are the choices made in a command's form; all optional.
type CommandOptions struct {
	Title string `json:"title"`
	// StartAt schedules it for later; nil is now.
	StartAt *time.Time `json:"startAt"`
	// RemindBefore is when to remind everyone, in minutes before StartAt.
	RemindBefore []int `json:"remindBefore"`
	// UserIDs are the only people of the chat it is for; none is everyone.
	UserIDs []string `json:"userIDs"`
	// ExcludedUserIDs are left out when it is for everyone.
	ExcludedUserIDs []string `json:"excludedUserIDs"`
}

// Command is one executable slash command. Run returns the message the
// command posted into the chat (commands surface their result in-channel so
// every member sees it via the normal message.new fan-out). A command that did
// its job but not all of it returns the message with a CommandUserError saying
// what's missing: it must not be run again.
type Command interface {
	Info() CommandInfo
	Run(ctx context.Context, req CommandRequest) (*model.Message, error)
}

// CommandService is the slash-command registry. Commands register at wiring
// time based on which integrations are configured; an empty registry is valid
// (clients see no commands and offer none).
type CommandService struct {
	order  []CommandInfo
	byName map[string]Command
	drafts SentDraftClearer
}

// SetDraftClearer folds the draft clear into a command run: the composer held
// "/mstmeetings" as a draft until it ran, so a successful run clears it like
// a message send. Optional — nil leaves drafts to the client.
func (s *CommandService) SetDraftClearer(c SentDraftClearer) { s.drafts = c }

// NewCommandService creates an empty registry.
func NewCommandService() *CommandService {
	return &CommandService{byName: make(map[string]Command)}
}

// Register adds a command to the registry. Registration happens once at
// wiring time (no concurrent use).
func (s *CommandService) Register(cmd Command) {
	info := cmd.Info()
	s.order = append(s.order, info)
	s.byName[info.Name] = cmd
}

// List returns the registered commands in registration order. Always
// non-nil so the handler serializes an empty array, not null.
func (s *CommandService) List() []CommandInfo {
	out := make([]CommandInfo, len(s.order))
	copy(out, s.order)
	return out
}

// Run executes a registered command. The command itself owns access control
// (each verifies the caller's membership in the target chat before acting).
func (s *CommandService) Run(ctx context.Context, name string, req CommandRequest) (*model.Message, error) {
	cmd, ok := s.byName[name]
	if !ok {
		return nil, fmt.Errorf("command %q: %w", name, ErrUnknownCommand)
	}
	if req.ParentType != ParentChannel && req.ParentType != ParentConversation {
		return nil, fmt.Errorf("command: unknown parent type %q: %w", req.ParentType, ErrForbidden)
	}
	msg, err := cmd.Run(ctx, req)
	if err != nil && msg == nil {
		return nil, err
	}
	clearSentDraft(ctx, s.drafts, draftScope{userID: req.UserID, parentID: req.ParentID, parentType: req.ParentType})
	return msg, err
}
