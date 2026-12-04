package main

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/DigitalTolk/ex/internal/model"
)

// listFunc adapts a function to userLister.
type listFunc func(ctx context.Context, limit int, cursor string) ([]*model.User, string, error)

func (f listFunc) ListUsers(ctx context.Context, limit int, cursor string) ([]*model.User, string, error) {
	return f(ctx, limit, cursor)
}

// revokeUserPages lists ids two to a page, the way ListUsers pages with a cursor.
func revokeUserPages(ids ...string) (userLister, *[]string) {
	var cursors []string
	return listFunc(func(_ context.Context, _ int, cursor string) ([]*model.User, string, error) {
		cursors = append(cursors, cursor)
		start := 0
		if cursor != "" {
			start = slices.Index(ids, cursor) + 1
		}
		end := min(start+2, len(ids))
		var page []*model.User
		for _, id := range ids[start:end] {
			page = append(page, &model.User{ID: id})
		}
		next := ""
		if end < len(ids) {
			next = ids[end-1]
		}
		return page, next, nil
	}), &cursors
}

type revokerSpy struct {
	mu         sync.Mutex
	tokens     map[string]int
	counted    []string
	deleted    []string
	failCount  string
	failDelete string
}

func (s *revokerSpy) CountRefreshTokensForUser(_ context.Context, userID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.counted = append(s.counted, userID)
	if userID == s.failCount {
		return 0, errors.New("boom")
	}
	return s.tokens[userID], nil
}

func (s *revokerSpy) DeleteAllRefreshTokensForUser(_ context.Context, userID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if userID == s.failDelete {
		return errors.New("boom")
	}
	s.deleted = append(s.deleted, userID)
	delete(s.tokens, userID)
	return nil
}

func (s *revokerSpy) sortedDeleted() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Sorted(slices.Values(s.deleted))
}

func revokeApply() revokeRun {
	return revokeRun{mode: "apply", verbose: true, workers: 4, progressEvery: time.Hour}
}

func TestRevokeSessions_SignsOutEveryUserWithASession(t *testing.T) {
	list, cursors := revokeUserPages("u1", "u2", "u3", "u4", "u5")
	spy := &revokerSpy{tokens: map[string]int{"u1": 2, "u3": 1, "u5": 4}}
	if code := revokeSessions(context.Background(), list, spy, revokeApply()); code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	if want := []string{"u1", "u3", "u5"}; !slices.Equal(spy.sortedDeleted(), want) {
		t.Fatalf("deleted = %v, want %v (a user with no sessions is left alone)", spy.sortedDeleted(), want)
	}
	if len(spy.counted) != 5 {
		t.Fatalf("counted %d users, want all 5 across pages", len(spy.counted))
	}
	if want := []string{"", "u2", "u4"}; !slices.Equal(*cursors, want) {
		t.Fatalf("list cursors = %v, want %v", *cursors, want)
	}
}

func TestRevokeSessions_DryRunDeletesNothing(t *testing.T) {
	list, _ := revokeUserPages("u1", "u2")
	spy := &revokerSpy{tokens: map[string]int{"u1": 2, "u2": 1}}
	run := revokeRun{dryRun: true, mode: "dry-run", workers: 4, progressEvery: time.Hour}
	if code := revokeSessions(context.Background(), list, spy, run); code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	if len(spy.deleted) != 0 {
		t.Fatalf("a dry run deleted %v", spy.deleted)
	}
	if len(spy.counted) != 2 {
		t.Fatalf("a dry run counted %v, want both users", spy.counted)
	}
}

func TestRevokeSessions_AFailedUserFailsTheRunButNotTheWalk(t *testing.T) {
	list, _ := revokeUserPages("u1", "u2", "u3")
	spy := &revokerSpy{tokens: map[string]int{"u1": 1, "u2": 1, "u3": 1}, failCount: "u1", failDelete: "u2"}
	if code := revokeSessions(context.Background(), list, spy, revokeApply()); code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	if want := []string{"u3"}; !slices.Equal(spy.sortedDeleted(), want) {
		t.Fatalf("deleted = %v, want %v", spy.sortedDeleted(), want)
	}
}

func TestRevokeSessions_AListFailureStopsBeforeRevokingAnyone(t *testing.T) {
	list := listFunc(func(context.Context, int, string) ([]*model.User, string, error) {
		return nil, "", errors.New("boom")
	})
	spy := &revokerSpy{}
	if code := revokeSessions(context.Background(), list, spy, revokeApply()); code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	if len(spy.counted) != 0 {
		t.Fatalf("revoked %v after the user list failed", spy.counted)
	}
}

func TestRevokeSessions_IsRegistered(t *testing.T) {
	if _, ok := commands()["revoke-sessions"]; !ok {
		t.Fatal("revoke-sessions is not a migrate subcommand")
	}
}
