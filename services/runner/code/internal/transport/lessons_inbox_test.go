package transport

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/power"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/githubconnection"
	workitems "github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/items"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources/github"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources/github/githubtest"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func reportID(name string) string {
	return fmt.Sprintf("archive-%x", sha256.Sum256([]byte(name)))
}

func repositoryLesson(id, title, path, find, text, quote string) artifacts.LessonProposal {
	return artifacts.LessonProposal{ID: id, Title: title, Scope: artifacts.ScopeRepository, Target: &artifacts.LessonTarget{Path: path}, Edit: artifacts.LessonEdit{Find: find, Text: text}, Rationale: "It came up twice.", Evidence: []artifacts.LessonEvidence{{Quote: quote, Conversation: "conv1", Turn: 7}}}
}

// publishLessons puts a review's lessons.v1 report in a workspace, as a review does.
func publishLessons(t *testing.T, s *Service, workspace, name string, proposals ...artifacts.LessonProposal) string {
	t.Helper()
	doc := artifacts.Lessons{Schema: artifacts.LessonsSchema, Outcome: artifacts.LessonsProposed, Summary: "Reviewed.", Proposals: proposals}
	if len(proposals) == 0 {
		doc.Outcome, doc.Summary = artifacts.LessonsNone, "Reviewed: no new lessons."
	}
	id := reportID(name)
	if _, err := s.Bench.Artifacts.PublishLessons(workspace, id, "Lessons · "+name, doc, artifacts.Source{Kind: "agent", SessionID: "reviewer", TurnID: "completed"}); err != nil {
		t.Fatal(err)
	}
	return id
}

func inboxItem(t *testing.T, s *Service, key string) *pb.LessonProposal {
	t.Helper()
	inbox, err := s.ListLessons(context.Background(), &pb.ListLessonsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range inbox.Proposals {
		if p.Key == key {
			return p
		}
	}
	t.Fatalf("%s is not in the inbox: %v", key, inbox)
	return nil
}

// The inbox lists every proposal of every workspace, a deleted one's
// included, and the reviews that found nothing; accept, edit and reject
// work, and a rejection is remembered: the same lesson proposed by another
// review is not pending, and reviews are told not to propose it again.
func TestLessonsInboxAcrossWorkspacesAcceptRejectAndRemember(t *testing.T) {
	s, ws, a, session := lessonFixture(t)
	ctx := context.Background()
	if _, err := s.ListLessons(ctx, &pb.ListLessonsRequest{}); err == nil || !strings.Contains(err.Error(), "turn on Lessons first") {
		t.Fatalf("the inbox is open while Lessons is off: %v", err)
	}
	approveWorkflow(t, s, "compound-engineering", power.GrantCompound)
	// What people see: Lessons, subtitled Compound Engineering; the id and grant are as installed before.
	extensions, err := s.ListExtensions(ctx, &pb.ListExtensionsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(extensions.Extensions, func(e *pb.Extension) bool { return e.Id == "compound-engineering" })
	if i < 0 || extensions.Extensions[i].Name != "Lessons" || !strings.Contains(extensions.Extensions[i].Description, "Compound Engineering") || !slices.Contains(extensions.Extensions[i].Grants, power.GrantCompound) {
		t.Fatalf("the extension is not shown as Lessons: %+v", extensions.Extensions)
	}

	verify := repositoryLesson("verify", "Verify checks with the repository gate", "api/AGENTS.md", "", "- Verify changes to `checks/` with the repository gate.", "Always verify changes to api/checks/verify.go with the repository gate.")
	tables := artifacts.LessonProposal{ID: "tables", Title: "Prefers table-driven tests", Scope: artifacts.ScopePersonal, Section: "style", Edit: artifacts.LessonEdit{Text: "I prefer table-driven tests."}, Evidence: []artifacts.LessonEvidence{{Quote: "Make these table-driven.", Conversation: "conv1", Turn: 9}}}
	first := publishLessons(t, s, ws.Id, "Feature", verify, tables)

	// Another workspace proposes the same lesson (reworded spacing, another folder), and another; then it is deleted, its artifacts kept.
	other, err := s.CreateCollection(ctx, &pb.CreateCollectionRequest{RequestKey: "other", Spec: &pb.CollectionSpec{Name: "Other", Members: []*pb.WorktreeSpec{{Name: "service", RepositoryId: "api"}}}})
	if err != nil {
		t.Fatal(err)
	}
	same := repositoryLesson("same", "Use the gate", "service/AGENTS.md", "", "-  Verify changes to `checks/`   with the repository gate.", "Use the gate.")
	docs := repositoryLesson("docs", "Document the gate", "service/AGENTS.md", "", "- The gate is `make check`.", "Where is the gate documented?")
	second := publishLessons(t, s, other.Collection.Id, "Other", same, docs)
	if _, err = s.DeleteWorkspace(ctx, &pb.DeleteWorkspaceRequest{CollectionId: other.Collection.Id, ConfirmName: "Other", DiscardChanges: true, StopSessions: true, KeepArtifacts: true}); err != nil {
		t.Fatal(err)
	}
	// A review that found nothing, and a prose report from before lessons.v1.
	nothing := publishLessons(t, s, ws.Id, "Quiet work")
	legacy := reportID("legacy")
	if _, err = s.Bench.Artifacts.PublishReview(ws.Id, legacy, "Compound Engineering · documentation review", "Add a rule to AGENTS.md.", "", artifacts.Source{Kind: "agent", TurnID: "completed"}); err != nil {
		t.Fatal(err)
	}

	inbox, err := s.ListLessons(ctx, &pb.ListLessonsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	keys := []string{}
	for _, p := range inbox.Proposals {
		keys = append(keys, p.Key)
		if p.Status != "pending" || len(p.Evidence) != 1 || p.Evidence[0].ConversationId != "conv1" || p.Evidence[0].Quote == "" {
			t.Fatalf("a proposal without its evidence or status: %+v", p)
		}
	}
	slices.Sort(keys)
	want := []string{other.Collection.Id + "/" + second + "/docs", other.Collection.Id + "/" + second + "/same", ws.Id + "/" + first + "/tables", ws.Id + "/" + first + "/verify"}
	slices.Sort(want)
	if !slices.Equal(keys, want) || inbox.Pending != 4 {
		t.Fatalf("inbox %v, pending %d; want %v", keys, inbox.Pending, want)
	}
	deleted := inboxItem(t, s, other.Collection.Id+"/"+second+"/docs")
	if !deleted.CollectionDeleted || deleted.CollectionName != "Other" || deleted.Path != "service/AGENTS.md" {
		t.Fatalf("the deleted workspace's lesson: %+v", deleted)
	}
	outcomes := map[string]string{}
	for _, r := range inbox.Reviews {
		outcomes[r.ArtifactId] = r.Outcome
	}
	if outcomes[nothing] != "no-lessons" || outcomes[legacy] != "legacy" {
		t.Fatalf("the reviews without proposals: %v", inbox.Reviews)
	}

	// Reject: remembered across reviews, workspaces and folders.
	key := ws.Id + "/" + first + "/verify"
	rejected, err := s.DecideLesson(ctx, &pb.DecideLessonRequest{Key: key, Decision: "reject"})
	if err != nil || rejected.Status != "rejected" {
		t.Fatal(rejected, err)
	}
	again := inboxItem(t, s, other.Collection.Id+"/"+second+"/same")
	if again.Status != "rejected" || !again.PreviouslyRejected {
		t.Fatalf("the same lesson is proposed again: %+v", again)
	}
	if inbox, _ = s.ListLessons(ctx, &pb.ListLessonsRequest{}); inbox.Pending != 2 {
		t.Fatalf("pending after a rejection: %d", inbox.Pending)
	}
	if _, err = s.ApplyLessons(ctx, &pb.ApplyLessonsRequest{Keys: []string{key}}); status.Code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "rejected") {
		t.Fatalf("a rejected lesson applied: %v", err)
	}
	// A review is told what the person rejected.
	started, err := s.StartLessonReview(ctx, &pb.StartLessonReviewRequest{CollectionId: ws.Id, SessionId: session})
	if err != nil {
		t.Fatal(err)
	}
	var reviewer *agenttest.Session
	select {
	case reviewer = <-a.opened:
	case <-time.After(3 * time.Second):
		t.Fatal("no review conversation")
	}
	brief := <-reviewer.Applied
	if !strings.Contains(brief.Text, "Lessons the person rejected") || !strings.Contains(brief.Text, "Verify checks with the repository gate") || !strings.Contains(brief.Text, "lazybox artifact template lessons") {
		t.Fatalf("the review is not told about the rejection:\n%s", brief.Text)
	}
	if brief.Origin == nil || brief.Origin.From != "Lessons" {
		t.Fatalf("the brief is not from Lessons: %+v", brief.Origin)
	}
	report, err := s.Bench.Artifacts.Get(ws.Id, started.Session.LessonReview.ArtifactId, 0)
	if err != nil || report.Format != "json" || !strings.HasPrefix(report.Title, "Lessons · ") || report.Versions[0].Schema != artifacts.LessonsSchema {
		t.Fatalf("the review's report is not a lessons.v1 report: %+v %v", report.Artifact, err)
	}

	// Edit: refused with its reason when invalid; kept as the lesson's edit.
	docsKey := other.Collection.Id + "/" + second + "/docs"
	if _, err = s.DecideLesson(ctx, &pb.DecideLessonRequest{Key: docsKey, Decision: "edit", Text: "  "}); status.Code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "edit.text") {
		t.Fatalf("an empty edit: %v", err)
	}
	changed, err := s.DecideLesson(ctx, &pb.DecideLessonRequest{Key: docsKey, Decision: "edit", Text: "- The gate is `make check-release`."})
	if err != nil || !changed.Edited || changed.Text != "- The gate is `make check-release`." || changed.Status != "pending" {
		t.Fatal(changed, err)
	}
	if _, err = s.DecideLesson(ctx, &pb.DecideLessonRequest{Key: docsKey, Decision: "maybe"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("an unknown decision: %v", err)
	}
	accepted, err := s.DecideLesson(ctx, &pb.DecideLessonRequest{Key: docsKey, Decision: "accept"})
	if err != nil || accepted.Status != "accepted" || accepted.Text != "- The gate is `make check-release`." {
		t.Fatal(accepted, err)
	}

	// Add to Know Me: the personal lesson joins the profile through the seam.
	tablesKey := ws.Id + "/" + first + "/tables"
	if _, err = s.AddLessonToKnowMe(ctx, &pb.AddLessonToKnowMeRequest{Key: tablesKey}); err == nil || !strings.Contains(err.Error(), "turn on Know Me first") {
		t.Fatalf("filed while Know Me is off: %v", err)
	}
	if _, err = s.AddLessonToKnowMe(ctx, &pb.AddLessonToKnowMeRequest{Key: docsKey}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("a repository lesson filed in the profile: %v", err)
	}
	approveWorkflow(t, s, "clone-me", power.GrantClone)
	filed, err := s.AddLessonToKnowMe(ctx, &pb.AddLessonToKnowMeRequest{Key: tablesKey})
	if err != nil || filed.Status != "applied" || filed.AppliedTo != "know-me" {
		t.Fatal(filed, err)
	}
	profile, err := s.GetCloneProfile(ctx, &pb.GetCloneProfileRequest{})
	if err != nil || profile.Style != "I prefer table-driven tests." {
		t.Fatalf("the profile: %v %v", profile, err)
	}
	// It is an item of Know Me, learned from the conversation its evidence quotes.
	if len(profile.Preferences) != 1 {
		t.Fatalf("Know Me's items: %v", profile.Preferences)
	}
	if item := profile.Preferences[0]; item.Section != "style" || item.Text != "I prefer table-driven tests." || item.Source != "learned" || item.ConversationId != "conv1" || item.CollectionId != ws.Id || item.AddedAtUnixMillis == 0 {
		t.Fatalf("the lesson's item and its origin: %v", item)
	}
	if _, err = s.AddLessonToKnowMe(ctx, &pb.AddLessonToKnowMeRequest{Key: tablesKey}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("filed twice: %v", err)
	}
}

// pushedPulls is the fake GitHub client of the PR loop tests that knows what
// was pushed: a branch's head is the local bare remote's.
type pushedPulls struct {
	github.PullRequests
	t      *testing.T
	fake   *githubtest.Server
	remote string
}

func (p pushedPulls) CreatePullRequest(ctx context.Context, token, fullName string, pr github.NewPullRequest) (github.PullRequestStatus, error) {
	p.fake.SetHead(fullName, pr.Head, runGit(p.t, p.remote, "rev-parse", "refs/heads/"+pr.Head))
	return p.PullRequests.CreatePullRequest(ctx, token, fullName, pr)
}

// Apply as PR: refused without GitHub (the edit can be copied); with it, a
// fresh workspace on lessons/<date> from the default branch gets a commit
// with the exact edits, pushed (to a local bare remote) and opened as a
// tracked pull request that cites the evidence. The person's checkout is
// untouched and the lessons are applied with the pull request's link.
func TestApplyLessonsOpensAPullRequestFromAFreshBranch(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	s, _ := collectionService(t)
	ctx := context.Background()
	home := s.Bench.Collections.Repositories()[0].Path
	remote := filepath.Join(t.TempDir(), "remote.git")
	runGit(t, home, "init", "--bare", "-b", "main", remote)
	runGit(t, home, "config", "user.name", "Fixture")
	runGit(t, home, "config", "user.email", "fixture@example.invalid")
	const agents = "# Agents\n\nRun make check before a push.\n"
	if err := os.WriteFile(filepath.Join(home, "AGENTS.md"), []byte(agents), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, home, "add", "AGENTS.md")
	runGit(t, home, "commit", "-m", "Add AGENTS.md")
	runGit(t, home, "remote", "add", "origin", remote)
	runGit(t, home, "push", "origin", "main")
	base := runGit(t, home, "rev-parse", "HEAD")
	approveWorkflow(t, s, "compound-engineering", power.GrantCompound)
	ws := createTestCollection(t, s)
	// The person's checkout has work of their own in progress: never touched.
	if err := os.WriteFile(filepath.Join(home, "AGENTS.md"), []byte(agents+"My unsaved note.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	homeStatus := runGit(t, home, "status", "--porcelain")
	report := publishLessons(t, s, ws.Id, "Feature",
		repositoryLesson("replace", "Run make check-release before a push", "api/AGENTS.md", "Run make check before a push.", "Run make check-release before a push.", "Use check-release, not check."),
		repositoryLesson("append", "Regenerate after proto edits", "api/AGENTS.md", "", "- After editing the proto, run `make generate`.", "You hand-edited pkg/gen again."),
		artifacts.LessonProposal{ID: "nested", Title: "Document the checks folder", Scope: artifacts.ScopeRepository, Target: &artifacts.LessonTarget{Path: "api/checks/AGENTS.md", New: true}, Edit: artifacts.LessonEdit{Text: "# Checks\n\nRun the narrow verifier first."}, Evidence: []artifacts.LessonEvidence{{Quote: "Run the narrow verifier first.", Conversation: "conv1", Turn: 12}}})
	keys := []string{ws.Id + "/" + report + "/replace", ws.Id + "/" + report + "/append", ws.Id + "/" + report + "/nested"}
	workspaces := len(s.Bench.Collections.List())

	// Without GitHub: refused, nothing made, the lessons still pending.
	if _, err := s.ApplyLessons(ctx, &pb.ApplyLessonsRequest{Keys: keys}); status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "GitHub isn't connected") || !strings.Contains(err.Error(), "copy the edit") {
		t.Fatalf("applied without GitHub: %v", err)
	}
	if inbox, _ := s.ListLessons(ctx, &pb.ListLessonsRequest{}); inbox.Pending != 3 || inbox.GithubConnected || len(s.Bench.Collections.List()) != workspaces {
		t.Fatalf("a refused apply changed something: %v", inbox)
	}

	// GitHub: origin names it; the repository's own insteadOf keeps every push on the local remote.
	runGit(t, home, "remote", "set-url", "origin", "https://github.com/team/api.git")
	runGit(t, home, "config", "url."+remote+".insteadOf", "https://github.com/team/api.git")
	s.Bench.GitHub.Close()
	store, err := githubconnection.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if s.Bench.GitHub, err = githubconnection.New(store, &fixtureGitHub{}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ConnectGitHubPersonalToken(ctx, &pb.ConnectGitHubPersonalTokenRequest{Token: "ghp_personal_fixture"}); err != nil {
		t.Fatal(err)
	}
	fake := githubtest.New(t, "ghp_personal_fixture")
	fake.Repos["team/api"] = "main"
	s.Bench.GitHubPulls = pushedPulls{PullRequests: github.NewAt(fake.URL), t: t, fake: fake, remote: remote}

	applied, err := s.ApplyLessons(ctx, &pb.ApplyLessonsRequest{Keys: keys})
	if err != nil {
		t.Fatal(err)
	}
	branch := "lessons/" + time.Now().Format("2006-01-02")
	if applied.Branch != branch || applied.PullRequestUrl != "https://github.com/team/api/pull/1" || applied.Repository != "team/api" || len(applied.Proposals) != 3 {
		t.Fatalf("applied: %+v", applied)
	}
	// The exact edits, in one commit on a branch from the default branch.
	if got := runGit(t, remote, "show", "refs/heads/"+branch+":AGENTS.md"); got+"\n" != "# Agents\n\nRun make check-release before a push.\n\n- After editing the proto, run `make generate`.\n" {
		t.Fatalf("AGENTS.md on the branch:\n%s", got)
	}
	if got := runGit(t, remote, "show", "refs/heads/"+branch+":checks/AGENTS.md"); got != "# Checks\n\nRun the narrow verifier first." {
		t.Fatalf("the new file on the branch:\n%q", got)
	}
	if parent := runGit(t, remote, "rev-parse", "refs/heads/"+branch+"^"); parent != base || runGit(t, remote, "rev-parse", "refs/heads/"+branch) != applied.Commit {
		t.Fatalf("the commit is not one commit on the default branch: parent %s, base %s", parent, base)
	}
	if subject := runGit(t, remote, "log", "-1", "--format=%s", "refs/heads/"+branch); subject != "docs(agents): apply 3 lessons from reviewed work" {
		t.Fatal(subject)
	}
	// The person's checkout: same branch, commit and changes.
	if runGit(t, home, "rev-parse", "HEAD") != base || runGit(t, home, "branch", "--show-current") != "main" || runGit(t, home, "status", "--porcelain") != homeStatus {
		t.Fatal("the person's checkout changed")
	}
	if text, _ := os.ReadFile(filepath.Join(home, "AGENTS.md")); string(text) != agents+"My unsaved note.\n" {
		t.Fatalf("the person's AGENTS.md changed:\n%s", text)
	}
	// The pull request cites the evidence; Lazybox tracks it, delivered by the lessons workspace.
	pr := fake.Pull("team/api", 1)
	if pr == nil || pr.Head != branch || !strings.Contains(pr.Body, "> You hand-edited pkg/gen again.") || !strings.Contains(pr.Body, "conversation `conv1`, turn 7") || !strings.Contains(pr.Body, "Lessons · Feature") {
		t.Fatalf("the pull request: %+v", pr)
	}
	if _, tracked := s.Bench.WorkItems().Item(workitems.GitHubRef("team/api", 1)); !tracked {
		t.Fatal("the pull request is not tracked")
	}
	lessons, err := s.Bench.Collections.Get(applied.CollectionId)
	if err != nil || lessons.ID == ws.Id || lessons.Members[0].Branch != branch {
		t.Fatalf("the lessons workspace: %+v %v", lessons, err)
	}
	inbox, err := s.ListLessons(ctx, &pb.ListLessonsRequest{})
	if err != nil || inbox.Pending != 0 || !inbox.GithubConnected {
		t.Fatal(inbox, err)
	}
	for _, p := range inbox.Proposals {
		if p.Status != "applied" || p.AppliedTo != "pull-request" || p.PullRequestUrl != applied.PullRequestUrl || p.PullRequestNumber != 1 || p.Branch != branch || p.AppliedCollectionId != applied.CollectionId {
			t.Fatalf("not applied with its pull request: %+v", p)
		}
	}
	if _, err = s.ApplyLessons(ctx, &pb.ApplyLessonsRequest{Keys: keys[:1]}); status.Code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "applied") {
		t.Fatalf("applied twice: %v", err)
	}
	// A later apply gets a branch of its own.
	again := publishLessons(t, s, ws.Id, "More", repositoryLesson("more", "One more", "api/AGENTS.md", "", "- One more rule.", "One more."))
	next, err := s.ApplyLessons(ctx, &pb.ApplyLessonsRequest{Keys: []string{ws.Id + "/" + again + "/more"}})
	if err != nil || next.Branch != branch+"-2" || next.PullRequestNumber != 2 || next.CollectionId == applied.CollectionId {
		t.Fatalf("a second apply: %+v %v", next, err)
	}

	// The review republishes "more" with other content: a new lesson, not the applied one.
	republished := artifacts.Lessons{Schema: artifacts.LessonsSchema, Outcome: artifacts.LessonsProposed, Summary: "Reviewed again.", Proposals: []artifacts.LessonProposal{repositoryLesson("more", "Something else", "api/AGENTS.md", "", "- Something else entirely.", "Something else.")}}
	if _, err := s.Bench.Artifacts.PublishLessons(ws.Id, again, "Lessons · More", republished, artifacts.Source{Kind: "agent", SessionID: "reviewer", TurnID: "again"}); err != nil {
		t.Fatal(err)
	}
	if p := inboxItem(t, s, ws.Id+"/"+again+"/more"); p.Status != "pending" || p.PullRequestUrl != "" {
		t.Fatalf("a decision followed the id to other content: %+v", p)
	}

	// Origin already has the next branch name (pushed elsewhere): Apply takes
	// the one after, and a quote that may hold a secret stays out of the
	// pull request.
	runGit(t, home, "push", "origin", base+":refs/heads/"+branch+"-3")
	secret := publishLessons(t, s, ws.Id, "Secret", repositoryLesson("secret", "Use the staging token", "api/AGENTS.md", "", "- Ask for the staging token.", "The staging password is hunter2-staging\nAsk first next time."))
	third, err := s.ApplyLessons(ctx, &pb.ApplyLessonsRequest{Keys: []string{ws.Id + "/" + secret + "/secret"}})
	if err != nil || third.Branch != branch+"-4" {
		t.Fatalf("an apply onto a branch origin has: %+v %v", third, err)
	}
	if pr := fake.Pull("team/api", int(third.PullRequestNumber)); pr == nil || strings.Contains(pr.Body, "hunter2") || !strings.Contains(pr.Body, "> [line withheld: it may hold a secret]") || !strings.Contains(pr.Body, "> Ask first next time.") {
		t.Fatalf("the pull request shows a possible secret: %+v", pr)
	}
}
