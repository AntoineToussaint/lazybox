package runner

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/delivery"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/reviews"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/work"
)

// Rule reviews use the same read-only reviewer, loop and evidence store as an owner-started review.
func (b *Bench) startRuleReview(ctx context.Context, s *work.State, a work.Action, intent string) error {
	t := s.Task(a.Task)
	if t == nil || t.Current() == nil {
		return errors.New("review needs an assigned task")
	}
	at := t.Current()
	g := s.HeldBy(work.MissionHolder(s.ID))
	if g == nil {
		return ErrNoGrant
	}
	if err := b.checkBudget(ctx, s, g, 0, nil); err != nil {
		return err
	}
	source, err := b.Get(firstOf(at.Execution, at.Conversation))
	if err != nil {
		return err
	}
	role, ok := s.Process.Snapshot.Roles.Get(a.Do.Start)
	if !ok {
		return fmt.Errorf("unknown review role %s", a.Do.Start)
	}
	focus, err := b.ruleInstructions(s, role)
	if err != nil {
		return err
	}
	req := ReviewRequest{RequestKey: a.Key, Source: source.ID, Focus: focus, Model: role.Model, MissionIntent: intent, MissionID: s.ID, TaskID: t.ID, AttemptID: at.ID}
	for _, want := range role.Provider {
		if want == "other_than_worker" {
			want = otherProvider(source.Profile.Provider)
		}
		for _, p := range b.Profiles() {
			if p.Provider == want && slices.Contains(g.Ceiling.Profiles, p.ID) {
				req.Profile = p.ID
				break
			}
		}
		if req.Profile != "" {
			break
		}
	}
	if req.Profile == "" {
		return errors.New("no allowed subscription for the independent review role")
	}
	if req.Model == "default" {
		req.Model = ""
	}
	if a.Do.Start == "verifier" {
		req.TemplateID = reviews.VerificationTemplate
	}
	_, _, err = b.StartReview(ctx, req)
	return err
}

// recordDeliveryAssessment projects the current candidate. The journal owns all criterion details.
func (b *Bench) recordDeliveryAssessment(o delivery.Observation) error {
	if b.Work == nil || o.Subject.Mission == "" || o.Subject.Task == "" {
		return nil
	}
	unlock := b.orch().lock("assessment/" + o.Subject.Mission + "/" + o.Subject.Task)
	defer unlock()
	state, err := b.Work.Mission(o.Subject.Mission)
	if err != nil {
		return err
	}
	key := fmt.Sprintf("assessment/%x", sha256.Sum256([]byte(o.ID)))
	if _, ok := state.Event(key); ok {
		return nil
	}
	task := state.Task(o.Subject.Task)
	if state.Canceled || task == nil || task.Canceled || state.Done(task) || task.Current() == nil || task.Current().ID != o.Scope.Attempt {
		return nil
	}
	outcome, err := b.TaskDeliveryOutcome(state.ID, task.ID)
	if errors.Is(err, ErrNoContract) {
		return nil
	}
	if err != nil {
		return err
	}
	verdict := delivery.Unverified
	if c, ok := outcome.Headline(); ok && c.Current {
		switch c.Verdict {
		case delivery.Passed:
			verdict = "delivered"
		case delivery.Failed:
			verdict = "failing"
		default:
			verdict = c.Verdict
		}
	}
	return b.Work.Assess(state.ID, work.DeliveryAssessed, "", key, work.Assessment{Task: task.ID, Attempt: o.Scope.Attempt, Ref: o.Reference, Candidate: outcome.Current, Verdict: verdict})
}

// reviewFact links one transition to its authoritative review record and the worker attempt it judged.
func (b *Bench) reviewFact(run reviews.Run, kind, key string, p work.Assessment) error {
	if b.Work == nil || run.Mission == "" || run.ReviewAttempt == "" {
		return nil
	}
	s, err := b.Work.Mission(run.Mission)
	if err != nil {
		return err
	}
	t := s.Task(run.Task)
	if s.Canceled || t == nil || t.Canceled || s.Done(t) || t.Current() == nil || t.Current().ID != run.ReviewAttempt {
		return nil
	}
	p.Task, p.Attempt, p.Round = run.Task, run.ReviewAttempt, run.Round
	p.Role = "reviewer"
	if run.TemplateID == reviews.VerificationTemplate {
		p.Role = "verifier"
	}
	return b.Work.Assess(s.ID, kind, run.MissionIntent, key, p)
}
