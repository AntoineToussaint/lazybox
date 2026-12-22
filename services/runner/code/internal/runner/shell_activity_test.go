package runner

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestShellActivity(t *testing.T) {
	for _, tc := range []struct{ script, station, label string }{
		{"git -C repo diff -- private", "git", "git diff"},
		{"/bin/zsh -lc \"pwd; git status --porcelain\"", "git", "Script with git status"},
		{"git push origin HEAD && echo done", "git", "Script with git push"},
		{"lazybox run -- go test ./...", "run", "go test"},
		{"lazybox run --background -- npm run dev", "local", "npm dev"},
		{"lazybox run --raw -- bin/devbox status --json", "devbox", "devbox status"},
		{"npm run dev", "local", "npm dev"},
		{"gh pr create -b secret", "delivery", "gh pr"},
		{"bin/devbox deploy --name secret", "devbox", "devbox deploy"},
		{"echo git push", "run", "Shell command"},
		{"echo $(git push)", "run", "Shell command"},
		{"git private-verb", "git", "Git command"},
		{"cat 'unterminated", "run", "Shell command"},
	} {
		station, label, _ := describeShell(tc.script)
		if station != tc.station || label != tc.label {
			t.Errorf("%s -> %s/%s", tc.script, station, label)
		}
	}
	e := new(Execution)
	observe := func(id, line string) {
		var call toolCall
		if err := json.Unmarshal([]byte(line), &call); err != nil {
			t.Fatal(err)
		}
		e.shellActivity.observe(id, call)
	}
	observe("child", `{"type":"tool_call","id":"1","name":"Read","input":{"command":"git push"}}`)
	observe("child", `{"type":"tool_call","id":"1","name":"Bash","status":"running","input":{"command":"git commit -m secret"}}`)
	observe("", `{"type":"tool_call","id":"1","name":"Shell command","status":"running","input":"git status"}`)
	observe("child", `{"type":"tool_call","id":"1","status":"failed","output":"secret"}`)
	observe("child", `{"type":"tool_call","id":"1","status":"completed"}`)
	rows := e.ShellActivity()
	if len(rows) != 2 || rows[0].State != "failed" || rows[0].AgentID != "child" || rows[0].Label != "git commit" || rows[1].AgentID != "root" || rows[1].State != "requested" || rows[1].Sequence <= rows[0].Sequence {
		t.Fatal(rows)
	}
	for i := 0; i < 100; i++ {
		observe("", fmt.Sprintf(`{"type":"tool_call","id":"%d","name":"Bash","input":{"command":"make test"}}`, i+2))
	}
	if got := e.ShellActivity(); len(got) != 64 || got[0].Sequence <= rows[1].Sequence {
		t.Fatal(len(got))
	}
}

func TestShellInspection(t *testing.T) {
	const target = `"target":{"name":"demo","cluster":"test","location":"zone","source":"explicit","url":"https://example.org/"}`
	const box = `"box":{"name":"demo","cluster":"test","location":"zone"}`
	const status = `{"schema_version":1,` + target + `,` + box + `,"app_sign_in":"not_tested","kubernetes_scope":"platform_namespace","platform_workloads":[{"kind":"Deployment","namespace":"test","name":"secret","ready":2,"desired":2},{"kind":"Deployment","namespace":"test","name":"app","ready":0,"desired":1}],"solution_workloads":[]}`
	const health = `{"schema_version":1,` + target + `,"app_sign_in":"not_tested","https_health":true}`
	for _, tc := range []struct{ script, out, state, want string }{
		{"bin/devbox status --json", status, "completed", "Platform namespace · 1 of 2 workloads ready"},
		{"bin/devbox check --json", health, "completed", "HTTPS passed · sign-in untested"},
		{"bin/devbox status --json", strings.Replace(status, "platform_namespace", "unavailable", 1), "completed", "Workload access unavailable"},
		{"bin/devbox status --json", strings.Replace(status, `"ready":2`, `"missing":2`, 1), "completed", ""},
		{"bin/devbox status --json", strings.Replace(status, ":1", ":2", 1), "completed", ""},
		{"bin/devbox status --json", strings.Replace(status, `"desired":2`, `"desired":1`, 1), "completed", "Platform namespace · 0 of 2 workloads ready"},
		{"bin/devbox status --json", strings.Replace(status, `"desired":2`, `"desired":0`, 1), "completed", "Platform namespace · 0 of 2 workloads ready"},
		{"bin/devbox status --json", strings.Replace(status, `"desired":1`, `"desired":0`, 1), "completed", "Platform namespace · 1 of 1 workloads ready"},
		{"bin/devbox status --json", strings.Replace(status, `"cluster":"test"`, `"cluster":"elsewhere"`, 1), "completed", ""},
		{"bin/devbox check --json", strings.Replace(health, target, `"target":null`, 1), "completed", ""},
		{"bin/devbox status --json", status + " ...", "completed", ""},
		{"bin/devbox status --json", status, "failed", ""},
		{"bin/devbox status", status, "completed", ""},
		{"echo test; bin/devbox status --json", status, "completed", ""},
		{"bin/devbox status --json | cat", status, "completed", ""},
		{"bin/devbox check --json", status, "completed", ""},
	} {
		e := new(Execution)
		in, _ := json.Marshal(tc.script)
		out, _ := json.Marshal(tc.out)
		e.shellActivity.observe("", toolCall{Type: "tool_call", Name: "Shell command", ID: "cmd", Input: in, Status: "running"})
		e.shellActivity.observe("", toolCall{Type: "tool_call", ID: "cmd", Output: out, Status: tc.state})
		if got := e.ShellActivity()[0].Observation; got != tc.want {
			t.Errorf("%s: %q want %q", tc.script, got, tc.want)
		}
	}
}
