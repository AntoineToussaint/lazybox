package transport

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/power"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// remember is a conversation in a workspace whose api repository has an
// AGENTS.md, with Lessons and Know Me approved as asked, and the fake
// adapter that opens it and every classifier pass.
type remember struct {
	t      *testing.T
	ctx    context.Context
	s      *Service
	config runner.Config
	ws     *pb.Collection
	opened archiveAdapter
	e      *runner.Execution
}

// rememberConfig is a Runner's configuration with one repository, api.
func rememberConfig(t *testing.T) runner.Config {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-b", "main"}, {"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "initial"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git fixture: %v %s", err, out)
		}
	}
	return runner.Config{State: t.TempDir(), OutputFallbackRoot: t.TempDir(), WorktreeRoot: t.TempDir(), Repositories: []collections.Repository{{ID: "api", Path: repo}}, ItemPoll: -1}
}

func (r *remember) start(config runner.Config) {
	r.t.Helper()
	b, err := runner.New(config)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { _ = b.Close() })
	r.opened = archiveAdapter{make(chan *agenttest.Session, 8)}
	b.Adapters["claude"] = r.opened
	r.s, r.config = &Service{Bench: b}, config
}

func newRemember(t *testing.T, lessons, knowMe bool) *remember {
	t.Helper()
	return newRememberFrom(t, lessons, knowMe, nil)
}

// newRememberFrom is newRemember with the Runner's state prepared first.
func newRememberFrom(t *testing.T, lessons, knowMe bool, prepare func(state string)) *remember {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	r := &remember{t: t, ctx: ctx}
	config := rememberConfig(t)
	if prepare != nil {
		prepare(config.State)
	}
	r.start(config)
	r.ws = createTestCollection(t, r.s)
	if err := os.WriteFile(filepath.Join(r.ws.Root, "api", "AGENTS.md"), []byte("# Agents\n\nRun make check.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if lessons {
		approveWorkflow(t, r.s, "compound-engineering", power.GrantCompound)
	}
	if knowMe {
		approveWorkflow(t, r.s, "clone-me", power.GrantClone)
	}
	r.converse()
	return r
}

// converse starts another conversation in the workspace, and makes it the one the person writes in.
func (r *remember) converse() {
	r.t.Helper()
	opened, err := r.s.OpenSession(r.ctx, &pb.OpenSessionRequest{ProfileId: "claude-default", CollectionId: r.ws.Id})
	if err != nil {
		r.t.Fatal(err)
	}
	r.next()
	r.e, _ = r.s.Bench.Get(opened.Session.Id)
}

// next is the next session the adapter opened: the conversation, then each classifier pass.
func (r *remember) next() *agenttest.Session {
	r.t.Helper()
	select {
	case s := <-r.opened.opened:
		return s
	case <-r.ctx.Done():
		r.t.Fatal("no session opened")
		return nil
	}
}

// send is the person typing a message, through Apply, as a client sends one.
func (r *remember) send(operation, text string) {
	r.t.Helper()
	if _, err := r.s.Apply(r.ctx, &pb.ApplyRequest{SessionId: r.e.ID, OperationId: operation, Operation: &pb.ApplyRequest_Message{Message: &pb.Message{Text: text}}}); err != nil {
		r.t.Fatal(err)
	}
}

// classify answers the next classifier pass with rules, and returns what it was asked.
func (r *remember) classify(rules ...map[string]string) string {
	r.t.Helper()
	assistant := r.next()
	asked := <-assistant.Applied
	reply, _ := json.Marshal(map[string]any{"rules": append([]map[string]string{}, rules...)})
	assistant.Events <- agent.Event{Type: "message_delta", Text: string(reply)}
	assistant.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	return assistant.Open.Context + "\n" + asked.Text
}

// check offers a message the person sent and, when that starts a check,
// answers it with rules and waits until it is done.
func (r *remember) check(operation, text string, rules ...map[string]string) bool {
	r.t.Helper()
	done := r.s.Bench.OfferRememberChip(r.e, operation, text, "typed")
	if done == nil {
		return false
	}
	r.classify(rules...)
	select {
	case <-done:
	case <-r.ctx.Done():
		r.t.Fatal("the check never finished")
	}
	return true
}

func (r *remember) chips() []*pb.RememberChip {
	r.t.Helper()
	view, err := r.s.GetSession(r.ctx, &pb.SessionRequest{SessionId: r.e.ID})
	if err != nil {
		r.t.Fatal(err)
	}
	return view.Session.RememberChips
}

// waitChips waits until the conversation shows n chips.
func (r *remember) waitChips(n int) []*pb.RememberChip {
	r.t.Helper()
	for {
		if chips := r.chips(); len(chips) >= n {
			return chips
		}
		select {
		case <-r.ctx.Done():
			r.t.Fatalf("the conversation shows %d chips, want %d", len(r.chips()), n)
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func rule(text, section string) map[string]string {
	return map[string]string{"text": text, "section": section}
}

// A lasting rule the person states, in a message sent like any other, is
// offered on a chip under that message: their whole line, filed under the
// classifier's section, aimed at the nearest AGENTS.md. The send does not
// wait for the check: the classifier answers after Apply returned.
func TestRememberChipOffersADurableRuleUnderThePersonsMessage(t *testing.T) {
	r := newRemember(t, true, true)
	r.send("m1", "Rename the parser variables.\nAlways run make check-release before you push.")
	asked := r.classify(rule("always run make check-release before you push.", "verification"))
	if !strings.Contains(asked, "lasting rule") || !strings.Contains(asked, "Always run make check-release before you push.") {
		t.Fatalf("the classifier was asked: %s", asked)
	}
	chips := r.waitChips(1)
	c := chips[0]
	if c.Text != "Always run make check-release before you push." || c.Section != "verification" || c.OperationId != "m1" || c.Status != runner.ChipOffered || c.TargetPath != "api/AGENTS.md" || c.ConversationId != r.e.ID || c.CollectionId != r.ws.Id || !c.RepositoryAvailable || !c.PersonalAvailable || c.Id == "" {
		t.Fatalf("the chip: %v", c)
	}
	// The chip knows the message's turn, for the lesson's evidence.
	if kept := r.s.Bench.RememberChips(r.e.ID); len(kept) != 1 || kept[0].Turn == 0 {
		t.Fatalf("the chip's turn: %+v", kept)
	}
}

// Precision over recall: no chip for a message with nothing that reads like
// a rule or a secret (never sent to the classifier), for a one-off instruction
// the classifier declines, or for a line the person did not write whole (a
// qualified rule cut short).
func TestRememberChipNeedsALastingRuleInThePersonsWholeLine(t *testing.T) {
	r := newRemember(t, true, true)
	for _, text := range []string{
		"Rename foo to bar in parser.go.",
		"Always use the token ghp_abcdefghijklmnopqrstuvwxyz0123 for the API.",
		"Never email jane.doe@example.com about this.",
	} {
		if r.check("pre-"+text[:6], text) {
			t.Fatalf("%q was sent to the classifier", text)
		}
	}
	if !r.check("one-off", "Please always handle the nil case in this function.") {
		t.Fatal("a rule-like line was not checked")
	}
	if !r.check("cut", "Never push without asking me unless the tests pass.", rule("Never push without asking me.", "ask")) {
		t.Fatal("a rule-like line was not checked")
	}
	if chips := r.chips(); len(chips) != 0 {
		t.Fatalf("chips offered: %v", chips)
	}
}

// This repository proposes the rule as a pending lesson in the Learning
// inbox, for the nearest AGENTS.md, with the message as its evidence; Just
// me adds it to Know Me with its origin. A chip is decided once; each needs
// its extension.
func TestRememberChipChoicesLandInTheInboxAndInKnowMe(t *testing.T) {
	r := newRemember(t, true, true)
	// Sent as the person sends, so the lesson's evidence names the message's turn.
	r.send("repo", "Always run make check-release before you push.")
	r.classify(rule("Always run make check-release before you push.", "verification"))
	r.waitChips(1)
	r.check("me", "I prefer table-driven tests, always.", rule("I prefer table-driven tests, always.", "style"))
	chips := r.waitChips(2)
	repo, me := chips[0], chips[1]

	decided, err := r.s.DecideRememberChip(r.ctx, &pb.DecideRememberChipRequest{ChipId: repo.Id, Choice: "repository"})
	if err != nil || decided.Status != runner.ChipRepository || decided.LessonKey == "" {
		t.Fatal(decided, err)
	}
	lesson := inboxItem(t, r.s, decided.LessonKey)
	if lesson.Status != "pending" || lesson.Scope != "repository" || lesson.Path != "api/AGENTS.md" || lesson.NewFile || lesson.Text != "- Always run make check-release before you push." || len(lesson.Evidence) != 1 {
		t.Fatalf("the inbox's lesson: %v", lesson)
	}
	if e := lesson.Evidence[0]; e.Quote != repo.Text || e.ConversationId != r.e.ID || e.Turn == 0 {
		t.Fatalf("the lesson's evidence: %v", e)
	}
	again, err := r.s.DecideRememberChip(r.ctx, &pb.DecideRememberChipRequest{ChipId: repo.Id, Choice: "repository"})
	if err != nil || again.LessonKey != decided.LessonKey {
		t.Fatalf("the same choice again: %v %v", again, err)
	}
	if _, err = r.s.DecideRememberChip(r.ctx, &pb.DecideRememberChipRequest{ChipId: repo.Id, Choice: "personal"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("a decided chip decided again: %v", err)
	}

	if _, err = r.s.DecideRememberChip(r.ctx, &pb.DecideRememberChipRequest{ChipId: me.Id, Choice: "later"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("an unknown choice: %v", err)
	}
	decided, err = r.s.DecideRememberChip(r.ctx, &pb.DecideRememberChipRequest{ChipId: me.Id, Choice: "personal"})
	if err != nil || decided.Status != runner.ChipPersonal {
		t.Fatal(decided, err)
	}
	profile, err := r.s.GetCloneProfile(r.ctx, &pb.GetCloneProfileRequest{})
	if err != nil || len(profile.Preferences) != 1 {
		t.Fatal(profile, err)
	}
	if item := profile.Preferences[0]; item.Text != "I prefer table-driven tests, always." || item.Section != "style" || item.Source != "learned" || item.ConversationId != r.e.ID || item.CollectionId != r.ws.Id {
		t.Fatalf("Know Me's item: %v", item)
	}
	// Both stay under their messages, decided.
	if chips = r.chips(); len(chips) != 2 || chips[0].Status != runner.ChipRepository || chips[1].Status != runner.ChipPersonal {
		t.Fatalf("decided chips: %v", chips)
	}

	// Each choice needs its extension.
	r.check("off", "Never commit generated files by hand.", rule("Never commit generated files by hand.", "style"))
	off := r.waitChips(3)[2]
	for _, id := range []string{"compound-engineering", "clone-me"} {
		if _, err = r.s.SetExtensionEnabled(r.ctx, &pb.SetExtensionEnabledRequest{Id: id, Enabled: false}); err != nil {
			t.Fatal(err)
		}
	}
	if c := r.chips()[2]; c.RepositoryAvailable || c.PersonalAvailable {
		t.Fatalf("choices offered while their extensions are off: %v", c)
	}
	if _, err = r.s.DecideRememberChip(r.ctx, &pb.DecideRememberChipRequest{ChipId: off.Id, Choice: "repository"}); err == nil || !strings.Contains(err.Error(), "turn on Lessons first") {
		t.Fatalf("proposed while Lessons is off: %v", err)
	}
	if _, err = r.s.DecideRememberChip(r.ctx, &pb.DecideRememberChipRequest{ChipId: off.Id, Choice: "personal"}); err == nil || !strings.Contains(err.Error(), "turn on Know Me first") {
		t.Fatalf("added while Know Me is off: %v", err)
	}
}

// Dismiss hides the chip and is remembered: the same rule, stated again in
// any message, is not offered again; nor is one the person rejected in the
// Learning inbox, or one Know Me already keeps.
func TestRememberChipRemembersDismissalsAndRejections(t *testing.T) {
	r := newRemember(t, true, true)
	r.check("m1", "Never force-push to main.", rule("Never force-push to main.", "ask"))
	chip := r.waitChips(1)[0]
	if _, err := r.s.DecideRememberChip(r.ctx, &pb.DecideRememberChipRequest{ChipId: chip.Id, Choice: "dismiss"}); err != nil {
		t.Fatal(err)
	}
	if chips := r.chips(); len(chips) != 0 {
		t.Fatalf("a dismissed chip is shown: %v", chips)
	}
	// In another conversation, so it is not the same chip.
	r.converse()
	r.check("m2", "never force-push to main.", rule("never force-push to main.", "ask"))
	if chips := r.chips(); len(chips) != 0 {
		t.Fatalf("a dismissed rule was offered again: %v", chips)
	}

	// Rejected in the inbox.
	r.check("m3", "Always regenerate the proto with make generate.", rule("Always regenerate the proto with make generate.", "style"))
	chip = r.waitChips(1)[0]
	decided, err := r.s.DecideRememberChip(r.ctx, &pb.DecideRememberChipRequest{ChipId: chip.Id, Choice: "repository"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.s.DecideLesson(r.ctx, &pb.DecideLessonRequest{Key: decided.LessonKey, Decision: "reject"}); err != nil {
		t.Fatal(err)
	}
	r.converse()
	r.check("m4", "Always regenerate the proto with make generate.", rule("Always regenerate the proto with make generate.", "style"))
	// Kept in Know Me.
	if _, err = r.s.SaveCloneProfile(r.ctx, &pb.SaveCloneProfileRequest{Profile: &pb.CloneProfile{Style: "Always prefer explicit errors."}}); err != nil {
		t.Fatal(err)
	}
	r.check("m5", "Always prefer explicit errors.", rule("Always prefer explicit errors.", "style"))
	if chips := r.chips(); len(chips) != 0 {
		t.Fatalf("a rejected or kept rule was offered again: %v", chips)
	}
}

// The budget: a message is checked once, and the checks of a day are
// bounded, counted from the Runner's state.
func TestRememberChipRespectsItsBudget(t *testing.T) {
	now := time.Now()
	var checks []int64
	for i := range 30 {
		at := now.Add(-time.Duration(i) * time.Minute)
		if i >= 25 {
			at = now.Add(-25 * time.Hour) // older than a day: not counted
		}
		checks = append(checks, at.UnixMilli())
	}
	state, _ := json.Marshal(map[string]any{"chips": []any{}, "checks": checks})
	r := newRememberFrom(t, true, true, func(folder string) {
		if err := os.WriteFile(filepath.Join(folder, "remember-chips.json"), state, 0o600); err != nil {
			t.Fatal(err)
		}
	})
	for i := range 5 {
		if !r.check(fmt.Sprintf("m%d", i), "Always run the race tests.") {
			t.Fatalf("check %d of today's 30 did not run", 26+i)
		}
	}
	if r.check("m5", "Always run the race tests.") {
		t.Fatal("a 31st check ran today")
	}
	r2 := newRemember(t, true, true)
	if !r2.check("once", "Always run the race tests.") || r2.check("once", "Always run the race tests.") {
		t.Fatal("a message is checked exactly once")
	}
}

// Nothing runs while Lessons and Know Me are both off, nor for a message the
// person did not type.
func TestRememberChipDoesNothingWhileBothExtensionsAreOff(t *testing.T) {
	r := newRemember(t, false, false)
	if r.check("m1", "Always run make check-release before you push.") {
		t.Fatal("checked while Lessons and Know Me are off")
	}
	r.send("m2", "Always run make check-release before you push.")
	select {
	case s := <-r.opened.opened:
		t.Fatalf("a classifier opened while both are off: %v", s.Open.Context)
	default:
	}
	approveWorkflow(t, r.s, "clone-me", power.GrantClone)
	if r.s.Bench.OfferRememberChip(r.e, "m3", "Always run make check-release before you push.", "snippet") != nil {
		t.Fatal("a snippet was checked")
	}
	if !r.check("m4", "Always run make check-release before you push.") {
		t.Fatal("not checked with Know Me on")
	}
}

// Chips are kept in the Runner's state: after a restart the conversation's
// chips, decided and offered, are there, a dismissal is still remembered,
// and an offered chip can still be decided.
func TestRememberChipsSurviveARunnerRestart(t *testing.T) {
	r := newRemember(t, true, true)
	r.check("m1", "Always run make check-release before you push.", rule("Always run make check-release before you push.", "verification"))
	r.check("m2", "Never force-push to main.", rule("Never force-push to main.", "ask"))
	r.check("m3", "I prefer table-driven tests, always.", rule("I prefer table-driven tests, always.", "style"))
	chips := r.waitChips(3)
	if _, err := r.s.DecideRememberChip(r.ctx, &pb.DecideRememberChipRequest{ChipId: chips[0].Id, Choice: "repository"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.DecideRememberChip(r.ctx, &pb.DecideRememberChipRequest{ChipId: chips[1].Id, Choice: "dismiss"}); err != nil {
		t.Fatal(err)
	}
	conversation := r.e.ID
	if err := r.s.Bench.Close(); err != nil {
		t.Fatal(err)
	}

	r.start(r.config)
	kept := r.s.Bench.RememberChips(conversation)
	if len(kept) != 2 || kept[0].Status != runner.ChipRepository || kept[0].Lesson == "" || kept[0].Operation != "m1" || kept[1].Status != runner.ChipOffered || kept[1].Operation != "m3" {
		t.Fatalf("after a restart: %+v", kept)
	}
	if done := r.s.Bench.OfferRememberChip(r.e, "m1", "Always run make check-release before you push.", "typed"); done != nil {
		t.Fatal("a message checked before the restart was checked again")
	}
	decided, err := r.s.DecideRememberChip(r.ctx, &pb.DecideRememberChipRequest{ChipId: kept[1].ID, Choice: "personal"})
	if err != nil || decided.Status != runner.ChipPersonal {
		t.Fatal(decided, err)
	}
}
