package sessionhost

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/redact"
)

// The test binary doubles as a fake JSONL agent and as a short-lived "Runner"
// that launches a host and then dies, so lifecycle tests use real processes.
func TestMain(m *testing.M) {
	switch os.Getenv("SESSIONHOST_FIXTURE") {
	case "agent":
		fakeAgent()
		return
	case "runner":
		fakeRunner()
		return
	case "terminal":
		fakeTerminalProgram()
		return
	}
	os.Exit(m.Run())
}

func emit(w io.Writer, method string, params any) {
	data, _ := json.Marshal(map[string]any{"method": method, "params": params})
	fmt.Fprintf(w, "%s\n", data)
}

func fakeAgent() {
	out := bufio.NewWriter(os.Stdout)
	emit(out, "ready", os.Getpid())
	out.Flush()
	s := bufio.NewScanner(os.Stdin)
	s.Buffer(make([]byte, 4096), 1<<20)
	for s.Scan() {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		_ = json.Unmarshal(s.Bytes(), &m)
		switch {
		case m.Method == "echo":
			emit(out, "echoed", m.Params)
		case m.Method == "raw":
			var line string
			_ = json.Unmarshal(m.Params, &line)
			fmt.Fprintf(out, "%s\n", line)
		case m.Method == "ask":
			fmt.Fprintf(out, `{"id":%s,"method":"question"}`+"\n", m.Params)
		case m.Method == "flood":
			n, _ := strconv.Atoi(string(m.Params))
			for i := 1; i <= n; i++ {
				emit(out, "line", i)
			}
		case m.Method == "grandchild":
			c := exec.Command("/bin/sleep", "300")
			_ = c.Start()
			emit(out, "grandchild", c.Process.Pid)
		case m.Method == "groupcommand":
			// A shell command as Codex's app-server runs one: the leader of
			// a process group of its own, which starts a background job.
			var script string
			_ = json.Unmarshal(m.Params, &script)
			c := exec.Command("/bin/sh", "-c", script)
			c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			pipe, _ := c.StdoutPipe()
			_ = c.Start()
			line, _ := bufio.NewReader(pipe).ReadString('\n')
			loop, _ := strconv.Atoi(strings.TrimSpace(line))
			emit(out, "groupcommand", []int{c.Process.Pid, loop})
			out.Flush()
			go func() { _ = c.Wait() }()
		case m.Method == "exit":
			out.Flush()
			code, _ := strconv.Atoi(string(m.Params))
			os.Exit(code)
		case m.Method == "" && len(m.ID) > 0:
			emit(out, "answered", m.ID)
		}
		out.Flush()
	}
	out.Flush()
}

// fakeRunner launches a host with a spawned agent, reports the host ID and
// agent PID, then waits to be killed.
func fakeRunner() {
	ctx := context.Background()
	c, err := Launch(ctx, os.Getenv("SESSIONHOST_ROOT"), Options{})
	if err != nil {
		fmt.Println("error", err)
		os.Exit(2)
	}
	if err = c.Spawn(ctx, agentSpec()); err != nil {
		fmt.Println("error", err)
		os.Exit(2)
	}
	m, _, err := c.Next(ctx)
	if err != nil {
		os.Exit(2)
	}
	_ = c.Ack(m.Seq)
	fmt.Println(c.ID(), c.AgentPID())
	select {}
}

func agentSpec() Spec {
	self, _ := os.Executable()
	return Spec{Path: self, Env: append(os.Environ(), "SESSIONHOST_FIXTURE=agent", "FIXTURE_TOKEN=credential-value"), Cwd: os.TempDir()}
}

func root(t *testing.T) string {
	t.Helper()
	// Keep the root short and private; t.TempDir is removed after the test.
	dir, err := os.MkdirTemp("", "lbx-host-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ids, _ := Hosts(dir)
		for _, id := range ids {
			_ = Stop(context.Background(), dir, id)
		}
		_ = os.RemoveAll(dir)
	})
	return dir
}

func deadline(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func started(t *testing.T, dir string) (*Client, int) {
	t.Helper()
	ctx := deadline(t)
	c, err := Launch(ctx, dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Spawn(ctx, agentSpec()); err != nil {
		t.Fatal(err)
	}
	m := next(t, c)
	var params struct {
		Method string
		Params int
	}
	_ = json.Unmarshal(m.Line, &params)
	if params.Method != "ready" || params.Params == 0 {
		t.Fatalf("agent did not report ready: %s", m.Line)
	}
	return c, params.Params
}

func next(t *testing.T, c *Client) *Message {
	t.Helper()
	m, exit, err := c.Next(deadline(t))
	if err != nil || exit != nil {
		t.Fatalf("expected a message, got exit=%+v err=%v", exit, err)
	}
	return m
}

func method(t *testing.T, m *Message) (string, json.RawMessage) {
	t.Helper()
	var v struct {
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if err := json.Unmarshal(m.Line, &v); err != nil {
		t.Fatal(err)
	}
	return v.Method, v.Params
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func eventually(t *testing.T, what string, check func() bool) {
	t.Helper()
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if check() {
			return
		}
	}
	t.Fatal(what)
}

func TestReattachReplaysOnlyUnacknowledgedLines(t *testing.T) {
	dir := root(t)
	c, pid := started(t, dir)
	_ = c.Ack(1)
	if err := c.Send(json.RawMessage(`{"method":"echo","params":"a"}`)); err != nil {
		t.Fatal(err)
	}
	m := next(t, c)
	if name, params := method(t, m); name != "echoed" || string(params) != `"a"` || m.Seq != 2 {
		t.Fatalf("unexpected %s", m.Line)
	}
	// Seq 2 was received but never acknowledged as recorded.
	_ = c.Detach()
	if !alive(pid) {
		t.Fatal("detaching stopped the agent")
	}
	again, err := Attach(deadline(t), dir, c.ID(), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Detach()
	m = next(t, again)
	if name, _ := method(t, m); name != "echoed" || m.Seq != 2 || !m.Redelivered {
		t.Fatalf("unacknowledged line not replayed in place, marked as already sent: %+v %s", m, m.Line)
	}
	_ = again.Send(json.RawMessage(`{"method":"echo","params":"b"}`))
	if m = next(t, again); m.Seq != 3 {
		t.Fatalf("live output did not continue the sequence: %d", m.Seq)
	}
}

func TestRunnerKilledWithItsProcessGroupLeavesAgentRunning(t *testing.T) {
	dir := root(t)
	self, _ := os.Executable()
	runner := exec.Command(self)
	runner.Env = append(os.Environ(), "SESSIONHOST_FIXTURE=runner", "SESSIONHOST_ROOT="+dir)
	runner.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := runner.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = runner.Start(); err != nil {
		t.Fatal(err)
	}
	var id string
	var pid int
	if _, err = fmt.Fscan(out, &id, &pid); err != nil {
		t.Fatal(err)
	}
	// What launchd, a terminal hangup or an OOM kill does to a Runner and its group.
	if err = syscall.Kill(-runner.Process.Pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	_ = runner.Wait()
	time.Sleep(100 * time.Millisecond)
	if !alive(pid) {
		t.Fatal("agent died with its Runner")
	}
	c, err := Attach(deadline(t), dir, id, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Detach()
	_ = c.Send(json.RawMessage(`{"method":"echo","params":"after restart"}`))
	if name, params := method(t, next(t, c)); name != "echoed" || string(params) != `"after restart"` {
		t.Fatalf("agent not reachable after Runner death: %s %s", name, params)
	}
}

func TestUnansweredRequestIsRedeliveredUntilAnswered(t *testing.T) {
	dir := root(t)
	c, _ := started(t, dir)
	_ = c.Send(json.RawMessage(`{"method":"ask","params":7}`))
	m := next(t, c)
	if name, _ := method(t, m); name != "question" {
		t.Fatalf("expected a request: %s", m.Line)
	}
	// Recorded but not answered: the agent still waits on it.
	_ = c.Ack(m.Seq)
	_ = c.Detach()
	again, err := Attach(deadline(t), dir, c.ID(), m.Seq)
	if err != nil {
		t.Fatal(err)
	}
	r := next(t, again)
	if !r.Redelivered || r.Seq != m.Seq || string(r.Line) != string(m.Line) {
		t.Fatalf("pending request not redelivered: %+v %s", r, r.Line)
	}
	_ = again.Send(json.RawMessage(`{"id":7,"result":{"answer":"yes"}}`))
	if name, params := method(t, next(t, again)); name != "answered" || string(params) != "7" {
		t.Fatalf("answer did not reach the agent: %s %s", name, params)
	}
	_ = again.Detach()
	third, err := Attach(deadline(t), dir, c.ID(), m.Seq)
	if err != nil {
		t.Fatal(err)
	}
	defer third.Detach()
	if r = next(t, third); r.Seq == m.Seq {
		t.Fatal("answered request replayed")
	}
	if name, _ := method(t, r); name != "answered" {
		t.Fatalf("unexpected replay %s", r.Line)
	}
}

func TestAnsweredUnacknowledgedRequestIsNotReplayed(t *testing.T) {
	dir := root(t)
	c, _ := started(t, dir)
	_ = c.Send(json.RawMessage(`{"method":"ask","params":"q1"}`))
	m := next(t, c)
	_ = c.Send(json.RawMessage(`{"id":"q1","result":true}`))
	answered := next(t, c)
	_ = c.Detach()
	again, err := Attach(deadline(t), dir, c.ID(), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Detach()
	if r := next(t, again); r.Seq != answered.Seq {
		t.Fatalf("answered request %d replayed as %d", m.Seq, r.Seq)
	}
}

func TestTerminateKillsTheAgentGroupAndHostExits(t *testing.T) {
	dir := root(t)
	c, pid := started(t, dir)
	_ = c.Send(json.RawMessage(`{"method":"grandchild"}`))
	_, params := method(t, next(t, c))
	grandchild, _ := strconv.Atoi(string(params))
	if !alive(grandchild) {
		t.Fatal("fixture grandchild not running")
	}
	_ = c.Terminate()
	for {
		m, exit, err := c.Next(deadline(t))
		if err != nil {
			t.Fatal(err)
		}
		if exit != nil {
			if !exit.Outcome.Started {
				t.Fatalf("exit lacks outcome: %+v", exit)
			}
			break
		}
		_ = m
	}
	_ = c.Release()
	eventually(t, "agent survived terminate", func() bool { return !alive(pid) })
	eventually(t, "background descendant survived terminate", func() bool { return !alive(grandchild) })
	eventually(t, "host did not exit after release", func() bool {
		ids, _ := Hosts(dir)
		return len(ids) == 0
	})
}

func TestAgentExitWhileDetachedKeepsOutputUntilCollected(t *testing.T) {
	dir := root(t)
	c, _ := started(t, dir)
	_ = c.Ack(1)
	_ = c.Detach()
	// Nobody is attached: the agent writes and exits on a later client's behalf.
	writer, err := Attach(deadline(t), dir, c.ID(), 1)
	if err != nil {
		t.Fatal(err)
	}
	_ = writer.Send(json.RawMessage(`{"method":"echo","params":"last words"}`))
	_ = writer.Send(json.RawMessage(`{"method":"exit","params":3}`))
	time.Sleep(200 * time.Millisecond)
	_ = writer.Detach()
	time.Sleep(300 * time.Millisecond)
	if ids, _ := Hosts(dir); len(ids) != 1 {
		t.Fatal("host left before its output was collected")
	}
	later, err := Attach(deadline(t), dir, c.ID(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if name, params := method(t, next(t, later)); name != "echoed" || string(params) != `"last words"` {
		t.Fatalf("buffered output lost: %s", params)
	}
	_, exit, err := later.Next(deadline(t))
	if err != nil || exit == nil || exit.Outcome.ExitCode != 3 {
		t.Fatalf("exit not reported: %+v %v", exit, err)
	}
	_ = later.Release()
	eventually(t, "released host did not exit", func() bool {
		ids, _ := Hosts(dir)
		return len(ids) == 0
	})
}

func TestBackpressureBlocksTheAgentInsteadOfDroppingOutput(t *testing.T) {
	dir := root(t)
	ctx := deadline(t)
	c, err := Launch(ctx, dir, Options{BufferLimit: 4096})
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Spawn(ctx, agentSpec()); err != nil {
		t.Fatal(err)
	}
	_ = c.Send(json.RawMessage(`{"method":"flood","params":2000}`))
	_ = c.Detach()
	time.Sleep(300 * time.Millisecond)
	again, err := Attach(deadline(t), dir, c.ID(), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Detach()
	if name, _ := method(t, next(t, again)); name != "ready" {
		t.Fatal("first line lost")
	}
	for want := 1; want <= 2000; want++ {
		m := next(t, again)
		if _, params := method(t, m); string(params) != strconv.Itoa(want) {
			t.Fatalf("line %d lost or reordered: %s", want, params)
		}
		if want%100 == 0 {
			_ = again.Ack(m.Seq)
		}
	}
}

func TestControlConnectionRequiresToken(t *testing.T) {
	dir := root(t)
	c, _ := started(t, dir)
	defer c.Detach()
	record, err := ReadRecord(filepath.Join(dir, c.ID()))
	if err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(recordPath(filepath.Join(dir, c.ID()))); info.Mode().Perm() != 0600 {
		t.Fatalf("record permissions %v", info.Mode().Perm())
	}
	raw, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(record.Port))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	_ = json.NewEncoder(raw).Encode(frame{Op: "hello", Token: "wrong", Protocol: Protocol})
	_ = raw.SetReadDeadline(time.Now().Add(3 * time.Second))
	var f frame
	if err = json.NewDecoder(raw).Decode(&f); err == nil {
		t.Fatalf("unauthenticated client was answered: %+v", f)
	}
}

func TestIncompatibleClientIsRefusedButCanStopTheHost(t *testing.T) {
	dir := root(t)
	c, pid := started(t, dir)
	_ = c.Detach()
	record, _ := ReadRecord(filepath.Join(dir, c.ID()))
	raw, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(record.Port))
	if err != nil {
		t.Fatal(err)
	}
	enc, dec := json.NewEncoder(raw), json.NewDecoder(raw)
	_ = enc.Encode(frame{Op: "hello", Token: record.Token, Protocol: Protocol + 1})
	var f frame
	if err = dec.Decode(&f); err != nil || f.Op != "error" || f.Protocol != Protocol {
		t.Fatalf("future client not refused with the host version: %+v %v", f, err)
	}
	raw.Close()
	if err = Stop(deadline(t), dir, c.ID()); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Stop left the agent running", func() bool { return !alive(pid) })
}

func TestProxyForwardsToTheCurrentRunnerGateway(t *testing.T) {
	seen := make(chan string, 4)
	gateway := func(name string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen <- name + " " + r.URL.Path
			_, _ = io.WriteString(w, name)
		}))
	}
	first, second := gateway("first"), gateway("second")
	defer first.Close()
	defer second.Close()
	dir := root(t)
	c, _ := started(t, dir)
	get := func(url string) (int, string) {
		resp, err := http.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	proxy := c.ProxyURL()
	if code, _ := get(proxy + "/v1/messages"); code != http.StatusServiceUnavailable {
		t.Fatalf("no upstream should be retryable, got %d", code)
	}
	_ = c.SetUpstream(first.URL + "/route-1")
	time.Sleep(50 * time.Millisecond)
	if code, body := get(proxy + "/v1/messages"); code != 200 || body != "first" || <-seen != "first /route-1/v1/messages" {
		t.Fatalf("proxy did not reach the gateway route: %d %s", code, body)
	}
	base := proxy[:strings.LastIndex(proxy, "/")]
	if code, _ := get(base + "/guessed/v1/messages"); code != http.StatusNotFound {
		t.Fatal("proxy forwarded a request without its key")
	}
	_ = c.Detach()
	time.Sleep(50 * time.Millisecond)
	if code, _ := get(proxy + "/v1/messages"); code != http.StatusServiceUnavailable {
		t.Fatal("a departed Runner's gateway stayed routed")
	}
	again, err := Attach(deadline(t), dir, c.ID(), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Detach()
	if again.ProxyURL() != proxy {
		t.Fatal("proxy URL changed across attachment")
	}
	_ = again.SetUpstream(second.URL + "/route-2")
	time.Sleep(50 * time.Millisecond)
	if code, body := get(proxy + "/v1/messages"); code != 200 || body != "second" || <-seen != "second /route-2/v1/messages" {
		t.Fatalf("proxy not re-pointed at the new Runner: %d %s", code, body)
	}
}

func TestExitDiagnosticsAreRedacted(t *testing.T) {
	dir := root(t)
	ctx := deadline(t)
	c, err := Launch(ctx, dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	err = c.Spawn(ctx, Spec{Path: "/bin/sh", Args: []string{"-c", `printf 'failed with %s\n' "$FIXTURE_TOKEN" >&2; exit 1`}, Env: []string{"FIXTURE_TOKEN=credential-value"}, Cwd: os.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	_, exit, err := c.Next(ctx)
	if err != nil || exit == nil || exit.Outcome.ExitCode != 1 || !strings.Contains(exit.Stderr, "failed with [redacted]") {
		t.Fatalf("diagnostics: %+v %v", exit, err)
	}
	_ = c.Release()
}

func TestProbeDoesNotSupersedeTheAttachedClient(t *testing.T) {
	dir := root(t)
	c, pid := started(t, dir)
	status, err := Probe(deadline(t), dir, c.ID())
	if err != nil || !status.Attached || !status.Spawned || status.Exited || status.AgentPID == 0 || status.Protocol != Protocol {
		t.Fatalf("%+v %v", status, err)
	}
	_ = c.Send(json.RawMessage(`{"method":"echo","params":"still mine"}`))
	if name, _ := method(t, next(t, c)); name != "echoed" {
		t.Fatal("probe took over the attached client")
	}
	_ = c.Detach()
	// The host notices the closed connection when it reads it, not at once.
	eventually(t, "detached host still reported attached", func() bool {
		status, err = Probe(deadline(t), dir, c.ID())
		return err == nil && !status.Attached
	})
	if !alive(pid) {
		t.Fatal("agent stopped")
	}
}

// Held is this process's own, immediate view of which hosts it is a client of.
func TestHeldFollowsThisProcessConnection(t *testing.T) {
	dir := root(t)
	c, _ := started(t, dir)
	id := c.ID()
	if !Held(dir, id) {
		t.Fatal("a launched host is not held")
	}
	_ = c.Detach()
	if Held(dir, id) {
		t.Fatal("a detached host is still held")
	}
	again, err := Attach(deadline(t), dir, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !Held(dir, id) || Held(dir, "AAAAAAAAAAAAAAAAAAAA") {
		t.Fatal("held is not per host")
	}
	// Stopping supersedes the client and ends its connection.
	if err = Stop(deadline(t), dir, id); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a host whose connection ended is still held", func() bool { return !Held(dir, id) })
	_ = again.Detach()
}

func TestHostWhoseStateWasDeletedStopsItsAgent(t *testing.T) {
	dir := root(t)
	c, pid := started(t, dir)
	_ = c.Detach()
	if err := os.RemoveAll(filepath.Join(dir, c.ID())); err != nil {
		t.Fatal(err)
	}
	eventually(t, "an unreachable host kept its agent running", func() bool { return !alive(pid) })
	// It says why it ended itself, beside the directory it no longer has.
	eventually(t, "a host that ended itself left no reason", func() bool {
		data, _ := os.ReadFile(filepath.Join(dir, ExitLog))
		var exit HostExit
		return json.Unmarshal(bytes.TrimSpace(data), &exit) == nil && exit.ID == c.ID() && strings.HasPrefix(exit.Reason, "state deleted")
	})
}

// A state root that is moved away and put back (a relocation, a restore, a
// link swapped in for it) is the same state. A host that took one failed look
// at its path for deletion stopped its agent there, with nothing to say why.
func TestAHostSurvivesItsStateRootMovedAwayAndRestored(t *testing.T) {
	dir := root(t)
	c, pid := started(t, dir)
	_ = c.Detach()
	away := dir + "-moved"
	if err := os.Rename(dir, away); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Rename(away, dir) })
	// Longer than two of the host's looks at its directory, with nothing at the path.
	time.Sleep(5 * time.Second)
	if !alive(pid) {
		t.Fatal("the host stopped its agent while its state root was moved away")
	}
	// A link in its place, as a move that keeps the old path working leaves.
	if err := os.Symlink(away, dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(away, dir); err != nil {
		t.Fatal(err)
	}
	again, err := Attach(deadline(t), dir, c.ID(), 0)
	if err != nil {
		t.Fatalf("the restored host could not be attached: %v", err)
	}
	defer again.Detach()
	if !alive(pid) {
		t.Fatal("the agent did not survive the move")
	}
	if _, err := os.Stat(filepath.Join(dir, ExitLog)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a surviving host recorded an exit: %v", err)
	}
	// Stopped by a Runner, it still removes its directory at its restored path.
	if err = Stop(deadline(t), dir, c.ID()); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a stopped host kept its directory", func() bool {
		_, err := os.Stat(filepath.Join(dir, c.ID()))
		return errors.Is(err, os.ErrNotExist)
	})
}

func TestReplayMarksOnlyLinesAPreviousClientReceived(t *testing.T) {
	dir := root(t)
	c, _ := started(t, dir)
	_ = c.Send(json.RawMessage(`{"method":"ask","params":"seen"}`))
	seen := next(t, c) // Received, never acknowledged: maybe acted on.
	_ = c.Detach()
	writer, err := Attach(deadline(t), dir, c.ID(), 0)
	if err != nil {
		t.Fatal(err)
	}
	_ = writer.Detach() // Took over without reading anything new.
	again, err := Attach(deadline(t), dir, c.ID(), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Detach()
	for {
		m := next(t, again)
		if m.Seq == seen.Seq {
			if !m.Redelivered {
				t.Fatal("a request a previous Runner received was replayed as new")
			}
			break
		}
	}
	_ = again.Send(json.RawMessage(`{"method":"echo","params":"fresh"}`))
	if fresh := next(t, again); fresh.Redelivered {
		t.Fatal("a line no client had seen was marked redelivered")
	}
}

// collect reads chunks until the program exits, by channel.
func collect(t *testing.T, c *Client, upTo int) (map[string]string, uint64, *Exit) {
	t.Helper()
	out := map[string]string{}
	var last uint64
	for n := 0; upTo == 0 || n < upTo; n++ {
		m, exit, err := c.Next(deadline(t))
		if err != nil {
			t.Fatal(err)
		}
		if exit != nil {
			return out, last, exit
		}
		var chunk Chunk
		if err = json.Unmarshal(m.Line, &chunk); err != nil {
			t.Fatalf("not a chunk: %s", m.Line)
		}
		out[chunk.Channel] += string(chunk.Data)
		last = m.Seq
	}
	return out, last, nil
}

func streamSpec(script string) Spec {
	return Spec{Path: "/bin/sh", Args: []string{"-c", script}, Env: os.Environ(), Cwd: os.TempDir(), Stream: true}
}

// A managed command's output is bytes on two streams. The host keeps it, in
// order, across a Runner going away, and replays only what was not acknowledged.
func TestStreamedCommandOutputSurvivesReattachment(t *testing.T) {
	dir := root(t)
	ctx := deadline(t)
	c, err := Launch(ctx, dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	gate := filepath.Join(t.TempDir(), "gate")
	if err = c.Spawn(ctx, streamSpec(`printf one; while [ ! -e "`+gate+`" ]; do sleep 0.02; done; printf two; printf oops >&2; exit 3`)); err != nil {
		t.Fatal(err)
	}
	first, seq, _ := collect(t, c, 1)
	if first["stdout"] != "one" {
		t.Fatalf("first chunk: %v", first)
	}
	_ = c.Ack(seq)
	time.Sleep(50 * time.Millisecond) // Let the ack land before going away.
	if err = c.Detach(); err != nil {
		t.Fatal(err)
	}
	// The command finishes while no Runner is attached.
	if err = os.WriteFile(gate, nil, 0600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	again, err := Attach(ctx, dir, c.ID(), seq)
	if err != nil {
		t.Fatal(err)
	}
	rest, _, exit := collect(t, again, 0)
	if rest["stdout"] != "two" || rest["stderr"] != "oops" {
		t.Fatalf("output after re-attachment: %v (already acknowledged output must not repeat)", rest)
	}
	if exit == nil || !exit.Outcome.Started || exit.Outcome.ExitCode != 3 {
		t.Fatalf("exit: %+v", exit)
	}
	_ = again.Release()
	eventually(t, "released host did not exit", func() bool {
		_, err := os.Stat(recordPath(filepath.Join(dir, c.ID())))
		return os.IsNotExist(err)
	})
}

// A command has no stdin to close politely; cancelling it kills its group now.
func TestTerminatingAStreamedCommandKillsItWithoutGrace(t *testing.T) {
	dir := root(t)
	ctx := deadline(t)
	c, err := Launch(ctx, dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Spawn(ctx, streamSpec(`/bin/sleep 300 & echo $!; wait`)); err != nil {
		t.Fatal(err)
	}
	out, _, _ := collect(t, c, 1)
	child, _ := strconv.Atoi(strings.TrimSpace(out["stdout"]))
	if child == 0 || !alive(child) {
		t.Fatalf("background child not reported: %q", out["stdout"])
	}
	began := time.Now()
	if err = c.Terminate(); err != nil {
		t.Fatal(err)
	}
	_, _, exit := collect(t, c, 0)
	if exit == nil || !exit.Outcome.Cancelled {
		t.Fatalf("exit: %+v", exit)
	}
	if took := time.Since(began); took > 1500*time.Millisecond {
		t.Fatalf("cancellation waited %v: a command has no graceful stop", took)
	}
	eventually(t, "background child survived cancellation", func() bool { return !alive(child) })
}

// A command started with a grace period (a workspace action) gets SIGTERM on
// its whole group first and may shut down; one that ignores it is killed once
// the grace runs out, and so is every descendant.
func TestTerminatingWithGraceSendsSIGTERMThenKills(t *testing.T) {
	dir := root(t)
	ctx := deadline(t)
	graceful, err := Launch(ctx, dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	spec := streamSpec(`trap 'echo bye; exit 0' TERM; echo up; while :; do sleep 0.05; done`)
	spec.StopGraceMs = 5000
	if err = graceful.Spawn(ctx, spec); err != nil {
		t.Fatal(err)
	}
	collect(t, graceful, 1)
	began := time.Now()
	if err = graceful.Terminate(); err != nil {
		t.Fatal(err)
	}
	out, _, exit := collect(t, graceful, 0)
	if exit == nil || exit.Outcome.Cancelled || exit.Outcome.ExitCode != 0 || out["stdout"] != "bye\n" {
		t.Fatalf("a graceful stop did not let the command shut down: %+v %q", exit, out)
	}
	if took := time.Since(began); took > 3*time.Second {
		t.Fatalf("a command that stopped on SIGTERM was held %v", took)
	}

	stubborn, err := Launch(ctx, dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	spec = streamSpec(`trap '' TERM; /bin/sleep 300 & echo $!; while :; do sleep 1; done`)
	spec.StopGraceMs = 600
	if err = stubborn.Spawn(ctx, spec); err != nil {
		t.Fatal(err)
	}
	first, _, _ := collect(t, stubborn, 1)
	child, _ := strconv.Atoi(strings.TrimSpace(first["stdout"]))
	began = time.Now()
	if err = stubborn.Terminate(); err != nil {
		t.Fatal(err)
	}
	_, _, exit = collect(t, stubborn, 0)
	took := time.Since(began)
	if exit == nil || !exit.Outcome.Cancelled {
		t.Fatalf("a command ignoring SIGTERM was not killed: %+v", exit)
	}
	if took < 500*time.Millisecond {
		t.Fatalf("killed after %v, before its grace period", took)
	}
	eventually(t, "a descendant survived the kill after the grace period", func() bool { return child == 0 || !alive(child) })
}

// A Runner adopts hosts launched by any version inside its window, speaking the
// host's version; outside the window it refuses but can still stop the host.
func TestClientSpeaksTheHostVersionInsideItsWindow(t *testing.T) {
	dir := root(t)
	c, pid := started(t, dir)
	_ = c.Detach()
	defer func(saved [2]int) { supported = saved }(supported)

	supported = [2]int{Protocol, Protocol + 1} // A newer Runner.
	again, err := Attach(deadline(t), dir, c.ID(), 0)
	if err != nil {
		t.Fatalf("a newer Runner refused a host inside its window: %v", err)
	}
	if again.Protocol() != Protocol {
		t.Fatalf("spoke %d to a version %d host", again.Protocol(), Protocol)
	}
	_ = again.Detach()

	supported = [2]int{Protocol + 1, Protocol + 1} // The window moved past this host.
	if _, err = Attach(deadline(t), dir, c.ID(), 0); err != ErrIncompatible {
		t.Fatalf("host outside the window: %v", err)
	}
	if err = Stop(deadline(t), dir, c.ID()); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Stop left the agent running", func() bool { return !alive(pid) })
}

// A host nobody attaches to for longer than its orphan limit stops its program
// rather than running it for no one; an attached one is never stopped by it.
func TestOrphanedHostStopsItsProgram(t *testing.T) {
	dir := root(t)
	ctx := deadline(t)
	attached, err := Launch(ctx, dir, Options{OrphanAfter: 300 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if err = attached.Spawn(ctx, streamSpec(`exec /bin/sleep 300`)); err != nil {
		t.Fatal(err)
	}
	orphan, err := Launch(ctx, dir, Options{OrphanAfter: 300 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if err = orphan.Spawn(ctx, streamSpec(`exec /bin/sleep 300`)); err != nil {
		t.Fatal(err)
	}
	kept, dropped := attached.AgentPID(), orphan.AgentPID()
	_ = orphan.Detach()
	eventually(t, "orphaned program kept running", func() bool { return !alive(dropped) })
	eventually(t, "orphaned host kept its directory", func() bool {
		_, err := os.Stat(filepath.Join(dir, orphan.ID()))
		return os.IsNotExist(err)
	})
	if !alive(kept) {
		t.Fatal("the orphan limit stopped a program whose Runner is attached")
	}
}

// An orphaned command whose output filled the buffer still stops and its host
// exits: the reader blocked on the full buffer must not keep the host alive.
func TestOrphanedHostWithAFullBufferExits(t *testing.T) {
	dir := root(t)
	ctx := deadline(t)
	c, err := Launch(ctx, dir, Options{BufferLimit: 64 << 10, OrphanAfter: 500 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Spawn(ctx, streamSpec(`exec /usr/bin/yes`)); err != nil {
		t.Fatal(err)
	}
	record, err := ReadRecord(filepath.Join(dir, c.ID()))
	if err != nil {
		t.Fatal(err)
	}
	program := c.AgentPID()
	_ = c.Detach()
	eventually(t, "orphaned program kept running", func() bool { return !alive(program) })
	eventually(t, "orphaned host with a full buffer never exited", func() bool { return !alive(record.PID) })
	if _, err = os.Stat(filepath.Join(dir, c.ID())); !os.IsNotExist(err) {
		t.Fatalf("orphaned host kept its directory: %v", err)
	}
}

// A fast program can write before the host has answered Spawn. That output
// is neither an error nor lost: Next returns it first. A fake host forces the
// order, which a real one only produces under unlucky scheduling.
func TestOutputBeforeTheSpawnReplyIsKept(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		raw, err := ln.Accept()
		if err != nil {
			return
		}
		defer raw.Close()
		dec, enc := json.NewDecoder(raw), json.NewEncoder(raw)
		var f frame
		_ = dec.Decode(&f) // hello
		_ = enc.Encode(frame{Op: "welcome", Protocol: Protocol})
		_ = dec.Decode(&f) // spawn
		_ = enc.Encode(frame{Op: "msg", Seq: 1, Line: json.RawMessage(`{"early":true}`)})
		_ = enc.Encode(frame{Op: "spawned", AgentPID: 42})
		_ = enc.Encode(frame{Op: "msg", Seq: 2, Line: json.RawMessage(`{"later":true}`)})
		_, _ = io.Copy(io.Discard, raw)
	}()
	ctx := deadline(t)
	record := Record{Protocol: Protocol, ID: "fake", Port: ln.Addr().(*net.TCPAddr).Port, Token: strings.Repeat("x", 32)}
	c, err := dial(ctx, t.TempDir(), record, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Detach()
	if err = c.Spawn(ctx, Spec{Path: "/bin/true"}); err != nil {
		t.Fatalf("output before the spawn reply failed the spawn: %v", err)
	}
	if c.AgentPID() != 42 {
		t.Fatalf("agent pid %d", c.AgentPID())
	}
	for _, want := range []uint64{1, 2} {
		m, _, err := c.Next(ctx)
		if err != nil || m == nil || m.Seq != want {
			t.Fatalf("want line %d, got %+v %v", want, m, err)
		}
	}
}

// An agent that stops reading its stdin while its output fills the buffer
// must not stall the control connection: the Runner's acknowledgements still
// get through and free the buffer, so the agent's output keeps flowing.
func TestUnreadStdinDoesNotBlockAcknowledgements(t *testing.T) {
	dir := root(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c, err := Launch(ctx, dir, Options{BufferLimit: 16 << 10})
	if err != nil {
		t.Fatal(err)
	}
	script := `i=0; while [ $i -lt 2000 ]; do printf '{"method":"n","params":%d}\n' $i; i=$((i+1)); done; printf '{"method":"done"}\n'; exec sleep 300`
	if err = c.Spawn(ctx, Spec{Path: "/bin/sh", Args: []string{"-c", script}, Env: os.Environ(), Cwd: os.TempDir()}); err != nil {
		t.Fatal(err)
	}
	// Far more than a pipe holds, to an agent that never reads it.
	big := json.RawMessage(`"` + strings.Repeat("x", 100<<10) + `"`)
	for range 4 {
		if err = c.Send(big); err != nil {
			t.Fatal(err)
		}
	}
	for {
		m, exit, err := c.Next(ctx)
		if err != nil || exit != nil {
			t.Fatalf("output stalled behind unread stdin: %v %+v", err, exit)
		}
		if err = c.Ack(m.Seq); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(m.Line), `"done"`) {
			return
		}
	}
}

// Before authenticating, a connection cannot make the host buffer more than a
// hello: an oversized one is cut off at once, and the host keeps serving.
func TestOversizedHelloIsRefusedAtOnce(t *testing.T) {
	dir := root(t)
	c, pid := started(t, dir)
	record, err := ReadRecord(filepath.Join(dir, c.ID()))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(record.Port))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	go func() { _, _ = raw.Write([]byte(`{"op":"hello","token":"` + strings.Repeat("x", 1<<20))) }()
	_ = raw.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err = raw.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("an oversized hello was still being read: %v", err)
	}
	if !alive(pid) {
		t.Fatal("the agent died")
	}
	if _, err = Probe(deadline(t), dir, c.ID()); err != nil {
		t.Fatalf("host stopped serving: %v", err)
	}
}

// A superseded client reads "superseded" before its connection ends, even when
// it sends a frame (an acknowledgement in flight) before reading the notice.
// That frame used to make the host drop the stale connection at once, closing
// it ahead of the notice: the Runner read a bare end of connection, took the
// host for lost, re-attached, and superseded the Runner that had adopted it.
// net.Pipe is synchronous, so the order here is exact: nothing waits on time.
func TestASupersededClientIsToldBeforeItsConnectionEnds(t *testing.T) {
	h := &host{cfg: launch{Token: strings.Repeat("t", 32)}, open: map[string]entry{}, answered: map[string]bool{}, stderr: &redact.Tail{}, inputReady: make(chan struct{}, 1)}
	h.cond = sync.NewCond(&h.mu)
	attach := func() (*json.Encoder, *json.Decoder) {
		client, server := net.Pipe()
		t.Cleanup(func() { _ = client.Close() })
		go h.handle(server)
		_ = client.SetDeadline(time.Now().Add(30 * time.Second)) // A hang fails the test; it never decides it.
		enc, dec := json.NewEncoder(client), json.NewDecoder(client)
		if err := enc.Encode(frame{Op: "hello", Token: h.cfg.Token, Protocol: Protocol}); err != nil {
			t.Fatal(err)
		}
		var welcome frame
		if err := dec.Decode(&welcome); err != nil || welcome.Op != "welcome" {
			t.Fatalf("welcome: %+v %v", welcome, err)
		}
		return enc, dec
	}
	oldEnc, oldDec := attach()
	attach() // A newer Runner supersedes the first.
	// The first Runner, not yet reading, acknowledges a line it recorded.
	if err := oldEnc.Encode(frame{Op: "ack", Seq: 1}); err != nil {
		t.Fatal(err)
	}
	var notice frame
	if err := oldDec.Decode(&notice); err != nil || notice.Op != "superseded" {
		t.Fatalf("the superseded client read %+v, %v instead of the notice", notice, err)
	}
	if err := oldDec.Decode(&notice); err == nil {
		t.Fatalf("the superseded connection stayed open: %+v", notice)
	}
}

// A client speaking another protocol version is refused without displacing
// the Runner that is attached.
func TestIncompatibleHelloDoesNotSupersede(t *testing.T) {
	dir := root(t)
	c, _ := started(t, dir)
	record, err := ReadRecord(filepath.Join(dir, c.ID()))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(record.Port))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if err = json.NewEncoder(raw).Encode(frame{Op: "hello", Token: record.Token, Protocol: Protocol + 1}); err != nil {
		t.Fatal(err)
	}
	var reply frame
	_ = raw.SetReadDeadline(time.Now().Add(3 * time.Second))
	if err = json.NewDecoder(raw).Decode(&reply); err != nil || reply.Op != "error" {
		t.Fatalf("incompatible hello: %+v %v", reply, err)
	}
	// The original Runner still owns the host: its requests are served and the
	// output comes back to it.
	if err = c.Send(json.RawMessage(`{"method":"echo","params":"still here"}`)); err != nil {
		t.Fatal(err)
	}
	if name, _ := method(t, next(t, c)); name != "echoed" {
		t.Fatalf("the attached Runner was displaced: got %q", name)
	}
}

func TestCommandDeadlineSurvivesRunnerDetach(t *testing.T) {
	dir := root(t)
	ctx := deadline(t)
	c, err := Launch(ctx, dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	spec := streamSpec("echo ready; sleep 30")
	spec.MaxDurationMs = 250
	if err = c.Spawn(ctx, spec); err != nil {
		t.Fatal(err)
	}
	collect(t, c, 1)
	id := c.ID()
	if err = c.Detach(); err != nil {
		t.Fatal(err)
	}
	// The Runner is absent through the deadline; the host must enforce it.
	time.Sleep(400 * time.Millisecond)
	c, err = Attach(ctx, dir, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _, exit := collect(t, c, 0)
	if exit == nil || !exit.Outcome.Cancelled {
		t.Fatalf("deadline lost on detach: %+v", exit)
	}
}

func TestResolveConfirmedBeforeReattachAndRejectsStaleOwner(t *testing.T) {
	dir := root(t)
	first, _ := started(t, dir)
	if err := first.Send(json.RawMessage(`{"method":"ask","params":7}`)); err != nil {
		t.Fatal(err)
	}
	request := next(t, first)
	second, err := Attach(deadline(t), dir, first.ID(), request.Seq)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Resolve(json.RawMessage("7")); !errors.Is(err, ErrSuperseded) {
		t.Fatalf("stale owner resolved request: %v", err)
	}
	pending := next(t, second)
	if !pending.Redelivered || pending.Seq != request.Seq {
		t.Fatalf("stale owner removed request: %+v", pending)
	}
	// Resolution must not wait behind a full agent-output channel.
	for i := 0; i < cap(second.frames)+20; i++ {
		if err := second.Send(json.RawMessage(`{"method":"echo","params":"buffered"}`)); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "output buffer never filled", func() bool { return len(second.frames) == cap(second.frames) })
	if err := second.Resolve(json.RawMessage("7")); err != nil {
		t.Fatal(err)
	}
	if err := second.Detach(); err != nil {
		t.Fatal(err)
	}
	third, err := Attach(deadline(t), dir, first.ID(), request.Seq)
	if err != nil {
		t.Fatal(err)
	}
	defer third.Detach()
	if err := third.Send(json.RawMessage(`{"method":"echo","params":"after resolution"}`)); err != nil {
		t.Fatal(err)
	}
	if name, _ := method(t, next(t, third)); name != "echoed" {
		t.Fatalf("resolved request replayed: %s", name)
	}
}

// A line that is not JSON (a stray print) cannot be sent in a frame. It must
// not block the lines after it, nor every later attach: it becomes a
// diagnostic in the exit report instead.
func TestALineThatIsNotJSONDoesNotBlockTheConnection(t *testing.T) {
	dir := root(t)
	c, _ := started(t, dir)
	_ = c.Ack(1)
	_ = c.Send(json.RawMessage(`{"method":"raw","params":"debug: not json"}`))
	_ = c.Send(json.RawMessage(`{"method":"echo","params":"after"}`))
	m := next(t, c)
	if name, params := method(t, m); name != "echoed" || string(params) != `"after"` {
		t.Fatalf("the line after a non-JSON one: %s", m.Line)
	}
	_ = c.Detach()
	again, err := Attach(deadline(t), dir, c.ID(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if name, _ := method(t, next(t, again)); name != "echoed" {
		t.Fatal("re-attachment did not replay the unacknowledged line")
	}
	_ = again.Terminate()
	for {
		_, exit, err := again.Next(deadline(t))
		if err != nil {
			t.Fatal(err)
		}
		if exit != nil {
			if !strings.Contains(exit.Stderr, "not JSON: debug: not json") {
				t.Fatalf("the non-JSON line is not in the diagnostics: %q", exit.Stderr)
			}
			break
		}
	}
	_ = again.Release()
}

// A host told to stop while its buffer is full, by a Runner that then went
// away, still stops its program and exits. Its reader waited for room nobody
// would make, so the exit was never reported and the host stayed for ever:
// the orphan limit skips a host that is already stopping.
func TestAStopWithAFullBufferEndsTheHost(t *testing.T) {
	dir := root(t)
	ctx := deadline(t)
	const limit = 64 << 10
	c, err := Launch(ctx, dir, Options{BufferLimit: limit})
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Spawn(ctx, streamSpec(`exec /usr/bin/yes`)); err != nil {
		t.Fatal(err)
	}
	record, err := ReadRecord(filepath.Join(dir, c.ID()))
	if err != nil {
		t.Fatal(err)
	}
	program := c.AgentPID()
	// Nothing is acknowledged: once this much was sent, the host holds a full
	// buffer and its reader waits for room.
	for held := 0; held < limit; {
		held += len(next(t, c).Line)
	}
	if err = c.Terminate(); err != nil {
		t.Fatal(err)
	}
	_ = c.Detach()
	eventually(t, "the stopped program kept running", func() bool { return !alive(program) })
	eventually(t, "a host stopped with a full buffer never exited", func() bool { return !alive(record.PID) })
}

// A host that was told to stop, and whose program has still not stopped long
// after its grace period with no Runner attached, abandons it and exits. One
// a Runner still attends, or still within the limit, waits.
func TestAStopNoRunnerSeesThroughIsAbandoned(t *testing.T) {
	now := time.Now()
	stopped := now.Add(-abandonStopAfter - time.Second)
	h := &host{cfg: launch{OrphanAfter: DefaultOrphanAfter}, spawned: true, stopping: true, stoppingSince: stopped, unattached: stopped}
	if done, abandon := h.verdictLocked(now, stopped); done || !abandon {
		t.Fatalf("a stuck stop: done %v, abandon %v", done, abandon)
	}
	h.grace = time.Minute
	if _, abandon := h.verdictLocked(now, stopped); abandon {
		t.Fatal("abandoned within the program's grace period")
	}
	h.grace = 0
	h.unattached = now
	if _, abandon := h.verdictLocked(now, stopped); abandon {
		t.Fatal("abandoned a stop whose Runner just left")
	}
	h.unattached = stopped
	h.client = &conn{}
	if _, abandon := h.verdictLocked(now, stopped); abandon {
		t.Fatal("abandoned a stop a Runner still attends")
	}
}

// Once the program is gone the host takes what it left in its pipes past the
// buffer limit, but no more: a descendant that outlived it (a background job
// holding a terminal, say) cannot grow the unacknowledged log without bound.
func TestOutputAfterTheProgramIsGoneIsBounded(t *testing.T) {
	const limit = 4 << 10
	h := &host{cfg: launch{BufferLimit: limit}, open: map[string]entry{}, answered: map[string]bool{}, stderr: &redact.Tail{}, gone: true}
	h.cond = sync.NewCond(&h.mu)
	line, _ := json.Marshal(Chunk{Channel: TerminalChannel, Data: make([]byte, 1024)})
	for range 4 * (limit + goneSlack) / len(line) {
		h.recordOutput(line, nil)
	}
	if h.size > limit+goneSlack+int64(len(line)) {
		t.Fatalf("the host kept %d bytes after its program was gone", h.size)
	}
	if !strings.Contains(h.stderr.Text(), "dropped") {
		t.Fatal("dropped output is not reported")
	}
}

// A line that is not JSON is cut for the diagnostics only after its
// credentials are redacted: a cut through one must not leave its start.
func TestANonJSONLineCutThroughACredentialDoesNotLeakIt(t *testing.T) {
	dir := root(t)
	c, _ := started(t, dir)
	raw, _ := json.Marshal(strings.Repeat("x", notJSONLimit-12) + "credential-value and more")
	_ = c.Send(json.RawMessage(`{"method":"raw","params":` + string(raw) + `}`))
	_ = c.Send(json.RawMessage(`{"method":"exit","params":0}`))
	for {
		_, exit, err := c.Next(deadline(t))
		if err != nil {
			t.Fatal(err)
		}
		if exit != nil {
			if strings.Contains(exit.Stderr, "credential-v") || !strings.Contains(exit.Stderr, "[redacted]") {
				t.Fatalf("the cut line leaks the credential: %q", exit.Stderr)
			}
			break
		}
	}
	_ = c.Release()
}

// An agent's command run as the leader of a process group of its own (as
// Codex runs them) leaves a background busy loop: the session host stops it
// once the command's shell has ended. A command still running is left until
// the agent ends, and then stopped with it.
func TestAnAgentHostStopsWhatItsCommandsLeftRunning(t *testing.T) {
	dir := root(t)
	ctx := deadline(t)
	c, err := Launch(ctx, dir, Options{Kind: "agent"})
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Spawn(ctx, agentSpec()); err != nil {
		t.Fatal(err)
	}
	m := next(t, c)
	_ = c.Ack(m.Seq)
	command := func(script string) (int, int) {
		t.Helper()
		params, _ := json.Marshal(script)
		_ = c.Send(json.RawMessage(`{"method":"groupcommand","params":` + string(params) + `}`))
		_, got := method(t, next(t, c))
		var pids []int
		if err := json.Unmarshal(got, &pids); err != nil || len(pids) != 2 {
			t.Fatalf("fixture command: %s", got)
		}
		t.Cleanup(func() { _ = syscall.Kill(-pids[0], syscall.SIGKILL); _ = syscall.Kill(pids[1], syscall.SIGKILL) })
		return pids[0], pids[1]
	}
	shell, loop := command("( while :; do :; done ) & echo $!; sleep 2.5")
	running, still := command("( while :; do :; done ) & echo $!; sleep 300")
	eventually(t, "the finished command's shell did not end", func() bool { return !alive(shell) })
	eventually(t, "the busy loop a finished command left was not stopped", func() bool { return !alive(loop) })
	if !alive(running) || !alive(still) {
		t.Fatal("a command still running was stopped")
	}
	_ = c.Terminate()
	for {
		_, exit, err := c.Next(deadline(t))
		if err != nil {
			t.Fatal(err)
		}
		if exit != nil {
			break
		}
	}
	_ = c.Release()
	eventually(t, "the agent ended, and its running command kept going", func() bool { return !alive(running) && !alive(still) })
}

// A hosted provider releases its connection on exit. Resume detaches that
// same client again before checking whether the host can be adopted.
func TestDetachAfterRelease(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	conn, err := net.Dial("tcp", server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{dir: t.TempDir(), conn: conn, done: make(chan struct{})}
	hold(c.dir)
	if err := c.Detach(); err != nil {
		t.Fatal(err)
	}
	if err := c.Detach(); err != nil {
		t.Fatalf("Resume could not detach an already released connection: %v", err)
	}
}
