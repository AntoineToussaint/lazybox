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

func TestDiskNativeWithoutPrograms(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", "")
	t.Setenv("XDG_CACHE_HOME", "")
	for _, dir := range []string{".npm/_cacache/data", ".cache/uv", "Library/Caches/Yarn/v6", "Library/Caches/Mozilla.sccache"} {
		p := filepath.Join(home, dir)
		if err := os.MkdirAll(p, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "keep"), make([]byte, 8192), 0600); err != nil {
			t.Fatal(err)
		}
	}
	npm := filepath.Join(home, ".npm/_cacache")
	uv := filepath.Join(home, ".cache/uv")
	if err := os.Symlink(uv, filepath.Join(npm, "link")); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	scan := Measure(ctx)
	if scan.Error != "" || len(scan.Scan.Targets) < 2 {
		t.Fatalf("%+v", scan)
	}
	var chosen Candidate
	for _, c := range scan.Scan.Targets {
		if c.Key == "npm" {
			chosen = c
		}
	}
	if chosen.Bytes == nil || chosen.Revision == "" {
		t.Fatal(chosen)
	}
	if err := os.Rename(npm, npm+"-old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(uv, npm); err != nil {
		t.Fatal(err)
	}
	if _, err := Clear(ctx, []Candidate{chosen}, 0); err == nil {
		t.Fatal("accepted a replaced cache")
	}
	if err := os.Remove(npm); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(npm+"-old", npm); err != nil {
		t.Fatal(err)
	}
	for _, c := range Measure(ctx).Scan.Targets {
		if c.Key == "npm" {
			chosen = c
		}
	}
	if _, err := Clear(ctx, []Candidate{chosen}, 0); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(npm); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	if _, err := os.Stat(filepath.Join(uv, "keep")); err != nil {
		t.Fatal(err)
	}
	if rows, err := Explore(ctx, home, ".cache"); err != nil || len(rows) != 1 || rows[0].Key != "" {
		t.Fatal(rows, err)
	}
}

func TestDiskInventoryLayouts(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"XDG_CACHE_HOME", "GOCACHE", "SCCACHE_DIR"} {
		t.Setenv(key, "")
	}
	for _, tc := range []struct {
		platform, yarn, compiler string
		count                    int
	}{
		{"darwin", "Library/Caches/Yarn/v6", "Library/Caches/Mozilla.sccache", 19},
		{"linux", ".cache/yarn/v6", ".cache/sccache", 18},
	} {
		paths := map[string]string{}
		for _, item := range inventory(home, tc.platform) {
			paths[item.Key] = item.Path
		}
		if len(paths) != tc.count || paths["yarn/v6"] != filepath.Join(home, tc.yarn) || paths["sccache"] != filepath.Join(home, tc.compiler) {
			t.Fatal(paths)
		}
	}
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "alternate"))
	t.Setenv("GOCACHE", filepath.Join(home, "Documents"))
	t.Setenv("SCCACHE_DIR", filepath.Join(home, "alternate", "build", "sccache"))
	paths := map[string]string{}
	for _, item := range inventory(home, "linux") {
		paths[item.Key] = item.Path
	}
	if paths["go-build"] != "" || paths["sccache"] != os.Getenv("SCCACHE_DIR") || paths["uv"] != filepath.Join(home, "alternate", "uv") {
		t.Fatal(paths)
	}
}

func TestDiskRejectsChangedAndCancelledSelections(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", "")
	dir := filepath.Join(home, ".npm", "_cacache")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	before := Measure(ctx)
	if len(before.Scan.Targets) != 1 {
		t.Fatal(before)
	}
	if err := os.Rename(dir, dir+".previous"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "new")
	if err := os.WriteFile(file, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Clear(ctx, before.Scan.Targets, 0); err == nil {
		t.Fatal("accepted stale identity")
	}
	current := Measure(ctx)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := Clear(cancelled, current.Scan.Targets, 0); err == nil {
		t.Fatal("ignored cancellation")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
}
