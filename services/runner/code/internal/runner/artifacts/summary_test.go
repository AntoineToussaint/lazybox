package artifacts

import (
	"encoding/json"
	"testing"
)

func TestExecutiveSummary(t *testing.T) {
	for _, kind := range []string{"plan", "spec", "notes", "report"} {
		raw, err := Template(kind)
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err = json.Unmarshal([]byte(raw), &doc); err != nil {
			t.Fatal(err)
		}
		check := func(valid bool) {
			t.Helper()
			content, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			if err = validateStructured(kind, string(content)); (err == nil) != valid {
				t.Fatalf("%s valid=%v: %v", kind, valid, err)
			}
		}
		delete(doc, "executiveSummary")
		check(true)
		doc["executiveSummary"] = "All checks passed. The release is waiting for approval."
		check(true)
		for _, bad := range []any{"   ", nil, 42, []string{"Result"}} {
			doc["executiveSummary"] = bad
			check(false)
		}
	}
}
