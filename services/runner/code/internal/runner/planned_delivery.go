package runner

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/missionv2"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/codecheckpoints"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/commands"
)

func (b *Bench) PlannedMaterial(ctx context.Context, workspace string, members []missionv2.Member, check missionv2.Check) (string, map[string]string, error) {
	if len(members) == 0 && check.ReportRecipe() {
		return missionv2.RecipeDigest(check), map[string]string{}, nil
	}
	for _, m := range members {
		if m.Key == check.Member {
			return b.Collections.VerifierMaterial(ctx, workspace, m.Commit, check)
		}
	}
	return "", nil, fmt.Errorf("verifier member %q is missing", check.Member)
}
func (b *Bench) PinVerifiers(ctx context.Context, st missionv2.State) (map[string]string, error) {
	p, err := missionv2.ParsePlan(st.Proposed.Content)
	if err != nil {
		return nil, err
	}
	criteria := slices.Clone(p.DoneWhen)
	for _, t := range p.Tasks {
		criteria = append(criteria, t.DoneWhen...)
	}
	out := map[string]string{}
	for _, c := range criteria {
		if c.Check != nil {
			digest, _, err := b.PlannedMaterial(ctx, st.Workspace, st.Baseline, *c.Check)
			if err != nil {
				return nil, err
			}
			out[c.ID] = digest
		}
	}
	return out, nil
}
func (b *Bench) PlannedOutputs(ctx context.Context, a missionv2.Attempt) ([]missionv2.Member, error) {
	if len(a.Inputs) == 0 {
		ws, err := b.Collections.Get(a.Workspace)
		if err != nil {
			return nil, err
		}
		if len(ws.Members) != 0 {
			return nil, errors.New("report workspace membership changed")
		}
		return []missionv2.Member{}, nil
	}
	observed, err := b.planBaseline(ctx, a.Workspace)
	if err != nil {
		return nil, err
	}
	if len(observed) != len(a.Inputs) {
		return nil, errors.New("worker membership changed")
	}
	var outputs []missionv2.Member
	for _, m := range observed {
		if !slices.ContainsFunc(a.Inputs, func(input missionv2.Member) bool { return input.Key == m.Name && input.Repository == m.Repository }) {
			return nil, errors.New("worker membership changed")
		}
		outputs = append(outputs, missionv2.Member{Key: m.Name, Repository: m.Repository, Commit: m.Commit})
	}
	return outputs, nil
}

func (b *Bench) reconcilePlannedDelivery(ctx context.Context, st missionv2.State) error {
	for _, id := range st.PreviousHeads {
		if _, err := b.Get(id); err == nil {
			if err = b.StopExecution(ctx, id); err != nil {
				return err
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	for _, ws := range st.PreviousCoordinatorWorkspaces {
		if err := b.archivePlanned(ws); err != nil {
			return err
		}
	}
	for _, ws := range st.RetiredWorkspaces {
		if err := b.archivePlanned(ws); err != nil {
			return err
		}
	}
	if st.Status == "accepted" || st.Status == "cancelled" {
		if err := b.stopPlannedChecks(ctx, st); err != nil {
			return err
		}
		if err := b.finishPlannedActor(ctx, st.Head, st.Workspace); err != nil {
			return err
		}
		for _, r := range st.Rounds {
			if err := b.FinishConsultant(ctx, r); err != nil {
				return err
			}
		}
		for _, a := range st.Attempts {
			if err := b.finishPlannedActor(ctx, a.Execution, a.Workspace); err != nil {
				return err
			}
		}
		if st.Candidate != nil {
			return b.archivePlanned(st.Candidate.Workspace)
		}
		return nil
	}
	if st.Held {
		return nil
	}

	for _, a := range st.Attempts {
		switch a.Status {
		case "done", "stopped", "stale":
			if err := b.finishPlannedActor(ctx, a.Execution, a.Workspace); err != nil {
				return err
			}
		case "starting":
			err := b.startPlannedActor(ctx, st, a.Execution, a.Workspace, a.Profile, a.Model, a.Permission, a.Title, "worker", a.Brief, a.Inputs)
			if err != nil {
				return err
			}
			a.Status = "running"
			_, err = b.Planned.Change(st.ID, "kernel", "running/"+a.ID, a.ID, func(current missionv2.State) (missionv2.Event, error) {
				if current.Held || current.ActiveRole(a.Execution) != "worker" {
					return missionv2.Event{}, missionv2.ErrConflict
				}
				return missionv2.Event{Type: "task.running", Attempt: &a}, nil
			})
			if err != nil {
				return err
			}
		case "retaining":
			if err := b.Collections.RetainMissionOutput(ctx, a.Workspace, st.ID, a.ID, plannedHeads(a.Inputs), plannedHeads(a.Outputs)); err != nil {
				return err
			}
			a.Status = "reported"
			_, err := b.Planned.Change(st.ID, "kernel", "retained/"+a.ID, a.ID, func(current missionv2.State) (missionv2.Event, error) {
				old := current.CurrentAttempt(a.Task)
				if old == nil || old.Status != "retaining" || old.ID != a.ID {
					return missionv2.Event{}, missionv2.ErrConflict
				}
				return missionv2.Event{Type: "task.reported", Attempt: &a}, nil
			})
			if err != nil {
				return err
			}
		}
	}
	if c := st.Candidate; c != nil && c.Status == "preparing" {
		spec := collections.Spec{Name: collections.GeneratedName("Delivery · " + st.Title)}
		for _, m := range c.Members {
			spec.Members = append(spec.Members, collections.MemberSpec{Name: m.Key, RepositoryID: m.Repository, BaseRef: m.Commit})
		}
		ws, err := b.Collections.CreateReserved(ctx, c.Workspace, spec)
		if err != nil {
			return err
		}
		if err = b.Collections.RetainMissionOutput(ctx, ws.ID, st.ID, c.ID, plannedHeads(c.Members), plannedHeads(c.Members)); err != nil {
			return err
		}
		c.Status = "ready"
		_, err = b.Planned.Change(st.ID, "kernel", "candidate-ready/"+c.ID, c.ID, func(current missionv2.State) (missionv2.Event, error) {
			if current.Candidate == nil || current.Candidate.ID != c.ID || current.Held {
				return missionv2.Event{}, missionv2.ErrConflict
			}
			e := missionv2.Event{Type: "candidate.ready", Candidate: c}
			if st.DeliveryReview {
				// At most two automatic delivery rounds per cycle, repairs included.
				if cycle, number, ok := current.NextRound("delivery"); ok {
					seats := current.NewCouncil("delivery", c.Digest, current.Approved, c.Members, cycle, number)
					for i := range seats {
						seats[i].Reports = slices.Clone(c.Reports)
					}
					e.SetCouncil(seats)
				}
			}
			return e, nil
		})
		if err != nil {
			return err
		}
	}
	if c := st.Candidate; c != nil && len(c.Pulls) > 0 {
		if err := b.publishMissionPulls(ctx, st, *c); err != nil {
			return err
		}
	}
	for _, r := range st.Checks {
		if r.Status == "requested" {
			if err := b.reconcilePlannedCheck(ctx, st, r); err != nil {
				return err
			}
		}
	}
	return b.reconcilePlannedBoard(ctx, st)
}

func (b *Bench) archivePlanned(workspace string) error {
	ws, err := b.Collections.Get(workspace)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if ws.State == "archived" {
		return nil
	}
	_, err = b.Collections.Archive(workspace, b.Active)
	return err
}
func (b *Bench) finishPlannedActor(ctx context.Context, id, workspace string) error {
	if _, err := b.Get(id); err == nil {
		if err = b.StopExecution(ctx, id); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return b.archivePlanned(workspace)
}

func (b *Bench) reconcilePlannedCheck(ctx context.Context, st missionv2.State, r missionv2.CheckRun) error {
	cmd, err := b.Commands.Get(r.ID)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if cmd == nil {
		c, members, wsid, err := st.Criterion(r.Subject, r.Manifest, r.Criterion)
		if err != nil {
			return b.finishPlannedCheck(st.ID, r, "unverified", err.Error())
		}
		ws, err := b.Collections.Get(wsid)
		if err != nil {
			return err
		}
		var sources []codecheckpoints.VerificationMember
		for _, m := range members {
			for _, w := range ws.Members {
				if w.Name == m.Key && w.RepositoryID == m.Repository {
					sources = append(sources, codecheckpoints.VerificationMember{Key: m.Key, Source: w.Path, Commit: m.Commit})
					break
				}
			}
		}
		if len(sources) != len(members) {
			return b.finishPlannedCheck(st.ID, r, "unverified", "manifest member unavailable")
		}
		var dir string
		if st.Deliverable == "report" {
			var reports []missionv2.ReportPin
			if st.Candidate != nil && st.Candidate.ID == r.Subject {
				reports = st.Candidate.Reports
			} else {
				for _, a := range st.Attempts {
					if a.ID == r.Subject && a.Report != nil {
						reports = append(reports, *a.Report)
					}
				}
			}
			files := map[string]string{}
			for _, report := range reports {
				if missionv2.Digest(report.Content) != report.Digest {
					return b.finishPlannedCheck(st.ID, r, "unverified", "report pin changed")
				}
				files[report.Task] = report.Content
				files["delivery.txt"] = report.Content
			}
			dir, err = b.Checkpoints.VerificationReports(ctx, st.ID, files)
		} else {
			dir, err = b.Checkpoints.VerificationManifest(ctx, st.ID, sources)
		}
		if err != nil {
			return b.finishPlannedCheck(st.ID, r, "unverified", err.Error())
		}
		duration, err := time.ParseDuration(c.Check.Timeout)
		if err != nil {
			return err
		}
		cmd, err = b.Commands.Start(commands.Spec{ReservedID: r.ID, Kind: "verification", SessionID: st.Head, Action: r.Recipe, VerificationRoot: dir, Cwd: filepath.Join(dir, c.Check.Member), Title: "Mission check · " + c.ID, Argv: c.Check.Argv, MaxDurationMs: max(1, duration.Milliseconds())})
		if err != nil {
			_ = b.Checkpoints.RemoveVerificationCheckout(dir)
			return b.finishPlannedCheck(st.ID, r, "unverified", err.Error())
		}
	}
	status := cmd.Status()
	if status.Spec.Action != r.Recipe || !status.Spec.Isolated || status.Spec.SessionID != st.Head || status.Spec.Kind != "verification" {
		return b.finishPlannedCheck(st.ID, r, "unverified", "command registration disagrees with check intent")
	}
	if !status.Done {
		return nil
	}
	r.Exit = -1
	if status.ExitCode != nil {
		r.Exit = *status.ExitCode
	}
	r.Signalled = status.Signal != ""
	outcome := "failed"
	if status.ExitCode != nil && r.Exit == 0 && !r.Signalled && status.Error == "" {
		outcome = "passed"
	} else if status.ExitCode == nil {
		outcome = "unverified"
	}
	return b.finishPlannedCheck(st.ID, r, outcome, strings.TrimSpace(status.Signal+" "+status.Error))
}
func (b *Bench) finishPlannedCheck(id string, r missionv2.CheckRun, status, detail string) error {
	r.Status = status
	r.Detail = detail
	_, err := b.Planned.Change(id, "kernel", "check-result/"+r.ID, r, func(st missionv2.State) (missionv2.Event, error) {
		e := missionv2.Event{Type: "check.result", Check: &r}
		if c := st.Candidate; status == "failed" && c != nil && c.Status == "ready" && c.ID == r.Subject && c.Digest == r.Manifest && !st.Held {
			criterion, _, _, err := st.Criterion(r.Subject, r.Manifest, r.Criterion)
			if err != nil {
				return e, err
			}
			if slices.ContainsFunc(st.Repairs, func(prev missionv2.Repair) bool { return prev.Criterion == r.Criterion }) {
				e.Held = true
				e.Note = fmt.Sprintf("Check %s failed again (run %s). Inspect the output and the last repair before resuming or revising the plan.", r.Criterion, r.ID)
			}
			deps := make([]string, 0, len(c.Attempts))
			for task := range c.Attempts {
				deps = append(deps, task)
			}
			slices.Sort(deps)
			// Workers cannot read the candidate's console. Give them the
			// relevant approved expectation without forwarding arbitrary logs.
			inputs := criterion.Check.Inputs
			result := fmt.Sprintf("exit code %d", r.Exit)
			if r.Signalled {
				result = "terminated by signal"
			}
			brief := fmt.Sprintf("Candidate %s failed criterion %s on %s (managed run %s, %s). "+
				"Expected (quoted, up to 512 characters): %.512q. Verifier inputs (first 8 of %d): %.256q. "+
				"Correct the output and report it for a fresh delivery check.",
				c.Digest, r.Criterion, criterion.Check.Member, r.ID, result, criterion.Text, len(inputs), inputs[:min(len(inputs), 8)])
			e.Repair = &missionv2.Repair{ID: "repair-" + strings.ToLower(rand.Text()), Run: r.ID, Criterion: r.Criterion, Member: criterion.Check.Member, DependsOn: deps, Brief: brief}
		}
		return e, nil
	})
	return err
}

func (b *Bench) VerifyAttemptLineage(ctx context.Context, a missionv2.Attempt) error {
	return b.Collections.VerifyMissionOutput(ctx, a.Workspace, plannedHeads(a.Inputs), plannedHeads(a.Outputs))
}

func (b *Bench) VerifierChanges(ctx context.Context, st missionv2.State, a missionv2.Attempt) (map[string][]string, error) {
	p, err := missionv2.ParsePlan(st.Approved.Content)
	if err != nil {
		return nil, err
	}
	criteria := slices.Clone(p.DoneWhen)
	for _, t := range p.Tasks {
		criteria = append(criteria, t.DoneWhen...)
	}
	changes := map[string][]string{}
	for _, c := range criteria {
		if c.Check == nil || !slices.ContainsFunc(a.Inputs, func(m missionv2.Member) bool { return m.Key == c.Check.Member }) {
			continue
		}
		before, old, err := b.PlannedMaterial(ctx, a.Workspace, a.Inputs, *c.Check)
		if err != nil {
			return nil, err
		}
		after, newFiles, err := b.PlannedMaterial(ctx, a.Workspace, a.Outputs, *c.Check)
		if err != nil {
			return nil, err
		}
		if before == after {
			continue
		}
		var changed []string
		for k, v := range old {
			if newFiles[k] != v {
				changed = append(changed, k)
			}
		}
		for k := range newFiles {
			if old[k] == "" {
				changed = append(changed, k)
			}
		}
		slices.Sort(changed)
		changes[c.ID] = changed
	}
	return changes, nil
}
