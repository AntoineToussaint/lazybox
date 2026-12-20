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

func TestParallelDelegationIsIndependent(t *testing.T) {
	for _, profile := range []string{"", "hands-on-v2", "balanced-v2", "autonomous-v1", CheckInFirst} {
		o := Options{BehaviorProfile: profile, Permission: "read-only", Workflow: "plan"}
		base := o.BehaviorInstructions()
		if strings.Contains(base, "sub-agents") {
			t.Errorf("unexpected delegation for %q", profile)
		}
		o.ParallelDelegation = true
		if err := o.Validate(); err != nil {
			t.Fatal(err)
		}
		if got := o.BehaviorInstructions(); got != strings.TrimSpace(base+"\n\n"+parallelInstructions) {
			t.Errorf("profile %q lost or changed with delegation: %s", profile, got)
		}
	}
	if err := (Options{BehaviorProfile: "unknown", ParallelDelegation: true}).Validate(); err == nil {
		t.Fatal("delegation masked invalid behavior profile")
	}
}
