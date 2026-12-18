package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/missionv2"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/engine"
)

// Messages for a replacement are part of its immutable brief. New messages use
// the same operation key on replay, including when the process lost its reply.
func (b *Bench) reconcilePlannedBoard(ctx context.Context, s missionv2.State) error {
	if s.Held || s.Status != "approved" {
		return nil
	}
	for _, a := range s.Attempts {
		if a.Status == "running" {
			for _, p := range s.Board {
				if p.Sequence > a.BoardThrough && p.Actor != a.Execution && p.ForWorker(a.Task, a.Plan) {
					if err := b.sendPlannedPost(ctx, s, p, a.Execution); err != nil {
						return err
					}
				}
			}
			if s.Supervised {
				if err := b.observePlannedWorker(s, a); err != nil {
					return err
				}
			}
		}
	}
	if !s.Supervised {
		for _, p := range s.Board {
			if p.Actor != s.Head && (p.Recipient == "coordinator" || p.Recipient == "all") {
				if err := b.sendPlannedPost(ctx, s, p, s.Head); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
func (b *Bench) sendPlannedPost(ctx context.Context, s missionv2.State, p missionv2.Post, exec string) error {
	prior := s.BoardDelivery(p.Sequence, exec)
	if prior != "" && prior != "queued" {
		return nil
	}
	e, err := b.Get(exec)
	if err != nil {
		return err
	}
	live, ok := e.Engine.(*engine.Engine)
	if !ok {
		return errors.New("missing durable board recipient")
	}
	op := fmt.Sprintf("board-%d-%s", p.Sequence, exec)
	receipt, found, err := live.OperationReceipt(ctx, op)
	if err != nil {
		return err
	}
	if !found {
		raw, _ := json.Marshal(p)
		text := "Quoted mission board message:\n" + string(raw)
		spent, err := b.plannedSpend(ctx, s)
		if err != nil {
			return err
		}
		if _, err = b.Planned.Reserve(s.ID, exec, op, text, spent); err != nil {
			return err
		}
		receipt, err = live.Apply(ctx, agent.Operation{ID: op, Kind: agent.Message, Text: text, Origin: &agent.Origin{Kind: "mission_board", Summary: "Mission board", MissionID: s.ID}})
		if err != nil {
			return err
		}
	}
	state := "unconfirmed"
	switch receipt.Delivery {
	case "queued":
		state = "queued"
	case "accepted", "acknowledged":
		state = "acknowledged"
	case "canceled_before_delivery", "failed":
		state = "failed"
	}
	if state == prior {
		return nil
	}
	r := missionv2.BoardReceipt{Sequence: p.Sequence, Execution: exec, State: state}
	_, err = b.Planned.Change(s.ID, "kernel", op+"/"+state, r, func(missionv2.State) (missionv2.Event, error) {
		return missionv2.Event{Type: "board.delivery", BoardReceipt: &r}, nil
	})
	return err
}
func (b *Bench) observePlannedWorker(s missionv2.State, a missionv2.Attempt) error {
	e, err := b.Get(a.Execution)
	if err != nil {
		return err
	}
	live, ok := e.Engine.(*engine.Engine)
	if !ok {
		return nil
	}
	obs := live.WakeEligibility()
	policy, err := s.ManifestPolicy()
	if err != nil {
		return err
	}
	if !policy.WatchdogEnabled() {
		return nil
	}
	grace, _ := time.ParseDuration(policy.IdleGrace)
	stall, _ := time.ParseDuration(policy.WorkerStall)
	var text, target, key string
	switch {
	case obs.Eligible && time.Since(obs.QuiescentSince) >= grace:
		key = "idle/" + a.ID
		target = a.Task
		text = fmt.Sprintf("Attempt %s ended its turn without a report. Commit the output and report any concerns.", a.ID)
		if s.Deliverable == "report" {
			text = fmt.Sprintf("Attempt %s ended its turn without a report. Submit the pinned report artifact and any concerns.", a.ID)
		}
		for _, p := range s.Board {
			if p.Actor == "policy" && p.Recipient == target && p.Text == text {
				if s.BoardDelivery(p.Sequence, a.Execution) != "acknowledged" {
					return nil
				}
				key = "idle-escalate/" + a.ID
				target = "coordinator"
				text = fmt.Sprintf("Task %s is still idle without a report after its reminder.", a.Task)
				break
			}
		}
	case obs.Reason == "active turn" && !obs.LastEvent.IsZero() && time.Since(obs.LastEvent) >= stall:
		key = fmt.Sprintf("silence/%s/%d", a.ID, obs.Sequence)
		target = "coordinator"
		text = fmt.Sprintf("Task %s has had no engine event for %s.", a.Task, stall)
	default:
		return nil
	}
	for _, p := range s.Board {
		if p.Actor == "policy" && p.Recipient == target && p.Text == text {
			return nil
		}
	}
	_, err = b.Planned.Change(s.ID, "policy", key, text, func(current missionv2.State) (missionv2.Event, error) {
		if current.Held || current.ActiveRole(a.Execution) != "worker" {
			return missionv2.Event{}, missionv2.ErrConflict
		}
		return missionv2.Event{Type: "board.posted", Post: &missionv2.Post{Sequence: current.Generation + 1, Actor: "policy", Recipient: target, Text: text}}, nil
	})
	if err == nil {
		b.SchedulePlanned(s.ID)
	}
	return err
}
