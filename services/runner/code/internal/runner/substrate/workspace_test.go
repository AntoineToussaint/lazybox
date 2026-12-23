package substrate

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/ownerlock"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/terminals"
	sh "github.com/AntoineToussaint/lazybox/services/runner/code/internal/sessionhost"
	api "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type plane struct {
	template *api.ActorTemplate
	actor    *api.Actor
	creates  int
}

func (p *plane) GetActorTemplate(context.Context, *api.GetActorTemplateRequest, ...grpc.CallOption) (*api.ActorTemplate, error) {
	return p.template, nil
}

func (p *plane) GetActor(context.Context, *api.GetActorRequest, ...grpc.CallOption) (*api.Actor, error) {
	if p.actor == nil {
		return nil, status.Error(codes.NotFound, "missing")
	}
	return p.actor, nil
}

func (p *plane) CreateActor(_ context.Context, r *api.CreateActorRequest, _ ...grpc.CallOption) (*api.Actor, error) {
	p.creates++
	p.actor = r.Actor
	p.actor.Metadata.Uid = "actor-uid"
	p.actor.Status = &api.ActorStatus{State: api.ActorState_ACTOR_STATE_RUNNING}
	return nil, status.Error(codes.DeadlineExceeded, "lost create reply")
}

type fixture struct {
	URL, State, Token string
	Certificate       []byte
}

func (f fixture) config(t *testing.T) (Config, *plane) {
	p := &plane{template: &api.ActorTemplate{Metadata: &api.ResourceMetadata{Name: "fixture", Atespace: "pilot", Uid: "template-uid", Version: 1}}}
	digest, err := TemplateDigest(p.template)
	check(t, err)
	cert, err := x509.ParseCertificate(f.Certificate)
	check(t, err)
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}
	t.Cleanup(tr.CloseIdleConnections)
	return Config{Placement: Placement{"runner", "workspace", "pilot", "fixture", digest, 1}, State: f.State, Router: f.URL, Control: p, Transport: tr, Credential: func(context.Context, Assignment) (string, error) { return f.Token, nil }}, p
}

func setup(t *testing.T) (fixture, string) {
	f, root, _, _ := restartable(t)
	return f, root
}

func restartable(t *testing.T) (fixture, string, string, func()) {
	root, state := t.TempDir(), t.TempDir()
	f := fixture{State: t.TempDir(), Token: rand.Text() + rand.Text()}
	var handler atomic.Value
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.Load().(http.Handler).ServeHTTP(w, r)
	}))
	server.StartTLS()
	t.Cleanup(server.Close)
	f.URL, f.Certificate = server.URL, server.Certificate().Raw
	c, _ := f.config(t)
	a := Assignment{c.Placement, c.ActorName(), "actor-uid"}
	restart := func() {
		h, err := NewHelper(HelperConfig{a, f.Token, root, state})
		check(t, err)
		handler.Store(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("ate-target-actor") != "pilot/"+a.Name {
				t.Error("incorrect actor target")
			}
			h.ServeHTTP(w, r)
		}))
	}
	restart()
	t.Cleanup(func() {
		ids, _ := sh.Hosts(state)
		for _, id := range ids {
			_ = sh.Stop(context.Background(), state, id)
		}
	})
	return f, root, state, restart
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func readUntil(t *testing.T, term *terminals.Terminal, want string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	var after uint64
	var out strings.Builder
	for !strings.Contains(out.String(), want) {
		b, from, _, err := term.Next(ctx, after)
		if err != nil {
			t.Fatalf("want %q, got %q: %v", want, out.String(), err)
		}
		out.Write(b)
		after = from + uint64(len(b))
	}
}

func run(t *testing.T, w *Workspace, args ...string) string {
	t.Helper()
	data, code, err := w.Run(t.Context(), args...)
	if err != nil || code != 0 {
		t.Fatalf("run %q: %s %d %v", args, data, code, err)
	}
	return string(data)
}

func TestActorWorkspace(t *testing.T) {
	f, root := setup(t)
	c, p := f.config(t)
	ctx := t.Context()
	w, err := Open(ctx, c)
	check(t, err)
	defer w.Detach()
	if _, err = Open(ctx, c); !errors.Is(err, ownerlock.ErrHeld) {
		t.Fatalf("duplicate writer: %v", err)
	}
	if p.creates != 1 {
		t.Fatal("ambiguous create not reconciled")
	}
	run(t, w, "git", "init", "-q")
	run(t, w, "touch", "marker")
	empty, err := w.ReadFile(ctx, c.Workspace, "marker")
	check(t, err)
	_, err = w.SaveFile(ctx, c.Workspace, "marker", "before\n", empty.Version)
	check(t, err)
	run(t, w, "git", "add", "marker")
	run(t, w, "git", "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "fixture")
	term, err := w.Start("shell", 80, 24)
	check(t, err)
	check(t, term.Resize(113, 37))
	check(t, term.Write([]byte("stty size; cat marker; echo after >marker; echo actor-$$ >pid; echo done-$((5+6))\n")))
	readUntil(t, term, "37 113")
	readUntil(t, term, "before\r\n")
	readUntil(t, term, "done-11")
	files, _, _, err := w.SearchFiles(ctx, c.Workspace, "mark", 5)
	check(t, err)
	if len(files) != 1 {
		t.Fatal(files)
	}
	changes, err := w.Changes(ctx)
	check(t, err)
	if len(changes.Files) == 0 {
		t.Fatal(changes)
	}
	diff, err := w.Diff(ctx, "marker", false)
	check(t, err)
	if !strings.Contains(diff.Text, "+after") {
		t.Fatal(diff)
	}
	if !strings.Contains(run(t, w, "git", "diff"), "+after") {
		t.Fatal("missing edit")
	}
	if !strings.Contains(run(t, w, "git", "grep", "after"), "marker:after") {
		t.Fatal("search missed edit")
	}
	data, err := w.ReadFile(ctx, c.Workspace, "marker")
	check(t, err)
	if data.Text != "after\n" {
		t.Fatalf("read %q", data.Text)
	}
	if _, err = w.SaveFile(ctx, c.Workspace, "../escape", "bad", empty.Version); err == nil {
		t.Fatal("escaped root")
	}
	if !strings.Contains(run(t, w, "pwd"), filepath.Base(filepath.Dir(root))+"/"+filepath.Base(root)) {
		t.Fatal("command outside checkout")
	}
	ids, err := w.backend.Hosts("")
	check(t, err)
	if len(ids) != 1 || !w.backend.Held("", ids[0]) {
		t.Fatal(ids)
	}
	d, err := w.backend.Describe("", ids[0])
	check(t, err)
	if d.Owner != c.Workspace {
		t.Fatal(d)
	}
	st, err := w.backend.Probe(ctx, "", ids[0])
	check(t, err)
	if !st.Spawned {
		t.Fatal(st)
	}
	check(t, w.Detach())
	raw, err := os.ReadFile(w.backend.cursorPath)
	check(t, err)
	var saved cursor
	check(t, json.Unmarshal(raw, &saved))
	if saved.Offset == 0 || saved.ID != ids[0] {
		t.Fatal(saved)
	}
	check(t, os.WriteFile(w.backend.cursorPath, []byte("{}"), 0600))
	if _, err = Open(ctx, c); err == nil {
		t.Fatal("admitted corrupt output cursor")
	}
	check(t, os.WriteFile(w.backend.cursorPath, raw, 0600))
	w, err = Open(ctx, c)
	check(t, err)
	defer w.Detach()
	term, err = w.Terminal(term.Status().ID)
	check(t, err)
	readUntil(t, term, "37 113")
	check(t, term.Close())
	timeout, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	result, err := term.Wait(timeout)
	check(t, err)
	if result.Error != "" {
		t.Fatal(result)
	}
	if _, err = w.ReadFile(ctx, c.Workspace, "marker"); err != nil {
		t.Fatal(err)
	}
	if p.creates != 1 {
		t.Fatal("duplicate actor")
	}
}

func TestRunnerProcess(t *testing.T) {
	if os.Getenv("LB_TEST_ACTOR_CHILD") == "" {
		t.Skip("subprocess only")
	}
	var f fixture
	check(t, json.NewDecoder(os.Stdin).Decode(&f))
	c, p := f.config(t)
	w, err := Open(t.Context(), c)
	check(t, err)
	if p.creates != 1 {
		t.Fatal("bad allocation count")
	}
	term, err := w.Start("shell", 80, 24)
	check(t, err)
	check(t, term.WriteOnce("window", 1, []byte("echo once >>receipt; echo $$ >pid; echo boot-$((40+2))\n")))
	readUntil(t, term, "boot-42")
	// Abrupt death without Detach or any Go cleanup.
	os.Exit(17)
}

func TestRunnerDeath(t *testing.T) {
	f, _ := setup(t)
	raw, err := json.Marshal(f)
	check(t, err)
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestRunnerProcess$")
	cmd.Env = append(os.Environ(), "LB_TEST_ACTOR_CHILD=1")
	cmd.Stdin = bytes.NewReader(raw)
	out, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 17 {
		t.Fatalf("runner: %s %v", out, err)
	}
	c, p := f.config(t)
	p.actor = &api.Actor{Metadata: &api.ResourceMetadata{Atespace: c.Atespace, Name: c.ActorName(), Uid: "actor-uid"}, ActorTemplate: &api.ObjectRef{Atespace: c.Atespace, Name: c.Template}, Status: &api.ActorStatus{State: api.ActorState_ACTOR_STATE_RUNNING}}
	w, err := Open(t.Context(), c)
	check(t, err)
	defer w.Detach()
	if len(w.List()) != 1 || p.creates != 0 {
		t.Fatal("failed to adopt")
	}
	term, err := w.Terminal(w.List()[0].ID)
	check(t, err)
	readUntil(t, term, "boot-42")
	check(t, term.WriteOnce("window", 1, []byte("echo once >>receipt\n")))
	check(t, term.WriteOnce("window", 2, []byte("test $$ = $(cat pid) && echo alive-$((2+3))\n")))
	readUntil(t, term, "alive-5")
	if got := run(t, w, "cat", "receipt"); got != "once\n" {
		t.Fatal(got)
	}
	check(t, term.Close())
	_, err = term.Wait(t.Context())
	check(t, err)
}

func TestFences(t *testing.T) {
	f, _ := setup(t)
	c, p := f.config(t)
	ctx := t.Context()
	w, err := Open(ctx, c)
	check(t, err)
	check(t, w.Detach())
	if _, err = w.ReadFile(ctx, c.Workspace, "marker"); !errors.Is(err, sh.ErrSuperseded) {
		t.Fatal(err)
	}
	for _, change := range []func(*Config){
		func(b *Config) { b.Generation++ }, func(b *Config) { b.Runner = "other" }, func(b *Config) { b.Digest = "other" },
		func(b *Config) {
			b.Credential = func(context.Context, Assignment) (string, error) { return rand.Text() + rand.Text(), nil }
		},
	} {
		bad := c
		change(&bad)
		if _, err = Open(ctx, bad); err == nil {
			t.Fatal("bad assignment admitted")
		}
	}
	p.actor.Status.State = api.ActorState_ACTOR_STATE_SUSPENDED
	if _, err = Open(ctx, c); err == nil {
		t.Fatal("routed to suspended actor")
	}
	p.actor.Status.State = api.ActorState_ACTOR_STATE_RUNNING
	p.actor.Metadata.Uid = "replacement"
	if _, err = Open(ctx, c); err == nil {
		t.Fatal("accepted replacement")
	}
	p.actor = nil
	if _, err = Open(ctx, c); err == nil || p.creates != 1 {
		t.Fatal("recreated actor")
	}
}

// Drop one reply after the helper has accepted it, independently on the
// keyboard and output paths. Only a cumulative output poll may retry itself.
type loseReplies struct {
	http.RoundTripper
	input, output atomic.Bool
}

func (d *loseReplies) RoundTrip(r *http.Request) (*http.Response, error) {
	body, err := r.GetBody()
	if err != nil {
		return nil, err
	}
	defer body.Close()
	var q request
	if err = json.NewDecoder(body).Decode(&q); err != nil {
		return nil, err
	}
	res, err := d.RoundTripper.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	if q.Op == "input" && d.input.CompareAndSwap(false, true) || q.Op == "next" && d.output.CompareAndSwap(false, true) {
		res.Body.Close()
		return nil, io.ErrUnexpectedEOF
	}
	return res, nil
}

func TestDroppedReplies(t *testing.T) {
	f, _ := setup(t)
	c, _ := f.config(t)
	loss := &loseReplies{RoundTripper: c.Transport}
	c.Transport = loss
	w, err := Open(t.Context(), c)
	check(t, err)
	defer w.Detach()
	term, err := w.Start("terminal", 80, 24)
	check(t, err)
	keys := []byte("echo mark >>receipt; echo ready-$((10+1))\n")
	if !errors.Is(term.WriteOnce("device", 1, keys), errTransport) {
		t.Fatal("lost input reply reported success")
	}
	check(t, term.WriteOnce("device", 1, keys))
	readUntil(t, term, "ready-11")
	if !loss.output.Load() || run(t, w, "cat", "receipt") != "mark\n" {
		t.Fatal("lost replay or double input")
	}
	check(t, term.Close())
	_, err = term.Wait(t.Context())
	check(t, err)
	// The old host is gone. A fresh terminal must still see the edit.
	other, err := w.Start("other", 80, 24)
	check(t, err)
	check(t, other.Write([]byte("cat receipt\n")))
	readUntil(t, other, "mark\r\n")
	check(t, w.CloseTerminal(t.Context(), other.Status().ID))
}

type gatewayOutage struct {
	http.RoundTripper
	polls atomic.Int32
}

func (g *gatewayOutage) RoundTrip(r *http.Request) (*http.Response, error) {
	body, err := r.GetBody()
	if err != nil {
		return nil, err
	}
	defer body.Close()
	var q request
	if err = json.NewDecoder(body).Decode(&q); err != nil {
		return nil, err
	}
	if q.Op == "next" {
		codes := []int{503, 502, 504, 429}
		if n := int(g.polls.Add(1)); n <= len(codes) {
			r.Body.Close()
			return &http.Response{StatusCode: codes[n-1], Body: http.NoBody}, nil
		}
	}
	return g.RoundTripper.RoundTrip(r)
}

func TestGatewayOutage(t *testing.T) {
	f, _ := setup(t)
	c, _ := f.config(t)
	gateway := &gatewayOutage{RoundTripper: c.Transport}
	c.Transport = gateway
	w, err := Open(t.Context(), c)
	check(t, err)
	defer w.Detach()
	term, err := w.Start("terminal", 80, 24)
	check(t, err)
	check(t, term.Write([]byte("echo recovered-$((3+4))\n")))
	readUntil(t, term, "recovered-7")
	if gateway.polls.Load() < 5 || term.Status().Done {
		t.Fatal(term.Status())
	}
	check(t, w.CloseTerminal(t.Context(), term.Status().ID))
}

func TestHelperRestart(t *testing.T) {
	for _, state := range []string{"alive", "gone", "missing", "exited"} {
		t.Run(state, func(t *testing.T) {
			ctx := t.Context()
			f, _, helperState, restart := restartable(t)
			c, p := f.config(t)
			w, err := Open(ctx, c)
			check(t, err)
			defer w.Detach()
			term, err := w.Start("original", 80, 24)
			check(t, err)
			check(t, term.WriteOnce("view", 1, []byte("echo hello >marker; echo ready-$((2+2))\n")))
			readUntil(t, term, "ready-4")
			id := term.Status().ID
			ids, err := w.backend.Hosts("")
			check(t, err)
			if len(ids) != 1 {
				t.Fatal(ids)
			}
			if state == "exited" {
				check(t, term.Write([]byte("read answer; exit\n")))
			}
			check(t, w.Detach())
			if state == "gone" || state == "missing" {
				check(t, sh.Stop(ctx, helperState, ids[0]))
				if state == "missing" {
					check(t, sh.Forget(helperState, ids[0]))
				}
			}
			if state == "exited" {
				client, err := sh.Attach(ctx, helperState, ids[0], 0)
				check(t, err)
				check(t, client.Input([]byte("done\n")))
				for {
					_, exit, err := client.Next(ctx)
					check(t, err)
					if exit != nil {
						break
					}
				}
				check(t, client.Detach())
			}
			restart()
			w, err = Open(ctx, c)
			check(t, err)
			defer w.Detach()
			file, err := w.ReadFile(ctx, c.Workspace, "marker")
			check(t, err)
			if file.Text != "hello\n" {
				t.Fatal(file)
			}
			_, err = w.SaveFile(ctx, c.Workspace, "marker", "changed", file.Version)
			check(t, err)
			if state == "alive" {
				recovered, err := w.Terminal(id)
				check(t, err)
				readUntil(t, recovered, "ready-4")
				if err = recovered.WriteOnce("view", 1, []byte("echo twice >>marker\n")); !errors.Is(err, errInputFenced) {
					t.Fatalf("expected input fence, got %v", err)
				}
				check(t, w.CloseTerminal(ctx, id))
			} else if len(w.List()) != 0 {
				t.Fatal("stale terminal", w.List())
			}
			replacement, err := w.Start("new", 80, 24)
			check(t, err)
			check(t, replacement.Write([]byte("echo saved-$(cat marker)\n")))
			readUntil(t, replacement, "saved-changed")
			check(t, w.CloseTerminal(ctx, replacement.Status().ID))
			if p.creates != 1 {
				t.Fatal("actor replaced")
			}
		})
	}
}

func TestWriterTurnover(t *testing.T) {
	ctx := t.Context()
	f, _ := setup(t)
	c, _ := f.config(t)
	w, err := Open(ctx, c)
	check(t, err)
	defer w.Detach()
	term, err := w.Start("terminal", 80, 24)
	check(t, err)
	id := term.Status().ID
	// A stream of short-lived views must not exhaust keyboard input.
	for i := 0; i < 300; i++ {
		if err = term.WriteOnce(rand.Text(), 1, []byte(" ")); err != nil {
			t.Fatalf("writer %d: %v", i+1, err)
		}
	}
	keys := []byte("echo once >>receipt; echo ready-$((20+1))\n")
	check(t, term.WriteOnce("recent", 1, keys))
	readUntil(t, term, "ready-21")
	check(t, w.Detach())
	w, err = Open(ctx, c)
	check(t, err)
	defer w.Detach()
	term, err = w.Terminal(id)
	check(t, err)
	check(t, term.WriteOnce("recent", 1, keys))
	check(t, term.WriteOnce("recent", 2, []byte("echo done-$((20+2))\n")))
	readUntil(t, term, "done-22")
	if got := run(t, w, "cat", "receipt"); got != "once\n" {
		t.Fatal(got)
	}
	check(t, w.CloseTerminal(ctx, id))
}

func TestWriterReceiptWindow(t *testing.T) {
	s := session{writers: make(map[string]uint64)}
	s.remember("first", 1)
	s.remember("first", 2)
	for i := 1; i < writerLimit; i++ {
		s.remember(rand.Text(), 1)
	}
	if s.writers["first"] != 2 {
		t.Fatal("repeat consumed another slot")
	}
	s.remember("new", 1)
	if _, ok := s.writers["first"]; ok || len(s.writers) != writerLimit || s.writers["new"] != 1 {
		t.Fatal("wrong eviction")
	}
}

// Delay the terminate response until the output poll has observed exit and
// the terminal reader has detached. The actor has already accepted the RPC.
type delayedTermination struct {
	http.RoundTripper
	detached chan struct{}
}

func (d *delayedTermination) RoundTrip(r *http.Request) (*http.Response, error) {
	body, err := r.GetBody()
	if err != nil {
		return nil, err
	}
	defer body.Close()
	var q request
	if err = json.NewDecoder(body).Decode(&q); err != nil {
		return nil, err
	}
	if q.Op == "detach" {
		select {
		case d.detached <- struct{}{}:
		default:
		}
	}
	res, err := d.RoundTripper.RoundTrip(r)
	if err != nil || q.Op != "terminate" {
		return res, err
	}
	select {
	case <-d.detached:
	case <-r.Context().Done():
	}
	if err := r.Context().Err(); err != nil {
		res.Body.Close()
		return nil, err
	}
	return res, nil
}

func TestTerminalExitBeforeTerminateReply(t *testing.T) {
	f, _ := setup(t)
	c, _ := f.config(t)
	c.Transport = &delayedTermination{c.Transport, make(chan struct{}, 1)}
	w, err := Open(t.Context(), c)
	check(t, err)
	defer w.Detach()
	term, err := w.Start("terminal", 80, 24)
	check(t, err)
	check(t, term.WriteOnce("device", 1, []byte("echo started-$((2+3))\n")))
	readUntil(t, term, "started-5")
	check(t, term.Close())
	_, err = term.Wait(t.Context())
	check(t, err)
}
