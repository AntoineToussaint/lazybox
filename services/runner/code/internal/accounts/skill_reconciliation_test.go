package accounts

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSkillWithdrawalRetriesAfterIOError(t *testing.T) {
	root := t.TempDir()
	store := SharedStore(root)
	chosen := Skills{Owner: root, Sources: []SkillSource{{Path: source(t, root), Skills: []string{"cr"}}}}
	p := profile(root, "claude-a", "claude")
	if _, err := ShareWith(store, p, Personal{}, chosen); err != nil {
		t.Fatal(err)
	}
	// Make the parent inaccessible even to root, then restore it.
	dir := filepath.Join(store, "skills")
	if err := os.Rename(dir, dir+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := ShareWith(store, p, Personal{}, chosen); err == nil {
		t.Fatal("expected inaccessible store")
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir+".saved", dir); err != nil {
		t.Fatal(err)
	}
	if _, err := ShareWith(store, p, Personal{}, Skills{Owner: root}); err != nil {
		t.Fatal(err)
	}
	absent(t, filepath.Join(dir, "cr"))
	absent(t, filepath.Join(p.Home, "skills", "cr"))
}
