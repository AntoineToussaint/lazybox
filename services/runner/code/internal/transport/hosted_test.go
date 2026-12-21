package transport

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/substrate"
	sh "github.com/AntoineToussaint/lazybox/services/runner/code/internal/sessionhost"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	api "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type runningActor struct {
	substrate.Control
	template   *api.ActorTemplate
	assignment substrate.Assignment
}

func (a runningActor) GetActorTemplate(context.Context, *api.GetActorTemplateRequest, ...grpc.CallOption) (*api.ActorTemplate, error) {
	return a.template, nil
}
func (a runningActor) GetActor(context.Context, *api.GetActorRequest, ...grpc.CallOption) (*api.Actor, error) {
	id := a.assignment
	return &api.Actor{Metadata: &api.ResourceMetadata{Name: id.Name, Atespace: id.Atespace, Uid: id.UID}, ActorTemplate: &api.ObjectRef{Atespace: id.Atespace, Name: id.Template}, Status: &api.ActorStatus{State: api.ActorState_ACTOR_STATE_RUNNING}}, nil
}

type helperEndpoint struct {
	URL  string
	Cert []byte
}

func TestHostedHelperProcess(t *testing.T) {
	if os.Getenv("LB_TEST_HELPER") == "" {
		t.Skip("helper subprocess")
	}
	var cfg substrate.HelperConfig
	if err := json.NewDecoder(os.Stdin).Decode(&cfg); err != nil {
		t.Fatal(err)
	}
	h, err := substrate.NewHelper(cfg)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(h)
	defer server.Close()
	if err = json.NewEncoder(os.Stdout).Encode(helperEndpoint{server.URL, server.Certificate().Raw}); err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
	ids, _ := sh.Hosts(cfg.State)
	for _, id := range ids {
		_ = sh.Stop(context.Background(), cfg.State, id)
	}
}

func TestHostedRPCs(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	template := &api.ActorTemplate{Metadata: &api.ResourceMetadata{Name: "fixture", Uid: "template", Atespace: "pilot"}}
	digest, err := substrate.TemplateDigest(template)
	check(err)
	p := substrate.Placement{Workspace: "workspace", Runner: "runner", Generation: 1, Template: "fixture", Atespace: "pilot", Digest: digest}
	a := substrate.Assignment{Placement: p, Name: p.ActorName(), UID: "uid"}
	cfg := substrate.HelperConfig{Assignment: a, Root: t.TempDir(), State: t.TempDir(), Token: rand.Text() + rand.Text()}
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHostedHelperProcess$")
	cmd.Env = append(os.Environ(), "LB_TEST_HELPER=1")
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	check(err)
	out, err := cmd.StdoutPipe()
	check(err)
	check(cmd.Start())
	defer func() {
		in.Close()
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	}()
	check(json.NewEncoder(in).Encode(cfg))
	var ep helperEndpoint
	check(json.NewDecoder(out).Decode(&ep))
	cert, err := x509.ParseCertificate(ep.Cert)
	check(err)
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}
	defer tr.CloseIdleConnections()
	// Git, search and external shell programs cannot be found on the control side.
	t.Setenv("PATH", t.TempDir())
	w, err := substrate.Open(ctx, substrate.Config{Placement: p, Control: runningActor{template: template, assignment: a}, Transport: tr, Router: ep.URL, State: t.TempDir(), Credential: func(context.Context, substrate.Assignment) (string, error) { return cfg.Token, nil }})
	check(err)
	defer w.Detach()
	s := NewHostedService(w)
	for _, q := range []*pb.OpenTerminalRequest{{CollectionId: "other"}, {CollectionId: p.Workspace, UserHome: true}, {CollectionId: p.Workspace, Run: "extension"}} {
		if _, err := s.OpenTerminal(ctx, q); status.Code(err) != codes.PermissionDenied {
			t.Fatal(err)
		}
	}
	if _, err := s.DecideTerminalHandoff(ctx, &pb.DecideTerminalHandoffRequest{}); status.Code(err) != codes.Unimplemented {
		t.Fatal(err)
	}
	data, code, err := w.Run(ctx, "git", "init", "-q")
	check(err)
	if code != 0 {
		t.Fatal(string(data))
	}
	term, err := s.OpenTerminal(ctx, &pb.OpenTerminalRequest{CollectionId: p.Workspace, Cols: 80, Rows: 24})
	check(err)
	_, err = s.ResizeTerminal(ctx, &pb.ResizeTerminalRequest{TerminalId: term.Id, Cols: 95, Rows: 31})
	check(err)
	_, err = s.WriteTerminal(ctx, &pb.WriteTerminalRequest{TerminalId: term.Id, Writer: "desktop", Sequence: 1, Data: []byte("echo original >file; stty size\n")})
	check(err)
	live, err := w.Terminal(term.Id)
	check(err)
	var screen strings.Builder
	for !strings.Contains(screen.String(), "31 95") {
		data, _, _, err := live.Next(ctx, uint64(screen.Len()))
		check(err)
		screen.Write(data)
	}
	file, err := s.ReadWorkspaceFile(ctx, &pb.WorkspaceFileRequest{CollectionId: p.Workspace, Path: "file"})
	check(err)
	if file.Text != "original\n" {
		t.Fatal(file)
	}
	save := &pb.SaveWorkspaceFileRequest{CollectionId: p.Workspace, Path: "file", ExpectedVersion: file.Version, Text: "updated"}
	_, err = s.SaveWorkspaceFile(ctx, save)
	check(err)
	save.Text = "stale"
	if _, err = s.SaveWorkspaceFile(ctx, save); status.Code(err) != codes.Aborted {
		t.Fatal(err)
	}
	files, err := s.SearchWorkspaceFiles(ctx, &pb.SearchWorkspaceFilesRequest{CollectionId: p.Workspace, Query: "file"})
	check(err)
	if len(files.Matches) != 1 {
		t.Fatal(files)
	}
	_, err = s.CloseTerminal(ctx, &pb.TerminalRequest{TerminalId: term.Id})
	check(err)
}
