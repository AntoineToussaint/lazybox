package accounts

import (
	"encoding/json"
	"errors"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAvailabilityPersistsAndOnlyReprobesAfterReset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accounts", "availability.json")
	state, err := OpenState(path)
	if err != nil {
		t.Fatal(err)
	}
	reset := time.Now().Add(time.Hour).Unix()
	for id, observation := range map[string]agent.AccountObservation{"a": {State: "exhausted", ResetAt: reset}, "b": {State: "auth_required"}, "c": {State: "context_full"}, "d": {State: "throttled"}} {
		if err = state.Observe(id, observation); err != nil {
			t.Fatal(err)
		}
	}
	state, err = OpenState(path)
	if err != nil {
		t.Fatal(err)
	}
	if state.Eligible("a", time.Now(), "") || state.Eligible("b", time.Now(), "") || state.Eligible("d", time.Now(), "") || !state.Eligible("a", time.Unix(reset, 0), "") || !state.Eligible("c", time.Now(), "") {
		t.Fatal("wrong eligibility")
	}
	if state.Observation("b").State != "auth_required" || state.Observation("missing").State != "unknown" {
		t.Fatal("observation not retained")
	}
}

func TestUsageWindowsMergeWithoutInventingMissingDataAndPersistIndependently(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	state, err := OpenState(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = state.Observe("a", agent.AccountObservation{State: "available", Plan: "plus", Email: "saved@example.invalid", Windows: []agent.UsageWindow{{Name: "primary", UsedPercent: 45}, {Name: "secondary", UsedPercent: 60}}}); err != nil {
		t.Fatal(err)
	}
	if err = state.Observe("a", agent.AccountObservation{State: "available", Windows: []agent.UsageWindow{{Name: "primary", UsedPercent: 85}}}); err != nil {
		t.Fatal(err)
	}
	state, err = OpenState(path)
	if err != nil {
		t.Fatal(err)
	}
	observation := state.Observation("a")
	if len(observation.Windows) != 2 || observation.Windows[0].UsedPercent != 85 || observation.Windows[1].UsedPercent != 60 || observation.Plan != "plus" || observation.Email != "saved@example.invalid" || observation.ObservedAt == 0 {
		t.Fatalf("%+v", observation)
	}
	observation.Windows[0].UsedPercent = 0
	if state.Observation("a").Windows[0].UsedPercent != 85 {
		t.Fatal("mutable quota snapshot")
	}
	if len(state.Observation("b").Windows) != 0 || state.Observation("b").State != "unknown" || state.Observation("b").Email != "" {
		t.Fatal("missing account invented quota")
	}
}

func TestRotationCapacityChecksAllWindows(t *testing.T) {
	state, err := OpenState(filepath.Join(t.TempDir(), "availability.json"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err = state.Observe("a", agent.AccountObservation{State: "available", Windows: []agent.UsageWindow{
		{Name: "session", UsedPercent: 100, ResetAt: now.Add(-time.Minute).Unix()},
		{Name: "weekly", UsedPercent: 100, ResetAt: now.Add(time.Hour).Unix()},
	}}); err != nil {
		t.Fatal(err)
	}
	if state.Eligible("a", now, "") {
		t.Fatal("the weekly limit still blocks rotation")
	}
	if got := state.RotationCapacity("a", now.Add(time.Hour), ""); got != ProbeAllowed {
		t.Fatalf("after both windows reset, capacity = %v, want probe allowed", got)
	}
	if err = state.Observe("a", agent.AccountObservation{State: "available", Windows: []agent.UsageWindow{
		{Name: "weekly", UsedPercent: 100},
	}}); err != nil {
		t.Fatal(err)
	}
	if state.Eligible("a", now.Add(time.Hour), "") {
		t.Fatal("a full window without a reset still blocks rotation")
	}
}

func TestClearForgetsALimitButNotSignInOrBilling(t *testing.T) {
	path := filepath.Join(t.TempDir(), "availability.json")
	state, err := OpenState(path)
	if err != nil {
		t.Fatal(err)
	}
	reset := time.Now().Add(time.Hour).Unix()
	for id, observation := range map[string]agent.AccountObservation{
		"limited": {State: "exhausted", ResetAt: reset, Plan: "max", Email: "kept@example.invalid", Windows: []agent.UsageWindow{{Name: "five_hour", UsedPercent: 100, ResetAt: reset}, {Name: "weekly", UsedPercent: 40}}},
		"full":    {State: "available", Windows: []agent.UsageWindow{{Name: "weekly", UsedPercent: 100}}},
		"signin":  {State: "auth_required"},
		"fine":    {State: "available"},
	} {
		if err = state.Observe(id, observation); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"limited", "full"} {
		if err = state.Clear(id); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
	}
	for _, id := range []string{"signin", "fine", "missing"} {
		if err = state.Clear(id); !errors.Is(err, ErrNotLimited) {
			t.Fatalf("%s: got %v, want ErrNotLimited", id, err)
		}
	}
	// Durable: a Runner restart keeps the cleared limit cleared.
	state, err = OpenState(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	cleared := state.Observation("limited")
	if cleared.State != "available" || cleared.ResetAt != 0 || cleared.Plan != "max" || cleared.Email != "kept@example.invalid" || len(cleared.Windows) != 1 || cleared.Windows[0].Name != "weekly" || cleared.ObservedAt == 0 {
		t.Fatalf("%+v", cleared)
	}
	if state.RotationCapacity("limited", now, "") != CapacityReported || state.RotationCapacity("full", now, "") != CapacityReported {
		t.Fatal("a cleared limit still blocks rotation")
	}
	if state.Observation("signin").State != "auth_required" {
		t.Fatal("a sign-in problem was cleared")
	}
}

func TestModelLimitLeavesAccountAvailable(t *testing.T) {
	state, err := OpenState(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	err = state.Observe("a", agent.AccountObservation{State: "available", Windows: []agent.UsageWindow{
		{Name: "model:Fable", UsedPercent: 100}, {Name: "seven_day", UsedPercent: 52},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if state.RotationCapacity("a", time.Now(), "") != CapacityReported {
		t.Fatal("model limit blocked account rotation")
	}
	if !errors.Is(state.Clear("a"), ErrNotLimited) {
		t.Fatal("model limit allowed account override")
	}
}

// Claude names Fable's weekly limit one way in a usage query and another in a
// live event. It is one limit, of one model: a refresh updates it.
func TestFableLimitIsKeptOnceUnderEitherName(t *testing.T) {
	event := func(used float64, reset int64) agent.UsageWindow {
		return agent.UsageWindow{Name: "seven_day_overage_included", UsedPercent: used, ResetAt: reset, DurationMinutes: 10080}
	}
	queried := func(used float64, reset int64) agent.UsageWindow {
		return agent.UsageWindow{Name: "model:Fable", UsedPercent: used, ResetAt: reset, DurationMinutes: 10080}
	}
	const week = 7 * 24 * 3600
	reset := time.Now().Unix() + 3600
	for name, test := range map[string]struct {
		saved []agent.UsageWindow
		want  agent.UsageWindow
	}{
		"the same period, a second apart": {[]agent.UsageWindow{queried(100, reset-1), event(99, reset)}, queried(100, reset-1)},
		"an event of an earlier period":   {[]agent.UsageWindow{event(99, reset-week), queried(2, reset)}, queried(2, reset)},
		"an event of a later period":      {[]agent.UsageWindow{queried(100, reset-week), event(3, reset)}, queried(3, reset)},
		"a query without a reset time":    {[]agent.UsageWindow{event(99, reset), queried(0, 0)}, queried(0, 0)},
		"only an event":                   {[]agent.UsageWindow{event(100, reset)}, queried(100, reset)},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.json")
			data, err := json.Marshal(map[string]agent.AccountObservation{"a": {State: "available", Windows: test.saved}})
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			state, err := OpenState(path)
			if err != nil {
				t.Fatal(err)
			}
			if got := state.Observation("a").Windows; len(got) != 1 || got[0] != test.want {
				t.Fatalf("saved report: %+v, want %+v", got, test.want)
			}
			if state.RotationCapacity("a", time.Now(), "") != CapacityReported {
				t.Fatal("one model's limit blocked the account")
			}
			// Neither name brings the second row back.
			for _, next := range []agent.UsageWindow{event(40, reset), queried(41, reset)} {
				if err = state.Observe("a", agent.AccountObservation{State: "available", Windows: []agent.UsageWindow{next}}); err != nil {
					t.Fatal(err)
				}
				if got := state.Observation("a").Windows; len(got) != 1 || got[0].Name != "model:Fable" || got[0].UsedPercent != next.UsedPercent {
					t.Fatalf("after %+v: %+v", next, got)
				}
			}
		})
	}
}

// A refusal at one model's limit fills that limit, for conversations refused
// at it. Other models, and what is known of the whole account, stay as they were.
func TestModelRefusalBlocksOnlyThatModel(t *testing.T) {
	now := time.Now()
	reset := now.Add(time.Hour).Unix()
	refused := func(reason string, resetAt int64) agent.AccountObservation {
		return agent.AccountObservation{State: "exhausted", Reason: reason, ResetAt: resetAt, Windows: []agent.UsageWindow{{Name: reason, UsedPercent: 99, ResetAt: resetAt, DurationMinutes: 10080}}}
	}
	for reason, window := range map[string]string{"seven_day_overage_included": "model:Fable", "seven_day_opus": "seven_day_opus", "seven_day_sonnet": "seven_day_sonnet"} {
		for name, test := range map[string]struct {
			old    agent.AccountObservation
			state  string
			others Capacity
		}{
			"first report":  {agent.AccountObservation{}, "available", CapacityReported},
			"available":     {agent.AccountObservation{State: "available", Windows: []agent.UsageWindow{{Name: "seven_day", UsedPercent: 52}}}, "available", CapacityReported},
			"account limit": {agent.AccountObservation{State: "exhausted", Reason: "five_hour", ResetAt: reset}, "exhausted", Unavailable},
			"lost sign-in":  {agent.AccountObservation{State: "auth_required", Reason: "authentication_failed"}, "available", CapacityReported},
			"billing":       {agent.AccountObservation{State: "billing_error"}, "billing_error", Unavailable},
		} {
			t.Run(reason+"/"+name, func(t *testing.T) {
				state, err := OpenState(filepath.Join(t.TempDir(), "state.json"))
				if err != nil {
					t.Fatal(err)
				}
				if err = errors.Join(state.Observe("a", test.old), state.Observe("a", refused(reason, reset))); err != nil {
					t.Fatal(err)
				}
				// The coarse error that follows says no reset: the known one stays.
				if err = state.Observe("a", agent.AccountObservation{State: "exhausted", Reason: reason}); err != nil {
					t.Fatal(err)
				}
				got := state.Observation("a")
				full := agent.UsageWindow{}
				for _, w := range got.Windows {
					if w.Name == window {
						full = w
					}
				}
				if got.State != test.state || full.UsedPercent != 100 || full.ResetAt != reset {
					t.Fatalf("%+v", got)
				}
				if c := state.RotationCapacity("a", now, ""); c != test.others {
					t.Fatalf("other models: %v, want %v", c, test.others)
				}
				if state.Eligible("a", now, window) {
					t.Fatal("offered to a conversation refused at the same limit")
				}
				if c := state.RotationCapacity("a", now.Add(2*time.Hour), window); test.state == "available" && c != ProbeAllowed {
					t.Fatalf("after its reset: %v", c)
				}
			})
		}
	}
	// A report saved while a model's limit still marked the whole account.
	path := filepath.Join(t.TempDir(), "state.json")
	data, _ := json.Marshal(map[string]agent.AccountObservation{"a": refused("seven_day_overage_included", reset)})
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	state, err := OpenState(path)
	if err != nil {
		t.Fatal(err)
	}
	if !state.Eligible("a", now, "") || state.Eligible("a", now, "model:Fable") {
		t.Fatalf("saved: %+v", state.Observation("a"))
	}
}
