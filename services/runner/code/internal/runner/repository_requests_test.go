package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
)

func (s *repositoryRequests) waitingFor(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.waiting[id]
}

func gitRepository(t *testing.T) string {
	t.Helper()
	path := t.TempDir()
	for _, args := range [][]string{{"init", "-b", "main"}, {"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "initial"}} {
		if out, err := exec.Command("git", append([]string{"-C", path}, args...)...).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	return path
}

// requestFixture: a workspace holding "api", an agent working in it, and
// "module-directory" and "tools" in the catalog but not in the workspace.
type requestFixture struct {
	b         *Bench
	fake      *agenttest.Adapter
	workspace collections.Collection
	agent     *Execution
	module    string // module-directory's catalog identity
	tools     string
}

func newRequestFixture(t *testing.T) *requestFixture {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	b, err := New(Config{State: t.TempDir(), OutputFallbackRoot: t.TempDir(), WorktreeRoot: t.TempDir(), Repositories: []collections.Repository{
		{ID: "api", Path: gitRepository(t)}, {ID: "module", Name: "module-directory", Path: gitRepository(t)}, {ID: "tools", Name: "tools", Path: gitRepository(t)}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	b.repositoryRequests.grace = 20 * time.Millisecond
	fake := &agenttest.Adapter{LivePermission: true}
	b.Adapters["claude"] = fake
	ws, err := b.Collections.Create(context.Background(), "requests", collections.Spec{Name: "Parser", Members: []collections.MemberSpec{{Name: "api", RepositoryID: "api", Branch: "feature/parser"}}})
	if err != nil {
		t.Fatal(err)
	}
	e, err := b.OpenCollection("claude-default", ws.ID, "", accounts.Options{}, "direct", "")
	if err != nil {
		t.Fatal(err)
	}
	return &requestFixture{b: b, fake: fake, workspace: ws, agent: e, module: b.Collections.RepositoryIdentity("module"), tools: b.Collections.RepositoryIdentity("tools")}
}

func (f *requestFixture) ask(t *testing.T, query, reason string) RepositoryRequest {
	t.Helper()
	r, err := f.b.RequestRepository(context.Background(), f.agent.ID, query, reason)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (f *requestFixture) add(t *testing.T, request string, identities ...string) collections.Collection {
	t.Helper()
	ws, err := f.b.AddRequestedRepositories(context.Background(), "answer-"+request, f.workspace.ID, request, identities, nil, func(string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	return ws
}

// noMessage asserts nothing was sent to the agent within the note's grace.
func (f *requestFixture) noMessage(t *testing.T) {
	t.Helper()
	select {
	case op := <-f.fake.Session.Applied:
		t.Fatalf("the agent was sent %+v", op)
	case <-time.After(10 * f.b.repositoryRequests.grace):
	}
}

func (f *requestFixture) message(t *testing.T) string {
	t.Helper()
	select {
	case op := <-f.fake.Session.Applied:
		if op.Kind != agent.Message {
			t.Fatalf("unexpected operation %+v", op)
		}
		return op.Text
	case <-time.After(5 * time.Second):
		t.Fatal("the agent was not told")
	}
	return ""
}

func TestRepositoryRequestIsAddedWhileTheAgentWaits(t *testing.T) {
	f := newRequestFixture(t)
	r := f.ask(t, "module_directory", "the parser imports its tokenizer")
	top, ok := r.Match()
	if r.State != RequestPending || !ok || top.Identity != f.module || top.Name != "module-directory" || r.Reason != "the parser imports its tokenizer" {
		t.Fatalf("%+v", r)
	}
	if r.Branch != "feature/parser" || r.Workspace != f.workspace.ID || r.Conversation != conversationOf(f.agent) || !strings.HasPrefix(r.ID, "repo-") {
		t.Fatalf("request not scoped to the asking conversation and its workspace's branch: %+v", r)
	}
	// Asking again for the same repository is the same request.
	if again := f.ask(t, "module-directory", "again"); again.ID != r.ID {
		t.Fatal("a repeated request was recorded twice", again)
	}
	if pending := f.b.PendingRepositoryRequests(f.agent); len(pending) != 1 || pending[0].ID != r.ID {
		t.Fatalf("not waiting in the conversation: %+v", pending)
	}
	// Nothing was added by asking.
	if ws, _ := f.b.Collections.Get(f.workspace.ID); len(ws.Members) != 1 {
		t.Fatal("a request added a repository", ws.Members)
	}

	answered := make(chan RepositoryRequest, 1)
	go func() {
		got, err := f.b.WaitRepositoryRequest(context.Background(), r.ID, 20*time.Second)
		if err != nil {
			t.Error(err)
		}
		answered <- got
	}()
	for f.b.repositoryRequests.waitingFor(r.ID) == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	ws := f.add(t, r.ID, f.module)
	got := <-answered
	if got.State != RequestAdded || len(got.Added) != 1 || got.Added[0].Name != "module-directory" || got.Added[0].Branch != "feature/parser" || !got.Told {
		t.Fatalf("the waiting agent did not get the new worktree: %+v", got)
	}
	if info, err := os.Stat(got.Added[0].Path); err != nil || !info.IsDir() || got.Added[0].Path != ws.Members[1].Path {
		t.Fatal("added worktree missing", got.Added[0].Path, err)
	}
	// The agent had its answer from the wait: no note on top of it.
	f.noMessage(t)
	if pending := f.b.PendingRepositoryRequests(f.agent); len(pending) != 0 {
		t.Fatal("answered request still waiting", pending)
	}
	// Adding again (a retried click) changes nothing.
	if again := f.add(t, r.ID, f.module); len(again.Members) != 2 {
		t.Fatal("a retry added another worktree", again.Members)
	}
	// Now it is in the workspace: asking for it says where it is.
	already := f.ask(t, "module-directory", "")
	if !already.Already || already.State != RequestAdded || already.ID != "" || already.Added[0].Path != got.Added[0].Path {
		t.Fatalf("%+v", already)
	}
	_, members, requests, err := f.b.WorkspaceRepositories(f.workspace.ID)
	if err != nil || len(members) != 2 || members[1].Identity != f.module || len(requests) != 0 {
		t.Fatal(members, requests, err)
	}
}

func TestDeclinedRequestIsSentToAnAgentThatNoLongerWaits(t *testing.T) {
	f := newRequestFixture(t)
	r := f.ask(t, "tools", "")
	if r, err := f.b.WaitRepositoryRequest(context.Background(), r.ID, 50*time.Millisecond); err != nil || r.State != RequestPending {
		t.Fatal("an unanswered wait must time out pending", r, err)
	}
	declined, err := f.b.DeclineRepositoryRequest(r.ID, "use the vendored copy instead")
	if err != nil || declined.State != RequestDeclined || declined.DeclineReason != "use the vendored copy instead" {
		t.Fatal(declined, err)
	}
	note := f.message(t)
	if !strings.Contains(note, "declined") || !strings.Contains(note, "use the vendored copy instead") || !strings.Contains(note, "tools") {
		t.Fatalf("note: %q", note)
	}
	// A later wait still reads the answer, and nothing is sent twice.
	if got, err := f.b.WaitRepositoryRequest(context.Background(), r.ID, time.Second); err != nil || got.State != RequestDeclined || !got.Told {
		t.Fatal(got, err)
	}
	f.noMessage(t)
	if _, err = f.b.DeclineRepositoryRequest(r.ID, ""); err == nil {
		t.Fatal("a request was answered twice")
	}
	if _, err = f.b.AddRequestedRepositories(context.Background(), "late", f.workspace.ID, r.ID, []string{f.tools}, nil, func(string, string) error { return nil }); err == nil {
		t.Fatal("a declined request was added")
	}
}

func TestAddedRequestIsSentToAnAgentThatNoLongerWaits(t *testing.T) {
	f := newRequestFixture(t)
	r := f.ask(t, "tools", "")
	// The person adds it from Workspace → Add repositories, not the card.
	if _, err := f.b.PrepareWorkspace(context.Background(), "dialog", f.workspace.ID, "", "", []string{f.tools}, func(string, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	got, err := f.b.GetRepositoryRequest(r.ID)
	if err != nil || got.State != RequestAdded || got.Added[0].Name != "tools" {
		t.Fatal(got, err)
	}
	note := f.message(t)
	if !strings.Contains(note, "added") || !strings.Contains(note, got.Added[0].Path) || !strings.Contains(note, "feature/parser") {
		t.Fatalf("note: %q", note)
	}
}

func TestChoosingAnotherRepositoryAnswersTheRequest(t *testing.T) {
	f := newRequestFixture(t)
	r := f.ask(t, "modul", "")
	f.add(t, r.ID, f.tools)
	got, err := f.b.GetRepositoryRequest(r.ID)
	if err != nil || got.State != RequestAdded || len(got.Added) != 1 || got.Added[0].Name != "tools" {
		t.Fatal(got, err)
	}
	// A request is answered only in its own workspace.
	other, err := f.b.Collections.Create(context.Background(), "other", collections.Spec{Name: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	next := f.ask(t, "module-directory", "")
	if _, err = f.b.AddRequestedRepositories(context.Background(), "cross", other.ID, next.ID, []string{f.module}, nil, func(string, string) error { return nil }); !errors.Is(err, ErrInvalidRepositoryRequest) {
		t.Fatal("a request was answered in another workspace", err)
	}
}

func TestRepositoryRequestExpiresAndIsRateLimited(t *testing.T) {
	f := newRequestFixture(t)
	s := f.b.repositoryRequests
	r := f.ask(t, "tools", "")
	now := time.Now()
	s.now = func() time.Time { return now.Add(repositoryRequestTTL + time.Minute) }
	if got, err := f.b.GetRepositoryRequest(r.ID); err != nil || got.State != RequestExpired {
		t.Fatal(got, err)
	}
	if len(f.b.PendingRepositoryRequests(f.agent)) != 0 {
		t.Fatal("an expired request still waits")
	}
	if _, err := f.b.DeclineRepositoryRequest(r.ID, ""); err == nil {
		t.Fatal("an expired request was answered")
	}
	f.noMessage(t)
	s.now = time.Now

	// At most three waiting at once in a conversation…
	var asked []RepositoryRequest
	for i := range 3 {
		asked = append(asked, f.ask(t, "unknown-"+string(rune('a'+i)), ""))
	}
	if _, err := f.b.RequestRepository(context.Background(), f.agent.ID, "unknown-z", ""); !errors.Is(err, ErrRepositoryRequestLimit) {
		t.Fatal("a fourth waiting request was accepted", err)
	}
	// …and ten an hour.
	for _, r := range asked {
		if _, err := f.b.DeclineRepositoryRequest(r.ID, ""); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 6 {
		r := f.ask(t, "more-"+string(rune('a'+i)), "")
		if _, err := f.b.DeclineRepositoryRequest(r.ID, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.b.RequestRepository(context.Background(), f.agent.ID, "one-too-many", ""); !errors.Is(err, ErrRepositoryRequestLimit) {
		t.Fatal("an eleventh request in an hour was accepted", err)
	}
}

func TestRepositoryRequestValidationAndPersistence(t *testing.T) {
	f := newRequestFixture(t)
	for _, bad := range []struct{ query, reason string }{{"", ""}, {"two\nlines", ""}, {strings.Repeat("x", 600), ""}, {"tools", "bell\a"}, {"tools", strings.Repeat("y", 1200)}} {
		if _, err := f.b.RequestRepository(context.Background(), f.agent.ID, bad.query, bad.reason); !errors.Is(err, ErrInvalidRepositoryRequest) {
			t.Errorf("%q/%q accepted: %v", bad.query, bad.reason, err)
		}
	}
	if _, err := f.b.RequestRepository(context.Background(), "missing", "tools", ""); err == nil {
		t.Fatal("an unknown execution asked")
	}
	// A git folder the catalog does not know is offered as itself.
	folder := gitRepository(t)
	inside := filepath.Join(folder, "pkg")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	r := f.ask(t, inside, "vendored fork")
	if top, ok := r.Match(); !ok || top.Source != "folder" || top.LocalPath != folder || top.Identity != "" {
		t.Fatalf("%+v", r.Candidates)
	}
	// A plain folder (no Git) is offered too, marked so adding it makes it a
	// repository first; it used to be dropped silently.
	plain := t.TempDir()
	if err := os.WriteFile(filepath.Join(plain, "notes.md"), []byte("notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	canonical, _ := filepath.EvalSymlinks(plain)
	if top, ok := f.ask(t, plain, "a plain folder").Match(); !ok || top.Source != "folder" || top.LocalPath != canonical || !top.PlainFolder || top.Name != filepath.Base(canonical) {
		t.Fatalf("plain folder not offered: %+v", top)
	}
	if _, err := os.Stat(filepath.Join(plain, ".git")); err == nil {
		t.Fatal("asking made the folder a repository; only the person's Add may")
	}
	// Requests outlive the Runner.
	reopened, err := openRepositoryRequests(f.b.repositoryRequests.path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.items[r.ID]; got == nil || got.State != RequestPending || got.Reason != "vendored fork" || got.Conversation != conversationOf(f.agent) {
		t.Fatalf("%+v", got)
	}
}

// A saved member is only a plan until its worktree is ready. The next card
// may ask for this same repository or for a different one.
func TestRepositoryRequestRecoversUnfinishedCheckout(t *testing.T) {
	for _, same := range []bool{false, true} {
		t.Run(fmt.Sprintf("same-repository=%v", same), func(t *testing.T) {
			f := newRequestFixture(t)
			ctx := context.Background()
			source, ok := f.b.Collections.Repository("module")
			if !ok {
				t.Fatal("fixture repository missing")
			}
			if err := os.Mkdir(filepath.Join(source.Path, ".lazybox"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(source.Path, ".lazybox", "workspace.yaml"), []byte("setup: echo tested\n"), 0600); err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{{"add", ".lazybox"}, {"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-m", "add setup"}} {
				if b, err := exec.Command("git", append([]string{"-C", source.Path}, args...)...).CombinedOutput(); err != nil {
					t.Fatal(string(b), err)
				}
			}
			r := f.ask(t, "module-directory", "")
			checkout := filepath.Join(f.workspace.Root, "module-directory")
			if err := os.WriteFile(checkout, []byte("existing file"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := f.b.AddRequestedRepositories(ctx, "original-key", f.workspace.ID, r.ID, []string{f.module}, nil, func(string, string) error { return nil }); err == nil {
				t.Fatal("wanted a failed addition")
			}
			if got, err := f.b.GetRepositoryRequest(r.ID); err != nil || got.State != RequestPending {
				t.Fatalf("premature answer: %+v %v", got, err)
			}
			if again := f.ask(t, "module-directory", ""); again.State != RequestPending || again.ID != r.ID {
				t.Fatalf("planned worktree reported present: %+v", again)
			}
			_, members, _, err := f.b.WorkspaceRepositories(f.workspace.ID)
			if err != nil || len(members) != 2 || members[1].Ready {
				t.Fatalf("planned member: %+v %v", members, err)
			}
			if err := os.Remove(checkout); err != nil {
				t.Fatal(err)
			}
			// The unrelated old member's checkout disappeared before the retry.
			if err := os.Rename(f.workspace.Members[0].Path, filepath.Join(t.TempDir(), "old-worktree")); err != nil {
				t.Fatal(err)
			}
			selected, which := r, f.module
			if !same {
				selected = f.ask(t, "tools", "")
				which = f.tools
			}
			var progress []string
			c, err := f.b.AddRequestedRepositories(ctx, "new-key", f.workspace.ID, selected.ID, []string{which}, nil, func(_ string, msg string) error { progress = append(progress, msg); return nil })
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.Join(progress, "\n"), "module-directory has workspace scripts to review") {
				t.Fatalf("resumed member skipped setup: %v", progress)
			}
			got, err := f.b.GetRepositoryRequest(r.ID)
			if err != nil || got.State != RequestAdded || len(got.Added) != 1 || got.Added[0].Path != checkout || !got.Added[0].Ready {
				t.Fatalf("receipt: %+v %v", got, err)
			}
			if got, err := f.b.GetRepositoryRequest(selected.ID); err != nil || len(got.Added) != 1 || got.Added[0].Identity != which {
				t.Fatalf("wrong request receipt: %+v %v", got, err)
			}
			expected := 3
			if same {
				expected = 2
			}
			if len(c.Members) != expected {
				t.Fatalf("unexpected worktrees: %+v", c.Members)
			}
			if branch, err := exec.Command("git", "-C", checkout, "branch", "--show-current").Output(); err != nil || strings.TrimSpace(string(branch)) != "feature/parser" {
				t.Fatalf("checkout branch %q: %v", branch, err)
			}
			if same {
				if err := os.Rename(checkout, filepath.Join(t.TempDir(), "moved-checkout")); err != nil {
					t.Fatal(err)
				}
				if _, err := f.b.AddRequestedRepositories(ctx, "new-key", f.workspace.ID, selected.ID, []string{which}, nil, func(string, string) error { return nil }); err == nil {
					t.Fatal("replayed click claimed a missing checkout")
				}
			}
			if missing := f.ask(t, "api", ""); missing.State != RequestPending {
				t.Fatalf("missing checkout reported present: %+v", missing)
			}
		})
	}
}

func TestRepositoryRequestRestoresLegacyPrematureAnswer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "requests.json")
	saved := RepositoryRequest{ID: "early", State: RequestAdded, Told: true, ExpiresAt: time.Now().Add(time.Hour), ResolvedAt: time.Now(), Added: []WorkspaceRepository{{Name: "planned", Ready: false}}}
	data, err := json.Marshal([]RepositoryRequest{saved})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := openRepositoryRequests(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.get(saved.ID)
	if err != nil || got.State != RequestPending || len(got.Added) != 0 || got.Told || !got.ResolvedAt.IsZero() {
		t.Fatalf("premature answer persisted: %+v %v", got, err)
	}
}

func TestRepositoryRequestProtectsPersonalFolders(t *testing.T) {
	f := newRequestFixture(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	project := filepath.Join(home, "Desktop", "project")
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(home, "alias")
	if err := os.Symlink(filepath.Dir(project), alias); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"~/Desktop", alias, home, "~/Downloads", "~/Documents"} {
		_, err := f.b.RequestRepository(t.Context(), f.agent.ID, path, "deliver a file")
		if !errors.Is(err, ErrInvalidRepositoryRequest) || !strings.Contains(err.Error(), "copy") {
			t.Errorf("expected file delivery guidance for %s, got %v", path, err)
		}
	}
	if top, ok := f.ask(t, project, "work on project").Match(); !ok || !top.PlainFolder {
		t.Fatalf("project inside Desktop should still be offered: %+v", top)
	}
}

func TestRepositoryAdditionsWakeIdleAgentOnce(t *testing.T) {
	f := newRequestFixture(t)
	f.b.repositoryRequests.grace = 100 * time.Millisecond
	a, b := f.ask(t, "tools", ""), f.ask(t, "module", "")
	if _, err := f.b.PrepareWorkspace(context.Background(), "dialog", f.workspace.ID, "", "", []string{f.tools, f.module}, func(string, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	note := f.message(t)
	for _, id := range []string{a.ID, b.ID} {
		got, err := f.b.GetRepositoryRequest(id)
		if err != nil || !got.Told || len(got.Added) != 1 || strings.Count(note, got.Added[0].Path) != 1 {
			t.Fatalf("request %+v (%v), note %q", got, err, note)
		}
	}
	f.fake.Session.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	f.noMessage(t)
}

func TestRepositoryNoteGroupStopsAtDecline(t *testing.T) {
	s := &repositoryRequests{items: map[string]*RepositoryRequest{}, grace: time.Second}
	at := time.Now()
	for i, id := range []string{"first", "second", "declined", "last"} {
		r := &RepositoryRequest{ID: id, State: RequestAdded, Session: "agent", ResolvedAt: at.Add(time.Duration(i) * time.Millisecond)}
		if id == "declined" {
			r.State = RequestDeclined
		}
		s.items[id] = r
	}
	for _, id := range []string{"first", "second"} {
		if group := s.noteGroupLocked(s.items[id]); len(group) != 2 || group[0].ID != "first" || group[1].ID != "second" {
			t.Fatalf("%s grouped across decline: %d items", id, len(group))
		}
	}
	s.items["declined"].Told = true
	if group := s.noteGroupLocked(s.items["last"]); len(group) != 1 || group[0].ID != "last" {
		t.Fatal("later request absorbed earlier additions")
	}
}

func TestFullAccessRepositorySelection(t *testing.T) {
	f := newRequestFixture(t)
	f.agent.activity.Lock()
	f.agent.Options.Permission = "yolo"
	f.agent.activity.Unlock()
	path := gitRepository(t)
	r := f.ask(t, path, "local project")
	if r.State != RequestAdded || len(r.Added) != 1 || !r.Added[0].Ready || r.Added[0].Path == path || r.Added[0].Branch != f.workspace.Branch() {
		t.Fatalf("local project: %+v", r)
	}
	for _, query := range []string{"module-directroy", t.TempDir(), "not-a-match"} {
		if r := f.ask(t, query, "needs a decision"); r.State != RequestPending {
			t.Fatalf("unexpected direct addition: %+v", r)
		}
	}
	if directRepository([]RepositoryCandidate{{Name: "a/api", Score: 90}, {Name: "b/api", Score: 90}}) {
		t.Fatal("a tied name needs a choice")
	}
}

func TestRepositoryPermissionChange(t *testing.T) {
	f := newRequestFixture(t)
	pending := f.ask(t, "tools", "build")
	if pending.State != RequestPending {
		t.Fatal(pending)
	}
	if _, err := f.b.SetPermission(t.Context(), f.agent, "allow-tools", "yolo", ""); err != nil {
		t.Fatal(err)
	}
	got, err := f.b.WaitRepositoryRequest(t.Context(), pending.ID, 0)
	if err != nil || got.State != RequestAdded || len(got.Added) != 1 || got.Added[0].Identity != f.tools {
		t.Fatalf("waiting after Full Access: %+v, %v", got, err)
	}
	if _, err := f.b.SetPermission(t.Context(), f.agent, "ask-again", "ask", ""); err != nil {
		t.Fatal(err)
	}
	if r := f.ask(t, "module-directory", "parser"); r.State != RequestPending {
		t.Fatal(r)
	}
}
