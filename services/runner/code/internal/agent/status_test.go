package agent

import (
	"testing"
	"time"
)

// A model draws on the limit named for its family, by any of the names Claude
// gives it; an account-wide limit, or another family's, is not its own.
func TestLimitsModelMapsAModelToTheLimitItDrawsOn(t *testing.T) {
	for _, c := range []struct {
		window, model string
		want          bool
	}{
		{"model:Fable", "claude-fable-5-2", true},
		{"model:Fable", "fable", true},
		{"model:Fable 5", "claude-fable-5-2[1m]", true},
		{"model:Fable", "claude-opus-5-5", false},
		{"seven_day_opus", "claude-opus-5-5", true},
		{"seven_day_opus", "opus", true},
		{"seven_day_sonnet", "claude-sonnet-5-5", true},
		{"seven_day_sonnet", "claude-opus-5-5", false},
		{"seven_day", "claude-fable-5-2", false},
		{"five_hour", "claude-opus-5-5", false},
		{"model:Fable", "", false},
		{"model:", "claude-fable-5-2", false},
		{"model:Fable", "claude-fableish-1", false},
		{"model:Fable", "gpt-6.2-sol", false},
	} {
		if got := LimitsModel(c.window, c.model); got != c.want {
			t.Errorf("LimitsModel(%q, %q) = %v, want %v", c.window, c.model, got, c.want)
		}
	}
}

// Whether a conversation stopped at a limit can go on with another model:
// only past one model's own limit, and only with a model that does not draw
// on it. When the refusal's name is gone, the full windows decide.
func TestLimitLiftedFor(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	later := now.Add(time.Hour).Unix()
	full := func(name string) UsageWindow { return UsageWindow{Name: name, UsedPercent: 100, ResetAt: later} }
	for _, c := range []struct {
		name    string
		account *AccountObservation
		model   string
		want    bool
	}{
		{"nothing recorded", nil, "opus", false},
		{"not at a limit", &AccountObservation{State: "available"}, "opus", false},
		{"Fable refusal, Opus", &AccountObservation{State: "exhausted", Reason: FableEventWindow}, "claude-opus-5-5", true},
		{"Fable refusal, Fable", &AccountObservation{State: "exhausted", Reason: FableEventWindow}, "claude-fable-5-2", false},
		{"named whole-subscription limit", &AccountObservation{State: "exhausted", Reason: "seven_day", Windows: []UsageWindow{full(FableWindow)}}, "opus", false},
		{"name gone, only Fable full", &AccountObservation{State: "exhausted", Windows: []UsageWindow{full(FableWindow), {Name: "seven_day", UsedPercent: 40}}}, "claude-opus-5-5", true},
		{"name gone, Fable full, Fable chosen", &AccountObservation{State: "exhausted", Windows: []UsageWindow{full(FableWindow)}}, "fable", false},
		{"name gone, whole subscription full too", &AccountObservation{State: "exhausted", Windows: []UsageWindow{full(FableWindow), full("seven_day")}}, "opus", false},
		{"name gone, a non-model window full", &AccountObservation{State: "exhausted", Windows: []UsageWindow{full(FableWindow), full("seven_day_oauth_apps")}}, "opus", false},
		{"name gone, Fable's limit already reset", &AccountObservation{State: "exhausted", Windows: []UsageWindow{{Name: FableWindow, UsedPercent: 100, ResetAt: now.Add(-time.Minute).Unix()}}}, "opus", false},
		{"name gone, nothing known", &AccountObservation{State: "exhausted"}, "opus", false},
		{"no model chosen", &AccountObservation{State: "exhausted", Reason: FableEventWindow}, " ", false},
		{"a model limit that names no model", &AccountObservation{State: "exhausted", Reason: "model:"}, "opus", false},
		{"a model limit named with spaces only", &AccountObservation{State: "exhausted", Reason: "model:  "}, "opus", false},
		{"name gone, Fable full, the account's own windows unreported (credits, say)", &AccountObservation{State: "exhausted", Windows: []UsageWindow{full(FableWindow)}}, "opus", false},
	} {
		if got := LimitLiftedFor(c.account, c.model, now); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
