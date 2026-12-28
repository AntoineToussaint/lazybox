package power

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/extensions/diskcleanup"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/extensiontest"
)

func TestDiskStorageConsentAndSchedule(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", "")
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("GOCACHE", "")
	base := ".cache"
	if runtime.GOOS == "darwin" {
		base = "Library/Caches"
	}
	approved := filepath.Join(home, base, "go-build", "cache")
	other := filepath.Join(home, ".npm", "_cacache", "cache")
	for _, path := range []string{approved, other} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, make([]byte, 8192), 0600); err != nil {
			t.Fatal(err)
		}
	}
	e := NewExtensions(t.TempDir(), filepath.Join(home, "approvals.json"))
	scan := StorageRequest{Action: "scan"}
	if _, err := e.ManageStorage(ctx, scan); err == nil {
		t.Fatal("access without approval")
	}
	if _, err := e.InstallExample("disk-cleanup"); err != nil {
		t.Fatal(err)
	}
	e.Reload()
	if _, err := e.Approve("disk-cleanup", []string{GrantDiskScan}, nil); err != nil {
		t.Fatal(err)
	}
	first, err := e.ManageStorage(ctx, scan)
	if err != nil || !first.Supported || len(first.History) != 1 {
		t.Fatalf("first scan %+v %v", first, err)
	}
	bad := StorageRequest{Action: "clean", Keys: []string{"go-build"}}
	if _, err = e.ManageStorage(ctx, bad); err == nil {
		t.Fatal("accepted stale selection")
	}
	bad.ScannedAt = first.Report.At.UnixMilli()
	bad.Keys = []string{"../../private"}
	if _, err = e.ManageStorage(ctx, bad); err == nil {
		t.Fatal("accepted path")
	}
	policy := StorageRequest{Action: "policy", Keys: []string{"go-build"}, Threshold: 4096}
	if _, err = e.ManageStorage(ctx, policy); err != nil {
		t.Fatal(err)
	}
	if _, err = e.ManageStorage(ctx, scan); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(approved); err != nil {
		t.Fatal("manual scan deleted files")
	}
	if out := e.scheduledStorage(ctx); out.Error != "" {
		t.Fatal(out.Error)
	}
	if first.Report.Scan.Disk.Free < 4096<<30 {
		if _, err := os.Stat(approved); !os.IsNotExist(err) {
			t.Fatal("scheduled cleanup skipped approved cache")
		}
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("unapproved cache removed")
	}
	if _, err = e.SetEnabled("disk-cleanup", false); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(e.storagePath()); !os.IsNotExist(err) {
		t.Fatal("policy survived revocation")
	}
	if _, err = e.ManageStorage(ctx, scan); err == nil {
		t.Fatal("scan after revocation")
	}
}

func TestDiskHistoryBounded(t *testing.T) {
	var s StorageState
	for i := 0; i < 35; i++ {
		s.record(diskcleanup.Result{At: time.Unix(int64(i), 0)})
	}
	if len(s.History) != 30 || s.History[0].At != 5000 {
		t.Fatal("incorrect history window")
	}
}

// A missed poll must not consume the next daily run or publish a busy error.
func TestDiskScheduleDefersWhileManualStorageIsBusy(t *testing.T) {
	e := NewExtensions(t.TempDir(), filepath.Join(t.TempDir(), "approvals.json"))
	extensiontest.Install(t, e.Dir(), "disk-cleanup")
	e.Reload()
	if _, err := e.Approve("disk-cleanup", []string{GrantDiskScan}, nil); err != nil {
		t.Fatal(err)
	}
	e.storage.cancel = func() {}
	e.diskReport.Scan.Pressure = "critical"
	scan := func(context.Context) diskResult { return diskResult{At: time.Now()} }
	if run := e.startDiskScan(context.Background(), scan); run != nil {
		run.cancel()
		<-run.result
		t.Fatal("scheduled scan started during a manual task")
	}
	if e.DiskPressureNotice() != "disk-pressure-critical" {
		t.Fatal("lost the previous pressure warning")
	}
	e.storage.cancel = nil
	run := e.startDiskScan(context.Background(), scan)
	if run == nil {
		t.Fatal("next poll failed to start the scan")
	}
	if out := <-run.result; out.revoked || out.page.At.IsZero() {
		t.Fatal("scheduled scan did not finish")
	}
}

func TestDiskAutopilotNeverLowersPressure(t *testing.T) {
	for _, tc := range []struct {
		free      int64
		threshold uint32
		want      string
	}{
		{12, 10, "critical"}, {100, 10, "tight"}, {200, 250, "tight"}, {200, 100, "normal"},
	} {
		var s StorageState
		s.Threshold = tc.threshold
		s.Report.Scan.Disk.Total = 1000 << 30
		s.Report.Scan.Disk.Free = tc.free << 30
		s.updatePressure()
		if s.Report.Scan.Pressure != tc.want {
			t.Errorf("got %s, want %s", s.Report.Scan.Pressure, tc.want)
		}
	}
}
