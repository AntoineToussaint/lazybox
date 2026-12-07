package missionv2

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

//go:embed default-policy.json
var DefaultPolicy string

type PolicyPin struct {
	ID, Digest, Content string
	Version             uint32
}
type PolicyManifest struct {
	Watchdog   *bool `json:"watchdog,omitempty"`
	Schema, ID string
	// Name and Description label the policy in the New mission picker.
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	// Consultants is the council roster: each named role is a consultant
	// that reviews blind in the same round. Empty keeps the single unnamed
	// consultant the mission's consultant profile runs.
	Consultants                                         []PolicyConsultant `json:"consultants,omitempty"`
	Version                                             uint32
	CoordinatorPrompt, TaskPrompt, WakePrompt           string
	IdleGrace, QuietReminder, WorkerStall, RoundTimeout string
	NoProgressLimit, StartsPerHour, WakesPerHour        int
}

// PolicyConsultant is one named council role and the focus it reviews with.
type PolicyConsultant struct {
	Role   string `json:"role"`
	Prompt string `json:"prompt"`
}

// MaxConsultants bounds a roster: every role is a paid read-only session per round.
const MaxConsultants = 4

func (p PolicyManifest) WatchdogEnabled() bool { return p.Watchdog == nil || *p.Watchdog }

func ParsePolicy(raw string) (PolicyManifest, PolicyPin, error) {
	var p PolicyManifest
	if len(raw) > 64<<10 || !json.Valid([]byte(raw)) {
		return p, PolicyPin{}, errors.New("invalid mission policy JSON")
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, PolicyPin{}, err
	}
	if p.Schema != "mission-policy.v1" || !planID.MatchString(p.ID) || p.Version == 0 || strings.TrimSpace(p.CoordinatorPrompt) == "" || strings.TrimSpace(p.TaskPrompt) == "" || strings.TrimSpace(p.WakePrompt) == "" {
		return p, PolicyPin{}, errors.New("incomplete mission policy")
	}
	for _, value := range []string{p.IdleGrace, p.QuietReminder, p.WorkerStall, p.RoundTimeout} {
		d, err := time.ParseDuration(value)
		if err != nil || d < time.Second || d > 24*time.Hour {
			return p, PolicyPin{}, errors.New("policy durations must be between one second and one day")
		}
	}
	for _, limit := range []int{p.NoProgressLimit, p.StartsPerHour, p.WakesPerHour} {
		if limit < 1 || limit > 60 {
			return p, PolicyPin{}, errors.New("policy limits must be in the range 1 to 60")
		}
	}
	if len(p.Name) > 80 || len(p.Description) > 1024 {
		return p, PolicyPin{}, errors.New("policy name is at most 80 bytes and its description at most 1 KiB")
	}
	if len(p.Consultants) > MaxConsultants {
		return p, PolicyPin{}, fmt.Errorf("a policy names at most %d consultants", MaxConsultants)
	}
	roles := map[string]bool{}
	for _, c := range p.Consultants {
		if !planID.MatchString(c.Role) || roles[c.Role] {
			return p, PolicyPin{}, fmt.Errorf("consultant role %q must be a unique lowercase identifier", c.Role)
		}
		roles[c.Role] = true
		if strings.TrimSpace(c.Prompt) == "" || len(c.Prompt) > 8<<10 {
			return p, PolicyPin{}, fmt.Errorf("consultant %s needs a prompt of at most 8 KiB", c.Role)
		}
	}
	return p, PolicyPin{ID: p.ID, Digest: Digest(raw), Content: raw, Version: p.Version}, nil
}
func (s State) ManifestPolicy() (PolicyManifest, error) {
	m, p, err := ParsePolicy(s.PolicyPin.Content)
	if err == nil && p.Digest != s.PolicyPin.Digest {
		err = errors.New("pinned policy digest changed")
	}
	return m, err
}
func pruneHour(in []time.Time, now time.Time) []time.Time {
	var out []time.Time
	for _, t := range in {
		if t.After(now.Add(-time.Hour)) {
			out = append(out, t)
		}
	}
	return out
}
