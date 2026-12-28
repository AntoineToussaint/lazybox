package power

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/atomicfile"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/extensions/diskcleanup"
)

type StorageRequest struct {
	Action, Directory string
	Keys              []string
	ScannedAt         int64
	Threshold         uint32
}

type StorageSample struct {
	At, Free int64
	Sizes    map[string]int64
}

type StorageState struct {
	Report     diskcleanup.Result
	History    []StorageSample
	Threshold  uint32
	Keys       []string
	LastResult string
	Approval   int64
}

type StorageView struct {
	StorageState
	Supported   bool
	Free        int64
	Directories []diskCandidate
	Warning     string
}

type storageOps struct {
	measure func(context.Context) diskcleanup.Result
	clear   func(context.Context, []diskCandidate, uint32) (string, error)
}

func nativeStorage() storageOps { return storageOps{diskcleanup.Measure, diskcleanup.Clear} }

const storagePhaseLimit = 15 * time.Minute

type storageHost struct {
	cleaning chan struct{}
	revoked  bool
	cancel   context.CancelFunc
}

func (s ExtensionsSnapshot) storageAllowed() bool {
	x, ok := s.Find("disk-cleanup")
	return ok && x.Runs() && HasGrant(x.Manifest.Grants, GrantDiskScan) && HasGrant(x.ApprovedGrants, GrantDiskScan)
}
func (e *Extensions) storagePath() string {
	return filepath.Join(filepath.Dir(e.approvalsPath), "storage-history.json")
}

func (e *Extensions) revokeStorageLocked() {
	if e.storage.cancel != nil {
		e.storage.revoked = true
		e.storage.cancel()
	}
	// Approval never survives removal and reinstallation.
	if e.approvalsPath != "" {
		_ = os.Remove(e.storagePath())
	}
}

func (s *StorageState) record(r diskcleanup.Result) {
	s.Report = r
	point := StorageSample{At: r.At.UnixMilli(), Free: r.Scan.Disk.Free, Sizes: map[string]int64{}}
	for _, item := range r.Scan.Targets {
		if item.Bytes != nil {
			point.Sizes[item.Key] = *item.Bytes
		}
	}
	s.History = append(s.History, point)
	if len(s.History) > 30 {
		s.History = s.History[len(s.History)-30:]
	}
}

func (s StorageState) selection(keys []string, automatic bool) ([]diskCandidate, error) {
	var chosen []diskCandidate
	for _, item := range s.Report.Scan.Targets {
		if item.Key == "" || item.Revision == "" || !slices.Contains(keys, item.Key) {
			continue
		}
		if automatic && (item.Bytes == nil || *item.Bytes <= 0) {
			continue
		}
		chosen = append(chosen, item)
	}
	if !automatic && (len(chosen) == 0 || len(chosen) != len(keys)) {
		return nil, errors.New("Choose caches from the latest scan.")
	}
	return chosen, nil
}

func (e *Extensions) scheduledStorage(ctx context.Context) diskResult {
	if !e.Snapshot().storageAllowed() {
		return runDiskScan(ctx)
	}
	view, err := e.manageStorage(ctx, StorageRequest{Action: "scan"}, true, nativeStorage())
	if err != nil {
		return diskResult{Error: err.Error()}
	}
	return diskResult(view.Report)
}

// ManageStorage runs owner controls outside the sandbox. Only the scheduler
// can request automation. Changing the policy never initiates a deletion.
func (e *Extensions) ManageStorage(ctx context.Context, r StorageRequest) (StorageView, error) {
	return e.manageStorage(ctx, r, false, nativeStorage())
}

func (e *Extensions) manageStorage(parent context.Context, r StorageRequest, scheduled bool, ops storageOps) (StorageView, error) {
	var view StorageView
	e.mu.Lock()
	// A reopened panel must not offer the pre-clean inventory while files change.
	for r.Action == "status" && e.storage.cleaning != nil {
		done := e.storage.cleaning
		e.mu.Unlock()
		select {
		case <-parent.Done():
			return view, parent.Err()
		case <-done:
		}
		e.mu.Lock()
	}
	if !e.snap.storageAllowed() {
		e.mu.Unlock()
		return view, errors.New("Approve Disk Cleanup in Extensions first.")
	}
	// startDiskScan reserves the slot before its goroutine acquires mu.
	if r.Action != "status" && (e.storage.cancel != nil || (!scheduled && e.diskScan != nil)) {
		e.mu.Unlock()
		return view, errors.New("A storage task is already running.")
	}
	path := e.storagePath()
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &view.StorageState)
	}
	if err != nil && !os.IsNotExist(err) {
		e.mu.Unlock()
		return view, fmt.Errorf("read storage history: %w", err)
	}
	approval := e.approvals["disk-cleanup"].ApprovedAt
	if view.Approval != approval {
		view.StorageState = StorageState{Approval: approval}
	}
	view.Supported = true
	if r.Action == "status" {
		e.mu.Unlock()
		if n := availableHomeSpace(); n != nil {
			view.Free = *n
		}
		return view, nil
	}
	if err := parent.Err(); err != nil {
		e.mu.Unlock()
		return view, err
	}
	// A confirmed manual cleanup belongs to the Runner once accepted. Reads
	// still follow their requesting panel, and scheduled work follows shutdown.
	if r.Action == "clean" {
		parent = context.WithoutCancel(parent)
	}
	task, stop := context.WithCancel(parent)
	e.storage.cancel = stop
	e.mu.Unlock()
	defer func() {
		stop()
		e.mu.Lock()
		if e.storage.cleaning != nil {
			close(e.storage.cleaning)
		}
		e.storage = storageHost{}
		e.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(task, storagePhaseLimit)
	defer cancel()
	state := &view.StorageState
	switch r.Action {
	case "explore":
		home, err := os.UserHomeDir()
		if err != nil {
			return view, err
		}
		view.Directories, err = diskcleanup.Explore(ctx, home, r.Directory)
		if err != nil {
			if len(view.Directories) == 0 {
				return view, err
			}
			view.Warning = err.Error()
		}
	case "policy":
		if r.Threshold > 0 {
			if r.Threshold > 4096 {
				return view, errors.New("Enter a threshold between 1 and 4096 GiB.")
			}
			if _, err := state.selection(r.Keys, false); err != nil {
				return view, err
			}
			state.Keys = slices.Clone(r.Keys)
		} else {
			state.Keys = nil
		}
		state.Threshold = r.Threshold
	case "scan", "clean":
		if r.Action == "scan" {
			result := ops.measure(ctx)
			if result.Error != "" {
				return view, errors.New(result.Error)
			}
			state.record(result)
		} else if r.ScannedAt != state.Report.At.UnixMilli() || time.Since(state.Report.At) > 30*time.Minute {
			return view, errors.New("This review has expired. Scan again.")
		}
		threshold := uint32(0)
		if scheduled {
			threshold = state.Threshold
		}
		if r.Action == "clean" || threshold > 0 && state.Report.Scan.Disk.Free < int64(threshold)<<30 {
			keys := r.Keys
			if scheduled {
				keys = state.Keys
			}
			chosen, err := state.selection(keys, scheduled)
			if err != nil {
				return view, err
			}
			if len(chosen) > 0 {
				e.mu.Lock()
				if ctx.Err() != nil {
					e.mu.Unlock()
					return StorageView{}, ctx.Err()
				}
				e.storage.cleaning = make(chan struct{})
				e.mu.Unlock()
				cancel()
				state.clearAndRefresh(task, ops, chosen, threshold)
			}
		}
	default:
		return view, errors.New("Unknown storage action.")
	}
	if n := availableHomeSpace(); n != nil {
		view.Free = *n
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	// A deadline may interrupt deletion or refresh. Keep its outcome unless
	// the owner withdrew permission, even if they approved again meanwhile.
	if e.storage.revoked || (e.storage.cleaning == nil && ctx.Err() != nil) || !e.snap.storageAllowed() || approval != e.approvals["disk-cleanup"].ApprovedAt {
		return StorageView{}, errors.New("Storage task cancelled.")
	}
	if r.Action != "explore" {
		state.updatePressure()
		data, err = json.Marshal(state)
		if err != nil {
			return view, err
		}
		if err = atomicfile.WriteFile(path, data); err != nil {
			return view, err
		}
		e.diskReport = diskResult(state.Report)
	}
	return view, nil
}

func (s *StorageState) updatePressure() {
	scan := &s.Report.Scan
	if s.Report.Error != "" || scan.Disk.Total <= 0 {
		return
	}
	scan.Pressure = diskcleanup.Pressure(scan.Disk.Free, scan.Disk.Total)
	if scan.Pressure == "normal" && scan.Disk.Free < int64(s.Threshold)<<30 {
		scan.Pressure = "tight"
	}
}

func (s *StorageState) clearAndRefresh(task context.Context, ops storageOps, chosen []diskCandidate, threshold uint32) {
	clearCtx, endClear := context.WithTimeout(task, storagePhaseLimit)
	message, err := ops.clear(clearCtx, chosen, threshold)
	endClear()
	if err != nil {
		if message == "" {
			message = err.Error()
		}
		message = "Cleanup incomplete · " + message
	}
	s.LastResult = time.Now().UTC().Format("Jan 2 15:04 UTC") + " · " + message
	refreshCtx, endRefresh := context.WithTimeout(task, storagePhaseLimit)
	defer endRefresh()
	refreshed := ops.measure(refreshCtx)
	if refreshed.Error == "" && refreshCtx.Err() != nil {
		refreshed = diskcleanup.Result{Error: refreshCtx.Err().Error()}
	}
	if refreshed.Error != "" {
		// Never reuse selection keys from a scan taken before a partial removal.
		s.Report = diskcleanup.Result{Error: refreshed.Error}
		s.LastResult += " · Refresh failed · " + refreshed.Error + ". Scan again."
		return
	}
	s.record(refreshed)
}
