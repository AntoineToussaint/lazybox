package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestRecoverCheckout(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	git("init", source)
	git("-C", source, "-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "--allow-empty", "-m", "original")
	git("-C", source, "checkout", "--detach", "HEAD")
	if err := os.WriteFile(filepath.Join(source, "local"), []byte("unsaved"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(source, 0755); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "saved")
	if err := recoverCheckout(context.Background(), source, dest); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dest)
	if err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("destination must be private: %v %v", info, err)
	}
	if err := os.Rename(source, source+"-away"); err != nil {
		t.Fatal(err)
	}
	git("-C", dest, "fsck", "--full")
	data, err := os.ReadFile(filepath.Join(dest, "local"))
	if err != nil || string(data) != "unsaved" {
		t.Fatal(string(data), err)
	}
	if err := recoverCheckout(context.Background(), dest, source+"-away"); err == nil {
		t.Fatal("overwrote an existing directory")
	}
	if err := recoverCheckout(context.Background(), dest, filepath.Join(dest, "recursive")); err == nil {
		t.Fatal("recursive destination accepted")
	}
}
