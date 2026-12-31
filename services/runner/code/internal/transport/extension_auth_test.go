package transport

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/power"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

// installExtension writes an extension folder and approves what it asks for.
func installExtension(t *testing.T, f *powerFixture, id, manifest string) *pb.ExtensionPanelSession {
	t.Helper()
	folder := filepath.Join(f.service.Bench.Extensions().Dir(), id)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"extension.yaml": manifest, "index.html": "<!doctype html>"} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	list, err := f.client.ListExtensions(f.owner(t), &pb.ListExtensionsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	var ext *pb.Extension
	for _, e := range list.Extensions {
		if e.Id == id {
			ext = e
		}
	}
	if ext == nil || ext.State != "new" {
		t.Fatalf("listed %+v", list.Extensions)
	}
	// A panel of an extension no one approved does not open.
	if _, err := f.client.OpenExtensionPanel(f.owner(t), &pb.OpenExtensionPanelRequest{Id: id}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("opened unapproved: %v", err)
	}
	if _, err := f.client.ApproveExtension(f.owner(t), &pb.ApproveExtensionRequest{Id: id, Grants: ext.Grants, Hosts: ext.Hosts}); err != nil {
		t.Fatal(err)
	}
	session, err := f.client.OpenExtensionPanel(f.owner(t), &pb.OpenExtensionPanelRequest{Id: id, Origin: "http://127.0.0.1:5173"})
	if err != nil {
		t.Fatal(err)
	}
	return session
}

// An extension's credential reaches exactly the RPCs its approved grants
// name, with the requests they allow, and nothing else: every other RPC
// (every owner-only one, the extension RPCs, Info, any added later) and every
// stream is denied. Turning the extension off revokes it.
func TestExtensionCredentialReachesOnlyItsGrants(t *testing.T) {
	f := newPowerFixture(t, "")
	session := installExtension(t, f, "board", `name: Board
panels: [{id: board, title: Board}]
grants: [read:attention, show:conversations, do:inbox.open]
`)
	if session.Credential == ownerToken || len(session.Credential) < 40 {
		t.Fatalf("credential %q", session.Credential)
	}
	ext := bearer(timeout(t), session.Credential)
	if _, err := f.client.ListHistory(ext, &pb.ListHistoryRequest{}); err != nil {
		t.Fatal("read:attention cannot list conversations:", err)
	}
	// Showing a conversation, and the one action it was approved for, reach the window.
	owner := f.owner(t)
	watch, err := f.client.WatchUiRequests(owner, &pb.WatchUiRequestsRequest{Surface: "desktop"})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = watch.Recv()
	for _, ok := range []*pb.UiRequest{{Kind: "open", SessionId: f.session}, {Kind: "do", ActionId: "inbox.open"}} {
		posted, err := f.client.PostUiRequest(ext, ok)
		if err != nil {
			t.Fatalf("%s %s refused: %v", ok.Kind, ok.ActionId, err)
		}
		if got, _ := watch.Recv(); got.Id != posted.Id {
			t.Fatalf("delivered %+v", got)
		}
		if _, err = f.client.CompleteUiRequest(owner, &pb.CompleteUiRequestRequest{Id: posted.Id, Detail: "Shown"}); err != nil {
			t.Fatal(err)
		}
		if done, err := f.client.WaitUiRequest(ext, &pb.WaitUiRequestRequest{Id: posted.Id, TimeoutMs: 1000}); err != nil || done.Detail != "Shown" {
			t.Fatalf("wait own: %+v %v", done, err)
		}
	}
	// An owner's request is not the extension's to wait on.
	mine, err := f.client.PostUiRequest(owner, &pb.UiRequest{Kind: "open", SessionId: f.session})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = watch.Recv()
	if _, err := f.client.WaitUiRequest(ext, &pb.WaitUiRequestRequest{Id: mine.Id, TimeoutMs: 200}); err == nil {
		t.Fatal("the extension waited on the owner's request")
	}
	// What it was not given: another action (even a safe one), an unsafe
	// one, a file, a panel, a screenshot, a user action, a message.
	for _, refused := range []*pb.UiRequest{{Kind: "do", ActionId: "attention.next"}, {Kind: "do", ActionId: "settings.open"}, {Kind: "open", SessionId: f.session, File: "README.md"}, {Kind: "open", Panel: "settings"}, {Kind: "shot"}, {Kind: "action", ActionId: "x"}} {
		if _, err := f.client.PostUiRequest(ext, refused); status.Code(err) != codes.PermissionDenied {
			t.Errorf("%s %s: %v, want PermissionDenied", refused.Kind, refused.ActionId, err)
		}
	}
	send := &pb.ApplyRequest{SessionId: f.session, OperationId: "ext-send", Operation: &pb.ApplyRequest_Message{Message: &pb.Message{Text: "hi"}}}
	if _, err := f.client.Apply(ext, send); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("sent a message without send:messages: %v", err)
	}
	// The walk: everything else is denied.
	// WaitUiRequest answers only its own requests (above).
	allowed := map[string]bool{pb.RunnerService_ListHistory_FullMethodName: true, pb.RunnerService_WaitUiRequest_FullMethodName: true}
	desc := pb.RunnerService_ServiceDesc
	checked := 0
	for _, m := range desc.Methods {
		method := "/" + desc.ServiceName + "/" + m.MethodName
		if allowed[method] {
			continue
		}
		if err := f.conn.Invoke(ext, method, &emptypb.Empty{}, &emptypb.Empty{}); status.Code(err) != codes.PermissionDenied {
			t.Errorf("%s: extension credential got %v, want PermissionDenied", method, err)
		}
		checked++
	}
	for _, s := range desc.Streams {
		method := "/" + desc.ServiceName + "/" + s.StreamName
		stream, err := f.conn.NewStream(ext, &grpc.StreamDesc{StreamName: s.StreamName, ServerStreams: s.ServerStreams}, method)
		if err == nil {
			if err = stream.SendMsg(&emptypb.Empty{}); err == nil {
				_ = stream.CloseSend()
				err = stream.RecvMsg(&emptypb.Empty{})
			}
		}
		if status.Code(err) != codes.PermissionDenied {
			t.Errorf("%s: extension credential got %v, want PermissionDenied", method, err)
		}
	}
	if checked < 150 {
		t.Fatalf("checked only %d RPCs", checked)
	}
	// Forged, and revoked.
	if _, err := f.client.ListHistory(bearer(timeout(t), session.Credential+"x"), &pb.ListHistoryRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("forged: %v", err)
	}
	if _, err := f.client.SetExtensionEnabled(f.owner(t), &pb.SetExtensionEnabledRequest{Id: "board", Enabled: false}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.client.ListHistory(bearer(timeout(t), session.Credential), &pb.ListHistoryRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("a disabled extension's credential still works: %v", err)
	}
}

// Each grant opens its RPCs and only the requests it allows: a message, never
// an interrupt or a permission change; commands of one conversation.
func TestExtensionGrantsScopeRequests(t *testing.T) {
	f := newPowerFixture(t, "")
	session := installExtension(t, f, "all", `name: All
panels: [{id: main, title: Main}]
grants: [read:workspaces, read:sessions, read:commands, read:missions, read:usage, send:messages]
`)
	ext := bearer(timeout(t), session.Credential)
	if _, err := f.client.ListCollections(ext, &pb.ListCollectionsRequest{}); err != nil {
		t.Fatal(err)
	}
	// missions.list reads planned missions under read:missions.
	if _, err := f.client.ListPlannedMissions(ext, &pb.ListPlannedMissionsRequest{}); err != nil {
		t.Fatal("read:missions cannot list planned missions:", err)
	}
	if _, err := f.client.GetTelemetry(ext, &pb.TelemetryRequest{Workspace: f.workspace.Id}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.client.ListCommands(ext, &pb.ListCommandsRequest{SessionId: f.session}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.client.ListCommands(ext, &pb.ListCommandsRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("every workspace's commands: %v", err)
	}
	if _, err := f.client.Apply(ext, &pb.ApplyRequest{SessionId: f.session, OperationId: "m1", Operation: &pb.ApplyRequest_Message{Message: &pb.Message{Text: "from the extension"}}}); err != nil {
		t.Fatal("send:messages cannot send:", err)
	}
	for _, op := range []*pb.ApplyRequest{
		{SessionId: f.session, OperationId: "i1", Operation: &pb.ApplyRequest_Interrupt{Interrupt: &pb.Interrupt{}}},
		{SessionId: f.session, OperationId: "p1", Operation: &pb.ApplyRequest_Permission{Permission: &pb.Permission{}}},
	} {
		if _, err := f.client.Apply(ext, op); status.Code(err) != codes.PermissionDenied {
			t.Errorf("%T: %v", op.Operation, err)
		}
	}
	// Reading a conversation's messages is never a grant.
	if _, err := f.client.GetSession(ext, &pb.SessionRequest{SessionId: f.session}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("read a conversation: %v", err)
	}
	if _, err := f.client.PostUiRequest(ext, &pb.UiRequest{Kind: "open", SessionId: f.session}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("showed without show:conversations: %v", err)
	}
}

func TestExtensionReadsOnlyReportedSubagentActivity(t *testing.T) {
	f := newPowerFixture(t, "")
	panel := installExtension(t, f, "theater", `name: Agent Theater
panels: [{id: stage, title: Stage}]
grants: [read:subagents]
`)
	ext := bearer(timeout(t), panel.Credential)
	req := &pb.SessionRequest{SessionId: f.session}
	if _, err := f.client.ListSubagentActivity(ext, &pb.SessionRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("unscoped read: %v", err)
	}
	if _, err := f.client.GetSession(ext, req); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("read with transcript context: %v", err)
	}
	if _, err := f.client.ListHistory(ext, &pb.ListHistoryRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("list conversations: %v", err)
	}
	for _, event := range []agent.Event{
		{Type: "agent_status", AgentID: "first", ParentAgentID: "root", AgentKind: "skill", Status: "running", Name: "Private task",
			Data: json.RawMessage(`{"prompt":"Private instructions.","subagentType":"Explore"}`)},
		{Type: "agent_status", AgentID: "first", ParentAgentID: "root", Status: "done",
			Data: json.RawMessage(`{"summary":"Private report.","usage":{"totalTokens":4800,"toolUses":9}}`)},
		{Type: "agent_status", AgentID: "command", ParentAgentID: "first", AgentKind: "local_bash", Status: "running", Name: "Private command"},
		{Type: "agent_status", AgentID: "shell", ParentAgentID: "first", AgentKind: "shell", Status: "running", Name: "Private shell"},
		{Type: "turn_started", AgentID: "nested", ParentAgentID: "first", Name: "Private instructions"},
		{Type: "turn_ended", AgentID: "nested", Status: "completed", Text: "Private report"},
	} {
		f.fake.Session.Events <- event
	}
	t.Cleanup(func() {
		if t.Failed() {
			got, _ := f.client.ListSubagentActivity(ext, req)
			t.Logf("observed activity: %v", got)
		}
	})
	until(t, "nested agent did not finish", func() bool {
		got, err := f.client.ListSubagentActivity(ext, req)
		if err != nil {
			t.Fatal(err)
		}
		return len(got.Agents) == 2 && strings.HasSuffix(got.Agents[0].Id, ":first") && got.Agents[0].ParentId == "root" &&
			strings.HasSuffix(got.Agents[1].Id, ":nested") && got.Agents[1].ParentId == got.Agents[0].Id && got.Agents[1].Status == "done" &&
			got.Agents[0].Name == "" && got.Agents[1].Name == "" && !got.Truncated &&
			// Without message permission nothing quoted leaves: no brief,
			// no progress line, no outcome. The agent type is not a quote.
			got.Agents[0].Brief == "" && got.Agents[0].Detail == "" && got.Agents[0].Outcome == "" &&
			got.Agents[0].AgentType == "Explore" && got.Agents[0].Status == "done" &&
			// Counts are not quotes: they are served with the states.
			got.Agents[0].Tokens == 4800 && got.Agents[0].ToolUses == 9 &&
			// The command and the shell are not agents: counted, never listed.
			got.BackgroundCommands == 2 &&
			got.Agents[1].StartedAtUnixMillis > 0 && got.Agents[1].EndedAtUnixMillis >= got.Agents[1].StartedAtUnixMillis
	})
	if _, err := f.client.SetExtensionEnabled(f.owner(t), &pb.SetExtensionEnabledRequest{Id: "theater", Enabled: false}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.client.ListSubagentActivity(ext, req); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("a disabled extension still reads activity: %v", err)
	}
}

func TestSubagentNamesNeedSeparateApprovalAndActivityReportsTruncation(t *testing.T) {
	f := newPowerFixture(t, "")
	panel := installExtension(t, f, "named-theater", `name: Named theater
panels: [{id: stage, title: Stage}]
grants: [read:subagents, read:subagent-names]
`)
	ext := bearer(timeout(t), panel.Credential)
	req := &pb.SessionRequest{SessionId: f.session}
	onlyNames := installExtension(t, f, "names-only", `name: Names only
panels: [{id: stage, title: Stage}]
grants: [read:subagent-names]
`)
	if _, err := f.client.ListSubagentActivity(bearer(timeout(t), onlyNames.Credential), req); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("names without activity permission: %v", err)
	}
	for i := 0; i < 260; i++ {
		f.fake.Session.Events <- agent.Event{Type: "agent_status", AgentID: fmt.Sprintf("child-%d", i), ParentAgentID: "root", Status: "done", Name: "Check compatibility",
			Data: json.RawMessage(`{"prompt":"Check the lexer.","summary":"All compatible."}`)}
	}
	until(t, "bounded activity did not report names, quotes and truncation", func() bool {
		got, err := f.client.ListSubagentActivity(ext, req)
		return err == nil && got.Truncated && len(got.Agents) > 0 && got.Agents[0].Name == "Check compatibility" &&
			// Names-only approvals must not expose assignment or reply excerpts.
			got.Agents[0].Brief == "" && got.Agents[0].Detail == "" && got.Agents[0].Outcome == ""
	})
	if _, err := f.client.SetExtensionEnabled(f.owner(t), &pb.SetExtensionEnabledRequest{Id: "named-theater", Enabled: false}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.client.ListSubagentActivity(ext, req); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("revoked name access: %v", err)
	}
}

func TestSubagentMessagesNeedIndependentApproval(t *testing.T) {
	f := newPowerFixture(t, "")
	req := &pb.SessionRequest{SessionId: f.session}
	onlyMessages := installExtension(t, f, "messages-only", `name: Messages only
panels: [{id: stage, title: Stage}]
grants: [read:subagent-messages]
`)
	if _, err := f.client.ListSubagentActivity(bearer(timeout(t), onlyMessages.Credential), req); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("messages without activity permission: %v", err)
	}
	panel := installExtension(t, f, "messages", `name: Messages
panels: [{id: stage, title: Stage}]
grants: [read:subagents, read:subagent-messages]
`)
	ext := bearer(timeout(t), panel.Credential)
	f.fake.Session.Events <- agent.Event{Type: "agent_status", AgentID: "child", ParentAgentID: "root", Status: "running", Name: "Private task", Data: json.RawMessage(`{"prompt":"Check parser.","message":"Reading parser.go"}`)}
	until(t, "progress independently approved", func() bool {
		got, err := f.client.ListSubagentActivity(ext, req)
		return err == nil && len(got.Agents) == 1 && got.Agents[0].Name == "" && got.Agents[0].Brief == "Check parser." && got.Agents[0].Detail == "Reading parser.go"
	})
	f.fake.Session.Events <- agent.Event{Type: "agent_status", AgentID: "child", ParentAgentID: "root", Status: "done", Data: json.RawMessage(`{"summary":"Compatible."}`)}
	until(t, "messages independently approved", func() bool {
		got, err := f.client.ListSubagentActivity(ext, req)
		return err == nil && len(got.Agents) == 1 && got.Agents[0].Name == "" && got.Agents[0].Brief == "Check parser." && got.Agents[0].Detail == "" && got.Agents[0].Outcome == "Compatible."
	})
	if _, err := f.client.SetExtensionEnabled(f.owner(t), &pb.SetExtensionEnabledRequest{Id: "messages", Enabled: false}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.client.ListSubagentActivity(ext, req); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("revoked message access: %v", err)
	}
}

// File paths are their own approval. They are served relative to the
// conversation's working directory, and a file outside it is never named.
func TestOperationsRequireIndependentAccess(t *testing.T) {
	f := newPowerFixture(t, "")
	basic := installExtension(t, f, "basic", `name: Basic
panels: [{id: stage, title: Stage}]
grants: [read:subagents, read:commands, read:workspaces]
`)
	observer := installExtension(t, f, "observer", `name: Observer
panels: [{id: stage, title: Stage}]
grants: [read:subagents, read:operations, read:git]
`)
	ctx, limited := bearer(timeout(t), observer.Credential), bearer(timeout(t), basic.Credential)
	f.fake.Session.Events <- agent.Event{Type: "agent_status", AgentID: "child", ParentAgentID: "root", AgentKind: "local_agent", Status: "running"}
	req := &pb.SessionRequest{SessionId: f.session}
	f.fake.Session.Events <- agent.Event{Type: "turn_started"}
	f.fake.Session.Events <- agent.Event{Type: "tool_activity", AgentID: "child", Data: json.RawMessage(`{"type":"tool_call","id":"cmd","name":"Bash","status":"running","input":{"command":"git push secret"}}`)}
	f.fake.Session.Events <- agent.Event{Type: "tool_activity", AgentID: "child", Data: json.RawMessage(`{"type":"tool_call","id":"cmd","name":"Bash","status":"failed","output":"secret"}`)}
	defer func() {
		if t.Failed() {
			got, err := f.client.ListSubagentActivity(ctx, req)
			t.Logf("got %v error %v", got, err)
		}
	}()
	until(t, "the panel did not see the child shell failure", func() bool {
		got, err := f.client.ListSubagentActivity(ctx, req)
		if err != nil || len(got.Operations) != 1 {
			return false
		}
		op := got.Operations[0]
		return len(got.Agents) == 1 && op.AgentId == got.Agents[0].Id && strings.HasSuffix(op.AgentId, ":child") && op.Sequence > 0 && op.AtUnixMillis > 0 && op.State == "failed" && op.Label == "git push" && op.Station == "git" && !strings.Contains(op.String(), "secret")
	})
	if got, err := f.client.ListSubagentActivity(limited, req); err != nil || len(got.Operations) != 0 {
		t.Fatalf("unapproved operations: %v %v", got, err)
	}
	one := &pb.WorkspaceGitSummariesRequest{CollectionIds: []string{f.workspace.Id}}
	if _, err := f.client.ListWorkspaceGitSummaries(limited, one); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("unapproved git: %v", err)
	}
	for _, r := range []*pb.WorkspaceGitSummariesRequest{{}, {CollectionIds: []string{""}}, {CollectionIds: []string{"a", "b"}}, {CollectionIds: one.CollectionIds, Changes: true}} {
		if _, err := f.client.ListWorkspaceGitSummaries(ctx, r); status.Code(err) != codes.PermissionDenied {
			t.Fatalf("unexpected git request: %v %v", r, err)
		}
	}
	got, err := f.client.ListWorkspaceGitSummaries(ctx, one)
	if err != nil || len(got.Workspaces) != 1 || got.Workspaces[0].CollectionId != f.workspace.Id || len(got.Workspaces[0].Repositories) == 0 {
		t.Fatalf("git summary: %v %v", got, err)
	}
	for _, repo := range got.Workspaces[0].Repositories {
		if repo.GithubRepository != "" || repo.PullRequest != nil || repo.Changes != nil || repo.Error != "" && repo.Error != "Unavailable" {
			t.Fatalf("unexpected data: %v", repo)
		}
	}
}

func TestSubagentFilesNeedTheirOwnApproval(t *testing.T) {
	f := newPowerFixture(t, "")
	req := &pb.SessionRequest{SessionId: f.session}
	e, err := f.service.Bench.Get(f.session)
	if err != nil || e.Saved.Cwd == "" {
		t.Fatalf("fixture conversation has no working directory: %v", err)
	}
	edit := func(path string) agent.Event {
		data, _ := json.Marshal(map[string]any{"type": "tool_call", "id": "call", "name": "Edit", "status": "running", "files": []agent.ToolFile{{Path: path, Kind: "edit"}}})
		return agent.Event{Type: "tool_activity", Data: data}
	}
	for _, event := range []agent.Event{
		{Type: "turn_started"},
		edit(filepath.Join(e.Saved.Cwd, "api", "owner.go")),
		edit("/etc/passwd"),
		edit(filepath.Join(e.Saved.Cwd, "..", "elsewhere.go")),
	} {
		f.fake.Session.Events <- event
	}
	quotes := installExtension(t, f, "quotes", `name: Quotes
panels: [{id: stage, title: Stage}]
grants: [read:subagents, read:subagent-names, read:subagent-messages]
`)
	walker := installExtension(t, f, "walker", `name: Walker
panels: [{id: stage, title: Stage}]
grants: [read:subagents, read:subagent-files]
`)
	inside := func(got *pb.ListSubagentActivityResponse) bool {
		return len(got.Touches) == 1 && got.Touches[0].Path == "api/owner.go" && got.Touches[0].AgentId == "root" &&
			got.Touches[0].Kind == "edit" && got.Touches[0].Sequence > 0 && got.Touches[0].AtUnixMillis > 0
	}
	until(t, "the owner did not see the touch inside the workspace alone", func() bool {
		got, err := f.client.ListSubagentActivity(f.owner(t), req)
		return err == nil && inside(got)
	})
	if got, err := f.client.ListSubagentActivity(bearer(timeout(t), quotes.Credential), req); err != nil || len(got.Touches) != 0 {
		t.Fatalf("paths without read:subagent-files: %v %v", got.GetTouches(), err)
	}
	if got, err := f.client.ListSubagentActivity(bearer(timeout(t), walker.Credential), req); err != nil || !inside(got) {
		t.Fatalf("paths with read:subagent-files: %v %v", got.GetTouches(), err)
	}
}

// An approval is of exactly what the sheet showed.
func TestApproveExtensionNeedsWhatTheSheetShowed(t *testing.T) {
	f := newPowerFixture(t, "")
	folder := filepath.Join(f.service.Bench.Extensions().Dir(), "x")
	_ = os.MkdirAll(folder, 0o700)
	_ = os.WriteFile(filepath.Join(folder, "extension.yaml"), []byte("name: X\npanels: [{id: main, title: Main}]\ngrants: [read:sessions, send:messages]\n"), 0o600)
	_ = os.WriteFile(filepath.Join(folder, "index.html"), nil, 0o600)
	if _, err := f.client.ApproveExtension(f.owner(t), &pb.ApproveExtensionRequest{Id: "x", Grants: []string{"read:sessions"}}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("partial approval: %v", err)
	}
	if _, err := f.client.ApproveExtension(f.owner(t), &pb.ApproveExtensionRequest{Id: "nope"}); status.Code(err) != codes.NotFound {
		t.Fatalf("missing: %v", err)
	}
	if _, err := f.client.InstallGithubExtension(f.owner(t), &pb.InstallGithubExtensionRequest{Repository: "not a repository"}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("invalid GitHub repository: %v", err)
	}
	list, err := f.client.InstallExampleExtension(f.owner(t), &pb.InstallExampleExtensionRequest{Example: "agent-board"})
	if err != nil || len(list.Examples) != len(power.ExtensionExamples()) {
		t.Fatalf("%+v %v", list, err)
	}
	if _, err := f.client.InstallExampleExtension(f.owner(t), &pb.InstallExampleExtensionRequest{Example: "agent-board"}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("installed twice: %v", err)
	}
	if _, err := f.client.RemoveExtension(f.owner(t), &pb.RemoveExtensionRequest{Id: "agent-board"}); err != nil {
		t.Fatal(err)
	}
}
