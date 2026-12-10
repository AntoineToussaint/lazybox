package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/installation"
)

// --workspaces acts on the installed release, and on nothing else: it takes
// no --from or --to, and a lazybox that is not part of a release says so.
func TestRelocateWorkspacesActsOnTheInstalledRelease(t *testing.T) {
	asked := 0
	notInstalled := errors.New("this lazybox is a development build")
	installer := func() (installation.Installer, error) { asked++; return installation.Installer{}, notInstalled }
	var stdout, stderr bytes.Buffer
	for _, args := range [][]string{
		{"--workspaces", "/new", "--from", "/old"},
		{"--workspaces", "/new", "--to", "/elsewhere"},
		{"--workspaces", "/new", "extra"},
		{"--from", "/old"},
		{},
	} {
		if err := relocateVerb(context.Background(), args, &stdout, &stderr, installer); err == nil || !strings.Contains(err.Error(), "usage: lazybox relocate") {
			t.Fatalf("%v: %v", args, err)
		}
	}
	if asked != 0 {
		t.Fatal("a usage error looked for the installed release")
	}
	if err := relocateVerb(context.Background(), []string{"--workspaces", "/new"}, &stdout, &stderr, installer); !errors.Is(err, notInstalled) || asked != 1 {
		t.Fatalf("outside a release: %v", err)
	}
	if stdout.Len() != 0 {
		t.Fatalf("printed %q", stdout.String())
	}
}
