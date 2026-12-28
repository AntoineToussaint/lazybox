package engine

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/journal"
)

type accepted struct {
	fingerprint [32]byte
	receipt     agent.Receipt
	// adopted: accepted by an earlier Runner, whose fingerprint was not kept.
	adopted bool
}
type Snapshot struct {
	LastTurnOperation    string `json:"lastTurnOperation,omitempty"`
	PriorityTurn         bool   `json:"priorityTurn,omitempty"`
	RetryableOperationID string `json:"-"`
	Title                string `json:"title,omitempty"`
	// Opening is the conversation's first message, bounded: what a generated
	// title and the fallback title are made from.
	Opening      string             `json:"opening,omitempty"`
	Purpose      string             `json:"purpose"`
	ID           string             `json:"id"`
	Profile      string             `json:"profile"`
	Reference    string             `json:"reference"`
	GatewayID    string             `json:"gatewayId,omitempty"`
	Capabilities agent.Capabilities `json:"capabilities"`
	Busy         bool               `json:"busy"`
	Closed       bool               `json:"closed"`
	Fault        string             `json:"fault,omitempty"`
	Queued       int                `json:"queued"`
	// QueuedMessages are the messages waiting for the turn in progress.
	QueuedMessages    []QueuedMessage           `json:"queuedMessages,omitempty"`
	Pending           map[string]agent.Event    `json:"pending"`
	Status            agent.Status              `json:"status"`
	Agents            map[string]agent.Activity `json:"agents"`
	Account           *agent.AccountObservation `json:"account,omitempty"`
	ActivityTruncated bool                      `json:"activityTruncated"`
	// LastMessage is the tail of the main agent's latest message.
	LastMessage string `json:"lastMessage,omitempty"`
	// Grants are the conversation's "always allow" choices its provider's
	// process holds (agent.Grant), carried to every later process.
	Grants []agent.Grant `json:"grants,omitempty"`
}

// QueuedMessage is a message accepted while the agent was busy.
type QueuedMessage struct {
	Priority    bool      `json:"priority,omitempty"`
	Editing     bool      `json:"editing,omitempty"`
	OperationID string    `json:"operationId"`
	Text        string    `json:"text"`
	QueuedAt    time.Time `json:"queuedAt,omitzero"`
	// Origin marks a message Lazybox wrote (agent.Origin).
	Origin *agent.Origin `json:"origin,omitempty"`
}

// openingLimit bounds the first message a snapshot keeps (Snapshot.Opening).
const openingLimit = 2000

// queuedPreview bounds a queued message's text in a snapshot.
const queuedPreview = 280

type Engine struct {
	responses map[string]bool
	// replayed holds events already recorded from a native line the previous
	// Runner recorded only in part; the replayed line must not record them twice.
	replayed map[string]int
	// replayedAfter is the last line the previous Runner recorded whole: the
	// replay ends with the first complete line after it, or a new native session.
	replayedAfter uint64
	mu            sync.Mutex
	opMu          sync.Mutex
	provider      agent.Session
	journal       *journal.Journal
	ctx           context.Context
	cancel        context.CancelFunc
	state         Snapshot
	queue         []agent.Operation
	ops           map[string]accepted
	// opOrder is ops' identities, oldest first: ops keeps a bounded window
	// of them (rememberLocked).
	trimmedOperations bool
	opOrder           []string
	done              chan struct{}
	closeOnce         sync.Once
	startOnce         sync.Once
	closeErr          error
	capture           func(Snapshot, json.RawMessage) error
	// The snapshot capture saves is derived from the journal, and saving it
	// (a database write synced to disk) is slow: an event marks it due and
	// capture.go writes the latest one outside e.mu, so reading the state
	// (Snapshot, Info) never waits on a disk flush. snapshotVersion counts
	// the snapshots taken (under e.mu); captureMu orders the writes, and
	// savedVersion (under captureMu) is the newest written, so an older
	// snapshot never overwrites a newer one.
	snapshotVersion uint64
	captureMu       sync.Mutex
	savedVersion    uint64
	captureWake     chan struct{}
	// durable records what a later Runner needs to re-attach; nil disables it.
	durable     func(Attachment) error
	lastDurable []byte
	// detaching: the snapshot and attachment were saved for the next Runner,
	// which owns the journal from here; nothing more is recorded.
	detaching bool
	// detachMu serializes Detach; detached is set once one succeeded. A
	// failed Detach is not remembered: it can be tried again.
	detachMu sync.Mutex
	detached bool
	// messageOpen is whether the next main-agent delta continues LastMessage.
	messageOpen bool
	// touches are the files the agents' latest tool calls read or changed,
	// oldest first, and touchSeq the last one's sequence: a bounded live view
	// for activity readers, never saved (the journal records every call).
	touches  []agent.FileTouch
	touchSeq int64
	// hooks observe the main agent's turns; turnOp is the message whose turn
	// is running, or "" when it began before this engine (an adopted turn).
	hooks            TurnHooks
	pendingCatalog   json.RawMessage
	turnOp           string
	turnInput        agent.Operation
	modelOperationID string
	// queuedAt is when each queued message was accepted.
	queuedAt map[string]time.Time
	// stop: Lazybox asked the provider to stop a turn (Stop, Send now), keyed
	// to that turn (stop.go). How it ends is the interrupt, not a provider
	// error (see stopReport).
	stop turnStop
	// storageErr is why the Runner cannot save this conversation right now
	// (a full disk), nil when it can; storageJournal says the journal itself
	// refuses writes, so the notice waits until it takes one (storage.go).
	storageErr     error
	storageJournal bool
	// persistRetrying: a goroutine retries saving the snapshot.
	persistRetrying bool
	// refuseWrites stands in for a disk that refuses the journal's writes,
	// for tests only; nil in the Runner.
	refuseWrites func() error
	// receiveEnding runs as the receive loop decides to end because it could
	// not record an event, before it takes the lock it ends under; for tests
	// only (a detach failing in that instant), nil in the Runner.
	receiveEnding func()
	// live fans the provider's live events out to the readers following
	// now; none is recorded (live.go).
	live liveReaders
}

// TurnMemory is local to one execution. Both calls run under mu, so they
// must be bounded and never perform I/O or call back into the engine.
type TurnMemory interface {
	Recall(agent.Operation) (packet string, shadow bool)
	Complete(agent.Operation, string)
}

// TurnHooks observe the main agent's turns.
type TurnHooks struct {
	Memory TurnMemory
	// CanStart checks the paid-turn budget before removing a queued message.
	CanStart func() bool
	// AdmitMessage verifies a durable paid reservation for the exact queued operation.
	AdmitMessage func(agent.Operation) (release func(), allowed bool)
	// CanBatch permits sharing one admission across queued messages. Called
	// under mu, so it must be nonblocking. Paid reservations default to separate.
	CanBatch func() bool
	// Before runs before a message is delivered, once its turn is marked
	// busy. The delivery waits for it, so it must be bounded.
	Before func(op agent.Operation)
	// After runs once the turn ended, off the event path. operation is the
	// message that started it, or "" for a turn started before this engine.
	After func(operation string, ended time.Time)
	// Tool sees every tool call and result once it is recorded, in order,
	// outside the engine's lock: what agent output says it did (a pull
	// request it opened, runner/items.go). It must not block.
	Tool func(ev agent.Event)
	// Catalog receives root command catalogs under the engine lock. It must
	// never block or call back into the engine.
	Catalog func(json.RawMessage)
}

// SetTurnHooks installs h for every later turn.
func (e *Engine) SetTurnHooks(h TurnHooks) {
	e.mu.Lock()
	e.hooks = h
	if h.Catalog != nil && e.pendingCatalog != nil {
		h.Catalog(e.pendingCatalog)
		e.pendingCatalog = nil
	}
	e.mu.Unlock()
}

func New(ctx context.Context, adapter agent.Adapter, open agent.Open, spool *journal.Journal) (*Engine, error) {
	return NewPersisted(ctx, adapter, open, spool, nil)
}

// NewPersisted commits observed state through an injected durable recorder.
func NewPersisted(ctx context.Context, adapter agent.Adapter, open agent.Open, spool *journal.Journal, capture func(Snapshot, json.RawMessage) error) (*Engine, error) {
	return NewDurable(ctx, adapter, open, spool, capture, nil)
}

// NewDurable also records an Attachment after every change, so a later Runner
// can re-attach to the live native process with Adopt.
func NewDurable(ctx context.Context, adapter agent.Adapter, open agent.Open, spool *journal.Journal, capture func(Snapshot, json.RawMessage) error, durable func(Attachment) error, inherited ...agent.Event) (*Engine, error) {
	life, cancel := context.WithCancel(ctx)
	s, err := adapter.Open(life, open)
	if err != nil {
		cancel()
		return nil, err
	}
	e := &Engine{capture: capture, durable: durable, provider: s, journal: spool, ctx: life, cancel: cancel, ops: map[string]accepted{}, responses: map[string]bool{}, done: make(chan struct{}), state: Snapshot{ID: open.ID, Purpose: open.Purpose, Profile: open.Profile, Reference: s.Reference(), Capabilities: s.Capabilities(), Pending: map[string]agent.Event{}}}
	if open.Gateway != nil {
		e.state.GatewayID = open.Gateway.ID
	}
	// A restarted or resumed conversation's grants: its new process holds them.
	e.state.Grants = append([]agent.Grant(nil), open.Grants...)
	e.state.Agents = map[string]agent.Activity{"root": {ID: "root", Name: "Main agent", Kind: "agent", Status: agent.Starting, UpdatedAt: time.Now().UTC()}}
	if spool.Count() != 0 {
		cancel()
		s.Close()
		return nil, errors.New("session journal already exists; use a new execution identity and explicit provider resume")
	}
	if _, err = spool.Append(map[string]any{"type": "session_opened", "session": e.state}); err != nil {
		cancel()
		s.Close()
		return nil, err
	}
	for _, event := range inherited {
		if _, err = spool.Append(event); err != nil {
			cancel()
			s.Close()
			return nil, err
		}
	}
	if err = e.persistLocked(); err != nil {
		cancel()
		s.Close()
		return nil, err
	}
	go e.receive()
	return e, nil
}

// Touches are the files the agents' latest tool calls read or changed, oldest
// first; at most touchLimit of them.
func (e *Engine) Touches() []agent.FileTouch {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.touches)
}

func (e *Engine) Snapshot() Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.snapshotLocked()
}

// QueuedMessages previews the messages of queue as a snapshot lists them;
// at is when each was queued, where known.
func QueuedMessages(queue []agent.Operation, at map[string]time.Time) []QueuedMessage {
	var out []QueuedMessage
	for _, op := range queue {
		if op.Kind != agent.Message {
			continue
		}
		text := []rune(op.Text)
		if len(text) > queuedPreview {
			text = append(text[:queuedPreview-1], '…')
		}
		out = append(out, QueuedMessage{Priority: op.Priority, Editing: op.QueueEditID != "", OperationID: op.ID, Text: string(text), QueuedAt: at[op.ID], Origin: op.Origin})
	}
	return out
}

func (e *Engine) snapshotLocked() Snapshot {
	s := e.state
	if s.Busy && e.turnInput.Kind == agent.Message && e.turnInput.Origin == nil && e.turnOp == e.turnInput.ID {
		s.RetryableOperationID = e.turnOp
	}
	s.Queued = len(e.queue)
	s.QueuedMessages = QueuedMessages(e.queue, e.queuedAt)
	s.Pending = map[string]agent.Event{}
	for k, v := range e.state.Pending {
		s.Pending[k] = v
	}
	s.Agents = map[string]agent.Activity{}
	for id, activity := range e.state.Agents {
		s.Agents[id] = activity
	}
	if e.state.Account != nil {
		value := *e.state.Account
		value.Windows = append([]agent.UsageWindow(nil), value.Windows...)
		s.Account = &value
	}
	s.Status = snapshotStatus(s)
	return s
}

func validate(op agent.Operation, c agent.Capabilities) error {
	if op.ID == "" || len(op.ID) > 128 {
		return errors.New("operation id required (max 128 bytes)")
	}
	switch op.Kind {
	case agent.Message, agent.Steer:
		if op.Text == "" && len(op.Images) == 0 && len(op.Files) == 0 {
			return errors.New("empty message")
		}
		if len(op.Text) > 1<<20 || len(op.Images) > 4 {
			return errors.New("message exceeds limits")
		}
		for _, img := range op.Images {
			if len(img.Data) > 8<<20 || (img.MediaType != "image/png" && img.MediaType != "image/jpeg" && img.MediaType != "image/webp" && img.MediaType != "image/gif") {
				return errors.New("invalid image")
			}
		}
		if len(op.Images) > 0 && !c.Images {
			return agent.ErrUnsupported
		}
		if len(op.Files) > 4 {
			return errors.New("too many attached files")
		}
		if len(op.Files) > 0 && !c.Files {
			return agent.ErrUnsupported
		}
		if op.Kind == agent.Steer && !c.Steer {
			return agent.ErrUnsupported
		}
		if len(op.Context) > 128<<10 {
			return errors.New("instruction update exceeds limits")
		}
	case agent.Permission:
		if !c.LivePermission {
			return agent.ErrUnsupported
		}
		if !agent.PermissionModes[op.Permission] {
			return errors.New("permission must be ask, read-only or yolo")
		}
	case agent.Model:
		if !c.LiveModel {
			return agent.ErrUnsupported
		}
		if err := agent.ValidModel(op.Model); err != nil {
			return err
		}
	case agent.ListProviderCatalog:
		switch op.Section {
		case "skills", "apps", "plugins":
		default:
			return errors.New("unknown provider catalog")
		}
	case agent.McpServerAction:
		if op.Server == "" || len(op.Server) > 256 {
			return errors.New("MCP server name required")
		}
		switch op.Action {
		case agent.MCPReconnect, agent.MCPEnable, agent.MCPDisable, agent.MCPSignIn:
		default:
			return errors.New("unknown MCP server action")
		}
	case agent.Interrupt, agent.ListMcpServers, agent.CompactContext:
	case agent.RevokeGrant:
		if op.GrantID == "" || len(op.GrantID) > 128 {
			return errors.New("grant id required")
		}
	case agent.StopAgent:
		if !c.StopAgent {
			return agent.ErrUnsupported
		}
		if op.AgentID == "" || op.AgentID == "root" || len(op.AgentID) > 256 {
			return errors.New("sub-agent id required")
		}
	case agent.Answer:
		if !c.Questions {
			return agent.ErrUnsupported
		}
		if op.RequestID == "" {
			return errors.New("request id required")
		}
	case agent.Approve:
		if !c.Approvals {
			return agent.ErrUnsupported
		}
		if op.RequestID == "" || (op.Decision != "accept" && op.Decision != "decline" && op.Decision != "cancel") {
			return errors.New("invalid approval")
		}
		if (op.Always != "" && op.Decision != "accept") || (op.Reason != "" && op.Decision == "accept") || len(op.Always) > 256 || len(op.Reason) > 4096 {
			return errors.New("invalid approval: always goes with accept, a reason with decline")
		}
	default:
		return agent.ErrUnsupported
	}
	return nil
}

// OperationReceipt returns the most recent known delivery outcome without resubmitting.
func (e *Engine) OperationReceipt(ctx context.Context, id string) (agent.Receipt, bool, error) {
	e.mu.Lock()
	op, ok := e.ops[id]
	trimmed := e.trimmedOperations
	e.mu.Unlock()
	if ok || !trimmed {
		return op.receipt, ok, nil
	}
	// A board intent can outlive the in-memory idempotency window.
	scan, err := scanJournal(ctx, e.journal)
	if err != nil {
		return agent.Receipt{}, false, err
	}
	if receipt, ok := scan.receipts[id]; ok {
		return receipt, true, nil
	}
	if scan.kinds[id] == agent.Message {
		return agent.Receipt{ID: id, Delivery: "unknown_after_runner_restart"}, true, nil
	}
	return agent.Receipt{}, false, nil
}

// Apply accepts once under an operation identity. Message queueing is generic;
// delivery uses the engine lifetime rather than the caller's RPC lifetime.
func (e *Engine) Apply(ctx context.Context, op agent.Operation) (agent.Receipt, error) {
	if op.Kind == agent.Steer {
		return e.steer(ctx, op)
	}
	return e.apply(ctx, op, true)
}

func (e *Engine) apply(ctx context.Context, op agent.Operation, interruptChildren bool) (agent.Receipt, error) {
	if err := ctx.Err(); err != nil {
		return agent.Receipt{}, err
	}
	// Message acceptance and queue order are serialized by mu. Only dispatch
	// needs the provider delivery lock: a checkpoint for the previous turn
	// may take minutes. Stops also bypass it so they can interrupt that turn.
	if op.Kind != agent.Interrupt && op.Kind != agent.Message {
		e.opMu.Lock()
		defer e.opMu.Unlock()
	}
	return e.applySerialized(ctx, op, interruptChildren, false)
}

// Normal submissions hold opMu, which also serializes queue dispatch.
func (e *Engine) applySerialized(ctx context.Context, op agent.Operation, interruptChildren, first bool) (agent.Receipt, error) {
	op.Origin = op.Origin.Bounded()
	fingerprint := operationFingerprint(op)
	e.mu.Lock()
	return e.applyLocked(ctx, op, fingerprint, interruptChildren, first)
}

func operationFingerprint(identity agent.Operation) [sha256.Size]byte {
	// The Runner supplies current instructions. Retrying a message also
	// checks its original delivery even when a different shortcut was used.
	identity.Context = ""
	identity.Priority = false
	b, _ := json.Marshal(identity)
	return sha256.Sum256(b)
}

// applyLocked accepts an operation under e.mu and releases the lock before returning.
// Send now can select its target and accept the interrupt under the same lock.
func (e *Engine) applyLocked(ctx context.Context, op agent.Operation, fingerprint [sha256.Size]byte, interruptChildren, first bool) (agent.Receipt, error) {
	if old, ok := e.ops[op.ID]; ok {
		e.mu.Unlock()
		if !old.adopted && old.fingerprint != fingerprint {
			return agent.Receipt{}, errors.New("operation id reused with different content")
		}
		return old.receipt, nil
	}
	// A message sent while a subscription is at its limit waits in the queue:
	// it is delivered, once, when the conversation continues on another
	// subscription or after the reset.
	// After a provider error ends a turn, the next message continues the
	// conversation and clears the error. Allow recovery controls, including
	// changing a model that the provider rejected, before that retry.
	if e.state.Closed || (e.state.Fault != "" && !(unblockedByProviderFault(op.Kind) && (agent.LimitFault(e.state.Fault) || agent.TurnFault(e.state.Fault)))) {
		e.mu.Unlock()
		return agent.Receipt{}, errors.New("session is closed or faulted")
	}
	if err := validate(op, e.state.Capabilities); err != nil {
		e.mu.Unlock()
		return agent.Receipt{}, err
	}
	// Only messages wait in the queue: a full one never holds a stop or an
	// answer the agent waits for.
	if op.Kind == agent.Message && len(e.queue) >= 64 {
		e.mu.Unlock()
		return agent.Receipt{}, errors.New("session queue capacity exhausted: 64 messages wait for the current turn")
	}
	if op.Kind == agent.Answer || op.Kind == agent.Approve {
		pending, ok := e.state.Pending[op.RequestID]
		if !ok || e.responses[op.RequestID] || (op.Kind == agent.Answer && pending.Type != "question") || (op.Kind == agent.Approve && pending.Type != "approval") {
			e.mu.Unlock()
			return agent.Receipt{}, errors.New("request is absent, resolved, or of another kind")
		}
	}
	if op.Kind == agent.RevokeGrant && !agent.HasGrant(e.state.Grants, op.GrantID) {
		e.mu.Unlock()
		return agent.Receipt{}, errors.New("this conversation has no such grant")
	}
	if (op.Kind == agent.Interrupt || op.Kind == agent.Steer) && !e.state.Busy {
		e.mu.Unlock()
		return agent.Receipt{}, errors.New("no active turn")
	}
	if op.Kind == agent.CompactContext && (e.state.Busy || len(e.queue) > 0) {
		e.mu.Unlock()
		return agent.Receipt{}, errors.New("wait for the current and queued turns to finish before compacting")
	}
	if op.Kind == agent.StopAgent {
		// A sub-agent can outlive its parent's turn (a background task), so
		// this needs the agent running, not the session busy.
		child, ok := e.state.Agents[op.AgentID]
		if !ok || child.NativeID == "" || stoppedStatus(child.Status) {
			e.mu.Unlock()
			return agent.Receipt{}, errors.New("sub-agent is not running")
		}
		op.NativeID = child.NativeID
	}
	r := agent.Receipt{ID: op.ID, Delivery: "accepted"}
	if op.Kind == agent.Message && e.state.Title == "" {
		title := []rune(strings.TrimSpace(strings.SplitN(op.Text, "\n", 2)[0]))
		if len(title) > 80 {
			title = title[:80]
		}
		e.state.Title = string(title)
		opening := []rune(strings.TrimSpace(op.Text))
		if len(opening) > openingLimit {
			opening = opening[:openingLimit]
		}
		e.state.Opening = string(opening)
	}
	// Do not retain image bytes or credentials in journal events. Clients read
	// the operation's kind from its data: an interrupt explains a tool call
	// that then fails as one the person stopped.
	record := map[string]any{"type": "operation_accepted", "operationId": op.ID, "kind": op.Kind, "text": op.Text, "imageCount": len(op.Images), "requestId": op.RequestID, "data": map[string]any{"files": op.Files, "kind": op.Kind}}
	// A held message carried into a new execution waits even before its first turn.
	if op.QueueEditID != "" {
		record["status"] = "queued_for_edit"
	}
	// A response's decision and answers are journaled so a request redelivered
	// after a restart can be answered as the user did.
	if op.Decision != "" {
		record["decision"] = op.Decision
	}
	// A message Lazybox wrote says so, for clients to show it as an event of
	// the conversation rather than as the person's words.
	if op.Kind == agent.Message && op.Origin != nil {
		record["data"] = map[string]any{"files": op.Files, "kind": op.Kind, "origin": op.Origin}
	}
	if op.AgentID != "" {
		record["agentId"] = op.AgentID
	}
	if op.Always != "" {
		record["always"] = op.Always
	}
	if op.Reason != "" {
		record["reason"] = op.Reason
	}
	if len(op.Answers) > 0 {
		record["answers"] = op.Answers
	}
	// Clients read the response from the event's data: the conversation
	// shows what was answered, and which "always" was granted.
	if op.Kind == agent.Answer || op.Kind == agent.Approve {
		record["data"] = map[string]any{"files": op.Files, "response": map[string]any{"kind": op.Kind, "decision": op.Decision, "always": op.Always, "reason": op.Reason, "answers": op.Answers}}
	}
	if op.Kind == agent.Answer && op.Origin != nil {
		record["data"].(map[string]any)["response"].(map[string]any)["from"] = op.Origin.From
	}
	if ok, retry := e.recordLocked(record); !ok {
		e.mu.Unlock()
		if retry {
			// Nothing was accepted: the person sends it again once there is room.
			return r, fmt.Errorf("not sent: %s", agent.StorageError("this message", e.storageCause()).Text)
		}
		return r, errors.New("journal unavailable")
	}
	e.rememberLocked(op.ID, accepted{fingerprint: fingerprint, receipt: r})
	if op.Kind == agent.Message {
		if agent.TurnFault(e.state.Fault) && e.state.Fault != agent.ModelRequiredFault {
			e.state.Fault = ""
		}
		if first {
			e.queue = append([]agent.Operation{op}, e.queue...)
		} else {
			e.queue = append(e.queue, op)
		}
		if e.queuedAt == nil {
			e.queuedAt = map[string]time.Time{}
		}
		e.queuedAt[op.ID] = time.Now()
		if op.Priority && !first {
			result, err := e.prioritizeLocked(ctx, len(e.queue)-1, true)
			if err != nil {
				// The input was already accepted. The queue row can retry the stop.
				return agent.Receipt{ID: op.ID, Delivery: "queued_stop_failed"}, nil
			}
			return result, nil
		}
		e.persistDurableLocked()
		e.mu.Unlock()
		go e.dispatch()
		return r, nil
	}
	if op.Kind == agent.Answer || op.Kind == agent.Approve {
		e.responses[op.RequestID] = true
	}
	// Set before the provider is asked: the turn can end before its receipt.
	var stopped uint64
	var children []agent.Operation
	if op.Kind == agent.Interrupt {
		stopped = e.stop.ask()
		if interruptChildren {
			for id, child := range e.state.Agents {
				if id != "root" && (child.Status == agent.Running || child.Status == agent.Starting || child.Status == agent.WaitingApproval || child.Status == agent.WaitingInput) {
					children = append(children, agent.Operation{ID: op.ID, Kind: agent.StopAgent, AgentID: id, NativeID: child.NativeID})
				}
			}
		}
	}
	// Asked before the provider reported the turn, a stop has nothing to
	// reach yet: it is held, and stops that turn as soon as it starts
	// (held.go). A turn that ends first has nothing left to stop.
	held := op.Kind == agent.Interrupt && !e.stop.live()
	if held {
		e.stop.hold(op)
	}
	e.mu.Unlock()
	var err error
	if !held {
		r, err = e.control(op)
	}
	if op.Kind == agent.Interrupt && errors.Is(err, agent.ErrNoTurn) {
		// The provider's own word for the same: held all the same.
		r, err, held = agent.Receipt{}, nil, true
		e.mu.Lock()
		if e.stop.stopping() {
			e.stop.hold(op)
		}
		e.mu.Unlock()
	}
	if held {
		r.Delivery = "accepted"
	}
	rootStopFailed := err != nil || r.Delivery == "failed" || r.Error != ""
	for _, child := range children {
		var childErr error
		if !e.provider.Capabilities().StopAgent || child.NativeID == "" {
			childErr = agent.ErrUnsupported
		} else {
			_, childErr = e.control(child)
		}
		if childErr != nil {
			err = errors.Join(err, fmt.Errorf("stop sub-agent %s: %w", child.AgentID, childErr))
		}
	}
	r.ID = op.ID
	if err != nil {
		r.Delivery = "failed"
		r.Error = err.Error()
	}
	e.mu.Lock()
	e.rememberLocked(op.ID, accepted{fingerprint: fingerprint, receipt: r})
	if err != nil && (op.Kind == agent.Answer || op.Kind == agent.Approve) {
		// The answer did not reach the agent (refused, or its write failed):
		// the request still waits, and the person can answer it again.
		delete(e.responses, op.RequestID)
	}
	if op.Kind == agent.Model && err == nil && r.Delivery != "failed" {
		e.modelOperationID = op.ID
		if e.state.Fault == "exhausted" && agent.LimitLiftedFor(e.state.Account, op.Model, time.Now()) {
			// Stopped at one model's own limit (Fable's allowance, say), and
			// the chosen model does not draw on it: the conversation goes on,
			// and what waited in the queue is delivered now. The windows
			// (that model's full one among them) are kept.
			account := *e.state.Account
			account.State, account.Reason, account.ResetAt = "available", "", 0
			e.state.Account = &account
			e.state.Fault = ""
			go e.dispatch()
		} else if e.state.Account != nil && e.state.Account.ModelLimit() != "" && !agent.LimitsModel(e.state.Account.ModelLimit(), op.Model) {
			// Not stopped by it (any more), and the chosen model does not draw
			// on it: the previous model's limit says nothing of this one.
			account := *e.state.Account
			account.Reason = ""
			e.state.Account = &account
		}
		if e.state.Fault == agent.ModelRequiredFault {
			e.state.Fault = ""
			go e.dispatch()
		}
	}
	if op.Kind == agent.Interrupt && rootStopFailed {
		// Not stopped: the turn goes on, and an error in it is an error.
		e.stop.forget(stopped)
	}
	if op.Kind == agent.RevokeGrant && err == nil {
		// The provider stopped honouring it: no later process gets it either.
		e.state.Grants = agent.WithoutGrant(e.state.Grants, op.GrantID)
	}
	e.appendLocked(map[string]any{"type": "receipt", "receipt": r})
	// A local submission is not request resolution: only the adapter's
	// correlated event can remove the pending request from the registry.
	e.mu.Unlock()
	return r, err
}

// RetryTurn keeps the original input (including images) and holds dispatch until
// it is first in the queue. An old dialog cannot stop a different turn.
func (e *Engine) RetryTurn(ctx context.Context, original, modelOperation, attempt string) (agent.Receipt, error) {
	if err := ctx.Err(); err != nil {
		return agent.Receipt{}, err
	}
	if original == "" || modelOperation == "" || attempt == "" || len(attempt) > 128 {
		return agent.Receipt{}, errors.New("turn and model selection required")
	}
	e.opMu.Lock()
	defer e.opMu.Unlock()
	e.mu.Lock()
	key := sha256.Sum256([]byte(modelOperation + "\x00" + original))
	id := fmt.Sprintf("model-retry-%x", key)
	if prior, ok := e.ops[id]; ok {
		e.mu.Unlock()
		return prior.receipt, nil
	}
	input := e.turnInput
	if !e.state.Busy || e.state.Closed || e.state.Fault != "" || e.turnOp != original || input.ID != original || input.Kind != agent.Message || input.Origin != nil || e.modelOperationID != modelOperation {
		e.mu.Unlock()
		return agent.Receipt{}, errors.New("the active prompt or selected model has changed")
	}
	if len(e.queue) >= 64 {
		e.mu.Unlock()
		return agent.Receipt{}, errors.New("message queue is full")
	}
	e.mu.Unlock()
	stopID := fmt.Sprintf("model-stop-%x", sha256.Sum256([]byte(id+"\x00"+attempt)))
	stop, err := e.applySerialized(ctx, agent.Operation{ID: stopID, Kind: agent.Interrupt}, false, false)
	if err != nil || stop.Delivery == "failed" {
		return stop, err
	}
	input.ID = id
	return e.applySerialized(ctx, input, false, true)
}

// Ways DeliverQueued delivers a queued message.
const (
	// DeliverNow interrupts the turn in progress; the message is the next turn.
	DeliverNow = "now"
	// DeliverSteer sends the message into the running turn (Capabilities.Steer).
	DeliverSteer = "steer"
	// DelegateQueued asks the active provider to give the message to a native sub-agent.
	DelegateQueued = "delegate"
	// DeleteQueued removes a message before it reaches the agent.
	DeleteQueued = "delete"
)

// ErrNotQueued means the message is no longer waiting: it was delivered, or
// the turn ended and it started its own.
var ErrNotQueued = errors.New("that message is no longer queued")

// DeliverQueued delivers a queued message ahead of its turn. DeliverNow moves
// it to the head of the queue and interrupts the running turn, so it is the
// next turn; with no turn running it is dispatched at once. DeliverSteer takes
// it out of the queue and sends it into the running turn; if the provider
// refuses, it goes back to the head of the queue and the error is returned.
func (e *Engine) DeliverQueued(ctx context.Context, id, how string) (agent.Receipt, error) {
	if how != DeliverNow && how != DeliverSteer && how != DelegateQueued && how != DeleteQueued {
		return agent.Receipt{}, errors.New(`queue action must be "now", "steer", "delegate", or "delete"`)
	}
	if how == DeliverSteer || how == DelegateQueued {
		e.opMu.Lock()
		defer e.opMu.Unlock()
	}
	e.mu.Lock()
	at := -1
	for i, op := range e.queue {
		if op.ID == id && op.Kind == agent.Message {
			at = i
			break
		}
	}
	if at < 0 {
		// A composer send races normal dispatch when the conversation was idle.
		if how == DeliverNow && e.state.Busy && e.turnOp == id && id != "" {
			e.state.PriorityTurn = true
			e.mu.Unlock()
			return agent.Receipt{ID: id, Delivery: "prioritized"}, nil
		}
		previous := e.ops[id].receipt
		e.mu.Unlock()
		if how == DeleteQueued && previous.Delivery == "canceled_before_delivery" {
			return previous, nil
		}
		return agent.Receipt{}, ErrNotQueued
	}
	if e.queue[at].QueueEditID != "" && how != DeleteQueued {
		e.mu.Unlock()
		return agent.Receipt{}, errors.New("message is paused for editing")
	}
	if how == DeleteQueued {
		defer e.mu.Unlock()
		return e.deleteQueuedLocked(at)
	}
	// A provider error that ended a turn does not hold the queue: the
	// message continues the conversation, as a new one would.
	if e.state.Closed || (e.state.Fault != "" && !agent.TurnFault(e.state.Fault)) {
		e.mu.Unlock()
		return agent.Receipt{}, errors.New("session is closed or faulted")
	}
	op := e.queue[at]
	if how == DeliverSteer || how == DelegateQueued {
		if !e.state.Capabilities.Steer || (how == DelegateQueued && !e.state.Capabilities.Subagents) {
			e.mu.Unlock()
			return agent.Receipt{}, agent.ErrUnsupported
		}
		if !e.state.Busy {
			e.mu.Unlock()
			return agent.Receipt{}, errors.New("no active turn")
		}
		if e.stop.stopping() {
			e.mu.Unlock()
			return agent.Receipt{}, errors.New("the current turn is stopping; the message is still queued")
		}
		if !e.stop.live() {
			// The provider has not reported the turn yet (or just its end):
			// held, it goes into the turn as soon as it starts (held.go).
			e.queue[at].HeldSteer = how
			e.persistDurableLocked()
			e.mu.Unlock()
			return agent.Receipt{ID: op.ID, Delivery: "accepted"}, nil
		}
		e.queue = append(e.queue[:at:at], e.queue[at+1:]...)
		queuedAt := e.queuedAt[op.ID]
		delete(e.queuedAt, op.ID)
		e.persistDurableLocked()
		e.mu.Unlock()
		steer := op
		steer.Kind, steer.HeldSteer = agent.Steer, ""
		if how == DelegateQueued {
			steer.Text = "Please spawn a sub-agent for the following queued message and continue your current task. If delegation is unavailable, tell me.\n\n" + op.Text
		}
		r, err := e.control(steer)
		r.ID = op.ID
		e.mu.Lock()
		if err == nil && (r.Delivery == "failed" || r.Error != "") {
			err = errors.New("provider refused queued message: " + r.Error)
		}
		held := errors.Is(err, agent.ErrNoTurn)
		// Held, it goes at turn_started; refused, it stays a queued message.
		op.HeldSteer = ""
		if held {
			op.HeldSteer = how
		}
		if err != nil {
			// Preserve earlier priority requests even if another window promoted
			// a message while the provider was answering.
			position := min(at, len(e.queue))
			if !op.Priority {
				for position < len(e.queue) && e.queue[position].Priority {
					position++
				}
			}
			e.queue = append(e.queue, agent.Operation{})
			copy(e.queue[position+1:], e.queue[position:])
			e.queue[position] = op
			if !queuedAt.IsZero() {
				e.queuedAt[op.ID] = queuedAt
			}
			e.persistDurableLocked()
			e.mu.Unlock()
			go e.dispatch()
			if held {
				// Not an error: the person asked for it to go into this turn,
				// and it will, once the provider reports it.
				return agent.Receipt{ID: op.ID, Delivery: "accepted"}, nil
			}
			return agent.Receipt{}, err
		}
		if r.Delivery == "" {
			r.Delivery = "accepted"
		}
		e.setReceiptLocked(op.ID, r)
		// The receipt says it was steered: a client shows the message here,
		// inside the running turn, where every other delivery starts a turn.
		status := "steered"
		if how == DelegateQueued {
			status = "delegation_requested"
		}
		e.appendLocked(map[string]any{"type": "receipt", "receipt": r, "status": status})
		e.mu.Unlock()
		return r, nil
	}
	return e.prioritizeLocked(ctx, at, false)
}

// prioritizeLocked serves both the composer and an existing queue row. It releases e.mu.
func (e *Engine) prioritizeLocked(ctx context.Context, at int, newlyAccepted bool) (agent.Receipt, error) {
	op := e.queue[at]
	// Preserve promotion order ahead of ordinary messages. Repeating the first
	// request can retry a stalled interrupt without changing its position.
	position := at
	if newlyAccepted || !op.Priority {
		position = 0
		for position < at && e.queue[position].Priority {
			position++
		}
		copy(e.queue[position+1:at+1], e.queue[position:at])
		op.Priority = true
		e.queue[position] = op
	}
	e.persistDurableLocked()
	busy := e.state.Busy
	if e.state.Fault == agent.DeliveryRejectedFault {
		// The person sends it now: that continues the conversation, as a
		// message they send would (dispatch holds the queue otherwise).
		e.state.Fault = ""
	}
	if busy && (position > 0 || e.state.PriorityTurn) {
		e.mu.Unlock()
		return agent.Receipt{ID: op.ID, Delivery: "prioritized"}, nil
	}
	interruptID := op.ID + ":now"
	if len(interruptID) > 128 {
		interruptID = fmt.Sprintf("%x:now", sha256.Sum256([]byte(op.ID)))
	}
	if previous, found := e.ops[interruptID]; found && previous.receipt.Delivery != "accepted" {
		interruptID = "queued-interrupt:" + rand.Text()
	}
	if !busy {
		e.mu.Unlock()
		go e.dispatch()
		return agent.Receipt{ID: op.ID, Delivery: "accepted"}, nil
	}
	// The interrupt ends the turn; the dispatch that follows takes this message.
	// Each delivery attempt can interrupt again if the provider did not end
	// the turn. Reusing the queued message ID here only replayed the old receipt.
	if err := ctx.Err(); err != nil {
		e.mu.Unlock()
		return agent.Receipt{}, err
	}
	stop := agent.Operation{ID: interruptID, Kind: agent.Interrupt}
	r, err := e.applyLocked(ctx, stop, operationFingerprint(stop), false, false)
	if err == nil && (r.Delivery == "failed" || r.Error != "") {
		err = fmt.Errorf("interrupt failed: %s", r.Error)
	}
	if err != nil && e.stillQueued(op.ID) {
		return r, err
	}
	// Stopped, or the turn ended meanwhile and the message left the queue
	// for its own turn (the stop then found nothing to stop): either way it
	// is delivered next, which is what was asked.
	return agent.Receipt{ID: op.ID, Delivery: "accepted", Interrupted: err == nil}, nil
}

// EditQueued serializes an edit hold with dispatch. The head keeps its position
// while held. Explicit delivery of another message can still move it ahead.
func (e *Engine) EditQueued(id, how, editor, text string) (string, error) {
	if editor == "" || len(editor) > 128 {
		return "", errors.New("edit id required (max 128 bytes)")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range e.queue {
		op := &e.queue[i]
		if op.ID != id || op.Kind != agent.Message {
			continue
		}
		if op.Origin != nil {
			return "", errors.New("only a person's message can be edited")
		}
		original := *op
		event := map[string]any{"type": "queued_message_edit", "operationId": id, "status": how}
		switch how {
		case "edit":
			if op.QueueEditID == editor {
				return op.Text, nil
			}
			if op.QueueEditID != "" {
				return "", errors.New("message is being edited in another window")
			}
			op.QueueEditID = editor
			event["editId"] = editor
		case "save_edit", "cancel_edit":
			if op.QueueEditID != editor {
				return "", errors.New("this edit is no longer active")
			}
			if how == "save_edit" {
				next := *op
				next.Text = text
				if err := validate(next, e.state.Capabilities); err != nil {
					return "", err
				}
				op.Text = text
				event["text"] = text
				event["data"] = map[string]any{"files": op.Files}
			}
			op.QueueEditID = ""
		default:
			return "", errors.New("unknown edit action")
		}
		if !e.appendLocked(event) {
			*op = original
			return "", errors.New("could not record queued message edit")
		}
		if how != "edit" {
			go e.dispatch()
		}
		return op.Text, nil
	}
	return "", ErrNotQueued
}

// Record cancellation before allowing dispatch or acknowledging it. If the
// attachment write lags, adoption uses the journal receipt to skip this message.
func (e *Engine) deleteQueuedLocked(at int) (agent.Receipt, error) {
	queue := e.queue
	id := queue[at].ID
	e.queue = append(e.queue[:at:at], e.queue[at+1:]...)
	r := agent.Receipt{ID: id, Delivery: "canceled_before_delivery"}
	if !e.appendLocked(agent.Event{Type: "receipt", OperationID: id, Status: r.Delivery}) {
		e.queue = queue
		return agent.Receipt{}, errors.New("could not record queued message deletion")
	}
	delete(e.queuedAt, id)
	go e.dispatch()
	e.setReceiptLocked(id, r)
	return r, nil
}

// opWindow is how many of the latest operations keep their identity: a
// client retrying one of them gets its first receipt instead of a second
// delivery. Older ones are forgotten, so a long conversation never runs out
// of operations; a queued message, or the one whose turn runs, is kept
// whatever its age.
var opWindow = 4096

// rememberLocked records operation id's acceptance, then forgets the oldest
// operations beyond opWindow (in batches, so it stays cheap).
func (e *Engine) rememberLocked(id string, a accepted) {
	if _, known := e.ops[id]; !known {
		e.opOrder = append(e.opOrder, id)
	}
	e.ops[id] = a
	if len(e.opOrder) <= opWindow+opWindow/8 {
		return
	}
	keep := map[string]bool{e.turnOp: true}
	for _, op := range e.queue {
		keep[op.ID] = true
	}
	excess := len(e.opOrder) - opWindow
	order := make([]string, 0, opWindow+len(keep))
	for _, old := range e.opOrder {
		if excess > 0 && !keep[old] {
			e.trimmedOperations = true
			delete(e.ops, old)
			excess--
			continue
		}
		order = append(order, old)
	}
	e.opOrder = order
}

// setReceiptLocked replaces operation id's receipt. One already forgotten
// is remembered again without its fingerprint, as an adopted one is.
func (e *Engine) setReceiptLocked(id string, r agent.Receipt) {
	old, known := e.ops[id]
	if !known {
		old.adopted = true
	}
	old.receipt = r
	e.rememberLocked(id, old)
}

// stillQueued reports whether the message id waits in the queue.
func (e *Engine) stillQueued(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, op := range e.queue {
		if op.ID == id {
			return true
		}
	}
	return false
}

// ResumeDispatch retries a queued message after its budget changes.
func (e *Engine) ResumeDispatch() { go e.dispatch() }

func (e *Engine) dispatch() {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	e.mu.Lock()
	if e.state.Busy || e.state.Closed || len(e.queue) == 0 || e.queue[0].QueueEditID != "" {
		e.mu.Unlock()
		return
	}
	op, count := nextDelivery(e.queue)
	// A previous dispatch may have reserved funds for any queued ID. Each
	// reservation must keep its own turn for settlement, even after a retry.
	if count > 1 && e.hooks.AdmitMessage != nil && (e.hooks.CanBatch == nil || !e.hooks.CanBatch()) {
		op, count = e.queue[0], 1
	}
	var release func()
	defer func() {
		if release != nil {
			release()
		}
	}()
	if guard, admit := e.hooks.CanStart, e.hooks.AdmitMessage; (guard != nil || admit != nil) && op.Kind == agent.Message {
		id := e.queue[0].ID
		e.mu.Unlock()
		if guard != nil && !guard() {
			return
		}
		if admit != nil {
			var allowed bool
			release, allowed = admit(op)
			if !allowed {
				return
			}
		}
		if e.ctx.Err() != nil {
			return
		}
		e.mu.Lock()
		if e.state.Busy || e.state.Closed || len(e.queue) < count || e.queue[0].ID != id || e.queue[0].QueueEditID != "" {
			e.mu.Unlock()
			return
		}
		current, n := nextDelivery(e.queue[:count])
		if n != count || current.ID != op.ID {
			e.mu.Unlock()
			return
		}
		op = current
	}
	// A provider error ended the last turn: a queued message continues the
	// conversation and clears it, as a message sent now would (Apply). A
	// message never waits in the queue while the agent is idle.
	//
	// A refused message is the exception: the refusal may well persist, so
	// what is queued behind it waits for the person (their next message, or
	// Send now) instead of following it into the same refusal. Dispatch is
	// kicked from many places (each message accepted, each turn's end), and
	// a kick from before the refusal can run after it: holding the queue is
	// the fault's to say, never the kick's timing.
	if agent.TurnFault(e.state.Fault) && e.state.Fault != agent.DeliveryRejectedFault && e.state.Fault != agent.ModelRequiredFault && e.queue[0].Kind == agent.Message {
		e.state.Fault = ""
	}
	if e.state.Fault != "" {
		e.mu.Unlock()
		return
	}
	batch := e.queue[:count:count]
	// A steer held for a turn that ended first: it is the next message.
	op.TaskSwitchBlocked = op.HeldSteer != "" || len(e.state.Pending) > 0
	op.HeldSteer = ""
	batch[0].HeldSteer = ""
	e.queue = e.queue[count:]
	e.persistDurableLocked()
	e.state.Busy = true
	e.state.PriorityTurn = op.Priority
	e.observe(agent.Event{Type: "agent_status", Status: string(agent.Starting)})
	if op.Kind == agent.Answer || op.Kind == agent.Approve {
		e.responses[op.RequestID] = true
	}
	e.turnOp = op.ID
	e.turnInput = op
	memory := e.hooks.Memory
	before := e.hooks.Before
	e.mu.Unlock()
	if release != nil {
		release()
		release = nil
	}
	if before != nil && op.Kind == agent.Message {
		before(op)
	}
	// A checkpoint can take time. Read the current memory preference
	// after it finishes, immediately before handing the message over.
	var packet string
	var shadow bool
	if memory != nil && op.Kind == agent.Message && op.Origin == nil {
		e.mu.Lock()
		packet, shadow = memory.Recall(op)
		e.mu.Unlock()
	}
	// Enrich only the dispatch copy. A requeued message is classified
	// again against the latest completed turn.
	if packet != "" && !shadow {
		op.Context = strings.TrimSpace(op.Context + "\n\n" + packet)
	}
	r, err := e.provider.Apply(e.ctx, op)
	r.ID = op.ID
	if err != nil {
		r.Delivery = "failed"
		r.Error = err.Error()
	}
	e.mu.Lock()
	if e.detaching {
		// The receipt is unknowable now; the adopting Runner records that.
		e.mu.Unlock()
		return
	}
	if errors.Is(err, agent.ErrTurnRunning) || errors.Is(err, agent.ErrModelRequired) {
		if errors.Is(err, agent.ErrModelRequired) {
			e.state.Busy = false
			if e.state.Fault == "" {
				e.state.Fault = agent.ModelRequiredFault
			}
			e.stop.undelivered()
		}
		// Not sent: the agent is in a turn this engine did not start. The
		// message keeps its place, first in line, and goes when that turn
		// ends (its turn_ended dispatches); the conversation is busy until
		// then, so Stop can end that turn. Nothing is lost or failed.
		e.queue = append(batch, e.queue...)
		e.turnOp = ""
		e.state.PriorityTurn = false
		e.turnInput = agent.Operation{}
		e.persistDurableLocked()
		e.mu.Unlock()
		return
	}
	if err != nil && len(batch) > 1 {
		// Only the primary message failed. Preserve the original context
		// updates for the next prompt, behind the normal reconciliation
		// guard if the transport cannot confirm delivery.
		pending := make([]agent.Operation, 0, len(batch)-1+len(e.queue))
		for _, item := range batch {
			if item.ID != op.ID {
				pending = append(pending, item)
			}
		}
		e.queue = append(pending, e.queue...)
		e.persistDurableLocked()
		batch = []agent.Operation{op}
	}
	if packet != "" && err == nil && r.Error == "" && r.Delivery != "failed" {
		status := "memory_recall"
		if shadow {
			status = "memory_shadow"
		}
		e.appendLocked(agent.Event{Type: "memory_route", OperationID: op.ID, Status: status, Text: packet})
	}
	// Complete each accepted ID, including updates delivered as context.
	for _, item := range batch {
		delete(e.queuedAt, item.ID)
		receipt := r
		receipt.ID = item.ID
		e.setReceiptLocked(item.ID, receipt)
		e.appendLocked(map[string]any{"type": "receipt", "receipt": receipt})
	}
	if err != nil {
		e.state.Busy = false
		e.state.PriorityTurn = false
		e.turnInput = agent.Operation{}
		// Its turn never starts: a stop that waited for it has nothing to stop.
		e.stop.undelivered()
		// A fault said meanwhile (the stream from the agent was lost) says
		// more than this one, and says how to settle it: it stays.
		if e.state.Fault == "" {
			e.state.Fault = deliveryFault(err)
			e.observe(agent.Event{Type: "failure", Status: "delivery_failed"})
		}
	}
	// What is queued behind a refused message stays queued: it goes with the
	// person's next message, or when a turn ends, never in a burst that a
	// refusal that persists would answer the same way.
	e.mu.Unlock()
}

// deliveryFault is the fault of a message the provider did not take. A
// refusal (agent.ErrRejected) leaves nothing in flight: it is a turn's
// failure, and the next message continues the conversation. Otherwise
// whether the provider got the message is unknown, and the conversation must
// be reconciled before anything else is sent.
func deliveryFault(err error) string {
	if errors.Is(err, agent.ErrRejected) {
		return agent.DeliveryRejectedFault
	}
	return "provider delivery failed; reconcile before continuing"
}

func (e *Engine) appendLocked(value any) bool {
	ok, _ := e.recordLocked(value)
	return ok
}

// recordLocked journals value, then saves the snapshot. A write the disk
// refuses (it is full) is the Runner's own failure, never the agent's: it is
// reported, the agent keeps running, and retry says the journal will take the
// record later (storage.go). A journal that can take nothing more (its budget
// spent, or closed under a write) faults the conversation and stops the
// Runner reading the agent, but never stops the agent.
func (e *Engine) recordLocked(value any) (ok, retry bool) {
	if e.detaching {
		// The journal belongs to the next Runner now. Never fault or stop the
		// provider for a write that arrives after detaching.
		return false, false
	}
	if err := e.writeLocked(value); err != nil {
		if retryableWrite(err) {
			e.storageFailedLocked(err, true)
			return false, true
		}
		if e.state.Closed {
			// A late receipt after Close closed the journal: nothing to fault.
			return false, false
		}
		// The Runner can record nothing more of this conversation: it stops
		// reading the agent (the receive loop ends on this), but never stops
		// the agent, which did nothing wrong. Its output waits in its session
		// host; Resume, or the next Runner, re-attaches it and settles the
		// fault (agent.TransportFault). Ending the conversation still stops it.
		e.state.Fault = fmt.Sprintf("event capture failed: %v", err)
		return false, false
	}
	// The journal holds the event. What a later Runner re-attaches with is
	// saved now; the snapshot, derived from the journal, is saved soon after
	// outside the lock (capture.go), again with the next event, or by the retry.
	if err := e.persistDurableLocked(); err != nil {
		e.storageFailedLocked(err, false)
		e.retryPersistLocked()
		return true, false
	}
	if e.capture == nil {
		e.storageSavedLocked()
		return true, false
	}
	e.captureSoonLocked()
	return true, false
}

// endReplayLocked forgets what the previous Runner recorded of a line once
// that line is complete, or once a profile switch starts a new native session
// whose line numbers restart: a leftover must never match a new event.
func (e *Engine) endReplayLocked(ev agent.Event) {
	if e.replayed != nil && (ev.Type == "profile_changed" || ev.Type == "task_session" || (!ev.Partial && ev.Cursor > e.replayedAfter)) {
		e.replayed = nil
	}
}

func (e *Engine) receive() {
	// Once the agent is no longer read, nothing live will be said.
	defer e.live.close()
	for {
		ev, err := e.provider.Receive(e.ctx)
		if err != nil {
			e.mu.Lock()
			if !e.state.Closed && !e.detaching && e.ctx.Err() == nil {
				// The native process exited (its exit was observed, here or
				// reported just before): the conversation's process is gone,
				// which no re-attachment settles (agent.ProcessExitFault).
				// Otherwise this Runner only lost its stream from the agent,
				// which may still run (agent.TransportFault).
				status := "unknown"
				if errors.Is(err, agent.ErrProcessExited) || e.state.Fault == agent.ProcessExitFault {
					e.state.Fault, status = agent.ProcessExitFault, "exited"
				} else {
					e.state.Fault = fmt.Sprintf("provider stream ended: %v", err)
				}
				exit := agent.Event{Type: "process_exit", Status: status, Text: err.Error()}
				e.observe(exit)
				e.appendLocked(exit)
			}
			// Publish the end of the stream before Resume can observe its fault.
			close(e.done)
			e.mu.Unlock()
			return
		}
		if agent.Live(ev) {
			// A preview of what is being written, for whoever follows now: never
			// journaled, never part of the state. Its line is acknowledged at once
			// (everything before it is recorded: Receive is called again only
			// then). While detaching it goes the way of any event: the next
			// Runner reads the line again.
			e.mu.Lock()
			detaching := e.detaching
			e.mu.Unlock()
			if !detaching {
				e.live.say(ev)
				e.commit(ev)
				continue
			}
		}
		e.mu.Lock()
		if key := agent.ReplayKey(ev); ev.Cursor != 0 && e.replayed[key] > 0 {
			e.replayed[key]--
			e.endReplayLocked(ev)
			e.mu.Unlock()
			e.commit(ev)
			continue
		}
		e.endReplayLocked(ev)
		ev.AgentID = e.state.resolveCallback(ev.AgentID)
		rootEvent := ev.AgentID == "" || ev.AgentID == "root"
		if (ev.SessionID != "" || ev.Type == "task_session") && rootEvent {
			e.state.Reference = ev.SessionID
		}
		// The agent speaks after the Runner lost its stream: it is evidently
		// alive, and that fault is settled. Its exit or failure is not that.
		if ev.Type != "process_exit" && ev.Type != "failure" && ev.Type != agent.StorageErrorEvent {
			e.settleTransportFaultLocked()
		}
		switch ev.Type {
		case "process_exit":
			// The supervising layer observed the native process exit; the
			// stream's end follows.
			if rootEvent && ev.Status == "exited" && !e.state.Closed {
				e.state.Fault = agent.ProcessExitFault
			}
		case "profile_switching":
			for id, pending := range e.state.Pending {
				e.appendLocked(agent.Event{Type: "request_resolved", RequestID: id, AgentID: pending.AgentID, Status: "profile_switched"})
				e.resolvedLocked(id)
			}
		case "turn_started":
			if rootEvent {
				e.state.Busy = true
				e.stop.started()
				if e.holdingLocked() {
					go e.deliverHeld()
				}
			}
		case "turn_ended":
			if !rootEvent {
				break
			}
			e.state.Busy = false
			e.state.PriorityTurn = false
			ev.OperationID = e.turnOp
			e.state.LastTurnOperation = e.turnOp
			if e.stop.ended() && (ev.Status == "failed" || ev.Status == "") {
				ev.Status = "interrupted"
			}
			for id, pending := range e.state.Pending {
				if pending.AgentID == "" || pending.AgentID == "root" {
					e.appendLocked(agent.Event{Type: "request_resolved", RequestID: id, Status: "turn_ended"})
					e.resolvedLocked(id)
				}
			}
		case agent.GrantEvent:
			if !rootEvent {
				break
			}
			// Kept with the conversation; a grant that cannot be read is
			// recorded as said, and simply not carried to a later process.
			if g, err := agent.GrantOf(ev, time.Now()); err == nil {
				e.state.Grants = agent.WithGrant(e.state.Grants, g)
			}
		case agent.GrantDroppedEvent:
			// The provider was opened with a grant it no longer honours: it
			// is neither listed nor handed to a later process.
			if id, ok := agent.DroppedGrant(ev); ok && rootEvent {
				e.state.Grants = agent.WithoutGrant(e.state.Grants, id)
			}
		case "approval", "question":
			if _, known := e.state.Pending[ev.RequestID]; known && ev.RequestID != "" {
				// A request redelivered after re-attachment is already recorded.
				// The agent asks again: an answer the previous Runner took
				// never reached it, and the person can answer it now.
				delete(e.responses, ev.RequestID)
				e.mu.Unlock()
				e.commit(ev)
				continue
			}
			if ev.RequestID == "" || len(e.state.Pending) >= 64 {
				e.state.Fault = "invalid or excessive pending provider requests"
				e.cancel()
			} else {
				e.state.Pending[ev.RequestID] = ev
			}
		case "request_resolved":
			if pending, ok := e.state.Pending[ev.RequestID]; ok {
				ev.AgentID = e.state.resolveCallback(pending.AgentID)
			}
			e.resolvedLocked(ev.RequestID)
		case "profile_changed":
			// A new native session: no stop is pending in it.
			if rootEvent {
				e.stop.clear()
			}
			// A checkpoint or a retry delivered now is a turn: queued messages
			// wait for it. Otherwise the next queued message carries it.
			if rootEvent && ev.Status != "checkpoint_next_message" {
				e.state.Busy = true
			}
		case "failure":
			if !rootEvent {
				break
			}
			if e.stop.issued() && stopReport(ev) {
				// The provider's report of the stop Lazybox asked for (Claude:
				// "[ede_diagnostic] … stop_reason=tool_use"): the turn was
				// interrupted, nothing failed. It is not recorded, faults
				// nothing and observes no account; the turn_ended says how the
				// turn ended.
				e.mu.Unlock()
				e.commit(ev)
				continue
			}
			if e.state.Fault == "" || (ev.Status != "unknown" && ev.Status != "provider_error" && ev.Status != "") {
				e.state.Fault = ev.Status
			}
			if e.state.Fault == "" {
				e.state.Fault = "provider_failure"
			}
		}
		if rootEvent && ev.Type == "command_catalog" && len(ev.Data) <= 256<<10 {
			if e.hooks.Catalog != nil {
				e.hooks.Catalog(ev.Data)
			} else {
				e.pendingCatalog = ev.Data
			}
		}
		// turn_ended closes the message. Capture only a completed root
		// answer, never the previous turn's LastMessage or tool output.
		if rootEvent && ev.Type == "turn_ended" && ev.Status == "completed" && e.messageOpen &&
			e.hooks.Memory != nil && e.turnInput.Kind == agent.Message && e.turnInput.Origin == nil {
			e.hooks.Memory.Complete(e.turnInput, e.state.LastMessage)
		}
		e.recordMessage(ev)
		e.observe(ev)
		ok, retry := e.recordLocked(ev)
		var after func(string, time.Time)
		turn := ""
		if ev.Type == "turn_ended" && rootEvent {
			after, turn, e.turnOp = e.hooks.After, e.turnOp, ""
			e.turnInput = agent.Operation{}
		}
		var tool func(agent.Event)
		if ev.Type == "tool_activity" {
			tool = e.hooks.Tool
		}
		e.mu.Unlock()
		if !ok && !(retry && e.recordAgain(ev)) {
			if e.receiveEnding != nil {
				e.receiveEnding()
			}
			// Why the loop ends is decided under the lock it ends in. Still
			// detaching: the next Runner reads the agent, and a detach that
			// fails after this finds the loop over (lostStreamLocked). No
			// longer detaching (it failed meanwhile, and found the loop still
			// running): the agent runs unread, which is a lost stream. Any
			// other end already said why (a capture fault, the conversation
			// closed, the engine stopped).
			e.mu.Lock()
			if !e.detaching && !e.state.Closed && e.ctx.Err() == nil && e.state.Fault == "" {
				e.lostStreamLocked(errors.New("the Runner stopped reading the agent while detaching, and detaching failed"), true)
			}
			close(e.done)
			e.mu.Unlock()
			return
		}
		e.commit(ev)
		if tool != nil {
			tool(ev)
		}
		if (ev.Type == "turn_ended" || ev.Type == "profile_changed") && rootEvent {
			if ev.Type == "turn_ended" && after != nil {
				go after(turn, time.Now().UTC())
			}
			go e.dispatch()
		}
	}
}

// resolvedLocked forgets request id: it waits on nobody now, and an answer
// to it is no longer outstanding. (A provider can reuse a request id in a
// later process.)
func (e *Engine) resolvedLocked(id string) {
	delete(e.state.Pending, id)
	delete(e.responses, id)
}

// ErrDetached ends a reader of a conversation this engine handed over: to the
// next Runner, or to the engine Resume re-attached in its place. The
// conversation goes on there; the reader reconnects from its cursor.
var ErrDetached = errors.New("the conversation was handed to another supervisor")

// Events returns the record after cursor. Once the engine is detached its
// journal is closed (and may be released) under its readers: they end with
// ErrDetached, never with io.EOF, which says the conversation is over.
func (e *Engine) Events(ctx context.Context, cursor uint64) (journal.Record, error) {
	r, err := e.journal.Next(ctx, cursor)
	if err != nil && ctx.Err() == nil && !errors.Is(err, journal.ErrCursor) {
		e.mu.Lock()
		detaching := e.detaching
		e.mu.Unlock()
		if detaching {
			return journal.Record{}, fmt.Errorf("%w: %v", ErrDetached, err)
		}
	}
	return r, err
}

func (e *Engine) Close() error {
	e.mu.Lock()
	detached := e.detaching
	e.mu.Unlock()
	if detached {
		// The native process belongs to whichever Runner adopts it next.
		return nil
	}
	e.closeOnce.Do(func() {
		e.mu.Lock()
		e.state.Closed = true
		previousFault := e.state.Fault
		e.state.Fault = "native_exit_unconfirmed"
		e.mu.Unlock()
		e.closeErr = e.provider.Close()
		e.cancel()
		<-e.done
		// Provider calls have the canceled execution context now. Let their
		// final receipts settle before closing the journal under its readers.
		e.opMu.Lock()
		defer e.opMu.Unlock()
		e.mu.Lock()
		for _, op := range e.queue {
			e.appendLocked(agent.Event{Type: "receipt", OperationID: op.ID, Status: "canceled_before_delivery"})
		}
		e.queue = nil
		if e.closeErr == nil {
			e.state.Fault = previousFault
			e.observe(agent.Event{Type: "session_closed"})
		} else {
			e.observe(agent.Event{Type: "process_exit", Status: "unknown"})
		}
		if !e.appendLocked(agent.Event{Type: "session_closed", Status: "connection_closed_pending_requests_not_restored"}) {
			// The journal takes nothing more (its budget is spent, the disk
			// is full): the conversation is still ended, and saved so.
			if err := e.persistLocked(); err != nil {
				log.Printf("conversation %s: ended, but its state could not be saved: %v", e.state.ID, err)
			}
		}
		e.mu.Unlock()
		// The ended conversation's snapshot is written before Close returns.
		if err := e.flushCapture(); err != nil {
			log.Printf("conversation %s: ended, but its state could not be saved: %v", e.state.ID, err)
		}
		_ = e.journal.Close()
	})
	return e.closeErr
}

// Settings returns only the provider-owned execution policy, never credentials.
func (e *Engine) Settings() json.RawMessage {
	if runtime, ok := e.provider.(agent.RuntimeSettings); ok {
		return runtime.SessionSettings()
	}
	return nil
}
func (e *Engine) persistLocked() error {
	if e.capture != nil {
		if err := e.saveSnapshot(e.takeSnapshotLocked()); err != nil {
			return err
		}
	}
	return e.persistDurableLocked()
}

// SwitchProfile continues the conversation on another subscription of its
// provider, or on the same one after its limit reset. It is refused for an
// ended conversation, and for a fault that must be reconciled first: any but
// an account limit, or a model the current subscription refused, which
// another one may run. Delivery waits for the switch: nothing queued reaches
// the old subscription once it begins. stopSubagents is the person's choice to
// stop the sub-agents still running, which a switch otherwise refuses
// (agent.ErrSubagentsRunning).
func (e *Engine) SwitchProfile(id string, stopSubagents bool) error {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	e.mu.Lock()
	state := e.state
	// The copy shares the live Agents map, which only e.mu guards.
	root := e.state.Agents["root"].Status
	detaching := e.detaching
	e.mu.Unlock()
	held := state.Fault == agent.ModelRequiredFault
	switch {
	case state.Closed || detaching:
		return errors.New("the conversation has ended; resume it to continue")
	case held && id == state.Profile:
		return errors.New("choose another model to send the held message on this subscription")
	case state.Fault != "" && !held && !agent.LimitFault(state.Fault):
		return errors.New("the conversation must be reconciled before it can continue: " + state.Fault)
	case root == agent.Switching:
		return errors.New("the conversation is already switching subscription")
	case id == state.Profile && state.Fault == "":
		// Retrying in place is for a request a limit interrupted, never a running turn.
		return errors.New("the conversation already uses this subscription")
	}
	switcher, ok := e.provider.(agent.ProfileSwitcher)
	if !ok {
		return agent.ErrUnsupported
	}
	// An interrupted or running request continues now; an idle conversation
	// hands over with the next message. A message held for a working model was
	// never sent: no request was interrupted, and that message is the next one.
	return switcher.SwitchProfile(id, state.Fault != "" && !held || state.Busy, stopSubagents)
}

// SetRotation replaces the subscriptions this conversation switches to
// automatically at a limit.
func (e *Engine) SetRotation(ids []string) error {
	switcher, ok := e.provider.(agent.ProfileSwitcher)
	if !ok {
		return agent.ErrUnsupported
	}
	return switcher.SetRotation(ids)
}

// Title asks the provider to name the conversation (agent.Titler). It runs
// beside the conversation: it neither waits for nor delays a turn.
func (e *Engine) Title(ctx context.Context, description string) (string, error) {
	return agent.TitleOf(ctx, e.provider, description)
}

// HostID is the session host running the provider's native process, or "".
func (e *Engine) HostID() string { return agent.HostOf(e.provider) }

// stopReport reports whether a main-agent failure is how a provider says a
// turn ended because it was asked to stop: a generic provider error, never an
// account limit or a sign-in problem, which still count. Claude ends an
// interrupted turn with an "error during execution" result. The Claude worker
// drops that report itself, but a worker outlives Runner upgrades (one
// started before it learned to still sends it), so the Runner, which knows it
// asked for the stop, decides here.
func stopReport(ev agent.Event) bool {
	switch ev.Status {
	case "", "unknown", "provider_error", "error_during_execution":
	default:
		return false
	}
	if ev.Account != nil {
		switch ev.Account.State {
		case "", "unknown", "available":
		default:
			return false
		}
	}
	return true
}

// stoppedStatus reports whether an agent has finished and cannot be stopped.
func stoppedStatus(status agent.Status) bool {
	switch status {
	case agent.Done, agent.Failed, agent.Stopped, agent.Interrupted:
		return true
	}
	return false
}
