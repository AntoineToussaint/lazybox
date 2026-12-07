package missionv2

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/atomicfile"
)

type outcome struct {
	Sequence, Segment uint64
	Digest            string
}
type checkpoint struct {
	Version  int
	State    State
	Outcomes map[string]outcome
}
type segment struct {
	Base   State
	Events []Event
}

func (st *stream) segmentPath(last uint64) string {
	return filepath.Join(st.directory, fmt.Sprintf("%s.%020d.segment", st.id, last))
}
func (st *stream) checkpointPath() string { return filepath.Join(st.directory, st.id+".checkpoint") }
func (st *stream) restoreCheckpoint() error {
	raw, err := os.ReadFile(st.checkpointPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var c checkpoint
	if err = json.Unmarshal(raw, &c); err != nil {
		return err
	}
	if c.Version != 1 || c.State.ID != st.id || c.State.Generation == 0 || c.Outcomes == nil {
		return errors.New("invalid mission checkpoint")
	}
	if c.State.Decided == 0 {
		// A checkpoint from before Decided existed: treat every event as a decision.
		c.State.Decided = c.State.Generation
	}
	st.state = clone(c.State)
	st.base = c.State
	st.keys = c.Outcomes
	return nil
}
func (st *stream) compact() error {
	if len(st.history) == 0 {
		return nil
	}
	last := st.state.Generation
	raw, err := json.Marshal(segment{st.base, st.history})
	if err != nil {
		return err
	}
	if err = atomicfile.WriteFile(st.segmentPath(last), raw); err != nil {
		return err
	}
	outcomes := make(map[string]outcome, len(st.keys))
	for k, v := range st.keys {
		if v.Segment == 0 {
			v.Segment = last
		}
		outcomes[k] = v
	}
	raw, err = json.Marshal(checkpoint{1, st.state, outcomes})
	if err != nil {
		return err
	}
	if err = atomicfile.WriteFile(st.checkpointPath(), raw); err != nil {
		return err
	}
	// A crash before the rewrite leaves old complete records in the live log.
	// Opening skips those covered by the durable checkpoint.
	if err = st.log.Rewrite(nil); err != nil {
		return err
	}
	st.keys = outcomes
	st.base = clone(st.state)
	st.history = nil
	st.bytes = 0
	return nil
}
func (st *stream) original(o outcome) (State, error) {
	base, events := st.base, st.history
	if o.Segment != 0 {
		raw, err := os.ReadFile(st.segmentPath(o.Segment))
		if err != nil {
			return State{}, err
		}
		var seg segment
		if err = json.Unmarshal(raw, &seg); err != nil {
			return State{}, err
		}
		base, events = seg.Base, seg.Events
	}
	prior := clone(base)
	for _, e := range events {
		if e.Sequence != prior.Generation+1 {
			return State{}, errors.New("invalid mission history sequence")
		}
		fold(&prior, e)
		if e.Sequence == o.Sequence {
			return clone(prior), nil
		}
	}
	return State{}, errors.New("missing recorded operation outcome")
}
