package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMissionAgentCommands(t *testing.T) {
	r := newTestRunner(t)
	for _, verb := range []string{"status", "board", "findings", "post", "tree", "file", "plan put", "task", "report", "check", "signoff", "respond"} {
		t.Run(verb, func(t *testing.T) {
			args := strings.Fields("mission " + verb + " --json")
			got := r.cli(r.owner(), "", args...)
			if got.code != exitUsage || !strings.Contains(got.err.Error(), "--mission ID") {
				t.Fatalf("missing mission should explain how to proceed: %+v", got)
			}
		})
	}
}

func TestMissionPilotListJSON(t *testing.T) {
	r := newTestRunner(t)
	got := r.cli(r.owner(), "", "mission", "pilot", "ls", "--json")
	if got.code != exitOK || !json.Valid([]byte(got.stdout)) {
		t.Fatalf("pilot list: %+v", got)
	}
}

func TestMissionReportPlanningLoop(t *testing.T) {
	r := newTestRunner(t)
	env := r.owner()
	run := func(input string, args ...string) string {
		t.Helper()
		got := r.cli(env, input, append([]string{"mission"}, args...)...)
		if got.code != exitOK || !json.Valid([]byte(got.stdout)) {
			t.Fatalf("%v: %+v", args, got)
		}
		return got.stdout
	}
	created := run(`{"requestKey":"trial","title":"Operator trial","goal":"Identify friction","profileId":"claude-default","permission":"ask","deliverable":"report","spendCapMicrousd":"10000000"}`, "pilot", "create", "-", "--json")
	var mission struct{ ID string }
	if err := json.Unmarshal([]byte(created), &mission); err != nil || mission.ID == "" {
		t.Fatal(created)
	}
	run("", "board", "--mission", mission.ID)
	// Switch from the owner to exactly what the coordinator inherited.
	until(t, "coordinator did not start", func() bool { return len(r.provider.opened) > 0 })
	env = map[string]string{}
	for _, pair := range (<-r.provider.opened).Open.Env {
		key, value, _ := strings.Cut(pair, "=")
		env[key] = value
	}
	if env["LAZYBOX_V2_MISSION"] != mission.ID || env["LAZYBOX_V2_ENDPOINT"] == "" {
		t.Fatal("missing coordinator context")
	}
	if got := r.cli(env, "", "mission", "help"); got.code != exitOK || !strings.Contains(got.stdout, "mission plan put") {
		t.Fatal("coordinator cannot discover plan submission")
	}
	if !strings.Contains(run("", "status"), "Identify friction") {
		t.Fatal("lost the mission goal")
	}
	run("", "post", "--to", "all", "Trial started")
	if !strings.Contains(run("", "board", "--json"), "Trial started") {
		t.Fatal("missing handoff")
	}
}
