package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/delivery"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
)

// Delivery outcomes (audits/2026-11-22/delivery-outcomes-roadmap.md, milestone E).
//
// One projection, delivery.Project, serves every lookup: by conversation
// (`lazybox delivery status`, the conversation view) and by Mission task (the
// board, the acceptance inbox). A conversation working a Mission task and that
// task resolve to the same attempt, so both say the same thing, before and
// after a Runner restart: everything comes from the work log and the delivery
// journal. The workspace's current files are fingerprinted for the headline
// candidate on every lookup: a cached answer would call files current that a
// commit or an edit had already replaced, and say Delivered for them. Lookups
// that arrive while a fingerprint of the same workspace is under way never take
// its result, which may predate a commit they just made: they share the next
// fingerprint, which starts after all of them (a board refreshing several
// tasks at once still reads each workspace about once per refresh).

type fingerprintCache struct {
	mu         sync.Mutex
	workspaces map[string]*fingerprintState
	// fingerprint replaces Bench.candidate in tests that hold a fingerprint open.
	fingerprint func(workspace string) (string, error)
}

// fingerprintState is one workspace's fingerprint under way, and the next one
// the lookups that arrived during it wait for.
type fingerprintState struct {
	current, next *fingerprintCall
}

type fingerprintCall struct {
	done      chan struct{}
	candidate string
}

// currentCandidate is the workspace's candidate now, or "" when it is gone or
// cannot be read: an outcome is still served, only without a current one.
func (b *Bench) currentCandidate(workspace string) string {
	if workspace == "" {
		return ""
	}
	c := &b.fingerprints
	c.mu.Lock()
	if c.workspaces == nil {
		c.workspaces = map[string]*fingerprintState{}
	}
	st := c.workspaces[workspace]
	if st == nil {
		st = &fingerprintState{}
		c.workspaces[workspace] = st
	}
	if st.current == nil {
		// Nothing under way: run the next fingerprint now (those waiting for
		// it arrived before it starts, so it is fresh for them too).
		call := st.next
		if call == nil {
			call = &fingerprintCall{done: make(chan struct{})}
		}
		st.current, st.next = call, nil
		c.mu.Unlock()
		b.runFingerprint(workspace, st, call)
		return call.candidate
	}
	if st.next == nil {
		st.next = &fingerprintCall{done: make(chan struct{})}
	}
	running, mine := st.current, st.next
	c.mu.Unlock()
	<-running.done
	c.mu.Lock()
	if st.current == nil && st.next == mine {
		st.current, st.next = mine, nil
		c.mu.Unlock()
		b.runFingerprint(workspace, st, mine)
		return mine.candidate
	}
	c.mu.Unlock()
	<-mine.done
	return mine.candidate
}

// runFingerprint fills call and releases its waiters, even if fingerprinting panics.
func (b *Bench) runFingerprint(workspace string, st *fingerprintState, call *fingerprintCall) {
	c := &b.fingerprints
	defer func() {
		c.mu.Lock()
		st.current = nil
		if st.next == nil && c.workspaces[workspace] == st {
			delete(c.workspaces, workspace)
		}
		c.mu.Unlock()
		close(call.done)
	}()
	fingerprint := c.fingerprint
	if fingerprint == nil {
		fingerprint = b.candidate
	}
	if candidate, err := fingerprint(workspace); err == nil {
		call.candidate = candidate
	}
}

// ErrNoContract: nothing names what this conversation or task must deliver.
var ErrNoContract = errors.New("no delivery contract")

// DeliveryOutcome is the outcome of e's conversation: its live Mission
// attempt, else the spec it bound, else the last Mission attempt it worked.
func (b *Bench) DeliveryOutcome(e *Execution) (delivery.Outcome, error) {
	if b.Delivery == nil {
		return delivery.Outcome{}, errors.New("delivery evidence is unavailable on this Runner")
	}
	conversation := conversationOf(e)
	if binding, ok := b.Delivery.Binding(conversation); ok {
		o := delivery.Project(binding.Contract, binding.Attempt, delivery.Subject{Conversation: conversation}, b.currentCandidate(e.CollectionID), "", b.Delivery.Observations())
		b.markOutputs(&o)
		return o, nil
	}
	return delivery.Outcome{}, fmt.Errorf("%w: bind a spec with `lazybox delivery bind <spec-id>@<version>`", ErrNoContract)
}

// markOutputs names each command run and says whether its full output is still kept.
func (b *Bench) markOutputs(o *delivery.Outcome) {
	for i := range o.Candidates {
		for j := range o.Candidates[i].Criteria {
			evidence := o.Candidates[i].Criteria[j].Evidence
			for k := range evidence {
				if evidence[k].Command != "" {
					evidence[k].Title, evidence[k].Output = b.runDetail(evidence[k].Command)
				}
			}
		}
	}
}

func (b *Bench) runDetail(command string) (title, output string) {
	if b.Commands == nil {
		return "", "unavailable"
	}
	c, err := b.Commands.Get(command)
	if err != nil {
		return "", "unavailable"
	}
	state := c.Status()
	if state.Report == nil || state.Report.OutputPath == "" {
		return state.Spec.Title, "unavailable"
	}
	if _, err := os.Stat(state.Report.OutputPath); err != nil {
		return state.Spec.Title, "unavailable"
	}
	return state.Spec.Title, "available"
}

// PublishDeliveryOutcome publishes o as an immutable verdict snapshot: a new
// artifact (kind report, schema delivery-outcome.v1) or the next version of
// artifactID. Earlier versions keep the verdict they were published with.
func (b *Bench) PublishDeliveryOutcome(o delivery.Outcome, workspace, artifactID string, author artifacts.Author, source artifacts.Source) (artifacts.Document, error) {
	if b.Artifacts == nil {
		return artifacts.Document{}, errors.New("artifacts are unavailable on this Runner")
	}
	content, err := json.MarshalIndent(o, "", "  ")
	if err != nil {
		return artifacts.Document{}, err
	}
	put := artifacts.Put{ID: artifactID, Content: string(content), Author: author, Source: source}
	if artifactID == "" {
		put.Title = "Delivery outcome · " + o.Contract.Name()
		put.Kind, put.Format = "report", "json"
	}
	return b.Artifacts.Put(workspace, put)
}

// DeliveryWorkspace is the workspace an outcome's work happens in: its
// conversation's, else the Mission attempt's.
func (b *Bench) DeliveryWorkspace(o delivery.Outcome) string {
	for _, e := range b.List() {
		if conversationOf(e) == o.Subject.Conversation {
			return e.CollectionID
		}
	}
	return ""
}
