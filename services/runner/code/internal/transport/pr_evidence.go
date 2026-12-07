package transport

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/reviews"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

// Keep private prompts, account names, tool arguments and arbitrary Markdown
// out of the repository-visible snapshot. Only short machine labels are used.
var evidenceIdentifier = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._:/+-]{0,100}$")

func evidenceLabel(s string) string {
	if evidenceIdentifier.MatchString(s) {
		return s
	}
	return "unavailable"
}

type evidenceWindow struct{ start, end int64 }
type evidenceStats struct {
	windows      []evidenceWindow
	turns        int
	missingTimes bool
}

func (e *evidenceStats) addTurns(checkpoints *pb.TurnCheckpoints, activeUntil int64) {
	if checkpoints == nil {
		e.missingTimes = true
		return
	}
	for index, t := range checkpoints.Turns {
		e.turns++
		end := t.EndedAtUnixMillis
		if end == 0 && index == len(checkpoints.Turns)-1 {
			end = activeUntil
		}
		if t.StartedAtUnixMillis <= 0 || end < t.StartedAtUnixMillis {
			e.missingTimes = true
			continue
		}
		e.windows = append(e.windows, evidenceWindow{t.StartedAtUnixMillis, end})
	}
}

func (e evidenceStats) timing() string {
	if len(e.windows) == 0 && e.missingTimes && e.turns == 0 {
		return "turn count and timing unavailable"
	}
	if len(e.windows) == 0 {
		return fmt.Sprintf("%d recorded turns; timing unavailable", e.turns)
	}
	sort.Slice(e.windows, func(i, j int) bool { return e.windows[i].start < e.windows[j].start })
	first, end := e.windows[0].start, e.windows[0].start
	var active int64
	for _, w := range e.windows {
		start := max(w.start, end)
		if w.end > start {
			active += w.end - start
			end = w.end
		}
	}
	suffix := ""
	if e.missingTimes {
		suffix = " (partial coverage)"
	}
	duration := func(ms int64) time.Duration { return (time.Duration(ms) * time.Millisecond).Round(time.Second) }
	return fmt.Sprintf("%d recorded turns; %s across active turn windows; %s first to last observed work%s", e.turns, duration(active), duration(end-first), suffix)
}

func usageSummary(report *pb.TelemetryReport) string {
	var nanos, unpriced, incomplete int64
	priced := false
	models := map[string]bool{}
	for _, g := range report.GetGroups() {
		if g.Model != "" {
			models[evidenceLabel(g.Model)] = true
		}
		if g.Nanos != nil {
			nanos += *g.Nanos
			priced = true
		}
		unpriced += g.Unpriced
		incomplete += g.Incomplete
	}
	cost := "cost unavailable"
	if priced {
		cost = fmt.Sprintf("estimated USD %.4f", float64(nanos)/1e9)
	}
	if unpriced+incomplete > 0 {
		cost += fmt.Sprintf(" (%d unpriced, %d incomplete records)", unpriced, incomplete)
	}
	var names []string
	for name := range models {
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) > 0 {
		cost += "; metered models: " + strings.Join(names, ", ")
	}
	return cost
}

func (s *Service) GetPullRequestEvidence(ctx context.Context, r *pb.SessionRequest) (*pb.PullRequestEvidence, error) {
	author, err := s.GetSession(ctx, r)
	if err != nil {
		return nil, err
	}
	var out strings.Builder
	var stats evidenceStats
	now := time.Now().UnixMilli()
	fmt.Fprint(&out, "<!-- lazybox-evidence:start -->\n### Lazybox work record\n\n")
	seen := map[string]bool{}
	var combined pb.TelemetryReport
	missingUsage := false
	writeSession := func(role string, session *pb.Session) {
		fmt.Fprintf(&out, "- %s: %s", role, evidenceLabel(session.Provider))
		if session.ModelReported {
			fmt.Fprintf(&out, "; reported model %s", evidenceLabel(session.Model))
		}
		fmt.Fprintf(&out, "; configured effort %s", evidenceLabel(session.Effort))
		conversation := session.ConversationId
		if conversation == "" {
			conversation = session.Id
		}
		if !seen[conversation] {
			seen[conversation] = true
			usage, _ := s.GetTelemetry(ctx, &pb.TelemetryRequest{Conversation: conversation})
			if len(usage.GetGroups()) == 0 {
				missingUsage = true
			}
			combined.Groups = append(combined.Groups, usage.GetGroups()...)
			fmt.Fprintf(&out, "; %s", usageSummary(usage))
			turns, _ := s.ListTurnCheckpoints(ctx, &pb.TurnCheckpointsRequest{SessionId: session.Id})
			var activeUntil int64
			if session.Busy {
				activeUntil = now
			}
			stats.addTurns(turns, activeUntil)
		}
		fmt.Fprintln(&out)
	}
	writeSession("Source conversation", author.Session)
	workspace := author.Session.CollectionId
	store, err := s.reviewStore(workspace)
	var history reviews.Review
	if err == nil {
		history, err = store.Load(workspace)
	}
	count := 0
	for _, run := range history.Runs {
		if run.SourceSession != r.SessionId && (run.SourceConversation == "" || run.SourceConversation != author.Session.ConversationId) {
			continue
		}
		review := s.wireReviewRun(history, run, workspace)
		count++
		reviewer, lookup := s.GetSession(ctx, &pb.SessionRequest{SessionId: review.ReviewerSessionId})
		if lookup == nil {
			writeSession("Reviewer", reviewer.Session)
		} else {
			fmt.Fprintf(&out, "- Reviewer: %s; usage unavailable\n", evidenceLabel(review.ReviewerProvider))
			stats.missingTimes = true
			missingUsage = true
		}
		fmt.Fprintf(&out, "  - Scope %s; state %s; %d review rounds; open findings: %d blockers, %d major, %d minor, %d nits.\n", evidenceLabel(review.Scope), evidenceLabel(review.State), review.Round, review.Blockers, review.Majors, review.Minors, review.Nits)
		for _, input := range run.Input {
			fmt.Fprintf(&out, "  - Reviewed %s: base %s, head %s, captured snapshot %s (%d skipped files).\n", evidenceLabel(input.Member), evidenceLabel(input.Base), evidenceLabel(input.Head), evidenceLabel(input.Commit), input.Skipped)
		}
		for _, check := range review.Verification {
			for _, run := range check.Runs {
				fmt.Fprintf(&out, "  - Verification: %s, base %s, candidate %s.\n", evidenceLabel(run.State), evidenceLabel(run.Base), evidenceLabel(run.Candidate))
			}
		}
	}
	if err != nil {
		fmt.Fprintln(&out, "- Review history unavailable.")
	} else if count == 0 {
		fmt.Fprintln(&out, "- No agent review recorded for this source session.")
	}
	if len(seen) > 1 || (missingUsage && len(combined.Groups) > 0) {
		total := usageSummary(&combined)
		if missingUsage && len(combined.Groups) > 0 {
			total += " (partial conversation coverage)"
		}
		fmt.Fprintf(&out, "- Combined conversation usage: %s.\n", total)
	}
	if outcome, err := s.GetDeliveryOutcome(ctx, &pb.GetDeliveryOutcomeRequest{SessionId: r.SessionId}); err == nil {
		for _, candidate := range outcome.Candidates {
			if !candidate.Current {
				continue
			}
			for _, criterion := range candidate.Criteria {
				fmt.Fprintf(&out, "- Delivery check %s: %s (workspace candidate %s).\n", evidenceLabel(criterion.Id), evidenceLabel(criterion.State), evidenceLabel(candidate.Candidate))
			}
		}
	}
	fmt.Fprintf(&out, "- Conversation activity: %s.\n", stats.timing())
	fmt.Fprint(&out, "\nUsage covers the listed conversations and can include other work. Review completion alone does not establish approval of this head.\n<!-- lazybox-evidence:end -->")
	return &pb.PullRequestEvidence{Markdown: out.String()}, nil
}
