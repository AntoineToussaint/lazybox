package main

import (
	"bytes"
	"strings"
	"testing"

	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

func TestItemsReadyRequiresExactEvidence(t *testing.T) {
	var out bytes.Buffer
	c := cli{stdout: &out}
	head := strings.Repeat("a", 40)
	pr := &pb.PullRequestStatus{Found: true, Number: 7, GithubRepository: "org/repo", HeadSha: head}
	run := func() error { return c.printReadiness("org/repo#7", head, pr) }
	if run() == nil {
		t.Fatal("old Runner accepted")
	}
	pr.Readiness = []*pb.PullReadinessCheck{{Name: "CI", Passed: true}, {Name: "review"}}
	if run() == nil || !strings.Contains(out.String(), "BLOCKED review") {
		t.Fatal(out.String())
	}
	pr.Readiness[1].Passed = true
	if err := run(); err != nil {
		t.Fatal(err)
	}
	pr.HeadSha = strings.Repeat("b", 40)
	if run() == nil {
		t.Fatal("stale evidence accepted")
	}
}
