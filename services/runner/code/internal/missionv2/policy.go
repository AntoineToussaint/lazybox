package missionv2

import (
	_ "embed"
	"encoding/json"
	"errors"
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
	Watchdog                                            *bool `json:"watchdog,omitempty"`
	Schema, ID                                          string
	Version                                             uint32
	CoordinatorPrompt, TaskPrompt, WakePrompt           string
	IdleGrace, QuietReminder, WorkerStall, RoundTimeout string
	NoProgressLimit, StartsPerHour, WakesPerHour        int
}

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
