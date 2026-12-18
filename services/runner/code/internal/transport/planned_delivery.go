package transport

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/missionv2"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
)

func wireReport(p missionv2.ReportPin) *pb.PlannedReport {
	return &pb.PlannedReport{Task: p.Task, Workspace: p.Workspace, ArtifactId: p.Artifact, Version: p.Version, Digest: p.Digest, Content: p.Content}
}
func wireCheck(r missionv2.CheckRun) *pb.PlannedCheckRun {
	return &pb.PlannedCheckRun{Id: r.ID, Criterion: r.Criterion, SubjectId: r.Subject, ManifestDigest: r.Manifest, RecipeDigest: r.Recipe, VerifierDigest: r.Verifier, Status: r.Status, Detail: r.Detail, ExitCode: int32(r.Exit), Signalled: r.Signalled}
}
func fillPlannedDelivery(out *pb.PlannedMission, s missionv2.State) {
	for _, r := range s.Repairs {
		out.Repairs = append(out.Repairs, &pb.PlannedRepair{Id: r.ID, Criterion: r.Criterion, Member: r.Member, Brief: r.Brief, DependsOn: r.DependsOn, Run: r.Run})
	}
	metrics := &pb.PlannedMissionMetrics{ChargedMicrousd: s.Charged, WakeIntents: s.WakesDecided, UnknownWakes: s.UnknownWakes, RecoveredWakeReceipts: s.RecoveredReceipts}
	for _, r := range s.Reservations {
		metrics.ReservedMicrousd += r.Amount
	}
	for _, a := range s.Attempts {
		if a.Status == "done" {
			metrics.AcceptedTasks++
		}
	}
	out.Metrics = metrics
	out.Supervised = s.Supervised
	out.MaxRunningTasks = s.MaxRunning
	if t := s.Tick; t != nil {
		out.LastTick = &pb.PlannedTick{Action: t.Action, Outcome: t.Outcome, Slot: t.Slot, SlotsElapsed: t.SlotsElapsed, IdleMillis: t.IdleMillis, BoardThrough: t.BoardThrough, Detail: t.Text}
	}
	out.Held = s.Held
	out.Verifiers = s.Verifiers
	out.RequiredExceptions = s.ApprovalExceptions()
	for _, a := range s.Attempts {
		row := &pb.PlannedAttempt{Id: a.ID, TaskId: a.Task, SessionId: a.Execution, WorkspaceId: a.Workspace, Status: a.Status, Inputs: wireMembers(a.Inputs), Outputs: wireMembers(a.Outputs), Dependencies: a.Dependencies}
		if a.Report != nil {
			row.Report = wireReport(*a.Report)
		}
		if len(a.Outputs) > 0 || a.Report != nil {
			row.ManifestDigest = a.OutputDigest()
		}
		out.Attempts = append(out.Attempts, row)
	}
	if c := s.Candidate; c != nil {
		out.Candidate = &pb.PlannedCandidate{Id: c.ID, Status: c.Status, WorkspaceId: c.Workspace, ManifestDigest: c.Digest, Members: wireMembers(c.Members), Attempts: c.Attempts}
		for _, p := range c.Reports {
			out.Candidate.Reports = append(out.Candidate.Reports, wireReport(p))
		}
	}
	for _, r := range s.Checks {
		out.Checks = append(out.Checks, wireCheck(r))
	}
}

func (s *Service) ActOnPlannedMission(ctx context.Context, r *pb.PlannedActionRequest) (*pb.PlannedMission, error) {
	release := s.Bench.LockPlannedAction()
	defer release()
	st, err := s.pilot(r.MissionId)
	if err != nil {
		return nil, pilotError(err)
	}
	actor := callerSession(ctx)
	if actor == "" {
		actor = "owner"
	}
	// Do network reads outside the event stream lock. Change checks the
	// decision generation and candidate again, and replays prior operation IDs.
	var verified []missionv2.Pull
	var verificationErr error
	if c := st.Candidate; actor == "owner" && r.Action == "accept" && st.Deliverable == "pull-requests" &&
		st.Current(r.ExpectedGeneration) && st.Status == "approved" && !st.Held && c != nil && c.Status == "ready" && c.ID == r.SubjectId && c.Digest == r.ManifestDigest {
		plan, planErr := st.ActivePlan()
		verificationErr = planErr
		if planErr == nil {
			snapshot := c.Copy()
			verificationErr = s.Bench.ConfirmMissionPulls(ctx, &snapshot, plan.RequireMerged)
			verified = snapshot.Pulls
		}
	}
	st, err = s.Bench.Planned.Change(st.ID, actor, r.OperationId, r, func(st missionv2.State) (missionv2.Event, error) {
		var e missionv2.Event
		if st.Current(r.ExpectedGeneration) && st.Status == "accepted" && actor == "owner" && r.Action == "reopen" {
			if strings.TrimSpace(r.Note) == "" {
				return e, errors.New("record why the accepted mission is being reopened")
			}
			if err := s.Bench.RaiseMissionFence(); err != nil {
				return e, err
			}
			incarnation := st.Mission
			incarnation.Head, incarnation.Workspace = rand.Text(), rand.Text()
			return missionv2.Event{Type: "mission.reopened", Mission: &incarnation, Note: r.Note}, nil
		}
		if !st.Current(r.ExpectedGeneration) || st.Status == "accepted" || st.Status == "cancelled" {
			return e, missionv2.ErrConflict
		}
		role := st.ActiveRole(actor)
		owner := actor == "owner"
		if !owner && (role == "" || role == "consultant" || role == "worker" && r.Action != "report") {
			return e, errors.New("action outside mission assignment")
		}
		switch r.Action {
		case "hold", "resume", "budget", "cancel":
			if !owner {
				return e, errors.New("mission owner required")
			}
			if st.Quiesced {
				if r.Action != "resume" {
					return e, errors.New("resume the quiesced mission first")
				}
				if err := s.Bench.RaiseMissionFence(); err != nil {
					return e, err
				}
				return missionv2.Event{Type: "mission.reactivated", Note: rand.Text()}, nil
			}
			e.Type = "mission.control"
			e.Cap = st.SpendCap
			e.Held = st.Held
			switch r.Action {
			case "hold":
				e.Held = true
			case "resume":
				e.Held = false
			case "budget":
				if r.SpendCapMicrousd == 0 {
					return e, errors.New("positive spend cap required")
				}
				e.Cap = r.SpendCapMicrousd
			case "cancel":
				e.Type = "mission.cancelled"
			}
			e.Note = r.Note
			return e, nil
		case "transition-policy":
			if !owner || !st.Held || strings.TrimSpace(r.Note) == "" {
				return e, errors.New("hold the mission and record the owner's reason to transition policy")
			}
			_, pin, err := missionv2.ParsePolicy(r.PolicyContent)
			if err != nil {
				return e, err
			}
			return missionv2.Event{Type: "policy.changed", Policy: &pin, Note: r.Note}, nil
		case "review-cycle":
			cr := st.CurrentRound()
			if !owner || st.Held || cr == nil || st.CouncilOpen() {
				return e, errors.New("a closed review and owner decision are required")
			}
			if st.ConsultantProfile == "" {
				return e, errors.New("choose a consultant profile before opening a review")
			}
			if st.Proposed != nil {
				e := missionv2.Event{Type: "council.started"}
				e.SetCouncil(st.NewCouncil("plan", st.Proposed.Digest, st.Proposed, st.Baseline, st.NewCycle("plan"), 1))
				return e, nil
			}
			// After approval the person may review the current candidate again,
			// for example when the delivery reviewer missed its deadline.
			if c := st.Candidate; c != nil && c.Status == "ready" && st.DeliveryReview && st.Approved != nil {
				seats := st.NewCouncil("delivery", c.Digest, st.Approved, c.Members, st.NewCycle("delivery"), 1)
				for i := range seats {
					seats[i].Reports = slices.Clone(c.Reports)
				}
				e := missionv2.Event{Type: "council.started"}
				e.SetCouncil(seats)
				return e, nil
			}
			return e, errors.New("nothing to review: no proposed plan or ready candidate")
		}
		if st.Held || st.Status != "approved" {
			return e, errors.New("requires an active approved plan")
		}
		switch r.Action {
		case "signoff":
			if !owner && role != "head" || strings.TrimSpace(r.Note) == "" {
				return e, errors.New("an attributed sign-off needs a note")
			}
			_, criteria, _, err := st.Subject(r.SubjectId, r.ManifestDigest)
			if err != nil {
				return e, err
			}
			for _, c := range criteria {
				if c.ID == r.Criterion && (c.Signoff == "coordinator" || c.Signoff == "person" && owner) {
					return missionv2.Event{Type: "criterion.signed", Sign: &missionv2.Signoff{Actor: actor, Subject: r.SubjectId, Manifest: r.ManifestDigest, Plan: st.Approved.Digest, Criterion: c.ID, Note: r.Note}}, nil
				}
			}
			return e, errors.New("criterion outside this signer's assignment")
		case "start":
			a, err := st.NewAttempt(r.TaskId)
			if err != nil {
				return e, err
			}
			return missionv2.Event{Type: "task.reserved", Attempt: &a}, nil
		case "stop", "report", "finish":
			a := st.CurrentAttempt(r.TaskId)
			if a == nil || a.ID != r.SubjectId {
				return e, missionv2.ErrConflict
			}
			switch r.Action {
			case "stop":
				if a.Status != "starting" && a.Status != "running" && a.Status != "retaining" && a.Status != "reported" {
					return e, missionv2.ErrConflict
				}
				a.Status = "stopped"
				e.Type = "task.stopped"
			case "report":
				if a.Status != "running" || role == "worker" && actor != a.Execution {
					return e, missionv2.ErrConflict
				}
				if st.Deliverable == "report" {
					if r.ArtifactVersion == 0 || r.ArtifactId == "" {
						return e, errors.New("report requires a pinned artifact revision")
					}
					doc, err := s.Bench.Artifacts.Get(a.Workspace, r.ArtifactId, r.ArtifactVersion)
					if err != nil {
						return e, err
					}
					if doc.Workspace != a.Workspace || doc.Kind != "report" || len(doc.Content) > 1<<20 {
						return e, errors.New("select a report from the assigned workspace of at most 1 MiB")
					}
					if len(st.AuditSources) > 0 {
						if err := s.verifyAudit(ctx, st, a.Task, doc.Content); err != nil {
							return e, err
						}
					}
					a.Report = &missionv2.ReportPin{Task: a.Task, Pin: missionv2.Pin{Workspace: a.Workspace, Artifact: doc.ID, Version: doc.ContentVersion, Digest: missionv2.Digest(doc.Content), Content: doc.Content}}
				}
				a.Outputs, err = s.Bench.PlannedOutputs(ctx, *a)
				if err != nil {
					return e, err
				}
				e.VerifierChanges, err = s.Bench.VerifierChanges(ctx, st, *a)
				if err != nil {
					return e, err
				}
				if err = s.Bench.VerifyAttemptLineage(ctx, *a); err != nil {
					return e, err
				}
				if len(r.Note)+len(r.Concerns)+len(r.Deviations) > 32<<10 {
					return e, errors.New("report exceeds 32 KiB")
				}
				text := r.Note
				if r.Concerns != "" {
					text += "\nConcerns: " + r.Concerns
				}
				if r.Deviations != "" {
					text += "\nDeviations: " + r.Deviations
				}
				e.Post = &missionv2.Post{Actor: actor, Recipient: "coordinator", Sequence: st.Generation + 1, Text: text}
				a.Status = "retaining"
				e.Type = "task.reported"
			case "finish":
				_, criteria, _, err := st.Subject(a.ID, r.ManifestDigest)
				if err != nil {
					return e, err
				}
				if err = criteriaPassed(st, a.ID, r.ManifestDigest, criteria, owner, r.Note); err != nil {
					return e, err
				}
				a.Status = "done"
				e.Type = "task.done"
			}
			e.Attempt = a
			e.Note = r.Note
			return e, nil
		case "candidate":
			if st.Candidate != nil {
				return e, errors.New("there is already a current candidate")
			}
			c, err := st.NewCandidate()
			if err != nil {
				return e, err
			}
			return missionv2.Event{Type: "candidate.reserved", Candidate: &c}, nil
		case "publish", "accept":
			if !owner {
				return e, errors.New("the person accepts the delivery")
			}
			c := st.Candidate
			if c == nil || c.ID != r.SubjectId || c.Digest != r.ManifestDigest || c.Status != "ready" {
				return e, missionv2.ErrConflict
			}
			observed, err := s.Bench.PlannedOutputs(ctx, missionv2.Attempt{Workspace: c.Workspace, Inputs: c.Members})
			if err != nil {
				return e, err
			}
			if missionv2.ManifestDigest(observed) != missionv2.ManifestDigest(c.Members) {
				return e, errors.New("candidate workspace has moved from the tested manifest")
			}
			_, criteria, _, err := st.Subject(c.ID, c.Digest)
			if err != nil {
				return e, err
			}
			if err = criteriaPassed(st, c.ID, c.Digest, criteria, true, r.Note); err != nil {
				return e, err
			}
			if st.DeliveryReview {
				for _, row := range st.ApprovalExceptions() {
					if strings.TrimSpace(r.Exceptions[row]) == "" {
						return e, fmt.Errorf("record an acceptance exception for %s", row)
					}
				}
				if err := deliveryReviewReady(st); err != nil {
					return e, err
				}
			}
			if r.Action == "publish" {
				if st.Deliverable != "pull-requests" || len(c.Pulls) != 0 {
					return e, errors.New("choose PR delivery at creation; publication is already reserved or unavailable")
				}
				c.Pulls, err = s.Bench.PlanMissionPulls(ctx, st, *c)
				if err != nil {
					return e, err
				}
				return missionv2.Event{Type: "candidate.publication", Candidate: c, Exceptions: r.Exceptions, Note: r.Note}, nil
			}
			if st.Deliverable == "pull-requests" {
				if verificationErr != nil {
					return e, verificationErr
				}
				if len(verified) == 0 || len(verified) != len(c.Pulls) {
					return e, missionv2.ErrConflict
				}
				for i, pull := range c.Pulls {
					v := verified[i]
					if v.Number != pull.Number || v.Head != pull.Head || v.Repository != pull.Repository || v.Member != pull.Member {
						return e, missionv2.ErrConflict
					}
				}
				c.Pulls = verified
			}
			c.Status = "accepted"
			return missionv2.Event{Type: "candidate.accepted", Candidate: c, Note: r.Note, Exceptions: r.Exceptions}, nil
		case "approve-verifier":
			if !owner || strings.TrimSpace(r.Note) == "" {
				return e, errors.New("owner approval and rationale required")
			}
			c, members, ws, err := st.Criterion(r.SubjectId, r.ManifestDigest, r.Criterion)
			if err != nil {
				return e, err
			}
			digest, _, err := s.Bench.PlannedMaterial(ctx, ws, members, *c.Check)
			if err != nil {
				return e, err
			}
			if digest != r.VerifierDigest {
				return e, missionv2.ErrConflict
			}
			return missionv2.Event{Type: "verifier.approved", Note: r.Note, Verifiers: map[string]string{c.ID: digest}}, nil
		default:
			return e, fmt.Errorf("unknown mission action %q", r.Action)
		}
	})
	if err != nil {
		return nil, pilotError(err)
	}
	s.Bench.SchedulePlanned(st.ID)
	return plannedParticipantView(st, actor), nil
}
func criteriaPassed(st missionv2.State, id, digest string, criteria []missionv2.Criterion, owner bool, note string) error {
	for _, c := range criteria {
		if c.Check != nil && !st.Passed(id, digest, c) {
			return fmt.Errorf("criterion %s needs a passing check on this manifest", c.ID)
		}
		signed := slices.ContainsFunc(st.Signs, func(v missionv2.Signoff) bool {
			return v.Subject == id && v.Manifest == digest && v.Plan == st.Approved.Digest && v.Criterion == c.ID && (c.Signoff != "person" || v.Actor == "owner")
		})
		switch c.Signoff {
		case "person":
			if !owner && !signed {
				return fmt.Errorf("person must sign %s", c.ID)
			}
		case "reviewer":
			// Every seat of the delivery round must pass the criterion.
			seats := st.Council()
			if len(seats) == 0 {
				return fmt.Errorf("independent reviewer must pass %s on this candidate", c.ID)
			}
			for _, r := range seats {
				if r.Phase != "delivery" || r.Digest != digest || r.Review == nil || r.Review.Criteria[c.ID] != "pass" {
					return fmt.Errorf("independent reviewer must pass %s on this candidate", c.ID)
				}
			}
		}
		if (c.Signoff == "person" || c.Signoff == "coordinator") && !signed && strings.TrimSpace(note) == "" {
			return fmt.Errorf("record sign-off for %s", c.ID)
		}
	}
	return nil
}
func (s *Service) MissionCheck(ctx context.Context, r *pb.MissionCheckRequest) (*pb.PlannedCheckRun, error) {
	st, err := s.pilot(r.MissionId)
	if err != nil {
		return nil, pilotError(err)
	}
	actor := callerSession(ctx)
	if actor == "" {
		actor = "owner"
	}
	st, err = s.Bench.Planned.Change(st.ID, actor, r.OperationId, r, func(st missionv2.State) (missionv2.Event, error) {
		c, members, ws, err := st.Criterion(r.SubjectId, r.ManifestDigest, r.Criterion)
		if err != nil {
			return missionv2.Event{}, err
		}
		role := st.ActiveRole(actor)
		if role == "consultant" {
			cr := st.Seat(actor)
			if cr == nil || cr.Phase != "delivery" || cr.Digest != r.ManifestDigest || st.Candidate == nil || st.Candidate.ID != r.SubjectId {
				return missionv2.Event{}, errors.New("check outside review assignment")
			}
		} else if role == "worker" {
			if !slices.ContainsFunc(st.Attempts, func(a missionv2.Attempt) bool {
				return a.Execution == actor && a.ID == r.SubjectId && a.Status == "reported"
			}) {
				return missionv2.Event{}, errors.New("check outside assigned attempt")
			}
		} else if actor != "owner" && role != "head" {
			return missionv2.Event{}, errors.New("check requires owner, coordinator or assigned delivery consultant")
		}
		// The operation log already handles a replay of the original request.
		// A second window or consultant must not dispatch a concurrent copy.
		for _, run := range st.Checks {
			if run.Status == "requested" && run.Subject == r.SubjectId && run.Manifest == r.ManifestDigest && run.Criterion == r.Criterion {
				return missionv2.Event{}, fmt.Errorf("check %s is already running (run %s)", r.Criterion, run.ID)
			}
		}
		digest, files, err := s.Bench.PlannedMaterial(ctx, ws, members, *c.Check)
		if err != nil {
			return missionv2.Event{}, err
		}
		run := missionv2.CheckRun{Epoch: st.VerifierEpoch[c.ID], ID: rand.Text(), Subject: r.SubjectId, Manifest: r.ManifestDigest, Workspace: ws, Criterion: r.Criterion, Recipe: missionv2.RecipeDigest(*c.Check), Verifier: digest, Status: "requested", Exit: -1}
		if digest != st.Verifiers[c.ID] || len(st.VerifierChanges[c.ID]) != 0 {
			_, baseline, err := s.Bench.PlannedMaterial(ctx, st.Workspace, st.Baseline, *c.Check)
			if err != nil {
				return missionv2.Event{}, err
			}
			var changed []string
			for k, v := range files {
				if baseline[k] != v {
					changed = append(changed, k)
				}
			}
			for k := range baseline {
				if files[k] == "" {
					changed = append(changed, k)
				}
			}
			if len(changed) == 0 {
				changed = st.VerifierChanges[c.ID]
			}
			slices.Sort(changed)
			run.Status = "verifier-changed"
			run.Detail = strings.Join(changed, "\n")
		}
		return missionv2.Event{Type: "check.requested", Check: &run}, nil
	})
	if err != nil {
		return nil, pilotError(err)
	}
	if len(st.Checks) == 0 {
		return nil, grpcError(codes.Internal, errors.New("missing recorded check"))
	}
	s.Bench.SchedulePlanned(st.ID)
	return wireCheck(st.Checks[len(st.Checks)-1]), nil
}

func (s *Service) MissionMaintenance(ctx context.Context, r *pb.MissionMaintenanceRequest) (*pb.MissionMaintenanceStatus, error) {
	m, err := s.Bench.MaintainMissions(ctx, r.Action)
	if err != nil {
		return nil, pilotError(err)
	}
	return &pb.MissionMaintenanceStatus{ActivePlanned: m.ActivePlanned, LegacyRetired: m.LegacyRetired, Quiesced: m.Quiesced, UnreadablePlanned: m.UnreadablePlanned}, nil
}

// Verify explicit evidence references, not the conclusions drawn from them.
// Intermediate tasks may cover only a subset. The terminal task covers all.
func (s *Service) verifyAudit(ctx context.Context, st missionv2.State, task, content string) error {
	plan, err := st.ActivePlan()
	if err != nil {
		return err
	}
	final := !slices.ContainsFunc(plan.Tasks, func(t missionv2.Task) bool { return slices.Contains(t.DependsOn, task) })
	seen := make(map[string]bool)
	for i := 0; ; i++ {
		_, tail, ok := strings.Cut(content, "[source:")
		if !ok {
			break
		}
		ref, rest, closed := strings.Cut(tail, "]")
		pin, path, split := strings.Cut(ref, ":")
		if i >= 64 || !closed || !split || path == "" || len(path) > 4096 {
			return errors.New("use up to 64 citations of the form [source:MEMBER@COMMIT:path]")
		}
		index := slices.IndexFunc(st.AuditSources, func(m missionv2.Member) bool { return pin == m.Key+"@"+m.Commit })
		if index < 0 {
			return errors.New("cite the selected member and exact pinned commit")
		}
		src := st.AuditSources[index]
		if _, err := s.Bench.Collections.ReadAuditObject(ctx, src.Repository, src.Commit, path, false); err != nil {
			return fmt.Errorf("cannot verify citation for %s: %w", src.Key, err)
		}
		seen[src.Key] = true
		content = rest
	}
	if final {
		for _, src := range st.AuditSources {
			if !seen[src.Key] {
				return fmt.Errorf("final audit must cite a file using [source:%s@%s:path]", src.Key, src.Commit)
			}
		}
	}
	return nil
}

// A second candidate may have identical bytes after a retry. Approval still
// belongs to one candidate and one plan, including after automatic rounds end.
func deliveryReviewReady(st missionv2.State) error {
	if !st.DeliveryReview {
		return nil
	}
	r := st.CurrentRound()
	if r == nil || r.Phase != "delivery" || st.Approved == nil || st.Candidate == nil || r.Plan.Digest != st.Approved.Digest || r.Digest != st.Candidate.Digest || r.CandidateID != st.Candidate.ID {
		return errors.New("request a new delivery review cycle for this candidate in Plan")
	}
	if st.CouncilOpen() {
		return errors.New("delivery review is pending")
	}
	return nil
}
