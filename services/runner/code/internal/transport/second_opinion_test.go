package transport

import (
	"context"
	"io"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/telemetry"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestSecondOpinionIsOwnerOnly(t *testing.T) {
	f := newAuthorityFixture(t)
	_, _, token := f.open(t)
	stream, err := f.client.SecondOpinion(bearer(timeout(t), token), &pb.SecondOpinionRequest{})
	if err == nil {
		_, err = stream.Recv()
	}
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("agent token: %v", err)
	}
}

type opinionRecorder struct {
	agent.Adapter
	done    chan struct{}
	prompt  string
	options agent.Open
}

func (f *opinionRecorder) SecondOpinion(ctx context.Context, o agent.Open, prompt string, emit func(string) error, usage func(agent.Event) error) error {
	defer close(f.done)
	if err := usage(agent.Event{Type: "usage", Data: []byte(`{"requestId":"opinion-1","model":"sonnet","usage":{"input_tokens":18,"output_tokens":2}}`)}); err != nil {
		return err
	}
	f.prompt = prompt
	f.options = o
	if err := emit("a"); err != nil {
		return err
	}
	return emit("b")
}

func TestSecondOpinionOwnerStreamsOnlyPreview(t *testing.T) {
	f := newAuthorityFixture(t)
	e, _, _ := f.open(t)
	rec := &opinionRecorder{done: make(chan struct{})}
	f.bench.Adapters["claude"] = rec
	stream, err := f.client.SecondOpinion(bearer(timeout(t), ownerToken), &pb.SecondOpinionRequest{SessionId: e.ID, ProfileId: "claude-default", Model: "sonnet", Question: "why", Excerpt: "selected"})
	if err != nil {
		t.Fatal(err)
	}
	var answer string
	for {
		chunk, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		answer += chunk.Delta
	}
	select {
	case <-rec.done:
	default:
		t.Fatal("provider still running")
	}
	report, err := f.bench.Telemetry.Report(timeout(t), telemetry.Query{Conversation: e.Saved.ConversationID})
	if err != nil || len(report.Recent) != 1 || report.Recent[0].Scope.Profile != "claude-default" || report.Recent[0].Tokens.Output == nil || *report.Recent[0].Tokens.Output != 2 {
		t.Fatalf("usage not attributed: %+v %v", report, err)
	}
	if answer != "ab" || rec.prompt != `{"excerpt":"selected","question":"why"}` || rec.options.Profile != "claude-default" || rec.options.Cwd == e.Cwd || rec.options.Tools != nil || rec.options.Resume != "" || rec.options.Host != nil {
		t.Fatal("opinion not isolated or incomplete")
	}
}
