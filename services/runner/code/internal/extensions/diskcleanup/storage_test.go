package diskcleanup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestExploreStaysWithinHome(t *testing.T) {
	home := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(home, "escape")); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"..", "/", "escape", "sub/../other"} {
		if _, err := Explore(context.Background(), home, bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	if err := os.MkdirAll(filepath.Join(home, "dev", "repo"), 0700); err != nil {
		t.Fatal(err)
	}
	rows, err := Explore(context.Background(), home, "dev")
	if err != nil || len(rows) != 1 || rows[0].Path != "dev/repo" || rows[0].Key != "" {
		t.Fatalf("%+v %v", rows, err)
	}
	if _, err := Clear(context.Background(), rows, 0); err == nil {
		t.Fatal("accepted directory as cache")
	}
}
