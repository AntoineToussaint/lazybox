// Package rotation supervises native sessions without replacing the Runner's
// logical execution, journal, collection lease, or managed commands.
package rotation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

type Adapter struct {
	// Tasks is installed only for coding conversations. The Runner owns
	// selection and settings. Native references never leave this supervisor.
	Tasks    *TaskPolicy
	Native   agent.Adapter
	Profiles []accounts.Profile
	// Current lists the subscriptions signed in now, so a person can switch a
	// running conversation to one added after it started; nil uses Profiles.
	Current  func() []accounts.Profile
	Eligible []string
	State    *accounts.State
	Resolve  func(accounts.Profile, agent.Open) (agent.Open, error)
	Evidence func() string
	// Switching reports whether an account policy lets the conversation move
	// to another account by itself at a limit now; nil never switches by
	// itself. Without it a limit stops the conversation and the person
	// switches (SwitchProfile).
	Switching func() bool
	// Missing names the claude.ai connectors a conversation on subscription
	// from loses on subscription to (Bench.MissingConnectors), and whether
	// that is known: a subscription never listed is not. Switching by itself
	// goes only to a subscription known to lose none; when only others have
	// capacity it does not switch, and says why, so the person chooses. A
	// switch the person asked for names what was lost. Nil: nothing to keep.
	Missing func(from, to string) (lost []string, known bool)
}

// profiles are the subscriptions signed in now when Current is set, so a
// subscription added after the conversation started can be switched to, by
// the person or automatically; otherwise the list taken at start.
func (a Adapter) profiles() []accounts.Profile {
	if a.Current != nil {
		return a.Current()
	}
	return a.Profiles
}

type session struct {
	tasks taskSessions
	// refused is the refusal at one model's limit the turn's next errors
	// belong to; stoppedAt the last one, until a turn, a switch or a new model.
	refused, stoppedAt *agent.AccountObservation
	attempt            uint64
	mu                 sync.Mutex
	adapter            Adapter
	current            agent.Session
	currentClosed      bool // switch closed the old writer but no replacement opened
	open               agent.Open
	profile            accounts.Profile
	ctx                context.Context
	cancel             context.CancelFunc
	attemptCtx         context.Context
	attemptCancel      context.CancelFunc
	// checkpoint: the conversation moved to this attempt between requests, so
	// the handoff checkpoint travels with the next message instead of a turn.
	checkpoint bool
	events     chan agent.Event
	done       chan struct{}
	history    string
	omitted    bool
	// replayed counts, by agent.ReplayKey, root reply text already in the
	// excerpt from the journal: the host replays its line whole after a
	// re-attachment, and that text must not be remembered twice. It covers
	// only that line: replayedAfter is the last line recorded whole.
	replayed      map[string]int
	replayedAfter uint64
	caps          agent.Capabilities
	// state mirrors attempt/profile/current for DurableState without s.mu,
	// which is held across provider calls and whole rotations.
	stateMu   sync.Mutex
	state     durable
	stateNow  agent.Session
	detaching bool
	// observeFailing: saving the account state failed and was reported;
	// only run reads or writes it.
	observeFailing bool
	// subagents are the sub-agents running in the current native process, by
	// their attempt-prefixed id; spawns the spawning calls not yet matched to
	// one (subagents.go).
	subagents map[string]*subagent
	spawns    map[string]spawnCall
	// ended are the ids of the sub-agents whose turn ended most recently:
	// an announcement that arrives late does not start one of them again.
	ended []string
	// interrupted are the sub-agents the last switch stopped, until the
	// checkpoint that names them is delivered.
	interrupted []subagent
	// now is the clock; tests set it.
	now func() time.Time
	// resumed: the provider carried the native conversation to this attempt
	// (agent.SessionCarrier), so its checkpoint need not repeat the history.
	resumed bool
}

// durable is this layer's re-attachment state; Native is the current native
// session's own state.
type durable struct {
	Attempt    uint64 `json:"attempt"`
	Profile    string `json:"profile"`
	Checkpoint bool   `json:"checkpoint,omitempty"`
	// Subagents run in the native process; Interrupted were stopped by the
	// last switch and are still owed to its checkpoint. A re-attaching
	// Runner keeps both.
	Subagents   []subagent      `json:"subagents,omitempty"`
	Interrupted []subagent      `json:"interrupted,omitempty"`
	Resumed     bool            `json:"resumed,omitempty"`
	Native      json.RawMessage `json:"native,omitempty"`
	Tasks       *taskAttachment `json:"tasks,omitempty"`
}

func (s *session) publish() {
	s.stateMu.Lock()
	s.state = durable{Attempt: s.attempt, Profile: s.profile.ID, Checkpoint: s.checkpoint, Subagents: s.running(), Interrupted: s.interrupted, Resumed: s.resumed}
	// DurableState marshals this snapshot after unlocking. Never share a
	// mutable map with the writer handling the next dispatch.
	if t := s.tasks; t.active != "" {
		s.state.Tasks = &taskAttachment{Execution: s.open.ID, Epoch: t.epoch, Active: t.active, Refs: maps.Clone(t.refs)}
	}
	s.stateNow = s.current
	s.stateMu.Unlock()
}

func (a Adapter) Open(ctx context.Context, o agent.Open) (agent.Session, error) {
	if a.State == nil || a.Resolve == nil {
		return nil, errors.New("rotation requires account state and environment resolver")
	}
	var profile accounts.Profile
	for _, p := range a.Profiles {
		if p.ID == o.Profile {
			profile = p
		}
	}
	if profile.ID == "" {
		return nil, errors.New("rotation profile not found")
	}
	// Validate the whole opt-in pool before starting any native process.
	if err := validPool(a.Profiles, profile.Provider, a.Eligible); err != nil {
		return nil, err
	}
	var resumed durable
	var transcript string
	var replayed map[string]int
	var replayedAfter uint64
	if o.Host != nil && o.Host.Attach != nil {
		transcript = o.Host.Attach.Transcript
		replayed, replayedAfter = maps.Clone(o.Host.Attach.Replayed), o.Host.Attach.Cursor
		if err := json.Unmarshal(o.Host.Attach.State, &resumed); err != nil || resumed.Profile == "" || len(resumed.Native) == 0 {
			return nil, errors.New("rotation state missing for re-attachment")
		}
		if resumed.Profile != profile.ID {
			// The live native process belongs to a profile rotated to earlier.
			profile = accounts.Profile{}
			for _, p := range a.profiles() {
				if p.ID == resumed.Profile {
					profile = p
				}
			}
			if profile.ID == "" {
				return nil, errors.New("rotated profile no longer configured")
			}
			o.Profile = profile.ID
			var err error
			if o, err = a.Resolve(profile, o); err != nil {
				return nil, err
			}
		}
		inner := *o.Host.Attach
		inner.State = resumed.Native
		// Only this attempt's requests reach the native layer, unprefixed.
		inner.Responded = map[string]agent.Operation{}
		prefix := fmt.Sprintf("attempt-%d:", resumed.Attempt)
		for id, response := range o.Host.Attach.Responded {
			if native, ok := strings.CutPrefix(id, prefix); ok {
				response.RequestID = native
				inner.Responded[native] = response
			}
		}
		hosting := *o.Host
		hosting.Attach = &inner
		o.Host = &hosting
	}
	life, cancel := context.WithCancel(ctx)
	attempt, stop := context.WithCancel(life)
	native, err := a.Native.Open(attempt, o)
	if err != nil {
		stop()
		cancel()
		return nil, err
	}
	// Historical forking applies only when this conversation first opens.
	o.ForkThread, o.ForkAfterTurn, o.ForkAfterMessage = "", "", ""
	if o.Host != nil {
		// Later attempts start their own hosts; never re-attach them to this one.
		hosting := *o.Host
		hosting.Attach = nil
		o.Host = &hosting
	}
	if settings, ok := native.(agent.RuntimeSettings); ok {
		o.ProviderSettings = settings.SessionSettings()
	}
	s := &session{attempt: resumed.Attempt, adapter: a, current: native, open: o, profile: profile, ctx: life, cancel: cancel, attemptCtx: attempt, attemptCancel: stop, checkpoint: resumed.Checkpoint, events: make(chan agent.Event, 256), done: make(chan struct{}), caps: native.Capabilities(), replayed: replayed, replayedAfter: replayedAfter}
	if transcript != "" {
		// A re-attached session rebuilds its handoff excerpt from the journal.
		s.remember(transcript)
	}
	s.interrupted, s.resumed = resumed.Interrupted, resumed.Resumed
	if resumed.Tasks.valid(a.Tasks) && resumed.Tasks.Execution == o.ID {
		t := resumed.Tasks
		s.tasks = taskSessions{epoch: t.Epoch, active: t.Active, refs: t.Refs}
	}
	for _, a := range resumed.Subagents {
		if s.subagents == nil {
			s.subagents = map[string]*subagent{}
		}
		s.subagents[a.ID] = &a
	}
	s.publish()
	if agent.IsAssistant(o.Purpose) {
		s.caps.Files = false
		s.caps.Subagents = false
	}
	go s.run()
	return s, nil
}

// validPool admits only isolated profiles of the provider: switching to one
// never touches the credentials a sibling conversation uses.
func validPool(profiles []accounts.Profile, provider string, ids []string) error {
	for _, id := range ids {
		found := false
		for _, p := range profiles {
			if p.ID == id && p.Provider == provider && p.Isolation == "environment" {
				found = true
			}
		}
		if !found {
			return errors.New("rotation pool must contain isolated profiles of the selected provider")
		}
	}
	return nil
}
func (s *session) Reference() string { s.mu.Lock(); defer s.mu.Unlock(); return s.current.Reference() }

// HostID is the current profile's native host (agent.Hosted).
func (s *session) HostID() string                   { s.mu.Lock(); defer s.mu.Unlock(); return agent.HostOf(s.current) }
func (s *session) Capabilities() agent.Capabilities { return s.caps }

// Title asks the current profile's session (agent.Titler).
func (s *session) Title(ctx context.Context, description string) (string, error) {
	s.mu.Lock()
	current := s.current
	s.mu.Unlock()
	return agent.TitleOf(ctx, current, description)
}

// replayedEvent reports, and consumes, an event the journal recorded before
// the restart (so the excerpt holds its text). The replay ends with the first
// line completed after the last one recorded whole.
func (s *session) replayedEvent(ev agent.Event) bool {
	if s.replayed == nil {
		return false
	}
	seen := false
	if key := agent.ReplayKey(ev); s.replayed[key] > 0 {
		s.replayed[key]--
		seen = true
	}
	if !ev.Partial && ev.Cursor > s.replayedAfter {
		s.replayed = nil
	}
	return seen
}

func (s *session) remember(text string) {
	const limit = 128 << 10
	if len(text) > limit {
		text = text[len(text)-limit:]
		s.omitted = true
	}
	s.history += text
	if len(s.history) > limit {
		s.history = s.history[len(s.history)-limit:]
		s.omitted = true
	}
}
func (s *session) Apply(ctx context.Context, op agent.Operation) (agent.Receipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return agent.Receipt{}, s.ctx.Err()
	}
	if op.Kind == agent.Answer || op.Kind == agent.Approve {
		prefix := fmt.Sprintf("attempt-%d:", s.attempt)
		native, ok := strings.CutPrefix(op.RequestID, prefix)
		if !ok {
			return agent.Receipt{}, errors.New("request belongs to an earlier subscription attempt")
		}
		op.RequestID = native
	}
	if op.Kind == agent.StopAgent {
		// Sub-agent ids carry their attempt; one of an earlier subscription
		// attempt ended with that attempt's native session.
		native, ok := strings.CutPrefix(op.AgentID, fmt.Sprintf("attempt-%d:", s.attempt))
		if !ok {
			return agent.Receipt{}, errors.New("sub-agent belongs to an earlier subscription attempt")
		}
		op.AgentID = native
	}
	if op.Kind == agent.Message && op.Origin == nil && s.adapter.Tasks != nil {
		if err := s.routeTask(op); err != nil {
			return agent.Receipt{}, err
		}
	}
	carried := false
	if s.checkpoint && op.Kind == agent.Message {
		// The first request on a new subscription carries the conversation so far.
		op.Context = strings.TrimSpace(s.handoffPrompt(false) + "\n" + op.Context)
		carried = true
	}
	receipt, err := s.current.Apply(ctx, op)
	if err == nil && carried {
		s.checkpoint = false
		s.interrupted = nil
		s.publish()
	}
	if err == nil && op.Kind == agent.Permission {
		// A later subscription attempt starts in the mode now in force.
		s.open.Permission = op.Permission
	}
	if err == nil && op.Kind == agent.Model {
		// A later subscription attempt runs the model now in force, including
		// when the provider's carried settings name the model they started on.
		s.open.Model = op.Model
		s.refused, s.stoppedAt = nil, nil
		if op.Effort != "" {
			s.open.Effort = op.Effort
		}
		s.open.ProviderSettings = withModel(s.open.ProviderSettings, op.Model, op.Effort)
	}
	if err == nil && (op.Kind == agent.Message || op.Kind == agent.Steer) {
		s.remember("\nUSER: " + agent.Prompt(op) + "\n")
	}
	if err == nil && op.Kind == agent.RevokeGrant {
		// A later subscription attempt starts without it.
		s.open.Grants = agent.WithoutGrant(s.open.Grants, op.GrantID)
	}
	return receipt, err
}
func (s *session) emit(ev agent.Event) bool {
	select {
	case s.events <- ev:
		return true
	case <-s.ctx.Done():
		return false
	}
}
func (s *session) run() {
	defer close(s.done)
	defer close(s.events)
	for {
		s.mu.Lock()
		native, attempt, closed := s.current, s.attemptCtx, s.currentClosed
		s.mu.Unlock()
		if closed {
			// Do not drain stale activity from a stopped attempt. Resume must
			// continue the conversation in a new process, not try to reattach.
			s.emit(agent.Event{Type: "process_exit", Status: "exited", Text: "native process exited during subscription switch"})
			return
		}
		ev, err := native.Receive(attempt)
		if err != nil {
			// A switch the person asked for closed this attempt: read the next.
			s.mu.Lock()
			switched := s.current != native || s.currentClosed
			s.mu.Unlock()
			if switched && s.ctx.Err() == nil {
				continue
			}
			s.stateMu.Lock()
			detaching := s.detaching
			s.stateMu.Unlock()
			if s.ctx.Err() == nil && !detaching {
				// "exited" when the native process's exit was observed: the
				// engine then faults the conversation as ended (agent.ProcessExitFault),
				// not as a lost stream a re-attachment settles.
				status := "unknown"
				if errors.Is(err, agent.ErrProcessExited) {
					status = "exited"
				}
				s.emit(agent.Event{Type: "process_exit", Status: status, Text: err.Error()})
			}
			return
		}
		s.mu.Lock()
		if s.current != native || s.currentClosed {
			// Read from an attempt that was switched away meanwhile.
			s.mu.Unlock()
			continue
		}
		ev.Attempt = s.attempt
		if ev.RequestID != "" {
			ev.RequestID = fmt.Sprintf("attempt-%d:%s", s.attempt, ev.RequestID)
		}
		// Child native IDs can also be recycled after a process restart.
		if ev.AgentID != "" && ev.AgentID != "root" {
			ev.AgentID = fmt.Sprintf("attempt-%d:%s", s.attempt, ev.AgentID)
		}
		if ev.ParentAgentID != "" && ev.ParentAgentID != "root" {
			ev.ParentAgentID = fmt.Sprintf("attempt-%d:%s", s.attempt, ev.ParentAgentID)
		}
		s.mu.Unlock()
		root := ev.AgentID == "" || ev.AgentID == "root"
		s.mu.Lock()
		s.nameRefusal(&ev, root)
		s.track(ev, root, s.clock())
		s.mu.Unlock()
		if ev.Account != nil {
			s.mu.Lock()
			id := s.profile.ID
			s.mu.Unlock()
			// Saving what the provider said about the subscription is the
			// Runner's bookkeeping: a write that fails (a full disk) is
			// reported once and never stops reading the agent.
			if err = s.adapter.State.Observe(id, *ev.Account); err != nil && !s.observeFailing {
				log.Printf("subscription %s: account state not saved: %v", id, err)
				s.observeFailing = true
				if !s.emit(agent.StorageError("the subscription status", err)) {
					return
				}
			} else if err == nil {
				s.observeFailing = false
			}
		}
		s.mu.Lock()
		if replayed := s.replayedEvent(ev); root && ev.Type == "message_delta" && !replayed {
			s.remember(ev.Text)
		}
		if root && ev.Type == agent.GrantEvent {
			// A later subscription attempt starts holding it too.
			if g, err := agent.GrantOf(ev, time.Now()); err == nil {
				s.open.Grants = agent.WithGrant(s.open.Grants, g)
			}
		}
		if root && ev.Type == agent.GrantDroppedEvent {
			// Nor does a later attempt get one the provider dropped.
			if id, ok := agent.DroppedGrant(ev); ok {
				s.open.Grants = agent.WithoutGrant(s.open.Grants, id)
			}
		}
		s.mu.Unlock()
		s.mu.Lock()
		pooled := len(s.adapter.Eligible) > 0 && s.adapter.Switching != nil
		s.mu.Unlock()
		pooled = pooled && s.adapter.Switching()
		if root && ev.Type == "failure" && ev.Account != nil && rotatable(ev.Account.State) && pooled {
			observed := ev
			observed.Type = "capacity_observation"
			if !s.emit(observed) {
				return
			}
			if err = s.rotate(ev.Account.State, ev.Account.ModelLimit()); err == nil {
				continue
			}
			ev.Text = err.Error()
		}
		if !s.emit(ev) {
			return
		}
	}
}

// nameRefusal gives the errors that follow a refusal at one model's limit that
// limit and its reset. A provider's later errors for the same request (its
// sub-agents' too) say only "rate limited" or "out of credits", which would
// read as the whole account's. Holds s.mu.
func (s *session) nameRefusal(ev *agent.Event, root bool) {
	account := ev.Account
	switch {
	case account != nil && account.ModelLimit() != "":
		refused := *account
		if refused.ResetAt == 0 && s.stoppedAt != nil && s.stoppedAt.ModelLimit() == refused.ModelLimit() {
			refused.ResetAt = s.stoppedAt.ResetAt
		}
		s.refused, s.stoppedAt = &refused, &refused
	case ev.Type == "failure" && s.refused != nil && account != nil && account.ResetAt == 0 && (account.State == "exhausted" || account.State == "throttled"):
		named := *s.refused
		named.Windows = nil
		ev.Account = &named
	case account != nil && account.State == "available", root && ev.Type == "message_delta", root && ev.Type == "turn_ended":
		// A request got through, or the turn is over: a later error is its own.
		s.refused = nil
	case root && ev.Type == "turn_started":
		s.refused, s.stoppedAt = nil, nil
	}
}

func rotatable(state string) bool {
	return state == "exhausted" || state == "throttled" || state == "auth_required"
}

// rotate switches to a subscription with capacity; modelLimit is the model's
// limit the conversation was refused at, or "".
func (s *session) rotate(reason, modelLimit string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tried := map[string]bool{s.profile.ID: true}
	var available, probes []accounts.Profile
	now := time.Now()
	current := s.adapter.profiles()
	for _, id := range s.adapter.Eligible {
		for _, p := range current {
			if p.ID != id || tried[id] || p.Provider != s.profile.Provider || p.Isolation != "environment" {
				continue
			}
			tried[id] = true
			switch s.adapter.State.RotationCapacity(id, now, modelLimit) {
			case accounts.CapacityReported:
				available = append(available, p)
			case accounts.ProbeAllowed:
				probes = append(probes, p)
			}
		}
	}
	candidates := append(available, probes...)
	if len(candidates) == 0 {
		return errors.New("no enabled subscription has available capacity; authenticate or wait for reset")
	}
	// Decided before anything stops: the running attempt is untouched when
	// no subscription keeps the conversation's connectors.
	if candidates, held := s.keepingConnectors(candidates); len(candidates) == 0 {
		return held
	} else {
		return s.switchLocked(reason, modelLimit, candidates, true, false)
	}
}

// SwitchProfile moves the conversation to profile id because the person asked
// (agent.ProfileSwitcher). Unlike automatic rotation it takes the chosen
// profile even when its last observation says it is unavailable: the person
// may know better, and a provider refusal comes back as a limit again.
// Switching closes the native process and every sub-agent it runs: while any
// runs it is refused (agent.ErrSubagentsRunning) unless stopSubagents says the
// person chose to stop them. Retrying on the current subscription keeps the
// process, and them.
func (s *session) SwitchProfile(id string, continueTurn, stopSubagents bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return s.ctx.Err()
	}
	if id == s.profile.ID {
		if !continueTurn {
			return errors.New("the conversation already uses this subscription")
		}
		return s.retryLocked()
	}
	for _, p := range s.adapter.profiles() {
		if p.ID == id {
			if p.Provider != s.profile.Provider {
				return errors.New("a conversation can only switch to a subscription of its own provider")
			}
			if running := s.running(); len(running) > 0 && !stopSubagents {
				return subagentsRunningError(running)
			}
			return s.switchLocked("requested", "", []accounts.Profile{p}, continueTurn, true)
		}
	}
	return errors.New("subscription not found")
}

// SetRotation replaces the automatic-switching pool (agent.ProfileSwitcher).
func (s *session) SetRotation(ids []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := validPool(s.adapter.profiles(), s.profile.Provider, ids); err != nil {
		return err
	}
	s.adapter.Eligible = append([]string(nil), ids...)
	return nil
}

// retryLocked continues the interrupted request on the same subscription and
// native conversation, as after its limit reset. No operation is replayed:
// the agent is asked to continue what the conversation already holds.
func (s *session) retryLocked() error {
	if !s.emit(agent.Event{Type: "profile_changed", Text: s.profile.ID, SessionID: s.current.Reference(), Status: "retry_same_profile", Data: s.switchData(s.profile.ID, "requested", true)}) {
		return s.ctx.Err()
	}
	prompt := "The previous turn stopped because this subscription reached a usage limit. Continue the latest user request from where it stopped. Inspect current files and retained command IDs first; do not repeat completed changes, commands or external actions."
	if _, err := s.current.Apply(s.ctx, agent.Operation{ID: fmt.Sprintf("retry-%s-%d", s.profile.ID, time.Now().UnixNano()), Kind: agent.Message, Text: prompt}); err != nil {
		return fmt.Errorf("continuing on %s failed; delivery must be reconciled before retry: %w", s.profile.ID, err)
	}
	return nil
}

// switchData describes a switch for the conversation: where it came from and
// what that subscription last reported, so a client can say when it resets.
func (s *session) switchData(from, reason string, requested bool) json.RawMessage {
	observed := s.adapter.State.Observation(from)
	if s.stoppedAt != nil {
		// The account serves other models; this conversation stopped at one's limit.
		observed.State, observed.ResetAt = s.stoppedAt.State, s.stoppedAt.ResetAt
	}
	data, _ := json.Marshal(map[string]any{"from": from, "reason": reason, "requested": requested, "fromState": observed.State, "resetAt": observed.ResetAt})
	return data
}

// connectorsLost is what moving to subscription id loses of the
// conversation's claude.ai connectors, and whether that is known.
func (s *session) connectorsLost(id string) ([]string, bool) {
	if s.adapter.Missing == nil {
		return nil, true
	}
	return s.adapter.Missing(s.profile.ID, id)
}

// keepingConnectors are the candidates an automatic switch may take: those
// known to keep every claude.ai connector of the conversation, in order.
// When none is, the error says which connectors the others lack, or that
// their connectors are unknown, for the person to choose.
func (s *session) keepingConnectors(candidates []accounts.Profile) ([]accounts.Profile, error) {
	var keep []accounts.Profile
	var reasons []string
	for _, p := range candidates {
		lost, known := s.connectorsLost(p.ID)
		switch {
		case known && len(lost) == 0:
			keep = append(keep, p)
		case !known:
			reasons = append(reasons, fmt.Sprintf("%s has not listed its claude.ai connectors", nameOf(p)))
		default:
			reasons = append(reasons, fmt.Sprintf("%s lacks %s", nameOf(p), strings.Join(lost, ", ")))
		}
	}
	if len(keep) > 0 {
		return keep, nil
	}
	return nil, fmt.Errorf("did not switch by itself: this conversation would lose claude.ai connectors (%s). Switch subscription yourself to continue without them, or list them again in Settings → MCP servers", strings.Join(reasons, "; "))
}

func nameOf(p accounts.Profile) string {
	if p.Label != "" {
		return p.Label
	}
	return p.ID
}

// withMissing adds to a switch's data the claude.ai connectors it lost, as
// "missingConnectors", or that the new subscription's are unknown
// ("connectorsUnknown"): the conversation's switch line says so.
func withMissing(data json.RawMessage, missing []string, known bool) json.RawMessage {
	fields := map[string]any{}
	_ = json.Unmarshal(data, &fields)
	if len(missing) > 0 {
		fields["missingConnectors"] = missing
	}
	if !known {
		fields["connectorsUnknown"] = true
	}
	out, err := json.Marshal(fields)
	if err != nil {
		return data
	}
	return out
}

// handoffPrompt is the portable checkpoint a new native conversation starts
// from. continueTurn asks it to finish the latest request; otherwise the
// person's next message follows it.
// When the provider carried the native conversation (s.resumed), its history
// is already there: the checkpoint says only what changed.
func (s *session) handoffPrompt(continueTurn bool) string {
	prompt := "Subscription handoff in the SAME Runner execution and working directory. This is a portable conversation checkpoint, not a native session restore. Inspect current files and retained command IDs before continuing. Do not repeat completed changes, commands or external actions. Previous approvals are invalid. "
	if s.resumed {
		prompt = "Subscription handoff in the SAME Runner execution and working directory. This conversation was resumed natively on another subscription: its history above is intact. Inspect current files and retained command IDs before continuing. Do not repeat completed changes, commands or external actions. Previous approvals are invalid. "
	}
	if continueTurn {
		prompt += "Continue the latest user request.\n"
	} else {
		prompt += "The latest user request was finished; the user's next message follows this checkpoint.\n"
	}
	if !s.resumed {
		if s.omitted {
			prompt += "Earlier conversation was omitted to fit the checkpoint. Ask if necessary.\n"
		}
		prompt += s.history
	}
	prompt += interruptedSection(s.interrupted, s.clock())
	if s.adapter.Evidence != nil {
		evidence := s.adapter.Evidence()
		if len(evidence) > 128<<10 {
			evidence = evidence[:128<<10] + "\n[EVIDENCE TRUNCATED; inspect retained records]"
		}
		prompt += "\nRUNNER EVIDENCE:\n" + evidence
	}
	return prompt
}

// switchLocked replaces the native attempt with the first candidate that
// starts. The old process is closed before any replacement starts, so there is
// never a second writer. continueTurn delivers the checkpoint now as a turn;
// otherwise it waits for the next message. Holds s.mu.
func (s *session) switchLocked(reason, modelLimit string, candidates []accounts.Profile, continueTurn, requested bool) error {
	// Resolve credentials first: a candidate that cannot start must not cost
	// the running agent.
	type prepared struct {
		profile accounts.Profile
		open    agent.Open
		// What the switch to it loses of the conversation's connectors,
		// decided before the running attempt stops.
		lost  []string
		known bool
	}
	var ready []prepared
	var failures []error
	for _, p := range candidates {
		open := s.open
		open.Profile = p.ID
		open.Resume = ""
		var err error
		if open, err = s.adapter.Resolve(p, open); err != nil {
			failures = append(failures, fmt.Errorf("%s: credential context unavailable", p.ID))
			continue
		}
		lost, known := s.connectorsLost(p.ID)
		ready = append(ready, prepared{p, open, lost, known})
	}
	// Resolving credentials and checking connectors can take long enough
	// for a usage refresh to disqualify every candidate. Check again before
	// committing to stop the old process, as well as before each new open.
	if !requested && len(ready) > 0 {
		now := time.Now()
		eligible := ready[:0]
		for _, candidate := range ready {
			if s.adapter.State.Eligible(candidate.profile.ID, now, modelLimit) {
				eligible = append(eligible, candidate)
			}
		}
		if len(eligible) == 0 {
			return errors.New("no enabled subscription has available capacity; authenticate or wait for reset")
		}
		ready = eligible
	}
	if len(ready) == 0 {
		return fmt.Errorf("subscription rotation failed: %s", strings.TrimSpace(fmt.Sprint(errors.Join(failures...))))
	}
	data := s.switchData(s.profile.ID, reason, requested)
	if !s.emit(agent.Event{Type: "profile_switching", Status: reason}) {
		return s.ctx.Err()
	}
	// No replacement writer starts until the old native process has exited;
	// its sub-agents end with it, and the checkpoint names them (with any an
	// earlier switch stopped whose checkpoint was not delivered yet).
	s.interrupted = append(s.running(), s.interrupted...)
	s.forgetSubagents()
	from, reference := s.open, s.current.Reference()
	s.attemptCancel()
	if err := s.current.Close(); err != nil {
		return fmt.Errorf("old provider did not close cleanly: %w", err)
	}
	s.currentClosed = true
	carrier, carries := s.adapter.Native.(agent.SessionCarrier)
	for _, candidate := range ready {
		p, open := candidate.profile, candidate.open
		if s.ctx.Err() != nil {
			return s.ctx.Err()
		}
		if !requested && !s.adapter.State.Eligible(p.ID, time.Now(), modelLimit) {
			failures = append(failures, fmt.Errorf("%s: capacity no longer available", p.ID))
			continue
		}
		// The provider may continue the native conversation itself, with its
		// whole history, under the new account; otherwise, or if that fails,
		// the new session starts from the portable checkpoint.
		resumed := false
		if carries && reference != "" {
			if open.Resume, resumed = carryTo(carrier, from, open, reference); !resumed {
				open.Resume = ""
			}
		}
		attempt, stop := context.WithCancel(s.ctx)
		native, err := s.adapter.Native.Open(attempt, open)
		if err != nil && resumed {
			log.Printf("subscription %s: resuming the carried conversation failed, starting from the checkpoint: %v", p.ID, err)
			stop()
			attempt, stop = context.WithCancel(s.ctx)
			open.Resume, resumed = "", false
			native, err = s.adapter.Native.Open(attempt, open)
		}
		if err != nil {
			stop()
			if errors.Is(err, agent.ErrUnsupported) {
				failures = append(failures, fmt.Errorf("%s: provider cannot preserve this permission profile", p.ID))
			} else {
				failures = append(failures, fmt.Errorf("%s: native session startup failed", p.ID))
			}
			continue
		}
		s.resumed = resumed
		prompt := s.handoffPrompt(true)
		s.attempt++
		s.current = native
		s.currentClosed = false
		s.refused, s.stoppedAt = nil, nil
		s.replayed = nil // A new native session: its lines are not the replayed one.
		s.attemptCtx, s.attemptCancel = attempt, stop
		s.tasks = taskSessions{}
		s.profile = p
		s.open = open
		s.checkpoint = !continueTurn
		s.publish()
		status := "checkpoint_handoff"
		if !continueTurn {
			status = "checkpoint_next_message"
		}
		changed := withResumed(data, resumed)
		if lost := candidate.lost; len(lost) > 0 || !candidate.known {
			changed = withMissing(changed, lost, candidate.known)
		}
		if !s.emit(agent.Event{Type: "profile_changed", Text: p.ID, SessionID: native.Reference(), Status: status, Data: changed}) {
			native.Close()
			return s.ctx.Err()
		}
		if !continueTurn {
			return nil
		}
		_, err = native.Apply(s.ctx, agent.Operation{ID: "handoff-" + p.ID + fmt.Sprint(time.Now().UnixNano()), Kind: agent.Message, Text: prompt})
		if err != nil {
			native.Close()
			return fmt.Errorf("checkpoint delivery failed for %s; delivery must be reconciled before retry", p.ID)
		}
		s.interrupted = nil
		s.publish()
		return nil
	}
	return fmt.Errorf("subscription rotation failed: %s", strings.TrimSpace(fmt.Sprint(errors.Join(failures...))))
}

// carryTo asks the provider to carry the native conversation to open's
// account; false leaves the switch to the portable checkpoint.
func carryTo(carrier agent.SessionCarrier, from, open agent.Open, reference string) (string, bool) {
	resume, err := carrier.Carry(from, open, reference)
	if err != nil || resume == "" {
		if !errors.Is(err, agent.ErrUnsupported) {
			log.Printf("subscription %s: conversation not carried, starting from the checkpoint: %v", open.Profile, err)
		}
		return "", false
	}
	return resume, true
}

// withResumed marks a switch's data with how the conversation continued.
func withResumed(data json.RawMessage, resumed bool) json.RawMessage {
	if !resumed {
		return data
	}
	var fields map[string]any
	if json.Unmarshal(data, &fields) != nil {
		return data
	}
	fields["resumed"] = true
	if out, err := json.Marshal(fields); err == nil {
		return out
	}
	return data
}

func (s *session) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *session) Receive(ctx context.Context) (agent.Event, error) {
	select {
	case ev, ok := <-s.events:
		if !ok {
			return ev, errors.New("provider supervisor ended")
		}
		return ev, nil
	case <-ctx.Done():
		return agent.Event{}, ctx.Err()
	}
}
func (s *session) Close() error {
	s.cancel()
	s.mu.Lock()
	err := s.current.Close()
	s.mu.Unlock()
	<-s.done
	return err
}

func (s *session) DurableState() json.RawMessage {
	s.stateMu.Lock()
	state, native := s.state, s.stateNow
	s.stateMu.Unlock()
	d, ok := native.(agent.Durable)
	if !ok {
		return nil
	}
	if state.Native = d.DurableState(); state.Native == nil {
		return nil
	}
	if !state.Tasks.valid(s.adapter.Tasks) {
		state.Tasks = nil
	}
	data, _ := json.Marshal(state)
	return data
}

// Commit forwards only the current attempt's events: cursors of an attempt
// already rotated away belong to a host that no longer exists.
func (s *session) Commit(ev agent.Event) {
	s.stateMu.Lock()
	current, native := s.state.Attempt, s.stateNow
	s.stateMu.Unlock()
	if c, ok := native.(agent.Committer); ok && ev.Attempt == current {
		c.Commit(ev)
	}
}

// Detach leaves the current native process running for a later Runner.
func (s *session) Detach() error {
	s.stateMu.Lock()
	native := s.stateNow
	s.detaching = true
	s.stateMu.Unlock()
	d, ok := native.(agent.Detacher)
	if !ok {
		return errors.New("native session cannot detach")
	}
	if err := d.Detach(); err != nil {
		s.stateMu.Lock()
		s.detaching = false
		s.stateMu.Unlock()
		return err
	}
	s.cancel()
	<-s.done
	return nil
}

func (s *session) SessionSettings() json.RawMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append(json.RawMessage(nil), s.open.ProviderSettings...)
}

// withModel replaces the model a provider's carried settings name, if they
// name one; other settings, and settings that name none, are kept as they are.
func withModel(settings json.RawMessage, model, effort string) json.RawMessage {
	var fields map[string]json.RawMessage
	if len(settings) == 0 || json.Unmarshal(settings, &fields) != nil || fields["model"] == nil {
		return settings
	}
	fields["model"], _ = json.Marshal(model)
	if effort != "" {
		fields["effort"], _ = json.Marshal(effort)
	}
	data, err := json.Marshal(fields)
	if err != nil {
		return settings
	}
	return data
}
