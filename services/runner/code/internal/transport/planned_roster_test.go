package transport

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/missionv2"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
)

// rosterPolicy is the built-in policy with a council roster of two roles.
func rosterPolicy(t *testing.T, name string, roles ...string) string {
	t.Helper()
	var p map[string]any
	if err := json.Unmarshal([]byte(missionv2.DefaultPolicy), &p); err != nil {
		t.Fatal(err)
	}
	p["id"], p["name"], p["description"] = "council", name, "Several named consultants"
	var roster []map[string]string
	for _, r := range roles {
		roster = append(roster, map[string]string{"role": r, "prompt": "Review only the " + r + " of the plan."})
	}
	p["consultants"] = roster
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func installPolicy(t *testing.T, dir, file, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A policy's roster puts several named consultants on one round. Each
// reviews blind (it never sees another role's findings, in this round or
// the next), each finding carries its role, and the round, and with it the
// person's decision, stays open until every seat has reported.
func TestPlannedRosterReviewsBlindAndClosesWhenEverySeatReports(t *testing.T) {
	t.Setenv("LAZYBOX_V2_CHANNEL", "dev")
	f := newServedRunner(t)
	ctx := bearer(timeout(t), ownerToken)
	f.bench.ConsultantTool = f.service.PlannedReviewTool
	installPolicy(t, f.bench.Config.MissionPolicyDirectory, "council.json", rosterPolicy(t, "Council", "design", "security"))
	listed, err := f.client.ListMissionPolicies(ctx, &pb.ListMissionPoliciesRequest{})
	if err != nil || len(listed.Policies) != 2 || !slices.Equal(listed.Policies[1].Roles, []string{"design", "security"}) {
		t.Fatal(listed, err)
	}
	ws := f.createWorkspace(t, "Council").Collection
	m, err := f.client.CreatePlannedMission(ctx, &pb.CreatePlannedMissionRequest{Title: "Council review", Goal: "Assess search", RequestKey: "roster", SourceCollectionId: ws.Id, ProfileId: "claude-default", ConsultantProfileId: "claude-default", Permission: "ask", SpendCapMicrousd: 10000000, PolicyDigest: listed.Policies[1].Digest})
	if err != nil {
		t.Fatal(err)
	}
	headEnv := f.fake.Session.Open.Env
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
	seats := st.Council()
	if len(seats) != 2 || seats[0].Role != "design" || seats[1].Role != "security" || seats[0].Execution == seats[1].Execution || seats[0].Workspace == seats[1].Workspace {
		t.Fatalf("one round should seat each role with its own execution and snapshot: %+v", seats)
	}
	for _, seat := range seats {
		if st.ActiveRole(seat.Execution) != "consultant" {
			t.Fatalf("%s is not an active consultant", seat.Role)
		}
		// Each seat is briefed with its role's prompt from the pinned policy.
		brief := st.Reservations[seat.Execution+"/brief-"+seat.Execution].Text
		if !strings.Contains(brief, "Review only the "+seat.Role) {
			t.Fatalf("%s brief lacks its role prompt: %q", seat.Role, brief)
		}
	}
	design, security := seats[0], seats[1]
	tool := func(exec, action string, payload *pb.MissionReviewSubmission) (string, error) {
		args := map[string]string{"action": action}
		if payload != nil {
			b, err := protojson.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			args["payload"] = string(b)
		}
		b, _ := json.Marshal(args)
		return f.service.PlannedReviewTool(context.Background(), exec, b)
	}
	cite := func(digest string) []string { return []string{"plan@" + digest + ":$.tasks[0].brief"} }
	submit := func(exec, op, digest string, round uint32, id, claim string) {
		t.Helper()
		v := &pb.MissionReviewSubmission{MissionId: m.Id, OperationId: op, Cycle: 1, Round: round, Digest: digest, Verdict: "request-changes", Findings: []*pb.MissionReviewFinding{{Id: id, Severity: "blocker", Class: "must-fix", Claim: claim, Citations: cite(digest)}}}
		if out, err := tool(exec, "submit", v); err != nil || !strings.Contains(out, "submitted") {
			t.Fatalf("submit %s: %q %v", op, out, err)
		}
	}
	submit(design.Execution, "design-1", design.Digest, 1, "gap", "The layout is unexplained")
	// The design seat reported; the security seat still reviews, blind.
	view, err := tool(security.Execution, "view", nil)
	if err != nil || strings.Contains(view, "layout is unexplained") {
		t.Fatalf("security saw design's findings before submitting: %q %v", view, err)
	}
	if st, _ = f.bench.Planned.Get(m.Id); !st.CouncilOpen() || st.ActiveRole(design.Execution) != "" || st.ActiveRole(security.Execution) != "consultant" {
		t.Fatal("the round closed before every seat reported, or a reported seat kept its assignment")
	}
	m, err = f.client.GetPlannedMission(ctx, &pb.GetPlannedMissionRequest{MissionId: m.Id})
	if err != nil || m.Council.State != "open" || len(m.Council.Seats) != 2 || m.Council.Seats[0].State != "submitted" || m.Council.Seats[1].State != "open" {
		t.Fatalf("owner view of a half-reported round: %+v %v", m.GetCouncil(), err)
	}
	if _, err = f.client.DecideMissionPlan(ctx, &pb.DecideMissionPlanRequest{MissionId: m.Id, ExpectedGeneration: m.Generation, OperationId: "early", Digest: m.ProposedPlan.Digest, Approve: true}); status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "council has not closed") {
		t.Fatalf("the person decided while a seat was still reviewing: %v", err)
	}
	// The same finding ID from another role is a different finding.
	submit(security.Execution, "security-1", security.Digest, 1, "gap", "Tokens are logged")
	m, err = f.client.GetPlannedMission(ctx, &pb.GetPlannedMissionRequest{MissionId: m.Id})
	if err != nil || m.Council.State != "submitted" {
		t.Fatalf("the round did not close once every seat reported: %+v %v", m.GetCouncil(), err)
	}
	byRole := map[string]string{}
	for _, r := range m.Reviews {
		for _, finding := range r.Findings {
			if finding.Role != r.Role {
				t.Fatalf("finding %s lost its role", finding.Id)
			}
			byRole[r.Role] = finding.Claim
		}
	}
	if byRole["design"] != "The layout is unexplained" || byRole["security"] != "Tokens are logged" {
		t.Fatalf("findings not attributed per role: %v", byRole)
	}
	if !slices.Contains(m.RequiredExceptions, "design/gap") || !slices.Contains(m.RequiredExceptions, "security/gap") {
		t.Fatalf("each role's open blocker needs its own decision: %v", m.RequiredExceptions)
	}
	// The head answers a finding by role; the other role's stays open.
	head := bearer(timeout(t), agentToken(t, headEnv))
	if _, err = f.client.RespondMissionFinding(head, &pb.MissionFindingResponse{MissionId: m.Id, OperationId: "fix-design", FindingId: "gap", Role: "design", Cycle: 1, Round: 1, Decision: "accepted", Note: "Explained"}); err != nil {
		t.Fatal(err)
	}
	m, err = f.client.GetPlannedMission(ctx, &pb.GetPlannedMissionRequest{MissionId: m.Id})
	if err != nil || slices.Contains(m.RequiredExceptions, "design/gap") || !slices.Contains(m.RequiredExceptions, "security/gap") {
		t.Fatalf("a response addressed the wrong role: %v %v", m.RequiredExceptions, err)
	}
	// In the next round each seat sees only its own role's earlier findings.
	revision, err := f.bench.Artifacts.Put(st.Workspace, artifacts.Put{ID: doc.ID, Content: strings.Replace(string(raw), "Implement and verify search", "Verify revision 2", 1)})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; ; i++ {
		current, err := f.client.GetPlannedMission(ctx, &pb.GetPlannedMissionRequest{MissionId: m.Id})
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.client.AttachMissionPlan(ctx, &pb.AttachMissionPlanRequest{MissionId: m.Id, ExpectedGeneration: current.Generation, OperationId: fmt.Sprintf("attach-2-%d", current.Generation), ArtifactId: revision.ID, Version: 2})
		if status.Code(err) == codes.Aborted && i < 6 {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		break
	}
	if st, err = f.bench.Planned.Get(m.Id); err != nil {
		t.Fatal(err)
	}
	second := st.Council()
	if len(second) != 2 || second[0].Number != 2 {
		t.Fatalf("second round seats: %+v", second)
	}
	for _, seat := range second {
		out, err := tool(seat.Execution, "view", nil)
		if err != nil {
			t.Fatal(err)
		}
		v := new(pb.MissionReviewSubject)
		if err = protojson.Unmarshal([]byte(out), v); err != nil {
			t.Fatal(err)
		}
		other := map[string]string{"design": "Tokens are logged", "security": "The layout is unexplained"}[seat.Role]
		if v.Role != seat.Role || len(v.OwnFindings) != 1 || v.OwnFindings[0].Role != seat.Role || strings.Contains(out, other) || len(v.Seats) != 0 {
			t.Fatalf("%s seat's second-round view is not limited to its own role: %s", seat.Role, out)
		}
	}
}

// A mission pins the chosen policy's bytes by digest at creation: editing or
// breaking the installed file later changes neither the running mission nor
// what its rounds read, and a stale digest is refused with its reason. An
// invalid file is listed with why, never chosen and never fatal to the list.
func TestPlannedPolicyIsPinnedByDigestAndInvalidFilesAreListed(t *testing.T) {
	t.Setenv("LAZYBOX_V2_CHANNEL", "dev")
	f := newServedRunner(t)
	ctx := bearer(timeout(t), ownerToken)
	dir := f.bench.Config.MissionPolicyDirectory
	if dir != filepath.Join(f.bench.Config.State, "mission-policies") {
		t.Fatalf("policies folder %q is not under the Runner state", dir)
	}
	empty, err := f.client.ListMissionPolicies(ctx, &pb.ListMissionPoliciesRequest{})
	if err != nil || len(empty.Policies) != 1 || !empty.Policies[0].Builtin || empty.Policies[0].Digest != missionv2.Digest(missionv2.DefaultPolicy) {
		t.Fatal("a missing folder lists only the built-in policy", empty, err)
	}
	original := rosterPolicy(t, "Council", "design", "security")
	installPolicy(t, dir, "council.json", original)
	installPolicy(t, dir, "broken.json", `{"schema":"mission-policy.v1",`)
	installPolicy(t, dir, "twins.json", rosterPolicy(t, "Twins", "design", "design"))
	installPolicy(t, dir, "notes.txt", "not a policy")
	listed, err := f.client.ListMissionPolicies(ctx, &pb.ListMissionPoliciesRequest{})
	if err != nil || len(listed.Policies) != 4 {
		t.Fatal(listed, err)
	}
	byFile := map[string]*pb.MissionPolicy{}
	for _, p := range listed.Policies {
		byFile[p.File] = p
	}
	if p := byFile["broken.json"]; p == nil || p.Error == "" || p.Digest != "" {
		t.Fatalf("an unparsable file must be listed with its reason: %+v", p)
	}
	if p := byFile["twins.json"]; p == nil || !strings.Contains(p.Error, "unique") || p.Digest != "" {
		t.Fatalf("a duplicate role must be refused with its reason: %+v", p)
	}
	council := byFile["council.json"]
	if council == nil || council.Error != "" || council.Name != "Council" || council.Description == "" || council.Digest != missionv2.Digest(original) {
		t.Fatalf("installed policy: %+v", council)
	}
	ws := f.createWorkspace(t, "Pinned").Collection
	req := &pb.CreatePlannedMissionRequest{Title: "Pinned policy", Goal: "Keep the policy", RequestKey: "pinned", SourceCollectionId: ws.Id, ProfileId: "claude-default", Permission: "ask", SpendCapMicrousd: 10000000, PolicyDigest: council.Digest}
	m, err := f.client.CreatePlannedMission(ctx, req)
	if err != nil || m.PolicyDigest != council.Digest || m.PolicyContent != original {
		t.Fatalf("creation did not pin the chosen policy: %v %v", m.GetPolicyDigest(), err)
	}
	// Edit the installed file: the running mission keeps the pinned bytes.
	edited := strings.Replace(original, `"Council"`, `"Council, edited"`, 1)
	installPolicy(t, dir, "council.json", edited)
	st, err := f.bench.Planned.Get(m.Id)
	if err != nil {
		t.Fatal(err)
	}
	pinned, err := st.ManifestPolicy()
	if err != nil || pinned.Name != "Council" || st.PolicyPin.Digest != council.Digest || len(st.NewCouncil("plan", "d", &missionv2.Pin{}, nil, 1, 1)) != 2 {
		t.Fatalf("an edited file changed the running mission: %+v %v", pinned, err)
	}
	// A retry of the same creation returns its original outcome.
	if again, err := f.client.CreatePlannedMission(ctx, req); err != nil || again.Id != m.Id || again.PolicyDigest != council.Digest {
		t.Fatalf("creation retry after the edit: %v %v", again, err)
	}
	// A new mission cannot pin the old digest: it is no longer installed.
	req.RequestKey = "stale"
	if _, err = f.client.CreatePlannedMission(ctx, req); err == nil || !strings.Contains(err.Error(), "not installed or was edited") {
		t.Fatalf("a stale policy digest was pinned: %v", err)
	}
	relisted, err := f.client.ListMissionPolicies(ctx, &pb.ListMissionPoliciesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range relisted.Policies {
		if p.File == "council.json" && p.Digest != missionv2.Digest(edited) {
			t.Fatalf("the list did not read the edited file: %+v", p)
		}
	}
}
