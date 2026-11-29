package integration

import (
	"os"
	"os/exec"
	"testing"
)

// requireCodex skips a test that drives the installed Codex CLI against a
// local fixture when the CLI is missing, and fails it instead where
// LAZYBOX_V2_REQUIRE_CODEX=1 says the CLI was installed for these tests (CI's
// macOS job): a skip there would be coverage lost without anyone noticing.
func requireCodex(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("codex"); err == nil {
		return
	}
	if os.Getenv("LAZYBOX_V2_REQUIRE_CODEX") == "1" {
		t.Fatal("LAZYBOX_V2_REQUIRE_CODEX=1 but codex is not on PATH")
	}
	t.Skip("the Codex CLI is not installed")
}
