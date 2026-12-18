package missionv2

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/atomicfile"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/recordlog"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources"
)

var ErrConflict = errors.New("mission changed")

type Member struct{ Key, Repository, Commit string }
type Start struct{ Key, Repository, Branch string }
type Creation struct {
	RequireMerged                                   []DeliveryGate `json:",omitempty"`
	Deliverable                                     string
	Origin                                          *sources.Origin
	Members                                         []Start
	Supervised                                      bool
	MaxRunning                                      uint32
	Title, Goal, Source, Profile, Model, Permission string
	ConsultantProfile, ConsultantModel              string
	SpendCap                                        uint64
	DeliveryReview                                  bool
	// PolicyDigest chooses the policy to pin, listed by ListPolicies; empty
	// is the built-in policy. PolicyContent carries the bytes the Runner
	// resolved for it; only the digest is part of the request.
	PolicyDigest  string `json:",omitempty"`
	PolicyContent string `json:"-"`
}
type Mission struct {
	PolicyPin                PolicyPin
	ID, Key, Workspace, Head string
	Creation
	Baseline     []Member
	AuditSources []Member `json:",omitempty"`
	Created      time.Time
}
type Pin struct {
	Workspace, Artifact, Digest, Content string
	Version                              uint32
}
type Post struct {
	PlanDigest             string `json:",omitempty"`
	Sequence, ReplyTo      uint64
	Actor, Recipient, Text string
}
type Reservation struct {
	Execution, Operation, Text string
	Amount                     uint64
}
type Signoff struct{ Actor, Subject, Manifest, Plan, Criterion, Note string }
type Repair struct {
	ID, Run, Criterion, Member, Brief string
	DependsOn                         []string
}
type BoardReceipt struct {
	Sequence         uint64
	Execution, State string
}
type Acceptance struct {
	Sequence                   uint64
	Candidate, Workspace, Note string
	At                         time.Time
}
type State struct {
	RecoveryFailures                              uint32
	RecoveryDetail                                string
	Acceptances                                   []Acceptance
	PreviousCoordinatorWorkspaces                 []string
	WakesDecided, UnknownWakes, RecoveredReceipts uint64
	AcceptedAt                                    time.Time
	AcceptanceNote                                string
	Measured                                      map[string]uint64
	UnpricedCharged                               uint64
	BoardReceipts                                 []BoardReceipt
	Signs                                         []Signoff
	Repairs                                       []Repair
	Starts, Wakes                                 []time.Time
	LastLate                                      uint64
	Quiesced                                      bool
	ResumeStatus                                  string
	PreviousHeads                                 []string
	RetiredWorkspaces                             []string
	VerifierChanges                               map[string][]string
	VerifierEpoch                                 map[string]uint64
	Tick                                          *Tick
	Progress, ProgressCursor, BoardCursor         uint64
	WakesWithoutProgress                          int
	LastProgress, LastNews                        time.Time
	Held                                          bool
	Attempts                                      []Attempt
	Candidate                                     *Candidate
	Checks                                        []CheckRun
	Verifiers                                     map[string]string
	Reservations                                  map[string]Reservation
	Charged                                       uint64
	Mission
	Generation uint64
	// Decided is the sequence of the last event that changed what an owner or
	// agent decides on (plan, attempts, candidate, checks, controls). Receipts,
	// spend settlement, ticks and board text advance Generation but not Decided,
	// so a decision made on a view at or after Decided is still current.
	Decided            uint64
	Status             string
	Proposed, Approved *Pin
	Rounds             []Round
	Board              []Post
}

// Each line is a complete transition. The creation record reserves both the workspace
// and execution IDs before the Runner can provision either resource.
type Event struct {
	Observed, Unpriced uint64
	BoardReceipt       *BoardReceipt
	Sign               *Signoff            `json:"sign,omitempty"`
	Repair             *Repair             `json:"repair,omitempty"`
	Policy             *PolicyPin          `json:"policy,omitempty"`
	VerifierChanges    map[string][]string `json:"verifierChanges,omitempty"`
	Tick               *Tick               `json:"tick,omitempty"`
	At                 time.Time           `json:"at"`
	Request            json.RawMessage     `json:"request,omitempty"`
	Held               bool                `json:"held,omitempty"`
	Cap                uint64              `json:"cap,omitempty"`
	Attempt            *Attempt            `json:"attempt,omitempty"`
	Candidate          *Candidate          `json:"candidate,omitempty"`
	Check              *CheckRun           `json:"check,omitempty"`
	Verifiers          map[string]string   `json:"verifiers,omitempty"`
	Reservation        *Reservation        `json:"reservation,omitempty"`
	Charge             uint64              `json:"charge,omitempty"`
	Round              *Round              `json:"round,omitempty"`
	// Roster holds the further seats of a round Round starts, one per
	// policy role after the first.
	Roster []Round `json:"roster,omitempty"`
	// Role addresses a roster seat (a finding response names its role).
	Role          string            `json:"role,omitempty"`
	Review        *Review           `json:"review,omitempty"`
	Response      *Response         `json:"response,omitempty"`
	Finding       string            `json:"finding,omitempty"`
	Exceptions    map[string]string `json:"exceptions,omitempty"`
	Type          string            `json:"type"`
	Sequence      uint64            `json:"sequence"`
	Key           string            `json:"key"`
	RequestDigest string            `json:"requestDigest"`
	Actor         string            `json:"actor"`
	Mission       *Mission          `json:"mission,omitempty"`
	Plan          *Pin              `json:"plan,omitempty"`
	Post          *Post             `json:"post,omitempty"`
	Note          string            `json:"note,omitempty"`
}

type stream struct {
	mu            sync.Mutex
	log           *recordlog.File[Event]
	history       []Event
	keys          map[string]outcome
	id, directory string
	bytes         int
	base          State
	index         func(Event)
	state         State
}

type Store struct {
	version    atomic.Uint64
	workspaces sync.Map
	actors     sync.Map // reserved execution ID to mission ID; includes retired actors
	mu         sync.RWMutex
	dir        string
	streams    map[string]*stream
	unreadable map[string]Unreadable
}

// Unreadable is a mission log the Runner could not load. Nothing drives it,
// and its known executions stay mission actors, so they are refused as
// revoked rather than admitted as ordinary conversations.
type Unreadable struct {
	Err    string
	Actors []string
}

func Open(stateDir string) (*Store, error) {
	dir := filepath.Join(stateDir, "missions-v2")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if err := atomicfile.SyncDir(stateDir); err != nil {
		return nil, err
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	s := &Store{dir: dir, streams: map[string]*stream{}, unreadable: map[string]Unreadable{}}
	for _, file := range files {
		id, ok := strings.CutSuffix(file.Name(), ".jsonl")
		if !ok {
			continue
		}
		// One damaged log must not stop the Runner, legacy missions or the
		// other planned missions: it is set aside and reported instead.
		if err := s.load(id); err != nil {
			s.setAside(id, err)
		}
	}
	return s, nil
}

// setAside records an unreadable mission and indexes every execution its
// records name, read leniently line by line.
func (s *Store) setAside(id string, cause error) {
	u := Unreadable{Err: cause.Error()}
	if raw, err := os.ReadFile(filepath.Join(s.dir, id+".jsonl")); err == nil {
		seen := map[string]bool{}
		add := func(actor string) {
			if actor != "" && !seen[actor] {
				seen[actor] = true
				u.Actors = append(u.Actors, actor)
				s.actors.Store(actor, id)
			}
		}
		var c checkpoint
		if cp, err := os.ReadFile(filepath.Join(s.dir, id+".checkpoint")); err == nil && json.Unmarshal(cp, &c) == nil {
			for _, head := range append(slices.Clone(c.State.PreviousHeads), c.State.Head) {
				add(head)
			}
			for _, a := range c.State.Attempts {
				add(a.Execution)
			}
			for _, r := range c.State.Rounds {
				add(r.Execution)
			}
		}
		for _, line := range bytes.Split(raw, []byte("\n")) {
			var e Event
			if json.Unmarshal(line, &e) != nil {
				continue
			}
			if e.Mission != nil {
				add(e.Mission.Head)
			}
			if e.Attempt != nil {
				add(e.Attempt.Execution)
			}
			if e.Round != nil {
				add(e.Round.Execution)
			}
			for _, r := range e.Roster {
				add(r.Execution)
			}
		}
	}
	s.unreadable[id] = u
}

// Unreadable lists the mission logs set aside at startup.
func (s *Store) Unreadable() map[string]Unreadable {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]Unreadable, len(s.unreadable))
	for id, u := range s.unreadable {
		out[id] = Unreadable{Err: u.Err, Actors: slices.Clone(u.Actors)}
	}
	return out
}

func (s *Store) load(id string) error {
	f, events, err := recordlog.Open[Event](filepath.Join(s.dir, id+".jsonl"), 64<<20)
	if err != nil {
		return err
	}
	st := &stream{id: id, directory: s.dir, log: f, keys: map[string]outcome{}, index: func(e Event) { s.index(id, e) }}
	if err = st.restoreCheckpoint(); err != nil {
		_ = f.Close()
		return err
	}
	if st.base.ID != "" {
		s.index(id, Event{Mission: &st.base.Mission, Candidate: st.base.Candidate})
		for _, a := range st.base.Attempts {
			s.index(id, Event{Attempt: &a})
		}
		for _, r := range st.base.Rounds {
			s.index(id, Event{Round: &r})
		}
		for _, ws := range st.base.PreviousCoordinatorWorkspaces {
			s.workspaces.Store(ws, [3]string{id, "coordinator", ""})
		}
		for _, ws := range st.base.RetiredWorkspaces {
			s.workspaces.Store(ws, [3]string{id, "candidate", ""})
		}
		for _, head := range st.base.PreviousHeads {
			s.actors.Store(head, id)
		}
		s.actors.Store(st.base.Head, id)
		for _, a := range st.base.Attempts {
			s.actors.Store(a.Execution, id)
		}
		for _, r := range st.base.Rounds {
			s.actors.Store(r.Execution, id)
		}
	}

	for _, e := range events {
		if e.Sequence <= st.base.Generation {
			continue
		}
		if err := st.check(id, e); err != nil {
			_ = f.Close()
			return fmt.Errorf("mission %s record %d: %w", id, e.Sequence, err)
		}
		st.apply(e)
	}
	s.streams[id] = st
	return nil
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var errs []error
	for _, st := range s.streams {
		st.mu.Lock()
		errs = append(errs, st.log.Close())
		st.mu.Unlock()
	}
	s.streams = nil
	return errors.Join(errs...)
}

func (st *stream) check(id string, e Event) error {
	if e.Sequence != st.state.Generation+1 || e.Key == "" || e.Actor == "" || e.RequestDigest == "" {
		return errors.New("invalid event envelope")
	}
	if _, exists := st.keys[e.Key]; exists {
		return errors.New("duplicate operation")
	}
	if e.Type == "mission.created" {
		if st.state.ID != "" || e.Mission == nil || e.Mission.ID != id || e.Mission.Head == "" || e.Mission.Workspace == "" {
			return errors.New("invalid mission creation")
		}
		return nil
	}
	if st.state.ID == "" {
		return errors.New("missing mission creation")
	}
	if e.Round == nil && len(e.Roster) > 0 {
		return ErrConflict
	}
	if e.Round != nil {
		if err := validRoster(e); err != nil {
			return err
		}
	}
	switch e.Type {
	case "tick.decided", "tick.result":
		if e.Tick == nil || e.Tick.Key == "" {
			return ErrConflict
		}
	case "board.delivery":
		if e.BoardReceipt == nil {
			return errors.New("missing board delivery")
		}
	case "criterion.signed":
		if e.Sign == nil {
			return errors.New("missing attributable sign-off")
		}
	case "kernel.recovery", "kernel.recovered":
	case "mission.reopened":
		if e.Mission == nil || e.Mission.ID != id || e.Mission.Head == "" || e.Mission.Workspace == "" || st.state.Status != "accepted" {
			return ErrConflict
		}
	case "policy.changed", "mission.control", "mission.cancelled", "verifier.approved", "mission.quiesced", "mission.reactivated":
	case "check.requested", "check.result":
		if e.Check == nil || e.Check.ID == "" {
			return ErrConflict
		}
	case "task.reserved", "task.running", "task.reported", "task.done", "task.stopped":
		if e.Attempt == nil || e.Attempt.ID == "" || e.Attempt.Execution == "" || e.Attempt.Workspace == "" {
			return ErrConflict
		}
	case "candidate.reserved", "candidate.ready", "candidate.publication", "candidate.accepted":
		if e.Candidate == nil || e.Candidate.ID == "" || outputDigest(e.Candidate.Members, e.Candidate.Reports) != e.Candidate.Digest {
			return ErrConflict
		}
	case "spend.reserved", "spend.settled":
		if e.Reservation == nil || e.Reservation.Amount == 0 {
			return errors.New("missing paid reservation")
		}
	case "council.started":
		if e.Round == nil || e.Round.Execution == "" || e.Round.Number < 1 || e.Round.Number > 2 {
			return ErrConflict
		}
		if e.Round.Phase == "delivery" {
			if c := st.state.Candidate; c == nil || c.Digest != e.Round.Digest {
				return ErrConflict
			}
		} else if st.state.Proposed == nil || st.state.Proposed.Digest != e.Round.Digest {
			return ErrConflict
		}
	case "council.notified", "council.closed", "council.reviewed", "council.responded", "council.concern", "council.late":
		if len(st.state.Rounds) == 0 {
			return ErrConflict
		}
		if e.Type == "council.reviewed" && e.Review == nil || e.Type == "council.responded" && e.Response == nil {
			return ErrConflict
		}
	case "coordinator.ready":
		if st.state.Status != "preparing" {
			return ErrConflict
		}
	case "plan.proposed":
		if e.Plan == nil || e.Plan.Version == 0 || Digest(e.Plan.Content) != e.Plan.Digest {
			return errors.New("invalid plan pin")
		}
	case "plan.approved", "plan.rejected":
		if st.state.Proposed == nil {
			return ErrConflict
		}
	case "board.posted":
		if e.Post == nil || e.Post.Sequence != e.Sequence || e.Post.Actor != e.Actor {
			return errors.New("invalid board post")
		}
	default:
		return fmt.Errorf("unknown event %q", e.Type)
	}
	return nil
}

func fold(s *State, e Event) {
	if e.Type == "task.reserved" {
		s.Starts = append(pruneHour(s.Starts, e.At), e.At)
	}
	if e.Tick != nil && e.Type == "tick.decided" && e.Tick.Action == "wake" {
		s.WakesDecided++
		s.Wakes = append(pruneHour(s.Wakes, e.At), e.At)
	}
	if e.Actor == "owner" || e.Type == "task.done" || e.Type == "task.reserved" || e.Type == "plan.approved" || e.Type == "check.result" && e.Check.Status == "passed" {
		s.Progress = e.Sequence
		s.LastProgress = e.At
		s.LastNews = e.At
		s.WakesWithoutProgress = 0
	}
	if e.Post != nil && e.Post.Actor != s.Head {
		s.LastNews = e.At
	}
	for id, paths := range e.VerifierChanges {
		s.VerifierChanges[id] = slices.Clone(paths)
		s.VerifierEpoch[id] = e.Sequence
	}
	if e.Type == "task.reported" && e.Post != nil {
		s.Board = append(s.Board, *e.Post)
	}

	switch e.Type {
	case "tick.decided":
		t := *e.Tick
		s.Tick = &t
		if e.Reservation != nil {
			if s.Reservations == nil {
				s.Reservations = map[string]Reservation{}
			}
			s.Reservations[t.Execution+"/"+t.Key] = *e.Reservation
		}
		if t.Action == "evaluate" {
			c := e.Candidate.Copy()
			s.Candidate = &c
			s.Tick.Outcome = "done"
		}
		if t.Action == "escalate" {
			s.Held = true
			s.Tick.Outcome = "done"
			s.Board = append(s.Board, Post{Sequence: e.Sequence, Actor: "policy", Recipient: "all", Text: t.Text})
		}
	case "tick.result":
		t := *e.Tick
		if t.ExistingReceipt {
			s.RecoveredReceipts++
		}
		if t.Outcome == "delivery-unknown" {
			s.UnknownWakes++
		}
		s.Tick = &t
		if t.Outcome == "accepted" || t.Outcome == "acknowledged" || t.Outcome == "queued" || t.Outcome == "delivery-unknown" {
			for _, p := range s.Board {
				if p.Sequence > s.BoardCursor && p.Sequence <= t.BoardThrough && p.Actor != s.Head && (p.Recipient == "all" || p.Recipient == "coordinator") {
					s.recordBoardDelivery(BoardReceipt{Sequence: p.Sequence, Execution: s.Head, State: t.Outcome})
				}
			}
			s.BoardCursor = t.BoardThrough
			s.ProgressCursor = t.ProgressThrough
			s.WakesWithoutProgress++
			if t.Outcome == "delivery-unknown" {
				s.Held = true
			}
		} else {
			delete(s.Reservations, t.Execution+"/"+t.Key)
		}
	case "criterion.signed":
		s.Signs = append(s.Signs, *e.Sign)
	case "policy.changed":
		s.PolicyPin = *e.Policy
	case "mission.quiesced":
		s.Held = true
		s.Quiesced = true
		s.closeOpenSeats("missing", true)
		for i, a := range s.Attempts {
			if a.Status == "starting" || a.Status == "running" {
				s.Attempts[i].Status = "stopped"
			}
		}
	case "mission.reopened":
		s.PreviousHeads = append(s.PreviousHeads, s.Head)
		s.PreviousCoordinatorWorkspaces = append(s.PreviousCoordinatorWorkspaces, s.Workspace)
		s.Head, s.Workspace = e.Mission.Head, e.Mission.Workspace
		if s.Candidate != nil {
			s.RetiredWorkspaces = append(s.RetiredWorkspaces, s.Candidate.Workspace)
		}
		s.Candidate = nil
		s.Quiesced, s.Held = false, false
		s.ResumeStatus = "approved"
		s.Status = "preparing"
	case "mission.reactivated":
		s.PreviousHeads = append(s.PreviousHeads, s.Head)
		s.Head = e.Note
		s.Quiesced = false
		s.Held = false
		s.ResumeStatus = s.Status
		s.Status = "preparing"
	case "kernel.recovery":
		s.RecoveryFailures++
		s.RecoveryDetail = e.Note
		if e.Held {
			s.Held = true
		}
	case "kernel.recovered":
		s.RecoveryFailures = 0
		s.RecoveryDetail = ""
	case "mission.control":
		if !e.Held {
			s.RecoveryDetail = ""
			s.RecoveryFailures = 0
		}
		s.Held = e.Held
		s.SpendCap = e.Cap
	case "mission.cancelled":
		s.Held = true
		s.Status = "cancelled"
	case "verifier.approved":
		maps.Copy(s.Verifiers, e.Verifiers)
		for id := range e.Verifiers {
			delete(s.VerifierChanges, id)
			s.VerifierEpoch[id] = e.Sequence
		}
	case "check.requested":
		s.Checks = append(s.Checks, *e.Check)
	case "check.result":
		if e.Repair != nil {
			s.Repairs = append(s.Repairs, *e.Repair)
			s.Candidate.Status = "repair-required"
			if e.Held {
				s.Held = true
				s.RecoveryDetail = e.Note
			}
		}
		for i, r := range s.Checks {
			if r.ID == e.Check.ID {
				s.Checks[i] = *e.Check
				break
			}
		}
	case "task.reserved", "task.running", "task.reported", "task.done", "task.stopped":
		foldAttempt(s, e)
	case "candidate.reserved", "candidate.ready", "candidate.publication", "candidate.accepted":
		c := e.Candidate.Copy()
		s.Candidate = &c
		if e.Type == "candidate.accepted" {
			s.Status = "accepted"
			s.AcceptedAt = e.At
			s.Acceptances = append(s.Acceptances, Acceptance{Sequence: e.Sequence, Candidate: c.ID, Workspace: s.Workspace, Note: e.Note, At: e.At})
			s.AcceptanceNote = e.Note
		}
		s.appendCouncil(e)
	case "spend.reserved":
		if s.Reservations == nil {
			s.Reservations = map[string]Reservation{}
		}
		s.Reservations[e.Reservation.Execution+"/"+e.Reservation.Operation] = *e.Reservation
	case "spend.settled":
		delete(s.Reservations, e.Reservation.Execution+"/"+e.Reservation.Operation)
		s.Charged += e.Charge
		s.UnpricedCharged += e.Unpriced
		if s.Measured == nil {
			s.Measured = map[string]uint64{}
		}
		if e.Observed > s.Measured[e.Reservation.Execution] {
			s.Measured[e.Reservation.Execution] = e.Observed
		}
	case "council.started":
		s.appendCouncil(e)
	case "council.late":
		s.LastLate = e.Sequence
	case "council.concern":
		i := s.seatIndex(func(r Round) bool { return r.Execution == e.Actor })
		s.Rounds[i].Concern = e.Note
		s.Rounds[i].Refused = e.Review
	case "council.notified":
		// The head is told once per round, when every seat has closed.
		for i, r := range s.Rounds {
			if r.Execution == e.Finding {
				for j := range s.Rounds {
					if sameRound(s.Rounds[j], r) {
						s.Rounds[j].Notified = true
					}
				}
				s.Rounds[i].Notified = true
			}
		}
	case "council.closed":
		r := &s.Rounds[s.seatIndex(func(r Round) bool { return e.Finding != "" && r.Execution == e.Finding })]
		r.Closed = true
		r.Outcome = e.Note
	case "council.reviewed":
		r := &s.Rounds[s.seatIndex(func(r Round) bool { return r.Execution == e.Actor })]
		r.Review = e.Review
		r.Outcome = "submitted"
		r.Closed = true
		r.Concern = ""
		r.Refused = nil
	case "council.responded":
		r := &s.Rounds[s.seatIndex(func(r Round) bool { return r.Role == e.Role })]
		if r.Responses == nil {
			r.Responses = map[string]Response{}
		}
		r.Responses[e.Finding] = *e.Response
	case "mission.created":
		s.Mission = *e.Mission
		s.Status = "preparing"
	case "coordinator.ready":
		s.Status = "planning"
		if s.ResumeStatus != "" && s.ResumeStatus != "preparing" {
			s.Status = s.ResumeStatus
		}
		s.ResumeStatus = ""
	case "plan.proposed":
		s.appendCouncil(e)
		s.Proposed = e.Plan
		s.Status = "awaiting-approval"
	case "plan.approved":
		if s.Approved != nil {
			impact := s.RevisionImpact(s.Proposed)
			for i, a := range s.Attempts {
				if a.Plan != s.Approved.Digest {
					continue
				}
				if impact[a.Task] {
					s.Attempts[i].Status = "stale"
				} else {
					s.Attempts[i].Plan = s.Proposed.Digest
				}
			}
		}
		if s.Candidate != nil {
			s.RetiredWorkspaces = append(s.RetiredWorkspaces, s.Candidate.Workspace)
		}
		s.Repairs = nil
		s.VerifierChanges = map[string][]string{}
		s.VerifierEpoch = map[string]uint64{}
		for criterion := range e.Verifiers {
			s.VerifierEpoch[criterion] = e.Sequence
		}
		s.Verifiers = maps.Clone(e.Verifiers)
		s.Candidate = nil
		s.Approved = s.Proposed
		s.Proposed = nil
		s.Status = "approved"
	case "plan.rejected":
		s.Proposed = nil
		if s.Approved == nil {
			s.Status = "planning"
		} else {
			s.Status = "approved"
		}
	case "board.delivery":
		s.recordBoardDelivery(*e.BoardReceipt)
	case "board.posted":
		s.Board = append(s.Board, *e.Post)
	}
	s.Generation = e.Sequence
	if !bookkeeping[e.Type] {
		s.Decided = e.Sequence
	}
}

// bookkeeping events record delivery, cost or scheduling around a decision
// without changing any state a decision is taken on.
var bookkeeping = map[string]bool{
	"board.delivery": true, "board.posted": true, "spend.reserved": true, "spend.settled": true,
	"tick.decided": true, "tick.result": true, "kernel.recovery": true, "kernel.recovered": true,
	"council.notified": true,
}

// Current reports whether a request made on the view at generation expected
// still describes the decision state: nothing but bookkeeping happened since.
func (s State) Current(expected uint64) bool {
	return expected >= s.Decided && expected <= s.Generation
}

func (st *stream) apply(e Event) {
	fold(&st.state, e)
	st.keys[e.Key] = outcome{Sequence: e.Sequence, Digest: e.RequestDigest}
	st.index(e)
	raw, _ := json.Marshal(e)
	st.bytes += len(raw) + 1
	st.history = append(st.history, e)
}

func clone(s State) State {
	s.BoardReceipts = slices.Clone(s.BoardReceipts)
	s.Measured = maps.Clone(s.Measured)
	s.Signs = slices.Clone(s.Signs)
	s.Repairs = slices.Clone(s.Repairs)
	for i := range s.Repairs {
		s.Repairs[i].DependsOn = slices.Clone(s.Repairs[i].DependsOn)
	}
	s.Members = slices.Clone(s.Members)
	if s.Origin != nil {
		o := *s.Origin
		s.Origin = &o
	}
	s.Starts = slices.Clone(s.Starts)
	s.Wakes = slices.Clone(s.Wakes)
	s.Acceptances = slices.Clone(s.Acceptances)
	s.PreviousCoordinatorWorkspaces = slices.Clone(s.PreviousCoordinatorWorkspaces)
	s.PreviousHeads = slices.Clone(s.PreviousHeads)
	s.RetiredWorkspaces = slices.Clone(s.RetiredWorkspaces)
	if s.Tick != nil {
		t := *s.Tick
		s.Tick = &t
	}
	s.Checks = slices.Clone(s.Checks)
	s.VerifierEpoch = maps.Clone(s.VerifierEpoch)
	s.VerifierChanges = maps.Clone(s.VerifierChanges)
	for id, p := range s.VerifierChanges {
		s.VerifierChanges[id] = slices.Clone(p)
	}
	s.Verifiers = maps.Clone(s.Verifiers)
	s.Attempts = slices.Clone(s.Attempts)
	for i := range s.Attempts {
		s.Attempts[i] = s.Attempts[i].Copy()
	}
	if s.Candidate != nil {
		c := s.Candidate.Copy()
		s.Candidate = &c
	}
	s.Reservations = maps.Clone(s.Reservations)
	s.Baseline = slices.Clone(s.Baseline)
	s.AuditSources = slices.Clone(s.AuditSources)
	s.Rounds = slices.Clone(s.Rounds)
	for i := range s.Rounds {
		s.Rounds[i] = s.Rounds[i].Copy()
	}
	s.Board = slices.Clone(s.Board)
	if s.Proposed != nil {
		p := *s.Proposed
		s.Proposed = &p
	}
	if s.Approved != nil {
		p := *s.Approved
		s.Approved = &p
	}
	return s
}

func Digest(content string) string {
	h := sha256.Sum256([]byte(content))
	return hex.EncodeToString(h[:])
}

func (s *Store) stream(id string) (*stream, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, bad := s.unreadable[id]; bad {
		return nil, fmt.Errorf("mission %s is unreadable; recover the journal before retrying", id)
	}
	if st := s.streams[id]; st != nil {
		return st, nil
	}
	return nil, os.ErrNotExist
}

func (s *Store) Get(id string) (State, error) {
	st, err := s.stream(id)
	if err != nil {
		return State{}, err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.state.ID == "" {
		return State{}, os.ErrNotExist
	}
	return clone(st.state), nil
}

func (s *Store) List() []State {
	// Snapshot the streams first: waiting on one mission's lock while holding
	// the store's would stall every other mission behind a queued writer.
	s.mu.RLock()
	streams := make([]*stream, 0, len(s.streams))
	for _, st := range s.streams {
		streams = append(streams, st)
	}
	s.mu.RUnlock()
	var all []State
	for _, st := range streams {
		st.mu.Lock()
		if st.state.ID != "" {
			all = append(all, clone(st.state))
		}
		st.mu.Unlock()
	}
	slices.SortFunc(all, func(a, b State) int { return b.Created.Compare(a.Created) })
	return all
}

// CreationID is stable across lost create replies and Runner restarts.
func CreationID(key string) string { return "m2-" + Digest(key)[:32] }

// Create resolves the immutable baseline only for a new request. beforeWrite
// raises the Runner generation before any shared runtime resource can exist.
func (s *Store) Create(key string, req Creation, baseline func() ([]Member, error), beforeWrite func() error) (State, error) {
	if err := validOperation(key); err != nil {
		return State{}, err
	}
	id := CreationID(key)
	s.mu.Lock()
	if s.streams == nil {
		s.mu.Unlock()
		return State{}, os.ErrClosed
	}
	if _, bad := s.unreadable[id]; bad {
		s.mu.Unlock()
		return State{}, fmt.Errorf("mission %s is unreadable; recover the journal before retrying", id)
	}
	st := s.streams[id]
	if st == nil {
		if err := s.load(id); err != nil {
			s.mu.Unlock()
			return State{}, err
		}
		st = s.streams[id]
	}
	s.mu.Unlock()
	state, err := st.change(id, "owner", key, req, func(state State) (Event, error) {
		members, err := baseline()
		if err != nil {
			return Event{}, err
		}
		if err := validateDeliveryGates(req.RequireMerged); err != nil {
			return Event{}, err
		}
		for _, gate := range req.RequireMerged {
			if req.Deliverable != "pull-requests" || !slices.ContainsFunc(members, func(m Member) bool { return m.Key == gate.Member }) {
				return Event{}, fmt.Errorf("verification requires a pull request for selected member %s", gate.Member)
			}
		}
		if err := beforeWrite(); err != nil {
			return Event{}, err
		}
		raw := DefaultPolicy
		if req.PolicyDigest != "" {
			raw = req.PolicyContent
			if Digest(raw) != req.PolicyDigest {
				return Event{}, fmt.Errorf("mission policy %s is not installed or was edited; choose a listed policy", req.PolicyDigest)
			}
		}
		_, policy, err := ParsePolicy(raw)
		if err != nil {
			return Event{}, err
		}

		// Report inputs are immutable Git objects, never workspace members.
		var audit []Member
		if req.Deliverable == "report" && len(members) > 0 {
			if req.Permission != "read-only" || len(req.RequireMerged) > 0 {
				return Event{}, errors.New("repository audits require read-only access and no publication gates")
			}
			audit, members = members, []Member{}
		}
		return Event{Type: "mission.created", Mission: &Mission{AuditSources: audit, PolicyPin: policy, ID: id, Key: key, Creation: req, Baseline: members, Workspace: rand.Text(), Head: rand.Text(), Created: time.Now().UTC()}}, nil
	})
	if err == nil {
		s.actors.Store(state.Head, id)
	}
	return state, err
}

// Outcome reads the projection originally returned for an operation even after compaction.
func (s *Store) Outcome(id, actor, key string) (State, bool, error) {
	stream, err := s.stream(id)
	if err != nil {
		return State{}, false, err
	}
	stream.mu.Lock()
	defer stream.mu.Unlock()
	o, found := stream.keys[actor+"/"+key]
	if !found {
		return State{}, false, nil
	}
	state, err := stream.original(o)
	return state, true, err
}

func (s *Store) ActorMission(execution string) string {
	id, ok := s.actors.Load(execution)
	if !ok {
		return ""
	}
	return id.(string)
}

func (s *Store) Version() uint64 { return s.version.Load() }
func (s *Store) index(id string, e Event) {
	s.version.Add(1)
	if e.Type == "mission.reactivated" {
		s.actors.Store(e.Note, id)
	}
	if e.Attempt != nil {
		s.workspaces.Store(e.Attempt.Workspace, [3]string{id, "task", e.Attempt.Task})
		s.actors.Store(e.Attempt.Execution, id)
	}
	if e.Candidate != nil {
		s.workspaces.Store(e.Candidate.Workspace, [3]string{id, "candidate", ""})
	}
	if e.Mission != nil {
		s.workspaces.Store(e.Mission.Workspace, [3]string{id, "coordinator", ""})
		s.actors.Store(e.Mission.Head, id)
	}
	if e.Round != nil {
		for _, r := range append([]Round{*e.Round}, e.Roster...) {
			s.workspaces.Store(r.Workspace, [3]string{id, "consultant", ""})
			s.actors.Store(r.Execution, id)
		}
	}
}

// validRoster checks that every further seat of a starting round is a
// distinct actor of the same round.
func validRoster(e Event) error {
	seen := map[string]bool{e.Round.Execution: true}
	roles := map[string]bool{e.Round.Role: true}
	for _, r := range e.Roster {
		if r.Execution == "" || r.Workspace == "" || seen[r.Execution] || roles[r.Role] || r.Role == "" || !sameRound(r, *e.Round) || !r.Deadline.Equal(e.Round.Deadline) {
			return ErrConflict
		}
		seen[r.Execution], roles[r.Role] = true, true
	}
	return nil
}

func validOperation(key string) error {
	if strings.TrimSpace(key) == "" || len(key) > 256 {
		return errors.New("a stable operation key of at most 256 bytes is required")
	}
	return nil
}

// Change deduplicates before validating current state. A retry gets the
// original projection even if a later transition superseded that operation.
func (s *Store) Change(id, actor, key string, request any, decide func(State) (Event, error)) (State, error) {
	st, err := s.stream(id)
	if err != nil {
		return State{}, err
	}
	return st.change(id, actor, key, request, decide)
}
func (st *stream) change(id, actor, key string, request any, decide func(State) (Event, error)) (State, error) {
	if err := validOperation(key); err != nil {
		return State{}, err
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return State{}, err
	}
	digest := Digest(fmt.Sprintf("%T\x00%s", request, raw))
	key = actor + "/" + key
	st.mu.Lock()
	defer st.mu.Unlock()
	if i, ok := st.keys[key]; ok {
		if i.Digest != digest {
			return State{}, fmt.Errorf("%w: operation key reused with different content", ErrConflict)
		}
		return st.original(i)
	}
	if len(st.history) >= 256 || st.bytes >= 4<<20 {
		if err := st.compact(); err != nil {
			return State{}, err
		}
	}
	e, err := decide(clone(st.state))
	if err != nil {
		return State{}, err
	}
	e.At = time.Now().UTC()
	e.Request = raw
	e.Sequence = st.state.Generation + 1
	e.Key, e.Actor, e.RequestDigest = key, actor, digest
	if err = st.check(id, e); err != nil {
		return State{}, err
	}
	if err = st.log.Append(e); err != nil {
		return State{}, err
	}
	st.apply(e)
	return clone(st.state), nil
}

func (s *Store) Workspace(id string) (string, string, string) {
	if v, ok := s.workspaces.Load(id); ok {
		r := v.([3]string)
		return r[0], r[1], r[2]
	}
	return "", "", ""
}
