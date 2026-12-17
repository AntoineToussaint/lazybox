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
