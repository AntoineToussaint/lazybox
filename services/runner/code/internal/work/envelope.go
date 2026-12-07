// Package work is the Runner-wide prompt log (prompts.go): what told each
// agent to do what, across conversations, for history and snippets. It also
// holds the permission levels conversations compare. The legacy missions it
// once modelled are retired: internal/legacymissions reads their logs, and
// planned missions (internal/missionv2) replace them.
package work

import (
	"encoding/json"
	"errors"
	"time"
)

// Prompt-log event types and the version this Runner writes and reads.
const (
	PromptSubmitted = "prompt.submitted"
	SnippetSent     = "snippet.sent"
)

var Versions = map[string]int{PromptSubmitted: 1, SnippetSent: 1}

// Known reports whether this Runner reads an event: a known type at a version
// it understands.
func Known(e Event) bool {
	v, ok := Versions[e.Type]
	return ok && e.V >= 1 && e.V <= v
}

// Actor kinds. Who did something is recorded, never inferred from text, and a
// human event is never attributed to an agent.
const (
	ActorHuman   = "human"
	ActorAgent   = "agent"
	ActorLazybox = "lazybox"
)

type Actor struct {
	Kind         string `json:"kind"`
	Role         string `json:"role,omitempty"`
	Conversation string `json:"conversation,omitempty"`
	Execution    string `json:"execution,omitempty"`
}

var Human = Actor{Kind: ActorHuman}

// Event is one record of the prompt log, in the envelope the legacy mission
// logs shared, so the file format is unchanged.
type Event struct {
	ID          string          `json:"id"`
	Seq         uint64          `json:"seq"`
	At          time.Time       `json:"at"`
	Mission     string          `json:"mission,omitempty"`
	Subject     string          `json:"subject"`
	Type        string          `json:"type"`
	V           int             `json:"v"`
	Actor       Actor           `json:"actor"`
	CausedBy    string          `json:"caused_by,omitempty"`
	Idempotency string          `json:"idempotency,omitempty"`
	Evidence    []string        `json:"evidence,omitempty"`
	Payload     json.RawMessage `json:"payload,omitempty"`
}

func decode[T any](e Event) (T, bool) {
	var v T
	if len(e.Payload) == 0 {
		return v, false
	}
	return v, json.Unmarshal(e.Payload, &v) == nil
}

// ErrRefused marks a request refused for a reason the caller can fix.
var ErrRefused = errors.New("refused")

// BaselineMember identifies a named checkout at a commit.
type BaselineMember struct {
	Name       string `json:"name"`
	Repository string `json:"repository"`
	Commit     string `json:"commit"`
}

// Permission levels, narrowest first. "inherit" (the provider's own default)
// has no known level and counts as ask.
const (
	PermissionReadOnly = "read-only"
	PermissionAsk      = "ask"
	PermissionYolo     = "yolo"
)

var permissionRank = map[string]int{PermissionReadOnly: 0, PermissionAsk: 1, PermissionYolo: 2}

// PermissionRank orders permission levels; ok is false for an unknown one.
func PermissionRank(p string) (int, bool) { r, ok := permissionRank[p]; return r, ok }

// EffectivePermission is the level a conversation runs at, for comparing:
// "inherit" and "" (the provider's default) count as ask.
func EffectivePermission(p string) string {
	if _, ok := permissionRank[p]; ok {
		return p
	}
	return PermissionAsk
}

// NarrowerPermission is the narrower of two levels.
func NarrowerPermission(a, b string) string {
	a, b = EffectivePermission(a), EffectivePermission(b)
	if permissionRank[a] <= permissionRank[b] {
		return a
	}
	return b
}
