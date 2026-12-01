package model

import (
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Token scopes. An empty Scope is an ordinary interactive session token.
// Scoped tokens are accepted ONLY by their dedicated middleware — the
// regular Auth middleware rejects them, so a leaked runner or run token can
// never drive the interactive API.
const (
	TokenScopeRunner = "runner" // ex-runner: register/claim/heartbeat/report/renew
	TokenScopeRun    = "run"    // one run's MCP tool calls, invoker-scoped
)

type TokenClaims struct {
	jwt.RegisteredClaims
	UserID      string     `json:"uid"`
	Email       string     `json:"email"`
	DisplayName string     `json:"name"`
	SystemRole  SystemRole `json:"role"`

	// Scope marks non-interactive tokens (see TokenScope*). Empty = session.
	Scope string `json:"scope,omitempty"`
	// RunID binds a run-scoped token to exactly one run.
	RunID string `json:"runID,omitempty"`
	// ActorID is the agent user a run-scoped token posts as. UserID stays
	// the invoker — permissions are always the invoking human's; ActorID is
	// authorship only.
	ActorID string `json:"actorID,omitempty"`
}

type RefreshToken struct {
	TokenHash string    `json:"tokenHash" dynamodbav:"tokenHash"`
	UserID    string    `json:"userID" dynamodbav:"userID"`
	ExpiresAt time.Time `json:"expiresAt" dynamodbav:"expiresAt"`
	CreatedAt time.Time `json:"createdAt" dynamodbav:"createdAt"`
	// RotatedAt marks the moment this token was used and superseded by a
	// successor. A rotated token is NOT deleted: the Set-Cookie carrying its
	// successor rides exactly one HTTP response, and on mobile networks that
	// response is regularly lost — the client then legitimately retries with
	// the only token it ever received. Deleting on rotation turned every
	// lost response into a forced re-login (see AuthService.RefreshAccessToken
	// for the reuse rules that keep rotation's replay protection intact).
	RotatedAt *time.Time `json:"rotatedAt,omitempty" dynamodbav:"rotatedAt,omitempty"`
	// SupersededBy is the hash of the successor issued when this token was
	// rotated. Reuse of a rotated token is allowed ONLY while that successor
	// is itself unused — a lost response means the successor's raw value was
	// destroyed with it, so nobody can ever present it.
	SupersededBy string `json:"supersededBy,omitempty" dynamodbav:"supersededBy,omitempty"`
	// FamilyID ties every token of one login session together across
	// rotations. A detected replay or a logout revokes the whole family —
	// deleting only the presented row left its rotated predecessor (or a
	// stolen sibling) able to mint a fresh session.
	FamilyID string `json:"familyID,omitempty" dynamodbav:"familyID,omitempty"`
	// AuthTime is when the user actually authenticated (the login), carried
	// unchanged across rotations so a session has an absolute lifetime no
	// matter how often it refreshes.
	AuthTime *time.Time `json:"authTime,omitempty" dynamodbav:"authTime,omitempty"`
}

// SessionRevocation is the outcome of signing every account out at once.
type SessionRevocation struct {
	// SignedOut counts the accounts that had a session and lost it.
	SignedOut int `json:"signedOut"`
	// Sessions counts the refresh tokens deleted, rotated ones included.
	Sessions int `json:"sessions"`
	// Failed counts the accounts whose sessions could not be revoked. Running
	// it again retries them; accounts already signed out are skipped.
	Failed int `json:"failed"`
}

// SessionRevocationState is where a queued sign-everyone-out run is.
type SessionRevocationState string

const (
	SessionRevocationQueued  SessionRevocationState = "queued"
	SessionRevocationRunning SessionRevocationState = "running"
	SessionRevocationDone    SessionRevocationState = "done"
	// SessionRevocationFailed means the run gave up after its retries; some
	// accounts may still be signed in.
	SessionRevocationFailed SessionRevocationState = "failed"
)

// SessionRevocationRun is one queued sign-everyone-out run.
type SessionRevocationRun struct {
	ID    string                 `json:"id"`
	State SessionRevocationState `json:"state"`
	// Result is set once the run is done.
	Result *SessionRevocation `json:"result,omitempty"`
}
