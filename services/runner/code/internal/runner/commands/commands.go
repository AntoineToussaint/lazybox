package commands

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/delivery"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/processguard"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/journal"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sessionhost"
)

type Spec struct {
	WaitPR   string `json:"waitPr,omitempty"`
	WaitHead string `json:"waitHead,omitempty"`
	// ReservedID is assigned by the durable mission intent before command registration.
	ReservedID string `json:"-"`
	// VerificationRoot holds the full disposable manifest for a multi-member check.
	VerificationRoot string `json:"verificationRoot,omitempty"`
	// The CLI classified the actual command arguments when registering this pipe.
	CreatesPullRequest bool `json:"createsPullRequest,omitempty"`
	// The unique active task attempt at registration, if any.
	DeliveryAttempt string `json:"deliveryAttempt,omitempty"`
	// Check is the delivery criterion a `lazybox run --check` or `--needs`
	// declared, resolved against the binding in force when it registered.
	Check *delivery.Check `json:"check,omitempty"`
	// Isolated records that the command owner applied verification isolation.
	Isolated      bool   `json:"isolated,omitempty"`
	MaxDurationMs int64  `json:"maxDurationMs,omitempty"`
	SessionID     string `json:"sessionId"`
	// CollectionID, with no SessionID, makes a workspace run: published from a
	// workspace terminal and shown in every conversation of that workspace.
	CollectionID string `json:"collectionId,omitempty"`
	// TerminalID is the workspace terminal whose credential registered the
	// run; only that credential may publish to it or finish it.
	TerminalID string `json:"terminalId,omitempty"`
	// ShareWith is the conversation whose message box receives the run's
	// compact view once it finishes (`lazybox log --to`).
	ShareWith string `json:"shareWith,omitempty"`
	// Kind, with a CollectionID, makes a managed workspace command the
	// workspace runtime started: "setup", "archive" or "action"; or a hook
	// run (KindHook), which no conversation's console lists.
	Kind string `json:"kind,omitempty"`
	// Action is the runtime entry it runs ("<member>/<name>" for an action,
	// the member for setup and archive); Repository is that member's
	// repository, which identifies "the same action" across workspaces.
	Action     string `json:"action,omitempty"`
	Repository string `json:"repository,omitempty"`
	// StopGraceMs gives the command a graceful stop: Cancel sends SIGTERM to
	// its process group and kills it only after this many milliseconds.
	StopGraceMs int64    `json:"stopGraceMs,omitempty"`
	Title       string   `json:"title"`
	Cwd         string   `json:"cwd"`
	Argv        []string `json:"argv,omitempty"`
	Env         []string `json:"-"`
}

type Status struct {
	ID       string `json:"id"`
	Spec     Spec   `json:"spec"`
	Mode     string `json:"mode"`
	Offset   uint64 `json:"offset"`
	Done     bool   `json:"done"`
	ExitCode *int   `json:"exitCode,omitempty"`
	Signal   string `json:"signal,omitempty"`
	Error    string `json:"error,omitempty"`
	// Report is what a `lazybox run` gave its agent; pipes only.
	Report *Report `json:"report,omitempty"`
	// StartedAt is when the command was registered (Unix milliseconds).
	StartedAt int64 `json:"startedAt,omitempty"`
	// Following: the `lazybox run` that publishes this pipe follows the
	// Runner (FollowPipe), so a stop and a move to the background reach it
	// and the pipe outlives a Runner restart.
	Following bool `json:"following,omitempty"`
	// Background: that run went on in the background (a server or watcher).
	Background bool `json:"background,omitempty"`
	// PID and Ports are what that run last reported: its process (group) and
	// the TCP ports its processes listen on.
	PID   int      `json:"pid,omitempty"`
	Ports []uint32 `json:"ports,omitempty"`
	// Queued says why a managed command has not started yet: it waits for
	// memory (LimitMemory). Empty once it starts, and for every other command.
	Queued string `json:"queued,omitempty"`
}

// CanBackground reports a `lazybox run` still in the foreground that the
// Runner can move to the background.
func (state Status) CanBackground() bool {
	return state.Mode == "pipe" && state.Following && !state.Background && !state.Done
}

// Report compares what a `lazybox run` gave its agent with what the command
// printed. The exit status is the command's own, reported by the CLI that ran
// it: a pipe's capture alone never observes one.
type Report struct {
	ExitCode    int    `json:"exitCode"`
	OutputBytes uint64 `json:"outputBytes"`
	AgentBytes  uint64 `json:"agentBytes"`
	Filter      string `json:"filter,omitempty"`
	OutputPath  string `json:"outputPath,omitempty"`
	// AgentView is the compact view itself, kept for a workspace run so a
	// person can hand it to a conversation. Bounded by MaxAgentView.
	AgentView string `json:"agentView,omitempty"`
	// Piped: the output came through `lazybox log`, so ExitCode is not the
	// producer's.
	Piped bool `json:"piped,omitempty"`
	// Observation is what a --check or --needs run observed, saved with its
	// completion so a Runner restart replays it into the delivery journal
	// (delivery.Store) with the candidate it ran on; DeliveryError says why
	// a check run observed nothing.
	Observation   *delivery.Observation `json:"observation,omitempty"`
	DeliveryError string                `json:"deliveryError,omitempty"`
}

// MaxAgentView bounds the compact view a report may carry: gortk bounds its
// own view to 32 KiB, so this leaves room for the header and notes.
const MaxAgentView = 64 << 10

type Output struct {
	Type    string  `json:"type"`
	Channel string  `json:"channel,omitempty"`
	Offset  uint64  `json:"offset"`
	Data    []byte  `json:"data,omitempty"`
	Status  *Status `json:"status,omitempty"`
	// Host is the session host running a managed command (on "registered").
	Host string `json:"host,omitempty"`
	// Seq is the host's sequence number of this output (on "output"): the
	// cursor a re-attaching Runner resumes after.
	Seq uint64 `json:"seq,omitempty"`
	// Request is what the Runner asked of a followed run (on "request"):
	// requestStop or requestBackground. Recorded before it is asked, so the
	// next Runner still asks it if this one restarts before the run polls.
	Request string `json:"request,omitempty"`
}

// What the Runner asks of a followed run (Output.Request).
const (
	requestStop       = "stop"
	requestBackground = "background"
)

type Command struct {
	mu       sync.Mutex
	status   Status
	spool    *spool
	process  *processguard.Guard
	finished chan struct{}
	once     sync.Once

	// A hosted command runs in a session host and outlives the Runner.
	host        *sessionhost.Client
	hostID      string
	hostRoot    string
	hostBackend sessionhost.Backend
	// recordedHost is the host a finished command ran in, as its journal
	// recorded it: what to check when its stop was never confirmed.
	recordedHost string
	seq          uint64
	detaching    bool
	following    chan struct{}

	// A followed pipe: what the Runner asks of its `lazybox run`, the channel
	// closed to wake a waiting FollowPipe, and when the run was last heard.
	stopRequested       bool
	backgroundRequested bool
	wake                chan struct{}
	lastSeen            time.Time
	// lastPublished is when a pipe last received output (or was
	// registered): an unfollowed pipe that stays silent is ended
	// (pipeIdle).
	lastPublished time.Time

	// A command queued for memory (memory.go): withdrawn once it was stopped
	// while it waited, launching from when it left the queue until its
	// process or host exists.
	withdrawn, launching bool
	// ended runs once the command is done: it lets the next queued one start.
	ended func()
}

type Manager struct {
	mu       sync.Mutex
	dir      string
	limit    int64
	maxLive  int
	hostRoot string
	backend  sessionhost.Backend
	items    map[string]*Command
	closed   bool
	// starting counts hosted starts between registration and their first
	// follow: shutdown waits for them, or it would see a command with no host
	// yet and miss the program that starts a moment later.
	starting sync.WaitGroup
	// quit ends the watch on followed pipes (watchFollowers).
	quit chan struct{}
	// spools keeps the few finished commands' journals being read open.
	spools *spoolPool

	// The memory its managed commands may hold between them, what measures
	// it, and the commands waiting for it, first asked first (memory.go).
	memory uint64
	probe  MemoryProbe
	queue  []queued
	// pump wakes the start of queued commands: a command ended.
	pump chan struct{}
}

// followSilence is how long a followed pipe may go without hearing from its
// `lazybox run` (which asks at least every 25 seconds) before it is ended.
var followSilence = 90 * time.Second

// pipeIdle is how long an unfollowed pipe (`lazybox log`, a terminal's run)
// may receive nothing before it is ended: abandoned registrations do not
// hold live slots for ever. One that never received anything goes sooner
// than a quiet log that did.
var pipeIdle = struct{ Never, After time.Duration }{Never: 15 * time.Minute, After: 6 * time.Hour}

// MaxOpenPipes bounds the pipes one execution, or one terminal, has open at
// once: each holds a live slot of the registry and a capture file.
const MaxOpenPipes = 16

// beforeSpawn is a test seam: it runs just before a hosted command spawns.
var beforeSpawn = func() {}

func New(dir string, perCommandBudget int64) (*Manager, error) {
	return NewWithLimit(dir, perCommandBudget, 0)
}

// NewWithLimit bounds live commands and capture streams. Zero selects the
// existing 128-command default; negative values are invalid, never unlimited.
// Its managed commands stop with the Runner.
func NewWithLimit(dir string, perCommandBudget int64, maxLive int) (*Manager, error) {
	return NewHosted(dir, perCommandBudget, maxLive, "")
}

// NewHosted runs every managed command in its own session host under hostRoot,
// so a command outlives the Runner that started it. It re-attaches to the hosts
// of commands a previous Runner left running and resumes their capture exactly
// after the last chunk it recorded. If opening fails, the commands it had
// already re-attached are detached again, never stopped: a Runner that cannot
// start does not take running work down with it.
func NewHosted(dir string, perCommandBudget int64, maxLive int, hostRoot string) (*Manager, error) {
	return NewHostedOn(dir, perCommandBudget, maxLive, hostRoot, nil)
}

// NewHostedOn is NewHosted with the backend that starts new command hosts (the
// default session host when nil). Hosts any backend started are re-attached.
func NewHostedOn(dir string, perCommandBudget int64, maxLive int, hostRoot string, backend sessionhost.Backend) (*Manager, error) {
	if hostRoot != "" && !filepath.IsAbs(hostRoot) {
		return nil, errors.New("command host root must be absolute")
	}
	if maxLive < 0 {
		return nil, errors.New("live command limit must not be negative")
	}
	if maxLive == 0 {
		maxLive = 128
	}
	if perCommandBudget < 4096 {
		return nil, errors.New("command budget must be >=4096 bytes")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	m := &Manager{dir: dir, limit: perCommandBudget, maxLive: maxLive, hostRoot: hostRoot, backend: sessionhost.Use(backend), items: map[string]*Command{}, quit: make(chan struct{}), spools: &spoolPool{keep: keepOpen}, pump: make(chan struct{}, 1)}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		// A finished command is read from the ends of its journal: a Runner
		// with thousands of old commands starts without reading their output.
		state, host, finished := finishedFromEnds(path)
		if !finished {
			// Anything else is replayed in full: a command that may still run.
			var r replay
			spool, err := journal.OpenExisting(path, perCommandBudget, journal.Each(r.apply))
			if err != nil {
				m.Detach()
				return nil, err
			}
			_ = spool.Dispose()
			state, host = r.state, r.host
			if state.ID == "" {
				continue
			}
			if !state.Done && host != "" {
				spool, err := m.openSpool(path, state)
				if err != nil {
					m.Detach()
					return nil, err
				}
				c := &Command{spool: spool, status: state, finished: make(chan struct{}), hostID: host, hostRoot: hostRoot, hostBackend: m.backend, seq: r.seq, ended: m.wakeQueue}
				m.items[state.ID] = c
				c.adopt()
				continue
			}
			if !state.Done && state.Mode == "pipe" && state.Following {
				// A `lazybox run` that follows the Runner keeps publishing after
				// the restart; if it stopped too, watchFollowers ends the pipe.
				spool, err := m.openSpool(path, state)
				if err != nil {
					m.Detach()
					return nil, err
				}
				m.items[state.ID] = &Command{spool: spool, status: state, finished: make(chan struct{}), wake: make(chan struct{}), lastSeen: time.Now(), stopRequested: r.stopRequested, backgroundRequested: r.backgroundRequested}
				continue
			}
			if !state.Done {
				state.Done = true
				state.Error = ErrOwnershipUnconfirmed.Error()
				if state.Queued != "" {
					// It never left the queue: nothing of it ran.
					state.Queued, state.Error = "", ErrNeverStarted.Error()
				}
			}
		}
		// Settled since: checked stopped, or the person said so (settle.go).
		if state.OwnershipUnconfirmed() {
			if note, ok := m.settledNote(state.ID); ok {
				state.Error = note
			}
		}
		// Its journal is opened when it is read (spool), not held open here.
		c := &Command{spool: m.spools.finishedSpool(path, perCommandBudget), status: state, finished: make(chan struct{}), recordedHost: host}
		close(c.finished)
		c.once.Do(func() {})
		m.items[state.ID] = c
	}
	// Stop legacy verification commands: their unrestricted authority cannot
	// survive an upgrade to isolated verification. Ordinary commands still outlive it.
	for _, command := range m.items {
		state := command.Status()
		if state.Spec.Kind == "verification" && !state.Spec.Isolated && !state.Done {
			_ = command.Cancel()
		}
	}
	// The limits are read here, not in the goroutine: a test that shortens them
	// for its own Manager would otherwise race with every earlier Manager's watcher.
	go m.watchFollowers(followSilence, pipeIdle)
	return m, nil
}

// watchFollowers ends a followed pipe whose `lazybox run` went silent: its
// CLI was killed, or the machine slept through it.
func (m *Manager) watchFollowers(silence time.Duration, idleLimits struct{ Never, After time.Duration }) {
	tick := time.NewTicker(silence / 6)
	defer tick.Stop()
	for {
		select {
		case <-m.quit:
			return
		case <-tick.C:
		}
		m.mu.Lock()
		var silent, idle []*Command
		for _, c := range m.items {
			c.mu.Lock()
			if c.status.Following && !c.status.Done && !c.detaching && time.Since(c.lastSeen) > silence {
				silent = append(silent, c)
			}
			if c.status.Mode == "pipe" && !c.status.Following && !c.status.Done && !c.detaching && !c.lastPublished.IsZero() {
				limit := idleLimits.After
				if c.status.Offset == 0 {
					limit = idleLimits.Never
				}
				if time.Since(c.lastPublished) > limit {
					idle = append(idle, c)
				}
			}
			c.mu.Unlock()
		}
		m.mu.Unlock()
		for _, c := range silent {
			c.complete(nil, "", errors.New("its lazybox run stopped reporting: the command may still be running outside Lazybox"), nil)
		}
		for _, c := range idle {
			c.complete(nil, "", errors.New("nothing was published to it for a long time, so Lazybox closed it; publish again with a new lazybox log"), nil)
		}
	}
}

func ID() string { return rand.Text() }

// maxErrorText bounds the error a completion records, so it fits the reserve.
const maxErrorText = 4 << 10

// reserveFor is the part of a command's journal budget kept for what ends
// it (journal.Reserve): its stop and background requests and its completion,
// which repeats its status, with an exit, an error and, for a pipe, a report.
// Output that fills the journal then still leaves room to record how the
// command ended. At most a quarter of the budget.
func reserveFor(limit int64, state Status) int64 {
	completion, _ := json.Marshal(Output{Type: "completed", Offset: math.MaxUint64, Status: ptr(state)})
	record, _ := json.Marshal(journal.Record{Sequence: math.MaxUint64, Time: time.Now(), Value: completion})
	reserve := int64(len(record)) + maxErrorText + 4<<10
	if state.Mode == "pipe" {
		// The compact view, escaped (MaxAgentView), and the rest of a report.
		reserve += 2*MaxAgentView + 4<<10
	}
	return min(reserve, limit/4)
}

// openSpool opens a command's journal at path for writing, with its reserve.
func (m *Manager) openSpool(path string, state Status) (*spool, error) {
	j, err := journal.Open(path, m.limit, journal.Reserve(reserveFor(m.limit, state)))
	if err != nil {
		return nil, err
	}
	return m.spools.liveSpool(path, m.limit, j), nil
}

func (m *Manager) Register(spec Spec) (*Command, error) { return m.register(spec, nil, "") }

// admitLocked refuses a command the registry cannot take now.
func (m *Manager) admitLocked() error {
	active := 0
	for _, c := range m.items {
		state := c.Status()
		if !state.Done || state.CleanupUnconfirmed() {
			active++
		}
	}
	if m.closed || active >= m.maxLive {
		return errors.New("command registry closed or capacity exhausted")
	}
	return nil
}

// admitPipeLocked refuses a pipe past MaxOpenPipes open for its execution
// or its terminal.
func (m *Manager) admitPipeLocked(spec Spec) error {
	if len(spec.Argv) > 0 || (spec.SessionID == "" && spec.TerminalID == "") {
		return nil
	}
	open := 0
	for _, c := range m.items {
		c.mu.Lock()
		s := c.status
		c.mu.Unlock()
		if s.Mode != "pipe" || s.Done {
			continue
		}
		if (spec.SessionID != "" && s.Spec.SessionID == spec.SessionID) || (spec.TerminalID != "" && s.Spec.TerminalID == spec.TerminalID) {
			open++
		}
	}
	if open >= MaxOpenPipes {
		return fmt.Errorf("%d consoles are already open here; let one finish (or stop it) before starting another", MaxOpenPipes)
	}
	return nil
}

// register records a new command: with the host that will run it, or, for
// one that waits for memory, with why it is queued.
func (m *Manager) register(spec Spec, host *sessionhost.Client, queued string) (*Command, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.admitLocked(); err != nil {
		return nil, err
	}
	if spec.Kind == KindRunner {
		if spec.SessionID != "" || spec.CollectionID != "" || len(spec.Argv) == 0 || spec.TerminalID != "" || spec.ShareWith != "" || len(spec.Title) > 256 {
			return nil, errors.New("a Runner command is a program of no session or workspace, with a bounded title")
		}
	} else if (spec.SessionID == "") == (spec.CollectionID == "") || len(spec.Title) > 256 {
		return nil, errors.New("a session or a workspace (not both) and a bounded title required")
	}
	if spec.SessionID != "" && (spec.TerminalID != "" || spec.ShareWith != "") {
		return nil, errors.New("only a workspace run comes from a terminal or is shared")
	}
	if spec.Kind == "verification" && (spec.SessionID == "" || spec.Action == "" || len(spec.Argv) == 0) {
		return nil, errors.New("verification commands require a reviewer session, recipe identity and argv")
	}
	// A hook run (POWER.md) is a program or, for a webhook, a pipe the Runner
	// writes the request's log to.
	if spec.CollectionID != "" && spec.Kind != KindHook && (len(spec.Argv) > 0) != (spec.Kind != "") {
		return nil, errors.New("a workspace run is a pipe, a workspace command has a kind")
	}
	if spec.Kind != "" && (spec.Kind != "setup" && spec.Kind != "archive" && spec.Kind != "action" && spec.Kind != KindHook && spec.Kind != KindRunner && spec.Kind != "verification" && spec.Kind != "integration" || spec.TerminalID != "" || spec.ShareWith != "") {
		return nil, errors.New("invalid workspace command")
	}
	if spec.StopGraceMs < 0 || spec.StopGraceMs > 60_000 {
		return nil, errors.New("stop grace must be within a minute")
	}
	if err := m.admitPipeLocked(spec); err != nil {
		return nil, err
	}
	id := spec.ReservedID
	if id == "" {
		id = ID()
	} else if spec.Kind != "verification" || filepath.Base(id) != id || strings.ContainsAny(id, "./\\") || m.items[id] != nil {
		return nil, errors.New("invalid or already registered verification command ID")
	}
	status := Status{ID: id, Spec: spec, Mode: "pipe", StartedAt: time.Now().UnixMilli(), Queued: queued}
	if len(spec.Argv) > 0 {
		status.Mode = "managed"
	}
	spool, err := m.openSpool(filepath.Join(m.dir, id+".jsonl"), status)
	if err != nil {
		return nil, err
	}
	c := &Command{spool: spool, finished: make(chan struct{}), status: status, hostRoot: m.hostRoot, hostBackend: m.backend, wake: make(chan struct{}), ended: m.wakeQueue}
	if status.Mode == "pipe" {
		c.lastPublished = time.Now()
	}
	if host != nil {
		c.hostID = host.ID()
	}
	if _, err = spool.Append(Output{Type: "registered", Status: ptr(c.status), Host: c.hostID}); err != nil {
		spool.Dispose()
		return nil, err
	}
	if host != nil {
		m.starting.Add(1) // Under m.mu with closed checked: shutdown cannot miss it.
	}
	m.items[id] = c
	return c, nil
}

func ptr(s Status) *Status {
	s.Spec.Env = nil
	if s.Report != nil {
		report := *s.Report
		s.Report = &report
	}
	return &s
}
func (m *Manager) Get(id string) (*Command, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.items[id]
	if !ok {
		return nil, os.ErrNotExist
	}
	return c, nil
}
func (m *Manager) List(session string) []Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Status{}
	for _, c := range m.items {
		s := c.Status()
		if session == "" || s.Spec.SessionID == session {
			out = append(out, s)
		}
	}
	return out
}

// ListWorkspace returns a workspace's runs: pipes published from its
// terminals, which belong to no single conversation.
func (m *Manager) ListWorkspace(collectionID string) []Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Status{}
	for _, c := range m.items {
		if s := c.Status(); collectionID != "" && s.Spec.SessionID == "" && s.Spec.CollectionID == collectionID && s.Spec.Kind != KindHook {
			out = append(out, s)
		}
	}
	return out
}

// ClaimShare takes a shared run for one message box. Only the first call
// returns true, across Runner restarts: the claim is a file created once.
func (m *Manager) ClaimShare(id string) (bool, error) {
	c, err := m.Get(id)
	if err != nil {
		return false, err
	}
	state := c.Status()
	if state.Spec.ShareWith == "" || !state.Done {
		return false, nil
	}
	f, err := os.OpenFile(filepath.Join(m.dir, id+".shared"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, f.Close()
}
func (c *Command) Status() Status { c.mu.Lock(); defer c.mu.Unlock(); return *ptr(c.status) }

func (c *Command) write(channel string, data []byte, expected *uint64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.detaching {
		return errors.New("the Runner is restarting; publish again in a moment")
	}
	if c.status.Done || c.status.Error != "" {
		return errors.New("command capture is complete or failed")
	}
	if len(data) > 32<<10 {
		return errors.New("output chunk exceeds 32 KiB")
	}
	if expected != nil && *expected != c.status.Offset {
		return fmt.Errorf("output offset mismatch: retained %d", c.status.Offset)
	}
	if _, err := c.spool.Append(Output{Type: "output", Channel: channel, Offset: c.status.Offset, Data: data}); err != nil {
		c.status.Error = "capture failed: " + err.Error()
		return err
	}
	c.status.Offset += uint64(len(data))
	if c.status.Mode == "pipe" {
		c.lastPublished = time.Now()
	}
	return nil
}

func (c *Command) Publish(offset uint64, data []byte) error {
	if c.Status().Mode != "pipe" {
		return errors.New("managed command cannot accept pipe publication")
	}
	return c.write("merged", data, &offset)
}

func (c *Command) finish(exit *int, signal string, cause error) { c.complete(exit, signal, cause, nil) }

func (c *Command) complete(exit *int, signal string, cause error, report *Report) {
	c.completeThen(exit, signal, cause, report, nil)
}

// completeThen runs recorded, if any, once the completion was appended to
// the journal (written says whether it is there), before waiters see the
// command done. The completion uses the journal's reserve: output that filled
// the journal does not keep it from being recorded.
func (c *Command) completeThen(exit *int, signal string, cause error, report *Report, recorded func(written bool)) {
	c.once.Do(func() {
		c.mu.Lock()
		c.status.Done = true
		c.status.Queued = ""
		c.status.ExitCode = exit
		c.status.Signal = signal
		c.status.Report = report
		if cause != nil {
			c.status.Error = cause.Error()
		}
		if len(c.status.Error) > maxErrorText {
			c.status.Error = strings.ToValidUTF8(c.status.Error[:maxErrorText], "") + "…"
		}
		_, err := c.spool.AppendReserved(Output{Type: "completed", Offset: c.status.Offset, Status: ptr(c.status)})
		if err != nil && c.status.Error == "" {
			c.status.Error = "capture completion failed: " + err.Error()
		}
		c.mu.Unlock()
		_ = c.spool.Close()
		if recorded != nil {
			recorded(err == nil)
		}
		close(c.finished)
		if c.ended != nil {
			c.ended()
		}
	})
}

// FinishPipe establishes capture EOF, never an upstream process exit status.
func (c *Command) FinishPipe(cause error) error { return c.FinishPipeWith(cause, nil) }

// FinishPipeWith also records what a `lazybox run` gave its agent. The report
// is kept beside the status, not as its exit code: the Runner did not observe
// the process.
func (c *Command) FinishPipeWith(cause error, report *Report) error {
	return c.FinishPipeSignalled(cause, "", report)
}

// FinishPipeSignalled is FinishPipeWith for a run whose command a signal ended
// (a stop), as its `lazybox run` saw it.
func (c *Command) FinishPipeSignalled(cause error, signal string, report *Report) error {
	if c.Status().Mode != "pipe" {
		return errors.New("managed command owns its completion")
	}
	if report != nil {
		copied := *report
		report = &copied
		if len(report.AgentView) > MaxAgentView {
			return errors.New("the agent view exceeds 64 KiB")
		}
	}
	if len(signal) > 32 {
		return errors.New("invalid signal name")
	}
	c.complete(nil, signal, cause, report)
	return nil
}

// FollowUpdate is what a `lazybox run` reports when it follows its pipe.
type FollowUpdate struct {
	Background bool
	PID        int
	Ports      []uint32
}

// FollowReply is what the Runner asks of it: stop the command, or move it to
// the background; Offset is the output the Runner holds.
type FollowReply struct {
	Stop, Background bool
	Offset           uint64
}

// MaxFollowWait bounds one FollowPipe wait.
const MaxFollowWait = 30 * time.Second

// ErrRestarting means the Runner is handing its commands to the next one: a
// `lazybox run` asks again in a moment.
var ErrRestarting = errors.New("the Runner is restarting; ask again in a moment")

// ErrEnded means Lazybox ended the pipe (it was stopped, its conversation
// deleted, or the Runner closed): nobody follows the command any more.
var ErrEnded = errors.New("command capture is complete or failed")

// Follow records a `lazybox run`'s state and waits up to wait for a request
// (CancelCommand, RequestBackground). The first call makes the pipe followed.
func (c *Command) Follow(ctx context.Context, update FollowUpdate, wait time.Duration) (FollowReply, error) {
	if len(update.Ports) > 64 || update.PID < 0 {
		return FollowReply{}, errors.New("invalid run state")
	}
	wait = min(max(wait, 0), MaxFollowWait)
	c.mu.Lock()
	if c.status.Mode != "pipe" {
		c.mu.Unlock()
		return FollowReply{}, errors.New("only a pipe is followed")
	}
	if c.detaching {
		c.mu.Unlock()
		return FollowReply{}, ErrRestarting
	}
	if c.status.Done {
		c.mu.Unlock()
		return FollowReply{}, ErrEnded
	}
	if c.wake == nil {
		c.wake = make(chan struct{})
	}
	c.lastSeen = time.Now()
	if update.Background {
		c.backgroundRequested = false
	}
	ports := append([]uint32(nil), update.Ports...)
	slices.Sort(ports)
	if !c.status.Following || c.status.Background != update.Background || c.status.PID != update.PID || !slices.Equal(c.status.Ports, ports) {
		c.status.Following, c.status.Background, c.status.PID, c.status.Ports = true, update.Background, update.PID, ports
		if _, err := c.spool.Append(Output{Type: "status", Offset: c.status.Offset, Status: ptr(c.status)}); err != nil {
			c.mu.Unlock()
			return FollowReply{}, err
		}
	}
	reply := func() FollowReply {
		return FollowReply{Stop: c.stopRequested, Background: c.backgroundRequested && !c.status.Background, Offset: c.status.Offset}
	}
	if r := reply(); r.Stop || r.Background || wait == 0 {
		c.mu.Unlock()
		return r, nil
	}
	wake := c.wake
	c.mu.Unlock()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-wake:
	case <-c.finished:
	case <-timer.C:
	case <-ctx.Done():
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lastSeen = time.Now()
	return reply(), nil
}

// StopRequested reports that the run was asked to stop (CancelCommand): its
// end is what someone asked for, not news.
func (c *Command) StopRequested() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stopRequested
}

// RequestBackground asks a foreground `lazybox run` to move to the background.
func (c *Command) RequestBackground() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.status.CanBackground() {
		return errors.New("only a lazybox run still in the foreground can move to the background")
	}
	return c.requestLocked(requestBackground)
}

// requestLocked asks a followed run for request; it gets it when it next asks
// (Follow). The request is recorded first, so a Runner restart in between
// does not lose it. If recording fails it is still asked of the run, and the
// error says a restart would lose it.
func (c *Command) requestLocked(request string) error {
	asked := &c.stopRequested
	if request == requestBackground {
		asked = &c.backgroundRequested
	}
	var err error
	if !*asked {
		if _, err = c.spool.AppendReserved(Output{Type: "request", Offset: c.status.Offset, Request: request}); err != nil {
			err = fmt.Errorf("the run is asked, but a Runner restart before it asks would lose the request: %w", err)
		}
	}
	*asked = true
	c.wakeLocked()
	return err
}

func (c *Command) wakeLocked() {
	if c.wake != nil {
		close(c.wake)
	}
	c.wake = make(chan struct{})
}

// PID is the managed command's process (its group leader), or what a
// followed run reported; 0 when not known.
func (c *Command) PID() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.host != nil:
		return c.host.AgentPID()
	case c.process != nil:
		return c.process.PID()
	}
	return c.status.PID
}

type writer struct {
	c       *Command
	channel string
}

func (w writer) Write(p []byte) (int, error) {
	total := 0
	for len(p) > 0 {
		n := len(p)
		if n > 32<<10 {
			n = 32 << 10
		}
		if err := w.c.write(w.channel, p[:n], nil); err != nil {
			_ = w.c.Cancel()
			return total, err
		}
		total += n
		p = p[n:]
	}
	return total, nil
}

func (m *Manager) Start(spec Spec) (*Command, error) {
	if len(spec.Argv) == 0 || !filepath.IsAbs(spec.Cwd) {
		return nil, errors.New("managed command requires argv and absolute cwd")
	}
	if spec.Kind == "verification" {
		var err error
		spec, err = isolateVerification(spec)
		if err != nil {
			return nil, err
		}
	}
	// A command there is no memory for waits, registered, and starts later.
	if c, err := m.queueForMemory(spec); c != nil || err != nil {
		return c, err
	}
	if m.hostRoot != "" {
		return m.startHosted(spec)
	}
	c, err := m.Register(spec)
	if err != nil {
		return nil, err
	}
	m.run(c, spec)
	return c, nil
}

// startHosted records the command with its host before the host runs anything,
// so a Runner that dies at any point leaves a record its successor can adopt.
func (m *Manager) startHosted(spec Spec) (*Command, error) {
	// Refuse before launching a host that registration would then refuse.
	m.mu.Lock()
	err := m.admitLocked()
	m.mu.Unlock()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	host, launchErr := m.backend.Launch(ctx, m.hostRoot, sessionhost.Options{Kind: "command", Owner: spec.SessionID, Label: Label(spec)})
	c, err := m.register(spec, host, "")
	if err != nil {
		if host != nil {
			_ = m.backend.Stop(ctx, m.hostRoot, host.ID())
		}
		return nil, err
	}
	if host != nil {
		defer m.starting.Done()
	}
	if launchErr != nil {
		c.finish(nil, "", fmt.Errorf("start failed: %w", launchErr))
		return c, nil
	}
	m.mu.Lock()
	closed := m.closed
	m.mu.Unlock()
	if closed {
		_ = m.backend.Stop(ctx, m.hostRoot, host.ID())
		c.finish(nil, "", errors.New("runner closed before command start"))
		return c, nil
	}
	beforeSpawn()
	err = host.Spawn(ctx, sessionhost.Spec{Path: spec.Argv[0], Args: spec.Argv[1:], Env: spec.Env, Cwd: spec.Cwd, Stream: true, StopGraceMs: spec.StopGraceMs, MaxDurationMs: spec.MaxDurationMs})
	if err != nil {
		_ = m.backend.Stop(ctx, m.hostRoot, host.ID())
		c.finish(nil, "", fmt.Errorf("start failed: %w", err))
		return c, nil
	}
	c.follow(host)
	return c, nil
}

// adopt re-attaches to the host a previous Runner left running. A command whose
// host cannot be adopted is stopped; if even that fails its cleanup is unconfirmed.
func (c *Command) adopt() {
	if c.hostRoot == "" {
		c.finish(nil, "", processguard.ErrCleanupUnconfirmed)
		return
	}
	if host := c.reattach("after a Runner restart"); host != nil {
		c.follow(host)
	}
}

// reattach attaches to the command's host again, resuming after the last
// chunk recorded: after a Runner restart, or after this Runner's connection
// to it was lost (when names which). A command whose host is gone is finished
// as of unknown outcome (the host's exit killed its group); one whose host
// cannot be adopted is stopped. It returns nil once the command is finished.
func (c *Command) reattach(when string) *sessionhost.Client {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c.mu.Lock()
	seq := c.seq
	c.mu.Unlock()
	host, err := c.hostBackend.Attach(ctx, c.hostRoot, c.hostID, seq)
	// A host that dies as it is attached to drops the connection, and one that
	// is fine can: neither says the command must be stopped. Ask again.
	for i := 0; i < attachRetries && sessionhost.Dropped(err); i++ {
		time.Sleep(attachRetryDelay)
		host, err = c.hostBackend.Attach(ctx, c.hostRoot, c.hostID, seq)
	}
	var cause string
	switch {
	case err == nil && host.Spawned():
		return host
	case err == nil:
		_ = host.Detach()
		cause = "command did not start before the Runner restarted"
	case sessionhost.Gone(err):
		c.finishGone()
		return nil
	default:
		cause = "command stopped: its session host could not be adopted " + when
	}
	c.stopHost(ctx, cause)
	return nil
}

// How often, and how far apart, a dropped connection to a host is made again.
const (
	attachRetries    = 5
	attachRetryDelay = 50 * time.Millisecond
)

// finishGone finishes a command whose host no longer exists. A host's exit
// kills the command's group (processguard): the command is gone, and its exit
// status with it.
func (c *Command) finishGone() {
	_ = c.hostBackend.Forget(c.hostRoot, c.hostID)
	c.finish(nil, "", errors.New("command outcome unknown: its session host exited while no Runner was attached"))
}

// stopHost stops a command this Runner cannot supervise and finishes it with
// cause, as of unknown outcome if its host was gone already, or as
// unconfirmed if the stop is not confirmed.
func (c *Command) stopHost(ctx context.Context, cause string) {
	err := c.hostBackend.Stop(ctx, c.hostRoot, c.hostID)
	if sessionhost.Gone(err) {
		c.finishGone()
		return
	}
	if err != nil {
		cause = processguard.ErrCleanupUnconfirmed.Error()
	}
	c.finish(nil, "", errors.New(cause))
}

// maxReconnects bounds the attempts to re-attach a host whose connection
// keeps ending before anything arrives on it.
const maxReconnects = 3

// reconnect handles a connection to the command's host that ended without the
// host saying why (not superseded, not this Runner detaching). The host may
// well be alive, and its command with it: finishing the command here would
// call it done while it runs, and the next Runner's sweep would then stop it
// as an orphan. So the command is re-attached, as a restart would.
//
// The host's own "attached" is no reason to stand down: it counts this
// Runner's dead connection as attached until it reads its close. Attaching
// supersedes such a stale client. Another Runner cannot hold the host: this
// one holds the state lock, so it is the only legitimate client.
// attempt counts the reconnections since anything last arrived. It returns
// the new connection, or nil once the command is settled here.
func (c *Command) reconnect(lost *sessionhost.Client, attempt int) *sessionhost.Client {
	_ = lost.Detach()
	if attempt > maxReconnects {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		c.stopHost(ctx, "command stopped: its session host connection kept failing")
		return nil
	}
	host := c.reattach("after its connection was lost")
	if host == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.detaching {
		// This Runner is leaving the command to the next one meanwhile.
		_ = host.Detach()
		return nil
	}
	c.host = host
	return host
}

// follow records the host's chunks, acknowledging each only once it is in the
// command's journal, until the command exits or the Runner detaches.
func (c *Command) follow(host *sessionhost.Client) {
	c.mu.Lock()
	c.host = host
	c.following = make(chan struct{})
	done := c.following
	c.mu.Unlock()
	go func() {
		defer close(done)
		attempts := 0
		for {
			m, exit, err := host.Next(context.Background())
			if err != nil {
				c.mu.Lock()
				detaching := c.detaching
				superseded := errors.Is(err, sessionhost.ErrSuperseded)
				c.mu.Unlock()
				if superseded {
					// Another Runner adopted the command: it owns the journal now.
					c.handOver()
					return
				}
				if detaching {
					return
				}
				attempts++
				if host = c.reconnect(host, attempts); host == nil {
					return
				}
				continue
			}
			attempts = 0
			if exit != nil {
				var cause error
				if exit.Outcome.Error != "" {
					cause = errors.New(exit.Outcome.Error)
				}
				// The outcome is recorded before the host may discard it. The host
				// exits on its own once released, a moment later; its record goes
				// first, so that once the command is done no inventory, stop or
				// orphan sweep finds the host still listed.
				settled := false
				retire := func(written bool) {
					settled = true
					if !written {
						// Not recorded: the host keeps the exit, and the next
						// Runner, adopting the command, collects it again.
						_ = host.Detach()
						return
					}
					_ = host.Release()
					_ = host.Detach()
					_ = c.hostBackend.Forget(c.hostRoot, host.ID())
				}
				c.completeThen(exitCode(processguard.Outcome(exit.Outcome)), exit.Outcome.Signal, cause, nil, retire)
				if !settled {
					retire(true) // Completed earlier on another path.
				}
				return
			}
			var chunk sessionhost.Chunk
			if err = json.Unmarshal(m.Line, &chunk); err != nil || (chunk.Channel != "stdout" && chunk.Channel != "stderr") {
				_ = host.Terminate()
				continue
			}
			if err = c.record(chunk.Channel, chunk.Data, m.Seq); err != nil {
				_ = host.Terminate()
				continue
			}
			_ = host.Ack(m.Seq)
		}
	}()
}

// record appends one hosted chunk, skipping one this journal already holds.
func (c *Command) record(channel string, data []byte, seq uint64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if seq <= c.seq {
		return nil
	}
	if c.status.Done || c.status.Error != "" {
		return errors.New("command capture is complete or failed")
	}
	if _, err := c.spool.Append(Output{Type: "output", Channel: channel, Offset: c.status.Offset, Data: data, Seq: seq}); err != nil {
		c.status.Error = "capture failed: " + err.Error()
		return err
	}
	c.status.Offset += uint64(len(data))
	c.seq = seq
	return nil
}

// exitCode is the program's own exit status, if it ran.
func exitCode(o processguard.Outcome) *int {
	if o.Started || o.Cancelled {
		return &o.ExitCode
	}
	return nil
}

// handOver ends this Runner's interest in a command another Runner adopted.
// The other Runner owns the journal now, so nothing is written to it; the
// command just stops counting here and waiting on it returns.
func (c *Command) handOver() {
	c.once.Do(func() {
		c.mu.Lock()
		c.detaching = true
		c.status.Done = true
		c.status.Error = "command is owned by another Runner"
		c.mu.Unlock()
		_ = c.spool.Close()
		close(c.finished)
	})
}

// detach leaves a hosted command running for the next Runner.
func (c *Command) detach() {
	c.mu.Lock()
	host, done := c.host, c.following
	c.detaching = true
	c.mu.Unlock()
	if host == nil {
		return
	}
	_ = host.Detach()
	<-done
	_ = c.spool.Close()
}

// CancelForegroundPipe wakes only a run that is still blocking its agent.
func (c *Command) CancelForegroundPipe() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.status.CanBackground() || c.backgroundRequested || c.detaching {
		return
	}
	_ = c.requestLocked(requestStop)
}

func (c *Command) Cancel() error {
	c.mu.Lock()
	done, unconfirmed, detaching := c.status.Done, c.status.CleanupUnconfirmed(), c.detaching
	host, process := c.host, c.process
	// A command stopped while it waits for memory never starts.
	withdrawn := !done && c.status.Queued != "" && !c.withdrawn
	if withdrawn {
		c.withdrawn = true
	}
	launching := c.launching
	c.mu.Unlock()
	// Stopping happens outside the lock: a host write can wait on the network,
	// and Status, List and capture must not wait with it.
	switch {
	case done && unconfirmed:
		return processguard.ErrCleanupUnconfirmed
	case done:
		return nil
	case detaching:
		return errors.New("command is owned by another Runner")
	case withdrawn:
		c.finish(nil, "", errors.New("stopped before it started: it was waiting for memory"))
		return nil
	case launching && host == nil && process == nil:
		return errors.New("the command is starting; stop it again in a moment")
	case host == nil && process == nil && c.Status().Following:
		// A `lazybox run` stops its own command when it next asks (FollowPipe).
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.requestLocked(requestStop)
	case host != nil:
		// The host applies the command's grace period itself, so a stop
		// in progress completes even if this Runner goes away.
		return host.Terminate()
	case process == nil:
		return errors.New("pipe capture has no owned process")
	}
	if grace := c.Status().Spec.StopGraceMs; grace > 0 && process.Interrupt() == nil {
		go func() {
			select {
			case <-c.finished:
			case <-time.After(time.Duration(grace) * time.Millisecond):
				_ = process.Stop()
			}
		}()
		return nil
	}
	return process.Stop()
}
func (c *Command) Wait(ctx context.Context) (Status, error) {
	select {
	case <-ctx.Done():
		return c.Status(), ctx.Err()
	case <-c.finished:
		return c.Status(), nil
	}
}
func (c *Command) Next(ctx context.Context, cursor uint64) (journal.Record, error) {
	spool, done, err := c.spool.reading()
	if err != nil {
		return journal.Record{}, err
	}
	defer done()
	r, err := spool.Next(ctx, cursor)
	if err == io.EOF {
		s := c.Status()
		if s.Error != "" {
			return r, errors.New(s.Error)
		}
	}
	return r, err
}

// Read preserves byte offsets even when a reader resumes in the middle of a
// chunk. Returning a bounded slice does not discard the remaining evidence.
func (c *Command) Read(ctx context.Context, offset uint64, limit int) ([]byte, Status, error) {
	s := c.Status()
	if offset > s.Offset {
		return nil, s, journal.ErrCursor
	}
	if limit <= 0 || limit > 64<<10 {
		limit = 64 << 10
	}
	spool, done, err := c.spool.reading()
	if err != nil {
		return nil, s, err
	}
	defer done()
	out := []byte{}
	count := spool.Count()
	for cursor := uint64(0); cursor < count && len(out) < limit; cursor++ {
		r, err := spool.Next(ctx, cursor)
		if err != nil {
			return nil, s, err
		}
		var chunk Output
		if err = json.Unmarshal(r.Value, &chunk); err != nil {
			return nil, s, err
		}
		if chunk.Type != "output" || chunk.Offset+uint64(len(chunk.Data)) <= offset {
			continue
		}
		start := uint64(0)
		if offset > chunk.Offset {
			start = offset - chunk.Offset
		}
		data := chunk.Data[start:]
		if len(data) > limit-len(out) {
			data = data[:limit-len(out)]
		}
		out = append(out, data...)
	}
	return out, s, nil
}

// Tail returns up to limit bytes of the command's latest output, reading the
// journal backwards from its end so a long-running server costs nothing extra.
func (c *Command) Tail(ctx context.Context, limit int) []byte {
	spool, done, err := c.spool.reading()
	if err != nil {
		return nil
	}
	defer done()
	var chunks [][]byte
	total := 0
	for cursor := spool.Count(); cursor > 0 && total < limit; cursor-- {
		r, err := spool.Next(ctx, cursor-1)
		if err != nil {
			break
		}
		var chunk Output
		if json.Unmarshal(r.Value, &chunk) != nil || chunk.Type != "output" {
			continue
		}
		chunks = append(chunks, chunk.Data)
		total += len(chunk.Data)
	}
	out := make([]byte, 0, total)
	for i := len(chunks) - 1; i >= 0; i-- {
		out = append(out, chunks[i]...)
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

// Close stops every managed command, hosted or not.
func (m *Manager) Close() error { return m.shutdown(false) }

// Detach shuts the manager down but leaves hosted commands running for the
// next Runner, which re-attaches in NewHosted. Commands without a host stop.
func (m *Manager) Detach() error { return m.shutdown(true) }

func (m *Manager) shutdown(detach bool) error {
	m.mu.Lock()
	if !m.closed && m.quit != nil {
		close(m.quit)
	}
	m.closed = true
	m.mu.Unlock()
	m.starting.Wait()
	m.mu.Lock()
	items := make([]*Command, 0, len(m.items))
	for _, c := range m.items {
		items = append(items, c)
	}
	m.mu.Unlock()
	var failures []error
	for _, c := range items {
		if c.Status().Mode != "managed" {
			if state := c.Status(); detach && state.Following && !state.Done {
				// Its `lazybox run` keeps the command; the next Runner reopens the pipe.
				c.mu.Lock()
				c.detaching = true
				c.wakeLocked()
				c.mu.Unlock()
				_ = c.spool.Close()
				continue
			}
			_ = c.FinishPipe(errors.New("runner closed"))
			continue
		}
		c.mu.Lock()
		hosted, superseded := c.host != nil, c.detaching
		c.mu.Unlock()
		if superseded {
			continue
		}
		if detach && hosted && !c.Status().Done {
			c.detach()
			continue
		}
		if err := c.Cancel(); err != nil {
			failures = append(failures, err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		state, err := c.Wait(ctx)
		if err != nil {
			failures = append(failures, err)
		} else if state.CleanupUnconfirmed() {
			failures = append(failures, processguard.ErrCleanupUnconfirmed)
		}
		cancel()
	}
	m.spools.close()
	return errors.Join(failures...)
}

// CleanupUnconfirmed reports a missing process-guard cleanup receipt.
// Completion of output alone is not evidence that owned resources stopped.
func (state Status) CleanupUnconfirmed() bool {
	return state.Error == processguard.ErrCleanupUnconfirmed.Error()
}

// Activity counts only session-owned work. Take one pass per session listing,
// without copying command arguments, reports or terminal output.
type Activity struct{ Running, Queued uint32 }

func (m *Manager) ActivityBySession() map[string]Activity {
	out := map[string]Activity{}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.items {
		c.mu.Lock()
		id, done, queued := c.status.Spec.SessionID, c.status.Done, c.status.Queued != ""
		c.mu.Unlock()
		if id == "" || done {
			continue
		}
		a := out[id]
		if queued {
			a.Queued++
		} else {
			a.Running++
		}
		out[id] = a
	}
	return out
}
