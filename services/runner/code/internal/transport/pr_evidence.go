package transport

import (
	"context"
	"encoding/json"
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

type recordActivity struct {
	Turns   int   `json:"turns"`
	Active  int64 `json:"activeMs"`
	Span    int64 `json:"elapsedMs"`
	Partial bool  `json:"partial"`
}

func (e evidenceStats) timing() *recordActivity {
	if len(e.windows) == 0 {
		return nil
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
	return &recordActivity{e.turns, active, end - first, e.missingTimes}
}

type recordUsage struct {
	Records    int64    `json:"records"`
	Unpriced   int64    `json:"unpriced"`
	Incomplete int64    `json:"incomplete"`
	Nanos      *int64   `json:"estimatedUsdNanos"`
	Models     []string `json:"meteredModels,omitempty"`
}

func usageSummary(report *pb.TelemetryReport) *recordUsage {
	if len(report.GetGroups()) == 0 {
		return nil
	}
	var u recordUsage
	models := map[string]bool{}
	for _, g := range report.Groups {
		if model := evidenceLabel(g.Model); model != "" {
			models[model] = true
		}
		u.Records += g.Records
		u.Unpriced += g.Unpriced
		u.Incomplete += g.Incomplete
		if g.Nanos != nil {
			if u.Nanos == nil {
				u.Nanos = new(int64)
			}
			*u.Nanos += *g.Nanos
		}
	}
	for name := range models {
		u.Models = append(u.Models, name)
	}
	sort.Strings(u.Models)
	return &u
}

type recordAgent struct {
	Provider string       `json:"provider"`
	Reported string       `json:"reportedModel,omitempty"`
	Effort   string       `json:"configuredEffort,omitempty"`
	Usage    *recordUsage `json:"usage"`
}
type recordInput struct {
	Member   string `json:"member"`
	Base     string `json:"base,omitempty"`
	Head     string `json:"head,omitempty"`
	Snapshot string `json:"snapshot,omitempty"`
	Skipped  int    `json:"skipped"`
}
type recordCheck struct {
	Number        int    `json:"check"`
	Attempt       int    `json:"attempt"`
	Member        string `json:"member"`
	Mode          string `json:"mode"`
	Round         uint32 `json:"round"`
	State         string `json:"state"`
	Base          string `json:"base,omitempty"`
	Candidate     string `json:"candidate,omitempty"`
	BaseExit      *int32 `json:"baseExit,omitempty"`
	CandidateExit *int32 `json:"candidateExit,omitempty"`
}
type recordReview struct {
	Reviewer int               `json:"agent"`
	Scope    string            `json:"scope"`
	State    string            `json:"state"`
	Round    uint32            `json:"round"`
	Revision string            `json:"revision"`
	Open     map[string]uint32 `json:"open"`
	Inputs   []recordInput     `json:"inputs,omitempty"`
	Checks   []recordCheck     `json:"checks,omitempty"`
}
type recordDelivery struct {
	ID        string `json:"criterion"`
	Candidate string `json:"candidate"`
	State     string `json:"state"`
}
type workRecord struct {
	Schema   string           `json:"schema"`
	Agents   []recordAgent    `json:"conversations"`
	Activity *recordActivity  `json:"activity"`
	Reviews  []recordReview   `json:"nativeReviews"`
	Omitted  int              `json:"omittedReviews,omitempty"`
	Delivery []recordDelivery `json:"workspaceChecks"`
}

func evidenceLabel(s string) string {
	if evidenceIdentifier.MatchString(s) {
		return s
	}
	return ""
}

// Verification receipts belong to individual checks. Retain retries, including
// two checks against the same candidate, without publishing command text.
func reviewRecord(run reviews.Run, view *pb.ReviewRun, head func(string) string) recordReview {
	v := recordReview{Scope: evidenceLabel(view.Scope), State: evidenceLabel(view.State), Round: view.Round, Revision: "unbound",
		Open: map[string]uint32{"blocker": view.Blockers, "major": view.Majors, "minor": view.Minors, "nit": view.Nits}}
	for _, in := range run.Input {
		v.Inputs = append(v.Inputs, recordInput{evidenceLabel(in.Member), evidenceLabel(in.Base), evidenceLabel(in.Head), evidenceLabel(in.Commit), in.Skipped})
	}
	for i, c := range view.Verification {
		mode := "criterion"
		if c.Mode == reviews.ModeTest {
			mode = "test"
		}
		for j, r := range c.Runs {
			v.Checks = append(v.Checks, recordCheck{i + 1, j + 1, evidenceLabel(c.Member), mode, r.Round, evidenceLabel(r.State), evidenceLabel(r.Base), evidenceLabel(r.Candidate), r.BaseExit, r.CandidateExit})
		}
	}
	// A captured snapshot can include uncommitted edits. Its parent HEAD
	// alone cannot establish that the reviewed content matches this checkout.
	if len(run.Input) > 0 {
		v.Revision = "local-head"
		for _, in := range run.Input {
			h := head(in.Member)
			if h != "" && in.Head != "" && h != in.Head && h != in.Commit {
				v.Revision = "other"
				break
			}
			if h == "" || h != in.Commit || in.Skipped != 0 {
				v.Revision = "unbound"
			}
		}
	}
	return v
}

func (s *Service) GetPullRequestEvidence(ctx context.Context, r *pb.SessionRequest) (*pb.PullRequestEvidence, error) {
	author, err := s.GetSession(ctx, r)
	if err != nil {
		return nil, err
	}
	rec := workRecord{Schema: "lazybox.work-record.v1"}
	var stats evidenceStats
	now := time.Now().UnixMilli()
	seen := map[string]int{}
	add := func(session *pb.Session) int {
		id := session.ConversationId
		if id == "" {
			id = session.Id
		}
		if n, ok := seen[id]; ok && id != "" {
			return n
		}
		a := recordAgent{Provider: evidenceLabel(session.Provider), Effort: evidenceLabel(session.Effort)}
		if session.ModelReported {
			a.Reported = evidenceLabel(session.Model)
		}
		var turns *pb.TurnCheckpoints
		if id != "" {
			usage, _ := s.GetTelemetry(ctx, &pb.TelemetryRequest{Conversation: id})
			a.Usage = usageSummary(usage)
			turns, _ = s.ListTurnCheckpoints(ctx, &pb.TurnCheckpointsRequest{SessionId: session.Id})
		}
		var activeUntil int64
		if session.Busy {
			activeUntil = now
		}
		stats.addTurns(turns, activeUntil)
		rec.Agents = append(rec.Agents, a)
		seen[id] = len(rec.Agents)
		return len(rec.Agents)
	}
	add(author.Session)
	workspace := author.Session.CollectionId
	roots := s.memberRoots(workspace)
	store, err := s.reviewStore(workspace)
	var history reviews.Review
	if err == nil {
		history, err = store.Load(workspace)
	}
	if err == nil {
		rec.Reviews = []recordReview{}
	}
	for i := len(history.Runs) - 1; i >= 0; i-- {
		run := history.Runs[i]
		if run.SourceSession != r.SessionId && (run.SourceConversation == "" || run.SourceConversation != author.Session.ConversationId) {
			continue
		}
		if run.ArtifactID != "" || len(rec.Reviews) >= 8 {
			rec.Omitted++
			continue
		}
		review := s.wireReviewRun(history, run, workspace)
		v := reviewRecord(run, review, func(member string) string { return roots.head(ctx, member) })
		if v.Revision == "other" {
			rec.Omitted++
			continue
		}
		reviewer, lookup := s.GetSession(ctx, &pb.SessionRequest{SessionId: review.ReviewerSessionId})
		if lookup == nil {
			v.Reviewer = add(reviewer.Session)
		} else {
			v.Reviewer = add(&pb.Session{Provider: review.ReviewerProvider})
		}
		rec.Reviews = append(rec.Reviews, v)
	}
	rec.Activity = stats.timing()
	if outcome, err := s.GetDeliveryOutcome(ctx, &pb.GetDeliveryOutcomeRequest{SessionId: r.SessionId}); err == nil {
		rec.Delivery = []recordDelivery{}
		for _, c := range outcome.Candidates {
			if c.Current {
				for _, criterion := range c.Criteria {
					rec.Delivery = append(rec.Delivery, recordDelivery{evidenceLabel(criterion.Id), evidenceLabel(c.Candidate), evidenceLabel(criterion.State)})
				}
			}
		}
	}
	return &pb.PullRequestEvidence{Markdown: rec.markdown()}, nil
}

func display(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
func shortRevision(s string) string {
	if len(s) > 10 {
		s = s[:10]
	}
	return display(s)
}
func (u *recordUsage) price() string {
	if u == nil || u.Nanos == nil {
		return "—"
	}
	amount := fmt.Sprintf("$%.4f", float64(*u.Nanos)/1e9)
	if u.Unpriced > 0 || u.Incomplete > 0 {
		amount += " (partial)"
	}
	return amount
}

func (r workRecord) markdown() string {
	var out strings.Builder
	fmt.Fprint(&out, "<!-- lazybox-evidence:start -->\n### Lazybox work record\n\n")
	if a := r.Activity; a != nil {
		fmt.Fprintf(&out, "**%d turns** · %s active · %s elapsed", a.Turns, (time.Duration(a.Active) * time.Millisecond).Round(time.Second), (time.Duration(a.Span) * time.Millisecond).Round(time.Second))
		if a.Partial {
			fmt.Fprint(&out, " (partial timing)")
		}
		fmt.Fprint(&out, "\n\n")
	}
	fmt.Fprint(&out, "| Conversation | Provider | Reported model | Effort | Usage records | Est. USD |\n|---|---|---|---|---:|---:|\n")
	for i, a := range r.Agents {
		role := fmt.Sprintf("Reviewer %d", i)
		if i == 0 {
			role = "Author"
		}
		coverage := "—"
		if u := a.Usage; u != nil {
			coverage = fmt.Sprint(u.Records)
			if u.Unpriced > 0 {
				coverage += fmt.Sprintf(" · %d unpriced", u.Unpriced)
			}
			if u.Incomplete > 0 {
				coverage += fmt.Sprintf(" · %d incomplete", u.Incomplete)
			}
		}
		fmt.Fprintf(&out, "| %s | %s | %s | %s | %s | %s |\n", role, display(a.Provider), display(a.Reported), display(a.Effort), coverage, a.Usage.price())
	}
	fmt.Fprint(&out, "\n_Timing and usage span the listed conversations and may include other work. A dash means no data._\n")
	switch {
	case r.Reviews == nil:
		fmt.Fprint(&out, "\nNative review history unavailable.\n")
	case len(r.Reviews) == 0:
		fmt.Fprint(&out, "\nNo matching native reviews recorded.\n")
	default:
		fmt.Fprint(&out, "\n**Native reviews** · Conversation history only. Completion does not imply PR approval.\n\n| Review | Agent | Scope | Snapshot | State | Round | Open findings |\n|---|---|---|---|---|---:|---|\n")
		for i, v := range r.Reviews {
			revision := "Unconfirmed"
			if v.Revision == "local-head" {
				revision = "Local HEAD"
			}
			agent := fmt.Sprintf("Reviewer %d", v.Reviewer-1)
			if v.Reviewer == 1 {
				agent = "Author"
			}
			var findings []string
			for _, severity := range []string{"blocker", "major", "minor", "nit"} {
				if n := v.Open[severity]; n > 0 {
					findings = append(findings, fmt.Sprintf("%d %s", n, severity))
				}
			}
			if len(findings) == 0 {
				findings = []string{"None"}
			}
			fmt.Fprintf(&out, "| R%d | %s | %s | %s | %s | %d | %s |\n", i+1, agent, display(v.Scope), revision, display(v.State), v.Round, strings.Join(findings, " · "))
		}
	}
	if r.Omitted > 0 {
		fmt.Fprintf(&out, "\nOther reviews omitted · %d\n", r.Omitted)
	}
	header := false
	for i, v := range r.Reviews {
		for _, c := range v.Checks {
			if !header {
				fmt.Fprint(&out, "\n**Review checks** · Separate from GitHub CI\n\n| Check | Round | Attempt | Base | Candidate | Result | Exit |\n|---|---:|---:|---|---|---|---:|\n")
				header = true
			}
			base := shortRevision(c.Base)
			if c.Mode == "test" && c.Base == "" {
				base = "N/A"
			}
			exit := "—"
			if c.CandidateExit != nil {
				exit = fmt.Sprint(*c.CandidateExit)
			}
			fmt.Fprintf(&out, "| R%d · %s %d | %d | %d | %s | %s | %s | %s |\n", i+1, c.Mode, c.Number, c.Round, c.Attempt, base, shortRevision(c.Candidate), display(c.State), exit)
		}
	}
	if len(r.Delivery) > 0 {
		fmt.Fprint(&out, "\n| Workspace criterion | Candidate | Result |\n|---|---|---|\n")
		for _, c := range r.Delivery {
			fmt.Fprintf(&out, "| %s | %s | %s |\n", display(c.ID), shortRevision(c.Candidate), display(c.State))
		}
	}
	// Only fixed fields, numbers and validated machine labels go into this comment.
	data, _ := json.Marshal(r)
	fmt.Fprintf(&out, "\n<!-- lazybox-work-record:v1 %s -->\n<!-- lazybox-evidence:end -->", strings.ReplaceAll(string(data), "--", `\u002d\u002d`))
	return out.String()
}
