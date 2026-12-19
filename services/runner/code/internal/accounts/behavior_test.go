package accounts

import (
	"strings"
	"testing"
)

func TestAutonomousKeepsAuthoritySeparate(t *testing.T) {
	o := Options{BehaviorProfile: "autonomous-v1", Permission: "read-only"}
	if err := o.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, rule := range []string{"already authorized", "say go", "material difference", "independent work", "never grants permission", "plan mode"} {
		if !strings.Contains(o.BehaviorInstructions(), rule) {
			t.Errorf("missing %q", rule)
		}
	}
	if o.Permission != "read-only" {
		t.Fatal("changed permission")
	}
}

func TestParallelDelegationIsOptIn(t *testing.T) {
	o := Options{BehaviorProfile: "parallel-v1", Permission: "read-only", Workflow: "plan"}
	if err := o.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, rule := range []string{handsOnBehavior, "Use native sub-agents early", "continue solo", "disjoint files", "plan mode", "verify the combined result"} {
		if !strings.Contains(o.BehaviorInstructions(), rule) {
			t.Errorf("missing %q", rule)
		}
	}
	for _, profile := range []string{"", "hands-on-v2", "balanced-v2", "autonomous-v1", CheckInFirst} {
		o.BehaviorProfile = profile
		if strings.Contains(o.BehaviorInstructions(), "sub-agents") {
			t.Errorf("unexpected delegation for %q", profile)
		}
	}
}
