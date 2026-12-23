package power

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/extensions/diskcleanup"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/extensiontest"
)

func TestDiskStorageConsentAndSchedule(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", home+":"+os.Getenv("PATH"))
	script := `#!/bin/sh
if [ "$1" = "--clear-reviewed" ]; then
 echo "$@" > "$HOME/flags"
 cat > "$HOME/approved"
 echo '{"result":{"cleaned":1,"free_change_bytes":1024}}'
else
 echo '{"dry_run":true,"disk":{"free_bytes":4096,"total_bytes":10000000000},"targets":[{"key":"go-build","label":"Go","revision":"one","frees":"disk","bytes":42},{"key":"other","revision":"two","frees":"disk","bytes":21}]}'
fi
`
	if err := os.WriteFile(filepath.Join(home, "dev-cleaner-ts"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	e := NewExtensions(t.TempDir(), filepath.Join(home, "approvals.json"))
	scan := StorageRequest{Action: "scan"}
	if _, err := e.ManageStorage(ctx, scan); err == nil {
		t.Fatal("access without approval")
	}
	extensiontest.Install(t, e.Dir(), "disk-cleanup")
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
	policy := StorageRequest{Action: "policy", Keys: []string{"go-build"}, Threshold: 50}
	if _, err = e.ManageStorage(ctx, policy); err != nil {
		t.Fatal(err)
	}
	if _, err = e.ManageStorage(ctx, scan); err != nil {
		t.Fatal(err)
	}
	approved := filepath.Join(home, "approved")
	if _, err = os.Stat(approved); !os.IsNotExist(err) {
		t.Fatal("manual scan deleted files")
	}
	if out := e.scheduledStorage(ctx); out.Error != "" {
		t.Fatal(out.Error)
	}
	data, err := os.ReadFile(approved)
	if err != nil || string(data) != `[{"key":"go-build","revision":"one"}]` {
		t.Fatalf("selection %q %v", data, err)
	}
	flags, _ := os.ReadFile(filepath.Join(home, "flags"))
	if string(flags) != "--clear-reviewed --yes --json --below-free-gib 50\n" {
		t.Fatalf("flags %s", flags)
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
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", home)
	e := NewExtensions(t.TempDir(), filepath.Join(home, "approvals.json"))
	extensiontest.Install(t, e.Dir(), "disk-cleanup")
	e.Reload()
	if _, err := e.Approve("disk-cleanup", []string{GrantDiskScan}, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		free      int64
		threshold uint32
		want      string
	}{
		{12, 10, "critical"}, {100, 10, "tight"}, {200, 250, "tight"}, {200, 100, "normal"},
	} {
		script := fmt.Sprintf(`#!/bin/sh
echo '{"dry_run":true,"disk":{"free_bytes":%d,"total_bytes":%d},"disk_pressure":"%s","targets":[{"key":"go-build","revision":"one","frees":"disk","bytes":42}]}'
`, tc.free<<30, 1000<<30, pressure(tc.free, 1000))
		if err := os.WriteFile(filepath.Join(home, "dev-cleaner-ts"), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		for _, req := range []StorageRequest{{Action: "scan"}, {Action: "policy", Keys: []string{"go-build"}, Threshold: tc.threshold}, {Action: "scan"}} {
			view, err := e.ManageStorage(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			if view.Threshold == tc.threshold && view.Report.Scan.Pressure != tc.want {
				t.Errorf("%s: %d GiB free, threshold %d: got %s, want %s", req.Action, tc.free, tc.threshold, view.Report.Scan.Pressure, tc.want)
			}
		}
	}
}
