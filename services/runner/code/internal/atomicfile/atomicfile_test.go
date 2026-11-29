package atomicfile

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFileReplacesPrivatelyAndLeavesNoTemporaries(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "new" {
		t.Fatalf("content = %q, %v", data, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, %v", info.Mode(), err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("directory holds %v, %v", entries, err)
	}
}

// A reader that opened the file before the write keeps reading the old
// content: the new content arrives under a new inode, by rename, never by
// truncating and rewriting the file in place.
func TestWriteFileReplacesByRenameNeverInPlace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := os.WriteFile(path, []byte("old content"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if err = WriteFile(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	held, err := io.ReadAll(reader)
	if err != nil || string(held) != "old content" {
		t.Fatalf("an open reader saw %q, %v: the file was rewritten in place", held, err)
	}
	after, err := os.Stat(path)
	if err != nil || os.SameFile(before, after) {
		t.Fatalf("the file kept its inode (%v): it was not replaced by rename", err)
	}
}

func TestWriteFileFailureKeepsTheOldFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A directory in the way makes the rename fail after the data is written.
	target := filepath.Join(dir, "taken")
	if err := os.MkdirAll(filepath.Join(target, "child"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(target, []byte("new")); err == nil {
		t.Fatal("rename over a non-empty directory succeeded")
	}
	if data, _ := os.ReadFile(path); string(data) != "old" {
		t.Fatalf("unrelated file changed: %q", data)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 2 {
		t.Fatalf("temporary left behind: %v, %v", entries, err)
	}
	// The file being replaced itself: its directory refuses the temporary
	// file, so the write fails before anything could touch the old content.
	if os.Getuid() == 0 {
		t.Log("running as root: a read-only directory refuses nothing, so the replaced-file check is skipped")
	} else {
		locked := filepath.Join(dir, "locked")
		kept := filepath.Join(locked, "state.json")
		if err := os.Mkdir(locked, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(kept, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(locked, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
		if err := WriteFile(kept, []byte("new")); err == nil {
			t.Fatal("wrote without being able to create the temporary file")
		}
		if data, _ := os.ReadFile(kept); string(data) != "old" {
			t.Fatalf("a failed write changed the file it replaces: %q", data)
		}
	}
	if err := WriteFile(filepath.Join(dir, "missing", "state.json"), nil); err == nil {
		t.Fatal("wrote into a missing directory")
	}
}
