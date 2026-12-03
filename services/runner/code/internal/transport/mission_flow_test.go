package transport

import (
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/work"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"testing"
	"time"
)

func TestIssueMissionThroughContractAndBuild(t *testing.T) {
	f := newServedRunner(t)
	ws := f.createWorkspace(t, "Issue").Collection
	claude, codex := &agenttest.Adapter{}, &agenttest.Adapter{}
	f.bench.Adapters["claude"], f.bench.Adapters["codex"] = claude, codex
	owner := bearer(timeout(t), ownerToken)
	m, err := f.client.CreateMission(owner, &pb.CreateMissionRequest{StartFrom: "acme/api#812", CollectionId: ws.Id, RequestKey: "start"})
	if err != nil {
		t.Fatal(err)
	}
	f.bench.StartMissionDriver()
	wait := func(match func(*work.State) bool) *work.State {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for {
			s, err := f.bench.Work.Mission(m.Id)
			if err != nil {
				t.Fatal(err)
			}
			if len(s.Escalations) > 0 {
				t.Fatal(s.Escalations)
			}
			if match(s) {
				return s
			}
			if time.Now().After(deadline) {
				t.Fatalf("phase=%s gate=%s events=%+v", s.Phase, s.MissionGate, s.Events[len(s.Events)-1])
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	state := wait(func(s *work.State) bool { return len(s.Tasks) == 1 && len(s.PendingActions) == 0 })
	planner := state.Tasks[0].Current()
	applied(t, claude, "acme/api#812")
	doc, err := f.bench.Artifacts.Put(ws.Id, artifacts.Put{Title: "Parser contract", Kind: "spec", Format: "json", Content: `{"schema":"spec.v2","problem":"Parser","requirements":["Parse"],"acceptanceCriteria":[{"id":"parse","expected":"Input parses","required":true}]}`})
	if err != nil {
		t.Fatal(err)
	}
	who := bearer(timeout(t), agentToken(t, claude.Session.Open.Env))
	plan, err := f.client.ProposePlan(who, &pb.ProposePlanRequest{SessionId: planner.Execution, OperationId: "proposal", Contract: &pb.PlanContract{ArtifactId: doc.ID, Version: 1}, Tasks: []*pb.PlanTask{{Key: "parser", Title: "Implement parser", Workspace: "pinned"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.bench.Work.DecidePlan(m.Id, plan.Id, work.Human, "early", true, 0, 0, ""); err == nil {
		t.Fatal("approved unreviewed plan")
	}
	wait(func(s *work.State) bool { return s.Phase == "plan" && len(s.PendingActions) == 0 })
	applied(t, codex, "Proposed task graph")
	codex.Session.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	state = wait(func(s *work.State) bool { return s.MissionGate == "contract" })
	if state.Tasks[0].Verdict.Plan != plan.Id || state.Tasks[0].Verdict.Version != 1 {
		t.Fatal(state.Tasks[0].Verdict)
	}
	if _, err = f.bench.Work.Decide(m.Id, "", work.Human, "approve", true, ""); err != nil {
		t.Fatal(err)
	}
	state = wait(func(s *work.State) bool {
		return s.Phase == "build" && len(s.Tasks) == 2 && s.Tasks[1].Current() != nil && len(s.PendingActions) == 0
	})
	worker := state.Tasks[1].Current()
	if worker.Workspace == ws.Id || worker.Role != "worker" || worker.Dispatch.Cause == "" {
		t.Fatal(worker)
	}
	applied(t, claude, "Approved contract")
}
