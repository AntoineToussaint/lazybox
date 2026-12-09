package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/missionv2"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/engine"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/sessionstore"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/statecompat"
)

type MissionMaintenance struct {
	ActivePlanned, UnreadablePlanned uint32
	LegacyRetired, Quiesced          bool
}

// legacyRetired reports the marker an owner left by retiring legacy missions
// (<State>/work/legacy-retired) on a Runner that still had them. Nothing
// reads legacy missions any more, but that decision stands: a downgrade to a
// Runner that would drive them again stays closed.
func (b *Bench) legacyRetired() (bool, error) {
	_, err := os.Stat(filepath.Join(b.Config.State, "work", "legacy-retired"))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (b *Bench) LockPlannedAction() func() { b.plannedGate.RLock(); return b.plannedGate.RUnlock }
func (b *Bench) RaiseMissionFence() error  { return statecompat.RequireCurrent(b.Config.State) }

func (b *Bench) MaintainMissions(ctx context.Context, action string) (MissionMaintenance, error) {
	var status MissionMaintenance
	b.plannedGate.Lock()
	defer b.plannedGate.Unlock()
	retired, err := b.legacyRetired()
	if err != nil {
		return status, err
	}
	switch action {
	case "preflight":
	case "quiesce":
		if retired {
			return status, errors.New("legacy history has been retired; downgrade to a legacy writer is closed")
		}
		for _, st := range b.Planned.List() {
			if !st.Quiesced {
				var err error
				st, err = b.Planned.Change(st.ID, "owner", fmt.Sprintf("quiesce/%d", st.Generation), action, func(missionv2.State) (missionv2.Event, error) { return missionv2.Event{Type: "mission.quiesced"}, nil })
				if err != nil {
					return status, err
				}
			}
			actors := append(slices.Clone(st.PreviousHeads), st.Head)
			for _, r := range st.Rounds {
				actors = append(actors, r.Execution)
			}
			for _, a := range st.Attempts {
				actors = append(actors, a.Execution)
			}
			for _, id := range actors {
				if err := b.quiescePlannedActor(ctx, id); err != nil {
					return status, err
				}
			}
			if err := b.stopPlannedChecks(ctx, st); err != nil {
				return status, err
			}
			for _, r := range st.Reservations {
				// A turn that never ran is released; one that ran without a
				// measured price consumes its reservation.
				var err error
				if b.neverRan(ctx, st, r) {
					err = b.Planned.Release(st.ID, r.Execution, r.Operation)
				} else {
					err = b.Planned.SettleMeasured(st.ID, r.Execution, r.Operation, st.Measured[r.Execution], false)
				}
				if err != nil {
					return status, err
				}
			}
		}
		// A log set aside at startup is not driven, but its hosts may still run.
		for _, u := range b.Planned.Unreadable() {
			for _, id := range u.Actors {
				if err := b.quiescePlannedActor(ctx, id); err != nil {
					return status, err
				}
			}
		}
		if err := statecompat.Quiesced(b.Config.State); err != nil {
			return status, err
		}
		status.Quiesced = true
	default:
		return status, fmt.Errorf("unknown maintenance operation %q", action)
	}
	status.UnreadablePlanned = uint32(len(b.Planned.Unreadable()))
	for _, m := range b.Planned.List() {
		if !m.Quiesced && m.Status != "accepted" && m.Status != "cancelled" {
			status.ActivePlanned++
		}
	}
	if action == "preflight" && !retired {
		all := b.Planned.List()
		status.Quiesced = len(all) > 0
		for _, m := range all {
			if !m.Quiesced {
				status.Quiesced = false
				break
			}
		}
		if status.Quiesced {
			lowered, err := statecompat.AtGeneration(b.Config.State, 0)
			if err != nil {
				return status, err
			}
			status.Quiesced = lowered
		}
	}
	status.LegacyRetired = retired
	return status, nil
}
func (b *Bench) quiescePlannedActor(ctx context.Context, id string) error {
	r, err := b.History.Get(ctx, id)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if e, err := b.Get(id); err == nil {
		if e.RecoveryRequired {
			return errors.New("mission execution ownership unconfirmed")
		}
		if live, ok := e.Engine.(*engine.Engine); ok {
			for _, q := range live.Snapshot().QueuedMessages {
				_, err = live.DeliverQueued(ctx, q.OperationID, engine.DeleteQueued)
				if err != nil && !errors.Is(err, engine.ErrNotQueued) {
					return err
				}
			}
		}
		if err = b.StopExecution(ctx, id); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) || !r.Snapshot.Closed {
		return fmt.Errorf("cannot confirm termination of mission execution %s", id)
	}
	return b.History.Amend(ctx, id, func(r *sessionstore.Record) {
		r.ResumeBlocked = "This mission execution was quiesced. Resume the mission on a compatible Runner."
		r.Snapshot.Closed = true
		r.Snapshot.Status = agent.Stopped
	})
}

func (b *Bench) stopPlannedChecks(ctx context.Context, st missionv2.State) error {
	for _, check := range st.Checks {
		cmd, err := b.Commands.Get(check.ID)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !cmd.Status().Done {
			if err = cmd.Cancel(); err != nil {
				return err
			}
		}
		done, err := cmd.Wait(ctx)
		if err != nil {
			return err
		}
		if done.CleanupUnconfirmed() {
			return errors.New("mission check ownership unresolved")
		}
	}
	return nil
}
