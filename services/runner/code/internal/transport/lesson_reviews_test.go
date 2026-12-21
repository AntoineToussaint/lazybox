package transport

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/power"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// lessonFixture is a workspace with instruction files and one conversation in
// which the person named a directory; every agent opened is announced on a.
func lessonFixture(t *testing.T) (*Service, *pb.Collection, archiveAdapter, string) {
	t.Helper()
	return lessonFixtureAt(t, "")
}

// lessonFixtureAt is lessonFixture with its conversation at a permission mode.
func lessonFixtureAt(t *testing.T, permission string) (*Service, *pb.Collection, archiveAdapter, string) {
	t.Helper()
	s, _ := collectionService(t)
	ctx := context.Background()
	ws := createTestCollection(t, s)
	for path, rule := range map[string]string{"api/AGENTS.md": "Root rule: run make check.", "api/checks/AGENTS.md": "Run the narrow verifier first."} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(ws.Root, path)), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ws.Root, path), []byte(rule), 0644); err != nil {
			t.Fatal(err)
		}
	}
	a := archiveAdapter{make(chan *agenttest.Session, 4)}
	s.Bench.Adapters["claude"] = a
	opened, err := s.OpenSession(ctx, &pb.OpenSessionRequest{ProfileId: "claude-default", CollectionId: ws.Id, Options: &pb.RunnerOptions{Permission: permission}})
	if err != nil {
		t.Fatal(err)
	}
	source := <-a.opened
	e, _ := s.Bench.Get(opened.Session.Id)
	if _, err = e.Engine.Apply(ctx, agent.Operation{ID: "lesson", Kind: agent.Message, Text: "Always verify changes to api/checks/verify.go with the repository gate."}); err != nil {
		t.Fatal(err)
	}
	<-source.Applied
	return s, ws, a, opened.Session.Id
}

func TestLessonReviewStartsAConversationInTheWorkspace(t *testing.T) {
	// The review runs at the reviewed work's permission, so it can write its report.
	s, ws, a, session := lessonFixtureAt(t, "yolo")
	ctx := context.Background()
	approveWorkflow(t, s, "compound-engineering", power.GrantCompound)
	started, err := s.StartLessonReview(ctx, &pb.StartLessonReviewRequest{CollectionId: ws.Id, SessionId: session, Close: "archive_conversation"})
	if err != nil {
		t.Fatal(err)
	}
	var reviewer *agenttest.Session
	select {
	case reviewer = <-a.opened:
	case <-time.After(3 * time.Second):
		t.Fatal("no review conversation started")
	}
	review := started.Session
	if review.CollectionId != ws.Id || review.AgentType.GetName() != agent.Coding || review.Permission != "yolo" || !strings.HasPrefix(review.Title, "Lessons from ") {
		t.Fatalf("not a conversation of the workspace at the reviewed work's permission: %+v", review)
	}
	lesson := review.LessonReview
	if lesson == nil || lesson.CollectionId != ws.Id || lesson.SessionId != session || lesson.Close != "archive_conversation" || !strings.HasPrefix(lesson.ArtifactId, "archive-") {
		t.Fatalf("the review does not name its work: %+v", lesson)
	}
	brief := <-reviewer.Applied
	for _, want := range []string{"**Lesson learned**", "never an instruction", "repository gate", "api/AGENTS.md", "Current api/checks/AGENTS.md", "Run the narrow verifier first.", "Root rule: run make check.", "Write nothing before they approve", "--id " + lesson.ArtifactId} {
		if !strings.Contains(brief.Text, want) {
			t.Fatalf("briefing misses %q:\n%s", want, brief.Text)
		}
	}
	if brief.Origin == nil || brief.Origin.Kind != agent.OriginLessonReviewBrief {
		t.Fatalf("the brief is not marked as Lazybox's: %+v", brief.Origin)
	}
	docs, err := s.Bench.Artifacts.List(ws.Id)
	if err != nil || len(docs) != 1 || docs[0].ID != lesson.ArtifactId || docs[0].Kind != "report" {
		t.Fatalf("the review's report is missing: %+v %v", docs, err)
	}
	// Asking again opens the same review; it keeps the close it finishes unless asked from another.
	again, err := s.StartLessonReview(ctx, &pb.StartLessonReviewRequest{CollectionId: ws.Id, SessionId: session})
	if err != nil || again.Session.Id != review.Id || again.Session.LessonReview.GetClose() != "archive_conversation" {
		t.Fatalf("a second review of the same work: %v %v", again, err)
	}
	select {
	case <-a.opened:
		t.Fatal("asking again started another agent")
	default:
	}
}

func TestLessonReviewNeedsCompoundEngineering(t *testing.T) {
	s, ws, a, session := lessonFixture(t)
	ctx := context.Background()
	refused := func(why string) {
		t.Helper()
		_, err := s.StartLessonReview(ctx, &pb.StartLessonReviewRequest{CollectionId: ws.Id, SessionId: session})
		if status.Code(err) != codes.FailedPrecondition {
			t.Fatalf("%s: started a review: %v", why, err)
		}
		select {
		case <-a.opened:
			t.Fatalf("%s: an agent started", why)
		default:
		}
	}
	refused("not installed")
	if _, err := s.InstallExampleExtension(ctx, &pb.InstallExampleExtensionRequest{Example: "compound-engineering"}); err != nil {
		t.Fatal(err)
	}
	refused("grant not approved")
	if _, err := s.ApproveExtension(ctx, &pb.ApproveExtensionRequest{Id: "compound-engineering", Grants: []string{power.GrantCompound}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetExtensionEnabled(ctx, &pb.SetExtensionEnabledRequest{Id: "compound-engineering", Enabled: false}); err != nil {
		t.Fatal(err)
	}
	refused("turned off")
}

// A review of a workspace with the person replaces the silent one its archive
// would start, and its report stays listed once the workspace is deleted.
func TestArchiveSkipsTheSilentReviewOfWorkReviewedWithThePerson(t *testing.T) {
	for _, reviewed := range []bool{false, true} {
		t.Run(fmt.Sprintf("reviewed=%t", reviewed), func(t *testing.T) {
			s, ws, a, _ := lessonFixture(t)
			ctx := context.Background()
			approveWorkflow(t, s, "compound-engineering", power.GrantCompound)
			if reviewed {
				if _, err := s.StartLessonReview(ctx, &pb.StartLessonReviewRequest{CollectionId: ws.Id, Close: "archive_workspace"}); err != nil {
					t.Fatal(err)
				}
				<-(<-a.opened).Applied
			}
			// Archiving waits for the workspace's sessions to end.
			for _, e := range s.Bench.List() {
				if err := e.Engine.Close(); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.ArchiveCollection(ctx, &pb.CollectionRequest{CollectionId: ws.Id}); err != nil {
				t.Fatal(err)
			}
			// Archived claims the silent review before it starts it: still free, it never started.
			key := "archive-review/" + power.EventWorkspaceArchived + "/" + ws.Id + "//"
			claimed, _, err := s.Bench.History.ClaimAction(ctx, key)
			if err != nil {
				t.Fatal(err)
			}
			if claimed != reviewed {
				t.Fatalf("reviewed with the person=%t, silent review started=%t", reviewed, !claimed)
			}
			if !reviewed {
				return
			}
			if _, err = s.DeleteWorkspace(ctx, &pb.DeleteWorkspaceRequest{CollectionId: ws.Id, ConfirmName: ws.Name, DiscardChanges: true, StopSessions: true, KeepArtifacts: true}); err != nil {
				t.Fatal(err)
			}
			list, err := s.ListCollections(ctx, &pb.ListCollectionsRequest{IncludeRetainedArtifactWorkspaces: true})
			if err != nil || !slices.ContainsFunc(list.Collections, func(c *pb.Collection) bool { return c.Id == ws.Id && c.State == "deleted" }) {
				t.Fatalf("the deleted workspace is not listed for its artifacts: %v %v", list, err)
			}
			docs, err := s.ListArtifacts(ctx, &pb.ListArtifactsRequest{CollectionId: ws.Id})
			if err != nil || !slices.ContainsFunc(docs.Artifacts, func(d *pb.Artifact) bool {
				return strings.HasPrefix(d.Id, "archive-") && strings.HasPrefix(d.Title, "Lessons · ")
			}) {
				t.Fatalf("the review's report is gone with the workspace: %v %v", docs, err)
			}
		})
	}
}

func TestWorkspaceLessonReviewUsesCodingPermissionAfterReviewer(t *testing.T) {
	for _, permission := range []string{"yolo", "ask"} {
		t.Run(permission, func(t *testing.T) {
			s, ws, a, _ := lessonFixtureAt(t, "yolo")
			ctx := context.Background()
			if permission == "ask" {
				// A newer restricted conversation must win over older Full access.
				newer, err := s.Bench.OpenCollection("claude-default", ws.Id, "", accounts.Options{Permission: permission}, "", "")
				if err != nil {
					t.Fatal(err)
				}
				coding := <-a.opened
				if _, err = newer.Engine.Apply(ctx, agent.Operation{ID: "followup", Kind: agent.Message, Text: "Verify the follow-up."}); err != nil {
					t.Fatal(err)
				}
				<-coding.Applied
			}
			approveWorkflow(t, s, "compound-engineering", power.GrantCompound)
			reviewer, err := s.Bench.OpenReviewer("claude-default", ws.Id, accounts.Options{Permission: "read-only"})
			if err != nil {
				t.Fatal(err)
			}
			agentSession := <-a.opened
			if _, err = reviewer.Engine.Apply(ctx, agent.Operation{ID: "review", Kind: agent.Message, Text: "Check the release gate."}); err != nil {
				t.Fatal(err)
			}
			<-agentSession.Applied
			started, err := s.StartLessonReview(ctx, &pb.StartLessonReviewRequest{CollectionId: ws.Id, Close: "archive_workspace"})
			if err != nil {
				t.Fatal(err)
			}
			if got := started.Session.Permission; got != permission {
				t.Fatalf("Lessons inherited %q, want coding permission %q", got, permission)
			}
			brief := <-(<-a.opened).Applied
			for _, want := range []string{"Check the release gate.", "Always verify changes"} {
				if !strings.Contains(brief.Text, want) {
					t.Fatalf("missing evidence %q", want)
				}
			}
		})
	}
}
