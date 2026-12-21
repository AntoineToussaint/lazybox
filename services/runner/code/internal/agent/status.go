package agent

import (
	"slices"
	"strings"
	"time"
	"unicode"
)

// Status is observed execution state. Done means a provider turn completed;
// it does not accept a work item or close the conversation.
type Status string

const (
	Starting        Status = "starting"
	Ready           Status = "ready"
	Running         Status = "running"
	WaitingInput    Status = "waiting_input"
	WaitingApproval Status = "waiting_approval"
	Done            Status = "done"
	Interrupted     Status = "interrupted"
	Failed          Status = "failed"
	Stopped         Status = "stopped"
	Unknown         Status = "unknown"
	Switching       Status = "switching_profile"
)

// ActivitySummaryRunes bounds the text in one sidebar row.
const ActivitySummaryRunes = 220

type Activity struct {
	ID             string    `json:"id"`
	ParentID       string    `json:"parentId,omitempty"`
	NativeID       string    `json:"nativeId,omitempty"`
	Name           string    `json:"name"`
	Kind           string    `json:"kind"`
	Status         Status    `json:"status"`
	LastTurnStatus string    `json:"lastTurnStatus,omitempty"`
	UpdatedAt      time.Time `json:"updatedAt"`
	// TurnEndedAt is when the agent's last turn ended. Unlike UpdatedAt, no
	// status report or Runner restart moves it.
	TurnEndedAt time.Time `json:"turnEndedAt,omitzero"`
	// TurnStartedAt is when the agent's current or last turn began.
	TurnStartedAt time.Time `json:"turnStartedAt,omitzero"`
	// Phase is what the agent reports doing inside a turn: working,
	// requesting, thinking, responding, compacting or tool. It is empty
	// between turns and while the agent waits for the person.
	Phase string `json:"phase,omitempty"`
	// Tool names the tool during the tool phase, when the provider reports it.
	Tool string `json:"tool,omitempty"`
	// PhaseSince is when Phase or Tool last changed.
	PhaseSince time.Time `json:"phaseSince,omitzero"`
	// AgentType is the type a sub-agent was spawned as (Explore,
	// general-purpose, a Codex role), when the provider reports it.
	AgentType string `json:"agentType,omitempty"`
	// Brief quotes the instructions the parent spawned the sub-agent with, as
	// a bounded excerpt; empty when the provider reports none.
	Brief string `json:"brief,omitempty"`
	// Detail is the sub-agent's latest progress line while it works, as a
	// bounded excerpt. An outcome report clears it.
	Detail string `json:"detail,omitempty"`
	// ResponseTail is the newest prose in the current responding phase.
	// Keep it separate from provider-reported progress in Detail.
	ResponseTail string `json:"responseTail,omitempty"`
	// Outcome quotes what the sub-agent reported when its run ended, as a
	// bounded excerpt; empty when the provider reports none.
	Outcome string `json:"outcome,omitempty"`
	// Tokens is the sub-agent's total token use and ToolUses its tool-call
	// count: the provider's latest cumulative figures, kept monotonic against
	// late reports; 0 where it reports none (Codex sub-threads).
	Tokens   int64 `json:"tokens,omitempty"`
	ToolUses int64 `json:"toolUses,omitempty"`
}

// ToolFile is one file a tool call names to read or change, as its emitter
// states it in the tool_call event's "files". The provider boundary knows what
// a call names while it holds the whole input, so no reader interprets tool
// names or a cut preview for it.
//
// It says what the call set out to do, when it was announced: an edit the
// person then declines, or one that fails, has stated its file all the same.
// An emitter states each file of a call once, on the first event that names
// it, so the files of a call are those of all its events.
type ToolFile struct {
	// Path is absolute, as the providers name files; a relative one is
	// relative to the conversation's working directory.
	Path string `json:"path"`
	// Kind is read or edit; a deletion or a move is an edit.
	Kind string `json:"kind"`
}

// ToolFilesLimit bounds the files one tool_call event states, and
// ToolFilePathLimit the bytes of a path.
const (
	ToolFilesLimit    = 128
	ToolFilePathLimit = 4096
)

// ToolFiles is files as a tool_call event may state them: each path once for
// a kind, none empty, of an unknown kind or over-long (a cut path would name
// another file), and at most ToolFilesLimit of them.
func ToolFiles(files []ToolFile) []ToolFile {
	var out []ToolFile
	for _, f := range files {
		if f.Path == "" || len(f.Path) > ToolFilePathLimit || (f.Kind != "read" && f.Kind != "edit") || slices.Contains(out, f) {
			continue
		}
		if out = append(out, f); len(out) == ToolFilesLimit {
			break
		}
	}
	return out
}

// FileTouch is one file an agent's tool call read or changed: a live
// observation for activity readers. The journal's tool_activity events stay
// the record; touches are folded from the files they state and are never
// saved.
type FileTouch struct {
	// Sequence orders the touches of one engine run, from 1.
	Sequence int64 `json:"sequence"`
	// Path is the file as the call's emitter stated it.
	Path string `json:"path"`
	// AgentID is the agent whose call it was; "root" for the main agent.
	AgentID string `json:"agentId"`
	// Kind is read or edit.
	Kind string    `json:"kind"`
	At   time.Time `json:"at"`
}

// BoundedRunes cuts text to limit runes, marking the cut with an ellipsis, so
// a quoted brief or report is journaled and served at a bounded size.
func BoundedRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}

// AccountObservation only contains provider-reported account and availability facts, never
// credential material. Context/budget failures are execution limits, not quotas.
type UsageWindow struct {
	Name            string  `json:"name"`
	DurationMinutes int64   `json:"durationMinutes,omitempty"`
	UsedPercent     float64 `json:"usedPercent"`
	ResetAt         int64   `json:"resetAt,omitempty"`
}

// AccountWide reports whether this window can constrain the whole subscription.
func (w UsageWindow) AccountWide() bool {
	return !strings.HasPrefix(w.Name, "model:") && w.Name != "seven_day_sonnet" && w.Name != "seven_day_opus" && w.Name != "seven_day_oauth_apps"
}

type AccountObservation struct {
	Email             string        `json:"email,omitempty"`
	Windows           []UsageWindow `json:"windows,omitempty"`
	Plan              string        `json:"plan,omitempty"`
	ObservedAt        int64         `json:"observedAt,omitempty"`
	State             string        `json:"state"`
	Reason            string        `json:"reason,omitempty"`
	ResetAt           int64         `json:"resetAt,omitempty"`
	RetryAfterSeconds int64         `json:"retryAfterSeconds,omitempty"`
}

// Claude reports one limit, Fable's weekly allowance, under two names: a usage
// query names it by model, a live rate-limit event by its internal type
// ("Fable limit" in Claude Code). Saved reports use FableWindow.
const (
	FableEventWindow = "seven_day_overage_included"
	FableWindow      = "model:Fable"
)

// ModelLimit is the window of the one model whose limit this report was
// refused at, or "". The account itself still serves other models.
func (o AccountObservation) ModelLimit() string {
	if o.State != "exhausted" {
		return ""
	}
	switch {
	case o.Reason == FableEventWindow:
		return FableWindow
	case o.Reason == "seven_day_opus", o.Reason == "seven_day_sonnet", modelWindow(o.Reason):
		return o.Reason
	}
	return ""
}

// LimitLiftedFor reports whether a conversation stopped at a usage limit can
// go on with model: the limit it stopped at is one model's own and model
// does not draw on it. Any model's limit counts, named by its refusal
// (ModelLimit) or, when that name is gone, by the observation's windows: only
// when they show the account itself has room (an account-wide window
// reported, none full) and every full one is another model's. An exhaustion
// no window shows (credits, say) never lifts; nor does a limit of model
// itself, or no model ("" keeps the provider's default).
func LimitLiftedFor(account *AccountObservation, model string, now time.Time) bool {
	if account == nil || account.State != "exhausted" || strings.TrimSpace(model) == "" {
		return false
	}
	if window := account.ModelLimit(); window != "" {
		return !LimitsModel(window, model)
	}
	if account.Reason != "" {
		return false // A named limit of the whole subscription.
	}
	other, accountRoom := false, false
	for _, window := range account.Windows {
		full := window.UsedPercent >= 100 && (window.ResetAt <= 0 || window.ResetAt > now.Unix())
		if window.AccountWide() && !modelWindow(window.Name) {
			if full {
				return false
			}
			accountRoom = true
			continue
		}
		if !full {
			continue
		}
		if !modelWindow(window.Name) || LimitsModel(window.Name, model) {
			return false
		}
		other = true
	}
	return other && accountRoom
}

// modelWindow reports whether window is one model's own limit: a model it
// names ("model:" alone names none and is not one), or Opus's or Sonnet's.
func modelWindow(window string) bool {
	if name, ok := strings.CutPrefix(window, "model:"); ok {
		return strings.TrimSpace(name) != ""
	}
	return window == "seven_day_opus" || window == "seven_day_sonnet"
}

// LimitsModel reports whether window is the limit of one model that model
// draws on. Claude names a model's own limit by its family: a usage query as
// "model:<display name>" ("model:Fable"), older reports as seven_day_opus or
// seven_day_sonnet; a model ID or alias names its family as one of its words
// ("claude-fable-5-2", "opus"). An account-wide window is not one model's.
func LimitsModel(window, model string) bool {
	family := ""
	switch {
	case strings.HasPrefix(window, "model:"):
		if words := strings.Fields(strings.TrimPrefix(window, "model:")); len(words) > 0 {
			family = strings.ToLower(words[0])
		}
	case window == "seven_day_opus":
		family = "opus"
	case window == "seven_day_sonnet":
		family = "sonnet"
	}
	if family == "" {
		return false
	}
	return slices.Contains(strings.FieldsFunc(strings.ToLower(model), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), family)
}

func LimitState(code string) string {
	switch code {
	case "usageLimitExceeded", "usage_limit_exceeded", "credits_required", "subscription_exhausted":
		return "exhausted"
	case "rateLimitExceeded", "rate_limit", "rate_limit_error":
		return "throttled"
	case "unauthorized", "authentication_failed", "oauth_org_not_allowed", "cloud_credential_error", "not_logged_in":
		return "auth_required"
	case "contextWindowExceeded", "context_length_exceeded":
		return "context_full"
	case "sessionBudgetExceeded", "error_max_budget_usd", "error_max_turns":
		return "budget_exceeded"
	case "billing_error":
		return "billing_error"
	default:
		return "unknown"
	}
}

func TurnStatus(outcome string) Status {
	switch outcome {
	case "completed", "success":
		return Done
	case "interrupted", "canceled", "cancelled", "stopped":
		return Interrupted
	case "failed", "error":
		return Failed
	default:
		return Unknown
	}
}

// shellToolKinds are the Claude tools that run a command, not an agent
// (workers/claude-sdk permissions.ts COMMAND_TOOL_NAMES).
var shellToolKinds = map[string]bool{"Bash": true, "Monitor": true, "PowerShell": true}

// PhantomShellFork reports the shape of a sub-agent an earlier Claude worker
// announced in error and never ended: a shell command that ran past its
// timeout and moved to the background was also taken for a forked run of its
// call (`claude-tool:<call>`, the shell tool's kind, no native task id). The
// command is its own background task; nothing real has this shape, and the
// worker no longer announces it (workers/claude-sdk status.ts).
func PhantomShellFork(id, kind, nativeID string) bool {
	return id != "root" && nativeID == "" && shellToolKinds[kind] && strings.Contains(id, "claude-tool:")
}

// EndPhantomShellForks ends the phantoms a saved snapshot still shows running.
func EndPhantomShellForks(agents map[string]Activity, now time.Time) {
	for id, a := range agents {
		if !PhantomShellFork(id, a.Kind, a.NativeID) || (a.Status != Running && a.Status != Starting) {
			continue
		}
		a.Status, a.Phase, a.Tool = Done, "", ""
		a.UpdatedAt, a.PhaseSince = now, now
		agents[id] = a
	}
}
