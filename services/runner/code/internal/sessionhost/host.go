package sessionhost

import (
	"bufio"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/processguard"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/procid"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/redact"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/toolshell"
)

// Re-exec the importing binary in host mode before its normal entry point, the
// same way processguard does, so no separately installed executable is needed.
func init() {
	if len(os.Args) >= 2 && os.Args[1] == helperArgument {
		os.Exit(serve())
	}
}

// DefaultBufferLimit bounds unacknowledged agent output held while no Runner is
// attached. Beyond it the host stops reading and the agent blocks.
const DefaultBufferLimit = 64 << 20

// DefaultOrphanAfter bounds how long a host keeps its program running while no
// Runner is attached. A Runner restart takes seconds; a host unattached for a
// day belongs to an environment nobody runs any more, and a program left
// running for no one keeps spending provider quota or holding ports. The
// conversation itself survives: it resumes natively when its Runner returns.
const DefaultOrphanAfter = 24 * time.Hour

// abandonStopAfter is how long, beyond its program's stop grace, a host that
// was told to stop and has no Runner attached waits for the stop to complete
// before it abandons the program and exits: a host must never outlive a stop
// forever because nothing collects what it holds.
const abandonStopAfter = time.Minute

// goneSlack is how far past its buffer limit a host keeps output once its
// program has been waited for: more than a pipe or a terminal holds.
const goneSlack = 1 << 20

type launch struct {
	ID          string        `json:"id"`
	Dir         string        `json:"dir"`
	Token       string        `json:"token"`
	BufferLimit int64         `json:"bufferLimit"`
	OrphanAfter time.Duration `json:"orphanAfter"`
	Scrollback  int           `json:"scrollback,omitempty"`
	Kind        string        `json:"kind,omitempty"`
	Owner       string        `json:"owner,omitempty"`
	Label       string        `json:"label,omitempty"`
	// A tmux-hosted host's window, and the environment it runs with: tmux
	// starts it with its server's, not the Runner's.
	Tmux *TmuxWindow `json:"tmux,omitempty"`
	Env  []string    `json:"env,omitempty"`
}

func newLaunch(id, dir, token string, opts Options) launch {
	return launch{ID: id, Dir: dir, Token: token, BufferLimit: opts.BufferLimit, OrphanAfter: opts.OrphanAfter, Scrollback: opts.Scrollback, Kind: opts.Kind, Owner: opts.Owner, Label: opts.Label}
}

type entry struct {
	seq     uint64
	line    json.RawMessage
	id      string
	request bool
}

type host struct {
	mu   sync.Mutex
	cond *sync.Cond
	cfg  launch
	// The host's directory, held open: its state is that directory, wherever
	// its path leads at the moment. reason is why the host ends itself, if it does.
	state  *os.Root
	reason string

	// Agent output not yet acknowledged, in sequence order, and agent requests
	// acknowledged but not yet answered (they are replayed on re-attachment).
	log      []entry
	size     int64
	open     map[string]entry
	answered map[string]bool
	next     uint64
	acked    uint64
	// sent is the highest line ever sent to any client. On re-attachment every
	// replayed line up to it is marked redelivered: a previous Runner may have
	// acted on it without acknowledging it.
	sent uint64

	client *conn
	// unattached is when the last client went away (or the host started).
	unattached time.Time
	stdin      io.WriteCloser
	// input is what the Runner sent for the agent's stdin, written by feed so
	// an agent that stops reading never blocks the control connection.
	input      [][]byte
	inputReady chan struct{}
	guard      *processguard.Guard
	agent      int
	// grace is how long a streamed command gets after SIGTERM (Spec.StopGraceMs).
	grace   time.Duration
	spawned bool
	// readDone: the agent's stdout reached EOF and every line is buffered.
	readDone bool
	// gone: the program was waited for. The reader then takes what it left
	// in its pipes past the buffer limit, up to goneSlack: waiting for room
	// nobody may ever make would keep the exit from being reported. Output
	// beyond that (a descendant that outlived it and keeps writing) is
	// dropped, and dropped says so once.
	gone     bool
	dropped  bool
	exited   bool
	outcome  Outcome
	stderr   *redact.Tail
	released bool
	stopping bool
	// stoppingSince is when the host was first told to stop.
	stoppingSince time.Time
	upstream      *url.URL
	proxy         string
	// proxyKey is a random first path segment: the proxy forwards nothing else.
	proxyKey string

	// A terminal host's pseudo-terminal, the output it keeps for a
	// re-attaching Runner, and the total bytes it has read.
	terminal   *os.File
	scrollback []byte
	produced   uint64
	// reaped: the shell was waited for, so its PID may be reused and is
	// never signalled again. hungUp: output after the shell's exit is dropped.
	reaped bool
	hungUp bool

	// console is a tmux-hosted host's window; nil otherwise.
	console *console
}

type conn struct {
	owner   string
	c       net.Conn
	writeMu sync.Mutex
	enc     *json.Encoder
	done    chan struct{}
	once    sync.Once
	// superseded is set once a newer client attached: whichever path then
	// closes this connection (the notice below, this client's next frame
	// read as stale, a failed send, the handler returning) writes the
	// "superseded" notice before closing, so the client never reads a bare
	// end of connection and mistakes it for a lost host.
	superseded atomic.Bool
}

// noticeWait bounds the "superseded" notice: a Runner too busy to read it for
// that long loses its connection without it.
const noticeWait = 2 * time.Second

// supersede tells the client a newer one attached, and ends its connection.
func (c *conn) supersede() {
	c.superseded.Store(true)
	go c.close()
}

// send blocks while the Runner is not reading: that is backpressure, not a
// failure. A Runner that died has its socket closed by the kernel, and a newer
// Runner attaching closes this connection, so a blocked send always ends.
func (c *conn) send(f frame) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.enc.Encode(f)
}
func (c *conn) close() {
	c.once.Do(func() {
		if c.superseded.Load() {
			// The deadline also ends a send blocked on a client that is not
			// reading, so the notice can take the write lock.
			_ = c.c.SetWriteDeadline(time.Now().Add(noticeWait))
			_ = c.send(frame{Op: "superseded"})
		}
		close(c.done)
		_ = c.c.Close()
	})
}

func serve() int {
	signal.Ignore(syscall.SIGHUP, syscall.SIGINT, syscall.SIGPIPE)
	cfg, ok := readLaunch()
	if !ok || !validID.MatchString(cfg.ID) || cfg.Dir == "" || len(cfg.Token) < 32 {
		return 125
	}
	if cfg.BufferLimit <= 0 {
		cfg.BufferLimit = DefaultBufferLimit
	}
	if cfg.OrphanAfter <= 0 {
		cfg.OrphanAfter = DefaultOrphanAfter
	}
	if cfg.Scrollback <= 0 {
		cfg.Scrollback = DefaultScrollback
	}
	h := &host{cfg: cfg, open: map[string]entry{}, answered: map[string]bool{}, stderr: &redact.Tail{}, unattached: time.Now(), inputReady: make(chan struct{}, 1)}
	h.cond = sync.NewCond(&h.mu)
	control, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 125
	}
	web, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 125
	}
	h.proxyKey = rand.Text()
	h.proxy = "http://" + web.Addr().String() + "/" + h.proxyKey
	go func() { _ = (&http.Server{Handler: h, ReadHeaderTimeout: 30 * time.Second}).Serve(web) }()
	self, _ := procid.Of(os.Getpid())
	record := Record{Protocol: Protocol, ID: cfg.ID, PID: os.Getpid(), Started: self.Start, Port: control.Addr().(*net.TCPAddr).Port, Token: cfg.Token, Proxy: h.proxy, Backend: BackendSessionHost, Kind: cfg.Kind, Owner: cfg.Owner, Label: cfg.Label, Tmux: cfg.Tmux}
	if cfg.Tmux != nil {
		record.Backend = BackendTmux
		// The window shows the program; its closing stops it.
		h.console = openConsole(h, cfg)
	}
	if err = writeRecord(cfg.Dir, record); err != nil {
		return 125
	}
	if h.state, err = os.OpenRoot(cfg.Dir); err != nil {
		return 125
	}
	if h.console == nil {
		// Readiness: the launcher reads one line, then the host owns nothing of it.
		_ = json.NewEncoder(os.Stdout).Encode(record)
		_ = os.Stdout.Close()
	} else {
		// The tmux launcher waits for the record instead.
		h.console.start()
	}
	terminated := make(chan os.Signal, 1)
	signal.Notify(terminated, syscall.SIGTERM)
	go func() { <-terminated; h.because("terminated: the host received SIGTERM"); h.terminate() }()
	go h.watchdog()
	// The watchdog ends the process, removing the host's files first.
	for {
		c, err := control.Accept()
		if err != nil {
			// Out of descriptors, for example: the agent must not die of it.
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go h.handle(c)
	}
}

// finished reports whether the host has nothing left to keep alive.
func (h *host) finished() bool {
	return h.released || (h.exited && h.readDone && h.stopping && h.client == nil)
}

// watchdog exits the host once its work is done. A host whose first client
// vanished before spawning has nothing to keep and exits too.
//
// A host left unattached longer than its orphan limit stops its program and exits.
//
// A host whose directory was deleted has lost its owner for good (its state was
// deleted): no Runner can ever find it again, so it stops its agent and exits.
// Deleted is asked of the directory itself, which the host holds open, not of
// what its path leads to at one instant: a state root that is renamed, moved within its
// volume or briefly replaced by a link is the same state, and a Runner finds
// the host there again once the path is back.
func (h *host) watchdog() {
	start, checked := time.Now(), time.Now()
	for {
		time.Sleep(50 * time.Millisecond)
		if time.Since(checked) > 2*time.Second {
			checked = time.Now()
			if h.stateDeleted() {
				h.because("state deleted: the host's directory was removed")
				h.abandon()
			}
		}
		h.mu.Lock()
		done, abandon := h.verdictLocked(time.Now(), start)
		h.mu.Unlock()
		if abandon {
			h.abandon()
			continue
		}
		if done {
			// Nothing here is needed once the host is gone; a Runner looking for
			// it finds no record, which is what a vanished host looks like.
			h.recordExit()
			h.removeState()
			os.Exit(0)
		}
	}
}

// verdictLocked decides, at now, whether the host is done (it exits) or must
// abandon its program. A host that started at start and never spawned is done
// after 30 seconds without a client.
//
// It abandons a program left unattached past its orphan limit, and one it was
// told to stop that is still not stopped long after its grace period while no
// Runner is attached: the Runner that asked went away, and nothing else would
// ever end the host.
func (h *host) verdictLocked(now, start time.Time) (done, abandon bool) {
	if h.finished() {
		return true, false
	}
	if !h.spawned && h.client == nil && now.Sub(start) > 30*time.Second {
		h.becauseLocked("never used: no Runner attached within 30s of its launch")
		return true, false
	}
	if h.client != nil {
		return false, false
	}
	if h.spawned && !h.stopping && now.Sub(h.unattached) > h.cfg.OrphanAfter {
		// Claimed under the lock, so no later tick decides it again.
		h.stopping, h.stoppingSince = true, now
		h.becauseLocked(fmt.Sprintf("orphaned: no Runner attached for %s", h.cfg.OrphanAfter))
		return false, true
	}
	limit := h.grace + abandonStopAfter
	if h.stopping && !h.released && now.Sub(h.unattached) > limit && now.Sub(h.stoppingSince) > limit {
		h.becauseLocked("stop unanswered: its program outlived a stop and no Runner came back")
		return false, true
	}
	return false, false
}

// because records why the host is ending itself, the first cause only. A host
// a Runner stops or releases has no cause of its own and records nothing.
func (h *host) because(reason string) {
	h.mu.Lock()
	h.becauseLocked(reason)
	h.mu.Unlock()
}

func (h *host) becauseLocked(reason string) {
	if h.reason == "" {
		h.reason = reason
	}
}

// stateDeleted reports whether the host's state was deleted: its directory,
// held open since it started, no longer holds its record. That is asked of
// the directory itself, so it is true of a removed directory wherever it was
// and false of one that only moved.
func (h *host) stateDeleted() bool {
	_, err := h.state.Lstat(filepath.Base(recordPath(h.cfg.Dir)))
	return errors.Is(err, os.ErrNotExist)
}

// removeState removes the host's files as it exits, only where its path still
// leads to its own directory: after a move, something else may live there.
func (h *host) removeState() {
	held, err := h.state.Stat(".")
	if err != nil {
		return
	}
	if now, err := os.Stat(h.cfg.Dir); err != nil || !os.SameFile(now, held) {
		return
	}
	_ = os.Remove(recordPath(h.cfg.Dir))
	_ = os.RemoveAll(h.cfg.Dir)
}

// ExitLog is the file beside the host directories of one root where a host
// that ended itself leaves the reason, one JSON line each: its own directory
// is removed as it exits, and a host that vanished without a line here was
// killed from outside or crashed.
const ExitLog = "host-exits.jsonl"

// HostExit is one line of ExitLog.
type HostExit struct {
	Time   time.Time `json:"time"`
	ID     string    `json:"id"`
	Kind   string    `json:"kind,omitempty"`
	PID    int       `json:"pid"`
	Reason string    `json:"reason"`
}

func (h *host) recordExit() {
	h.mu.Lock()
	reason := h.reason
	h.mu.Unlock()
	if reason == "" {
		return
	}
	line, err := json.Marshal(HostExit{Time: time.Now().UTC(), ID: h.cfg.ID, Kind: h.cfg.Kind, PID: os.Getpid(), Reason: reason})
	if err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(filepath.Dir(h.cfg.Dir), ExitLog), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = f.Write(append(line, '\n'))
	_ = f.Close()
}

// helloLimit bounds what a connection may send before authenticating.
const helloLimit = 64 << 10

// capped limits reads to n bytes until uncap; a negative n is no limit.
type capped struct {
	r io.Reader
	n int64
}

func (c *capped) Read(p []byte) (int, error) {
	if c.n == 0 {
		return 0, errors.New("session host: hello too large")
	}
	if c.n > 0 && int64(len(p)) > c.n {
		p = p[:c.n]
	}
	k, err := c.r.Read(p)
	if c.n > 0 {
		c.n -= int64(k)
	}
	return k, err
}
func (c *capped) uncap() { c.n = -1 }

// abandon stops the program for good and lets the host exit, discarding what
// it still holds: nobody will collect it. Releasing also frees a reader blocked
// on a full buffer, which would otherwise keep the host alive forever.
func (h *host) abandon() {
	h.terminate()
	h.mu.Lock()
	h.released = true
	h.cond.Broadcast()
	h.mu.Unlock()
}

func (h *host) handle(raw net.Conn) {
	c := &conn{owner: rand.Text(), c: raw, enc: json.NewEncoder(raw), done: make(chan struct{})}
	defer c.close()
	// Nothing unauthenticated may make the host buffer more than a hello.
	in := &capped{r: raw, n: helloLimit}
	dec := json.NewDecoder(bufio.NewReaderSize(in, 64<<10))
	_ = raw.SetReadDeadline(time.Now().Add(10 * time.Second))
	var hello frame
	if err := dec.Decode(&hello); err != nil || (hello.Op != "hello" && hello.Op != "probe" && hello.Op != "resolve") || subtle.ConstantTimeCompare([]byte(hello.Token), []byte(h.cfg.Token)) != 1 {
		return
	}
	in.uncap()
	if hello.Op == "resolve" {
		// A separate control connection cannot be blocked behind agent output.
		// Only the current attachment may invalidate one of its requests.
		h.mu.Lock()
		current := h.client != nil && hello.Owner != "" && subtle.ConstantTimeCompare([]byte(hello.Owner), []byte(h.client.owner)) == 1
		if current {
			h.resolveLocked(string(hello.Line))
		}
		h.mu.Unlock()
		if !current {
			_ = c.send(frame{Op: "error", Text: ErrSuperseded.Error()})
		} else {
			_ = c.send(frame{Op: "resolved"})
		}
		return
	}
	if hello.Op == "probe" {
		// Inspection only: never supersedes the attached client.
		h.mu.Lock()
		status := frame{Op: "status", Protocol: Protocol, Attached: h.client != nil, Spawned: h.spawned, Exited: h.exited, AgentPID: h.agent}
		h.mu.Unlock()
		_ = c.send(status)
		return
	}
	_ = raw.SetReadDeadline(time.Time{})
	if hello.Protocol != Protocol {
		// Every client speaks the version in this host's record, so terminate
		// and release stay possible across releases; anything else is refused.
		_ = c.send(frame{Op: "error", Protocol: Protocol, Text: ErrIncompatible.Error()})
		return
	}
	h.mu.Lock()
	if old := h.client; old != nil {
		// A newer Runner supersedes an old or half-open one. Tell the old one,
		// so it stands down rather than reporting a lost host; a Runner too busy
		// to read the notice loses its connection anyway (conn.supersede).
		old.supersede()
	}
	h.client = c
	h.console.status("Runner attached")
	if h.terminal != nil {
		// A terminal's output is not evidence to be recorded exactly once: an
		// attaching Runner gets the scrollback in its welcome instead of a
		// replay, so everything recorded so far counts as delivered.
		hello.Ack = h.next
	}
	h.ackLocked(hello.Ack)
	replay, cursor, sent := h.replayLocked(), h.acked, h.sent
	welcome := frame{Op: "welcome", Owner: c.owner, Protocol: Protocol, AgentPID: h.agent, Proxy: h.proxy, Spawned: h.spawned, Exited: h.exited}
	if h.terminal != nil {
		// The snapshot ends exactly where live output begins: each byte is
		// seen once, either here or in a later chunk.
		welcome.Scrollback, welcome.Produced = h.scrollbackLocked(), h.produced
	}
	h.cond.Broadcast()
	h.mu.Unlock()
	if c.send(welcome) != nil {
		h.drop(c)
		return
	}
	go h.pump(c, replay, cursor, sent)
	for {
		var f frame
		if err := dec.Decode(&f); err != nil {
			h.drop(c)
			return
		}
		h.mu.Lock()
		current := h.client == c
		h.mu.Unlock()
		if !current {
			// Superseded: its acknowledgements, proxy upstream and requests
			// belong to a Runner that no longer owns this host.
			h.drop(c)
			return
		}
		switch f.Op {
		case "spawn":
			err := h.spawn(f.Spec)
			if err != nil {
				_ = c.send(frame{Op: "error", Text: err.Error()})
			} else {
				h.mu.Lock()
				pid := h.agent
				h.mu.Unlock()
				_ = c.send(frame{Op: "spawned", AgentPID: pid})
			}
		case "send":
			h.write(f.Line)
		case "resolve":
			h.mu.Lock()
			h.resolveLocked(string(f.Line))
			h.mu.Unlock()
		case "input":
			h.writeInput(f.Data)
		case "resize":
			h.resize(f.Size)
		case "ack":
			h.mu.Lock()
			h.ackLocked(f.Seq)
			h.cond.Broadcast()
			h.mu.Unlock()
		case "upstream":
			h.setUpstream(f.URL)
		case "terminate":
			go h.terminate()
		case "release":
			h.mu.Lock()
			if h.exited || !h.spawned {
				h.released = true
			}
			h.mu.Unlock()
		}
	}
}

func (h *host) drop(c *conn) {
	h.mu.Lock()
	if h.client == c {
		h.client = nil
		h.unattached = time.Now()
		h.upstream = nil // The gateway belonged to the departed Runner.
		h.console.status("Runner detached; the process keeps running")
	}
	h.cond.Broadcast()
	h.mu.Unlock()
	c.close()
}

// replayLocked returns acknowledged-but-unanswered requests, then everything
// unacknowledged, in sequence order. Answered requests are never replayed.
func (h *host) replayLocked() []frame {
	var out []frame
	pending := make([]entry, 0, len(h.open))
	for _, e := range h.open {
		pending = append(pending, e)
	}
	for i := 1; i < len(pending); i++ {
		for j := i; j > 0 && pending[j].seq < pending[j-1].seq; j-- {
			pending[j], pending[j-1] = pending[j-1], pending[j]
		}
	}
	for _, e := range pending {
		out = append(out, frame{Op: "msg", Seq: e.seq, Line: e.line, Redelivered: true})
	}
	return out
}

// pump sends the replay, then every buffered line after the acknowledged cursor,
// then live output, until the client goes away. The exit frame follows the last line.
func (h *host) pump(c *conn, replay []frame, cursor, sent uint64) {
	for _, f := range replay {
		if c.send(f) != nil {
			h.drop(c)
			return
		}
	}
	exitSent := false
	for {
		h.mu.Lock()
		for h.client == c && !h.hasAfterLocked(cursor) && !(h.exited && h.readDone && !exitSent) {
			h.cond.Wait()
		}
		if h.client != c {
			h.mu.Unlock()
			return
		}
		var batch []frame
		for _, e := range h.log {
			if e.seq <= cursor {
				continue
			}
			cursor = e.seq
			if e.request && h.answered[e.id] {
				continue
			}
			batch = append(batch, frame{Op: "msg", Seq: e.seq, Line: e.line, Redelivered: e.seq <= sent})
			if e.seq > h.sent {
				h.sent = e.seq
			}
		}
		var exit *frame
		if h.exited && h.readDone && !exitSent && !h.hasAfterLocked(cursor) {
			outcome := h.outcome
			exit = &frame{Op: "exit", Outcome: &outcome, Text: h.stderr.Text()}
		}
		h.mu.Unlock()
		for _, f := range batch {
			if c.send(f) != nil {
				h.drop(c)
				return
			}
		}
		if exit != nil {
			if c.send(*exit) != nil {
				h.drop(c)
				return
			}
			exitSent = true
		}
	}
}

func (h *host) hasAfterLocked(cursor uint64) bool {
	return len(h.log) > 0 && h.log[len(h.log)-1].seq > cursor
}

func (h *host) ackLocked(seq uint64) {
	if seq > h.next {
		seq = h.next
	}
	if seq <= h.acked {
		return
	}
	h.acked = seq
	keep := h.log[:0]
	for _, e := range h.log {
		if e.seq > seq {
			keep = append(keep, e)
			continue
		}
		h.size -= int64(len(e.line))
		if e.request {
			if h.answered[e.id] {
				delete(h.answered, e.id)
			} else {
				h.open[e.id] = e
			}
		}
	}
	// Do not retain the backing array of acknowledged lines.
	h.log = append([]entry(nil), keep...)
}

func (h *host) record(line []byte) { h.recordOutput(line, nil) }

// recordOutput sequences one line. For a terminal, data is the raw output the
// line carries: it joins the scrollback under the same lock, so a welcome's
// snapshot and the sequence agree on what was already sent.
func (h *host) recordOutput(line, data []byte) {
	id, request, _ := classify(line)
	h.mu.Lock()
	defer h.mu.Unlock()
	for h.size >= h.cfg.BufferLimit && !h.released && !h.gone {
		h.cond.Wait() // Backpressure: the agent blocks on its own stdout.
	}
	if h.size >= h.cfg.BufferLimit+goneSlack && !h.released {
		// Only after gone: what is left in a pipe or a terminal fits in the
		// slack, so this is a descendant that outlived the program.
		if !h.dropped {
			h.dropped = true
			_, _ = h.stderr.Write([]byte("\nsession host: output written after the program exited was dropped: no Runner collected it"))
		}
		return
	}
	if data != nil {
		if h.hungUp {
			return
		}
		h.keepLocked(data)
	}
	h.next++
	e := entry{seq: h.next, line: append(json.RawMessage(nil), line...), id: id, request: request}
	h.log = append(h.log, e)
	h.size += int64(len(e.line))
	h.cond.Broadcast()
}

// resolveLocked forgets a request the agent no longer waits on although
// nothing answered it: the agent resolved it itself, or the turn it belonged
// to ended. Like an answer, it is never redelivered; unlike one, nothing is
// written to the agent. An id the host does not hold is ignored.
func (h *host) resolveLocked(id string) {
	if _, ok := h.open[id]; ok {
		delete(h.open, id)
		return
	}
	for _, e := range h.log {
		if e.request && e.id == id {
			// Not acknowledged yet: skipped by replay, dropped at its ack.
			h.answered[id] = true
			return
		}
	}
}

func (h *host) write(line json.RawMessage) {
	h.console.line(">", line)
	if id, _, response := classify(line); response {
		h.mu.Lock()
		if _, ok := h.open[id]; ok {
			delete(h.open, id)
		} else {
			h.answered[id] = true
		}
		h.mu.Unlock()
	}
	h.mu.Lock()
	if h.stdin != nil {
		h.input = append(h.input, append(append([]byte(nil), line...), '\n'))
	}
	h.mu.Unlock()
	select {
	case h.inputReady <- struct{}{}:
	default:
	}
}

// feed writes queued input to the agent's stdin, in order, for the host's life.
// Once stdin is closed the writes fail and the input is dropped, as it would be
// for a local pipe.
func (h *host) feed(stdin io.Writer) {
	for range h.inputReady {
		h.mu.Lock()
		lines := h.input
		h.input = nil
		h.mu.Unlock()
		for _, line := range lines {
			_, _ = stdin.Write(line)
		}
	}
}

func (h *host) spawn(spec *Spec) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.spawned {
		return errors.New("agent already spawned")
	}
	if spec == nil || spec.Path == "" {
		return errors.New("agent spec required")
	}
	if spec.Terminal != nil {
		return h.spawnTerminalLocked(spec)
	}
	cmd := exec.Command(spec.Path, spec.Args...)
	cmd.Env = spec.Env
	cmd.Dir = spec.Cwd
	var in io.WriteCloser
	var readers []func()
	var closers []*os.File
	fail := func(err error) error {
		if in != nil {
			in.Close()
		}
		for _, f := range closers {
			f.Close()
		}
		return err
	}
	pipe := func() (*os.File, *os.File, error) {
		r, w, err := os.Pipe()
		if err == nil {
			closers = append(closers, r, w)
		}
		return r, w, err
	}
	if spec.Stream {
		// A managed command: no stdin, both streams captured as chunks.
		for _, channel := range []string{"stdout", "stderr"} {
			r, w, err := pipe()
			if err != nil {
				return fail(err)
			}
			if channel == "stdout" {
				cmd.Stdout = w
			} else {
				cmd.Stderr = w
			}
			readers = append(readers, func() { h.readChunks(channel, r) })
		}
	} else {
		var err error
		if in, err = cmd.StdinPipe(); err != nil {
			return fail(err)
		}
		r, w, err := pipe()
		if err != nil {
			return fail(err)
		}
		cmd.Stdout = w
		h.stderr.Redact(spec.Env)
		cmd.Stderr = h.stderr
		readers = append(readers, func() { h.readLines(r) })
	}
	guard, err := processguard.Start(cmd)
	// The child holds the write ends now; the host keeps only the read ends.
	for i := 1; i < len(closers); i += 2 {
		closers[i].Close()
	}
	if err != nil {
		if in != nil {
			in.Close()
		}
		for i := 0; i < len(closers); i += 2 {
			closers[i].Close()
		}
		return err
	}
	h.stdin, h.guard, h.spawned = in, guard, true
	if spec.Stream && spec.StopGraceMs > 0 {
		h.grace = time.Duration(spec.StopGraceMs) * time.Millisecond
	}
	if in != nil {
		go h.feed(in)
	}
	if cmd.Process != nil {
		h.agent = cmd.Process.Pid
	}
	// An agent's own end: what its commands left running goes with it,
	// before the host says the agent has exited (and may itself exit).
	ended, contained := make(chan struct{}), make(chan struct{})
	if h.cfg.Kind == "agent" && cmd.Process != nil {
		go h.containCommands(cmd.Process.Pid, ended, contained)
	} else {
		close(contained)
	}
	h.console.started(spec, h.agent)
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		var wg sync.WaitGroup
		for _, read := range readers {
			wg.Add(1)
			go func() { defer wg.Done(); read() }()
		}
		wg.Wait()
		h.mu.Lock()
		h.readDone = true
		h.cond.Broadcast()
		h.mu.Unlock()
	}()
	go func() {
		var timer *time.Timer
		if spec.MaxDurationMs > 0 {
			timer = time.AfterFunc(time.Duration(spec.MaxDurationMs)*time.Millisecond, func() { _ = guard.Stop() })
		}
		outcome, err := guard.Wait()
		if timer != nil {
			timer.Stop()
		}
		close(ended)
		<-contained
		h.mu.Lock()
		h.gone = true
		h.cond.Broadcast()
		h.mu.Unlock()
		// Escaped descendants can keep output open; do not wait for them forever.
		select {
		case <-readDone:
		case <-time.After(time.Second):
			for i := 0; i < len(closers); i += 2 {
				closers[i].Close()
			}
			<-readDone
			if err == nil {
				err = processguard.ErrCleanupUnconfirmed
			}
		}
		h.mu.Lock()
		h.exited = true
		h.outcome = Outcome(outcome)
		if err != nil && h.outcome.Error == "" {
			h.outcome.Error = err.Error()
		}
		h.cond.Broadcast()
		h.mu.Unlock()
		h.console.exited(h.outcome)
	}()
	return nil
}

// containEvery is how often an agent's process tree is read for the process
// groups its commands run in.
var containEvery = 2 * time.Second

// containCommands keeps the process groups the agent's commands run in
// (toolshell.Ledger): a command that ended leaves nothing running, and when
// the agent ends, neither does any command it started. Claude Code's are
// contained per command by its shell prefix already; this covers an agent
// with no such seam (Codex runs each command as the leader of a group of its
// own) and anything that left the agent's group. The guard stops the
// agent's own group; the host's group is never touched.
func (h *host) containCommands(root int, ended <-chan struct{}, contained chan<- struct{}) {
	defer close(contained)
	skip := []int{syscall.Getpgrp()}
	if group, err := syscall.Getpgid(root); err == nil {
		skip = append(skip, group)
	}
	ledger := toolshell.NewLedger(root, skip...)
	tick := time.NewTicker(containEvery)
	defer tick.Stop()
	report := func(stopped int, when string) {
		if stopped > 0 {
			_, _ = fmt.Fprintf(h.stderr, "\nsession host: stopped %d process(es) %s\n", stopped, when)
		}
	}
	for {
		select {
		case <-ended:
			report(ledger.Close(), "the agent's commands left running when it ended")
			return
		case <-tick.C:
			stopped, _ := ledger.Observe()
			report(stopped, "a finished command of the agent left running")
		}
	}
}

// readLines records an agent's JSONL output, one entry per line.
//
// Only JSON is sequenced: a line is sent to the Runner as raw JSON in a frame,
// so one that is not (a stray print, a debug line) could never be sent, and
// would block every later line and every re-attachment behind it. Such a line
// joins the stderr tail instead, which the exit report carries.
func (h *host) readLines(out *os.File) {
	defer out.Close()
	s := bufio.NewScanner(out)
	s.Buffer(make([]byte, 4096), 16<<20)
	for s.Scan() {
		h.console.line("<", s.Bytes())
		if !json.Valid(s.Bytes()) {
			h.notJSON(s.Bytes())
			continue
		}
		h.record(s.Bytes())
	}
	if err := s.Err(); err != nil && !errors.Is(err, os.ErrClosed) {
		// An unframeable line ends the protocol, as it does for a local pipe.
		_, _ = h.stderr.Write([]byte("\nsession host: agent output unreadable: " + err.Error()))
		h.mu.Lock()
		guard := h.guard
		h.mu.Unlock()
		if guard != nil {
			_ = guard.Stop()
		}
	}
}

// notJSONLimit bounds how much of one non-JSON line the stderr tail keeps.
const notJSONLimit = 512

// notJSON keeps a line that is not JSON as a diagnostic: the stderr tail is
// bounded and redacted, and nothing waits on it. The excerpt is redacted
// before it is cut, so a credential the cut splits cannot escape.
func (h *host) notJSON(line []byte) {
	h.stderr.WriteExcerpt("\nsession host: agent wrote a line that is not JSON: ", line, notJSONLimit)
}

// readChunks records a command's output stream, one entry per read.
func (h *host) readChunks(channel string, out *os.File) {
	defer out.Close()
	buf := make([]byte, ChunkSize)
	for {
		n, err := out.Read(buf)
		if n > 0 {
			line, _ := json.Marshal(Chunk{Channel: channel, Data: buf[:n]})
			h.console.chunk(channel, buf[:n])
			h.record(line)
		}
		if err != nil {
			return
		}
	}
}

// terminate closes the agent's stdin, gives it two seconds, then has the guard
// kill its whole process group, mirroring jsonl.Process.Close.
func (h *host) terminate() {
	h.mu.Lock()
	if !h.stopping {
		h.stoppingSince = time.Now()
	}
	h.stopping = true
	stdin, guard, spawned, terminal, grace := h.stdin, h.guard, h.spawned, h.terminal != nil, h.grace
	if !spawned {
		h.released = true
	}
	h.cond.Broadcast()
	h.mu.Unlock()
	if !spawned {
		return
	}
	if terminal {
		h.hangUp()
		return
	}
	if stdin == nil {
		// A streamed command has no stdin to close. With a grace period its
		// group gets SIGTERM first; without one it is killed at once.
		if grace > 0 && guard.Interrupt() == nil {
			h.awaitExit(grace)
		}
		_ = guard.Stop()
		return
	}
	_ = stdin.Close()
	if h.awaitExit(2 * time.Second) {
		return
	}
	_ = guard.Stop()
}

// awaitExit reports whether the program exited within d.
func (h *host) awaitExit(d time.Duration) bool {
	for deadline := time.Now().Add(d); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		h.mu.Lock()
		exited := h.exited
		h.mu.Unlock()
		if exited {
			return true
		}
	}
	return false
}

func (h *host) setUpstream(raw string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if raw == "" {
		h.upstream = nil
		return
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		h.upstream = nil
		return
	}
	h.upstream = u
}

// ServeHTTP forwards provider traffic to the attached Runner's gateway.
func (h *host) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	upstream, prefix := h.upstream, "/"+h.proxyKey
	h.mu.Unlock()
	if r.URL.Path != prefix && !strings.HasPrefix(r.URL.Path, prefix+"/") {
		http.NotFound(w, r)
		return
	}
	if upstream == nil {
		w.Header().Set("Retry-After", "2")
		http.Error(w, "lazybox Runner gateway unavailable; retry", http.StatusServiceUnavailable)
		return
	}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL.Path = strings.TrimPrefix(p.Out.URL.Path, prefix)
			p.Out.URL.RawPath = ""
			p.SetURL(upstream)
			p.Out.Host = upstream.Host
		},
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			w.Header().Set("Retry-After", "2")
			http.Error(w, "lazybox Runner gateway unavailable; retry", http.StatusServiceUnavailable)
		},
	}
	proxy.ServeHTTP(w, r)
}
