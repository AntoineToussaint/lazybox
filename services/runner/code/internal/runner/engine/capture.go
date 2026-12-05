package engine

import (
	"encoding/json"
)

// pendingSnapshot is a numbered copy of the state, with the recorder that
// saves it (read under e.mu, like the state).
type pendingSnapshot struct {
	version  uint64
	snapshot Snapshot
	settings json.RawMessage
	capture  func(Snapshot, json.RawMessage) error
}

// takeSnapshotLocked numbers and copies the state to save; e.mu is held.
func (e *Engine) takeSnapshotLocked() pendingSnapshot {
	e.snapshotVersion++
	return pendingSnapshot{e.snapshotVersion, e.snapshotLocked(), e.Settings(), e.capture}
}

// saveSnapshot writes a snapshot taken under e.mu, unless a newer one was
// written already. It may run under e.mu (Close, Detach, a retry) or outside
// it (the writer); captureMu never waits for e.mu, so either order is safe.
func (e *Engine) saveSnapshot(p pendingSnapshot) error {
	e.captureMu.Lock()
	defer e.captureMu.Unlock()
	if p.version <= e.savedVersion {
		return nil
	}
	if err := p.capture(p.snapshot, p.settings); err != nil {
		return err
	}
	e.savedVersion = p.version
	return nil
}

// captureSoonLocked marks the snapshot due and wakes the writer, started on
// first use; e.mu is held. Many events while a write is under way are one
// write of the latest state.
func (e *Engine) captureSoonLocked() {
	if e.captureWake == nil {
		e.captureWake = make(chan struct{}, 1)
		go e.captureWriter(e.captureWake)
	}
	select {
	case e.captureWake <- struct{}{}:
	default:
	}
}

// captureWriter saves the latest snapshot each time one is due, until the
// engine ends: Close and Detach then save the final one themselves.
func (e *Engine) captureWriter(wake <-chan struct{}) {
	for {
		select {
		case <-e.ctx.Done():
			return
		case <-wake:
		}
		e.mu.Lock()
		if e.detaching || e.state.Closed {
			e.mu.Unlock()
			return
		}
		pending := e.takeSnapshotLocked()
		e.mu.Unlock()
		err := e.saveSnapshot(pending)
		e.mu.Lock()
		if err != nil {
			e.storageFailedLocked(err, false)
			e.retryPersistLocked()
		} else {
			// Saved after the journal took the event that made it due.
			e.storageSavedLocked()
		}
		e.mu.Unlock()
	}
}

// flushCapture saves the latest snapshot now, if one is not saved already.
func (e *Engine) flushCapture() error {
	e.mu.Lock()
	if e.capture == nil {
		e.mu.Unlock()
		return nil
	}
	pending := e.takeSnapshotLocked()
	e.mu.Unlock()
	return e.saveSnapshot(pending)
}
