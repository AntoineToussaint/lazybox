package artifacts

import (
	"strings"
	"testing"
)

func TestRequirementsSchema(t *testing.T) {
	body, err := Template("requirements")
	if err != nil {
		t.Fatal(err)
	}
	if err := validateStructured("spec", body); err != nil {
		t.Fatal(err)
	}
	if got := structuredSchema("spec", body); got != "requirements.v1" {
		t.Fatal("schema", got)
	}
	unverified := strings.Replace(body, `"verifiedBy": ["observable-outcome"]`, `"verifiedBy": []`, 1)
	if err := validateStructured("spec", unverified); err != nil {
		t.Fatal("a requirement nothing verifies yet is valid:", err)
	}
	nested := strings.Replace(body, `"groups": [`, `"groups": [{"id":"A-1","parent":"A","title":"Nested area"},`, 1)
	if err := validateStructured("spec", nested); err != nil {
		t.Fatal("a group nested in another is valid:", err)
	}
	for name, invalid := range map[string]string{
		"free-text requirement": strings.Replace(body, `"requirements": [`, `"requirements": ["Describe required behavior",`, 1),
		"unknown level":         strings.Replace(body, `"level": "must"`, `"level": "critical"`, 1),
		"unknown group":         strings.Replace(body, `"group": "A"`, `"group": "Z"`, 1),
		"unknown criterion":     strings.Replace(body, `"verifiedBy": ["observable-outcome"]`, `"verifiedBy": ["missing"]`, 1),
		"blank statement":       strings.Replace(body, `"statement": "Describe one required behavior"`, `"statement": " "`, 1),
		"missing verifiedBy":    strings.Replace(body, `"verifiedBy": ["observable-outcome"]`, `"verifiedBy": null`, 1),
		"duplicate requirement": strings.Replace(body, `"requirements": [`, `"requirements": [{"id":"A1","group":"A","level":"may","statement":"Twice","verifiedBy":[]},`, 1),
		"unknown parent":        strings.Replace(body, `"parent": "A1"`, `"parent": "A9"`, 1),
		"own ancestor":          strings.Replace(body, `"parent": "A1"`, `"parent": "A1-1"`, 1),
		"parent in another group": strings.Replace(strings.Replace(body, `"groups": [`, `"groups": [{"id":"B","title":"Other"},`, 1), `"group": "A",
      "parent"`, `"group": "B",
      "parent"`, 1),
		"group cycle":          strings.Replace(body, `"groups": [`, `"groups": [{"id":"B","parent":"C","title":"B"},{"id":"C","parent":"B","title":"C"},`, 1),
		"unknown group parent": strings.Replace(body, `"groups": [`, `"groups": [{"id":"B","parent":"Z","title":"B"},`, 1),
		"unknown field":        strings.Replace(body, `"level": "must"`, `"level": "must", "priority": 1`, 1),
		"wrong kind":           "",
	} {
		kind := "spec"
		if name == "wrong kind" {
			kind, invalid = "plan", body
		}
		if err := validateStructured(kind, invalid); err == nil {
			t.Fatal("accepted invalid requirements:", name)
		}
	}
}
