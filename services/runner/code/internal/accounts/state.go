package accounts

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// WrongAccount is the reason of an account whose provider login is another
// address's than the one first seen for it, or could not be confirmed as that
// address's nor undone.
const WrongAccount = "wrong_account"

// LoginGone reports a provider that says it has no login at all, unlike an
// agent's request that was refused on one.
func LoginGone(o agent.AccountObservation) bool {
	return o.State == "auth_required" && (o.Reason == NotSignedIn || o.Reason == "native_account_read")
}

// NotSignedIn is the reason of an account with no provider login.
const NotSignedIn = "not_signed_in"

// State retains provider identity and availability metadata; authentication stays in provider
// credential stores or private token files, never in this JSON document.
type State struct {
	mu           sync.Mutex
	path         string
	observations map[string]agent.AccountObservation
}

func OpenState(path string) (*State, error) {
	s := &State{path: path, observations: map[string]agent.AccountObservation{}}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		if err = json.Unmarshal(data, &s.observations); err != nil {
			return nil, err
		}
		// Reports saved before the names were reconciled hold both.
		for id, value := range s.observations {
			value.Windows = oneWindowPerLimit(value.Windows)
			// Saved when one model's limit still marked the whole account.
			if value.ModelLimit() != "" {
				value = modelLimited(agent.AccountObservation{State: "available", Email: value.Email, Plan: value.Plan, Windows: value.Windows}, value)
			}
			s.observations[id] = value
		}
	}
	return s, nil
}

// oneWindowPerLimit names every limit once. When both names are present, the
// event's copy wins only if both say when they reset and its period is the
// later one: the two reset times of one period differ by a second.
func oneWindowPerLimit(windows []agent.UsageWindow) []agent.UsageWindow {
	queried := slices.IndexFunc(windows, func(w agent.UsageWindow) bool { return w.Name == agent.FableWindow })
	result := make([]agent.UsageWindow, 0, len(windows))
	for i, window := range windows {
		if queried >= 0 {
			event := slices.IndexFunc(windows, func(w agent.UsageWindow) bool { return w.Name == agent.FableEventWindow })
			later := event >= 0 && windows[queried].ResetAt > 0 && windows[event].ResetAt > windows[queried].ResetAt+60
			if i == event && !later || i == queried && later {
				continue
			}
		}
		if window.Name == agent.FableEventWindow {
			window.Name = agent.FableWindow
		}
		result = append(result, window)
	}
	return result
}
func (s *State) Observe(id string, observation agent.AccountObservation) error {
	if observation.State != "available" && observation.State != "exhausted" && observation.State != "throttled" && observation.State != "auth_required" && observation.State != "billing_error" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if known := s.observations[id]; known.Email != "" {
		switch {
		case observation.Email != "" && !strings.EqualFold(observation.Email, known.Email):
			// Another account's login is in this subscription's folder. Its
			// report is not this subscription's, and never renames it.
			observation = agent.AccountObservation{State: "auth_required", Reason: WrongAccount}
		case known.Reason == WrongAccount && observation.Email == "" && !LoginGone(observation):
			// Only a report that names the right account, or no login at all,
			// clears it; an agent still running on the other one does not.
			return nil
		}
	}
	if observation.ModelLimit() != "" {
		observation = modelLimited(s.observations[id], observation)
	}
	if observation.State == "throttled" && observation.ResetAt == 0 {
		delay := observation.RetryAfterSeconds
		if delay < 1 {
			delay = 60
		}
		observation.ResetAt = time.Now().Unix() + delay
	}
	next := make(map[string]agent.AccountObservation, len(s.observations)+1)
	for id, value := range s.observations {
		next[id] = value
	}
	// A native quota error often omits a reset already supplied by the
	// provider's rate-limit snapshot. Preserve that stronger evidence.
	if old, ok := s.observations[id]; ok && observation.State == "exhausted" && observation.ResetAt == 0 && old.State == "exhausted" && observation.Reason != "spend_control" {
		observation.ResetAt = old.ResetAt
	}
	if observation.ObservedAt == 0 {
		observation.ObservedAt = time.Now().UnixMilli()
	}
	old := s.observations[id]
	if observation.Email == "" {
		observation.Email = old.Email
	}
	windows := make(map[string]agent.UsageWindow)
	for _, window := range old.Windows {
		windows[window.Name] = window
	}
	for _, window := range oneWindowPerLimit(observation.Windows) {
		windows[window.Name] = window
	}
	observation.Windows = nil
	for _, window := range windows {
		if len(observation.Windows) < 32 {
			observation.Windows = append(observation.Windows, window)
		}
	}
	sort.Slice(observation.Windows, func(i, j int) bool { return observation.Windows[i].Name < observation.Windows[j].Name })
	if observation.Plan == "" {
		observation.Plan = old.Plan
	}
	next[id] = observation
	return s.save(next)
}

// modelLimited records a refusal at one model's limit: that limit is full, and
// any limit or billing problem of the whole account stands as it did. Reaching
// a limit took a working sign-in, so a lost one does not.
func modelLimited(old, refused agent.AccountObservation) agent.AccountObservation {
	full := agent.UsageWindow{Name: refused.ModelLimit(), UsedPercent: 100, ResetAt: refused.ResetAt, DurationMinutes: 7 * 24 * 60}
	for _, window := range oneWindowPerLimit(append(slices.Clone(old.Windows), refused.Windows...)) {
		if window.Name == full.Name && full.ResetAt == 0 && window.ResetAt > time.Now().Unix() {
			full.ResetAt = window.ResetAt
		}
	}
	result := refused
	result.State, result.Reason, result.ResetAt, result.RetryAfterSeconds = old.State, old.Reason, old.ResetAt, old.RetryAfterSeconds
	if result.State != "exhausted" && result.State != "throttled" && result.State != "billing_error" {
		result.State, result.Reason, result.ResetAt, result.RetryAfterSeconds = "available", "", 0, 0
	}
	windows := []agent.UsageWindow{full}
	for _, window := range oneWindowPerLimit(refused.Windows) {
		if window.Name != full.Name {
			windows = append(windows, window)
		}
	}
	result.Windows = windows
	return result
}

// ErrNotLimited is a Clear on an account with no limit on record.
var ErrNotLimited = errors.New("no limit is recorded for this subscription")

// Clear forgets a recorded usage limit: the owner says the account can take
// work again (its reset passed, or the provider reset it early). The account
// reads available until a provider reports otherwise; windows at 100% are
// dropped, since their numbers are what the owner overrode. Sign-in and
// billing problems are not limits and stay.
func (s *State) Clear(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.observations[id]
	full := false
	for _, window := range old.Windows {
		full = full || window.AccountWide() && window.UsedPercent >= 100
	}
	if !ok || (old.State != "exhausted" && old.State != "throttled" && !(old.State == "available" && full)) {
		return ErrNotLimited
	}
	cleared := agent.AccountObservation{State: "available", Email: old.Email, Plan: old.Plan, ObservedAt: time.Now().UnixMilli()}
	for _, window := range old.Windows {
		if !window.AccountWide() || window.UsedPercent < 100 {
			cleared.Windows = append(cleared.Windows, window)
		}
	}
	next := make(map[string]agent.AccountObservation, len(s.observations))
	for key, value := range s.observations {
		next[key] = value
	}
	next[id] = cleared
	return s.save(next)
}

// save writes the observations durably, then adopts them; s.mu is held.
func (s *State) save(next map[string]agent.AccountObservation) error {
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.path), ".availability-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return err
	}
	if err = os.Rename(f.Name(), s.path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(s.path))
	if err != nil {
		return err
	}
	err = errors.Join(dir.Sync(), dir.Close())
	if err != nil {
		return err
	}
	s.observations = next
	return nil
}
func (s *State) Observation(id string) agent.AccountObservation {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.observations[id]
	if !ok {
		return agent.AccountObservation{State: "unknown"}
	}
	value.Windows = append([]agent.UsageWindow(nil), value.Windows...)
	return value
}

// Capacity is the account's standing for automatic rotation.
type Capacity uint8

const (
	Unavailable Capacity = iota
	ProbeAllowed
	CapacityReported
)

// RotationCapacity considers both the account status and its usage windows.
// An elapsed reset permits a probe because the provider has yet to confirm capacity.
// modelLimit, when given, is the model's limit a conversation was refused at
// (AccountObservation.ModelLimit): for it, that limit counts like an account's.
// Without it, accounts all full for one model would be switched between forever.
func (s *State) RotationCapacity(id string, now time.Time, modelLimit string) Capacity {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.observations[id]
	if !ok {
		return ProbeAllowed
	}
	return CapacityOf(value, now, modelLimit)
}

// CapacityOf is RotationCapacity for an account whose provider reported
// value: the one rule for "this account can take work", which the
// availability report (and so every list of subscriptions) reads too.
func CapacityOf(value agent.AccountObservation, now time.Time, modelLimit string) Capacity {
	unix := now.Unix()
	capacity := CapacityReported
	switch value.State {
	case "available":
	case "exhausted", "throttled":
		if value.ResetAt <= 0 || value.ResetAt > unix {
			return Unavailable
		}
		capacity = ProbeAllowed
	default:
		return Unavailable
	}
	for _, window := range value.Windows {
		if (window.AccountWide() || window.Name == modelLimit) && window.UsedPercent >= 100 {
			if window.ResetAt <= 0 || window.ResetAt > unix {
				return Unavailable
			}
			capacity = ProbeAllowed
		}
	}
	return capacity
}

// ModelAtLimit reports whether the account's own limit for model is full and
// not yet reset (the rule CapacityOf applies to the account's limits): the
// account serves other models, not this one. "" never is.
func ModelAtLimit(value agent.AccountObservation, now time.Time, model string) bool {
	if model == "" {
		return false
	}
	for _, window := range value.Windows {
		if agent.LimitsModel(window.Name, model) && window.UsedPercent >= 100 && (window.ResetAt <= 0 || window.ResetAt > now.Unix()) {
			return true
		}
	}
	return false
}

// Eligible reports whether automatic rotation may try the account, for a
// conversation refused at modelLimit when one is given.
func (s *State) Eligible(id string, now time.Time, modelLimit string) bool {
	return s.RotationCapacity(id, now, modelLimit) != Unavailable
}
