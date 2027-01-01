package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReplaceEvidencePreservesAuthoredMarkdown(t *testing.T) {
	block := "<!-- lazybox-evidence:start -->\nnew\n<!-- lazybox-evidence:end -->"
	old := "<!-- lazybox-evidence:start -->old<!-- lazybox-evidence:end -->"
	for _, tc := range []struct {
		in, want string
		ok       bool
	}{
		{"", block, true}, {"before", "before\n\n" + block, true}, {"before\n" + old + "\nafter", "before\n" + block + "\nafter", true}, {old + old, "", false}, {"<!-- lazybox-evidence:end -->", "", false},
	} {
		got, err := replaceEvidence(tc.in, block)
		if (err == nil) != tc.ok || got != tc.want {
			t.Errorf("replace: %q, %v", got, err)
		}
	}
}

func TestPREvidenceCLIUpdatesExistingBody(t *testing.T) {
	// The fixture must not prompt for a developer's signing key.
	config := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(config, []byte("[commit]\n gpgSign = true\n[gpg]\n program = missing-fixture-signer\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	r := newTestRunner(t)
	session, _ := r.open("Private conversation title")
	record := r.cli(r.owner(), "", "pr-evidence", "--session", session.Id, "--json")
	if record.code != 0 || !json.Valid([]byte(record.stdout)) || !strings.Contains(record.stdout, "lazybox.work-record.v1") {
		t.Fatal(record)
	}
	body := "Author summary\n\n<!-- lazybox-evidence:start -->old<!-- lazybox-evidence:end -->\nHuman follow-up"
	out := r.cli(r.owner(), body, "pr-evidence", "--session", session.Id, "--update-body")
	if out.code != 0 || !strings.HasPrefix(out.stdout, "Author summary\n\n<!-- lazybox-evidence:start -->") || !strings.HasSuffix(out.stdout, "\nHuman follow-up") || !strings.Contains(out.stdout, "| Author | claude |") || strings.Contains(out.stdout, "Private conversation title") {
		t.Fatalf("%+v", out)
	}
}
