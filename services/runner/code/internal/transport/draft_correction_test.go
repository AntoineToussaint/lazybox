package transport

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestCorrectDraft(t *testing.T) {
	dir := t.TempDir()
	program := filepath.Join(dir, "lazybox-draft-correction")
	write := func(body string) {
		if err := os.WriteFile(program, []byte("#!/bin/sh\n"+body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write(`[ "$1" = "--correct-draft" ] || exit 1
IFS= read -r line || :
case "$line" in
 *'"context":[]'*) echo '{"suggestion":""}';;
 *"run desks"*"run tests"*"test suite"*) echo '{"suggestion":"run tests"}';;
 *) exit 1;;
esac`)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	f := newAuthorityFixture(t)
	_, _, device := f.open(t)
	req := &pb.CorrectDraftRequest{Candidates: []string{"run desks", "run tests"}, Context: []string{"test suite"}}
	if _, err := f.client.CorrectDraft(bearer(timeout(t), device), req); status.Code(err) != codes.PermissionDenied {
		t.Fatal(err)
	}
	ctx := bearer(timeout(t), ownerToken)
	info, err := f.client.Info(ctx, &pb.InfoRequest{})
	if err != nil || !info.DraftCorrectionAvailable {
		t.Fatal(err)
	}
	for _, bad := range []*pb.CorrectDraftRequest{{}, {Candidates: []string{" "}}, {Candidates: []string{strings.Repeat("a", 501)}}, {Candidates: make([]string, 5)}, {Candidates: []string{"test"}, Context: make([]string, 6)}} {
		if _, err := f.client.CorrectDraft(ctx, bad); status.Code(err) != codes.InvalidArgument {
			t.Fatal(err)
		}
	}
	res, err := f.client.CorrectDraft(ctx, req)
	if err != nil || res.Suggestion != "run tests" {
		t.Fatal(res, err)
	}
	if _, err := f.client.CorrectDraft(ctx, &pb.CorrectDraftRequest{Candidates: []string{"hello"}}); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"echo private >&2; exit 1", "echo private", "echo '{}'", "echo '" + strings.Repeat("a", 9000) + "'"} {
		write(body)
		if _, err := f.client.CorrectDraft(ctx, req); status.Code(err) != codes.Unavailable || strings.Contains(err.Error(), "private") {
			t.Fatal(err)
		}
	}
}
func TestCorrectDraftVertex(t *testing.T) {
	if os.Getenv("LAZYBOX_TEST_VERTEX_CORRECTION") != "1" {
		t.Skip("requires configured Vertex helper")
	}
	f := newAuthorityFixture(t)
	ctx, cancel := context.WithTimeout(bearer(context.Background(), ownerToken), 10*time.Second)
	defer cancel()
	result, err := f.client.CorrectDraft(ctx, &pb.CorrectDraftRequest{Candidates: []string{"run desks", "run tests"}, Context: []string{"Please run tests after the patch"}})
	if err != nil || result.Suggestion != "run tests" {
		t.Fatal(result, err)
	}
}
