package agent

import "testing"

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
