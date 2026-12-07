package work

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/process"
)

// Policy is what a mission's pinned process decides about the moves this
// slice makes. It comes from internal/process (slice 0): the built-in preset
// resolved and validated there, of which a mission pins the digest and the
// gates it uses (ProcessPayload), so an old mission keeps the process it
// started with whatever later releases do to the presets.
type Policy interface {
	// Preset names the process, as the mission pinned it.
	Preset() string
	// Digest identifies the exact process a mission pinned.
	Digest() string
	// Autonomy is the level of the retired legacy missions design (MISSIONS.md) dial (3 reviewed, 4 gated, 5 dark).
	Autonomy() int
	// ReportGate is the human gate a task.reported requests (a rule of the
	// process, appended by the Runner), or "" when a report needs none.
	ReportGate() string
	// DoneGate is the gate whose pass makes a task done.
	DoneGate() string
}

// DefaultPreset is what a new mission pins. the retired legacy missions design (MISSIONS.md)
// (reviewed team once a mission has more than one task) needs the
// coordinator of slice 2; until then every mission is a solo pair.
const DefaultPreset = process.SoloPair

// pinned is a policy as a mission pinned it.
type pinned struct{ p ProcessPayload }

func (x pinned) Preset() string     { return x.p.Preset }
func (x pinned) Digest() string     { return x.p.Digest }
func (x pinned) Autonomy() int      { return x.p.Autonomy }
func (x pinned) ReportGate() string { return x.p.ReportGate }
func (x pinned) DoneGate() string   { return x.p.DoneGate }

// PolicyFor resolves a built-in preset through internal/process and reads
// what slice 1 runs from it: the unconditional request_gate of its
// task.reported rule, which must be a human gate; passing it makes a task
// done. A preset whose reports need more (a verifier, a reviewer started by a
// rule) is refused until the slice that runs it.
func PolicyFor(preset string) (Policy, error) {
	if preset == "" {
		preset = DefaultPreset
	}
	e := process.Resolve(nil, nil, process.Options{Preset: preset, Runnable: true})
	pin, err := PinProcess(e, "")
	if err != nil {
		return nil, err
	}
	return pinned{pin}, nil
}

// PinProcess captures the complete resolved document and the user's ceiling.
func PinProcess(e *process.Effective, repository string) (ProcessPayload, error) {
	if !e.Valid() {
		return ProcessPayload{}, fmt.Errorf("%w: %v", ErrRefused, e.Issues.Err())
	}
	gate := ""
	for _, r := range e.Process.Rules {
		for _, on := range r.On {
			if on == TaskReported && r.If == "" && r.Do.RequestGate != "" && gate == "" {
				gate = r.Do.RequestGate
			}
		}
	}
	done := "accepted"
	if gate != "" {
		done = gate
	}
	return ProcessPayload{Preset: e.Preset, Digest: e.Digest, Autonomy: e.Process.Autonomy, ReportGate: gate, DoneGate: done, Snapshot: e.Process, Layers: e.Layers, Ceiling: &e.Ceiling, Repository: repository}, nil
}

// SoloPair is the default preset's policy.
func SoloPair() Policy {
	p, err := PolicyFor(process.SoloPair)
	if err != nil {
		panic("the built-in solo-pair preset must resolve: " + err.Error()) // a build defect; tests catch it
	}
	return p
}

// policyOf is the policy a pinned payload names: the gates it pinned, or, for
// a log from before gates were pinned, its preset as resolved now.
func policyOf(p ProcessPayload) (Policy, error) {
	if p.Snapshot != nil {
		raw, err := json.Marshal(p.Snapshot)
		if err != nil || p.Digest != fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) {
			return nil, refuse("pinned process digest mismatch")
		}
		return pinned{p}, nil
	}
	if p.ReportGate != "" && p.DoneGate != "" {
		return pinned{p}, nil
	}
	return PolicyFor(p.Preset)
}

// RepositoryLayer identifies the file whose content the owner approves.
func (p ProcessPayload) RepositoryLayer() process.LayerInfo {
	for _, l := range p.Layers {
		if l.Kind == process.LayerRepository {
			return l
		}
	}
	return process.LayerInfo{}
}
