package runner

import (
	"context"
	"errors"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/missionv2"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/engine"
)

func (b *Bench) tickPlanned(ctx context.Context, st missionv2.State) error {
	e, err := b.Get(st.Head)
	if err != nil {
		return err
	}
	live, ok := e.Engine.(*engine.Engine)
	if !ok || e.Archived {
		return nil
	}
	tick := st.Tick
	if tick == nil || tick.Outcome != "" {
		obs := live.WakeEligibility()
		if e.RecoveryRequired {
			obs.Eligible = false
			obs.Reason = "recovery-required"
		}
		now := time.Now().UTC()
		policy, err := st.ManifestPolicy()
		grace, _ := time.ParseDuration(policy.IdleGrace)
		if err == nil && obs.Eligible && now.Before(obs.QuiescentSince.Add(grace)) {
			obs.Eligible = false
		}
		next, act := st.DecideTick(now, obs.Sequence, obs.Eligible, obs.Reason)
		if !act {
			return nil
		}
		if !obs.QuiescentSince.IsZero() {
			next.IdleMillis = max(0, now.Sub(obs.QuiescentSince).Milliseconds())
		}
		var spent uint64
		if next.Action == "wake" {
			spent, err = b.plannedSpend(ctx, st)
			if err != nil {
				return err
			}
		}
		state, err := b.Planned.RecordTick(st.ID, next, spent)
		if err != nil {
			return err
		}
		tick = state.Tick
		if tick.Outcome != "" {
			b.SchedulePlanned(st.ID)
			return nil
		}
	}
	receipt, known, err := live.OperationReceipt(ctx, tick.Key)
	if err != nil {
		return err
	}
	outcome := "delivery-unknown"
	if !known {
		err = b.Planned.WithCurrent(st.ID, func(current missionv2.State) error {
			if current.Held || current.Generation != tick.Generation+1 || current.Head != tick.Execution {
				return missionv2.ErrConflict
			}
			_, reserved := current.Reservations[tick.Execution+"/"+tick.Key]
			if !reserved {
				return missionv2.ErrConflict
			}
			var err error
			receipt, err = live.ApplyWake(ctx, agent.Operation{Kind: agent.Message, ID: tick.Key, Text: tick.Text, Origin: &agent.Origin{Kind: "mission_wake", Summary: "Mission update", MissionID: st.ID}}, tick.Observation)
			return err
		})
		if errors.Is(err, missionv2.ErrConflict) || errors.Is(err, engine.ErrWakeChanged) {
			outcome = "refused"
		}
	}
	if err == nil {
		switch receipt.Delivery {
		case "accepted", "acknowledged", "queued":
			outcome = receipt.Delivery
		case "failed", "canceled_before_delivery":
			outcome = "refused"
		}
	}
	result := *tick
	result.Outcome = outcome
	result.ExistingReceipt = known
	_, err = b.Planned.Change(st.ID, "policy", "result/"+tick.Key, result, func(s missionv2.State) (missionv2.Event, error) {
		if s.Tick == nil || s.Tick.Key != tick.Key {
			return missionv2.Event{}, missionv2.ErrConflict
		}
		return missionv2.Event{Type: "tick.result", Tick: &result}, nil
	})
	return err
}
