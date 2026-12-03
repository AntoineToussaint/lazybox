package main

import (
	"context"
	"strings"
	"testing"

	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

// The plan loop from the CLI: the orchestrator proposes in YAML, the person
// approves from their terminal with a cap, the orchestrator lists the tasks
// and starts the first; the person's verbs are refused to the agent.
func TestMissionPlanApproveAndSpawnByTask(t *testing.T) {
	r := newTestRunner(t)
	ctx := context.Background()
	orch, orchNative := r.open("Orchestrator")
	env := agentEnv(t, orchNative, orch.Id)
	mission, err := r.service.CreateMission(ctx, &pb.CreateMissionRequest{Title: "Ship search"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.service.UpdateMission(ctx, &pb.UpdateMissionRequest{MissionId: mission.Id, Change: &pb.UpdateMissionRequest_Grant{Grant: &pb.OrchestratorGrantChange{SessionId: orch.Id, Ceiling: &pb.OrchestratorCeiling{PlanRequired: true}}}}); err != nil {
		t.Fatal(err)
	}
	if out := r.cli(env, "", "agents", "spawn", "--title", "ad hoc"); out.code == 0 || !strings.Contains(out.err.Error(), "lazybox mission plan") {
		t.Fatalf("spawn before a plan: %+v", out)
	}
	for _, args := range [][]string{{"mission", "integrate", mission.Id, "--plan", "test", "--key", "test", "--check", "false"}, {"mission", "promote", mission.Id, "--candidate", "test"}} {
		if got := r.cli(env, "", args...); got.code != exitDenied {
			t.Fatalf("agent integration mutation: %+v", got)
		}
	}
	plan := "summary: index first, docs alongside\ntasks:\n  - key: index\n    title: Index the corpus\n    paths: [search/]\n    estimate_usd: 4\n  - key: docs\n    title: Document search\n    paths: [search/README.md]\n    estimate_usd: 1\n"
	out := r.cli(env, plan, "mission", "plan", "-")
	if out.code != 0 || !strings.Contains(out.stdout, "2 tasks, est. $5.00") || !strings.Contains(out.stdout, "search/README.md is in index and docs") {
		t.Fatalf("plan: %+v", out)
	}
	if out = r.cli(env, "", "mission", "approve", mission.Id, "--cap", "100"); out.code != exitDenied {
		t.Fatalf("an agent approving: %+v", out)
	}
	if out = r.cli(r.owner(), "", "mission", "approve", mission.Id, "--cap", "8", "--wip", "2"); out.code != 0 || !strings.Contains(out.stdout, "Approved: 2 tasks on “Ship search”, $8.00 cap") {
		t.Fatalf("approve: %+v", out)
	}
	out = r.cli(env, "", "agents", "ls")
	if out.code != 0 || !strings.Contains(out.stdout, "Budget: $0.00 spent, $0.00 reserved of $8.00") || !strings.Contains(out.stdout, "ready to start: lazybox agents spawn --task") {
		t.Fatalf("ls after approval: %+v", out)
	}
	m, _ := r.service.GetMission(ctx, &pb.GetMissionRequest{MissionId: mission.Id})
	index := m.Plans[0].Tasks[0].TaskId
	if out = r.cli(env, "", "agents", "spawn", "--task", index); out.code != 0 || !strings.Contains(out.stdout, "Started Index the corpus") {
		t.Fatalf("spawn by task: %+v", out)
	}
	if out = r.cli(r.owner(), "", "mission", "budget", mission.Id, "--cap", "20"); out.code != 0 || !strings.Contains(out.stdout, "may spend $20.00") {
		t.Fatalf("budget: %+v", out)
	}
}

func TestMissionStartFlags(t *testing.T) {
	r := newTestRunner(t)
	env := r.owner()
	env["LAZYBOX_V2_COLLECTION_ID"] = r.collection.Id
	args := []string{"mission", "start", "--from", "acme/api#812", "--workspace", "same", "--role", "worker=codex:preferred", "--autonomy", "3", "--key", "issue-812"}
	out := r.cli(env, "", args...)
	if out.code != 0 {
		t.Fatal(out.err)
	}
	id := strings.TrimSpace(out.stdout)
	s, err := r.bench.Work.Mission(id)
	if err != nil {
		t.Fatal(err)
	}
	role, _ := s.Process.Snapshot.Roles.Get("worker")
	if s.Process.Preset != "issue-to-pr" || s.Phase != "understand" || s.Process.Autonomy != 3 || role.Model != "preferred" || role.Provider[0] != "codex" || s.Origin.Key != "acme/api#812" || s.Workspace != r.collection.Id {
		t.Fatalf("mission %+v role %+v", s.Process, role)
	}
	if retry := r.cli(env, "", args...); retry.code != 0 || strings.TrimSpace(retry.stdout) != id {
		t.Fatal(retry)
	}
	intent := s.PendingActions[0]
	if got := r.cli(env, "", "mission", "why", intent.ID); got.code != 0 || !strings.Contains(got.stdout, "rules[0]") || !strings.Contains(got.stdout, "start: planner") || !strings.Contains(got.stdout, s.Events[0].ID) {
		t.Fatal(got)
	}
	if got := r.cli(env, "", "mission", "cancel", id, "--reason", "finished testing"); got.code != 0 {
		t.Fatal(got)
	}
	s, err = r.bench.Work.Mission(id)
	if err != nil || !s.Stopped || s.Reason != "finished testing" {
		t.Fatal(s, err)
	}
	for _, flags := range [][]string{{"--workspace", "other"}, {"--autonomy", "5"}, {"--role", "worker="}, {"--role", "worker=codex", "--role", "worker=claude"}} {
		if out := r.cli(env, "", append([]string{"mission", "start", "--from", "acme/api#812"}, flags...)...); out.code != exitUsage {
			t.Fatal(flags, out)
		}
	}
}
