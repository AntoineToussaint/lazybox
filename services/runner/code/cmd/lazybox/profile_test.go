package main

import (
	"context"
	"strings"
	"testing"

	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

// An agent proposes an entry for the person's profile from the CLI: it must
// quote a message they sent, it is told the proposal is not part of the
// profile, and the proposal waits in the settings.
func TestAgentProposesAProfileEntryFromTheCLI(t *testing.T) {
	r := newTestRunner(t)
	session, native := r.open("parser")
	agent := r.agentEnv(session, native.Open.Env)
	if out := r.cli(r.owner(), "", "send", session.Id, "I'm new to Terraform, walk me through it."); out.code != 0 {
		t.Fatalf("send: %+v", out)
	}
	<-native.Applied

	// Outside a conversation it is the person's own Settings page.
	if out := r.cli(r.owner(), "", "profile", "propose", "--field", "expertise", "--text", "Terraform", "--level", "new", "--quote", "I'm new to Terraform"); out.code != exitUsage || !strings.Contains(out.err.Error(), "About you") {
		t.Fatalf("outside a conversation: %+v", out)
	}
	if out := r.cli(agent, "", "profile", "propose", "--field", "expertise", "--text", "Terraform", "--level", "new"); out.code != exitUsage {
		t.Fatalf("without a quote: %+v", out)
	}
	if out := r.cli(agent, "", "profile", "propose", "--field", "expertise", "--text", "Kubernetes", "--level", "expert", "--quote", "I have run Kubernetes for a decade"); out.code == 0 || !strings.Contains(out.err.Error(), "own words") {
		t.Fatalf("an invented quote: %+v", out)
	}
	out := r.cli(agent, "", "profile", "propose", "--field", "expertise", "--text", "Terraform", "--level", "new", "--quote", "I'm new to Terraform, walk me through it.", "--reason", "So agents explain Terraform concepts.")
	if out.code != 0 || !strings.Contains(out.stdout, "not part of their profile") || !strings.Contains(out.stdout, "card now in this conversation") {
		t.Fatalf("propose: %+v", out)
	}
	settings, err := r.service.GetRunnerSettings(context.Background(), &pb.InfoRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(settings.AboutSuggestions) != 1 || settings.AboutSuggestions[0].Text != "Terraform" || settings.AboutSuggestions[0].Level != "new" || len(settings.AboutYou.GetExpertise()) != 0 {
		t.Fatalf("one proposal waits and the profile is untouched: %+v / %+v", settings.AboutSuggestions, settings.AboutYou)
	}
}
