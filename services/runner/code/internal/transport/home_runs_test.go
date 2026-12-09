package transport

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/work"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

// A command the person ran from a "Run in … home" button ended: the client
// reports it and the Runner tells the conversation as a message Lazybox
// wrote (a home_run_finished origin), never as the person's words. Mid-turn
// it waits in the queue as that event; it is delivered once per report id,
// and only the owner may report one.
func TestHomeRunResultIsALazyboxMessageDeliveredOnce(t *testing.T) {
	f := newServedRunner(t)
	ctx := context.Background()
	workspace := f.createWorkspace(t, "Parser")
	e, err := f.bench.OpenCollection("claude-default", workspace.Collection.Id, "", accounts.Options{}, "direct", "")
	if err != nil {
		t.Fatal(err)
	}
	native := f.fake.Session
	owner := bearer(timeout(t), ownerToken)
	exit := int32(1)
	request := &pb.ReportHomeRunRequest{SessionId: e.ID, OperationId: "4b1c3a52-report", Command: "git pull --ff-only", ExitCode: &exit, Place: "platform-obin-environment home", Output: "Terminal output (last lines)\n> fatal: Not possible to fast-forward, aborting."}

	// Neither the agent nor anyone without the owner's credential reports one.
	if _, err := f.client.ReportHomeRun(bearer(timeout(t), agentToken(t, native.Open.Env)), request); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("an agent reported a home run: %v", err)
	}
	if _, err := f.client.ReportHomeRun(owner, &pb.ReportHomeRunRequest{SessionId: e.ID, Command: "git pull"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("a report without its id: %v", err)
	}

	// Mid-turn: queued, as Lazybox's event, not as the person's message.
	native.Events <- agent.Event{Type: "turn_started"}
	until(t, "the turn never started", func() bool { return e.Engine.Snapshot().Busy })
	sent, err := f.client.ReportHomeRun(owner, request)
	if err != nil || sent.Delivery != "queued" {
		t.Fatalf("report: %+v %v", sent, err)
	}
	view, err := f.client.GetSession(owner, &pb.SessionRequest{SessionId: e.ID})
	if err != nil || len(view.Session.QueuedMessages) != 1 {
		t.Fatalf("queue: %+v %v", view, err)
	}
	origin := view.Session.QueuedMessages[0].Origin
	if origin.GetKind() != agent.OriginHomeRunFinished || origin.GetSummary() != "`git pull --ff-only` failed in platform-obin-environment home" || origin.GetDetail() != "exit 1" {
		t.Fatalf("the queued report is not a Lazybox event: %+v", origin)
	}
	// A retry of the same report is the same message; the same id with
	// another report is refused.
	if again, err := f.client.ReportHomeRun(owner, request); err != nil || again.Delivery == "" {
		t.Fatalf("retry: %+v %v", again, err)
	}
	if queued := e.Engine.Snapshot().Queued; queued != 1 {
		t.Fatalf("a retry queued it again: %d", queued)
	}
	other := proto.Clone(request).(*pb.ReportHomeRunRequest)
	other.ExitCode = nil
	if _, err := f.client.ReportHomeRun(owner, other); err == nil {
		t.Fatal("the same report id carried another report")
	}

	select {
	case op := <-native.Applied:
		t.Fatalf("delivered mid-turn: %q", op.Text)
	case <-time.After(200 * time.Millisecond):
	}
	native.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	var message agent.Operation
	select {
	case message = <-native.Applied:
	case <-time.After(10 * time.Second):
		t.Fatal("the report never reached the agent")
	}
	for _, want := range []string{"[Lazybox]", "Lazybox wrote this, not the person", "platform-obin-environment home", "it failed (exit 1)", "```sh\ngit pull --ff-only\n```", "fatal: Not possible to fast-forward"} {
		if !strings.Contains(message.Text, want) {
			t.Errorf("the agent's message lacks %q:\n%s", want, message.Text)
		}
	}
	if message.Origin == nil || message.Origin.Kind != agent.OriginHomeRunFinished {
		t.Fatalf("delivered without its origin: %+v", message.Origin)
	}
	native.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	until(t, "the turn never ended", func() bool { return !e.Engine.Snapshot().Busy })

	// Retried after delivery: nothing new reaches the agent.
	if _, err := f.client.ReportHomeRun(owner, request); err != nil {
		t.Fatal(err)
	}
	select {
	case op := <-native.Applied:
		t.Fatalf("a retry delivered it again: %q", op.Text)
	case <-time.After(200 * time.Millisecond):
	}
	history, err := f.service.ListPromptHistory(ctx, &pb.ListPromptHistoryRequest{CollectionId: workspace.Collection.Id})
	if err != nil {
		t.Fatal(err)
	}
	reports := slices.DeleteFunc(slices.Clone(history.Prompts), func(p *pb.PromptRecord) bool { return p.Source.GetKind() != work.SourceHomeRun })
	if len(reports) != 1 {
		t.Fatalf("the report is recorded once, as Lazybox's: %+v", history.Prompts)
	}
}

// What the event says: success, failure and an unknown status read apart,
// and the output the agent reads is bounded to its end.
func TestHomeRunEventWords(t *testing.T) {
	ok, failed := int32(0), int32(2)
	for _, c := range []struct {
		exit           *int32
		place, summary string
		detail, words  string
	}{
		{&ok, "api home", "`make setup` finished in api home", "exit 0", "it succeeded (exit 0)"},
		{&failed, "your home folder", "`make setup` failed in your home folder", "exit 2", "it failed (exit 2)"},
		{nil, "", "`make setup` ended", "", "its exit status is unknown"},
	} {
		f := newServedRunner(t)
		workspace := f.createWorkspace(t, "Parser")
		e, err := f.bench.OpenCollection("claude-default", workspace.Collection.Id, "", accounts.Options{}, "direct", "")
		if err != nil {
			t.Fatal(err)
		}
		long := strings.Repeat("x", 9000) + "THE END"
		if _, err := f.client.ReportHomeRun(bearer(timeout(t), ownerToken), &pb.ReportHomeRunRequest{SessionId: e.ID, OperationId: "r", Command: "make setup", ExitCode: c.exit, Place: c.place, Output: long}); err != nil {
			t.Fatal(err)
		}
		var op agent.Operation
		select {
		case op = <-f.fake.Session.Applied:
		case <-time.After(10 * time.Second):
			t.Fatal("not delivered")
		}
		if op.Origin.Summary != c.summary || op.Origin.Detail != c.detail || !strings.Contains(op.Text, c.words) {
			t.Errorf("%+v:\n%s", op.Origin, op.Text)
		}
		if !strings.Contains(op.Text, "THE END") || strings.Contains(op.Text, strings.Repeat("x", 8000)) {
			t.Errorf("output not bounded to its end: %d bytes", len(op.Text))
		}
	}
}
