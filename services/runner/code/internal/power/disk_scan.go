package power

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/extensions/diskcleanup"
	"html/template"
	"log"
	"os"
	"path/filepath"

	"time"

	"golang.org/x/sys/unix"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/atomicfile"
)

type diskCandidate = diskcleanup.Candidate
type diskScan = diskcleanup.Scan

func diskSize(bytes int64) string {
	if bytes < 1024 {
		return fmt.Sprintf("%d B", bytes)
	}
	value := float64(bytes)
	for _, unit := range []string{"KiB", "MiB", "GiB", "TiB", "PiB", "EiB"} {
		value /= 1024
		if value < 1024 {
			return fmt.Sprintf("%.1f %s", value, unit)
		}
	}
	return fmt.Sprintf("%d B", bytes)
}

//go:embed disk-report.html
var diskTemplate string

var diskPage = template.Must(template.New("disk").Funcs(template.FuncMap{"size": diskSize}).Parse(diskTemplate))

type diskResult struct {
	At    time.Time
	Scan  diskScan
	Error string
}

func runDiskScan(ctx context.Context) diskResult { return diskResult(diskcleanup.Measure(ctx)) }

// availableHomeSpace samples the same home volume used for cache measurements.
func availableHomeSpace() *int64 {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	var stat unix.Statfs_t
	if unix.Statfs(home, &stat) != nil {
		return nil
	}
	free := int64(stat.Bavail * uint64(stat.Bsize))
	return &free
}

func (r diskResult) page() string { return r.pageWithAvailable(nil) }

func (r diskResult) pageWithAvailable(available *int64) string {
	var change string
	if available != nil && !r.At.IsZero() && r.Error == "" && r.Scan.Disk.Total > 0 {
		switch difference := *available - r.Scan.Disk.Free; {
		case difference > 0:
			change = diskSize(difference) + " more free since the scan"
		case difference < 0:
			change = diskSize(-difference) + " less free since the scan"
		default:
			change = "Free space unchanged since the scan"
		}
	}
	message := r.Error
	if message == "" && r.At.IsZero() {
		message = "Waiting for the first scan."
	}
	var body bytes.Buffer
	if err := diskPage.Execute(&body, struct {
		Available *int64
		Change    string
		At        string
		Scanned   string
		Message   string
		Scan      diskScan
	}{available, change, r.At.Format(time.RFC3339), r.At.UTC().Format("Jan 2, 2006 at 15:04 UTC"), message, r.Scan}); err != nil {
		return "Could not display the disk report."
	}
	return body.String()
}

// WatchDiskScans runs daily while approved. Only a separate owner policy enables cleanup.
func (e *Extensions) WatchDiskScans(ctx context.Context) {
	e.watchDiskScans(ctx, time.Second, 24*time.Hour, 5*time.Minute, e.scheduledStorage)
}

func (e *Extensions) watchDiskScans(ctx context.Context, poll, interval, startupDelay time.Duration, scan func(context.Context) diskResult) {
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	path := filepath.Join(filepath.Dir(e.approvalsPath), "disk-scan.json")
	var state struct {
		Started time.Time
		Report  diskResult
	}
	if data, err := os.ReadFile(path); err == nil {
		if err = json.Unmarshal(data, &state); err != nil {
			log.Printf("read disk scan state: %v", err)
		}
	}
	save := func() {
		data, err := json.Marshal(state)
		if err == nil {
			err = atomicfile.WriteFile(path, data)
		}
		if err != nil {
			log.Printf("save disk scan state: %v", err)
		}
	}
	e.mu.Lock()
	e.diskReport = state.Report
	e.mu.Unlock()
	ready := time.Now().Round(0).Add(startupDelay)
	var cancel context.CancelFunc
	var done chan diskOutcome
	defer func() {
		if cancel != nil {
			cancel()
		}
		if done != nil {
			<-done
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case outcome := <-done:
			done = nil
			if outcome.revoked {
				// Turned off (or its grant taken away) while it ran: not a
				// result. It runs again as soon as it is allowed again.
				cancel = nil
				state.Started = time.Time{}
				save()
				continue
			}
			if cancel != nil {
				cancel()
				cancel = nil
				page := outcome.page
				e.mu.Lock()
				if page.Error != "" {
					page.Scan.Pressure = state.Report.Scan.Pressure
				}
				state.Report = page
				e.diskReport = page
				e.mu.Unlock()
				save()
			}
		case now := <-ticker.C:
			if !e.Snapshot().diskScanEnabled() {
				if cancel != nil {
					cancel()
					cancel = nil
				}
				if !state.Report.At.IsZero() || state.Report.Error != "" {
					state.Report = diskResult{}
					e.mu.Lock()
					e.diskReport = state.Report
					e.mu.Unlock()
					save()
				}
				continue
			}
			now = now.Round(0)
			if done != nil || now.Before(ready) || now.Before(state.Started.Add(interval)) {
				continue
			}
			run := e.startDiskScan(ctx, scan)
			if run == nil {
				continue
			}
			state.Started = now
			save()
			cancel, done = run.cancel, run.result
		}
	}
}

// diskScanRun is one scan under way.
type diskScanRun struct {
	cancel context.CancelFunc
	result chan diskOutcome
}

// diskOutcome is how a scan ended: its page, or revoked when reloadLocked
// cancelled it because its extension no longer allows scans.
type diskOutcome struct {
	page    diskResult
	revoked bool
}

// startDiskScan starts a scan if the snapshot still allows one, deciding and
// registering it under e.mu: a SetEnabled, Approve or Remove that takes the
// grant away (reloadLocked) cancels it before returning, and none starts after.
func (e *Extensions) startDiskScan(ctx context.Context, scan func(context.Context) diskResult) *diskScanRun {
	e.mu.Lock()
	defer e.mu.Unlock()
	// Defer to the next poll without advancing Started or losing the report.
	if !e.snap.diskScanEnabled() || e.storage.cancel != nil {
		return nil
	}
	scanCtx, cancel := context.WithTimeout(ctx, 3*storagePhaseLimit+time.Minute)
	run := &diskScanRun{cancel: cancel, result: make(chan diskOutcome, 1)}
	e.diskScan = run
	go func() {
		defer cancel()
		page := scan(scanCtx)
		e.mu.Lock()
		// reloadLocked clears e.diskScan when it cancels the run.
		revoked := e.diskScan != run
		if !revoked {
			e.diskScan = nil
		}
		e.mu.Unlock()
		run.result <- diskOutcome{page: page, revoked: revoked}
	}()
	return run
}

// DiskPressureNotice returns the workspace notice ID for the last measured warning while a scan grant is active.
func (e *Extensions) DiskPressureNotice() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.snap.diskScanEnabled() {
		switch e.diskReport.Scan.Pressure {
		case "tight":
			return "disk-pressure-tight"
		case "critical":
			return "disk-pressure-critical"
		}
	}
	return ""
}

func (s ExtensionsSnapshot) diskScanEnabled() bool {
	for _, x := range s.Extensions {
		if x.Runs() && HasGrant(x.Manifest.Grants, GrantDiskScan) && HasGrant(x.ApprovedGrants, GrantDiskScan) {
			return true
		}
	}
	return false
}
