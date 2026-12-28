package runner

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInvalidLinearConnectionDoesNotBlockStartup(t *testing.T) {
	state := t.TempDir()
	dir := filepath.Join(state, "connections")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "linear.json"), []byte(`{"Token":"sensitive","Workspace":"acme","Organization":"org",`), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := New(Config{State: state, OutputFallbackRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if b.Linear.Workspace() != "" || b.GitHub == nil || b.Linear.Status().Problem == "" {
		t.Fatal("expected disconnected Linear and available GitHub")
	}
}
