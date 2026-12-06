package transport

import (
	"connectrpc.com/vanguard/vanguardgrpc"
	"context"
	"encoding/json"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/gitpublish"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/githubconnection"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources/github"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources/github/githubtest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/work"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIssueMissionDeliversReviewedPullRequest(t *testing.T) {
	issueMissionScenario(t, "")
}

func TestMissionCancelUnderstand(t *testing.T) { issueMissionScenario(t, "understand") }
func TestMissionCancelCritique(t *testing.T)   { issueMissionScenario(t, "plan") }
func TestMissionCancelContract(t *testing.T)   { issueMissionScenario(t, "contract") }
func TestMissionCancelBuild(t *testing.T)      { issueMissionScenario(t, "build") }
func TestMissionCancelVerify(t *testing.T)     { issueMissionScenario(t, "verify") }
func TestMissionCancelReview(t *testing.T)     { issueMissionScenario(t, "review") }
func TestMissionCancelDeliver(t *testing.T)    { issueMissionScenario(t, "deliver") }
func TestMissionCancelAccept(t *testing.T)     { issueMissionScenario(t, "accept") }

func issueMissionScenario(t *testing.T, cancelAt string) {
	f := newServedRunner(t)
	fake, pushes := missionGitHubFixture(t, f)
	var err error
	ws := f.createWorkspace(t, "Issue").Collection
	claude, codex := &agenttest.Adapter{}, &agenttest.Adapter{}
	f.bench.Adapters["claude"], f.bench.Adapters["codex"] = claude, codex
	owner := bearer(timeout(t), ownerToken)
	ui := os.Getenv("LAZYBOX_TEST_MISSION_ENDPOINT")
	var m *pb.Mission
	if ui != "" {
		server := grpc.NewServer(LocalAuthority(ownerToken, f.bench)...)
		pb.RegisterRunnerServiceServer(server, f.service)
		handler, err := vanguardgrpc.NewTranscoder(server)
		if err != nil {
			t.Fatal(err)
		}
		httpServer := httptest.NewServer(handler)
		defer httpServer.Close()
		defer server.Stop()
		data, _ := json.Marshal(map[string]string{"url": httpServer.URL, "token": ownerToken, "workspace": ws.Id})
		if err = os.WriteFile(ui+".tmp", data, 0600); err != nil {
			t.Fatal(err)
		}
		if err = os.Rename(ui+".tmp", ui); err != nil {
			t.Fatal(err)
		}
		for len(f.bench.Work.Missions()) == 0 {
			select {
			case <-owner.Done():
				t.Fatal("browser did not start mission")
			case <-f.bench.Work.Changes():
			}
		}
		m = &pb.Mission{Id: f.bench.Work.Missions()[0].State.ID}
	} else {
		m, err = f.client.CreateMission(owner, &pb.CreateMissionRequest{StartFrom: "fixture-team/api#812", CollectionId: ws.Id, RequestKey: "start"})
		if err != nil {
			t.Fatal(err)
		}
	}
	f.bench.StartMissionDriver()
	cancelPhase := func(phase string) bool {
		if phase != cancelAt {
			return false
		}
		state, err := f.bench.CancelMission(timeout(t), m.Id, "cancel", "Owner ended mission")
		if err != nil || !state.Stopped || len(state.PendingActions) > 0 {
			t.Fatalf("cancel %s: state=%v err=%v", phase, state, err)
		}
		for _, task := range state.Tasks {
			for _, at := range task.Attempts {
				if f.bench.Active(at.Execution) {
					t.Fatalf("active attempt after cancel: %s", at.ID)
				}
				for _, match := range f.bench.Reviews.RunsOf(at.Conversation) {
					if match.Run.Mission == m.Id && f.bench.Active(match.Run.ReviewerSession) {
						t.Fatal("reviewer still running")
					}
				}
				if at.Workspace != "" {
					if _, err := f.bench.Collections.Get(at.Workspace); err != nil {
						t.Fatalf("workspace lost: %v", err)
					}
				}
			}
		}
		return true
	}
	wait := func(match func(*work.State) bool) *work.State {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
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
	applied(t, claude, "fixture-team/api#812")
	if cancelPhase("understand") {
		return
	}
	doc, err := f.bench.Artifacts.Put(ws.Id, artifacts.Put{Title: "Parser contract", Kind: "spec", Format: "json", Content: `{"schema":"spec.v2","problem":"Parser","requirements":["Parse"],"acceptanceCriteria":[{"id":"parse","expected":"Input parses","required":true}]}`})
	if err != nil {
		t.Fatal(err)
	}
	who := bearer(timeout(t), agentToken(t, claude.Session.Open.Env))
	plan, err := f.client.ProposePlan(who, &pb.ProposePlanRequest{SessionId: planner.Execution, OperationId: "proposal", Contract: &pb.PlanContract{ArtifactId: doc.ID, Version: 1}, Tasks: []*pb.PlanTask{{Key: "parser", Title: "Implement parser", Workspace: "pinned"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.bench.Work.DecidePlan(m.Id, plan.Id, work.Human, "early", true, 0, 0, ""); err == nil {
		t.Fatal("approved unreviewed plan")
	}
	wait(func(s *work.State) bool { return s.Phase == "plan" && len(s.PendingActions) == 0 })
	applied(t, codex, "Proposed task graph")
	if cancelPhase("plan") {
		return
	}
	codex.Session.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	state = wait(func(s *work.State) bool { return s.MissionGate == "contract" })
	if cancelPhase("contract") {
		return
	}
	if state.Tasks[0].Verdict.Plan != plan.Id || state.Tasks[0].Verdict.Version != 1 {
		t.Fatal(state.Tasks[0].Verdict)
	}
	if ui == "" {
		_, err = f.bench.Work.Decide(m.Id, "", work.Human, "approve", true, "")
	} else {
		wait(func(s *work.State) bool { return s.Phase == "build" })
	}
	if err != nil {
		t.Fatal(err)
	}
	state = wait(func(s *work.State) bool {
		return s.Phase == "build" && len(s.Tasks) == 2 && s.Tasks[1].Current() != nil && len(s.PendingActions) == 0
	})
	if row := work.Derive(state, work.Observations{})[0]; row.Status != work.StatusDone || row.Trust != work.TrustAccepted {
		t.Fatalf("approved planner row: %+v", row)
	}
	worker := state.Tasks[1].Current()
	if cancelPhase("build") {
		return
	}
	if worker.Workspace == ws.Id || worker.Role != "worker" || worker.Dispatch.Cause == "" {
		t.Fatal(worker)
	}
	applied(t, claude, "Approved contract")
	report := func(at *work.Attempt) {
		_, err := f.client.ReportAgentTask(bearer(timeout(t), agentToken(t, claude.Session.Open.Env)), &pb.ReportAgentTaskRequest{SessionId: at.Execution, Summary: "Implemented parser"})
		if err != nil {
			t.Fatal(err)
		}
	}
	commit := func(at *work.Attempt, text string) {
		ws, err := f.bench.Collections.Get(at.Workspace)
		if err != nil {
			t.Fatal(err)
		}
		path := ws.Members[0].Path
		if err = os.WriteFile(filepath.Join(path, "parser.txt"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		runGit(t, path, "add", "parser.txt")
		runGit(t, path, "commit", "-m", text)
	}
	verify := func(at *work.Attempt, exit int32) {
		check(t, bearer(timeout(t), agentToken(t, claude.Session.Open.Env)), f.client, at.Execution, "parse", false, exit)
	}
	finishReview := func(task string) {
		wait(func(s *work.State) bool {
			return s.Task(task).CheckingConversation() != "" && len(s.PendingActions) == 0
		})
		reviewer := codex.Session
		<-reviewer.Applied
		if cancelPhase("review") {
			return
		}
		reviewer.Events <- agent.Event{Type: "message_delta", Text: "Review coverage: inspected parser and criterion. No findings."}
		reviewer.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	}
	commit(worker, "first implementation")
	report(worker)
	wait(func(s *work.State) bool { return s.Phase == "verify" })
	if cancelPhase("verify") {
		return
	}
	verify(worker, 1)
	state = wait(func(s *work.State) bool { return len(s.Tasks) == 3 && len(s.PendingActions) == 0 })
	repair := state.Tasks[2].Current()
	if repair == nil || repair.Workspace != worker.Workspace {
		t.Fatal("verification repair lost its branch")
	}
	commit(repair, "verification repair")
	report(repair)
	verify(repair, 0)
	finishReview(repair.Task)
	if cancelAt == "review" {
		return
	}
	state = wait(func(s *work.State) bool { return len(s.Tasks) == 4 && len(s.PendingActions) == 0 })
	ci := state.Tasks[3]
	if cancelPhase("deliver") {
		return
	}
	if ci.Current() == nil || ci.Current().Workspace != worker.Workspace || !strings.Contains(ci.Brief, "build") {
		t.Fatal(ci)
	}
	commit(ci.Current(), "CI repair")
	report(ci.Current())
	verify(ci.Current(), 0)
	finishReview(ci.ID)
	state = wait(func(s *work.State) bool { g, ok := s.Task(ci.ID).OpenGate(); return ok && g.Gate == "accepted" })
	if cancelPhase("accept") {
		return
	}
	pr := fake.Pull("fixture-team/api", int(state.Publication.Number))
	if *pushes != 2 || pr == nil || pr.Merged || pr.HeadSHA != state.Publication.Head || !strings.Contains(pr.Body, "Fixes #812") || state.RetriesLeft(ci.ID) != 0 {
		t.Fatalf("pushes=%d pr=%+v publication=%+v", *pushes, pr, state.Publication)
	}
	if ui != "" {
		wait(func(s *work.State) bool { return s.Accepted })
		wait(func(s *work.State) bool { _, err := os.Stat(ui + ".done"); return err == nil })
	} else {
		_, err = f.bench.Work.Decide(m.Id, ci.ID, work.Human, "accept", true, "")
	}
	if err != nil {
		t.Fatal(err)
	}
	state, err = f.bench.Work.Mission(m.Id)
	if err != nil || !state.Accepted {
		t.Fatal("missing owner acceptance", err)
	}
	var phases []string
	rounds := map[string]int{}
	for _, e := range state.Events {
		switch e.Type {
		case work.PhaseEntered:
			var phase work.Action
			if err := json.Unmarshal(e.Payload, &phase); err != nil {
				t.Fatal(err)
			}
			phases = append(phases, phase.To)
		case work.VerdictRecorded:
			var v work.Assessment
			if err := json.Unmarshal(e.Payload, &v); err != nil {
				t.Fatal(err)
			}
			rounds[v.Role]++
		}
	}
	if strings.Join(phases, ",") != "plan,build,verify,review,deliver,accept" || rounds["critic"] != 1 || rounds["reviewer"] != 2 {
		t.Fatalf("phase progression %v; review rounds %v", phases, rounds)
	}

}

// missionGitHubFixture publishes real commits to a local bare remote and serves GitHub observations for its heads.
func missionGitHubFixture(t *testing.T, f *terminalFixture) (*githubtest.Server, *int) {
	t.Helper()
	source := f.bench.Collections.Repositories()[0].Path
	remote := filepath.Join(t.TempDir(), "remote.git")
	runGit(t, source, "init", "--bare", "-b", "main", remote)
	runGit(t, source, "config", "user.name", "Fixture")
	runGit(t, source, "config", "user.email", "test@example.invalid")
	runGit(t, source, "config", "url."+remote+".insteadOf", "https://github.com/fixture-team/api.git")
	runGit(t, source, "remote", "add", "origin", "https://github.com/fixture-team/api.git")
	runGit(t, source, "push", "origin", "main")
	fake := githubtest.New(t, "ghp_personal_fixture")
	fake.Repos["fixture-team/api"] = "main"
	fake.AddIssue("fixture-team/api", githubtest.Issue{Number: 812, Title: "Parser fixes", Body: "Handle refunds"})
	f.bench.GitHub.Close()
	auth, err := githubconnection.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f.bench.GitHub, err = githubconnection.New(auth, &fixtureGitHub{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.service.ConnectGitHubPersonalToken(timeout(t), &pb.ConnectGitHubPersonalTokenRequest{Token: fake.Token}); err != nil {
		t.Fatal(err)
	}
	f.bench.GitHubPulls = github.NewAt(fake.URL)
	f.bench.GitHubIssues = github.NewAt(fake.URL)
	pushes := 0
	f.bench.PushReviewedBranch = func(ctx context.Context, path, token, branch, head, destination string) (gitpublish.Pushed, error) {
		pushed, err := (gitpublish.Git{}).PushReviewed(ctx, path, token, branch, head, destination)
		if err != nil {
			return pushed, err
		}
		pushes++
		fake.SetHead("fixture-team/api", destination, head)
		result := "failure"
		if pushes > 1 {
			result = "success"
		}
		fake.Update(func(s *githubtest.Server) {
			s.Checks[head] = []githubtest.Check{{Name: "build", Status: "completed", Conclusion: result, URL: "https://example.invalid/jobs/build"}}
		})
		return pushed, nil
	}
	return fake, &pushes
}
