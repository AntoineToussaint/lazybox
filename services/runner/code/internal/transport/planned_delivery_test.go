package transport

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"connectrpc.com/vanguard/vanguardgrpc"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/gitpublish"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/missionv2"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources/github/githubtest"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestPlannedMissionAcceptsOnlyCheckedCandidate(t *testing.T) { plannedDeliveryScenario(t, "local") }
func TestPlannedPullRequestRequiresCurrentPassingHead(t *testing.T) {
	plannedDeliveryScenario(t, "pull-requests")
}
func TestPlannedMergeNeedsExactMergedRevision(t *testing.T) {
	plannedDeliveryScenario(t, "merged")
}
func TestPlannedFailedCandidateRequiresRepairAndNewEvidence(t *testing.T) {
	plannedDeliveryScenario(t, "repair")
}
func TestPlannedResearchPinsExactReportVersion(t *testing.T) { plannedDeliveryScenario(t, "report") }

// A delivery reviewer that misses its round must not strand the candidate:
// the person opens another delivery review on the same candidate.
func TestPlannedMissedDeliveryReviewCanBeReopened(t *testing.T) {
	plannedDeliveryScenario(t, "delivery-review")
}
func TestPlannedVerifierChangeNeedsOwnerAndFreshRun(t *testing.T) {
	plannedDeliveryScenario(t, "verifier")
}
func TestPlannedDuplicateCheck(t *testing.T)  { plannedDeliveryScenario(t, "duplicate") }
func TestPlannedRepositoryAudit(t *testing.T) { plannedDeliveryScenario(t, "audit") }
func plannedDeliveryScenario(t *testing.T, kind string) {
	publish := kind == "pull-requests" || kind == "merged"
	t.Setenv("LAZYBOX_V2_CHANNEL", "dev")
	f := newServedRunner(t)
	ctx := bearer(timeout(t), ownerToken)
	if publish {
		// Publication also holds the mission while a push hangs, then resumes it.
		long, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		t.Cleanup(cancel)
		ctx = bearer(long, ownerToken)
	}
	var fake *githubtest.Server
	if publish {
		fake, _ = missionGitHubFixture(t, f)
	}
	ws := f.createWorkspace(t, "Planned source").Collection
	req := &pb.CreatePlannedMissionRequest{RequestKey: "pilot", Title: "Ship search", Goal: "Deliver a working search file", ProfileId: "claude-default", Permission: "ask", SourceCollectionId: ws.Id, SpendCapMicrousd: 10000000}
	if kind == "local" {
		// The title fits, but the delivery workspace adds a prefix.
		req.Title = "Ship search" + strings.Repeat("🔍", 29)
	}
	sources := map[string]string{}
	heads := map[string]string{}
	var workerCtx context.Context
	if kind == "audit" {
		f.bench.ConsultantTool = f.service.PlannedReviewTool
		req.ConsultantProfileId = "claude-default"
		req.Deliverable = "report"
		req.SourceCollectionId = ""
		for _, name := range []string{"catalog", "frontend", "warehouse"} {
			dir := t.TempDir()
			sources[name] = dir
			runGit(t, dir, "init", "-b", "main")
			if err := os.WriteFile(filepath.Join(dir, "design.md"), []byte(name), 0600); err != nil {
				t.Fatal(err)
			}
			runGit(t, dir, "add", "design.md")
			runGit(t, dir, "-c", "user.name=Fixture", "-c", "user.email=test@example.invalid", "commit", "-m", "design")
			repo, err := f.bench.Collections.RegisterRepository(ctx, collections.Repository{ID: name, Path: dir})
			if err != nil {
				t.Fatal(err)
			}
			req.Members = append(req.Members, &pb.PlannedStart{Key: name, RepositoryId: repo.ID})
		}
	}
	if kind == "report" {
		req.Deliverable = "report"
		req.SourceCollectionId = ""
	}
	reviewed := kind == "delivery-review"
	if reviewed {
		req.DeliveryReview, req.ConsultantProfileId = true, "claude-default"
	}
	if publish {
		req.Deliverable = "pull-requests"
		if kind == "merged" {
			req.RequireMerged = []*pb.PlannedDeliveryGate{{Member: "api"}}
		}
		req.Origin = &pb.Item{Ref: &pb.ItemRef{Provider: "github", Key: "fixture-team/api#812"}, Kind: "issue", Title: "Fix search", ClosingReference: "Fixes #812"}
	}
	m, err := f.client.CreatePlannedMission(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	ceiling := "ask"
	if kind == "audit" {
		ceiling = "read-only"
		if len(m.AuditSources) != 3 || len(m.Baseline) != 0 {
			t.Fatal(m)
		}
		// Move the repository after selection. Neither a consultant nor a
		// worker may see a newer checkout in place of the assigned commit.
		for _, source := range m.AuditSources {
			dir := sources[source.Key]
			if err := os.WriteFile(filepath.Join(dir, "design.md"), []byte("new private content"), 0600); err != nil {
				t.Fatal(err)
			}
			runGit(t, dir, "-c", "user.name=Fixture", "-c", "user.email=test@example.invalid", "commit", "-am", "Advance after pin")
			heads[source.Key] = runGit(t, dir, "rev-parse", "HEAD")
			if heads[source.Key] == source.Commit {
				t.Fatal("source did not move")
			}
			file, err := f.client.ReadMissionSource(ctx, &pb.ReadMissionSourceRequest{MissionId: m.Id, Member: source.Key, Path: "design.md"})
			if err != nil || file.Content != source.Key || file.Commit != source.Commit {
				t.Fatalf("wrong source %v %v", file, err)
			}
		}
		src := m.AuditSources[0]
		listing, err := f.client.ReadMissionSource(ctx, &pb.ReadMissionSourceRequest{MissionId: m.Id, Member: src.Key, Tree: true})
		if err != nil || listing.Commit != src.Commit || listing.Content == "" {
			t.Fatalf("audit listing: %v %v", listing, err)
		}
		for _, r := range []*pb.ReadMissionSourceRequest{{MissionId: m.Id, Member: "other", Tree: true}, {MissionId: m.Id, Member: src.Key, Path: "../.git/config"}} {
			if _, err := f.client.ReadMissionSource(ctx, r); err == nil {
				t.Fatalf("out-of-scope read %v", r)
			}
		}
		w, err := f.bench.Collections.Get(m.CoordinatorWorkspace)
		if err != nil || len(w.Members) != 0 {
			t.Fatal("coordinator received source worktree", err)
		}
	}
	head, err := f.client.GetSession(ctx, &pb.SessionRequest{SessionId: m.CoordinatorSession})
	if err != nil || head.Session.MissionPermissionCeiling != ceiling {
		t.Fatalf("coordinator permission ceiling: %v %v", head, err)
	}
	retry, err := f.client.CreatePlannedMission(ctx, req)
	if err != nil || retry.CoordinatorSession != m.CoordinatorSession {
		t.Fatalf("creation retry: %v %v", retry, err)
	}
	plan := plannedSearchFixture
	if kind == "duplicate" {
		plan = strings.Replace(plan, `"/bin/test","-f","search.txt"`, `"/bin/sleep","2"`, 1)
	}
	if kind == "merged" {
		plan = strings.Replace(plan, "{", `{"requireMerged":[{"member":"api"}],`, 1)
	}
	if kind == "repair" {
		plan = strings.Replace(plan, `"search.txt"`, `"repair.txt"`, 1)
	}
	if req.Deliverable == "report" {
		plan = strings.NewReplacer(`"kind":"code"`, `"kind":"research"`, `"members":["api"]`, `"members":[]`, `"member":"api"`, `"member":"reports"`, `["checks/**"]`, `["@recipe"]`, `"-f","search.txt"`, `"-s","delivery.txt"`).Replace(plan)
	}
	doc, err := f.bench.Artifacts.Put(m.CoordinatorWorkspace, artifacts.Put{Title: "Search", Kind: "plan", Format: "json", Content: plan})
	if err != nil {
		t.Fatal(err)
	}
	get := func() *pb.PlannedMission {
		t.Helper()
		result, err := f.client.GetPlannedMission(ctx, &pb.GetPlannedMissionRequest{MissionId: m.Id})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	wait := func(pred func(*pb.PlannedMission) bool) {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for {
			m = get()
			if pred(m) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("timed out: %+v", m)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	m = get()
	if kind == "merged" {
		weak, err := f.bench.Artifacts.Put(m.CoordinatorWorkspace, artifacts.Put{Title: "Missing gate", Kind: "plan", Format: "json", Content: plannedSearchFixture})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.client.AttachMissionPlan(ctx, &pb.AttachMissionPlanRequest{MissionId: m.Id, ExpectedGeneration: m.Generation, OperationId: "weak", ArtifactId: weak.ID, Version: 1}); err == nil || !strings.Contains(err.Error(), "preserve") {
			t.Fatalf("plan silently weakened delivery: %v", err)
		}
	}
	m, err = f.client.AttachMissionPlan(ctx, &pb.AttachMissionPlanRequest{MissionId: m.Id, ExpectedGeneration: m.Generation, OperationId: "attach", ArtifactId: doc.ID, Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	if kind == "audit" {
		fake := f.fake.Session
		reviewer := bearer(timeout(t), agentToken(t, fake.Open.Env))
		src := m.AuditSources[0]
		data, err := fake.Open.Tools(ctx, "lazybox_mission_review", []byte(fmt.Sprintf(`{"action":"file","member":%q,"path":"design.md"}`, src.Key)))
		if err != nil || data != src.Key {
			t.Fatalf("consultant read %q %v", data, err)
		}
		finding := &pb.MissionReviewFinding{Id: "source", Severity: "minor", Class: "advisory", Claim: "Check the source", Citations: []string{""}}
		verdict := &pb.MissionReviewSubmission{MissionId: m.Id, Cycle: 1, Round: 1, Digest: m.ProposedPlan.Digest, Verdict: "approve-with-comments", Findings: []*pb.MissionReviewFinding{finding}}
		for i, citation := range []string{src.Key + "@wrong:design.md:1", src.Key + "@" + src.Commit + ":design.md:2", src.Key + "@" + src.Commit + ":design.md:1"} {
			verdict.OperationId = fmt.Sprintf("audit-review-%d", i)
			finding.Citations[0] = citation
			_, err = f.client.MissionReviewSubmit(reviewer, verdict)
			if (err == nil) != (i == 2) {
				t.Fatalf("review citation %s: %v", citation, err)
			}
		}
		m = get()
	}
	var closedWorkspaces []string
	closeRound := func() {
		t.Helper()
		st, err := f.bench.Planned.Get(m.Id)
		if err != nil {
			t.Fatal(err)
		}
		// A missed review is one whose consultant started and never reported:
		// close the round only once its consultant is live.
		deadline := time.Now().Add(15 * time.Second)
		for {
			if _, err := f.bench.Get(st.CurrentRound().Execution); err == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("the round's consultant %s never started", st.CurrentRound().Execution)
			}
			time.Sleep(20 * time.Millisecond)
		}
		closedWorkspaces = append(closedWorkspaces, st.CurrentRound().Workspace)
		if err = f.bench.ClosePlannedRound(ctx, m.Id, *st.CurrentRound(), "missing"); err != nil {
			t.Fatal(err)
		}
		m = get()
	}
	var exceptions map[string]string
	if reviewed {
		closeRound()
		exceptions = map[string]string{"missing-review": "The plan is a one-line fixture"}
	}
	m, err = f.client.DecideMissionPlan(ctx, &pb.DecideMissionPlanRequest{MissionId: m.Id, ExpectedGeneration: m.Generation, OperationId: "approve", Approve: true, Digest: m.ProposedPlan.Digest, Exceptions: exceptions})
	if err != nil {
		t.Fatal(err)
	}
	taskID := "search"
	if kind == "local" {
		if _, err := f.client.MissionBoardPost(ctx, &pb.MissionBoardPostRequest{MissionId: m.Id, OperationId: "old-handoff", ApprovedPlanDigest: "superseded", Recipient: taskID, Text: "Old scope"}); status.Code(err) != codes.Aborted {
			t.Fatalf("expected stale handoff conflict, got %v", err)
		}
		if _, err := f.client.MissionBoardPost(ctx, &pb.MissionBoardPostRequest{MissionId: m.Id, OperationId: "new-handoff", ApprovedPlanDigest: m.ApprovedPlan.Digest, Recipient: taskID, Text: "Current scope"}); err != nil {
			t.Fatal(err)
		}
		snapshot, err := f.bench.Planned.Get(m.Id)
		if err != nil || len(snapshot.Board) == 0 || snapshot.Board[len(snapshot.Board)-1].PlanDigest != m.ApprovedPlan.Digest {
			t.Fatalf("handoff lost its pin: %v", err)
		}
	}
	act := func(action, subject, digest string) (*pb.PlannedMission, error) {
		t.Helper()
		for i := 0; i < 6; i++ {
			m = get()
			result, err := f.client.ActOnPlannedMission(ctx, &pb.PlannedActionRequest{MissionId: m.Id, OperationId: fmt.Sprintf("%s-%d", action, m.Generation), ExpectedGeneration: m.Generation, Action: action, TaskId: taskID, SubjectId: subject, ManifestDigest: digest, Note: "Verified the search deliverable"})
			if status.Code(err) != codes.Aborted || get().Generation == m.Generation {
				return result, err
			}
		}
		return nil, fmt.Errorf("%s: generation changed on six consecutive reads", action)
	}
	if _, err = act("start", "", ""); err != nil {
		t.Fatal(err)
	}
	wait(func(m *pb.PlannedMission) bool { return len(m.Attempts) == 1 && m.Attempts[0].Status == "running" })
	a := m.Attempts[0]
	workspace, err := f.bench.Collections.Get(a.WorkspaceId)
	if err != nil {
		t.Fatal(err)
	}
	if req.Deliverable == "report" {
		if len(workspace.Members) != 0 {
			t.Fatal("report worker received worktree")
		}
		content := "Evidence collected for the mission"
		if kind == "audit" {
			src := m.AuditSources[0]
			workerCtx = bearer(timeout(t), agentToken(t, f.fake.Session.Open.Env))
			read := &pb.ReadMissionSourceRequest{MissionId: m.Id, Member: src.Key, Path: "design.md"}
			file, err := f.client.ReadMissionSource(workerCtx, read)
			if err != nil || file.Content != src.Key || file.Commit != src.Commit {
				t.Fatalf("worker read %v %v", file, err)
			}
			read.MissionId = "another-mission"
			if _, err = f.client.ReadMissionSource(workerCtx, read); status.Code(err) != codes.PermissionDenied {
				t.Fatalf("wrong mission: %v", err)
			}
			if _, err = f.client.GetFactoryDraft(workerCtx, &pb.GetFactoryDraftRequest{Slot: "direct"}); status.Code(err) != codes.PermissionDenied {
				t.Fatalf("worker got owner draft: %v", err)
			}
			for i, invalid := range []string{"", "[source:" + src.Key + "@wrong:design.md]", "[source:" + src.Key + "@" + src.Commit + ":missing]", "[source:" + src.Key + "@" + src.Commit + ":design.md]"} {
				bad, err := f.bench.Artifacts.Put(workspace.ID, artifacts.Put{Kind: "report", Title: "Incomplete", Content: content + invalid})
				if err != nil {
					t.Fatal(err)
				}
				if _, err = f.client.ActOnPlannedMission(ctx, &pb.PlannedActionRequest{MissionId: m.Id, ExpectedGeneration: m.Generation, OperationId: fmt.Sprintf("invalid-%d", i), Action: "report", TaskId: "search", SubjectId: a.Id, ArtifactId: bad.ID, ArtifactVersion: 1}); err == nil {
					t.Fatal("accepted unsupported report", invalid)
				}
			}
			for _, source := range m.AuditSources {
				content += " [source:" + source.Key + "@" + source.Commit + ":design.md]"
			}
		}
		doc, err := f.bench.Artifacts.Put(workspace.ID, artifacts.Put{Kind: "report", Title: "Findings", Content: content})
		if err != nil {
			t.Fatal(err)
		}
		m = get()
		if _, err = f.client.ActOnPlannedMission(ctx, &pb.PlannedActionRequest{MissionId: m.Id, ExpectedGeneration: m.Generation, OperationId: "report-artifact", Action: "report", TaskId: "search", SubjectId: a.Id, ArtifactId: doc.ID, ArtifactVersion: 1}); err != nil {
			t.Fatal(err)
		}
		if _, err = f.bench.Artifacts.Put(workspace.ID, artifacts.Put{ID: doc.ID, Content: "Changed after report"}); err != nil {
			t.Fatal(err)
		}
	} else {
		dir := workspace.Members[0].Path
		if err = os.WriteFile(filepath.Join(dir, "search.txt"), []byte("search\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = act("report", a.Id, ""); err == nil {
			t.Fatal("dirty output accepted")
		}
		if kind == "verifier" {
			if err = os.Mkdir(filepath.Join(dir, "checks"), 0700); err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(dir, "checks", "verify"), []byte("changed verifier"), 0600); err != nil {
				t.Fatal(err)
			}
			runGit(t, dir, "add", "checks")
		}
		runGit(t, dir, "add", "search.txt")
		runGit(t, dir, "-c", "user.name=Fixture", "-c", "user.email=test@example.invalid", "commit", "-m", "Implement search")
		if _, err = act("report", a.Id, ""); err != nil {
			t.Fatal(err)
		}
	}
	wait(func(m *pb.PlannedMission) bool { return m.Attempts[0].Status == "reported" })
	if _, err = act("finish", a.Id, m.Attempts[0].ManifestDigest); err != nil {
		t.Fatal(err)
	}
	if kind == "audit" {
		if _, err = f.client.ReadMissionSource(workerCtx, &pb.ReadMissionSourceRequest{MissionId: m.Id, Member: m.AuditSources[0].Key, Path: "design.md"}); err == nil {
			t.Fatal("completed worker retained audit access")
		}
	}
	if _, err = act("candidate", "", ""); err != nil {
		t.Fatal(err)
	}
	wait(func(m *pb.PlannedMission) bool { return m.Candidate != nil && m.Candidate.Status == "ready" })
	c := m.Candidate
	if reviewed {
		st, err := f.bench.Planned.Get(m.Id)
		if err != nil {
			t.Fatal(err)
		}
		first := st.CurrentRound()
		if first == nil || first.Phase != "delivery" || first.Digest != c.ManifestDigest {
			t.Fatalf("no delivery round on the candidate: %+v", first)
		}
		closeRound()
		if !slices.Equal(m.RequiredExceptions, []string{"delivery/missing-review"}) {
			t.Fatalf("wrong delivery decision %v", m.RequiredExceptions)
		}
		// A passing check and the exception for the missed plan review
		// must not also waive a separate missed delivery review.
		check := &pb.MissionCheckRequest{MissionId: m.Id, OperationId: "before-review", Criterion: "delivered", SubjectId: c.Id, ManifestDigest: c.ManifestDigest}
		if _, err = f.client.MissionCheck(ctx, check); err != nil {
			t.Fatal(err)
		}
		wait(func(m *pb.PlannedMission) bool { return len(m.Checks) == 1 && m.Checks[0].Status == "passed" })
		_, err = f.client.ActOnPlannedMission(ctx, &pb.PlannedActionRequest{MissionId: m.Id, Action: "accept", ExpectedGeneration: m.Generation, OperationId: "stale-exception", SubjectId: c.Id, ManifestDigest: c.ManifestDigest, Note: "Checked", Exceptions: exceptions})
		if err == nil || !strings.Contains(err.Error(), "delivery/missing-review") {
			t.Fatalf("reused plan exception: %v", err)
		}
		if _, err = act("review-cycle", "", ""); err != nil {
			t.Fatalf("the person could not reopen a missed delivery review: %v", err)
		}
		if st, err = f.bench.Planned.Get(m.Id); err != nil {
			t.Fatal(err)
		}
		again := st.CurrentRound()
		if again.Phase != "delivery" || again.Closed || again.Digest != c.ManifestDigest || again.Cycle != first.Cycle+1 || again.Number != 1 {
			t.Fatalf("reopened review: %+v", again)
		}
		// Each stopped consultant's snapshot is archived once it is inactive.
		deadline := time.Now().Add(10 * time.Second)
		for _, id := range closedWorkspaces {
			for {
				if ws, err := f.bench.Collections.Get(id); err == nil && ws.State == "archived" {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("a closed round's snapshot workspace %s was never archived", id)
				}
				time.Sleep(50 * time.Millisecond)
			}
		}
		return
	}
	if _, err = act("accept", c.Id, c.ManifestDigest); err == nil {
		t.Fatal("accepted without a verified check")
	}
	check := &pb.MissionCheckRequest{MissionId: m.Id, OperationId: "check", Criterion: "delivered", SubjectId: c.Id, ManifestDigest: "wrong"}
	if _, err = f.client.MissionCheck(ctx, check); err == nil {
		t.Fatal("wrong manifest admitted")
	}
	check.ManifestDigest = c.ManifestDigest
	receipt, err := f.client.MissionCheck(ctx, check)
	if err != nil {
		t.Fatal(err)
	}
	if kind == "duplicate" {
		check.OperationId = "second-window"
		if other, err := f.client.MissionCheck(ctx, check); err == nil {
			t.Fatalf("started redundant check %s alongside %s", other.Id, receipt.Id)
		}
		check.OperationId = "check"
		if replay, err := f.client.MissionCheck(ctx, check); err != nil || replay.Id != receipt.Id {
			t.Fatalf("original replay: %v %v", replay, err)
		}
	}
	wait(func(m *pb.PlannedMission) bool { return len(m.Checks) == 1 && m.Checks[0].Status != "requested" })
	if kind == "repair" {
		if m.Checks[0].Status != "failed" || len(m.Repairs) != 1 || m.Repairs[0].Run != receipt.Id || m.Candidate.Status != "repair-required" {
			t.Fatal(m.Checks, m.Repairs, m.Candidate)
		}
		brief := m.Repairs[0].Brief
		for _, want := range []string{"search file exists", "checks/**", "exit code 1"} {
			if !strings.Contains(brief, want) {
				t.Fatalf("repair is missing %q: %s", want, brief)
			}
		}
		if _, err = act("accept", c.Id, c.ManifestDigest); err == nil {
			t.Fatal("failed candidate accepted")
		}
		taskID = m.Repairs[0].Id
		if _, err = f.client.MissionBoardPost(ctx, &pb.MissionBoardPostRequest{MissionId: m.Id, OperationId: "repair-handoff", Recipient: taskID, Text: "Verify the repair before reporting"}); err != nil {
			t.Fatal(err)
		}
		if _, err = act("start", "", ""); err != nil {
			t.Fatal(err)
		}
		wait(func(m *pb.PlannedMission) bool { return len(m.Attempts) == 2 && m.Attempts[1].Status == "running" })
		repair := m.Attempts[1]
		workspace, err := f.bench.Collections.Get(repair.WorkspaceId)
		if err != nil {
			t.Fatal(err)
		}
		dir := workspace.Members[0].Path
		if err = os.WriteFile(filepath.Join(dir, "repair.txt"), []byte("verified repair"), 0600); err != nil {
			t.Fatal(err)
		}
		runGit(t, dir, "add", "repair.txt")
		runGit(t, dir, "-c", "user.name=Fixture", "-c", "user.email=test@example.invalid", "commit", "-m", "Repair failed candidate")
		if _, err = act("report", repair.Id, ""); err != nil {
			t.Fatal(err)
		}
		wait(func(m *pb.PlannedMission) bool { return m.Attempts[1].Status == "reported" })
		if _, err = act("finish", repair.Id, m.Attempts[1].ManifestDigest); err != nil {
			t.Fatal(err)
		}
		if _, err = act("candidate", "", ""); err != nil {
			t.Fatal(err)
		}
		wait(func(m *pb.PlannedMission) bool { return m.Candidate != nil && m.Candidate.Status == "ready" })
		if m.Candidate.ManifestDigest == c.ManifestDigest {
			t.Fatal("repair did not change the candidate")
		}
		c = m.Candidate
		if _, err = act("accept", c.Id, c.ManifestDigest); err == nil {
			t.Fatal("old evidence counted for repaired candidate")
		}
		check.OperationId = "repair-check"
		check.SubjectId = c.Id
		check.ManifestDigest = c.ManifestDigest
		receipt, err = f.client.MissionCheck(ctx, check)
		if err != nil {
			t.Fatal(err)
		}
		wait(func(m *pb.PlannedMission) bool { return len(m.Checks) == 2 && m.Checks[1].Status != "requested" })
	}
	if req.Deliverable == "report" && (len(c.Reports) != 1 || c.Reports[0].Version != 1 || strings.Contains(c.Reports[0].Content, "Changed")) {
		t.Fatal(c)
	}
	if kind == "verifier" {
		if receipt.Status != "verifier-changed" || !strings.Contains(receipt.Detail, "checks/verify") {
			t.Fatal(receipt)
		}
		if _, err = act("accept", c.Id, c.ManifestDigest); err == nil {
			t.Fatal("accepted changed verifier")
		}
		m = get()
		if _, err = f.client.ActOnPlannedMission(ctx, &pb.PlannedActionRequest{MissionId: m.Id, ExpectedGeneration: m.Generation, OperationId: "approve-inputs", Action: "approve-verifier", SubjectId: c.Id, ManifestDigest: c.ManifestDigest, Criterion: "delivered", VerifierDigest: receipt.VerifierDigest, Note: "Reviewed the verifier diff"}); err != nil {
			t.Fatal(err)
		}
		if _, err = act("accept", c.Id, c.ManifestDigest); err == nil {
			t.Fatal("accepted without rerunning")
		}
		check.OperationId = "check-after-approval"
		receipt, err = f.client.MissionCheck(ctx, check)
		if err != nil {
			t.Fatal(err)
		}
		wait(func(m *pb.PlannedMission) bool { return len(m.Checks) == 2 && m.Checks[1].Status != "requested" })
	}
	if r := m.Checks[len(m.Checks)-1]; r.Status != "passed" || r.Id != receipt.Id {
		t.Fatal(r)
	}
	if publish {
		if _, err = act("accept", c.Id, c.ManifestDigest); err == nil {
			t.Fatal("accepted unpublished PR")
		}
		// A hung push must not hold the mission lock: the owner can still hold
		// the mission while GitHub is unreachable.
		entered, release := make(chan struct{}), make(chan struct{})
		push := f.bench.PushReviewedBranch
		f.bench.PushReviewedBranch = func(ctx context.Context, path, token, branch, head, remote string) (gitpublish.Pushed, error) {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-release
			return push(ctx, path, token, branch, head, remote)
		}
		if _, err = act("publish", c.Id, c.ManifestDigest); err != nil {
			t.Fatal(err)
		}
		select {
		case <-entered:
		case <-time.After(15 * time.Second):
			t.Fatal("publication never pushed")
		}
		held := make(chan error, 1)
		go func() { _, err := act("hold", "", ""); held <- err }()
		select {
		case err = <-held:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			close(release)
			t.Fatal("holding the mission waited for a hung push")
		}
		close(release)
		if _, err = act("resume", "", ""); err != nil {
			t.Fatal(err)
		}
		wait(func(m *pb.PlannedMission) bool { return len(m.Pulls) == 1 && m.Pulls[0].Number > 0 })
		p := m.Pulls[0]
		if p.Head != c.Members[0].Commit || p.Repository != "fixture-team/api" {
			t.Fatal(p)
		}
		if _, err = act("accept", c.Id, c.ManifestDigest); err == nil {
			t.Fatal("accepted failed CI")
		}
		fake.Update(func(s *githubtest.Server) {
			s.Checks[p.Head] = []githubtest.Check{{Name: "build", Status: "completed", Conclusion: "success"}}
			s.Pulls[p.Repository][0].HeadSHA = "different-published-head"
		})
		if _, err = act("accept", c.Id, c.ManifestDigest); err == nil {
			t.Fatal("accepted a moved PR head")
		}
		fake.Update(func(s *githubtest.Server) { s.Pulls[p.Repository][0].HeadSHA = p.Head })
		if kind == "merged" {
			if _, err = act("accept", c.Id, c.ManifestDigest); err == nil || !strings.Contains(err.Error(), "to merge") {
				t.Fatalf("green open PR did not require a merge: %v", err)
			}
			fake.Update(func(s *githubtest.Server) {
				pr := s.Pulls[p.Repository][0]
				pr.Merged, pr.State, pr.MergeCommit = true, "closed", "merged-commit"
			})
		}
	}
	hookOut := filepath.Join(t.TempDir(), "accepted.log")
	if kind == "local" {
		// The person's acceptance fires the mission.accepted hook once.
		t.Setenv("HOOK_OUT", hookOut)
		hooks := "hooks:\n  - id: accepted\n    on: [mission.accepted]\n    shell: 'printf \"%s|%s\\n\" \"$LAZYBOX_EVENT\" \"$LAZYBOX_EVENT_REASON\" >> \"$HOOK_OUT\"'\n"
		if err = os.WriteFile(f.bench.Actions().Path(), []byte(hooks), 0o600); err != nil {
			t.Fatal(err)
		}
		if snap, _ := f.bench.Actions().Reload(); len(snap.File.Hooks) != 1 {
			t.Fatalf("actions: %+v", snap)
		}
		f.bench.ObserveHookEvents() // the baseline
	}
	if _, err = act("accept", c.Id, c.ManifestDigest); err != nil {
		t.Fatal(err)
	}
	wait(func(m *pb.PlannedMission) bool { return m.Status == "accepted" })
	for name, dir := range sources {
		if runGit(t, dir, "rev-parse", "HEAD") != heads[name] || runGit(t, dir, "status", "--porcelain") != "" {
			t.Fatalf("audit changed source %s", name)
		}
	}
	if kind == "merged" && !strings.Contains(m.Pulls[0].DeliveryEvidence, "merged-commit") {
		t.Fatal("missing merge evidence", m.Pulls)
	}
	if kind == "local" {
		f.bench.ObserveHookEvents()
		f.bench.ObserveHookEvents()
		(&powerFixture{client: f.client}).runs(t, settled(1))
		if log, _ := os.ReadFile(hookOut); string(log) != "mission.accepted|accepted\n" {
			t.Fatalf("mission.accepted hook saw %q", log)
		}
		closed := m
		original, err := f.client.CreatePlannedMission(ctx, req)
		if err != nil || original.Status != "planning" || original.CoordinatorSession != closed.CoordinatorSession {
			t.Fatal("lost creation reply changed", original, err)
		}
		if _, err = act("reopen", "", ""); err != nil {
			t.Fatal(err)
		}
		wait(func(m *pb.PlannedMission) bool { return m.Status == "approved" })
		if m.Candidate != nil || m.CoordinatorSession == closed.CoordinatorSession || m.CoordinatorWorkspace == closed.CoordinatorWorkspace || m.ApprovedPlan.Digest != closed.ApprovedPlan.Digest {
			t.Fatal("invalid reopen", m)
		}
	}
}

func TestPlannedConsultantReadsOnlyAssignedSnapshotAndCanSubmit(t *testing.T) {
	t.Setenv("LAZYBOX_V2_CHANNEL", "dev")
	f := newServedRunner(t)
	ctx := bearer(timeout(t), ownerToken)
	ws := f.createWorkspace(t, "Council").Collection
	f.bench.ConsultantTool = f.service.PlannedReviewTool
	m, err := f.client.CreatePlannedMission(ctx, &pb.CreatePlannedMissionRequest{Title: "Council review", Goal: "Independently assess search", RequestKey: "council", SourceCollectionId: ws.Id, ProfileId: "claude-default", ConsultantProfileId: "claude-default", Permission: "ask", SpendCapMicrousd: 10000000})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../runner/artifacts/templates/mission-plan.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := f.bench.Artifacts.Put(m.CoordinatorWorkspace, artifacts.Put{Title: "Search", Kind: "plan", Format: "json", Content: string(raw)})
	if err != nil {
		t.Fatal(err)
	}
	m, err = f.client.AttachMissionPlan(ctx, &pb.AttachMissionPlanRequest{MissionId: m.Id, ExpectedGeneration: m.Generation, OperationId: "attach", ArtifactId: doc.ID, Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	st, err := f.bench.Planned.Get(m.Id)
	if err != nil {
		t.Fatal(err)
	}
	review := st.CurrentRound()
	fake := f.fake.Session
	reviewer := bearer(timeout(t), agentToken(t, fake.Open.Env))
	if fake.Open.Purpose != "mission-consultant" || fake.Open.Permission != "read-only" || fake.Open.Tools == nil {
		t.Fatalf("unrestricted or unreachable consultant: %q %q", fake.Open.Purpose, fake.Open.Permission)
	}
	if _, err = f.client.MissionBoardRead(reviewer, &pb.MissionBoardReadRequest{MissionId: m.Id}); err == nil {
		t.Fatal("consultant read the board")
	}
	if _, err = f.client.GetPlannedMission(reviewer, &pb.GetPlannedMissionRequest{MissionId: m.Id}); err == nil {
		t.Fatal("consultant read private projection")
	}
	v, err := fake.Open.Tools(ctx, "lazybox_mission_review", []byte(`{"action":"view"}`))
	if err != nil || !strings.Contains(v, review.Digest) {
		t.Fatal(v, err)
	}
	if _, err = fake.Open.Tools(ctx, "lazybox_command", []byte(`{"action":"actions"}`)); err == nil {
		t.Fatal("consultant gained a command tool")
	}
	verdict := &pb.MissionReviewSubmission{MissionId: m.Id, OperationId: "grounded", Cycle: 1, Round: 1, Digest: review.Digest, Verdict: "request-changes", Findings: []*pb.MissionReviewFinding{{Id: "gap", Severity: "blocker", Class: "must-fix", Claim: "Search coverage is limited", Proposal: "Add a negative case", Citations: []string{"plan@" + review.Digest + ":$.tasks[0].missing"}}}}
	if _, err = f.client.MissionReviewSubmit(reviewer, verdict); err == nil {
		t.Fatal("unresolved citation accepted")
	}
	verdict.OperationId = "corrected"
	verdict.Findings[0].Citations = []string{"plan@" + review.Digest + ":$.tasks[0].brief"}
	payload, err := protojson.Marshal(verdict)
	if err != nil {
		t.Fatal(err)
	}
	args, err := json.Marshal(map[string]string{"action": "submit", "payload": string(payload)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = fake.Open.Tools(ctx, "lazybox_mission_review", args); err != nil {
		t.Fatal(err)
	}
	if _, err = f.client.MissionReviewView(reviewer, &pb.MissionReviewViewRequest{MissionId: m.Id}); err == nil {
		t.Fatal("retired reviewer retained its credential")
	}
	// A submission after the round closed is still recorded, as late.
	verdict.OperationId, verdict.Verdict, verdict.Findings = "after-close", "approve", nil
	late, err := protojson.Marshal(verdict)
	if err != nil {
		t.Fatal(err)
	}
	if args, err = json.Marshal(map[string]string{"action": "submit", "payload": string(late)}); err != nil {
		t.Fatal(err)
	}
	if out, err := fake.Open.Tools(ctx, "lazybox_mission_review", args); err != nil || !strings.Contains(out, "late") {
		t.Fatalf("a late review was refused instead of recorded: %q %v", out, err)
	}
	m, err = f.client.GetPlannedMission(ctx, &pb.GetPlannedMissionRequest{MissionId: m.Id})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(m.RequiredExceptions, "gap") {
		t.Fatal("open blocker missing from decision", m.RequiredExceptions)
	}
	if _, err = f.client.DecideMissionPlan(ctx, &pb.DecideMissionPlanRequest{MissionId: m.Id, ExpectedGeneration: m.Generation, OperationId: "silent", Digest: review.Digest, Approve: true}); err == nil {
		t.Fatal("silent blocker override")
	}
	// A new revision may consume the second round; a third requires a new
	// owner cycle. The final approval records each row on the latest bytes.
	attachRevision := func(n uint32) *pb.PlannedMission {
		t.Helper()
		revision, err := f.bench.Artifacts.Put(st.Workspace, artifacts.Put{ID: doc.ID, Content: strings.Replace(string(raw), "Implement and verify search", fmt.Sprintf("Verify revision %d", n), 1)})
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 6; i++ {
			current, err := f.client.GetPlannedMission(ctx, &pb.GetPlannedMissionRequest{MissionId: st.ID})
			if err != nil {
				t.Fatal(err)
			}
			next, err := f.client.AttachMissionPlan(ctx, &pb.AttachMissionPlanRequest{MissionId: st.ID, ExpectedGeneration: current.Generation, OperationId: fmt.Sprintf("attach-%d-%d", n, current.Generation), ArtifactId: revision.ID, Version: n})
			if status.Code(err) == codes.Aborted {
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			return next
		}
		t.Fatal("revision could not acquire a stable generation")
		return nil
	}
	second := attachRevision(2)
	if second.Council.Round != 2 || second.Council.Plan.Digest != second.ProposedPlan.Digest {
		t.Fatal(second.Council)
	}
	secondReviewer := bearer(timeout(t), agentToken(t, f.fake.Session.Open.Env))
	view, err := f.client.MissionReviewView(secondReviewer, &pb.MissionReviewViewRequest{MissionId: st.ID})
	if err != nil || len(view.OwnFindings) != 1 || view.OwnFindings[0].Id != "gap" {
		t.Fatal(view, err)
	}
	if _, err = f.client.MissionReviewSubmit(secondReviewer, &pb.MissionReviewSubmission{MissionId: st.ID, OperationId: "stale", Cycle: 1, Round: 2, Digest: review.Digest, Verdict: "approve"}); err == nil {
		t.Fatal("old digest accepted")
	}
	if _, err = f.client.MissionReviewSubmit(secondReviewer, &pb.MissionReviewSubmission{MissionId: st.ID, OperationId: "second-review", Cycle: 1, Round: 2, Digest: second.ProposedPlan.Digest, Verdict: "approve"}); err != nil {
		t.Fatal(err)
	}
	third := attachRevision(3)
	if third.Council.Round != 2 || !slices.Contains(third.RequiredExceptions, "unreviewed-revision") {
		t.Fatal("extra review or invisible delta", third)
	}
	for i := 0; i < 6; i++ {
		current, err := f.client.GetPlannedMission(ctx, &pb.GetPlannedMissionRequest{MissionId: st.ID})
		if err != nil {
			t.Fatal(err)
		}
		accepted, err := f.client.DecideMissionPlan(ctx, &pb.DecideMissionPlanRequest{MissionId: st.ID, OperationId: fmt.Sprintf("decide-%d", current.Generation), ExpectedGeneration: current.Generation, Digest: third.ProposedPlan.Digest, Approve: true, Exceptions: map[string]string{"unreviewed-revision": "I reviewed the changed plan summary"}})
		if status.Code(err) == codes.Aborted {
			continue
		}
		if err != nil || accepted.ApprovedPlan.Version != 3 {
			t.Fatal(accepted, err)
		}
		return
	}
	t.Fatal("approval could not acquire a stable generation")
}

func TestPlannedQuiesceFencesAndDrainsOnlyMissionResources(t *testing.T) {
	t.Setenv("LAZYBOX_V2_CHANNEL", "dev")
	f := newServedRunner(t)
	ctx := bearer(timeout(t), ownerToken)
	ws := f.createWorkspace(t, "Existing").Collection
	req := &pb.CreatePlannedMissionRequest{Title: "Pilot", Goal: "Keep a resumable plan", RequestKey: "quiesce", ProfileId: "claude-default", Permission: "ask", SpendCapMicrousd: 5000000, SourceCollectionId: ws.Id}
	m, err := f.client.CreatePlannedMission(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	readMarker := func() uint64 {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(f.bench.Config.State, "compat.json"))
		if err != nil {
			t.Fatal(err)
		}
		var v struct {
			Min uint64 `json:"minRunnerGeneration"`
		}
		if err = json.Unmarshal(raw, &v); err != nil {
			t.Fatal(err)
		}
		return v.Min
	}
	if readMarker() != 1 {
		t.Fatal("first v2 mission did not fence shared runtime")
	}
	// CI and release qualification may point this test at the actual R0 executable.
	if older := os.Getenv("LAZYBOX_TEST_R0_RUNNER"); older != "" {
		scratch := t.TempDir()
		cmd := exec.CommandContext(ctx, older, "serve", "--state", f.bench.Config.State, "--config", filepath.Join(scratch, "config.json"), "--actions", filepath.Join(scratch, "actions.yaml"), "--worktrees", filepath.Join(scratch, "worktrees"), "--worker", filepath.Join(scratch, "worker.js"))
		raw, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(raw), "requires Runner generation 1") {
			t.Fatalf("generation-zero Runner preflight: %v %s", err, raw)
		}
	}
	// A reservation whose turn never reached the engine is released at zero,
	// not charged as unpriced spend when the mission quiesces.
	before, err := f.bench.Planned.Get(m.Id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.bench.Planned.Reserve(m.Id, m.CoordinatorSession, "never-delivered", "never delivered", 0); err != nil {
		t.Fatal(err)
	}
	if _, err = f.client.MissionMaintenance(ctx, &pb.MissionMaintenanceRequest{Action: "quiesce"}); err != nil {
		t.Fatal(err)
	}
	var delivered uint64 // the coordinator's brief was delivered, so it may be charged
	for _, r := range before.Reservations {
		delivered += r.Amount
	}
	if after, err := f.bench.Planned.Get(m.Id); err != nil || after.UnpricedCharged-before.UnpricedCharged > delivered || len(after.Reservations) != 0 {
		t.Fatalf("quiesce charged a turn that never ran: unpriced %d → %d (delivered turns %d), reservations %v (%v)", before.UnpricedCharged, after.UnpricedCharged, delivered, after.Reservations, err)
	}
	if readMarker() != 0 || f.bench.Active(m.CoordinatorSession) {
		t.Fatal("lowered fence before stopping the coordinator")
	}
	state, err := f.bench.History.Get(ctx, m.CoordinatorSession)
	if err != nil || !state.Snapshot.Closed || state.ResumeBlocked == "" {
		t.Fatalf("older Runner could resume: %+v %v", state, err)
	}
	if _, err = f.bench.Collections.Get(ws.Id); err != nil {
		t.Fatal(err)
	}
	held, err := f.client.GetPlannedMission(ctx, &pb.GetPlannedMissionRequest{MissionId: m.Id})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.client.ActOnPlannedMission(ctx, &pb.PlannedActionRequest{MissionId: m.Id, OperationId: "resume", ExpectedGeneration: held.Generation, Action: "resume"}); err != nil {
		t.Fatal(err)
	}
	if readMarker() != 1 {
		t.Fatal("reactivated without fencing")
	}
	if err = f.bench.PreparePlanned(ctx, m.Id); err != nil {
		t.Fatal(err)
	}
	latest, err := f.client.GetPlannedMission(ctx, &pb.GetPlannedMissionRequest{MissionId: m.Id})
	if err != nil || latest.Status != "planning" || latest.CoordinatorSession == m.CoordinatorSession || latest.CoordinatorWorkspace != m.CoordinatorWorkspace {
		t.Fatalf("%+v %v", latest, err)
	}
	if older := os.Getenv("LAZYBOX_TEST_R0_RUNNER"); older != "" {
		if _, err = f.client.MissionMaintenance(ctx, &pb.MissionMaintenanceRequest{Action: "quiesce"}); err != nil {
			t.Fatal(err)
		}
		if err = f.bench.Close(); err != nil {
			t.Fatal(err)
		}
		scratch := t.TempDir()
		cmd := exec.CommandContext(ctx, older, "serve", "--state", f.bench.Config.State, "--config", filepath.Join(scratch, "config.json"), "--actions", filepath.Join(scratch, "actions.yaml"), "--worktrees", filepath.Join(scratch, "worktrees"), "--worker", filepath.Join(scratch, "worker.js"))
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		cmd.Stderr = cmd.Stdout
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		ready := false
		var log strings.Builder
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			line := scanner.Text()
			log.WriteString(line + "\n")
			if strings.Contains(line, " serving at ") {
				ready = true
				break
			}
		}
		if ready {
			_ = cmd.Process.Signal(syscall.SIGTERM)
		}
		if err = cmd.Wait(); !ready || err != nil {
			t.Fatalf("R0 startup after quiesce: %v %s", err, log.String())
		}
	}

}

const plannedSearchFixture = `{"schema":"mission-plan.v1","summary":"Ship search","doneWhen":[{"id":"delivered","text":"search file exists","check":{"member":"api","argv":["/bin/test","-f","search.txt"],"inputs":["checks/**"],"timeout":"15s"},"signoff":"person"}],"tasks":[{"id":"search","title":"Search","kind":"code","members":["api"],"dependsOn":[],"brief":"Create search.txt","doneWhen":[{"id":"implemented","text":"search implemented","signoff":"coordinator"}]}]}`

// TestPlannedMissionBrowserFixture serves the real owner RPC surface for the
// browser test. Only the provider's proposed plan and committed edit are fixtures.
func TestPlannedMissionBrowserFixture(t *testing.T) {
	path := os.Getenv("LAZYBOX_TEST_PLANNED_ENDPOINT")
	if path == "" {
		t.Skip("started by test-planned-mission-flow.mjs")
	}
	t.Setenv("LAZYBOX_V2_CHANNEL", "dev")
	f := newServedRunner(t)
	ws := f.createWorkspace(t, "Planned source").Collection
	server := grpc.NewServer(LocalAuthority(ownerToken, f.bench)...)
	pb.RegisterRunnerServiceServer(server, f.service)
	handler, err := vanguardgrpc.NewTranscoder(server)
	if err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(handler)
	defer httpServer.Close()
	defer server.Stop()
	// The New mission form lists the installed policies; the browser test
	// pins this one and expects the invalid file listed with its reason.
	policy := rosterPolicy(t, "Fixture council", "design", "security")
	installPolicy(t, f.bench.Config.MissionPolicyDirectory, "fixture.json", policy)
	installPolicy(t, f.bench.Config.MissionPolicyDirectory, "broken.json", "{")
	raw, _ := json.Marshal(map[string]string{"url": httpServer.URL, "token": ownerToken, "workspace": ws.Id, "policy": missionv2.Digest(policy)})
	if err = os.WriteFile(path+".tmp", raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(path+".tmp", path); err != nil {
		t.Fatal(err)
	}
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	docID, worker := "", ""
	for range tick.C {
		missions := f.bench.Planned.List()
		if len(missions) == 0 {
			continue
		}
		m := missions[0]
		if docID == "" && m.Status == "planning" {
			d, err := f.bench.Artifacts.Put(m.Workspace, artifacts.Put{Title: "Search", Kind: "plan", Format: "json", Content: plannedSearchFixture})
			if err != nil {
				t.Fatal(err)
			}
			docID = d.ID
			if err = os.WriteFile(path+".plan", []byte(docID), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if worker == "" && len(m.Attempts) > 0 && m.Attempts[0].Status == "running" {
			a := m.Attempts[0]
			w, err := f.bench.Collections.Get(a.Workspace)
			if err != nil {
				t.Fatal(err)
			}
			dir := w.Members[0].Path
			if err = os.WriteFile(filepath.Join(dir, "search.txt"), []byte("implemented"), 0600); err != nil {
				t.Fatal(err)
			}
			runGit(t, dir, "add", "search.txt")
			runGit(t, dir, "-c", "user.name=Fixture", "-c", "user.email=test@example.invalid", "commit", "-m", "Implement search")
			worker = a.ID
			if err = os.WriteFile(path+".worker", []byte(worker), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err = os.Stat(path + ".done"); err == nil {
			if m.Status != "accepted" || m.PolicyPin.Digest != missionv2.Digest(policy) {
				t.Fatal(m.Status, m.PolicyPin.Digest)
			}
			return
		}
	}
}

// Legacy missions are removed, but an owner's earlier retirement of them
// stands: its marker keeps the downgrade closed, without anything reading the
// legacy logs. The operations that drained and retired them are gone.
func TestMaintenanceHonoursAnEarlierLegacyRetirement(t *testing.T) {
	t.Setenv("LAZYBOX_V2_CHANNEL", "dev")
	f := newServedRunner(t)
	ctx := bearer(timeout(t), ownerToken)
	maintain := func(action string) (*pb.MissionMaintenanceStatus, error) {
		return f.client.MissionMaintenance(ctx, &pb.MissionMaintenanceRequest{Action: action})
	}
	before, err := maintain("preflight")
	if err != nil || before.LegacyRetired {
		t.Fatalf("a fresh installation reports a legacy retirement: %+v %v", before, err)
	}
	if _, err = maintain("quiesce"); err != nil {
		t.Fatalf("quiesce without a legacy retirement: %v", err)
	}
	for _, gone := range []string{"drain-legacy", "retire-legacy"} {
		if _, err = maintain(gone); err == nil || !strings.Contains(err.Error(), "unknown maintenance operation") {
			t.Fatalf("%s is still a maintenance operation: %v", gone, err)
		}
	}
	// What an earlier Runner left: the retirement marker and a mission log.
	work := filepath.Join(f.bench.Config.State, "work")
	log := filepath.Join(work, "missions", "m_old.jsonl")
	if err = os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(log, []byte("not a record any Runner reads\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(work, "legacy-retired"), []byte("frozen-v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	after, err := maintain("preflight")
	if err != nil || !after.LegacyRetired {
		t.Fatalf("the retirement marker is not reported: %+v %v", after, err)
	}
	if _, err = maintain("quiesce"); err == nil || !strings.Contains(err.Error(), "downgrade to a legacy writer is closed") {
		t.Fatalf("quiesce reopened a downgrade the owner closed: %v", err)
	}
}

func TestPlannedDeliveryReviewIsBoundToCandidate(t *testing.T) {
	st := missionv2.State{Mission: missionv2.Mission{Creation: missionv2.Creation{DeliveryReview: true}}, Approved: &missionv2.Pin{Digest: "plan"}, Candidate: &missionv2.Candidate{ID: "new", Digest: "same"}, Rounds: []missionv2.Round{{Closed: true, Phase: "delivery", Plan: missionv2.Pin{Digest: "plan"}, Digest: "same", CandidateID: "old"}}}
	if deliveryReviewReady(st) == nil {
		t.Fatal("reused previous candidate review")
	}
	st.Status = "approved"
	st.Approved.Content = plannedSearchFixture
	st.Candidate.Status = "ready"
	if wirePlannedMission(st).BlockedActions["delivery-review"] == "" {
		t.Fatal("missing recovery action for a candidate with no matching review")
	}
	st.Rounds[0].CandidateID = "new"
	if err := deliveryReviewReady(st); err != nil {
		t.Fatal(err)
	}
	st.Approved.Digest = "changed"
	if deliveryReviewReady(st) == nil {
		t.Fatal("reused superseded plan review")
	}
}
